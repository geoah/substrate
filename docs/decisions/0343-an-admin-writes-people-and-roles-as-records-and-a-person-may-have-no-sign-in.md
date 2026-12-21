---
status: accepted
date: 2026-12-21
decision-makers: George Antoniadis
---

# 0343. An admin writes people and roles as records, and a person may have no sign-in

## Context and Problem Statement

A person is a `core/actor` record of type `person` holding `roles`, and a
role is a `core/role` record
([0275](0275-what-a-person-may-do-is-the-roles-they-hold-and-nothing-is-called-owner.md)),
but at 1.0 only the engine and the operator wrote either. A role whose rules
hold to some records
([0342](0342-a-roles-rule-may-hold-to-the-records-a-where-matches.md)) is of
no use until an admin can write it and give it to someone. And the person
who should hold it, a guest who reads one library's books and keeps lists
of their own, often has no sign-in on the server and needs none: every
person signs in as an identity
([0274](0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md)).

## Considered Options

- The record surface: an admin puts, patches and deletes `core/role` and
  person `core/actor` records like any record, through one engine door that
  keeps every rule the operator's door keeps.
- Routes of their own for people and roles beside the records.
- A person without a sign-in as an identity row with no factors.
- A person without a sign-in as an actor naming an id minted in the
  repository, which no table of identities holds.

## Decision Outcome

Chosen: the record surface, and a person without a sign-in as an actor
naming an id minted in the repository, because people and roles already are
records, and a second surface for them would be a second model of who may
do what; and because everything that holds a person (their actor's key,
their tokens, their roles, `$me`) is keyed by the id their actor names,
while an identity row would put a server-wide name and a sign-in that does
not exist beside someone who belongs to one repository.

- **The door.** A person's put, patch or delete of either kind goes to one
  engine door, which reads in the write's transaction that they hold
  `admin`; every other hand stays refused as before, an assistant or an
  app acting with an admin's hand among them. It writes as that person, so
  the history says who did it.
- **Roles.** The three that ship stay the engine's; a role a live person
  holds is not deleted; its wheres are checked as 0342 says.
- **People.** Created with `type: person`, `roles`, and `name`, and with
  `identity` naming someone's sign-in (its name or id) or naming none. The
  actor's id is derived from the person, as every person actor's is, so a
  request names none. Roles must exist; a person is added once.
- **Changes.** `name` and `roles` are patched; `disabled: true` takes a
  person out. The last admin keeps the role, the first person is not taken
  out, nothing puts a person back, and no actor is deleted. A person with a
  sign-in leaves the index before their actor is disabled, and only after
  the request has been read to be an admin's, so nobody else can shut a
  person out for a moment.
- **A person without a sign-in.** Their `identity` is `prs-` and 128 random
  bits, which no sign-in, index or reset takes for an identity. Their token
  authenticates while their live actor names it. An admin's full token
  mints it (`POST /tokens` with `person`, the actor's id), never an app's,
  and only for such a person; a person with a sign-in mints their own. The
  token records the admin who minted it (`mintedBy`), and so does every
  token minted standing on it, by the person or by an app they approve: that
  admin's sign out everywhere ends them all; another person's leaves them. Taking the person out
  revokes their tokens in the same write. A server that requires a second
  factor adds and mints for nobody without a sign-in.

### Consequences

- Good, because adding a guest is one record and minting their token one
  call, and the same role serves every guest.
- Good, because the operator's door and the admin's keep the same rules, so
  either can add a person the other later changes.
- Good, because a leaked admin token cannot leave a way back in through a
  person it added: the admin's sign out everywhere ends that token too.
- Bad, because a person without a sign-in has no way to recover a lost
  token but an admin minting another, and no way to sign in elsewhere.
- Bad, because `GET /identity` and the release notes read an identity row,
  so they answer `404` to such a person's token.
- Bad, because an addition carries no retry key: a person without a
  sign-in added twice by a retried request is two people.

### Confirmation

`TestAnAdminAddsAPersonWithoutASignInAndHoldsThemToARole` and
`TestAnAdminAddsAPersonWhoSignsInAndTakesThemOut` (internal/api);
`TestEveryActorTypeAgainstEveryControlKind` (internal/engine), whose admin
row now writes actors and roles; and `TestActorRecordsRefuseEveryRequestWrite`
(internal/engine), which holds an actor's type and id against an admin.

## More Information

Amends [0274](0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md):
a person is in a repository while a live person actor names them, and that
actor may name an id no identity holds. Amends
[0275](0275-what-a-person-may-do-is-the-roles-they-hold-and-nothing-is-called-owner.md),
whose plan left adding people and changing roles to the clients after 1.0,
and [0270](0270-every-hand-that-writes-is-an-actor-record.md), whose actors
the engine alone wrote. Reopen trigger: a person without a sign-in who
needs to sign in, which `user reset` could give them under the same id.
