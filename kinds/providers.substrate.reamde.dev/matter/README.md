# The Matter bundle

Package `providers.substrate.reamde.dev/matter`: reads what speaks
[Matter](https://csa-iot.org/all-solutions/matter/) and sets it, without its
maker's cloud. That is a lamp, a plug or a blind on Wi-Fi, a sensor in a Thread
network, or a bridge with fifty devices behind it, whoever makes them. It
speaks to each one directly, in your own network. It fills the smart home,
`substrate.reamde.dev/smarthome`, which it requires: look at your devices, set
them and automate them there ([the smart home](../../../docs/smart-home.md)).

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

A Matter device takes **several apps at once**, at least five. It stays in
Apple Home, Google Home or whichever app has it now, and Substrate is one more.

## Operator setup

The server has to be in your home's network, or have a route into it.

**An entry in the allowlist.** A device is at a private address, and the
sandbox's connect gate refuses a function body's connect to one unless the
server lists it in `SUBSTRATE_SANDBOX_EGRESS_ALLOW`
([configuration](../../../docs/operations.md#configuration)). List the
addresses or, since a device may be given another, the networks they are in:

```bash
SUBSTRATE_SANDBOX_EGRESS_ALLOW=192.168.1.0/24,fd12:3456:789a:1::/64
```

The server reads the variable once, so restart it after setting it. Without the
entry the account says that the sandbox blocked the connection.

**A route to your Thread network**, for a device that is in one. A Thread
border router, which a HomePod and an Apple TV can be, announces a route to the
network it is on, so put the server on the same network, with IPv6 on. A
container needs IPv6 as well, or the host's network. A Linux server whose
kernel handles router advertisements ignores this route until
`net.ipv6.conf.<interface>.accept_ra_rt_info_max_plen` is 64.

## Set it up

1. Add the device to another app if it is new. That is what gives it your Wi-Fi
   or puts it in your Thread network. It takes Bluetooth, which Substrate does
   not have.
2. Turn on its pairing mode in an app that has it. The app shows a code of
   eleven digits, which is good for one pairing and lasts between three and
   fifteen minutes.
3. Find its address. While the code lasts, `dns-sd -Z _matterc._udp` on a Mac
   lists the device with its port and its host name, and
   `dns-sd -G v4v6 <host name>` gives the address. On Linux,
   `avahi-browse -rt _matterc._udp` gives all three. Your router lists one on
   Wi-Fi too.
4. Add the package and create a `providers.substrate.reamde.dev/matter/account`
   with that address, and with the port where it is not 5540. One account is
   one device, or one bridge with all that is behind it.
5. Type the code into the account's **Pairing code**. The two are paired within
   seconds, the code is taken off the account, and the first read starts.
6. Set the account's **Access** to **Read and control** to let Substrate set
   it. Until then it reads it and refuses to set anything.

Where each app has the pairing mode, in the settings of the device. A new
version of one may call it something else:

| App | What to choose |
| --- | --- |
| Apple Home | **Turn On Pairing Mode** |
| [Google Home](https://support.google.com/googlehome/answer/13127223) | **Linked Matter apps & services**, **Link apps & services**, then **Use pairing code** |
| Alexa | **Other Assistants and Apps** |
| SmartThings | **Share with other services**, then **Share device** |
| [Home Assistant](https://www.home-assistant.io/integrations/matter/#sharing-a-device-across-platforms) | **Share device** |

The maker's own app may have it too, and for a bridge that no other app has yet
it is the place to look. The code printed on a device works only while no app
has it.

If the address changes later, put the new one on the account. The pairing
stays. To pair again, type a new code. The device then lets go of the account's
first pairing.

Substrate does not check that a device is certified.

**To give it back**, choose **Unpair** in the account's menu, or set the
account's `unpair` to `now`. The device forgets the account and stays in your
other apps. Its devices stay here as offline until you delete the account.
Unpair before you delete it: deleting it tells the device nothing, and one of
its places for an app stays taken. Home Assistant can free it: its **Manage
fabrics** lists the account as Substrate. Resetting the device frees all of
them.

A device that has forgotten the account already, because it was reset or another
app removed the account, says what any other device at the address would: that it
does not know the account. Unpair says so and changes nothing. If the address is
right, you can delete the account.

## What it reads

One session reads everything there is, and the smart home gets a device for
each lamp, switch, outlet, blind, fan, purifier, thermostat, speaker, robot
vacuum, lock, door or appliance. A power strip is one for each socket. A sensor
goes with the device it is in, and one that has nothing but sensors is one
device, or a second where two of its sensors measure the same.

- **How it stands** is on the device: on or off, brightness, white and colour,
  how far open, fan speed, temperature, humidity, light, motion, dust, carbon
  dioxide, power and battery.
- **What only some have** is in the device's details, under a readable name: a
  thermostat's mode and what it is set to, what a robot is doing and what is
  wrong with it, what is left of a filter, a plug's voltage.
- **Rooms** come from a bridge that lists them, as a Hue Bridge does. Any other
  device is put in the room its name says, and you put the rest in one here.
- **Names** come from the device or its bridge. A name given in another app
  mostly stays there, so name the account: a device without a name of its own
  is called what the account is.
- **A device that cannot be read** shows as offline, with how it stood last:
  its bridge has no answer from it, or the account can no longer reach the
  device.
- **A camera** says that it is one. Its picture is not read.

A device tells of a change as it happens only while a session is open, and a
function ends within a minute. So a door that was opened and closed between two
reads is not seen, and neither is the press of a button. What Substrate sets
shows at once.

Each read wakes a device that runs on a battery, so choose **Every hour** for
one. A read waits ten seconds for an answer. One that sleeps for longer than
that shows as offline until a read finds it awake.

A sort of device or a value that is missing is a line in the tables of
`matter_api.py`, in `bundle.yaml`.

## What it sets

On and off, brightness, white, colour, how far open and fan speed. Of the
details it sets a mode, what a room is heated or cooled to, how a robot cleans,
a speaker's volume, and a blind's slats.

Locks, garage doors, gates, valves, water heaters, ovens and other appliances
are read and never set. A bridge's own scenes are not read.

## What it was tried with

The tests stand in for a bridge with a dozen devices, down to its messages and
certificates. A bridge made with
[matter.js](https://www.npmjs.com/package/@matter/main) was paired with, read,
set and unpaired by hand. What each device becomes was held to Home Assistant's
[146 recorded devices](https://github.com/home-assistant/core/tree/dev/tests/components/matter/fixtures/nodes).
None of it has run against a real device yet.
