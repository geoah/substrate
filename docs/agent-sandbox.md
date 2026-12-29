# Run an approved script in a disposable workspace

The optional `substrate-sandbox` worker is a separate MCP server for one
owner. Install it to let an authorized agent check a calculation, process
a small dataset or run a test in any conversation. Each script starts with an empty workspace. The result carries
an exit code, combined output and a truncation flag. A nonzero exit code
means the command failed even when the MCP request succeeded.

For code work, [search a full repository image](#search-a-full-repository-image)
or [edit a draft](#keep-a-repository-task-across-runs). One Substrate
repository can have several registered environments. Give each connection
a distinct label, tool prefix and bearer. Use the connection id on the tool
card to keep operations together, even when two workers have the same tools.
The worker declares a title and [a line](agents.md#how-a-call-reads) for each of
its tools, and a chat shows those words. A connection keeps the words of its
last refresh. The server supplies the same words for a worker of an earlier
release, which declares none.
The [environment plan](plans/agent-environments.md) covers longer builds,
live service access and warm workers.

This page is about a worker that you set up by hand. If you have a machine and
want your assistant to work on a repository there, read [Let your assistant work
on a machine of yours](machines.md) instead: Substrate then sets the machine up
by itself.

## Configure a sandbox in the console

A worker that runs already is added to the console under **Sandboxes**, beside
the machines that Substrate sets up.

### Use a worker that runs already

A worker with a catalog of its own is a machine too: choose **A worker that
already runs** when you add one. Servers without machines offer only this way.
The owner sets up reusable resources here. An agent selects from the
environments its grants allow.

1. Under **Repositories**, choose **Add repository**. Paste a
   GitHub.com URL such as `https://github.com/geoah/substrate.git` or
   `git@github.com:geoah/substrate.git` and choose the base branch.
   Console shows the HTTPS clone URL and stores the same GitHub identity
   for either spelling. For **Files the agent can change**, choose **Whole
   repository** or **One folder**. A folder path such as `internal/strictjson`
   includes its subfolders. The top-level `.github` folder stays protected.
   The agent can read the whole checkout. Keep secrets out of setup,
   instructions and checks. These fields are agent guidance. The worker's
   image and configured verification command still determine what runs.
2. Under **Machines**, connect a worker and choose **Add machine**.
   Choose **Docker** or **Agent Substrate** to match the runtime already
   running on the workers you select. The list shows configured machines. The operator provisions each worker, its image
   and its approved checkout separately. A worker entering the catalog
   requires explicit grants.
3. Under **Environments**, pair a machine and one of its available
   connections with a repository. Leave the repository empty for scripts,
   desktops or cloud lookups. Each environment has a dedicated connection,
   so its grants, bearer and private storage stay separate. Give agents
   the tools they need on that connection. A **Direct connection** keeps
   its own settings even when a provider lists the worker. **Link provider**
   permanently switches that environment to the catalog. Review its
   checkout, publishing rules and existing chats first.
4. Open the environment to give its commands variables and to set up
   [private checkout access](#private-checkout-access). The worker's own
   token is on its connection. Set a publishing account on the environment
   only when needed. Each publication requires an approval of its own, for
   exactly the revision that goes out.
5. Under **Agent access**, select the connection and grant the agent its
   tools. For a live Git checkout, include `workspace_preflight`,
   `workspace_open`, `workspace_status` and `workspace_close`. Choose the
   tools for reading, editing, checking, publishing and following CI separately.
   A GitHub account alone grants no agent access.
6. Ask the agent for the work. It opens the granted environment whose
   repository fits the request, and the chat keeps it. To decide yourself,
   choose the environment when starting the chat. For example, two environments
   can use the same Go provider with different repositories. The first
   checkout opens a private workspace at the current base commit. A second
   chat or delegated helper gets its own workspace. Each command on a worktree worker gets
   a fresh guest. Use workspace edits to persist changes between commands.

When the catalog is large, the selected environment's permitted tools
start loaded alongside tool search. Searching for other tools can evict
older selections. Search again to reload an operation.

The server checks the current provider, checkout, model restrictions and
tool grants at use. Pausing a provider blocks new work on its environments.
Changing a checkout or runtime requires reviewing the affected environment.
Older servers retain the single connections page.

## Follow work in the console

**Manage → Sandboxes → Activity** shows thread workspaces, requests
waiting for review and approved actions that are starting or running.
Choose **Review in chat** to see the exact action before deciding. The
page follows changes while open. It shows the latest saved update per task
on registered sandboxes. An automatic script appears when the worker
reports its result. The page does not stream terminal output.

Use **Open chat** to return to the conversation. Expand **Developer details**
on a task for identifiers, the last saved result and any reported exit
code.

**End sandbox** discards the selected unpublished checkout and its local
changes. Chat history and recorded results remain. Only the original owner
can do this for a chat bound to an environment. The request checks the
task version, scope, revision, active operations, approvals and watches.
A draft whose check was cut off can be ended too. If the worker may hold
changes that its record does not know of, the first request is refused and
updates the record. A second one then discards them.
Refresh tools after upgrading the worker to enable this action. If cleanup
fails, the worker keeps the draft locked for cleanup. Retry **End sandbox**
after resolving the worker error. Stopping
a turn, closing the browser or archiving a chat leaves the checkout intact.
The worker collects expired drafts on startup and every minute.

## Set up a worker

For a Docker-free setup, see [isolated scripts](#use-the-function-runner-for-scripts)
and [Agent Substrate](#run-a-project-on-agent-substrate).

1. Use a dedicated Linux worker host with Docker and resource limits
   enabled. Prefer a rootless daemon. Keep the worker and its Docker socket
   off the Substrate host. Containers share a kernel, so use a disposable VM
   for untrusted work and keep the host free of production data. See
   [Docker's security guidance](https://docs.docker.com/engine/security/)
   and [run options](https://docs.docker.com/reference/cli/docker/container/run/).
2. Choose a trusted local image with `/bin/sh`, `/usr/bin/timeout` and the
   tools the task needs. Review the image for embedded credentials, volumes,
   startup hooks and health checks. Use the image ID so a tag change cannot
   replace the guest. The worker never pulls images.
3. Build from the repository root. Provision `SUBSTRATE_SANDBOX_WORKER_TOKEN`
   from a secret manager with at least 32 random characters and no spaces.
   Anyone with this bearer can call the worker directly. Give it only to the
   intended Substrate connection.

```sh
go build -o bin/substrate-sandbox ./cmd/substrate-sandbox
export SUBSTRATE_SANDBOX_WORKER_IMAGE="$(docker image inspect --format '{{.Id}}' alpine:3.24)"
bin/substrate-sandbox
```

Prebuilt worker and static actor-guest images are also published from the
[Dockerfile](../Dockerfile) (`sandbox` and `guest` targets) as
`ghcr.io/geoah/substrate-sandbox` and `ghcr.io/geoah/substrate-guest`.

4. To run several workers on one host, give each a distinct
   `SUBSTRATE_SANDBOX_LOOPBACK_PORT`. The default is 8091. This setting
   affects only the local listener. Give each worker its own bearer,
   state directory and connection.
   Forward the worker's `127.0.0.1:8091/mcp` through a local HTTPS proxy
   accessible only to the intended server. Pass the Authorization header,
   disable body and credential logging, and allow 40 seconds per call.
   Never expose the Docker socket through the proxy. For a private address,
   the operator must allow the proxy's IP in the Substrate server's
   [`SUBSTRATE_EGRESS_ALLOW`](operations.md). This setting affects every
   repository on that server. Limit it to a dedicated proxy address.
5. Under **Manage → Sandboxes → Machines**, choose **Connect worker**. Enter the
   worker's HTTPS URL ending in `/mcp` and its bearer token. Refresh tools.
   Read-only mode offers `sandbox_info` alone. Change to **Read and write**
   to offer `run_script` to agents with external tool access. The sandbox
   preset requires approval of the exact script by default. Voice can decline
   a script. To approve, open its card in chat. Review the server,
   script and any data it contains before approving. A custom MCP connection
   to the same URL would use its own policy.

### Register an environment

Under **Manage → Sandboxes → Environments**, link the connection to a
provider, then open **Agent access** to set a separate
[grant per agent](agents.md#work-across-turns). On earlier servers use
**Register environment** on the connection. Choose the agent and select
the actions to allow. This step removes access until you grant it.
Pausing the environment suspends new calls while retaining its grants.
Revoking a grant removes that agent's access. The registration id is the
connection id. Only `ondemand` is enabled. The `persistent` lifecycle
reserves a place for a future host daemon and must remain disabled.

For `run_script`, `workspace_open`, `workspace_check` and `workspace_exec`, you can also
select **Allow in Auto**. That gives a standing approval for the operation
only in chats set to **Auto**, in the chat or as the
[review the agent's new chats start with](agents.md#tool-review). Review the
worker's isolation and data access before enabling it. An explicit required
review on the server
still wins. Publishing, discarding a draft that holds something, starting a
desktop and acting on it still require individual review.

An agent that may open drafts in Auto also ends one that holds nothing there
without a card. That is a draft without an edit or a kept change of a command,
that was never published and in which nothing runs. The server asks the worker,
not the agent, and the worker discards exactly the revision it answered for.
The agent needs `workspace_status` as well as `workspace_close`, and the worker
must offer `idleOnly` on the second. If anything differs or stays unknown, the
card appears. An edit that was undone again still counts as one.

The workspace is created on the first recorded worker operation. Two
calculations in a chat share a workspace record and have separate tasks
and outputs. Each script still starts with an empty directory. A project
draft keeps one task through successive checkpoints and checks. Keeping
a record in Substrate does not extend the worker's file retention.
The other review choices are in [tool review](agents.md#tool-review).

#### Record-backed repository publishing

Each `llm/environment` record can bind its own GitHub project
(`repository`, stored as `owner/name`), base branch (`base`), folder
(`directory`, with `.` for the whole repository), runtime (`docker` or
`agentsubstrate`) and connected account (`githubAccount`). These settings
on an enabled `ondemand` environment govern `workspace_publish` and
`workspace_ci`. Linking the environment to a provider disables the
`SUBSTRATE_WORKSPACE_GITHUB` fallback even if no account is selected. Disabling
the environment or changing its binding invalidates active broker stamps.

An agent whose environment runs on a machine and has no account is told so, and
its request to publish is refused before it reaches you. Choose the account at
**Pull requests** of the environment and start a new conversation.

### Use the function runner for scripts

Set `SUBSTRATE_SANDBOX_SCRIPT_RUNTIME=isolated` to use the Linux function
runner for `run_script`. No image or Docker service is needed for these
calls. The default remains `docker`. A script gets an empty directory
(`$PWD`, `$HOME` and `$TMPDIR`), a clean environment, no network, at most
25 seconds and 12 KiB of output. Missing Landlock or seccomp support fails
the call. The worker never retries a script outside isolation.

Run this worker as a dedicated non-root user with a process reaper, a
private size-limited `/tmp`, and process and memory cgroup limits. Keep
secrets out of the readable system binaries and libraries under `/bin`,
`/usr/bin`, `/lib`, `/usr/lib` and their `lib64` counterparts.
Selecting this runtime only changes scripts. Workspace checks and
desktop sessions have separate isolation requirements.

## Try it

Ask Moss to run a script that creates a file, reads it back and checks the
result. For instance, review and approve a script like this one.

```sh
set -eu
printf '%s\n' oak elm > names
test "$(wc -l < names)" -eq 2
cat names
```

The worker accepts one script of up to 64 KiB at a time. The Docker guest runs as
uid 65532 with no added privileges, Linux capabilities dropped, networking
disabled, a read-only root filesystem and a 128 MiB temporary `/workspace`.
It has one CPU, 512 MiB of memory and a 64-process limit. The guest timer
allows 25 seconds. The worker stops waiting after 30 seconds and requests
container removal on cancellation. It keeps at most 12 KiB of combined
output. The script and its result are part of the conversation history.

A script has no host checkout, GitHub token or deployment credentials.
Include any small input files in the script and check the exit code.
A second call sees none of the first call's files. Disconnect the server
to remove the tools, and rotate the worker bearer to revoke direct access.
The function runner's `SUBSTRATE_SANDBOX` setting is independent of this
worker.

To verify a local image, set `SUBSTRATE_TEST_SANDBOX_WORKER_IMAGE` to its
image ID and run `go test -count=1 ./cmd/substrate-sandbox`. This also tests
the MCP handshake, rejection of malformed inputs and isolation across calls.

## Search a full repository image

For a large codebase, preload the tools and a Git checkout on a dedicated
Docker worker. Each call starts a fresh container directly on the local
image. There is no per-call clone, GitHub token or file-count limit on the
checkout. The image is read-only. Scratch space, time and output have the
same limits as an isolated script. This works independently of draft
storage, including on a worker using the isolated script runtime.

**Grant this only to an agent allowed to read the entire image.** Even
with a draft restricted to one directory, a script here can read all the
source, Git history present in the image and installed files. Use a
separate image for general scripts, draft checks and desktops. Protect
the build context, builder cache, local layers and registry like the
repository. Source or output returned to the model enters the conversation.

### Prepare or reuse an image

An existing image needs a clean, self-contained checkout at an absolute
path outside `/workspace`, owned by uid 65532. It must have a Git origin
of `https://github.com/OWNER/REPO.git`, the exact expected commit,
`git`, `wc`, `/bin/sh` and `/usr/bin/timeout`. The worker overrides the
entrypoint. Everything needed for a read must already exist in the image.
Review the image for volumes, hooks, credentials and tool configuration.

To build one from your own tools image, use the
[preparation script](../cmd/substrate-sandbox/seed/prepare.sh) and
[Dockerfile](../cmd/substrate-sandbox/seed/Dockerfile). Use a trusted
local clone. Verify its remote and revision first. The supplied repository
name sets the origin in the new copy. The script transfers one commit
without local configuration, untracked files or history. Tracked secrets
would still be included. Submodules and Git LFS downloads require
separate preparation.

```sh
project=/srv/checkouts/example
revision=$(git -C "$project" rev-parse --verify 'HEAD^{commit}')
work=$(mktemp -d)
cmd/substrate-sandbox/seed/prepare.sh "$project" "$revision" example/site "$work/context"
docker build --network=none --build-arg TOOLS_IMAGE="$TOOLS_IMAGE" \
  --iidfile "$work/image" "$work/context"
printf '{"repository":"example/site","sha":"%s","image":"%s"}\n' \
  "$revision" "$(cat "$work/image")" > "$work/seed.json"
```

Set `TOOLS_IMAGE` to a reviewed, digest-pinned base with the commands
above. Put language tools and dependencies in that base to keep them
cached across revisions. Move the resulting JSON to private worker
configuration and remove the temporary build context. For an existing
local image, use its `docker image inspect --format '{{.Id}}'` value.
Set `checkout` when the path differs from the default below. The default
process limit is 64. For toolchains with many threads, set `pidsLimit`
to an integer from 1 to 256 in this file. It applies only to containers
running the repository image. Confirm the limit in `workspace_source`.
Scripts still have one CPU, 512 MiB of memory and 128 MiB of scratch.

```json
{
  "repository": "example/site",
  "sha": "<40 lowercase hexadecimal characters>",
  "image": "sha256:<64 lowercase hexadecimal characters>",
  "checkout": "/opt/substrate-source"
}
```

### Enable and verify access

1. Set `SUBSTRATE_SANDBOX_SEED` to the JSON file path. Restart the worker.
   If the same worker offers drafts, both configurations must name the
   same repository. The draft may be at a newer commit.
   Before serving requests it starts an offline guest, checks the checkout
   root, origin and HEAD, counts tracked paths and probes commands on PATH.
   A failed probe prevents startup. The probe never signs in to a service.
2. Refresh tools on the sandbox connection. Select **Read and write**,
   link the environment to the image's code repository and grant
   `workspace_source` to the intended
   agent. Grant `workspace_run` separately if it should request scripts.
   Each script requires the initiating person's approval even in Auto.
3. Ask Moss to read the project's instructions and find a symbol at the
   image revision. `workspace_source` with no arguments returns the
   repository, SHA, image id, file count and commands detected at startup.
   Include `repository`, `sha` and `image` on every subsequent read or
   script. A changed pin fails the call.
4. Pass `list: true` (optionally scoped by `path`) to page through
   tracked repository paths, a repository-relative `path` for a UTF-8 text
   file, a literal `query` for a search, or both to search under a path. Use
   `nextOffset` as `offset` with the same arguments to continue. A symlink
   reads as its stored target. For a script, review the exact pins and
   script, then check the exit code and truncation. Only scratch files under
   `$TMPDIR` are writable in the workspace. The guest has no draft edits.

To refresh, repeat the build at the new commit, update both pins and
restart. Use a new connection and grants for a different project. An image
may lag the branch. Check the live head before relying on its contents.
To exercise the MCP and Docker path locally, point
`SUBSTRATE_TEST_SANDBOX_SEED` at a disposable test configuration and run
`go test -count=1 ./cmd/substrate-sandbox`. The first tracked file must
be plain text with a short nonempty first line.

## Read Google Cloud status through a worker

Set `SUBSTRATE_SANDBOX_GCLOUD` to the path of a private JSON file on a
trusted worker with a dedicated Google Cloud CLI installation and profile.
Leave it unset to omit this tool. An offline image containing the CLI
has no access to this profile. Keep it outside every image build context.

```json
{
  "cli": "/opt/google-cloud-sdk/bin/gcloud",
  "configDirectory": "/var/lib/workspace/gcloud",
  "configuration": "agent",
  "account": "reader@example.org",
  "project": "example-project",
  "cluster": "development",
  "location": "us-central1"
}
```

Use a dedicated worker-owned profile with read access to just the target.
Keep the profile free of impersonation, alternate endpoints, proxy
settings and credential overrides. The operator maintains its sign-in.
Omit both cluster fields to offer only a project read. Refresh discovery
and explicitly grant `workspace_cloud` on a registered environment.
Each call requires the initiating person's review, including in Auto.

The caller copies the exact account and project into the review and
selects `operation` of `project` or `cluster`. A cluster read also needs
the configured name and location. The broker runs only
[projects describe](https://docs.cloud.google.com/sdk/gcloud/reference/projects/describe)
or [clusters describe](https://docs.cloud.google.com/sdk/gcloud/reference/container/clusters/describe).
It checks the returned target and selects status fields. There is no
shell input, token request, cluster credential export, mutation or raw
CLI diagnostic in this tool. When sign-in or access fails, report that
the live state is unknown. Recheck access outside the guest.

## Keep a repository task across runs

A worker can optionally keep one private GitHub draft per conversation,
identity, agent and connection. The worker holds a copy of the base files,
edits, goal, acceptance criteria, progress, check evidence and the next
action. An offline container gets a fresh copy at each check. A run can
end, lose its context or restart without losing the saved draft. Subsequent
work starts by asking for `workspace_status` in the same conversation.

Use a dedicated encrypted volume with a single worker process. The
worker stores source and build bytes in private files on this volume.
Files and command output shown to the agent also enter the conversation.
Keep secrets out of the source tree, prompts, artifacts and logs. Anyone
holding the worker bearer can use the broker directly. Protect it as a
credential for the entire configured project.

1. Install a GitHub App only on the selected repository. Give it Contents
   read access. To enable publishing, give it Contents and Pull requests
   write access, and Checks and Commit statuses read access. With Actions
   read access the agent also sees why a job failed. Avoid workflow
   permissions. Use a separate service to
   atomically rotate its short-lived installation token in a private file.
   The worker reads that file for each request. Neither the worker token
   nor the installation token goes into the guest.
2. Select a pinned image with `tar`, the shell and timeout command above,
   and the project's build tools and offline dependencies.
3. Set `SUBSTRATE_SANDBOX_PROJECT` to the path of a JSON file like this.
   Choose an absolute private directory owned by the worker. Keep the
   token file and configuration outside it.

```json
{
  "directory": "/var/lib/substrate-worker/drafts",
  "repository": "example/site",
  "base": "main",
  "tokenFile": "/run/secrets/installation-token",
  "check": "make test && make package",
  "artifactPath": "dist/site.zip",
  "allowPullRequests": true
}
```

4. Omit `artifactPath` for checks without a build product. Omit
   `allowPullRequests` to disable publishing. Allow outbound HTTPS to
   GitHub's API from the worker. For larger imports increase the MCP
   connection and reverse proxy timeouts to 120 seconds. Restart the
   worker and refresh the tools. Enable **Read & write** only on a
   dedicated sandbox connection. Use the server's deny list to remove
   any operations an agent should never perform.

For a monorepo add `"sourceDirectory": "services/parser"` to the project
JSON (or `"."` for full-repository scope outside `.github`). This is an
existing directory in Git. The separate `directory`
setting remains the private storage path on the worker. The broker walks
and verifies the parent trees, fetches only the selected subtree and
preserves its siblings on publication. Paths stay repository-relative.
For example, use `make -C services/parser test` when that directory
contains a self-contained build. A Docker draft check sees only the
draft files. Use [Agent Substrate](#run-a-project-on-agent-substrate)
when the check needs a full checkout around the editable directory.
It uses its own directory setting.

### From a brief to a reviewed pull request

Ask Moss to fix a problem in the configured project. It can look up the
branch head and check file counts and byte limits with
`workspace_preflight` on the GitHub worker. This read fetches the
listing only. The separate read-only GitHub preset also works for head
lookups. Check the
repository, branch, exact commit, goal and acceptance criteria on the
opening card. Include the exact `sourceDirectory` for a restricted draft.
The broker rechecks the base commit and verifies the Git tree before
persisting it. A different task cannot replace a live draft.

| Operation | What happens |
| --- | --- |
| `workspace_status` | Read the project and the current checkpoint, verification and PR outcome. |
| `workspace_read`, `workspace_diff` | List paths (with optional `glob`), page through UTF-8 text or `startLine`..`endLine` slices, or inspect the patch. |
| `workspace_search` | Search live UTF-8 files in the working copy for a literal single-line query, optionally filtered by `path` or `glob`. |
| `workspace_edit` | Replace one unique substring, write a file or remove it (except the last remaining file) in the private draft. This clears previous verification. |
| `workspace_take` | Bring everything that a helper changed in its own draft into this one, or nothing. The helper's draft ends with it. This clears previous verification, as an edit does. See [Plan, delegate and review](#plan-delegate-and-review). |
| `workspace_checkpoint` | Save completed steps, supporting evidence and the next step. |
| `workspace_check` | Run the configured command and image offline after approval or standing consent. Pass `background: true` for long runs watched automatically via `llm/watch`. Retain the result, and a build artifact by SHA-256 on success. |
| `workspace_exec` | When `"allowExec": true` (and optional `"allowedExecPrefixes"`), run an offline command against current edits without changing check verification. Supports `background: true` with durable watch wakeup. In a [prepared sandbox](#prepare-a-sandbox-with-a-repositorys-tools), `keep: true` takes the files that the command changed into the draft. |
| `workspace_cancel` | Cancel a running background check or command on the task without discarding draft edits or closing the workspace. The conversation that cancelled it is not woken for it. |
| `workspace_ci` | Read GitHub check runs, commit statuses and PR state, plus the newest reviews and comments with `includeReviews: true`. A failed job of GitHub Actions comes with what its log says of why. A published PR is followed without it. Pass `watch: true` with `on` (`ci\|reviews\|all`) and `timeoutMinutes` to follow one again. |
| `workspace_publish` | Review the base, context-bounded patch, title and body in chat. Approving creates a PR or pushes a follow-up commit to an open task PR, with the title as its message. With `retitle: true` the PR itself gets this title and body too. The conversation is told how the PR goes until it is merged or closed. |
| `workspace_close` | Approve deletion of the private draft and artifacts. In **Auto** a draft that holds nothing [ends without a card](#register-an-environment). The remote branch and PR remain. The draft of a merged PR [ends without it](#when-the-pull-request-is-merged). |

Use the current task id and revision on every operation that accesses a
draft. Edits, commands, checkpoints and check attempts advance the revision. A
read, a search, an edit, a command, a check or a checkpoint may also name an
earlier one, as long as no file of the draft changed since. It then works on the
present revision, and an answer with a revision names that. The diff, a
publication, `workspace_cancel` and `workspace_close` take the current one alone,
and so does every call in an `agentSubstrate` template.
A failed or interrupted check requires fresh verification. When a check
fails, read its output, make a targeted edit and repeat the check.
Approval cards for publishing use the worker's context-bounded patch, including
file modes and quoted source lines. The worker recomputes it and refuses
a mismatch. Before it updates a branch or opens a PR, the broker checks that
the base branch still has the commit the draft stands on. The branch may
have moved on since the check, as a busy one does while a request waits for
its approval. If you want something changed first, decline and say what: the
agent goes on with it in the same draft and asks again. The PR starts at the
draft's commit, and its checks run on the merge with the newer base. If the two
conflict, GitHub says so and runs no checks until the conflict is resolved. The
task branch can move between two requests. If it does, inspect it and the PR
before proceeding.

The check is no condition of a publication. The review in the approval starts
with what it came to for this revision: `Verified true` with the SHA-256 of its
output, `Verified false` with one where it failed, and `Verified false` without
one where it has not run to its end, as when its time limit stopped it. The
console says so beside the decision. An agent is told to run the check first, to
ask for an unchecked PR only if you want one, and to say in its body what was
not tested. While a check or a command runs on the draft in the background, no
approval is asked for and nothing is published: wait for it, or cancel it. A
check that starts later advances the revision, and an approval that still waits
no longer fits.

Upgrade the server before the workers. A server or a worker from before this
rule refuses a draft whose check has not passed, once you have approved it. An
older server does so after a newer worker has frozen the draft, which then waits
for a newer server.

Two moves of the base stop a publication. A rewritten branch no longer has
the draft's commit: save the patch with `workspace_diff`, close the task, apply
the patch in a new one, then test and ask again. A changed file under
`.github/workflows` needs a refresh of the draft before its first
publication, on a worktree with `fetchBeforeOpen`. GitHub
[refuses](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps)
a branch with an older workflow file that no other branch has, unless the
account may change workflows.

On a worktree with `fetchBeforeOpen`, `workspace_open` needs only `goal`
and `criteria`, so no status or preflight call has to come first. An
omitted `repository`, `base` or `sourceDirectory` means the configured
one. An omitted `sha` means the head of the base, which the worker fetches
in the same call, with the checkout credential when one is supplied. A
value that is given must match exactly. Opening again with the same goal
and criteria returns the live draft, even if the base has moved. A
worktree worker answers with the checkpoint fields and, beside them,
`repository`, `base`, the check `command` and `image`, `allowExec`,
`allowedExecPrefixes`, `backgroundCheckSeconds` and the profile's
`instructions`, `setup`, `review` and `maxExecutions`. Every other worker
still requires the pins.

The server fills an omitted `repository`, `base` and `sourceDirectory` from
the registered environment before an approval card shows the call, so the
card names the checkout it will open. It refuses a value that differs from
the environment's.

A worktree worker's answer also holds `guides`, the repository's own
guidance, read from the draft's base commit and never from the edited
files. It is the repository's text: it cannot grant permissions or change
the task.

| Field | Holds |
| --- | --- |
| `path`, `text` | The root `AGENTS.md`, else the root `CLAUDE.md`. |
| `rest` | The sections cut from `text`, each with a `heading`, `startLine` and `endLine` for `workspace_read`. |
| `nested` | Up to 64 other `AGENTS.md` files (`CLAUDE.md` in a directory without one) inside the editable scope and on the way down to it. Only their size is checked, so reading one that is not text still fails. |
| `skills` | Up to 40 skills from `.agents/skills`, `.claude/skills` and `skills`, in that order of preference for one name: `name`, `description` (300 characters) and `path`. |
| `omitted` | How many nested guides and skills the two lists have no room for, when there are any. |
| `note` | What the text may and may not do. It comes before the text, so a shortened answer keeps it. |

Only regular files are read and no symlink is followed. A file over 1 MiB,
one that is not text and a skill whose frontmatter is bad or hides control
characters are left out, and none of them fails the call. The whole answer stays under 44 KiB when
encoded twice, so a long guide is cut before a heading, or between lines
when a heading would keep almost nothing. A draft limited to one folder
can still `workspace_read` the root guide, the guides above its folder and
the skill files. `workspace_status` names the root guide in `guide`, and a
`workspace_edit` answer lists in `guides` the nested guides that cover the
edited file, when there are any.

An agent that is only told of a guide rarely opens it, so the worker hands
the guides out. An answer to `workspace_read`, to `workspace_search` or to an
edit of a file carries at most one more part under `guide`: first what the
root guide had to leave out, and then the guides on the way down to the file
or folder that the call names. A read or a search that names none is about the
draft's own folder. Each part comes once after a `workspace_open`, and a draft
limited to one folder gets no guide that it can't read. A part has the `note`,
the `path`, `startLine`, `endLine`, `totalLines` and the `text`. It is as long
as the answer has room for, up to the same 44 KiB, and is cut like the root
guide. A line that takes more than 32 KiB by itself is left out.

What the agent reads of a guide by itself is not sent again, unless the draft
has changed the file. A guide that changed with a refreshed base comes as a
new one. The worker keeps all this in memory, so after its restart the guides
come once more.

The server names a part by its `path` and lines, without the `text`, in two
cases: when an answer is over the agent's `maxToolResultBytes` or the
connection's `maxResultBytes`, and when a long run drops an older read to fit
its context. The name comes first in the answer, so one that is over the limit
all the same is cut behind it.

A base that only moved on needs no refresh, unless its workflow files
changed. When the PR conflicts with it, or the change needs what landed
there, keep the same task on a worktree with
`fetchBeforeOpen`. Read `workspace_status`, then call `workspace_edit` with
only `task`, `revision` and `refreshBase` set to the SHA returned by
`workspace_preflight`. Resolve any pending publication first. The worker
stages a second checkout, carries over edits where upstream is unchanged,
and skips changes already applied upstream. If staging fails, the original
draft is still available. A successful refresh consumes one edit, clears
verification and leaves the remaining budgets and expiry in place.

For every path in `conflicts`, compare the earlier patch
(`workspace_diff` with `previous=true`) with the upstream file
(`workspace_read`). Use `workspace_edit` to resolve it or explicitly
choose upstream with `path` and `keepBase=true`. Checks remain blocked
until all paths have a decision. Run `workspace_check`, inspect the
current diff and request fresh approval. For an existing open PR, the
review includes its number, prior head and old and new base commits.
The broker appends a merge commit to that same branch without force.
A rewritten base or unexpected branch head stops the update.

An interrupted publication freezes the draft's patch until the broker knows
that GitHub has it. Publish again to finish it: that needs its own approval,
keeps what GitHub has of the first try and makes the rest. The title and body
may be other ones. An open PR of the first try gets them, in place of what
somebody wrote there since. A commit that is there already keeps its message,
and a follow-up still leaves the words of the PR alone. Where the server
publishes, `workspace_ci` reconciles too, without writing to GitHub. That is
the way for a follow-up whose PR was merged or closed meanwhile, which a new
try refuses. Either way the broker verifies the exact parents and
tree against the frozen delta. A different head or patch leaves the draft
frozen. Older pending attempts without a digest support inspection only
through CI. Check the remote state before any further action on those.
The broker finds `substrate/<task id>` and existing PRs before writing. Once confirmed open,
further edits push follow-up commits onto the same branch instead
of opening a second PR. A follow-up leaves the PR's title and body as they
are, unless it is published with `retitle: true`. That also works for the
revision that the PR has already, without a commit, and replaces what somebody
wrote there on GitHub. Without it, publishing such a revision again changes
nothing. If the commit goes through and the edit fails, the answer says so, and
publishing that revision again with `retitle: true` repeats the edit alone. The
broker never updates a branch or a PR that has commits from
outside the task, and never reopens a closed PR. Check GitHub for subsequent reviews, or read
`workspace_ci` with `includeReviews: true`.

#### When the pull request is merged

The server sees the merge of a PR that it
[follows](agents.md#following-a-pull-request). It then has the worker discard
the draft, without an approval, and the conversation can open one for its next
change. The agent must be allowed `workspace_status` and `workspace_close`, and
the worker must offer `idleOnly` on the second.

A draft stays while it may hold anything that was not merged:

- it was edited or checked since its publication, or a command in it was
  cancelled, ran out of time or kept its changes
- something runs in it, or its last publication is not confirmed
- the merge lacks its last publication, which arrived too late

So does the draft of a PR that was closed without a merge, and one whose worker
was away at that moment. Each ends at its deadline or with `workspace_close`.
The message that tells the conversation of the merge says whether the draft
ended, and [how the checks stood](agents.md#following-a-pull-request).

`workspace_ci` still answers for a draft that ended this way. The server reads
the PR from GitHub itself and writes nothing. It answers only the person, the
agent and the conversation that had the draft, over the same connection and
while that is bound to the same repository. Where it cannot read the PR again,
it says what the watch last read of it.

### Limits

- Up to 16 live drafts per worker. The default expiry is 24 hours after opening.
  A catalog binding with `threadIdle` may keep an idle draft for
  [up to 720 hours](#share-an-offline-image-across-repository-profiles).
  The worker collects expired files on startup and every minute. Changing
  the connection credential or the project configuration can make a
  draft inaccessible before expiry.
- The editable snapshot holds up to 8,192 regular files at 1 MiB each and
  16 MiB total. Symlinks,
  submodules and unsafe paths are refused. Edits are text only with at
  most 64 KiB of replacement text. A complete review must fit in 192 KiB.
- A draft allows 256 edits, 24 checks and five publication attempts.
  Docker checks use the disposable guest limits above. Build artifacts are
  limited to 8 MiB. Expiry and counters survive a restart. Normal chat
  budgets and daily spend controls still apply to each run.
- A separate [large-result reader](plans/agent-evidence.md) can filter,
  page and join remote reads in the current run. Save conclusions and
  source references in checkpoints. Temporary handles expire at run end.

### Large repositories with Git worktrees

For repositories that exceed the 16 MiB snapshot ceiling or contain large
binary assets, symlinks or submodules, configure `worktree` in the project
JSON instead of fetching snapshots over the GitHub REST API. The worker
maintains a bare Git mirror and checks out one detached worktree per
conversation. For Docker, run the worker on a host with Git and the Docker CLI, connected
to a local Docker daemon that can mount the worker's task directory. The
stock worker image lacks these tools. Pin a local guest image with
`/usr/bin/timeout`, `/bin/sh`, the toolchain and any dependencies needed for
an offline build. For a private VM, select the
[Agent Substrate worktree runtime](#live-worktrees-on-agent-substrate).

```json
{
  "directory": "/var/lib/substrate-worker/tasks",
  "sourceDirectory": ".",
  "repository": "example/monorepo",
  "base": "main",
  "tokenFile": "/run/secrets/fetch-token",
  "check": "go test ./...",
  "allowPullRequests": true,
  "allowExec": true,
  "worktree": {
    "mirror": "/var/lib/substrate-worker/mirrors/monorepo.git",
    "remoteUrl": "https://github.com/example/monorepo.git",
    "fetchBeforeOpen": true,
    "brokerPublish": true,
    "cpus": "2",
    "memory": "2g",
    "pidsLimit": 256,
    "timeoutSeconds": 90,
    "backgroundSeconds": 900
  }
}
```

- `mirror` is a bare Git repository outside `directory`. A single-project
  worker can initialize a missing mirror under a private existing parent
  when both `remoteUrl` and `fetchBeforeOpen` are set. Catalog workers
  require preprovisioned storage for each binding. When
  `fetchBeforeOpen` is true, `workspace_preflight` refreshes `refs/remotes/origin/<base>`
  before returning the live SHA. Opening a new task fetches again and refuses a
  stale pin. An existing task keeps its original commit until closed or expired.
  Give the mirror the whole history of the base branch. A fetch may take a
  minute, and in a shallow mirror it loads the old history again once a branch
  from before the mirror's first commit merges. The worker logs what Git said
  about a fetch that failed.
  For HTTPS remotes, an optional `tokenFile` is
  supplied to `git fetch` via ephemeral environment configuration and never
  written to disk or argv.
- `brokerPublish: true` uses Substrate's record-backed `llm/environment` GitHub
  account for `workspace_publish` and `workspace_ci`, so the worker holds no
  PR-writing credential. Leaving it false uses `tokenFile` directly.
- On Docker, each `workspace_check` and `workspace_exec` (including `background: true`
  with durable watch callbacks and `workspace_cancel`) runs in a fresh offline
  Docker container (`--network=none`, `--read-only`, `--cap-drop=ALL`,
  `--user=65532:65532`) with the worktree bind-mounted read-only at
  `/workspace` and `/workspace/.git` shadowed by `/dev/null`. The guest can
  read the **whole repository**, even when `sourceDirectory` limits the file
  tools and publication. The home directory and build cache are disposable,
  with no shared writable host cache. A project that
  [prepares its sandbox](#prepare-a-sandbox-with-a-repositorys-tools) gets a
  full checkout instead.
- `timeoutSeconds` bounds a command that the agent waits for: 5 to 600, and 90
  when unset. `backgroundSeconds` bounds one in the background: 30 to 3600, and
  900 when unset. Agent Substrate allows 900 at most. The answer to a background
  run gives its `limitSeconds`, and the server follows the run for that long.
  For a run that waits in line, that includes the hour that it may wait.
  A worker with a catalog does not stop a command at `timeoutSeconds` that has a
  [prepared sandbox](#prepare-a-sandbox-with-a-repositorys-tools): it
  [goes on in the background](#share-an-offline-image-across-repository-profiles)
  up to `backgroundSeconds`.
- Reads, searches and edits run on the broker host, reject symlinks, binary
  files, path traversal and `.github/` edits, and work regardless of total
  repository size. Edits under submodules are refused. New files in this private
  checkout are included in the review even when Git ignores them. Check the
  review before approving publication.
- The worker compares a digest of the changes before and after each successful
  check and at review and publication. If the files change, run
  `workspace_check` again. Publication emits a compact `githubDelta` carrying
  only modified, added and deleted regular files. Unchanged symlinks (`120000`)
  and submodules (`160000`) are preserved intact by root delta publishing.

#### Run the offline checkout test

`TestWorktreeLocalCheckout` in `cmd/substrate-sandbox/checkout_test.go` is an
opt-in check of the worktree flow against a local clone. It needs Git, a local
Docker daemon and a pinned local Go image. It skips when
`SUBSTRATE_TEST_WORKTREE_CHECKOUT` is empty. Once that is set, an absent or
invalid package or image fails the test. It uses no remote, GitHub credential
or push, and leaves the source checkout alone.

```sh
export SUBSTRATE_TEST_WORKTREE_CHECKOUT=/path/to/substrate-checkout
export SUBSTRATE_TEST_WORKTREE_PACKAGE=./internal/strictjson
export SUBSTRATE_TEST_WORKTREE_GO_IMAGE="$(docker image inspect --format '{{.Id}}' example/go-offline:1.27)"
go test -count=1 -v -run '^TestWorktreeLocalCheckout$' ./cmd/substrate-sandbox
```

- The checkout must already have a local `refs/remotes/origin/main`, for
  instance from `git fetch origin main`. The test reads that ref only, makes a
  disposable bare mirror that shares the checkout's object store and pins its
  `main` to that commit. Nothing is fetched during the test.
- The package must be repository-local (`./dir/name`) and the image must be
  an ID, not a tag. The test runs `go test -count=1` on that package in the
  guest, so the image needs the toolchain and offline dependencies.
- The test preflights and opens a task, searches and edits two probe files,
  starts a background `sleep 60` and cancels it, then runs the check and
  confirms the diff is verified, lists the probe file and names the base SHA.
- It then closes and reopens the store, as a worker restart would. The
  verification, last result and task revision must survive and the diff must
  be byte for byte the same.
- Finally it closes the task and confirms the private checkout directory is
  gone. The temporary mirror and state directory are removed with the test.

### Prepare a sandbox with a repository's tools

A read-only checkout without Git runs a compiler and its tests. It cannot run
a formatter, a generator, a linter that compares with the base, or tests that
need a database. On Docker, `prepare` gives commands and checks an ordinary
checkout instead, in an image that already holds the repository's tools,
dependencies and warm build caches. Add it to `worktree` in the project JSON,
or to a repository profile in a [catalog](#share-an-offline-image-across-repository-profiles):

```json
"prepare": {
  "command": "mise install && go mod download && go build ./...",
  "inputs": [".mise.toml", "go.mod", "go.sum"],
  "exclude": ["media/raw"],
  "start": "pg_ctl --wait --pgdata /home/sandbox/postgres start",
  "minutes": 45
}
```

| Field | Holds |
| --- | --- |
| `command` | A shell script that runs once, with network, over a clean checkout of the base branch. Up to 8 KiB. |
| `inputs` | Up to 64 files and folders. A change to one of them on the base branch calls for a new image at once. |
| `exclude` | Up to 16 folders that no command sees, such as large media. Git still lists their files, and a draft cannot change them. |
| `start` | A shell script that runs before every command, offline and for a minute at most. It can start a database. |
| `minutes` | How long `command` may take: 30 when absent, 180 at most. |
| `network` | The Docker network that `command` runs in: `bridge` when absent, never the host's own. |

**The worker makes the image itself.** It runs `command` in a container of the
environment's image and keeps the result with `docker commit`. It looks at the
base branch after every fetch and once a minute, and fetches once an hour when
`fetchBeforeOpen` is set. It makes a new image when the command, the
environment's image, the excluded folders or an input changed, and once a day
while the branch moves. A worker prepares one repository at a time. It tries a
failed preparation again after 15 minutes, and waits twice as long after each
further failure, up to six hours.

The command runs code from the base branch with network access, as an ordinary
build on a CI machine does. The worker gives it no credential and no draft. On
Docker's default network it can still reach what the host can: the local
network, and on a cloud machine the metadata address, which may hand out that
machine's own credentials. Fence the machine, or name a Docker network with
filtered egress in `network`.

**What the command leaves untracked stays**, such as a Python environment that
the repository's `.gitignore` does not name. Git ignores it from then on, by its
topmost folder or file, so it is no part of a draft. A file that Git tracks is
put back to what the base branch has, and `prepared.note` names it. The note
also names what was removed because the `.gitignore` asks Git to see it.

**Each draft has a container of its own**, without network and with nothing of
the host mounted. The draft goes in as a Git pack. `HEAD` is the base commit,
the draft's edits are staged, and the history is there as far as the mirror has
it, so `git diff`, `git log` and tools that compare with `origin/<base>` work.
Give a repository whose checks read the history a mirror that is not shallow.
Before each command the checkout is put back to the draft. Build output that
Git ignores stays, and so does what a command wrote outside of the checkout.
Nothing runs on between two commands. If `start` fails after earlier commands,
the draft gets a new container without what they left.

Commands run as user 65532 without capabilities and can write to the whole
container. The environment's `cpus`, `memory` and `pids` hold for it, and
`/dev/shm` takes from the same memory. A command may trace other processes of
its own, as debuggers and tests of process sandboxes do. A whole test suite
needs more than the default 15 minutes: raise `backgroundSeconds`.

- `workspace_exec` runs its command in `bash`, or in `/bin/sh` where the image
  has no `bash`. A step that fails does not end it, and its exit code is the
  last step's. The check and the profile's own commands run in `/bin/sh` and
  end at their first failure.
- `workspace_exec` names the files that a command changed. With `keep: true`
  it takes them into the draft if the exit code is 0, all or none, by the
  rules of `workspace_edit`: text files up to 1 MiB, inside the editable
  scope and outside `.github`. This counts as one edit and clears the
  verification.
- `workspace_check` runs in a new copy of the image, so nothing that an earlier
  command left has a part in its result. The copy is gone afterwards, with any
  log that the check wrote, so print what a reader needs. A check that changes
  files of the draft fails, because what passed is not what would be published.
- An answer holds the first 8 KiB and the last 24 KiB of the output. The
  worker's own remarks begin with `[sandbox]`. A command can print such a line
  too, so go by the answer's `exitCode`, `phase` and `verified`.
- `workspace_open` and `workspace_status` answer with `prepared`: whether an
  image is `ready`, its `commit` and `preparedAt`, the folders `excluded`, and
  a `note` when something is missing. Without an image, commands and checks are
  refused before they count. Reading and editing work all the same.
- If a draft's base asks for another image than there is, the newest one stands
  in, and every answer says so.
- A change to `prepare` leaves open drafts as they are. A change to the check,
  the environment's image or a limit such as `backgroundSeconds` does not: the
  worker refuses the drafts from before it. Publish or close them first.

The environment's image needs `/bin/sh`, `/bin/sleep`, `/usr/bin/timeout`, Git
2.34 or newer, a user 65532 with a home directory, and an empty `/workspace`
that this user owns. `docker commit` leaves out what lies in a declared
`VOLUME`, so keep a prepared database elsewhere.

A preparation needs 12 GiB of free disk space, and a command is stopped when
less than 1 GiB is left. The containers of all drafts are removed then. The
worker keeps the newest image, one older image while a draft needs it, and the
containers of the four drafts that ran a command last, each for a day at most
and only while 12 GiB are free. It looks at the disk with its drafts and at
Docker's. Inside a container of its own, or with Docker in a virtual machine,
it may see the first alone.

Its images and containers carry the label `dev.reamde.substrate.worker` with a
name made from the workspace directory. Give each worker that shares a Docker
daemon a directory path of its own, and remove what has the label after you
take `prepare` out.

#### Run the prepared sandbox test

`TestPreparedSandboxDocker` runs this against a real Docker daemon with a small
repository that it makes itself. It is skipped while
`SUBSTRATE_TEST_PREPARED_IMAGE` is empty. Set that to the ID of a local image
that meets the needs above. The test uses no network and removes its images
and containers.

### Live worktrees on Agent Substrate

Use the same Git setup and tool grants as for Docker. Build the static
Linux guest binary as `guest` and use the [worktree Dockerfile](../cmd/substrate-guest/Dockerfile.worktree)
with an offline toolchain. The image needs no checkout. In an immutable,
network-denied template, set `WORKSPACE_DIRECTORY` to the project's
`sourceDirectory` (default `.`) and `WORKSPACE_CHECK` to its exact check.
Enable `WORKSPACE_ALLOW_EXEC=true` only if commands are allowed.
The guest starts as root and drops to UID 65532 to run the command.
Keep the actor endpoint private and give the template its own CPU and
memory limits.

Add this object **inside** `worktree` in the example above. Set the
digest to the template's guest image. Keep `fetchBeforeOpen`,
`remoteUrl` and `brokerPublish` enabled. For a catalog, add the same
object to the worker environment and match its image digest.

```json
{
  "agentSubstrate": {
    "cli": "/usr/local/bin/kubectl-ate",
    "apiTokenFile": "/run/workspace/api-token",
    "context": "kind-kind",
    "atespace": "builds",
    "template": "go-worktree",
    "image": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
  }
}
```

The broker keeps the worktree across turns and sends a bounded source
snapshot to a disposable guest for each command. It excludes Git metadata,
rejects unexpected local changes and keeps checkout credentials on the
worker. The guest can read the entire repository. Keep secrets out of
source files. Archive limits are 256 MiB compressed, 512 MiB expanded,
50,000 entries including the initial `request.json` control entry and
64 MiB per file. The root path `request.json` is reserved. Only regular
files and internal relative symlinks are supported. A worker restart
reclaims interrupted actors without repeating their commands.

The separate top-level `agentSubstrate` setting below remains available
for older, image-pinned projects. Use a new storage directory when changing
modes. Finish or close existing drafts first and refresh the connection's
tools after switching. If you already refreshed on a server that dropped
the runtime, refresh again after upgrading the server. Check that the
environment appears under Agent Substrate in the new conversation picker,
preflight reports the current branch head and a second thread opens a
separate checkout.

### Share an offline image across repository profiles

Set `SUBSTRATE_SANDBOX_CATALOG` to a private JSON file and
`SUBSTRATE_SANDBOX_REALM` to the worker's trust domain, here `personal`.
This selects the worktree tools only. Leave the catalog unset to keep the
single-project worker. The normal TLS and listening rules still apply.

An environment supplies a pinned local image and resource limits. Bake the
toolchain and offline dependencies into the image before use, or let the
worker [prepare them](#prepare-a-sandbox-with-a-repositorys-tools) for each
repository. A repository
profile names the branch, editable scope, check and guidance. The worker
returns the guidance in `workspace_status`. It never executes the setup,
instructions or review text. A binding selects one permitted pair and gives
it a private directory, mirror and endpoint.

```json
{
  "environments": {
    "go": {
      "realm": "personal",
      "image": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      "repositories": ["example/widgets"],
      "cpus": "2",
      "memory": "2g",
      "pids": 256
    }
  },
  "repositories": {
    "example/widgets": {
      "realm": "personal",
      "environments": ["go"],
      "base": "main",
      "scope": ".",
      "instructions": "Read AGENTS.md before editing.",
      "setup": "The image includes Go. Dependencies are vendored.",
      "check": "go test -mod=vendor ./...",
      "review": "Check the tests and inspect the entire patch.",
      "maxExecutions": 20
    }
  },
  "bindings": {
    "widgets": {
      "environment": "go",
      "repository": "example/widgets",
      "directory": "/var/lib/substrate-worker/drafts/widgets",
      "mirror": "/var/lib/substrate-worker/mirrors/widgets.git",
      "tokenFile": "/run/secrets/widgets-worker",
      "threadIdle": true,
      "draftHours": 168,
      "exec": true,
      "publish": false
    }
  }
}
```

Replace the example image ID. An environment whose commands run on the
[machine itself](machines.md#work-directly-on-the-machine) says
`"runtime": "host"` in place of `image`, and its repository profiles need a
[`prepare`](#prepare-a-sandbox-with-a-repositorys-tools) block. Create a private directory (mode 0700) and
a separate bare Git repository for each binding. Keep secrets outside both.
Use a distinct random bearer token of at least 32 characters per endpoint.
For private repositories, choose one [checkout credential](#private-checkout-access).
The worker fetches the configured branch from GitHub before opening a draft.
For up to 16 bindings, list each pair on both sides and keep all three
realm values equal. Run different trust domains on separate hosts with
independent storage, credentials and model access.

A draft runs one command at a time, and several drafts can run theirs at once.
The first command of a binding always runs. A further one runs when Docker's
machine has room for it by the environment's `cpus` and `memory`, beside the
commands of all bindings of this worker. Opening, reading and editing a draft
never wait for another one's command.

A check or a command in the background that finds no room waits in line. It
starts by itself, first come, first served, and the conversation is told when it
ends. Its answer and `workspace_status` say that it waits and how many are
before it, and until it starts it counts as no attempt. `workspace_cancel` takes
it out of the line. After an hour in line, when the worker restarts, or when a
machine's environment gets other commands than its secrets were for, the
conversation is told that it did not run, and the draft is as before. In the
foreground a check waits up to 40 seconds, and a command is refused at once. A
binding has at most four in line, and refuses what comes then.

In a prepared sandbox, a check or a command in the foreground that takes longer
than `timeoutSeconds` is not stopped. It goes on in the background from there,
with the same rules as one that started so, and the answer of the call says it.
The conversation is told when it ends. If the call is stopped before, so is the
command.

Set `"commands": 1`, or another number, in the environment to allow fewer. Do
that when Docker itself runs in a container with a limit, as in Kubernetes:
Docker then reports what the whole node has. On the machine itself, in an
`agentSubstrate` template and on a worker for a single project, one command runs
at a time. The last two have no line: a command in the background is refused
there while another one runs.

Register the endpoint (here `/widgets/mcp`) with its own credential and
grant the agent only the tools it needs. The worker cannot select or
authorize the agent's model. Keep publishing disabled until the server
has a matching GitHub binding and approval policy. With `publish` enabled
the server publishes the approved delta. The guest has no GitHub token.

A positive `maxExecutions` caps command attempts per draft, including
interrupted commands. Checks have a separate limit. After a restart, read
`workspace_status` before retrying. An interrupted command requires a new
check. If the base was rewritten, preserve the patch and test it in a new
task before seeking approval again. If publication was already dispatched, use
`workspace_ci` to reconcile the original pull request first, or publish again.

With `threadIdle: true`, new drafts expire after `draftHours` of
inactivity: a whole number from 24 to 720, and 24 when absent. The worker
refuses to start with a `draftHours` outside that range or without
`threadIdle`. A changed edit or checkpoint, successful command or verified
check renews the deadline. Reads, status polls and failed commands leave
it unchanged.

A confirmed publication renews the deadline too, and later work on that
draft renews it as before. A publication that is pending or uncertain is
never renewed. Turning on `threadIdle` does not extend a draft opened
without it. A draft opened with it takes a changed `draftHours` at its
next successful work, and a shorter value never brings a deadline forward.
Check the reported expiry before leaving work unattended.

A binding holds 16 drafts. When all are taken, opening another discards
one draft whose pull request is confirmed and which has not been edited or
checked since: one with a closed pull request first, then the one that
would expire first. Its branch and pull request stay. When every draft
holds something that is not on a pull request, opening is refused until
one is closed.

### Private checkout access

Choose what reads the one repository and nothing else: an SSH key that is a
[deploy key](machines.md#a-private-repository) of it, without write access, or
a read-only GitHub token. Either set `fetchTokenFile` on the worker, which takes
a token, or enable `allowCheckoutToken: true` on its catalog binding, which
takes both. The latter requires a trusted worker with an HTTPS
streamable HTTP connection and bearer authentication. Refresh its tools,
link the matching code repository and provider, then open the environment
and choose it under **Private repository access**: one saved on the
**Secrets** page, or a new one. The server stores it sealed and pins the
worker connection. Start a new chat after adding, replacing or removing
it, and after choosing another [secret](secrets.md). A new value of the
same secret needs none.

A worker says itself that it takes an SSH key. An older one goes on with
tokens, and the server refuses to save a key for it. Update the worker and
refresh its tools first. To fetch with a key, the worker needs a way out to
`github.com` on port 22 or `ssh.github.com` on port 443.

On an explicitly selected environment, the broker sends the credential to
that worker for preflight, opening the checkout and rechecking the base
before publication. The worker verifies the repository, base and scope
and passes it to Git fetch only. The guest, tool arguments and
conversation never receive the credential. The operator must trust the
worker host and its local Git configuration. Remove the key or token in the
console to stop using it, and delete it at GitHub to invalidate it.

### Environment variables

An environment can give its commands variables. Each has a name and either a
plain value or one of your saved secrets. Only a person can set them:

```json
{
  "variables": [
    { "name": "TEST_REGION", "value": "north" },
    { "name": "REGISTRY_TOKEN", "from": "registry-token" }
  ]
}
```

The next command has a changed value. A command that waits in line keeps the
values that it was accepted with, and `workspace_cancel` takes it out of the
line. On a machine it does not run with a secret value after a change of what
commands run or run in. An environment takes up to 64 variables, 32 KiB in all.
`PATH` can be set. These cannot, because the sandbox or its shell sets them:
`HOME`, `PWD`, `OLDPWD`, `USER`, `LOGNAME`, `SHELL`, `TMPDIR`, `_`, `IFS`,
`OPTIND`, `PPID`, `UID`, `EUID`, `SHELLOPTS`, `BASHOPTS`, `BASH_VERSINFO` and
names that begin with `SUBSTRATE_`.

A secret has to differ from ordinary words, or every text with that word would
be hidden and refused. It needs 8 characters, or 16 if it has only letters. Enter
a shorter one as a plain value, or use a longer random one.

The secrets go to the connection for which you saved the variables. If its
address or credential changes, commands fail until you open the environment and
save its variables again. A change of the provider, repository, branch, directory
or runtime needs the variables in the same save. Only a conversation that has
this sandbox open can run its commands.

Commands, the check and the start command of a prepared sandbox get them. The
setup command of a worker's own `prepare` does not. The agent learns the names.
Where a command prints a secret value, the answer has the name instead, such as
`[REGISTRY_TOKEN]`. Of a value with several lines, a line of 24 characters or
more is hidden by itself too. A changed file, a title or a body with a secret
value is not published. A path that the repository already has can stay.

**Commands can read the variables, and a command with network access could send
one away.** The worker finds a value that is printed as it is, not one that a
command encodes first. Use secrets with the least access that does the job.

The approval card of a command, a check or a publication names the variables that
go with it, the secret ones apart. If the environment changes before you approve,
the call does not run and the agent has to ask again. If it moved to another
machine or its checkout changed, start a new conversation.

After a secret gets a new value, a file that a command wrote earlier may still
hold the old one, and an open sandbox then shows it. Revoke the old value where
it came from.

Where commands run [directly on a machine](machines.md), other programs of the
same user can read them too.

The worker has to come from a catalog, run commands in Docker or directly on the
machine, and be reached over HTTPS with its bearer token. A proxy in front of it
must let through 64 KiB of request headers. An older worker does not take
variables, and commands then fail with a message that says so. Update the
worker, then refresh its connection.

`TestVariablesDocker` checks this against a real Docker daemon. It needs the
image of [the prepared sandbox test](#run-the-prepared-sandbox-test).

### Plan, delegate and review

A conversation works in one environment. You choose it when the chat
starts, or the agent opens the one a request needs. Either way the
conversation is bound to its repository, branch, directory and connection.
Choose **No sandbox** for work that only needs records. When the owner sets
`allowedModels` on `llm/environment`, use exact entries such as
`openai:gpt-6.2-sol`. A restricted environment is available only to a
conversation bound to it, and the agent can open it only while it runs on
an allowed model. The server checks every model call, including
helpers. A changed destination or model policy requires a new conversation.
Removing a grant takes effect on the next tool call.

**Plan only** allows record queries, owner skill lookups and conversation
plans. Send a new message with an execution setting to act on the plan.
Keep the plan's name and goal when updating its steps. Record waiting
steps and evidence on the existing plan. A different request needs a new
name.
Stopping a run preserves prior changes and approval decisions.

To add a procedure, create an active `llm/instruction` for the desired
agent. Set `skill` to a short description, `text` to the full procedure,
and optionally `environment` to its binding. For example, describe a
release checklist and put the specific verification steps in the text.
A new conversation indexes matching descriptions. The agent retrieves
the current procedure with `threadtask`, operation `skill` and the
instruction id as `name`. Retiring it prevents another lookup. Previously
read text remains in history. Instructions cannot grant permissions.

Moss can assign independent work to `assistant/helper`. Each call starts
a separate thread and draft unless it explicitly resumes its own thread.
Helpers work in the background, four at most in one conversation. A helper
whose call waits for your approval goes on by itself once you decide, and Moss
hears from it when it is done. What you say with a no goes to that helper.
For sandbox work, grant that agent only the required status, preflight,
open, read, search, edit, check, command and diff tools on the selected
connection. With `workspace_exec` a helper runs single tests while it works and
the configured check once at the end. A grant that you made before assistant
version 56 does not have that tool. No helper can publish.

`workspace_take` brings what a helper did into the draft of the agent that
called it. It takes the id of the helper's thread, which the helper's result
names, and moves the whole draft: edits, new and deleted files and executable
bits. It needs no approval, because nothing leaves the sandbox, and a chat in
which every edit asks also asks here. The draft gets a new revision and has to
be checked again, on the whole.

- A file that both drafts changed is merged line by line against the version
  that the helper started from, so the two can stand on different commits of
  the base branch.
- Where a file does not fit, nothing is taken. The answer names the files and
  shows what the helper changed in them. The caller settles them in its own
  draft and calls again.
- The helper's draft ends with the take, also one in which the helper changed
  nothing. While a command of that draft runs or waits in line, the take is
  refused.
- Only a helper that this conversation called can be named, and only when it
  has answered. One that waits for your approval has not: it goes on in its
  draft after you decide. The server decides that, and the worker never learns the
  thread.

A grant that you made before the tool existed does not have it. Refresh the
connection's tools, then tick **Take a helper’s changes** for Moss under
**Agent access** of the environment. Neither the helper nor the reviewer needs
it, and the server refuses it to both.

The separate `assistant/reviewer` judges a result against its goal. In a
sandbox it reads the draft of the agent that calls it, with the status,
diff, read and search tools and no other. Of those four it has the ones
that its caller has, by the caller's grant. A grant of its own changes
nothing. Its reads are not part of the draft's history. The caller leaves
the draft alone until the review is in, because an edit advances the
revision and refuses the next read. Outside a sandbox the reviewer has no
tools and judges what its caller supplies.

The parent compares results, takes the drafts that it wants, tests the
combined draft and requests publication approval. Helpers and the reviewer
share the root cost accounting.

## Run a project on Agent Substrate

This optional backend uses [Google's Agent Substrate](https://github.com/agent-substrate/substrate/tree/v1.0.1)
and its gVisor worker. It needs a Kubernetes installation with the certificate
APIs described in the [operator guide](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/guides/operator-install.md).
The ordinary worker and the server require no cloud account. Install the
backend on a separate host and dedicate an atespace to this worker.
The actor API is a private build endpoint. Never expose it as a service.

For a task that spans several checks, follow [the task actor
setup](#keep-one-actor-per-task) in place of steps 1 and 2. Both modes
use the same broker, grants and publication checks.

1. Build `./cmd/substrate-guest` for Linux as a static binary called `guest`
   (or copy `/usr/local/bin/guest` from `ghcr.io/geoah/substrate-guest`).
   In an empty build context, place it beside a bare clone named `source`
   made with `git clone --depth 1 --bare --branch main` from the approved
   public project. Verify `git --git-dir=source rev-parse HEAD`, remove
   any remote credentials and inspect the build context. Build with
   [the guest Dockerfile](../cmd/substrate-guest/Dockerfile).
   Include any offline dependencies the selected command needs.
2. Create an immutable actor template with the image pinned by digest,
   port 80, a CPU and memory limit and **no egress policy**. Set
   `WORKSPACE_DIRECTORY` and `WORKSPACE_CHECK` in the template to exactly
   the path and command below. Wait for the golden snapshot. Provide a
   dedicated kubeconfig and rotate a short-lived API token for a build
   space editor. The [CLI authentication guide](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/guides/authentication.md)
   lists Kubernetes access for discovery and forwarding. Actor proxying
   also needs the router Service and permission to create, read and delete
   pod certificate requests in the system namespace.
3. Set `SUBSTRATE_SANDBOX_PROJECT` on the worker to a private file like this.
   Replace the digest and commit with the inspected versions. Use
   `SUBSTRATE_SANDBOX_SCRIPT_RUNTIME=isolated` for a worker without Docker.

```json
{
  "directory": "/var/lib/workspace/tasks",
  "repository": "team/project",
  "base": "main",
  "check": "go test ./pkg/parser",
  "allowPullRequests": true,
  "agentSubstrate": {
    "cli": "/usr/local/bin/kubectl-ate",
    "apiTokenFile": "/run/workspace/api.token",
    "context": "build-cluster",
    "atespace": "builds",
    "template": "parser-v1",
    "image": "sha256:<64 hexadecimal characters>",
    "directory": "pkg/parser",
    "sha": "<40 hexadecimal characters>"
  }
}
```

4. Set the worker's `SUBSTRATE_SANDBOX_TLS_CERT` and
   `SUBSTRATE_SANDBOX_TLS_KEY` for native TLS on port 8443. Otherwise
   use the loopback proxy described above. Allow access only from the
   server. Use the sandbox preset, a strong bearer, a result limit of
   1 MiB and an HTTP timeout of 120 seconds. Make sure the agent's tool
   deadline allows the check to finish.
5. To publish from multiple repositories, configure `repository`, `base`,
   `directory`, `runtime`, and `githubAccount` on each `llm/environment` record
   (above). For a single-binding deployment fallback, connect the GitHub
   provider account with `repo` scope and set `SUBSTRATE_WORKSPACE_GITHUB` on
   the **server** to one JSON binding. Obtain the stable repository and person
   IDs from `/identity`. The worker receives no GitHub credential. Leave both
   the environment GitHub account and `SUBSTRATE_WORKSPACE_GITHUB` unset and
   `allowPullRequests` false for a test-only worker.

```json
{
  "repositoryID": "rnd-...",
  "person": "idn-...",
  "agent": "substrate.reamde.dev/assistant/moss",
  "server": "builds",
  "url": "https://worker.example/mcp",
  "account": "owner-github",
  "project": "team/project",
  "base": "main",
  "directory": "pkg/parser"
}
```

`workspace_status` reports the pinned SHA and editable directory.
By default, opening a task and running a check each create a fresh actor, clone the
local source and delete the actor on completion or cancellation. Only
the broker keeps the draft. On a hard worker failure, list actors in the
dedicated space and delete abandoned `workspace-` actors before retrying.

Keep the editable directory nonempty (deleting the last remaining file is
refused; `"."` exposes the whole checkout except `.github`). For Agent
Substrate workers, `workspace_publish` sends a compact delta
carrying only changed, added and deleted paths plus the pinned base tree SHA. It
holds both versions of every changed file, up to 3 MiB as base64, which fits the
largest file a draft may change. The connection's result limit does not apply to
it. Other large tool results retain their 512 KiB limit. The
server reconstructs the approved review, verifies the original subtree (or root
manifest without `.github`) and every changed preimage against GitHub without
downloading unchanged blobs, creates or updates the PR commit, and automatically
confirms the landed commit with the worker (`workspace_confirm`, internal only) so
further edits can continue. It refuses changes outside the grant, a diverged
base, an externally moved head and a different existing branch. No merge or
deployment permission is exposed. The approval freezes the draft until
confirmation completes.
If the reply is lost, use `workspace_ci` (optionally `includeReviews: true`)
to reconcile the task branch, PR, review comments and check runs at its current commit, which also
confirms the landed publication when the PR head matches. At most 100 runs are returned.
An empty or partial result cannot establish success. Roll the image,
template name and project pin together when the base moves. To preserve
draft access during rotation, list up to 16 previous objects containing
`template`, `image` and `sha` in `agentSubstrate.retired`. A previous
task keeps its original expiry. It can be inspected, checked for CI or
discarded with approval. Editing, execution and publication stay disabled.
Changing any other project setting invalidates the old binding.

### Keep one actor per task

Set `"stateful": true` under `agentSubstrate` for a new template built
with the [task guest recipe](../cmd/substrate-guest/Dockerfile.task).
Disposable templates and ordinary scripts keep their existing behavior.
Use a private directory per worker, with one worker process writing to it.

1. Prepare the private [build context](#prepare-or-reuse-an-image) at the
   exact approved commit. Build a static Linux guest for the worker CPU
   in that context. The recipe checks out the tree once at image build.
   Supply a trusted digest-pinned `TOOLS_IMAGE` with Git and offline
   dependencies to override the default Go toolchain. The image and its
   Git configuration must be credential-free, the tree root-owned and
   readable by uid 65532, with no pre-existing task state.

   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
     -o "$work/context/guest" ./cmd/substrate-guest
   docker build --platform linux/amd64 -f cmd/substrate-guest/Dockerfile.task \
     -t "$private_tag" "$work/context"
   ```

2. Publish privately. Pin the registry digest in the template and project.
   Select the dedicated pool and retain the existing space, certificates
   and short-lived editor token. Leave actor and golden egress disabled.
   In the template use the following fields with the project's exact
   revision, directory and check. Keep CPU and memory limits on the template.

   ```yaml
   snapshotConfig:
     preferredFidelity: SNAPSHOT_FIDELITY_ROOTFS
   containers:
     - name: checkout
       image: <private-image>@sha256:<digest>
       env:
         - name: WORKSPACE_SHA
           value: "<commit>"
         - name: WORKSPACE_DIRECTORY
           value: pkg/parser # or "." for the whole checkout outside .github
         - name: WORKSPACE_CHECK
           value: go test ./pkg/parser
         - name: WORKSPACE_ALLOW_EXEC
           value: "true" # optional: required for workspace_exec with allowExec=true
       securityContext:
         capabilities:
           drop: [ALL]
           add: [NET_BIND_SERVICE, SETUID, SETGID]
       wakeupProbe:
         httpGet:
           path: /wakeup
           port: 80
         timeoutSeconds: 60
   ```

3. Check the live template and wait for its golden tag before starting
   the worker. The guest verifies the pinned HEAD and directory before
   serving HTTP 200 on `/wakeup`. The broker uses HTTP 204 on `/ready`.
   The [Agent Substrate API guide](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/reference/api-guide.md)
   describes wakeup and [snapshot fidelity](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/reference/sandbox-classes.md).
   Root filesystem snapshots preserve the checkout, task binding and
   task-local cache while restarting processes. Scratch under `/tmp`
   may disappear on every suspend.
4. Check that `workspace_status` reports `stateful`. Open a task, edit
   a file, run the check twice, restart the worker and inspect the draft.
   Close it and verify that its actor is gone. Repeat with a second
   conversation. Neither conversation should see the other's files.
   Inspect worker timings for activation, exchange and suspension separately.

Opening and checking use the same actor until close, expiry or retirement.
Each request carries the task id and a strictly increasing revision.
The broker sends the complete approved directory for each check. Only
the guest installs it. A separate uid executes the fixed command with
a writable task cache, read-only project files and no provider credentials.
Use an out-of-tree build. Foreground checks have a 90-second command
budget. The draft limits, publication checks and 24-hour lifetime apply
to all checks.

For longer work, confirm `backgroundCheckSeconds` in `workspace_status`.
Pass `background: true` to `workspace_check` or `workspace_exec` for up to
15 minutes of execution, bounded by task expiry. It is reviewed as a
foreground run is: in **Auto** it starts without a card where the grant
names the tool in `automatic`. The start receipt returns `running`, the
task and the new revision. It provides no proof that a check passed. Without
room a worker with a catalog, or a [machine](machines.md), lets the run
[wait in line](#share-an-offline-image-across-repository-profiles). Any other worker
accepts one active check. Read the draft or diff while waiting.
Editing, checkpointing and publishing that draft are blocked. Call
`workspace_cancel` (or click **Cancel** in the panel above the chat's
message box or on the console's Sandboxes page) to abort the running
process while keeping draft edits, or close the draft to discard
everything.

When the server has a public URL and `agents` feature revision 13+, starting
`workspace_check(background: true)` or `workspace_exec(background: true)`
registers a durable `llm/watch` record (`sandboxcheck` or `sandboxexec`) with
an engine-minted sealed `callbackSecretRef` and passes `callbackUrl` and
`callbackToken` to the broker (`POST /webhooks/sandbox/{repository}/{watch}`).
The broker posts an HMAC-SHA256-signed completion callback (`X-Substrate-Watch-Timestamp`
and `X-Substrate-Watch-Signature`), while the background dispatcher also polls on
exponential backoff if callbacks are unreachable. A [machine](machines.md) gets
no callback URL: the dispatcher asks it over its link. Settlement writes the final task
history and delivers a `workspaceWatchCompleted` system message so the thread
resumes automatically without polling `workspace_status`. The message holds the
first 2 KiB and the last 4 KiB of the output, and `workspace_status` holds more
of it. Stopping a thread
cancels these watches and issues `workspace_cancel` to the broker.

A conversation that calls `workspace_cancel` itself has the broker's answer
already, so it is not woken for that run. Its watch ends as `canceled`. It is
woken as before for a run that finished first, ran out of time or was cancelled
elsewhere, and when the server restarted before the run ended.

A published PR is followed until it is merged or closed
([Following a pull request](agents.md#following-a-pull-request)). The
conversation is woken when a check fails, when every check has finished, on
reviews and comments, on a merge conflict and at the end. The watch reads
GitHub itself, so the draft may expire or close before the PR ends. A merge
[ends the draft](#when-the-pull-request-is-merged).

A base that only moved on wakes nobody. A conflict does: refresh the draft
onto the current base, resolve it, rerun the checks and obtain a fresh
approval. A result names the draft's and the current base commits. Checks on
the previous head cannot verify a new diff. A change to the published head
outside the workspace still stops reconciliation.

When helpers share a worker, up to four configured checks can run or wait
for its single execution slot. A canceled waiter never starts a check.
The outcome of a helper's approval goes to that helper, which goes on with it.

In the console, a `workspace_publish` approval names the pull request on its
card and opens the whole change on a page of its own, with the description,
the files and the decision
([the chat](console.md#agents)). The panel above the message box shows the
draft's repository and branch, its phase, what runs in it and its pull
request (`agents` rev 13+). The Sandboxes page offers **Review & decide** and
the **Active watches** as well.

Read `workspace_status` again after a manual run. Require the same task and
revision, `checkRunning: false`, `checkpoint.verified: true` and
`lastCheck.exitCode: 0` before relying on the result. Restarting the broker
interrupts a running check and preserves the unverified draft.

After each operation the worker suspends synchronously, releasing the
worker slot even while a person reviews a change. Reads and edits operate
on the broker draft. `actorState` is the last recorded state, never a
live probe. Keep the private `.actor` files alongside `.task` files.
The worker records an allocation before creation and on startup removes
interrupted, orphaned and retired allocations in the configured target.
An unconfirmed deletion is retried each minute. `actorCleanupPending`
on close means the draft is gone and actor cleanup still needs confirmation.

An interrupted run stays unverified. Inspect the current revision before
requesting another check. A later check can recreate its actor from the
pinned image and broker draft after cleanup. No command is automatically
replayed. Keep the same context and atespace until cleanup completes.
Include `"stateful": true` in retired pins for former task templates.
For a rollback, drain the task actors with a compatible worker before
switching back to an older binary.

## Use an offline desktop

The desktop is independently optional. It runs a private X server and one
of two Linux apps, Galculator or Mousepad. It has no access to the owner's
display, clipboard, host files, network, browser or signed-in accounts.
The worker accepts one live session at a time. Use a trusted build host,
inspect the [guest recipe](../internal/agentdesktop/Dockerfile) and pin
the local image ID on the dedicated worker.

```sh
docker build -t substrate-desktop ./internal/agentdesktop
export SUBSTRATE_SANDBOX_DESKTOP_IMAGE="$(docker image inspect --format '{{.Id}}' substrate-desktop)"
SUBSTRATE_TEST_DESKTOP_IMAGE="$SUBSTRATE_SANDBOX_DESKTOP_IMAGE" go test -count=1 ./internal/agentdesktop
```

Restart the worker with this variable alongside the normal script image
and bearer, then refresh the sandbox connection. No repository project
is needed. Leave `desktop_stop` available as an immediate write.
Blocking it also blocks new sessions.

1. Ask Moss to use the calculator to add two numbers. Review the app and
   worker on the `desktop_start` card. The session expires within ten
   minutes. Its guest has an independent timeout.
2. `desktop_observe` returns numbered calculator buttons and the numeric
   display, or the editor's character count and caret position. No screen
   image, clipboard, editor content or accessibility tree is returned.
3. Review each `desktop_action` in chat. A calculator click names both the
   button number and its label. The editor accepts up to 256 printable
   ASCII characters or a single allowed editing key. Typed input remains
   in the chat approval. Never enter secrets. Each observation is single
   use, expires after 90 seconds and is invalidated by a different screen.
   Observe again to verify the outcome.
4. Select **Stop desktop** above the chat composer to discard the guest,
   even while the agent is busy. The agent may also call `desktop_stop`.
   The person who approved the launch can still stop that session after
   pausing the environment or changing or revoking the agent's grant.
   The original worker connection must still be available and allow
   `desktop_stop`. If cleanup cannot be confirmed, retry the stop, verify
   the worker directly or wait for the guest timeout. Restarting the
   worker loses access to an older session.

To turn off the desktop, stop active sessions, remove
`SUBSTRATE_SANDBOX_DESKTOP_IMAGE`, restart the worker and refresh its
tools. Denying tools on the connection takes effect at dispatch and on
approval. Keep the worker bearer private. A direct bearer holder can bypass
the engine's chat controls.
