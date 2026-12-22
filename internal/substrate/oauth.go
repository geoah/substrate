package substrate

import "context"

// OAuthBrowser binds one consent to the browser at the authenticated start.
// Pair asks for a handoff to a separately signed-in browser instead.
type OAuthBrowser struct {
	Proof string
	Pair  bool
	// IssuedClientID is the client a provider registered during the consent
	// and named on its callback, empty for every client registered before.
	IssuedClientID string
}

type oauthBrowserKey struct{}

func WithOAuthBrowser(ctx context.Context, browser OAuthBrowser) context.Context {
	return context.WithValue(ctx, oauthBrowserKey{}, browser)
}

func OAuthBrowserFrom(ctx context.Context) OAuthBrowser {
	b, _ := ctx.Value(oauthBrowserKey{}).(OAuthBrowser)
	return b
}

// OAuthConsent is the authenticated review of one pending connection.
// Only pairing returns a provider URL. No grant or verifier crosses this door.
type OAuthConsent struct {
	Repository  string   `json:"repository"`
	Record      string   `json:"record"`
	Provider    string   `json:"provider"`
	Destination string   `json:"destination,omitempty"`
	Email       string   `json:"email,omitempty"`
	Workspace   string   `json:"workspace,omitempty"`
	PlanType    string   `json:"planType,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	Pair        bool     `json:"pair"`
	URL         string   `json:"url,omitempty"`
}
