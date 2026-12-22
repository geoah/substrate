---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
---

# 0348. A sandbox command runs in a copy of an image that the worker prepared for its repository

## Context and Problem Statement

A command over a draft saw a read-only checkout without Git, in an image that
somebody had built by hand. It could compile and test one package. It could
not run a formatter or a generator, whose output was lost, nor a linter that
compares with the base, nor a test that needs a database. So an agent
published changes that failed CI for reasons it could have seen, and each
round of CI took it longer than the change.

How does a draft get what a contributor's checkout has, without giving the
agent's code network access or the worker's files?

## Considered Options

- The worker prepares an image from the base branch, and each draft gets a
  container made from it.
- Images built and pinned by hand, one per repository, with everything in them.
- Commands with network access, which install what they need.
- One long-lived container per repository, shared by its drafts.

## Decision Outcome

Chosen: an image that the worker prepares, because what a repository needs
changes with its lock files and nobody rebuilds an image by hand for each. A
command with network could send out what it reads, and the offline rule is what
makes it reasonable to run an agent's code at all. A shared container lets one
draft's leftovers pass another draft's tests.

- **Network and drafts never meet.** The prepare command has network and sees
  the base branch alone, which somebody reviewed. A draft's commands have no
  network. The profile that names the command belongs to the operator, and no
  file of a draft can change it.
- **An ordinary checkout.** `HEAD` is the base, the draft is staged and the
  history is there as far as the mirror has it. This is where a contributor
  stands before a commit, so the repository's own checks work unchanged.
- **Nothing of the host.** The draft goes into the container as a Git pack
  over its standard input, and changes come out the same way. The worker
  parses that output and applies its rules for edits to it. A container never
  mounts the mirror, whose objects other drafts share.
- **A command edits only if asked.** `keep: true` takes the files that it
  changed into the draft, all or none. Without it they are named, and gone
  before the next command. This is an edit of a private draft, so it asks for
  no approval beyond the command's own.
- **A check starts from the image**, never from the draft's container. What an
  earlier command left cannot make it pass.
- **The image may be older than the base.** A new one is made when an input
  changes, and once a day while the branch moves. A draft whose image is
  missing gets the newest there is, and each answer says so.
- **Docker keeps the state.** The images and containers carry labels, and the
  worker reads them back after a restart.
- **The preparation is no part of a draft's identity.** A changed prepare
  command leaves open drafts and their publications reachable.

### Consequences

- Good, because an agent can run what CI runs before it publishes.
- Good, because build output stays with a draft from one command to the next.
- Bad, because a draft that adds a dependency cannot fetch it. The base branch
  or the operator has to bring it in first.
- Bad, because the prepare command runs the base branch's code with network. A
  bad dependency on that branch runs here too, as it does in CI, but holds no
  credential.
- Bad, because images of several gigabytes are made on the worker's disk. It
  keeps two per repository and refuses to work when space runs out.
- Bad, because an excluded folder is absent. A command that needs it fails
  with Git's own words about a missing object, and a draft cannot change what
  is in it.
- Bad, because the container is looser than the read-only one before it. A
  command can write everywhere in it, and Docker's system call filter lets a
  process trace others of its own user, which tests of process sandboxes do. It
  still has no network, no root and no capability.
- Bad, because the Agent Substrate runtime has none of this yet.

### Confirmation

`cmd/substrate-sandbox/guest_test.go` and `prepared_test.go`, among them
`TestPreparedCommandSeesAnOrdinaryCheckout`,
`TestPreparedCommandKeepsNothingOutsideTheGrant`,
`TestPreparedCheckStartsFresh`, `TestPreparationRunsApart` and
`TestPreparationIsNoPartOfADraft`. `TestPreparedSandboxDocker` shows the same
on a real Docker daemon, and runs only where an image is named.

## More Information

Set up and limits: [Prepare a sandbox with a repository's
tools](../agent-sandbox.md#prepare-a-sandbox-with-a-repositorys-tools).
Revisit when a runtime can take a snapshot of a prepared machine and hand each
draft a copy: it would replace the image and keep a database running.
