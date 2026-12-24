package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

var errMCPNeedsOAuth = errors.New("mcpserver oauth authorization required")

func isMCPNeedsOAuthErr(err error) bool {
	return errors.Is(err, errMCPNeedsOAuth)
}

func (ds *dataset) mcpOAuthLock(id string) *sync.Mutex {
	ds.mcpOAuthMu.Lock()
	defer ds.mcpOAuthMu.Unlock()
	if ds.mcpOAuthLocks == nil {
		ds.mcpOAuthLocks = map[string]*sync.Mutex{}
	}
	mu, ok := ds.mcpOAuthLocks[id]
	if !ok {
		mu = &sync.Mutex{}
		ds.mcpOAuthLocks[id] = mu
	}
	return mu
}

// StartMCPOAuth runs OAuth 2.1 discovery (RFC 9728 + RFC 8414), optional
// RFC 7591 Dynamic Client Registration, persists the flow nonce/verifier, and
// returns the authorization URL for one llm/mcpserver record.
func (ds *dataset) StartMCPOAuth(ctx context.Context, actor substrate.Actor, id string) (substrate.MCPOAuthStart, error) {
	fl := ds.svc.oauth
	if fl == nil {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: oauth is not configured on this substrate", substrate.ErrValidation)
	}
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: an app's token does not start an oauth flow", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(vocabulary.KindLLMMCPServer)
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	canonical, err := ds.canonicalOf(ctx, ds.db, eref{Kind: vocabulary.KindLLMMCPServer, ID: id})
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	row, err := ds.loadRowDB(ctx, canonical)
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	if row == nil || row.DeletedAt != nil {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: mcpserver %s", substrate.ErrNotFound, id)
	}
	if mcpAuthType(row) != "oauth2" {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: mcpserver %s auth.type is %q, not oauth2", substrate.ErrValidation, row.ID, mcpAuthType(row))
	}

	grant, err := ds.startMCPGrant(ctx, row)
	if err != nil {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	link, err := ds.beginOAuth(ctx, canonical, grant, row)
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	return substrate.MCPOAuthStart{AuthorizeURL: link}, nil
}

func mcpAuthMetadata(obj map[string]any) oauthflow.MCPAuthMetadata {
	var meta oauthflow.MCPAuthMetadata
	meta.AuthorizeURL, _ = obj["authorizeURL"].(string)
	meta.TokenURL, _ = obj["tokenURL"].(string)
	meta.Issuer, _ = obj["issuer"].(string)
	meta.Resource, _ = obj["resource"].(string)
	return meta
}

func mcpOAuthConfig(row *erow) map[string]any {
	auth, _ := row.Props["auth"].(map[string]any)
	cfg, _ := auth["oauth"].(map[string]any)
	return cfg
}

func (ds *dataset) startMCPGrant(ctx context.Context, row *erow) (*pendingMCP, error) {
	serverURL := propString(row, "url")
	cfg := mcpOAuthConfig(row)
	manual := mcpAuthMetadata(cfg)
	if err := oauthflow.ValidateMCPAuth(serverURL, manual); err != nil {
		return nil, err
	}
	clientID, _ := cfg["clientId"].(string)
	if holdsSecret(row, "oauthClientSecret") && (clientID == "" || manual.TokenURL == "") {
		return nil, errors.New("a static MCP client secret requires a client id and token URL")
	}
	meta := manual
	scopes := anyStrings(cfg["scopes"])
	if meta.AuthorizeURL == "" || meta.TokenURL == "" || clientID == "" {
		discovered, err := ds.svc.oauth.DiscoverMCPAuth(ctx, serverURL)
		if err != nil {
			return nil, err
		}
		// A partial override or dynamic registration must not pair one
		// authorization server's client or code with another's token URL.
		if (manual.AuthorizeURL != "" && manual.AuthorizeURL != discovered.AuthorizeURL) ||
			(manual.TokenURL != "" && manual.TokenURL != discovered.TokenURL) {
			return nil, errors.New("configured MCP endpoints disagree with discovery")
		}
		meta = *discovered
		if len(scopes) == 0 {
			scopes = meta.ScopesSupported
		}
	}

	// Discovery metadata and client IDs are public. A server may already
	// know the previous credentials, even though discovery sends none.
	var secrets []string
	var configuredSecret, registeredSecret string
	for _, property := range []string{"oauthAccessToken", "oauthRefreshToken", "oauthClientSecret", "oauthRegisteredClientSecret"} {
		secret, err := ds.openSecretProp(ctx, row, property)
		if err != nil {
			return nil, err
		}
		if secret != "" {
			secrets = append(secrets, secret)
			switch property {
			case "oauthClientSecret":
				configuredSecret = secret
			case "oauthRegisteredClientSecret":
				registeredSecret = secret
			}
		}
	}
	if mcpAuthReflectsSecret(meta, clientID, scopes, secrets) {
		return nil, errors.New("invalid MCP authorization metadata")
	}

	session := map[string]any{"authorizeURL": meta.AuthorizeURL, "tokenURL": meta.TokenURL}
	if meta.Issuer != "" {
		session["issuer"] = meta.Issuer
		session["resource"] = meta.Resource
	}
	// Keep the new settings in the sealed flow until the initiating
	// browser confirms. Refreshes still use the current approved grant.
	grant := &pendingMCP{Session: session}
	secret := configuredSecret
	if clientID == "" {
		prev, _ := row.Props["oauthSession"].(map[string]any)
		old := mcpAuthMetadata(prev)
		if old.Issuer == meta.Issuer && old.Resource == meta.Resource &&
			old.AuthorizeURL == meta.AuthorizeURL && old.TokenURL == meta.TokenURL {
			clientID, _ = prev["registeredClientId"].(string)
		}
		if clientID != "" {
			grant.RegisteredSecret = registeredSecret
		} else {
			if meta.RegistrationEndpoint == "" {
				return nil, errors.New("MCP server requires a client id and does not advertise dynamic registration")
			}
			name := "Substrate"
			if label := propString(row, "label"); label != "" {
				name += " (" + label + ")"
			}
			dcr, err := ds.svc.oauth.RegisterMCPClient(ctx, meta.RegistrationEndpoint, name, scopes)
			if err != nil {
				return nil, err
			}
			clientID = dcr.ClientID
			if mcpAuthReflectsSecret(meta, clientID, scopes, append(secrets, dcr.ClientSecret)) {
				return nil, errors.New("invalid MCP client registration metadata")
			}
			grant.RegisteredSecret = dcr.ClientSecret
		}
		session["registeredClientId"] = clientID
		secret = grant.RegisteredSecret
	}
	grant.Endpoints = oauthflow.Endpoints{
		AuthURL: meta.AuthorizeURL, TokenURL: meta.TokenURL, ClientID: clientID, ClientSecret: secret, Scopes: scopes,
	}
	return grant, nil
}

func mcpAuthReflectsSecret(meta oauthflow.MCPAuthMetadata, clientID string, scopes, secrets []string) bool {
	values := []string{meta.AuthorizeURL, meta.TokenURL, meta.RegistrationEndpoint, meta.Resource, meta.Issuer, clientID}
	for _, value := range append(values, scopes...) {
		for _, secret := range secrets {
			if secret != "" && strings.Contains(value, secret) {
				return true
			}
		}
	}
	return false
}

// All network results are conditional on the record used for the request.
// In particular, a refresh racing an edit cannot reinstall withdrawn tokens.
func (ds *dataset) patchMCPOAuthSystem(ctx context.Context, row *erow, props map[string]any) (*substrate.Record, error) {
	var out *substrate.Record
	err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
		var err error
		out, err = t.patch(row.ref(), substrate.PatchInput{Properties: props, IfVersion: &row.Version})
		return err
	})
	return out, err
}

func (m *pendingMCP) destination(row *erow) string {
	stored := propString(row, "url")
	resource, _ := m.Session["resource"].(string)
	if aligned := alignMCPEndpointURL(stored, resource); aligned != "" {
		return aligned
	}
	return stored
}

func (t *txn) activateMCPOAuth(f *pendingOAuth, row *erow) (*erow, error) {
	tok := f.Token
	nextSession := f.MCP.Session
	nextSession["grantId"] = rand.Text()
	if !tok.Expiry.IsZero() {
		nextSession["expiresAt"] = tok.Expiry.UTC().Format(time.RFC3339Nano)
	} else {
		delete(nextSession, "expiresAt")
	}

	props := map[string]any{
		"oauthAccessToken":            tok.AccessToken,
		"oauthRegisteredClientSecret": nil,
		"serverInfo":                  nil, "discoveredAt": nil, "discoveredTools": nil,
		"oauthRefreshToken": nil,
		"oauthSession":      nextSession,
		"lastError":         nil,
		"status":            mcpStatusConnected,
	}
	if secret := f.MCP.RegisteredSecret; secret != "" {
		props["oauthRegisteredClientSecret"] = secret
	}
	if dest := f.MCP.destination(row); dest != propString(row, "url") {
		props["url"] = dest
	}
	if tok.RefreshToken != "" {
		props["oauthRefreshToken"] = tok.RefreshToken
	}
	// discoveredAt, which says that the connection has worked, goes with the
	// old sign-in. The server's answer to the new one takes this away again.
	markFailing(row, props, t.now)
	if _, err := t.patch(f.Account, substrate.PatchInput{Properties: props}); err != nil {
		return nil, err
	}
	// Capture exactly the connection we approved. After commit the token
	// reader compares this snapshot to the live destination before use.
	return t.loadRow(f.Account, false)
}

func (ds *dataset) discoverAfterOAuth(ctx context.Context, approved *erow) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := ds.refreshOneMCPServer(dctx, approved); err != nil {
		ds.svc.log.Warn("substrate: post-oauth mcp discovery failed", "server", approved.ID, "error", err)
	}
}

func (ds *dataset) ensureMCPTokenFresh(ctx context.Context, row *erow) (string, error) {
	mu := ds.mcpOAuthLock(row.ID)
	mu.Lock()
	defer mu.Unlock()

	fresh, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID})
	if err != nil {
		return "", err
	}
	if fresh == nil || fresh.DeletedAt != nil {
		return "", fmt.Errorf("%w: mcpserver %s", substrate.ErrNotFound, row.ID)
	}
	if mcpConnectionDigest(fresh) != mcpConnectionDigest(row) {
		return "", fmt.Errorf("%w: mcpserver %s connection changed during authorization", substrate.ErrConflict, row.ID)
	}
	accessTok, err := ds.openSecretValue(ctx, propString(fresh, "oauthAccessToken"))
	if err != nil {
		return "", fmt.Errorf("%w: open oauthAccessToken: %w", substrate.ErrValidation, err)
	}
	refreshTok, err := ds.openSecretValue(ctx, propString(fresh, "oauthRefreshToken"))
	if err != nil {
		return "", fmt.Errorf("%w: open oauthRefreshToken: %w", substrate.ErrValidation, err)
	}
	if accessTok == "" && refreshTok == "" {
		return "", fmt.Errorf("%w: mcpserver %s requires OAuth sign-in", errMCPNeedsOAuth, row.ID)
	}

	sess, _ := fresh.Props["oauthSession"].(map[string]any)
	expStr, _ := sess["expiresAt"].(string)
	needsRefresh := accessTok == ""
	if !needsRefresh && expStr != "" {
		if exp, err := time.Parse(time.RFC3339Nano, expStr); err == nil {
			if !exp.After(nowUTC().Add(oauthRefreshWindow)) {
				needsRefresh = true
			}
		}
	}
	if !needsRefresh {
		return accessTok, nil
	}
	if refreshTok == "" {
		if accessTok != "" {
			return accessTok, nil
		}
		return "", fmt.Errorf("%w: mcpserver %s token expired and no refresh token is stored", errMCPNeedsOAuth, row.ID)
	}
	return ds.refreshOneMCPOAuth(ctx, fresh, accessTok, refreshTok)
}

const mcpRefreshFailed = "oauth refresh failed: "

// logMCPRenewFailure says which connection could not renew a refused token and
// in which way. The error itself stays out of the log: it may come from the
// store of the sign-in.
func (ds *dataset) logMCPRenewFailure(id string, err error) {
	reason := "refresh or store failed"
	switch {
	case errors.Is(err, substrate.ErrConflict):
		reason = "the record changed before the new token was stored"
	case errors.Is(err, ErrDirectoryReadOnly), errors.Is(err, ErrWriterLeaseLost):
		reason = "this process cannot write"
	}
	ds.svc.log.Warn("substrate: mcp token renewal failed", "server", logSafeID(id), "reason", reason)
}

// renewMCPToken answers the token to use after the server refused rejected:
// the stored one where another call has renewed it already, else a refreshed
// one. It answers "" where the refusal stands.
func (ds *dataset) renewMCPToken(ctx context.Context, row *erow, rejected string) (string, error) {
	mu := ds.mcpOAuthLock(row.ID)
	mu.Lock()
	defer mu.Unlock()
	// The provider may spend the refresh token it is sent, so a caller that
	// gives up must not cut the call or the store of what it answers.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ds.oauthCallBudget()+oauthStoreBudget)
	defer cancel()

	fresh, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID})
	if err != nil {
		return "", err
	}
	// The token of another consent or another destination is not this call's.
	if fresh == nil || fresh.DeletedAt != nil || mcpConnectionDigest(fresh) != mcpConnectionDigest(row) {
		return "", nil
	}
	accessTok, err := ds.openSecretValue(ctx, propString(fresh, "oauthAccessToken"))
	if err != nil {
		return "", fmt.Errorf("%w: open oauthAccessToken: %w", substrate.ErrValidation, err)
	}
	if accessTok != "" && accessTok != rejected {
		return accessTok, nil
	}
	refreshTok, err := ds.openSecretValue(ctx, propString(fresh, "oauthRefreshToken"))
	if err != nil {
		return "", fmt.Errorf("%w: open oauthRefreshToken: %w", substrate.ErrValidation, err)
	}
	if refreshTok == "" || ds.svc.oauth == nil {
		return "", nil
	}
	// A refresh whose rotated token cannot be stored is not sent (#913).
	if err := ds.oauthWriteRefusal(); err != nil {
		return "", err
	}
	token, err := ds.refreshOneMCPOAuth(ctx, fresh, accessTok, refreshTok)
	if errors.Is(err, errMCPNeedsOAuth) {
		return "", nil
	}
	return token, err
}

func (ds *dataset) refreshOneMCPOAuth(ctx context.Context, row *erow, accessTok, refreshTok string) (string, error) {
	fl := ds.svc.oauth
	if fl == nil {
		return "", fmt.Errorf("%w: oauth is not configured on this substrate", substrate.ErrValidation)
	}
	ep, secrets, err := ds.mcpOAuthEndpoints(ctx, row)
	if err != nil {
		return "", err
	}
	secrets = append(secrets, accessTok, refreshTok)

	tok, err := fl.Refresh(ctx, ep, &oauth2.Token{
		AccessToken:  accessTok,
		RefreshToken: refreshTok,
	})
	if err != nil {
		failed := fmt.Errorf(mcpRefreshFailed+"%s", scrubSecretStrings(err.Error(), secrets))
		props := map[string]any{
			"status":    mcpStatusError,
			"lastError": failed.Error(),
		}
		if oauthflow.GrantRefused(err) {
			// Final for this refresh token. Kept, it would go to the provider
			// again on every pass, once a minute.
			props["status"], props["oauthRefreshToken"] = mcpStatusAuthorizing, nil
			failed = fmt.Errorf("%w: %w", errMCPNeedsOAuth, failed)
		}
		markFailing(row, props, nowUTC())
		_, _ = ds.patchMCPOAuthSystem(ctx, row, props)
		return "", failed
	}

	sess, _ := row.Props["oauthSession"].(map[string]any)
	nextSession := maps.Clone(sess)
	if nextSession == nil {
		nextSession = map[string]any{}
	}
	if !tok.Expiry.IsZero() {
		nextSession["expiresAt"] = tok.Expiry.UTC().Format(time.RFC3339Nano)
	}
	props := map[string]any{
		"oauthAccessToken": tok.AccessToken,
		"oauthSession":     nextSession,
		"lastError":        nil,
	}
	if tok.RefreshToken != "" {
		props["oauthRefreshToken"] = tok.RefreshToken
	}
	if s := propString(row, "status"); s == "" || s == mcpStatusPending || s == mcpStatusAuthorizing || s == mcpStatusError {
		props["status"] = mcpStatusConnected
	}
	if _, err := ds.patchMCPOAuthSystem(ctx, row, props); err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

// mcpTokenDue reports whether the token pass renews the connection's access
// token: there is a refresh token for it, and it runs out within the window.
func mcpTokenDue(row *erow, now time.Time) bool {
	if !mcpServerEnabled(row) || mcpAuthType(row) != "oauth2" || propString(row, "oauthRefreshToken") == "" {
		return false
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	expStr, _ := sess["expiresAt"].(string)
	exp, err := time.Parse(time.RFC3339Nano, expStr)
	return err == nil && exp.Before(now.Add(oauthRefreshWindow))
}

func (ds *dataset) refreshMCPOAuthTokens(ctx context.Context) (int, error) {
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMMCPServer)
	if err != nil {
		return 0, err
	}
	now := nowUTC()
	n := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		if !mcpTokenDue(row, now) {
			continue
		}
		mu := ds.mcpOAuthLock(row.ID)
		mu.Lock()
		fresh, lerr := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID})
		if lerr != nil || fresh == nil || fresh.DeletedAt != nil {
			mu.Unlock()
			continue
		}
		accessTok, _ := ds.openSecretValue(ctx, propString(fresh, "oauthAccessToken"))
		refreshTok, _ := ds.openSecretValue(ctx, propString(fresh, "oauthRefreshToken"))
		if refreshTok == "" {
			mu.Unlock()
			continue
		}
		_, rerr := ds.refreshOneMCPOAuth(ctx, fresh, accessTok, refreshTok)
		mu.Unlock()
		if rerr != nil {
			ds.svc.log.Warn("substrate: mcp oauth refresh failed", "server", row.ID, "error", rerr)
			continue
		}
		n++
	}
	return n, nil
}

func (ds *dataset) mcpOAuthEndpoints(ctx context.Context, row *erow) (oauthflow.Endpoints, []string, error) {
	cfg := mcpOAuthConfig(row)
	sess, _ := row.Props["oauthSession"].(map[string]any)
	meta := mcpAuthMetadata(sess)
	manual := mcpAuthMetadata(cfg)
	if mcpAuthType(row) != "oauth2" || meta.AuthorizeURL == "" || meta.TokenURL == "" ||
		(manual.AuthorizeURL != "" && manual.AuthorizeURL != meta.AuthorizeURL) ||
		(manual.TokenURL != "" && manual.TokenURL != meta.TokenURL) {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: MCP OAuth endpoints changed", errMCPNeedsOAuth)
	}
	if err := oauthflow.ValidateMCPAuth(propString(row, "url"), meta); err != nil {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	clientID, _ := cfg["clientId"].(string)
	secretProp := "oauthClientSecret"
	if clientID == "" {
		clientID, _ = sess["registeredClientId"].(string)
		secretProp = "oauthRegisteredClientSecret"
	} else if holdsSecret(row, secretProp) && manual.TokenURL != meta.TokenURL {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: configure the token URL for this MCP client secret", errMCPNeedsOAuth)
	}
	if clientID == "" {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: no MCP OAuth client", errMCPNeedsOAuth)
	}
	secret, err := ds.openSecretProp(ctx, row, secretProp)
	if err != nil {
		return oauthflow.Endpoints{}, nil, err
	}
	return oauthflow.Endpoints{
		AuthURL: meta.AuthorizeURL, TokenURL: meta.TokenURL,
		ClientID: clientID, ClientSecret: secret, Scopes: anyStrings(cfg["scopes"]),
	}, []string{secret}, nil
}

// alignMCPEndpointURL returns the refined endpoint URL when an OAuth Protected
// Resource Metadata `resource` value points to a more specific HTTPS path on
// the same host as storedURL (for example https://mcp.ashbyhq.com/mcp/v1 when
// the record holds https://mcp.ashbyhq.com/mcp or https://mcp.ashbyhq.com).
// Servers whose root PRM omits the endpoint path (for example
// https://mcp.notion.com when storedURL is https://mcp.notion.com/mcp) return ""
// so the stored endpoint URL is preserved.
func alignMCPEndpointURL(storedURL, resource string) string {
	storedURL = strings.TrimSpace(storedURL)
	resource = strings.TrimSpace(resource)
	if storedURL == "" || resource == "" {
		return ""
	}
	su, err := url.Parse(storedURL)
	if err != nil || su.Host == "" {
		return ""
	}
	ru, err := url.Parse(resource)
	if err != nil || ru.Host == "" || ru.Fragment != "" || ru.User != nil {
		return ""
	}
	if !strings.EqualFold(ru.Scheme, "https") || !strings.EqualFold(ru.Host, su.Host) {
		return ""
	}
	if err := oauthflow.ValidateMCPResource(storedURL, resource); err != nil {
		return ""
	}
	suPath := strings.TrimRight(su.Path, "/")
	ruPath := strings.TrimRight(ru.Path, "/")
	if ruPath == "" {
		return ""
	}
	if suPath != "" && !strings.HasPrefix(ruPath, suPath+"/") {
		return ""
	}
	if ru.RawQuery == "" && su.RawQuery != "" {
		ru.RawQuery = su.RawQuery
	}
	return ru.String()
}

func intFrom(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}
