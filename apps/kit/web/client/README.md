# @substrate/client

The Substrate REST API from a browser, with no framework: what every other
web kit package builds on.

## Records

```ts
import { SubstrateClient } from "@substrate/client"

const client = new SubstrateClient("https://substrate.example.com", token)
const page = await client.listAll({
  kinds: ["substrate.reamde.dev/template/item"],
})
const one = await client.record("substrate.reamde.dev/template/item", id) // null when gone
await client.put(kind, id, { name: "Milk" }, 0) // ifVersion 0: create only
await client.patch(kind, id, { name: "Oat milk" }, 3) // held to version 3
await client.delete(kind, id) // restorable; one already gone is done
```

`aggregate` is [the aggregate read](../../../../docs/api.md#the-aggregate-read),
typed whole: the request (`metric` or `metrics`, `property`, `latest`,
`range`, `bucket`, `reducers`, `from`, `sources`, `groupBy`, `budget`,
`fill`, `rolling`, `unit`) and the answer (`units`, `bucket`, `exact`, rows
with their group, values, sources and count, and `head`, which is zero
under an app's token). The filter and the downsample go beside it:

```ts
const week = await client.aggregate(
  {
    metric: { ref: "substrate.reamde.dev/observations/metric/health/steps" },
    range: {
      gte: "2026-08-10T00:00:00+03:00",
      lt: "2026-08-17T00:00:00+03:00",
    },
    bucket: { calendar: "day", timezone: "Europe/Athens" },
    reducers: ["sum"],
    sources: { policy: "priority" },
  },
  {
    filter: { kinds: ["substrate.reamde.dev/observations/observation"] },
    signal,
  }
)
week.rows.map((r) => [r.start, r.values[0].value]) // decimal strings, never rounded
```

A refusal throws a `SubstrateError` with the envelope's `code`, `status`,
`problems` and `problemDetails`, `words` for a screen, and `conflict`,
`transient` (429 or 5xx), `retryAfter` and `insufficientScope`. `describe`
turns anything thrown into words, a network failure included.

A cursor the server can no longer resume is refused `410 compacted`
(`compacted` on the error, with `head` and `generation` where the server
gives them). `listAll` then drops every row it read and lists again from
the first page, once: a second `compacted` in the same read is thrown. A
`compacted` on a first page, and any other refusal of a later one (a `422`
for a cursor sent with another filter), are thrown as they are.

## Live voice in a chat thread

The console and Chat share one browser voice client. Construct it with the signed-in
`SubstrateClient`. The browser prompts for microphone access before asking for the
single-use WebSocket ticket. Call `start()` from a user action.

```ts
import { VoiceClient, visibleVoiceWork } from "@substrate/client"

const voice = new VoiceClient({
  client,
  agent: "substrate.reamde.dev/assistant/moss",
  threadId,
  onStateChange: (state) => render(state, visibleVoiceWork(state.work)),
  onThreadChanged: (id) => refreshMessages(id),
})
await voice.start()
```

Wait for a `sessionId` before sending text. Keep the draft when `sendText` returns false.
`getSnapshot()` also exposes the current audio level for a meter. Meter updates alone
do not trigger `onStateChange`. Pass the set of tool call ids already shown by the
thread to `visibleVoiceWork` as its second argument to avoid duplicate progress.
Device tools must be declared in `clientTools`. A handler receives its cancellation
signal as the third argument to `onClientTool`.

`bargeIn()` interrupts speech. `setMuted(true)` mutes the microphone.
`setProactiveSpeech(true)` asks to hear background updates for this session if
`proactive` is available. Wait for `proactiveSpeech` in the updated state before
showing it as enabled. Call `stop()` on disconnect or when changing conversations.

## Kinds, declared once

```ts
import { defineKind, stringProp } from "@substrate/client"

export const Item = defineKind("substrate.reamde.dev/template/item", {
  read: (r) => ({
    id: r.id,
    version: r.version,
    name: stringProp(r, "name") ?? "",
  }),
  write: (draft: { name: string }) => ({ name: draft.name.trim() }),
})
Item.read(record) // the app's own value
Item.write({ name: " Milk " }) // { name: "Milk" }
Item.ref(id) // a reference property's value
```

A reference not named in full (`<authority>/<package>/<name>`) throws at
definition, as every surface refuses one.

## The change feed

```ts
import { follow } from "@substrate/client"

const stop = new AbortController()
follow(
  client,
  kinds,
  cursor,
  (e) => {
    // opened (with the cursor), row, relist, interrupted, signedOut,
    // needsApproval, ended
  },
  stop.signal
)
```

It resumes from the last row after a drop, takes a stream silent for 75 s
for dead, and asks for a relist on a 410 or a `compacted` frame.
`parseWatchFrame` reads one ndjson line.

## Finding a server

`locate(typed, signal, requirement)` reads an address, or a repository's
`_substrate` TXT record over DNS over HTTPS (`parseSubstrateTXT`), its
`repository.json`, or its parent domain. With a `requirement`
(`{ minimumVersion, scopeVerbs, detailTypes }`), a server that cannot meet it
throws `ServerTooOld` with what it cannot do yet, in words that finish "It
can't yet …" (`judgeServer`). `parseServerVersion`, `compareServerVersions`
and `displayServerVersion` order and say a build's version as the Swift kit's
`ServerVersion` does.

The located server's `document` lists its features, each a group of routes
with a `stability` (`stable`, `beta` or `experimental`), a `revision` that
only rises and, where the server announces a coming break, a `notice`.
`hasFeature(document, name, atLeast)` answers whether the server serves one,
at `atLeast` or a later revision where a minimum is given. The server refuses
a request field it does not know, so an app asks this before it sends a field
that a revision added; a server from before revisions meets no minimum.
[The stability policy](../../../../docs/stability.md) says what each label
promises.

## Ids and positions

`uuidv7()` is the lowercase, time-ordered id a create is written under, so
every retry lands the same row. `derivedUUID(text)` is a lowercase UUIDv8
of the first 16 bytes of the text's SHA-256, for a record every device
must name alike (Tasks' settings records): each derives the same id, and
only the first create on it with `ifVersion: 0` lands. `client.implementors(trait)`
answers the kinds that bind a trait, each with its declaration; for an
app's token, those its grant reads. `positionBetween(a, b)` and
`positionAfter(list)` give exact decimal positions, written as strings,
which never run out of room.
