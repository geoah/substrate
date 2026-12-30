# The Beeper bundle

Package `providers.substrate.reamde.dev/beeper`: a provider that mirrors one
machine's Beeper inbox over the Beeper Client API, which Beeper Desktop serves
locally at `http://localhost:23373`. It authenticates with a token pasted onto
its `config` record, since no OAuth flow runs for this bundle. The sync reads
only and downloads no media. Seven functions write with the same token, each
only when a caller invokes it: `sendmessage`, `editmessage`,
`deletemessage`, `addreaction`, `removereaction`, `markread` and
`markunread`. `sendmessage`, the only one offered to agents, then reads its
message back and answers whether it was delivered, sent, still pending or
failed. A plain `sendmessage` aside, they need Beeper Desktop 4.2.808 or later
([writing to Beeper](../../../docs/bundles-catalog.md#writing-to-beeper)).

`bundle.yaml` is the closure (the config and account kinds, the six mirrors,
the per-chat state kind, the sync function, the seven writes and the
`beeper_api` module they send the token through) and `triggers.yaml` is the
delivery wiring: on connect, every 15 minutes, and "sync now". They are the
contract; this file is not.

## Operator setup

Beeper Desktop serves its API on a private address, and the sandbox's connect
gate refuses a function body's connect to a private address unless the server
lists it in `SUBSTRATE_SANDBOX_EGRESS_ALLOW`
([configuration](../../../docs/operations.md#configuration)). Without the
entry every sync fails with
`the sandbox's connect gate refused 127.0.0.1:23373; allow it with SUBSTRATE_SANDBOX_EGRESS_ALLOW=127.0.0.1`.

- Beeper Desktop on the machine the server runs on, the server not in a
  container: set `SUBSTRATE_SANDBOX_EGRESS_ALLOW=127.0.0.1,::1` and leave the
  config's `apiBase` at its default.
- The server in a container, or Beeper Desktop on another machine: set the
  config's `apiBase` to an address the server reaches Desktop at, a LAN or
  tailnet address such as `http://100.101.102.103:23373`, and list that
  address.
- A server hosted for several people: Beeper does not work until its operator
  does the step above for you. The list applies to every repository on the
  server, so an address allowed for one person is reachable from everyone's
  functions.

The server reads the variable once, so restart it after setting it.
`SUBSTRATE_EGRESS_ALLOW` is the gate for the server's own dials and does not
admit a body's connect.

## When Beeper Desktop is not reachable

When the sync cannot reach Beeper Desktop at all (the computer asleep, the app
closed, no route to its address, or a name that does not resolve), the
account reads `syncState: throttled` with the message "Beeper Desktop is not
reachable (since <time>); syncing resumes when it is back", and no
`syncError`. `unreachableSince` holds the first failed attempt of the stretch.
The 15-minute tick keeps trying, at one connect attempt per tick, and Sync now
works as usual. When a run reaches Beeper again, the walk resumes where it
stopped. A run that ends having reached Beeper deletes `unreachableSince`; a
run that got an answer and then lost the connection starts a new stretch at
its own attempt.

A 401, a 5xx, a body that is not JSON, a read timeout, and the sandbox gate's
refusal still read `erroring`, so a missing `SUBSTRATE_SANDBOX_EGRESS_ALLOW`
entry is not mistaken for a sleeping computer
([decision 0183](../../../docs/decisions/0183-an-unreachable-beeper-desktop-throttles-the-sync-and-throttled-reads-as-waiting.md)).

## Kinds

| Kind | What it is |
| --- | --- |
| `config` | the Beeper Desktop origin and the token this bundle spends |
| `account` | the connection: the owner's toggles and the connector's progress |
| `bridge` | one network this Beeper can run |
| `chataccount` | one login on one bridged network |
| `user` | one person Beeper knows, keyed on a Matrix MXID |
| `label` | one label the owner puts on a chat |
| `chat` | one conversation, whose id is a Matrix room id |
| `message` | one message in one chat, on whatever network sent it |
| `chatsync` | where this connector's walk of one chat got to |

What it writes, where the token comes from, the toggles on the account, how
far the first walk reaches and how a bounded drain resumes:
[docs/bundles-catalog.md#beeper](../../../docs/bundles-catalog.md#beeper).
What each write takes, calls and answers, and which of them the mirror
shows: [writing to Beeper](../../../docs/bundles-catalog.md#writing-to-beeper).

## Live updates

The provider accepts chat and message notifications from the optional
[Beeper socket bridge](../../../cmd/beeper-socket/README.md). The owner
enables `liveUpdates` on the account and adds a keyed webhook trigger.
Installing the provider alone opens no webhook and leaves polling unchanged.
The bridge refreshes the same chat and message records the walk created.
`chatsync.liveReadAt` records the last completed live refresh. History
still advances on its own cursors. Version 32 checks for missed deletions
across the member chats of merged conversations.

## Message ids

A message's record id is made of its chat, its `sortKey` and its time.
`messageId` is the number Beeper Desktop gives the message, and a rebuilt
Desktop hands those numbers out again. Setting `rereadMessagesFrom` on the
account reads every message since that time again, which brings back the ones
version 36 and earlier replaced
([Beeper](../../../docs/bundles-catalog.md#beeper),
[decision 0388](../../../docs/decisions/0388-a-beeper-message-is-named-by-its-chat-sort-key-and-time.md)).
