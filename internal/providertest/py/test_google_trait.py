"""The google sync bodies' account patches, without a database or uv.

bodyunit_test.go writes the four `sync*` function bodies of
kinds/providers.substrate.reamde.dev/google/bundle.yaml into the directory
named by SUBSTRATE_BODIES_DIR and runs this file under `python3 -I`. Each
body's top level is exec'd into its own namespace, exactly the code the
runner registers, so a case calls the shipped helper and not a copy of it.
The bodies import the standard library alone.
"""

import datetime
import io
import json
import os
import unittest
import urllib.error
from unittest.mock import patch

STREAMS = ("contacts", "gmail", "calendar", "drive")
NOW = "2026-10-13T10:00:00Z"
REQUESTED = "2026-10-13T09:59:00Z"
EARLIER = "2026-10-13T09:00:00Z"
WALL = "2026-10-13T10:02:00Z"
PAST = "2020-01-01T00:00:00Z"


def _load(stream):
    path = os.path.join(os.environ["SUBSTRATE_BODIES_DIR"], "sync%s.py" % stream)
    with open(path, encoding="utf-8") as f:
        source = f.read()
    namespace = {"__name__": "sync" + stream}
    exec(compile(source, path, "exec"), namespace)
    return namespace


BODIES = {stream: _load(stream) for stream in STREAMS}


def _bare(status):
    """A legacy `*SyncStatus` string as the trait's fields hold it: the
    sentence, without the `erroring: ` prefix (#1299)."""
    return status[len("erroring: "):] if status.startswith("erroring: ") else status


def _account(**props):
    base = {"tokenStatus": "connected"}
    for stream in STREAMS:
        base["enabled" + stream.capitalize()] = True
    base.update(props)
    return base


class _Effects:
    def __init__(self):
        self.ops = []

    def put(self, kind, rid, properties=None, **_):
        self.ops.append(("put", kind, rid, properties))

    def patch(self, kind, rid, properties=None, **_):
        self.ops.append(("patch", kind, rid, properties))

    def delete(self, kind, rid, **_):
        self.ops.append(("delete", kind, rid, None))


class _Sink(_Effects):
    """Both doors a `_erroring` copy writes through: contacts and calendar
    patch `host.effects`, gmail and drive a batch."""

    def __init__(self):
        super().__init__()
        self.effects = self


class _Page:
    def __init__(self, resume):
        self._resume = resume

    def resume(self):
        return self._resume

    def more(self, cursor):
        return {"more": cursor}


class _Host:
    def __init__(self, resume=None):
        self.effects = _Effects()
        self.page = _Page(resume)
        self.logs = []

    def log(self, line):
        self.logs.append(line)


class TraitRollupTest(unittest.TestCase):
    """#817: a healthy stream writes another enabled stream's failure."""

    def stamp(self, stream, props, state="ok", started=""):
        # No `started` is a record-sourced delivery, which the dispatcher
        # settles; a scheduled run passes when its walk began.
        return BODIES[stream]["_trait_stamp"](
            props, stream, state, "%s is current" % stream, NOW, completed=True,
            started=started)

    def test_a_healthy_stream_writes_another_streams_failure(self):
        for stream in STREAMS:
            broken = "calendar" if stream == "contacts" else "contacts"
            props = _account(syncStreams={broken: {
                "state": "erroring", "message": "erroring: reconnect needed"}})
            with self.subTest(stream=stream):
                out = self.stamp(stream, props)
                self.assertEqual(out.get("syncState"), "erroring")
                self.assertEqual(out.get("syncMessage"), "reconnect needed")
                # The settle keeps the pair the failing stream wrote.
                self.assertNotIn("syncError", out)
                self.assertNotIn("syncErrorAt", out)
                self.assertEqual(out["syncStreams"][stream]["state"], "ok")

    def test_a_scheduled_run_leaves_the_stored_state(self):
        # Nothing settles a scheduled run, so the state another stream stored
        # after this invocation read the account is not overwritten.
        for stream in ("gmail", "drive"):
            props = _account(syncStreams={"contacts": {
                "state": "erroring", "message": "erroring: reconnect needed"}})
            with self.subTest(stream=stream):
                out = self.stamp(stream, props, started=EARLIER)
                self.assertNotIn("syncState", out)
                self.assertNotIn("syncMessage", out)
                self.assertEqual(out["syncStreams"][stream]["state"], "ok")

    def test_erroring_outranks_throttled(self):
        for stream in ("contacts", "drive"):
            props = _account(syncStreams={
                "gmail": {"state": "throttled", "message": "throttled: 429"},
                "calendar": {"state": "erroring", "message": "erroring: 403"}})
            with self.subTest(stream=stream):
                out = self.stamp(stream, props)
                self.assertEqual((out.get("syncState"), out.get("syncMessage")),
                                 ("erroring", "403"))
        props = _account(syncStreams={"gmail": {"state": "throttled",
                                                "message": "throttled: 429"}})
        out = self.stamp("drive", props)
        self.assertEqual((out.get("syncState"), out.get("syncMessage")),
                         ("throttled", "throttled: 429"))

    def test_a_legacy_sentence_alone_is_a_failure(self):
        props = _account(contactsSyncStatus="erroring: reconnect needed")
        out = self.stamp("gmail", props)
        self.assertEqual((out.get("syncState"), out.get("syncMessage")),
                         ("erroring", "reconnect needed"))

    def test_a_disabled_streams_failure_is_not_the_accounts(self):
        props = _account(enabledContacts=False, syncStreams={"contacts": {
            "state": "erroring", "message": "erroring: reconnect needed"}})
        out = self.stamp("gmail", props)
        self.assertEqual((out.get("syncState"), out.get("syncMessage")),
                         ("ok", "gmail is current"))

    def test_a_failure_writes_its_own_state_and_error(self):
        props = _account(syncStreams={"contacts": {"state": "throttled",
                                                   "message": "throttled: 429"}})
        out = self.stamp("gmail", props, state="erroring")
        self.assertEqual(out.get("syncState"), "erroring")
        self.assertEqual(out.get("syncError"), "gmail is current")
        self.assertEqual(out.get("syncErrorAt"), NOW)

    def test_each_stream_writes_its_own_entry_alone(self):
        # The engine merges `syncStreams` per stream, so an entry read with the
        # account is never written back over the one its stream wrote since.
        for stream in STREAMS:
            props = _account(syncStreams={s: {"state": "ok", "requestedAck": EARLIER}
                                          for s in STREAMS})
            with self.subTest(stream=stream):
                out = self.stamp(stream, props)
                self.assertEqual(list(out["syncStreams"]), [stream])

    def test_a_rate_limit_does_not_hide_a_broken_stream(self):
        props = _account(syncStreams={"drive": {
            "state": "erroring", "message": "erroring: needs reconsent"}})
        for stream in ("contacts", "gmail", "calendar"):
            with self.subTest(stream=stream):
                out = self.stamp(stream, props, state="throttled")
                self.assertEqual((out.get("syncState"), out.get("syncMessage")),
                                 ("erroring", "needs reconsent"))
                self.assertEqual(out["syncStreams"][stream]["state"], "throttled")
                # The newest failure is still the pair's.
                self.assertEqual(out.get("syncError"), "%s is current" % stream)
                self.assertEqual(out.get("syncErrorAt"), NOW)
        props = _account(syncStreams={"drive": {
            "state": "throttled", "message": "throttled: 429"}})
        out = self.stamp("gmail", props, state="throttled")
        self.assertEqual((out.get("syncState"), out.get("syncMessage")),
                         ("throttled", "gmail is current"))

    def test_the_four_copies_agree(self):
        variants = {
            "throttled elsewhere": _account(syncRequestedAt=REQUESTED, syncStreams={
                "gmail": {"state": "throttled", "message": "throttled: 429", "pending": 2},
                "calendar": {"state": "ok", "requestedAck": REQUESTED}}),
            "erroring elsewhere": _account(syncErrorAt=EARLIER, syncStreams={
                "gmail": {"state": "throttled", "message": "throttled: 429"},
                "drive": {"state": "erroring", "message": "erroring: 403"}}),
        }
        for name, props in variants.items():
            for stream in STREAMS:
                for state in ("ok", "throttled", "erroring"):
                    for started in ("", EARLIER):
                        outs = [body["_trait_stamp"](props, stream, state, "fine", NOW,
                                                     completed=True, started=started,
                                                     progress={"phase": "p", "done": 1,
                                                               "total": 1, "pending": 0})
                                for body in BODIES.values()]
                        outs += [body["_trait_restate"](props, stream, state, "fine",
                                                        NOW, asked, bool(started))
                                 for body in BODIES.values() for asked in (False, True)]
                        with self.subTest(props=name, stream=stream, state=state,
                                          started=started):
                            stamps, restates = outs[:4], outs[4:]
                            for out in stamps[1:]:
                                self.assertEqual(out, stamps[0])
                            for out in restates[2::2]:
                                self.assertEqual(out, restates[0])
                            for out in restates[3::2]:
                                self.assertEqual(out, restates[1])


class UnstartedAckTest(unittest.TestCase):
    """#818: gmail and drive answer a record-sourced request on the no-budget
    path, through `main`, where the on-request trigger fired again on every
    change to the account."""

    def account(self, stream, **props):
        body = BODIES[stream]
        values = _account(syncRequestedAt=REQUESTED, **props)
        values[stream + "SyncRequestedAck"] = EARLIER
        return {"id": "acct-1", "kind": body["ACCOUNT_TYPE"], "token": "token",
                "properties": values}

    def run_main(self, stream, acct, record=True, resume=None, budget_ms=0, clock=None):
        body = BODIES[stream]
        cfg = {"accounts": [acct]}
        if budget_ms:
            cfg["inputs"] = {"client": {"properties": {"drainBudgetMs": budget_ms}}}
        envelope = {"record": {"kind": acct["kind"], "id": acct["id"]}} if record else {}
        host = _Host(resume)
        real = body["_clock"]
        if clock is not None:
            body["_clock"] = clock
        try:
            out = body["main"]({"config": cfg, "envelope": envelope}, host)
        finally:
            body["_clock"] = real
        return out, host

    def answered(self, stream, host):
        return [props for op, _, rid, props in host.effects.ops
                if op == "patch" and rid == "acct-1"
                and (props or {}).get(stream + "SyncRequestedAck") == REQUESTED]

    def assert_answered(self, stream, host):
        patches = self.answered(stream, host)
        self.assertEqual(len(patches), 1, host.effects.ops)
        stamp = patches[0]
        entry = stamp["syncStreams"][stream]
        self.assertEqual((entry["state"], entry["requestedAck"], entry["pending"]),
                         ("ok", REQUESTED, 1))
        self.assertEqual(stamp["syncProgress"]["pending"], 1)

    def stepping_clock(self):
        # One second per read: a one-millisecond budget is spent at the plan
        # phase's first look, whatever the machine's speed.
        ticks = iter(range(1_000_000, 2_000_000))
        return lambda: float(next(ticks))

    def test_the_plan_phase_answers_a_record_sourced_request(self):
        for stream in ("gmail", "drive"):
            with self.subTest(stream=stream):
                out, host = self.run_main(stream, self.account(stream), budget_ms=1,
                                          clock=self.stepping_clock())
                self.assertEqual(out, {})
                self.assert_answered(stream, host)

    def test_the_plan_phase_leaves_a_scheduled_request_owed(self):
        for stream in ("gmail", "drive"):
            with self.subTest(stream=stream):
                out, host = self.run_main(stream, self.account(stream), record=False,
                                          budget_ms=1, clock=self.stepping_clock())
                self.assertEqual(out, {})
                self.assertEqual(self.answered(stream, host), [])
                self.assertEqual([op for op in host.effects.ops if op[0] == "patch"], [])

    def test_the_backfill_answers_a_record_sourced_request(self):
        for stream in ("gmail", "drive"):
            body = BODIES[stream]
            cur = body["_fresh"](["acct-1"])
            cur.update({"phase": "backfill", "scheduled": False,
                        "acctCalls": body["MAX_CALLS"]})
            with self.subTest(stream=stream):
                out, host = self.run_main(stream, self.account(stream), resume=cur)
                self.assertEqual(out, {})
                self.assertTrue(any("no invocation budget left to start" in line
                                    for line in host.logs), host.logs)
                self.assert_answered(stream, host)

    def test_a_failing_stream_keeps_its_failure(self):
        # Nothing called Google, so the stream's last failure stands, and its
        # error pair keeps the time the failure was written.
        for stream in ("gmail", "drive"):
            acct = self.account(stream, syncStreams={stream: {
                "state": "erroring", "message": "erroring: reconnect needed"}})
            with self.subTest(stream=stream):
                _, host = self.run_main(stream, acct, budget_ms=1,
                                        clock=self.stepping_clock())
                patches = self.answered(stream, host)
                self.assertEqual(len(patches), 1, host.effects.ops)
                stamp = patches[0]
                entry = stamp["syncStreams"][stream]
                self.assertEqual((entry["state"], entry["message"], entry["requestedAck"]),
                                 ("erroring", "reconnect needed", REQUESTED))
                self.assertEqual(stamp.get("syncState"), "erroring")
                self.assertNotIn("syncError", stamp)
                self.assertNotIn("syncErrorAt", stamp)

    def test_an_answered_request_writes_nothing(self):
        for stream in ("gmail", "drive"):
            acct = self.account(stream)
            acct["properties"][stream + "SyncRequestedAck"] = REQUESTED
            with self.subTest(stream=stream):
                _, host = self.run_main(stream, acct, budget_ms=1,
                                        clock=self.stepping_clock())
                self.assertEqual([op for op in host.effects.ops if op[0] == "patch"], [])


class _Refusing:
    """An opener whose every call Google answers with one HTTP error."""

    def __init__(self, code, body, headers=None):
        self.code, self.body, self.headers, self.calls = code, body, headers, 0

    def open(self, req, timeout=None):
        self.calls += 1
        raise urllib.error.HTTPError(req.full_url, self.code, "refused",
                                     dict(self.headers or {}),
                                     io.BytesIO(json.dumps(self.body).encode()))


class RepeatedFailureTest(unittest.TestCase):
    """#817: a record-sourced delivery that meets the same failure again
    writes its state back over the dispatcher's `running`, whose settle would
    otherwise turn it into `ok` and clear the error pair."""

    UNAVAILABLE = (503, {"error": {"code": 503, "message": "backend unavailable"}})
    NO_SCOPE = (403, {"error": {
        "code": 403, "status": "PERMISSION_DENIED",
        "message": "Request had insufficient authentication scopes.",
        "details": [{"reason": "ACCESS_TOKEN_SCOPE_INSUFFICIENT"}]}})
    RATE_LIMITED = (429, {"error": {"code": 429, "status": "RESOURCE_EXHAUSTED",
                                    "message": "Quota exceeded."}},
                    {"Retry-After": "120"})

    def run_main(self, stream, props, refusal, record=True):
        body = BODIES[stream]
        acct = {"id": "acct-1", "kind": body["ACCOUNT_TYPE"], "token": "token",
                "properties": props}
        envelope = {"record": {"kind": acct["kind"], "id": acct["id"]}} if record else {}
        host = _Host()
        real, opener = body["_OPENER"], _Refusing(*refusal)
        body["_OPENER"] = opener
        try:
            body["main"]({"config": {"accounts": [acct]}, "envelope": envelope}, host)
        finally:
            body["_OPENER"] = real
        # A run that never asked Google repeated no failure.
        self.assertGreater(opener.calls, 0, host.logs)
        return [props for op, _, rid, props in host.effects.ops
                if op == "patch" and rid == "acct-1"]

    def failed_once(self, stream, refusal, state="erroring"):
        """The account as the first failing delivery left it, then as the
        dispatcher's start of the next one leaves it: `running`."""
        props = _account()
        patches = self.run_main(stream, props, refusal)
        self.assertEqual(len(patches), 1, patches)
        first = patches[0]
        self.assertEqual(first.get("syncState"), state)
        self.assertIn("syncErrorAt", first)
        stored = dict(props)
        stored.update({k: v for k, v in first.items() if k != "syncStreams"})
        stored["syncStreams"] = dict(first["syncStreams"])
        stored["syncState"] = "running"
        return stored

    def assert_restated(self, stream, stored, patches, state="erroring"):
        self.assertEqual(len(patches), 1, patches)
        stamp = patches[0]
        self.assertEqual(stamp.get("syncState"), state)
        self.assertEqual(stamp["syncStreams"][stream]["state"], state)
        self.assertEqual(stamp["syncStreams"][stream]["message"],
                         _bare(stored[stream + "SyncStatus"]))
        # Nothing new failed: the pair keeps the first failure's instant.
        self.assertNotIn("syncError", stamp)
        self.assertNotIn("syncErrorAt", stamp)
        self.assertNotIn(stream + "SyncStatus", stamp)

    def test_a_repeated_initial_failure_stays_erroring(self):
        for stream in STREAMS:
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.UNAVAILABLE)
                self.assertNotIn(stream + "LastSyncedAt", stored)
                self.assert_restated(stream, stored,
                                     self.run_main(stream, stored, self.UNAVAILABLE))

    def test_a_repeated_drive_reconsent_stays_erroring(self):
        stored = self.failed_once("drive", self.NO_SCOPE)
        self.assertEqual(stored.get("driveSyncState"), "needsreconsent")
        patches = self.run_main("drive", stored, self.NO_SCOPE)
        self.assert_restated("drive", stored, patches)
        self.assertNotIn("driveSyncState", patches[0])

    def test_a_scheduled_repeat_writes_nothing(self):
        # Nothing settles a scheduled run, so the stored state stands.
        for stream in STREAMS:
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.UNAVAILABLE)
                stored["syncState"] = "erroring"
                self.assertEqual(
                    self.run_main(stream, stored, self.UNAVAILABLE, record=False), [])

    def test_a_scheduled_queue_keeps_its_provenance(self):
        # A scheduled queue reaches its second account through a continuation
        # cursor, which must still say scheduled: nothing settles that run.
        for stream in STREAMS:
            body = BODIES[stream]
            stored = self.failed_once(stream, self.UNAVAILABLE)
            stored["syncState"] = "erroring"
            accounts = [{"id": aid, "kind": body["ACCOUNT_TYPE"], "token": "token",
                         "properties": dict(stored)} for aid in ("acct-1", "acct-2")]
            real, opener = body["_OPENER"], _Refusing(*self.UNAVAILABLE)
            body["_OPENER"] = opener
            ops, logs, resume = [], [], None
            try:
                for _ in range(2):
                    host = _Host(resume)
                    out = body["main"]({"config": {"accounts": accounts},
                                        "envelope": {}}, host)
                    ops += host.effects.ops
                    logs += host.logs
                    resume = ((out or {}).get("more") or {}).get("more")
                    if not resume:
                        break
            finally:
                body["_OPENER"] = real
            with self.subTest(stream=stream):
                self.assertTrue(any("acct-2" in line for line in logs), logs)
                self.assertEqual([op for op in ops if op[0] == "patch"], [])

    def test_a_repeated_rate_limit_keeps_the_error_pair(self):
        # The new wall is written, and is no news: the pair keeps its instant.
        for stream in STREAMS:
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.RATE_LIMITED, state="throttled")
                patches = self.run_main(stream, stored, self.RATE_LIMITED)
                self.assert_restated(stream, stored, patches, state="throttled")
                self.assertIn("retryNotBefore", patches[0])

    def test_a_scheduled_repeated_rate_limit_writes_only_the_wall(self):
        for stream in STREAMS:
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.RATE_LIMITED, state="throttled")
                stored.update({"syncState": "throttled", "retryNotBefore": PAST})
                patches = self.run_main(stream, stored, self.RATE_LIMITED, record=False)
                self.assertEqual(len(patches), 1, patches)
                self.assertEqual(list(patches[0]), ["retryNotBefore"])
                self.assertGreater(patches[0]["retryNotBefore"], stored["syncErrorAt"])

    def test_a_repeat_after_a_reconnect_writes_the_error_pair(self):
        # A reconnect clears the pair and leaves the stream's sentence, so the
        # same failure afterwards is the only failure the account records.
        for stream in STREAMS:
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.UNAVAILABLE)
                stored.update({"syncError": None, "syncErrorAt": None})
                patches = self.run_main(stream, stored, self.UNAVAILABLE)
                self.assertEqual(len(patches), 1, patches)
                stamp = patches[0]
                self.assertEqual(stamp.get("syncState"), "erroring")
                self.assertEqual(stamp.get("syncError"), _bare(stored[stream + "SyncStatus"]))
                self.assertTrue(stamp.get("syncErrorAt"), stamp)

    def test_a_repeat_answering_a_request_moves_the_error_pair(self):
        for stream in STREAMS:
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.UNAVAILABLE)
                stored.update({"syncRequestedAt": REQUESTED,
                               stream + "SyncRequestedAck": EARLIER})
                patches = self.run_main(stream, stored, self.UNAVAILABLE)
                self.assertEqual(len(patches), 1, patches)
                stamp = patches[0]
                self.assertEqual(stamp.get(stream + "SyncRequestedAck"), REQUESTED)
                self.assertEqual(stamp.get("syncState"), "erroring")
                self.assertIn("syncErrorAt", stamp)

    def test_a_repeated_rate_limit_does_not_hide_a_broken_stream(self):
        for stream in ("contacts", "gmail", "calendar"):
            with self.subTest(stream=stream):
                stored = self.failed_once(stream, self.RATE_LIMITED, state="throttled")
                stored["syncStreams"]["drive"] = {
                    "state": "erroring", "message": "erroring: needs reconsent"}
                patches = self.run_main(stream, stored, self.RATE_LIMITED)
                self.assertEqual(len(patches), 1, patches)
                stamp = patches[0]
                self.assertEqual((stamp.get("syncState"), stamp.get("syncMessage")),
                                 ("erroring", "needs reconsent"))
                self.assertEqual(stamp["syncStreams"][stream]["state"], "throttled")
                self.assertNotIn("syncErrorAt", stamp)


class ErroringAgreementTest(unittest.TestCase):
    """The four `_erroring` copies write one account patch for one failure
    their stream already stated, whichever stream they keep."""

    REASON = "google returned HTTP 503"
    CLOCK = datetime.datetime(2026, 10, 13, 10, 0, 0, tzinfo=datetime.timezone.utc)

    # name: (retry_at, scheduled, stored properties, whether the patch
    # carries the error pair or None where nothing is patched).
    SCENARIOS = {
        "repeat": ("", False, {}, False),
        "scheduled repeat": ("", True, {}, None),
        "repeated 429": (WALL, False, {}, False),
        "scheduled repeated 429": (WALL, True, {}, False),
        "new request": ("", False, {"syncRequestedAt": REQUESTED}, True),
        "scheduled new request": ("", True, {"syncRequestedAt": REQUESTED}, True),
        "pair cleared": ("", False, {"syncError": None, "syncErrorAt": None}, True),
    }

    def patch(self, stream, retry_at, scheduled, stored):
        body = BODIES[stream]
        status = "erroring: " + self.REASON
        state = "throttled" if retry_at else "erroring"
        props = _account(syncState="running", syncError=status, syncErrorAt=EARLIER,
                         syncStreams={stream: {"state": state, "message": status}})
        props[stream + "SyncStatus"] = status
        props[stream + "SyncRequestedAck"] = EARLIER
        props.update(stored)
        acct = {"id": "acct-1", "kind": body["ACCOUNT_TYPE"], "properties": props}
        sink, real = _Sink(), body["_now"]
        body["_now"] = lambda: self.CLOCK
        try:
            body["_erroring"](sink, acct, self.REASON, retry_at, scheduled=scheduled)
        finally:
            body["_now"] = real
        self.assertLessEqual(len(sink.ops), 1, sink.ops)
        if not sink.ops:
            return None
        # One spelling for every stream's own keys, so the copies compare.
        out = {}
        for key, value in sink.ops[0][3].items():
            if key == "syncStreams":
                value = {"<stream>": value[stream]}
            elif key.startswith(stream):
                key = "<stream>" + key[len(stream):]
            out[key] = value
        return out

    def test_the_four_copies_agree(self):
        for name, (retry_at, scheduled, stored, pair) in self.SCENARIOS.items():
            outs = [self.patch(stream, retry_at, scheduled, stored)
                    for stream in STREAMS]
            with self.subTest(scenario=name):
                for out in outs[1:]:
                    self.assertEqual(out, outs[0])
                if pair is None:
                    self.assertIsNone(outs[0])
                    continue
                self.assertIsNotNone(outs[0])
                self.assertEqual("syncErrorAt" in outs[0], pair, outs[0])
                self.assertEqual("retryNotBefore" in outs[0], bool(retry_at), outs[0])


class DueTest(unittest.TestCase):
    """An hourly stream stamps when a run FINISHES, seconds after its tick, so
    the next tick must still find it due or "hourly" runs every two hours."""

    def test_a_tick_just_short_of_the_period_is_due(self):
        now = datetime.datetime.now(datetime.timezone.utc)
        for stream in STREAMS:
            due = BODIES[stream]["_due"]
            key = stream + "LastSyncedAt"
            with self.subTest(stream=stream):
                for ago, want in ((datetime.timedelta(minutes=59, seconds=40), True),
                                  (datetime.timedelta(minutes=61), True),
                                  (datetime.timedelta(minutes=50), False)):
                    stamp = (now - ago).strftime("%Y-%m-%dT%H:%M:%SZ")
                    self.assertIs(bool(due(_account(syncFrequency="hourly", **{key: stamp}))),
                                  want, ago)


CAL = BODIES["calendar"]
SERIES = CAL["SERIES_TYPE"]
EVENT = CAL["EVENT_TYPE"]


class _Ids:
    def external(self, prefix, *parts):
        return prefix + "-" + "|".join(str(p) for p in parts)


class _Records:
    def __init__(self, store):
        self.store = store

    def list(self, kind, where=None, first=200, after=None):
        out = []
        for (k, _rid), row in sorted(self.store.items()):
            if k != kind:
                continue
            props = row["properties"]
            ok = True
            for name, cond in (where or {}).items():
                value = props.get(name)
                if isinstance(value, dict):
                    # A reference filters by the row id it names, as the
                    # engine reads `recurrenceOf: {eq: <series id>}`.
                    value = str(value.get("ref") or "").rsplit("/", 1)[-1]
                if "eq" in cond and value != cond["eq"]:
                    ok = False
                if "in" in cond and value not in cond["in"]:
                    ok = False
            if ok:
                out.append(row)
        start = int(after or 0)
        end = start + first
        return {"records": out[start:end], "cursor": str(end) if end < len(out) else ""}

    def get(self, kind, rid):
        return self.store.get((kind, rid))


class _CalHost(_Host):
    """A calendar host over a dict of stored rows; effects are recorded, not
    applied, which is what one invocation's staging sees."""

    def __init__(self, rows):
        super().__init__()
        self.store = {(r["kind"], r["id"]): r for r in rows}
        self.ids = _Ids()
        self.records = _Records(self.store)

    def list(self, filter=None, first=200):
        kinds, ids = set(filter.get("kinds") or ()), set(filter.get("ids") or ())
        return {"records": [r for (k, rid), r in sorted(self.store.items())
                            if k in kinds and rid in ids]}


ACCT = "acct-1"
CREF = "gcal-calendar-acct-1|work"


def _series_row(mid, **content):
    props = {"account": ACCT, "calendar": {"ref": CREF}, "eventId": mid}
    props.update(content)
    return {"kind": SERIES, "id": CAL["_series_id"](_CalHost([]), CREF, mid),
            "properties": props}


def _cancelled_exception(sref, slot):
    return {"kind": EVENT, "id": "%s_%s" % (sref, slot),
            "properties": {"account": ACCT, "status": "cancelled",
                           "recurrenceOf": {"ref": SERIES + "/" + sref}}}


RULE = {"recurrence": "RRULE:FREQ=WEEKLY;BYDAY=MO", "at": "2026-09-28T16:15:00Z",
        "summary": "Monday Ops", "status": "confirmed"}
ZONE = {"timezone": "America/New_York"}


class CalendarVersionsTest(unittest.TestCase):
    def test_sync_now_rereads_the_pending_calendar_after_a_handoff(self):
        calendars = ("work", "home")
        host = _CalHost([])
        for cid in calendars:
            cref = CAL["_calendar_id"](host, ACCT, cid)
            host.store[CAL["SYNC_TYPE"], cref] = {
                "properties": {"syncToken": "old", "syncWalk": CAL["WALK"]}}
        reads = []

        def get(_base, _token, path, params):
            if path == CAL["LIST_PATH"]:
                return {"items": [{"id": cid, "accessRole": "owner"} for cid in calendars]}
            self.assertNotIn("syncToken", params)
            reads.append(path)
            return {"items": [{"id": "lunch", "etag": "old", "updated": NOW,
                               "start": {"dateTime": NOW}, "end": {"dateTime": WALL}}],
                    "nextSyncToken": "new"}

        props = {"calendarVersions": "omit", "enabledCalendar": True, "syncFrequency": "off"}
        acct = {"id": ACCT, "properties": props}

        def request(at):
            props["syncRequestedAt"] = at
            cur = CAL["_fresh"]([ACCT])
            for _ in range(20):
                result = CAL["_drain"](host, ACCT, acct, props, "", "", cur, CAL["_Notes"](cur))
                if "more" not in result:
                    op, _, rid, stamp = host.effects.ops[-1]
                    self.assertEqual((op, rid), ("patch", ACCT))
                    self.assertEqual(stamp["calendarSyncRequestedAck"], at)
                    props.update(stamp)
                    return
                cur = result["more"]["more"]
            self.fail("Calendar sync did not finish")

        with patch.dict(CAL, {"_get": get}):
            # Run out of time between calendars, after the first token commits.
            with patch.dict(CAL, {"_over_budget": lambda cur: cur["cals"] == ["home"]}):
                request(REQUESTED)
            self.assertEqual(props["calendarPending"], ["home"])
            self.assertEqual(props["syncStreams"]["calendar"]["pending"], 1)
            request(NOW)
        self.assertEqual(props["calendarPending"], [])
        self.assertEqual(props["syncStreams"]["calendar"]["pending"], 0)
        self.assertEqual(reads, [CAL["_events_path"](cid) for cid in calendars])
        events = [p for op, kind, _, p in host.effects.ops if op == "put" and kind == EVENT]
        self.assertEqual([(p["etag"], p["updated"]) for p in events], [(None, None)] * 2)

    def test_a_scheduled_run_finishes_the_full_read_a_sync_now_started(self):
        calendars = ("work", "home")
        host = _CalHost([])
        srefs = {}
        for cid in calendars:
            cref = CAL["_calendar_id"](host, ACCT, cid)
            host.store[CAL["SYNC_TYPE"], cref] = {
                "properties": {"syncToken": "old", "syncWalk": CAL["WALK"]}}
            # A series neither calendar has any more.
            srefs[cid] = CAL["_series_id"](host, cref, "gone")
            host.store[SERIES, srefs[cid]] = {
                "kind": SERIES, "id": srefs[cid],
                "properties": dict(RULE, account=ACCT, calendar={"ref": cref},
                                   eventId="gone")}
        reads = []

        def get(_base, _token, path, params):
            if path == CAL["LIST_PATH"]:
                return {"items": [{"id": cid, "accessRole": "owner"} for cid in calendars]}
            reads.append((path, params.get("syncToken")))
            return {"items": [], "nextSyncToken": "new"}

        props = {"enabledCalendar": True, "syncFrequency": "off", "syncRequestedAt": NOW}
        acct = {"id": ACCT, "properties": props}

        def drain():
            cur = CAL["_fresh"]([ACCT])
            for _ in range(20):
                before = len(host.effects.ops)
                result = CAL["_drain"](host, ACCT, acct, props, "", "", cur, CAL["_Notes"](cur))
                for op, kind, rid, content in host.effects.ops[before:]:
                    if op == "put" and kind == CAL["SYNC_TYPE"]:
                        host.store[kind, rid]["properties"].update(content)
                    if op == "patch":
                        props.update(content)
                if "more" not in result:
                    return
                cur = result["more"]["more"]
            self.fail("Calendar sync did not finish")

        with patch.dict(CAL, {"_get": get}):
            with patch.dict(CAL, {"_over_budget": lambda cur: cur["cals"] == ["home"]}):
                drain()
            self.assertEqual(props["calendarPending"], ["home"])
            # The request is spent, so what follows is a scheduled run.
            self.assertFalse(CAL["_requested"](props))
            drain()
        self.assertEqual(props["calendarPending"], [])
        self.assertEqual(reads, [(CAL["_events_path"](cid), None) for cid in calendars])
        self.assertEqual([rid for op, kind, rid, _ in host.effects.ops
                          if op == "delete" and kind == SERIES],
                         [srefs[cid] for cid in calendars])

    def failed_sync(self, phase, cals, requested=True, broken=False):
        """`main` over a Google that answers 503: the calendars whose token it
        cleared, and the host."""
        host = _CalHost([])
        crefs = {cid: CAL["_calendar_id"](host, ACCT, cid) for cid in ("work", "home")}
        for cref in crefs.values():
            host.store[CAL["CALENDAR_TYPE"], cref] = {
                "id": cref, "properties": {"account": {"ref": CAL["ACCOUNT_TYPE"] + "/" + ACCT}}}
            host.store[CAL["SYNC_TYPE"], cref] = {
                "properties": {"syncToken": "old", "syncWalk": CAL["WALK"]}}
        acct = {"id": ACCT, "kind": CAL["ACCOUNT_TYPE"], "token": "token",
                "properties": {"enabledCalendar": True}}
        cur = CAL["_fresh"]([ACCT])
        cur.update({"phase": phase, "cals": cals, "requested": requested})
        host.page = _Page(cur)

        def fail(*_, **__):
            raise urllib.error.HTTPError("u", 503, "x", {}, io.BytesIO(b""))

        if broken:
            host.records.get = fail
        with patch.dict(CAL, {"_get": fail}):
            CAL["main"]({"config": {"accounts": [acct]}, "envelope": {}}, host)
        cleared = {rid for _, kind, rid, props in host.effects.ops
                   if kind == CAL["SYNC_TYPE"] and props["syncToken"] is None}
        return [cid for cid, cref in crefs.items() if cref in cleared], host

    def test_a_sync_now_that_fails_still_owes_the_full_reads(self):
        for phase, cals, requested, want in (
                ("events", ["home"], True, ["home"]),
                # It failed before it had its list of calendars.
                ("calendars", [], True, ["work", "home"]),
                ("events", ["work", "home"], False, []),
                ("calendars", [], False, [])):
            with self.subTest(phase=phase, requested=requested):
                self.assertEqual(self.failed_sync(phase, cals, requested)[0], want)

    def test_a_failure_is_stamped_though_the_owed_reads_are_not(self):
        cleared, host = self.failed_sync("events", ["work"], broken=True)
        self.assertEqual(cleared, [])
        stamps = [p for op, _, rid, p in host.effects.ops if (op, rid) == ("patch", ACCT)]
        self.assertEqual([p["calendarSyncState"] for p in stamps], ["erroring"])

    def test_only_full_reads_clear_previous_version_fields(self):
        host = _CalHost([])
        master = {"id": "m", "recurrence": ["RRULE:FREQ=WEEKLY"],
                  "start": {"dateTime": NOW, "timeZone": "UTC"},
                  "end": {"dateTime": WALL, "timeZone": "UTC"},
                  "etag": "new", "updated": NOW}
        exception = {"id": "exc", "recurringEventId": "m", "status": "cancelled",
                     "originalStartTime": {"dateTime": NOW}, "etag": "new", "updated": NOW}
        page = {"items": [master, exception], "nextSyncToken": "next"}
        with patch.dict(CAL, {"_get": lambda *_: page}):
            CAL["_events"](host, ACCT, "", "", {"cals": ["work"]}, _NoNotes(),
                           omit_versions=True)
        puts = {kind: props for op, kind, _, props in host.effects.ops if op == "put"}
        for name in ("etag", "updated"):
            self.assertIsNone(puts[SERIES][name])
            self.assertNotIn(name, puts[EVENT])
        self.assertEqual(puts[EVENT]["status"], "cancelled")
        self.assertEqual(puts[SERIES]["recurrence"], "RRULE:FREQ=WEEKLY")


class DeletedSeriesTest(unittest.TestCase):
    """A recurring meeting Google deleted must stop computing occurrences: its
    series row keeps the identity its cancelled exceptions point at and
    nothing a window read expands."""

    def stripped(self, host, sref):
        # The zone stays: it keys the slots of exceptions still to arrive.
        puts = [props for op, kind, rid, props in host.effects.ops
                if op == "put" and kind == SERIES and rid == sref]
        self.assertEqual(len(puts), 1, host.effects.ops)
        self.assertEqual(set(puts[0]), set(RULE))
        self.assertTrue(all(v is None for v in puts[0].values()))
        self.assertNotIn("delete", [op for op, *_ in host.effects.ops])

    def test_a_tombstoned_master_with_survivors_loses_its_rule(self):
        series = _series_row("m1", **RULE, **ZONE)
        host = _CalHost([series, _cancelled_exception(series["id"], "20261123T161500Z")])
        cur = {"tombs": [["m1", series["id"]]]}
        self.assertTrue(CAL["_tombstones"](host, ACCT, "work", cur))
        self.stripped(host, series["id"])
        self.assertEqual(cur["tombs"], [])

    def test_a_survivor_google_no_longer_has_is_cancelled(self):
        series = _series_row("m1", **RULE)
        gone = _cancelled_exception(series["id"], "20261208T170000Z")
        gone["properties"].update(status="confirmed", eventId="m1_20261208T170000Z")
        kept = _cancelled_exception(series["id"], "20261215T170000Z")
        kept["properties"].update(status="confirmed", eventId="m1_20261215T170000Z")
        already = _cancelled_exception(series["id"], "20261222T170000Z")
        already["properties"]["eventId"] = "m1_20261222T170000Z"
        host = _CalHost([series, gone, kept, already])
        asked = []

        def fetch(eid):
            asked.append(eid)
            return {"id": eid, "status": "confirmed"} if eid == kept["properties"]["eventId"] else None

        cur = {"tombs": [["m1", series["id"]]]}
        self.assertTrue(CAL["_tombstones"](host, ACCT, "work", cur, fetch=fetch))
        self.assertEqual(sorted(asked), ["m1_20261208T170000Z", "m1_20261215T170000Z"])
        events = [(op, rid, props) for op, kind, rid, props in host.effects.ops if kind == EVENT]
        self.assertEqual(events, [("put", gone["id"], {"status": "cancelled"})])
        self.stripped(host, series["id"])

    def test_a_failed_question_leaves_that_exception_and_goes_on(self):
        series = _series_row("m1", **RULE)
        bad = _cancelled_exception(series["id"], "20261208T170000Z")
        bad["properties"].update(status="confirmed", eventId="m1_bad")
        gone = _cancelled_exception(series["id"], "20261215T170000Z")
        gone["properties"].update(status="confirmed", eventId="m1_gone")
        host = _CalHost([series, bad, gone])

        def fetch(eid):
            if eid == "m1_bad":
                raise urllib.error.HTTPError("u", 403, "Forbidden", {}, io.BytesIO(b""))
            return None

        cur = {"tombs": [["m1", series["id"]]]}
        self.assertTrue(CAL["_tombstones"](host, ACCT, "work", cur, fetch=fetch))
        events = [(rid, props) for op, kind, rid, props in host.effects.ops if kind == EVENT]
        self.assertEqual(events, [(gone["id"], {"status": "cancelled"})])
        self.assertTrue(any("m1_bad" in line for line in host.logs))
        self.stripped(host, series["id"])

    def test_a_throttled_question_fails_the_run_so_it_retries(self):
        series = _series_row("m1", **RULE)
        ex = _cancelled_exception(series["id"], "20261208T170000Z")
        ex["properties"].update(status="confirmed", eventId="m1_x")
        host = _CalHost([series, ex])
        limit = json.dumps({"error": {"errors": [
            {"reason": "rateLimitExceeded"}]}}).encode()
        for code, body in ((429, b""), (503, b""), (401, b""), (403, limit)):
            def fetch(eid, code=code, body=body):
                raise urllib.error.HTTPError("u", code, "x", {}, io.BytesIO(body))
            with self.subTest(code=code), self.assertRaises(urllib.error.HTTPError):
                CAL["_tombstones"](host, ACCT, "work", {"tombs": [["m1", series["id"]]]},
                                   fetch=fetch)
        self.assertEqual(host.effects.ops, [])

    def test_the_time_box_goes_on_where_it_stopped(self):
        series = _series_row("m1", **RULE)
        rows = [series]
        for day in range(1, 6):
            ex = _cancelled_exception(series["id"], "202612%02dT170000Z" % day)
            ex["properties"].update(status="confirmed", eventId="m1_%02d" % day)
            rows.append(ex)
        host = _CalHost(rows)
        clock = [0.0]
        real = CAL["_clock"]
        CAL["_clock"] = lambda: clock[0]
        asked = []

        def fetch(eid):
            asked.append(eid)
            clock[0] += 13           # slow Google, and every one is still live
            return {"id": eid, "status": "confirmed"}

        cur = {"tombs": [["m1", series["id"]]]}
        try:
            for _ in range(10):
                if not cur["tombs"]:
                    break
                CAL["_tombstones"](host, ACCT, "work", cur, fetch=fetch)
        finally:
            CAL["_clock"] = real
        self.assertEqual(cur["tombs"], [])
        self.assertEqual(sorted(asked), ["m1_%02d" % d for d in range(1, 6)])
        self.stripped(host, series["id"])

    def test_survivors_are_asked_about_a_page_at_a_time(self):
        series = _series_row("m1", **RULE)
        rows = [series]
        for day in range(1, 26):
            ex = _cancelled_exception(series["id"], "202612%02dT170000Z" % day)
            ex["properties"].update(status="confirmed", eventId="m1_%02d" % day)
            rows.append(ex)
        host = _CalHost(rows)
        asked = []
        cur = {"tombs": [["m1", series["id"]]]}
        fetch = lambda eid: asked.append(eid)  # noqa: E731 - every one is gone
        calls = 0
        while cur["tombs"]:
            self.assertTrue(CAL["_tombstones"](host, ACCT, "work", cur, fetch=fetch))
            calls += 1
            self.assertLessEqual(len(asked), calls * CAL["TOMB_PAGE"])
        self.assertEqual(calls, 3)
        self.assertEqual(len(set(asked)), 25)
        self.stripped(host, series["id"])
        self.assertEqual(cur["after"], "")

    def test_a_bounded_read_keeps_a_series_that_ended_before_its_floor(self):
        floor = "2026-09-01T00:00:00Z"
        covers = CAL["_read_covers"]
        # A finite rule is kept under a bounded read: its last occurrence can
        # fall anywhere before its end.
        self.assertFalse(covers({"recurrence": "RRULE:FREQ=WEEKLY;UNTIL=20261001T000000Z"}, floor))
        self.assertFalse(covers({"recurrence": "RRULE:FREQ=DAILY;BYDAY=MO;UNTIL=20261129T100000Z"},
                                "2026-11-26T00:00:00Z"))
        self.assertFalse(covers({"recurrence": "RRULE:FREQ=DAILY;COUNT=5"}, floor))
        self.assertFalse(covers({}, floor))
        self.assertTrue(covers({"recurrence": "RRULE:FREQ=WEEKLY;BYDAY=MO"}, floor))
        self.assertTrue(covers({"recurrence": "RRULE:FREQ=WEEKLY;UNTIL=20261001T000000Z"}, ""))
        self.assertTrue(covers({}, ""))
        ended = _series_row("old", recurrence="RRULE:FREQ=WEEKLY;UNTIL=20260101T000000Z")
        open_ = _series_row("open", **RULE)
        host = _CalHost([ended, open_])
        cur = {"stage": "series", "floor": floor, "seen": [], "after": ""}
        CAL["_sweep"](host, ACCT, "work", cur)
        self.assertEqual([(op, rid) for op, _k, rid, _p in host.effects.ops],
                         [("delete", open_["id"])])

    def test_a_full_read_strips_a_series_it_never_reads_as_a_master(self):
        series = _series_row("m1", **RULE)
        host = _CalHost([series])
        item = {"id": "m1_20261123T161500Z", "status": "cancelled",
                "recurringEventId": "m1",
                "originalStartTime": {"dateTime": "2026-11-23T16:15:00Z"}}
        cur = {"syncToken": "", "seen": [], "tombs": []}
        CAL["_stage_events"](host, ACCT, CREF, [item], "UTC", cur, _NoNotes())
        # Nothing on the page: a walk that stops here strips nothing.
        self.assertEqual(self.series_puts(host), [])
        self.assertEqual(cur["candidates"], [series["id"]])
        CAL["_strip_unread"](host, cur)
        self.stripped(host, series["id"])
        self.assertEqual(cur["candidates"], [])

    def test_a_full_read_keeps_a_master_read_on_a_later_page(self):
        series = _series_row("m1", **RULE)
        host = _CalHost([series])
        item = {"id": "m1_20261123T161500Z", "status": "cancelled",
                "recurringEventId": "m1",
                "originalStartTime": {"dateTime": "2026-11-23T16:15:00Z"}}
        master = {"id": "m1", "status": "confirmed", "summary": "Monday Ops",
                  "recurrence": ["RRULE:FREQ=WEEKLY;BYDAY=MO"],
                  "start": {"dateTime": "2026-09-28T16:15:00Z", "timeZone": "UTC"},
                  "end": {"dateTime": "2026-09-28T16:45:00Z", "timeZone": "UTC"}}
        cur = {"syncToken": "", "seen": [], "tombs": []}
        CAL["_stage_events"](host, ACCT, CREF, [item], "UTC", cur, _NoNotes())
        CAL["_stage_events"](host, ACCT, CREF, [master], "UTC", cur, _NoNotes())
        self.assertEqual(cur["candidates"], [])
        CAL["_strip_unread"](host, cur)
        self.assertTrue(all(p.get("recurrence") for p in self.series_puts(host)))

    def test_a_bounded_full_read_keeps_a_series_that_ended_before_its_floor(self):
        series = _series_row("m1", **dict(RULE, recurrence="RRULE:FREQ=WEEKLY;UNTIL=20260101T000000Z"))
        host = _CalHost([series])
        cur = {"floor": "2026-09-01T00:00:00Z", "candidates": [series["id"]]}
        CAL["_strip_unread"](host, cur)
        self.assertEqual(self.series_puts(host), [])

    def test_a_read_naming_too_many_series_strips_none(self):
        series = _series_row("m1", **RULE)
        host = _CalHost([series])
        item = {"id": "m1_20261123T161500Z", "status": "cancelled",
                "recurringEventId": "m1",
                "originalStartTime": {"dateTime": "2026-11-23T16:15:00Z"}}
        cur = {"syncToken": "", "seen": [], "tombs": [],
               "mastered": ["x%d" % i for i in range(CAL["SEEN_MAX"] + 1)]}
        CAL["_stage_events"](host, ACCT, CREF, [item], "UTC", cur, _NoNotes())
        self.assertTrue(cur["stripOverflow"])
        CAL["_strip_unread"](host, cur)
        self.assertEqual(self.series_puts(host), [])

    @staticmethod
    def series_puts(host):
        return [props for op, kind, _rid, props in host.effects.ops
                if op == "put" and kind == SERIES]

    def test_a_delta_leaves_a_master_it_did_not_send(self):
        series = _series_row("m1", **RULE)
        host = _CalHost([series])
        item = {"id": "m1_20261123T161500Z", "status": "cancelled",
                "recurringEventId": "m1",
                "originalStartTime": {"dateTime": "2026-11-23T16:15:00Z"}}
        cur = {"syncToken": "tok", "seen": [], "tombs": []}
        CAL["_stage_events"](host, ACCT, CREF, [item], "UTC", cur, _NoNotes())
        self.assertEqual([rid for op, kind, rid, _ in host.effects.ops
                          if op == "put" and kind == SERIES], [])

    def test_a_full_read_keeps_a_master_read_on_an_earlier_page(self):
        series = _series_row("m1", **RULE)
        host = _CalHost([series])
        item = {"id": "m1_20261123T161500Z", "status": "cancelled",
                "recurringEventId": "m1",
                "originalStartTime": {"dateTime": "2026-11-23T16:15:00Z"}}
        cur = {"syncToken": "", "seen": [], "tombs": [], "mastered": [series["id"]]}
        CAL["_stage_events"](host, ACCT, CREF, [item], "UTC", cur, _NoNotes())
        self.assertEqual([rid for op, kind, rid, _ in host.effects.ops
                          if op == "put" and kind == SERIES], [])
        self.assertEqual(cur["mastered"], [series["id"]])


class SettleTest(unittest.TestCase):
    """An edited occurrence past the end its series was given leaves the day
    when Google no longer shows it, though Google sent no cancellation."""

    ENDED = dict(RULE, recurrence="RRULE:FREQ=WEEKLY;UNTIL=20261116T045959Z;BYDAY=MO")

    @staticmethod
    def exception(sref, day, status="confirmed", **content):
        stamp = "%s-%s-%sT17:15:00Z" % (day[:4], day[4:6], day[6:])
        props = {"account": ACCT, "status": status, "eventId": "m1_" + day,
                 "recurrenceOf": {"ref": SERIES + "/" + sref},
                 "originalAt": stamp, "at": stamp, "endsAt": stamp}
        props.update(content)
        return {"kind": EVENT, "id": "%s_%s" % (sref, day), "properties": props}

    def settle(self, host, series, shown=()):
        """Settle these series; `shown` is what Google names, or a refusal."""
        asked = []

        def ask(mid, since):
            asked.append((mid, since))
            if isinstance(shown, Exception):
                raise shown
            return shown if shown is None else set(shown)

        cur = {"check": [s["id"] for s in series]}
        while CAL["_settle"](host, "work", cur, ask):
            pass
        self.assertEqual(cur["check"], [])
        return asked

    def test_an_exception_past_the_end_google_does_not_show_is_cancelled(self):
        series = _series_row("m1", **self.ENDED)
        before = self.exception(series["id"], "20261109")
        gone = self.exception(series["id"], "20261123")
        moved = self.exception(series["id"], "20261130", at="2026-11-10T09:00:00Z")
        already = self.exception(series["id"], "20261207", status="cancelled")
        host = _CalHost([series, before, gone, moved, already])
        asked = self.settle(host, [series], ["m1_20261130"])
        # From a day before the earliest place either of them is drawn.
        self.assertEqual(asked, [("m1", "2026-11-09T09:00:00Z")])
        self.assertEqual(host.effects.ops,
                         [("put", EVENT, gone["id"], {"status": "cancelled"})])

    def test_an_ended_series_with_nothing_past_its_end_is_not_asked_about(self):
        series = _series_row("m1", **self.ENDED)
        host = _CalHost([series, self.exception(series["id"], "20261109")])
        self.assertEqual(self.settle(host, [series]), [])
        self.assertEqual(host.effects.ops, [])

    def test_a_series_not_ended_by_a_date_is_not_asked_about(self):
        # No instance from now on does not say a series is gone: the next one
        # can lie past what Google expands, and the past ones are history.
        rows = [_series_row("s")]
        for i, rule in enumerate(("WEEKLY;BYDAY=MO", "MONTHLY;INTERVAL=12;BYDAY=1MO",
                                  "YEARLY;INTERVAL=4", "WEEKLY;COUNT=3")):
            rows.append(_series_row("m%d" % i, recurrence="RRULE:FREQ=" + rule))
        ahead = [self.exception(row["id"], "20991123") for row in rows]
        host = _CalHost(rows + ahead)
        self.assertEqual(self.settle(host, rows), [])
        self.assertEqual(host.effects.ops, [])

    def test_an_answer_google_did_not_finish_or_refused_changes_nothing(self):
        series = _series_row("m1", **self.ENDED)
        rows = [series, self.exception(series["id"], "20261123")]
        # A 404 is the series or the whole calendar going after its pages were
        # read, which its own tombstone answers.
        for shown in (None, *(urllib.error.HTTPError("u", code, "x", {}, io.BytesIO(b""))
                              for code in (403, 404, 410))):
            host = _CalHost(rows)
            with self.subTest(shown=shown):
                self.assertEqual(len(self.settle(host, [series], shown)), 1)
                self.assertEqual(host.effects.ops, [])

    def test_a_throttled_question_fails_the_run_so_it_retries(self):
        series = _series_row("m1", **self.ENDED)
        rows = [series, self.exception(series["id"], "20261123")]
        for code in (401, 429, 503):
            host = _CalHost(rows)
            limit = urllib.error.HTTPError("u", code, "x", {}, io.BytesIO(b""))
            with self.subTest(code=code), self.assertRaises(urllib.error.HTTPError):
                self.settle(host, [series], limit)
            self.assertEqual(host.effects.ops, [])

    def test_the_time_box_goes_on_where_it_stopped(self):
        at_once = CAL["SETTLE_AT_ONCE"]
        rows = [_series_row("m%02d" % i, **self.ENDED) for i in range(3 * at_once)]
        host = _CalHost(rows + [self.exception(row["id"], "20261123") for row in rows])
        clock = [0.0]
        asked = []

        def ask(mid, _since):
            asked.append(mid)
            clock[0] = 13.0 * -(-len(asked) // at_once)
            return {"m1_20261123"}

        cur = {"check": [r["id"] for r in rows]}
        with patch.dict(CAL, {"_clock": lambda: clock[0]}):
            calls = 1
            while CAL["_settle"](host, "work", cur, ask):
                calls += 1
        # Two rounds fit in the box, and no series is asked about twice.
        self.assertEqual(calls, 2)
        self.assertEqual(sorted(asked), ["m%02d" % i for i in range(3 * at_once)])

    def test_a_calendar_already_begun_may_finish_past_the_budget(self):
        budget, more = CAL["DRAIN_SECONDS"], CAL["STARTED_SECONDS"]
        # Its last invocation still has to end inside the engine's two minutes,
        # whatever `drainBudgetMs` an owner set.
        self.assertLess(budget, more)
        self.assertLess(more + CAL["TOMB_SECONDS"], 120)
        for started, spent, hops, want in (
                (True, budget + 1, 3, True), (True, more, 3, False),
                (False, budget + 1, 3, False), (True, budget + 1, CAL["HOP_MAX"], False)):
            cur = {"started": started, "startedAt": 1000.0, "hops": hops,
                   "drainBudgetMs": 110000}
            with self.subTest(started=started, spent=spent, hops=hops), \
                    patch.dict(CAL, {"_clock": lambda spent=spent: 1000.0 + spent}):
                self.assertEqual(CAL["_may_finish"](cur), want)

    def test_instances_follow_empty_pages_and_leave_cancelled_ones_out(self):
        pages = [{"nextPageToken": "2"},
                 {"items": [{"id": "a", "status": "confirmed"},
                            {"id": "b", "status": "cancelled"}], "nextPageToken": "3"},
                 {"items": [{"id": "c"}]}]
        seen = []

        def get(_base, _token, path, params):
            seen.append((path, params.get("pageToken")))
            return pages[len(seen) - 1]

        with patch.dict(CAL, {"_get": get}):
            self.assertEqual(CAL["_instances"]("", "", "work", "m1", NOW), {"a", "c"})
        path = CAL["_events_path"]("work") + "/m1/instances"
        self.assertEqual(seen, [(path, None), (path, "2"), (path, "3")])
        with patch.dict(CAL, {"_get": lambda *_: {"nextPageToken": "more"}}):
            self.assertIsNone(CAL["_instances"]("", "", "work", "m1", NOW))

        # A 404 is a refusal, never "Google shows nothing".
        def missing(*_):
            raise urllib.error.HTTPError("u", 404, "x", {}, io.BytesIO(b""))

        with patch.dict(CAL, {"_get": missing}), self.assertRaises(urllib.error.HTTPError):
            CAL["_instances"]("", "", "work", "m1", NOW)

    def test_a_read_checks_its_masters_and_the_series_of_its_live_exceptions(self):
        def exception(mid, status):
            return {"id": mid + "_x", "status": status, "recurringEventId": mid,
                    "originalStartTime": {"dateTime": "2026-11-23T16:15:00Z"},
                    "start": {"dateTime": "2026-11-23T16:15:00Z"},
                    "end": {"dateTime": "2026-11-23T16:45:00Z"}}

        master = {"id": "m1", "status": "confirmed", "summary": "Monday Ops",
                  "recurrence": ["RRULE:FREQ=WEEKLY;BYDAY=MO"],
                  "start": {"dateTime": "2026-09-28T16:15:00Z", "timeZone": "UTC"},
                  "end": {"dateTime": "2026-09-28T16:45:00Z", "timeZone": "UTC"}}
        host = _CalHost([])
        cur = {"syncToken": "tok"}
        CAL["_stage_events"](host, ACCT, CREF, [
            master, exception("live", "confirmed"), exception("dead", "cancelled"),
        ], "UTC", cur, _NoNotes())
        self.assertEqual(cur["check"], sorted(
            CAL["_series_id"](host, CREF, mid) for mid in ("m1", "live")))


class _NoNotes:
    def add(self, *_):
        pass


class OriginPinTest(unittest.TestCase):
    """F-08: every Google sync body pins HTTP(S) loopback or Google alone,
    rejects file://localhost, ftp://, data:, 0.0.0.0, and credentialed URLs,
    and disables File/FTP/Data handlers on _OPENER."""

    HOSTS = {
        "contacts": "people.googleapis.com",
        "gmail": "gmail.googleapis.com",
        "calendar": "www.googleapis.com",
        "drive": "www.googleapis.com",
    }

    def test_api_base_and_pinned_enforce_http_scheme_and_loopback(self):
        local_file = os.path.abspath(__file__)
        for stream, body in BODIES.items():
            host = self.HOSTS[stream]
            with self.subTest(stream=stream):
                self.assertEqual(
                    body["_api_base"]({"inputs": {"client": {"properties": {"apiBase": "http://127.0.0.1:8080/"}}}}),
                    "http://127.0.0.1:8080")
                self.assertTrue(body["_pinned"]("http://127.0.0.1:8080/v1/x", "http://127.0.0.1:8080"))
                self.assertTrue(body["_pinned"]("https://%s/v1/x" % host, "https://" + host))
                self.assertFalse(body["_pinned"]("http://127.0.0.1:9999/v1/x", "http://127.0.0.1:8080"))
                self.assertFalse(body["_pinned"]("https://%s:8443/v1/x" % host, "https://" + host))
                for bad in (
                    "file://localhost" + local_file,
                    "file://127.0.0.1" + local_file,
                    "ftp://localhost/x",
                    "http://0.0.0.0:8080",
                    "http://user:pass@localhost:8080",
                ):
                    with self.assertRaises(RuntimeError):
                        body["_api_base"]({"inputs": {"client": {"properties": {"apiBase": bad}}}})
                    self.assertFalse(body["_pinned"](bad, "http://127.0.0.1:8080"), bad)
                for bad in ("file://localhost" + local_file, "ftp://localhost/x", "http://user:pass@localhost:8080"):
                    self.assertFalse(body["_pinned"](bad, bad), bad)
                for bad in ("file://localhost" + local_file, "ftp://localhost/x", "data:text/plain,hi"):
                    with self.assertRaises(urllib.error.URLError):
                        body["_OPENER"].open(bad)


if __name__ == "__main__":
    unittest.main(verbosity=2)
