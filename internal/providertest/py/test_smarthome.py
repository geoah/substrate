"""The smart home's Python without a substrate: what the catalogue works out by
itself, what every provider does the same way, and each service's own words.

bodyunit_test.go writes the modules of the smarthome bundle and of its providers,
and the planautomations body, into SUBSTRATE_BODIES_DIR and runs this file under
`python3 -I`. No case opens a socket: `homesync._OPENER` is replaced where a request
would be sent. HomeKit's messages and Matter's are sealed by a library this interpreter need not
have, so TestHomekit and TestMatter alone, which run the functions themselves, seal any.
"""

import contextlib
import datetime
import io
import json
import os
import struct
import sys
import threading
import unittest
import urllib.error
import zoneinfo
from unittest.mock import Mock, call, patch

BODIES_DIR = os.environ["SUBSTRATE_BODIES_DIR"]
if BODIES_DIR not in sys.path:
    sys.path.insert(0, BODIES_DIR)

# hap_links and matter_links take these as they are imported.
sys.modules.update({name: Mock() for name in (
    "cryptography.exceptions", "cryptography.hazmat.primitives.ciphers.aead")})

import aqara_api  # noqa: E402
import colors  # noqa: E402
import hap_links  # noqa: E402
import homekit_api  # noqa: E402
import homesync  # noqa: E402
import hue_api  # noqa: E402
import hue_bridge  # noqa: E402
import hue_cloud  # noqa: E402
import matter_api  # noqa: E402
import matter_links  # noqa: E402
import smarthome  # noqa: E402
import switchbot_api  # noqa: E402
import unifi_protect  # noqa: E402

ACCOUNT = "providers.substrate.reamde.dev/hue/account"
LONDON, SYDNEY, TROMSO = (51.51, -0.13), (-33.87, 151.21), (69.65, 18.96)


def _load_body(name):
    path = os.path.join(BODIES_DIR, name + ".py")
    with open(path, encoding="utf-8") as f:
        source = f.read()
    ns = {"__name__": name}
    exec(compile(source, path, "exec"), ns)
    return ns


PLAN = _load_body("planautomations")


def moment(text):
    return datetime.datetime.fromisoformat(text + "+00:00")


def record(kind, rid, **properties):
    return {"kind": kind, "id": rid, "properties": properties, "updatedAt": "2026-04-01T00:00:00Z"}


def device(rid, name, room=None, **properties):
    if room:
        properties["room"] = {"ref": smarthome.ROOM + "/" + room}
    return record(smarthome.DEVICE, rid, name=name, **properties)


class Temporary(Exception):
    pass


class Host:
    """What a body is handed, as far as these cases reach."""

    Temporary = Temporary

    def __init__(self, *records):
        self.held = {homesync.path_of(rec): rec for rec in records}
        # `staged` is what is written and deleted in order, each by its id.
        self.wrote, self.gone, self.staged, self.log = {}, [], [], Mock()
        self.records = self.effects = self.ids = self.observed = self

    def get(self, kind, rid):
        return self.held.get("%s/%s" % (kind, rid))

    def list(self, kinds, where=None, first=None, after=None):
        compare = {"eq": lambda value, than: value == than, "in": lambda value, than: value in than,
                   "gt": lambda value, than: value is not None and value > than}

        def fits(rec):
            return all(
                compare[how](homesync.stored(rec["properties"].get(name)), than)
                for name, wanted in (where or {}).items() for how, than in wanted.items())
        return {"records": [rec for rec in self.held.values() if rec["kind"] in kinds and fits(rec)]}

    def put(self, kind, rid, properties):
        self.wrote["%s/%s" % (kind, rid)] = properties
        self.staged.append(rid)

    patch = put

    def delete(self, kind, rid):
        self.gone.append(rid)
        self.staged.append(rid)

    def external(self, *parts):
        return ":".join(parts)

    def instant(self, at):
        return at.strftime("%Y-%m-%dT%H:%M:%SZ")

    def parse_instant(self, text):
        return moment(text[:-1]) if text else None

    def quantity(self, value, unit):
        return None if value is None else {"value": str(value), "unit": unit}


class Answers:
    """An opener that gives each request the next of some answers, a status with a
    body or an error, and keeps what was asked."""

    def __init__(self, *answers):
        self.answers, self.asked = list(answers), []

    def open(self, req, timeout=None):
        self.asked.append(req)
        answer = self.answers.pop(0)
        if isinstance(answer, Exception):
            raise answer
        status, body = answer
        raw = io.BytesIO(body if isinstance(body, bytes) else json.dumps(body).encode("utf-8"))
        said = urllib.error.HTTPError(req.full_url, status, "", {}, raw)
        if status >= 400:
            raise said
        return said


@contextlib.contextmanager
def answering(*answers):
    opener = Answers(*answers)
    with patch.object(homesync, "_OPENER", opener), patch.object(homesync.time, "sleep"):
        yield opener


# ---- the catalogue: when, which and how -----------------------------------------


class WhenItRuns(unittest.TestCase):
    def test_the_sun_is_where_the_almanac_has_it(self):
        for place, day, rising, want in (
            (LONDON, "2026-06-21", True, "2026-06-21T03:43"), (LONDON, "2026-06-21", False, "2026-06-21T20:21"),
            (LONDON, "2026-12-21", True, "2026-12-21T08:04"), (LONDON, "2026-12-21", False, "2026-12-21T15:53"),
            # East of Greenwich a day's sunrise is on the day before in UTC.
            (SYDNEY, "2026-12-21", True, "2026-12-20T18:41"), (SYDNEY, "2026-12-21", False, "2026-12-21T09:05"),
        ):
            with self.subTest(day=day, place=place, rising=rising):
                got = PLAN["sun"](datetime.date.fromisoformat(day), *place, rising)
                self.assertLessEqual(abs((got - moment(want)).total_seconds()), 180, got)

    def test_the_sun_stays_up_and_down_in_the_far_north(self):
        for day in ("2026-06-21", "2026-12-21"):
            for rising in (True, False):
                self.assertIsNone(PLAN["sun"](datetime.date.fromisoformat(day), *TROMSO, rising), day)
        # At the pole itself the equation divides by nothing.
        self.assertIsNone(PLAN["sun"](datetime.date(2026, 6, 21), 90, 0, True))

    def upcoming(self, p, place, zone, days, now):
        home = record(smarthome.HOME, "h", name="Home", latitude=place[0], longitude=place[1])
        zone = zoneinfo.ZoneInfo(zone)
        return PLAN["upcoming"](PLAN["runs_on"](p, home, zone), days, zone, moment(now))

    def test_the_next_run(self):
        seven, mondays = {"starts": "time", "time": "07:00"}, ["mon"]
        # The clocks went forward on Sunday 29 March 2026.
        for now, want in (("2026-03-30T05:59", "2026-03-30T06:00"), ("2026-03-30T06:00", "2026-04-06T06:00")):
            self.assertEqual(self.upcoming(seven, LONDON, "Europe/London", mondays, now), moment(want))
        self.assertEqual(self.upcoming(seven, LONDON, "Europe/London", [], "2026-03-28T07:00"), moment("2026-03-29T06:00"))
        # Eight hours after yesterday's sunset is still to come this morning.
        late = self.upcoming({"starts": "sunset", "offset": 480}, LONDON, "Europe/London", [], "2026-06-22T00:00")
        self.assertLess(abs((late - moment("2026-06-22T04:21")).total_seconds()), 180)

    def test_the_next_sunset_after_a_polar_summer(self):
        got = self.upcoming({"starts": "sunset"}, TROMSO, "Europe/Oslo", [], "2026-06-01T12:00")
        self.assertEqual((got.year, got.month), (2026, 7), got)


class WhichOne(unittest.TestCase):
    ROOMS = [record(smarthome.ROOM, rid, name=name, floor=floor) for rid, name, floor in (
        ("r1", "Study", "Upstairs"), ("r2", "Bedroom", "Upstairs"), ("r3", "Kitchen", "Ground floor"))]
    DEVICES = [
        device("d1", "Lamp", "r1"), device("d2", "Reading lamp", "r1"), device("d3", "Lamp", "r2"),
        device("d4", "Café-light", "r3"), device("d5", "🛋", "r1"), device("d6", "🛏", "r1"),
    ]

    def setUp(self):
        self.rooms = {smarthome.path_of(room): dict(room, spoken="%s, %s" % (
            room["properties"]["name"], room["properties"]["floor"])) for room in self.ROOMS}

    def found(self, query):
        return [rec["id"] for rec in smarthome.find(query, self.DEVICES, lambda d: smarthome.place(d, self.rooms))]

    def test_a_name_means_the_closest_thing(self):
        for query, want in (
            ("d2", ["d2"]), (smarthome.DEVICE + "/d3", ["d3"]),  # an id and a path
            ("lamp", ["d1", "d3"]), (" LAMP ", ["d1", "d3"]),  # a whole name, before one that holds it
            ("bedroom lamp", ["d3"]), ("reading", ["d2"]), ("lamp study", ["d1", "d2"]),  # words of the name and the room
            ("CAFÉ light", ["d4"]), ("cafe\u0301 light", ["d4"]),  # an accent beside its letter
            ("🛏", ["d6"]), ("lava lamp", []), ("", []), ("?", []),
        ):
            with self.subTest(query=query):
                self.assertEqual(self.found(query), want)

    def test_a_room_in_a_name_is_that_room_alone(self):
        devices = [device("d1", "Lamp", "kids"), device("d2", "Bedroom lamp 2", "r1"), device("d3", "Lamp"), device("d4", "Fan", "r2")]
        self.rooms[smarthome.ROOM + "/kids"] = dict(record(smarthome.ROOM, "kids", name="Kids bedroom"), spoken="Kids bedroom")

        def found(query):
            return [rec["id"] for rec in smarthome.find(
                query, devices, lambda d: smarthome.place(d, self.rooms), self.rooms.values())]
        for query, want in (
            ("bedroom lamp", ["d2"]), ("kids bedroom lamp", ["d1"]), ("kids lamp", ["d1"]), ("lamp in the bedroom", []),
            ("bedroom fan", ["d4"]), ("lamp", ["d1", "d3"]), ("bedroom", ["d2", "d4"]),
        ):
            with self.subTest(query=query):
                self.assertEqual(found(query), want)

    def test_two_things_are_asked_back(self):
        with self.assertRaisesRegex(RuntimeError, r"2 devices could be “lamp”.*Lamp in Bedroom \(id d3\)"):
            smarthome.one("lamp", self.DEVICES, "device", lambda d: smarthome.place(d, self.rooms))
        with self.assertRaisesRegex(RuntimeError, "There are no scenes yet."):
            smarthome.one("Evening", [], "scene", smarthome.called)

    def test_a_floor_is_every_room_on_it(self):
        def chosen(*asked):
            return sorted(ref.rsplit("/", 1)[1] for ref in smarthome.rooms_named(asked, self.rooms))
        self.assertEqual(chosen("upstairs"), ["r1", "r2"])
        self.assertEqual(chosen("Kitchen", "Study", ""), ["r1", "r3"])
        # A room that is called what a floor is means the room.
        self.rooms[smarthome.ROOM + "/r3"]["properties"] = {"name": "Upstairs", "floor": "Ground floor"}
        self.assertEqual(chosen("upstairs"), ["r3"])

    def test_the_room_a_devices_name_says(self):
        rooms = [record(smarthome.ROOM, name, name=name) for name in ("Room", "Living room", "Study", "Attic", "Hall")]
        for name, want in (
            ("Living Room Barometer", "Living room"), ("ATTIC-lamp", "Attic"), ("Hallway light", None),
            ("Study and attic lamp", None), ("", None),
        ):
            with self.subTest(name=name):
                self.assertEqual(smarthome.said_room(name, rooms), want and "%s/%s" % (smarthome.ROOM, want))


class WhatItIsToBe(unittest.TestCase):
    # What only some devices say and take.
    FAN = device("f", "Fan", controls=["on", "fanspeed", "other"], details=[
        {"key": "mode", "name": "Mode", "value": "manual", "choices": ["manual", "automatic"], "settable": True},
        {"key": "targetTemperature", "name": "Set to", "min": 10, "max": 30, "settable": True},
        {"key": "childLock", "name": "Child lock", "value": "off", "choices": ["off", "on"], "settable": True},
        {"key": "message", "name": "Message", "settable": True}, {"key": "filterLife", "name": "Filter left", "value": "40"}])

    def test_settings(self):
        for given, want in (
            ({"on": True, "brightness": "40", "devices": ["Lamp"]}, {"on": True, "brightness": 40}),
            ({"color": " FF8800"}, {"color": "#ff8800"}),
            ({"color": "", "position": 0}, {"position": 0}),
            # Off is off, whatever else is said of it.
            ({"on": False, "brightness": 40, "position": 10}, {"on": False, "position": 10}),
            ({"fanSpeed": 0}, {"on": False}),
            # As a person writes them.
            ({"on": "Yes"}, {"on": True}), ({"on": 0}, {"on": False}), ({"on": "off"}, {"on": False}), ({"on": True}, {"on": True}),
            ({"brightness": " 40 %", "colorTemperature": "2700 K"}, {"brightness": 40, "colorTemperature": 2700}),
        ):
            with self.subTest(given=given):
                self.assertEqual(smarthome.settings(given), want)
        for given, why in (
            ({"brightness": 0}, "brightness is a percentage from 1 to 100, not 0."), ({"brightness": 101}, "not 101."),
            ({"position": -1}, "not -1."), ({"colorTemperature": 200}, "not 200."), ({"color": "red"}, "“red” is not a colour."),
            ({"brightness": "high"}, "brightness is a percentage from 1 to 100, not high."), ({"position": float("inf")}, "not inf."),
            ({"fanSpeed": float("nan")}, "not nan."), ({"on": "turn off"}, "on is yes or no, not turn off."), ({"on": 2}, "not 2."),
        ):
            with self.subTest(given=given), self.assertRaisesRegex(RuntimeError, why):
                smarthome.settings(given)

    def test_a_device_is_given_what_it_takes(self):
        lamp = device("d", "Lamp", controls=["on", "brightness"])
        blind = device("b", "Blind", controls=["position"])
        for rec, wanted, want in (
            (self.FAN, {"fanSpeed": 30, "mode": "manual"}, {"fanSpeed": 30, "mode": "manual", "on": True}),
            (lamp, {"brightness": 40, "color": "#ff0000"}, {"brightness": 40, "on": True}),
            (lamp, {"on": False}, {"on": False}), (lamp, {"position": 10}, {}),
            (blind, {"on": True}, {}), (blind, {"position": 10, "on": False}, {"position": 10}),
            (device("s", "Sensor"), {"on": True}, {}),
        ):
            with self.subTest(device=smarthome.called(rec), wanted=wanted):
                self.assertEqual(smarthome.fit(rec, wanted), want)

    def test_a_setting_only_some_devices_take(self):
        for given, want in (
            ({"MODE": "Automatic"}, {"mode": "automatic"}), ({"set to": 19.5}, {"targetTemperature": "19.5"}),
            ({"childLock": True}, {"childLock": "on"}), ({"message": " Back at 5 "}, {"message": "Back at 5"}),
            # A word it does not have, a number outside its bounds, one that is only read and one it does not have.
            ({"mode": "party"}, {}), ({"set to": 31}, {}), ({"set to": "warm"}, {}), ({"filter left": 100}, {}), ({"heat": 1}, {}),
        ):
            with self.subTest(given=given):
                self.assertEqual(smarthome.fit(self.FAN, smarthome.settings({}, given)), want)

    def test_what_starts_an_automation(self):
        dusty = {"pm25": {"value": "35.5", "unit": "ug/m3"}, "open": False, "humidity": 40}
        for watch, want in (
            ({"reading": "pm25", "above": 35}, True), ({"reading": "pm25", "above": 35.5}, False),
            ({"reading": "humidity", "below": 40}, False), ({"reading": "humidity", "above": 30, "below": 50}, True),
            ({"reading": "humidity", "above": 0}, True), ({"reading": "humidity"}, None),
            ({"reading": "open"}, False), ({"reading": "open", "becomes": False}, True),
            ({"reading": "temperature", "above": 1}, None),
        ):
            with self.subTest(watch=watch):
                self.assertIs(smarthome.met({"properties": watch}, {"properties": dusty}), want)
        for watch, want in (
            ({"detail": "filter left", "below": 50}, True), ({"detail": "mode", "equals": "Manual"}, True),
            ({"detail": "mode", "equals": "automatic"}, False), ({"detail": "mode"}, None), ({"detail": "set to", "above": 5}, None),
            ({"detail": "child lock"}, False), ({"detail": "child lock", "becomes": False}, True),
        ):
            with self.subTest(watch=watch):
                self.assertIs(smarthome.met({"properties": dict(watch, reading="other")}, self.FAN), want)


# ---- what every provider does the same way -------------------------------------------


class AskingAService(unittest.TestCase):
    def test_what_is_answered(self):
        with answering((200, {"a": 1}), (404, {"no": 1}), (200, b"")) as opener:
            self.assertEqual(homesync.request("It", "POST", "https://example.com/x", {"T": "k"}, {"b": 2}), (200, {"a": 1}))
            self.assertEqual(homesync.request("It", "GET", "https://example.com/x", {}), (404, {"no": 1}))
            self.assertEqual(homesync.request("It", "GET", "https://example.com/x", {}), (200, {}))
        self.assertEqual((opener.asked[0].data, opener.asked[0].get_header("T")), (b'{"b": 2}', "k"))
        self.assertIsNone(opener.asked[1].get_header("Content-type"))

    def test_what_is_asked_again_later(self):
        for answer in ((429, {}), (408, {}), (503, b"down"), (200, b"<html>"), OSError("reset"),
                       urllib.error.URLError("no such host")):
            with self.subTest(answer=answer), answering(answer), self.assertRaises(homesync.Later):
                homesync.request("It", "GET", "https://example.com/x", {})

    def test_a_redirect_is_not_followed(self):
        self.assertIsNone(homesync._NoRedirect().redirect_request(None, None, 302, "", {}, "https://example.com"))

    def test_several_at_once(self):
        tries = []

        def ask(thing):
            tries.append(thing)
            if thing == "no":
                raise homesync.Refused("no")
            if thing == "dead" or tries.count("slow") == 1 and thing == "slow":
                raise homesync.Later(thing)
            return thing.upper()

        with patch.object(homesync.time, "sleep"):
            got = homesync.together(ask, ["a", "no", "slow", "dead"], at_once=1)
        self.assertEqual([got[0], got[2]], ["A", "SLOW"])
        self.assertEqual([type(got[1]), type(got[3])], [homesync.Refused, homesync.Later])
        self.assertEqual([tries.count(thing) for thing in ("a", "no", "slow", "dead")], [1, 1, 2, 2])


class ReadingAccounts(unittest.TestCase):
    """What the schedule does with accounts that were read at one o'clock and later."""

    def read(self, read, accounts, at_once=homesync.ACCOUNTS_AT_ONCE, **input):
        host = Host()
        held = [record(ACCOUNT, name, lastSyncedAt="2026-04-01T%02d:00:00Z" % at) for name, at in accounts.items()]
        with patch.object(homesync, "ACCOUNTS_AT_ONCE", at_once):
            homesync.sync(dict(input, config={"accounts": held}), host, read)
        return {rid: host.wrote["%s/%s" % (ACCOUNT, rid)] for rid in host.staged}

    def test_they_are_read_side_by_side(self):
        # None of them gets its answer until all have asked.
        all_asked = threading.Barrier(homesync.ACCOUNTS_AT_ONCE)

        def silent(account):
            all_asked.wait(10)
            raise homesync.Later("No answer.")
        said = self.read(silent, {"a%d" % n: 1 for n in range(homesync.ACCOUNTS_AT_ONCE)})
        self.assertEqual({one["syncMessage"] for one in said.values()}, {"No answer."})

    def test_the_next_run_takes_up_the_rest(self):
        clock, order = [0], []

        def slow(account):
            order.append(account["id"])
            clock[0] += homesync.PATIENCE
            return "Read it.", {}
        with patch.object(homesync.time, "monotonic", lambda: clock[0]):
            said = self.read(slow, {"late": 9, "first": 1, "last": 10, "second": 2}, at_once=1)
        self.assertEqual((order, list(said)), (["first", "second"], ["first", "second"]))

    def test_an_answer_nobody_thought_of_is_one_accounts_trouble(self):
        def odd(account):
            if account["id"] == "odd":
                raise KeyError("metadata")
            return "Read \0it.", {"share": float("nan")}
        said = self.read(odd, {"odd": 1, "fine": 2})
        self.assertEqual([(said[name]["syncState"], said[name]["syncMessage"]) for name in ("odd", "fine")], [
            ("erroring", "What it answered could not be read. Press Sync now to see why."), ("ok", "Read it.")])
        self.assertIsNone(said["fine"]["share"])
        # Somebody who asked for it is told what went wrong.
        with self.assertRaises(KeyError):
            self.read(odd, {"odd": 1}, args={"account": "odd"})

    def test_what_shows_a_certificate_is_known_by_it_once_it_answered(self):
        def refuse():
            raise homesync.Refused("No.", applicationKey=None)
        self.assertEqual(homesync.pinned({"certificate": "a1"}, lambda: "Read it."), ("Read it.", {"certificate": "a1"}))
        with self.assertRaises(homesync.Refused) as refused:
            homesync.pinned({"certificate": "a1"}, refuse)
        self.assertEqual(refused.exception.also, {"certificate": "a1", "applicationKey": None})


class KeepingRows(unittest.TestCase):
    KIND = hue_api.DEVICE

    def row(self, key, written="2026-04-01T00:00:00Z", **properties):
        return dict(record(self.KIND, "hue:a:device/" + key, account={"ref": ACCOUNT + "/a"}, **properties), updatedAt=written)

    def keep(self, held, rows, **how):
        """What a read that began at noon does to the rows held."""
        host = Host(*held, record(self.KIND, "another", account={"ref": ACCOUNT + "/b"}, name="Somebody else's"))
        homesync.mirror(host, dict(record(ACCOUNT, "a"), began=moment("2026-04-01T12:00")), self.KIND, rows, **how)
        return host

    def test_what_changed_is_written_and_what_is_gone_is_deleted(self):
        host = self.keep((
            self.row("same", name="Lamp", room={"ref": "x/y/room/1"}, status="as it was"),
            self.row("moved", name="Lamp", on=True), self.row("gone", name="Old"),
        ), {
            "same": {"name": "Lamp", "room": "x/y/room/1", "color": None},
            "moved": {"name": "Lamp", "on": None}, "new": {"name": "New", "color": None}})
        self.assertEqual(host.wrote, {
            self.KIND + "/hue:a:device/moved": {"on": None},
            self.KIND + "/hue:a:device/new": {"name": "New", "color": None, "account": ACCOUNT + "/a"}})
        self.assertEqual(host.gone, ["hue:a:device/gone"])
        self.assertEqual(host.staged[0], "hue:a:device/gone", "a deletion comes before every write")

    def test_what_was_found_is_counted_in_words(self):
        self.assertEqual(homesync.tally(("device", 9), ("room", 1), ("scene", 0)), "Read 9 devices, 1 room and 0 scenes.")
        self.assertEqual(homesync.tally(("device", 1), ("scene", 1)), "Read 1 device and 1 scene.")

    def test_a_long_list_of_names_says_how_many_it_leaves_out(self):
        self.assertEqual(homesync.few(list("ABCDE")), "A, B, C, D, E")
        self.assertEqual(homesync.few(list("ABCDEFG")), "A, B, C, D, E and 2 more")

    def test_a_number_that_hardly_moved_stays(self):
        def steady(had, said):
            return homesync.steady(said, had, homesync.STEPS)
        had = {"temperature": 20, "illuminance": 100, "brightness": 20, "stats": [{"humidity": {"value": 40, "unit": "%"}}]}
        self.assertEqual(steady(had, dict(had, temperature=20.1, illuminance=119, stats=[{"humidity": {"value": 41, "unit": "%"}}])), had)
        for said in (
            {"temperature": 20.3, "illuminance": 121}, {"stats": [{"humidity": {"value": 43, "unit": "%"}}]},
            # What is no reading, a reading that is gone, and one of a list that is another now.
            {"brightness": 21}, {"temperature": None}, {"stats": [{"humidity": {"value": 41}}, {}]},
        ):
            with self.subTest(said=said):
                self.assertEqual(steady(had, said), said)

    def test_a_battery_that_has_rested_is_no_fuller(self):
        def read(levels):
            kept = {"device_power": [{"battery_level": levels[0]}]}
            for level in levels[1:]:
                kept = homesync.steady({"device_power": [{"battery_level": level}]}, kept, hue_api.MOVES)
                yield kept["device_power"][0]["battery_level"]
        self.assertEqual(set(read([60, 72, 60, 74, 61, 73])), {60})
        self.assertEqual(list(read([60, 59, 74, 100, 99])), [59, 74, 100, 99])

    def test_what_only_some_devices_say(self):
        for given, want in (
            ({"value": True}, {"value": "yes"}), ({"value": 0}, {"value": "0"}), ({"value": 1 / 3}, {"value": "0.333"}),
            ({"value": 21.50, "unit": "°C"}, {"value": "21.5", "unit": "°C"}),
            ({"value": False, "settable": True}, {"value": "off", "choices": ["off", "on"], "settable": True}),
            # It says nothing and takes something, and it does neither.
            ({"least": 0, "most": 30, "settable": True}, {"min": 0, "max": 30, "settable": True}), ({}, None), ({"value": ""}, None),
        ):
            with self.subTest(given=given):
                self.assertEqual(homesync.detail("k", "K", **given), want and dict(want, key="k", name="K"))
        for name, key in (("LowSpeed", "lowSpeed"), ("VOCDensity", "vocDensity"), ("PM10", "pm10"), ("on", "on")):
            self.assertEqual(homesync.keyed(name), key)

    def test_what_no_record_holds_is_left_out(self):
        host = self.keep((), {"new": {"name": "Lamp\0\0", "said": {"level": float("nan"), "all": [1.5, float("inf")]}}})
        self.assertEqual(host.wrote[self.KIND + "/hue:a:device/new"], {
            "name": "Lamp", "said": {"level": None, "all": [1.5, None]}, "account": ACCOUNT + "/a"})

    def test_what_was_written_since_the_read_began_stays(self):
        held = [self.row(key, "2026-04-01T12:00:01Z", on=False) for key in ("set", "paired")]
        self.assertEqual(self.keep(held, {"set": {"on": True}}).staged, [])

    def test_a_list_that_is_not_whole_deletes_nothing(self):
        held = [self.row("there", on=False), self.row("missing")]
        self.assertEqual(self.keep(held, {"there": {"on": True}}, whole=False).staged, ["hue:a:device/there"])


class CarryingOut(unittest.TestCase):
    ROWS = [record(hue_api.DEVICE, "row%s" % n, on=False) for n in (1, 2)]
    OFF = {"devices": [{"ref": smarthome.DEVICE + "/d1", "on": False}]}
    SCENE = {"scene": {"ref": smarthome.SCENE + "/s"}}

    def carry(self, set_row, access="control", newer=(), takes=("on",), details=(), **command):
        """What becomes of one command that sets both lamps, and what else is
        written. `newer` is what others that were asked for later did, or are to do."""
        # No lamp takes a position, so that goes no further.
        links = [{"ref": "%s/d%d" % (smarthome.DEVICE, n), "on": True, "position": 10} for n in (1, 2)]
        account = record(ACCOUNT, "a", access=access)
        owner = {"ref": ACCOUNT + "/a"}
        command = dict(dict(status="pending", account=owner, expiresAt="2999-01-01T00:00:00Z", devices=links), **command)
        host = Host(
            account, record(smarthome.COMMAND, "c", **command), *self.ROWS,
            *(device("d%d" % n, "Lamp %d" % n, account=owner, controls=list(takes), details=list(details),
                     providerRecord={"ref": hue_api.DEVICE + "/row%d" % n}) for n in (1, 2)),
            record(smarthome.SCENE, "s", account=owner, providerRecord={"ref": hue_api.DEVICE + "/row1"}),
            *(record(smarthome.COMMAND, "later%d" % n, **dict(
                {"status": "done", "account": owner, "expiresAt": "2999-01-01T00:00:01Z"}, **did))
              for n, did in enumerate(newer)))
        homesync.carry_out(
            {"envelope": {"change": {"id": "c"}}, "config": {"accounts": [account]}}, host, "Hue", set_row,
            lambda account, row: self.sent.append("scene"))
        said = host.wrote.pop(smarthome.COMMAND + "/c")
        return said["status"], said["error"], host.wrote

    def lamp(self, account, row, asked):
        self.assertEqual(asked, {"": {"on": True}})
        self.sent.append(row["id"])
        return {"on": True}, {}

    def setUp(self):
        self.sent = []

    def test_it_is_done(self):
        status, error, wrote = self.carry(self.lamp)
        self.assertEqual((status, error, sorted(self.sent)), ("done", None, ["row1", "row2"]))
        self.assertEqual(wrote, {hue_api.DEVICE + "/row%d" % n: {"on": True} for n in (1, 2)})

    def test_the_last_word_stands(self):
        # One that waited may run beside the one that was asked for later.
        for later in ("done", "pending"):
            with self.subTest(later=later):
                self.sent.clear()
                status, error, _ = self.carry(self.lamp, newer=[dict(self.OFF, status=later)])
                self.assertEqual((status, error, self.sent), (
                    "done", "Lamp 1 was set again before this could reach it.", ["row2"]))

    def test_a_later_one_leaves_what_it_does_not_set(self):
        red = {"on": True, "brightness": 10, "color": "#ff0000"}
        for later, left in (
            ({"on": True, "brightness": 35}, {"on": True, "color": "#ff0000"}),
            ({"on": True, "colorTemperature": 2700}, {"on": True, "brightness": 10}),
            ({"on": True, "color": "#ff0000"}, red), ({"position": 3, "mode": "sleep"}, red), ({"on": False}, {}), ({}, red),
        ):
            with self.subTest(later=later):
                self.assertEqual(homesync._standing(red, later), left)
        self.assertEqual(homesync._standing({"on": False, "mode": "sleep"}, {"on": True}), {"mode": "sleep"})

    def test_nothing_is_set_over_a_scene_nor_a_scene_over_anything(self):
        for newer, command, why in (
            ([self.OFF, self.SCENE], {}, "A scene was run on this account before this could be set."),
            ([self.OFF], self.SCENE, "Something else was set on this account before the scene could run."),
        ):
            self.sent.clear()
            self.assertEqual(self.carry(self.lamp, newer=newer, **command), ("failed", why, {}))
            self.assertEqual(self.sent, [])
            # What was asked for on top of it and waits for its turn takes nothing away.
            self.assertEqual(self.carry(self.lamp, newer=[dict(did, status="pending") for did in newer[-1:]], **command)[:2],
                             ("done", None))
        self.assertEqual((self.carry(self.lamp, **self.SCENE)[0], self.sent), ("done", ["scene", "scene"]))

    def test_a_device_is_set_to_what_it_takes_alone(self):
        status, error, _ = self.carry(self.lamp, takes=["brightness"])
        self.assertEqual((status, error, self.sent), (
            "failed", "Lamp 1 does not take that. Lamp 2 does not take that.", []))

    def test_a_setting_of_its_own_is_one_the_device_takes(self):
        mode = {"key": "mode", "name": "Mode", "value": "manual", "choices": ["manual", "sleep"], "settable": True}
        heat = {"key": "heat", "name": "Set to", "min": 5, "max": 30, "settable": True}
        words = {"key": "message", "name": "Message", "settable": True}

        def keep(account, row, asked):
            self.sent.append((row["id"], asked))
            return {}, {}
        for key, value, details, sent in (
            ("mode", "sleep", [mode], [("row1", {"": {"mode": "sleep"}})]), ("mode", "party", [mode], []),
            ("lockState", "unlocked", [mode], []), ("mode", "sleep", [dict(mode, settable=None)], []),
            ("heat", "21.5", [heat], [("row1", {"": {"heat": "21.5"}})]), ("heat", "31", [heat], []),
            ("heat", "warm", [heat], []), ("message", "Back soon", [words], [("row1", {"": {"message": "Back soon"}})]),
        ):
            with self.subTest(key=key, value=value, details=details):
                self.sent.clear()
                settings = [{"device": {"ref": smarthome.DEVICE + "/d1"}, "key": key, "value": value}]
                status, _, _ = self.carry(keep, devices=[], settings=settings, details=details)
                self.assertEqual((status, self.sent), ("done" if sent else "failed", sent))

    def test_an_account_that_is_only_read_sends_nothing(self):
        for access in ("read", None):
            status, error, _ = self.carry(self.lamp, access=access)
            self.assertEqual((status, self.sent), ("failed", []))
            self.assertIn("only read", error)

    def test_one_that_is_too_old_sends_nothing(self):
        status, _, _ = self.carry(self.lamp, expiresAt="2020-01-01T00:00:00Z")
        self.assertEqual((status, self.sent), ("expired", []))

    def test_a_service_that_is_down_is_tried_again(self):
        def down(account, row, asked):
            raise homesync.Later("down")
        with patch.object(homesync.time, "sleep"):
            with self.assertRaises(Temporary):
                self.carry(down)

            def half(account, row, asked):
                return self.lamp(account, row, asked) if row["id"] == "row1" else down(account, row, asked)
            self.assertEqual(self.carry(half)[:2], ("done", "Lamp 2: down"))


# ---- the services --------------------------------------------------------------------------


class PhilipsHue(unittest.TestCase):
    LIGHT = {
        "id": "l", "on": {"on": False}, "dimming": {"brightness": 10.4}, "color": {"xy": {"x": 0.3, "y": 0.3}},
        "color_temperature": {"mirek": 366, "mirek_valid": True, "mirek_schema": {"mirek_minimum": 153, "mirek_maximum": 454}},
    }

    def test_the_operators_client_goes_to_hue(self):
        # An account signed in through the operator's own client has no row of the
        # owner's beside it.
        account = dict(record(ACCOUNT, "a", applicationKey="k"), token="t")
        conf = hue_cloud.connect({"config": {"accounts": [account]}}, account)
        self.assertEqual((conf["base"], conf["headers"]), (
            "https://api.meethue.com/route", {"Authorization": "Bearer t", "hue-application-key": "k"}))

    def test_the_bridge_in_this_network(self):
        for listed, want in (
            ([{"id": "b", "internalipaddress": "192.168.1.20"}], "192.168.1.20"), ([], "No Hue Bridge was found"),
            ([{}, {}], "There are 2 Hue Bridges in this server's network"),
        ):
            with self.subTest(listed=listed), answering((200, listed)) as opener:
                try:
                    self.assertEqual(hue_bridge.find(), want)
                except homesync.Refused as e:
                    self.assertIn(want, str(e))
                self.assertEqual(opener.asked[0].full_url, hue_bridge.FIND)

    def test_a_colour_there_and_back(self):
        for color in ("#ff0000", "#00ff00", "#0000ff", "#ffffff", "#ff8800", "#80c0ff"):
            back = colors.hex_of(colors.xy_of(color))
            for n in (1, 3, 5):
                self.assertLessEqual(abs(int(back[n:n + 2], 16) - int(color[n:n + 2], 16)), 6, (color, back))
        self.assertEqual(colors.xy_of("#000000"), colors.xy_of("#ffffff"))
        self.assertIsNone(colors.hex_of({"x": 0.3, "y": 0}))

    def test_a_lamp_shows_a_white_or_a_colour(self):
        self.assertEqual(hue_api.stands(self.LIGHT), {
            "on": False, "brightness": 10, "colorTemperature": 2730, "color": None})
        colour = dict(self.LIGHT, color_temperature={"mirek": None, "mirek_valid": False})
        said = hue_api.stands(colour)
        self.assertIsNone(said["colorTemperature"])
        self.assertRegex(said["color"], "^#[0-9a-f]{6}$")

    def test_a_white_is_one_the_lamp_has(self):
        for kelvin, mirek in ((2000, 454), (2700, 370), (6500, 154), (12000, 153)):
            self.assertEqual(hue_api.wants(self.LIGHT, {"on": True, "colorTemperature": kelvin}), {
                "on": {"on": True}, "color_temperature": {"mirek": mirek}})


class SwitchBot(unittest.TestCase):
    def test_what_a_device_is(self):
        for name, want in (
            ("Curtain3", "blind"), ("Roller Shade", "blind"), ("Blind Tilt", "blind"), ("Bot", "switch"),
            ("Floor Cleaning Robot S10", "vacuum"), ("K10+", "vacuum"), ("Pan/Tilt Cam", "camera"),
            ("Plug Mini (EU)", "outlet"), ("Relay Switch 2PM", "switch"), ("Smart Lock Pro", "lock"),
            ("Strip Light 3", "light"), ("MeterPro(CO2)", "sensor"), ("Hub Mini", "hub"), ("Air Purifier VOC", "purifier"),
            ("Garage Door Opener", "other"), ("Something of next year", "other"), (None, "other"),
        ):
            self.assertEqual(switchbot_api.sort(name), want, name)

    def test_a_row_says_what_was_set(self):
        """What a command leaves on a row reads as it was asked, so the smart home
        shows it without another read."""
        for kind, status, asked, sent in (
            ("Strip Light 3", {"power": "off", "brightness": 5, "colorTemperature": 2700, "color": "0:0:0"},
             {"on": True, "brightness": 40, "color": "#ff8800"},
             [("turnOn", "default"), ("setBrightness", "40"), ("setColor", "255:136:0")]),
            ("Color Bulb", {"power": "on", "colorTemperature": 6500}, {"colorTemperature": 3000},
             [("setColorTemperature", "3000")]),
            ("Plug", {"power": "on"}, {"on": False}, [("turnOff", "default")]),
            ("Relay Switch 1PM", {"switchStatus": 0}, {"on": True}, [("turnOn", "default")]),
            ("Curtain", {"slidePosition": 0}, {"position": 30}, [("setPosition", "0,ff,70")]),
            ("Roller Shade", {"slidePosition": 0}, {"position": 0}, [("setPosition", 100)]),
            ("Blind Tilt", {"slidePosition": 50, "direction": "up"}, {"position": 64}, [("setPosition", "up;64")]),
            ("Blind Tilt", {"slidePosition": 20, "direction": "down"}, {"position": 0}, [("setPosition", "down;0")]),
            ("Circulator Fan", {"power": "off", "fanSpeed": 1}, {"on": True, "fanSpeed": 60},
             [("turnOn", "default"), ("setWindSpeed", "60")]),
        ):
            with self.subTest(kind=kind, asked=asked):
                p = {"deviceType": kind, "deviceName": "It", "status": status}
                todo, after = switchbot_api.commands(p, "", asked)
                self.assertEqual(todo, sent)
                [said] = switchbot_api.tell(Host(), record(switchbot_api.DEVICE, "x", **dict(p, status=after)))["devices"]
                self.assertEqual({name: said[name] for name in asked}, asked)

    def test_a_purifier_has_three_speeds(self):
        for speed, gear in ((1, 1), (33, 1), (34, 2), (67, 2), (68, 3), (100, 3)):
            todo, _ = switchbot_api.commands({"deviceType": "Air Purifier PM2.5"}, "", {"fanSpeed": speed})
            self.assertEqual(todo, [("setMode", {"mode": 1, "fanGear": gear})], speed)

    def test_one_channel_of_two(self):
        p = {"deviceType": "Relay Switch 2PM", "status": {"switch1Status": 1, "switch2Status": 0}}
        self.assertEqual(switchbot_api.commands(p, "2", {"on": True}), (
            [("turnOn", "2")], {"switch1Status": 1, "switch2Status": 1}))
        names = [d["name"] for d in switchbot_api.tell(Host(), record(switchbot_api.DEVICE, "x", deviceName="Hall", **p))["devices"]]
        self.assertEqual(names, ["Hall 1", "Hall 2"])

    def test_a_bot_that_presses_is_neither_on_nor_off(self):
        for mode, on, takes in ((None, True, ["on"]), ("switchMode", True, ["on"]), ("pressMode", None, None), ("customizeMode", None, None)):
            with self.subTest(mode=mode):
                [said] = switchbot_api.tell(Host(), record(
                    switchbot_api.DEVICE, "x", deviceType="Bot", controllable=True, status={"power": "on", "deviceMode": mode}))["devices"]
                self.assertEqual((said["on"], said["controls"]), (on, takes))

    def test_what_only_some_devices_take(self):
        """Each is asked for in the smart home's words and sent in SwitchBot's, and the
        row says it from then on."""
        for kind, status, asked, sent in (
            ("Air Purifier VOC", {"mode": 1, "childLock": 0}, {"mode": "sleep"}, ("setMode", {"mode": 3})),
            ("Air Purifier VOC", {"mode": 1, "childLock": 0}, {"childLock": "on"}, ("setChildLock", 1)),
            ("Battery Circulator Fan", {"mode": "direct", "nightStatus": "off"}, {"nightStatus": "dim"}, ("setNightLightMode", "2")),
            ("Smart Radiator Thermostat", {"mode": 1}, {"mode": "comfort"}, ("setMode", 4)),
        ):
            with self.subTest(kind=kind, asked=asked):
                p = {"deviceType": kind, "deviceName": "It", "status": status, "controllable": True}
                todo, after = switchbot_api.commands(p, "", asked)
                self.assertEqual(todo, [sent])
                [said] = switchbot_api.tell(Host(), record(switchbot_api.DEVICE, "x", **dict(p, status=after)))["devices"]
                [(key, word)] = asked.items()
                self.assertEqual([(d["value"], word in d["choices"]) for d in said["details"] if d and d["key"] == key], [(word, True)])
        self.assertEqual(switchbot_api.commands({"deviceType": "Smart Radiator Thermostat"}, "", {"targetTemperature": "21.5"}), (
            [("setManualModeTemperature", "21.5")], {}))

    def test_two_curtains_that_move_as_one_are_one(self):
        row = record(switchbot_api.DEVICE, "x", deviceType="Curtain3", group=True, master=False)
        self.assertEqual(switchbot_api.tell(Host(), row), {"gone": [switchbot_api.DEVICE + "/x"]})


class Aqara(unittest.TestCase):
    def test_the_signature_of_aqaras_own_example(self):
        # The key ID is the one of its Java example, which gives the digest its
        # documentation prints; the text above that digest has `k.` before it.
        headers = {
            "Accesstoken": "532cad73c5493193d63d367016b98b27", "Appid": "4e693d54d75db580a56d1263",
            "Keyid": "78784564654feda454557", "Nonce": "C6wuzd0Qguxzelhb", "Time": "1618914078668", "Lang": "en"}
        self.assertEqual(aqara_api.sign(headers, "gU7Qtxi4dWnYAdmudyxni52bWZ58b8uN"), "bfd8dd0e7c108353e6740d81e05982d8")

    def test_a_white_in_kelvin_or_in_mireds(self):
        for read, kelvin in ((4000, 4000), (250, 4000), (370, 2700), (0, None), (None, None)):
            self.assertEqual(aqara_api.kelvin(read), kelvin, read)
        for reads, sent in (("250", 370), ("4000", 2700), (None, 2700)):
            self.assertEqual(aqara_api.wants({"ColorTemperature": {"value": reads}}, {"colorTemperature": 2700, "on": True}),
                             {"ColorTemperature": sent}, reads)

    def test_a_model_it_knows_nothing_of_hides_no_other(self):
        def ask_for(pack):
            if "odd" in pack:
                raise homesync.Refused("unknown model")
            return {"data": pack}
        got = aqara_api.gathered(ask_for, [["a", "odd", "b"], ["c"], ["odd"]])
        self.assertEqual(sorted(name for said in got for name in said["data"]), ["a", "b", "c"])
        # A sign-in that is over is no word on any one of them.
        for end in (homesync.Later("down"), aqara_api.refusal(108, "")):
            ask_for = Mock(side_effect=end)
            with self.subTest(end=end), self.assertRaises(type(end)), patch.object(homesync.time, "sleep"):
                aqara_api.gathered(ask_for, [["a", "b"]])
            self.assertNotIn(call(["a"]), ask_for.mock_calls)

    def test_a_list_is_whole_when_it_is_as_long_as_aqara_counts(self):
        def page(count, *things):
            return {"data": list(things), "totalCount": count}
        for answers, want in (
            ([page(3, 1, 2), page(3, 3)], ([1, 2, 3], True)), ([page(3, 1, 2), page(3)], ([1, 2], False)),
            ([page(0)], ([], True)), ([None], ([], False)), ([{"data": [1]}], ([1], False)),
        ):
            with self.subTest(answers=answers), patch.object(aqara_api, "ask", side_effect=answers):
                self.assertEqual(aqara_api.pages({}, "query.device.info", {}), want)

    def test_packs(self):
        self.assertEqual(aqara_api.packed("abcde", 2), [["a", "b"], ["c", "d"], ["e"]])
        self.assertEqual(aqara_api.packed([[1] * 3, [2] * 2, [3] * 4], 5, len), [[[1] * 3, [2] * 2], [[3] * 4]])

    def test_the_endpoints_in_use(self):
        parts = [{"endpointId": n, "traits": {}} for n in (0, 1, 2)]
        for listed, want in ((None, [0, 1, 2]), ("[0, 2]", [0, 2]), ([1], [1]), ("[]", [0, 1, 2]), ("nonsense", [0, 1, 2])):
            parts[0]["traits"] = {"EndpointArrayDynamic": {"value": listed}}
            self.assertEqual([e["endpointId"] for e in aqara_api.active(parts)], want, listed)

    def part(self, number, sort, traits):
        """One endpoint of a device, each trait given by what it reads or by all it says."""
        return {"endpointId": number, "deviceType": sort, "traits": {
            code: dict({"functionCode": "F", "writable": False}, **said if isinstance(said, dict) else {"value": said})
            for code, said in traits.items()}}

    def test_what_a_device_reads(self):
        for traits, want in (
            ({"CO2Density": 640, "PM2.5Density": "3.2"}, {
                "co2": {"value": "640", "unit": "ppm"}, "pm25": {"value": "3.2", "unit": "ug/m3"}}),
            ({"LeakState": "1", "BatPercentRemaining": 80}, {"leak": True, "battery": 80}),
            ({"SmokeDetected": False}, {"smoke": False}), ({"GasDetected": 0, "CODetected": 1}, {"smoke": True}),
            ({"ContactSensorState": 1}, {"open": True}),
            ({"ContactSensorState": {"value": "1", "words": {"closed": "1", "opened": "0"}}}, {"open": False}),
        ):
            with self.subTest(traits=traits):
                said = aqara_api.senses(Host(), [self.part(0, "Root", {}), self.part(1, "Sensor", traits)])
                self.assertEqual({name: value for name, value in said.items() if value is not None}, want)

    def test_what_only_some_devices_have(self):
        on = {"OnOff": {"value": True, "writable": True}}
        purifier = self.part(1, "AirPurifier", dict(on, **{
            "FanMode": {"value": "2", "writable": True, "words": {"automatic": "0", "sleep": "2"}},
            "Volume": {"value": 30, "writable": True, "min": 0, "max": 100}, "Mute": {"value": 0, "writable": True, "type": "Bool"},
            "Condition": 55, "VOCDensity": None}))
        lock = self.part(1, "DoorLock", dict(on, LockState={"value": 1, "writable": True, "words": {"locked": 1, "unlocked": 2}}))
        for endpoint, sort, controls, details in (
            (purifier, "purifier", ["on"], {
                "mode": {"name": "Mode", "value": "sleep", "choices": ["automatic", "sleep"], "settable": True},
                "volume": {"name": "Volume", "value": "30", "unit": "%", "min": 0, "max": 100, "settable": True},
                "muted": {"name": "Muted", "value": "off", "choices": ["off", "on"], "settable": True},
                "filterLife": {"name": "Filter left", "value": "55", "unit": "%"}}),
            # Nothing of a lock is set, whatever Aqara would take for it.
            (lock, "lock", None, {"lockState": {"name": "Lock", "value": "locked", "choices": ["locked", "unlocked"]}}),
        ):
            with self.subTest(sort=sort):
                [said] = aqara_api.tell(Host(), record(aqara_api.DEVICE, "x", deviceTypes=[endpoint["deviceType"]], endpoints=[endpoint]))["devices"]
                self.assertEqual((said["category"], said.get("controls")), (sort, controls))
                self.assertEqual({d.pop("key"): d for d in filter(None, said["details"])}, details)
        self.assertEqual(aqara_api.wants(purifier["traits"], {"mode": "automatic", "volume": "40", "muted": "on"}), {
            "FanMode": "0", "Volume": 40, "Mute": True})

    def test_what_is_no_rockers_own_is_the_first_ones(self):
        on = {"OnOff": {"value": True, "writable": True}}
        parts = [self.part(1, "Public", {"Volume": 5}), self.part(2, "Switch", on), self.part(3, "Outlet", on), self.part(4, "Button", {})]
        self.assertEqual({part: (endpoint["endpointId"], [e["endpointId"] for e in all_of]) for part, (endpoint, all_of) in
                          aqara_api.shared_out(parts).items()}, {"2": (2, [2, 1, 4]), "3": (3, [3])})
        self.assertEqual(list(aqara_api.shared_out(parts[:2])), [""])
        self.assertEqual(aqara_api.shared_out(parts[:1]), {"": (None, parts[:1])})


class HomeKit(unittest.TestCase):
    def accessory(self, *services):
        """What an accessory is in the smart home, each service given as its sort and what
        it says, and what it takes for some settings of its first device."""
        row = record(homekit_api.ACCESSORY, "x", name="It", controllable=True, reachable=True, services=[
            {"sort": sort, "iid": 10 * n, "says": {name: dict({"iid": 10 * n + m}, **one) for m, (name, one) in enumerate(
                says.items(), 1)}} for n, (sort, says) in enumerate(services, 1)])

        def takes(**asked):
            says = homekit_api.together(homekit_api.devices(row["properties"]["services"])[""])
            return [(next(name for name in says if says[name] is one), value) for one, value in homekit_api.changes(says, asked)]
        devices = homekit_api.tell(Host(), row)["devices"]
        for one in devices:
            one["details"] = {d["key"]: d for d in one["details"] if d}
        return devices, takes

    def test_the_setup_code(self):
        def step(code):
            return homekit_api.step(
                None, record("k/k/k", "a", setupCode=code), lambda account, digits: {"accessoryId": digits}, None)
        for typed in ("12345678", "123-45-678", " 123 45 678 "):
            self.assertEqual(step(typed), {
                "accessoryId": "123-45-678", "setupCode": None, "syncMessage": "Paired with the accessory, which is read next."})
        self.assertIn("eight digits", step(None)["syncMessage"])
        for typed in ("1234567", "123-45-6789", "١٢٣٤٥٦٧٨", "none"):
            with self.subTest(typed=typed), self.assertRaises(homesync.Refused) as refused:
                step(typed)
            self.assertEqual(refused.exception.also, {"setupCode": None})

    def test_what_says_it_is_there(self):
        # Its names point back at each other, as they do in what an accessory sends.
        service = b"\xc0\x0c"
        said = struct.pack(">6H", 0, 0x8400, 1, 1, 0, 2) + b"\4_hap\4_tcp\5local\0" + struct.pack(">2H", 12, 1)
        said += service + struct.pack(">HHIH", 12, 1, 120, 7)
        lamp = struct.pack(">H", 0xC000 | len(said))
        said += b"\4Lamp" + service
        for kind, more in ((33, struct.pack(">3H", 0, 0, 51826) + lamp), (16, b"\5id=AA\4ff=2")):
            said += lamp + struct.pack(">HHIH", kind, 1, 120, len(more)) + more
        self.assertEqual(hap_links.listed(said), [{"called": "Lamp", "port": 51826, "id": "AA", "ff": "2"}])
        # Nor does one that was cut short, or whose name points at itself, do any harm.
        for cut in range(len(said) - 20):
            self.assertEqual(hap_links.listed(said[:cut]), [], cut)
        self.assertEqual(hap_links.listed(struct.pack(">6H", 0, 0x8400, 0, 9, 0, 0) + b"\xc0\x0c" * 60), [])

    def test_a_long_item_goes_in_pieces(self):
        long = bytes(range(256)) * 2
        said = hap_links.tlv({3: long, 6: b"\1", 7: b""})
        self.assertEqual((said[:2], len(said)), (b"\3\xff", 512 + 3 * 2 + 3 + 2))
        self.assertEqual(hap_links.untlv(said), [(3, long), (6, b"\1"), (7, b"")])

    def test_a_fan_that_counts_to_three(self):
        speed = {"set": True, "min": 0, "max": 3, "step": 1, "format": "float"}
        [fan], takes = self.accessory(("Fan", {"Active": {"value": 1, "set": True}, "RotationSpeed": dict(speed, value=2)}))
        self.assertEqual((fan["category"], fan["on"], fan["fanSpeed"], fan["controls"]), ("fan", True, 67, ["on", "fanspeed"]))
        for asked, sent in ((1, 1), (34, 1), (60, 2), (100, 3)):
            self.assertEqual(takes(fanSpeed=asked), [("RotationSpeed", sent)], asked)

    def test_a_mode_has_the_words_the_accessory_has(self):
        mode = {"value": 1, "set": True, "format": "uint8"}
        for bounds, words in (({"min": 0, "max": 1}, ["off", "heat"]), ({"choices": [0, 1, 3]}, ["off", "heat", "automatic"])):
            [heating], takes = self.accessory(("Thermostat", {
                "TargetHeatingCoolingState": dict(mode, **bounds), "CurrentHeatingCoolingState": {"value": 1, "set": True},
                "TargetTemperature": {"value": 19.0, "set": True, "min": 10, "max": 38, "step": 0.1, "format": "float"},
                "CurrentTemperature": {"value": 18.44}}))
            says = heating["details"]
            self.assertEqual((heating["category"], heating["temperature"]["value"]), ("heating", "18.44"))
            self.assertEqual((says["targetHeatingCoolingState"]["value"], says["targetHeatingCoolingState"]["choices"]), ("heat", words))
            self.assertEqual((says["targetTemperature"]["value"], says["targetTemperature"]["max"]), ("19", 38))
            # What it is doing is only read, whatever it says of that.
            self.assertEqual(says["currentHeatingCoolingState"], {"key": "currentHeatingCoolingState", "name": "Doing", "value": "heating"})
            self.assertEqual(takes(targetTemperature="21.55", targetHeatingCoolingState="off"), [
                ("TargetTemperature", 21.6), ("TargetHeatingCoolingState", 0)])

    def test_nobody_sets_the_water(self):
        heater = {"Active": {"value": 1, "set": True}, "HeatingThresholdTemperature": {"value": 38, "set": True}}
        for beside, controls in (("Faucet", None), ("Fan", ["on"])):
            devices, _ = self.accessory(("HeaterCooler", heater), (beside, {"Active": {"value": 0, "set": True}}))
            self.assertEqual([one["controls"] for one in devices], [controls, controls], beside)
            self.assertEqual(devices[0]["details"]["heatingThresholdTemperature"].get("settable"), controls and True, beside)

    def test_what_is_only_read_is_one_device(self):
        low, seen = {"StatusLowBattery": {"value": 0}}, {"MotionDetected": {"value": True}}
        for services, category in (
            ([("CameraStream", {}), ("CameraStream", {}), ("Doorbell", {}), ("MotionSensor", seen)], "camera"),
            ([("StatelessProgrammableSwitch", {})] * 4 + [("Battery", low)], "button"), ([("MotionSensor", seen)], "sensor"),
            ([("StatelessProgrammableSwitch", {}), ("MotionSensor", seen)], "sensor"),
        ):
            [one], _ = self.accessory(*services)
            self.assertEqual((one["category"], one["name"], one["controls"]), (category, "It", None))
            self.assertEqual(one["motion"], None if category == "button" else True)
        [bridge], _ = self.accessory()
        self.assertEqual(bridge["category"], "hub")

    def test_a_colour_and_a_white(self):
        level = {"set": True, "min": 0, "format": "float"}
        [lamp], takes = self.accessory(("Lightbulb", {
            "On": {"value": True, "set": True, "format": "bool"}, "Hue": dict(level, value=32.0, max=360, step=1),
            "Saturation": dict(level, value=100.0, max=100, step=1),
            "ColorTemperature": {"value": 370, "set": True, "min": 153, "max": 500, "format": "uint32"}}))
        self.assertEqual((lamp["color"], lamp["colorTemperature"]), ("#ff8800", 2700))
        self.assertEqual(takes(on=False, color="#00ff00"), [("On", False), ("Hue", 120), ("Saturation", 100)])
        self.assertEqual([takes(colorTemperature=k) for k in (1000, 2700, 12000)], [[("ColorTemperature", n)] for n in (500, 370, 153)])


class Matter(unittest.TestCase):
    TYPES = {name: code for code, name in matter_api.NAMES.items()}

    def said(self, *endpoints):
        """What a device answers to the questions of a read, each endpoint after its root
        given by its types and by what it says, an attribute by its name or its place."""
        out = {(0, 0x1D, 0): [{0: 0x16}], (0, 0x1D, 3): list(range(1, len(endpoints) + 1)), (0, 0x28, 5): "It"}
        for n, (types, says) in enumerate(endpoints, 1):
            out[n, 0x1D, 0] = [{0: self.TYPES.get(name, name), 1: 1} for name in types.split()] if isinstance(
                types, str) else [{0: types, 1: 1}]
            out.update({(n, *matter_api.WHERE.get(place, place)): value for place, value in says.items()})
        return out

    def told(self, said, controllable=True):
        """What each device of an answer is in the smart home, and the row of each."""
        rooms, rows = matter_api.rows_of(said)
        out = {}
        for n, row in rows.items():
            for one in matter_api.tell(Host(), record(matter_api.DEVICE, n, **row, controllable=controllable))["devices"]:
                one["details"] = {d["key"]: d for d in one["details"] if d}
                out[n + (one["part"] or "")] = one
        return out, rows, rooms

    def device(self, *endpoints):
        """The only device of an answer."""
        out, _, _ = self.told(self.said(*endpoints))
        [one] = out.values()
        return one

    def test_a_pairing_code(self):
        def step(code, **more):
            held = record("k/k/k", "a", pairingCode=code, **more)
            return matter_api.step(Host(), held, lambda account, passcode: {"deviceKey": passcode}, self.unpaired.append)
        self.unpaired = []
        # The code of the devices that Matter's own tests are made with, in both its lengths.
        for typed in ("34970112332", "3497-011-2332", " 3497 011 2332", "749701123365521327694"):
            self.assertEqual(step(typed), {
                "deviceKey": 20202021, "pairingCode": None, "syncMessage": "Paired with the device, which is read next."})
        self.assertIn("pairing mode", step(None)["syncMessage"])
        for typed in ("3497011233", "349701123321", "MT:Y.K9042C00KA0648G00", "٣٤٩٧٠١١٢٣٣٢"):
            with self.subTest(typed=typed), self.assertRaises(homesync.Refused) as refused:
                step(typed)
            self.assertEqual(refused.exception.also, {"pairingCode": None})
        self.assertEqual(self.unpaired, [])
        # One that is paired again gives its first place up, and one that is not has none.
        step("34970112332", fabricKey="k")
        self.assertEqual([step(None, unpair="now", **more)["fabricKey"] for more in ({}, {"fabricKey": "k"})], [None, None])
        self.assertEqual(len(self.unpaired), 2)

    def test_what_a_message_carries(self):
        signed = matter_links.Signed
        # From the examples of the specification, appendix A.12.
        for value, wire in (
            (False, "08"), (True, "09"), (None, "14"), (42, "042a"), (signed(42), "002a"), (-17, "00ef"),
            (-170000, "02f067fdff"), (signed(40000000000), "0300902f5009000000"), (-128, "0080"), (-129, "017fff"),
            ("Hello!", "0c0648656c6c6f21"),
            ("Tschüs", "0c0754736368c3bc73"), (bytes(range(5)), "10050001020304"),
            ({}, "1518"), ([], "1618"), (matter_links.Path(), "1718"), ({0: signed(42), 1: -17}, "1520002a2001ef18"),
            ([signed(n) for n in range(5)], "160000000100020003000418"),
        ):
            with self.subTest(value=value):
                self.assertEqual(matter_links.tlv(value).hex(), wire)
                self.assertEqual(matter_links.untlv(bytes.fromhex(wire)), value)
        self.assertAlmostEqual(matter_links.untlv(bytes.fromhex("0a33338f41")), 17.9, 5)
        # A number is as wide as it has to be, on either side of nothing.
        for value in (127, 128, 255, 256, 65535, 65536, 1 << 32):
            for one in (value, signed(value), -value - 1):
                self.assertEqual(matter_links.untlv(matter_links.tlv(one)), one)
        # One that was cut short is none.
        whole = matter_links.tlv({0: [{1: "long" * 80, 2: 70000}], 255: 11})
        self.assertEqual(matter_links.untlv(whole), {0: [{1: "long" * 80, 2: 70000}], 255: 11})
        for cut in range(len(whole)):
            with self.subTest(cut=cut), self.assertRaises(ValueError):
                matter_links.untlv(whole[:cut])

    def test_what_a_device_is(self):
        on = {"OnOff": True}
        for endpoints, want in (
            ([("OnOffLight", on)], ("light", ["on"])),
            ([("OnOffPlugInUnit", on), ("OnOffSensor", {})], ("outlet", ["on"])),
            # A wall switch may say that all it does is set others, and be on or off itself.
            ([("OnOffLightSwitch", on)], ("switch", ["on"])),
            ([("GenericSwitch", {}), ("GenericSwitch", {})], ("button", None)),
            ([("Thermostat TemperatureSensor", {"LocalTemperature": 1900})], ("heating", None)),
            # Its fan is not the whole of it, and switches it neither on nor off.
            ([("Thermostat", {"SystemMode": 4, "FanMode": 5, "PercentSetting": 20})], ("heating", ["fanspeed"])),
            ([("RoomAirConditioner", {"OnOff": False, "FanMode": 5})], ("heating", ["on"])),
            ([("Closure", {"ClosureState": 1, (0x1D, 4): [{1: 0x44, 2: 5}]})], ("door", None)),
            ([("Closure", {"ClosureState": 1, (0x1D, 4): [{1: 7, 2: 5}, {1: 0x44, 2: 0}]})], ("blind", None)),
            ([("Closure", {"ClosureState": 1, (0x1D, 4): [{1: 0x44, 2: 1}]})], ("other", None)),
            # What lets somebody in, cooks or lets water run is only read.
            ([("DoorLock", {"LockState": 1})], ("lock", None)), ([("Oven", on)], ("other", None)),
            ([("WaterValve", {"ValveState": 0})], ("other", None)), ([(0x7ABC, on)], ("other", None)),
            ([("Aggregator", {})], ("hub", None)), ([], ("other", None)),
        ):
            with self.subTest(endpoints=endpoints):
                one = self.device(*endpoints)
                self.assertEqual((one["category"], one["controls"], one["name"]), (*want, "It"))

    def test_a_device_with_several_parts(self):
        # A strip of two sockets, each with a meter that says which of them it is for.
        said = self.said(("OnOffPlugInUnit", {"OnOff": True}), ("OnOffPlugInUnit", {"OnOff": False}),
                         ("ElectricalSensor", {"ActivePower": 5000, (0x9C, 0): [2]}),
                         ("ElectricalSensor", {"ActivePower": 60000, (0x9C, 0): [1]}))
        out, _, _ = self.told(said)
        self.assertEqual({n: (one["name"], one["on"], one["power"]["value"]) for n, one in out.items()}, {
            "0": ("It 1", True, "60.0"), "02": ("It 2", False, "5.0")})
        # A weather station: its second thermometer is a device beside it, and what says how
        # full the battery is does so for all of it.
        said = self.said(("TemperatureSensor", {"Temperature": 2156}), ("HumiditySensor", {"RelativeHumidity": 5550}),
                         ("TemperatureSensor", {"Temperature": -480}), ("PowerSource", {"BatPercentRemaining": 121}))
        out, _, _ = self.told(said)
        self.assertEqual({n: (one["category"], one["temperature"]["value"], one["humidity"], one["battery"])
                          for n, one in out.items()}, {
            "0": ("sensor", "21.56", 56, 60), "03": ("sensor", "-4.8", None, None)})
        # What the root measures is of all that answers, and the meter that knows is believed.
        for own, roots, want in ((None, 8000, "8.0"), (9000, None, "9.0")):
            said = self.said(("DimmableLight ElectricalSensor", {"OnOff": True, "ActivePower": own}))
            said[0, 0x1D, 0].append({0: self.TYPES["ElectricalSensor"]})
            said[(0, *matter_api.WHERE["ActivePower"])] = roots
            [lamp] = self.told(said)[0].values()
            self.assertEqual((lamp["category"], lamp["power"]["value"]), ("light", want))

    def test_what_is_behind_a_bridge(self):
        said = self.said(("Aggregator", {(0x1D, 3): [2, 3, 4, 5], (0x25, 1): [
            {0: 7, 1: "Kitchen\0\0", 2: 1, 3: [2, 4]}, {0: 8, 1: "Downstairs", 2: 2, 3: [3]}, {0: 9, 1: " ", 2: 1, 3: [3]}]}),
            ("BridgedNode DimmableLight", {"OnOff": True, "CurrentLevel": 1, (0x39, 5): "Lamp", (0x39, 0x11): True}),
            ("BridgedNode", {(0x1D, 3): [4, 5], (0x39, 3): "Weather", (0x39, 0x11): False}),
            ("TemperatureSensor", {"Temperature": 1800}), ("HumiditySensor", {"RelativeHumidity": 4000}))
        out, rows, rooms = self.told(said)
        # A zone is no room, nor is one without a name.
        self.assertEqual(rooms, {"7": {"listId": "7", "name": "Kitchen"}})
        self.assertEqual({n: (one["name"], one["category"], one["online"], rows[n[0]]["room"]) for n, one in out.items()}, {
            "0": ("It", "hub", True, None), "2": ("Lamp", "light", True, "7"), "3": ("Weather", "sensor", False, "7")})
        self.assertEqual((out["2"]["brightness"], out["3"]["temperature"]["value"], out["3"]["humidity"]), (1, "18.0", 40))

    def test_what_a_device_reads(self):
        for sort, says, want, details in (
            ("ContactSensor", {"StateValue": True}, {"open": False}, {}),
            ("ContactSensor", {"StateValue": False}, {"open": True}, {}),
            ("RainSensor", {"StateValue": True}, {}, {"rainSensor": "yes"}),
            ("WaterLeakDetector", {"StateValue": True}, {"leak": True}, {}),
            ("OccupancySensor LightSensor", {"Occupancy": 1, "Illuminance": 20001}, {
                "motion": True, "illuminance": {"value": "100", "unit": "lx"}}, {}),
            # Too dark for it to say, which is not the same as nothing to say.
            ("LightSensor", {"Illuminance": 0}, {"illuminance": {"value": "0", "unit": "lx"}}, {}),
            ("LightSensor", {"Illuminance": None}, {}, {}),
            ("SmokeCoAlarm", {"SmokeState": 0, "COState": 2, "EndOfServiceAlert": 1}, {"smoke": True}, {
                "endOfServiceAlert": "yes"}),
            ("DoorLock", {"LockState": 2, "DoorState": 5}, {"open": True}, {"lockState": "unlocked", "doorState": "ajar"}),
            # A fan is on when it blows. A thermostat's is not all of it.
            ("Fan", {"FanMode": 5}, {"on": True}, {"fanMode": "automatic"}),
            ("Thermostat", {"SystemMode": 0, "FanMode": 5}, {}, {"systemMode": "off", "fanMode": "automatic"}),
            # What is in the air comes in more units than one, and some leave it out.
            ("AirQualitySensor", {"AirQuality": 2, "PM25": 9.5, "CarbonDioxide": 612.0, "TVOC": 0.44, "TVOCUnit": 3}, {
                "pm25": {"value": "9.5", "unit": "ug/m3"}, "co2": {"value": "612.0", "unit": "ppm"}}, {
                "airQuality": "fair", "tvoc": "0.44 mg/m³"}),
            ("AirQualitySensor", {"PM25": 9.5, "PM25Unit": 6, "CarbonDioxide": 1, "CarbonDioxideUnit": 3, "Radon": 40}, {}, {
                "pm25": "9.5 particles/m³", "carbonDioxide": "1 mg/m³", "radon": "40"}),
            ("ElectricalSensor", {"ActivePower": 12345, "Voltage": 231400, "CumulativeEnergyImported": {0: 1234567}}, {
                "power": {"value": "12.35", "unit": "W"}}, {"voltage": "231.4 V", "cumulativeEnergyImported": "1.23 kWh"}),
        ):
            with self.subTest(says=says):
                one = self.device((sort, says))
                self.assertEqual({name: one[name] for name in (
                    "on", "position", "motion", "open", "leak", "smoke", "temperature", "illuminance", "pm25", "co2", "power",
                ) if one[name] is not None}, want)
                self.assertEqual({key: " ".join(filter(None, (d["value"], d.get("unit")))) for key, d in
                                  one["details"].items()}, details)

    def test_what_a_device_calls_a_thing(self):
        for endpoint, want in (
            (("AirPurifier", {"FanMode": 5, "HepaFilter": 30, "HepaFilterDirection": 0, "HepaFilterChange": 0}), {
                "Mode": "automatic", "Filter left": "70", "Filter due": "no"}),
            (("AirPurifier", {"HepaFilter": 30, "HepaFilterDirection": 1, "CarbonFilter": None}), {"Filter left": "30"}),
            (("Thermostat", {"SystemMode": 1, "FanMode": 4, "OccupiedHeatingSetpoint": 2050, "RunningState": 6}), {
                "Mode": "automatic", "Fan mode": "on", "Set to": "20.5", "Doing": "cooling"}),
            (("ModeSelect", {"ModeSelectDescription": "Coffee", "SelectMode": 2, "SelectModes": [{0: "Strong", 1: 2, 2: []}]}), {
                "Coffee": "Strong"}),
            (("ModeSelect", {"ModeSelectDescription": "Coffee\0\0", "SelectMode": 3, "SelectModes": [{0: " ", 1: 3, 2: []}]}), {
                "Coffee": "Mode 3"}),
            # A maker may add states, each with its word. One that has none is left out.
            (("Dishwasher", {"OperationalState": 128, "OperationalError": {0: 2, 1: "\0"}, "OperationalStateList": [
                {0: 0}, {0: 128, 1: "Rinsing\0\0"}, {0: 129, 1: "\0"}]}), {"Doing": "Rinsing", "Trouble": "cannot finish"}),
            (("Dishwasher", {"OperationalState": 1, "OperationalStateList": [{0: 1}, {0: 128, 1: "Rinsing"}]}), {"Doing": "running"}),
            (("Dishwasher", {"OperationalState": 129, "OperationalError": {0: 0}}), {}),
        ):
            with self.subTest(endpoint=endpoint):
                self.assertEqual({d["name"]: d["value"] for d in self.device(endpoint)["details"].values()}, want)

    def test_a_lamps_colour_is_the_one_it_shows(self):
        says = {"OnOff": True, "ColorTemperatureMireds": 370, "CurrentX": 45875, "CurrentY": 19660, "CurrentHue": 85,
                "CurrentSaturation": 254}
        for how, color, white in ((0, "#00ff02", None), (1, "#ff0500", None), (2, None, 2700), (None, None, 2700)):
            with self.subTest(how=how):
                one = self.device(("ExtendedColorLight", dict(says, ColorMode=how)))
                self.assertEqual((one["color"], one["colorTemperature"]), (color, white))
                self.assertEqual(one["controls"], ["on", "colortemperature", "color"])

    def changes(self, endpoint, **asked):
        """What a device of one endpoint is sent for some settings."""
        said = self.said(endpoint)
        _, rows = matter_api.rows_of(said)
        found = matter_api.devices(rows["0"]["endpoints"])[""]
        return [(how, *what) for _, how, what, _ in matter_api.changes(found, asked)]

    def test_what_setting_a_device_sends(self):
        lamp = ("ExtendedColorLight", {"OnOff": True, "CurrentLevel": 100, "ColorTemperatureMireds": 370, "MinMireds": 153,
                                       "MaxMireds": 500, "CurrentHue": 0, "CurrentSaturation": 0})
        robot = ("RoboticVacuumCleaner", {"RunMode": 1, "RunModes": [
            {0: "Idle", 1: 1, 2: [{1: 0x4000}]}, {0: "Clean", 1: 2, 2: [{1: 0x4001}]}], "CleanMode": 5, "CleanModes": [
            {0: "Quiet", 1: 5, 2: []}, {0: "Mop", 1: 6, 2: []}]})
        fan = ("Fan", {"FanMode": 0, "FanModeSequence": 2, "PercentSetting": 0, "PercentCurrent": 0})
        blind = ("WindowCovering", {"CoveringType": 0, "LiftPercent100ths": 2500, "TiltPercent100ths": 0})
        slats = ("WindowCovering", {"CoveringType": 8, "TiltPercent100ths": 0})
        shade = ("WindowCovering", {"CoveringType": 0})
        room = ("Thermostat", {"SystemMode": 4, "OccupiedHeatingSetpoint": 1900, "OccupiedCoolingSetpoint": 2600,
                               "MaxHeatSetpointLimit": 2800})
        for endpoint, asked, sent in (
            (lamp, {"on": False}, [("do", 6, 0, {})]),
            (lamp, {"brightness": 0}, [("do", 8, 0, {0: 1, 1: 0, 2: 1, 3: 1})]),
            (lamp, {"brightness": 100}, [("do", 8, 0, {0: 254, 1: 0, 2: 1, 3: 1})]),
            # A white is one that the lamp has, and a colour goes the way it takes one.
            (lamp, {"colorTemperature": 9000}, [("do", 0x300, 10, {0: 153, 1: 0, 2: 1, 3: 1})]),
            (lamp, {"colorTemperature": 1000}, [("do", 0x300, 10, {0: 500, 1: 0, 2: 1, 3: 1})]),
            (lamp, {"color": "#0000ff"}, [("do", 0x300, 6, {0: 169, 1: 254, 2: 0, 3: 1, 4: 1})]),
            (robot, {"on": True}, [("do", 0x54, 0, {0: 2})]), (robot, {"on": False}, [("do", 0x54, 0, {0: 1})]),
            (robot, {"cleanMode": "Mop"}, [("do", 0x55, 0, {0: 6})]),
            (fan, {"on": True}, [("write", 0x202, 0, 5, False)]), (fan, {"on": False}, [("write", 0x202, 0, 0, False)]),
            (fan, {"fanSpeed": 40}, [("write", 0x202, 2, 40, False)]),
            (fan, {"fanMode": "high"}, [("write", 0x202, 0, 3, False)]),
            # Matter counts how far a blind is closed, and one with slats alone has its place by them.
            (blind, {"position": 100}, [("do", 0x102, 5, {0: 0})]),
            (blind, {"tiltPercent100ths": "25"}, [("do", 0x102, 8, {0: 7500})]),
            (slats, {"position": 25}, [("do", 0x102, 8, {0: 7500})]),
            (shade, {"position": 60}, [("do", 0x102, 0, {})]), (shade, {"position": 0}, [("do", 0x102, 1, {})]),
            (room, {"occupiedHeatingSetpoint": "20.5", "systemMode": "cool"}, [
                ("write", 0x201, 0x12, 2050, True), ("write", 0x201, 0x1C, 3, False)]),
        ):
            with self.subTest(sort=endpoint[0], asked=asked):
                self.assertEqual(self.changes(endpoint, **asked), sent)
        self.assertEqual({key: (d.get("choices") or [d.get("min"), d.get("max")]) for key, d in
                          self.device(room)["details"].items()}, {
            "systemMode": ["off", "heat", "cool"], "occupiedHeatingSetpoint": [7, 28], "occupiedCoolingSetpoint": [16, 32]})
        self.assertEqual(self.device(fan)["details"]["fanMode"]["choices"], ["off", "low", "medium", "high", "automatic"])
        self.assertEqual({key: (d["name"], d["choices"]) for key, d in self.device(robot)["details"].items()}, {
            "runMode": ("Run mode", ["Idle", "Clean"]), "cleanMode": ("Cleaning mode", ["Quiet", "Mop"])})
        # Slats that a blind has a word for and nothing to say of are none.
        blind[1]["TiltPercent100ths"] = None
        self.assertEqual((self.device(blind)["position"], self.device(blind)["details"]), (75, {}))

    def test_one_part_that_refuses_keeps_no_other(self):
        said = self.said(("OnOffPlugInUnit", {"OnOff": False}), ("OnOffPlugInUnit", {"OnOff": False}))
        _, rows = matter_api.rows_of(said)
        row = record(matter_api.DEVICE, "0", **rows["0"])
        link = Mock()
        link.do.side_effect = lambda endpoint, *what: {0: 3, 1: "Stuck"} if endpoint == 1 else {}
        link.read.side_effect = lambda wanted: {place: False for place in wanted}
        changed, refused = matter_api.set_row(link, row, {"": {"on": True}, "2": {"on": True}, "9": {"on": True}})
        self.assertEqual(refused, {"": "Stuck", "9": "It does not take that."})
        self.assertEqual([one["says"] for one in changed["endpoints"] if one.get("says")], [{"OnOff": False}, {"OnOff": True}])
        self.assertEqual([call.args for call in link.read.call_args_list], [([(2, 6, 0)],)])
        link.do.side_effect = matter_links.Unwilling(0x87)
        self.assertEqual(matter_api.set_row(link, row, {"": {"on": True}}), ({}, {"": "It does not take that value."}))

    def test_one_out_of_reach_keeps_how_it_stood(self):
        account = record("providers.substrate.reamde.dev/matter/account", "a", fabricKey="k")
        held = [record(matter_api.DEVICE, n, account={"ref": homesync.path_of(account)}, reachable=there) for n, there in (
            ("a", True), ("b", False))]
        for connect in (Mock(side_effect=homesync.Later("It did not answer.")), lambda account: contextlib.nullcontext(
                Mock(**{"read.return_value": {(0, 0x1D, 3): [1]}}))):
            host = Host(*held)
            with self.assertRaises(homesync.Later):
                matter_api.read(host, account, connect)
            self.assertEqual((host.wrote, host.gone), ({homesync.path_of(held[0]): {"reachable": False}}, []))
        with self.assertRaises(homesync.Refused):
            matter_api.read(Host(), record("k/k/k", "a"), None)


class UniFi(unittest.TestCase):
    def test_an_alarm_is_over_after_a_while(self):
        # Protect says when one went off for days after.
        went_off = moment("2026-04-01T12:00").timestamp() * 1000
        for name in ("alarmSettings", "glassBreakSettings"):
            for at, clock, want in (
                (went_off, "2026-04-01T12:09", True), (went_off, "2026-04-01T12:11", False), (None, "2026-04-01T12:00", False),
            ):
                with self.subTest(name=name, clock=clock), patch.object(
                        unifi_protect, "now", Mock(return_value=moment(clock))):
                    self.assertIs(unifi_protect.rings({name: {"isEnabled": True}, "alarmTriggeredAt": at}), want)
                    self.assertIsNone(unifi_protect.rings({name: {"isEnabled": False}, "alarmTriggeredAt": at}))


if __name__ == "__main__":
    unittest.main(verbosity=2)
