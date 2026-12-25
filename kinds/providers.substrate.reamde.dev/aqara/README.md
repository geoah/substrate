# The Aqara bundle

Package `providers.substrate.reamde.dev/aqara`: reads the rooms, devices and
scenes of an Aqara account and sets its switches, plugs and lamps, through
Aqara's [Open API](https://opendoc.aqara.com/en/docs/developmanual/apiIntroduction/APIUsageGuide.html).
It fills the smart home, `substrate.reamde.dev/smarthome`, which it requires:
look at your devices, set them and automate them there
([the smart home](../../../docs/smart-home.md)).

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

## Set it up

1. Sign in on [developer.aqara.com](https://developer.aqara.com), open the
   console and create a project. Aqara reviews it, which takes a while. Once it
   is approved, copy the **App ID** from its details, and a **Key ID** with its
   **App Key** from Key Management.
2. Add the package, then store the three on
   `providers.substrate.reamde.dev/aqara/config`, with the region your account is
   in: the one chosen in the Aqara Home app.
3. Create a `providers.substrate.reamde.dev/aqara/account` with the email address
   or phone number you sign in to the Aqara Home app with. Aqara sends a code
   there.
4. Type the code into the account's **Code** within ten minutes. The first read
   starts.
5. Set the account's **Access** to **Read and control** to let Substrate set
   its devices. Until then it reads them and refuses to set any.

The code buys a sign-in of 30 days, which is renewed a week before it ends, so
you type one once. If Aqara ends it, the account says so, and **Sync now** has a
new code sent. Substrate never holds your Aqara password.

A project can be held to a list of addresses under its IP settings. Leave the
list empty, or add the address your substrate reaches the internet from.

## What it reads

- **A wall switch** is one device for each of its rockers, called what the
  rocker is called in the Aqara Home app, or by its number.
- **A home** in Aqara Home is the home you have here where each side has one, and
  otherwise the one of the same name. Two of your Aqara homes or rooms stay two,
  also where they share a name.
- **What goes through a whole switch**, in watts, is on none of its rockers. A
  plug has its own.
- **A device Aqara's API does not describe** is here with its name and its room,
  and says nothing more.

Aqara's documentation does not say which end of a curtain 0 is, nor what true
means for a door sensor. Both are read as HomeKit has them, whose names Aqara
uses: 0 is closed, and true is an open door. A model that says otherwise in its
own description is taken at its word.

A switch pressed on the wall shows here at the next read. What Substrate sets
shows at once.

## What it sets

On and off, the brightness and the white of a lamp, and the speed of a fan or an
air purifier. Aqara answers that it took a change, not that the device made it,
so the next read has the last word.

Curtains are read and not set, for the reason above. Locks, garage doors, window
openers, valves and heating are never set, and colour is not read or set: Aqara
does not document its scale. A scene runs whole, though, whatever is in it. Aqara
does not say, so keep doors out of the scenes of an account that is **Read and
control**.
