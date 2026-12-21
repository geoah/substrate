"""Offline verification of `githubsync`'s `pullsOpen` reconciliation stage.

bodyunit_test.go writes the `githubsync` function body of
kinds/providers.substrate.reamde.dev/github/bundle.yaml into the directory named
by SUBSTRATE_BODIES_DIR and runs this file under `python3 -I`.
"""

import copy
import os
import sys
import types
import unittest
from unittest import mock


def _load():
    req = types.ModuleType("requests")

    class _RequestException(Exception):
        pass

    req.exceptions = types.SimpleNamespace(RequestException=_RequestException)
    sys.modules.setdefault("requests", req)

    path = os.path.join(os.environ["SUBSTRATE_BODIES_DIR"], "githubsync.py")
    with open(path, encoding="utf-8") as f:
        source = f.read()
    namespace = {"__name__": "githubsync"}
    exec(compile(source, path, "exec"), namespace)
    return namespace


BODY = _load()


class _FakeRecords:
    def __init__(self, rows_by_kind):
        self.rows_by_kind = rows_by_kind
        self.list_calls = []
        self.get_calls = []

    def list(self, kind, where=None, order=None, first=None, after=None):
        self.list_calls.append({
            "kind": kind,
            "where": where,
            "order": order,
            "first": first,
            "after": after,
        })
        rows = list(self.rows_by_kind.get(kind, ()))
        if where:
            filtered = []
            for row in rows:
                props = row.get("properties") or {}
                ok = True
                for k, cond in where.items():
                    if isinstance(cond, dict) and "eq" in cond:
                        if props.get(k) != cond["eq"]:
                            ok = False
                            break
                if ok:
                    filtered.append(row)
            rows = filtered
        start = int(after or 0)
        limit = len(rows) if first is None else int(first)
        page = rows[start:start + limit]
        end = start + len(page)
        return {
            "records": page,
            "cursor": str(end) if end < len(rows) else None,
        }

    def get(self, kind, rid):
        self.get_calls.append((kind, rid))
        for row in self.rows_by_kind.get(kind, ()):
            if row.get("id") == rid:
                return row
        return None


class _FakeHost:
    def __init__(self, cursor, rows_by_kind):
        self._cursor = cursor
        self.records = _FakeRecords(rows_by_kind)
        self.patches = []
        self.logs = []
        self.page = types.SimpleNamespace(
            resume=lambda: self._cursor,
            more=lambda cur: {"cursor": cur},
        )
        self.effects = types.SimpleNamespace(
            patch=lambda kind, rid, properties=None: self.patches.append((kind, rid, properties)),
        )

    def log(self, msg):
        self.logs.append(msg)


def _pull_row(rid, number, pull_id, url=None, html_url=None, repo=None, state="open"):
    props = {
        "account": "acct-gh",
        "number": number,
        "pullRequestId": pull_id,
        "state": state,
    }
    if url is not None:
        props["url"] = url
    if html_url is not None:
        props["htmlUrl"] = html_url
    if repo is not None:
        props["repository"] = repo
    return {"id": rid, "kind": BODY["PULL_TYPE"], "properties": props}


class PullsOpenStageTest(unittest.TestCase):
    def _cfg(self):
        return {
            "accounts": [{
                "id": "acct-gh",
                "kind": BODY["ACCOUNT_TYPE"],
                "token": "tok-1",
                "properties": {"enabledPullRequests": True},
            }],
        }

    def test_enqueues_open_prs_via_url_html_url_and_repo_fallback_without_dups(self):
        cur = BODY["_fresh"](["acct-gh"])
        cur.update({
            "stages": ["pulls", "pullsOpen", "pullsFetch"],
            "stage": "pullsOpen",
            "stagesRan": ["user", "pulls"],
            "runStart": "2026-12-09T10:00:00Z",
            "login": "geoah",
            "pulls": [["acme/web", 10, 10010]],
            "deferred": {"pulls": [["acme/api", 20, 10020]]},
            "restricted": ["secret-org"],
        })
        rows = {
            BODY["REPO_TYPE"]: [
                {"id": "repo-fallback", "kind": BODY["REPO_TYPE"], "properties": {"fullName": "acme/ops"}},
            ],
            BODY["PULL_TYPE"]: [
                _pull_row("pr-dup-pulls", 10, 10010, url="https://api.github.com/repos/acme/web/pulls/10"),
                _pull_row("pr-dup-def", 20, 10020, url="https://api.github.com/repos/acme/api/pulls/20"),
                _pull_row("pr-restricted", 30, 10030, html_url="https://github.com/secret-org/app/pull/30"),
                _pull_row("pr-url", 40, 10040, url="https://api.github.com/repos/acme/core/pulls/40"),
                _pull_row("pr-html", 50, 10050, html_url="https://github.com/acme/ui/pull/50"),
                _pull_row("pr-repo", 60, 10060, repo=BODY["REPO_TYPE"] + "/repo-fallback"),
            ],
        }
        host = _FakeHost(cur, rows)
        res = BODY["main"]({"config": self._cfg(), "args": {}}, host)
        nxt = res["more"]["cursor"]
        self.assertEqual(nxt["stage"], "pullsFetch")
        self.assertEqual(
            nxt["pulls"],
            [
                ["acme/web", 10, 10010],
                ["acme/core", 40, 10040],
                ["acme/ui", 50, 10050],
                ["acme/ops", 60, 10060],
            ],
        )
        self.assertEqual(host.records.list_calls[0]["order"], "updatedAt:asc")
        self.assertEqual(host.records.list_calls[0]["where"], {"account": {"eq": "acct-gh"}, "state": {"eq": "open"}})
        self.assertEqual(host.records.get_calls, [(BODY["REPO_TYPE"], "repo-fallback")])
        # Account syncPending was patched once because added > 0.
        acct_patches = [p for p in host.patches if p[0] == BODY["ACCOUNT_TYPE"] and p[1] == "acct-gh"]
        self.assertTrue(any("syncPending" in p[2] for p in acct_patches), acct_patches)

    def test_paginates_and_caps_at_open_pr_recheck(self):
        cur = BODY["_fresh"](["acct-gh"])
        cur.update({
            "stages": ["pullsOpen", "pullsFetch"],
            "stage": "pullsOpen",
            "stagesRan": ["user"],
            "runStart": "2026-12-09T10:00:00Z",
            "login": "geoah",
        })
        pulls = [
            _pull_row(f"pr-{i}", i, 20000 + i, url=f"https://api.github.com/repos/acme/repo/pulls/{i}")
            for i in range(1, BODY["OPEN_PR_RECHECK"] + 25)
        ]
        host = _FakeHost(cur, {BODY["PULL_TYPE"]: pulls})
        res = BODY["main"]({"config": self._cfg(), "args": {}}, host)
        nxt = res["more"]["cursor"]
        self.assertEqual(nxt["stage"], "pullsFetch")
        self.assertEqual(len(nxt["pulls"]), BODY["OPEN_PR_RECHECK"])
        self.assertGreaterEqual(len(host.records.list_calls), 2)

    # Reads are counted per invocation: every list call and every get is a call,
    # every row a list returns or a get answers is a row.
    @staticmethod
    def _counted(host):
        stats = {"rows": 0, "calls": 0}
        list_fn = host.records.list
        get_fn = host.records.get

        def counted_list(*args, **kwargs):
            res = list_fn(*args, **kwargs)
            stats["rows"] += len(res.get("records") or [])
            stats["calls"] += 1
            return res

        def counted_get(kind, rid):
            stats["rows"] += 1
            stats["calls"] += 1
            return get_fn(kind, rid)

        host.records.list = counted_list
        host.records.get = counted_get
        return stats

    def _drive(self, cur, rows, max_runs=30):
        """Runs the stage invocation after invocation, as the chain does."""
        runs = []
        for _ in range(max_runs):
            host = _FakeHost(cur, rows)
            stats = self._counted(host)
            res = BODY["main"]({"config": self._cfg(), "args": {}}, host)
            runs.append((stats, host))
            nxt = res["more"]["cursor"]
            if nxt.get("stage") != "pullsOpen":
                return nxt, runs
            cur = nxt
        self.fail("the stage did not finish within %d invocations" % max_runs)

    def _stage_cur(self, **extra):
        cur = BODY["_fresh"](["acct-gh"])
        cur.update({
            "stages": ["pullsOpen", "pullsFetch"],
            "stage": "pullsOpen",
            "stagesRan": ["user"],
            "runStart": "2026-12-09T10:00:00Z",
            "login": "geoah",
        })
        cur.update(extra)
        return cur

    def test_restricted_run_with_duplicates_across_page_boundaries_is_exact(self):
        # 1,200 restricted PRs push the walk past one invocation's row share.
        stream = [
            _pull_row(f"pr-r{i}", i, 30000 + i, html_url=f"https://github.com/secret-org/app/pull/{i}")
            for i in range(1, 1201)
        ]
        # Two PRs already queued: one sits in the first invocation's pages,
        # the other after the page boundary the walk reaches next invocation.
        stream.insert(10, _pull_row("pr-e9001", 9001, 49001,
                                    url="https://api.github.com/repos/acme/eligible/pulls/9001"))
        stream.insert(1101, _pull_row("pr-e9002", 9002, 49002,
                                      url="https://api.github.com/repos/acme/eligible/pulls/9002"))
        stream += [
            _pull_row(f"pr-e{i}", i, 40000 + i, url=f"https://api.github.com/repos/acme/eligible/pulls/{i}")
            for i in range(1201, 1204)
        ]
        seeded = [["acme/eligible", 9001, 49001], ["acme/eligible", 9002, 49002]]
        nxt, runs = self._drive(self._stage_cur(restricted=["secret-org"], pulls=list(seeded)),
                                {BODY["PULL_TYPE"]: stream})
        self.assertEqual(len(runs), 2)
        for stats, _ in runs:
            self.assertLessEqual(stats["rows"], BODY["OPEN_PR_ROWS"])
            self.assertLessEqual(stats["calls"], BODY["OPEN_PR_CALLS"])
        self.assertEqual(nxt["stage"], "pullsFetch")
        self.assertEqual(nxt["pulls"], seeded + [["acme/eligible", i, 40000 + i] for i in range(1201, 1204)])

    def _drive_clock_out_after_each_page(self, cur, rows, max_runs=30):
        """Runs invocations whose wall clock is out once one page has been read."""
        runs = []
        cursors = []
        for _ in range(max_runs):
            host = _FakeHost(cur, rows)
            stats = self._counted(host)
            clock = lambda _budget, host=host: bool(host.records.list_calls)
            with mock.patch.object(BODY["_Budget"], "spent", clock):
                res = BODY["main"]({"config": self._cfg(), "args": {}}, host)
            runs.append((stats, host))
            nxt = res["more"]["cursor"]
            cursors.append(copy.deepcopy(nxt))
            if nxt.get("stage") != "pullsOpen":
                return nxt, runs, cursors
            cur = nxt
        self.fail("the stage did not finish within %d invocations" % max_runs)

    def test_wall_time_out_between_pages_resumes_from_saved_position(self):
        rows = [_pull_row(f"pr-w{i}", i, 80000 + i, url=f"https://api.github.com/repos/acme/wall/pulls/{i}")
                for i in range(1, 121)]
        nxt, runs, cursors = self._drive_clock_out_after_each_page(
            self._stage_cur(), {BODY["PULL_TYPE"]: rows})
        # Invocation one reads page one and stops on the clock with pages left.
        self.assertEqual(len(runs), 2)
        self.assertEqual(cursors[0]["stage"], "pullsOpen")
        self.assertEqual(cursors[0]["openAfter"], "50")
        self.assertEqual(cursors[0]["openAdded"], 50)
        self.assertEqual(len(cursors[0]["pulls"]), 50)
        # Invocation two resumes at the saved position and reaches the cap.
        self.assertEqual(runs[1][1].records.list_calls[0]["after"], "50")
        for stats, _ in runs:
            self.assertLessEqual(stats["rows"], BODY["OPEN_PR_ROWS"])
            self.assertLessEqual(stats["calls"], BODY["OPEN_PR_CALLS"])
        self.assertEqual(nxt["stage"], "pullsFetch")
        self.assertEqual(nxt["pulls"], [["acme/wall", i, 80000 + i] for i in range(1, 81)])
        self.assertNotIn("openAfter", nxt)
        self.assertNotIn("openAdded", nxt)

    def test_wall_time_out_before_the_first_page_reads_nothing_and_resumes(self):
        rows = [_pull_row(f"pr-z{i}", i, 90000 + i, url=f"https://api.github.com/repos/acme/zero/pulls/{i}")
                for i in range(1, 4)]
        host = _FakeHost(self._stage_cur(), {BODY["PULL_TYPE"]: rows})
        with mock.patch.object(BODY["_Budget"], "spent", lambda _budget: True):
            res = BODY["main"]({"config": self._cfg(), "args": {}}, host)
        held = res["more"]["cursor"]
        self.assertEqual(held["stage"], "pullsOpen")
        self.assertEqual(host.records.list_calls, [])
        self.assertFalse(held.get("openAfter"))
        self.assertEqual(int(held.get("openAdded") or 0), 0)
        nxt, _ = self._drive(held, {BODY["PULL_TYPE"]: rows})
        self.assertEqual(nxt["stage"], "pullsFetch")
        self.assertEqual(nxt["pulls"], [["acme/zero", i, 90000 + i] for i in range(1, 4)])
        self.assertNotIn("openAfter", nxt)
        self.assertNotIn("openAdded", nxt)

    def test_fallback_only_repositories_cap_at_80_across_invocations(self):
        # 120 candidates, each in its own fallback-only repository: reading them
        # all in one invocation would need more than 64 calls.
        repos = [{"id": f"repo-x{i}", "kind": BODY["REPO_TYPE"],
                  "properties": {"fullName": f"acme/r{i}"}} for i in range(1, 121)]
        rows = [_pull_row(f"pr-f{i}", i, 50000 + i, repo=BODY["REPO_TYPE"] + "/repo-x" + str(i))
                for i in range(1, 121)]
        nxt, runs = self._drive(self._stage_cur(), {
            BODY["REPO_TYPE"]: repos,
            BODY["PULL_TYPE"]: rows,
        })
        self.assertGreaterEqual(len(runs), 2)
        for stats, _ in runs:
            self.assertLessEqual(stats["rows"], BODY["OPEN_PR_ROWS"])
            self.assertLessEqual(stats["calls"], BODY["OPEN_PR_CALLS"])
        self.assertEqual(len(nxt["pulls"]), BODY["OPEN_PR_RECHECK"])
        self.assertEqual(len({tuple(p) for p in nxt["pulls"]}), BODY["OPEN_PR_RECHECK"])
        self.assertEqual(nxt["pulls"][0], ["acme/r1", 1, 50001])
        self.assertEqual(nxt["pulls"][-1], ["acme/r80", 80, 50080])
        # Only the repositories of the 80 queued PRs were fetched, each once.
        fetched = [rid for _, host in runs for (_, rid) in host.records.get_calls]
        self.assertEqual(sorted(fetched), sorted(f"repo-x{i}" for i in range(1, 81)))


if __name__ == "__main__":
    unittest.main()
