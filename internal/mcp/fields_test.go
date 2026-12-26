package mcp

import "testing"

func TestQueryRequestsSelectedProperties(t *testing.T) {
	api := &fakeAPI{}
	_, failed := call(t, api, "query", `{"kind":"~/notes/note","select":["name","dueAt"]}`)
	if failed || api.got[0].Query.Get("select") != "name,dueAt" {
		t.Fatal("missing selection")
	}
}

func TestQueryRequestsPassages(t *testing.T) {
	api := &fakeAPI{}
	_, failed := call(t, api, "query", `{"kind":"~/notes/note","q":"example","select":["title"],"passages":"selected"}`)
	if failed || api.got[0].Query.Get("passages") != "1" {
		t.Fatal("missing passages")
	}
}
