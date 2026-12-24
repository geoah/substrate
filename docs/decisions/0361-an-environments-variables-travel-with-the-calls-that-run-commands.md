---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0361. An environment's variables travel with the calls that run commands

## Context and Problem Statement

A command in a sandbox may need a setting or a credential: the address of a test
service, a key for a registry, a license. The only way to give it one was to
build it into the image on the worker's machine, where it is out of the owner's
sight and stays in a layer.

An `llm/environment` now has `variables`, each with a plain value or one of the
owner's saved secrets. How do they reach the commands without being shown
anywhere else?

## Considered Options

- The server sends them in a header of each call that runs commands.
- The worker stores them, when the environment is set up or changed.
- The model passes them in the arguments of the call.

## Decision Outcome

Chosen: a header of each call. `X-Substrate-Variables` goes with
`workspace_exec`, `workspace_check` and `workspace_publish`, and only to a worker
that marks these tools with `x-substrate-variables` in their input schema. The
server opens the secrets at that moment, so a replaced secret is there at the
next command, and nothing of it lies on the worker's disk. Arguments are out of
the question: the model writes them, and approval cards show them.

The checks are those of the checkout token: the environment, its worker and the
conversation's pin have to match, over HTTPS with the worker's token or over the
link of a machine. If the worker does not take variables, a command fails and
says so. Run without them, it would fail in a way that misleads.

Only a person sets the variables. Whoever picks a secret here decides which
commands can read it. The environment keeps the binding of the connection that
the person saved them for, `variablesBinding`, and no secret is opened for
another one. After a changed address or credential the owner saves the variables
again. An agent's new grant is no consent to that. A change of the checkout or
runtime needs the variables in the same write.

The worker keeps them in memory for the call and its background work. In a
container a command gets them through `docker exec --env NAME`, which takes the
value from the docker program's own environment. A worker without prepared images runs
`docker run`, where the same option would leave the values in `docker inspect`,
so there they go in over the command's input. They are part of no command line,
image or saved task.

The worker takes a secret value out of all that a command prints, before the
output is cut or stored, and puts the variable's name in square brackets there.
The agent is told the names. A plain value is no secret and stays. A secret has 8
characters or more, 16 if all are letters: `postgres` as one would hide and
refuse ordinary text. This is checked when the variables are saved and again
when a command starts, because a secret can get another value. Of a value with
several lines, those of 24 characters or more are hidden by themselves too, as
the lines of a key are.

No draft carries a secret value away. The worker does not keep a changed file
that has one, and refuses to publish it. The server looks at the title, the body
and the changed lines before it makes the approval card. A value that the file
had before does not count, nor does a path that the base has.

### Consequences

- Good, because the owner sets a variable once and replaces its secret in one
  place.
- Good, because an ordinary `env` or a failing tool that prints its settings
  shows no secret to the model.
- Bad, because this protects against accidents and not against a command that
  means to get around it. Commands can read the variables. One that prints a
  value reversed or encoded gets it past the worker, and one with network access
  could send it anywhere. Give an environment only secrets that its commands may
  have, with the least access that does the job.
- Bad, because an Agent Substrate worker does not take variables yet.

### Confirmation

`TestVariablesDocker` runs commands with a secret against a real Docker daemon
and looks for it in the processes, the container, the image, the task files and
the answer. `TestEnvironmentVariables` holds who may set variables and which calls
carry them.
