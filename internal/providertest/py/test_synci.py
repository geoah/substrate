"""Offline unit tests for Synci shared module and function bodies.

bodyunit_test.go writes synci_api.py and the four Synci function bodies of
kinds/providers.substrate.reamde.dev/synci/bundle.yaml into SUBSTRATE_BODIES_DIR
and runs this file under `python3 -I`.

No case opens a socket: `synci_api._OPENER` is replaced in-process wherever an
HTTP exchange would be sent, keeping every case seccomp-clean under Linux
`runBodyCases`.
"""

import base64
import contextlib
import email.message
import hashlib
import io
import json
import os
import sys
import types
import unittest
import urllib.error
import urllib.parse
import urllib.request

BODIES_DIR = os.environ["SUBSTRATE_BODIES_DIR"]
if BODIES_DIR not in sys.path:
    sys.path.insert(0, BODIES_DIR)

import synci_api as SYNCI_API  # noqa: E402


def _load_body(name):
    path = os.path.join(BODIES_DIR, name + ".py")
    with open(path, encoding="utf-8") as f:
        source = f.read()
    ns = {"__name__": name}
    exec(compile(source, path, "exec"), ns)
    return ns


SYNCIPORTAL = _load_body("synciportal")
SYNCISYNC = _load_body("syncisync")
SYNCIWEBHOOK = _load_body("synciwebhook")
ADAPTSYNCI = _load_body("adaptsynci")


class _TemporaryError(RuntimeError):
    pass


class _StubResponse:
    def __init__(self, status, headers, raw):
        self.status = status
        msg = email.message.Message()
        for k, v in (headers or {}).items():
            msg[k] = str(v)
        self.headers = msg
        self._raw = raw

    def __enter__(self):
        return self

    def __exit__(self, *_):
        return False

    def read(self):
        return self._raw


class _StubOpener:
    def __init__(self, handler):
        self._handler = handler

    def open(self, req, timeout=None):
        method = req.get_method()
        url = req.full_url
        headers = dict(req.header_items())
        body = req.data
        status, resp_headers, obj = self._handler(method, url, headers, body)
        raw = json.dumps(obj).encode("utf-8") if obj is not None else b""
        if 200 <= status < 300:
            merged = {"Content-Type": "application/json"}
            if resp_headers:
                merged.update(resp_headers)
            return _StubResponse(status, merged, raw)
        msg = email.message.Message()
        msg["Content-Type"] = "application/json"
        for k, v in (resp_headers or {}).items():
            msg[k] = str(v)
        raise urllib.error.HTTPError(url, status, "HTTP %d" % status, msg, io.BytesIO(raw))


@contextlib.contextmanager
def _stub_opener(handler):
    real = SYNCI_API._OPENER
    SYNCI_API._OPENER = _StubOpener(handler)
    try:
        yield
    finally:
        SYNCI_API._OPENER = real


class _FakeRecords:
    def __init__(self, rows_by_kind=None):
        self.rows_by_kind = {}
        for k, rows in (rows_by_kind or {}).items():
            self.rows_by_kind[k] = list(rows)
        self.list_calls = []
        self.get_calls = []

    def get(self, kind, rid):
        self.get_calls.append((kind, rid))
        for row in self.rows_by_kind.get(kind, ()):
            if row.get("id") == rid:
                return row
        return None

    def list(self, kinds, where=None, order=None, first=None, after=None):
        self.list_calls.append({
            "kinds": kinds,
            "where": where,
            "order": order,
            "first": first,
            "after": after,
        })
        kind_list = [kinds] if isinstance(kinds, str) else list(kinds)
        rows = []
        for k in kind_list:
            rows.extend(self.rows_by_kind.get(k, ()))
        if where:
            filtered = []
            for row in rows:
                props = row.get("properties") or {}
                ok = True
                for prop, cond in where.items():
                    if not isinstance(cond, dict):
                        continue
                    val = props.get(prop)
                    if isinstance(val, dict) and "ref" in val:
                        val = val["ref"]
                    if "eq" in cond and val != cond["eq"]:
                        ok = False
                    if "in" in cond and val not in cond["in"]:
                        ok = False
                    if "gte" in cond and (val is None or str(val) < cond["gte"]):
                        ok = False
                    if "lte" in cond and (val is None or str(val) > cond["lte"]):
                        ok = False
                    if not ok:
                        break
                if ok:
                    filtered.append(row)
            rows = filtered
        start = int(after or 0)
        limit = len(rows) if first is None else int(first)
        page = rows[start:start + limit]
        end = start + len(page)
        has_next = end < len(rows)
        return {
            "records": page,
            "hasNextPage": has_next,
            "endCursor": str(end) if has_next else None,
        }


class _FakeEffects:
    def __init__(self, records):
        self._records = records
        self.puts = []
        self.patches = []
        self.deletes = []

    def put(self, kind, rid, properties=None, if_absent=False):
        props = dict(properties or {})
        rows = self._records.rows_by_kind.setdefault(kind, [])
        if if_absent and any(r.get("id") == rid for r in rows):
            return
        self.puts.append((kind, rid, props))
        row = {"id": rid, "kind": kind, "properties": props}
        for i, existing in enumerate(rows):
            if existing.get("id") == rid:
                rows[i] = row
                return
        rows.append(row)

    def patch(self, kind, rid, properties=None):
        props = dict(properties or {})
        self.patches.append((kind, rid, props))
        rows = self._records.rows_by_kind.setdefault(kind, [])
        for existing in rows:
            if existing.get("id") == rid:
                merged = dict(existing.get("properties") or {})
                for k, v in props.items():
                    if v is None:
                        merged.pop(k, None)
                    else:
                        merged[k] = v
                existing["properties"] = merged
                return

    def delete(self, kind, rid):
        self.deletes.append((kind, rid))
        rows = self._records.rows_by_kind.get(kind, [])
        self._records.rows_by_kind[kind] = [r for r in rows if r.get("id") != rid]


class _FakeHost:
    def __init__(self, rows_by_kind=None, cursor=None):
        self._cursor = cursor
        self.records = _FakeRecords(rows_by_kind)
        self.effects = _FakeEffects(self.records)
        self.logs = []
        self.Temporary = _TemporaryError
        self.page = types.SimpleNamespace(
            resume=lambda: self._cursor,
            more=lambda cur: {"cursor": cur},
        )
        self.ids = types.SimpleNamespace(
            external=self._external_id,
            minted=lambda *parts: "m-" + hashlib.sha256("|".join(parts).encode("utf-8")).hexdigest()[:20],
        )

    @staticmethod
    def _external_id(provider, account, upstream):
        raw = "%s:%s:%s" % (provider, account, upstream)
        digest = hashlib.sha256(raw.encode("utf-8")).hexdigest()[:24]
        return "%s-%s" % (provider, digest)

    def log(self, msg):
        self.logs.append(msg)


class SynciAPIHelpersTest(unittest.TestCase):
    def test_resolve_base(self):
        self.assertEqual(SYNCI_API.resolve_base(None), "https://api.synci.io")
        self.assertEqual(SYNCI_API.resolve_base({"apiBase": ""}), "https://api.synci.io")
        self.assertEqual(SYNCI_API.resolve_base({"apiBase": "https://api.synci.io/"}), "https://api.synci.io")
        self.assertEqual(SYNCI_API.resolve_base({"apiBase": "http://127.0.0.1:18080"}), "http://127.0.0.1:18080")
        self.assertEqual(SYNCI_API.resolve_base({"apiBase": "http://localhost:9000/"}), "http://localhost:9000")

        for bad in (
            "https://evil.example",
            "https://user:pass@api.synci.io",
            "https://api.synci.io/api",
            "https://api.synci.io?foo=bar",
            "ftp://127.0.0.1:21",
        ):
            with self.subTest(bad=bad):
                with self.assertRaises(ValueError):
                    SYNCI_API.resolve_base({"apiBase": bad})

    def test_redirect_refused(self):
        handlers = [h for h in SYNCI_API._OPENER.handlers if isinstance(h, urllib.request.HTTPRedirectHandler)]
        self.assertEqual(len(handlers), 1)
        self.assertIsInstance(handlers[0], SYNCI_API._NoRedirect)

        req = urllib.request.Request("https://api.synci.io/api/v1/finance/accounts")
        with self.assertRaisesRegex(RuntimeError, "redirect"):
            SYNCI_API._NoRedirect().redirect_request(
                req, None, 302, "Found", {}, "https://evil.example/steal"
            )

    def test_decimal_to_money(self):
        self.assertEqual(SYNCI_API.decimal_to_money("12.34", "gbp"), {"amount": 1234, "currency": "GBP"})
        self.assertEqual(SYNCI_API.decimal_to_money("-5.5", "GBP"), {"amount": -550, "currency": "GBP"})
        self.assertEqual(SYNCI_API.decimal_to_money("1500", "JPY"), {"amount": 1500, "currency": "JPY"})
        self.assertEqual(SYNCI_API.decimal_to_money("1.234", "KWD"), {"amount": 1234, "currency": "KWD"})
        self.assertEqual(SYNCI_API.decimal_to_money("1.005", "USD"), {"amount": 101, "currency": "USD"})
        self.assertIsNone(SYNCI_API.decimal_to_money("NaN", "USD"))
        self.assertIsNone(SYNCI_API.decimal_to_money("10.00", "GB"))
        self.assertIsNone(SYNCI_API.decimal_to_money(None, "GBP"))
        self.assertIsNone(SYNCI_API.decimal_to_money(True, "GBP"))

    def test_parse_revision(self):
        ms = SYNCI_API.parse_revision("2026-10-15T12:34:56.123456789Z")
        self.assertIsInstance(ms, int)
        self.assertGreater(ms, 0)
        self.assertEqual(SYNCI_API.parse_revision("2026-10-15"), SYNCI_API.parse_revision("2026-10-15T00:00:00Z"))
        self.assertIsNone(SYNCI_API.parse_revision(""))
        self.assertIsNone(SYNCI_API.parse_revision("not-a-date"))

    def test_request_json_sets_user_agent(self):
        seen = []

        def handler(method, full_url, headers, body):
            seen.append({k.lower(): v for k, v in headers.items()})
            return 200, {}, {"ok": True}

        with _stub_opener(handler):
            SYNCI_API.request_json("GET", "https://api.synci.io/api/v1/finance/connections")
            SYNCI_API.request_json(
                "GET",
                "https://api.synci.io/api/v1/finance/connections",
                headers={"User-Agent": "custom-agent/2.0"},
            )
        self.assertEqual(seen[0].get("user-agent"), "substrate-synci/1.0")
        self.assertEqual(seen[1].get("user-agent"), "custom-agent/2.0")


class SynciPortalTest(unittest.TestCase):
    def _run_portal_case(self, conflict_first):
        calls = []

        def handler(method, full_url, headers, body):
            parsed = urllib.parse.urlparse(full_url)
            path_with_query = parsed.path + (("?" + parsed.query) if parsed.query else "")
            payload = json.loads(body.decode("utf-8")) if body else None
            calls.append((method, path_with_query, headers.get("Authorization"), payload))
            if method == "POST" and parsed.path == "/managed/v1/users":
                if conflict_first:
                    return 409, {}, {"error": "already exists"}
                return 201, {}, {"user_id": "mu-created-1"}
            if method == "GET" and parsed.path == "/managed/v1/users":
                return 200, {}, {"data": [{"user_id": "mu-existing-2"}]}
            if method == "POST" and parsed.path in (
                "/managed/v1/users/mu-created-1/portal-sessions",
                "/managed/v1/users/mu-existing-2/portal-sessions",
            ):
                return 201, {}, {
                    "url": "https://app.synci.io/portal/sess-abc",
                    "expires_at": "2026-10-15T12:45:00Z",
                }
            return 404, {}, {"error": "not found"}

        acct_kind = SYNCI_API.ACCOUNT_KIND
        acct_row = {
            "id": "acct-synci-1",
            "kind": acct_kind,
            "properties": {
                "displayName": "Test User",
                "email": "person@example.test",
                "externalUserId": "person.example.test",
            },
        }
        host = _FakeHost({acct_kind: [acct_row]})
        with _stub_opener(handler):
            res = SYNCIPORTAL["main"]({
                "config": {
                    "inputs": {
                        "connector": {
                            "properties": {
                                "clientId": "cid-test",
                                "clientSecret": "oac_test_secret",
                                "apiBase": "http://127.0.0.1:18080",
                            }
                        }
                    }
                },
                "args": {"returnUrl": "https://example.test/bank-return"},
            }, host)

        want_uid = "mu-existing-2" if conflict_first else "mu-created-1"
        want_auth = "Basic " + base64.b64encode(b"cid-test:oac_test_secret").decode("ascii")
        self.assertTrue(all(auth == want_auth for _, _, auth, _ in calls))
        self.assertEqual(res["output"]["userId"], want_uid)
        self.assertEqual(res["output"]["url"], "https://app.synci.io/portal/sess-abc")
        self.assertEqual(res["output"]["expiresAt"], "2026-10-15T12:45:00Z")
        self.assertEqual(len(host.effects.patches), 1)
        patch_kind, patch_id, patch_props = host.effects.patches[0]
        self.assertEqual((patch_kind, patch_id), (acct_kind, "acct-synci-1"))
        self.assertEqual(patch_props["managedUserId"], want_uid)
        self.assertEqual(patch_props["portalUrl"], "https://app.synci.io/portal/sess-abc")
        if conflict_first:
            self.assertEqual(calls[1][0], "GET")
            self.assertIn("external_user_id=person.example.test", calls[1][1])

    def test_registers_new_user_and_creates_portal(self):
        self._run_portal_case(conflict_first=False)

    def test_conflict_409_falls_back_to_lookup(self):
        self._run_portal_case(conflict_first=True)


def _sample_fixtures():
    conn = {
        "id": 42,
        "institution_id": 7,
        "integrator": "GOCARDLESS",
        "region": "UK",
        "enabled": True,
        "status": "ACTIVE",
        "consent_expires_at": "2027-01-10T00:00:00Z",
        "max_historical_days": 730,
        "access_valid_for_days": 90,
        "activated_at": "2026-10-01T08:00:00Z",
        "setup_pending": False,
        "renewal_pending": False,
        "created_at": "2026-10-01T08:00:00Z",
        "updated_at": "2026-10-15T10:00:00Z",
        "institution": {
            "id": 7,
            "name": "Monzo (Synthetic)",
            "bic": "MONZGB2L",
            "country": "GB",
            "external_id": "MONZO_MONZGB2L",
            "logo": "https://cdn.example.test/monzo.png",
            "integrator": "GOCARDLESS",
            "region": "UK",
        },
        "health": {"status": "HEALTHY", "failure_count": 0},
    }
    acct1 = {
        "id": 101,
        "financial_connection_id": 42,
        "integrator": "GOCARDLESS",
        "account_category": "BANK",
        "raw_type": "UK_CURRENT",
        "cash_account_type": "CACC",
        "account_usage": "PRIV",
        "currency": "GBP",
        "name": "Main Current",
        "display_name": "Everyday Checking",
        "institution_name": "Monzo (Synthetic)",
        "product_name": "Personal Current",
        "details": "Joint Pot",
        "mask": "4321",
        "iban": "GB00TEST00000000000001",
        "bban": "04000400004321",
        "scan": "04-00-04 00004321",
        "owner_name": "Alex Example",
        "enabled": True,
        "live": True,
        "left_out_of_consent": False,
        "health": {"status": "HEALTHY", "failure_count": 0},
        "balance": {
            "currency": "GBP",
            "available": "150.25",
            "available_type": "INTERIM_AVAILABLE",
            "by_type": [{
                "type": "INTERIM_BOOKED",
                "category": "CLEARED",
                "amount": "165.25",
                "reference_date": "2026-10-15",
            }],
        },
        "balances_last_synced_at": "2026-10-15T10:05:00Z",
        "created_at": "2026-10-01T08:00:00Z",
        "updated_at": "2026-10-15T10:05:00Z",
    }
    acct2 = {
        "id": 102,
        "financial_connection_id": 42,
        "account_category": "BANK",
        "cash_account_type": "SVGS",
        "account_usage": "PRIV",
        "currency": "GBP",
        "name": "Savings Pot",
        "enabled": False,
        "live": True,
        "balance": {"currency": "GBP", "available": "500.00"},
        "created_at": "2026-10-01T08:00:00Z",
        "updated_at": "2026-10-15T10:05:00Z",
    }
    bal1 = {
        "id": 5001,
        "financial_account_id": 101,
        "amount": "150.25",
        "currency": "GBP",
        "type": "INTERIM_AVAILABLE",
        "category": "AVAILABLE",
        "reference_date": "2026-10-15",
        "credit_limit_included": False,
        "last_committed_transaction_entry_ref": "entry-9001",
        "integrator_last_changed_at": "2026-10-15T10:05:00Z",
        "created_at": "2026-10-15T10:05:00Z",
        "updated_at": "2026-10-15T10:05:00Z",
    }
    txn1 = {
        "id": "tx-debit-fx",
        "financial_account_id": 101,
        "amount": "-12.50",
        "currency": "GBP",
        "booked": True,
        "origin": "PROVIDER",
        "booking_date": "2026-10-14",
        "booking_datetime": "2026-10-14T14:22:00Z",
        "value_date": "2026-10-14",
        "mapped_fields": {"date": "2026-10-14", "payee": "Corner Roastery", "description": "Flat white"},
        "creditor": {"name": "Corner Roastery Ltd", "masked_pan": "****4321"},
        "remittance_information": {"unstructured": "CORNER ROASTERY LONDON", "structured_array": ["INV-77"]},
        "codes": {"merchant_category_code": "5814", "bank_transaction_code": "PMNT-CCRD-POSD"},
        "currency_exchange": {
            "source_currency": "EUR",
            "target_currency": "GBP",
            "unit_currency": "EUR",
            "exchange_rate": "0.862069",
            "instructed_amount": {"amount": "14.50", "currency": "EUR"},
        },
        "external_identifiers": {"entry_reference": "ref-fx-1", "end_to_end_id": "e2e-fx-1"},
        "created_at": "2026-10-14T14:22:05Z",
        "updated_at": "2026-10-14T14:22:10Z",
    }
    txn2 = {
        "id": "tx-credit-xfer",
        "financial_account_id": 101,
        "amount": "250.00",
        "currency": "GBP",
        "booked": False,
        "origin": "PROVIDER",
        "booking_date": "2026-10-15",
        "debtor": {"name": "Savings Pot", "iban": "GB00TEST000000000002"},
        "remittance_information": {"unstructured": "Top up transfer"},
        "counterparty": {"financial_account_id": 102, "transaction_id": "tx-xfer-out"},
        "created_at": "2026-10-15T09:00:00Z",
        "updated_at": "2026-10-15T09:00:00Z",
    }
    return conn, acct1, acct2, bal1, txn1, txn2


class SynciSyncTest(unittest.TestCase):
    def _run_to_done(self, connector_props, acct_props, env_record=None, max_steps=20):
        acct_row = {
            "id": "acct-synci-1",
            "kind": SYNCI_API.ACCOUNT_KIND,
            "properties": dict(acct_props),
        }
        host = _FakeHost({SYNCI_API.ACCOUNT_KIND: [acct_row]})
        res = None
        for _ in range(max_steps):
            cfg = {
                "inputs": {"connector": {"properties": connector_props}},
                "accounts": [acct_row],
            }
            payload = {"config": cfg, "args": {}}
            if host._cursor is None and env_record is not None:
                payload["envelope"] = {"record": env_record}
            res = SYNCISYNC["main"](payload, host)
            more = res.get("more")
            if not more:
                break
            host._cursor = more["cursor"]
        else:
            self.fail("syncisync did not finish within %d steps" % max_steps)
        return res, host, acct_row

    def _managed_handler(self, seen_requests):
        conn, acct1, acct2, bal1, txn1, txn2 = _sample_fixtures()

        def handler(method, full_url, headers, body):
            parsed = urllib.parse.urlparse(full_url)
            if method == "POST":
                seen_requests.append(("POST", parsed.path, headers.get("Authorization")))
                if parsed.path == "/managed/v1/users/mu-1/tokens":
                    return 200, {}, {"access_token": "tok-short-1"}
                return 404, {}, {"error": "not found"}
            qs = urllib.parse.parse_qs(parsed.query)
            seen_requests.append(("GET", parsed.path, qs, headers.get("Authorization")))
            if parsed.path == "/api/v1/finance/connections":
                return 200, {}, {"data": [conn], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
            if parsed.path == "/api/v1/finance/accounts":
                page = int((qs.get("page[number]") or ["1"])[0])
                if page == 1:
                    return 200, {}, {
                        "data": [acct1],
                        "links": {"next": "https://api.synci.io/api/v1/finance/accounts?page[number]=2"},
                        "meta": {"current_page": 1, "last_page": 2},
                    }
                return 200, {}, {"data": [acct2], "links": {}, "meta": {"current_page": 2, "last_page": 2}}
            if parsed.path == "/api/v1/finance/accounts/101/balances":
                return 200, {}, {"data": [bal1], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
            if parsed.path == "/api/v1/finance/transactions":
                page = int((qs.get("page[number]") or ["1"])[0])
                if page == 1:
                    return 200, {}, {
                        "data": [txn1],
                        "links": {"next": "https://api.synci.io/api/v1/finance/transactions?page[number]=2"},
                        "meta": {"current_page": 1, "last_page": 2},
                    }
                return 200, {}, {"data": [txn2], "links": {}, "meta": {"current_page": 2, "last_page": 2}}
            return 404, {}, {"error": "unexpected path"}

        return handler

    def test_managed_app_paginated_sync_and_overlap_window(self):
        seen_requests = []
        base = "http://127.0.0.1:18080"
        acct_props = {
            "managedUserId": "mu-1",
            "enabledConnections": True,
            "enabledAccounts": True,
            "enabledBalances": True,
            "enabledTransactions": True,
            "syncFrequency": "every6h",
            "lastCompletedAt": "2026-10-15T00:00:00Z",
            "syncRequestedAt": "2026-10-15T10:10:00Z",
            "webhookRequestedAt": "2026-10-15T10:11:00Z",
        }
        with _stub_opener(self._managed_handler(seen_requests)):
            res, host, acct_row = self._run_to_done(
                {"clientId": "cid-test", "clientSecret": "oac_test_secret", "apiBase": base},
                acct_props,
                env_record={"id": "acct-synci-1", "kind": SYNCI_API.ACCOUNT_KIND, "properties": acct_props},
            )

        self.assertEqual(res["output"], {"connections": 1, "accounts": 2, "balances": 1, "transactions": 2})
        post_calls = [c for c in seen_requests if c[0] == "POST"]
        self.assertEqual(len(post_calls), 1)
        get_calls = [c for c in seen_requests if c[0] == "GET"]
        self.assertEqual(len(get_calls), 6)
        self.assertTrue(all(c[3] == "Bearer tok-short-1" for c in get_calls))
        bal_paths = [c[1] for c in get_calls if "/balances" in c[1]]
        self.assertEqual(bal_paths, ["/api/v1/finance/accounts/101/balances"])
        txn_calls = [c for c in get_calls if c[1] == "/api/v1/finance/transactions"]
        self.assertEqual(len(txn_calls), 2)
        self.assertEqual(txn_calls[0][2]["filter[booking_date_after]"], ["2026-10-01"])
        self.assertEqual(txn_calls[0][2]["page[size]"], ["100"])

        self.assertEqual(len(host.records.rows_by_kind[SYNCI_API.CONNECTION_KIND]), 1)
        self.assertEqual(len(host.records.rows_by_kind[SYNCI_API.FIN_ACCOUNT_KIND]), 2)
        self.assertEqual(len(host.records.rows_by_kind[SYNCI_API.BALANCE_KIND]), 1)
        self.assertEqual(len(host.records.rows_by_kind[SYNCI_API.TXN_KIND]), 2)
        final_props = acct_row["properties"]
        self.assertEqual(final_props["syncState"], "ok")
        self.assertEqual(final_props["syncRequestedAck"], "2026-10-15T10:10:00Z")
        self.assertEqual(final_props["webhookAck"], "2026-10-15T10:11:00Z")
        self.assertIn("lastSyncedAt", final_props)
        self.assertIn("lastCompletedAt", final_props)

    def test_hop_budget_yields_more_and_resumes_cleanly(self):
        seen_requests = []
        acct_props = {
            "managedUserId": "mu-1",
            "enabledConnections": True,
            "enabledAccounts": True,
            "enabledBalances": True,
            "enabledTransactions": True,
            "syncFrequency": "every6h",
        }
        prev_cap = SYNCISYNC["HOP_REQUESTS"]
        SYNCISYNC["HOP_REQUESTS"] = 2
        try:
            with _stub_opener(self._managed_handler(seen_requests)):
                res, host, acct_row = self._run_to_done(
                    {"clientId": "cid-test", "clientSecret": "oac_test_secret", "apiBase": "http://127.0.0.1:18080"},
                    acct_props,
                )
        finally:
            SYNCISYNC["HOP_REQUESTS"] = prev_cap

        self.assertEqual(res["output"], {"connections": 1, "accounts": 2, "balances": 1, "transactions": 2})
        post_calls = [c for c in seen_requests if c[0] == "POST"]
        self.assertEqual(len(post_calls), 3)
        running_patches = [p[2] for p in host.effects.patches if p[2].get("syncState") == "running"]
        self.assertEqual(len(running_patches), 2)
        self.assertTrue(all(p.get("syncPending") for p in running_patches))
        self.assertEqual(acct_row["properties"]["syncState"], "ok")
        self.assertNotIn("syncPending", acct_row["properties"])

    def test_transaction_walk_windows_by_booking_date_past_the_page_depth(self):
        # Synci refuses deep page numbers; the walk must close its window at
        # the oldest booking date and restart at page 1 to reach older rows.
        conn, acct1, _acct2, _bal1, txn1, _txn2 = _sample_fixtures()
        dates = ["2026-10-%02d" % d for d in (20, 19, 19, 18, 15, 15, 15, 12, 10, 3, 1)]
        txns = []
        for i, day in enumerate(dates):
            row = dict(txn1)
            row["id"] = 9000 + i
            row["booking_date"] = day
            row["booking_datetime"] = day + "T10:00:00.000000Z"
            txns.append(row)
        page_size, max_page = 2, 2
        txn_calls = []

        def handler(method, full_url, headers, body):
            parsed = urllib.parse.urlparse(full_url)
            if method == "POST":
                return 200, {}, {"access_token": "tok-short-1"}
            qs = urllib.parse.parse_qs(parsed.query)
            empty = {"data": [], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
            if parsed.path == "/api/v1/finance/connections":
                return 200, {}, {"data": [conn], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
            if parsed.path == "/api/v1/finance/accounts":
                return 200, {}, {"data": [acct1], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
            if parsed.path.endswith("/balances"):
                return 200, {}, empty
            if parsed.path == "/api/v1/finance/transactions":
                txn_calls.append(qs)
                self.assertEqual(qs["sort"], ["-booking_date"])
                page = int(qs["page[number]"][0])
                if page > max_page:
                    return 400, {}, {"error": "page_too_deep", "message": "This page is too deep"}
                before = (qs.get("filter[booking_date_before]") or [None])[0]
                rows = [t for t in txns if before is None or t["booking_date"] <= before]
                rows.sort(key=lambda t: (t["booking_date"], t["id"]), reverse=True)
                chunk = rows[(page - 1) * page_size:page * page_size]
                last = max(1, -(-len(rows) // page_size))
                links = {"next": "https://api.synci.io/x?page[number]=%d" % (page + 1)} if page < last else {}
                return 200, {}, {"data": chunk, "links": links, "meta": {"current_page": page, "last_page": last}}
            return 404, {}, {"error": "unexpected path"}

        acct_props = {
            "managedUserId": "mu-1",
            "enabledConnections": True,
            "enabledAccounts": True,
            "enabledBalances": True,
            "enabledTransactions": True,
            "syncFrequency": "every6h",
        }
        prev = SYNCISYNC["TXN_WINDOW_PAGES"]
        SYNCISYNC["TXN_WINDOW_PAGES"] = max_page
        try:
            with _stub_opener(handler):
                _res, host, acct_row = self._run_to_done(
                    {"clientId": "cid-test", "clientSecret": "oac_test_secret", "apiBase": "http://127.0.0.1:18080"},
                    acct_props,
                    max_steps=40,
                )
        finally:
            SYNCISYNC["TXN_WINDOW_PAGES"] = prev

        self.assertEqual(acct_row["properties"]["syncState"], "ok")
        stored = {str(r["properties"]["transactionId"]) for r in host.records.rows_by_kind[SYNCI_API.TXN_KIND]}
        self.assertEqual(stored, {str(t["id"]) for t in txns})
        self.assertTrue(all(int(q["page[number]"][0]) <= max_page for q in txn_calls))
        befores = [q["filter[booking_date_before]"][0] for q in txn_calls if "filter[booking_date_before]" in q]
        self.assertEqual(befores, sorted(befores, reverse=True))

    def test_a_checkpoint_past_the_window_restarts_the_transaction_stage(self):
        # A walk saved at a page number past the window, as the paging walk
        # before the windows left it, would be refused as page_too_deep.
        conn, acct1, _acct2, _bal1, txn1, txn2 = _sample_fixtures()
        pages = []

        def handler(method, full_url, headers, body):
            parsed = urllib.parse.urlparse(full_url)
            if method == "POST":
                return 200, {}, {"access_token": "tok-short-1"}
            qs = urllib.parse.parse_qs(parsed.query)
            if parsed.path == "/api/v1/finance/transactions":
                page = int(qs["page[number]"][0])
                pages.append(page)
                if page > SYNCISYNC["TXN_WINDOW_PAGES"]:
                    return 400, {}, {"error": "page_too_deep", "message": "This page is too deep"}
                return 200, {}, {"data": [txn1, txn2], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
            return 404, {}, {"error": "unexpected path"}

        acct_props = {
            "managedUserId": "mu-1",
            "enabledTransactions": True,
            "syncFrequency": "every6h",
            "syncPending": {
                "stages": ["transactions"], "idx": 0, "stage": "transactions", "page": 21,
                "balAccounts": [], "balIdx": 0, "txnAfter": None,
            },
        }
        with _stub_opener(handler):
            _res, host, acct_row = self._run_to_done(
                {"clientId": "cid-test", "clientSecret": "oac_test_secret", "apiBase": "http://127.0.0.1:18080"},
                acct_props,
            )
        self.assertEqual(pages, [1])
        self.assertEqual(acct_row["properties"]["syncState"], "ok")
        self.assertEqual(len(host.records.rows_by_kind[SYNCI_API.TXN_KIND]), 2)

    def test_pat_mode_skips_managed_token_mint(self):
        seen = []

        def handler(method, full_url, headers, body):
            parsed = urllib.parse.urlparse(full_url)
            seen.append((method, parsed.path, headers.get("Authorization")))
            if method == "POST":
                return 500, {}, {"error": "should not call managed endpoints"}
            return 200, {}, {"data": [], "links": {}, "meta": {"current_page": 1, "last_page": 1}}

        with _stub_opener(handler):
            res, _, acct_row = self._run_to_done(
                {"apiToken": "pat_live_example", "apiBase": "http://127.0.0.1:18080"},
                {
                    "enabledConnections": True,
                    "enabledAccounts": False,
                    "enabledBalances": False,
                    "enabledTransactions": False,
                },
            )
        self.assertEqual(res["output"]["connections"], 0)
        self.assertEqual(acct_row["properties"]["syncState"], "ok")
        self.assertFalse(any(call[0] == "POST" for call in seen))
        self.assertEqual(seen[0][2], "Bearer pat_live_example")

    def test_rate_limit_429_throttles_without_raising(self):
        def handler(method, full_url, headers, body):
            return 429, {"Retry-After": "3600"}, {"error": "rate_limited", "message": "slow down"}

        with _stub_opener(handler):
            _, _, acct_row = self._run_to_done(
                {"apiToken": "pat_live_example", "apiBase": "http://127.0.0.1:18080"},
                {
                    "enabledConnections": True,
                    "enabledAccounts": False,
                    "enabledBalances": False,
                    "enabledTransactions": False,
                },
            )
        self.assertEqual(acct_row["properties"]["syncState"], "throttled")
        self.assertTrue(acct_row["properties"].get("retryNotBefore"))
        self.assertIn("rate limited", acct_row["properties"].get("syncMessage", "").lower())


    def test_a_short_rate_limit_is_the_hosts_to_retry(self):
        # A wait of seconds would otherwise sit until the hourly schedule;
        # raised as temporary, the host retries the delivery from its
        # continuation. The token mint's 429 takes the same path.
        for path in ("/api/v1/finance/connections", "/managed/v1/users/mu-1/tokens"):
            def handler(method, full_url, headers, body, path=path):
                parsed = urllib.parse.urlparse(full_url)
                if parsed.path == path:
                    return 429, {"Retry-After": "12"}, {"error": "rate_limited", "message": "Too Many Attempts."}
                if method == "POST":
                    return 200, {}, {"access_token": "tok-short-1"}
                return 404, {}, {"error": "unexpected path"}

            with self.subTest(path=path), _stub_opener(handler):
                with self.assertRaises(_TemporaryError):
                    self._run_to_done(
                        {"clientId": "cid-test", "clientSecret": "oac_test_secret",
                         "apiBase": "http://127.0.0.1:18080"},
                        {"managedUserId": "mu-1", "enabledConnections": True, "enabledAccounts": False,
                         "enabledBalances": False, "enabledTransactions": False},
                    )

class SynciWebhookTest(unittest.TestCase):
    def _call(self, event_obj, accounts):
        host = _FakeHost({SYNCI_API.ACCOUNT_KIND: accounts})
        res = SYNCIWEBHOOK["main"]({
            "config": {"accounts": accounts},
            "envelope": {"request": {"body": {"text": json.dumps(event_obj)}}},
        }, host)
        return res, host

    def test_skips_test_sentinel(self):
        res, host = self._call(
            {"event_type": "balance.updated", "managed_user": {"id": SYNCIWEBHOOK["TEST_SENTINEL"]}},
            [{"id": "acct-1", "properties": {"managedUserId": "mu-real"}}],
        )
        self.assertEqual(res["output"], {"ignored": "test-delivery", "eventType": "balance.updated"})
        self.assertEqual(host.effects.patches, [])

    def test_routes_balance_and_transactions_via_webhook_requested_at(self):
        acct = {
            "id": "acct-1",
            "properties": {
                "managedUserId": "mu-real",
                "syncRequestedAt": "2026-10-01T00:00:00Z",
            },
        }
        res, host = self._call(
            {
                "event_type": "transactions.created",
                "managed_user": {"id": "mu-real", "external_user_id": "person.example.test"},
                "data": {"financial_connection": {"institution": {"name": "Monzo"}}},
            },
            [acct],
        )
        self.assertEqual(res["output"]["accounts"], ["acct-1"])
        self.assertEqual(len(host.effects.patches), 1)
        patch = host.effects.patches[0][2]
        self.assertIn("webhookRequestedAt", patch)
        self.assertNotIn("syncRequestedAt", patch)

    def test_connection_expiring_and_expired_status_messages(self):
        acct = {"id": "acct-1", "properties": {"managedUserId": "mu-real"}}
        _, host_expiring = self._call(
            {
                "event_type": "connection.expiring",
                "managed_user": {"id": "mu-real"},
                "data": {"days_remaining": 7, "financial_connection": {"institution": {"name": "Monzo"}}},
            },
            [acct],
        )
        msg = host_expiring.effects.patches[0][2]["syncMessage"]
        self.assertIn("Monzo consent expires in 7 days", msg)
        self.assertNotIn("webhookRequestedAt", host_expiring.effects.patches[0][2])

        _, host_expired = self._call(
            {
                "event_type": "connection.expired",
                "managed_user": {"id": "mu-real"},
                "data": {"financial_connection": {"institution": {"name": "Monzo"}}},
            },
            [acct],
        )
        p_expired = host_expired.effects.patches[0][2]
        self.assertEqual(p_expired["syncState"], "erroring")
        self.assertIn("webhookRequestedAt", p_expired)
        self.assertIn("Monzo consent expired", p_expired["syncMessage"])


class AdaptSynciTest(unittest.TestCase):
    def _send(self, host, kind, rid, record):
        return ADAPTSYNCI["main"]({
            "envelope": {
                "change": {"kind": kind, "id": rid},
                "record": record,
            }
        }, host)

    def test_full_monzo_shaped_pipeline_and_deletes(self):
        conn, acct1, _, bal1, txn1, txn2 = _sample_fixtures()
        host = _FakeHost()
        aid = "acct-synci-1"

        conn_props = SYNCISYNC["_map_connection"](aid, conn)
        conn_rid = SYNCISYNC["_row_id"](host, aid, "connection", conn["id"])
        host.effects.put(SYNCI_API.CONNECTION_KIND, conn_rid, conn_props)
        inst_res = self._send(
            host,
            SYNCI_API.CONNECTION_KIND,
            conn_rid,
            {"id": conn_rid, "kind": SYNCI_API.CONNECTION_KIND, "properties": conn_props},
        )
        self.assertEqual(inst_res["output"]["institution"], "bic-monzgb2l")
        inst = host.records.get(ADAPTSYNCI["BANK_INST"], "bic-monzgb2l")
        self.assertIsNotNone(inst)
        self.assertEqual(inst["properties"]["bic"], "MONZGB2L")
        self.assertEqual(inst["properties"]["country"], "GB")
        self.assertEqual(inst["properties"]["logoUrl"], "https://cdn.example.test/monzo.png")

        fa_props = SYNCISYNC["_map_fin_account"](host, aid, acct1)
        fa_rid = SYNCISYNC["_row_id"](host, aid, "financialaccount", acct1["id"])
        host.effects.put(SYNCI_API.FIN_ACCOUNT_KIND, fa_rid, fa_props)
        acct_res = self._send(
            host,
            SYNCI_API.FIN_ACCOUNT_KIND,
            fa_rid,
            {"id": fa_rid, "kind": SYNCI_API.FIN_ACCOUNT_KIND, "properties": fa_props},
        )
        bank_acct_id = acct_res["output"]["account"]
        bank_acct = host.records.get(ADAPTSYNCI["BANK_ACCT"], bank_acct_id)["properties"]
        self.assertEqual(bank_acct["institution"], ADAPTSYNCI["BANK_INST"] + "/bic-monzgb2l")
        self.assertEqual(bank_acct["cashAccountType"], "cacc")
        self.assertEqual(bank_acct["usage"], "priv")
        self.assertEqual(bank_acct["availableBalance"], {"amount": 15025, "currency": "GBP"})
        self.assertEqual(bank_acct["bookedBalance"], {"amount": 16525, "currency": "GBP"})
        self.assertEqual(bank_acct["adapter"], "synci@1")

        bal_props = SYNCISYNC["_map_balance"](host, aid, acct1["id"], bal1)
        bal_rid = SYNCISYNC["_row_id"](host, aid, "balance", bal1["id"])
        host.effects.put(SYNCI_API.BALANCE_KIND, bal_rid, bal_props)
        bal_res = self._send(
            host,
            SYNCI_API.BALANCE_KIND,
            bal_rid,
            {"id": bal_rid, "kind": SYNCI_API.BALANCE_KIND, "properties": bal_props},
        )
        bank_bal_id = bal_res["output"]["balance"]
        bank_bal = host.records.get(ADAPTSYNCI["BANK_BAL"], bank_bal_id)["properties"]
        self.assertEqual(bank_bal["account"], ADAPTSYNCI["BANK_ACCT"] + "/" + bank_acct_id)
        self.assertEqual(bank_bal["amount"], {"amount": 15025, "currency": "GBP"})
        self.assertEqual(bank_bal["balanceType"], "interimavailable")
        self.assertEqual(bank_bal["at"], "2026-10-15T10:05:00Z")

        t1_props = SYNCISYNC["_map_transaction"](host, aid, txn1)
        t1_rid = SYNCISYNC["_row_id"](host, aid, "transaction", txn1["id"])
        host.effects.put(SYNCI_API.TXN_KIND, t1_rid, t1_props)
        t1_res = self._send(
            host,
            SYNCI_API.TXN_KIND,
            t1_rid,
            {"id": t1_rid, "kind": SYNCI_API.TXN_KIND, "properties": t1_props},
        )
        bank_t1_id = t1_res["output"]["transaction"]
        bank_t1 = host.records.get(ADAPTSYNCI["BANK_TXN"], bank_t1_id)["properties"]
        self.assertEqual(bank_t1["amount"], {"amount": -1250, "currency": "GBP"})
        self.assertEqual(bank_t1["direction"], "debit")
        self.assertEqual(bank_t1["status"], "booked")
        self.assertEqual(bank_t1["currencyExchange"]["exchangeRate"], "0.862069")
        self.assertEqual(bank_t1["currencyExchange"]["instructedAmount"], {"amount": 1450, "currency": "EUR"})

        t2_props = SYNCISYNC["_map_transaction"](host, aid, txn2)
        t2_rid = SYNCISYNC["_row_id"](host, aid, "transaction", txn2["id"])
        host.effects.put(SYNCI_API.TXN_KIND, t2_rid, t2_props)
        t2_res = self._send(
            host,
            SYNCI_API.TXN_KIND,
            t2_rid,
            {"id": t2_rid, "kind": SYNCI_API.TXN_KIND, "properties": t2_props},
        )
        bank_t2_id = t2_res["output"]["transaction"]
        bank_t2 = host.records.get(ADAPTSYNCI["BANK_TXN"], bank_t2_id)["properties"]
        self.assertEqual(bank_t2["amount"], {"amount": 25000, "currency": "GBP"})
        self.assertEqual(bank_t2["direction"], "credit")
        self.assertEqual(bank_t2["status"], "pending")
        self.assertEqual(
            bank_t2["counterpartyAccount"],
            ADAPTSYNCI["BANK_ACCT"] + "/" + host.ids.external("synci", aid, "account/102"),
        )
        self.assertEqual(
            bank_t2["counterpartyTransaction"],
            ADAPTSYNCI["BANK_TXN"] + "/" + host.ids.external("synci", aid, "transaction/tx-xfer-out"),
        )

        del_txn = self._send(host, SYNCI_API.TXN_KIND, t1_rid, None)
        self.assertEqual(del_txn["output"]["deleted"], 1)
        self.assertIsNone(host.records.get(ADAPTSYNCI["BANK_TXN"], bank_t1_id))
        self.assertIsNotNone(host.records.get(ADAPTSYNCI["BANK_TXN"], bank_t2_id))

        del_conn = self._send(host, SYNCI_API.CONNECTION_KIND, conn_rid, {"id": conn_rid, "deletedAt": "2026-10-16T00:00:00Z"})
        self.assertIn("kept shared institution", del_conn["output"]["skipped"])
        self.assertIsNotNone(host.records.get(ADAPTSYNCI["BANK_INST"], "bic-monzgb2l"))


def _monzo_txn(tid, fa, amount, day, code, payee=None, line="", mcc=None, declined=False):
    # Monzo through GoCardless: `structured_array` is ONE string of
    # `key: value` pairs, despite its name.
    raw = {
        "id": tid,
        "financial_account_id": fa,
        "amount": amount,
        "currency": "GBP",
        "booked": True,
        "origin": "PROVIDER",
        "booking_date": day,
        "booking_datetime": day + "T09:00:00.000000Z",
        "mapped_fields": {"date": day, "payee": payee, "description": payee},
        "remittance_information": {
            "structured_array": "declined: %s | rawTransactionDescription: %s" % (declined, line),
            "unstructured": payee,
        },
        "codes": {"proprietary_bank_transaction_code": code},
        "created_at": day + "T09:00:05Z",
        "updated_at": day + "T09:00:05Z",
    }
    if payee:
        raw["creditor"] = {"name": payee}
    if mcc:
        raw["codes"]["merchant_category_code"] = mcc
    return raw


class AdaptSynciLinksTest(unittest.TestCase):
    AID = "acct-synci-1"

    def setUp(self):
        self.host = _FakeHost()
        _conn, acct1, acct2, _bal1, _t1, _t2 = _sample_fixtures()
        joint = dict(acct1, id=104, name="Joint", details="Joint Account")
        for raw in (acct1, acct2, joint):
            self._adapt(SYNCI_API.FIN_ACCOUNT_KIND, "financialaccount", raw, SYNCISYNC["_map_fin_account"](self.host, self.AID, raw))

    def _adapt(self, kind, what, raw, props):
        rid = SYNCISYNC["_row_id"](self.host, self.AID, what, raw["id"])
        self.host.effects.put(kind, rid, props)
        return ADAPTSYNCI["main"]({"envelope": {
            "change": {"kind": kind, "id": rid},
            "record": {"id": rid, "kind": kind, "properties": props},
        }}, self.host)["output"]

    def _txn(self, raw):
        out = self._adapt(SYNCI_API.TXN_KIND, "transaction", raw, SYNCISYNC["_map_transaction"](self.host, self.AID, raw))
        return out

    def _bank_txn(self, tid):
        rid = self.host.ids.external("synci", self.AID, "transaction/%s" % tid)
        return self.host.records.get(ADAPTSYNCI["BANK_TXN"], rid)["properties"]

    def _bank_acct_ref(self, fa):
        return ADAPTSYNCI["BANK_ACCT"] + "/" + self.host.ids.external("synci", self.AID, "account/%s" % fa)

    def test_structured_remittance_is_one_string_and_names_the_statement_line(self):
        raw = _monzo_txn(1, 101, "-215.40", "2025-12-17", "mastercard", "Numan",
                         "Vir Health Ltd         London        GBR", mcc="5912")
        mirror = SYNCISYNC["_map_transaction"](self.host, self.AID, raw)
        self.assertEqual(mirror["remittanceStructured"],
                         "declined: False | rawTransactionDescription: Vir Health Ltd         London        GBR")
        listed = dict(raw, remittance_information={"structured_array": ["INV-77", "ORDER 9"]})
        self.assertEqual(SYNCISYNC["_map_transaction"](self.host, self.AID, listed)["remittanceStructured"],
                         "INV-77 | ORDER 9")
        self._txn(raw)
        bank = self._bank_txn(1)
        self.assertEqual(bank["bankDescription"], "Vir Health Ltd London GBR")
        self.assertNotIn("remittanceStructured", bank)
        self.assertEqual(bank["status"], "booked")

        self._txn(_monzo_txn(2, 101, "-9.99", "2025-12-18", "mastercard", "Numan", "Vir Health Ltd", declined=True))
        self.assertEqual(self._bank_txn(2)["status"], "declined")

    def test_one_counterparty_per_name_gathers_its_spellings_and_keeps_owner_edits(self):
        self._txn(_monzo_txn(1, 101, "-12.99", "2026-01-14", "mastercard", "YouTube Premium",
                             "GOOGLE*YouTubePremium LON", mcc="5818"))
        cp_ref = self._bank_txn(1)["counterparty"]
        cp_id = cp_ref.rsplit("/", 1)[-1]
        # The owner names it and links it to their Google contact.
        self.host.effects.patch(ADAPTSYNCI["BANK_CP"], cp_id, properties={
            "name": "YouTube", "contact": "substrate.reamde.dev/core/contact/google"})
        self._txn(_monzo_txn(2, 101, "-12.99", "2026-02-14", "mastercard", "youtube  premium",
                             "GOOGLE*YouTubePremium LONDON", mcc="4899"))
        self.assertEqual(self._bank_txn(2)["counterparty"], cp_ref)
        cps = self.host.records.rows_by_kind[ADAPTSYNCI["BANK_CP"]]
        self.assertEqual(len(cps), 1)
        cp = cps[0]["properties"]
        self.assertEqual(cp["name"], "YouTube")
        self.assertEqual(cp["contact"], "substrate.reamde.dev/core/contact/google")
        self.assertEqual(cp["aliases"], ["GOOGLE*YouTubePremium LON", "GOOGLE*YouTubePremium LONDON"])
        self.assertEqual(cp["merchantCategoryCode"], "5818")

    def test_a_pot_move_links_both_sides_and_the_pot_to_its_account(self):
        self._txn(_monzo_txn(1, 101, "-100", "2026-10-02", "uk_retail_pot", line="pot_0000AAA"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(1))
        self._txn(_monzo_txn(2, 102, "100", "2026-10-02", "uk_retail_pot", line="pot_0000AAA"))
        out_leg, in_leg = self._bank_txn(1), self._bank_txn(2)
        self.assertEqual(out_leg["counterpartyAccount"], self._bank_acct_ref(102))
        self.assertEqual(in_leg["counterpartyAccount"], self._bank_acct_ref(101))
        self.assertTrue(out_leg["counterpartyTransaction"].endswith(
            self.host.ids.external("synci", self.AID, "transaction/2")))
        self.assertTrue(in_leg["counterpartyTransaction"].endswith(
            self.host.ids.external("synci", self.AID, "transaction/1")))
        pot = self.host.records.get(ADAPTSYNCI["BANK_ACCT"], self._bank_acct_ref(102).rsplit("/", 1)[-1])
        self.assertEqual(pot["properties"]["parent"], self._bank_acct_ref(101))
        current = self.host.records.get(ADAPTSYNCI["BANK_ACCT"], self._bank_acct_ref(101).rsplit("/", 1)[-1])
        self.assertNotIn("parent", current["properties"])
        # Another pot's move the same day is not this one's other side.
        self._txn(_monzo_txn(3, 104, "100", "2026-10-02", "uk_retail_pot", line="pot_0000BBB"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(3))

    def test_a_deleted_record_is_never_patched(self):
        # `get` answers a deleted record with `deletedAt`; a patch onto it is
        # refused and parks the delivery.
        pot_id = self._bank_acct_ref(102).rsplit("/", 1)[-1]
        self.host.records.get(ADAPTSYNCI["BANK_ACCT"], pot_id)["deletedAt"] = "2026-12-11T21:46:36Z"
        self._txn(_monzo_txn(1, 101, "-100", "2026-10-02", "uk_retail_pot", line="pot_0000AAA"))
        self._txn(_monzo_txn(2, 102, "100", "2026-10-02", "uk_retail_pot", line="pot_0000AAA"))
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(102))
        self.assertFalse([p for p in self.host.effects.patches
                          if p[0] == ADAPTSYNCI["BANK_ACCT"] and p[1] == pot_id])

    def test_a_payment_between_own_accounts_links_only_a_single_match(self):
        self._txn(_monzo_txn(1, 101, "-500", "2026-11-01", "p2p_payment", "G Antoniadis & A Example", "Joint"))
        self.assertTrue(self._bank_txn(1).get("counterparty"))
        self._txn(_monzo_txn(2, 104, "500", "2026-11-02", "payport_faster_payments", "Antoniadis G", "Personal"))
        out_leg, in_leg = self._bank_txn(1), self._bank_txn(2)
        self.assertEqual(out_leg["counterpartyAccount"], self._bank_acct_ref(104))
        self.assertEqual(in_leg["counterpartyAccount"], self._bank_acct_ref(101))
        self.assertNotIn("counterparty", out_leg)
        self.assertNotIn("counterparty", in_leg)

        # Two candidates on the other side: no guess, each keeps its counterparty.
        self._txn(_monzo_txn(4, 104, "40", "2026-11-05", "p2p_payment", "Other Friend", "x"))
        self._txn(_monzo_txn(5, 102, "40", "2026-11-05", "p2p_payment", "Third Friend", "y"))
        self._txn(_monzo_txn(3, 101, "-40", "2026-11-05", "p2p_payment", "A Friend", "Friend"))
        for tid in (3, 4, 5):
            self.assertNotIn("counterpartyAccount", self._bank_txn(tid))
            self.assertTrue(self._bank_txn(tid).get("counterparty"))

        # A side already linked is not taken by a later match.
        self._txn(_monzo_txn(6, 102, "500", "2026-11-01", "p2p_payment", "Late", "z"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(6))
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(104))
        self.assertTrue(self._bank_txn(1)["counterpartyTransaction"].endswith(
            self.host.ids.external("synci", self.AID, "transaction/2")))

if __name__ == "__main__":
    unittest.main(verbosity=2)
