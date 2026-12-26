package api

import (
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

func TestRecordsSelectSelectOnlyRequestedProperties(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withSamples("people"))
	env.put(t, personKind, "ada", map[string]any{"name": "Ada Lovelace"})
	for _, mode := range []string{"count=1", "q=ada&mode=lexical"} {
		rec := env.do(t, http.MethodGet, recordsOf(t, personKind, mode, "select=title,absent"), env.token, nil)
		wantStatus(t, rec, http.StatusOK)
		page := decodeJSON[substrate.Page](t, rec)
		if len(page.Select) != 2 || len(page.Records) != 1 || !page.Records[0].Partial || len(page.Records[0].Properties) != 1 || page.Records[0].Properties["title"] != "Ada Lovelace" || page.Records[0].ID != "ada" {
			t.Fatalf("selection: %s", rec.Body)
		}
	}
	for _, bad := range []string{"select=", "select=name,", "select=name&select=title", "select=name.*"} {
		rec := env.do(t, http.MethodGet, recordsOf(t, personKind, bad), env.token, nil)
		wantStatus(t, rec, http.StatusBadRequest)
	}
	rec := env.do(t, http.MethodGet, recordsOf(t, personKind), env.token, nil)
	page := decodeJSON[substrate.Page](t, rec)
	if page.Select != nil || page.Records[0].Partial || page.Records[0].Properties["name"] != "Ada Lovelace" {
		t.Fatal("full read lost name")
	}
}

func TestSelectPreservesExpandedRecords(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withSamples("people"))
	member, _ := recordsStaff(t, env)
	env.put(t, personKind, "boss", map[string]any{"name": "Sam"})
	env.put(t, member, "ada", map[string]any{"name": "Ada", "manager": map[string]any{"ref": personKind + "/boss"}})
	rec := env.do(t, http.MethodGet, recordsOf(t, member, "select=title", "expand=manager"), env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.Page](t, rec)
	boss := page.Included[personKind+"/boss"]
	if len(page.Records) != 1 || !page.Records[0].Partial || page.Records[0].Properties["manager"] != nil || boss == nil || boss.Partial || boss.Properties["name"] != "Sam" {
		t.Fatalf("expanded selection: %s", rec.Body)
	}
}

func TestSelectOnComputedWindow(t *testing.T) {
	t.Parallel()
	env, _, _ := windowEnv(t)
	rec := env.do(t, http.MethodGet, windowPath("2026-07-01T00:00:00Z", "2026-07-06T00:00:00Z", "select=at"), env.token, nil)
	wantStatus(t, rec, http.StatusOK)
	page := decodeJSON[substrate.Page](t, rec)
	if len(page.Records) == 0 || !page.Records[0].Computed {
		t.Fatal("missing occurrence")
	}
	for _, row := range page.Records {
		if !row.Partial || len(row.Properties) != 1 || row.Properties["at"] == nil {
			t.Fatalf("window selection: %+v", row)
		}
	}
}
