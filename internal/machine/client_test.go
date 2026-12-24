package machine

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type toServer struct{ *httptest.Server }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host = strings.TrimPrefix(s.URL, "http://")
	return http.DefaultTransport.RoundTrip(r)
}

func TestTheAgentsClient(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.EscapedPath())
		switch {
		case r.URL.Path == PathInfo:
			_, _ = io.WriteString(w, `{"protocol":1,"hostname":"builder"}`)
		case r.Method == http.MethodPut:
			if r.Header.Get(VariablesHeader) != "held" {
				t.Error("the preparation's header is missing")
			}
			_, _ = io.WriteString(w, `{"id":"a","state":"preparing"}`)
		case r.Method == http.MethodDelete:
			http.Error(w, `{"error":"two drafts are open"}`, http.StatusConflict)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer server.Close()
	c := Client{Link: toServer{server}}
	if info, err := c.Info(t.Context()); err != nil || info.Hostname != "builder" {
		t.Fatalf("info: %+v, %v", info, err)
	}
	if status, err := c.Put(t.Context(), "a", Environment{Runtime: RuntimeHost}, http.Header{VariablesHeader: {"held"}}); err != nil || status.State != StatePreparing {
		t.Fatalf("put: %+v, %v", status, err)
	}
	if err := c.Delete(t.Context(), "a"); err == nil || err.Error() != "two drafts are open" {
		t.Fatalf("the agent's own words: %v", err)
	}
	tools := &http.Client{Transport: Transport(c.Link, "x:1")}
	resp, err := tools.Post(URL("x:1"), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if last := asked[len(asked)-1]; last != "POST /v1/environments/x:1/mcp" {
		t.Fatalf("the tools' call went to %s", last)
	}
	if resp, err := tools.Get(URL("other")); err == nil {
		_ = resp.Body.Close()
		t.Fatal("a link served another environment")
	}
}
