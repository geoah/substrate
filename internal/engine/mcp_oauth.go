package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/mcp"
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

	serverURL := propString(row, "url")
	if serverURL == "" {
		return substrate.MCPOAuthStart{}, fmt.Errorf("%w: mcpserver %s has no url", substrate.ErrValidation, row.ID)
	}

	authObj, _ := row.Props["auth"].(map[string]any)
	oauthCfg, _ := authObj["oauth"].(map[string]any)
	sess, _ := row.Props["oauthSession"].(map[string]any)

	authorizeURL, _ := oauthCfg["authorizeURL"].(string)
	tokenURL, _ := oauthCfg["tokenURL"].(string)
	scopes := anyStrings(oauthCfg["scopes"])
	clientID, _ := oauthCfg["clientId"].(string)

	var clientSecret string
	if clientID != "" {
		clientSecret, err = ds.openSecretValue(ctx, propString(row, "oauthClientSecret"))
		if err != nil {
			return substrate.MCPOAuthStart{}, fmt.Errorf("%w: open oauthClientSecret: %w", substrate.ErrValidation, err)
		}
	} else if regID, _ := sess["registeredClientId"].(string); regID != "" {
		clientID = regID
		clientSecret, err = ds.openSecretValue(ctx, propString(row, "oauthRegisteredClientSecret"))
		if err != nil {
			return substrate.MCPOAuthStart{}, fmt.Errorf("%w: open oauthRegisteredClientSecret: %w", substrate.ErrValidation, err)
		}
	}

	var discovered *oauthflow.MCPAuthMetadata
	if authorizeURL == "" || tokenURL == "" || clientID == "" {
		wwwAuth := probeMCPWWWAuthenticate(ctx, ds.mcpProbeClient(fl), serverURL)
		discovered, err = fl.DiscoverMCPAuth(ctx, serverURL, wwwAuth)
		if err != nil {
			return substrate.MCPOAuthStart{}, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
		}
		if authorizeURL == "" {
			authorizeURL = discovered.AuthorizeURL
		}
		if tokenURL == "" {
			tokenURL = discovered.TokenURL
		}
		if len(scopes) == 0 && len(discovered.ScopesSupported) > 0 {
			scopes = discovered.ScopesSupported
		}
	}

	var registeredNewSecret string
	registeredNewClient := false
	if clientID == "" {
		if discovered == nil || discovered.RegistrationEndpoint == "" {
			return substrate.MCPOAuthStart{}, fmt.Errorf("%w: mcpserver %s has no auth.oauth.clientId and server does not advertise RFC 7591 registration_endpoint",
				substrate.ErrValidation, row.ID)
		}
		regName := "Substrate"
		if lbl := propString(row, "label"); lbl != "" {
			regName = "Substrate (" + lbl + ")"
		}
		dcr, err := fl.RegisterMCPClient(ctx, discovered.RegistrationEndpoint, regName, scopes)
		if err != nil {
			return substrate.MCPOAuthStart{}, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
		}
		clientID = dcr.ClientID
		clientSecret = dcr.ClientSecret
		registeredNewSecret = dcr.ClientSecret
		registeredNewClient = true
	}

	nextSession := maps.Clone(sess)
	if nextSession == nil {
		nextSession = map[string]any{}
	}
	nextSession["authorizeURL"] = authorizeURL
	nextSession["tokenURL"] = tokenURL
	if discovered != nil {
		if discovered.Issuer != "" {
			nextSession["issuer"] = discovered.Issuer
		}
		if discovered.Resource != "" {
			nextSession["resource"] = discovered.Resource
		}
	}
	if registeredNewClient || (oauthCfg["clientId"] == nil && nextSession["registeredClientId"] == nil) {
		nextSession["registeredClientId"] = clientID
	}

	patchProps := map[string]any{
		"status":       mcpStatusAuthorizing,
		"lastError":    nil,
		"oauthSession": nextSession,
	}
	if registeredNewClient && registeredNewSecret != "" {
		patchProps["oauthRegisteredClientSecret"] = registeredNewSecret
	}

	if err := ds.patchMCPOAuthSystem(ctx, canonical, patchProps); err != nil {
		return substrate.MCPOAuthStart{}, err
	}

	nonce, err := newID()
	if err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	verifier := oauthflow.NewVerifier()
	if err := ds.putOAuthFlow(ctx, nonce, canonical, verifier, nowUTC().Add(oauthflow.StateTTL)); err != nil {
		return substrate.MCPOAuthStart{}, err
	}
	ep := oauthflow.Endpoints{
		AuthURL:      authorizeURL,
		TokenURL:     tokenURL,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Scopes:       scopes,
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

func (ds *dataset) mcpProbeClient(fl *oauthflow.Client) *http.Client {
	if fl != nil && fl.HTTP != nil {
		return fl.HTTP
	}
	if ds.svc != nil && ds.svc.mcpHTTPClient != nil {
		return ds.svc.mcpHTTPClient
	}
	return nil
}

func probeMCPWWWAuthenticate(ctx context.Context, hc *http.Client, serverURL string) string {
	if hc == nil {
		hc = &http.Client{Timeout: mcp.DefaultClientTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := hc.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.Header.Get("WWW-Authenticate")
}

func (ds *dataset) patchMCPOAuthSystem(ctx context.Context, ref eref, props map[string]any) error {
	return ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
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
			return fmt.Errorf("%w: mcpserver %s was deleted", substrate.ErrNotFound, ref.ID)
		}
		_, err = t.patch(ref, substrate.PatchInput{Properties: props})
		return err
	})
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
	ep, secrets, err := ds.mcpOAuthEndpoints(ctx, row)
	if err != nil {
		return err
	}
	tok, err := fl.Exchange(ctx, ep, code, verifier)
	if err != nil {
		clean := scrubSecretStrings(err.Error(), secrets)
		ds.svc.log.Warn("substrate: mcp oauth code exchange failed", "server", row.ID, "error", clean)
		_ = ds.patchMCPOAuthSystem(ctx, account, map[string]any{
			"status":    mcpStatusError,
			"lastError": "OAuth code exchange failed: " + clean,
		})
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
	err = ds.patchMCPOAuthSystem(ctx, account, props)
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
		_ = ds.patchMCPOAuthSystem(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID}, map[string]any{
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
	if err := ds.patchMCPOAuthSystem(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: row.ID}, props); err != nil {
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
	authObj, _ := row.Props["auth"].(map[string]any)
	oauthCfg, _ := authObj["oauth"].(map[string]any)
	sess, _ := row.Props["oauthSession"].(map[string]any)

	authorizeURL, _ := oauthCfg["authorizeURL"].(string)
	if authorizeURL == "" {
		authorizeURL, _ = sess["authorizeURL"].(string)
	}
	tokenURL, _ := oauthCfg["tokenURL"].(string)
	if tokenURL == "" {
		tokenURL, _ = sess["tokenURL"].(string)
	}
	if authorizeURL == "" || tokenURL == "" {
		return oauthflow.Endpoints{}, nil, fmt.Errorf("%w: mcpserver %s has no discovered or configured oauth endpoints", substrate.ErrValidation, row.ID)
	}

	var secrets []string
	clientID, _ := oauthCfg["clientId"].(string)
	var clientSecret string
	if clientID != "" {
		if s, err := ds.openSecretValue(ctx, propString(row, "oauthClientSecret")); err == nil && s != "" {
			clientSecret = s
			secrets = append(secrets, s)
		}
	} else {
		clientID, _ = sess["registeredClientId"].(string)
		if s, err := ds.openSecretValue(ctx, propString(row, "oauthRegisteredClientSecret")); err == nil && s != "" {
			clientSecret = s
			secrets = append(secrets, s)
		}
	}
	if clientID == "" {
		return oauthflow.Endpoints{}, secrets, fmt.Errorf("%w: mcpserver %s has no oauth client id", substrate.ErrValidation, row.ID)
	}

	return oauthflow.Endpoints{
		AuthURL:      authorizeURL,
		TokenURL:     tokenURL,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Scopes:       anyStrings(oauthCfg["scopes"]),
	}, secrets, nil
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
	if _, err := mcp.ValidateRemoteURL(resource); err != nil {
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
