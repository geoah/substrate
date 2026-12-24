---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0367. The agent of a machine comes from its server

## Context and Problem Statement

An owner has a plain Linux machine and wants agents to work on it. The program
that does that has to get there, in a version that the server speaks with, and
it has to come back after a restart. Where does it come from, and who installs
it?

## Considered Options

- The server's image has the program, and the server hands it out with a script.
- The machine downloads it from the project's releases.
- Packages for each distribution.
- An image that runs the agent in a container.

## Decision Outcome

Chosen: the server hands it out. The program then always fits the server, also
one that runs a commit between two releases, and the machine needs no second
place to download from. The same files serve the installation over SSH.

**In the image.** Every server image has the program for Linux on x86-64 and
ARM64, whatever its own architecture. That adds about 27 MB, and about 10 MB to
a download. A server without these files works, and says which one it lacks.

**The routes** `/agent/install.sh` and `/agent/<system>/substrate-sandbox` take
no credential. They hold what everybody can build from this repository.

**The script names the configured address of the server and no other.** Whoever
makes a request chooses its `Host`, and a cache may keep the answer for others.
A machine runs what the script says and sends its token there. So without
`SUBSTRATE_PUBLIC_URL` the script only says that this is missing.

**The script holds the hashes of the programs.** They come over the same
connection as the program, so they show a damaged download or a server that was
updated in between, and not a server that lies. HTTPS vouches for the server.

**An ordinary user or root.** As an ordinary user it installs a service of that
user with lingering, and needs no right that the user lacks. As root it makes a
user for the agent. The agent never runs as root, and there it cannot change
its own program or service.

**An agent stays with its machine in the Console.** A server leaves
environments that it does not know where they are, but nobody can reach their
drafts any more, and a copy of a server changes those that both know. So once an
agent holds environments, the script refuses the token of another machine and the address of another server,
and offers a second agent beside the first. Before that a wrong token does not
block the right one. A token for the same machine at another address is either
this server after a move or a copy of it. Only the owner can tell, so the script
asks, or takes `--moved`.

**An update that fails takes nothing away.** The older program stays until the
new one is up, and comes back if it does not stay up. A file notes that the
agent has to start anew, so a run that was cut off is finished by the next one.

### Consequences

- Good, because one command is all there is to do, also for an update.
- Good, because a machine needs no registry and no account for it.
- Bad, because every deployment downloads two programs that it may never hand
  out.
- Bad, because `curl | sh` runs what the server says. The owner trusts it with
  commands on that machine anyway.
- Bad, because an update by the script ends running commands. The server's own
  over SSH waits for them.

### Confirmation

`TestTheInstallScriptNamesOnlyTheConfiguredAddress`,
`TestTheScriptInstallsUpdatesAndRemovesTheAgent`,
`TestTheScriptAsRootGivesTheAgentAUser` and
`TestTheScriptSaysWhyItInstallsNothing` in `internal/api`, and
`TestReleaseImageHasTheAgentForEveryMachine` in `internal/build`. The smoke test
of the image downloads both programs and compares their hashes.

## More Information

[0364](0364-a-machine-is-reached-over-one-http-2-connection-on-a-websocket-or-ssh.md)
has the connection. [Machines](../machines.md) is the owner's guide.
