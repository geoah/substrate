"""What a Hue Bridge says of a home, and how its lamps are set, whichever way it is
reached: in the owner's own network or through Hue's cloud. The bundles of both
hold this text, written there by kinds/substrate.reamde.dev/smarthome/src/embed.py.

A bridge describes a home as resources that name each other (CLIP v2,
developers.meethue.com): a device has services, such as a lamp's `light` or a
sensor's `motion`, and a room has devices. One request reads them all, and a row
keeps a device's services in Hue's own words."""

import copy

from colors import hex_of, xy_of
from homesync import (SETTINGS, STEPS, Later, Refused, at, detail, mirror, path, path_of, props, request, row_id,
                      tally)

DEVICE = "providers.substrate.reamde.dev/hue/device"
ROOM = "providers.substrate.reamde.dev/hue/room"
SCENE = "providers.substrate.reamde.dev/hue/scene"

# How many lamps are set at once. A bridge takes about ten changes a second, and
# refuses a fourth request while it answers three.
AT_ONCE = 2

# How far a reading moves before a row says so. Hue counts light by its logarithm:
# 800 of it is a fifth more or less. A battery that has rested reads a dozen points
# higher for a while, so only a rise past that is a new one.
MOVES = {"temperature": STEPS["temperature"], "light_level": (800, 0), "battery_level": (1, 0, 15)}

# What a device is, by the first service it has of these. Whatever has a lamp is
# one light for each.
SORTS = (
    ("bridge", "hub"), ("camera_motion", "camera"), ("speaker", "media"), ("motion", "sensor"),
    ("contact", "sensor"), ("temperature", "sensor"), ("light_level", "sensor"), ("button", "button"),
    ("relative_rotary", "button"),
)
# What was done to a button, once it is over.
PRESSES = {"short_release": "press", "long_release": "long press", "double_short_release": "double press"}
TURNS = {"clock_wise": "turn right", "counter_clock_wise": "turn left"}


# ---- asking the bridge ---------------------------------------------------------


def call(conf, method, where, body=None):
    """What the bridge answered, and what it said went wrong, in its words. `conf` is
    how it is reached: the `service` as a sentence names it, the `base` of its
    address, the `headers` it takes, the `certificate` it is known by where it signs
    its own, and what to say where it takes the key no more, `stranger`."""
    status, said = request(conf["service"], method, conf["base"] + where, conf["headers"], body,
                           conf.get("certificate"))
    if status in (401, 403):
        # The key may be what was refused, and only connecting again makes another.
        raise Refused(conf["stranger"], applicationKey=None)
    if isinstance(said, list):
        # The first version of the API, which makes the key.
        wrong = [str((e.get("error") or {}).get("description")) for e in said if "error" in e]
        said = {"data": said if not wrong else []}
    else:
        wrong = [str(e.get("description")) for e in said.get("errors") or []]
    if status >= 400 or (wrong and not said.get("data")):
        raise Refused("The Hue Bridge answered “%s”." % (" ".join(wrong) or "HTTP %d" % status))
    return said.get("data") or [], " ".join(wrong)


def key_of(made):
    """The key in what a bridge answers to being asked for one."""
    return next((e["success"].get("username") for e in made if e.get("success")), None)


def signed_in(account):
    """Whether there is a bridge to read: an account that is not connected yet has no
    key."""
    return bool(account["properties"].get("applicationKey"))


# ---- reading an account --------------------------------------------------------


def kept(service):
    """What a row keeps of a service: how it stands and what it takes. The rest is
    how a lamp behaves when the power comes back, its colour gamut, and when a
    reading was last sent, which changes with every one."""
    kind, said = service["type"], {name: service[name] for name in ("enabled",) if name in service}
    if kind == "light":
        said = {name: service[name] for name in ("service_id", "on", "dimming", "color_temperature") if name in service}
        if service.get("color"):
            said["color"] = {"xy": service["color"].get("xy")}
        effects = service.get("effects") or {}
        if effects.get("effect_values"):
            said["effects"] = {"status": effects.get("status"), "effect_values": effects["effect_values"]}
    elif kind in ("motion", "camera_motion"):
        report = (service.get("motion") or {}).get("motion_report") or {}
        said.update(motion=report.get("motion"), changed=report.get("changed"))
        if service.get("sensitivity"):
            said["sensitivity"] = {k: service["sensitivity"].get(k) for k in ("sensitivity", "sensitivity_max")}
    elif kind == "contact":
        report = service.get("contact_report") or {}
        said.update(state=report.get("state"), changed=report.get("changed"))
    elif kind == "tamper":
        said["tampered"] = any(r.get("state") == "tampered" for r in service.get("tamper_reports") or [])
    elif kind == "temperature":
        said["temperature"] = ((service.get("temperature") or {}).get("temperature_report") or {}).get("temperature")
    elif kind == "light_level":
        said["light_level"] = ((service.get("light") or {}).get("light_level_report") or {}).get("light_level")
    elif kind == "button":
        button = service.get("button") or {}
        said.update(button.get("button_report") or {}, control_id=(service.get("metadata") or {}).get("control_id"))
    elif kind == "relative_rotary":
        report = (service.get("relative_rotary") or {}).get("rotary_report") or {}
        said.update(updated=report.get("updated"), direction=(report.get("rotation") or {}).get("direction"))
    elif kind == "device_power":
        said.update(service.get("power_state") or {})
    elif kind == "zigbee_connectivity":
        said["status"] = service.get("status")
    elif kind == "bridge":
        said["time_zone"] = (service.get("time_zone") or {}).get("time_zone")
    elif kind != "speaker":
        return None
    return dict(said, id=service["id"])


def read(host, account, conf):
    """Mirror the bridge's rooms, zones, scenes and devices."""
    listed, wrong = call(conf, "GET", "/clip/v2/resource")
    if wrong or not listed:
        # A lamp left out of the answer would be taken for one that is gone.
        raise Later("The Hue Bridge did not say all it has: %s." % (wrong or "its list is empty"))
    found = {}
    for resource in listed:
        found.setdefault(resource["type"], {})[resource["id"]] = resource

    def of(kind):
        return found.get(kind) or {}

    def room_ref(rid):
        known = rid in of("room") or rid in of("zone")
        return "%s/%s" % (ROOM, row_id(host, account, ROOM, rid)) if known else None

    rooms = {rid: {"roomId": rid, "name": room["metadata"].get("name"), "zone": kind == "zone"}
             for kind in ("room", "zone") for rid, room in of(kind).items()}
    inside = {child["rid"]: rid for rid, room in of("room").items() for child in room.get("children") or []}
    scenes = {rid: {"sceneId": rid, "name": scene["metadata"].get("name"), "smart": kind == "smart_scene",
                    "room": room_ref((scene.get("group") or {}).get("rid"))}
              for kind in ("scene", "smart_scene") for rid, scene in of(kind).items()}
    devices = {}
    for rid, device in of("device").items():
        about, services = device.get("product_data") or {}, {}
        for link_ in device.get("services") or []:
            service = of(link_["rtype"]).get(link_["rid"])
            said = kept(service) if service else None
            if said:
                services.setdefault(link_["rtype"], []).append(said)
        devices[rid] = {
            "deviceId": rid, "name": device["metadata"].get("name"), "archetype": device["metadata"].get("archetype"),
            "productName": about.get("product_name"), "modelId": about.get("model_id"),
            "manufacturerName": about.get("manufacturer_name"), "room": room_ref(inside.get(rid)),
            "services": services, "controllable": account["properties"].get("access") == "control",
        }
    mirror(host, account, ROOM, rooms)
    mirror(host, account, DEVICE, devices, steps=MOVES)
    mirror(host, account, SCENE, scenes)
    return tally(("device", len(devices)), ("room", len(of("room"))), ("zone", len(of("zone"))), ("scene", len(scenes)))


# ---- what a row is in the smart home -----------------------------------------------


def lamps(services):
    """A device's lights by the part of it each is: "" where there is one alone."""
    lights = sorted((services or {}).get("light") or [], key=lambda light: (light.get("service_id") or 0, light["id"]))
    return {"" if len(lights) == 1 else str(n): light for n, light in enumerate(lights, 1)}


def stands(light):
    """How a light stands, in the smart home's words. It shows a white or a colour,
    never both."""
    white = light.get("color_temperature") or {}
    mirek = white.get("mirek") if white.get("mirek_valid") is not False else None
    level = (light.get("dimming") or {}).get("brightness")
    return {
        "on": (light.get("on") or {}).get("on"), "brightness": None if level is None else round(level),
        "colorTemperature": round(100000 / mirek) * 10 if mirek else None,
        "color": None if mirek else hex_of((light.get("color") or {}).get("xy")),
    }


def first(services, kind):
    """The first service of a kind, and an empty one where there is none."""
    return ((services or {}).get(kind) or [{}])[0]


def senses(host, services):
    """What a device's sensors read and what was last done to its buttons. One that is
    switched off reads nothing."""
    quantity = host.observed.quantity

    def reads(kind, name):
        service = first(services, kind)
        return service.get(name) if service.get("enabled") is not False else None

    level, state = reads("light_level", "light_level"), reads("contact", "state")
    motion = "motion" if services.get("motion") else "camera_motion"
    buttons = services.get("button") or []
    done = [(b.get("updated"), ("button %s " % b.get("control_id") if len(buttons) > 1 else "") + PRESSES[b["event"]])
            for b in buttons if b.get("event") in PRESSES]
    done += [(r.get("updated"), TURNS[r["direction"]]) for r in services.get("relative_rotary") or []
             if r.get("direction") in TURNS]
    last = max((d for d in done if d[0]), default=(None, None))
    return {
        "motion": reads(motion, "motion"), "open": None if state is None else state == "no_contact",
        "temperature": quantity(reads("temperature", "temperature"), "Cel"),
        # Hue gives 10,000 times the logarithm of the lux, plus one.
        "illuminance": quantity(None if level is None else round(10 ** ((level - 1) / 10000)), "lx"),
        "battery": first(services, "device_power").get("battery_level"),
        "event": last[1], "eventAt": last[0],
        "at": {"motion": reads(motion, "changed"), "open": reads("contact", "changed")},
        "details": [
            detail("detecting", "Motion detection", first(services, motion).get("enabled"), settable=True)
            if services.get(motion) else None,
            detail("sensitivity", "Motion sensitivity", (reads(motion, "sensitivity") or {}).get("sensitivity"), least=0,
                   most=(reads(motion, "sensitivity") or {}).get("sensitivity_max"), settable=True)
            if reads(motion, "sensitivity") else None,
            detail("tampered", "Tampered with", first(services, "tamper").get("tampered")),
        ],
    }


def effect_of(light):
    """The effect a lamp plays and the ones it has, such as candle. Hue calls none of
    them no_effect."""
    effects = light.get("effects")
    if not effects:
        return None
    return detail("effect", "Effect", str(effects.get("status") or "no_effect").replace("no_effect", "none"),
                  choices=[name.replace("no_effect", "none") for name in effects["effect_values"]], settable=True)


def tell(host, row):
    """What a row is in the smart home. The bridge has no name for its home, so it is
    the one home there is here. Where several bridges are connected each is another
    place, called what its account is."""
    ref, p, home = path_of(row), props(row), path(props(row).get("account"))
    several = len(host.records.list([DEVICE], where={"archetype": {"prefix": "bridge_"}}, first=2).get("records") or []) > 1
    said = {"homes": [{"providerRecord": home, "only": True,
                       "name": props(at(host, home)).get("displayName") if several else None}]}
    if row["kind"] == ROOM:
        return {} if p.get("zone") else dict(said, rooms=[{"providerRecord": ref, "name": p.get("name"), "home": home}])
    room = at(host, p.get("room"))
    room_ref = path_of(room) if room is not None and not props(room).get("zone") else None
    if room_ref:
        said["rooms"] = [{"providerRecord": room_ref, "name": props(room).get("name"), "home": home}]
    name = p.get("name") or p.get("productName") or "Hue device"
    if row["kind"] == SCENE:
        if room is not None and not room_ref:
            name = "%s (%s)" % (name, props(room).get("name"))
        return dict(said, scenes=[{"providerRecord": ref, "name": name, "room": room_ref}])

    services = p.get("services") or {}
    said["homes"][0]["timezone"] = first(services, "bridge").get("time_zone")
    link_ = first(services, "zigbee_connectivity").get("status")
    base = {
        "providerRecord": ref, "name": name, "room": room_ref, "manufacturer": p.get("manufacturerName"),
        "model": p.get("productName") or p.get("modelId"),
        "online": link_ in ("connected", "unidirectional_incoming") if link_ else None,
    }
    devices = []
    for part, light in lamps(services).items():
        devices.append(dict(
            base, **(stands(light)), part=part or None, name="%s %s" % (name, part) if part else name,
            category="outlet" if p.get("archetype") == "plug" else "light", details=[effect_of(light)],
            controls=["on"] + [control for control, field in (
                ("brightness", "dimming"), ("colortemperature", "color_temperature"), ("color", "color"))
                if field in light]))
    if not devices:
        devices = [dict(base, category=next((what for kind, what in SORTS if services.get(kind)), "other"), details=[])]
    sensed = senses(host, services)
    sensed["details"] = devices[0]["details"] + sensed["details"]
    devices[0].update(sensed)
    return dict(said, devices=devices)


# ---- setting a device ------------------------------------------------------------


def wants(light, asked):
    """What a light is asked to be, as the bridge takes it."""
    out = {}
    if "on" in asked:
        out["on"] = {"on": asked["on"]}
    if "brightness" in asked:
        out["dimming"] = {"brightness": asked["brightness"]}
    if "color" in asked:
        out["color"] = {"xy": xy_of(asked["color"])}
    elif "colorTemperature" in asked:
        takes = (light.get("color_temperature") or {}).get("mirek_schema") or {}
        out["color_temperature"] = {"mirek": min(max(
            round(1000000 / asked["colorTemperature"]), takes.get("mirek_minimum") or 153),
            takes.get("mirek_maximum") or 500)}
    if "effect" in asked:
        out["effects"] = {"effect": asked["effect"].replace("none", "no_effect")}
    return out


def lamp(conf, light, asked):
    """Set one light, and write into it what the bridge says of it from now on."""
    if light is None:
        raise Refused("The Hue Bridge no longer has it.")
    body = wants(light, asked)
    _, wrong = call(conf, "PUT", "/clip/v2/resource/light/" + light["id"], body)
    if "communication" in wrong:
        raise Refused("The Hue Bridge cannot reach it. It may be switched off at the wall.")
    if "color" in body and "color_temperature" in light:
        # In a colour it shows no white.
        body["color_temperature"] = {"mirek": None, "mirek_valid": False}
    elif "color_temperature" in body:
        body["color_temperature"]["mirek_valid"] = True
    if "effects" in body:
        body["effects"] = {"status": body["effects"]["effect"]}
    for name, value in body.items():
        light[name] = dict(light.get(name) or {}, **value)


def sensor(conf, services, asked):
    """Set how a device looks for motion."""
    kind = "motion" if services.get("motion") else "camera_motion"
    service, body = first(services, kind), {}
    if "detecting" in asked:
        body["enabled"] = asked["detecting"] == "on"
    if "sensitivity" in asked:
        body["sensitivity"] = {"sensitivity": int(float(asked["sensitivity"]))}
    if body:
        call(conf, "PUT", "/clip/v2/resource/%s/%s" % (kind, service["id"]), body)
        for name, value in body.items():
            service[name] = dict(service.get(name) or {}, **value) if isinstance(value, dict) else value


def set_row(conf, row, asked):
    """Set the parts of one device, as homesync's `carry_out` asks."""
    services, refused = copy.deepcopy(props(row).get("services") or {}), {}
    lights = lamps(services)
    for part, wanted in sorted(asked.items()):
        try:
            if any(name in wanted for name in SETTINGS + ("effect",)):
                lamp(conf, lights.get(part), wanted)
            sensor(conf, services, wanted)
        except Refused as e:
            if len(asked) == 1:
                raise
            refused[part] = str(e)
    return {"services": services}, refused


def run_scene(conf, row):
    p = props(row)
    call(conf, "PUT", "/clip/v2/resource/%s/%s" % ("smart_scene" if p.get("smart") else "scene", p["sceneId"]),
         {"recall": {"action": "activate" if p.get("smart") else "active"}})
