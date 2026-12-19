package engine

import (
	"testing"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The only replacement in the shipped Contacts body is the HTTP transport.
// Check the URL and synthetic bearer after the provider has built the request.
// Unknown requests fail here, with no network fallback.
const workerPeopleResponses = `
import io

def _fixture_open(request, timeout):
    url = urllib.parse.urlsplit(request.full_url)
    if (url.scheme, url.netloc) != ("https", "people.googleapis.com"):
        raise ValueError("unexpected origin")
    if request.get_header("Authorization") != "Bearer fixture-access":
        raise ValueError("missing synthetic bearer")
    query = urllib.parse.parse_qs(url.query)
    if url.path == "/v1/contactGroups":
        body = {"contactGroups": []}
    elif url.path == "/v1/people/me/connections" and query.get("syncToken") == ["contacts-old"]:
        body = {"connections": [{"resourceName": "people/c1",
                                 "emailAddresses": [{"value": "Ada@EXAMPLE.COM"}]}],
                "nextSyncToken": "contacts-new"}
    elif url.path == "/v1/people:listDirectoryPeople" and query.get("syncToken") == ["directory-old"]:
        body = {"people": [], "nextSyncToken": "directory-new"}
    else:
        raise ValueError("unexpected People request")
    return io.BytesIO(_json.dumps(body).encode())

_OPENER.open = _fixture_open
`

// CheckWorkerSync admits the test wrapper with the provider's declarations
// so the worker grant covers the exact body invoked. The injected account
// models a previously connected account. Neither OAuth nor Google is live.
func CheckWorkerSync(t *testing.T, d substrate.Dataset) {
	t.Helper()
	ds := d.(*dataset)
	if !ds.usesFunctionWorker() {
		t.Fatal("expected an isolated worker")
	}
	const pkg = "providers.substrate.reamde.dev/google"
	const syncContacts = pkg + "/synccontacts"
	docs, _ := shippedDocuments(t, pkg)
	wrapped := false
	for _, doc := range docs {
		if doc["kind"] == kindFunction && doc["metadata"].(map[string]any)["id"] == syncContacts {
			data := doc["data"].(map[string]any)
			data["source"] = data["source"].(string) + workerPeopleResponses
			wrapped = true
		}
	}
	if !wrapped {
		t.Fatal("missing Google Contacts sync body")
	}
	ctx := t.Context()
	actor := substrate.BundleActor(vocabulary.SplitPackageRef(pkg))
	if _, err := ds.InstallBundleClosure(ctx, actor, docs, nil, substrate.BundleInstall{Published: true}); err != nil {
		t.Fatal(err)
	}
	fn, err := ds.registry().ResolveFunction(syncContacts)
	if err != nil {
		t.Fatal(err)
	}
	const account = "fixture-account"
	in := runner.Input{Mode: runner.ModeSchedule, Config: map[string]any{
		"accounts": []any{map[string]any{
			"id": account, "kind": pkg + "/account", "token": "fixture-access",
			"properties": map[string]any{
				"enabledContacts": true, "contactsSyncToken": "contacts-old", "contactsDirectorySyncToken": "directory-old",
			},
		}},
	}}
	effects, _, more, _, err := ds.runCallableRaw(ctx, fn, in)
	if err != nil || more == nil || len(effects) != 2 {
		t.Fatalf("connections page: %d effects, continuation %t, %v", len(effects), more != nil, err)
	}
	address, contact := effects[0], effects[1]
	if address.Action != effectPut || address.Type != pkg+"/emailaddress" || address.Properties["address"] != "Ada@example.com" ||
		contact.Action != effectPut || contact.Type != pkg+"/contact" || contact.Properties["resourceName"] != "people/c1" ||
		address.Properties["account"] != account || contact.Properties["account"] != account {
		t.Fatal("connections page did not produce the contact and its normalized address for the account")
	}
	// Only the completed directory walk may advance either stream's token.
	in.Resume = more.Cursor
	effects, _, more, _, err = ds.runCallableRaw(ctx, fn, in)
	if err != nil || more != nil || len(effects) != 1 {
		t.Fatalf("directory page: %d effects, continuation %t, %v", len(effects), more != nil, err)
	}
	stamp := effects[0]
	if stamp.Action != effectPatch || stamp.Type != pkg+"/account" || stamp.ID != account ||
		stamp.Properties["contactsSyncState"] != "ok" || stamp.Properties["contactsSyncToken"] != "contacts-new" ||
		stamp.Properties["contactsDirectorySyncToken"] != "directory-new" {
		t.Fatal("completed sync did not advance both cursors on the expected account")
	}
}
