package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
)

// One cookie per attempt, so concurrent tabs cannot take each other's place.
// The provider never sees the proof. The cookie alone authorizes no write.
// Only loopback development uses HTTP, even behind a TLS-terminating proxy.
func oauthCookie(r *http.Request, handle, proof string) *http.Cookie {
	name := fmt.Sprintf("substrate-oauth-%x", sha256.Sum256([]byte(handle)))
	// SameSite=Lax admits the provider's top-level GET. The browser proof
	// never substitutes for the bearer required for confirmation.
	cookie := &http.Cookie{ //nolint:gosec // G124: only HTTP loopback development drops Secure below.
		Name: "__Host-" + name, Value: proof, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: int(oauthflow.StateTTL.Seconds()),
	}
	host := (&url.URL{Host: r.Host}).Hostname()
	if r.TLS == nil && (strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) {
		// The local HTTP development server has no TLS termination.
		cookie.Name = name
		cookie.Secure = false
	}
	if proof == "" {
		cookie.MaxAge = -1
	}
	return cookie
}

func oauthProof(r *http.Request, handle string) string {
	cookies := r.CookiesNamed(oauthCookie(r, handle, "").Name)
	if len(cookies) != 1 {
		return ""
	}
	return cookies[0].Value
}

func oauthStartContext(r *http.Request) context.Context {
	return substrate.WithOAuthBrowser(r.Context(), substrate.OAuthBrowser{Proof: rand.Text(), Pair: r.URL.Query().Get("pair") == "1"})
}

func setOAuthProof(w http.ResponseWriter, r *http.Request, ctx context.Context, link string) {
	browser := substrate.OAuthBrowserFrom(ctx)
	if browser.Pair {
		return
	}
	u, err := url.Parse(link)
	if err == nil && u.Query().Get("state") != "" {
		http.SetCookie(w, oauthCookie(r, u.Query().Get("state"), browser.Proof))
	}
}

// The provider redirect may only stage a grant. Send the browser back to
// the console with a fresh handle, never a provider code, state or token.
func (h *handler) getOAuthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	proof := oauthProof(r, state)
	ctx := substrate.WithOAuthBrowser(r.Context(), substrate.OAuthBrowser{Proof: proof})
	id, err := h.svc.ReviewOAuth(ctx, state, q.Get("code"))
	if err != nil {
		corr := requestIDFrom(r.Context())
		slog.Warn("oauth callback failed", append(requestLogAttrs(r), "correlation", corr, "error", err)...)
		h.writeOAuthFailure(w, corr)
		return
	}
	http.SetCookie(w, oauthCookie(r, state, ""))
	http.SetCookie(w, oauthCookie(r, id, proof))
	http.Redirect(w, r, h.consoleURL+"/connect/"+url.PathEscape(id), http.StatusSeeOther)
}

func (h *handler) postOAuthConsent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if !readJSON(w, r, &req, jsonBody) {
		return
	}
	browser := substrate.OAuthBrowser{Proof: oauthProof(r, req.ID)}
	if req.Action == "pair" {
		browser.Proof = rand.Text()
	}
	ctx := substrate.WithOAuthBrowser(r.Context(), browser)
	out, err := DatasetFrom(ctx).OAuthConsent(ctx, req.ID, req.Action)
	if err != nil {
		// Failure here says nothing about the session the console still
		// holds. A different or expired consent must never sign it out.
		writeError(w, http.StatusForbidden, codeForbidden, "This connection is no longer available. Start again from the same account and browser.")
		return
	}
	switch req.Action {
	case "pair":
		setOAuthProof(w, r, ctx, out.URL)
	case "confirm", "cancel":
		http.SetCookie(w, oauthCookie(r, req.ID, ""))
	}
	writeJSON(w, http.StatusOK, out)
}
