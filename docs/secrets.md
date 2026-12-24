# Secrets

A secret is a value that signs you in somewhere: an API key, a token, a
password, a private key. You keep it once, give it a name, and let the
connections, model providers, environments and packages that need it refer to
that name. When the value changes, you change it in one place.

## What a secret is

A secret of your own is a `substrate.reamde.dev/core/secret` record whose id is
one name: lowercase letters, digits and dashes, at most 63, such as
`example-key`.

```sh
cat <<'EOT' | substratectl apply -f -
kind: substrate.reamde.dev/core/secret
metadata: {id: example-key}
data:
  properties: {displayName: Example service, value: …}
EOT
```

**The id says whose a secret is.** One name without a slash is yours, however
it is spelled: the rule above is for a name that the two routes below make, and
a secret that you saved as `Example_Key` is yours as well. An id with a slash
belongs to a package: `<package>/<name>` in full, or an older, shorter one such
as `hooks/signing`. Those are [the package's settings](bundles.md#settings),
and a package reads its own only. A secret with one name belongs to no package,
and no package receives it because it is there.

Only you write or delete a secret of your own: in the console, with
`substratectl`, or over the API with a token of yours that is not limited to
scopes. A package, a function, an agent and an assistant cannot. Neither can a
change request that you accept, because somebody else chose what is in it.

## In the console

1. Open **Secrets** and choose **Add secret**. Give it a name you will
   recognise, such as `Example service`, and paste the value.
2. Where something asks for a token, a key or a password, choose that secret.
   If you type a new value there instead, it is saved as a secret too, unless
   you clear **Save it in Secrets**.
3. For the values you gave before, look under **Saved in one place only** and
   choose **Save as a secret** beside each. You don't type them again. If two
   places hold the same token, give both the same name, and they share one
   secret.
4. When a value changes, open the secret and choose **Replace value**. The page
   lists everything that uses it, and which agents reach it through that.

To reach a machine over SSH, choose **Make an SSH key**
and copy the public half it shows to the machine.

[The console's page on Secrets](console.md#secrets) describes each control.

## What uses one

Beside the property that holds a value of its own, a record has a second one
that names a secret. Its name ends in `From`.

| Record | Its own value | Your secret |
| --- | --- | --- |
| MCP connection, bearer token | `authToken` | `authTokenFrom` |
| MCP connection, secret headers | `authSecretHeaders` | `secretHeadersFrom`, a list of `{name, secret}` |
| MCP connection, OAuth client secret | `oauthClientSecret` | `oauthClientSecretFrom` |
| Model provider | `apiKey` | `apiKeyFrom` |
| Environment, SSH key or token for its repository | `checkoutToken` | `checkoutTokenFrom` |
| A package's secret | `value` | `valueFrom` |

A trigger that checks a webhook's signature names its secret as it always did
(`webhook.signature.secret`), and that may be one of yours or a package's that
refers to one of yours. Only you point a trigger at one of yours, too.

```yaml
kind: substrate.reamde.dev/llm/provider
metadata: {id: example}
data:
  properties:
    apiKeyFrom: substrate.reamde.dev/core/secret/example-key
```

- A record uses one or the other. Writing a value clears the reference, and
  choosing a secret clears the value.
- Only you choose what uses a secret. A package or an agent that could would
  point a connection of its own at your secret and receive it.
- A connection or a model provider that moves to another origin loses the
  reference, as it loses a value of its own. Name the secret again in the same
  write to keep it.
- A package's secret refers to one of yours, and yours holds the value itself.
  There is no longer chain.
- A record that was deleted comes back without its secret. Choose it again, in
  the same write if you like.
- A file that you apply with `--as` or `--as-mine` was written by somebody else,
  so a record in it that refers to one of your secrets is refused, also by the
  secret's bare name. Choose the secret afterwards, on the record's page.
- A value that a package stored as text before it declared the property a
  reference is no choice of yours, and saving the record again with it is none
  either. Clear the property and choose the secret.
- Choosing another secret for a connection or an environment is a new
  decision: grants given to the connection end, and conversations open in its
  sandbox do not follow. Replacing the value of the same secret changes
  neither.

A kind that a package declares takes one of your secrets the same way: beside a
property `token` of type `secret`, declare `tokenFrom`, a reference with
`kind: substrate.reamde.dev/core/secret`. The package's function reads
`token`, wherever the value came from. A reference that no person chose there,
such as a text that a later version declares a reference, opens nothing: the
error asks you to clear the property and choose the secret again.

## Who can read it

Nobody reads a value back, you included. Every answer shows `<redacted>`. The
record and the history hold a reference into the encrypted store
([sealed store](terms.md)), so neither do they.

The server opens the value at the moment it is used and gives it to what uses
it: a connection sends it to its server, a model provider to its endpoint, a
key or token for a repository goes to the machine or worker, and a package's function receives what its
own secret refers to. A package that you give a secret can therefore read it.
An error names the secret and never its value.

## Replace a value

Write the new value to the secret. The next call of everything that refers to
it uses the new one. A webhook's signature is checked against the old one for
up to five seconds more.

If the old value leaked, revoke it where it came from as well: [older backups
keep it](operations.md#a-rotated-or-deleted-secret-stays-in-older-backups).

A secret with no value does not fall back to anything. A model provider that
refers to one refuses to run and says which secret is empty, and a package's
required secret stays an open setup step.

## Delete one

A secret in use cannot be deleted. The refusal names every record that uses it.
Choose another secret there first, or give the record a value of its own.

## Move a value here

A record that already holds a value can hand it over, so that you need not look
it up again. The secret receives the value, and the record keeps a reference to
it, in one step.

Moving changes neither the value nor where it goes. A connection stays signed
in, and its grants and an environment's reviewed connection stand. Two moves
part an open chat from its work, as replacing the value there does, so finish or
publish it first:

- **A repository's token or key.** Start a new chat afterwards. The open one answers every
  message with `403`, "sandbox destination changed", and says to start a new
  conversation.
- **The token of a connection to a sandbox.** The open chat goes on, and does
  not find its draft again.

If a secret of that name exists, it has to hold the same value. The record then
refers to it. With another value the move is refused and nothing changes.

## Going back to an older server

A server from before saved secrets does not know the references. A value that
you moved into a secret is missing there until you type it again: a chat says
the key is missing, a connection says it needs a token, and a webhook answers
`404`.

The record then holds both, the value you typed and the reference. When the
newer server runs again, it uses the saved secret, without a word about the
other. If the value you typed is the one you want, write it once more there,
which clears the reference, or save it as the secret's new value.

## An SSH key

The server makes a key pair for you. The private key becomes the secret's value
and is in no answer. The public key is on the record as `publicKey`, one line. A
key does one of two things:

- **It signs the server in to a machine.** Add the line to
  `~/.ssh/authorized_keys` there.
- **It reads a private repository.** Add the line to the [deploy
  keys](machines.md#a-private-repository) of that repository on GitHub, without
  write access.

Use one key for one of these alone. Give the secret another value, and the
public key goes, because it belongs to the old one.

## The API

Both routes are for a person alone and answer the secret's record.

```http
POST /api/v1/secrets/move     {"kind": "substrate.reamde.dev/llm/mcpserver",
                               "id": "example", "property": "authToken",
                               "secret": "example-key",
                               "displayName": "Example service"}
POST /api/v1/secrets/ssh-key  {"secret": "example-machine",
                               "displayName": "Example machine"}
```

`property` is the one that holds the value now. For one of a connection's
secret headers it is `authSecretHeaders`, with the header's name in `header`. A
name that is taken answers `409`, and a property that holds no value or takes
no secret answers `422`. `displayName` may be left out, and an existing secret
keeps the one it has.

Why it works like this: [decision
0360](decisions/0360-a-secret-of-the-owners-is-kept-once-and-used-by-reference.md).
