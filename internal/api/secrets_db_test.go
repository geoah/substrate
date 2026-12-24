package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The owner's secrets over HTTP: a value moves out of a record, a key pair is
// made, one in use stays, and no answer or change carries a value.
func TestSecretsRoutes(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t)
	const (
		secretKind = "substrate.reamde.dev/core/secret"
		serverKind = vocabulary.KindLLMMCPServer
		material   = "a-value-no-answer-carries"
	)
	var answers strings.Builder
	call := func(method, path string, body any, want int) substrate.Record {
		t.Helper()
		rec := env.do(t, method, path, env.token, body)
		answers.WriteString(rec.Body.String())
		wantStatus(t, rec, want)
		if want >= 300 {
			return substrate.Record{}
		}
		return decodeJSON[substrate.Record](t, rec)
	}
	call(http.MethodPut, "/api/v1/"+serverKind+"/demo", map[string]any{"properties": map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authToken": material,
	}}, http.StatusCreated)

	in := map[string]any{"kind": serverKind, "id": "demo", "property": "authToken", "secret": "example-key", "displayName": "Example"}
	moved := call(http.MethodPost, "/api/v1/secrets/move", in, http.StatusOK)
	if moved.Kind != secretKind || moved.ID != "example-key" || moved.Properties["displayName"] != "Example" {
		t.Fatalf("moved to %+v", moved)
	}
	from, _ := env.get(t, serverKind, "demo").Properties["authTokenFrom"].(map[string]any)
	if from["ref"] != secretKind+"/example-key" {
		t.Fatalf("the connection refers to %v", from)
	}
	call(http.MethodPost, "/api/v1/secrets/move", in, http.StatusUnprocessableEntity)
	call(http.MethodPost, "/api/v1/secrets/move", map[string]any{"kind": serverKind, "id": "demo", "property": "authToken", "secret": "x", "value": "y"}, http.StatusBadRequest)
	call(http.MethodDelete, "/api/v1/"+secretKind+"/example-key", nil, http.StatusConflict)

	// A record that says it is somebody else's names no secret, by both doors.
	theirs := map[string]any{"rehomed": true, "properties": map[string]any{
		"url": "https://mcp.example.com/mcp", "auth": map[string]any{"type": "bearer"}, "authTokenFrom": "example-key",
	}}
	call(http.MethodPut, "/api/v1/"+serverKind+"/theirs", theirs, http.StatusForbidden)
	theirs["kind"] = serverKind
	call(http.MethodPost, "/api/v1/records", theirs, http.StatusForbidden)
	theirs["rehomed"] = false
	call(http.MethodPost, "/api/v1/records", theirs, http.StatusCreated)

	key := call(http.MethodPost, "/api/v1/secrets/ssh-key", map[string]any{"secret": "example-machine"}, http.StatusCreated)
	if line, _ := key.Properties["publicKey"].(string); !strings.HasPrefix(line, "ssh-ed25519 ") {
		t.Fatalf("publicKey = %q", line)
	}
	call(http.MethodPost, "/api/v1/secrets/ssh-key", map[string]any{"secret": "example-machine"}, http.StatusConflict)

	for _, path := range []string{"/api/v1/changes", "/api/v1/" + secretKind + "/example-machine", "/api/v1/" + secretKind + "/example-key", "/api/v1/" + serverKind + "/demo"} {
		rec := env.do(t, http.MethodGet, path, env.token, nil)
		wantStatus(t, rec, http.StatusOK)
		answers.WriteString(rec.Body.String())
	}
	if got := answers.String(); strings.Contains(got, material) || strings.Contains(got, "PRIVATE KEY") {
		t.Fatal("an answer carries a value")
	}
}
