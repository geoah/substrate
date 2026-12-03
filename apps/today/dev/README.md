# Trying Substrate Today against a dev server

The app is drawn from records, so trying it needs a repository that holds a
day. This folder makes one on this tree's dev server.

```bash
apps/today/dev/server.sh up        # start the server; on a fresh one, set it up and seed the day
apps/today/dev/seed.py             # wipe the day's kinds and write the day again, dated today
apps/today/dev/seed.py urgent checked held unchecked   # an urgent mark in each of its three states
apps/today/dev/seed.py urgent none
apps/today/dev/chat.py show --conversation lantern   # the stand-in chat workspace: what was said, and what the app sent
apps/today/dev/server.sh restart   # after a change under kinds/ or a new tasks version: rebuild, and add the packages again
apps/today/dev/server.sh reset     # drop the database: new repositories and new tokens
```

`server.sh` needs Docker, as `mise run dev:up` does. It runs the server on
port 8098 with a Postgres container of its own, registers two repositories
and adds `routines`, `health`, `tasks` and `today` to each:

| Repository            | Holds                                                                                              |
| --------------------- | -------------------------------------------------------------------------------------------------- |
| `day.localhost`       | the invented day, a stand-in calendar (`calendar.yaml`) and a stand-in chat workspace (`chat.py`) |
| `rehearsal.localhost` | nothing: the packages alone, for rehearsing a migration into                                       |

The tasks package comes from a local authority document
(`.dev/authority/authority.json`, built from `apps/tasks/package`), which
lists the version the tree declares after the earlier versions the folder
still holds, so `restart` takes a server from one published version to the
next. A version's bytes never change: a server that added a version while it
was still being edited holds a digest no file matches any more ("the
publisher changed the digest of held version 4"), and only `reset` moves it
on.

`.dev/today-dev.env` (ignored by git) names the server, both repositories, a
token for each and the chat stand-in, and `.dev/ctl.yaml` and `.dev/ctl-rehearsal.yaml` are
`substratectl` configs for them (`SUBSTRATECTL_CONFIG`). Both passwords are
`devpassword1`.

## The day

`seed.py` writes one day, dated today on this machine's clock, and every
person, project, message and health detail in it is made up: twelve projects
of which five carry a flag, and four inside them (two inside Home, one inside
that, flagged Low, and one inside Security hardening), twenty tasks, two of
them with steps (the Vigil triage has five, one done, one due today and one
with a step of its own; the passport renewal has three, one done) and two that
only name Tomas and wait for later weeks, fourteen
suggested tasks each with the assistant's advice and what its check found
(eleven to keep, some with the sentence that makes them the owner's and who is
waiting, and one the check is not sure of; three it would drop: one a task already, one a meeting on the calendar
settles, and one with nothing to act on), a morning and an evening group of medication with
yesterday's logs (one dose skipped, one weekly dose missed), skincare and two
habits, a paused routine, sixteen meetings with four overlaps (two of them
occurrences of a repeating event), a digest of what happened for seven
projects and one for what belongs to none, four dossiers, two rules, and
three changes the assistant suggests as patch requests. The dossiers are the
shapes [docs/relevance.md](../docs/relevance.md) gives a meeting: the 1:1 with
Tomas has one link, what is open between the two and what only names Tomas;
the 19:30 call has its purpose and three links (one arranged, one a guess, one
a task), something to raise and what its invitation links; the 20:00 sync has
only what its invitation links; and Henrik's is one written before dossiers
were checked, which the app does not draw, so his meeting and the twelve
others have none. They need version 5 of the `today` package: an earlier one
refuses the new properties. A dossier's links are to messages and documents
no provider here holds (the chat stand-in below has its own conversations),
so a link names its own page (`url`) and not a record the app could read.
News later than now
is left out, so "what is happening" fills as the day goes; `--day` writes a
named day whole.

### Where each thing starts (version 8 of the `today` package)

`seed.py` then writes what says what to work on and where each thing starts
(`write_next`, [docs/records.md](../docs/records.md#what-to-work-on-and-where-each-thing-starts-version-8)):

| What                              | Which                                                                                                                                              |
| --------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| An advice on an open task         | Thirteen, each saying it was checked as an open task (`checkedAs: open`). Seven that stand, each with a first step and, where someone else asked, who and when: three to answer (with the one question), two to check, two to open. None carries a `brief`: the step `check` is what tells the app to offer "Start a session" first, and the app composes what the session is started with |
| A first step on a suggestion      | Six: two to answer, one to check, two to open, one with nothing to do now                                                                          |
| Quoted facts                      | On six of them, each quoting a task, a meeting or a pull request this repository holds                                                             |
| A suggestion of who has it        | Two open tasks, one of each shape (`holderWhy`), and neither with a word of the owner's: both are the owner's and on their list, and the advice only offers "Waiting on …". Asked: the proxy update, where the owner asked Ned Carver by name yesterday. Taken: the staging rollout, where Imran Sheikh said five days ago that he is checking and will come back; Patrick Doyle, who asked, is still the one in `waiting` |
| The owner's own word              | Three open tasks with a correction that says who has them, which is the only thing that does. Waiting on Milan (`reason: waiting`, `text` "Milan"), who has not written since: the Tally resubmission, whose advice suggests nobody and names nobody as waiting. Waiting on Dana, who has answered since: the follow-up visit, whose advice says "Dana answered on …" in its reason. Waiting on Rahul and then "Give it to me" (`withme`, the newer of the two): the vendor claims, the owner's again |
| Advice from before                | One open task, the review of pull request 377, still carries the advice it got as a suggestion under version 7: `settled` with `answer: done`, on someone else's word, and no first step. A reader ignores it, as it does any advice on an open task that does not say `checkedAs: open`, and `prepare` asks for a check of it as a task no check ever read |
| Looks done                        | Two open tasks made from a pull request: one the owner approved yesterday (its evidence is their review), one that was merged this morning (its evidence is the pull request) |
| Offered as done, and still open   | One open task, the burst size change of pull request 388: its advice is `settled` on the pull request merged yesterday, and after that check the owner said it is still open, a correction with `reason: stillopen` and `text` "Still open", written after the advice's `checkedAt`. A reader offers it as done no more, and the next check does not offer it again on anything older than that word |
| Agent sessions                    | Three on the host `studio`: one running, which names pull request 4201 in its `links` and so holds the task made from it; one waiting with a question, never looked at; one finished after the owner last looked |
| Sent in the owner's name          | Two receipts of today: one `sent`, whose task is done, and one `unknown` (the answer never came), whose task is still open                           |
| The preference                    | A `recipe` and a `sessionStart` (`https://agents.example.com/new?prompt={prompt}`)                                                                  |

Six tasks are this section's own: five open ones made from a pull request,
and one that was answered from the app and is done. That makes twenty-six
tasks with the twenty above.

**The pull requests are a stand-in.** No provider is connected, and a task
that looks done needs a record that shows it. `seed.py` declares
`~/code/pullrequest` and `~/code/review` in the repository's own namespace,
as `calendar.yaml` stands in for a calendar, with the GitHub provider's
property names (`pullRequestTitle`, `htmlUrl`, `mergedAt`), and writes five
pull requests and one review of the owner's.

**No chat is written here.** `quoteFrom` and `holderFrom` name a message, and
this seed holds none, so both are left out: an advice here suggests who the
owner is waiting on, why (`holderWhy`) and since when, with the quoted line,
and names no record for it. For the same reason the advice that says "Dana
answered on …" is written with that sentence, as `advise` would add it. The
chat stand-in (`chat.py`) writes conversations of its own.

A session's time of last activity is `at`: the kind binds `temporal(point)`
and a binding cannot move the point to another name
([records.md](../docs/records.md#todaysession-id-the-hosts-name-and-the-sessions-id)).

Each suggested task carries `originAt`, when its words were said, and says
that day as a date in its description: most are a day or two old, three are
a week or more, which is past the seven quiet days after which the
package's daily `fade` abandons a suggestion. The trigger runs at 03:10 UTC on a
server left up overnight, and `substratectl function call
substrate.reamde.dev/today/fade` runs it now; `seed.py` puts the suggestion
back. One dismissed suggestion carries a `today/correction`, what the owner
wrote about it.

A step is a task under its task (`parent`, tasks 6), in the same list,
ordered by `position`; a done one is written open and then closed, so the
server stamps when. Whether a task's steps or a project's projects are folded
away is the device's to keep, not a record's, so a fold is tried in the app
(or drawn in the gallery), not seeded.

A wipe purges every record of the kinds the day uses in that repository, so
`seed.py` refuses a server that is not on this machine. The day's contacts are
the exception: they are written over and never purged, for the reason under
[the chat stand-in](#the-chat-stand-in).

## The preparer and the checker

What the package asks a model for (a dossier for a meeting, a check of
suggested and open tasks, a check of an urgent mark) is run by agents of its
own, on the provider bound to the package's `model` input. The dev
server holds no model key, so a run would only fail. `seed.py` and
`server.sh` turn off the trigger that runs the preparer
(`today-preparer-on-preparation`), and `seed.py` the one that runs the
checker (`today-checker-on-preparation`); the `prepare` function still writes its
`today/preparation` records, which is how to read what it would ask for.
`TODAY_DEV_ASSISTANT=1` and `seed.py --assistant` leave the triggers on, for a
server whose provider has been given a key. A `server.sh restart` adds the
packages again, which turns the checker's trigger back on until the next
`seed.py`.

To see what `prepare` asks for now, without waiting for the quarter hour:

```bash
. .dev/today-dev.env
SUBSTRATECTL_CONFIG="$TODAY_DEV_CTL" bin/substratectl function call substrate.reamde.dev/today/prepare
SUBSTRATECTL_CONFIG="$TODAY_DEV_CTL" bin/substratectl get substrate.reamde.dev/today/preparation
```

A check of suggested tasks has an id that starts `c` and `checks: suggested`;
one of open tasks starts `o`, says `checks: open` and why in `why` (`moved`,
`unchecked` or `refresh`), names at most four, and each of the three sorts
has its own limit a day (twelve, twenty and four). Right after `seed.py` the
one it asks for names one task, the review of pull request 377, with `why:
unchecked`: the task that still carries a suggestion's advice. The seed
dates its other checks of open tasks at the moment it writes them, so that
none reads as older than the pull request it was made from or than version 8
on this server; a named day (`--day`) keeps the morning's 06:40, and
`prepare` then asks for more.

## Asking the assistant

The assistant, Moss, answers on a provider too, so with no model key a question in the app fails at once.
`model.py` is a stand-in for one: it serves the Anthropic Messages API on port 8099 and answers each turn
with how many of the person's messages it was given, which is what shows whether a second question went
into the conversation of the first.

```bash
python3 apps/today/dev/model.py /tmp/today-model.log &
SUBSTRATE_EGRESS_ALLOW=127.0.0.1 apps/today/dev/server.sh up     # the server refuses to call this machine otherwise
. .dev/today-dev.env
curl -sS -X PATCH "$TODAY_DEV_SERVER/api/v1/substrate.reamde.dev/llm/provider/anthropic" \
  -H "Authorization: Bearer $TODAY_DEV_TOKEN" -H "Content-Type: application/json" \
  -d '{"properties":{"baseURL":"http://127.0.0.1:8099/","apiKey":"stand-in"}}'
```

Ask twice about one task in the app: the second answer says "I was given 2 of your messages", and the
repository holds one `llm/thread` for the two. Put the provider back with `"baseURL":
"https://api.anthropic.com/"` and `"apiKey": null`. Start and stop the server through `server.sh`: a bare
`mise run dev:restart` leaves out its port and its database container, and aims at the shared ones.

## The chat stand-in

Answering a chat ask from the app goes through a chat provider: the app reads
the thread with the Slack provider's `readmessages` and sends with its
`postmessage`. With no workspace to talk to, `chat.py` stands in for one. It
serves the part of Slack's Web API the provider speaks, on port 8197
(`TODAY_DEV_CHAT_PORT` moves it), over invented conversations between the
day's people, kept in memory.

`server.sh` starts and stops it with the server, adds the real provider
package (`providers.substrate.reamde.dev/slack`) to `day.localhost`, writes
its settings with the API base pointed at the stand-in, and waits for the
first sync. From then on the repository holds the conversations as the
provider's own records (`…/slack/conversation`, `…/slack/message`,
`…/slack/user`), and the provider's functions answer for them:

| Conversation | What it is          | What it holds                                                               |
| ------------ | ------------------- | --------------------------------------------------------------------------- |
| `karim`      | direct conversation | Karim asks whether a 1:1 moves, and nobody has answered                     |
| `noor`       | direct conversation | Noor needs a yes or a no before an interview                                |
| `leo`        | direct conversation | Leo asked for a confirmation, and George already gave it                    |
| `lantern`    | channel             | a thread in which Callum asks George by name                                |
| `security`   | channel             | Patrick asks George by name at the top level, with no thread under it yet   |
| `northfield` | channel             | Stefan asks George, who asked Ned in the thread; Ned has not written since  |
| `hiring`     | group conversation  | Noor asks George in a group of four                                         |

Seven tasks are made from them, four open and three suggested. Each names
the mirrored message as its `origin` and when it was said as `originAt`, and
each suggested one carries the advice a check would have left, with who is
waiting. `seed.py` writes them after the day (`chat.py tasks` does it alone).

```bash
apps/today/dev/chat.py list                           # the conversations
apps/today/dev/chat.py show --conversation lantern    # every message with its ts; what came through the API is marked
apps/today/dev/chat.py say --conversation lantern --thread 1796101740.000900 --as callum "Thanks."
apps/today/dev/chat.py say --conversation karim --as karim "Any news?"
apps/today/dev/chat.py sync                           # the provider mirrors what was said since, now
apps/today/dev/chat.py connect --fresh                # drop the mirror and take it again
```

A send from the app is in the stand-in at once (`show`), and in the mirror
at the provider's next sync, which runs when it is due or when `sync` asks.
To try a send that has to be withdrawn, `say` something in the thread while
the app counts down: its read of the thread at the moment of sending finds
the message.

The two functions can be called by hand, as the app calls them. The thread's
`ts` is the one `show` prints for its first message:

```bash
. .dev/today-dev.env
call() {
  curl -sS -X POST "$TODAY_DEV_SERVER/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fslack%2F$1/call" \
    -H "Authorization: Bearer $TODAY_DEV_TOKEN" -H "Content-Type: application/json" -d "$2"
}
call readmessages '{"input": {"channel": "C0LANTERN", "threadTs": "1796101740.000900"}}'
call postmessage  '{"input": {"channel": "C0LANTERN", "threadTs": "1796101740.000900", "text": "Freeze it until Wei is back."}}'
call readmessages '{"input": {"channel": "C0LANTERN", "threadTs": "1796101740.000900", "after": "1796118720.001200"}}'
```

A read without `threadTs` is the conversation's top level, where a reply in a
thread is not. To try the case that matters in a direct conversation, have
Karim add to his question in a thread under it, and read with and without
`message`, the `ts` of the question:

```bash
apps/today/dev/chat.py say --conversation karim --thread 1796151300.000300 --as karim "Or Thursday, if that is easier."
call readmessages '{"input": {"channel": "D0KARIM", "after": "1796151300.000300"}}'                                  # nothing: the reply is in a thread
call readmessages '{"input": {"channel": "D0KARIM", "after": "1796151300.000300", "message": "1796151300.000300"}}'  # the reply, with its threadTs
```

What to know about it:

- **It is dated from the day it started.** Every seeded message was said at
  least a day before, so the `ts` values above are another day's. Messages
  said with `say` or sent through the API are gone when the stand-in
  restarts, while the mirror keeps them. `connect` against a stand-in of
  another day removes the provider's account, and its mirror with it,
  mirrors again, and points the seven tasks at the new messages.
- **The day's contacts are no longer purged.** Core maps a Slack member onto a
  contact, and that mapping is in force once the provider is held: each
  member is linked to the seed's contact of the same address, and the server
  then assigns every new contact's id itself. The seed names its people by
  ids it derives, so it writes them before the provider is added (`server.sh`
  keeps that order) and afterwards writes over them. Where the server
  refuses one ("contact ids are server-assigned": a person added to
  `seed.py` since, or a contact removed by hand), the seed finds the person
  by their address among the contacts the repository holds and writes over
  that one, or creates one under the id the server assigns where nobody has
  the address, and the day names the person by that id. It says how many
  people it placed that way, and a second run leaves the same day.
- **On Linux, a function body here can reach every port on 127.0.0.1.** The
  provider's body runs confined, and reaches the stand-in only because
  `server.sh` sets `SUBSTRATE_SANDBOX_EGRESS_ALLOW=127.0.0.1`. That setting
  is a list of addresses and takes no port, so it cannot be narrowed to the
  stand-in's: every function body on this server that declares a network
  permission can also reach whatever else listens on this machine's
  loopback. It is a dev box's setting. macOS confines nothing, so there it
  changes nothing.
- **`server.sh stop` stops only its own stand-in.** The stand-in's pid is
  kept in `.dev/today-chat.pid`, and a pid file can outlive a reboot, after
  which the number belongs to something else. The script stops the process
  only where its command line is this tree's `chat.py serve`, and says so
  where the file names anything else.
- **The provider's sync needs Python 3.11.** The server builds a function's
  environment on the `python3` it finds. Where that is older, as on a Mac,
  `server.sh` puts one that `uv` holds first on the server's path; with none,
  `uv python install 3.13` gets one, and until then `server.sh` says the
  provider was not added and starts the day without chat.
- **It checks one token and nothing else**, a constant in `chat.py`, and
  listens on this machine only. The provider sends its token to Slack's own
  address or to a loopback one and to nowhere else, which is why the stand-in
  can only ever be on the machine the server runs on.

## The calendar

A real calendar comes from a provider, which needs an account. `calendar.yaml`
declares a stand-in in the repository's own namespace: `~/calendar/event`
binds core's `temporal(range)` and `override`, and `~/calendar/series` binds
`temporal(range)` and `recurring`, which is all the app asks of a calendar
kind. Their properties carry the Google provider's names and shapes, so
`attendees` is a list of objects with `value` (the address), `displayName`,
`self` and `responseStatus`, and a contact is matched by its address.

`~/calendar/calendar` holds what says whose a calendar is, and each event
names the one it is on. The seed writes three: Work (the account's own),
Personal (a second one it owns) and a colleague's, Stefan's, which the
account may only read. Stefan's holds two events today, one across the 14:20
meeting, and the app draws neither. After a change to `calendar.yaml` a
server that is already set up takes it with `server.sh restart`.
