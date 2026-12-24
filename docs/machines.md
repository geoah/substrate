# Machines

A machine of yours can run the commands of your agents: a virtual machine, a
server or a Mac. Substrate's agent runs on it as an ordinary user and keeps a
checkout of each repository ready. You name the machine once and add as many
repositories to it as it can hold. This part is [experimental](stability.md).

## How the server reaches it

A machine is an `llm/environmentprovider` record. Its `connect` is `agent` for the
install command, or `ssh`.

| Way | The server needs | The machine needs |
| --- | --- | --- |
| [Install command](#connect-with-an-install-command) | an address with HTTPS that the machine reaches | a way out to the server |
| [SSH](#connect-over-ssh) | a way to the machine's SSH port, and a key | an SSH server |

Take the install command for a machine at home or behind a firewall: nothing
has to be opened there. Take SSH when the server reaches the machine anyway:
then it installs and updates the agent by itself.

## Connect with an install command

The Console shows a command with a token. Run it on the machine as the user
that agents shall work as:

```sh
curl -fsSL https://substrate.example.com/agent/install.sh | sh -s -- --token <token>
```

It needs Linux, Git and `curl` or `wget`. If something is missing, it says what
and how to install it, and changes nothing. Otherwise it downloads the agent
from your server, compares its hash, starts it and says what it did. The agent
then opens a connection to the server and keeps it open. After a break it comes
back by itself, first after a second, later after up to a minute.

The token belongs to this one machine and does nothing else. The agent sends it
only over HTTPS. When you make a new command in the Console, the old token
ends, and an agent that still has it stops and says so. A second agent with the
same token is refused for as long as the first one answers. Over the API,
`POST /api/v1/machines/{provider}/token` makes the command.

A command with a token stays in the history of your shell, and `sudo` writes it
to the system's log. Leave out `--token` and the script asks for the token
instead. It also takes one from the variable `SUBSTRATE_AGENT_TOKEN`.

### What the command changes

| | As an ordinary user | As root |
| --- | --- | --- |
| Program | in `~/.local/share/substrate-agent/bin/` | `/usr/local/bin/substrate-agent` |
| Token and environments | `~/.local/share/substrate-agent/` | `/var/lib/substrate-agent/` |
| Service | `~/.config/systemd/user/substrate-agent.service` | `/etc/systemd/system/substrate-agent.service` |
| The agent runs as | you | a new user, `substrate-agent`, in the group `docker` if there is one |

It also turns on lingering for the agent's user. Then the service of an ordinary
user starts with the machine and does not end when you sign out, and commands
that run directly on the machine have [their limits](#limits). Where the machine
does not allow an ordinary user to do that, the script prints the command for it.

**Take an ordinary user**, best one that you made for this. Take root on a
machine that you use yourself and where you make no other user: the agent is
then another user than you. If that user may use Docker, this is no protection,
as the right to use Docker is worth as much as root.

For environments that [run directly on the
machine](#work-directly-on-the-machine), the user of a root installation has two
gaps. It has no `sudo`, so you install system packages yourself. And it sees
nothing that you installed in your own home folder, such as `mise` or `rustup`.

Only the user of the agent can read the token.

Without systemd nothing can start the agent, so the script prints the command
that does. After a restart of the machine you have to run it again.

`--name <name>` installs another agent beside the first, for a second server or
a second machine in the Console. The names above then have `@<name>` after
`substrate-agent`. One agent cannot change to another server or another
machine: a server removes environments that it does not know, and their drafts
would go with them.

### Update it

Run the command again, without a token:

```sh
curl -fsSL https://substrate.example.com/agent/install.sh | sh
```

If the server has another program, the agent restarts with it. Commands that
run at that moment end, and drafts stay. A new token goes in the same way, with
`--token`.

### Remove the agent

[Remove its environments](#remove-it) in the Console first. Then run this as
the user that installed it:

```sh
curl -fsSL https://substrate.example.com/agent/install.sh | sh -s -- --uninstall
```

It ends the service and removes everything in the table. If environments with
drafts are left, it asks before it removes them, and keeps them when nobody can
answer. Lingering stays on, as other services may need it.

### A proxy, or no way to the server

If the machine reaches the internet through a proxy, set `https_proxy` before
you run the command. The script uses it and notes it for the service in the file
`environment` beside the token. To change it, run the command again with another
value, or edit the file and restart the service.

A proxy in front of the server has to pass WebSockets on. The connection is
never silent for longer than 20 seconds, so an ordinary limit for silent
connections does not end it.

A machine that cannot reach the server at all can be [reached over
SSH](#connect-over-ssh). The server then brings the program along.

### For the server's operator

The server's image has the program for Linux on x86-64 and ARM64. The script
names the address in [`SUBSTRATE_PUBLIC_URL`](operations.md), and installs
nothing while that is not set. A server that you build from source hands out
the programs in the folder `SUBSTRATE_AGENT_DIR`. `mise run machine:agent`
makes them, and `mise run dev` finds them there.

## Connect over SSH

1. Make a key for this machine alone, without a passphrase:
   `ssh-keygen -t ed25519 -N '' -f machine-key`.
2. Add the line from `machine-key.pub` to `~/.ssh/authorized_keys` of the user
   on the machine. The user must not be root.
3. Save the content of `machine-key` as a secret, and choose it for the machine
   with its address and user.
4. The server shows the key that the machine identifies itself with. Compare it
   with what this prints on the machine, then confirm it:
   `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`. Over the API, you confirm
   by writing the record's `offeredHostKey` as its `ssh.hostKey`.

From then on the server accepts that one key. If the machine shows another, the
server does not sign in until you confirm the new one. A machine that you set up
anew has a new key. If you did not, somebody may stand in between. When you
change the host or the port, the server asks again.

The server refuses to dial private addresses unless its operator allows them
with [`SUBSTRATE_EGRESS_ALLOW`](operations.md). A machine in your own network
needs that.

The server puts the agent in `~/.substrate-agent/` and needs no root for it. Its
image has the program for Linux on x86-64 and ARM64.
The folder holds one folder for each provider: the program in `bin`, the
environments in `state`, and the socket that only this user can open.

- With systemd the agent is a service of the user, `substrate-agent-….service`,
  and starts with the machine. That takes lingering, which the server turns on.
  Where the machine does not allow it, run
  `sudo loginctl enable-linger <user>` once.
- Without systemd it is an ordinary process that outlives the connection. After
  a restart of the machine it starts when the server signs in again. Its output
  is in `agent.log`.

A newer server brings a newer agent. It starts once no command is running on
the machine, and drafts stay.

The server uses the forwarding of Unix sockets in OpenSSH. If
`AllowStreamLocalForwarding` is off, it starts a small helper over the same
connection instead, and nothing has to be changed.

To remove the agent, remove its environments in the Console first.
Then run this on the machine:

```sh
systemctl --user stop 'substrate-agent-*'
pkill -f "$HOME/.substrate-agent/"
rm -rf ~/.substrate-agent
rm -f ~/.config/systemd/user/substrate-agent-* ~/.config/systemd/user/default.target.wants/substrate-agent-*
```

## Add an environment

Write one `llm/environment` with the machine as its `environmentProvider`, your
`codeRepository` and, if the machine offers more than one, the `runtime` to run
commands in. The server fills in the rest, makes the connection that carries the
tools and prepares the environment. An agent can use it once you
[grant it the tools](agent-sandbox.md#register-an-environment).

A change to the repository's record reaches all its environments.
`POST /api/v1/environments/{id}/prepare` prepares one anew.

### Which machine gets your secrets

The token that reads a private repository and the
[variables](agent-sandbox.md#environment-variables) that are secrets go to the
machine that was there when you saved them. Save them again after you

- confirm another host key, or change the user of the machine,
- make a new install command for it,
- move the environment to another machine, or
- change the repository, branch or directory in the repository's record.

Until then the environment's `statusDetail` says so. It is prepared without them,
drafts can be read and edited, and commands fail with the same words if a
variable is a secret. A private repository opens no draft without its token.
Conversations stay on the machine where they began, so start a new one there.

## See how it stands

| `status` of a machine | What it means |
| --- | --- |
| `waiting` | The agent has not connected, or the server has not tried yet. |
| `confirm` | Look at `offeredHostKey` and confirm it. |
| `connected` | It works. `machine` says what the machine has. |
| `error` | `statusDetail` says why. The server tries again by itself, at least every five minutes. |

`POST /api/v1/machines/{provider}/connect` tries now and answers with the status.

While a machine is away, its environments are `unreachable` and calls to them
fail with the time since when. A machine that worked before and has been away for
ten minutes raises an alert, which goes when it is back.

## Pause or remove it

Set `enabled` to false on the machine to end its connection. Its environments
are `unreachable` and their drafts stay there until you turn it on again.

Remove the environments first. This ends their drafts, and the server deletes
their folders on the machine as soon as it is connected. Then remove the machine
and take its agent off it. A machine with environments cannot be removed.

## What the agent does

The server says which **environments** a machine has: each is a repository with
its tools, ready for commands. The agent makes them. Nothing is set up by hand
on the machine but the agent itself.

A worker that you start with a catalog of its own works as before:
[Run approved scripts in a disposable workspace](agent-sandbox.md).

## What a machine needs

- Linux or macOS on an x86-64 or ARM64 processor.
- An ordinary user for the agent. It refuses to run as root.
- Git 2.34 or newer.
- Docker, and the right to use it, if commands are to run in containers:
  `docker ps` works for that user without `sudo`. On Linux this right is worth
  as much as root, so give the agent a machine that holds nothing else of value.
  Without Docker commands can
  [run directly on the machine](#work-directly-on-the-machine).
- 12 GiB of free disk space for each preparation with Docker, which keeps two
  images for an environment. Agent Substrate needs 8 GiB, and work directly on
  the machine 3 GiB.
- A way out to GitHub, to the registry of your images and to whatever a setup
  command downloads. Nothing has to come in but what the server uses.

The server shows for each machine what the agent found: its processors, memory
and free space, which runtimes it has, and why not where one is missing.

### Networks with smaller packets

In many clouds, and behind a tunnel, packets are smaller than the 1500 bytes
that Docker's own network has. Downloads in containers then hang. The agent
looks for that and leaves Docker's settings alone: it makes a network of its
own with the right size, `substrate-<agent>-mtu<size>`, and starts every
container there that has network. It removes that network with the last
environment that needs it.

## Start the agent

The agent takes a folder for its state and serves a socket that only its own
user can open:

```sh
substrate-sandbox agent --state ~/.substrate-agent/state --socket ~/.substrate-agent/agent.sock
```

The channel to that socket is what identifies the server, so do not put the
socket on a network. [The routes](../internal/machine/protocol.go) take no
credential. One agent uses a state folder at a time.

A restart loses nothing. The environments and their drafts are there again. A
command that ran at that moment ends, and its draft says that it was
interrupted.

## What an environment is

| Setting | What the agent does with it |
| --- | --- |
| Repository, base branch, directory | Keeps a mirror of the repository. Drafts begin from the base branch and change files in the directory. |
| Runtime | Runs commands in containers with `docker`, in [Agent Substrate](#work-in-agent-substrate) with `agentsubstrate`, or directly on the machine with `host`. |
| Image | Containers start from this image, or from [the default one](#the-default-image) if there is none. |
| System packages | Installs them with the package manager of the image or of the machine. An image also gets Git if it has none. |
| Setup command | Runs once in a checkout of the base branch, with network access. Its result is what every command starts from. |
| Files to watch | Runs the setup again when one of them changes on the base branch. It also runs again once a day while the branch moves. |
| Start command | Runs before every command, for example to start a database. |
| Check command | Has to pass before a draft counts as checked. |
| Network | Lets commands in containers reach the network. Off unless you turn it on. |
| Processors and memory | The most that one command gets. Half of the machine unless you say otherwise, and never more than there is. In Agent Substrate a worker counts in place of the machine. |

In a container, commands run as a user without rights. They see the checkout
and nothing of the machine. Drafts live for 14 days after the last work on them,
and a command in the background may take an hour.

You can change everything but the first row under open drafts. They go on with
the new settings when the environment is ready again, also in another runtime.
Build output in their checkouts is made anew, and after another check, setup
command, start command, image or package a draft has to pass its check again.
The agent refuses another repository, base branch or directory while drafts are
open, since they would be lost.

## The default image

An environment that names no image gets one that the agent builds on the machine
the first time it is needed. That takes some minutes and 1 GB of disk space, and
all environments of the machine share the result.

It is Ubuntu 24.04 with Git, a C and C++ compiler, `make`, `pkg-config`, Python 3
with `venv` and `pip`, `curl`, `jq`, `ripgrep`, `zip`, `zstd`, and
[mise](https://mise.jdx.dev). Commands run as the user `sandbox` with a home
folder of its own.

- **Languages and tools** such as Go, Node or another Python come from mise. If
  the repository says in a `mise.toml` or `.tool-versions` what it needs, use
  `mise install` as the setup command. Every later command finds those tools.
  When `mise.toml`, `.mise.toml`, `mise.lock` or `.tool-versions` changes on the
  base branch, at the top or in the environment's directory, the setup runs
  again without a word from you. If your setup reads a tool's version from
  another file, add that file to the ones to watch.
  The repository's mise files are trusted without a question, as its setup
  command and its code run in the same container anyway.
- **A draft that changes a version itself** has the new one only if the
  environment's network is on. Then its commands can run `mise install`. With
  the network off they have what the setup installed, and the new version comes
  once the change is on the base branch.
- **System packages** go into the setting of that name, with their Ubuntu names.
  There is no `sudo`, since no command in a container can become root.

Containers have to reach Ubuntu's package servers and GitHub while the image is
built. A new version of the agent can bring another default image. It builds that
one when it starts, prepares the environments from it, and removes the old one
when none uses it any more.

## Read what an environment says

An environment is **preparing**, **ready** or **failed**. While it prepares,
the agent says what it does. When it is ready, it names the commit and the
time of its preparation. One preparation runs at a time on a machine, and the
others say that they wait for it. When it failed, it says why, and shows the end
of what the setup command printed. It tries again by itself after a while, and
at once when you change a setting or a variable, or ask for it.

| It says | What to do |
| --- | --- |
| The image could not be built | Do what it says about the network or the disk. The agent tries again by itself. |
| The system package … cannot be installed | Look up the name for the distribution of the image. The same tool has different names in Debian, Alpine and Fedora. |
| The repository cannot be read | Read what follows: a wrong branch or directory, no way to GitHub, or no access. For a private repository choose the GitHub account or token that may read it. |
| The machine's disk is nearly full | Free some space. `docker system df` shows what Docker holds. |
| This user may not install packages without a password | Run the command that it names on the machine, and prepare again. |
| Docker is installed, but it is not running | Start Docker. The agent looks again every minute. |

When a later preparation fails, commands go on in the one before it, and the
environment says so.

## Where it keeps things

Everything of an environment is below the state folder:

```text
environments/<id>/environment.json   its settings and the names of its variables
environments/<id>/tasks/             drafts, with the output of their commands
environments/<id>/tasks/host/        checkouts, if commands run on the machine
environments/<id>/mirror.git         the repository
lock                                 held while the agent runs
```

No file holds the value of a variable or a token. The agent keeps those in
memory and gets them from the server again after a restart.

Docker holds the rest, if it is used. The default image is named
`substrate-default`, images with your packages `substrate-base`, prepared ones
`substrate-prepared`, and containers and the agent's network begin with `substrate-`.

## Remove it

1. Remove the environments in the Console. That ends their drafts and removes
   their files, containers and images from the machine. What commands
   installed directly on the machine stays.
2. Stop the agent.
3. Delete its state folder.

If you deleted the folder first, the images stay. List them with
`docker image ls` and remove those named `substrate-default`, `substrate-base`
and `substrate-prepared`. `docker network ls` shows a network of the agent if
there is one. Images that the agent downloaded, such as `ubuntu`,
stay in any case, as others may use them.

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
process that it left. The user needs lingering for that, or somebody has to be
signed in as that user. The install command turns lingering on where it may. By
hand it is:

```sh
sudo loginctl enable-linger "$USER"
```

Without it, and elsewhere, on a Mac for example, a command has its time limit
alone. The agent ends the processes of its session and those that still carry
its mark. A process that hides from both, or one that a command started as root,
can stay.

### Packages

System packages in `packages` are installed before the setup command, with the
machine's own package manager: `apt-get`, `dnf`, `yum`, `zypper`, `pacman`,
`apk` or Homebrew. What is there already is left alone. All but Homebrew need
`sudo` without a password. Where the user has none, the preparation stops and
names the command for you to run. Run it once and prepare again.

A new machine has less than [the default image](#the-default-image), and `mise`
is not on it either. Node from `mise`, for example, needs `libatomic1` on Ubuntu
and Debian, and many builds need `build-essential`. Add those to the packages,
and install `mise` in the setup command:

```sh
command -v mise || curl -fsSL https://mise.run | sh
export PATH="$HOME/.local/bin:$PATH"
mise trust && mise install
```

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

## Work in Agent Substrate

An environment with the runtime `agentsubstrate` runs its commands in actors
of an [Agent Substrate](https://github.com/agent-substrate/substrate) cluster,
version 1.0. The machine prepares the environment in Docker as for the runtime
`docker`, puts the result into a registry and registers it as an actor template.
Each draft gets an actor of that template, which rests between two commands and
takes no memory then.

An actor starts with the whole checkout, its tools and its build caches. It
keeps its files when it rests, and nothing that ran. A check gets a new actor.

### What it needs

- A machine with Linux and Docker, and the processor architecture of the
  cluster's workers.
- `kubectl-ate` in the agent's `PATH`, with a kubeconfig that reaches the
  cluster.
- A registry that the machine can push to with `docker push` and that the
  cluster reads under the same name.
- A worker pool with room for one command at a time in every environment that
  is busy at once. An actor takes 256 MiB more than the environment's memory.
- 8 GiB of free disk space on the machine for each preparation. If the registry
  and the cluster are on the same machine, an image is there three times.

Where Agent Substrate is set up on the machine itself, choose the runtime and
leave the rest empty. The agent finds it:

| Setting | If it is empty |
| --- | --- |
| Context | The current context of the kubeconfig. |
| Space | An atespace of the agent's own. It makes one with a random name and removes it with the last environment. |
| Registry | The one that the cluster names in its ConfigMap `kube-public/local-registry-hosting`, as `kind` clusters do. Reading it takes `kubectl`. Otherwise name one: `<host>[:<port>][/<path>]`, for example `registry.example.com/sandboxes`. Docker Hub does not work. |
| Workers | Any worker pool. Name labels, for example `workload=sandbox`, if other work has a pool in the same cluster. |

If you name an atespace, it has to be for this machine alone. The agent removes
templates and actors there that it does not need any more, and knows its own by
the path of its state folder. It makes the atespace if there is none, and leaves
it when it goes.

An environment that says nothing of its size gets half of the largest worker.
One that asks for more than a worker has gets the whole worker.

The machine's page says what is missing, and an environment says what it lacks.

### Network

**Without network**, an actor reaches nothing. Agent Substrate denies all of it.

**With network**, commands reach public sites over HTTP and HTTPS, and nothing
else. They find a proxy in `HTTP_PROXY`, `HTTPS_PROXY` and
`NODE_USE_ENV_PROXY`. The machine makes each connection for it, and refuses
its own addresses and every one that is not public: the cluster, the local
network and the metadata address of a cloud. Public addresses of other nodes of
the cluster can be reached. curl, Git over HTTPS, Go, npm, pip and most package
managers use the proxy by themselves. A program that ignores these variables is
offline. So are SSH, UDP and name lookups.

An egress policy of Agent Substrate cannot do this. Its policies go by host
name, and one that allows every name also opens the services of the cluster.

The setup runs in Docker with Docker's network, whatever this setting says.

### What is different from Docker

- **Memory.** When less than 128 MiB is left, the guest ends the command, and
  the draft goes on with its files. If a command takes the rest faster than
  that, Agent Substrate ends the actor. The next command then starts in a new
  one, without build output and without what earlier commands installed. The
  draft itself is safe in both cases.
- **`/tmp` is on disk** and is kept like all other files.
- **There is no limit to the number of processes** but the memory.
- **System calls take longer**, as the workers run gVisor. Git needs a few
  seconds for each command in a checkout of many thousand files.
- **A full cluster makes commands wait** up to two minutes, and then says so.
  The draft and what it built stay.
- **A pause writes what changed.** After a command that wrote gigabytes, the next
  one waits some seconds for that.

### Space in the registry and the cluster

The agent asks the registry to delete an image that nothing uses any more. The
image `registry:3` allows that as it comes. The layers go when the registry
collects its garbage, which you have to schedule. A registry that wants a
sign-in for a deletion keeps the images, so give it a rule of its own that
removes old ones.

The nodes of the cluster keep the images that they started. Agent Substrate
removes the oldest when a node's disk is 85% full, unless its
`--image-cache-max-bytes` says less.

### Remove it from the cluster

Remove the environments first. If the machine is gone already, delete what it
left. The file `atespace` in the agent's state folder has the name:

```sh
kubectl ate get actors --atespace <name>
kubectl ate delete actor <actor> --atespace <name>
kubectl ate delete actor-template <template> --atespace <name>
kubectl ate delete atespace <name>
```

If it is the cluster that is gone, an environment cannot be removed, as the
agent has nobody to ask. Give it another runtime first.

### Run the test against a cluster

`TestActorSandboxCluster` prepares a small repository, works on a draft of it
and removes everything again:

```sh
SUBSTRATE_TEST_PREPARED_IMAGE=sha256:… SUBSTRATE_TEST_ACTOR_SPACE=sandbox-test \
SUBSTRATE_TEST_ACTOR_REGISTRY=registry.example.com/sandbox-test \
  go test -count=1 -v -run '^TestActorSandboxCluster$' ./cmd/substrate-sandbox
```

The image is the ID of a local one with Git and a user 65532 that owns an empty
`/workspace`. `SUBSTRATE_TEST_ACTOR_WORKERS` picks worker pools by their labels.
With `SUBSTRATE_TEST_ACTOR_NETWORK=1` it also tries public sites, for which the
image needs curl.

## Run the agent's test

The tests of the agent run without Docker. One walks through the whole life of
an environment, and does the same on a real Docker daemon if you ask for it. It
builds the default image and installs a package and a tool:

```sh
SUBSTRATE_TEST_AGENT_DOCKER=1 go test -count=1 -v -run '^TestAgentDocker$' ./cmd/substrate-sandbox
```
