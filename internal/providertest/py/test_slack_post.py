"""The slack postmessage body: the post first, the permalink after.

bodyunit_test.go writes the `postmessage` function body of
kinds/providers.substrate.reamde.dev/slack/bundle.yaml into the directory
named by SUBSTRATE_BODIES_DIR and runs this file with `-I`. The body's top
level is exec'd into its own namespace, exactly the code the runner
registers, so a case calls the shipped `main` and not a copy of it.

The cases run with no internet socket (bodyunit_test.go), so the opener the
body builds is replaced by one that answers as Slack would and says when it
was asked, and the host is one that says when its record was read and with
what. What is held here is what no test against a real engine can see: the
order of the two, the bound the read carries, and what an unanswered read
costs.
"""

import json
import os
import time
import unittest
import urllib.error
import urllib.request

TEAM_KIND = "providers.substrate.reamde.dev/slack/team"
TS = "1700000060.000200"
LINK = "https://example.slack.com/archives/C1/p1700000060000200"
# The function's own `timeout:` in the bundle, in seconds.
FUNCTION_SECONDS = 30


def _load():
    path = os.path.join(os.environ["SUBSTRATE_BODIES_DIR"], "postmessage.py")
    with open(path, encoding="utf-8") as f:
        source = f.read()
    namespace = {"__name__": "postmessage"}
    exec(compile(source, path, "exec"), namespace)
    return namespace


BODY = _load()

CONFIG = {
    "accounts": [{"id": "acct", "properties": {"enabledMessages": True,
                                               "team": TEAM_KIND + "/t1"}}],
    "inputs": {"connector": {"properties": {"userToken": "xoxp-unit",
                                            "apiBase": "http://127.0.0.1:9"}}},
}


class _Answer:
    def __init__(self, body):
        self._raw = json.dumps(body).encode("utf-8")

    def __enter__(self):
        return self

    def __exit__(self, *_exc):
        return False

    def read(self):
        return self._raw


class _Records:
    def __init__(self, events, row, error):
        self._events, self._row, self._error = events, row, error

    def get(self, kind, id, **bound):
        self._events.append(("read", kind, id, bound))
        if self._error is not None:
            raise self._error
        return self._row


class _Host:
    def __init__(self, events, row=None, error=None):
        self.records = _Records(events, row, error)
        self.logged = []

    def log(self, msg):
        self.logged.append(str(msg))


def _post(host, events, answer=None):
    """One call of the body's main, its opener answering as Slack does."""
    answer = answer or {"ok": True, "channel": "C1", "ts": TS,
                        "message": {"type": "message", "ts": TS}}

    class Opener:
        def open(self, req, timeout=None):
            events.append(("post", req.full_url, timeout))
            return _Answer(answer)

    was = urllib.request.build_opener
    urllib.request.build_opener = lambda *_handlers: Opener()
    try:
        return BODY["main"]({"args": {"channel": "C1", "text": "On it."},
                             "config": CONFIG}, host)["output"]
    finally:
        urllib.request.build_opener = was


WORKSPACE = {"properties": {"url": "https://example.slack.com/"}}


class PostFirst(unittest.TestCase):
    def test_the_post_goes_out_before_the_workspace_is_read(self):
        events = []
        out = _post(_Host(events, row=WORKSPACE), events)
        self.assertEqual([e[0] for e in events], ["post", "read"])
        self.assertEqual(events[0][1], "http://127.0.0.1:9/api/chat.postMessage")
        self.assertEqual(events[1][1:3], (TEAM_KIND, "t1"))
        self.assertEqual(out, {"channel": "C1", "ts": TS, "permalink": LINK})

    def test_the_read_carries_a_bound_that_leaves_the_answer_time(self):
        events = []
        _post(_Host(events, row=WORKSPACE), events)
        bound = events[1][3].get("timeout")
        self.assertIsInstance(bound, (int, float))
        self.assertGreater(bound, 0)
        # The post's own bound, then the read's, end inside the function's
        # time, and so does a read asked for at the last moment it may be.
        self.assertLess(events[0][2] + bound, FUNCTION_SECONDS)
        self.assertLess(BODY["LINK_BY"] + bound, FUNCTION_SECONDS)

    def test_a_read_that_is_not_answered_in_time_costs_only_the_link(self):
        for error in (RuntimeError("get: %s/t1 was not read within 2s" % TEAM_KIND),
                      Exception("read outside the reads allowlist"),
                      KeyError("properties")):
            events = []
            host = _Host(events, error=error)
            out = _post(host, events)
            self.assertEqual(out, {"channel": "C1", "ts": TS})
            self.assertEqual([e[0] for e in events], ["post", "read"])
            self.assertEqual(len(host.logged), 1, host.logged)
            self.assertIn("the answer carries no permalink", host.logged[0])

    def test_a_workspace_not_mirrored_yet_answers_no_link(self):
        events = []
        out = _post(_Host(events, row=None), events)
        self.assertEqual(out, {"channel": "C1", "ts": TS})

    def test_no_read_is_asked_for_once_the_post_took_most_of_the_time(self):
        events = []
        host = _Host(events, row=WORKSPACE)
        # The post starts at 100 and Slack's answer is in hand at 126, past
        # LINK_BY of the function's thirty seconds.
        clock = iter([100.0])
        was = time.monotonic
        time.monotonic = lambda: next(clock, 100.0 + BODY["LINK_BY"] + 1)
        try:
            out = _post(host, events)
        finally:
            time.monotonic = was
        self.assertEqual(out, {"channel": "C1", "ts": TS})
        self.assertEqual([e[0] for e in events], ["post"])
        self.assertEqual(len(host.logged), 1, host.logged)

    def test_a_post_slack_refuses_reads_nothing(self):
        events = []
        with self.assertRaises(RuntimeError) as refused:
            _post(_Host(events, row=WORKSPACE), events,
                  answer={"ok": False, "error": "not_in_channel"})
        self.assertIn("not_in_channel", str(refused.exception))
        self.assertEqual([e[0] for e in events], ["post"])

    def test_non_http_schemes_refused(self):
        local_file = os.path.abspath(__file__)
        self.assertFalse(BODY["_pinned"]("file://localhost" + local_file))
        self.assertFalse(BODY["_pinned"]("ftp://localhost/x"))
        opener = BODY["_build_opener"]()
        for bad in ("file://localhost" + local_file, "ftp://localhost/x", "data:text/plain,hi"):
            with self.subTest(bad=bad), self.assertRaises(urllib.error.URLError):
                opener.open(bad)


if __name__ == "__main__":
    unittest.main()
