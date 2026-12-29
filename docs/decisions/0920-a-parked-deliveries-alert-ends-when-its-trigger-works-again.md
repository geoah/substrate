---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0920. A parked-deliveries alert ends when its trigger works again

## Context and Problem Statement

An alert that stays open after the problem ended hides the next one. The
alert `trigger.parked/<trigger id>` closed only when no parked delivery of the
trigger stood
([0148](0148-an-ongoing-problem-is-one-alert-record-written-under-the-callable-it-is-about.md)).
A schedule's and a sync's later run retires the older parks
([0142](0142-a-schedule-fire-that-settles-retires-its-triggers-older-parked-fires.md),
[0178](0178-a-sync-delivery-that-settles-ok-retires-the-accounts-older-parks-of-the-same-callable.md)),
but a webhook's or a record change's does not, since each of those deliveries
is work of its own. One such trigger had parked 188 deliveries on one bad day,
had worked for days since, and still held its alert open.

## Considered Options

- Leave the alert open until a person retries or forgets every park.
- Retire the older parks of every trigger when a later run settles ok.
- Close the alert when a later run settles ok, in that run's transaction.
- Close the alert when a later run settled ok and the newest park is older
  than the health window, and keep the parks.

## Decision Outcome

Chosen: the last. An alert says that something is broken now, and the ledger
says which deliveries wait. Retiring the parks was rejected because it drops
work nobody looked at: the change a parked delivery carried is not in the later
one. Closing at the first ok run was rejected because a trigger that parks one
delivery in ten would open and close its alert all day, and each opening wakes
every notifier.

The pass that reads health resolves the open parked-deliveries alert of a
trigger whose newest park (`trigger_failures.parked_at`, which a failed retry
moves) is older than `SUBSTRATE_HEALTH_FAILING_AFTER` and whose newest `ok` run
is newer than that park. The next park opens it again. This amends 0148's rule
that the alert resolves once no park stands.

### Consequences

- Good, because the open alerts are the problems of now, and the ones open
  today for triggers that work close at the first pass after the upgrade.
- Bad, because a delivery that parked and was never retried is then shown only
  as the parked count of its trigger and in `substratectl trigger failures`.
- Bad, because a trigger that parks at least once an hour keeps the alert
  open though most of its runs succeed.

### Confirmation

`internal/engine/health_db_test.go`:
`TestAParkedAlertClosesOnceLaterRunsSucceed` and
`TestAParkedAlertStaysOpenInsideTheWindow`.
