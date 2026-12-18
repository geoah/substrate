package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

func addExtraPerson(t *testing.T, env *dbEnv, label, role string) rolePerson {
	t.Helper()
	ctx := context.Background()
	name := testdb.RepositoryLabel(t) + label + ".example.com"
	if _, err := env.svc.Register(ctx, substrate.RegisterInput{Identity: name, Repository: name, Password: rolesPassword, SkipTOTP: true}); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	if err := env.svc.(engine.Operator).AddPerson(ctx, name, env.repository, role); err != nil {
		t.Fatalf("add %s as %s: %v", name, role, err)
	}
	minted, err := env.svc.Login(ctx, substrate.LoginInput{Identity: name, Repository: env.repository, Password: rolesPassword, Label: "session"})
	if err != nil {
		t.Fatalf("sign %s in: %v", name, err)
	}
	return rolePerson{name: name, identity: minted.Token.Identity, token: minted.Secret, tokenID: minted.Token.ID}
}

func TestScopedNeighborhoodBlocksRowGatedSeedsHiddenBridgesAndTruncatedLeak(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)

	pkg := env.repository + "/g"
	pub := pkg + "/pub"
	secret := pkg + "/secret"
	chat := env.repository + "/chat"
	allowedAgent := chat + "/allowed"
	hiddenAgent := chat + "/hidden"

	appAgentsApply(t, env,
		vocabulary.PackageManifest(pkg, 1),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "pub"}, map[string]any{
			"displayTemplate": "{name}",
			"properties": map[string]any{
				"name":   map[string]any{"type": "string"},
				"thread": map[string]any{"type": "reference", "kind": kindThread},
			},
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "secret"}, map[string]any{
			"purpose":         vocabulary.PurposeInternal,
			"displayTemplate": "{name}",
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
				"a":    map[string]any{"type": "reference", "kind": pub},
				"b":    map[string]any{"type": "reference", "kind": pub},
			},
		}),
		vocabulary.PackageManifest(chat, 1),
		vocabulary.AgentManifest(chat, "allowed", map[string]any{
			"description": "allowed agent", "prompt": "You are allowed.",
			"provider": "openai", "model": "gpt-4o",
			"permissions": map[string]any{"reads": map[string]any{"kinds": []any{pub}}},
		}),
		vocabulary.AgentManifest(chat, "hidden", map[string]any{
			"description": "hidden agent", "prompt": "You are hidden.",
			"provider": "openai", "model": "gpt-4o",
			"permissions": map[string]any{"reads": map[string]any{"kinds": []any{pub}}},
		}),
	)

	ref := func(kind, id string) map[string]any {
		return map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kind, id)}
	}
	env.put(t, kindThread, "th-allowed", map[string]any{
		"agent": ref(kindAgent, allowedAgent), "subject": "Allowed", "mode": "chat",
		"status": "ok", "provider": "openai", "model": "gpt-4o",
		"agentDepth": 0, "startedAt": "2026-04-07T00:00:00Z",
	})
	env.put(t, kindThread, "th-hidden", map[string]any{
		"agent": ref(kindAgent, hiddenAgent), "subject": "Hidden", "mode": "chat",
		"status": "ok", "provider": "openai", "model": "gpt-4o",
		"agentDepth": 0, "startedAt": "2026-04-07T00:00:00Z",
	})
	env.put(t, pub, "pub-a", map[string]any{"name": "Public A"})
	env.put(t, pub, "pub-b", map[string]any{"name": "Public B"})
	env.put(t, pub, "pub-on-allowed", map[string]any{"name": "On Allowed", "thread": ref(kindThread, "th-allowed")})
	env.put(t, pub, "pub-on-hidden", map[string]any{"name": "On Hidden", "thread": ref(kindThread, "th-hidden")})

	// 2-hop hidden bridge: pub-a <-- sec-bridge --> pub-b, plus 3 hidden links from pub-a.
	env.put(t, secret, "sec-bridge", map[string]any{
		"name": "Bridge", "a": ref(pub, "pub-a"), "b": ref(pub, "pub-b"),
	})
	env.put(t, secret, "sec-extra-1", map[string]any{"name": "Extra 1", "a": ref(pub, "pub-a")})
	env.put(t, secret, "sec-extra-2", map[string]any{"name": "Extra 2", "a": ref(pub, "pub-a")})

	app := appScopedToken(t, env, "agents:~/chat/allowed", "read:"+pub)
	nb := func(bearer string, body map[string]any) *httptest.ResponseRecorder {
		return appScopedDo(t, env, http.MethodPost, "/api/v1/neighborhood", bearer, jsonBytes(t, body), "application/json")
	}

	// 1. Row-gated seed of hidden agent's thread -> 404 (cannot traverse pub-on-hidden).
	wantStatus(t, nb(app, map[string]any{
		"seeds": []string{vocabulary.RecordPath(kindThread, "th-hidden")},
		"hops":  1,
	}), http.StatusNotFound)

	// 2. HTTP: Row-gated seed of allowed agent's thread returns 200 and never leaks pub-on-hidden or hidden threads.
	rec := nb(app, map[string]any{
		"seeds": []string{vocabulary.RecordPath(kindThread, "th-allowed")},
		"hops":  1,
	})
	wantStatus(t, rec, http.StatusOK)
	res := decodeJSON[substrate.NeighborhoodResult](t, rec)
	for _, n := range res.Nodes {
		if n.Record.ID == "th-hidden" || n.Record.ID == "pub-on-hidden" {
			t.Fatalf("allowed thread neighborhood leaked hidden node: %+v", n.Record)
		}
	}

	// Direct scopedDataset check (no Principal in ctx): validates row-gated seeds via s.Get/s.visible.
	grant, err := scope.NewGrant([]string{"agents:~/chat/allowed", "read:~/g/pub"})
	if err != nil {
		t.Fatal(err)
	}
	scoped := newScopedDataset(env.ds, grant, substrate.AppActor("notes.example.org"))
	if _, err := scoped.Neighborhood(context.Background(), substrate.NeighborhoodInput{
		Seeds: []string{vocabulary.RecordPath(kindThread, "th-hidden")},
		Hops:  1,
	}); err == nil {
		t.Fatal("scopedDataset.Neighborhood admitted hidden thread seed")
	}
	directRes, err := scoped.Neighborhood(context.Background(), substrate.NeighborhoodInput{
		Seeds: []string{vocabulary.RecordPath(kindThread, "th-allowed")},
		Hops:  1,
	})
	if err != nil {
		t.Fatalf("scopedDataset.Neighborhood on allowed thread: %v", err)
	}
	if len(directRes.Nodes) != 2 {
		t.Fatalf("direct scoped allowed thread neighborhood = %+v, want 2 nodes (th-allowed + pub-on-allowed)", directRes.Nodes)
	}

	// 3. 2-hop graph pub-a <-- sec-bridge --> pub-b with omitted kinds -> ONLY pub-a, no bridge, no pub-b.
	rec = nb(app, map[string]any{
		"seeds": []string{vocabulary.RecordPath(pub, "pub-a")},
		"hops":  2,
	})
	wantStatus(t, rec, http.StatusOK)
	res = decodeJSON[substrate.NeighborhoodResult](t, rec)
	if len(res.Nodes) != 1 || res.Nodes[0].Record.ID != "pub-a" || len(res.Edges) != 0 {
		t.Fatalf("2-hop neighborhood leaked through hidden bridge: %+v", res)
	}

	// 4. Truncated oracle: pub-a has 3 hidden secret neighbors and limit=1 -> Truncated must stay false.
	rec = nb(app, map[string]any{
		"seeds": []string{vocabulary.RecordPath(pub, "pub-a")},
		"hops":  1,
		"limit": 1,
	})
	wantStatus(t, rec, http.StatusOK)
	res = decodeJSON[substrate.NeighborhoodResult](t, rec)
	if len(res.Nodes) != 1 || res.Truncated {
		t.Fatalf("hidden neighbors caused Truncated=%v (nodes=%d), want Truncated=false", res.Truncated, len(res.Nodes))
	}

	// 5. Two viewers with their own core/device records.
	alice := addPerson(t, env, "alice", scope.RoleViewer)
	bob := addExtraPerson(t, env, "bob", scope.RoleViewer)
	wantStatus(t, env.do(t, http.MethodPut, pushDevice+alice.tokenID, alice.token, pushDeviceBody("v1.alice")), http.StatusCreated)
	wantStatus(t, env.do(t, http.MethodPut, pushDevice+bob.tokenID, bob.token, pushDeviceBody("v1.bob")), http.StatusCreated)

	// Alice passing Bob's device as seed -> 404.
	wantStatus(t, nb(alice.token, map[string]any{
		"seeds": []string{vocabulary.RecordPath(vocabulary.KindDevice, bob.tokenID)},
	}), http.StatusNotFound)
	// Alice passing kinds: [core/device] -> 403.
	wantStatus(t, nb(alice.token, map[string]any{
		"seeds": []string{vocabulary.RecordPath(vocabulary.KindDevice, alice.tokenID)},
		"kinds": []string{vocabulary.KindDevice},
	}), http.StatusForbidden)
	// Alice passing her own device as seed -> 200, never returns Bob's device.
	rec = nb(alice.token, map[string]any{
		"seeds": []string{vocabulary.RecordPath(vocabulary.KindDevice, alice.tokenID)},
		"hops":  1,
	})
	wantStatus(t, rec, http.StatusOK)
	res = decodeJSON[substrate.NeighborhoodResult](t, rec)
	if len(res.Nodes) != 1 || res.Nodes[0].Record.ID != alice.tokenID {
		t.Fatalf("alice's device neighborhood = %+v, want alice's device alone", res.Nodes)
	}
}

func TestScopedCallFunctionRefusesHostFunctions(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	note := noteKind(t, env)
	env.put(t, note, "n1", map[string]any{"name": "hello"})

	viewer := addPerson(t, env, "v", scope.RoleViewer)
	editor := addExtraPerson(t, env, "e", scope.RoleEditor)
	app := appScopedToken(t, env, "call:*", "read:"+note)

	for _, fn := range []string{vocabulary.HostFunctionQuery, vocabulary.HostFunctionNeighborhood} {
		path := callPath(fn)
		body := []byte(`{"input":{"kind":"` + note + `"}}`)
		if fn == vocabulary.HostFunctionNeighborhood {
			body = []byte(`{"input":{"seeds":["` + vocabulary.RecordPath(note, "n1") + `"]}}`)
		}
		// Admin succeeds.
		wantStatus(t, appScopedDo(t, env, http.MethodPost, path, env.token, body, "application/json"), http.StatusOK)
		// Viewer and editor are refused 403 Forbidden.
		wantStatus(t, appScopedDo(t, env, http.MethodPost, path, viewer.token, body, "application/json"), http.StatusForbidden)
		wantStatus(t, appScopedDo(t, env, http.MethodPost, path, editor.token, body, "application/json"), http.StatusForbidden)
		// Scoped app token is refused 404 Not Found.
		wantStatus(t, appScopedDo(t, env, http.MethodPost, path, app, body, "application/json"), http.StatusNotFound)
	}
}

func TestListDeclarationsCursorNeverLeaksHiddenKindIDs(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	_ = noteKind(t, env)
	viewer := addPerson(t, env, "v", scope.RoleViewer)
	filter := `{"kinds":["` + kindDeclarationRow + `"]}`

	// Collect all control kinds so we verify none appear in any cursor.
	allKinds, err := env.ds.Kinds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	hidden := map[string]bool{}
	for _, k := range allKinds {
		if k.Control != "" {
			hidden[k.Identity] = true
		}
	}
	if !hidden[vocabulary.CoreKind("token")] || !hidden[kindTrigger] {
		t.Fatalf("expected control kinds in hidden set, got %v", hidden)
	}

	for _, first := range []int{1, 2, 3} {
		after := ""
		for range 1000 {
			q := url.Values{"first": {strconv.Itoa(first)}, "filter": {filter}}
			if after != "" {
				q.Set("after", after)
			}
			rec := env.do(t, http.MethodGet, recordsPath+"?"+q.Encode(), viewer.token, nil)
			wantStatus(t, rec, http.StatusOK)
			page := decodeJSON[substrate.Page](t, rec)
			if page.Cursor == "" {
				break
			}
			if len(page.Records) == 0 {
				t.Fatalf("first=%d: empty page with non-empty cursor %q", first, page.Cursor)
			}
			raw, err := base64.RawURLEncoding.DecodeString(page.Cursor)
			if err != nil {
				t.Fatalf("decode cursor %q: %v", page.Cursor, err)
			}
			var tok struct {
				K []*string `json:"k"`
			}
			if err := json.Unmarshal(raw, &tok); err != nil {
				t.Fatalf("unmarshal cursor JSON %s: %v", raw, err)
			}
			lastID := page.Records[len(page.Records)-1].ID
			for _, recRow := range page.Records {
				if hidden[recRow.ID] {
					t.Fatalf("first=%d: page returned hidden control kind %q", first, recRow.ID)
				}
			}
			if len(tok.K) == 0 || tok.K[len(tok.K)-1] == nil || *tok.K[len(tok.K)-1] != lastID {
				t.Fatalf("first=%d: cursor id key does not match last returned record %q", first, lastID)
			}
			if hidden[*tok.K[len(tok.K)-1]] {
				t.Fatalf("first=%d: cursor leaked hidden control kind %q", first, *tok.K[len(tok.K)-1])
			}
			after = page.Cursor
		}
	}

	// Filtering declarations by a hidden control kind ID yields empty records and empty cursor.
	hiddenFilter := `{"kinds":["` + kindDeclarationRow + `"],"ids":["` + vocabulary.CoreKind("token") + `","` + kindTrigger + `"]}`
	rec := env.do(t, http.MethodGet, recordsPath+"?first=10&filter="+url.QueryEscape(hiddenFilter), viewer.token, nil)
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.Page](t, rec)
	if len(page.Records) != 0 || page.Cursor != "" {
		t.Fatalf("hidden declaration ids returned records=%d cursor=%q, want empty", len(page.Records), page.Cursor)
	}
}
