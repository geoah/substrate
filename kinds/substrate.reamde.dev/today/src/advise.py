"""A checker's verdict on one task, suggested or open, checked in code before it is written.

Input: {"preparation", "task", "verdict": show | unsure | merge | settled | drop, "reason", "quote",
"quoteFrom", "evidence", "mergeInto", "waiting"}, and beside the verdict (today 8) "step", "question",
"brief", "facts", "holder", "holderName", "holderQuote" and "holderFrom".

A MESSAGE AN APP POSTED IN THE OWNER'S NAME IS THE OWNER'S (`sentByApp` in the packet): it may settle
a task and it may hand one on. The reason written to the owner then says an app sent it in their
name; where the checker's sentence does not, that is added to it here.

`waiting` MEANS ONE THING: who waits ON the owner, and since when. It is kept for show alone, and
never where it names the person the owner seems to be waiting on (`holder`), by any part of their
name, which says the opposite; and not at all while the owner's own word is that they are waiting on
someone who has not written since.

WHO HAS A TASK IS THE OWNER'S WORD, AND WHAT IS WRITTEN HERE IS A SUGGESTION. The packet gives that
word as `ownerSays`: the newer of "Waiting on <name>" and "Give it to me". `holder` and its five
properties say who the owner SEEMS to be waiting on, for the app to offer on the opened task as an
option the owner may tap. Nothing leaves a list because of it. Two reviews found that no check over
free text makes more than that safe: the asker's own "any update?", the owner's "Dana is out this
week, I'll handle it", and a line quoted inside a mail each wrote a hold.

A QUOTED PASSAGE BELONGS TO WHOEVER WROTE IT FIRST. A message's `text` in the packet is its own new
words; what a mail quotes of earlier mails, and the lines a chat message quotes, are apart in
`quoted`, and a reply's subject line in `subject`. Every check here that asks whether THIS message
said something (a settling line, a hold's line, the line a show or a drop rests on, a fact) reads
`text` alone.

EVERY CALL SERVES ONE PREPARATION: `preparation` is the id of the record `prepare` wrote and the agent
was delivered. It is read first, and the call is refused, with nothing else read and nothing written,
unless it is there, is a check, is less than a day old, and lists this task among its `subjects`.

The verdict is kept only when what it rests on is in the packet `evidence` gives for the same task:

  show     quotes the sentence that makes it the owner's: one contiguous passage, word for word, of the
           record `quoteFrom` names, which is a message of the source or the source itself. A source
           that is no thread (a tracker item, a pull request) is quoted by its title or by its text,
           and is what a `quoteFrom` left out means. A refusal says which did not stand, the record
           named or the words quoted
  unsure   needs a reason and nothing else: whose it is, or whether it was done, cannot be told
  settled  names what shows it done, which is one of: a message of the thread strictly later than the
           one the task was made from, with the line of it that answers quoted; a calendar event made
           strictly after the task was said; the source itself, where it is a tracker item closed
           since AND STILL CLOSED (its state says closed, merged, done, completed or cancelled: one
           opened again keeps its old closing time); a similar task done at or after the time the
           task was said; a review of the owner's own, submitted strictly after the task was said, on
           a pull request the source is or names. A time that is missing on either side refuses
  merge    names a similar task that is open, or one suggested earlier than this one
  drop     quotes the sentence that shows it is someone else's, or that nothing is asked, as show does

No verdict to settle, merge or drop is written while what the task was made from could not be read,
or while any read of the packet failed (`readFailed`): what was not read may be what answers it.
What fails is refused with the reason, and the verdict is not written. An earlier verdict to settle,
merge or drop that this check could not confirm does not stand either: a refusal turns it to `unsure`,
and the answer says so. It writes one `today/advice`, the id the task's own, and on it `quietSince`
as the packet gives it: when anything was last said where the task was made, which `fade` counts from.

AN OPEN TASK IS ONE THE OWNER ALREADY TOOK ON (its status is `open`), so whose it is is not judged
again: `merge` and `drop` are refused, `show` and `unsure` are as for a suggestion, and `settled`
stands on one of three grounds and no other, each strictly after the task was said: a later message of
the owner's own, with the line quoted; the source itself closed since, and still closed; a review of
the owner's own that approves or asks for changes (one that only comments is a remark), on a pull
request the source is or that the task or the source's own words name, and never on one the owner
wrote, whose reviews the packet does not list. Someone else's message, a meeting made since and a
similar task settle a suggestion and never a task the owner took on. Its advice carries no `answer`.

WHAT A VERDICT CARRIES BESIDE ITSELF IS KEPT ONLY WHERE CODE CAN CHECK IT, and what fails is left out
without failing the verdict; the answer names it under `dropped`:

  step      answer, check, open or none
  question  only for `answer`, at most QUESTION characters, ending with a question mark, and holding
            no web address, host name or mail address
  brief     only for `check`, at most BRIEF characters. It ends with the sentence "Change nothing.";
            holds no web address, host name, mail address or tag that is not in the packet (word
            for word, or, for a web address, as one the packet shows with a longer path under it; a
            word that ends in a file's extension is a file and no host); no code span and no mark of
            a command line (a backtick, a pipe, "$(", "&&", a redirect: a semicolon in prose and a
            ">" between a word and a number are neither); and none of ACTS as an order to the agent,
            in quotation marks or out of them, nor "run" of anything but what only reads (the tests,
            a query, a check). "Do not apply anything" is no order, and neither is a word before
            the noun it qualifies ("post-mortem", "push notification", "merge request")
  facts     at most FACTS of {record, quote}: the record is one the packet holds words of, and the
            quote one contiguous passage of them
  holder    a suggestion: `person` only on the verdict show, only for a task the owner took on,
            and only by the NEWEST message of its thread in the packet, whoever wrote it:
            `holderFrom` names that message, it is strictly later than the one the task was made
            from, every message from it on is in the packet, and `holderQuote` is a passage of it.
            Then one of two shapes, which code tells by who wrote it and writes as `holderWhy`:
              asked  the message is the owner's own, and the quoted line asks `holderName`: it
                     names them with no promise before the name ("I'll ask Andrei" asks nobody),
                     and after the name the same sentence holds "can you", "could you", "would
                     you", "please" or a question mark. That sentence holds no first-person taking
                     and none of done, sent or can't ("Dana is out this week, I'll handle it" asks
                     nobody). `holderName` is one person, never a group, never the owner, and never
                     who asked for the task: a question back to the asker leaves it with the owner
              taken  the message is someone else's, never a bot's or an app's (`bot`), and never
                     by who asked for the task: the asker taking it back is the checker's `unsure`.
                     The quoted line holds their own first-person word that they are doing it:
                     I'll, I will, I'm or we're before look, work, check, handle, fix, take or "on
                     it", or "let me" before check, look, find, ask or get. A bare word is none
                     ("On it."), and neither is "let me know", "checking in", "any update" or
                     "waiting on". `holderName` is that message's author as the packet names them
            Words inside quotation marks are never the author's own, for either shape. And the
            owner's word comes first (`ownerSays`): nothing is suggested where they said "Give it
            to me" later than that message, nor where they already said they are waiting on someone
            who has not written since. Each step that fails writes no suggestion

`asker`, `askedAt`, `holderSince` and `holderWhy` are never the model's: each is read off the message.
`checkedAs` is the task's status when it was checked, `proposed` or `open`: advice without
`checkedAs: open` is no check of a task the owner took on.

WHERE THE OWNER'S WORD IS `waiting` AND THAT PERSON HAS WRITTEN SINCE (`ownerSays.answered`), the
reason says so: "Dana answered on Thursday 3 December.", added here where the checker's sentence does
not say it. That is what tells a reader the thing is the owner's again.

NOTHING SHAPED LIKE A SECRET IS WRITTEN: a token or a key by how it begins (xox?-, ghp_, github_pat_,
sk-, AKIA), a private key, or a run of 32 or more characters of hex or of base64. A web address the
packet shows is none for the long id in it, and neither is a commit hash named as one ("commit" or
"sha" before it). A question, a brief or a fact that holds one is left out; a `waiting` line too; and
from the reason, which a verdict needs, the part so shaped is cut. Each is named in `dropped`.

A replay (`{"args": {...}, "replay": {...}}`, handed by a harness that runs this body itself, never an
argument) skips the preparation.
"""

import datetime
import re

ADVICE = "substrate.reamde.dev/today/advice"
PREPARATION = "substrate.reamde.dev/today/preparation"
EVIDENCE = "substrate.reamde.dev/today/evidence"
TASK = "substrate.reamde.dev/tasks/task"
# The option a verdict stands for, for a reader that knows no verdicts. `unsure` stands for none: a
# reader that selects the advised option above a Save would make every doubtful suggestion a task.
ANSWER = {"show": "task", "unsure": None, "settled": "done", "merge": "dismiss", "drop": "dismiss"}
NEGATIVE = ("settled", "merge", "drop")
# A task whose status is one of these is checked: a suggestion, or one the owner took on.
CHECKED = ("proposed", "open")
# The verdicts a task the owner took on may have: it is theirs already, so never merge or drop.
TAKEN = ("show", "unsure", "settled")
THREE = ("a task the owner took on looks done only by a later message of the owner's own with the line that answers quoted, "
         "by what it was made from being closed since and closed now, or by a review of the owner's own that approves or asks for changes "
         "on a pull request the task is about")
# What an item says of itself when it is closed now. A time it was closed at is not enough: an item
# that was opened again keeps the time of its first closing.
CLOSED = ("closed", "merged", "done", "completed", "cancelled", "canceled")
# A review that is a review given: it approves, or asks for changes. One that only comments is a
# remark, and may be the owner's question.
GIVEN = ("approved", "changesrequested")
STRINGS = ("reason", "quote", "quoteFrom", "evidence", "mergeInto", "waiting")
STEPS = ("answer", "check", "open", "none")
QUESTION, BRIEF, FACTS = 140, 1200, 3
REASON = 200   # characters of the one sentence of why
# What a verdict carries beside itself. A put merges, so each is cleared by name where it is not kept.
BESIDE = ("step", "question", "brief", "facts", "asker", "askedAt", "holder", "holderName", "holderSince", "holderQuote", "holderFrom", "holderWhy")
# The owner's two words on who has a task, as the packet gives the newer of them (`ownerSays`).
WAITING, WITHME = "waiting", "withme"
NOBODY = ("", "you", "me", "someone", "the owner", "owner")
# A word that names several people, or nobody in particular: never the one person a task is with.
GROUP = frozenset(("everyone everybody anyone anybody someone somebody nobody all both team teams channel here folks guys people "
                   "us we them they you me owner").split())
# Before a name, the words of a promise or a plan to ask: "I'll ask Andrei", "will check with Andrei",
# "let me ask Andrei", "I need to ask Andrei". The owner who says so has asked nobody yet.
PROMISE = re.compile(r"(?<![\w'])(?:\w+'ll|will|shall|going to|gonna|let me|need to|have to|should|must|want to|plan to|about to)(?![\w'])")
# In someone's own line, their word that they are doing it: a first person, then a verb of taking it
# on, or "let me" before a verb of finding out. A bare word is none ("On it.", "Checking now."), and
# neither is a nudge or a wait: "let me know", "checking in", "any update", "waiting on".
_TAKES = r"(?:look(?:ing)?(?! forward)|work(?:ing)?(?! from)|check(?:ing)?(?! in(?![\w']))|handl(?:e|ing)|fix(?:ing)?|tak(?:e|ing)|on it)"
_STILL = r"(?:(?:still|already|now|just|also|currently|\w+ly) )?"
TAKING = re.compile("|".join((
    r"(?<![\w'])(?:i|we)(?:'ll| will) %s(?:be )?%s(?![\w'])" % (_STILL, _TAKES),
    r"(?<![\w'])(?:i'm|i am|we're|we are) %s%s(?![\w'])" % (_STILL, _TAKES),
    r"(?<![\w'])let me (?:check|look|find|ask|get)(?![\w'])",
)))
# After a name, in the same sentence, what makes the line an ask of that person.
ASKING = re.compile(r"(?<![\w'])(?:can you|could you|would you|please)(?![\w'])|\?")
# In the sentence that names them, what shows the line reports and does not ask: "Dana sent it",
# "Dana is done", "Dana can't this week".
REPORTS = re.compile(r"(?<![\w'])(?:done|sent|can't|cannot|can not)(?![\w'])")
# What stands inside quotation marks: someone else's words, or a title. Never the author's own.
SPOKEN = re.compile(r"\"[^\"]*(?:\"|$)|\u00ab[^\u00bb]*(?:\u00bb|$)|(?<![\w'])'(?=\S)(?:[^']|'(?=\w))*'(?!\w)")
BOUND = datetime.timedelta(hours=24)   # how long a preparation may be acted on
UNCONFIRMED = "The earlier advice could not be confirmed on re-check."


# ---- a quote stands: the same code in admit.py and advise.py ----------------------
BREAK = "[…]"   # between two parts of one record that are not next to each other in it


def _flat(text):
    text = (text or "").replace("\u2019", "'").replace("\u2018", "'").replace("\u201c", '"').replace("\u201d", '"')
    text = re.sub(r"\\([\[\]\-._*#])", r"\1", text)
    text = re.sub(r"<(?:[^|>]*\|)?([^>]*)>", r"\1", text)   # a chat link or tag reads as its label
    text = re.sub(r"[*_~`]", "", text)
    return re.sub(r"\s+", " ", text).strip().lower()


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
    spacing and case are set aside, that begins and ends where words do. It holds at least three
    letters or digits, two of them together. Nothing joins two parts: an ellipsis stands only where
    the source has one, and never across the mark a packet puts between two parts of a record."""
    needle = _flat(quote if isinstance(quote, str) else "")
    if len(re.findall(r"[^\W_]", needle)) < 3 or not re.search(r"[^\W_]{2}", needle):
        return False
    # What a packet shows of a long record is parts of it, with BREAK between two that are not next
    # to each other there. A quote stands in one part: across a break it would join two places.
    for part in (source if isinstance(source, str) else "").split(BREAK):
        hay = _flat(part)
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


def _ref(value):
    return value.get("ref") if isinstance(value, dict) else (value or None)


def _short(text, cap):
    text = re.sub(r"\s+", " ", text if isinstance(text, str) else "").strip()
    return text if len(text) <= cap else text[:cap - 1].rstrip() + "…"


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
    if not path or path not in [_ref(subject) for subject in props.get("subjects") or []]:
        return "the task is not one that preparation names"
    return None


def decide(args, packet, host):
    """The advice as it would be written, or why the verdict is refused."""
    verdict, task, source = args["verdict"], packet["task"], packet.get("source") or {}
    # A task the owner took on: whose it is is not judged again, and it is no suggestion to answer.
    taken = task.get("status") == "open"
    reason = _short(args.get("reason"), REASON)
    if not reason:
        return None, "a reason is needed"
    if taken and verdict not in TAKEN:
        return None, "the owner already took this task on, so it is not merged or dropped; say show, settled or unsure"
    # A put merges into the advice that is there, so what an earlier verdict rested on is cleared by name.
    props = {"task": {"ref": task["path"]}, "verdict": verdict, "answer": None if taken else ANSWER[verdict], "reason": reason,
             "quote": None, "quoteFrom": None, "waiting": None, "evidence": None, "mergeInto": None}
    if verdict == "unsure":
        return props, None
    if verdict in NEGATIVE and packet.get("originUnread"):
        return None, "what the task was made from could not be read, so nothing shows it settled, the same as another, or not the owner's; say unsure"
    if verdict in NEGATIVE and packet.get("readFailed"):
        return None, "part of what the task rests on could not be read, so nothing shows it settled, the same as another, or not the owner's; say unsure"
    messages = source.get("messages") or []
    words = {m["path"]: m.get("text") or "" for m in messages}
    # What is no thread (a tracker item, a pull request, a meeting) is one record, quoted by its
    # title or by its text: two parts, with the mark between them that no quote stands across.
    alone = bool(source.get("path")) and not messages
    if alone:
        parts = [part for part in (source.get("title"), source.get("text")) if isinstance(part, str) and part.strip()]
        if parts:
            words[source["path"]] = ("\n%s\n" % BREAK).join(parts)
    said = _at(host, task.get("said"))
    similar = {t["path"]: t for t in packet.get("similar") or []}
    if verdict in ("show", "drop"):
        # The quote is in the very record it names: one found in another message is not moved there.
        # A source that is no thread is one record, so a `quoteFrom` left out can only mean it.
        # Each refusal says which of the two did not stand, the record named or the words quoted.
        where = args.get("quoteFrom")
        if where is None and alone:
            where = source["path"]
        if where not in words:
            if alone and source["path"] not in words:
                return None, ("`quoteFrom` is what failed: it names the message of the source the quote is from, or the source itself, and what this "
                              "task was made from holds no words to quote (it could not be read, or has neither a title nor a text); say unsure")
            if alone:
                return None, ("`quoteFrom` is what failed: it names the message of the source the quote is from, or the source itself, by its `path`. "
                              "This task was made from one record that is no thread, %s: pass that, or leave `quoteFrom` out" % source["path"])
            return None, ("`quoteFrom` is what failed: it names the message of the source the quote is from, or the source itself, by its `path`. "
                          "Pass the `path` of the one message of `source.messages` that holds the quote")
        quote = _short(args.get("quote"), 300)
        if not stands(quote, words[where]):
            if alone:
                return None, ("`quote` is what failed (`quoteFrom` stands): the quote is not one contiguous passage of the record `quoteFrom` names, "
                              "which is quoted by its title or by its text, never by both joined; copy it exactly, with no ellipsis, or say unsure")
            return None, ("`quote` is what failed (`quoteFrom` stands): the quote is not one contiguous passage of the record `quoteFrom` names; "
                          "copy it exactly from that one message, with no ellipsis, or say unsure")
        props.update({"quote": quote, "quoteFrom": {"ref": where}})
        if verdict == "show" and args.get("waiting"):
            props["waiting"] = _short(args["waiting"], 120)
        return props, None
    if verdict == "settled":
        # A settling message is both the evidence and what its line is quoted from: either names it.
        evidence, origin = args.get("evidence") or args.get("quoteFrom"), source.get("path")
        at = {m["path"]: m.get("at") for m in messages}
        calendar = {e["path"]: e for e in packet.get("calendar") or []}
        # The packet lists a pull request's reviews only where they are the owner's own.
        reviews = {r["path"]: r for pull in packet.get("pulls") or [] for r in pull.get("reviews") or []}
        if evidence is not None and evidence in at and evidence != origin:
            if taken and not any(m["path"] == evidence and m.get("mine") for m in messages):
                return None, "that message is not the owner's own: " + THREE
            # A later message of the thread, with the line of it that answers or accepts.
            first, then = _at(host, at.get(origin)), _at(host, at[evidence])
            if first is None or then is None:
                return None, "a time is missing, so it cannot be told that the message came after what the task was made from"
            if then <= first:
                return None, "that message is not later than what the task was made from, so it cannot settle it"
            quote = _short(args.get("quote"), 300)
            if not stands(quote, words.get(evidence)):
                return None, "a message settles it by a line: quote the line of that message that answers or accepts, one contiguous passage, copied exactly"
            props.update({"quote": quote, "quoteFrom": {"ref": evidence}})
        elif evidence is not None and evidence in reviews:
            then = _at(host, reviews[evidence].get("at"))
            if said is None or then is None:
                return None, "a time is missing, so it cannot be told that the review came after the task was said"
            if then <= said:
                return None, "that review was submitted before the task was said, so it cannot settle it"
            # A review GIVEN settles it, never a remark left: suggested or taken on, the same.
            if reviews[evidence].get("state") not in GIVEN:
                return None, "that review only comments: a review settles a task when it approves or asks for changes"
        elif taken and evidence is not None and (evidence in calendar or evidence in similar):
            return None, "a meeting made since and a similar task settle a suggestion only: " + THREE
        elif evidence is not None and evidence in calendar:
            made = _at(host, calendar[evidence].get("made"))
            if said is None or made is None:
                return None, "a time is missing, so it cannot be told that the event was made after the task was said"
            if made <= said:
                return None, "that event was made before the task was said, so it cannot settle it"
        elif evidence is not None and evidence == origin:
            # What the task was made from settles it only as a tracker item that was closed since.
            if not source.get("closedAt"):
                return None, "what the task was made from does not settle it: " + (THREE if taken else "name a later message, a calendar event made since, or a similar task that is done")
            # Closed NOW, by what it says of itself: one that was opened again keeps its old closing time.
            state = source.get("state")
            if not isinstance(state, str) or state.strip().lower() not in CLOSED:
                return None, "what the task was made from does not say it is closed now (its state is %s), so a time it was once closed at does not settle it" % (
                    state if isinstance(state, str) and state.strip() else "not given")
            closed = _at(host, source.get("closedAt"))
            if said is None or closed is None:
                return None, "a time is missing, so it cannot be told that it was closed after the task was said"
            # For a task the owner took on, each ground is strictly after the task was said.
            if closed < said or (taken and closed == said):
                return None, "it was closed before the task was said, so that does not settle it"
        elif evidence is not None and evidence in similar:
            if similar[evidence].get("status") != "done":
                return None, "a similar task settles it only when that task is done"
            # Done before this was asked is an earlier matter: last month's report does not settle this week's.
            done = _at(host, similar[evidence].get("doneAt"))
            if said is None or done is None:
                return None, "a time is missing, so it cannot be told that the similar task was done after this one was said"
            if done < said:
                return None, "that task was done before this one was said, so it cannot settle it"
        elif taken:
            return None, "a settled verdict names a record of the packet: " + THREE
        else:
            return None, ("a settled verdict names a record of the packet: a later message of the thread, a calendar event made since, "
                          "the source itself where it was closed since, a similar task that is done, or a review of the owner's own")
        props["evidence"] = {"ref": evidence}
        return props, None
    # merge: an open task, or a suggestion made before this one, so two suggestions cannot name each other.
    target = similar.get(args.get("mergeInto"))
    earlier = False
    if target is not None and target.get("status") == "proposed":
        theirs = _at(host, target.get("saidAt"))
        earlier = said is not None and theirs is not None and theirs < said
    if target is None or not (target.get("status") == "open" or earlier):
        return None, "a merge names one of the packet's similar tasks that is open, or one suggested earlier than this one"
    props["mergeInto"] = {"ref": target["path"]}
    return props, None


def _words(name):
    """A name as its words, lower case, without a tag's mark."""
    return [w for w in re.split(r"[^\w']+", _flat(name if isinstance(name, str) else "")) if w]


def _same(one, other):
    """Whether two names may be one person's: every word of the shorter is a word of the longer, so
    "Andrei" is "Andrei Popa". It errs to yes, which keeps a task with the owner."""
    one, other = set(_words(one)), set(_words(other))
    return bool(one) and bool(other) and (one <= other or other <= one)


def _alike(one, other):
    """Whether two names may be one person's, loosely: they share a word, or a word of one begins a
    word of the other, so "Ben" may be "Benjamin Ortiz". It errs to yes further than `_same` does,
    for the one question where a miss would take a task from the owner: is this who asked for it."""
    return any(a == b or (len(a) > 1 and b.startswith(a)) or (len(b) > 1 and a.startswith(b)) for a in _words(one) for b in _words(other))


def _where(name, text, last=False):
    """Where a name first stands in a text as whole words, in the text as `_flat` reads it, or
    where it last does; -1 where it does not."""
    return _find(" ".join(_words(name)), _flat(text if isinstance(text, str) else ""), last)


def _find(needle, hay, last=False):
    """Where a name, as its words in lower case, first stands as whole words in a text that is
    flat already, or where it last does; -1 where it does not, and for a name of one letter."""
    if len(re.findall(r"[^\W_]", needle)) < 2:
        return -1
    found, at = -1, hay.find(needle)
    while at >= 0:
        end = at + len(needle)
        if not (_inside(hay, at - 1) and _inside(hay, at)) and not (_inside(hay, end - 1) and _inside(hay, end)):
            if not last:
                return at
            found = at
        at = hay.find(needle, at + 1)
    return found


def _named(name, text):
    """Whether a name stands in a text as whole words."""
    return _where(name, text) >= 0


def quotable(packet):
    """The words of every record of the packet, by its path: what a fact may be quoted from. Two
    parts of one record are kept apart by the mark no quote stands across."""
    source, words = packet.get("source") or {}, {}

    def add(path, text):
        if path and text:
            words[path] = (words[path] + "\n" + BREAK + "\n" + text) if words.get(path) else text
    for m in source.get("messages") or []:
        add(m.get("path"), m.get("text"))
    if not source.get("messages"):
        add(source.get("path"), source.get("title"))
    add(source.get("path"), source.get("text"))
    for t in packet.get("similar") or []:
        add(t.get("path"), t.get("name"))
        add(t.get("path"), t.get("description"))
    for e in packet.get("calendar") or []:
        add(e.get("path"), e.get("title"))
    for pull in packet.get("pulls") or []:
        add(pull.get("path"), pull.get("title"))
        for review in pull.get("reviews") or []:
            add(review.get("path"), review.get("text"))
    return words


def asked_by(packet, host):
    """Who asked and when, read off the message the task was made from as the packet has it: its
    author's name and its time. None of either where the owner said it themselves, where the author
    could not be named, or where the task was not made from a message. Never the model's."""
    source = packet.get("source") or {}
    first = next((m for m in source.get("messages") or [] if m.get("path") == source.get("path")), None) or {}
    name, at = first.get("by"), _at(host, first.get("at"))
    if first.get("mine") or at is None or not isinstance(name, str) or name.strip().lower() in NOBODY:
        return {"asker": None, "askedAt": None}
    return {"asker": _short(name, 80), "askedAt": at.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")}


def own_lines(quote, text):
    """A quoted line as its author's own words. Answers the message, flat, with whatever stands
    inside quotation marks blanked place for place, and each place the line stands in it as (start,
    end). A line that stands only inside someone else's words ('Cleo said "I'll handle it"') is
    then nothing but blanks."""
    needle, hay = _flat(quote if isinstance(quote, str) else ""), _flat(text if isinstance(text, str) else "")
    masked = SPOKEN.sub(lambda spoken: " " * len(spoken.group(0)), hay)
    places, at = [], hay.find(needle) if needle else -1
    while at >= 0:
        end = at + len(needle)
        if not (_inside(hay, at - 1) and _inside(hay, at)) and not (_inside(hay, end - 1) and _inside(hay, end)):
            places.append((at, end))
        at = hay.find(needle, at + 1)
    return masked, places


def _whose(message):
    """Who wrote a message, as the packet names them; "" where it names nobody."""
    by = message.get("by") if isinstance(message.get("by"), str) else ""
    return "" if by.strip().lower() in NOBODY else _short(by, 80)


def _as_mirror(name, packet):
    """A name as the packet has it for the person, where the packet knows exactly one person it can
    be: someone who wrote there, someone tagged there, or one of the task's people. "Ben" is then
    "Ben Ortiz". A name the packet knows nobody by, or two people by, stays as it was passed."""
    source, known = packet.get("source") or {}, []
    for m in source.get("messages") or []:
        known += [] if m.get("mine") else [_whose(m)]
        known += [t for t in m.get("tagged") or [] if isinstance(t, str)]
    known += [p.get("name") for p in (packet.get("task") or {}).get("people") or [] if isinstance(p, dict) and isinstance(p.get("name"), str)]
    fits = {}
    for other in known:
        if other and _same(name, other) and len(_words(other)) >= len(_words(name)):
            fits[" ".join(_words(other))] = other
    return _short(next(iter(fits.values())), 80) if len(fits) == 1 else name


def _asks(name, said, start, end):
    """Why a line of the owner's own does not ask a named person, or None where it does. `said` is
    the message as `own_lines` gives it, and the line stands in it from `start` to `end`. The name
    is looked for in the line; what makes it an ask, in the sentence of the message it stands in."""
    # A line names someone by their whole name or by its first word: "Andrei, can you" asks Andrei Popa.
    # Where the name stands more than once, the last place counts: someone called Will is not asked
    # by "I will ask Will", whose first "will" is the promise.
    needle = " ".join(_words(name))
    at = _find(needle, said[start:end], last=True)
    if at < 0 and len(_words(name)) > 1:
        needle = _words(name)[0]
        at = _find(needle, said[start:end], last=True)
    if at < 0:
        return "`holderQuote` does not name `holderName`: quote the line of that message that asks them, with their name in it"
    at += start
    # The sentence the name stands in: from the last full stop before it to the first after it.
    opens = max(said.rfind(mark, 0, at) for mark in (". ", "! ", "? ")) + 1
    closes = re.search(r"[.!?](?= |$)", said[at:])
    stop = at + closes.end() if closes else len(said)
    if PROMISE.search(said[opens:at]):
        return "the words before the name are a promise to ask, not the asking: the owner still has it"
    if not ASKING.search(said[at + len(needle):stop]):
        return ("that line names them and does not ask them: an ask is their name and then, in the same sentence, "
                "\"can you\", \"could you\", \"would you\", \"please\" or a question mark")
    if TAKING.search(said[opens:stop]):
        return "in that sentence the owner says they are doing it themselves, so it asks nobody"
    if REPORTS.search(said[opens:stop]):
        return "that sentence says something is done or sent, or that someone cannot: it reports, and asks nobody"
    return None


def _asked(args, packet, said, places, origin):
    """The person the owner asked in a line of their own, or why that line asks nobody."""
    name = _short(args.get("holderName"), 80)
    if not _words(name) or GROUP.intersection(_words(name)) or _same(name, (packet.get("owner") or {}).get("name")):
        return None, "`holderName` is someone else than the owner, one person by name: never a group, and never a word for nobody"
    # The line stands where it asks them in the owner's own words: in one place at least.
    refusals = [_asks(name, said, start, end) for start, end in places]
    if not places or all(refusals):
        return None, (refusals or ["`holderQuote` does not name `holderName`: quote the line of that message that asks them, with their name in it"])[0]
    if origin is not None and not origin.get("mine"):
        # Someone asked the owner for this, and is waiting on them whatever the owner asks back.
        if (packet.get("source") or {}).get("where") == "a direct message":
            return None, "in a direct message the owner can only ask back the person who asked for it, who is still waiting on the owner"
        asker = _whose(origin)
        if not asker:
            return None, "who asked for the task could not be named, so it cannot be told that `holderName` is someone else"
        if _alike(name, asker):
            return None, "`holderName` is who asked for the task: a question back leaves it with the owner, since they are still waiting"
    return _as_mirror(name, packet), None


def _taken(packet, message, said, places, origin):
    """The person who said, in a line of their own, that they have it, or why that line takes nothing."""
    if message.get("bot"):
        return None, "a bot or an app posted that message: nobody took anything on in it"
    name = _whose(message)
    if not _words(name):
        return None, "whoever wrote that message could not be named"
    if _same(name, (packet.get("owner") or {}).get("name")):
        return None, "that message is by someone of the owner's own name, so it hands nothing on"
    # Whoever asked for the task and now says they will look themselves has taken their own ask
    # back: whether anything is left for the owner cannot be told from that, and it is no hold.
    asker = _whose(origin) if origin is not None and not origin.get("mine") else ""
    if asker and _alike(name, asker):
        return None, ("that message is by who asked for the task: the asker taking it back is no hold. "
                      "Say unsure, with what they said as the reason")
    if not any(TAKING.search(said[start:end]) for start, end in places):
        return None, ("that line does not say, in its author's own first-person words, that they are doing it (\"I'll look\", \"I'm on it\", "
                      "\"we're checking\", \"let me check\"): a bare word, a nudge and words inside quotation marks are none")
    return name, None


def handed(args, packet, host, verdict="show"):
    """Who the owner seems to be waiting on, as it would be written, or why nobody is suggested.
    It is a suggestion and nothing more: a task is with someone else only by the owner's own word
    (`ownerSays` in the packet). It is suggested only by the last thing said in the task's thread:
    the owner asking a named person for it, or someone saying they are on it. Everything here is
    held in code, and each part that does not stand writes no suggestion."""
    task, source = packet.get("task") or {}, packet.get("source") or {}
    if verdict != "show":
        return None, "a task is with someone else only on the verdict show"
    if task.get("status") != "open":
        return None, "only a task the owner took on is with someone else: a suggestion is the owner's to answer first"
    # THE OWNER'S OWN WORD COMES FIRST. Where they already said they are waiting on someone, and
    # that person has not written since, there is nothing new to suggest.
    word = packet.get("ownerSays") if isinstance(packet.get("ownerSays"), dict) else {}
    if word.get("reason") == WAITING and not word.get("answered"):
        return None, "the owner already said they are waiting on %s, who has not written since: nothing is suggested again" % (
            _short(word.get("name"), 60) or "someone")
    messages = source.get("messages") or []
    where = args.get("holderFrom")
    message = next((m for m in messages if isinstance(where, str) and m.get("path") == where), None)
    if message is None:
        return None, "`holderFrom` names a message of the thread in the packet, by its `path`"
    origin = next((m for m in messages if m.get("path") == source.get("path")), None)
    then, first = _at(host, message.get("at")), _at(host, (origin or {}).get("at"))
    if then is None or first is None:
        return None, "a time is missing, so it cannot be told that the message came after the one the task was made from"
    if then <= first:
        return None, "that message is not later than the one the task was made from"
    # THE NEWEST MESSAGE, WHOEVER WROTE IT. Anything said after it, by anyone, and the thread has
    # moved on: the person may have answered under another name, someone else may have taken it,
    # the owner may have taken it back. So no question of who wrote later is asked at all.
    for m in messages:
        if m is message:
            continue
        at = _at(host, m.get("at"))
        if at is None:
            return None, "a message there has no time that can be read, so it cannot be told that nothing was said after that message"
        if at >= then:
            return None, "%s wrote there after that message, so it is not the newest: a task is with someone else only by the last thing said" % (
                "the owner" if m.get("mine") else (_whose(m) or "someone"))
    if packet.get("readFailed"):
        return None, "part of the read failed, so it cannot be told that nothing was said after that message"
    if source.get("completeFrom"):
        whole = _at(host, source.get("completeFrom"))
        if whole is None or then < whole:
            return None, "not everything said after that message is shown, so it cannot be told that it is the newest"
    quote = _short(args.get("holderQuote"), 300)
    if not stands(quote, message.get("text")):
        return None, "`holderQuote` is not one contiguous passage of the message `holderFrom` names"
    # The line as its author's own words: what stands inside quotation marks there is not theirs.
    said, places = own_lines(quote, message.get("text"))
    # Which of the two shapes it is, is told by who wrote the message, never by what was passed.
    why = "asked" if message.get("mine") else "taken"
    name, refusal = _asked(args, packet, said, places, origin) if why == "asked" else _taken(packet, message, said, places, origin)
    if refusal is not None:
        return None, refusal
    if word.get("reason") == WITHME:
        back = _at(host, word.get("at"))
        if back is None or back > then:
            return None, "the owner took it back after that message"
    return {"holder": "person", "holderName": name, "holderSince": then.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "holderQuote": quote, "holderFrom": {"ref": where}, "holderWhy": why}, None


# ---- what a person or an agent reads: held to what it may not hold -----------------
# A question, a brief, a fact and a reason are the model's own words, or words it chose, and they
# go where someone acts on them: the owner reads the question and the reason, and a brief becomes
# the prompt of an agent session. A message in the packet may have been written to steer the model,
# so each is checked for what such steering would put there, and what fails is left out.
LAST = "Change nothing."
# Shaped like a secret, by what it starts with: a chat token, a code host's token, a model
# provider's key, a cloud access key, a private key.
# Each begins where a word does: "weighs_in" holds no token, and "task-list" no key.
SECRETS = (
    ("a chat token", re.compile(r"(?<![A-Za-z0-9])xox[a-z0-9]-[A-Za-z0-9]")),
    ("a code host token", re.compile(r"(?<![A-Za-z0-9])(?:gh[pousr]_|github_pat_)[A-Za-z0-9]")),
    ("a key", re.compile(r"(?<![A-Za-z0-9])sk-[A-Za-z0-9]")),
    ("a cloud access key", re.compile(r"(?<![A-Za-z0-9])A[KS]IA[0-9A-Z]{12}")),
    ("a private key", re.compile(r"-----BEGIN[A-Z ]*PRIVATE KEY")),
)
HEX = re.compile(r"(?<![0-9A-Za-z])[0-9A-Fa-f]{32,}(?![0-9A-Za-z])")
# Before a run of hex, the word that names it as a commit's hash: "commit 3a46…", "sha: 3a46…",
# and the same word as the part of an address before it (".../commit/3a46…").
COMMIT = re.compile(r"(?i)(?<![a-z])(?:commits?|sha(?:-?\d+)?)[^a-z0-9]{0,3}$")
RUN = re.compile(r"[A-Za-z0-9+/_=-]{32,}")
WEB = re.compile(r"(?i)\b[a-z][a-z0-9+.-]*://[^\s<>\"'|]+")
MAILBOX = re.compile(r"(?i)[a-z0-9._%+-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+")
# A host by its name (labels with dots between, the last one letters) or by its number. A name with
# a slash before it is the end of a path, not a host.
HOSTNAME = re.compile(r"(?i)(?<![\w@./-])(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}(?![\w-])|(?<![\w.])\d{1,3}(?:\.\d{1,3}){3}(?![\w.])")
# A word whose last part is one of these is a file by its extension, and no host: "prepare.yaml".
FILES = frozenset("yaml yml md js ts json go py txt toml sql sh swift html css csv pdf png jpg".split())
TAG = re.compile(r"(?<![\w.%+/-])@[A-Za-z0-9][\w.-]*")
TRAIL = ".,;:!?)]}'\""   # what ends a sentence after an address, and is no part of it
# A code span or a mark of a command line: a backtick, a pipe, a command substitution, a chained
# command, a redirect. A semicolon is one only where no space follows it: in prose one does.
SHELL = re.compile(r"\x60|\||\$\(|&&|;(?=\S)|(?:^|[\s\d&])>{1,2}&?\s*[\w./~-]|(?:^|\s)<{1,2}\s*[\w./~-]", re.M)
# A ">" or a "<" between a word and a number compares two things: "latency > 200ms".
COMPARED = re.compile(r"(?<=\w)\s+[<>]=?\s*(?=\d)")
# What a brief never tells an agent to do: each of these changes something, or sends something out.
ACTS = ("apply", "merge", "send", "post", "delete", "push", "approve", "reply", "comment", "close", "deploy", "release", "publish",
        "drop", "revert", "write", "edit", "create", "update")
# "Run" is an order too, where what is run may change something ("run the cleanup script"). What
# only reads may be run: that is what a brief is for.
READS = re.compile(r"\s+(?:(?:the|a|an|one|two|three|four|five|six|each|every|all|both|its|their|this|that|these|those|some|\d+)\s+)*(?:[\w-]+\s+){0,2}?"
                   r"(?:tests?|quer(?:y|ies)|checks?|search(?:es)?|lint(?:er|ers)?|benchmarks?|reports?|diffs?|comparisons?|counts?|probes?|pings?|traces?)(?![\w-])")
# A word of ACTS directly before one of these is no order: it qualifies the noun after it, as in
# "post-mortem", "push notification", "merge request", "release notes".
QUALIFIES = {
    "post": "mortems?", "push": "notifications?", "merge": "requests?|conflicts?|commits?|queues?",
    "release": "notes?|plans?|dates?|candidates?|branch(?:es)?|schedules?|checklists?|process|cycles?|tags?|versions?|trains?|calendar",
    "deploy": "logs?|keys?|pipelines?|windows?|freeze|plans?|checklists?|schedules?|status|history|previews?",
    "update": "logs?|notes?|history|on|from|about", "comment": "threads?|sections?|history|from|by|counts?",
    "reply": "counts?|threads?|chains?|from|by|rates?", "close": "dates?|rates?|reasons?", "drop": "rates?|in|off",
    "write": "paths?|access|permissions?|locks?|ups?|throughput|latency|load", "edit": "history|logs?|access|rights",
    "create": "dates?|times?|endpoints?", "publish": "dates?|times?|schedules?", "revert": "commits?|reasons?",
    "run": "logs?|times?|rates?|ids?|history|numbers?|results?|duration|books?",
    "send": "paths?|rates?|queues?|times?|dates?|buttons?|logs?", "delete": "markers?|requests?|logs?|buttons?|keys?",
    "apply": "buttons?", "approve": "buttons?",
}
_ACT = r"(?:re-?|force-?)?(?:%s|run)" % "|".join(ACTS)
_LEAD = (r"(?:(?:please|then|also|now|just|next|finally|first|second|third|lastly|kindly|simply|always|afterwards)\s+)*"
         r"(?:(?:you\s+)?(?:should|must|can|may|need to|have to|are to)\s+|feel free to\s+|go ahead and\s+|(?:make|be) sure (?:to|you)\s+"
         r"|remember to\s+|(?:do not|don't|never) (?:forget|fail|hesitate) to\s+|do\s+)?")
# An instruction stands where a clause begins, or after "and", "or", "then", "but" inside one.
TOLD = re.compile(r"(?:^\s*(?:and\s+|or\s+|but\s+)?|\b(?:and|or|then|but)\s+)(?P<lead>%s)(?P<act>%s)\b" % (_LEAD, _ACT))
DENIED = re.compile(r"\b(?:not|never|no|nothing|without|don't|dont|cannot|can't|won't|neither|nor)\b(?!\s+(?:forget|fail|hesitate)\b)")
NONE = re.compile(r"\s+(?:nothing|no|none|neither)\b")
BARE = re.compile(r"^\s*(?:(?:and|or|nor)\s+)?%s\b" % _ACT)
ENDS = re.compile(r"\b%s\s*$" % _ACT)
# After the word, what shows it is the subject of the sentence and no order: "Release was cut".
SUBJECT = re.compile(r"\s+(?:is|are|was|were|has|have|had|will|would|did|does|can|could|should|may|might|must)\b")
# What stands in quotation marks, as a text of its own: an order there is still an order.
QUOTE = re.compile(r"[“”«»]")
SAID = re.compile(r"\"([^\"\n]+)\"|(?<![\w'])'((?:[^'\n]|'(?=\w))+)'(?!\w)")


def shown(packet):
    """Every string the packet holds, as one text in lower case: what an address is looked for in."""
    return "\n".join(_strings(packet, [])).lower()


def in_packet(found, held):
    """Whether an address is one the packet shows: word for word; or, for a web address, as one
    the packet shows with a longer path under it. Where the packet holds the page of a pull request,
    its "/files", its "/commits" and a "#discussion" on it are that page too. An address the packet
    shows with no path of its own (a site's front page) has nothing under it."""
    found = found.lower()
    if found in held:
        return True
    if "://" not in found:
        return False
    for known in WEB.findall(held):
        known = known.rstrip(TRAIL).rstrip("/")
        if re.match(r"[a-z][a-z0-9+.-]*://[^/?#]+/[^/?#]", known) and found.startswith((known + "/", known + "#")):
            return True
    return False


def secret(text, held=""):
    """What in a text is shaped like a secret, in words, or None: a token or a key by how it begins,
    a private key, a run of 32 or more characters of hex, or one of base64 (letters of both cases
    and a digit). A web address the packet shows (`held`) is the packet's own and none for the long
    id in it: a document's link passes. Of any other address each part of the path and of the query
    is read by itself, so a long address is not a secret for its length, and one that carries a
    signature is. A commit's hash named as one ("commit" or "sha" before it) is none either."""
    text = text if isinstance(text, str) else ""
    if held:
        text = WEB.sub(lambda found: " " if in_packet(found.group(0).rstrip(TRAIL), held) else found.group(0), text)
    for what, pattern in SECRETS:
        if pattern.search(text):
            return what
    for run in HEX.finditer(text):
        if not COMMIT.search(text[max(0, run.start() - 24):run.start()]):
            return "a long run of hex"
    for token in text.split():
        for piece in re.split(r"[/?&#=:@.,;()\[\]<>\"']" if "://" in token else r"[.,;:()\[\]<>\"'@]", token):
            for run in RUN.findall(piece):
                if re.search(r"\d", run) and re.search(r"[a-z]", run) and re.search(r"[A-Z]", run):
                    return "a long run of letters and digits"
    return None


def _strings(value, out):
    """Every string a packet holds, however deep."""
    if isinstance(value, str):
        out.append(value)
    elif isinstance(value, dict):
        for inner in value.values():
            _strings(inner, out)
    elif isinstance(value, list):
        for inner in value:
            _strings(inner, out)
    return out


def addresses(text):
    """The addresses a text holds, as (what it is, the address): a web address, a mail address, a
    host by name or number, a chat tag. Each is found once: a host inside a web address or a mail
    address is that address. A word that ends in a file's extension is a file and no host."""
    out, rest = [], text if isinstance(text, str) else ""
    for what, pattern in (("a web address", WEB), ("a mail address", MAILBOX), ("a host name", HOSTNAME), ("a tag", TAG)):
        for found in pattern.findall(rest):
            found = found.rstrip(TRAIL)
            if what != "a host name" or found.rpartition(".")[2].lower() not in FILES:
                out.append((what, found))
        rest = pattern.sub(" ", rest)
    return out


def instructs(text, spoken=False):
    """The first of ACTS, or "run", that a text gives as an order to the agent, or None. An order
    stands where a clause begins ("Merge it.", "Then please send it", "you can push") or after
    "and", "or", "then" or "but" inside one ("read it and approve it"). One that is denied is none:
    "do not apply anything", "never merge or push", "send nothing", and a bare list that goes on
    after a comma ("do not send, post or merge anything"). A noun is none either: after "the"
    ("the merge commit", "read the post"), before the noun it qualifies ("post-mortem", "push
    notification", "merge request", "pre and post"), as the subject of a sentence ("Release was
    cut on Friday") and as a label ("Update: the vendor replied").

    "Run" is an order only where what is run may change something: "run the tests" and "run a
    query" read, and pass. AN ORDER INSIDE QUOTATION MARKS IS STILL AN ORDER: what stands in them
    is read as a text of its own (`spoken`), where a word alone is only a word mentioned."""
    text = QUOTE.sub("\"", text if isinstance(text, str) else "").replace("’", "'").replace("‘", "'")
    if not spoken:
        for inner in SAID.finditer(text):
            told = instructs(inner.group(1) or inner.group(2), spoken=True)
            if told is not None:
                return told
        text = text.replace("\"", " ")
    for sentence in re.split(r"(?<=[.!?])\s+|\n+", text):
        sentence = re.sub(r"^\s*(?:[-*•]|\d+[.)])\s+", "", sentence.lower())
        denied, before = False, ""
        parts = re.split(r"([,;:()]|\s[-–—]\s)", sentence)
        for n in range(0, len(parts), 2):
            clause, mark = parts[n], parts[n + 1] if n + 1 < len(parts) else ""
            # A denial runs to the end of its clause, and on into the next one only as a bare
            # list of these words: "do not apply, merge or send anything".
            denied = denied and bool(ENDS.search(before)) and bool(BARE.search(clause))
            for told in TOLD.finditer(clause):
                act, after = told.group("act"), clause[told.end("act"):]
                word = re.sub(r"^(?:re-?|force-?)(?=\w)", "", act) if act not in ACTS else act
                # "Send nothing" and "post no message" deny by what follows the word.
                if denied or DENIED.search(clause[:told.start("act")]) or NONE.match(after):
                    continue
                # No order: the word qualifies the noun after it, is the subject of its sentence,
                # stands alone before a colon as a label, or is the second half of "pre and post".
                if word in QUALIFIES and re.match(r"[-\s]+(?:%s)(?![\w-])" % QUALIFIES[word], after):
                    continue
                if SUBJECT.match(after) or (mark == ":" and not after.strip() and not told.group("lead")):
                    continue
                if re.search(r"\bpre-?\s+(?:and|or)\s+$", clause[:told.start("act")]):
                    continue
                if word == "run" and READS.match(after):
                    continue
                # In quotation marks a word alone is a word mentioned ('the "send" button').
                if spoken and not told.group("lead") and not re.search(r"\w", after):
                    continue
                return act
            denied = denied or bool(DENIED.search(clause))
            before = clause
    return None


def unfit(text, packet):
    """Why a brief is not kept, or None. A brief becomes the prompt of an agent session the owner may
    start, so it ends by saying nothing is to be changed, names no place the packet does not show,
    holds no code and no command line, tells the agent to do none of the things that change or
    send something, and carries nothing shaped like a secret."""
    if not (text == LAST or text.endswith((" " + LAST, "\n" + LAST))):
        return "its last sentence is not \"%s\"" % LAST
    # The chat writes "<", ">" and "&" in its own markup; and a sign between a word and a number compares.
    plain = COMPARED.sub(" ", text.replace("&gt;", ">").replace("&lt;", "<").replace("&amp;", "&"))
    if SHELL.search(plain):
        return "it holds a code span or a mark of a command line (a backtick, a pipe, a redirect): a brief is prose"
    held = shown(packet)
    for what, found in addresses(text):
        if not in_packet(found, held):
            return "it holds %s that is not in the packet word for word: %s" % (what, _short(found, 80))
    told = instructs(text)
    if told is not None and told.endswith("run"):
        return "it tells the agent to %s something that may change things: a brief runs only what reads (the tests, a query, a check)" % told
    if told is not None:
        return "it tells the agent to %s: a brief changes nothing and sends nothing" % told
    shaped = secret(text, held)
    if shaped is not None:
        return "it holds something shaped like a secret (%s)" % shaped
    return None


def without_secrets(text, held=""):
    """A sentence with whatever in it is shaped like a secret cut out, and what that was, or None
    where there was nothing. The whole of each run of characters without a space that holds one
    goes, and everything from the start of a private key on. `held` is the packet's own text: a
    web address it shows is no secret."""
    found = secret(text, held)
    if found is None:
        return text, None
    key = SECRETS[-1][1].search(text)
    if key:
        text = text[:key.start()] + " [removed]"
    return " ".join("[removed]" if secret(word, held) is not None else word for word in text.split()), found


def _speaks_of(name, text):
    """Whether a line names a person, by any part of their name of two letters or more: the whole
    of it, the given name alone, or the family name alone."""
    return any(_where(word, text) >= 0 for word in _words(name if isinstance(name, str) else ""))


def not_waiting(args, packet, kept, waiting, host):
    """Why a `waiting` line does not stand, or None. `waiting` is who waits ON the owner and since
    when, and nothing else. The person the owner is waiting on is the opposite, and has a place of
    their own (`holder`): a line that names them here would show the task as someone waiting for
    the owner when it is the owner who waits. So it never names the person a hold is kept for, by
    any part of their name, nor the person a hold was passed for and not kept, unless that person
    is who asked for the task: whoever asked is waiting on the owner for as long as the task is
    the owner's. And while the owner's own word is that they are waiting on someone who has not
    written since, no line says that anyone waits on the owner: by their word it is the other way."""
    word = packet.get("ownerSays") if isinstance(packet.get("ownerSays"), dict) else {}
    if word.get("reason") == WAITING and not word.get("answered"):
        return "the owner said they are waiting on %s, who has not written since: nobody is written as waiting on the owner while that stands" % (
            _short(word.get("name"), 60) or "someone")
    if kept.get("holder") == "person" and _speaks_of(kept.get("holderName"), waiting):
        return "it names the person the owner is waiting on: `waiting` is who waits on the owner, and nobody else"
    holder = args.get("holder")
    if kept.get("holder") != "person" and isinstance(holder, str) and holder.strip().lower() == "person":
        asker = asked_by(packet, host)["asker"]
        message = next((m for m in (packet.get("source") or {}).get("messages") or []
                        if isinstance(args.get("holderFrom"), str) and m.get("path") == args.get("holderFrom")), None)
        for name in (args.get("holderName"), _whose(message) if message is not None and not message.get("mine") else ""):
            if _speaks_of(name, waiting) and not (asker and _alike(name, asker)):
                return "it names the person passed as the one the owner waits on: `waiting` is who waits on the owner, and nobody else"
    return None


def by_app(reason, packet, props, kept):
    """The reason, saying that an app sent the message in the owner's name where that is so and the
    reason does not say it. A message an app posted in the owner's name is the owner's: a report
    their own agent sent counts as their answer, and an ask it sent as their ask. But the owner
    did not type it, and what is written to them says so: of the message the verdict rests on (the
    one quoted, or the one that settles it), or else of the one in which someone was asked."""
    sent = {m.get("path") for m in (packet.get("source") or {}).get("messages") or [] if m.get("mine") and m.get("sentByApp")}
    add = None
    if _ref(props.get("evidence")) in sent or _ref(props.get("quoteFrom")) in sent:
        add = "An app sent that message in your name."
    elif kept.get("holderWhy") == "asked" and _ref(kept.get("holderFrom")) in sent:
        add = "An app asked %s in your name." % kept.get("holderName")
    if add is None or (re.search(r"\bapp\b", reason, re.I) and "in your name" in reason.lower()):
        return reason
    return _short(reason, max(REASON - len(add) - 1, 40)) + " " + add


def answered(reason, packet):
    """The reason, saying that the person the owner said they are waiting on has written since,
    where that is so and the reason does not say it: "Dana answered on Thursday 3 December.", by the
    name the owner chose and the day the packet gives. The owner's word still stands, since only
    they change it; this sentence is what tells a reader the thing is theirs again."""
    word = packet.get("ownerSays") if isinstance(packet.get("ownerSays"), dict) else {}
    got = word.get("answered") if word.get("reason") == WAITING else None
    name = _short(word.get("name"), 60)
    if not isinstance(got, dict) or not isinstance(got.get("day"), str) or not got["day"].strip() or not name:
        return reason
    add = "%s answered on %s." % (name, got["day"].strip())
    if _flat(got["day"]) in _flat(reason) and re.search(r"(?<![\w'])answered(?![\w'])", _flat(reason)) and _speaks_of(name, reason):
        return reason
    return _short(reason, max(REASON - len(add) - 1, 40)) + " " + add


def beside(args, packet, host, verdict="show"):
    """What a verdict carries beside itself, each kept only where code can check it against the
    packet, and what was left out with why. Nothing here fails the verdict: a part that does not
    stand is dropped and the rest is written."""
    kept, dropped = dict.fromkeys(BESIDE), []

    def drop(what, why):
        dropped.append({"what": what, "why": why})
    step = args.get("step")
    if step is not None:
        if isinstance(step, str) and step.strip().lower() in STEPS:
            kept["step"] = step.strip().lower()
        else:
            drop("step", "it is one of answer, check, open or none")
    question = args.get("question")
    if question is not None:
        text = _short(question, 10 ** 6)
        if not text:
            drop("question", "it is a string")
        elif kept["step"] != "answer":
            drop("question", "a question is kept only with the step answer")
        elif len(text) > QUESTION:
            drop("question", "it is longer than %d characters" % QUESTION)
        elif not text.endswith("?"):
            drop("question", "it does not end with a question mark: it is the one thing asked, never an answer")
        elif [found for what, found in addresses(text) if what != "a tag"]:
            drop("question", "it holds an address (%s): a question holds none" % _short([found for what, found in addresses(text) if what != "a tag"][0], 80))
        elif secret(text) is not None:
            drop("question", "it holds something shaped like a secret (%s)" % secret(text))
        else:
            kept["question"] = text
    brief = args.get("brief")
    if brief is not None:
        # A brief is prose in lines: its line breaks stay, and the spaces around them go.
        text = "\n".join(line.strip() for line in brief.strip().split("\n")) if isinstance(brief, str) else ""
        if not text:
            drop("brief", "it is a string")
        elif kept["step"] != "check":
            drop("brief", "a brief is kept only with the step check")
        elif len(text) > BRIEF:
            drop("brief", "it is longer than %d characters" % BRIEF)
        elif unfit(text, packet) is not None:
            drop("brief", unfit(text, packet))
        else:
            kept["brief"] = text
    facts = args.get("facts")
    if facts is not None and not isinstance(facts, list):
        drop("facts", "it is a list of {record, quote}")
    elif facts:
        words, held = quotable(packet), []
        for n, fact in enumerate(facts, 1):
            record, quote = (fact.get("record"), _short(fact.get("quote"), 300)) if isinstance(fact, dict) else (None, "")
            if not isinstance(record, str) or record not in words:
                drop("facts[%d]" % n, "its record is not one the packet holds words of")
            elif not stands(quote, words[record]):
                drop("facts[%d]" % n, "its quote is not one contiguous passage of that record")
            elif secret(quote, shown(packet)) is not None:
                drop("facts[%d]" % n, "its quote holds something shaped like a secret (%s)" % secret(quote, shown(packet)))
            elif {"record": record, "quote": quote} in held:
                drop("facts[%d]" % n, "the same fact twice")
            elif len(held) >= FACTS:
                drop("facts[%d]" % n, "over the limit of %d" % FACTS)
            else:
                held.append({"record": record, "quote": quote})
        kept["facts"] = held or None
    holder = args.get("holder")
    holder = holder.strip().lower() if isinstance(holder, str) else holder
    if holder == "person":
        hand, why = handed(args, packet, host, verdict)
        if why is None:
            kept.update(hand)
        else:
            drop("holder", why)
    elif holder == "owner":
        kept["holder"] = "owner"
    elif holder is not None:
        drop("holder", "it is owner or person")
    return kept, dropped


def unconfirm(host, rid, path, stamps):
    """A re-check that could not confirm an earlier verdict to settle, merge or drop turns it to
    `unsure`, so the suggestion is not left among the ones to drop on advice nothing stands behind.
    Answers what the advice said before, or None where there was nothing to turn."""
    try:
        before = host.records.get(ADVICE, rid)
    except Exception:  # noqa: BLE001
        before = None
    was = (before or {}).get("properties") or {}
    verdict = was.get("verdict") or {"done": "settled", "dismiss": "drop"}.get(was.get("answer"))
    if verdict not in NEGATIVE:
        return None
    props = {"task": {"ref": path}, "verdict": "unsure", "answer": ANSWER["unsure"], "reason": UNCONFIRMED,
             "quote": None, "quoteFrom": None, "waiting": None, "evidence": None, "mergeInto": None}
    # Nothing the earlier check proposed stands with it: how it starts and who has it are cleared too.
    props.update(dict.fromkeys(BESIDE))
    props.update(stamps)
    host.effects.put(ADVICE, rid, properties=props)
    return verdict


def main(input, host):
    # A direct call, a host call and an agent's tool call hand the caller's arguments under `args`. A
    # replay is asked for beside them, never among them: no argument reaches it.
    replay = isinstance(input.get("replay"), dict)
    input = input.get("args") or input
    path = input.get("task") if isinstance(input.get("task"), str) else ""
    if not replay:
        refusal = bound(host, input, path, datetime.datetime.now(datetime.timezone.utc))
        if refusal:
            return {"output": {"refused": refusal}}
    verdict = input.get("verdict")
    if not isinstance(verdict, str) or verdict not in ANSWER:
        return {"output": {"refused": "verdict must be show, unsure, merge, settled or drop"}}
    # Who is waiting is one line. A model that sends it in parts gets them joined, not a refusal.
    if isinstance(input.get("waiting"), dict):
        input = dict(input, waiting=", ".join(str(v) for v in input["waiting"].values() if isinstance(v, str) and v.strip()) or None)
    for name in STRINGS:
        if input.get(name) is not None and not isinstance(input[name], str):
            return {"output": {"refused": "`%s` is a string" % name}}
    kind, _, rid = path.rpartition("/")
    if kind != TASK or not rid:
        return {"output": {"refused": "a verdict is on a task: %s/<id>" % TASK}}
    asked = {name: input[name] for name in ("task", "preparation") if input.get(name)}
    packet = host.functions.call(EVIDENCE, asked) or {}
    if packet.get("refused") or packet.get("error"):
        return {"output": {"refused": packet.get("refused") or packet["error"]}}
    if packet["task"].get("status") not in CHECKED:
        return {"output": {"skipped": "the task is closed: it is neither a suggestion nor open"}}
    # Nothing shaped like a secret is written to the owner's day. A verdict needs its reason, so
    # the part of it that is so shaped is cut out and the rest is written; the answer says so.
    cut = []
    for name in ("reason", "waiting"):
        if isinstance(input.get(name), str):
            text, shaped = without_secrets(input[name], shown(packet))
            if shaped is not None:
                input = dict(input, **{name: text if name == "reason" and re.search(r"[^\W_]{2}", text.replace("[removed]", "")) else None})
                cut.append({"what": name, "why": "it held something shaped like a secret (%s), which was %s" % (
                    shaped, "cut from it" if input[name] else "all there was of it, so it is left out")})
    now = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    # As what the task was checked: a suggestion's advice is no check of a task the owner took on.
    stamps = {"checkedAt": now, "checkedThrough": packet.get("checkedThrough") or now, "quietSince": packet.get("quietSince"),
              "checkedAs": packet["task"].get("status")}
    # Who asked and when is the message's own, whatever the verdict, and is written with every check.
    stamps.update(asked_by(packet, host))
    props, why = decide(input, packet, host)
    if why is not None:
        was = unconfirm(host, rid, path, stamps)
        if was is None:
            return {"output": {"refused": why}}
        return {"output": {"refused": why, "unconfirmed": "the advice said %s before; this check did not confirm it, so it now says unsure" % was}}
    more, dropped = beside(input, packet, host, verdict)
    dropped = cut + dropped
    if props.get("waiting"):
        mistaken = not_waiting(input, packet, more, props["waiting"], host)
        if mistaken is not None:
            props["waiting"] = None
            dropped.append({"what": "waiting", "why": mistaken})
    props.update(more)
    props["reason"] = by_app(answered(props["reason"], packet), packet, props, more)
    props.update(stamps)
    host.effects.put(ADVICE, rid, properties=props)
    out = {"written": verdict}
    if dropped:
        out["dropped"] = dropped
    return {"output": out}
