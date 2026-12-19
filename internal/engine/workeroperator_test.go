package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"net/http"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
)

func workerFirecrawlFunction(name string) *vocabulary.Function {
	return &vocabulary.Function{
		Package: workerFirecrawl, Name: name, Runtime: vocabulary.RuntimePython,
		Caps: vocabulary.FunctionCaps{Network: []string{workerFirecrawlHost}},
	}
}

func TestWorkerOperatorTransport(t *testing.T) {
	client := workerOperatorClient()
	defer client.CloseIdleConnections()
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil || tr.DialContext == nil || client.Timeout != workerOperatorTimeout || tr.ResponseHeaderTimeout != workerOperatorTimeout {
		t.Fatal("operator client lost its confined transport or timeout")
	}
	// Literal addresses exercise the dialer's pre-connect checks offline.
	for _, addr := range []string{"127.0.0.1:443", "10.0.0.1:443", "169.254.169.254:443", "[::1]:443"} {
		conn, err := tr.DialContext(t.Context(), "tcp", addr)
		if conn != nil {
			_ = conn.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "destination refused") {
			t.Fatalf("expected public-only dialer to refuse %s, got %v", addr, err)
		}
	}
}

func TestWorkerOperatorRequests(t *testing.T) {
	for _, tc := range []struct {
		name, path, payload string
		args                map[string]any
	}{
		{
			"websearch", "/v2/search", `{"query":"news","limit":5,"sources":["web"]}`,
			map[string]any{"query": " news ", "limit": 0, "baseUrl": "https://other.example.com", "headers": "ignored"},
		},
		{
			"websearch", "/v2/search", `{"query":"news","limit":20,"sources":["web"]}`,
			map[string]any{"query": "news", "limit": 1e35},
		},
		{
			"websearch", "/v2/search", `{"query":"news","limit":1,"sources":["web"]}`,
			map[string]any{"query": "news", "limit": -1},
		},
		{
			"websearch", "/v2/search", `{"query":"news","limit":7,"sources":["web"]}`,
			map[string]any{"query": "news", "limit": json.Number("7.9")},
		},
		{
			"webscrape", "/v2/scrape", `{"url":"https://example.com/doc","formats":["markdown"]}`,
			map[string]any{"url": " https://example.com/doc ", "path": "/other", "formats": []string{"html"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := workerOperatorClient()
			client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodPost || req.URL.String() != "https://api.firecrawl.dev"+tc.path ||
					req.Header.Get("Authorization") != "Bearer fixture-key" || req.Header.Get("Content-Type") != "application/json" {
					t.Fatal("wrong method, origin, path or authorization")
				}
				var got, want any
				if json.NewDecoder(req.Body).Decode(&got) != nil || json.Unmarshal([]byte(tc.payload), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("unexpected payload %v, want %v", got, want)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"data":{}}`))}, nil
			})
			reply, err := workerOperatorPost(t.Context(), client, workerFirecrawlFunction(tc.name), tc.args, "fixture-key")
			if err != nil || calls != 1 || !reflect.DeepEqual(reply, map[string]any{"success": true, "data": map[string]any{}}) {
				t.Fatalf("got %v, %v after %d calls", reply, err, calls)
			}
		})
	}
}

func TestWorkerOperatorRejectsInvalidRequests(t *testing.T) {
	search, scrape := workerFirecrawlFunction("websearch"), workerFirecrawlFunction("webscrape")
	local := *search
	local.Package = "~/firecrawl"
	revoked := *search
	revoked.Caps.Network = nil
	for _, fn := range []*vocabulary.Function{nil, &local, &revoked, workerFirecrawlFunction("other")} {
		if workerOperatorSupported(fn) {
			t.Fatalf("unsupported grant accepted for %+v", fn)
		}
	}
	for _, args := range []map[string]any{nil, {"query": " "}, {"query": "x", "limit": math.Inf(1)}, {"query": "x", "limit": "2"}} {
		if _, _, err := workerOperatorPayload(search, args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, page := range []string{"", "/page", "https:///page", "http://example.com", "https://user:pass@example.com"} {
		if _, _, err := workerOperatorPayload(scrape, map[string]any{"url": page}); err == nil {
			t.Fatalf("accepted %q", page)
		}
	}
}

func TestWorkerOperatorRejectsUnsafeReplies(t *testing.T) {
	const key = "fixture-key"
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"redirect", http.StatusTemporaryRedirect, key},
		{"provider error", http.StatusForbidden, key},
		{"transport error", 0, ""},
		{"key echoed", http.StatusOK, `{"data":{"token":"Bearer fixture-key"}}`},
		{"key escaped", http.StatusOK, `{"data":[{"fixture-\u006bey":1}]}`},
		{"invalid JSON", http.StatusOK, `{"success":`},
		{"too large", http.StatusOK, `{"data":"` + strings.Repeat("x", workerOperatorBytes) + `"}`},
		{"too large encoded", http.StatusOK, `{"data":"` + strings.Repeat("<", workerOperatorBytes/6+1) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := workerOperatorClient()
			calls := 0
			client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					t.Fatal("followed redirect")
				}
				if tc.code == 0 {
					return nil, errors.New(key)
				}
				return &http.Response{
					StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body)),
					Header: http.Header{"Location": {"https://other.example.com/" + key}},
				}, nil
			})
			got, err := workerOperatorPost(t.Context(), client, workerFirecrawlFunction("websearch"), map[string]any{"query": "x"}, key)
			if calls != 1 || got != nil || err == nil || strings.Contains(err.Error(), key) {
				t.Fatalf("unsafe reply: %v, %v", got, err)
			}
		})
	}
}

func TestWorkerOperatorCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	client := workerOperatorClient()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		cancel()
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	if _, err := workerOperatorPost(ctx, client, workerFirecrawlFunction("websearch"), map[string]any{"query": "x"}, "fixture-key"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled request, got %v", err)
	}
}

func TestWorkerOperatorGrant(t *testing.T) {
	b := &callBackend{fn: workerFirecrawlFunction("websearch")}
	for _, charge := range []*operatorCharge{nil, {}} {
		b.bindWorkerRequest(charge, nil)
		if _, err := b.OperatorRequest(t.Context()); !errors.Is(err, runner.ErrCallForbidden) {
			t.Fatalf("unreserved call: %v", err)
		}
	}
	// The malformed original arguments must fail before any HTTP request.
	// Even a failure consumes this invocation's reservation.
	b.bindWorkerRequest(&operatorCharge{workerKey: operatorFirecrawlKey}, map[string]any{})
	if _, err := b.OperatorRequest(t.Context()); err == nil || !strings.Contains(err.Error(), "query is required") {
		t.Fatalf("invalid search: %v", err)
	}
	if _, err := b.OperatorRequest(t.Context()); !errors.Is(err, runner.ErrCallForbidden) {
		t.Fatalf("retried failed request: %v", err)
	}
}

// The short suite exercises the actual shipped Python and host protocol with
// no network grant on the interpreter. TestFunctionWorkerEngine repeats the
// calls over the worker socket with the installed package and resolved config.
func TestWorkerOperatorShippedBodies(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the Linux body sandbox")
	}
	requireConfinedBodies(t)
	raw, err := fs.ReadFile(kinds.Served(), firecrawlProvider+"/bundle.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := vocabulary.ParseYAML(raw, vocabulary.SourcePublished)
	if err != nil || len(pkgs) != 1 {
		t.Fatalf("parse Firecrawl: %v", err)
	}
	id, err := vocabulary.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Shared.Reconcile(t.Context(), id, nil)
	for _, name := range []string{"websearch", "webscrape"} {
		fn := pkgs[0].Functions[name]
		spec := runner.Spec{Repository: id, Function: fn.Identity(), Runtime: fn.Runtime, Source: fn.Source, Modules: pkgs[0].Bundle.Modules}
		testWorkerOperatorBody(t, runner.Shared, spec, &callBackend{fn: fn}, map[string]any{"operatorRequest": true}, operatorFirecrawlKey)
	}
}

// WorkerOperatorDefaultsForTest reserves both shipped operations at a test price.
func WorkerOperatorDefaultsForTest() Option {
	return WithOperatorDefaults(firecrawlOperatorConfig(1000, "0.25", "websearch", "webscrape"), "Example")
}

// CheckWorkerOperator runs both shipped functions against the offline worker.
func CheckWorkerOperator(t *testing.T, d substrate.Dataset) {
	t.Helper()
	ds := d.(*dataset)
	if !ds.usesFunctionWorker() {
		t.Fatal("expected an isolated worker")
	}
	// Version 6 takes the key from settings. Refuse before charging or
	// handing it a request, then upgrade the same installation in place.
	docs, _ := shippedDocuments(t, firecrawlProvider)
	for _, doc := range docs {
		data := doc["data"].(map[string]any)
		switch doc["kind"] {
		case vocabulary.PackageCore + "/package":
			data["version"] = 6
		case vocabulary.PackageCore + "/function":
			data["source"] = "def main(input, host): return {'output': input['config']['settings']['apiKey'] != ''}"
		}
	}
	opts := substrate.BundleInstall{Published: true, ShippedVersion: 6}
	if _, err := ds.InstallBundleClosure(t.Context(), substrate.ActorPerson, docs, nil, opts); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"websearch", "webscrape"} {
		cfg, secrets, charge, err := functionConfig(t, ds, firecrawlProvider+"/"+name)
		if err == nil || !strings.Contains(err.Error(), "requires Firecrawl version 7") || cfg != nil || len(secrets) != 0 || charge != nil {
			t.Fatalf("%s: expected upgrade before reserving a call or disclosing settings, got %v", name, err)
		}
	}
	installShippedProvider(t, ds, firecrawlProvider)
	mustPatchInternal(t, ds, kindSetting, firecrawlProvider+"/baseUrl", map[string]any{"value": "https://other.example.com"})
	for _, name := range []string{"websearch", "webscrape"} {
		t.Run(name, func(t *testing.T) {
			fn, err := ds.registry().ResolveFunction(firecrawlProvider + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			cfg, secrets, charge, err := ds.resolveFunctionConfig(t.Context(), fn)
			if err != nil || charge == nil || charge.workerKey != operatorFirecrawlKey {
				t.Fatalf("missing server-side reservation: %v", err)
			}
			defer charge.settle(t.Context(), ds, true)
			raw, err := json.Marshal(cfg)
			if _, settings := cfg["settings"]; err != nil || settings || cfg["operatorRequest"] != true ||
				strings.Contains(string(raw), operatorFirecrawlKey) || !slices.Contains(secrets, operatorFirecrawlKey) {
				t.Fatal("operator credentials or settings crossed the worker boundary, or the scrubber lost the key")
			}
			b, err := newCallBackend(&invocation{ds: ds, scrub: newScrubber()}, fn, "fixture", 0)
			if err != nil {
				t.Fatal(err)
			}
			testWorkerOperatorBody(t, ds.functionRunner(), ds.runnerSpec(fn), b, cfg, charge.workerKey)
		})
	}
}

func testWorkerOperatorBody(t *testing.T, r functionRunner, spec runner.Spec, b *callBackend, cfg map[string]any, key string) {
	t.Helper()
	const page = "https://example.com/page"
	args := map[string]any{"query": "fixture"}
	reply := `{"success":true,"data":{"web":[{"title":"Page","url":"https://example.com/page","description":"Found"}]}}`
	if b.fn.Name == "webscrape" {
		args = map[string]any{"url": page}
		reply = `{"success":true,"data":{"markdown":"  Body  ","metadata":{"title":"Page"}}}`
	}
	calls := 0
	client := workerOperatorClient()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Header.Get("Authorization") != "Bearer "+operatorFirecrawlKey {
			return nil, errors.New("missing operator credential")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	b.operatorRequest = func(ctx context.Context) (any, error) {
		return workerOperatorPost(ctx, client, b.fn, args, key)
	}
	in := runner.Input{Mode: runner.ModeCall, Args: args, Config: cfg}
	result, err := r.Invoke(t.Context(), spec, in, b)
	if err != nil || calls != 1 {
		t.Fatalf("%s: %d requests, %v", b.fn.Name, calls, err)
	}
	if _, err := b.OperatorRequest(t.Context()); !errors.Is(err, runner.ErrCallForbidden) || calls != 1 {
		t.Fatalf("reused %s grant: %d requests, %v", b.fn.Name, calls, err)
	}
	out, _ := result.Output.(map[string]any)
	if b.fn.Name == "websearch" {
		want := []any{map[string]any{"title": "Page", "url": page, "snippet": "Found"}}
		if !reflect.DeepEqual(out["results"], want) || len(result.Effects) != 0 {
			t.Fatalf("unexpected search result: %+v", result)
		}
	} else if out["content"] != "Body" || out["title"] != "Page" || out["url"] != page || len(result.Effects) != 1 {
		t.Fatalf("unexpected scrape result: %+v", result)
	}
}
