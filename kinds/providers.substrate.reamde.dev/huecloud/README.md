# The Philips Hue cloud bundle

Package `providers.substrate.reamde.dev/huecloud`: reaches a Hue Bridge through
Hue's cloud (the
[remote Hue API](https://developers.meethue.com/hue-api/v2/cloud-api/), read
with a free developer account), for a server that is not in your home's
network. One that is there needs neither a Hue account nor an app: use
[`…/hue`](../hue/README.md) alone.

It requires `…/hue`, keeps the rooms, devices and scenes in that package's
kinds, and reads and sets them the same way. What becomes of a lamp, a sensor
or a scene is in that package's README.

`bundle.yaml` is the closure and `triggers.yaml` says when its functions run.

## Set it up

The bridge has to be in a Hue account: in the Hue app, sign in and turn on
control away from home.

1. Sign in on [developers.meethue.com](https://developers.meethue.com), open
   the menu under your name, choose **Remote Hue API appids** and add an app.
   Its callback URL is `https://<your-substrate-host>/api/v1/oauth/callback`.
   Copy the client id and the client secret it is given.
2. Add the package, then store both on
   `providers.substrate.reamde.dev/huecloud/config`.
3. Create a `providers.substrate.reamde.dev/huecloud/account` and connect it.
   Hue asks you to sign in and to allow the app. The bridge then makes a key
   for the connection, and the first read starts.
4. Set the account's **Access** to **Read and control** to let Substrate set
   its lamps. Until then it reads them and refuses to set any.

Connect a bridge here or in `…/hue`, not in both: each account has its own
rows, so every lamp would be there twice.

Hue has no scopes: what you allow at Hue is always the whole account, and
**Access** is what holds Substrate to reading. To take the connection back,
remove the app at [account.meethue.com/apps](https://account.meethue.com/apps).
Deleting the account here deletes the token and the key and tells Hue nothing,
because Hue has no address for that.

A Hue account with several bridges is read for the first one.

Hue's cloud passes no changes on as they happen, so a lamp switched on in the
Hue app shows here at the next read, within a quarter of an hour. What
Substrate sets shows at once.
