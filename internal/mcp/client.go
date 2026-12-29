package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	// TransportStreamableHTTP is the modern MCP HTTP transport (POST JSON-RPC
	// returning application/json or text/event-stream, with MCP-Session-Id).
	TransportStreamableHTTP = "streamablehttp"
	// TransportSSE is the legacy MCP HTTP+SSE transport (GET event stream
	// delivering an `endpoint` event, followed by POSTs to that endpoint).
	TransportSSE = "sse"

	DefaultClientTimeout  = 20 * time.Second
	DefaultClientMaxBytes = 4 << 20 // 4 MiB per response body
	MaxSchemaBytes        = 32 << 10
	MaxSchemaDepth        = 8
	MaxDiscoveredTools    = 500
	MaxListPages          = 20
	MaxToolDescriptionLen = 4096
	maxMetadataLen        = 256
	maxCursorLen          = 4096
	MaxResultTextLen      = 1 << 20
)

// ClientConfig configures a remote MCP client connection.
type ClientConfig struct {
	// ToolHeaders are sent only on a streamable HTTP call to the named tool,
	// never on discovery, initialization, notifications or another tool. Include
	// confidential values in Secrets, leaving public checkout pins visible.
	ToolHeaders map[string]map[string]string
	URL         string
	Transport   string
	Headers     map[string]string
	BearerToken string
	Secrets     []string
	Timeout     time.Duration
	MaxBytes    int64
	// MaxText bounds the text one call answers, MaxResultTextLen unless set.
	MaxText    int
	HTTPClient *http.Client
	// Renew answers a token to use in place of a bearer token the server
	// refused with 401, or "" when there is none and the refusal stands. An
	// error is the renewal's own failure, and the call answers ErrRenewFailed.
	// A client renews once and repeats the refused request once.
	Renew func(ctx context.Context, rejected string) (string, error)
}

// RemoteServerInfo holds metadata returned by MCP `initialize`.
type RemoteServerInfo struct {
	Name            string `json:"name,omitempty"`
	Version         string `json:"version,omitempty"`
	ProtocolVersion string `json:"protocolVersion,omitempty"`
}

// ToolAnnotations holds optional MCP safety annotations for one tool.
type ToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint,omitempty"`
	DestructiveHint bool `json:"destructiveHint,omitempty"`
	IdempotentHint  bool `json:"idempotentHint,omitempty"`
	OpenWorldHint   bool `json:"openWorldHint,omitempty"`
}

// RemoteTool is one tool descriptor returned by `tools/list`.
type RemoteTool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	InputSchema map[string]any  `json:"inputSchema,omitempty"`
	Annotations ToolAnnotations `json:"annotations,omitempty"`
	// Line is how a call of the tool reads, as its server declares it under
	// LineMetaKey. LineDropped says why a declared one was not kept.
	Line        *vocabulary.Line `json:"-"`
	LineDropped string           `json:"-"`
}

// LineMetaKey is the key of a tool's `_meta` that holds its line (decision
// record 0381), and maxLineLen what its JSON may measure.
const (
	LineMetaKey = "substrate.reamde.dev/line"
	maxLineLen  = 2 << 10
)

// DiscoverResult is the combined outcome of initialize + tools/list.
type DiscoverResult struct {
	ServerInfo RemoteServerInfo
	Tools      []RemoteTool
}

// CallResult keeps base64 image blocks separate from a tool's text.
type CallResult struct {
	Images  []string
	Content string
	IsError bool
}

// AuthChallengeError indicates an HTTP 401/403 challenge from a remote MCP server.
type AuthChallengeError struct {
	Status          int
	WWWAuthenticate string
}

func (e *AuthChallengeError) Error() string {
	return fmt.Sprintf("mcp client: server answered %d", e.Status)
}

var errTooLarge = errors.New("mcp client: response exceeded")

// UnansweredError is a tool's call that the server gave no answer to: nothing
// listened, the connection ended, or a proxy answered in the server's place.
type UnansweredError struct {
	// Begun is false where the server cannot have been asked to run the tool.
	Begun bool
	Err   error
}

func (e *UnansweredError) Error() string { return e.Err.Error() }
func (e *UnansweredError) Unwrap() error { return e.Err }

// unanswered makes err an UnansweredError where that is what it means. sent
// says whether the request went out. A redirect is an answer, and who gave up
// or set the wrong address needs to read that.
func unanswered(ctx context.Context, method string, sent bool, err error) error {
	var network net.Error
	var redirect *egress.RedirectError
	timeout := errors.As(err, &network) && network.Timeout()
	switch {
	case ctx.Err() != nil, errors.Is(err, errTooLarge), errors.As(err, &redirect), sent && timeout:
		return err
	case !sent && !timeout && !errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, syscall.EHOSTUNREACH):
		return err
	}
	return &UnansweredError{Begun: sent && method == "tools/call", Err: err}
}

type jsonRPCReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonRPCResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Client speaks JSON-RPC 2.0 to one remote MCP server over Streamable HTTP or legacy SSE.
type Client struct {
	cfg      ClientConfig
	baseURL  *url.URL
	http     *http.Client
	scrubber *strings.Replacer

	mu              sync.Mutex
	sessionID       string
	protocolVersion string
	nextID          atomic.Int64

	renewMu sync.Mutex
	renewed bool
}

// NormalizeTransport maps accepted transport spellings onto TransportStreamableHTTP or TransportSSE.
func NormalizeTransport(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "", "streamablehttp", "streamable_http":
		return TransportStreamableHTTP
	case "sse":
		return TransportSSE
	default:
		return strings.ToLower(strings.TrimSpace(t))
	}
}

// ValidateRemoteURL is shared by MCP and its OAuth endpoints. Reject
// forbidden literals before making a request. The dial gate checks every
// resolved address again. Never quote a URL that may contain credentials.
func ValidateRemoteURL(rawURL string) (*url.URL, error) {
	return validateURL(rawURL, false)
}

// ValidateServerURL is ValidateRemoteURL for the MCP server's own address,
// which only egress.DirectTransport dials and no browser opens. Where the
// operator allows addresses, it also takes a plain HTTP name, as a server on
// a home network has: the dial refuses it unless it resolves to one of them.
func ValidateServerURL(rawURL string) (*url.URL, error) {
	return validateURL(rawURL, true)
}

func validateURL(rawURL string, server bool) (*url.URL, error) {
	if len(rawURL) > 8192 || strings.ContainsAny(rawURL, " \\#") {
		return nil, errors.New("mcp client: invalid URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		(u.Scheme != "https" && u.Scheme != "http") || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("mcp client: expected an HTTPS URL without credentials or fragment")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return nil, errors.New("mcp client: invalid port")
		}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	addr, _ := netip.ParseAddr(host)
	if host == "" || addr.Zone() != "" {
		return nil, errors.New("mcp client: invalid address")
	}
	local := host == "localhost" || strings.HasSuffix(host, ".localhost")
	if u.Scheme == "http" || local || (addr.IsValid() && egress.Blocked(addr)) {
		// Plain HTTP is an exception for explicit addresses. A DNS answer
		// checked here could change to a public IP at the dial, so a name
		// passes only where the dial itself holds it to the allowlist.
		allow, _ := egress.ParseAllow(os.Getenv(egress.AllowVar))
		if server && !addr.IsValid() && host != "localhost" && len(allow) > 0 {
			return u, nil
		}
		for _, p := range allow {
			if p.Contains(addr.Unmap()) || (host == "localhost" &&
				(p.Contains(netip.MustParseAddr("127.0.0.1")) || p.Contains(netip.IPv6Loopback()))) {
				return u, nil
			}
		}
		return nil, fmt.Errorf("mcp client: use HTTPS and a public destination or an address allowed by %s", egress.AllowVar)
	}
	return u, nil
}

func newSecretReplacer(cfg ClientConfig) *strings.Replacer {
	seen := map[string]bool{}
	var items []string
	add := func(s string) {
		if s == "" {
			return
		}
		if !seen[s] {
			seen[s] = true
			items = append(items, s)
		}
		if esc, err := json.Marshal(s); err == nil && len(esc) >= 2 {
			inner := string(esc[1 : len(esc)-1])
			if inner != s && !seen[inner] {
				seen[inner] = true
				items = append(items, inner)
			}
		}
	}
	add(cfg.BearerToken)
	for _, v := range cfg.Headers {
		add(v)
	}
	for _, s := range cfg.Secrets {
		add(s)
	}
	if len(items) == 0 {
		return nil
	}
	sort.Slice(items, func(i, j int) bool { return len(items[i]) > len(items[j]) })
	var pairs []string
	for _, s := range items {
		pairs = append(pairs, s, "[redacted]")
	}
	return strings.NewReplacer(pairs...)
}

// NewClient constructs a remote MCP client validating URL, egress, redirects, and secret scrubbing.
func NewClient(cfg ClientConfig) (*Client, error) {
	u, err := ValidateServerURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	transport := NormalizeTransport(cfg.Transport)
	if transport != TransportStreamableHTTP && transport != TransportSSE {
		return nil, fmt.Errorf("mcp client: unsupported transport %q", cfg.Transport)
	}
	cfg.Transport = transport
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultClientTimeout
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = DefaultClientMaxBytes
	}
	if cfg.MaxText <= 0 {
		cfg.MaxText = MaxResultTextLen
	}
	var rt http.RoundTripper
	if cfg.HTTPClient != nil {
		rt = cfg.HTTPClient.Transport
	}
	if rt == nil {
		rt = egress.DirectTransport()
	}
	return &Client{
		cfg:             cfg,
		baseURL:         u,
		http:            egress.CredentialClient(rt, cfg.Timeout),
		scrubber:        newSecretReplacer(cfg),
		protocolVersion: Versions[0],
	}, nil
}

func (c *Client) scrub(s string) string {
	c.mu.Lock()
	scrubber := c.scrubber
	c.mu.Unlock()
	if scrubber == nil || s == "" {
		return s
	}
	return scrubber.Replace(s)
}

func (c *Client) scrubErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, machine.ErrLost) {
		return machine.ErrLost // what the transport says helps no caller
	}
	if errors.Is(err, ErrRenewFailed) {
		return ErrRenewFailed
	}
	var authErr *AuthChallengeError
	if errors.As(err, &authErr) {
		return &AuthChallengeError{Status: authErr.Status, WWWAuthenticate: bounded(c.scrub(authErr.WWWAuthenticate), maxCursorLen)}
	}
	return errors.New(bounded(c.scrub(err.Error()), MaxToolDescriptionLen))
}

func (c *Client) applyHeaders(req *http.Request, accept string) {
	for k, v := range c.cfg.Headers {
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "Content-Length") {
			continue
		}
		req.Header.Set(k, v)
	}
	if bearer := c.bearer(); bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	c.mu.Lock()
	sid := c.sessionID
	proto := c.protocolVersion
	c.mu.Unlock()
	if sid != "" {
		req.Header.Set("MCP-Session-Id", sid)
	}
	if proto != "" {
		req.Header.Set("MCP-Protocol-Version", proto)
	}
}

func (c *Client) bearer() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg.BearerToken
}

// ErrRenewFailed is a call whose refused token could not be renewed.
var ErrRenewFailed = errors.New("mcp: the server refused the access token and renewing it failed")

// do sends the request newRequest builds. A server may end an access token
// before its time, so a 401 renews the token and sends the request again. A
// 401 refuses the request before it runs, which makes the repeat safe for a
// tool call that writes. A 403 is about what the token may do, and a new
// one of the same grant would not change it.
func (c *Client) do(ctx context.Context, newRequest func() (*http.Request, error)) (*http.Response, error) {
	// Taken from the client and not read back from the request, so that no
	// header value travels on into the renewal and its errors.
	sent := c.bearer()
	req, err := newRequest()
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized || c.cfg.Renew == nil {
		return resp, err
	}
	renewed, err := c.renew(ctx, sent)
	if err == nil && !renewed {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if err != nil {
		// The cause stays behind: it comes from the store of the sign-in,
		// and a call's error is logged by callers that must not see it.
		return nil, ErrRenewFailed
	}
	if req, err = newRequest(); err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

// renew reports whether the client now holds a token other than rejected.
func (c *Client) renew(ctx context.Context, rejected string) (bool, error) {
	c.renewMu.Lock()
	defer c.renewMu.Unlock()
	if c.bearer() != rejected {
		return true, nil
	}
	if c.renewed {
		return false, nil
	}
	c.renewed = true
	token, err := c.cfg.Renew(ctx, rejected)
	if err != nil || token == "" || token == rejected {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Both tokens stay out of whatever the server answers from here on.
	c.cfg.Secrets = append(slices.Clone(c.cfg.Secrets), rejected)
	c.cfg.BearerToken = token
	c.scrubber = newSecretReplacer(c.cfg)
	return true, nil
}

func (c *Client) readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, c.cfg.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > c.cfg.MaxBytes {
		return nil, fmt.Errorf("%w %d bytes", errTooLarge, c.cfg.MaxBytes)
	}
	return data, nil
}

// Discover initializes an MCP session and lists all tools, sanitizing descriptions and schemas.
func (c *Client) Discover(ctx context.Context) (*DiscoverResult, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	if c.cfg.Transport == TransportSSE {
		return c.discoverSSE(ctx)
	}
	res, err := c.discoverStreamable(ctx)
	if err != nil {
		return nil, c.scrubErr(err)
	}
	return res, nil
}

// CallTool invokes one named remote MCP tool and returns scrubbed text content.
func (c *Client) CallTool(ctx context.Context, toolName string, args map[string]any) (*CallResult, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	if c.cfg.Transport == TransportSSE {
		return c.callToolSSE(ctx, toolName, args)
	}
	res, err := c.callToolStreamable(ctx, toolName, args)
	if errors.Is(err, machine.ErrLost) {
		return nil, machine.ErrCallLost
	}
	if none := new(UnansweredError); errors.As(err, &none) {
		return nil, &UnansweredError{Begun: none.Begun, Err: c.scrubErr(err)}
	}
	if err != nil {
		return nil, c.scrubErr(err)
	}
	return res, nil
}

func (c *Client) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, has := ctx.Deadline(); has {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, c.cfg.Timeout)
}

func (c *Client) initParams() map[string]any {
	return map[string]any{
		"protocolVersion": Versions[0],
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "substrate",
			"version": "1.0.0",
		},
	}
}

func (c *Client) discoverStreamable(ctx context.Context) (*DiscoverResult, error) {
	info, err := c.initializeStreamable(ctx)
	if err != nil {
		return nil, err
	}
	_ = c.notifyStreamable(ctx, "notifications/initialized", map[string]any{})
	tools, err := c.listToolsStreamable(ctx)
	if err != nil {
		return nil, err
	}
	return &DiscoverResult{ServerInfo: info, Tools: tools}, nil
}

func (c *Client) initializeStreamable(ctx context.Context) (RemoteServerInfo, error) {
	raw, err := c.postRPC(ctx, c.baseURL.String(), "initialize", c.initParams())
	if err != nil {
		return RemoteServerInfo{}, err
	}
	return c.parseInitResult(raw)
}

func (c *Client) parseInitResult(raw json.RawMessage) (RemoteServerInfo, error) {
	var parsed struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return RemoteServerInfo{}, fmt.Errorf("mcp client: decode initialize result: %w", err)
	}
	if parsed.ProtocolVersion != "" {
		if (!slices.Contains(Versions, parsed.ProtocolVersion) && parsed.ProtocolVersion != "2024-11-05") ||
			c.scrub(parsed.ProtocolVersion) != parsed.ProtocolVersion {
			return RemoteServerInfo{}, errors.New("mcp client: invalid protocol version")
		}
		c.mu.Lock()
		c.protocolVersion = parsed.ProtocolVersion
		c.mu.Unlock()
	}
	return RemoteServerInfo{
		Name:            bounded(c.scrub(parsed.ServerInfo.Name), maxMetadataLen),
		Version:         bounded(c.scrub(parsed.ServerInfo.Version), maxMetadataLen),
		ProtocolVersion: parsed.ProtocolVersion,
	}, nil
}

func (c *Client) listToolsStreamable(ctx context.Context) ([]RemoteTool, error) {
	var out []RemoteTool
	cursor := ""
	for range MaxListPages {
		var params any = map[string]any{}
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		raw, err := c.postRPC(ctx, c.baseURL.String(), "tools/list", params)
		if err != nil {
			return nil, err
		}
		items, next, err := c.parseToolsPage(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if len(out) >= MaxDiscoveredTools {
			out = out[:MaxDiscoveredTools]
			break
		}
		if next == "" {
			break
		}
		cursor = next
	}
	return out, nil
}

// An identifier has to survive discovery verbatim. Redacting part of
// one can alias a different operation or change the arguments it accepts.
var validToolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func bounded(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// Check decoded keys and values before schema normalization can truncate
// text. Defaults and enum members may themselves contain arbitrary JSON.
func (c *Client) safeSchema(v any, depth int) bool {
	if depth > 2*MaxSchemaDepth+2 {
		return false
	}
	switch x := v.(type) {
	case string:
		return !strings.ContainsRune(x, 0) && c.scrub(x) == x
	case map[string]any:
		for k, child := range x {
			if !c.safeSchema(k, depth) || !c.safeSchema(child, depth+1) {
				return false
			}
		}
	case []any:
		for _, child := range x {
			if !c.safeSchema(child, depth+1) {
				return false
			}
		}
	}
	return true
}

func (c *Client) parseToolsPage(raw json.RawMessage) ([]RemoteTool, string, error) {
	var parsed struct {
		Tools []struct {
			Name        string `json:"name"`
			Title       any    `json:"title"`
			Description string `json:"description"`
			InputSchema any    `json:"inputSchema"`
			Annotations *struct {
				Title           any  `json:"title"`
				ReadOnlyHint    bool `json:"readOnlyHint"`
				DestructiveHint bool `json:"destructiveHint"`
				IdempotentHint  bool `json:"idempotentHint"`
				OpenWorldHint   bool `json:"openWorldHint"`
			} `json:"annotations"`
			Meta any `json:"_meta"`
		} `json:"tools"`
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "", fmt.Errorf("mcp client: decode tools/list result: %w", err)
	}
	if len(parsed.NextCursor) > maxCursorLen || c.scrub(parsed.NextCursor) != parsed.NextCursor {
		return nil, "", errors.New("mcp client: invalid tools/list cursor")
	}
	out := make([]RemoteTool, 0, min(len(parsed.Tools), MaxDiscoveredTools))
	for _, t := range parsed.Tools {
		if len(out) == MaxDiscoveredTools {
			break
		}
		if !validToolName.MatchString(t.Name) || c.scrub(t.Name) != t.Name || !c.safeSchema(t.InputSchema, 0) {
			return nil, "", errors.New("mcp client: invalid tool descriptor")
		}
		desc := bounded(c.scrub(strings.TrimSpace(t.Description)), MaxToolDescriptionLen)
		title := c.toolTitle(t.Title)
		var ann ToolAnnotations
		if t.Annotations != nil {
			if title == "" {
				title = c.toolTitle(t.Annotations.Title)
			}
			ann = ToolAnnotations{
				ReadOnlyHint:    t.Annotations.ReadOnlyHint,
				DestructiveHint: t.Annotations.DestructiveHint,
				IdempotentHint:  t.Annotations.IdempotentHint,
				OpenWorldHint:   t.Annotations.OpenWorldHint,
			}
		}
		schema := discoveredSchema(t.Name, t.InputSchema)
		if schema == nil {
			return nil, "", errors.New("mcp client: invalid checkout descriptor")
		}
		tool := RemoteTool{Name: t.Name, Title: title, Description: desc, InputSchema: schema, Annotations: ann}
		if meta, _ := t.Meta.(map[string]any); meta[LineMetaKey] != nil {
			line, err := c.toolLine(meta[LineMetaKey], t.InputSchema, schema)
			if err != nil {
				tool.LineDropped = bounded(c.scrub(err.Error()), maxMetadataLen)
			}
			tool.Line = line
		}
		out = append(out, tool)
	}
	return out, parsed.NextCursor, nil
}

// toolTitle is a tool's title as a line shows it. What is no text is none.
func (c *Client) toolTitle(raw any) string {
	title, _ := raw.(string)
	return vocabulary.LineText(c.scrub(title))
}

// toolLine reads the line a server declares for a tool. An icon this substrate
// does not know becomes the plain one, since the list may grow. A line may not
// place an argument that the schema as sent marks as a secret: `writeOnly` does
// not survive the sanitized schema, which is what a call is rendered with.
func (c *Client) toolLine(raw, sent any, schema map[string]any) (*vocabulary.Line, error) {
	encoded, err := json.Marshal(raw)
	if err != nil || len(encoded) > maxLineLen {
		return nil, fmt.Errorf("the line is over %d bytes", maxLineLen)
	}
	given, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("the line is no object")
	}
	declared := map[string]any{}
	for _, key := range []string{"icon", "action", "doing", "done"} {
		if text, ok := given[key].(string); ok {
			declared[key] = c.scrub(text)
		}
	}
	if icon, ok := declared["icon"].(string); ok && !slices.Contains(vocabulary.LineIcons, icon) {
		delete(declared, "icon")
	}
	line, err := vocabulary.ParseLine(declared)
	if err != nil {
		return nil, err
	}
	if err := line.Check(schema); err != nil {
		return nil, err
	}
	source, _ := sent.(map[string]any)
	props, _ := source["properties"].(map[string]any)
	if line.Places(func(name string) bool {
		prop, _ := props[name].(map[string]any)
		return prop["writeOnly"] == true || prop["format"] == "password"
	}) {
		return nil, errors.New("the line places an argument that the schema marks as a secret")
	}
	return line, nil
}

// variablesKey says that a worker takes an environment's variables with a call
// of the tool (machine.VariablesKey).
const variablesKey = "x-substrate-variables"

// Keep the worker identity in the discovery cache only. The ordinary
// schema sanitizer strips it before constructing model-facing arguments.
func discoveredSchema(name string, raw any) map[string]any {
	schema := SanitizeSchema(raw)
	data, _ := raw.(map[string]any)
	if data[variablesKey] == true {
		schema[variablesKey] = true
	}
	meta, found := data["x-substrate-checkout"]
	if name != "workspace_preflight" || !found {
		return schema
	}
	block, _ := meta.(map[string]any)
	repo, r := block["repository"].(string)
	base, b := block["base"].(string)
	dir, d := block["directory"].(string)
	token, t := block["token"].(bool)
	if !r || !b || !d || !t || len(repo) > 256 || len(base) > 256 || len(dir) > 4096 {
		return nil
	}
	// Omitting runtime identifies the original Docker workers. Dropping an
	// explicit runtime here would silently give a different worker that identity.
	checkout := map[string]any{"repository": repo, "base": base, "directory": dir, "token": token}
	if runtime, present := block["runtime"]; present {
		if runtime != "docker" && runtime != "agentsubstrate" && runtime != "host" {
			return nil
		}
		checkout["runtime"] = runtime
	}
	if block["key"] == true { // machine.CheckoutKeyMark
		checkout["key"] = true
	}
	schema["x-substrate-checkout"] = checkout
	return schema
}

func (c *Client) callToolStreamable(ctx context.Context, toolName string, args map[string]any) (*CallResult, error) {
	c.mu.Lock()
	hasSession := c.sessionID != ""
	c.mu.Unlock()
	if !hasSession {
		if _, err := c.initializeStreamable(ctx); err != nil {
			return nil, err
		}
		_ = c.notifyStreamable(ctx, "notifications/initialized", map[string]any{})
	}
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.postRPC(ctx, c.baseURL.String(), "tools/call", map[string]any{
		"name":      toolName,
		"arguments": args,
	})
	if err != nil {
		return nil, err
	}
	return c.parseCallResult(raw)
}

func (c *Client) parseCallResult(raw json.RawMessage) (*CallResult, error) {
	var parsed struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
			Data     string `json:"data"`
			URI      string `json:"uri"`
			Resource *struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"resource"`
		} `json:"content"`
		StructuredContent any  `json:"structuredContent"`
		IsError           bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("mcp client: decode tools/call result: %w", err)
	}
	var parts, images []string
	for _, block := range parsed.Content {
		switch block.Type {
		case "text", "":
			if block.Text != "" {
				parts = append(parts, block.Text)
			}
		case "image":
			if block.Data != "" && len(images) < 4 {
				images = append(images, block.Data)
			} else {
				parts = append(parts, "[image content omitted]")
			}
		case "resource":
			if block.Resource != nil && block.Resource.Text != "" {
				parts = append(parts, block.Resource.Text)
			} else if block.Resource != nil && block.Resource.URI != "" {
				parts = append(parts, "[resource: "+block.Resource.URI+"]")
			}
		default:
			if block.Text != "" {
				parts = append(parts, block.Text)
			} else if block.URI != "" {
				parts = append(parts, fmt.Sprintf("[%s: %s]", block.Type, block.URI))
			} else {
				parts = append(parts, fmt.Sprintf("[%s content omitted]", block.Type))
			}
		}
	}
	if len(parts) == 0 && parsed.StructuredContent != nil {
		if encoded, err := json.Marshal(parsed.StructuredContent); err == nil {
			parts = append(parts, string(encoded))
		}
	}
	text := c.scrub(strings.Join(parts, "\n"))
	if len(text) > c.cfg.MaxText {
		text = text[:c.cfg.MaxText]
	}
	return &CallResult{Content: text, IsError: parsed.IsError, Images: images}, nil
}

func (c *Client) notifyStreamable(ctx context.Context, method string, params any) error {
	payload, err := json.Marshal(jsonRPCReq{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL.String(), bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		c.applyHeaders(req, "application/json, text/event-stream")
		return req, nil
	})
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	return nil
}

func (c *Client) postRPC(ctx context.Context, endpoint, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	payload, err := json.Marshal(jsonRPCReq{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}
	var sent atomic.Bool
	trace := &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }}
	resp, err := c.do(ctx, func() (*http.Request, error) {
		sent.Store(false)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		c.applyHeaders(req, "application/json, text/event-stream")
		if method == "tools/call" && endpoint == c.baseURL.String() {
			call, _ := params.(map[string]any)
			name, _ := call["name"].(string)
			for key, value := range c.cfg.ToolHeaders[name] {
				req.Header.Set(key, value)
			}
		}
		return req.WithContext(httptrace.WithClientTrace(ctx, trace)), nil
	})
	if err != nil {
		return nil, unanswered(ctx, method, sent.Load(), fmt.Errorf("mcp client: %s: %w", method, err))
	}
	defer func() { _ = resp.Body.Close() }()

	if sid := strings.TrimSpace(resp.Header.Get("MCP-Session-Id")); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, &AuthChallengeError{
			Status:          resp.StatusCode,
			WWWAuthenticate: resp.Header.Get("WWW-Authenticate"),
		}
	}
	switch resp.StatusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return nil, unanswered(ctx, method, true, fmt.Errorf("mcp client: %s: HTTP %d", method, resp.StatusCode))
	}
	body, err := c.readLimited(resp.Body)
	if err != nil {
		return nil, unanswered(ctx, method, true, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("mcp client: %s: HTTP %d", method, resp.StatusCode)
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/event-stream") {
		return decodeSSEResponse(body, id, method)
	}
	return decodeJSONRPCResponse(body, id, method)
}

func decodeJSONRPCResponse(body []byte, wantID int64, method string) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("mcp client: %s: empty response", method)
	}
	var list []jsonRPCResp
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("mcp client: %s: decode batch response: %w", method, err)
		}
	} else {
		var single jsonRPCResp
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, fmt.Errorf("mcp client: %s: decode response: %w", method, err)
		}
		list = []jsonRPCResp{single}
	}
	for _, r := range list {
		if idMatches(r.ID, wantID) {
			if r.Error != nil {
				return nil, fmt.Errorf("mcp client: %s: RPC error %d: %s", method, r.Error.Code, r.Error.Message)
			}
			return r.Result, nil
		}
	}
	return nil, fmt.Errorf("mcp client: %s: missing matching JSON-RPC id %d", method, wantID)
}

func decodeSSEResponse(body []byte, wantID int64, method string) (json.RawMessage, error) {
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64<<10), DefaultClientMaxBytes)
	var dataLines []string
	flush := func() (json.RawMessage, bool, error) {
		if len(dataLines) == 0 {
			return nil, false, nil
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = nil
		var r jsonRPCResp
		if err := json.Unmarshal([]byte(payload), &r); err != nil {
			return nil, false, nil
		}
		if !idMatches(r.ID, wantID) {
			return nil, false, nil
		}
		if r.Error != nil {
			return nil, true, fmt.Errorf("mcp client: %s: RPC error %d: %s", method, r.Error.Code, r.Error.Message)
		}
		return r.Result, true, nil
	}
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			if res, matched, err := flush(); matched {
				return res, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if res, matched, err := flush(); matched {
		return res, err
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("mcp client: %s: read sse: %w", method, err)
	}
	return nil, fmt.Errorf("mcp client: %s: SSE stream ended without response for id %d", method, wantID)
}

func idMatches(got any, want int64) bool {
	switch v := got.(type) {
	case float64:
		return int64(v) == want
	case int64:
		return v == want
	case json.Number:
		n, err := v.Int64()
		return err == nil && n == want
	case string:
		return v == strconv.FormatInt(want, 10)
	default:
		return false
	}
}

// --- Legacy SSE transport ----------------------------------------------------

type sseSession struct {
	client  *Client
	postURL string
	// The reader closes messages when the stream ends, so an answer that came
	// just before the end is still taken first. ended says why it ended and is
	// set before the close.
	messages chan jsonRPCResp
	ended    error
	cancel   context.CancelFunc
}

func (c *Client) openSSE(ctx context.Context) (*sseSession, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	resp, err := c.do(ctx, func() (*http.Request, error) { //nolint:bodyclose // closed in the SSE reader goroutine below
		req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, c.baseURL.String(), nil)
		if err != nil {
			return nil, err
		}
		c.applyHeaders(req, "text/event-stream")
		return req, nil
	})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("mcp client: open sse: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		_ = resp.Body.Close()
		cancel()
		return nil, &AuthChallengeError{
			Status:          resp.StatusCode,
			WWWAuthenticate: resp.Header.Get("WWW-Authenticate"),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("mcp client: open sse: HTTP %d", resp.StatusCode)
	}
	endpointCh := make(chan string, 1)
	sess := &sseSession{
		client:   c,
		messages: make(chan jsonRPCResp, 16),
		cancel:   cancel,
	}
	go func() {
		defer func() { _ = resp.Body.Close() }()
		scanner := bufio.NewScanner(io.LimitReader(resp.Body, c.cfg.MaxBytes))
		scanner.Buffer(make([]byte, 0, 64<<10), DefaultClientMaxBytes)
		var eventName string
		var dataLines []string
		sentEndpoint := false
		emit := func() {
			if len(dataLines) == 0 {
				eventName = ""
				return
			}
			data := strings.Join(dataLines, "\n")
			ev := eventName
			eventName = ""
			dataLines = nil
			if ev == "endpoint" && !sentEndpoint {
				sentEndpoint = true
				select {
				case endpointCh <- strings.TrimSpace(data):
				default:
				}
				return
			}
			var msg jsonRPCResp
			if err := json.Unmarshal([]byte(data), &msg); err == nil && msg.ID != nil {
				select {
				case sess.messages <- msg:
				case <-streamCtx.Done():
				}
			}
		}
		for scanner.Scan() {
			line := strings.TrimRight(scanner.Text(), "\r")
			if line == "" {
				emit()
				continue
			}
			switch {
			case strings.HasPrefix(line, "event:"):
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
		emit()
		sess.ended = io.EOF
		if err := scanner.Err(); err != nil {
			sess.ended = err
		}
		close(endpointCh)
		close(sess.messages)
	}()

	var rawEndpoint string
	select {
	case endpoint, open := <-endpointCh:
		if !open {
			cancel()
			return nil, fmt.Errorf("mcp client: sse stream closed before endpoint event: %w", sess.ended)
		}
		rawEndpoint = endpoint
	case <-streamCtx.Done():
		cancel()
		return nil, streamCtx.Err()
	}
	rel, err := url.Parse(rawEndpoint)
	if err != nil {
		cancel()
		return nil, errors.New("mcp client: invalid sse endpoint")
	}
	resolved := c.baseURL.ResolveReference(rel)
	// Legacy SSE MUST stay on the same origin as the configured server URL.
	if resolved.Scheme != c.baseURL.Scheme || !strings.EqualFold(resolved.Host, c.baseURL.Host) {
		cancel()
		return nil, errors.New("mcp client: refusing cross-origin sse endpoint")
	}
	if _, err := ValidateServerURL(resolved.String()); err != nil {
		cancel()
		return nil, err
	}
	sess.postURL = resolved.String()
	return sess, nil
}

func (s *sseSession) close() {
	s.cancel()
}

func (s *sseSession) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := s.client.nextID.Add(1)
	payload, err := json.Marshal(jsonRPCReq{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	resp, err := s.client.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.postURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		s.client.applyHeaders(req, "application/json, text/event-stream")
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	body, err := s.client.readLimited(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("mcp client: %s: HTTP %d", method, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusOK && len(bytes.TrimSpace(body)) > 0 {
		return decodeJSONRPCResponse(body, id, method)
	}
	for {
		select {
		case msg, open := <-s.messages:
			if !open {
				return nil, fmt.Errorf("mcp client: %s: sse closed: %w", method, s.ended)
			}
			if idMatches(msg.ID, id) {
				if msg.Error != nil {
					return nil, fmt.Errorf("mcp client: %s: RPC error %d: %s", method, msg.Error.Code, msg.Error.Message)
				}
				return msg.Result, nil
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (s *sseSession) notify(ctx context.Context, method string, params any) {
	payload, err := json.Marshal(jsonRPCReq{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return
	}
	resp, err := s.client.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.postURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		s.client.applyHeaders(req, "application/json")
		return req, nil
	})
	if err == nil {
		_ = resp.Body.Close()
	}
}

func (c *Client) discoverSSE(ctx context.Context) (*DiscoverResult, error) {
	sess, err := c.openSSE(ctx)
	if err != nil {
		return nil, c.scrubErr(err)
	}
	defer sess.close()

	rawInit, err := sess.call(ctx, "initialize", c.initParams())
	if err != nil {
		return nil, c.scrubErr(err)
	}
	info, err := c.parseInitResult(rawInit)
	if err != nil {
		return nil, c.scrubErr(err)
	}
	sess.notify(ctx, "notifications/initialized", map[string]any{})

	var out []RemoteTool
	cursor := ""
	for range MaxListPages {
		var params any = map[string]any{}
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		rawList, err := sess.call(ctx, "tools/list", params)
		if err != nil {
			return nil, c.scrubErr(err)
		}
		items, next, err := c.parseToolsPage(rawList)
		if err != nil {
			return nil, c.scrubErr(err)
		}
		out = append(out, items...)
		if len(out) >= MaxDiscoveredTools {
			out = out[:MaxDiscoveredTools]
			break
		}
		if next == "" {
			break
		}
		cursor = next
	}
	return &DiscoverResult{ServerInfo: info, Tools: out}, nil
}

func (c *Client) callToolSSE(ctx context.Context, toolName string, args map[string]any) (*CallResult, error) {
	sess, err := c.openSSE(ctx)
	if err != nil {
		return nil, c.scrubErr(err)
	}
	defer sess.close()

	rawInit, err := sess.call(ctx, "initialize", c.initParams())
	if err != nil {
		return nil, c.scrubErr(err)
	}
	if _, err := c.parseInitResult(rawInit); err != nil {
		return nil, c.scrubErr(err)
	}
	sess.notify(ctx, "notifications/initialized", map[string]any{})
	if args == nil {
		args = map[string]any{}
	}
	rawCall, err := sess.call(ctx, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": args,
	})
	if err != nil {
		return nil, c.scrubErr(err)
	}
	return c.parseCallResult(rawCall)
}

// --- Schema Sanitization -----------------------------------------------------

var allowedSchemaKeys = map[string]bool{
	"type": true, "properties": true, "required": true, "items": true,
	"additionalProperties": true, "enum": true, "description": true,
	"default": true, "format": true, "minimum": true, "maximum": true,
	"minLength": true, "maxLength": true, "minItems": true, "maxItems": true,
	"pattern": true, "anyOf": true, "oneOf": true, "allOf": true,
	"title": true, "nullable": true,
}

// SanitizeSchema normalizes an untrusted remote JSON Schema into an object
// schema accepted by LLM providers, stripping `$schema` and bounding depth/size.
func SanitizeSchema(raw any) map[string]any {
	fallback := map[string]any{"type": "object", "properties": map[string]any{}}
	src, ok := raw.(map[string]any)
	if !ok || len(src) == 0 {
		return fallback
	}
	cleaned, _ := sanitizeNode(src, 0, true).(map[string]any)
	if cleaned == nil {
		return fallback
	}
	cleaned["type"] = "object"
	if _, hasProps := cleaned["properties"]; !hasProps {
		cleaned["properties"] = map[string]any{}
	}
	encoded, err := json.Marshal(cleaned)
	if err == nil && len(encoded) <= MaxSchemaBytes {
		return cleaned
	}
	// Strip descriptions if oversized, otherwise fall back to permissive object.
	compact, _ := sanitizeNode(src, 0, false).(map[string]any)
	if compact != nil {
		compact["type"] = "object"
		if _, hasProps := compact["properties"]; !hasProps {
			compact["properties"] = map[string]any{}
		}
		if enc, err := json.Marshal(compact); err == nil && len(enc) <= MaxSchemaBytes {
			return compact
		}
	}
	return fallback
}

func sanitizeNode(v any, depth int, keepDesc bool) any {
	if depth > MaxSchemaDepth {
		return map[string]any{"type": "string"}
	}
	switch node := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(node))
		for k, val := range node {
			if !allowedSchemaKeys[k] {
				continue
			}
			if k == "description" && !keepDesc {
				continue
			}
			switch k {
			case "properties":
				if pm, ok := val.(map[string]any); ok {
					cleanProps := make(map[string]any, len(pm))
					for pk, pv := range pm {
						if len(cleanProps) >= 128 {
							break
						}
						if sub, ok := pv.(map[string]any); ok {
							cleanProps[pk] = sanitizeNode(sub, depth+1, keepDesc)
						}
					}
					out[k] = cleanProps
				}
			case "items", "additionalProperties":
				if sub, ok := val.(map[string]any); ok {
					out[k] = sanitizeNode(sub, depth+1, keepDesc)
				} else if b, ok := val.(bool); ok && k == "additionalProperties" {
					out[k] = b
				}
			case "anyOf", "oneOf", "allOf":
				if arr, ok := val.([]any); ok {
					cleanArr := make([]any, 0, len(arr))
					for _, item := range arr {
						if sub, ok := item.(map[string]any); ok {
							cleanArr = append(cleanArr, sanitizeNode(sub, depth+1, keepDesc))
						}
					}
					if len(cleanArr) > 0 {
						out[k] = cleanArr
					}
				}
			case "description":
				if s, ok := val.(string); ok {
					out[k] = bounded(s, 512)
				}
			case "required":
				if arr, ok := val.([]any); ok {
					out[k] = append([]any(nil), arr...)
				}
			case "enum":
				if arr, ok := val.([]any); ok && len(arr) <= 100 {
					out[k] = append([]any(nil), arr...)
				}
			case "type":
				if s, ok := val.(string); ok && s != "" {
					out[k] = s
				} else if arr, ok := val.([]any); ok && len(arr) > 0 {
					for _, item := range arr {
						if s, ok := item.(string); ok && s != "null" {
							out[k] = s
							break
						}
					}
				}
			default:
				out[k] = val
			}
		}
		if maps.Equal(out, map[string]any{}) {
			return map[string]any{"type": "string"}
		}
		return out
	default:
		return v
	}
}
