package mcp

import "testing"

func TestQueryRequestsSelectedProperties(t *testing.T) {
	api := &fakeAPI{}
	_, failed := call(t, api, "query", `{"kind":"~/notes/note","select":["name","dueAt"]}`)
	if failed || api.got[0].Query.Get("select") != "name,dueAt" {
		t.Fatal("missing selection")
	}
}
