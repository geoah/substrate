# The HomeKit bundle

Package `providers.substrate.reamde.dev/homekit`: reads what works with Apple
Home and sets it, without its maker's cloud. That is a plug, a lamp or a blind
on Wi-Fi, an air purifier in a Thread network, or a bridge with fifty devices
behind it. It speaks the
[HomeKit Accessory Protocol](https://developer.apple.com/homekit/) to each one
directly, in your own network. It fills the smart home,
`substrate.reamde.dev/smarthome`, which it requires: look at your devices, set
them and automate them there ([the smart home](../../../docs/smart-home.md)).

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

An accessory takes **one app at a time**. One that you want to keep in Apple
Home cannot be here too, unless it is behind a bridge that speaks something
else as well: a Hue Bridge has its own package, `…/hue`.

## Operator setup

The server has to be in your home's network, or have a route into it.

**An entry in the allowlist.** An accessory is at a private address, and the
sandbox's connect gate refuses a function body's connect to one unless the
server lists it in `SUBSTRATE_SANDBOX_EGRESS_ALLOW`
([configuration](../../../docs/operations.md#configuration)). List the
addresses or, since an accessory may be given another, the networks they are
in:

```bash
SUBSTRATE_SANDBOX_EGRESS_ALLOW=192.168.1.0/24,fd12:3456:789a:1::/64
```

The server reads the variable once, so restart it after setting it. Without the
entry the account says that the sandbox blocked the connection.

**A route to your Thread network**, for an accessory that is in one. A HomePod
or an Apple TV with Thread announces a route to the network it is on, so put
the server on the same network, with IPv6 on. A container needs IPv6 as well,
or the host's network. A Linux server whose kernel handles router
advertisements ignores this route until
`net.ipv6.conf.<interface>.accept_ra_rt_info_max_plen` is 64.

## Set it up

1. Add the accessory to Apple Home if it is not in your network yet. That is
   what gives it your Wi-Fi or puts it in your Thread network.
2. Remove it from Apple Home again, and from any other app that has it. **Do
   not reset it**: one that is reset leaves the network too.
3. Find its address. For one on Wi-Fi, look it up in your router. For one in a
   Thread network, `dns-sd -Z _hap._udp` on a Mac lists it with its port and
   its host name, and `dns-sd -G v6 <host name>` gives the address. On Linux,
   `avahi-browse -rt _hap._udp` gives all three. Where it is not listed, unplug
   it, plug it in and look again.
4. Add the package and create a
   `providers.substrate.reamde.dev/homekit/account` with that address. One
   account is one accessory, or one bridge with all that is behind it.
5. Type the eight digits of its HomeKit code, which is printed on the
   accessory, into the account's **Setup code**. The two are paired within
   seconds, the code is taken off the account, and the first read starts.
6. Set the account's **Access** to **Read and control** to let Substrate set
   it. Until then it reads it and refuses to set anything.

An accessory on Wi-Fi is asked for its port. It answers a server in its own
network alone, so with a router in between you type the port into the account:
`dns-sd -Z _hap._tcp` lists it. Where one address has several accessories, as a
computer that runs a few bridges does, the account names the ports to choose
from.

One that shows a new code on a screen at every try cannot be paired this way.

If the address changes later, put the new one on the account. The pairing
stays.

If the connection breaks at the last step of pairing, the accessory may count
the account as its app before the account knows. The account then says that it
was the last step, and keeps the key it made. Press **Sync now**: it has the
accessory forget that try and pairs again. An accessory that is paired with
another app, though no app has it any more, has to be reset: start again at
step 1.

**To give it back**, choose **Unpair** in the account's menu, or set the
account's `unpair` to `now`. The accessory forgets the account and stays in the
network, so Apple Home can take it at once. Its devices stay here as offline
until you delete the account. Unpair before you delete it: deleting it tells the
accessory nothing, and the accessory then has to be reset.

The account keeps its key until the accessory it was paired with has forgotten
it. One that was reset can no longer show that it is the same, so Unpair says
that something else answers there. Nothing is paired any more in that case, and
you can delete the account.

## What it reads

One session reads everything there is, and the smart home gets a device for
each lamp, switch, outlet, blind, fan, purifier, humidifier, heater, television
or speaker. A power strip is one for each socket, and a fan with a light is
two. A sensor goes with the accessory it is in. An accessory with no such part
is one device by itself: a sensor, a button, a camera or a hub.

- **How it stands** is on the device: on or off, brightness, white and colour,
  how far open, fan speed, temperature, humidity, light, motion, dust, carbon
  dioxide, power and battery.
- **What only some have** is in the device's details, under a readable name: a
  thermostat's mode and what it is set to, what is left of a filter, a plug's
  voltage.
- **Makers' own values** are in it where they are worth reading: Eve's,
  Koogeek's, VOCOlinc's and ConnectSense's plugs, Netatmo's noise, an Airversa
  purifier's sleep mode.
- **Rooms** stay in Apple Home. HomeKit does not say what room something is in,
  so a device is put in the room its name says, and you put the others in one
  here.
- **A device that cannot be read** shows as offline, with how it stood last:
  its bridge has no answer from it, or the account can no longer reach the
  accessory.
- **A camera** says that it is one. Its picture is not read.

An accessory tells of a change as it happens only to an app that stays
connected, which a function does not. A button pressed on it shows here at the
next read. What Substrate sets shows at once.

A sort of device or a maker's value that is missing is a line in the tables of
`homekit_api.py`, in `bundle.yaml`.

## What it sets

On and off, brightness, white, colour, how far open and fan speed, and those of
the details that HomeKit lets an app set, each in the steps the accessory has.
Setting a fan's speed ends its automatic mode, which would choose another.

Locks, garage doors, windows, alarms, valves and faucets are read and never
set.

## What it was tried with

The tests stand in for a bridge on Wi-Fi and a purifier in a Thread network.
[HAP-python](https://github.com/ikalchev/HAP-python), which Home Assistant
offers its own devices to Apple Home with, was paired with, read and set by
hand, and Home Assistant's own client paired with the purifier's stand-in. What
each part of an accessory becomes was held to Home Assistant's 57 recorded
descriptions of real accessories and bridges. None of it has run against a real
accessory yet.
