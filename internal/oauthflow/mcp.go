package oauthflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
)

const maxMCPDiscoveryBytes = 1 << 20

var reWWWAuthenticateResourceMeta = regexp.MustCompile(`(?i)resource_metadata="([^"]+)"`)

// Scope tokens exclude spaces, quotes and backslashes (RFC 6749 section 3.3).
var validMCPScope = regexp.MustCompile(`^[\x21\x23-\x5B\x5D-\x7E]+$`)

// MCPAuthMetadata holds endpoints discovered via RFC 9728 + RFC 8414.
type MCPAuthMetadata struct {
	Resource             string   `json:"-"`
	Issuer               string   `json:"issuer"`
	AuthorizeURL         string   `json:"authorization_endpoint"`
	TokenURL             string   `json:"token_endpoint"`
	RegistrationEndpoint string   `json:"registration_endpoint"`
	ScopesSupported      []string `json:"scopes_supported"`
}

// DCRResponse holds the result of RFC 7591 dynamic client registration.
type DCRResponse struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
}

// A resource may refine the MCP path or cover it from the origin root.
// It must never change the origin, switch tenants or escape the path.
func ValidateMCPResource(serverURL, resource string) error {
	server, err := mcp.ValidateServerURL(serverURL)
	if err != nil {
		return err
	}
	res, err := mcp.ValidateServerURL(resource)
	if err != nil {
		return err
	}
	base, target := strings.TrimRight(server.Path, "/"), strings.TrimRight(res.Path, "/")
	if server.Scheme != res.Scheme || !strings.EqualFold(server.Host, res.Host) ||
		(res.RawQuery != "" && res.RawQuery != server.RawQuery) ||
		(target != "" && (path.Clean(target) != target || strings.ContainsAny(target, "\\%") ||
			(target != base && !strings.HasPrefix(target, base+"/")))) {
		return errors.New("oauthflow: protected resource does not match the MCP server")
	}
	return nil
}

// ValidateMCPAuth checks the same URLs for a discovered, configured or
// previously stored grant. The authorization server can be a separate origin.
func ValidateMCPAuth(serverURL string, meta MCPAuthMetadata) error {
	if _, err := mcp.ValidateServerURL(serverURL); err != nil {
		return err
	}
	for _, raw := range []string{meta.AuthorizeURL, meta.TokenURL, meta.RegistrationEndpoint, meta.Issuer} {
		if raw != "" {
			if _, err := mcp.ValidateRemoteURL(raw); err != nil {
				return err
			}
		}
	}
	if len(meta.ScopesSupported) > 128 {
		return errors.New("oauthflow: too many MCP scopes")
	}
	for _, scope := range meta.ScopesSupported {
		if len(scope) > 256 || !validMCPScope.MatchString(scope) {
			return errors.New("oauthflow: invalid MCP scope")
		}
	}
	if strings.Contains(meta.Issuer, "?") {
		return errors.New("oauthflow: invalid issuer")
	}
	if meta.Resource != "" {
		return ValidateMCPResource(serverURL, meta.Resource)
	}
	return nil
}

// DiscoverMCPAuth runs the optional challenge and both metadata requests
// through the same guarded client. A server need not support GET on its MCP
// endpoint, so the well-known locations also work without a challenge.
func (c *Client) DiscoverMCPAuth(ctx context.Context, serverURL string) (*MCPAuthMetadata, error) {
	srvURL, err := mcp.ValidateServerURL(serverURL)
	if err != nil {
		return nil, err
	}
	hc := c.httpClient()
	if c.HTTP == nil || c.HTTP.Transport == nil {
		hc.Transport = egress.DirectTransport()
	}
	origin := srvURL.Scheme + "://" + srvURL.Host
	var candidates []string
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL, nil)
	if err != nil {
		return nil, errors.New("oauthflow: invalid MCP server URL")
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	if resp, err := hc.Do(req); err == nil {
		_ = resp.Body.Close()
		challenge := resp.Header.Get("WWW-Authenticate")
		if m := reWWWAuthenticateResourceMeta.FindStringSubmatch(challenge); len(m) == 2 {
			candidates = append(candidates, m[1])
		}
	}
	if p := strings.TrimRight(srvURL.EscapedPath(), "/"); p != "" {
		candidates = append(candidates, origin+"/.well-known/oauth-protected-resource"+p)
	}
	candidates = append(candidates, origin+"/.well-known/oauth-protected-resource")

	resource := serverURL
	issuers := []string{origin}
	var scopes []string
	for _, candidate := range candidates {
		var prm struct {
			Resource             string   `json:"resource"`
			AuthorizationServers []string `json:"authorization_servers"`
			ScopesSupported      []string `json:"scopes_supported"`
		}
		if fetchJSON(ctx, hc, candidate, &prm) != nil || len(prm.AuthorizationServers) == 0 {
			continue
		}
		if err := ValidateMCPResource(serverURL, prm.Resource); err != nil {
			return nil, err
		}
		if len(prm.AuthorizationServers) > 8 {
			return nil, errors.New("oauthflow: too many MCP authorization servers")
		}
		resource, issuers, scopes = prm.Resource, prm.AuthorizationServers, prm.ScopesSupported
		break
	}

	for _, issuer := range issuers {
		au, err := mcp.ValidateRemoteURL(issuer)
		if err != nil || strings.Contains(issuer, "?") {
			continue
		}
		for _, candidate := range mcpIssuerCandidates(au) {
			// Never combine fields from different issuers or partial documents.
			var meta MCPAuthMetadata
			if fetchJSON(ctx, hc, candidate, &meta) != nil || meta.AuthorizeURL == "" || meta.TokenURL == "" {
				continue
			}
			if meta.Issuer != issuer {
				return nil, errors.New("oauthflow: authorization server issuer mismatch")
			}
			meta.Resource = resource
			if len(scopes) != 0 {
				meta.ScopesSupported = scopes
			}
			if err := ValidateMCPAuth(serverURL, meta); err != nil {
				return nil, err
			}
			return &meta, nil
		}
	}
	return nil, errors.New("oauthflow: MCP authorization server discovery failed")
}

func mcpIssuerCandidates(issuer *url.URL) []string {
	origin := issuer.Scheme + "://" + issuer.Host
	p := strings.TrimRight(issuer.EscapedPath(), "/")
	candidates := []string{
		origin + "/.well-known/oauth-authorization-server" + p,
		origin + "/.well-known/openid-configuration" + p,
	}
	if p != "" {
		candidates = append(candidates, origin+p+"/.well-known/openid-configuration")
	}
	return candidates
}

// RegisterMCPClient performs RFC 7591 Dynamic Client Registration for our OAuth callback URL.
func (c *Client) RegisterMCPClient(ctx context.Context, regEndpoint, clientName string, scopes []string) (*DCRResponse, error) {
	if c.CallbackURL == "" {
		return nil, fmt.Errorf("oauthflow: no callback URL configured for dynamic client registration")
	}
	if _, err := mcp.ValidateRemoteURL(regEndpoint); err != nil {
		return nil, err
	}
	bodyMap := map[string]any{
		"client_name":                clientName,
		"redirect_uris":              []string{c.CallbackURL},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	if len(scopes) > 0 {
		bodyMap["scope"] = strings.Join(scopes, " ")
	}
	raw, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, regEndpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, errors.New("oauthflow: dynamic client registration failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("oauthflow: dynamic client registration answered %d", resp.StatusCode)
	}
	var out DCRResponse
	if err := decodeMCPMetadata(resp.Body, &out); err != nil {
		return nil, err
	}
	if out.ClientID == "" || len(out.ClientID) > 1024 || strings.ContainsAny(out.ClientID, "\r\n\x00") ||
		(out.ClientSecret != "" && strings.Contains(out.ClientID, out.ClientSecret)) {
		return nil, errors.New("oauthflow: invalid registered client id")
	}
	return &out, nil
}

func fetchJSON(ctx context.Context, hc *http.Client, targetURL string, dst any) error {
	if _, err := mcp.ValidateServerURL(targetURL); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("metadata endpoint answered %d", resp.StatusCode)
	}
	return decodeMCPMetadata(resp.Body, dst)
}

func decodeMCPMetadata(body io.Reader, dst any) error {
	b, err := io.ReadAll(io.LimitReader(body, maxMCPDiscoveryBytes+1))
	if err != nil || len(b) > maxMCPDiscoveryBytes || json.Unmarshal(b, dst) != nil {
		return errors.New("oauthflow: invalid MCP metadata response")
	}
	return nil
}
