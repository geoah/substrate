"""The beeper sendmessage body: one POST, then what became of the message.

bodyunit_test.go writes the `messagessync` and `sendmessage` function bodies of
kinds/providers.substrate.reamde.dev/beeper/bundle.yaml into the directory
named by SUBSTRATE_BODIES_DIR and runs this file with `-I`. The send body's top
level is exec'd into its own namespace, so a case calls the shipped `main`.

The opener the body builds is replaced by one that answers as Beeper Desktop
would, and its clock by one that only `sleep` and a slow read move.
"""

import ast
import http.client
import io
import json
import os
import unittest
import urllib.error
import urllib.request

BASE = "http://127.0.0.1:9"
CHAT = "!room:beeper.local"
PENDING = "pending-1"
SEND_URL = BASE + "/v1/chats/%21room%3Abeeper.local/messages"
READ_URL = SEND_URL + "/" + PENDING
# The function's own `timeout:` in the bundle, in seconds.
FUNCTION_SECONDS = 60


def _source(name):
    path = os.path.join(os.environ["SUBSTRATE_BODIES_DIR"], name + ".py")
    with open(path, encoding="utf-8") as f:
        return f.read()


def _load():
    namespace = {"__name__": "sendmessage"}
    exec(compile(_source("sendmessage"), "sendmessage.py", "exec"), namespace)
    return namespace


class Clock:
    def __init__(self):
        self.now = 1000.0

    def monotonic(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds


class Answer(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *_exc):
        return False


def message(status=None, mid=PENDING, **send):
    m = {"id": mid, "chatID": CHAT}
    if status:
        m["sendStatus"] = dict(send, status=status)
    return m


def refusal(code):
    return urllib.error.HTTPError(READ_URL, code, "no", {}, io.BytesIO(b"{}"))


class Desktop:
    """Answers the POST, then each read with the next of `reads`, the last
    one repeating."""

    def __init__(self, clock, reads, slow=0, post=None):
        self.clock, self.reads, self.slow = clock, list(reads), slow
        self.post = post
        self.requests = []
        self.timeouts = []

    def open(self, req, timeout=None):
        self.requests.append(req)
        self.timeouts.append((req.get_method(), timeout))
        if req.get_method() == "POST":
            if isinstance(self.post, BaseException):
                raise self.post
            return Answer(self.post or json.dumps(
                {"chatID": CHAT, "pendingMessageID": PENDING}).encode())
        if self.slow:
            self.clock.sleep(min(self.slow, timeout))
            raise TimeoutError("timed out")
        got = self.reads.pop(0) if len(self.reads) > 1 else self.reads[0]
        if isinstance(got, BaseException):
            raise got
        raw = got if isinstance(got, bytes) else json.dumps(got).encode()
        return Answer(raw)


class SendReportsWhatBecameOfTheMessage(unittest.TestCase):
    def send(self, *reads, slow=0, post=None):
        body = _load()
        clock = Clock()
        desktop = self.desktop = Desktop(clock, reads or [message()], slow, post)
        body["time"] = clock
        body["_build_opener"] = lambda: desktop
        out = body["main"]({
            "args": {"chat": CHAT, "text": "On my way."},
            "config": {"inputs": {"connector": {"properties": {
                "accessToken": "unit-token", "apiBase": BASE}}}},
        }, None)["output"]
        methods = [r.get_method() for r in desktop.requests]
        self.assertEqual(methods.count("POST"), 1, methods)
        self.assertEqual(desktop.timeouts[0], ("POST", 20))
        for method, timeout in desktop.timeouts[1:]:
            self.assertEqual(method, "GET")
            self.assertGreater(timeout, 0)
            self.assertLessEqual(timeout, 5)
        for r in desktop.requests:
            self.assertIn(r.full_url, (SEND_URL, READ_URL))
            self.assertEqual(r.get_header("Authorization"), "Bearer unit-token")
        self.assertEqual((out["chat"], out["pendingMessageId"]), (CHAT, PENDING))
        self.elapsed = clock.now - 1000.0
        self.reads = len(methods) - 1
        return out

    def assert_pending(self, out):
        self.assertEqual(out["status"], "pending")
        self.assertIn("may still arrive", out["detail"])
        self.assertNotIn("messageId", out)

    def test_delivered_at_once(self):
        out = self.send(message("SUCCESS", "$final", deliveredToUsers=["@a:x"]))
        self.assertEqual(out["status"], "delivered")
        self.assertEqual(out["messageId"], "$final")
        self.assertNotIn("detail", out)
        self.assertEqual(self.reads, 1)
        self.assertLess(self.elapsed, 1)

    def test_sent_then_delivered(self):
        out = self.send(message("PENDING"), message("SUCCESS", "$final"),
                        message("SUCCESS", "$final", deliveredToUsers=["@a:x"]))
        self.assertEqual(out["status"], "delivered")
        self.assertEqual(self.reads, 3)

    def test_sent_with_no_delivery_report_stops_early(self):
        out = self.send(message("SUCCESS", "$final", deliveredToUsers=[]))
        self.assertEqual(out["status"], "sent")
        self.assertEqual(out["messageId"], "$final")
        self.assertLess(self.elapsed, 8)

    def test_the_pending_id_is_not_a_network_id(self):
        out = self.send(message("SUCCESS"))
        self.assertEqual(out["status"], "sent")
        self.assertNotIn("messageId", out)

    def test_a_late_success_keeps_the_whole_window_bound(self):
        out = self.send(*[message("PENDING")] * 7, message("SUCCESS", "$final"))
        self.assertEqual(out["status"], "sent")
        self.assertLessEqual(self.elapsed, 20)

    def test_failed_with_a_reason(self):
        out = self.send(message("FAIL_PERMANENT", reason="blocked",
                                message="The recipient cannot be reached.",
                                internalError="adapter trace"))
        self.assertEqual(out["status"], "failed")
        self.assertEqual(out["detail"], "The recipient cannot be reached.")
        self.assertNotIn("messageId", out)
        self.assertEqual(self.reads, 1)

    def test_a_retriable_failure_is_read_to_the_end_of_the_wait(self):
        out = self.send(message("PENDING"),
                        message("FAIL_RETRIABLE", reason="no_connection"))
        self.assertEqual(out["status"], "failed")
        self.assertIn("no_connection", out["detail"])
        self.assertIn("check the chat before", out["detail"])
        self.assertGreater(self.elapsed, 15)

    def test_a_retriable_failure_that_goes_through_is_delivered(self):
        out = self.send(message("FAIL_RETRIABLE", reason="no_connection"),
                        message("SUCCESS", "$final", deliveredToUsers=["@a:x"]))
        self.assertEqual(out["status"], "delivered")
        self.assertNotIn("detail", out)

    def test_an_unreadable_answer_to_the_send_says_it_may_have_gone_out(self):
        for post in (b"not json", b"\xff\xfe", b"[1]", b"{}",
                     ConnectionResetError(), http.client.IncompleteRead(b"{")):
            with self.subTest(post=post):
                with self.assertRaises(RuntimeError) as raised:
                    self.send(post=post)
                self.assertIn("Check the chat before sending it again",
                              str(raised.exception))
                self.assertEqual(len(self.desktop.requests), 1)

    def test_the_opener_follows_no_redirect(self):
        body = _load()
        opener = body["_build_opener"]()
        self.assertTrue(any(isinstance(h, body["_NoRedirect"])
                            for h in opener.handlers))

    def test_still_pending_at_the_end_of_the_wait(self):
        for read in (message("PENDING"), message(), message("SOMETHING_NEW")):
            with self.subTest(read=read):
                self.assert_pending(self.send(read))
                self.assertGreater(self.reads, 4)
                self.assertGreater(self.elapsed, 15)
                self.assertLessEqual(self.elapsed, 20)

    def test_a_read_back_that_errors(self):
        errors = (refusal(404), refusal(500), refusal(429), b"not json", b"[1]",
                  urllib.error.URLError("unreachable"), TimeoutError(),
                  ConnectionResetError())
        for error in errors:
            with self.subTest(error=error):
                self.assert_pending(self.send(error))
                self.assertLessEqual(self.elapsed, 20)

    def test_a_final_refusal_is_not_asked_again(self):
        for code in (302, 401, 403):
            with self.subTest(code=code):
                self.assert_pending(self.send(refusal(code)))
                self.assertEqual(self.reads, 1)

    def test_a_404_before_the_message_is_stored_is_asked_again(self):
        out = self.send(refusal(404),
                        message("SUCCESS", "$final", deliveredToUsers=["@a:x"]))
        self.assertEqual(out["status"], "delivered")

    def test_an_error_after_sent_keeps_sent(self):
        out = self.send(message("SUCCESS", "$final"), refusal(500))
        self.assertEqual(out["status"], "sent")
        self.assertEqual(out["messageId"], "$final")

    def test_reads_that_hang_stay_inside_the_functions_timeout(self):
        self.assert_pending(self.send(slow=30))
        # The POST's own 20 seconds come on top of the read-back.
        self.assertLess(self.elapsed + _load()["HTTP_TIMEOUT"], FUNCTION_SECONDS)

    def test_the_status_table_is_the_syncs(self):
        tables = []
        for name in ("messagessync", "sendmessage"):
            found = [ast.literal_eval(node.value)
                     for node in ast.walk(ast.parse(_source(name)))
                     if isinstance(node, ast.Assign)
                     and getattr(node.targets[0], "id", "") == "SEND_STATUS"]
            tables.append(found)
        self.assertEqual(len(tables[1]), 1)
        self.assertEqual(tables[0], tables[1])


if __name__ == "__main__":
    unittest.main(verbosity=2)
