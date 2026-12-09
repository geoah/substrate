"""Offline verification of `githubsync`'s `pullsOpen` reconciliation stage.

bodyunit_test.go writes the `githubsync` function body of
kinds/providers.substrate.reamde.dev/github/bundle.yaml into the directory named
by SUBSTRATE_BODIES_DIR and runs this file under `python3 -I`.
"""

import os
import sys
import types
import unittest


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


if __name__ == "__main__":
    unittest.main()
