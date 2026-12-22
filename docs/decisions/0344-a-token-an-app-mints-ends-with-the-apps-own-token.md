---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
---

# 0344. A token an app mints ends with the app's own token

## Context and Problem Statement

An app the owner approves for full access gets a token without scopes, which
names the app and may expire
([0204](0204-an-app-may-ask-for-full-access-and-its-owner-approves-it-whole.md)).
Acts that need the person's own sign-in, such as letting an agent use a
sandbox without asking, refuse that token. But the app may call `POST /tokens`
with it and get a token that names no app and never expires, and it may
approve itself again for as long as it likes. So an approval for 30 days is
access until the owner finds the second token, and revoking the app does not
end it.

The Console in the Mac and iPhone apps signs in this way. Its Settings list,
mint and revoke tokens, and it signs out by deleting its own token record, so
the token routes cannot simply be closed to apps.

## Considered Options

- Refuse an app's token on every token route.
- Hold what an app's token mints or approves to that token.
- Let only an app whose publisher was verified mint a token.
- Ask for the password again before an app's token mints one.

## Decision Outcome

Chosen: hold what an app's token mints or approves to that token, because it
closes both ways out and every route the native Console uses still answers.

- **The token record names the app's token it stands on**, `mintedUnder`, a
  reference the engine writes. It is read inside the mint's transaction from
  the token that asks (`POST /tokens`) or approved (an app's code), the place
  [0272](0272-signing-out-everywhere-ends-every-token-the-person-holds-and-every-stream-ends-with-its-token.md)
  already checks that token, so no caller sets it and no second route can
  miss it.
- **It expires no later than that token.**
- **Revoking a token revokes what stands on it, in the same transaction**,
  and so on down the chain.
- **It is the app's wherever a person's own sign-in is asked for**: standing
  consent, a voice thread, release notes, and work that must stop when its
  token does.
- A sign-in's token, and what it mints, is unchanged. So is a token already
  minted: nothing on its record says an app made it.

Refusing the routes was rejected because it takes the Tokens page, signing
another device out and signing out itself away from the native Console, and
still leaves approving. A verified publisher says who made the app, not that
its token has not leaked, and a Console on a server that cannot read DNS is
not verified. Asking for the password puts it back into the app, which 0204
moved sign-in to the browser to end, and leaves approving open too.

### Consequences

- Good, because an app's access ends when the owner revokes it or when the
  approval runs out, whatever the app did meanwhile.
- Bad, because a script or an assistant given a token made in the Mac or
  iPhone Console stops working when that Console signs out, signs in again or
  reaches the end of its approval. The form says so, and a browser or
  `substratectl` still mints a token that lasts.
- Bad, because a token an app minted before this keeps the access it had
  until somebody revokes it.
- Bad, because an app with full access can still do lasting things other than
  mint: this holds its tokens, not its writes.

### Confirmation

`TestWhatAnAppsTokenMintsEndsWithIt` (`internal/engine`) and
`TestTheNativeConsoleManagesTokensAndWhatItMintedEndsWithIt` (`internal/api`),
and the console's tests of the Tokens and AI assistants pages.

## More Information

Amends 0204, whose full-access token was to work like a sign-in's, for the
tokens it makes only. Revisit if people need a lasting token from a phone
often enough that opening a browser is a burden.
