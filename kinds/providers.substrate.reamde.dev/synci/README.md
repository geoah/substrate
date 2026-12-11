# The Synci bundle

Package `providers.substrate.reamde.dev/synci`: mirrors bank connections,
financial accounts, balances and transactions from Synci (`synci.io`, covering
UK Open Banking, European PSD2 and global brokerages) into the repository and
adapts them into the canonical `substrate.reamde.dev/banking` kinds.

`bundle.yaml` is the closure (config, account, the four mirror kinds,
`synci_api`, `synciportal`, `syncisync`, `synciwebhook` and `adaptsynci`),
`settings.yaml` holds the optional `webhookSecret` record for host-verified
webhooks, and `triggers.yaml` holds the on-connect, on-request, scheduled,
webhook and adapter triggers.

## Auth modes

1. **Managed App (`clientId` + `clientSecret`):** store your Synci Managed App
   credentials on `providers.substrate.reamde.dev/synci/config`, create a
   `synci/account` record with your `email`, and invoke `synciportal` to
   register the managed user and mint a single-use hosted bank connection
   portal URL (`portalUrl`). `syncisync` mints short-lived Bearer tokens via
   `POST /managed/v1/users/{id}/tokens` on each sync run.
2. **Personal Access Token (`apiToken`):** paste a personal access token from
   the Synci dashboard (`Developers -> API tokens`) onto `synci/config` and
   create a `synci/account` record; no managed user registration is needed.

## Paging and rate limits

Synci refuses a page number past about 20 (`page_too_deep`) and offers no
cursor, so `syncisync` reads transactions newest first in windows of ten
pages, each ending on the oldest booking date the last one reached. A first
backfill meets Synci's rate limit: a wait of ten minutes or less is retried by
the host from the page the walk reached, and a longer one is stamped on the
account as `retryNotBefore` for the scheduled sync to honour.

## Webhooks

Synci signs each webhook delivery with `X-Synci-Signature` (hex HMAC-SHA256
over the raw body). Store the endpoint's `whsec_...` signing secret on
`substrate.reamde.dev/core/secret` id
`providers.substrate.reamde.dev/synci/webhookSecret` and point Synci at
`https://<your-substrate-host>/webhooks/<authority>/synci-webhook`.
The trigger fails closed with `404` until `webhookSecret` is set.

## Into banking

`adaptsynci`, triggered by `synci-to-banking` on every create, update and delete
of `synci/connection`, `synci/financialaccount`, `synci/balance` and
`synci/transaction`, populates `substrate.reamde.dev/banking/institution`,
`banking/account`, `banking/balance` and `banking/transaction` using exact
`money` amounts and ISO 20022 classifications.
