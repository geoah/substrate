package api

import "github.com/geoah/substrate/internal/substrate"

// A feature is one group of routes a client may build on: a name, the label
// that says how its shape may change (substrate.Stabilities,
// docs/stability.md) and a revision. featureTable is the one list of them.
// Discovery serializes it (getDiscovery), and features_test.go holds it to
// the router both ways: every route the router serves is in exactly one
// feature, and a feature names only routes the router serves. A route added
// to the router is therefore added here, in the feature it belongs to.
//
// A revision starts at 1 and only goes up. It goes up when the feature gains
// something a client may want to check for before it uses it: a route, a
// request field, a parameter, a response field. A client then asks for "at
// least 3" instead of trying a request to see whether it is refused.
// testdata/features.golden.json records each feature's routes and revision,
// and its test refuses a route set that changed under an unchanged revision
// and a revision that went down; `mise run features:check` refuses the same
// against the base branch. Both also refuse what would take something away
// from a client unsaid: a route or a feature that left the table without
// being declared (feature.removed, removedFeatures), and a `stable` label
// that went down. A parameter or a field is seen by neither: raising the
// revision for one is held by review.

// featureInfo is one feature as discovery serves it. Stability is one of
// substrate.Stabilities, and it describes CHANGE, not quality: everything
// listed is served today.
//
// Surfaces is never empty, and each name is a key of the document's
// top-level `surfaces` object. They are about the feature's OWN operations,
// never about its records: a trigger and a blob manifest are ordinary
// records, readable through `/records` and the record path whatever this
// list says.
type featureInfo struct {
	Name      string   `json:"name"`
	Stability string   `json:"stability"`
	Revision  int      `json:"revision"`
	Surfaces  []string `json:"surfaces"`
	// Notice announces a coming break to a beta feature, or a deprecation,
	// one minor release ahead (docs/stability.md).
	Notice string `json:"notice,omitempty"`
}

// The request surfaces a feature can be served on. A client reads them off
// discovery instead of trying a route to see whether it exists.
const (
	surfaceREST = "rest"
	surfaceMCP  = "mcp"
)

// feature is one row of featureTable: what discovery serves, and the routes
// the row stands for.
type feature struct {
	name      string
	stability string
	revision  int
	surfaces  []string
	notice    string
	// routes are the routes this feature alone holds, each `METHOD pattern`
	// with the pattern as the router registers it (`*` for a route that
	// answers every method).
	routes []string
	// removed are the routes this feature once held and the server no longer
	// answers. A route that goes is declared here and never inferred from its
	// absence, as a retired name is (decision record 0055): the revision
	// guard refuses a route that left the table without being listed, so
	// taking one away is a line a reviewer reads as the break it is. The list
	// only grows, and an address on it is never served again, by this
	// feature or another.
	removed []string
	// modeOf is the route, held by another feature, that this feature is a
	// mode of: a parameter of it, with no route of its own.
	modeOf string
	// listed says whether this server announces the entry; nil is always.
	// The routes are the table's either way.
	listed func(h *handler) bool
}

func (f feature) info() featureInfo {
	return featureInfo{Name: f.name, Stability: f.stability, Revision: f.revision, Surfaces: f.surfaces, Notice: f.notice}
}

// recordsRead is the one list route, which three features are modes of.
const recordsRead = "GET /api/v1/records"

// removedFeature is a feature this server once announced and no longer
// serves: its name, and every route it held when it went or had removed
// before.
type removedFeature struct {
	name   string
	routes []string
}

// removedFeatures is every feature that went. One that goes is listed here,
// never only dropped from the table, and neither its name nor an address it
// held is given to anything else: a client that asks for it finds it absent,
// not something else in its place. The list only grows.
var removedFeatures = []removedFeature{
	{
		name: "applets",
		routes: []string{
			"POST /api/v1/substrate.reamde.dev/applets/applet/{id}/render",
			"POST /api/v1/substrate.reamde.dev/applets/applet/{id}/act",
			"POST /api/v1/substrate.reamde.dev/applets/applet/{id}/preview",
		},
	},
}

// featureTable is every feature, strongest promise first. An entry's surfaces
// are the doors that exist today for the feature's own verbs.
var featureTable = []feature{
	// Revision 2: `vocabulary.dialect`, the declaration format the server
	// reads (decision 0268). Revision 3: `grammar.actorTypes`, the types of
	// actor record a write links, in place of the actor spellings (decision
	// 0270). Revision 4: `registration.nameHost`, the host a short name is
	// completed under (decision 0288). Revision 5: registration.closed and
	// totpEnrollmentRequired distinguish mandatory enrollment from verification.
	// Revision 6: `oauth.callbackUrl`, the redirect URI a provider app
	// registers.
	{name: "discovery", stability: substrate.StabilityStable, revision: 6, surfaces: []string{surfaceREST}, routes: []string{
		"GET /.well-known/substrate/server.json",
		"GET /healthz",
	}},
	// Every list, the body-addressed create and the record path. The ranked
	// and the aggregate read of the list route are features of their own
	// below, each with its own label. Revision 3: a property's manager and
	// each alternative link the actor record of their hand (decision 0270).
	// Revision 4: a definition a kind's record serves names its properties'
	// writers as a type of actor or a list of them (decision 0290).
	// Revision 5: `marks` in place of `propertyMeta`, each property's
	// `pinned`, `setBy`, `onBehalfOf`, `derivedFrom` and `setAt`, its
	// alternatives keyed by source record, and the `pin` and `release`
	// actions (decision 0284).
	// Revision 6: the repository's own kinds read `~/…`, and its full name
	// is another spelling of `~` on input (decision 0259).
	// Revision 7: the `forget` action, and a permanent delete's reply naming
	// what remains of its erasure (`erasure`, decision 0304).
	// Revision 8: `me` in a filter's condition on a reference to an actor,
	// the person the request acts for (decision 0313).
	// Revision 9: the `referencedBy` filter arm, a list narrowed by the
	// records of another kind that point at each row (decision 0322).
	// Revision 10: adds property selection with `select`.
	// Revision 11: count windows when no selected kind can repeat.
	{name: "records", stability: substrate.StabilityStable, revision: 11, surfaces: []string{surfaceREST}, routes: []string{
		recordsRead,
		"POST /api/v1/records",
		"GET /api/v1/{a1}/{a2}/{a3}/{a4}",
		"PUT /api/v1/{a1}/{a2}/{a3}/{a4}",
		"PATCH /api/v1/{a1}/{a2}/{a3}/{a4}",
		"DELETE /api/v1/{a1}/{a2}/{a3}/{a4}",
		"POST /api/v1/{a1}/{a2}/{a3}/{a4}/pin",
		"POST /api/v1/{a1}/{a2}/{a3}/{a4}/release",
		"POST /api/v1/{a1}/{a2}/{a3}/{a4}/forget",
	}},
	// The error envelope and its closed code set (errorCodes), which every
	// route under /api and the sign-in door answers with. It holds no route
	// because it is every route's refusal. Revision 3: the reason
	// `set_aside`, a repository the server's start set aside. Revision 4: the
	// reason `repository_required` and the payload's `repositories`, a
	// sign-in that must name one (decision 0274). Revision 5: the reason
	// `not_permitted`, a refusal by a rule of the person's roles (decision
	// 0276). Revision 6: the reasons `thread_busy` and `nothing_to_continue`,
	// a message or a continue a thread's state refuses (decision 0312).
	// Revision 7: the reasons of an agent run refused before it started
	// (`turn_cap`, `spend_cap`, `provider_key_missing`) and of an agent call
	// a provider failed (decision 0315). Revision 8: the reasons `no_relay`
	// and `push_off`, a push route's refusals. Revision 9 adds the
	// optional limitKind and retryAt on quota refusals. Revision 10 adds them
	// to spend_cap refusals, with the kinds `agent_cap`, `repository_cap` and
	// `cap_unreadable` (decision 0349).
	{name: "errors", stability: substrate.StabilityStable, revision: 10, surfaces: []string{surfaceREST}},
	// The changefeed: paged backward (`?before=`), resumed forward (`?from=`)
	// and tailed (`?watch=1`, here and on the records route). Revision 2: a
	// change links the actor record that wrote it, the one it acted for
	// (`onBehalfOf`) and the token behind it (`token`), a run its token
	// (`token`, `tokenName`), and `actors=` takes actor record ids (decision
	// 0270). Revision 3: a change names the repository's own kinds `~/…`
	// (decision 0259). Revision 4: `affected[].state`, a compaction's state
	// entry (decision 0296).
	// Revision 5: `horizon` on a page, the repository's own (decision 0300).
	{name: "changefeed", stability: substrate.StabilityStable, revision: 5, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/changes",
	}},
	// Revision 2: a blob `markdown` text names is in use, so it is kept and an
	// app's token reads it, and a `referencing` filter on the blob's record
	// lists the records that show it (decision 0369).
	{name: "blobs", stability: substrate.StabilityStable, revision: 2, surfaces: []string{surfaceREST}, routes: []string{
		"PUT /api/v1/blobs",
		"PUT /api/v1/blobs/{digest}",
		"GET /api/v1/blobs/{digest}",
	}},
	// Revision 2: a webhook address names the repository by its id, which
	// the trigger's `webhookPath` gives out, or by its name. Revision 4:
	// `nextFire` in a schedule trigger's status.
	{name: "triggers", stability: substrate.StabilityStable, revision: 4, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/substrate.reamde.dev/core/trigger/status",
		"POST /api/v1/substrate.reamde.dev/core/trigger/{id}/replay",
		"POST /api/v1/substrate.reamde.dev/core/trigger/{id}/run",
		"POST /api/v1/substrate.reamde.dev/core/trigger/{id}/wake",
		"GET /api/v1/substrate.reamde.dev/core/trigger/{id}/parked",
		"POST /api/v1/substrate.reamde.dev/core/trigger/{id}/parked/{fid}/retry",
		"DELETE /api/v1/substrate.reamde.dev/core/trigger/{id}/parked/{fid}",
		"POST /webhooks/{repository}/{trigger}",
		"POST /webhooks/{repository}/{trigger}/{key}",
	}},
	{name: "functions", stability: substrate.StabilityStable, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/substrate.reamde.dev/core/function/{name}/call",
	}},
	// The bundle entry stands for the status and bind verbs and the catalog
	// together: a client reads one entry and gets every route behind it. The
	// lifecycle transitions are a PATCH of the bundle record, on the record
	// path.
	// Revision 3: the upgrade preview names each kind whose history it would
	// keep for less time (retentionShortens, decision 0282).
	// Revision 4: a sample added lands at `~/<package>`, and a bundle's id
	// and status say `~` (decision 0259).
	{name: "bundles", stability: substrate.StabilityStable, revision: 4, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/substrate.reamde.dev/core/bundle/status",
		"GET /api/v1/substrate.reamde.dev/core/bundle/{id}/status",
		"POST /api/v1/substrate.reamde.dev/core/bundle/{id}/bind",
		"GET /api/v1/catalog",
		"GET /api/v1/catalog/{id}",
		"POST /api/v1/catalog/{id}/add",
	}, removed: []string{
		// One add route took the place of the two doors (decision record 0258).
		"POST /api/v1/catalog/{id}/import",
		"POST /api/v1/catalog/{id}/install",
	}},
	// The sign-in door: registering, signing in, the credential changes,
	// renaming and deleting the repository, and the tokens. Revision 4:
	// `GET /identity` names the roles the person holds in each repository
	// they may open (decision 0275). Revision 5: `POST /repository/rename`
	// gives the repository a new name, its former one resolving for 90 days
	// (decision 0287). Revision 6: read and acknowledge server release notes.
	// Revision 7: a token an app's token minted names it (`mintedUnder`) and
	// ends with it (decision 0344). Revision 8: the token list says when each
	// token was last used (`lastUsedAt`), and since when it knows.
	{
		name: "auth", stability: substrate.StabilityBeta, revision: 8, surfaces: []string{surfaceREST},
		routes: []string{
			"POST /register/enroll",
			"POST /register",
			"POST /login",
			"POST /password",
			"POST /totp/enroll",
			"POST /totp",
			"POST /repository/delete",
			"POST /repository/rename",
			"POST /signout/everywhere",
			"POST /tokens",
			"GET /tokens",
			"GET /identity",
			"GET /identity/release-notes",
			"POST /identity/release-notes",
			"DELETE /tokens/{id}",
		},
	},
	// App authorization (decision 0194): an app that registered nowhere gets
	// a scoped token through /oauth/authorize and /oauth/token, the owner
	// approves it through /authorizations, and the app asks whether it is
	// still set up. The takeover is the owner's way out of a package an app
	// keeps (decision 0205). Revision 2: a package row says who keeps it
	// (`keptBy`, decision 0258). Revision 3: the approval page's app says the
	// name its changes appear as (`appearsAs`), in place of an actor spelling
	// (decision 0270). Revision 4: an app's scopes over the repository's own
	// kinds read `~/…`, and the takeover names a package `~/<package>`
	// (decision 0259).
	{name: "apps", stability: substrate.StabilityBeta, revision: 4, surfaces: []string{surfaceREST}, routes: []string{
		"GET /oauth/authorize",
		"POST /oauth/token",
		"POST /oauth/revoke",
		"GET /.well-known/oauth-authorization-server",
		"GET /.well-known/oauth-protected-resource",
		"GET /api/v1/authorizations/{request}",
		"POST /api/v1/authorizations/{request}",
		"DELETE /api/v1/authorizations/{request}",
		"POST /api/v1/authorizations/check",
		"POST /api/v1/vocabulary/takeover",
	}},
	// Revision 2: a definition's `writer:` takes a type of actor or a list of
	// them, and the three words before refuse (decision 0290). Revision 3: a
	// kind's info says whether it is a control kind (`control`, decision
	// 0276).
	// Revision 4: a new package of the repository's own is declared under
	// `~`, and the repository's full name is folded into it (decision 0259).
	// Revision 5: what the server does about the declarations now, the
	// indexes still to be built among it (decision 0391).
	{name: "vocabulary", stability: substrate.StabilityBeta, revision: 5, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/vocabulary/apply",
		"POST /api/v1/vocabulary/plan",
		"GET /api/v1/vocabulary/upgrade",
		"GET /api/v1/vocabulary/progress",
		"GET /api/v1/substrate.reamde.dev/core/trait/{id}/implementors",
	}},
	// How long each kind's history is kept: what its declaration states, the
	// repository's override and the one that applies (decision 0282). Acted
	// on by nothing yet, so experimental.
	{name: "retention", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/retention",
	}},
	{name: "merge", stability: substrate.StabilityBeta, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/merge",
		"POST /api/v1/split",
	}},
	// The two ways to make one of the owner's secrets beside writing its
	// record (decision 0360).
	{name: "secrets", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/secrets/move",
		"POST /api/v1/secrets/ssh-key",
	}},
	// The host OAuth facility that connects an account record to its
	// provider: the start an owner calls and the callback the provider
	// redirects to.
	{name: "connect", stability: substrate.StabilityBeta, revision: 2, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/oauth/start",
		"POST /api/v1/oauth/consent",
		"GET /api/v1/oauth/callback",
	}},
	// Revision 2: `newestItemAt` and `quietSince` on a row (decision 0390).
	{name: "sync", stability: substrate.StabilityBeta, revision: 2, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/sync/status",
	}},
	{name: "domain", stability: substrate.StabilityBeta, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/repository/domain",
		"POST /api/v1/repository/domain/verify",
	}},
	// The recovery export streams the repository's archive as one tar
	// (decision 0278); revision 2 is that layout.
	{name: "export", stability: substrate.StabilityBeta, revision: 2, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/export",
	}},
	// Search is the list route's `q=`: beta while the hit shape (the per-arm
	// scores beside the page) is young.
	// Revision 2: adds property selection with `select`.
	{name: "search", stability: substrate.StabilityBeta, revision: 2, surfaces: []string{surfaceREST}, modeOf: recordsRead},
	// The two a deployment turns on (SUBSTRATE_METRICS, SUBSTRATE_SITE_DIR).
	// Their entries are listed everywhere: the list says what this binary
	// serves and what it promises about it, and whether a deployment has a
	// site is the document's own `site` object.
	{name: "metrics", stability: substrate.StabilityBeta, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"GET /metrics",
	}},
	{name: "site", stability: substrate.StabilityBeta, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"* /site/*",
		"GET /favicon.ico",
	}},
	{name: "passages", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, modeOf: recordsRead},
	// The aggregate read is the list route's `aggregate=` (decision 0161):
	// experimental while the observations it reduces are a first release.
	{name: "aggregate", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, modeOf: recordsRead},
	// Embeddings reach a caller as the semantic arm of the list route's
	// `q=`, and the vector width is a constant in the engine that no
	// declaration can move. The provider is a repository's own llm/provider
	// row, not a host setting an operator can omit, so the feature is served
	// wherever the substrate is; a repository that declares no row is told
	// so by its first query, naming the property.
	{name: "embeddings", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, modeOf: recordsRead},
	// The repository's unit graph and one conversion through it (decision
	// 0186).
	{name: "units", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/units",
		"GET /api/v1/units/convert",
	}},
	// The agent call and chat routes and the three that reach a thread's
	// turn. Experimental with the agent kind and the llm package they run on
	// (substrate/agent.go). Revision 3: a chat message may name its own id,
	// `messageId`, and a thread is continued with no message (decision 0312).
	// Revision 4: a settled run says its `cause`, with `retryAfter`, on the
	// result and on the stream's error event, and a provider's failure on
	// the call route is no longer `validation` (decision 0315). Revision 5:
	// a `delta` and a `reasoning` event say where their text belongs, `at`;
	// a chat thread's resumed run streams; a reader that fell behind gets a
	// `lagged` event; an assistant message says how its reply was cut short,
	// `cutBy`, and a continue takes up a thread that settled on a cut reply
	// (decision 0317). Revision 6: a message that names its id is admitted to
	// a thread a chat turn runs on, where it was refused `thread_busy`; the
	// stream says so with `messageQueued` and `messageTaken`; and a continue
	// takes up a thread that settled with a message unanswered (decision
	// 0318). Revision 7: a chat message may name the pending question it
	// answers in the person's own words, `repliesTo`, which moves the
	// interaction to the new state `replied` with `repliedIn`; and a resolved
	// interaction, approval and change request link whose hand resolved it,
	// `resolvedBy` and `decidedBy` (decision 0327). Revision 8: the tool
	// events say when the call's own dispatch started and ended,
	// `startedAt` and `finishedAt`, by the server's clock, and a tool row
	// says the same in `ran`. Revision 9 adds optional chat effort.
	// Revision 10 exposes desktop session expiry and owner stop requests on approvals.
	// Revision 11 adds chat review modes, thread tasks and connection grants.
	// Revision 12 adds per-session model, reasoningEffort, environment,
	// accounts allowlist, and thread handoff.
	// Revision 13 adds durable workspace watches and the signed sandbox watch
	// completion webhook.
	// Revision 14 adds operator limit details. Revision 15 adds cutBy on
	// the result and the output_limit and output_filtered causes.
	// Revision 16 accepts @none for environment on chat and voice sessions.
	// Revision 17 lets the owner close an idle workspace draft by task version.
	// Revision 18 lets an agent open the sandbox a person's chat needs, and
	// starts its new chats with the review its override names (decision 0345).
	// Revision 19: a run of planned work that ended before the work did goes on
	// by itself, and its result or its error event says so, `continues`
	// (decision 0346).
	// Revision 20: a pull request an agent publishes is followed until it is
	// merged or closed, and a system row tells its thread what changed
	// (decision 0347).
	// Revision 21: a thread whose work waits for a spend limit says so,
	// `paused`, and goes on by itself; a thread's cost is kept by the hour
	// it was spent in, `hourlyCost` (decision 0349).
	// Revision 22: a message into a thread that already ran may name another
	// `model`, which the thread keeps.
	// Revision 23: the write that declines an approval may say why, `reason`
	// (decision 0371).
	// Revision 24 adds chat image attachments.
	// Revision 25: a tool call says how it reads to a person, `line`, on both
	// tool events, on the stored message's `toolCalls` and on an approval
	// (decision 0381).
	// Revision 26: runtime:external agents, llm/agentbridge, llm/agenttarget,
	// ChatInput.external and /api/v1/bridges/* endpoints.
	{name: "agents", stability: substrate.StabilityExperimental, revision: 26, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/substrate.reamde.dev/core/agent/{name}/chat",
		"POST /api/v1/substrate.reamde.dev/core/agent/{name}/call",
		"GET /api/v1/substrate.reamde.dev/llm/thread/{id}/events",
		"POST /api/v1/substrate.reamde.dev/llm/thread/{id}/stop",
		"POST /api/v1/substrate.reamde.dev/llm/thread/{id}/continue",
		"POST /api/v1/bridges/{id}/token",
		"GET /api/v1/bridges/connect",
		"POST /api/v1/bridges/catalog",
		"POST /api/v1/bridges/sync",
		"POST /api/v1/bridges/events",
		"POST /api/v1/substrate.reamde.dev/llm/task/{id}/close",
		"POST /webhooks/sandbox/{repository}/{watch}",
	}},
	// The MCP door (decision 0230): an assistant's tools over the REST verbs,
	// experimental while the protocol's stateless revision and the tool set
	// settle. Revision 3: describe_kind's definition names its properties'
	// writers as a type of actor or a list of them (decision 0290). Revision
	// 4: the overview names the repository's own namespace, `ownNamespace`,
	// and every own kind it lists is under it (decision 0259).
	// Revision 5 lets the chat tool select effort. Revision 6 reports cutBy.
	// Revision 7: adds JSON chunks for oversized structured properties.
	// Revision 8: adds `select` to query.
	// Revision 9 adds experimental search previews.
	{name: "mcp", stability: substrate.StabilityExperimental, revision: 9, surfaces: []string{surfaceMCP}, routes: []string{
		"* /mcp",
		"GET /.well-known/oauth-protected-resource/mcp",
	}},
	// The outbound image proxy for records and web apps.
	{name: "images", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/images",
	}},
	// The read is served everywhere, and the entry is listed only where the
	// server booted with an operator defaults file: it is what tells a
	// client the operator pays for anything (decision 0235). Experimental
	// while the plan's later phases add OAuth clients and function secrets
	// to it.
	{
		name: "operatorDefaults", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST},
		routes: []string{"GET /api/v1/operator/defaults"},
		listed: func(h *handler) bool { return h.operatorDefaults },
	},
	// Speech to text the operator pays for (docs/speech.md): which vendors
	// it pays for, a recording transcribed whole, and a live session the
	// client streams to the vendor with. Served everywhere; the read answers
	// an empty list where the operator pays for none.
	{name: "speech", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/speech",
		"POST /api/v1/speech/transcriptions",
		"POST /api/v1/speech/sessions",
	}},
	// Push to a closed device through the publisher's relay
	// (docs/plans/push.md): what an install asks before it registers, the
	// badge a push sets and what an event id names, beside the
	// `core/device` kind and the pushes for `reply`, `failed`, `request` and
	// `read`. Listed only while the operator leaves push on.
	{
		name: "push", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST},
		routes: []string{
			"GET /api/v1/push/key",
			"GET /api/v1/push/badge",
			"GET /api/v1/push/events/{eventId}",
		},
		listed: func(h *handler) bool { return !h.pushOff },
	},
	// Publishing a package of the repository's own under an authority it
	// proved, its releases, and the document and closures another server
	// installs from (decision records 0289 and 0291).
	{name: "publishing", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/packages/publish",
		"POST /api/v1/packages/release",
		"GET /api/v1/packages/releases",
		"GET /published/{repository}/{authority}",
		"GET /published/{repository}/{authority}/{package}/{version}",
	}},
	// 1- or 2-hop temporally filtered subgraph traversal over refs, beside
	// the `core/neighborhood` host function.
	{name: "neighborhood", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/neighborhood",
	}},
	// Curated remote MCP server presets, tool discovery refresh, and OAuth 2.1
	// start beside llm/mcpserver records.
	{name: "mcpClients", stability: substrate.StabilityExperimental, revision: 3, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/mcp/presets",
		"POST /api/v1/mcp/servers/{id}/refresh",
		"POST /api/v1/mcp/servers/{id}/oauth/start",
	}},
	// The agent that a machine downloads from its server, and the script that
	// installs it (decision record 0367). No credential: nothing in it is
	// secret, and a machine that asks has none yet.
	{name: "machineAgent", stability: substrate.StabilityExperimental, revision: 1, surfaces: []string{surfaceREST}, routes: []string{
		"GET /agent/install.sh",
		"GET /agent/{system}/substrate-sandbox",
		"GET /agent/{system}/substrate-sandbox.sha256",
	}},
	// Machines that environments run on: the token an agent connects with, its
	// connection, a try now, and a new preparation, beside the
	// llm/environmentprovider and llm/environment records.
	{name: "machines", stability: substrate.StabilityExperimental, revision: 2, surfaces: []string{surfaceREST}, routes: []string{
		"POST /api/v1/machines/{provider}/token",
		"POST /api/v1/machines/{provider}/connect",
		"GET /api/v1/machines/connect",
		"POST /api/v1/environments/{id}/prepare",
	}},
	// Full-duplex low-latency live audio conversation with voice-enabled
	// agents, sharing standard chat threads and async control events.
	// Revision 4 lists each live provider's voices and adds the openailive wire.
	// Revision 5: a `moss.progress` frame says how the call reads, `line`.
	{name: "voice", stability: substrate.StabilityExperimental, revision: 5, surfaces: []string{surfaceREST}, routes: []string{
		"GET /api/v1/voice",
		"POST /api/v1/voice/tickets",
		"GET /api/v1/substrate.reamde.dev/core/agent/{name}/voice",
		"GET /api/v1/voice/control",
	}},
}

// features is the feature list this server announces: the table's entries,
// in the table's order, less the ones this deployment does not list.
func (h *handler) features() []featureInfo {
	out := make([]featureInfo, 0, len(featureTable))
	for _, f := range featureTable {
		if f.listed == nil || f.listed(h) {
			out = append(out, f.info())
		}
	}
	return out
}
