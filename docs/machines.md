# Let your assistant work on a machine of yours

A machine of yours can run the commands of your assistant: a server, a virtual
machine or a small computer at home. You add it once in the Console. Substrate
then puts a program of its own there, gets the code of your repositories, runs
their setup and keeps everything ready. Your assistant works in drafts, runs
commands in them and asks you before it publishes anything. This part is
[experimental](stability.md).

This page is about a machine that Substrate sets up for you. If you want a
worker that you set up by hand, for example for scripts without a repository or
for a desktop, read [Run an approved script in a disposable
workspace](agent-sandbox.md) instead.

Everything here is in the Console under **Sandboxes**:

- A **machine** is where commands run.
- A **repository** is the code on GitHub, with the commands that set it up and
  check it.
- An **environment** is one repository on one machine, ready for work. A machine
  can have many.

## Choose where commands run

You choose this for each environment, from what its machine offers.

| | Docker container | Directly on the machine | Agent Substrate |
| --- | --- | --- | --- |
| Take it if | you are not sure | the machine has no Docker, or the project needs the machine itself | you run such a cluster already |
| A command can reach | its checkout, and the network if you turn that on | everything that the user of Substrate's program can | its checkout, and public websites if you turn that on |
| What a command installs | is gone with the draft, or sooner | stays on the machine | is gone with the draft, or sooner |
| Free disk space it needs | 12 GiB | 3 GiB | 8 GiB |

[Work directly on the machine](#work-directly-on-the-machine) says what to know
before you choose the second one, and [Work in Agent
Substrate](#work-in-agent-substrate) what the third one needs.

## What a machine needs

- **Linux** on an x86-64 or ARM64 processor. For a Mac, see [Builds for other
  systems](#builds-for-other-systems).
- **An ordinary user** for Substrate's program, best one that you made for it.
  The program refuses to run as root.
- **Git** 2.34 or newer.
- **Docker**, if commands are to run in containers. `docker ps` has to work for
  that user without `sudo`. This right is worth as much as root on the machine,
  so take a machine that holds nothing else of value.
- **Free disk space** as in the table above.
- **A way out** to GitHub and to whatever your setup downloads. A private
  repository that is read with an SSH key needs GitHub's SSH: `github.com` on
  port 22 or `ssh.github.com` on port 443. One of the two is enough. Docker also
  needs Ubuntu's package servers, or the registry of an image that you choose.

## Choose how Substrate reaches it

| | Run a command on it | SSH |
| --- | --- | --- |
| Take it for | a machine at home or behind a firewall | a machine that the server reaches anyway |
| What has to be open | nothing | the SSH port, for the server |
| The machine also needs | `curl` or `wget`, and an address with HTTPS where it reaches the server | an SSH server |
| Updates | you run the command again | come by themselves |

The third choice in the Console, **A worker that already runs**, is for [a
worker that you set up by
hand](agent-sandbox.md#use-a-worker-that-runs-already).

## Add a machine over SSH

1. Open **Machines → Add machine**, give the machine a name and choose **SSH**.
2. Enter its address, port and user.
3. Under **SSH key**, choose **Make an SSH key**, or a saved one. The Console
   shows a command that adds the public half to `~/.ssh/authorized_keys`. Run it
   on the machine as that user. A key of your own must have no passphrase, and
   an RSA key at least 2048 bits.
4. Choose **Connect**.
5. The Console asks **Is this your machine?** and shows a fingerprint and a
   command that prints the machine's own, such as
   `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`. Run it on the machine. If
   the two are equal, choose **It's the same, connect**.

The first connection can take some minutes, as the server copies its program to
the machine. Then the machine is **Connected** and its page shows what it has
and where commands can run.

From then on the server accepts only that key. If the machine shows another one,
the Console says so and the server does not sign in. A machine that you set up
anew has a new key: compare it, then choose **Trust the new key**. If you did
not set it up anew, find out why first, as somebody may stand in between.

The server refuses private addresses, such as those of your home network, until
its operator allows them with [`SUBSTRATE_EGRESS_ALLOW`](operations.md).

The program starts with the machine if the machine has systemd and lets the user
have lingering, which means that the user's services run while nobody is signed
in. The server turns it on where it may. Elsewhere, run
`sudo loginctl enable-linger <user>` once. Without it, the program starts when
the server signs in the next time.

## Add a machine with the install command

1. Open **Machines → Add machine**, give the machine a name and choose **Run a
   command on it**.
2. Choose **Show the command** and copy it. It looks like this:

   ```sh
   curl -fsSL https://substrate.example.com/agent/install.sh | sh -s -- --token <token>
   ```

3. Run it on the machine, as the user that commands shall run as.

The script calls Substrate's program *the agent*. If the machine lacks
something, the script says what, and changes nothing. Otherwise it downloads the
program from your server, compares its hash, starts it and says what it did. The
Console shows the machine as **Connected** as soon as the program answers.

**Run it as an ordinary user.** As root it makes a new user for the program,
named `substrate-agent`. That is useful on a machine that you use yourself:
commands then run as another user than you. But if that user may use Docker, it
is no protection. And for work directly on the machine that user has no `sudo`
and does not see what you installed in your own home folder.

The script also turns on lingering, so that the program starts with the machine
and goes on when you sign out. Where the user may not do that, the script prints
the command for it. Without systemd nothing can start the program, so the script
prints the command that does. Run that again after each restart of the machine.

**The token belongs to this one machine** and does nothing else. The command
stays in the history of your shell, and `sudo` writes it to the system's log. If
you do not want that, leave out `--token` and the script asks for the token. It
also takes one from the variable `SUBSTRATE_AGENT_TOKEN`.

**To connect a machine again**, for example after you lost its disk, open its
page and choose **Connect it again → Make a new command**. The old token ends.
Chats that worked on the machine cannot go on, and you cannot get to their
drafts any more, so publish first what you want to keep.

**Behind a proxy**, set `https_proxy` before you run the command. The script
notes it for the program. To change it, run the command again with another
value. A proxy in front of the server has to pass WebSockets on.

The program itself uses this proxy to reach the server and to read code from
GitHub. To read a repository with an SSH key, an HTTP proxy has to let it
connect to one of [GitHub's addresses for SSH](#what-a-machine-needs). Nothing
else gets it. Docker loads images through the proxy in its own settings. The setup and the commands in a container have none, so set it in the
setup if that needs one. Directly on the machine they have the one that your
login shell sets, for example in `~/.profile`.

**A second Substrate on the same machine** needs a program of its own. Add
`--name <name>` to its command, and the same to every later command for it. The
programs that root installs share one user, so what runs in one can read the
drafts of the others.

## Add a repository

Open **Repositories → Add repository**.

| Setting | What it is |
| --- | --- |
| **GitHub repository** and **Branch** | The code, and the branch that drafts begin from and pull requests go to. |
| **Set up** | Runs once after the code is there, with internet access. Its result is what every command starts from. For example `npm ci`. |
| **Check** | Has to pass before a draft counts as checked, for example `npm test`. Without one, the check always fails and says so. |
| **Start** (optional) | Runs before every command, for example to start a database. |
| **Notes for agents** (optional) | What your assistant should know. Keep passwords out. |

Under **More settings** you can limit the files that agents can change to one
folder. The folder `.github` at the top is always protected. You can also name
**Files that call for a new setup** and change how long setting up may take,
which is 30 minutes unless you say otherwise.

If the repository says in a `mise.toml` or `.tool-versions` which tools it
needs, use `mise install` as the setup, or as its first line. Later commands
then find those tools. This works in Substrate's own image, and [an image of
your own](#the-default-image) has to bring `mise` and set up its folders and
trust. [Directly on the
machine](#work-directly-on-the-machine) you install `mise` first.

What the setup makes stays for every draft:

- **New files** stay, such as a Python environment or a build cache, also where
  `.gitignore` does not name them. They are no part of a draft. Only what
  `.gitignore` asks Git to see (a line with `!`) is removed.
- **Files of the repository** that the setup changes are put back to what the
  branch has. The environment's page then names them. If you need the change,
  put it on the branch.
- **The value of a variable** stays too, if the setup writes it into a file.

## Add an environment

Open **Environments → Add environment**. Choose the repository, the machine and
where commands run. Then save. The page of the environment shows how far it is.
The first time takes longest.

**More settings** has:

- **Image**: the container image to start from. [Substrate's
  own](#the-default-image) has the common tools.
- **System packages**: names for the package manager of the image, or of the
  machine if commands run there. Put spaces between them.
- **Commands can reach the internet**: off unless you turn it on. The setup
  always can.
- **Processors** and **Memory in GB**: the most that one command gets. Empty
  means half of the machine. It is never more than there is. The first
  command of an environment always runs. Another draft can run one beside it
  when the machine has room for it by these two numbers, with the commands of
  all environments counted. With half of the machine each, that is two in all.
  Smaller numbers let more drafts work at the same time.
  [Without room](#what-runs-on-your-machine) a command in the background waits.

**Moss may use it** lets your assistant work there. With **It opens drafts and
runs commands without asking** it does so in new chats without a card for each
step. This is off at first for commands that run directly on the machine, and
goes off when you approve a proposal that moves commands there from a container.
A pull request always needs your approval. You can change both later on the
environment's page under **Who may use it**.

Then ask your assistant for the work. It opens a draft, and the chat keeps it.
[Follow work in the console](agent-sandbox.md#follow-work-in-the-console) says
what you see meanwhile.

### Variables

Commands get the variables of their environment. Each has a name and either a
text or one of your [secrets](secrets.md). Add them under **Variables**, on the
form or later on the environment's page. Only a person can change them.
[Environment variables](agent-sandbox.md#environment-variables) lists the names
and sizes that are not allowed.

The setup, the start command, the check and every other command get them, so all
of them can use a value and can also give it away. [What a secret variable
protects against](#what-a-secret-variable-protects-against) says more.

### A private repository

Tick **The repository is private** and give it an SSH key of its own, which
GitHub calls a deploy key. It opens this one repository, only for reading, and
ends when you remove it there:

1. Choose **New SSH key** and name it. The server makes the key and keeps the
   private half in **Secrets**.
2. Copy the public half that you then see, and follow the link to the
   repository's deploy keys on GitHub.
3. Paste it there, leave **Allow write access** off and add it.
4. Save the environment.

GitHub takes a key for one repository only, so make another key for the next
one. Only an administrator of a repository can add one, and an organization can
turn deploy keys off.

A key that you have already works too, if you save its private half as a
[secret](secrets.md#an-ssh-key). It can be an Ed25519, ECDSA or RSA key without a
passphrase.

**The other way is a GitHub token.** Make a fine-grained one that can only read
the contents of this one repository. It ends on its date at the latest, and you
then enter a new one.

Later you find the key or token under **Private repository access**. Substrate's
program on the machine uses it to fetch the code. Commands and your assistant do
not get it. The server sends it when you save it, when you choose **Prepare
again** and when a chat opens a draft. In between, the machine does not see new
commits.

With a key the program talks to `github.com` alone, whose host keys it knows,
and only to read this repository. The SSH settings, keys and agent of the
machine's user have no say in it.

A machine whose program is from before SSH keys does not get the key, and the
environment says so. [Update it](#update-it).

**GitHub account for pull requests** is something else: the account that opens
them. It does not give the machine access to the code.

### When you have to save secrets again

Secrets and the key or token go only to the machine and the repository for which you
saved them. An environment says **Needs you** after you

- trusted another key of the machine, or changed its user,
- made a new command for it,
- entered another address in the repository,
- entered other settings for Agent Substrate, which asks for the variables
  alone and only where commands run there, or
- approved [a change that somebody else
  proposed](#a-change-that-somebody-else-proposed).

It says so too if you saved the secrets before you confirmed the key of the
machine for the first time. The server cannot know that you meant this one.

Choose **Save variables again** or **Save SSH key again** on its page. The
second one names the token where you chose that. The values stay the same. A token that you typed in
there has to be entered once more. The
page of the machine lists all its environments that need this.

Until then the secrets are not sent. If one of the variables is a secret, no
command runs, and what is in the drafts can still be read and edited. If the
key or token is missing, no new chat can use the environment, and open chats cannot
read or change their drafts. The drafts stay on the machine.

#### A change that somebody else proposed

Whoever chooses the commands of an environment decides what happens to its
secrets. What you enter yourself keeps them. After a change that your assistant
proposed and you approved, look at the new settings and save the secrets again:

| What changed | What to save again |
| --- | --- |
| The setup, the start command or the check of the repository | Variables |
| The image, the packages or the network of the environment | Variables |
| The branch or the folder of the repository | Variables, and the key or token |
| Where commands run, now directly on the machine | The key or token |

Only you can change the variables themselves, move an environment with a secret
variable to another place for its commands, or say which machine or cluster it
is.

## Change something later

You can change most settings while drafts are open. The environment prepares
itself again, and the drafts go on with the new settings, also with commands
that wait in line. Such a command keeps the variables that it was accepted with,
until it has run or its chat cancels it. If one of them is a secret, it does not
run after a change of what commands run or run in, and the chat is told to start
it again. Build output in the drafts is made anew. After a change of the setup,
the check, the start command, the image or the packages, a draft has to pass its
check again.

These changes end the work that is open. Publish or close the drafts first, and
start a new chat afterwards:

- the address, branch or folder of a repository. While a draft is open in one of
  its environments, the server refuses the change and names the environment.
  Publish what you want to keep and close the drafts first. If only the machine
  knows of a draft, the environment fails and says what to put back,
- the machine of an environment, which deletes the drafts on the old one,
- where commands run, and
- the account for pull requests.

If you choose another repository, another machine or another place for the
commands of an environment, its variables go there too, secrets among them. The
form says so before you save. It asks for a token again if you typed it in.

A new value of a secret on the **Secrets** page reaches the next command by
itself.

## Inspect a screenshot

With a prepared container and a model that accepts images, ask your assistant
to render a page with sample data. The repository setup has to supply the
browser. A capture needs no upload service or network access.

1. In `workspace_exec`, write a new PNG in the editable checkout, for example
   `preview.png`. Pass that relative path as `screenshot`. Leave `keep` off.
   Git must see the file. Commands with secret variables cannot capture.
2. After the command succeeds, pass its screenshot digest as `screenshot`
   to `workspace_read` with the current task and revision. The digest is also
   in `workspace_status`. Only the latest capture stays with the draft.
3. The model sees the image on its next call. The conversation keeps a
   receipt, so read it again to inspect it later. A capture alone adds
   nothing to Git.

Use a crop if needed. The PNG must fit 360 KiB before and after re-encoding,
4 million pixels and 2560 pixels per side. Anything visible in it goes to
the model provider on a read. Keep private data out of the page.

### Include an image in a pull request

Only do this for an image the owner wants in the repository. Inspect the
sample page first. Run `workspace_edit` with the capture digest in
`screenshot` and a new path such as `screenshots/phone.png` within the
editable directory. Use letters, numbers, underscores or hyphens for the
filename. This edits the draft, so run its check again.

Include the returned `screenshotMarkdown` in the body of `workspace_publish`.
When updating a description, pass `retitle=true`. The owner reviews that body
and the path, dimensions, byte count and SHA-256 of the PNG. The image goes
into the pull request branch as a regular file. Merging keeps it in Git.
The link follows that branch and can stop working after branch deletion.
To leave a screenshot out, delete the new file from the draft and remove
its Markdown before requesting approval.

## What the states mean

### Machines

| State | What it means | What to do |
| --- | --- | --- |
| **Waiting** | The machine has not connected yet. | Run the command on it. Over SSH, wait a moment. |
| **Confirm its key** | The server needs your word that this is your machine. | Compare the fingerprint on its page. |
| **Connected** | It works. | Nothing. |
| **Not connected** | The server cannot reach it, or it has gone away. | Read why on its page. **Try now** does not wait for the next try. That one comes within half a minute, and after ten minutes away within five. |
| **Paused** | You paused it. | **Resume** it. |

A machine that worked before and has been away for ten minutes raises an alert.
The alert goes when the machine is back.

While a machine is away, a request of your assistant that needs it cannot be
approved. It keeps waiting, and nothing runs until you approve it again when the
machine is back. You can deny it at any time.

### Environments

| State | What it means | What to do |
| --- | --- | --- |
| **Waiting** | Its machine is not connected yet, or the preparation has not begun. | Look at the machine. |
| **Preparing** | It gets the code and its tools ready. | Wait. The page says what it does. |
| **Ready** | Agents can work there. | Nothing. If a later preparation failed, the page says so, and work goes on in the one before it. |
| **Needs you** | Its secrets were saved for another machine or repository, or before a change that somebody else proposed. | [Save them again](#when-you-have-to-save-secrets-again). |
| **Failed** | It could not be prepared. | Read the reason and the end of what the setup printed. Fix that, then choose **Prepare again**. Drafts that are open go on in the last preparation that worked, if there is one, and the page says so. |
| **Not reachable** | Its machine does not answer. | It comes back with the machine. Drafts stay. |
| **Paused** | You paused it. | **Resume** it. |

A machine prepares one environment at a time, and the others wait. An
environment prepares itself again when a setting changes, when one of its files
that call for a new setup changes on the branch, and once a day while the branch
moves. Changes to `mise.toml`, `.mise.toml`, `mise.lock` and `.tool-versions`
count by themselves. After a failure it tries again after 15 minutes, then less
and less often, up to every six hours, and at once when you save a new value of
a variable or of one of its secrets. An SSH key that could not read the
repository is the exception: the machine has it for one fetch only, so choose
**Prepare again** when the key is on GitHub.

## What runs on your machine

Substrate's program does what the server says. It keeps a copy of each
repository, prepares the environments and runs commands in drafts. After a
restart of the program or the machine, environments and drafts are there again.
A command that ran at that moment ends, and its draft says that it was
interrupted.

- **A draft** has a checkout of its own. It is deleted 14 days after the last
  work on it.
- **A command** may take an hour. The chat waits a minute and a half for it. A
  longer one goes on in the background, and the chat is told when it ends.
- **Without room** a command in the background waits in line, up to four in an
  environment. It starts by itself, and the chat is told when it ends. If it is
  still in line after an hour, or if the program restarts, the chat is told that
  it did not run. The draft is as before, and the chat can start it again.
- **Space**: a command is stopped when less than 1 GiB is free on the disk. What
  commands left beside the drafts is then removed, build output too. The drafts
  stay. Directly on the machine the files outside the checkout stay as well,
  and you have to remove those by hand.

### What a command can reach

**In a Docker container** a command runs as a user without rights. It sees its
checkout and no other file of the machine. There is no `sudo`. Without internet
access it reaches no network at all. With it, and always during the setup, it
reaches whatever the machine reaches. That includes your local network, and in a
cloud the address that hands out the machine's own credentials.

**Directly on the machine** a command can do whatever the user can. See
[below](#work-directly-on-the-machine).

**In Agent Substrate** a command sees its checkout, and [public
websites](#network) if you turn that on.

### What a secret variable protects against

A secret variable keeps the value out of what people and assistants see. Your
assistant learns its name only. Where a command prints the value, the answer has
the name instead, such as `[REGISTRY_TOKEN]`. No file of Substrate's program
holds it, and a change that contains it is not published.

It does not protect the value from the commands themselves:

- A command can read it, and send it away if it reaches a network.
- A value that a command encodes first is not found in what it prints.
- What a command or the setup writes into a file stays in that file.
- Directly on the machine, other programs of the same user can read it.

So use secrets with the least access that does the job.

### Where its files are

| | Install command, ordinary user | Install command, root | SSH |
| --- | --- | --- | --- |
| Program | `~/.local/share/substrate-agent/bin/` | `/usr/local/bin/substrate-agent` | `~/.substrate-agent/<machine>/bin/` |
| Everything else | `~/.local/share/substrate-agent/` | `/var/lib/substrate-agent/` | `~/.substrate-agent/<machine>/` |
| Service | `~/.config/systemd/user/substrate-agent.service` | `/etc/systemd/system/substrate-agent.service` | `~/.config/systemd/user/substrate-agent-<machine>.service` |

`<machine>` is a name that the server makes, `sb-` with 16 letters and digits.
With `--name <name>`, `substrate-agent` becomes `substrate-agent@<name>`. The
folder `state` beside the rest holds the environments:

```text
environments/<id>/environment.json   its settings and the names of its variables
environments/<id>/tasks/             drafts, with the output of their commands
environments/<id>/tasks/host/        checkouts, if commands run on the machine
environments/<id>/mirror.git         the repository
```

Docker holds the rest: images named `substrate-default`, `substrate-base` and
`substrate-prepared`, and containers and a network that begin with `substrate-`.

## Update it

**Over SSH** a newer server brings its newer program along. The machine changes
to it once no command is running there, and none waits in line, which can take
long while several drafts are at work.

**With the install command**, run it again as the same user, without a token:

```sh
curl -fsSL https://substrate.example.com/agent/install.sh | sh
```

Commands that run at that moment end, and drafts stay. If the new program does
not stay up, the script puts the older one back.

The machine's page says when its program has another version than the server.

Run it again also when you installed Docker after the program. If root installed
it, the script then gives its user the right to use Docker.

### When the server gets a new address

**Over SSH** there is nothing to do.

**With the install command** the program goes on to connect to the old address.
Once the server has the new one in
[`SUBSTRATE_PUBLIC_URL`](operations.md), run the command from there. It asks
whether this is the same server. Where nobody can answer, say so with `--moved`:

```sh
curl -fsSL https://new.example.com/agent/install.sh | sh -s -- --moved
```

Environments and drafts stay. Do not do this for a copy of the server.

### When you start a copy of the server

A copy, for example from a backup, has the same SSH key and reaches the same
machines. A server removes from a machine only what was removed on that server
itself. An environment that it has no record of stays there with its drafts, and
the machine's page names it. But what both servers know belongs to both: a
setting that you change on the copy prepares the environment anew, and an
environment that you remove there takes its drafts with it. So pause the
machines in one of the two.

A program from the install command stops for good when it meets a server that
does not know its token, such as a copy from before you added the machine. Once
the right server is back at the address, start the program again with
`systemctl --user start substrate-agent`.

If the page names an environment that no other server uses, delete its folder
below [`environments`](#where-its-files-are) while the program is stopped.

## Pause or remove it

**Pause** a machine or an environment and nothing new starts there. A command or
a build that already runs goes on to its end. Nothing is deleted.

To remove a machine and everything that Substrate put on it:

1. Publish the drafts that you want to keep. Removing an environment deletes
   them, and what you allowed agents to do there.
2. Remove the machine's environments while it is **Connected**. The server then
   deletes their files, containers and images there. Give it a minute. The
   machine's page says how many still wait for that.
3. Open the machine's page and unfold **Take the program off the machine**. If
   the server reaches the machine over SSH, pause the machine first, or the
   server installs the program again.
4. Run the command from that page on the machine, as the same user. For the
   install command it is:

   ```sh
   curl -fsSL https://substrate.example.com/agent/install.sh | sh -s -- --uninstall
   ```

   For SSH, these remove the programs of **every** Substrate that this user has
   there, with all their drafts:

   ```sh
   systemctl --user stop 'substrate-agent-*'
   pkill -f "$HOME/[.]substrate-agent/"
   rm -rf ~/.substrate-agent
   rm -f ~/.config/systemd/user/substrate-agent-* ~/.config/systemd/user/default.target.wants/substrate-agent-*
   ```

5. Remove the machine in the Console.

If the machine never comes back, remove its environments and then the machine.
That needs no answer from it. Files that still wait to be deleted stay on it.
Erasing the record of an environment does not change what waits.

The `--uninstall` command asks before it deletes drafts, and keeps them if
nobody answers. The token then stays beside them. To go on with these drafts,
run the install command again as the same user and without a token. A new
command from the Console brings the environments back, but not the drafts. What commands installed directly on the machine stays. So does
lingering of your own user, as other services may need it:
`sudo loginctl disable-linger <user>` turns it off.

If you took the program off first, Docker still has the images. List them with
`docker image ls 'substrate-*'` and remove them with `docker image rm`. A
network of the program shows up in `docker network ls`. Images that Docker
downloaded for it, such as `ubuntu`, stay in any case, as others may use them.

## When something goes wrong

### A machine does not connect

| It says | What to do |
| --- | --- |
| The machine does not accept the key for the user | Add the public half of the key to `~/.ssh/authorized_keys` of that user, and check the user's name. |
| Nothing listens on the port, or it does not answer | Check the address and the port, and whether a firewall lets the server in. |
| The name was not found | The server cannot look up the machine's name. Enter its IP address. |
| The server's dial gate blocked the address | The operator has to allow it with [`SUBSTRATE_EGRESS_ALLOW`](operations.md). |
| It shows another key than the one you confirmed | See [Add a machine over SSH](#add-a-machine-over-ssh). |

If you used the install command, look at the program on the machine:

```sh
systemctl --user status substrate-agent
journalctl --user -u substrate-agent -n 50
```

If `systemctl` cannot connect to the bus, as after `sudo -iu <user>`, run
`export XDG_RUNTIME_DIR=/run/user/$(id -u)` first. Leave out `--user` if you
installed the program as root. For SSH the service is
`substrate-agent-<machine>`, and without systemd the output is in `agent.log` in
the machine's folder.

### Commands cannot run in Docker

| It says | What to do |
| --- | --- |
| This user may not use Docker | `sudo usermod -aG docker <user>`, then restart the machine. |
| Docker is not installed, not running, or does not answer | Install or start Docker. The program looks again every minute. |

### An environment fails

| It says | What to do |
| --- | --- |
| The repository cannot be read | Read what follows: a wrong branch or folder, no way to GitHub, or no access. A private repository needs an SSH key or a token under **Private repository access**. |
| GitHub does not take the SSH key | Add its public half to the deploy keys of this repository, which [the environment's page links](#a-private-repository). |
| The server that answered has a host key that is not GitHub's | Something between the machine and GitHub answers in its place, such as a proxy or a changed name server. The key was not used. Find out what it is before you go on. |
| The program is too old to use an SSH key | [Update it](#update-it). |
| The image could not be built | Do what it says about the network or the disk. |
| A system package cannot be installed | Look up its name for the distribution of the image. The same tool has different names in Debian, Alpine and Fedora. |
| This user may not install packages without a password | Run the command that it names on the machine, then choose **Prepare again**. |
| The machine's disk is nearly full, or the agent cannot write to its folder | Free some space. `docker system df` shows what Docker holds. The program looks again every minute. |
| The setup did not end in time | Give it more time under **More settings** in the repository, or look at what it waits for. |
| The setup was killed | It most likely used too much memory. Give the environment more under **Memory in GB**, or let the setup do less at once. |
| Secrets, or the key or token, were not sent | [Save them again](#when-you-have-to-save-secrets-again). |
| No check command is set | Add one under **Check** in the repository. |
| Drafts are open | Change the repository back, publish the drafts or close them with **End sandbox** in their chats, then change it again. Or remove the environment and add it again, which deletes the drafts. |
| A command is too long | Put it into a script in the repository and run that. The setup may have 8 KiB, the start command and the check 4 KiB each. |

If a chat says that the sandbox destination changed, it also says what changed
and what you can do. Mostly you start a new one. **End sandbox** still closes its
draft.

## Work directly on the machine

**The machine is the boundary.** A command can do whatever the user of
Substrate's program can: read and change every file of the user, use the
network, reach what the machine can reach, and use `sudo` where the user may.
That includes the program's own files and the other environments on the machine.
Use a machine that you would hand to somebody who works for you, with nothing
else on it that matters.

- **What gets installed stays.** Commands have the user's real home folder. A
  tool or a cache that one command puts there serves all later ones, in every
  draft and every environment of the machine. So a check can pass because of a
  tool that another draft installed.
- **Commands find what you would find.** They get the environment of the user's
  login shell, read again after each preparation. The checkout of the command
  that runs is always at the same path, so a Python environment or a build cache
  from the setup keeps working.
- **One command at a time** runs in an environment, also with several drafts,
  because all of its checkouts take turns at that path. Preparations and
  commands wait for each other. A check gets a fresh copy of the checkout.
- **Nothing runs on after a command.** Everything that it started ends with it.
  A server for a test belongs into **Start** or into the command that needs it.

### Limits

On Linux with systemd and lingering, a command is held to the environment's
memory and processors, and everything that it started is found and ended.
Elsewhere it has its time limit alone. A process that hides, or one that a
command started as root, can then stay.

### Packages

System packages come from the machine's own package manager: `apt-get`, `dnf`,
`yum`, `zypper`, `pacman`, `apk` or Homebrew. What is there already is left
alone. All but Homebrew need `sudo` without a password. Where the user has none,
the preparation stops and names the command for you to run.

A new machine has few tools, and `mise` is not one of them. On Ubuntu and Debian
many builds need the package `build-essential`, and Node from `mise` needs
`libatomic1`. Install `mise` in the setup:

```sh
command -v mise || curl -fsSL https://mise.run | sh
export PATH="$HOME/.local/bin:$PATH"
mise trust && mise install
```

### Space

On a file system that can share data between copies, such as Btrfs, XFS or a
Mac's own, a draft takes next to no space. Elsewhere it takes the full size of
the checkout with its build output. An environment can then need that size six
or seven times: for the prepared one, one that lies ready, four drafts and a
check.

## The default image

An environment without an **Image** gets Substrate's own. The machine builds it
the first time, which takes some minutes and 1 GB of disk space, and all its
environments share it.

It is Ubuntu 24.04 with Git, a C and C++ compiler, `make`, `pkg-config`, Python
3 with `venv` and `pip`, `curl`, `jq`, `ripgrep`, `unzip`, `zip`, `xz`, `zstd`
and [mise](https://mise.jdx.dev). Commands run as the user `sandbox` with a home
folder of its own.

- **Languages and tools** such as Go, Node or another Python come from `mise`.
  The repository's own mise files are trusted without a question, as its code
  runs in the same container anyway.
- **System packages** have their Ubuntu names.
- **A draft that changes a tool's version** has the new one only if commands can
  reach the internet and run `mise install`. Otherwise the new version comes
  once the change is on the branch.

A newer version of Substrate's program can bring another default image. It
builds that one, prepares the environments from it, and removes the old one when
none uses it any more.

An image of your own can be based on Debian, Ubuntu, Alpine, Fedora, openSUSE or
Arch Linux. Git and the packages that you name are added to it with its package
manager.

What an image of your own has to bring or set itself, compared with the default
one, is this. You do not have to build an image for any of it.

- **`mise`** itself. Substrate's program does not add it, and without it
  `mise install` in the setup fails. Let the first line of the setup install
  mise, or put it into the image.
- **Its folders in `PATH`.** The default image puts
  `~/.local/share/mise/shims` and `~/.local/bin` of the user `sandbox` first.
  Commands need the shims of the user that they run as before the system
  folders. Otherwise they find the system's tools and not the versions that
  `mise` installed. Set `PATH` in the image, or as a variable under
  **Variables** of the environment.
- **Trust in the repository's mise files.** The default image sets
  `MISE_TRUSTED_CONFIG_PATHS=/workspace`. `mise` refuses files that it does not
  trust, and then installs no tools. Set that in the image, as a variable under
  **Variables** of the environment, or have the setup run `mise trust`.

## Work in Agent Substrate

This part is for somebody who runs an [Agent
Substrate](https://github.com/agent-substrate/substrate) cluster, version 1.0.
The machine prepares the environment in Docker, puts the result into a registry
and registers it as an actor template. Each draft gets an actor of that
template, which rests between two commands and takes no memory then. It keeps
its files when it rests, and nothing that ran. A check gets a new actor.

### What it needs

- A machine with Linux and Docker, and the processor architecture of the
  cluster's workers.
- `kubectl-ate` in the `PATH` of Substrate's program, with a kubeconfig that
  reaches the cluster.
- A registry that the machine can push to with `docker push` and that the
  cluster reads under the same name.
- A worker pool with room for at least one command in every environment that is
  busy at once. An actor takes 256 MiB more than the environment's memory. Further
  drafts of an environment use the room that is left beside the commands of this
  machine's other environments. If the machine cannot see how large the workers
  are, an environment runs one command at a time.
- 8 GiB of free disk space on the machine for each preparation. If the registry
  and the cluster are on the same machine, an image is there three times.

If the cluster is on the machine itself, leave the settings empty and the
program finds it. Otherwise open the machine's **Edit → More settings → Agent
Substrate**:

| Setting | If it is empty |
| --- | --- |
| **Kubernetes context** | The current context of the kubeconfig. |
| **Atespace** | One of the program's own. It makes one with a random name and removes it with the last environment. |
| **Image registry** | The one that the cluster names in its ConfigMap `kube-public/local-registry-hosting`, as `kind` clusters do. Reading it takes `kubectl`. Otherwise name one: `<host>[:<port>][/<path>]`, for example `registry.example.com/sandboxes`. Docker Hub does not work. |
| **Worker pools, by label** | Any worker pool. Name labels, for example `workload=sandbox`, if other work has a pool in the same cluster. |

An atespace that you name has to be for this machine alone, as the program
removes templates and actors there that it does not need any more. It makes the
atespace if there is none, and leaves it when it goes.

An environment that says nothing of its size gets half of the largest worker.
One that asks for more than a worker has gets the whole worker.

### Network

**Without internet access**, an actor reaches nothing.

**With it**, commands reach public sites over HTTP and HTTPS, and nothing else.
They find a proxy in `HTTP_PROXY`, `HTTPS_PROXY` and `NODE_USE_ENV_PROXY`. The
machine makes each connection for it, and refuses its own addresses and every
one that is not public: the cluster, the local network and the metadata address
of a cloud. Public addresses of other nodes of the cluster can be reached. curl,
Git over HTTPS, Go, npm, pip and most package managers use the proxy by
themselves. A program that ignores these variables is offline. So are SSH, UDP
and name lookups.

The setup runs in Docker with Docker's network, whatever this setting says.

### What is different from Docker

- **Memory.** When less than 128 MiB is left, the command ends, and the draft
  goes on with its files. If a command takes the rest faster than that, Agent
  Substrate ends the actor. The next command then starts in a new one, without
  build output and without what earlier commands installed. The draft itself is
  safe in both cases.
- **`/tmp` is on disk** and is kept like all other files.
- **There is no limit to the number of processes** but the memory. In Docker it
  is 2048.
- **System calls take longer**, as the workers run gVisor. Git needs a few
  seconds for each command in a checkout of many thousand files.
- **A full cluster makes commands wait** up to two minutes, and then says so.
  The draft and what it built stay.
- **A pause writes what changed.** After a command that wrote gigabytes, the
  next one waits some seconds for that.

### Space in the registry and the cluster

The program asks the registry to delete an image that nothing uses any more. The
image `registry:3` allows that as it comes. The layers go when the registry
collects its garbage, which you have to schedule. A registry that wants a
sign-in for a deletion keeps the images, so give it a rule of its own that
removes old ones.

The nodes of the cluster keep the images that they started. Agent Substrate
removes the oldest when a node's disk is 85% full, unless its
`--image-cache-max-bytes` says less.

### Remove it from the cluster

Remove the environments first. If the machine is gone already, delete what it
left. The file `atespace` in the folder `state` has the name:

```sh
kubectl ate get actors --atespace <name>
kubectl ate delete actor <actor> --atespace <name>
kubectl ate delete actor-template <template> --atespace <name>
kubectl ate delete atespace <name>
```

If it is the cluster that is gone, the program cannot delete an environment's
files, as it has nobody to ask. Choose another place for its commands before you
remove it.

## For the server's operator

The server hands out the program and the script, so a machine needs no other
download. The install command names the address in
[`SUBSTRATE_PUBLIC_URL`](operations.md) and installs nothing while that is not
set.

### Builds for other systems

The server's image has the program for Linux on x86-64 and ARM64. A server that
you build from source hands out the programs in the folder
`SUBSTRATE_AGENT_DIR`. `mise run machine:agent` makes them, and `mise run dev`
finds them there.

The install command needs Linux. A Mac can be reached over SSH if that folder
also has a build for it, in `darwin-arm64/substrate-sandbox` or
`darwin-amd64/substrate-sandbox`.

### How the server and the machine talk

Over SSH the server opens the program's socket, which only its user can open. If
`AllowStreamLocalForwarding` is off, it starts a small helper over the same
connection instead. With the install command the program opens a WebSocket to
the server. It is never silent for longer than 20 seconds, so an ordinary limit
for silent connections does not end it. After a break it comes back by itself
within a minute. A second program with the same token is refused for as long as
the first one answers.

You can also start the program yourself. The channel to its socket is what
identifies the server, and [its routes](../internal/machine/protocol.go) take no
credential, so do not put the socket on a network:

```sh
substrate-sandbox agent --state ~/.substrate-agent/state --socket ~/.substrate-agent/agent.sock
```

### Networks with smaller packets

In many clouds, and behind a tunnel, packets are smaller than the 1500 bytes
that Docker's own network has. Downloads in containers then hang. The program
looks for that and leaves Docker's settings alone: it makes a network of its own
with the right size, `substrate-<agent>-mtu<size>`, and starts every container
there that has network. It removes that network with the last environment that
needs it.

### The records and the API

| In the Console | Record | Values |
| --- | --- | --- |
| Machine | `llm/environmentprovider` | `connect` is `agent`, `ssh` or `worker`. `status` is `waiting`, `confirm`, `connected` or `error`, and `statusDetail` says why. On a connected machine it names the environments there that this server has no record of. `removing` names those that were removed here and are still on the machine. |
| Repository | `llm/coderepository` | |
| Environment | `llm/environment` | `runtime` is `docker`, `host` or `agentsubstrate`. `status` is `preparing`, `ready`, `failed` or `unreachable`, and `statusDetail` says more. `needs` names what a person has to save again: `variables`, `token`, which is also the SSH key, or both. |

- `POST /api/v1/machines/{provider}/token` makes a new install command.
- `POST /api/v1/machines/{provider}/connect` tries a machine now and answers
  with its status.
- `POST /api/v1/environments/{id}/prepare` prepares an environment anew.
- To confirm a machine's key, write its `offeredHostKey` as its `ssh.hostKey`.
- To pause a machine or an environment, set `enabled` to false.
- A machine with environments cannot be removed over the API, and the connection
  of an environment goes with it and cannot be removed alone.
- If the record of a repository is removed, its environments can still be
  renamed, paused and removed. No agent works in them until they name another.

An agent can use an environment once you [grant it the
tools](agent-sandbox.md#register-an-environment).

### Run the tests

The tests of the program run without Docker. These do the same on something
real:

```sh
SUBSTRATE_TEST_AGENT_DOCKER=1 go test -count=1 -v -run '^TestAgentDocker$' ./cmd/substrate-sandbox
go test -count=1 -v -run TestHost ./cmd/substrate-sandbox
SUBSTRATE_TEST_PREPARED_IMAGE=sha256:… SUBSTRATE_TEST_ACTOR_SPACE=sandbox-test \
SUBSTRATE_TEST_ACTOR_REGISTRY=registry.example.com/sandbox-test \
  go test -count=1 -v -run '^TestActorSandboxCluster$' ./cmd/substrate-sandbox
```

The first walks through the life of an environment on a Docker daemon, builds
the default image and installs a package and a tool. The second works directly
on the machine with a home folder of its own. The third needs a cluster and
removes everything again. Its image is the ID of a local one with Git and a user
65532 that owns an empty `/workspace`.

| Variable | Does |
| --- | --- |
| `SUBSTRATE_TEST_HOST_SCOPE=1` | Fails where systemd cannot hold a command to its limits. |
| `SUBSTRATE_TEST_HOST_PACKAGE=ripgrep:rg` | Installs this package for real and looks for its program. It changes the machine and the user's `~/.bashrc`. |
| `SUBSTRATE_TEST_ACTOR_WORKERS` | Picks worker pools by their labels. |
| `SUBSTRATE_TEST_ACTOR_NETWORK=1` | Also tries public sites. The image needs curl for that. |
