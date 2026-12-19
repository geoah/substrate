package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/providersecret"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	authTypeAPIKey = "apikey"
	authTypeOAuth2 = "oauth2"

	billingModeSubscription = "subscription"
	billingModePlanCredits  = "plancredits"
	billingModeAPIKey       = "apikey"
	billingModeOperator     = "operator"

	oauthSessionStatusPending      = "pending"
	oauthSessionStatusConnected    = "connected"
	oauthSessionStatusError        = "error"
	oauthSessionStatusRevoked      = "revoked"
	oauthSessionStatusDisconnected = "disconnected"
)

// pendingLLMOAuth carries the SIWC metadata, PKCE nonce, host binding, and
// reconnect constraints for one llm/provider OAuth attempt.
type pendingLLMOAuth struct {
	Meta              oauthflow.SIWCMetadata
	InitialClientID   string
	IssuedClientID    string
	AgentHostID       string
	Nonce             string
	ExpectedSubject   string
	ExpectedWorkspace string
	Identity          oauthflow.SIWCIdentity
}

func providerAuthType(row *erow) string {
	if row == nil {
		return authTypeAPIKey
	}
	if s := propString(row, "authType"); s != "" {
		return s
	}
	return authTypeAPIKey
}

func providerBillingMode(row *erow) string {
	if row == nil {
		return billingModeAPIKey
	}
	if s := propString(row, "billingMode"); s != "" {
		return s
	}
	if providerAuthType(row) == authTypeOAuth2 {
		return billingModeSubscription
	}
	return billingModeAPIKey
}

func providerIsIsolatedBilling(row *erow) bool {
	if row == nil {
		return false
	}
	if providerAuthType(row) == authTypeOAuth2 {
		return true
	}
	bm := providerBillingMode(row)
	return bm == billingModeSubscription || bm == billingModePlanCredits
}

func (ds *dataset) siwcAPIHost() string {
	if ds.svc.oauth != nil {
		return ds.svc.oauth.SIWCAPIHost()
	}
	return oauthflow.SIWCAllowedAPIHost
}

func (ds *dataset) siwcResource() string {
	if ds.svc.oauth != nil {
		return ds.svc.oauth.SIWCResource()
	}
	return oauthflow.SIWCDefaultResource
}

func (ds *dataset) siwcAllowHTTP() bool {
	if ds.svc.oauth != nil {
		return ds.svc.oauth.SIWCAllowHTTP()
	}
	return false
}

func (ds *dataset) llmOAuthLock(id string) *sync.Mutex {
	ds.llmOAuthMu.Lock()
	defer ds.llmOAuthMu.Unlock()
	if ds.llmOAuthLocks == nil {
		ds.llmOAuthLocks = map[string]*sync.Mutex{}
	}
	mu, ok := ds.llmOAuthLocks[id]
	if !ok {
		mu = &sync.Mutex{}
		ds.llmOAuthLocks[id] = mu
	}
	return mu
}

func newAgentHostID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return fmt.Sprintf("urn:uuid:%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32]), nil
}

// StartLLMProviderOAuth initiates a Sign in with ChatGPT (OAuth 2.0 + PKCE)
// flow bound to one llm/provider row (owner/admin only).
func (ds *dataset) StartLLMProviderOAuth(ctx context.Context, actor substrate.Actor, id string) (substrate.LLMProviderOAuthStart, error) {
	fl := ds.svc.oauth
	if fl == nil {
		return substrate.LLMProviderOAuthStart{}, fmt.Errorf("%w: oauth is not configured on this substrate", substrate.ErrValidation)
	}
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return substrate.LLMProviderOAuthStart{}, fmt.Errorf("%w: an app's token does not start an oauth flow", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(typeProvider)
	if err != nil {
		return substrate.LLMProviderOAuthStart{}, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return substrate.LLMProviderOAuthStart{}, err
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return substrate.LLMProviderOAuthStart{}, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		return substrate.LLMProviderOAuthStart{}, fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
	}
	if providerAuthType(row) != authTypeOAuth2 || propString(row, "wire") != string(llm.WireOpenAIResponses) {
		return substrate.LLMProviderOAuthStart{}, fmt.Errorf("%w: llm/provider %s must use authType oauth2 and wire openairesponses", substrate.ErrValidation, id)
	}
	meta, err := fl.DiscoverSIWC(ctx)
	if err != nil {
		return substrate.LLMProviderOAuthStart{}, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	hostID, _ := sess["agentHostId"].(string)
	if hostID == "" {
		hostID, err = newAgentHostID()
		if err != nil {
			return substrate.LLMProviderOAuthStart{}, err
		}
	}
	clientID, _ := sess["clientId"].(string)
	prevSub, _ := sess["subject"].(string)
	prevWS, _ := sess["workspaceId"].(string)
	status, _ := sess["status"].(string)
	// A clean disconnect clears the bound account so the row can connect a
	// different account; reconnecting an existing/revoked session keeps the
	// binding to prevent silent account swaps.
	if status == oauthSessionStatusDisconnected {
		clientID, prevSub, prevWS = "", "", ""
	}
	llmGrant := &pendingLLMOAuth{
		Meta:              meta,
		InitialClientID:   clientID,
		AgentHostID:       hostID,
		Nonce:             rand.Text(),
		ExpectedSubject:   prevSub,
		ExpectedWorkspace: prevWS,
	}
	link, err := ds.beginLLMOAuth(ctx, row, llmGrant)
	if err != nil {
		return substrate.LLMProviderOAuthStart{}, err
	}
	return substrate.LLMProviderOAuthStart{AuthorizeURL: link}, nil
}

func (ds *dataset) beginLLMOAuth(ctx context.Context, row *erow, llmGrant *pendingLLMOAuth) (string, error) {
	browser := substrate.OAuthBrowserFrom(ctx)
	f := &pendingOAuth{
		Account:   row.ref(),
		Identity:  substrate.IdentityFrom(ctx),
		Initiator: substrate.PrincipalFrom(ctx),
		Authority: ds.Repository().Authority,
		Expires:   nowUTC().Add(oauthflow.StateTTL),
		LLM:       llmGrant,
	}
	target, err := ds.checkedOAuthTarget(ctx, f, false)
	if err != nil {
		return "", err
	}
	if browser.Pair {
		id := "pair-" + rand.Text()
		u, err := url.Parse(ds.svc.oauth.CallbackURL)
		if err != nil || u.Host == "" {
			return "", substrate.ErrValidation
		}
		link := u.ResolveReference(&url.URL{Path: "/connect/" + id})
		return link.String(), ds.putOAuthFlow(ctx, id, "", f)
	}
	return ds.authorizeOAuth(ctx, f, target)
}

func (ds *dataset) patchLLMOAuthSystem(ctx context.Context, row *erow, props map[string]any) (*substrate.Record, error) {
	var out *substrate.Record
	err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
		var err error
		out, err = t.patch(row.ref(), substrate.PatchInput{Properties: props, IfVersion: &row.Version})
		return err
	})
	return out, err
}

func (t *txn) activateLLMOAuth(f *pendingOAuth, row *erow) (*erow, error) {
	tok := f.Token
	id := f.LLM.Identity
	meta := f.LLM.Meta
	sess := map[string]any{
		"grantId":         rand.Text(),
		"status":          oauthSessionStatusConnected,
		"agentHostId":     f.LLM.AgentHostID,
		"issuer":          meta.Issuer,
		"authorizeURL":    meta.AuthorizeURL,
		"tokenURL":        meta.TokenURL,
		"resource":        meta.Resource,
		"lastRefreshedAt": nowUTC().Format(time.RFC3339Nano),
		"lastError":       nil,
	}
	if meta.RevocationURL != "" {
		sess["revocationURL"] = meta.RevocationURL
	}
	if cid := f.LLM.IssuedClientID; cid != "" {
		sess["clientId"] = cid
	} else if f.LLM.InitialClientID != "" {
		sess["clientId"] = f.LLM.InitialClientID
	}
	if !tok.Expiry.IsZero() {
		sess["expiresAt"] = tok.Expiry.UTC().Format(time.RFC3339Nano)
	}
	if len(f.Scopes) > 0 {
		sess["scopes"] = stringsToAny(f.Scopes)
	}
	if id.Subject != "" {
		sess["subject"] = id.Subject
	}
	if id.Email != "" {
		sess["email"] = id.Email
	}
	if id.WorkspaceID != "" {
		sess["workspaceId"] = id.WorkspaceID
	}
	if id.WorkspaceName != "" {
		sess["workspaceName"] = id.WorkspaceName
	}
	if id.PlanType != "" {
		sess["planType"] = id.PlanType
	}
	props := map[string]any{
		"oauthAccessToken": tok.AccessToken,
		"oauthSession":     sess,
	}
	if tok.RefreshToken != "" {
		props["oauthRefreshToken"] = tok.RefreshToken
	} else {
		props["oauthRefreshToken"] = nil
	}
	if id.WorkspaceName != "" && propString(row, "organization") == "" {
		props["organization"] = id.WorkspaceName
	}
	if _, err := t.patch(f.Account, substrate.PatchInput{
		Properties:    props,
		AddFinalizers: []string{finalizerOAuth},
	}); err != nil {
		return nil, err
	}
	return t.loadRow(f.Account, false)
}

func (ds *dataset) ensureLLMProviderTokenFresh(ctx context.Context, id string) (string, string, error) {
	mu := ds.llmOAuthLock(id)
	mu.Lock()
	defer mu.Unlock()

	fresh, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return "", "", err
	}
	if fresh == nil || fresh.DeletedAt != nil || fresh.Kind != typeProvider {
		return "", "", fmt.Errorf("%w: llm/provider %s does not resolve", substrate.ErrNotFound, id)
	}
	if providerAuthType(fresh) != authTypeOAuth2 || propString(fresh, "wire") != string(llm.WireOpenAIResponses) {
		return "", "", fmt.Errorf("%w: llm/provider %s is not a Sign in with ChatGPT row", substrate.ErrValidation, id)
	}
	baseURL := propString(fresh, "baseURL")
	if baseURL == "" {
		baseURL = ds.siwcResource()
	}
	if err := validateProviderSIWCBaseURL(baseURL, ds.siwcAPIHost(), ds.siwcAllowHTTP()); err != nil {
		return "", "", fmt.Errorf("%w: %w", substrate.ErrValidation, err)
	}
	sess, _ := fresh.Props["oauthSession"].(map[string]any)
	status, _ := sess["status"].(string)
	if status == oauthSessionStatusRevoked {
		return "", "", &keyRefusedError{text: fmt.Sprintf("ChatGPT access for %q was revoked. Reconnect on Providers.", id)}
	}
	if status == oauthSessionStatusDisconnected {
		return "", "", substrate.WithReason(
			fmt.Errorf("%w: llm/provider %q is disconnected; reconnect Sign in with ChatGPT on Providers", substrate.ErrValidation, id),
			substrate.ReasonProviderKeyMissing,
		)
	}
	scopes := anyStrings(sess["scopes"])
	if !slices.Contains(scopes, oauthflow.SIWCScopeDirect) {
		return "", "", &keyRefusedError{text: fmt.Sprintf("llm/provider %q is missing required scope %s. Reconnect on Providers.", id, oauthflow.SIWCScopeDirect)}
	}
	clientID, _ := sess["clientId"].(string)
	agentHostID, _ := sess["agentHostId"].(string)
	subject, _ := sess["subject"].(string)
	if clientID == "" || agentHostID == "" || subject == "" {
		return "", "", substrate.WithReason(
			fmt.Errorf("%w: llm/provider %q has an incomplete Sign in with ChatGPT session; reconnect on Providers", substrate.ErrValidation, id),
			substrate.ReasonProviderKeyMissing,
		)
	}
	accessTok, err := ds.openSecretValue(ctx, propString(fresh, "oauthAccessToken"))
	if err != nil {
		return "", "", fmt.Errorf("%w: open oauthAccessToken: %w", substrate.ErrValidation, err)
	}
	refreshTok, err := ds.openSecretValue(ctx, propString(fresh, "oauthRefreshToken"))
	if err != nil {
		return "", "", fmt.Errorf("%w: open oauthRefreshToken: %w", substrate.ErrValidation, err)
	}
	if accessTok == "" && refreshTok == "" {
		return "", "", substrate.WithReason(
			fmt.Errorf("%w: llm/provider %q is not connected; sign in with ChatGPT on Providers", substrate.ErrValidation, id),
			substrate.ReasonProviderKeyMissing,
		)
	}
	needsRefresh := accessTok == ""
	if !needsRefresh {
		if expStr, _ := sess["expiresAt"].(string); expStr != "" {
			if exp, perr := time.Parse(time.RFC3339Nano, expStr); perr == nil {
				if !exp.After(nowUTC().Add(oauthRefreshWindow)) {
					needsRefresh = true
				}
			}
		}
	}
	if !needsRefresh {
		return accessTok, baseURL, nil
	}
	if refreshTok == "" {
		return "", "", &keyRefusedError{text: fmt.Sprintf("ChatGPT token for %q expired and no refresh token is stored. Reconnect on Providers.", id)}
	}
	nextTok, err := ds.refreshOneLLMOAuth(ctx, fresh, accessTok, refreshTok)
	if err != nil {
		return "", "", err
	}
	return nextTok, baseURL, nil
}

func (ds *dataset) refreshOneLLMOAuth(ctx context.Context, row *erow, accessTok, refreshTok string) (string, error) {
	fl := ds.svc.oauth
	if fl == nil {
		return "", fmt.Errorf("%w: oauth is not configured on this substrate", substrate.ErrValidation)
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	clientID, _ := sess["clientId"].(string)
	tokenURL, _ := sess["tokenURL"].(string)
	issuer, _ := sess["issuer"].(string)
	resource, _ := sess["resource"].(string)
	if resource == "" {
		resource = ds.siwcResource()
	}
	meta := oauthflow.SIWCMetadata{
		Issuer:   issuer,
		TokenURL: tokenURL,
		Resource: resource,
	}
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ds.oauthCallBudget())
	tok, err := fl.RefreshSIWC(callCtx, meta, clientID, refreshTok)
	cancel()
	if err != nil {
		clean := scrubSecretStrings(err.Error(), []string{accessTok, refreshTok})
		nextSess := maps.Clone(sess)
		if nextSess == nil {
			nextSess = map[string]any{}
		}
		nextSess["lastError"] = "OAuth refresh failed: " + clean
		props := map[string]any{"oauthSession": nextSess}
		if oauthflow.GrantRefused(err) {
			nextSess["status"] = oauthSessionStatusRevoked
			props["oauthAccessToken"] = nil
		} else {
			nextSess["status"] = oauthSessionStatusError
		}
		storeCtx, cancelStore := ds.oauthStoreContext(ctx)
		_, _ = ds.patchLLMOAuthSystem(storeCtx, row, props)
		cancelStore()
		if oauthflow.GrantRefused(err) {
			return "", &keyRefusedError{text: fmt.Sprintf("ChatGPT access for %q was revoked (%s). Reconnect on Providers.", row.ID, clean)}
		}
		return "", fmt.Errorf("llm/provider %q OAuth refresh failed: %s", row.ID, clean)
	}
	nextSess := maps.Clone(sess)
	if nextSess == nil {
		nextSess = map[string]any{}
	}
	nextSess["status"] = oauthSessionStatusConnected
	nextSess["lastRefreshedAt"] = nowUTC().Format(time.RFC3339Nano)
	nextSess["lastError"] = nil
	if !tok.Expiry.IsZero() {
		nextSess["expiresAt"] = tok.Expiry.UTC().Format(time.RFC3339Nano)
	}
	props := map[string]any{
		"oauthAccessToken": tok.AccessToken,
		"oauthSession":     nextSess,
	}
	if tok.RefreshToken != "" {
		props["oauthRefreshToken"] = tok.RefreshToken
	}
	storeCtx, cancelStore := ds.oauthStoreContext(ctx)
	_, perr := ds.patchLLMOAuthSystem(storeCtx, row, props)
	cancelStore()
	if perr != nil {
		return "", perr
	}
	return tok.AccessToken, nil
}

func (ds *dataset) refreshLLMOAuthTokens(ctx context.Context) (int, error) {
	rows, err := ds.liveRowsOf(ctx, typeProvider)
	if err != nil {
		return 0, err
	}
	horizon := nowUTC().Add(oauthRefreshWindow)
	n := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		if providerAuthType(row) != authTypeOAuth2 || propString(row, "oauthRefreshToken") == "" {
			continue
		}
		sess, _ := row.Props["oauthSession"].(map[string]any)
		status, _ := sess["status"].(string)
		if status == oauthSessionStatusRevoked || status == oauthSessionStatusDisconnected {
			continue
		}
		expStr, _ := sess["expiresAt"].(string)
		if expStr == "" {
			continue
		}
		exp, err := time.Parse(time.RFC3339Nano, expStr)
		if err != nil || !exp.Before(horizon) {
			continue
		}
		mu := ds.llmOAuthLock(row.ID)
		mu.Lock()
		fresh, lerr := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: row.ID})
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
		_, rerr := ds.refreshOneLLMOAuth(ctx, fresh, accessTok, refreshTok)
		mu.Unlock()
		if rerr != nil {
			ds.svc.log.Warn("substrate: llm provider oauth refresh failed", "provider", row.ID, "error", rerr)
			continue
		}
		n++
	}
	return n, nil
}

func (ds *dataset) markLLMOAuthRevoked(ctx context.Context, id, errText string) {
	mu := ds.llmOAuthLock(id)
	mu.Lock()
	defer mu.Unlock()
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil || row == nil || row.DeletedAt != nil {
		return
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	nextSess := maps.Clone(sess)
	if nextSess == nil {
		nextSess = map[string]any{}
	}
	nextSess["status"] = oauthSessionStatusRevoked
	nextSess["lastError"] = errText
	storeCtx, cancel := ds.oauthStoreContext(ctx)
	_, _ = ds.patchLLMOAuthSystem(storeCtx, row, map[string]any{
		"oauthAccessToken": nil,
		"oauthSession":     nextSess,
	})
	cancel()
}

// DisconnectLLMProvider revokes the SIWC grant (best effort), clears sealed
// tokens, resets account binding while preserving agentHostId, and drops the
// OAuth finalizer.
func (ds *dataset) DisconnectLLMProvider(ctx context.Context, actor substrate.Actor, id string) (substrate.LLMProviderDisconnect, error) {
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return substrate.LLMProviderDisconnect{}, fmt.Errorf("%w: an app's token cannot disconnect a provider", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(typeProvider)
	if err != nil {
		return substrate.LLMProviderDisconnect{}, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return substrate.LLMProviderDisconnect{}, err
	}
	mu := ds.llmOAuthLock(id)
	mu.Lock()
	defer mu.Unlock()

	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return substrate.LLMProviderDisconnect{}, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		return substrate.LLMProviderDisconnect{}, fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	accessTok, _ := ds.openSecretValue(ctx, propString(row, "oauthAccessToken"))
	refreshTok, _ := ds.openSecretValue(ctx, propString(row, "oauthRefreshToken"))
	clientID, _ := sess["clientId"].(string)
	revocationURL, _ := sess["revocationURL"].(string)

	out := substrate.LLMProviderDisconnect{ID: id, Status: oauthSessionStatusDisconnected}
	if ds.svc.oauth != nil && revocationURL != "" && (refreshTok != "" || accessTok != "") {
		rerr := ds.svc.oauth.RevokeSIWC(ctx, revocationURL, clientID, &oauth2.Token{
			AccessToken:  accessTok,
			RefreshToken: refreshTok,
		})
		if rerr != nil {
			out.Warning = "Local credentials were cleared, but remote revocation could not be confirmed. You can also revoke access in ChatGPT Settings."
			ds.svc.log.Warn("substrate: llm provider oauth revoke failed", "provider", id, "error", rerr)
		} else {
			out.RemoteRevoked = true
		}
	}
	nextSess := map[string]any{
		"status": oauthSessionStatusDisconnected,
	}
	if hostID, _ := sess["agentHostId"].(string); hostID != "" {
		nextSess["agentHostId"] = hostID
	}
	if err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
		_, err := t.patch(row.ref(), substrate.PatchInput{
			Properties: map[string]any{
				"oauthAccessToken":  nil,
				"oauthRefreshToken": nil,
				"oauthSession":      nextSess,
			},
			RemoveFinalizers: []string{finalizerOAuth},
			IfVersion:        &row.Version,
		})
		return err
	}); err != nil {
		return substrate.LLMProviderDisconnect{}, err
	}
	return out, nil
}

func (ds *dataset) revokeLLMOAuthGrants(ctx context.Context, recordID string) {
	if ds.svc.oauth == nil {
		return
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: recordID})
	if err != nil || row == nil {
		return
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	revocationURL, _ := sess["revocationURL"].(string)
	clientID, _ := sess["clientId"].(string)
	if revocationURL == "" {
		return
	}
	accessTok, _ := ds.openSecretValue(ctx, propString(row, "oauthAccessToken"))
	refreshTok, _ := ds.openSecretValue(ctx, propString(row, "oauthRefreshToken"))
	if accessTok == "" && refreshTok == "" {
		return
	}
	if err := ds.svc.oauth.RevokeSIWC(ctx, revocationURL, clientID, &oauth2.Token{
		AccessToken:  accessTok,
		RefreshToken: refreshTok,
	}); err != nil {
		ds.svc.log.Warn("substrate: llm provider delete revoke failed", "provider", recordID, "error", err)
	}
}

// DiscoverLLMProviderModels fetches account-specific models from the provider
// and registers missing llm/model records referencing this provider row.
func (ds *dataset) DiscoverLLMProviderModels(ctx context.Context, actor substrate.Actor, id string) (substrate.LLMProviderDiscoverModels, error) {
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return substrate.LLMProviderDiscoverModels{}, fmt.Errorf("%w: an app's token cannot discover provider models", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(typeProvider)
	if err != nil {
		return substrate.LLMProviderDiscoverModels{}, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return substrate.LLMProviderDiscoverModels{}, err
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return substrate.LLMProviderDiscoverModels{}, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		return substrate.LLMProviderDiscoverModels{}, fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
	}
	return ds.discoverLLMProviderModels(ctx, row)
}

func (ds *dataset) discoverLLMProviderModels(ctx context.Context, row *erow) (substrate.LLMProviderDiscoverModels, error) {
	now := nowUTC()
	var discovered []llm.DiscoveredModel
	var err error
	if providerAuthType(row) == authTypeOAuth2 {
		tok, baseURL, terr := ds.ensureLLMProviderTokenFresh(ctx, row.ID)
		if terr != nil {
			return substrate.LLMProviderDiscoverModels{}, terr
		}
		discovered, err = llm.DiscoverOpenAIModels(ctx, llm.Config{
			BaseURL:            baseURL,
			APIKey:             tok,
			SubscriptionDirect: true,
			AllowedHosts:       []string{ds.siwcAPIHost()},
		})
		if err != nil && providersecret.KeyRefusal(err) != 0 {
			ds.markLLMOAuthRevoked(ctx, row.ID, err.Error())
		}
	} else {
		pc, perr := ds.resolveProvider(ctx, row.ID)
		if perr != nil {
			return substrate.LLMProviderDiscoverModels{}, perr
		}
		switch pc.wire {
		case llm.WireAnthropic:
			discovered, err = llm.VerifyAnthropicKey(ctx, pc.cfg)
		case llm.WireOpenAI, llm.WireOpenAIResponses:
			discovered, err = llm.DiscoverOpenAIModels(ctx, pc.cfg)
		default:
			return substrate.LLMProviderDiscoverModels{}, fmt.Errorf("%w: model discovery is not supported for wire %q", substrate.ErrValidation, pc.wire)
		}
	}
	if err != nil {
		return substrate.LLMProviderDiscoverModels{}, err
	}
	out := substrate.LLMProviderDiscoverModels{
		ID:           row.ID,
		DiscoveredAt: now,
		Models:       make([]substrate.LLMProviderDiscoveredModel, 0, len(discovered)),
	}
	ids := make([]string, 0, len(discovered))
	for _, m := range discovered {
		ids = append(ids, m.ID)
		recID := ds.upsertDiscoveredModel(ctx, row.ID, m)
		out.Models = append(out.Models, substrate.LLMProviderDiscoveredModel{
			ID:            m.ID,
			DisplayName:   m.DisplayName,
			ContextWindow: m.ContextWindow,
			RecordID:      recID,
		})
	}
	if providerAuthType(row) == authTypeOAuth2 {
		fresh, ferr := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: row.ID})
		if ferr == nil && fresh != nil && fresh.DeletedAt == nil {
			sess, _ := fresh.Props["oauthSession"].(map[string]any)
			nextSess := maps.Clone(sess)
			if nextSess == nil {
				nextSess = map[string]any{}
			}
			nextSess["discoveredAt"] = now.Format(time.RFC3339Nano)
			nextSess["discoveredModels"] = stringsToAny(ids)
			_, _ = ds.patchLLMOAuthSystem(ctx, fresh, map[string]any{"oauthSession": nextSess})
		}
	}
	return out, nil
}

func (ds *dataset) upsertDiscoveredModel(ctx context.Context, providerID string, m llm.DiscoveredModel) string {
	recID := providerID + ":" + sanitizeModelSlug(m.ID)
	providerRef := map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(typeProvider, providerID)}
	// Do not overwrite owner-edited records or duplicate an existing (provider, model) pair.
	if existing, err := modelPairHolder(ctx, ds.db, "", map[string]any{
		"provider": providerRef,
		"model":    m.ID,
	}); err == nil && existing != "" {
		return existing
	}
	if row, err := ds.loadRowDB(ctx, eref{Kind: typeModel, ID: recID}); err == nil && row != nil {
		return recID
	}
	props := map[string]any{
		"provider": providerRef,
		"model":    m.ID,
	}
	if m.DisplayName != "" {
		props["label"] = m.DisplayName
	}
	if m.ContextWindow > 0 {
		props["contextWindow"] = m.ContextWindow
	}
	// Copy reference pricing/contextWindow from shipped model seed when model id matches.
	for _, shipped := range ds.svc.shippedRecords {
		if shipped.Kind != typeModel {
			continue
		}
		if sm, _ := shipped.Properties["model"].(string); sm == m.ID {
			if props["label"] == nil {
				if lbl, _ := shipped.Properties["label"].(string); lbl != "" {
					props["label"] = lbl
				}
			}
			if props["contextWindow"] == nil && shipped.Properties["contextWindow"] != nil {
				props["contextWindow"] = shipped.Properties["contextWindow"]
			}
			if shipped.Properties["pricing"] != nil {
				props["pricing"] = shipped.Properties["pricing"]
			}
			break
		}
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		_, err := t.put(substrate.PutInput{Kind: typeModel, ID: recID, Properties: props})
		return err
	}); err != nil {
		ds.svc.log.Warn("substrate: could not create discovered llm/model", "provider", providerID, "model", m.ID, "error", err)
		return ""
	}
	return recID
}

func sanitizeModelSlug(model string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(model) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "model"
	}
	return out
}

// VerifyLLMProvider runs preflight key/session/credit verification and stamps
// verifiedAt and verificationNote on the provider row.
func (ds *dataset) VerifyLLMProvider(ctx context.Context, actor substrate.Actor, id string, in substrate.LLMProviderVerifyInput) (substrate.LLMProviderVerify, error) {
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return substrate.LLMProviderVerify{}, fmt.Errorf("%w: an app's token cannot verify a provider", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(typeProvider)
	if err != nil {
		return substrate.LLMProviderVerify{}, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return substrate.LLMProviderVerify{}, err
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return substrate.LLMProviderVerify{}, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		return substrate.LLMProviderVerify{}, fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
	}
	bm := providerBillingMode(row)
	ceiling, windowDays := providerCreditCeiling(row)
	allowExtra, _ := row.Props["allowExtraUsage"].(bool)
	out := substrate.LLMProviderVerify{
		ID:                 id,
		BillingMode:        bm,
		CreditCeilingCents: ceiling,
		CreditWindowDays:   windowDays,
	}
	if bm == billingModePlanCredits {
		if ceiling == nil {
			out.Warnings = append(out.Warnings, "No local credit ceiling is set. Configure creditCeilingCents and disable auto-reload in Console to avoid charging purchased balances.")
		}
		if allowExtra {
			out.Warnings = append(out.Warnings, "Purchased balances or auto-reload may take over when monthly plan credits run out.")
		} else {
			out.Warnings = append(out.Warnings, "Verify in your provider console that auto-reload is off if you want credits-only usage.")
		}
		usedUSD, uerr := ds.providerCreditUsedUSD(ctx, id, windowDays)
		if uerr == nil {
			out.UsedCreditCents = int64(math.Ceil(usedUSD*100 - spendEpsilon))
		}
	}
	if bm == billingModeSubscription && allowExtra {
		out.Warnings = append(out.Warnings, "Extra subscription credits may be used when included plan usage runs out.")
	}

	var discovered []llm.DiscoveredModel
	var verr error
	if providerAuthType(row) == authTypeOAuth2 {
		tok, baseURL, terr := ds.ensureLLMProviderTokenFresh(ctx, id)
		if terr != nil {
			verr = terr
			out.Status = oauthSessionStatusRevoked
			if strings.Contains(terr.Error(), "disconnected") {
				out.Status = oauthSessionStatusDisconnected
			}
		} else {
			discovered, verr = llm.DiscoverOpenAIModels(ctx, llm.Config{
				BaseURL:            baseURL,
				APIKey:             tok,
				SubscriptionDirect: true,
				AllowedHosts:       []string{ds.siwcAPIHost()},
			})
			if verr != nil {
				if providersecret.KeyRefusal(verr) != 0 {
					ds.markLLMOAuthRevoked(ctx, id, verr.Error())
					out.Status = oauthSessionStatusRevoked
				} else {
					out.Status = oauthSessionStatusError
				}
			} else {
				out.Status = oauthSessionStatusConnected
			}
		}
	} else {
		pc, perr := ds.resolveProvider(ctx, id)
		if perr != nil {
			verr = perr
			out.Status = "error"
		} else {
			switch pc.wire {
			case llm.WireAnthropic:
				discovered, verr = llm.VerifyAnthropicKey(ctx, pc.cfg)
			case llm.WireOpenAI, llm.WireOpenAIResponses:
				discovered, verr = llm.DiscoverOpenAIModels(ctx, pc.cfg)
			default:
				out.Status = "ready"
			}
			if verr != nil {
				out.Status = "error"
			} else if out.Status == "" {
				out.Status = "ready"
			}
		}
	}

	now := nowUTC()
	out.VerifiedAt = &now
	note := "Verified"
	if verr != nil {
		out.OK = false
		out.Error = verr.Error()
		note = "Verification failed: " + verr.Error()
	} else {
		out.OK = true
		out.Models = make([]substrate.LLMProviderDiscoveredModel, 0, len(discovered))
		ids := make([]string, 0, len(discovered))
		for _, m := range discovered {
			ids = append(ids, m.ID)
			var recID string
			if in.SyncModels {
				recID = ds.upsertDiscoveredModel(ctx, id, m)
			}
			out.Models = append(out.Models, substrate.LLMProviderDiscoveredModel{
				ID:            m.ID,
				DisplayName:   m.DisplayName,
				ContextWindow: m.ContextWindow,
				RecordID:      recID,
			})
		}
		if in.SyncModels && providerAuthType(row) == authTypeOAuth2 {
			fresh, ferr := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
			if ferr == nil && fresh != nil && fresh.DeletedAt == nil {
				sess, _ := fresh.Props["oauthSession"].(map[string]any)
				nextSess := maps.Clone(sess)
				if nextSess == nil {
					nextSess = map[string]any{}
				}
				nextSess["discoveredAt"] = now.Format(time.RFC3339Nano)
				nextSess["discoveredModels"] = stringsToAny(ids)
				_, _ = ds.patchLLMOAuthSystem(ctx, fresh, map[string]any{"oauthSession": nextSess})
			}
		}
		if len(discovered) > 0 {
			note = fmt.Sprintf("Verified (%d models discovered)", len(discovered))
		}
	}
	fresh, ferr := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if ferr == nil && fresh != nil && fresh.DeletedAt == nil {
		_, _ = ds.patchLLMOAuthSystem(ctx, fresh, map[string]any{
			"verifiedAt":       now.Format(time.RFC3339Nano),
			"verificationNote": note,
		})
	}
	return out, nil
}

func validateProviderSIWCBaseURL(rawURL, expectedHost string, allowHTTP bool) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("baseURL %q is invalid for Sign in with ChatGPT", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(allowHTTP && scheme == "http") {
		return errors.New("baseURL must use https for Sign in with ChatGPT")
	}
	if !strings.EqualFold(u.Hostname(), expectedHost) {
		return fmt.Errorf("baseURL host %q is not allowed for Sign in with ChatGPT (expected %q)", u.Hostname(), expectedHost)
	}
	return nil
}

// oauthLLMClient wraps every completion on an authType: oauth2 row: refreshes
// tokens on demand, restricts dials to the official OpenAI API host, enforces
// SubscriptionDirect preview shaping, and marks the session revoked on 401/403
// credential refusal.
type oauthLLMClient struct {
	ds         *dataset
	providerID string
	baseCfg    llm.Config
}

func (c *oauthLLMClient) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	tok, baseURL, err := c.ds.ensureLLMProviderTokenFresh(ctx, c.providerID)
	if err != nil {
		return nil, err
	}
	cfg := c.baseCfg
	cfg.BaseURL = baseURL
	cfg.APIKey = tok
	cfg.SubscriptionDirect = true
	cfg.AllowedHosts = []string{c.ds.siwcAPIHost()}
	inner, err := llm.New(llm.WireOpenAIResponses, cfg)
	if err != nil {
		return nil, err
	}
	res, err := inner.Complete(ctx, req, onDelta)
	if err != nil && providersecret.KeyRefusal(err) != 0 {
		c.ds.markLLMOAuthRevoked(ctx, c.providerID, err.Error())
	}
	return res, err
}

func (ds *dataset) discoverAfterLLMOAuth(ctx context.Context, row *erow) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := ds.discoverLLMProviderModels(dctx, row); err != nil {
		ds.svc.log.Warn("substrate: post-oauth llm model discovery failed", "provider", row.ID, "error", err)
	}
}
