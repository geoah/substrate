"""What one task rests on, suggested or open, read from the records: the packet a checker judges.

Input: {"preparation": "<id>", "task": "<kind>/<id>"}. Output: the task, what it was made from (the
thread, with what was said after it, the newest end of it first in the reading), what the calendar holds
with its people since, what was said since in later meetings and mails (`later`), the tasks that may
be the same thing, and the owner's last corrections. Where the message the task rests on, or something
said after it, is not in the packet, `incomplete` says so. `quietSince` is when anything was last said
where the task was made: the newest message of its thread, and where it was not made in a thread (a
direct conversation, a meeting, a tracker item) when it was said. It reads and writes nothing.

Since today 8 the packet also holds `pulls`, the pull requests the origin is, or that the origin's own
words or the task's own name and description name by address, each with its state and the owner's own
reviews submitted after the task was said, and none of them on a pull request the owner wrote (`mine`).
`ownCorrections`, what the owner said about this very task, among them their word that it is still
open (the reason `stillopen`, which the app writes when the owner says so of a task offered as done:
`advise` refuses `settled` on anything older than it); `sentByApp` on a message of the owner's
that an app posted in their name; and, where a part of the thread is not shown, `source.completeFrom`:
every message said there from that moment on is in the packet, so a claim that someone has been silent
since a message stands only for a message at or after it. A conversation is read up to now: what was
said right after the ask, and the newest end.

A MESSAGE'S `text` IS ITS OWN WORDS, AND NOTHING IT QUOTES. A mail carries what it quotes of earlier
mails apart, in `quoted`: every line that starts with ">", and everything from the line that introduces
the earlier mail on (a reply's "On ... wrote:", a forward's ruler, the header block another mail
program writes). The subject line of a reply or a forward is the thread's, not that mail's, and is
given apart too, in `subject`. A chat message carries the lines it quotes in `quoted` the same way.
What a quoted passage says was said by whoever wrote it first: every check that asks whether THIS
message said something reads `text` alone.

AN ANSWER IS OFTEN GIVEN SOMEWHERE ELSE (today 22, decision record 0385). A chat message of any
provider whose row names its conversation is read with what was said there around it (`chat_around`).
A task made from a calendar event is read as one made from that meeting's transcript. `later` holds the
passages of later meetings (`later_meetings`) and later mails from or to the requester (`later_mails`)
that bear on the task, three of each at most. A text longer than its share is cut around what the task
rests on (`around`), not at its start. And a mail that a program wrote to say a state is marked
`alert`: such a mail asks for nothing, and what it says is over only when a later one says so. Two mails
whose subjects differ in a number they name ("node 3", "node 5") are about two matters (`_matter`).

A MAIL STORED ONLY AS ITS OPENING HAS NO LINES LEFT. Where the store holds the opening a provider
shows and not the body, everything stands in one line, and "Thanks! > Done" kept "Done" among its
own words. So the cut is also made inside a line: at "On <date> ... wrote:" wherever it stands, with
a number between the two as a date has; and, in a text of one line, at a ">" that follows the end of
a sentence.

A MESSAGE A BOT OR AN APP WROTE IS MARKED `bot`, where it is not the owner's: the mirrored row names a
bot or an app, is of a bot's subtype, has no author, or its author is a bot. Nobody took anything on
in one.

A MEETING'S RECORD SAYS WHO SPEAKS, AND A ROOM IS NOT A PERSON (today 9). A transcript labels each
turn with who spoke, and some labels are a room, a site or a device with several people in it. For a
task made from one the packet says so: `source.speakers`, who speaks as the record labels them, with
`mine` on the owner's own name and `room` on a label that is no person; `source.rooms`, every room the
record names, also the ones its notes only give a step to ("Someone in Lantern (Lisbon, 2)");
`source.day`, the day the meeting was held, in the owner's zone; and `task.quoted`, under whose label
the words the task itself quotes stand in the record. The record cannot say who in a room spoke, so
`advise` keeps no claim that rests on a room's words. How a room is told from a person is `a_room`.

A THING SAID IN A MEETING WAS SAID WHEN THE MEETING BEGAN (today 9). A transcript's own `at` is when
its document was made, some minutes after the meeting or an hour. So `source.at` is the start of the
meeting the transcript names (`held_at`), and is left out where it names none, or one that starts
later than the document was made or more than twelve hours before it (another occurrence of its
series). A task whose maker stamped it with the document's own time is read
as said when the meeting began, or else when the task was written (`task.said`, and what `quietSince`
and every "since the task was said" count from), as `stamporigin` will stamp it.

WHAT THE OWNER SAID OF WHO HAS IT IS ONE FIELD, `ownerSays`: the newer of the owner's two words on this
task, "Waiting on <name>" (a correction with the reason `waiting`, whose text is the name as the owner
chose it) and "Give it to me" (`withme`), as {reason, name, at}; None where they said neither. A task
is with someone else by that word alone. Where the word is `waiting`, `answered` beside it names the
newest message that person wrote there since, with who wrote it and the day it was written on in the
owner's zone, and is absent where they have not written.

THAT PERSON IS TOLD AS LOOSELY AS NAMES ARE WRITTEN. The owner types "Dana", "Dr Reyes" or "Dana from
finance", and the thread has "Dana Reyes": the two are one person where they share any word of two
letters or more that is no title and no filler (mr, mrs, ms, dr, prof, from, at, the, of, and), case
and accents aside. And where the name is nobody's who wrote in the thread at all, the packet says so
(`ownerSays.unknown`) and ANY message said there since by someone else is the answer: a thing never
stays away because of how a name was typed.

WHO WROTE A MESSAGE IS NAMED AS THE MIRROR HAS THE PERSON (`by`, and a tag in a text): the chat
user's real name, else the name their profile shows, else the name of the contact the user maps to,
and the handle only where there is none. A mail's sender is the name the mail gives, else the contact
its address maps to, else the address.

EVERY CALL SERVES ONE PREPARATION. `preparation` is the id of the record `prepare` wrote and the agent
was delivered. It is read first, and the call is refused, with nothing else read, unless it is there, is
a check, was written within the last 24 hours, and lists this task among its `subjects`. So what a
crafted message can make the agent read is the tasks it was asked to check.

A REPLAY reads the store as it stood at an earlier moment. It is not an argument: the tool card does not
declare it, and a call's arguments arrive under `args`, so nothing an agent sends can ask for one. A
harness that runs this body itself hands `{"args": {...}, "replay": {"asOf": "<instant>"}}`, and with
`replay` there the preparation is not asked for.
"""

import datetime
import html
import math
import re

P = "providers.substrate.reamde.dev/"
EVENT, SERIES = P + "google/calendarevent", P + "google/calendarseries"
MAIL = P + "google/gmailmessage"
SLACK, SLACK_USER = P + "slack/message", P + "slack/user"
ADDRESS = P + "google/emailaddress"
GOOGLE_ACCOUNT, SLACK_ACCOUNT = P + "google/account", P + "slack/account"
PULL, REVIEW, CODE_ACCOUNT = P + "github/pullrequest", P + "github/review", P + "github/account"
CONTACT = "substrate.reamde.dev/core/contact"
TASK = "substrate.reamde.dev/tasks/task"
CORRECTION = "substrate.reamde.dev/today/correction"
KIND = "substrate.reamde.dev/core/kind"
PREPARATION = "substrate.reamde.dev/today/preparation"
PREFERENCE = "substrate.reamde.dev/today/preference"

try:
    from zoneinfo import ZoneInfo
except ImportError:  # no zone data: a day is read in UTC
    ZoneInfo = None
try:
    import unicodedata
except ImportError:  # no table of marks: a name is compared as it is written
    unicodedata = None

BOUND = datetime.timedelta(hours=24)   # how long a preparation may be acted on
TEXT = 1200              # characters of one message
MAIL_TEXT = 4000         # and of one mail, which says in one what a thread says in many
BREAK = "[…]"            # between two parts of one record that are not next to each other in it
REPLIES = 60             # the newest replies of a thread that are read
DIRECT = 40              # the newest messages of a direct conversation's window
MAILS = 20               # the newest mails of a thread
SHOWN = 20000            # characters of one thread's messages that are shown, the newest kept
BEFORE = datetime.timedelta(hours=2)
SOON = datetime.timedelta(days=10)   # the meetings held this soon after it are searched before any later one
# What a chat's row calls the conversation it was said in, whichever provider mirrors it.
ROOMS = ("chat", "channel", "conversation", "room")
MEETINGS_READ = 20       # records of meetings held since that are searched
LATER_MEETINGS = 3       # and the passages of them that are shown
LATER_MAILS = 3          # later mails that are shown
LATER_TEXT = 1200        # characters of one of either
CALENDAR_AHEAD = datetime.timedelta(days=21)
MAX_TAGS = 6             # chat tags of one message that are read as names
MAX_TAGS_IN_ALL = 30     # and of one packet
FIRST = 12               # messages right after the ask that a long conversation keeps
OWN_SAID = 8             # and of the owner's own after it, the first of them
MAX_PULLS = 3            # pull requests the origin is or names that are read
REVIEWS = 6              # the owner's own reviews of them that are read, the newest first
REVIEW_TEXT = 240        # characters of one review's own words
OWN = 6                  # the task's own corrections that are read, the newest first
CORRECTIONS = 10         # the owner's last corrections of a suggestion that are handed on
CORRECTIONS_READ = 100   # and the newest among which they are chosen
# The owner's two words on who has a task: the newer of them is the one that stands.
WORDS = ("waiting", "withme")
# In a name as the owner types one, the words that are no part of it: a title, or a word that
# joins the name to where the person is from.
NOT_A_NAME = frozenset("mr mrs ms dr prof from at the of and".split())
QUOTED_TEXT = 1200       # characters of what one chat message quotes
DAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December")
# A word for a place, in round brackets after a room's name ("Mesa (4th floor)") or in the name itself.
PLACE_WORD = re.compile(r"(?i)(?<![\w'])(?:room|office|floor|building|campus|hq|studio|lab|suite)(?![\w'])")
# A site's code in those brackets: letters, then parts joined by hyphens, the last of them three
# digits or more ("lis-eu-0412").
SITE_CODE = re.compile(r"(?i)^[a-z]+(?:-[a-z0-9]+)*-\d{3,}$")
# A calendar writes a room it books as building, floor and name with hyphens between them, and the
# seats in brackets ("Lisbon-2-Juniper (4)"): the name is what follows the floor.
BUILT = re.compile(r"^.+?-(?:[A-Za-z]?\d{1,3}[A-Za-z]?|[A-Za-z]{1,2})-(?=\S)(.+)$")
# A person a meeting's notes list with their address: "[Ada Park](mailto:ada@example.com)".
LISTED = re.compile(r"\[([^\[\]\n]{2,80})\]\(mailto:[^)\s]+\)")
SPEAKERS = 40            # the speakers of one meeting that are listed, and its rooms
# Before a colon in a meeting's notes, the words that head a part of them and are nobody.
NOT_A_SPEAKER = frozenset(("tip note notes summary decision decisions action actions agenda attendees invited attachments date time topic "
                           "update updates question answer context goal goals status link links source todo re fwd ps nb warning important "
                           "details overview background transcript").split()) | {"next steps", "action items", "key points", "open questions",
                                                                                 "follow up", "follow ups", "meeting records"}
# A word of a person's name that is written without a capital.
PARTICLES = frozenset("von van de del della der den ter da di dos das du la le el al bin ibn st".split())
# What a task's own words quote: between straight quotation marks, or curly ones.
SAID = re.compile(r"\"([^\"\n]{1,300})\"|\u201c([^\u201d\n]{1,300})\u201d")
# The subject an alert has, whichever program sends it: its state in brackets or before a colon.
ALERT = re.compile(r"(?i)^\s*(?:\[(?:firing|resolved|alert|alerting|warning|critical|error|ok|recovery|problem)(?:[:\s]\s*\d+)?(?:,\s*[a-z]+:\s*\d+)*\]|"
                   r"(?:alert|warning|critical|resolved|problem|recovery):)|:\s*alerts?\s*$")
# A state people write before a colon too: it makes an alert only of a mail from an address no person has.
STATE = re.compile(r"(?i)^\s*(?:urgent|fixed|error|ok|down|up):")
MACHINE = re.compile(r"(?i)^[^@]*(?:alert|monitor|no-?reply|notif)[^@]*@")
# Words a task's name is made of that say nothing of what it is about.
COMMON = frozenset(("about after also answer approve before check confirm create does done down from give have into just look make need "
                    "meeting next notes over please prepare provide reply review send share some take that the them then there these they this today tomorrow "
                    "update verify want week were what when where which will with work write your").split())
QUOTED = 4               # passages a task quotes that are looked for in its meeting's record
# Two clocks: a meeting may start this long after its own notes say they were made and still be theirs.
STARTS_BEFORE = datetime.timedelta(minutes=5)
# And notes are made within this long of when their meeting began. A transcript may name another
# occurrence of its series, a cancelled one of a week before: these words were not said then.
HELD_WITHIN = datetime.timedelta(hours=12)
# A pull request's page address, wherever its code host is: it is matched against the mirrored pull
# requests by their own page address, so an address that is not one finds nothing.
PULL_URL = re.compile(r"https?://[^\s<>|\"'()\[\]]+/pull/\d+")
# The reads of one run that failed, by the host that made them, so the packet can say so.
_FAILED = {}


def _at(host, text):
    if not isinstance(text, str) or not text:
        return None
    try:
        return host.observed.parse_instant(text)
    except ValueError:
        return None


def _iso(at):
    return at.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _read(host, call, *args, **kwargs):
    try:
        return call(*args, **kwargs)
    except Exception as error:  # noqa: BLE001
        if "unknown type" not in str(error) and "not found" not in str(error):
            host.log("evidence: a read failed: %s" % str(error)[:200])
            _FAILED.setdefault(id(host), []).append(str(error)[:80])
        return None


def _list(host, kinds, where=None, limit=200, order=None):
    out, after = [], None
    while len(out) < limit:
        page = _read(host, host.records.list, kinds, where=where, first=min(200, limit - len(out)), after=after, order=order)
        rows = (page or {}).get("records") or []
        if not rows:
            break
        out.extend(rows)
        cursor = page.get("cursor")
        # A cursor that did not move would ask for the same page until the budget ends.
        if not cursor or cursor == after:
            break
        after = cursor
    return out


def _get(host, path, cache):
    if not path:
        return None
    if path not in cache:
        kind, _, rid = path.rpartition("/")
        cache[path] = _read(host, host.records.get, kind, rid)
    return cache[path]


def _ref(value):
    return value.get("ref") if isinstance(value, dict) else None


def bound(host, args, path, now):
    """Why this call is refused, or None. Every call serves one preparation `prepare` wrote: it is
    there, it is a check, it is less than a day old, and this task is one of its subjects."""
    rid = args.get("preparation")
    if not isinstance(rid, str) or not rid.strip():
        return "pass `preparation`: the id of the preparation record this run was delivered"
    try:
        asked = host.records.get(PREPARATION, rid.strip().rpartition("/")[2])
    except Exception:  # noqa: BLE001
        asked = None
    if asked is None:
        return "no such preparation"
    props = asked.get("properties") or {}
    if props.get("reason") != "check":
        return "that preparation is not a check of suggested tasks"
    made = _at(host, asked.get("createdAt"))
    if made is None or now - made > BOUND:
        return "that preparation is more than 24 hours old"
    if not path or path not in [_ref(subject) or subject for subject in props.get("subjects") or []]:
        return "the task is not one that preparation names"
    return None


def _clean(text, cap=TEXT):
    text = re.sub(r"[ \t\r\f\v]+", " ", text or "")
    text = re.sub(r"\n\s*\n+", "\n", text).strip()
    return text if len(text) <= cap else text[:cap].rstrip() + " …"


def _plain(word):
    """A word as two texts are compared by it: in lower case, and its first six letters, so "matrix"
    is "matrices" near enough, and "encrypt" is "encryption"."""
    return word.lower()[:6]


def telling(text, but=()):
    """The words of a text that tell what it is about: of four letters or more (or with a digit),
    none that a task is commonly begun with and none of `but`, as `_plain` compares them."""
    left = {_plain(w) for w in but}
    return {_plain(w) for w in re.findall(r"[^\W_]+", text if isinstance(text, str) else "")
            if (len(w) > 3 or any(c.isdigit() for c in w)) and w.lower() not in COMMON and _plain(w) not in left}


def around(text, cap, spots):
    """A long text cut around what it is read for: `spots` are looked for in it, and the parts that
    hold the first three found are kept, in the text's order, with BREAK between two that are not
    next to each other. Its opening where none is there. Answers the text, and whether what is
    shown is whole or holds a spot."""
    if len(text) <= cap:
        return text, True
    low, found = text.lower(), []
    for spot in spots:
        at = low.find(spot.lower()) if spot else -1
        if at >= 0 and not any(abs(at - other) < 40 for other in found):
            found.append(at)
    if not found:
        return _clean(text, cap), False
    each, parts = cap // len(found[:3]), []
    for at in sorted(found[:3]):
        start = max(0, min(at - each // 3, len(text) - each))
        end = start + each
        if parts and start <= parts[-1][1]:
            parts[-1][1] = max(end, parts[-1][1])
        else:
            parts.append([start, end])
    out = []
    for start, end in parts:
        # A part begins and ends where words do.
        start = text.find(" ", start) + 1 if start and " " in text[start:end] else start
        end = text.rfind(" ", start, end) if end < len(text) and " " in text[start:end] else end
        out.append(text[start:end].strip())
    return ("\n%s\n" % BREAK).join(out), True


def spots_of(task, owner):
    """What a long message is cut around, the surest first: the words the task quotes, the owner's
    name and tag, and the words that tell what the task is about, the longest first."""
    quoted = [straight or curly for straight, curly in SAID.findall(task.get("description") or "")]
    tags = ["<@%s" % uid for uid in sorted(owner["slack_user_ids"])]
    name = [owner["name"].split()[0]] if owner["name"] else []
    return [q[:40] for q in quoted] + tags + name + sorted(telling(task.get("name")), key=lambda w: (-len(w), w))


def _name(record):
    props = (record or {}).get("properties") or {}
    given, family = (props.get("givenName") or "").strip(), (props.get("familyName") or "").strip()
    name = (props.get("realName") or props.get("name") or "").strip()
    if name and any(c.isupper() for c in name):
        return name
    if given or family:
        return (given + " " + family).strip()
    return name or (props.get("title") or "").strip()


def _person(host, record, cache):
    """A chat user by the name the mirror has for the person: their real name; else the name their
    profile shows; else the name of the contact the user maps to; and the handle only where there is
    none of those. A real or shown name that only repeats the handle is no name: a workspace writes
    the handle there for someone who never gave one."""
    props = (record or {}).get("properties") or {}
    profile = props.get("profile") if isinstance(props.get("profile"), dict) else {}
    handle = (props.get("name") or "").strip()
    real = (props.get("realName") or profile.get("realName") or "").strip()
    if not real:
        real = ((profile.get("firstName") or "").strip() + " " + (profile.get("lastName") or "").strip()).strip()
    shown = (profile.get("displayName") or "").strip()
    for name in (real, shown):
        if name and name.lower() != handle.lower():
            return name
    return _name(_get(host, _ref(props.get("contact")), cache)) or handle


def _sender(host, sender, cache):
    """Who a mail is from, by name: the name the mail itself gives; else the name of the contact its
    address maps to; else the address."""
    name, address = (sender.get("name") or "").strip(), sender.get("value") or ""
    if name or not isinstance(address, str) or not address:
        return name or "someone"
    key = "address:" + address.lower()
    if key not in cache:
        cache[key] = None
        for row in _list(host, [ADDRESS], {"address": {"eq": address.lower()}}, limit=2):
            contact = _name(_get(host, _ref((row.get("properties") or {}).get("contact")), cache))
            if contact:
                cache[key] = contact
                break
    return cache[key] or address


MENTION = re.compile(r"<@([A-Z0-9]+)(?:\|[^>]*)?>")


def _mentions(host, text, cache, owner_users, names=None, owner_user_ids=None):
    """A chat tag as a name: "@Ana Lima", and "@you" for the owner, so a reader can tell who was asked.
    The owner's own tags always resolve to "@you" first; of the remaining people tagged, the first
    MAX_TAGS in one text are looked up, and MAX_TAGS_IN_ALL in one packet; a tag past either reads
    "@someone". The names of the people tagged, the owner apart, are added to `names` where one is
    handed."""
    tagged = []

    def name(match):
        tag = match.group(1)
        if owner_user_ids and tag in owner_user_ids:
            return "@you"
        key = "tag:" + tag
        if tag not in tagged:
            tagged.append(tag)
        if tagged.index(tag) >= MAX_TAGS:
            return "@someone"
        if key not in cache:
            if sum(1 for k in cache if k.startswith("tag:")) >= MAX_TAGS_IN_ALL:
                return "@someone"
            rows = _list(host, [SLACK_USER], {"userId": {"eq": tag}}, limit=1)
            cache[key] = rows[0] if rows else None
        row = cache[key]
        if row is None:
            return "@someone"
        if SLACK_USER + "/" + row["id"] in owner_users:
            return "@you"
        who = _person(host, row, cache)
        if who and names is not None and who not in names:
            names.append(who)
        return "@" + (who or "someone")
    return MENTION.sub(name, text or "")


def owner_of(host, cache):
    """The owner's addresses, contacts and chat identities, read off their connected accounts. An
    attendee marked `self` is not trusted for this: on a calendar someone shared, it is that person."""
    owner = {"contacts": set(), "users": set(), "slack_user_ids": set(), "emails": set(), "name": None}
    for account in _list(host, [GOOGLE_ACCOUNT], limit=10):
        email = ((account.get("properties") or {}).get("email") or "").lower()
        if not email:
            continue
        owner["emails"].add(email)
        for address in _list(host, [ADDRESS], {"address": {"eq": email}}, limit=2):
            contact = _ref((address.get("properties") or {}).get("contact"))
            if contact:
                owner["contacts"].add(contact)
    for account in _list(host, [SLACK_ACCOUNT], limit=10):
        user = _ref((account.get("properties") or {}).get("user"))
        if user:
            owner["users"].add(user)
            row = _get(host, user, cache) or {}
            uid = (row.get("properties") or {}).get("userId")
            if isinstance(uid, str) and uid:
                owner["slack_user_ids"].add(uid)
            contact = _ref((row.get("properties") or {}).get("contact"))
            if contact:
                owner["contacts"].add(contact)
    for contact in sorted(owner["contacts"]):
        name = _name(_get(host, contact, cache))
        if name and (owner["name"] is None or len(name) > len(owner["name"])):
            owner["name"] = name
        for user in _list(host, [SLACK_USER], {"contact": {"eq": contact}}, limit=5):
            owner["users"].add(SLACK_USER + "/" + user["id"])
            uid = (user.get("properties") or {}).get("userId")
            if isinstance(uid, str) and uid:
                owner["slack_user_ids"].add(uid)
    return owner


def _said(row):
    return ((row.get("properties") or {}).get("at") or "", row["id"])


def chat_quoted(text):
    """A chat message as (its own words, the lines it quotes). A quoted line starts with ">", which
    the chat's own markup writes "&gt;", and three of them quote everything to the message's end."""
    mine, theirs, rest = [], [], False
    for line in (text if isinstance(text, str) else "").split("\n"):
        mark = re.match(r"\s*((?:&gt;|>)+)", line)
        if rest or mark:
            theirs.append(line)
            rest = rest or len(re.findall(r"&gt;|>", mark.group(1))) >= 3
        else:
            mine.append(line)
    return "\n".join(mine), "\n".join(theirs)


def _message(host, row, cache, owner, spots=()):
    props = row.get("properties") or {}
    author = _ref(props.get("user"))
    mine = author in owner["users"]
    writer = _get(host, author, cache)
    # Its own words, apart from the lines it quotes: what a quoted line says, someone else said.
    own, quoted = chat_quoted(props.get("text") or props.get("title"))
    # The text is cut to its cap first, so the tags that are looked up are the ones that are shown.
    whole = _clean(own, 10 ** 9)
    text, found = around(whole, TEXT, spots)
    tagged = []
    # A post with no author (a webhook's) carries the only name it has.
    by = _person(host, writer, cache) or (props.get("username") or "").strip() or "someone"
    out = {"at": props.get("at"), "by": "the owner" if mine else by, "mine": mine,
           "text": _mentions(host, text, cache, owner["users"], tagged, owner.get("slack_user_ids")), "path": row["kind"] + "/" + row["id"], "url": props.get("permalink"),
           "reactions": [r.get("name") for r in props.get("reactions") or [] if any(_ref(u) in owner["users"] for u in r.get("users") or [])]}
    if not found:
        out["cut"] = True
    if quoted.strip():
        out["quoted"] = _mentions(host, _clean(quoted, QUOTED_TEXT), cache, owner["users"], owner_user_ids=owner.get("slack_user_ids"))
    # A bot or an app wrote it: the row names a bot or an app, is of a bot's subtype, has no author,
    # or its author is a bot. Said of other people's messages; an app that posts in the owner's
    # name is below.
    about = (writer or {}).get("properties") or {}
    if not mine and (props.get("bot") or props.get("appId") or str(props.get("subtype") or "").startswith("bot_")
                     or about.get("isBot") or about.get("isAppUser") or not author):
        out["bot"] = True
    # Who the message tags, by the names the mirror has for them: a line that asks "@Ben Ortiz" asks
    # the person a later check knows by that name.
    if tagged:
        out["tagged"] = tagged
    # A message that carries an app's id was posted by that app in the author's name: an agent of the
    # owner's, or their day planner sending what they wrote. It is still theirs, and the packet says so.
    if mine and props.get("appId"):
        out["sentByApp"] = True
    return out


def unhtml(text):
    """A chat text a mirror keeps as markup, as its reader sees it: a link by its words, a tag gone."""
    if not isinstance(text, str) or not re.search(r"</?[a-zA-Z][^<>]*>|&(?:#\d+|[a-z]+);", text):
        return text
    text = re.sub(r"(?i)<br\s*/?>|</(?:p|div|li|blockquote)>", "\n", text)
    return html.unescape(re.sub(r"</?[a-zA-Z][^<>]*>", "", text))


def _chat_message(host, row, cache, owner, spots):
    """A message of any other chat, in the shape a Slack one has: who wrote it by the name the row
    gives, or the name of the person its author maps to, whether it is the owner's (`isSender`, or
    an author who is one of the owner's contacts), its own words, the lines it quotes, and the
    message it answers where the row names one."""
    props = row.get("properties") or {}
    author = _get(host, next((_ref(props.get(name)) for name in ("sender", "user", "author") if _ref(props.get(name))), None), cache)
    about = (author or {}).get("properties") or {}
    mine = props.get("isSender") is True or about.get("isSelf") is True or _ref(about.get("contact")) in owner["contacts"]
    own, quoted = chat_quoted(unhtml(props.get("text")))
    text, found = around(_clean(own, 10 ** 9), TEXT, spots)
    shown = props.get("senderName")
    out = {"at": props.get("at"), "by": "the owner" if mine else (shown.strip() if isinstance(shown, str) and shown.strip() else _person(host, author, cache) or "someone"),
           "mine": mine, "text": text, "path": row["kind"] + "/" + row["id"]}
    answers = next((_ref(props.get(name)) for name in ("linkedMessage", "replyTo", "parent") if _ref(props.get(name))), None)
    if answers:
        out["answers"] = answers
    if not found:
        out["cut"] = True
    if quoted.strip():
        out["quoted"] = _clean(quoted, QUOTED_TEXT)
    if not mine and about.get("isBot"):
        out["bot"] = True
    return out


def _size(row):
    return min(len((row.get("properties") or {}).get("text") or ""), TEXT)


def _fit(rows, always, reserved=()):
    """The rows whose words fit in SHOWN, in time order: the newest are kept, and the ones in
    `always` (the first of the thread, and what the task was made from) whatever the room. The ones
    in `reserved` are kept too, and their words are counted before the newest take what is left."""
    kept, full = [], False
    used = sum(_size(row) for row in rows if row["id"] in reserved and row["id"] not in always)
    for row in sorted(rows, key=_said, reverse=True):
        size = _size(row)
        if row["id"] in always or row["id"] in reserved:
            kept.append(row)
        elif not full and used + size <= SHOWN:
            kept.append(row)
            used += size
        else:
            full = True
    return sorted(kept, key=_said)


def _whole_from(host, newest, shown, partial, as_of):
    """Since when everything said is shown, where a part is not: the oldest message of the unbroken
    newest run that is shown. `newest` is what the newest-first read answered, in that order. None
    where nothing was left out."""
    if not partial:
        return None
    have, since = {row["id"] for row in shown}, None
    for row in newest:
        at = _at(host, (row.get("properties") or {}).get("at"))
        if row["id"] not in have or at is None:
            break
        since = at
    return _iso(since if since is not None else as_of)


def said_around(host, kind, name, origin, owners, as_of, only=None):
    """What was said in the conversation a chat message is in (`name`, what its row calls it), from
    two hours before it up to now, of the messages `only` holds. Where that is more than DIRECT, the
    FIRST said right after the ask and the owner's own OWN_SAID after it (`owners`, how the rows tell
    them) are kept with the newest: an ask is most often answered by the next thing said, or by the
    owner some time later, and who has been silent since is told at its end. Answers the rows, the
    newest of them as they were read, the ones to keep, and whether more was said."""
    room, at = dict(only or {}, **{name: {"eq": _ref(origin["properties"].get(name))}}), _at(host, origin["properties"].get("at"))
    window = _list(host, [kind], dict(room, at={"gte": _iso(at - BEFORE), "lt": _iso(as_of)}), limit=DIRECT + 1, order="at:desc")
    if len(window) <= DIRECT:
        return window, window, [], False
    newest = window[:DIRECT - FIRST - OWN_SAID]
    held, since, kept = {r["id"] for r in newest} | {origin["id"]}, dict(room, at={"gte": _iso(at), "lt": _iso(as_of)}), []
    for where, most in [(since, FIRST)] + ([(dict(since, **owners), OWN_SAID)] if owners else []):
        # One more than are kept, since the ask itself may be the first of them.
        rows = [r for r in _list(host, [kind], where, limit=most + 1, order="at") if r["id"] not in held][:most]
        held.update(r["id"] for r in rows)
        kept += rows
    # Room neither of them takes goes to the newest.
    newest = window[:DIRECT - len(kept)]
    kept = [r for r in kept if r["id"] not in {row["id"] for row in newest}]
    return newest + kept, newest, kept, True


def slack_thread(host, origin, cache, owner, as_of, spots=()):
    """The thread a Slack message is in: its first message, the message the task was made from, and
    the newest REPLIES of it, in time order. Where nobody answered it in a thread, what was said in
    the same conversation around it (`said_around`). Answers where it was said, the messages, how
    many of the thread are not shown, what to say of the read where what was said after the ask is
    not whole, whether it is a thread, and since when everything said is shown where a part is not."""
    props = origin.get("properties") or {}
    path = origin["kind"] + "/" + origin["id"]
    at = _at(host, props.get("at"))
    root = _ref(props.get("parent")) or path
    opener = _get(host, root, cache) if root != path else origin
    first = opener or origin
    rows, unread, notes, newest, kept, more = [], 0, [], [], [], False
    threaded = bool((first.get("properties") or {}).get("replyCount")) or root != path
    if threaded:
        # The newest end is read: what settles a thread is said at its end, not at its start.
        replies = [r for r in _list(host, [SLACK], {"parent": {"eq": root}, "at": {"lt": _iso(as_of)}}, limit=REPLIES + 1, order="at:desc")
                   if r["id"] != first["id"]]
        rows, newest = replies[:REPLIES], replies[:REPLIES]
        count = (first.get("properties") or {}).get("replyCount")
        unread = max((count if isinstance(count, int) and not isinstance(count, bool) else 0) - len(rows), 1 if len(replies) > REPLIES else 0)
        if opener is None:
            notes.append("thread: its first message could not be read")
    elif _ref(props.get("channel")) and at is not None:
        owners = {"user": {"in": sorted(owner["users"])}} if owner["users"] else None
        # A reply in somebody else's thread is no part of the conversation around this message.
        rows, newest, kept, more = said_around(host, SLACK, "channel", origin, owners, as_of, {"parent": {"exists": False}})
    have = {r["id"] for r in rows}
    for must in (first, origin):
        if must["id"] not in have:
            have.add(must["id"])
            rows.append(must)
            if threaded and must is not first:
                unread = max(unread - 1, 0)  # a reply past the ones read, shown all the same
    shown = _fit(rows, {first["id"], origin["id"]}, {r["id"] for r in kept})
    omitted = unread + len(rows) - len(shown)
    since = _whole_from(host, newest, shown, bool(omitted) or more, as_of)
    notes += missing(host, at, since, "thread" if threaded else "conversation")
    where = "a direct message" if props.get("channelType") == "im" else "a group direct message" if props.get("channelType") == "mpim" else "a channel"
    return where, [_message(host, r, cache, owner, spots) for r in shown], omitted, notes, threaded, since


def missing(host, at, since, what):
    """What to say of a read where a part of what was said after the ask is not shown. What was said
    before it and is not shown is nothing to say: the ask, and what became of it, are there."""
    whole = _at(host, since)
    if whole is None or (at is not None and whole <= at):
        return []
    return ["%s: not everything said between the ask and %s is shown" % (what, since)]


def chat_around(host, origin, name, cache, owner, as_of, spots=()):
    """What was said around a message of any chat whose row names its conversation (`name`), in the
    shape `slack_thread` answers. Such a chat has no threads: `threaded` is always false."""
    kind, props = origin["kind"], origin.get("properties") or {}
    owners = {"isSender": {"eq": True}} if isinstance(props.get("isSender"), bool) else None
    rows, newest, kept, more = said_around(host, kind, name, origin, owners, as_of)
    rows = [r for r in rows if (r.get("properties") or {}).get("text") and not r["properties"].get("isDeleted")]
    if origin["id"] not in {r["id"] for r in rows}:
        rows.append(origin)
    shown = _fit(rows, {origin["id"]}, {r["id"] for r in kept})
    partial = more or len(shown) < len(rows)
    newest = [r for r in newest if r["id"] in {row["id"] for row in rows}]
    since = _whole_from(host, newest, shown, partial, as_of)
    notes = missing(host, _at(host, props.get("at")), since, "conversation")
    room = (_get(host, _ref(props.get(name)), cache) or {}).get("properties") or {}
    title = next((room.get(key) for key in ("chatTitle", "title", "name") if isinstance(room.get(key), str) and room.get(key).strip()), "")
    where = "a direct message" if room.get("type") in ("single", "direct", "dm", "im") else ("a group chat: " + _clean(title, 80)).rstrip(": ")
    return where, [_chat_message(host, r, cache, owner, spots) for r in shown], len(rows) - len(shown), notes, False, since


def _names(entries, owner):
    """Who a mail was sent or copied to, by name, and "you" for the owner. An address that takes no
    reply is nobody: a code host copies its mails to "Review requested <review_requested@noreply...>"."""
    out = []
    for entry in entries or []:
        value = (entry.get("value") or "") if isinstance(entry, dict) else ""
        if not isinstance(entry, dict) or (isinstance(value, str) and re.search(r"(?i)no-?reply", value)):
            continue
        out.append("you" if isinstance(value, str) and value.lower() in owner["emails"] else (entry.get("name") or value or "someone"))
    return out[:12]


def _label(host, label, cache):
    """A mail's label by the provider's own name for it ("SENT", "INBOX"): the last part of what
    the row holds, or what the label's record says where that is only an id."""
    path = _ref(label)
    last = re.sub(r"^.*[^A-Za-z]", "", str(path or label))
    if not path or last.isupper():
        return last
    props = (_get(host, path, cache) or {}).get("properties") or {}
    return str(props.get("labelId") or props.get("name") or last)


def _mail(host, row, cache, owner, spots=(), cap=MAIL_TEXT, direct_reply=False):
    """One mail: who sent it, whether it is the owner's, who it went to, and ITS OWN NEW WORDS, WITH
    WHAT IT QUOTES APART. What a reply or a forward carries of earlier mails was said by them: a
    forward of "Done, sent the deck" says "FYI" and nothing more. The subject line of a reply or a
    forward is the thread's too, so it is no part of the text. Where the store holds no body, its
    words are the opening its provider shows. `alert` is on one a program wrote to say a state."""
    p = row.get("properties") or {}
    sender = (p.get("from") or [{}])[0]
    address = sender.get("value") or ""
    labels = {"SENT"} if direct_reply else {_label(host, label, cache) for label in p.get("labels") or p.get("labelIds") or []}
    owners = isinstance(address, str) and address.lower() in owner["emails"]
    subject = (p.get("subject") or "").strip()
    # A mail from the owner's own address to that address alone is a program's where it is under a
    # name that is not the owner's, or under none and with an alert's subject: a server of theirs
    # that mails them through their account.
    shown, sent_to = (sender.get("name") or "").strip(), _names((p.get("to") or []) + (p.get("cc") or []), owner)
    program = owners and set(sent_to) <= {"you"} and (not _one_person(shown, owner["name"]) if shown and owner["name"] else bool(ALERT.search(subject)))
    own, quoted = split_quoted(p.get("body") or p.get("snippet") or "")
    # A subject shared with a request cannot itself prove that the owner answered it.
    carried = direct_reply or bool(REPLY.match(subject))
    whole = _clean(("" if carried else subject + "\n") + own, 10 ** 9)
    text, found = around(whole, cap, spots)
    mail = {"at": p.get("at"), "by": (owner["name"] or address) if direct_reply else _sender(host, sender, cache),
            "mine": not program and (owners or bool(sender.get("self")) or "SENT" in labels),
            "to": _names(p.get("to"), owner), "cc": _names(p.get("cc"), owner),
            "text": text, "path": row["kind"] + "/" + row["id"]}
    if not found:
        mail["cut"] = True
    if carried:
        mail["subject"] = _clean(subject, 200)
    # What it quotes is shown in the room its own words leave, and in a little whatever they leave.
    if _clean(quoted):
        mail["quoted"] = _clean(quoted, max(cap - len(text), 400))
    if program or ALERT.search(subject) or (STATE.match(subject) and isinstance(address, str) and MACHINE.match(address)):
        mail["alert"] = True
    return mail


def mail_thread(host, origin, owner, as_of, cache, spots=()):
    """The mail thread: its newest MAILS up to now, in time order, and always the mail the task was
    made from, each with who it was sent and copied to. A mail that names no thread is read alone."""
    props = origin.get("properties") or {}
    # The mirror names a mail's thread by reference; an earlier version of it by `threadId`.
    thread = _ref(props.get("thread"))
    where = {"thread": {"eq": thread}} if thread else ({"threadId": {"eq": props["threadId"]}} if props.get("threadId") else None)
    rows, notes, openings, newest, more = [origin], [], 0, [], False
    if where is not None:
        where["at"] = {"lte": _iso(as_of)}
        found = _list(host, [MAIL], where, limit=MAILS + 1, order="at:desc")
        rows, newest = found[:MAILS], found[:MAILS]
        more = len(found) > MAILS
        if origin["id"] not in {r["id"] for r in rows}:
            rows.append(origin)
    asked, out = _at(host, props.get("at")), []
    for row in sorted(rows, key=_said):
        p = row.get("properties") or {}
        when = _at(host, p.get("at"))
        if when is not None and when > as_of:
            continue
        # A mail stored only by its opening is said of the read, from the mail the task was made from on.
        if not p.get("body") and p.get("snippet") and (asked is None or when is None or when >= asked):
            openings += 1
        out.append(_mail(host, row, cache, owner, spots))
    # The newest mails are kept inside SHOWN, and always the one the task was made from.
    used, kept = 0, []
    for mail in reversed(out):
        size = len(mail["text"]) + len(mail.get("quoted") or "")
        if mail["path"] == origin["kind"] + "/" + origin["id"] or used + size <= SHOWN:
            kept.append(mail)
            used += size
    if openings:
        notes.append("mail: only the opening of %d %s is stored, not %s" % (openings, "mail" if openings == 1 else "mails", "its words" if openings == 1 else "their words"))
    # Since when every mail of the thread is shown, where some are not: the unbroken newest run.
    since = None
    if more or len(kept) < len(out):
        have, since = {mail["path"] for mail in kept}, _iso(as_of)
        for row in newest:
            when = _at(host, (row.get("properties") or {}).get("at"))
            if row["kind"] + "/" + row["id"] not in have or when is None:
                break
            since = _iso(when)
    return list(reversed(kept)), missing(host, asked, since, "mail thread") + notes, since


def spot_of(quote, text):
    """Where a quote begins in a record, by its first six words with up to two others between them,
    or -1: a transcript writes the "um" and the word said twice that a quote of it leaves out."""
    words = re.findall(r"[^\W_]+(?:'[^\W_]+)*", _level(quote))[:6]
    found = re.search(r"(?i)\b%s\b" % r"(?:\W+[\w']+){0,2}?\W+".join(map(re.escape, words)), text) if len(words) > 2 else None
    return found.start() if found else -1


def passage(text, hint, cap=2400, names=(), words=()):
    """Of a transcript, in this order: the part around the words the task quotes; the turns that name
    the owner, which half the room is kept for; where no quote was found, the turns that hold the
    task's own words; its next steps. Its opening where none of those is found. Answers the passage,
    and whether the part the task came from was found."""
    plain = unmarked(text)
    turns = re.split(r"\n\s*\n", plain)
    parts, used, found = [], 0, False
    for quote in (straight or curly for straight, curly in SAID.findall(hint or "")):
        spot = spot_of(quote, plain)
        if spot >= 0:
            parts.append(plain[max(0, spot - 300):spot + max(700, len(quote) + 300)])
            found = True
            break
    quoted = found
    for i, turn in enumerate(turns):
        low = turn.lower()
        if not any(n and re.search(r"\b%s\b" % re.escape(n.lower()), low) for n in names):
            continue
        # A list of who was invited names the owner, and nobody speaks in it: only what the notes open with after it is shown.
        invited = turn.count("](mailto:") > 1
        piece = turns[i + 1].strip()[:cap // 8] if invited and i + 1 < len(turns) else "\n".join(t.strip() for t in turns[max(0, i - 1):i + 2])[:cap // 2]
        if used and used + len(piece) > cap // 2:
            break
        parts.append(piece)
        used += len(piece)
        found = found or not invited
    if not quoted:
        wanted, room = [w.lower() for w in words if len(w) > 3], 0
        for i, turn in enumerate(turns):
            if room > cap // 3:
                break
            low = turn.lower()
            if sum(1 for w in wanted if w in low) >= 2:
                piece = "\n".join(t.strip() for t in turns[max(0, i - 1):i + 3])
                parts.append(piece)
                room += len(piece)
                found = True
    steps = re.search(r"(?im)^[^\w\n]*next steps[^\w\n]*$", plain)
    if steps:
        parts.append(plain[steps.start():steps.start() + cap // 4])
    kept = []
    for part in parts:
        if not any(part in other for other in kept):
            kept.append(part)
    if kept:
        return _clean(("\n%s\n" % BREAK).join(kept), cap + 600), found or len(plain) <= cap
    return _clean(plain, cap), len(plain) <= cap


# ---- who a line of a meeting's record is under: the same code in evidence.py and advise.py ----
# A turn of a transcript opens with who speaks and a colon ("**Cleo Vance:** words", "Cleo Vance:
# words", "[00:12:05] Cleo Vance: words"). A next step of its notes opens with who it is given to,
# in square brackets ("- [ ] [Cleo Vance] Send the list"). A label is that name as the record
# writes it, with whatever stands in round brackets after it: "Lantern (Lisbon, 2)".
UNDER_STEP = re.compile(r"^\s*(?:[-*+\u2022]\s*)?(?:\[[ xX]?\]\s*)?\[([^\[\]\n]{2,200})\]\s*(?=[^\s(])")
UNDER_TURN = re.compile(r"^\s*(?:[>#*+\u2022-]\s*)*(?:[\[(]?\d{1,2}:\d{2}(?::\d{2})?[\])]?\s*[-\u2013]?\s*)?[*_]{0,3}"
                        r"([^\W\d_][^:\n*_]{0,78}?)[*_]{0,3}\s*:[*_]{0,3}(?=\s|$)")
# How the notes of a meeting name whoever sat in a room: "Someone in Lantern (Lisbon, 2)".
SOMEONE_IN = "someone in "


def unmarked(text):
    """A record's text without the backslashes a document's export puts before its marks."""
    return re.sub(r"\\([\[\]()\-._*#])", r"\1", text if isinstance(text, str) else "")


def bare(label):
    """A label's name: what stands before its round brackets."""
    return re.sub(r"\s*\([^()]*\)\s*$", "", label if isinstance(label, str) else "").strip()


def given_to(owners):
    """The labels inside a step's square brackets. A comma parts two of them, but not inside round
    brackets: "Someone in Lantern (Lisbon, 2), Ben Ortiz" is two."""
    out, depth, start = [], 0, 0
    for at, mark in enumerate(owners):
        if mark == "(":
            depth += 1
        elif mark == ")":
            depth = max(0, depth - 1)
        elif mark == "," and depth == 0:
            out.append(owners[start:at])
            start = at + 1
    out.append(owners[start:])
    return [label for label in (re.sub(r"\s+", " ", part).strip() for part in out) if re.search(r"[^\W\d_]{2}", label)]


def under(line):
    """Who a line is under, as (how, labels): ("step", who it is given to) for a next step,
    ("turn", [who speaks]) for a turn, and (None, []) for any other line. A time in square
    brackets is no one, and a label is a name and no sentence: nothing ends inside it."""
    step = UNDER_STEP.match(line)
    if step and given_to(step.group(1)):
        return "step", given_to(step.group(1))
    turn = UNDER_TURN.match(line)
    if turn:
        label = re.sub(r"\s+", " ", turn.group(1)).strip()
        if not re.search(r"[.!?;]\s", bare(label)) and 0 < len(bare(label).split()) <= 6:
            return "turn", [label]
    return None, []


def room_of(label, rooms):
    """The room a label names, or None. "Someone in Lantern (Lisbon, 2)" names one whatever the
    packet lists; any other label names one where the packet lists a room of its name, whatever
    stands in brackets after either."""
    text = re.sub(r"\s+", " ", label if isinstance(label, str) else "").strip()
    if text.lower().startswith(SOMEONE_IN):
        return text[len(SOMEONE_IN):].strip() or None
    key = bare(text).lower()
    return next((room for room in rooms or [] if key and isinstance(room, str) and bare(room).lower() == key), None)


def _level(text):
    """A text as a quote is compared with it: marks, spacing, case, a speaker's fillers, a comma and
    a word said twice over set aside, as `stands` does."""
    text = (text or "").replace("\u2019", "'").replace("\u2018", "'").replace("\u201c", '"').replace("\u201d", '"')
    text = re.sub(r"\\([\[\]\-._*#])", r"\1", text)
    text = re.sub(r"<(?:[^|>]*\|)?([^>]*)>", r"\1", text)
    text = re.sub(r"[*_~`]", "", text)
    text = re.sub(r"(?<![\w'-])(?:u+m+|u+h+m*|erm?|h+m+|m+h*m+)(?![\w'-])|,(?=\s|$)", " ", text.lower().replace("\\n", " "))
    text = re.sub(r"\s+", " ", text).strip()
    return re.sub(r"(?<![\w'-])([^\W\d][\w']*)(?: \1(?![\w'-]))+", r"\1", text)


def _edge(text, at):
    """Whether the character at `at` is inside a word, as a quote's ends are told."""
    if at < 0 or at >= len(text):
        return False
    if text[at].isalnum():
        return True
    return text[at] in "'-" and 0 < at < len(text) - 1 and text[at - 1].isalnum() and text[at + 1].isalnum()


def where_stands(quote, text, parted="[…]"):
    """Where a quote stands in a meeting's record, and under whom: for each place, the (how,
    labels) of every line it runs over. A line with no label of its own goes on under the turn
    above it, unless it is a list item or a heading. `text` is the record or a passage of it: the
    mark a packet puts between two parts ends a turn, and no place runs across it."""
    needle, out = _level(quote if isinstance(quote, str) else ""), []
    if len(re.findall(r"[^\W_]", needle)) < 3:
        return out
    for part in unmarked(text).split(parted):
        held, spans, flats, at = (None, []), [], [], 0
        for line in part.split("\n"):
            flat = _level(line)
            if not flat:
                continue
            how, labels = under(line)
            if how is None and held[0] == "turn" and not re.match(r"\s*(?:[-*+\u2022#>]|\d+[.)])\s", line):
                how, labels = held
            held = (how, labels)
            spans.append((at, at + len(flat), how, labels))
            flats.append(flat)
            at += len(flat) + 1
        hay = " ".join(flats)
        spot = hay.find(needle)
        while spot >= 0:
            end = spot + len(needle)
            if not (_edge(hay, spot - 1) and _edge(hay, spot)) and not (_edge(hay, end - 1) and _edge(hay, end)):
                out.append([(how, labels) for start, stop, how, labels in spans if start < end and stop > spot])
            spot = hay.find(needle, spot + 1)
    return out
# ---- end of who a line is under ---------------------------------------------------


def held_at(host, transcript, held):
    """When a meeting's transcript or notes were said: the start of the meeting they name
    (`meeting`), read off that event. Never the record's own `at`: that is when the document was
    made, some minutes after the meeting, or an hour. None where it names no meeting, where the
    meeting cannot be read or has no start, and where the meeting is not the one these words were
    said in: it starts later than the document was made, so it had not begun, or more than twelve
    hours before it, as another occurrence of its series does. A wrong day is worse than none:
    what counts from it would call a thing said today a week old."""
    began = _at(host, ((held or {}).get("properties") or {}).get("at"))
    made = _at(host, (transcript or {}).get("at"))
    if began is None or (made is not None and (began > made + STARTS_BEFORE or began < made - HELD_WITHIN)):
        return None
    return began


def _name_parts(name):
    """A name as its words, in lower case."""
    return [w for w in re.split(r"[^\w']+", (name if isinstance(name, str) else "").lower()) if w]


def _one_name(one, other):
    """Whether two names may be one person's: every word of the shorter is a word of the longer,
    so "Ada" is "Ada Park"."""
    one, other = set(_name_parts(one)), set(_name_parts(other))
    return bool(one) and bool(other) and (one <= other or other <= one)


def _a_name(label):
    """Whether a label reads as a person's name: at most four words before its brackets, no digit
    among them, each with a capital letter in it or a particle of a name, and not a word notes put
    before a colon ("Summary:", "Next Steps:")."""
    words = bare(label).split()
    if not words or len(words) > 4 or " ".join(words).lower() in NOT_A_SPEAKER or re.search(r"\d", bare(label)):
        return False
    # A script without capitals has no lower case either, and a name in it passes.
    return all(word.lower() in PARTICLES or any(c.isupper() for c in word) or not any(c.islower() for c in word) for word in words)


def meeting_people(text, held):
    """Who a meeting lists by name, and the rooms it lists: the people its notes name with an
    address ("[Ada Park](mailto:ada@example.com)") and the ones its invitation names, each by the
    name shown and by the words of the address; and apart from them the rooms the invitation
    books, which a calendar marks as resources."""
    people, rooms = [found.strip() for found in LISTED.findall(text or "")], []
    for entry in ((held or {}).get("properties") or {}).get("attendees") or []:
        if not isinstance(entry, dict):
            continue
        shown = entry.get("displayName") if isinstance(entry.get("displayName"), str) else ""
        if entry.get("resource"):
            rooms += [shown.strip()] if shown.strip() else []
            continue
        people += [shown.strip()] if shown.strip() else []
        address = entry.get("value") or entry.get("email")
        if isinstance(address, str) and "@" in address:
            people.append(re.sub(r"[._+-]+", " ", address.split("@")[0]))
    return people, rooms


def reads_as_place(tail):
    """Whether what stands in a label's round brackets reads as a place: a word for one ("4th
    floor", "Lisbon office"); a number standing alone beside another part, with a comma or a dash
    between them, as a site has with its floor and a room number with its site ("Lisbon, 2", "411
    - Porto"); or a site's code ("lis-eu-0412"). A digit inside a part is none ("iPhone 15",
    "Orchard, EMEA 2"), and neither is a dash alone ("Acme - Sales") or a number alone ("2")."""
    text = tail.strip()
    if PLACE_WORD.search(text) or SITE_CODE.match(text):
        return True
    parts = [part.strip() for part in re.split(r",|\s[-\u2013]\s", text) if part.strip()]
    return len(parts) > 1 and any(part.isdigit() for part in parts)


def person_shaped(name):
    """Whether a label's name, before its brackets, is shaped like a person's: two words or more
    that begin with a capital (or with a letter of a script that has none), and no word for a
    place among them. "Ben Ortiz" and "Ana de Lima" are; "Quay", "the Annex" and "Meeting Room"
    are not."""
    capitals = [word for word in name.split() if word[0].isalpha() and not word[0].islower()]
    return len(capitals) >= 2 and not PLACE_WORD.search(name)


def rooms_names(room):
    """The names a booked room goes by, each as its words: its whole name before its brackets,
    and, where a calendar wrote it as building, floor and name ("Lisbon-2-Juniper (4)"), that
    name alone. Never one word out of several: "Clara Voss (8)" is no room called Clara."""
    whole = bare(room)
    built = BUILT.match(whole)
    return [parts for parts in (_name_parts(whole), _name_parts(built.group(1)) if built else []) if parts]


def a_room(label, people, booked, placed):
    """Whether a speaker's label names a room, a site or a device, and no person. WHEN IN DOUBT IT
    IS A PERSON: a room that is missed costs a line the checker's own rule usually catches, and a
    person taken for a room is silenced, with every ask of theirs. So a person is looked for
    first (and the owner's own name before any of this, in `speakers`), in this order:

      1. it is the name of someone the meeting lists (`people`), or a word of it: a person,
         whatever a room is called and whatever stands in brackets after the name. "Maya" where
         Maya Lind is invited and the room "Lisbon-2-Maya (6)" is booked; "Ben Ortiz (Porto, 3)",
         who writes where they sit;
      2. the notes say "someone in" it (`placed`): a room, by the notes' own word for a place
         people sat in;
      3. the invitation books a room of that name (`booked`, the calendar's resources), by the
         WHOLE of the room's name (`rooms_names`) and never by a word of it;
      4. it ends in round brackets that read as a place (`reads_as_place`), and its name is not
         shaped like a person's (`person_shaped`). Brackets alone make no room of "Dana Reyes
         (Acme - Sales)", nor of "Priya (iPhone 15)".

    What this misses, knowingly: a room whose name is two capitalised words ("Blue Heron
    (lis-eu-0412)") is one by 2 or 3 alone; a room that carries the name of someone invited reads
    as that person; and a room labelled by a bare word that neither the notes nor the invitation
    place ("Room 4", a device's name) is not told at all, as before version 9."""
    name = _name_parts(bare(label))
    if not name:
        return False
    if any(_one_name(bare(label), person) for person in people):
        return False
    if " ".join(name) in placed or any(name == own for room in booked for own in rooms_names(room)):
        return True
    tail = re.search(r"\(([^()]*)\)\s*$", label)
    return bool(tail) and not person_shaped(bare(label)) and reads_as_place(tail.group(1))


def speakers(text, owner_name, held):
    """Who speaks in a meeting, as its record labels them, and which labels are rooms.

    Answers (speakers, rooms). `speakers` is each label that opens a turn, in the order they first
    speak: {"label"}, with `room` where it names a room, a site or a device (`a_room`), and `mine`
    where it is the owner's own name. A person is listed where the label reads as a name and
    either opens two turns or is someone the meeting lists: the heading of a part of the notes,
    which also stands before a colon, does neither. `rooms` is every room the record names: the
    ones that speak, and the ones its notes only give a step to ("Someone in Lantern (Lisbon,
    2)"). SEVERAL PEOPLE SIT IN A ROOM AND THE RECORD CANNOT SAY WHICH OF THEM SPOKE: a room is
    never a person, and its words are nobody's by name."""
    plain = unmarked(text)
    people, booked = meeting_people(plain, held)
    turns, given = {}, []
    for line in plain.split("\n"):
        how, labels = under(line)
        for label in labels:
            if how == "turn":
                turns[label] = turns.get(label, 0) + 1
            elif label not in given:
                given.append(label)
    low = re.sub(r"\s+", " ", plain).lower()
    placed = {" ".join(_name_parts(bare(label[len(SOMEONE_IN):]))) for label in given if label.lower().startswith(SOMEONE_IN)}
    # The name ends where a word does: "someone in Dana's team" places nobody in a room called Dana.
    placed |= {" ".join(_name_parts(bare(label))) for label in turns
               if re.search(r"(?<![\w'])%s(?![\w'])" % re.escape(SOMEONE_IN + bare(label).lower()), low)}
    out, rooms = [], []
    for label, spoke in turns.items():
        # THE OWNER'S OWN NAME FIRST, ALWAYS: whatever stands in brackets after it ("Ada Park (Faro
        # office)") and whatever a room is called, the owner's own words are never a room's.
        if owner_name and _one_name(bare(label), owner_name):
            out.append({"label": label, "mine": True})
        elif a_room(label, people, booked, placed):
            out.append({"label": label, "room": True})
            rooms.append(label)
        elif _a_name(label) and (spoke > 1 or any(_one_name(bare(label), person) for person in people)):
            out.append({"label": label})
    for label in given:
        room = label[len(SOMEONE_IN):].strip() if label.lower().startswith(SOMEONE_IN) else ""
        if room and room_of(room, rooms) is None:
            rooms.append(room)
    return out[:SPEAKERS], rooms[:SPEAKERS]


def where_said(description, text, rooms, owner_name):
    """Under whom the words a task quotes stand in the meeting's record. A suggestion's maker
    writes what it heard in quotation marks ('You said to Ben: "Leave that with me."'), and that is a
    reader's claim: it saw the words and guessed whose they were. So each quoted passage that
    stands in the record is answered with the labels it stands under there, in every place:
    {"words", "under"}, with `room` where one of them is a room and `mine` where one is the
    owner's own name. A passage the record does not hold is left out."""
    out, seen = [], set()
    for straight, curly in SAID.findall(description if isinstance(description, str) else ""):
        words = (straight or curly).strip()
        if words.lower() in seen:
            continue
        seen.add(words.lower())
        labels, room, mine = [], False, False
        for place in where_stands(words, text):
            for _, held in place:
                for label in held:
                    labels += [label] if label not in labels else []
                    room = room or room_of(label, rooms) is not None
                    mine = mine or bool(owner_name and room_of(label, rooms) is None and _one_name(bare(label), owner_name))
        if not labels:
            continue
        entry = {"words": _clean(words, 200), "under": labels[:6]}
        entry.update({"room": True} if room else {})
        entry.update({"mine": True} if mine else {})
        out.append(entry)
        if len(out) == QUOTED:
            break
    return out


def calendar_since(host, people, since, as_of, cache):
    """Meetings made strictly after the task was said that have one of its people in them. `held` is
    true where the meeting's end is known and has passed, and unknown otherwise: a time that has gone
    by is not someone having been there."""
    if not people or since is None:
        return []
    emails = set()
    for contact in people:
        for email in ((_get(host, contact, cache) or {}).get("properties") or {}).get("emails") or []:
            emails.add(email.lower())
    out, seen = [], set()
    rows = _list(host, [EVENT, SERIES], {"at": {"gte": _iso(since), "lt": _iso(since + CALENDAR_AHEAD)}}, limit=400)
    for row in rows:
        props = row.get("properties") or {}
        made = _at(host, props.get("created"))
        if made is None or made <= since or made > as_of or props.get("status") == "cancelled":
            continue
        with_them = [a.get("value") for a in props.get("attendees") or [] if (a.get("value") or "").lower() in emails]
        key = (props.get("title"), props.get("at"))
        if not with_them or key in seen or len(props.get("attendees") or []) > 9:
            continue
        seen.add(key)
        ends = _at(host, props.get("endsAt"))
        out.append({"path": row["kind"] + "/" + row["id"], "title": props.get("title"), "start": props.get("at"), "made": props.get("created"), "with": with_them,
                    "held": True if ends is not None and ends <= as_of else None})
    return out[:6]


def transcript_kinds(host):
    """The kinds of this repository that hold what was said in a meeting, whoever mirrors them."""
    return [row["id"] for row in _list(host, [KIND], limit=600) if row.get("id", "").endswith("/transcript")]


def transcripts_of(host, kinds, meetings):
    """What the record holds of these meetings, by the meeting: a recording, and its notes."""
    out = {}
    if kinds and meetings:
        for row in _list(host, kinds, {"meeting": {"in": list(meetings)}}, limit=3 * len(meetings)):
            out.setdefault(_ref((row.get("properties") or {}).get("meeting")), []).append(row)
    return out


def emails_of(entries, owner):
    """The addresses in a list of people as a mail or an event keeps it, the owner's and the rooms'
    left out."""
    out = set()
    for entry in entries or []:
        address = (entry.get("value") or entry.get("email")) if isinstance(entry, dict) and not entry.get("resource") else None
        if isinstance(address, str) and "@" in address and address.lower() not in owner["emails"]:
            out.add(address.lower())
    return out


def offered(source, people, names, owner, origin, cache):
    """Two alternatives offered by the task's one contact in a direct question. The author's
    contact comes from the same user record read for the message, never a display name."""
    if source.get("where") != "a direct message" or len(people) != 1 or not names[0] or not owner["name"]:
        return None
    props = origin["properties"]
    author = next((_ref(props.get(key)) for key in ("sender", "user", "author") if _ref(props.get(key))), None)
    if _ref(((cache.get(author) or {}).get("properties") or {}).get("contact")) != people[0]:
        return None
    ask = next((m for m in source["messages"] if m["path"] == source["path"]), None)
    if not ask or ask.get("mine") or ask.get("bot") or "?" not in ask["text"]:
        return None
    choices = re.findall(r"\b([^\W\d_]{4,})\s+or\s+([^\W\d_]{4,})\b", ask["text"].lower())
    if len(choices) == 1 and len(telling(" ".join(choices[0]))) == 2:
        return names[0].lower(), owner["name"].lower(), choices[0], telling(ask["text"])
    return None


def chose(turns, i, name, choice):
    """One topic word suffices only if the requester brings it up and the owner immediately
    answers with one of the original alternatives, under their own name."""
    if not choice or i + 1 == len(turns):
        return False
    asker, owner, options, asked = choice
    question, answer = UNDER_TURN.match(turns[i]), UNDER_TURN.match(turns[i + 1])
    if not question or not answer or bare(question[1]).lower() != asker or bare(answer[1]).lower() != owner:
        return False
    # Keep even short qualifiers. "The van colour" is about a different choice.
    topic = {_plain(w) for w in re.findall(r"[^\W_]+", turns[i][question.end():].lower()) if w not in COMMON}
    reply = turns[i + 1][answer.end():].strip().lower()
    first = re.split(r"[.!]", reply, maxsplit=1)[0]
    return bool(topic and topic <= name & asked and first in options and "?" not in reply
                and set(options) & set(re.findall(r"[^\W_]+", reply)) == {first})


def said_of(text, name, more, proper=frozenset(), cap=LATER_TEXT, choice=None):
    """The turns of a meeting's record that speak of a task, each with the turn before it and the
    two after, as (how well the best of them fits, the text). `name` are the telling words of the
    task's own name, and `more` those of its description, which count half. A word few turns hold
    counts for more than one that is in many. One word of a name of several is no sign of the task,
    unless it is a name itself (`proper`) or the owner answers a choice (`chose`)."""
    turns, best = [turn for turn in unmarked(text).split("\n") if turn.strip()], []
    held = [telling(turn) for turn in turns]
    worth = {word: math.log(1 + len(turns) / (1 + sum(word in turn for turn in held))) * (1 if word in name else 0.5) for word in name | more}
    for i in range(len(turns)):
        near = set().union(*held[max(0, i - 1):i + 3]) & set(worth)
        # A stretch counts from the turn that itself holds one of the words.
        if held[i] & name and (len(near & name) >= min(2, len(name)) or held[i] & proper or chose(turns, i, name, choice)):
            best.append((sum(worth[word] for word in near), -i, max(sorted(held[i] & name), key=worth.get)))
    parts, used, best = [], 0, sorted(best, key=lambda e: e[:2], reverse=True)
    for _, at, word in best:
        start, end = max(0, -at - 1), min(len(turns), -at + 3)
        if any(start < stop and end > first for first, stop, _ in parts):
            continue
        piece, _ = around("\n".join(turn.strip() for turn in turns[start:end]), cap // 2, [word])
        if parts and used + len(piece) > cap:
            break
        parts.append((start, end, piece))
        used += len(piece)
    return best[0][0] if best else 0, ("\n%s\n" % BREAK).join(piece for _, _, piece in sorted(parts))


def later_meetings(host, kinds, task, people, there, meeting, said, as_of, cut, cache, owner, choice):
    """What was said of the task in the meetings held after it was said with the same people: at
    most LATER_MEETINGS passages, the ones that fit it best. The records that hold a word of the
    task's name are searched for; one counts where its meeting has one of the task's `people` in it,
    half of those who were `there` when it was said, or the title of the meeting it was said in
    (`meeting`, its path)."""
    name, more = telling(task.get("name"), cut), telling(task.get("description"), cut)
    words = [w for w in dict.fromkeys(re.findall(r"[^\W_]+", task.get("name") or "")) if _plain(w) in name]
    if not kinds or not words:
        return []
    title = ((_get(host, meeting, cache) or {}).get("properties") or {}).get("title")
    soon, rows, found = min(as_of, said + SOON), [], {}
    # The ones held soon after it are read by themselves: a task of two months has more than fit since.
    for after, until in ((said, soon), (soon, as_of)):
        if after < until:
            page = _read(host, host.list, filter={"kinds": kinds, "search": " OR ".join('"%s"' % w for w in words),
                                                  "properties": {"at": {"gt": _iso(after), "lte": _iso(until)}}}, first=MEETINGS_READ, orderBy="at:desc")
            rows += (page or {}).get("records") or []
    for row in rows:
        p = row.get("properties") or {}
        path = _ref(p.get("meeting"))
        held = _get(host, path, cache) if path and path != meeting else None
        q, began = (held or {}).get("properties") or {}, held_at(host, p, held)
        came = emails_of(q.get("attendees"), {"emails": ()})
        if began is None or began <= said or not (came & people or (there and 2 * len(came & there) >= len(there)) or (title and q.get("title") == title)):
            continue
        alone = len(came) == 2 and came & people and came & owner["emails"] and q.get("status") != "cancelled"
        points, text = said_of(p.get("text") or "", name, more - name, proper_of(task.get("name")) & name,
                               choice=choice if alone else None)
        # The next meeting of the same series is the likeliest to go on with it.
        points *= 2 if title and q.get("title") == title else 1
        # A recording and its notes are one meeting: the one that says more of the task is shown.
        if text and points > found.get(path, (0,))[0]:
            found[path] = (points, {"path": row["kind"] + "/" + row["id"], "where": "a later meeting: " + (q.get("title") or ""), "at": _iso(began), "text": text})
    best = max((points for points, _ in found.values()), default=0)
    return [entry for points, entry in sorted(found.values(), key=lambda e: (e[0], e[1]["at"]), reverse=True)[:LATER_MEETINGS] if 2 * points >= best]


def proper_of(name):
    """The words of a task's name that are names: a capital, and not at its beginning."""
    return {_plain(w) for w in re.findall(r"(?<=\s)[^\W\d_a-z][^\W_]{3,}", name if isinstance(name, str) else "")}


def _subject(text):
    """A mail's subject as two are compared: without a reply's mark and an alert's state, with or
    without its count, as (its words, its numbers by the word before each). A number that says how
    much or how long ("for 36 hours", "91% full") is none: an alert says another one each time."""
    text = re.sub(r"^(?:\s*(?:%s|\[[^\]]*\]|(?:%s):))+" % (REPLY.pattern[len("(?i)^"):], STATES), "", text or "", flags=re.IGNORECASE).lower()
    numbers = {}
    for word, number in re.findall(r"([^\W\d_]*)[\s#:_-]*(?<![\d.,])(\d+)(?![\d.,]*\d)(?!\s*(?:%|(?:percent|x|times|[smhdkgt]b?|mins?|minutes?|hours?|days?|weeks?)\b))", text):
        if word not in COUNTS:
            numbers.setdefault(word, set()).add(number)
    changes = set(re.findall(r"(?:#|/pull/|\b(?:pr|pull request)\s+)(\d+)(?![-\d])", BILLS.sub("", text)))
    return re.sub(r"[^a-z]+", " ", text).strip(), {"#": changes} if changes else numbers


def _matter(one, other):
    """Whether two subjects' numbers may be of one matter: "node 3" and "node 5" are of two, and so
    are "#12" and "#15"."""
    return not any(word in other and one[word].isdisjoint(other[word]) for word in one)


def sent(host, props):
    """Check the mirror's SENT label without fetching other labels. A draft can have both the
    owner's From address and the intended recipient. The current mirror keys labels by account."""
    labels = {_ref(label) for label in props.get("labels") or []}
    if not labels:
        return "SENT" in (props.get("labelIds") or [])
    account = (_ref(props.get("account")) or "").rpartition("/")[2]
    prefix = P + "google/gmaillabel/"
    if any(path and path.startswith(prefix) and re.search(r"[/_-]SENT$", path) for path in labels):
        return True
    external = getattr(getattr(host, "ids", None), "external", None)
    return bool(account and external and prefix + external("gmail-label", account, "SENT") in labels)


def later_mails(host, origin, task, thread, said, as_of, cache, owner):
    """Later mails of the same sender outside the thread on the same subject, or with a telling word
    of it or of the task's name in theirs: the next mail of an alert, a receipt after a failed
    payment. One that names another number is about another matter (`_matter`) and is left out. At
    most LATER_MAILS, the ones with the same subject first and the newest first among them. A sender
    is the same by address, or by name and domain: a payment processor writes for one shop from
    several addresses. An owner-sent answer in another thread must go directly to the requester.
    Both subjects and the owner's own words must identify the same matter."""
    def sender(props):
        entry = (props.get("from") or [{}])[0]
        address = (entry.get("value") or "").lower()
        return address, ((entry.get("name") or "").strip().lower(), address.rpartition("@")[2])

    p = origin.get("properties") or {}
    subject, numbers = _subject(p.get("subject"))
    about = telling(subject) | telling(task.get("name"))
    (address, named), words = sender(p), [w for w in subject.split() if len(w) > 3 and w not in COMMON][:3]
    if not address or not words:
        return []
    topic = telling(subject) & telling(task.get("name"))
    recipient = ((p.get("to") or [{}])[0].get("value") or "").lower()
    direct = (len(topic) >= 2 and len(p["from"]) == 1 and address not in owner["emails"] and not MACHINE.match(address)
              and len(p.get("to") or []) == 1 and recipient in owner["emails"]
              and not ALERT.search(p.get("subject") or ""))
    found = {}
    # A number is searched for with the words: a busy alert's newest mails are about its other nodes.
    named_by = sorted(n for held in numbers.values() for n in held)[:1]
    for query in (" ".join(words + named_by), '"%s"' % (named[0] or address).replace('"', "")):
        page = _read(host, host.list, filter={"kinds": [MAIL], "search": query, "properties": {"at": {"gt": _iso(said), "lte": _iso(as_of)}}}, first=30, orderBy="at:desc") or {}
        for row in page.get("records") or []:
            q = row.get("properties") or {}
            theirs, (words_of, numbers_of) = sender(q), _subject(q.get("subject"))
            if MAIL + "/" + row["id"] in thread or not _matter(numbers, numbers_of):
                continue
            reply = address not in owner["emails"] and theirs[0] in owner["emails"]
            if reply:
                if (not direct or theirs[0] != recipient or len(q["from"]) != 1 or len(q.get("to") or []) != 1
                        or (q["to"][0].get("value") or "").lower() != address
                        or q.get("cc") or q.get("bcc") or ALERT.search(q.get("subject") or "") or numbers != numbers_of
                        or not telling(subject) <= telling(words_of) or not topic <= telling(new_text(q.get("body"))) or not sent(host, q)):
                    continue
            elif not ((theirs[0] == address or (named[0] and theirs[1] == named)) and (words_of == subject or telling(words_of) & about)):
                continue
            found[row["id"]] = (words_of == subject, q.get("at") or "", row, reply)
    return [dict(_mail(host, row, cache, owner, spots_of(task, owner), LATER_TEXT, direct_reply=reply),
                 where="a later mail from the owner to the requester" if reply else "a later mail of the same sender",
                 subject=_clean(row["properties"].get("subject"), 200))
            for _, _, row, reply in sorted(found.values(), key=lambda e: e[:2], reverse=True)[:LATER_MAILS]]


def similar(host, task, thread_paths, as_of, near=frozenset()):
    """Tasks that may be the same thing to do: made from the same thread; made from the same
    conversation (`near`), which is about many things, and named alike in a word; or named alike for
    the same person. Answered ones among them say what the owner already decided about this thread."""
    props = task.get("properties") or {}
    mine = {_ref(p) for p in props.get("people") or []}
    words = {w.lower() for w in re.split(r"[^A-Za-z0-9#]+", props.get("name") or "") if len(w) > 3}
    out = []
    for row in _list(host, [TASK], None, limit=600, order="createdAt:desc"):
        if row["id"] == task["id"] or (_at(host, row.get("createdAt")) or as_of) > as_of:
            continue
        p = row.get("properties") or {}
        origin = _ref(p.get("origin"))
        other = {w.lower() for w in re.split(r"[^A-Za-z0-9#]+", p.get("name") or "") if len(w) > 3}
        same_thread = origin in thread_paths
        alike = len(words & other) >= 2 and bool(mine & {_ref(x) for x in p.get("people") or []})
        nearby = origin in near and bool(telling(props.get("name")) & telling(p.get("name")))
        if not (same_thread or alike or nearby):
            continue
        when = p.get("originAt") or row.get("createdAt") or ""
        out.append({"path": TASK + "/" + row["id"], "name": p.get("name"), "status": p.get("status"), "said": when[:10], "saidAt": when or None,
                    "doneAt": p.get("completedAt") if p.get("status") == "done" else None,
                    "why": "made from the same thread" if same_thread else "named alike, for the same person" if alike else "named alike, made from the same conversation", "description": _clean(p.get("description"), 260)})
    return out[:6]


def corrections(host, cache):
    """What the owner last said was wrong with a suggestion, the newest first, each with the name of
    the task it was about where that task is still there: they are about other suggestions than this
    one. The newest of every wording comes before the same words a second time: an owner who goes
    through a hundred suggestions in one sitting mostly picks an option, and "Not mine" ten times over
    would push out what they typed themselves."""
    rows, times = [], {}
    for row in _list(host, [CORRECTION], None, limit=CORRECTIONS_READ, order="createdAt:desc"):
        p = row.get("properties") or {}
        # Who has a task is the owner's word on that one task, and no mistake to learn from.
        if p.get("reason") in WORDS:
            continue
        said = p.get("text")
        times[said] = times.get(said, 0) + 1
        rows.append((times[said], len(rows), row))
    chosen = sorted(rows, key=lambda r: r[:2])[:CORRECTIONS]
    out = []
    for _, _, row in sorted(chosen, key=lambda r: r[1]):
        p = row.get("properties") or {}
        entry = {"text": p.get("text"), "reason": p.get("reason"), "at": (row.get("createdAt") or "")[:10]}
        subject = _ref(p.get("subject")) or ""
        if subject.rpartition("/")[0] == TASK:
            name = ((_get(host, subject, cache) or {}).get("properties") or {}).get("name")
            if name:
                entry["about"] = name
        out.append(entry)
    return out


def own_corrections(host, path, as_of):
    """What the owner said about this very task, the newest first, each with when: a check reads
    them so that the owner's word on a task is not overruled by the next reading of its thread."""
    out = []
    for row in _list(host, [CORRECTION], {"subject": {"eq": path}}, limit=OWN, order="createdAt:desc"):
        if (_at(host, row.get("createdAt")) or as_of) > as_of:
            continue
        p = row.get("properties") or {}
        out.append({"text": p.get("text"), "reason": p.get("reason"), "at": row.get("createdAt")})
    return out


def _name_words(name):
    """A name as the words that tell a person: in lower case, without accents ("José" is "jose"),
    of two letters or more, and no title or filler among them."""
    text = (name if isinstance(name, str) else "").lower()
    if unicodedata is not None:
        text = "".join(c for c in unicodedata.normalize("NFKD", text) if not unicodedata.combining(c))
    return {w for w in re.split(r"[^\w']+", text) if len(w) >= 2 and w not in NOT_A_NAME}


def _one_person(one, other):
    """Whether two names may be one person's, as loosely as names are written: they share a word
    of two letters or more that is no title and no filler, case and accents aside. "Dana" is "Dana
    Reyes", and so are "Dr Reyes", "REYES, Dana" and "Dana from finance". It errs to yes, which
    brings a thing back to the owner: a namesake's family name is enough ("Mara Ortiz" for "Ben
    Ortiz"). "Mr Ortiz" is not "Mr Lund", and "Dana from finance" is not "Ben from sales"."""
    return bool(_name_words(one) & _name_words(other))


def _zone(host, cache):
    """The owner's zone, as their day planner wrote it; UTC where it wrote none."""
    name = ((_get(host, PREFERENCE + "/default", cache) or {}).get("properties") or {}).get("timezone")
    if ZoneInfo is not None and isinstance(name, str) and name:
        try:
            return ZoneInfo(name)
        except Exception:  # noqa: BLE001
            pass
    return datetime.timezone.utc


def owner_says(host, path, messages, as_of, cache):
    """The owner's own word on who has this task: the newer of "Waiting on <name>" (a correction
    of the task with the reason `waiting`, its text the name as the owner chose it) and "Give it to
    me" (`withme`), as {reason, name, at}. None where they said neither.

    For `waiting`, `answered` says whether that person has written there since: the newest message
    of theirs later than the owner's word, by name (`_one_person`), never a bot's, with who wrote
    it and the day it was written on in the owner's zone. It is absent where they have not, and
    where the task was made in no thread.

    WHERE THE NAME IS NOBODY'S WHO WROTE THERE AT ALL (no person who wrote in the thread, before
    the owner's word or after it, may be the one named), `unknown` says so, and the newest message
    said there since by ANYONE but the owner is the answer: a thing never stays away because of
    how a name was typed."""
    for row in _list(host, [CORRECTION], {"subject": {"eq": path}, "reason": {"in": list(WORDS)}}, limit=OWN, order="createdAt:desc"):
        at = _at(host, row.get("createdAt"))
        if at is not None and at > as_of:
            continue
        # The newest one stands, also where its time cannot be read: it is then as late as the read.
        at = at or as_of
        p = row.get("properties") or {}
        if p.get("reason") == "withme":
            return {"reason": "withme", "at": _iso(at)}
        said = {"reason": "waiting", "name": _clean(p.get("text"), 80), "at": _iso(at)}
        # Whether anyone who wrote there may be the person named: a bot is nobody.
        known = any(_one_person(said["name"], m.get("by")) for m in messages if not m.get("mine") and not m.get("bot"))
        if messages and not known:
            said["unknown"] = True
        newest = None
        for m in messages:
            when = _at(host, m.get("at"))
            if m.get("mine") or when is None or when <= at or when > as_of:
                continue
            if known and (m.get("bot") or not _one_person(said["name"], m.get("by"))):
                continue
            if newest is None or when > newest[0]:
                newest = (when, m)
        if newest is not None:
            local = newest[0].astimezone(_zone(host, cache))
            said["answered"] = {"path": newest[1]["path"], "at": newest[1]["at"],
                                "day": "%s %d %s" % (DAYS[local.weekday()], local.day, MONTHS[local.month - 1]), "by": newest[1].get("by")}
        return said
    return None


# Where a mail starts to quote what was said before it: the line a mail program writes above the
# earlier mail ("On Tue, 17 Nov 2026 at 09:00, Cleo Vance wrote:", which may run over two lines, and
# the same line as it is written in seven other languages), the rulers of a reply and of a forward, and
# the header block another mail program writes in their place (From:, then Sent: or Date: beneath).
QUOTED = re.compile(
    r"(?im)^[ \t>]*(?:"
    r"(?:On|Am|Le|El|Il|Op|Em|Στις|Την)\b[^\n]*(?:\n[^\n]*)?\b(?:wrote|schrieb|a écrit|escribió|ha scritto|schreef|escreveu|έγραψε)[ \t\u00a0]*:[ \t]*$"
    r"|-{2,} *Original Message *-{2,}"
    r"|-{5,} *Forwarded message *-{5,}"
    r"|Begin forwarded message:"
    r"|_{10,}[ \t]*$"
    r"|(?:From|Von|De|Da|Van|Από):[^\n]*\n(?:[^\n]*\n){0,2}?[ \t>]*(?:Sent|Date|Gesendet|Datum|Envoyé|Enviado|Fecha|Inviato|Verzonden|Στάλθηκε):"
    r")")
# A subject line that is the thread's, carried by a reply or a forward, and not that mail's own words.
# The states an alert's subject begins with, before a colon.
STATES = "firing|resolved|alert|alerting|warning|critical|error|ok|recovery|problem|urgent|fixed"
# Before a number, the words after which it counts something and names nothing.
COUNTS = frozenset(("", "a", "an", "and", "at", "after", "by", "for", "from", "in", "is", "of", "on", "over", "since", "than", "the", "to", "under", "with"))
# A number that names what was paid or ordered, and no change to review.
BILLS = re.compile(r"(?i)\b(?:invoice|receipt|order|payment|booking|ticket)s?\s+#\d+")
REPLY = re.compile(r"(?i)^\s*(?:re|aw|sv|vs|antw|odp|fwd?|wg|tr|rv|enc|απ|πρθ|σχετ)\s*(?:\[\d+\])?\s*:")


# The same line of introduction where it does not stand alone: the words it ends with, with the
# name after them where a language puts it there ("schrieb Dana Reyes <dana@other.example>:"),
# and the words it begins with. Neither is told by case alone: "on Monday Cleo wrote:" is prose.
WROTE = re.compile(r"(?<![\w'])(?:wrote|schrieb|a écrit|escribió|ha scritto|schreef|escreveu|έγραψε)(?![\w'])[^:\n]{0,80}:")
OPENS = re.compile(r"(?<![\w'])(?:On|Am|Le|El|Il|Op|Em|Στις|Την)(?![\w'])")
# In a text of one line a quoted line is no line of its own: its mark stands inside the line,
# after the end of a sentence and before what it quotes, as a mail program writes it or as it
# escapes it.
MARKED = re.compile(r"(?<=[.!?…])[\"'”’)\]]?(\s+)(?=(?:(?:>|&gt;)\s*)+\S)")
INTRODUCED = 200         # characters from the start of a line of introduction to the words it ends with


def introduced(text):
    """Where a line introduces the earlier mail inside itself, "On <date> ... wrote:", or -1: the
    nearest of the words such a line begins with before the words it ends with, in the same line,
    with a number between the two, as a date has. "On the whole I wrote: fine" introduces nothing."""
    for wrote in WROTE.finditer(text):
        line = max(text.rfind("\n", 0, wrote.start()) + 1, wrote.start() - INTRODUCED)
        for opens in reversed(list(OPENS.finditer(text, line, wrote.start()))):
            if re.search(r"\d", text[opens.end():wrote.start()]):
                return opens.start()
    return -1


def split_quoted(text):
    """A mail's body as (its own new words, what it quotes of earlier mails). Quoted is every line
    that starts with ">", and everything from the line that introduces the earlier mail on,
    wherever in a line it stands. In a text of one line, which is what a mail stored only as its
    opening is, quoted is also everything from a ">" that follows the end of a sentence."""
    text = text if isinstance(text, str) else ""
    cuts = [cut.start() for cut in (QUOTED.search(text),) if cut] + [at for at in (introduced(text),) if at >= 0]
    mark = MARKED.search(text) if "\n" not in text.strip() else None
    cuts += [mark.start(1)] if mark else []
    at = min(cuts) if cuts else len(text)
    own, rest = text[:at], text[at:]
    mine, theirs = [], []
    for line in own.split("\n"):
        (theirs if line.lstrip().startswith(">") else mine).append(line)
    return "\n".join(mine), "\n".join(theirs + ([rest] if rest else []))


def new_text(text):
    """A mail's own new words: what it quotes of earlier mails is left out. What a quoted mail
    names or says, the mail that quotes it does not name or say again."""
    return split_quoted(text)[0]


def _state(host, props, cache):
    """What an item says of its own state, in lower case: open, closed, merged, done. A tracker
    that keeps its states as records of their own is read through: that state's type (completed,
    canceled, started), else its name. None where the item says nothing."""
    if props.get("merged") is True:
        return "merged"
    state = props.get("state") if props.get("state") is not None else props.get("status")
    if isinstance(state, dict):
        named = (_get(host, _ref(state), cache) or {}).get("properties") or {}
        state = named.get("type") or named.get("name")
    return state.strip().lower() if isinstance(state, str) and state.strip() else None


def _title(props):
    """What a tracker item or a pull request is called, with its number before it where it has
    one: "#12 New pricing tiers". A mirror keeps the name under a word of its own, since `title` is
    every record's derived heading."""
    name = next((props.get(key).strip() for key in ("pullRequestTitle", "issueTitle", "title", "name", "summary", "subject")
                 if isinstance(props.get(key), str) and props.get(key).strip()), "")
    number = props.get("identifier") or ("#%s" % props["number"] if isinstance(props.get("number"), (int, float)) and not isinstance(props.get("number"), bool) else "")
    if isinstance(number, str) and number.startswith("#") and number.endswith(".0"):
        number = number[:-2]
    return ("%s %s" % (number if isinstance(number, str) else "", name)).strip()


def _changed(host, props, cache):
    """When a tracker item last changed. A comment moves with the issue it stands on."""
    issue = ((_get(host, _ref(props.get("issue")), cache) or {}).get("properties") or {}).get("updatedAt")
    return max((at for at in (props.get("updatedAt"), issue) if _at(host, at) is not None), key=lambda at: _at(host, at), default=None)


def pulls(host, origin, texts, said, as_of):
    """The pull requests the origin is or that `texts` name by address, MAX_PULLS at most, the origin
    first: each with its state, when it was merged or closed, and the owner's own reviews of it
    submitted strictly after the task was said. `texts` are the origin's own words and the task's
    own name and description, and nothing else: a pull request named only in what a mail quotes, or
    in a later message of the thread, is not one the task is about. The owner is who the connected
    code accounts sign in as. A review still pending has no time and one that was dismissed asks
    for another, so neither is listed; and none is listed on a pull request the owner wrote
    themselves (`mine`), where a review of theirs is an answer to someone else's. Nothing is read
    where the origin is no pull request and none is named."""
    rows = [origin] if origin["kind"] == PULL else []
    own = ((origin.get("properties") or {}).get("htmlUrl") or "") if rows else ""
    named = []
    for text in texts:
        for address in PULL_URL.findall(text if isinstance(text, str) else ""):
            if address != own and address not in named:
                named.append(address)
    named = named[:MAX_PULLS - len(rows)]
    if named:
        found = {(r.get("properties") or {}).get("htmlUrl"): r for r in _list(host, [PULL], {"htmlUrl": {"in": named}}, limit=MAX_PULLS)}
        rows += [found[address] for address in named if address in found]
    if not rows:
        return []
    mine = sorted({user for user in (_ref((a.get("properties") or {}).get("user")) for a in _list(host, [CODE_ACCOUNT], limit=10)) if user})
    paths = [row["kind"] + "/" + row["id"] for row in rows]
    # The owner's own pull requests: what they wrote on one of those is a reply, not a review given.
    written = {path for row, path in zip(rows, paths) if _ref((row.get("properties") or {}).get("user")) in mine}
    reviews = {}
    if mine and said is not None and len(written) < len(paths):
        where = {"pullRequest": {"in": [path for path in paths if path not in written]}, "user": {"in": mine}, "at": {"gt": _iso(said)}}
        for row in _list(host, [REVIEW], where, limit=REVIEWS, order="at:desc"):
            p = row.get("properties") or {}
            when = _at(host, p.get("at"))
            if when is None or when <= said or when > as_of or p.get("state") in ("pending", "dismissed"):
                continue
            entry = {"path": row["kind"] + "/" + row["id"], "at": p.get("at"), "state": p.get("state")}
            if p.get("body"):
                entry["text"] = _clean(p.get("body"), REVIEW_TEXT)
            reviews.setdefault(_ref(p.get("pullRequest")), []).append(entry)
    out = []
    for row, path in zip(rows, paths):
        p = row.get("properties") or {}
        merged = bool(p.get("merged") or p.get("mergedAt"))
        entry = {"path": path, "title": _title(p), "url": p.get("htmlUrl"),
                 "state": "merged" if merged else p.get("state"), "mergedAt": p.get("mergedAt"), "closedAt": p.get("closedAt"),
                 "reviews": sorted(reviews.get(path) or [], key=lambda r: r["at"])}
        if row is origin:
            entry["origin"] = True
        if path in written:
            entry["mine"] = True
        out.append(entry)
    return out


def main(input, host):
    # A direct call, a host call and an agent's tool call hand the caller's arguments under `args`. A
    # replay is asked for beside them, never among them: no argument reaches it.
    asked = input.get("replay")
    input = input.get("args") or input
    replay = asked if isinstance(asked, dict) else None
    _FAILED.pop(id(host), None)
    cache = {}
    now = datetime.datetime.now(datetime.timezone.utc)
    path = input.get("task") if isinstance(input.get("task"), str) else ""
    if replay is None:
        refusal = bound(host, input, path, now)
        if refusal:
            return {"output": {"refused": refusal}}
    as_of = (_at(host, replay.get("asOf")) if replay else None) or now
    kind, _, rid = path.rpartition("/")
    task = _read(host, host.records.get, kind, rid) if kind and rid else None
    if task is None:
        _FAILED.pop(id(host), None)
        return {"output": {"error": "no such task"}}
    props = task.get("properties") or {}
    owner = owner_of(host, cache)
    origin_path = _ref(props.get("origin"))
    origin = _get(host, origin_path, cache)
    said = _at(host, props.get("originAt")) or _at(host, task.get("createdAt"))
    # When the task was said, as the packet tells it: its stamp, else when it was written.
    heard = props.get("originAt") or task.get("createdAt")
    source = {"path": origin_path, "kind": (origin_path or "").split("/")[-2] if origin_path else None}
    thread_paths = {origin_path} if origin_path else set()
    # The origin's own words, whole, which are searched for the pull requests it names.
    words, since, quoted = "", None, None
    # What of the read is not whole. A checker that reads it does not settle, merge or drop on it.
    incomplete = []
    # The messages of the thread it was made in, where it was made in one: the newest of them is when
    # anything was last said there.
    thread = []
    # What was said around it in a conversation that is no thread, which is about many things.
    near = set()
    # The meeting it was said in, who else was there or in the thread, and what a long text is cut around.
    held, there, spots = None, set(), spots_of(props, owner)
    kinds = None
    unread = origin_path is not None and origin is None
    if unread:
        incomplete.append("the origin could not be read")
    if origin is not None and origin["kind"] in (EVENT, SERIES):
        # What was said in a meeting stands in its record: a task that names the meeting is read as
        # one made from the record that holds its words, or the most of them.
        there = emails_of((origin.get("properties") or {}).get("attendees"), owner)
        kinds = transcript_kinds(host)
        name, more = telling(props.get("name")), telling(props.get("description"))
        records = sorted((((said_of((row.get("properties") or {}).get("text") or "", name, more - name)[0], row["id"]), row)
                          for row in transcripts_of(host, kinds, [origin_path]).get(origin_path) or []), key=lambda e: e[0], reverse=True)
        if records:
            source["meeting"] = origin_path
            origin = records[0][1]
            origin_path = origin["kind"] + "/" + origin["id"]
            source.update({"path": origin_path, "kind": origin["kind"].split("/")[-1]})
            thread_paths.add(origin_path)
    if origin is not None:
        oprops = origin.get("properties") or {}
        room = next((name for name in ROOMS if _ref(oprops.get(name)) and isinstance(oprops.get("text"), str) and _at(host, oprops.get("at")) is not None), None)
        if origin["kind"] == SLACK or room:
            if origin["kind"] == SLACK:
                where, messages, omitted, notes, threaded, since = slack_thread(host, origin, cache, owner, as_of, spots)
            else:
                where, messages, omitted, notes, threaded, since = chat_around(host, origin, room, cache, owner, as_of, spots)
            words = oprops.get("text") or ""
            source.update({"where": where, "messages": messages})
            thread = messages if threaded else []
            if omitted:
                source["omitted"] = omitted
            incomplete += notes
            (thread_paths if threaded else near).update(m["path"] for m in messages)
        elif origin["kind"] == MAIL:
            messages, notes, since = mail_thread(host, origin, owner, as_of, cache, spots)
            for name in ("from", "to", "cc"):
                there |= emails_of(oprops.get(name), owner)
            # A mail's own words are its new text: what it quotes was said by an earlier mail.
            words = (oprops.get("subject") or "") + "\n" + new_text(oprops.get("body") or oprops.get("snippet") or "")
            source.update({"where": "a mail thread", "messages": messages})
            thread = messages
            incomplete += notes
            thread_paths.update(m["path"] for m in messages)
        elif origin["kind"].endswith("/transcript"):
            text, found = passage(oprops.get("text"), props.get("description"), names=[(owner["name"] or "").split(" ")[0]],
                                  words=re.split(r"[^A-Za-z0-9]+", props.get("name") or ""))
            source.update({"where": "a meeting: " + (oprops.get("title") or ""), "text": text})
            words = oprops.get("text") or ""
            if not found:
                incomplete.append("meeting: the part the task came from was not found in the transcript, and its opening is shown")
            # WHEN IT WAS SAID IS WHEN THE MEETING BEGAN (today 9), never the record's own `at`,
            # which is when its notes were made; and no time at all where no meeting is known.
            held = _get(host, _ref(oprops.get("meeting")), cache)
            began = held_at(host, oprops, held)
            there |= emails_of(((held or {}).get("properties") or {}).get("attendees"), owner)
            if began is not None:
                local = began.astimezone(_zone(host, cache))
                source.update({"at": _iso(began), "day": "%s %d %s" % (DAYS[local.weekday()], local.day, MONTHS[local.month - 1])})
            # A task its maker stamped with the notes' own time was not said then: it is read as
            # said when the meeting began, or else when it was written, as `stamporigin` will stamp it.
            noted = _at(host, oprops.get("at"))
            if noted is not None and _at(host, props.get("originAt")) == noted:
                said = began or _at(host, task.get("createdAt"))
                heard = _iso(said) if said is not None else None
            # WHO SPEAKS THERE, AND WHICH LABELS ARE ROOMS: read off the whole record and the
            # meeting it is of, so a room's words are never taken for a person's.
            source["speakers"], source["rooms"] = speakers(words, owner["name"], held)
            quoted = where_said(props.get("description"), words, source["rooms"], owner["name"])
        else:
            # A tracker item or a pull request: what it is called, what it says of its state now
            # (a time it was once closed at is not that: an item can be opened again), when it was
            # closed, and its words.
            source.update({"where": origin["kind"].split("/")[-1], "at": oprops.get("at"), "title": _title(oprops) or None, "state": _state(host, oprops, cache),
                           "changedAt": _changed(host, oprops, cache),
                           "closedAt": oprops.get("closedAt") or oprops.get("mergedAt") or oprops.get("completedAt") or oprops.get("canceledAt"), "text": _clean(oprops.get("body") or oprops.get("description") or oprops.get("text"))})
            words = oprops.get("body") or oprops.get("description") or oprops.get("text") or ""
        if since is not None:
            source["completeFrom"] = since
        # A long message is cut around the ask. Only where the ask itself was not found is it missing.
        if any(m.get("cut") and m["path"] == origin_path for m in source.get("messages") or []):
            incomplete.append("the message the task was made from is cut short, and what it asks was not found in it")
    people = [_ref(p) for p in props.get("people") or [] if _ref(p)]
    names = [_name(_get(host, c, cache)) for c in people]
    theirs = emails_of([{"value": email} for c in people for email in ((_get(host, c, cache) or {}).get("properties") or {}).get("emails") or []], owner)
    later = []
    if origin is not None and said is not None:
        if there or theirs:
            later = later_meetings(host, transcript_kinds(host) if kinds is None else kinds, props, theirs, there, _ref((origin.get("properties") or {}).get("meeting")), said, as_of,
                                   _name_parts(" ".join(names + [owner["name"] or ""])), cache, owner,
                                   offered(source, people, names, owner, origin, cache))
        if origin["kind"] == MAIL:
            later += later_mails(host, origin, props, thread_paths, said, as_of, cache, owner)
    # Both ends of the thread are read, so its newest message is among these. Nothing said after the
    # moment of the read counts, and neither does a time before the task's own.
    spoken = [at for at in (_at(host, m.get("at")) for m in thread) if at is not None and at <= as_of]
    quiet = max(spoken + ([said] if said is not None else []), default=None)
    out = {
        "owner": {"name": owner["name"] or "the owner"},
        "now": _iso(as_of),
        "task": {"path": path, "name": props.get("name"), "description": _clean(props.get("description"), 900), "status": props.get("status"),
                 "said": heard, "dueDay": props.get("dueDay"),
                 "people": [{"contact": c, "name": name} for c, name in zip(people, names)]},
        "source": source,
        "later": later,
        "calendar": calendar_since(host, people, said, as_of, cache),
        "similar": similar(host, task, thread_paths, as_of, near),
        "corrections": corrections(host, cache),
        "ownCorrections": own_corrections(host, path, as_of),
        "ownerSays": owner_says(host, path, source.get("messages") or [], as_of, cache),
        "pulls": pulls(host, origin, [words, props.get("name"), props.get("description")], said, as_of) if origin is not None else [],
        "quietSince": _iso(quiet) if quiet is not None else None,
        "checkedThrough": _iso(as_of),
    }
    # Under whom the words the task quotes stand in its meeting's record, where it was made from one.
    if quoted:
        out["task"]["quoted"] = quoted
    # When the owner put a closed suggestion back: what ended it before that does not end it again.
    if props.get("putBackAt"):
        out["task"]["putBackAt"] = props["putBackAt"]
    failed = _FAILED.pop(id(host), [])
    if failed:
        incomplete.append("%d %s failed, so something may be missing" % (len(failed), "read" if len(failed) == 1 else "reads"))
    out["incomplete"] = incomplete
    if unread:
        out["originUnread"] = True
    # A read that failed, or a part of the thread that could not be read: `advise` writes no verdict
    # to settle, merge or drop on such a packet.
    if failed or any("could not be read" in note for note in incomplete):
        out["readFailed"] = True
    return {"output": out}
