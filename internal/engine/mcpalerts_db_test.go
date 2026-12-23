package engine

// The alert of an MCP connection that stopped working (mcpalerts.go), and the
// end of asking for a sign-in that the provider has ended.

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type testConnection struct {
	ds  *dataset
	ref eref
}

func openConnection(t *testing.T, auth map[string]any) *testConnection {
	t.Helper()
	c := &testConnection{ds: openInternalDataset(t), ref: eref{Kind: vocabulary.KindLLMMCPServer, ID: "mail"}}
	c.ds.svc.mcpHTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}
	mustPutInternal(t, c.ds, substrate.PutInput{Kind: c.ref.Kind, ID: c.ref.ID, Properties: map[string]any{
		"label": "Mail", "url": "https://mcp.example.com/mcp", "refreshMinutes": 5, "auth": auth,
	}})
	return c
}

func (c *testConnection) set(t *testing.T, props map[string]any) {
	t.Helper()
	if err := c.ds.patchTestMCPServer(t.Context(), c.ref, props); err != nil {
		t.Fatal(err)
	}
}

// pass runs the refresh that settles the alerts and returns this connection's.
func (c *testConnection) pass(t *testing.T) *erow {
	t.Helper()
	if _, err := c.ds.RefreshMCPServers(t.Context()); err != nil {
		t.Fatal(err)
	}
	row, err := c.ds.loadRowDB(t.Context(), eref{Kind: kindAlert, ID: alertKeyConnection + c.ref.ID})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func alertStands(row *erow) string {
	if row == nil {
		return "none"
	}
	n, _ := alertCount(row.Props["count"])
	return propString(row, "state") + map[bool]string{true: ", known", false: ""}[n > 0]
}

func TestAConnectionThatLostItsSignInHasOneAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, map[string]any{"type": "oauth2"})
	read := nowUTC()
	works := map[string]any{"status": mcpStatusConnected, "discoveredAt": read.Format(time.RFC3339Nano), "lastError": nil}
	lost := map[string]any{"status": mcpStatusAuthorizing, "lastError": "the provider ended the sign-in"}
	expect := func(props map[string]any, want, why string) *erow {
		t.Helper()
		if props != nil {
			c.set(t, props)
		}
		alert := c.pass(t)
		if got := alertStands(alert); got != want {
			t.Fatalf("%s: the alert is %q, want %q", why, got, want)
		}
		return alert
	}

	expect(nil, "none", "a new connection")
	expect(lost, "none", "a connection still being set up")
	expect(works, "none", "a connection that works")
	alert := expect(lost, "open, known", "a lost sign-in")
	row, err := c.ds.loadRowDB(t.Context(), c.ref)
	if err != nil {
		t.Fatal(err)
	}
	if alert.Props["summary"] != `Connection "Mail" needs its sign-in again` || alert.Props["level"] != alertLevelError ||
		alert.Props["firstSeenAt"] != row.UpdatedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("the alert reads %v", alert.Props)
	}
	for _, want := range []string{"the provider ended the sign-in\n", "Connect it again under Providers", read.Format("2006-01-02 at 15:04 UTC")} {
		if !strings.Contains(propString(alert, "detail"), want) {
			t.Fatalf("the detail %q lacks %q", alert.Props["detail"], want)
		}
	}
	if about := mcpAnySlice(alert.Props["about"]); len(about) != 1 || vocabulary.ReferentID(about[0], "") != vocabulary.RecordPath(c.ref.Kind, c.ref.ID) {
		t.Fatalf("the alert is about %v", alert.Props["about"])
	}
	if again := expect(nil, "open, known", "a second pass"); again.Version != alert.Version {
		t.Fatal("a pass with nothing new wrote the alert again")
	}

	expect(works, "resolved", "a new sign-in")
	alert = expect(lost, "open, known", "a sign-in lost again")
	if _, err := c.ds.Patch(t.Context(), substrate.ActorPerson, kindAlert, alert.ID, substrate.PatchInput{
		IfVersion: &alert.Version, Properties: map[string]any{"state": alertStateResolved},
	}); err != nil {
		t.Fatal(err)
	}
	dismissed := expect(nil, "resolved, known", "an alert resolved by hand")
	if again := expect(nil, "resolved, known", "the pass after that"); again.Version != dismissed.Version {
		t.Fatal("a pass wrote an alert that the owner had resolved")
	}
	expect(works, "resolved", "a new sign-in after that")
	expect(lost, "open, known", "a sign-in lost a third time")

	expect(map[string]any{"enabled": false}, "resolved", "a connection switched off")
	expect(map[string]any{"enabled": true}, "open, known", "a connection switched on again")
	if _, err := c.ds.Delete(t.Context(), substrate.ActorPerson, c.ref.Kind, c.ref.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	expect(nil, "resolved", "a deleted connection")
}

func TestAConnectionThatKeepsFailingHasAnAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, map[string]any{"type": "none"})
	failing := func(since time.Duration) map[string]any {
		return map[string]any{
			"status": mcpStatusError, "lastError": "connection refused",
			"discoveredAt": nowUTC().Add(-5*time.Minute - since).Format(time.RFC3339Nano),
		}
	}
	c.set(t, failing(DefaultHealthFailingAfter-time.Minute))
	if alert := c.pass(t); alert != nil {
		t.Fatalf("an alert after less than the failing window: %v", alert.Props)
	}
	c.set(t, failing(DefaultHealthFailingAfter+time.Minute))
	alert := c.pass(t)
	if alertStands(alert) != "open, known" || alert.Props["summary"] != `Connection "Mail" has stopped working` ||
		!strings.Contains(propString(alert, "detail"), "Check it under Providers") {
		t.Fatalf("no alert past the failing window: %s", alertStands(alert))
	}

	// The same connection failing in another way is news, also to an owner who
	// resolved the first alert.
	row, err := c.ds.loadRowDB(t.Context(), c.ref)
	if err != nil {
		t.Fatal(err)
	}
	if raise, clears := c.ds.connectionAlertDue(row, alert, nowUTC()); raise != nil || clears {
		t.Fatal("a write is due although nothing changed")
	}
	row.Props["status"] = mcpStatusAuthorizing
	for _, state := range []string{alertStateOpen, alertStateResolved} {
		alert.Props["state"] = state
		if raise, _ := c.ds.connectionAlertDue(row, alert, nowUTC()); raise == nil || raise.summary != `Connection "Mail" needs its sign-in again` {
			t.Fatalf("an alert that is %s hides that the sign-in was lost", state)
		}
	}

	// What stands under the lock decides, not the row a pass read before it.
	c.set(t, map[string]any{"status": mcpStatusConnected, "lastError": nil, "discoveredAt": nowUTC().Format(time.RFC3339Nano)})
	c.pass(t)
	if err := c.ds.settleConnectionAlert(t.Context(), c.ref.ID, row); err != nil {
		t.Fatal(err)
	}
	if after, err := c.ds.loadRowDB(t.Context(), eref{Kind: kindAlert, ID: alert.ID}); err != nil || alertStands(after) != "resolved" {
		t.Fatalf("a row read before the connection worked again left the alert %s, %v", alertStands(after), err)
	}
}

func TestARefusedSignInIsNotAskedForAgain(t *testing.T) {
	t.Parallel()
	c := openConnection(t, map[string]any{"type": "oauth2", "oauth": map[string]any{"clientId": "app"}})
	asked, status, body := 0, http.StatusServiceUnavailable, `{}`
	c.ds.svc.oauth = &oauthflow.Client{
		StateKey: []byte("test-refused-sign-in"), CallbackURL: "https://substrate.example/callback",
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			asked++
			return &http.Response{
				StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(body)),
			}, nil
		})},
	}
	c.set(t, map[string]any{
		"status": mcpStatusConnected, "discoveredAt": nowUTC().Format(time.RFC3339Nano),
		"oauthAccessToken": "access", "oauthRefreshToken": "refresh",
		"oauthSession": map[string]any{
			"authorizeURL": "https://auth.example.com/authorize", "tokenURL": "https://auth.example.com/token",
			"expiresAt": nowUTC().Add(-time.Minute).Format(time.RFC3339Nano),
		},
	})
	refresh := func(wantAsked int, wantStatus string, kept bool) {
		t.Helper()
		before := asked
		if _, err := c.ds.refreshMCPOAuthTokens(t.Context()); err != nil {
			t.Fatal(err)
		}
		row, err := c.ds.loadRowDB(t.Context(), c.ref)
		if err != nil {
			t.Fatal(err)
		}
		if asked-before != wantAsked || propString(row, "status") != wantStatus || (propString(row, "oauthRefreshToken") != "") != kept {
			t.Fatalf("asked %d times, status %s, token kept: %v; want %d, %s, %v", asked-before, propString(row, "status"),
				propString(row, "oauthRefreshToken") != "", wantAsked, wantStatus, kept)
		}
	}
	refresh(1, mcpStatusError, true)
	refresh(1, mcpStatusError, true)
	status, body = http.StatusBadRequest, `{"error":"invalid_grant"}`
	refresh(1, mcpStatusAuthorizing, false)
	refresh(0, mcpStatusAuthorizing, false)
	if alert := c.pass(t); alertStands(alert) != "open, known" || !strings.Contains(propString(alert, "detail"), "invalid_grant") {
		t.Fatalf("the refusal has no alert that names it: %s", alertStands(alert))
	}
}
