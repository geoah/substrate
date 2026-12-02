#!/usr/bin/env python3
"""A stand-in chat workspace for the Today dev server, which has no real one.

Answering a chat ask from Substrate Today goes through the Slack provider:
the app calls `readmessages` to see what a thread holds now and `postmessage`
to send. This serves the part of Slack's Web API that provider speaks, on the
loopback, over a few invented conversations kept in memory, so the real
provider package, installed on the dev server with its `apiBase` pointed
here, mirrors them into `day.localhost`, and a send from the app really
arrives somewhere it can be read.

    apps/today/dev/chat.py serve              # the stand-in, in the foreground (server.sh starts it)
    apps/today/dev/chat.py connect            # point the dev server's Slack provider here and mirror it
    apps/today/dev/chat.py sync               # ask the provider for a sync now, and wait for it
    apps/today/dev/chat.py tasks              # write the tasks made from mirrored messages (seed.py calls it)
    apps/today/dev/chat.py list               # the conversations
    apps/today/dev/chat.py show --conversation lantern
    apps/today/dev/chat.py say --conversation karim --as karim "Any news?"
    apps/today/dev/chat.py say --conversation lantern --thread 1764668940.000500 --as marcus "Either is fine."

It is for a server on this machine only. The token it asks for is a constant
written below, and nothing here is real: every person and message is made
up, and the cast is the dev seed's (seed.py).

What it holds is dated from the day it started: every seeded message was
said at least a day before, so none is ever in the future. Messages said
with `say` or posted through the API are gone when it restarts, and the
mirror keeps them; `connect` on another day starts the mirror over.
"""

from __future__ import annotations

import argparse
import datetime
import json
import os
import pathlib
import re
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ROOT = pathlib.Path(__file__).resolve().parents[3]
ENV_FILE = ROOT / ".dev" / "today-dev.env"
# Not 8097 or 8099: other trees' dev servers take the ports around this
# tree's 8098. TODAY_DEV_CHAT_PORT moves it.
PORT = 8197
# The pasted user token the provider is given. The stand-in refuses any
# other, which is what shows the provider sent it.
TOKEN = "xoxp-today-dev-stand-in"

P = "providers.substrate.reamde.dev/slack"
CONFIG, ACCOUNT = f"{P}/config", f"{P}/account"
MESSAGE, CONVERSATION, USER = f"{P}/message", f"{P}/conversation", f"{P}/user"
S = "substrate.reamde.dev"
TASK, LIST, ADVICE = f"{S}/tasks/task", f"{S}/tasks/list", f"{S}/today/advice"
CONTACT = f"{S}/core/contact"

TEAM = "T0DAYCHAT"
WORKSPACE = {"id": TEAM, "name": "Larkfield", "domain": "example", "url": "https://example.slack.com/",
             "email_domain": "example.com", "icon": {"image_default": True}}

# ---------------------------------------------------------------- the cast
# The dev seed's people (seed.py PEOPLE), the ones who write here. The owner
# is first: the token is theirs.
OWNER = "george"
PEOPLE = {
    "george": "George", "karim": "Karim Saleh", "noor": "Noor Haddad", "leo": "Leo Marsh", "wei": "Wei Zhao",
    "callum": "Callum Reyes", "marcus": "Marcus Bell", "tomas": "Tomas Varga", "patrick": "Patrick Doyle",
    "ned": "Ned Carver", "imran": "Imran Sheikh", "stefan": "Stefan Kovac", "peter": "Peter Lindqvist",
    "maya": "Maya Keller",
}


def user_id(person: str) -> str:
    return "U0" + person.upper()


def email(person: str) -> str:
    return "you@example.com" if person == OWNER else person + "@example.com"


def tag(person: str) -> str:
    """A person named in a message, as Slack writes a tag."""
    return "<@%s>" % user_id(person)


# The conversations. A message is (key, days ago, time, who, text) and a
# reply names the message it is under after that. Every one is at least a
# day old. `key` is how the tasks below name the message they were made from.
#
#   karim       a direct conversation: Karim asks, and nobody has answered
#   noor        a direct conversation: Noor needs a yes or a no
#   leo         a direct conversation: Leo asked and George already answered
#   lantern     a channel with a thread in which George is asked by name
#   security    a channel where George is asked by name at the top level,
#               with no thread under it yet
#   northfield  a channel: Stefan asks George, who asks Ned in the thread,
#               and Ned has not written since
#   hiring      a group conversation of four
CONVERSATIONS = {
    "karim": {"id": "D0KARIM", "kind": "im", "with": "karim", "messages": [
        ("karim-thanks", 3, "16:40", "karim", "Thanks for the capacity numbers. They were what I needed."),
        ("karim-shout", 3, "16:44", "george", "Good. Shout if the model needs another column."),
        ("karim-ask", 1, "18:55", "karim",
         "Our 1:1 keeps landing on top of your one with Henrik. Can we move it to 15:30, or do you want to skip this week?"),
    ]},
    "noor": {"id": "D0NOOR", "kind": "im", "with": "noor", "messages": [
        ("noor-role", 1, "10:02", "noor", "One of the roles on Grant's interview loop is not on the approved plan."),
        ("noor-ask", 1, "10:03", "noor",
         "Is the staff role approved, or do I hold the offer paperwork? I need a yes or a no before the 18:30 interview."),
    ]},
    "leo": {"id": "D0LEO", "kind": "im", "with": "leo", "messages": [
        ("leo-ask", 2, "17:20", "leo",
         "The decisions from the first Product Review are in the doc. Can you confirm you have seen them before the next one?"),
        ("leo-answered", 1, "08:30", "george", "Seen, thanks. Nothing to add from my side."),
    ]},
    "lantern": {"id": "C0LANTERN", "kind": "channel", "members": ["george", "wei", "callum", "marcus", "tomas"],
                "purpose": "Lantern, day to day.", "messages": [
        ("lantern-flag", 2, "14:05", "tomas", "Image registration is unblocked behind a flag for now."),
        ("lantern-refactor", 1, "05:09", "wei",
         "The backend refactor is up as PR 4188. It moves volume creation behind one interface."),
        ("lantern-proposal", 1, "05:16", "wei", "The volume API proposal is in the same doc, second section.", "lantern-refactor"),
        ("lantern-ask", 1, "09:40", "callum",
         tag("george") + " can we freeze the volume API until Wei is back, or do you want the proposal reviewed this week?",
         "lantern-refactor"),
        ("lantern-either", 1, "09:52", "marcus", "Either works for the Beacon side. We only need to know which.", "lantern-refactor"),
    ]},
    "security": {"id": "C0SECURITY", "kind": "channel", "members": ["george", "patrick", "ned", "imran"],
                 "purpose": "Cluster security: findings, lockdown, on-call.", "messages": [
        ("security-ask", 1, "11:20", "patrick",
         tag("george") + " which of the four lockdown PRs should I merge first? I can take the egress rule after that."),
        ("security-tickets", 1, "11:31", "ned", "Closing the noisy alert tickets in batches. Nine done."),
    ]},
    "northfield": {"id": "C0NORTHFIELD", "kind": "channel", "members": ["george", "stefan", "ned"],
                   "purpose": "The Northfield bring-up.", "messages": [
        ("northfield-ask", 2, "09:15", "stefan",
         "Northfield wants the list of nodes we can drain for the cable swap. " + tag("george") +
         " can you get it to me before their window?"),
        ("northfield-passed", 2, "09:31", "george",
         tag("ned") + " can you send me the drain list for rack 14? I will pass it on.", "northfield-ask"),
    ]},
    "hiring": {"id": "G0HIRING", "kind": "group", "members": ["george", "peter", "noor", "maya"], "messages": [
        ("hiring-screen", 1, "15:02", "peter", "Can one of you take Thursday's phone screen at 10:00? Maya is out that morning."),
        ("hiring-ask", 1, "15:06", "noor", "I have the debrief prep then. " + tag("george") + " could you?"),
    ]},
}

# The tasks made from those messages, for the app to answer: open ones and
# suggested ones, from a direct message, a reply in a thread, a channel
# message and a group conversation.
# (key, name, status, the message it was made from, project, people, where it was said, advice)
# The project is the name of one of the day's lists and the people are its
# contacts' names (seed.py); either is left out where the day does not hold
# it. `advice` is what the check of a suggestion found: why, and who waits.
TASKS = [
    ("karim", "Tell Karim whether the 1:1 moves to 15:30", "open", "karim-ask", "Everything else", ["Karim Saleh"],
     "asked you directly", None),
    ("noor", "Tell Noor whether the staff role is approved", "proposed", "noor-ask", "Hiring", ["Noor Haddad"],
     "asked you directly", "The interview is at 18:30 and the offer paperwork waits on your answer."),
    ("leo", "Confirm to Leo that you have seen the Product Review decisions", "open", "leo-ask", "Everything else", ["Leo Marsh"],
     "asked you directly", None),
    ("callum", "Answer Callum on freezing the volume API", "open", "lantern-ask", "Lantern", ["Callum Reyes"],
     "asked you in a thread in #lantern", None),
    ("patrick", "Tell Patrick which lockdown PR to merge first", "proposed", "security-ask", "Security hardening", ["Patrick Doyle"],
     "asked you in #security", "Patrick is holding the merges until you say which goes first."),
    ("stefan", "Get Stefan the drain list for the cable swap", "open", "northfield-ask", "Northfield bring-up",
     ["Stefan Kovac", "Ned Carver"], "asked you in #northfield", None),
    ("screen", "Tell the hiring panel whether you can take Thursday's phone screen", "proposed", "hiring-ask", "Hiring",
     ["Noor Haddad", "Peter Lindqvist"], "asked you in a group conversation", "Noor cannot take it, and Maya is out that morning."),
]

for _name, _conv in CONVERSATIONS.items():
    _conv["name"] = _name

NAMESPACE = uuid.UUID("5f6b7a00-0000-4000-8000-636861742121")
WEEKDAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October",
          "November", "December")


# ---------------------------------------------------------------- the workspace

class Refused(Exception):
    """A call Slack would answer `ok: false`, with its error word."""


class Workspace:
    """The invented workspace: its people, its conversations and what was
    said in them, held in memory. Every method answers what Slack's Web API
    method of the same name does, as far as the provider reads it."""

    def __init__(self, day: datetime.date):
        self.day = day
        self.lock = threading.Lock()
        # When the workspace and its channels were made: a fixed distance
        # before the day, so a restart on the same day answers the same.
        self.made = int(datetime.datetime.combine(day - datetime.timedelta(days=400), datetime.time()).astimezone().timestamp())
        self.keys: dict[str, str] = {}           # a seeded message's key -> its ts
        self.messages: dict[str, list[dict]] = {}  # conversation id -> its messages, oldest first
        self.last = 0                             # the newest ts handed out, in microseconds
        count = 0
        for conv in CONVERSATIONS.values():
            said = []
            for key, days, clock, who, text, *under in conv["messages"]:
                count += 1
                hour, minute = (int(part) for part in clock.split(":"))
                local = datetime.datetime.combine(day - datetime.timedelta(days=days), datetime.time(hour, minute)).astimezone()
                # The microseconds tell two messages of one minute apart, as Slack's do.
                ts = "%d.%06d" % (int(local.timestamp()), count * 100)
                self.keys[key] = ts
                msg = {"type": "message", "user": user_id(who), "text": text, "ts": ts, "team": TEAM}
                if under:
                    msg["thread_ts"] = self.keys[under[0]]
                said.append(msg)
            self.messages[conv["id"]] = sorted(said, key=lambda m: stamp(m["ts"]))

    # -- the conversations ------------------------------------------------------

    def conversation(self, ident: str) -> dict:
        """A conversation by its id, its name, or a person's name for a
        direct one. Refuses as Slack does for one it does not know."""
        wanted = ident.lstrip("#").lower()
        for name, conv in CONVERSATIONS.items():
            if ident == conv["id"] or wanted == name or (conv["kind"] == "im" and wanted == conv["with"]):
                return conv
        raise Refused("channel_not_found")

    def members(self, conv: dict) -> list[str]:
        return [OWNER, conv["with"]] if conv["kind"] == "im" else list(conv["members"])

    def listing(self, conv: dict) -> dict:
        """One conversation as conversations.list and conversations.info give it."""
        created = self.made
        out = {"id": conv["id"], "created": created, "is_archived": False, "is_org_shared": False,
               "context_team_id": TEAM, "updated": created * 1000}
        if conv["kind"] == "im":
            out.update({"is_im": True, "user": user_id(conv["with"]), "is_user_deleted": False, "priority": 0})
            return out
        group = conv["kind"] == "group"
        name = "mpdm-%s-1" % "--".join(conv["members"]) if group else conv["name"]
        out.update({
            "name": name, "name_normalized": name, "is_channel": not group, "is_group": group, "is_im": False,
            "is_mpim": group, "is_private": group, "is_general": False, "is_shared": False, "is_member": True,
            "creator": user_id(conv["members"][1]), "num_members": len(conv["members"]),
            "topic": {"value": "", "creator": "", "last_set": 0},
            "purpose": {"value": conv.get("purpose") or "Group messaging with: " + " ".join("@" + m for m in conv["members"]),
                        "creator": user_id(conv["members"][1]), "last_set": created},
        })
        return out

    def member(self, person: str) -> dict:
        """One person as users.list and users.info give them."""
        name = PEOPLE[person]
        given, _, family = name.partition(" ")
        return {
            "id": user_id(person), "team_id": TEAM, "name": person, "deleted": False, "real_name": name,
            "is_admin": False, "is_owner": False, "is_bot": False, "is_app_user": False,
            "updated": self.made,
            "profile": {"real_name": name, "real_name_normalized": name, "display_name": "", "first_name": given,
                        "last_name": family, "email": email(person), "team": TEAM},
        }

    # -- what was said ------------------------------------------------------------

    def shaped(self, cid: str, msg: dict) -> dict:
        """A message as Slack sends it: a thread's first message carries
        the count of its replies, who wrote them and when the last came."""
        out = {k: v for k, v in msg.items() if k != "via"}
        replies = [m for m in self.messages[cid] if m.get("thread_ts") == msg["ts"] and m["ts"] != msg["ts"]]
        if replies:
            out.update({
                "thread_ts": msg["ts"], "reply_count": len(replies), "latest_reply": replies[-1]["ts"],
                "reply_users": list(dict.fromkeys(m["user"] for m in replies)), "is_locked": False, "subscribed": True,
            })
            out["reply_users_count"] = len(out["reply_users"])
        elif out.get("thread_ts") and out["thread_ts"] != msg["ts"]:
            parent = next((m for m in self.messages[cid] if m["ts"] == out["thread_ts"]), None)
            if parent:
                out["parent_user_id"] = parent["user"]
        return out

    def window(self, msgs: list[dict], args: dict) -> list[dict]:
        """The messages inside (oldest, latest), the ends left out unless
        `inclusive` is asked for."""
        keep = (lambda a, b: a >= b) if str(args.get("inclusive") or "").lower() in ("1", "true") else (lambda a, b: a > b)
        oldest, latest = stamp(args.get("oldest")), stamp(args.get("latest"))
        return [m for m in msgs if (oldest is None or keep(stamp(m["ts"]), oldest))
                and (latest is None or keep(latest, stamp(m["ts"])))]

    def page(self, msgs: list[dict], args: dict, default: int) -> tuple[list[dict], dict]:
        """One page of `msgs` and what tells the caller there is another."""
        try:
            limit = max(1, min(int(args.get("limit") or default), 1000))
            start = int(str(args.get("cursor") or "c0")[1:])
        except ValueError:
            raise Refused("invalid_cursor") from None
        rest = msgs[start:start + limit]
        more = start + limit < len(msgs)
        return rest, {"has_more": more, "response_metadata": {"next_cursor": "c%d" % (start + limit) if more else ""}}

    def history(self, args: dict) -> dict:
        """conversations.history: the messages at the conversation's top
        level, newest first. A reply is in its thread, not here."""
        conv = self.conversation(args.get("channel") or "")
        top = [m for m in self.messages[conv["id"]] if m.get("thread_ts") in (None, m["ts"])]
        msgs, more = self.page(list(reversed(self.window(top, args))), args, 100)
        return {"messages": [self.shaped(conv["id"], m) for m in msgs], "pin_count": 0, **more}

    def replies(self, args: dict) -> dict:
        """conversations.replies: a thread's first message, then its
        replies oldest first. A reply's ts answers that one message."""
        conv = self.conversation(args.get("channel") or "")
        said = self.messages[conv["id"]]
        asked = next((m for m in said if m["ts"] == args.get("ts")), None)
        if asked is None:
            raise Refused("thread_not_found")
        if asked.get("thread_ts") not in (None, asked["ts"]):
            return {"messages": [self.shaped(conv["id"], asked)], "has_more": False, "response_metadata": {"next_cursor": ""}}
        under = [m for m in said if m.get("thread_ts") == asked["ts"] and m["ts"] != asked["ts"]]
        msgs, more = self.page(self.window(under, args), args, 1000)
        return {"messages": [self.shaped(conv["id"], m) for m in [asked] + msgs], **more}

    def say(self, conv: dict, person: str, text: str, thread: str = "", via: str = "") -> dict:
        """One new message, said now. In a thread it goes under the thread's
        first message, whichever message of the thread was named."""
        if person not in PEOPLE:
            raise Refused("user_not_found")
        if person not in self.members(conv):
            raise Refused("not_in_channel")
        if not text.strip():
            raise Refused("no_text")
        said = self.messages[conv["id"]]
        msg = {"type": "message", "user": user_id(person), "text": stored(text), "team": TEAM}
        if thread:
            parent = next((m for m in said if m["ts"] == thread), None)
            if parent is None:
                raise Refused("thread_not_found")
            msg["thread_ts"] = parent.get("thread_ts") or parent["ts"]
        # Strictly later than everything said before, as Slack's ts are.
        self.last = max(self.last + 1, int(time.time() * 1_000_000))
        msg["ts"] = "%d.%06d" % divmod(self.last, 1_000_000)
        if via:
            msg["via"] = via
        said.append(msg)
        return msg

    # -- the Web API ----------------------------------------------------------------

    def call(self, method: str, args: dict) -> dict:
        """One Web API method's answer, without its `ok`."""
        if method == "auth.test":
            return {"url": WORKSPACE["url"], "team": WORKSPACE["name"], "user": OWNER, "team_id": TEAM,
                    "user_id": user_id(OWNER), "is_enterprise_install": False}
        if method == "team.info":
            return {"team": WORKSPACE}
        if method == "users.list":
            return {"members": [self.member(p) for p in PEOPLE], "response_metadata": {"next_cursor": ""}}
        if method == "users.info":
            person = next((p for p in PEOPLE if user_id(p) == args.get("user")), None)
            if person is None:
                raise Refused("user_not_found")
            return {"user": self.member(person)}
        if method == "conversations.list":
            return {"channels": [self.listing(c) for c in CONVERSATIONS.values()], "response_metadata": {"next_cursor": ""}}
        if method == "conversations.info":
            return {"channel": self.listing(self.conversation(args.get("channel") or ""))}
        if method == "conversations.members":
            conv = self.conversation(args.get("channel") or "")
            return {"members": [user_id(p) for p in self.members(conv)], "response_metadata": {"next_cursor": ""}}
        if method == "conversations.history":
            return self.history(args)
        if method == "conversations.replies":
            return self.replies(args)
        if method == "chat.postMessage":
            conv = self.conversation(args.get("channel") or "")
            msg = self.say(conv, OWNER, args.get("text") or "", args.get("thread_ts") or "", via="api")
            return {"channel": conv["id"], "ts": msg["ts"], "message": self.shaped(conv["id"], msg)}
        if method in ("files.info", "bots.info"):
            raise Refused("file_not_found" if method == "files.info" else "bot_not_found")
        raise Refused("unknown_method")

    # -- for the command line ---------------------------------------------------------

    def shown(self, conv: dict) -> dict:
        """A conversation as `show` prints it: every message, oldest first,
        with who said it and how it got here."""
        names = {user_id(p): name for p, name in PEOPLE.items()}
        return {"name": conv["name"], "id": conv["id"], "kind": conv["kind"],
                "members": [PEOPLE[p] for p in self.members(conv)],
                "messages": [dict(m, name=names.get(m["user"], m["user"])) for m in self.messages[conv["id"]]]}


def stamp(ts):
    """A ts as (seconds, microseconds), which is how two are compared: as
    text, "9.5" would sort after "10.5"."""
    m = re.fullmatch(r"(\d+)(?:\.(\d{1,6}))?", str(ts or "").strip())
    return (int(m.group(1)), int((m.group(2) or "").ljust(6, "0"))) if m else None


def stored(text: str) -> str:
    """What was typed, as Slack keeps it: `&`, `<` and `>` as entities, a
    tag left as a tag, a web address inside angle brackets, and "@karim"
    for someone here as their tag."""
    parts = re.split(r"(<[@#!][^<>]*>|<https?://[^<>]*>)", text)
    for i in range(0, len(parts), 2):
        part = parts[i].replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
        part = re.sub(r"https?://[^\s|]+[^\s|.,;:!?)]", lambda m: "<%s>" % m.group(0), part)
        parts[i] = re.sub(r"(?<![\w@])@(%s)\b" % "|".join(PEOPLE), lambda m: tag(m.group(1)), part)
    return "".join(parts)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    workspace: Workspace = None  # type: ignore

    def log_message(self, fmt, *args):
        sys.stderr.write("%s %s\n" % (time.strftime("%H:%M:%S"), fmt % args))
        sys.stderr.flush()

    def answer(self, body: dict, status: int = 200) -> None:
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def arguments(self) -> dict:
        """The call's arguments: the query, then a form or a JSON body over it."""
        url = urllib.parse.urlsplit(self.path)
        args = dict(urllib.parse.parse_qsl(url.query, keep_blank_values=True))
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0)).decode("utf-8", "replace")
        if raw and "json" in (self.headers.get("Content-Type") or ""):
            try:
                args.update({k: v for k, v in (json.loads(raw) or {}).items() if isinstance(k, str)})
            except ValueError:
                pass
        elif raw:
            args.update(urllib.parse.parse_qsl(raw, keep_blank_values=True))
        return args

    def handle_any(self) -> None:
        path = urllib.parse.urlsplit(self.path).path
        args = self.arguments()
        ws = self.workspace
        try:
            with ws.lock:
                if path == "/__chat/healthz":
                    return self.answer({"ok": True, "day": ws.day.isoformat(), "workspace": WORKSPACE["name"]})
                if path == "/__chat/list":
                    return self.answer({"ok": True, "conversations": [ws.shown(c) for c in CONVERSATIONS.values()]})
                if path == "/__chat/show":
                    return self.answer({"ok": True, **ws.shown(ws.conversation(args.get("conversation") or ""))})
                if path == "/__chat/keys":
                    return self.answer({"ok": True, "day": ws.day.isoformat(), "keys": ws.keys})
                if path == "/__chat/say":
                    conv = ws.conversation(args.get("conversation") or "")
                    msg = ws.say(conv, str(args.get("as") or "").lower(), args.get("text") or "", args.get("thread") or "")
                    return self.answer({"ok": True, "channel": conv["id"], "ts": msg["ts"]})
                if not path.startswith("/api/"):
                    return self.answer({"ok": False, "error": "not_found"}, 404)
                if self.headers.get("Authorization") != "Bearer " + TOKEN:
                    return self.answer({"ok": False, "error": "invalid_auth"})
                return self.answer({"ok": True, **ws.call(path[len("/api/"):], args)})
        except Refused as refusal:
            return self.answer({"ok": False, "error": str(refusal)})

    do_GET = do_POST = handle_any


def serve(port: int) -> int:
    Handler.workspace = Workspace(datetime.datetime.now().astimezone().date())
    try:
        httpd = ThreadingHTTPServer(("127.0.0.1", port), Handler)
    except OSError as error:
        raise SystemExit(f"chat: cannot listen on 127.0.0.1:{port}: {error} (TODAY_DEV_CHAT_PORT moves it)") from None
    print(f"chat: the stand-in workspace is on http://127.0.0.1:{port}, dated {Handler.workspace.day}", file=sys.stderr, flush=True)
    try:
        httpd.serve_forever()
    except KeyboardInterrupt:
        pass
    return 0


# ---------------------------------------------------------------- the command line

def env() -> dict:
    out = {}
    if ENV_FILE.exists():
        for line in ENV_FILE.read_text().splitlines():
            if "=" in line and not line.startswith("#"):
                name, _, value = line.partition("=")
                out[name.strip()] = value.strip()
    return out


def request(url: str, method: str = "GET", body=None, token: str = ""):
    """One JSON request: its status and what it answered."""
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    if token:
        req.add_header("Authorization", "Bearer " + token)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=60) as response:
            raw = response.read()
            return response.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as error:
        raw = error.read()
        try:
            return error.code, json.loads(raw)
        except ValueError:
            return error.code, raw.decode("utf-8", "replace")


class StandIn:
    """The running stand-in, as the command line reaches it."""

    def __init__(self, url: str):
        self.url = url.rstrip("/")

    def ask(self, path: str, body=None) -> dict:
        try:
            _, out = request(self.url + path, "POST" if body is not None else "GET", body)
        except (urllib.error.URLError, OSError) as error:
            raise SystemExit(f"chat: the stand-in is not answering on {self.url} ({error}); "
                             "start it with apps/today/dev/server.sh up") from None
        if not isinstance(out, dict) or not out.get("ok"):
            raise SystemExit("chat: %s" % ((out or {}).get("error") if isinstance(out, dict) else out))
        return out


class Server:
    """The dev server's API, with the day repository's token."""

    def __init__(self, url: str, token: str):
        self.url, self.token = url.rstrip("/"), token

    def call(self, method: str, path: str, body=None, query=None):
        url = self.url + path + ("?" + urllib.parse.urlencode(query) if query else "")
        return request(url, method, body, self.token)

    def get(self, kind: str, ident: str):
        status, body = self.call("GET", f"/api/v1/{kind}/{ident}")
        return body if status == 200 else None

    def write(self, method: str, kind: str, ident: str, properties: dict) -> None:
        status, body = self.call(method, f"/api/v1/{kind}/{ident}", {"properties": properties})
        if status not in (200, 201):
            raise SystemExit(f"chat: {method} {kind}/{ident}: {status} {json.dumps(body)[:600]}")

    def records(self, kind: str, properties: dict | None = None) -> list[dict]:
        out, after = [], None
        flt = {"kinds": [kind]}
        if properties:
            flt["properties"] = properties
        while True:
            query = {"filter": json.dumps(flt), "first": "500"}
            if after:
                query["after"] = after
            status, body = self.call("GET", "/api/v1/records", query=query)
            if status == 404:
                return out  # the repository does not hold this kind
            if status != 200:
                raise SystemExit(f"chat: list {kind}: {status} {json.dumps(body)[:400]}")
            out += body.get("records") or []
            after = body.get("cursor")
            if not after:
                return out


def instant(at: datetime.datetime) -> str:
    return at.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%fZ")


def accounts(server: Server) -> list[dict]:
    """The provider's accounts in this repository: none before `connect`,
    one after it."""
    return sorted(server.records(ACCOUNT), key=lambda r: r["id"])


def wait_for_sync(server: Server, account: str, done, failed_at=None, seconds: int = 180) -> dict:
    """The account once `done` says its sync is over. A sync that ends in an
    error stops the wait with the provider's own words; `failed_at` is the
    time of an error an earlier run left, which is not this run's."""
    deadline = time.time() + seconds
    props: dict = {}
    while time.time() < deadline:
        props = (server.get(ACCOUNT, account) or {}).get("properties") or {}
        if props.get("syncState") == "erroring" and props.get("syncErrorAt") != failed_at:
            raise SystemExit("chat: the provider's sync failed: %s" % props.get("syncError"))
        if done(props):
            return props
        time.sleep(1)
    raise SystemExit("chat: the provider's sync did not finish in %d seconds (%s)" % (seconds, props.get("syncStatus")))


def sync(server: Server) -> None:
    """Ask the provider for a sync now, and wait until it has served it."""
    held = accounts(server)
    if not held:
        raise SystemExit("chat: the provider has no account yet; apps/today/dev/chat.py connect")
    account, before = held[0]["id"], held[0]["properties"]
    asked = instant(datetime.datetime.now(datetime.timezone.utc))
    server.write("PATCH", ACCOUNT, account, {"syncRequestedAt": asked})
    wait_for_sync(server, account,
                  lambda p: p.get("syncRequestedAck") and p.get("syncRequestedAck") == p.get("syncRequestedAt"),
                  failed_at=before.get("syncErrorAt"))
    print("chat: synced, %d messages mirrored" % len(server.records(MESSAGE)))


def connect(server: Server, standin: StandIn, fresh: bool) -> None:
    """Point the dev server's Slack provider at the stand-in and mirror it.

    The provider package is added by server.sh, as the other packages are.
    This writes its settings (the token and the API base, a loopback address,
    which is the only kind the provider sends a token to besides Slack's own)
    and the account that turns the sync on, then waits for the first walk.
    The account says which day's stand-in it mirrors: against another day's,
    or with --fresh, it is removed, its mirror goes with it, and a new one
    is written UNDER ANOTHER ID. A mirrored row's id is derived from its
    account's, and a row put again under a purged account's id comes back as
    it was: the provider would find each conversation's old cursor on it and
    read only what is newer."""
    day = standin.ask("/__chat/healthz")["day"]
    if server.call("GET", "/api/v1/records", query={"filter": json.dumps({"kinds": [CONFIG]}), "first": "1"})[0] != 200:
        raise SystemExit("chat: the dev server does not hold the Slack provider; apps/today/dev/server.sh up adds it")
    label = "Chat stand-in, " + day
    held = accounts(server)
    if held and (fresh or len(held) > 1 or held[0]["properties"].get("displayName") != label):
        for account in held:
            status, body = server.call("DELETE", f"/api/v1/{ACCOUNT}/{account['id']}", query={"purge": "true"})
            if status not in (200, 204):
                raise SystemExit(f"chat: could not remove the account {account['id']}: {status} {json.dumps(body)[:300]}")
        held = []
    server.write("PUT", CONFIG, "default", {"userToken": TOKEN, "apiBase": standin.url})
    if not held:
        # The account's first write is what fires the provider's first walk.
        account = "dev-" + datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%d-%H%M%S")
        server.write("PUT", ACCOUNT, account, {"displayName": label, "enabledMessages": True, "enabledMembers": True,
                                               "backfillDepth": "all", "syncFrequency": "hourly"})
        wait_for_sync(server, account, lambda p: p.get("lastCompletedAt") and p.get("syncState") == "ok")
        print("chat: the provider mirrored %d conversations and %d messages from %s"
              % (len(server.records(CONVERSATION)), len(server.records(MESSAGE)), standin.url))
    else:
        sync(server)
    write_tasks(server, standin, quiet=True)


def date_words(at: datetime.datetime) -> str:
    """A moment as its date and time, "on Tuesday 1 December at 18:55": what
    is written into a record is read on a later day."""
    local = at.astimezone()
    return f"on {WEEKDAYS[local.weekday()]} {local.day} {MONTHS[local.month - 1]} at {local:%H:%M}"


def said_words(text: str) -> str:
    """A message as the day's check of a suggestion reads one: a tag as a
    name, and the owner's as "@you"."""
    names = {user_id(p): "you" if p == OWNER else name for p, name in PEOPLE.items()}
    return re.sub(r"<@(\w+)>", lambda m: "@" + names.get(m.group(1), m.group(1)), text)


def write_tasks(server: Server, standin: StandIn, quiet: bool = False) -> None:
    """The tasks made from mirrored messages: each names the message as its
    `origin` and when it was said as `originAt`. A suggested one carries the
    advice a check of it would have left. Written under ids of their own, so
    a second run writes the same records and leaves where each one stands;
    the day's wipe (seed.py) removes them with every other task."""
    keys = standin.ask("/__chat/keys")["keys"]
    mirrored = {r["properties"].get("ts"): r for r in server.records(MESSAGE)}
    if not any(ts in mirrored for ts in keys.values()):
        if not quiet:
            print("chat: this repository mirrors none of the stand-in's messages; apps/today/dev/chat.py connect")
        return
    lists = {r["properties"].get("name"): r["id"] for r in server.records(LIST)}
    contacts = {r["properties"].get("name"): r["id"] for r in server.records(CONTACT)}
    if quiet and not lists:
        return  # the day is not written yet; seed.py calls this again once it is
    now = instant(datetime.datetime.now(datetime.timezone.utc))
    written = 0
    for key, name, status, source, project, people, where, advice in TASKS:
        row = mirrored.get(keys[source])
        if row is None:
            continue
        said = datetime.datetime.fromtimestamp(int(keys[source].split(".")[0]), datetime.timezone.utc)
        who = people[0].split(" ")[0]
        quote = said_words(next(m[4] for c in CONVERSATIONS.values() for m in c["messages"] if m[0] == source))
        ident = str(uuid.uuid5(NAMESPACE, "task/" + key))
        origin = f"{MESSAGE}/{row['id']}"
        properties = {"name": name, "status": status, "priority": "none", "origin": origin, "originAt": row["properties"]["at"],
                      "description": f"{who} {where} {date_words(said)}: “{quote}”",
                      "people": [f"{CONTACT}/{contacts[p]}" for p in people if p in contacts]}
        if project in lists:
            properties["list"] = lists[project]
        if status == "proposed":
            properties["prioritySetBy"] = "assistant"
        if server.get(TASK, ident) is None:
            server.write("PUT", TASK, ident, properties)
        else:
            # Answered from the app since it was written, perhaps: where it
            # stands is the owner's, and a put may not move a state anyway.
            del properties["status"]
            server.write("PATCH", TASK, ident, properties)
        if advice:
            server.write("PUT", ADVICE, ident, {
                "task": f"{TASK}/{ident}", "answer": "task", "verdict": "show", "reason": advice, "quote": quote,
                "quoteFrom": origin, "waiting": f"{people[0]}, since {date_words(said)[3:].split(' at ')[0]}",
                "checkedAt": now, "checkedThrough": now})
        written += 1
    print(f"chat: wrote {written} tasks made from mirrored messages")


def read_words(text: str) -> str:
    """A kept message as a person reads it: a tag as a name, a web address
    out of its brackets, the three entities as their characters."""
    names = {user_id(p): name for p, name in PEOPLE.items()}

    def one(m):
        target, _, label = m.group(1).partition("|")
        if target.startswith("@"):
            return "@" + names.get(target[1:], label or target[1:])
        return label or target.lstrip("#!")
    return re.sub(r"<([^<>]+)>", one, text).replace("&lt;", "<").replace("&gt;", ">").replace("&amp;", "&")


def standin_url(port: int = 0) -> str:
    """Where the stand-in listens: the port given, TODAY_DEV_CHAT_PORT, what
    server.sh wrote into the env file, else the default."""
    port = port or int(os.environ.get("TODAY_DEV_CHAT_PORT") or 0)
    return "http://127.0.0.1:%d" % port if port else env().get("TODAY_DEV_CHAT") or "http://127.0.0.1:%d" % PORT


def day_tasks(url: str, token: str) -> None:
    """What seed.py calls once it has written the day: the tasks made from
    mirrored messages, where this repository mirrors the stand-in. A day
    seeded with no stand-in running is still a day, so nothing here stops
    the seed."""
    try:
        write_tasks(Server(url, token), StandIn(standin_url()), quiet=True)
    except SystemExit as stopped:
        print("%s; no tasks were made from chat messages" % stopped)


def show(conv: dict) -> None:
    kind = {"im": "direct conversation with " + conv["members"][-1], "group": "group conversation",
            "channel": "#" + conv["name"]}[conv["kind"]]
    print("%s  (%s, %s; %s)" % (conv["name"], conv["id"], kind, ", ".join(conv["members"])))
    for msg in conv["messages"]:
        at = datetime.datetime.fromtimestamp(int(msg["ts"].split(".")[0])).astimezone()
        inside = "    " if msg.get("thread_ts") not in (None, msg["ts"]) else ""
        posted = "  [posted through the API]" if msg.get("via") == "api" else ""
        print("  %s%s  %s  %s: %s%s" % (inside, msg["ts"], at.strftime("%a %d %b %H:%M"), msg["name"],
                                        read_words(msg["text"]), posted))


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("command", choices=["serve", "connect", "sync", "tasks", "list", "show", "say"])
    parser.add_argument("text", nargs="?", help="for say: what to say")
    parser.add_argument("--conversation", help="a channel (lantern), a person for a direct conversation (karim), or an id")
    parser.add_argument("--thread", help="for say: the ts of a message of the thread to say it in")
    parser.add_argument("--as", dest="who", help="for say: who says it (karim), one of the conversation's people")
    parser.add_argument("--port", type=int, help="the stand-in's port; TODAY_DEV_CHAT_PORT, else %d" % PORT)
    parser.add_argument("--fresh", action="store_true", help="for connect: remove the account and its mirror first")
    parser.add_argument("--server", help="the dev server; .dev/today-dev.env when absent")
    parser.add_argument("--token")
    args = parser.parse_intermixed_args()

    known = env()
    url = standin_url(args.port or 0)
    if args.command == "serve":
        return serve(urllib.parse.urlsplit(url).port or PORT)
    standin = StandIn(url)
    if args.command == "list":
        for conv in standin.ask("/__chat/list")["conversations"]:
            print("%-11s %-13s %2d messages  %s" % (conv["name"], conv["id"], len(conv["messages"]), ", ".join(conv["members"])))
        return 0
    if args.command in ("show", "say"):
        if not args.conversation:
            raise SystemExit("chat: say which conversation: --conversation lantern (apps/today/dev/chat.py list)")
        if args.command == "say":
            if not args.who or not args.text:
                raise SystemExit('chat: say takes who and what: --as karim "Any news?"')
            said = standin.ask("/__chat/say", {"conversation": args.conversation, "as": args.who, "text": args.text,
                                               "thread": args.thread or ""})
            print("chat: said in %s at %s" % (said["channel"], said["ts"]))
            return 0
        show(standin.ask("/__chat/show?" + urllib.parse.urlencode({"conversation": args.conversation})))
        return 0

    server_url, token = args.server or known.get("TODAY_DEV_SERVER"), args.token or known.get("TODAY_DEV_TOKEN")
    if not server_url or not token:
        raise SystemExit("chat: no server or token; run apps/today/dev/server.sh up, or pass --server and --token")
    if (urllib.parse.urlsplit(server_url).hostname or "") not in ("localhost", "127.0.0.1", "::1"):
        raise SystemExit(f"chat: {server_url} is not on this machine; the stand-in is for a dev server only")
    server = Server(server_url, token)
    if args.command == "connect":
        connect(server, standin, args.fresh)
    elif args.command == "sync":
        sync(server)
    else:
        write_tasks(server, standin)
    return 0


if __name__ == "__main__":
    sys.exit(main())
