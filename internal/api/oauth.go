package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
)

// One cookie per attempt, so concurrent tabs cannot take each other's place.
// The provider never sees the proof. The cookie alone authorizes no write.
// TLS may terminate upstream. Neither the request Host nor the backend
// transport can opt out of the browser's secure, host-only restrictions.
func oauthCookieName(handle string) string {
	return fmt.Sprintf("__Host-substrate-oauth-%x", sha256.Sum256([]byte(handle)))
}

func oauthCookie(handle, proof string) *http.Cookie {
	// SameSite=Lax admits the provider's top-level GET. The browser proof
	// never substitutes for the bearer required for confirmation.
	cookie := &http.Cookie{
		Name: oauthCookieName(handle), Value: proof, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: int(oauthflow.StateTTL.Seconds()),
	}
	if proof == "" {
		cookie.MaxAge = -1
	}
	return cookie
}

func oauthProof(r *http.Request, handle string) string {
	cookies := r.CookiesNamed(oauthCookieName(handle))
	if len(cookies) != 1 {
		return ""
	}
	return cookies[0].Value
}

func oauthStartContext(r *http.Request) context.Context {
	// Older CLI and native clients open the returned link outside the
	// requesting process. They send no Origin. Older browser POSTs carry
	// one. This hint only picks a handoff, never authorizes a connection.
	pair := r.URL.Query().Get("pair")
	return substrate.WithOAuthBrowser(r.Context(), substrate.OAuthBrowser{
		Proof: rand.Text(), Pair: pair == "1" || (pair != "0" && r.Header.Get("Origin") == ""),
	})
}

func setOAuthProof(w http.ResponseWriter, ctx context.Context, link string) {
	browser := substrate.OAuthBrowserFrom(ctx)
	if browser.Pair {
		return
	}
	u, err := url.Parse(link)
	if err == nil && u.Query().Get("state") != "" {
		http.SetCookie(w, oauthCookie(u.Query().Get("state"), browser.Proof))
	}
}

// The provider redirect may only stage a grant. Send the browser back to
// the console with a fresh handle, never a provider code, state or token.
func (h *handler) getOAuthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	proof := oauthProof(r, state)
	ctx := substrate.WithOAuthBrowser(r.Context(), substrate.OAuthBrowser{Proof: proof, IssuedClientID: q.Get("client_id")})
	id, err := h.svc.ReviewOAuth(ctx, state, q.Get("code"))
	if err != nil {
		corr := requestIDFrom(r.Context())
		slog.Warn("oauth callback failed", append(requestLogAttrs(r), "correlation", corr, "error", err)...)
		h.writeOAuthFailure(w, corr)
		return
	}
	http.SetCookie(w, oauthCookie(state, ""))
	http.SetCookie(w, oauthCookie(id, proof))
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
		setOAuthProof(w, ctx, out.URL)
	case "confirm", "cancel":
		http.SetCookie(w, oauthCookie(req.ID, ""))
	}
	writeJSON(w, http.StatusOK, out)
}
