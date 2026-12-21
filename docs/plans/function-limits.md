# Function limits: one repository cannot use up the server

Status: agreed, 2026-12-22, except the numbers; see
[what was decided](#what-was-decided). Step 1, measuring without limiting, is
merged ([#1750](https://github.com/geoah/substrate/pull/1750)). The other steps
are not built.

## The problem

Every function runs as a process inside the server's own container. The
container has one amount of CPU, memory, processes and disk, and all
repositories share it with the server itself. A function that fills the memory
takes the server down, and with it every other repository.

**The recommendation:** the server adds up what each repository's functions
use and acts on the one over its limit. It works in the container people run
today, with no change to the host. Limits start in a report-only mode, and an
operator sees who would have been stopped before anything is.

Two things are settled and this plan keeps them. Functions stay enabled, and
they stay inside the server's container. A separate worker per repository was
built and closed
([#1702](https://github.com/geoah/substrate/pull/1702)).

## What is limited today

| Resource | For one process | For one repository | For the container |
| --- | --- | --- | --- |
| CPU | nothing; one call runs at most 60 s (5 s unless the function says more) | nothing | whatever the operator sets |
| Memory | nothing | nothing | off in `compose.yaml` (`mem_limit` is a comment) |
| Processes and threads | nothing | nothing | 4,096 in `compose.yaml` (`pids_limit`), the server's own included |
| Disk | 512 MiB for one file, 1,024 open files; no limit on how many files | nothing | nothing |
| Starts | — | 4 at once, and 2 more with dependencies | — |
| Calls at once | 1 | 4 schedule fires in one pass | 16 deliveries; direct calls are extra |
| Dependency install | 120 s, or the function's timeout if longer | 2 at once | nothing |

Three more facts matter for choosing limits:

- **An idle function still holds memory.** Its process stays for ten minutes
  after the last call, and opening a repository starts every function it has.
  On the published arm64 image one idle function held 20 MiB, one that
  imports `requests` 33 MiB, and fifty small ones 1,003 MiB together.
- **A function can leave a process behind.** The server stops a function by
  killing its process group. A child started in its own session
  (`start_new_session=True`) is not in that group. In a test it kept running
  after its function was stopped. A child that has ended but was never
  collected keeps its process number too, because the server is the
  container's first process and collects only what it started.
- **Dependency caches are never deleted.** Each version of a function's code
  gets its own. With `google-api-python-client` the installed copy and the
  cache held 275 MiB, and 139 MiB of it stayed after the function was
  removed. Every edit of such a function adds another. The folders of running
  functions stay behind as well when the server is killed.

## The options inside one container

### A cgroup per repository

A cgroup is the kernel's own way to give a group of processes a budget. It is
the only option that is exact: the kernel slows a group that is over its CPU,
refuses a new process, and kills inside the group that is over its memory. A
process cannot leave its group.

**What the host has to allow.** A normal container sees its cgroups
read-only. I tried the one Docker switch that changes this
(`--security-opt writable-cgroups=true`, Docker 29.4). The folder still
belongs to root, and the server runs as user 65532, so creating a group
failed with "Permission denied". As root it worked: a group's memory limit
killed the process in it and nothing else. So it needs all of:

- a container runtime setting the operator turns on: that switch in Docker,
  or `cgroup_writable` in containerd 2.1 and newer for Kubernetes. A pod
  setting for it is a
  [Kubernetes proposal](https://www.kubernetes.dev/resources/keps/5474/)
- a server that starts as root, or a root step before it that hands the
  folder over. Both undo part of today's setup, which runs without root and
  drops every capability but one.

**What it can't catch.** Disk space. It limits how fast a group reads and
writes, never how much it stores.

### The server watches and acts

The server reads the process table, adds up each repository's processes, and
acts on the repository over its limit. This is what #1750 does, with an
action at the end.

**What the host has to allow.** Nothing. The container's own totals
(`memory.current`, `pids.current` and their limits) are readable in a normal
container too, so the server can also act before the container is full.

**What it can't catch.**

- *A fast spike.* Python filled 1 GiB in 0.18 s here. A reading twice a
  second can come too late, and then the container's own limit decides, as
  today.
- *Memory no process owns.* Bytes written to an in-memory file
  (`memfd_create`) count toward the container and toward no process.
- *A process that hides its parent between two readings.* It is seen as a
  process with no known repository.
- *Someone who tries.* This stops an accident and a careless function. It is
  no proof against a function written to beat it.

### Limits on each process

The kernel can limit one process with no help from the host. Two are useful:

- **`RLIMIT_DATA`**, how much memory one process may reserve. Python raises
  `MemoryError`, which I checked on the published image, so the author sees an
  ordinary error with a line number. It catches the fast spike the watcher
  misses. It can't catch many small processes, or shared memory.
- **Niceness and the out-of-memory score.** Both can be set without root. A
  function with a higher niceness gets the CPU after the server does. A
  higher out-of-memory score makes the kernel pick the function before the
  server. The second does nothing on Kubernetes, which by default
  [kills the whole container](https://kubernetes.io/blog/2026/10/06/kubernetes-cgroups-v2-shift/).

Three are not:

- `RLIMIT_NPROC` counts every process of the user, not of the function. The
  server shares that user, and so may other containers on the machine.
- `RLIMIT_CPU` counts from the start of a process. A function's process serves
  many calls, so a healthy busy one would reach it.
- `RLIMIT_AS` counts addresses Python reserves and never uses.

### Compared

| | CPU | Memory | Processes | Disk | Host change |
| --- | --- | --- | --- | --- | --- |
| Cgroup | exact | exact | exact | no | runtime setting, and root at the start |
| Watcher | lowers priority | within about a second | within about a second | yes | none |
| Each process | server goes first | one process at a time | no | one file at a time | none |

## Disk

No option above answers disk. A real quota needs the host to mount the disk
with one, which is the kind of preparation this plan avoids.

**Scratch folders.** The server sizes them, as #1750 does, and counts files as
well as bytes. Over the limit, it stops the function and deletes the folder,
which already happens to every stopped function. Four cases need care:

- a file deleted while still open takes space and is in no folder. The server
  can see it through the process's open files
- a folder the function made unreadable. The server owns it and can open it
  again
- a fast writer. The server also checks the free space of the disk, and below
  a floor it stops the function with the largest scratch folder first
- a folder built to be slow to size. Sizing keeps the bounds it has in #1750:
  200,000 files, 64 levels of folders and one second. A folder with more files
  or levels than that reads low, so it counts as over the limit. Running out
  of the second alone does not, because a busy disk can cause it. The check of
  the disk's free space covers that case.

**Dependencies.** These are written before the function runs, so a limit
refuses the install and nothing is stopped midway. The change that helps most
is deleting what nobody uses: the caches of code that is no longer installed,
and folders left by a server that was killed. Deleting one is safe, because
an install downloads it again.

## What happens over a limit

- **Memory and processes.** First the server closes that repository's idle
  processes. No call fails: the next one starts the function again, in 0.04 s
  here for a small one and 0.4 s for one with `requests`. Only if that is not
  enough does the server stop the running function that holds the most.
- **CPU.** Nothing is stopped. The repository's processes go to the lowest
  priority until they next start.
- **Disk.** Scratch: the function is stopped. Dependencies: the install is
  refused.

Before the container itself is full, at 90% of its memory or processes, the
server does the same to the repository using the most, even one under its own
limit. The memory it compares leaves out file caches, which the kernel gives
back on its own.

## How a person finds out

Today a function the kernel killed says `runner: child exited mid-request`,
which names no cause. It should say what happened and what to do:

> This function was stopped because it used 2.3 GiB of memory. Functions in
> this repository may use 2 GiB together. Handle fewer items per call, or ask
> the server's operator to raise the limit.

- The error appears where function errors already do: the failed delivery, the
  sync status, the function's run, the reply to a direct call and the tool
  result an agent reads. It carries a new reason, `function_limit`, so the
  console can show it as more than text.
- A function over the limit by itself fails for good, because a retry would do
  the same. One that was stopped because the repository was over together
  fails as temporary, and
  [the usual retries](../functions.md#the-interface) apply.
- The operator gets a log line and a count per repository and resource.

## Choosing the numbers

A limit is right when no function people run today reaches it.

1. Collect #1750's peaks for at least two weeks on each server that reports
   metrics. The period has to include a server restart, which starts every
   function at once, and one full re-sync of a large account.
2. Take the largest peak any repository reached and multiply it by four.
3. Never go below a floor. The floors I would start from are 2 GiB of memory,
   512 processes and threads, 2 GiB of scratch and 5 GiB of dependencies.
   Both the floors and the factor are proposals until step 1 has numbers.
4. Run report-only for one release. Any repository that would have been
   stopped gets looked at, and the number goes up if its function was fine.

The operator sets the defaults and can give one repository its own, in the
defaults file that already holds
[each repository's allowance](../operations.md#operator-defaults). `0` turns a
limit off.

## The steps

| Step | What lands | Who would notice |
| --- | --- | --- |
| 1. Measure | [#1750](https://github.com/geoah/substrate/pull/1750) | nobody |
| 2. Clean up | delete unused dependency caches and leftover folders; collect ended processes; raise the functions' niceness and out-of-memory score | nobody on a server with CPU to spare. On a full one functions get slower and the server faster |
| 3. Say why | the error text and the `function_limit` reason, used at first where the kernel killed a function | people read a clearer error |
| 4. Report | limits in report-only mode: a log line and a count, no action | nobody |
| 5. Enforce | dependencies and scratch first, then memory and processes, then CPU priority. Each can be turned off alone | a repository over a limit |
| 6. Leftovers | stop the processes a function leaves behind when it is stopped | a function that relies on one |

Step 5 lands with a decision record for the choice between the watcher and a
cgroup. Until then this page holds the reasoning, because a record is accepted
in the change that lands its code.

A cgroup stays possible later. The limits, the messages and the numbers would
be the same, and only the part that acts would change.

## Who is affected and how they move

Steps 1 to 4 change nothing a repository does. Step 5 affects a repository
whose functions pass a limit, and step 6 one whose function starts a helper and
expects it to stay. Report-only mode names both before anything is stopped:
step 4 counts leftover processes too.

For them, in order: split the work into smaller calls, which a function can
do today by returning `host.page.more(cursor)`, or have the operator raise that
repository's limit.
Rolling back is one setting, `0`, and needs no older version, because no step
stores anything.

## What was decided

The owner decided on 2026-12-22:

1. **A limit that acts within about a second is enough.** The exact
   alternative needs a runtime setting and a server that starts as root.
2. **Limits are on by default after the report-only release.** Off by default
   would protect only the operators who read about it.

Still open: the floors and the factor of four. They are decided with step 1's
numbers.
