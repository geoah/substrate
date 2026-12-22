package engine

// The spend cap (decision 0149). An agent's cap and the repository's
// `substrate.reamde.dev/llm/spendCentsPerDay` setting cap what root agent
// runs may spend in a rolling 24 hours, whoever's key pays. An agent's cap
// is the `spendCentsPerDay` of the owner's `llm/agentoverride` for it, where
// that sets one, and otherwise its declared `budgets.spendCentsPerDay`
// (decision 0314). At a cap the dispatcher HOLDS the agent's triggers: the delivery is not claimed, so the
// cursor or fire state stays, no run row and no park is written, and the
// next pass checks again. A chat, a direct call, a hand's run, wake or
// retry, and any other root run are refused before the loop opens a thread.
//
// Spend is what the threads RECORDED, by the clock hour it was recorded in:
// the `hourlyCost` of the repository's root threads (a root thread's cost
// already rolls up its sub-agents'), read once per dispatcher pass as a
// snapshot (decision 0349). What the snapshot cannot hold yet is kept here,
// in memory, per root run and keyed by its thread: the charges of a run still
// going, the cost a settle committed after the snapshot was read, and the
// charges of a run whose settle never committed, which no row will ever carry
// and which therefore stay counted for the whole window. A thread's row cost
// only grows, so a snapshot that read less of it than a settle wrote was read
// before that settle: this is what keeps a run from counting twice.
//
// The documented overshoot: a run admitted under a cap runs to its own end
// (its maxTurns and deadline still bound it), and a model call already
// running is charged only when it returns, so an admission made meanwhile
// cannot see it. The in-memory part does not survive a restart.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	// spendSettingID is the repository's cap: a core `setting` under the llm
	// package's prefix (decision 0076). Nothing seeds it, so an absent row or
	// an empty value is no cap.
	spendSettingID = "substrate.reamde.dev/llm/spendCentsPerDay"
	// spendWindow is how far back the rolling window reaches. An hour's spend
	// counts until the whole hour has left it, so a cent counts for a day and
	// up to an hour more, never for less.
	spendWindow = 24 * time.Hour
	// spendViewMaxAge bounds how old a read of the snapshot and the
	// repository cap may be for a check made outside a dispatcher pass (a
	// status read, a chat), since a pass is what expires it.
	spendViewMaxAge = time.Minute
	// spendEpsilon absorbs a float sum's last bits.
	spendEpsilon = 1e-9
)

// propThreadHourlyCost is what each clock hour added to a root thread's
// `costUSD`, the hours that left the window dropped (stampHourlyCost).
const propThreadHourlyCost = "hourlyCost"

// spendSnapshotQuery reads the root threads that may hold spend of the
// window. Root threads only (agentDepth 0), because a root thread's cost
// already holds its sub-agents' spend. Tombstoned threads count: the money
// was spent. The updated_at bound is a prefilter the index serves: what
// raised a thread's cost updated its row, and the minute of slack covers the
// transaction's own clock.
var spendSnapshotQuery = `
	SELECT id, ` + referencePathSQL("props", "agent") + `, coalesce((props->>'costUSD')::float8, 0),
	       coalesce(props->>'finishedAt', ''), coalesce(props->'` + propThreadHourlyCost + `', 'null')
	FROM records
	WHERE kind = $1
	  AND coalesce(props->>'agentDepth', '0') = '0'
	  AND updated_at >= $2::timestamptz - interval '1 minute'`

// hourlySpend is what was spent in each clock hour, in USD, by the hour's
// number since the epoch.
type hourlySpend map[int64]float64

func spendHour(at time.Time) int64 { return at.Unix() / 3600 }

// hourLeaves is when an hour's spend stops counting: the end of the hour, a
// window later.
func hourLeaves(hour int64) time.Time {
	return time.Unix((hour+1)*3600, 0).UTC().Add(spendWindow)
}

func (h hourlySpend) add(other hourlySpend) {
	for hour, usd := range other {
		h[hour] += usd
	}
}

// at is what the hours still in the window at now add up to.
func (h hourlySpend) at(now time.Time) float64 {
	sum := 0.0
	for hour, usd := range h {
		if hourLeaves(hour).After(now) {
			sum += usd
		}
	}
	return sum
}

// under is the earliest time at which enough of the hours have left the window
// for the spend to be under a cap it has reached, as long as nothing else is
// spent. A cap of 0 has none.
func (h hourlySpend) under(capCents int) (time.Time, bool) {
	for _, hour := range slices.Sorted(maps.Keys(h)) {
		if at := hourLeaves(hour); !reachedCap(h.at(at), capCents) {
			return at, true
		}
	}
	return time.Time{}, false
}

// spendLedger is one repository's spend bookkeeping in this process.
type spendLedger struct {
	// fill serializes reads of the cap and the snapshot, so concurrent
	// checks make one query rather than one each.
	fill sync.Mutex

	mu sync.Mutex
	// caps is the last read of the owner's caps, sums the last snapshot of
	// the window; nil until a check needs one and after a pass expires them.
	caps *spendCaps
	sums *spendSums
	// runs is every root run going now, and the ones that ended lately whose
	// cost a snapshot may not hold yet (spendRun).
	runs []*spendRun
	// held is the triggers the dispatcher holds now, so a hold is logged
	// when it starts and when it ends, never on every pass.
	held map[string]bool
	// finishing, set only by tests, runs as a root run ends: after its
	// settle committed or failed, before a run no settle committed is
	// marked lost.
	finishing func(*spendRun)
	// now, set only by tests, is the ledger's clock: the window's cutoff,
	// every stamp and every age read it. nil is the wall clock.
	now func() time.Time
}

// clock is the time the ledger reads.
func (s *spendLedger) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// spendRunState is where one root run's charges are counted.
type spendRunState int

const (
	// spendRunning: the loop runs and its charges are on no row yet.
	spendRunning spendRunState = iota
	// spendCommitted: a settle committed the run's cost onto the thread row.
	spendCommitted
	// spendLost: the run ended and no settle committed its charges (a
	// failed write, a panic, a canceled context, a deleted thread); no row
	// will carry them, so they count until they leave the window.
	spendLost
)

// spendRun is one root run's spend, keyed by the root thread it settles on.
type spendRun struct {
	agent  string
	thread string
	// charge is what the run's chain charged, in USD.
	charge float64
	state  spendRunState
	// total is the thread's costUSD as the committed settle left it.
	total float64
	// at is when the run left spendRunning: its settle's commit, or its end.
	at time.Time
}

// spendCaps is one read of the caps the owner wrote: the repository's
// setting and the cap of every live llm/agentoverride that sets one.
type spendCaps struct {
	readAt time.Time
	// cents is the setting's value; nil is no cap.
	cents *int
	// bad is the setting's value when it is not a whole number of cents at
	// or above 0; every agent run is held until it is.
	bad string
	// agents is the owner's cap of each agent an agentoverride sets one for,
	// by agent identity.
	agents map[string]ownerSpendCap
}

// ownerSpendCap is the cap the owner's llm/agentoverride sets for one agent.
type ownerSpendCap struct {
	cents int
	// id is that record's id, which a hold names.
	id string
}

// spendSums is one snapshot of the window's settled spend, in USD.
type spendSums struct {
	readAt time.Time
	// threads is the costUSD of each root thread the snapshot read.
	threads map[string]float64
	byAgent map[string]hourlySpend
	all     hourlySpend
}

// expire drops both reads, so the next check reads the caps and the
// snapshot again. The dispatcher calls it at the start of every pass.
func (s *spendLedger) expire() {
	s.mu.Lock()
	s.caps, s.sums = nil, nil
	s.mu.Unlock()
}

// expireCap drops the caps' read alone: a hand's entry and a status read
// see a cap written a moment ago, while the snapshot stays one per pass.
func (s *spendLedger) expireCap() {
	s.mu.Lock()
	s.caps = nil
	s.mu.Unlock()
}

// open starts counting one root run on its thread.
func (s *spendLedger) open(agent, thread string) *spendRun {
	r := &spendRun{agent: agent, thread: thread}
	s.mu.Lock()
	s.runs = append(s.runs, r)
	s.mu.Unlock()
	return r
}

// charge adds one completion's cost to a running root run.
func (s *spendLedger) charge(r *spendRun, usd float64) {
	if r == nil || usd <= 0 {
		return
	}
	s.mu.Lock()
	r.charge += usd
	s.mu.Unlock()
}

// commit records that a settle put the run's charges on its thread row, whose
// costUSD is total since. The settle calls it the moment its transaction
// commits, before anything else the loop does on its way out.
func (s *spendLedger) commit(r *spendRun, total float64) {
	if r == nil {
		return
	}
	s.mu.Lock()
	r.state, r.total, r.at = spendCommitted, total, s.clock()
	s.mu.Unlock()
}

// finish ends a root run. A run no settle committed is lost: no row will
// carry its charges.
func (s *spendLedger) finish(r *spendRun) {
	if r == nil {
		return
	}
	if s.finishing != nil {
		s.finishing(r)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.state == spendRunning {
		r.state, r.at = spendLost, s.clock()
	}
	s.prune(s.clock())
}

// prune drops what no check needs any longer: a commit older than twice the
// snapshot's age limit, because every snapshot in use was read after it, and a
// lost run once it leaves the window. Every spend read prunes, not only a
// run's end, so an idle repository's cap is not held by an entry nothing ends.
// Caller holds mu.
func (s *spendLedger) prune(now time.Time) {
	s.runs = slices.DeleteFunc(s.runs, func(r *spendRun) bool {
		switch r.state {
		case spendCommitted:
			return now.Sub(r.at) >= 2*spendViewMaxAge
		case spendLost:
			return r.charge <= 0 || !hourLeaves(spendHour(r.at)).After(now)
		}
		return false
	})
}

// unsettled is what the snapshot does not hold, per agent identity and in
// all: the charges of every run still going, of every run whose settle came
// after the snapshot was read, and of every lost run. Caller holds mu.
func (s *spendLedger) unsettled(sums *spendSums, now time.Time) (map[string]hourlySpend, hourlySpend) {
	byAgent, all := map[string]hourlySpend{}, hourlySpend{}
	for _, r := range s.runs {
		at := r.at
		switch r.state {
		case spendRunning:
			at = now
		case spendCommitted:
			if have, read := sums.threads[r.thread]; read && have >= r.total-spendEpsilon {
				continue
			}
		}
		one := hourlySpend{spendHour(at): r.charge}
		all.add(one)
		if byAgent[r.agent] == nil {
			byAgent[r.agent] = hourlySpend{}
		}
		byAgent[r.agent].add(one)
	}
	return byAgent, all
}

// readSpendCaps reads the caps the owner wrote: the setting row's value,
// parsed, and the cap each live llm/agentoverride sets.
func (ds *dataset) readSpendCaps(ctx context.Context) (*spendCaps, error) {
	out := &spendCaps{readAt: ds.spend.clock()}
	agents, err := ds.ownerSpendCaps(ctx)
	if err != nil {
		return nil, err
	}
	out.agents = agents
	row, err := ds.loadRowDB(ctx, eref{Kind: kindSetting, ID: spendSettingID})
	if err != nil || row == nil || row.DeletedAt != nil {
		return out, err
	}
	value := propString(row, propSettingValue)
	if value == "" {
		return out, nil
	}
	n, ok := parseSpendCents(value)
	if !ok {
		out.bad = value
		return out, nil
	}
	out.cents = &n
	return out, nil
}

// ownerSpendCapsQuery reads every live llm/agentoverride that sets a daily
// cap: its id, the agent it names and the cap.
var ownerSpendCapsQuery = `
	SELECT id, ` + referencePathSQL("props", propOverrideAgent) + `, props->>'spendCentsPerDay'
	FROM records
	WHERE kind = $1 AND deleted_at IS NULL AND props ? 'spendCentsPerDay'`

// ownerSpendCaps is the cap each live llm/agentoverride sets, by agent
// identity. The write keeps one live record per agent
// (guardAgentOverrideWrite), so where history holds two all the same, the
// lower holds. A cap that does not read as whole cents is skipped: the kind
// bounds it on write.
func (ds *dataset) ownerSpendCaps(ctx context.Context) (map[string]ownerSpendCap, error) {
	rows, err := ds.db.QueryContext(ctx, ownerSpendCapsQuery, vocabulary.KindLLMAgentOverride)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ownerSpendCap{}
	for rows.Next() {
		var id string
		var agent, value sql.NullString
		if err := rows.Scan(&id, &agent, &value); err != nil {
			return nil, err
		}
		n, ok := parseSpendCents(value.String)
		if !agent.Valid || !ok {
			continue
		}
		ident := strings.TrimPrefix(agent.String, kindAgent+"/")
		if have, seen := out[ident]; !seen || n < have.cents || (n == have.cents && id < have.id) {
			out[ident] = ownerSpendCap{cents: n, id: id}
		}
	}
	return out, rows.Err()
}

// parseSpendCents reads a cap: a whole number of cents from 0 to the largest
// integer an `int` property holds exactly. Parsed at the platform's int width,
// so where int is 32 bits a cap past it is refused rather than truncated into
// a smaller one.
func parseSpendCents(value string) (int, bool) {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || int64(n) > vocabulary.MaxAgentSpendCentsPerDay {
		return 0, false
	}
	return n, true
}

// spendCapsNow returns the owner's caps, read again when the last read is
// gone or older than spendViewMaxAge.
func (ds *dataset) spendCapsNow(ctx context.Context) (*spendCaps, error) {
	s := &ds.spend
	fresh := func() *spendCaps {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.caps != nil && s.clock().Sub(s.caps.readAt) < spendViewMaxAge {
			return s.caps
		}
		return nil
	}
	if r := fresh(); r != nil {
		return r, nil
	}
	s.fill.Lock()
	defer s.fill.Unlock()
	if r := fresh(); r != nil {
		return r, nil
	}
	r, err := ds.readSpendCaps(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.caps = r
	s.mu.Unlock()
	return r, nil
}

// spendSettled returns the window's snapshot, read again when the last one
// is gone or older than spendViewMaxAge.
func (ds *dataset) spendSettled(ctx context.Context) (*spendSums, error) {
	s := &ds.spend
	fresh := func() *spendSums {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.sums != nil && s.clock().Sub(s.sums.readAt) < spendViewMaxAge {
			return s.sums
		}
		return nil
	}
	if r := fresh(); r != nil {
		return r, nil
	}
	s.fill.Lock()
	defer s.fill.Unlock()
	if r := fresh(); r != nil {
		return r, nil
	}
	sums, err := ds.querySpendSums(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.sums = sums
	s.mu.Unlock()
	return sums, nil
}

// querySpendSums snapshots the window: each root thread's cost, and what each
// hour cost per agent and in all.
func (ds *dataset) querySpendSums(ctx context.Context) (*spendSums, error) {
	readAt := ds.spend.clock()
	// The window's first hour began up to an hour before the window does.
	rows, err := ds.db.QueryContext(ctx, spendSnapshotQuery, typeThread, readAt.UTC().Add(-spendWindow-time.Hour))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := &spendSums{readAt: readAt, threads: map[string]float64{}, byAgent: map[string]hourlySpend{}, all: hourlySpend{}}
	for rows.Next() {
		var id, finished string
		var agent sql.NullString
		var usd float64
		var stored []byte
		if err := rows.Scan(&id, &agent, &usd, &finished, &stored); err != nil {
			return nil, err
		}
		hours, err := storedHours(stored, usd, finished)
		if err != nil {
			return nil, fmt.Errorf("thread %s: %w", id, err)
		}
		out.threads[id] = usd
		out.all.add(hours)
		ident := strings.TrimPrefix(agent.String, kindAgent+"/")
		if out.byAgent[ident] == nil {
			out.byAgent[ident] = hourlySpend{}
		}
		out.byAgent[ident].add(hours)
	}
	return out, rows.Err()
}

// storedHours reads a thread's `hourlyCost`. A thread that has spent nothing
// since the property was declared has none, and counts its whole cost when it
// last finished.
func storedHours(stored []byte, usd float64, finished string) (hourlySpend, error) {
	var entries []struct {
		Hour    time.Time `json:"hour"`
		CostUSD float64   `json:"costUSD"`
	}
	if err := json.Unmarshal(stored, &entries); err != nil {
		return nil, err
	}
	hours := hourlySpend{}
	for _, e := range entries {
		hours[spendHour(e.Hour)] += e.CostUSD
	}
	if entries == nil {
		if at, err := time.Parse(time.RFC3339Nano, finished); err == nil && usd > 0 {
			hours[spendHour(at)] = usd
		}
	}
	return hours, nil
}

// stampHourlyCost keeps a root thread's `hourlyCost` in every write that
// raises its `costUSD`, whichever of a run's settle, its title, a job's end
// or a voice turn makes it. A thread from before the property takes it with its
// first write, whatever that changes, while its `finishedAt` still says when
// it spent what it cost.
func (t *txn) stampHourlyCost(sp *applySpec, row, before *erow, accepted []string) ([]string, error) {
	if sp.ty.Identity != typeThread || t.movingRecords || sp.ty.Props[propThreadHourlyCost] == nil {
		return accepted, nil
	}
	if depth, _ := anyFloat(row.Props["agentDepth"]); depth != 0 {
		return accepted, nil
	}
	usd, _ := anyFloat(row.Props["costUSD"])
	was, hours, untold := 0.0, hourlySpend{}, false
	if before != nil {
		was, _ = anyFloat(before.Props["costUSD"])
		untold = was > 0 && before.Props[propThreadHourlyCost] == nil
		stored, err := json.Marshal(before.Props[propThreadHourlyCost])
		if err != nil {
			return nil, err
		}
		if hours, err = storedHours(stored, was, propString(before, "finishedAt")); err != nil {
			return nil, err
		}
	}
	if usd <= was && !untold {
		return accepted, nil
	}
	now := t.ds.spend.clock()
	if usd > was {
		hours[spendHour(now)] += usd - was
	}
	entries := []any{}
	for _, hour := range slices.Sorted(maps.Keys(hours)) {
		if hourLeaves(hour).After(now) {
			entries = append(entries, map[string]any{
				"hour": time.Unix(hour*3600, 0).UTC().Format(time.RFC3339), "costUSD": hours[hour],
			})
		}
	}
	row.Props[propThreadHourlyCost] = entries
	return append(accepted, propThreadHourlyCost), nil
}

// spendOf is what ag's root runs and the repository's root runs have spent
// in each hour of the window: the snapshot, and what it does not hold yet
// (spendLedger.unsettled).
func (ds *dataset) spendOf(ctx context.Context, ag *vocabulary.Agent) (agent, all hourlySpend, err error) {
	sums, err := ds.spendSettled(ctx)
	if err != nil {
		return nil, nil, err
	}
	ident := ag.Identity()
	s := &ds.spend
	s.mu.Lock()
	now := s.clock()
	s.prune(now)
	byAgent, all := s.unsettled(sums, now)
	s.mu.Unlock()
	agent = hourlySpend{}
	agent.add(sums.byAgent[ident])
	agent.add(byAgent[ident])
	all.add(sums.all)
	return agent, all, nil
}

// The owner's rolling caps take precedence over an operator allowance.
func (ds *dataset) spendHold(ctx context.Context, ag *vocabulary.Agent, threadID string) (spendHold, error) {
	hold, err := ds.personSpendHold(ctx, ag)
	if err != nil || hold.text != "" {
		return hold, err
	}
	return ds.allowanceHold(ctx, ag, threadID)
}

// personSpendHold says why a root run of ag is held at the person's own caps,
// or an empty hold when it may run: at the agent's cap (agentSpendCap) or the
// repository's, whichever lets a run start last. They are compared in cents
// against the spend, so a zero cap holds every run.
func (ds *dataset) personSpendHold(ctx context.Context, ag *vocabulary.Agent) (spendHold, error) {
	caps, err := ds.spendCapsNow(ctx)
	if err != nil {
		return spendHold{}, err
	}
	if caps.bad != "" {
		return spendHold{
			text: fmt.Sprintf("spend cap unreadable: setting %s holds %q, which is not a whole number of cents, so every agent run is held until it is",
				spendSettingID, caps.bad),
			limit: substrate.AllowanceLimit{LimitKind: substrate.LimitCapUnreadable},
		}, nil
	}
	agentCap, where := agentSpendCap(ag, caps)
	if agentCap == nil && caps.cents == nil {
		return spendHold{}, nil
	}
	agent, all, err := ds.spendOf(ctx, ag)
	if err != nil {
		return spendHold{}, err
	}
	var hold spendHold
	now := ds.spend.clock()
	if agentCap != nil {
		hold = capHold(substrate.LimitAgentCap, agent, *agentCap, now, func(spent int64) string {
			return fmt.Sprintf("spend cap reached: agent %s spent %d of its %d cents in the last 24 hours (%s)", ag.Identity(), spent, *agentCap, where)
		})
	}
	if caps.cents != nil {
		repository := capHold(substrate.LimitRepositoryCap, all, *caps.cents, now, func(spent int64) string {
			return fmt.Sprintf("spend cap reached: the repository spent %d of its %d cents in the last 24 hours (setting %s)", spent, *caps.cents, spendSettingID)
		})
		if repository.outlasts(hold) {
			hold = repository
		}
	}
	return hold, nil
}

// capHold is the hold of a cap the spend has reached, or an empty one under
// it: what says the spend in cents, and the hold adds when it ends.
func capHold(kind string, spent hourlySpend, capCents int, now time.Time, says func(spent int64) string) spendHold {
	usd := spent.at(now)
	if !reachedCap(usd, capCents) {
		return spendHold{}
	}
	hold := spendHold{text: says(spentCents(usd)), limit: substrate.AllowanceLimit{LimitKind: kind}}
	if at, ends := spent.under(capCents); ends {
		hold.limit.RetryAt = at.Format(time.RFC3339)
		hold.text += "; a run may start again at " + hold.limit.RetryAt
	}
	return hold
}

// agentSpendCap is the cap a root run of ag is held to, and where it is
// written, or nil for none: the cap the owner's llm/agentoverride for the
// agent sets, which replaces the declared one, else the declared
// `budgets.spendCentsPerDay` (decision 0314).
func agentSpendCap(ag *vocabulary.Agent, caps *spendCaps) (*int, string) {
	if own, set := caps.agents[ag.Identity()]; set {
		return &own.cents, vocabulary.KindLLMAgentOverride + " " + own.id
	}
	if ag.Budgets.SpendCentsPerDay == nil {
		return nil, ""
	}
	return ag.Budgets.SpendCentsPerDay, "budgets.spendCentsPerDay"
}

// reachedCap compares a spend in USD against a cap in cents. The epsilon
// keeps a float sum that should equal the cap from reading one hair under.
func reachedCap(usd float64, capCents int) bool {
	return usd*100 >= float64(capCents)-spendEpsilon
}

// spentCents rounds a spend up to whole cents, so a held run never reads as
// spending less than its cap. The epsilon absorbs a float's last bit
// (0.07 * 100 is 7.000000000000001).
func spentCents(usd float64) int64 {
	return int64(math.Ceil(usd*100 - spendEpsilon))
}

// refuseAtSpendCap checks a root run of ag that no dispatcher walk admitted:
// a chat, a direct call, a hand's run, wake or retry. It reads the
// repository cap again, so a cap raised a moment ago admits the run. It
// answers the context the run goes on with, marked admitted, or the refusal.
func (ds *dataset) refuseAtSpendCap(ctx context.Context, ag *vocabulary.Agent, threadID string) (context.Context, error) {
	ds.spend.expireCap()
	hold, err := ds.spendHold(ctx, ag, threadID)
	if err != nil {
		return ctx, err
	}
	if err := hold.refusal(); err != nil {
		return ctx, err
	}
	return withSpendAdmitted(ctx, ag), nil
}

// holdDelivery is the dispatcher's check before it claims one delivery of a
// trigger. Held means the walk stops where it stands: nothing is claimed, so
// the cursor or fire state does not move, and the next pass asks again. An
// agent trigger is held at the person's caps and at the allowance
// (spendHold); a function trigger at the allowance when its function runs on
// the operator's key (functionAllowanceHold). A function that runs an agent,
// or calls an operator-paid function, meets the refusal inside its body.
func (ds *dataset) holdDelivery(ctx context.Context, tr *trigger) (context.Context, bool, error) {
	var hold spendHold
	var err error
	switch {
	case tr.Agent != nil:
		hold, err = ds.spendHold(ctx, tr.Agent, "")
	case tr.Callable != nil:
		hold, err = ds.functionAllowanceHold(ctx, tr.Callable)
	default:
		return ctx, false, nil
	}
	if err != nil {
		return ctx, false, err
	}
	ds.noteHold(tr, hold.text)
	if hold.text != "" {
		return ctx, true, nil
	}
	if tr.Agent != nil {
		return withSpendAdmitted(ctx, tr.Agent), false, nil
	}
	return ctx, false, nil
}

// noteHold records whether tr is held, text saying why or "" when it is not,
// and logs the change either way.
func (ds *dataset) noteHold(tr *trigger, text string) {
	s := &ds.spend
	s.mu.Lock()
	was := s.held[tr.ID]
	if text != "" {
		if s.held == nil {
			s.held = map[string]bool{}
		}
		s.held[tr.ID] = true
	} else {
		delete(s.held, tr.ID)
	}
	s.mu.Unlock()
	agent := tr.Agent != nil
	switch {
	case text != "" && !was && agent:
		ds.svc.log.Warn("substrate: agent trigger held at a spend cap, its deliveries wait",
			"trigger", logSafeID(tr.ID), "callable", tr.CallableID, "held", text)
	case text != "" && !was:
		ds.svc.log.Warn("substrate: function trigger held at the allowance, its deliveries wait",
			"trigger", logSafeID(tr.ID), "callable", tr.CallableID, "held", text)
	case text == "" && was && agent:
		ds.svc.log.Info("substrate: agent trigger under its spend cap again, its deliveries resume",
			"trigger", logSafeID(tr.ID), "callable", tr.CallableID)
	case text == "" && was:
		ds.svc.log.Info("substrate: function trigger within the allowance again, its deliveries resume",
			"trigger", logSafeID(tr.ID), "callable", tr.CallableID)
	}
}

// refuseAtAllowance checks a hand's wake or retry of a function trigger: one
// whose function runs on the operator's key is refused with the allowance's
// words while the day's spend leaves less than its price, before anything
// runs, rather than answered with nothing ran or re-parked one attempt older.
func (ds *dataset) refuseAtAllowance(ctx context.Context, tr *trigger) error {
	if tr.Callable == nil {
		return nil
	}
	hold, err := ds.functionAllowanceHold(ctx, tr.Callable)
	if err != nil {
		return err
	}
	return hold.refusal()
}

// spendAdmittedKey marks a context whose root run of one agent was already
// checked against the caps, by the dispatcher's walk or a hand's entry: the
// loop entry does not check it twice, because a refusal there comes after
// the delivery was claimed and would park it.
type spendAdmittedKey struct{}

func withSpendAdmitted(ctx context.Context, ag *vocabulary.Agent) context.Context {
	return context.WithValue(ctx, spendAdmittedKey{}, ag.Identity())
}

func spendAdmitted(ctx context.Context, ag *vocabulary.Agent) bool {
	id, _ := ctx.Value(spendAdmittedKey{}).(string)
	return id == ag.Identity()
}
