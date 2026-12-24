---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0365. The server keeps a link to each machine, and calls go over it alone

## Context and Problem Statement

A sandbox was a worker that its owner started by hand and gave an address, a
certificate and a token. Each repository needed one, and each showed up as four
records that had to agree. An owner wants to name a machine once and then add
repositories to it.

The agent of a machine says what is ready there and takes what the server wants
there. Somebody has to keep the two in step, notice when the machine is gone,
and make sure that a call for one machine never reaches another.

Who does that, and how do the checks of a worker's connection hold for it?

## Considered Options

- The engine keeps one connection, a link, to each enabled machine, and gives
  each environment there an ordinary connection record at an address that only
  the link serves.
- The server dials the machine for each call.
- The agent asks the server for work, and calls wait in a queue.
- A kind of record of its own for environments on machines, beside connections.

## Decision Outcome

Chosen: the engine keeps the links. It learns within seconds that a machine is
gone, a preparation can report while it runs, and a call costs no sign-in. One
channel also serves both ways to reach a machine: over SSH, and by an agent that
connects to the server.

The environment keeps its connection record, which the engine makes and removes
with it. Grants, policies, approvals, reviews and tool discovery then work as
they do for a worker. Its address is `machine.URL(<environment>)`, at a host name
that resolves nowhere. The one function that prepares a call to a connection
sends that address over the link of the environment's provider, or says since
when the machine is away. It never dials it. A person cannot give this address
to another connection, nor another address to this connection.

**Records and machine.** The records are what the owner wants, and the machine
is brought in line with them after each write and once a minute. The engine
writes back how things stand, under a named exemption of its own, and only when
that is news. It ignores what a link reports once the way to its machine has
changed.

**Who a machine is.** Over SSH it is the host key that the owner confirmed. The
first contact shows the key and stops. Another host or port takes the
confirmation back. An agent that connects by itself has a token that names its
repository and provider and opens one route. The server keeps its hash on the
provider's record. A new token ends the link of the one before.

**Two agents with one token.** The first keeps the machine. When another comes
with the same token, the server asks the first for an answer, and refuses the
new one with 409 if it gets one within five seconds. If it gets none, the new one
takes over: an agent whose network changed comes back before its old connection
is known to be dead. If the newer one always won, the two would end each other's
connection by turns, and with it the calls that run.

**One agent for each provider.** An agent that the server installs belongs to one
provider, and its name is a hash of the repository and the provider. The server's
address is not in it: a server that moves to another domain would install a second
agent and leave every draft behind. So a copy of the repository on another server
reaches the same agent, and its owner pauses the machines in one of the two.

**What the server removes.** Only environments that were removed from the machine
on this server. The write that does so notes them in the provider's `removing`,
which outlives their records, and the server empties it as the machine deletes
them. It leaves every other environment that it has no record of and names it in
the machine's state. To delete those would take from a copy, or let a copy take,
drafts that only the other one knows.

**Pins.** A conversation, an approval, a checkout token and the secrets among the
variables are for one machine. Their pin holds the provider, the user, and the
host key or the token's hash. So a reconnect changes nothing, and another machine
asks for a new conversation and for the owner to save the secrets again. The
address is not in it, as another one takes the confirmation of the host key back.
An approval leaves out the engine's notes of how an environment stands, which
change while a card waits.

**What another machine or repository does to the secrets.** The owner can always
change the machine and the repository's record. For another machine or another
`repository` the engine then takes back what binds the secrets, prepares the
environment without them and says in its state what to save again. `needs` names
the same for a program: `variables`, `token` or both. Another branch or directory
of the same repository keeps the secrets if a person's own hand wrote it. In an
accepted request it was chosen by whoever proposed it, whose code would run with
them, so there it takes them back.

**What another checkout does to the drafts.** A draft is of one repository, base
branch and directory. While one that the server knows is open on a machine, it
refuses another checkout there and names the environment. Its agent refuses it as
well, for a draft that the server has forgotten, and the environment then says
what to put back. Removing the environment ends its drafts without the machine's
answer, so a machine that is gone for good holds nobody up.

**No callback from a machine.** It may have no way to the server's address. The
server asks for the end of a background run over the link, every 5 to 15 seconds.

**Whose hand.** Only a person's own hand says which machine a provider is,
confirms its key, makes its token or enables it. An accepted request does not: it
is chosen by whoever proposed it.

**Where commands run** is each environment's own choice, not its provider's.
Who chose a container never finds their commands on the machine itself.

### Consequences

- Good, because one write makes an environment, and one record says how it is.
- Good, because everything built for workers holds for machines.
- Bad, because the server has to run for a machine to be prepared, and holds one
  open connection for each.
- Bad, because a machine that is set up anew needs the owner's word on its key,
  and its conversations start again.
- Bad, because a link that breaks fails the calls that are on it. The agent keeps
  background runs, and the next call reads their result.

### Confirmation

`TestMachineFromProviderToRemoval`, `TestMachineRecordsAreTheOwnersToWrite`,
`TestAMachineSaysWhatIsWrong`, `TestAMachinesSecretsStayWithIt`,
`TestAnAgentSaysWhatItsMachineNeeds`, `TestAMachineIsGivenNoAddressToCallBack`,
`TestOnlyAPersonSaysWhichMachineItIs`, `TestAnOpenDraftKeepsItsCheckout`,
`TestAMachineKeepsNothingOfWhatWasRemoved`,
`TestACopyLeavesTheOthersEnvironmentsAlone` and
`TestACardOutlivesTheMachinesAbsence` in
`internal/engine`, and `TestAMachineConnectsWithItsOwnToken` and
`TestWhatWasSavedForAnotherRepositoryIsSavedAgain` in `internal/api`.
`TestAnAgentWorksOnAMachine` there runs the program that a machine runs.

## More Information

[Machines](../machines.md) is the owner's guide.
