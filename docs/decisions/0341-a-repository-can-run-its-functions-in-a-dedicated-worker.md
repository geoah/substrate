---
status: proposed
date: 2026-12-18
decision-makers: Substrate maintainers
---

# 0341. A repository can run its functions in a dedicated worker

## Context and Problem Statement

A per-installation interpreter and the [outside code
sandbox](0220-outside-code-is-confined-and-reviewed.md) isolate individual
bodies. On a shared server, several simultaneous deliveries and wheel installs
still compete with the server and other repositories for memory, CPU, processes
and disk. A host call may itself need to start another function, so a worker
limited to a single running body can deadlock.

## Considered Options

- Keep per-process limits in the server container.
- Give each repository a worker container and keep the host-call backend in
  the server.

## Decision Outcome

Use one dedicated worker per selected repository. Its cgroup and bounded
temporary filesystem cover provisioning and every interpreter together.
A fresh interpreter and writable directory per invocation keep a later call
from inheriting a previous call's provider credentials. Prepared wheels can
be shared read-only within one installation.

The server opens one private stream per invocation. The server already knows
the repository and the applicable grants. It answers the existing host calls
on that stream, makes nested calls under their own grants, checks the returned
effects and owns cancellation. The worker needs neither a server token nor a
database connection. Loss of the worker fails work assigned to it. Changing
placement is an explicit operator action.

### Consequences

- A repository can exhaust its worker while another keeps running.
- Operators must reserve host capacity and provision a private socket volume
  and resource limits for every selected repository.
- Each invocation pays for interpreter startup. Module globals and temporary
  files last one call. Publicly addressed infrastructure needs explicit network
  protection.

### Confirmation

`mise run test:workers` runs two Linux workers with an offline wheel and
provider fixture. It checks that a neighbor completes calls during resource
exhaustion, and exercises cancellation, nested calls and denied destinations.
