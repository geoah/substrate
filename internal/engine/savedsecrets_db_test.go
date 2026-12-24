package engine_test

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A package's required secret filled from one of the owner's: it is set, its
// body receives the value, a replaced one at the next call, and the scrubber
// holds it.
func TestAPackageReadsASavedSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := installSettingsBundle(t)
	mustPut(t, ds, owner, substrate.PutInput{Kind: secretKind, ID: "example-key", Properties: map[string]any{"displayName": "Key"}})
	mustPut(t, ds, owner, substrate.PutInput{
		Kind: secretKind, ID: stPackage + "/apiKey",
		Properties: map[string]any{"displayName": "API key", "required": true, "valueFrom": vocabulary.RecordPath(secretKind, "example-key")},
	})
	setup := func() []substrate.SetupItem {
		t.Helper()
		st, err := ds.BundleStatus(ctx, stPackage)
		if err != nil {
			t.Fatal(err)
		}
		return st.Setup
	}
	if items := setup(); len(items) != 1 || items[0].Record != stPackage+"/apiKey" || !strings.Contains(items[0].Message, "example-key") {
		t.Fatalf("setup = %+v, want the secret that has no value", items)
	}
	for _, value := range []string{stMaterial, "sk-new-and-longer-" + stMaterial} {
		mustPut(t, ds, owner, substrate.PutInput{Kind: secretKind, ID: "example-key", Properties: map[string]any{"value": value}})
		if items := setup(); len(items) != 0 {
			t.Fatalf("setup = %+v, want none", items)
		}
		out, _, err := ds.CallFunction(ctx, substrate.ActorPerson, stReportFn, map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		got, _ := out.(map[string]any)
		if n, _ := got["keyLen"].(float64); int(n) != len(value) || got["keyRaw"] != engine.Redacted {
			t.Fatalf("the body read %v", got)
		}
		if names, _ := got["names"].([]any); len(names) != 1 {
			t.Fatalf("config.settings keys = %v: the owner's own secret is no package's", names)
		}
	}
}

// A trigger signs with one of the owner's secrets, or with a package's that
// takes its value from one.
func TestAWebhookSignsWithASavedSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, ds, _ := newDatasetWithDSN(t)
	connector := fnConnector(
		[]enginetest.Trigger{
			hookTrigger("hook-own", signedSource("", vocabulary.RecordPath(secretKind, "example-signing")), "hookecho", true),
			hookTrigger("hook-from", signedSource("", vocabulary.RecordPath(secretKind, "hooks/signing")), "hookecho", true),
		},
		pyFn("hookecho", map[string]any{}, []any{widgetType}, hookEchoSource),
	)
	if err := enginetest.Install(ctx, ds, owner, connector); err != nil {
		t.Fatal(err)
	}
	save := func(value string) {
		t.Helper()
		mustPut(t, ds, owner, substrate.PutInput{Kind: secretKind, ID: "example-signing", Properties: map[string]any{"value": value}})
	}
	save(hookSigningSecret)
	mustPut(t, ds, owner, substrate.PutInput{Kind: secretKind, ID: "hooks/signing", Properties: map[string]any{
		"valueFrom": vocabulary.RecordPath(secretKind, "example-signing"),
	}})
	authority := testdb.Repository(t)
	send := func(trigger, secret, body string) error {
		_, err := engine.ReceiveWebhookSpooled(ctx, svc, authority, trigger, "", signedHook(body, secret, time.Now()))
		return err
	}
	for _, trigger := range []string{"hook-own", "hook-from"} {
		if err := send(trigger, hookSigningSecret, `{"n":"first"}`); err != nil {
			t.Fatalf("%s: %v", trigger, err)
		}
		if err := send(trigger, "another-secret-entirely", `{"n":"forged"}`); err == nil {
			t.Fatalf("%s accepted a forged signature", trigger)
		}
	}

	// A package takes one of its own secrets for a trigger, and leaves one of
	// the owner's where it is.
	installed := substrate.Actor(fnPackage)
	trigger := func(id, secret string) error {
		tr := hookTrigger(id, signedSource("", vocabulary.RecordPath(secretKind, secret)), "hookecho", true)
		_, err := ds.Put(ctx, installed, substrate.PutInput{Kind: "substrate.reamde.dev/core/trigger", ID: id, Properties: tr.Properties})
		return err
	}
	mustPut(t, ds, owner, substrate.PutInput{Kind: secretKind, ID: "example-other", Properties: map[string]any{"value": "another-secret"}})
	for _, id := range []string{"hook-own", "hook-from", "hook-theirs"} {
		wantRefusal(t, trigger(id, "example-other"), substrate.ErrForbidden, "only a person")
	}
	// Neither does a rehomed one, which its reader applies. It may not repeat
	// the owner's secret either.
	for _, id := range []string{"hook-own", "hook-applied"} {
		tr := hookTrigger(id, signedSource("", vocabulary.RecordPath(secretKind, "example-signing")), "hookecho", true)
		_, err := ds.Put(ctx, owner, substrate.PutInput{Kind: "substrate.reamde.dev/core/trigger", ID: id, Properties: tr.Properties, Rehomed: true})
		wantRefusal(t, err, substrate.ErrForbidden, "a rehomed record")
	}
	if err := trigger("hook-theirs", "hooks/signing"); err != nil {
		t.Fatalf("a package's own secret: %v", err)
	}
	for _, enabled := range []bool{false, true} {
		if _, err := ds.Patch(ctx, installed, "substrate.reamde.dev/core/trigger", "hook-own", substrate.PatchInput{Properties: map[string]any{"enabled": enabled}}); err != nil {
			t.Fatalf("an unrelated write to a trigger that signs with the owner's secret: %v", err)
		}
	}

	_, err := ds.Delete(ctx, owner, secretKind, "example-signing", substrate.DeleteInput{})
	wantRefusal(t, err, substrate.ErrConflict, "hook-own")

	// The door reuses a resolved key for five seconds.
	save("a-new-signing-secret-of-the-provider")
	time.Sleep(5100 * time.Millisecond)
	for _, trigger := range []string{"hook-own", "hook-from"} {
		if err := send(trigger, "a-new-signing-secret-of-the-provider", `{"n":"second"}`); err != nil {
			t.Fatalf("%s after the secret was replaced: %v", trigger, err)
		}
		if err := send(trigger, hookSigningSecret, `{"n":"old"}`); err == nil {
			t.Fatalf("%s accepted the old secret", trigger)
		}
	}
}

// The history verifies and folds again to the same rows, and an export
// restores a reference that names no value.
func TestSavedSecretsVerifyRebuildAndRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, ds, _ := newDatasetWithDSN(t)
	const server = vocabulary.KindLLMMCPServer
	const material = "a-value-nobody-reads-back"
	mustPut(t, ds, owner, substrate.PutInput{Kind: server, ID: "demo", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authToken": material,
	}})
	if _, err := ds.MoveSecret(ctx, owner, substrate.SecretMove{Kind: server, ID: "demo", Property: "authToken", Secret: "example-key"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.CreateSSHKey(ctx, owner, substrate.SSHKeyCreate{Secret: "example-machine"}); err != nil {
		t.Fatal(err)
	}
	want := mustGet(t, ds, server, "demo").Properties["authTokenFrom"]
	key := mustGet(t, ds, secretKind, "example-machine").Properties["publicKey"]
	if want == nil || key == nil {
		t.Fatalf("reference %v, public key %v", want, key)
	}
	ex, err := ds.(interface {
		Export(context.Context) (substrate.Export, error)
	}).Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := ex.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf.Bytes(), []byte(material)) || bytes.Contains(buf.Bytes(), []byte("PRIVATE KEY")) {
		t.Fatal("the export carries the material")
	}

	before := foldOf(t, ds)
	if _, err := svc.(rebuilder).RebuildRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatal(err)
	}
	if after := foldOf(t, ds); !bytes.Equal(after, before) {
		t.Fatal("the rebuild folded other rows")
	}
	report, err := svc.(engine.Operator).VerifyRepository(ctx, testdb.Repository(t))
	if err != nil || !report.OK {
		t.Fatalf("verify: %+v, %v", report, err)
	}

	restored, _, _ := restoredExport(t, buf.Bytes())
	if got := mustGet(t, restored, server, "demo").Properties["authTokenFrom"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("the restored reference is %v, want %v", got, want)
	}
	if got := mustGet(t, restored, secretKind, "example-machine").Properties["publicKey"]; got != key {
		t.Fatalf("the restored public key is %v", got)
	}
	_, err = restored.Delete(ctx, owner, secretKind, "example-key", substrate.DeleteInput{})
	wantRefusal(t, err, substrate.ErrConflict, "demo")
	// A move onto a name in use lands only where the secret opens to the
	// same value.
	mustPut(t, restored, owner, substrate.PutInput{Kind: server, ID: "twin", Properties: map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authToken": material,
	}})
	if _, err := restored.MoveSecret(ctx, owner, substrate.SecretMove{Kind: server, ID: "twin", Property: "authToken", Secret: "example-key"}); err != nil {
		t.Fatalf("the restored secret does not open: %v", err)
	}
}
