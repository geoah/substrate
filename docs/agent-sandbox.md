# Run an approved script in a disposable workspace

The optional `substrate-sandbox` worker is a separate MCP server for one
owner. Install it to let an authorized agent check a calculation, process
a small dataset or run a test in any conversation. Each script starts with an empty workspace. The result carries
an exit code, combined output and a truncation flag. A nonzero exit code
means the command failed even when the MCP request succeeded.

## Follow work in the console

**Manage → Sandboxes** shows connections, requests
waiting for review and approved actions that are starting or running.
Choose **Review in chat** to see the exact action before deciding. The
page follows changes while open. It shows the latest saved update per task
on registered sandboxes. An automatic script appears when the worker
reports its result. The page does not stream terminal output.

Use **Open chat** to return to the conversation. Expand **Developer details**
on a task for identifiers, the last saved result and any reported exit
code. Choose **Manage** on a connection to set agent access. Its own
**Developer details** control reveals connection settings, tool names and
policy options.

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

4. Forward the worker's `127.0.0.1:8091/mcp` through a local HTTPS proxy
   accessible only to the intended server. Pass the Authorization header,
   disable body and credential logging, and allow 40 seconds per call.
   Never expose the Docker socket through the proxy. For a private address,
   the operator must allow the proxy's IP in the Substrate server's
   [`SUBSTRATE_EGRESS_ALLOW`](operations.md). This setting affects every
   repository on that server. Limit it to a dedicated proxy address.
5. Under **Manage → Sandboxes**, choose **Connect sandbox**. Enter the
   worker's HTTPS URL ending in `/mcp` and its bearer token. Refresh tools.
   Read-only mode offers `sandbox_info` alone. Change to **Read and write**
   to offer `run_script` to agents with external tool access. The sandbox
   preset requires approval of the exact script by default. Voice can decline
   a script. To approve, open its card in chat. Review the server,
   script and any data it contains before approving. A custom MCP connection
   to the same URL would use its own policy.

### Register an environment

Choose **Register environment** on the connection to require a separate
[grant per agent](agents.md#work-across-turns). Choose the agent and
select the actions to allow. This step removes access until you grant it.
Pausing the environment suspends new calls while retaining its grants.
Revoking a grant removes that agent's access. The registration id is the
connection id. Only `ondemand` is enabled. The `persistent` lifecycle
reserves a place for a future host daemon and must remain disabled.

For `run_script`, `workspace_open` and `workspace_check`, you can also
select **Allow in Auto**. That gives a standing approval for the operation
only in chats where you choose **Auto**. Review the worker's isolation and
data access before enabling it. An explicit required review on the server
still wins. Publishing, discarding a draft, starting a desktop and acting
on it still require individual review.

The workspace is created on the first recorded worker operation. Two
calculations in a chat share a workspace record and have separate tasks
and outputs. Each script still starts with an empty directory. A project
draft keeps one task through successive checkpoints and checks. Keeping
a record in Substrate does not extend the worker's file retention.
The other review choices are in [tool review](agents.md#tool-review).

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
   write access. Avoid workflow permissions. Use a separate service to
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

### From a brief to a reviewed pull request

Ask Moss to fix a problem in the configured project. It can look up the
branch head through the separate read-only GitHub preset. Check the
repository, branch, exact commit, goal and acceptance criteria on the
opening card. The broker verifies the base commit and the Git tree before
persisting it. A different task cannot replace a live draft.

| Operation | What happens |
| --- | --- |
| `workspace_status` | Read the project and the current checkpoint, verification and PR outcome. |
| `workspace_read`, `workspace_diff` | List paths, page through UTF-8 text or inspect the patch. |
| `workspace_edit` | Replace one unique substring, write a file or remove it in the private draft. This clears previous verification. |
| `workspace_checkpoint` | Save completed steps, supporting evidence and the next step. |
| `workspace_check` | Run the configured command and image offline after approval or standing consent. Retain the result, and a build artifact by SHA-256 on success. |
| `workspace_publish` | Review the base, full patch, title and body in chat. Approving creates a branch and a PR. |
| `workspace_close` | Approve deletion of the private draft and artifacts. The remote branch and PR remain. |

Use the current task id and revision on every operation that accesses a
draft. Edits, checkpoints and check attempts advance the revision. A
failed or interrupted check requires fresh verification. When a check
fails, read its output, make a targeted edit and repeat the check.
Approval cards for publishing use the worker's complete patch, including
file modes and quoted source lines. The worker recomputes it and refuses
a mismatch. A changed base requires a fresh draft. The broker verifies
both branch heads again after creating a PR. Inspect the PR manually if
a branch moved during the request.

An interrupted publication freezes the draft. Read status, then repeat
the identical publish request if appropriate. The broker reconciles
`substrate/<task id>` and existing PRs before writing. It never updates
an existing branch or reopens a closed PR. The worker records the
returned PR as a receipt. Check GitHub for subsequent changes.

### Limits

- Up to 16 live drafts per worker. A task expires 24 hours after opening.
  The worker collects expired files on startup and every minute. Changing
  the connection credential or the project configuration can make a
  draft inaccessible before expiry.
- Up to 512 regular files at 1 MiB each and 16 MiB total. Symlinks,
  submodules and unsafe paths are refused. Edits are text only with at
  most 64 KiB of replacement text. A complete review must fit in 192 KiB.
- A draft allows 256 edits, 24 checks and five publication attempts.
  Each check uses the disposable guest limits above. Build artifacts are
  limited to 8 MiB. Expiry and counters survive a restart. Normal chat
  budgets and daily spend controls still apply to each run.
- A separate [large-result reader](plans/agent-evidence.md) can filter,
  page and join remote reads in the current run. Save conclusions and
  source references in checkpoints. Temporary handles expire at run end.

## Run a project on Agent Substrate

This optional backend uses [Google's Agent Substrate](https://github.com/agent-substrate/substrate/tree/v1.0.1)
and its gVisor worker. It needs a Kubernetes installation with the certificate
APIs described in the [operator guide](https://github.com/agent-substrate/substrate/blob/v1.0.1/docs/guides/operator-install.md).
The ordinary worker and the server require no cloud account. Install the
backend on a separate host and dedicate an atespace to this worker.
The actor API is a private build endpoint. Never expose it as a service.

1. Build `./cmd/substrate-guest` for Linux as a static binary called `guest`.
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
5. To publish, connect the GitHub provider account with `repo` scope
   and set `SUBSTRATE_WORKSPACE_GITHUB` on the **server** to one JSON
   binding. Obtain the stable repository and person IDs from `/identity`.
   The worker receives no GitHub credential. Leave the binding absent
   and `allowPullRequests` false for a test-only worker.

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
Opening a task and running a check each create a fresh actor, clone the
local source and delete the actor on completion or cancellation. Only
the broker keeps the draft. On a hard worker failure, list actors in the
dedicated space and delete abandoned `workspace-` actors before retrying.

Keep the editable directory small. It must contain regular files and
remain nonempty. Both snapshots travel together in the publication
response, subject to the MCP byte limit and base64 expansion. The server
reconstructs the approved review and verifies the original subtree and
each parent tree against GitHub. It refuses changes outside the grant,
a moved base and a different existing branch. No update, merge or
deployment permission is exposed. The approval freezes the draft.
If the reply is lost, use `workspace_ci` to reconcile the task branch,
PR and check runs at its current commit. At most 100 runs are returned.
An empty or partial result cannot establish success. Roll the image,
template name and project pin together when the base moves. To preserve
draft access during rotation, list up to 16 previous objects containing
`template`, `image` and `sha` in `agentSubstrate.retired`. A previous
task keeps its original expiry. It can be inspected, checked for CI or
discarded with approval. Editing, execution and publication stay disabled.
Changing any other project setting invalidates the old binding.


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
