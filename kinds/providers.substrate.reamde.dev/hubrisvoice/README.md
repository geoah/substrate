# The Hubris Voice bundle

Package `providers.substrate.reamde.dev/hubrisvoice`: receives meeting
transcripts, dictations and their audio tracks POSTed by Hubris Voice over a
webhook. Nothing here calls out and there is no OAuth.

`bundle.yaml` is the closure (the `transcript` and `dictation` kinds plus
`hubrisvoiceingest`), `settings.yaml` holds the optional `signingSecret`,
`triggers.yaml` is the webhook trigger wiring, and `views.yaml` configures the
console record views.

## Setting it up

1. Install the provider:
   `substratectl install providers.substrate.reamde.dev/hubrisvoice`, or Add on
   the console's Registry page.
2. Arm the trigger. It ships disabled and without a key
   ([decision 0248](../../../docs/decisions/0248-a-webhook-trigger-a-publisher-ships-is-enabled-only-with-a-key-or-a-signature.md)).
   Generate a 16-to-128 character key of `[A-Za-z0-9_-]` (for example
   `openssl rand -hex 24`), fetch the trigger with
   `substratectl get substrate.reamde.dev/core/trigger hubrisvoice-webhook -o yaml`,
   set `enabled: true` and `source.webhook.key` in the same write, and apply it
   back with `substratectl apply -f`.
3. Optionally set `providers.substrate.reamde.dev/hubrisvoice/signingSecret` (a
   `substrate.reamde.dev/core/secret` record) to require `X-Hubris-Signature-256`
   HMAC-SHA256 verification on every delivery.
4. In Hubris Voice under **Settings › Integrations**, enable Webhooks and add an
   endpoint pointing at:
   `https://<your-substrate-host>/webhooks/<authority>/hubrisvoice-webhook/<key>`
   (or pass `<key>` in the Bearer token field against
   `https://<your-substrate-host>/webhooks/<authority>/hubrisvoice-webhook`).
   Paste the matching signing secret if configured, choose whether to upload
   meetings, dictations, audio, transcripts and metadata, and click **Send Test**.

## What lands where

- **Meetings (`meeting.ready`)** write
  `providers.substrate.reamde.dev/hubrisvoice/transcript` at id
  `hubris-meeting-<id>`, keeping formatted turns in `text`, timed `segments`,
  `participants`, metadata, and uploaded audio blobs in `audioMe` / `audioThem`.
  Because its kind name ends in `/transcript`, `substrate.reamde.dev/today`
  picks up meetings alongside calendar transcripts.
- **Dictations (`dictation.completed`)** write
  `providers.substrate.reamde.dev/hubrisvoice/dictation` at id
  `hubris-dictation-<id>`, keeping `text`, metadata, and an uploaded audio
  blob in `audio`.
- **Test pings (`webhook.test`)** are acknowledged by the door (`202 Accepted`)
  and write no records.
