"""What a checker may put on a meeting, checked in code before it is written.

Input: {"preparation", "event", "slot", "purpose": {"text", "from"}, "links": [{"record", "relation",
"quote", "why", "inferred"}], "raise": [{"text", "from"}]}. `record` is the path of a candidate in the
packet `gather` gives for the same meeting, or of the one message of its thread the quote is from, and
`from` the position of a link in `links`, counted from 1.

EVERY CALL SERVES ONE PREPARATION, as `gather`'s does: `preparation` is read first, and the call is
refused, with nothing else read and nothing written, unless it is there, is for a meeting, is less than
a day old, and names this `event` and this `slot`.

A link is kept only when its candidate is in the packet, its relation is one the way it was found
allows, and its quote is one contiguous passage, word for word, of the very record it names. A task is
kept only when the title's words found it, or the link it was made from is kept in this same call. In a
large meeting only the previous occurrence is kept. A purpose or a thing to raise is kept only while
the link it rests on is. What fails is dropped, never repaired, and the answer says what was dropped
and why. It writes one `today/dossier`, the id the occurrence's own.

A replay (`{"args": {...}, "replay": {...}}`, handed by a harness that runs this body itself, never an
argument) skips the preparation.
"""

import datetime
import hashlib
import re

DOSSIER = "substrate.reamde.dev/today/dossier"
CORRECTION = "substrate.reamde.dev/today/correction"
PREPARATION = "substrate.reamde.dev/today/preparation"
GATHER = "substrate.reamde.dev/today/gather"

BOUND = datetime.timedelta(hours=24)   # how long a preparation may be acted on
MAX_LINKS = 3
MAX_RAISE = 3
INVITE_LETTERS = 40      # letters an invitation's own words need before a purpose may rest on them
# The relation a link may claim, by how its candidate was found.
ALLOWED = {
    "arranged": {"arranged"},
    "series": {"previous"},
    "subject": {"subject"},
    "task": {"task"},
}
LABEL = {"arranged": "Arranged here", "previous": "Previous occurrence", "subject": "Same subject", "task": "Your task"}


# ---- a quote stands: the same code in admit.py and advise.py ----------------------
BREAK = "[…]"   # between two parts of one record that are not next to each other in it


def _flat(text):
    text = (text or "").replace("\u2019", "'").replace("\u2018", "'").replace("\u201c", '"').replace("\u201d", '"')
    text = re.sub(r"\\([\[\]\-._*#])", r"\1", text)
    text = re.sub(r"<(?:[^|>]*\|)?([^>]*)>", r"\1", text)   # a chat link or tag reads as its label
    text = re.sub(r"[*_~`]", "", text)
    return re.sub(r"\s+", " ", text).strip().lower()


def _spoken(text):
    """A flat text as speech is compared: without the sounds a speaker makes ("um", "uh"), a comma,
    and a word said twice over ("I, I can check"), which a transcript writes and a quote of it
    often leaves out. A line's end that a model wrote as a backslash and an n is a space."""
    text = re.sub(r"(?<![\w'-])(?:u+m+|u+h+m*|erm?|h+m+|m+h*m+)(?![\w'-])", " ", text.replace("\\n", " "))
    text = re.sub(r"\s+", " ", re.sub(r",(?=\s|$)", " ", text)).strip()
    return re.sub(r"(?<![\w'-])([^\W\d][\w']*)(?: \1(?![\w'-]))+", r"\1", text)


def _inside(text, at):
    """Whether the character at `at` is inside a word: a letter or a digit, or an apostrophe or a
    hyphen with one on both sides, so "can't" and "non-blocking" are each one word."""
    if at < 0 or at >= len(text):
        return False
    if text[at].isalnum():
        return True
    return text[at] in "'-" and 0 < at < len(text) - 1 and text[at - 1].isalnum() and text[at + 1].isalnum()


def stands(quote, source):
    """Whether a quote stands in a source: one contiguous passage of it, word for word once marks,
    spacing, case and a speaker's fillers are set aside, that begins and ends where words do. It holds at least three
    letters or digits, two of them together. Nothing joins two parts: an ellipsis stands only where
    the source has one, and never across the mark a packet puts between two parts of a record."""
    needle = _spoken(_flat(quote if isinstance(quote, str) else ""))
    if len(re.findall(r"[^\W_]", needle)) < 3 or not re.search(r"[^\W_]{2}", needle):
        return False
    # What a packet shows of a long record is parts of it, with BREAK between two that are not next
    # to each other there. A quote stands in one part: across a break it would join two places.
    for part in (source if isinstance(source, str) else "").split(BREAK):
        hay = _spoken(_flat(part))
        at = hay.find(needle)
        while at >= 0:
            end = at + len(needle)
            if not (_inside(hay, at - 1) and _inside(hay, at)) and not (_inside(hay, end - 1) and _inside(hay, end)):
                return True
            at = hay.find(needle, at + 1)
    return False
# ---- end of the shared code -------------------------------------------------------


def _at(host, text):
    if not isinstance(text, str) or not text:
        return None
    try:
        return host.observed.parse_instant(text)
    except ValueError:
        return None


def _short(text, cap):
    text = re.sub(r"\s+", " ", text if isinstance(text, str) else "").strip()
    return text if len(text) <= cap else text[:cap - 1].rstrip() + "…"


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


def misshapen(args):
    """What is wrong with the shape of a choice, or None: `links` and `raise` are lists of objects,
    `purpose` is an object, and a `from` is a position in `links` or the word "invite"."""
    for name in ("links", "raise"):
        value = args.get(name)
        if value is None:
            continue
        if not isinstance(value, list):
            return "`%s` is a list of objects" % name
        for n, item in enumerate(value, 1):
            if not isinstance(item, dict):
                return "%s[%d] is not an object" % (name, n)
    purpose = args.get("purpose")
    if purpose is not None and not isinstance(purpose, dict):
        return "`purpose` is an object: {text, from}"
    for name, items in (("purpose", [purpose] if purpose else []), ("raise", args.get("raise") or [])):
        for item in items:
            rests = item.get("from")
            if rests is None or (isinstance(rests, str) and rests == "invite"):
                continue
            if isinstance(rests, bool) or not isinstance(rests, int):
                return "`from` in `%s` is a position in `links`, counted from 1, or \"invite\"" % name
    return None


def link_id(meeting, key, relation):
    """One id for one link: the meeting's stored record (the series, for an occurrence of one), the
    candidate's stable key and the relation. So it is the same at the next check and at the next
    occurrence, and the owner's "Not related" holds."""
    return hashlib.sha256(("%s\x1f%s\x1f%s" % (meeting, key, relation)).encode("utf-8")).hexdigest()[:16]


def refused(host):
    """The ids of the links the owner said are not related, on any dossier: never offered again, for
    this occurrence or the next. Every correction that names a link is read, page after page. None
    where they could not be read, and then nothing is written."""
    out, after = set(), None
    try:
        while True:
            page = host.records.list([CORRECTION], where={"link": {"exists": True}}, first=200, after=after) or {}
            rows = page.get("records") or []
            for row in rows:
                link = (row.get("properties") or {}).get("link")
                if link:
                    out.add(link)
            cursor = page.get("cursor")
            if not rows or not cursor or cursor == after:
                return out
            after = cursor
    except Exception as error:  # noqa: BLE001
        host.log("admit: the corrections could not be read: %s" % str(error)[:200])
        return None


def substantial(description):
    """Whether an invitation says enough in its own words for a purpose to rest on it: a join address
    alone, or a line of boilerplate, is not it."""
    words = re.sub(r"https?://\S+|www\.\S+|\S+@\S+", " ", description or "")
    return sum(1 for c in words if c.isalpha()) >= INVITE_LETTERS


def judge(link, by_record, words, meeting, no, kept_sources):
    """One link as it would be written and its candidate, or why it is dropped."""
    record, relation = link.get("record"), link.get("relation")
    candidate = by_record.get(record) if isinstance(record, str) else None
    if candidate is None:
        return None, None, "no such candidate in the packet"
    if not isinstance(relation, str) or relation not in ALLOWED.get(candidate["via"], ()):
        return None, None, "a candidate found as %s cannot be %s" % (candidate["via"], relation if isinstance(relation, str) else "that")
    if meeting.get("large") and relation != "previous":
        return None, None, "in a large meeting only the previous occurrence is kept"
    quote = _short(link.get("quote"), 320)
    if relation == "task":
        # A task is kept for what it was made from, or for the title's own words. Never for being near.
        if candidate.get("why") != "found by the title's words" and candidate.get("origin") not in kept_sources:
            return None, None, "a task is kept with the link it was made from, or when the title's words found it"
        record = candidate["record"]
    elif not stands(quote, words.get(record)):
        # The words are the ones `gather` read from the records a moment ago, in this same call, and
        # the record is the one the link names: a quote found in another message is not moved there.
        return None, None, "the quote is not one contiguous passage of the record it names"
    lid = link_id(meeting["stored"], candidate.get("key") or candidate["record"], relation)
    if lid in no:
        return None, None, "the owner said this is not related"
    url = candidate.get("url")
    for m in candidate.get("messages") or []:
        if m["path"] == record and m.get("url"):
            url = m["url"]
    return {"id": lid, "relation": relation, "label": LABEL[relation], "record": record, "thread": candidate["record"],
            "title": _short(candidate.get("title"), 120), "at": candidate.get("at"), "quote": quote if relation != "task" else None,
            "why": _short(link.get("why"), 260), "url": url, "inferred": bool(link.get("inferred"))}, candidate, None


def main(input, host):
    # A direct call, a host call and an agent's tool call hand the caller's arguments under `args`. A
    # replay is asked for beside them, never among them: no argument reaches it.
    replay = isinstance(input.get("replay"), dict)
    input = input.get("args") or input
    if not replay:
        refusal = bound(host, input, datetime.datetime.now(datetime.timezone.utc))
        if refusal:
            return {"output": {"refused": refusal}}
    wrong = misshapen(input)
    if wrong:
        return {"output": {"refused": wrong}}
    asked = {name: input[name] for name in ("event", "slot", "preparation") if input.get(name)}
    packet = host.functions.call(GATHER, asked) or {}
    if packet.get("ended"):
        # The meeting is over: nothing is written for it.
        return {"output": {"ended": True}}
    if packet.get("refused"):
        return {"output": {"refused": packet["refused"]}}
    if packet.get("error") or not packet.get("meeting"):
        # A meeting that was called off or deleted is not there to be read: nothing is written.
        return {"output": {"error": packet.get("error") or "the meeting could not be read"}}
    meeting = packet["meeting"]
    no = refused(host)
    if no is None:
        return {"output": {"refused": "what the owner said is not related could not be read, so nothing was written; try again"}}
    # A link names its candidate by a record: the candidate's own, or a message of its thread.
    by_record, words = {}, {}
    for c in packet.get("candidates") or []:
        by_record[c["record"]] = c
        words[c["record"]] = c.get("text") or ""
        for m in c.get("messages") or []:
            by_record.setdefault(m["path"], c)
            words[m["path"]] = m.get("text") or ""
    links = input.get("links") or []
    kept, first, same, dropped, kept_sources = {}, {}, {}, [], set()
    # The links that quote a record are settled first, so a task can be held to the one it was made from.
    order = [i for i, link in enumerate(links, 1) if link.get("relation") != "task"]
    order += [i for i, link in enumerate(links, 1) if link.get("relation") == "task"]
    for index in order:
        entry, candidate, why = judge(links[index - 1], by_record, words, meeting, no, kept_sources)
        if why is None and entry["id"] in first:
            same[index] = first[entry["id"]]
            why = "the same link twice"
        elif why is None and len(kept) >= MAX_LINKS:
            why = "over the limit of %d" % MAX_LINKS
        if why is not None:
            dropped.append({"link": index, "why": why})
            continue
        kept[index] = entry
        first[entry["id"]] = index
        if entry["relation"] != "task":
            kept_sources.add(candidate["record"])
            kept_sources.update(m["path"] for m in candidate.get("messages") or [])
    dropped.sort(key=lambda d: d["link"])
    position = {index: n for n, index in enumerate(sorted(kept), 1)}
    for index, original in same.items():
        position[index] = position[original]
    kept = [kept[index] for index in sorted(kept)]
    purpose = input.get("purpose") or {}
    purpose_text = _short(purpose.get("text"), 240)
    rests = purpose.get("from")
    purpose_from = None
    if not purpose_text:
        purpose_text = None
    elif rests == "invite":
        # The invitation's own words may give the purpose of a meeting that happens once, where it
        # says something. One that repeats would say the same line every time.
        if meeting.get("repeats"):
            dropped.append({"purpose": True, "why": "a meeting that repeats takes no purpose from its invitation"})
            purpose_text = None
        elif not substantial(meeting.get("description")):
            dropped.append({"purpose": True, "why": "the invitation says too little in its own words to rest a purpose on"})
            purpose_text = None
    elif not position.get(rests):
        dropped.append({"purpose": True, "why": "it rests on nothing that was kept"})
        purpose_text = None
    else:
        # The link it rests on, so a reader drops the purpose with a link the owner says is not related.
        purpose_from = kept[position[rests] - 1]["id"]
    raise_ = []
    for item in (input.get("raise") or [])[:MAX_RAISE + 2]:
        text, rests = _short(item.get("text"), 200), item.get("from")
        if text and rests != "invite" and position.get(rests) and len(raise_) < MAX_RAISE:
            raise_.append({"text": text, "link": kept[position[rests] - 1]["id"]})
        elif text:
            dropped.append({"raise": _short(text, 60), "why": "it rests on nothing that was kept"})
    now = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    props = {
        # The stored record, as `gather` read it: the event itself, or the series an occurrence is of.
        "event": {"ref": meeting["stored"]},
        "slot": meeting.get("start"),
        "links": kept,
        "raise": [r["text"] for r in raise_],
        "raiseFrom": raise_,
        "invite": packet.get("invite") or [],
        "between": [{"ref": t["record"]} for t in packet.get("between") or []],
        # Tasks that only share a person are not written since today 7; an earlier dossier's are cleared.
        "held": [],
        "heldCount": 0,
        "tasks": [{"ref": l["record"]} for l in kept if l["relation"] == "task"],
        "sources": [{"ref": l["record"]} for l in kept],
        "external": bool(meeting.get("external")),
        "checkedAt": now,
        "checkedThrough": packet.get("checkedThrough") or now,
        # An event that says no end holds until it starts: a dossier always says until when.
        "validUntil": meeting.get("end") or meeting.get("start"),
        "writtenAt": now,
    }
    # A put merges into the record that is there, so what no longer stands is cleared by name: the
    # purpose of an earlier check, and what a dossier written before version 5 held.
    props.update({"purpose": purpose_text, "purposeFrom": purpose_from, "since": None, "after": None, "readFirst": None})
    host.effects.put(DOSSIER, meeting["path"].rpartition("/")[2], properties=props)
    return {"output": {"kept": len(kept), "purpose": bool(purpose_text), "raise": len(raise_), "dropped": dropped}}
