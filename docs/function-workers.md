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
