package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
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

	ep, props, err := ds.startMCPGrant(ctx, row)
	if err != nil {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	version := row.Version
	if mcpHasGrant(row) {
		// An abandoned or refused reconnect must leave the live grant
		// usable. Only its own endpoints and client can renew in place.
		// An actual destination change requires editing the connection.
		previous, _ := row.Props["oauthSession"].(map[string]any)
		candidate, _ := props["oauthSession"].(map[string]any)
		current, _, err := ds.mcpOAuthEndpoints(ctx, row)
		if err != nil {
			return substrate.MCPOAuthStart{}, err
		}
		// Pinning the final missing endpoint can make discovery unnecessary.
		// In that case retain the validated issuer and resource on the grant.
		discovered := candidate["issuer"] != nil
		if current.AuthURL != ep.AuthURL || current.TokenURL != ep.TokenURL || current.ClientID != ep.ClientID ||
			(discovered && (previous["issuer"] != candidate["issuer"] || previous["resource"] != candidate["resource"])) ||
			previous["registeredClientId"] != candidate["registeredClientId"] || props["oauthRegisteredClientSecret"] != nil {
			return substrate.MCPOAuthStart{}, fmt.Errorf("%w: MCP authorization settings changed, verify and update the connection first", substrate.ErrConflict)
		}
	} else {
		pending, err := ds.patchMCPOAuthSystem(ctx, row, props)
		if err != nil {
			return substrate.MCPOAuthStart{}, err
		}
		version = pending.Version
	}

	nonce, err := newID()
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	// An edit, refresh or completed grant invalidates every older start.
	nonce += "." + strconv.FormatInt(version, 10)
	verifier := oauthflow.NewVerifier()
	if err := ds.putOAuthFlow(ctx, nonce, canonical, verifier, nowUTC().Add(oauthflow.StateTTL)); err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	authURL, err := fl.AuthCodeURL(ep, oauthflow.State{
		Kind:       "mcp",
		Repository: ds.info.ID,
		Record:     vocabulary.RecordPath(row.Kind, row.ID),
		Nonce:      nonce,
	}, verifier)
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	return substrate.MCPOAuthStart{
		AuthorizeURL: authURL,
	}, nil
}

func mcpHasGrant(row *erow) bool {
	return propString(row, "oauthAccessToken") != "" || propString(row, "oauthRefreshToken") != ""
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

func (ds *dataset) startMCPGrant(ctx context.Context, row *erow) (oauthflow.Endpoints, map[string]any, error) {
	serverURL := propString(row, "url")
	cfg := mcpOAuthConfig(row)
	manual := mcpAuthMetadata(cfg)
	if err := oauthflow.ValidateMCPAuth(serverURL, manual); err != nil {
		return oauthflow.Endpoints{}, nil, err
	}
	clientID, _ := cfg["clientId"].(string)
	if propString(row, "oauthClientSecret") != "" && (clientID == "" || manual.TokenURL == "") {
		return oauthflow.Endpoints{}, nil, errors.New("a static MCP client secret requires a client id and token URL")
	}
	meta := manual
	scopes := anyStrings(cfg["scopes"])
	if meta.AuthorizeURL == "" || meta.TokenURL == "" || clientID == "" {
		discovered, err := ds.svc.oauth.DiscoverMCPAuth(ctx, serverURL)
		if err != nil {
			return oauthflow.Endpoints{}, nil, err
		}
		// A partial override or dynamic registration must not pair one
		// authorization server's client or code with another's token URL.
		if (manual.AuthorizeURL != "" && manual.AuthorizeURL != discovered.AuthorizeURL) ||
			(manual.TokenURL != "" && manual.TokenURL != discovered.TokenURL) {
			return oauthflow.Endpoints{}, nil, errors.New("configured MCP endpoints disagree with discovery")
		}
		meta = *discovered
		if len(scopes) == 0 {
			scopes = meta.ScopesSupported
		}
	}

	// Discovery metadata and client IDs are public. A server may already
	// know the previous credentials, even though discovery sends none.
	var secrets []string
	for _, property := range []string{"oauthAccessToken", "oauthRefreshToken", "oauthClientSecret", "oauthRegisteredClientSecret"} {
		secret, err := ds.openSecretValue(ctx, propString(row, property))
		if err != nil {
			return oauthflow.Endpoints{}, nil, err
		}
		if secret != "" {
			secrets = append(secrets, secret)
		}
	}
	if mcpAuthReflectsSecret(meta, clientID, scopes, secrets) {
		return oauthflow.Endpoints{}, nil, errors.New("invalid MCP authorization metadata")
	}

	session := map[string]any{"authorizeURL": meta.AuthorizeURL, "tokenURL": meta.TokenURL}
	if meta.Issuer != "" {
		session["issuer"] = meta.Issuer
		session["resource"] = meta.Resource
	}
	// A fresh consent replaces the grant. Never refresh the previous grant
	// using the pending session's endpoints, even while consent is pending.
	props := map[string]any{
		"status": mcpStatusAuthorizing, "lastError": nil, "oauthSession": session,
		"oauthAccessToken": nil, "oauthRefreshToken": nil, "oauthRegisteredClientSecret": nil,
		"serverInfo": nil, "discoveredAt": nil, "discoveredTools": nil,
	}
	if clientID == "" {
		prev, _ := row.Props["oauthSession"].(map[string]any)
		old := mcpAuthMetadata(prev)
		if old.Issuer == meta.Issuer && old.Resource == meta.Resource &&
			old.AuthorizeURL == meta.AuthorizeURL && old.TokenURL == meta.TokenURL {
			clientID, _ = prev["registeredClientId"].(string)
		}
		if clientID != "" {
			delete(props, "oauthRegisteredClientSecret")
		} else {
			if meta.RegistrationEndpoint == "" {
				return oauthflow.Endpoints{}, nil, errors.New("MCP server requires a client id and does not advertise dynamic registration")
			}
			name := "Substrate"
			if label := propString(row, "label"); label != "" {
				name += " (" + label + ")"
			}
			dcr, err := ds.svc.oauth.RegisterMCPClient(ctx, meta.RegistrationEndpoint, name, scopes)
			if err != nil {
				return oauthflow.Endpoints{}, nil, err
			}
			clientID = dcr.ClientID
			if mcpAuthReflectsSecret(meta, clientID, scopes, append(secrets, dcr.ClientSecret)) {
				return oauthflow.Endpoints{}, nil, errors.New("invalid MCP client registration metadata")
			}
			if dcr.ClientSecret != "" {
				props["oauthRegisteredClientSecret"] = dcr.ClientSecret
			}
		}
		session["registeredClientId"] = clientID
	}
	return oauthflow.Endpoints{
		AuthURL: meta.AuthorizeURL, TokenURL: meta.TokenURL, ClientID: clientID, Scopes: scopes,
	}, props, nil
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

func (ds *dataset) completeMCPOAuth(ctx context.Context, st oauthflow.State, code string) error {
	fl := ds.svc.oauth
	if fl == nil {
		return fmt.Errorf("%w: oauth is not configured on this substrate", substrate.ErrValidation)
	}
	account := eref{Kind: vocabulary.KindLLMMCPServer, ID: ""}
	if kind, id, ok := vocabulary.SplitRecordPath(st.Record); ok {
		account = eref{Kind: kind, ID: id}
	}
	verifier, err := ds.consumeOAuthFlow(ctx, st.Nonce, account)
	if err != nil {
		return err
	}
	row, err := ds.loadRowDB(ctx, account)
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil {
		return fmt.Errorf("%w: mcpserver %s was deleted while authorization was in flight", substrate.ErrConflict, account.ID)
	}
	if !strings.HasSuffix(st.Nonce, "."+strconv.FormatInt(row.Version, 10)) ||
		(!mcpHasGrant(row) && propString(row, "status") != mcpStatusAuthorizing) {
		return fmt.Errorf("%w: MCP connection changed, restart authorization", substrate.ErrConflict)
	}
	ep, secrets, err := ds.mcpOAuthEndpoints(ctx, row)
	if err != nil {
		return err
	}
	tok, err := fl.Exchange(ctx, ep, code, verifier)
	if err != nil {
		clean := scrubSecretStrings(err.Error(), append(secrets, code, verifier))
		ds.svc.log.Warn("substrate: mcp oauth code exchange failed", "server", row.ID, "error", clean)
		if !mcpHasGrant(row) {
			_, _ = ds.patchMCPOAuthSystem(ctx, row, map[string]any{
				"status":    mcpStatusError,
				"lastError": "OAuth code exchange failed: " + clean,
			})
		}
		return fmt.Errorf("%w: the provider code exchange failed", substrate.ErrValidation)
	}

	sess, _ := row.Props["oauthSession"].(map[string]any)
	nextSession := maps.Clone(sess)
	if nextSession == nil {
		nextSession = map[string]any{}
	}
	nextSession["grantId"] = rand.Text()
	if !tok.Expiry.IsZero() {
		nextSession["expiresAt"] = tok.Expiry.UTC().Format(time.RFC3339Nano)
	} else {
		delete(nextSession, "expiresAt")
	}

	props := map[string]any{
		"oauthAccessToken":  tok.AccessToken,
		"oauthRefreshToken": nil,
		"oauthSession":      nextSession,
		"lastError":         nil,
		"status":            mcpStatusConnected,
		"serverInfo":        nil,
		"discoveredAt":      nil,
		"discoveredTools":   nil,
	}
	resStr, _ := nextSession["resource"].(string)
	if aligned := alignMCPEndpointURL(propString(row, "url"), resStr); aligned != "" && aligned != propString(row, "url") {
		props["url"] = aligned
	}
	if tok.RefreshToken != "" {
		props["oauthRefreshToken"] = tok.RefreshToken
	}

	// Serialize the grant change with refreshes of the previous grant.
	// The discovery below needs this same lock to read the new token.
	mu := ds.mcpOAuthLock(account.ID)
	mu.Lock()
	_, err = ds.patchMCPOAuthSystem(ctx, row, props)
	mu.Unlock()
	if err != nil {
		return err
	}

	// Best-effort discovery right after OAuth consent succeeds so cached
	// discoveredTools populate immediately when the server is reachable.
	freshRow, rerr := ds.loadRowDB(ctx, account)
	if rerr == nil && freshRow != nil && freshRow.DeletedAt == nil {
		dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if _, derr := ds.refreshOneMCPServer(dctx, freshRow); derr != nil {
			ds.svc.log.Warn("substrate: post-oauth mcp discovery failed", "server", freshRow.ID, "error", derr)
		}
	}
	return nil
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
		clean := scrubSecretStrings(err.Error(), secrets)
		status := mcpStatusError
		if oauthflow.GrantRefused(err) {
			status = mcpStatusAuthorizing
		}
		_, _ = ds.patchMCPOAuthSystem(ctx, row, map[string]any{
			"status":    status,
			"lastError": "OAuth refresh failed: " + clean,
		})
		return "", fmt.Errorf("%w: refresh mcpserver %s oauth token: %s", errMCPNeedsOAuth, row.ID, clean)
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

func (ds *dataset) refreshMCPOAuthTokens(ctx context.Context) (int, error) {
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMMCPServer)
	if err != nil {
		return 0, err
	}
	horizon := nowUTC().Add(oauthRefreshWindow)
	n := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		if !mcpServerEnabled(row) || mcpAuthType(row) != "oauth2" {
			continue
		}
		if propString(row, "oauthRefreshToken") == "" {
			continue
		}
		sess, _ := row.Props["oauthSession"].(map[string]any)
		expStr, _ := sess["expiresAt"].(string)
		if expStr == "" {
			continue
		}
		exp, err := time.Parse(time.RFC3339Nano, expStr)
		if err != nil || !exp.Before(horizon) {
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
	} else if propString(row, secretProp) != "" && manual.TokenURL != meta.TokenURL {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: configure the token URL for this MCP client secret", errMCPNeedsOAuth)
	}
	if clientID == "" {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: no MCP OAuth client", errMCPNeedsOAuth)
	}
	secret, err := ds.openSecretValue(ctx, propString(row, secretProp))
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
