package oauthflow

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

const (
	SIWCIssuer               = "https://auth.openai.com"
	SIWCDefaultAuthorizeURL  = "https://auth.openai.com/api/accounts/authorize"
	SIWCDefaultTokenURL      = "https://auth.openai.com/api/accounts/oauth/token"
	SIWCDefaultRevocationURL = "https://auth.openai.com/api/accounts/oauth/revoke"
	SIWCDefaultJWKSURL       = "https://auth.openai.com/.well-known/jwks.json"
	SIWCDefaultResource      = "https://api.openai.com/v1"
	SIWCAllowedAPIHost       = "api.openai.com"
	SIWCAllowedAuthHost      = "auth.openai.com"
	SIWCDynamicClientID      = "dynamic_agent_client"
	SIWCScopeDirect          = "chatgpt.tokens.use.direct"
)

const siwcClockSkew = 60 * time.Second

// SIWCScopes are the scopes requested during Sign in with ChatGPT authorization.
var SIWCScopes = []string{
	"openid",
	"profile",
	"email",
	"offline_access",
	"resource.invoke",
	SIWCScopeDirect,
}

// siwcAgentName is how a first registration introduces itself on OpenAI's
// consent page.
const siwcAgentName = "Substrate"

// SIWCConfig defines the issuer, resource, and host allowlists for Sign in with
// ChatGPT. Production uses DefaultSIWCConfig(); tests inject a loopback fake.
type SIWCConfig struct {
	Issuer               string
	DefaultAuthorizeURL  string
	DefaultTokenURL      string
	DefaultRevocationURL string
	DefaultJWKSURL       string
	Resource             string
	AllowedAuthHost      string
	AllowedAPIHost       string
	// AllowHTTP allows plain http:// URLs when testing against httptest.Server.
	AllowHTTP bool
}

// DefaultSIWCConfig returns the strict official OpenAI SIWC configuration.
func DefaultSIWCConfig() SIWCConfig {
	return SIWCConfig{
		Issuer:               SIWCIssuer,
		DefaultAuthorizeURL:  SIWCDefaultAuthorizeURL,
		DefaultTokenURL:      SIWCDefaultTokenURL,
		DefaultRevocationURL: SIWCDefaultRevocationURL,
		DefaultJWKSURL:       SIWCDefaultJWKSURL,
		Resource:             SIWCDefaultResource,
		AllowedAuthHost:      SIWCAllowedAuthHost,
		AllowedAPIHost:       SIWCAllowedAPIHost,
	}
}

// SIWCMetadata holds the validated OIDC endpoints for one SIWC session.
type SIWCMetadata struct {
	Issuer        string `json:"issuer"`
	AuthorizeURL  string `json:"authorization_endpoint"`
	TokenURL      string `json:"token_endpoint"`
	RevocationURL string `json:"revocation_endpoint"`
	JWKSURL       string `json:"jwks_uri"`
	Resource      string `json:"-"`
}

// SIWCAuthOptions are the per-attempt parameters for SIWCAuthCodeURL.
type SIWCAuthOptions struct {
	ClientID    string
	Verifier    string
	Nonce       string
	AgentHostID string
	LoginHint   string
	Scopes      []string
}

// SIWCTokenResponse holds the exchanged tokens.
type SIWCTokenResponse struct {
	Token   *oauth2.Token
	IDToken string
	Scopes  []string
}

// SIWCIdentity holds verified claims extracted from an OpenAI SIWC ID token.
type SIWCIdentity struct {
	Subject       string
	Email         string
	Name          string
	WorkspaceID   string
	WorkspaceName string
	PlanType      string
}

func (c *Client) siwcConfig() SIWCConfig {
	if c != nil && c.SIWC != nil {
		return *c.SIWC
	}
	return DefaultSIWCConfig()
}

// SIWCAPIHost returns the single permitted API hostname for SIWC requests.
func (c *Client) SIWCAPIHost() string {
	return c.siwcConfig().AllowedAPIHost
}

// SIWCResource returns the protected API resource base URL for SIWC requests.
func (c *Client) SIWCResource() string {
	return c.siwcConfig().Resource
}

// SIWCAllowHTTP reports whether tests allowed plain http:// SIWC URLs.
func (c *Client) SIWCAllowHTTP() bool {
	return c.siwcConfig().AllowHTTP
}

func validateSIWCHost(rawURL, expectedHost string, allowHTTP bool) error {
	if rawURL == "" {
		return errors.New("oauthflow: missing SIWC endpoint URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("oauthflow: invalid SIWC endpoint URL %q", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(allowHTTP && scheme == "http") {
		return fmt.Errorf("oauthflow: SIWC endpoint must use https")
	}
	if !strings.EqualFold(u.Hostname(), expectedHost) {
		return fmt.Errorf("oauthflow: SIWC endpoint host %q is not %q", u.Hostname(), expectedHost)
	}
	return nil
}

// DiscoverSIWC fetches and validates {issuer}/.well-known/openid-configuration,
// falling back to default official endpoints if discovery omits optional URLs
// or fails to serve the well-known document.
func (c *Client) DiscoverSIWC(ctx context.Context) (SIWCMetadata, error) {
	cfg := c.siwcConfig()
	if err := validateSIWCHost(cfg.Issuer, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
		return SIWCMetadata{}, err
	}
	meta := SIWCMetadata{
		Issuer:        cfg.Issuer,
		AuthorizeURL:  cfg.DefaultAuthorizeURL,
		TokenURL:      cfg.DefaultTokenURL,
		RevocationURL: cfg.DefaultRevocationURL,
		JWKSURL:       cfg.DefaultJWKSURL,
		Resource:      cfg.Resource,
	}
	discURL := strings.TrimRight(cfg.Issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discURL, nil)
	if err == nil {
		req.Header.Set("Accept", "application/json")
		resp, derr := c.httpClient().Do(req)
		if derr == nil {
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				var doc SIWCMetadata
				raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxMCPDiscoveryBytes+1))
				if rerr == nil && len(raw) <= maxMCPDiscoveryBytes && json.Unmarshal(raw, &doc) == nil {
					if doc.Issuer != "" && strings.TrimRight(doc.Issuer, "/") != strings.TrimRight(cfg.Issuer, "/") {
						return SIWCMetadata{}, errors.New("oauthflow: SIWC issuer mismatch in discovery document")
					}
					if doc.AuthorizeURL != "" {
						meta.AuthorizeURL = doc.AuthorizeURL
					}
					if doc.TokenURL != "" {
						meta.TokenURL = doc.TokenURL
					}
					if doc.RevocationURL != "" {
						meta.RevocationURL = doc.RevocationURL
					}
					if doc.JWKSURL != "" {
						meta.JWKSURL = doc.JWKSURL
					}
				}
			}
		}
	}
	for _, endpoint := range []string{meta.AuthorizeURL, meta.TokenURL, meta.JWKSURL} {
		if err := validateSIWCHost(endpoint, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
			return SIWCMetadata{}, err
		}
	}
	if meta.RevocationURL != "" {
		if err := validateSIWCHost(meta.RevocationURL, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
			return SIWCMetadata{}, err
		}
	}
	return meta, nil
}

// SIWCAuthCodeURL builds the PKCE + nonce authorization URL for Sign in with ChatGPT.
func (c *Client) SIWCAuthCodeURL(meta SIWCMetadata, st State, opts SIWCAuthOptions) (string, error) {
	if err := c.SIWCCallback(); err != nil {
		return "", err
	}
	cfg := c.siwcConfig()
	if err := validateSIWCHost(meta.AuthorizeURL, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
		return "", err
	}
	if opts.Verifier == "" || opts.Nonce == "" || opts.AgentHostID == "" {
		return "", errors.New("oauthflow: SIWC requires verifier, nonce, and ext_agent_host_id")
	}
	st.Exp = c.now().Add(StateTTL).Unix()
	signed, err := c.signState(st)
	if err != nil {
		return "", err
	}
	clientID := opts.ClientID
	if clientID == "" {
		clientID = SIWCDynamicClientID
	}
	scopes := opts.Scopes
	if len(scopes) == 0 {
		scopes = SIWCScopes
	}
	resource := meta.Resource
	if resource == "" {
		resource = cfg.Resource
	}
	sum := sha256.Sum256([]byte(opts.Verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	u, err := url.Parse(meta.AuthorizeURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", c.CallbackURL)
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("state", signed)
	q.Set("nonce", opts.Nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("resource", resource)
	q.Set("ext_agent_host_id", opts.AgentHostID)
	if clientID == SIWCDynamicClientID {
		q.Set("agent_name_hint", siwcAgentName)
	}
	if opts.LoginHint != "" {
		q.Set("login_hint", opts.LoginHint)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// SIWCCallback refuses a server ChatGPT would not send a browser back to. A
// client that registers itself, as this one does, may name only an HTTP
// callback on 127.0.0.1, so the sign-in works on the machine the server runs
// on and nowhere else.
func (c *Client) SIWCCallback() error {
	u, err := url.Parse(c.CallbackURL)
	if err != nil || c.CallbackURL == "" || !strings.EqualFold(u.Scheme, "http") || u.Hostname() != "127.0.0.1" {
		return errors.New("oauthflow: Sign in with ChatGPT needs a server on this machine, whose SUBSTRATE_OAUTH_CALLBACK_URL starts with http://127.0.0.1")
	}
	return nil
}

// ExchangeSIWC trades the authorization code with PKCE verifier and verifies
// the direct plan-usage scope (chatgpt.tokens.use.direct) was granted.
// clientID is the issued client: a first registration's comes back on the
// callback, never dynamic_agent_client.
func (c *Client) ExchangeSIWC(ctx context.Context, meta SIWCMetadata, clientID, code, verifier string) (*SIWCTokenResponse, error) {
	cfg := c.siwcConfig()
	if err := validateSIWCHost(meta.TokenURL, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
		return nil, err
	}
	if code == "" || verifier == "" || clientID == "" || clientID == SIWCDynamicClientID {
		return nil, errors.New("oauthflow: SIWC exchange needs a code, a verifier and the issued client_id")
	}
	resource := meta.Resource
	if resource == "" {
		resource = cfg.Resource
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {c.CallbackURL},
		"client_id":     {clientID},
		"code_verifier": {verifier},
		"resource":      {resource},
	}
	payload, err := c.postSIWCForm(ctx, meta.TokenURL, form, "exchange")
	if err != nil {
		return nil, err
	}
	var doc struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
		IDToken      string `json:"id_token"`
	}
	if err := json.Unmarshal(payload, &doc); err != nil || doc.AccessToken == "" {
		return nil, errors.New("oauthflow: SIWC exchange returned an invalid token payload")
	}
	scopes := strings.Fields(doc.Scope)
	if !slices.Contains(scopes, SIWCScopeDirect) {
		return nil, fmt.Errorf("oauthflow: SIWC grant is missing required scope %s", SIWCScopeDirect)
	}
	tok := &oauth2.Token{
		AccessToken:  doc.AccessToken,
		RefreshToken: doc.RefreshToken,
		TokenType:    doc.TokenType,
	}
	if doc.ExpiresIn > 0 {
		tok.Expiry = c.now().Add(time.Duration(doc.ExpiresIn) * time.Second)
	}
	return &SIWCTokenResponse{
		Token:   tok,
		IDToken: doc.IDToken,
		Scopes:  scopes,
	}, nil
}

// RefreshSIWC trades a refresh token using the issued client_id (never
// dynamic_agent_client) and omits scope so the existing grant is preserved.
func (c *Client) RefreshSIWC(ctx context.Context, meta SIWCMetadata, issuedClientID, refreshToken string) (*oauth2.Token, error) {
	cfg := c.siwcConfig()
	if err := validateSIWCHost(meta.TokenURL, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
		return nil, err
	}
	if issuedClientID == "" || issuedClientID == SIWCDynamicClientID {
		return nil, errors.New("oauthflow: SIWC refresh requires an issued client_id")
	}
	if refreshToken == "" {
		return nil, errors.New("oauthflow: no refresh token")
	}
	resource := meta.Resource
	if resource == "" {
		resource = cfg.Resource
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {issuedClientID},
		"resource":      {resource},
	}
	payload, err := c.postSIWCForm(ctx, meta.TokenURL, form, "refresh")
	if err != nil {
		return nil, err
	}
	var doc struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(payload, &doc); err != nil || doc.AccessToken == "" {
		return nil, errors.New("oauthflow: SIWC refresh returned an invalid token payload")
	}
	nextRefresh := doc.RefreshToken
	if nextRefresh == "" {
		nextRefresh = refreshToken
	}
	tok := &oauth2.Token{
		AccessToken:  doc.AccessToken,
		RefreshToken: nextRefresh,
		TokenType:    doc.TokenType,
	}
	if doc.ExpiresIn > 0 {
		tok.Expiry = c.now().Add(time.Duration(doc.ExpiresIn) * time.Second)
	}
	return tok, nil
}

// SIWCGrantRefused reports whether err is OpenAI saying the grant itself is
// spent, so only a new sign-in replaces it. Every other failure may pass.
func SIWCGrantRefused(err error) bool {
	var te *TokenError
	if !errors.As(err, &te) {
		return false
	}
	switch te.Code {
	case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired",
		"refresh_token_invalidated", "refresh_token_reused":
		return true
	}
	return false
}

// RevokeSIWC posts the refresh token (or access token fallback) with client_id
// to the SIWC revocation endpoint, retrying up to twice on transport/5xx errors.
func (c *Client) RevokeSIWC(ctx context.Context, revocationURL, clientID string, tok *oauth2.Token) error {
	if revocationURL == "" || tok == nil {
		return nil
	}
	cfg := c.siwcConfig()
	if err := validateSIWCHost(revocationURL, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
		return err
	}
	tokenVal := tok.RefreshToken
	hint := "refresh_token"
	if tokenVal == "" {
		tokenVal = tok.AccessToken
		hint = "access_token"
	}
	if tokenVal == "" {
		return nil
	}
	form := url.Values{
		"token":           {tokenVal},
		"token_type_hint": {hint},
	}
	if clientID != "" && clientID != SIWCDynamicClientID {
		form.Set("client_id", clientID)
	}
	encoded := form.Encode()
	var lastErr error
	for attempt := range 3 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, revocationURL, strings.NewReader(encoded))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := c.httpClient().Do(req)
		if err != nil {
			lastErr = err
		} else {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
			lastErr = fmt.Errorf("oauthflow: revoke: provider answered %d", resp.StatusCode)
			if resp.StatusCode < 500 {
				return lastErr
			}
		}
		if attempt < 2 {
			wait := time.NewTimer(time.Duration(attempt+1) * 150 * time.Millisecond)
			select {
			case <-ctx.Done():
				wait.Stop()
				return ctx.Err()
			case <-wait.C:
			}
		}
	}
	return lastErr
}

func (c *Client) postSIWCForm(ctx context.Context, endpoint string, form url.Values, op string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("oauthflow: %s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("oauthflow: %s: read response: %w", op, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var errDoc struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &errDoc)
		return nil, fmt.Errorf("oauthflow: %s: %w", op, &TokenError{
			Status: resp.StatusCode,
			Code:   sanitizeErrorCode(errDoc.Error),
		})
	}
	return body, nil
}

// VerifySIWCIDToken validates an OpenAI SIWC ID token signature against the
// provider JWKS (RS256/ES256) and checks issuer, audience/azp, expiry, iat, and
// nonce before returning extracted identity and workspace claims.
func (c *Client) VerifySIWCIDToken(ctx context.Context, jwksURL, expectedIssuer, expectedClientID, expectedNonce, rawIDToken string) (SIWCIdentity, error) {
	cfg := c.siwcConfig()
	if err := validateSIWCHost(jwksURL, cfg.AllowedAuthHost, cfg.AllowHTTP); err != nil {
		return SIWCIdentity{}, err
	}
	parts := strings.Split(rawIDToken, ".")
	if len(parts) != 3 {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token is malformed")
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token header decode failed")
	}
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token payload decode failed")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token signature decode failed")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerRaw, &hdr); err != nil || (hdr.Alg != "RS256" && hdr.Alg != "ES256") {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token uses an unsupported signing algorithm")
	}
	pub, err := c.fetchSIWCJWKSKey(ctx, jwksURL, hdr.Kid, hdr.Alg)
	if err != nil {
		return SIWCIdentity{}, err
	}
	signedInput := []byte(parts[0] + "." + parts[1])
	digest := sha256.Sum256(signedInput)
	switch hdr.Alg {
	case "RS256":
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return SIWCIdentity{}, errors.New("oauthflow: SIWC JWKS key type mismatch for RS256")
		}
		if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, digest[:], sig); err != nil {
			return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token signature verification failed")
		}
	case "ES256":
		ecPub, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return SIWCIdentity{}, errors.New("oauthflow: SIWC JWKS key type mismatch for ES256")
		}
		if len(sig) != 64 {
			return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token ES256 signature length invalid")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(ecPub, digest[:], r, s) {
			return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token signature verification failed")
		}
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token claims decode failed")
	}
	iss, _ := claims["iss"].(string)
	if expectedIssuer == "" {
		expectedIssuer = cfg.Issuer
	}
	if strings.TrimRight(iss, "/") != strings.TrimRight(expectedIssuer, "/") {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token issuer mismatch")
	}
	now := c.now()
	exp, ok := claimUnix(claims["exp"])
	if !ok || now.After(time.Unix(exp, 0).Add(siwcClockSkew)) {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token expired")
	}
	if iat, ok := claimUnix(claims["iat"]); ok && now.Add(siwcClockSkew).Before(time.Unix(iat, 0)) {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token issued in the future")
	}
	nonce, _ := claims["nonce"].(string)
	if expectedNonce == "" || nonce != expectedNonce {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token nonce mismatch")
	}
	if expectedClientID == "" || !slices.Contains(claimStrings(claims["aud"]), expectedClientID) {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token audience mismatch")
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return SIWCIdentity{}, errors.New("oauthflow: SIWC id_token missing sub claim")
	}
	id := SIWCIdentity{
		Subject:       sub,
		Email:         claimString(claims, "email"),
		Name:          claimString(claims, "name"),
		WorkspaceID:   claimString(claims, "workspace_id", "chatgpt_account_id"),
		WorkspaceName: claimString(claims, "workspace_name", "organization_name"),
		PlanType:      claimString(claims, "chatgpt_plan_type", "plan_type"),
	}
	if authClaims, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if id.WorkspaceID == "" {
			id.WorkspaceID = claimString(authClaims, "chatgpt_account_id", "workspace_id")
		}
		if id.WorkspaceName == "" {
			id.WorkspaceName = claimString(authClaims, "workspace_name", "organization_name")
		}
		if id.PlanType == "" {
			id.PlanType = claimString(authClaims, "chatgpt_plan_type", "plan_type")
		}
	}
	return id, nil
}

type siwcJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (c *Client) fetchSIWCJWKSKey(ctx context.Context, jwksURL, kid, alg string) (any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, errors.New("oauthflow: SIWC JWKS fetch failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("oauthflow: SIWC JWKS answered %d", resp.StatusCode)
	}
	var doc struct {
		Keys []siwcJWK `json:"keys"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMCPDiscoveryBytes+1))
	if err != nil || len(body) > maxMCPDiscoveryBytes || json.Unmarshal(body, &doc) != nil {
		return nil, errors.New("oauthflow: SIWC JWKS decode failed")
	}
	wantKty := "RSA"
	if alg == "ES256" {
		wantKty = "EC"
	}
	for _, k := range doc.Keys {
		if k.Kty != wantKty {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if pub, err := parseSIWCJWK(k); err == nil {
			return pub, nil
		}
	}
	return nil, errors.New("oauthflow: SIWC signing key not found in JWKS")
}

func parseSIWCJWK(k siwcJWK) (any, error) {
	switch k.Kty {
	case "RSA":
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, err
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return nil, err
		}
		e := int(new(big.Int).SetBytes(eb).Int64())
		if e <= 0 {
			return nil, errors.New("invalid rsa exponent")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}, nil
	case "EC":
		if k.Crv != "P-256" {
			return nil, errors.New("unsupported ec curve")
		}
		xb, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, err
		}
		yb, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, err
		}
		if len(xb) > 32 || len(yb) > 32 {
			return nil, errors.New("invalid ec coordinate length")
		}
		var uncompressed [65]byte
		uncompressed[0] = 0x04
		copy(uncompressed[33-len(xb):33], xb)
		copy(uncompressed[65-len(yb):65], yb)
		return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), uncompressed[:])
	default:
		return nil, errors.New("unsupported jwk key type")
	}
}

func claimString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func claimStrings(v any) []string {
	switch t := v.(type) {
	case string:
		if t != "" {
			return []string{t}
		}
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func claimUnix(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	}
	return 0, false
}
