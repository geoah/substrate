---
status: accepted
date: 2026-12-21
decision-makers: George Antoniadis
---

# 0342. A role's rule may hold to the records a where matches

## Context and Problem Statement

A role's rule reaches whole kinds
([0275](0275-what-a-person-may-do-is-the-roles-they-hold-and-nothing-is-called-owner.md)).
That cannot express a guest who reads and edits the books of one library and
keeps lists of their own beside other people's in the same kind: either
everyone's lists are theirs or none are. 0275 put "write only the records you
created" under Later. People, agents and functions are all actors, so the
shape chosen here should be one the agents' grants can take later.

## Considered Options

- A `where` on a rule: the list filter's grammar, narrowed to what a write
  can be checked against and a read narrowed by before it pages.
- Permissions on the person's actor rather than on roles.
- A list of people on each record, which 0275 rejected.
- A separate permission kind of rules of actions over filters.

## Decision Outcome

Chosen: a `where` on a rule, because roles already hold rules of verbs over
kinds, are read on every request, and are guarded by the fixed check on who
may do what; a where narrows a rule without a second home for permissions.

- **The grammar.** `ids`, and per property `eq` or `in`; every condition at
  once; rules still only add. A value is a string. `$me` is the person the
  request acts for, on a reference to the actor kind. Every word beginning
  with `$` is a variable and any other one is refused, so a later variable,
  the person a delegation acts for, is never read as a value.
- **Where it holds.** A rule with a where reaches nothing whole, so every
  door that acts on a kind whole refuses what only such a rule allows. The
  person's view gates the kind row by row, as it gates the rows an agent verb
  reaches: a get, a list of the kind alone narrowed before it pages, and the
  feed. A put, a patch and a delete are held by the engine on the merged row,
  as it was and as it becomes, inside the write's transaction; a record the
  where does not reach is answered as missing before any other check of the
  write (a version, a state, a tombstone, a purge's holds) can say it is
  there.
- **Checked when written.** Its kinds are named exactly, never a glob, a
  trait or a control kind; its properties are declared on each, one string,
  enum or reference each; `$me` only on a reference to the actor kind. A
  stored where the engine cannot read drops its rule, never widens it.
- **Who writes a role** is an admin, through the record surface, and the
  operator, by `PutRole`
  ([0343](0343-an-admin-writes-people-and-roles-as-records-and-a-person-may-have-no-sign-in.md)).

### Consequences

- Good, because a guest who may write only their own lists, or one
  library's books, is one role, and the same role serves every such guest.
- Good, because a door that does not know a where refuses the kind, so a
  door added later is closed until it learns one.
- Bad, because a search, a window, an aggregate, the history and the list
  of every kind refuse or leave out a kind reached only through a where,
  and so does a function or an agent whose reach covers the kind.
- Bad, because a binary from before this change reads a rule with a where
  as the rule without it, reaching its kinds whole. Rolling back past it
  means taking such rules out first.
- Bad, because a value is a string, so a rule cannot hold to a number or a
  boolean until the declaration can hold one beside a string.

### Confirmation

`TestAGuestReachesOnlyTheRecordsTheirWhereMatches` and
`TestARoleWhoseWhereItsKindsCannotAnswerIsRefused` (internal/api), and the
where tests of internal/scope.

## More Information

Amends [0275](0275-what-a-person-may-do-is-the-roles-they-hold-and-nothing-is-called-owner.md),
whose plan put "write only the records you created" under Later. Who
writes such a role, and the person without a sign-in who holds it, are
[0343](0343-an-admin-writes-people-and-roles-as-records-and-a-person-may-have-no-sign-in.md).
