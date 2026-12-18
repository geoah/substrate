package engine_test

// What the console's "Add account" form reads and writes: a property may
// carry a human `displayName` and a string `enum` of allowed `values`, both
// survive the kind read the console consumes, an out-of-enum value
// is refused on write, and an account's email is written by the OAuth facility
// from the grant (writer: system) rather than typed by the owner.

import (
	"context"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// displayName and enum values survive a round-trip on the type read, and an
// out-of-set enum value is refused on write.
func TestDisplayNameAndEnumValuesSurviveTheKindRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, ds := newDataset(t)

	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, []map[string]any{
		vocabulary.PackageManifest(swPackage, 0),
		swTypeDoc("gizmo", map[string]any{
			"cadence": map[string]any{
				"type":        "enum",
				"values":      []any{"off", "hourly", "daily"},
				"displayName": "Sync frequency",
				"description": "how often to sync",
			},
		}),
	}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// The type read (the projection the console gets) carries both the
	// human label and the enum's allowed values.
	row := mustGet(t, ds, "substrate.reamde.dev/core/kind", swPackage+"/gizmo")
	props, _ := row.Properties["properties"].(map[string]any)
	cadence, _ := props["cadence"].(map[string]any)
	if cadence["displayName"] != "Sync frequency" {
		t.Fatalf("displayName did not survive the type read: %v", cadence)
	}
	if cadence["description"] != "how often to sync" {
		t.Fatalf("description did not survive the type read: %v", cadence)
	}
	// Enum values reach the console AS AUTHORED — bare scalars stay bare, a
	// labeled mapping stays labeled — because the row stores the declaration and
	// the declaration is what the author wrote. Both spellings are read by every
	// consumer of the stored form (the console's parseEnumValues).
	vals, _ := cadence["values"].([]any)
	if len(vals) != 3 {
		t.Fatalf("enum values did not survive the type read: %v", cadence["values"])
	}
	if vals[0] != "off" || vals[2] != "daily" {
		t.Fatalf("the stored enum values were rewritten: %#v", cadence["values"])
	}

	// A value in the set is accepted; one outside it is rejected on write.
	mustPut(t, ds, owner, substrate.PutInput{
		Kind: swPackage + "/gizmo", Properties: map[string]any{"cadence": "daily"},
	})
	_, err := ds.Put(ctx, owner, substrate.PutInput{
		Kind: swPackage + "/gizmo", Properties: map[string]any{"cadence": "weekly"},
	})
	wantErr(t, err, substrate.ErrValidation, "out-of-enum value")
}

// The account's email is host-managed (writer: system): the owner cannot type
// it, the account is created without it, and the OAuth facility fills it from
// the connected Google account after the exchange.
func TestOAuthPopulatesAccountEmailFromGrant(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newFakeProvider(t)
	svc, ds := newOAuthDataset(t,
		engine.WithOAuth("test-state-key", "https://substrate.example/api/v1/substrate.reamde.dev/core/oauth/callback", p.ts.Client()),
		engine.WithCredentialKey(engine.TestCredentialKey),
	)
	docs := mbStandardDocs()
	mbWireEmail(docs)
	mbPointOAuthAt(docs, p.ts.URL)
	if _, err := ds.ApplyVocabularyDocuments(ctx, owner, docs); err != nil {
		t.Fatalf("install bundle: %v", err)
	}
	mustPut(t, ds, owner, substrate.PutInput{Kind: mbConfigType, Properties: p.configProps()})

	// The owner cannot set the host-managed writer: system properties — not the
	// email (which comes from the grant) nor the granted scope set.
	for _, prop := range []map[string]any{
		{"email": "owner-typed@example.com", "enabledMail": true},
		{"grantedScopes": []any{"forged"}, "enabledMail": true},
	} {
		if _, err := ds.Put(ctx, owner, substrate.PutInput{Kind: mbAccountType, Properties: prop}); err == nil {
			t.Fatalf("owner set a writer: system property %v", prop)
		} else {
			wantErr(t, err, substrate.ErrForbidden, "owner writes a writer: system property")
		}
	}

	// The account is creatable WITHOUT an email — the user never types it.
	account := mustPut(t, ds, owner, substrate.PutInput{
		Kind: mbAccountType, Properties: map[string]any{"enabledMail": true},
	})
	if account.Properties["email"] != nil {
		t.Fatalf("account minted with an email before any grant: %v", account.Properties["email"])
	}

	consent, err := ds.StartOAuth(oauthSession(t, ds), owner, vocabulary.RecordPath(account.Kind, account.ID))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := enginetest.ConfirmOAuth(oauthSession(t, ds), svc, ds, stateFrom(t, consent), "code-123"); err != nil {
		t.Fatalf("callback: %v", err)
	}

	// The facility set the email from the connected account (the fake /userinfo
	// primary address), as its own actor — an owner never could.
	got := mustGet(t, ds, account.Kind, account.ID)
	if got.Properties["email"] != "connected@example.com" {
		t.Fatalf("email not populated from the grant: %v", got.Properties["email"])
	}
	if got.Properties["tokenStatus"] != "connected" {
		t.Fatalf("tokenStatus: %v", got.Properties["tokenStatus"])
	}
}
