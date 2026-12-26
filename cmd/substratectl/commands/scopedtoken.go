package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/authorize"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/vocabulary"
)

const localScriptPrefix = "http://127.0.0.1/substratectl/"

// A local script supplies its own display label. The client ID and token
// ID remain the identifiers for approval and revocation.
func scriptLabel(clientID string) string {
	raw, ok := strings.CutPrefix(clientID, localScriptPrefix)
	if !ok {
		return ""
	}
	label, err := url.PathUnescape(raw)
	if err != nil || url.PathEscape(label) != raw || len(label) > 100 || strings.TrimSpace(label) == "" || strings.IndexFunc(label, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ""
	}
	return label
}

func sameGrant(repository string, requested, approved []string) bool {
	names := func(scopes []string) map[string]bool {
		out := make(map[string]bool, len(scopes))
		for _, raw := range scopes {
			s, err := scope.Parse(raw)
			if err != nil {
				return nil
			}
			out[s.Localize(repository).String()] = true
		}
		return out
	}
	want := names(requested)
	return len(want) > 0 && maps.Equal(want, names(approved))
}

func openApproval(link string) {
	name, args := "xdg-open", []string{link}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", link}
	}
	// The URL is also printed for systems without a browser launcher.
	cmd := exec.Command(name, args...)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

func (a *app) scopedToken(ctx context.Context, label string, scopes []string, open func(string)) error {
	for _, raw := range scopes {
		s, err := scope.Parse(raw)
		if err != nil || (s.Verb != scope.Read && s.Verb != scope.Write) || !vocabulary.ValidKindReference(s.Pattern) {
			return fmt.Errorf("expected --scope read:<kind> or write:<kind> with one named kind, got %q", raw)
		}
	}
	if len(scopes) == 0 {
		return errors.New("supply a named kind with --scope")
	}
	cl, err := a.client()
	if err != nil {
		return err
	}
	u, err := url.Parse(cl.server)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "https" && !authorize.LocalRedirect(cl.server)) {
		return errors.New("use the server's HTTPS origin or an HTTP loopback origin for approval")
	}
	clientID := localScriptPrefix + url.PathEscape(label)
	if scriptLabel(clientID) == "" {
		return errors.New("use a printable script label of 1 to 100 bytes")
	}
	if _, err := authorize.ParseClientID(clientID); err != nil {
		return fmt.Errorf("invalid script label: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	cfg := oauth2.Config{
		ClientID: clientID, RedirectURL: "http://" + ln.Addr().String() + "/callback", Scopes: scopes,
		Endpoint: oauth2.Endpoint{AuthURL: cl.server + "/oauth/authorize", TokenURL: cl.server + "/oauth/token", AuthStyle: oauth2.AuthStyleInParams},
	}
	verifier, state := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	type approval struct {
		code string
		err  error
	}
	codes := make(chan approval, 1)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/callback" || r.Host != ln.Addr().String() || q.Get("state") != state {
			http.Error(w, "Invalid approval callback.", http.StatusBadRequest)
			return
		}
		answer := approval{code: q.Get("code")}
		if issuer := q.Get("iss"); issuer != cl.server {
			answer.err = fmt.Errorf("approval issuer %q differs from %q, use the server's public URL with --server", issuer, cl.server)
		} else if q.Has("error") {
			answer.err = fmt.Errorf("access was not approved (%q)", q.Get("error"))
		} else if answer.code == "" {
			answer.err = errors.New("access was not approved")
		}
		select {
		case codes <- answer:
			_, _ = io.WriteString(w, "Return to substratectl to see the result.")
		default:
			http.Error(w, "Already received.", http.StatusConflict)
		}
	})}
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(ln) }()
	defer func() {
		// Let the browser receive the callback response even on a denial.
		stop, finish := context.WithTimeout(context.Background(), time.Second)
		defer finish()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
	}()
	link := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
	fmt.Fprintf(a.errOut, "Check the signed-in person, repository, scopes and expiry in your browser within five minutes:\n%s\n", link)
	open(link)
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("no approval received before the deadline, run token create again")
		}
		return ctx.Err()
	case err := <-stopped:
		return err
	case answer := <-codes:
		if answer.err != nil {
			return answer.err
		}
		// Never forward the verifier to a redirect target or send a context token.
		hc := *cl.hc
		hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		ctx = context.WithValue(ctx, oauth2.HTTPClient, &hc)
		t, err := cfg.Exchange(ctx, answer.code, oauth2.VerifierOption(verifier))
		if err != nil {
			var denied *oauth2.RetrieveError
			if errors.As(err, &denied) {
				return fmt.Errorf("code exchange failed (%s): %s", denied.ErrorCode, denied.ErrorDescription)
			}
			return fmt.Errorf("exchange approval code: %w", err)
		}
		granted, _ := t.Extra("scope").(string)
		if strings.TrimSpace(granted) == "" {
			return errors.New("the server returned no approved scopes")
		}
		repository, _ := t.Extra("repository").(string)
		id, _ := t.Extra("token_id").(string)
		if repository == "" || id == "" {
			return errors.New("the server omitted the approved repository or token id")
		}
		fmt.Fprintf(a.out, "token created for local script %q\n  repository: %s\n  id: %s\n  scopes: %s\n", label, repository, id, granted)
		if t.Expiry.IsZero() {
			if t.Extra("expires_in") != nil {
				return fmt.Errorf("token %s has no usable lifetime, check it in %s", id, repository)
			}
			fmt.Fprintln(a.out, "  expires: when revoked")
		} else {
			fmt.Fprintf(a.out, "  expires: %s\n", t.Expiry.UTC().Format(time.RFC3339))
		}
		fmt.Fprintf(a.out, "  secret (shown once, stored hashed): %s\n", t.AccessToken)
		if !sameGrant(repository, scopes, strings.Fields(granted)) {
			return fmt.Errorf("token %s was created in %s with different scopes than requested (%s), check the grant or revoke it", id, repository, strings.Join(scopes, " "))
		}
		return nil
	}
}
