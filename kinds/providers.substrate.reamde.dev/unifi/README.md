# The UniFi bundle

Package `providers.substrate.reamde.dev/unifi`: reads what a UniFi console in
your own network knows of your home, and sets it. Today that is **UniFi
Protect**: its sensors, cameras, doorbells, floodlights, chimes and relays,
through its [integration API](https://developer.ui.com/protect). It fills the
smart home, `substrate.reamde.dev/smarthome`, which it requires: look at your
devices, set them and automate them there
([the smart home](../../../docs/smart-home.md)).

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

## Operator setup

The server has to be in the console's network, or have a route into it. The
console is at a private address, and the sandbox's connect gate refuses a
function body's connect to one unless the server lists it in
`SUBSTRATE_SANDBOX_EGRESS_ALLOW`
([configuration](../../../docs/operations.md#configuration)):

```bash
SUBSTRATE_SANDBOX_EGRESS_ALLOW=192.168.1.1
```

The server reads the variable once, so restart it after setting it. Without the
entry the account says that the sandbox blocked the connection.

## Set it up

1. Open the console by its address, sign in as its owner or an administrator,
   and go to **Settings**, **Control Plane**, **Integrations**. Create an API
   key and copy it: the console shows it once.
2. Add the package and create a `providers.substrate.reamde.dev/unifi/account`
   with the console's address and the key. The first read starts.
3. Set the account's **Access** to **Read and control** to let Substrate set
   its devices. Until then it reads them and refuses to set any.

UniFi makes no key that only reads, so **Access** is what holds Substrate to
reading. Delete the key on the same page of the console to take it back.

The console signs its own certificate. The account keeps the fingerprint of the
one it met first and sends the key to nothing that shows another. After you
replace or reset the console, clear **Certificate** and press Sync now.

## What it reads

- **A sensor** is one device with all it senses: temperature, humidity, light,
  motion, an open door, water, its battery. One that is not mounted on a door
  says nothing of a door.
- **An alarm it hears**, a smoke alarm or breaking glass, counts as going off
  for ten minutes. Protect says when it started and not that it is over.
- **A camera or a doorbell** says how it is set: status light, HDR, video mode,
  how loud its microphone is, the message on a doorbell's screen. Its picture
  is not read.
- **A floodlight** is a light that also sees motion. Its details say when it
  comes on by itself.
- **A relay** is one device for each thing wired to it, such as a pump or a
  gate, and Protect says what each of them is.
- **A chime, a siren, a speaker, a viewer, a key fob, a bridge or an alarm
  hub** is one device.

Protect knows no rooms, so a device is put in the room its name says, and you
put the others in one yourself. The room stays.

The console is asked every five minutes, about a dozen requests a time and
never more than eight a second, because it turns away what is over ten. A
temperature that hardly moved writes nothing.

Protect tells of a ring, or of a person a camera saw, only to a program that
stays connected, which a function does not, so neither is here. When a door
opened and when a sensor saw somebody move is kept to the second, because
Protect says when that was.

## What it sets

On and off and the brightness of a floodlight and when it comes on by itself,
what is wired to a relay and is `custom` to Protect, the volume and the number
of rings of a chime, what a sensor watches for and how closely, and a camera's
status light, HDR, video mode, microphone level and message.

A gate, a garage door, a valve and a siren are read and never set. So is what
is wired to a relay as long as Protect does not say what it is, because it may
be one of them. Protect's API does not switch a camera's microphone off.

## More of UniFi

The apps of a console answer at one address and take one key. So another app,
such as Network with who is at home, is one more module beside
`unifi_protect.py` in `bundle.yaml` and one more kind beside `protectdevice`,
and an account that is connected stays connected. Another sort of Protect
device is one function in that module's table.
