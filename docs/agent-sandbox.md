# Run an approved script in a disposable workspace

The optional `substrate-sandbox` worker is a separate MCP server for one
owner. Install it to let Moss try a small build, run a test or check a
calculation. Each script starts with an empty workspace. The result carries
an exit code, combined output and a truncation flag. A nonzero exit code
means the command failed even when the MCP request succeeded.

## Set up a worker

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
5. In **Providers → MCP servers**, add **Substrate sandbox**. Enter the
   worker's HTTPS URL ending in `/mcp` and its bearer token. Refresh tools.
   Read-only mode offers `sandbox_info` alone. Change to **Read and write**
   to offer `run_script` to agents with external tool access. The sandbox
   preset always requires approval of the exact script. Voice can decline
   a script. To approve, open its card in chat. Review the server,
   script and any data it contains before approving. A custom MCP connection
   to the same URL would use its own policy.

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
| `workspace_check` | Approve the configured command and image in chat. Run offline. Retain the result, and a build artifact by SHA-256 on success. |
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
and bearer, then refresh the sandbox connection. The repository project
and AWS configuration can both be absent. Leave `desktop_stop` available
as an immediate write. Blocking it also blocks new sessions.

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
   The owner control requires agents revision 10. If cleanup cannot be
   confirmed, retry the stop, verify the worker directly or wait for the
   guest timeout. Restarting the worker loses access to an older session.

To turn off either feature, stop active sessions, resolve pending releases,
remove the corresponding setting, restart the worker and refresh its
tools. Denying tools on the connection takes effect at dispatch and on
approval. Keep the worker bearer private. A direct bearer holder can bypass
the engine's chat controls.
