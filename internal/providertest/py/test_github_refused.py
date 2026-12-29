"""Offline verification of what `githubsync` does about an organization that
refuses this account: what the account says, and which records say since when
they are not refreshed.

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
    req.exceptions = types.SimpleNamespace(RequestException=type("E", (Exception,), {}))
    sys.modules.setdefault("requests", req)
    path = os.path.join(os.environ["SUBSTRATE_BODIES_DIR"], "githubsync.py")
    with open(path, encoding="utf-8") as f:
        source = f.read()
    namespace = {"__name__": "githubsync"}
    exec(compile(source, path, "exec"), namespace)
    return namespace


BODY = _load()
REPO, PULL, ISSUE = BODY["REPO_TYPE"], BODY["PULL_TYPE"], BODY["ISSUE_TYPE"]
FIRST, NOW = "2026-03-01T10:00:00Z", "2026-03-04T10:00:00Z"


class _Host:
    """Records in memory: a write lands once the page is over (`commit`)."""

    def __init__(self, rows):
        self.rows, self.patches = rows, []
        self.records = types.SimpleNamespace(list=self._list)
        self.effects = types.SimpleNamespace(patch=self._patch)

    def _list(self, kind, where=None, first=None, order=None):
        def holds(row):
            p = row["properties"]
            for name, cond in where.items():
                (op, want), = cond.items()
                have = p.get(name)
                if not {"eq": have == want, "in": isinstance(want, list) and have in want,
                        "prefix": str(have or "").startswith(str(want)),
                        "exists": (have is not None) == want}[op]:
                    return False
            return True

        rows = [dict(r) for r in self.rows if r["kind"] == kind and holds(r)]
        if order:
            rows.sort(key=lambda r: r["written"], reverse=True)
        return {"records": rows[:first], "cursor": None}

    def _patch(self, kind, rid, properties=None):
        self.patches.append((kind, rid, properties))

    def commit(self):
        for kind, rid, props in self.patches:
            for row in self.rows:
                if (row["kind"], row["id"]) == (kind, rid):
                    row["properties"] = {k: v for k, v in {**row["properties"], **props}.items()
                                         if v is not None}
        self.patches = []

    def marks(self):
        return {r["id"]: r["properties"].get("refusedSince") for r in self.rows}


def _row(kind, rid, **props):
    return {"id": rid, "kind": kind, "properties": {"account": "a", **props}}


def _mark(host, org, since):
    pages = 0
    while pages < 50:
        pages += 1
        done = BODY["_mark_org"](host, "a", org, since)
        host.commit()
        if done:
            return pages
    raise AssertionError("never done")


class RefusedTest(unittest.TestCase):
    def _refused_by(self, message, org="acme"):
        cur = BODY["_fresh"](["a"])
        BODY["_skip_restricted"](cur, BODY["_Restricted"](
            "https://api.github.com/repos/%s/app/pulls/1" % org, message))
        return cur

    def test_the_account_says_what_to_do(self):
        sso = BODY["_skipped_after"]({}, self._refused_by(
            "Resource protected by organization SAML enforcement."), NOW)
        self.assertIn("requires single sign-on", BODY["_refused_text"]({}, sso))
        self.assertIn("Authorize it at GitHub", BODY["_refused_text"]({}, sso))
        app = BODY["_skipped_after"]({}, self._refused_by(
            "the `acme` organization has enabled OAuth App access restrictions"), NOW)
        self.assertIn("approve the app", BODY["_refused_text"]({}, app))
        self.assertNotIn("single sign-on", BODY["_refused_text"]({}, app))

    def test_the_first_refusal_stays_the_date(self):
        props = {"syncSkipped": {"restricted": {
            "acme": {"items": 2, "repo": "acme/app", "at": FIRST}}}}
        held = BODY["_skipped_after"](props, self._refused_by("saml enforcement"), NOW)
        row = held["restricted"]["acme"]
        self.assertEqual((row["since"], row["at"], row["items"]), (FIRST, NOW, 3))
        self.assertIn("2026-03-01 10:00 UTC", BODY["_refused_text"](props, held))
        # Version 46 moved `at` every run, so the newest thing stored is the date.
        cur = dict(self._refused_by("saml enforcement"), heldSince={"acme": "2026-02-14T09:00:00Z"})
        dated = BODY["_skipped_after"](props, cur, NOW)["restricted"]["acme"]
        self.assertEqual((dated["since"], dated["at"]), ("2026-02-14T09:00:00Z", NOW))
        again = BODY["_skipped_after"]({"syncSkipped": held}, self._refused_by("saml enforcement"),
                                       "2026-03-05T10:00:00Z")
        self.assertEqual(again["restricted"]["acme"]["since"], FIRST)

    def test_the_newest_thing_stored_of_an_organization(self):
        def item(kind, rid, repo, written, updated):
            return dict(_row(kind, rid, repository=repo, updatedAt=updated), written=written)

        host = _Host([_row(REPO, "r1", fullName="acme/app"), _row(REPO, "r2", fullName="acme-two/app"),
                      item(PULL, "p1", "r1", 1, "2026-02-10T09:00:00Z"),
                      # Written later by an upgrade, and older all the same.
                      item(PULL, "p2", "r1", 9, "2025-02-10T09:00:00Z"),
                      item(ISSUE, "i1", "r1", 2, "2026-02-14T09:00:00Z"),
                      item(PULL, "p3", "r2", 3, "2026-03-03T09:00:00Z")])
        self.assertEqual(BODY["_newest_of"](host, "a", "acme"), "2026-02-14T09:00:00Z")
        self.assertIsNone(BODY["_newest_of"](host, "a", "elsewhere"))

    def test_an_organization_left_out_is_no_fault(self):
        props = {"ignoredOrganizations": ["Acme"]}
        held = BODY["_skipped_after"](props, self._refused_by("saml enforcement"), NOW)
        self.assertEqual(BODY["_refused_text"](props, held), "")

    def test_its_open_records_say_since_when(self):
        rows = [_row(REPO, "r1", fullName="acme/app"), _row(REPO, "r2", fullName="acme-two/app"),
                _row(PULL, "p-open", repository="r1", state="open"),
                _row(PULL, "p-closed", repository="r1", state="closed"),
                _row(PULL, "p-other", repository="r2", state="open")]
        rows += [_row(ISSUE, "i%d" % n, repository="r1", state="open") for n in range(230)]
        host = _Host(rows)
        self.assertGreater(_mark(host, "acme", FIRST), 1)
        marks = host.marks()
        self.assertEqual({marks["r1"], marks["p-open"], *(marks["i%d" % n] for n in range(230))},
                         {FIRST})
        self.assertEqual({marks["r2"], marks["p-closed"], marks["p-other"]}, {None})
        # Marked already: one list finds nothing more to do.
        self.assertEqual(_mark(host, "acme", NOW), 1)
        self.assertEqual(host.marks()["r1"], FIRST)
        # The organization answers again, and one issue was closed meanwhile.
        host.rows[-1]["properties"]["state"] = "closed"
        _mark(host, "acme", None)
        self.assertEqual(set(host.marks().values()), {None})

    def test_a_lifted_organization_is_kept_until_its_records_are_clean(self):
        props = {"syncSkipped": {"restricted": {
            "acme": {"items": 2, "repo": "acme/app", "since": FIRST, "at": FIRST}}}}
        cur = dict(BODY["_fresh"](["a"]), lifted=["acme"])
        held = BODY["_skipped_after"](props, cur, NOW)
        self.assertEqual(held, {"lifted": ["acme"]})
        self.assertEqual(BODY["_refused_text"](props, held), "")
        # A later run, which did not see the lift itself, still owes the marks.
        self.assertEqual(BODY["_skipped_after"]({"syncSkipped": held}, BODY["_fresh"](["a"]), NOW), held)
        done = dict(BODY["_fresh"](["a"]), marked=["acme"])
        self.assertIsNone(BODY["_skipped_after"]({"syncSkipped": held}, done, NOW))


if __name__ == "__main__":
    unittest.main()
