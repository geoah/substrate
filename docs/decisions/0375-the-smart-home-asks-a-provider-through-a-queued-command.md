---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis (via the smart home agent session)
---

# 0375. The smart home asks a provider through a queued command

## Context and Problem Statement

A room holds the lamps of one maker and the blinds of another, and one scene
sets both. The scene lives in a shared package,
`substrate.reamde.dev/smarthome`, which each provider requires and which cannot
know the providers that are installed.
[0125](0125-a-provider-write-is-a-callable-that-writes-no-record.md) made a
provider's write a function that its caller names, and left an outbox kind for
the day a write must be queued or retried. What carries a change from the shared
package to whichever provider has the device?

## Considered Options

- Each provider offers functions that set its own devices, as 0125 has it.
- The shared package calls the provider's function, found by the account's kind.
- What a device should be is stored on the device, and its provider brings the
  two together.
- A `command` record for each account, which the provider's own trigger carries
  out.

## Decision Outcome

Chosen: the command. A scene of two makers needs it, and so does a lamp that
does not answer the first time. The provider names the shared kind, as it must
anyway, and the shared package names no provider.

- **A command is one request to one account**: devices with the settings of
  each, or a scene the provider keeps. The provider's function writes on it how
  it ended, with a sentence for each device it could not set.
- **A setting is a state, never a toggle.** So the engine may deliver a command
  again after an answer is lost, on its usual schedule, and nothing flips twice.
- **It is too late after ten minutes.** Lamps do not go on hours later because a
  server came back.
- **The later command has the last word.** The engine retries beside newer
  deliveries, so a command that waited may come after one asked for later, or
  next to it. It leaves out each setting that a later one gives another value,
  whether or not that one was carried out yet. A provider does not say what its
  scene sets, so a command gives way whole to a scene that ran after it was
  asked for, and a scene gives way whole to anything set after it.
- **The provider writes the accepted state on its own mirror row.** The device
  then shows it at once, and the next read has the last word. 0125 has no write
  do that. Here the row's one writer is still the provider.
- **Consent is a choice on the account**, `access`, which starts at Read only.
  The shared package asks nothing of such an account, and the provider refuses a
  command that is written anyway.
  [0255](0255-a-providers-writes-ride-toggles-of-their-own-and-a-seeded-secretary-takes-the-providers-tools-by-pattern.md)
  marks a toggle where a write needs scopes of its own. These services have no
  such scopes.
- **The tools are the shared package's alone.** An agent sees one way to switch
  a lamp, whoever makes it.
- **What the providers do alike is one Python text**,
  `kinds/substrate.reamde.dev/smarthome/src/homesync.py`. A bundle cannot import
  another's module, so each holds a copy.

A provider's own functions leave the scene to whoever asks, and give an agent as
many ways to switch a lamp as there are makers. A function that calls another is
not retried by the engine, and the shared package would have to be granted
functions it does not know. State on the device has two hands on one value, the
owner's and the provider's, and no place to say that a request failed.

### Consequences

- Good, because a new provider changes nothing in the shared package, and its
  devices are in every room, scene, automation and tool at once.
- Good, because each request says what it asked, of whom, and how it ended.
- Good, because a command is a record. A
  [policy](../agents.md#the-policy-door) of the owner's can hold an agent's until
  they accept it, which it cannot do to a write that makes no record.
- Bad, because the tool answers before the device has. An agent has to ask
  `home_status` to learn that a lamp did not go on.
- Bad, because a command waits its turn behind the repository's other
  deliveries, so a lamp may take seconds.
- Bad, because a scene that waited and a newer command can be under way at the
  same moment, and neither sees that the other began. The scene may then end up
  on top.
- Bad, because without that policy nobody approves a command. An agent that is
  misled can switch what an account set to Read and control has. That is why no
  provider sets a lock, a garage door or a valve. A scene that a provider keeps
  runs whole, and nothing here can tell that it opens a door.
- Bad, because a request for two makers' devices is two commands, and under such a
  policy two things to approve.
- Bad, because a fix to the shared text is a new version of every provider.

### Confirmation

`TestSwitchbotCarriesOutLate` in `internal/providertest` holds the retry, the
ten minutes and the last word, `TestSwitchbotTrustsNoCommand` that a command
written by hand sets no lock, and `TestSwitchbotWaitsForTheOwner` the policy.
The other providers' tests beside them hold each to its commands and to
`access`. `TestSmartHomeModulesAreOneText` in `kinds/` holds the copies alike.

## More Information

[The smart home](../smart-home.md) says how the packages work together. 0125
stands for a write that its caller names: a message, a review.

Revisit if a caller must know that a device obeyed before it goes on, or if a
command waits longer than somebody at the switch does.
