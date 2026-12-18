#!/usr/bin/env bash
# Exercise the production worker entry point and API-side client. No
# repository, socket or network from a running installation is involved.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
image="substrate-worker-test:$$"
dir=$(mktemp -d)
a=rnd-00000000000000000000000001
b=rnd-00000000000000000000000002
workers=()
volumes=()
cleanup() {
  for worker in "${workers[@]}"; do
    docker logs "$worker" >&2 || true
    docker rm -f "$worker" >/dev/null || true
  done
  for volume in "${volumes[@]}"; do
    docker volume rm "$volume" >/dev/null || true
  done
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
for repo in "$a" "$b"; do
  volume=$(docker volume create)
  volumes+=("$volume")
  worker=$(docker run -d --init --network none --read-only --cap-drop ALL \
    --cap-add SYS_PTRACE --security-opt no-new-privileges \
    --cpus 0.5 --memory 256m --memory-swap 256m --pids-limit 64 \
    --tmpfs /tmp:rw,exec,nosuid,nodev,size=96m,nr_inodes=32768,mode=0700,uid=65532,gid=65532 \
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
# Add two public-looking addresses to the second isolated loopback. Only this
# short-lived helper has NET_ADMIN. Neither worker has an external route.
for address in 192.31.196.251 192.31.196.252; do
  docker run --rm --network "container:${workers[1]}" --user 0:0 --cap-drop ALL \
    --cap-add NET_ADMIN --read-only --entrypoint /sbin/ip "$image" \
    addr add "$address/32" dev lo
done
docker run --rm --network "container:${workers[1]}" --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$dir/runner.test:/runner.test:ro" \
  -v "${volumes[0]}:/workers/$a:ro" -v "${volumes[1]}:/workers/$b:ro" \
  -e SUBSTRATE_TEST_WORKER_DIR=/workers --entrypoint /runner.test "$image" \
  -test.run '^TestWorkerContainers$' -test.timeout 90s -test.v
# Confirm the kernel enforced the limits and the worker recovered. A
# generic failed invocation alone would not establish an OOM kill.
docker exec "${workers[0]}" grep -E '^oom_kill [1-9]' /sys/fs/cgroup/memory.events
docker exec "${workers[0]}" grep -E '^nr_throttled [1-9]' /sys/fs/cgroup/cpu.stat
docker exec "${workers[0]}" grep -E '^max [1-9]' /sys/fs/cgroup/pids.events
docker exec "${workers[0]}" substrate-worker -check
