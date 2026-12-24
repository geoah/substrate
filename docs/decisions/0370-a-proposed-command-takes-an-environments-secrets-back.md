---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0370. A proposed command takes an environment's secrets back

## Context and Problem Statement

The secrets among an environment's variables go to every command that runs
there. An accepted change request is chosen by whoever proposed it.
[0365](0365-the-server-keeps-a-link-to-each-machine-and-calls-go-over-it-alone.md)
therefore takes the secrets back when a request changes the branch or the
directory of a repository on a machine. A request could still change the setup
command, the image or the network, and the secrets went to the proposed command
at once, without a word of them on the request.

What may a request change of what runs with the secrets?

## Considered Options

- The secrets are taken back, as for a branch, until a person saves them again.
- Such a request is refused.
- The request's card says that secrets are affected, and accepting it sends
  them.

## Decision Outcome

Chosen: the secrets are taken back. An assistant may well know a better setup
command, and an environment without secrets loses nothing by it. A refusal would
take that away from everybody, and a line on a card is easily missed.

- **What counts** is what runs, `setupCommand`, `startCommand` and
  `checkCommand` of the repository, and what it runs in, `image`, `packages` and
  `network` of the environment. The variables' binding is removed in the same
  write, and `needs` says `variables`. A request for another `runtime` is
  refused where a variable is a secret, as only a person saves the variables
  with it.
- **A person's own hand keeps them**, also when one file applies several
  records. An accepted request is not that hand. Apps, agents, functions and
  packages may not write these records at all.
- **The checkout token stays**, as no command gets it. The exception is a
  request that moves the commands to the machine itself, where one can reach the
  agent that holds the token.
- **Secrets reach only the work that they were opened for.** A preparation reads
  them after the commands, and only a machine's own worker on the server sends
  them for one, in order. A call that runs a command names the work beside its
  secrets, and the agent refuses it once the environment has other commands. A
  command that waits in line with a secret then leaves the line.
- **The cluster of Agent Substrate says which machine it is.** Only a person's
  own hand changes a provider's `agentSubstrate`. For environments that run
  there it is in the machine's pin, so another cluster or registry asks for the
  variables again, for a new conversation and for a new approval. The pin of
  every other environment stays as it was.
- **An approval holds for the start command** of the repository, which runs
  before the approved one, and an approved check for the check command.

### Consequences

- Good, because a proposal can improve an environment and gains no secret by it.
- Bad, because the owner has one more step after each such request, although
  most are harmless.
- Bad, because where commands run on the machine itself, what a request changes
  can still read what the user's other programs hold, as
  [0363](0363-on-a-machine-of-the-owners-commands-run-as-its-user-and-the-machine-is-the-boundary.md)
  says.
- Bad, because environments in a cluster that their owner named need their
  variables saved once more after this change, and their conversations start
  again.
- Bad, because an approval that waits while the server is updated does not count
  afterwards, where the repository has a start command or the approval is for a
  check.
- Bad, because an older agent does not look at the work that a call names. Until
  it is updated, a command that was on its way as a request landed can still
  bring its secrets.

### Confirmation

`TestAProposedCommandGetsNoSecrets`,
`TestAPassThatBeganBeforeAProposalSendsNoSecrets`,
`TestAPreparationThatIsAskedForSendsNoSecretsToAProposal`,
`TestACommandSaysWhichWorkItsSecretsAreFor`,
`TestTheClusterIsPartOfWhereCommandsRun`, `TestOnlyAPersonSaysWhichMachineItIs`
and `TestACardSaysWhatBecameOfItsMachine` in `internal/engine`,
`TestAgentRefusesSecretsForOtherWork` and `TestARunInLineKeepsItsVariables` in
`cmd/substrate-sandbox`.

## More Information

[When you have to save secrets
again](../machines.md#when-you-have-to-save-secrets-again) is the owner's guide.
