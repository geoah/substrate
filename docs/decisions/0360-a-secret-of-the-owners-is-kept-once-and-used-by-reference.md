---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0360. A secret of the owner's is kept once and used by reference

## Context and Problem Statement

Every record that needs a credential holds its own copy: a connection its
token, a model provider its key, an environment its checkout token, a package
its settings. Nobody can say where one key is used, and replacing it means
finding every copy. New places that need a value, such as an environment's
variables, would each add another.

How does the owner keep a value once, without giving installed code a way to
it?

## Considered Options

- A `core/secret` of the owner's, and a reference beside each secret property.
- A kind of its own for the owner's secrets.
- A reference written into the secret property itself, as a special value.
- Copies kept in step by the server.

## Decision Outcome

Chosen: the first. A `core/secret` whose id is one name belongs to no package,
which the id already says for a package's settings
([0076](0076-a-bundle-ships-its-settings-as-core-setting-and-secret-records.md)).
Beside a secret property `X` stands `XFrom`, a reference pinned at
`core/secret`. Where it is set, the value is the secret's, and `X` is empty. One
function in the engine opens either, so a new place that needs a value declares
the reference and calls it.

**A reference is a decision about where a value is sent.** So only a person's
own hand sets or changes one, and the same holds for the secret itself.
Installed code that could write a reference would point a connection of its own
at the owner's key and receive it. An accepted change request counts as whoever
proposed it: a card that asks for a reference reads like any other edit, and
that is the wrong place to give a key away. A write that says the stored
reference again is no choice and passes. A trigger names the secret that signs
its webhook as text, and the same rule holds there.

**The choice is stored, not only checked.** A package declares what its stored
values mean, so it can write a secret's path as plain text today and declare
the property a reference tomorrow. No write of a reference happens then, and a
check at the write sees nothing. So the property's
[mark](0284-a-propertys-mark-stores-whether-sync-may-replace-it-apart-from-where-its-value-came-from.md)
keeps the secret that a person chose (`derivedFrom`, beside the person in
`setBy`), and in a package's kind a reference opens nothing unless its mark
names it. The mark moves with the value through a rename, a compaction, a
rebuild and a pin. The substrate's own kinds need no such check, because no
package declares them. A property of theirs that held text and becomes a
reference to a secret would.

These are the ways by which a stored value could become a reference without a
write that names it, and what stops each:

| Way | What stops it |
| --- | --- |
| Text, `json` or a nested field declared a reference while live records hold it | The narrowing is refused |
| The same while only a deleted record holds it, under the old name or a new one, and the record is put back by anybody | The record comes back without the reference |
| The put that brings it back names what it held | That is a choice, and refused unless a person makes it |
| A split brings a merged record back as it was stored | The mark names no secret, so nothing opens |
| A property that was dropped and is declared again | The same, by the restore or by the mark |
| A reference to any record that is pinned at `core/secret` later | The mark names no secret, since none was read through it |
| A default | No reference declares one |
| A mapping | Its write is the engine's and chooses nothing |
| A record moved to another kind, or an import | The mark is carried as it stands |
| A file applied with `--as` or `--as-mine`, in the owner's own name | `substratectl` refuses it |

**The value is read at use and never copied.** A replaced value is in force at
the next call, and nothing has to be told. What an approval, a grant or an open
conversation is bound to is which secret was chosen, not what it holds.

**One step.** A package's secret may refer to the owner's, and the owner's may
not refer on. A record may refer only to a secret of the owner's: a package's
belongs to that package.

**Nothing falls back.** A record that names a secret without a value is an
error that names the secret. Using the operator's key instead would hide it.

**A secret in use is not deleted.** The refusal lists what uses it, which is
also the answer to where a key is used.

`POST /api/v1/secrets/move` turns a stored value into a secret inside one
transaction. Consent given to a connection stands, because the credential and
its destination are the same.

A kind of its own would have needed the same sealing, export and guards again,
and a second name for one thing. A special value inside the property hides the
reference from the index of references, so neither the check for use nor a
rebuild would see it. Copies would leave the question of where a key is.

### Consequences

- Good, because one write replaces a value everywhere.
- Good, because records of old installations stay as they are.
- Bad, because an agent cannot set up a connection with a saved secret. It can
  prepare the connection, and the owner chooses the secret.
- Bad, because a deleted record that comes back needs its secret chosen again.
- Bad, because moving a checkout token ends the open conversations of its
  environment, and moving the token of a sandbox connection parts them from
  their drafts, as replacing one does.
- Bad, because a server from before this decision reads no reference. A value
  moved into a secret is missing there until it is typed again, and the
  reference wins over it afterwards.
- Moving many values is one call for each.

### Confirmation

`savedsecrets_internal_db_test.go` and `savedsecrets_db_test.go` in the engine
try every hand at every reference, use each kind of record with a secret and
again after its value is replaced, and search the records, the history, the log
and an export for the material. They also walk the text, the restore, the split,
the later pin, the default and the mapping of the table above, and the CLI's
tests walk the file.
