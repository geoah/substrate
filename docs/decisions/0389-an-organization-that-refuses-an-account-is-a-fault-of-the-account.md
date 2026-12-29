---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0389. An organization that refuses an account is a fault of the account

## Context and Problem Statement

A GitHub organization can refuse the app or ask for single sign-on. The sync
skipped its items, counted them and ended `ok`, so the console and `substratectl
sync status` both called the account healthy while its pull requests stopped
changing. A Notion integration that no page is shared with
ended `ok` too. Only the owner can mend either.

## Considered Options

- Keep `ok` and rely on the status text.
- A sixth `syncState` word for "partly refused".
- `erroring`, with the rest of the account still synced.

## Decision Outcome

Chosen: `erroring`. It is the word every reader of the sync trait already turns
into "needs attention", and the trait's words cannot be extended without changing
every one of them.

- The run reads everything else first and keeps its positions.
- `syncError` opens with what the owner has to do, and says from when the stored
  records are: the first refusal, or, for one from before this version, which kept
  only the last, the newest change stored of that organization.
- A record that can no longer be refreshed says since when: `refusedSince` on the
  organization's repositories and on their open pull requests and issues. Closed
  ones rarely change and are left alone.
- Notion pages that are shared and older than the window are no refusal. The
  sync writes the newest one's time to `newestItemAt`, so the account's quiet
  warning opens
  ([0390](0390-an-account-says-when-its-newest-item-is-from.md)).
- `ignoredOrganizations` on the account names the ones whose refusal is no fault,
  since a member often cannot get an organization to approve an app.

### Consequences

- Good, because the console and `substratectl sync status` show the refusal, and
  what to do, wherever they show any other failure.
- Bad, because the account reads as failing while everything outside that
  organization still syncs. The sentence names the organization.
- Bad, because the first run after a refusal, and the first after it ends, each
  write every open pull request and issue of the organization, and a reader of the
  latest changes sees them all.
- Bad, because GitHub's search leaves out an organization whose single sign-on
  session ended without a refusal. The sync notices when it next reads one of its
  open pull requests or repositories.

### Confirmation

`internal/providertest/py/test_github_refused.py`, the restricted organization of
the GitHub end to end case, and `NothingSharedTest` in
`internal/providertest/py/test_notion_blocks.py`.
