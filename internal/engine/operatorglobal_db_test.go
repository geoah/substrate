package engine

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
)

func globalTotals(t *testing.T, db *sql.DB, day time.Time, cents float64, requests, tokens int64) {
	t.Helper()
	var got float64
	var calls, count int64
	if err := db.QueryRow(`SELECT cents::float8, requests, tokens::bigint
		FROM operator_usage_days WHERE day = $1::date`, day.UTC().Format(time.DateOnly)).Scan(&got, &calls, &count); err != nil {
		t.Fatal(err)
	}
	if !centsNear(got, cents) || calls != requests || count != tokens {
		t.Fatalf("usage = %v cents, %d requests, %d tokens, want %v, %d, %d", got, calls, count, cents, requests, tokens)
	}
}

// Each limit alone admits just one of the calls. The other repository
// cannot see the winner's row, and a loser leaves no reservation behind.
func TestOperatorGlobalConcurrentReservations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := &operatordefaults.Config{Budget: operatordefaults.Budget{CentsPerDay: 100}}
	ds := openInternalDataset(t, WithOperatorDefaults(cfg, "Example"))
	other := secondRepository(t, ds)
	clock := &testClock{now: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)}
	ds.svc.operatorNow = clock.Now
	for _, tc := range []struct {
		name  string
		limit operatordefaults.GlobalBudget
		usage operatorUsage
	}{
		{"cents", operatordefaults.GlobalBudget{CentsPerDay: 5, RequestsPerDay: 100, TokensPerDay: 1000, MaxConcurrent: 100}, operatorUsage{cents: 4.75}},
		{"free requests", operatordefaults.GlobalBudget{RequestsPerDay: 1, TokensPerDay: 1000, MaxConcurrent: 100}, operatorUsage{}},
		{"free tokens", operatordefaults.GlobalBudget{RequestsPerDay: 100, TokensPerDay: 7, MaxConcurrent: 100}, operatorUsage{tokens: 7}},
		{"in flight", operatordefaults.GlobalBudget{RequestsPerDay: 100, TokensPerDay: 1000, MaxConcurrent: 1}, operatorUsage{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.Budget.Global = &tc.limit
			clock.Set(clock.Now().Add(24 * time.Hour))
			type winner struct {
				ds *dataset
				r  *operatorReservation
			}
			const racers = 8
			winners := make(chan winner, racers)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range racers {
				d := []*dataset{ds, other}[i%2]
				wg.Go(func() {
					<-start
					r, err := d.reserveUsage(ctx, substrate.SlotLLM, tc.usage)
					if err == nil {
						winners <- winner{d, r}
					} else if !errors.Is(err, substrate.ErrAllowance) || !errors.Is(err, substrate.ErrGuard) {
						t.Errorf("reserve: %v", err)
					}
				})
			}
			close(start)
			wg.Wait()
			if n := len(winners); n != 1 {
				t.Fatalf("admitted %d, want one", n)
			}
			w := <-winners
			globalTotals(t, ds.db, clock.Now(), tc.usage.cents, 1, tc.usage.tokens)
			for _, d := range []*dataset{ds, other} {
				var n int
				start, _ := allowanceDay(clock.Now())
				if err := d.db.QueryRow(`SELECT count(*) FROM operator_spend_reservations WHERE opened_at >= $1`, start).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if (d == w.ds && n != 1) || (d != w.ds && n != 0) {
					t.Fatalf("%d visible rows in repository, winner = %v", n, d == w.ds)
				}
			}
			w.ds.settleUsage(ctx, w.r, tc.usage)
		})
	}
}

func TestOperatorGlobalExpiryMidnightAndRepositoryDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	g := &operatordefaults.GlobalBudget{CentsPerDay: 8, RequestsPerDay: 10, TokensPerDay: 100, MaxConcurrent: 1}
	cfg := &operatordefaults.Config{Budget: operatordefaults.Budget{CentsPerDay: 6, Global: g}}
	ds := openInternalDataset(t, WithOperatorDefaults(cfg, "Example"))
	start := time.Date(2026, 11, 6, 23, 59, 59, 0, time.UTC)
	clock := &testClock{now: start}
	ds.svc.operatorNow = clock.Now
	if _, err := ds.reserveOperator(ctx, substrate.SlotLLM, 7); !errors.Is(err, substrate.ErrAllowance) {
		t.Fatalf("past the repository allowance: %v", err)
	}
	old, err := ds.reserveUsage(ctx, substrate.SlotLLM, operatorUsage{cents: 6, tokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	other := secondRepository(t, ds)
	clock.Set(start.Add(time.Second))
	if _, err := other.reserveOperator(ctx, substrate.SlotSpeech, 0); !errors.Is(err, substrate.ErrAllowance) || !strings.Contains(err.Error(), "concurrent") {
		t.Fatalf("midnight released an active call: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	ds.settleUsage(canceled, old, operatorUsage{cents: 2, tokens: 70})
	globalTotals(t, other.db, start, 2, 1, 70)
	r, err := other.reserveOperator(ctx, substrate.SlotFunction, 6)
	if err != nil {
		t.Fatal(err)
	}
	ds.settleOperator(ctx, old, 0)
	if _, err := ds.reserveOperator(ctx, substrate.SlotSpeech, 0); !errors.Is(err, substrate.ErrAllowance) {
		t.Fatalf("a repeated settlement released another call: %v", err)
	}
	other.settleOperator(ctx, r, 5)
	if err := ds.svc.eraseRepository(ctx, other.info.ID); err != nil {
		t.Fatal(err)
	}
	fresh := secondRepository(t, ds)
	if len(operatorLedger(t, fresh)) != 0 {
		t.Fatal("the new repository inherited a reservation")
	}
	if _, err := fresh.reserveOperator(ctx, substrate.SlotLLM, 4); !errors.Is(err, substrate.ErrAllowance) {
		t.Fatalf("deletion refunded global spend: %v", err)
	}
	r, err = fresh.reserveUsage(ctx, substrate.SlotLLM, operatorUsage{cents: 3, tokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	clock.Set(clock.Now().Add(operatorReservationExpiry))
	if err := expireOperatorReservations(ctx, fresh.db, clock.Now()); err != nil {
		t.Fatal(err)
	}
	fresh.settleUsage(ctx, r, operatorUsage{})
	globalTotals(t, ds.db, clock.Now(), 8, 2, 100)
}

func TestOperatorGlobalFreeModelsAndEmbeddings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	emb := newOperatorEmbedFake(t)
	ds, row, op, clock := openOperatorDataset(t, func(u string) *operatordefaults.Config {
		cfg := operatorChatConfig(u, emb.srv.URL, 100)
		cfg.LLM["chatllm"].Models = []operatordefaults.Model{{Model: "chat", InputPer1M: "0", OutputPer1M: "0"}}
		cfg.LLM["vectors"].Embeddings.Per1M = "0"
		cfg.Budget.Global = &operatordefaults.GlobalBudget{RequestsPerDay: 3, TokensPerDay: 100000, MaxConcurrent: 1}
		return cfg
	})
	emptyTheChatRow(t, ds, row.srv.URL)
	other := secondRepository(t, ds)
	entry := ds.svc.operatorDefaults.LLM["chatllm"]
	pc := operatorProviderConfig(entry)
	inner, err := llm.New(pc.wire, pc.cfg)
	if err != nil {
		t.Fatal(err)
	}
	client := newOperatorLLMClient(ds, pc, inner)
	req := llm.Request{Model: "chat", Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}}}
	op.script("chat", fakeTurn{content: "ok", cacheReadTokens: 3}, fakeTurn{status: http.StatusUnauthorized})
	if _, err := client.Complete(ctx, req, nil); err != nil {
		t.Fatal(err)
	}
	globalTotals(t, other.db, clock.Now(), 0, 1, 15)
	if _, err := client.Complete(ctx, req, nil); err == nil {
		t.Fatal("a vendor refusal succeeded")
	}
	globalTotals(t, other.db, clock.Now(), 0, 2, 15)
	p, err := other.openOperatorEmbedProvider(ds.svc.operatorDefaults.LLM["vectors"])
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{"hi"}
	if _, err := p.Embed(ctx, texts); err != nil {
		t.Fatal(err)
	}
	globalTotals(t, ds.db, clock.Now(), 0, 3, 15+embedCeiling(texts, 0).tokens)
	if _, err := p.Embed(ctx, texts); !errors.Is(err, substrate.ErrAllowance) || len(emb.authsSeen()) != 1 {
		t.Fatalf("exhausted embeddings: %v, calls %d", err, len(emb.authsSeen()))
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, chatter, substrate.ChatInput{Message: "hi"}, nil); !errors.Is(err, substrate.ErrAllowance) || len(op.requestsOf("chat")) != 2 {
		t.Fatalf("exhausted chat: %v, calls %d", err, len(op.requestsOf("chat")))
	}
	mustPatchInternal(t, ds, typeProvider, "chatllm", map[string]any{"apiKey": "personal-fixture"})
	row.script("chat", fakeTurn{content: "ok"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, chatter, substrate.ChatInput{Message: "hi"}, nil); err != nil {
		t.Fatalf("own key: %v", err)
	}
	globalTotals(t, ds.db, clock.Now(), 0, 3, 15+embedCeiling(texts, 0).tokens)
}

// An upgrade during the day must still see the earlier binary's settled
// and pending charges, including a request priced at zero.
func TestOperatorGlobalMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dsn := testdb.NewSchema(t)
	raw, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if err := ensureRoles(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if err := MigrateThrough(ctx, dsn, 35); err != nil {
		t.Fatal(err)
	}
	day := time.Now().UTC()
	if _, err := raw.ExecContext(ctx, `
		INSERT INTO operator_spend_reservations (repository, slot, opened_at, ceiling_cents, settled_cents, settled_at)
		VALUES ('a', 'llm', $1, 6, 1, $1), ('b', 'speech', $1, 3, NULL, NULL), ('b', 'llm', $1, 0, 0, $1)`, day); err != nil {
		t.Fatal(err)
	}
	if err := MigrateThrough(ctx, dsn, 36); err != nil {
		t.Fatal(err)
	}
	app, err := openScoped(dsn, Scope{Repository: "a"}, roleApp)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	globalTotals(t, app, day, 4, 3, 0)
	var owner string
	var definer, execute, write bool
	if err := app.QueryRowContext(ctx, `
		SELECT pg_get_userbyid(proowner), prosecdef,
		       has_function_privilege(oid, 'EXECUTE'),
		       has_table_privilege('operator_usage_days', 'INSERT,UPDATE,DELETE,TRUNCATE')
		  FROM pg_proc WHERE oid = 'account_operator_usage()'::regprocedure`).Scan(&owner, &definer, &execute, &write); err != nil {
		t.Fatal(err)
	}
	if owner != roleMaint || !definer || execute || write {
		t.Fatalf("trigger owner %s, definer %v, app execute %v, app write %v", owner, definer, execute, write)
	}
	var visible int
	if err := app.QueryRowContext(ctx, `SELECT count(*) FROM operator_spend_reservations`).Scan(&visible); err != nil || visible != 1 {
		t.Fatalf("visible ledger rows %d, %v, want only the scoped one", visible, err)
	}
}

func TestOperatorGlobalTokenBudgetSurvivesPriceChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	op := newFakeLLM(t)
	cfg := operatorChatConfig(op.srv.URL, "", 100)
	entry := cfg.LLM["chatllm"]
	req := llm.Request{Model: "chat", Messages: []llm.Message{{Role: llm.RoleUser, Content: "hello"}}}
	limit := int64(estimatePromptTokens(req) + entry.MaxOutputTokens)
	cfg.Budget.Global = &operatordefaults.GlobalBudget{CentsPerDay: 100, RequestsPerDay: 10, TokensPerDay: limit, MaxConcurrent: 2}
	ds := openCoreDataset(t, WithOperatorDefaults(cfg, "Example"))
	day := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	ds.svc.operatorNow = func() time.Time { return day }
	client := func() llm.Client {
		pc := operatorProviderConfig(entry)
		inner, err := llm.New(pc.wire, pc.cfg)
		if err != nil {
			t.Fatal(err)
		}
		return newOperatorLLMClient(ds, pc, inner)
	}
	op.script("chat", fakeTurn{content: "hello"}, fakeTurn{content: "ok", noCompletionCount: true})
	if _, err := client().Complete(ctx, req, nil); err != nil {
		t.Fatal(err)
	}
	const firstCents = (10*1.0 + 5*5.0) / 1e6 * 100
	globalTotals(t, ds.db, day, firstCents, 1, 15)
	entry.Models[0].InputPer1M, entry.Models[0].OutputPer1M = "0", "0"
	if _, err := client().Complete(ctx, req, nil); !errors.Is(err, substrate.ErrAllowance) || len(op.requestsOf("chat")) != 1 {
		t.Fatalf("free call exceeding the token limit = %v, vendor calls %d", err, len(op.requestsOf("chat")))
	}
	// Make the next reservation fit exactly. A partial report on a free
	// call keeps the tokens reserved, and the first call keeps its price.
	req.Params.MaxTokens = entry.MaxOutputTokens - 15
	if _, err := client().Complete(ctx, req, nil); err != nil {
		t.Fatal(err)
	}
	globalTotals(t, ds.db, day, firstCents, 2, limit)
}

func TestOperatorLimitPreflightMatchesReservation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	cfg := &operatordefaults.Config{Budget: operatordefaults.Budget{CentsPerDay: 100}}
	ds := openInternalDataset(t, WithOperatorDefaults(cfg, "Example"))
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	ds.svc.operatorNow = func() time.Time { return now }
	const reset = "2027-01-01T00:00:00Z"
	for _, tc := range []struct {
		name  string
		max   operatordefaults.GlobalBudget
		cost  operatorUsage
		kind  string
		retry string
	}{
		{"spend", operatordefaults.GlobalBudget{CentsPerDay: 1, RequestsPerDay: 5, TokensPerDay: 100, MaxConcurrent: 1}, operatorUsage{cents: 2}, substrate.LimitSharedSpend, reset},
		{"tokens", operatordefaults.GlobalBudget{RequestsPerDay: 5, TokensPerDay: 1, MaxConcurrent: 1}, operatorUsage{tokens: 2}, substrate.LimitSharedTokens, reset},
		{"requests paused", operatordefaults.GlobalBudget{MaxConcurrent: 1}, operatorUsage{}, substrate.LimitPaused, ""},
		{"slots paused", operatordefaults.GlobalBudget{RequestsPerDay: 5}, operatorUsage{}, substrate.LimitPaused, ""},
		{"paid calls paused", operatordefaults.GlobalBudget{RequestsPerDay: 5, MaxConcurrent: 1}, operatorUsage{cents: 1}, substrate.LimitPaused, ""},
		{"token calls paused", operatordefaults.GlobalBudget{RequestsPerDay: 5, MaxConcurrent: 1}, operatorUsage{tokens: 1}, substrate.LimitPaused, ""},
		{"repository", operatordefaults.GlobalBudget{RequestsPerDay: 5, MaxConcurrent: 1}, operatorUsage{cents: 101}, substrate.LimitRepositorySpend, reset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.Budget.Global = &tc.max
			hold, err := ds.callAllowanceHold(ctx, tc.cost)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ds.reserveUsage(ctx, substrate.SlotLLM, tc.cost)
			for _, e := range []error{hold.refusal(), err} {
				var r *substrate.AllowanceError
				if !errors.As(e, &r) || !errors.Is(e, substrate.ErrGuard) || r.LimitKind != tc.kind || r.RetryAt != tc.retry || r.Message != hold.text {
					t.Fatalf("limit = %+v, error = %v, want %q reset %q", hold, e, tc.kind, tc.retry)
				}
			}
		})
	}
	if n := len(operatorLedger(t, ds)); n != 0 {
		t.Fatalf("refusals left %d reservations", n)
	}
	cfg.Budget.Global = &operatordefaults.GlobalBudget{RequestsPerDay: 2, MaxConcurrent: 1}
	first, err := ds.reserveOperator(ctx, substrate.SlotLLM, 0)
	if err != nil {
		t.Fatal(err)
	}
	hold, err := ds.callAllowanceHold(ctx, operatorUsage{})
	if err != nil || hold.limit.LimitKind != substrate.LimitConcurrent || hold.limit.RetryAt != "" || strings.Contains(hold.text, "UTC") {
		t.Fatalf("busy = %+v, %v", hold, err)
	}
	ds.settleOperator(ctx, first, 0)
	second, err := ds.reserveOperator(ctx, substrate.SlotLLM, 0)
	if err != nil {
		t.Fatal(err)
	}
	ds.settleOperator(ctx, second, 0)
	hold, err = ds.callAllowanceHold(ctx, operatorUsage{})
	if err != nil || hold.limit.LimitKind != substrate.LimitSharedRequests || hold.limit.RetryAt != reset {
		t.Fatalf("requests = %+v, %v", hold, err)
	}
	now = now.Add(time.Second)
	if h, err := ds.callAllowanceHold(ctx, operatorUsage{}); err != nil || h.text != "" {
		t.Fatalf("after midnight: %+v, %v", h, err)
	}
}
