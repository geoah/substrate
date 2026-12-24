---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0364. A machine is reached over one HTTP/2 connection, on a WebSocket or SSH

## Context and Problem Statement

The server calls tools on machines of the owner. Some have no address that the
server can reach, others have only an SSH port. A call can last minutes, many
run at a time, an answer can have megabytes, and a call that is given up must
end on the machine.

What carries these calls, and who proves what to whom?

## Considered Options

- HTTP/2 without TLS as the one protocol, over a WebSocket that the agent opens
  or over a connection through SSH.
- A message format of our own on the WebSocket, and HTTP/1.1 through SSH.
- An HTTPS address on each machine, as a worker has.
- A VPN or a tunnel of another product.

## Decision Outcome

Chosen: HTTP/2 over either. The agent is its HTTP server both times, also when it
opened the connection. The standard library has both ends of it with many calls
on one connection, flow control, cancellation and pings, all of which a format of
our own would have to do again. `internal/machinelink` holds it and gives the
engine a `machine.Link`.

**The agent connects.** It opens a WebSocket over HTTPS and shows its token.
Proxies pass WebSockets on and see only bytes, while many of them end or buffer
HTTP/2 that flows the wrong way. It refuses to send the token over plain HTTP,
except to its own computer. A 401 ends it for good. Anything else is tried
again after one second up to one minute.

**The server signs in over SSH.** It accepts one host key, which the owner
confirmed. Without one, or with another, the connection ends before the owner's
key signs anything, and the owner sees what was offered. It signs in with a key
alone, uses current algorithms and forwards no agent. It installs the program
under the user's home, checks its hash there, and starts it as a user service
with lingering, or as a process of its own. It refuses root: the user is the
boundary of what agents can do there. The caller gives the dial function, so
that the server's egress rules hold.

The agent serves on a Unix socket. The Link goes through the forwarding of
OpenSSH, or through `agent --stdio-proxy` in a session where a machine forbids
that. Both carry the one HTTP/2 connection, so a limit on sessions does not
matter.

**An update waits.** A server brings its own build of the agent. While commands
run, it keeps talking to the one that runs them (`Info.commands`), and replaces
it later. Each provider has a folder and a service of its own on the machine,
since a server removes the environments that it does not know. The server
starts an agent only when nobody listens on the socket. One that answers an
error, or too slowly, may be running commands, and is left alone.

**Pings.** Each side asks after 20 seconds of silence and gives up 20 seconds
later. So a proxy sees no silent connection, and both sides notice a dead one
within a minute. Frames have 16 KiB, so that a large answer over a slow line does
not look like silence.

### Consequences

- Good, because the engine calls a machine as it calls any HTTP server.
- Good, because a machine behind a firewall needs nothing opened.
- Bad, because one lost packet holds up every call on the connection.
- Bad, because the end of the connection ends all calls on it. Background runs
  go on, and their results are read later.
- Bad, because the server holds an SSH key that opens a shell on the machine.
  Its user decides what that is worth.

### Confirmation

`TestAnAgentThatConnectsServesManyCalls`, `TestBothSidesNoticeADeadConnection`,
`TestOnlyTheConfirmedHostKeyIsAccepted`, `TestTheServerInstallsAnAgentOverSSH`
and `TestANewerAgentWaitsForRunningCommands` in `internal/machinelink`.
`TestOpenOverOpenSSH` runs against a real OpenSSH server when it is given one.

## More Information

[Machines](../machines.md) is the owner's guide.
