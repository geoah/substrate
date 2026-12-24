---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0362. A server describes an environment, and the agent on a machine makes it

## Context and Problem Statement

A sandbox for a repository was set up by hand: a catalog file on the worker's
machine, an image that somebody built, a mirror, a bearer, and a restart after
each change. An owner who wanted another repository or one more package had to
sign in to the machine. The Console could only register what was there.

Who says what a machine has, and who makes it?

## Considered Options

- The server sends a description, and an agent on the machine makes the
  environment from it.
- The server makes everything itself, with commands over SSH or through a
  remote Docker daemon.
- The catalog file stays, and the server writes it and restarts the worker.

## Decision Outcome

Chosen: a description and an agent, because a preparation takes minutes, drafts
live for days, and both have to go on while the server is away. Steps over SSH
stop halfway when the connection does. A catalog that is written from outside
still needs an image and a restart, which ends every command of every
repository.

- **The description is the whole truth.** It is the same as a hash of its
  content, so sending it again changes nothing and the server may do so
  whenever it connects. The agent decides what a change calls for.
- **The agent is the worker.** An environment offers the tools that a
  configured repository offers, from the same code. The program without
  arguments does what it did.
- **The channel is the credential.** The agent listens on a socket that only
  its user can open, or on a connection that it opened itself. Its routes know
  no users and no tokens.
- **A draft stands on the repository, the base branch and the directory.** All
  else can change under it. A change of these three is refused while drafts are
  open, and says how many. After another check, or other tools to run it with, a
  draft that passed has to pass again.
- **Every environment is prepared**, also one without a setup command. So there
  is one way in which commands run, and no image needs to know about drafts.
- **With Docker, system packages go into an image of their own**, named by its
  content. They need root, which neither the setup command nor any other command gets.
  Two environments with the same packages share it.
- **Settings are on disk, values are not.** The agent writes down which
  variables an environment has. After a restart it offers the last preparation
  and waits for the server before it makes another.
- **One preparation at a time, and nothing else waits for it.** Two of them
  would share the machine's memory and network. Commands, changes and removals
  of the other environments go on, as a setup may take hours.
- **A failure is a state with a reason for the owner**, not an error that the
  server has to interpret. The agent tries again, more and more rarely.

### Consequences

- Good, because a repository, a package or a limit is a setting, and nobody
  signs in to a machine for it.
- Good, because a machine keeps working while the server restarts.
- Bad, because the server can make a machine run any command as the agent's
  user. Whoever controls the server controls that user, and with Docker on
  Linux in effect the machine. Without Docker the same holds for every command
  ([0363](0363-on-a-machine-of-the-owners-commands-run-as-its-user-and-the-machine-is-the-boundary.md)).
- Bad, because the first preparation downloads an image and packages, which
  takes minutes and some gigabytes.
- Bad, because package names differ between distributions, and the agent only
  finds out by trying.
- Bad, because server and agent have a protocol between them. An agent refuses
  a setting that it does not know, so it has to be updated first.

### Confirmation

`cmd/substrate-sandbox/agent_test.go`: `TestAgentEnvironmentLife` makes an
environment, uses it, restarts the agent under a running command, changes the
setup under a draft and removes everything. `TestAgentHostEnvironmentLife` does
the same without Docker, `TestAgentChangesTheRuntime` goes from one to the other
under a draft, and `TestAgentDocker` does the first on
a real Docker daemon where it is asked to. Others hold the refusals, the
reasons and that no value of a variable reaches a file.

## More Information

[Machines and their agent](../machines.md) and
[the protocol](../../internal/machine/protocol.go). Builds on
[0348](0348-a-sandbox-command-runs-in-a-copy-of-an-image-that-the-worker-prepared-for-its-repository.md),
whose preparation this uses unchanged. Revisit when one agent has to serve
more than one server.
