package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientDocument(t *testing.T) {
	const template = `{"client_id":"https://apps.invalid/client.json","redirect_uris":["https://apps.invalid/"]}`
	for _, site := range []string{
		"", "http://apps.example.org/", "https://apps.example.org",
		"https://apps.example.org/sub/", "https://user@apps.example.org/",
		"https://apps.example.org/?query", "https://apps.example.org/#fragment",
	} {
		if _, err := clientDocument(site, []byte(template)); err == nil {
			t.Errorf("accepted %q", site)
		}
	}
	client, err := clientDocument("https://apps.example.org:8443/", []byte(template))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://proxy/client.json", nil)
	req.Header.Set("X-Forwarded-Host", "other.example.org")
	rec := httptest.NewRecorder()
	handler(client).ServeHTTP(rec, req)
	const want = `{"client_id":"https://apps.example.org:8443/client.json","redirect_uris":["https://apps.example.org:8443/"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != want || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("client document: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
}
