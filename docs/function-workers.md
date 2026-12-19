# Function workers

A [dedicated worker](decisions/0341-a-repository-can-run-its-functions-in-a-dedicated-worker.md)
runs one repository's Python bodies and prepares their wheels. The server
opens a private Unix socket for each call. It checks the repository id and
protocol before sending source, and waits for registration before sending
input. The stream carries only that invocation's host calls, logs and result.
The server holds the backend, authorizes reads and nested calls, enforces
budgets and checks effects. A canceled stream tears down the process group.

## Provision a worker

Build from the same revision as the server. Use one worker, one private
socket volume and one set of limits per immutable repository id. The example
is **offline**. It can run bodies that need no downloads or provider calls.

```sh
docker build --target function-worker -t substrate-worker .
id=rnd-00000000000000000000000001
docker volume create "worker-$id"
docker run -d --name "worker-$id" --init --network none --read-only \
  --cap-drop ALL --cap-add SYS_PTRACE --security-opt no-new-privileges \
  --cpus 1 --memory 512m --memory-swap 512m --pids-limit 128 \
  --tmpfs /tmp:rw,exec,nosuid,nodev,size=192m,nr_inodes=65536,mode=0700,uid=65532,gid=65532 \
  -e "SUBSTRATE_WORKER_REPOSITORY=$id" \
  -v "worker-$id:/run/substrate" substrate-worker
docker exec "worker-$id" substrate-worker -check
```

The image runs as uid and gid 65532. Docker uses the bounding set to admit
the supervisor's connect filter. The worker checks that effective, permitted,
inheritable and ambient capabilities are empty. It requires Linux with
Landlock signal scoping (ABI 6 or later), seccomp and the connect gate. It
always enforces confinement. Keep the default private process, IPC and
cgroup namespaces. Never pass server environment files, service account
tokens, database access, the data root, a container runtime socket or another
worker's mounts. A volume writable by an untrusted peer defeats the socket's
authentication. Only the supervisor may write the socket directory.

The worker checks finite cgroup v2 CPU, memory and process limits, zero swap,
a read-only root and bounded executable tmpfs with inode limits at startup.
The supervisor, simultaneous calls, subprocesses and wheel preparation all
count against those limits. Temporary storage also counts against memory.
Size the limits for cold installs and nested calls. Budget total capacity on
the host, including the server and database. The worker cannot detect another
container started for the same id on a different volume or enforce host
reservations.

## Network and files

For online functions, provision a dedicated network with an egress firewall
and a trusted DNS resolver. Keep the database, host services, metadata, API
and management endpoints unreachable there. On a worker with a non-loopback
interface, set `SUBSTRATE_WORKER_EGRESS_DENY` to a nonempty comma-separated
list of the deployment's public IP addresses and prefixes. Include all IPv4
and IPv6 paths to the control plane. Keep that list and the firewall current
as addresses change. Startup detects malformed entries and missing lists.
It cannot discover public infrastructure or verify coverage.

A networked body can connect only to its own proxy. The proxy checks declared
DNS names and optional ports, then checks the actual destination address on
each dial. Private and special addresses are blocked even when the server
allows them. HTTP and CONNECT clients are supported, including Python
standard-library clients that bypass ambient proxies. Direct arbitrary socket
clients need proxy support. Dependency preparation uses a separate proxy
limited to `pypi.org:443` and `files.pythonhosted.org:443`, with wheel builds
disabled. The worker grants the body read-only access to its installation
and a fresh writable directory for one invocation. Restarts discard caches.

## Services that need a dedicated route

Keep the default network rules unless an installation needs a specific
exception. Review the code, its modules and its network declaration. Pipe a
JSON object to `substrate-worker -route-id` offline. Include `Repository`
(the immutable id), `Function` (full reference), `Source`, `Modules` (map of
filenames to source), `Network` (ordered list) and `Beeper` (true only for
the two published Desktop functions). The command prints the installation
id without starting a worker or running the code. Supply no account data.

Set `SUBSTRATE_WORKER_ROUTES` on the worker to comma-separated
`id=target` entries, one per approved installation. Each replaces the
ordinary host list for this installation alone. A different repository,
function, source, module or network declaration gets no such grant.
Preflight new ids before a package or body update. Remove obsolete grants
and restart the drained worker to revoke them.

- `10.0.0.1:8080` is an example private IPv4 label. The function must
  declare that address and port or just the two local connector labels
  `localhost` and `127.0.0.1`. The proxy accepts HTTP GET, POST and
  WebSocket upgrades for the label. Beeper keeps its port, method and path
  checks and refuses upgrades.
- `tls:service.example.com` accepts only a CONNECT for that declared
  name on port 443. The client must verify the service certificate.
- `web` accepts DNS names on ports 80 and 443 only for a function that
  declares both `0.0.0.0/0` and `::/0`. Address exclusions still apply.
  This broad grant includes CONNECT. Use it only for a reviewed public
  web client and keep the deployment firewall in place.

For either service route, mount a dedicated gateway socket at
`/run/relays/<id>.sock` read-only. Only the supervisor can dial it. A
missing socket fails the request. There is no network fallback. The
operator must provide a gateway outside the worker that serves one
fixed backend, restricts methods and paths, and permits upgrades only
where needed. A TLS gateway must terminate TLS itself for that one name.
Never forward a tunnel to shared ingress, a general proxy or a backend
selected by the client. Keep TLS keys outside the worker. Verify the
actual service route separately from the worker health probe.

## Verify and monitor

`mise run test:workers` needs a Linux Docker engine with these features.
It uses synthetic repositories, isolated loopback services and disposable
volumes. The pressure tests check a neighboring invocation during disk,
process, CPU and memory pressure, and read the kernel's throttle, process
limit and OOM counters.

Docker's health check registers a confined Python body. It verifies the
worker can launch an interpreter. It does not exercise a particular wheel
install or provider. Monitor worker health, restart counts, socket errors,
delivery retries and parked work for each id. Track `cpu.stat`,
`memory.events`, `pids.events` and free bytes and inodes on `/tmp`.
A restart takes down in-flight work, so drain it first where possible.

## Stage a repository

Start with an explicit list of repository ids. The default leaves every
repository on its existing runner. Keep the API image capable of running
those bodies with `SUBSTRATE_SANDBOX=enforce` throughout a staged rollout.
Both routes honor the deployment's existing admission policies.

1. Inventory scheduled work, user functions, copied samples, agent tools
   and installed providers. Verify dependencies have compatible wheels and
   network clients can use the proxy. Try a representative installation,
   nested call and provider sync on an isolated copy with synthetic accounts.
   A health probe alone cannot establish compatibility.
2. Start a worker for each selected id. Mount each private volume **read-only**
   into the server at `/workers/$id`. The API uid needs permission to traverse
   the directory and connect to the socket. Check each planned mount from
   the server side before changing the running server, using the same worker
   image and id as above.

   ```sh
   docker run --rm --network none --read-only --cap-drop ALL \
     --security-opt no-new-privileges -e "SUBSTRATE_WORKER_REPOSITORY=$id" \
     -v "worker-$id:/workers/$id:ro" substrate-worker -check -directory /workers
   ```

3. Set `SUBSTRATE_FUNCTION_WORKER_DIR=/workers` and
   `SUBSTRATE_FUNCTION_WORKER_REPOSITORIES` to the comma-separated ids in
   the server configuration. Drain in-flight calls and restart the server
   with its existing database, key and data root. A repository rename
   preserves its assignment. Newly registered repositories use the local
   runner until selected. Use `*` alone only where the deployment can
   provision every worker and its mount before the first admission or call.
   This release includes no automatic provisioner.
4. Check the server's readiness message for **each** selected id, the
   container health probes and actual delivery outcomes. An unavailable
   worker leaves the API running. Calls to that worker report a failure and
   background work follows the ordinary retry and parking rules. The server
   never tries the body again locally on a worker error. A repository has
   up to 32 simultaneous invocation streams, including nested calls. Extra
   requests fail with a retryable busy error.
5. For rollback, keep the selected worker alive while draining, remove its id
   from the server selection and restart with the verified, confined local
   runner. Remove both settings when the list becomes empty. Confirm a
   delivery before retiring the worker. Check the history of interrupted
   deliveries before replaying any external side effect. There is no data
   migration or automatic switch between runners.

## Provider credentials

The server resolves the inputs a call may use. A provider body still receives
its authorized repository settings, account tokens and input secrets. The
server redacts injected values in output and rejects secret-bearing effects.
This protects verbatim values. A body with network access and a token must
still be trusted with that token at its permitted destinations.

Upgrade the published Firecrawl package to version 7 or later before selecting a
repository using the operator's key. Version 6 still expects the key in the
body and cannot make a server-side request. The worker gets a single request for the
original search or scrape arguments. The server holds the key, chooses the
HTTPS endpoint, refuses redirects, limits request and response bodies to
8 MiB and retains the existing allowance accounting. A repository's own key
continues to use the package's client. Other operator-paid functions need
a server-side request implementation before their repositories move.

For Beeper Desktop, provision a separate relay per repository to the intended
Desktop instance. Mount only its HTTP Unix socket at
`/run/beeper/desktop.sock` in that worker. The shipped sync and send functions
use `http://localhost:23373` or `http://127.0.0.1:23373` as the relay
address. The worker proxy restricts methods and paths and refuses tunnels.
The relay itself is deployment infrastructure. Verify both operations before
selecting the repository. Arbitrary private endpoints remain unreachable.

The Docker test also runs a Python-free API client against disposable
Postgres. It exercises the copied Notes sample, grant changes, secret handling,
scheduled and record-triggered delivery, an agent tool and the shipped
Firecrawl bodies using an offline transport. The Google Contacts test feeds
synthetic HTTP replies to the shipped sync code and checks the effects and
continuation across two pages. It does not connect an OAuth account. A
separate test reopens a repository with a missing worker and checks that
only an explicit rollback restores local execution.
