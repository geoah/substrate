# The live end-to-end cases

The case list for `mise run test:e2e` is the code. Each case is one
`runCase(id, title, tests, fn)` in `cases_test.go` (the slice and the stories)
or one `registerCase(order, id, title, tests, fn)` in a group file, and the
`tests` argument is that case's description, which the run copies into its
report. This page holds what those arguments do not say: what the suite is
for, what each precondition means, and how the ids are kept.
[docs/testing.md](../../docs/testing.md) covers running the suite, the
environment it reads and the report it writes.

The suite mocks the world, never the substrate: a fake LLM answers the OpenAI
wire and a fake OAuth provider answers the token endpoint, but every substrate
call crosses the real HTTP door of the real binary against the real database.
A case a unit suite already pins is not here. `internal/api` drives every
route against a hand-written fake, `internal/engine` drives the same writes
against a real Postgres, and `internal/testenv` drives the published error
codes over a real socket in one process, so these cases are what only a live
server, a live database and a real client show. ERR-04 is the one overlap on
purpose: it asks the shipped binary for every code the conformance suite asks
the in-process engine for, and it reads the list from the same source,
`internal/api`'s `code*` declarations.

Every case needs a server started with
`SUBSTRATE_INSECURE_ALLOW_FOREIGN_PACKAGES=true`, which `test:e2e` sets: the
cases declare their kinds under fixed `*.e2e.example` authorities, and a
token otherwise creates packages only under its repository's own
([decision 0210](../../docs/decisions/0210-a-token-declares-new-packages-only-under-its-repositorys-authority.md)).

Six preconditions gate individual cases and steps, and the `test:e2e` task
sets every one it can:

- `totp`: the enforced door, which AUTH-05 and AUTH-07 need and skip without:
  `SUBSTRATE_INSECURE_DISABLE_TOTP=false mise run test:e2e`, or a server of
  your own under `mise run dev:totp`. AUTH-06 and OPR-03 run on either door
  and carry a live code when the door asks for one. ISO-01's second user
  registers without a second factor, so it runs on either door. ERR-04
  produces `totp_required` only on the enforced door, where the run's own
  account owes a code, and says so in its report on the other.
- `egress`: loopback allowed on the server, which is what lets it reach the
  test's own stubs. `SUBSTRATE_EGRESS_ALLOW` governs the server's own dials
  (the agents' completions, the embeddings queue, the OAuth token endpoint)
  and `SUBSTRATE_SANDBOX_EGRESS_ALLOW` a function body's (FN-04). The OAuth
  cases also need the facility on, which is `SUBSTRATE_OAUTH_CALLBACK_URL`;
  they skip with that name when `oauth/start` says it is off.
- `dsn`: the operator hat, so `SUBSTRATE_E2E_DSN`, `SUBSTRATE_E2E_CTL` and the
  credential key those commands read (`SUBSTRATE_E2E_CREDENTIAL_KEY`). A step
  that needs it and does not have it records SKIPPED in the report instead of
  asserting.
- `restart`: `SUBSTRATE_E2E_STOP` and `SUBSTRATE_E2E_START`, shell commands
  that stop and start the server under test. DUR-01 restarts the server, and
  skips without the pair. It checks that `/healthz` stops answering after the
  stop, so a hook that does nothing fails the case rather than passing it,
  and a case that fails while the server is down starts it again for the
  cases after it.
- `sandbox`: a server that confines function bodies, which needs Linux
  (seccomp and Landlock). FN-04 checks that confinement, so it skips when
  `SUBSTRATE_E2E_SERVER_OS` names another system. `test:e2e` sets it from the
  build. Against a server elsewhere, set it to that server's system; unset,
  the case runs.
- `uv`: `uv` on PATH, a `python3` on PATH at 3.11 or newer, and a reachable
  package index, which BUN-04 and BUN-07 need because a provider's body
  declares its dependencies (and `requires-python = ">=3.11"`) in a PEP 723
  block and the runner resolves them with `uv sync --script`, against the
  `python3` on PATH, when the provider installs and before the body runs.
  None is arrangeable from here, so each case SKIPs with the reason rather
  than reading an offline machine or an old interpreter as a broken sandbox.
  APP-01 needs the `python3` alone: it installs applehealth, whose bodies
  declare no dependencies but are admitted by running them. This tree's mise
  does not pin python. Every dev start, the one `test:e2e` and its restart
  hook use included, puts the directory of `mise which uv` first on the
  server's PATH, because the sandbox runs uv by its resolved path and mise's
  shim resolves to `mise`, which it refuses.

An id is `<AREA>-<NN>`, where the area names the surface the case drives, and
an id is permanent: a case that moves keeps it, so a six-month-old report
still names the same behavior. `registerCase` takes an order too, and each
group file owns one block of that space (`extra_test.go` lists the blocks),
so files never renumber each other.

A record a case creates as the owner, or scripts an agent to create, takes
the id `eid(<name>)` (`harness_test.go`), which is
`vocabulary.DerivedMintedID("e2e", name)`: a person, an app or an agent
creates a record of a kind whose ids are minted under a minted id alone
([decision 0228](../../docs/decisions/0228-a-person-an-app-or-an-agent-creates-a-record-under-a-minted-id.md)).
The code keeps the readable name, and the report shows the derived id. A
kind whose ids are named (a trigger, an `llm/provider` row, a setting, a
provider's config) keeps readable ids, and so does a record a function or a
bundle writes, because it composes its own. REC-06 tests the rule itself: a
PUT that would create under a readable id is refused naming the minted
shape, a PUT under either minted spelling creates, and a PUT at an existing
id updates it.

[STORIES.md](STORIES.md) is the other half of the list: the story-level cases,
whole scenarios that compose many endpoint-level cases into one coherent
repository.
