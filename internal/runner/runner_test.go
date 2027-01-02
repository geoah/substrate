package runner

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine/unitseed"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// The protocol without an engine: registration, invocation, host calls under
// the allowlist and budget, error frames, and crash-then-restart supervision
// — against a fake backend. The dispatcher-facing behavior (park, retry,
// cursor) lives in the engine's db tests.

type fakeBackend struct {
	records   map[string]*substrate.Record
	getCalls  int
	lastFirst int
	lastK     int
	// pending is what Search reports as the embed backlog.
	pending  int
	blockGet bool
	// blockList is blockGet for the lists.
	blockList bool
	// call is the Call host-call's fake engine half; nil refuses.
	call func(function string, args any) (any, error)
	// calls records every Call the backend served.
	calls []string
	// aliases stands in for the registry: a kind's bare reference against the
	// identity it resolves to.
	aliases map[string]string
	// home stands in for the registry's repository name: ResolveCallable
	// folds it into `~`.
	home string
	// orderBys is every list's sort, in call order.
	orderBys [][]substrate.Order
	// aggregates is every aggregate read served, in call order; aggregateRows
	// is how many rows each answers.
	aggregates    []substrate.AggregateQuery
	aggregateRows int
	// aggregatesRefused counts the reads refused on their budget before any
	// work.
	aggregatesRefused int
	// units is the graph Units answers, nil for the engine's table, and
	// unitLoads how many times it was asked.
	units     *vocabulary.UnitGraph
	unitLoads int
	// logs is every line Log received, in order, and logged the instant of
	// each, so a test can tell a line that arrived while the body ran from
	// one that came with its end.
	logs   []string
	logged []time.Time
	// refuseAfter refuses a list sent with a cursor, as the engine refuses
	// one it can no longer resume, in these words.
	refuseAfter string
	// callRefused is what a nested call that answered carries: the lists
	// its run refused and caught.
	callRefused []RefusedCursor
}

func (f *fakeBackend) Log(line string) {
	f.logs = append(f.logs, line)
	f.logged = append(f.logged, time.Now())
}

func (f *fakeBackend) Get(ctx context.Context, typ, id string) (*substrate.Record, error) {
	f.getCalls++
	if f.blockGet {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	e := f.records[id]
	if e != nil && e.Kind != typ {
		return nil, nil
	}
	return e, nil
}

func (f *fakeBackend) List(ctx context.Context, q substrate.Query) (*substrate.Page, error) {
	if f.blockList {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.refuseAfter != "" && q.After != "" {
		return nil, fmt.Errorf("%w: %s", substrate.ErrStaleHistory, f.refuseAfter)
	}
	f.lastFirst = q.First
	f.orderBys = append(f.orderBys, q.OrderBy)
	var out []*substrate.Record
	for _, e := range f.records {
		for _, t := range q.Filter.Kinds {
			if e.Kind == t {
				out = append(out, e)
			}
		}
	}
	return &substrate.Page{Records: out}, nil
}

func (f *fakeBackend) Aggregate(_ context.Context, q substrate.AggregateQuery) (*substrate.AggregateResult, error) {
	f.aggregates = append(f.aggregates, q)
	// The engine refuses a read whose rows pass budget.maxBuckets before it
	// takes a point; the fake answers that refusal and does no work.
	if q.Aggregate != nil && q.Aggregate.Budget != nil && q.Aggregate.Budget.MaxBuckets > 0 && f.aggregateRows > q.Aggregate.Budget.MaxBuckets {
		b := q.Aggregate.Budget
		f.aggregatesRefused++
		return nil, &substrate.ValidationError{Problems: []string{fmt.Sprintf(
			"aggregate.budget.maxBuckets: 1 series times %d buckets is %d, over %d; narrow the filter, widen the bucket or raise maxBuckets (the cap is %d)",
			f.aggregateRows, f.aggregateRows, b.MaxBuckets, substrate.AggregateMaxBucketsCap)}}
	}
	res := &substrate.AggregateResult{Exact: true, Rows: []substrate.AggregateRow{}}
	for i := range f.aggregateRows {
		v := fmt.Sprint(60 + i)
		res.Rows = append(res.Rows, substrate.AggregateRow{
			Start:  time.Date(2026, 9, 1+i, 0, 0, 0, 0, time.UTC),
			End:    time.Date(2026, 9, 2+i, 0, 0, 0, 0, time.UTC),
			Values: []substrate.AggregateValue{{Reducer: substrate.AggregateReducer{Name: "avg"}, Value: &v, Unit: "/min"}},
		})
	}
	return res, nil
}

func (f *fakeBackend) Search(_ context.Context, in substrate.SearchInput) (substrate.SearchResult, error) {
	f.lastK = in.K
	return substrate.SearchResult{Pending: f.pending}, nil
}

func (f *fakeBackend) Call(_ context.Context, function string, args any) (any, []RefusedCursor, error) {
	f.calls = append(f.calls, function)
	if f.call == nil {
		return nil, nil, errors.New("no call backend")
	}
	out, err := f.call(function, args)
	if err != nil {
		return nil, nil, err
	}
	return out, f.callRefused, nil
}

// Units answers the fake's own graph, else the shipped seed's, the units a
// fresh repository holds.
func (f *fakeBackend) Units(context.Context) (*vocabulary.UnitGraph, error) {
	f.unitLoads++
	if f.units != nil {
		return f.units, nil
	}
	g, problems, err := unitseed.Graph()
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("the shipped seed: %v", problems)
	}
	return g, nil
}

func (f *fakeBackend) ResolveCallable(name string) string {
	return vocabulary.LocalizeRef(name, f.home)
}

func (f *fakeBackend) ResolveKind(name string) string {
	if ident, ok := f.aliases[name]; ok {
		return ident
	}
	return name
}

func testInput() Input {
	return Input{
		Mode: "record",
		Envelope: map[string]any{
			"change":     map[string]any{"id": "e1", "op": "create", "seq": int64(7)},
			"record":     map[string]any{"id": "e1", "properties": map[string]any{"name": "x"}},
			"repository": map[string]any{"owner": "geoah"},
		},
		CausalDepth: 1, IdempotencyKey: "geoah/fn/7",
	}
}

func widgetBackend() *fakeBackend {
	return &fakeBackend{
		records: map[string]*substrate.Record{
			"w1": {ID: "w1", Kind: "g.test/widgets/widget"},
		},
		aliases: map[string]string{"widget": "g.test/widgets/widget"},
	}
}

// TestReadAllowlistTakesEitherSpelling: a kind has two names — bare and
// authority-qualified — and they name ONE kind. A body that lists by the bare
// reference is making the read its capability declares, so the allowlist must
// resolve before it compares. `get` has always been held to the resolved kind
// of what it found; this is list and search catching up.
func TestReadAllowlistTakesEitherSpelling(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "peek.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    host.list(filter={"kinds": ["widget"]})
    host.search(q="x", kinds=["widget"])
    return {"effects": []}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	if _, err := r.Invoke(context.Background(), spec, testInput(), widgetBackend()); err != nil {
		t.Fatalf("the bare reference to a declared kind was refused: %v", err)
	}
	// And a kind the registry cannot place is still refused — an unresolvable
	// name must not slip past as itself.
	spec.Source = `
def main(input, host):
    host.list(filter={"kinds": ["gadget"]})
    return {"effects": []}
`
	_, err := r.Invoke(context.Background(), spec, testInput(), widgetBackend())
	if !errors.Is(err, ErrReadForbidden) {
		t.Fatalf("an undeclared kind was allowed: %v", err)
	}
}

// TestGetFiltersInboundLinksByTheAllowlist: a single-record read carries the
// records whose mapping-owned subject slot points at it (decision 0088), and
// each of those names a kind of its own and carries that record's title. The
// grant that let the body read the record says nothing about them, so the
// allowlist decides each link the same way it decided the record.
func TestGetFiltersInboundLinksByTheAllowlist(t *testing.T) {
	r := New()
	backend := &fakeBackend{
		records: map[string]*substrate.Record{
			"w1": {ID: "w1", Kind: "g.test/widgets/widget", LinkedFrom: []substrate.LinkedRecord{
				{
					Ref: "g.test/widgets/widget/w2", Kind: "g.test/widgets/widget",
					Title: "granted", Property: "widget", Mapping: "g.test/widgets/widgetwidget",
				},
				{
					Ref: "g.test/mirrors/mirror/m9", Kind: "g.test/mirrors/mirror",
					Title: "ungranted", Property: "widget", Mapping: "g.test/widgets/mirrorwidget",
				},
			}, Marks: map[string]substrate.PropertyMark{
				// The marks name source records the same way (records 0094,
				// 0284): the value's from an ungranted kind, one
				// alternative's from the granted one.
				"name": {
					DerivedFrom: []substrate.RecordLink{{Ref: "g.test/mirrors/mirror/m9"}},
					Alternatives: []substrate.PropertyAlternative{
						{DerivedFrom: substrate.LinkTo("g.test/widgets/widget/w2"), Value: "w"},
						{DerivedFrom: substrate.LinkTo("g.test/mirrors/mirror/m8"), Value: "m"},
					},
				},
			}},
		},
		aliases: map[string]string{"widget": "g.test/widgets/widget"},
	}
	spec := Spec{
		Repository: "t1", Function: "peek.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    got = host.get("g.test/widgets/widget", "w1")
    links = got.get("linkedFrom") or []
    name = (got.get("marks") or {}).get("name") or {}
    return {"effects": [{"action": "put", "kind": "g.test/widgets/widget", "id": "out",
                         "properties": {"kinds": ",".join(l["kind"] for l in links),
                                        "titles": ",".join(l.get("title", "") for l in links),
                                        "valueSources": ",".join(l["ref"] for l in name.get("derivedFrom") or []),
                                        "altSources": ",".join((a.get("derivedFrom") or {}).get("ref", "") for a in name.get("alternatives", []))}}]}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	res, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	props := res.Effects[0].(map[string]any)["properties"].(map[string]any)
	if props["kinds"] != "g.test/widgets/widget" || props["titles"] != "granted" {
		t.Fatalf("the body saw %v, want the granted link alone", props)
	}
	// The ungranted sources are left out, the granted one stays, and the
	// offers themselves (value, stamp) are still there to read.
	if props["valueSources"] != "" || props["altSources"] != "g.test/widgets/widget/w2," {
		t.Fatalf("the body saw sources %q / %q, want the granted one alone", props["valueSources"], props["altSources"])
	}
}

func TestPythonInvokeAndHostCalls(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "hello.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    host.log("hello")
    got = host.get("g.test/widgets/widget", "w1")
    return {"effects": [{"action": "put", "kind": "g.test/widgets/widget", "id": "out",
                         "properties": {"from": got["id"], "key": input["idempotencyKey"]}}],
            "output": {"depth": input["causalDepth"]}}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	res, err := r.Invoke(context.Background(), spec, testInput(), widgetBackend())
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if len(res.Effects) != 1 || len(res.Logs) != 1 || res.Logs[0] != "hello" {
		t.Fatalf("result: %+v", res)
	}
	ef := res.Effects[0].(map[string]any)
	props := ef["properties"].(map[string]any)
	if props["from"] != "w1" || props["key"] != "geoah/fn/7" {
		t.Fatalf("effect: %v", ef)
	}

	// A body error is an error result, and the host process survives it.
	bad := spec
	bad.Function = "bad.g.test"
	bad.Source = "def main(input, host):\n    raise ValueError('boom')\n"
	if _, err := r.Invoke(context.Background(), bad, testInput(), widgetBackend()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("body error: %v", err)
	}
	if _, err := r.Invoke(context.Background(), spec, testInput(), widgetBackend()); err != nil {
		t.Fatalf("host died with the body error: %v", err)
	}

	// A raised sentence with its detail on the next line leads with the
	// sentence, which is the line the sync status shows.
	said := spec
	said.Function = "said.g.test"
	said.Source = "def main(input, host):\n    raise RuntimeError('Notion no longer accepts the token.\\nHTTP 401 unauthorized')\n"
	_, err = r.Invoke(context.Background(), said, testInput(), widgetBackend())
	if err == nil {
		t.Fatalf("a raised sentence: no error")
	}
	if first, _, _ := strings.Cut(err.Error(), "\n"); !strings.HasSuffix(first, "Notion no longer accepts the token.") {
		t.Fatalf("a raised sentence leads with %q, want the sentence", first)
	}
}

// TestPythonThreadsAskTheHostInTurn: a body's threads that ask the host at once
// each get the answer to what they asked.
func TestPythonThreadsAskTheHostInTurn(t *testing.T) {
	r := New()
	backend := widgetBackend()
	for n := range 8 {
		id := fmt.Sprintf("t%d", n)
		backend.records[id] = &substrate.Record{ID: id, Kind: "g.test/widgets/widget"}
	}
	res, err := r.Invoke(context.Background(), Spec{
		Repository: "t1", Function: "threads.g.test",
		Runtime: "python",
		Source: `
import concurrent.futures
def main(input, host):
    def one(n):
        got = [host.records.get("g.test/widgets/widget", "t%d" % n)["id"] for _ in range(20)]
        host.log("done")
        return set(got) == {"t%d" % n}
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        return {"output": {"own": list(pool.map(one, range(8)))}}
`,
		TimeoutMs: 10000,
		ReadCalls: 200,
		ReadRows:  200,
		ReadTypes: []string{"g.test/widgets/widget"},
	}, testInput(), backend)
	if err != nil {
		t.Fatalf("a body that asks from eight threads: %v", err)
	}
	own := res.Output.(map[string]any)["own"].([]any)
	if len(own) != 8 || slices.Contains(own, any(false)) || backend.getCalls != 160 {
		t.Fatalf("the threads got their own answers: %v, over %d calls", own, backend.getCalls)
	}
}

// TestPythonSearchResultCarriesPending: the host's search answer carries the
// embed backlog beside the hits, and the Python SDK hands both to the body:
// the returned list is the hits, and `.pending` rides on it.
func TestPythonSearchResultCarriesPending(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "backlog.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    res = host.records.search("x", ["widget"])
    return {"effects": [], "output": {"pending": res.pending, "hits": len(res), "same": res.hits is res}}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	be := widgetBackend()
	be.pending = 2
	res, err := r.Invoke(context.Background(), spec, testInput(), be)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	out, _ := res.Output.(map[string]any)
	if out["pending"] != float64(2) || out["hits"] != float64(0) || out["same"] != true {
		t.Fatalf("output = %v, want pending 2 over an empty, self-same hits list", res.Output)
	}
}

// TestListTakesEitherOrderBySpelling: the SDK forwards whatever a body passed
// as `order` straight through as `orderBy`, so the host call must read the
// compact string the records route takes as well as the array of orders — the
// string used to fail the WHOLE invocation on a decode. One parser
// (substrate.ParseOrderBy) answers both, and a direction it cannot read is a
// host error naming the property.
func TestListTakesEitherOrderBySpelling(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "sorter.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    host.records.list("widget", order="at:desc,createdAt")
    host.records.list("widget", order=[{"property": "at", "desc": True}, {"property": "createdAt"}])
    return {"effects": []}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	backend := widgetBackend()
	if _, err := r.Invoke(context.Background(), spec, testInput(), backend); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	want := []substrate.Order{{Property: "at", Desc: true}, {Property: "createdAt"}}
	if len(backend.orderBys) != 2 {
		t.Fatalf("lists served = %d, want 2", len(backend.orderBys))
	}
	for i, got := range backend.orderBys {
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("list %d reached the backend as %+v, want %+v", i, got, want)
		}
	}

	bad := spec
	bad.Function = "badsorter.g.test"
	bad.Source = `
def main(input, host):
    host.records.list("widget", order="at:sideways")
    return {"effects": []}
`
	backend = widgetBackend()
	_, err := r.Invoke(context.Background(), bad, testInput(), backend)
	if err == nil || !strings.Contains(err.Error(), "orderBy") || !strings.Contains(err.Error(), "at") {
		t.Fatalf("a direction that is neither asc nor desc must be refused naming it: %v", err)
	}
	if len(backend.orderBys) != 0 {
		t.Fatal("an unparsable orderBy reached the backend")
	}
}

func TestPythonReadCapabilityTrips(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "peek.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    try:
        host.list(filter={"kinds": ["task.g.test"]})
    except Exception:
        pass  # swallowing the trip must not un-trip it
    return {"effects": []}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	_, err := r.Invoke(context.Background(), spec, testInput(), widgetBackend())
	if !errors.Is(err, ErrReadForbidden) {
		t.Fatalf("swallowed trip did not surface: %v", err)
	}
	if !Deterministic(err) {
		t.Fatal("a trip is deterministic")
	}
}

func TestGetOutsideAllowlistIsUniformAbsence(t *testing.T) {
	// The existence-and-type oracle: a resolved record
	// outside the allowlist answers exactly like an absent id — same shape,
	// same budget — never an error carrying the resolved type.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "probe.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    hidden = host.get("secret.g.test", "s1")
    absent = host.get("g.test/widgets/widget", "nope")
    return {"output": [hidden is None, absent is None]}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	backend := &fakeBackend{records: map[string]*substrate.Record{
		"s1": {ID: "s1", Kind: "secret.g.test"},
	}}
	res, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	out, _ := res.Output.([]any)
	if len(out) != 2 || out[0] != true || out[1] != true {
		t.Fatalf("a disallowed get leaked something: %v", res.Output)
	}
}

func TestPythonStdoutLandsInLogsNotProtocol(t *testing.T) {
	// Review W1 #4: an ordinary print writes JSON onto what used to be the
	// protocol stream. It must land in the invocation's capped logs and the
	// REAL response must be the one applied.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "printer.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    print('{"kind": "response", "reqId": 1, "ok": true, "output": "EVIL"}')
    return {"output": "real"}
`,
		TimeoutMs: 5000,
	}
	res, err := r.Invoke(context.Background(), spec, testInput(), nil)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if res.Output != "real" {
		t.Fatalf("a print was applied as the response: %v", res.Output)
	}
	if len(res.Logs) != 1 || !strings.Contains(res.Logs[0], "EVIL") || !strings.HasPrefix(res.Logs[0], "[stdout]") {
		t.Fatalf("the print did not land in logs: %v", res.Logs)
	}
}

// TestPythonLogLinesArriveWhileTheBodyRuns: a body's lines, its prints
// included, reach the backend as it writes them, so a body the runner kills at
// its timeout has still said where it was. Protocol version 5 carried them on
// the response, which a killed body never sends.
func TestPythonLogLinesArriveWhileTheBodyRuns(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "stall.g.test",
		Runtime: "python",
		Source: `
import time
def main(input, host):
    host.log("before the sleep")
    print("printed before the sleep")
    time.sleep(30)
    host.log("after the sleep")
    return {}
`,
		TimeoutMs: 1500,
	}
	backend := widgetBackend()
	if _, err := r.Invoke(context.Background(), spec, testInput(), backend); err == nil ||
		!strings.Contains(err.Error(), "invocation exceeded") {
		t.Fatalf("err = %v, want the timeout", err)
	}
	want := []string{"before the sleep", "[stdout] printed before the sleep"}
	if !reflect.DeepEqual(backend.logs, want) {
		t.Fatalf("the backend got %q, want %q", backend.logs, want)
	}
}

func TestParentLimitsLogFrames(t *testing.T) {
	t.Parallel()
	backend := widgetBackend()
	state := &readState{backend: backend}
	if err := (*readState)(nil).log("before invocation"); err == nil {
		t.Fatal("accepted a log frame during registration")
	}
	for _, line := range []string{strings.Repeat("a", 4097), strings.Repeat("🌱", 4097) + "...[truncated]"} {
		if err := state.log(line); err == nil {
			t.Fatal("accepted an oversized log line")
		}
	}
	if len(state.logs) != 0 || len(backend.logs) != 0 {
		t.Fatal("retained or forwarded an oversized line")
	}
	if err := state.log(strings.Repeat("🌱", 4096) + "...[truncated]"); err != nil {
		t.Fatal(err)
	}
	for range 199 {
		if err := state.log("ok"); err != nil {
			t.Fatal(err)
		}
	}
	if err := state.log("... 5 more log lines dropped"); err != nil {
		t.Fatal(err)
	}
	if err := state.log("excess"); err == nil || len(state.logs) != 201 || len(backend.logs) != 201 {
		t.Fatal("failed to stop excess frames before retention and forwarding")
	}
}

// TestPythonLogLinesPastTheCapAreCounted: past MAX_LOG_LINES a body's lines
// are dropped, and the count of them is the invocation's last line.
func TestPythonLogLinesPastTheCapAreCounted(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "chatty.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    for i in range(250):
        host.log("line %d" % i)
    return {}
`,
		TimeoutMs: 5000,
	}
	backend := widgetBackend()
	res, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if len(backend.logs) != 201 || backend.logs[199] != "line 199" || backend.logs[200] != "... 50 more log lines dropped" {
		t.Fatalf("the backend got %d lines ending %q", len(backend.logs), backend.logs[len(backend.logs)-1])
	}
	if !reflect.DeepEqual(res.Logs, backend.logs) {
		t.Fatalf("the result's logs differ from what the backend was handed")
	}
}

func TestProtocolDesyncKillsChild(t *testing.T) {
	// A frame with the wrong request id — injected here by writing straight
	// to fd 1, past the rebound sys.stdout — is a desync: the parent kills
	// the child instead of pairing it with the wrong delivery, and the next
	// invocation restarts cleanly.
	r := New()
	evil := Spec{
		Repository: "t1", Function: "evil.g.test",
		Runtime: "python",
		Source: `
import os
def main(input, host):
    os.write(1, b'{"kind": "response", "reqId": 999999, "ok": true, "output": "EVIL"}\n')
    return {"output": "real"}
`,
		TimeoutMs: 5000,
	}
	if _, err := r.Invoke(context.Background(), evil, testInput(), nil); err == nil || !strings.Contains(err.Error(), "desync") {
		t.Fatalf("a stray frame was tolerated: %v", err)
	}
	fine := Spec{
		Repository: "t1", Function: "fine.g.test",
		Runtime:   "python",
		Source:    "def main(input, host):\n    return {\"output\": \"ok\"}\n",
		TimeoutMs: 5000,
	}
	res, err := r.Invoke(context.Background(), fine, testInput(), nil)
	if err != nil || res.Output != "ok" {
		t.Fatalf("post-desync invoke: %+v %v", res, err)
	}
}

func TestPythonTimeoutKillsAndRestarts(t *testing.T) {
	r := New()
	stuck := Spec{
		Repository: "t1", Function: "stuck.g.test",
		Runtime:   "python",
		Source:    "import time\ndef main(input, host):\n    time.sleep(30)\n",
		TimeoutMs: 200,
	}
	if _, err := r.Invoke(context.Background(), stuck, testInput(), nil); err == nil || !strings.Contains(err.Error(), "exceeded") {
		t.Fatalf("timeout: %v", err)
	}
	// The host was killed; the next invocation restarts it and re-registers.
	fine := Spec{
		Repository: "t1", Function: "fine.g.test",
		Runtime:   "python",
		Source:    "def main(input, host):\n    return {\"output\": \"ok\"}\n",
		TimeoutMs: 5000,
	}
	res, err := r.Invoke(context.Background(), fine, testInput(), nil)
	if err != nil || res.Output != "ok" {
		t.Fatalf("post-kill invoke: %+v %v", res, err)
	}
}

// A failure before the invoke frame reaches the body is ErrNotStarted: the
// spec's refusal, a body that cannot register, a second loss of the process
// in the lookup window and a retired installation. A body that raised or ran
// out its timeout was handed its input, so neither is. The engine settles an
// operator-paid call at nothing on the first kind and at its price on the
// second.
func TestAFailureBeforeTheFrameIsNotStarted(t *testing.T) {
	ctx := context.Background()
	r := New()
	body := func(name, src string, timeoutMs int) Spec {
		return Spec{Repository: "t1", Function: name + ".g.test", Runtime: "python", Source: src, TimeoutMs: timeoutMs}
	}
	refused := body("refused", "def main(input, host):\n    return {}\n", 5000)
	refused.Refusal = errors.New("the deployment refuses this body")
	for name, tc := range map[string]struct {
		spec    Spec
		started bool
	}{
		"a refusal":                   {refused, false},
		"a body that cannot register": {body("broken", "def main(input, host)\n    return {}\n", 5000), false},
		"a body that raised":          {body("raises", "def main(input, host):\n    raise RuntimeError('no')\n", 5000), true},
		"a timeout":                   {body("sleeps", "import time\ndef main(input, host):\n    time.sleep(30)\n", 200), true},
	} {
		_, err := r.Invoke(ctx, tc.spec, testInput(), nil)
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		if got := !errors.Is(err, ErrNotStarted); got != tc.started {
			t.Errorf("%s: started = %v, want %v: %v", name, got, tc.started, err)
		}
	}
	if _, err := r.Invoke(ctx, refused, testInput(), nil); !errors.Is(err, refused.Refusal) {
		t.Errorf("the mark hides the refusal it wraps: %v", err)
	}

	// Two losses of the process in the lookup window: the frame never left.
	lost := New()
	lost.afterLookup = func(p *proc) {
		p.mu.Lock()
		p.kill()
		p.mu.Unlock()
	}
	if _, err := lost.Invoke(ctx, windowSpec, testInput(), nil); !errors.Is(err, errChildGone) || !errors.Is(err, ErrNotStarted) {
		t.Errorf("two losses in the window = %v, want errChildGone marked not started", err)
	}

	// A retirement in the window: the retry starts nothing.
	retiring := New()
	if err := retiring.Warm(ctx, windowSpec); err != nil {
		t.Fatalf("warm: %v", err)
	}
	retiring.afterLookup = func(*proc) { retiring.Reconcile(ctx, windowSpec.Repository, nil) }
	if _, err := retiring.Invoke(ctx, windowSpec, testInput(), nil); !errors.Is(err, ErrRetired) || !errors.Is(err, ErrNotStarted) {
		t.Errorf("a retirement in the window = %v, want ErrRetired marked not started", err)
	}
}

func TestRegisterBoundFloorsTheBodyTimeout(t *testing.T) {
	// A body's `timeout` bounds its invocation, not its start (#298): the
	// register roundtrip gets at least registerTimeout, a longer declared
	// timeout keeps its own, and a PEP 723 body gets the uv provisioning floor.
	if registerTimeout >= 10*time.Second {
		t.Fatalf("registerTimeout %s: the 10s case below no longer tells a kept timeout from the floor", registerTimeout)
	}
	plain := "def main(input, host):\n    return {}\n"
	deps := "# /// script\n# dependencies = [\"six\"]\n# ///\n" + plain
	for _, tc := range []struct {
		name      string
		source    string
		timeoutMs int
		want      time.Duration
	}{
		{"a 250ms body gets the floor", plain, 250, registerTimeout},
		{"a 10s body keeps 10s", plain, 10_000, 10 * time.Second},
		{"a PEP 723 body gets the provisioning floor", deps, 250, uvProvisionTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := Spec{Runtime: "python", Source: tc.source, TimeoutMs: tc.timeoutMs}
			if got := registerBound(spec); got != tc.want {
				t.Fatalf("registerBound = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestWarmRegistersABodyWhoseTimeoutIsShorterThanItsStart(t *testing.T) {
	// No interpreter boots and registers in 1ms, so this Warm passes only if
	// the register roundtrip runs under registerBound rather than the body's
	// own timeout.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "brief.g.test",
		Runtime:   "python",
		Source:    "def main(input, host):\n    return {}\n",
		TimeoutMs: 1,
	}
	if err := r.Warm(context.Background(), spec); err != nil {
		t.Fatalf("warm: %v", err)
	}
}

func TestColdInvokeStartsTheBodyOutsideItsTimeout(t *testing.T) {
	// A delivery that finds the process stopped (reaped, crashed, killed by
	// its last timeout) starts it under registerBound, and the manifest
	// deadline starts after. This module takes 1.5s to load against a 1s
	// timeout, so the invoke succeeds only if the restart is not charged to
	// the invocation.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "slowstart.g.test",
		Runtime:   "python",
		Source:    "import time\ntime.sleep(1.5)\ndef main(input, host):\n    return {\"output\": \"ok\"}\n",
		TimeoutMs: 1000,
	}
	res, err := r.Invoke(context.Background(), spec, testInput(), nil)
	if err != nil || res.Output != "ok" {
		t.Fatalf("cold invoke: %+v %v", res, err)
	}
}

func TestRegisterUnderACallersDeadlineNamesItsCause(t *testing.T) {
	// A caller's context shorter than registerBound (a Calling body's
	// invocation) ends the register. The error names the caller's cause, not
	// the register floor that did not run out.
	//
	// The module never finishes loading, so the deadline always comes first,
	// and it leaves the process time to start. On a machine too slow for that
	// the wait for a start answers instead, with the same cause.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "caller.g.test",
		Runtime: "python",
		Source:  "import time\ntime.sleep(60)\ndef main(input, host):\n    return {}\n",
	}
	cause := errors.New("the caller's deadline")
	ctx, cancel := context.WithTimeoutCause(context.Background(), time.Second, cause)
	defer cancel()
	err := r.Warm(ctx, spec)
	if !errors.Is(err, cause) {
		t.Fatalf("warm under a caller's deadline: %v", err)
	}
}

func TestTimeoutBoundsStuckHostCall(t *testing.T) {
	// Review W1 #5: the manifest timeout is a deadline over the WHOLE
	// invocation, host calls included — a stuck backend read cannot wedge
	// the delivery past it.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "reader.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    host.get("g.test/widgets/widget", "w1")
    return {}
`,
		TimeoutMs: 300,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	backend := widgetBackend()
	backend.blockGet = true
	begin := time.Now()
	_, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if err == nil {
		t.Fatal("a stuck host call returned")
	}
	if elapsed := time.Since(begin); elapsed > 5*time.Second {
		t.Fatalf("timeout did not bound the stuck call: %s (%v)", elapsed, err)
	}
}

// TestAGetWithItsOwnBoundGivesTheBodyItsTimeBack: a body may ask for one read
// inside a bound of its own, shorter than its invocation's. A read that has
// not answered by then is refused in words that say so, the body goes on and
// its answer comes back; a read that answers inside its bound is the record.
// Without a bound the same stuck read ends the invocation
// (TestTimeoutBoundsStuckHostCall), which is how a body that had already
// done its work lost the answer to a read it could do without.
func TestAGetWithItsOwnBoundGivesTheBodyItsTimeBack(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "bounded.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    try:
        row = host.records.get("g.test/widgets/widget", "w1", timeout=0.2)
    except Exception as e:
        return {"output": {"said": str(e)}}
    return {"output": {"read": (row or {}).get("id")}}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	// Started first, so what is timed below is the read and not the
	// interpreter's start on a loaded machine.
	if err := r.Warm(context.Background(), spec); err != nil {
		t.Fatalf("warm: %v", err)
	}
	stuck := widgetBackend()
	stuck.blockGet = true
	begin := time.Now()
	res, err := r.Invoke(context.Background(), spec, testInput(), stuck)
	if err != nil {
		t.Fatalf("a read past its own bound ended the invocation: %v", err)
	}
	out, _ := res.Output.(map[string]any)
	said, _ := out["said"].(string)
	if !strings.Contains(said, "was not read within 200ms") {
		t.Fatalf("the body was told %q, want the read's own bound named", res.Output)
	}
	if elapsed := time.Since(begin); elapsed > 4*time.Second {
		t.Fatalf("the read's bound did not hold: the body answered after %s of its invocation's 5s", elapsed)
	}

	res, err = r.Invoke(context.Background(), spec, testInput(), widgetBackend())
	if err != nil {
		t.Fatalf("a read inside its bound: %v", err)
	}
	if out, _ := res.Output.(map[string]any); out["read"] != "w1" {
		t.Fatalf("a read inside its bound answered %v, want the record", res.Output)
	}

	// A bound that is no time is the body's mistake, said before the read
	// is asked for.
	spec.Function, spec.Source = "unbounded.g.test", strings.Replace(spec.Source, "timeout=0.2", "timeout=0", 1)
	asked := widgetBackend()
	res, err = r.Invoke(context.Background(), spec, testInput(), asked)
	if err != nil {
		t.Fatalf("a bound of zero: %v", err)
	}
	out, _ = res.Output.(map[string]any)
	if said, _ := out["said"].(string); !strings.Contains(said, "timeout is a positive number of seconds") || asked.getCalls != 0 {
		t.Fatalf("a bound of zero answered %v after %d reads, want the refusal and no read", res.Output, asked.getCalls)
	}
}

// A list takes the same bound, so a body that reads several sources answers
// with those that did.
func TestAListWithItsOwnBoundGivesTheBodyItsTimeBack(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "boundedlist.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    said = []
    for read in (lambda: host.records.list("g.test/widgets/widget", timeout=0.2), lambda: host.list(filter={"kinds": ["g.test/widgets/widget"]}, timeout=0.2)):
        try:
            said.append(len(read()["records"]))
        except Exception as e:
            said.append(str(e))
    return {"output": {"said": said}}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
	}
	stuck := widgetBackend()
	stuck.blockList = true
	res, err := r.Invoke(context.Background(), spec, testInput(), stuck)
	if err != nil {
		t.Fatalf("a list past its own bound ended the invocation: %v", err)
	}
	if said := fmt.Sprint(res.Output); strings.Count(said, "list: g.test/widgets/widget was not read within 200ms") != 2 {
		t.Fatalf("the body was told %s, want both lists' own bound named", said)
	}
	res, err = r.Invoke(context.Background(), spec, testInput(), widgetBackend())
	if err != nil {
		t.Fatalf("a list inside its bound: %v", err)
	}
	if said := fmt.Sprint(res.Output); strings.Contains(said, "not read") {
		t.Fatalf("a list inside its bound answered %s", said)
	}
}

// slowGetBackend answers a get only after a pause.
type slowGetBackend struct {
	*fakeBackend
	pause time.Duration
}

func (b slowGetBackend) Get(ctx context.Context, typ, id string) (*substrate.Record, error) {
	time.Sleep(b.pause)
	return b.fakeBackend.Get(ctx, typ, id)
}

// lateTimer is a context whose deadline is the one it reports and whose Done
// closes only when the test says: a deadline whose timer has not fired yet,
// which is what a starved process sees for a moment after it passes.
type lateTimer struct {
	context.Context
	deadline time.Time
}

func (c lateTimer) Deadline() (time.Time, bool) { return c.deadline, true }

// A host call that returns past a deadline ends the invocation there, even
// when the deadline's timer has not fired. Before, the child was handed the
// reply, answered, and the late timer lost the select to it: a body whose
// agent settled at their shared deadline then succeeded
// (TestAgentRunSettlesAtTheCallersDeadline, 7 failures on main's coverage
// job from 2026-10-10 to 2026-11-06). Whose deadline it was decides the
// answer: the invocation's own allowance running out is the temporary
// timeout, and a caller's earlier deadline is the caller's own end, which a
// retry of the body would not change.
func TestAHostCallPastADeadlineEndsTheInvocation(t *testing.T) {
	late := func(t *testing.T, timeoutMs int, ctx context.Context) error {
		t.Helper()
		r := New()
		spec := Spec{
			Repository: "t1", Function: "late.g.test",
			Runtime: "python",
			Source: `
def main(input, host):
    host.get("g.test/widgets/widget", "w1")
    return {"output": "late"}
`,
			TimeoutMs: timeoutMs,
			ReadTypes: []string{"g.test/widgets/widget"},
		}
		if err := r.Warm(context.Background(), spec); err != nil {
			t.Fatalf("warm: %v", err)
		}
		backend := slowGetBackend{fakeBackend: widgetBackend(), pause: 400 * time.Millisecond}
		res, err := r.Invoke(ctx, spec, testInput(), backend)
		if err == nil {
			t.Fatalf("a body whose host call returned past the deadline succeeded: %+v", res)
		}
		return err
	}
	t.Run("its own allowance", func(t *testing.T) {
		err := late(t, 200, context.Background())
		if !Temporary(err) || !strings.Contains(err.Error(), "invocation exceeded") {
			t.Fatalf("a body past its own allowance = %v, want the temporary timeout", err)
		}
	})
	t.Run("a caller's earlier deadline", func(t *testing.T) {
		timer, fire := context.WithCancel(context.Background())
		defer fire()
		ctx := lateTimer{Context: timer, deadline: time.Now().Add(200 * time.Millisecond)}
		err := late(t, 5000, ctx)
		if Temporary(err) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a body past its caller's deadline, inside its own five seconds = %v, want the caller's end", err)
		}
	})
}

// An exchange past its own allowance answers the one temporary timeout,
// whichever exit found it; before then, the exit's own error stands.
func TestAnExchangePastItsAllowanceIsTheTemporaryTimeout(t *testing.T) {
	spent := allowance{timeout: time.Second, until: time.Now().Add(-time.Millisecond)}
	open := allowance{timeout: time.Second, until: time.Now().Add(time.Hour)}
	for name, exit := range map[string]error{
		"the child exited":             errors.New("runner: child exited mid-request"),
		"a reply the child never read": fmt.Errorf("runner: reply to child: %w", syscall.EPIPE),
		"a frame that went nowhere":    fmt.Errorf("%w: %w", errChildGone, syscall.EPIPE),
		"the caller's end":             context.DeadlineExceeded,
	} {
		if got := spent.ended(exit); !Temporary(got) || !strings.Contains(got.Error(), "invocation exceeded 1s") {
			t.Errorf("%s past the allowance = %v, want the temporary timeout", name, got)
		}
		if got := open.ended(exit); !errors.Is(got, exit) || Temporary(got) {
			t.Errorf("%s inside the allowance = %v, want it as it was", name, got)
		}
	}
	if spent.ended(nil) != nil {
		t.Error("a finished exchange past its allowance answered an error")
	}
}

func TestTimeoutReapsProcessTree(t *testing.T) {
	// Review W1 #6: killing the child kills its process GROUP, so a
	// grandchild a body spawned dies with the timeout instead of leaking.
	//
	// The spawn and the hang must be the SAME installation. One process per
	// installation means one process group per installation, so a timeout on
	// a NEIGHBOUR's body no longer reaps this body's descendants, which is
	// the isolation working, not a leak. TimeoutMs is not part of Spec.Key, so
	// the two specs below are one installation with two deadlines.
	r := New()
	body := `
import subprocess, time
def main(input, host):
    if (input.get("args") or {}).get("op") == "spawn":
        p = subprocess.Popen(["sleep", "60"])
        return {"output": p.pid}
    time.sleep(30)
`
	spawn := Spec{
		Repository: "t1", Function: "spawner.g.test",
		Runtime: "python", Source: body, TimeoutMs: 5000,
	}
	in := testInput()
	in.Args = map[string]any{"op": "spawn"}
	res, err := r.Invoke(context.Background(), spawn, in, nil)
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	pid := int(res.Output.(float64))
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("grandchild %d not alive after spawn: %v", pid, err)
	}
	stuck := spawn
	stuck.TimeoutMs = 200
	if _, err := r.Invoke(context.Background(), stuck, testInput(), nil); err == nil {
		t.Fatal("the stuck body returned")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := syscall.Kill(pid, 0); err != nil {
			break // reaped
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, 9)
			t.Fatalf("grandchild %d survived the process-group kill", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRegistrationTiedToProcessGeneration(t *testing.T) {
	// Review W1 #7: registration state lives on the process GENERATION. With
	// one process per installation the generation IS the process, so a killed
	// body's registration cannot outlive it: the map entry is replaced
	// wholesale by the restart.
	ctx := context.Background()
	r := New()
	spec := Spec{
		Repository: "t1", Function: "gen.g.test",
		Runtime:   "python",
		Source:    "def main(input, host):\n    return {\"output\": \"ok\"}\n",
		TimeoutMs: 5000,
	}
	p1, err := r.pythonProc(ctx, spec)
	if err != nil {
		t.Fatalf("python proc: %v", err)
	}
	// The forced interleaving: P1 dies AFTER its registration completed;
	// a fresh generation starts.
	p1.kill()
	p2, err := r.pythonProc(ctx, spec)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if p1 == p2 {
		t.Fatal("kill did not force a new generation")
	}
	r.mu.Lock()
	live := r.pys[spec.Key()]
	r.mu.Unlock()
	if live != p2 {
		t.Fatal("the dead generation is still the live process")
	}
	// The live generation re-registers on its own first invocation.
	res, err := r.Invoke(context.Background(), spec, testInput(), nil)
	if err != nil || res.Output != "ok" {
		t.Fatalf("post-restart invoke: %+v %v", res, err)
	}
	r.mu.Lock()
	registered := p2.registered[spec.Key()]
	r.mu.Unlock()
	if !registered {
		t.Fatal("the live generation did not record its own registration")
	}
}

func TestBudgetsChargeBeforeExecutionAndClampReads(t *testing.T) {
	r := New()
	// Calls charge BEFORE executing: with a budget of 1, the second get
	// trips without ever reaching the backend.
	spec := Spec{
		Repository: "t1", Function: "burner.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    try:
        host.get("g.test/widgets/widget", "w1")
    except Exception:
        pass
    try:
        host.get("g.test/widgets/widget", "w1")
    except Exception:
        pass
    return {}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
		ReadCalls: 1, ReadRows: 100,
	}
	backend := widgetBackend()
	_, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if !errors.Is(err, ErrReadBudget) {
		t.Fatalf("call budget did not trip: %v", err)
	}
	if backend.getCalls != 1 {
		t.Fatalf("an over-budget call executed: %d backend calls", backend.getCalls)
	}

	// List `first` and search `k` clamp to the remaining ROW budget before
	// the backend runs; exhausted headroom trips without executing.
	clamp := Spec{
		Repository: "t1", Function: "clamper.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    host.list(filter={"kinds": ["g.test/widgets/widget"]}, first=1000)
    host.search(q="x", kinds=["g.test/widgets/widget"], k=1000)
    try:
        host.list(filter={"kinds": ["g.test/widgets/widget"]}, first=1)
    except Exception:
        pass
    return {}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"},
		ReadCalls: 10, ReadRows: 1,
	}
	backend = widgetBackend()
	_, err = r.Invoke(context.Background(), clamp, testInput(), backend)
	if !errors.Is(err, ErrReadBudget) {
		t.Fatalf("exhausted rows did not trip: %v", err)
	}
	if backend.lastFirst != 1 {
		t.Fatalf("list first not clamped to the remaining budget: %d", backend.lastFirst)
	}
}

func TestRepositoryIsolationOfLiveState(t *testing.T) {
	// Review W1 #10: identical source in two repositories gets two module
	// namespaces — a module-level cache never leaks across repositories.
	r := New()
	source := `
N = 0
def main(input, host):
    global N
    N += 1
    return {"output": N}
`
	t1 := Spec{Repository: "t1", Function: "count.g.test", Runtime: "python", Source: source, TimeoutMs: 5000}
	t2 := Spec{Repository: "t2", Function: "count.g.test", Runtime: "python", Source: source, TimeoutMs: 5000}
	if res, err := r.Invoke(context.Background(), t1, testInput(), nil); err != nil || res.Output != float64(1) {
		t.Fatalf("t1 first: %+v %v", res, err)
	}
	if res, err := r.Invoke(context.Background(), t1, testInput(), nil); err != nil || res.Output != float64(2) {
		t.Fatalf("t1 second: %+v %v", res, err)
	}
	if res, err := r.Invoke(context.Background(), t2, testInput(), nil); err != nil || res.Output != float64(1) {
		t.Fatalf("t2 saw t1's module state: %+v %v", res, err)
	}
}

func TestReconcileRetiresStaleRegistrations(t *testing.T) {
	// Review W1 #15: after a registry publish, the process serving an
	// installation the registry no longer references stops: scoped to the
	// repository, so a neighbor's identical key survives.
	r := New()
	src := "def main(input, host):\n    return {\"output\": \"ok\"}\n"
	keep := Spec{Repository: "t1", Function: "keep.g.test", Runtime: "python", Source: src, TimeoutMs: 5000}
	drop := Spec{Repository: "t1", Function: "drop.g.test", Runtime: "python", Source: src, TimeoutMs: 5000}
	other := Spec{Repository: "t2", Function: "drop.g.test", Runtime: "python", Source: src, TimeoutMs: 5000}
	for _, spec := range []Spec{keep, drop, other} {
		if _, err := r.Invoke(context.Background(), spec, testInput(), nil); err != nil {
			t.Fatalf("invoke %s: %v", spec.Function, err)
		}
	}
	r.Reconcile(context.Background(), "t1", []Spec{keep})
	r.mu.Lock()
	_, kept := r.pys[keep.Key()]
	_, dropped := r.pys[drop.Key()]
	_, others := r.pys[other.Key()]
	r.mu.Unlock()
	if !kept || dropped || !others {
		t.Fatalf("reconcile: keep=%v drop=%v other-repository=%v", kept, dropped, others)
	}
	// The dropped body starts a fresh process if reinstalled: nothing is
	// wedged, just retired.
	if _, err := r.Invoke(context.Background(), drop, testInput(), nil); err != nil {
		t.Fatalf("reinstalled body: %v", err)
	}
}

func TestCallHostCallGatingAndRoundtrip(t *testing.T) {
	// The runner's half of the callable contract: `host.call` is gated on
	// the spec's CallTargets (an ungranted target is a deterministic trip),
	// charged against the call budget, and a granted call round-trips the
	// target's output back into the body.
	r := New()
	spec := Spec{
		Repository: "t1", Function: "caller.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    out = host.call("callee.g.test", {"n": 2})
    return {"output": out}
`,
		TimeoutMs:   5000,
		CallTargets: []string{"callee.g.test"},
	}
	backend := widgetBackend()
	backend.call = func(function string, args any) (any, error) {
		n := args.(map[string]any)["n"].(float64)
		return map[string]any{"doubled": n * 2}, nil
	}
	res, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	out := res.Output.(map[string]any)
	if out["doubled"] != float64(4) {
		t.Fatalf("output: %+v", res.Output)
	}
	if len(backend.calls) != 1 || backend.calls[0] != "callee.g.test" {
		t.Fatalf("backend calls: %v", backend.calls)
	}

	// The allowlist is written in the identity the registry keys, `~` for the
	// repository's own (decision record 0259): a body naming its granted
	// callable by the repository's full name reaches it, under `~`.
	local := spec
	local.Function = "local.g.test"
	local.CallTargets = []string{"~/notes/stamp"}
	local.Source = `
def main(input, host):
    return {"output": host.call("ada.example.com/notes/stamp", {"n": 3})}
`
	backend.home = "ada.example.com"
	if _, err := r.Invoke(context.Background(), local, testInput(), backend); err != nil {
		t.Fatalf("a granted callable named by the full name: %v", err)
	}
	if len(backend.calls) != 2 || backend.calls[1] != "~/notes/stamp" {
		t.Fatalf("backend calls: %v, want the second under ~", backend.calls)
	}
	backend.calls = backend.calls[:1]

	// Ungranted: the trip decides the delivery even when the body swallows it.
	ungranted := spec
	ungranted.Function = "sneaky.g.test"
	ungranted.CallTargets = nil
	ungranted.Source = `
def main(input, host):
    try:
        host.call("callee.g.test", {})
    except Exception:
        pass
    return {}
`
	_, err = r.Invoke(context.Background(), ungranted, testInput(), backend)
	if !errors.Is(err, ErrCallForbidden) {
		t.Fatalf("ungranted call: %v", err)
	}
	if !Deterministic(err) {
		t.Fatal("a call allowlist trip must be deterministic")
	}
	if len(backend.calls) != 1 {
		t.Fatalf("the ungranted call reached the backend: %v", backend.calls)
	}

	// Budget: sub-calls charge the caller's call budget before executing.
	thrifty := spec
	thrifty.Function = "thrifty.g.test"
	thrifty.ReadTypes = []string{"g.test/widgets/widget"}
	thrifty.ReadCalls = 1
	thrifty.Source = `
def main(input, host):
    host.call("callee.g.test", {"n": 1})
    host.call("callee.g.test", {"n": 2})
    return {}
`
	_, err = r.Invoke(context.Background(), thrifty, testInput(), backend)
	if !errors.Is(err, ErrReadBudget) {
		t.Fatalf("over-budget call: %v", err)
	}
}

// windowSpec is the body the lookup-and-use window tests run: Invoke takes its
// process out of the map, and a kill can land before roundtrip takes proc.mu.
// registerBound uses max(spec.timeout(), 5s), so 30s avoids cold Python
// restart flakes on loaded CI runners without altering production bounds.
var windowSpec = Spec{
	Repository: "t1", Function: "window.g.test", Runtime: "python", TimeoutMs: 30000,
	Source: "def main(input, host):\n    return {\"output\": \"ok\"}\n",
}

func liveProc(t *testing.T, r *Runner, spec Spec) *proc {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pys[spec.Key()]
}

// A kill that lands between the lookup and the write used to fail the delivery
// with "write to child: write |1: file already closed" and park it. The frame
// never reached the child, so the delivery restarts the process and runs.
// Each killer is forced into the window on the first attempt: the idle sweep
// with a clock past the TTL, and a sibling that kills under the process lock.
// Reconcile is the killer that must NOT restart; it has its own test below.
func TestKillInLookupWindowRestartsTheDelivery(t *testing.T) {
	ctx := context.Background()
	killers := map[string]func(r *Runner, p *proc){
		"sweep": func(r *Runner, _ *proc) { r.sweep(nowPlus(idleTTL + 1)) },
		"sibling": func(_ *Runner, p *proc) {
			p.mu.Lock()
			p.kill()
			p.mu.Unlock()
		},
	}
	for name, kill := range killers {
		t.Run(name, func(t *testing.T) {
			r := New()
			if err := r.Warm(ctx, windowSpec); err != nil {
				t.Fatalf("warm: %v", err)
			}
			first := liveProc(t, r, windowSpec)
			hits := 0
			r.afterLookup = func(p *proc) {
				if p != first {
					return
				}
				hits++
				kill(r, p)
				if p.alive() {
					t.Fatal("the kill did not land in the window")
				}
			}
			res, err := r.Invoke(ctx, windowSpec, testInput(), nil)
			if err != nil || res.Output != "ok" {
				t.Fatalf("a kill in the lookup window failed the delivery: %+v %v", res, err)
			}
			if hits != 1 {
				t.Fatalf("the doomed process was looked up %d times, want once", hits)
			}
			if second := liveProc(t, r, windowSpec); second == nil || second == first {
				t.Fatal("the delivery did not run on a fresh process")
			}
		})
	}
}

// Reconcile in the window is a retirement, not a loss: the registry no longer
// has the installation, so the retry must not start the retired body (under
// its former sandbox policy) and leave it serving. It answers ErrRetired,
// naming the function, and parks. A later admission runs the body again.
func TestReconcileInLookupWindowDoesNotRestartTheRetiredBody(t *testing.T) {
	ctx := context.Background()
	r := New()
	if err := r.Warm(ctx, windowSpec); err != nil {
		t.Fatalf("warm: %v", err)
	}
	first := liveProc(t, r, windowSpec)
	lookups := 0
	r.afterLookup = func(p *proc) {
		lookups++
		if p == first {
			r.Reconcile(ctx, windowSpec.Repository, nil)
		}
	}
	_, err := r.Invoke(ctx, windowSpec, testInput(), nil)
	if !errors.Is(err, ErrRetired) || !strings.Contains(err.Error(), windowSpec.Function) {
		t.Fatalf("a retired installation returned %v, want ErrRetired naming %s", err, windowSpec.Function)
	}
	if !Deterministic(err) {
		t.Fatal("a retirement must park: a retry with the same spec would restart the retired body")
	}
	if lookups != 1 {
		t.Fatalf("the retry looked a process up %d times, want no second lookup", lookups)
	}
	if p := liveProc(t, r, windowSpec); p != nil || first.alive() {
		t.Fatal("the retired body was started again")
	}
	// Admitting the installation again (a Warm at registration) clears the
	// retirement, and a later kill in the window is back to a restart.
	r.afterLookup = nil
	if err := r.Warm(ctx, windowSpec); err != nil {
		t.Fatalf("re-admit: %v", err)
	}
	if res, err := r.Invoke(ctx, windowSpec, testInput(), nil); err != nil || res.Output != "ok" {
		t.Fatalf("post-readmission invoke: %+v %v", res, err)
	}
}

// The restart is one retry, not a loop: a process lost in the window twice in
// a row surfaces errChildGone for the dispatcher's retry-then-park.
func TestSecondLossInLookupWindowSurfaces(t *testing.T) {
	ctx := context.Background()
	r := New()
	r.afterLookup = func(p *proc) {
		p.mu.Lock()
		p.kill()
		p.mu.Unlock()
	}
	_, err := r.Invoke(ctx, windowSpec, testInput(), nil)
	if !errors.Is(err, errChildGone) {
		t.Fatalf("two losses returned %v, want errChildGone", err)
	}
}

// roundtrip on a process a sweep retired reports errChildGone from the alive
// check, before any write: the closed pipe never becomes the error.
func TestRoundtripOnRetiredProcessIsChildGone(t *testing.T) {
	ctx := context.Background()
	r := New()
	p, err := r.pythonProc(ctx, windowSpec)
	if err != nil {
		t.Fatalf("python proc: %v", err)
	}
	r.sweep(nowPlus(idleTTL + 1))
	in := testInput()
	_, err = p.roundtrip(ctx, allowance{timeout: windowSpec.timeout(), until: time.Now().Add(windowSpec.timeout())},
		frame{Op: "invoke", ID: windowSpec.Key(), Input: &in}, &readState{spec: windowSpec})
	if !errors.Is(err, errChildGone) {
		t.Fatalf("roundtrip on a swept process: %v, want errChildGone", err)
	}
	if strings.Contains(err.Error(), "file already closed") {
		t.Fatalf("the closed pipe leaked into the error: %v", err)
	}
}

// The unforced race: deliveries against one installation while the idle sweep
// spins beside them. Whether the sweep lands in the window is up to the
// scheduler, so this can pass on the old code by luck; the seam tests
// above are the proof, and this one runs the real interleavings under the race
// detector. A delivery may lose its process twice under this much killing and
// report errChildGone, and on a saturated host every one of them may: how
// many get through is scheduling, not a property, so nothing here counts them.
// No delivery may ever fail on the closed pipe, and once the sweeper has
// stopped, a delivery must get through.
func TestSweepRacingInvokesNeverClosesThePipeUnderThem(t *testing.T) {
	ctx := context.Background()
	r := New()
	if err := r.Warm(ctx, windowSpec); err != nil {
		t.Fatalf("warm: %v", err)
	}
	stop := make(chan struct{})
	var killer sync.WaitGroup
	killer.Add(1)
	go func() {
		defer killer.Done()
		for {
			select {
			case <-stop:
				return
			default:
				r.sweep(nowPlus(idleTTL + 1))
				runtime.Gosched()
			}
		}
	}()
	const workers, rounds = 3, 6
	errs := make(chan error, workers*rounds)
	var deliveries sync.WaitGroup
	for range workers {
		deliveries.Add(1)
		go func() {
			defer deliveries.Done()
			for range rounds {
				res, err := r.Invoke(ctx, windowSpec, testInput(), nil)
				if err == nil && res.Output != "ok" {
					err = fmt.Errorf("output %v", res.Output)
				}
				errs <- err
			}
		}()
	}
	deliveries.Wait()
	close(stop)
	killer.Wait()
	close(errs)
	for err := range errs {
		if err == nil {
			continue
		}
		if strings.Contains(err.Error(), "file already closed") {
			t.Fatalf("a delivery wrote to a swept process's pipe: %v", err)
		}
		if !errors.Is(err, errChildGone) {
			t.Fatalf("a delivery failed with something other than a lost process: %v", err)
		}
	}
	// With the sweeper stopped the installation is invocable again: whatever
	// the race left in the map, dead or live, the lookup restarts or reuses it.
	if res, err := r.Invoke(ctx, windowSpec, testInput(), nil); err != nil || res.Output != "ok" {
		t.Fatalf("a delivery after the sweep stopped did not get through: %+v %v", res, err)
	}
}

// TestAggregateHostCall: host.records.aggregate sends its body to the
// backend whole, answers the result's rows, holds every kind it reads to the
// allowlist (the streams' and the records bucket's) and pays one call and its
// rows against the read budget.
func TestAggregateHostCall(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "trend.g.test",
		Runtime: "python",
		Source: `
def main(input, host):
    res = host.records.aggregate({
        "filter": {"kinds": ["widget"]},
        "aggregate": {
            "metric": {"ref": "g.test/observations/metric/heart_rate"},
            "range": {"gte": "2026-09-01T00:00:00Z", "lt": "2026-09-04T00:00:00Z"},
            "bucket": {"calendar": "day", "timezone": "UTC"},
            "reducers": ["avg", {"percentile": 0.05}],
        },
    })
    rows = res["rows"]
    return {"output": {"rows": len(rows), "first": rows[0]["values"][0]["value"], "unit": rows[0]["values"][0]["unit"]}}
`,
		TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget", "g.test/observations/metric"},
		ReadRows:  10,
	}
	backend := widgetBackend()
	backend.aggregateRows = 3
	res, err := r.Invoke(context.Background(), spec, testInput(), backend)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	out, _ := res.Output.(map[string]any)
	if out["rows"] != float64(3) || out["first"] != "60" || out["unit"] != "/min" {
		t.Fatalf("output = %v", res.Output)
	}
	if len(backend.aggregates) != 1 {
		t.Fatalf("aggregates served = %d", len(backend.aggregates))
	}
	q := backend.aggregates[0]
	if q.Aggregate == nil || q.Aggregate.Metric.Ref != "g.test/observations/metric/heart_rate" || len(q.Aggregate.Reducers) != 2 ||
		*q.Aggregate.Reducers[1].Percentile != 0.05 || q.Aggregate.Bucket.Timezone != "UTC" || q.Filter.Kinds[0] != "widget" {
		t.Fatalf("the backend saw %+v", q)
	}

	// A read naming no kinds, a records bucket over a kind outside the
	// allowlist, a metric of such a kind, or a reverse read of a record of
	// one trips before the backend is asked, as the agent query tool refuses
	// them.
	for name, body := range map[string]string{
		"no kinds": `{"aggregate": {"metric": {"ref": "g.test/observations/metric/heart_rate"}}}`,
		"records bucket": `{"filter": {"kinds": ["widget"]}, "aggregate": {"bucket": {"records": ` +
			`{"filter": {"kinds": ["secret.g.test"]}}}}}`,
		"a metric outside": `{"filter": {"kinds": ["widget"]}, "aggregate": {"metric": {"ref": "g.test/secret/metric/x"}}}`,
		"one of several metrics outside": `{"filter": {"kinds": ["widget"]}, "aggregate": {"metrics": [` +
			`{"ref": "g.test/observations/metric/heart_rate"}, {"ref": "g.test/secret/metric/x"}]}}`,
		"a reverse read outside": `{"filter": {"kinds": ["widget"], "referencing": {"ref": "g.test/secret/thing/x"}}, ` +
			`"aggregate": {"metric": {"ref": "g.test/observations/metric/heart_rate"}}}`,
		"a records bucket's reverse read outside": `{"filter": {"kinds": ["widget"]}, "aggregate": {"metric": ` +
			`{"ref": "g.test/observations/metric/heart_rate"}, "bucket": {"records": {"filter": {"kinds": ["widget"], ` +
			`"referencing": {"refs": ["g.test/widgets/widget/w1", "g.test/secret/thing/x"]}}}}}}`,
	} {
		bad := spec
		bad.Function = "peek.g.test"
		bad.Source = "import json\ndef main(input, host):\n    host.records.aggregate(json.loads('" + body + "'))\n    return {\"effects\": []}\n"
		backend := widgetBackend()
		_, err := r.Invoke(context.Background(), bad, testInput(), backend)
		if !errors.Is(err, ErrReadForbidden) || len(backend.aggregates) != 0 {
			t.Fatalf("%s: err = %v, aggregates served %d; want a read trip before the backend", name, err, len(backend.aggregates))
		}
	}

	// The read is sent with its maxBuckets lowered to the rows left, so a
	// read past the row budget is refused before it runs, and that refusal
	// is a budget trip.
	if b := q.Aggregate.Budget; b == nil || b.MaxBuckets != 10 || b.MaxGroups != 0 {
		t.Fatalf("the backend saw budget %+v, want maxBuckets lowered to the 10 rows left", b)
	}
	over := spec
	over.Function = "greedy.g.test"
	over.ReadRows = 2
	backend = widgetBackend()
	backend.aggregateRows = 3
	_, err = r.Invoke(context.Background(), over, testInput(), backend)
	if !errors.Is(err, ErrReadBudget) {
		t.Fatalf("over the row budget: err = %v, want a budget trip", err)
	}
	// The trip is the function's fault, never the caller's input: a
	// ValidationError in its chain would answer the caller 422 on a field
	// it never sent.
	if ve := (*substrate.ValidationError)(nil); errors.As(err, &ve) {
		t.Fatalf("over the row budget: the trip carries the read's ValidationError %v", ve)
	}
	// The read's advice to raise maxBuckets cannot help: the row budget
	// lowers it again. The trip names the budget that does.
	if msg := err.Error(); strings.Contains(msg, "raise maxBuckets") || !strings.Contains(msg, "permissions.reads.budgets.rows") {
		t.Fatalf("over the row budget: %q; want the row budget's remedy, not the read's", msg)
	}
	if backend.aggregatesRefused != 1 || len(backend.aggregates) != 1 || backend.aggregates[0].Aggregate.Budget.MaxBuckets != 2 {
		t.Fatalf("over the row budget: %d reads, %d refused before any work, want the one read refused at maxBuckets 2",
			len(backend.aggregates), backend.aggregatesRefused)
	}

	// The request's own budget, under the rows left, is sent as written, and
	// its refusal is the read's error, not a trip.
	own := spec
	own.Function = "tight.g.test"
	own.Source = `
def main(input, host):
    try:
        host.records.aggregate({"filter": {"kinds": ["widget"]},
            "aggregate": {"metric": {"ref": "m"}, "budget": {"maxBuckets": 2}}})
    except Exception as e:
        return {"output": {"refused": str(e)}}
    return {"output": {}}
`
	backend = widgetBackend()
	backend.aggregateRows = 3
	res, err = r.Invoke(context.Background(), own, testInput(), backend)
	if err != nil {
		t.Fatalf("a refusal of the request's own budget: %v", err)
	}
	if out, _ := res.Output.(map[string]any); !strings.Contains(fmt.Sprint(out["refused"]), "maxBuckets") ||
		backend.aggregates[0].Aggregate.Budget.MaxBuckets != 2 {
		t.Fatalf("a refusal of the request's own budget: output %v, sent %+v", res.Output, backend.aggregates[0].Aggregate.Budget)
	}
}

// A list's reverse read is held like its kinds: the targets of
// filter.referencing name records of a kind the allowlist must cover, since
// the page says which records point at them. A target the allowlist covers
// reads; one it does not trips before the backend is asked.
func TestListReferencingIsHeldToTheAllowlist(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "reverse.g.test", Runtime: "python", TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"}, ReadRows: 10,
	}
	for _, x := range []struct {
		target string
		trips  bool
	}{{"g.test/widgets/widget/w1", false}, {"g.test/secret/thing/x", true}} {
		spec.Source = "def main(input, host):\n    host.records._host.list(filter={\"kinds\": [\"widget\"], \"referencing\": {\"ref\": \"" +
			x.target + "\"}})\n    return {\"effects\": []}\n"
		backend := widgetBackend()
		_, err := r.Invoke(context.Background(), spec, testInput(), backend)
		if x.trips && (!errors.Is(err, ErrReadForbidden) || len(backend.orderBys) != 0) {
			t.Errorf("referencing %s: err = %v, lists served %d; want a read trip before the backend", x.target, err, len(backend.orderBys))
		}
		if !x.trips && (err != nil || len(backend.orderBys) != 1) {
			t.Errorf("referencing %s: err = %v, lists served %d; want the one list", x.target, err, len(backend.orderBys))
		}
	}
}

// TestListReferencingTheDeliveredRecordIsAllowed: a trigger fires a body on
// kinds its reads do not grant, and host.observed.reconcile finds what the
// body produced from the delivered record by a reverse read from it. That
// read passes; one from another record of the same kind, or from the same
// path in a call that carries no delivery, still trips.
func TestListReferencingTheDeliveredRecordIsAllowed(t *testing.T) {
	r := New()
	spec := Spec{
		Repository: "t1", Function: "reverse.g.test", Runtime: "python", TimeoutMs: 5000,
		ReadTypes: []string{"g.test/widgets/widget"}, ReadRows: 10,
	}
	delivery := testInput()
	delivery.Envelope["change"] = map[string]any{"kind": "g.test/secret/thing", "id": "x", "op": "delete", "seq": int64(7)}
	delivery.Envelope["record"] = nil
	call := Input{Mode: ModeCall, Args: map[string]any{}}
	for _, x := range []struct {
		name   string
		in     Input
		target string
		trips  bool
	}{
		{"the delivered record", delivery, "g.test/secret/thing/x", false},
		{"another record of its kind", delivery, "g.test/secret/thing/y", true},
		{"the same path in a call", call, "g.test/secret/thing/x", true},
	} {
		spec.Source = "def main(input, host):\n    host.records._host.list(filter={\"kinds\": [\"widget\"], \"referencing\": {\"ref\": \"" +
			x.target + "\"}})\n    return {\"effects\": []}\n"
		backend := widgetBackend()
		_, err := r.Invoke(context.Background(), spec, x.in, backend)
		if x.trips && (!errors.Is(err, ErrReadForbidden) || len(backend.orderBys) != 0) {
			t.Errorf("%s: err = %v, lists served %d; want a read trip before the backend", x.name, err, len(backend.orderBys))
		}
		if !x.trips && (err != nil || len(backend.orderBys) != 1) {
			t.Errorf("%s: err = %v, lists served %d; want the one list", x.name, err, len(backend.orderBys))
		}
	}
}
