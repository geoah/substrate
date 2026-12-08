"""What one meeting rests on, read from the records: the packet a checker judges.

Input: {"preparation": "<id>", "event": "<kind>/<id>", "slot": "<start>"}. Output: the meeting, who is
in it, and numbered candidates, each found by a hard signal and carried with its own words so the
checker reads the source and not a summary of it:

  invite     what the invitation itself links (settled here, no model needed)
  arranged   what was said between the owner and the people in it around the time it was set up
  series     the previous meeting of the same title, and what it left
  subject    records found by the title's distinctive words
  task       open and suggested tasks made from any of the above, or found by the title

Sharing a person is never a signal by itself. For a meeting with one other person, one task that
person asked for (the first of a task's `people`, or its only one) comes back apart, as `between`: the
newest one the owner took on, and where there is none the newest that is still a suggestion, unless
its check found it done, a duplicate or not the owner's. It is a task like any other, not a kind of
its own. A task that only shares a person with the meeting is not in the packet at all (today 7). It
writes nothing.

EVERY CALL SERVES ONE PREPARATION. `preparation` is the id of the record `prepare` wrote and the agent
was delivered. It is read first, and the call is refused, with nothing else read, unless it is there, is
for a meeting, was written within the last 24 hours, and names this `event` and this `slot`. So what a
crafted message can make the agent read is the one meeting it was asked to prepare.

A meeting whose end has passed answers {"ended": true} and nothing else.

A CANDIDATE MADE OF A MEETING'S NOTES CARRIES WHEN THAT MEETING BEGAN (today 9): the start of the
meeting the transcript names (`held_at`), never the transcript's own `at`, which is when its document
was made. Where no meeting is known it carries no time, and is named by the day its notes were made.

A REPLAY reads the store as it stood at an earlier moment. It is not an argument: the tool card does not
declare it, and a call's arguments arrive under `args`, so nothing an agent sends can ask for one. A
harness that runs this body itself hands `{"args": {...}, "replay": {"asOf": "<instant>"}}`, and with
`replay` there the preparation is not asked for and an ended meeting is still read.
"""

import datetime
import re

P = "providers.substrate.reamde.dev/"
EVENT, SERIES = P + "google/calendarevent", P + "google/calendarseries"
ADDRESS = P + "google/emailaddress"
GOOGLE_ACCOUNT, SLACK_ACCOUNT = P + "google/account", P + "slack/account"
MAIL = P + "google/gmailmessage"
SLACK, SLACK_USER, SLACK_ROOM = P + "slack/message", P + "slack/user", P + "slack/conversation"
CONTACT = "substrate.reamde.dev/core/contact"
KIND = "substrate.reamde.dev/core/kind"
TASK = "substrate.reamde.dev/tasks/task"
LIST = "substrate.reamde.dev/tasks/list"
PREPARATION = "substrate.reamde.dev/today/preparation"
ADVICE = "substrate.reamde.dev/today/advice"

BOUND = datetime.timedelta(hours=24)   # how long a preparation may be acted on
LARGE = 8                # more people than this: nothing by person at all
ARRANGED_BEFORE = datetime.timedelta(days=4)
ARRANGED_AFTER = datetime.timedelta(hours=3)
ARRANGED_READ = 30       # the newest messages of the window that are read
SUBJECT_DAYS = 45
SERIES_DAYS = 21
TEXT = 1400              # characters of one message or note a candidate carries
THREAD = 8               # messages of one thread a candidate carries
MAX_CANDIDATES = 14
MAX_TAGS = 6             # chat tags of one message that are read as names
MAX_TAGS_IN_ALL = 40     # and of one packet
SUBJECT_READ = 60        # hits of one sort of record that are asked for
SUBJECT_HITS = 8         # and how many of them are looked at, after the cut by date
ONE_WORD = 6             # letters a title's only distinctive word needs to be searched for
BREAK = "[…]"            # between two parts of one record that are not next to each other in it
# Two clocks: a meeting may start this long after its own notes say they were made and still be theirs.
STARTS_BEFORE = datetime.timedelta(minutes=5)
# And notes are made within this long of when their meeting began: another occurrence of the series,
# a cancelled one of a week before, is not the meeting these notes are of.
HELD_WITHIN = datetime.timedelta(hours=12)
MAX_BETWEEN = 1          # tasks open between the owner and the one other person that are shown
ADVICE_READ = 20         # suggested tasks whose check is read to see whether they are still open
GONE = ("settled", "merge", "drop")   # verdicts of a check that say a suggestion is no longer open
# Words a title is made of that say nothing about its subject.
PLAIN = set("""a an and the of for to with in on at by from sync standup stand up weekly daily monthly biweekly
meeting call chat catch catchup check checkin 1:1 1on1 one team all hands review session discussion intro
debrief interview round planning plan update updates office hours external internal w eng core working group
notes agenda re fwd invitation""".split())
SCHEDULING = re.compile(r"\b(calendar|schedul\w*|time|meet\w*|chat|sync|call|slot|invite\w*|book\w*|"
                        r"catch up|set up|tomorrow|monday|tuesday|wednesday|thursday|friday|next week)\b", re.I)
URL = re.compile(r"https?://[^\s<>\"')\]]+")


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
    """A read that answers nothing where a kind is not declared here: a repository without Slack, or
    without mail, still gets what the rest can give."""
    try:
        return call(*args, **kwargs)
    except Exception as error:  # noqa: BLE001
        if "unknown type" not in str(error) and "not found" not in str(error):
            host.log("gather: a read failed: %s" % str(error)[:200])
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


def _clean(text, cap=TEXT):
    text = re.sub(r"<[^>]{0,400}>", lambda m: m.group(0) if m.group(0).startswith(("<@", "<#", "<http")) else " ", text or "")
    text = re.sub(r"[ \t\r\f\v]+", " ", text)
    text = re.sub(r"\n\s*\n+", "\n", text).strip()
    return text if len(text) <= cap else text[:cap].rstrip() + " …"


def _name(record):
    props = (record or {}).get("properties") or {}
    given, family = (props.get("givenName") or "").strip(), (props.get("familyName") or "").strip()
    name = (props.get("realName") or props.get("name") or "").strip()
    if name and any(c.isupper() for c in name):
        return name
    if given or family:
        return (given + " " + family).strip()
    return name or (props.get("title") or "").strip()


NOTICES = re.compile(r"^(invitation|updated invitation|accepted|declined|tentatively accepted|canceled event|cancelled event|"
                     r"proposed new time|notification|reminder)\b", re.I)


def subject_of(title, names):
    """A title's subject: its parts between dashes, bars and brackets, each without the plain words and
    the people's names. The first part of two words or more is its phrase."""
    parts = []
    for part in re.split(r"\s+[-\u2013\u2014|:/]\s+|[()\[\],<>]|\s+x\s+", title or ""):
        words = subject_words(part, names)
        if words:
            parts.append(words)
    words = [w for part in parts for w in part]
    phrase = next((" ".join(part) for part in parts if len(part) >= 2), None)
    return words, phrase


def about(text, words, phrase):
    """Whether a text is about the subject: it holds the phrase, or most of the words (two at least),
    or the one word where the subject is a single word."""
    low = (text or "").lower()
    if phrase and phrase.lower() in low:
        return True
    distinct = set(x.lower() for x in words)
    held = sum(1 for w in distinct if re.search(r"(?<![a-z0-9])%s(?![a-z0-9])" % re.escape(w), low))
    need = 1 if len(distinct) == 1 else max(2, -(-len(distinct) * 6 // 10))
    return held >= need


def subject_words(title, names):
    """The words of a title that could name its subject: not the plain words meetings are called by,
    and not the names of the people in it."""
    skip = set(PLAIN)
    for name in names:
        skip.update(w.lower() for w in re.split(r"[^A-Za-z0-9]+", name) if w)
    words = [w for w in re.split(r"[^A-Za-z0-9.+#-]+", title or "") if w]
    kept = [w for w in words if w.lower() not in skip and len(w) > 1 and not w.isdigit()]
    return kept


def bound(host, args, now):
    """Why this call is refused, or None. Every call serves one preparation `prepare` wrote: it is
    there, it is for a meeting, it is less than a day old, and it names this event and this slot."""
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
    if props.get("reason") != "meeting":
        return "that preparation is not for a meeting"
    made = _at(host, asked.get("createdAt"))
    if made is None or now - made > BOUND:
        return "that preparation is more than 24 hours old"
    if not args.get("event") or args.get("event") != props.get("event"):
        return "the event is not the one that preparation names"
    mine, theirs = _at(host, args.get("slot")), _at(host, props.get("slot"))
    if mine is None or mine != theirs:
        return "the slot is not the one that preparation names"
    return None


def find_event(host, path, slot):
    """The event as the window read gives it, so an occurrence of a repeating one comes with its own
    time. `path` names a calendar event, or an occurrence by its own id, and the row is the one of
    exactly that kind and id that starts at `slot`. Nothing else is looked for: no other id that begins
    alike, and no record of another kind."""
    kind, _, rid = (path if isinstance(path, str) else "").rpartition("/")
    start = _at(host, slot)
    if kind not in (EVENT, SERIES) or not rid or start is None:
        return None
    window = {"at": {"gte": _iso(start - datetime.timedelta(minutes=1)), "lt": _iso(start + datetime.timedelta(minutes=1))}}
    # Both calendar kinds in one read, and the one kind alone where the other is not declared here.
    rows = _list(host, [EVENT, SERIES], window, limit=200) or _list(host, [kind], window, limit=200)
    for row in rows:
        if row.get("kind") == kind and row.get("id") == rid:
            return row
    return None


def stored_path(event):
    """The record a reference can hold to: the event itself, or the series a computed occurrence is of
    (its id before the final `_<slot>`)."""
    if event.get("computed"):
        return "%s/%s" % (event["kind"], event["id"].rpartition("_")[0])
    return "%s/%s" % (event["kind"], event["id"])


def owner_of(host, cache):
    """The owner's addresses, contacts and chat identities, read off their connected accounts. An
    attendee marked `self` is not trusted for this: on a calendar someone shared, it is that person."""
    owner = {"contacts": set(), "users": set(), "slack_user_ids": set(), "emails": set()}
    for account in _list(host, [GOOGLE_ACCOUNT], limit=10):
        email = ((account.get("properties") or {}).get("email") or "").lower()
        if "@" not in email:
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
        if name and len(name) > len(owner.get("name") or ""):
            owner["name"] = name
    return owner


def _domain(email):
    return email.rpartition("@")[2] if "@" in email else ""


def invited(props, owner):
    """Who an invitation names, before anything is read about them: each distinct address that is not
    a room, with whether it is the owner's (one of their accounts' addresses; where the accounts name
    none, the attendee marked `self`) and whether it only set the meeting up."""
    listed = [e for e in props.get("attendees") or [] if isinstance(e, dict)]
    for key in ("organizer", "creator"):
        if isinstance(props.get(key), dict):
            listed.append(dict(props[key], _role=key))
    entries, seen = [], set()
    for entry in listed:
        email = entry.get("value") or entry.get("email") or ""
        email = email.lower() if isinstance(email, str) else ""
        if not email or entry.get("resource") or email in seen or email.endswith("calendar.google.com"):
            continue
        seen.add(email)
        entries.append({"email": email, "entry": entry, "role": entry.get("_role"),
                        "mine": email in owner["emails"] or (not owner["emails"] and bool(entry.get("self")))})
    return entries


def outside(entries, owner):
    """Whether someone invited is from outside: an attendee whose address is at none of the domains
    the owner's accounts are at. Where no account says, everyone is."""
    domains = {_domain(e) for e in owner["emails"]} or {_domain(e["email"]) for e in entries if e["mine"]}
    return any(_domain(e["email"]) not in domains for e in entries if not e["mine"] and not e["role"])


def people(host, entries, cache, owner, large):
    """The others in a meeting, each with the contact the store has for them. Whoever holds one of the
    owner's addresses is the owner; where the accounts name none, the attendee marked `self` is. In a
    large meeting nobody is looked up: each is the name the invitation gives."""
    others = []
    for item in entries:
        entry, email, contact = item["entry"], item["email"], None
        if not large:
            address = _get(host, _ref(entry.get("address")), cache)
            contact = _ref(((address or {}).get("properties") or {}).get("contact"))
        if item["mine"] or (contact is not None and contact in owner["contacts"]):
            if not owner["emails"] and contact:
                owner["contacts"].add(contact)
                owner["name"] = owner.get("name") or _name(_get(host, contact, cache))
            continue
        if item["role"]:
            continue  # an organiser who is not attending is not in the room
        record = _get(host, contact, cache) if contact else None
        others.append({"email": email, "contact": contact, "name": _name(record) or entry.get("displayName") or email.split("@")[0],
                       "declined": entry.get("responseStatus") == "declined", "users": set()})
    return others


def chat_identities(host, owner, others):
    for person in [owner] + others:
        contacts = person["contacts"] if "contacts" in person else ({person["contact"]} if person.get("contact") else set())
        for contact in contacts:
            for user in _list(host, [SLACK_USER], {"contact": {"eq": contact}}, limit=5):
                person["users"].add(SLACK_USER + "/" + user["id"])
                if "slack_user_ids" in person:
                    uid = (user.get("properties") or {}).get("userId")
                    if isinstance(uid, str) and uid:
                        person["slack_user_ids"].add(uid)


MENTION = re.compile(r"<@([A-Z0-9]+)(?:\|[^>]*)?>")


def _mentions(host, text, cache, owner_users, owner_user_ids=None):
    """A chat tag as a name: "@Ana Lima", and "@you" for the owner, so a reader can tell who was asked.
    The owner's own tags always resolve to "@you" first; of the remaining people tagged, the first
    MAX_TAGS in one text are looked up, and MAX_TAGS_IN_ALL in one packet; a tag past either reads
    "@someone"."""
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
        return "@" + (_name(row) or "someone")
    return MENTION.sub(name, text or "")


def _message(host, row, cache, names):
    props = row.get("properties") or {}
    author = _ref(props.get("user"))
    # The text is cut to its cap first, so the tags that are looked up are the ones that are shown.
    return {"at": props.get("at"), "by": names.get(author) or _name(_get(host, author, cache)) or "someone",
            "text": _mentions(host, _clean(props.get("text") or props.get("title")), cache, names.get("_owner") or (), names.get("_owner_ids")), "path": row["kind"] + "/" + row["id"],
            "url": props.get("permalink")}


def arranged(host, event, owner, others, cache, names, as_of):
    """Direct messages between the owner and someone in the meeting, around when it was set up: the
    few said nearest that moment, and only where one of them is about finding a time."""
    props = event.get("properties") or {}
    made = _at(host, props.get("created"))
    if made is None or not others:
        return []
    out = []
    since, until = made - ARRANGED_BEFORE, min(made + ARRANGED_AFTER, as_of)
    for person in others:
        for user in sorted(person["users"]):
            for room in _list(host, [SLACK_ROOM], {"user": {"eq": user}}, limit=3):
                path = SLACK_ROOM + "/" + room["id"]
                rows = _list(host, [SLACK], {"channel": {"eq": path}, "at": {"gte": _iso(since), "lt": _iso(until)}},
                             limit=ARRANGED_READ, order="at:desc")
                timed = [(abs((_at(host, (r.get("properties") or {}).get("at")) or made) - made), r) for r in rows]
                timed.sort(key=lambda pair: (pair[0], pair[1]["id"]))
                near = sorted((r for _, r in timed[:THREAD]), key=lambda r: ((r.get("properties") or {}).get("at") or "", r["id"]))
                if not near:
                    continue
                messages = [_message(host, r, cache, names) for r in near]
                if not any(SCHEDULING.search(m["text"]) for m in messages):
                    continue  # the same two people talking is not this meeting being set up
                out.append({"via": "arranged", "kind": "direct messages", "title": "Direct messages with " + person["name"],
                            "record": messages[-1]["path"], "key": path, "url": messages[-1]["url"], "at": messages[-1]["at"],
                            "messages": messages, "_near": timed[0][0]})
    out.sort(key=lambda c: (c["_near"], c["key"]))
    return out[:3]


def _search(host, q, kinds, k=12, mode="hybrid"):
    hits = _read(host, host.records.search, q, kinds, k=k, mode=mode)
    return list(hits or [])


def _hit_record(hit):
    return hit.get("record") if isinstance(hit, dict) and "record" in hit else hit


def transcript_kinds(host):
    kinds = []
    for row in _list(host, [KIND], limit=600):
        if row.get("id", "").endswith("/transcript"):
            kinds.append(row["id"])
    return kinds


def same_people(host, row, emails, cache):
    """Whether a transcript is of a meeting with these people: it names the event it was of, and at
    least half of that event's attendees, the owner apart, are in this one."""
    held = _get(host, _ref((row.get("properties") or {}).get("meeting")), cache)
    theirs = set()
    for entry in ((held or {}).get("properties") or {}).get("attendees") or []:
        email = (entry.get("value") or entry.get("email") or "") if isinstance(entry, dict) else ""
        if isinstance(email, str) and email and not entry.get("resource"):
            theirs.add(email.lower())
    theirs -= emails["owner"]
    return bool(theirs) and 2 * len(theirs & emails["others"]) >= len(theirs)


def held_at(host, row, cache):
    """When a meeting's transcript or notes were said, as an instant: the start of the meeting they
    name (`meeting`), read off that event. Never the record's own `at`, which is when its document
    was made, some minutes after the meeting or an hour (today 9). None where it names no meeting,
    where the meeting cannot be read or has no start, and where the meeting is not the one these
    notes are of: it starts later than the document was made, so it had not begun, or more than
    twelve hours before it, as another occurrence of its series does."""
    props = (row or {}).get("properties") or {}
    held = _get(host, _ref(props.get("meeting")), cache)
    began, made = _at(host, ((held or {}).get("properties") or {}).get("at")), _at(host, props.get("at"))
    if began is None or (made is not None and (began > made + STARTS_BEFORE or began < made - HELD_WITHIN)):
        return None
    return _iso(began)


def previous(host, kinds, slot, title, repeats, emails, cache, as_of, owner_name=""):
    """The last meeting of the same title that left a transcript or notes, and the lines that matter of
    it: its next steps, and wherever the owner is named. A title alone is not a series: for a meeting
    that does not repeat, the transcript must be of a meeting with the same people."""
    if not kinds or not title:
        return []
    until = min(slot - datetime.timedelta(minutes=30), as_of)
    rows = _list(host, kinds, {"title": {"eq": title}, "at": {"gte": _iso(slot - datetime.timedelta(days=SERIES_DAYS)), "lt": _iso(until)}},
                 limit=4, order="at:desc")
    for row in rows:
        props = row.get("properties") or {}
        text = props.get("text") or ""
        if len(text) < 200:
            continue  # it left nothing: the one before it may have
        if not repeats and not same_people(host, row, emails, cache):
            continue
        # It is named by the day it was held, or else by the day its notes were made; and it carries
        # a time only where the meeting it is of says one.
        began = held_at(host, row, cache)
        return [{"via": "series", "kind": "previous meeting", "title": "%s, %s" % (title, (began or props.get("at") or "")[:10]),
                 "record": row["kind"] + "/" + row["id"], "key": row["kind"] + "/" + row["id"], "url": props.get("externalUrl"), "at": began,
                 "text": excerpt(text, names=[owner_name.split(" ")[0]] if owner_name else ())}]
    return []


def excerpt(text, cap=3200, names=()):
    """Of a long note or transcript: its next steps and decisions where it has them, and the turns in
    which the owner is named, since what was put on someone who was not there is said, not listed.
    Else its opening."""
    plain = re.sub(r"\\([\[\]\-._*#])", r"\1", text)
    parts = []
    said, turns = 0, re.split(r"\n\s*\n", plain)
    for i, turn in enumerate(turns):
        if said > 1400:
            break
        if len(turn) < 600 and any(n and re.search(r"\b%s\b" % re.escape(n), turn) for n in names) and not turn.lstrip().startswith(("-", "*", "#")):
            piece = "\n".join(t.strip() for t in turns[max(0, i - 1):i + 2])
            parts.append(piece)
            said += len(piece)
    for heading in (r"next steps", r"action items", r"decisions", r"summary"):
        found = re.search(r"(?im)^[^\w\n]*%s[^\w\n]*$" % heading, plain)
        if found:
            parts.append(plain[found.start():found.start() + 1500])
    body = ("\n%s\n" % BREAK).join(parts) if parts else plain[:cap]
    return _clean(body, cap)


def speaks(text, name):
    """Whether someone of this name speaks in a transcript: a line opens with the name, after a time or
    marks, and a colon follows. Being talked about is not it."""
    wanted = sorted({n for n in (name or "", (name or "").split(" ")[0]) if len(n) > 1}, key=len, reverse=True)
    if not wanted:
        return False
    return re.search(r"(?im)^[\s>*_#\-\[\]()\d:.]*(?:%s)\b[^:\n]{0,24}:" % "|".join(re.escape(n) for n in wanted), text or "") is not None


def lines_about(text, words, cap=1800):
    """The turns of a transcript in which any of `words` is said next to arranging to meet."""
    plain = re.sub(r"\\([\[\]\-._*#])", r"\1", text)
    turns = re.split(r"\n\s*\n", plain)
    keep = set()
    for i, turn in enumerate(turns):
        if SCHEDULING.search(turn) and any(re.search(r"\b%s\b" % re.escape(w), turn, re.I) for w in words):
            keep.update(range(max(0, i - 2), min(len(turns), i + 4)))
        if sum(len(turns[k]) for k in keep) > cap:
            break
    # Turns next to each other read on; where some are left out between two, BREAK says so, and no
    # quote stands across it.
    out, last = [], None
    for i in sorted(keep):
        if last is not None and i != last + 1:
            out.append(BREAK)
        out.append(turns[i].strip())
        last = i
    return _clean("\n".join(out), cap)


def arranged_in_meeting(host, event, others, kinds, owner_name, as_of, cache):
    """A meeting held shortly before this one was set up, in which someone in it asked for the time."""
    props = event.get("properties") or {}
    made = _at(host, props.get("created"))
    if made is None or not kinds or len(others) > 3:
        return []
    out = []
    until = min(made + datetime.timedelta(hours=2), as_of)
    rows = _list(host, kinds, {"at": {"gte": _iso(made - datetime.timedelta(hours=30)), "lt": _iso(until)}}, limit=12, order="at:desc")
    for row in rows:
        text = (row.get("properties") or {}).get("text") or ""
        firsts = [p["name"].split(" ")[0] for p in others if p["name"]]
        if not any(re.search(r"\b%s\b" % re.escape(f), text) for f in firsts):
            continue
        said = lines_about(text, firsts + [owner_name.split(" ")[0]] if owner_name else firsts)
        if len(said) < 40:
            continue
        p = row.get("properties") or {}
        began = held_at(host, row, cache)
        out.append({"via": "arranged", "kind": "an earlier meeting", "title": "%s, %s" % (p.get("title") or "A meeting", (began or p.get("at") or "")[:10]),
                    "record": row["kind"] + "/" + row["id"], "key": row["kind"] + "/" + row["id"], "url": p.get("externalUrl"), "at": began, "text": said})
    return out[:2]


def shown(thread, hit, cap=THREAD):
    """The messages of a long thread a candidate carries: its first three, its last, and always the
    one the search found, which is why the thread is here at all."""
    if len(thread) <= cap:
        return thread
    keep = set(range(3)) | set(range(len(thread) - (cap - 3), len(thread)))
    at = next((i for i, r in enumerate(thread) if r["id"] == hit), None)
    if at is not None and at not in keep:
        keep.discard(len(thread) - (cap - 3))
        keep.add(at)
    return [thread[i] for i in sorted(keep)]


def by_subject(host, words, phrase, kinds, since, cache, names, owner, as_of, mine_only, skip, chat):
    """Messages, mail and notes found by the title's own words, newest first among the best matches, a
    chat message carried with the thread it opened. Each sort of record is searched by itself, so a
    repository without one of them still finds the others, and each is cut by date before it is cut by
    number. `chat` false leaves the chat out."""
    if not words:
        return []
    q = " ".join(words[:6])
    rows = []
    for group in ([SLACK] if chat else []), [MAIL], kinds:
        if not group:
            continue
        # More is asked for than is looked at: what is too old is set aside before the cut by number.
        hits = _search(host, q, group, k=SUBJECT_READ)
        if phrase:
            hits += _search(host, '"%s"' % phrase, group, k=SUBJECT_READ // 2, mode="lexical")
        dated = []
        for hit in hits:
            row = _hit_record(hit)
            at = _at(host, ((row or {}).get("properties") or {}).get("at"))
            if row is not None and at is not None and since <= at <= as_of:
                dated.append(row)
        rows += dated[:SUBJECT_HITS]
    out, seen = [], set(skip)
    for row in rows:
        props = row.get("properties") or {}
        text = props.get("text") or props.get("body") or props.get("snippet") or ""
        heading = props.get("subject") or props.get("title") or ""
        path = row["kind"] + "/" + row["id"]
        if path in seen or not about(heading + " " + text, words, phrase) or NOTICES.search(heading):
            continue
        if row["kind"] == SLACK:
            root = _ref(props.get("parent")) or path
            if root in seen:
                continue
            seen.add(root)
            opener = _get(host, root, cache) if root != path else row
            thread = [opener or row]
            if (((opener or row).get("properties") or {}).get("replyCount")) or root != path:
                replies = _list(host, [SLACK], {"parent": {"eq": root}, "at": {"lt": _iso(as_of)}}, limit=40, order="at")
                thread += [r for r in replies if r["id"] != thread[0]["id"]]
            if not any(r["id"] == row["id"] for r in thread):
                # The message that was found is past what was read of its thread: it is shown all the same.
                thread = [thread[0]] + sorted(thread[1:] + [row], key=lambda r: ((r.get("properties") or {}).get("at") or "", r["id"]))
            room = _get(host, _ref(props.get("channel")), cache)
            messages = [_message(host, r, cache, names) for r in shown(thread, row["id"])]
            mine = any(_ref((r.get("properties") or {}).get("user")) in owner["users"] for r in thread)
            room_name = ((room or {}).get("properties") or {}).get("name")
            out.append({"via": "subject", "kind": "chat thread", "title": "%s, %d %s" % ("#" + room_name if room_name else "A group conversation", len(thread), "message" if len(thread) == 1 else "messages"),
                        "record": thread[0]["kind"] + "/" + thread[0]["id"], "key": root, "url": (thread[0].get("properties") or {}).get("permalink"),
                        "at": (thread[-1].get("properties") or {}).get("at"), "messages": messages, "ownerTookPart": mine})
        elif row["kind"] in kinds:
            seen.add(path)
            spot = (text.lower().find(phrase.lower()) if phrase else -1)
            body = excerpt(text) if spot < 0 else _clean(text[max(0, spot - 300):spot + 1500], 1800)
            # The owner took part where they speak in it. Being named, or invited, is not that.
            # It carries a time only where its meeting says one; it keeps its place by its own.
            began = held_at(host, row, cache)
            out.append({"via": "subject", "kind": "meeting notes", "title": "%s, %s" % (heading or "A meeting", (began or props.get("at") or "")[:10]),
                        "record": path, "key": path, "url": props.get("externalUrl"), "at": began, "text": body,
                        "ownerTookPart": speaks(text, owner.get("name")), "_when": began or props.get("at")})
        else:
            # One candidate a mail thread. A mail that names no thread is keyed by itself.
            thread = _ref(props.get("thread")) or props.get("threadId")
            key = "%s#%s" % (MAIL, thread) if thread else path
            if key in seen:
                continue
            seen.add(key)
            sender = (props.get("from") or [{}])[0]
            out.append({"via": "subject", "kind": "mail", "title": props.get("subject") or props.get("title") or "A mail", "record": path, "key": key, "at": props.get("at"),
                        "messages": [{"at": props.get("at"), "by": sender.get("name") or sender.get("value") or "someone", "text": _clean(text), "path": path}]})
    mine = [c for c in out if c.get("ownerTookPart")]
    rest = [] if mine_only else [c for c in out if not c.get("ownerTookPart")]
    mine.sort(key=lambda c: c.get("_when") or c.get("at") or "", reverse=True)
    rest.sort(key=lambda c: c.get("_when") or c.get("at") or "", reverse=True)
    return (mine + rest)[:5]


def invite_links(event):
    props = event.get("properties") or {}
    out, seen = [], set()
    for item in props.get("attachments") or []:
        url = item.get("fileUrl")
        if url and url not in seen:
            seen.add(url)
            out.append({"title": item.get("attachmentTitle") or item.get("title") or "Attached file", "url": url})
    for url in URL.findall(props.get("description") or ""):
        url = url.rstrip(".,;")
        if url in seen or "calendly.com/cancellations" in url or "calendly.com/reschedulings" in url or "tel.meet" in url or "linkedin.com" in url:
            continue
        seen.add(url)
        host_name = re.sub(r"^www\.", "", url.split("/")[2])
        out.append({"title": host_name, "url": url})
    return out[:4]


def tasks_for(host, others, candidates, words, phrase, large, as_of, replay, cache):
    """The open and suggested tasks that belong to a meeting: the ones made from a candidate and the
    ones found by the title, and apart from them the one that is open between the owner and one other
    person.

    A task is between the two of them when the other person is who asked for it: the first of its
    `people`, which is the asker, or its only one. Being tagged on someone else's request is sharing a
    person, and a task that only shares a person is not the meeting's. Of the ones they asked for, one
    comes back: the newest the owner took on, and where there is none the newest suggestion its check
    has not found done, a duplicate or not the owner's. A replay cannot know what a check said then,
    so it reads none."""
    # A replay cannot know what was open then, so it reads every task written before the moment.
    where = None if replay else {"status": {"in": ["open", "proposed"]}}
    live = [t for t in _list(host, [TASK], where, limit=800 if replay else 400, order="createdAt:desc")
            if (_at(host, t.get("createdAt")) or as_of) <= as_of]
    sources = set()
    for c in candidates:
        sources.add(c["record"])
        for m in c.get("messages") or []:
            sources.add(m["path"])
    contacts = {p["contact"] for p in others if p.get("contact")}
    linked, asked = [], []
    for task in live:
        props = task.get("properties") or {}
        origin = _ref(props.get("origin"))
        text = (props.get("name") or "") + " " + (props.get("description") or "")
        people = [_ref(p) for p in props.get("people") or []]
        entry = {"record": TASK + "/" + task["id"], "name": props.get("name"), "status": props.get("status"),
                 "said": (props.get("originAt") or task.get("createdAt") or "")[:10], "description": _clean(props.get("description"), 500), "origin": origin}
        if origin in sources:
            linked.append(dict(entry, via="task", why="made from a candidate"))
        elif words and about(text, words, phrase):
            linked.append(dict(entry, via="task", why="found by the title's words"))
        elif not large and len(others) == 1 and people and people[0] in contacts:
            asked.append((task["id"], entry))
    # What the owner took on comes before what is only suggested; each newest first, as they were read.
    between = [entry for _, entry in asked if entry["status"] != "proposed"][:MAX_BETWEEN]
    looked = 0
    for rid, entry in asked:
        if len(between) >= MAX_BETWEEN or looked >= ADVICE_READ:
            break
        if entry["status"] != "proposed":
            continue
        if not replay:
            looked += 1
            advice = _get(host, ADVICE + "/" + rid, cache)
            if ((advice or {}).get("properties") or {}).get("verdict") in GONE:
                continue
        between.append(entry)
    return linked[:6], between


def projects_for(host, event_stored, candidates, words, phrase, others, large):
    """Active projects (`tasks/list`) linked to this meeting by explicit source attachment, title match,
    or (on non-large meetings) shared attendees/lead."""
    rows = _list(host, [LIST], {"status": {"eq": "active"}}, limit=200)
    if not rows:
        return []
    candidate_refs = {event_stored} if event_stored else set()
    for c in candidates:
        if c.get("record"):
            candidate_refs.add(c["record"])
        for m in c.get("messages") or []:
            if m.get("path"):
                candidate_refs.add(m["path"])
    contacts = {p["contact"] for p in others if p.get("contact")} if not large else set()
    matched = []
    seen = set()
    for row in rows:
        path = row["kind"] + "/" + row["id"]
        if path in seen:
            continue
        props = row.get("properties") or {}
        name = (props.get("name") or "").strip()
        desc = (props.get("description") or "").strip()
        row_sources = {_ref(s) for s in (props.get("sources") or []) if _ref(s)}
        row_people = {_ref(p) for p in (props.get("people") or []) if _ref(p)}
        lead = _ref(props.get("lead"))
        if lead:
            row_people.add(lead)
        via = None
        why = None
        if candidate_refs & row_sources:
            via = "source"
            why = "a candidate or event source is attached to this project"
        elif words and about(name + " " + desc, words, phrase):
            via = "title"
            why = "the meeting title matches this project"
        elif contacts and (contacts & row_people):
            via = "person"
            why = "someone in this meeting works on this project"
        if via:
            seen.add(path)
            matched.append({"record": path, "name": name or row["id"], "via": via, "why": why})
        if len(matched) >= 6:
            break
    return matched


def clashes_for(host, event, slot, ends):
    """Same-day timed calendar events that overlap [slot, ends), skipping self, cancelled, and transparent."""
    day_start = slot.astimezone(datetime.timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0)
    day_end = day_start + datetime.timedelta(days=1)
    window = {"at": {"gte": _iso(day_start), "lt": _iso(day_end)}}
    rows = _list(host, [EVENT, SERIES], window, limit=200) or _list(host, [EVENT], window, limit=200)
    out = []
    seen = set()
    for row in rows:
        if row.get("kind") == event.get("kind") and row.get("id") == event.get("id"):
            continue
        props = row.get("properties") or {}
        if props.get("status") == "cancelled" or props.get("transparency") == "transparent":
            continue
        raw_start = props.get("at")
        raw_end = props.get("endsAt")
        # Date-only strings represent all-day entries; only report timed overlaps.
        if not isinstance(raw_start, str) or "T" not in raw_start:
            continue
        ev_start = _at(host, raw_start)
        if ev_start is None:
            continue
        ev_end = _at(host, raw_end) if raw_end else ev_start
        if ev_end is None or ev_end <= ev_start:
            ev_end = ev_start
        if ev_start < ends and ev_end > slot:
            path = row["kind"] + "/" + row["id"]
            if path in seen:
                continue
            seen.add(path)
            out.append({
                "record": path,
                "title": (props.get("title") or props.get("summary") or "Untitled event").strip(),
                "start": raw_start,
                "end": raw_end,
                "status": props.get("status"),
            })
    out.sort(key=lambda c: (c.get("start") or "", c.get("record") or ""))
    return out[:8]


def main(input, host):
    # A direct call, a host call and an agent's tool call hand the caller's arguments under `args`. A
    # replay is asked for beside them, never among them: no argument reaches it.
    asked = input.get("replay")
    input = input.get("args") or input
    replay = asked if isinstance(asked, dict) else None
    cache = {}
    now = datetime.datetime.now(datetime.timezone.utc)
    if replay is None:
        refusal = bound(host, input, now)
        if refusal:
            return {"output": {"refused": refusal}}
    as_of = (_at(host, replay.get("asOf")) if replay else None) or now
    event = find_event(host, input.get("event"), input.get("slot"))
    if event is None:
        return {"output": {"error": "no such event at that time"}}
    props = event.get("properties") or {}
    slot = _at(host, props.get("at"))
    if slot is None:
        return {"output": {"error": "the event has no start that can be read"}}
    ends = _at(host, props.get("endsAt")) or slot
    if replay is None and ends <= now:
        # The meeting is over: nothing is prepared for it, and `admit` writes nothing.
        return {"output": {"ended": True}}
    owner = owner_of(host, cache)
    entries = invited(props, owner)
    # How many are coming is counted off the invitation, before anyone is looked up: a large meeting
    # gets nothing by person, so nothing is read about the people in it.
    large = sum(1 for e in entries if not e["mine"] and not e["role"] and e["entry"].get("responseStatus") != "declined") > LARGE
    external = outside(entries, owner)
    others = people(host, entries, cache, owner, large)
    present = [p for p in others if not p["declined"]]
    chat_identities(host, owner, [] if large else present)
    names = {}
    for person in present:
        for user in person["users"]:
            names[user] = person["name"]
    for user in owner["users"]:
        names[user] = "the owner"
    names["_owner"] = set(owner["users"])
    names["_owner_ids"] = set(owner["slack_user_ids"])
    title = (props.get("title") or "").strip()
    everyone = [p["name"] for p in others] + [p["email"].split("@")[0].replace(".", " ") for p in others] + [owner.get("name") or ""] + [e.split("@")[0].replace(".", " ") for e in owner["emails"]]
    for email in owner["emails"]:
        everyone.append(_domain(email).split(".")[0])  # the owner's own organisation says nothing either
    words, phrase = subject_of(title, everyone)
    repeats = bool(props.get("recurringEventId") or props.get("originalStartTime") or event.get("computed") or props.get("recurrenceLines")
                   or re.search(r"_\d{8}T\d{6}Z$", event.get("id") or ""))
    made = _at(host, props.get("created"))
    # A meeting that repeats, or was set up long ago, was not arranged in last week's messages.
    fresh = not repeats and made is not None and slot - made <= datetime.timedelta(days=21)
    kinds = transcript_kinds(host)
    candidates = []
    organizer = props.get("organizer") if isinstance(props.get("organizer"), dict) else {}
    organizer_email = organizer.get("value") or organizer.get("email") or ""
    organizer_email = organizer_email.lower() if isinstance(organizer_email, str) else ""
    # Who set it up is the owner by their accounts' addresses; `self` only where no account says.
    organizer_is_owner = organizer_email in owner["emails"] if owner["emails"] else bool(organizer.get("self"))
    if not large and fresh:
        # With a few people, what was said with each of them. With more, only with whoever set it up.
        nearby = present if len(present) <= 3 else [p for p in present if p["email"] == organizer_email]
        candidates += arranged(host, event, owner, nearby, cache, names, as_of)
        candidates += arranged_in_meeting(host, event, present, kinds, owner.get("name") or "", as_of, cache)
    emails = {"owner": set(owner["emails"]) | {e["email"] for e in entries if e["mine"]},
              "others": {e["email"] for e in entries if not e["mine"] and not e["role"]}}
    candidates += previous(host, kinds, slot, title, repeats, emails, cache, as_of, owner.get("name") or "")
    # The title's words find its subject only when there are enough of them to mean one thing: two, or
    # one long word for a meeting that happens once. A meeting that repeats is searched only among the
    # threads the owner took part in, and a large one that repeats not at all: its series is what it
    # rests on. A meeting with someone from outside is not searched for in the chat.
    enough = len(words) >= 2 or (len(words) == 1 and not repeats and len(re.sub(r"[^A-Za-z]", "", words[0])) >= ONE_WORD)
    if enough and not (repeats and large):
        days = 14 if repeats else SUBJECT_DAYS
        candidates += by_subject(host, words, phrase, kinds, slot - datetime.timedelta(days=days), cache, names, owner, as_of, repeats,
                                 [c["record"] for c in candidates], not external)
    else:
        words, phrase = [], None
    linked, between = tasks_for(host, present, candidates, words, phrase, large, as_of, replay is not None, cache)
    for task in linked:
        candidates.append({"via": "task", "kind": "task, " + task["status"], "title": task["name"], "record": task["record"], "key": task["record"],
                           "at": task["said"], "text": task["description"], "why": task["why"], "origin": task["origin"]})
    candidates = candidates[:MAX_CANDIDATES]
    for n, c in enumerate(candidates, 1):
        c["n"] = n
        c.pop("_near", None)
        c.pop("_when", None)
    projects = projects_for(host, stored_path(event), candidates, words, phrase, others, large)
    clashes = clashes_for(host, event, slot, ends)
    return {"output": {
        "owner": {"name": owner.get("name") or "the owner", "emails": sorted(owner["emails"])},
        "meeting": {"path": event["kind"] + "/" + event["id"], "stored": stored_path(event), "title": title, "start": props.get("at"), "end": props.get("endsAt"),
                    "made": props.get("created"), "changed": props.get("updated"), "repeats": repeats,
                    "organizer": "the owner" if organizer_is_owner else (organizer.get("displayName") or organizer.get("value") or None),
                    "description": _clean(re.sub(r"<[^>]+>", " ", props.get("description") or ""), 700),
                    "people": [{"name": p["name"], "email": p["email"], "contact": p["contact"], "declined": p["declined"]} for p in others],
                    "size": len(present), "large": large, "external": external, "subject": words, "phrase": phrase},
        "invite": invite_links(event),
        "candidates": candidates,
        "between": between,
        "projects": projects,
        "clashes": clashes,
        "checkedThrough": _iso(as_of),
    }}
