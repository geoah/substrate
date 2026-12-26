// Package config loads the substrate service configuration from the
// environment; there is no settings surface by design.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kelseyhightower/envconfig"

	"github.com/geoah/substrate/internal/peer"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Config is the full service configuration.
type Config struct {
	WorkspaceGitHub               string `envconfig:"SUBSTRATE_WORKSPACE_GITHUB"`
	OutsideCode                   string `envconfig:"SUBSTRATE_OUTSIDE_CODE" default:"allow"`
	InsecureUnconfinedOutsideCode bool   `envconfig:"SUBSTRATE_INSECURE_UNCONFINED_OUTSIDE_CODE" default:"false"`
	Port                          string `envconfig:"PORT" default:"8080"`
	// BindAddress is the interface the server listens on. Loopback by
	// default, because the server speaks plain HTTP: a password, a TOTP code
	// and every bearer token cross this socket readable, so the port is for
	// this machine and a TLS terminator on it. Any other address is refused
	// unless InsecureAllowCleartext says the deployment accounts for that
	// (ListenAddress). Empty is every interface, and refused the same way.
	BindAddress string `envconfig:"SUBSTRATE_BIND_ADDRESS" default:"127.0.0.1"`
	// InsecureAllowCleartext admits a BindAddress that is not loopback. It
	// is the operator's statement that nothing but a TLS terminator, or a
	// port published on a host's loopback, reaches this socket: a container
	// behind its runtime's port mapping, a pod behind an ingress, a binary
	// behind a proxy on another host. Without one of those in front,
	// passwords and bearer tokens cross the network in cleartext.
	InsecureAllowCleartext bool `envconfig:"SUBSTRATE_INSECURE_ALLOW_CLEARTEXT" default:"false"`

	LogLevel string `envconfig:"LOG_LEVEL" default:"info"`
	// LogFormat is how each log line is written to stderr: text for a person
	// reading a terminal, json for a collector that parses fields.
	LogFormat string `envconfig:"LOG_FORMAT" default:"text"`
	// WebDir is the built SPA served at /; empty disables static serving
	// (dev mode, where Vite proxies the API).
	WebDir string `envconfig:"WEB_DIR" default:""`
	// AgentDir holds the builds of the agent that machines download from this
	// server (internal/machine). The image sets it. Empty has none: the server
	// says so to a machine that asks, and works on.
	AgentDir string `envconfig:"SUBSTRATE_AGENT_DIR" default:""`
	// SiteDir is the deployer's site directory: a site.yaml naming the brand
	// the console's doors show, and the files the server serves at /site/
	// (internal/site). Unset is no site and no change to anything; set, it
	// must be an absolute path, and an invalid site.yaml refuses the boot.
	SiteDir string `envconfig:"SUBSTRATE_SITE_DIR" default:""`
	// OperatorDefaults is the operator's defaults file
	// (internal/operatordefaults, decision 0235): the LLM transports and
	// embeddings the operator pays for on behalf of every repository, and the
	// daily allowance bounding them. Unset is no operator defaults and no
	// change to anything; set, it must be an absolute path outside SiteDir,
	// which is served, and an invalid file refuses the boot.
	OperatorDefaults string `envconfig:"SUBSTRATE_OPERATOR_DEFAULTS" default:""`

	// DatabaseURL is the one Postgres holding every repository, in one
	// shared schema.
	DatabaseURL string `envconfig:"DATABASE_URL" required:"true"`
	// RepositoryConnections caps the Postgres connections every repository
	// of the process shares; one repository takes at most half of them, and
	// never more than eight. A process holds at most this plus sixteen: four
	// for the admin pool, five for the maintenance pool, two for repository
	// migrations, one for a commit-time catch-up and four for the archive
	// passes' snapshots (engine MigrationConnections, CatchUpConnections,
	// ArchiveConnections), so the default of 16 holds it to 32 however many
	// repositories it has opened. Below
	// MinRepositoryConnections is refused.
	RepositoryConnections int `envconfig:"SUBSTRATE_REPOSITORY_CONNECTIONS" default:"16"`
	// Data is the data root every repository directory lives under. Its own
	// type, because the operator hat loads it without the rest (LoadData).
	Data Data
	// Archive is where each repository is copied after its writes commit
	// (archive.go).
	Archive Archive
	// Compaction is the compaction pass's (compaction.go).
	Compaction Compaction
	// Registration is open, invite or closed. Unset preserves the original
	// gate: an invite code when configured, otherwise open.
	Registration string `envconfig:"SUBSTRATE_REGISTRATION"`
	InviteCode   string `envconfig:"SUBSTRATE_INVITE_CODE" default:""`
	RequireTOTP  bool   `envconfig:"SUBSTRATE_REQUIRE_TOTP" default:"false"`

	// ConversionCeiling bounds the live records one declaration change (a
	// vocabulary apply, a provider upgrade, the boot upgrade) may rewrite in
	// its transaction: a plan whose estimated work is above it is refused and
	// the previews say so (decision 0067). In records; 0 removes the ceiling.
	ConversionCeiling int64 `envconfig:"SUBSTRATE_CONVERSION_CEILING" default:"10000"`

	// ArchiveBytesPerSecond caps the rate the process's archive passes copy
	// at, over every repository together: a pass encodes and checksums each
	// line, one core busy for as long as the bytes last, and unpaced that
	// starved the function bodies beside it on a four-core box. The passes
	// also pause while a function or an agent runs for every four cores of the
	// process, whatever the cap. 0 removes the cap; a value above 0 and below
	// MinArchiveBytesPerSecond is refused, since it is a unit mistake (8 for
	// 8 MiB) that would make a history of gigabytes take years with nothing
	// logged.
	ArchiveBytesPerSecond int64 `envconfig:"SUBSTRATE_ARCHIVE_BYTES_PER_SECOND" default:"8388608"`

	// OrphanGrace turns the GC sweep's ORPHAN COLLECTION on and sets its
	// grace window: a mapping target whose live sources are all gone, whose
	// properties are all unpinned, and that no live record points at is
	// tombstoned once it has carried the mark for this long. UNSET OR ZERO IS
	// OFF, which is the default: the mark is derived either way and
	// `filter.orphaned` lists it, so the destructive half is something a
	// deployment asks for by naming a window. A negative value is refused.
	OrphanGrace time.Duration `envconfig:"SUBSTRATE_ORPHAN_GRACE" default:"0"`
	// TokenMaxAge limits sign-ins and everything they mint or approve.
	// A positive age also signs the person out everywhere on password change.
	TokenMaxAge time.Duration `envconfig:"SUBSTRATE_TOKEN_MAX_AGE" default:"0"`
	// SchedulePermissions says what happens to a scheduled action whose agent
	// has lost the permission it was made with: `report` runs it and raises an
	// alert, `enforce` holds it.
	SchedulePermissions string `envconfig:"SUBSTRATE_SCHEDULE_PERMISSIONS" default:"report"`

	// TriggerInterval is the trigger dispatcher's tick: how often every
	// repository is checked for a trigger due to run, so it bounds the delay
	// between a record write and the delivery it fires. Each tick lists the
	// repositories and runs one pass per idle repository, so a busy host with
	// many repositories may want a slower tick; a test suite that waits on
	// deliveries in a loop wants a faster one. At most 5s by default; zero or
	// negative is refused.
	TriggerInterval time.Duration `envconfig:"SUBSTRATE_TRIGGER_INTERVAL" default:"5s"`
	// TriggerLaneWorkers is how many due schedule fires one repository's
	// dispatcher pass runs at once, each of a different trigger, and how many
	// agents its record triggers, and its schedule triggers, keep at work at
	// once behind the pass. Every delivery also holds one of the process's 16
	// delivery slots, an agent's one of 16 others, so a higher value lets more
	// of one repository's syncs start together without raising what the
	// process runs at once. From 1, which fires one schedule at a time, to
	// MaxTriggerLaneWorkers.
	TriggerLaneWorkers int `envconfig:"SUBSTRATE_TRIGGER_LANE_WORKERS" default:"4"`
	// RequireWebhookAuth closes open endpoints, including those already
	// stored, and accepts webhook keys only in the Authorization header.
	RequireWebhookAuth bool `envconfig:"SUBSTRATE_REQUIRE_WEBHOOK_AUTH" default:"false"`

	// RequestsPerPerson is how many requests a second one person may send
	// once their token is read, and RequestBurstPerPerson how many they may
	// send at once; past them a request answers 429 with a Retry-After. A
	// person is a repository's sign-in today. The defaults sit far above
	// what a person clicking through the console, or an app syncing a
	// device, sends, and bound a script left running in a loop. A rate of 0
	// paces nothing; a negative rate, or a burst below 1 beside a positive
	// rate, is refused.
	RequestsPerPerson     float64 `envconfig:"SUBSTRATE_REQUESTS_PER_PERSON" default:"100"`
	RequestBurstPerPerson int     `envconfig:"SUBSTRATE_REQUEST_BURST_PER_PERSON" default:"500"`
	// ChatTurnsPerPerson is how many chat turns with an agent one person runs
	// at once. Each holds a model call and outlives the client that started
	// it. 0 is the default; a negative value is refused.
	ChatTurnsPerPerson int `envconfig:"SUBSTRATE_CHAT_TURNS_PER_PERSON" default:"4"`
	// Push is the operator's switch for pushes to closed devices
	// (docs/plans/push.md). On, the server posts to the relay a token's
	// verified app's publisher names, once an install has registered with it.
	// Off, the engine hands out no events, the push routes answer `push_off`
	// and discovery does not list `push`. Every restored copy, dry run and
	// staging server runs with it off: it holds the same device records and
	// derives the same signing keys, so its pushes would reach real phones.
	Push bool `envconfig:"SUBSTRATE_PUSH" default:"true"`

	// HealthFailingAfter is how long every delivery of a trigger must have
	// parked, since its newest ok run, before the dispatcher opens the
	// trigger's `trigger.failing/<trigger id>` alert and its status reads
	// `failing`. The next ok delivery resolves the alert whatever the window.
	// An MCP connection's `connection.failing/<record id>` alert opens after
	// the same time. One hour by default; zero or negative is refused.
	HealthFailingAfter time.Duration `envconfig:"SUBSTRATE_HEALTH_FAILING_AFTER" default:"1h"`

	// InsecureDisableTOTP takes the SECOND FACTOR OFF the whole door: login,
	// registration and the credential changes ask for a repository and a
	// password and nothing else. It exists for a local substrate you wipe
	// every day, where enrolling an authenticator to reach a throwaway
	// repository is friction with nothing behind it. NEVER set it on a
	// deployment anybody can reach: a leaked password is then the account.
	// An existing enrollment survives the switch.
	InsecureDisableTOTP bool `envconfig:"SUBSTRATE_INSECURE_DISABLE_TOTP" default:"false"`

	// InsecureAuthorityDocs is a comma-separated list of `authority=path`:
	// each named authority's document is read from the file, in place of its
	// `_substrate` TXT record and the fetch, when the approval page decides
	// whether an app is verified (decision 0209). It exists to test an app
	// against a document that is not published yet. Like the other
	// SUBSTRATE_INSECURE_ variables it is an operator's opt-in with a boot
	// warning, and nothing ties it to a development box: whoever writes the
	// file decides which apps read as published by that authority, so the
	// approval page says a file vouched for the publisher and the token
	// records it (appAuthorityFromFile). AuthorityDocs parses it.
	InsecureAuthorityDocs string `envconfig:"SUBSTRATE_INSECURE_AUTHORITY_DOCS" default:""`

	// DNSResolver is the DNS server (`host:port`) every `_substrate` lookup
	// asks: Verify domain, an app's publisher and a published package's
	// document (decisions 0208, 0209 and 0212). Empty asks the system's
	// resolver. A TXT answer is only as trustworthy as the resolver that
	// fetched it, so an operator who wants DNSSEC points this at a
	// validating resolver.
	DNSResolver string `envconfig:"SUBSTRATE_DNS_RESOLVER" default:""`

	// InsecureAllowForeignPackages lets a token create a package under any
	// authority, not only its repository's own (decision 0210). It exists
	// for the provider end-to-end suite and `mise run test:e2e`, which apply
	// shipped provider files rewired at a local mock. NEVER set it on a
	// deployment anybody can reach: any token may then declare packages under
	// names its repository does not own.
	InsecureAllowForeignPackages bool `envconfig:"SUBSTRATE_INSECURE_ALLOW_FOREIGN_PACKAGES" default:"false"`

	// ImportWithoutSecrets names the repositories, each by its name or its
	// id and separated by commas, that the boot imports without their
	// secrets when this host's credential key does not open them (decision
	// 0264): the operator's acceptance of the loss, after the refusal named
	// the key the directory was written under. Empty imports nothing so.
	ImportWithoutSecrets string `envconfig:"SUBSTRATE_IMPORT_WITHOUT_SECRETS" default:""`

	// The host OAuth facility (bundles declare auth, the host runs it).
	// StateKey signs flow state; CallbackURL is the one redirect URI every
	// provider app registers. Both unset disables the facility.
	OAuthStateKey    string `envconfig:"SUBSTRATE_OAUTH_STATE_KEY" default:""`
	OAuthCallbackURL string `envconfig:"SUBSTRATE_OAUTH_CALLBACK_URL" default:""`
	// CredentialKey seals the credential store (AES-256-GCM): every
	// repository's DEK wraps under it. It is key material, not a passphrase:
	// standard-base64 of exactly 32 bytes, the AES-256 key itself, which
	// Validate holds it to (ADR 0024). A host without this key would store
	// every DEK wrap plain-marked, so it refuses to boot. There is no
	// exception.
	CredentialKey string `envconfig:"SUBSTRATE_CREDENTIAL_KEY" default:""`
	// ConsoleURL is the console origin the OAuth callback return-page posts its
	// completion message to and falls back to redirecting into. The scheme+host
	// is the postMessage targetOrigin; the full base is the fallback redirect
	// target. Empty posts to the return-page's own origin, where this server
	// serves the console, and renders no redirect.
	ConsoleURL string `envconfig:"SUBSTRATE_CONSOLE_URL" default:""`
	// PublicURL is this server's origin as apps reach it, the issuer of the
	// app authorization flow (decision 0194): `https://` and a host, no path.
	// Empty derives the issuer from each request's Host, https unless the
	// host is loopback; set it on a deployment reachable under more than one
	// name, so every app sees one issuer.
	PublicURL string `envconfig:"SUBSTRATE_PUBLIC_URL" default:""`

	// Metrics serves the Prometheus exposition at GET /metrics, unauthenticated
	// and DB-free like /healthz: request latency by route, requests in
	// flight, the pools' sql.DBStats, the trigger dispatcher's pass time and
	// deliveries, and the Go runtime. OFF by default: the path carries route
	// names and pool sizes to anyone who can reach the port, so a deployment
	// that turns it on scrapes the pod directly and keeps /metrics off its
	// ingress. The instruments record either way; this is only the door.
	Metrics bool `envconfig:"SUBSTRATE_METRICS" default:"false"`

	// MetricsAnonymize hashes the names the usage series carry: the
	// repository, and every kind, package, function, agent and provider row
	// outside the shipped vocabulary, keyed by the credential key so the
	// hashes are stable across restarts and unreadable without it. ON by
	// default: the usage series say what each person does, and a deployment
	// whose operator should read that (one person's own box, or friends who
	// agreed to it) turns it off.
	MetricsAnonymize bool `envconfig:"SUBSTRATE_METRICS_ANONYMIZE" default:"true"`

	// Earlier servers parsed and logged TrustedProxies but never used it.
	// An upgrade must not start trusting headers on the strength of that list.
	TrustedProxies    string `envconfig:"SUBSTRATE_TRUSTED_PROXIES" default:""`
	TrustForwardedFor bool   `envconfig:"SUBSTRATE_TRUST_FORWARDED_FOR" default:"false"`
	// AuthPeerLimits is a separate choice because clients can share an
	// address even when the proxy reports it correctly.
	AuthPeerLimits bool `envconfig:"SUBSTRATE_AUTH_PEER_LIMITS" default:"false"`

	// There is NO LLM configuration here. Completions and embeddings alike are
	// bought through a repository's own llm/provider records, which carry the
	// wire, the endpoint, the key and (for embeddings) the model, so the
	// process holds no bearer that could reach a repository-chosen endpoint.
}

// MaxTriggerLaneWorkers is the largest SUBSTRATE_TRIGGER_LANE_WORKERS
// accepted: the deliveries the dispatcher runs at once over the whole
// process. It is engine.TriggerDeliverySlots, which Open enforces too.
const MaxTriggerLaneWorkers = 16

// MinRepositoryConnections is the smallest SUBSTRATE_REPOSITORY_CONNECTIONS
// accepted. It is engine.MinRepositoryConnections, which Open enforces too.
const MinRepositoryConnections = 4

// Load reads the configuration from the environment.
func Load() (Config, error) {
	var c Config
	err := envconfig.Process("", &c)
	return c, err
}

// MinArchiveBytesPerSecond is the smallest cap
// SUBSTRATE_ARCHIVE_BYTES_PER_SECOND admits above zero: 64 KiB per second,
// under which a value is a unit mistake rather than a rate anyone wants.
const MinArchiveBytesPerSecond int64 = 64 << 10

// Validate refuses a configuration the service cannot run safely, before any
// repository opens. A setting that would otherwise be dropped in silence (a
// console URL without a scheme) or fail only after the boot (a port the
// listener cannot take) is refused here too, naming the variable.
func (c Config) Validate() error {
	if c.RequireTOTP && c.InsecureDisableTOTP {
		return errors.New("SUBSTRATE_REQUIRE_TOTP and SUBSTRATE_INSECURE_DISABLE_TOTP cannot both be true")
	}
	switch c.Registration {
	case "closed":
		// Closing registration takes precedence even during code rotation.
	case "invite":
		if strings.TrimSpace(c.InviteCode) == "" {
			return errors.New("SUBSTRATE_REGISTRATION=invite requires SUBSTRATE_INVITE_CODE")
		}
	case "open":
		if c.InviteCode != "" {
			return errors.New("SUBSTRATE_REGISTRATION=open conflicts with SUBSTRATE_INVITE_CODE")
		}
	case "":
		if c.RequireTOTP && strings.TrimSpace(c.InviteCode) == "" {
			return errors.New("with SUBSTRATE_REQUIRE_TOTP and no invite code, set SUBSTRATE_REGISTRATION to closed or explicitly open")
		}
	default:
		return errors.New("SUBSTRATE_REGISTRATION must be closed, invite or open")
	}
	if c.SchedulePermissions != "" && c.SchedulePermissions != "report" && c.SchedulePermissions != "enforce" {
		return fmt.Errorf("SUBSTRATE_SCHEDULE_PERMISSIONS is %q: it is report or enforce", c.SchedulePermissions)
	}
	if c.OutsideCode != "" && c.OutsideCode != "allow" && c.OutsideCode != "refuse" {
		return fmt.Errorf("SUBSTRATE_OUTSIDE_CODE must be allow or refuse")
	}
	if err := c.Data.Validate(); err != nil {
		return err
	}
	if err := c.Archive.Validate(); err != nil {
		return err
	}
	if err := c.Compaction.Validate(); err != nil {
		return err
	}
	if c.RepositoryConnections < MinRepositoryConnections {
		return fmt.Errorf("SUBSTRATE_REPOSITORY_CONNECTIONS is %d: it is the number of Postgres connections every repository shares, one repository takes half of them, and it must be at least %d so each repository gets two", c.RepositoryConnections, MinRepositoryConnections)
	}
	if c.ArchiveBytesPerSecond < 0 || (c.ArchiveBytesPerSecond > 0 && c.ArchiveBytesPerSecond < MinArchiveBytesPerSecond) {
		return fmt.Errorf("SUBSTRATE_ARCHIVE_BYTES_PER_SECOND is %d: it caps the bytes per second the process's archive passes copy, in bytes, so it is 0 (no cap) or at least %d (64 KiB); 8388608 (8 MiB) is the default", c.ArchiveBytesPerSecond, MinArchiveBytesPerSecond)
	}
	if c.OrphanGrace < 0 {
		return errors.New("SUBSTRATE_ORPHAN_GRACE must not be negative: unset or 0 collects no orphans, and a positive duration (168h) is the window a marked record waits out before the sweep takes it")
	}
	if c.TokenMaxAge < 0 {
		return errors.New("SUBSTRATE_TOKEN_MAX_AGE must be a positive duration such as 12h, or 0 for no server limit")
	}
	if c.TriggerInterval <= 0 {
		return fmt.Errorf("SUBSTRATE_TRIGGER_INTERVAL is %s: it is how often the trigger dispatcher checks every repository for a delivery due, and it must be a positive duration (5s is the default)", c.TriggerInterval)
	}
	if c.TriggerLaneWorkers < 1 || c.TriggerLaneWorkers > MaxTriggerLaneWorkers {
		return fmt.Errorf("SUBSTRATE_TRIGGER_LANE_WORKERS is %d: it is how many schedule fires one repository's dispatcher pass runs at once, so it is at least 1 and at most %d, the deliveries the whole process runs at once (4 is the default)", c.TriggerLaneWorkers, MaxTriggerLaneWorkers)
	}
	if c.RequestsPerPerson < 0 || (c.RequestsPerPerson > 0 && c.RequestBurstPerPerson < 1) {
		return fmt.Errorf("SUBSTRATE_REQUESTS_PER_PERSON is %v and SUBSTRATE_REQUEST_BURST_PER_PERSON is %d: they are how many requests a second one person may send and how many at once, so the rate is 0 (no pacing) or positive, and a positive rate takes a burst of at least 1 (100 and 500 are the defaults)", c.RequestsPerPerson, c.RequestBurstPerPerson)
	}
	if c.ChatTurnsPerPerson < 0 {
		return fmt.Errorf("SUBSTRATE_CHAT_TURNS_PER_PERSON is %d: it is how many chat turns one person runs at once, so it is at least 1, and 0 is the default of 4", c.ChatTurnsPerPerson)
	}
	if c.HealthFailingAfter <= 0 {
		return fmt.Errorf("SUBSTRATE_HEALTH_FAILING_AFTER is %s: it is how long every delivery of a trigger must have parked before the trigger reads failing and its alert opens, and it must be a positive duration (1h is the default)", c.HealthFailingAfter)
	}
	if p, err := strconv.ParseUint(c.Port, 10, 16); err != nil || p == 0 {
		return fmt.Errorf("PORT is %q: it is the TCP port the server listens on, a number from 1 to 65535 (8080 is the default)", c.Port)
	}
	if _, err := ParseLogLevel(c.LogLevel); err != nil {
		return err
	}
	if _, err := ParseLogFormat(c.LogFormat); err != nil {
		return err
	}
	if err := httpURL("SUBSTRATE_CONSOLE_URL", c.ConsoleURL, "https://substrate.example.com"); err != nil {
		return err
	}
	if err := httpURL("SUBSTRATE_OAUTH_CALLBACK_URL", c.OAuthCallbackURL, "https://substrate.example.com/api/v1/oauth/callback"); err != nil {
		return err
	}
	if err := originURL("SUBSTRATE_PUBLIC_URL", c.PublicURL); err != nil {
		return err
	}
	if _, err := c.AuthorityDocs(); err != nil {
		return err
	}
	if c.DNSResolver != "" {
		if host, port, err := net.SplitHostPort(c.DNSResolver); err != nil || host == "" || port == "" {
			return fmt.Errorf("SUBSTRATE_DNS_RESOLVER %q is not host:port, such as 127.0.0.1:53", c.DNSResolver)
		}
	}
	if _, err := c.TrustedProxyPrefixes(); err != nil {
		return err
	}
	return ValidateCredentialKey(c.CredentialKey)
}

// TrustedProxyPrefixes returns only the proxies the API may trust. Keep
// validating the list even when it is inactive, as earlier servers did.
func (c Config) TrustedProxyPrefixes() ([]netip.Prefix, error) {
	prefixes, err := peer.ParseTrusted(c.TrustedProxies)
	if err != nil || !c.TrustForwardedFor {
		return nil, err
	}
	if len(prefixes) == 0 {
		return nil, errors.New("SUBSTRATE_TRUST_FORWARDED_FOR requires at least one proxy address or CIDR in SUBSTRATE_TRUSTED_PROXIES")
	}
	for _, p := range prefixes {
		if p.Bits() == 0 {
			return nil, fmt.Errorf("SUBSTRATE_TRUSTED_PROXIES cannot trust every address (%s) with SUBSTRATE_TRUST_FORWARDED_FOR enabled", p)
		}
	}
	return prefixes, nil
}

// AuthorityDocs parses SUBSTRATE_INSECURE_AUTHORITY_DOCS into authority and
// path, nil when it is unset. Each entry names an authority (the DNS-style
// grammar of every kind) and a non-empty path, each authority once.
func (c Config) AuthorityDocs() (map[string]string, error) {
	if strings.TrimSpace(c.InsecureAuthorityDocs) == "" {
		return nil, nil
	}
	out := map[string]string{}
	for _, entry := range strings.Split(c.InsecureAuthorityDocs, ",") {
		authority, path, ok := strings.Cut(strings.TrimSpace(entry), "=")
		authority, path = strings.TrimSpace(authority), strings.TrimSpace(path)
		if !ok || path == "" || !vocabulary.ValidRepositoryAuthority(authority) {
			return nil, fmt.Errorf("SUBSTRATE_INSECURE_AUTHORITY_DOCS entry %q is not authority=path: it is a comma-separated list such as example.org=/path/to/authority.json", entry)
		}
		if _, dup := out[authority]; dup {
			return nil, fmt.Errorf("SUBSTRATE_INSECURE_AUTHORITY_DOCS names %s twice", authority)
		}
		out[authority] = path
	}
	return out, nil
}

// ParseLogLevel reads LOG_LEVEL: debug, info, warn or error, in any case.
// Empty is info, the default.
func ParseLogLevel(level string) (slog.Level, error) {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return slog.LevelInfo, fmt.Errorf("LOG_LEVEL is %q: it is debug, info, warn or error (info is the default)", level)
}

// The formats LOG_FORMAT names.
const (
	LogFormatText = "text"
	LogFormatJSON = "json"
)

// ParseLogFormat reads LOG_FORMAT: text or json, in any case. Empty is text,
// the default.
func ParseLogFormat(format string) (string, error) {
	switch strings.ToLower(format) {
	case "", LogFormatText:
		return LogFormatText, nil
	case LogFormatJSON:
		return LogFormatJSON, nil
	}
	return LogFormatText, fmt.Errorf("LOG_FORMAT is %q: it is text or json (text is the default)", format)
}

// httpURL refuses a set value that is not an absolute http or https URL with
// a host, and a port from 1 to 65535 when it names one, naming the variable
// and an example. url.Parse takes any run of digits as a port, which a
// browser then refuses as a postMessage target. Empty is unset, which each
// setting reads its own way.
func httpURL(name, raw, example string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
		port := u.Port()
		if p, perr := strconv.ParseUint(port, 10, 16); port == "" || (perr == nil && p > 0) {
			return nil
		}
	}
	return fmt.Errorf("%s is %q: it must be an absolute http or https URL with a host, such as %s", name, raw, example)
}

// originURL refuses a set value that is not an origin an issuer may be
// (RFC 8414 §2): https with a host and nothing after it, or http on a
// loopback host for a dev box.
func originURL(name, raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	ok := err == nil && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" &&
		(u.Scheme == "https" || (u.Scheme == "http" && (loopbackIP(u.Hostname()) || strings.EqualFold(u.Hostname(), "localhost"))))
	if ok {
		if port := u.Port(); port != "" {
			if p, perr := strconv.ParseUint(port, 10, 16); perr != nil || p == 0 {
				ok = false
			}
		}
	}
	// The issuer is the string as set (RFC 8414 §3.3 compares it as a
	// string), so it is refused unless it is already its own canonical
	// spelling: a lowercase scheme and host, nothing after the port.
	if ok && strings.TrimRight(raw, "/") != u.Scheme+"://"+strings.ToLower(u.Host) {
		ok = false
	}
	if !ok || u.ForceQuery || strings.HasSuffix(u.Host, ":") {
		return fmt.Errorf("%s is %q: it must be an https origin with no path, such as https://substrate.example.com (http only on a loopback host)", name, raw)
	}
	return nil
}

// ListenAddress is the host:port the server binds, or a refusal naming the
// setting and the address. A loopback BindAddress needs nothing more. Any
// other, every interface included, needs SUBSTRATE_INSECURE_ALLOW_CLEARTEXT,
// because the server never terminates TLS and the bind is the one point where
// it can tell that the socket is for more than this machine.
//
// `localhost` binds 127.0.0.1 itself rather than whatever the resolver
// answers for the name, so the loopback check and the socket cannot disagree.
func (c Config) ListenAddress() (string, error) {
	host := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(c.BindAddress), "["), "]")
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, c.Port)
	if loopbackIP(host) || c.InsecureAllowCleartext {
		return addr, nil
	}
	shown := strconv.Quote(host)
	if host == "" {
		shown += " (every interface)"
	}
	return "", fmt.Errorf("SUBSTRATE_BIND_ADDRESS is %s, so the server would listen on %s, which is not loopback, and it speaks plain HTTP: "+
		"passwords, TOTP codes and bearer tokens would reach the network unencrypted. Bind 127.0.0.1 and put a TLS terminator in front, "+
		"or, when only a TLS terminator or a loopback port mapping reaches this address, set SUBSTRATE_INSECURE_ALLOW_CLEARTEXT=true "+
		"(docs/operations.md, \"TLS and the reverse proxy\")", shown, addr)
}

// loopbackIP reports whether host is a loopback IP literal (127.0.0.0/8,
// ::1). A name is never loopback here, even one that resolves there today,
// because the answer must not depend on a resolver; ListenAddress spells
// `localhost` as 127.0.0.1 before it asks.
func loopbackIP(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateCredentialKey holds SUBSTRATE_CREDENTIAL_KEY to key material: the
// standard-base64 of exactly 32 bytes the sealed store uses as its AES-256
// key. A passphrase is refused rather than stretched, because a single hash
// over one turns a dictionary word into the key that unwraps every
// repository's DEK from a stolen database, and the strength of the deployment
// stops being an operator promise the code cannot inspect
// ([0024](../../docs/decisions/0024-the-credential-key-is-key-material-not-a-passphrase.md)).
// The message carries the generator command rather than describing the shape
// in prose.
func ValidateCredentialKey(key string) error {
	if key == "" {
		return errors.New("SUBSTRATE_CREDENTIAL_KEY is unset: every repository's DEK wraps under this key, so a host without it would store its secrets under a plain-marked wrap. Set it to base64 of 32 bytes (generate one with: openssl rand -base64 32)")
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		return errors.New("SUBSTRATE_CREDENTIAL_KEY must be key material, not a passphrase: base64 of exactly 32 bytes (generate one with: openssl rand -base64 32)")
	}
	return nil
}
