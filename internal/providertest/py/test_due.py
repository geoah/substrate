"""Every provider's cadence check, against the hourly tick that runs it.

bodyunit_test.go writes each shipped body that defines `_due`, and the modules
those bodies import, into the directory named by SUBSTRATE_BODIES_DIR. A run
stamps its account when it FINISHES, so the next tick always comes a little
short of a whole period later: a check that waits for the whole period skips
every second tick, and "hourly" ran every two hours.
"""

import datetime as dt
import glob
import inspect
import os
import sys
import types
import unittest
from unittest.mock import MagicMock

DIR = os.environ["SUBSTRATE_BODIES_DIR"]
STAMPS = ("lastSyncedAt", "contactsLastSyncedAt", "gmailLastSyncedAt",
          "calendarLastSyncedAt", "driveLastSyncedAt")


class _Requests(types.ModuleType):
    """`requests`, which this interpreter need not have: a body names its
    exception classes at the top and `_due` calls nothing in it."""

    def __getattr__(self, name):
        if name.startswith("__"):
            raise AttributeError(name)
        return type(name, (OSError,), {})


sys.modules["requests"] = _Requests("requests")
sys.modules["requests.exceptions"] = _Requests("requests.exceptions")
sys.modules["requests"].exceptions = sys.modules["requests.exceptions"]
sys.modules["requests"].Session = MagicMock
sys.path.insert(0, os.path.join(DIR, "modules"))


def _bodies():
    for path in sorted(glob.glob(os.path.join(DIR, "*.py"))):
        name = os.path.basename(path)[:-3]
        with open(path, encoding="utf-8") as f:
            source = f.read()
        namespace = {"__name__": name}
        exec(compile(source, path, "exec"), namespace)
        yield name, namespace["_due"]


BODIES = dict(_bodies())


def _is_due(due, frequency, **ago):
    now = dt.datetime.now(dt.timezone.utc)
    stamp = (now - dt.timedelta(**ago)).isoformat()
    # `lastCompletedAt` is Synci's word for a first walk that ended.
    props = {name: stamp for name in STAMPS + ("lastCompletedAt",)}
    props["syncFrequency"] = frequency
    args = [now] if len(inspect.signature(due).parameters) == 2 else []
    return due(props, *args)


class TestDue(unittest.TestCase):
    def test_the_tick_an_hour_after_the_last_one_runs(self):
        for name, due in BODIES.items():
            with self.subTest(name):
                self.assertTrue(_is_due(due, "hourly", minutes=58))
                self.assertTrue(_is_due(due, "daily", hours=23, minutes=58))

    def test_an_earlier_tick_does_not(self):
        for name, due in BODIES.items():
            with self.subTest(name):
                self.assertFalse(_is_due(due, "hourly", minutes=45))
                self.assertFalse(_is_due(due, "daily", hours=23))

    def test_off_never_runs(self):
        for name, due in BODIES.items():
            with self.subTest(name):
                self.assertFalse(_is_due(due, "off", hours=48))


if __name__ == "__main__":
    unittest.main(verbosity=2)
