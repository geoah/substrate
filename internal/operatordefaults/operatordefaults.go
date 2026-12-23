// Package operatordefaults reads the operator's defaults file
// (SUBSTRATE_OPERATOR_DEFAULTS). The operator is whoever runs the deployment;
// an operator default is a key or an OAuth client the operator supplies, used
// only where a repository holds none of its own, and the file's budget is the
// allowance that bounds what the operator pays for one repository in one UTC
// day (docs/plans/host-defaults.md, decision 0235), set per repository where
// the file names one (decision 0314). The optional global limits apply to
// all repositories together. A deployment without the file has no operator
// defaults, and nothing in this package runs.
//
// The file holds no key material itself. Every credential is a reference, `{file:
// /path}` or `{env: NAME}`, resolved once at Load and held in this process
// only: no record, sealed value, changelog line or export ever carries it.
package operatordefaults

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/geoah/substrate/internal/embed"
	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/speech"
	"github.com/geoah/substrate/internal/vocabulary"
)

// maxFile bounds the defaults file. One listing every shipped provider with a
// dozen models each is a few kilobytes.
const maxFile = 256 << 10

// maxSecret bounds one key file: a vendor key or a client secret is under a
// kilobyte, so a file far past this is a wrong path.
const maxSecret = 16 << 10

// The cache TTL words an operator entry may name, as the llm/provider kind spells
// them (an enum value is a lowercase word, so the wire's `1h` cannot be one).
const (
	CacheTTLFiveMinutes = "fiveminutes"
	CacheTTLOneHour     = "onehour"
)

// Config is a defaults file that passed Load. Its maps are keyed by what each
// entry stands in for: an llm/provider row id, or a published package.
type Config struct {
	// Install is the published packages every repository is given (phase 2;
	// read and validated, acted on by nothing yet).
	Install []string
	// LLM is keyed by the llm/provider row id each entry serves.
	LLM map[string]*LLM
	// OAuthClients is keyed by the published provider package each client
	// signs in for (phase 2; read and validated, acted on by nothing yet).
	OAuthClients map[string]*OAuthClient
	// FunctionSecrets is keyed by the published provider package whose named
	// functions receive the key (phase 3; read and validated, acted on by
	// nothing yet).
	FunctionSecrets map[string]*FunctionSecret
	// Speech is keyed by the speech-to-text vendor each entry pays (one of
	// speech.Vendors).
	Speech map[string]*Speech
	// Budget is the allowance, per repository and UTC day, every
	// operator-paid call reserves against.
	Budget Budget
}

// The bounds of a live session's length, in seconds.
const (
	DefaultMaxLiveSeconds = 600
	MaxLiveSecondsCap     = 3600
)

// Speech is one speech-to-text vendor the operator pays for. The vendor's
// endpoints are fixed in internal/speech, so nothing here names a host.
type Speech struct {
	// ID is the vendor, one of speech.Vendors.
	ID     string
	APIKey Secret
	// BatchModel transcribes a recording sent whole.
	BatchModel string
	// LiveModel serves live sessions; empty offers none for this vendor.
	LiveModel string
	// CentsPerMinute is the price of a minute of audio in US cents, exact
	// digits.
	CentsPerMinute string
	// MaxLiveSeconds is the longest live session one mint allows, and what
	// it is charged at.
	MaxLiveSeconds int
	// BaseURL replaces the vendor's own https origin for the REST calls.
	// The file cannot set it; only a test's hand-built Config does, to reach
	// a fake vendor.
	BaseURL string
}

// LLM is one operator transport: everything a call on an empty,
// operator-listed llm/provider row is made with. None of it comes from the row.
type LLM struct {
	// ID is the llm/provider row id this entry serves.
	ID      string
	Wire    llm.Wire
	BaseURL string
	APIKey  Secret
	// Models are the only models the entry serves, each priced. A request
	// naming any other is refused.
	Models []Model
	// MaxOutputTokens is sent where a request names no completion ceiling and
	// caps one that names more; it is also what a reservation prices the
	// completion at.
	MaxOutputTokens int
	// TitleModel titles chat threads; empty titles a thread with the model it
	// ran. It is one of Models.
	TitleModel string
	// Defaults are request params under the agent's own, validated as a
	// provider row's are.
	Defaults map[string]any
	// Cache is the entry's cache block; nil is the wire's own default.
	Cache *Cache
	// Headers ride every request the entry makes.
	Headers []Header
	// Embeddings, on at most one entry of the file, is the embeddings
	// provider of a repository whose rows claim none.
	Embeddings *Embeddings
	// LiveWire, LiveBaseURL, and MaxLiveSeconds configure optional live
	// bidirectional voice sessions on this provider row.
	LiveWire       string
	LiveBaseURL    string
	MaxLiveSeconds int
}

// Model is one model an operator entry serves, with its prices in USD per million
// tokens as exact digits. The cache rates are optional, as on a provider row.
type Model struct {
	Model            string
	InputPer1M       string
	OutputPer1M      string
	CacheReadPer1M   string
	CacheWritePer1M  string
	InputAudioPer1M  string
	OutputAudioPer1M string
	Live             bool
	ContextWindow    int
}

// ModelIDs lists the models an entry serves, in the file's order.
func (l *LLM) ModelIDs() []string {
	out := make([]string, len(l.Models))
	for i, m := range l.Models {
		out[i] = m.Model
	}
	return out
}

// Model returns the entry's model named id.
func (l *LLM) Model(id string) (Model, bool) {
	for _, m := range l.Models {
		if m.Model == id {
			return m, true
		}
	}
	return Model{}, false
}

// Cache is an entry's cache block, as an llm/provider row's.
type Cache struct {
	// TTL is CacheTTLFiveMinutes, CacheTTLOneHour, or empty for the run's
	// own choice.
	TTL         string
	Key         bool
	Breakpoints bool
}

// Header is one request header an entry sends.
type Header struct {
	Name  string
	Value string
}

// Embeddings is the operator's embeddings provider: the model, bought on its
// entry's transport, and its price in USD per million input tokens.
type Embeddings struct {
	Model string
	Per1M string
}

// OAuthClient is an operator OAuth client for one published provider. The id and
// the secret are one pair, never mixed with a repository's own.
type OAuthClient struct {
	ClientID     string
	ClientSecret Secret
	// Notice is the operator's own words about the client, shown beside it (a
	// client in Google's Testing mode, say); empty for none.
	Notice string
}

// FunctionSecret is a key the operator hands to named functions of one published
// provider, priced per call in cents.
type FunctionSecret struct {
	APIKey    Secret
	Consumers []string
	// PricePerCall is cents per call of each consumer, exact digits, one per
	// consumer.
	PricePerCall map[string]string
}

// Budget sets the repository allowances and optional limits across them.
type Budget struct {
	// CentsPerDay is the allowance of every repository Repositories does not
	// name.
	CentsPerDay int64
	// Repositories is the allowance of each repository the file names, keyed
	// by the repository's name or id as the file wrote it (decision 0314).
	// The engine resolves the keys; this package only checks their shape.
	Repositories map[string]int64
	// Global is nil for a file that sets only repository allowances.
	Global *GlobalBudget
}

// GlobalBudget bounds all operator-paid calls together. The first three
// limits reset at midnight UTC. An in-flight call keeps its place across it.
type GlobalBudget struct {
	CentsPerDay    int64
	RequestsPerDay int64
	TokensPerDay   int64
	MaxConcurrent  int64
}

// Secret is key material read from a file or an environment variable. Its
// value never prints: String, GoString and every encoding answer the
// reference, so a Config handed to a log line carries no key.
type Secret struct {
	// File and Env are the reference as the defaults file wrote it; exactly one
	// is set.
	File  string
	Env   string
	value string
}

// Value is the key material itself, for the one call that pays with it.
func (s Secret) Value() string { return s.value }

// String names where the secret was read from, never its value.
func (s Secret) String() string {
	if s.File != "" {
		return "{file: " + s.File + "}"
	}
	if s.Env != "" {
		return "{env: " + s.Env + "}"
	}
	return "{}"
}

// GoString is String, so %#v does not print the value either.
func (s Secret) GoString() string { return s.String() }

// MarshalText is String, so no encoding carries the value.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// NewSecret is a secret holding value, for a test that builds a Config by
// hand. Load is the only path a running server takes.
func NewSecret(value string) Secret { return Secret{value: value} }

// EmbeddingsEntry is the one entry carrying `embeddings`, or nil.
func (c *Config) EmbeddingsEntry() *LLM {
	if c == nil {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(c.LLM)) {
		if c.LLM[id].Embeddings != nil {
			return c.LLM[id]
		}
	}
	return nil
}

// Packages is every published package the file names, under install,
// oauthClients and functionSecrets, sorted and without repeats.
func (c *Config) Packages() []string {
	set := map[string]bool{}
	for _, p := range c.Install {
		set[p] = true
	}
	for p := range c.OAuthClients {
		set[p] = true
	}
	for p := range c.FunctionSecrets {
		set[p] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// CheckPackages refuses a file naming a package the binary does not ship as a
// provider. It runs once the catalog has loaded, so it is a second step after
// Load, and the boot refuses on it the same way.
func (c *Config) CheckPackages(isProvider func(id string) bool) error {
	if c == nil {
		return nil
	}
	var bad []string
	for _, p := range c.Packages() {
		if !isProvider(p) {
			bad = append(bad, p)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("names %s, which this binary does not ship as a provider", strings.Join(bad, ", "))
	}
	return nil
}

// Load reads and validates the defaults file at path. An empty path is no
// defaults file: Load returns nil and no error, and the server behaves exactly as it
// does without the feature. Every refusal names the problem and never a key,
// because the caller refuses to boot on it and logs the text.
func Load(path string) (*Config, error) {
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("%q is not an absolute path", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxFile {
		return nil, fmt.Errorf("larger than %d bytes", maxFile)
	}
	return Parse(raw, filepath.Dir(path))
}

// Parse validates a defaults file's bytes and resolves its secrets. dir is where
// a relative `{file: ...}` would resolve against; a key file must be named by
// an absolute path, so dir is only quoted in a refusal.
func Parse(raw []byte, dir string) (*Config, error) {
	var doc document
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("is empty")
		}
		return nil, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("holds more than one YAML document")
	}
	return doc.validate(dir)
}

// document is the file as YAML spells it. Its key set is closed at every
// level (KnownFields), so a misspelled key is a refusal at boot rather than a
// setting that silently does nothing.
type document struct {
	Install         []string                      `yaml:"install"`
	LLM             map[string]*llmDoc            `yaml:"llm"`
	OAuthClients    map[string]*oauthClientDoc    `yaml:"oauthClients"`
	FunctionSecrets map[string]*functionSecretDoc `yaml:"functionSecrets"`
	Speech          map[string]*speechDoc         `yaml:"speech"`
	Budget          *budgetDoc                    `yaml:"budget"`
}

type speechDoc struct {
	APIKey         *secretDoc `yaml:"apiKey"`
	BatchModel     string     `yaml:"batchModel"`
	LiveModel      string     `yaml:"liveModel"`
	CentsPerMinute *decimal   `yaml:"centsPerMinute"`
	MaxLiveSeconds *int       `yaml:"maxLiveSeconds"`
}

type llmDoc struct {
	Wire            string         `yaml:"wire"`
	BaseURL         string         `yaml:"baseURL"`
	APIKey          *secretDoc     `yaml:"apiKey"`
	Models          []modelDoc     `yaml:"models"`
	MaxOutputTokens int            `yaml:"maxOutputTokens"`
	TitleModel      string         `yaml:"titleModel"`
	Defaults        map[string]any `yaml:"defaults"`
	Cache           *cacheDoc      `yaml:"cache"`
	Headers         []headerDoc    `yaml:"headers"`
	Embeddings      *embeddingsDoc `yaml:"embeddings"`
	LiveWire        string         `yaml:"liveWire"`
	LiveBaseURL     string         `yaml:"liveBaseURL"`
	MaxLiveSeconds  *int           `yaml:"maxLiveSeconds"`
}

type modelDoc struct {
	Model            string   `yaml:"model"`
	InputPer1M       *decimal `yaml:"inputPer1M"`
	OutputPer1M      *decimal `yaml:"outputPer1M"`
	CacheReadPer1M   *decimal `yaml:"cacheReadPer1M"`
	CacheWritePer1M  *decimal `yaml:"cacheWritePer1M"`
	InputAudioPer1M  *decimal `yaml:"inputAudioPer1M"`
	OutputAudioPer1M *decimal `yaml:"outputAudioPer1M"`
	Live             bool     `yaml:"live"`
	ContextWindow    int      `yaml:"contextWindow"`
}

type cacheDoc struct {
	TTL         string `yaml:"ttl"`
	Key         bool   `yaml:"key"`
	Breakpoints bool   `yaml:"breakpoints"`
}

type headerDoc struct {
	Name  string `yaml:"name"`
	Value string `yaml:"value"`
}

type embeddingsDoc struct {
	Model string   `yaml:"model"`
	Per1M *decimal `yaml:"per1M"`
}

type oauthClientDoc struct {
	ClientID     string     `yaml:"clientId"`
	ClientSecret *secretDoc `yaml:"clientSecret"`
	Notice       string     `yaml:"notice"`
}

type functionSecretDoc struct {
	APIKey       *secretDoc          `yaml:"apiKey"`
	Consumers    []string            `yaml:"consumers"`
	PricePerCall map[string]*decimal `yaml:"pricePerCall"`
}

type budgetDoc struct {
	CentsPerDay  *int64                          `yaml:"centsPerDay"`
	Repositories map[string]*repositoryBudgetDoc `yaml:"repositories"`
	Global       yaml.Node                       `yaml:"global"`
}

// Read the node itself so an empty block cannot disable the gate and YAML
// cannot silently truncate fractional limits. Require a request bound even
// where every price in the file is zero.
func globalBudget(n yaml.Node) (*GlobalBudget, error) {
	if n.Kind == 0 {
		return nil, nil
	}
	var fields map[string]yaml.Node
	if n.Kind != yaml.MappingNode || n.Decode(&fields) != nil {
		return nil, errors.New("budget.global requires centsPerDay, requestsPerDay, tokensPerDay and maxConcurrent")
	}
	var g GlobalBudget
	for _, field := range []struct {
		name string
		dest *int64
	}{
		{"centsPerDay", &g.CentsPerDay},
		{"requestsPerDay", &g.RequestsPerDay},
		{"tokensPerDay", &g.TokensPerDay},
		{"maxConcurrent", &g.MaxConcurrent},
	} {
		v := fields[field.name]
		if v.ShortTag() != "!!int" || v.Decode(field.dest) != nil || *field.dest < 0 {
			return nil, fmt.Errorf("budget.global.%s is required and must be a whole number at or above 0", field.name)
		}
		delete(fields, field.name)
	}
	if len(fields) != 0 {
		return nil, fmt.Errorf("budget.global: unknown key %q", slices.Sorted(maps.Keys(fields))[0])
	}
	return &g, nil
}

type repositoryBudgetDoc struct {
	CentsPerDay *int64 `yaml:"centsPerDay"`
}

// secretDoc is a key reference: a mapping with exactly one of `file` and
// `env`. A scalar is refused without quoting it, because a scalar in this
// position is most likely the key itself.
type secretDoc struct {
	File string
	Env  string
}

func (s *secretDoc) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: key material is read from a file or an environment variable: write {file: /path} or {env: NAME}, never the key itself", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if v.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: %s is a path or a variable name", v.Line, k.Value)
		}
		switch k.Value {
		case "file":
			s.File = v.Value
		case "env":
			s.Env = v.Value
		default:
			return fmt.Errorf("line %d: unknown key %q in a key reference (the keys are file, env)", k.Line, k.Value)
		}
	}
	if (s.File == "") == (s.Env == "") {
		return fmt.Errorf("line %d: a key reference names exactly one of file and env", n.Line)
	}
	return nil
}

// decimal is a non-negative price as exact digits. A quoted string and a bare
// YAML number are both read from the node's own text, so a price never rides
// a float on its way in.
type decimal string

var reDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func (d *decimal) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode || !reDecimal.MatchString(n.Value) {
		return fmt.Errorf("line %d: a price is a non-negative decimal such as \"1.25\"", n.Line)
	}
	*d = decimal(n.Value)
	return nil
}

func (d *decimal) String() string {
	if d == nil {
		return ""
	}
	return string(*d)
}

// reHeaderName is RFC 9110's token, the grammar of a field name.
var reHeaderName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func (d *document) validate(dir string) (*Config, error) {
	c := &Config{
		LLM:             map[string]*LLM{},
		OAuthClients:    map[string]*OAuthClient{},
		FunctionSecrets: map[string]*FunctionSecret{},
	}
	if d.Budget == nil || d.Budget.CentsPerDay == nil {
		return nil, errors.New("budget.centsPerDay is required: every operator-paid call reserves against it")
	}
	if *d.Budget.CentsPerDay < 0 {
		return nil, errors.New("budget.centsPerDay is a whole number of cents at or above 0")
	}
	c.Budget.CentsPerDay = *d.Budget.CentsPerDay
	global, err := globalBudget(d.Budget.Global)
	if err != nil {
		return nil, err
	}
	c.Budget.Global = global
	for _, key := range slices.Sorted(maps.Keys(d.Budget.Repositories)) {
		doc := d.Budget.Repositories[key]
		if !vocabulary.ValidRepositoryID(key) && !vocabulary.ValidRepositoryAuthority(key) {
			return nil, fmt.Errorf("budget.repositories: %q is not a repository's full name (one with a dot) or its id", key)
		}
		if doc == nil || doc.CentsPerDay == nil {
			return nil, fmt.Errorf("budget.repositories.%s: centsPerDay is required", key)
		}
		if *doc.CentsPerDay < 0 {
			return nil, fmt.Errorf("budget.repositories.%s: centsPerDay is a whole number of cents at or above 0", key)
		}
		if c.Budget.Repositories == nil {
			c.Budget.Repositories = map[string]int64{}
		}
		c.Budget.Repositories[key] = *doc.CentsPerDay
	}

	seen := map[string]bool{}
	for i, p := range d.Install {
		if err := checkPackage(p); err != nil {
			return nil, fmt.Errorf("install[%d]: %w", i, err)
		}
		if seen[p] {
			return nil, fmt.Errorf("install[%d]: %s is listed twice", i, p)
		}
		seen[p] = true
		c.Install = append(c.Install, p)
	}

	var embedders []string
	for _, id := range slices.Sorted(maps.Keys(d.LLM)) {
		entry, err := d.LLM[id].validate(id, dir)
		if err != nil {
			return nil, fmt.Errorf("llm.%s: %w", id, err)
		}
		if entry.Embeddings != nil {
			embedders = append(embedders, id)
		}
		c.LLM[id] = entry
	}
	if len(embedders) > 1 {
		return nil, fmt.Errorf("llm: %s each name embeddings; the file serves embeddings from one entry", strings.Join(embedders, ", "))
	}

	for _, p := range slices.Sorted(maps.Keys(d.OAuthClients)) {
		doc := d.OAuthClients[p]
		if err := checkPackage(p); err != nil {
			return nil, fmt.Errorf("oauthClients.%s: %w", p, err)
		}
		if doc == nil {
			return nil, fmt.Errorf("oauthClients.%s: clientId and clientSecret are required", p)
		}
		if strings.TrimSpace(doc.ClientID) == "" {
			return nil, fmt.Errorf("oauthClients.%s: clientId is required", p)
		}
		secret, err := resolve(doc.ClientSecret, dir)
		if err != nil {
			return nil, fmt.Errorf("oauthClients.%s.clientSecret: %w", p, err)
		}
		c.OAuthClients[p] = &OAuthClient{
			ClientID: strings.TrimSpace(doc.ClientID), ClientSecret: secret,
			Notice: strings.TrimSpace(doc.Notice),
		}
	}

	for _, p := range slices.Sorted(maps.Keys(d.FunctionSecrets)) {
		doc := d.FunctionSecrets[p]
		if err := checkPackage(p); err != nil {
			return nil, fmt.Errorf("functionSecrets.%s: %w", p, err)
		}
		if doc == nil {
			return nil, fmt.Errorf("functionSecrets.%s: apiKey, consumers and pricePerCall are required", p)
		}
		key, err := resolve(doc.APIKey, dir)
		if err != nil {
			return nil, fmt.Errorf("functionSecrets.%s.apiKey: %w", p, err)
		}
		if len(doc.Consumers) == 0 {
			return nil, fmt.Errorf("functionSecrets.%s: consumers names the functions that receive the key, and is required", p)
		}
		fs := &FunctionSecret{APIKey: key, PricePerCall: map[string]string{}}
		for _, name := range doc.Consumers {
			if !vocabulary.ValidName(name) {
				return nil, fmt.Errorf("functionSecrets.%s.consumers: %q is not a function name", p, name)
			}
			if slices.Contains(fs.Consumers, name) {
				return nil, fmt.Errorf("functionSecrets.%s.consumers: %s is listed twice", p, name)
			}
			price := doc.PricePerCall[name]
			if price == nil {
				return nil, fmt.Errorf("functionSecrets.%s.pricePerCall: %s has no price; every consumer is priced per call", p, name)
			}
			fs.Consumers = append(fs.Consumers, name)
			fs.PricePerCall[name] = price.String()
		}
		for name := range doc.PricePerCall {
			if !slices.Contains(fs.Consumers, name) {
				return nil, fmt.Errorf("functionSecrets.%s.pricePerCall: %s is not one of its consumers", p, name)
			}
		}
		c.FunctionSecrets[p] = fs
	}

	for _, id := range slices.Sorted(maps.Keys(d.Speech)) {
		entry, err := d.Speech[id].validate(id, dir)
		if err != nil {
			return nil, fmt.Errorf("speech.%s: %w", id, err)
		}
		if c.Speech == nil {
			c.Speech = map[string]*Speech{}
		}
		c.Speech[id] = entry
	}
	return c, nil
}

func (d *speechDoc) validate(id, dir string) (*Speech, error) {
	if !slices.Contains(speech.Vendors(), id) {
		return nil, fmt.Errorf("is not a speech vendor this binary speaks (%s)", strings.Join(speech.Vendors(), ", "))
	}
	if d == nil {
		return nil, errors.New("apiKey, batchModel and centsPerMinute are required")
	}
	key, err := resolve(d.APIKey, dir)
	if err != nil {
		return nil, fmt.Errorf("apiKey: %w", err)
	}
	e := &Speech{ID: id, APIKey: key, BatchModel: strings.TrimSpace(d.BatchModel), LiveModel: strings.TrimSpace(d.LiveModel)}
	if e.BatchModel == "" {
		return nil, errors.New("batchModel is required")
	}
	if !reModelID.MatchString(e.BatchModel) {
		return nil, fmt.Errorf("batchModel %q is not a model id", e.BatchModel)
	}
	if e.LiveModel != "" && !reModelID.MatchString(e.LiveModel) {
		return nil, fmt.Errorf("liveModel %q is not a model id", e.LiveModel)
	}
	if e.LiveModel != "" && !slices.Contains(speech.LiveVendors(), id) {
		return nil, fmt.Errorf("liveModel: %s cannot be told to end a live session, so one would run on the operator's key without a bound; live sessions are offered on %s",
			id, strings.Join(speech.LiveVendors(), " and "))
	}
	if d.CentsPerMinute == nil {
		return nil, errors.New("centsPerMinute is required: every operator-paid minute is priced")
	}
	e.CentsPerMinute = d.CentsPerMinute.String()
	e.MaxLiveSeconds = DefaultMaxLiveSeconds
	if d.MaxLiveSeconds != nil {
		if *d.MaxLiveSeconds < 1 || *d.MaxLiveSeconds > MaxLiveSecondsCap {
			return nil, fmt.Errorf("maxLiveSeconds is a whole number of seconds from 1 to %d", MaxLiveSecondsCap)
		}
		e.MaxLiveSeconds = *d.MaxLiveSeconds
	}
	return e, nil
}

// reModelID is a vendor's model id: it rides a URL's query and a form field,
// so it holds no character either would have to escape.
var reModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func (d *llmDoc) validate(id, dir string) (*LLM, error) {
	if !vocabulary.ValidID(id) {
		return nil, errors.New("is not an llm/provider record id")
	}
	if d == nil {
		return nil, errors.New("wire, apiKey, models and maxOutputTokens are required")
	}
	e := &LLM{
		ID: id, Wire: llm.Wire(d.Wire), TitleModel: d.TitleModel, Defaults: d.Defaults,
		LiveWire: strings.TrimSpace(d.LiveWire), LiveBaseURL: strings.TrimSpace(d.LiveBaseURL),
	}
	if e.LiveWire != "" && e.LiveWire != "geminilive" && e.LiveWire != "sonioxomnio" && e.LiveWire != "openairealtime" && e.LiveWire != "openailive" {
		return nil, fmt.Errorf("liveWire %q is one of geminilive, sonioxomnio, openairealtime, openailive", e.LiveWire)
	}
	if e.LiveBaseURL != "" {
		u, err := url.Parse(e.LiveBaseURL)
		if err != nil || u.Scheme != "wss" || u.Host == "" || u.User != nil {
			return nil, errors.New("liveBaseURL is a wss URL with a host and no credentials in it")
		}
	}
	if d.MaxLiveSeconds != nil {
		if *d.MaxLiveSeconds < 1 || *d.MaxLiveSeconds > MaxLiveSecondsCap {
			return nil, fmt.Errorf("maxLiveSeconds is a whole number of seconds from 1 to %d", MaxLiveSecondsCap)
		}
		e.MaxLiveSeconds = *d.MaxLiveSeconds
	}
	policy, known := e.Wire.Policy()
	if !known {
		return nil, fmt.Errorf("wire %q is not one of %s", d.Wire, llm.WireNames())
	}
	e.BaseURL = strings.TrimSpace(d.BaseURL)
	if e.BaseURL == "" && policy.RequiresBaseURL {
		return nil, fmt.Errorf("baseURL is required: the %s wire has no endpoint of its own", e.Wire)
	}
	if e.BaseURL != "" {
		u, err := url.Parse(e.BaseURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, errors.New("baseURL is an https URL with a host and no credentials in it")
		}
	}
	key, err := resolve(d.APIKey, dir)
	if err != nil {
		return nil, fmt.Errorf("apiKey: %w", err)
	}
	e.APIKey = key
	if len(d.Models) == 0 {
		return nil, errors.New("models is required: the entry serves only the models it lists, each priced")
	}
	for i, m := range d.Models {
		if strings.TrimSpace(m.Model) == "" {
			return nil, fmt.Errorf("models[%d]: model is required", i)
		}
		if _, dup := e.Model(m.Model); dup {
			return nil, fmt.Errorf("models[%d]: %s is listed twice", i, m.Model)
		}
		if m.InputPer1M == nil || m.OutputPer1M == nil {
			return nil, fmt.Errorf("models[%d]: %s has no price; inputPer1M and outputPer1M are required", i, m.Model)
		}
		if m.ContextWindow < 0 {
			return nil, fmt.Errorf("models[%d]: contextWindow is a token count at or above 0", i)
		}
		e.Models = append(e.Models, Model{
			Model: m.Model, InputPer1M: m.InputPer1M.String(), OutputPer1M: m.OutputPer1M.String(),
			CacheReadPer1M: m.CacheReadPer1M.String(), CacheWritePer1M: m.CacheWritePer1M.String(),
			InputAudioPer1M: m.InputAudioPer1M.String(), OutputAudioPer1M: m.OutputAudioPer1M.String(),
			Live: m.Live, ContextWindow: m.ContextWindow,
		})
	}
	if d.MaxOutputTokens < 1 {
		return nil, errors.New("maxOutputTokens is required: a positive whole number of tokens, the most one operator-paid completion may write")
	}
	e.MaxOutputTokens = d.MaxOutputTokens
	if e.TitleModel != "" {
		if _, ok := e.Model(e.TitleModel); !ok {
			return nil, fmt.Errorf("titleModel %s is not one of models", e.TitleModel)
		}
	}
	if len(d.Defaults) > 0 {
		if _, ok := d.Defaults[vocabulary.AgentParamEngineGuidance]; ok {
			return nil, fmt.Errorf("defaults.%s is an agent's own, not a request param", vocabulary.AgentParamEngineGuidance)
		}
		if _, err := vocabulary.ParseAgentParams(d.Defaults); err != nil {
			return nil, fmt.Errorf("defaults.%w", err)
		}
	}
	if d.Cache != nil {
		switch d.Cache.TTL {
		case "", CacheTTLFiveMinutes, CacheTTLOneHour:
		default:
			return nil, fmt.Errorf("cache.ttl %q is one of %s, %s", d.Cache.TTL, CacheTTLFiveMinutes, CacheTTLOneHour)
		}
		e.Cache = &Cache{TTL: d.Cache.TTL, Key: d.Cache.Key, Breakpoints: d.Cache.Breakpoints}
	}
	for i, h := range d.Headers {
		if !reHeaderName.MatchString(h.Name) {
			return nil, fmt.Errorf("headers[%d]: %q is not a header name", i, h.Name)
		}
		if strings.ContainsAny(h.Value, "\r\n\x00") {
			return nil, fmt.Errorf("headers[%d]: the value of %s holds a line break", i, h.Name)
		}
		// Go's transport replays a request carrying either header after a
		// lost response on a reused connection, inside one Do: a second
		// billable attempt the reservation never admitted, and that
		// RetryOnlyUnbilled cannot see.
		switch http.CanonicalHeaderKey(h.Name) {
		case "Idempotency-Key", "X-Idempotency-Key":
			return nil, fmt.Errorf("headers[%d]: %s makes the HTTP transport replay a request it may already have been billed for", i, h.Name)
		}
		for _, prior := range e.Headers {
			if http.CanonicalHeaderKey(prior.Name) == http.CanonicalHeaderKey(h.Name) {
				return nil, fmt.Errorf("headers[%d]: %s is listed twice", i, h.Name)
			}
		}
		e.Headers = append(e.Headers, Header(h))
	}
	if d.Embeddings != nil {
		if !policy.Embeddings {
			return nil, fmt.Errorf("embeddings: the %s wire has no embeddings endpoint; embeddings are bought on the openai wire", e.Wire)
		}
		model := strings.TrimSpace(d.Embeddings.Model)
		if model == "" {
			return nil, errors.New("embeddings.model is required")
		}
		dim, ok := embed.ModelDim(model)
		if !ok {
			return nil, fmt.Errorf("embeddings.model %s: its width is not known here; name one of %s", model, strings.Join(embed.KnownModels(), ", "))
		}
		if dim != embed.Dim {
			return nil, fmt.Errorf("embeddings.model %s is %d wide; stored vectors are %d wide", model, dim, embed.Dim)
		}
		if d.Embeddings.Per1M == nil {
			return nil, fmt.Errorf("embeddings: %s has no price; per1M is required", model)
		}
		e.Embeddings = &Embeddings{Model: model, Per1M: d.Embeddings.Per1M.String()}
	}
	return e, nil
}

// checkPackage refuses a string that is not a package identity,
// `<authority>/<package>`.
func checkPackage(p string) error {
	authority, name := vocabulary.SplitPackageRef(p)
	if authority == "" || !vocabulary.ValidAuthority(authority) || !vocabulary.ValidPackage(name) {
		return fmt.Errorf("%q is not a package identity, <authority>/<package>", p)
	}
	return nil
}

// resolve reads one key reference. A missing file, an unset variable and an
// empty value are each refused: an operator that meant to pay for a slot and
// boots without its key would hand every repository a slot that fails.
func resolve(ref *secretDoc, dir string) (Secret, error) {
	if ref == nil {
		return Secret{}, errors.New("is required: {file: /path} or {env: NAME}")
	}
	s := Secret{File: ref.File, Env: ref.Env}
	if ref.File != "" {
		if !filepath.IsAbs(ref.File) {
			return Secret{}, fmt.Errorf("file %q is not an absolute path (the defaults file is in %s)", ref.File, dir)
		}
		f, err := os.Open(ref.File)
		if err != nil {
			return Secret{}, fmt.Errorf("file %s: %w", ref.File, errors.Unwrap(err))
		}
		defer func() { _ = f.Close() }()
		raw, err := io.ReadAll(io.LimitReader(f, maxSecret+1))
		if err != nil {
			return Secret{}, fmt.Errorf("file %s: %w", ref.File, err)
		}
		if len(raw) > maxSecret {
			return Secret{}, fmt.Errorf("file %s is larger than %d bytes, which no key is", ref.File, maxSecret)
		}
		s.value = strings.TrimSpace(string(raw))
		if s.value == "" {
			return Secret{}, fmt.Errorf("file %s is empty", ref.File)
		}
		return s, nil
	}
	v, ok := os.LookupEnv(ref.Env)
	if !ok {
		return Secret{}, fmt.Errorf("env %s is not set", ref.Env)
	}
	s.value = strings.TrimSpace(v)
	if s.value == "" {
		return Secret{}, fmt.Errorf("env %s is empty", ref.Env)
	}
	return s, nil
}
