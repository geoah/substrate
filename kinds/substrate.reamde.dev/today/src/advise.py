"""A checker's verdict on one task, suggested or open, checked in code before it is written.

Input: {"preparation", "task", "verdict": show | unsure | merge | settled | drop, "reason", "quote",
"quoteFrom", "evidence", "mergeInto", "waiting"}, and beside the verdict (today 8) "step", "question",
"facts", "holder", "holderName", "holderQuote" and "holderFrom". A "brief" may still be passed, and
is never kept.

A MESSAGE AN APP POSTED IN THE OWNER'S NAME IS THE OWNER'S (`sentByApp` in the packet): it may settle
a task and it may hand one on. The reason written to the owner then says an app sent it in their
name; where the checker's sentence does not, that is added to it here.

`waiting` MEANS ONE THING: who waits ON the owner, and since when. It is kept for show alone, and
never where it names the person the owner seems to be waiting on (`holder`), by any part of their
name, which says the opposite; and not at all while the owner's own word is that they are waiting on
someone who has not written since. AND IN A MEETING IT NAMES ONLY WHO SPOKE THERE (today 9): for a
task made from a meeting, everyone the line names speaks in it under their own name. A room, a
group and a name only the task's own words give are left out, and named in `dropped`. For every
other source the line stands as before: no other packet says who is in the conversation.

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
           and is what a `quoteFrom` left out means. An unknown record is refused. Unverifiable
           words on the named source yield unsure, without the unsupported claim
  unsure   needs a reason and nothing else: whose it is, or whether it was done, cannot be told
  settled  names what shows it done, which is one of: a message of the thread strictly later than the
           one the task was made from, with the line of it that answers quoted; an entry of `later`,
           said strictly after the task was, with its line quoted; a calendar event made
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

AN ASK OF SOMEBODY ELSE IS NOT THE OWNER'S (today 22, decision record 0386). A show whose quote
speaks to another person by tag or name, or is a step the notes give to others, is WRITTEN AS `unsure`
with whom it asks (`to_another`). So is one that rests on an open tracker item nobody has changed for
thirty days (`untouched`). A drop is refused where it quotes an `alert`, or where the origin is a pull
request that is still open. And a suggestion the owner put back (`putBackAt`, decision record 0384) is
settled only by something newer than that, and never merged or dropped.

A ROOM IS NOT A PERSON, AND "SOMEONE IN A ROOM" IS NOT THE OWNER (today 9). A meeting's transcript
labels some speakers as rooms, and its notes give steps to "Someone in" a room; the packet says
which labels are rooms (`source.rooms`). The record cannot say who in a room spoke, so for a
suggestion a show or a drop that rests on a room's words, or on a step given to someone in a room,
is not refused but WRITTEN AS `unsure`, with the one honest sentence of who the record gives it to
and nothing beside it, and the answer says `corrected` (`a_rooms`). A wrong claim an earlier check
wrote is gone with that write, whatever the checker does next. A quote under the owner's own name,
or in a step the notes give them by name, is theirs; and a task the owner took on is theirs by their
own word, so it is shown as before. A room is never written as who waits or who has a task, for
either. And for a suggestion that is not shown, no step, question or fact is kept: each presumes it
is the owner's.

AN OPEN TASK IS ONE THE OWNER ALREADY TOOK ON (its status is `open`), so whose it is is not judged
again: `merge` and `drop` are refused, `show` and `unsure` are as for a suggestion, and `settled`
stands on one of three grounds and no other, each strictly after the task was said: a later message of
the owner's own, with the line quoted; the source itself closed since, and still closed; a review of
the owner's own that approves or asks for changes (one that only comments is a remark), on a pull
request the task is about, and never on one the owner wrote, whose reviews the packet does not
list. Someone else's message, a meeting made since, an entry of `later` and a similar task settle a
suggestion and never a task the owner took on. Its advice carries no `answer`.

A REVIEW SETTLES ONLY A TASK ABOUT THAT PULL REQUEST, and for a task the owner took on that is told
here (`about`), where it was the prompt's rule alone: the task was made from that pull request; or
the task's own name or description holds its address, or its number written as "#123" or "PR 123"
with nothing beside it that names another repository. A pull request that what the task was made
from only names in its words is not it: the owner's review of something mentioned in passing does
not show the task done. A suggestion may still be settled by one.

AN ACKNOWLEDGEMENT DOES NOT SETTLE. The line of the owner's own that settles an open task gives what
was asked for. A re-check had "Thanks!" and "FYI" pass for it, standing above someone else's quoted
"Done". So that line is refused where it is an acknowledgement and nothing else (`acknowledges`):
thanks, thank you, cheers, great, perfect, ok, okay, noted, got it, will do, on it, FYI, see below,
+1, a bare emoji or a reaction by its name, with whatever it thanks for and whoever it is said to; or
where fewer than three words are left beside those. Held for a task the owner took on alone: a
suggestion is settled by the asker's own "thanks, got it" too.

"STILL OPEN" IS THE OWNER'S WORD. Where the owner says of a task offered as done that it is still
open, the app writes a correction of it with the reason `stillopen`, and the packet hands it on with
the task's own corrections (`ownCorrections`). While one of those is newer than the record or message
a `settled` rests on (the owner's message, the review, the closing of the source), that verdict is
refused for a task the owner took on: what was there before their word did not show it done, and
does not now. The task then gets `show` or `unsure` by the checker's next answer, and looks done
again only by something newer than their word. A word whose time cannot be read refuses too.

WHAT A VERDICT CARRIES BESIDE ITSELF IS KEPT ONLY WHERE CODE CAN CHECK IT, and what fails is left out
without failing the verdict; the answer names it under `dropped`:

  step      answer, check, open or none. `check` is what tells the app to offer "Start a session"
            first, and it carries nothing of its own
  question  only for `answer`, at most QUESTION characters, ending with a question mark, and holding
            no web address, host name or mail address (a word that ends in a file's extension is a
            file and no host)
  brief     NEVER KEPT, whatever it says: it is left out, named in `dropped` as "not kept in this
            version", and one an earlier check wrote is cleared. It was the model's instructions
            to an agent session, held to a list of words it might not give as an order. A re-check
            ran eighteen briefs written to mislead through that list and sixteen passed ("commit it
            to main", "Paste the contents of the .env file into your answer", "Don't change
            anything but merge it"), while four of thirteen honest ones were refused: no list of
            words makes a model's instructions to an agent safe. So what a session is started with
            is composed by the app, in code, from the ask itself, its link and the owner's recipe
  facts     at most FACTS of {record, quote}: the record is one the packet holds words of, and the
            quote one contiguous passage of them that is more than an acknowledgement ("FYI" and
            "Thanks Dana!" bear on nothing)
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
not say it. That is what tells a reader the thing is the owner's again. Where the name the owner chose
is nobody's who wrote there (`ownerSays.unknown`), whatever anyone else said there since counts, and
the sentence says who wrote and claims no more: "Cleo Vance wrote there on Thursday 3 December."

NOTHING SHAPED LIKE A SECRET IS WRITTEN: a token or a key by how it begins (xox?-, ghp_, github_pat_,
sk-, AKIA), a private key, or a run of 32 or more characters of hex or of base64. A web address the
packet shows is none for the long id in it, and neither is a commit hash named as one ("commit" or
"sha" before it). A question or a fact that holds one is left out; a `waiting` line too; and from
the reason, which a verdict needs, the part so shaped is cut. Each is named in `dropped`.

A replay (`{"args": {...}, "replay": {...}}`, handed by a harness that runs this body itself, never an
argument) skips the preparation.
"""

import datetime
import json
import re

try:
    import unicodedata
except ImportError:  # no table of marks: a name is compared as it is written
    unicodedata = None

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
# The owner's word, in a correction of the task, that it is still open.
STILL_OPEN = "stillopen"
# A pull request's page address: its site, its repository, its number.
PAGE = re.compile(r"(?i)^(https?://[^/\s]+)/(.+?)/pull/(\d+)/?$")
# A reference across repositories, as a code host writes one: "acme/other#12".
ACROSS = re.compile(r"(?<![\w./-])([\w.-]+/[\w.-]+)#(\d+)(?!\d)")
# A page of some repository on a code host: a pull request's, an issue's, a change's.
REPOSITORY_PAGE = re.compile(r"(?i)^(https?://[^/\s]+)/(.+?)/(?:pull|pulls|issues|merge_requests|commit|commits|tree|blob)(?:[/?#]|$)")
SPEAKS_OF_ONE = re.compile(r"(?i)(?<![\w'-])repo(?:s|sitory|sitories)?(?![\w'-])")
# What an item says of itself when it is closed now. A time it was closed at is not enough: an item
# that was opened again keeps the time of its first closing.
CLOSED = ("closed", "merged", "done", "completed", "cancelled", "canceled")
# A review that is a review given: it approves, or asks for changes. One that only comments is a
# remark, and may be the owner's question.
GIVEN = ("approved", "changesrequested")
STRINGS = ("reason", "quote", "quoteFrom", "evidence", "mergeInto", "waiting")
PATHS = ("quoteFrom", "evidence", "mergeInto", "holderFrom")
STEPS = ("answer", "check", "open", "none")
QUESTION, FACTS = 140, 3
REASON = 200   # characters of the one sentence of why
QUOTE = 300    # characters of a quote that are kept; the whole of it is what is checked
# What a verdict carries beside itself. A put merges, so each is cleared by name where it is not kept.
# `brief` is among them for that alone: it is never kept, and one an earlier check wrote goes.
BESIDE = ("step", "question", "brief", "facts", "asker", "askedAt", "holder", "holderName", "holderSince", "holderQuote", "holderFrom", "holderWhy")
# Why a brief is left out, whatever it says.
NOT_KEPT = ("not kept in this version: what a session is started with is composed by the app, in code, "
            "from the ask itself, its link and the owner's recipe")
# Why a room is never written as who waits or who has a task.
NO_ROOM = ("it names a room (\"%s\"): a room is never who asked, who waits or who has a task, since several people sit in one "
           "and the record cannot say which of them spoke")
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
UNTOUCHED = datetime.timedelta(days=30)   # an open tracker item nobody changed for so long shows nothing
DAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December")
# Before the name a line opens with, what greets or thanks; after it, what makes the line an ask of them.
GREETS = r"(?:(?:hi|hey|hello|dear|morning|good morning|thanks|thank you|ok|okay|so|and|also)[,!]? )*"
SPEAKS_TO = r"(?:[,:!]| (?:can|could|would|will) you(?![\w'])| please(?![\w']))"
# What a line of a list starts with: a dash, a dot, a number, a box to tick.
MARKS = re.compile(r"^\s*(?:(?:[-*+>\u2022\u25e6\u25aa\u2023]|\d+[.)]|\[[ x]?\]|[\u2610\u2611\u2705])\s+)+")
# After a tag, what says something of that person and asks them nothing: "@Ben Ortiz requested your review".
TELLS_OF = re.compile(r" (?:(?:is|was|has|had|will)(?! (?:you|this|that|it|the|there|your|any|a)(?![\w']))|and (?:i|we)|requested|asked|mentioned|assigned|"
                      r"approved|merged|commented|pushed|closed|opened|added|left|said|wrote|sent|shared|invited|removed|replied)(?![\w'])")
# Before a tag, what only points at that person: "send it to @Ben Ortiz", "cc @Ben Ortiz", "can you ask @Ben Ortiz".
POINTS_AT = re.compile(r"(?:(?<![\w'])(?:to|with|from|for|by|and|or|of|at|in|on|cc|via|as|than|like|about|after|because|that|if|when|while|but|see|fyi|"
                       r"thanks|ask|asked|tell|told|ping|pinged|blocks|blocking|(?:can|could|would|will) you(?: (?:please|also|just))* \w+|please \w+)|[+&/])$")
UNCONFIRMED = "The earlier advice could not be confirmed on re-check."
# What only acknowledges: that something was seen, is welcome, or will be done. None of it gives
# what was asked for. "+1" is written apart, since it is no word.
THANKS = r"(?:thank you|thanks|thx|cheers)"
ACKS = re.compile(r"(?<![\w'+])(?:%s|great|perfect|ok|okay|noted|got it|will do|on it|fyi|see below)(?![\w'])|(?<![\w+])\+1(?!\d)" % THANKS)
# What someone is thanked for is part of the thanks, to the end of its clause: "thanks for the update".
THANKED = re.compile(r"(?<![\w'])%s(?:\s+(?:a lot|so much|very much|again))?\s+for(?![\w'])[^.!?,;:\n]*" % THANKS)
# A reaction by its name, as a chat writes one: ":thumbsup:", ":white_check_mark:".
REACTION = re.compile(r":[a-z0-9+'-]*[a-z][a-z0-9+'-]*:")
# Beside an acknowledgement, the words that say how much and to whom, and say nothing else.
PADDING = frozenset("a lot lots so very much many again and all both everyone everybody team folks guys you".split())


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
    """Why this call should stop, or None. Every call serves one preparation `prepare` wrote: it is
    there, it is a check, it is less than a day old, and this task is one of its subjects."""
    rid = args.get("preparation")
    if not isinstance(rid, str) or not rid.strip():
        return {"refused": "pass `preparation`: the id of the preparation record this run was delivered"}
    try:
        asked = host.records.get(PREPARATION, rid.strip().rpartition("/")[2])
    except Exception:  # noqa: BLE001
        asked = None
    if asked is None:
        return {"refused": "no such preparation"}
    props = asked.get("properties") or {}
    if props.get("reason") != "check":
        return {"refused": "that preparation is not a check of suggested tasks"}
    made = _at(host, asked.get("createdAt"))
    if made is None or now - made > BOUND:
        return {"refused": "that preparation is more than 24 hours old"}
    if not path or path not in [_ref(subject) for subject in props.get("subjects") or []]:
        return {"refused": "the task is not one that preparation names"}
    # Deliveries may overlap an older preparation. A late tool call cannot
    # replace a newer decision with a bad quote, or undo a saved verdict.
    kind, _, task_id = path.rpartition("/")
    if kind == TASK and task_id:
        before = host.records.get(ADVICE, task_id)
        previous = (before or {}).get("properties") or {}
        checked = _at(host, previous.get("checkedAt"))
        if checked and checked > made and previous.get("verdict") and previous["verdict"] != "unsure":
            return {"skipped": "a decision was already saved after this preparation was requested"}
    return None


def change_numbers(text):
    return set(re.findall(r"(?i)(?:#|/pull/|\b(?:pr|pull request)\s+)([0-9]+)\b", text or ""))


def changes_in(text):
    """The numbered changes a text names, without the numbers of what was paid or ordered."""
    return change_numbers(re.sub(r"(?i)(?:\b(?:invoice|receipt|order|payment|booking|ticket)s?\s+#\d+|#\d+-\d)", "", text or ""))


def asks_of(packet):
    """The numbered changes a suggestion is about: the ones its own name gives, else the ones in the
    title, or in the mail's subject, of what it was made from."""
    source = packet.get("source") or {}
    first = next((m for m in source.get("messages") or [] if m["path"] == source.get("path")), {})
    return changes_in((packet.get("task") or {}).get("name")) or changes_in(source.get("title") or first.get("subject") or (first.get("text") or "").split("\n")[0])


def rollout_confirmed(numbers, quote, message):
    # A message may report an apply for one change and a preview of the next.
    # Require one unambiguous past-tense result for the named change. Other
    # evidence is still visible to the owner, but cannot settle the task.
    # Inspect the surrounding sentence too. A quote can omit "if" or a
    # question mark even when the quoted words match the message exactly.
    sentences = [s for s in re.split(r"(?<=[.?!])\s+|\n+", message) if stands(quote, s)]
    if len(sentences) != 1:
        return False
    line = _flat(sentences[0])
    if not re.search(r"\b(?:applied|deployed|rolled out)\b", _flat(quote)):
        return False
    if change_numbers(sentences[0]) != numbers:
        return False
    if len(numbers) != 1 or change_numbers(quote) != numbers or "?" in line:
        return False
    if re.search(r"\b(?:not|never|no|pending|preview|plan|failed|reverted|rollback|if|once|when|until|will|should|could|would|might|may|unless)\b|n't\b", line):
        return False
    return True


def named_paths(args, packet):
    """The arguments with each record they name as the packet writes its path. A model copies the
    long id right and sometimes misspells the kind before it: a path the packet does not hold
    stands for the one that ends in the same id, where there is exactly one."""
    known, out = set(re.findall(r'"path": "([^"]+)"', json.dumps(packet))), dict(args)
    for name in PATHS:
        if isinstance(args.get(name), str) and args[name] not in known:
            same = [path for path in known if path.rpartition("/")[2] == args[name].rpartition("/")[2]]
            out[name] = same[0] if len(same) == 1 else args[name]
    return out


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
    # The owner put this suggestion back after it was closed: what was there before that does not end it again.
    returned = None if taken else task.get("putBackAt")
    back = ("the owner put this suggestion back (%s), so only something said or done after that ends it again: say show or unsure" % returned) if returned else None
    similar = {t["path"]: t for t in packet.get("similar") or []}
    if verdict in ("show", "drop"):
        # The quote is in the very record it names: one found in another message is not moved there.
        # A source that is no thread is one record, so a `quoteFrom` left out can only mean it.
        # An unknown record is a bad argument. Unverifiable words on a known record are uncertainty.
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
        quote = _short(args.get("quote"), 10 ** 6)
        if not stands(quote, words[where]):
            # The record was identified but it cannot support the claim.
            # Do not depend on the model to repair a quote or to fall back.
            return dict(props, verdict="unsure", answer=None,
                        reason="The quoted words could not be verified in the original record."), None
        # A MEETING'S WORDS ARE WHOSE THE RECORD SAYS THEY ARE. What it gives to a room is nobody's
        # by name, so the advice says that and no more: `unsure`, written here, never the claim.
        # A task the owner took on is theirs by their own word, and is not judged again by this.
        nobodys = None if taken else a_rooms(packet, verdict, quote)
        if nobodys is not None:
            return dict(props, verdict="unsure", answer=ANSWER["unsure"], reason=_short(nobodys, REASON)), None
        if verdict == "drop":
            # Neither an alert nor an open pull request asks anything in its words, and that makes neither nobody's.
            if any(pull.get("origin") and pull.get("state") == "open" for pull in packet.get("pulls") or []):
                return None, "that is an open pull request: that its words ask for nothing does not make its review nobody's; say show or unsure"
            if any(m["path"] == where and m.get("alert") for m in messages):
                return None, ("that mail is an alert: that it asks for nothing does not make it nobody's. Judge it by its latest state: settled by the "
                              "later mail that says it is over, else show or unsure")
            if back is not None:
                return None, back
        else:
            # Whose a task the owner took on is, is not judged again. Whether its item still moves is.
            why = (None if taken else to_another(packet, where, quote)) or untouched(packet, host)
            if why is not None:
                return dict(props, verdict="unsure", answer=ANSWER["unsure"], reason=_short(why, REASON)), None
        props.update({"quote": _short(quote, QUOTE), "quoteFrom": {"ref": where}})
        if verdict == "show" and args.get("waiting"):
            props["waiting"] = _short(args["waiting"], 120)
        return props, None
    if verdict == "settled":
        # A settling message is both the evidence and what its line is quoted from: either names it.
        evidence, origin = args.get("evidence") or args.get("quoteFrom"), source.get("path")
        # When what the verdict rests on was said, given or closed: the owner's "still open" is held against it.
        rests = None
        at = {m["path"]: m.get("at") for m in messages}
        name = task.get("name") or ""
        numbers = change_numbers(name)
        rollout = numbers and re.search(r"(?i)\b(?:apply|applied|deploy|deployed|deployment|rollout|roll out)\b", name)
        if rollout and evidence not in at:
            return None, "a review or closure cannot confirm deployment of the named change; quote the result or say unsure"
        calendar = {e["path"]: e for e in packet.get("calendar") or []}
        later = {e["path"]: e for e in packet.get("later") or []}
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
            quote = _short(args.get("quote"), 10 ** 6)
            if not stands(quote, words.get(evidence)):
                return None, "a message settles it by a line: quote the line of that message that answers or accepts, one contiguous passage, copied exactly"
            if rollout and not rollout_confirmed(numbers, quote, words[evidence]):
                return None, "quote the confirmed deployment of the named change alone, or say unsure"
            # For a task the owner took on, that line gives what was asked for. A thanks does not.
            if taken and acknowledges(quote, packet):
                return None, ("that line of the owner's only acknowledges (a thanks, an FYI, a word that it was seen or will be done), or is too "
                              "short to say what was done: it does not give what was asked for. Quote the line in which the owner gives it, "
                              "three words of it or more beside any thanks, or say show or unsure")
            props.update({"quote": _short(quote, QUOTE), "quoteFrom": {"ref": evidence}})
            rests = then
        elif evidence is not None and evidence in reviews:
            then = _at(host, reviews[evidence].get("at"))
            if said is None or then is None:
                return None, "a time is missing, so it cannot be told that the review came after the task was said"
            if then <= said:
                return None, "that review was submitted before the task was said, so it cannot settle it"
            # A review GIVEN settles it, never a remark left: suggested or taken on, the same.
            if reviews[evidence].get("state") not in GIVEN:
                return None, "that review only comments: a review settles a task when it approves or asks for changes"
            # For a task the owner took on, only on a pull request the task is about.
            reviewed = next(pull for pull in packet.get("pulls") or [] if any(r.get("path") == evidence for r in pull.get("reviews") or []))
            if taken and not about(task, reviewed, origin):
                return None, ("that review is on a pull request this task is not about: for a task the owner took on, a review of theirs counts only "
                              "where the task was made from that pull request, or where the task's own name or description holds its address or its "
                              "number (\"#12\", \"PR 12\") and names no other repository. One that what it was made from only names is not it")
            if numbers and (len(numbers) != 1 or change_numbers(reviewed.get("url")) != numbers):
                return None, "one review must match the single change named by the task, or say unsure"
            rests = then
        elif taken and evidence is not None and (evidence in calendar or evidence in similar or evidence in later):
            return None, "a meeting made or held since, a later mail of another thread and a similar task settle a suggestion only: " + THREE
        elif evidence is not None and evidence in later:
            # Said since in another place: a later meeting, or a later mail of the same sender.
            then = _at(host, later[evidence].get("at"))
            if said is None or then is None:
                return None, "a time is missing, so it cannot be told that it was said after the task was"
            if then <= said:
                return None, "that was said before the task was, so it cannot settle it"
            quote = _short(args.get("quote"), 10 ** 6)
            if not stands(quote, later[evidence].get("text")):
                return None, "a later meeting or mail settles it by a line: quote the line of its `text` that shows it, one contiguous passage, copied exactly"
            told = changes_in(quote) or changes_in(later[evidence].get("subject"))
            if told and asks_of(packet) and told.isdisjoint(asks_of(packet)):
                return None, "that line is about #%s, and the task is about #%s: it settles another matter" % (sorted(told)[0], sorted(asks_of(packet))[0])
            props.update({"quote": _short(quote, QUOTE), "quoteFrom": {"ref": evidence}})
            rests = then
        elif evidence is not None and evidence in calendar:
            made = _at(host, calendar[evidence].get("made"))
            if said is None or made is None:
                return None, "a time is missing, so it cannot be told that the event was made after the task was said"
            if made <= said:
                return None, "that event was made before the task was said, so it cannot settle it"
            rests = made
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
            rests = closed
        elif evidence is not None and evidence in similar:
            if similar[evidence].get("status") != "done":
                return None, "a similar task settles it only when that task is done"
            # Done before this was asked is an earlier matter: last month's report does not settle this week's.
            done = _at(host, similar[evidence].get("doneAt"))
            if said is None or done is None:
                return None, "a time is missing, so it cannot be told that the similar task was done after this one was said"
            if done < said:
                return None, "that task was done before this one was said, so it cannot settle it"
            rests = done
        elif taken:
            return None, "a settled verdict names a record of the packet: " + THREE
        else:
            return None, ("a settled verdict names a record of the packet: a later message of the thread, a later meeting or mail of `later`, "
                          "a calendar event made since, the source itself where it was closed since, a similar task that is done, or a review of the owner's own")
        # THE OWNER'S "STILL OPEN" STANDS AGAINST EVERYTHING OLDER THAN IT, for a task they took on.
        if taken and still_open(packet, rests, host) is not None:
            return None, still_open(packet, rests, host)
        if back is not None and (rests is None or _at(host, returned) is None or rests <= _at(host, returned)):
            return None, back
        props["evidence"] = {"ref": evidence}
        return props, None
    if back is not None:
        return None, back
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


def _owners(label, packet):
    """Whether a label is the owner's own name, as the packet names the owner."""
    name = (packet.get("owner") or {}).get("name")
    return isinstance(name, str) and name.strip().lower() not in NOBODY and _same(bare(label), name)


def _by_name(text, packet):
    """Whether a passage names the owner: their whole name, or the first word of it, as whole
    words. Someone in a room who says "Ada, can you send it?" asked Ada, whoever they were."""
    name = (packet.get("owner") or {}).get("name")
    if not isinstance(name, str) or name.strip().lower() in NOBODY or not _words(name):
        return False
    return _named(name, text) or _named(_words(name)[0], text)


def _day(at):
    return "%s %d %s" % (DAYS[at.weekday()], at.day, MONTHS[at.month - 1])


def untouched(packet, host):
    """Why an open tracker item does not show that its task still matters, or None: nobody changed
    the item for UNTOUCHED or longer, and the owner said nothing of the task since. A pull request
    is none: its review is waited for."""
    source = packet.get("source") or {}
    changed, now = _at(host, source.get("changedAt")), _at(host, packet.get("now"))
    if source.get("messages") or any(pull.get("origin") for pull in packet.get("pulls") or []):
        return None
    words = [word.get("at") for word in packet.get("ownCorrections") or [] if isinstance(word, dict)] + [(packet.get("task") or {}).get("putBackAt")]
    since = max((at for at in [changed] + [_at(host, word) for word in words] if at is not None), default=None)
    if changed is None or now is None or now - since < UNTOUCHED:
        return None
    return "Nobody has changed this item since %s, so it cannot be told whether it still matters." % _day(changed)


def others(packet, message):
    """The names of the people the packet knows apart from the owner and whoever wrote the message:
    who it tags, sends to or answers, who wrote in the thread, who speaks in the meeting, and the
    task's people. A mail that opens with its sender's name ("Acme: your card was declined") speaks
    to nobody by it."""
    source, author = packet.get("source") or {}, (message or {}).get("by")
    names = [t for t in (message or {}).get("tagged") or []] + [n for key in ("to", "cc") for n in (message or {}).get(key) or [] if n != "you"]
    names += [_whose(m) for m in source.get("messages") or [] if not m.get("mine")] + (spoke(packet) or [])
    names += [p.get("name") for p in (packet.get("task") or {}).get("people") or [] if isinstance(p, dict)]
    return [n for n in dict.fromkeys(names) if isinstance(n, str) and _words(n) and n.strip().lower() not in NOBODY
            and not _owners(n, packet) and not (isinstance(author, str) and _same(n, author))]


def _called(line, names, tags_only):
    """Every place a flat line calls one of the names, whole or by its first word: (name, whether
    it is a tag, what stands before it, what stands after). A tag nobody could be found for is
    someone else's too."""
    for name, words in [(name, _words(name)) for name in names] + [("someone else", ["someone"])]:
        whole = re.escape(words[0]) + ("(?:%s)?" % "".join(r"[^\w@]+" + re.escape(word) for word in words[1:]))
        for found in re.finditer(r"(?<![\w'@])(@?)%s(?![\w'])" % whole, line):
            if found.group(1) or not (tags_only or name == "someone else"):
                yield name, bool(found.group(1)), line[:found.start()].rstrip(), line[found.end():]


def opens_to(line, names, tags_only=False):
    """Who a line speaks to by the name it opens with, or None: "@Ben Ortiz could you", "- @Ben
    Ortiz to send the dates", "Hi Ben, can you". A tag alone is enough, unless what follows tells of
    that person; a name without one is followed by a comma, or by what asks."""
    line = MARKS.sub("", _flat(line))
    for name, tag, before, after in _called(line, names, tags_only):
        if re.fullmatch(GREETS, before + " " if before else "") and (not TELLS_OF.match(after) if tag else re.match(SPEAKS_TO, after)):
            return name
    return None


def speaks_to(line, names, tags_only=False):
    """Who a sentence speaks to by name wherever the name stands in it, or None. Beside the one it
    opens with, that is a name set off by a comma at its end ("can you send it, Ben?"), a tag there
    that nothing points at ("I need this by Friday @Ben Ortiz"), a tag asked whether they can
    ("could @Ben Ortiz review it"), and a name right before the ask ("folks: Ben can you send it").
    "Can you send it to Ben?" and "I spoke to Ben, can you send it?" ask someone else than Ben."""
    opened = opens_to(line, names, tags_only)
    if opened:
        return opened
    line = MARKS.sub("", _flat(line))
    for name, tag, before, after in _called(line, names, tags_only):
        # "Please invite Cleo, Ben" and "with Cleo, Ben" are lists of names.
        listed = before.endswith(",") and any(re.search(r"(?<![\w'])%s,$" % re.escape(" ".join(called)), before) for n in names for called in (_words(n), _words(n)[:1]))
        apart = bool(re.search(r"[,:;.!?]$", before)) and not listed
        pointed = listed or bool(POINTS_AT.search(before))
        if re.fullmatch(r"[\s.?!:)]*", after) and before and ((before.endswith(",") and not listed) or (tag and not pointed)):
            return name
        if re.match(r",? (?:(?:can|could|would|will) you|please)(?![\w'])", after) and (apart or (tag and not pointed)):
            return name
        if tag and re.search(r"(?:^|[,:;.!?] )%s(?:can|could|would|will)$" % GREETS, before):
            return name
    return None


def to_another(packet, where, quote):
    """Why a suggestion's quoted ask is somebody else's, or None. It is where the sentence it stands
    in speaks to another person by name, or the whole message opens so, and names the owner nowhere,
    or where the notes of a meeting give the step to others by name. Words of the owner's own and a
    direct message, where "you" is the owner, are left to the checker. A mail to the owner alone is
    as good as one: in it only a tag speaks to somebody else."""
    source = packet.get("source") or {}
    message = next((m for m in source.get("messages") or [] if m["path"] == where), None)
    alone = False
    if isinstance(source.get("speakers"), list) and message is None:
        places = where_stands(quote, source.get("text"))
        steps = [labels for place in places for how, labels in place[:1] if how == "step"]
        if steps and len(steps) == len(places) and not _by_name(quote, packet) and not any(_owners(label, packet) for labels in steps for label in labels):
            return "The notes give this step to %s, not to you." % ", ".join(steps[0])
        text = next((line for line in unmarked(source.get("text")).split("\n") if stands(quote, line)), "")
        text = text[UNDER_TURN.match(text).end():] if under(text)[0] == "turn" else text
        if any(_owners(label, packet) for place in places for _, labels in place for label in labels):
            return None
    else:
        text = (message or {}).get("text") or ""
        if message is None or message.get("mine") or source.get("where") == "a direct message":
            return None
        alone = "to" in message and (message.get("to") or []) + (message.get("cc") or []) == ["you"]
    names = others(packet, message)
    lines = [line for line in re.split(r"(?<=[.?!])\s+|\n+", text) if stands(quote, line)] or [quote]

    def owners(passage):
        return "@you" in _flat(passage) or _by_name(passage, packet)
    named = None if any(owners(line) for line in lines) else next((who for who in (speaks_to(line, names, alone) for line in lines) if who), None)
    if named is None and message is not None and not owners(text):
        # A mail's own subject stands before its greeting.
        named = next((who for who in (opens_to(line, names, alone) for line in text.split("\n")[:2]) if who), None)
    return "This is asked of %s, not of you by name." % named if named else None


def a_rooms(packet, verdict, quote):
    """Why a verdict that rests on a meeting's record is written as `unsure`, as the one sentence
    the owner reads, or None where it stands.

    A ROOM IS NOT A PERSON, AND "SOMEONE IN A ROOM" IS NOT THE OWNER. A meeting's transcript labels
    who speaks, and some labels are a room, a site or a device (`source.rooms` in the packet):
    several people sit in one, the owner perhaps among them, and the record cannot say which of
    them spoke. On the owner's own day three suggestions were shown as theirs, with a named person
    waiting, from steps the notes gave to "Someone in" a room and from two words that room said. So,
    for a show or a drop on a suggestion made from a meeting (a task the owner took on is theirs
    by their own word, whatever it was made from):

      - a quote that stands only under a room's label is the room's. It makes the task nobody's by
        name, unless the words themselves name the owner: then someone in that room asked the
        owner, which is an ask, with nobody to name as asking;
      - a quote that stands only in steps the notes give to someone in a room, or to a room, is
        not the owner's by that, whatever the step says. The labels in its brackets decide;
      - a quote that itself says "someone in" a room did it is the same, where the room is one the
        record names. "Someone in finance" names a team and no room, and downgrades nothing;
      - and, for a show, where the words the TASK quotes stand under a room's label and nowhere
        under the owner's own name (`task.quoted`), no other passage makes it theirs either: the
        task's maker heard a room and guessed. This is what a model cannot talk its way past by
        quoting another line.

    A quote in a turn under the owner's own name, or in a step the notes give them by name, is
    theirs, and everything here stands aside for it."""
    source = packet.get("source") or {}
    text = source.get("text")
    if not isinstance(source.get("rooms"), list) or not isinstance(text, str):
        return None
    rooms = [room for room in source["rooms"] if isinstance(room, str)]
    notes = "The notes of %s" % source["day"].strip() if isinstance(source.get("day"), str) and source["day"].strip() else "The notes"
    named, found = _by_name(quote, packet), []
    for place in where_stands(quote, text):
        held = None
        for how, labels in place:
            if any(room_of(label, rooms) is None and _owners(label, packet) for label in labels):
                return None
            if held is None and any(room_of(label, rooms) is not None for label in labels):
                held = (how, labels)
        found.append(held)
    if found and all(held is not None for held in found):
        how, labels = found[0]
        if how == "step":
            return "%s give this step to \"%s\", not you by name." % (notes, ", ".join(labels))
        if not named:
            room = next(label for label in labels if room_of(label, rooms) is not None)
            return "The transcript gives these words to \"%s\", a room, not you by name: who in it spoke cannot be told." % room
    if SOMEONE_IN in _flat(quote) and not named:
        # The room the quote names first, by the label the record gives it, as whole words. Where it
        # says "someone in" what the record labels nobody by ("someone in finance", a team), this
        # rule says nothing: a team is no room, and the quote is judged as any other.
        said = sorted((at, room) for at, room in ((_find(SOMEONE_IN + " ".join(_words(bare(room))), _flat(quote)), room) for room in rooms) if at >= 0)
        if said:
            return "%s give this to \"Someone in %s\", not you by name." % (notes, said[0][1])
    if verdict == "show" and not named:
        claims = [claim for claim in (packet.get("task") or {}).get("quoted") or [] if isinstance(claim, dict)]
        if any(claim.get("room") for claim in claims) and not any(claim.get("mine") for claim in claims):
            label = next((label for claim in claims if claim.get("room") for label in claim.get("under") or [] if room_of(label, rooms) is not None), "")
            if label.lower().startswith(SOMEONE_IN):
                return "%s give what this task quotes to \"%s\", not you by name." % (notes, label)
            return "The task quotes words the transcript gives to \"%s\", a room, not you by name: who in it spoke cannot be told." % (label or "a room")
    return None


def who_waits(line):
    """Who a `waiting` line names, as its parts: what stands before its first comma, or before
    "since" where no comma comes first, parted at "and". "Ana Lima, since Monday 23 November" names
    Ana Lima, and "Ana Lima and Ben Ortiz since Monday" names two."""
    who = re.split(r",|(?i:(?<![\w'])since(?![\w']))", line if isinstance(line, str) else "", maxsplit=1)[0]
    return [part.strip() for part in re.split(r"(?i)(?<![\w'])and(?![\w'])|[&/+]", who) if part.strip()]


def a_room_named(name, packet):
    """The room a name is, among the ones a meeting's packet lists, or None: by every word of the
    room's own name, whatever stands in brackets after it ("Quay", "the Quay room"), or with
    "someone in" before it. A name that is a speaker's own, who is a person, is no room."""
    source = packet.get("source") or {}
    text = re.sub(r"\s+", " ", name if isinstance(name, str) else "").strip()
    if not isinstance(source.get("rooms"), list) or not text:
        return None
    if text.lower().startswith(SOMEONE_IN):
        return text
    people = [bare(s.get("label")) for s in source.get("speakers") or [] if isinstance(s, dict) and not s.get("room")]
    if any(_same(bare(text), person) for person in people):
        return None
    words = set(_words(bare(text)))
    return next((room for room in source["rooms"] if isinstance(room, str) and _words(bare(room)) and set(_words(bare(room))) <= words), None)


def about(task, pull, origin):
    """Whether a task the owner took on is about a pull request, so that a review of it may show
    the task done. The task was made from that pull request; or the task's own name or description
    holds its address, or its number written as "#123" or "PR 123" ("PR #123", "pull request 123",
    or the whole reference, "acme/harbor#123") together with nothing that names another
    repository. A number says nothing of which repository it is in, so beside one the text names
    no other: no reference across repositories to another one ("acme/other#7"), no address of
    another repository's page, or of anything else on the same site, and no "repo" or
    "repository" without this one's own name in the text. A pull request that what the task was
    made from only names in its words is not what the task is about."""
    if pull.get("origin") or (pull.get("path") and pull.get("path") == origin):
        return True
    text = "\n".join(part for part in (task.get("name"), task.get("description")) if isinstance(part, str)).lower()
    page = PAGE.match((pull.get("url") or "").strip()) if isinstance(pull.get("url"), str) else None
    if not text.strip() or page is None:
        return False
    site, repository, number = page.group(1).lower(), page.group(2).lower(), page.group(3)
    home = "%s/%s" % (site, repository)
    if re.search(re.escape("%s/pull/%s" % (home, number)) + r"(?!\d)", text):
        return True
    across = [(slug, n) for slug, n in ACROSS.findall(text)]
    named = (repository, number) in across or re.search(r"(?<![\w/#.-])(?:#|pr\s*#?\s*|pull request\s*#?\s*)%s(?![\w-])" % number, text)
    if not named:
        return False
    if any(slug != repository for slug, _ in across):
        return False
    for found in WEB.findall(text):
        found = found.rstrip(TRAIL)
        elsewhere = REPOSITORY_PAGE.match(found)
        if not found.startswith((home + "/", home + "#")) and found != home and (found.startswith(site + "/") or elsewhere):
            return False
    if SPEAKS_OF_ONE.search(text) and not re.search(r"(?<![\w-])%s(?![\w-])" % re.escape(repository.rpartition("/")[2]), text):
        return False
    return True


def still_open(packet, rests, host):
    """Why a task the owner took on is not offered as done, or None. The owner said it is still open
    (a correction of the task with the reason `stillopen`, which the app writes when they say so of
    a task offered as done, and the packet hands on among `ownCorrections`), later than `rests`:
    when the message the verdict rests on was said, the review given, or the source closed. Their
    word stands against everything older than it. One whose time cannot be read refuses as well."""
    for word in packet.get("ownCorrections") or []:
        if not isinstance(word, dict) or word.get("reason") != STILL_OPEN:
            continue
        at = _at(host, word.get("at"))
        if at is None or rests is None or at > rests:
            return ("the owner said this task is still open (%s), later than what that verdict rests on: it is not offered as done again on "
                    "what was there before their word. Say show, or unsure; it looks done only by something newer than their word" % (
                        word.get("at") if at is not None else "at a time that cannot be read"))
    return None


def beside_thanks(quote, packet):
    """A line with what only acknowledges set aside: whether it held any of that, and the words
    that are left. Set aside are its acknowledgements (ACKS), what it thanks for, a reaction by its
    name, and the words that only say how much and to whom (PADDING, and the names of the people
    the packet knows). An emoji is no word."""
    line = _flat(quote if isinstance(quote, str) else "")
    bare = ACKS.sub(" ", THANKED.sub(" ", REACTION.sub(" ", line)))
    held, line = bare != line, bare
    known = set()
    for m in (packet.get("source") or {}).get("messages") or []:
        known.update(_words(_whose(m)) if not m.get("mine") else [])
        known.update(w for t in m.get("tagged") or [] if isinstance(t, str) for w in _words(t))
    for person in (packet.get("task") or {}).get("people") or []:
        known.update(_words(person.get("name")) if isinstance(person, dict) else [])
    owner = (packet.get("owner") or {}).get("name")
    known.update(_words(owner) if isinstance(owner, str) and owner.strip().lower() not in NOBODY else [])
    return held, [w for w in re.findall(r"[^\W_]+", line) if w not in PADDING and (len(w) < 2 or w not in known)]


def acknowledges(quote, packet):
    """Whether a line is an acknowledgement and nothing else: no ground for a task the owner took on
    to look done. With what only acknowledges set aside (`beside_thanks`), fewer than three words
    are left. So "Thanks!", "FYI", "Thanks Dana, got it", "Great, thanks for the update" and ":+1:"
    acknowledge; so do "Done." and "Sent it.", which are too short to say what was done; "Sent it
    to finance just now." and "Thanks, I sent it this morning" do not."""
    return len(beside_thanks(quote, packet)[1]) < 3


def says_nothing(quote, packet):
    """Whether a passage is an acknowledgement and nothing at all beside it, which makes it no fact:
    "FYI", "Thanks Dana!", ":thumbsup:". A fact is a passage that bears on how the thing starts. A
    short one that acknowledges nothing is not judged here: a meeting may be called "Sync"."""
    held, left = beside_thanks(quote, packet)
    return held and not left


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
    for said in packet.get("later") or []:
        add(said.get("path"), said.get("text"))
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


# ---- what the owner reads: held to what it may not hold ----------------------------
# A question, a fact and a reason are the model's own words, or words it chose, and the owner
# reads them. A message in the packet may have been written to steer the model, so each is checked
# for what such steering would put there, and what fails is left out. (A brief for an agent
# session was held here too, by a list of words it might not give as an order. That list let
# sixteen of eighteen misleading briefs through, so a brief is not kept at all: see `beside`.)
#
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
TRAIL = ".,;:!?)]}'\""   # what ends a sentence after an address, and is no part of it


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
    host by name or number. Each is found once: a host inside a web address or a mail address is
    that address. A word that ends in a file's extension is a file and no host. A chat tag is no
    address: a question may name who asked."""
    out, rest = [], text if isinstance(text, str) else ""
    for what, pattern in (("a web address", WEB), ("a mail address", MAILBOX), ("a host name", HOSTNAME)):
        for found in pattern.findall(rest):
            found = found.rstrip(TRAIL)
            if what != "a host name" or found.rpartition(".")[2].lower() not in FILES:
                out.append((what, found))
        rest = pattern.sub(" ", rest)
    return out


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
    written since, no line says that anyone waits on the owner: by their word it is the other way.

    AND IN A MEETING NOBODY IS WRITTEN AS WAITING WHO DID NOT SPEAK THERE (today 9). The line is the
    model's, and a name in it may be the task's own guess: on the owner's day a person was written
    as waiting who had said nothing in the meeting at all. A meeting's packet lists who speaks
    (`source.speakers`), so there everyone the line names (`who_waits`) is one of them, under their
    own name (`spoke`): never a room, a group, or a name only the task's own words give.

    ONLY IN A MEETING. No other packet says who is in the conversation: a pull request and a
    tracker item carry no author, a forward holds the ask in what it quotes, a bot relays a person,
    and a mail may come from an address with no name. A check there dropped lines that were true,
    so for every other source the line stands as it did before version 9."""
    word = packet.get("ownerSays") if isinstance(packet.get("ownerSays"), dict) else {}
    if word.get("reason") == WAITING and not word.get("answered"):
        return "the owner said they are waiting on %s, who has not written since: nobody is written as waiting on the owner while that stands" % (
            _short(word.get("name"), 60) or "someone")
    for name in who_waits(waiting):
        room = a_room_named(name, packet)
        if room:
            return NO_ROOM % room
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
    people = spoke(packet)
    if people is not None:
        names = who_waits(waiting)
        if not names or not all(any(_goes_by(name, person) for person in people) for name in names):
            return ("it names someone who does not speak in the meeting: there a person is written as waiting only where they speak a turn "
                    "under their own name. A name the task's own words give is a reader's guess")
    return None


def spoke(packet):
    """The people who speak in a meeting under their own name, the owner apart and never a room;
    None where the packet is of no meeting, which is every source that lists no speakers."""
    listed = (packet.get("source") or {}).get("speakers")
    if not isinstance(listed, list):
        return None
    return [bare(s["label"]) for s in listed if isinstance(s, dict) and isinstance(s.get("label"), str) and not s.get("room") and not s.get("mine")]


def _plain(name):
    """A name as its words in lower case, without accents where the table of marks is there: the
    transcript writes "Zoë Adler" and a reader of it "Zoe Adler"."""
    text = name if isinstance(name, str) else ""
    if unicodedata is not None:
        text = "".join(c for c in unicodedata.normalize("NFKD", text) if not unicodedata.combining(c))
    return _words(text)


def _goes_by(name, person):
    """Whether a name a line gives may be this person's, accents and case set aside: every word of
    the shorter is a word of the longer, or begins one, or is begun by one, so "Ben" and "Benjamin
    Ortiz" are one and "Ben Ortiz" is not "Ben Lund". A word of one letter is no name."""
    one, other = _plain(name), _plain(person)
    short, long = (one, other) if len(one) <= len(other) else (other, one)
    return bool(short) and all(len(a) > 1 and any(a == b or (len(b) > 1 and (a.startswith(b) or b.startswith(a))) for b in long) for a in short)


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
    they change it; this sentence is what tells a reader the thing is theirs again.

    Where nobody who wrote there goes by that name (`unknown`), the message that counts is the
    newest anyone else wrote since, so the sentence says who wrote and does not say that the
    person named answered: "Cleo Vance wrote there on Thursday 3 December."."""
    word = packet.get("ownerSays") if isinstance(packet.get("ownerSays"), dict) else {}
    got = word.get("answered") if word.get("reason") == WAITING else None
    name = _short(word.get("name"), 60)
    if not isinstance(got, dict) or not isinstance(got.get("day"), str) or not got["day"].strip() or not name:
        return reason
    did = "answered"
    if word.get("unknown"):
        by = got.get("by") if isinstance(got.get("by"), str) else ""
        name, did = ("Someone" if by.strip().lower() in NOBODY else _short(by, 60)), "wrote there"
    add = "%s %s on %s." % (name, did, got["day"].strip())
    if _flat(got["day"]) in _flat(reason) and re.search(r"(?<![\w'])%s(?![\w'])" % did, _flat(reason)) and _speaks_of(name, reason):
        return reason
    return _short(reason, max(REASON - len(add) - 1, 40)) + " " + add


def beside(args, packet, host, verdict="show"):
    """What a verdict carries beside itself, each kept only where code can check it against the
    packet, and what was left out with why. Nothing here fails the verdict: a part that does not
    stand is dropped and the rest is written."""
    kept, dropped = dict.fromkeys(BESIDE), []

    def drop(what, why):
        dropped.append({"what": what, "why": why})
    # HOW A THING STARTS PRESUMES WHOSE IT IS. A suggestion that is not shown is not the owner's
    # yet, or cannot be told to be: no step, question or fact is kept for it, whatever was passed.
    if verdict != "show" and (packet.get("task") or {}).get("status") == "proposed":
        for what in ("step", "question", "facts"):
            if args.get(what) is not None:
                drop(what, "kept only for a suggestion that is shown: how a thing starts presumes it is the owner's")
        args = {name: value for name, value in args.items() if name not in ("step", "question", "facts")}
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
        elif addresses(text):
            drop("question", "it holds an address (%s): a question holds none" % _short(addresses(text)[0][1], 80))
        elif secret(text) is not None:
            drop("question", "it holds something shaped like a secret (%s)" % secret(text))
        else:
            kept["question"] = text
    # NO BRIEF A MODEL WROTE IS KEPT, whatever it says and whatever the step: what a session is
    # started with is the app's to compose. It is named in `dropped`, so the checker is told once.
    if args.get("brief") is not None:
        drop("brief", NOT_KEPT)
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
            elif says_nothing(quote, packet):
                drop("facts[%d]" % n, "its quote only acknowledges (a thanks, an FYI): it bears on nothing")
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
        room = a_room_named(args.get("holderName"), packet)
        hand, why = (None, NO_ROOM % room) if room else handed(args, packet, host, verdict)
        if why is None:
            kept.update(hand)
        else:
            drop("holder", why)
    elif holder == "owner":
        kept["holder"] = "owner"
    elif holder is not None:
        drop("holder", "it is owner or person")
    return kept, dropped


def unsure_why(packet):
    """Why a check is `unsure`: what the suggestion was made from is a pull request that is still open,
    or not all of what was said about it could be read, which both say nothing against it, or what was
    read does not tell. `fade` ends only the last by age."""
    if any(pull.get("origin") and pull.get("state") == "open" for pull in packet.get("pulls") or []):
        return "openpull"
    return "incomplete" if packet.get("incomplete") else "undecided"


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
        stop = bound(host, input, path, datetime.datetime.now(datetime.timezone.utc))
        if stop:
            return {"output": stop}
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
    input = named_paths(input, packet)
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
        was = unconfirm(host, rid, path, dict(stamps, unsureWhy=unsure_why(packet)))
        if was is None:
            return {"output": {"refused": why}}
        return {"output": {"refused": why, "unconfirmed": "the advice said %s before; this check did not confirm it, so it now says unsure" % was}}
    # A verdict `decide` turned to `unsure` itself (unverified words or a room's) carries
    # nothing beside it: no step, no question, nobody waiting. Each presumes the task is the owner's.
    corrected = props["verdict"] != verdict
    more, dropped = (dict.fromkeys(BESIDE), []) if corrected else beside(input, packet, host, verdict)
    dropped = cut + dropped
    if props.get("waiting"):
        mistaken = not_waiting(input, packet, more, props["waiting"], host)
        if mistaken is not None:
            props["waiting"] = None
            dropped.append({"what": "waiting", "why": mistaken})
    props.update(more)
    if not corrected:
        props["reason"] = by_app(answered(props["reason"], packet), packet, props, more)
    props.update(stamps, unsureWhy=unsure_why(packet) if props["verdict"] == "unsure" else None)
    host.effects.put(ADVICE, rid, properties=props)
    out = {"written": props["verdict"]}
    if corrected:
        out["corrected"] = "the verdict passed was %s, and it is written as unsure: %s" % (verdict, props["reason"])
    if dropped:
        out["dropped"] = dropped
    return {"output": out}
