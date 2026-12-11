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

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/mcp"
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
	wireName       string
	serverID       string
	serverLabel    string
	remoteName     string
	description    string
	inputSchema    map[string]any
	effect         string
	approval       string
	maxResultBytes int
	timeoutSeconds int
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
// llm/mcpserver records whose refresh interval has elapsed.
func (ds *dataset) RefreshMCPServers(ctx context.Context) (int, error) {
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
		// Never hammer an awaiting-OAuth server before consent lands.
		if propString(row, "status") == mcpStatusAuthorizing {
			continue
		}
		refreshMin := mcpRefreshMinutes(row)
		if last := propString(row, "discoveredAt"); last != "" {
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
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID}
	if !mcpServerEnabled(row) {
		if err := ds.patchMCPServerSystem(ctx, ref, map[string]any{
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
	if err != nil {
		clean := scrubSecretStrings(err.Error(), secrets)
		status := mcpStatusError
		if isMCPNeedsOAuthErr(err) {
			status = mcpStatusAuthorizing
		}
		_ = ds.patchMCPServerSystem(ctx, ref, map[string]any{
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
		_ = ds.patchMCPServerSystem(ctx, ref, map[string]any{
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
		_ = ds.patchMCPServerSystem(ctx, ref, map[string]any{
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
		wireTools = append(wireTools, substrate.MCPDiscoveredTool{
			Name:            rt.Name,
			Description:     rt.Description,
			InputSchema:     rt.InputSchema,
			ReadOnlyHint:    rt.Annotations.ReadOnlyHint,
			DestructiveHint: rt.Annotations.DestructiveHint,
			IdempotentHint:  rt.Annotations.IdempotentHint,
			OpenWorldHint:   rt.Annotations.OpenWorldHint,
		})
		item := map[string]any{
			"name":        rt.Name,
			"description": rt.Description,
		}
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
		"lastError":       nil,
		"discoveredTools": storedTools,
	}
	if cfg.URL != "" && cfg.URL != propString(row, "url") {
		patch["url"] = cfg.URL
	}
	if err := ds.patchMCPServerSystem(ctx, ref, patch); err != nil {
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

func (ds *dataset) patchMCPServerSystem(ctx context.Context, ref eref, props map[string]any) error {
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
		if row == nil || row.DeletedAt != nil {
			return nil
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
	if rawURL == "" {
		return mcp.ClientConfig{}, nil, fmt.Errorf("%w: mcpserver %s has no url", substrate.ErrValidation, row.ID)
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

	authObj, _ := row.Props["auth"].(map[string]any)
	authType, _ := authObj["type"].(string)
	if authType == "" {
		authType = "none"
	}
	switch authType {
	case "none":
	case "bearer":
		tok, err := ds.openSecretValue(ctx, propString(row, "authToken"))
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
				headers[k] = v
			}
		}
		rawSecretsJSON, err := ds.openSecretValue(ctx, propString(row, "authSecretHeaders"))
		if err != nil {
			return mcp.ClientConfig{}, nil, fmt.Errorf("%w: open secret headers: %w", substrate.ErrValidation, err)
		}
		if rawSecretsJSON != "" {
			var parsed map[string]string
			if err := json.Unmarshal([]byte(rawSecretsJSON), &parsed); err != nil {
				return mcp.ClientConfig{}, nil, fmt.Errorf("%w: invalid authSecretHeaders JSON: %w", substrate.ErrValidation, err)
			}
			declaredNames := anyStrings(authObj["secretHeaderNames"])
			for k, v := range parsed {
				if v != "" {
					secrets = append(secrets, v)
				}
				if len(declaredNames) == 0 || slices.ContainsFunc(declaredNames, func(s string) bool {
					return strings.EqualFold(s, k)
				}) {
					headers[k] = v
				}
			}
		}
	case "oauth2":
		if sess, _ := row.Props["oauthSession"].(map[string]any); sess != nil {
			if resURL, _ := sess["resource"].(string); resURL != "" {
				if aligned := alignMCPEndpointURL(rawURL, resURL); aligned != "" {
					rawURL = aligned
				}
			}
		}
		if csec, err := ds.openSecretValue(ctx, propString(row, "oauthClientSecret")); err == nil && csec != "" {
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
	default:
		return mcp.ClientConfig{}, nil, fmt.Errorf("%w: unsupported mcp auth.type %q", substrate.ErrValidation, authType)
	}

	return mcp.ClientConfig{
		URL:         rawURL,
		Transport:   transport,
		Headers:     headers,
		BearerToken: bearer,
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

// addMCPTools populates l.byName / l.defs with deterministically ordered tools
// from cached discoveredTools on connected llm/mcpserver rows matching
// l.ag.MCPFrom, enforcing server policy and toolsFrom.effect ceilings.
func (l *agentLoop) addMCPTools(ctx context.Context) error {
	if len(l.ag.MCPFrom) == 0 {
		return nil
	}
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMMCPServer)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	sort.Slice(rows, func(i, j int) bool {
		pi, pj := mcpServerPrefix(rows[i]), mcpServerPrefix(rows[j])
		if pi != pj {
			return pi < pj
		}
		return rows[i].ID < rows[j].ID
	})

	type serverToolKey struct {
		serverID   string
		remoteName string
	}
	added := map[serverToolKey]bool{}
	taken := map[string]bool{}
	for name := range l.byName {
		taken[name] = true
	}

	count := 0
	var skippedOver []string
	for _, row := range rows {
		if !mcpServerEnabled(row) || propString(row, "status") != mcpStatusConnected {
			continue
		}
		prefix := mcpServerPrefix(row)
		preset := propString(row, "preset")
		var matchingEntries []vocabulary.MCPToolsFrom
		for _, entry := range l.ag.MCPFrom {
			if mcpServerMatchesPattern(entry.MCP, prefix, row.ID, preset) {
				matchingEntries = append(matchingEntries, entry)
			}
		}
		if len(matchingEntries) == 0 {
			continue
		}
		pol := mcpPolicyMap(row)
		serverLabel := propString(row, "label")
		if serverLabel == "" {
			serverLabel = prefix
		}
		timeoutSec := intFrom(pol["timeoutSeconds"])
		if timeoutSec <= 0 {
			timeoutSec = mcpDefaultTimeoutSec
		}
		maxResultBytes := intFrom(pol["maxResultBytes"])

		tools := mcpDiscoveredToolsOf(row)
		sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })

		for _, rt := range tools {
			key := serverToolKey{serverID: row.ID, remoteName: rt.Name}
			if added[key] {
				continue
			}
			var chosen bool
			var effect, approval string
			for _, entry := range matchingEntries {
				if len(entry.Tools) > 0 && !slices.Contains(entry.Tools, rt.Name) {
					continue
				}
				ok, ef, ap := evaluateMCPToolPolicy(pol, rt, entry.Effect)
				if ok {
					chosen = true
					effect = ef
					approval = ap
					break
				}
			}
			if !chosen {
				continue
			}
			added[key] = true
			wireName := uniqueMCPToolName(prefix, rt.Name, taken)
			if count >= vocabulary.MaxAgentMCPTools {
				skippedOver = append(skippedOver, wireName)
				continue
			}
			taken[wireName] = true
			count++

			schema := mcp.SanitizeSchema(rt.InputSchema)
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			resolved := &resolvedMCPTool{
				wireName:       wireName,
				serverID:       row.ID,
				serverLabel:    serverLabel,
				remoteName:     rt.Name,
				description:    rt.Description,
				inputSchema:    schema,
				effect:         effect,
				approval:       approval,
				maxResultBytes: maxResultBytes,
				timeoutSeconds: timeoutSec,
			}
			desc := rt.Description
			if desc == "" {
				desc = fmt.Sprintf("MCP tool %s on %s", rt.Name, serverLabel)
			}
			l.byName[wireName] = agentTool{mcp: resolved}
			l.defs = append(l.defs, llm.Tool{
				Name:        wireName,
				Description: desc,
				Parameters:  schema,
			})
		}
	}
	if len(skippedOver) > 0 {
		l.ds.svc.log.Warn("substrate: agent toolsFrom.mcp exceeded MaxAgentMCPTools; trailing tools omitted",
			"agent", l.ag.Identity(), "max", vocabulary.MaxAgentMCPTools, "omitted", skippedOver)
	}
	return nil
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

// dispatchMCPTool executes one remote MCP tool call synchronously under timeout,
// live policy verification, secret scrubbing, untrusted wrapping, and result cap.
func (l *agentLoop) dispatchMCPTool(ctx context.Context, _ *toolRun, tool *resolvedMCPTool, args map[string]any) (string, bool) {
	if args == nil {
		args = map[string]any{}
	}
	row, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: tool.serverID})
	if err != nil {
		return toolError(err.Error()), false
	}
	if row == nil || row.DeletedAt != nil || !mcpServerEnabled(row) {
		return toolError(fmt.Sprintf("mcp server %s is unavailable or disabled", tool.serverID)), false
	}
	if status := propString(row, "status"); status != mcpStatusConnected {
		return toolError(fmt.Sprintf("mcp server %s is %s", tool.serverID, status)), false
	}

	// Re-check live policy and agent effect ceiling at call time.
	rt, ok := findDiscoveredMCPTool(row, tool.remoteName)
	if !ok {
		return toolError(fmt.Sprintf("mcp tool %q is no longer present on server %s", tool.remoteName, row.ID)), false
	}
	pol := mcpPolicyMap(row)
	var ceiling []string
	prefix := mcpServerPrefix(row)
	preset := propString(row, "preset")
	for _, entry := range l.ag.MCPFrom {
		if mcpServerMatchesPattern(entry.MCP, prefix, row.ID, preset) {
			if len(entry.Tools) == 0 || slices.Contains(entry.Tools, rt.Name) {
				ceiling = entry.Effect
				break
			}
		}
	}
	if allowed, _, _ := evaluateMCPToolPolicy(pol, rt, ceiling); !allowed {
		return toolError(fmt.Sprintf("mcp tool %q is blocked by policy on server %s", tool.remoteName, row.ID)), false
	}

	cfg, secrets, err := l.ds.buildMCPClientConfig(ctx, row, l.ds.mcpHTTPClient())
	if err != nil {
		return toolError(scrubSecretStrings(err.Error(), secrets)), false
	}
	client, err := mcp.NewClient(cfg)
	if err != nil {
		return toolError(scrubSecretStrings(err.Error(), secrets)), false
	}

	timeout := time.Duration(tool.timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = mcpDefaultTimeoutSec * time.Second
	}
	if agSec := l.ag.Budgets.ToolTimeoutSeconds; agSec > 0 {
		if agTimeout := time.Duration(agSec) * time.Second; agTimeout < timeout {
			timeout = agTimeout
		}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	res, err := client.CallTool(cctx, tool.remoteName, args)
	if err != nil {
		if late, timedOut := toolTimedOut(ctx, cctx, timeout); timedOut {
			return late, false
		}
		return toolError(scrubSecretStrings(err.Error(), secrets)), false
	}
	if res.IsError {
		wrapped := wrapMCPToolResult(tool.serverLabel, tool.remoteName, res.Content)
		return capToolResult(toolError(wrapped), l.mcpResultCap(tool.maxResultBytes)), false
	}

	if l.in.tally != nil && tool.effect != vocabulary.FunctionEffectRead {
		l.in.tally.addEffect("mcp:" + tool.effect)
	}
	wrapped := wrapMCPToolResult(tool.serverLabel, tool.remoteName, res.Content)
	out := toolJSON(map[string]any{"output": wrapped})
	return capToolResult(out, l.mcpResultCap(tool.maxResultBytes)), true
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
	base := mcpToolName(prefix, remoteName)
	if !taken[base] {
		return base
	}
	for n := 2; n < 1000; n++ {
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
	return base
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
		out = append(out, mcp.RemoteTool{
			Name:        name,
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
