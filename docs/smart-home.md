# The smart home

Your lamps, blinds, switches, sensors and air purifiers are records here,
whoever makes them: one list of rooms and devices, what each has read over
time, scenes that set several makers' devices at once, automations, and three
tools your assistant can use. The kinds are one
[catalogue](builtin-kinds.md#substratereamdedevsmarthome-a-well-known-catalogue),
`substrate.reamde.dev/smarthome`, and a provider for each maker or standard
fills it.

| Provider | Brings | Reached through | Signs in with |
| --- | --- | --- | --- |
| [Philips Hue](../kinds/providers.substrate.reamde.dev/hue/README.md) | lamps, plugs, sensors, switches, rooms and scenes | the Hue Bridge, in your own network | a press of the bridge's button |
| [Philips Hue cloud](../kinds/providers.substrate.reamde.dev/huecloud/README.md) | the same | Hue's cloud | your Hue account |
| [UniFi](../kinds/providers.substrate.reamde.dev/unifi/README.md) | UniFi Protect's sensors, cameras, doorbells, floodlights, chimes and relays | the UniFi console, in your own network | an API key you make on it |
| [Matter](../kinds/providers.substrate.reamde.dev/matter/README.md) | whatever speaks Matter: lamps, plugs, blinds, thermostats, sensors, robot vacuums, and bridges with all that is behind them | each device or bridge, in your own network, over Wi-Fi or Thread | the pairing code that an app which has it shows |
| [HomeKit](../kinds/providers.substrate.reamde.dev/homekit/README.md) | whatever works with Apple Home, such as an Airversa air purifier | each accessory or bridge, in your own network, over Wi-Fi or Thread | the setup code printed on it |
| [SwitchBot](../kinds/providers.substrate.reamde.dev/switchbot/README.md) | blinds, curtains, switches, lamps, sensors and scenes | SwitchBot's cloud | a token and a secret key from its app |
| [Aqara](../kinds/providers.substrate.reamde.dev/aqara/README.md) | wall switches, plugs, lamps, sensors, rooms and scenes | Aqara's cloud | a project's keys and a code Aqara sends you |

None of them needs Apple Home or Home Assistant. Devices stay in the apps that
have them, but for the HomeKit ones: an accessory takes one app at a time, so
it leaves Apple Home.

## Which provider for a device

- **Its maker's own**, where there is one. It knows the most: the Hue Bridge
  says when a button was pressed and runs its scenes, which its Matter side
  does not.
- **Matter**, for any other device with the Matter logo.
- **HomeKit**, for one that works with Apple Home and speaks nothing else.

Connect each device one way. A SwitchBot hub that is here through SwitchBot's
cloud and through Matter has each of its blinds here twice.

Hue, UniFi, Matter and HomeKit are reached in your own network. The server has
to be in it or have a route into it, and its operator lists the addresses in
[`SUBSTRATE_SANDBOX_EGRESS_ALLOW`](operations.md#configuration). A server
somewhere else uses Philips Hue cloud, SwitchBot and Aqara.

## Connect one

1. Add its provider, which adds the catalogue first. In the console that is
   **Providers**, and over the CLI:

   ```bash
   substratectl add providers.substrate.reamde.dev/hue
   ```

2. Sign in as the provider's README in the table says. The first read then
   fills your rooms and devices.
3. Set the account's **Access** to **Read and control** to let Substrate set
   the devices. It starts at **Read only**, and until you change it nothing
   here can switch anything.

An account in your own network is read every five minutes and one in a cloud
every 15, or as often as its **Sync frequency** says. What Substrate sets shows
at once. What somebody switches on the wall or in the maker's app shows at the
next read.

## Homes, rooms and devices

A **room** is one record, however many makers have one of that name: a Hue
*Living room* and an Aqara *Living room* are the same room. Two rooms that one
maker has under one name stay two. You may rename a room, give it a floor, or
add rooms of your own.

Hue, Aqara and some Matter bridges say what room a device is in. Any other
device is put in the room that its name holds, so a *Kitchen sensor* goes to
the *Kitchen*, also when you add that room later. Put the rest in one
yourself, and they stay there.

A **device** is one thing that is switched, moved or read by itself, so a wall
switch with two rockers is two devices. Its name, category and room follow its
maker's app until you change one here. That one is yours from then on.

How a device stands (`on`, `brightness`, `position`, `temperature` and the
rest) is what its provider last said. Only the provider writes it, so writing
`on` yourself is refused rather than ignored. In the console, the tabs of the
**Devices** collection show it: **By room**, **Lights**, **Blinds** and so on.
`controls` lists what can be set on a device. It is empty on a sensor, and on
every device of an account that is read only.

What only some makers' devices say or take is under **Everything else**
(`details`): what is left of a purifier's filter, a camera's status light, what
a robot vacuum is doing. Each entry has a name, how it stands and its unit, and
says whether you can set it and to what.

A **home** holds rooms, and says by which clock and which sun its automations
run. Set its `timezone`, `latitude` and `longitude` if a provider did not.
Makers that know one home each share yours. Two homes of one maker, such as two
Hue Bridges, stay two: if they are one place, [merge](projection.md#merges)
them.

## What they read over time

Each reading is kept as an [observation](observations.md), for good. The page
of a room and of a device shows the last day of it.

| Kept of the room | Metric | Kept of the device | Metric |
| --- | --- | --- | --- |
| Temperature | `environment/air_temperature` | On or off | `smarthome/switched` |
| Humidity | `environment/relative_humidity` | Door or window open | `smarthome/opening` |
| Light level | `environment/illuminance` | Reachable | `smarthome/connection` |
| Fine dust | `environment/pm25` | Power | `environment/power` |
| Carbon dioxide | `environment/carbon_dioxide` | Battery | `smarthome/battery` |
| Motion | `smarthome/motion` | Brightness | `smarthome/brightness` |
| Water leak | `smarthome/leak` | How far open a blind is | `smarthome/position` |
| Smoke or gas alarm | `smarthome/smoke` | Fan speed | `smarthome/fan_speed` |
| | | A press, a ring | `smarthome/event` |

- **A reading is written when it changes**, and stands until the next one. A
  number that hardly moved is not a change: a temperature has to move by 0.2
  °C, humidity by two points, power by a tenth.
- **What happened between two reads** is missed, such as a door that was opened
  and closed again, unless its maker says when it last happened. Hue and UniFi
  do, so those are kept to the second.
- **While a device cannot be reached** nothing is kept of it but that.
- **A sensor in no room** has its readings kept of itself.
- **To keep less**, delete the metric. The history written so far stays.

[Reading observations](observations.md#reading) says how to ask for them, over
the API and by an agent.

## Set your devices

Ask your assistant, or call the functions yourself. Adding the catalogue is all
an agent with [offered tools](agents.md#offered-functions) needs.

| Tool | Function | What it does |
| --- | --- | --- |
| `control_devices` | `substrate.reamde.dev/smarthome/controldevices` | Sets devices named by name, by room, by floor or by category |
| `run_scene` | `substrate.reamde.dev/smarthome/runscene` | Runs a scene, a maker's or yours |
| `home_status` | `substrate.reamde.dev/smarthome/homestatus` | Says how every device stands, when each automation runs next, and what went wrong in the last day |

```bash
substratectl function call substrate.reamde.dev/smarthome/controldevices \
  --input '{"rooms": ["Living room"], "category": "light", "brightness": 40}'
```

The settings are `on`, `brightness` (1 to 100), `colorTemperature` (kelvin),
`color` (`#rrggbb`), `position` (0 closed, 100 open) and `fanSpeed` (0 to 100).
What only some devices take goes into `settings`, by the name the device has
for it:

```bash
substratectl function call substrate.reamde.dev/smarthome/controldevices \
  --input '{"devices": ["Bedroom purifier"], "settings": {"mode": "automatic"}}'
```

Each says how the device is to end up. None switches it over, so asking twice
changes nothing more. A room's devices that cannot take a setting are left
alone, and a name that fits two devices is refused with both of them named.

The answer lists what was asked for. The devices follow within seconds, and
`home_status` says if one did not.

## Scenes

A scene that a maker's app keeps is here under its own name, and the maker runs
it, whole. A scene of yours lists devices, of any maker, and what each is to
be:

```yaml
kind: substrate.reamde.dev/smarthome/scene
data:
  properties:
    name: Movie night
    devices:
      - ref: substrate.reamde.dev/smarthome/device/smarthome-5f0c1d2e
        brightness: 15
      - ref: substrate.reamde.dev/smarthome/device/smarthome-93ab4c5d
        position: 0
    settings:
      - device: substrate.reamde.dev/smarthome/device/smarthome-71e8f9a0
        name: Mode
        value: sleep
```

`substratectl apply -f scene.yaml` creates it. `home_status` gives each
device's id, and what it takes beside the common settings.

## Automations

An automation starts by the clock, by the sun or by a device, and then runs a
scene, sets devices, or both:

```yaml
kind: substrate.reamde.dev/smarthome/automation
data:
  properties:
    name: Blinds down after sunset
    starts: sunset
    offset: 15
    devices:
      - ref: substrate.reamde.dev/smarthome/device/smarthome-93ab4c5d
        position: 0
---
kind: substrate.reamde.dev/smarthome/automation
data:
  properties:
    name: Clean the air
    starts: device
    device: substrate.reamde.dev/smarthome/device/smarthome-71e8f9a0
    reading: pm25
    above: 35
    devices:
      - ref: substrate.reamde.dev/smarthome/device/smarthome-71e8f9a0
        "on": true
```

| `starts` | Also give it |
| --- | --- |
| `time` | `time`, as `HH:MM` in the home's time zone |
| `sunrise`, `sunset` | `offset`, in minutes, if it is to run before or after |
| `device` | `device`, `reading`, and what starts it: `becomes` for a yes or no, `above` or `below` for a number |

To watch something under **Everything else**, make `reading` `other` and give
its name in `detail`. Where that is a word, `equals` is the word that starts
the automation.

`days` holds it to some days of the week, such as `[mon, tue]`, `once` turns it
off after one run, and `enabled` turns it off. `nextRunAt` says when it runs
next. One that cannot run as it stands says why in `problem`, such as a home
without a position or a lamp whose account is only read.

- **One that watches a device** starts when the reading passes its bound, once.
  Air that stays dusty does not start it again, so you may switch the purifier
  off. It is as quick as the device's provider is read, which is every five or
  15 minutes unless you choose otherwise.
- **One whose time passed while the server was off** is not run more than ten
  minutes late.

## How a request reaches a device

A tool, a scene and an automation all write a
`substrate.reamde.dev/smarthome/command`, one for each account whose devices
are asked for. That account's provider carries it out and says on it how it
ended
([decision 0375](decisions/0375-the-smart-home-asks-a-provider-through-a-queued-command.md)):

| `status` | Meaning |
| --- | --- |
| `pending` | The provider has not answered. If it cannot be reached it is tried again. |
| `done` | It is set. `error` names any device that was not. |
| `failed` | Nothing was set, and `error` says why. |
| `expired` | Nobody could carry it out within ten minutes, so it is too late. |

A request that had to wait leaves out what was asked for otherwise since, so a
lamp you switched off in the meantime stays off.

No provider sets a lock, a garage door or a valve, whatever an account allows.
An assistant that misunderstood you could let somebody in. A scene kept in a
maker's app is the one way around that: it runs whole, and the maker does not
say what is in it. Keep doors out of the scenes of an account that is **Read
and control**.

To approve what your assistant asks for before it happens, write a
[policy](agents.md#the-policy-door) on the kind. Each request is then a card in
the chat with **Add it** and **Dismiss**, one for each account whose devices
were asked for. One you add after ten minutes expires:

```yaml
kind: substrate.reamde.dev/core/recordpatchpolicy
metadata:
  id: ask-before-switching
data:
  properties:
    selector:
      kinds:
        - substrate.reamde.dev/smarthome/command
    action: gate
```

## Add another device or maker

Most makers need no package of their own. A new device that speaks Matter or
HomeKit is one more account of that provider. Where its provider does not know
what sort of thing it is, or leaves out something it says, that is a line in
the tables of the provider's module, in its `bundle.yaml`.

A provider for a service that speaks neither is a package that requires
`substrate.reamde.dev/smarthome` and does four things:

1. It mirrors the maker's devices under kinds of its own.
2. It hands each of those rows, as it changes, to the function
   `substrate.reamde.dev/smarthome/adopt`, which decides what room and device
   they are and keeps what they read. It writes no record of the catalogue
   itself. What the catalogue has no property for goes into `details`, with a
   name people read, and is then shown, set and watched like the rest.
3. It has a trigger on new `command` records of its own accounts, carries each
   one out, and ends it as `done`, `failed` or `expired`.
4. Its account kind has `access`, and it refuses a command for an account that
   is `read`.

The seven providers above share the Python that does this,
[`homesync.py`](../kinds/substrate.reamde.dev/smarthome/src/homesync.py). A
bundle cannot import another bundle's module, so each holds a copy, which
[`embed.py`](../kinds/substrate.reamde.dev/smarthome/src/embed.py) writes.
