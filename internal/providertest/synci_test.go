package providertest

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	synciDir     = providersDir + "/synci"
	synciPackage = providersAuthority + "/synci"
	bankingPkg   = vocabulary.AuthorityPublisher + "/banking"

	synciConfigKind     = synciPackage + "/config"
	synciAccountKind    = synciPackage + "/account"
	synciConnectionKind = synciPackage + "/connection"
	synciFinAccountKind = synciPackage + "/financialaccount"
	synciBalanceKind    = synciPackage + "/balance"
	synciTxnKind        = synciPackage + "/transaction"

	bankingInstKind    = bankingPkg + "/institution"
	bankingAccountKind = bankingPkg + "/account"
	bankingBalanceKind = bankingPkg + "/balance"
	bankingTxnKind     = bankingPkg + "/transaction"
	bankingPartyKind   = bankingPkg + "/counterparty"
)

func TestSynciProviderAdmitsSchema(t *testing.T) {
	t.Parallel()
	reg := bundleRegistry(t, synciDir)

	b, ok := reg.BundleOf(synciPackage)
	if !ok {
		t.Fatalf("bundle %s missing from registry", synciPackage)
	}
	if !slices.Contains(b.Requires, bankingPkg) {
		t.Fatalf("%s requires = %v, want %s", synciPackage, b.Requires, bankingPkg)
	}
	conn, ok := b.Inputs["connector"]
	if !ok || conn.Kind != synciConfigKind || conn.Inject != vocabulary.BundleInputInjectFunctions {
		t.Fatalf("connector input = %+v, want kind %s injected to functions", conn, synciConfigKind)
	}
	if src := b.Modules["synci_api.py"]; src == "" {
		t.Fatal("bundle modules[synci_api.py] is empty")
	}

	triggers := map[string]map[string]any{}
	for _, doc := range loadDocs(t, synciDir+"/triggers.yaml") {
		if doc["kind"] != typeTrigger {
			continue
		}
		meta, _ := doc["metadata"].(map[string]any)
		id, _ := meta["id"].(string)
		if id != "" {
			triggers[id] = doc
		}
	}
	for _, id := range []string{
		"synci-on-connect",
		"synci-on-request",
		"synci-scheduled",
		"synci-webhook",
		"synci-to-banking",
	} {
		if _, ok := triggers[id]; !ok {
			t.Fatalf("trigger %s missing from triggers.yaml", id)
		}
	}

	whProps, _ := triggers["synci-webhook"]["data"].(map[string]any)["properties"].(map[string]any)
	// Synci signs no timestamp, so an enabled trigger would keep the package off
	// every server that requires webhook authentication.
	if whProps["enabled"] != false {
		t.Fatalf("synci-webhook enabled = %v, want false", whProps["enabled"])
	}
	whSrc, _ := whProps["source"].(map[string]any)
	wh, _ := whSrc["webhook"].(map[string]any)
	sig, _ := wh["signature"].(map[string]any)
	if sig["algorithm"] != "hmac-sha256" ||
		sig["signatureHeader"] != "X-Synci-Signature" ||
		sig["encoding"] != "hex" ||
		sig["message"] != "{body}" ||
		// Under the package's id every function here would be handed it.
		sig["secret"] != typeSecret+"/webhooks/synci" {
		t.Fatalf("synci-webhook signature = %+v", sig)
	}

	adaptProps, _ := triggers["synci-to-banking"]["data"].(map[string]any)["properties"].(map[string]any)
	adaptSrc, _ := adaptProps["source"].(map[string]any)
	adaptRec, _ := adaptSrc["record"].(map[string]any)
	if adaptRec["fromStart"] != true {
		t.Fatalf("synci-to-banking fromStart = %v, want true", adaptRec["fromStart"])
	}
	for _, kind := range []string{synciConnectionKind, synciFinAccountKind, synciBalanceKind, synciTxnKind} {
		rawKinds, _ := adaptRec["kinds"].([]any)
		var kinds []string
		for _, k := range rawKinds {
			if s, ok := k.(string); ok {
				kinds = append(kinds, s)
			}
		}
		if !slices.Contains(kinds, kind) {
			t.Fatalf("synci-to-banking kinds = %v, want %s", kinds, kind)
		}
	}

	for _, kindID := range []string{
		bankingInstKind, bankingAccountKind, bankingBalanceKind, bankingTxnKind, bankingPartyKind,
		synciConfigKind, synciAccountKind, synciConnectionKind, synciFinAccountKind, synciBalanceKind, synciTxnKind,
	} {
		mustKind(t, reg, kindID)
	}
	for _, fnName := range []string{"synciportal", "syncisync", "synciwebhook", "adaptsynci"} {
		if _, err := reg.ResolveFunction(synciPackage + "/" + fnName); err != nil {
			t.Fatalf("function %s/%s did not resolve: %v", synciPackage, fnName, err)
		}
	}

	bankAcct := mustKind(t, reg, bankingAccountKind)
	for _, pName := range []string{"availableBalance", "bookedBalance"} {
		if p, ok := bankAcct.Prop(pName); !ok || p.Datatype != vocabulary.DatatypeMoney {
			t.Fatalf("banking/account.%s = %+v, want money", pName, p)
		}
	}

	bankBal := mustKind(t, reg, bankingBalanceKind)
	if _, ok := bankBal.Binding(vocabulary.TraitTemporalCore); !ok {
		t.Fatal("banking/balance must bind temporal")
	}
	if _, ok := bankBal.Binding(vocabulary.TraitRevisedCore); !ok {
		t.Fatal("banking/balance must bind revised")
	}

	bankTxn := mustKind(t, reg, bankingTxnKind)
	if p, ok := bankTxn.Prop("amount"); !ok || p.Datatype != vocabulary.DatatypeMoney {
		t.Fatalf("banking/transaction.amount = %+v, want money", p)
	}
	if fx, ok := bankTxn.Prop("currencyExchange"); !ok || fx.Fields["exchangeRate"] == nil || fx.Fields["exchangeRate"].Datatype != vocabulary.DatatypeDecimal {
		t.Fatalf("banking/transaction.currencyExchange.exchangeRate missing or not decimal: %+v", fx)
	}

	synciAcct := mustKind(t, reg, synciAccountKind)
	for _, pName := range []string{"webhookRequestedAt", "webhookAck"} {
		p, ok := synciAcct.Prop(pName)
		if !ok || !p.WrittenBy(substrate.ActorTypeFunction) || p.WrittenBy(substrate.ActorTypePerson) {
			t.Fatalf("synci/account.%s writers = %+v, want function-writable and not person-writable", pName, p)
		}
	}
}

// synciUpstream is a loopback Synci with one connection, a current account,
// a savings pot and a joint account, which a test edits between syncs. Every
// name in it is made up.
type synciUpstream struct {
	*httptest.Server
	mu          sync.Mutex
	institution map[string]any
	accounts    []map[string]any
	balances    map[string][]map[string]any
	txns        []map[string]any
	// pageSize caps the rows of a page below what a request asks for.
	pageSize int
	// fail answers a path with a status and, for a 429, its Retry-After.
	fail     map[string]int
	requests []string
}

func synciAccount(id int, name, cashType string) map[string]any {
	return map[string]any{
		"id": id, "financial_connection_id": 1, "account_category": "BANK", "cash_account_type": cashType,
		"currency": "GBP", "name": name, "enabled": true, "live": true,
		"transactions_last_synced_at": "2026-03-10T00:00:00Z", "transactions_backfill_cursor": nil,
		"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
	}
}

func newSynciUpstream(t *testing.T) *synciUpstream {
	t.Helper()
	f := &synciUpstream{
		// A `url` property refuses an inline image, which must cost the row its
		// logo and never the sync.
		institution: map[string]any{"id": 7, "name": "Example Bank", "bic": "EXMPGB2LXXX", "logo": "data:image/png;base64,AAAA"},
		accounts: []map[string]any{
			synciAccount(101, "Current", "CACC"), synciAccount(102, "Holiday pot", "SVGS"), synciAccount(103, "Joint", "CACC"),
		},
		balances: map[string][]map[string]any{},
		pageSize: 100,
		fail:     map[string]int{},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		path, q := strings.TrimPrefix(r.URL.Path, "/api/v1/finance"), r.URL.Query()
		f.requests = append(f.requests, path)
		if status := f.fail[path]; status != 0 {
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(status)
			return
		}
		rows := []map[string]any{}
		switch {
		case path == "/connections":
			rows = append(rows, map[string]any{
				"id": 1, "status": "CONNECTED", "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
				"institution": f.institution,
			})
		case path == "/accounts":
			rows = append(rows, f.accounts...)
		case strings.HasSuffix(path, "/balances"):
			rows = append(rows, f.balances[strings.Split(path, "/")[2]]...)
		case path == "/transactions":
			for _, txn := range f.txns {
				day, _ := txn["booking_date"].(string)
				if of := q.Get("filter[financial_account_id]"); of != "" && of != fmt.Sprint(txn["financial_account_id"]) {
					continue
				}
				// No window holds a row without a date.
				if day == "" || day < q.Get("filter[booking_date_after]") {
					continue
				}
				if before := q.Get("filter[booking_date_before]"); before == "" || day <= before {
					rows = append(rows, txn)
				}
			}
			slices.SortStableFunc(rows, func(a, b map[string]any) int {
				return strings.Compare(fmt.Sprint(b["booking_date"]), fmt.Sprint(a["booking_date"]))
			})
		case strings.HasPrefix(path, "/transactions/"):
			for _, txn := range f.txns {
				if path == "/transactions/"+fmt.Sprint(txn["id"]) {
					writeJSON(w, map[string]any{"data": txn})
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
			return
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		page, _ := strconv.Atoi(q.Get("page[number]"))
		pages := max(1, (len(rows)+f.pageSize-1)/f.pageSize)
		// Synci refuses a page this deep, so the sync must never ask for one.
		if page < 1 || page > 20 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		from := min((page-1)*f.pageSize, len(rows))
		writeJSON(w, map[string]any{
			"data": rows[from:min(from+f.pageSize, len(rows))],
			"meta": map[string]any{"current_page": page, "last_page": pages},
		})
	}))
	t.Cleanup(f.Close)
	return f
}

// edit changes what Synci answers from the next request on.
func (f *synciUpstream) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// synciHouse is a repository with the package added as an owner adds it, on a
// server that requires webhook authentication, and one connected person.
type synciHouse struct {
	t        *testing.T
	ds       substrate.Dataset
	upstream *synciUpstream
	account  string
	syncs    int
}

func newSynciHouse(t *testing.T, prepare func(*synciUpstream)) *synciHouse {
	t.Helper()
	requirePython(t)
	t.Parallel()
	_, ds := newCoreDataset(t, engine.WithRequiredWebhookAuth(true))
	installShipped(t, ds, synciPackage)
	h := &synciHouse{t: t, ds: ds, upstream: newSynciUpstream(t)}
	prepare(h.upstream)
	mustPut(t, ds, substrate.PutInput{Kind: synciConfigKind, ID: "default", Properties: map[string]any{
		"apiToken": fakeToken, "apiBase": h.upstream.URL,
	}})
	h.account = mustPut(t, ds, substrate.PutInput{Kind: synciAccountKind, Properties: map[string]any{"displayName": "Example"}}).ID
	healthDrain(t, ds)
	return h
}

func (h *synciHouse) props() map[string]any {
	h.t.Helper()
	return mustGet(h.t, h.ds, synciAccountKind, h.account).Properties
}

// ask stamps one of the owner's requests, as the console's Sync now does.
func (h *synciHouse) ask(prop string) {
	h.t.Helper()
	h.syncs++
	if _, err := h.ds.Patch(h.t.Context(), substrate.ActorPerson, synciAccountKind, h.account, substrate.PatchInput{
		Properties: map[string]any{prop: fmt.Sprintf("2026-04-01T00:00:%02dZ", h.syncs)},
	}); err != nil {
		h.t.Fatal(err)
	}
	healthDrain(h.t, h.ds)
}

// txns is every banking transaction by the Synci id its mirror row carries.
func (h *synciHouse) txns() map[string]*substrate.Record {
	h.t.Helper()
	out := map[string]*substrate.Record{}
	for _, row := range listLive(h.t, h.ds, bankingTxnKind) {
		mirror := mustGet(h.t, h.ds, synciTxnKind, refIDs(row, "origin")[0])
		out[mirror.Properties["transactionId"].(string)] = row
	}
	return out
}

func (h *synciHouse) wantTxns(ids ...string) map[string]*substrate.Record {
	h.t.Helper()
	got := h.txns()
	if have := slices.Sorted(maps.Keys(got)); !slices.Equal(have, ids) {
		h.t.Fatalf("banking holds transactions %v, want %v", have, ids)
	}
	return got
}

func (h *synciHouse) wantPair(a, b string) {
	h.t.Helper()
	got := h.txns()
	for _, side := range [][2]string{{a, b}, {b, a}} {
		mine, other := got[side[0]], got[side[1]]
		if mine == nil || other == nil ||
			!slices.Equal(refIDs(mine, "counterpartyTransaction"), []string{other.ID}) ||
			!slices.Equal(refIDs(mine, "counterpartyAccount"), refIDs(other, "account")) ||
			len(refIDs(mine, "counterparty")) != 0 {
			h.t.Fatalf("transactions %s = %v, want %s and %s linked with no counterparty", side[0], mine, a, b)
		}
	}
}

func wantUnlinked(t *testing.T, row *substrate.Record) {
	t.Helper()
	if len(refIDs(row, "counterpartyTransaction")) != 0 || len(refIDs(row, "counterpartyAccount")) != 0 || len(refIDs(row, "counterparty")) != 1 {
		t.Fatalf("transaction %s = %v, want the link gone and a counterparty back", row.ID, row.Properties)
	}
}

func synciTxn(id, account int, amount, day, code, payee, line string) map[string]any {
	return map[string]any{
		"id": id, "financial_account_id": account, "amount": amount, "currency": "GBP", "booked": true,
		"booking_date": day, "booking_datetime": day + "T09:00:00Z",
		"mapped_fields":          map[string]any{"payee": payee, "description": payee},
		"remittance_information": map[string]any{"structured_array": "declined: False | rawTransactionDescription: " + line},
		"codes":                  map[string]any{"proprietary_bank_transaction_code": code},
		"created_at":             day + "T09:00:05Z", "updated_at": day + "T09:00:05Z",
	}
}

// TestSynciSyncsAndLinksIntoBanking runs the package as an owner gets it: the
// catalog's own install, then the shipped triggers over a loopback Synci.
func TestSynciSyncsAndLinksIntoBanking(t *testing.T) {
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.txns = []map[string]any{
			// Synci answers newest first, so the later one names the counterparty.
			synciTxn(1, 101, "-7.50", "2026-02-01", "mastercard", "Acme  video", "ACME*VIDEO LONDON"),
			synciTxn(2, 101, "-7.50", "2026-03-01", "mastercard", "Acme Video", "ACME*VIDEO LON"),
			synciTxn(3, 101, "-100", "2026-03-02", "uk_retail_pot", "", "pot_0000EXAMPLE"),
			synciTxn(4, 102, "100", "2026-03-02", "uk_retail_pot", "", "pot_0000EXAMPLE"),
			synciTxn(5, 101, "-60", "2026-03-05", "p2p_payment", "Joint account", "rent"),
			synciTxn(6, 103, "60", "2026-03-06", "payport_faster_payments", "A Example", "rent"),
		}
	})
	if got := h.props()["syncState"]; got != "ok" {
		t.Fatalf("syncState = %v, want ok", got)
	}
	inst := mustGet(t, h.ds, bankingInstKind, "bic-exmpgb2l").Properties
	if inst["name"] != "Example Bank" || inst["logoUrl"] != nil {
		t.Fatalf("institution = %v, want Example Bank with no logo", inst)
	}
	h.wantPair("3", "4")
	h.wantPair("5", "6")
	parties := listLive(t, h.ds, bankingPartyKind)
	first := h.wantTxns("1", "2", "3", "4", "5", "6")
	acme := refIDs(first["1"], "counterparty")
	if len(acme) != 1 || !slices.Equal(refIDs(first["2"], "counterparty"), acme) ||
		mustGet(t, h.ds, bankingPartyKind, acme[0]).Properties["name"] != "Acme Video" {
		t.Fatalf("the two card payments name %v and %v of %d counterparties, want Acme Video twice",
			acme, refIDs(first["2"], "counterparty"), len(parties))
	}
	pot := mustGet(t, h.ds, bankingAccountKind, refIDs(first["4"], "account")[0])
	if !slices.Equal(refIDs(pot, "parent"), refIDs(first["3"], "account")) {
		t.Fatalf("the pot's parent = %v, want the current account", pot.Properties["parent"])
	}

	// The same rows again write nothing new, and a payment the bank declines
	// afterwards takes the link off both sides.
	again := synciTxn(5, 101, "-60", "2026-03-05", "p2p_payment", "Joint account", "rent")
	again["remittance_information"] = map[string]any{"structured_array": "declined: True | rawTransactionDescription: rent"}
	again["updated_at"] = "2026-03-07T09:00:00Z"
	h.upstream.edit(func() { h.upstream.txns[4] = again })
	h.ask("syncRequestedAt")
	h.wantPair("3", "4")
	second := h.txns()
	if second["1"].Version != first["1"].Version || second["3"].Version != first["3"].Version {
		t.Fatal("an unchanged row was written again")
	}
	if second["5"].Properties["status"] != "declined" {
		t.Fatalf("status = %v, want declined", second["5"].Properties["status"])
	}
	wantUnlinked(t, second["5"])
	wantUnlinked(t, second["6"])
}

// TestSynciReadsHistoryThatArrivesLate: the first sync runs before the person
// has picked a bank, and Synci then hands over the past a window at a time.
func TestSynciReadsHistoryThatArrivesLate(t *testing.T) {
	card := func(id, account int, day string) map[string]any {
		return synciTxn(id, account, "-5", day, "mastercard", "Acme", "ACME")
	}
	h := newSynciHouse(t, func(f *synciUpstream) { f.accounts = nil })
	if got := h.props(); got["syncState"] != "ok" || got["lastCompletedAt"] != nil {
		t.Fatalf("account = %v, want an ok sync that completed nothing", got)
	}
	f := h.upstream
	f.edit(func() {
		f.accounts = []map[string]any{synciAccount(101, "Current", "CACC")}
		f.accounts[0]["transactions_backfill_cursor"] = "2025-12-01"
		f.txns = []map[string]any{card(1, 101, "2026-03-09"), card(2, 101, "2025-12-02")}
	})
	h.ask("syncRequestedAt")
	h.wantTxns("1", "2")
	f.edit(func() {
		f.accounts[0]["transactions_backfill_cursor"] = nil
		f.txns = append(f.txns, card(3, 101, "2024-01-05"))
	})
	h.ask("syncRequestedAt")
	h.wantTxns("1", "2", "3")
	// A second bank brings its own past.
	f.edit(func() {
		f.accounts = append(f.accounts, synciAccount(103, "Joint", "CACC"))
		f.txns = append(f.txns, card(4, 103, "2023-06-01"), card(5, 101, "2022-01-01"))
	})
	h.ask("syncRequestedAt")
	h.wantTxns("1", "2", "3", "4")
	// And what an account read whole missed is the owner's to ask for.
	h.ask("fullSyncRequestedAt")
	h.wantTxns("1", "2", "3", "4", "5")
	if got := h.props(); got["fullSyncAck"] != got["fullSyncRequestedAt"] || got["lastCompletedAt"] == nil {
		t.Fatalf("account = %v, want the full sync acknowledged and completed", got)
	}
}

// TestSynciSkipsAnAccountThatIsGone: a 404 on one account's balances costs
// that account's balances, on this sync and on the next.
func TestSynciSkipsAnAccountThatIsGone(t *testing.T) {
	balance := func(id int, day string) map[string]any {
		return map[string]any{"id": id, "amount": "12.5", "currency": "GBP", "type": "INTERIM_BOOKED", "reference_date": day + "T00:00:00Z"}
	}
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.fail["/accounts/101/balances"] = http.StatusNotFound
		f.balances["103"] = []map[string]any{balance(31, "2026-03-01")}
		f.txns = []map[string]any{synciTxn(1, 101, "-5", "2026-03-01", "mastercard", "Acme", "ACME")}
	})
	h.wantTxns("1")
	h.upstream.edit(func() {
		h.upstream.balances["103"] = append([]map[string]any{balance(32, "2026-03-02")}, h.upstream.balances["103"]...)
		h.upstream.txns = append(h.upstream.txns, synciTxn(2, 103, "-6", "2026-03-02", "mastercard", "Acme", "ACME"))
	})
	h.ask("syncRequestedAt")
	h.wantTxns("1", "2")
	if got := listLive(t, h.ds, bankingBalanceKind); len(got) != 2 {
		t.Fatalf("banking holds %d balances, want the joint account's 2", len(got))
	}
	if got := h.props(); got["syncState"] != "ok" || got["syncPending"] != nil {
		t.Fatalf("account = %v, want an ok sync with nothing left to resume", got)
	}
}

// TestSynciFollowsWhatSynciNoLongerReturns: an account the person removed is
// no longer synced, and a pending payment that books under a new id is one
// payment, linked to its other side.
func TestSynciFollowsWhatSynciNoLongerReturns(t *testing.T) {
	pending := synciTxn(1, 101, "-60", "2026-03-08", "p2p_payment", "Joint account", "rent")
	pending["booked"] = false
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.txns = []map[string]any{
			pending,
			synciTxn(2, 103, "60", "2026-03-08", "payport_faster_payments", "A Example", "rent"),
		}
	})
	h.wantPair("1", "2")
	h.upstream.edit(func() {
		h.upstream.accounts = slices.DeleteFunc(h.upstream.accounts, func(a map[string]any) bool { return a["id"] == 102 })
		h.upstream.txns[0] = synciTxn(3, 101, "-60", "2026-03-09", "p2p_payment", "Joint account", "rent")
	})
	h.ask("syncRequestedAt")
	h.wantTxns("2", "3")
	h.wantPair("2", "3")
	for _, row := range listLive(t, h.ds, bankingAccountKind) {
		if want := row.Properties["name"] != "Holiday pot"; row.Properties["synced"] != want {
			t.Fatalf("%v synced = %v, want %v", row.Properties["name"], row.Properties["synced"], want)
		}
	}
}

// TestSynciReadsEveryPageAndWindow: an account longer than the pages Synci
// allows is read in windows over several hops, and a pending row is deleted
// only once Synci says it holds none by that id.
func TestSynciReadsEveryPageAndWindow(t *testing.T) {
	var want []string
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.pageSize = 2
		for i := range 25 {
			day := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -i).Format(time.DateOnly)
			txn := synciTxn(100+i, 101, "-5", day, "mastercard", "Acme", "ACME")
			txn["booked"] = i > 2
			f.txns = append(f.txns, txn)
			want = append(want, strconv.Itoa(100+i))
		}
	})
	h.wantTxns(want...)
	// 100 is gone. 101 loses its date, so no window holds it, and stays.
	h.upstream.edit(func() {
		h.upstream.txns = h.upstream.txns[1:]
		h.upstream.txns[0]["booking_date"], h.upstream.requests = nil, nil
	})
	h.ask("fullSyncRequestedAt")
	h.wantTxns(want[1:]...)
	h.upstream.mu.Lock()
	defer h.upstream.mu.Unlock()
	for _, id := range []string{"100", "101"} {
		if !slices.Contains(h.upstream.requests, "/transactions/"+id) {
			t.Fatalf("the sync asked for %v, want transaction %s by its id", h.upstream.requests, id)
		}
	}
}

// TestSynciGoesOnPastAnAccountThatFails: a lasting 500 on one account's reads
// neither stops the others nor passes for a finished sync.
func TestSynciGoesOnPastAnAccountThatFails(t *testing.T) {
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.fail["/accounts/101/balances"] = http.StatusInternalServerError
		f.txns = []map[string]any{synciTxn(1, 103, "-5", "2026-03-01", "mastercard", "Acme", "ACME")}
	})
	h.wantTxns("1")
	got := h.props()
	if msg, _ := got["syncError"].(string); got["syncState"] != "erroring" || got["lastCompletedAt"] != nil || !strings.Contains(msg, "financial account 101") {
		t.Fatalf("account = %v, want an error naming account 101", got)
	}
	h.upstream.edit(func() { h.upstream.fail = map[string]int{} })
	h.ask("syncRequestedAt")
	if got := h.props(); got["syncState"] != "ok" || got["syncError"] != nil || got["lastCompletedAt"] == nil {
		t.Fatalf("account = %v, want the error gone", got)
	}
}

// TestSynciTellsPartiesApartByNumberAndName: a payment named by name alone
// while pending leaves no second counterparty when it books with an account
// number, two payees behind one number stay two, and later payments follow a
// merge the owner makes.
func TestSynciTellsPartiesApartByNumberAndName(t *testing.T) {
	pay := func(id int, payee, iban string) map[string]any {
		txn := synciTxn(id, 101, "-5", "2026-03-08", "other", payee, "LINE")
		txn["creditor"] = map[string]any{"name": payee}
		if iban != "" {
			txn["creditor"].(map[string]any)["iban"] = iban
		}
		return txn
	}
	parties := func(h *synciHouse) []string {
		var names []string
		for _, row := range listLive(h.t, h.ds, bankingPartyKind) {
			names = append(names, row.Properties["name"].(string))
		}
		slices.Sort(names)
		return names
	}
	const number = "GB00TEST00000000000001"
	h := newSynciHouse(t, func(f *synciUpstream) {
		pending := pay(1, "Acme Shop", "")
		pending["booked"] = false
		f.txns = []map[string]any{pending, pay(2, "Corner Cafe", number)}
	})
	if got := parties(h); !slices.Equal(got, []string{"Acme Shop", "Corner Cafe"}) {
		t.Fatalf("counterparties = %v", got)
	}
	named := refIDs(h.txns()["1"], "counterparty")
	h.upstream.edit(func() { h.upstream.txns[0] = pay(1, "Acme Shop", number) })
	h.ask("syncRequestedAt")
	shop, cafe := refIDs(h.txns()["1"], "counterparty"), refIDs(h.txns()["2"], "counterparty")
	if got := parties(h); !slices.Equal(got, []string{"Acme Shop", "Corner Cafe"}) || slices.Equal(shop, named) || slices.Equal(shop, cafe) {
		t.Fatalf("counterparties = %v, payments name %v and %v, want one of each", got, shop, cafe)
	}
	if _, err := h.ds.Merge(t.Context(), substrate.ActorPerson, substrate.MergeInput{
		Kind: bankingPartyKind, Winner: cafe[0], Loser: shop[0],
	}); err != nil {
		t.Fatal(err)
	}
	h.upstream.edit(func() { h.upstream.txns = append(h.upstream.txns, pay(3, "Acme Shop", number)) })
	h.ask("syncRequestedAt")
	if got := refIDs(h.txns()["3"], "counterparty"); !slices.Equal(got, cafe) {
		t.Fatalf("a later payment names %v, want %v, which the owner merged it into", got, cafe)
	}
}

// TestSynciKeepsWhatTheOwnerTyped: an empty field of Synci's clears what the
// adapter wrote there and nothing the owner did.
func TestSynciKeepsWhatTheOwnerTyped(t *testing.T) {
	h := newSynciHouse(t, func(f *synciUpstream) { f.accounts[0]["product_name"] = "Example Current" })
	current := func() *substrate.Record {
		for _, row := range listLive(t, h.ds, bankingAccountKind) {
			if row.Properties["name"] == "Current" {
				return row
			}
		}
		t.Fatal("banking holds no current account")
		return nil
	}
	for _, edit := range []struct {
		kind, id string
		props    map[string]any
	}{
		{bankingInstKind, "bic-exmpgb2l", map[string]any{"country": "GB"}},
		{bankingAccountKind, current().ID, map[string]any{"details": "Bills"}},
	} {
		if _, err := h.ds.Patch(t.Context(), substrate.ActorPerson, edit.kind, edit.id, substrate.PatchInput{Properties: edit.props}); err != nil {
			t.Fatal(err)
		}
	}
	h.upstream.edit(func() {
		h.upstream.institution["logo"] = "https://cdn.example.test/logo.png"
		delete(h.upstream.accounts[0], "product_name")
	})
	h.ask("syncRequestedAt")
	inst := mustGet(t, h.ds, bankingInstKind, "bic-exmpgb2l").Properties
	if inst["country"] != "GB" || inst["logoUrl"] != "https://cdn.example.test/logo.png" {
		t.Fatalf("institution = %v, want the owner's country beside Synci's logo", inst)
	}
	if got := current().Properties; got["details"] != "Bills" || got["productName"] != nil {
		t.Fatalf("account = %v, want the owner's details kept and the product name cleared", got)
	}
}

// TestSynciClearsWhatSynciEmpties: Synci leaves an empty field out, and a
// pairing it moves or drops frees the side it had named.
func TestSynciClearsWhatSynciEmpties(t *testing.T) {
	paired := func(id, account int, amount string, otherAccount, other any) map[string]any {
		txn := synciTxn(id, account, amount, "2026-03-08", "transfer", "Example", "LINE")
		txn["counterparty"] = map[string]any{"financial_account_id": otherAccount, "transaction_id": other, "pairing_status": nil}
		txn["codes"].(map[string]any)["merchant_category_code"] = "5411"
		return txn
	}
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.txns = []map[string]any{paired(1, 101, "-60", 102, 2), paired(2, 102, "60", 101, 1), paired(3, 103, "60", nil, nil)}
	})
	h.wantPair("1", "2")
	h.upstream.edit(func() {
		h.upstream.txns = []map[string]any{paired(1, 101, "-60", 103, 3), paired(2, 102, "60", nil, nil), paired(3, 103, "60", 101, 1)}
	})
	h.ask("syncRequestedAt")
	h.wantPair("1", "3")
	wantUnlinked(t, h.txns()["2"])

	bare := synciTxn(1, 101, "-60", "2026-03-08", "transfer", "Example", "LINE")
	bare["mapped_fields"] = map[string]any{"payee": "Example"}
	h.upstream.edit(func() {
		h.upstream.txns[0] = bare
		h.upstream.txns[2] = paired(3, 103, "60", nil, nil)
	})
	h.ask("syncRequestedAt")
	got := h.txns()
	wantUnlinked(t, got["1"])
	wantUnlinked(t, got["3"])
	if p := got["1"].Properties; p["merchantCategoryCode"] != nil || p["description"] != nil {
		t.Fatalf("transaction 1 = %v, want the merchant code and description cleared", p)
	}
}

// TestSynciScheduleWaitsOutAHold: a walk a rate limit stopped is not the
// schedule's to resume until the wait Synci named is over, nor at all while
// the owner has the schedule off.
func TestSynciScheduleWaitsOutAHold(t *testing.T) {
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.fail["/transactions"] = http.StatusTooManyRequests
		f.txns = []map[string]any{synciTxn(1, 101, "-5", "2026-03-01", "mastercard", "Acme", "ACME")}
	})
	held := h.props()
	if held["syncState"] != "throttled" || held["syncPending"] == nil || held["retryNotBefore"] == nil {
		t.Fatalf("account = %v, want a throttled walk to resume", held)
	}
	scheduled := func(change map[string]any) []string {
		t.Helper()
		h.upstream.edit(func() { h.upstream.requests, h.upstream.fail = nil, map[string]int{} })
		props := h.props()
		maps.Copy(props, change)
		s := newStepper(t, h.ds, synciPackage+"/syncisync", map[string]any{
			"inputs": map[string]any{"connector": map[string]any{"properties": map[string]any{
				"apiToken": fakeToken, "apiBase": h.upstream.URL,
			}}},
			"accounts": []any{map[string]any{"id": h.account, "type": synciAccountKind, "properties": props}},
		})
		s.drainApplying(nil)
		h.upstream.mu.Lock()
		defer h.upstream.mu.Unlock()
		return slices.Clone(h.upstream.requests)
	}
	if got := scheduled(nil); len(got) != 0 {
		t.Fatalf("the schedule asked for %v inside the hold", got)
	}
	if got := scheduled(map[string]any{"retryNotBefore": ago(time.Minute), "syncFrequency": "off"}); len(got) != 0 {
		t.Fatalf("the schedule asked for %v while it is off", got)
	}
	// The hold over, the walk goes on from the stage it had reached.
	if got := scheduled(map[string]any{"retryNotBefore": ago(time.Minute)}); len(got) == 0 || got[0] != "/transactions" {
		t.Fatalf("the schedule asked for %v, want the transactions the hold stopped", got)
	}
	healthDrain(t, h.ds)
	h.wantTxns("1")
	if got := h.props(); got["syncState"] != "ok" || got["retryNotBefore"] != nil || got["syncPending"] != nil {
		t.Fatalf("account = %v, want the hold and the walk cleared", got)
	}
}

// TestSynciSkipsACurrencyTheEngineRefuses: a brokerage row in one is left in
// the mirror, and never parks the adapter or the rows behind it.
func TestSynciSkipsACurrencyTheEngineRefuses(t *testing.T) {
	in := func(id int, amount, currency string) map[string]any {
		txn := synciTxn(id, 101, amount, "2026-03-01", "trade", "Example Broker", "TRADE")
		txn["currency"] = currency
		return txn
	}
	h := newSynciHouse(t, func(f *synciUpstream) {
		f.txns = []map[string]any{in(1, "0.5", "BTC"), in(2, "39000.1234", "CLF"), in(3, "1.5", "UYW"), in(4, "-1.5", "GBP")}
	})
	got := h.wantTxns("2", "3", "4")
	for id, want := range map[string]string{"2": "39000.1234 CLF", "3": "1.5000 UYW", "4": "-1.50 GBP"} {
		if have := vocabulary.FormatMoney(got[id].Properties["amount"]); have != want {
			t.Fatalf("transaction %s = %s, want %s", id, have, want)
		}
	}
	if mirror := listLive(t, h.ds, synciTxnKind); len(mirror) != 4 {
		t.Fatalf("the mirror holds %d transactions, want all 4", len(mirror))
	}
	if got := h.props()["newestItemAt"]; got != "2026-03-01T00:00:00Z" {
		t.Fatalf("newestItemAt = %v, want the newest booking date", got)
	}
}

// TestSynciCurrenciesMatchTheEngine holds the adapter's minor units to the
// engine's: a code it lacks is a payment left out of banking, and one it has
// wrong is an amount off by a power of ten.
func TestSynciCurrenciesMatchTheEngine(t *testing.T) {
	t.Parallel()
	b, ok := bundleRegistry(t, synciDir).BundleOf(synciPackage)
	if !ok {
		t.Fatalf("bundle %s missing from registry", synciPackage)
	}
	have := map[string]int{}
	for _, row := range regexp.MustCompile(`\((\d), """([A-Z\s]+)"""\)`).FindAllStringSubmatch(b.Modules["synci_api.py"], -1) {
		decimals, err := strconv.Atoi(row[1])
		if err != nil {
			t.Fatal(err)
		}
		for _, code := range strings.Fields(row[2]) {
			have[code] = decimals
		}
	}
	want := map[string]int{}
	for _, code := range vocabulary.Currencies() {
		want[code], _ = vocabulary.CurrencyDecimals(code)
	}
	if !maps.Equal(have, want) {
		t.Fatalf("synci_api.py counts %d currencies, the engine %d, or they disagree on one: %v, want %v", len(have), len(want), have, want)
	}
}
