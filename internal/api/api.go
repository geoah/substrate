// Package api is the substrate's HTTP surface: the versioned REST resource
// API, the registration and login doors, and the watch streams. It talks to
// the store only through the substrate.Service contract.
package api

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/geoah/substrate/internal/appsetup"
	"github.com/geoah/substrate/internal/authorize"
	"github.com/geoah/substrate/internal/build"
	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/domains"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/metrics"
	"github.com/geoah/substrate/internal/push"
	"github.com/geoah/substrate/internal/site"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// APIVersion is the ONE served API version; it versions the
// transport, the filter grammar and the mutations, never the kinds. There is
// no alias prefix: nothing shipped under an earlier one, so nothing is owed a
// sunset window.
const APIVersion = "v1"

// corePackage is the core PACKAGE: the substrate's own machinery kinds, the
// trigger and run vocabulary among them, so a resource's operational verbs
// hang off core beside the records they act on. coreAuthorityName is the
// authority half of it, which a KindInfo carries beside the package's own
// word.
const (
	coreAuthorityName = "substrate.reamde.dev"
	corePackage       = coreAuthorityName + "/core"
	llmPackage        = coreAuthorityName + "/llm"
)

// kindBundleIdentity is the bundle kind's reference. A PATCH of a bundle record
// runs its lifecycle transition (disable/enable/uninstall/purge) instead of a
// generic property write, because those are the substrate-owned state the
// lifecycle ops maintain behind the engine's exclusive fence (decision 0019).
const kindBundleIdentity = corePackage + "/bundle"

// Config wires the HTTP layer.
type Config struct {
	Service substrate.Service
	// WebDir is the built SPA served at /; empty disables static serving.
	WebDir string
	// Releases is the server's copy of the release notes, newest first.
	Releases []substrate.ServerRelease
	// Site is the deployer's site directory (SUBSTRATE_SITE_DIR): its files
	// are served at /site/ and discovery announces its brand. Nil is no
	// site, and /site/ is the console's like any other path.
	Site *site.Site
	// Catalog is the read model over the bundle closures shipped in the
	// binary — the "available integrations" the /catalog endpoints list and
	// install. Nil serves an empty catalog.
	Catalog *catalog.Catalog
	// Packages resolves the packages an app's approval sets up, through the
	// binary's closures and the authority documents (decision 0214). Nil is
	// Catalog; a test supplies one that publishes from memory.
	Packages appsetup.Catalog
	// PackageRefresher brings a document-published package a set up check
	// finds below its app's floor up to date (decision 0213). Nil is Catalog
	// where it refreshes, else nothing; a test supplies its own.
	PackageRefresher packageRefresher
	// ConsoleURL is the console the OAuth callback return-page reports back to:
	// its scheme+host is the postMessage targetOrigin, its full base the
	// fallback redirect target. Empty posts to the page's own origin, where
	// this server serves the console, and renders no redirect.
	ConsoleURL string
	// OAuthCallbackURL is the redirect URI every provider app registers
	// (SUBSTRATE_OAUTH_CALLBACK_URL), which discovery tells clients. Empty is
	// a server whose provider sign-in is off.
	OAuthCallbackURL string
	// RegistrationClosed refuses both registration calls, even with a
	// matching InviteCode. Otherwise an empty code leaves registration open.
	RegistrationClosed bool
	InviteCode         string
	// RequireWebhookAuth keeps webhook credentials out of URLs. The
	// service also checks the trigger and each request before delivery.
	RequireWebhookAuth bool
	// OperatorDefaults says the server booted with an operator defaults file
	// (SUBSTRATE_OPERATOR_DEFAULTS, decision 0235), so discovery lists the
	// `operatorDefaults` feature and a client knows to ask for the read.
	OperatorDefaults bool
	// PushOff is the operator's switch (SUBSTRATE_PUSH=false): the push
	// routes answer `push_off` and discovery does not list `push`. The zero
	// value is push on, the server's default.
	PushOff bool
	// PushDocuments reads the authority documents the push routes read a
	// token's app's relay from: the server's one authority reader. Nil reads
	// none, so every token answers `no_relay`.
	PushDocuments push.Documents
	// Now is an optional clock seam for the auth rate limiter.
	Now func() time.Time
	// AuthInterval is the minimum spacing between unauthenticated auth
	// requests per (client IP, repository), per repository and globally; zero
	// selects the default.
	AuthInterval time.Duration
	// AuthPeerLimits adds address-wide limits across sign-in names and
	// on bearer lookups. Enable only where the API can identify clients.
	AuthPeerLimits bool
	// RequestsPerPerson is how many requests a second one person may send
	// once their token is read, and RequestBurstPerPerson how many they may
	// send at once (SUBSTRATE_REQUESTS_PER_PERSON,
	// SUBSTRATE_REQUEST_BURST_PER_PERSON). Zero paces nothing.
	RequestsPerPerson     float64
	RequestBurstPerPerson int
	// Metrics mounts the Prometheus exposition at GET /metrics, unauthenticated
	// and DB-free like /healthz (SUBSTRATE_METRICS=1). The instruments record
	// either way; this decides only whether the port SERVES them. Off, the
	// path is unrouted and falls through like any other unknown one. A
	// deployment that turns it on keeps the path off its ingress: it is for
	// the scraper on the pod network, not the internet.
	Metrics bool
	// Draining closes when the server starts to shut down. The watch streams
	// and the export never end on their own, and http.Server.Shutdown waits
	// for every open request, so they end when it closes: a watch after
	// flushing what it has (its client resumes from its cursor), an export
	// cut short. Nil never closes.
	Draining <-chan struct{}
	// ClientDocuments reads an app's client ID metadata document for the
	// authorization flow (decision 0194). Nil is the real fetcher, which
	// dials public addresses alone; a test supplies documents from memory.
	ClientDocuments clientDocuments
	// Publishers decides who publishes an app (decision 0209). Nil is a
	// verifier on the system resolver and the confined client; a test
	// supplies one over fixed DNS answers.
	Publishers appPublishers
	// PublicURL is this server's origin as apps reach it
	// (SUBSTRATE_PUBLIC_URL): the issuer of the authorization flow whatever
	// Host a request names. Empty derives the issuer from the Host.
	PublicURL string
	// DomainResolver answers the `_substrate` TXT lookups of domain
	// verification (decision 0208). Nil is the system resolver.
	DomainResolver domains.Resolver
	// ImageClient is the image proxy's outbound client; nil is egress's
	// confined client, which a test replaces to reach a local server.
	ImageClient *http.Client
	// ServerInstances reads the instance id a `server=` origin serves. Nil
	// fetches its server.json through the confined client, which never dials
	// a loopback or private address; a test answers from memory.
	ServerInstances serverInstances
	// AgentPrograms are the builds of the agent that the server hands to
	// machines (machineagent.go). Nil has none.
	AgentPrograms *machine.Programs
	// Machines takes over the request of a machine's agent and answers with the
	// link it opened. Nil takes none, and only machines that the server signs
	// in to can be used.
	Machines machine.Acceptor
	// TrustedProxies contains only active proxies. The server passes an
	// empty list unless SUBSTRATE_TRUST_FORWARDED_FOR is enabled.
	TrustedProxies []netip.Prefix

	// setUpEnded, when set, is told each set up's request id once its
	// detached run has returned and nothing more lands for it.
	setUpEnded func(request string)
}

type handler struct {
	releases []substrate.ServerRelease
	svc      substrate.Service
	now      func() time.Time
	authRate *rateLimiter

	authPeerLimits bool
	bearerRate     *rateLimiter
	// personRate paces each person's requests once their token is read
	// (personrate.go), and ownTokenRate the requests a person sends with a
	// token of their own to manage their tokens, which no app's reaches.
	personRate   *personRate
	ownTokenRate *personRate
	// revokeRate is what each token keeps for listing and revoking tokens
	// when ownTokenRate is spent.
	revokeRate *rateLimiter

	inviteCode         string
	registrationClosed bool
	requireWebhookAuth bool
	// operatorDefaults lists the operator defaults read in discovery.
	operatorDefaults bool
	// pushOff and pushDocs are push's switch and its authority reader
	// (push.go).
	pushOff  bool
	pushDocs push.Documents
	catalog  *catalog.Catalog
	// packages and refresher are the approval's two views of the catalog
	// (appsetup.go): nil where the server ships no catalog, so a plan
	// offers nothing rather than reading a nil catalog through an
	// interface.
	packages   appsetup.Catalog
	refresher  packageRefresher
	consoleURL string
	// oauthCallbackURL is what discovery says a provider app registers.
	oauthCallbackURL string
	draining         <-chan struct{}
	site             *site.Site
	// The authorization flow's state, all of it in memory: the parked
	// requests and codes, the document fetcher, and the per-address pace on
	// the three bearer-less endpoints, kept apart from the door's limiter so
	// a flood here costs no owner a login.
	authz     *authorize.Store
	fetcher   clientDocuments
	verifier  appPublishers
	parkRate  *rateLimiter
	publicURL string
	// names turns what a person types into a repository's name (decision
	// record 0288): under the public URL's host, never the request's.
	names vocabulary.NameRule
	// resolver and instances are domain verification's two reads of the
	// outside world (domain.go).
	resolver  domains.Resolver
	instances serverInstances
	// images is the image proxy's outbound client, and imageSlots the
	// fetches it runs at once (images.go).
	images     *http.Client
	imageSlots chan struct{}
	// setups runs approvals' set ups, one per repository at a time, checks
	// is the last set up check each token got, and checkTurns queues the
	// checks' plans (appsetup.go).
	setups     *appsetup.Runner
	setUpEnded func(request string)
	checks     checkMemo
	checkTurns *checkTurns
	// mcp is the MCP door's protocol and tools (mcp.go), and router this
	// server's own routes, which the door's tools request in process.
	mcp               *mcp.Server
	router            http.Handler
	voiceTickets      *voiceTicketStore
	sandboxWatchRate  *rateLimiter
	sandboxWatchSlots *repoSlots
	agentPrograms     *machine.Programs
	acceptMachine     machine.Acceptor
}

// New builds the router. Every route it registers is in exactly one feature
// of featureTable (features.go), which is what discovery tells a client
// about it; TestEveryRouteIsInOneFeature refuses a route in none.
func New(cfg Config) http.Handler {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	interval := cfg.AuthInterval
	if interval == 0 {
		interval = defaultAuthInterval
	}
	h := &handler{
		svc:               cfg.Service,
		releases:          cfg.Releases,
		now:               now,
		authRate:          newRateLimiter(interval, now),
		personRate:        newPersonRate(cfg.RequestsPerPerson, cfg.RequestBurstPerPerson, now),
		ownTokenRate:      newPersonRate(cfg.RequestsPerPerson, cfg.RequestBurstPerPerson, now),
		revokeRate:        newRateLimiter(revokeInterval, now),
		catalog:           cfg.Catalog,
		consoleURL:        strings.TrimRight(cfg.ConsoleURL, "/"),
		oauthCallbackURL:  cfg.OAuthCallbackURL,
		draining:          cfg.Draining,
		site:              cfg.Site,
		authz:             authorize.NewStore(now),
		fetcher:           cfg.ClientDocuments,
		verifier:          cfg.Publishers,
		parkRate:          newRateLimiter(interval, now),
		publicURL:         strings.TrimRight(cfg.PublicURL, "/"),
		names:             vocabulary.NameRuleFor(cfg.PublicURL),
		packages:          cfg.Packages,
		refresher:         cfg.PackageRefresher,
		setUpEnded:        cfg.setUpEnded,
		checkTurns:        newCheckTurns(maxCheckPlans),
		voiceTickets:      newVoiceTicketStore(now),
		sandboxWatchRate:  newRateLimiter(sandboxWatchRateInterval, now),
		sandboxWatchSlots: newRepoSlots(maxSandboxWatchPerRepo, maxSandboxWatchGlobal),
		agentPrograms:     cfg.AgentPrograms,
		acceptMachine:     cfg.Machines,

		authPeerLimits:     cfg.AuthPeerLimits,
		bearerRate:         newRateLimiter(interval, now),
		inviteCode:         cfg.InviteCode,
		registrationClosed: cfg.RegistrationClosed,
	}
	h.requireWebhookAuth = cfg.RequireWebhookAuth
	h.operatorDefaults = cfg.OperatorDefaults
	h.pushOff, h.pushDocs = cfg.PushOff, cfg.PushDocuments
	if h.packages == nil && cfg.Catalog != nil {
		h.packages = cfg.Catalog
	}
	if h.refresher == nil && cfg.Catalog != nil {
		h.refresher = cfg.Catalog
	}
	h.setups = appsetup.NewRunner(h.packages)
	h.mcp = mcp.NewServer("substrate", build.Version())
	h.mcp.OnToolCall = countMCPToolCall
	if h.fetcher == nil {
		h.fetcher = authorize.NewFetcher(now)
	}
	h.resolver, h.instances, h.images = cfg.DomainResolver, cfg.ServerInstances, cfg.ImageClient
	if h.images == nil {
		h.images = imageClient()
	}
	h.imageSlots = make(chan struct{}, imageSlots)
	if h.resolver == nil {
		h.resolver = net.DefaultResolver
	}
	if h.instances == nil {
		h.instances = fetchServerInstance
	}
	if h.verifier == nil {
		h.verifier = authorize.NewVerifier(authorize.PublisherOptions{Now: now, Resolver: h.resolver})
	}

	r := chi.NewRouter()
	// NO middleware.RealIP. It rewrote RemoteAddr from X-Forwarded-For,
	// X-Real-IP or True-Client-IP whether or not anything in front of this
	// server sets them, so a caller could name its own address by sending a
	// header (GHSA-3fxj-6jh8-hvhx and friends; chi deprecated it in v5.3.0).
	// peerAddress reads X-Forwarded-For only from an explicitly trusted
	// transport peer (peer.go).
	//
	// securityHeaders is first so that every response carries them, the
	// router's own 404 and 405 and a recovered panic's 500 among them. cors
	// is next, for the same reason, and because it answers a preflight before
	// the router can refuse the OPTIONS method.
	// requestID sits outside recoverer so a panic's log line names the
	// request, and both sit inside httpMetrics so a recovered panic is
	// counted as the 500 it answered.
	r.Use(securityHeaders, cors, httpMetrics, peerAddress(cfg.TrustedProxies), requestID, recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	if cfg.Metrics {
		// Beside /healthz and outside every prefix: the scraper reads it with
		// no token, so it must never sit under the bearer check — and a
		// deployment must never route it from outside (operations.md).
		r.Get("/metrics", metrics.Handler().ServeHTTP)
	}

	// GET /.well-known/substrate/server.json is discovery: unversioned,
	// unauthenticated, and DB-free like /healthz. Its well-known path is what
	// lets a caller ask "is this domain a substrate at all" before it knows
	// anything else.
	r.Get("/.well-known/substrate/server.json", h.getDiscovery)
	// App authorization (decision 0194), beside the door: the two metadata
	// documents a standard OAuth client reads (RFC 8414, RFC 9728), the
	// authorization endpoint the browser is sent to, and the two endpoints
	// the app itself calls. None takes a bearer; every answer carries a
	// credential or the way to one, so none may be stored.
	r.Get(asMetadataPath, h.getAuthorizationServerMetadata)
	r.Get(prMetadataPath, h.getProtectedResourceMetadata)
	// The MCP door (decision 0230) and its own resource metadata, at the
	// path-suffixed address a client derives from the door's. Every method
	// is the door's, so none falls through to the console, and no answer is
	// stored.
	r.Get(prMetadataPath+mcpPath, h.getMCPResourceMetadata)
	r.With(noStore).HandleFunc(mcpPath, h.serveMCP)
	r.Group(func(r chi.Router) {
		r.Use(noStore)
		r.Get("/oauth/authorize", h.getAuthorize)
		r.Post("/oauth/token", h.postOAuthToken)
		r.Post("/oauth/revoke", h.postOAuthRevoke)
	})

	// The door, BESIDE the API and outside every version prefix. No repository
	// segment: registration has none yet, and everything after it takes one
	// from the token. The console owns the GET side of these paths — its
	// /login and /register pages — which is why an unmatched METHOD here falls
	// through to the SPA below. Every route in this group takes or hands back
	// a credential (a password, a TOTP seed, a bearer secret, the recovery
	// key), so none of its responses may be stored.
	r.Group(func(r chi.Router) {
		r.Use(noStore)
		r.Post("/register/enroll", h.postRegisterBegin)
		r.Post("/register", h.postRegister)
		r.Post("/login", h.postLogin)
		// The credential changes carry the password-factor rule: both current
		// factors in the body, a bearer token refused. They are
		// unauthenticated in the bearer sense on purpose.
		r.Post("/password", h.postPassword)
		r.Post("/totp/enroll", h.postTOTPBegin)
		r.Post("/totp", h.postTOTP)
		r.Post("/repository/delete", h.postDeleteRepository)
		r.Post("/repository/rename", h.postRenameRepository)
		// Signing out everywhere ends every token, so a token is no evidence
		// for it either.
		r.Post("/signout/everywhere", h.postSignOutEverywhere)
		// Tokens: minting and revoking need a token already, so these sit
		// behind the ordinary bearer check. Revoking is a record delete either
		// way — the same write the generic surface performs.
		r.Group(func(r chi.Router) {
			r.Use(h.requirePerson)
			r.Post("/tokens", h.postMintToken)
			r.Get("/tokens", h.getTokens)
			r.Get("/identity", h.getIdentity)
			r.Get("/identity/release-notes", h.getReleaseNotes)
			r.Post("/identity/release-notes", h.postReleaseNotes)
			r.Delete("/tokens/{id}", h.deleteToken)
		})
	})
	// The public webhook door (decision 0045), beside the other bearer-less
	// routes and outside /api so no kind can shadow it. The path names the
	// repository's authority and the trigger; the trigger's own key, when it
	// declares one, is the credential (the trailing segment, `?key=` or a
	// bearer header). A GET falls through to the SPA like /login does.
	r.Post("/webhooks/{repository}/{trigger}", h.postWebhook)
	r.Post("/webhooks/{repository}/{trigger}/{key}", h.postWebhook)
	r.Post("/webhooks/sandbox/{repository}/{watch}", h.postSandboxWatchWebhook)
	// What the repositories here publish (decision record 0291), bearer-less
	// and outside /api for the same reason: another server reads it by the
	// address the authority's `_substrate` record names.
	r.Get(publishedPrefix+"/{repository}/{authority}", h.getPublishedDocument)
	r.Get(publishedPrefix+"/{repository}/{authority}/{package}/{version}", h.getPublishedClosure)
	// The agent for a machine and the script that installs it, which a machine
	// asks for before it has anything to identify itself with.
	r.Get(agentScriptRoute, h.getAgentScript)
	r.Get(agentProgramRoute, h.getAgentProgram)
	r.Get(agentHashRoute, h.getAgentHash)

	r.Route("/api/"+APIVersion, h.mountResources)

	if h.site != nil {
		// The deployer's files, every method, so a wrong one is the 404 the
		// rest of /site/ answers rather than the console shell.
		r.Handle(site.URLPrefix+"*", http.HandlerFunc(h.serveSite))
		// A browser asks for /favicon.ico wherever a page names no icon it can
		// use (a bookmark, a feed reader, an older Safari), and the console's
		// shell is no answer to that.
		if href, _ := h.site.TabIcon(); href != "" {
			r.Get("/favicon.ico", h.serveTabIcon)
		}
	}

	// An unmatched path is a 404 — but WHICH 404 depends on where it sits. A
	// path under an API prefix answers the standard JSON problem object with
	// `not_found`: a mistyped API path must be distinguishable from
	// a successful read, and serving the console's HTML with a 200 makes every
	// client's error handling a lie. Only NON-API paths fall through to the SPA,
	// whose deep links are the reason the fallback exists at all.
	fallback := http.NotFound
	if cfg.WebDir != "" {
		var shell func([]byte) []byte
		if h.site != nil {
			shell = brandShell(h.site)
		}
		fallback = spaHandler(cfg.WebDir, shell)
	}
	if h.site != nil {
		// chi matches the RAW path, so `/site%2Flogo.svg` misses the route
		// above while its decoded path is a site file's. Without this, one
		// URL is the console shell here and the file behind a proxy that
		// decodes it.
		console := fallback
		fallback = func(w http.ResponseWriter, req *http.Request) {
			if strings.HasPrefix(req.URL.Path, site.URLPrefix) {
				h.serveSite(w, req)
				return
			}
			console(w, req)
		}
	}
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		if isAPIPath(req.URL.Path) {
			writeError(w, http.StatusNotFound, codeNotFound, "no such API path: "+req.URL.Path)
			return
		}
		fallback(w, req)
	})
	// A wrong METHOD on a console route is the console's route, not an error:
	// `/login` and `/register` are POST here and PAGES there, so a GET on one
	// must serve the SPA rather than a 405 the browser cannot render. Under an
	// API prefix the method really is wrong, and says so.
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		if isAPIPath(req.URL.Path) {
			writeError(w, http.StatusMethodNotAllowed, codeBadRequest,
				req.Method+" is not supported at "+req.URL.Path)
			return
		}
		fallback(w, req)
	})
	h.router = r
	return r
}

// isAPIPath reports whether a path addresses the API surface rather than the
// console: the bare /api segment and everything under it. It matches on the
// segment boundary, so a console route that merely STARTS with the letters
// (/apiary) is still the SPA's. Discovery sits at
// /.well-known/substrate/server.json, outside this surface entirely — a typo
// there falls through to the SPA fallback exactly as a typo'd /healthz would.
func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

// mountResources builds the versioned resource tree under /api/v1 (decision
// 0033). Three groups: non-record endpoints at the version root, core-record
// actions and sub-resources, and the generic record surface last.
func (h *handler) mountResources(r chi.Router) {
	{
		// State and a separate browser proof let the callback stage a
		// pending grant. Activation requires a fresh bearer check below.
		r.With(noStore).Get("/oauth/callback", h.getOAuthCallback)
		// A machine's agent proves itself with a token of its own, which no
		// other route takes (machines.go).
		r.With(noStore).Get("/machines/connect", h.getMachineConnect)
		// External agent bridges authenticate exclusively with sbr_ tokens.
		r.With(noStore).Get("/bridges/connect", h.getBridgeConnect)
		r.With(noStore).Post("/bridges/catalog", h.postBridgeCatalog)
		r.With(noStore).Post("/bridges/sync", h.postBridgeSync)
		r.With(noStore).Post("/bridges/events", h.postBridgeEvents)

		// The bearer routes whose answer is itself a secret. noStore
		// wraps the bearer check, so its 401 is not stored either.
		r.Group(func(r chi.Router) {
			r.Use(noStore, h.requireAuth)
			// The owner's recovery export: the repository directory as of
			// one committed point, as a tar (decision 0069).
			r.Get(exportRoute, h.getExport)
			// The browser reviews and confirms under its own bearer.
			r.Post("/oauth/start", h.postOAuthStart)
			r.Post("/oauth/consent", h.postOAuthConsent)
			r.Post("/mcp/servers/{id}/oauth/start", h.postMCPOAuthStart)
			r.Post("/machines/{provider}/token", h.postMachineToken)
			r.Post("/bridges/{id}/token", h.postBridgeToken)
			// A live speech session: its answer is the vendor's credential
			// (speech.go).
			r.Post(speechSessionsRoute, h.postSpeechSession)
		})

		r.Group(func(r chi.Router) {
			r.Use(h.requireAuth)
			// The operator defaults read (operatordefaults.go): the owner's,
			// and a full-access app token's, never a scoped one's.
			r.Get(operatorDefaultsRoute, h.getOperatorDefaults)
			// Speech to text on the operator's keys (speech.go): the owner's,
			// and a full-access app token's, never a scoped one's.
			r.Get(speechRoute, h.getSpeech)
			r.Post(speechTranscriptionsRoute, h.postSpeechTranscription)
			// The image proxy (images.go): the owner's alone, because it
			// fetches any public address and no scope names one.
			r.Get(imagesRoute, h.getImage)
			// Curated MCP server presets and live discovery refresh.
			r.Get("/mcp/presets", h.getMCPPresets)
			r.Post("/mcp/servers/{id}/refresh", h.postMCPServerRefresh)
			r.Post("/machines/{provider}/connect", h.postMachineConnect)
			r.Post("/environments/{id}/prepare", h.postEnvironmentPrepare)
			r.Post("/"+llmPackage+"/task/{id}/close", h.postWorkspaceClose)
		})

		r.Group(func(r chi.Router) {
			r.Use(h.requireAuthAllowingApps)
			// THE SCOPED SURFACE (decision 0194): the only routes an app's
			// token reaches, each held to its scopes by the scopedDataset the
			// bearer check hands it. Every other route sits behind
			// requireAuth, which refuses that token before its handler runs.
			//
			// THE RECORDS ROUTE: every list, the ranked read and the tail, one
			// grammar (records.go); and the body-addressed create.
			r.With(compressJSON).Get(recordsRoute, h.getRecords)
			r.Post(recordsRoute, h.postRecords)
			// One- or two-hop temporally filtered subgraph query (neighborhood.go).
			r.Post(neighborhoodRoute, h.postNeighborhood)
			// What an install asks before it takes pushes, the badge a push
			// sets and what a push's event id names (push.go): each for the
			// asking token alone.
			r.Get(pushKeyRoute, h.getPushKey)
			r.Get(pushBadgeRoute, h.getPushBadge)
			r.Get(pushEventsRoute, h.getPushEvent)
			// The repository's unit graph, and one conversion through it
			// (units.go).
			r.With(compressJSON).Get(unitsRoute, h.getUnits)
			r.Get(unitsConvertRoute, h.getUnitsConvert)
			// The change feed: an app's token reaches its live tail alone,
			// held to the records it reads (watch.go, decision 0195).
			r.Get("/changes", h.getChanges)
			// Chat with an agent and reach its running turn: an app's token
			// reaches them for the agents its `agents:` scopes name, and
			// never the call API beside them (decision 0195). Five segments,
			// so the record path below never shadows them.
			r.Post("/"+corePackage+"/agent/{name}/chat", h.postAgentChat)
			r.Get("/"+llmPackage+"/thread/{id}/events", h.getThreadEvents)
			r.Post("/"+llmPackage+"/thread/{id}/stop", h.postThreadStop)
			r.Post("/"+llmPackage+"/thread/{id}/continue", h.postThreadContinue)
			r.Get("/voice", h.getVoiceCapabilities)
			r.With(noStore).Post("/voice/tickets", h.postVoiceTicket)
			// A webhook's parked deliveries, for the trigger an app's
			// `webhook:` scope names (docs/plans/app-setup.md); the rest
			// of the trigger verbs are the owner's (mountTriggerVerbs).
			r.Get("/"+corePackage+"/trigger/{id}/parked", h.getTriggerParked)
			// Storing a blob, for a token that writes a kind declaring a
			// blob-ref property (scopedDataset.PutBlob), and reading one a
			// record the token reads names (scopedDataset.GetBlob, decision
			// 0219). A blob's manifest is an ordinary `blob` record under
			// /substrate.reamde.dev/core/blob.
			r.Put("/blobs", h.putBlob)
			r.Put("/blobs/{digest}", h.putBlob)
			r.Get("/blobs/{digest}", h.getBlob)
			// The callable invocation API: manual invoke with arbitrary
			// input. An app's token calls the functions its `call:` scopes
			// name (scopedDataset.CallFunction, decision 0219). Five
			// segments, so the record path below never shadows it.
			r.Post("/"+corePackage+"/function/{name}/call", h.postFunctionCall)
			// Traits as host-recognized interfaces: the kinds implementing one,
			// each with its declaration. Their records are `GET
			// /records?filter={"implements": …}`. An app's token is answered
			// the implementors its grant reaches (scopedDataset), so an app
			// over every kind with a status learns them without reading every
			// declaration (docs/plans/tasks-sources.md). Five segments.
			r.With(compressJSON).Get("/"+corePackage+"/trait/{id}/implementors", h.getTraitImplementors)
			// Whether an app is still set up, asked with its own token
			// (appsetup.go). The static segment wins over the owner's
			// /authorizations/{request} below, whichever group holds it.
			r.With(noStore).Post("/authorizations/check", h.postAuthorizationCheck)
			// The vocabulary apply, for an app that keeps its own package's
			// declarations under a `declare:` scope (decision 0203): the
			// scoped dataset admits that package's documents alone, and the
			// owner's token takes it whole.
			r.Post("/vocabulary/apply", h.applyVocabulary)

			// THE RECORD PATH. It IS the record's reference: the kind's three
			// segments ({authority}/{package}/{kind}, decisions 0042, 0047) and
			// the id. Nothing binds a shorter path: there is no collection
			// route (every list is /records), so an unknown word answers the
			// router's JSON 404 and a wrong method on a reserved word its JSON
			// 405, never the console's index.html.
			r.With(compressJSON).Get("/{a1}/{a2}/{a3}/{a4}", h.getResource)
			r.Put("/{a1}/{a2}/{a3}/{a4}", h.putResource)
			r.Patch("/{a1}/{a2}/{a3}/{a4}", h.patchResource)
			r.Delete("/{a1}/{a2}/{a3}/{a4}", h.deleteResource)
			// The two actions on a record's marks (decision 0284). Five
			// segments, so the record path above never shadows them.
			r.Post("/{a1}/{a2}/{a3}/{a4}/pin", h.postPin)
			r.Post("/{a1}/{a2}/{a3}/{a4}/release", h.postRelease)
		})

		r.Group(func(r chi.Router) {
			r.Use(h.requireVoiceWSAuth)
			r.Get("/"+corePackage+"/agent/{name}/voice", h.wsAgentVoice)
			r.Get("/voice/control", h.wsVoiceControl)
		})

		r.Group(func(r chi.Router) {
			r.Use(h.requireAuth)
			// The approval page's three calls: an app's token never
			// approves scopes, its own or another app's (authorize.go).
			// An approval's answer carries a code, so none of the three may be
			// stored.
			r.With(noStore).Get("/authorizations/{request}", h.getAuthorization)
			r.With(noStore).Post("/authorizations/{request}", h.postAuthorization)
			r.With(noStore).Delete("/authorizations/{request}", h.deleteAuthorization)
			// Forgetting a record's history is an admin's (decision 0306).
			// Five segments, so the record path never shadows it.
			r.Post("/{a1}/{a2}/{a3}/{a4}/forget", h.postForget)

			// NON-RECORD ENDPOINTS, at the version root. Each is repository-wide
			// and names no kind, so it leaves the kind namespace entirely: a
			// two-segment kind reference can never collide with a one-segment
			// reserved word, which is what lets them drop their authority prefix
			// without a separator, and it keeps the
			// `substrate.reamde.dev/core/recordmerge` and `/recordsplit`
			// kinds reachable while merge and split sit here (#202).

			// The batch vocabulary verb (a declaration is a record): every
			// document admitted or none, one transaction, activation on commit.
			// It stays distinct because a batch of declarations is not record
			// data and the vocabulary apply admission is not the generic write path.
			// It is on the owner's surface; the scoped surface takes the same
			// route for an app's `declare:` scope alone (decision 0203).
			// The apply's preview: the guard lines it would refuse on and the
			// conversion plan it would run, with the hash and changelog head a
			// lossy plan's confirmation names (decision 0067). Writes nothing.
			r.Post("/vocabulary/plan", h.planVocabulary)
			// The owner's one way to make a package an app keeps under its
			// `declare:` scope their own (decision 0205).
			r.Post("/vocabulary/takeover", h.takeOverPackage)
			// The boot upgrade's preview: what this binary would move in the
			// shipped packages here, and the guard lines it refused on.
			r.Get("/vocabulary/upgrade", h.getVocabularyUpgrade)
			r.With(noStore).Get("/vocabulary/progress", h.getVocabularyProgress)
			// How long each kind's history is kept here: declared, overridden
			// and in effect (decision 0282). An override is a record of
			// `core/retention`, written through the records routes.
			r.Get("/retention", h.getRetention)
			// Merge joins two records of one kind; split reverses a merge.
			// Creating the command record performs the operation, so these are
			// actions, not the recordmerge/recordsplit collections.
			r.Post("/merge", h.postMerges)
			r.Post("/split", h.postSplits)
			// A person makes one of their own secrets out of a value a record
			// holds, or as a new key pair (decision 0360).
			r.Post("/secrets/move", h.postSecretMove)
			r.Post("/secrets/ssh-key", h.postSecretSSHKey)
			// The catalog: the bundle closures shipped in the binary and the
			// packages authority documents publish. List and detail are
			// repository reads (installed reflects this repository); `add` is
			// the owner's one write, applying the closure through the same
			// vocabulary-apply admission path. Who keeps the package decides
			// where it lands (decision record 0258): a published package under
			// the authority that publishes it, a sample under this
			// repository's own authority.
			r.Get("/catalog", h.getCatalog)
			r.Get("/catalog/{id}", h.getCatalogItem)
			r.Post("/catalog/{id}/add", h.postCatalogAdd)
			// Domain verification (decision 0208): the record to publish,
			// and the check that stamps the repository record verified.
			r.Post(domainRoute, h.postDomain)
			r.Post(domainVerifyRoute, h.postDomainVerify)
			// Publishing (decision record 0289): the owner moves a package
			// out of `~` to an authority it proved, and releases it.
			r.Post(publishRoute, h.postPublish)
			r.Post(releaseRoute, h.postPackageRelease)
			r.Get(releasesRoute, h.getReleases)

			// CORE-RECORD ACTIONS AND SUB-RESOURCES. An ACTION hangs one level
			// below the record ({name}/call, {id}/bind), where no id can sit, so
			// a record whose id is `call` or `bind` stays addressable. A
			// COLLECTION-level verb (`bundle/status`, `trigger/status`) does sit
			// where an id would, so it shadows a record with that id — but the
			// bundle and trigger kinds are system-managed and refuse a generic
			// write, so no unreadable row can land there.
			//
			// Trigger delivery bookkeeping: status is computed, a replay is a
			// cursor reset, a run is one synthesized delivery, a wake is an
			// immediate scan. Triggers are substrate.reamde.dev/core records, so
			// the verbs live at that record.
			h.mountTriggerVerbs(r, corePackage)
			// Cross-kind, so at the version root like /records: one row per
			// record of any kind binding the core `sync` trait.
			r.Get("/sync/status", h.getSyncStatus)
			// Bundle status is computed; enable/disable, uninstall and purge are
			// runtime STATE the substrate owns, reached by a PATCH of the bundle
			// record (patchBundleLifecycle) rather than verbs. `bind` resolves
			// an input to a record and is not a lifecycle state, so it stays a
			// sub-path.
			bundle := "/" + corePackage + "/bundle"
			r.Get(bundle+"/status", h.getBundleStatuses)
			r.Get(bundle+"/{id}/status", h.getBundleStatus)
			r.Post(bundle+"/{id}/bind", h.postBundleBind)
			// The agent call API. Chat, the one loop streaming, and the
			// thread routes that reach a detached turn again (decision
			// 0169) sit on the scoped surface above, with the function call.
			r.Post("/"+corePackage+"/agent/{name}/call", h.postAgentCall)
		})
	}
}

// assetPrefix is where the console's build puts every content-hashed file, so
// it is both the one URL space that may be cached forever and the one that must
// never fall back to index.html.
const assetPrefix = "/assets/"

// assetExts are the extensions a MISSING path outside /assets/ must still 404
// on: the browser asked for code, and HTML is not a worse-shaped answer to that
// but an unrelated one ("'text/html' is not a valid JavaScript MIME type"
// instead of "404"). The set is deliberately narrow, both ways. A console
// route's last segment legitimately carries a dot (a kind reference,
// `/kinds/samples.substrate.reamde.dev/people`), so a dot on its own may never be read
// as an extension; and a non-API path that ends `.json` is served to the
// console today (a wrong METHOD on `/.well-known/substrate/server.json` falls
// through here), so nothing but code belongs in the set.
var assetExts = map[string]bool{
	".js": true, ".mjs": true, ".cjs": true, ".css": true,
	".map": true, ".wasm": true,
}

const (
	// cacheImmutable is for the content-hashed files alone: the URL names that
	// exact body, so a new build is a new URL rather than a changed one.
	cacheImmutable = "public, max-age=31536000, immutable"
	// cacheNever is for index.html and every fallback of it. `no-cache` alone is
	// not enough: it still permits a CONDITIONAL reuse, and ServeFile's
	// Last-Modified has one-second resolution, so an index.html replaced within
	// the same second answers 304 and the tab keeps the dead chunk names this
	// handler exists to stop serving.
	cacheNever = "no-store, no-cache"
)

// spaHandler serves the built web app: a real file as itself, and any other
// path as index.html so client-side routes deep-link. A non-nil shell rewrites
// index.html on every serve of it, the fallbacks included.
//
// A path that names a static asset is the ONE thing the fallback does not
// cover. A tab left open across a rebuild asks for the chunk hashes it was
// built with, and those files are gone: answering them with index.html turns a
// plain 404 into a MIME-type parse error the app cannot report on.
func spaHandler(dir string, shell func([]byte) []byte) http.HandlerFunc {
	root := filepath.Clean(dir)
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	index := filepath.Join(root, "index.html")
	gz := newGzipAssets()
	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		// index.html names the current chunk hashes, so a stored copy is a tab
		// that cannot learn about a deploy.
		w.Header().Set("Cache-Control", cacheNever)
		if shell == nil {
			http.ServeFile(w, r, index)
			return
		}
		f, err := os.Open(index)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		raw, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, "reading the console", http.StatusInternalServerError)
			return
		}
		http.ServeContent(w, r, "index.html", info.ModTime(), bytes.NewReader(shell(raw)))
	}
	return func(w http.ResponseWriter, r *http.Request) {
		// A URL path never legitimately carries a backslash, and path.Clean does
		// not read one as a separator: left in, it reaches filepath as one on the
		// platforms where it IS one, and `/..\..\x.js` walks out of the directory
		// before the cleaning below has seen a thing.
		if strings.Contains(r.URL.Path, `\`) {
			http.NotFound(w, r)
			return
		}
		// ONE canonical path for both the stat and the serve. The two used to
		// disagree (a cleaned filesystem path decided, the raw URL was served),
		// and disagreeing decisions is how a handler answers about one file
		// while serving another.
		rel := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		// Confinement is checked BEFORE the stat, not left to ServeFile: an
		// answer that differs for a file outside the directory is an existence
		// oracle over the whole filesystem even when no byte of it is served.
		// filepath.IsLocal is the guard the scanner also credits, and only on
		// the very value that reaches the join and with no other branch around
		// it: the cleaned relative path may not escape, be absolute, or be empty.
		if rel == "/" {
			serveIndex(w, r)
			return
		}
		name := strings.TrimPrefix(rel, "/")
		if !filepath.IsLocal(name) {
			http.NotFound(w, r)
			return
		}
		file := filepath.Join(root, filepath.FromSlash(name))
		if file != root && !strings.HasPrefix(file, root+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(file)
		switch {
		case err == nil && !info.IsDir() && file == index:
			serveIndex(w, r)
		case err == nil && !info.IsDir():
			if strings.HasPrefix(rel, assetPrefix) {
				w.Header().Set("Cache-Control", cacheImmutable)
				if gz.serve(w, r, file, info) {
					return
				}
			} else {
				w.Header().Set("Cache-Control", cacheNever)
			}
			http.ServeFile(w, r, file)
		case strings.HasPrefix(rel, assetPrefix) || assetExts[strings.ToLower(path.Ext(rel))]:
			http.NotFound(w, r)
		default:
			serveIndex(w, r)
		}
	}
}

// gzipExts are the asset types worth compressing: text a browser parses.
// Fonts and images are compressed formats already. Each has a type in Go's
// own table, because a gzip body cannot be sniffed for one.
var gzipExts = map[string]bool{
	".js": true, ".mjs": true, ".css": true,
	".svg": true, ".json": true, ".wasm": true,
}

const (
	// gzipMaxFile is the largest asset compressed. The console's biggest
	// chunk is about 2 MB; a file far past that is not a console asset worth
	// holding in memory twice.
	gzipMaxFile = 16 << 20
	// gzipMaxHeld bounds the compressed copies held at once. A rebuild under
	// a running server mints new chunk names and the old copies are never
	// asked for again, so past the bound every held copy is dropped and the
	// live names are compressed afresh.
	gzipMaxHeld = 64 << 20
)

// gzipAssets serves a gzip copy of the console's content-hashed assets,
// compressed once per file and held in memory. It is not middleware: the
// watch and chat streams flush per event and must reach the client as they
// are written, and index.html is small and never cached.
type gzipAssets struct {
	mu   sync.Mutex
	held map[string]*gzipAsset
	// size is the sum of every held asset's counted bytes.
	size int
	// compress and maxHeld are gzipFile and gzipMaxHeld; a test swaps them.
	compress func(file string, info os.FileInfo) ([]byte, error)
	maxHeld  int
}

// gzipAsset is one file's compressed copy, keyed by the stat it was read
// under so a file replaced in place is compressed again. done closes once
// body and err are set: every request that arrives meanwhile waits on the one
// compression rather than reading and compressing the file again, so a burst
// of cold requests costs one copy of the file, not one per request. A nil
// body is a file gzip did not shrink.
type gzipAsset struct {
	modTime time.Time
	size    int64
	done    chan struct{}
	body    []byte
	err     error
	// counted is what this asset adds to gzipAssets.size, under its mu. The
	// compressing request alone writes body, and only before done closes, so
	// nothing else may read body without waiting on done.
	counted int
}

func newGzipAssets() *gzipAssets {
	return &gzipAssets{held: map[string]*gzipAsset{}, compress: gzipFile, maxHeld: gzipMaxHeld}
}

// serve answers r with the gzip copy of file when the client accepts gzip
// and reports whether it did; on false the caller serves the file as it is.
func (g *gzipAssets) serve(w http.ResponseWriter, r *http.Request, file string, info os.FileInfo) bool {
	// ServeFile refuses a URL path with a `..` segment; so does this, by
	// leaving the request to it.
	if slices.Contains(strings.Split(r.URL.Path, "/"), "..") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(file))
	ctype := mime.TypeByExtension(ext)
	if !gzipExts[ext] || ctype == "" || info.Size() > gzipMaxFile {
		return false
	}
	// Both answers carry Vary, so a shared cache never hands the compressed
	// body to a client that did not ask for it.
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(strings.Join(r.Header.Values("Accept-Encoding"), ",")) {
		return false
	}
	body, err := g.body(file, info)
	if err != nil || body == nil {
		return false
	}
	// Set before ServeContent, so it never sniffs the type off gzip bytes.
	w.Header().Set("Content-Type", ctype)
	// The copy is served whole. A range of it would be a range of gzip bytes,
	// and several ranges a multipart body under a gzip Content-Encoding no
	// client can decode; ignoring Range is always a valid answer, and a 200
	// with the whole body is what a browser asks a script for anyway.
	if r.Header.Get("Range") != "" {
		r = r.Clone(r.Context())
		r.Header.Del("Range")
		r.Header.Del("If-Range")
	}
	http.ServeContent(gzipBody{w}, r, file, info.ModTime(), bytes.NewReader(body))
	return true
}

// gzipBody marks ServeContent's 200 as the gzip copy, and only the 200: a
// 304 or a 412 carries no body, so a Content-Encoding there names bytes that
// never come. ServeContent sets the 200's Content-Length itself while
// Content-Encoding is still unset. It drops the Accept-Ranges ServeContent
// always sets, because the copy is served whole.
type gzipBody struct{ http.ResponseWriter }

func (w gzipBody) WriteHeader(code int) {
	w.Header().Del("Accept-Ranges")
	if code == http.StatusOK {
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.ResponseWriter.WriteHeader(code)
}

// body returns file's compressed copy, compressing it on the first request
// under this stat.
func (g *gzipAssets) body(file string, info os.FileInfo) ([]byte, error) {
	g.mu.Lock()
	held := g.held[file]
	if held != nil && held.size == info.Size() && held.modTime.Equal(info.ModTime()) {
		g.mu.Unlock()
		<-held.done
		return held.body, held.err
	}
	if held != nil {
		g.size -= held.counted
	}
	asset := &gzipAsset{modTime: info.ModTime(), size: info.Size(), done: make(chan struct{})}
	g.held[file] = asset
	g.mu.Unlock()

	func() {
		// Closed even if compress panics, so no waiter hangs on it.
		defer close(asset.done)
		asset.body, asset.err = g.compress(file, info)
	}()

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held[file] != asset {
		return asset.body, asset.err
	}
	if asset.err != nil {
		// A failed read is not remembered: the next request tries again.
		delete(g.held, file)
		return nil, asset.err
	}
	if g.size+len(asset.body) > g.maxHeld {
		// Drop every copy held. An asset still compressing counts nothing
		// yet and stays, so the requests waiting on it, and the next ones,
		// still share its one compression.
		for name, other := range g.held {
			if other.counted > 0 {
				delete(g.held, name)
			}
		}
		g.size = 0
	}
	asset.counted = len(asset.body)
	g.size += asset.counted
	return asset.body, nil
}

// errAssetChanged is a file that no longer matches the stat its request
// read: the copy would carry the old Last-Modified, so the request serves
// the file as it is now instead.
var errAssetChanged = errors.New("asset changed while it was compressed")

// gzipFile compresses one file, or answers nil when gzip does not shrink it.
// The bytes it reads must be the ones info describes, before and after the
// read, and no more than gzipMaxFile of them.
func gzipFile(file string, info os.FileInfo) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	same := func() bool {
		now, err := f.Stat()
		return err == nil && now.Size() == info.Size() && now.ModTime().Equal(info.ModTime())
	}
	if !same() {
		return nil, errAssetChanged
	}
	raw, err := io.ReadAll(io.LimitReader(f, gzipMaxFile+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() || !same() {
		return nil, errAssetChanged
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() >= len(raw) {
		return nil, nil
	}
	return buf.Bytes(), nil
}

// acceptsGzip reports whether an Accept-Encoding value admits gzip: named
// (or as x-gzip) with a non-zero weight, or else covered by a `*` with one
// (RFC 9110, section 12.5.3). A weight that does not parse admits nothing.
func acceptsGzip(header string) bool {
	gzipQ, anyQ := -1.0, -1.0
	for part := range strings.SplitSeq(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		q := 1.0
		for param := range strings.SplitSeq(params, ";") {
			key, value, ok := strings.Cut(param, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				f = 0
			}
			q = f
		}
		switch strings.ToLower(strings.TrimSpace(coding)) {
		case "gzip", "x-gzip":
			gzipQ = max(gzipQ, q)
		case "*":
			anyQ = max(anyQ, q)
		}
	}
	if gzipQ >= 0 {
		return gzipQ > 0
	}
	return anyQ > 0
}
