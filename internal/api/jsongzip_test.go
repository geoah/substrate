package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/geoah/substrate/internal/substrate"
)

// unitsOf answers a units table of n units: zero units encode to about 120
// bytes each, so n picks which side of jsonGzipMin the reply lands on.
type unitsOf struct {
	stubDataset
	n int
}

func (d unitsOf) Units(context.Context) (substrate.UnitTable, error) {
	return substrate.UnitTable{Units: make([]substrate.RepositoryUnit, d.n)}, nil
}

func gunzip(t *testing.T, body []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("the body is not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return out
}

func TestAJSONReadIsGzippedOnlyForAClientThatAsks(t *testing.T) {
	env := newStubEnv(t, unitsOf{n: 100})
	plain := env.do(t, http.MethodGet, "/api/v1/units", stubToken, nil)
	if plain.Code != http.StatusOK || plain.Header().Get("Content-Encoding") != "" {
		t.Fatalf("no Accept-Encoding: %d %q, want 200 and no encoding", plain.Code, plain.Header().Get("Content-Encoding"))
	}
	if plain.Body.Len() < 2*jsonGzipMin {
		t.Fatalf("the reply is %d bytes, too small to test compression", plain.Body.Len())
	}
	for _, accept := range []string{"gzip", "gzip, deflate, br", "br;q=1.0, gzip;q=0.5", "*"} {
		got := env.do(t, http.MethodGet, "/api/v1/units", stubToken, nil, "Accept-Encoding", accept)
		h := got.Header()
		if got.Code != http.StatusOK || h.Get("Content-Encoding") != "gzip" {
			t.Fatalf("Accept-Encoding %q: %d %q, want 200 gzip", accept, got.Code, h.Get("Content-Encoding"))
		}
		if h.Get("Content-Length") != "" {
			t.Errorf("Accept-Encoding %q: Content-Length %q on a compressed body", accept, h.Get("Content-Length"))
		}
		if got.Body.Len() >= plain.Body.Len() {
			t.Errorf("Accept-Encoding %q: %d compressed bytes, not fewer than %d", accept, got.Body.Len(), plain.Body.Len())
		}
		if !bytes.Equal(gunzip(t, got.Body.Bytes()), plain.Body.Bytes()) {
			t.Errorf("Accept-Encoding %q: the decoded body is not the plain one", accept)
		}
	}
	for _, accept := range []string{"identity", "gzip;q=0", "br", "*;q=0"} {
		got := env.do(t, http.MethodGet, "/api/v1/units", stubToken, nil, "Accept-Encoding", accept)
		if got.Header().Get("Content-Encoding") != "" || !bytes.Equal(got.Body.Bytes(), plain.Body.Bytes()) {
			t.Errorf("Accept-Encoding %q: encoding %q, want the plain body", accept, got.Header().Get("Content-Encoding"))
		}
	}
	for _, accept := range []string{"", "gzip"} {
		got := env.do(t, http.MethodGet, "/api/v1/units", stubToken, nil, "Accept-Encoding", accept)
		if !slices.Contains(got.Header().Values("Vary"), "Accept-Encoding") {
			t.Errorf("Accept-Encoding %q: Vary %q, want Accept-Encoding on both answers", accept, got.Header().Values("Vary"))
		}
	}
}

func TestASmallJSONReplyIsSentPlain(t *testing.T) {
	env := newStubEnv(t, unitsOf{n: 0})
	got := env.do(t, http.MethodGet, "/api/v1/units", stubToken, nil, "Accept-Encoding", "gzip")
	if got.Code != http.StatusOK || got.Header().Get("Content-Encoding") != "" {
		t.Fatalf("%d %q, want a plain 200", got.Code, got.Header().Get("Content-Encoding"))
	}
	if got.Body.Len() >= jsonGzipMin {
		t.Fatalf("the reply is %d bytes, not under jsonGzipMin", got.Body.Len())
	}
}

func TestAnErrorFromACompressedRouteKeepsItsStatus(t *testing.T) {
	env := newStubEnv(t, unitsOf{n: 0})
	got := env.do(t, http.MethodGet, "/api/v1/units?nope=1", stubToken, nil, "Accept-Encoding", "gzip")
	if got.Code != http.StatusBadRequest || !strings.Contains(got.Body.String(), codeBadRequest) {
		t.Fatalf("%d %s, want the 400 bad_request", got.Code, got.Body.String())
	}
}

func TestABodylessStatusIsNotCompressed(t *testing.T) {
	for _, status := range []int{http.StatusNoContent, http.StatusNotModified} {
		rec := httptest.NewRecorder()
		big := strings.Repeat("x", 4*jsonGzipMin)
		writeJSON(&gzipJSONWriter{ResponseWriter: rec}, status, big)
		if rec.Code != status || rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%d: answered %d %q, want %d and no encoding", status, rec.Code, rec.Header().Get("Content-Encoding"), status)
		}
	}
}

// The records route also serves the tail, which streams through the
// wrapper: it must still find a Flusher and write uncompressed.
func TestTheWrapperKeepsAStreamStreaming(t *testing.T) {
	rec := httptest.NewRecorder()
	stream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("the wrapped writer is not a Flusher")
		}
		if err := http.NewResponseController(w).EnableFullDuplex(); err != nil {
			t.Errorf("the ResponseController cannot reach past the wrapper: %v", err)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(strings.Repeat("{}\n", jsonGzipMin)))
		f.Flush()
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	compressJSON(stream).ServeHTTP(&fullDuplexRecorder{rec}, req)
	if !rec.Flushed || rec.Header().Get("Content-Encoding") != "" || !strings.HasPrefix(rec.Body.String(), "{}\n") {
		t.Fatalf("flushed %v, encoding %q: want a flushed plain stream", rec.Flushed, rec.Header().Get("Content-Encoding"))
	}
}

// fullDuplexRecorder answers EnableFullDuplex, so the test sees whether the
// ResponseController reached it through the wrapper.
type fullDuplexRecorder struct{ *httptest.ResponseRecorder }

func (fullDuplexRecorder) EnableFullDuplex() error { return nil }

// compressJSON is an allowlist: a route gains it only here, and a route
// whose answer is a credential (noStore) never has it, because compressing a
// secret beside reflected text leaks it through the length.
func TestCompressedRoutesAreTheBulkReadsAlone(t *testing.T) {
	routes, ok := New(Config{Service: &stubService{}}).(chi.Routes)
	if !ok {
		t.Fatal("the handler is not a chi router")
	}
	gz := reflect.ValueOf(compressJSON).Pointer()
	ns := reflect.ValueOf(noStore).Pointer()
	var got []string
	err := chi.Walk(routes, func(method, pattern string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		var compressed, secret bool
		for _, mw := range mws {
			p := reflect.ValueOf(mw).Pointer()
			compressed = compressed || p == gz
			secret = secret || p == ns
		}
		if compressed && secret {
			t.Errorf("%s %s is both noStore and compressed", method, pattern)
		}
		if compressed {
			got = append(got, method+" "+pattern)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk the router: %v", err)
	}
	slices.Sort(got)
	want := []string{
		"GET /api/v1/records",
		"GET /api/v1/substrate.reamde.dev/core/trait/{id}/implementors",
		"GET /api/v1/units",
		"GET /api/v1/{a1}/{a2}/{a3}/{a4}",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("compressed routes:\n got %q\nwant %q", got, want)
	}
}
