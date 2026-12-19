#!/usr/bin/env bash
# Exercise the production worker entry point and API-side client. No
# repository, socket or network from a running installation is involved.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
image="substrate-worker-test:$$"
dir=$(mktemp -d)
a=rnd-00000000000000000000000001
b=rnd-00000000000000000000000002
fixture="$PWD/internal/testenv/testdata/kept/v0.140.1"
id=$(basename "$fixture"/archive/repositories/rnd-*)
network=
db=
workers=()
volumes=()
relays=
cleanup() {
  for worker in "${workers[@]}"; do
    docker logs "$worker" >&2 || true
    docker rm -f "$worker" >/dev/null || true
  done
  if [[ -n "$relays" ]]; then docker volume rm "$relays" >/dev/null || true; fi
  for volume in "${volumes[@]}"; do
    docker volume rm "$volume" >/dev/null || true
  done
  if [[ -n "$db" ]]; then docker rm -fv "$db" >/dev/null || true; fi
  if [[ -n "$network" ]]; then docker network rm "$network" >/dev/null || true; fi
  docker image rm "$image" >/dev/null 2>&1 || true
  rm -rf "$dir"
}
trap cleanup EXIT
docker build --target function-worker -t "$image" .
arch=$(docker version --format '{{.Server.Arch}}')
for pkg in workerlimits sandbox runner; do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go test -c -o "$dir/$pkg.test" "./internal/$pkg"
  docker run --rm --init --network none --read-only --cap-drop ALL --cap-add SYS_PTRACE \
    --security-opt no-new-privileges --tmpfs /tmp:exec,size=256m \
    -v "$dir/$pkg.test:/unit.test:ro" --entrypoint /unit.test "$image" \
    -test.run '^TestWorker|^TestBeeperRelay|^TestUV(EnvironmentIsReadOnly|NeverProbesAnInstalledEnvironment|HonorsPythonRequirementAndCancellation)$|^TestCheckPythonWheels$' -test.timeout 60s
done
routes=$(docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$dir/runner.test:/runner.test:ro" -e SUBSTRATE_TEST_WORKER_PINS=1 --entrypoint /runner.test "$image" \
  -test.run '^TestWorkerRouteFixture$' | sed -n 's/^routes=//p')
test -n "$routes"
relays=$(docker volume create)
for repo in "$a" "$b" "$id"; do
  extra=(-e SUBSTRATE_WORKER_ROUTES=)
  if [[ "$repo" == "$b" ]]; then
    extra=(-e "SUBSTRATE_WORKER_ROUTES=$routes" -v "$relays:/run/relays:ro")
  fi
  volume=$(docker volume create)
  volumes+=("$volume")
  worker=$(docker run -d --init --network none --read-only --cap-drop ALL \
    --cap-add SYS_PTRACE --security-opt no-new-privileges \
    --cpus 0.5 --memory 256m --memory-swap 256m --pids-limit 64 \
    --tmpfs /tmp:rw,exec,nosuid,nodev,size=96m,nr_inodes=32768,mode=0700,uid=65532,gid=65532 \
    "${extra[@]}" --add-host private.example.com:127.0.0.1 \
    --add-host provider.example.com:192.31.196.251 --add-host other.example.com:192.31.196.251 \
    --add-host files.pythonhosted.org:192.31.196.251 --add-host control.example.com:192.31.196.252 \
    -e SUBSTRATE_WORKER_EGRESS_DENY=192.31.196.252 \
    -e "SUBSTRATE_WORKER_REPOSITORY=$repo" \
    -v "$volume:/run/substrate" "$image")
  workers+=("$worker")
done
for worker in "${workers[@]}"; do
  docker exec "$worker" substrate-worker -check
done
# Check the actual mounts before routing traffic. A healthy worker with
# the wrong repository id must still fail the server-side probe.
probe_mount() {
  docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
    -e "SUBSTRATE_WORKER_REPOSITORY=$a" -v "$1:/workers/$a:ro" "$image" -check -directory /workers
}
probe_mount "${volumes[0]}"
if probe_mount "${volumes[1]}" >"$dir/refusal" 2>&1 || ! grep -q 'wrong repository or protocol' "$dir/refusal"; then
  echo "worker preflight did not reject the misplaced mount" >&2
  exit 1
fi
# Add two public-looking addresses to the second isolated loopback. Only this
# short-lived helper has NET_ADMIN. Neither worker has an external route.
for address in 192.31.196.251 192.31.196.252; do
  docker run --rm --network "container:${workers[1]}" --user 0:0 --cap-drop ALL \
    --cap-add NET_ADMIN --read-only --entrypoint /sbin/ip "$image" \
    addr add "$address/32" dev lo
done
docker run --rm --network "container:${workers[1]}" --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$dir/runner.test:/runner.test:ro" \
  -v "$relays:/run/relays" -v "${volumes[0]}:/workers/$a:ro" -v "${volumes[1]}:/workers/$b:ro" \
  -e SUBSTRATE_TEST_WORKER_DIR=/workers --entrypoint /runner.test "$image" \
  -test.run '^TestWorkerContainers$' -test.timeout 90s -test.v
# Confirm the kernel enforced the limits and the worker recovered. A
# generic failed invocation alone would not establish an OOM kill.
docker exec "${workers[0]}" grep -E '^oom_kill [1-9]' /sys/fs/cgroup/memory.events
docker exec "${workers[0]}" grep -E '^nr_throttled [1-9]' /sys/fs/cgroup/cpu.stat
docker exec "${workers[0]}" grep -E '^max [1-9]' /sys/fs/cgroup/pids.events
docker exec "${workers[0]}" substrate-worker -check

# Run the real engine against a disposable database and the kept synthetic
# archive. Only the API test mounts the archive and joins the database network.
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go test -c -o "$dir/engine.test" ./internal/engine
docker run --rm --init --network none --read-only --cap-drop ALL --cap-add SYS_PTRACE \
  --security-opt no-new-privileges --tmpfs /tmp:exec,size=256m \
  -e SUBSTRATE_SANDBOX=enforce -v "$dir/engine.test:/engine.test:ro" --entrypoint /engine.test "$image" \
  -test.run '^TestWorkerOperatorShippedBodies$' -test.timeout 60s -test.v
network=$(docker network create --internal "substrate-worker-check-$$")
db=$(docker run -d --network "$network" --network-alias pg --tmpfs /var/lib/postgresql/data:size=700m \
  -e POSTGRES_HOST_AUTH_METHOD=trust -e POSTGRES_DB=substrate pgvector/pgvector:pg16)
for _ in {1..60}; do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres -d substrate >/dev/null; then break; fi
  sleep .3
done
docker exec "$db" pg_isready -h 127.0.0.1 -U postgres -d substrate
# Use the same Alpine base as the worker, with no interpreter installed.
base=$(awk '$1 == "FROM" && $4 == "python-runtime" { print $2 }' Dockerfile)
docker run --rm --network "$network" --read-only --tmpfs /tmp:exec,size=512m \
  --cap-drop ALL --user 65532:65532 --security-opt no-new-privileges \
  -e HOME=/tmp -e SUBSTRATE_SANDBOX=enforce \
  -e SUBSTRATE_TEST_DATABASE_URL="postgres://postgres@pg:5432/substrate?sslmode=disable" \
  -e SUBSTRATE_TEST_ENGINE_WORKER_DIR=/workers \
  -v "${volumes[2]}:/workers/$id:ro" -v "$dir/engine.test:/engine.test:ro" \
  -v "$fixture:/internal/testenv/testdata/kept/v0.140.1:ro" --workdir /internal/engine \
  "$base" /engine.test -test.run '^TestFunctionWorkerEngine$' -test.timeout 90s -test.v

# A staged server also has local Python. Verify that losing a worker cannot
# route its work there, then reopen with an explicit rollback.
docker run --rm --init --network "$network" --read-only --cap-drop ALL --cap-add SYS_PTRACE \
  --security-opt no-new-privileges --tmpfs /tmp:exec,size=512m -e TMPDIR=/tmp \
  -e SUBSTRATE_SANDBOX=enforce \
  -e SUBSTRATE_TEST_DATABASE_URL="postgres://postgres@pg:5432/substrate?sslmode=disable" \
  -v "$PWD/samples:/samples:ro" -v "$PWD/kinds:/kinds:ro" --workdir /internal/engine \
  -v "$dir/engine.test:/engine.test:ro" --entrypoint /engine.test "$image" \
  -test.run '^TestFunctionWorkerOutageIsRepositoryScoped$|^TestOperatorFunctionKey|^TestScrubber' \
  -test.parallel 2 -test.timeout 120s -test.v
