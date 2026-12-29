package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	mcpStatusPending     = "pending"
	mcpStatusAuthorizing = "authorizing"
	mcpStatusConnected   = "connected"
	mcpStatusError       = "error"
	mcpStatusDisabled    = "disabled"

	mcpPolicyReadonly  = "readonly"
	mcpPolicyReadwrite = "readwrite"
	mcpApprovalNone    = "none"

	mcpRefreshPassBudget = 2 * time.Minute
	mcpDefaultRefreshMin = 360
	mcpDefaultTimeoutSec = 20
)

var (
	reMCPIdentStrip    = regexp.MustCompile(`[^a-zA-Z0-9_]+`)
	reMCPAlphaPrefix   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,23}$`)
	reMCPModelToolName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
)

// resolvedMCPTool binds one cached remote MCP tool to a resolved server row
// and policy evaluation for one agent loop turn or approved call.
type resolvedMCPTool struct {
	wireName          string
	serverID          string
	serverLabel       string
	sandbox           bool
	registered        bool
	automatic         bool
	closesEmpty       bool // it is workspace_close, and an empty draft needs no approval in Auto
	targetDigest      string
	desktopConnection string
	remoteName        string
	takesVariables    bool // its worker takes the environment's variables with a call
	plainVariables    []string
	secretVariables   []string
	title             string
	line              *vocabulary.Line // how a call reads, as its server declares it
	secrets           []string         // its secret arguments, nil where not known
	description       string
	inputSchema       map[string]any
	effect            string
	approval          string
	maxResultBytes    int
	timeoutSeconds    int
}

// RefreshMCPServer connects to one configured llm/mcpserver record, runs MCP
// initialize + tools/list under egress confinement, persists discoveredTools and
// status under substrate.ActorSystem, and returns the updated summary.
func (ds *dataset) RefreshMCPServer(ctx context.Context, actor substrate.Actor, id string) (*substrate.MCPServerRefresh, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: mcpserver id is required", substrate.ErrValidation)
	}
	if _, scoped := substrate.ScopesFrom(ctx); scoped && actor != "" {
		return nil, fmt.Errorf("%w: an app's token does not refresh an mcp server", substrate.ErrForbidden)
	}
	if actor != "" {
		ty, err := ds.resolveType(vocabulary.KindLLMMCPServer)
		if err != nil {
			return nil, err
		}
		if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
			return nil, err
		}
	}
	canonical, err := ds.canonicalOf(ctx, ds.db, eref{Kind: vocabulary.KindLLMMCPServer, ID: id})
	if err != nil {
		return nil, err
	}
	row, err := ds.loadRowDB(ctx, canonical)
	if err != nil {
		return nil, err
	}
	if row == nil || row.DeletedAt != nil {
		return nil, fmt.Errorf("%w: mcpserver %s", substrate.ErrNotFound, id)
	}
	return ds.refreshOneMCPServer(ctx, row)
}

// RefreshMCPServers runs background discovery refresh for all enabled
// llm/mcpserver records whose refresh interval has elapsed or that stopped
// working, and then settles the alerts of those that stopped.
func (ds *dataset) RefreshMCPServers(ctx context.Context) (int, error) {
	refreshed, err := ds.refreshDueMCPServers(ctx)
	// After the refreshes, so that no alert speaks of a connection that was
	// not tried again, and outside their budget, which one slow server can use
	// up.
	if err := ds.settleConnectionAlerts(ctx); err != nil {
		ds.svc.log.Warn("substrate: settle the alerts of the mcp servers", "error", err)
	}
	return refreshed, err
}

func (ds *dataset) refreshDueMCPServers(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpRefreshPassBudget)
	defer cancel()
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMMCPServer)
	if err != nil {
		return 0, err
	}
	now := nowUTC()
	refreshed := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return refreshed, ctx.Err()
		}
		if !mcpServerEnabled(row) {
			continue
		}
		// Its machine's worker reads its tools, once they are ready.
		if machine.IsURL(propString(row, "url")) {
			continue
		}
		// Never hammer an awaiting-OAuth server before consent lands.
		if propString(row, "status") == mcpStatusAuthorizing {
			continue
		}
		// Nor ask a provider twice a minute that the token pass has just asked
		// in vain.
		if propString(row, "status") == mcpStatusError && mcpTokenDue(row, now) {
			continue
		}
		refreshMin := mcpRefreshMinutes(row)
		if last := propString(row, "discoveredAt"); last != "" && propString(row, "failingSince") == "" {
			if t, err := time.Parse(time.RFC3339Nano, last); err == nil {
				if t.Add(time.Duration(refreshMin) * time.Minute).After(now) {
					continue
				}
			}
		}
		if _, err := ds.refreshOneMCPServer(ctx, row); err != nil {
			ds.svc.log.Warn("substrate: mcp refresh pass failed", "server", row.ID, "error", err)
			continue
		}
		refreshed++
	}
	return refreshed, nil
}

func (ds *dataset) refreshOneMCPServer(ctx context.Context, row *erow) (*substrate.MCPServerRefresh, error) {
	if !mcpServerEnabled(row) {
		if err := ds.patchMCPServerSystem(ctx, row, map[string]any{
			"status":    mcpStatusDisabled,
			"lastError": nil,
		}); err != nil {
			return nil, err
		}
		return &substrate.MCPServerRefresh{
			ID:        row.ID,
			Status:    mcpStatusDisabled,
			ToolCount: len(mcpDiscoveredToolsOf(row)),
		}, nil
	}

	cfg, secrets, err := ds.buildMCPClientConfig(ctx, row, ds.mcpHTTPClient())
	if errors.Is(err, substrate.ErrUnavailable) {
		// The machine is away, which its own record says. Nothing is wrong
		// with the connection.
		return &substrate.MCPServerRefresh{
			ID: row.ID, Status: propString(row, "status"), ToolCount: len(mcpDiscoveredToolsOf(row)), LastError: err.Error(),
		}, nil
	}
	if err != nil {
		clean := scrubSecretStrings(err.Error(), secrets)
		status := mcpStatusError
		if isMCPNeedsOAuthErr(err) {
			status = mcpStatusAuthorizing
		}
		_ = ds.patchMCPServerSystem(ctx, row, map[string]any{
			"status":    status,
			"lastError": clean,
		})
		return &substrate.MCPServerRefresh{
			ID:        row.ID,
			Status:    status,
			ToolCount: len(mcpDiscoveredToolsOf(row)),
			LastError: clean,
		}, nil
	}

	client, err := mcp.NewClient(cfg)
	if err != nil {
		clean := scrubSecretStrings(err.Error(), secrets)
		_ = ds.patchMCPServerSystem(ctx, row, map[string]any{
			"status":    mcpStatusError,
			"lastError": clean,
		})
		return &substrate.MCPServerRefresh{
			ID:        row.ID,
			Status:    mcpStatusError,
			ToolCount: len(mcpDiscoveredToolsOf(row)),
			LastError: clean,
		}, nil
	}

	res, err := client.Discover(ctx)
	if err != nil {
		clean := scrubSecretStrings(err.Error(), secrets)
		status := mcpStatusError
		var challenge *mcp.AuthChallengeError
		if errors.As(err, &challenge) && mcpAuthType(row) == "oauth2" {
			status = mcpStatusAuthorizing
		}
		// A refresh the provider failed has written its reason already,
		// which says more than the client's error does.
		if errors.Is(err, mcp.ErrRenewFailed) {
			if now, lerr := ds.loadRowDB(ctx, row.ref()); lerr == nil && now != nil {
				if reason := propString(now, "lastError"); strings.HasPrefix(reason, mcpRefreshFailed) {
					clean = reason
				}
			}
		}
		_ = ds.patchMCPServerSystem(ctx, row, map[string]any{
			"status":    status,
			"lastError": clean,
		})
		return &substrate.MCPServerRefresh{
			ID:        row.ID,
			Status:    status,
			ToolCount: len(mcpDiscoveredToolsOf(row)),
			LastError: clean,
		}, nil
	}

	discoveredNow := nowUTC()
	discoveredAt := discoveredNow.Format(time.RFC3339Nano)
	serverInfoMap := map[string]any{
		"name":            res.ServerInfo.Name,
		"version":         res.ServerInfo.Version,
		"protocolVersion": res.ServerInfo.ProtocolVersion,
	}
	wireTools := make([]substrate.MCPDiscoveredTool, 0, len(res.Tools))
	storedTools := make([]any, 0, len(res.Tools))
	for _, rt := range res.Tools {
		if rt.LineDropped != "" {
			ds.svc.log.Warn("substrate: a tool's declared line is not used", "server", row.ID, "tool", rt.Name, "reason", rt.LineDropped)
		}
		wire := substrate.MCPDiscoveredTool{
			Name:            rt.Name,
			Title:           rt.Title,
			Description:     rt.Description,
			InputSchema:     rt.InputSchema,
			ReadOnlyHint:    rt.Annotations.ReadOnlyHint,
			DestructiveHint: rt.Annotations.DestructiveHint,
			IdempotentHint:  rt.Annotations.IdempotentHint,
			OpenWorldHint:   rt.Annotations.OpenWorldHint,
		}
		item := map[string]any{
			"name":            rt.Name,
			"description":     rt.Description,
			"secretArguments": append([]any{}, stringsToAny(rt.Secrets)...),
		}
		if rt.Title != "" {
			item["title"] = rt.Title
		}
		if rt.Line != nil {
			declared := rt.Line.Declared()
			wire.Line = &declared
			item["line"] = lineProps(declared)
		}
		wireTools = append(wireTools, wire)
		if rt.InputSchema != nil {
			item["inputSchema"] = rt.InputSchema
		}
		if rt.Annotations.ReadOnlyHint {
			item["readOnlyHint"] = true
		}
		if rt.Annotations.DestructiveHint {
			item["destructiveHint"] = true
		}
		if rt.Annotations.IdempotentHint {
			item["idempotentHint"] = true
		}
		if rt.Annotations.OpenWorldHint {
			item["openWorldHint"] = true
		}
		storedTools = append(storedTools, item)
	}

	patch := map[string]any{
		"status":          mcpStatusConnected,
		"serverInfo":      serverInfoMap,
		"discoveredAt":    discoveredAt,
		"failingSince":    nil,
		"lastError":       nil,
		"discoveredTools": storedTools,
	}
	if err := ds.patchMCPServerSystem(ctx, row, patch); err != nil {
		return nil, err
	}

	return &substrate.MCPServerRefresh{
		ID:     row.ID,
		Status: mcpStatusConnected,
		ServerInfo: &substrate.MCPServerInfo{
			Name:            res.ServerInfo.Name,
			Version:         res.ServerInfo.Version,
			ProtocolVersion: res.ServerInfo.ProtocolVersion,
		},
		DiscoveredAt: &discoveredNow,
		ToolCount:    len(wireTools),
		Tools:        wireTools,
	}, nil
}

func (ds *dataset) patchMCPServerSystem(ctx context.Context, expected *erow, props map[string]any) error {
	ref := expected.ref()
	return ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		if err := t.lockRegistryDepShared(); err != nil {
			return err
		}
		if err := t.lockRecord(ref); err != nil {
			return err
		}
		row, err := t.loadRow(ref, true)
		if err != nil {
			return err
		}
		// A token refresh can move the version during discovery. Only
		// publish tools if the destination and grant still match.
		if row == nil || row.DeletedAt != nil || mcpConnectionDigest(row) != mcpConnectionDigest(expected) {
			return fmt.Errorf("%w: MCP connection changed during discovery", substrate.ErrConflict)
		}
		if s := props["status"]; s == mcpStatusError || s == mcpStatusAuthorizing {
			markFailing(row, props, t.now)
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: props})
		return err
	})
}

// buildMCPClientConfig resolves sealed credentials host-side right before
// dialing and returns both ClientConfig and the raw secret list so callers can
// scrub errors as well as tool outputs.
func (ds *dataset) buildMCPClientConfig(ctx context.Context, row *erow, httpClient *http.Client) (mcp.ClientConfig, []string, error) {
	rawURL := propString(row, "url")
	if _, err := mcp.ValidateServerURL(rawURL); err != nil {
		return mcp.ClientConfig{}, nil, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	transport := mcp.NormalizeTransport(propString(row, "transport"))
	pol := mcpPolicyMap(row)
	timeoutSec := intFrom(pol["timeoutSeconds"])
	if timeoutSec <= 0 {
		timeoutSec = mcpDefaultTimeoutSec
	}
	maxBytes := int64(intFrom(pol["maxResultBytes"]))

	headers := map[string]string{}
	var secrets []string
	var bearer string
	var renew func(context.Context, string) (string, error)

	authObj, _ := row.Props["auth"].(map[string]any)
	authType, _ := authObj["type"].(string)
	if authType == "" {
		authType = "none"
	}
	switch authType {
	case "none":
	case "bearer":
		tok, err := ds.openSecretProp(ctx, row, "authToken")
		if err != nil {
			return mcp.ClientConfig{}, nil, fmt.Errorf("%w: open bearer token: %w", substrate.ErrValidation, err)
		}
		if tok == "" {
			return mcp.ClientConfig{}, nil, fmt.Errorf("%w: mcpserver %s bearer auth requires authToken", substrate.ErrValidation, row.ID)
		}
		bearer = tok
		secrets = append(secrets, tok)
	case "headers":
		for _, item := range mcpAnySlice(authObj["headers"]) {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			k, _ := m["name"].(string)
			v, _ := m["value"].(string)
			if strings.TrimSpace(k) != "" {
				headers[http.CanonicalHeaderKey(k)] = v
			}
		}
		rawSecretsJSON, err := ds.openSecretValue(ctx, propString(row, "authSecretHeaders"))
		if err != nil {
			return mcp.ClientConfig{}, nil, fmt.Errorf("%w: open secret headers: %w", substrate.ErrValidation, err)
		}
		declared := anyStrings(authObj["secretHeaderNames"])
		missing := make(map[string]bool, len(declared))
		for _, name := range declared {
			missing[http.CanonicalHeaderKey(name)] = true
		}
		if rawSecretsJSON != "" {
			var parsed map[string]string
			if err := json.Unmarshal([]byte(rawSecretsJSON), &parsed); err != nil {
				return mcp.ClientConfig{}, nil, fmt.Errorf("%w: invalid authSecretHeaders JSON", substrate.ErrValidation)
			}
			for k, v := range parsed {
				if v == "" {
					continue
				}
				secrets = append(secrets, v)
				name := http.CanonicalHeaderKey(k)
				if len(declared) == 0 || missing[name] {
					headers[name] = v
					delete(missing, name)
				}
			}
		}
		for _, item := range objectRows(row.Props[propMCPSecretHeadersFrom]) {
			name, _ := item["name"].(string)
			v, err := ds.openSavedSecret(ctx, ds.db, item["secret"])
			if err != nil {
				return mcp.ClientConfig{}, secrets, fmt.Errorf("%w: open secret header %q: %w", substrate.ErrValidation, name, err)
			}
			secrets = append(secrets, v)
			name = http.CanonicalHeaderKey(name)
			headers[name] = v
			delete(missing, name)
		}
		if len(missing) != 0 {
			return mcp.ClientConfig{}, secrets, fmt.Errorf("%w: mcpserver %s needs its secret headers", substrate.ErrValidation, row.ID)
		}
	case "oauth2":
		sess, _ := row.Props["oauthSession"].(map[string]any)
		if err := oauthflow.ValidateMCPAuth(rawURL, mcpAuthMetadata(sess)); err != nil {
			return mcp.ClientConfig{}, nil, fmt.Errorf("%w: %w", errMCPNeedsOAuth, err)
		}
		if csec, err := ds.openSecretProp(ctx, row, "oauthClientSecret"); err == nil && csec != "" {
			secrets = append(secrets, csec)
		}
		if rsec, err := ds.openSecretValue(ctx, propString(row, "oauthRegisteredClientSecret")); err == nil && rsec != "" {
			secrets = append(secrets, rsec)
		}
		if rtok, err := ds.openSecretValue(ctx, propString(row, "oauthRefreshToken")); err == nil && rtok != "" {
			secrets = append(secrets, rtok)
		}
		accessTok, err := ds.ensureMCPTokenFresh(ctx, row)
		if err != nil {
			return mcp.ClientConfig{}, secrets, err
		}
		bearer = accessTok
		secrets = append(secrets, accessTok)
		renew = func(ctx context.Context, rejected string) (string, error) {
			token, err := ds.renewMCPToken(ctx, row, rejected)
			if err != nil {
				ds.logMCPRenewFailure(row.ID, err)
			}
			return token, err
		}
	default:
		return mcp.ClientConfig{}, nil, fmt.Errorf("%w: unsupported mcp auth.type %q", substrate.ErrValidation, authType)
	}

	if machine.IsURL(rawURL) {
		// Whatever client the caller has, this address is its machine's alone.
		link, err := ds.machineLink(ctx, row.ID)
		if err != nil {
			return mcp.ClientConfig{}, nil, err
		}
		if rawURL != machine.URL(row.ID) {
			return mcp.ClientConfig{}, nil, fmt.Errorf("%w: this address belongs to another environment", substrate.ErrValidation)
		}
		httpClient = &http.Client{Transport: machine.Transport(link, row.ID), CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}

	return mcp.ClientConfig{
		URL:         rawURL,
		Transport:   transport,
		Headers:     headers,
		BearerToken: bearer,
		Renew:       renew,
		Secrets:     secrets,
		Timeout:     time.Duration(timeoutSec) * time.Second,
		MaxBytes:    maxBytes,
		HTTPClient:  httpClient,
	}, secrets, nil
}

// mcpHTTPClient keeps MCP calls on egress confinement by default unless tests
// explicitly wire ds.svc.mcpHTTPClient (independent of OAuth HTTP hooks).
func (ds *dataset) mcpHTTPClient() *http.Client {
	if ds.svc != nil && ds.svc.mcpHTTPClient != nil {
		return ds.svc.mcpHTTPClient
	}
	return nil
}

// addMCPTools takes the connected servers' tools the agent may use. Names are
// assigned over the entire permitted catalog, whichever of the cards then
// wait: two similar names must always identify the same servers within a run,
// even if the model loads them in the opposite order.
func (l *agentLoop) addMCPTools(ctx context.Context) error {
	if len(l.ag.MCPFrom) == 0 {
		return nil
	}
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMMCPServer)
	if err != nil {
		return err
	}
	sort.Slice(rows, func(i, j int) bool {
		pi, pj := mcpServerPrefix(rows[i]), mcpServerPrefix(rows[j])
		if pi != pj {
			return pi < pj
		}
		return rows[i].ID < rows[j].ID
	})

	taken := map[string]bool{}
	for name := range l.byName {
		taken[name] = true
	}
	access := &connectionCatalog{grants: make(map[bool][]*erow)}
	for _, row := range rows {
		if !mcpServerEnabled(row) || propString(row, "status") != mcpStatusConnected {
			continue
		}
		if l.in.environment != "" && propString(row, "preset") == "sandbox" && row.ID != l.in.environment {
			continue
		}
		server, err := l.executionServer(ctx, row, l.ag, access)
		if err != nil {
			return err
		}
		if len(server.entries) == 0 {
			continue
		}
		tools := mcpDiscoveredToolsOf(row)
		sort.SliceStable(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
		for i, rt := range tools {
			// Dispatch uses the first matching discovery, including its hints.
			if i > 0 && tools[i-1].Name == rt.Name {
				continue
			}
			tool := server.resolve(rt)
			if tool == nil {
				continue
			}
			tool.wireName = uniqueMCPToolName(server.prefix, rt.Name, taken)
			taken[tool.wireName] = true
			l.takeOffer(remoteOffer(tool, server.names(rt)))
		}
	}
	return nil
}

type agentMCPServer struct {
	requiresGrant      bool
	environment, grant *erow
	machine            string // which machine the environment is on (machinePin)
	start, check       string // the repository's commands on a machine
	row                *erow
	prefix             string
	policy             map[string]any
	entries            []vocabulary.MCPToolsFrom
	within             *agentMCPServer // for a review, the connection as its caller has it
}

func mcpServerForAgent(row *erow, ag *vocabulary.Agent) agentMCPServer {
	s := agentMCPServer{row: row, prefix: mcpServerPrefix(row), policy: mcpPolicyMap(row)}
	for _, entry := range ag.MCPFrom {
		if mcpServerMatchesPattern(entry.MCP, s.prefix, row.ID, propString(row, "preset")) {
			s.entries = append(s.entries, entry)
		}
	}
	return s
}

// names says whether an entry that admits a tool asks for it, or for this
// server, by name. An entry reaches a server through a pattern otherwise.
func (s agentMCPServer) names(rt mcp.RemoteTool) bool {
	return slices.ContainsFunc(s.entries, func(entry vocabulary.MCPToolsFrom) bool {
		if len(entry.Tools) > 0 && !slices.Contains(entry.Tools, rt.Name) || len(entry.Tools) == 0 && strings.Contains(entry.MCP, "*") {
			return false
		}
		ok, _, _ := s.permits(rt, entry.Effect)
		return ok
	})
}

// Discovery, a direct call and an approval must all find an allowing entry.
// A missing selector is not an entry without an effect ceiling.
func (s agentMCPServer) resolve(rt mcp.RemoteTool) *resolvedMCPTool {
	if s.requiresGrant && (s.grant == nil || !slices.Contains(anyStrings(s.grant.Props["tools"]), rt.Name)) {
		return nil
	}
	if s.within != nil && s.within.resolve(rt) == nil {
		return nil
	}
	// A session can start only while an immediate stop is possible.
	if propString(s.row, "preset") == "sandbox" && rt.Name == "desktop_start" {
		stop, ok := findDiscoveredMCPTool(s.row, "desktop_stop")
		if !ok {
			return nil
		}
		if tool := s.resolve(stop); tool == nil || tool.approval != mcpApprovalNone {
			return nil
		}
	}
	for _, entry := range s.entries {
		if len(entry.Tools) > 0 && !slices.Contains(entry.Tools, rt.Name) {
			continue
		}
		ok, effect, approval := s.permits(rt, entry.Effect)
		if !ok {
			continue
		}
		label := propString(s.row, "label")
		if label == "" {
			label = s.prefix
		}
		timeout := intFrom(s.policy["timeoutSeconds"])
		if timeout <= 0 {
			timeout = mcpDefaultTimeoutSec
		}
		tool := &resolvedMCPTool{
			serverID: s.row.ID, serverLabel: label, remoteName: rt.Name,
			registered: s.environment != nil, automatic: s.automatic(rt.Name),
			sandbox: propString(s.row, "preset") == "sandbox",
			title:   rt.Title, line: rt.Line, secrets: rt.Secrets,
			description: rt.Description, inputSchema: rt.InputSchema,
			targetDigest: s.targetDigest(rt, effect, approval),
			effect:       effect, approval: approval,
			maxResultBytes: intFrom(s.policy["maxResultBytes"]), timeoutSeconds: timeout,
		}
		// A worker of an earlier release says nothing of how its calls read.
		if words, ok := mcp.WorkerTools[rt.Name]; ok && tool.sandbox && tool.line == nil {
			tool.title, tool.line = words.Title, words.Line
		}
		if tool.sandbox && rt.Name == "workspace_close" {
			tool.closesEmpty = s.closesEmpty()
		}
		if _, ok := rt.InputSchema["x-substrate-checkout"]; ok {
			tool.inputSchema = maps.Clone(rt.InputSchema)
			delete(tool.inputSchema, "x-substrate-checkout")
		}
		if tool.takesVariables = rt.InputSchema[machine.VariablesKey] == true; tool.takesVariables {
			tool.inputSchema = maps.Clone(tool.inputSchema)
			delete(tool.inputSchema, machine.VariablesKey)
			tool.plainVariables, tool.secretVariables = variablesByKind(s.environment)
		}
		if tool.sandbox && rt.Name == "desktop_start" {
			tool.desktopConnection = fmt.Sprintf("%x", mcpConnectionDigest(s.row))
		}
		return tool
	}
	return nil
}

// Bind the advertised destination and operation across the time a model
// spends choosing a tool and the owner spends considering a call. Do not
// persist connection URLs, headers or credential material on the approval.
// A background refresh of the same tool must not invalidate the card.
func (s agentMCPServer) targetDigest(rt mcp.RemoteTool, effect, approval string) string {
	raw, _ := json.Marshal([]any{mcpConnectionDigest(s.row), rt.Name, rt.InputSchema, effect, approval})
	if s.grant != nil {
		var version any
		if s.environment != nil {
			version = s.environment.Version
			if s.machine != "" {
				on := []any{s.machine, machineEnvironmentDigest(s.environment)}
				// They run with the approved call, and are no argument of it.
				if s.start != "" {
					on = append(on, "startCommand", s.start)
				}
				if s.check != "" && rt.Name == "workspace_check" {
					on = append(on, "checkCommand", s.check)
				}
				version = on
			}
		}
		raw, _ = json.Marshal([]any{raw, version, s.grant.ID, s.grant.Version, s.automatic(rt.Name)})
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// The secret properties hold random references into the sealed store.
// Consent changes grantId. Ordinary OAuth refreshes leave it alone.
func mcpConnectionSettings(row *erow) []any {
	session, _ := row.Props["oauthSession"].(map[string]any)
	settings := []any{
		propString(row, "url"), propString(row, "preset"),
		mcp.NormalizeTransport(propString(row, "transport")), row.Props["auth"],
		row.Props["authToken"], row.Props["authSecretHeaders"],
		row.Props["oauthClientSecret"], row.Props["oauthRegisteredClientSecret"],
		session["issuer"], session["registeredClientId"], session["tokenURL"],
		session["resource"], session["grantId"],
	}
	// Which secret is used, and only where one is: another value of it leaves
	// the settings alone, and a connection that uses none keeps its digest.
	for _, name := range mcpSecretReferences {
		if v := row.Props[name]; v != nil {
			settings = append(settings, name, v)
		}
	}
	return settings
}

var mcpSecretReferences = []string{"authTokenFrom", propMCPSecretHeadersFrom, "oauthClientSecretFrom"}

// Keep private worker routing and existing approval targets stable.
func mcpConnectionDigest(row *erow) [sha256.Size]byte {
	raw, _ := json.Marshal(append([]any{row.ID}, mcpConnectionSettings(row)...))
	return sha256.Sum256(raw)
}

// A static client created before token URLs were required can keep its
// grant when the owner explicitly pins the exact endpoint that issued it.
// Never infer a pin from discovery, copy it across clients, or accept a
// second change to any credential, destination or authentication setting.
func mcpPinsExistingTokenURL(before, row *erow) bool {
	if before == nil || before.DeletedAt != nil || mcpAuthType(before) != "oauth2" ||
		!holdsSecret(before, "oauthClientSecret") ||
		(propString(before, "oauthAccessToken") == "" && propString(before, "oauthRefreshToken") == "") {
		return false
	}
	cfg := mcpOAuthConfig(before)
	id, _ := cfg["clientId"].(string)
	manual := mcpAuthMetadata(cfg)
	if id == "" || manual.TokenURL != "" {
		return false
	}
	session, _ := before.Props["oauthSession"].(map[string]any)
	granted := mcpAuthMetadata(session)
	if granted.AuthorizeURL == "" || granted.TokenURL == "" || session["registeredClientId"] != nil ||
		(manual.AuthorizeURL != "" && manual.AuthorizeURL != granted.AuthorizeURL) ||
		mcpOAuthConfig(row)["tokenURL"] != granted.TokenURL ||
		oauthflow.ValidateMCPAuth(propString(before, "url"), granted) != nil {
		return false
	}
	// Compare the whole binding with the one allowed edit applied.
	pinned := *before
	pinned.Props = maps.Clone(before.Props)
	auth, _ := before.Props["auth"].(map[string]any)
	auth = maps.Clone(auth)
	oauth := maps.Clone(cfg)
	oauth["tokenURL"] = granted.TokenURL
	auth["oauth"] = oauth
	pinned.Props["auth"] = auth
	return jsonEqual(mcpConnectionSettings(&pinned), mcpConnectionSettings(row))
}

// Refuse an unsafe address when it arrives, and only then. A record that
// already holds one keeps every other edit: the dial refuses it regardless,
// and the owner may be on the way to replacing it.
func checkMCPAddresses(before, row *erow) error {
	stored := before
	if stored == nil {
		stored = &erow{}
	}
	if raw := propString(row, "url"); raw != propString(stored, "url") {
		if _, err := mcp.ValidateServerURL(raw); err != nil {
			return fmt.Errorf("%w: url: %w", substrate.ErrValidation, err)
		}
	}
	old, next := mcpAuthMetadata(mcpOAuthConfig(stored)), mcpAuthMetadata(mcpOAuthConfig(row))
	for _, a := range []struct{ field, old, next string }{
		{"authorizeURL", old.AuthorizeURL, next.AuthorizeURL},
		{"tokenURL", old.TokenURL, next.TokenURL},
	} {
		if a.next == "" || a.next == a.old {
			continue
		}
		if _, err := mcp.ValidateRemoteURL(a.next); err != nil {
			return fmt.Errorf("%w: auth.oauth.%s: %w", substrate.ErrValidation, a.field, err)
		}
	}
	return nil
}

const mcpCredentialsCleared = "The connection changed, so its saved credentials were cleared. Enter them again or sign in to reconnect."

// A connection edit cannot carry sealed credentials to a new destination,
// even when this connection does not require per-agent grants. A replacement
// supplied with the edit belongs to the new settings. Erase the old material
// through the same path as an explicit secret deletion.
//
// The destination is an origin, as for an llm/provider row: each secret goes
// only when the origin it is sent to, or the account it belongs to, is
// another one. Cached tools go with any change, since they describe one
// endpoint and the next refresh reads them again.
func (t *txn) withdrawMCPGrant(sp *applySpec, before, row *erow, accepted []string, deleted map[string]bool) ([]string, error) {
	// A record carried in from another kind brings the address it had.
	if !t.movingRecords {
		if err := checkMCPAddresses(before, row); err != nil {
			return nil, err
		}
	}
	if before == nil {
		return accepted, nil
	}
	oldOAuth, newOAuth := mcpOAuthConfig(before), mcpOAuthConfig(row)
	moved := sp.resurrect || mcpAuthType(before) != mcpAuthType(row) ||
		urlOrigin(propString(before, "url")) != urlOrigin(propString(row, "url"))
	// An absent block and an empty one ask for the same consent.
	clientSecret := !t.movingSecret && (before.Props["oauthClientSecret"] != row.Props["oauthClientSecret"] ||
		!jsonEqual(before.Props["oauthClientSecretFrom"], row.Props["oauthClientSecretFrom"]))
	consent := moved || clientSecret ||
		((len(oldOAuth) != 0 || len(newOAuth) != 0) && !jsonEqual(oldOAuth, newOAuth))
	changed := consent || propString(before, "url") != propString(row, "url") ||
		mcp.NormalizeTransport(propString(before, "transport")) != mcp.NormalizeTransport(propString(row, "transport")) ||
		!jsonEqual(before.Props["auth"], row.Props["auth"])
	if !changed || (!sp.resurrect && mcpPinsExistingTokenURL(before, row)) {
		return accepted, nil
	}
	// Completion can refine the URL to the validated resource path as
	// part of installing the new grant on the same origin.
	if t.systemDecides() && sp.props["oauthAccessToken"] != nil && sp.props["url"] != nil {
		session, _ := row.Props["oauthSession"].(map[string]any)
		if propString(row, "url") == alignMCPEndpointURL(propString(before, "url"), mcpAuthMetadata(session).Resource) {
			return accepted, nil
		}
	}
	var removed []string
	clear := func(key string) bool {
		if _, ok := row.Props[key]; !ok {
			return false
		}
		delete(row.Props, key)
		deleted[key] = true
		removed = append(removed, key)
		return true
	}
	withdrawn := false
	carried := func(keys ...string) {
		for _, key := range keys {
			if sp.props[key] == nil || sp.props[key] == before.Props[key] {
				withdrawn = clear(key) || withdrawn
			}
		}
	}
	// A reference stays only where the person who moves the connection names
	// it in the same write.
	references := func(keys ...string) {
		for _, key := range keys {
			if sp.props[key] == nil || !t.choosesSecrets() {
				withdrawn = clear(key) || withdrawn
			}
		}
	}
	if moved {
		carried("authToken", propMCPSecretHeaders)
		references("authTokenFrom", propMCPSecretHeadersFrom)
	}
	// A static secret belongs to one client and goes to its token endpoint.
	if moved || oldOAuth["clientId"] != newOAuth["clientId"] ||
		urlOrigin(mcpAuthMetadata(oldOAuth).TokenURL) != urlOrigin(mcpAuthMetadata(newOAuth).TokenURL) {
		carried("oauthClientSecret")
		references("oauthClientSecretFrom")
	}
	if consent {
		for _, key := range []string{"oauthAccessToken", "oauthRefreshToken", "oauthRegisteredClientSecret", "oauthSession"} {
			withdrawn = clear(key) || withdrawn
		}
	}
	for _, key := range []string{"serverInfo", "discoveredAt", "discoveredTools", "failingSince"} {
		clear(key)
	}
	// The reply to the edit says a credential went. Otherwise the last error
	// was the old endpoint's.
	if withdrawn {
		row.Props["lastError"] = mcpCredentialsCleared
		accepted = append(accepted, "lastError")
	} else {
		clear("lastError")
	}
	if _, err := t.storeSecretProps(sp.ty, sp.ref(), before, row, removed); err != nil {
		return nil, err
	}
	row.Props["status"] = mcpStatusPending
	return append(append(accepted, removed...), "status"), nil
}

// Rotate once per change of destination or consent, even if the new
// settings were used in the past. Compare only after secret values have
// become sealed references so a re-paste of the same value is a no-op.
func stampMCPGrantBinding(before, row *erow, resurrect bool, accepted []string) ([]string, error) {
	if row.Props["requireGrant"] != true {
		return accepted, nil
	}
	if before != nil && !resurrect && before.Props["requireGrant"] == true &&
		propString(before, "grantBinding") != "" &&
		(jsonEqual(mcpConnectionSettings(before), mcpConnectionSettings(row)) || mcpPinsExistingTokenURL(before, row)) {
		return accepted, nil
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	row.Props["grantBinding"] = id
	return append(accepted, "grantBinding"), nil
}

func (s agentMCPServer) permits(rt mcp.RemoteTool, ceiling []string) (bool, string, string) {
	if propString(s.row, "preset") != "sandbox" || rt.Name == "sandbox_info" {
		return evaluateMCPToolPolicy(s.policy, rt, ceiling)
	}
	return s.sandboxPermission(rt.Name, ceiling)
}

// matchMCPToolName reports whether name equals any pattern or matches it as
// a shell-style glob (ignoring malformed patterns).
func matchMCPToolName(patterns []string, name string) bool {
	for _, p := range patterns {
		if p == name {
			return true
		}
		if matched, err := path.Match(p, name); err == nil && matched {
			return true
		}
	}
	return false
}

// evaluateMCPToolPolicy checks one remote MCP tool against the server policy
// and optional agent effect ceiling.
// Precedence:
//  1. deniedTools always denies
//  2. explicit toolOverrides select custom effect / approval (readonly refuses non-read effect)
//  3. mode == readonly requires explicit allowedTools match (and !DestructiveHint) OR
//     (trustReadOnlyHint && ReadOnlyHint && !DestructiveHint)
//  4. mode == readwrite classifies unmatched tools as external (or irreversible if DestructiveHint)
//     and requires approval: required unless overridden
//  5. ceiling (from agent toolsFrom.effect) must permit the resulting effect
func evaluateMCPToolPolicy(pol map[string]any, rt mcp.RemoteTool, ceiling []string) (allowed bool, effect, approval string) {
	if matchMCPToolName(anyStrings(pol["deniedTools"]), rt.Name) {
		return false, "", ""
	}
	mode, _ := pol["mode"].(string)
	if mode == "" {
		mode = mcpPolicyReadonly
	}
	trustRO, _ := pol["trustReadOnlyHint"].(bool)
	allowedList := anyStrings(pol["allowedTools"])

	var ovEffect, ovApproval string
	for _, item := range mcpAnySlice(pol["toolOverrides"]) {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if tname, _ := m["tool"].(string); tname == rt.Name {
			ovEffect, _ = m["effect"].(string)
			ovApproval, _ = m["approval"].(string)
			break
		}
	}

	isExplicitRead := matchMCPToolName(allowedList, rt.Name) && !rt.Annotations.DestructiveHint
	isHintRead := trustRO && rt.Annotations.ReadOnlyHint && !rt.Annotations.DestructiveHint

	switch mode {
	case mcpPolicyReadonly:
		if !isExplicitRead && !isHintRead {
			return false, "", ""
		}
		effect = vocabulary.FunctionEffectRead
		if ovEffect != "" {
			if ovEffect != vocabulary.FunctionEffectRead {
				return false, "", ""
			}
			effect = ovEffect
		}
		approval = mcpApprovalNone
		if ovApproval != "" {
			approval = ovApproval
		}
	case mcpPolicyReadwrite:
		switch {
		case ovEffect != "":
			effect = ovEffect
		case isExplicitRead || isHintRead:
			effect = vocabulary.FunctionEffectRead
		case rt.Annotations.DestructiveHint:
			effect = vocabulary.FunctionEffectIrreversible
		default:
			effect = vocabulary.FunctionEffectExternal
		}
		if ovApproval != "" {
			approval = ovApproval
		} else if effect == vocabulary.FunctionEffectRead {
			approval = mcpApprovalNone
		} else {
			approval = vocabulary.FunctionApprovalRequired
		}
	default:
		return false, "", ""
	}

	if len(ceiling) > 0 && !slices.Contains(ceiling, effect) {
		return false, "", ""
	}
	return true, effect, approval
}

// liveMCPTool resolves a connected server's tool as the agent may use it now.
func (l *agentLoop) liveMCPTool(ctx context.Context, serverID, name string) (*erow, *resolvedMCPTool, error) {
	return l.mcpTool(ctx, serverID, name, true)
}

// mcpTool is liveMCPTool, also for a server that does not answer at the
// moment unless connected is set.
func (l *agentLoop) mcpTool(ctx context.Context, serverID, name string, connected bool) (*erow, *resolvedMCPTool, error) {
	row, tool, err := l.findMCPTool(ctx, serverID, name, connected)
	if err != nil {
		if why := l.sandboxRefusal(ctx, serverID); why != nil {
			err = why
		}
		return nil, nil, err
	}
	return row, tool, nil
}

func (l *agentLoop) findMCPTool(ctx context.Context, serverID, name string, connected bool) (*erow, *resolvedMCPTool, error) {
	row, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: serverID})
	if err != nil {
		return nil, nil, err
	}
	if row == nil || row.DeletedAt != nil || !mcpServerEnabled(row) {
		return nil, nil, fmt.Errorf("mcp server %s is unavailable or disabled", serverID)
	}
	if l.in.environment != "" && propString(row, "preset") == "sandbox" && row.ID != l.in.environment {
		return nil, nil, fmt.Errorf("mcp server %s is outside this session's selected environment", serverID)
	}
	if status := propString(row, "status"); status == mcpStatusPending {
		return nil, nil, errors.New("MCP target or policy changed. Reconnect and refresh tools")
	} else if status != mcpStatusConnected && (connected || status != mcpStatusError) {
		return nil, nil, fmt.Errorf("mcp server %s is %s", serverID, status)
	}
	rt, ok := findDiscoveredMCPTool(row, name)
	if !ok {
		return nil, nil, fmt.Errorf("mcp tool %q is no longer present on server %s", name, serverID)
	}
	ag, err := l.ds.registry().ResolveAgent(l.ag.Identity())
	if err != nil {
		return nil, nil, err
	}
	server, err := l.executionServer(ctx, row, ag, nil)
	if err != nil {
		return nil, nil, err
	}
	tool := server.resolve(rt)
	if tool == nil {
		if l.in.environment == serverID {
			label := serverID
			if env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: serverID}); err == nil && env != nil {
				label = rowLabel(env)
			}
			return nil, nil, fmt.Errorf("the owner does not let this agent use %q in the environment %q. What it may do there is chosen under Sandboxes", name, label)
		}
		return nil, nil, fmt.Errorf("mcp tool %q is blocked by policy on server %s", name, serverID)
	}
	return row, tool, nil
}

func (l *agentLoop) dispatchMCPTool(ctx context.Context, c *toolRun, offered *resolvedMCPTool, args map[string]any) (string, bool) {
	row, live, err := l.liveMCPTool(ctx, offered.serverID, offered.remoteName)
	if err != nil {
		return toolError(err.Error()), false
	}
	// The loop already scheduled the call under its original effect. Never
	// run a newly effectful or approval-gated call in a parallel read span.
	if live.targetDigest != offered.targetDigest {
		return toolError("MCP target or policy changed during this run. Start a new run before calling this tool."), false
	}
	if propString(row, "preset") == "sandbox" && live.remoteName != "run_script" && live.remoteName != "sandbox_info" {
		if _, ok := args["_scope"]; ok {
			return toolError("worker scope is supplied by the engine"), false
		}
		if _, ok := args["_from"]; ok {
			return toolError("worker scope is supplied by the engine"), false
		}
		if _, ok := args["githubAccount"]; ok {
			return toolError("the engine selects the GitHub account"), false
		}
		if _, ok := args["review"]; ok {
			return toolError("the worker supplies the review"), false
		}
		if _, ok := args["callbackUrl"]; ok {
			return toolError("the engine manages watch callbacks"), false
		}
		if _, ok := args["callbackToken"]; ok {
			return toolError("the engine manages watch callbacks"), false
		}
		if _, err := l.workerScope(ctx, row); err != nil {
			return toolError(err.Error()), false
		}
		switch live.remoteName {
		case "workspace_open":
			args, err = l.checkoutArgs(ctx, live, args)
		case "workspace_publish":
			args, err = l.preparePublication(ctx, row, args)
		}
		if err != nil {
			return toolError(err.Error()), false
		}
	}
	if l.reviewRemoteCall(ctx, live) {
		if out, ok, closed := l.closeEmptyDraft(ctx, row, live, args); closed {
			return out, ok
		}
		return l.dispatchMCPApproval(ctx, c, live, args)
	}
	return l.callMCPTool(ctx, row, live, args)
}

// What the assistant reads for an mcp.UnansweredError of a sandbox's worker.
const (
	sandboxCutOff = "the connection to the sandbox was lost while the call ran, and a command that ran may have been stopped with it. How far the call came is unknown, so look at the draft before you repeat it"
	sandboxAway   = "the sandbox does not answer, so nothing of this call ran. Try again in a moment"
)

// mcpTimeout is how long one call of a connected server's tool may take.
func (l *agentLoop) mcpTimeout(tool *resolvedMCPTool) time.Duration {
	timeout := time.Duration(tool.timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = mcpDefaultTimeoutSec * time.Second
	}
	if agSec := l.ag.Budgets.ToolTimeoutSeconds; agSec > 0 {
		timeout = min(timeout, time.Duration(agSec)*time.Second)
	}
	return timeout
}

func (l *agentLoop) invokeRawMCPTool(ctx context.Context, row *erow, tool *resolvedMCPTool, args map[string]any) (string, string, bool) {
	return l.invokeMCP(ctx, row, tool, args, nil)
}

type mcpPictures struct {
	digests []string
	failed  bool
}

func (l *agentLoop) invokeMCP(ctx context.Context, row *erow, tool *resolvedMCPTool, args map[string]any, images *mcpPictures) (string, string, bool) {
	args, err := l.workerArgs(ctx, row, tool.remoteName, args)
	if err != nil {
		return "", toolError(err.Error()), false
	}
	timeout := l.mcpTimeout(tool)
	if propString(row, "preset") == "sandbox" && tool.remoteName == "workspace_ci" {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if answer, err := l.mergedDraftCI(cctx, row, args); err != nil {
			return "", toolError(err.Error()), false
		} else if answer != "" {
			return answer, "", true
		}
	}
	cfg, secrets, err := l.ds.buildMCPClientConfig(ctx, row, l.ds.mcpHTTPClient())
	if err != nil {
		return "", toolError(scrubSecretStrings(err.Error(), secrets)), false
	}
	if tool.sandbox && tool.registered {
		if err = l.configureCheckout(ctx, row, tool.remoteName, args, &cfg); err != nil {
			return "", toolError(err.Error()), false
		}
		if err = l.configureVariables(ctx, row, tool, &cfg); err != nil {
			return "", toolError(err.Error()), false
		}
		secrets = cfg.Secrets
	}
	if tool.sandbox && tool.remoteName == "workspace_exec" && strings.Contains(fmt.Sprint(args["command"]), "SUBSTRATE_SCREENSHOT") {
		cfg.MaxBytes = mcp.DefaultClientMaxBytes
	}
	if propString(row, "preset") == "sandbox" && (tool.remoteName == "workspace_publish" || tool.remoteName == "workspace_ci") {
		// They bring whole files for this server to publish (finishWorkspace).
		// The connection's `maxResultBytes` is about what a model reads.
		cfg.MaxBytes, cfg.MaxText = mcp.DefaultClientMaxBytes, mcp.MaxBrokerResult
	}
	client, err := mcp.NewClient(cfg)
	if err != nil {
		return "", toolError(scrubSecretStrings(err.Error(), secrets)), false
	}

	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	wireArgs := args
	if propString(row, "preset") == "sandbox" {
		switch tool.remoteName {
		case "workspace_publish":
			wireArgs = maps.Clone(args)
			delete(wireArgs, "githubAccount")
		case "workspace_ci":
			wireArgs = maps.Clone(args)
			delete(wireArgs, "watch")
			delete(wireArgs, "on")
			delete(wireArgs, "timeoutMinutes")
			// What the conversation reads as it asks for a watch is what it
			// is never told of, so the reviews have to be in it.
			if args["watch"] == true && args["on"] != watchModeCI {
				wireArgs["includeReviews"] = true
			}
		}
	}
	res, err := client.CallTool(cctx, tool.remoteName, wireArgs)
	if err != nil {
		if late, timedOut := toolTimedOut(ctx, cctx, timeout); timedOut {
			return "", late, false
		}
		// The worker is exchanged with every release. A machine says itself what
		// became of a call.
		if none := new(mcp.UnansweredError); errors.As(err, &none) && propString(row, "preset") == "sandbox" && !machine.IsURL(propString(row, "url")) {
			if none.Begun {
				return "", toolError(sandboxCutOff), false
			}
			return "", toolError(sandboxAway), false
		}
		return "", toolError(scrubSecretStrings(err.Error(), secrets)), false
	}
	if res.IsError {
		wrapped := wrapMCPToolResult(tool.serverLabel, tool.remoteName, res.Content)
		return "", capToolResult(toolError(wrapped), l.mcpResultCap(tool.maxResultBytes)), false
	}
	content, err := l.finishWorkspace(cctx, client, row, tool, args, res.Content)
	if err != nil {
		return "", toolError(err.Error()), false
	}
	if images != nil {
		for _, raw := range res.Images {
			digest, err := l.storeToolImage(ctx, raw)
			if err != nil {
				images.failed = true
				continue
			}
			images.digests = append(images.digests, digest)
		}
	}
	return content, "", true
}

func (l *agentLoop) callMCPTool(ctx context.Context, row *erow, tool *resolvedMCPTool, args map[string]any) (string, bool) {
	wireInput := args
	var pendingCB *pendingWatchEntry
	background := propString(row, "preset") == "sandbox" && (tool.remoteName == "workspace_check" || tool.remoteName == "workspace_exec") && args["background"] == true
	if background {
		var cancel context.CancelFunc
		ctx, cancel = backgroundStart(ctx)
		defer cancel()
		var cbArgs map[string]any
		pendingCB, cbArgs = l.prepareSandboxWatchCallback(row, args)
		if cbArgs != nil {
			wireInput = cbArgs
		}
		if pendingCB != nil {
			defer pendingCB.cleanup()
		}
	}
	stopped := func(bool) {}
	if propString(row, "preset") == "sandbox" && tool.remoteName == "workspace_cancel" {
		task, _ := args["task"].(string)
		stopped = l.stopRun(ctx, task)
	}
	var images mcpPictures
	rawContent, errOut, ok := l.invokeMCP(ctx, row, tool, wireInput, &images)
	answer, _, _ := decodeWorkspaceResult(rawContent)
	stopped(ok && answer["canceled"] == true)
	if !ok {
		return errOut, false
	}
	out, ok := l.settleMCPCall(ctx, row, tool, args, rawContent, background, pendingCB)
	if ok && (len(images.digests) > 0 || images.failed) {
		var answer map[string]any
		if json.Unmarshal([]byte(out), &answer) == nil && answer != nil {
			stampImages(answer, images.digests)
			if images.failed {
				answer["imageWarning"] = "The tool ran, but a picture could not be stored."
			}
			out = toolJSON(answer)
		}
	}
	return out, ok
}

// settleMCPCall records what a call did and makes the model's answer of it.
func (l *agentLoop) settleMCPCall(ctx context.Context, row *erow, tool *resolvedMCPTool, args map[string]any, rawContent string, background bool, pendingCB *pendingWatchEntry) (string, bool) {
	if tool.registered {
		if err := l.recordWorkspace(ctx, row, tool.remoteName, args, rawContent); err != nil {
			l.ds.svc.log.Warn("workspace operation completed but history could not be saved", "tool", tool.remoteName, "error", err)
			return toolError("Operation completed but its history could not be saved. Check status before retrying."), false
		}
	}
	rawContent = l.registerWorkspaceWatches(ctx, row, tool, args, rawContent, pendingCB)
	if background && l.stopRequested() != "" {
		// The stop canceled the watches it found, before this one was saved.
		l.ds.cancelThreadWatches(ctx, l.threadID)
	}
	// A model call has a tally. The owner's stop already has the exact
	// launch card and records its own outcome.
	if l.in.tally != nil && tool.remoteName == "desktop_stop" && propString(row, "preset") == "sandbox" && rawContent == desktopStopReceipt {
		session, _ := args["session"].(string)
		l.noteDesktopStop(ctx, row, session)
	}
	if l.in.tally != nil && tool.effect != vocabulary.FunctionEffectRead {
		l.in.tally.addEffect("mcp:" + tool.effect)
	}
	wrap := func() string {
		return toolJSON(map[string]any{"output": wrapMCPToolResult(tool.serverLabel, tool.remoteName, rawContent)})
	}
	out, limit := wrap(), l.mcpResultCap(tool.maxResultBytes)
	// The worker fills an answer with guidance up to the usual cap. Under a
	// lower one that gives way first, and the call keeps its own answer.
	if len(out) > limit && tool.sandbox {
		if guide := guideIn(rawContent); guide != nil {
			rawContent = guide.standFor(rawContent)
			out = wrap()
		}
	}
	if len(out) > limit && l.evidence != nil && !(tool.sandbox && tool.remoteName == "desktop_observe") && tool.effect == vocabulary.FunctionEffectRead && tool.approval == mcpApprovalNone {
		if head := l.evidence.capture(tool, rawContent, limit); head != "" {
			return head, true
		}
	}
	return capToolResult(out, limit), true
}

// backgroundStart is the context a background run of a sandbox is started on.
// The worker keeps the run when its caller goes away, so a turn that is
// stopped or out of time meanwhile still takes the answer and saves the watch
// that follows the run or cancels it.
func backgroundStart(ctx context.Context) (context.Context, context.CancelFunc) {
	until := nowUTC().Add(approvedCallTimeout)
	if deadline, ok := ctx.Deadline(); ok {
		until = deadline.Add(agentSettleTimeout)
	}
	return context.WithDeadline(context.WithoutCancel(ctx), until)
}

func (l *agentLoop) mcpResultCap(serverMax int) int {
	limit := l.toolResultCap()
	if serverMax > 0 && serverMax < limit {
		limit = serverMax
	}
	if limit <= 0 {
		limit = vocabulary.DefaultAgentToolResultBytes
	}
	return limit
}

func wrapMCPToolResult(serverLabel, remoteTool, content string) string {
	clean := strings.ReplaceAll(content, "</mcp-tool-result>", "</mcp-tool-result-escaped>")
	return fmt.Sprintf("<mcp-tool-result server=%q tool=%q>\n%s\n</mcp-tool-result>", serverLabel, remoteTool, clean)
}

func mcpToolName(prefix, remoteName string) string {
	sanPrefix := sanitizeMCPPrefix(prefix)
	sanTool := sanitizeMCPPart(remoteName)
	if sanTool == "" {
		sanTool = "tool"
	}
	base := "mcp_" + sanPrefix + "_" + sanTool
	if len(base) <= 64 && reMCPModelToolName.MatchString(base) {
		return base
	}
	sum := sha256.Sum256([]byte(prefix + "\x00" + remoteName))
	suffix := "_" + hex.EncodeToString(sum[:4])[:7]
	maxHead := 64 - len(suffix)
	head := base
	if len(head) > maxHead {
		head = strings.TrimRight(head[:maxHead], "_-")
	}
	if head == "" || !((head[0] >= 'a' && head[0] <= 'z') || (head[0] >= 'A' && head[0] <= 'Z')) {
		head = "mcp_" + sanPrefix
	}
	if len(head) > maxHead {
		head = head[:maxHead]
	}
	return head + suffix
}

func uniqueMCPToolName(prefix, remoteName string, taken map[string]bool) string {
	return uniqueModelToolName(mcpToolName(prefix, remoteName), taken)
}

func uniqueModelToolName(base string, taken map[string]bool) string {
	if !taken[base] {
		return base
	}
	for n := 2; ; n++ {
		suf := fmt.Sprintf("_%d", n)
		head := base
		if len(head)+len(suf) > 64 {
			head = strings.TrimRight(head[:64-len(suf)], "_-")
		}
		cand := head + suf
		if !taken[cand] {
			return cand
		}
	}
}

func sanitizeMCPPrefix(raw string) string {
	s := sanitizeMCPPart(raw)
	for len(s) > 0 && !((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		s = strings.TrimLeft(s[1:], "_0123456789")
	}
	if s == "" {
		s = "srv"
	}
	if len(s) > 24 {
		s = s[:24]
	}
	if !reMCPAlphaPrefix.MatchString(s) {
		return "srv"
	}
	return s
}

func sanitizeMCPPart(raw string) string {
	s := reMCPIdentStrip.ReplaceAllString(strings.TrimSpace(raw), "_")
	s = strings.Trim(s, "_")
	return s
}

func mcpServerPrefix(row *erow) string {
	for _, cand := range []string{
		propString(row, "toolPrefix"),
		propString(row, "preset"),
		propString(row, "label"),
		row.ID,
	} {
		if strings.TrimSpace(cand) != "" {
			if cand == propString(row, "toolPrefix") && reMCPAlphaPrefix.MatchString(cand) {
				return cand
			}
			return sanitizeMCPPrefix(cand)
		}
	}
	return "srv"
}

func mcpServerMatchesPattern(pat, prefix, id, preset string) bool {
	for _, cand := range []string{prefix, id, preset} {
		if cand != "" && vocabulary.MatchMCPPattern(pat, cand) {
			return true
		}
	}
	return false
}

func mcpServerEnabled(row *erow) bool {
	if row == nil {
		return false
	}
	if v, ok := row.Props["enabled"].(bool); ok {
		return v
	}
	return true
}

func mcpAuthType(row *erow) string {
	authObj, _ := row.Props["auth"].(map[string]any)
	t, _ := authObj["type"].(string)
	if t == "" {
		return "none"
	}
	return t
}

func mcpPolicyMap(row *erow) map[string]any {
	if row == nil {
		return map[string]any{}
	}
	if m, ok := row.Props["policy"].(map[string]any); ok {
		return maps.Clone(m)
	}
	return map[string]any{}
}

func mcpRefreshMinutes(row *erow) int {
	if n := intFrom(row.Props["refreshMinutes"]); n >= 5 && n <= 10080 {
		return n
	}
	return mcpDefaultRefreshMin
}

func mcpDiscoveredToolsOf(row *erow) []mcp.RemoteTool {
	if row == nil {
		return nil
	}
	raw := mcpAnySlice(row.Props["discoveredTools"])
	if len(raw) == 0 {
		return nil
	}
	out := make([]mcp.RemoteTool, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		desc, _ := m["description"].(string)
		schema, _ := m["inputSchema"].(map[string]any)
		ro, _ := m["readOnlyHint"].(bool)
		destr, _ := m["destructiveHint"].(bool)
		idem, _ := m["idempotentHint"].(bool)
		ow, _ := m["openWorldHint"].(bool)
		title, _ := m["title"].(string)
		line, err := vocabulary.ParseLine(m["line"])
		if err != nil || line.Check(schema) != nil {
			line = nil // none was declared, or it was written by another release
		}
		var secrets []string // stays nil for a tool a release before 0381 stored
		if list, stored := m["secretArguments"].([]any); stored {
			secrets = anyStrings(list)
		}
		out = append(out, mcp.RemoteTool{
			Name:        name,
			Title:       title,
			Line:        line,
			Secrets:     secrets,
			Description: desc,
			InputSchema: schema,
			Annotations: mcp.ToolAnnotations{
				ReadOnlyHint:    ro,
				DestructiveHint: destr,
				IdempotentHint:  idem,
				OpenWorldHint:   ow,
			},
		})
	}
	return out
}

func findDiscoveredMCPTool(row *erow, remoteName string) (mcp.RemoteTool, bool) {
	for _, rt := range mcpDiscoveredToolsOf(row) {
		if rt.Name == remoteName {
			return rt, true
		}
	}
	return mcp.RemoteTool{}, false
}

func mcpAnySlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func scrubSecretStrings(s string, secrets []string) string {
	var nonEmpty []string
	for _, sec := range secrets {
		if len(sec) >= 4 {
			nonEmpty = append(nonEmpty, sec)
		}
	}
	if len(nonEmpty) == 0 || s == "" {
		return s
	}
	sort.Slice(nonEmpty, func(i, j int) bool { return len(nonEmpty[i]) > len(nonEmpty[j]) })
	pairs := make([]string, 0, len(nonEmpty)*2)
	for _, sec := range nonEmpty {
		pairs = append(pairs, sec, "[redacted]")
	}
	return strings.NewReplacer(pairs...).Replace(s)
}
