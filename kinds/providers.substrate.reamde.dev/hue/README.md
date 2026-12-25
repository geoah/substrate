# The Philips Hue bundle

Package `providers.substrate.reamde.dev/hue`: reads the lamps, plugs, sensors,
switches, rooms and scenes of a Hue Bridge and sets the lamps. It speaks to the
bridge itself, in your own network
([the local Hue API](https://developers.meethue.com/develop/hue-api-v2/)), so
it needs no Hue account. It fills the smart home,
`substrate.reamde.dev/smarthome`, which it requires: look at your devices, set
them and automate them there ([the smart home](../../../docs/smart-home.md)).

A server that is not in your home's network reaches the same bridge through
Hue's cloud with `…/huecloud`, which keeps what it reads in the kinds of this
package.

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

## Operator setup

The server has to be in the bridge's network, or have a route into it. The
bridge is at a private address, and the sandbox's connect gate refuses a
function body's connect to one unless the server lists it in
`SUBSTRATE_SANDBOX_EGRESS_ALLOW`
([configuration](../../../docs/operations.md#configuration)). List the bridge's
address or, since it may be given another, the network it is in:

```bash
SUBSTRATE_SANDBOX_EGRESS_ALLOW=192.168.1.0/24
```

The server reads the variable once, so restart it after setting it. Without the
entry the account says that the sandbox blocked the connection.

## Set it up

1. Add the package and create a `providers.substrate.reamde.dev/hue/account`.
2. Press the round button on the bridge, then **Sync now** on the account. The
   bridge makes a key for the account, and the first read starts. The other way
   round works too: Sync now waits 40 seconds for the button.
3. Set the account's **Access** to **Read and control** to let Substrate set
   its lamps. Until then it reads them and refuses to set any.

The account finds the bridge by asking Philips which ones are in the server's
network. Where that finds none, or several, type the bridge's IP address into
**Address**: the Hue app shows it under Settings, in the bridge's details.

A key the bridge made before does as well. Type it into **Bridge key** and
there is no button to press.

The bridge signs its own certificate. The account keeps the fingerprint of the
one it met first and sends nothing to anything that shows another. After you
replace or reset the bridge, clear **Certificate** and press Sync now.

Deleting the account deletes the key here and tells the bridge nothing. A
bridge lets go of a key only through Hue's own site,
[account.meethue.com/apps](https://account.meethue.com/apps).

## What it reads

One request reads the whole bridge.

- **A lamp with several lights**, such as a panel with an inner and an outer
  ring, is one device for each.
- **A plug** is an outlet. Tell the Hue app what is plugged into it, or change
  the device's category here.
- **A sensor** is one device with all it senses: motion, temperature, light, an
  open door, its battery.
- **A battery** reads higher for a while after it has rested, and then goes
  back. A rise of less than 15 points is left out, so a device shows the lower
  of the two.
- **A switch or a dial** says what was last done to it, such as “button 2
  press” or “turn right”.
- **A zone** is not a room, since its lamps are each in a room already. A
  zone's scene has the zone in its name.
- **A white or a colour**: a lamp shows one of the two, and the device has the
  one it shows. The colour is as bright as a screen can show it, because Hue
  keeps the brightness beside it.
- **A light level** is worked out from Hue's own scale, in lux.
- **The home** is the only one you have here, or a new one. The bridge has no
  name for it and gives its time zone. A second bridge is another home, called
  what its account is.

The bridge tells of a change as it happens only to a program that stays
connected, which a function does not. So a lamp switched on in the Hue app
shows here at the next read, within five minutes. When a door opened, somebody
moved or a button was pressed is kept to the second, because the bridge says
when that was. What Substrate sets shows at once.

## What it sets

On and off, brightness, white, colour and an effect such as candle, whichever
the lamp takes, in one request for each lamp. A white warmer or cooler than the
lamp goes is the nearest it does. A motion sensor can be switched off and on
again and made more or less sensitive. A scene is run by the bridge, and the
lamps are read again after it.

A lamp switched off at the wall takes nothing. The bridge says so, and so does
the command.
