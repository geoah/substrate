# Beeper socket bridge

Run one bridge per Beeper inbox with version 32 or later of the
[Beeper provider](../../kinds/providers.substrate.reamde.dev/beeper/README.md).
It holds a WebSocket connection to the Beeper Client API and tells the
provider which chats to read. All clients see the resulting records.

## Setup

1. Connect the provider and enable messages. Use the same private HTTP or
   HTTPS origin and access token for the bridge's `BEEPER_API_BASE` and
   `BEEPER_ACCESS_TOKEN`. Keep both credentials and the webhook key in
   secret storage.
2. Generate a random key with `openssl rand -hex 32`. Write the following
   trigger with its key and `enabled` together using `substratectl apply`.
   A keyless enabled trigger accepts unauthenticated requests.

   ```yaml
   kind: substrate.reamde.dev/core/trigger
   metadata:
     id: beeper-live
   data:
     properties:
       enabled: true
       label: Beeper live updates
       source:
         webhook:
           key: <replace-with-the-key>
       callable: substrate.reamde.dev/core/function/providers.substrate.reamde.dev/beeper/messagessync
   ```

3. Supply `SUBSTRATE_WEBHOOK_URL` as
   `https://example.com/webhooks/<repository-id>/beeper-live/<key>`.
   The bridge removes the key from the path and sends it as a bearer.
   If provisioning from the Beeper token alone, omit the final `/<key>`
   and use the lowercase hex HMAC-SHA256 of `substrate-beeper-v1:` followed
   by the exact configured URL, keyed by the token, as the trigger key.
   Recompute that key when either input changes.
4. Set `liveUpdates` on the enabled Beeper account and start
   `go run ./cmd/beeper-socket` or the `beeper-socket` Dockerfile target.
   The image on green main builds is
   `ghcr.io/geoah/substrate-beeper-socket:main-<sha12>`.
   Check `GET /healthz` on port 8080 for a confirmed subscription and
   recent scan and webhook acceptance. Check the trigger for parked runs
   and `chatsync.liveReadAt` for committed refreshes.

Turn off `liveUpdates` before retiring the bridge. This restores polling
updates to existing chats and messages. A paused account skips live reads.

## Delivery and recovery

After `ready`, the bridge sends `subscriptions.set` for `["*"]` and checks
`subscriptions.updated`. It coalesces chat and message upserts and deletes
over 400 ms and retries a webhook until Substrate accepts it with 202. A
request carries one chat ID and up to eight message IDs. Message contents
stay out of the webhook. The provider reads the chat, the latest three messages
and individual changed messages outside that page. For a merged chat, a
member event refreshes the visible parent. Its preview points to the
message in the original member chat. Even a delete event can
refer to a participant or reaction. The provider confirms removals by reading
the affected resource and marks missing rows deleted, preserving history.

The provider commits each refresh under the version of the chat's sync
record read before fetching. A racing refresh retries with fresh data.
While live updates are enabled, scheduled walks can create missing chat and
message records and advance history, but cannot overwrite live changes.

Beeper does not replay events. After subscribing, on a sequence gap and
every five minutes, the bridge walks the chat list. It refreshes changed
and missing chats, the first three, and a rotating sixtieth of the remainder.
Repairs check a window of 20 messages across a conversation and its
members. They confirm gaps by reading each message in its original chat.
The bridge spaces repairs 12 seconds apart. Between scans it reserves
half the normal repair capacity for work already queued.
A cold start visits every listed chat and supplies a digest inventory for
up to 20,000 chats to check for removals during downtime. A missing digest
alone never deletes anything. Live events take priority over this work.

The live window is bounded. Edits or deletions missed while disconnected
outside the recent message page may remain undetected. The scheduled walk
continues to collect older history and gaps larger than one page.
