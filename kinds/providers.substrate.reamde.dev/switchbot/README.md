# The SwitchBot bundle

Package `providers.substrate.reamde.dev/switchbot`: reads the devices and
scenes of a SwitchBot account and sets them, through SwitchBot's cloud
([API v1.1](https://github.com/OpenWonderLabs/SwitchBotAPI)). It fills the
smart home, `substrate.reamde.dev/smarthome`, which it requires: look at your
devices, set them and automate them there
([the smart home](../../../docs/smart-home.md)).

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

## Set it up

1. In the SwitchBot app open Profile, Preferences, About and tap **App
   Version** ten times. **Developer Options** appears; open it and copy the
   token and the secret key.
2. Add the package, then store both on
   `providers.substrate.reamde.dev/switchbot/config`.
3. Create a `providers.substrate.reamde.dev/switchbot/account`. The first read
   starts on its own.
4. Set the account's **Access** to **Read and control** to let Substrate set
   its devices. Until then it reads them and refuses to set any.

A curtain, blind, bot or sensor speaks Bluetooth, so it needs a SwitchBot hub
and **Cloud Services** turned on in its settings in the app. The account's sync
message names the ones where it is off.

## What it reads

One request lists the devices, one the scenes, and one asks each device how it
stands. SwitchBot answers 10,000 requests a day, so an account read every 15
minutes has room for about a hundred devices.

- **What a device is** comes from the name of its type, and what it reads from
  the fields of its status, so a new SwitchBot model needs no change here.
- **A position** is how far open, 0 closed and 100 open. SwitchBot counts the
  other way, and a Blind Tilt from closed one way through open to closed the
  other.
- **A pair** of curtains that move as one is one device, the first of the two.
- **A relay with two channels** is two devices, also where the two move a blind
  between them. How far open that blind is, is neither read nor set.
- **An appliance a hub plays the remote of** never says how it stands. It shows
  what Substrate last told it.
- **A device SwitchBot no longer lists** is deleted here, and comes back with
  its name and its room when SwitchBot lists it again.

SwitchBot has no rooms in its API. A device is put in the room that its name
holds, so a *Bedroom curtain* goes to the *Bedroom*. Put the rest in one
yourself, and they stay there.

## What it sets

On and off, brightness, white, colour, how far open and fan speed, whichever
the device takes. Every one says how the device is to end up, so one sent twice
changes nothing.

A Bot that presses a button has no on and no off, so it is not set. Make a
scene that presses it in the SwitchBot app and run that here, or put a Bot that
moves a switch both ways into Switch Mode.

Locks and the garage door are read and never set: opening the front door is not
something to have an assistant get wrong. A scene runs whole, though, and
SwitchBot does not say what is in it, so one that unlocks a door unlocks it
from here too. Vacuums and cameras are not set either.

SwitchBot's webhooks are not used. It does not sign them, so anybody who
learned the address could say that a door is open.
