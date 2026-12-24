---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0366. In Agent Substrate, a prepared image becomes a template and each draft an actor

## Context and Problem Statement

A sandbox runs its commands in a copy of an image that the worker prepared for
the repository
([0348](0348-a-sandbox-command-runs-in-a-copy-of-an-image-that-the-worker-prepared-for-its-repository.md)),
in Docker or on the machine itself
([0363](0363-on-a-machine-of-the-owners-commands-run-as-its-user-and-the-machine-is-the-boundary.md)).
Agent Substrate was there before both, for a template that somebody builds and
registers by hand and that gets the sources alone. So a draft there had none of
the repository's tools.

How do the commands of a whole, prepared repository run in Agent Substrate?

## Considered Options

- The preparation runs in Docker on the machine, and its result becomes an actor
  template.
- The preparation runs in an actor, and drafts start from its snapshot.
- One template for all repositories, and each draft installs what it needs.

## Decision Outcome

Chosen: Docker prepares and a template follows. Agent Substrate 1.0 starts
actors of a template only from the template's own snapshot, so what one actor
installed cannot become the start of another. Installing for every draft would
take minutes and need the network each time.

- **It is a third runtime behind the same interface.** Drafts, checks,
  background runs and publication do not know where a command runs. A draft has
  an actor, and a check gets a new one.
- **Files are kept between two commands, and memory is not.** The template asks
  for snapshots of the file system alone. So no process goes on, and no
  variable's value can get into a snapshot.
- **The guest is the worker's own program**, copied into the image. The two
  speak one protocol without a version to negotiate, and an image of another
  version is prepared anew.
- **A command outlives its connection.** The cluster's proxy ends every
  connection after some minutes. The worker therefore starts a command with one
  request and reads its output with others, from the last piece it has.
- **A command's environment travels in the body of that request**, and is in no
  template, actor, argument or log.
- **The machine makes the connections of a command with network.** The guest
  offers a proxy, and the machine connects for it to public addresses only, and
  not to its own. No
  egress policy is created: those go by name, and one for every name opened the
  cluster's own services in our test.
- **The guest ends commands before the memory is gone.** Agent Substrate ends the
  whole actor at its limit, and with it the draft's build output.
- **An actor that does not start now is kept.** It holds what the draft built.
  Only one that is gone, ended by itself or cannot be brought to rest is
  replaced.
- **The worker removes only what carries its own name** in the atespace and in the
  registry. Each machine has an atespace of its own.
- **The agent of a machine finds the cluster by itself**: the current kubeconfig
  context, an atespace that it makes, the registry that the cluster names, and a
  size that fits a worker. The owner chooses the runtime and can name the rest.

The older mode with a template made by hand stays as it is.

### Consequences

- Good, because a draft in Agent Substrate has the same tools, caches and
  history as one in Docker, and takes no memory between two commands.
- Good, because the cluster needs no change and grants no network.
- Bad, because an image is stored in the registry and in the cluster, and old
  layers stay until the registry collects its garbage.
- Bad, because a command with network has only HTTP and HTTPS, and only in
  programs that know a proxy.
- Bad, because Git and builds with many files are slower in gVisor.
- Bad, because the machine needs Docker and the cluster's processor
  architecture.

### Confirmation

`cmd/substrate-sandbox/rooms_actor_test.go` with a stand-in for the cluster, and
`TestActorSandboxCluster` against a real one.

## More Information

What a machine needs: [Work in Agent
Substrate](../machines.md#work-in-agent-substrate). Revisit when Agent Substrate
can start an actor from another actor's snapshot, or allow the public internet
alone.
