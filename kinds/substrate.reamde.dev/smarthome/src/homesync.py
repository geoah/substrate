"""What every smart home provider does the same way: ask its service over HTTP,
read an account when its turn comes, keep the rows that mirror it, carry out
what the smart home asks of it, and hand those rows over.

Each smart home provider's bundle holds this text, since a bundle cannot import
another's module, and TestSmartHomeModulesAreOneText keeps the copies alike. What
is one service's own is in the module beside it."""

import concurrent.futures
import datetime
import functools
import hashlib
import http.client
import ipaddress
import json
import math
import re
import ssl
import time
import urllib.error
import urllib.parse
import urllib.request

ADOPT = "substrate.reamde.dev/smarthome/adopt"
COMMAND = "substrate.reamde.dev/smarthome/command"

# What a device may be set to, spelled as the smart home spells it. Anything else
# is one of the device's `details`.
SETTINGS = ("on", "brightness", "colorTemperature", "color", "position", "fanSpeed")
# Each `syncFrequency`, as the seconds between two scheduled reads.
CADENCE = {"off": None, "every5m": 300, "every15m": 900, "hourly": 3600, "daily": 86400}
# How far a reading moves before a row says so: a number, or a share of what it was
# where that is more, and a third number for one that has to rise further than it
# falls. A sensor's last digit changes at every read, and each change is kept for good.
STEPS = {
    "temperature": (0.2, 0), "humidity": (2, 0), "illuminance": (5, 0.2), "pm25": (2, 0.15), "co2": (30, 0),
    "power": (1, 0.1),
}
# Where something in the owner's own home may be. A key typed for it goes to no
# address outside these, and each bundle's `network` lists the same.
AT_HOME = tuple(ipaddress.ip_network(net) for net in (
    "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fd00::/8"))
# The seconds one answer may take, the seconds a set of them may, and how many
# are asked for at once: a function has a minute for all of it.
PATIENCE, TOGETHER_FOR, AT_ONCE = 10, 30, 4
# How many accounts are read at once, and for how many seconds a run takes up
# another.
ACCOUNTS_AT_ONCE, TAKES_UP_FOR = 8, 15


class Refused(RuntimeError):
    """The service said no, in a sentence for the account's owner. Asking the
    same again gets the same answer. `also` is what else the account says from
    then on: a credential that is refused is taken off it."""

    def __init__(self, why, **also):
        super().__init__(why)
        self.also = also


class Later(RuntimeError):
    """No answer, or one that says to ask again."""


# ---- reading records -----------------------------------------------------------


def now():
    return datetime.datetime.now(datetime.timezone.utc)


def props(rec):
    return (rec or {}).get("properties") or {}


def path(value):
    """The record path a stored reference names, "" for none."""
    if isinstance(value, dict):
        value = value.get("ref")
    return value if isinstance(value, str) else ""


def path_of(rec):
    return "%s/%s" % (rec["kind"], rec["id"])


def stored(value):
    """A stored value as a write gives it: a reference reads back as
    {"ref": path}."""
    if isinstance(value, dict) and "ref" in value:
        return path(value)
    return [stored(v) for v in value] if isinstance(value, list) else value


def clean(value):
    """What a service said, as a record can hold it: without the zero characters
    some pad a name with, and without a number that is none. One of either has all
    that a run wrote refused."""
    if isinstance(value, str):
        return value.replace("\0", "")
    if isinstance(value, dict):
        return {clean(k): clean(v) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return [clean(v) for v in value]
    return None if isinstance(value, float) and not math.isfinite(value) else value


def at(host, value):
    """The live record a reference names, or None. A kind is three segments, and
    an id may hold a slash itself."""
    parts = path(value).split("/", 3)
    rec = host.records.get("/".join(parts[:3]), parts[3]) if len(parts) == 4 else None
    return None if rec is None or rec.get("deletedAt") else rec


def every(host, kind, where):
    """Every live record of a kind that fits, page by page."""
    out, after = [], None
    while True:
        page = host.records.list([kind], where=where, first=500, after=after)
        out.extend(page.get("records") or [])
        after = page.get("cursor")
        if not after:
            return out


# ---- what a service says, as the smart home says it -------------------------------


def number(value):
    """A number a service gave as one or in digits. None for anything else, and for a
    yes or no."""
    if isinstance(value, bool):
        return None
    try:
        value = value if isinstance(value, (int, float)) else float(value)
    except (TypeError, ValueError):
        return None
    return value if math.isfinite(value) else None


def percent(value):
    value = number(value)
    return None if value is None else min(max(round(value), 0), 100)


def spaced(name):
    """A service's name for something, as words: LowSpeed, lowSpeed and low_speed are
    low speed."""
    return re.sub(r"(?<=[a-z0-9])(?=[A-Z])|[_\s]+", " ", str(name)).strip().lower()


def titled(name):
    """The same as a label: Low speed."""
    return spaced(name)[:1].upper() + spaced(name)[1:]


def keyed(name):
    """The same as the `key` of a detail: LowSpeed is lowSpeed, and VOCDensity vocDensity."""
    return re.sub("^(?:[A-Z]+(?![a-z])|[A-Z])", lambda first: first.group().lower(), name)


# ---- asking a service ------------------------------------------------------------


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    # A redirect would carry the account's keys to wherever it points.
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class _NoFile(urllib.request.FileHandler):
    def file_open(self, req):
        raise urllib.error.URLError("non-http scheme refused")


class _NoFTP(urllib.request.FTPHandler):
    def ftp_open(self, req):
        raise urllib.error.URLError("non-http scheme refused")


class _NoData(urllib.request.DataHandler):
    def data_open(self, req):
        raise urllib.error.URLError("non-http scheme refused")


def _opener(*handlers):
    # An empty ProxyHandler: the default opener honours http_proxy from the
    # runner's environment, which would route the keys through it.
    return urllib.request.build_opener(
        _NoRedirect, urllib.request.ProxyHandler({}), _NoFile, _NoFTP, _NoData, *handlers)


_OPENER = _opener()


class _Known(urllib.request.HTTPSHandler):
    """Speaks only to what shows one certificate, by its fingerprint. Things in a home
    sign their own, so no authority vouches for them. Nothing is sent before the
    certificate is seen."""

    def __init__(self, service, certificate):
        context = ssl.create_default_context()
        context.check_hostname, context.verify_mode = False, ssl.CERT_NONE
        super().__init__(context=context)
        self.service, self.certificate = service, certificate

    def https_open(self, req):
        known = self

        class Connection(http.client.HTTPSConnection):
            def connect(self):
                super().connect()
                if hashlib.sha256(self.sock.getpeercert(True)).hexdigest() != known.certificate:
                    self.close()
                    raise Refused(
                        "What answers there is not %s this account was connected to: it shows another certificate, so "
                        "nothing was sent to it. If yours was replaced or reset, clear Certificate on this account and "
                        "press Sync now." % within(known.service))
        return self.do_open(Connection, req, context=self._context)


def pinned(conf, read):
    """What `read()` answers of something in the owner's home, and the certificate the
    account knows it by from then on. One that refused is known by it as well: what it
    was asked with, the next thing to answer at its address would be given too."""
    known = {"certificate": conf["certificate"] or None}
    try:
        return read(), known
    except Refused as e:
        e.also = dict(known, **e.also)
        raise


def certificate_of(service, base):
    """The fingerprint of the certificate something in the owner's home shows, taken
    down when an account first reaches it. Whatever is at the address then is what
    the account trusts. Empty for one that has none, as a test's."""
    parsed = urllib.parse.urlsplit(base)
    if parsed.scheme != "https":
        return ""
    try:
        shown = ssl.get_server_certificate((parsed.hostname, parsed.port or 443), timeout=PATIENCE)
    except OSError as e:
        raise unreached(service, e) from None
    return hashlib.sha256(ssl.PEM_cert_to_DER_cert(shown)).hexdigest()


def within(service):
    """A service as it is named inside a sentence: the Hue Bridge, SwitchBot."""
    return "the " + service[4:] if service.startswith("The ") else service


def unreached(service, e):
    """Why nothing answered, as the error to raise."""
    e = getattr(e, "reason", None) or e
    if isinstance(e, PermissionError):
        return Refused("This server's sandbox blocked the connection to %s. The server's operator must add its address "
                       "to SUBSTRATE_SANDBOX_EGRESS_ALLOW." % within(service))
    return Later("%s could not be reached: %s." % (service, getattr(e, "strerror", None) or e or type(e).__name__))


def _is_loopback(name):
    if name == "localhost":
        return True
    try:
        return ipaddress.ip_address(name).is_loopback
    except ValueError:
        return False


def resolve_base(raw, hosts):
    """The origin a service's requests go to: one of its own, the first where the
    setting is empty, or an address on this machine for a test. Any other would be
    handed the account's keys."""
    parsed = urllib.parse.urlparse(str(raw or "").strip() or "https://" + hosts[0])
    name = (parsed.hostname or "").lower()
    if not (parsed.username or parsed.password or parsed.path.strip("/") or parsed.params
            or parsed.query or parsed.fragment):
        if parsed.scheme == "https" and name in hosts and parsed.port in (None, 443):
            return "https://" + name
        if parsed.scheme in ("http", "https") and _is_loopback(name):
            return "%s://%s" % (parsed.scheme, parsed.netloc)
    raise Refused("The API address on the connection is not https://%s, so nothing was sent to it." % hosts[0])


def local_base(raw, service):
    """The origin of something in the owner's home, by the address they typed or the
    one they pasted from their browser: an IP address of a private network, with a
    port where it is not 443."""
    typed = str(raw or "").strip()
    try:
        ipaddress.IPv6Address(typed)
        typed = "[%s]" % typed
    except ValueError:
        pass
    parsed = urllib.parse.urlsplit(typed if "://" in typed else "https://" + typed)
    name = (parsed.hostname or "").lower()
    try:
        if parsed.scheme in ("http", "https") and "@" not in parsed.netloc and parsed.port != 0:
            if _is_loopback(name):
                return "%s://%s" % (parsed.scheme, parsed.netloc)
            if any(ipaddress.ip_address(name) in net for net in AT_HOME):
                return "https://" + parsed.netloc
    except ValueError:
        # No such port, or a name.
        pass
    raise Refused("Type the IP address of %s into Address, such as 192.168.1.20. It has to be one in your home network."
                  % within(service))


def request(service, method, url, headers, body=None, certificate=None):
    """Ask a service once: the status and the JSON it answered with. Later where
    there was no such answer or it says to ask again. `certificate` is the
    fingerprint of the only one to speak to, for something in the owner's home."""
    data = None if body is None else json.dumps(body).encode("utf-8")
    said = {"Accept": "application/json", "User-Agent": "substrate-smarthome/1.0"}
    if data is not None:
        said["Content-Type"] = "application/json; charset=utf-8"
    req = urllib.request.Request(url, data=data, headers=dict(said, **headers), method=method)
    opener = _opener(_Known(service, certificate)) if certificate else _OPENER
    try:
        try:
            answer = opener.open(req, timeout=PATIENCE)
        except urllib.error.HTTPError as e:
            answer = e
        with answer:
            status, raw = answer.status, answer.read()
    except (OSError, http.client.HTTPException) as e:
        raise unreached(service, e) from None
    if status in (408, 429) or status >= 500:
        raise Later("%s answered “try again later” (HTTP %d)." % (service, status))
    try:
        return status, json.loads(raw or b"{}")
    except ValueError:
        raise Later("%s answered HTTP %d with something that is not JSON." % (service, status)) from None


def together(ask, things, at_once=AT_ONCE):
    """`ask(thing)` for each, a few at a time, in order: its answer, or the Refused
    or Later it raised. One that got no answer is asked once more, so a dropped
    connection costs nothing."""
    ends = time.monotonic() + TOGETHER_FOR

    def one(thing):
        for again in (True, False):
            if time.monotonic() > ends:
                return Later("There was no time left to ask.")
            try:
                return ask(thing)
            except Refused as e:
                return e
            except Later as e:
                if not again:
                    return e
                time.sleep(1)

    with concurrent.futures.ThreadPoolExecutor(at_once) as pool:
        return list(pool.map(one, things))


# ---- from the service to its rows --------------------------------------------------


def _due(host, p):
    """Whether the schedule may read an account now. A run ends a few seconds after
    its tick, so a minute short of the wait is the next tick's turn."""
    wait = CADENCE.get(p.get("syncFrequency") or "every15m")
    if wait is None or p.get("syncPaused"):
        return False
    last = host.observed.parse_instant(p.get("lastSyncedAt"))
    return last is None or (now() - last).total_seconds() >= wait - 60


def _asked_for(input):
    """The account a delivery is about, by its path or its id: the record that
    changed, the one a settled command names, or the one a caller did. None is the
    schedule."""
    record = (input.get("envelope") or {}).get("record")
    if record:
        return path(props(record).get("account")) if record["kind"] == COMMAND else path_of(record)
    return (input.get("args") or {}).get("account")


def _names(wanted, account):
    return wanted in (account["id"], path_of(account))


def _outcome(host, p, message, wrong):
    """What an account says once something was done for it, `wrong` being why it was
    not. A request of its owner's is answered either way."""
    said = {
        "syncState": "erroring" if wrong else "ok",
        "syncMessage": message,
        "syncError": wrong,
        "syncErrorAt": host.observed.instant(now()) if wrong else None,
    }
    if p.get("syncRequestedAt"):
        said["syncRequestedAck"] = p["syncRequestedAt"]
    return said


def sign_in(input, host, step, due=lambda account: False):
    """Take an account one step on in signing in: the one a delivery is about, or on
    the schedule each that is `due`.

    It is a function of its own, beside the sync, so what the service gave is
    stored before anything else can fail: a service hands some credentials out
    once. `step(account)` answers what the account says from now on, the
    credentials and in `syncMessage` what comes next. To unpair is asked for once,
    so an account that could not be is asked no more."""
    wanted, told = _asked_for(input), {}
    for account in (input.get("config") or {}).get("accounts") or []:
        if not (_names(wanted, account) if wanted else due(account)):
            continue
        wrong, p = None, account["properties"]
        try:
            said = step(account)
        except Refused as e:
            wrong, said = str(e), dict({"unpair": None} if p.get("unpair") else {}, **e.also)
        except Later as e:
            if wanted:
                raise host.Temporary(str(e)) from None
            # Raising would throw away what the accounts before it were given.
            host.log("%s: %s" % (account["id"], e))
            continue
        except Exception as e:
            if wanted:
                raise
            host.log("%s: %s: %s" % (account["id"], type(e).__name__, e))
            continue
        told[account["id"]] = wrong or said["syncMessage"]
        host.effects.patch(account["kind"], account["id"], properties=clean(dict(
            _outcome(host, p, told[account["id"]], wrong), **said)))
    return {"output": {"accounts": told}}


def sync(input, host, read, ready=lambda account: True):
    """Read the accounts a delivery is about, else each whose turn has come, and say
    on each how it went.

    `read(account)` asks the service for everything before it stages a row, so an
    account that could not be read keeps the rows it has. It answers what it read,
    in words, and what the account says from then on, and hands `mirror` the account
    it was given, which says when the read `began`. `ready(account)` is whether an
    account is signed in: the schedule leaves one that is not alone.

    What a run did is stored once it ends, and all of it is lost if it is cut off. So
    the accounts are read side by side, the one read longest ago first, and the next
    run takes up those this one has no time for."""
    wanted, by_hand = _asked_for(input), bool((input.get("envelope") or {}).get("record"))
    ends = time.monotonic() + TAKES_UP_FOR

    def chosen(account):
        p = account["properties"]
        if by_hand and p.get("syncPaused"):
            return False
        return _names(wanted, account) if wanted else ready(account) and _due(host, p)

    def one(account):
        """What the account says from now on, None where there was no time to read it."""
        if time.monotonic() > ends:
            return None
        p, began, wrong, also = account["properties"], now(), None, {}
        try:
            message, also = read(dict(account, began=began))
        except Refused as e:
            message = wrong = str(e)
            also = e.also
        except Later as e:
            if by_hand:
                # The dispatcher tries it again within minutes, and says so on the
                # account.
                raise host.Temporary(str(e)) from None
            message = wrong = str(e)
        except Exception as e:
            if wanted:
                raise
            # An answer nobody thought of is this account's trouble alone.
            host.log("%s: %s: %s" % (account["id"], type(e).__name__, e))
            message = wrong = "What it answered could not be read. Press Sync now to see why."
        ended = now()
        said = dict(_outcome(host, p, message, wrong), lastSyncedAt=host.observed.instant(ended), **also)
        if not by_hand:
            # The dispatcher times only the runs an account's own change starts.
            said["lastSyncStartedAt"] = host.observed.instant(began)
            said["lastSyncDurationMs"] = int((ended - began).total_seconds() * 1000)
        return clean(said)

    accounts = sorted(filter(chosen, (input.get("config") or {}).get("accounts") or []),
                      key=lambda account: str(account["properties"].get("lastSyncedAt") or ""))
    with concurrent.futures.ThreadPoolExecutor(ACCOUNTS_AT_ONCE) as pool:
        answers = list(pool.map(one, accounts))
    told = {}
    for account, said in zip(accounts, answers):
        if said is not None:
            told[account["id"]] = said["syncMessage"]
            host.effects.patch(account["kind"], account["id"], properties=said)
    return {"output": {"accounts": told}}


def row_id(host, account, kind, key):
    """The id of the row that mirrors one thing of an account, `key` being the
    service's own id for it."""
    _, package, name = kind.rsplit("/", 2)
    return host.ids.external(package, account["id"], "%s/%s" % (name, key))


def tally(*counts):
    """What a read found, as its account says it: Read 2 rooms and 1 scene."""
    said = ["%d %s%s" % (n, noun, "" if n == 1 else "s") for noun, n in counts]
    return "Read %s." % " and ".join(filter(None, (", ".join(said[:-1]), said[-1])))


def few(names):
    """Names on one line, a long list saying how many it leaves out."""
    return ", ".join(names[:5]) + (" and %d more" % (len(names) - 5) if len(names) > 5 else "")


def steady(said, had, steps, name=None):
    """What a service said, with each number that hardly moved left as it was.
    `steps` is one of `STEPS` for each name a number goes by, at any depth, a number
    called `value` going by the name of what it is the value of."""
    if isinstance(said, dict):
        had = had if isinstance(had, dict) else {}
        return {k: steady(v, had.get(k), steps, name if k == "value" else k) for k, v in said.items()}
    if isinstance(said, list):
        had = had if isinstance(had, list) and len(had) == len(said) else [None] * len(said)
        return [steady(v, was, steps, name) for v, was in zip(said, had)]
    is_now, was = number(said), number(had)
    if name in steps and is_now is not None and was is not None:
        least, share, *rise = steps[name]
        if rise and is_now > was:
            least = rise[0]
        return had if abs(is_now - was) < max(least, share * abs(was)) else said
    return said


def mirror(host, account, kind, rows, whole=True, steps=None):
    """Keep an account's rows of one kind as the service has them now. `rows` is
    what each says by the service's own id for it, a value left out being one the
    service did not give this time. What changed is written, a number once it moved by
    its step (`steady`), and the row of a thing the service no longer lists is
    deleted, unless the list was not the `whole` of it. Deletions go first: a room
    made again under another id is the room it was, once nothing else is.

    A row that was written after the read began, by a command or by another read,
    says something newer than this one was told, and stays as it is."""
    owner = path_of(account)
    held = {rec["id"]: rec for rec in every(host, kind, {"account": {"eq": owner}})}
    newer = {rid for rid, rec in held.items() if host.observed.parse_instant(rec["updatedAt"]) > account["began"]}
    listed = {row_id(host, account, kind, key): said for key, said in rows.items()}
    for rid in held if whole else ():
        if rid not in listed and rid not in newer:
            host.effects.delete(kind, rid)
    for rid, said in listed.items():
        have = props(held.get(rid))
        said = steady(clean(dict(said, account=owner)), have, steps or {})
        changed = {k: v for k, v in said.items() if not have or stored(have.get(k)) != v}
        if changed and rid not in newer:
            host.effects.put(kind, rid, properties=changed)


def out_of_reach(host, rows):
    """Say of some rows that what each mirrors gives no answer. They keep how it stood."""
    for row in rows:
        if props(row).get("reachable"):
            host.effects.patch(row["kind"], row["id"], properties={"reachable": False})


# ---- from its rows to the smart home -------------------------------------------------


def detail(key, name, value=None, unit=None, choices=None, least=None, most=None, settable=False, metric=None):
    """One of a device's `details`: something that only some devices say or take, by the
    `key` that never changes and the `name` people read. None for one that says nothing
    and takes nothing. A yes or no that can be set is on or off, and one that cannot is
    yes or no."""
    if isinstance(value, bool):
        value = ("off", "on")[value] if settable else ("no", "yes")[value]
        choices = ["off", "on"] if settable else None
    elif isinstance(value, (int, float)):
        value = ("%.3f" % value).rstrip("0").rstrip(".")
    if not value and not settable:
        return None
    said = dict(key=key, name=name, value=value or None, unit=unit, choices=choices, min=least, max=most,
                settable=settable or None, metric=metric)
    return {k: v for k, v in said.items() if v is not None}


def adapt(input, host, tell):
    """Hand one changed row to the smart home, whose `adopt` decides what its records
    are. `tell(row)` says what the row is there, as `adopt` takes it, and a row that
    is gone takes its records with it. What a device of an account that is only read
    would take is left out, as its row's `controllable` says."""
    change = input["envelope"]["change"]
    ref = "%s/%s" % (change["kind"], change["id"])
    row = at(host, ref)
    given = {"gone": [ref]} if row is None else dict(tell(row), account=path(props(row).get("account")))
    for device in given.get("devices") or []:
        details = [d for d in device.get("details") or [] if d]
        if not props(row).get("controllable"):
            device["controls"] = None
            details = [{k: v for k, v in d.items() if k not in ("settable", "min", "max")} for d in details]
        device.update(readAt=row["updatedAt"],
                      details=[d for d in details if d.get("value") or d.get("settable")] or None)
    return {"output": host.functions.call(ADOPT, given)}


# ---- from the smart home to the service ------------------------------------------------


def carry_out(input, host, service, set_row, run_scene=None, at_once=AT_ONCE):
    """Carry one command out and say on it how it ended.

    `set_row(account, row, asked)` sets one of the provider's devices, `asked` being
    the settings of each of its parts: those of SETTINGS, and any of its `details` by
    the key it has there. It answers what the row says from now on and why any part
    was refused, by the part. `run_scene(account, row)` runs one of the scenes the
    provider keeps. A service that cannot be reached at all is tried again until the
    command is too old."""
    rec = host.records.get(COMMAND, input["envelope"]["change"]["id"])
    p = props(rec)
    if p.get("status") != "pending" or rec.get("deletedAt"):
        return {"output": {"skipped": "it is settled already"}}
    until = host.observed.parse_instant(p.get("expiresAt"))
    try:
        if until and until < now():
            status, missed = "expired", ["%s could not be asked in time." % service]
        else:
            done, missed = _carry(input, host, p, until, set_row, run_scene, at_once)
            status = "done" if done else "failed"
    except Refused as e:
        status, missed = "failed", [str(e)]
    except Later as e:
        raise host.Temporary(str(e)) from None
    missed = clean(missed)
    host.effects.patch(COMMAND, rec["id"], properties={
        "status": status, "settledAt": host.observed.instant(now()), "error": " ".join(missed) or None})
    return {"output": {"status": status, "missed": missed}}


def _wanted(p):
    """What a command asks of each device, by the device's path."""
    out = {}
    for link in p.get("devices") or []:
        out.setdefault(path(link), {}).update({k: link[k] for k in SETTINGS if link.get(k) is not None})
    for one_more in p.get("settings") or []:
        out.setdefault(path(one_more.get("device")), {})[one_more.get("key")] = one_more.get("value")
    return out


def _takes(device, name, value):
    """Whether a device may be set so. Whoever wrote the command, a lock or a garage
    door is set to nothing here: only what the provider said may be set is."""
    p = props(device)
    if name in SETTINGS:
        return name.lower() in (p.get("controls") or [])
    entry = next((d for d in p.get("details") or [] if d["key"] == name), {})
    least, most, choices = entry.get("min"), entry.get("max"), entry.get("choices")
    if not entry.get("settable") or (choices and value not in choices):
        return False
    if least is None and most is None:
        return True
    value = number(value)
    return value is not None and (least is None or value >= least) and (most is None or value <= most)


def _standing(asked, later):
    """What is left to set of what a command asks of a device, `later` being what one
    after it does. Where the two differ the later one has the last word: a lamp shows a
    white or a colour, and one that is to be off is at no level."""
    looks, left = ("colorTemperature", "color"), {}
    for name, value in asked.items():
        alike = looks if name in looks else (name,)
        if any(also in later for also in alike) and later.get(name) != value:
            continue
        if later.get("on") is False and name in looks + ("brightness", "fanSpeed"):
            continue
        left[name] = value
    return left


def _carry(input, host, p, until, set_row, run_scene, at_once):
    """How many things of a command were done, and why each of the others was not."""
    owner = path(p.get("account"))
    account = next((a for a in (input.get("config") or {}).get("accounts") or [] if path_of(a) == owner), None)
    if account is None:
        raise Refused("The account it was for is gone.")
    if account["properties"].get("access") != "control":
        raise Refused("This account is only read. Set its Access to “Read and control” to have it carried out.")
    # A command that waited for the service may come after one that was asked for
    # later, or beside it, and the last word stands.
    newer = every(host, COMMAND, {
        "account": {"eq": owner}, "status": {"in": ["done", "pending"]},
        "expiresAt": {"gt": p["expiresAt"]}}) if until else []
    newer = sorted(map(props, newer), key=lambda command: command["expiresAt"])
    if p.get("scene"):
        scene = at(host, p["scene"])
        row = at(host, props(scene).get("providerRecord"))
        if row is None or run_scene is None or path(props(scene).get("account")) != owner:
            raise Refused("The scene is no longer one of this account's.")
        # A scene is asked for with what goes on top of it, which waits for its turn.
        if any(command["status"] == "done" for command in newer):
            raise Refused("Something else was set on this account before the scene could run.")
        run_scene(account, row)
        return 1, []
    if any(command.get("scene") and command["status"] == "done" for command in newer):
        # What a service's own scene sets, it does not say.
        raise Refused("A scene was run on this account before this could be set.")
    later = [_wanted(command) for command in newer]
    rows, missed = {}, []
    for ref, wanted in _wanted(p).items():
        device = at(host, ref)
        name = props(device).get("name") or ref
        mine = path(props(device).get("account")) == owner
        row = at(host, props(device).get("providerRecord")) if mine else None
        given = {k: v for k, v in wanted.items() if _takes(device, k, v)}
        left = functools.reduce(_standing, (one.get(ref) or {} for one in later), given)
        if row is None:
            missed.append("%s is not one of this account's devices." % name)
        elif not given:
            missed.append("%s does not take that." % name)
        elif not left:
            missed.append("%s was set again before this could reach it." % name)
        else:
            _, asked, names = rows.setdefault(path_of(row), (row, {}, {}))
            part = props(device).get("part") or ""
            asked[part], names[part] = left, name
    done, silent = 0, None
    answers = together(lambda item: set_row(account, item[0], item[1]), rows.values(), at_once)
    for (row, asked, names), answer in zip(rows.values(), answers):
        if isinstance(answer, (Refused, Later)):
            silent = silent or (answer if isinstance(answer, Later) else None)
            missed += ["%s: %s" % (name, answer) for name in names.values()]
            continue
        said, refused = answer
        changed = {k: v for k, v in clean(said).items() if stored(props(row).get(k)) != v}
        if changed:
            host.effects.patch(row["kind"], row["id"], properties=changed)
        missed += ["%s: %s" % (names[part], why) for part, why in refused.items()]
        done += len(asked) - len(refused)
    if silent and not done:
        raise silent
    return done, missed
