# Running a substrate

The substrate is one Go binary and one Postgres database. It serves the
[API](api.md) and the [console](console.md) on one port, runs its own
background loops in-process, and needs nothing else to be useful. This page is
the deployment: what it needs, how it is configured, what a boot does, and the
backup and recovery procedures. A substrate on your own machine is
[running one locally](running-locally.md), which is shorter.

## What it needs

- **Postgres 16 or later**, with the `vector` and `pgcrypto` extensions
  available. A typed filter or order asks `pg_input_is_valid`, new in 16,
  whether a stored value casts before it casts it. The
  binary runs its own migration at boot, creates the two roles isolation rests
  on (`substrate_app`, bound by row level security, and `substrate_maint`,
  which bypasses it for registration and cross-repository lookups), and enables
  the extensions, so the DSN it starts with must be allowed to do those things.
- **pgvector 0.7 or later**, and 0.8 or later for the semantic half of
  hybrid search. Migration 0015 indexes `halfvec`, which pgvector added in
  0.7, so the boot reads the installed version first and, below 0.7, refuses
  with the version it found before it applies any migration. `compose.yaml`
  and the dev and test tasks run `pgvector/pgvector:pg16`, which carries 0.8;
  a distribution package may be older (Ubuntu 24.04's
  `postgresql-16-pgvector` is 0.6), and a host that pulled the image long
  ago may still run an older one. `SELECT extversion FROM pg_extension
  WHERE extname = 'vector'`, run in the substrate database, shows the
  version (no row there means the extension is not installed in it). To
  upgrade: with compose, `docker compose pull` and recreate the database
  container; on your own host, install pgvector 0.7 or later; on a managed
  service, move to an engine version whose pgvector is 0.7 or later. Then
  run `ALTER EXTENSION vector UPDATE` in the substrate database.
- **One port**. The service serves the API under `/api`, the authentication
  endpoints beside it, and the console at `/`. Two routes are live streams:
  an agent chat (`POST …/core/agent/{name}/chat`) and the change feed with
  `watch=1`. A proxy in front of the service must pass their lines through as
  they are written. Both send `X-Accel-Buffering: no`, which nginx and its
  ingress honor, and `Cache-Control: no-store, no-transform`, which stops an
  intermediary from compressing them. A proxy that ignores both turns a
  streamed chat reply into one block at the end. The server gzips the
  console's assets and the record, units and trait reads for a client that
  asks, so the proxy needs no `encode` for them.
- **A TLS terminator** in front of it for anyone beyond loopback. The server
  speaks plain HTTP only, listens on `127.0.0.1` unless told otherwise, and
  exposing it remotely without TLS is unsupported: see
  [TLS and the reverse proxy](#tls-and-the-reverse-proxy).
- **Nothing else.** Search, the change feed, the function runner, and the OAuth
  facility are all in the one process; the image also carries `python3` and
  `uv`, because [functions](functions.md) run as child processes of the
  substrate. It carries `substratectl` too, so the operator commands below run
  inside the container.

Everything lives in one Postgres schema. Repositories are separated by a
`repository` column plus `FORCE ROW LEVEL SECURITY` keyed on the authenticated
token's repository — enforced by the database, not by discipline in the query
layer, and it fails closed.

## The published image

`ghcr.io/geoah/substrate` is one image for `linux/amd64` and `linux/arm64`,
built by the tree's one `Dockerfile` on both paths. A commit on `main` is
tagged `main-<sha12>`, the first twelve hex digits of the commit
(`main-1a2b3c4d5e6f`), once its whole push `ci` run has succeeded. That tag
is pushed once and never moved, so a deployment that tracks `main` pins it
and pulls the same build every time. `latest` is the tip of `main`: the same
image as the tip's `main-<sha12>`, under a second name. A commit whose `ci`
run failed any job, the jobs a pull request does not require included, gets
no `main-<sha12>`, and while it is the tip `latest` stays on the previous
one. Both report their version the way
`git describe` spells it (`v0.85.0-4-g1a2b3c4`) and carry the full commit in
the `org.opencontainers.image.revision` label, which
`docker buildx imagetools inspect <ref> --format '{{json .Image}}'` shows
without a pull. A release is tagged `v0.85.0`, `0.85.0`,
`0.85`, `v0` and `0`, and reports `v0.85.0`. `v0` is the newest v0.x
release: the release workflow moves it to each new version, and never to a
prerelease or back to an older one, and once v1.0.0 ships `v1` moves the same
way while `v0` stays at the last v0.x. `stable` is a tag an earlier release
left at v0.113.0; it is not moved again. `GET
/.well-known/substrate/server.json` says which one is running. `compose.yaml` builds from the tree; to run a
published image instead, replace its `build: .` with
`image: ghcr.io/geoah/substrate:0.85.0`.

The [Voice PE bridge](voice-pe.md) ships as
`ghcr.io/geoah/substrate/voice-pe` on both platforms. Starting with v0.141.0,
it follows the server's release tags, including the rolling major tags.
Use the same exact version for both containers. It also follows the server's
`main-<sha12>` and `latest` tags. The bridge remains experimental.

`ghcr.io/geoah/substrate-slack-socket` is the Slack Socket Mode bridge
([`cmd/slack-socket`](../cmd/slack-socket/README.md)), the Dockerfile's
`slack-socket` stage, for the same two platforms. It gets `main-<sha12>` and
`latest` from the same workflow and under the same rules as the server, so a
deployment pins the bridge and the server at the same commit. Releases do not
publish it yet: it has no version tags.

`ghcr.io/geoah/substrate-push-relay` is the push relay an app's publisher
runs ([running the push relay](#running-the-push-relay)), the Dockerfile's
`push-relay` stage, for the same two platforms and under the same rules:
`main-<sha12>` and `latest`, no version tags. A server operator does not run
it.

The server runs as uid 65532 and writes two paths: the data root
(`SUBSTRATE_DATA_ROOT`, `/var/lib/substrate` in `compose.yaml`) and `/keys`,
where the compose entrypoint mints the credential key. The image creates both,
owned by that uid, and a fresh named volume mounted over either inherits the
ownership. A bind mount does not: Docker leaves a host directory's owner
alone, so a host path mounted at either must be owned by uid 65532 before the
first start, or boot fails with
`mkdir /var/lib/substrate/repositories: permission denied` and the container
restarts until it is.

```
install -d -o 65532 -g 65532 /srv/substrate/data /srv/substrate/keys
```

`mise run image:smoke ghcr.io/geoah/substrate:0.85.0` boots an image under
`compose.yaml` against a throwaway Postgres and checks exactly this: the
process answers `/healthz`, runs as uid 65532, owns its data root, minted
its key and names a version at `GET /.well-known/substrate/server.json`, and
the console it serves renders in headless Chrome (it registers a throwaway
repository to reach the signed-in pages). CI runs it over every image it
builds.

**Container settings.** `compose.yaml` runs the substrate service with
`cap_drop: [ALL]` and `cap_add: [SYS_PTRACE]` (the connect gate needs that one
capability, see [the function sandbox](#the-function-sandbox)),
`security_opt: [no-new-privileges:true]`, `pids_limit: 4096` and
`stop_grace_period: 30s`, with a commented `mem_limit` to size to the host.
The server runs as uid 65532 with no effective capability, so the first two
bound what a setuid binary or a file capability could reach if one ever
landed in the image. The limits are the only process and memory ceiling a
function body has, because the sandbox cannot write a cgroup, and they bound
the substrate together with its bodies: a runaway body cannot exhaust the
host or Postgres, and a body that reaches a limit takes the substrate down
until the restart policy brings it back. The Postgres service keeps Docker's
defaults, because its entrypoint needs `CHOWN` and `SETUID` to initialize a
volume.

The Kubernetes equivalent, on the substrate's container:

```yaml
securityContext:
  runAsNonRoot: true
  allowPrivilegeEscalation: false
  capabilities:
    drop: [ALL]
    add: [SYS_PTRACE]
  seccompProfile:
    type: RuntimeDefault
resources:
  limits:
    memory: 4Gi
```

The image's user is numeric (`USER 65532:65532`), so `runAsNonRoot` needs no
`runAsUser`. A container has no process limit of its own in Kubernetes: the
kubelet's `podPidsLimit` sets one per pod. `readOnlyRootFilesystem: true`
works only with writable volumes at `/tmp`, where the server stages a blob
upload, and at `$HOME` (`/home/substrate`), where the runner keeps every
installation's work directory and uv's cache.

**Stopping takes up to about 30 s.** On `SIGTERM` the server waits up to 10 s
for requests in flight, then for the background passes in flight, then up to
10 s for the engine's detached tasks and up to 10 s more for the repository
pool to close. Docker's default stop timeout is 10 s, after which it sends
`SIGKILL`, so `compose.yaml` sets `stop_grace_period: 30s`. Kubernetes'
default `terminationGracePeriodSeconds` is 30.

## Deploy the console and Substrate Apps

The server image includes the **console** at `/` and the API on the same
port. **Substrate Apps** is the optional OpenUI builder. It runs on a
separate origin and connects to a server the user chooses. You can run the
console alone or add Apps later without moving any data.

### Console

Start with [compose.yaml](../compose.yaml). It provisions Postgres and the
server, keeps the data and credential key in named volumes, and publishes
the server on `127.0.0.1:8080`. The image sets `WEB_DIR=/web`. Leave it set
so the console can handle sign-in and app approvals.

For a public deployment, replace the example host and set these values in
the Compose environment before starting the server:

```dotenv
SUBSTRATE_PUBLIC_URL=https://substrate.example.com
SUBSTRATE_CONSOLE_URL=https://substrate.example.com
SUBSTRATE_OAUTH_CALLBACK_URL=https://substrate.example.com/api/v1/oauth/callback
SUBSTRATE_INSECURE_DISABLE_TOTP=false
```

Set a private `SUBSTRATE_INVITE_CODE` to restrict registration. Without it
anyone can register. Choose a strong `POSTGRES_PASSWORD` before the first
boot and [back up](#backups) the credential key separately from the data.
Run `docker compose up -d --build` from the repository root, or use the
[published server image](#the-published-image). Follow
[TLS and the reverse proxy](#tls-and-the-reverse-proxy) to send the whole
host to port 8080. Open `https://substrate.example.com/` to sign in.

### Substrate Apps

Use a second hostname such as `apps.example.com`. The Apps image serves
static files and a [client document](apps.md#publish-a-client-id-metadata-document). The browser
talks directly to the API. The container needs no database, volume, API
key or server token. Each app the user builds lives in their repository.

`ghcr.io/geoah/substrate-apps` follows the server's green builds of `main`
for Linux on amd64 and arm64. Choose a published `main-<sha12>` tag for a
repeatable deployment. The example uses the moving `latest` tag. The Apps
image has no release version tags.

```bash
docker run -d --name substrate-apps --restart unless-stopped \
  --read-only --cap-drop=ALL -p 127.0.0.1:5181:8080 \
  -e SUBSTRATE_WEB_URL=https://apps.example.com/ \
  ghcr.io/geoah/substrate-apps:latest
```

To build locally, run `docker build --target apps -t substrate-apps:local .`
at the repository root and substitute `substrate-apps:local` in that command.
The container reads `SUBSTRATE_WEB_URL` at startup. Use the Apps HTTPS
origin with a trailing slash and no subpath. Keep the console and provider
callback URLs on the server host.

Add a second site to the proxy on the same machine:

```caddyfile
apps.example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:5181
}
```

Check `curl -fsS https://apps.example.com/client.json`. The server must be
able to fetch it directly over HTTPS at a public address, without a
redirect or proxy sign-in. Expect `client_id` to be
`https://apps.example.com/client.json` and the only redirect to be
`https://apps.example.com/`.

Open the Apps URL, connect to `https://substrate.example.com` and check the
host on the console's approval page. Only approve a host you trust with
[full repository access](apps.md#full-access). Choose **Install** in Apps
to set up `~/apps`. Building from a prompt needs a configured AI provider
in the console's **Providers** page. For a loopback-only setup, see the
[local Apps instructions](../apps/apps/web/README.md#run-it).

## Configuration

There is no settings surface: configuration is the environment, read once at
boot.

| Variable                       | Default                                | What it does                                                                                              |
| ------------------------------ | -------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`                 | required                               | The one Postgres holding every repository.                                                                |
| `PORT`                         | `8080`                                 | The port served.                                                                                          |
| `SUBSTRATE_BIND_ADDRESS`       | `127.0.0.1`                            | The interface the port is served on. Any address that is not loopback (`0.0.0.0`, empty, a LAN address) refuses the boot, naming the address, unless `SUBSTRATE_INSECURE_ALLOW_CLEARTEXT` is set. The image sets `0.0.0.0`. See [TLS and the reverse proxy](#tls-and-the-reverse-proxy). |
| `SUBSTRATE_INSECURE_ALLOW_CLEARTEXT` | `false`                          | Admits a non-loopback `SUBSTRATE_BIND_ADDRESS`. It states that only a TLS terminator or a loopback port mapping reaches the port; the server serves plain HTTP either way, and the boot warns with the address. The image and `compose.yaml` set it. |
| `LOG_LEVEL`                    | `info`                                 | `debug`, `info`, `warn`, `error`.                                                                         |
| `LOG_FORMAT`                   | `text`                                 | `text` or `json`, in any case: how each line is written to stderr. `text` is `key=value` for a person at a terminal; `json` is one object per line, its attributes as keys, for a collector that parses fields. A deployment that ships its logs to a collector sets `json`. Any other value refuses the boot, naming the variable. |
| `WEB_DIR`                      | —                                      | The built console, served at `/`. Empty disables static serving.                                          |
| `SUBSTRATE_AGENT_DIR`          | —                                      | The folder with the builds of the [agent for machines](machines.md), one folder for each system: `linux-amd64/substrate-sandbox`. The image has them and sets it. Without them the server works, but it cannot install the agent anywhere, and says which build it lacks. A server built from source makes them with `mise run machine:agent`. |
| `SUBSTRATE_SITE_DIR`           | unset (no site)                        | An absolute path to a site directory: a `site.yaml` naming the brand the console's sign-in, register and landing pages show, and files served at `/site/`. An invalid `site.yaml` refuses the boot, naming the problem. See [a site for the deployment](#a-site-for-the-deployment). |
| `SUBSTRATE_OPERATOR_DEFAULTS`  | unset (no operator defaults)           | An absolute path to the operator defaults file: the LLM providers, embeddings, provider function keys and speech-to-text vendors the operator pays for on behalf of every repository, and the daily allowance bounding them. It may not sit inside `SUBSTRATE_SITE_DIR`. An invalid file refuses the boot, naming the problem. See [operator defaults](#operator-defaults). |
| `SUBSTRATE_REGISTRATION` | unset | `closed`, `invite` or `open`. Unset follows the invite code. [Choosing a registration policy](#the-invite-code). |
| `SUBSTRATE_INVITE_CODE` | unset | Shared registration code. Required for `invite`. |
| `SUBSTRATE_REQUIRE_TOTP` | `false` | Require a verified authenticator for every person and reject tokens without a current proof. [Rollout and recovery](#requiring-a-second-factor). |
| `SUBSTRATE_DATA_ROOT`          | required                               | The directory that holds what Postgres does not: `repositories/<id>/` with each repository's blob bytes and webhook spool, and, unless `SUBSTRATE_ARCHIVE` names another place, the archive under `archive/`. See [the repository directory](#the-repository-directory). It must be an absolute path, it must outlive the container, and a host without one refuses to boot, naming the variable. |
| `SUBSTRATE_ARCHIVE`            | unset: `<SUBSTRATE_DATA_ROOT>/archive` | Where each repository is copied after its writes commit ([the archive](#the-archive)): unset is a directory under the data root; an absolute path is that directory; `s3://<bucket>[/<prefix>]` is a bucket of an S3-compatible service, reached with the `SUBSTRATE_ARCHIVE_S3_*` settings below; `off` writes no archive, so back Postgres up. Any other value refuses the boot, naming the variable. No request is made at boot: a store that cannot be reached is a delay the server reports, never a boot that fails. |
| `SUBSTRATE_ARCHIVE_INTERVAL`   | `10s`                                  | How often each repository's archive pass runs: with the store answering, the longest a confirmed write waits before it is in the archive. A positive duration. |
| `SUBSTRATE_COMPACTION_INTERVAL` | `1h`                                 | How often each repository's [compaction pass](#the-compaction-pass) runs, a duration of a minute or more. Set `off` to disable scheduled passes. An operator can still remove eligible history offline with [`repository apply-retention`](#reclaiming-disk-space). |
| `SUBSTRATE_DELETIONS_KEPT`     | `0`                                    | How long a deletion is remembered before the compaction pass forgets the record's history and moves the repository's horizon. `0`, the default, keeps every deletion ([decision 0334](decisions/0334-every-deletion-is-kept-unless-a-deployment-sets-how-long.md)); a positive duration (`720h`) has the pass forget older ones. |
| `SUBSTRATE_ARCHIVE_S3_ENDPOINT` | unset: Amazon's                       | The URL of an S3-compatible service that is not Amazon's own, such as `https://s3.example.com`. |
| `SUBSTRATE_ARCHIVE_S3_REGION`  | `us-east-1`                            | The region the requests are signed for. |
| `SUBSTRATE_ARCHIVE_S3_PATH_STYLE` | `false`                             | Names the bucket in the path rather than the host name, which most services other than Amazon's need. |
| `SUBSTRATE_ARCHIVE_S3_ACCESS_KEY_ID` | unset: `AWS_ACCESS_KEY_ID`       | The access key id the requests are signed with. Unset together with the secret, both are read from `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` (and `AWS_SESSION_TOKEN`). An S3 archive with neither refuses the boot. |
| `SUBSTRATE_ARCHIVE_S3_SECRET_ACCESS_KEY` | unset: `AWS_SECRET_ACCESS_KEY` | The secret access key. Never logged: the boot line and the metrics name the store by its endpoint, bucket and prefix. |
| `SUBSTRATE_REPOSITORY_CONNECTIONS` | `16`                            | The Postgres connections every repository of the process shares, however many repositories it has opened. One repository takes at most half of them, and never more than eight, so two busy repositories cannot take the whole pool. A process holds at most this cap plus 16 more: 4 for the admin pool, 5 for the maintenance pool, 2 for repository migrations running at once (each dials a connection of its own), 1 for a commit-time catch-up after a foreign writer and 4 for the snapshots of the [archive passes](#the-archive). The default therefore holds a process to 16 + 16 = 32. Keep the cap plus 16, for every process on the database, under the cluster's `max_connections`. At least 4; a lower value refuses the boot, naming the variable. |
| `SUBSTRATE_ARCHIVE_BYTES_PER_SECOND` | `8388608`                       | The most bytes per second the process's archive passes copy, over every repository together ([the archive](#the-archive)). A pass encodes and checksums every line it copies, one core busy for as long as the bytes last, so the default, 8 MiB, keeps it under half a core on a four-core arm64 box, where the first pass over a 27 GB history takes about an hour; the passes also pause while a function or an agent runs for every four cores of the process, whatever the cap, for at most 30 s at a time. `0` removes the cap; a negative value, or one above `0` and below `65536`, refuses the boot, naming the variable. |
| `SUBSTRATE_CONVERSION_CEILING` | `10000`                                | The most live records one declaration change (a vocabulary apply, a provider upgrade, the boot upgrade) may rewrite in its transaction ([vocabulary evolution](vocabulary.md#backfilling-and-remapping)). A plan above it is refused and the previews list the refusal; `0` removes the ceiling. |
| `SUBSTRATE_TOKEN_MAX_AGE` | `0` (no server limit) | A positive duration such as `12h` limits existing and new bearer tokens, bounds delegation by the approving token's deadline and signs the person out everywhere on password change. A negative or malformed duration refuses startup. See [limiting token lifetime](#limiting-token-lifetime). |
| `SUBSTRATE_SCHEDULE_PERMISSIONS` | `report` | What happens to a scheduled action whose agent has since lost the permission it was made with. `report` runs it as before and raises an alert; `enforce` pauses it, or runs it without the lost writes. Any other value refuses the boot, naming the variable. See [schedules that outlive a permission](#schedules-that-outlive-a-permission). |
| `SUBSTRATE_ORPHAN_GRACE`       | — (unset: nothing is collected)        | Turns the GC sweep's **orphan collection** on, and sets the window a marked record waits out first (`168h`, `720h`). A mapping target with no live source, nothing above the machine tier holding a property, and nothing live pointing at it is tombstoned once its mark is older than this. Unset or `0` collects nothing, which is the default: the mark is derived either way and `filter.orphaned` lists it. See [collecting orphaned mapping targets](#collecting-orphaned-mapping-targets). |
| `SUBSTRATE_TRIGGER_INTERVAL`   | `5s`                                   | How often the trigger dispatcher checks every repository for a delivery due. A record write asks for its own pass and does not wait for the tick, except where [a trigger waits for it](functions.md#triggers). Each tick lists the repositories and runs one pass per idle repository, at most eight passes at once; a host with many repositories may want a slower tick, a test suite that waits on deliveries a faster one. Zero or negative refuses the boot, naming the variable. |
| `SUBSTRATE_REQUIRE_WEBHOOK_AUTH` | `false` | Set to `true` on a hosted server. Every enabled webhook trigger needs a key or a timestamped signature. Webhook keys must travel in the Authorization header. See [webhook authentication](#webhook-authentication). |
| `SUBSTRATE_TRIGGER_LANE_WORKERS` | `4`                                  | How many due schedule fires one repository's dispatcher pass runs at once, each of a different trigger, so syncs due at the same minute start together instead of one after another. It is also how many agents a repository's record triggers keep at work at once behind the pass, and how many its schedule triggers do. Every delivery the dispatcher runs also holds one of 16 process-wide slots, an agent's one of 16 others, so raising this does not raise what the process runs at once ([what happens at boot](#what-happens-at-boot)). `1` fires one schedule at a time; below `1` or above `16` refuses the boot, naming the variable. |
| `SUBSTRATE_REQUESTS_PER_PERSON` | `100`                                | How many requests a second one person may send once their token is read, sustained; past it, and past the burst below, a request answers `429 rate_limited` with a `Retry-After`. A person is a repository's sign-in. The default sits far above what a person in the console or an app syncing a device sends, and bounds a script left running in a loop. A watch counts once, when it opens, and a call to the [MCP door](mcp.md) once, whatever its tool asks of the API. A person's requests to manage their tokens (`/tokens`) with a token of their own are paced by a second allowance of the same size, which no app's scoped token reaches. An app with full access does reach it, so each token also keeps 20 requests per ten seconds to list and revoke tokens. No app can keep its person from revoking it. The sign-in door, and every route that takes the factors instead of a token, has its own pacing. `0` paces nothing; a negative value refuses the boot, naming the variable. |
| `SUBSTRATE_REQUEST_BURST_PER_PERSON` | `500`                           | How many requests one person may send at once before `SUBSTRATE_REQUESTS_PER_PERSON` paces them: five seconds of the default rate, so a page that loads many things at once is not paced. At least `1` beside a positive rate; a lower value refuses the boot, naming the variable. |
| `SUBSTRATE_CHAT_TURNS_PER_PERSON` | `4`                                | How many chat turns with an agent one person runs at once. Each holds a model call and keeps running after its client leaves; one more is refused `409 conflict` until one finishes or is stopped. `0` is the default; a negative value refuses the boot, naming the variable. |
| `SUBSTRATE_PUSH`               | `true`                                 | Pushes to closed devices: on, the server posts each reply, failure, request and `read` to the push relay a token's verified app's publisher names, once an install of that app has registered with it and written its device record ([push to a closed device](#push-to-a-closed-device)). `false` hands out no events, answers the push routes `403 forbidden` with the reason `push_off`, and leaves `push` out of discovery. **Every restored copy, dry run against a copy and staging server sets it `false`**: it holds the same device records and derives the same signing keys, so its pushes reach real phones. The dev tasks and `compose.yaml` default it to `false`. |
| `SUBSTRATE_HEALTH_FAILING_AFTER` | `1h`                              | How long every delivery of a trigger must have parked, since its newest `ok` run, before the dispatcher opens its `trigger.failing/<trigger id>` alert and `trigger status` and `sync status` read `failing`; a parked delivery of the trigger must still stand. The next `ok` delivery, dispatched or retried by hand, resolves the alert whatever the window, and so do the end of its last standing park and the next pass after it is disabled or deleted. It is also how long an MCP connection must have been failing before its `connection.failing/<record id>` alert opens. Zero or negative refuses the boot, naming the variable. See [driving triggers](functions.md#driving-triggers). |
| `SUBSTRATE_CREDENTIAL_KEY`     | required                               | Wraps each repository's data-encryption key (DEK), which encrypts the sealed store: every secret-typed property's material and stored provider tokens (AES-256-GCM). It wraps each person's own key the same way, which encrypts their password hash and TOTP seed. It is key material, not a passphrase: base64 of exactly 32 bytes, the AES-256 key itself. Generate one with `openssl rand -base64 32`; a host whose key is empty or any other shape refuses to boot, naming the variable (ADR [0024](decisions/0024-the-credential-key-is-key-material-not-a-passphrase.md)). A host whose key does not open the wrapped DEKs the store already holds refuses to boot too, naming each repository, the id of the key its wrap was written under and the id of the key this host holds (`repositories.dek_key_id`: 16 hex digits of a one-way hash over the key, never the key): that is a wrong key or a store from somewhere else. No command re-wraps a repository's DEK under another host key: the key is the one thing that keeps a repository's secrets across hosts, and an archive or an export brought to a host without it restores only without them ([restore without the credential key](#restore-without-the-credential-key)). |
| `SUBSTRATE_IMPORT_WITHOUT_SECRETS` | — (empty: a copy this host's key does not open is set aside) | The repositories, each by its name or its id and separated by commas, that the boot restores without their secrets when this host's `SUBSTRATE_CREDENTIAL_KEY` does not open their copy's DEK: the operator's acceptance of the loss, after the boot set the copy aside naming the key it was written under ([a repository set aside at start-up](#a-repository-set-aside-at-start-up)). It reaches an archive the database has no row of, an archive the operator takes (`archive resolve --take-archive`) and a 0.x directory. A listed repository restores under a new DEK wrapped under this host's key, and every record and every line of history arrives, its sealed values that do not open kept until its next open takes each one out (a directory from before repository ids takes its id at the same boot, and the listing reaches that step too); its next open deletes the webhook requests it had spooled, clears every secret its records named, whatever state their package is in, and raises an alert for each, so its owner reconnects each account and enters each API key again, and each person whose sign-in does not open under this host's key signs in only after `substratectl user reset`. A listed repository this host's key does open restores with its secrets, as if it were not listed. It reaches only a copy being restored: a repository the database holds whose DEK this host's key does not open still refuses the boot. The operator's commands that open as the writer (`archive resolve`, `archive import`, `repository rebuild` and the others) read it too, split the same way, since their start restores and takes as the server's does. Boots with a warning naming the list. See [restore without the credential key](#restore-without-the-credential-key). |
| `SUBSTRATE_INSECURE_DISABLE_TOTP` | `false`                             | **Local development only.** Stops verifying the second factor, so a password is the whole credential: see [the local TOTP-off switch](auth.md#the-second-factor-can-be-switched-off-locally). Boots with a warning, and `GET /.well-known/substrate/server.json` says so. |
| `SUBSTRATE_DNS_RESOLVER` | the system's resolver | The DNS server (`host:port`) every `_substrate` TXT lookup asks: Verify domain ([decision 0208](decisions/0208-a-repository-proves-its-name-with-a-txt-record-after-registration.md)), an app's publisher (0209) and a published package's document (0212). A TXT answer is only as trustworthy as the resolver that fetched it and few zones are signed, so point this at a validating resolver for DNSSEC. Each lookup is bounded at 5 seconds. A value that is not `host:port` refuses the boot. |
| `SUBSTRATE_INSECURE_AUTHORITY_DOCS` | unset | **For testing an unpublished authority document.** A comma-separated list of `authority=path`: each named authority's document is read from the file in place of its `_substrate` TXT record when the server decides whether an app is verified (see [name your publisher](apps.md#name-your-publisher)). Nothing limits it to development: whoever writes the file decides which apps read as that authority's. The approval page says a file on this server verified the publisher, not DNS, and the token records `appAuthorityFromFile`. Boots with a warning naming each authority, and refuses to boot when a file cannot be read. |
| `SUBSTRATE_INSECURE_ALLOW_FOREIGN_PACKAGES` | `false`                | **Local development only.** Lets a token create a package under any authority, not only its repository's own ([decision 0210](decisions/0210-a-token-declares-new-packages-only-under-its-repositorys-authority.md)). The provider end-to-end suite and `mise run test:e2e` set it, because they apply kinds under fixed authorities and shipped provider files rewired at a local mock. Boots with a warning. Never set it where the substrate is reachable: any token may then declare packages under names its repository does not own. |
| `SUBSTRATE_METRICS`            | `false`                                | Serves the Prometheus exposition at `GET /metrics`, unauthenticated and DB-free like `/healthz`: `substrate_http_request_duration_seconds` (by chi route pattern, method and status class), `substrate_http_requests_in_flight`, the pools' `go_sql_*` stats (`db_name` is `admin`, `maint` or `repository:<id>`; a repository's series count only the connections it has checked out of the shared pool and its waits at its own cap of half the pool, never the shared pool's state), the shared repository pool's own `substrate_db_pool_*` series under `pool="repositories"` (cap, open, acquired and idle connections, acquisitions, waits and wait time: acquired at the cap with waits climbing is an exhausted pool), `substrate_trigger_pass_seconds`, `substrate_trigger_deliveries_total{trigger}`, the webhook spool's `substrate_webhook_spool_entries`, `substrate_webhook_spool_bytes` and `substrate_webhook_spool_oldest_age_seconds` gauges and its `substrate_webhook_spool_drain_failures_total` and `substrate_webhook_spool_refusals_total` counters (all by `repository`: a growing age or a rising failure count is a drain that cannot record, and refusals are the door answering `503`), the archive's `substrate_archive_pending_entries`, `substrate_archive_delay_seconds`, `substrate_archive_last_pass_timestamp_seconds`, `substrate_archive_failed_passes`, `substrate_archive_missing_blobs`, `substrate_archive_pending_blobs` and `substrate_archive_stopped` gauges (by `repository`; see [the archive](#the-archive)), `substrate_repositories_set_aside` (the repositories the start or a first open [set aside](#a-repository-set-aside-at-start-up); above zero is one waiting on its operator), the pushes' `substrate_push_total{event,outcome}` and `substrate_push_relay_seconds` ([push to a closed device](#push-to-a-closed-device)), what each repository's functions take from the machine in ten `substrate_function_*` series ([what functions use](#what-functions-use)), and the Go runtime. The usage series say what each repository does: `substrate_changes_total{repository,kind,op,actor}` (every committed changelog entry; `actor` is the type of the actor record that wrote it, `person`, `app`, `function`, `agent`, `package`, `system` or `other`), `substrate_function_invocations_total{repository,function,mode,outcome}` and `substrate_function_invocation_seconds{function}`, `substrate_agent_runs_total{repository,agent,mode,status}`, `substrate_llm_tokens_total{repository,agent,provider,model,type}`, `substrate_llm_cost_usd_total{repository,agent,provider,model,payer}` (`payer` is `operator` or `owner`), `substrate_auth_events_total{repository,event}` (`registered`, `login`, `login_failed`, `repository_deleted`), `substrate_mcp_tool_calls_total{repository,tool,outcome}`, and three gauges read from each open repository at most every five minutes, in the background and only while something scrapes: `substrate_repository_records{repository,kind}` (live records), `substrate_repository_package_kinds{repository,package,origin}` (kinds per declared package; `origin` is `builtin`, `published`, `sample`, named by the shipped sample it came from, or `own`) and `substrate_repository_first_change_timestamp_seconds{repository}`. Every series names a repository by its id (`rnd-…`), which a rename does not move; `substratectl repository list` maps ids to names. `SUBSTRATE_METRICS_ANONYMIZE` decides how they name things. The instruments record either way; this only opens the door. **Keep the path off the ingress**: scrape the pod on its own network and have the proxy in front of it refuse `/metrics`. |
| `SUBSTRATE_METRICS_ANONYMIZE`  | `true`                                 | Hashes the names the usage series carry: the repository's id becomes `repo:<hash>`, a kind, package, function or agent in the repository's local namespace `own:<hash>` of what follows `~/` (so one sample imported by two people reads as one name), any other authority's `ext:<hash>`, and a provider row or a model the owner named `own:<hash>`. What the substrate ships (`substrate.reamde.dev` and its subdomains, the seeded provider rows and the models their shipped `llm/model` records name) stays in clear, those names being the features, and so does a model an operator entry serves. The hash is keyed by `SUBSTRATE_CREDENTIAL_KEY`, so it is stable across restarts and unreadable to a dashboard viewer without the key. `false` labels everything in clear, the repository by its id, for a box whose operator should read what each person does. Either way a repository puts at most 1000 distinct names of its own on the usage series, and every name past that reads `overflow`; deleting a repository drops its usage series but its account events. The operational series above keep the repository's id in clear either way, since acting on them needs it. |
| `SUBSTRATE_OAUTH_STATE_KEY`    | —                                      | Signs OAuth flow state. With a callback URL set and this unset, the server mints a random key per boot and warns: flows in progress break on restart. |
| `SUBSTRATE_OAUTH_CALLBACK_URL` | —                                      | The one redirect URI every provider app registers. Unset, the OAuth facility is off and no flow can start. |
| `SUBSTRATE_CONSOLE_URL`        | —                                      | The console origin the OAuth return-page posts to and falls back to redirecting into. Empty is local dev. |
| `SUBSTRATE_TRUSTED_PROXIES` | — | Comma-separated addresses or CIDRs of reverse proxies you control. The server validates this list at boot and uses it only with `SUBSTRATE_TRUST_FORWARDED_FOR=true`. |
| `SUBSTRATE_TRUST_FORWARDED_FOR` | `false` | Use `X-Forwarded-For` from listed proxies for per-address limits. Requires a nonempty list without a `/0` prefix. See [Client addresses and authentication limits](#client-addresses-and-authentication-limits) before enabling. |
| `SUBSTRATE_AUTH_PEER_LIMITS` | `false` | Add [authentication limits](auth.md#rate-limits) per client address across names and on bearer lookups. Independent of header trust. Clients behind one NAT share both allowances. |
| `SUBSTRATE_PUBLIC_URL`         | —                                      | This server's origin as apps reach it (`https://` and a host, no path): the issuer of [app authorization](apps.md), and the host a short repository name is completed under at registration and rename ([the default name](auth.md#the-default-name)); a name under `localhost` or an IP address is admitted only where this is itself one of those, which is development. Empty derives the issuer from each request's `Host`, `https` unless the host is loopback, and refuses a short name at registration. Set it on every deployment. `mise run dev` and `compose.yaml` set it to `http://localhost:<port>`. |
| `SUBSTRATE_WORKSPACE_GITHUB` | unset | Optional [GitHub publishing binding](agent-sandbox.md#run-a-project-on-agent-substrate) for one owner, agent, worker, GitHub account, project, branch and directory. Contains no token. |
| `SUBSTRATE_OUTSIDE_CODE` | `allow` | `allow` or `refuse`: admission and execution of code from document-published packages. A refusal also stops code installed before the setting changed. |
| `SUBSTRATE_INSECURE_UNCONFINED_OUTSIDE_CODE` | `false` | Permits an outside function body ([decision 0220](decisions/0220-outside-code-is-confined-and-reviewed.md)) where the sandbox cannot confine it: macOS, sandbox mode `off`, or a kernel missing a layer such as Landlock. An outside agent, trigger, mapping or OAuth block needs no sandbox and is admitted without it. Boots with a warning. It does not override `SUBSTRATE_OUTSIDE_CODE=refuse`. |
| `SUBSTRATE_SANDBOX`            | `best-effort`                          | How hard to confine function bodies: `off`, `best-effort`, or `enforce` (refuse to run a body unconfined). |
| `SUBSTRATE_SANDBOX_EGRESS_ALLOW` | —                                   | A comma-separated list of CIDRs (or bare addresses) a network body may reach despite the private-range block. A binary-shipped body that declares `permissions.network` reaches the public internet but not the deployment's own loopback, link-local or RFC1918 ranges, so a local provider (a loopback Ollama) needs its address listed here. The Beeper provider is one: Beeper Desktop serves its API on a private address, so every Beeper sync is refused until that address is listed ([its setup](../kinds/providers.substrate.reamde.dev/beeper/README.md#operator-setup)). Empty blocks every private range. The body sees `EACCES`; the failed call's error names the gate and the value to set (`the sandbox's connect gate refused 10.0.0.7:5432; allow it with SUBSTRATE_SANDBOX_EGRESS_ALLOW=10.0.0.7`), and the server logs `egress blocked by the sandbox's connect gate` at `WARN` at most once per destination per body process. An entry that is neither a CIDR nor an address is ignored, and the boot warns naming it. |
| `SUBSTRATE_PYTHON_PACKAGE_HOSTS` | — | A comma-separated list of the hosts functions' Python packages may be installed from, `*.example.com` for every name under one. Empty allows any public host a function's script block names. `pypi.org,files.pythonhosted.org` is PyPI alone. With a list set, `uv` reaches those hosts and nothing else, redirects and links in an index included, and a function that needs another host does not start. A list that the sandbox cannot hold (macOS, `SUBSTRATE_SANDBOX=off`) stops every install. See [limiting where packages come from](#limiting-where-packages-come-from). |
| `SUBSTRATE_EGRESS_ALLOW`       | —                                      | A comma-separated list of CIDRs (or bare addresses) the SERVER may dial for a repository-chosen URL despite the private-range block. An `llm/provider` row's `baseURL` is written by the repository owner, so the engine confines its completion and embedding dials to public destinations, refusing the deployment's own loopback, link-local, RFC1918 and CGNAT ranges at connect time (issue #241). A local provider (a loopback Ollama) needs its address listed here, and so does an MCP server on a private address, or a [machine](machines.md) that the server signs in to over SSH. A listed address is also the only one an MCP connection reaches over plain HTTP. Empty blocks every private range. This is the server's own dials; `SUBSTRATE_SANDBOX_EGRESS_ALLOW` is the separate escape for a function body's dials. A refused dial fails with `egress blocked by the server's dial gate: 10.0.0.7:4000; allow it with SUBSTRATE_EGRESS_ALLOW=10.0.0.7`. These dials honor `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`: with a proxy set, the server dials the proxy, so the gate checks the proxy's address and never the destination's. A proxy on a private address has to be listed here, and from then on the proxy alone decides what a repository-chosen URL reaches. An entry that is neither a CIDR nor an address is ignored, and the boot warns naming it. |

`SUBSTRATE_CREDENTIAL_KEY` is the one that must be backed up apart from the
archive: without it, sealed material is unreadable
([backups](#backups)).

### Limiting token lifetime

For a server that requires periodic sign-in, set `SUBSTRATE_TOKEN_MAX_AGE`
in the server process environment. Choose the longest interval you allow
between sign-ins. For example, `12h` gives a sign-in at 09:00 until 21:00.
A script token or app approved at 20:00 has at most one hour left. An
earlier expiry still wins. Use does not extend the deadline.

1. Tell users when the change takes effect. Check that they can sign in
   again and plan to replace script and assistant tokens and reapprove
   apps. This applies to CLI contexts, browsers and native apps alike.
2. Set `SUBSTRATE_TOKEN_MAX_AGE=12h` (or your chosen duration) and restart
   the server. Existing tokens count from **their original creation time**.
   Older ones can stop working immediately. Each token issued before rollout
   is assessed independently. For a clean cutover, have each person run
   `substratectl logout --everywhere` with their current factors.
3. Sign in again. Check `expiresAt` in the sign-in response or `GET /tokens`
   and reissue the credentials you need. After a password change, expect
   every session of that person to end. If the server reports an incomplete
   sign-out, follow the response and [sign out everywhere](auth.md#signing-out-everywhere)
   again. After an operator's `user reset`, do this separately with the new
   factors. Revoke outside provider access with the provider if needed.

**Before raising or removing the limit**, revoke any older tokens you want
to keep inactive. The server applies the age limit on read, so relaxing it
can make an unrevoked token usable again up to its stored expiry, or
indefinitely if it had none. New tokens store their deadline at mint.
Setting the variable to `0` or unsetting it and restarting restores the
default policy. It leaves stored deadlines and revocations intact.

### Schedules that outlive a permission

An agent with the [`core/schedule`](agents.md#tools) tool puts work off, and
the `core/scheduledaction` it makes can run for up to a year. Each time one
fires, the server compares it with the agent that made it as that agent is
declared **now**, and finds three things:

| What changed since it was made | `report` (default) | `enforce` |
| --- | --- | --- |
| The agent that made it was deleted, or its package is quarantined | it runs, with a warning | paused, with an error |
| It runs another agent, which the agent that made it could no longer schedule | it runs, with a warning | paused, with an error |
| It runs a sub-agent with writes the agent that made it has since lost | it runs, with a warning | it runs without those writes, with a warning |

The warning or the error is an alert under **Needs attention** on the
console's Home. It names the schedule, says what was lost and what to do, and
is raised whatever the schedule's `notifyPolicy` says. It resolves itself when
the schedule fires with nothing lost, or is canceled or deleted.

A paused schedule keeps its place: it stays `scheduled` with `enabled: false`,
and the held fire does not count against its runs. To start it again, its owner
brings the agent back, or adds the agent it runs to the `subagents` of the
agent that made it, and resumes it on the console's
[Scheduled](console.md#scheduled) page (`enabled: true` on the scheduled
action). Or they stop it there and ask an agent to make it again.

Two things this setting does not change. A single `patch` is always held to
the writes its agent has now. And whether an expired token ends a schedule
made through it is up to
[`SUBSTRATE_TOKEN_MAX_AGE`](#limiting-token-lifetime); a revoked token always
does, and that also raises an alert.

**Before turning `enforce` on**, count what it would stop:

1. List the candidates in the database, before or after upgrading:

   ```sql
   WITH schedules AS (
     SELECT s.repository, s.id, s.props->>'label' AS label,
            substr(s.props->'createdByAgent'->>'ref', length('substrate.reamde.dev/core/agent/') + 1) AS made_by,
            s.props->'action'->'followup'->>'agent' AS runs,
            EXISTS (
              SELECT 1 FROM jsonb_array_elements(COALESCE(s.props->'heldTo'->'tokens', '[]')) h
                JOIN records t ON t.repository = s.repository AND t.kind = 'substrate.reamde.dev/core/token'
                 AND t.id = substr(h->>'ref', length('substrate.reamde.dev/core/token/') + 1)
               WHERE t.deleted_at IS NULL AND (t.props->>'expiresAt')::timestamptz <= now()
            ) AS token_expired
       FROM records s
      WHERE s.kind = 'substrate.reamde.dev/core/scheduledaction' AND s.deleted_at IS NULL
        AND s.states->>'state' = 'scheduled' AND s.props->>'enabled' IS DISTINCT FROM 'false'
   ), checked AS (
     SELECT s.*, a.id IS NULL AS agent_gone,
            COALESCE(a.id IS NOT NULL AND s.runs <> s.made_by
              AND NOT COALESCE(a.props->'subagents', '[]') @> jsonb_build_array(
                    jsonb_build_object('ref', 'substrate.reamde.dev/core/agent/' || s.runs)), false) AS runs_undeclared_agent
       FROM schedules s
       LEFT JOIN records a ON a.repository = s.repository AND a.deleted_at IS NULL
        AND a.kind = 'substrate.reamde.dev/core/agent' AND a.id = s.made_by
   )
   SELECT * FROM checked WHERE agent_gone OR runs_undeclared_agent OR token_expired ORDER BY repository, id;
   ```

   `agent_gone` would be paused. `runs_undeclared_agent` is an upper bound: an
   agent that itself reaches everything the other one does is still allowed.
   `token_expired` stops only under `SUBSTRATE_TOKEN_MAX_AGE`. An agent in a
   quarantined package and a lost write do not show here.
2. Leave the setting at `report` for as long as your least frequent schedule
   takes to fire once. Every schedule that fired and lost something has an
   open alert, and this counts them exactly:

   ```sql
   SELECT repository, props->>'summary' AS summary FROM records
    WHERE kind = 'substrate.reamde.dev/core/alert' AND deleted_at IS NULL
      AND props->>'state' = 'open' AND props->>'level' = 'warning'
      AND props->>'key' LIKE 'schedule.permission/%'
    ORDER BY repository;
   ```

3. Have the owners act on their alerts, then set
   `SUBSTRATE_SCHEDULE_PERMISSIONS=enforce` and restart.

Setting it back to `report` stops nothing further. A schedule already paused
stays paused until its owner enables it.

## Webhook authentication

Set `SUBSTRATE_REQUIRE_WEBHOOK_AUTH=true` on a hosted server. Before the
restart, move senders to [timestamped signatures](functions.md#webhook-signatures)
where possible. Otherwise set a random `source.webhook.key` on the trigger
and send it as `Authorization: Bearer <key>` over HTTPS. An approved app can
supply its [scoped bearer](apps.md#deliver-to-a-webhook) in place of that
key. The server refuses keys in paths and query strings. Check senders
that only take a URL. For the [Slack Socket Mode bridge](../cmd/slack-socket/README.md),
move the key from the URL to `SUBSTRATE_WEBHOOK_KEY`. Rotate keys that may
have reached URL logs.

The policy applies to every repository. A write, sample import or package
upgrade that would leave a trigger enabled without a key or a timestamped
signature is refused. A body-only signature needs a key too. Existing
records, including restored ones, keep their settings. At repository open,
look for `webhook blocked by SUBSTRATE_REQUIRE_WEBHOOK_AUTH` in the server
log. Each warning names the repository id and trigger id. Owners can
check the error column of `substratectl trigger status`. The endpoint
answers `404` until the owner protects it. Disable unused triggers.

Drain outstanding requests before switching if you trust their admission.
While the policy is on, a queued request needs proof that the server
authenticated it on receipt. Older binaries did not record that proof.
Such requests park before the callable runs, even after a trigger edit or
a retry. Inspect the parked deliveries, forget obsolete ones and have the
sender submit fresh requests where needed. An authenticated wake carries
no public request and remains available. Turning the policy off or rolling
back can reopen existing endpoints and allow old requests to run again.

The server recognizes repeats of a timestamped signature across restarts
with the same database and data root. It cannot recover receipts for
requests admitted by an older version that kept them in memory. A restore
into an empty database also loses the receipts of drained requests. On
that first upgrade or after a restore, keep webhook ingress closed through
the remaining signature window or rotate the signing secrets before
accepting requests. Key-only requests and signatures without a
timestamp have no such window. Deduplicate by a provider event id in the
authenticated body before performing external work. Even a valid signature
leaves the content untrusted. Limit the callable's grants and require
approval for sensitive actions.

## The repository directory

The `changelog` table is a repository's history, and Postgres alone confirms
a write
([decision 0262](decisions/0262-postgres-alone-confirms-a-write-and-an-archive-is-copied-after-the-commit.md)).
The data root holds what Postgres does not: one directory per repository,
named by its id
([decision 0261](decisions/0261-a-repository-is-keyed-by-a-minted-id-and-its-name-keeps-every-other-job.md)),
with its blob bytes and its webhook spool, and, by default, the
[archive](#the-archive):

```
$SUBSTRATE_DATA_ROOT/
  instance                          # this server's instance id, minted at its first boot
  repositories/
    rnd-0vrkvsgbs6bnz2sjy4196kccck/ # one per repository, named by its id
      blobs/
        blob-sha256-<hex>           # the bytes, content addressed
      spool/
        <ordinal>-hook-<id>.webhook # a webhook request answered 202 and not yet in the changelog, sealed under the DEK
  archive/                          # the archive, unless SUBSTRATE_ARCHIVE names another place
    repositories/
      rnd-0vrkvsgbs6bnz2sjy4196kccck/
        manifests/<epoch>.json      # the manifest and the mark: format 3, the highest epoch read
        changelog/1/                # the history in pieces, under its changelog dialect
        blobs/
        sealed/
        spool/
```

`instance` names this server to a domain's `_substrate` record
([decision 0208](decisions/0208-a-repository-proves-its-name-with-a-txt-record-after-registration.md)):
`GET /.well-known/substrate/server.json` serves it, unauthenticated, as
`server.instance`, and without `SUBSTRATE_PUBLIC_URL` Verify domain reads it
back from the origin a record's `server=` names. It is public by design and
stable for the data root's life, so anyone can tell that two hostnames reach
one server; a lost data root mints a new one, and stamps already written
stay.

The id is minted at registration (`rnd-` and 26 characters) and never
changes; the name is the repository's authority. `substratectl repository
list` prints both, so a person finds a repository's directory by its name
there. The repository's data-encryption key (DEK) is in its `repositories`
row, wrapped under `SUBSTRATE_CREDENTIAL_KEY`, and the archive's manifest
carries the same bytes, so a copy restored onto a host with the same key
opens without anything else. The credential key itself is in neither;
`dekKeyId` names it (16 hex digits of a one-way hash over the key), so a host holding
another key is told which key a repository wants. Every sealed value is
ciphertext under that DEK and nothing else: the server refuses a plain
payload and never tries the host key on one
([decision 0059](decisions/0059-a-marked-repository-refuses-plain-and-host-key-sealed-payloads.md)).

A release before the archive kept each repository's history here too: a
manifest, the changelog's segment files and a file per sealed value beside
the blobs (a 0.x directory). The boot takes such a directory's history into
the database and removes those files, keeping the blobs and the spool
([what happens at boot](#what-happens-at-boot)).

The root is as private as its mode. The server creates directories `0700` and
files `0600`; give the root to the substrate's user alone, because anything
that can read it reads every repository's blobs, and the history of an
archive kept under it, in the clear
([0031](decisions/0031-blob-bytes-outside-postgres-are-stored-plaintext.md)).
Only the sealed values and the spool are ciphertext. Encrypt the volume for
encryption at rest; the substrate does not.

## The archive

Each repository's **archive** is a copy of it the server writes after its
writes commit: its history in pieces, every blob its records hold, its sealed
values (ciphertext under its DEK), its webhook spool, and a manifest whose
`head`, the **mark**, says how far the copy reaches
([decision 0262](decisions/0262-postgres-alone-confirms-a-write-and-an-archive-is-copied-after-the-commit.md),
[decision 0277](decisions/0277-the-archive-is-pieces-blobs-and-sealed-values-and-its-manifest-is-the-mark.md)).
It is the backup, what a restore reads and what the owner's export hands out
([backups](#backups)). [The stored format](stored-format.md#the-archive) is its
layout, object by object.

**Where it goes.** `SUBSTRATE_ARCHIVE` names the store
([configuration](#configuration)):

- **Unset**: a directory, `<SUBSTRATE_DATA_ROOT>/archive`. A blob is
  hard-linked from `repositories/<id>/blobs/` where the two are on one file
  system, so its bytes take no second copy of the disk. That copy shares
  the data root's disk, and a linked blob is the same file as the live one,
  so it survives the loss of the database but not of that disk: copy it
  elsewhere ([backups](#backups)), or point the archive elsewhere.
- **An absolute path**: that directory. A path on another disk keeps the
  copy when the data root's disk is lost.
- **`s3://<bucket>[/<prefix>]`**: a bucket of an S3-compatible service,
  reached with the `SUBSTRATE_ARCHIVE_S3_*` settings. The prefix lets one
  bucket hold several servers' archives.
- **`off`**: no archive. The backup is then Postgres's own, a dump or a
  continuous copy of its WAL, taken with the data root's `repositories/`,
  where the blob bytes are and nowhere else.

**No call to the store waits forever.** A list, a delete, or the wait for a
get's response is given 2 minutes; a put's or a get's body fails once a minute
passes with no byte moving, and a transfer that keeps moving is never cut. The
boot lists the archive once, to find what it holds that the database does
not: a store that cannot be reached, or that takes the connection and never
answers, delays the boot by at most that bound, and the boot goes on without
it, restoring nothing from it until a later boot. A restore that has begun is
the exception: its repository is marked, and the boot refuses until the
archive answers rather than serve a repository whose history is half in.

**A pass runs every ten seconds.** While the server has a repository open,
it runs a pass over it every `SUBSTRATE_ARCHIVE_INTERVAL` (`10s`). A pass
holds the store to what the database recorded of its last publication, then
reads the repository from one repeatable-read snapshot and writes the blobs
and spooled requests the store lacks, the sealed values that changed and the
pieces from the mark to the snapshot's head, then records the manifest's
bytes as about to be published, puts it (the pass's one commit point),
records the publication, and last deletes what the publication dropped
([how a pass writes it](stored-format.md#how-a-pass-writes-it),
[the archive's contract](#the-archives-contract)). A pass that finds nothing
new writes nothing. With the store answering, a confirmed
write waits at most an interval before it is in the archive. A server stopped
cleanly runs one last pass over each repository it has open, bounded at 30 s,
so its archive is at the head it stopped at.

**The passes yield to real work.** A pass encodes and checksums every line it
copies, so the process's passes together copy at most
`SUBSTRATE_ARCHIVE_BYTES_PER_SECOND` (8 MiB by default), and pause while a
function body or an agent loop runs for every four cores of the process, for
at most 30 s at a time: one of them on up to seven cores, eight on 32. A pass
takes one core at most, so with cores to spare it goes on beside them, and the
archive keeps up while they run back to back.
They do not pause while the server builds or drops an index: a pass holds its
snapshot through a pause, and the index waits for every older snapshot to
end.
The first pass over a long history copies all of it: about an hour for 27 GB
at the default, after an upgrade from a release before the archive, a new
archive, or a move to a new store. A process stopped in the middle of it
copies the history again from the start ([the first copy and a
restart](#the-archives-contract)).

**Four repositories are copied at once.** A pass reads its snapshot on one of
four connections kept for the archive, apart from
`SUBSTRATE_REPOSITORY_CONNECTIONS`, so a store that is slow or hangs never
takes the connections requests are answered on
([decision 0379](decisions/0379-an-archive-pass-reads-its-snapshot-on-a-connection-of-its-own.md)).
Past four, repositories take turns in the order they asked, one turn each, and
one with nothing new asks for its turn too but gives it back at once. A turn
lasts as long as the pass copies: four repositories copying a long history for
the first time hold back every other archive until one of them is done.

**What a lost store costs.** A write confirmed and not yet archived is in
Postgres alone, and is lost if Postgres's storage is lost before the next
pass finishes. A crash or a restart of Postgres loses nothing. Zero loss is a
synchronous replica of Postgres, which the substrate does not set up.

**A store that fails delays the archive and nothing else.** A pass that
fails leaves the archive at its last manifest; the server goes on serving,
the next interval tries again, and the delay grows. The server logs
`substrate: an archive pass failed; the server goes on serving, and the
archive falls behind until a pass finishes` with the error when passes start
failing, and `substrate: the archive is written again` with `failedPasses`
when one finishes. How far behind is too far is not decided, and nothing
stops the server for it
([#1314](https://github.com/geoah/substrate/issues/1314)); alert on the delay
yourself.

**A row that does not verify is copied from the archive's own line, or
stops the pass.** A pass holds every line it copies to the checksum the
`changelog` table stores beside it. Where a row's columns are not what that
checksum was stamped over and the pass is writing a piece the archive
already holds again (the small last piece, or one a compaction changed a
line of), it takes that one line from the piece it replaces, where that
copy is the line the table stamped, and goes on: the archive stays one cut
of the history as it was stamped, and the copy a repair comes from. It
logs `substrate: a row of the history does not verify, and the archive
keeps the copy of its line it already held` with the seq, once a process.
A row the archive holds no copy of, or whose copy is not the stamped line,
fails the pass with `two histories of the repository disagree: seq N: the
table's checksum is not the checksum of the row it holds`: the archive
stays at its last manifest and every pass fails at the same seq, as when
the store fails. Either way the pass notes the row, so a compaction stops
below it rather than stamp it again and one such row holds back the
compaction of everything written after it ([while a line is known not to
verify](#the-compaction-pass), [`repository compact`](#operator-recovery)),
and `repository verify --recanonicalize` names it in the table. The repair
is the row: write its columns in the `changelog` table back from a whole
copy of its line, which is the archive's piece that holds the seq (the
piece's name carries its first and last seq; the line is one JSON line with
its `sum`), or restore the database from a copy taken before the damage,
then check the table with `substratectl --dsn … repository verify
--recanonicalize`. The next pass goes on from the mark.

With `SUBSTRATE_METRICS` on, each open repository reports seven
gauges, labeled `repository` with its name:

| Series | What it says |
| --- | --- |
| `substrate_archive_pending_entries` | Changelog entries committed and not yet in the archive. |
| `substrate_archive_delay_seconds` | The age of the oldest entry not yet in the archive; 0 when the archive holds every entry. |
| `substrate_archive_last_pass_timestamp_seconds` | When the last pass that finished ended; 0 before the first. |
| `substrate_archive_failed_passes` | Passes in a row that did not finish; 0 after one that did. |
| `substrate_archive_missing_blobs` | Blobs the archived records hold whose bytes the archive lacks, because this server had lost them; every pass tries them again. |
| `substrate_archive_pending_blobs` | Blobs the archived records hold that the archive has not copied yet: a pass copies 1 GiB of them and publishes, and the next copies more. |
| `substrate_archive_stopped` | 1 while the archive is not as the database left it ([the contract's rule 4](#the-archives-contract)): the passes write nothing until an operator resolves it. |

`substratectl repository list` shows each repository's mark, the seq its
archive holds every line up to and how long ago it was written, and
`repository inspect` how far that is behind the changelog's head and how
many blobs it lacks ([operator recovery](#operator-recovery)). An archive is
a complete copy at its head only with `0 behind the head` and `0 blob(s)
missing`: a blob whose bytes the server lost is named in the manifest
(`missingBlobs`) rather than held up the archive. Both are what the last pass
reported, read from the database; `inspect` reads nothing of the store and
says so (`as last published`). `repository verify` reads the archive back:
every line of the newest manifest's pieces against the table's checksums,
every sealed value it selects, and every blob it holds, hashed against its
name, and, with the archive at the table's head, that every blob the records
hold is in it or named missing. What it could not prove it prints as `NOT
VERIFIED` with the reason, and each such reason is a finding but one: no
pass has published a copy to the store yet. A manifest gone from a store a
pass published to, a store that cannot be read, and history in an earlier
changelog dialect than the table's (until the next pass writes it again)
fail the check. Before counting on a copy, check both.

### The archive's contract

What the archive holds against, and what it does not, written down
([decision 0279](decisions/0279-the-archive-holds-against-a-written-contract.md)).
A review of the archive holds the code to this; a case this section excludes
by name is not a defect, and a rule that does not hold is.

**What the archive is.** A copy of what one database holds, made after the
commit. Postgres decides what happened and answers every read. The archive
may be behind, and how far is measured and reported. While the database
holds a repository's rows, nothing automatic takes the archive's word over
the database's.

**What the store must do.** Four operations: put, get, list, delete.

- A put writes a whole object or nothing. A get returns a whole object,
  "not there", or an error, and the three can be told apart. A list returns
  every name under a prefix or an error, never a part of them; the S3 store
  follows every page to the end, and an error in any page fails the whole
  listing.
- After a put or a delete has succeeded, a later get or list sees it.
- A put or a delete that failed or timed out has an unknown outcome: it may
  be applied later, at any time, whole.
- Nothing else is assumed: no conditional write, no order between requests
  in flight.

A local directory and S3-class object stores do this. The directory store
writes under another name and renames, inside its put.

**Words.** An **archive** is one life of a repository's copy in a store,
under its own id (`repositories/<repository id>/<archive id>/…`, its
manifests under `repositories/<repository id>/manifests/<archive id>/`).
An archive id sorts by when it was made. A new archive starts when a
repository is created, when it is imported (from an archive, an export or a
directory), and when an operator resolves a disagreement; an archive is never
continued by anything but the database life that started it. A **manifest**
is the one commit point of a pass: it carries an epoch and lists every
history piece, sealed value and spooled request it selects; blobs are
selected by the records, by digest. The **record** is what the database
keeps per repository about its archive (the `archive_records` and
`archive_objects` tables): the archive id; the manifest it last published,
its name and bytes; the exact bytes of the manifest it is about to publish,
if any; and one row for every object it has put or is deleting, written
before the request is sent.

**The rules.**

1. **A name never holds two contents, and a pass never selects an object it
   cannot vouch for.** Every object's name carries the id of the pass that
   put it (and a checksum of its bytes where its content does not name it
   already); a manifest's name carries its epoch and the hash of its bytes.
   A manifest selects only objects the pass put itself, or that the manifest
   it started from selected. An object no manifest selects is reused only by
   the process that put it; after a restart it is only ever deleted. Once a
   manifest has dropped an object, no later manifest selects that name.
2. **One snapshot.** A manifest describes the repository at one history
   position: every line up to it and none after, and the sealed values and
   the blobs as one database snapshot at that position saw them. Everything
   it selects was put, and the put succeeded, before the manifest is sent.
3. **One publication at a time, finished exactly.** Before a manifest is
   sent, its exact bytes are recorded as about to be published. A pass that
   finds one recorded puts those same bytes again and records it published;
   it never builds a different manifest in its place. Publication, and what
   may now be deleted, are recorded in one database transaction.
4. **The database goes on only in an archive that is as it left it.** Every
   pass, an idle one included, starts by listing the repository's manifests
   and marks (one list request per open repository per interval, so a
   manifest that lands late is met at the next tick whether or not anything
   changed):
   - the recorded archive has published nothing, and no manifest of it or
     of a newer archive is listed: go on (a recorded first manifest is put
     again; otherwise a first pass with names of its own);
   - the recorded archive is the newest listed, no deletion mark covers it,
     and its newest manifest is the recorded one, or the one about to be
     published: go on;
   - something published, and nothing of the repository listed at all: the
     store was emptied or replaced. A new archive starts, logged at error;
   - anything else (a newer or a different manifest than recorded, two
     manifests of the highest epoch, a newer archive, a deletion mark over
     the recorded archive, the published manifest gone): **stop**. The pass
     writes nothing and deletes nothing. The server keeps serving and says
     so: the log, `substrate_archive_stopped`, `repository inspect`. The
     operator decides (below). Nothing is ever merged.

   **Taking the archive never removes anything of the database until the
   whole snapshot it will install has been read, checked and is on local
   disk**: every piece against its checksum and every line against its own,
   every sealed value against its version, every spooled request, and every
   blob of the archive against its digest,
   copied to `<data root>/archive-take/<id>/<stage>/` with `staged.json`
   written last. **A staged copy has no authority of its own.** Only a take
   recorded in the database starts or continues a replacement, and it
   installs only the copy staged for exactly that choice: the repository,
   the archive and the manifest, by name and by the hash the manifest's
   name carries. **The staged copy is read as its restore will read it,
   twice**, to its end and writing nothing: every history piece against
   its hash and every line against its own, the sealed values, the spooled
   requests and the blobs, by the code the restore reads them with, and with
   them the restore's own checks of the manifest (its name, its dialects,
   its [ledger of repository migrations](#upgrading-the-binary), its data
   key under this host's `SUBSTRATE_CREDENTIAL_KEY` or the
   operator's listing in `SUBSTRATE_IMPORT_WITHOUT_SECRETS` on a host that
   has a key, its sealed values under that key:
   [restore without the credential key](#restore-without-the-credential-key)).
   Once before the choice is recorded, and again at the boot before
   anything of the repository goes, with the key and the listing as they
   are then. **The conversion is tried too**: a copy in an older changelog
   dialect has every line run through each conversion step the restore
   will run, kept nowhere, so a line a step refuses refuses the take, naming
   the seq and the step, while the repository is whole. The command is
   exclusive and a start serves nothing yet, so no server serves the
   repository while either runs: it is served when the server next serves,
   as it would have been without the take. A refusal at the boot leaves the
   repository whole and its choice recorded, and logs why; the next boot
   tries again. A take reads its copy twice for this, so it costs one more
   reading of the history than a restore, and the CPU of converting every
   line of a copy in an older dialect once. A copy from before the local
   namespace (dialect 6) is read once more before that: that step reads the
   repository's declaration and actor records first, so their lines are
   converted through the steps below it and folded into the records'
   versions as they are read. For such a copy the admission, like the
   restore, holds every version of the repository's declarations and actors
   in memory, one for each write of them, and nothing else of the history:
   a repository whose function bodies were rewritten often holds that much.
   **The fold is not tried.**
   After the removal, what can still fail is the database, the staged copy
   changed between the two readings, the rows a conversion step carries
   beside the lines, and the fold: a line the rebuild refuses stops the
   restore with the repository already removed. The boot logs the refusal
   with its seq, the repository is served by nobody, its row keeps the
   unfinished-import marker, and every boot tries it again from the staged
   copy; the choice stays recorded and the store keeps the archive it
   names. A binary that accepts the line (or, for a changed copy, removing
   `archive-take/<id>/<stage>/`, which the next boot stages again from the
   store) finishes it, and the repository is restored. `archive resolve --take-archive` stages,
   in a directory of its own, before it records the choice; a read or a
   check that fails records nothing and changes nothing, an earlier choice's
   copy included, says why, and the choice is still the operator's. A second choice is
   staged beside the first and replaces it only once it is recorded. The
   record is the control plane's (`archive_takes`), so it outlives the
   repository's rows: the boot that carries the choice out stages the
   recorded manifest again only if its copy is not there whole, then drops
   the repository's rows and files and restores from that copy alone,
   never reading the store again, and the restore's last transaction ends
   the take. A crash between the staging and the replacement leaves the
   repository whole and the copy staged, and once the choice is recorded
   the next boot replaces it; a copy staged with no choice recorded is
   removed by an ordinary boot, never installed. A crash after the rows
   went leaves no row, the record and the copy, which the next boot
   restores from. A deletion of the repository ends its take in the
   transaction that begins the deletion. The boot reads `archive-take/`
   only to find the copy a record names, and removes every other.
5. **A pass deletes only what the record accounts for**, and only after the
   publication that drops it is recorded: what the manifest it started from
   selected and the new one does not, the manifest before itself, and its
   own database's objects from earlier processes that no manifest selected.
   It never deletes an object the record does not hold. A row says a delete
   is about to be sent before it is sent.
6. **Lines are compared in one place only**: the first boot over a directory
   a release before the archive wrote. Every line both hold is compared,
   before the history is converted, so both are in one dialect; then the
   directory is set aside, the history converted, and a new archive
   published. No per-line record of a conversion is kept.
7. **A deleted repository stays deleted.** A deletion records on the
   repository's row that it began (from then on nothing serves it, no pass
   runs on it, and a boot finishes it), writes a mark under an id of its own
   past every archive the store shows and the one recorded, then removes
   every other object of the repository. A mark covers every archive older
   than it: no boot restores one, whatever lands later, and no pass writes
   in one. Bringing it back is an explicit import, which starts an archive
   past the mark.
8. **Readers.** A restore with no rows takes the newest archive's newest
   manifest, when no mark covers it, checks every object it selects as it
   reads it, installs that one snapshot and its record together, and starts a
   new archive. Two manifests of the highest epoch are reported and not
   chosen between. A manifest a newer one replaced is not a recovery point.
   `repository verify` and `repository inspect` say what they proved and what
   they did not: the recorded manifest is there; every object it selects is
   there with its bytes; every line's checksum; objects the record does not
   hold, as a count, which a listing that fails makes unknown and a finding,
   never zero. An archive in an older dialect than the table, a store
   that could not be read, and an object that went while it was read (read
   again once) are reported as not verified, never as fine.

**What it does not hold against.**

- **Two databases publishing into one archive.** Not supported and not
  safe: each stops when it sees the other's manifest, and by then either may
  have deleted what the other still selects.
- **A store that shows an old or a partial listing, or loses an object after
  answering.** Not supported. `repository verify` finds a loss when it is
  run and can read the store; it cannot prove the store hides no other
  manifest.
- **Postgres's storage lost.** What was confirmed after the last published
  manifest is missing from the repository rebuilt from the copy.
- **The database restored from a backup while the server runs.** Stop the
  server first.
- **A directory store on a network mount that hangs in the kernel**, where
  no timeout reaches.
- **Bytes after deletion.** A put applied late can leave an object no
  manifest selects. Nothing reads it, and `verify` counts it; the archive
  does not promise that deleted bytes are gone from the store.

**Why a database restored from a backup is safe without being declared.** A
restored database has forgotten what it did after the backup. If that
forgotten future published a manifest that is in the store, rule 4 sees a
manifest the record does not hold and stops. If its manifest was still in
flight, the restored database goes on, and when the manifest lands it is
either below the current epoch (ignored, reported, and left) or at or above
it (rule 4 stops at the next pass). A delete from the forgotten future
targets only an object a publication it recorded had dropped, which rule 4
saw, or an object no manifest selected, which rule 1 never selects after a
restart. A put from it lands under a name nothing else has. So nothing the
current manifest selects is removed by a request the database has
forgotten. After restoring Postgres, still run `archive resolve
--keep-database`, which starts a clean archive at once.

**When the passes stop.** `substratectl --dsn … archive report <repository>`
lists every archive and mark the store holds of the repository and says
what the database and the archive's newest manifest each hold that the
other lacks: the lines (compared only when both are in one changelog
dialect), the sealed values by ref, the blobs by digest. Then, with the
server stopped:

- `archive resolve <repository> --keep-database` starts a new archive the
  next pass writes from the database whole. The old archive stays in the
  store; `archive remove <repository> <archive id>` removes it, and refuses
  the archive the database writes and a deletion mark.
- `archive resolve <repository> --take-archive` stages the newest archive's
  newest manifest whole on local disk, checked (above), records the choice,
  and has the next boot replace the repository by that copy: every row and
  file the server holds of it goes, the archive's snapshot comes in, and a
  new archive starts. What the database held that the archive lacks is
  lost. A snapshot that does not read or check whole is refused when the
  command runs, and nothing changes. Run again, it records the later
  choice in place of the earlier; `--keep-database` after it ends the take.
- `archive import <repository id> <archive id>` restores a repository the
  database does not hold from one archive, past a deletion mark. `--name`
  restores it under another name than its manifest gives
  ([restore under another name](#restore-under-another-name)).

**Verifying the archive without Postgres.** `archive verify <repository id> [archive id]`
verifies the archive in `SUBSTRATE_ARCHIVE` directly (its manifest, pieces and
line checksums, sealed objects and, with `SUBSTRATE_CREDENTIAL_KEY`, decryption
under its DEK, spooled requests, and archived blobs) without connecting to
Postgres, either offline against a backup or beside a running server.

**The first copy of a long history, and a restart.** An object no manifest
selected is only ever deleted after a restart (rule 1), so a process stopped
in the middle of a pass loses what that pass put. A pass copies blobs 1 GiB
at a time and publishes between, so a restart loses at most a step of them.
The history cannot be cut that way, because a manifest is one snapshot: a
process stopped in the middle of the first copy of a long history (after an
upgrade, or a new archive) copies it again from the start. Let the first pass
finish before a planned restart: `repository inspect` shows the archive
behind the head while it runs, and `0 behind the head` when it is done.

## Diagnosing slow writes

For ordinary writes and locked compaction transactions the server logs
`slow changelog write` when waiting for or holding the repository lock
takes at least a second. Look for a long `lockHeld` on the same repository
as a long `lockWait`. The operation names the Go caller. A wait with
`acquired=false` ended without acquiring the lock. These timings exclude
the admission queue and the connection pool.

The line says what the write was, with no record's id and nothing it holds:

| Field                          | What it says                                                                           |
| ------------------------------ | -------------------------------------------------------------------------------------- |
| `function`                     | The function most of its effects are of, and how many others wrote with it             |
| `trigger`                      | `record` or `fire` where a trigger ran it, a fire being a schedule's or a webhook's    |
| `route`                        | The pattern of the API route behind it, an agent run's being the one that started it   |
| `kinds`                        | The kinds it named or wrote, most first, five at most                                  |
| `effects`, `entries`, `bytes`  | The effects handed to it, the history lines it wrote and the bytes of their payloads   |

A list is written whole for every entry it gains, so many `bytes` in few
`entries` point at a long one.

Interactive chat saves can wait up to two minutes within the turn lease
without repeating a model or tool call.

### A list that keeps growing

A write that leaves more than 1,000 references in one property logs
`long repeated reference` with its `kind`, `property` (`reactions.users` for
one inside an object) and `entries`, once a day for each record while the
process runs. Every entry such a list gains writes the whole list into the
history again, about 37 bytes of it for each entry as Postgres stores them,
so a list of 28,600 writes 1 MB for each new one. A kind that states no
[`retention`](vocabulary.md#the-reserved-keys) keeps every one of those lines
([decision 0382](decisions/0382-a-list-is-whole-in-every-history-line-that-changes-it.md)).

Stop the growth in what writes the list:

- Where you declare the kind the list names, declare the reference on it and
  drop the list: [`referencedBy`](api.md#what-points-at-each-record-referencedby)
  reads it from the other side.
- Where another package declares it, as a provider does its messages, write
  one small record for each pair, with a reference to either end.
- Where the newest entries are enough, have the function stop at a few
  hundred.

Then take back what the list has written. The lines stay until the kind has a
shorter retention, so give it one, on the kind if it is yours or as an
override if it is not:

```yaml
kind: substrate.reamde.dev/core/retention
metadata:
  id: links
data:
  properties:
    appliesTo:
      ref: substrate.reamde.dev/core/kind/ada.example.com/reading/link
    retention: P7D
```

It applies to every record of the kind. From then on the
[compaction pass](#the-compaction-pass) folds the lines older than that into
one for each record, which holds its latest state. The archive drops them
too, and Postgres reuses the space.
[`repository history`](#reclaiming-disk-space) says how much each kind's
lines hold before and after.

## The compaction pass

Each repository runs a compaction pass every `SUBSTRATE_COMPACTION_INTERVAL`
([decision 0300](decisions/0300-a-paced-pass-compacts-what-is-past-each-kinds-retention-and-forgets-old-deletions.md)).
It replaces a record's entries past its kind's retention with one
[state entry](stored-format.md#state-entries), the record's whole state as of
the newest entry it replaces: the latest state of every record stays, and so
does every entry inside the retention. A kind that keeps everything is left
alone. A record a package ships is compacted like any other: an open or the
package's upgrade writes such a record again unless the hands that wrote it
show its owner changed or deleted it, and a state keeps the hands of every
entry it replaces ([decision
0319](decisions/0319-the-hands-that-wrote-a-shipped-record-outlive-its-history.md)). An entry's age is its own
time. A pass compacts no further than the retention in force when it runs: a
retention changed, or an [override](vocabulary.md#the-reserved-keys) written,
takes effect at the next pass for every record that pass has not yet
reached, and what earlier passes compacted stays as they left it. The pass keeps, per kind, the seq it
has compacted up to, and each pass works the stretch between that and the new
cutoff, reading only the records with a line in it (and the effects other
records' lines carry on them, from an index the write path keeps), never the
whole history.

It works in batches of 25 records, 1,000 lines of their history or 32 MiB of
those lines, whichever comes first, each one transaction that holds the
changelog lock a write waits for; a record whose history is past that is
compacted alone, in steps. The 32 MiB are counted beyond the largest line a
batch reads, so a batch of records reads at most 32 MiB and one line, and a
line larger than 32 MiB is that one line, beside up to 32 MiB of others. A
step reads up to 1,000 new lines and the lines the record retains below the
step before (the state that step left, and what a hold keeps), so fewer than
2,000, and it always takes at least one new line. It cannot leave out what
it retains, which it replays from, and the first step of a record in a pass
cannot tell that from new lines; so that step, and one whose first new line
would pass 32 MiB, take the line that passes it. What a record retains is
under 32 MiB beyond its largest line, or the record is passed by, so such a
step reads at most 32 MiB beyond the two largest lines it reads: two
retained lines of 30 MiB and a new one of 30 MiB is 90 MiB. No record waits
on its bytes alone.

The 32 MiB are the lines' size as Postgres stores them, compressed where it
compressed them, read without reading the lines. What a batch holds in
memory is its lines decompressed and decoded, so it depends on how they
compress: a sync's saved position, a list of ids and timestamps, measured
about twice its stored size, an opaque value its stored size, and a value
that compresses ten to one takes ten times its stored size. For the shape
measured, a batch holds about one archive piece (64 MiB) of text.

Three reads are outside these bounds. A batch that removes the line ending
a transaction verifies that whole transaction's lines, and an erasure's
step verifies the whole transaction of every line it edits (a merge's copy,
a saved position, an intent), which a sync's page of records can make long;
neither bound counts them
([#1453](https://github.com/geoah/substrate/issues/1453)). And a forget's or
a permanent delete's check for an earlier permanent deletion that took a
former id reads the record's lines below that deletion, where the record
has one. An erasure (below) is held to the bounds too, in steps, but where
what a record keeps below the lines a step takes (its merges' lines and its
id trail) passes a bound alone, each step reads that and one new line. Beside its
records' lines, a batch's transaction also reads the repository's barriers
(the lines its parked failures, drains and parked webhook fires name), which
grow with what waits to be delivered, not with the history.
The scheduled pass sleeps as long as each batch took and stops after two minutes,
leaving the rest to the next pass, so about half of its two minutes are
pauses, and it runs every `SUBSTRATE_COMPACTION_INTERVAL` (an hour by
default, a minute at least). After an upgrade, a long history is therefore
brought within its retention over many passes, days or weeks at the
default; nothing is lost by the wait, and a shorter interval shortens it. A
pass stopped anywhere (a stop, a crash) leaves the history whole, and each
batch's commit keeps how far its stretch got: the next pass goes on from
the last record finished, before it starts another stretch, so a stretch
longer than one pass is done over several and no record is read twice.

By default it keeps every deletion: a purged record keeps its deletion and
what its kind's retention keeps of its history, as a live record does, and
the repository's **horizon** stays at 0 ([decision
0334](decisions/0334-every-deletion-is-kept-unless-a-deployment-sets-how-long.md)). A
deployment that sets `SUBSTRATE_DELETIONS_KEPT` to a duration has the pass
**forget a deletion** older than that: every entry of a purged record goes.
A client that resumed from before it would never hear of the deletion, so
the horizon moves to the line the deletion was on, and a `from=` below it is
answered `410 compacted`; the change page names the horizon. A horizon an
earlier build moved stays where it is, and what it forgot is not brought
back. The deletion of a record a package ships, and
of a bundle record, is kept instead: the record's own entries go as they
would, but its deletion's line stays for good, with the hands that wrote the
record and no value, and moves no horizon, so neither an open nor an upgrade
writes the record again, and the operator's install list installs no package
an owner removed ([decision
0319](decisions/0319-the-hands-that-wrote-a-shipped-record-outlive-its-history.md)).
Keeping a deletion is not a [permanent delete](api.md#the-records-route): it
takes what forgetting any deletion takes, and none of what a permanent delete
also reaches, such as a change request on the record, a merge's or a split's
own record, a copy a mapping made of it or a trigger's saved position. No deletion past an enabled record trigger's
cursor is forgotten, so a trigger that stands still holds the horizon back,
and `repository history` names it; one that is not enabled holds nothing,
and the pass starts it over from the beginning, once, before it forgets past
it. Forgetting is held to the same bounds: purged records are forgotten as
many at a time as 1,000 lines of their history or 32 MiB of them admit, and
one with more is first compacted in steps up to its purge, whatever its kind
keeps, then forgotten. One that still keeps more, under a line something holds or the
purge of an earlier life, is passed by, and its deletion stays until a
later pass can forget it. A purged record with a line that must stay, such
as one a parked failure names, keeps every line until it goes. So does any record such a line, a
drain's or the webhook spool holds part of, even one whose every line is
held: each pass retries one batch of a kind's held records, in turn, within
the same bound as a window's, so a hold that lasts takes no more of a pass
than that, and `repository history` counts the ones that wait, how many
passes a round of their retries takes, and whether the last pass finished or
ran out of its budget. What the pass leaves, and counts there among the
held: a record that keeps 1,000 lines or more, or 32 MiB beyond its largest
line, below a line something still holds, which it passes by after the step
that finds it so and retries within the bounds at each later pass. The history of a record from before it
was purged and written again is kept with the purge, whatever its retention:
a compaction that meets the purge compacts nothing under it
([#1401](https://github.com/geoah/substrate/issues/1401)).

**While a line of the history is known not to verify, nothing is compacted
or erased at or above it, and the repair comes first.** A line is known once
a reader that writes anyway meets it: `repository compact`, the pass's own
reads, the pass's first derivation of its index, an erasure, and the archive
pass where it refuses the row (`repository verify` reads and writes nothing,
and notes nothing). The note outlives the failure that found it. So one such
line holds back the compaction of everything written after it, for every
record, and a permanent delete made meanwhile deletes the record and holds
its history's erasure, intent kept, with the reply naming the seq.
`repository history` names every noted seq, and each
pass held by one logs `substrate: a line of the history does not verify`
once, with the seqs. Each pass reads each noted row once, and the first pass
after the row is [written back](#the-archive) from a whole copy drops the
note and goes on by itself, the held erasures included.

What stays open is damage no reader has met: a batch of the pass finds a
record's lines by their `kind` and `record_id` columns and by the index of
the effects a line carries for other records, so a line whose damage
changed those is not among the lines of the record it was written for.
Until some reader meets such a line, a batch can place a state above it
without the effect it was written with, and an erasure can leave a value in
it. `repository verify --recanonicalize` reads every line and names it.

**A permanent delete erases the record's history** (a forget, the history
before a live record's current state), in a transaction that follows the
delete's own ([api](api.md#the-records-route),
[decision 0304](decisions/0304-a-permanent-delete-erases-the-records-history-and-the-intent-is-in-the-history.md)).
What remains to erase is written into the history, so a crash, a rebuild or
a restore between the two leaves it there, and each pass finishes what
waits: a crash's leftover, a trigger that has delivered the deletion, a
line written back. An erasure longer than the pass's bounds is done in
steps, each a transaction within them
([decision 0330](decisions/0330-an-erasure-longer-than-the-passs-bounds-is-done-in-steps.md)):
the request takes the first and answers pending, and each pass spends a
quarter of its time on pending erasures, a step of each in turn, before it
compacts. A record is erased in one transaction only where its lines, the
merge lines that copy it and the trigger lines written since its first line
fit within the bounds together. On a repository whose triggers hold a long
delivery history, every permanent delete and every forget of an older
record therefore reads pending for some passes. Measured, a GiB of trigger
lines of 100 KB takes about 32 steps, two to three passes, and a pass
spends 30 seconds on erasures, half of it pauses. Lines under 32 KiB are
held by the line bound instead, a thousand a step. One whose step fails is noted, saying why, and tried again at the
next pass; the erasures behind it and the compaction go on. `repository
history` names each waiting erasure and since when, how far its search for
saved positions has read, and what holds it. After an upgrade, an import or a restore, whose history came in
without the write path's index of it, an erasure also waits until the pass
has derived that index: one pass on a small history and many on a long one,
a pass an hour by default (`SUBSTRATE_COMPACTION_INTERVAL` shortens it). The
reply and `repository history` say that it waits, and finishing does not
pass it. A forget erases across a merge or a split the record took part in,
and across an earlier permanent deletion of it a release before this one
kept, but is refused, saying so and leaving nothing, where that deletion took
a former id a merge had given the record
([#1401](https://github.com/geoah/substrate/issues/1401)); what the record's
merge's and split's own records copied of it stays with them, and the reply
names each ([#1408](https://github.com/geoah/substrate/issues/1408)). The
table holds no value of the record once it is done, and the
archive once its next pass has published; a store whose versioning or
retention lock keeps replaced objects keeps them, by its own policy. A
restore starts an archive life of its own, and the life it read keeps what
it held, as an export or a database backup taken before the delete does.
An erased value also stays in Postgres's dead tuples and WAL, on the
primary and on any replica, until Postgres reclaims them, as a secret's old
ciphertext does ([a deleted secret](#a-rotated-or-deleted-secret-stays-in-older-backups)): the substrate does not control when.
What the record owns is tombstoned for the sweep, as a purge always did, and
its own history stays until it is permanently deleted itself, or, on a
deployment that sets `SUBSTRATE_DELETIONS_KEPT`, until the pass forgets old
deletions past it
([decision 0305](decisions/0305-a-permanent-delete-reaches-what-holds-the-records-values-and-not-what-it-owns.md)).
A copy made under a mapping since removed is out of its reach too: forget
the history of the record that holds it.

A trigger's function that stops partway through a delivery saves where it
was, and that saved position can hold values of whatever the function was
listing. The erasure strips the saved positions of the deliveries that were
about the erased record, including one that already finished, as long as
that record's line is still in the history. It does not find a saved
position once the record's own line has been compacted, nor one saved by a
delivery about another record whose function happened to be listing the
erased one. Such a position sits on the trigger's delivery lines, which
`core/trigger` keeps seven days ([decision
0320](decisions/0320-a-triggers-own-history-is-bookkeeping-and-keeps-seven-days.md)). A
week is when a line becomes the compaction pass's to take, not when it
goes. A pass that reaches it replaces it with the trigger's ledger entry,
which holds where the trigger stands and no position a drain of it no
longer needs. A pass works about a minute an hour at the default interval,
a long history takes many passes, and a line a parked failure, a parked
webhook fire or the webhook spool holds stays, with what is under it, until
the hold ends, as does a record the pass passes by. A drain that has not finished, parked or
not, keeps its position in the trigger's resume row and in that ledger
entry until it ends, and the week starts then. `substratectl repository
history` shows what the pass has done and what it holds back. A permanent
delete of the trigger does not take its saved positions with it: its
erasure passes the trigger's delivery lines by. A history within the pass's
bounds, erased in one transaction, keeps every one of them; a longer one,
erased in steps, keeps those its last step reaches, at most what fits within
the bounds, and the steps before it leave the trigger's ledger entry in
place of the rest (see
[#1471](https://github.com/geoah/substrate/issues/1471)). Otherwise a saved
position stays as long as a retention override for `core/trigger` keeps
the lines. Like every value a compaction removes, it
stays in the archive until its next pass publishes, and in a backup or a
database's dead tuples and WAL until those go.

A record a package ships is erased too, and its `gc` line, which names who
deleted it, is never forgotten, so neither the next open nor an upgrade
writes it again; a forget of one is not a write of it, and the next open
treats it as it did before ([decision
0319](decisions/0319-the-hands-that-wrote-a-shipped-record-outlive-its-history.md)).
A shipped record the delete takes with the record, merged into it or owned
by it, stays deleted the same way: the engine's purge of it acts for the
person who deleted, and counts as theirs ([decision
0311](decisions/0311-a-purge-the-engine-writes-for-a-hand-is-that-hands-deletion-of-a-shipped-record.md)).

The first archive pass that starts after a compaction writes again only the
pieces holding a line it changed; one already running publishes the cut it
read first. For an offline pass under the same policy, use
`substratectl repository apply-retention <repository>`. The separate
`repository compact` command overrides the retention of **every kind**,
including those set to `all`, up to the requested seq or the head.

## Reclaiming disk space

The [maintenance runbook](../skills/substrate-runbook-maintenance/SKILL.md)
walks an agent through the measurements below and asks for approval before
making changes. It ships with the [runbooks plugin](../README.md#upgrading).

Postgres can reuse space left by updates, deletes and rolled-back writes
while the table files stay large. You can return that space to the
filesystem **without shortening history**. If you also want to reduce the
history you keep, do that first so you only rewrite the tables once.

**Upgrade and measure.** Before upgrading, stop the writers and verify a
backup of Postgres and a matching copy of the data root and archive. Secure
the credential key separately. Keep the backup independent of the running
archive, which follows compaction.
Start the upgraded server once and use its matching `substratectl`. Migration
0034 sets the autovacuum vacuum scale factor to 5% on `records`, `refs`,
`property_marks` and `changelog` where the cluster setting is higher and the
table has no override. TOAST inherits it unless separately configured.
This can increase background I/O and make space reusable sooner. Startup
does no table rewrite for this migration.

With the server running, use its database, data root, archive settings and
credential key for the [operator commands](#operator-recovery).

```sh
substratectl database reclaim
substratectl repository list
substratectl repository history ada.example.com
substratectl repository verify ada.example.com
```

The first command reports allocated bytes across all repositories in the
selected tables, including indexes and TOAST. Estimated dead rows cannot
tell you how much space a rewrite will save. The history report shows
payload sizes by kind after storage compression (`storedBytes` in JSON)
and as JSON text (`bytes`). Neither includes row or index overhead. The
archive, blobs and Postgres WAL are separate from these measurements.

If you parse the history table, replace `BYTES` with `STORED BYTES` and
`JSON BYTES`, and read `RETENTION` before `OLDEST`. The order and `SHARE`
now use stored payload bytes. Scripts can use `-o json` to read the named
fields instead.

Check the last pass, progress through the index of effects on other
records, per-kind windows, holds and damage. Compare again after a scheduled
pass. A count of zero deletes since Postgres last reset its statistics
cannot establish that compaction failed. Seven days of trigger history
(`P7D`) still leaves the latest state, delivery positions and remembered
deletions. A pass that runs out of time resumes at its checkpoint. Check
`SUBSTRATE_COMPACTION_INTERVAL` and the server's logs if progress stalls.
Resolve verification failures before proceeding.

**Optional history cleanup.** For a Google mirror, review the
[account storage settings](bundles-catalog.md#google) before a full sync.
Clearing a value can leave its earlier copies in history. To keep only
30 days of event changes plus the state at the cutoff, the owner can run
the following against the live API. If an override already exists, edit
its record instead. This affects all Google calendars in that repository.

```sh
substratectl retention providers.substrate.reamde.dev/google/calendarevent
substratectl apply -f - <<'YAML'
kind: substrate.reamde.dev/core/retention
data:
  properties:
    appliesTo:
      ref: substrate.reamde.dev/core/kind/providers.substrate.reamde.dev/google/calendarevent
    retention: P30D
YAML
substratectl retention providers.substrate.reamde.dev/google/calendarevent
```

Separately, `SUBSTRATE_DELETIONS_KEPT=720h` permits forgetting the entire
history of eligible records purged over 30 days ago, even for kinds that
keep `all`. The server setting applies to **every repository**. The default
`0` remembers deletions indefinitely. Use the intended value in the offline
command's environment too. A resume below the new horizon gets
`410 compacted` and needs a fresh read. Changing either policy back cannot
recover discarded values. The next scheduled pass can start removing them
as soon as the policy takes effect.

**Maintenance window.** Stop every Substrate server using this database.
Leave Postgres running. If you want to catch up on retention now, run
`substratectl repository apply-retention ada.example.com` once for each
chosen repository. It runs even with scheduling off. The pass skips the
sleeps and two-minute deadline, keeps the usual batch limits and commits
each batch. Pending erasures still have their 30-second window and can
need another pass. Inspect `repository history` again for holds, damage or
work left for later passes. A stopped pass can be run again. Skip this
command for physical cleanup alone.

As the table owner, run `substratectl database reclaim --apply` for all
tables in the preview, or add `--table refs` for just the reference table.
This affects **all repositories** in the selected tables. Each
[Postgres VACUUM FULL](https://www.postgresql.org/docs/current/sql-vacuum.html)
needs an exclusive lock and space for another copy of the table and indexes,
plus temporary files and WAL. Check free space first. The command works
smallest first, waits at most ten seconds for a lock and reports before
and after sizes. Each table commits separately. If a later one fails,
use the preview and `--table` to resume. A rewrite can save little or even
grow a table.

For the supplied Compose file, this sequence reclaims space with all
history intact. The optional retention step belongs between stop and
reclaim, using the same volumes and settings.

```sh
docker compose exec substrate substratectl database reclaim
docker compose stop substrate
docker compose run --rm --no-deps --entrypoint substratectl substrate database reclaim --apply
docker compose start substrate
```

If you have chosen to remove eligible history, this is the optional
command to insert after stopping the server. It reads the credential key
the supplied entrypoint normally loads. The supplied Compose file keeps
every deletion. To opt in for this one pass, add
`-e SUBSTRATE_DELETIONS_KEPT=720h` before `--entrypoint` only after
reviewing the consequences above.

```sh
docker compose run --rm --no-deps --entrypoint /bin/sh substrate -c '
  set -e
  SUBSTRATE_CREDENTIAL_KEY="${SUBSTRATE_CREDENTIAL_KEY:-$(cat /keys/credential.key)}"
  export SUBSTRATE_CREDENTIAL_KEY
  exec substratectl repository apply-retention ada.example.com
'
```

After restarting, repeat the measurements. If history changed, let the
archive pass publish the changed pieces and run `repository verify` again.
A rollback to a binary that predates the migration needs the pre-upgrade
database and corresponding files.

## There is no LLM configuration

Without an [operator defaults](#operator-defaults) file the server takes no
LLM endpoint, no key and no embedding model. Completions
and embeddings alike are bought through a repository's own
[`llm/provider`](agents.md#providers) records, which carry the wire, the
endpoint, the key and (for embeddings) the model. The process holds no bearer,
so no host-wide key can reach a repository-chosen endpoint. The provider
clients read nothing from the host either: `ANTHROPIC_API_KEY`,
`ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL`, `ANTHROPIC_CUSTOM_HEADERS` and
Anthropic profile files are ignored, so setting one on the server changes no
request.

Three consequences an operator meets:

- A fresh repository has three keyless provider rows (`openai`, `anthropic`,
  `gemini`) and the shipped assistant, Moss, which names `anthropic`. It
  refuses at dispatch until that row's `apiKey` is written.
  [Registering a provider](agents.md#registering-a-provider) is the write.
- Hybrid search returns its lexical arm alone until one row declares
  `embedModel`, and the vectors it buys name that row and that model, so
  re-pointing either stops the older vectors being scored. `substratectl
  --dsn … repository reembed <repository>` queues their replacement and the
  drain loop buys the vectors a batch at a time, so an interrupted re-embed
  resumes by itself. A value the endpoint refuses (HTTP 400, 413 or 422) moves
  to the back of the queue with a warning in the log rather than stopping it,
  unless the endpoint refuses a known-good input too, which stops the pass
  with an error and moves nothing
  ([0173](decisions/0173-the-embed-drain-packs-values-into-capped-requests-and-sets-a-refused-one-aside.md)).
  A refused value is tried again, and warned about again, each time the queue
  reaches it; editing its text, or dropping `embed` from its property, ends
  that. There is no REST verb for it: it is an operator command,
  run on the box ([operator recovery](#operator-recovery)). A gateway swapped behind an unchanged row and model name
  is invisible to the provenance columns, so that case takes `reembed --all`.
- A repository restored from its archive queues every embeddable property
  by itself, because the vectors were never in the archive
  ([backups](#backups)).

## Operator defaults

An operator who pays for the people it invites names one file in
`SUBSTRATE_OPERATOR_DEFAULTS` ([decision 0235](decisions/0235-an-empty-key-on-an-operator-listed-provider-row-runs-on-the-operators-transport-under-a-daily-allowance.md),
[the plan](plans/host-defaults.md)). An operator default is a key the file
supplies, used only where a repository holds none of its own. Without the
file the server behaves as the section above says. With it:

- A live `llm/provider` row with an empty `apiKey` whose id the file lists
  runs on the operator's entry whole: its wire, base URL, key, headers,
  request defaults, cache, title model, models and prices. Nothing on the row
  but its id reaches the request. A row with its own key is the person's, and
  a deleted row stays deleted until the person creates it again without a
  key.
- Where no row declares `embedModel`, the file's one `embeddings` entry buys
  the repository's vectors, stamped with the provider id `(operator)`, which
  no row id can be.
- A function the file lists under `functionSecrets` (Firecrawl's `websearch`
  and `webscrape`), of a package installed as the published provider, gets
  the file's key as `config.settings.apiKey` while the repository's own
  `apiKey` secret for that package is empty, and none of the repository's
  settings beside it, so a `baseUrl` the person wrote never reaches a call the
  operator pays for. The key never becomes a record. A copy of the package
  in the repository's local namespace, `~`, such as an earlier copy of the
  Firecrawl sample, never gets it
  ([decision 0234](decisions/0234-firecrawl-is-a-provider-whose-tools-are-offered-to-agents.md)).
- Every operator-paid call first reserves its worst-case cost against the
  allowance, per repository and per UTC calendar day, and settles to its
  reported cost after. The allowance is `budget.centsPerDay`, or the
  repository's own line under `budget.repositories`, keyed by its id (`rnd-…`,
  from `substratectl --dsn … repository list`) or its full name
  ([decision 0314](decisions/0314-an-owner-overrides-an-agents-budgets-and-the-operator-sets-each-repositorys-allowance.md)).
  Prefer the id: it never changes, and a name stops finding the repository
  90 days after a rename. Two lines that find one repository hold the
  lower, and the start logs a line that finds none, finds one by a former
  name, or finds one another line found. A repository resolves its line at
  its first read, so one registered later under a listed name takes it
  too. An agent's own spend caps hold beside the allowance
  ([the daily spend cap](agents.md#the-daily-spend-cap)), so a person whose
  agent declares less than their allowance raises the agent's cap
  themselves. An older binary refuses `budget.repositories`, so remove it
  before rolling back; a function call reserves its
  `pricePerCall` and settles at it once its body may have started, or at
  nothing when the runner never started it. A call that reports no
  usage, or only part of it, counts at that worst case, unless it reported
  nothing and failed before the vendor could bill it: it never left, or the
  vendor answered a redirect or a 4xx. The reservation covers one attempt, so an
  operator-paid Anthropic call is not retried after a 5xx, a dropped answer
  or a timeout; a 429 is still retried. At the limit a trigger is held, and a
  chat, a call or a search's semantic arm is refused with `403 guard`, reason
  `quota`, naming the site: "today's allowance from Example is used up; it
  resets at 00:00 UTC; add your own key to keep going". The site's name comes
  from `site.yaml` ([a site for the deployment](#a-site-for-the-deployment)),
  and is "this server" without one.
- A key the vendor refuses, the operator's or a person's own, reads
  `failing` on the operator defaults read with the vendor and the status
  ("OpenAI refused the key (401)") until a call the vendor accepts or a new
  key is written. A refusal is a `401`, or a `403` whose error names the key
  (`authentication_error`, `invalid_api_key`); a `403` about one request (a
  region, a model, a missing permission, moderation) fails that request
  alone. A refusal of an operator key reads in every repository the key
  serves; a person's own key's reads in their repository alone. An agent
  call on a refused key answers `503 unavailable` with the reason
  `key_refused`, and a chat turn ends with an `error` event, both with the
  plain refusal, and the vendor's own words go to the log. The embed drain
  stops calling a refused key until a backoff ends: a minute after the
  refusal, doubling with each refusal after it, up to an hour, and one drain
  asks per step however many repositories the key serves: the first that
  has a request to send. The server holds this in memory, so a restart
  forgets it: the slots read ready until the next call meets the refusal
  again. It holds at most 4096 provider rows across repositories, and past
  that drops the row touched longest ago.
- A published provider listed under `oauthClients` signs in through the
  operator's OAuth client wherever its client input resolves to no record of
  the person's
  ([the operator's OAuth client](bundles.md#the-operators-oauth-client)).
  Each account records which client its grant came from; after the client
  changes, the account asks for a reconnect instead of refreshing. Removing a
  provider from `oauthClients` is such a change for the accounts connected
  through your client: they ask for a reconnect at their next refresh.
- Each package under `install` is installed through the catalog at
  registration, and at a repository's first open under a file that lists a
  package the repository has never held. A package whose bundle record its
  changelog ever held, including one the owner since uninstalled, is not
  installed again, and that survives a rebuild and an export restored
  elsewhere, because the changelog travels with it. A failed install is
  logged, tried again at the next open (in practice, the next restart), and
  shown as `install-failed` with the error on the package's `oauth` item and
  its `function` item, whichever the file lists.
- Each vendor under `speech` (`openai`, `elevenlabs`, `soniox`) transcribes
  on the operator's key, a recording sent whole or a live session the app
  streams to the vendor with a short-lived credential the server mints.
  A recording is charged at its length, a live session at its longest,
  `maxLiveSeconds`, because the server never sees its audio. The vendor
  closes a session at that length, so only `elevenlabs` and `soniox` take a
  `liveModel`: OpenAI cannot be told to end one, and a `liveModel` under
  `openai` is refused at boot ([speech to text](speech.md)).
- `GET /api/v1/operator/defaults` answers each slot, its source, whether the
  operator offers it, and today's allowance, and discovery lists the
  `operatorDefaults` feature ([operator defaults](api.md#operator-defaults)).

```yaml
install:                           # published providers every repository gets once
  - providers.substrate.reamde.dev/google
oauthClients:
  providers.substrate.reamde.dev/google:
    clientId: 1234.apps.googleusercontent.com
    clientSecret: {file: /run/secrets/google-client-secret}
    notice: >-                     # optional; shown beside the provider's sign-in
      Example's Google sign-in is in testing. Ask Example to add your Google
      address before you connect, and expect to reconnect once a week.
llm:
  openai:                          # the llm/provider row id it serves
    wire: openai
    baseURL: https://api.openai.com/v1
    apiKey: {file: /run/secrets/openai}
    models:                        # the only models it serves, each priced in USD per 1M tokens
      - {model: gpt-6.2-sol, inputPer1M: "2", outputPer1M: "10", contextWindow: 272000}
      - {model: gpt-6.1-terra, inputPer1M: "1", outputPer1M: "5"}
    maxOutputTokens: 16000         # sent where a request names none, caps one that names more
    titleModel: gpt-6.1-terra      # optional; one of models
    defaults: {reasoningEffort: low}   # optional; request params under the agent's own
    cache: {key: true}             # optional; ttl, key and breakpoints as on a row
    headers: []                    # optional; [{name, value}]; Idempotency-Key and X-Idempotency-Key are refused
    embeddings: {model: text-embedding-3-small, per1M: "0.02"}   # at most one entry
  anthropic:
    wire: anthropic
    apiKey: {env: OPERATOR_ANTHROPIC_KEY}
    models:
      - {model: claude-sonnet-5-5, inputPer1M: "2", outputPer1M: "10"}
    maxOutputTokens: 8000
functionSecrets:
  providers.substrate.reamde.dev/firecrawl:
    apiKey: {file: /run/secrets/firecrawl}
    consumers: [websearch, webscrape]          # the functions that receive the key
    pricePerCall: {websearch: "0.1", webscrape: "0.1"}   # US cents, one per consumer
speech:                            # keyed by vendor: openai, elevenlabs, soniox
  soniox:
    apiKey: {file: /run/secrets/soniox}
    batchModel: stt-async-v5
    liveModel: stt-rt-v5           # optional; absent offers no live sessions; never on openai
    centsPerMinute: "0.2"          # US cents per minute of audio
    maxLiveSeconds: 600            # optional; at most 3600
budget:
  centsPerDay: 200                 # the allowance in US cents: per repository, everything operator-paid
  global:                          # optional, shared by every repository
    centsPerDay: 5000
    requestsPerDay: 2000
    tokensPerDay: 5000000
    maxConcurrent: 8
  repositories:                    # optional; a repository's own allowance, by its id or full name
    rnd-0abcdefghjkmnpqrstvwxyz012:
      centsPerDay: 1000
```

Key material is never written in the file: every key is `{file: /path}`, an
absolute path read once at boot, or `{env: NAME}`. Each package `install`,
`oauthClients` and `functionSecrets` name must be one this binary ships as a
provider.

**Upgrading account connections to revision 2.** Serve the console, API and
`SUBSTRATE_OAUTH_CALLBACK_URL` on one HTTPS origin, preserve the Host,
Cookie and Set-Cookie headers and serve the console at `/connect/*`.
Browser proof cookies always carry `Secure`, including behind a proxy.
Use HTTPS for development if your browser rejects these on loopback.
Pause new connection starts for fifteen minutes before upgrading to let
pending authorizations finish. Upgrade the server and bundled console
together. Unfinished authorizations need a fresh start. Existing connected
accounts need no migration. Older CLI and native clients that send no
`Origin` get a pairing link automatically. Update them for explicit pairing.
For headless clients, request `?pair=1` on the start and open the returned
link in a signed-in browser. Follow the
[confirmation steps](bundles.md#the-oauth-facility) before testing sync.
A rollback restores the old consent behavior. Stop new starts and callbacks
for at least fifteen minutes before rolling back server and clients together
so no old pending flow can resume. There is no database downgrade step.

An OAuth client the operator registers lists the server's one callback,
`SUBSTRATE_OAUTH_CALLBACK_URL` (`https://<your-substrate-host>/api/v1/oauth/callback`),
as its redirect URI. Before connecting a Google account, enable the APIs
for the streams you use in the Google Cloud project that owns the OAuth
client. Contacts and directory sync need the People API, mail needs the
Gmail API, calendars need the Google Calendar API and files need the
Google Drive API.

A Google client in Testing mode lets only the test users listed
on its consent screen connect, at most 100, so the operator adds each
person's Google address by hand, and the `notice` says so. Google expires a
Testing client's refresh tokens after 7 days: the refresh then fails with
`invalid_grant`, and the account asks for a reconnect. Moving to a production
client is a client id change, so every account connected through the old
client reconnects once. Google's verification of a production client
(sensitive scopes, and a security assessment for `gmail.readonly`) is the
operator's own work.

The boot refuses a file that is not absolute or sits inside
`SUBSTRATE_SITE_DIR`, a key file that is missing or empty, an unset or empty
variable, a key written inline, a base URL that is not `https`, a model with
no `inputPer1M` or `outputPer1M`, an entry without `maxOutputTokens`, more than
one `embeddings` entry, a missing `budget.centsPerDay`, and any key the format
does not know. Rotating a key is a file change and a restart; removing an
entry withdraws it from every repository at the next start.

### Shared operator limits

Add `budget.global` to the defaults file and restart to bound what **all
repositories together** can use on the operator's keys. Leave the block out
to keep the per-repository allowances alone. Each call must fit both its
repository's allowance and the shared limits. A repository override cannot
raise the shared limits. Calls on a person's own key use none of them.

Within the block all four limits are required, each a whole number at or
above zero. To pause all operator-paid calls, set `requestsPerDay` to zero.

- `centsPerDay` covers the same US cents as the repository allowance. A
  zero price consumes no cents and still counts towards the other limits.
- `requestsPerDay` counts each admitted completion, embeddings batch,
  function invocation, transcription, speech credential mint and live voice
  session once, including failures. A title or summary is its own completion.
  Retries within one call and individual HTTP requests a function makes
  share that call's reservation.
- `tokensPerDay` covers completion input (including cached tokens) and
  output, embeddings input and live voice. A completion reserves the prompt
  estimate plus its output ceiling. A complete report replaces that estimate.
  Missing or partial usage keeps at least the estimate unless the call could
  not have been billed. Voice reserves 3,000 audio tokens per minute of the
  maximum session and keeps at least that many for an opened session, as
  usage events can be incomplete. Speech and functions consume no tokens.
- `maxConcurrent` limits operator-paid calls running in the server at once,
  across UTC midnight too. A voice session holds its place until it closes.
  A speech credential mint releases its place when the mint ends, since the
  app then streams directly to the vendor. A busy server refuses the next
  call with the allowance's `quota` reason. Retry when a call finishes.

The [limit error](api.md#operator-limit-errors) identifies a daily
spending, request or token limit, busy service or pause. Zero concurrent
slots or zero requests pauses all covered calls. Zero spending or token
limits pause calls that would consume that resource.

Migration 0036 follows the release acknowledgement in 0035. It records
daily usage even with shared limits disabled.
Before upgrading, take a matching backup of PostgreSQL, the data root
and archive, and retain the credential key separately. Earlier servers
refuse the newer database. Rollback requires the pre-upgrade copies.

A call counts on the UTC day it starts. Reservations commit before the
call leaves, so concurrent calls see the amounts already reserved. Postgres
keeps anonymous daily totals in `operator_usage_days`, even with the block
omitted. Deleting or recreating a repository, restarting the server or
changing prices leaves past charges in place. The first upgrade counts the
requests and cents still in the ledger for the day. Token counts start at
the upgrade. The operator defaults API shows only the repository's own
allowance and usage.

Use provider-side spending and rate limits too. The server enforces
admission against estimates and the prices in the defaults file. A vendor
can report more tokens or charge more than the reservation. Compare the
daily totals with the vendor's usage and invoices and keep prices current.

The ledger, `operator_spend_reservations`, is the operator's: no changelog
entry writes it, so a rebuild, an import and a restore leave the day's
allowance as it was, and no export carries it. A reservation still open an
hour after it opened (a crash, a lost settle) is settled at its ceiling. The
reserved ceiling prices the prompt at a token per three bytes plus a
quarter, at the highest of the input, cache-read and cache-write rates,
and the completion ceiling at the output rate. The person's own spend cap
([0149](decisions/0149-a-spend-cap-holds-an-agent-trigger-a-third-state-beside-running-and-parked.md))
is separate and unchanged.

Every request carrying a key, the operator's or a row's, follows no
redirect: a `3xx` answer fails the call.

## The blob store

A blob is two halves: a **manifest**, which is an ordinary record keyed by the
content digest, and the **bytes**. The manifest is always in Postgres and is
always the truth. The bytes are always at
`$SUBSTRATE_DATA_ROOT/repositories/<id>/blobs/<digest>`, inside the
repository directory beside the spool, and the
[archive](#the-archive) holds a copy of every blob a record holds.

There is nothing to configure: one store, no variable
([0075](decisions/0075-v1-ships-the-fs-blob-backend-alone.md)). A host that
still sets `SUBSTRATE_BLOB_STORE`, or any `SUBSTRATE_BLOB_S3_*` variable,
boots and ignores it, because the server reads no such variable.

**Isolation is not the database's job here.** The repository is half of every
key, and it comes from the authenticated token's repository, never from the
request: a read resolves the manifest first, under row level security, and only
then fetches bytes. So a caller cannot reach another repository's blob by
guessing a digest. But anything that can read the data root can read every
repository's blobs: the store is as trusted as the database. The directory and
the files in it are mode `0700` and `0600`, so on a shared box the mode is what
keeps another local account out.

**Blob bytes are never sealed.** The sealed store covers secret-typed
properties; a blob object is stored exactly as it arrived, and no credential
key is involved in reading it
([0031](decisions/0031-blob-bytes-outside-postgres-are-stored-plaintext.md)).
Whoever holds the directory holds every attachment in the clear. For encryption
at rest, put it under the store: disk encryption for the data root.

**An upload becomes two steps, and a crash between them is cheap.** Outside
Postgres the bytes cannot commit with the manifest, so the manifest is written
`pending` first, then the bytes, then `stored`
([0030](decisions/0030-a-blob-outside-postgres-settles-after-its-bytes.md)). A
manifest only ever says `stored` once the store confirms the bytes, so no read
ever meets a blob whose bytes are missing. What a crash leaves is a `pending`
manifest, which the sweep collects with anything else nobody references.
Deleting works the same way in reverse: the manifest is tombstoned, then the
object is deleted, and an object left behind by a failure is reaped by a later
sweep that lists the store.

**A read hashes the bytes it serves.** `GET /api/v1/blobs/{digest}` and the
export check every blob's SHA-256 against its digest, so a blob damaged on
disk (a flipped bit, a truncated or replaced file) is refused, never served:
the read answers `500` naming the digest and logs `request failed` with the
same message ([the API](api.md#blobs)). `repository verify` finds every
damaged blob without waiting for a read. The digest is the file name, so the
repair is copying that one file back from a backup.

**The bytes follow the data root.** A server pointed at a data root the bytes
are not in serves a 404 for every blob, and a 404 reads like a deletion. Move
`<data root>/repositories/` whole, with the server stopped.

The 64 MiB cap on one upload and the absence of range reads are the contract,
not the store.

## The function sandbox

Function bodies are third-party code, and the substrate confines them with
Landlock, seccomp and rlimits: see [the sandbox](functions.md#the-sandbox) for
what each layer closes. Three things an operator needs to know:

**Check the boot log.** The substrate reports the sandbox once at startup,
naming the kernel's actual Landlock ABI. If a layer is missing the line is an
ERROR, not a warning, because a confinement that silently does less than it
claims is worse than none. A real deployment should run `SUBSTRATE_SANDBOX=enforce`,
which turns that into a refusal to run bodies at all.

**The DEGRADED line names each missing layer.** The message and its `missing`
attribute list every layer the kernel did not give, with the reason the probe
saw and the fix, for example
`filesystem (Landlock): not supported by this kernel: build it with CONFIG_SECURITY_LANDLOCK=y and add landlock to its lsm= list`.
[What each layer needs](#what-each-layer-needs-from-the-kernel) says how to
check a host before booting the substrate on it.

**The boot log also says what bodies trust.** A second line beside the sandbox
report names the certificate store a body verifies a TLS peer against: the
interpreter's own where it has one, else the system bundle the runner names in
`SSL_CERT_FILE` because the interpreter's compiled-in store does not exist —
the python.org framework build on macOS is that case, and without the line
every function declaring `network:` failed `CERTIFICATE_VERIFY_FAILED` with
nothing at boot to say why. A host with no certificate bundle at all gets a
WARN naming the paths that were looked for; install the platform's CA
certificates package.

**Landlock and seccomp work in a stock container**: Docker's and containerd's
default seccomp profiles permit the `landlock_*` and `seccomp` syscalls, and
neither needs a capability.

**The connect gate needs `CAP_SYS_PTRACE`.** It is the third layer, and the only
one whose work happens in the substrate rather than in the body: the filter
routes a body's `connect(2)` to a supervisor here, which reads the destination
with `process_vm_readv(2)` and duplicates the body's socket with
`pidfd_getfd(2)`. The default seccomp profile permits those two only for a
container carrying `CAP_SYS_PTRACE` in its bounding set, so without it the gate
cannot answer a single notification. `compose.yaml` ships
`cap_add: [SYS_PTRACE]` for exactly this (`securityContext.capabilities.add` is
the Kubernetes spelling). It is a bounded trade: the capability unblocks the
profile's ptrace group for the whole container, and what bounds it is that the
container holds only the substrate and the function children it spawns, all at
one unprivileged uid and each started under `no_new_privs` inside its own
Landlock domain.

**Without the capability, network bodies are refused, never unfiltered.**
Filtering the destination is the contract a network grant is issued under
([0035](decisions/0035-a-network-body-connect-is-filtered-by-destination.md)),
so a gate that cannot run refuses every function that declares `network:` in
`best-effort` as well as in `enforce` — reaching the deployment's own Postgres
is not a degradation of that contract, it is its opposite. The boot line is an
ERROR naming the syscall that refused, and the refusal a caller sees names it
too, so a failing provider install reads as the missing capability instead of
as uv's "Permission denied". A function that declares no network is unaffected.

What does **not** work in a stock container is anything built
on user namespaces or cgroup delegation: `CLONE_NEWUSER` is denied by the
default profile and `/sys/fs/cgroup` is mounted read-only, which is why the
sandbox has no memory or process-count ceiling. Do not add `--privileged` to
try to get one.

### What functions use

No limit stops one repository's functions from using the CPU, memory,
processes or disk the others need. With `SUBSTRATE_METRICS` on, each open
repository reports what they take, labeled `repository` with its id. The
figures cover its function bodies, the wheel installs that prepare them and
every process either starts. They need Linux.

| Series | What it says |
| --- | --- |
| `substrate_function_cpu_seconds_total` | CPU time used. |
| `substrate_function_memory_bytes` | Resident memory, summed over the processes, so a page two of them share counts twice. |
| `substrate_function_memory_peak_bytes` | The largest such sum. |
| `substrate_function_process_memory_peak_bytes` | The most one process has held, as the kernel recorded it. |
| `substrate_function_processes` | Processes alive. An idle body keeps its process for ten minutes. |
| `substrate_function_tasks` | Processes and their threads, which is what a pid limit counts. |
| `substrate_function_tasks_peak` | The most tasks at once. |
| `substrate_function_scratch_bytes` | Disk held by the bodies' writable directories. |
| `substrate_function_scratch_peak_bytes` | The most such disk at once. |
| `substrate_function_environment_bytes` | Disk held by the live bodies' installed wheels and their caches. |

The server reads the process table every 5 seconds while a function process
is alive and sizes the directories every minute and when a body ends. The
peaks run from the server's start. A shorter spike can pass between two
samples, and three things are not seen: memory written to a file that lives
in memory (`memfd_create`), a deleted file a body still holds open, and the
wheel caches of bodies that are no longer installed.

Sizing a directory stops after 200,000 files, 64 levels of folders or one
second, and a repository's scratch gets one second in each pass however many
bodies it has. A tree past any of these reads low: the size is what was seen
until then.

### What each layer needs from the kernel

The first column is the name the DEGRADED line uses. Run the checks on the
host: a container shares the host's kernel.

| Layer | What it confines | What the kernel needs | How to check on the host |
| ----- | ---------------- | --------------------- | ------------------------ |
| `filesystem (Landlock)` | The paths a body may read, write and execute. It closes `/proc`, so a body cannot read the substrate's environment. | `CONFIG_SECURITY_LANDLOCK=y`, and `landlock` in the active LSM list (`CONFIG_LSM`, or the `lsm=` boot parameter, which replaces it). ABI 3 (Linux 6.2) or newer: below it `truncate(2)` is not mediated, and the layer counts as missing. | `cat /sys/kernel/security/lsm` lists `landlock`; `uname -r` is 6.2 or newer. The boot line names the ABI it got. |
| `syscall filter (seccomp)` | The syscall classes a body has no use for (`ptrace`, the mount APIs, `bpf`, `io_uring`, module loading), and `AF_INET`/`AF_INET6` sockets for a body that declares no network. | `CONFIG_SECCOMP_FILTER=y`, and a substrate build with a syscall table for the host's architecture: `linux/amd64` or `linux/arm64`. | `grep Seccomp /proc/self/status` prints a `Seccomp_filters:` line, which the kernel prints since Linux 5.9 and only with `CONFIG_SECCOMP_FILTER`. On an older kernel, use the configuration check below the table. |
| `connect gate` | Where a body that declares network may connect: the public internet, not loopback, link-local or the RFC1918 ranges. | `SECCOMP_RET_USER_NOTIF` with `SECCOMP_IOCTL_NOTIF_ADDFD`, `pidfd_open(2)`, `pidfd_getfd(2)` and `process_vm_readv(2)`: about Linux 5.9. In a container, `CAP_SYS_PTRACE` in its bounding set (above). | `uname -r` is 5.9 or newer. The boot line reports the probe, which calls `pidfd_open`, `pidfd_getfd` and `process_vm_readv` against a child. |

The kernel's own configuration settles all three where it is readable:
`zgrep -E 'LANDLOCK|CONFIG_LSM=|SECCOMP' /proc/config.gz`, or the same pattern
over `/boot/config-$(uname -r)` on a distribution that installs it.

### Raspberry Pi OS

Run a 64-bit Raspberry Pi OS. The image ships `linux/amd64` and `linux/arm64`
only, and the server does not compile for `GOARCH=arm` today. A 32-bit arm
build would also have no syscall filter: the sandbox carries no seccomp
syscall table for 32-bit arm.

A kernel built from the Raspberry Pi defconfigs has no Landlock, so the
filesystem layer is missing and the boot line says
`filesystem (Landlock): not supported by this kernel`. The syscall filter and
the connect gate's kernel side are there. Checked in
[raspberrypi/linux](https://github.com/raspberrypi/linux) at the head of its
default branch, `rpi-6.18.y`, on 2026-10-08 (commit `4103a989`):

- None of the three defconfigs below sets `CONFIG_SECURITY_LANDLOCK`, and the
  option has no default
  ([`security/landlock/Kconfig` lines 3 to 22](https://github.com/raspberrypi/linux/blob/4103a989a46196239b830bd07693277e42b8f992/security/landlock/Kconfig#L3-L22)),
  so it is off.
- Each empties the LSM list: `CONFIG_LSM=""` at
  [`arch/arm64/configs/bcm2711_defconfig` line 1747](https://github.com/raspberrypi/linux/blob/4103a989a46196239b830bd07693277e42b8f992/arch/arm64/configs/bcm2711_defconfig#L1747)
  (the 64-bit kernel for the Pi 3, 4, 400, CM4, Zero 2 W and the Pi 5
  family),
  [`arch/arm64/configs/bcm2712_defconfig` line 1749](https://github.com/raspberrypi/linux/blob/4103a989a46196239b830bd07693277e42b8f992/arch/arm64/configs/bcm2712_defconfig#L1749)
  (the optimised kernel for the Pi 5 family) and
  [`arch/arm/configs/bcm2709_defconfig` line 1612](https://github.com/raspberrypi/linux/blob/4103a989a46196239b830bd07693277e42b8f992/arch/arm/configs/bcm2709_defconfig#L1612)
  (32-bit).
- None sets `CONFIG_SECCOMP` or `CONFIG_SECCOMP_FILTER`, and both default to
  on for arm64 and 32-bit arm
  ([`arch/Kconfig` lines 646 to 665](https://github.com/raspberrypi/linux/blob/4103a989a46196239b830bd07693277e42b8f992/arch/Kconfig#L646-L665)).

The `rpi-6.12.y` branch (commit `43c132e8`) reads the same: `CONFIG_LSM=""`
at
[`arch/arm64/configs/bcm2711_defconfig` line 1733](https://github.com/raspberrypi/linux/blob/43c132e8863c3bff3647033b6a7d2bf87b15501c/arch/arm64/configs/bcm2711_defconfig#L1733)
and no `CONFIG_SECURITY_LANDLOCK`. On a running Pi, `sudo modprobe configs`
and then the `zgrep` above over `/proc/config.gz` shows what the installed
kernel was built with.

To get the filesystem layer, build the Raspberry Pi kernel with
`CONFIG_SECURITY_LANDLOCK=y` and turn Landlock on at boot: put `landlock` in
`CONFIG_LSM`, or add an `lsm=` parameter to `/boot/firmware/cmdline.txt`. An
`lsm=` value replaces the whole list, so name every LSM the host should run,
for example `lsm=landlock,apparmor` to keep AppArmor. A kernel built with
Landlock but booted without it in the list makes the boot line say
`built in but disabled` instead.

### Limiting where packages come from

A function names its Python packages in a
[script block](functions.md), and `uv` installs them before the function
starts. The block may name another package index, a direct URL or a Git
address, so by default the server makes a request to any public host a
function's author chose, whether or not the function declares
`permissions.network`. The function itself runs later, without that access.

To limit it, find who uses another source first:

1. Run `substratectl database check-python`
   ([how](#upgrading-the-binary)). It lists each function whose block names a
   source other than PyPI, with the hosts and never the whole URL.
2. Set `SUBSTRATE_PYTHON_PACKAGE_HOSTS` to PyPI's two hosts and the ones to
   keep: `pypi.org,files.pythonhosted.org,packages.example.com`. An index may
   serve its files from another host, which has to be listed too.
3. Run the check again with the variable set. It installs under the list, so
   a function that would stop is reported as a failure.
4. Restart the server with the variable set.

A function that needs an unlisted host does not start, and its error names the
variable. Its records and every other function are untouched. Add the host, or
unset the variable, and restart to bring it back.

## The invite code

Set `SUBSTRATE_REGISTRATION` explicitly on a hosted server. Restart the
server after changing the environment. With Compose, use
`docker compose up -d` to recreate the container.

| Setting | What the server admits |
| --- | --- |
| `closed` | No new registrations. Both `POST /register/enroll` and `POST /register` return `403 forbidden` even with a valid code. Existing sign-ins still work. |
| `invite` | Only requests carrying `SUBSTRATE_INVITE_CODE`. Missing or blank code configuration stops startup. |
| `open` | Anyone who can reach the server. Startup refuses a configured invite code. |
| unset | A configured code gates registration. Otherwise registration is open by default. When TOTP is mandatory, omitting the code requires an explicit choice of `closed` or `open`. |

The code is shared and reusable. Anyone holding it can create more than
one repository, each with its own operator allowance. For a limited signup
window, generate a fresh code (for example with `openssl rand -hex 32`),
use `invite` and return to `closed` afterwards. Closing registration also
blocks an enrollment begun earlier. Remove the old code before reopening.
A wrong code gets `401 auth`. Registration is rate-limited in all modes.

## Requiring a second factor

For a server with its people already enrolled, use these settings together.

```sh
SUBSTRATE_REGISTRATION=closed
SUBSTRATE_REQUIRE_TOTP=true
SUBSTRATE_INSECURE_DISABLE_TOTP=false
```

For the first registration use `invite` and supply a code. A server that
both requires TOTP and disables verification refuses to start. Verification
is enabled by default in the binary and **disabled by default in Compose**.

1. Upgrade clients before requiring enrollment. Older clients can still sign
   in, but may offer a skip the server will refuse. Keep registration closed and
   TOTP verification enabled. Leave `SUBSTRATE_REQUIRE_TOTP=false` during
   enrollment. Confirm that the operator can run
   [user reset](#operator-recovery) with the correct database and credential
   key. Check for people who still need an authenticator using the operator's
   database connection.

   ```sql
   SELECT name FROM identities WHERE COALESCE(octet_length(totp), 0) = 0 ORDER BY name;
   ```

2. Have those people turn on the second factor in Settings and verify a
   fresh sign-in. Schedule a sign-in for **everyone**, including people who
   already use an authenticator. Scripts need new tokens and apps need new
   approvals.
3. Set `SUBSTRATE_REQUIRE_TOTP=true` and restart. Verify
   `registration.totpRequired` and `registration.totpEnrollmentRequired` are both true
   in `GET /.well-known/substrate/server.json`, and check `registration.closed`.
   Existing identities and data stay in place. A person without an
   authenticator can no longer sign in, enroll with a password alone or
   change credentials. Other people can sign in normally.
4. If someone missed enrollment or lost a factor, verify their identity
   out of band. Run `substratectl user reset <name>` on the server and
   deliver the new password and authenticator setup securely. Have them
   sign in with both factors and replace the temporary credentials. Keep
   the mandatory policy on during recovery.

In mandatory mode a bearer must trace to a sign-in or registration under
that policy with the current factors. Earlier tokens and authorizations
cannot be used to mint replacements. A password change, authenticator
replacement or operator reset invalidates the previous proof on the next
authentication check, including for cached tokens. The records remain
until revoked. **Before relaxing the policy**, have each person sign out
everywhere to revoke old tokens. Switching back to optional mode or an
older binary can otherwise make unexpired tokens usable again. Restoring
a backup can bring back both a token and the matching factors. Check
enrollment and revoke unwanted tokens before exposing a restored server.

## Who may share a server

A server is for one household, or for people who trust each other and you,
its operator. Running one for people who do not know its operator is not
supported in 1.x ([stability](stability.md#who-may-share-a-server)). Each
person registers a repository of their own and no request reads across two,
but three things assume that trust:

- **The sandbox default.** `SUBSTRATE_SANDBOX` defaults to `best-effort`,
  which runs a function body with whatever layers the host's kernel gives
  and without the rest ([the function sandbox](#the-function-sandbox)), and
  a function one person writes runs on the machine everyone shares.
- **Names.** Registration takes a repository's name on the registrant's
  word, so anyone admitted can register a domain they do not hold until
  [Verify domain](auth.md#verify-domain) says otherwise.
- **Start-up.** One repository's damaged changelog file is set aside at the
  start and the others serve, but bringing it back is a restart, which
  everyone's repositories wait through
  ([a repository set aside at start-up](#a-repository-set-aside-at-start-up)).

You also hold the database, the data root and the credential key, so you can
read every repository on the server. Give the invite code only to people
who accept that.

## A site for the deployment

A deployment can carry its own name and a landing page for signed-out
visitors. Point `SUBSTRATE_SITE_DIR` at a directory holding a `site.yaml`:

```yaml
name: Example               # required: the brand the console shows
tagline: A place for our photos and plans   # optional: one line under it
logo: logo.svg              # optional: a file in the directory
icon: icon.svg              # optional: the browser tab's icon, a file in the directory
landing: landing.html       # optional: a file in the directory
```

`name` is the brand on the sign-in and register pages and on the landing.
Under it the sign-in and register pages say "A Substrate provider": a site
names who hosts the Substrates on this server, and the doors keep calling
what a visitor signs in to "your Substrate". `tagline` is the line under the
name on a landing whose fragment cannot load, and the second half of the
landing's page title. `logo` is an image shown beside the name. `icon` is
the browser tab's icon (`.svg`, `.png`, `.ico`, `.webp`, `.gif`, `.jpg` or
`.jpeg`); without one the logo is the tab's icon. The server writes that icon
and the site's `name` into the console's HTML, so the tab shows them before
any script runs, and answers `/favicon.ico` with the same file.
`landing` is an HTML fragment the console renders at `/` for a visitor who is
not signed in, in place of sending them straight to sign in. The console
frames it with a bar carrying the brand and a sign-in link and nothing else,
so the fragment carries its own link to `/register`. Without
`SUBSTRATE_SITE_DIR` none of this exists: `/site/` is the console's like
any other path and discovery carries no `site`.

The server reads `site.yaml` once, at boot, and refuses to boot when it is
wrong: no `name`, a key it does not know, more than one YAML document, an
`icon` of another extension, or a `logo`, `icon` or `landing` that is not a
regular file inside the directory (an
absolute path, a `..`, a segment starting with a dot, or a symlink that leads
out of the directory). A change to `site.yaml` needs a restart; the files it
names are read on every request, so an edited `landing.html` shows on the
next load.

Every file in the directory is served at `GET /site/<path>` (and `HEAD`),
`site.yaml` included, so keep nothing there that is not public. Only regular
files are served: a directory, a dotfile or dot directory, a path with `..`
or an empty segment, and a symlink out of the directory are all a `404`, and
so is any other method. A servable path with no extension that names no regular
file falls back to `<path>.html` (so `privacy.html` can be linked as
`/site/privacy`). An extensionless file itself is never sniffed and keeps
`application/octet-stream`, and every answer carries its extension's
`Content-Type`, `Cache-Control: no-cache`, an `ETag` and a `Last-Modified`, so an
edit is seen at once and an unchanged file answers `304`. A site file is served
under its own `Content-Security-Policy` with `sandbox`: opened at its own URL, a
page in the directory runs no script and cannot read the console's storage.

Discovery announces the site, so a client finds it before anyone signs in.
`GET /.well-known/substrate/server.json` gains a `site` object; `tagline`,
`logo` and `landing` are omitted when `site.yaml` does not set them, and the
two files are named by their URLs under `/site/`:

```json
"site": {
  "name": "Example",
  "tagline": "A place for our photos and plans",
  "logo": "/site/logo.svg",
  "landing": "/site/landing.html"
}
```

A minimal setup, with the image:

```bash
mkdir -p /srv/site
printf 'name: Example\nlanding: landing.html\n' > /srv/site/site.yaml
printf '<h1>Example</h1><p>Ask for an invite at hello@example.com.</p>\n' > /srv/site/landing.html
docker run -v /srv/site:/srv/site:ro -e SUBSTRATE_SITE_DIR=/srv/site ...
```

## TLS and the reverse proxy

The server speaks plain HTTP and never terminates TLS. Login and registration
send the password and the TOTP code in the request body and answer with a
bearer secret and the TOTP enrollment seed; every other API request carries
the bearer token. Serving the port to anyone beyond loopback
without TLS in front of it is unsupported.

The binary listens on `127.0.0.1` (`SUBSTRATE_BIND_ADDRESS`) and refuses to
start on any other address, every interface included, unless
`SUBSTRATE_INSECURE_ALLOW_CLEARTEXT=true` says that only a TLS terminator or a
loopback port mapping reaches it:

```
SUBSTRATE_BIND_ADDRESS is "0.0.0.0", so the server would listen on 0.0.0.0:8080, which is not loopback, and it speaks plain HTTP: ...
```

The published image and `compose.yaml` set both, `SUBSTRATE_BIND_ADDRESS=0.0.0.0`
and `SUBSTRATE_INSECURE_ALLOW_CLEARTEXT=true`, because a container's own
loopback is out of reach of its port mapping, and the mapping is what decides
who reaches the port: `compose.yaml` publishes it on the host's `127.0.0.1`
unless `BIND_ADDRESS` says otherwise, and a Kubernetes Service answers inside
the cluster. A `docker run` of the image publishes what `-p` says:
`-p 127.0.0.1:8080:8080` keeps the port on the host's loopback, and a bare
`-p 8080:8080` publishes it on every host interface in cleartext, which is
the unsupported case the image cannot see. The boot warns every time the setting admits a non-loopback
address, naming the address, because the server cannot see what is in front
of it. A proxy on another host is the same case: bind the interface it
reaches, set the escape, and keep every other peer off the port.

The supported path is [Caddy](https://caddyserver.com) on the same host,
proxying to the substrate on loopback:

```
substrate.example.com {
	respond /metrics 404
	reverse_proxy 127.0.0.1:8080
}
```

Caddy obtains and renews the certificate for `substrate.example.com`,
redirects plain HTTP to HTTPS, refuses `/metrics` from outside, and passes
every other request through. What the substrate needs from the proxy, and what
it trusts:

- **The original `Host` header.** A bare repository label is completed under
  the host of `SUBSTRATE_PUBLIC_URL` at registration and at sign-in, but a
  sign-in on a server with none configured completes it under the host the
  request reached, so a proxy that rewrites `Host` to its upstream's address
  would look up the wrong repository there. Caddy passes `Host` through
  unchanged; nginx rewrites it unless the location sets
  `proxy_set_header Host $host;`. Set `SUBSTRATE_PUBLIC_URL` and the request's
  host decides no name.
- **Unbuffered streams.** The agent chat and `watch=1` answer with no
  `Content-Length` and write lines as they happen; Caddy flushes a response
  with no `Content-Length` to the client as it arrives, so nothing needs
  setting.
- **The client's address.** By default the server uses the transport peer
  for per-address limits. It ignores `X-Forwarded-Proto`, `X-Real-IP` and
  `Forwarded` even if you [enable X-Forwarded-For](#client-addresses-and-authentication-limits).
- **HTTPS in the settings that name the deployment.** `SUBSTRATE_CONSOLE_URL`
  is `https://substrate.example.com` and `SUBSTRATE_OAUTH_CALLBACK_URL` is
  `https://substrate.example.com/api/v1/oauth/callback`. The browser needs the same
  host for its consent cookie and the same origin for its console session.
- **The browser headers pass through untouched.** Every response carries
  `Strict-Transport-Security: max-age=31536000; includeSubDomains`, a
  `Content-Security-Policy` with `frame-ancestors 'none'`,
  `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: no-referrer`; every response of the authentication
  routes, the token routes, OAuth start, callback and consent routes and `GET
  /api/v1/export` carries `Cache-Control: no-store`. The server sets them
  itself, so the proxy adds nothing and must replace none. A browser honors
  HSTS only when it arrives over HTTPS, which is why the header is harmless on
  a loopback laptop.

### Client addresses and authentication limits

**Upgrading requires no changes.** Earlier servers validated and logged
`SUBSTRATE_TRUSTED_PROXIES` but used the transport peer. An existing list
alone still leaves that behavior in place and now produces a warning.
The separate push relay continues to use its own proxy list as before.

1. If the server sits behind a proxy, review the list before enabling
   header trust. Set `SUBSTRATE_TRUSTED_PROXIES` to the addresses the server
   sees the proxies connect from (`127.0.0.1` for the Caddyfile above).
   Include only hops you control. A whole subnet that also contains clients
   lets those clients choose the address charged for a request. Each proxy
   must replace `X-Forwarded-For` or append the address it saw. Verify that
   the first proxy sees the client address. A container port mapping may
   show the bridge gateway. On Kubernetes, check the proxy Service's
   `externalTrafficPolicy`. With `Cluster` the proxy may see a node's
   address, while `Local` preserves the client address.
2. To use those addresses, set `SUBSTRATE_TRUST_FORWARDED_FOR=true` and
   restart. An empty list or a `/0` prefix now prevents startup. Invalid
   addresses always prevent startup. For a listed peer the server walks
   `X-Forwarded-For` from the right past listed hops to the first untrusted
   address. A malformed hop stops the walk at the last trusted address.
   A missing header or unlisted peer leaves the transport address in use.
   This affects existing limits on login, webhook token lookups and
   `GET /oauth/authorize` even if the next step is skipped.
3. To add [per-address authentication limits](auth.md#rate-limits), set
   `SUBSTRATE_AUTH_PEER_LIMITS=true` and restart. A directly connected
   server can use this setting alone. Leave it off if many clients share
   an address and could block each other's sign-ins or API requests.
   Check the boot messages for the enabled settings and watch for
   `429 rate_limited` responses.

To return to the previous behavior, unset both switches and restart. If
disabling only header trust, remember that any enabled per-address limits
will then apply to the proxy as a whole.

## What happens at boot

- The migration runs, under an advisory lock, and the roles and Postgres
  extensions are ensured.
- Each repository is opened the first time something touches it. Opening
  rebuilds its kind registry **from its own stored declaration records** —
  nothing on the serving path reads the binary's embedded tree.
- **The sealed store has one key.** Every payload is bound-framed ciphertext
  under the repository's DEK, from its first write, so a read refuses a plain
  payload and never tries the host key, naming the framing it found and the
  key it expected
  ([decision 0059](decisions/0059-a-marked-repository-refuses-plain-and-host-key-sealed-payloads.md)).
  `repository inspect` shows the id of the host key the DEK is wrapped under.
  A payload that does not open under the DEK refuses that open, naming the
  ref: nothing can recover its material, so delete the row from `sealed`
  and have the user re-enter the secret it held (a provider token: reconnect
  the account), then open again.
- **A repository registered before identities gets its person**
  ([decision 0274](decisions/0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md)).
  Its sign-in was its `core/credential` record; the boot makes an identity
  of it, named after the repository, with the same password and the same
  second factor, and the repository's first open purges the record and names
  the person of every token it holds. A name another person took since,
  which only a restore can arrange, becomes `<repository id>.<name>`, and the
  boot logs it. A record whose material does not open costs that repository
  its person and no other's: the boot logs it, the repository refuses to
  open, and `user reset <repository>` gives it one.
- **A repository a release before ids left keyed by its name takes its id
  first** ([decision 0261](decisions/0261-a-repository-is-keyed-by-a-minted-id-and-its-name-keeps-every-other-job.md)).
  One transaction per repository moves every row of every table from the
  name to a minted id and rewraps the data key under it; then the spooled
  webhook requests are sealed again under the id, `repository.json` is
  rewritten in format 2 and the directory renamed from the name to the id.
  A 0.x directory from before ids with no row, being restored, takes a new
  id the same way before its import. One whose name a repository in the database
  holds is that repository's only when both hold the same data key; one whose
  name another repository took since the copy was made is
  [set aside](#a-repository-set-aside-at-start-up) and left exactly as it
  was. The conversion holds the writer lease under the
  name until the boot check has published the repository under its id, so a
  second server over the same database, with the same directory or a copy of
  it, is refused rather than giving it a second id. The boot logs `substrate: giving a repository
  an id: rewriting its rows` before each and `substrate: gave a repository an
  id` after, with the rows and `took`: on a laptop's Postgres about 600,000
  rows took 6 seconds, and the boot serves nothing until every repository is
  done. A boot stopped between the rows and the directory is finished by the
  next. An older server cannot open a converted repository; the way back is
  the copy taken before the upgrade.
- **The boot check takes in every history the database lacks**, before
  anything else writes, in three passes
  ([decision 0262](decisions/0262-postgres-alone-confirms-a-write-and-an-archive-is-copied-after-the-commit.md)).
  A repository a pass cannot bring to serve is **set aside** and the check
  goes on to the next ([a repository set aside at start-up](#a-repository-set-aside-at-start-up)).
  It logs `substrate: boot check started` with the number of repositories
  and of 0.x directories, and `substrate: repository checked` with the
  `action` for each repository it changed.
  0. **A deletion that began is finished**, and a repository its operator
     chose to replace by its archive (`archive resolve --take-archive`) loses
     its rows and its files once the copy staged for the recorded choice is
     whole, so step 2 restores it from that copy. A deletion that cannot
     finish (an archive store that does not answer) is the next start's to
     try again, the repository served by no one meanwhile; it sets nothing
     aside.
  1. **A 0.x directory**, the manifest, segment files and sealed files a
     release before the archive wrote under the data root, gives the table
     what the table lacks and then gives its history up
     ([the contract's rule 6](#the-archives-contract)). One with no row is
     **imported** whole: the row is created from its `repository.json`,
     stamped with the `changelogDialect` and `vocabularyDialect` the
     manifest recorded, its sealed files loaded into the table and its lines
     inserted with their checksums. One with a row is held to the table
     **line for line**, every seq both hold, in the one dialect both are in:
     a line that differs, a row of the table its own checksum does not
     reproduce, or a seq either side skips, sets the repository aside, its
     directory as it was, and names the seq. Past the shorter one's head the longer one's lines stand: the
     table's, which a release before the archive left ahead when it died
     between its commit and the append to the file, and the directory's,
     which a database restored from a backup older than the data root leaves
     behind it, and which are imported. The directory is then set aside
     (`repository.json` renamed to `repository.json.adopted`) before the
     history is converted, so no boot ever compares a converted table with
     it. The boot opens the directory's history read-only: an unfinished
     transaction at its end is read past and left on disk, since it may
     hold a whole line of a transaction the table holds. Its manifest,
     segments and sealed files are removed after, and only
     once the table stands at the binary's changelog dialect with no import
     marked incomplete: a start that finds the conversion refused, or still
     to run, leaves them as they are and logs why; its blobs and spool stay
     where they are. A directory under `repositories/`
     named by an id, or by an authority (`ada.example.com`) as a release
     before ids named it, with no row and no `repository.json` is logged and
     skipped: nothing says whose it is, so it is neither imported nor
     deleted. A dot-prefixed entry is passed over: `.keying/` holds the
     keying's records of directories still named by their authority. Any
     other entry under `repositories/` (a `tmp`, a `Backup-2026`, anything
     whose name is neither) refuses the boot and names the entry; move it
     out of the data root.
  2. **The archive**, where the server writes one: a repository it holds and
     the database does not is **restored** from the newest archive's newest
     manifest, the row created from it as above, into a new archive
     ([the contract's rule 8](#the-archives-contract)). An archive a deletion
     mark covers is not restored (`archive import` brings it back), and one
     holding two manifests of its highest epoch is logged at error and not
     chosen from. A repository the database holds is never taken from the
     archive at the boot: its passes hold the archive to the record and stop
     at anything they do not recognize, and the operator decides. A store
     that cannot be listed, or a repository's archive that cannot be read,
     is logged at error and skipped, and the next boot reads it again.
  3. **Every row**: an import or a conversion a previous boot began is
     finished, and a history below this binary's changelog dialect is
     converted ([conversions](stored-format.md#conversions)), before anything
     opens it.

  No copy of a history is ever compared with the table across a
  conversion: a 0.x directory is compared before it, and whether an archive
  is this database's is decided by the record, never by its lines.

  Every import is one path: the lines past the table's head go in with
  their checksums, the history is converted to this binary's dialect, and
  the records are rebuilt from the table through `fold.go`, in two passes
  that are one transaction: the fold tables are never committed in a state
  that is not a fold of the whole history under the repository's
  declarations. The import writes an `import_progress` row before its first
  batch of lines commits and deletes it in that transaction. A boot that
  dies in between leaves the row, and the next boot check resumes the
  import from the table's head: no line is inserted twice and nothing is
  appended. Until then an open of the repository refuses. A manifest whose
  `changelogDialect` or `vocabularyDialect` is above the binary's maximum
  **sets the repository aside** with the same named error the open gives ("the
  changelog speaks a newer dialect than this binary can replay", "the store
  speaks a newer schema dialect than this binary"); so does a manifest
  carrying no wrapped DEK, one whose DEK this host's
  `SUBSTRATE_CREDENTIAL_KEY` does not open unless
  `SUBSTRATE_IMPORT_WITHOUT_SECRETS` lists it
  ([restore without the credential key](#restore-without-the-credential-key)),
  one whose DEK does not open every sealed value unless the same variable
  lists it, and one naming a repository whose name another repository in
  the database holds. Each refusal comes before the row is
  created, and while the copy is set aside no registration takes its name.
  In a restore and in an import that has begun, a line whose `sum` does not
  verify, a piece that is not the run its name says, and an archive whose
  pieces do not reach its head **set the repository aside** too, and so does
  a 0.x directory that disagrees with its table at a seq. Each names the
  repository and the seq or the object, and repairs nothing: the repository
  is not opened at all, rather than half-open beside the others. To bring it
  back, repair what its warning names and restart; to start without it, move
  `repositories/<id>/` out of the archive, or the directory out of the data
  root.
- **Shipped vocabulary is upgraded, per repository, in one transaction**: the
  first open under a new binary appends the version diff to that repository's
  changelog by the `system` [actor](api.md#actors)
  ([the boot-time upgrade](vocabulary.md#how-the-vocabulary-reaches-a-repository)).
  It logs `substrate: upgrading a repository's shipped vocabulary from the
  embedded tree` once its guards have passed, with the packages and the
  kinds whose indexes it reshapes, and `substrate: upgraded a repository's
  shipped vocabulary from the embedded tree` after the transaction, with
  `took`; a refused upgrade logs `REFUSED` instead. Every request on the
  repository waits for the open, so the transaction re-derives no stored
  record's indexes: a shipped kind whose reference sites or `fts` flags
  moved is re-derived behind the open, below. The conversions a shipped
  declaration declares (a rename, a backfill, a remap) still rewrite the
  records they name inside the transaction, under
  `SUBSTRATE_CONVERSION_CEILING`.
- **A reshaped kind's indexes are re-derived in the background** when a
  boot upgrade moves a reference site or an `fts` flag of a shipped kind.
  The upgrade's transaction records the kind and the properties that moved;
  once the open has published the repository, a pass re-derives the refs
  rows and `fts` of the rows that carry one of those properties, in
  transactions of 500 rows, and leaves every other row alone, since a row
  carrying none of them derives the same rows under either declaration. It
  logs `substrate: re-deriving the indexes of the kinds a declaration change
  reshaped` with the kinds, `substrate: progress` with the `walk`
  `re-deriving the indexes of a reshaped kind`, `rows` and `elapsed`,
  `substrate: re-derived the indexes of one kind` after each kind, and
  `substrate: re-derived the indexes of the kinds a declaration change
  reshaped` with `rows` and `took` at the end. A transaction that fails logs
  `substrate: a background pass step failed; trying it again` with the
  `pass` `background index re-derivation` and the `step`, and is tried
  again after a pause of up to a minute. Each page records the id it ended
  at, so a pass a shutdown interrupts resumes there at the next open, and
  `repository rebuild` finishes it for the refs and the search index,
  because the replay derives every row; the observed index it queues for the
  pass again. Until the pass reaches a row, a reverse read through a
  moved reference site and a search over a moved `fts` flag answer for the
  previous declaration of that row.

  A `POST …/vocabulary/apply` and a provider upgrade (the catalog's add
  over an older version) use the same pass for the search index and the
  observed index. Their transaction holds the registry lock every write
  waits on, so it re-derives only the refs rows of the rows carrying a
  moved reference property, logging `substrate: vocabulary apply` with the
  `step` `re-deriving the refs index`, and records the `fts` half and the
  observed points of a kind that starts or stops binding the `observed`
  trait for the pass, logging `substrate: vocabulary apply` with the `step`
  `requesting the search and observed index re-derivation behind the
  commit` and `kinds`. The pass
  starts once the batch has committed and logs the lines above. A reverse
  read is current when the batch answers; until the pass reaches a row, a
  search over a moved `fts` flag and the observed index of a rebound kind
  answer for the declaration the batch replaced. A batch whose commit answer was
  lost leaves the repository refusing writes until restart, and may leave
  this process serving the declarations it replaced, so the pass stops
  there without touching a request, logging `substrate: the index
  re-derivation stopped before it finished; the next open resumes it` with
  the `error`, and the next open, which loads the committed declarations,
  re-derives the rows.
- **The search index is re-derived in the background** when the binary
  indexes text differently from the one that indexed the repository's rows.
  The repository serves reads and writes meanwhile, and a row keeps its old
  index, still searchable, until the reindex reaches it. The reindex works
  kind by kind, in transactions of 2000 rows, and logs
  `substrate: re-derived the search index of one kind` with `kind`, `done`
  and `total` after each kind, then `substrate: re-derived the search index`
  once it finishes. A transaction that fails logs
  `substrate: a background pass step failed; trying it again` with the
  `pass` `search index re-derivation`, and is tried again after a pause of
  up to a minute. A reindex a shutdown
  interrupts starts again at the next open; `repository rebuild` finishes
  it, because the replay indexes every row.
- **The observed index is re-derived in the background** when the binary
  derives it by newer rules than the ones recorded in `observed_index`, or
  when none are recorded (a repository written before migration 0013). The
  open hands every row of every kind that binds the `observed` trait to the
  pass that re-derives a reshaped kind's indexes, and logs `substrate: the
  observed index was derived under older rules; re-deriving it behind the
  open` with `from`, `to` and `kinds`. A rebuild and a boot import clear the
  index and queue the same work instead of deriving it inside the replay,
  so their transaction holds the repository's write lock for the records
  alone; the pass starts once they commit. A metric record whose `rollups`
  change queues the rows of its streams the same way. While any of this is
  owed for a kind, an aggregate read over it answers `503` with
  `Retry-After`.
- **A start builds and drops no index, so none holds it up.** The indexes of
  `records` are kept in the background from then on
  ([below](#the-indexes-of-the-records)).
- **The indexes that lists of one kind read are built in the background**
  where the database lacks them: three on `records`, `records_kind_created_idx`,
  `records_kind_updated_idx` and `records_kind_at_idx`, at the first start of a
  release that has them
  ([decision 0377](decisions/0377-the-indexes-of-a-kinds-lists-are-built-behind-the-listener-and-not-by-a-migration.md)).
  The server serves meanwhile, and a list answers the same without them, only
  slower. Each is built `CONCURRENTLY`, so writes go on. It logs `substrate:
  building an index behind the listener` and `substrate: built an index` with
  `took`. As measured on a test machine with the table in memory,
  the three took 18 s over 1.66 million records and hold 0.6 GB there. A build
  waits for every transaction older than it, a long archive pass or a dump
  included. One that fails is [tried again later](#the-indexes-of-the-records). A server
  stopped or killed mid-build leaves an invalid index ending in `_new`, which
  the next build drops. An older release keeps the indexes up to date
  and does not remove such a leftover.
- Persisted function bodies re-warm in the background. One that no longer
  prepares logs an error naming the function, and its deliveries park rather
  than the repository failing.

Seven loops then run in-process: the trigger dispatcher every 5 seconds
and when a commit asks for a pass, garbage collection every 5 minutes, OAuth
refresh and finalizer processing every minute, the resolution sweep (the recovery path for a resume that a restart or
a lost lease dropped, and for a `running` thread whose run died with its lease
expired) every 2 minutes, the embed-queue drain every minute,
whether or not any repository holds an embedding provider yet, the index
flush every 10 seconds, and the pass over the
[indexes of the records](#the-indexes-of-the-records) every 5 minutes and after
each apply. A drain tick
takes batches of 64 queued values from each repository in turn, starting at the
next repository each tick, until a repository's batch applies nothing or fails
(a 429 included: the next tick resumes) or 50 seconds have passed, and packs a
batch's text into as few embeddings requests as 256 inputs and 250,000 bytes
each allow, so a backlog drains at the endpoint's speed. The GC sweep
also drops expired `idempotency_keys` rows, after 24 hours for
[API requests](api.md#idempotency-and-retries) and just over two hours for
[signed webhook receipts](functions.md#webhook-signatures), and collects
orphaned mapping targets where the deployment asked for it
([below](#collecting-orphaned-mapping-targets)). Each but the index flush
and the pass over the indexes enumerates repositories and opens each one through the same
row-level-security-bound pool a request uses.

The index flush moves what Postgres holds
[pending for the GIN indexes](https://www.postgresql.org/docs/current/gin.html#GIN-FAST-UPDATE)
of `records` and `property_marks` into them. Without it, the write that finds
4 MB of entries pending (`gin_pending_list_limit`) moves them all before it
goes on, which takes seconds on indexes larger than memory, and every other
write of its repository waits. It runs as the database user the server
connects as, which owns the tables. If it fails, the log says `index flush
failed` once, and `index flush works again` when it does.

**A sweep's read may run for 10 minutes.** A read of a whole kind whose plan
goes wrong can run for hours, and while it does no index is built and
autovacuum removes nothing newer than it. Past 10 minutes Postgres stops it,
the log says `a background read was stopped at its limit` with the `sweep`,
the `repository` and how long it `took`, and the sweep's next pass reads
again. This holds for the reads of

- garbage collection: `orphan collection`, `device sweep`, `gc sweep`, `blob
  collection` and `sealed row sweep`;
- the resolution sweep: `lost thread sweep`, `resolution sweep` and
  `unanswered turn sweep`;
- the dispatcher's deliveries: `paged cursor sweep` and `delivery retry
  sweep`;
- the health of the triggers, `failing trigger sweep`, `unfinished run sweep`
  and `recovered trigger sweep`, and of the synced accounts, `quiet account
  sweep`, `newest item sweep` and `item day sweep`;
- alerts, `open alert sweep` and `schedule alert sweep`, and what agents have
  spent, `spend sweep`.

In `pg_stat_activity` each is named by its sweep, as in `substrate: resolution
sweep`. The dispatcher reads the health beside its passes, so no delivery
waits for it: the triggers' in one task, the accounts' in another. After a read
that was stopped, that task does not run again for an hour. A read it repeats
where every write of the repository waits, right before it writes an alert, is
stopped after 10 seconds. OAuth passes and compaction passes have a limit of
their own of 2 minutes. An archive pass has none: it reads one snapshot to its
end.

### The indexes of the records

All records of all repositories are in one table, and every index on it costs
every write of every kind about 3 µs, whichever kind the index is for: with
770 of them an insert took 2.7 ms on a test machine, with 100 of them 0.6 ms.
A list of a small kind paid the same way, 5 ms of planning against 1 ms. So
the server builds the indexes a declaration asks for only once one repository
holds 2,000 records of the kind, and drops them when none holds 1,000
([decision 0391](decisions/0391-an-index-exists-while-its-kind-holds-enough-records-and-no-declaration-waits-for-one.md)).

One pass does both, one index at a time and builds first, at the start, every
5 minutes and after each apply. It takes no lock a read or a write waits for.
What it has to do it reads from the database each time, so a restart in the
middle of one loses nothing.

- A build logs `substrate: building an index behind the listener` with the
  `kind`, its `number` and `of` how many, then `substrate: built an index`
  with `took`. It reads the whole table twice, about a minute over 3.6 million
  records in 37 GB, and waits for every transaction that was open when it
  began.
- While a build or a drop waits, `substrate: still at an index` says every
  minute whom it waits for (`waitsFor`, the session's `application_name`) and
  `since` when that runs.
- A drop waits at most 30 s for older transactions. Past that the pass ends
  with `an older transaction still holds the records table`, and the next one
  goes on.
- An index that cannot be built keeps back no other build and no drop. It logs
  `substrate: an index could not be built` with the `kind`, the `properties`
  and the `error`, and is tried again after 5 minutes, then at pauses that
  double up to 6 hours, since each try reads the whole table. A restart tries
  at once. The usual cause is a value of more than about 2,700 bytes in an
  indexed property (`index row size … exceeds btree version 4 maximum 2704`).
  A kind with the index refuses to write such a value, and one below the limit
  takes it.
- The first pass of a release that has this drops the indexes earlier releases
  built for small kinds, the shipped kinds' among them, each in milliseconds
  when no older transaction is open. An older release that opens the same
  database again builds those of the shipped kinds at its start, before it
  listens.

`substratectl indexes` prints the same from outside.

**A purge erases the record's sealed material.** When the GC sweep purges a
tombstone, or `DELETE ?purge=true` purges a record, the record's rows in
`sealed` go in the same transaction, and the archive's next pass deletes
their copies. A tombstone keeps them, so a restore reads its secrets again.
Every open of a repository as its writer, the server's and an operator
command's alike, and each sweep after it, also erase every sealed row that
no record, live or tombstoned, holds the ref of: the rows purges in earlier
releases left behind, and any an imported copy carries. So the archive never
copies one, and `repository verify`, which opens the repository read-only,
names each such row as an orphan until the next open erases it. The erasure
covers the live table and the archive only, so every earlier copy that held
the record's secrets keeps their ciphertext
([a rotated or deleted secret stays in older backups](#a-rotated-or-deleted-secret-stays-in-older-backups)).

The trigger dispatcher runs each repository's pass in a goroutine of its own,
at most 8 at once. The cap bounds the function runner processes and the
transactions the dispatcher has in flight; a pass takes a connection for each
statement or transaction and none while a function body runs. Every tick
queues one pass for each repository that has none running or queued, and a
pass that ends starts the next queued one at once, so while passes are short
every repository gets a pass per tick. A commit that a record trigger may
deliver queues a pass of its repository as well, of the record triggers alone
and at most four a second
([decision 0378](decisions/0378-a-commit-asks-the-dispatcher-for-a-pass-and-the-tick-stays-behind-it.md));
a tick that finds one running has its own pass start when it ends. The queue
takes repositories in order of how long ago their last pass started, a
repository that has never run first, so busy older repositories cannot keep a new one at the back
([#639](https://github.com/geoah/substrate/issues/639)). Eight long passes do
fill every slot, and then a new repository waits for one of them to end.
What bounds that wait is the per-trigger budget: inside a pass each record
trigger gets 30 seconds before the pass moves on, plus the one delivery in
hand ([how a pass walks triggers](functions.md#triggers)). There is no bound
on the pass as a whole, so a repository with many backlogged or slow record
triggers holds its slot for roughly 30 seconds per trigger. Its schedule
triggers do not wait for that walk: they fire in a lane beside it, up to
`SUBSTRATE_TRIGGER_LANE_WORKERS` (4) triggers at once, one fire per trigger
at a time
([decision 0150](decisions/0150-a-schedule-lane-fires-its-due-triggers-in-parallel-one-fire-per-trigger.md)).
Every delivery of every pass, each record trigger's turn and each schedule
fire, holds one of 16 process-wide delivery slots, so the passes run at
most sixteen runner processes and sixteen transactions however many of them
and of their lanes are busy; a delivery that finds every slot held waits for
one. The triggers of agents
[run behind the pass](functions.md#triggers), and they and the scheduled
follow-ups hold one of 16 slots of their own
([decision 0353](decisions/0353-an-agents-trigger-runs-behind-the-pass.md)). A
wake, a retry by hand and a webhook fire take no slot. A wake never walks a
record trigger beside the pass's turn on it: whichever starts second runs
nothing
([decision 0182](decisions/0182-a-record-trigger-is-walked-by-one-caller-at-a-time.md)).
Schedule triggers that
name the same Python function still fire one after another, because the
runner keeps one process per function. A fire that starts more than a
minute after its occurrence logs `schedule fire dispatched late` with the
trigger and the delay. The other loops still walk repositories one
after another.

Writes to one repository run one at a time: each holds the repository's
changelog lock from its start to its commit. An owner's put, patch or delete of
a data record through the API or the console goes ahead of queued background
writes such as function effects, agent writes and syncs; every other write,
an owner's blob upload or vocabulary apply included, queues with the
background writes. A queued background write becomes eligible to go ahead of
pending owner writes once 8 owner writes have started since it queued or it
has waited 2 seconds, and even then it waits for the background write admitted
before it to take the lock. Priority never shortens the transaction already
holding the lock.

### Collecting orphaned mapping targets

A record minted from a mapping's source outlives that source: delete the last
mirror that projected onto it, or replace a provider (which purges its rows and
mints them under new ids), and the target's mapped properties recompute away
while the row stays. The engine always **marks** those rows — `filter.orphaned`
lists them, `substratectl get <kind> --orphaned` prints them
([the orphan mark](projection.md#when-the-last-source-goes-the-orphan-mark)) —
and by default it collects none of them.

`SUBSTRATE_ORPHAN_GRACE` turns the collection on. With a positive duration, the
GC sweep tombstones every marked record whose mark is older than the window AND
that no live record points at, and the same sweep collects the tombstone like
any other. Three things keep it honest, and they are all worth knowing before
setting it:

- **The window is the guard.** "The last source went" is also what a connector
  outage, a revoked token and a re-seed in flight look like from inside the
  engine. Set the window longer than the longest sync gap you would consider
  normal; a week (`168h`) is a reasonable start on a personal substrate.
- **A referenced record is never collected.** If anything live still points at
  it — a task's assignee, a message's author — it is spared however old the
  mark is, and the mark stays for you to look at.
- **A rebuild restarts every window.** The mark is derived and its stamp is not
  in the changelog, so `repository rebuild` re-derives the fact and stamps it
  now. Nothing is collected sooner because of a rebuild; some things are
  collected later.

A deployment with the knob set logs a warning at boot naming the window, because
this is the one loop that deletes records nobody asked it to delete
([decision 0092](decisions/0092-an-orphaned-mapping-target-is-marked-and-collected-on-request.md)).

Keep it to **one replica**. The watch signal and the trigger dispatcher are
in-process, and two dispatchers would serialize on compare-and-swap rather than
scale. The archive passes lean on the same shape: one writer process per
repository.

## A repository set aside at start-up

A repository the start cannot bring to serve is **set aside**, and the
server starts and serves the others
([0281](decisions/0281-a-repository-the-start-finds-damaged-is-set-aside-in-memory-and-the-rest-serve.md)).
So is one whose first open fails, after the start, at a step that reads or
rewrites its own rows: a repository migration, the load of its stored
vocabulary or the upgrade of the shipped packages
([0326](decisions/0326-a-repository-whose-first-open-fails-is-set-aside-like-one-the-start-sets-aside.md);
the stage `first open`, below).
Nothing about it is stored, and from the moment it is set aside the server
writes nothing to it: it never opens it, holds no writer lease on it and
runs no loop over it, and the next start decides again. What the start
does to one repository goes through one gate: the opening of its data key
wrap, its writer lease, its keying, its recorded deletion or take, the read
of its directory, its 0.x import or cleanup, its restore and the check of
its rows. The gate passes over a repository already set aside, so no later
pass reads its directory or changes anything of it (its adopted 0.x history
is not cleaned up, and a deletion or a take recorded for it waits, its mark
kept, for a start that finds it whole), and a failure that is the
repository's own sets it aside with the pass as its stage. What is not one
repository's is done outside it, and its failure stops the start: whether
the wraps that name another key open, the one read of which repositories
hold a recorded deletion or take, and the listing of the data root and the
archive. The archive's store not answering is no repository's damage: a
copy the start had not begun to write (an archive with no row, the copy a
take removed the rows for, staged again) is left for a later start, as an
archive the store does not answer for always was, and one it had begun is
set aside at `archive store` (below). What the start
committed for it before the failure stays, and is resumable (below). What sets one aside, by the `stage` its log line
names:

| Stage | What failed for it | The way back |
| --- | --- | --- |
| `credential key` | its row's data key wrap names this host's key and does not open | restore its row in `repositories` from a database dump taken before the damage: the row is what the start reads, so an archive restored beside it changes nothing |
| `writer lease` | its writer lease could not be taken, for a reason that is neither another process holding it nor a database that stopped answering | a restart; the error names what failed |
| `id` | a repository or a 0.x directory from before ids could not take its id: a data key that does not open, a name another repository took since the copy was made | as the error says: restore it, list it in `SUBSTRATE_IMPORT_WITHOUT_SECRETS`, or move the directory out of the data root. A directory is tied to a row by one of two things only: its data key opening to the row's (a manifest's id is held to the row of that id the same way), or the keying's own record, `repositories/.keying/<name>` under the data root, which the keying writes before it gives the row of that name its id and every start reads before any directory; tied, the row is set aside with it (its blobs and spool are in it), whatever the directory holds. Where neither ties it, the directory claims its name alone, and the repository that holds the name serves, whatever the manifest says in the clear |
| `take` | a take its operator recorded (`archive resolve --take-archive`) failed once it began to remove the repository's rows and files | repair what the error names, then restart: the choice is still recorded, and the next start carries the take on from the copy staged for it. A take whose staged copy the restore would refuse sets nothing aside: the repository stays whole, and is served when the server serves, as it would have been without the take; the choice stays recorded, and the log names what the copy failed |
| `boot check` | its directory, which the start could not read, or its rows: a 0.x directory that disagrees with them at a seq, an import a start began whose archive cannot be read now or holds a line whose `sum` does not verify, a history conversion step that refuses a line | put the archive (or the 0.x directory) back, or restore it from a copy taken before the damage. A row the comparison or the conversion refuses is named by its seq, and the repository's 0.x directory, where it had one, is kept whole until its history converts: its `changelog/` segment files hold that seq's line, one JSON line with its `sum`. Write the row's columns in the `changelog` table back from that line, or restore the database from the copy taken before the upgrade, check the table with `substratectl --dsn … repository verify --recanonicalize`, and restart: the next start converts the history and only then removes the directory's |
| `import` | a 0.x directory with no row: a data key this host's key does not open and the operator did not list, a manifest that does not read, a newer dialect, a sealed file the key does not open, a name another repository holds | list it in `SUBSTRATE_IMPORT_WITHOUT_SECRETS` ([restore without the credential key](#restore-without-the-credential-key)), restore it, or move it out of the data root. Like the keying's, it only claims its name |
| `restore` | an archive with no row, or the copy staged for a take whose rows the take removed: a data key this host's key does not open and the operator did not list, a sealed value the key does not open, a newer dialect, a piece or a line that does not verify, a name another repository holds | list it in `SUBSTRATE_IMPORT_WITHOUT_SECRETS`, restore `repositories/<id>/` in the archive from a copy, or move it out of the archive. For a name another repository holds, delete that repository, or import this one under another name with `substratectl archive import <id> <archive> --name <name>` ([restore under another name](#restore-under-another-name)), which the cause names. It only claims its name, under the name its newest manifest gives |
| `archive store` | nothing of the repository: the archive's store did not answer (refused the connection, timed out, answered a service error) while the start read the repository's copy, after it had written part of it (a restore, or an import a start began) | nothing to repair in the repository: once the store answers, a restart finishes it from the same copy |
| `first open` | its first open, after the start: a repository migration, the load of its stored vocabulary or the upgrade of the shipped packages failed on its rows for a reason the server names as the repository's, and that step's transaction rolled back. It is set aside when the first request or loop opens it, not at the start | the warning names the step and what it refused: a migration ledger row removed by hand, a row a migration refuses, a stored declaration the load refuses, a row the upgrade's new declaration does not keep. A restart alone cures none of these, since the same step meets the same rows: repair the rows the error names in the database, or run a release whose step admits them (for a refused upgrade, a release that fixes the shipped declaration, or the release before it, restoring the database and the data root together from the copies taken before the upgrade where it closed the way back), then restart: the next start's first open runs the step again |
| `people` | its people, after the boot check: the index of who may sign in to it, derived from its person actors, could not be written, or its sign-in record from before identities could not become an identity (a sign-in record that does not open is not this: that repository is served and refuses to open until `user reset` names it) | the error names what failed; a restart runs the pass again |

These still stop the server, because no repository's absence cures them:
the database not answering (a failure after which the database does not
answer a ping is the database's, and so is a connection lost, refused,
reset or timed out, a statement canceled, a serialization failure or a
deadlock, a resource limit or the database shutting down, whatever the
ping then says), the start interrupted, another process
holding a repository's writer lease ([below](#one-writer-per-repository-and-a-second-is-refused))
or the server losing its own, a credential key that opens no wrap or one
that names another key (the wrong key, not a damaged row), an entry under
`repositories/` named by neither an id nor an authority, a SQL migration,
and **a start that set aside every repository it found**: a server with
nothing to serve stops with each one's error, as it always has, so a
deployment of one repository sees no change. The repository migrations,
the load of the stored vocabulary and the shipped vocabulary upgrade run at
a repository's first open, after the start, which the server does not wait
for before it listens: one that fails for a reason of the repository's own
sets that repository aside at `first open` and runs again only at the next
start, and the other repositories are not touched by it. A repository's
own reason is one the server names: a ledger this binary cannot continue, a
migration that refuses the rows it meets, a stored declaration that does
not load, a shipped upgrade a row's values refuse, stored data that is
corrupt. A failure that may pass with nothing changed (a connection lost,
refused, reset or timed out, a full disk or another host limit, a
statement canceled, a serialization failure or a deadlock, the database
shutting down, a commit whose answer was lost, the request canceled), and
any failure the server cannot name, a constraint or a value the data fails
included, set nothing aside: the next open runs the step again, at most
every trigger dispatcher tick (5 seconds by default) from the background
loops.

**How it shows.** Each one logs at warn, once, at the start (one set
aside at its first open logs `substrate: repository set aside at its first
open`, at the stage `first open`, with the `step` that failed). What a step
refused is in that warning alone: the `503` a client gets names the step (a
repository migration, the load of its stored vocabulary, the upgrade of its
shipped packages) and not what it refused, and `repository list` reads `set
aside` from the leases and nothing more. An operator command that opens the
repository as the writer, with the server stopped, meets the same step and
logs the same warning on its own standard error:

```text
level=WARN msg="substrate: repository set aside at start-up; the server serves the others and never opens it until a restart finds it whole" repository=ada.example.com key=rnd-… stage="boot check" error="…"
```

and the start ends with `substrate: started with repositories set aside`,
with `setAside`, `serving` and the ids. The metric
`substrate_repositories_set_aside` holds the count, and `substratectl
repository list` shows each one's `STATE` as `set aside`: a running server
holds the writer lease of every repository it serves and none of one it set
aside, which the list reads from `pg_locks`. While the start is still
checking, a repository it has not reached yet reads `set aside` too. A 0.x
directory or an archive the start set aside before it had a row has none;
with `SUBSTRATE_DATA_ROOT` set, the list reads the data root and the archive
(with the server's `SUBSTRATE_ARCHIVE` settings) and shows it too, by its id
and with no creation time. `substratectl repository verify <name>` holds a
set-aside repository's table and archive to each other beside the running
server and names what does not verify.

**What it answers.** Every request for it answers `503 unavailable` with
the reason `set_aside` and a five-minute `Retry-After`: a token of its own
(an app's check of its set up included), a webhook addressed to it by its
id, and a sign-in, a deletion or a second factor's enrollment once the
password and code are right. A sign-in into a
repository whose data key wrap is damaged cannot read the password, and
fails as a wrong one does; a webhook addressed by the name answers the
door's one refusal, as an unknown name does. The console's sign-in page and
`substratectl` say the repository is set aside and that its operator brings
it back. Nothing is lost that was not lost already: an app's queued writes
stay queued, and a webhook's provider retries.

**What the start may already have written.** A start does its work on a
repository in steps that each commit, and it sets the repository aside at
the step that fails, not before the first. So a set-aside repository may
hold what the steps before the failure committed:

- **The keying** (stage `id`): the row may already carry its new id, with
  every table's rows moved to it, and the directory's manifest may already
  name the id while the directory is still under the name. The next start
  carries the keying on from where it stopped under the same id.
- **A history conversion** (stage `boot check`): the table's lines may
  already be converted to this binary's changelog dialect, and its stamp
  says so. An older server refuses that repository, as it would after a
  whole start.
- **An import or a restore** (stages `import` and `restore`): a 0.x
  directory or an archive with no row may have a row and part of its fold,
  with an `import_progress` row marking the import unfinished. The next
  start resumes it, reading the same copy, and sets it aside at the boot
  check if that copy is gone.

None of these is the damage: each is what any start does, and the next one
finishes it. They matter when you restore from a copy instead of repairing
in place: restore the copy and the database from the same point before the
start, both of them, since a directory from before the keying beside a row
that took its id is the mismatch the keying is careful about.

**The way back** is the repair the error names, then a restart. The server
holds no file of a set-aside repository open and no lease on it, so its
archive or its 0.x directory can be put back while the others serve; the
restart is what checks it again. A repaired repository serves at that
start; one still damaged is set aside again with the same error.
`substratectl repository rebuild` is not a repair for any of these: it
opens the repository, and the start refuses to.

**Operator commands beside it.** The server's list of what it set aside is
its own memory, and an operator command runs in a process of its own, so
what tells the command is the server's locks: a running server holds the
database's writer lock, and the lease of every repository it serves and
none of one it set aside. A running server holds at least one: a start
that serves no repository stops.

| Command | What tells it | What it does |
| --- | --- | --- |
| `database reclaim --apply` | it takes the database writer lock and every repository lease without opening any repository | refuses beside a running writer and rewrites only the selected tables |
| [`user quarantine --all`](#quarantine-after-a-restore) | it opens as the database's writer | refuses beside a running writer or with any repository set aside |
| `repository rebuild`, `repository compact`, `repository apply-retention`, `repository reindex`, `repository rotate-generation`, the `archive` commands, and a `user reset` that writes a person's actor | it opens as the writer, and its start takes the database's writer lock before it keys, checks or imports any repository: the server holds it, so it refuses there; a server of a release before the lock holds only the leases, and the first one the command meets refuses it | beside a running server it refuses having written to no repository, whatever repository it names, a set-aside one included, and the refusal names the holder; with the server stopped, its own start decides again and refuses a repository it finds damaged, as the server does |
| an import or a restore | it happens at a start, the server's or a writer command's | the same as above |
| `repository reembed` | it opens read-only beside the server and runs no start, so it reads the leases before it writes its queue rows | refuses a repository the running server holds no lease of while it holds others' (`set aside`), and writes no queue row for it |
| `repository verify`, `repository list` | they read and write nothing | they run, and name what does not verify or read `set aside` |


## One writer per repository, and a second is refused

**Two processes on one database are refused at open**, whether or not they
share a data root
([0083](decisions/0083-a-repository-has-one-writer-and-a-second-is-refused-at-open.md)).
The exclusion is **the database's writer lock**, held by its one writer
process (below), and **each repository's writer lease**, a Postgres
session-level advisory lock per repository keyed by its id, all on one
connection pinned for the life of the process. They hold whatever the
second process's data root or archive is.

**A database has one writer process**
([0325](decisions/0325-a-database-has-one-writer-process-and-a-retaken-lease-checks-who-else-started.md)).
A start that writes, the server's or a writing `substratectl --dsn`
command's, first takes the database's writer lock on that same connection,
a Postgres advisory lock of the two-integer form,
`(hashtext(current_schema()), hashtext('substrate|writer'))`, which shows in
`pg_locks` with `objsubid` 2. Another process holding it refuses the start
with `another process is this database's writer`, naming the holder as a
lease's refusal does. It holds on a database with no repository too, so a
start is the only way to become a writer, and two writers cannot run at
once whatever repositories each saw. A read-only command takes no lock.

**A start takes every lease before it applies a migration**
([0324](decisions/0324-a-start-takes-every-writer-lease-before-it-migrates-and-a-retaken-lease-checks-the-migrations.md)).
Holding the database's writer lock, it reads every repository, under a lock
that stops a new one from appearing, and takes each one's lease. A server
of a release before ids holds them by name, so a repository's name is asked
of too. Then it applies the pending migrations on the same connection, and
before each one checks again that no repository it does not hold has
appeared. Only then does it sweep, build indexes or open a repository.

So **a second start beside a running server** is refused before it has
applied a migration or written a row, whatever it has pending: the running
server holds the database's writer lock, and a server of a release before
the lock holds its repositories' leases. The refusal names the lock or the
repository, and the holder, and `schema_migrations` is as it was. What a start does before
the lease it has done: it made `repositories/` under its data root and the
two isolation roles where they were absent, and beside a running server
both exist already. A start that finds a database with no
tables has nothing to hold and migrates it. A read-only command takes no
lease and applies no migration.

**A deployment replaces its one server process and never rolls two.** A
rolling update that starts the new process before it stops the old one
waits for ever: the new one is refused for as long as the old one runs.
Stop the old process, then start the new one.

**From v0.123.1 or before, see the old server gone before the first
start.** A server of those releases retakes its lease without reading the
migrations (below): one whose lease connection drops while the new start
migrates, and which then stops, takes the lease back and goes on under a
schema it was not built for. Stop it, and check that no session whose
`application_name` starts with `substrate-writer-` is left in
`pg_stat_activity`, before you start this release.

A server that cannot take the database's writer lock or a repository's
lease **does not boot**. Beside a running server of this release it is the
lock, and the error names it, its holder and the rule:

```text
substrate/engine: another process is this database's writer. One server per database: this
start applies no migration and writes no row; stop every running server and every writing
substratectl command, then start this one. The lock is the advisory lock
(hashtext(current_schema()), hashtext('substrate|writer')), visible in pg_locks with
objsubid 2. Held by pid 4242, application_name "substrate-writer-…", client_addr 192.0.2.10,
backend_start 2026-01-01T00:00:00Z
```

Beside a server of a release before the lock it is a repository's lease, and
the error names the repository and the rule:

```text
substrate/engine: boot check: repository ada.example.com (id rnd-0vrkvsgbs6bnz2sjy4196kccck):
substrate/engine: another process is this repository's writer: repository
rnd-0vrkvsgbs6bnz2sjy4196kccck. One server per database: this one refuses to open the
repository rather than write it from a directory of its own. If no server is running,
the holder is a connection that has not gone away yet; the lease is the advisory lock
hashtext(current_schema() || '|writer|' || 'rnd-0vrkvsgbs6bnz2sjy4196kccck')::bigint,
visible in pg_locks. Held by pid 4242, application_name "substrate-writer-…",
client_addr 192.0.2.10, backend_start 2026-01-01T00:00:00Z
```

**To see who holds the database's writer lock**, ask `pg_locks` for the
two-integer key, in the schema the server runs in:

```sql
SELECT l.pid, a.application_name, a.client_addr, a.backend_start, a.state
  FROM pg_locks l JOIN pg_stat_activity a USING (pid)
 WHERE l.locktype = 'advisory' AND l.objsubid = 2
   AND l.classid = (hashtext(current_schema())::bigint & 4294967295)::oid
   AND l.objid = (hashtext('substrate|writer')::bigint & 4294967295)::oid;
```

**To see who holds a repository's lease**, compute the key and ask `pg_locks`. The key is
`hashtext(current_schema() || '|writer|' || <repository id>)::bigint`, composed
the way every other advisory lock the engine takes is:

```sql
WITH k AS (SELECT hashtext(current_schema() || '|writer|' || 'rnd-0vrkvsgbs6bnz2sjy4196kccck')::bigint AS key)
SELECT l.pid, a.application_name, a.client_addr, a.backend_start, a.state
  FROM pg_locks l JOIN pg_stat_activity a USING (pid), k
 WHERE l.locktype = 'advisory' AND l.objsubid = 1
   -- pg_locks splits a 64-bit advisory key across two oids; the mask is what
   -- keeps a negative key's halves unsigned.
   AND l.classid = ((k.key >> 32) & 4294967295)::oid
   AND l.objid = (k.key & 4294967295)::oid;
```

Run it in the schema the server runs in: `current_schema()` is part of the key,
so a psql session on a different `search_path` computes a different one.

A lease is released by its session ending, so a writer that crashed holds
nothing once its backend is gone and the next boot simply takes it. A lease
still held with no server running is a connection that has not gone away yet —
a pooler in front of Postgres will do that — and `pg_terminate_backend(pid)`
on the pid above ends it.

**The lease's session is named and reaped fast.** The pinned connection sets
its own `application_name`, `substrate-writer-` and a token minted once per
process, and its own server-side keepalives (`tcp_keepalives_idle` 10 s,
`tcp_keepalives_interval` 5 s, `tcp_keepalives_count` 3, `tcp_user_timeout`
30 s), so Postgres ends a lease session whose client vanished in about thirty
seconds rather than the two hours the OS defaults allow. A platform that
refuses one of those settings gets a `WARN` naming it, and the lease works
without it. The name is what the holder query above shows in
`application_name`.

**A dropped connection fails closed.** A heartbeat proves the pinned
connection alive every five seconds, and every round trip the lease makes —
the heartbeat's and an acquisition's alike — is bounded at three: a host that
vanished leaves the socket open, so a session that never answers is a lost
lease and not something to wait on. The moment the session
cannot be proven alive the process logs at `ERROR` and refuses every write with
`503 unavailable` until it has taken back every lease it held — or until it
holds none, because a lease guarding nothing has nothing to be lost about.
A write is held to that refusal at its door, again once it holds the changelog
lock, and again immediately before it commits, so a write that queued behind
another one cannot land under a lease that went away while it waited. Every
later beat tries again, so a Postgres that restarted is recovered from without
restarting the server, and the recovery is logged at `WARN`.

**A retake checks the migrations and who else started.** A lease proves a
session, not a process: while a server's connection was down, another
process may have taken the free lock and leases, migrated the database or
written to it, and stopped. So every start that writes leaves a mark in the
database (`writer_starts`), a random value no other start leaves, once it
holds the lock and every lease and its migrations are applied
([0325](decisions/0325-a-database-has-one-writer-process-and-a-retaken-lease-checks-who-else-started.md)).
A retake takes the database's writer lock back first, and stays refused
while another process holds it, logging at `ERROR` that another process
took it. Then it takes the leases, reads `schema_migrations` and the mark,
and compares them with what the server started under. Where either moved,
the server logs at `ERROR` which it found, lets its lock and leases go,
stops its passes and refuses every write with `503 unavailable` for the
rest of its life: restart it, and it serves what the other process wrote.
There are three lines: another server migrated the database meanwhile; the
start mark is not this process's, which is another start, or a database
restored from a copy taken before this server started; or the database
holds no start mark, which is a database emptied or replaced. A start that
left its mark and died before it served still counts, so a server whose
connection dropped meanwhile refuses until it is restarted.

**An equal mark is not the same history.** It says the stored mark is this
server's, not that the database holds what the server wrote. A copy taken
after the server started holds its mark: restored under the running server
with no other writer started on it, the migrations and the mark both match,
and the server goes on from memory newer than the database. So stop every
writer before restoring a database and start it again after, as
[the restore](#backups) and [the archive's contract](#the-archives-contract)
say. Seeing that case needs a comparison of what each repository holds,
which is not small, and the retake does not make one.

Where a retake finds the migrations and the mark as the server left them,
every write stays refused while it stops the passes that hold a position in
memory (the search reindex, the reprojection and a compaction pass in
flight) and has the archive pass read its archive record again; then writes
are accepted, and then the passes start again, so none of them goes on from
where it stood while the lease was gone. A read-only command and a
start refused at the lock or a lease leave no mark, so neither leaves the
server whose lock it met refused. What a retake does not see is a process of
a release without the lock and the mark: v0.123.1 and before take neither,
which is why the first start of this release is held to the migration check
and to the order above.

A connection the server gave up on is not always one Postgres has noticed is
gone: after a network blip the old backend can live on, still holding every
lease. When a retake or an acquisition is refused, the server reads the
holder; if it carries THIS process's `application_name`, it is the process's
own orphaned session, so the server ends it with `pg_terminate_backend`, takes
the lease again inside the same beat and logs at `WARN` that its previous
session was ended. A holder under any other name is never touched. The server
keeps refusing while another process holds one of its leases, which is the
honest answer, and logs at `ERROR` that another process took the lease,
naming the holder's `application_name`, `client_addr` and `backend_start`:
stop that one, and run one server.

**A repository is leased before it is published.** The control-plane row is
what another process sees, so the lease is taken before it, on both paths that
write one: a registration takes it before the seed, and the boot's restore of
an archive or a 0.x directory takes it before the row it builds from the
manifest. Either one that fails hands it back. Without that order a second
server could see the new row and claim the repository — erasing it under a
failing registration, or, for a restore, serving a repository whose history
the import had not brought in yet.

**The read-only hat takes no lease.** `repository verify` and `repository
reembed` open with no lease on purpose, which is what leaves them safe to run
beside a live server; every other operator command opens as a writer and
meets the lease.

## Upgrading the binary

**Have an agent run the upgrade.**
[`skills/substrate-runbook-upgrade`](../skills/substrate-runbook-upgrade/SKILL.md)
is the runbook for the whole upgrade, from reading the notes to the
provider and sample upgrades afterwards, and the
[README](../README.md#upgrading) says how to install it. What follows is
the mechanics it relies on.

**Read the changelog first.** [`CHANGELOG.md`](../CHANGELOG.md) has one
section per release, newest first: the breaking changes, each with the steps
to follow in order, then what was added and what was fixed. Read the section
of every release between the version you run and the one you deploy. A break
in an env var, a default or the boot is listed there; the
[release page](https://github.com/geoah/substrate/releases) carries the same
section as its body. [Releasing](releasing.md) says how a section is written
and how a release is cut.

**Check Python wheels before switching binaries.** In the target server
image, with the operator's database connection and the server's sandbox
and index access, run the new CLI against the current database.

```sh
substratectl database check-python
```

The check reads each repository's live Python function records through
a connection scoped to that repository. It applies no migrations. For
each PEP 723 block, it installs direct and transitive dependencies into
a fresh temporary environment and removes it. It requires Linux
confinement and the connect gate, contacts package indexes and any
declared dependency URLs, and starts no function. Check the reported
counts and keep the report private. The check covers stored declarations
at the time of the read. Repeat it after changes or a restore, and test
any new package versions separately.

**Hold the upgrade if the check fails.** Use the repository id and function
reference in the report to review the affected declaration. Check index
access and the target Python version and platform. Replace any source-only
dependency with a compatible wheel release and reapply the function, or
upgrade its published package. If no such release exists, arrange for a
wheel built separately in a trusted build environment before proceeding.
Rerun the check. A missed dependency can cause that function's deliveries
to park at restart. Other functions and stored records remain available.

Allow space and index access for a cold wheel cache per installation.
The old shared cache is ignored. A server killed before it can reap a
process may leave an unused environment. With the server stopped, the
runner cache under `substrate-runner/py` can be removed and rebuilt on the
next start. This runner change alone requires no database conversion.
For a rollback, stop the server and use a clean runtime cache for the
older binary. Follow the backup and migration rules below for
other changes in the same release.

**Take a backup before you deploy** ([backups](#backups)). Stop the server,
whose last pass leaves each repository's archive at the head it stopped at,
then copy the database (a dump), the data root and the archive, if it is
kept elsewhere. An upgrade that applies a schema migration closes the
rollback for the whole database, and the copy you take beforehand is the
only way back.

**Each repository carries two dialect stamps, and each refuses a binary that
is behind it.** The
[vocabulary dialect](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)
says what shape the stored declaration rows are in, and the
[changelog dialect](changelog.md#the-dialect-a-changelog-is-written-in) says
what a binary must understand to replay the entries. A binary whose maximum is
below a stored stamp refuses to open that repository, by name, and the API
surfaces the refusal as `503 unavailable` with a `Retry-After`, never as an
invalid token, so a store the binary cannot serve is diagnosable rather than
mysterious. There is no promotion step: a fresh
repository is stamped at the binary's maximum at its first open, and the
changelog's claim is written by the first transaction a binary appends, so a
new binary that opened a repository and wrote nothing leaves that stamp alone.
History is rewritten in one case only: a binary that carries a
[conversion step](stored-format.md#conversions) above a repository's changelog
dialect converts that repository at its boot check, once, before it serves
it, and logs `substrate: converting the changelog` with the dialects and the
steps. What that costs is one walk of the history for each step, and the
records are rebuilt after it only where a step changed a line of that
repository or says it must (`Refolds`): the line after it says either `the
fold is rebuilt from it next`, and the rebuild replays the history twice, or
`no line changed, so the fold stands`
([conversions](stored-format.md#conversions)). As measured on a test machine,
not as a promise, over 150,540 lines: the walk of two steps took 43 s, and
each replay ran at about 1,000 to 1,700 lines a second, the same at its last
line as at its first, so that start took 283 s. The replay plans every
statement as it goes, which costs about 18% and is what keeps a line's cost
flat. A repository an older build left between its two replays has a fold
table vacuumed first, said before it waits (`vacuuming a fold table whose
statistics say it is empty before a replay` in the log): 338 ms for 2,784
pages of `refs` there. Its wait for the table's lock is at most ten minutes;
a reset that cannot run is the warning `could not vacuum a fold table`,
naming the table and the command to run once it is free, and the start goes
on with a replay that may be slow.
The boot check takes the repositories one after another, and the server
listens only once it has finished them all, so a long conversion and rebuild
of one repository holds the start of the whole server and every repository
on it, logging `still booting` every 10 s until the listener is up. Plan the
upgrade of a server holding a long history for that wait.

**Rolling the image back is only safe while both stamps and the schema still
fit.** An older binary refuses a repository stamped above its maxima and a
database holding a migration it does not carry (below), so the way back from
either is to restore the database, the data root and the archive together,
all from the copies taken before the upgrade, and boot the older binary under
the same credential key. A database restored alone is not a rollback: the
archive still holds what the newer binary wrote, and the older binary's boot
meets it, refusing the repository or importing its newer lines into the
restored copy.
Rolling *forward* to a binary whose maxima cover the stamps always works.
Going back to an older server any other way is not supported, and a release
that closes the way back says so in its notes
([stability](stability.md#going-back)).

**From a release before the archive.** A release before the archive kept
each repository's history in its directory under the data root, and wrote
it there before every commit. The first boot of a release with the archive
holds each such directory to the table, imports any line it holds past the
table's head, removes its manifest, segments and sealed files, and keeps its
blobs and spool ([what happens at boot](#what-happens-at-boot)); the archive's
first passes then copy every repository whole, paced as
[the archive](#the-archive) says. That boot applies migration 0022, which
adds the archive's mark to the `repositories` row, so the way back to the
older release is the database and the data root copied before the upgrade,
restored together: the older binary refuses the migration and reads no
archive. `SUBSTRATE_CHANGELOG_SEGMENT_BYTES` and
`SUBSTRATE_DIGEST_BYTES_PER_SECOND` are no longer read; a host that still
sets either boots and ignores it, and `SUBSTRATE_ARCHIVE_BYTES_PER_SECOND` is
the pacing that took the digest's place.

[Quarantine](vocabulary.md#quarantine) is what a tightened contract does: a
binary that narrows what a declaration may say quarantines each installed
bundle whose stored closure no longer admits, rather than bricking the
repository. Re-installing the bundle, or a later open under a binary that
relaxed the contract, clears the marker.

**A webhook trigger declares the headers its callable reads, since decision
0097.** A trigger written before that as `source.webhook: {}` or `{key: …}`
keeps working, but its fires carry only the five headers that describe the
body (`content-type`, `content-length`, `content-encoding`, `user-agent`,
`date`); a header the callable read from the old built-in list
(`x-github-event`, `stripe-signature`, the Pebble app's `x-index-*`) reads
as absent until the record lists it under `source.webhook.headers`. Before
deploying that binary, run
`substratectl get substrate.reamde.dev/core/trigger -o yaml`, find every
webhook arm, and add the names each callable reads; adding a shipped
sample again does the same for its own trigger but discards a hand-set `key`
([functions](functions.md#triggers)).

**Every migration a start applies is logged.** The runner logs
`substrate: ran a SQL migration` at INFO for each schema migration it
applies, with its `version`, its `name` and how long it `took`, and
`substrate: ran no SQL migration: none is pending` when there is none; a
repository's open logs `substrate: ran a repository migration` for each of
those. A read-only command applies none and logs neither.

**A migration this binary does not carry stops the boot.** The runner records
each migration's version, name and sha256 in `schema_migrations` as it applies
it, and every boot reads that table back before applying anything. A recorded
version the binary does not embed means a newer binary migrated the database,
and the binary refuses to open it: every step after the runner (the orphan
sweep, the boot check) writes to the schema, and
an older binary does not know the shape it would be writing to. The refusal
names each such row by its recorded name, which is the migration file's name
(`0002_something`); the tree's history says which release added that file. The
repair is to run that release or a later one, or to restore the database and
the data root together from the copies taken before the upgrade, under the same
credential key, as for any rollback (above). This is the database's own downgrade
refusal, beside the two per-repository ones above, and it closes the rollback
even when no repository was written: a new binary that carries a migration
applies it at its first boot. The operator commands that open the engine
refuse the same database: `repository rebuild`, `repository reindex` and
`repository rotate-generation` run the same runner, and `repository verify`,
`repository reembed` and `user reset` read the same table (below).
`repository list` and `inspect` read the tables directly and do not.

**A read-only operator command applies no migration.** `repository verify`
and `repository reembed` run beside a live server, and a newer `substratectl`
that migrated that server's database would close its rollback. So they read
`schema_migrations` and apply nothing: a database missing a migration they
carry is refused, naming each one, and a database holding one they do not
carry is refused as the boot refuses it. The refusal reads:

```text
substrate/engine: the database has not applied migrations this binary carries:
1 migration(s) pending, 10 (0010_records_matching), and this process opened the
database read-only; open it once with a process that writes (the server's boot
applies them), or run the substratectl of the release the server runs
```

Run the `substratectl` of the release the server runs. The writing commands
need the server stopped and apply pending migrations as its boot would, so
run them with the server's release too.

**A migration this binary does not recognize stops the boot too.** The same
read compares the recorded hashes against the files the binary carries. A
difference means the database applied a migration whose text has changed
since, so the binary refuses before applying anything pending: a new migration
must not land on a schema its predecessors did not build. The refusal names
every migration that diverges, with both hashes, rather than the first one it
meets. A pending migration numbered below one the database already recorded
refuses for the same reason: the runner applies in order, and that migration
would land on a schema its successors already changed.

A released binary never triggers this, because a landed migration is never
edited. What does trigger it is a database migrated by a build from a branch
that was still revising its migration. Throw such a database away:
`mise run dev:wipe` for a development one, a restore from a backup a matching
binary wrote for anything else. There is no repair, because two branch
revisions of one migration can differ in any way at all.

**A repository migration is code the boot runs once per repository.** Where a
schema migration changes the tables, a repository migration rewrites what a
repository holds, through the changelog as ordinary record writes, so a
rebuild reproduces the result
([0099](decisions/0099-a-repository-migration-is-code-the-boot-runs-once-and-records.md)).
Each one runs at the repository's first open under a binary that carries it,
before the stored vocabulary loads, in one transaction with the row it leaves
in `repository_migrations` (`version`, `name`, `applied_at`, one row per
repository), and never runs again on that database. The ledger is checked the
way `schema_migrations` is: a recorded version this binary does not carry, a
recorded name that differs, or a pending version below one already recorded
refuses that repository's open by name, and the API answers `503`. A row
a migration rewrites whose kind the binary's registry does not yet hold keeps
its refs rows and observed points as they stand, and its kind is queued in
`index_reprojections`, so the background pass after the open re-derives the
refs rows, search bands and observed points of every row of it under the
loaded vocabulary.

**The ledger travels with the archive**
([0321](decisions/0321-the-repository-migrations-a-repository-ran-travel-with-its-archive.md)).
Every manifest names the migrations the repository had run as of its `head`,
each with the time it first ran (`repositoryMigrations`), and a restore, an
import and a take record them before the repository's first open, so the
open runs only the ones the repository had not: a restore runs nothing the
repository had run, and what the repository wrote after a migration ran is
left as it was. A manifest naming a migration this binary does not carry is
a newer binary's: its restore and its import are refused before any row,
naming it, and a take of it is refused while the repository is whole and
served. An archive written before the manifest named the ledger, and a 0.x
directory, which never does, restore as before: every migration runs once
more at the first open, so a migration is written to find nothing to do the
second time, and such a restore can still change what the repository wrote
after a migration first ran there (the relay rows migration 5 removes, a
bare word migration 2 can resolve now). The next pass of a server of this
release writes a manifest that names the ledger, so archive each repository
once under it before relying on an older copy. That is also how an archive
from an older installation, or from one that never opened it under the
newer binary, is brought up to date: the
[boot check](#what-happens-at-boot) folds it from its lines, the migrations
it lacks run at its first open, the rewrite lands in this installation's
changelog for the repository, and the ledger rows in this database. A process
that opened the data root read-only cannot run one, and refuses a repository
with a pending migration by name. The first
migration, `0001_qualify_bare_declaration_names`, writes the full identity
into every stored `kind:` pin, `trait:` pin, `traits:` binding and function
allowlist entry a binary before
[decision 0098](decisions/0098-a-declaration-names-a-kind-or-trait-in-full.md)
stored bare, resolving each word the way that binary did. Migration 9,
`link_actors`, makes every hand that writes an
[actor record](api.md#actors)
([0270](decisions/0270-every-hand-that-writes-is-an-actor-record.md)): it
tombstones every actor declaration the repository held (core shipped four),
clears each package's `actors` list, links the stored values that still name
a hand by its spelling (a package's `declaredBy`, a blob's `createdBy`, a
call run's `caller`, whose `principal` moves to `token`), and was to write
an actor record for every hand the repository held. It cannot: it runs
before the stored vocabulary loads, while the actor kind is still the
declaration kind the release kept, and writes none of them, though its log
line counts them. The open writes them instead, once per repository, after
the shipped upgrade and the people pass: the record of every actor a line, a
mark or a stored reference links and the repository holds none of, by the
hand it held that derives it (the person, the system, each package, function
and agent it ever declared, and each app a token was approved for), disabled
where the hand's code or approval is gone. The read takes as long as the
history is long and holds the open: it logs `reading the repository's
history once for the actor records it links` before it, and a restart in
the meantime starts it over; after it, it logs `wrote the actor records the
repository links and held none of` with what it wrote and how long it took,
and names every id no hand derives, which it leaves without a record. It leaves
`substrate/actor-records-filled` on the repository's own record, so the
opens after read nothing.

**A schema migration never changes what the fold holds.** The fold is every
table `repository rebuild` clears and fills again from the changelog
(`internal/engine/rebuild.go`): `records` with its derived columns `fts`,
`orphaned_at` and `ambiguous_at`, `refs`, `former_ids`, `annotations`,
`property_marks`, `property_offers`, the three tables of the
[observed index](observations.md#the-observed-index), and the delivery ledger
(`trigger_cursors`, `trigger_schedule`, `trigger_failures`,
`paged_cursors`; a rebuild brings a cursor back at its last acknowledged
delivery, not at the scan position past it). A SQL migration changes their
schema alone (an index, a table, a column whose default is the value the
fold writes) and never writes a row of one: `internal/engine/fold.go` is the
one path from the changelog into them. A change to what a row holds goes in a repository
migration, which writes it through the changelog as ordinary record writes,
so a rebuild replays it. A repository migration cannot repair a SQL
migration that already edited the rows: the rows hold the new value, a
write that changes nothing appends nothing, and the next rebuild puts the
old value back. `TestEveryMigrationLeavesAFoldTheRebuildReproduces`
(`internal/engine/migrationrefold_db_test.go`) holds every embedded
migration to this: it upgrades a store one migration behind each one,
rebuilds it, and compares every fold table, and a fixture migration that
runs `UPDATE records` alone must fail it. The test sees only the rows its
seeded repository holds, so a migration aimed at a shape this binary no
longer writes, or at `trigger_failures` or `paged_cursors` (empty in the
seed), adds such rows to the seed first. Three landed migrations predate the
rule: `0003_orphaned_at`, `0004_property_offers_source` and
`0006_ambiguous_at` each add a derived column empty, a row written before
them keeps it empty until a recompute or the source's next write sets it,
and a rebuild derives it for every row. The test exempts those three columns
for a store older than the migration that added each, and nothing else.

## Backups

**The archive is the backup, and the credential key is kept apart from it.**
Each repository's archive holds its history, every blob its records hold,
its sealed values and its spool, and its manifest carries the wrapped DEK
([the archive](#the-archive)). Nothing in the database is needed to bring a
repository back: a server whose database does not hold a repository restores
it from the archive at boot. An archive and the key that opens its sealed
values are a complete backup as of its mark: a write is in it once a pass
after its commit has finished, about ten seconds later with the store
answering.

**Keep the archive off the server's disk.** The default,
`<SUBSTRATE_DATA_ROOT>/archive`, is on the server's own disk and shares its
blobs' files. Point `SUBSTRATE_ARCHIVE` at another disk or a bucket, or copy
the directory elsewhere. A copy taken while passes run can catch a pass
between its steps and hold a manifest whose pieces or blobs it read before
they were written; a copy of a stopped server's archive, whose close ran one
last pass, is whole. So a copy is a backup once
[`repository verify`](#operator-recovery) passes on it: restore it into a
scratch server with an empty database, then verify with
`SUBSTRATE_CREDENTIAL_KEY` set, so every sealed value is opened. A copy that
fails is retaken. A cron running this is enough for the default directory:

```
rsync -a --delete "$SUBSTRATE_DATA_ROOT"/archive/ backup-host:/srv/substrate-backup/archive/
```

**A restored copy runs with push off.** It holds the original's device
records and signs for them, so its pushes would reach the owner's phone:
start every copy, dry run and staging server with `SUBSTRATE_PUSH=false`
([push to a closed device](#push-to-a-closed-device)).

**The repository migrations ride with the archive.** Each manifest names
the [repository migrations](#upgrading-the-binary) the repository had run,
and a restore records them, so it runs none of them again. One written
before the manifest named them restores as it always did, every migration
running once more.

**The webhook spool rides with the archive.** `spool/` holds the webhook
requests the door answered `202` and the drain has not recorded in the
changelog yet, each sealed under the repository's DEK
([decision 0167](decisions/0167-the-webhook-door-answers-after-a-sealed-spool-write.md)).
A pass copies every request answered before its snapshot, and the restored
server's first trigger dispatcher pass drains them. A file whose request the
restored changelog already holds is deleted and delivers nothing twice. A
request answered after the last pass is in the data root alone until the
next one.

**A restore from before a publish takes the publish away.** The package is
back in `~`, its releases are gone, and the server stops serving its
document, while the domain's record still names it. A release served once
must never come back under the same version with other bytes, so a person
who publishes again starts above every version released before
([publishing](publishing.md#afterwards)).

**An owner downloads the archive from a running server.**
`GET /api/v1/export` streams the repository's archive as one tar, as of one
committed point
([decision 0278](decisions/0278-the-export-is-the-archive-as-one-file-and-the-snapshot-is-gone.md));
[`substratectl export`](substratectl.md#exporting) is the client, and the
bearer token is the whole credential. The tar holds one archive of its own,
under an id minted at the export and so newer than the one the server
writes: `repositories/<id>/<archive>/` with `blobs/`, `sealed/`, `spool/`
and the pieces under `changelog/<dialect>/`, and the manifest last, under
`repositories/<id>/manifests/<archive>/`, whose `head` is the point.
Extracted into a store, it is the newest archive there, so a boot with no
rows for the repository restores from it; one beside a database that holds
the repository stops that repository's passes until the operator resolves
it ([the archive's contract](#the-archives-contract)). An export cut short
has no manifest, and nothing restores it. The
server pins the point with one repeatable-read snapshot of the database and
streams the history afterwards, so writes go on during the download and the
tar still holds one committed state. A blob's bytes are held against
collection from before the snapshot until the stream ends, so every blob the
point holds is there to stream, and the orphan sweep deletes what it held
back on a later pass. The tar carries no host key:
the manifest keeps the DEK wrapped under this server's
`SUBSTRATE_CREDENTIAL_KEY`, so a same-key restore boots with nothing else,
and a restore under any other key brings every record back without the
secrets
([restore without the credential key](#restore-without-the-credential-key)).
One export streams per repository at a time and a second request answers
`409 conflict`; a response the server could not finish is aborted rather
than closed as a tar that looks complete.

```
tar -x -C "$SUBSTRATE_DATA_ROOT"/archive -f ada.example.com-1234.tar   # on a stopped server with the same key, then boot
```

On the compose deployment the data root is the `substrate-data` volume
mounted at `/var/lib/substrate`, and the archive is under it unless the
environment moves it, so copy it out of the container, or point
`SUBSTRATE_ARCHIVE` at a host directory the backup already covers:

```
docker compose cp substrate:/var/lib/substrate/archive ./substrate-backup
```

**Keep `SUBSTRATE_CREDENTIAL_KEY` somewhere the copy is not.** Every
manifest carries the repository's data-encryption key wrapped under it, and
every sealed value is ciphertext under that DEK. The archive without the key
is every record and every attachment in the clear and no secret; the key
beside the archive is every secret too. Of the people, the archive holds
the name, the sealed password and the sealed second factor of everyone in
each repository, which are useless without the key. On compose the key is the
`substrate-keys` volume (`/keys/credential.key`) unless the environment sets
one. The key is the operator's to keep, and it is the one thing that keeps
the secrets: nothing else wraps the DEK, so a copy restored without it comes
back without them
([restore without the credential key](#restore-without-the-credential-key)).

**A database dump is optional beside the archive.** The tables hold nothing
the archive lacks but the runtime state named below and the writes since the
last pass. A dump with the archive is the fastest way back to a known state,
and a boot over a dump older than the archive takes the archive's lines past
the dump's head; a fresh database and the archive are enough too. A dump
reads the whole database, so skip it when the upgrade's downtime matters more
than the restore's; restoring a long history from the archive takes longer
than restoring a dump. With `SUBSTRATE_ARCHIVE=off` there is no archive, and
the backup is Postgres's own, a dump or a continuous copy of its WAL, taken with
the data root's `repositories/`, where the blob bytes are and nowhere else.

**Before starting the server**, check the recovery point against a separately
protected record of revocations, factor changes, access changes, disconnections
and deletions. If access may have changed, follow
[quarantine after a restore](#quarantine-after-a-restore) first. The server
can run scheduled work even with its listener closed to clients.

**Restore.** Stop the server. Put each repository's archive,
`repositories/<id>/` whole, into the archive the server reads (an export
extracts straight into a directory archive), set the same
`SUBSTRATE_CREDENTIAL_KEY`, and boot over a database that does not hold
those repositories: the boot restores every repository the archive holds and
the database does not, and copies its blobs and spool into the data root
([what happens at boot](#what-happens-at-boot)). A repository whose name
another repository in the database holds is refused. The people in a
repository come back with it, each with the password and second factor the
archive's last pass found. Tokens it carried can authenticate again
when they meet the [current policy](#requiring-a-second-factor)
([decision 0274](decisions/0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md)).
A person the database already held keeps the sign-in it has; a person in
several of the repositories one start restores takes the copy changed last;
a person whose sign-in name another person here holds is left out, and the
boot logs it. An archive written before the archive carried sign-ins still
holds the sign-in record of a release before identities, and the boot makes
the person from it, as for a repository upgraded in place. A repository can
come back with somebody missing only where its copy does not carry them: an
export (it carries only the person who took it), a restore without its
secrets, or a person left out. For
each person missing, `user reset <repository> --identity <name>` gives them back
under the identity the repository's actor for them names, with a password
you choose and a new second factor; `repository list` shows who signs in to
each. Then verify each repository with the key in the environment, so every
sealed value is opened:

```
rsync -a ./substrate-backup/archive/ "$SUBSTRATE_DATA_ROOT"/archive/
SUBSTRATE_DATA_ROOT=… SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… substrate   # restores at boot
DATABASE_URL=… substratectl repository list
SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository verify ada.example.com     # once per repository
SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl user reset ada.example.com          # a repository nobody signs in to yet
```

**Before restoring a dump into a new cluster**, create the roles that
receive the table grants. `pg_dump` omits cluster roles. If the roles
are missing during restore, the grants fail and the server cannot use
the tables. Boot skips migrations the dump already records as complete.

As a cluster administrator, create any missing roles before running
`pg_restore` or loading a plain SQL dump. Include the source table owner
if it differs from the two roles below. PostgreSQL must be able to
assign each table to the role named in the dump.

```sql
CREATE ROLE substrate_app NOLOGIN;
CREATE ROLE substrate_maint NOLOGIN BYPASSRLS;
```

Restore ownership and grants with the tables. Omit both `--no-owner` and
`--no-acl` so that `substrate_maint` owns the privileged functions and
the roles receive their grants. Make sure the server's database
user can `SET ROLE` to both roles. Keep `substrate_app` subject to row
level security.

**After restoring a dump, rotate the history generation.**
A change cursor is a seq under the
repository's history generation
([the changelog](changelog.md#watching)), and the restore has to change that
generation whenever the history clients saved cursors against is not the one
that comes back. A restore from the archive does it by itself: creating the
row from the manifest mints a new generation. A database dump does not: the
row comes back with the generation the dump held, whether or not the
archive's later lines are imported into it. So after any restore that starts
from a dump, boot once so the boot check lands (an archive ahead of the dump
is imported into the table), stop the server, and rotate each repository:

```
DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository rotate-generation ada.example.com
```

Every client then re-lists once at its next resume instead of continuing past
writes the restored history never had. A restart and `repository rebuild`
change nothing here.

**An import that dies is resumed, not served.** The next boot check finishes
it and logs `substrate: finishing an interrupted import or conversion`, and
so does `repository rebuild`, which opens the engine the same way. Until one
of them runs, an open of the repository refuses with `the import of the
repository's history has not completed`, and `repository verify` reports the
unfinished import as a finding.

A restore of a long history takes minutes. The boot check logs `substrate:
boot check started`, each import logs `substrate: importing a repository's
history` before its lines, and the server logs `still booting` every 10 s
until its listener is up. A SIGTERM or SIGINT during the boot ends it with
`action=interrupted`, the repository it stopped on and the signal, so the
next boot's resumed import has its cause in the log above it.

A boot that sets a repository aside names why: a bad `sum`, a piece that
is not the run its name says, an archive that cannot be read, or a DEK this
host's `SUBSTRATE_CREDENTIAL_KEY` does not open (below). Move
`repositories/<id>/` out of the archive, or restore it from an older copy,
and restart
([a repository set aside at start-up](#a-repository-set-aside-at-start-up)).

### Quarantine after a restore

Use `substratectl user quarantine --all` on an isolated recovery copy when
you cannot establish that the saved sign-ins and tokens are still current.
A normal restore keeps both. **This command invalidates access across the
entire database**, including accounts already there. Never point it at a
shared database holding accounts you intend to keep active.

1. Keep the server stopped. Block ingress and outbound connections to
   providers, relays and webhook destinations. Set `SUBSTRATE_PUSH=false`.
   Work on copies of the database, data root and archive. Check backup
   encryption, access and retention separately and keep the credential key
   apart from the backup.
2. Compare repository ids with the independent record. Exclude deleted
   repositories from **every** restore source, including the archive a
   later start will read. If a dump contains one, keep the copy isolated
   until you can reconcile it or restore only approved repositories into
   a fresh database. Check each identity's memberships and roles across
   all its repositories before giving that person access.
3. Set `DATABASE_URL`, `SUBSTRATE_DATA_ROOT`, `SUBSTRATE_ARCHIVE` and
   `SUBSTRATE_CREDENTIAL_KEY` for the recovery copy. Run the following with
   the server still stopped. The first command runs the writer's boot check
   and can restore the staged archives directly. It starts no dispatcher.

   ```sh
   substratectl user quarantine --all
   substratectl repository list
   substratectl repository verify ada.example.com
   ```

   Check the counts and inventory and verify every repository. For a dump
   also run `repository rotate-generation` per repository. The quarantine
   commits once per repository and once per identity. **On error, stay
   offline**, fix the cause and repeat it before issuing any new factors.
   An unreadable archive listing, a deferred restore or a repository set
   aside needs attention. Repeat after importing another copy. A new run
   also invalidates any intervening resets and tokens.
4. Verify each person independently of the backup. Run
   `substratectl user reset ada.example.com` for each approved sign-in
   and deliver the new password and TOTP enrollment out of band. Other
   identities stay reserved and inaccessible. Reissue personal tokens
   and approve apps again as needed.
5. **Connected services need separate review.** Quarantine leaves provider
   accounts, OAuth grants, API keys, MCP connections, scheduled work and
   queued webhooks in the copy. A restored account can say `connected`
   after it was disconnected elsewhere. Let pending OAuth flows in a dump
   expire before reopening callbacks. Revoke old grants and rotate keys
   at the services, check pending work and webhook secrets, and authorize
   approved connections afresh. If that cannot be established, keep the
   copy isolated or [restore without the credential key](#restore-without-the-credential-key)
   and quarantine that restore too. Starting the server can dispatch work.
   Allow traffic only after reconciling access and destinations.

The command replaces both factors with random values it discards. It ends
all live Substrate tokens, including app grants and tokens of people absent
from an export, through the changelog. A rebuild or a later `user reset`
keeps those tokens revoked. Older backups and exports remain unchanged.
Keep the independent record outside the restore and take a new backup after
recovery.

**Recovery drill.** Use disposable repositories, test identities and a mock
provider. Take a backup, then revoke a token, change a password, disconnect
the provider and delete a second repository. Record those changes separately.
Restore from the backup using the steps above. Confirm the deleted repository
is absent by id and the mock receives no work. After an isolated restart,
check that the old token and old password with a fresh code from the old
enrollment both fail. Verify that only the reset person can sign in with
new factors and their new token works. Repeat the old-token check after a
rebuild. A failed check keeps the copy offline.

### Restore without the credential key

Moving a repository to another host means bringing `SUBSTRATE_CREDENTIAL_KEY`
with it. The key wraps the repository's DEK and nothing else does
([decision 0264](decisions/0264-a-repositorys-secrets-travel-with-its-host-key-or-are-left-behind-by-the-operators-choice.md)),
so it is what keeps the secrets, the sealed store: every account's OAuth
token, every secret-typed property such as an LLM provider's API key. It
wraps each person's own key too, so it keeps the password hash and TOTP seed
the manifest carries for each person. With the same key set, the copied
archive (an export extracted into the archive is one) restores with all of
them, as above.

An archive brought to a host whose key is another one is set aside at
boot, and so is a 0.x directory; a take of the archive
(`archive resolve --take-archive`) is refused. The log line or the refusal
names the repository's name and id, the id of the key the copy was written
under and the id of the key this host holds. Set the key it names and
restart, which keeps the secrets. Where that key is lost, accept the loss
instead: list the repository, by its name or its id, in
`SUBSTRATE_IMPORT_WITHOUT_SECRETS` (comma-separated for several) and restart.

```
SUBSTRATE_IMPORT_WITHOUT_SECRETS=ada.example.com SUBSTRATE_DATA_ROOT=… SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… substrate   # restores at boot, without the secrets
```

The restore mints the repository a new DEK under this host's key and brings
every record and every line of history, the sealed values that do not open
under the new key included; the open that follows deletes the spooled
webhook requests nothing here opens. It leaves out each person whose sign-in
does not open under this host's key, and `substratectl user reset` gives
each one back. A directory from before repository ids
takes its id at the same boot, under the same listing.

**The rule.** After the restore, no read, listing or use of a secret-typed
property returns or acts on a reference whose sealed value the store does
not hold, wherever in the record the reference sits: it reads as unset, whatever state its package is in then or later
(admitted, parked, uninstalled with its records left, installed again) and
however its type is spelled (`secret`, a property type based on it, the
OAuth facility's `tokenRef`), and the owner is shown what to put back. It
holds by order, without asking any declaration: a sealed value that does not
open names its ref and the record holding it in the clear, so it is itself
the record of its loss, and nothing removes it but the write that clears its
ref. The restore keeps each one and marks the repository's row as it creates
it; the repository's next open takes each one's ref out of the record that
holds it, in whatever property holds it and at any depth (in an object or a
list, leaving the rest of what they hold), raises an alert naming the record
and the property (the console's list of what to put back), removes the
value in the same transaction, and lifts the mark once every one is cleared.
A value whose ref its record does not hold anywhere stays, and so does the
mark, until the GC's sweep takes the value no record holds. The archive's next pass
then leaves the value out of its manifest, because the table no longer
holds it. Putting a value back resolves its alert. A boot or an open cut
short anywhere is finished by the next one, since what is left is found
again. A value that opens under the key is never touched, so a retry under
the key the copy was written under keeps every secret, and the same archive
restored again into another database, under the same listing, goes on where
the first left off. Once the mark is lifted, a sealed value that does not
open is damage, not a loss to accept. The owner puts each one back:

- **The sign-in.** Each person whose sign-in does not open under this
  host's key is left out, so they do not sign in until the operator runs
  `substratectl user reset <repository>` (with `--identity <name>` to pick
  one of several) ([operator recovery](#operator-recovery)), which needs
  this host's key and the database, runs beside the server, and sets a new
  password and TOTP enrollment to hand to the person. A token minted before
  the move travels with the records. It can work again after reset
  unless the server [requires a second factor](#requiring-a-second-factor).
- **Each connected account.** An account whose OAuth token stayed behind
  reads `tokenStatus: erroring`, its `tokenError` saying the sign-in did not
  move with the repository, and the console shows it with its reconnect
  button. The owner reconnects each one.
- **Each API key.** An LLM provider's `apiKey`, and every other secret-typed
  property, reads unset. The owner enters each one again.

In order, as the operator types it:

```
SUBSTRATE_IMPORT_WITHOUT_SECRETS=ada.example.com SUBSTRATE_DATA_ROOT=… SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… substrate   # 1. start: it restores
SUBSTRATE_DATA_ROOT=… SUBSTRATE_CREDENTIAL_KEY=… substratectl --dsn "$DATABASE_URL" user reset ada.example.com   # 2. beside it: a new password and second factor for the owner
# 3. the listing may go at the next start
```

The owner then signs in with what step 3 printed, and puts back what the
console's alerts name: each account reconnected, each key entered again.

The host must hold a credential key of its own. A host with none refuses a
listed repository before it restores anything, naming
`SUBSTRATE_CREDENTIAL_KEY`: the new DEK would be stored unsealed.
`substrated` does not boot without a key, so this is the engine's own guard
for whatever else opens it.

A listed repository this host's key does open restores with its secrets, as
if it were not listed. The variable reaches only a copy being restored: a
repository the database already holds, whose DEK this host's key does not
open, still refuses the boot ([configuration](#configuration)). So moving
without the key means bringing the archive without the database: restore it
into an empty database, never a dump of the old one.

**What comes back, and what does not.** Trigger state is in the history:
every cursor advance, schedule fire, parked failure and paged-drain page is a
`delivery` changelog entry
([decision 0064](decisions/0064-trigger-bookkeeping-is-a-delivery-ledger-folded-from-the-changelog.md)),
and past a week one `ledger` entry holding where the trigger stood stands
for them ([decision
0320](decisions/0320-a-triggers-own-history-is-bookkeeping-and-keeps-seven-days.md)),
folded back into the trigger tables on restore with the rest of the changelog,
and so is every webhook request the door answered `202` to whose fire had not
settled: the server's first trigger dispatcher pass over the restored
repository runs each one under its original fire id, with the body read back
from the blob store
([decision 0068](decisions/0068-an-accepted-webhook-is-a-pending-entry-in-the-delivery-ledger.md)).
A request answered and not yet recorded is a file under `spool/`, which the
same pass drains into the changelog first
([decision 0167](decisions/0167-the-webhook-door-answers-after-a-sealed-spool-write.md)).
A record trigger comes back at the last delivery it acknowledged, or at its
last edit if that is later, and the next pass re-reads the rows after it,
which matched nothing under the source that scanned them, so nothing is
delivered twice and nothing an older source skipped is delivered late; a schedule trigger comes back at the occurrence it last fired
and fires the newest one it missed, or, where its `missed` is `all`, each
one it missed, oldest first, at most ten per pass; a parked
failure keeps the id `…/parked` listed, so a saved retry still names it, and
a parked drain resumes from its last committed page, unless the archive or
the directory was written by a release before record ids sorted in byte
order: its history
carries no mark of the order its drains' continuations are in, so every drain
holding one starts over from its first page at the repository's first open
(repository migration 7). A restore keeps every other continuation: a drain
over an outside service resumes from the page it reached, and one that held
the server's own list cursor, which the restore's new generation refuses,
parks once at its next run, its saved position dropped, and a retry runs it
from its first page ([the SDK](functions.md#the-sdk)). That retry is the one
step a restore asks of a person that it did not before, and only for a drain
that was half way through listing the repository's records. A paged drain that stopped
between pages without parking (a crash, or a shutdown mid-drain) starts over
from its first page: a middle page's entry names the cursor by its SHA-256 and
leaves the bytes in the database, and only a park carries them into the
history
([decision 0141](decisions/0141-a-paged-drain-names-its-cursor-by-hash-and-a-park-carries-it-whole.md)).
On an import of a newer
archive over an older database dump the entries fold over the dump's rows,
so the triggers land where the archive says, not where the dump did.

Runtime state is not in the archive: embedding vectors (queued again,
below), OAuth flows in flight, a record trigger's scan position past rows
that matched nothing, [when each token was last
used](auth.md#when-a-token-was-last-used), and the `Idempotency-Key` rows, so
a retry carrying a key from before the restore runs its operation again. A consent flow in flight is started again: it is a nonce
and a PKCE verifier with an expiry, and the callback fails once, so the user
starts the flow over. A user's tokens are records, so they come back.
Change cursors that clients saved (the console's tail, `substratectl watch
--from`, a provider's bookmark) are refused once after an import: the row
comes back with a new history generation, and a resume under the old one
answers `410 compacted` naming the head to re-list from ([the
changelog](changelog.md#frames-and-the-horizon)). A dump keeps the row's
generation, which is what `repository rotate-generation` above is for. A
restart and a rebuild keep it too, and neither costs a client its cursor. The
alternatives beside a property (`marks.<property>.alternatives`) are not in
the archive either, and need not be: the import derives them again from the
records it folded, values, source records and stamps alike
([reading provenance](projection.md#where-a-value-came-from-the-marks)).

**The import queues the embeddable properties and the drain buys the vectors
again.** In the transaction that completes it, the import compares the vectors
the database already holds with the records it folded: a vector for a record
or a value that is gone is deleted, a vector
bought by the current provider and model for unchanged text is kept,
and every property without a current vector is queued (the boot logs `import
queued the repository's embeddable properties` with the count). Into an empty
database that is every property; a newer archive restored over an older
database dump queues only what changed, so it does not re-buy the repository.
The drain loop then buys the vectors a batch at a time once the repository's
`llm/provider` row resolves; with no such row the queue rows wait for one. A
`semantic` search says which of the two it is answering from, refused or
partial ([search](api.md#search)). The new vectors come from new provider
calls, so a ranking may differ from before the copy. `reembed` is not part of
a restore; it is for a row re-pointed at another model.

**Encrypt the copy.** The changelog and the blobs are plaintext in the
archive, on the backup host and in the dump alike. The substrate does not
encrypt the storage under it; do that yourself, or use a bucket that does.

### Restore under another name

A repository's own kinds live in its local namespace, `~`
([decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)),
so no record of its own spells its name: the name is in its archive's
manifest, beside the id the data key and the sealed store are bound to, and
in the two records whose job is to record it, the repository's own and its
first person's actor record. `substratectl archive import <id> <archive>
--name <name>` restores a repository under another name than its manifest
gives, and every record, reference, declaration and token scope reads as it
did. The id does not change. At its first open the two records take the new
name, the old name's domain verification is cleared, and a title a template
rendered from the old name is rendered again. Its own hands are
`bundle:~:<package>` and the like, so their actor records keep their ids,
and the new archive's manifest carries the new name.

**The people come with it under their own names.** A sign-in names a person,
whose sign-in name is their identity's and not the repository's
([decision 0274](decisions/0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md)),
so each person the manifest carries is restored under the name they signed
in with, signs in with it and the same password, and picks the repository by
its new name. A person whose sign-in name another person on this server
already holds, or whose sealed sign-in this host's key does not open, is left
out, and the log says so; `substratectl user reset <repository id> --identity
<another name>` gives them back. Until then every token that acts for them,
an app's they approved included, is refused at the check that its person may
open the repository. A webhook address the server gave out names the
repository's id and keeps working. One that names the old name reaches
whichever repository holds that name now, which is why the archive was set
aside: never this one.

It is the way in for an archive a server
[set aside](#a-repository-set-aside-at-start-up) at the `restore` stage
because another repository there holds its name: the warning the start logs
names the command with both ids. Extract the export into the archive the
server reads, start the server (it serves the others and sets this one
aside), stop it, import, and start it again:

```
tar -x -C "${SUBSTRATE_ARCHIVE:-$SUBSTRATE_DATA_ROOT/archive}" -f ada.example.com-1234.tar
substratectl --dsn "$DATABASE_URL" archive import rnd-0vrkvsgbs6bnz2sjy4196kccck <archive> --name bo.example.com
```

The archive's id is the directory under `repositories/<id>/` in the tar. The
import refuses what a restore refuses, under the new name: a name a
repository cannot take, a database that holds that name or this repository's
id, an archive that does not read, a data key this host's key does not open
unless `SUBSTRATE_IMPORT_WITHOUT_SECRETS` lists the new name or the id (not
the old name, which is another repository's here;
[restore without the credential key](#restore-without-the-credential-key)).
It also refuses a name another set-aside repository claims, as a
registration does, and an archive a release before the local namespace
wrote, whose history spells the old name in its lines: import that one under
its own name where the name is free, and the archive the server writes next
under another. Like every command that opens as the writer, it refuses beside
a running server.

### A rotated or deleted secret stays in older backups

Rotating or deleting a secret does not remove it from a backup or an export
taken while it was current, so a credential that leaked must be
revoked at the provider that issued it as well as rotated here. A new value
written to a secret-typed property, a cleared one, a password or TOTP change,
a [purge](#what-happens-at-boot) and the OAuth teardown of a deleted
connected account each delete the old row from the `sealed` table, the
archive's next pass deletes its copy, and no other copy changes. The ciphertext can stay in
Postgres's dead tuples and WAL, on the primary and on any replica, until
Postgres reclaims them (`VACUUM` or page pruning for a tuple, recycling for
a WAL segment), which the substrate does not control. It stays in any copy
of Postgres's WAL, and in every database dump and copy of the archive taken
while it was current (an `rsync` mirror keeps it until its next run). Each of those
still opens under the repository's DEK, which a rotation does not change.
Restoring one of the archive's copies brings the old value back as the
property's current value: an `llm/provider` row restored from a week-old copy
holds the leaked `apiKey` again, and every agent that names the row uses it.
Only the OAuth teardown reaches the provider: it asks the provider to revoke
the account's tokens, best effort, where the provider's bundle declares a
revocation endpoint.

A deleted repository is the same. Deleting it deletes the archive the
server writes, manifest first and before the rows, and with
`SUBSTRATE_ARCHIVE=off` the copy under `<data root>/archive` if one is
there. Every other copy keeps it: a bucket the server no longer writes, a
copy of the archive, a database dump. A server booted with such a copy as its
archive restores the repository, because a repository the archive holds
and the database does not is a restore.

## Operator recovery

These are the [operator hat](substratectl.md#two-hats): no token, `--dsn` (or
`DATABASE_URL`), and a refusal before touching anything without it (except
`archive verify`, which reads `SUBSTRATE_ARCHIVE` directly without Postgres).
The
commands that open the engine also read `SUBSTRATE_DATA_ROOT`, and the
`SUBSTRATE_ARCHIVE` settings the server runs with, so they read the archive
the server writes; none of them runs an archive pass.

**Beside a live server.** `database reclaim` without `--apply`,
`repository list` and `repository inspect` read the tables
directly; `archive verify` reads `SUBSTRATE_ARCHIVE` directly without connecting
to Postgres (it needs no `DATABASE_URL`, and needs `SUBSTRATE_DATA_ROOT` only
when `SUBSTRATE_ARCHIVE` is unset); `repository verify`, `repository history`, `repository reembed`
and `user reset` open the engine read-only, so they apply no migration, run
no boot check and append nothing: `verify` reports what it finds instead of
repairing it, `reembed` writes queue rows, which are not changelog entries,
and `user reset` writes a person's sign-in, which no repository holds.

**With the server stopped.** `database reclaim --apply` takes the writer
locks without opening a repository. `repository apply-retention`,
`repository rebuild`, `repository compact`, `repository reindex` and
`repository rotate-generation`, as well as
[`user quarantine --all`](#quarantine-after-a-restore), open the
repository as its writer, and a running server holds its
[writer lease](#one-writer-per-repository-and-a-second-is-refused): the
command refuses, naming the lease, until the server is stopped. Opening as
the writer runs the boot check, so they also finish an interrupted import
and restore what the archive holds and the database does not. A reset that
must write the repository a person's actor, because its history names none,
refuses beside a running server too.

```
DATABASE_URL=… substratectl repository list
DATABASE_URL=… substratectl repository inspect ada.example.com
SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository verify ada.example.com
SUBSTRATE_CREDENTIAL_KEY=… SUBSTRATE_ARCHIVE=… substratectl archive verify rnd-0vrkvsgbs6bnz2sjy4196kccck
DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository rebuild ada.example.com
DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository compact ada.example.com
SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository history ada.example.com
DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository reindex ada.example.com --observed
DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository rotate-generation ada.example.com
SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl user reset ada.example.com
```

Commands that name a repository in Postgres take its name, as above,
or its id (`repository list` prints both). `archive verify` does not connect to
Postgres, so it takes the repository id alone.

**On the compose deployment, run them inside the container.** The image
carries `substratectl` beside the server, because `compose.yaml`
publishes no Postgres port and the DSN resolves nowhere else. The container
holds `DATABASE_URL` and `SUBSTRATE_DATA_ROOT` in its environment, so
neither is repeated on the command line. It holds `SUBSTRATE_CREDENTIAL_KEY`
only when the environment compose reads sets it: a key the entrypoint minted
into `/keys/credential.key` reaches the server process alone, and a bare
`repository verify` then passes without opening a sealed value. A command
that should open them reads the file when the variable is empty:

```
docker compose exec substrate substratectl repository list
docker compose exec substrate sh -ec '
  SUBSTRATE_CREDENTIAL_KEY="${SUBSTRATE_CREDENTIAL_KEY:-$(cat /keys/credential.key)}"
  export SUBSTRATE_CREDENTIAL_KEY
  substratectl repository history ada.example.com
  exec substratectl repository verify ada.example.com
'
docker compose exec substrate substratectl user reset ada.example.com
```

Publishing the Postgres port to reach the same commands from the host is a
worse trade: it exposes the database to everything that can reach the host, and
the exec path needs nothing open at all.

- **`repository list`** reads the control-plane tables: one row per
  repository, with its name, its id, the names of the people who sign in to
  it (`SIGN-INS`, empty where nobody does yet), when it was created and its
  archive's mark (`ARCHIVED`: the seq the archive holds every line up to and
  how long ago the pass that wrote it ran, `never` before the first pass or
  with the archive off). `-o json` carries the people as `identities` and the
  mark as `archivedSeq`, `archivedAt` and `archiveStore`.
- **`repository inspect <repository>`** reports the authority, the
  repository's id, when it was created, the id of the key its DEK is wrapped
  under, the changelog's head in the table, the archive's mark as last
  published, from the database's record and not read from the store (how far
  it is behind the head, how many blobs it lacks because the server lost
  their bytes, how long ago it was written and to which store), live and
  tombstoned record counts, and the declaration versions per package. It is
  the first thing to run when something looks wrong.
- **`repository verify <repository>`** walks the `changelog` table from seq 1
  to the head in short auto-commit pages without holding an open transaction,
  so concurrent index builds (`CREATE INDEX CONCURRENTLY`) and vacuuming do
  not block on it: every row must name a transaction that fits the rows around
  it and carry its stamped checksum, and every seq must hold a line, but where
  a compaction may have taken it. A compaction
  removes a line only below a [state entry](stored-format.md#state-entries)
  that stands for it, so a seq with no line at or below the highest line a
  state stands at is counted (`absent`, beside `compactedUpTo`) and is no
  finding, and one above it is a gap, as in a history never compacted. A
  state does not name the lines it replaced, so verify cannot tell a line a
  compaction took from one that went missing below it. With an archive it holds the archive, last
  to the table: its manifest's head may not be past the table's, and every
  line of the chain of pieces to it must carry the checksum the table stamped
  for its seq. An archive behind the table is not a finding, because it is
  copied after the commits. **Beside a server that is archiving**, a pass
  may publish a manifest and drop the one before while verify reads the
  store, so verify reads the archive's record again once it has read the
  store. Where a pass published since, what a publish explains (the store's
  newest manifest is not the one the record names, the published manifest
  or an object it selects is gone) is dropped, and verify reads the archive
  again, at most five times, until a reading is not
  overtaken. A later reading reads only what the earlier ones did not prove:
  no object name in an archive ever holds two contents, so a piece, a blob or
  a sealed value held whole once is not read again, and a piece's lines held
  to the table once stay held. What lies between one piece and the next is
  held to the table at every reading, read or not, so a line the table
  holds that no piece holds is found whichever pieces were skipped. A later
  reading still lists the store's manifests and the archive's blobs, reads
  the published manifest, lists every object under the archive to count the
  ones the database has no record of, and reads what passes wrote since:
  seconds for most archives, but those listings grow with the archive.
  Damage found in an object (a piece, a blob or a sealed value whose bytes
  are not the ones its name or its manifest says, a line that is not the
  table's) is a finding whatever the passes did, unless a pass has since
  replaced that object in the manifest the verify settled on. An archive a
  pass overtook under every reading is `NOT VERIFIED`, and beside a running
  server that is a finding: run verify again, and where a pass publishes
  faster than one such reading takes, run it with the server stopped. A manifest the record says
  is about to be published is the database's too, as a pass reads it. What
  it could not hold to the table it prints
  as `NOT VERIFIED` (`archiveUnverified` in `-o json`), and that is a
  finding for a store that cannot be read, a manifest gone from a store a
  pass published to, and history in an earlier changelog dialect than the
  table's; an archive no pass has published to yet, or one whose pieces a
  compaction rewrote lines of and the next pass has still to write again, is
  said and is no finding. Before the archive, it
  holds the side stores to the fold: every blob whose manifest says `stored`
  is read out of the blob store and hashed against its digest, every secret
  reference a live record holds (by the repository's own declarations, as a
  replay loads them, so the records of a package the loader parked are not
  walked) must have its sealed row, every sealed row must have its ref held
  by the record that owns it, live or tombstoned (one that is not is an
  orphan, counted and named by ref, and the next writable open or GC sweep
  erases it), and with `SUBSTRATE_CREDENTIAL_KEY` in the environment every
  sealed row is opened under the repository's key; without the key the
  report says nothing was opened. It reports the head `(seq, checksum)` or
  every finding by seq, piece, digest or ref, never repairs the repository it
  judges (and applies no migration: see
  [upgrading the binary](#upgrading-the-binary)), and exits nonzero on any
  finding. It also exits nonzero whenever the archive is `NOT VERIFIED`, with
  or without a finding, so a script may trust the exit code: `ok` in `-o json`
  speaks for the findings alone. Where there is no finding, run it again once
  an archive pass has published. With the archive off there is nothing to
  hold, and that alone does not fail it. `--recanonicalize` also recomputes
  every row's checksum from its stored columns, which reads and canonicalizes
  every payload the table holds and takes hours on a long history; only it
  finds a row edited in place with its checksum left alone. A verify runs no
  conversion, so it may meet a history the boot has not converted yet (an upgrade stopped before the
  conversion committed, or a repository the start set aside at it): that is
  a finding of its own, and each row is held to the frame its line was
  written in, so a whole row from before the conversion is no mismatch. On a long
  history it prints a progress line to stderr at most every thirty seconds.
  `-o json` prints the report: `repository`, `entries`, `head`, `headHash`,
  `archive`, `archiveHead`, `archivePieces`, `sealedRows`, `sealedOpened`,
  `sealedOrphans`, `secretRefs`, `blobs`, `blobBytes`, `recanonicalized`,
  `archiveUnverified`, `findings`, `truncated`, `ok` and `took`. It is safe beside a running
  server; a finding about a blob can be an upload the sweep just collected,
  so run it twice before believing one. Run it on every restored copy and
  before and after a Postgres major upgrade. It proves the history is
  undamaged, the archive agrees with the table and the side stores hold what
  the fold needs; it does not prove who wrote them
  ([the checksum](changelog.md#the-checksum-and-the-archive)).
- **`archive verify <repository id> [archive id]`** verifies the archive in
  `SUBSTRATE_ARCHIVE` directly without connecting to Postgres (needs no
  `DATABASE_URL`, and needs `SUBSTRATE_DATA_ROOT` only when
  `SUBSTRATE_ARCHIVE` is unset): it picks the newest restorable archive or the
  named one, checks the manifest, every sealed object (and opens each under
  `SUBSTRATE_CREDENTIAL_KEY` when set), every spooled request, every blob
  object against its digest, and every piece and line checksum in its chain
  up to `headSum`. Safe to run offline against an archive store or beside a
  running server, and exits nonzero on any finding. (`-o json` prints the
  report.)
- **`repository rebuild <repository>`** replays the `changelog` table into a
  fresh fold, in one transaction, under that repository's own lock. That
  lock is the changelog's, so every write to the repository waits for the
  whole rebuild: as measured on a test machine, not as a promise, about 85 s
  for every 100,000 lines of history, of which about 18% is planning each
  statement against the tables as they stand. It
  reproduces the fold bit for bit and appends nothing, so it is safe to run on
  a healthy repository, and it is the proof that the history alone reproduces
  the records. The search index (`fts`)
  is reproduced too, with one limit: the replay indexes every row under the
  kind declarations in force at the end, and a kind edit that changes what
  its records index re-indexes the kind's rows in the same apply, so the two
  agree from that apply on. Rows indexed before this re-indexing existed,
  under a declaration that has since changed, keep the old bands until a
  rebuild or the next such edit of their kind; a search over them can return
  a hit the rebuilt repository does not, or miss one it does. The records of
  a [quarantined](vocabulary.md#quarantine) package index under its stored
  declaration in the replay as they did live, except where that declaration
  no longer parses. It does not
  touch blobs or sealed values, which were never in the changelog. It replays the delivery ledger with the rest of the
  fold: each trigger's cursor lands at the last delivery it acknowledged, its
  parked failures and a parked drain's resume row come back, and the next pass
  re-reads the rows after the cursor, which deliver nothing. A drain that
  stopped between pages without parking keeps the cursor the database holds,
  because its last page entry names that cursor's SHA-256. OAuth flows in
  flight are left alone. On a long history it prints a progress line to
  stderr every thirty seconds, as `verify` does. Stop the server
  first: it opens the repository as its writer and refuses while the server
  holds the lease. Run it with the binary the server runs: it opens the
  repository the way the server does, so a newer `substratectl` stamps it
  with its own dialects and the older server then refuses the repository.
- **`repository compact <repository> [--up-to <seq>]`** replaces each
  record's entries up to the seq (the head when it is left out) with one
  [state entry](stored-format.md#state-entries), the record's whole state as
  of the newest entry it replaces, and a trigger's delivery entries with one
  ledger entry the same way. A record a package ships (a seeded view, model,
  unit, conversion, provider row or role, or a data record an installed
  package's install or upgrade created) is compacted too: its state keeps
  the hands of the entries it replaces, and an open or an upgrade writes such
  a record again only where those hands say no hand but the shipping ones
  ever wrote it, so the owner's edits and deletions stand ([decision
  0319](decisions/0319-the-hands-that-wrote-a-shipped-record-outlive-its-history.md)).
  A rebuild of the compacted history gives the
  records, versions and times a rebuild gave before, and the history is
  smaller: an entry left with no effect is removed and its seq is not used
  again. The values a record held before its state are not kept: the
  activity view reads them as unknown, and no rebuild brings a state from
  before the compaction back; an archive or a backup taken before it still
  holds them. The archive's next pass writes its pieces again from the lowest
  entry the compaction changed, and until it has, `verify` says the lines
  from there were not held to the table, which is no finding. It stops below the first
  row that does not verify: it reads nothing of that row but its seq,
  compacts only what lies below it, does not look above it, and prints the
  seq under `stopped`. Write the row back as for [a row that stops the
  archive pass](#the-archive), and the next compaction goes past it. It is
  one transaction over the whole history, under the lock every write waits
  for, so like a rebuild it holds the repository's writes for as long as it
  runs. Stop the server first. This overrides the retention of every kind.
  For a pass that respects the repository's policies, use
  [`repository apply-retention`](#reclaiming-disk-space).
- **`repository reindex <repository> --observed`** queues every record of
  every kind that binds the `observed` trait for the background pass that
  derives the [observed index](observations.md#the-observed-index) again:
  segments, rollup rows in every tier the metrics name, and latest rows,
  their point counts included. It changes no record and appends nothing to
  the changelog, and it is the repair for an index a fault left behind its
  records, short of a rebuild. It prints the kinds and the records it
  queued. The server re-derives them at its next start and logs the
  progress lines of a reshaped kind's indexes; until the pass ends, an
  aggregate read over those kinds answers `503` with `Retry-After`. Stop the
  server first, as for `rebuild`.
- **`repository reindex <repository> --references`** is the same for the index
  of which record points at which, and queues every record of every kind that
  declares a reference. It is the repair when a filter such as
  `{"sender": {"eq": "<record>"}}` leaves out old records that hold exactly
  that value. Until the pass ends, a filter on a property of a queued kind
  reads the records themselves, slower and complete, and a `referencing`
  filter leaves out the records the pass has not reached. Name the kinds the
  fault touched with `--kind`, once for each kind, package or publisher
  (`--kind providers.substrate.reamde.dev/slack`). It works for both indexes.
  The pass does the kinds of the server itself first: while
  `substrate.reamde.dev/llm/message` is queued, the end of every agent run
  reads all chat messages, and every other write waits for it. Like every
  command that writes with the server stopped, it is the first start of its
  release on the repository, so take the copy that the release asks for first.
- **`user reset <name>`** is the answer to a person who has lost both
  factors. `<name>` is the name they sign in with. It seals a fresh password
  hash and seed on their identity and prints a fresh TOTP enrollment. The data
  and the token records are untouched. When the server
  [requires a second factor](#requiring-a-second-factor), it refuses all
  tokens from before the reset. There is no
  self-serve recovery, deliberately. It writes no repository, so the server
  keeps running and takes the new factors at once. Named by a repository
  (its id where its name is a person's too) whose person actor names a
  person this server does not hold, one a restore left out or an export did
  not carry, it gives that person back under the identity the actor names,
  with the name the actor carries or `--identity`, which also picks one
  of several. A repository whose
  restored history took its person out (their actor disabled or deleted)
  gets a new person with an actor of their own, which is a write into the
  repository: the reset asks for the server to be stopped, and is run again
  then.

`user reset` refuses on a deployment whose `SUBSTRATE_CREDENTIAL_KEY` the
container was not created with, because it writes sealed material. Set the key
in the environment compose reads, then `docker compose up -d`, which recreates
the container around the new value. Not `docker compose restart`: that restarts
the process the container already has, with the environment it was created
with, so the command goes on refusing and nothing says why.

**A lost second factor is an operator's job, and only an operator's.**
An enrolled person needs the current TOTP code to change credentials.
No route resets a lost credential. So `user reset`, run on the box or through
`docker compose exec`, is the whole of the escape from a lockout in v1. A
deployment nobody can exec into is a deployment where a lost authenticator is
permanent.

Two rules keep operator commands honest, and they explain the output: the CLI
opens the engine with an empty registry, so an operator command can never
overwrite a repository's stored vocabulary with the declarations compiled into
the CLI's own build; and its reads assume the `substrate_app` role, because
row level security does
not bind a superuser and an operator DSN usually is one — without that,
`inspect` would count every repository's rows and report them as one user's.

## Running the push relay

The push relay is how a substrate server reaches a published app on a closed
phone. Only the app's publisher can sign an Apple push for its app, so the
publisher runs one relay, and every server sends its pushes through it.
Somebody running a substrate server runs nothing here. What it accepts and
why is [decision 0335](decisions/0335-a-publishers-push-relay-seals-each-installs-address-to-one-sign-ins-key-and-builds-every-push-from-an-event-a-thread-a-count-and-an-opaque-id.md);
the design is the push plan, `docs/plans/push.md`.

It is `substrate-push-relay`, in its own image,
`ghcr.io/geoah/substrate-push-relay`: no server, no CLI, no console, no
Python. It keeps nothing on disk and has no database. In memory it holds one
Apple provider token per environment, the limits' buckets, the replay window
and its connections to Apple. Run one replica: the replay window is per
process, so a request captured and replayed to a second replica within ten
minutes is sent again. A relay nothing calls answers only its health checks,
so it may run before any server or app uses it.

### What it needs

| Variable | Holds | Example |
| --- | --- | --- |
| `SUBSTRATE_PUSH_RELAY_APNS_TEAM_ID` | the team id the Apple keys belong to | |
| `SUBSTRATE_PUSH_RELAY_APNS_PRODUCTION_KEY_FILE`, `SUBSTRATE_PUSH_RELAY_APNS_PRODUCTION_KEY_ID` | Apple's token-auth key (`.p8`) for `production` and its key id; the file readable by uid 65532 | `/keys/production.p8` |
| `SUBSTRATE_PUSH_RELAY_APNS_DEVELOPMENT_KEY_FILE`, `SUBSTRATE_PUSH_RELAY_APNS_DEVELOPMENT_KEY_ID` | the same for `development`; the same file where one key serves both | `/keys/development.p8` |
| `SUBSTRATE_PUSH_RELAY_APNS_TOPICS` | the bundle ids it pushes to, comma separated | `com.example.chat` |
| `SUBSTRATE_PUSH_RELAY_SEAL_KEY`, or `SUBSTRATE_PUSH_RELAY_SEAL_KEY_FILE` naming a file that holds it | the base64 of 32 random bytes (`openssl rand -base64 32`) | `/secrets/seal-key` |
| `SUBSTRATE_PUSH_RELAY_SEAL_KEY_PREVIOUS`, or `SUBSTRATE_PUSH_RELAY_SEAL_KEY_PREVIOUS_FILE` | the seal key before a rotation, optional | |
| `SUBSTRATE_PUSH_RELAY_METRICS_ADDRESS` | where Prometheus metrics listen, optional; unset is none. Keep it off the public network: `:9090` is every interface of the container, which only the cluster or the host should reach | `:9090` |
| `SUBSTRATE_PUSH_RELAY_LIMIT_*` | the limits below, optional | |
| `PORT`, `SUBSTRATE_BIND_ADDRESS`, `SUBSTRATE_INSECURE_ALLOW_CLEARTEXT` | the listener, as the server's ([TLS and the reverse proxy](#tls-and-the-reverse-proxy)); the image sets 8080, every interface, and true | |
| `SUBSTRATE_TRUSTED_PROXIES` | the one address the TLS terminator in front connects from, so the limits key on each caller and not on the terminator (below) | `172.17.0.1` |
| `LOG_LEVEL`, `LOG_FORMAT` | as the server's | `info`, `json` |

At least one environment needs both its key file and its key id, and an
environment with neither refuses registrations for it. The relay refuses to
start without a team id, a topic or a seal key, with half an environment,
with a key that is not a P-256 `.p8`, with a seal key set both ways, with a
seal key file that holds nothing (read as no key, an emptied previous key
would refuse every install sealed under it in the middle of a rotation),
with a previous seal key that is the current one, or with
`SUBSTRATE_PUSH_RELAY_LIMIT_TOTAL` over 18,181 (the replay window below). An app's builds for TestFlight and the
App Store register in `production`; development builds, and the builds a
publisher's own feed exports for debugging, in `development`.

The seal key and the Apple keys are the secrets. A leaked Apple key is revoked
and replaced in Apple's developer account. A leaked seal key is replaced and
dropped, never kept as previous: every install's key is then refused once,
its server deletes the device, and the install registers again the next time
it opens. Decision 0335 says what that does not undo.

**Rotating the seal key** is setting the old one as
`SUBSTRATE_PUSH_RELAY_SEAL_KEY_PREVIOUS` and a new one as
`SUBSTRATE_PUSH_RELAY_SEAL_KEY`. The relay opens with both and seals with the
new one, installs move to it as they register again (every 30 days at the
most), and the previous one is removed after 90 days, when every key it
sealed has expired.

### Running it

Behind a TLS terminator on a public host the publisher chooses, pinned by
digest. With `TEAM_ID`, `KEY_ID`, `SEAL_KEY`, `PROXY` and `DIGEST` set in
the shell, and one key serving both environments:

```bash
docker run -d --name push-relay --restart unless-stopped \
  -p 127.0.0.1:8090:8080 \
  -v /srv/push-relay/keys:/keys:ro \
  -e "SUBSTRATE_PUSH_RELAY_APNS_TEAM_ID=$TEAM_ID" \
  -e "SUBSTRATE_PUSH_RELAY_APNS_PRODUCTION_KEY_FILE=/keys/apns.p8" \
  -e "SUBSTRATE_PUSH_RELAY_APNS_PRODUCTION_KEY_ID=$KEY_ID" \
  -e "SUBSTRATE_PUSH_RELAY_APNS_DEVELOPMENT_KEY_FILE=/keys/apns.p8" \
  -e "SUBSTRATE_PUSH_RELAY_APNS_DEVELOPMENT_KEY_ID=$KEY_ID" \
  -e "SUBSTRATE_PUSH_RELAY_APNS_TOPICS=com.example.chat" \
  -e "SUBSTRATE_PUSH_RELAY_SEAL_KEY=$SEAL_KEY" \
  -e "SUBSTRATE_TRUSTED_PROXIES=$PROXY" \
  "ghcr.io/geoah/substrate-push-relay@sha256:$DIGEST"
```

with `https://push.example.com` proxied to `127.0.0.1:8090`.

**The proxy's address.** The image listens on every interface of its
container, so whatever connects to it is the TLS terminator, and without
`SUBSTRATE_TRUSTED_PROXIES` every caller is that one address: the per-caller
limits then hold every server and every app together, and one caller past
its allowance holds all of them. The relay warns at boot when it listens
beyond loopback with the variable unset. Set it to the one address the
terminator connects from, not a range. For a terminator on the Docker host
that is usually the bridge's gateway, `172.17.0.1` on Docker's default
network (`docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}'`).
To see it rather than guess, start the relay without the variable, send it
one request through the terminator
(`curl -s -X POST https://push.example.com/v1/push`), and read the `caller`
of the refusal it logs. On Kubernetes it is the ingress controller's pod
address, or the narrowest range those pods are given. Behind the listed
proxy, the caller is the address it names in `X-Forwarded-For`. On Kubernetes
it is a Deployment of one replica of the same image, the keys and the seal
key mounted from secrets, a Service, an Ingress for the host, a liveness
probe on `/healthz` and a readiness probe on `/readyz`. Pass `/v1/` and
`/healthz` through the ingress and nothing else, and scrape the metrics from
the pod.

`/healthz` answers 200 while the process serves; `/readyz` once every
environment's key parsed and a provider token was minted for it. Neither
calls Apple, so an outage there restarts nothing and takes nothing out of
service. A key Apple refuses shows in the logs, in
`substrate_push_relay_apple_total{reason="InvalidProviderToken"}`, and in
`check`.

### Checking it

After the first start and after any change of key:

```bash
docker exec push-relay substrate-push-relay check
```

`check` reads the relay's own configuration, mints a provider token for each
environment and sends one alert, to a device token no install holds, on the
first topic, and prints what Apple answered for each. `BadDeviceToken` says
the request reached Apple and was read with the key: it does not prove the
key may send to that topic in that environment, and `check` says so.
`InvalidProviderToken` is a key, key id or team id Apple refuses, and fails
the check. The acceptance is one real push to a consenting test install:

```bash
docker exec push-relay substrate-push-relay check \
  --device-token "$TEST_INSTALL_TOKEN" --environment development
```

which sends one reply alert, with the app's fallback words, an event id that
resolves nowhere and no badge, so the install's count is left as it was,
and passes when Apple answers 200. A development build
of the app shows its own Apple token in its diagnostics. Then
`curl https://push.example.com/healthz` from outside.

### What it answers, logs and counts

The API is `POST /v1/register`, which an app calls, and `POST /v1/push`,
which a server calls, signed; the bodies, the closed set of refusal codes and
what a server does with each are in the push plan's section 1 and in
`internal/pushwire`, whose `testdata/` holds a fixture of each. A body over 4 KiB is refused before it is read.

| Limit, per minute | Keyed by | Charged | Default | Variable |
| --- | --- | --- | --- | --- |
| pushes per install | a keyed digest of Apple's token | once the signature verifies | 20 | `SUBSTRATE_PUSH_RELAY_LIMIT_INSTALL` |
| requests per caller | the caller's address, an IPv6 caller's /64 | every request but `/healthz` and `/readyz` | 600 | `SUBSTRATE_PUSH_RELAY_LIMIT_CALLER` |
| registrations per caller | the same | every register | 30 | `SUBSTRATE_PUSH_RELAY_LIMIT_REGISTER` |
| pushes in all | nothing | once the signature verifies | 12,000 | `SUBSTRATE_PUSH_RELAY_LIMIT_TOTAL` |
| registrations in all | nothing | every register | 3,000 | `SUBSTRATE_PUSH_RELAY_LIMIT_REGISTER_TOTAL` |
| refusals in all | nothing | every request refused before Apple is called, but one its caller's own limit holds | 3,000 | `SUBSTRATE_PUSH_RELAY_LIMIT_REFUSED_TOTAL` |

Each is a token bucket holding one minute's allowance, refilled evenly, and
a request one of the first five stops is answered 429 `rate_limited` with
`Retry-After`. The refusals in all bound the log, not the answers: past it a
refusal is still answered with its own code, so a server still learns that a
key expired or was refused and deletes the device, but it is counted
(`substrate_push_relay_limited_total{limit="refused_total"}`) instead of
logged. A request its own caller's limit holds is logged at debug alone and
not charged to it, so one address cannot spend the others' share. The keyed
buckets live in one map of 100,000 entries, the least recently used dropped
first.

**The replay window** holds the signature of every push sent until it can
no longer be accepted, at most ten minutes. A signature is held only once
the install's and the total limits let its push through, so the window
holds at most eleven minutes of the total limit (132,000 at the default) and
never drops a signature it holds; that is why the total limit stops at
18,181 a minute, which fills the window's 200,000. Were it full anyway, a
push is answered `rate_limited`.

What Apple answers, and what the relay answers the server:

| Apple | The relay | Why |
| --- | --- | --- |
| 200 | 200 `sent` | |
| 410, or 400 `BadDeviceToken` or `DeviceTokenNotForTopic` | 410 `gone`, and the server deletes the device | `BadDeviceToken` is also a token of the other environment, a development build's token sent to `production`: its device is deleted, and the install registers again in its own environment when it next opens |
| 403 `InvalidProviderToken`, 400 `TopicDisallowed` or `BadTopic` | 502 `upstream`, logged as an error | the key, its id, the team id or the topic is wrong |
| 403 `BadEnvironmentKeyIdInToken` | 502 `upstream`, logged as an error naming the environment | a key issued for one environment is configured for the other |
| 403 `ExpiredProviderToken` | the provider token is replaced and the push sent once more; 502 `upstream` if that is refused too, or if the token is under a minute old, when the relay's clock is the likelier fault. Once Apple has refused two tokens in a row, none is minted sooner than 20 minutes after the last until Apple accepts one, since Apple refuses a provider that replaces its token more often | |
| 429, 5xx, or no answer | 502 `upstream` | |
| anything else | 500 `internal`, logged | |

The connections to Apple stay open between pushes, and each is pinged after
30 seconds without a frame and closed if the ping goes unanswered for 10, so
one a NAT dropped while idle is replaced before a push waits on it.

A log line carries the route, the status and code, the topic, the
environment, the event, Apple's status, reason and `apns-id`, and the push
key's fingerprint (the first 12 hex characters of its SHA-256). It never
carries a push key, Apple's token, a public key, an event id, a thread or a
badge. The caller's address is on refusals, the lines abuse is read from,
and never on a push that was sent. The fingerprints and the times still link
one registration's pushes, so keep the relay's logs a week or less.

The metrics, on `SUBSTRATE_PUSH_RELAY_METRICS_ADDRESS` alone because the
relay's own port is public:

- `substrate_push_relay_requests_total{route, code}`: `code` is `sent`,
  `registered` or a refusal's code
- `substrate_push_relay_apple_total{environment, status, reason}`: `reason`
  is one Apple documents, empty for none, or `other`
- `substrate_push_relay_apple_seconds{environment}`
- `substrate_push_relay_limited_total{limit}`: `install`, `caller`,
  `register`, `total`, `register_total`, `refused_total` or `replay_window`
- `substrate_push_relay_tokens_minted_total{environment}`

When the relay is down, servers drop their pushes and count them failed;
nothing queues and nothing is deleted, and the apps show what they missed when
they open.

## Push to a closed device

The server posts one signed request to a push relay for each push it decides
([push in the agents guide](agents.md#push), [the plan](plans/push.md)); the
relay is the publisher's to run, as [running the push
relay](#running-the-push-relay) says. It
is the one call the server makes to an outside service on its own
initiative, and it is held to these rules:

- **Only to the relay a token's verified app's publisher names**: the
  `push.relay` of the app's entry in its authority's document, read through
  the same reader and the same 10-minute cache as an approval
  ([decision 0209](decisions/0209-an-app-is-verified-by-its-authoritys-txt-record-and-document.md)).
  A token of no app, of an unverified app or of one whose access went to a
  local program has no relay, and its devices are never sent to. A document
  `SUBSTRATE_INSECURE_AUTHORITY_DOCS` supplies counts, so a local server can
  push through a local relay.
- **Through the confined dialer**: public addresses only, unless
  `SUBSTRATE_EGRESS_ALLOW` lists one, and no redirect followed.
- **Bounded**: a 5-second timeout, at most 4 KiB sent and 4 KiB read back,
  `User-Agent: substrate/<version>`, at most four requests in flight.
- **Best effort**: nothing is retried, and what waited is dropped at a
  restart. A relay that is down costs failed pushes, counted, and nothing
  else; apps show what they missed when they open.

**Inert until every link exists.** A server posts nothing until the
operator leaves `SUBSTRATE_PUSH` on, a publisher's document names a relay
for an app, an install of that app registers with the relay, and the
install writes its `substrate.reamde.dev/core/device` record. With any one
missing, nothing is posted.

**What it sends.** The relay's push key, which is opaque here, the event,
the thread's id, the person's unread count and an event id only this server
opens. No content: the app reads what to show from this server with its own
token. Each push is signed with an Ed25519 key derived from the
repository's data-encryption key and the token's id, so the derivation
reads ids and a rename keeps it; a restore without secrets mints a new
data-encryption key, and every install of that repository registers once
again after it.

**A device the relay refuses is deleted.** When the relay says Apple no
longer knows the install, or refuses the push key, its signature, its topic
or its environment, the server deletes the device record as the system, but
only while the record still holds the key that send carried. The periodic
GC sweep deletes the device of a token past its expiry, and a deleted
token's device goes with the token.

**A copy pushes to real phones.** A restored copy of a repository, a dry run
against a copy of a real one and a staging server hold the same device
records and, under the same credential key, derive the same signing keys,
so the relay accepts their pushes and they reach the owner's phone. Every
such server runs with `SUBSTRATE_PUSH=false`. The dev tasks
(`mise run dev` and the rest) export it `false`; a developer testing push
sets `SUBSTRATE_DEV_PUSH=true`, which the dev script turns into
`SUBSTRATE_PUSH=true`, and `compose.yaml` reads `SUBSTRATE_PUSH` with
`false` as its default.

**Logs and metrics.** A device deleted after the relay's answer is logged at
`info` with its id and the relay's code, a relay failure at `warn` with the
relay's host, the status and the code, and each send at `debug`. No line
carries a push key, an event id, a thread id or a badge. With
`SUBSTRATE_METRICS` on, `substrate_push_total{event,outcome}` counts every
push decided: `outcome` is `sent`, `seen` (the person read it within the
hold), `archived`, `no_device`, `no_relay`, `unreadable` (the device's token
does not read it), `deleted`, `limited`, `failed` or `dropped` (more than
1,024 waiting). `substrate_push_relay_seconds` is each request to a relay.
Neither names a repository, so `SUBSTRATE_METRICS_ANONYMIZE` has nothing to
hash.

## What it does not do

This list describes the server as it is today. [Stability](stability.md)
says what a release may change, and the first four below hold for every 1.x
release.

- **No evidence that history was not altered.** The per-entry checksum
  catches corruption. Nothing is signed and there is no hash chain, so
  nothing stored is evidence against the host operator, who holds the
  database, the archive and the credential key alike
  ([the checksum](changelog.md#the-checksum-and-the-archive)).
- **One server process per database.** A second is refused at open
  ([one writer per repository](#one-writer-per-repository-and-a-second-is-refused)),
  so there is no standby, and an upgrade stops the old process before the
  new one serves.
- **No going back to an older server** once a newer one stamped a repository
  or migrated the database. The way back is the copy taken before the upgrade
  ([going back](stability.md#going-back)).
- **No server for strangers.** A server is for one household, or for people
  who trust each other and its operator
  ([who may share a server](#who-may-share-a-server)).

And today:

- **One sign-in per repository.** There is no second person in a
  repository, no sharing between two, and no query across two. What else
  reads a repository does so on its owner's token or approval: an app, an
  assistant, the owner's own functions and agents.
- **No erasure beyond the record.** A permanent delete erases the record's
  history and what holds its values by a typed link, and the archive's copy
  once its next pass has published; not what the record owns, which keeps
  its own history unless the deployment forgets old deletions, nor an export, a
  database backup or an archive version a bucket keeps, a request already in
  the webhook spool, or text another record quotes
  ([decision 0305](decisions/0305-a-permanent-delete-reaches-what-holds-the-records-values-and-not-what-it-owns.md)).
  Nor a copy made under a mapping that has since been removed: the delete
  finds copies through the current mappings and marks, and forgetting the
  history of the record that holds the copy removes it
  ([#1395](https://github.com/geoah/substrate/issues/1395)). Nor a value a
  merge moved onto the record it was merged into, where a split later gave
  it back: the merge's line keeps it among the other record's rows, and
  the reply's `kept`, which names the merge's and split's own records,
  does not name the line. A build of main before the fix for #1460 took it
  out with the merge's whole resync, which left a history no rebuild could
  replay (see [#1462](https://github.com/geoah/substrate/issues/1462)).
- **No bound on the archive's delay.** The server reports how far each
  archive is behind and goes on serving however far that is
  ([the archive](#the-archive)).

## Publisher refresh

A minute after boot and every 24 hours, the server checks the authority
documents of installed packages carrying `publishedFrom`, processing one
repository at a time. Each outcome is logged with the repository and
package. Only additive kinds-only releases apply automatically, as the
bundle. Code changes and other edits wait for owner review. Live app builds
whose recorded floors are below a narrowing release hold it back.

A failed lookup or a removed document leaves the installed package intact.
The catalog's upgrade offer reports the reason. Local authority documents
use closure paths relative to the document directory; absolute paths,
parent-directory escapes and symlinks escaping that directory are refused.

Next: [the live tests](testing.md), the one suite that talks to real LLM
providers.
