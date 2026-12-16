package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/site"
)

// siteDir writes a site directory with a logo, a landing fragment, a nested
// file, a dotfile, a file with no extension and a symlink out of the
// directory, and loads it.
func siteDir(t *testing.T) *site.Site {
	t.Helper()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"site.yaml":     "name: Example\ntagline: A place for friends\nlogo: logo.svg\nlanding: landing.html\n",
		"logo.svg":      "<svg xmlns=\"http://www.w3.org/2000/svg\"/>",
		"landing.html":  "<h1>Welcome</h1>",
		"img/photo.png": "\x89PNG",
		".env":          "SECRET=1",
		"README":        "<html><script>alert(1)</script></html>",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "out.txt")); err != nil {
		t.Fatal(err)
	}
	s, err := site.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// consoleDir is a built console with nothing but its shell.
func consoleDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>console"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func siteHandler(t *testing.T, s *site.Site) http.Handler {
	t.Helper()
	return New(Config{
		Service: &stubService{},
		Now:     func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
		WebDir:  consoleDir(t),
		Site:    s,
	})
}

func serve(h http.Handler, method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSiteServesItsFiles(t *testing.T) {
	h := siteHandler(t, siteDir(t))
	for target, want := range map[string]struct{ ctype, body string }{
		"/site/logo.svg":      {"image/svg+xml", "<svg xmlns=\"http://www.w3.org/2000/svg\"/>"},
		"/site/landing.html":  {"text/html; charset=utf-8", "<h1>Welcome</h1>"},
		"/site/img/photo.png": {"image/png", "\x89PNG"},
		"/site/site.yaml":     {"", "name: Example"},
		// No extension: never sniffed, so the HTML inside is not a page.
		"/site/README": {"application/octet-stream", "<html>"},
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", target, rec.Code)
			continue
		}
		if want.ctype != "" && rec.Header().Get("Content-Type") != want.ctype {
			t.Errorf("%s: Content-Type = %q, want %q", target, rec.Header().Get("Content-Type"), want.ctype)
		}
		if !strings.HasPrefix(rec.Body.String(), want.body) {
			t.Errorf("%s: body = %q, want it to start %q", target, rec.Body.String(), want.body)
		}
		for k, v := range map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"Cache-Control":           "no-cache",
			"Content-Security-Policy": sitePolicy,
		} {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", target, k, got, v)
			}
		}
		if rec.Header().Get("ETag") == "" || rec.Header().Get("Last-Modified") == "" {
			t.Errorf("%s: want an ETag and a Last-Modified, got %v", target, rec.Header())
		}
	}
}

// chi routes on the raw path, so an encoded slash in the prefix misses the
// /site/ route; the decoded path is still a site path and must not be the
// console shell.
func TestSiteEncodedPrefixIsStillTheSite(t *testing.T) {
	h := siteHandler(t, siteDir(t))
	rec := serve(h, http.MethodGet, "/site%2Flanding.html", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "<h1>Welcome</h1>" {
		t.Fatalf("/site%%2Flanding.html: status = %d, body = %q; want the site file", rec.Code, rec.Body.String())
	}
	rec = serve(h, http.MethodGet, "/site%2F.env", nil)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "console") {
		t.Fatalf("/site%%2F.env: status = %d, body = %q; want a 404", rec.Code, rec.Body.String())
	}
}

func TestSiteHeadAndRevalidation(t *testing.T) {
	h := siteHandler(t, siteDir(t))
	rec := serve(h, http.MethodHead, "/site/logo.svg", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD: status = %d, body %d bytes; want 200 and no body", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Type") != "image/svg+xml" || rec.Header().Get("Content-Length") == "" {
		t.Fatalf("HEAD: headers = %v", rec.Header())
	}
	etag := rec.Header().Get("ETag")
	rec = serve(h, http.MethodGet, "/site/logo.svg", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: status = %d, want 304", rec.Code)
	}
}

func TestSiteRefusesWhatItMayNotServe(t *testing.T) {
	h := siteHandler(t, siteDir(t))
	for _, target := range []string{
		"/site/",
		"/site/img",
		"/site/img/",
		"/site/.env",
		"/site/out.txt",
		"/site/missing.svg",
		"/site/../../etc/passwd",
		"/site/%2e%2e/%2e%2e/etc/passwd",
		"/site/img/..%2flogo.svg",
		"/site/img/%2e%2e/logo.svg",
		"/site//logo.svg",
		"/site/img%5clogo.svg",
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "console") || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: body = %q, want neither the console shell nor the file", target, rec.Body.String())
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := serve(h, method, "/site/logo.svg", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s /site/logo.svg: status = %d, want 404", method, rec.Code)
		}
	}
}

// With no site, /site/ is the console's like every other path: the shell for
// a route, a 404 for a missing script, as it was before the site existed.
func TestNoSiteLeavesSitePathsToTheConsole(t *testing.T) {
	h := siteHandler(t, nil)
	for target, want := range map[string]int{
		"/site/":             http.StatusOK,
		"/site/logo.svg":     http.StatusOK,
		"/site/landing.html": http.StatusOK,
		"/site/app.js":       http.StatusNotFound,
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d", target, rec.Code, want)
		}
		if want == http.StatusOK && rec.Body.String() != "<!doctype html>console" {
			t.Errorf("%s: body = %q, want the console shell", target, rec.Body.String())
		}
	}
}

func TestDiscoveryAnnouncesTheSite(t *testing.T) {
	rec := serve(siteHandler(t, siteDir(t)), http.MethodGet, "/.well-known/substrate/server.json", nil)
	wantStatus(t, rec, http.StatusOK)
	doc := decodeJSON[map[string]any](t, rec)
	got, _ := doc["site"].(map[string]any)
	want := map[string]any{
		"name": "Example", "tagline": "A place for friends",
		"logo": "/site/logo.svg", "landing": "/site/landing.html",
	}
	if len(got) != len(want) {
		t.Fatalf("site = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("site.%s = %v, want %v", k, got[k], v)
		}
	}
}

// A site with a name alone carries the name alone: no empty tagline, logo or
// landing for a client to render.
func TestDiscoveryOmitsWhatTheSiteDoesNotSet(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "site.yaml"), []byte("name: Example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := site.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(siteHandler(t, s), http.MethodGet, "/.well-known/substrate/server.json", nil)
	if !strings.Contains(rec.Body.String(), `"site":{"name":"Example"}`) {
		t.Fatalf("body = %s, want site to carry the name alone", rec.Body.String())
	}
}

func TestDiscoveryOmitsSiteWithoutOne(t *testing.T) {
	rec := serve(siteHandler(t, nil), http.MethodGet, "/.well-known/substrate/server.json", nil)
	wantStatus(t, rec, http.StatusOK)
	// The key, not the word: the `site` feature is listed with or without
	// one, as its name.
	if strings.Contains(rec.Body.String(), `"site":`) {
		t.Fatalf("body = %s, want no site key", rec.Body.String())
	}
}

const consoleShell = "<!doctype html>\n<html><head>\n<link rel=\"icon\" type=\"image/svg+xml\" href=\"/substrate.svg\" />\n" +
	"<title>Substrate Console</title>\n</head><body></body></html>"

// A tab draws the icon the HTML names before any script runs, so the shell
// itself names the site's icon and name on every path that serves it.
func TestSiteBrandsTheConsoleShell(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(consoleShell), 0o644); err != nil {
		t.Fatal(err)
	}
	branded := func(s *site.Site) http.Handler {
		return New(Config{
			Service: &stubService{},
			Now:     func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
			WebDir:  dir,
			Site:    s,
		})
	}
	h := branded(siteDir(t))
	for _, target := range []string{"/", "/index.html", "/login", "/kinds/example.com/people/person"} {
		rec := serve(h, http.MethodGet, target, nil)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", target, rec.Code)
		}
		if !strings.Contains(body, `<link rel="icon" type="image/svg+xml" href="/site/logo.svg" />`) ||
			strings.Contains(body, "/substrate.svg") {
			t.Errorf("%s: body = %q, want the site logo as the only icon", target, body)
		}
		if !strings.Contains(body, "<title>Example</title>") {
			t.Errorf("%s: body = %q, want the site's name as the title", target, body)
		}
		if got := rec.Header().Get("Cache-Control"); got != cacheNever {
			t.Errorf("%s: Cache-Control = %q, want %q", target, got, cacheNever)
		}
	}

	rec := serve(branded(nil), http.MethodGet, "/", nil)
	if rec.Body.String() != consoleShell {
		t.Fatalf("no site: body = %q, want the shell untouched", rec.Body.String())
	}
}

func TestSiteAnswersFaviconWithItsIcon(t *testing.T) {
	rec := serve(siteHandler(t, siteDir(t)), http.MethodGet, "/favicon.ico", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `<svg xmlns="http://www.w3.org/2000/svg"/>` {
		t.Fatalf("/favicon.ico: status = %d, body = %q; want the logo", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/svg+xml" || rec.Header().Get("Content-Security-Policy") != sitePolicy {
		t.Fatalf("/favicon.ico: headers = %v", rec.Header())
	}
}

func TestBrandShell(t *testing.T) {
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"site.yaml":    "name: A <b> & \"c\"\nlogo: logo.svg\nicon: fav icon.png\n",
		"logo.svg":     "<svg/>",
		"fav icon.png": "\x89PNG",
	} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := site.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	shell := brandShell(s)
	for _, tc := range []struct{ name, in, want string }{
		{"replaces", consoleShell, "<!doctype html>\n<html><head>\n" +
			`<link rel="icon" type="image/png" href="/site/fav%20icon.png" />` + "\n" +
			"<title>A &lt;b&gt; &amp; &#34;c&#34;</title>\n</head><body></body></html>"},
		{
			"inserts where no icon is named", "<html><head><title>x</title></HEAD></html>",
			`<html><head><title>A &lt;b&gt; &amp; &#34;c&#34;</title><link rel="icon" type="image/png" href="/site/fav%20icon.png" /></HEAD></html>`,
		},
		{"leaves a page with no head", "plain", "plain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(shell([]byte(tc.in))); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestSiteCleanHTMLURLs(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "escape.html"), []byte("<h1>escaped</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"site.yaml":        "name: Example\n",
		"privacy.html":     "<h1>Privacy</h1>",
		"legal/terms.html": "<h1>Terms</h1>",
		"README":           "<html>raw</html>",
		"README.html":      "<h1>README HTML</h1>",
		".hidden.html":     "<h1>hidden</h1>",
		"missing.svg.html": "<h1>not an svg</h1>",
		"docs/guide.html":  "<h1>Guide</h1>",
		"docs.html":        "<h1>Docs Index</h1>",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "escape.html"), filepath.Join(dir, "escape.html")); err != nil {
		t.Fatal(err)
	}
	s, err := site.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := siteHandler(t, s)

	for target, want := range map[string]struct{ ctype, body string }{
		"/site/privacy":      {"text/html; charset=utf-8", "<h1>Privacy</h1>"},
		"/site/privacy.html": {"text/html; charset=utf-8", "<h1>Privacy</h1>"},
		"/site/legal/terms":  {"text/html; charset=utf-8", "<h1>Terms</h1>"},
		"/site%2Fprivacy":    {"text/html; charset=utf-8", "<h1>Privacy</h1>"},
		"/site/docs":         {"text/html; charset=utf-8", "<h1>Docs Index</h1>"},
		// Exact extensionless file wins over sibling .html and is never sniffed.
		"/site/README":      {"application/octet-stream", "<html>raw</html>"},
		"/site/README.html": {"text/html; charset=utf-8", "<h1>README HTML</h1>"},
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", target, rec.Code)
			continue
		}
		if rec.Header().Get("Content-Type") != want.ctype {
			t.Errorf("%s: Content-Type = %q, want %q", target, rec.Header().Get("Content-Type"), want.ctype)
		}
		if rec.Body.String() != want.body {
			t.Errorf("%s: body = %q, want %q", target, rec.Body.String(), want.body)
		}
		for k, v := range map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"Cache-Control":           "no-cache",
			"Content-Security-Policy": sitePolicy,
		} {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", target, k, got, v)
			}
		}
		if rec.Header().Get("ETag") == "" || rec.Header().Get("Last-Modified") == "" {
			t.Errorf("%s: want an ETag and a Last-Modified, got %v", target, rec.Header())
		}
	}

	// HEAD and conditional revalidation work on the clean URL.
	rec := serve(h, http.MethodHead, "/site/privacy", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD /site/privacy: status = %d, body %d bytes; want 200 and no body", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("HEAD /site/privacy: Content-Type = %q, want text/html; charset=utf-8", rec.Header().Get("Content-Type"))
	}
	rec = serve(h, http.MethodGet, "/site/privacy", map[string]string{"If-None-Match": rec.Header().Get("ETag")})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match /site/privacy: status = %d, want 304", rec.Code)
	}

	// Refusals: dotfiles, paths with an extension, trailing slashes, symlink escapes and non-GET/HEAD methods.
	for _, target := range []string{
		"/site/.hidden",
		"/site/missing.svg",
		"/site/privacy/",
		"/site/escape",
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "console") || strings.Contains(rec.Body.String(), "escaped") {
			t.Errorf("%s: body = %q, leaked content", target, rec.Body.String())
		}
	}
	rec = serve(h, http.MethodPost, "/site/privacy", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /site/privacy: status = %d, want 404", rec.Code)
	}
}

func TestSiteFaviconDoesNotFallbackToHTML(t *testing.T) {
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"site.yaml": "name: Example\nlogo: logo\n",
		"logo":      "raw-logo",
		"logo.html": "<h1>not an icon</h1>",
	} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := site.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "logo")); err != nil {
		t.Fatal(err)
	}
	rec := serve(siteHandler(t, s), http.MethodGet, "/favicon.ico", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/favicon.ico: status = %d, want 404 (must not fall back to logo.html)", rec.Code)
	}
}
