package engine_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestOAuthConsentBrowserAndSession(t *testing.T) {
	svc, ds, db, p, account := installBarrierOAuthBundle(t)
	ctx := oauthSession(t, ds)
	path := vocabulary.RecordPath(account.Kind, account.ID)
	consent, err := ds.StartOAuth(ctx, owner, path)
	if err != nil {
		t.Fatal(err)
	}
	state := stateFrom(t, consent)
	other := substrate.WithOAuthBrowser(ctx, substrate.OAuthBrowser{Proof: "other-browser"})
	for _, wrong := range []context.Context{context.Background(), other} {
		if _, err := svc.ReviewOAuth(wrong, state, "code-123"); !errors.Is(err, substrate.ErrAuth) {
			t.Fatalf("cross-browser callback: %v", err)
		}
	}
	if p.exchanges != 0 {
		t.Fatal("provider contacted before browser check")
	}
	// A callback has no bearer. It can only park the grant, even on success.
	callback := substrate.WithOAuthBrowser(context.Background(), substrate.OAuthBrowserFrom(ctx))
	id, err := svc.ReviewOAuth(callback, state, "code-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReviewOAuth(callback, state, "code-123"); err == nil {
		t.Fatal("replayed callback")
	}
	review, err := ds.OAuthConsent(ctx, id, "review")
	if err != nil || review.Record != path || review.Repository != ds.Repository().Authority || review.Provider == "" || len(review.Scopes) == 0 {
		t.Fatalf("review = %+v, %v", review, err)
	}
	second, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "second"})
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []context.Context{callback, other, substrate.WithPrincipal(ctx, second.ID)} {
		if _, err := ds.OAuthConsent(wrong, id, "confirm"); err == nil {
			t.Fatal("confirmed from another browser or session")
		}
	}
	if oauthCredentialCount(t, db) != 0 || mustGet(t, ds, account.Kind, account.ID).Version != account.Version {
		t.Fatal("unconfirmed grant made a credential or triggered an account write")
	}
	if _, err := ds.OAuthConsent(ctx, id, "confirm"); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.OAuthConsent(ctx, id, "confirm"); err == nil {
		t.Fatal("replayed confirmation")
	}
	if oauthCredentialCount(t, db) != 1 || p.exchanges != 1 {
		t.Fatal("expected one credential from one exchange")
	}
	reconnect, err := ds.StartOAuth(ctx, owner, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Delete(ctx, owner, vocabulary.CoreKind("token"), substrate.PrincipalFrom(ctx), substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReviewOAuth(callback, stateFrom(t, reconnect), "code-123"); err == nil || p.exchanges != 1 {
		t.Fatal("revoked session reached the provider")
	}
}

func TestOAuthConsentRejectsStaleGrant(t *testing.T) {
	for _, change := range []string{"revoked", "demoted", "account", "replaced", "client", "disabled", "expired", "canceled"} {
		t.Run(change, func(t *testing.T) {
			svc, ds, db, _, account := installBarrierOAuthBundle(t)
			ctx := oauthSession(t, ds)
			path := vocabulary.RecordPath(account.Kind, account.ID)
			link, err := ds.StartOAuth(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			id, err := svc.ReviewOAuth(ctx, stateFrom(t, link), "code-123")
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "revoked":
				_, err = ds.Delete(ctx, owner, vocabulary.CoreKind("token"), substrate.PrincipalFrom(ctx), substrate.DeleteInput{})
			case "demoted":
				op := svc.(engine.Operator)
				repo := ds.Repository().Authority
				if _, err := enginetest.OAuthRepository(svc, "second.example.com"); err != nil {
					t.Fatal(err)
				}
				if err := op.AddPerson(ctx, "second.example.com", repo, scope.RoleAdmin); err != nil {
					t.Fatal(err)
				}
				err = op.SetPersonRoles(ctx, repo, repo, scope.RoleViewer)
			case "account":
				mustPatch(t, ds, owner, account.Kind, account.ID, substrate.PatchInput{Properties: map[string]any{"enabledMail": false}})
			case "replaced":
				if _, err := ds.Delete(ctx, owner, account.Kind, account.ID, substrate.DeleteInput{}); err != nil {
					t.Fatal(err)
				}
				mustPut(t, ds, owner, substrate.PutInput{Kind: account.Kind, ID: account.ID, Properties: account.Properties})
			case "client":
				mustPatch(t, ds, owner, mbConfigType, mbConfigOf(t, ds), substrate.PatchInput{Properties: map[string]any{"clientSecret": "another"}})
			case "disabled":
				err = ds.DisableBundle(ctx, mbPackage)
			case "expired":
				_, err = db.Exec(`UPDATE oauth_flows SET expires_at = now() - interval '1 second'`)
			case "canceled":
				_, err = ds.OAuthConsent(ctx, id, "cancel")
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ds.OAuthConsent(ctx, id, "confirm"); err == nil {
				t.Fatal("stale grant was activated")
			}
			if change == "expired" {
				if _, err := ds.RefreshOAuthTokens(ctx); err != nil {
					t.Fatal(err)
				}
			}
			var pending int
			if err := db.QueryRow(`SELECT count(*) FROM oauth_flows`).Scan(&pending); err != nil || pending != 0 {
				t.Fatalf("pending grants after refusal = %d, %v", pending, err)
			}
			if oauthCredentialCount(t, db) != 0 || mustGet(t, ds, account.Kind, account.ID).Properties["tokenStatus"] != nil {
				t.Fatal("stale grant reached the account")
			}
		})
	}
}

func TestOAuthDevicePairing(t *testing.T) {
	svc, ds, db, _, account := installBarrierOAuthBundle(t)
	cli := substrate.WithOAuthBrowser(oauthSession(t, ds), substrate.OAuthBrowser{Pair: true})
	token, _, err := ds.MintToken(cli, substrate.MintTokenInput{Label: "browser"})
	if err != nil {
		t.Fatal(err)
	}
	browser := substrate.WithOAuthBrowser(substrate.WithPrincipal(cli, token.ID), substrate.OAuthBrowser{Proof: "paired"})
	for _, revoke := range []bool{false, true} {
		link, err := ds.StartOAuth(cli, owner, vocabulary.RecordPath(account.Kind, account.ID))
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(link)
		if err != nil || u.Host != "substrate.example" || u.RawQuery != "" || !strings.HasPrefix(u.Path, "/connect/pair-") {
			t.Fatal("device received something other than a pairing link")
		}
		pair := strings.TrimPrefix(u.Path, "/connect/")
		if _, err := ds.OAuthConsent(substrate.WithIdentity(browser, "another"), pair, "pair"); err == nil {
			t.Fatal("paired a different person")
		}
		review, err := ds.OAuthConsent(browser, pair, "review")
		if err != nil || !review.Pair || review.Repository != ds.Repository().Authority || review.URL != "" {
			t.Fatalf("pairing review: %+v %v", review, err)
		}
		start, err := ds.OAuthConsent(browser, pair, "pair")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ds.OAuthConsent(browser, pair, "pair"); err == nil {
			t.Fatal("paired twice")
		}
		id, err := svc.ReviewOAuth(browser, stateFrom(t, start.URL), "code-123")
		if err != nil {
			t.Fatal(err)
		}
		if revoke {
			if _, err := ds.Delete(cli, owner, vocabulary.CoreKind("token"), substrate.PrincipalFrom(cli), substrate.DeleteInput{}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ds.OAuthConsent(browser, id, "confirm"); (err != nil) != revoke {
			t.Fatalf("paired confirmation after revocation=%t: %v", revoke, err)
		}
		if oauthCredentialCount(t, db) != 1 {
			t.Fatal("incorrect paired credential count")
		}
	}
}
