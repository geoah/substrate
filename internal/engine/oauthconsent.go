package engine

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Each step gets a fresh handle. Only the callback's handle goes to the
// provider. The verifier and later the unconfirmed grant live exclusively
// in oauth_flows, outside the credential store, changelog and sync paths.
type pendingOAuth struct {
	Account                           eref
	Identity, Initiator, BrowserToken string
	Authority, Target                 string
	Expires                           time.Time
	Verifier                          string
	MCP                               *pendingMCP
	LLM                               *pendingLLMOAuth
	Token                             *oauth2.Token
	Email                             string
	Scopes                            []string
}

// Remote discovery and registration are results of this particular start.
// Never rediscover a token endpoint from a callback or repoint a live grant
// at a new registration while awaiting approval.
type pendingMCP struct {
	Endpoints        oauthEndpoints
	Session          map[string]any
	RegisteredSecret string
}

type oauthTarget struct {
	row      *erow
	ep       oauthEndpoints
	meta     *vocabulary.BundleOAuth2
	client   oauthClient
	provider string
}

var (
	errOAuthFlow    = fmt.Errorf("%w: unknown, expired or already-used consent", substrate.ErrAuth)
	errOAuthChanged = fmt.Errorf("%w: the connection changed during consent, start again", substrate.ErrConflict)
)

// The per-repository write lock serializes this check and activation with
// revocation, role edits, bundle changes and account writes. Read the same
// identity membership, expiry and grant as authentication, without its cache.
func (t *txn) checkOAuthSession(f *pendingOAuth, id string) error {
	if id == "" || f.Identity == "" {
		return errOAuthFlow
	}
	token, err := t.loadRow(eref{Kind: kindToken, ID: id}, false)
	if err != nil {
		return err
	}
	if token == nil || token.DeletedAt != nil {
		return errOAuthFlow
	}
	repo, info, err := t.ds.svc.tokenByHash(t.ctx, propString(token, "hash"))
	if err != nil {
		return err
	}
	if repo.ID != t.ds.info.ID || repo.Authority != f.Authority || info.ID != id || info.Identity != f.Identity || info.Scopes != nil || info.Retired {
		return errOAuthFlow
	}
	return nil
}

// The snapshot includes the row's generation as well as its version: deleting
// and recreating the same path with identical settings is still a new account.
func (t *txn) oauthTarget(f *pendingOAuth) (oauthTarget, error) {
	var target oauthTarget
	if err := t.lockRegistryDepShared(); err != nil {
		return target, err
	}
	if err := t.lockRecord(f.Account); err != nil {
		return target, err
	}
	row, err := t.loadRow(f.Account, true)
	if err != nil {
		return target, err
	}
	if row == nil || row.DeletedAt != nil || f.Authority != t.ds.Repository().Authority {
		return target, errOAuthChanged
	}
	ty, err := t.resolveType(row.Kind)
	if err != nil {
		return target, err
	}
	target.row = row
	var input *erow
	if f.MCP != nil {
		if row.Kind != vocabulary.KindLLMMCPServer || mcpAuthType(row) != "oauth2" {
			return target, errOAuthChanged
		}
		target.ep = f.MCP.Endpoints
	} else if f.LLM != nil {
		if row.Kind != typeProvider || providerAuthType(row) != authTypeOAuth2 || propString(row, "wire") != string(llm.WireOpenAIResponses) {
			return target, errOAuthChanged
		}
		target.ep = oauthEndpoints{
			AuthURL:       f.LLM.Meta.AuthorizeURL,
			TokenURL:      f.LLM.Meta.TokenURL,
			RevocationURL: f.LLM.Meta.RevocationURL,
			ClientID:      f.LLM.InitialClientID,
			Scopes:        oauthflow.SIWCScopes,
		}
	} else {
		if !ty.Implements(vocabulary.TraitAccountConfigCore) {
			return target, fmt.Errorf("%w: %s is not an account record", substrate.ErrValidation, row.Kind)
		}
		b, ok := t.declarations().BundleOf(ty.Package)
		if !ok {
			return target, fmt.Errorf("%w: %s belongs to no bundle", substrate.ErrValidation, row.Kind)
		}
		st, err := t.bundleStateTx(b.Package)
		if err != nil {
			return target, err
		}
		if st.blocked() {
			return target, fmt.Errorf("%w: enable the bundle before connecting accounts", substrate.ErrGuard)
		}
		meta, err := bundleOAuthMeta(b)
		if err != nil {
			return target, err
		}
		ri, err := t.ds.resolveBundleInputOn(t.ctx, t.tx, b, meta.ClientInput)
		if err != nil {
			return target, err
		}
		client, err := t.ds.oauthClientFrom(t.ctx, t.tx, b, ri)
		if err != nil {
			return target, err
		}
		target.meta, target.client, input = meta, client, ri.Row
		target.ep = oauthEndpointsFor(meta, client.ID, client.Secret, oauthScopesForAccount(meta, row))
	}
	if err := t.checkOAuthSession(f, f.Initiator); err != nil {
		return target, err
	}
	if f.BrowserToken != "" && f.BrowserToken != f.Initiator {
		if err := t.checkOAuthSession(f, f.BrowserToken); err != nil {
			return target, err
		}
	}
	person := t.ds.personActorFor(substrate.WithIdentity(t.ctx, f.Identity), substrate.ActorPerson)
	roles, err := t.rolesOf(person)
	if err != nil {
		return target, err
	}
	if !roles.Admin() || !roles.Reaches(scope.Write, reachKindIn(t.declarations(), ty)) {
		return target, substrate.ErrForbidden
	}
	provider, err := url.Parse(target.ep.AuthURL)
	if err != nil || provider.Host == "" || provider.User != nil {
		return target, substrate.ErrValidation
	}
	target.provider = provider.Host
	var llmDigest any
	if f.LLM != nil {
		// Only hash fields fixed at start; ReviewOAuth populates IssuedClientID and Identity.
		llmDigest = []any{f.LLM.Meta, f.LLM.InitialClientID, f.LLM.AgentHostID, f.LLM.Nonce, f.LLM.ExpectedSubject, f.LLM.ExpectedWorkspace}
	}
	raw, err := json.Marshal([]any{row.CreatedAt, row.Version, row.Props, input, target.meta, target.ep, target.client.Operator, llmDigest, t.ds.svc.oauth.CallbackURL})
	if err != nil {
		return target, err
	}
	digest := hashToken(string(raw))
	if f.Target != "" && f.Target != digest {
		return target, errOAuthChanged
	}
	f.Target = digest
	if !nowUTC().Before(f.Expires) {
		return target, errOAuthFlow
	}
	return target, nil
}

// All phases use the same checks. In the final phase the check and the
// credential write share a transaction. Serialize MCP activation with refresh.
func (ds *dataset) checkedOAuthTarget(ctx context.Context, f *pendingOAuth, activate bool) (oauthTarget, error) {
	if activate && f.MCP != nil {
		mu := ds.mcpOAuthLock(f.Account.ID)
		mu.Lock()
		defer mu.Unlock()
	}
	if activate && f.LLM != nil {
		mu := ds.llmOAuthLock(f.Account.ID)
		mu.Lock()
		defer mu.Unlock()
	}
	var target oauthTarget
	err := ds.inTx(ctx, actorOAuth, true, func(t *txn) error {
		var err error
		target, err = t.oauthTarget(f)
		if err != nil || !activate {
			return err
		}
		if f.MCP != nil {
			target.row, err = t.activateMCPOAuth(f, target.row)
			if err == nil && (target.row == nil || target.row.DeletedAt != nil) {
				return errOAuthChanged
			}
			return err
		}
		if f.LLM != nil {
			target.row, err = t.activateLLMOAuth(f, target.row)
			if err == nil && (target.row == nil || target.row.DeletedAt != nil) {
				return errOAuthChanged
			}
			return err
		}
		return t.activateOAuth(f, target)
	})
	return target, err
}

func (ds *dataset) beginOAuth(ctx context.Context, account eref, mcp *pendingMCP, discoveredFor *erow) (string, error) {
	browser := substrate.OAuthBrowserFrom(ctx)
	f := &pendingOAuth{
		Account: account, Identity: substrate.IdentityFrom(ctx), Initiator: substrate.PrincipalFrom(ctx),
		Authority: ds.Repository().Authority, Expires: nowUTC().Add(oauthflow.StateTTL), MCP: mcp,
	}
	target, err := ds.checkedOAuthTarget(ctx, f, false)
	if err != nil {
		return "", err
	}
	if discoveredFor != nil && (target.row.Version != discoveredFor.Version || !target.row.CreatedAt.Equal(discoveredFor.CreatedAt)) {
		return "", errOAuthChanged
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

func (ds *dataset) authorizeOAuth(ctx context.Context, f *pendingOAuth, target oauthTarget) (string, error) {
	proof := substrate.OAuthBrowserFrom(ctx).Proof
	if proof == "" || substrate.PrincipalFrom(ctx) == "" {
		return "", errOAuthFlow
	}
	f.BrowserToken = substrate.PrincipalFrom(ctx)
	f.Verifier = oauthflow.NewVerifier()
	st := oauthflow.State{Repository: ds.info.ID, Record: vocabulary.RecordPath(f.Account.Kind, f.Account.ID), Nonce: rand.Text()}
	var link string
	var err error
	if f.LLM != nil {
		st.Kind = "llm"
		link, err = ds.svc.oauth.SIWCAuthCodeURL(f.LLM.Meta, st, oauthflow.SIWCAuthOptions{
			ClientID:    f.LLM.InitialClientID,
			Verifier:    f.Verifier,
			Nonce:       f.LLM.Nonce,
			AgentHostID: f.LLM.AgentHostID,
			LoginHint:   f.LLM.LoginHint,
			Scopes:      oauthflow.SIWCScopes,
		})
	} else {
		if f.MCP != nil {
			st.Kind = "mcp"
		}
		link, err = ds.svc.oauth.AuthCodeURL(target.ep, st, f.Verifier)
	}
	if err != nil {
		return "", err
	}
	return link, ds.putOAuthFlow(ctx, st.Nonce, proof, f)
}

// Domain separation also invalidates pre-upgrade flows in both directions.
// The browser proof is never carried in a URL, even in signed state.
func oauthFlowKey(id, proof string) string {
	return hashToken("consent\x00" + id + "\x00" + proof)
}

func (ds *dataset) putOAuthFlow(ctx context.Context, id, proof string, f *pendingOAuth) error {
	key := oauthFlowKey(id, proof)
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	sealed, err := ds.sealPayload(raw, sealedAAD("oauth:"+key, f.Account.Kind, f.Account.ID))
	if err != nil {
		return err
	}
	_, err = ds.db.ExecContext(ctx, `
		INSERT INTO oauth_flows (nonce_hash, record_kind, record_id, verifier, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, key, f.Account.Kind, f.Account.ID, sealed, f.Expires)
	return err
}

func (ds *dataset) oauthFlow(ctx context.Context, id, proof string, consume bool) (*pendingOAuth, error) {
	key := oauthFlowKey(id, proof)
	query := `SELECT record_kind, record_id, verifier FROM oauth_flows WHERE nonce_hash = $1 AND expires_at > now()`
	if consume {
		query = `DELETE FROM oauth_flows WHERE nonce_hash = $1 AND expires_at > now() RETURNING record_kind, record_id, verifier`
	}
	var ref eref
	var sealed []byte
	err := ds.db.QueryRowContext(ctx, query, key).Scan(&ref.Kind, &ref.ID, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errOAuthFlow
	}
	if err != nil {
		return nil, err
	}
	raw, err := ds.openPayload(sealed, sealedAAD("oauth:"+key, ref.Kind, ref.ID))
	var f pendingOAuth
	if err != nil || json.Unmarshal(raw, &f) != nil || f.Account != ref || f.Target == "" || !nowUTC().Before(f.Expires) {
		return nil, errOAuthFlow
	}
	return &f, nil
}

// ReviewOAuth spends the nonce before any provider call, including one that
// fails. No network call holds a repository write lock.
func (s *service) ReviewOAuth(ctx context.Context, state, code string) (string, error) {
	proof := substrate.OAuthBrowserFrom(ctx).Proof
	if s.oauth == nil || proof == "" || code == "" {
		return "", errOAuthFlow
	}
	st, err := s.oauth.VerifyState(state)
	if err != nil || st.Nonce == "" {
		return "", errOAuthFlow
	}
	d, err := s.Dataset(ctx, st.Repository)
	if err != nil {
		return "", errOAuthFlow
	}
	ds := d.(*dataset)
	f, err := ds.oauthFlow(ctx, st.Nonce, proof, true)
	if err != nil {
		return "", err
	}
	if f.Verifier == "" || f.BrowserToken == "" || f.Token != nil ||
		vocabulary.RecordPath(f.Account.Kind, f.Account.ID) != st.Record ||
		(st.Kind == "mcp") != (f.MCP != nil) ||
		(st.Kind == "llm") != (f.LLM != nil) {
		return "", errOAuthFlow
	}
	target, err := ds.checkedOAuthTarget(ctx, f, false)
	if err != nil {
		return "", err
	}
	if f.LLM != nil {
		clientID := f.LLM.InitialClientID
		if issued := substrate.OAuthBrowserFrom(ctx).IssuedClientID; clientID == "" {
			clientID = issued
		} else if issued != "" && issued != clientID {
			return "", fmt.Errorf("%w: ChatGPT answered for another registration", substrate.ErrConflict)
		}
		tokResp, err := s.oauth.ExchangeSIWC(ctx, f.LLM.Meta, clientID, code, f.Verifier)
		if err != nil {
			s.log.Warn("substrate: SIWC code exchange failed", "record", st.Record, "error", err)
			return "", fmt.Errorf("%w: the ChatGPT code exchange failed", substrate.ErrValidation)
		}
		id, err := s.oauth.VerifySIWCIDToken(ctx, f.LLM.Meta.JWKSURL, f.LLM.Meta.Issuer, clientID, f.LLM.Nonce, tokResp.IDToken)
		if err != nil {
			s.log.Warn("substrate: SIWC id_token verification failed", "record", st.Record, "error", err)
			return "", fmt.Errorf("%w: the ChatGPT identity token could not be verified", substrate.ErrValidation)
		}
		if f.LLM.ExpectedSubject != "" && id.Subject != f.LLM.ExpectedSubject {
			return "", fmt.Errorf("%w: reconnected ChatGPT account does not match the bound user", substrate.ErrConflict)
		}
		if f.LLM.ExpectedWorkspace != "" && id.WorkspaceID != f.LLM.ExpectedWorkspace {
			return "", fmt.Errorf("%w: reconnected ChatGPT workspace does not match the bound workspace", substrate.ErrConflict)
		}
		f.LLM.IssuedClientID, f.LLM.Identity = clientID, id
		f.Token, f.Verifier, f.Scopes, f.Email = tokResp.Token, "", tokResp.Scopes, id.Email
	} else {
		tok, err := s.oauth.Exchange(ctx, target.ep, code, f.Verifier)
		if err != nil {
			return "", fmt.Errorf("%w: the provider code exchange failed", substrate.ErrValidation)
		}
		f.Token, f.Verifier, f.Scopes = tok, "", target.ep.Scopes
		if granted, ok := tok.Extra("scope").(string); ok {
			f.Scopes = strings.Fields(granted)
		}
		if meta := target.meta; meta != nil && meta.EmailEndpoint != "" && meta.EmailProperty != "" {
			f.Email, err = s.oauth.AccountEmail(ctx, meta.EmailEndpoint, tok.AccessToken)
			if err != nil {
				s.log.Warn("substrate: oauth could not derive account email", "record", st.Record, "error", err)
			}
		}
	}
	id := "review-" + rand.Text()
	return id, ds.putOAuthFlow(ctx, id, proof, f)
}

func (ds *dataset) OAuthConsent(ctx context.Context, id, action string) (substrate.OAuthConsent, error) {
	var out substrate.OAuthConsent
	browser := substrate.OAuthBrowserFrom(ctx)
	pair := strings.HasPrefix(id, "pair-")
	proof := browser.Proof
	next := "confirm"
	if pair {
		next = "pair"
		proof = ""
	} else if !strings.HasPrefix(id, "review-") || proof == "" {
		return out, substrate.ErrForbidden
	}
	if _, scoped := substrate.ScopesFrom(ctx); scoped || substrate.PrincipalFrom(ctx) == "" {
		return out, substrate.ErrForbidden
	}
	if ds.svc.oauth == nil || (action != "review" && action != "cancel" && action != next) {
		return out, substrate.ErrValidation
	}
	f, err := ds.oauthFlow(ctx, id, proof, false)
	if err != nil || f.Identity != substrate.IdentityFrom(ctx) || f.Identity == "" ||
		(!pair && (f.BrowserToken != substrate.PrincipalFrom(ctx) || f.Token == nil)) {
		return out, substrate.ErrForbidden
	}
	if action != "review" {
		// A refused activation is spent too. A second submit cannot race it.
		if _, err := ds.oauthFlow(ctx, id, proof, true); err != nil {
			return out, substrate.ErrForbidden
		}
	}
	if action == "cancel" {
		return out, nil
	}
	if pair {
		f.BrowserToken = substrate.PrincipalFrom(ctx)
	}
	activate := action == "confirm"
	target, err := ds.checkedOAuthTarget(ctx, f, activate)
	if err != nil {
		return out, err
	}
	out = substrate.OAuthConsent{
		Repository: f.Authority, Record: vocabulary.RecordPath(f.Account.Kind, f.Account.ID),
		Provider: target.provider, Pair: pair, Scopes: f.Scopes, Email: f.Email,
	}
	if f.MCP != nil {
		out.Destination = f.MCP.destination(target.row)
		if activate {
			ds.discoverAfterOAuth(ctx, target.row)
		}
	}
	if f.LLM != nil {
		out.Workspace = f.LLM.Identity.WorkspaceName
		if out.Workspace == "" {
			out.Workspace = f.LLM.Identity.WorkspaceID
		}
		out.PlanType = f.LLM.Identity.PlanType
		out.Destination = f.LLM.Meta.Resource
		if activate {
			ds.discoverAfterLLMOAuth(substrate.WithOnBehalfOf(substrate.WithIdentity(ctx, f.Identity), substrate.ActorPerson), target.row)
		}
	}
	if pair {
		out.Scopes = target.ep.Scopes
		if action == "pair" {
			out.URL, err = ds.authorizeOAuth(ctx, f, target)
		}
	}
	return out, err
}
