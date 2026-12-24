# Machines

A machine of yours can run the commands of your agents: a virtual machine, a
server or a Mac. Substrate's agent runs on it as an ordinary user and keeps a
checkout of each repository ready.

## Work directly on the machine

An environment with the runtime `host` has no container. Its commands run on
the machine itself, as the user that the agent runs as.

**The machine is the boundary.** A command can do whatever that user can: read
and change every file of the user, use the network, reach what the machine can
reach, and use `sudo` where the user may. That includes the agent's own files
and what other environments on the machine keep. Use a machine that you would
hand to somebody who works for you, with nothing else on it that matters.

- **Each draft has a checkout of its own**, a copy of the prepared one. The
  draft's edits are staged on its base commit, as in a container, and build
  output that Git ignores stays from one command to the next. A check gets a
  fresh copy.
- **What gets installed stays.** Commands have the user's real home folder, so
  a tool or a cache that one command puts there serves all later ones, in every
  draft and every environment of the machine. A check is therefore less strict
  than in a container: it can pass because of a tool that another draft
  installed.
- **Commands find what you would find.** They get the environment of the user's
  login shell, read again after each preparation. Nothing of the agent's own
  environment is in it. The checkout of the command that runs is always at the
  same path, so a Python environment or a build cache made by the setup keeps
  working.
- **One command at a time** runs in an environment. A preparation waits for the
  command that runs, and commands wait for a preparation.
- **Nothing runs on after a call.** A command, and everything that it started,
  ends with the call or at its time limit. A server for a test belongs into the
  start command or into the command that needs it.

### Limits

On Linux with systemd each command runs in a scope of the user's own systemd,
which holds it to the environment's memory and processors and finds every
process that it left. The user needs a running user session for that. For an
agent that runs without anybody signed in, turn that on once:

```sh
sudo loginctl enable-linger "$USER"
```

Elsewhere, on a Mac for example, a command has its time limit alone. The agent
ends the processes of its session and those that still carry its mark. A process
that hides from both, or one that a command started as root, can stay.

### Packages

System packages in `packages` are installed before the setup command, with the
machine's own package manager: `apt-get`, `dnf`, `yum`, `zypper`, `pacman`,
`apk` or Homebrew. What is there already is left alone. All but Homebrew need
`sudo` without a password. Where the user has none, the preparation stops and
names the command for you to run. Run it once and prepare again.

### Space

A preparation needs 3 GiB of free disk space, and a command is stopped when
less than 1 GiB is left. On a file system that can share data between copies,
such as Btrfs, XFS or a Mac's own, a checkout for a draft takes next to no
space. Elsewhere it takes its full size, up to six or seven times: for the
prepared one, for a copy that lies ready so that no command waits for it, for
four drafts and for a check.

### Run the test on a machine

`go test ./cmd/substrate-sandbox/ -run TestHost` tries all of this with a
small repository and a home folder of its own. Two variables make it stricter:

| Variable | Does |
| --- | --- |
| `SUBSTRATE_TEST_HOST_SCOPE=1` | Fails where systemd cannot hold a command to its limits. |
| `SUBSTRATE_TEST_HOST_PACKAGE=ripgrep:rg` | Installs this package for real and looks for its program. It changes the machine and the user's `~/.bashrc`. |
