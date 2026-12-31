package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// testNow is the fixed clock every golden table renders against.
var testNow = time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)

// fakeSubstrate implements the REST subset the CLI talks to (the contract
// "REST wire contract"): the records route in its four modes over the kind
// registry and one data kind, the record path, tokens, changes.
type fakeSubstrate struct {
	mu      sync.Mutex
	records map[string]*substrate.Record

	// formerIDs is the `former_ids` trail a merge left behind: former id → the
	// id the record now lives under. Flattened, so one hop always suffices. A
	// read addressed at a key in here returns the canonical record with
	// `canonicalId` set — the only time that field is on the wire at all.
	formerIDs map[string]string

	// marks is the mark block per record, served beside the
	// record's own fields on a single-record GET and NEVER on a list — the
	// asymmetry is the contract, so the fake keeps it.
	marks map[string]map[string]statusProperty

	// compactCursors is how many list continuations (a list with `after`) the
	// fake refuses with 410 compacted, the way a server that can no longer
	// resume a cursor does, before it serves them again; cursorStatus, when
	// non-zero, refuses every continuation with it instead (a 422 for another
	// filter). continuations counts the continuations it was sent.
	compactCursors int
	cursorStatus   int
	continuations  int

	// extraTypes are registry rows appended to fakeRegistry on the types read.
	// Empty by default so the golden `types` table is unaffected; the
	// shipped-example apply test seeds the `trigger` type here so the real
	// resolver can route triggers.yaml.
	extraTypes []map[string]any

	// beforeRehomed makes the core collections answer as a server that does not
	// know the `rehomed` key of a write.
	beforeRehomed bool

	// heldMappings is what the vocabulary apply reports held back when the
	// request carries `holdWaitingMappings`.
	heldMappings []substrate.SuggestedMapping

	// authStatus, when non-zero, makes the door (register, login, the
	// credential changes, mint) fail with it.
	authStatus int
	// retryAfter is the Retry-After a 429 carries; empty means 5 seconds.
	retryAfter string
	// paceRegisterOnce refuses the FIRST registration commit with a paced 429,
	// the way the door's rate limiter does when the enrollment before it was a
	// second ago.
	paceRegisterOnce bool
	// olderServerKey, when set, is the recovery key a server below `auth`
	// revision 2 answers a registration with.
	olderServerKey string
	// revokeStatus, when non-zero, makes DELETE /tokens/{id} fail with it.
	revokeStatus                                 int
	totpDisabled, totpEnrollmentRequired, closed bool
	// noInvite makes it answer `registration.inviteRequired: false` — the
	// local substrate with no SUBSTRATE_INVITE_CODE, which reads none.
	noInvite bool
	// noFactor is an account registered without a second factor: a login
	// with no code signs in rather than being asked for one.
	noFactor bool
	// repositories, when set, are the repositories the person signing in may
	// open: a login naming none of them is answered 409 repository_required
	// with the list, as the door answers a person in several.
	repositories []string
	// changes is the ndjson watch payload (one substrate.Change per row).
	changes []substrate.Change
	// catalog is GET /api/v1/catalog's items, and shipped is GET
	// /api/v1/vocabulary/upgrade's. shippedStatus, when non-zero, fails the
	// shipped read with it: the server that previews no boot upgrade.
	catalog       []substrate.CatalogItem
	shipped       []substrate.ShippedUpgrade
	shippedStatus int
	// exportTar is the archive GET /api/v1/export streams, and exportName
	// the file name its Content-Disposition offers (export_test.go).
	exportTar  []byte
	exportName string

	// domainRecordPublished makes the domain check pass; until then it
	// fails with a reason (domain_test.go).
	domainRecordPublished bool
	// publishProven makes the publishing authority's record seen, and
	// publishBlockers is what the plan says blocks a publish; releaseUnchanged
	// refuses a release as nothing changed (publishown_test.go).
	publishProven    bool
	publishBlockers  []string
	releaseUnchanged bool
	// plan is POST /api/v1/vocabulary/plan's answer: the conversion plan the
	// apply would run, which `apply --allow-data-loss` confirms by its hash.
	plan substrate.VocabularyPlan
	// vocabularyDelay holds the vocabulary apply's and the plan's answer back
	// this long, as a server admitting a large batch does.
	vocabularyDelay time.Duration
	// progress is what the reads of GET /api/v1/vocabulary/progress answer in
	// turn, the last one for good; none is a server without the route.
	progress []substrate.DeclarationProgress
	// installRefusesLossy makes a bare POST .../add of a published package
	// (no confirmation in the body) answer the server's 403 `lossy`, as a
	// lossy plan does.
	installRefusesLossy bool
	// putValidation, when set, makes a record write answer the server's 422
	// validation envelope carrying these problems — the refusal `apply` meets
	// when a document types a property wrong.
	putValidation []string
	// parked is every trigger's parked deliveries, served by GET
	// .../trigger/{id}/parked; bundles is GET .../bundle/status's items, and
	// GET .../bundle/{id}/status answers the one whose id matches.
	parked  []substrate.TriggerFailure
	bundles []substrate.BundleStatus
	// vocabularyCheck makes the vocabulary apply refuse what the server's
	// admission refuses before it resolves anything: the documents parse and
	// build package by package through the engine's own functions
	// (vocabulary.ParseDocuments, vocabulary.BuildEachPackage), and a refusal
	// answers the 422 internal/api writes (writeValidation).
	vocabularyCheck bool

	// aggregateAnswer is the aggregate read's answer, written verbatim; empty
	// means fakeAggregateAnswer. lastAggregate and lastDownsample are the
	// parameters the last aggregate read carried, decoded strictly.
	aggregateAnswer string
	lastAggregate   *substrate.Aggregate
	lastDownsample  *substrate.Downsample
	// bareKinds is every kind the fake refused as a bare name. The watch
	// stream refuses one in a frame after the opening line, which no status
	// code carries, so a test reads the refusal here.
	bareKinds []string

	requests  []string
	lastBody  map[string]json.RawMessage
	lastAuth  string
	lastQuery url.Values
}

func newFake(t *testing.T) (*fakeSubstrate, *httptest.Server) {
	t.Helper()
	f := &fakeSubstrate{
		records:   map[string]*substrate.Record{},
		formerIDs: map[string]string{},
		marks:     map[string]map[string]statusProperty{},
	}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeSubstrate) seed(e *substrate.Record) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[e.ID] = e
}

// seedMeta records the marks a single-record GET of id will carry.
func (f *fakeSubstrate) seedMeta(id string, meta map[string]statusProperty) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marks[id] = meta
}

func (f *fakeSubstrate) record(id string) *substrate.Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.records[id]
}

func (f *fakeSubstrate) noteRequest(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// The records route names its kind inside `filter`, so the recorded line
	// carries the kinds after the path — a test asserting WHICH kind was read
	// has one string to compare, the way it had one path before.
	line := r.Method + " " + r.URL.Path
	if r.URL.Path == pathRecords && r.Method == http.MethodGet {
		var flt substrate.Filter
		_ = json.Unmarshal([]byte(r.URL.Query().Get("filter")), &flt)
		line += "?kinds=" + strings.Join(flt.Kinds, ",")
	}
	f.requests = append(f.requests, line)
	f.lastAuth = r.Header.Get("Authorization")
	f.lastQuery = r.URL.Query()
	f.lastBody = nil
	if r.Body != nil {
		var body map[string]json.RawMessage
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			f.lastBody = body
		}
	}
}

// doorRequests is the recorded traffic MINUS the discovery probe: the door
// reads GET /.well-known/substrate/server.json before it asks a person for a
// code, and a test about the registration gesture is not about that read.
// The probe itself is asserted where it decides something.
func (f *fakeSubstrate) doorRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.requests))
	for _, r := range f.requests {
		if r != "GET /.well-known/substrate/server.json" {
			out = append(out, r)
		}
	}
	return out
}

// discoveryReads counts the probe doorRequests hides: one gesture reads the
// door once, however many answers it needs from it.
func (f *fakeSubstrate) discoveryReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r == "GET /.well-known/substrate/server.json" {
			n++
		}
	}
	return n
}

func (f *fakeSubstrate) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/substrate/server.json", f.handleDiscovery)
	// THE RECORDS ROUTE: every list, the ranked read and the kind-scoped tail
	// are one GET told apart by its parameters, and the id-less create is the
	// POST beside it. The kind rides in `filter.kinds` (or the body), never in
	// the path — a three-segment path is the 404 catch-all here as it is on
	// the server.
	mux.HandleFunc("GET "+pathRecords, f.handleRecords)
	mux.HandleFunc("POST "+pathRecords, f.handlePost)
	mux.HandleFunc("POST /api/v1/vocabulary/apply", f.handleVocabularyApply)
	mux.HandleFunc("GET "+pathVocabularyProgress, f.handleVocabularyProgress)
	mux.HandleFunc("GET /api/v1/changes", f.handleChanges)
	// The door, BESIDE the versioned API and outside every prefix: no
	// repository segment anywhere, because registration has none yet and
	// everything after it takes one from the token.
	mux.HandleFunc("POST /register/enroll", f.handleRegisterEnroll)
	mux.HandleFunc("POST /register", f.handleRegister)
	mux.HandleFunc("POST /login", f.handleLogin)
	mux.HandleFunc("POST "+pathSignOutAll, f.handleSignOutEverywhere)
	mux.HandleFunc("POST "+pathRename, f.handleRename)
	mux.HandleFunc("POST /tokens", f.handleMint)
	mux.HandleFunc("GET /tokens", f.handleTokens)
	mux.HandleFunc("DELETE /tokens/{id}", f.handleRevoke)
	mux.HandleFunc("GET "+tasksPath+"/{id}", f.handleGet)
	// One stored declaration, read the way `apply` completes a partial one.
	mux.HandleFunc("GET "+apiPrefix+"/"+vocabulary.PackageCore+"/{name}/{id}", f.handleGet)
	mux.HandleFunc("PUT "+tasksPath+"/{id}", f.handlePut)
	mux.HandleFunc("PATCH "+tasksPath+"/{id}", f.handlePatch)
	mux.HandleFunc("DELETE "+tasksPath+"/{id}", f.handleDelete)
	mux.HandleFunc("POST "+tasksPath+"/{id}/pin", f.handleMark)
	mux.HandleFunc("POST "+tasksPath+"/{id}/release", f.handleMark)
	// The shipped-example apply test writes triggers as ordinary data records
	// in substrate.reamde.dev/core; a generic collection store answers those puts.
	mux.HandleFunc("GET "+triggerColPath+"/{id}", f.handleTriggerGet)
	mux.HandleFunc("PUT "+triggerColPath+"/{id}", f.handleTriggerPut)
	// A bundle's settings are data records too, and their ids carry slashes
	// (the bundle id is the prefix), so they arrive percent-encoded in ONE
	// segment — which is what the shipped-example apply proves.
	mux.HandleFunc("GET "+settingColPath+"/{id}", f.handleTriggerGet)
	mux.HandleFunc("PUT "+settingColPath+"/{id}", f.handleTriggerPut)
	// And the shipped example's own data record, a bundle kind's collection:
	// the apply routes it through the registry like any other record.
	mux.HandleFunc("GET "+digestColPath+"/{id}", f.handleTriggerGet)
	mux.HandleFunc("PUT "+digestColPath+"/{id}", f.handleTriggerPut)
	// The trigger DELIVERY verbs, at the resource: they hang off
	// substrate.reamde.dev/core and NOWHERE else here, so a client still riding the
	// retired automation.substrate.reamde.dev spelling falls through to the 404 catch-all
	// rather than passing quietly.
	mux.HandleFunc("GET "+triggerColPath+"/status", f.handleTriggerStatus)
	mux.HandleFunc("GET "+triggerColPath+"/{id}/parked", f.handleTriggerParked)
	mux.HandleFunc("GET "+bundleColPath+"/status", f.handleBundleList)
	mux.HandleFunc("GET "+bundleColPath+"/{id}/status", f.handleBundleStatus)
	// The synchronization read: cross-kind, at the version root.
	mux.HandleFunc("GET /api/v1/sync/status", f.handleSyncStatus)
	mux.HandleFunc("POST "+triggerColPath+"/{id}/run", f.handleTriggerRun)
	mux.HandleFunc("POST "+triggerColPath+"/{id}/wake", f.handleTriggerWake)
	// The add route: a sample is rehomed and answered with the LANDED
	// bundle's status, whose id is the repository's own authority; a
	// published package lands as named. The body, when there is one, is the
	// confirmation of a lossy plan, kept in lastBody for the test.
	mux.HandleFunc("POST /api/v1/catalog/{id}/add", f.handleCatalogAdd)
	mux.HandleFunc("POST /api/v1/vocabulary/plan", f.handleVocabularyPlan)
	mux.HandleFunc("GET /api/v1/catalog", f.handleCatalog)
	mux.HandleFunc("GET /api/v1/catalog/{id}", f.handleCatalogEntry)
	mux.HandleFunc("GET /api/v1/vocabulary/upgrade", f.handleShippedUpgrade)
	mux.HandleFunc("GET /api/v1/retention", f.handleRetention)
	// The recovery export: a tar the test seeds (export_test.go).
	mux.HandleFunc("GET /api/v1/export", f.handleExport)
	// Domain verification (domain_test.go).
	mux.HandleFunc("POST /api/v1/repository/domain", f.handleDomain)
	mux.HandleFunc("POST /api/v1/repository/domain/verify", f.handleDomainVerify)
	// Publishing one of the repository's own packages (publishown_test.go).
	mux.HandleFunc("POST "+pathPublish, f.handlePublish)
	mux.HandleFunc("POST "+pathRelease, f.handleRelease)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.noteRequest(r)
		writeError(w, http.StatusNotFound, "not_found", "no such route: "+r.URL.Path, nil)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// refuseContinuation answers a list continuation the way compactCursors and
// cursorStatus say, and reports whether it did. The caller holds f.mu.
func (f *fakeSubstrate) refuseContinuation(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("after") == "" {
		return false
	}
	f.continuations++
	switch {
	case f.cursorStatus != 0:
		writeError(w, f.cursorStatus, "validation", "the cursor was minted for another filter or order", nil)
		return true
	case f.compactCursors > 0:
		f.compactCursors--
		writeJSON(w, http.StatusGone, map[string]any{"error": map[string]any{
			"code": "compacted", "message": "the cursor was minted by another version of the server's paging; list again",
			"head": fakeHead, "generation": fakeGeneration,
		}})
		return true
	}
	return false
}

func writeError(w http.ResponseWriter, status int, code, msg string, problems []string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": msg, "problems": problems,
	}})
}

// writeValidation answers a validation refusal the way internal/api writes
// one: the engine's problem strings, the message they fold into, AND the same
// problems field-addressed, each split on its first ": ".
func writeValidation(w http.ResponseWriter, problems []string) {
	details := make([]map[string]string, len(problems))
	for i, p := range problems {
		path, msg, ok := strings.Cut(p, ": ")
		if !ok {
			path, msg = "", p
		}
		details[i] = map[string]string{"path": path, "message": msg}
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
		"code":     "validation",
		"message":  fmt.Sprintf("substrate: validation failed: %v", problems),
		"problems": problems, "problemDetails": details,
	}})
}

// The kinds and paths the tests spell out. The registry is the `kind` kind
// and the one data kind is `task` in `samples.substrate.reamde.dev/tasks`,
// since the shipped vocabulary is split by subject domain rather than
// gathered under a single `vocab` authority; both LIST through the records
// route, so typesPath is what the fake records for a registry read. A record
// path is the kind reference plus the id (decision 0033), and the trigger
// records and their delivery verbs hang off `trigger`.
const (
	taskKind       = "samples.substrate.reamde.dev/tasks/task"
	alertKind      = "substrate.reamde.dev/core/alert"
	typesPath      = pathRecords + "?kinds=" + kindKind
	tasksPath      = "/api/v1/" + taskKind
	triggerColPath = "/api/v1/substrate.reamde.dev/core/trigger"
	settingColPath = "/api/v1/substrate.reamde.dev/core/setting"
	bundleColPath  = "/api/v1/substrate.reamde.dev/core/bundle"
	digestColPath  = "/api/v1/samples.substrate.reamde.dev/readinglist/digest"
)

// listOf is the line the fake records for a list of one kind.
func listOf(kind string) string {
	return "GET " + pathRecords + "?kinds=" + kind
}

// typeRecord builds one registry row. `pkg` is the PACKAGE IDENTITY
// (`{authority}/{package}`): a row carries the two apart, and its id is the
// kind reference, which is the package identity plus the name.
func typeRecord(name, pkg, source string, definition map[string]any) map[string]any {
	authority, pkgName := vocabulary.SplitPackageRef(pkg)
	// THE PROPERTIES ARE THE DECLARATION: a kind record carries its names
	// object and its declared properties directly, never a `definition` blob.
	properties := map[string]any{
		"authority": authority, "package": pkgName,
		"names":   map[string]any{"singular": name},
		"version": 1, "source": source,
	}
	for k, v := range definition {
		properties[k] = v
	}
	return map[string]any{
		"id":         pkg + "/" + name,
		"kind":       "substrate.reamde.dev/core/kind",
		"properties": properties,
	}
}

func builtin(name, pkg string) map[string]any {
	return typeRecord(name, pkg, "builtin", nil)
}

func installed(name, pkg string) map[string]any {
	return typeRecord(name, pkg, "installed", nil)
}

// taskDefinition is the one declaration the fake registry carries, because the
// STATE column has no other source: a state is a property, so `lifecycle: open`
// in a record's properties looks exactly like `detail: rack layout` until the
// declaration says which is which. The name is deliberately NOT the shipped
// `status` — the column reads the declaration, not a word the CLI knows.
var taskDefinition = map[string]any{
	"properties": map[string]any{
		"detail": map[string]any{"type": "string"},
		"lifecycle": map[string]any{
			"type":   "state",
			"states": []string{"open", "done"},
		},
	},
}

// fakeRegistry is a slice of a real repository's registry under the pinned naming
// scheme: the substrate's own machinery in `core`, the shipped vocabulary
// split across `people`/`messaging`/`calendar`/`tasks`, one invented `library`
// vocabulary authority, and two installed connector authorities. Nothing
// shipped is an installed authority any more, so `installed` here means a
// connector, always.
//
// The two connector authorities are what make the ambiguity path real rather
// than hypothetical: every connector installs a type named exactly `syncrun` in
// its own authority, so `syncrun` can never resolve bare, while `person`,
// `task`, `calendarevent` and `book` each still belong to exactly one authority
// and must.
var fakeRegistry = []map[string]any{
	// The `connector`/`connectoraccount` core mirrors were removed at the v1
	// freeze — a connection is an accountconfig-trait
	// record now, so the fake registry no longer advertises those kinds.
	builtin("recordmerge", "substrate.reamde.dev/core"),
	builtin("recordsplit", "substrate.reamde.dev/core"),
	builtin("kind", "substrate.reamde.dev/core"),
	builtin("token", "substrate.reamde.dev/core"),
	builtin("person", "samples.substrate.reamde.dev/people"),
	builtin("organization", "samples.substrate.reamde.dev/people"),
	builtin("conversationmessage", "samples.substrate.reamde.dev/messaging"),
	builtin("calendarevent", "samples.substrate.reamde.dev/calendar"),
	builtin("calendareventseries", "samples.substrate.reamde.dev/calendar"),
	typeRecord("task", "samples.substrate.reamde.dev/tasks", "builtin", taskDefinition),
	// `library` is the fake's own vocabulary authority (nothing shipped by that
	// name), and its five kinds are what a bare name resolves against.
	builtin("book", "library.substrate.reamde.dev/library"),
	builtin("bookseries", "library.substrate.reamde.dev/library"),
	builtin("movie", "library.substrate.reamde.dev/library"),
	builtin("podcast", "library.substrate.reamde.dev/library"),
	builtin("tvseries", "library.substrate.reamde.dev/library"),
	installed("syncrun", "google.connectors.substrate.reamde.dev/google"),
	installed("syncrun", "slack.connectors.substrate.reamde.dev/slack"),
}

// fakeTypesPageSize and fakeTypesMaxPage mirror the engine's defaultPageSize
// and maxPageSize: the registry is an ordinary collection, so it pages like
// one, and a client that ignores the cursor sees only the first page.
const (
	fakeTypesPageSize = 50
	fakeTypesMaxPage  = 500
)

// handleTypes serves the registry the way the collection list does: newest
// first (the engine orders created_at DESC, and an installed bundle's types
// are the newest rows), `first` capped at maxPageSize, and an opaque cursor
// that is absent once the walk is exhausted.
func (f *fakeSubstrate) handleTypes(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	registry := append(append([]map[string]any{}, f.extraTypes...), fakeRegistry...)
	refused := f.refuseContinuation(w, r)
	f.mu.Unlock()
	if refused {
		return
	}

	first := fakeTypesPageSize
	if raw := r.URL.Query().Get("first"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "first must be a positive integer", nil)
			return
		}
		first = min(n, fakeTypesMaxPage)
	}
	start := 0
	if after := r.URL.Query().Get("after"); after != "" {
		n, err := strconv.Atoi(after)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "unknown cursor "+after, nil)
			return
		}
		start = min(n, len(registry))
	}
	end := min(start+first, len(registry))
	page := map[string]any{"records": registry[start:end], "head": fakeHead, "generation": fakeGeneration}
	if end < len(registry) {
		page["cursor"] = strconv.Itoa(end)
	}
	writeJSON(w, http.StatusOK, page)
}

// handleVocabularyApply is the batch schema verb: it records the documents and
// answers one schema record per document, the way the engine does.
func (f *fakeSubstrate) handleVocabularyApply(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.hold()
	f.mu.Lock()
	defer f.mu.Unlock()
	var req struct {
		Documents []map[string]any `json:"documents"`
	}
	raw, ok := f.lastBody["documents"]
	if !ok || json.Unmarshal(raw, &req.Documents) != nil || len(req.Documents) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation", "no documents", nil)
		return
	}
	if f.vocabularyCheck {
		docs, err := vocabulary.ParseDocuments(req.Documents)
		if err == nil {
			_, err = vocabulary.BuildEachPackage(docs, func(string) string { return vocabulary.SourceInstalled })
		}
		var ve *substrate.ValidationError
		if errors.As(err, &ve) {
			writeValidation(w, ve.Problems)
			return
		}
	}
	ents := make([]*substrate.Record, 0, len(req.Documents))
	for _, d := range req.Documents {
		meta, _ := d["metadata"].(map[string]any)
		id, _ := meta["id"].(string)
		kind, _ := d["kind"].(string)
		ents = append(ents, &substrate.Record{ID: id, Kind: kind, Version: 1})
	}
	out := map[string]any{"records": ents}
	if _, hold := f.lastBody["holdWaitingMappings"]; hold && len(f.heldMappings) > 0 {
		out["heldMappings"] = f.heldMappings
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCatalog serves the seeded catalog listing, the shape the API answers:
// each shipped bundle with `installed` and the `upgrade` preview beside it.
func (f *fakeSubstrate) handleCatalog(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	writeJSON(w, http.StatusOK, substrate.Listed(f.catalog))
}

// handleCatalogEntry serves one entry of the seeded catalog, or the 404 the
// API answers for an id it does not list.
func (f *fakeSubstrate) handleCatalogEntry(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	for _, e := range f.catalog {
		if e.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, e)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"code": "not_found", "message": "no such catalog entry"}})
}

// handleCatalogAdd stands in for the add route, which the package's keeper
// steers: a sample (every one is under the samples authority) is copied, and
// anything else is its publisher's.
func (f *fakeSubstrate) handleCatalogAdd(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if strings.HasPrefix(r.PathValue("id"), "samples.substrate.reamde.dev/") {
		f.copySample(w, r)
		return
	}
	f.mu.Lock()
	_, confirmed := f.lastBody["confirm"]
	refuse := f.installRefusesLossy && !confirmed
	f.mu.Unlock()
	if refuse {
		writeError(w, http.StatusForbidden, "lossy", "the change removes values from the fold and runs only with a confirmation carrying the previewed planHash and changelogSeq", nil)
		return
	}
	id := r.PathValue("id")
	pkg := id
	if _, after, ok := strings.Cut(id, "/"); ok {
		pkg = after
	}
	writeJSON(w, http.StatusOK, substrate.BundleStatus{
		ID: id, Name: pkg, Authority: strings.TrimSuffix(id, "/"+pkg),
		Package: pkg, Installed: true, Enabled: true, Kinds: 3,
	})
}

// hold waits out vocabularyDelay outside the lock, so the fake answers
// everything else while one vocabulary request is held.
func (f *fakeSubstrate) hold() {
	f.mu.Lock()
	delay := f.vocabularyDelay
	f.mu.Unlock()
	time.Sleep(delay)
}

// handleVocabularyPlan serves the apply preview the harness seeded.
func (f *fakeSubstrate) handleVocabularyPlan(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.hold()
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.lastBody["documents"]; !ok {
		writeError(w, http.StatusUnprocessableEntity, "validation", "no documents", nil)
		return
	}
	writeJSON(w, http.StatusOK, f.plan)
}

// handleShippedUpgrade serves the boot upgrade's preview, or the refusal a
// server without it gives.
func (f *fakeSubstrate) handleShippedUpgrade(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.shippedStatus != 0 {
		writeError(w, f.shippedStatus, "unsupported", "this service does not preview the shipped upgrade", nil)
		return
	}
	writeJSON(w, http.StatusOK, substrate.Listed(f.shipped))
}

// copySample answers a sample's add with the status of the bundle as it
// LANDED: the sample's package under this repository's own authority, never
// the shipped id the request named.
func (f *fakeSubstrate) copySample(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pkg := id
	if _, after, ok := strings.Cut(id, "/"); ok {
		pkg = after
	}
	// The response carries the SUGGESTED MAPPINGS the door decided on: one
	// landed, one waiting, so the printed report has both lines to show
	// (decision record 0049). Their ids and targets are REHOMED, as the door
	// reports them: what lands is this repository's own declaration, and a
	// line naming the placeholder would send the reader to a kind that does
	// not exist.
	writeJSON(w, http.StatusOK, struct {
		substrate.BundleStatus
		SuggestedMappings []substrate.SuggestedMapping `json:"suggestedMappings"`
	}{
		BundleStatus: substrate.BundleStatus{
			ID: "geoah.example.com/" + pkg, Name: pkg, Authority: "geoah.example.com",
			Package: pkg, Installed: true, Enabled: true, Kinds: 3,
		},
		SuggestedMappings: []substrate.SuggestedMapping{
			{
				ID:      "geoah.example.com/" + pkg + "/githubuserperson",
				From:    "providers.substrate.reamde.dev/github/user",
				To:      "geoah.example.com/" + pkg + "/person",
				Package: "providers.substrate.reamde.dev/github",
				State:   substrate.SuggestedMappingLanded,
			},
			{
				ID:      "geoah.example.com/" + pkg + "/linearissuetask",
				From:    "providers.substrate.reamde.dev/linear/issue",
				To:      "geoah.example.com/" + pkg + "/task",
				Package: "providers.substrate.reamde.dev/linear",
				State:   substrate.SuggestedMappingWaiting,
			},
		},
	})
}

// fakeSecret is what every mint hands back once. The format is the substrate's
// own: `substrate_tok_<hex>`, and nothing about it names a repository.
var fakeSecret = "substrate_tok_" + strings.Repeat("a", 40)

// authFails makes the door refuse: the shared 401 (or a 429 with Retry-After)
// every unauthenticated auth path answers with.
func (f *fakeSubstrate) authFails(w http.ResponseWriter) bool {
	switch f.authStatus {
	case 0:
		return false
	case http.StatusTooManyRequests:
		f.paced(w)
	default:
		writeError(w, f.authStatus, "auth", "invalid username, password or code", nil)
	}
	return true
}

// paced is the door's rate-limited refusal, Retry-After and all.
func (f *fakeSubstrate) paced(w http.ResponseWriter) {
	after := f.retryAfter
	if after == "" {
		after = "5"
	}
	w.Header().Set("Retry-After", after)
	writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests", nil)
}

// handleRegisterEnroll issues a TOTP enrollment and writes NOTHING, exactly as
// the substrate does: the caller holds the seed and hands it back with a code.
// handleDiscovery serves the slice of GET /.well-known/substrate/server.json
// the door reads: whether this deployment reads an invite code and whether it
// verifies a second factor at all.
func (f *fakeSubstrate) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"registration": map[string]any{
			"inviteRequired":         !f.noInvite,
			"totpRequired":           !f.totpDisabled,
			"totpEnrollmentRequired": f.totpEnrollmentRequired,
			"closed":                 f.closed,
		},
	})
}

func (f *fakeSubstrate) handleRegisterEnroll(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.authFails(w) {
		return
	}
	writeJSON(w, http.StatusOK, substrate.TOTPEnrollment{
		Secret: fakeTOTPSecret, URI: fakeOtpauthURI,
	})
}

func (f *fakeSubstrate) handleRegister(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.paceRegisterOnce {
		f.paceRegisterOnce = false
		f.paced(w)
		return
	}
	if f.authFails(w) {
		return
	}
	var label string
	_ = json.Unmarshal(f.lastBody["label"], &label)
	// The names the way the server answers them: as sent when they carry a
	// dot, else that label under the host the request reached, as a server
	// with no public URL finds it, and the repository named after the person
	// unless the request names it.
	identity, repository := f.names(r)
	answer := map[string]any{
		"token":      substrate.TokenInfo{ID: "tk01", Label: label, Created: testNow},
		"secret":     fakeSecret,
		"repository": repository,
		"identity":   identity,
	}
	if f.olderServerKey != "" {
		answer["recoveryKey"] = f.olderServerKey
		answer["recoveryPublicKey"] = "age1older"
	}
	writeJSON(w, http.StatusCreated, answer)
}

// names reads a door request's person and repository as the server
// completes them.
func (f *fakeSubstrate) names(r *http.Request) (identity, repository string) {
	_ = json.Unmarshal(f.lastBody["identity"], &identity)
	_ = json.Unmarshal(f.lastBody["repository"], &repository)
	identity = vocabulary.NameRule{}.Lookup(identity, r.Host)
	if repository == "" {
		return identity, identity
	}
	return identity, vocabulary.NameRule{}.Lookup(repository, r.Host)
}

// handleLogin mints a token record and hands back its secret once. There is no
// session beside it — a login IS a mint.
func (f *fakeSubstrate) handleLogin(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.authFails(w) {
		return
	}
	// The two-step sign-in: an account with a second factor answers a login
	// that carries no code with totp_required, as the door does once the
	// password is right.
	var code string
	_ = json.Unmarshal(f.lastBody["totpCode"], &code)
	if code == "" && !f.totpDisabled && !f.noFactor {
		writeError(w, http.StatusUnauthorized, "totp_required", "a code from your authenticator is required", nil)
		return
	}
	var label, named string
	_ = json.Unmarshal(f.lastBody["label"], &label)
	_ = json.Unmarshal(f.lastBody["repository"], &named)
	if named == "" && len(f.repositories) > 0 {
		choices := make([]substrate.RepositoryChoice, len(f.repositories))
		for i, name := range f.repositories {
			choices[i] = substrate.RepositoryChoice{ID: fmt.Sprintf("rnd-%d", i), Name: name}
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]any{
			"code": "conflict", "reason": substrate.ReasonRepositoryRequired,
			"message": "name the repository to open", "repositories": choices,
		}})
		return
	}
	identity, repository := f.names(r)
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      substrate.TokenInfo{ID: "tk01", Label: label, Created: testNow},
		"secret":     fakeSecret,
		"repository": repository,
		"identity":   identity,
	})
}

// handleRename answers as the rename door does: the same two-step code, then
// the repository under the name it was given, the old one held 90 days.
func (f *fakeSubstrate) handleRename(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.authFails(w) {
		return
	}
	var code, repository, name string
	_ = json.Unmarshal(f.lastBody["totpCode"], &code)
	_ = json.Unmarshal(f.lastBody["repository"], &repository)
	_ = json.Unmarshal(f.lastBody["name"], &name)
	if code == "" && !f.totpDisabled && !f.noFactor {
		writeError(w, http.StatusUnauthorized, "totp_required", "a code from your authenticator is required", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": "rnd-0123456789abcdef", "name": name,
		"formerNames": []any{map[string]any{"name": repository, "until": "2027-02-11T12:00:00Z"}},
	})
}

// handleSignOutEverywhere answers as the door does: the same two-step code,
// then the count of tokens it ended.
func (f *fakeSubstrate) handleSignOutEverywhere(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.authFails(w) {
		return
	}
	var code string
	_ = json.Unmarshal(f.lastBody["totpCode"], &code)
	if code == "" && !f.totpDisabled && !f.noFactor {
		writeError(w, http.StatusUnauthorized, "totp_required", "a code from your authenticator is required", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identity": "geoah.example.com", "signedOut": 3})
}

func (f *fakeSubstrate) handleMint(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.authStatus != 0 {
		writeError(w, f.authStatus, "auth", "invalid token", nil)
		return
	}
	var body struct {
		Label     string     `json:"label"`
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	_ = json.Unmarshal(f.lastBody["label"], &body.Label)
	_ = json.Unmarshal(f.lastBody["expiresAt"], &body.ExpiresAt)
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": substrate.TokenInfo{
			ID: "tk02", Label: body.Label, Created: testNow, ExpiresAt: body.ExpiresAt,
		},
		"secret": fakeSecret,
	})
}

func (f *fakeSubstrate) handleTokens(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	expires, used, recorded := testNow.Add(720*time.Hour), testNow.Add(-time.Hour), testNow.Add(-time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{"items": []substrate.TokenInfo{
		{ID: "tk01", Label: "substratectl@laptop", Created: testNow.Add(-48 * time.Hour), LastUsedAt: &used, UsesRecordedFrom: &recorded},
		{ID: "tk02", Label: "backup-script", Created: testNow.Add(-time.Hour), ExpiresAt: &expires, UsesRecordedFrom: &recorded, NeverUsed: true},
	}})
}

func (f *fakeSubstrate) handleRevoke(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if f.revokeStatus != 0 {
		writeError(w, f.revokeStatus, "not_found", "no such token", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id")})
}

// fakeOtpauthURI and fakeTOTPSecret are the enrollment the door issues once.
const (
	fakeTOTPSecret = "JBSWY3DPEHPK3PXP"
	fakeOtpauthURI = "otpauth://totp/Substrate%20Substrate:geoah?secret=JBSWY3DPEHPK3PXP&issuer=Substrate+Substrate&algorithm=SHA1&digits=6&period=30"
)

// rejectUnknown answers 400 the way the real server's strict decode does when
// the recorded body carries a key outside `allowed`. It reports whether the
// handler may continue.
func (f *fakeSubstrate) rejectUnknown(w http.ResponseWriter, route string, allowed ...string) bool {
	ok := map[string]bool{}
	for _, k := range allowed {
		ok[k] = true
	}
	for k := range f.lastBody {
		if !ok[k] {
			writeError(w, http.StatusBadRequest, "bad_request",
				"unknown field "+strconv.Quote(k), nil)
			return false
		}
	}
	return true
}

// fakeHead and fakeGeneration are the changelog position every read reports:
// the bookmark a watch opens at, the head a page carries, the generation a
// resume must hand back.
const (
	fakeHead       = 41
	fakeGeneration = "gen-test"
)

func (f *fakeSubstrate) handleChanges(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	// A cursor above 0 under another history generation is refused the way the
	// server refuses it: 410 naming the head and generation to resume at.
	if q := r.URL.Query(); q.Get("from") != "" && q.Get("from") != "0" && q.Get("generation") != fakeGeneration {
		writeJSON(w, http.StatusGone, map[string]any{"error": map[string]any{
			"code": "compacted", "message": "the history was replaced since the cursor was saved",
			"head": fakeHead, "generation": fakeGeneration,
		}})
		return
	}
	// The server resolves each `kinds` entry (engine buildChangeFilter) when
	// it reads the changelog, and refuses a bare word. A read without
	// `watch=1` reads before it answers, so the refusal is a 422. The watch
	// stream (internal/api streamChanges) has written 200 and the bookmark
	// by then, so the refusal is a terminal error frame. `watch --kinds`
	// sends its entries as typed.
	var refusal string
	for _, k := range strings.Split(r.URL.Query().Get("kinds"), ",") {
		if k = strings.TrimSpace(k); k != "" {
			if refusal = f.bareKindRefusal(k); refusal != "" {
				break
			}
		}
	}
	stream := r.URL.Query().Get("watch") == "1"
	if refusal != "" && !stream {
		writeError(w, http.StatusUnprocessableEntity, "validation", refusal, nil)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	_ = enc.Encode(map[string]any{"bookmark": fakeHead, "generation": fakeGeneration})
	if refusal != "" {
		_ = enc.Encode(substrate.ErrorEnvelope{Error: substrate.ErrorPayload{Code: "validation", Message: refusal}})
		return
	}
	for _, c := range f.changes {
		_ = enc.Encode(c)
	}
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}
}

// bareKindRefusal is the message the server's Registry.Resolve refuses a bare
// kind with (decision record 0101), noting kind in bareKinds, or "" for a
// kind named in full.
func (f *fakeSubstrate) bareKindRefusal(kind string) string {
	if vocabulary.Qualified(kind) {
		return ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bareKinds = append(f.bareKinds, kind)
	return fmt.Sprintf("substrate: validation failed: %q is a bare name, and a kind is named in full as <authority>/<package>/<name>", kind)
}

// refusedBareKinds is bareKinds, read under the lock.
func (f *fakeSubstrate) refusedBareKinds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.bareKinds)
}

// A watch request carrying a bare kind gets what internal/api streamChanges
// sends: 200, the bookmark, then a terminal validation frame. Only a read
// without `watch=1` answers 422. A fake that answered the watch with a 422
// would let a CLI test pass on a response no server sends.
func TestFakeChangesRefusesABareKindAsTheServerDoes(t *testing.T) {
	_, srv := newFake(t)
	type frame struct {
		Bookmark *int64                  `json:"bookmark"`
		Error    *substrate.ErrorPayload `json:"error"`
	}
	read := func(query string) (int, []frame) {
		t.Helper()
		resp, err := http.Get(srv.URL + pathChanges + "?" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var frames []frame
		for dec := json.NewDecoder(resp.Body); dec.More(); {
			var fr frame
			if err := dec.Decode(&fr); err != nil {
				t.Fatalf("%s: decode: %v", query, err)
			}
			frames = append(frames, fr)
		}
		return resp.StatusCode, frames
	}
	bare := func(fr frame) bool {
		return fr.Error != nil && fr.Error.Code == "validation" && strings.Contains(fr.Error.Message, `"task" is a bare name`)
	}

	status, frames := read("watch=1&kinds=task")
	if status != http.StatusOK || len(frames) != 2 ||
		frames[0].Bookmark == nil || *frames[0].Bookmark != fakeHead || !bare(frames[1]) {
		t.Errorf("watch with a bare kind: status %d, frames %+v; want 200, the bookmark %d, then a validation frame", status, frames, fakeHead)
	}
	status, frames = read("kinds=task")
	if status != http.StatusUnprocessableEntity || len(frames) != 1 || !bare(frames[0]) {
		t.Errorf("paged read with a bare kind: status %d, frames %+v; want 422 and a validation error", status, frames)
	}
}

// The parameter sets each mode of the records route honors, mirrored from
// the server: a parameter outside its mode's set is refused by name, so a
// client sending a list parameter with `watch=1` is caught here and not in
// production.
var (
	fakeListParams   = []string{"filter", "orderBy", "first", "after", "expand", "withAnnotations"}
	fakeRankedParams = []string{"q", "mode", "filter", "first"}
	fakeWatchParams  = []string{"watch", "filter", "from", "generation"}
	// fakeAggregateParams is the aggregate mode's set: the server refuses
	// aggregate beside q, watch, count, orderBy, first, after, offset and
	// expand (decision 0161).
	fakeAggregateParams = []string{"aggregate", "downsample", "filter"}
)

// allowParams refuses the first query parameter outside allowed, reporting
// whether the handler may continue.
func allowParams(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	ok := map[string]bool{}
	for _, n := range allowed {
		ok[n] = true
	}
	for name := range r.URL.Query() {
		if !ok[name] {
			writeError(w, http.StatusBadRequest, "bad_request", "unknown query parameter "+strconv.Quote(name), nil)
			return false
		}
	}
	return true
}

// recordsFilter decodes the `filter` parameter STRICTLY, as the server does:
// an unknown key is a 400, never a silently broadened read.
func recordsFilter(w http.ResponseWriter, r *http.Request) (substrate.Filter, bool) {
	var flt substrate.Filter
	if raw := r.URL.Query().Get("filter"); raw != "" {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&flt); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "filter: "+err.Error(), nil)
			return flt, false
		}
	}
	return flt, true
}

// knownKind answers the server's 404 for a kind the fake never declared. The
// fake serves records for three kinds only, the registry, the tasks and the
// alerts, and a read of any other declared kind is refused the same way so a
// test asserting WHICH kind was addressed reads the recorded line and nothing
// else.
func knownKind(w http.ResponseWriter, kinds []string) bool {
	for _, k := range kinds {
		if k != kindKind && k != taskKind && k != alertKind {
			writeError(w, http.StatusNotFound, "not_found", "unknown kind "+k, nil)
			return false
		}
	}
	return true
}

// handleRecords is the one records route, dispatched on its parameters the
// way the server dispatches it: the tail, the ranked read, else the list.
func (f *fakeSubstrate) handleRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch {
	case q.Has("aggregate"):
		f.noteRequest(r)
		if !allowParams(w, r, fakeAggregateParams...) {
			return
		}
		if _, ok := recordsFilter(w, r); !ok {
			return
		}
		f.handleAggregate(w, r)
	case q.Get("watch") == "1":
		if !allowParams(w, r, fakeWatchParams...) {
			return
		}
		flt, ok := recordsFilter(w, r)
		if !ok || !knownKind(w, flt.Kinds) {
			return
		}
		f.handleChanges(w, r)
	case q.Has("q"):
		f.noteRequest(r)
		if !allowParams(w, r, fakeRankedParams...) {
			return
		}
		flt, ok := recordsFilter(w, r)
		if !ok || !knownKind(w, flt.Kinds) {
			return
		}
		f.handleSearch(w, r, flt)
	default:
		f.noteRequest(r)
		if !allowParams(w, r, fakeListParams...) {
			return
		}
		flt, ok := recordsFilter(w, r)
		if !ok || !knownKind(w, flt.Kinds) {
			return
		}
		if len(flt.Kinds) == 1 && flt.Kinds[0] == kindKind {
			f.handleTypes(w, r)
			return
		}
		f.handleList(w, r, flt)
	}
}

// fakeAggregateAnswer is the aggregate read's default answer: two weekly
// rows of one source, the second a filled bucket whose values are null.
const fakeAggregateAnswer = `{
  "metric": "ada.example.com/observations/metric/health/heart_rate",
  "unit": "/min",
  "bucket": {"calendar": "week", "timezone": "Europe/Athens", "weekStart": "monday"},
  "from": "raw",
  "exact": true,
  "rows": [
    {"start": "2026-04-06T00:00:00+03:00", "end": "2026-04-13T00:00:00+03:00", "form": "gauge",
     "group": {"source": "ada.example.com/observations/source/garmin-forerunner-265"},
     "from": "raw", "sources": ["ada.example.com/observations/source/garmin-forerunner-265"],
     "coverage": "P6DT22H10M",
     "values": [{"reducer": {"durationIn": [95, 114]}, "value": "612.4", "unit": "min"},
                {"reducer": {"percentile": 0.05}, "value": "52", "unit": "/min"}],
     "count": 24810},
    {"start": "2026-04-13T00:00:00+03:00", "end": "2026-04-20T00:00:00+03:00",
     "group": {"source": "ada.example.com/observations/source/garmin-forerunner-265"},
     "values": [{"reducer": {"durationIn": [95, 114]}, "value": null, "unit": "min"},
                {"reducer": {"percentile": 0.05}, "value": null, "unit": "/min"}],
     "count": 0, "synthetic": true}
  ],
  "sources": ["ada.example.com/observations/source/garmin-forerunner-265"],
  "head": {"changelog": 41, "generation": "gen-test"}
}`

// handleAggregate decodes the aggregate read's parameters strictly, as the
// server does, records them, and answers the canned result. A budget over its
// cap is the server's 422, refused before anything runs.
func (f *fakeSubstrate) handleAggregate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var agg substrate.Aggregate
	dec := json.NewDecoder(strings.NewReader(q.Get("aggregate")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&agg); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "aggregate: "+err.Error(), nil)
		return
	}
	var ds *substrate.Downsample
	if raw := q.Get("downsample"); raw != "" {
		ds = &substrate.Downsample{}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(ds); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "downsample: "+err.Error(), nil)
			return
		}
	}
	f.mu.Lock()
	f.lastAggregate, f.lastDownsample = &agg, ds
	answer := f.aggregateAnswer
	f.mu.Unlock()
	if agg.Budget != nil && agg.Budget.MaxBuckets > substrate.AggregateMaxBucketsCap {
		// The engine's refusal, word for word (internal/engine/aggregate.go).
		writeValidation(w, []string{fmt.Sprintf("aggregate.budget.maxBuckets: %d is over the cap of %d",
			agg.Budget.MaxBuckets, substrate.AggregateMaxBucketsCap)})
		return
	}
	if answer == "" {
		answer = fakeAggregateAnswer
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(answer))
}

// handleList serves the tasks, or the alerts when the filter names that kind
// alone: the page shape whole (records, head, generation), the `referencing`
// arm as a predicate over the stored reference values, and `expand` as the
// referents the named properties point at, keyed by record path. An alert
// read also honors the filter's `eq` property predicates, the arm `alerts`
// narrows to the open ones with.
func (f *fakeSubstrate) handleList(w http.ResponseWriter, r *http.Request, flt substrate.Filter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kind := taskKind
	if len(flt.Kinds) == 1 && flt.Kinds[0] == alertKind {
		kind = alertKind
	}
	out := make([]*substrate.Record, 0, len(f.records))
	for _, e := range f.records {
		if e.Kind != kind {
			continue
		}
		if kind == alertKind && !matchesEq(e, flt.Properties) {
			continue
		}
		if flt.Referencing != nil && !pointsAt(e, flt.Referencing) {
			continue
		}
		out = append(out, e)
	}
	sortRecords(out)
	if f.refuseContinuation(w, r) {
		return
	}
	// `first` cuts the page and leaves a cursor, the offset of the next row,
	// which `after` resends; the cursor is absent once the walk is exhausted.
	start := 0
	if after := r.URL.Query().Get("after"); after != "" {
		n, err := strconv.Atoi(after)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "unknown cursor "+after, nil)
			return
		}
		start = min(n, len(out))
	}
	end := len(out)
	if raw := r.URL.Query().Get("first"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "first must be a positive integer", nil)
			return
		}
		end = min(start+n, len(out))
	}
	cursor := ""
	if end < len(out) {
		cursor = strconv.Itoa(end)
	}
	out = out[start:end]
	page := map[string]any{"records": out, "head": fakeHead, "generation": fakeGeneration}
	if cursor != "" {
		page["cursor"] = cursor
	}
	if raw := r.URL.Query().Get("expand"); raw != "" {
		included := map[string]*substrate.Record{}
		for _, e := range out {
			for _, prop := range strings.Split(raw, ",") {
				ref, ok := refValue(e.Properties[prop])
				if !ok {
					continue
				}
				if target := f.records[path.Base(ref)]; target != nil {
					included[ref] = target
				}
			}
		}
		page["included"] = included
	}
	writeJSON(w, http.StatusOK, page)
}

func matchesEq(e *substrate.Record, props map[string]substrate.Cond) bool {
	for name, cond := range props {
		if cond.Eq != nil && e.Properties[name] != cond.Eq {
			return false
		}
	}
	return true
}

// refValue reads a stored reference value, `{ref: "<kind>/<id>"}`.
func refValue(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	ref, ok := m["ref"].(string)
	return ref, ok && ref != ""
}

// pointsAt reports whether any of e's reference properties (or the one
// named) holds a target, `ref` or any of `refs`.
func pointsAt(e *substrate.Record, target *substrate.Referencing) bool {
	targets, err := target.Targets()
	if err != nil {
		return false
	}
	for name, v := range e.Properties {
		if target.Property != "" && name != target.Property {
			continue
		}
		if ref, ok := refValue(v); ok && slices.Contains(targets, ref) {
			return true
		}
	}
	return false
}

// handleSearch ranks the tasks whose title carries the query, case-folded:
// one arm's score per hit, chosen by mode, and no pending work.
func (f *fakeSubstrate) handleSearch(w http.ResponseWriter, r *http.Request, flt substrate.Filter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	needle := strings.ToLower(q.Get("q"))
	tasksWanted := len(flt.Kinds) == 0
	for _, k := range flt.Kinds {
		tasksWanted = tasksWanted || k == taskKind
	}
	first := 20
	if raw := q.Get("first"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "first: not a number", nil)
			return
		}
		first = n
	}
	all := make([]*substrate.Record, 0, len(f.records))
	for _, e := range f.records {
		all = append(all, e)
	}
	sortRecords(all)
	res := substrate.SearchResult{}
	for _, e := range all {
		if !tasksWanted || e.Kind != taskKind || len(res.Hits) >= first {
			continue
		}
		title, _ := e.Properties["title"].(string)
		if !strings.Contains(strings.ToLower(title), needle) {
			continue
		}
		hit := substrate.Hit{Record: e}
		switch substrate.SearchMode(q.Get("mode")) {
		case substrate.SearchSemantic:
			hit.Semantic = 0.9
		case substrate.SearchLexical:
			hit.Lexical = 0.5
		default:
			hit.Lexical, hit.Semantic = 0.5, 0.9
		}
		res.Hits = append(res.Hits, hit)
	}
	writeJSON(w, http.StatusOK, substrate.Ranked(res))
}

// mergeInto records that `former` was merged away into `canonical`: the trail
// that makes the id still resolve, and the winner's own side of it — the
// `formerIds` a read carries in status.
func (f *fakeSubstrate) mergeInto(former, canonical string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.formerIDs[former] = canonical
	if e := f.records[canonical]; e != nil {
		e.FormerIDs = append(e.FormerIDs, former)
	}
}

func (f *fakeSubstrate) formerID(id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	canonical, ok := f.formerIDs[id]
	return canonical, ok
}

func (f *fakeSubstrate) handleGet(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	id := r.PathValue("id")
	canonical, merged := f.formerID(id)
	if merged {
		id = canonical
	}
	e := f.record(id)
	if e == nil {
		writeError(w, http.StatusNotFound, "not_found", "no record "+id, nil)
		return
	}
	f.mu.Lock()
	meta := f.marks[id]
	f.mu.Unlock()
	if !merged && meta == nil {
		writeJSON(w, http.StatusOK, e)
		return
	}
	// Detail-only fields ride alongside the record's own fields in this fake.
	body, _ := json.Marshal(e)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	if merged {
		out["canonicalId"] = canonical
	}
	if meta != nil {
		out["marks"] = meta
	}
	writeJSON(w, http.StatusOK, out)
}

// putTitle reads the title out of a write's property map, which is where
// everything authored lives: `title` is a property with a column behind it,
// not a field of its own.
func putTitle(in substrate.PutInput) (string, bool) {
	s, ok := in.Properties["title"].(string)
	return s, ok
}

// handlePut applies the write with v4-style no-op suppression: an identical
// title leaves the version and updatedAt untouched.
func (f *fakeSubstrate) handlePut(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if len(f.putValidation) > 0 {
		writeValidation(w, f.putValidation)
		return
	}
	var in substrate.PutInput
	_ = json.Unmarshal(mustRaw(f.lastBody), &in)
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	title, hasTitle := putTitle(in)
	e, ok := f.records[id]
	if !ok {
		e = &substrate.Record{
			ID: id, Kind: "samples.substrate.reamde.dev/tasks/task", Properties: map[string]any{},
			Labels: map[string]any{}, Version: 1,
			CreatedAt: testNow.Add(-time.Hour), UpdatedAt: testNow.Add(-time.Hour),
		}
		if hasTitle {
			e.Properties["title"] = title
		}
		f.records[id] = e
		writeJSON(w, http.StatusCreated, e)
		return
	}
	if hasTitle && title != e.Properties["title"] {
		e.Properties["title"] = title
		e.Version++
		e.UpdatedAt = testNow
	}
	writeJSON(w, http.StatusOK, e)
}

// handlePatch merges the properties key-wise, which is the whole of what the
// CLI asks of it: a state transition is a property write like any other, and
// the guards that make it more than that live in the engine.
func (f *fakeSubstrate) handlePatch(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	var in substrate.PatchInput
	_ = json.Unmarshal(mustRaw(f.lastBody), &in)
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.records[r.PathValue("id")]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no record "+r.PathValue("id"), nil)
		return
	}
	if e.Properties == nil {
		e.Properties = map[string]any{}
	}
	for k, v := range in.Properties {
		if v == nil {
			delete(e.Properties, k)
			continue
		}
		e.Properties[k] = v
	}
	e.Version++
	e.UpdatedAt = testNow
	writeJSON(w, http.StatusOK, e)
}

// handlePost is the id-less create at the records route, STRICT like the
// server: the body names its kind, an id in it is refused rather than
// honored (a chosen id is a PUT at the record path), and an unknown kind is
// the same 404 the record path answers.
func (f *fakeSubstrate) handlePost(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	var in substrate.PutInput
	_ = json.Unmarshal(mustRaw(f.lastBody), &in)
	if in.Kind == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation", "kind is required", nil)
		return
	}
	if in.ID != "" {
		writeError(w, http.StatusUnprocessableEntity, "validation", "id is not accepted here", nil)
		return
	}
	if in.Kind != taskKind {
		writeError(w, http.StatusNotFound, "not_found", "unknown kind "+in.Kind, nil)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("gen%02d", len(f.records)+1)
	e := &substrate.Record{
		ID: id, Kind: taskKind, Properties: map[string]any{},
		Labels: map[string]any{}, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	}
	if title, ok := putTitle(in); ok {
		e.Properties["title"] = title
	}
	f.records[id] = e
	writeJSON(w, http.StatusCreated, e)
}

// handleTriggerGet answers a single trigger read: 404 until one is applied,
// the stored record afterward — the read `substratectl apply` does to decide
// created vs updated.
func (f *fakeSubstrate) handleTriggerGet(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	e := f.record(r.PathValue("id"))
	if e == nil {
		writeError(w, http.StatusNotFound, "not_found", "no trigger "+r.PathValue("id"), nil)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// handleTriggerPut stores one core data record (a trigger, or a bundle's
// setting), mirroring the task put's create/update accounting so apply prints
// the right verb.
func (f *fakeSubstrate) handleTriggerPut(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	var in substrate.PutInput
	_ = json.Unmarshal(mustRaw(f.lastBody), &in)
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, sent := f.lastBody["rehomed"]; sent && f.beforeRehomed {
		writeError(w, http.StatusBadRequest, "bad_request", `invalid JSON body: unknown field "rehomed"`, nil)
		return
	}
	id := r.PathValue("id")
	if e, ok := f.records[id]; ok {
		e.Properties = in.Properties
		e.Version++
		e.UpdatedAt = testNow
		writeJSON(w, http.StatusOK, e)
		return
	}
	// The kind is read off the collection this put arrived at, so the one
	// handler answers both trigger and setting records honestly.
	kind := strings.TrimPrefix(path.Dir(r.URL.EscapedPath()), apiPrefix+"/")
	e := &substrate.Record{
		ID: id, Kind: kind, Properties: in.Properties,
		Labels: map[string]any{}, Version: 1, CreatedAt: testNow, UpdatedAt: testNow,
	}
	f.records[id] = e
	writeJSON(w, http.StatusCreated, e)
}

// fakeHeldText is what the fake's held agent trigger reports.
const fakeHeldText = "spend cap reached: agent samples.substrate.reamde.dev/llm/dailyrollup spent 512 of its 500 cents in the last 24 hours (budgets.spendCentsPerDay)"

// handleTriggerStatus answers the computed per-trigger status table: a
// function trigger whose deliveries have all failed for three hours, and an
// agent trigger held at its spend cap.
func (f *fakeSubstrate) handleTriggerStatus(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	passed, delivered := testNow.Add(-5*time.Second), testNow.Add(-3*time.Minute)
	failing, lastOK := testNow.Add(-3*time.Hour), testNow.Add(-4*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{"items": []substrate.TriggerStatus{{
		ID: "classify-page", Kind: substrate.TriggerKindRecord,
		Callable: "web.substrate.reamde.dev/web/classify", Enabled: true, Cursor: 41, Head: 41,
		LastPassAt: &passed, LastDeliveredAt: &delivered,
		Health: substrate.HealthFailing, FailingSince: &failing, LastOkAt: &lastOK,
	}, {
		ID: "daily-rollup", Kind: substrate.TriggerKindSchedule,
		Callable: "samples.substrate.reamde.dev/llm/dailyrollup", Enabled: true, Head: 41, Pending: 1,
		Held:   fakeHeldText,
		Health: substrate.HealthOK,
	}}})
}

func (f *fakeSubstrate) handleTriggerParked(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	items := []substrate.TriggerFailure{}
	for _, p := range f.parked {
		if p.Trigger == r.PathValue("id") {
			items = append(items, p)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (f *fakeSubstrate) handleBundleList(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"items": f.bundles})
}

func (f *fakeSubstrate) handleBundleStatus(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range f.bundles {
		if b.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, b)
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "no such bundle: "+r.PathValue("id"), nil)
}

// handleSyncStatus answers one `sync`-trait account joined with its trigger:
// an erroring Gmail stream beside a healthy contacts one, a request the sync
// has not yet acknowledged, one parked delivery with its traceback, and a
// sign-in the provider refused three hours ago.
func (f *fakeSubstrate) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	requested := time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)
	synced := requested.Add(-time.Hour)
	refused := testNow.Add(-3 * time.Hour)
	newest, quiet := testNow.Add(-9*24*time.Hour), testNow.Add(-24*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{"items": []substrate.SyncStatus{{
		Kind: "providers.substrate.reamde.dev/google/account", ID: "george-work", Title: "george@example.com",
		State: substrate.SyncStateErroring, Error: "gmail: HTTP 403", Message: "ok (12 pending)",
		TokenStatus: "erroring", TokenError: "oauthflow: refresh: provider answered 400, error code \"invalid_grant\"\nnever shown", TokenErrorAt: &refused,
		LastSyncedAt: &synced, NewestItemAt: &newest, QuietSince: &quiet, RequestedAt: &requested,
		Streams: map[string]substrate.SyncStream{
			"gmail":    {State: substrate.SyncStateErroring, Pending: 12},
			"contacts": {State: substrate.SyncStateOK},
		},
		Parked: 1, LastParkedError: "RuntimeError: contacts: HTTP 500\nTraceback (most recent call last):", LastParkedAt: &synced,
		Health:   substrate.HealthOK,
		Triggers: []substrate.TriggerStatus{{ID: "google-gmail-on-connect", Kind: substrate.TriggerKindRecord, Parked: 3, Lag: 2, Health: substrate.HealthOK}},
	}}})
}

// handleTriggerRun is the synthesized single delivery — STRICT, like the real
// server: a record is addressed by (kind, id), so a body missing either half
// is a bad_request there and must be one here. A permissive fake is how substratectl
// shipped an id-only body that 400d against every real substrate.
func (f *fakeSubstrate) handleTriggerRun(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if !f.rejectUnknown(w, "trigger run", "kind", "id") {
		return
	}
	var req struct{ Kind, ID string }
	_ = json.Unmarshal(f.lastBody["kind"], &req.Kind)
	_ = json.Unmarshal(f.lastBody["id"], &req.ID)
	if req.Kind == "" || req.ID == "" {
		writeError(w, http.StatusBadRequest, "bad_request",
			"a kind and an id are required — records are addressed by (kind, id)", nil)
		return
	}
	// The server resolves the kind before it runs anything, so a bare word
	// is a 422. The CLI sends the argument as typed, so a bare kind here
	// meets no refusal but this one.
	if refusal := f.bareKindRefusal(req.Kind); refusal != "" {
		writeError(w, http.StatusUnprocessableEntity, "validation", refusal, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ran": 1})
}

// handleTriggerWake is the immediate scan; its body is empty on purpose.
func (f *fakeSubstrate) handleTriggerWake(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	if !f.rejectUnknown(w, "trigger wake") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ran": 2})
}

func (f *fakeSubstrate) handleDelete(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	e, ok := f.records[id]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no record "+id, nil)
		return
	}
	del := testNow
	e.DeletedAt = &del
	if r.URL.Query().Get("purge") == "true" {
		delete(f.records, id)
		// What the server's reply says of a record whose erasure waits on a
		// trigger, with a change request purged beside it.
		e.Erasure = &substrate.Erasure{
			Kind: e.Kind, ID: e.ID, Pending: true,
			Held:       "a line of the record a parked failure or a drain names",
			Purged:     []string{"substrate.reamde.dev/core/recordpatchrequest/r1"},
			Tombstoned: 2,
		}
		writeJSON(w, http.StatusOK, e)
		return
	}
	e.Finalizers = []string{"gmail.google.connectors.substrate.reamde.dev/gmail/unsend"}
	writeJSON(w, http.StatusOK, e)
}

// handleMark pins or releases the named properties of a seeded record and
// answers it with its marks, as the server's record path does.
func (f *fakeSubstrate) handleMark(w http.ResponseWriter, r *http.Request) {
	f.noteRequest(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	e, ok := f.records[id]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no record "+id, nil)
		return
	}
	var in substrate.MarkInput
	if err := json.Unmarshal(mustRaw(f.lastBody), &in); err != nil || len(in.Properties) == 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "name the properties", nil)
		return
	}
	marks := f.marks[id]
	if marks == nil {
		marks = map[string]statusProperty{}
		f.marks[id] = marks
	}
	for _, name := range in.Properties {
		m := marks[name]
		m.Pinned = strings.HasSuffix(r.URL.Path, "/pin")
		marks[name] = m
	}
	body, _ := json.Marshal(e)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	out["marks"] = marks
	writeJSON(w, http.StatusOK, out)
}

// mustRaw re-marshals a recorded body map so it can be decoded into a typed
// input; the fake records bodies generically.
func mustRaw(body map[string]json.RawMessage) []byte {
	if body == nil {
		return []byte("{}")
	}
	b, err := json.Marshal(body)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func sortRecords(es []*substrate.Record) {
	for i := 1; i < len(es); i++ {
		for j := i; j > 0 && es[j].ID < es[j-1].ID; j-- {
			es[j], es[j-1] = es[j-1], es[j]
		}
	}
}

// handleRetention answers two kinds' retention: one as its package declares
// it, one a repository record overrides.
func (f *fakeSubstrate) handleRetention(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, substrate.Listed([]substrate.KindRetention{
		{Kind: "providers.substrate.reamde.dev/google/message", Declared: "P30D", Effective: "P30D"},
		{Kind: "samples.substrate.reamde.dev/tasks/task", Override: "P90D", OverrideID: "keep-tasks", Effective: "P90D"},
	}))
}
