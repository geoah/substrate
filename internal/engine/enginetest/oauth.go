package enginetest

import (
	"context"
	"errors"

	"github.com/geoah/substrate/internal/substrate"
)

// OAuthRepository registers a real person so flow tests exercise session
// expiry, membership and roles through the same checks as HTTP requests.
func OAuthRepository(svc substrate.Service, name string) (substrate.Dataset, error) {
	ctx := context.Background()
	if _, err := svc.Register(ctx, substrate.RegisterInput{Identity: name, Password: "test-password-for-oauth", SkipTOTP: true, Label: "consent"}); err != nil {
		return nil, err
	}
	return svc.Dataset(ctx, name)
}

func OAuthSession(ds substrate.Dataset) (context.Context, error) {
	ctx := context.Background()
	tokens, err := ds.Tokens(ctx)
	if err != nil {
		return nil, err
	}
	for _, tok := range tokens {
		if tok.Label == "consent" {
			signedIn := substrate.WithIdentity(substrate.WithPrincipal(ctx, tok.ID), tok.Identity)
			return substrate.WithOAuthBrowser(signedIn, substrate.OAuthBrowser{Proof: "synthetic-browser"}), nil
		}
	}
	return nil, errors.New("no test consent session")
}

func ConfirmOAuth(ctx context.Context, svc substrate.Service, ds substrate.Dataset, state, code string) (string, error) {
	id, err := svc.ReviewOAuth(ctx, state, code)
	if err != nil {
		return "", err
	}
	out, err := ds.OAuthConsent(ctx, id, "confirm")
	return out.Record, err
}
