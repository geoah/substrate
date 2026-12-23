package engine

// The alert of an MCP connection that stopped working (mcpalerts.go), and the
// end of asking for a sign-in that the provider has ended.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	answersNot   = "is down"
	answersNo    = "refuses"
	authorizeURL = "https://auth.example.com/authorize"
	tokenURL     = "https://auth.example.com/token"
)

var signsIn = map[string]any{"type": "oauth2", "oauth": map[string]any{
	"clientId": "app", "authorizeURL": authorizeURL, "tokenURL": tokenURL,
}}

// testConnection is one connection to a made-up mail server. How that and the
// provider's token endpoint answer is a test's to set: "" answers well.
type testConnection struct {
	ds                *dataset
	ref               eref
	server, provider  string
	tried, askedToken int
}

func openConnection(t *testing.T, ds *dataset, auth map[string]any) *testConnection {
	t.Helper()
	c := &testConnection{ds: ds, ref: eref{Kind: vocabulary.KindLLMMCPServer, ID: "mail"}}
	answer := func(status int, body string) (*http.Response, error) {
		return &http.Response{
			StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)),
		}, nil
	}
	ds.svc.mcpHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		c.tried++
		switch c.server {
		case answersNot:
			return nil, errors.New("connection refused")
		case answersNo:
			return answer(http.StatusUnauthorized, `{}`)
		}
		var req struct {
			ID any `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		return answer(http.StatusOK, toolJSON(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
			"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "tools": []any{},
		}}))
	})}
	ds.svc.oauth = &oauthflow.Client{
		StateKey: []byte("test-connection-alerts"), CallbackURL: "https://substrate.example/callback",
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			c.askedToken++
			switch c.provider {
			case answersNot:
				return answer(http.StatusServiceUnavailable, `{}`)
			case answersNo:
				return answer(http.StatusBadRequest, `{"error":"invalid_grant"}`)
			}
			return answer(http.StatusOK, `{"access_token":"a-new-one","refresh_token":"the-next","token_type":"Bearer","expires_in":3600}`)
		})},
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: c.ref.Kind, ID: c.ref.ID, Properties: map[string]any{
		"label": "Mail", "url": "https://mcp.example.com/mcp", "refreshMinutes": 5, "auth": auth,
	}})
	return c
}

// set writes the connection's state as the engine does.
func (c *testConnection) set(t *testing.T, props map[string]any) {
	t.Helper()
	if err := c.ds.inTx(t.Context(), substrate.ActorSystem, true, func(tx *txn) error {
		_, err := tx.patch(c.ref, substrate.PatchInput{Properties: props})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func ago(d time.Duration) string { return nowUTC().Add(-d).Format(time.RFC3339Nano) }

// signIn leaves the connection as a finished sign-in does, with a token that
// lasts an hour.
func (c *testConnection) signIn(t *testing.T) {
	t.Helper()
	c.set(t, map[string]any{
		"status": mcpStatusConnected, "lastError": nil, "discoveredAt": nil,
		"oauthAccessToken": "access", "oauthRefreshToken": "refresh",
		"oauthSession": map[string]any{"authorizeURL": authorizeURL, "tokenURL": tokenURL, "expiresAt": ago(-time.Hour)},
	})
}

// consents gives the connection a new sign-in, as the owner does. It needs a
// repository of openOAuthServer.
func (c *testConnection) consents(t *testing.T) {
	t.Helper()
	session, err := enginetest.OAuthSession(c.ds)
	if err != nil {
		t.Fatal(err)
	}
	start, err := c.ds.StartMCPOAuth(session, substrate.ActorPerson, c.ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(start.AuthorizeURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enginetest.ConfirmOAuth(session, c.ds.svc, c.ds, link.Query().Get("state"), "a-code"); err != nil {
		t.Fatal(err)
	}
}

// expires leaves the connection with a token that has run out.
func (c *testConnection) expires(t *testing.T) {
	t.Helper()
	c.set(t, map[string]any{"oauthSession": map[string]any{
		"authorizeURL": authorizeURL, "tokenURL": tokenURL, "expiresAt": ago(time.Minute),
	}})
}

func (c *testConnection) row(t *testing.T) *erow {
	t.Helper()
	row, err := c.ds.loadRowDB(t.Context(), c.ref)
	if err != nil || row == nil {
		t.Fatalf("read the connection: %v, %v", row, err)
	}
	return row
}

// pass does what the server does once a minute, and checks how the
// connection's alert then stands.
func (c *testConnection) pass(t *testing.T, want, why string) *erow {
	t.Helper()
	if _, err := c.ds.RefreshOAuthTokens(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ds.RefreshMCPServers(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c.stands(t, want, why)
}

// stands checks the connection's alert as it is: "known" is one the engine
// counts as told.
func (c *testConnection) stands(t *testing.T, want, why string) *erow {
	t.Helper()
	alert, err := c.ds.loadRowDB(t.Context(), eref{Kind: kindAlert, ID: alertKeyConnection + c.ref.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := "none"
	if alert != nil && alert.DeletedAt == nil {
		got = propString(alert, "state")
		if n, _ := alertCount(alert.Props["count"]); n > 0 {
			got += ", known"
		}
	}
	if got != want {
		row := c.row(t)
		t.Fatalf("%s: the alert is %q, want %q (status %s, failing since %q, %s)", why, got, want,
			propString(row, "status"), propString(row, "failingSince"), propString(row, "lastError"))
	}
	return alert
}

// quiet is a pass that has nothing to say about an alert that stands.
func (c *testConnection) quiet(t *testing.T, alert *erow, want, why string) {
	t.Helper()
	if again := c.pass(t, want, why); again.Version != alert.Version {
		t.Fatalf("%s: the alert was written again: %v", why, again.Props)
	}
}

func (c *testConnection) resolvedByHand(t *testing.T, alert *erow) *erow {
	t.Helper()
	if _, err := c.ds.Patch(t.Context(), substrate.ActorPerson, kindAlert, alert.ID, substrate.PatchInput{
		IfVersion: &alert.Version, Properties: map[string]any{"state": alertStateResolved},
	}); err != nil {
		t.Fatal(err)
	}
	return c.pass(t, "resolved, known", "an alert resolved by hand")
}

func TestAConnectionThatLostItsSignInHasOneAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openInternalDataset(t), signsIn)
	c.pass(t, "none", "a new connection")
	c.server = answersNo
	c.signIn(t)
	c.pass(t, "none", "a first sign-in that the server refuses")
	c.server = ""
	c.signIn(t)
	c.pass(t, "none", "a connection that works")

	// lost is a sign-in that the server no longer takes at the next refresh.
	lost := func(why string) *erow {
		t.Helper()
		c.server = answersNo
		c.set(t, map[string]any{"discoveredAt": ago(time.Hour)})
		return c.pass(t, "open, known", why)
	}
	alert := lost("a lost sign-in")
	row := c.row(t)
	since, err := time.Parse(time.RFC3339Nano, propString(row, "failingSince"))
	if err != nil {
		t.Fatalf("a connection that stopped does not say when: %v", err)
	}
	if alert.Props["summary"] != `Connection "Mail" needs its sign-in again` || alert.Props["level"] != alertLevelError ||
		alert.Props["firstSeenAt"] != row.Props["failingSince"] {
		t.Fatalf("the alert reads %v", alert.Props)
	}
	for _, want := range []string{"server answered 401\n", "Connect it again under Providers", "failing since " + since.Format("2006-01-02 at 15:04 UTC")} {
		if !strings.Contains(propString(alert, "detail"), want) {
			t.Fatalf("the detail %q lacks %q", alert.Props["detail"], want)
		}
	}
	if about := mcpAnySlice(alert.Props["about"]); len(about) != 1 || vocabulary.ReferentID(about[0], "") != vocabulary.RecordPath(c.ref.Kind, c.ref.ID) {
		t.Fatalf("the alert is about %v", alert.Props["about"])
	}
	c.quiet(t, alert, "open, known", "a second pass")

	c.server = ""
	c.signIn(t)
	c.pass(t, "resolved", "a new sign-in that the server takes")
	if since := c.row(t).Props["failingSince"]; since != nil {
		t.Fatalf("a connection that works is failing since %v", since)
	}

	dismissed := c.resolvedByHand(t, lost("a sign-in lost again"))
	c.quiet(t, dismissed, "resolved, known", "the pass after that")
	mustPatchInternal(t, c.ds, c.ref.Kind, c.ref.ID, map[string]any{"label": "Post"})
	c.quiet(t, dismissed, "resolved, known", "a connection given another name")
	c.server = ""
	c.signIn(t)
	c.pass(t, "resolved", "a new sign-in after that")
	lost("a sign-in lost a third time")

	mustPatchInternal(t, c.ds, c.ref.Kind, c.ref.ID, map[string]any{"enabled": false})
	c.pass(t, "resolved", "a connection switched off")
	mustPatchInternal(t, c.ds, c.ref.Kind, c.ref.ID, map[string]any{"enabled": true})
	again := c.pass(t, "open, known", "a connection switched on again")
	remove := func(kind, id string) {
		t.Helper()
		if _, err := c.ds.Delete(t.Context(), substrate.ActorPerson, kind, id, substrate.DeleteInput{}); err != nil {
			t.Fatal(err)
		}
	}
	remove(kindAlert, again.ID)
	c.pass(t, "open, known", "an alert deleted while the sign-in is lost")
	remove(c.ref.Kind, c.ref.ID)
	c.pass(t, "resolved", "a deleted connection")
}

func TestAConnectionThatKeepsFailingHasAnAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openInternalDataset(t), map[string]any{"type": "none"})
	c.pass(t, "none", "a connection that works")
	c.set(t, map[string]any{"discoveredAt": ago(time.Hour)})
	c.pass(t, "none", "its next refresh")
	if since := c.row(t).Props["failingSince"]; since != nil {
		t.Fatalf("a connection that works is failing since %v", since)
	}

	// It counts from the failure, not from the refresh before it, which may be
	// long ago where this server was off.
	c.server = answersNot
	c.set(t, map[string]any{"discoveredAt": ago(30 * 24 * time.Hour)})
	c.pass(t, "none", "a first failure")
	since := propString(c.row(t), "failingSince")
	c.set(t, map[string]any{"discoveredAt": ago(0)})
	tried := c.tried
	c.pass(t, "none", "a second failure")
	if c.tried == tried {
		t.Fatal("a connection that fails waits for its next refresh")
	}
	if now := propString(c.row(t), "failingSince"); since == "" || now != since {
		t.Fatalf("failing since %q, then since %q", since, now)
	}
	c.set(t, map[string]any{"failingSince": ago(DefaultHealthFailingAfter - time.Minute)})
	c.pass(t, "none", "less than the failing window")
	c.set(t, map[string]any{"failingSince": ago(DefaultHealthFailingAfter + time.Minute)})
	alert := c.pass(t, "open, known", "more than the failing window")
	if alert.Props["summary"] != `Connection "Mail" has stopped working` || !strings.Contains(propString(alert, "detail"), "Check it under Providers") {
		t.Fatalf("the alert reads %v", alert.Props)
	}
	c.quiet(t, alert, "open, known", "a pass after that")

	// A pass that ran out of time before it tried a connection again leaves its
	// alert alone, though the connection holds a new token.
	row := c.row(t)
	row.Props["status"] = mcpStatusConnected
	if raise, clears := c.ds.connectionAlertDue(row, alert, nowUTC()); raise != nil || clears {
		t.Fatalf("a connection that was not tried again: raises %v, clears %v", raise, clears)
	}
	// The same connection failing in another way is news, also to an owner who
	// resolved the first alert.
	row.Props["status"] = mcpStatusAuthorizing
	for _, state := range []string{alertStateOpen, alertStateResolved} {
		alert.Props["state"] = state
		if raise, _ := c.ds.connectionAlertDue(row, alert, nowUTC()); raise == nil || raise.summary != `Connection "Mail" needs its sign-in again` {
			t.Fatalf("an alert that is %s hides that the sign-in was lost", state)
		}
	}

	// What stands under the lock decides, not the row a pass read before it.
	c.server = ""
	c.pass(t, "resolved", "a connection that works again")
	if err := c.ds.settleConnectionAlert(t.Context(), c.ref.ID, row); err != nil {
		t.Fatal(err)
	}
	c.stands(t, "resolved", "a decision on a row that was read before that")

	// Another server is one still being set up.
	c.server = answersNot
	c.set(t, map[string]any{"discoveredAt": ago(time.Hour)})
	c.pass(t, "resolved", "a failure after that")
	c.set(t, map[string]any{"failingSince": ago(DefaultHealthFailingAfter + time.Minute)})
	c.pass(t, "open, known", "one that lasts")
	mustPatchInternal(t, c.ds, c.ref.Kind, c.ref.ID, map[string]any{"url": "https://mcp.example.org/mcp"})
	c.pass(t, "resolved", "a connection that leads elsewhere")
}

// A provider that hands out a new token says nothing about the server the
// token is for.
func TestANewTokenDoesNotSettleAConnectionsAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openInternalDataset(t), signsIn)
	c.signIn(t)
	c.pass(t, "none", "a connection that works")
	c.server = answersNot
	c.set(t, map[string]any{"discoveredAt": ago(time.Hour)})
	renewed := func(alert *erow, want, why string) *erow {
		t.Helper()
		asked := c.askedToken
		session, _ := c.row(t).Props["oauthSession"].(map[string]any)
		session["expiresAt"] = ago(time.Minute)
		c.set(t, map[string]any{"oauthSession": session})
		if alert != nil {
			c.quiet(t, alert, want, why)
		} else {
			alert = c.pass(t, want, why)
		}
		if c.askedToken == asked {
			t.Fatalf("%s: the token was not renewed", why)
		}
		return alert
	}
	renewed(nil, "none", "a first failure")
	c.set(t, map[string]any{"failingSince": ago(DefaultHealthFailingAfter + time.Minute)})
	alert := renewed(nil, "open, known", "a failure that lasts through every new token")
	renewed(alert, "open, known", "one more new token")
	dismissed := c.resolvedByHand(t, alert)
	renewed(dismissed, "resolved, known", "a new token after the owner resolved it")
	renewed(dismissed, "resolved, known", "one more after that")
	if since := propString(c.row(t), "failingSince"); since == "" {
		t.Fatal("a new token took away since when the connection fails")
	}

	// With a token that still lasts, only the server is asked again.
	c.server = ""
	asked := c.askedToken
	c.pass(t, "resolved", "a server that is back")
	if c.askedToken != asked {
		t.Fatal("a token that still lasts was renewed")
	}
	// Where the token pass did not get to a token that ran out, the pass over
	// the servers renews it.
	c.expires(t)
	c.set(t, map[string]any{"discoveredAt": ago(time.Hour)})
	tried := c.tried
	if _, err := c.ds.RefreshMCPServers(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.askedToken != asked+1 || c.tried == tried {
		t.Fatalf("the pass over the servers asked for %d tokens and tried the server %d times", c.askedToken-asked, c.tried-tried)
	}
}

// A sign-in without a refresh token has nothing to renew. Its server says
// whether it still takes the token.
func TestAConnectionWithoutARefreshTokenIsTriedAgain(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openInternalDataset(t), signsIn)
	c.signIn(t)
	c.set(t, map[string]any{"oauthRefreshToken": nil})
	c.expires(t)
	c.pass(t, "none", "a connection that works")
	c.server = answersNot
	c.set(t, map[string]any{"discoveredAt": ago(time.Hour)})
	c.pass(t, "none", "a server that is down")
	c.server = ""
	c.pass(t, "none", "a server that is back")
	if row := c.row(t); propString(row, "status") != mcpStatusConnected || c.askedToken != 0 {
		t.Fatalf("it is %s, and the provider was asked %d times", propString(row, "status"), c.askedToken)
	}
}

// Nor does a sign-in, until the server takes it.
func TestASignInAloneDoesNotSettleAConnectionsAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openOAuthServer(t), signsIn)
	c.signIn(t)
	c.pass(t, "none", "a connection that works")
	c.provider = answersNo
	c.expires(t)
	alert := c.pass(t, "open, known", "a sign-in that the provider ended")
	since := propString(c.row(t), "failingSince")

	c.provider = ""
	c.server = answersNo
	c.consents(t)
	c.quiet(t, alert, "open, known", "a new sign-in that the server refuses")
	if row := c.row(t); since == "" || propString(row, "failingSince") != since || propString(row, "status") != mcpStatusAuthorizing {
		t.Fatalf("after that it is %s, failing since %q, want since %q", propString(row, "status"), propString(row, "failingSince"), since)
	}
	// It is broken still, in another way. The alert says so once
	// alertRepeatInterval has passed.
	c.server = answersNot
	c.consents(t)
	c.quiet(t, alert, "open, known", "a new sign-in while the server is down")
	if raise, _ := c.ds.connectionAlertDue(c.row(t), alert, nowUTC()); raise == nil || raise.summary != `Connection "Mail" has stopped working` {
		t.Fatalf("the alert is to be raised as %+v", raise)
	}
	c.server = ""
	c.consents(t)
	c.pass(t, "resolved", "a new sign-in that the server takes")
	if since := c.row(t).Props["failingSince"]; since != nil {
		t.Fatalf("a connection that works is failing since %v", since)
	}
}

// A new sign-in clears when the connection last worked, and with it what tells
// a connection that stopped from one still being set up.
func TestAConnectionSignedInAgainCanStopWorking(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openOAuthServer(t), signsIn)
	c.server = answersNot
	c.consents(t)
	c.pass(t, "none", "a first sign-in while the server is down")
	if since := c.row(t).Props["failingSince"]; since != nil {
		t.Fatalf("a connection that has never worked is failing since %v", since)
	}
	c.server = ""
	c.consents(t)
	c.pass(t, "none", "a connection that works")

	c.server = answersNot
	c.consents(t)
	c.pass(t, "none", "a new sign-in while the server is down")
	if since := propString(c.row(t), "failingSince"); since == "" {
		t.Fatal("a connection that worked before its new sign-in does not say since when it fails")
	}
	c.set(t, map[string]any{"failingSince": ago(DefaultHealthFailingAfter + time.Minute)})
	c.pass(t, "open, known", "a server that stays down")
}

func TestARefusedSignInIsNotAskedForAgain(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openInternalDataset(t), signsIn)
	c.signIn(t)
	c.pass(t, "none", "a connection that works")
	c.expires(t)
	refresh := func(wantAsked int, wantStatus string, kept bool) {
		t.Helper()
		before := c.askedToken
		if _, err := c.ds.refreshMCPOAuthTokens(t.Context()); err != nil {
			t.Fatal(err)
		}
		row := c.row(t)
		if asked := c.askedToken - before; asked != wantAsked || propString(row, "status") != wantStatus || (propString(row, "oauthRefreshToken") != "") != kept {
			t.Fatalf("asked %d times, status %s, token kept: %v; want %d, %s, %v", asked, propString(row, "status"),
				propString(row, "oauthRefreshToken") != "", wantAsked, wantStatus, kept)
		}
	}
	c.provider = answersNot
	refresh(1, mcpStatusError, true)
	refresh(1, mcpStatusError, true)
	// A provider that is down has not ended the sign-in. It is asked once in
	// each pass, not by both halves of it.
	asked := c.askedToken
	c.pass(t, "none", "a provider that is down")
	if n := c.askedToken - asked; n != 1 {
		t.Fatalf("a pass asked the provider %d times", n)
	}
	if row := c.row(t); propString(row, "status") != mcpStatusError || propString(row, "failingSince") == "" {
		t.Fatalf("a refresh while the provider is down left it %s, failing since %q", propString(row, "status"), propString(row, "failingSince"))
	}
	c.provider = ""
	c.pass(t, "none", "a provider that answers again")
	if row := c.row(t); propString(row, "status") != mcpStatusConnected || propString(row, "failingSince") != "" {
		t.Fatalf("a refresh with the provider back left it %s, failing since %q", propString(row, "status"), propString(row, "failingSince"))
	}
	c.expires(t)
	c.provider = answersNo
	refresh(1, mcpStatusAuthorizing, false)
	refresh(0, mcpStatusAuthorizing, false)
	alert := c.pass(t, "open, known", "a sign-in that the provider ended")
	if !strings.Contains(propString(alert, "detail"), "invalid_grant") {
		t.Fatalf("the alert does not name the refusal: %v", alert.Props["detail"])
	}

	// A refresh by hand learns the same.
	c.signIn(t)
	c.expires(t)
	for _, tt := range []struct{ provider, status, says string }{
		{answersNot, mcpStatusError, "503"},
		{answersNo, mcpStatusAuthorizing, "invalid_grant"},
	} {
		c.provider = tt.provider
		res, err := c.ds.RefreshMCPServer(t.Context(), substrate.ActorPerson, c.ref.ID)
		if err != nil {
			t.Fatal(err)
		}
		if status := propString(c.row(t), "status"); res.Status != tt.status || status != res.Status || !strings.Contains(res.LastError, tt.says) {
			t.Fatalf("a refresh by hand answered %+v and left the connection %s, want %s", res, status, tt.status)
		}
	}
}

func TestASignInThatAnOlderServerLostHasAnAlert(t *testing.T) {
	t.Parallel()
	c := openConnection(t, openOAuthServer(t), signsIn)
	c.set(t, map[string]any{"status": mcpStatusAuthorizing, "discoveredAt": ago(48 * time.Hour), "lastError": "the provider ended the sign-in"})
	since := c.row(t).UpdatedAt.UTC().Format(time.RFC3339Nano)
	alert := c.pass(t, "open, known", "a sign-in lost before this was kept")
	if alert.Props["firstSeenAt"] != since {
		t.Fatalf("the alert was first seen at %v, want %v", alert.Props["firstSeenAt"], since)
	}
	c.server = answersNot
	c.consents(t)
	c.pass(t, "open, known", "a new sign-in while the server is down")
	if kept := propString(c.row(t), "failingSince"); kept != since {
		t.Fatalf("failing since %q, want %q", kept, since)
	}
}
