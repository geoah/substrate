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

## Try it

Ask Moss to run a script that creates a file, reads it back and checks the
result. For instance, review and approve a script like this one.

```sh
set -eu
printf '%s\n' oak elm > names
test "$(wc -l < names)" -eq 2
cat names
```

The worker accepts one script of up to 64 KiB at a time. The guest runs as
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
