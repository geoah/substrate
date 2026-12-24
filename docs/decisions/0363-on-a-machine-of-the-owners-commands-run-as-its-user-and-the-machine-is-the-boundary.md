---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0363. On a machine of the owner's, commands run as its user and the machine is the boundary

## Context and Problem Statement

Commands of a draft run in a container without network
([0348](0348-a-sandbox-command-runs-in-a-copy-of-an-image-that-the-worker-prepared-for-its-repository.md)).
An owner may have a virtual machine for the purpose, where an agent should
install tools, start services and use the network as a person would. A
container inside that machine adds a wall between the agent and what the owner
set up there, and some machines cannot run one.

How do commands run where the machine itself is the sandbox, and what do they
share?

## Considered Options

- Commands run as the agent's own user, with that user's home, and each draft
  has a copy of the prepared checkout.
- Commands run as a second user, or in namespaces that hide the rest.
- Commands of all drafts run in one checkout.

## Decision Outcome

Chosen: the agent's own user, the real home and a checkout for each draft. A
second user needs root to set up, and namespaces are switched off on many
systems and stop `sudo` from working, while both would suggest a wall that a
user who may install packages can step over. One shared checkout would mix two
drafts' files.

- **The machine is the boundary, and we say so.** The network and everything of
  the user is within reach of a command, the agent's own files among them. The
  description of the tools, the documentation and the Console say this in plain
  words. Nothing here is called isolated.
- **One interface for every runtime.** A runtime makes a room from an image,
  runs a command in it, ends it and keeps a room as an image. What a draft, a
  check and a preparation are does not depend on it.
- **An image is a folder, and a room is a copy of it**, which shares its data
  where the file system can. A check still starts from a fresh copy.
- **All rooms run at one path.** The checkout of the command that runs is moved
  there, as Python environments and build caches hold the path that they were
  made at. So one command runs at a time in an environment, and a preparation
  and a command wait for each other.
- **The user's environment, never the agent's.** Commands get what the user's
  login shell gives, read again after a preparation. The worker's own scripts
  get none of the user's Git settings, which could hide a change.
- **Everything that a command started ends with the call.** Linux with systemd
  gives each command a scope with limits. Elsewhere the agent ends the sessions
  of its commands and every process with their mark.
- **Packages need the owner's leave.** They are installed with `sudo` if that
  asks for no password. Otherwise the preparation fails with the command to run,
  and never asks for a password.

### Consequences

- Good, because an agent can use a machine the way its owner does, and what it
  installs is there the next time.
- Good, because no root, no daemon and no container is needed.
- Bad, because a command can read whatever the user can and send it away. The
  owner has to choose the machine for that.
- Bad, because the home is shared: a check can pass thanks to a tool that
  another draft installed, and one draft can break another's tools.
- Bad, because without systemd there is no limit to the memory, and a process
  that takes pains to hide can outlive its call.
- Bad, because drafts wait for a preparation, once a day while the base branch
  moves.

### Confirmation

`cmd/substrate-sandbox/rooms_host_test.go`, among them
`TestHostSandboxWorksOnADraft`, `TestHostCommandLeavesNothingRunning`,
`TestHostCommandLimits`, `TestHostSandboxAfterARestart` and
`TestLoginEnvironment`.

## More Information

What a machine needs: [Work directly on the
machine](../machines.md#work-directly-on-the-machine). Revisit when a runtime
can give commands a wall of their own on such a machine and still let them
install what they need.
