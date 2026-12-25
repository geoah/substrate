"""Cross-provider origin pinning and urllib handler hardening regression tests.

bodyunit_test.go writes the shipped modules and function bodies across all
network-calling providers into SUBSTRATE_BODIES_DIR and runs this suite under
`python3 -I`. No case opens a socket.
"""

import importlib.util
import os
import socket
import sys
import types
import unittest
import urllib.error
import urllib.parse
from unittest.mock import patch


def _stub_requests():
    exceptions = types.ModuleType("requests.exceptions")

    class RequestException(OSError):
        pass

    class ConnectionError(RequestException):  # noqa: A001
        pass

    class Timeout(RequestException):
        pass

    class ConnectTimeout(ConnectionError, Timeout):
        pass

    class ReadTimeout(Timeout):
        pass

    class SSLError(ConnectionError):
        pass

    class ProxyError(ConnectionError):
        pass

    class HTTPError(RequestException):
        def __init__(self, *a, response=None, **k):
            super().__init__(*a, **k)
            self.response = response

    for cls in (RequestException, ConnectionError, Timeout, ConnectTimeout,
                ReadTimeout, SSLError, ProxyError, HTTPError):
        setattr(exceptions, cls.__name__, cls)

    compat = types.ModuleType("requests.compat")
    compat.urljoin = urllib.parse.urljoin

    class _Session:
        def __init__(self):
            self.cookies = types.SimpleNamespace(set_policy=lambda *_a, **_k: None)

        def get(self, *_a, **_k):
            raise AssertionError("unit test must not call requests")

        def post(self, *_a, **_k):
            raise AssertionError("unit test must not call requests")

        def request(self, *_a, **_k):
            raise AssertionError("unit test must not call requests")

    module = types.ModuleType("requests")
    module.exceptions = exceptions
    module.compat = compat
    module.HTTPError = HTTPError
    module.RequestException = RequestException
    module.Session = _Session
    module.get = _Session().get
    module.post = _Session().post
    module.request = _Session().request
    sys.modules["requests"] = module
    sys.modules["requests.exceptions"] = exceptions
    sys.modules["requests.compat"] = compat


_stub_requests()
BODIES_DIR = os.environ["SUBSTRATE_BODIES_DIR"]
if BODIES_DIR not in sys.path:
    sys.path.insert(0, BODIES_DIR)


def _load_module(name):
    path = os.path.join(BODIES_DIR, name + ".py")
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    sys.modules[name] = mod
    spec.loader.exec_module(mod)
    return mod


def _load_body(name):
    path = os.path.join(BODIES_DIR, name + ".py")
    with open(path, encoding="utf-8") as f:
        source = f.read()
    ns = {"__name__": name}
    exec(compile(source, path, "exec"), ns)
    return ns


GOOGLE_API = _load_module("google_api")
WHOOP_MIRROR = _load_module("whoop_mirror")
FIRECRAWL_API = _load_module("firecrawl_api")
SYNCI_API = _load_module("synci_api")
BEEPER_API = _load_module("beeper_api")
HOMESYNC = _load_module("homesync")
_load_module("hue_api")
# Where each smart home provider goes when its connection names no address.
SMART_HOME = {
    "hue_cloud": "https://api.meethue.com",
    "switchbot_api": "https://api.switch-bot.com",
    "aqara_api": "https://open-ger.aqara.com",
}

BODIES = {
    name: _load_body(name)
    for name in (
        "messagessync",
        "synccontacts",
        "syncgmail",
        "synccalendar",
        "syncdrive",
        "githubsync",
        "submitreview",
        "githubfetchurl",
        "linearsync",
        "linearfetchurl",
        "notionsync",
        "slacksync",
        "postmessage",
        "readmessages",
        "slackevents",
    )
}


class ProviderOriginPinningTest(unittest.TestCase):
    LOCAL_FILE = os.path.abspath(__file__)

    def bad_urls(self):
        return (
            "file://localhost" + self.LOCAL_FILE,
            "file://127.0.0.1" + self.LOCAL_FILE,
            "file://" + self.LOCAL_FILE,
            "ftp://localhost/x",
            "data:text/plain,hi",
            "http://user:pass@127.0.0.1:8080",
            "https://evil.example.com/x",
        )

    def assert_opener_refuses_non_http(self, opener):
        for bad in (
            "file://localhost" + self.LOCAL_FILE,
            "file://" + self.LOCAL_FILE,
            "ftp://localhost/x",
            "data:text/plain,hi",
        ):
            with self.subTest(opener_url=bad), self.assertRaises(urllib.error.URLError):
                opener.open(bad)

    def test_bool_pinned_helpers(self):
        cases = (
            (BODIES["linearsync"]["_pinned"], "https://api.linear.app/graphql"),
            (BODIES["linearfetchurl"]["_pinned"], "https://api.linear.app/graphql"),
            (BODIES["slacksync"]["_pinned"], "https://slack.com/api/auth.test"),
            (BODIES["postmessage"]["_pinned"], "https://slack.com/api/chat.postMessage"),
            (BODIES["readmessages"]["_pinned"], "https://slack.com/api/conversations.history"),
            (BODIES["slackevents"]["_pinned"], "https://slack.com/api/users.info"),
        )
        for fn, prod_url in cases:
            self.assertTrue(fn(prod_url), prod_url)
            self.assertTrue(fn("http://127.0.0.1:8080/x"), prod_url)
            for bad in self.bad_urls():
                with self.subTest(fn=prod_url, bad=bad):
                    self.assertFalse(fn(bad), bad)

    def test_raising_origin_helpers(self):
        cases = (
            (BODIES["githubsync"]["_check_origin"], "https://api.github.com/user",
             BODIES["githubsync"]["_Said"]),
            (BODIES["submitreview"]["_check_origin"], "https://api.github.com/repos/a/b/pulls/1/reviews",
             RuntimeError),
            (BODIES["githubfetchurl"]["_check_origin"], "https://api.github.com/repos/a/b",
             RuntimeError),
            (BODIES["notionsync"]["_check_origin"], "https://api.notion.com/v1/search",
             BODIES["notionsync"]["_Refusal"]),
            (WHOOP_MIRROR.check_origin, "https://api.prod.whoop.com/developer/v2/cycle",
             RuntimeError),
        )
        for fn, prod_url, exc_cls in cases:
            fn(prod_url)
            fn("http://127.0.0.1:8080/x")
            for bad in self.bad_urls():
                with self.subTest(fn=prod_url, bad=bad), self.assertRaises(exc_cls):
                    fn(bad)

        self.assertEqual(FIRECRAWL_API.origin({"apiKey": "k", "baseUrl": "http://127.0.0.1:8080"}), "http://127.0.0.1:8080")
        for bad in self.bad_urls():
            with self.subTest(provider="firecrawl", bad=bad), self.assertRaises(ValueError):
                FIRECRAWL_API.origin({"apiKey": "k", "baseUrl": bad})

        self.assertEqual(SYNCI_API.resolve_base({"apiBase": "http://127.0.0.1:8080"}), "http://127.0.0.1:8080")
        for bad in self.bad_urls():
            with self.subTest(provider="synci", bad=bad), self.assertRaises(ValueError):
                SYNCI_API.resolve_base({"apiBase": bad})

    def test_google_api_and_sync_bodies(self):
        for bad in self.bad_urls():
            with self.subTest(google="api", bad=bad):
                with self.assertRaises(RuntimeError):
                    GOOGLE_API.api_base(
                        {"config": {"inputs": {"client": {"properties": {"apiBase": bad}}}}},
                        GOOGLE_API.GOOGLE_API)
                self.assertFalse(GOOGLE_API._pinned(bad, GOOGLE_API.GOOGLE_API))
                if not bad.startswith("https://evil.example.com"):
                    self.assertFalse(GOOGLE_API._pinned(bad, bad))
        self.assert_opener_refuses_non_http(GOOGLE_API._OPENER)

        for stream in ("synccontacts", "syncgmail", "synccalendar", "syncdrive"):
            body = BODIES[stream]
            for bad in self.bad_urls() + ("http://0.0.0.0:8080",):
                with self.subTest(stream=stream, bad=bad):
                    with self.assertRaises(RuntimeError):
                        body["_api_base"]({"inputs": {"client": {"properties": {"apiBase": bad}}}})
                    self.assertFalse(body["_pinned"](bad, "http://127.0.0.1:8080"), bad)
            for bad in self.bad_urls():
                if not bad.startswith("https://evil.example.com"):
                    self.assertFalse(body["_pinned"](bad, bad), bad)
            self.assert_opener_refuses_non_http(body["_OPENER"])

    def test_smart_home_connections(self):
        account = {"token": "t", "properties": {"applicationKey": "k"}}
        for name, prod_url in SMART_HOME.items():
            # Hue's cloud passes a request on to the bridge under this.
            module, below = _load_module(name), "/route" if name == "hue_cloud" else ""

            def base(api_base, name=name, module=module):
                conf = {"properties": {
                    "token": "t", "secret": "s", "appId": "a", "keyId": "k", "appKey": "s", "apiBase": api_base}}
                given = {"config": {"inputs": {"client": conf, "connector": conf}}}
                return module.connect(*((given,) if name == "switchbot_api" else (given, account)))["base"]

            self.assertEqual(base(None), prod_url + below)
            self.assertEqual(base(prod_url), prod_url + below)
            self.assertEqual(base("http://127.0.0.1:8080"), "http://127.0.0.1:8080" + below)
            for bad in self.bad_urls() + (prod_url + "/x", prod_url.replace("https", "http"), prod_url + ":8443"):
                with self.subTest(provider=name, bad=bad), self.assertRaises(HOMESYNC.Refused):
                    base(bad)

    def test_what_is_in_the_home(self):
        """The address an owner types is the only thing that says where a bridge or a console
        in their home is, and its key goes to no address outside a private network."""
        for typed, want in (
            ("192.168.1.20", "https://192.168.1.20"), (" https://10.0.0.5/setup ", "https://10.0.0.5"),
            ("http://172.16.4.4:8443", "https://172.16.4.4:8443"), ("fd00::7", "https://[fd00::7]"),
            ("[fd00::7]:8443", "https://[fd00::7]:8443"), ("http://127.0.0.1:8080", "http://127.0.0.1:8080"),
        ):
            with self.subTest(typed=typed):
                self.assertEqual(HOMESYNC.local_base(typed, "The Hue Bridge"), want)
        for bad in (
            None, "", "bridge.local", "8.8.8.8", "169.254.169.254", "0.0.0.0", "::ffff:8.8.8.8", "::ffff:192.168.1.20", "fe80::1",
            "2001:db8::1", "https://evil.example.com", "192.168.1.20@evil.example.com", "user:pass@192.168.1.20",
            "192.168.1.20:99999", "192.168.1.20:0", "3232235796", "ftp://192.168.1.20", "file://" + self.LOCAL_FILE,
        ):
            with self.subTest(bad=bad), self.assertRaisesRegex(HOMESYNC.Refused, "Type the IP address of the Hue Bridge"):
                HOMESYNC.local_base(bad, "The Hue Bridge")

    def test_all_urllib_openers_refuse_non_http_schemes(self):
        self.assert_opener_refuses_non_http(FIRECRAWL_API._OPENER)
        self.assert_opener_refuses_non_http(SYNCI_API._OPENER)
        self.assert_opener_refuses_non_http(BEEPER_API._OPENER)
        self.assert_opener_refuses_non_http(HOMESYNC._OPENER)
        for name in (
            "submitreview",
            "githubfetchurl",
            "linearfetchurl",
            "postmessage",
            "readmessages",
        ):
            with self.subTest(body=name):
                self.assert_opener_refuses_non_http(BODIES[name]["_build_opener"]())

    def test_beeper_private_in_both_the_sync_and_the_writes(self):
        def fake_gai(_host, _port, *_a, **_k):
            return [(socket.AF_INET, socket.SOCK_STREAM, 0, "", ("100.64.0.42", 0))]

        def bad_gai(_host, _port, *_a, **_k):
            return [(socket.AF_INET, socket.SOCK_STREAM, 0, "", ("198.51.100.1", 0))]

        for name, priv in (("messagessync", BODIES["messagessync"]["_private"]),
                           ("beeper_api", BEEPER_API.private)):
            with self.subTest(body=name):
                self.assertTrue(priv("http://localhost:23373"))
                self.assertTrue(priv("http://100.100.100.100:23373"))
                self.assertTrue(priv("http://[fd7a:115c:a1e0::1]:23373"))
                for bad in (
                    "http://169.254.169.254/latest/meta-data/",
                    "http://[::ffff:169.254.169.254]/",
                    "http://[fe80::1]:23373",
                    "http://0.0.0.0:23373",
                    "http://[::]:23373",
                    "http://224.0.0.1:23373",
                    "http://240.0.0.1:23373",
                    "http://8.8.8.8:23373",
                    "file://localhost" + self.LOCAL_FILE,
                    "http://user:pass@localhost:23373",
                ):
                    self.assertFalse(priv(bad), bad)
                with patch("socket.getaddrinfo", fake_gai):
                    self.assertTrue(priv("https://mac.tail1234.ts.net:23373"))
                with patch("socket.getaddrinfo", bad_gai):
                    self.assertFalse(priv("https://funnel.tail1234.ts.net:23373"))


if __name__ == "__main__":
    unittest.main(verbosity=2)
