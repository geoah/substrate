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
import decimal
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
            rows.extend(r for r in self.rows_by_kind.get(k, ()) if not r.get("deletedAt"))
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
                    if prop == "amount" and "eq" in cond:
                        # The engine compares a decimal by its value.
                        ok = val is not None and decimal.Decimal(str(val)) == decimal.Decimal(str(cond["eq"]))
                    elif "eq" in cond and val != cond["eq"]:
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
        # Only a single-record read carries the marks.
        page = [{k: v for k, v in row.items() if k != "marks"} for row in rows[start:start + limit]]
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
        if if_absent and any(r.get("id") == rid and not r.get("deletedAt") for r in rows):
            return
        self.puts.append((kind, rid, props))
        for existing in rows:
            if existing.get("id") == rid:
                self._merge(existing, props)
                existing.pop("deletedAt", None)
                return
        rows.append({"id": rid, "kind": kind})
        self._merge(rows[-1], props)

    @staticmethod
    def _merge(row, props, by="function"):
        # A put merges as a patch does: a property it does not name stays, and
        # one it names null goes. Each value carries whose write it is.
        merged = dict(row.get("properties") or {}, **props)
        row["properties"] = {k: v for k, v in merged.items() if v is not None}
        marks = dict(row.get("marks") or {}, **{k: {"setBy": {"ref": "core/actor/" + by}} for k in props})
        row["marks"] = {k: m for k, m in marks.items() if k in row["properties"]}

    def patch(self, kind, rid, properties=None, by="function"):
        props = dict(properties or {})
        self.patches.append((kind, rid, props))
        rows = self._records.rows_by_kind.setdefault(kind, [])
        for existing in rows:
            if existing.get("id") == rid:
                self._merge(existing, props, by)
                return

    def delete(self, kind, rid):
        self.deletes.append((kind, rid))
        for row in self._records.rows_by_kind.get(kind, []):
            if row.get("id") == rid:
                # A deleted record keeps what it held until the sweep.
                row["deletedAt"] = "2026-12-11T21:46:36Z"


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

    def test_only_a_web_address_reaches_a_url_property(self):
        conn = _sample_fixtures()[0]
        self.assertEqual(SYNCISYNC["_map_connection"]("a", conn)["institutionLogo"], "https://cdn.example.test/monzo.png")
        for bad in ("data:image/png;base64,AAAA", "DATA:image/png;base64,AAAA", "javascript:alert(1)",
                    "file:///x.png", "/logos/monzo.png", "https://", "http://[", ""):
            with self.subTest(bad=bad):
                raw = dict(conn, institution=dict(conn["institution"], logo=bad))
                mapped = SYNCISYNC["_map_connection"]("a", raw)
                self.assertIsNone(mapped["institutionLogo"])
                self.assertEqual(mapped["institutionName"], "Monzo (Synthetic)")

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
        self.assertEqual(SYNCI_API.decimal_to_money("39000.1234", "CLF"), {"amount": 390001234, "currency": "CLF"})
        self.assertEqual(SYNCI_API.decimal_to_money("1.5", "UYW"), {"amount": 15000, "currency": "UYW"})
        for unknown in ("BTC", "XAU", "XXX", "USDT"):
            self.assertIsNone(SYNCI_API.decimal_to_money("0.5", unknown))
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
        "transactions_last_synced_at": "2026-10-15T10:05:00Z",
        "transactions_backfill_cursor": None,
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
                if qs["filter[financial_account_id]"] != ["101"]:
                    return 200, {}, {"data": [], "links": {}, "meta": {"current_page": 1, "last_page": 1}}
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
            "syncReads": {"depth": "all", "transactions": {"101": "2026-10-15T00:00:00Z"}},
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
        self.assertEqual(len(get_calls), 7)
        self.assertTrue(all(c[3] == "Bearer tok-short-1" for c in get_calls))
        bal_paths = [c[1] for c in get_calls if "/balances" in c[1]]
        self.assertEqual(bal_paths, ["/api/v1/finance/accounts/101/balances"])
        txn_calls = [c for c in get_calls if c[1] == "/api/v1/finance/transactions"]
        self.assertEqual([c[2]["filter[financial_account_id]"] for c in txn_calls], [["101"], ["101"], ["102"]])
        # Each account reads from its own last whole read; 102 has none yet.
        self.assertEqual(txn_calls[0][2]["filter[booking_date_after]"], ["2026-10-01"])
        self.assertNotIn("filter[booking_date_after]", txn_calls[2][2])
        self.assertEqual(txn_calls[0][2]["include"], ["enriched"])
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
        self.assertEqual(len(post_calls), 4)
        running_patches = [p[2] for p in host.effects.patches if p[2].get("syncState") == "running"]
        self.assertEqual(len(running_patches), 3)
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

class _Bank:
    """A loopback Synci over several syncs: accounts, balances and
    transactions held in lists a case edits between runs."""

    ORIGIN = "http://127.0.0.1:18080"
    page_size = 100

    def __init__(self):
        self.connections = [{"id": 1, "enabled": True, "institution": {"id": 7, "name": "Example Bank"}}]
        self.accounts = []
        self.balances = {}
        self.txns = []
        self.fail = {}
        self.requests = []
        # Called before each answer, for what changes while a sync reads.
        self.meanwhile = lambda path, q: None

    def account(self, fid, synced="2026-10-15T10:00:00Z", cursor=None, enabled=True):
        row = {"id": fid, "financial_connection_id": 1, "currency": "GBP", "name": "Account %d" % fid,
               "enabled": enabled, "live": enabled, "transactions_last_synced_at": synced,
               "transactions_backfill_cursor": cursor, "updated_at": "2026-10-15T10:00:00Z"}
        self.accounts = [a for a in self.accounts if a["id"] != fid] + [row]
        return row

    def txn(self, tid, fid, day, amount="-5", booked=True, **more):
        row = dict({"id": tid, "financial_account_id": fid, "amount": amount, "currency": "GBP", "booked": booked,
                    "booking_date": day, "created_at": "2026-10-15T10:00:00Z", "updated_at": "2026-10-15T10:00:00Z"}, **more)
        self.txns = [t for t in self.txns if t["id"] != tid] + [row]
        return row

    def asked(self, path):
        return [q for p, q in self.requests if p == path]

    def __call__(self, method, full_url, headers, body):
        parsed = urllib.parse.urlparse(full_url)
        path = parsed.path.replace("/api/v1/finance", "")
        q = {k: v[0] for k, v in urllib.parse.parse_qs(parsed.query).items()}
        self.requests.append((path, q))
        self.meanwhile(path, q)
        if path in self.fail:
            status, retry = self.fail[path]
            if status == 200:
                return 200, {}, {}
            return status, {"Retry-After": retry} if retry else {}, {"message": "no"}
        if path == "/connections":
            rows = self.connections
        elif path == "/accounts":
            rows = self.accounts
        elif path.endswith("/balances"):
            rows = sorted(self.balances.get(int(path.split("/")[2]), []),
                          key=lambda b: b["reference_date"], reverse=True)
        elif path == "/transactions":
            rows = [t for t in self.txns
                    if q.get("filter[financial_account_id]") in (None, str(t["financial_account_id"]))
                    and (not q.get("filter[booking_date_after]")
                         or (t["booking_date"] or "") >= q["filter[booking_date_after]"])
                    and (not q.get("filter[booking_date_before]")
                         or (t["booking_date"] or "9") <= q["filter[booking_date_before]"])]
            rows.sort(key=lambda t: t["booking_date"] or "", reverse=True)
        elif path.startswith("/transactions/"):
            rows = [t for t in self.txns if str(t["id"]) == path.rsplit("/", 1)[-1]]
            return (200, {}, {"data": rows[0]}) if rows else (404, {}, {"message": "Not found"})
        else:
            return 404, {}, {"message": "Not found"}
        size, page = min(int(q["page[size]"]), self.page_size), int(q["page[number]"])
        last = max(1, -(-len(rows) // size))
        return 200, {}, {"data": rows[(page - 1) * size:page * size], "links": {},
                         "meta": {"current_page": page, "last_page": last}}


class SynciRepeatedSyncTest(unittest.TestCase):
    """What a second sync does with what the first one left."""

    def setUp(self):
        self.bank = _Bank()
        self.acct = {"id": "acct-1", "kind": SYNCI_API.ACCOUNT_KIND, "properties": {
            "syncFrequency": "every6h", "backfillDepth": "all"}}
        self.host = _FakeHost({SYNCI_API.ACCOUNT_KIND: [self.acct]})

    @property
    def props(self):
        return self.acct["properties"]

    def sync(self, scheduled=False):
        self.bank.requests = []
        self.host._cursor = None
        for _ in range(60):
            payload = {"config": {"accounts": [self.acct], "inputs": {"connector": {"properties": {
                "apiToken": "pat_example", "apiBase": _Bank.ORIGIN}}}}, "args": {}}
            if not scheduled and self.host._cursor is None:
                payload["envelope"] = {"record": self.acct}
            with _stub_opener(self.bank):
                res = SYNCISYNC["main"](payload, self.host)
            if not res.get("more"):
                return res["output"]
            # The checkpoint crosses the runner as JSON.
            self.host._cursor = json.loads(json.dumps(res["more"]["cursor"]))
        self.fail("syncisync did not finish")

    def held(self, kind, prop):
        return {str(r["properties"][prop]): r["properties"]
                for r in self.host.records.rows_by_kind.get(kind, []) if not r.get("deletedAt")}

    def held_txns(self):
        return self.held(SYNCI_API.TXN_KIND, "transactionId")

    def test_a_sync_before_the_bank_is_picked_reads_nothing_and_completes_nothing(self):
        self.sync()
        self.assertEqual(self.props["syncState"], "ok")
        self.assertNotIn("lastCompletedAt", self.props)
        self.assertIn("connect a bank", self.props["syncMessage"])
        self.assertIn("press Sync now", self.props["syncMessage"])
        self.bank.account(101)
        self.bank.txn(1, 101, "2023-01-05")
        self.bank.txn(2, 101, "2026-10-14")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1", "2"})
        self.assertIn("lastCompletedAt", self.props)

    def test_each_account_is_read_whole_until_synci_holds_its_history(self):
        self.bank.account(101, cursor="2026-07-15")
        self.bank.txn(1, 101, "2026-10-14")
        self.sync()
        # The next window is in, and the cursor still says there is more.
        self.bank.account(101, cursor="2026-04-15")
        self.bank.txn(2, 101, "2026-05-01")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1", "2"})
        self.bank.account(101)
        self.bank.txn(3, 101, "2025-02-01")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1", "2", "3"})
        # From here on the account reads its overlap, and one added later
        # still reads everything.
        self.bank.account(102)
        self.bank.txn(4, 102, "2024-06-01")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1", "2", "3", "4"})
        after = {q["filter[financial_account_id]"]: q.get("filter[booking_date_after]")
                 for q in self.bank.asked("/transactions")}
        self.assertEqual(after, {"101": "2026-10-01", "102": None})

    def test_a_consent_renewed_late_reads_from_the_last_day_synci_reached(self):
        self.bank.account(101, synced="2026-07-01T10:00:00Z")
        self.sync()
        self.sync()
        self.assertEqual(self.bank.asked("/transactions")[0]["filter[booking_date_after]"], "2026-06-17")
        self.bank.account(101, synced="2026-10-15T10:00:00Z")
        self.bank.txn(1, 101, "2026-07-20")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1"})

    def test_an_account_synci_has_never_read_is_asked_for_whole_every_time(self):
        self.bank.account(101, synced=None)
        self.sync()
        self.sync()
        self.assertNotIn("filter[booking_date_after]", self.bank.asked("/transactions")[0])

    def test_the_owner_may_ask_for_everything_again(self):
        self.bank.account(101)
        self.sync()
        self.bank.txn(1, 101, "2020-01-01")
        self.sync()
        self.assertEqual(self.held_txns(), {})
        self.props["fullSyncRequestedAt"] = "2026-10-16T09:00:00Z"
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1"})
        self.assertEqual(self.props["fullSyncAck"], "2026-10-16T09:00:00Z")
        self.sync()
        self.assertIn("filter[booking_date_after]", self.bank.asked("/transactions")[0])
        # Another depth reads again too.
        self.props["backfillDepth"] = "last1y"
        self.sync()
        self.assertNotEqual(self.bank.asked("/transactions")[0]["filter[booking_date_after]"], "2026-10-01")

    def _two_accounts(self):
        for fid in (101, 102):
            self.bank.account(fid)
            self.bank.txn(fid, fid, "2026-10-14")
            self.bank.balances[fid] = [{"id": fid * 10, "amount": "1", "currency": "GBP", "reference_date": "2026-10-14"}]

    def test_an_account_synci_keeps_failing_on_costs_only_its_own_rows(self):
        for answer in ((503, None), (200, None)):
            with self.subTest(answer=answer):
                self.setUp()
                self._two_accounts()
                self.bank.fail["/accounts/101/balances"] = answer
                self.sync()
                self.assertEqual(self.props["syncState"], "erroring")
                self.assertIn("financial account 101", self.props["syncError"])
                self.assertNotIn("syncPending", self.props)
                self.assertNotIn("lastCompletedAt", self.props)
                self.assertNotIn("101", self.props["syncReads"]["balances"])
                self.assertEqual(set(self.held_txns()), {"101", "102"})
                self.assertEqual(set(self.held(SYNCI_API.BALANCE_KIND, "balanceId")), {"1020"})
                self.bank.fail = {}
                self.sync()
                self.assertEqual(self.props["syncState"], "ok")
                self.assertNotIn("syncError", self.props)
                self.assertEqual(set(self.held(SYNCI_API.BALANCE_KIND, "balanceId")), {"1010", "1020"})

    def test_a_failing_transaction_read_leaves_the_next_account_its_turn(self):
        self._two_accounts()
        real = self.bank.meanwhile

        def fail_one(path, q):
            self.bank.fail = {"/transactions": (500, None)} if q.get("filter[financial_account_id]") == "101" else {}

        self.bank.meanwhile = fail_one
        self.sync()
        self.assertEqual(set(self.held_txns()), {"102"})
        self.assertEqual(self.props["syncState"], "erroring")
        self.assertEqual(set(self.props["syncReads"]["transactions"]), {"102"})
        self.bank.meanwhile, self.bank.fail = real, {}
        self.sync()
        self.assertEqual(set(self.held_txns()), {"101", "102"})

    def test_synci_out_of_reach_is_the_hosts_to_retry(self):
        def refuse(_req, timeout=None):
            raise urllib.error.URLError(ConnectionRefusedError("refused"))

        def hang(_req, timeout=None):
            raise TimeoutError("timed out")

        for fail, answered in ((refuse, False), (hang, True)):
            real, SYNCI_API._OPENER = SYNCI_API._OPENER, types.SimpleNamespace(open=fail)
            try:
                with self.assertRaises(SYNCI_API.SynciTemporaryError) as got:
                    SYNCI_API.request_json("GET", _Bank.ORIGIN + "/x")
            finally:
                SYNCI_API._OPENER = real
            self.assertIs(SYNCISYNC["_refused"](got.exception), answered)

    def test_an_answer_without_its_list_is_no_empty_list(self):
        self._two_accounts()
        self.bank.txn(1, 101, "2026-10-14", booked=False)
        self.sync()
        reads = self.props["syncReads"]
        for path in ("/connections", "/accounts"):
            self.bank.fail = {path: (200, None)}
            with self.assertRaises(_TemporaryError):
                self.sync()
        self.bank.fail = {"/transactions": (200, None)}
        self.sync()
        self.assertEqual(self.props["syncState"], "erroring")
        self.assertEqual(self.props["syncReads"]["transactions"], reads["transactions"])
        self.assertIn("1", self.held_txns())
        for kind, prop in ((SYNCI_API.FIN_ACCOUNT_KIND, "financialAccountId"), (SYNCI_API.CONNECTION_KIND, "connectionId")):
            self.assertTrue(all(row["enabled"] for row in self.held(kind, prop).values()))

    def _windows(self, pages, size):
        prev = SYNCISYNC["TXN_WINDOW_PAGES"]
        self.addCleanup(SYNCISYNC.__setitem__, "TXN_WINDOW_PAGES", prev)
        SYNCISYNC["TXN_WINDOW_PAGES"], self.bank.page_size = pages, size

    def test_a_pending_row_that_moves_between_pages_is_kept(self):
        self.bank.account(101)
        for tid, day in ((1, "2026-10-14"), (2, "2026-10-13"), (3, "2026-10-12"), (4, "2026-10-11")):
            self.bank.txn(tid, 101, day, booked=False)
        self.sync()
        self._windows(10, 2)

        def book(path, q):
            # Two rows go as the second page is asked for, and 3 slips to the first.
            if path == "/transactions" and q["page[number]"] == "2":
                self.bank.txns = [t for t in self.bank.txns if t["id"] not in (1, 2)]

        self.bank.meanwhile = book
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1", "2", "3", "4"})
        self.assertTrue(self.bank.asked("/transactions/3"))
        self.bank.meanwhile = lambda path, q: None
        self.sync()
        self.assertEqual(set(self.held_txns()), {"3", "4"})

    def test_nothing_is_deleted_before_the_last_window(self):
        self.bank.account(101)
        for tid in range(1, 9):
            self.bank.txn(tid, 101, "2026-10-%02d" % (tid + 3), booked=False)
        self.sync()
        self._windows(1, 2)
        prev, SYNCISYNC["HOP_REQUESTS"] = SYNCISYNC["HOP_REQUESTS"], 1
        self.addCleanup(SYNCISYNC.__setitem__, "HOP_REQUESTS", prev)
        self.sync()
        self.assertEqual(set(self.held_txns()), {str(t) for t in range(1, 9)})
        self.assertEqual(self.host.effects.deletes, [])
        # Every row was seen, so none had to be asked for.
        self.assertEqual([p for p, _ in self.bank.requests if p.startswith("/transactions/")], [])

    def test_a_day_too_full_to_read_whole_deletes_nothing_it_did_not_ask_for(self):
        self.bank.account(101)
        for tid in range(1, 8):
            self.bank.txn(tid, 101, "2026-10-14", booked=False)
        self.bank.txn(8, 101, "2026-10-13", booked=False)
        self.sync()
        self._windows(1, 2)
        self.bank.txns = [t for t in self.bank.txns if t["id"] != 7]
        self.sync()
        self.assertEqual(set(self.held_txns()), {str(t) for t in (1, 2, 3, 4, 5, 6, 8)})

    def test_only_a_missing_row_is_deleted(self):
        self.bank.account(101)
        self.bank.txn(1, 101, "2026-10-14", booked=False)
        self.sync()
        self.bank.txns = []
        for status in (400, 422, 500, 200):
            with self.subTest(status=status):
                self.bank.fail = {"/transactions/1": (status, None)}
                self.sync()
                self.assertEqual(set(self.held_txns()), {"1"})
                self.assertEqual(self.props["syncState"], "ok")
        self.bank.fail = {}
        self.sync()
        self.assertEqual(self.held_txns(), {})

    def test_a_saved_walk_is_dropped_when_the_owner_asks_for_more(self):
        for change in ({"backfillDepth": "last90d"}, {"fullSyncRequestedAt": "2026-10-16T09:00:00Z"}, {}):
            with self.subTest(change=change):
                self.setUp()
                self.bank.account(101)
                self.sync()
                self.bank.fail["/transactions"] = (429, "3600")
                self.sync()
                self.assertTrue(self.props["syncPending"])
                self.bank.fail = {}
                self.props.update(change)
                self.sync()
                self.assertEqual(self.bank.requests[0][0], "/connections" if change else "/transactions")
                self.assertEqual(self.props["syncState"], "ok")

    def test_the_schedule_does_not_wait_for_a_first_bank(self):
        self.assertNotIn("skipped", self.sync(scheduled=True))
        self.assertIn("lastSyncedAt", self.props)
        self.bank.account(101)
        self.bank.txn(1, 101, "2026-10-14")
        self.sync(scheduled=True)
        self.assertEqual(set(self.held_txns()), {"1"})
        # Completed now, so the wait counts.
        self.assertIn("skipped", self.sync(scheduled=True))
        self.assertEqual(self.bank.requests, [])

    def test_a_missing_account_costs_only_its_own_rows(self):
        self._two_accounts()
        self.bank.fail["/accounts/101/balances"] = (404, None)
        self.sync()
        self.assertEqual(self.props["syncState"], "ok")
        self.assertNotIn("syncPending", self.props)
        self.assertIn("refused 1 account", self.props["syncMessage"])
        self.assertEqual(set(self.held_txns()), {"101", "102"})
        self.assertEqual(set(self.held(SYNCI_API.BALANCE_KIND, "balanceId")), {"1020"})

    def test_bad_credentials_leave_no_place_to_resume(self):
        self.bank.account(101)
        self.bank.fail["/transactions"] = (401, None)
        self.sync()
        self.assertEqual(self.props["syncState"], "erroring")
        self.assertNotIn("syncPending", self.props)
        self.bank.fail = {}
        self.sync()
        self.assertEqual(self.bank.requests[0][0], "/connections")
        self.assertEqual(self.props["syncState"], "ok")

    def test_balances_stop_at_the_newest_date_held(self):
        self.bank.account(101)
        days = ["2025-%02d-%02d" % (m, d) for m in range(1, 13) for d in range(1, 29)]
        self.bank.balances[101] = [{"id": i, "amount": "1", "currency": "GBP", "reference_date": day}
                                   for i, day in enumerate(days)]
        self.sync()
        self.assertEqual(len(self.held(SYNCI_API.BALANCE_KIND, "balanceId")), len(days))
        self.assertEqual(len(self.bank.asked("/accounts/101/balances")), 4)
        self.bank.balances[101].append({"id": 900, "amount": "2", "currency": "GBP", "reference_date": "2026-01-01"})
        self.sync()
        self.assertEqual(len(self.bank.asked("/accounts/101/balances")), 1)
        self.assertIn("900", self.held(SYNCI_API.BALANCE_KIND, "balanceId"))

    def test_what_synci_stops_listing_is_switched_off_and_comes_back(self):
        for fid in (101, 102):
            self.bank.account(fid)
        self.sync()
        gone = self.bank.accounts.pop(0)
        self.bank.connections = [dict(self.bank.connections[0], id=2)]
        self.sync()
        rows = self.held(SYNCI_API.FIN_ACCOUNT_KIND, "financialAccountId")
        self.assertEqual((rows["101"]["enabled"], rows["101"]["live"], rows["102"]["enabled"]), (False, False, True))
        self.assertFalse(self.held(SYNCI_API.CONNECTION_KIND, "connectionId")["1"]["enabled"])
        self.bank.accounts.append(gone)
        self.sync()
        self.assertTrue(self.held(SYNCI_API.FIN_ACCOUNT_KIND, "financialAccountId")["101"]["enabled"])

    def test_a_pending_row_that_did_not_come_back_is_deleted(self):
        self.bank.account(101)
        self.bank.txn(1, 101, "2026-10-14", booked=False)
        self.bank.txn(2, 101, "2026-10-14", booked=False)
        self.bank.txn(3, 101, None, booked=False)
        self.bank.txn(4, 101, "2026-08-01", booked=False)
        self.bank.txn(5, 101, None, booked=False)
        self.bank.txn(6, 101, "2026-10-14")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"1", "2", "3", "4", "5", "6"})
        # 1 books under a new id, 2 books under its own, and of the rows no
        # window holds 3 and 4 go while 5 stays pending. 6 was booked, and a
        # booked row is never taken for a lost one.
        self.bank.txns = [t for t in self.bank.txns if t["id"] not in (1, 3, 4, 6)]
        self.bank.txn(2, 101, "2026-10-15")
        self.bank.txn(7, 101, "2026-10-15")
        self.sync()
        self.assertEqual(set(self.held_txns()), {"2", "5", "6", "7"})
        self.assertTrue(self.held_txns()["2"]["booked"])

    def test_a_field_synci_empties_is_cleared(self):
        self.bank.account(101)
        self.bank.txn(1, 101, "2026-10-14", creditor={"name": "Acme"}, mapped_fields={"payee": "Acme"},
                      counterparty={"financial_account_id": 102, "transaction_id": 9, "pairing_status": "PAIRED"},
                      enriched={"counterparty": {"name": "Acme Ltd"}, "category_general": "shopping"})
        self.sync()
        held = self.held_txns()["1"]
        self.assertEqual((held["enrichedMerchantName"], held["enrichedCategory"]), ("Acme Ltd", "shopping"))
        self.bank.txn(1, 101, "2026-10-14", counterparty={
            "financial_account_id": None, "transaction_id": None, "pairing_status": None})
        self.sync()
        held = self.held_txns()["1"]
        for prop in ("creditorName", "mappedPayee", "counterpartyFinancialAccountId", "counterpartyTransactionId",
                     "counterpartyPairingStatus", "enrichedMerchantName"):
            self.assertNotIn(prop, held)

    def test_the_schedule_waits_out_a_hold_and_an_off_frequency(self):
        self.bank.account(101)
        self.bank.txn(1, 101, "2026-10-14")
        self.bank.fail["/transactions"] = (429, "3600")
        self.sync()
        self.assertEqual(self.props["syncState"], "throttled")
        self.assertTrue(self.props["syncPending"])
        self.bank.fail = {}
        self.assertIn("skipped", self.sync(scheduled=True))
        self.assertEqual(self.bank.requests, [])
        # The hold over, an unfinished walk resumes where it stopped.
        self.props["retryNotBefore"] = "2026-01-01T00:00:00Z"
        self.props["syncFrequency"] = "off"
        self.assertIn("skipped", self.sync(scheduled=True))
        self.props["syncFrequency"] = "daily"
        self.sync(scheduled=True)
        self.assertEqual([p for p, _ in self.bank.requests], ["/transactions"])
        self.assertEqual(set(self.held_txns()), {"1"})
        self.assertNotIn("retryNotBefore", self.props)
        self.assertNotIn("syncPending", self.props)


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

        host.effects.delete(SYNCI_API.TXN_KIND, t1_rid)
        del_txn = self._send(host, SYNCI_API.TXN_KIND, t1_rid, None)
        self.assertEqual(del_txn["output"]["deleted"], 1)
        self.assertTrue(host.records.get(ADAPTSYNCI["BANK_TXN"], bank_t1_id)["deletedAt"])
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

    def _delete_txn(self, tid):
        rid = SYNCISYNC["_row_id"](self.host, self.AID, "transaction", tid)
        self.host.effects.delete(SYNCI_API.TXN_KIND, rid)
        ADAPTSYNCI["main"]({"envelope": {
            "change": {"kind": SYNCI_API.TXN_KIND, "id": rid}, "record": None}}, self.host)

    def _bank_txn(self, tid):
        rid = self.host.ids.external("synci", self.AID, "transaction/%s" % tid)
        return self.host.records.get(ADAPTSYNCI["BANK_TXN"], rid)["properties"]

    def _bank_acct_ref(self, fa):
        return ADAPTSYNCI["BANK_ACCT"] + "/" + self.host.ids.external("synci", self.AID, "account/%s" % fa)

    def test_structured_remittance_is_one_string_and_names_the_statement_line(self):
        raw = _monzo_txn(1, 101, "-18.20", "2026-03-10", "mastercard", "Acme Pharmacy",
                         "ACME PHARMACY          LONDON        GBR", mcc="5912")
        mirror = SYNCISYNC["_map_transaction"](self.host, self.AID, raw)
        self.assertEqual(mirror["remittanceStructured"],
                         "declined: False | rawTransactionDescription: ACME PHARMACY          LONDON        GBR")
        listed = dict(raw, remittance_information={"structured_array": ["INV-77", "ORDER 9"]})
        self.assertEqual(SYNCISYNC["_map_transaction"](self.host, self.AID, listed)["remittanceStructured"],
                         "INV-77 | ORDER 9")
        self._txn(raw)
        bank = self._bank_txn(1)
        self.assertEqual(bank["bankDescription"], "ACME PHARMACY LONDON GBR")
        self.assertNotIn("remittanceStructured", bank)
        self.assertEqual(bank["status"], "booked")

        self._txn(_monzo_txn(2, 101, "-9.99", "2026-03-11", "mastercard", "Acme Pharmacy", "ACME PHARMACY", declined=True))
        self.assertEqual(self._bank_txn(2)["status"], "declined")

    def test_one_counterparty_per_name_gathers_its_spellings_and_keeps_owner_edits(self):
        self._txn(_monzo_txn(1, 101, "-7.50", "2026-01-14", "mastercard", "Acme Video",
                             "ACME*VIDEO LON", mcc="5818"))
        cp_ref = self._bank_txn(1)["counterparty"]
        cp_id = cp_ref.rsplit("/", 1)[-1]
        # The owner names it and links it to their Acme contact.
        self.host.effects.patch(ADAPTSYNCI["BANK_CP"], cp_id, properties={
            "name": "Acme", "contact": "substrate.reamde.dev/core/contact/acme"}, by="person")
        self._txn(_monzo_txn(2, 101, "-7.50", "2026-02-14", "mastercard", "acme  video",
                             "ACME*VIDEO LONDON", mcc="4899"))
        self.assertEqual(self._bank_txn(2)["counterparty"], cp_ref)
        cps = self.host.records.rows_by_kind[ADAPTSYNCI["BANK_CP"]]
        self.assertEqual(len(cps), 1)
        cp = cps[0]["properties"]
        self.assertEqual(cp["name"], "Acme")
        self.assertEqual(cp["contact"], "substrate.reamde.dev/core/contact/acme")
        self.assertEqual(cp["aliases"], ["ACME*VIDEO LON", "ACME*VIDEO LONDON"])
        self.assertEqual(cp["merchantCategoryCode"], "5818")

    def test_a_pot_move_links_both_sides_and_the_pot_to_its_account(self):
        self._txn(_monzo_txn(1, 101, "-100", "2026-04-02", "uk_retail_pot", line="pot_0000AAA"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(1))
        self._txn(_monzo_txn(2, 102, "100", "2026-04-02", "uk_retail_pot", line="pot_0000AAA"))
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
        self._txn(_monzo_txn(3, 104, "100", "2026-04-02", "uk_retail_pot", line="pot_0000BBB"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(3))

    def test_a_deleted_record_is_never_patched(self):
        # `get` answers a deleted record with `deletedAt`; a patch onto it is
        # refused and parks the delivery.
        pot_id = self._bank_acct_ref(102).rsplit("/", 1)[-1]
        self.host.records.get(ADAPTSYNCI["BANK_ACCT"], pot_id)["deletedAt"] = "2026-12-11T21:46:36Z"
        self._txn(_monzo_txn(1, 101, "-100", "2026-04-02", "uk_retail_pot", line="pot_0000AAA"))
        self._txn(_monzo_txn(2, 102, "100", "2026-04-02", "uk_retail_pot", line="pot_0000AAA"))
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(102))
        self.assertFalse([p for p in self.host.effects.patches
                          if p[0] == ADAPTSYNCI["BANK_ACCT"] and p[1] == pot_id])

    def test_a_payment_between_own_accounts_links_only_a_single_match(self):
        self._txn(_monzo_txn(1, 101, "-60", "2026-05-01", "p2p_payment", "A Example & B Example", "Joint"))
        self.assertTrue(self._bank_txn(1).get("counterparty"))
        self._txn(_monzo_txn(2, 104, "60", "2026-05-02", "payport_faster_payments", "Example A", "Personal"))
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
        self._txn(_monzo_txn(6, 102, "60", "2026-05-01", "p2p_payment", "Late", "z"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(6))
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(104))
        self.assertTrue(self._bank_txn(1)["counterpartyTransaction"].endswith(
            self.host.ids.external("synci", self.AID, "transaction/2")))

    def _pair(self, amount="60"):
        self._txn(_monzo_txn(1, 101, "-" + amount, "2026-05-01", "p2p_payment", "Joint account", "Rent"))
        self._txn(_monzo_txn(2, 104, amount, "2026-05-02", "payport_faster_payments", "A Example", "Rent"))
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(104))

    def test_a_link_stands_when_its_row_comes_again_after_a_second_candidate(self):
        self._pair()
        self._txn(_monzo_txn(3, 102, "60", "2026-05-01", "p2p_payment", "Friend", "x"))
        again = _monzo_txn(1, 101, "-60", "2026-05-01", "p2p_payment", "Joint account", "Rent")
        self._txn(dict(again, updated_at="2026-05-03T09:00:00Z"))
        out_leg = self._bank_txn(1)
        self.assertEqual(out_leg["counterpartyAccount"], self._bank_acct_ref(104))
        self.assertNotIn("counterparty", out_leg)

    def _assert_unlinked(self, tid):
        side = self._bank_txn(tid)
        self.assertNotIn("counterpartyAccount", side)
        self.assertNotIn("counterpartyTransaction", side)
        self.assertTrue(side.get("counterparty"))

    def test_a_link_comes_off_both_sides_when_a_row_no_longer_fits(self):
        for change in ("declined", "amount", "deleted"):
            with self.subTest(change=change):
                self.setUp()
                self._pair()
                if change == "deleted":
                    self._delete_txn(1)
                else:
                    raw = _monzo_txn(1, 101, "-61" if change == "amount" else "-60", "2026-05-01", "p2p_payment",
                                     "Joint account", "Rent", declined=change == "declined")
                    self._txn(dict(raw, updated_at="2026-05-03T09:00:00Z"))
                    self._assert_unlinked(1)
                self._assert_unlinked(2)

    def test_two_currencies_or_a_full_page_link_nothing(self):
        self._txn(_monzo_txn(1, 101, "-60", "2026-05-01", "p2p_payment", "One", "x"))
        self._txn(dict(_monzo_txn(2, 104, "60", "2026-05-01", "p2p_payment", "Two", "y"), currency="EUR"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(2))
        # A second match may sit past a full page, so none of it is the sole one.
        for n in range(ADAPTSYNCI["MAX_LEGS"]):
            self.host.effects.put(SYNCI_API.TXN_KIND, "filler-%d" % n, {
                "bookingDate": "2026-05-01", "proprietaryBankTransactionCode": "p2p_payment",
                "amount": "-60", "currency": "GBP"})
        self._txn(_monzo_txn(3, 104, "60", "2026-05-01", "p2p_payment", "Two", "y"))
        self.assertNotIn("counterpartyAccount", self._bank_txn(3))

    def test_a_busy_day_costs_a_search_nothing(self):
        for n in range(400):
            self.host.effects.put(SYNCI_API.TXN_KIND, "busy-%d" % n, {
                "bookingDate": "2026-05-01", "proprietaryBankTransactionCode": "p2p_payment",
                "amount": "-%d.10" % n, "currency": "GBP"})
        self._pair("60.00")
        self._txn(_monzo_txn(3, 102, "60", "2026-05-01", "p2p_payment", "Friend", "x"))
        read = 0
        real = self.host.records.list

        def count(*args, **kwargs):
            nonlocal read
            page = real(*args, **kwargs)
            read += len(page["records"])
            return page

        self.host.records.list = count
        self._delete_txn(1)
        self.assertLess(read, 20)
        self.assertTrue(self.host.records.get(ADAPTSYNCI["BANK_TXN"], self.host.ids.external(
            "synci", self.AID, "transaction/1"))["deletedAt"])

    def test_spellings_are_capped_and_a_payment_note_is_not_one(self):
        for n in range(30):
            self._txn(_monzo_txn(n, 101, "-5", "2026-06-01", "mastercard", "Acme Power", "ACME POWER REF%02d" % n))
        self._txn(_monzo_txn(40, 101, "-5", "2026-06-02", "p2p_payment", "B Friend", "a private note"))
        by_name = {r["properties"]["name"]: r["properties"]
                   for r in self.host.records.rows_by_kind[ADAPTSYNCI["BANK_CP"]]}
        self.assertEqual(len(by_name["Acme Power"]["aliases"]), 20)
        self.assertNotIn("aliases", by_name["B Friend"])

    def test_a_head_office_bic_is_the_same_institution(self):
        self.assertEqual(ADAPTSYNCI["_inst_id"]({"institutionBic": "MONZGB2LXXX"}),
                         ADAPTSYNCI["_inst_id"]({"institutionBic": "MONZGB2L"}))
        self.assertEqual(ADAPTSYNCI["_inst_id"]({"institutionBic": "MONZGB2L123"}), "bic-monzgb2l123")

    def test_a_pending_payment_booked_under_a_new_id_links_once(self):
        def pay(tid, fa, amount, booked):
            self._txn(dict(_monzo_txn(tid, fa, amount, "2026-05-01", "p2p_payment", "Joint", "Rent"), booked=booked))

        for linked_first in (True, False):
            with self.subTest(linked_first=linked_first):
                self.setUp()
                pay(1, 101, "-60", False)
                if linked_first:
                    pay(3, 104, "60", True)
                    self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(104))
                pay(2, 101, "-60", True)
                if not linked_first:
                    pay(3, 104, "60", True)
                    self.assertNotIn("counterpartyAccount", self._bank_txn(3))
                self._delete_txn(1)
                self.assertTrue(self._bank_txn(2)["counterpartyTransaction"].endswith(
                    self.host.ids.external("synci", self.AID, "transaction/3")))
                self.assertTrue(self._bank_txn(3)["counterpartyTransaction"].endswith(
                    self.host.ids.external("synci", self.AID, "transaction/2")))
                self.assertNotIn("counterparty", self._bank_txn(3))

    def test_a_pairing_synci_moves_or_drops_frees_the_former_side(self):
        def pay(tid, fa, amount, other_fa=None, other=None):
            raw = _monzo_txn(tid, fa, amount, "2026-05-01", "mastercard", "Payee %d" % tid, "line")
            raw["counterparty"] = {"financial_account_id": other_fa, "transaction_id": other, "pairing_status": None}
            self._txn(raw)

        pay(1, 101, "-60", 104, 2)
        pay(2, 104, "60", 101, 1)
        self.assertNotIn("counterparty", self._bank_txn(1))
        # Synci pairs 1 with 3 now; 2 is on its own again.
        pay(1, 101, "-60", 102, 3)
        self._assert_unlinked(2)
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(102))
        pay(3, 102, "60", 101, 1)
        # And then with none: no code of the bank's says these are a transfer.
        pay(1, 101, "-60")
        self._assert_unlinked(1)
        self._assert_unlinked(3)

    def test_a_link_stands_while_synci_still_looks_for_the_other_payment(self):
        self._pair()

        def pending(other_fa):
            raw = _monzo_txn(1, 101, "-60", "2026-05-01", "p2p_payment", "Joint account", "Rent")
            raw["counterparty"] = {"financial_account_id": other_fa, "transaction_id": None, "pairing_status": "PENDING"}
            self._txn(dict(raw, updated_at="2026-05-03T09:00:00Z"))

        pending(104)
        self.assertTrue(self._bank_txn(1)["counterpartyTransaction"].endswith(
            self.host.ids.external("synci", self.AID, "transaction/2")))
        self.assertEqual(self._bank_txn(2)["counterpartyAccount"], self._bank_acct_ref(101))
        # Another account than the linked one, and the link was wrong.
        pending(102)
        self.assertEqual(self._bank_txn(1)["counterpartyAccount"], self._bank_acct_ref(102))
        self.assertNotIn("counterpartyTransaction", self._bank_txn(1))
        self._assert_unlinked(2)

    def test_a_field_the_mirror_drops_is_cleared(self):
        self._txn(_monzo_txn(1, 101, "-5", "2026-05-01", "mastercard", "Acme", "ACME", mcc="5411"))
        bare = _monzo_txn(1, 101, "-5", "2026-05-01", "mastercard", None, "ACME")
        self._txn(bare)
        for prop in ("counterparty", "counterpartyName", "creditor", "merchantCategoryCode", "remittanceInfo"):
            self.assertNotIn(prop, self._bank_txn(1))

    def test_a_currency_the_engine_does_not_know_is_skipped(self):
        out = self._txn(dict(_monzo_txn(1, 101, "0.5", "2026-05-01", "trade", "Broker", "x"), currency="BTC"))
        self.assertIn("skipped", out)

    def _pay(self, tid, amount="-5", name="A Friend", booked=True, **party):
        raw = dict(_monzo_txn(tid, 101, amount, "2026-05-01", "other", name, "x"), booked=booked)
        raw.pop("creditor")
        raw["creditor" if amount.startswith("-") else "debtor"] = dict(party, name=name)
        self._txn(raw)
        return self._bank_txn(tid)["counterparty"]

    def _parties(self):
        return {ADAPTSYNCI["BANK_CP"] + "/" + r["id"]: r["properties"]
                for r in self.host.records.rows_by_kind[ADAPTSYNCI["BANK_CP"]] if not r.get("deletedAt")}

    def test_an_account_number_tells_two_people_of_one_name_apart(self):
        first = self._pay(1, iban="GB00TEST00000000000001")
        self.assertNotEqual(first, self._pay(2, iban="GB00TEST00000000000002"))
        self.assertEqual(first, self._pay(3, "5", "a  friend", iban="GB00 TEST 0000 0000 0000 01"))
        # A masked number is no account's own, so the name speaks.
        named = self._pay(4)
        self.assertEqual(named, self._pay(5, bban="****00004321"))
        self.assertNotEqual(named, first)

    def test_two_payees_collecting_through_one_account_stay_two(self):
        shop = self._pay(1, name="Acme Shop", iban="GB00TEST00000000000001")
        cafe = self._pay(2, name="Corner Cafe", iban="GB00TEST00000000000001")
        self.assertNotEqual(shop, cafe)
        self.assertEqual({p["name"] for p in self._parties().values()}, {"Acme Shop", "Corner Cafe"})

    def test_a_payment_follows_the_merge_the_owner_made(self):
        kept = self._pay(1, iban="GB00TEST00000000000001")
        lost = self._pay(2)
        real = self.host.records.get
        self.host.records.get = lambda kind, rid: real(kind, (kept if lost.endswith("/" + rid) else rid).rsplit("/", 1)[-1])
        self.assertEqual(self._pay(3), kept)

    def test_a_payment_booked_with_an_account_number_leaves_no_second_party(self):
        for new_id in (False, True):
            with self.subTest(new_id=new_id):
                self.setUp()
                named = self._pay(1, booked=False)
                numbered = self._pay(2 if new_id else 1, iban="GB00TEST00000000000001")
                self.assertNotEqual(named, numbered)
                if new_id:
                    self.assertEqual(set(self._parties()), {named, numbered})
                    self._delete_txn(1)
                self.assertEqual(set(self._parties()), {numbered})

    def test_a_party_something_else_uses_stays(self):
        named = self._pay(1, booked=False)
        self._pay(2)
        numbered = self._pay(1, iban="GB00TEST00000000000001")
        self.assertEqual(set(self._parties()), {named, numbered})
        # A booked payment's party is history, so a new name leaves it.
        renamed = self._pay(2, name="B Friend")
        self.assertEqual(set(self._parties()), {named, numbered, renamed})

    def test_a_party_the_same_delivery_names_again_stays(self):
        def pay(tid, fa, amount, name, booked=True):
            return dict(_monzo_txn(tid, fa, amount, "2026-05-01", "p2p_payment", name, "x"), booked=booked)

        self._txn(pay(1, 101, "-60", "A Friend", booked=False))
        self._txn(pay(2, 101, "-60", "B Friend"))
        # The mirror holds this one already, and its own delivery is yet to come.
        late = pay(3, 104, "60", "A Friend")
        self.host.effects.put(SYNCI_API.TXN_KIND, SYNCISYNC["_row_id"](self.host, self.AID, "transaction", 3),
                              SYNCISYNC["_map_transaction"](self.host, self.AID, late))
        self._txn(pay(4, 102, "60", "C Friend"))
        # A read answers what was committed, and the payment of A's this delivery
        # writes is not.
        staged, real = self.host.ids.external("synci", self.AID, "transaction/3"), self.host.records.list

        def committed(kinds, **query):
            page = real(kinds, **query)
            return dict(page, records=[r for r in page["records"] if (r["kind"], r["id"]) != (ADAPTSYNCI["BANK_TXN"], staged)])

        self.host.records.list = committed
        self._delete_txn(1)
        self.assertIn(self._bank_txn(3)["counterparty"], self._parties())

    def test_a_party_the_owner_edited_stays_and_hands_its_name_on(self):
        named = self._pay(1, booked=False)
        edit = {"name": "Alex", "contact": "substrate.reamde.dev/core/contact/alex"}
        self.host.effects.patch(ADAPTSYNCI["BANK_CP"], named.rsplit("/", 1)[-1], properties=edit, by="person")
        numbered = self._pay(1, iban="GB00TEST00000000000001")
        self.assertEqual({k: self._parties()[numbered][k] for k in edit}, edit)
        self.assertIn(named, self._parties())
        # One that stood already keeps the name it has.
        self.host.effects.patch(ADAPTSYNCI["BANK_CP"], numbered.rsplit("/", 1)[-1], properties={"name": "Al"}, by="person")
        self._pay(2, booked=False)
        self._pay(2, iban="GB00TEST00000000000001")
        self.assertEqual(self._parties()[numbered]["name"], "Al")

    def test_two_connections_that_name_one_bank_twice_do_not_take_turns(self):
        def connect(cid, institution, aspsp):
            raw = {"id": cid, "institution": {"id": institution, "name": "Example Bank", "bic": "EXMPGB2L", "external_id": aspsp}}
            self._adapt(SYNCI_API.CONNECTION_KIND, "connection", raw, SYNCISYNC["_map_connection"](self.AID, raw))
            inst = self.host.records.get(ADAPTSYNCI["BANK_INST"], "bic-exmpgb2l")["properties"]
            return {i["system"]: i["value"] for i in inst["identifiers"]}

        self.assertEqual(connect(1, 7, None), {"synci:institution": "7"})
        both = {"synci:institution": "7", "synci:aspsp": "EXAMPLE_B"}
        self.assertEqual(connect(2, 8, "EXAMPLE_B"), both)
        self.assertEqual(connect(2, 8, "EXAMPLE_B"), both)
        self.assertEqual(connect(1, 9, None), dict(both, **{"synci:institution": "9"}))

    def test_what_the_owner_typed_stays_where_synci_has_nothing(self):
        def connect(**inst):
            raw = {"id": 1, "institution": dict({"id": 7, "name": "Example Bank", "bic": "EXMPGB2L"}, **inst)}
            self._adapt(SYNCI_API.CONNECTION_KIND, "connection", raw, SYNCISYNC["_map_connection"](self.AID, raw))
            return self.host.records.get(ADAPTSYNCI["BANK_INST"], "bic-exmpgb2l")["properties"]

        def account(**change):
            raw = dict(_sample_fixtures()[1], **change)
            self._adapt(SYNCI_API.FIN_ACCOUNT_KIND, "financialaccount", raw,
                        SYNCISYNC["_map_fin_account"](self.host, self.AID, raw))
            return self.host.records.get(ADAPTSYNCI["BANK_ACCT"], self._bank_acct_ref(101).rsplit("/", 1)[-1])

        connect()
        self.host.effects.patch(ADAPTSYNCI["BANK_INST"], "bic-exmpgb2l", properties={"country": "GB"}, by="person")
        self.assertEqual(connect(logo="https://cdn.example.test/logo.png")["country"], "GB")
        self.assertNotIn("logoUrl", connect())
        self.assertEqual(connect(country="IE")["country"], "IE")
        self.assertNotIn("country", connect())

        gone = {"product_name": None, "details": None}
        self.assertNotIn("details", account(**gone)["properties"])
        self.host.effects.patch(ADAPTSYNCI["BANK_ACCT"], self._bank_acct_ref(101).rsplit("/", 1)[-1],
                                properties={"details": "Bills"}, by="person")
        held = account(**gone)["properties"]
        self.assertEqual(held["details"], "Bills")
        self.assertNotIn("productName", held)

    def test_an_institution_two_connections_share_is_not_rewritten_in_turn(self):
        def connect(cid, name, logo=None):
            raw = {"id": cid, "institution": {"id": 7, "name": name, "bic": "EXMPGB2L", "logo": logo}}
            self._adapt(SYNCI_API.CONNECTION_KIND, "connection", raw, SYNCISYNC["_map_connection"](self.AID, raw))
            return self.host.records.get(ADAPTSYNCI["BANK_INST"], "bic-exmpgb2l")["properties"]

        connect(1, "Example Bank")
        inst = connect(2, "EXAMPLE BANK PLC", "https://cdn.example.test/logo.png")
        self.assertEqual((inst["name"], inst["logoUrl"]), ("Example Bank", "https://cdn.example.test/logo.png"))
        self.assertTrue(inst["origin"].endswith(SYNCISYNC["_row_id"](self.host, self.AID, "connection", 1)))
        self.assertNotIn("revision", inst)
        self.assertEqual(connect(1, "Example Bank UK")["name"], "Example Bank UK")
        # The connection it was built from went, so the other takes it over.
        self.host.effects.delete(SYNCI_API.CONNECTION_KIND, SYNCISYNC["_row_id"](self.host, self.AID, "connection", 1))
        self.assertEqual(connect(2, "Example Bank Two")["name"], "Example Bank Two")

    def test_an_account_synci_stopped_reading_says_so(self):
        _conn, acct1, _a, _b, _t1, _t2 = _sample_fixtures()

        def adapt(**change):
            raw = dict(acct1, **change)
            props = SYNCISYNC["_map_fin_account"](self.host, self.AID, raw)
            self._adapt(SYNCI_API.FIN_ACCOUNT_KIND, "financialaccount", raw, props)
            return self.host.records.get(ADAPTSYNCI["BANK_ACCT"], self._bank_acct_ref(101).rsplit("/", 1)[-1])["properties"]

        self.assertIs(adapt()["synced"], True)
        for change in ({"enabled": False}, {"live": False}, {"left_out_of_consent": True}):
            self.assertIs(adapt(**change)["synced"], False)
        self.assertNotIn("maskedpan", [i["scheme"] for i in adapt()["identifiers"]])
        self.assertIn("maskedpan", [i["scheme"] for i in adapt(cash_account_type="CARD")["identifiers"]])


if __name__ == "__main__":
    unittest.main(verbosity=2)
