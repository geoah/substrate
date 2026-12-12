# A harness for longer tasks

**Keep the Go loop.** The engine already records every tool result and
approval, claims one turn per thread, applies the calling person's grants,
meters provider calls and resumes after a decision. Moving those duties
across a second process would require proving that both sides agree about
who may act and which effects already landed. [Decision 0008](../decisions/0008-keep-the-loop-do-not-adopt-adk-go.md)
still applies.

[Pi's agent loop](https://github.com/earendil-works/pi/tree/main/packages/agent)
provides useful boundaries for preparing a request, executing tools and
accepting steering. Its [compaction design](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/compaction.md)
separates session history from what the next model call reads.
[Anthropic's tool search](https://www.anthropic.com/engineering/advanced-tool-use)
suggests how to keep many operations reachable without sending every
definition. These ideas fit the existing loop and work across providers.
Revisit a separate runtime if a proof of concept improves completed tasks
per dollar on the same fixtures while passing the replay, revocation,
approval and restart tests.

## P0 · Shipped here

- **Find the right tool.** Filter by grants first, search large catalogs
  locally and load a bounded set of typed tools on demand. Check the target
  again at dispatch and approval. A model can follow a search with a second
  search and detail reads across services. The [GitHub preset](../agents.md#remote-mcp-tools)
  supports read-only investigation without importing a repository.
- **Keep working through large reads.** Count newly selected tools and
  result batches against the context window. Retain recent evidence and
  outstanding decisions, shorten older successful reads in model requests,
  and keep the transcript for replay. A single oversized latest batch can
  still fill the window. [Compaction](compaction.md) covers the retry rule.
- **Choose how hard to try.** [Chat effort](../agents.md#chat-effort) sets
  limits for one run independently of model reasoning and permissions.
  A high-effort run may use more calls but still has a ten-minute deadline.
- **Test generated code.** The [optional worker](../agent-sandbox.md)
  executes one approved script in a fresh offline guest. Tests exercise
  discovery, a delayed approval, policy changes and disposable execution.

## P1 · Complete repository tasks over several runs

The [workspace worker](../agent-sandbox.md#keep-a-repository-task-across-runs)
implements the draft, checkpoint, build and reviewed publication flow.
The [result reader](agent-evidence.md) supports bounded paging and joins
for one run. Extending the scope of stored evidence, cumulative model cost
limits per task and live comparative evaluations remain future work.

1. **Durable task progress.** Keep the goal, acceptance checks, completed
   steps, next action, source revisions and evidence references as records
   tied to the root thread. Checkpoint after each verified step. Reconcile
   a dispatched operation by its id before a retry. Pause on ambiguity or
   exhausted cumulative time, cost or retry budget. A restarted task must
   pass the same checks without creating a second branch or pull request.
   [Long-running agent guidance](https://www.anthropic.com/engineering/effective-harnesses-for-long-running-agents)
   describes the value of explicit handoffs and acceptance tests.
2. **Resumable workspaces.** Bind an expiring isolated workspace to the
   repository, initiating identity and task. Materialize a pinned commit
   through a broker, retain patches and test artifacts by digest, and
   provide bounded file, diff, build and test operations. Give the guest
   no reusable source-control credentials. Require review of the exact
   diff and base revision before opening a pull request. Exercise worker
   loss, cancellation and grant revocation between build and publish.
3. **Paginated evidence.** Store large results behind scoped expiring
   handles. Let the model select fields, filter or join pages and read
   small excerpts with source references. Account for bytes as well as
   calls. Test a cross-service query with duplicate ids, stale cursors,
   partial errors and a source revoked between pages.
4. **Evaluate outcomes.** Replay representative tasks with fixed provider
   fixtures and run opt-in model trials. Track task completion, unsupported
   claims, repeated calls, cost, latency, prompt size and recovery after
   interruption by effort. Include negative cases for instructions embedded
   in source files, issue text and tool output.

## P2 · Deployment and computer use

The first [release target](../agent-sandbox.md#deploy-a-verified-build)
promotes a verified ZIP to a versioned Lambda alias. The worker records
intent, checks the candidate and the live service, and verifies conditional
rollback. A broader rollout needs per-target health contracts, independent
release retention and a reconciliation procedure for each remote API.

The [offline desktop](../agent-sandbox.md#use-an-offline-desktop) offers a
calculator and editor with a private display, short-lived observations,
per-action review and a visible stop control. Keep networked destinations
and real accounts disabled until destination restrictions, credential
isolation and redaction are verified for each application.

High effort alone cannot grant publishing, deployment or desktop access.
Each operation needs a current grant and an audit trail.
