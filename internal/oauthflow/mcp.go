package oauthflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/geoah/substrate/internal/egress"
)

const maxMCPDiscoveryBytes = 1 << 20

var reWWWAuthenticateResourceMeta = regexp.MustCompile(`(?i)resource_metadata="([^"]+)"`)

// MCPAuthMetadata holds endpoints discovered via RFC 9728 + RFC 8414.
type MCPAuthMetadata struct {
	Resource             string
	Issuer               string
	AuthorizeURL         string
	TokenURL             string
	RegistrationEndpoint string
	ScopesSupported      []string
}

// DCRResponse holds the result of RFC 7591 dynamic client registration.
type DCRResponse struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
}

// DiscoverMCPAuth runs RFC 9728 Protected Resource Metadata + RFC 8414
// Authorization Server Metadata discovery using Client.httpClient() (egress-guarded).
func (c *Client) DiscoverMCPAuth(ctx context.Context, serverURL, wwwAuthenticate string) (*MCPAuthMetadata, error) {
	srvURL, err := validateMCPAuthURL(serverURL)
	if err != nil {
		return nil, err
	}
	hc := c.httpClient()

	var prm struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	var prmCandidates []string
	if m := reWWWAuthenticateResourceMeta.FindStringSubmatch(wwwAuthenticate); len(m) == 2 {
		prmCandidates = append(prmCandidates, m[1])
	}
	origin := srvURL.Scheme + "://" + srvURL.Host
	if srvURL.Path != "" && srvURL.Path != "/" {
		prmCandidates = append(prmCandidates, origin+"/.well-known/oauth-protected-resource"+strings.TrimRight(srvURL.Path, "/"))
	}
	prmCandidates = append(prmCandidates, origin+"/.well-known/oauth-protected-resource")

	var foundPRM bool
	for _, candidate := range prmCandidates {
		if _, err := validateMCPAuthURL(candidate); err != nil {
			continue
		}
		if err := fetchJSON(ctx, hc, candidate, &prm); err == nil && len(prm.AuthorizationServers) > 0 {
			foundPRM = true
			break
		}
	}

	var asCandidates []string
	if foundPRM {
		for _, authSrv := range prm.AuthorizationServers {
			au, err := validateMCPAuthURL(authSrv)
			if err != nil {
				continue
			}
			aOrigin := au.Scheme + "://" + au.Host
			p := strings.TrimRight(au.Path, "/")
			if p != "" && p != "/" {
				asCandidates = append(asCandidates,
					aOrigin+"/.well-known/oauth-authorization-server"+p,
					aOrigin+"/.well-known/openid-configuration"+p,
					strings.TrimRight(authSrv, "/")+"/.well-known/openid-configuration",
				)
			} else {
				asCandidates = append(asCandidates,
					aOrigin+"/.well-known/oauth-authorization-server",
					aOrigin+"/.well-known/openid-configuration",
				)
			}
		}
	}
	if len(asCandidates) == 0 {
		asCandidates = append(asCandidates, origin+"/.well-known/oauth-authorization-server")
	}

	var asMeta struct {
		Issuer               string   `json:"issuer"`
		AuthorizationURL     string   `json:"authorization_endpoint"`
		TokenURL             string   `json:"token_endpoint"`
		RegistrationEndpoint string   `json:"registration_endpoint"`
		ScopesSupported      []string `json:"scopes_supported"`
	}
	var lastErr error
	for _, candidate := range asCandidates {
		if _, err := validateMCPAuthURL(candidate); err != nil {
			lastErr = err
			continue
		}
		if err := fetchJSON(ctx, hc, candidate, &asMeta); err != nil {
			lastErr = err
			continue
		}
		if asMeta.AuthorizationURL != "" && asMeta.TokenURL != "" {
			break
		}
	}
	if asMeta.AuthorizationURL == "" || asMeta.TokenURL == "" {
		if lastErr != nil {
			return nil, fmt.Errorf("oauthflow: mcp auth discovery failed: %w", lastErr)
		}
		return nil, fmt.Errorf("oauthflow: mcp auth discovery: authorization or token endpoint missing")
	}
	if _, err := validateMCPAuthURL(asMeta.AuthorizationURL); err != nil {
		return nil, fmt.Errorf("oauthflow: invalid discovered authorize URL: %w", err)
	}
	if _, err := validateMCPAuthURL(asMeta.TokenURL); err != nil {
		return nil, fmt.Errorf("oauthflow: invalid discovered token URL: %w", err)
	}
	if asMeta.RegistrationEndpoint != "" {
		if _, err := validateMCPAuthURL(asMeta.RegistrationEndpoint); err != nil {
			return nil, fmt.Errorf("oauthflow: invalid discovered registration URL: %w", err)
		}
	}
	scopes := asMeta.ScopesSupported
	if len(prm.ScopesSupported) > 0 {
		scopes = prm.ScopesSupported
	}
	return &MCPAuthMetadata{
		Resource:             prm.Resource,
		Issuer:               asMeta.Issuer,
		AuthorizeURL:         asMeta.AuthorizationURL,
		TokenURL:             asMeta.TokenURL,
		RegistrationEndpoint: asMeta.RegistrationEndpoint,
		ScopesSupported:      scopes,
	}, nil
}

// RegisterMCPClient performs RFC 7591 Dynamic Client Registration for our OAuth callback URL.
func (c *Client) RegisterMCPClient(ctx context.Context, regEndpoint, clientName string, scopes []string) (*DCRResponse, error) {
	if c.CallbackURL == "" {
		return nil, fmt.Errorf("oauthflow: no callback URL configured for dynamic client registration")
	}
	if _, err := validateMCPAuthURL(regEndpoint); err != nil {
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
		return nil, fmt.Errorf("oauthflow: dynamic client registration: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("oauthflow: dynamic client registration answered %d", resp.StatusCode)
	}
	var out DCRResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxMCPDiscoveryBytes)).Decode(&out); err != nil {
		return nil, fmt.Errorf("oauthflow: decode registration response: %w", err)
	}
	if out.ClientID == "" {
		return nil, fmt.Errorf("oauthflow: registration response omitted client_id")
	}
	return &out, nil
}

func fetchJSON(ctx context.Context, hc *http.Client, targetURL string, dst any) error {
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
		return fmt.Errorf("GET %s answered %d", targetURL, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxMCPDiscoveryBytes)).Decode(dst)
}

func validateMCPAuthURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, err
	}
	if u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("URL %q must use https and specify a host", rawURL)
	}
	if u.Scheme == "http" && !mcpHostAllowed(u.Hostname()) {
		return nil, fmt.Errorf("URL %q must use https unless destination is allowlisted via %s", rawURL, egress.AllowVar)
	}
	return u, nil
}

func mcpHostAllowed(host string) bool {
	prefixes, _ := egress.ParseAllow(os.Getenv(egress.AllowVar))
	if len(prefixes) == 0 || host == "" {
		return false
	}
	contains := func(addr netip.Addr) bool {
		addr = addr.Unmap()
		for _, p := range prefixes {
			if p.Contains(addr) {
				return true
			}
		}
		return false
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return contains(addr)
	}
	if strings.EqualFold(host, "localhost") {
		return contains(netip.MustParseAddr("127.0.0.1")) || contains(netip.MustParseAddr("::1"))
	}
	ips, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip", host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !contains(ip) {
			return false
		}
	}
	return true
}
