// substrate: the Substrate substrate service — one Postgres, ONE schema shared by
// every repository, the versioned REST resource API + the watch
// streams, and the background loops (GC sweep, embed queue drain, triggers,
// oauth), each running over every repository the control-plane table holds,
// and the flush of the indexes they share.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/api"
	"github.com/geoah/substrate/internal/authority"
	"github.com/geoah/substrate/internal/authorize"
	"github.com/geoah/substrate/internal/blobbytes"
	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/config"
	"github.com/geoah/substrate/internal/domains"
	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/machinelink"
	"github.com/geoah/substrate/internal/metrics"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/push"
	"github.com/geoah/substrate/internal/pushdispatch"
	"github.com/geoah/substrate/internal/site"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/kinds"
)

const (
	gcInterval = 5 * time.Minute
	// resumeInterval is the resolution sweep's cadence: the recovery path for
	// resumes a restart or a lost lease dropped, so a slow tick suffices —
	// the common case is delivered by the resolving transaction itself.
	resumeInterval = 2 * time.Minute
	// machinesInterval is how often the links to machines are settled with
	// their records. A write settles them at once.
	machinesInterval = 30 * time.Second
	embedInterval    = time.Minute
	embedBatch       = 64
	// embedTickBudget is how long one tick of the embed drain keeps taking
	// batches. A backlog (a provider named on a repository full of data, a
	// restore, a re-embed) then drains at the endpoint's speed instead of
	// embedBatch jobs a minute, and the tick ends before the next is due.
	embedTickBudget = 50 * time.Second
	oauthInterval   = time.Minute
	// indexFlushInterval is how long entries wait beside the GIN indexes. A
	// write that finds 4 MB of them moves them itself, and only a large
	// import writes that much in a few seconds.
	indexFlushInterval = 10 * time.Second
	// indexKeepInterval is how often the server looks whether an index of the
	// records is worth having now or no longer: how long a kind that grew
	// goes without its own. A look with nothing to do reads a few thousand
	// index entries.
	indexKeepInterval = 5 * time.Minute
	// indexKeepRetry is the pause after a pass that failed, which doubles up
	// to indexKeepRetryMax. An index that cannot be built fails no pass: it
	// has a pause of its own (engine indexRetry).
	indexKeepRetry    = time.Minute
	indexKeepRetryMax = time.Hour
	// triggerDispatchPasses caps the repository passes the dispatcher runs at
	// once. A pass takes a connection per statement or transaction and none
	// while a function body runs, but each pass has a runner process or a
	// transaction in flight most of the time, so a host with hundreds of
	// repositories must not run hundreds of passes side by side. A pass runs
	// its record triggers one at a time and its schedule triggers up to
	// SUBSTRATE_TRIGGER_LANE_WORKERS at once (decisions 0147 and 0150), and
	// every delivery of every pass holds one of the engine's
	// TriggerDeliverySlots, so the dispatcher runs at most sixteen runner
	// processes and sixteen transactions, as eight passes of two lanes did.
	triggerDispatchPasses = 8
)

func main() {
	// slog's built-in default prints a message unquoted through the stdlib
	// log package, so a quoting handler is in place before anything can log.
	// setupLogger replaces it once the configured level is known.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	// FIRST, before anything reads configuration or opens a connection: every
	// moment between execve and this call is a moment a same-uid process can
	// read this one's environment, and the environment is where the credential
	// key and the database URL are. The window cannot be closed entirely,
	// there is always some: only made as small as a Go program can make it.
	if err := hideProcess(); err != nil {
		slog.Error("fatal", "error", logSafeError(err))
		os.Exit(1)
	}

	if err := run(); err != nil {
		slog.Error("fatal", "error", logSafeError(err))
		os.Exit(1)
	}
}

// logSafeError renders a fatal error into a log line without letting the value
// that caused it forge one. Everything this binary fails on carries something
// somebody typed (a DSN, an invite code, a repository name read back from the
// store), and a control character in any of them would end the line and start a
// second, so they are stripped and the text is capped. It is the engine's
// logSafeID rule (internal/engine/triggers.go) applied to prose: an error is
// not an id, so the text is kept and repaired rather than discarded.
func logSafeError(err error) string {
	if err == nil {
		return ""
	}
	const maxLen = 2000
	var b strings.Builder
	for _, r := range err.Error() {
		if b.Len() >= maxLen {
			break
		}
		if r < 0x20 || r == 0x7f {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	setupLogger(cfg.LogLevel, cfg.LogFormat)
	reportSandbox()
	reportTrust()
	reportEgressAllow()

	// Before anything opens: the credential key unwraps every repository's
	// DEK, so a host without valid key material may not boot.
	if err := cfg.Validate(); err != nil {
		return err
	}
	// The bind is decided here, before the boot, though the socket opens
	// after it: a refused address must not wait out minutes of migrations and
	// imports to say so.
	if _, err := cfg.ListenAddress(); err != nil {
		return err
	}
	// The site directory is read once, here, for the same reason: a typo in
	// site.yaml is a refusal in the first second, not after the boot.
	siteDir, err := site.Load(cfg.SiteDir)
	if err != nil {
		return fmt.Errorf("SUBSTRATE_SITE_DIR: %w", err)
	}
	if siteDir != nil {
		slog.Info("serving the site directory", "prefix", site.URLPrefix, "dir", siteDir.Dir(), "name", siteDir.Info().Name)
	}
	// The operator defaults file the same way, and before the boot: a missing
	// key file is a refusal in the first second. It holds key references, so
	// it may not sit in the site directory, which is served.
	operatorDefaults, err := loadOperatorDefaults(cfg.OperatorDefaults, cfg.SiteDir)
	if err != nil {
		return fmt.Errorf("SUBSTRATE_OPERATOR_DEFAULTS: %w", err)
	}

	// The catalog before the engine: the operator's install list runs
	// through it at registration and at a repository's open, and a file
	// naming a package the binary does not ship is a refusal at boot.
	//
	// BOTH SHIPPED TREES: the provider packages under kinds/ and the sample
	// packages under samples/. A catalog built from one of them serves half
	// the shipped set and 404s every install of the other.
	authorityDocs, err := cfg.AuthorityDocs()
	if err != nil {
		return err
	}
	if err := authority.CheckLocalDocuments(authorityDocs); err != nil {
		return fmt.Errorf("SUBSTRATE_INSECURE_AUTHORITY_DOCS: %w", err)
	}
	for authority, path := range authorityDocs {
		// Loud, and at boot: this file, not the authority's DNS, decides
		// which apps read as its.
		slog.Warn("SUBSTRATE_INSECURE_AUTHORITY_DOCS is set: the server trusts this file in place of DNS for this authority",
			"authority", authority, "path", path)
	}
	resolver := domains.NewResolver(cfg.DNSResolver)
	reader := authority.NewReader(authority.Options{LocalDocuments: authorityDocs, Resolver: resolver})
	cat, err := catalog.LoadWithReader(reader, kinds.SeedPackages, catalog.Shipped()...)
	if err != nil {
		return err
	}
	for _, warn := range cat.Warnings() {
		slog.Warn("catalog: dropped a shipped bundle directory", "detail", warn)
	}
	if err := operatorDefaults.CheckPackages(func(id string) bool {
		b, ok := cat.ByID(id)
		return ok && b.KeptBy == substrate.KeptByPublisher
	}); err != nil {
		return fmt.Errorf("SUBSTRATE_OPERATOR_DEFAULTS: %w", err)
	}
	slog.Info("catalog loaded", "bundles", len(cat.Bundles()))

	ctx, cancelCause := context.WithCancelCause(context.Background())
	cancel := func() { cancelCause(nil) }
	defer cancel()

	// SIGNALS ARE HEARD FROM HERE, not from the listener on. engine.Open runs
	// the boot check, and a boot that imports a long repository directory
	// takes minutes; a SIGTERM left to its default action ends the import
	// with nothing in the log, and the next boot's "resuming an interrupted
	// import" has no cause beside it. The first signal during the boot
	// cancels it, logged, so the boot check names the repository it stopped
	// on; a second one takes the default action, for a boot that does not
	// return promptly.
	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)
	booted := make(chan struct{})
	go func() {
		select {
		case sig := <-stopCh:
			signal.Stop(stopCh)
			slog.Warn("boot interrupted before the listener was up; the next boot resumes it",
				"signal", sig.String(), "action", "interrupted")
			cancelCause(fmt.Errorf("signal %s", sig))
		case <-booted:
		}
	}()
	go bootHeartbeat(slog.Default(), booted, bootHeartbeatEvery)

	// There is no embedder here, and no LLM gateway either. Both are a
	// REPOSITORY's data: an llm/provider row names the endpoint, the key and
	// (for embeddings) the model, and the engine resolves it per repository
	// per pass. The process holds no key that could reach a
	// repository-chosen endpoint.

	// Where blob bytes live: under the data root, in each repository's own
	// directory, beside everything else that repository needs to come back.
	// There is nothing to configure, because there is one backend.
	blobs, err := blobbytes.NewFS(cfg.Data.Root)
	if err != nil {
		return err
	}

	// Before the engine opens: the boot's own writes are counted, and their
	// labels follow the policy. The config already held the key to 32 bytes
	// of base64.
	credKey, _ := base64.StdEncoding.DecodeString(cfg.CredentialKey)
	metrics.SetUsageLabels(cfg.MetricsAnonymize, credKey)

	agentPrograms := machine.NewPrograms(cfg.AgentDir)
	if len(agentPrograms.Systems()) == 0 {
		slog.Info("no builds of the agent in SUBSTRATE_AGENT_DIR: this server cannot install it on a machine", "dir", cfg.AgentDir)
	}
	opts := []engine.Option{
		engine.WithKindsFS(kinds.Seed()),
		engine.WithDataRoot(cfg.Data.Root),
		engine.WithCredentialKey(cfg.CredentialKey),
		engine.WithBlobStore(blobs),
		engine.WithConversionCeiling(cfg.ConversionCeiling),
		engine.WithArchiveBytesPerSecond(cfg.ArchiveBytesPerSecond),
		engine.WithRepositoryConnections(cfg.RepositoryConnections),
		engine.WithOrphanCollection(cfg.OrphanGrace),
		engine.WithTokenMaxAge(cfg.TokenMaxAge),
		engine.WithSchedulePermissions(cfg.SchedulePermissions == "enforce"),
		engine.WithTriggerLaneWorkers(cfg.TriggerLaneWorkers),
		engine.WithRequiredWebhookAuth(cfg.RequireWebhookAuth),
		engine.WithChatTurnsPerPerson(cfg.ChatTurnsPerPerson),
		engine.WithHealthFailingAfter(cfg.HealthFailingAfter),
		engine.WithMachineDialer(machinelink.Dialer(egress.Transport().DialContext, agentPrograms.Program)),
	}
	// Push (docs/plans/push.md): the dispatcher is the engine's sink, and is
	// handed the service once it is open. Off, the engine has no sink and
	// hands out nothing.
	var pushes *pushdispatch.Dispatcher
	if cfg.Push {
		pushes = pushdispatch.New(pushdispatch.Options{
			View: func(ctx context.Context, whole substrate.Dataset, tok substrate.TokenInfo) (pushdispatch.View, error) {
				return api.NewTokenView(ctx, whole, tok)
			},
			Documents: reader,
			Sender:    push.New(push.Options{}),
			Log:       slog.Default(),
		})
		opts = append(opts, engine.WithPushSink(pushes))
	} else {
		slog.Info("SUBSTRATE_PUSH is false: this server sends no pushes")
	}
	// The archive (decision 0262): a store the server copies each repository
	// to after its writes commit. Opening it makes no request, so a store
	// that cannot be reached delays the archive and never the boot.
	archiveStore, err := cfg.Archive.Store(cfg.Data.Root)
	if err != nil {
		return err
	}
	if archiveStore == nil {
		slog.Warn("the archive is off (SUBSTRATE_ARCHIVE=off): a repository is in Postgres alone, so back Postgres up")
		opts = append(opts, engine.WithArchive(nil))
	} else {
		slog.Info("archiving each repository", "store", archiveStore.String(), "interval", cfg.Archive.Interval)
		opts = append(opts, engine.WithArchive(archiveStore), engine.WithArchiveInterval(cfg.Archive.Interval))
	}
	// The compaction pass (decision 0300): entries past their kind's
	// retention become each record's state entry. A deletion is forgotten,
	// which moves the repository's horizon, only where
	// SUBSTRATE_DELETIONS_KEPT sets how long it is kept (decision 0334).
	every, err := cfg.Compaction.Every()
	if err != nil {
		return err
	}
	if every == 0 {
		slog.Info("the compaction pass is off (SUBSTRATE_COMPACTION_INTERVAL=off): history only grows")
		opts = append(opts, engine.WithCompactionInterval(-1))
	} else {
		opts = append(opts, engine.WithCompactionInterval(every), engine.WithDeletionsKept(cfg.Compaction.DeletionsKept))
		if cfg.Compaction.DeletionsKept > 0 {
			slog.Info("the compaction pass forgets a deleted record's history once its deletion is older than SUBSTRATE_DELETIONS_KEPT", "kept", cfg.Compaction.DeletionsKept)
		}
	}
	if cfg.OrphanGrace > 0 {
		// Loud, and at boot: this deployment DELETES records the sweep finds
		// orphaned, and the window is the only thing between a connector
		// outage and the collection.
		slog.Warn("orphan collection is on: the gc sweep tombstones a mapping target whose sources have all been gone for this long",
			"grace", cfg.OrphanGrace)
	}
	if cfg.WorkspaceGitHub != "" {
		opt, err := engine.WithWorkspaceGitHub(cfg.WorkspaceGitHub)
		if err != nil {
			return err
		}
		opts = append(opts, opt)
	}
	if opt := oauthOption(cfg); opt != nil {
		opts = append(opts, opt)
	}
	if cfg.PublicURL != "" {
		opts = append(opts, engine.WithPublicURL(cfg.PublicURL))
	}
	if cfg.RequireTOTP {
		opts = append(opts, engine.WithRequiredTOTP())
	}
	if cfg.InsecureDisableTOTP {
		// Loud, and at boot: from here on a password is the whole credential.
		slog.Warn("SUBSTRATE_INSECURE_DISABLE_TOTP is set: the second factor is NOT verified — local development only")
		opts = append(opts, engine.WithInsecureDisableTOTP())
	}
	opts = append(opts, engine.WithOutsideCode(cfg.OutsideCode, cfg.InsecureUnconfinedOutsideCode))
	if cfg.InsecureUnconfinedOutsideCode {
		slog.Warn("SUBSTRATE_INSECURE_UNCONFINED_OUTSIDE_CODE is set: outside code may run without sandbox confinement")
	}
	if operatorDefaults != nil {
		// The site's name is how a refusal and the console name the operator.
		name := ""
		if siteDir != nil {
			name = siteDir.Info().Name
		}
		opts = append(opts, engine.WithOperatorDefaults(operatorDefaults, name))
		opts = append(opts, engine.WithOperatorInstaller(func(ctx context.Context, ds substrate.Dataset, pkg string) error {
			return cat.SeedInstall(ctx, ds, pkg)
		}))
	}
	if listed := config.SplitRepositoryList(cfg.ImportWithoutSecrets); len(listed) > 0 {
		slog.Warn("SUBSTRATE_IMPORT_WITHOUT_SECRETS is set: a listed repository this host's key does not open is restored without its secrets", "repositories", strings.Join(listed, ","))
		opts = append(opts, engine.WithImportWithoutSecrets(listed...))
	}
	if cfg.InsecureAllowForeignPackages {
		slog.Warn("SUBSTRATE_INSECURE_ALLOW_FOREIGN_PACKAGES is set: a token may declare packages under any authority; local development only")
		opts = append(opts, engine.WithInsecureForeignPackages(true))
	}
	// loops counts the background loops and the dispatcher's passes; its
	// barrier is below.
	var loops sync.WaitGroup
	// A commit asks the dispatcher for a pass, so the engine is given it and
	// it is handed the service once that is open.
	dispatcher := newTriggerDispatcher(nil, &loops)
	opts = append(opts, engine.WithTriggerWork(dispatcher.ask))
	svc, err := engine.Open(ctx, cfg.DatabaseURL, opts...)
	close(booted)
	if err != nil {
		if ctx.Err() != nil {
			// The signal above, already logged: a shutdown, not a fault.
			return nil
		}
		return err
	}
	defer func() { _ = svc.Close() }()
	if pushes != nil {
		pushes.Start(svc)
		defer pushes.Close()
	}

	// The loops share the service, so shutdown has an ORDER: cancel, then wait
	// for every pass in flight to return, and only THEN let the deferred
	// svc.Close() run. Closing under a running pass would pull the pools out
	// from under a transaction — a torn write on the way out, on the one path
	// nobody watches. This defer is the barrier: registered AFTER the Close
	// defer so it runs BEFORE it, and it cancels first itself, because a
	// listener error returns with the loops still live and a Wait on them would
	// hang the exit.
	//
	// This barrier covers the TICKER loops only. The engine's own detached
	// tasks — the judge, a notified thread's resume, the open-time function
	// warm — are counted by the service and drained inside svc.Close(), which
	// is why they are not added here.
	defer func() {
		cancel()
		loops.Wait()
	}()
	start := func(name string, every time.Duration, fn func(context.Context)) {
		loops.Add(1)
		go func() {
			defer loops.Done()
			loop(ctx, name, every, fn)
		}()
	}
	start("gc sweep", gcInterval, func(ctx context.Context) { sweepGC(ctx, svc) })
	start("oauth maintenance", oauthInterval, func(ctx context.Context) { maintainOAuth(ctx, svc) })
	loops.Go(func() {
		// Machines come back at once after a boot, so the first pass does too.
		machines := func(ctx context.Context) { keepMachines(ctx, svc) }
		pass(ctx, "machines", machines)
		loop(ctx, "machines", machinesInterval, machines)
	})
	start("resolution sweep", resumeInterval, func(ctx context.Context) { sweepResolutions(ctx, svc) })
	// The dispatcher's per-repository passes outlive the tick that started
	// them, so they are counted on the same barrier as the loops.
	// The tick is SUBSTRATE_TRIGGER_INTERVAL (5s unless set). A record write
	// asks for its delivery and waits for the tick only where the ask is lost.
	dispatcher.svc = svc
	loops.Go(func() { dispatcher.run(ctx, cfg.TriggerInterval) })
	// The drain runs unconditionally: whether a repository embeds is its own
	// row's answer, given fresh on every pass, so a provider written after
	// boot starts draining without a restart.
	start("embed queue", embedInterval, func(ctx context.Context) { drainEmbeds(ctx, svc) })
	start("index flush", indexFlushInterval, newIndexFlush(svc))
	loops.Go(func() { keepIndexes(ctx, svc, indexKeepInterval, indexKeepRetry) })

	loops.Add(1)
	go func() {
		defer loops.Done()
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			refreshPublishers(ctx, svc, cat)
			timer.Reset(24 * time.Hour)
		}
	}()

	if cfg.Registration == "closed" {
		slog.Info("registration is closed")
	} else if cfg.InviteCode == "" {
		// Loud, and at boot: anyone who can reach this port may create a user.
		slog.Warn("no SUBSTRATE_INVITE_CODE: registration asks for no invite code — set one before anyone else can reach this substrate")
	}
	// Closed by the server's shutdown (newServer), so the streams it would
	// otherwise wait on end first.
	draining := make(chan struct{})
	apiCfg := api.Config{
		Service:          svc,
		WebDir:           cfg.WebDir,
		Releases:         api.ReadReleaseNotes(cfg.WebDir),
		Site:             siteDir,
		Catalog:          cat,
		ConsoleURL:       cfg.ConsoleURL,
		OAuthCallbackURL: cfg.OAuthCallbackURL,
		PublicURL:        cfg.PublicURL,
		AgentPrograms:    agentPrograms,
		OperatorDefaults: operatorDefaults != nil,
		PushOff:          !cfg.Push,
		PushDocuments:    reader,
		Publishers:       authorize.NewVerifier(authorize.PublisherOptions{Reader: reader}),
		DomainResolver:   resolver,
		Metrics:          cfg.Metrics,
		Draining:         draining,
		Machines:         machinelink.Accept,

		RequireWebhookAuth: cfg.RequireWebhookAuth,
		InviteCode:         cfg.InviteCode,
		RegistrationClosed: cfg.Registration == "closed",

		RequestsPerPerson:     cfg.RequestsPerPerson,
		RequestBurstPerPerson: cfg.RequestBurstPerPerson,
	}
	if err := configureClientLimits(slog.Default(), cfg, &apiCfg); err != nil {
		return err
	}
	handler := api.New(apiCfg)
	if cfg.Metrics {
		// Loud, and at boot, like the other doors: this port answers /metrics
		// with no token, and only the deployment keeps it off the internet.
		slog.Info("SUBSTRATE_METRICS is set: /metrics is served unauthenticated — keep the path off the ingress")
	}
	ln, err := listen(cfg)
	if err != nil {
		return err
	}
	return serve(ctx, newServer(handler, draining), ln, stopCh, cancel, shutdownBudget)
}

func configureClientLimits(log *slog.Logger, cfg config.Config, dst *api.Config) error {
	proxies, err := cfg.TrustedProxyPrefixes()
	if err != nil {
		return err
	}
	dst.TrustedProxies = proxies
	dst.AuthPeerLimits = cfg.AuthPeerLimits
	if len(proxies) > 0 {
		log.Info("SUBSTRATE_TRUST_FORWARDED_FOR enabled, using X-Forwarded-For from listed proxies", "prefixes", len(proxies))
	} else if cfg.TrustedProxies != "" {
		log.Warn("SUBSTRATE_TRUSTED_PROXIES is inactive, ignoring X-Forwarded-For until SUBSTRATE_TRUST_FORWARDED_FOR is enabled")
	}
	if dst.AuthPeerLimits {
		log.Info("SUBSTRATE_AUTH_PEER_LIMITS enabled, clients sharing an address share authentication limits", "forwarded_for", len(proxies) > 0)
	}
	return nil
}

// bootHeartbeatEvery is how often a boot that has not reached the listener
// logs that it is still running. The schema migrations and the boot check's
// import log nothing while they work, and a first boot on a new database
// beside a long data root spends minutes there, so the heartbeat is how a
// waiter tells a slow boot from a hung one. .mise/dev.sh's readiness poll
// stops a server whose log has been silent for 30 s: keep this well under it.
const bootHeartbeatEvery = 10 * time.Second

// bootHeartbeat logs, every `every` until done is closed, that the boot is
// still running and for how long.
func bootHeartbeat(log *slog.Logger, done <-chan struct{}, every time.Duration) {
	begun := time.Now()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			log.Info("still booting: the listener opens when the migrations and the boot check finish",
				"elapsed", time.Since(begun).Round(time.Second).String())
		}
	}
}

func loop(ctx context.Context, name string, every time.Duration, fn func(context.Context)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pass(ctx, name, fn)
		}
	}
}

// pass runs one tick of a loop with a recover around it. The recover belongs
// HERE rather than at each callback, so a loop added later cannot be the
// unprotected one: a pass reaches the same agent machinery a request does (the
// resolution sweep continues a thread, the dispatcher delivers a trigger),
// nothing above it recovers, and a panic in one pass would otherwise end the
// process for every request in flight. The cadence survives it: one bad pass is
// a bad pass, not the end of the loop.
func pass(ctx context.Context, name string, fn func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("background loop panicked and was contained; this pass did no more work",
				"loop", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	fn(ctx)
}

// repositoryDatasets opens every repository the control-plane table holds; the
// loops run over all of them. There is no control-plane repository to include
// any more — the ledger is one table, read on the maintenance pool.
//
// THE LOOP DISCIPLINE, which every loop below keeps: enumerate on the
// maintenance pool, then do each repository's WORK on that repository's own
// scoped pool — so a loop is bound by row level security exactly like a request
// is, and the maintenance bypass is spent on the listing alone. One repository
// never ends the pass: an unopenable repository and a failing call both log
// and CONTINUE, or the alphabet would decide whose triggers run.
func repositoryDatasets(ctx context.Context, svc substrate.Service) []substrate.Dataset {
	repos, err := svc.Repositories(ctx)
	if err != nil {
		slog.Error("list repositories", "error", err)
		return nil
	}
	out := make([]substrate.Dataset, 0, len(repos))
	for _, r := range repos {
		ds, err := svc.Dataset(ctx, r.ID)
		if err != nil {
			slog.Error("open repository", "repository", r.ID, "error", err)
			continue
		}
		out = append(out, ds)
	}
	return out
}

func sweepGC(ctx context.Context, svc substrate.Service) {
	for _, ds := range repositoryDatasets(ctx, svc) {
		n, err := ds.RunGC(ctx)
		if err != nil {
			slog.Error("gc sweep", "repository", ds.Repository().ID, "error", err)
			continue
		}
		if n > 0 {
			slog.Info("gc sweep", "repository", ds.Repository().ID, "collected", n)
		}
	}
}

// newIndexFlush is the pass that moves pending index entries
// (Service.FlushIndexes). It is the one loop that opens no repository, since
// they share the indexes. A pass that fails costs speed alone and the next is
// seconds away, so it says when the passes begin to fail and when they work
// again, not at every tick between.
func newIndexFlush(svc substrate.Service) func(context.Context) {
	failing := false
	return func(ctx context.Context) {
		_, err := svc.FlushIndexes(ctx)
		if ctx.Err() != nil {
			return
		}
		switch {
		case err != nil && !failing:
			slog.Error("index flush failed: until it works again a write may stop to move the pending index entries itself", "error", err)
		case err == nil && failing:
			slog.Info("index flush works again")
		}
		failing = err != nil
	}
}

// keepIndexes runs the passes over the indexes of the records
// (Service.KeepIndexes) until ctx ends: at once, every interval, and when an
// apply asks. A pass that fails is tried again after retry, then at longer
// pauses.
func keepIndexes(ctx context.Context, svc substrate.Service, every, retry time.Duration) {
	next := retry
	for {
		var err error
		pass(ctx, "indexes", func(ctx context.Context) { err = svc.KeepIndexes(ctx) })
		if ctx.Err() != nil {
			return
		}
		wait := every
		if err != nil {
			wait = next
			next = min(2*next, indexKeepRetryMax)
			slog.Error("a pass over the indexes failed: a missing one stays missing, and one no read needs stays, until it works",
				"error", err, "retry_in", wait.String())
		} else {
			next = retry
		}
		select {
		case <-ctx.Done():
			return
		case <-svc.IndexesAsked():
		case <-time.After(wait):
		}
	}
}

func sweepResolutions(ctx context.Context, svc substrate.Service) {
	for _, ds := range repositoryDatasets(ctx, svc) {
		n, err := ds.SweepResolutions(ctx)
		if err != nil {
			slog.Error("resolution sweep", "repository", ds.Repository().ID, "error", err)
			continue
		}
		if n > 0 {
			slog.Info("resolution sweep", "repository", ds.Repository().ID, "resumed", n)
		}
	}
}

// triggerDispatcher runs each repository's dispatcher pass in a goroutine of
// its own: every enabled trigger drains its changelog backlog (record sources)
// or fires its due occurrence (schedule sources). The pass cadence is the
// schedule ticker: due RRULE occurrences are computed there, missed passes
// coalescing to one fire.
//
// ONE LANE PER REPOSITORY (#639). The control plane lists repositories oldest
// first, and a pass once ran for as long as its slowest trigger's backlog, so
// a serial walk left a new repository's first delivery waiting behind every
// older repository's whole drain. Now each tick queues one pass for every
// repository that has none running or queued, and the queue runs up to
// triggerDispatchPasses passes at once. A pass that ends starts the next
// queued one at once rather than on the next tick, so with passes that
// return quickly every repository still gets a pass per tick, however many
// repositories there are. A repository never has two passes running or
// queued, so a trigger never has two deliveries in flight from the
// dispatcher and no two passes race one repository's cursors. What bounds a
// slot's hold is the engine's per-trigger budget (triggerPassBudget): a pass
// runs about the sum of its record triggers' budgets, overrunning by at most
// one delivery per trigger, each bounded by the runner's timeout; its
// schedule triggers run in a lane beside them, and those of agents behind it.
//
// THE LONGEST WAIT GOES FIRST. A queue filled in listing order would put the
// oldest repositories ahead on every tick, and the newest would starve behind
// busy ones exactly as it did under the serial walk. So each tick queues its
// repositories by when their last pass started, one that never ran first, and
// the queue keeps what earlier ticks put in it ahead of them.
//
// A COMMIT ASKS FOR A PASS (ask) when it appended a change that a record
// trigger may deliver, so the delivery does not wait for the tick. Asks of one
// repository coalesce: one stands at a time, it waits for the pass that runs
// and for askedPassGap since the last one started, and the pass it gets reads
// the changelog after the last of them. That pass runs the record triggers
// alone (DispatchRecordTriggers): the tick keeps the pace of everything else,
// and a tick that finds such a pass running has its own pass behind it.
type triggerDispatcher struct {
	// svc is set before run, and read by nothing earlier: ask runs from the
	// moment the engine opens.
	svc substrate.Service
	// passes counts the goroutines, and is the shutdown barrier's own group:
	// svc.Close must not run under a pass still in flight.
	passes *sync.WaitGroup
	// wake has run look at the asks.
	wake chan struct{}

	mu sync.Mutex
	// claimed holds every repository with a pass running or queued.
	claimed map[string]claim
	queue   []string
	running int
	// asked and ticked hold the repositories a commit or a tick wants a pass
	// of that none has started for.
	asked, ticked map[string]bool
	// started is the last pass of each repository; one missing from it has
	// never run. turn is a counter rather than a clock so two starts never
	// tie.
	started map[string]passStarted
	turn    uint64
}

// claim is where a repository's pass is.
type claim int

const (
	claimQueued claim = iota + 1
	claimAsked        // a commit's pass runs
	claimTicked       // a tick's pass runs
)

type passStarted struct {
	turn uint64
	at   time.Time
}

// askedPassGap is the least time between the start of a repository's pass and
// the start of one a commit asked for. It is what a burst of commits, or a
// loop through a callable the causal depth cap cannot see, costs in passes:
// four a second.
const askedPassGap = 250 * time.Millisecond

func newTriggerDispatcher(svc substrate.Service, passes *sync.WaitGroup) *triggerDispatcher {
	return &triggerDispatcher{
		svc: svc, passes: passes, wake: make(chan struct{}, 1),
		claimed: map[string]claim{}, asked: map[string]bool{}, ticked: map[string]bool{},
		started: map[string]passStarted{},
	}
}

// ask wants a pass of the repository now. It is called after a commit, on the
// writer's goroutine, and starts nothing itself: run does, which the shutdown
// barrier counts.
func (d *triggerDispatcher) ask(repository string) {
	d.mu.Lock()
	standing := d.asked[repository]
	d.asked[repository] = true
	d.mu.Unlock()
	if !standing {
		d.signal()
	}
}

func (d *triggerDispatcher) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// run ticks every interval, and takes the asks between the ticks, until ctx
// ends.
func (d *triggerDispatcher) run(ctx context.Context, every time.Duration) {
	const name = "trigger dispatch"
	tick := time.NewTicker(every)
	defer tick.Stop()
	gap := time.NewTimer(askedPassGap)
	defer gap.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			pass(ctx, name, d.dispatch)
			continue
		case <-d.wake:
		case <-gap.C:
		}
		pass(ctx, name, func(ctx context.Context) {
			if wait := d.takeAsks(ctx); wait > 0 {
				gap.Reset(wait)
			}
		})
	}
}

// takeAsks queues a pass for each repository asked for whose gap is over, and
// answers how long the next of the others has to wait, 0 for none. The ask of
// a repository with a pass stands: a queued one covers it, and a running one
// wakes run when it ends.
func (d *triggerDispatcher) takeAsks(ctx context.Context) time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	var next time.Duration
	var due []string
	for id := range d.asked {
		if d.claimed[id] != 0 {
			continue
		}
		wait := time.Duration(0)
		if last, ran := d.started[id]; ran {
			wait = askedPassGap - time.Since(last.at)
		}
		switch {
		case wait <= 0:
			due = append(due, id)
		case next == 0 || wait < next:
			next = wait
		}
	}
	d.queueLocked(ctx, due)
	return next
}

// dispatch is one tick: a pass queued for every repository with none running
// or queued, longest waiting first, and the queue started up to the cap.
func (d *triggerDispatcher) dispatch(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	repos, err := d.svc.Repositories(ctx)
	if err != nil {
		// No listing is not an empty listing: the turn records stay.
		slog.Error("list repositories", "error", err)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	listed := make(map[string]bool, len(repos))
	var eligible []string
	for _, r := range repos {
		// Checked against listed too, so a repository the listing names twice
		// is queued once: one pass per repository is this type's rule to
		// hold, not the listing's.
		if d.claimed[r.ID] == 0 && !listed[r.ID] {
			eligible = append(eligible, r.ID)
		}
		// A tick's own pass that still runs is this tick's as well.
		if d.claimed[r.ID] != claimTicked {
			d.ticked[r.ID] = true
		}
		listed[r.ID] = true
	}
	// A repository that left the listing takes its records with it.
	for id := range d.started {
		if !listed[id] {
			delete(d.started, id)
			delete(d.ticked, id)
		}
	}
	d.queueLocked(ctx, eligible)
}

// queueLocked queues a pass for each of the repositories, longest waiting
// first, and starts the queue up to the cap. The caller holds d.mu.
func (d *triggerDispatcher) queueLocked(ctx context.Context, ids []string) {
	// Stable, so repositories that never ran keep the listing's order.
	sort.SliceStable(ids, func(i, j int) bool { return d.started[ids[i]].turn < d.started[ids[j]].turn })
	for _, id := range ids {
		d.claimed[id] = claimQueued
		d.queue = append(d.queue, id)
	}
	d.startLocked(ctx)
}

// startLocked starts queued passes until the cap is reached or the queue is
// empty. The caller holds d.mu. A canceled context starts nothing: the
// process is shutting down and the queue is abandoned with it.
func (d *triggerDispatcher) startLocked(ctx context.Context) {
	for d.running < triggerDispatchPasses && len(d.queue) > 0 && ctx.Err() == nil {
		id := d.queue[0]
		d.queue = d.queue[1:]
		d.running++
		d.turn++
		d.started[id] = passStarted{turn: d.turn, at: time.Now()}
		// Either pass reads the changelog from here on, so it covers the asks
		// so far. One asked for later stands until it ends.
		dispatch := dispatchRecords
		d.claimed[id] = claimAsked
		if d.ticked[id] {
			dispatch = dispatchRepository
			d.claimed[id] = claimTicked
		}
		delete(d.asked, id)
		delete(d.ticked, id)
		d.passes.Add(1)
		go d.runPass(ctx, id, dispatch)
	}
}

// runPass is one repository's pass in its slot. Releasing the slot starts the
// next queued pass before the barrier's Done, so the WaitGroup never reaches
// zero with a pass about to start.
func (d *triggerDispatcher) runPass(ctx context.Context, id string, dispatch func(context.Context, substrate.Dataset)) {
	defer d.passes.Done()
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.running--
		delete(d.claimed, id)
		if d.ticked[id] {
			d.queueLocked(ctx, []string{id})
			return
		}
		if d.asked[id] {
			d.signal()
		}
		d.startLocked(ctx)
	}()
	// The loop's recover does not reach this goroutine, so the pass carries
	// its own.
	pass(ctx, "trigger dispatch", func(ctx context.Context) {
		// Opened in the slot, so a first open's ladder counts against the cap
		// like the pass it precedes.
		ds, err := d.svc.Dataset(ctx, id)
		if err != nil {
			slog.Error("open repository", "repository", id, "error", err)
			return
		}
		dispatch(ctx, ds)
	})
}

// dispatchRepository runs one repository's dispatcher pass and logs it.
func dispatchRepository(ctx context.Context, ds substrate.Dataset) {
	if n, err := ds.ProcessWorkspaceWatches(ctx); err != nil {
		slog.Error("workspace watch dispatch", "repository", ds.Repository().ID, "error", err)
	} else if n > 0 {
		slog.Info("workspace watch dispatch", "repository", ds.Repository().ID, "polled", n)
	}
	if n, err := ds.ProcessScheduledActions(ctx); err != nil {
		slog.Error("scheduled action dispatch", "repository", ds.Repository().ID, "error", err)
	} else if n > 0 {
		slog.Info("scheduled action dispatch", "repository", ds.Repository().ID, "ran", n)
	}
	dispatchTriggers(ctx, ds, ds.DispatchTriggers)
}

// dispatchRecords runs the pass of one repository that a commit asked for.
func dispatchRecords(ctx context.Context, ds substrate.Dataset) {
	dispatchTriggers(ctx, ds, ds.DispatchRecordTriggers)
}

func dispatchTriggers(ctx context.Context, ds substrate.Dataset, dispatch func(context.Context) (int, error)) {
	n, err := dispatch(ctx)
	if err != nil {
		slog.Error("trigger dispatch", "repository", ds.Repository().ID, "error", err)
		return
	}
	if n > 0 {
		slog.Info("trigger dispatch", "repository", ds.Repository().ID, "ran", n)
	}
}

// keepMachines has every repository keep the links to its machines. A machine
// is tried on by the repository itself: this starts that after a boot, and
// settles what no write of a record announced.
func keepMachines(ctx context.Context, svc substrate.Service) {
	for _, ds := range repositoryDatasets(ctx, svc) {
		if err := ds.KeepMachines(ctx); err != nil {
			slog.Error("machines", "repository", ds.Repository().ID, "error", err)
		}
	}
}

func maintainOAuth(ctx context.Context, svc substrate.Service) {
	for _, ds := range repositoryDatasets(ctx, svc) {
		if n, err := ds.RefreshOAuthTokens(ctx); err != nil {
			slog.Error("oauth refresh", "repository", ds.Repository().ID, "error", err)
		} else if n > 0 {
			slog.Info("oauth refresh", "repository", ds.Repository().ID, "refreshed", n)
		}
		if n, err := ds.RefreshMCPServers(ctx); err != nil {
			slog.Error("mcp refresh", "repository", ds.Repository().ID, "error", err)
		} else if n > 0 {
			slog.Info("mcp refresh", "repository", ds.Repository().ID, "refreshed", n)
		}
		if n, err := ds.ProcessOAuthFinalizers(ctx); err != nil {
			slog.Error("oauth finalizers", "repository", ds.Repository().ID, "error", err)
		} else if n > 0 {
			slog.Info("oauth finalizers", "repository", ds.Repository().ID, "released", n)
		}
	}
}

// oauthOption turns the host OAuth facility on when a callback URL is set,
// and is nil otherwise.
func oauthOption(cfg config.Config) engine.Option {
	if cfg.OAuthCallbackURL == "" {
		if cfg.OAuthStateKey != "" {
			// Inert rather than refused: the key signs nothing until a
			// callback URL turns the facility on, and refusing would stop a
			// boot for no safety gain.
			slog.Warn("SUBSTRATE_OAUTH_STATE_KEY is set without SUBSTRATE_OAUTH_CALLBACK_URL: the OAuth facility is off and the key is unused")
		}
		return nil
	}
	stateKey := cfg.OAuthStateKey
	if stateKey == "" {
		// A per-boot key keeps the facility usable in dev; in-flight
		// consents do not survive a restart until the env pins one.
		stateKey = randomStateKey()
		slog.Warn("no SUBSTRATE_OAUTH_STATE_KEY: oauth states will not survive a restart")
	}
	return engine.WithOAuth(stateKey, cfg.OAuthCallbackURL, nil)
}

// randomStateKey mints a per-boot HMAC key for the dev path with no
// configured one.
func randomStateKey() string {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw)
}

// embedTicks counts the drain's ticks, so each one starts its first round at
// the next repository: when a round cannot finish before the deadline, the
// repositories it did not reach are not the ones left out every time.
var embedTicks atomic.Uint64

func drainEmbeds(ctx context.Context, svc substrate.Service) {
	sets := repositoryDatasets(ctx, svc)
	queues := make([]embedQueue, len(sets))
	for i, ds := range sets {
		queues[i] = ds
	}
	drainEmbedQueues(ctx, rotateQueues(queues, embedTicks.Add(1)), time.Now().Add(embedTickBudget), time.Now)
}

// rotateQueues starts the list at the tick's position, so successive ticks
// start at successive repositories.
func rotateQueues(queues []embedQueue, tick uint64) []embedQueue {
	n := len(queues)
	if n < 2 {
		return queues
	}
	start := int(tick % uint64(n))
	out := make([]embedQueue, 0, n)
	return append(append(out, queues[start:]...), queues[:start]...)
}

// embedQueue is the part of a dataset the embed drain drives.
type embedQueue interface {
	ProcessEmbedQueue(ctx context.Context, batch int) (int, error)
	Repository() substrate.RepositoryInfo
}

// drainEmbedQueues takes one batch from each queue in turn, and again, until
// every queue has applied nothing in its last batch or the deadline passes.
// Taking the repositories in turn keeps one repository's backlog from holding
// up the others' new writes for the whole tick. The deadline is checked before
// every batch, so a tick runs past it by at most the batch in flight. A queue
// whose batch failed (the endpoint is down, a read failed) waits for the next
// tick.
func drainEmbedQueues(ctx context.Context, busy []embedQueue, deadline time.Time, now func() time.Time) {
	embedded := map[string]int{}
	var order []string
	for len(busy) > 0 {
		var next []embedQueue
		for _, q := range busy {
			if !now().Before(deadline) || ctx.Err() != nil {
				busy = nil
				break
			}
			id := q.Repository().ID
			n, err := q.ProcessEmbedQueue(ctx, embedBatch)
			// A failed batch may have finished jobs before the request that
			// failed; they count.
			if _, seen := embedded[id]; !seen {
				order = append(order, id)
			}
			embedded[id] += n
			if err != nil {
				slog.Error("embed queue", "repository", id, "error", err)
				continue
			}
			// A batch that applied nothing found the queue empty, or holding
			// only jobs it set aside or an edit overtook: the next tick looks
			// again.
			if n > 0 {
				next = append(next, q)
			}
		}
		if busy == nil {
			break
		}
		busy = next
	}
	for _, id := range order {
		if n := embedded[id]; n > 0 {
			slog.Info("embed queue", "repository", id, "embedded", n)
		}
	}
}

// setupLogger sets the process logger. An unknown level logs at info, and
// an unknown format as text, until Validate refuses it.
func setupLogger(level, format string) {
	slog.SetDefault(slog.New(logHandler(os.Stderr, level, format)))
}

// logHandler writes to w at level in format.
func logHandler(w io.Writer, level, format string) slog.Handler {
	lvl, _ := config.ParseLogLevel(level)
	opts := &slog.HandlerOptions{Level: lvl}
	if f, _ := config.ParseLogFormat(format); f == config.LogFormatJSON {
		return slog.NewJSONHandler(w, opts)
	}
	return slog.NewTextHandler(w, opts)
}

// refreshPublishers serializes repositories so a publisher check never fans
// out into a machine-wide burst of admissions.
func refreshPublishers(ctx context.Context, svc substrate.Service, cat *catalog.Catalog) {
	repos, err := svc.Repositories(ctx)
	if err != nil {
		slog.Error("publisher refresh: repositories", "error", err)
		return
	}
	for _, repo := range repos {
		if ctx.Err() != nil {
			return
		}
		ds, err := svc.Dataset(ctx, repo.ID)
		if err != nil {
			slog.Error("publisher refresh: repository", "repository", repo.ID, "error", err)
			continue
		}
		results, err := cat.Refresh(ctx, ds)
		if err != nil {
			slog.Error("publisher refresh", "repository", repo.ID, "error", err)
			continue
		}
		for _, r := range results {
			slog.Info("publisher refresh", "repository", repo.ID, "package", r.ID, "outcome", r.Outcome, "reason", r.Reason)
		}
	}
}

// loadOperatorDefaults reads the operator defaults file (decision 0235),
// refusing one inside the site directory, and says at boot what the operator
// pays for. An empty path is no operator defaults.
func loadOperatorDefaults(path, siteDir string) (*operatordefaults.Config, error) {
	if path == "" {
		return nil, nil
	}
	if siteDir != "" {
		if rel, err := filepath.Rel(filepath.Clean(siteDir), filepath.Clean(path)); err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("%s is inside SUBSTRATE_SITE_DIR, which the server serves; keep the file with the deployment's secrets", path)
		}
	}
	c, err := operatordefaults.Load(path)
	if err != nil {
		return nil, err
	}
	providers := slices.Sorted(maps.Keys(c.LLM))
	embeddings := ""
	if e := c.EmbeddingsEntry(); e != nil {
		embeddings = e.ID + "/" + e.Embeddings.Model
	}
	slog.Info("operator defaults loaded: empty llm/provider rows of these ids run on the operator's keys, under a daily allowance per repository",
		"providers", strings.Join(providers, ","), "embeddings", embeddings, "centsPerDay", c.Budget.CentsPerDay,
		"repositoryAllowances", len(c.Budget.Repositories))
	return c, nil
}
