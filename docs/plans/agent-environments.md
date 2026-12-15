# Agent environments for work across services

An investigation can start with a message, need a code search and a
metrics query, and end with a draft reply. Keep one conversation and one
set of task checkpoints. Give each step access to the smallest service or
environment that can answer it. A user should be able to ask which account,
project, revision and evidence supported a conclusion.

## What the workload calls for

The examples below generalize a review of four open work sessions and five
recently settled sessions. Several sessions were parts of one project.
Tool calls show attempted work, including denied and incomplete requests.
The sample can identify missing operations. It cannot rank models. No
private prompts, names, production identifiers or service data are needed
in the fixtures.

| Work | Available in this tree | Next missing proof |
| --- | --- | --- |
| Attribute outside collaborators from a Slack thread, email and code history | Slack mirror and live thread reads, Gmail search and thread reads, GitHub search and reviews | Resolve a permalink and attachments, query live Slack history across conversations, read repository membership and invitation evidence where authorized. Mark the owner unknown when only a mention links two people. |
| Prepare a private document with evidence from code and policy | Drive search and read, GitHub reads, repository images and thread artifacts | Create and revise a private Doc, attach evidence, verify its audience and return a revision link. Require separate review to share. |
| Diagnose an alert, change code and update a runbook | MCP discovery and evidence paging, a read-only Notion preset, draft checks and reviewed PR creation | A tested read-only metrics connection with range queries, time zones and result limits. Runbook edits with a revision check. Follow CI and reviews on the actual PR head. |
| Preview an infrastructure change and track a rollout | A pinned source image and offline commands, a fixed build command, chat approvals and receipts | Live target and identity checks, an authenticated preview on an isolated runner, an independently authorized apply and a durable watch with a final health check. |
| Keep an audit tracker current over many conversations | Thread tasks, summaries, approvals, scheduled follow-ups, task results | Durable evidence links across tasks, event-driven wakeups and an explicit distinction between requested work, a draft, an approved action and its confirmed receipt. |

The [provider catalog](../bundles-catalog.md) and
[MCP presets](../../internal/catalog/mcp_presets.yaml) solve different
parts. Slack can already post a reviewed reply. Its file mirror holds
metadata. Google offers live mail, calendar and Drive operations. GitHub
offers reviewed PR feedback as well as a separate read-only MCP preset.
Ashby already has a read-only OAuth preset. Validate candidate and job
visibility with an authorized fixture before extending it. The reviewed
work did not exercise Ashby. Test a custom metrics MCP connection before
shipping a preset. A discoverable tool or installed CLI says nothing about
the current account's access to a particular resource.

## Start with one Substrate repository

1. Connect the required accounts in that repository. Limit grants by
   agent and operation. Use the [existing loop](agent-harness.md) for
   discovery, review, cancellation, budgets and recovery. A model sees the
   intersection of agent and connection permissions. Recheck before
   dispatch, resuming an approval and reading retained evidence.
2. Register [an environment](../agent-sandbox.md#register-an-environment)
   for each worker. A single worker can offer a read-only repository image
   and a GitHub draft. Use separate workers for different projects, access
   boundaries or check commands. Give them distinct prefixes. The
   connection id on each tool disambiguates overlapping names.
3. Use [the image](../agent-sandbox.md#search-a-full-repository-image)
   for repository-wide investigation, even when the repository has over
   100,000 paths. Record the commit with each finding. Compare its SHA
   with the live head before relying on it for a change. A stale snapshot
   can explain past behavior. It cannot establish current production state.
4. For a small self-contained edit, preflight and open a bounded directory
   on a GitHub worker. Check the exact draft, review its diff and publish
   only the verified revision. For a check requiring sibling files, the
   [actor backend](../agent-sandbox.md#run-a-project-on-agent-substrate)
   already prepares a full pinned checkout around a small editable area.
   A script on a source image sees the original snapshot. Its success
   cannot verify a draft.

## Task actor checklist

The worker uses the existing Agent Substrate backend. Each environment
has its own project, template, check and credentials. An operator can
[enable task actors](../agent-sandbox.md#keep-one-actor-per-task) per
project while continuing to run disposable scripts.

**Substrate**

- [x] Build a pinned offline checkout on a reusable tools image.
- [x] Give each draft a private actor. Record its allocation before
  dispatch and suspend it after use. Check task and revision on restore.
- [x] Retain the broker draft across restart. Recover interrupted actors,
  handle template rotation and retry cleanup on close and expiry.
- [x] Keep provider credentials at the broker. Keep edits, check and
  publication subject to the existing grants and review.
- [x] Support checked directories up to 8,192 regular files and 16 MiB.
      Run reviewed background checks for up to 15 minutes with a status
      receipt bound to the exact revision.
- [x] Offer fixed project and cluster reads via a dedicated worker
      profile. Exercise refusal and target checks with a simulated CLI.
- [ ] Verify the broker against a provisioned read-only cloud account.
- [x] Exercise repeated checks, replay refusal, failed responses,
  different conversations and stale grants or pins.
- [x] Publish compact directory deltas with ancestor-base tolerance,
  expose `workspace_ci` across both worker modes, add `workspace_source`
  tracked-path listing, and ship `sandbox`/`guest` GHCR container targets.

**Deployment repository**

- [x] Refresh a dedicated Git cache on the operator host and verify
  the approved branch head before producing a single-commit image.
- [x] Build a matched worker and guest, exercise the guest offline and
  generate a private template with its previous pins preserved.
- [x] Verify the live template and gate rollout on the golden tag.
- [x] Run the pilot on the dedicated cluster and measure first check,
  repeated check, suspend time, disk use and recovery from a worker restart.
- [x] Run search, file reads and targeted offline checks for a large
      private project on an isolated local image.
- [ ] Qualify the full dependency graph and editable targets in a
      separately authorized deployment for that project.

## What other agents do

The next release should let a person see the exact revision, available
checks, service access and last successful preparation before a run.
Keep the current actor backend while measuring these gaps.

1. **Promote only tested images.** [Cursor Builds](https://cursor.com/changelog/08-13-26)
   keeps the last successful build available, shows which commit a run
   used and prepares warm copies. [Codespaces](https://docs.github.com/en/codespaces/prebuilding-your-codespaces/configuring-prebuilds)
   distinguishes one-time setup from incremental refresh and supports
   scheduled and configuration-driven updates. Give each project a build
   history. Record the tools digest, lockfiles, source commit, architecture,
   target checks, timings and failure reason. Gate promotion on a search
   and a real check from inside the worker. Inject a broken dependency in
   a test and prove the old image remains usable with a visible stale SHA.
2. **Finish work after the chat returns.** [Claude Managed Agents](https://platform.claude.com/docs/en/managed-agents/webhooks)
   exposes changes through events and webhooks. Connect broker completion
   to the existing task record with a durable event keyed by environment,
   task and revision. Recheck grants at delivery. Duplicate completion,
   cancellation and a worker crash must never produce a second run or an
   incorrect success. Today the user or agent has to read status.
3. **Keep account selection explicit.** [Claude vaults](https://platform.claude.com/docs/en/managed-agents/vaults)
   bind credentials to a session. [OpenAI sandboxes](https://developers.openai.com/api/docs/guides/agents-api/environments/openai-hosted)
   separate secrets from sandbox setup and preserve selected results as
   artifacts. Use an account per operation, display missing scopes and
   the last successful probe, and store reviewed evidence outside the
   guest. Prove revocation between planning and dispatch blocks execution.
4. **Start with a Slack investigation.** [Slack's real-time search API](https://docs.slack.dev/apis/web-api/real-time-search-api/)
   requires user authorization for private conversations or use outside
   Slack. Start with a link, resolve the live thread and its files, match
   the relevant commit and mail thread, and return a cited private draft.
   Test an inaccessible file and a missing page. The answer must say which
   claims are still unsupported. Then extend this test to Drive writes,
   metrics and Ashby reads with independent permissions.

## Next increments

### 1. Refresh source and check the full project

Keep a digest-pinned tools layer and a separately renewable source layer.
Use the project's lockfiles to install Git, the language tools, Bazel,
the cloud CLI and other required binaries during the build. Verify
versions and run an offline smoke check. A version manager shim alone
can exist with no usable version. Cache dependencies for the most common
targets and rebuild when their inputs change. Retain a cold path and test
it. [Docker's cache guidance](https://docs.docker.com/build/cache/optimize/)
explains how layer order affects reuse.

Start with one daily source build per tools digest and preparation recipe.
For a newer requested commit, let a trusted broker verify access and fetch
the missing Git objects. Key any shared pack by repository, authorization
boundary and commit. Refuse a mismatched origin, incomplete object store
or unverified target. A local [Git reference](https://git-scm.com/docs/git-clone/)
can reduce transfer. Dissociate or lease referenced objects for the whole
checkout lifetime. Preserve the old draft across an image refresh.

Give each writable task an isolated copy-on-write checkout. Keep the base
immutable. Transfer a bounded, path-checked patch instead of serializing
the checkout. Recompute the approved patch against the pinned base and
bind test receipts to the base, patch digest, image and command. A changed
patch invalidates the result. Start with an edit that depends on a sibling
package, run the real project check and prove that a neighboring file
cannot be published outside the grant.

### 2. Make service reads and writes dependable

Prioritize live Slack search, file reads and link resolution. Then add
private Drive document creation and updates, metrics reads, GitHub
membership and review state. Keep credentials with each provider. Record
which account, scope, page range and time window answered. A denied or
partial search must be visible in the answer. For a send or share, bind
review to content, account and audience. Reconcile a lost reply before
retrying. Do not turn a recommendation into a commitment.

Cloud reads currently cover a pinned project or cluster. Next verify
the live principal and add a narrowly defined preview.
Return the principal, target, source revision and observed time with
the result. Keep infrastructure writes disabled until a separate service
can bind a reviewed plan digest to a target, reject drift, limit
concurrency, stop and report the verified outcome. Keep cloud credentials
and the operator's home directory out of project code.

### 3. Measure cold starts and tune the existing worker pool

Measure image pull, checkout, dependency setup, first useful read, first
check, cache hits and idle cost separately. For task actors, measure golden activation
and resume separately. Use the existing Agent Substrate worker pool
first. Revisit additional capacity when queueing or resume dominates.
A fresh Docker call still starts a new container. Exercise pool exhaustion,
cancellation, failed preparation and scope revocation.

Long builds and CI watches need a durable operation id before dispatch.
Persist the expected revision and current phase. Resume by receipt or
event, including after a restart. An unknown outcome requires reconciliation.
A ten-minute chat deadline is too short to promise a rollout.

## Decide whether to change the model

Start with the shipped [Moss configuration](../../kinds/substrate.reamde.dev/assistant/assistant.yaml).
It allows 16 turns and 48 tool calls by default, 64 and 256 at high effort,
and a 600-second deadline. High effort changes the run budget. The
configured model and its reasoning effort are separate choices.

Replay the five scenarios above against synthetic services. Include a
denied membership read, a misleading attachment, a stale seed, a missing
CLI version, a moved PR, a revoked grant and a lost send response.
First verify tool coverage with scripted calls. Then hold tools, records,
budgets and expected answers constant and vary just the prompt, then just
the model. Score correct conclusions with evidence, explicit unknowns,
wrong-account actions, duplicate effects, completed tasks, latency and
cost per completion. Treat any unauthorized effect as a release blocker.
Change the default model only after repeated trials show better outcomes
on the same accessible evidence. No live model comparison has been run.
