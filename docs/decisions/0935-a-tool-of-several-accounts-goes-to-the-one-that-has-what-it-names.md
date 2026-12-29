---
status: proposed
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0935. A tool of several accounts goes to the one that has what it names

## Context and Problem Statement

An owner who connects two Google accounts got a refusal from every Google tool
that a model called without `account`. The call usually said enough: a thread
is in one mailbox, and a search for a mail means all of them. The model lost a
turn each time and then guessed which address to try first.

## Considered Options

- Keep the refusal, and tell the model in the prompt to name the account.
- Let the owner mark one account as the default.
- Look for the thing the call names in the mirrored records.
- Ask Google: search every account, and read what the call names from each.

## Decision Outcome

Chosen: ask Google, because an id says by itself which account has it, and the
mirror may be off or behind.

- `gmail_search`, `drive_search` and `calendar_free_busy` read every account
  that may, at the same time. Each row names its account. One that fails is
  listed in `notSearched` beside the answers of the others.
- A call that names a thread, message, draft, event, calendar or file reads
  its id from each account and goes to the one that answers. A calendar whose
  id is the address of a connected account needs no read.
- For a read any account that has it will do. For a change exactly one may
  have it. An event that two accounts were invited to is refused.
- A call that names nothing, such as a new mail, is refused as before. Every
  refusal lists the addresses.

`gmail_send` still sends only what the owner approved
([0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)).
The look for `replyTo` picks the sending account and no recipient.

### Consequences

- Good, because the first call works, and one address is not mistaken for all.
- Good, because an answer says which accounts it covers.
- Bad, because a call without `account` costs one more read for each account.
- Bad, because the approval card of a reply does not show which address
  sends it unless the model named one.

### Confirmation

`SeveralAccountsTest` in `internal/providertest/py/test_google_api.py` holds
the choice, and `TestGoogleToolsChooseTheAccount` the tools.

## More Information

[docs/bundles-catalog.md](../bundles-catalog.md#googles-tools). Another
provider whose tools serve several accounts follows the same rule.
