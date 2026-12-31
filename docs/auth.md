# Users, tokens, and actors

A **user** is a person, and three things make one
([decision record 0274](decisions/0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md)):

- an **identity**, held by the server beside the repositories: the name the
  person signs in with, a password, and, unless they skipped it at
  registration, a TOTP second factor
  ([decision record 0237](decisions/0237-a-second-factor-is-the-owners-choice-and-sign-in-asks-for-the-code-only-of-an-account-that-has-one.md)).
  It holds no data;
- a **repository**, whose name is its authority, which holds everything the
  person has;
- the person's **actor** in the repository, a `substrate.reamde.dev/core/actor`
  record of type `person` that names their identity: a person is in a
  repository while a person actor there names them, and their writes link
  that actor. The server keeps an index of those actors for the identities
  it holds (`identity_repositories`), which a sign-in and every token are
  checked against. Two rules hold the index to the actors:
  - It is never ahead of them. While the server admits anyone, the index
    names nobody the repository's live person actors do not name. A person
    whose actor a restored history disabled or deleted has no access once
    the boot that reads that history has run, nothing writes that actor
    again, new work that acts for them is refused, what they left running
    is settled at the next open for nobody, and only `user reset` gives the
    repository a person, with an actor of their own. A repository from
    before identities is the one exception, told apart by what it holds (an
    actor kind that declares no identity, a sign-in record, or a line of
    one): it keeps the person its old sign-in named until its first open
    writes that person onto its actor.
  - It is behind them only while the database refuses the write. After a
    person's actor commits, its row of the index is written on a context
    of its own, not the request's, and tried again until it lands or the
    process stops; the next boot derives it.

  Wherever actors arrive another way (an import, a restore, a rebuild) the
  index is derived again from them before the repository is offered to
  anyone, at every boot and at the end of a rebuild. A sign-in names the
  person, who picks the repository it opens.

A person may also have no sign-in at all: an admin adds them to one
repository and mints the tokens they reach it with ([roles](#roles)).

Registration creates a person's first repository and names it after them;
an admin may add them to others. A **token** is how anything reaches a repository; every token is
an ordinary [record](data-model.md) in the repository it opens and names the
identity it acts for, so the same reads, the same changelog and the same
console pages that show your tasks show your tokens too. The identity is no
record of any repository, so no repository's history holds the person's
factors.

## The invite code

Registering creates the user and, in the same transaction, the repository,
seeded with the `core`, `llm`, `console`, `observations` and `assistant` packages and three keyless `llm/provider` rows
(`openai`, `anthropic`, `gemini`). One **invite code**, configured on the
service as `SUBSTRATE_INVITE_CODE`, gates that door: with one set,
`/register` and `/register/enroll` admit only a request that presents it, and
a wrong one is `401 auth`. The code is compared in constant time.

By default, with no code configured anyone who can reach the substrate
may register. The operator can explicitly require a configured code or
close registration entirely. When closed, both registration calls answer
`403 forbidden` even with a valid code. Check `registration.closed` first,
then `registration.inviteRequired` at `GET /.well-known/substrate/server.json`.
See [operator settings](operations.md#the-invite-code).

Users cannot see each other, and there is no admin user. The operator acts on
the box, through
[substratectl's operator mode](operations.md#operator-recovery) (its "operator
hat", the DSN-speaking side of the CLI).

## Registering

Registration is two calls, and only the second writes anything:

```http
POST /register/enroll
{"inviteCode": "…", "identity": "ada.example.com"}

→ 200 {"totpSecret": "JBSWY3DPEHPK3PXP",
       "otpauthUri": "otpauth://totp/Substrate:ada?secret=JBSWY3DPEHPK3PXP&issuer=Substrate&algorithm=SHA1&digits=6&period=30"}
```

The caller holds the seed and hands it back with one code, so an abandoned
registration leaves no row to expire and nothing to sweep:

```http
POST /register
{"inviteCode": "…", "identity": "ada.example.com", "password": "…",
 "totpSecret": "JBSWY3DPEHPK3PXP", "totpCode": "123456", "label": "laptop"}

→ 201 {"token": {…}, "secret": "substrate_tok_…",
       "repository": "ada.example.com", "identity": "ada.example.com"}
```

By default a registration may skip the second factor with `"skipTotp": true` in
place of `totpSecret` and `totpCode`, and no `/register/enroll` call before
it. The account then signs in with its password alone until its owner turns a
factor on ([below](#the-credential-and-the-password-factor-rule)). The skip
is explicit: a registration that sends neither an enrollment nor `skipTotp` is
refused `422`, so a client that lost its enrollment on the way does not create
an account without one by accident.

Where `registration.totpEnrollmentRequired` is true, a skip or missing enrollment
gets `422 validation`. The server must verify a code from the candidate
seed. The operator can [require a second factor](operations.md#requiring-a-second-factor)
for existing accounts as well.

New passwords take 8 to 1,024 Unicode code points. A password-only account
needs **at least 15** when setting or changing a password, except on the
local server with verification disabled. The server rejects repeated
single characters and a small built-in list of common passwords. It checks
the entire password locally. Existing passwords continue to verify.

`identity` is the name the person signs in with, and the repository
registration creates takes the same name unless the request names another in
`repository`. The repository's name BECOMES its authority, any DNS name its
user controls (`ada.example.com`, `geoah.me`). The packages its user declares
kinds in live in the repository's local namespace, `~`, not under the name
([0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)). Both names keep that DNS-style form, so
another server could one day vouch for a person's. A name carrying a dot is
taken as it is; a bare label is completed under the server's public host
([the default name](#the-default-name)), and the response says what was
created. A name is lowercase DNS labels with at least one dot, within the DNS
length limits, and unique across the substrate; a repository's is never under
`substrate.reamde.dev` (where the shipped vocabulary publishes), nor a name
another repository held in the last 90 days. An admin can rename the
repository ([renaming a repository](#renaming-a-repository)); the person's
name stays as registered. A request that names no `identity` is refused `400`
with the field to send. The repository's own `repository` record carries its
name, so a client that only speaks the record API can read it back.

That one name is everywhere a person or a client names the repository: a
delivery envelope's `repository.authority` carries it and a webhook URL takes
it. The repository's storage is keyed by an id minted at registration
instead (`rnd-…`): the directory under the data root, every table, and the
webhook address the server gives out
([decision record 0261](decisions/0261-a-repository-is-keyed-by-a-minted-id-and-its-name-keeps-every-other-job.md)).

That second call is **one creation act**: the seed (the `core`, `llm` and
`console` packages and the provider rows), the recovery key and the first
token all commit as one transaction in the new repository's changelog, and
the control-plane rows that make the repository and the person exist are
written last, in one transaction of their own, so the person exists exactly
when the repository is already complete. Anything that fails before that erases what it wrote: a
failed registration creates nothing, and no order of failures leaves a
half-created user.

Registration therefore ends logged in: the response carries the first token's
secret.

## The default name

A short name is completed under the server's **configured public host**, the
host of `SUBSTRATE_PUBLIC_URL`, never under the address a request arrived at,
which a caller chooses
([decision record 0288](decisions/0288-a-short-name-is-completed-under-the-configured-public-host-and-a-local-name-is-for-development.md)).
A name under `localhost` or an IP address names nothing outside one machine,
so a new repository may take one only in **development**: a server whose own
public host is `localhost` or a loopback address, which is what `mise run
dev` and `compose.yaml` configure.

| You type | The server's public URL | The name |
| --- | --- | --- |
| `ada` | `https://substrate.example.com` | `ada.substrate.example.com` |
| `ada` | `http://localhost:8080` | `ada.localhost` |
| `ada` | `http://127.0.0.1:5173` | `ada.127.0.0.1` |
| `ada.example.com` | any | `ada.example.com` |

Outside development `ada.localhost` and `ada.127.0.0.1` are refused as a new
name, at a registration (the person's and the repository's) and as a rename's
new name. A server with no public
URL completes nothing: a short name is refused, saying to type the whole name.
Discovery says the host (`registration.nameHost` in
`GET /.well-known/substrate/server.json`, empty where none is configured), so
a client previews the name the person will get. A repository named under `localhost` before the rule keeps
its name, is found by it, and can be renamed. Finding an existing person or
repository by a short name (a sign-in, a delete) completes it under the public
host, or under the request's host where none is configured, as before.

## Renaming a repository

A repository's name is an alias: what people type and see. Its id keys its
storage and its own kinds are `~`, so a rename moves no stored value
([decision record 0287](decisions/0287-a-repositorys-name-is-an-alias-and-a-former-name-holds-for-90-days.md)).

```http
POST /repository/rename
{"identity": "ada.example.com", "repository": "ada.example.com",
 "password": "…", "totpCode": "123456", "name": "lovelace.example.com"}

→ 200 {"id": "rnd-01jbx…", "name": "lovelace.example.com",
       "formerNames": [{"name": "ada.example.com", "until": "2027-02-11T12:00:00Z"}]}
```

Like the delete, it presents the person and their current factors in the
body and no token
([the password-factor rule](#the-credential-and-the-password-factor-rule)),
and only an admin of the repository renames it ([roles](#roles)): a person
who may open it and is no admin is refused `403` `not_permitted`, and a
person who may not open it the plain `403` `forbidden`.
`name` is completed as a registration's is ([above](#the-default-name)). A
name another repository holds, as its name or as a former name, is refused
`422`, as a registration of it is. A name the repository holds a package
under is refused `409` `conflict`, naming the package: choose another name,
or uninstall the package first. An archive import under another name is
refused the same way, against the packages the archive holds. These
refusals are early ones; what holds the meaning of stored names is that a
name the repository holds a package under does not spell `~` while it
does: should a rename and an install pass each other,
`publisher.example/tasks/task` still names the publisher's kind, and the
repository's own kinds are written `~`. An authority row with no package
under it changes no name's meaning, and a rename leaves it as it is.

**For 90 days after the rename the old name is a former name.** It resolves
to the repository on every door that takes a name: a record address in the
full-name spelling (`/api/v1/ada.example.com/tasks/task/…` is `~/tasks/task`),
`filter.kinds`, an app's scopes and its check, the webhook door by name, a
sign-in's choice of repository (whose answer names the repository by its
name now), and the operator's commands. No registration or rename elsewhere takes it. At the
moment the 90 days end it stops resolving and is free, both at once. A
second rename starts the hold of the name it retires and leaves the first
former name to its own moment; renaming back to a former name makes it the
name again. While a former name answers, a package that name publishes is
not installed here (`409` `conflict`, saying until when). Deleting the
repository frees its name and every former name at
once ([0236](decisions/0236-an-owner-may-delete-their-repository-and-the-name-is-freed.md)).

**What moves at once, and what follows:** the name moves at the rename's
commit, so from then on the new name resolves and the old one is a former
name. The repository's own record (`name`, `authority`), the `name` of its
first person's actor record, which reads as the repository's name, and its
domain proof follow in the background right after; one that does not
finish is done at the repository's next open. No person's sign-in name moves: it
is their identity's, held beside the repositories, and the repositories they
may open are linked by id. A [verified domain](#verify-domain) is a proof for the
old name, so the stamp and any pending proof are cleared, and Verify domain
answers the record for the new name. What a webhook URL, an app's token or a
saved context hold keeps working: a webhook address the server gives out
names the id, an app's token is bound to the repository, and an address by
the old name resolves for the 90 days. A client stores the new name from the
rename's answer; `substratectl rename` does, and so does the console's
Settings. Actor texts in the history keep the name they were written with.

## Verify domain

Registration takes the name on its owner's word, so on a shared server
anyone can register a domain they do not hold. **Verify domain** proves it
afterwards
([decision record 0208](decisions/0208-a-repository-proves-its-name-with-a-txt-record-after-registration.md)).
Until it passes, the console marks the name unverified beside it and on an
app's approval page. The console's register page completes a label under the
server's host and takes a domain of the reader's own only through its
advanced option, which says to use a domain they own and previews the record
below; a registration under such a domain lands on Settings, Verify domain.

```http
POST /api/v1/repository/domain

→ 200 {"name": "_substrate.ada.example.com",
       "record": "v=substrate1 server=https://substrate.example.net proof=k3j9x2abcd",
       "proof": "k3j9x2abcd"}
```

Add `record` as a TXT record at `name` in the domain's DNS. The proof is
one-time and stays pending on the repository record (`domainProof`) until a
check passes, so asking again answers the same record. Then check:

```http
POST /api/v1/repository/domain/verify

→ 200 {"verified": true, "verifiedAt": "2026-11-02T12:00:00Z"}
```

The check reads `_substrate.<repository>` and holds its `proof=` to the
pending one; the proof is the evidence, since only the name's controller can
publish it. Then it confirms that `server=` reaches this server: with
`SUBSTRATE_PUBLIC_URL` set, `server=` must equal that origin exactly, and in
every case the check fetches `server=`'s `/.well-known/substrate/server.json`
and compares its `server.instance` with this server's, an id each server
mints once into a file under its data root. This is a consistency check, not
authentication of the server: a proxy in front of this server relays its
document. A pass stamps `domainVerifiedAt` on the repository record and
spends the proof; the record may then keep `server=` alone. A failure
answers `verified: false` and a `reason` naming what to change: no record, a
record that does not parse, the proof differs, `server=` names another
substrate, or the lookup failed. An earlier stamp stands through a failed
check, and a server that lost its data root (and so minted a new instance
id) keeps the stamps it wrote.

A name of exactly one label under the host of `SUBSTRATE_PUBLIC_URL`
(`ada.substrate.example.net` on `https://substrate.example.net`) passes with
no record. The request's `Host` header never counts, so with no public URL
configured every name needs the record. The check never dials a loopback or
private address, so a development server verifies only names under its
public URL's host. Both routes refuse a scoped app token; a full-access
token is a sign-in and acts as the owner
([decision record 0204](decisions/0204-an-app-may-ask-for-full-access-and-its-owner-approves-it-whole.md)).
Settings shows the record to copy and a **Check** button, and
[`substratectl domain`](substratectl.md#verifying-the-repositorys-name) runs
the same two calls.

## Logging in

A login names the person, presents the factors directly and mints a token
record in the repository it opens:

```http
POST /login
{"identity": "ada.example.com", "password": "…", "totpCode": "123456", "label": "laptop"}

→ 201 {"token": {"id": "…", "label": "laptop", "createdAt": "…"},
       "secret": "substrate_tok_…", "repository": "ada.example.com",
       "identity": "ada.example.com"}
```

A login that names no `repository` opens the person's one repository. A
person who may open several and names none is answered `409 conflict` with
the reason `repository_required` and the repositories to pick from, and the
code they sent is not spent, so the same request naming one, by its name or
its id, signs in:

```http
→ 409 {"error": {"code": "conflict", "reason": "repository_required",
       "message": "…", "repositories": [{"id": "rnd-…", "name": "ada.example.com"},
                                        {"id": "rnd-…", "name": "notes.example.com"}]}}
```

A repository the person may not open is `403 forbidden`, whether it exists or
not. `GET /identity`, with a full token, reads the person it acts for: the
name, whether their sign-in asks for a code (`secondFactor`) and the
repositories they may open.

**There is no session concept beside the token.** A session _is_ a token
record: the console holds one exactly like a script does, logging out revokes
it, and there is no sessions table to reap. By default a password change
leaves tokens in place unless it sends `"signOutEverywhere": true`. A server
with a [token lifetime limit](operations.md#limiting-token-lifetime) always
[signs out everywhere](#signing-out-everywhere) on password change, even
when the client omits that field or sends `false`.

When TOTP is mandatory, the server checks the
`totpVersion` of each token against the current version of the identity's
factors. Only a registration or sign-in with both factors under that policy
can establish this proof. A script or app token inherits the proof from the
token that minted or approved it. Changing either factor invalidates the
proof.

Every failure (an unknown name, a wrong password, a wrong code) answers
one identical `401 auth`, and the engine does the same password-hashing and
HMAC work on all three so timing is not an oracle either.

Sign-in is two steps for an account with a second factor. A login with the
right password and no code answers `401` with the code `totp_required`
instead, and the client asks for the code and sends the login again with it.
With optional enrollment, an account without a factor signs in at the
first step. When TOTP is mandatory that account gets `401 auth` until
[operator recovery](#losing-both-factors). The `totp_required` answer
comes only after the password verified, so a caller without the password learns nothing from it; a caller
with the password learns that it is right and that the account has a factor.
The credential changes below answer a missing code the same way.

## Server release notes

When you open the signed-in console after an upgrade, **What’s new in
Substrate** groups updates since your last acknowledgement alphabetically
by product area. Changes that span areas can appear under **General**. Each entry is
marked **Added** or **Fixed**. **OK** saves the displayed version across devices
and repositories. Closing the dialog leaves the notes unread. Existing
accounts start at v0.140.1. A new account starts at the release it joined.

With a personal token, `GET /identity/release-notes` returns `since`
(exclusive), `through` (inclusive) and `releases`, newest first. Each
release has a `version`, a `date` and whichever of `added` and `fixed`
have entries. Each entry has `text` and an optional `scope`. An empty
list of releases means there is nothing to show.

Send the displayed `through` value to `POST /identity/release-notes`
as `{"version":"0.145.0"}`. It answers 204. An unknown or future version
is refused with 400. A second acknowledgement or one from an older tab
cannot move the version backwards.

## Tokens

A token is a record of kind `substrate.reamde.dev/core/token` carrying a `label`, an
optional `expiresAt`, and the SHA-256 of its secret. Nothing on the record says
when it was used: authentication is a read, so a busy token never appends to
the changelog. The token list does say it ([when a token was last
used](#when-a-token-was-last-used)).
The secret itself is `substrate_tok_` followed by 40 hex characters, shown
**exactly once** at mint. The prefix is there so leak scanners match it with no
false positives.

```http
POST /tokens          # authenticated mint
{"label": "backup", "expiresAt": "2027-01-01T00:00:00Z"}
→ 201 {"token": {…}, "secret": "substrate_tok_…"}

GET    /tokens        # → 200 {"items": [ … ]} — metadata only, never a hash
DELETE /tokens/{id}   # revoke
```

An admin's full token mints a token for a person without a sign-in by
naming their actor's id in `person` ([roles](#roles)); the token acts for
that person and records who minted it (`mintedBy`), and every token minted
standing on it carries the same. A person with a sign-in mints their own.

### When a token was last used

`GET /tokens`, the console and `substratectl token list` say when each token
last authenticated a request, so a token nothing uses can be told from one
that something does before it is revoked:

| The reply has | Reads as |
| --- | --- |
| `lastUsedAt` | used then, or up to a day later: the server notes one use a day |
| `neverUsed: true` | not used since it was made |
| only `usesRecordedFrom` | not used since then; it may have been used before |

The third row is a token from before the server recorded uses, or one an
archive brought back: `usesRecordedFrom` is when this server first opened the
repository with it. A database put back from a dump of its own knows the uses
up to that dump and none after it. A request the token was refused on is no use. A watch the
token holds open is one, and so is a request that failed for another reason
once the token was accepted.

What is recorded is kept beside the token and not on its record. It adds
nothing to the changelog, `repository rebuild` keeps it, and an
[archive](operations.md) does not carry it. It goes when the token ends. A use
the database would not take is held in memory, listed from there, and tried
again each minute and at a clean stop. A server that is killed first, or whose
database refuses that last try too, loses it; its log names the token.

An unused token can still be what other work stands on. Revoking an app's
token ends the tokens [made with it](#a-token-an-app-makes), and a scheduled
action held to one that ended fails at its next run. The console counts both
before it asks.

### A token an app makes

An app the owner approved for full access, like the Console on a Mac or an
iPhone, may mint tokens and approve other apps. Each one names the app's own
token in `mintedUnder` and is held by it
([0344](decisions/0344-a-token-an-app-mints-ends-with-the-apps-own-token.md)):

- It expires no later than the app's token, whatever `expiresAt` asks for.
- Revoking the app's token, or signing out of the app, revokes it in the same
  write, and so does signing in to the app again, which replaces its token.
- It passes no check that asks for the person's own sign-in, such as letting
  an agent use a sandbox without asking or acknowledging release notes.

What such a token mints is held by it in turn. For a token that outlasts an
app, mint it from a browser or with `substratectl token create`. A token
that an older server minted for an app names no app, and works until it
expires or is revoked.

Five things follow from a token being a record:

- **A token without `scopes` has full access to its repository.** There are
  no roles, no ACLs, and no actor set on the token. Authentication is a hash
  lookup that finds the token record, and the repository holding that record
  _is_ the request's repository
  ([0143](decisions/0143-a-token-has-full-access-to-its-repository-and-a-login-token-does-not-expire.md)).
  The person it names must still be able to open that repository.
  [Recovery after restore](#losing-both-factors) can restore that access.
  Mandatory TOTP also requires the proof described above. A change the server makes to who may open
  a repository (a repository deleted, a person no actor names any more)
  holds every token of that repository to the table from before it commits
  until it is proved to have ended, so it takes effect at once; a change
  made to the tables by hand, outside the server, takes effect within the
  token cache's minute.
  Every session, script and device token is one of these. A token an app got
  through the authorization flow carries the `scopes` the owner approved and
  reaches only those kinds, on the records route (lists, window and
  aggregate reads, every search mode), the record path, the change feed and
  the blobs its records name, plus the functions a `call:` scope names
  where its scopes cover their reach, and the unit reads (`/api/v1/units`,
  `/api/v1/units/convert`), which no scope limits
  ([apps](apps.md#use-the-token),
  [0194](decisions/0194-an-app-gets-a-scoped-token-through-a-registration-free-authorization-flow.md),
  [0219](decisions/0219-an-apps-token-reads-windows-aggregates-semantic-search-blobs-and-the-feeds-history-over-the-kinds-it-reads-and-calls-the-functions-its-call-scope-names.md)).
- **Revoking is deleting the record.** No row means no access. The same write
  reaches from `DELETE /tokens/{id}`, from the generic record delete at
  `DELETE /api/v1/substrate.reamde.dev/core/token/{id}`, from the console, or from
  `substratectl token revoke`. Every stream the token opened ends too: a
  watch on the records route or the change feed, a chat's stream and a
  thread's events read their token again whenever the repository's changelog
  moves, which a revoke does, and end with an `auth` error (a terminal frame
  on a watch, an `error` event with `"code": "auth"` on an agent stream, and
  a plain `401` for an agent stream whose first event had not gone out). A
  long transfer reads its token between its writes, at most once a second:
  an export or a blob's bytes still going out are cut, which a client reads
  as a body that ended early. [What ends with a token](#what-ends-with-a-token)
  says which responses do which.
- **A person revokes their own tokens; another's is an admin's.** A token is
  sign-in material, which no rule reaches but by naming it and which the
  `admin` role reaches by being `admin` ([roles](#roles)). The engine refuses
  a token delete from installed code with `403 forbidden`, whatever its
  declaration names: a function's `delete` effect, an agent's `write`
  built-in, and a policy judge's accept of a proposed delete. A judged
  proposal escalates to a person's review instead, and an admin's accept
  revokes. The loader refuses a function or agent whose `permissions.writes`
  names `substrate.reamde.dev/core/token` or `/credential`, and a stored one
  quarantines its package at the next open.
- **Expiry is server-enforced.** At `expiresAt` authentication fails with
  an `auth` error, no revoke step needed. By default a token without an
  expiry lives until deleted, and login and registration mint theirs
  without one
  ([0143](decisions/0143-a-token-has-full-access-to-its-repository-and-a-login-token-does-not-expire.md)).
- **They list and read like anything else.**
  `GET /api/v1/records?filter={"kinds":["substrate.reamde.dev/core/token"]}`
  is an ordinary list, and every mint and revocation is a row in the
  [changelog](changelog.md).

With a positive [`SUBSTRATE_TOKEN_MAX_AGE`](operations.md#limiting-token-lifetime),
every token expires at the earlier of its stored expiry and its creation
time plus that age. This includes existing tokens. `GET /tokens` shows the
effective deadline. The generic record API shows the stored property.
New tokens also inherit the deadline of the token used to mint them or
approve the app, including a full-access app or an assistant. Only a fresh
sign-in starts a new interval. Revoking one token ends just that token and,
for an app's, [the ones it made](#a-token-an-app-makes).

Under this policy, scheduled actions and an agent's reads, writes, tool
calls and model requests also check the tokens the work carries,
including after the request ends.
An expired or revoked token stops further work at those checks. Calls
already sent can finish. Signing out leaves separately authorized provider
connections in place. With the policy off, an existing schedule keeps its
authorization across sign-in expiry. Revoking its token still stops it.
An expired bearer cannot start a new authenticated request under either
setting.

Present one on every request under `/api`:

```http
Authorization: Bearer substrate_tok_…
```

## Roles

What a person may read and write in a repository is the roles they hold
([0275](decisions/0275-what-a-person-may-do-is-the-roles-they-hold-and-nothing-is-called-owner.md)).
A role is a record of `substrate.reamde.dev/core/role`: a name and a list of
rules, each a list of verbs (`read`, `write`, which includes read) over a
list of kinds, spelled as an app's scope spells them (`*`,
`<authority>/*`, `<authority>/<package>/*`, one kind,
`implements(<trait>)`, `~` for the repository's own authority). Rules only
add. A person's actor names the roles they hold (`roles`), and they are read
on every request, so a role changed or taken away holds from the next one
([0295](decisions/0295-a-persons-token-is-held-to-that-persons-roles.md)).

| Role | May |
| --- | --- |
| `admin` | everything: every kind, the control kinds and sign-in material included, and changing who may do what |
| `editor` | read and write every kind that is not a control kind |
| `viewer` | read every kind that is not a control kind, and write their own [thread marks](agents.md#read-state), which say how far they have read each chat |

The **control kinds** decide what code runs, what it may do, what the
vocabulary is and who may do what
([0276](decisions/0276-one-check-holds-every-hand-that-writes-and-one-list-names-the-control-kinds.md)):
triggers; policies; AI providers and the
models they offer; a package's settings, the kinds its bundle takes as
inputs, and the accounts that connect it; declarations, with
the overrides that stand in for a key of one (a kind's `core/retention`, an
agent's `llm/agentoverride`); actors; and roles. A kind's description says its class (`control`, with `sign-in`
for sign-in material). A rule reaches one only by naming that kind; `*`
never does. `admin` reaches every one by being `admin`. A change request is
not one: deciding it writes its target as the person who decides, so an
editor accepts or adjusts a request only where they could write its
target.

Who may do what is fixed, not a rule: no rule writes an actor or a role, a
person's roles among them. Only an admin changes them, and the last admin
keeps the role. Nothing is called owner: the creator is the first admin,
and every person a repository had before roles became one.

**An admin writes people and roles as records**
([0343](decisions/0343-an-admin-writes-people-and-roles-as-records-and-a-person-may-have-no-sign-in.md)),
through the same record routes as anything else, with a token of their
own; no other hand writes either kind, an assistant's or an app's token
for an admin included, and the operator's interface does the same
(`AddPerson`, `SetPersonRoles`, `PutRole`).

- A **role** is put, patched and deleted at
  `/api/v1/substrate.reamde.dev/core/role/{id}`. The three that ship stay
  the engine's, and a role a person holds is not deleted.
- A **person** is added by creating an actor of type `person` with the
  roles they hold, which must exist. Naming `identity`, the name someone
  signs in with (or its id), adds that person, who then signs in to the
  repository. Naming none adds a person without a sign-in (below). The
  actor's id is the engine's, derived from the person.
- A person's `name` and `roles` are patched on their actor, and
  `disabled: true` takes them out: their tokens there stop at once, the
  first person and the last admin stay, and nothing puts a person back.
  An actor is never deleted.

```http
POST /api/v1/records
{"kind": "substrate.reamde.dev/core/actor",
 "properties": {"type": "person", "name": "Bob", "roles": ["library-guest"]}}
```

**A person without a sign-in** has an actor and no identity the server
holds: its `identity` is an id the engine minted in the repository
(`prs-…`), which no sign-in, index or reset takes for an identity. They
never sign in. An admin mints their tokens (`POST /tokens` with
`person`, below), which authenticate while their actor is live, and
taking them out revokes those tokens in the same write. They hold roles as
anyone does, and `$me` is their actor. A server that requires a second
factor adds nobody without a sign-in.

**A rule may hold to some records.** A rule's `where` narrows it from its
kinds to the records of them that match
([0342](decisions/0342-a-roles-rule-may-hold-to-the-records-a-where-matches.md)):
record `ids`, and per property `eq` or `in`, every condition at once. A
value is a string: a reference's record path, an enum's value or a
string's. `$me` is the person the request acts for, on a reference to the
actor kind; any other word beginning with `$` is refused, kept for the
variables a later release adds. A rule with a where names its kinds
exactly, never a glob, a trait or a control kind, and compares only
properties each of them declares, which the engine checks when the role is
written.

```yaml
rules:
  - verbs: [read]
    kinds: [~/library/library]
  - verbs: [write]
    kinds: [~/library/book]
    where:
      properties:
        library: {eq: ~/library/library/lib1}
  - verbs: [write]
    kinds: [~/library/list]
    where:
      properties:
        owner: {eq: $me}
```

A person whose rules reach a kind only through a where reads a record of it
that matches, and one that does not is answered as missing. A list names
the kind alone and is narrowed by the where before it pages; a condition the
list names on a property the where holds keeps the values the two share
(`me` names their own actor there too). Rules that each select by id alone
or each by the same single property combine into one list. For other
combinations, list one rule at a time by naming all its conditions in the
filter. The change feed shows the records
that match as they stand. A search, a window, an aggregate and the list of
every kind have no record to narrow by: one naming the kind is refused, and
one that names none leaves it out. A put, a patch and a delete land when
the record matches as it was and as it becomes, so a person cannot take a
record that is not theirs or give theirs away; writing `me` on a property
the where holds to `$me` writes their actor. A reference they write to
such a kind names a record they read. Every other write of the kind (a pin,
a merge, a vocabulary apply) is refused, and so is a function or an agent's
reach over it: the doors that act on a kind whole are held to a rule that
reaches it whole.

**One check holds every hand.** A write is allowed when the rules of the
hand that writes allow it and, where it acts for someone, that person's
rules allow it too: never more than both. A person's rules are their roles;
an app's token is held to its scopes and to its person's roles; an
assistant's reaches what its person's roles reach but sign-in material; a
function or an agent is held to the writes its declaration lists, naming
each control kind it writes (but a policy, which installed code never
writes), and, read by read and write by write, to the
roles of the person its turn acts for and the grant of the app that drives
the turn, each as it stands at that read or write. So an agent a viewer
starts writes nothing but its own conversation, a role reduced or an app's
token revoked holds from the run's next read or write, and a function a
trigger runs, acting for nobody, keeps its own rules. Answering a run's
question, approving its call, writing its next message or stopping its turn
is admitted only to a hand that could have started that run itself, and the
work it continues is held to that hand too. Whose rules hold a run's work
once its request is over (an approved call, a background job, a resume) is
stored on the run's own records, `heldTo`, which the engine alone writes and
the person's view does not show; work reads its own record's, never the
conversation's latest turn, so a person's message between an app's call and
its approval does not lend the call the person's rules. Work asked before
the release that records it is refused once, and the person asks again. A
refusal by a rule is `403 forbidden` with the reason `not_permitted`.

**What a person who is not an admin reaches.** Every route is public, for
an admin, or held to its rules
([0294](decisions/0294-every-route-is-public-for-an-admin-or-held-to-its-rules.md)).
Such a person reaches the routes an app's token reaches, held by the same
view to their roles instead of a grant: they read and write what their
rules reach, talk to every agent whose reads their rules cover and call
every function whose reach they cover, and a kind their rules do not read is
answered as one the repository never declared; the unit graph is read where
their rules read units and conversions. Their own sign-ins
(`/tokens`) and identity (`GET /identity`, which lists the roles they hold
in each repository) are theirs whatever their roles. The list of kind
declarations holds the kinds their rules read, and they search the history
of the kinds they read whole. Every other route answers them `403
forbidden`, `not_permitted`: merging and splitting records, which rewrite
references in kinds they may not write, and `/sync/status`, whose syncs sit
on account kinds, among them. An app's token that delivers to a webhook
(`webhook:`) acts for its person: it delivers only while they hold a role,
and the delivery's run is held to their roles.

## Signing out everywhere

A full-access token can mint another with no password (`POST /tokens`),
mint an assistant's token, and approve an app, so revoking a sign-in that
leaked does not end the leak: whatever it made meanwhile still works. Only
[an app's token](#a-token-an-app-makes) takes what it made with it.
Signing out everywhere does. It ends every token the person holds, in every
repository they may open, with each repository's tokens that name no person:

| Token | Ended | Why |
| --- | --- | --- |
| From `/login` or `/register` | yes | It is a sign-in. |
| Minted from another through `POST /tokens` | yes | A leaked token can mint one, so a sign-out that left it would leave the leak a way back. |
| An assistant's, for the MCP door (`scopes: ["mcp"]`) | yes | It reaches everything but the auth material, and a full token can mint one. |
| An app's, from the authorization flow | yes | A full token can approve an app, `full` access included, so the same reason holds. The app asks to be approved again. |
| One an admin minted for a person without a sign-in (`person`) | when the admin who minted it signs out | Such a person signs out of nothing, and a leaked admin token could otherwise add one and keep a way back in through them. Another person's sign out leaves it. |

This browser or script is one of them: after a sign out everywhere every
client signs in again. This works whether or not the tokens have an expiry.

```http
POST /signout/everywhere
{"identity": "ada.example.com", "password": "…", "totpCode": "123456"}
→ 200 {"identity": "ada.example.com", "signedOut": 4}
```

It takes both current factors in the body and refuses a bearer token, like
the credential changes below: it is how a person takes the account back from
a leaked token, so a token is no evidence for it. A password change does the
same in the same request with `"signOutEverywhere": true` or whenever the
server limits token lifetime. The code is spent once and the response
includes `signedOut` in either case. Every open
stream of every ended token ends with an `auth` error as soon as the sign-out
commits, and an export or a blob's bytes going out stop between two writes.
Nothing a token set going before it mints afterwards: a token is minted
standing on the token that asked for it (`POST /tokens`) or approved it (an
app's code, exchanged after the approval), checked in the mint's own
transaction to still authenticate (not revoked, not expired, and its person
still one who may open the repository), so a mint whose request was
authenticated before the sign-out, or a code approved before it, is refused.

A sign out everywhere ends every token that exists when it commits. With a
password change it also ends every sign-in still in flight that proved the
old password: every door that proves the factors and then acts (a sign-in,
a credential change, a sign out everywhere, a repository's delete) acts under
the identity's row, the lock every change of the factors takes, and checks
there that they are still the ones it proved. A sign-in that proves the
factors as they stand is a new sign-in, whenever it completes: a sign out
everywhere that changes no factor does not stop it, because whoever can
prove the factors can sign in again a moment later. The console offers it under Settings, Signed in, and as an option of
the password change, and `substratectl logout --everywhere` runs it
([0272](decisions/0272-signing-out-everywhere-ends-every-token-the-person-holds-and-every-stream-ends-with-its-token.md)).

## What ends with a token

A token is read when a request starts. What happens when it ends while the
response is still going out depends on whether the server goes on reading
for that token once the answer has begun:

- **A stream** is a response the server keeps open to send what happens
  later: the watch, and an agent's event streams. It reads its token before
  its first byte, then at every batch and every heartbeat, and whenever the
  repository's changelog moves, and ends when the token is dead: an ordinary
  `401` before its first byte, a terminal `auth` frame or event after it. It
  reads the roles of the token's person with it. A change of them ends a
  watch with no terminal frame, so its client reconnects from its cursor
  onto the roles held now, and an agent stream `unavailable` (an ordinary
  `503` before its first event, an `error` event after it), which a client
  opens again rather than signing in. A read of the token or the roles that
  cannot be made (a database that did not answer) ends either `unavailable`,
  a watch with that terminal frame: no stream goes on under what it read
  before.
- **A long transfer** is a response with no bound on its size: the export
  and a blob's bytes. It reads its token before its headers and then between
  writes, at most once a second, and a dead token, a change of its person's
  roles, or a read of either that cannot be made cuts it, so that no client
  can take it for complete: the connection closes mid-body, which a client
  reads as an unexpected end, and an export's archive lacks its last entry,
  `snapshot.json`.
- **Every other response is answered from what was read when it started.**
  It is authorized then, and it completes: ending a token does not reach
  back into a request already being answered. A stream and a long transfer
  go on reading after their first byte (what happens later; a file, piece
  by piece), which is why they read their token again; nothing here does.

| Route | Class | What it answers from |
| --- | --- | --- |
| `GET /api/v1/records?watch=1`, `GET /api/v1/changes?watch=1` | stream | the changelog as it moves, until its client leaves, the server drains, or its token ends |
| `POST …/core/agent/{name}/chat`, `GET …/llm/thread/{id}/events` | stream | the turn's events as they come, as above; the thread's events with no turn running are one line |
| `GET /api/v1/export` | long transfer | the repository's directory, read file by file as it goes out |
| `GET /api/v1/blobs/{digest}` | long transfer | the blob's bytes, written piece by piece |
| `GET /api/v1/records` | answered from its start | one page, at most 500 records |
| `GET /api/v1/changes` (`from`, `before`, `first`, `runs`) | answered from its start | one page, at most 500 changes |
| `GET`, `PUT`, `PATCH`, `DELETE` on a record, `POST /api/v1/records` | answered from its start | one record |
| `PUT /api/v1/blobs`, `PUT /api/v1/blobs/{digest}` | answered from its start | the stored blob's description |
| `GET /api/v1/images` | answered from its start | one image, at most 8 MiB |
| `POST …/core/function/{name}/call` | answered from its start | the function's reply, one frame of at most 8 MiB |
| `POST …/core/agent/{name}/call` | answered from its start | one turn's result |
| `* /mcp` | answered from its start | one buffered answer; a tool's result at most 32 KiB |
| `GET /tokens`, `GET …/core/trigger/status`, `GET …/core/trigger/{id}/parked`, `GET /api/v1/sync/status`, `GET …/core/bundle/status`, `GET …/core/trait/{id}/implementors`, `GET /api/v1/units` | answered from its start | one list, unpaged, read whole when the request starts |
| `GET /api/v1/catalog`, `GET /api/v1/catalog/{id}`, `GET /api/v1/vocabulary/upgrade` | answered from its start | the catalog this server ships |
| Every other route that takes a token | answered from its start | one answer to one request: a write, a mint, an approval, an apply |

The routes that take no token (discovery, `/healthz`, `/metrics`, the
console's files, the webhooks, the sign-in and registration doors, the
authorization server's metadata and token exchange) are no token's to end.

## The credential, and the password-factor rule

The person's own auth material is their identity's: the password hash
(argon2id), and the TOTP seed with its replay counter while they have a
second factor, each sealed under a data key of the identity's own, which the
host credential key wraps as it wraps a repository's. **The material never
enters any repository**: no changelog, record or sealed row of a repository
holds it, and a change of it writes the identity row alone, so no
repository's history records one. `GET /identity` says whether the person has
a second factor. A repository registered before identities kept the sign-in
as its `core/credential` record; the boot gives that repository its identity
from it, with the same password and the same seed, and the repository's
first open purges the record. A backup of such a repository taken before
still holds the record's sealed rows
([what older backups keep](operations.md#a-rotated-or-deleted-secret-stays-in-older-backups)).

Three endpoints change auth material, and all three obey one rule:

```http
POST /password        # {"identity","password","totpCode","newPassword"} → 200
POST /totp/enroll     # {"identity","password","totpCode"} → 200 {totpSecret, otpauthUri}
POST /totp            # + {"newTotpSecret","newTotpCode"} → 200
```

Deleting a repository takes the same factors and the repository's name:

```http
POST /repository/delete  # {"identity","repository","password","totpCode"} → 204
```

It erases every record, token and file the repository holds, its archive
included, and frees its name for the next registration
([0236](decisions/0236-an-owner-may-delete-their-repository-and-the-name-is-freed.md)),
so it is an admin's: another person of the repository who proves their own
factors is answered `403 forbidden`, `not_permitted` ([roles](#roles)).
A person whose last repository it was goes with it, and their name is free
too. The console offers it under Settings, Danger zone.

**The password-factor rule: changing auth material requires the current
password, and the current TOTP code where the account has a second factor,
presented directly in the request body. A bearer token alone is refused —
`403 forbidden`, because the endpoint does not accept tokens at all.** A
request with the right password and no code, on an account that has a factor,
answers `401 totp_required`, as a login does.

When enrollment is optional, turning a factor on uses the same two
calls that replace one: `/totp/enroll` with the password and no code, then
`/totp` with the password, the candidate seed and one code from it. The
console's Settings offers it as **Turn on**. There is no call that turns a
factor off again; the operator's [reset](#losing-both-factors) issues a new
one.

This rule keeps a leaked token from taking the account: without it, a leaked
token could rotate the password and lock its owner out. It does not stop the
token from minting more tokens, an assistant's included, or approving an app,
so revoking the leaked token alone does not end the leak;
[signing out everywhere](#signing-out-everywhere) does, and it takes the
factors for the same reason. It is also why the console's Settings page sends
no bearer token at all on any of these changes.

The generic record API cannot touch either auth kind: the credential cannot be
put, patched, or deleted through REST or the CLI's record surface,
and a token can only be **deleted** there, which is exactly revocation. Both
stay readable and listable. Auth-path writes are made by the repository's
`system` [actor](api.md#actors).

TOTP is RFC 6238: SHA-1, six digits, a 30-second step, one step of skew either
way. Codes are one-time — the consumed step is compare-and-swapped under a row
lock, so two requests racing on one code cannot both win.

## Rate limits

Registration, login and the endpoints that check the person's credentials
share a limit of one attempt per five seconds for each (client IP, identity)
pair and for each identity across all addresses. A global bucket holds 32
attempts and refills over five seconds. The two registration requests,
`/register/enroll` and `/register`, each cost half an attempt. A refusal
is `429 rate_limited` with a `Retry-After`, and spends nothing. Failures
never lock an account. Requests that name other identities or come from other
addresses never refill a spent bucket early.

By default the client address is the transport peer. A server can
[trust specific proxies](operations.md#client-addresses-and-authentication-limits)
to supply it. An IPv6 client counts by its network, the /64, because one host
can use every address in it. Independently, `SUBSTRATE_AUTH_PEER_LIMITS=true`
adds two
continuously refilling buckets for each client address.

- Registration, login and credential checks share eight attempts across
  identities per five seconds, within the global allowance.
- Bearer authentication on the API, MCP and voice routes has 64 lookups
  per five seconds. A lookup reserves a slot before reaching the service
  and returns it immediately on success or a service error. An invalid
  token spends the slot. When the bucket is empty, even a valid token
  must wait for credit before the server can check it.

Clients sharing one address share these allowances. A distributed flood
can still drain the global bucket, so keep protections at the ingress.

Each password check runs argon2id at 64 MiB, even for an unknown identity.
The server runs at most one per two CPUs at once (between one and four)
and queues the rest to bound memory use.

Once authenticated, requests remain subject to
[`SUBSTRATE_REQUESTS_PER_PERSON`](operations.md#configuration).

## Actors are attribution, not authorization

Every write links an [actor record](api.md#actors), and it is worth restating
here what it is not: an actor is attribution, not authorization. The server
derives it from the token, never from the request: a full-access token
writes as the person, whichever client holds it, and an app's token as its
app, so there is nothing a request could name and nothing a name could
unlock. The write also links the token itself, which is how two sign-ins of
one person read apart. What the actor decides is provenance — which property
manager a write records, which rows a function's trigger excludes as its own,
and what the changelog says about who did this.

## The second factor can be switched off locally

`SUBSTRATE_INSECURE_DISABLE_TOTP` stops the substrate verifying codes at all:
login, registration and both credential changes take a repository and a password,
and a code sent anyway is ignored. It exists for a substrate on your own
machine that gets wiped daily — `compose.yaml` and every `mise run dev*` task
except `dev:totp` set it, and nothing else in the tree does. On a reachable
deployment it would make a leaked password the account, which is the whole
reason the second factor is there.

What does **not** change: the password is still required and still argon2id, the
[password-factor rule](#the-credential-and-the-password-factor-rule) still
refuses a bearer token as evidence for a credential change, and the rate
limits are untouched. A seed a registration brings is still sealed, so an
account that enrolled one keeps it for the day the flag comes off.

A deployment states, unauthenticated at
`GET /.well-known/substrate/server.json`, whether it verifies the second
factor:

```json
{ "registration": { "closed": false, "inviteRequired": false, "totpRequired": false, "totpEnrollmentRequired": false } }
```

The console and `substratectl` read it before they ask a person for anything,
so neither prompts for a code nothing will check; a client that cannot reach
discovery, or one talking to a substrate too old to answer, asks for a code as
before.

Putting the factor back is one restart. A user who **registered** while it
was off without bringing a seed has no second factor, exactly as if they had
skipped it, and signs in with the password alone until they turn one on in
Settings.

## Losing both factors

There is no self-serve recovery. A person who has lost their factors is reset
by the operator, on the box, with `substratectl user reset <name>`, which
seals a fresh password hash and seed on their identity and prints a fresh
enrollment. It writes no repository, so the server keeps running. The data
is untouched; the person gets new keys. Named by a repository nobody can sign
in to (one restored without its sign-in), it gives that repository a person:
the one its person's actor names, under the same id. Tokens from before
the reset can authenticate again unless TOTP is mandatory. A repository
whose actor names a person this server already holds has that person, whom the boot let in:
the reset is refused, names them, and makes no other.
[Running a substrate](operations.md#operator-recovery) covers it.

Next: [the changelog and watch](changelog.md), the one changelog every write
lands in.
