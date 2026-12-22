# The Synci bundle

Package `providers.substrate.reamde.dev/synci`: mirrors bank connections,
financial accounts, balances and transactions from Synci (`synci.io`, covering
UK Open Banking, European PSD2 and global brokerages) into the repository and
adapts them into the canonical `substrate.reamde.dev/banking` kinds.

`bundle.yaml` is the closure (config, account, the four mirror kinds,
`synci_api`, `synciportal`, `syncisync`, `synciwebhook` and `adaptsynci`),
and `triggers.yaml` holds the on-connect, on-request, scheduled, webhook and
adapter triggers.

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

## What a sync reads

Synci fetches an account's past newest first, up to 90 days at a time, so an
old payment may reach it days after a recent one. `syncisync` therefore keeps
a mark per financial account, in the account's `syncReads`:

- **Transactions.** An account is read whole, from the start of
  `backfillDepth`, on every sync until one finishes while Synci holds its full
  history (`transactionsBackfillCursor` is empty and Synci has read the bank
  at least once). From then on a sync reads from 14 days before the time Synci
  had last read that bank, so a consent renewed after a month brings the month
  with it. An account kept by hand at Synci is read whole every time.
- **Balances.** Read newest first, down to the newest date the last finished
  read held, and at most 2,000 rows of history.
- **What is gone.** An account or connection Synci no longer lists stays, with
  `enabled` false, because an account left out of one consent comes back with
  the next. A pending transaction that did not come back is asked for by its id,
  up to 25 an account a sync, and deleted when Synci answers that it holds
  none: the bank dropped it, or booked it under a new id. A booked one is never
  deleted.
- **What is empty.** Synci leaves an empty field out, and the sync clears it.

A sync that finds no accounts, as before the first bank is connected, does not
count as completed, and until one has completed the hourly schedule does not
wait out `syncFrequency`. With the frequency `off` nothing runs by itself, so
press **Sync now** after connecting a bank.

An account Synci refuses to answer for (a `404` on its balances, say) is
skipped and asked for again on the next sync; the others go on. One Synci fails
on (a `5xx`, an answer that never comes or one without its rows) is skipped the
same way, but the sync then ends as `erroring`, with the account in
`syncError`, and does not count as completed. To read everything again, stamp `fullSyncRequestedAt` on the
`synci/account`, or change `backfillDepth`:

```yaml
kind: providers.substrate.reamde.dev/synci/account
metadata:
  id: <your account's id>
data:
  properties:
    fullSyncRequestedAt: "2026-04-01T09:00:00Z"
```

## Paging and rate limits

Synci refuses a page number past about 20 (`page_too_deep`) and offers no
cursor, so `syncisync` reads transactions newest first in windows of ten
pages, each ending on the oldest booking date the last one reached. A first
backfill meets Synci's rate limit: a wait of ten minutes or less is retried by
the host from the last step it saved, which may be up to ten requests back, and
a longer one is stamped on the account as `retryNotBefore`, with the place the
walk reached. A row read twice is written once. The scheduled
sync starts nothing before that time, nor while `syncFrequency` is `off`, and
then goes on from there. Any other refusal keeps no place: the next sync starts
over, and the marks keep it short.

## Webhooks

Synci signs each webhook delivery with `X-Synci-Signature` (hex HMAC-SHA256
over the raw body). To use them, store the endpoint's `whsec_...` signing
secret as the `substrate.reamde.dev/core/secret` record `webhooks/synci`:

```yaml
kind: substrate.reamde.dev/core/secret
metadata:
  id: webhooks/synci
data:
  properties:
    displayName: Synci webhook signing secret
    value: whsec_...
```

Then point Synci at
`https://<your-substrate-host>/webhooks/<authority>/synci-webhook` and turn the
`synci-webhook` trigger on. It ships off, and refuses every request until it is
on and the secret is set. The id is outside this package's because only the
webhook door reads the secret: one under the package's id is handed to each of
its functions. The scheduled sync reads everything without webhooks.

Synci signs no timestamp and sends no key, so a server with
[required webhook authentication](../../../docs/operations.md#webhook-authentication)
refuses to enable the trigger; there, leave it off.

## Into banking

`adaptsynci`, triggered by `synci-to-banking` on every create, update and delete
of `synci/connection`, `synci/financialaccount`, `synci/balance` and
`synci/transaction`, populates `substrate.reamde.dev/banking/institution`,
`banking/account`, `banking/balance` and `banking/transaction` using exact
`money` amounts and ISO 20022 classifications. A row in a currency with no
ISO 4217 minor unit, such as a brokerage's BTC, stays in the mirror alone.

`banking/account.synced` says whether Synci still reads the account.
`banking/institution` is one row per BIC, kept by the connection it was built
from; any other connection or provider only fills what it is missing, its
identifiers included. A field Synci empties is cleared where the adapter had
written it; what the owner typed into a field Synci leaves empty stays.

It also links what belongs together:

- **Counterparties.** A transaction with someone outside the person's own
  accounts names a `banking/counterparty`, which gathers the raw statement
  lines banks used for it. The adapter creates it once and only adds spellings
  after, so the owner may rename it or point its `contact` at a person or an
  organisation, such as one Acme contact for Acme Video and Acme Music. See
  [what makes two parties one](#what-makes-two-parties-one).
- **Transfers.** Synci's own pairing is used where it makes one, and moving or
  dropping it frees the side it had named. It leaves it empty for Monzo, so the
  adapter links the two sides itself: a pot move by the pot id both sides carry, and
  a payment between the person's own accounts by the opposite amount within a
  day, only when each side is the other's sole match. Both sides then name
  the other in `counterpartyAccount` and `counterpartyTransaction`, carry no
  counterparty, and a pot names the account it belongs to in `parent`. A
  payment to someone else and an equal one from someone else, a day apart on
  two of the person's accounts, look the same and are linked too; both keep
  `counterpartyName`. A link is taken off both sides when either row is
  declined, deleted or changes its amount.
- **The statement line.** Monzo's structured remittance is a string of
  `declined` and the raw line; the line becomes `bankDescription`, and a
  declined payment the `declined` status.

### What makes two parties one

A counterparty is told apart by the account number (IBAN or BBAN) the bank gives
for the other side together with the name, and by the name alone where it gives
no number, as Monzo does. Case and spacing in a name do not count.

The name is part of it because one account may collect for several payees. The
cost is that one party a bank names in two ways under one number (Acme Ltd,
Acme Limited) is two counterparties. Merge them: later payments of either name
follow the merge. The opposite mistake could not be undone, because one
counterparty cannot be taken apart into two. Where the bank gives names alone,
two people of one name are one counterparty.

A bank may name the other side of a pending payment by name alone and give the
account number once it books. The payment then moves to the counterparty with the
number, and the one it leaves is deleted if no other payment names it and the
owner never edited it. One the owner did edit stays; the new one takes its name
and contact when the payment kept its id, and is the owner's to merge when the
payment came back under a new one.
