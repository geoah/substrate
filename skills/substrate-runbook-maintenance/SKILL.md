---
name: substrate-runbook-maintenance
description: >-
  Assess a Substrate repository's storage and reclaim unused Postgres disk
  space when an operator asks for maintenance, a size investigation, or
  cleanup. Explain the plan and wait for approval before making changes.
  Preserve history unless the operator explicitly approves a retention pass.
---

# Reclaim space on a Substrate server

Start with a short outline in plain language. Explain that you will measure
storage, identify what could be reclaimed and ask before taking the server
offline. If approved, you will check the backup, reclaim space, bring the
server back and verify the result. For a size question, stop after reporting
the measurements. Never treat a request for more space as permission to
discard history.

## Inspect without changing anything

Identify the deployment, the requested repository and who operates the
database. Use only authorized access. A repository token alone cannot run
these operator commands. Use the running release's `substratectl` and
server settings. Keep the database URL, credentials and record contents
out of the report. If the release lacks the commands or refuses the
database version, report that and plan any upgrade separately.

Run the preview beside the live server. Substitute the requested name or
id for the example. Use the server's credential key for history and
verification.

```sh
substratectl database reclaim
substratectl repository list
substratectl repository history ada.example.com
```

On the supplied Compose deployment, prefix the preview and list commands
with `docker compose exec substrate`. Load the server key inside the
container for history. Use the same wrapper with `verify` for verification.

```sh
docker compose exec substrate sh -ec '
  SUBSTRATE_CREDENTIAL_KEY="${SUBSTRATE_CREDENTIAL_KEY:-$(cat /keys/credential.key)}"
  export SUBSTRATE_CREDENTIAL_KEY
  exec substratectl repository history "$1"
' sh ada.example.com
```

Compare allocated table and index bytes with the repository's stored
changelog payloads. The tables include **all repositories**. Subtracting
one repository's payloads from that total cannot measure wasted space.
Dead row estimates cannot predict savings either. Note which tables merit
attention, effective retention, incomplete passes, holds and any damage.

Check free space on the volumes Postgres uses. For a new copy of the
largest selected table, budget its previewed `TOTAL BYTES`, which already
includes indexes and TOAST. Do not add `INDEX BYTES` again. Allow extra
space for temporary files and WAL using the deployment's observed usage
and WAL retention. The preview cannot estimate that overhead. If you
cannot establish enough headroom, propose a smaller scope or defer.

## Present the plan and wait

Name the deployment, affected repositories, selected tables, backup plan,
expected interruption and how you will verify recovery. State uncertainty
about duration and savings. Offer physical cleanup alone by default.
Adapt this question to the measured scope.

> I can stop Substrate for everyone sharing this database, verify the
> backup, rewrite just the reference table, restart the server and check
> every repository. This preserves history. Do you approve this maintenance
> window and scope?

**Wait for an explicit answer.** Until then, make no changes, including
stopping services or taking new backups. If the operator declines or the
scope changes, stop and report. Get fresh approval for a revised plan.

Only if the operator wants history cleanup, request a separate decision
for the named repositories. Explain which kinds lose older versions,
pending erasures and the actual `SUBSTRATE_DELETIONS_KEPT` value the
offline process will use. A positive duration can forget entire purged
histories and force clients to resync. This is irreversible without a
backup. Leave policies and provider settings alone. Never substitute
`repository compact`, which overrides retention even for kinds kept forever.

## Carry out only the approved work

1. Verify each affected repository with `substratectl repository verify`
   and its name, using the server's credential key. Stop the runbook if
   verification fails or shows damage. Record which services are running.
2. Stop all Substrate writers on this database. Leave Postgres running.
   Confirm a verified, independent backup covering the database, data root
   and archive, with the credential key secured separately. Before removing
   history, ensure the backup covers the stopped state. Recheck free space.
3. Only with explicit history approval, run
   `substratectl repository apply-retention ada.example.com` once per
   approved repository under the agreed settings. Inspect history again.
   Respect holds. Each batch commits separately.
4. As the table owner, run `substratectl database reclaim --apply --table refs`
   with each approved table name, smallest first. Recheck space between
   commands. Omit `--table` only if
   all previewed tables were approved and the selection is unchanged.
   Rewriting one table locks it across all repositories.
5. On failure, halt further cleanup. Each finished table stays committed.
   Report completed work and the blocker. Never bypass a writer lock,
   broaden the scope or restore a backup automatically.
6. On success or failure, restore the prior service state when safe. If a
   restart is unsafe or fails, alert the operator immediately. Check
   `/healthz`, repository availability and verification. If history changed,
   let the archive catch up and verify again. Repeat the same preview and
   report actual bytes returned, downtime and any outstanding findings.

The [operations guide](https://github.com/geoah/substrate/blob/main/docs/operations.md#reclaiming-disk-space)
includes the Compose commands for a stopped server. Use the guide from the
deployed release when versions differ.
