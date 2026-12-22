package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/providersecret"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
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
	LoginHint         string
	Nonce             string
	ExpectedSubject   string
	ExpectedWorkspace string
	Identity          oauthflow.SIWCIdentity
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

// agentHostID is the identifier this installation introduces itself by: one
// for every subscription of the repository, kept across accounts and
// sign-ins, and minted with the first. Another repository has its own, so
// the vendor cannot tell that two share a server.
func (ds *dataset) agentHostID(ctx context.Context) (string, error) {
	rows, err := ds.liveRowsOf(ctx, typeProvider)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		sess, _ := row.Props["oauthSession"].(map[string]any)
		if id, _ := sess["agentHostId"].(string); id != "" {
			return id, nil
		}
	}
	return newAgentHostID()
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
	if err := fl.SIWCCallback(); err != nil {
		return substrate.LLMProviderOAuthStart{}, fmt.Errorf("%w: %w", substrate.ErrValidation, err)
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
		hostID, err = ds.agentHostID(ctx)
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
	var hint string
	if clientID != "" {
		hint, _ = sess["email"].(string)
	}
	llmGrant := &pendingLLMOAuth{
		Meta:              meta,
		InitialClientID:   clientID,
		AgentHostID:       hostID,
		LoginHint:         hint,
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

// updateLLMSession writes what change makes of the row's session and the
// properties it answers, as the substrate. It reads the row in the write's
// own transaction, so an edit of the row meanwhile never costs a rotated
// refresh token, which the vendor will not send twice. grant is the sign-in
// the caller worked on: a session replaced or ended since takes nothing.
func (ds *dataset) updateLLMSession(ctx context.Context, id, grant string, change func(sess map[string]any) map[string]any) error {
	storeCtx, cancel := ds.oauthStoreContext(ctx)
	defer cancel()
	ref := eref{Kind: typeProvider, ID: id}
	return ds.inTx(storeCtx, actorOAuth, true, func(t *txn) error {
		row, err := t.loadRow(ref, false)
		if err != nil {
			return err
		}
		if row == nil || row.DeletedAt != nil {
			return fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
		}
		stored, _ := row.Props["oauthSession"].(map[string]any)
		if sessionGrant(stored) != grant {
			return errOAuthChanged
		}
		sess := maps.Clone(stored)
		if sess == nil {
			sess = map[string]any{}
		}
		props := change(sess)
		if props == nil {
			props = map[string]any{}
		}
		props["oauthSession"] = sess
		_, err = t.patch(ref, substrate.PatchInput{Properties: props})
		return err
	})
}

func sessionGrant(sess map[string]any) string {
	id, _ := sess["grantId"].(string)
	return id
}

func (t *txn) activateLLMOAuth(f *pendingOAuth, row *erow) (*erow, error) {
	tok := f.Token
	id := f.LLM.Identity
	meta := f.LLM.Meta
	sess := map[string]any{
		"grantId":         rand.Text(),
		"connectedBy":     vocabulary.ActorRef(actorID(t.ds.personActorFor(substrate.WithIdentity(t.ctx, f.Identity), substrate.ActorPerson))),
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

// ensureLLMProviderTokenFresh answers the row's access token and endpoint,
// refreshed where it is about to end or where the vendor just refused it:
// refused is that token, "" for none.
func (ds *dataset) ensureLLMProviderTokenFresh(ctx context.Context, id, refused string) (string, string, error) {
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
	// Held on every call, so somebody who joined the run since its start is
	// seen too.
	if err := ds.checkSubscriptionHolder(ctx, fresh); err != nil {
		return "", "", err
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
	needsRefresh := accessTok == "" || accessTok == refused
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
		ended := oauthflow.SIWCGrantRefused(err)
		if serr := ds.updateLLMSession(ctx, row.ID, sessionGrant(sess), func(next map[string]any) map[string]any {
			next["lastError"] = "OAuth refresh failed: " + clean
			if !ended {
				next["status"] = oauthSessionStatusError
				return nil
			}
			next["status"] = oauthSessionStatusRevoked
			return map[string]any{"oauthAccessToken": nil, "oauthRefreshToken": nil}
		}); serr != nil {
			ds.svc.log.Warn("substrate: a failed subscription refresh was not recorded", "provider", row.ID, "error", serr)
		}
		if ended {
			return "", &keyRefusedError{text: fmt.Sprintf("ChatGPT access for %q ended (%s). Sign in again on Providers.", row.ID, clean)}
		}
		return "", fmt.Errorf("llm/provider %q OAuth refresh failed: %s", row.ID, clean)
	}
	if err := ds.updateLLMSession(ctx, row.ID, sessionGrant(sess), func(next map[string]any) map[string]any {
		next["status"] = oauthSessionStatusConnected
		next["lastRefreshedAt"] = nowUTC().Format(time.RFC3339Nano)
		next["lastError"] = nil
		if !tok.Expiry.IsZero() {
			next["expiresAt"] = tok.Expiry.UTC().Format(time.RFC3339Nano)
		}
		return map[string]any{"oauthAccessToken": tok.AccessToken, "oauthRefreshToken": tok.RefreshToken}
	}); err != nil {
		return "", err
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

// markLLMOAuthRevoked ends the session the vendor refused used on. A token
// rotated since is another call's and stays.
func (ds *dataset) markLLMOAuthRevoked(ctx context.Context, id, used, errText string) {
	mu := ds.llmOAuthLock(id)
	mu.Lock()
	defer mu.Unlock()
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil || row == nil || row.DeletedAt != nil {
		return
	}
	if stored, err := ds.openSecretValue(ctx, propString(row, "oauthAccessToken")); err != nil || stored != used {
		return
	}
	sess, _ := row.Props["oauthSession"].(map[string]any)
	if err := ds.updateLLMSession(ctx, id, sessionGrant(sess), func(next map[string]any) map[string]any {
		next["status"] = oauthSessionStatusRevoked
		next["lastError"] = errText
		return map[string]any{"oauthAccessToken": nil}
	}); err != nil {
		ds.svc.log.Warn("substrate: a refused subscription was not recorded", "provider", id, "error", err)
	}
}

// withLLMSession runs call on a signed-in row's token. A token the vendor
// refuses before it processed anything is renewed and the call made once
// more; refused again, the session has ended.
func (ds *dataset) withLLMSession(ctx context.Context, id string, call func(token, baseURL string) error) error {
	tok, baseURL, err := ds.ensureLLMProviderTokenFresh(ctx, id, "")
	if err != nil {
		return err
	}
	err = call(tok, baseURL)
	if err == nil || providersecret.KeyRefusal(err) == 0 || !errors.Is(err, egress.ErrUnprocessed) {
		return err
	}
	next, baseURL, rerr := ds.ensureLLMProviderTokenFresh(ctx, id, tok)
	if rerr != nil {
		return rerr
	}
	if err = call(next, baseURL); providersecret.KeyRefusal(err) != 0 {
		ds.markLLMOAuthRevoked(ctx, id, next, err.Error())
	}
	return err
}

func (ds *dataset) discoverSubscriptionModels(ctx context.Context, id string) ([]llm.DiscoveredModel, error) {
	var out []llm.DiscoveredModel
	err := ds.withLLMSession(ctx, id, func(token, baseURL string) error {
		var err error
		out, err = llm.DiscoverOpenAIModels(ctx, llm.Config{
			BaseURL: baseURL, APIKey: token,
			SubscriptionDirect: true, AllowedHosts: []string{ds.siwcAPIHost()},
		})
		return err
	})
	return out, err
}

func (ds *dataset) noteDiscoveredModels(ctx context.Context, id string, at time.Time, models []string) {
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err == nil && row != nil {
		sess, _ := row.Props["oauthSession"].(map[string]any)
		err = ds.updateLLMSession(ctx, id, sessionGrant(sess), func(next map[string]any) map[string]any {
			next["discoveredAt"] = at.Format(time.RFC3339Nano)
			next["discoveredModels"] = stringsToAny(models)
			return nil
		})
	}
	if err != nil {
		ds.svc.log.Warn("substrate: a subscription's model list was not recorded", "provider", id, "error", err)
	}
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

// DiscoverLLMProviderModels reads which models a signed-in row's account may
// call and writes the llm/model records the row lacks.
func (ds *dataset) DiscoverLLMProviderModels(ctx context.Context, actor substrate.Actor, id string) (substrate.LLMProviderDiscoverModels, error) {
	none := substrate.LLMProviderDiscoverModels{}
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return none, fmt.Errorf("%w: an app's token cannot discover provider models", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(typeProvider)
	if err != nil {
		return none, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return none, err
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return none, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		return none, fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
	}
	if providerAuthType(row) != authTypeOAuth2 {
		return none, fmt.Errorf("%w: llm/provider row %q is on a key: only a row somebody signed in to lists its account's models", substrate.ErrValidation, id)
	}
	return ds.discoverLLMProviderModels(ctx, row)
}

func (ds *dataset) discoverLLMProviderModels(ctx context.Context, row *erow) (substrate.LLMProviderDiscoverModels, error) {
	now := nowUTC()
	discovered, err := ds.discoverSubscriptionModels(ctx, row.ID)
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
		out.Models = append(out.Models, substrate.LLMProviderDiscoveredModel{
			ID: m.ID, DisplayName: m.DisplayName, ContextWindow: m.ContextWindow,
			RecordID: ds.upsertDiscoveredModel(ctx, row.ID, m),
		})
	}
	ds.noteDiscoveredModels(ctx, row.ID, now, ids)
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

// oauthLLMClient makes every call of a signed-in row: on the session's
// current token, to OpenAI's API host alone, for the person who signed in.
type oauthLLMClient struct {
	ds         *dataset
	providerID string
	baseCfg    llm.Config
}

func (c *oauthLLMClient) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	var res *llm.Result
	err := c.ds.withLLMSession(ctx, c.providerID, func(token, baseURL string) error {
		cfg := c.baseCfg
		cfg.BaseURL, cfg.APIKey = baseURL, token
		cfg.SubscriptionDirect, cfg.AllowedHosts = true, []string{c.ds.siwcAPIHost()}
		inner, err := llm.New(llm.WireOpenAIResponses, cfg)
		if err != nil {
			return err
		}
		res, err = inner.Complete(ctx, req, onDelta)
		return err
	})
	return res, err
}

func (ds *dataset) discoverAfterLLMOAuth(ctx context.Context, row *erow) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := ds.discoverLLMProviderModels(dctx, row); err != nil {
		ds.svc.log.Warn("substrate: post-oauth llm model discovery failed", "provider", row.ID, "error", err)
	}
}
