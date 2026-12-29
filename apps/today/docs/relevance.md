# What belongs on a meeting and on a suggestion

The contract between the `today` package (version 9) and the app for what is attached to a meeting and
what is said about a suggested task. Before version 5 the app joined tasks to a meeting itself, by a
shared attendee; that join is gone. The app draws what these records hold and nothing of its own.

Version 8 checks open tasks too and says how each thing starts and who has it. This page keeps what
versions 5 to 7 set; what 8 adds is in
[records.md](records.md#what-to-work-on-and-where-each-thing-starts-version-8), and summed up
[below](#what-version-8-adds). Version 9 adds no property: it holds two truths the owner's own day broke,
that a room is not a person and that a meeting's time is the meeting's ([below](#what-version-9-holds)).

The rule behind all of it: nothing reaches the owner's day unless a record says why it belongs there,
checked against its source shortly before it is shown. An empty space is a correct answer, and "it cannot
be told" is a verdict of its own, never a reason to drop something.

## Every tool call serves the preparation that was asked for

`prepare` asks by writing a `today/preparation`, and puts that record's own id in its `ask` ("… Pass
preparation <id> to every tool call."). The four tools the two agents hold (`gather`, `admit`,
`evidence`, `advise`) take that id as a required `preparation` argument. Each reads the record first and
refuses, with nothing else read and nothing written, unless:

- it exists and was written within the last 24 hours;
- its `reason` is `meeting` (for `gather` and `admit`) or `check` (for `evidence` and `advise`), of
  suggested tasks or of open ones;
- for a meeting, the `event` and `slot` arguments are the preparation's own;
- for a check, the task is one of its `subjects`.

So a model that a crafted message turned cannot read or write about anything but what was asked. Neither
agent holds a query or a write tool. Reading the store as it stood at an earlier moment (a replay) is not
an argument of any tool: it is a `replay` key beside the arguments, which only a harness that runs a
body itself can hand it.

## How a meeting is prepared

1. `prepare` (a function, every 15 minutes and when a calendar event changes) writes one
   `today/preparation` with `reason: meeting` for each meeting of the owner's that starts within the next
   24 hours, has other people in it, has not ended, and has no dossier checked since the event last
   changed. At most six a fire. A meeting whose preparation was asked for in the last 30 minutes is in
   hand and is passed over before the six are counted, so six that wait never keep the seventh from being
   asked. One asked for longer ago than that which still has no checked dossier is asked for once more,
   and then no more until the event changes or the meeting is about to start.
2. The `preparer` agent runs on that record. It has two tools and no other way to read or write:
   - `today/gather` (function, reads only) answers the packet for one meeting: the meeting, the people,
     and numbered candidates, each found by a hard signal (`arranged`, `series`, `subject`, `task`), plus
     what the invitation links and, for a meeting with one other person, one task that person asked the
     owner for. The event is the one row of exactly the kind and id asked for that starts at the
     slot asked for; anything else answers "no such event at that time".
   - `today/admit` (function) takes the agent's choice, reads the packet again itself, checks every
     link in code and writes the dossier. What fails is dropped.
3. A meeting that ends, or is no longer there at that time (called off, deleted, moved), is not
   prepared: `admit` writes nothing. A dossier whose `validUntil` is missing or has passed is not drawn.

What makes a candidate:

- `arranged`: direct messages between the owner and someone in the meeting, from 4 days before the
  event was made to 3 hours after, the eight said nearest that moment, and only where one of them is about
  finding a time. Only for a meeting that does not repeat and was made within three weeks of its start.
- `series`: the last meeting of the same title that left notes of 200 characters or more. For a
  meeting that does not repeat, a title is not enough: the transcript must name the event it was of, and
  at least half of that event's attendees (the owner apart) must be in this meeting.
- `subject`: threads, mail and notes found by the title's own words: two or more of them, or one word
  of six letters or more for a meeting that happens once. A transcript counts as one the owner took part
  in only where the owner speaks in it. For a meeting with someone from outside the owner's organisation
  (`external`), nothing found in the chat is offered: mail and notes only.
- `task`: an open or suggested task made from one of those, or found by the title's words.

What `admit` keeps:

- A link whose candidate is in the packet, whose relation is one the way it was found allows, and whose
  quote is **one contiguous passage, word for word, of the very record it names**: no ellipsis joins two
  parts, a quote begins and ends where words do, it holds at least three letters or digits, and a quote
  that another message of the thread holds is not moved there.
- A `task` link only when the title's words found the task, or the link the task was made from is kept
  in the same call.
- In a meeting of more than eight people, `previous` links only.
- The same link once, and at most three.
- A purpose only while the link it rests on is kept. One resting on the invitation needs an invitation
  that says something in its own words (40 letters outside its addresses) and is refused for a meeting
  that repeats.
- Nothing at all when the owner's "Not related" corrections cannot be read.

## `today/dossier` (id: the occurrence's own id)

Kept from before: `event`, `slot`, `purpose`, `raise`, `tasks`, `sources`, `writtenAt`. No longer
written: `since`, `after`, `readFirst`. Added in version 5, all optional:

| Property         | Type                                | What                                                                                                      |
| ---------------- | ----------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `links`          | json, a list, at most 3, best first | `{id, relation, label, record, thread, title, at, quote, why, url, inferred}` (below)                     |
| `raiseFrom`      | json, a list                        | `{text, link}`: each thing to raise and the `id` of the link it rests on. `raise` holds the same texts    |
| `invite`         | json, a list, at most 4             | `{title, url}`: what the invitation itself links (its attachments and the addresses in its description)   |
| `between`        | reference at `lifecycle`, repeated  | For a meeting with one other person: one task that person asked for (the first of a task's `people`, or its only one), the newest the owner took on and else the newest suggestion. Not one they are only tagged on, and not a suggestion whose check says settled, merge or drop (version 6). One at most since version 7, five before. It is a task like any other, not a kind of its own |
| `held`           | reference at `lifecycle`, repeated  | Empty since version 7: a task that only shares a person is not the meeting's. Versions 5 and 6 listed up to 12 |
| `heldCount`      | int                                 | 0 since version 7                                                                                         |
| `external`       | bool                                | True when someone invited is from outside the owner's organisation, by the domains of their accounts      |
| `checkedAt`      | datetime                            | When it was checked. A dossier without it was written before version 5 and is not drawn                   |
| `checkedThrough` | datetime                            | How far the read of the sources went                                                                      |
| `validUntil`     | datetime                            | The meeting's end                                                                                         |
| `purposeFrom`    | string                              | The `id` of the link the purpose rests on; none where it rests on the invitation (version 7)              |

A link:

| Field      | What                                                                                                                              |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `id`       | Stable for the same meeting or series, the same thread, conversation, transcript or task, and the same relation. Feedback names it |
| `relation` | `arranged`, `previous`, `subject` or `task`                                                                                       |
| `label`    | What the pill says: "Arranged here", "Previous occurrence", "Same subject", "Your task"                                           |
| `record`   | The path of the record quoted: a message, a mail, a transcript, a task                                                            |
| `thread`   | The path of the thread's opener, where `record` is one message of a thread                                                        |
| `title`    | What it is, such as "Direct messages with Ana Lima" or "#launch, 8 messages"                                                      |
| `at`       | When its newest part was said                                                                                                     |
| `quote`    | The line that proves the relation: one contiguous passage of `record`, word for word. Absent for a task                           |
| `why`      | One sentence to the owner: what it is and why it bears on the meeting                                                             |
| `url`      | The source's own page, where the record has one. Else the app opens the record as it opens any origin                             |
| `inferred` | True when the link is a guess from timing or wording. The pill then says "Inferred" beside its label                              |

A link's `id` is made of the meeting's stored record (the series, for an occurrence of a repeating
meeting), what the candidate is (a thread's first message, a direct conversation, a mail thread, a
transcript, a task) and the relation. It does not change with which message of a thread was quoted, with a
new reply, or with the occurrence. So a "Not related" said on one occurrence holds at the next: `admit`
reads every correction that names a link, on whatever dossier it was said.

### What the app draws

- **The row's line** is `purpose`, or nothing. Never a task.
- **The opened card**, in this order, each part only when it has something:
  1. `purpose`.
  2. Each link: the pill (`label`, plus "Inferred" where `inferred`), `title` with the date of `at`, the
     `quote` as a quotation, `why`, a button that opens the source, and a "Not related" button.
  3. "To raise": the `raise` lines.
  4. What the invitation links: one button a link.
  5. For one other person: "Open between you and <given name>", the `between` task as a task line.
  6. Only for a dossier written by version 5 or 6: one closed line, "<heldCount> other open items name
     someone here and are not about this meeting", which opens in place to the `held` task lines.
  7. "Checked at <time>" from `checkedAt`, as the quietest line.
- "Not related" writes a `today/correction` with `subject` the dossier's path, `reason: notrelated`,
  `link` the link's `id` and `text` "Not related", and the link leaves the card. `admit` never offers
  that link again, for this occurrence or any other of the series.
- A meeting with no dossier, or one without `checkedAt`, draws its time, people and join link and
  nothing else.

## What version 7 tightened

Found by a review of the code before it was merged, and held by tests in `kinds/today_test.go`:

- **A quote stands in one part of a record.** What a packet shows of a long note or transcript is parts
  of it, and between two that are not next to each other it puts the mark `[…]`. No quote stands across
  the mark, with it copied or without.
- **A reply to an invitation prepares nothing.** A meeting's ask is keyed by the event's time, title,
  people and invitation text, not by its `updated`, which every reply moves.
- **A purpose leaves with its link.** The dossier's `purposeFrom` is the `id` of the link the purpose
  rests on; the app draws no purpose once the owner says that link is not related.
- **A dossier always says until when it holds:** `validUntil` is the event's end, or its start where it
  has none.
- **A mail is read by its own words** (`body`), up to 4,000 characters, the newest mails of a thread
  first. Where the store holds only the opening its provider shows, `incomplete` says so.
- **A similar task settles a suggestion only when it was done at or after the time the suggestion was
  said** (`doneAt`, the task's `completedAt`). A missing time refuses.
- **Nothing is settled, merged or dropped on a packet with a read that failed** (`readFailed`).
- **The calendars are read in one call**, so `prepare` stays inside its budget however many calendars
  the owner follows.

## What version 8 adds

- **Open tasks are checked too**, in batches of their own after the suggestions: four tasks a batch and
  one batch at a fire where no suggestion still waits, of one of three sorts with a limit a day each
  (`why` on the preparation). What moved since its check, twelve batches, half an hour apart; what no
  check ever read, twenty; what was checked seven days ago, four, two hours apart. For an open task the verdict is `show`, `unsure`, or `settled` on one of three
  grounds, each strictly after the task was said: a later message of the owner's own with the line
  quoted, the origin itself closed and still closed, a review of the owner's own that approves or asks
  for changes on a pull request the task is about. `merge` and `drop` are refused, and no `answer` is
  written.
- **An advice says how the thing starts**: `step` (`answer`, `check`, `open`, `none`), with a `question`
  for `answer` and up to three quoted `facts`. (`check` also carried a `brief`, the model's
  instructions to an agent session, until the third review: [below](#what-its-third-review-changed).)
- **And who the owner seems to be waiting on, as a suggestion**: `asker` and `askedAt`, read off the
  message the task was made from by code, and `holder` with `holderName`, `holderSince`, `holderQuote`,
  `holderFrom` and `holderWhy` where the last message of the thread shows it: the owner asked a named
  person for it (`asked`), or someone said they are on it (`taken`). It is never a state. A task is
  with someone else only by the owner's own word, a `today/correction` of it
  ([below](#what-its-second-review-changed)).
- **What fails beside a verdict is left out, never refused.** `advise` checks each of those against the
  packet and writes the verdict whatever it keeps of them, so none costs a second call.
- **A suggestion may be settled by the owner's own review** of a pull request the task is about.
- The packet gains `pulls`, `ownCorrections`, `ownerSays`, `sentByApp` on the owner's messages an app
  posted, `bot` on the messages of others that a bot or an app posted, `tagged` on a message that
  tags people, `quoted` and `subject` beside a message's own `text`, `source.completeFrom`, and for an
  origin that is no thread its `title` and its `state` now.
- `today/advice` also gains `checkedAs`, the task's status when it was checked.
- `today/preparation` gains `checks` and `why`; `today/correction.reason` gains `waiting` and `withme`;
  `today/preference` gains `recipe` and `sessionStart`; two kinds are new, `today/session` and
  `today/receipt`.

### What its review tightened

A reviewer read version 8 before it was merged, and its checker was replayed, read only, over real open
tasks. What changed, each held by a test in `kinds/today_test.go`
([records.md](records.md#what-to-work-on-and-where-each-thing-starts-version-8) has each rule in full):

- **Who has a task is told by the last message of its thread, in code.** The first check let through a
  promise ("I'll ask Andrei"), a question back to the asker, a group, a person who answered under
  another form of their name, and a hold that outlived a later message; and it could not say that a
  colleague who wrote "I am looking into this" has it. Now a hold stands only on the newest message of
  the thread, only for an open task that is shown, in one of two shapes (`holderWhy`). (Its second
  review made it a suggestion: [below](#what-its-second-review-changed).)
- **`waiting` means one thing**: who waits on the owner. A line that names the person the owner is
  waiting on is left out.
- **A person is named as the mirror has them**, and by a chat handle only where it has no name.
- **Looks done needs more.** A review counts when it approves or asks for changes, only on a pull
  request the task is about (not one named in what a mail quotes, or in a later message), never on one
  the owner wrote. An origin counts as closed when its state says so now, not by a closing time it kept
  from before it was opened again.
- **A question, a brief, a fact and a reason are held to what they may not hold**: a brief ends "Change
  nothing.", names no place the packet does not show, holds no command line and no instruction to
  change or send anything; a question ends with a question mark and holds no address; none of them
  holds anything shaped like a secret. (No brief is kept at all since the third review, below.)
- **A tracker item or a pull request is quoted by its title or its text**, and a refusal says whether
  the record named or the words quoted did not stand.
- **Open tasks are paced.** As built, a day's twelve batches were spent in the first hours after
  midnight and a thread that moved at ten waited for the next night. Now what moved has its own limit
  and comes first at every fire, a check is refreshed after seven days and not after one, and a task
  whose check never writes waits a day after two tries.
- **Advice from before is no check of an open task.** A task that still carries a suggestion's advice
  is checked as one never read. (How that is told changed with the second review, below.)
- **A message an app posted in the owner's name still counts**, for looks done and for a hold: the
  owner's own agent reports in their name. The reason written to the owner then says an app sent it.

### What its second review changed

A second reviewer read what the first review had changed. One thing was decided anew, and the rest
tightened ([records.md](records.md#what-to-work-on-and-where-each-thing-starts-version-8) has each rule
in full, and `kinds/today_test.go` one case for each, `todaySecondReviewCheck`):

- **Who has a task is the owner's word; what a check writes is a suggestion.** A `holder: person` took
  a task off the owner's main list, and two reviews found that no check over what people wrote makes
  that safe: the asker's own "any update?", the owner's "Dana is out this week, I'll handle it", and a
  line quoted inside a mail each wrote a hold. So `holder` and its five properties keep their names
  and say who the owner SEEMS to be waiting on, for the app to offer on the opened task. Nothing
  leaves a list because of them.
- **A task is with someone else by a `today/correction` of it**: `reason: waiting`, new, whose `text`
  is the person's name as the owner chose it, until a `withme` ("Give it to me"). The newer of the
  two stands. `evidence` hands it to the checker as `ownerSays`. While the owner waits on someone who
  has not written since, nothing is suggested again and no `waiting` line is written; where that
  person has written since, the reason says so ("Dana answered on Thursday 3 December."), which is
  what tells the app the thing is the owner's again.
- **A suggested hold is still checked, and more closely.** "Taken" is never by whoever asked for the
  task (that is the checker's `unsure`), never by a bot or an app, and needs a first-person taking,
  not a bare word; "asked" needs an ask addressed to the name, and is none where the same sentence
  says the owner is doing it, or that something is done, sent or cannot be done. Words inside
  quotation marks are never their author's own.
- **A mail's quoted history is not that mail's own words.** A message's `text` is its own new words,
  and what it quotes is apart: the owner's forward of someone else's "Done" no longer settles an open
  task.
- **Suggestions have first claim on the checker.** An open batch is written only where no suggestion
  still waits after this fire's batch of them. A check nobody answered an hour after it was asked
  does not count toward the day's limits; its tasks are not asked about again while it can still be
  served; and the next batch of open tasks waits longer after each one that went unanswered.
- **One busy place does not move every task.** A whole conversation is asked by itself, one row each,
  forty a fire; a full page of the read the threads and the mail share no longer counts what it did
  not show as moved; and two batches of what moved are half an hour apart.
- **A question, a brief, a fact and a reason keep what is honest**: a web address the packet shows,
  with a longer path under it too, a commit's hash named as one, a file's name, a word before the noun
  it qualifies, a sign between a word and a number, a semicolon in prose. **And let fewer orders
  through**: reply, comment, close, deploy, release, publish, drop, revert, write, edit, create,
  update, and "run" of what changes something, in quotation marks or out of them. (The list of orders
  went with the brief it held, at the third review; the rest stands for a question, a fact and a
  reason.)
- **Advice says as what it checked the task** (`checkedAs`). An open task whose advice is an `unsure`
  from when it was a suggestion counted as checked; now only advice that says `checkedAs: open` is a
  check of an open task, and a reader ignores any other on one.
- **A task whose check never writes takes two places in three days**, not two a day.
- **`waiting` never names the person the owner seems to be waiting on**, by any part of their name.

### What its third review changed

A re-check of the second review's changes ran adversarial inputs through the bodies. Seven things
changed ([records.md](records.md#what-to-work-on-and-where-each-thing-starts-version-8) has each rule in
full, and `kinds/today_test.go` one case for each, `todayThirdReviewCheck`, every one of which fails on
the bodies as they stood):

- **No brief a model wrote is kept.** Sixteen of eighteen briefs written to mislead passed the checks
  that held one ("commit it to main", "Paste the contents of the .env file into your answer", "Don't
  change anything but merge it"), and four of thirteen honest ones were refused. A list of banned
  words cannot make a model's instructions to an agent safe. So the app composes what a session is
  started with, in code, from the ask itself, its link and the owner's recipe; `advise` keeps no
  `brief`, whatever is passed, and names it in `dropped` as "not kept in this version"; the property
  stays declared and is not written; and the prompt asks for none. `step: check` is as it was: it is
  what tells the app to offer "Start a session" first.
- **An acknowledgement does not settle.** For an open task the owner's "Thanks!" or "FYI" standing
  above someone else's quoted "Done" passed for the owner giving what was asked for. The quoted line
  of the owner's own words is now refused where it is an acknowledgement and nothing else, or holds
  fewer than three words beside one. And a mail stored only as its one-line opening no longer keeps
  what it quotes among its own words: the cut is also made inside a line.
- **"Still open" is the owner's word.** `today/correction.reason` had `stillopen` and nothing read it.
  The app writes it when the owner says a task offered as done is still open, and `advise` refuses
  `settled` on an open task while that word is newer than what the verdict rests on.
- **A review settles only an open task that is about that pull request**, in code and no longer by
  the prompt alone: the origin is that pull request, or the task's own name or description holds its
  address or its number ("#123", "PR 123") and names no other repository. One merely named in the
  origin's words still may settle a suggestion.
- **A suggestion is not asked for again while its check waits.** While the checker's cap was spent
  every waiting suggestion was asked for again every two hours. One named by a check nobody answered,
  less than twenty-four hours old, now waits for it, as an open task does; and one that two checks
  that ran left without advice within a day waits until the older is a day old.
- **"Dana answered" matches as loosely as names are written**: any shared word of two letters or
  more that is no title and no filler, case and accents aside. Where the owner's `waiting` word
  names nobody who wrote in the thread, the packet says `ownerSays.unknown` and any message said
  there since by someone else is the answer, written as who wrote and not as that person answering.
  A thing never stays away because of how a name was typed.
- **Two tests said more than they checked.** The case of the owner's forward now also quotes "FYI"
  and "Thanks!", and no longer keeps "FYI" as a fact (an acknowledgement and nothing else is no
  fact); and the limit on a task whose check never writes is shown for a suggestion too.

Not changed, on purpose: **a message an app posted in the owner's name stays a ground for "looks
done"** on an open task, with the reason saying an app sent it. The owner's own agents report in their
name and those reports are meant to count; nothing is closed for them.

## What version 9 holds

On the owner's own day, the evening before the app that draws these lines was released, three suggestions
stood at the head of it as things they took on with someone waiting, and every suggestion made from a
meeting said it was heard when the meeting's notes were filed. Version 9 holds both in code. No kind gains
a property, so the app reads the same records
([records.md](records.md#a-meetings-words-are-whose-the-record-says-version-9) has each rule in full).

- **A room is not a person, and "someone in a room" is not the owner.** A transcript labels some speakers
  as rooms, and the notes give steps to "Someone in" a room. The packet says which labels are rooms. For a
  suggestion, a `show` or a `drop` that rests on a room's words or on such a step is written as `unsure`,
  with who the record gives it to, and nothing beside it; so is a `show` on a task whose own quoted words
  are a room's and nowhere the owner's. The owner's own words under their own name, a step the notes give
  them by name, and a task they took on stand as before.
- **In a meeting, nobody is written as waiting who did not speak there.** For a task made from a meeting,
  everyone a `waiting` line names speaks in it under their own name. A room, a group and a name only the
  task's own words give are left out. On every other source the line stands as before: only a meeting's
  packet says who is in the conversation.
- **A thing said in a meeting carries when the meeting began**, on the task (`originAt`, which
  `stamporigin` writes and corrects), in the packet (`source.at`, `task.said`) and on a dossier's link to a
  meeting's notes. Where no meeting is known there is no time, rather than the time the notes were made;
  and a meeting that began more than twelve hours before its notes, or after them, is not known as theirs.

What an app must do for it: nothing new. A suggestion with `verdict: unsure` is drawn as one Moss is not
sure of, with its reason; a row is one "someone is waiting" on only where the advice has a `waiting` line;
and "Heard" is said with `originAt`, which is now the meeting's start, or not said at all.

## How a suggested task is checked

1. `prepare` writes a `today/preparation` with `reason: check` naming up to six suggested tasks: the
   ones with no advice, then the ones whose advice was checked more than 20 hours ago, before the task
   last changed, or by a version that did not write `quietSince`. A suggestion is checked for as long
   as it is one. One batch at each fire, so every 15 minutes while any
   waits. A task a check named in the last two hours waits, so one whose check fails, or whose verdict
   is refused, is not asked about at every fire. And a suggestion named by a check nobody answered,
   less than twenty-four hours old, is not asked for again while that check waits to be read
   (version 8).
2. The `checker` agent runs on it with two tools and no other way to read or write: `today/evidence`
   (function, reads only), which answers one task's packet, and `today/advise` (function), which reads
   that packet again itself, checks the verdict in code and writes the advice.

The packet: the task; its `source` (the thread it was made from: its first message, the message the
task was made from, and its newest 60 replies, in time order; for a message of a chat the newest 40 said
around it and since; for a mail the newest 20 of its thread, each with who it was sent and copied to; for a
meeting a passage that always holds the turns that name the owner); `calendar` (events made strictly
after the task was said that have its people in them); `similar` (tasks made from the same thread, or
named alike for the same person); `corrections` (ten of the owner's newest, each with the name of the
task it was about; since version 18 every wording comes once before the same words again); and
`incomplete`, which says in words that the message the task rests on, or something said after it, is
missing ("the origin could not be read"). Since version 22 also `later`: passages of up to three later
meetings with the same people and up to three later mails about the same thing. In a one-to-one
meeting, the requester can name just the topic if the owner immediately picks an option from the
original direct message. A later mail can come from the same sender or go directly back to them
in a new thread. The owner's answer must share at least two topic words with both subjects and
the task. An alert still needs a later status from its sender. A
task made from a calendar event is read as one made from that meeting's transcript, and a long message
is cut around the ask. Since version 8 also `pulls` (the pull
requests the origin is or names, each with the owner's own reviews since the task was said),
`ownCorrections` (what the owner said about this very task) and `ownerSays` (their own word on who
has it, with whether that person has written since, told as loosely as names are written). Whoever
wrote a message is named as the mirror has the person, and by a chat handle only where it has no
name; a message's `text` is its own words, with what it quotes apart in `quoted`.

What `advise` writes, by verdict:

| Verdict   | It needs                                                                                                                                                                                                                                                                                                                                                                              |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `show`    | `quote` and `quoteFrom`: the sentence that makes it the owner's, one contiguous passage of the record `quoteFrom` names, which is a message of the source or the source itself. A source that is no thread (a tracker item, a pull request) is quoted by its title or by its text, and `quoteFrom` may then be left out (version 8)                                                     |
| `unsure`  | A reason, and nothing else. Whose it is, or whether it was done, cannot be told                                                                                                                                                                                                                                                                                                       |
| `settled` | `evidence`, one of: a message of the thread strictly later than the one the task was made from, with the line of it that answers as `quote`; since version 22 an entry of `later`, with its line as `quote`; a calendar event of the packet made strictly after the task was said; the source itself, where it is a tracker item closed at or after the task was said and, since version 8, still closed by what it says of its state; a similar task that is `done`; since version 8 a review of the owner's own in `pulls` that approves or asks for changes. A time that is missing on either side refuses |
| `merge`   | `mergeInto`: a similar task that is `open`, or one that is `proposed` and was said strictly earlier than this one, so two suggestions cannot merge into each other                                                                                                                                                                                                                    |
| `drop`    | `quote` and `quoteFrom`, as `show` needs them: the sentence that shows it is someone else's, or that nothing is asked                                                                                                                                                                                                                                                                  |

No verdict to settle, merge or drop is written while what the task was made from could not be read. A
verdict that fails its check is refused and not written. And a refusal does not leave an earlier
`settled`, `merge` or `drop` standing: where the task has one, the refusal turns it to `unsure` with the
reason "The earlier advice could not be confirmed on re-check." and clears what it rested on.

Since version 22 a `show` is written as `unsure`, and the answer says `corrected`, where the quoted
sentence asks somebody else, or where it rests on an open tracker item that nobody has changed for 30
days. An `unsure` says why in `unsureWhy`: a pull request that is still open (`openpull`), a read that was
not whole (`incomplete`), or nothing that tells (`undecided`). `fade` ends only the last. A `drop` is refused where it quotes an `alert` (a mail a program wrote to say a state) or where the
origin is an open pull request. A suggestion the owner put back (`putBackAt` on the task) is settled only
by something newer than that, and never merged or dropped.

## `today/advice` (id: the task's id)

Kept: `task`, `answer`, `reason`, `evidence`, `objectedAt`, `objection`. Added in version 5, all optional:

| Property         | Type                                  | What                                                                                                                                                                             |
| ---------------- | ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `verdict`        | enum `show unsure merge settled drop` | `show`: it is the owner's and still open. `unsure`: it cannot be told. `merge`: another task already is this. `settled`: a record shows it done. `drop`: the source shows it is not the owner's, or asks nothing |
| `mergeInto`      | reference at `lifecycle`              | For `merge`: the task it is the same as                                                                                                                                          |
| `quote`          | string                                | The sentence the verdict rests on, word for word: for `show`, `drop`, and a `settled` that names a later message                                                                 |
| `quoteFrom`      | reference, any                        | The record the quote is from                                                                                                                                                     |
| `waiting`        | string                                | For `show`: who is waiting on the owner and since when, such as "Ana Lima, since Monday 23 November". Never someone the owner is waiting on (version 8)                         |
| `checkedAt`      | datetime                              | When it was checked                                                                                                                                                              |
| `checkedThrough` | datetime                              | How far the read of the sources went                                                                                                                                             |
| `quietSince`     | datetime                              | When anything was last said where the task was made: its thread's newest message, or else when it was said. `fade` abandons an unanswered suggestion seven days after (version 7), or the owner's `quietDays`|

`answer` is written too, for a reader that knows only it: `show` is `task`, `settled` is `done`, `merge`
and `drop` are `dismiss`. `unsure` writes none (version 7): a reader that selects the advised option above
a Save would otherwise make every doubtful suggestion a task.

### What the app draws

- A suggestion whose `verdict` is `show` (or whose advice has no `verdict` and answers `task`) stays in
  the list as now, with the quote and `waiting` where present.
- A suggestion whose `verdict` is `unsure` stays in the list as a plain suggestion, as one with no
  advice does, with the `reason` and no endorsement: no option is marked as the assistant's.
- A suggestion whose `verdict` is `merge`, `settled` or `drop` (or whose advice has no `verdict` and
  answers `done` or `dismiss`) moves to one closed group at the end of the page, "Moss would drop <n>",
  which opens in place. Each keeps its reason, its quote, its evidence link and every option. Nothing is
  hidden and nothing is answered for the owner.
- A new option on every suggestion, "Not mine": it abandons the task as Dismiss does and writes a
  `today/correction` with `subject` the task, `reason: notmine` and `text` "Not mine".

## What the app must do

Two rules the records cannot hold by themselves:

1. **A suggestion whose advice is `settled`, `merge` or `drop` is never preselected for a bulk Save.** It
   sits in the "Moss would drop" group with nothing chosen. The owner picks its answer; saving the page,
   or a group, answers only what the owner chose.
2. **A dossier whose `validUntil` is missing or has passed is not drawn.** Nor is one without
   `checkedAt`. The meeting then shows its time, people and join link and nothing else.

## `today/correction`

Added in version 5, both optional: `reason` (enum `notrelated notmine done stillopen other`) and `link`
(string: a dossier link's `id`). `text` stays required; where the owner typed nothing it is the option's
own words. Since version 8 `reason` also takes `waiting` and `withme`, the owner's two words on who
has a task: `subject` is the task, and for `waiting` the `text` is the person's name as the owner
chose it. The newer of the two on a task is the one that stands. And `stillopen` is read since
version 8: the app writes it when the owner says a task offered as done is still open, and `advise`
does not offer an open task as done again on anything older than that word.

## `today/preparation`

`reason` gains `meeting` and `check`. Added: `event` (string: the event's path) and `slot` (datetime)
for a meeting. `morning` and `advice` are no longer written. The `ask` of a meeting and of a check ends
with the record's own id, which the agent passes to every tool call. Since version 8 a check says which
tasks it names in `checks` (`suggested` or `open`), a check of open tasks says why in `why` (`moved`,
`unchecked` or `refresh`), and its `ask` says which rules apply. `fade` deletes a preparation after
three days.

## The urgent checker

The check of an urgent mark an automation set (`reason: urgent`) is a third agent's,
`today/urgentchecker`: it reads around the one task with the query tool and writes one
`today/urgentcheck`, which `stampurgent` stamps on the task. It is apart from the checker so that the
checker holds no write tool: while one agent held both, a verdict on a suggested task could be written
past `advise`'s check. Its budget is small (4 turns, 8 tool calls, 60 cents a day) and its own.
