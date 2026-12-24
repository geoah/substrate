---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0374. A private repository is read with a deploy key that only the fetch holds

## Context and Problem Statement

An environment reads a private repository with a GitHub token. A token belongs
to a person, so it is easily made to open more than one repository, and it ends
on a date. A deploy key belongs to one repository, opens it for reading only and
stays until somebody removes it. The server can make such a key already.

How does an SSH key reach the fetch, and what keeps it there?

## Considered Options

- A property and header of its own for the key.
- The property, the header and the rules of the token, for both.
- For the fetch: the machine's `ssh`, with the key in a temporary file or an
  agent of its own.
- For the fetch: the program itself, as Git's ssh command.

## Decision Outcome

Chosen: the token's property for both, and the program as Git's ssh command. A
second property would double every rule on whose hand may save it and for which
machine it counts. The machine's `ssh` reads the user's settings, writes a
file for the key and may not be installed.

- **One secret, two forms.** `checkoutToken` or `checkoutTokenFrom` holds a
  GitHub token or a private key, and the form decides. The server takes
  Ed25519, ECDSA and RSA keys. It refuses, in words for the owner, a key with a
  passphrase and the public half.
- **The key travels in the token's header**, as `ssh-key:` and the key in
  base64url. No token has a colon, so a program that knows no keys refuses the
  header and never sends the key to GitHub as a password.
- **A program says that it takes a key**: a machine in its information, a worker
  in the description of its checkout. To one that does not, the server sends no
  key. It tells the owner how to update the program.
- **The fetch goes to one place.** The address is made from the repository's
  name, and Git may use no protocol but SSH. The program connects by itself to
  `github.com:22` or, where that is closed, `ssh.github.com:443`. It has
  GitHub's host keys built in. Another host key ends the fetch before a key is
  offered. The only command it runs there is the one that reads this repository.
  The settings of the mirror and of the user, `GIT_SSH` and an SSH agent change
  none of that.
- **The key comes to the ssh command through a pipe.** It is in no file, argument
  or environment. The program holds it for one fetch, as it does a token.

### Consequences

- Good, because the recommended credential opens one repository, and one that
  leaks ends in one place on GitHub.
- Good, because the machine needs no SSH client.
- Bad, because GitHub's host keys are in the program. When GitHub changes them,
  fetches with a key fail until the machines have a newer program. Tokens go on.
- Bad, because a machine that could not read with the key has forgotten it. The
  owner chooses **Prepare again** when the cause is gone, and the environment
  keeps the reason and says so.
- Bad, because the owner has to be an administrator of the repository to add the
  key, and GitHub takes a key for one repository only.
- Bad, because a program directly on a machine, and any other of the same user,
  can read the agent's memory, as
  [0363](0363-on-a-machine-of-the-owners-commands-run-as-its-user-and-the-machine-is-the-boundary.md)
  says of the token.

### Confirmation

`TestFetchWithADeployKey`, `TestDeployKeyGoesNowhereElse`,
`TestDeployKeyIsForGitHubAlone`, `TestGitSSHRunsNothingElse`,
`TestDeployKeyGoesThroughTheProxy`, `TestAgentKeepsWhyADeployKeyFailed` and
`TestAgentReadsARepositoryWithADeployKey` in `cmd/substrate-sandbox` run Git
against an SSH server. `TestAMachineReadsWithASavedSSHKey` and
`TestAWorkerThatKnowsNoSSHKeys` in `internal/engine` hold what the server sends
to an old program and a new one, and `TestCheckoutCredentialTravels` in
`internal/machine` the header.

## More Information

[A private repository](../machines.md#a-private-repository) is the owner's
guide.
