package engine

// The allowance ledger and its gate (decision 0235). Every call the operator
// pays for (completions, embeddings, functions, speech and voice) RESERVES a
// ceiling in operator_spend_reservations, in one transaction that sums the
// repository's reservations for the UTC calendar day under an advisory lock,
// and is refused when the sum would pass the allowance: the repository's own
// entry under the defaults file's budget.repositories, else its
// budget.centsPerDay (operatorallowance.go). The same insert locks and adds
// to the global UTC day's totals, so budget.global can still refuse the call
// and roll back both charges before it leaves. The call then SETTLES to its
// reported cost, failed or not. A call that reported no usage, or only part
// of it, keeps its ceiling unless it reported nothing and failed in a way the
// endpoint cannot have billed (egress.ErrUnprocessed), and a reservation
// still open an hour after it opened (a crash, a lost settle) is settled at
// its ceiling. A vendor may exceed the estimate. The ceiling covers one
// billable attempt, so an operator-paid client never retries an attempt that
// may have been billed (llm.Config.RetryOnlyUnbilled).
//
// The gate sits beneath every caller because it wraps the clients
// themselves: operatorLLMClient is the llm.Client every agent loop on an
// operator-served row calls, so its turns, its retries, its compaction and
// its thread title all reserve; embedProvider.Embed reserves for the drain,
// the semantic query and the endpoint check alike. A scoped app token's chat
// and search reach the same clients. Before a run opens, allowanceHold says
// whether the day is already used up, so a trigger is HELD as decision 0149
// holds one at the person's own cap and a direct call is refused before a
// thread opens.
//
// The person's own spend cap (spend.go) is a separate thing and reads the
// threads' costUSD; this ledger reads nothing the person can write.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	// operatorReservationExpiry is how long a reservation stays open before it
	// is settled at its ceiling.
	operatorReservationExpiry = time.Hour
	// operatorLedgerKeep is how long a row stays in the ledger: the day it
	// was opened in, and a day past it for the operator to read.
	operatorLedgerKeep = 48 * time.Hour
	// operatorSettleTimeout bounds a settle's own write, which runs on a
	// context the call's cancellation does not reach.
	operatorSettleTimeout = 10 * time.Second
	// allowanceEpsilon absorbs a float sum's last bits.
	allowanceEpsilon = 1e-9
)

// allowanceDay is the UTC calendar day now falls in, and when it ends.
func allowanceDay(now time.Time) (start, end time.Time) {
	start = now.UTC().Truncate(24 * time.Hour)
	return start, start.Add(24 * time.Hour)
}

type operatorUsage struct {
	cents  float64
	tokens int64
}

// operatorReservation is one open reservation.
type operatorReservation struct {
	id      int64
	ceiling operatorUsage
	release func()
}

// A spendHold keeps the human explanation beside its classification until
// dispatch decides whether to wait or return the refusal to a caller.
type spendHold struct {
	text  string
	limit substrate.AllowanceLimit
}

func (h spendHold) refusal() error {
	switch h.limit.LimitKind {
	case "":
		return nil
	case substrate.LimitAgentCap, substrate.LimitRepositoryCap, substrate.LimitCapUnreadable:
		return &substrate.SpendCapError{AllowanceLimit: h.limit, Message: h.text}
	}
	return &substrate.AllowanceError{AllowanceLimit: h.limit, Message: h.text}
}

// outlasts reports whether h holds a run for longer than other does. A hold
// that names no time ends only when somebody ends it.
func (h spendHold) outlasts(other spendHold) bool {
	switch {
	case h.text == "":
		return false
	case other.text == "":
		return true
	case other.limit.RetryAt == "":
		return false
	}
	return h.limit.RetryAt == "" || h.limit.RetryAt > other.limit.RetryAt
}

func dailyHold(kind, text string, reset time.Time) spendHold {
	return spendHold{text: text, limit: substrate.AllowanceLimit{
		LimitKind: kind, RetryAt: reset.UTC().Format(time.RFC3339),
	}}
}

const allowancePrefix = "today's allowance from "

// Pending calls count at their ceiling. Settlement may free room sooner.
func (ds *dataset) repositoryHold(used, limit float64, resets time.Time) spendHold {
	if limit == 0 {
		return ds.pausedHold()
	}
	state := "is used up"
	if left := int64(math.Floor(limit - used + allowanceEpsilon)); left > 0 {
		state = fmt.Sprintf("has %d of %d cents left, not enough for the next call", left, int64(limit))
	}
	text := fmt.Sprintf(allowancePrefix+"%s %s; it resets at %s UTC; add your own key to keep going",
		ds.siteName(), state, resets.UTC().Format("15:04"))
	return dailyHold(substrate.LimitRepositorySpend, text, resets)
}

// reserveOperator reserves ceiling cents for one operator-paid call of slot,
// or refuses with ErrAllowance. Reservations of one repository serialize on
// an advisory lock, so two calls cannot both find room for one.
func (ds *dataset) reserveOperator(ctx context.Context, slot string, ceiling float64) (*operatorReservation, error) {
	return ds.reserveUsage(ctx, slot, operatorUsage{cents: ceiling})
}

func (ds *dataset) reserveUsage(ctx context.Context, slot string, ceiling operatorUsage) (*operatorReservation, error) {
	if ds.svc.readOnly {
		return nil, ErrDirectoryReadOnly
	}
	if err := ds.svc.lease.err(); err != nil {
		return nil, err
	}
	if ceiling.cents < 0 || math.IsNaN(ceiling.cents) || math.IsInf(ceiling.cents, 0) || ceiling.tokens < 0 {
		return nil, fmt.Errorf("%w: invalid operator usage estimate", substrate.ErrAllowance)
	}
	cents, err := ds.allowanceCents(ctx)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: reserve operator spend: %w", err)
	}
	limit := float64(cents)
	tx, err := ds.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("substrate/engine: reserve operator spend: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(`+advisoryKeySQL+`)`, ds.scope.lockKey("operatorspend")); err != nil {
		return nil, fmt.Errorf("substrate/engine: reserve operator spend: %w", err)
	}
	now := ds.svc.operatorNow().UTC().Truncate(time.Microsecond)
	dayStart, dayEnd := allowanceDay(now)
	if err := expireOperatorReservations(ctx, tx, now); err != nil {
		return nil, err
	}
	used, err := operatorSpendSince(ctx, tx, dayStart)
	if err != nil {
		return nil, err
	}
	if used+ceiling.cents > limit+allowanceEpsilon {
		return nil, ds.repositoryHold(used, limit, dayEnd).refusal()
	}
	r := &operatorReservation{ceiling: ceiling}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO operator_spend_reservations (slot, opened_at, ceiling_cents, tokens)
		VALUES ($1, $2, $3::float8, $4) RETURNING id`, slot, now, ceiling.cents, ceiling.tokens).Scan(&r.id); err != nil {
		return nil, fmt.Errorf("substrate/engine: reserve operator spend: %w", err)
	}
	if g := ds.svc.operatorDefaults.Budget.Global; g != nil {
		// The insert already counted this request and locked the day's row.
		hold, err := ds.globalAllowanceHold(ctx, tx, dayStart, nil)
		if err != nil {
			return nil, err
		}
		if hold.text != "" {
			return nil, hold.refusal()
		}
		if ds.svc.operatorActive.Add(1) > g.MaxConcurrent {
			ds.svc.operatorActive.Add(-1)
			return nil, ds.busyHold().refusal()
		}
		r.release = sync.OnceFunc(func() { ds.svc.operatorActive.Add(-1) })
	}
	if err := tx.Commit(); err != nil {
		if r.release != nil {
			r.release()
		}
		return nil, fmt.Errorf("substrate/engine: reserve operator spend: %w", err)
	}
	return r, nil
}

// expireOperatorReservations settles every reservation open past
// operatorReservationExpiry at its ceiling, and drops rows older than
// operatorLedgerKeep.
func expireOperatorReservations(ctx context.Context, q dbx, now time.Time) error {
	if _, err := q.ExecContext(ctx, `
		UPDATE operator_spend_reservations SET settled_cents = ceiling_cents, settled_at = $1
		 WHERE settled_at IS NULL AND opened_at <= $2`, now, now.Add(-operatorReservationExpiry)); err != nil {
		return fmt.Errorf("substrate/engine: expire operator reservations: %w", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM operator_spend_reservations WHERE opened_at < $1`, now.Add(-operatorLedgerKeep)); err != nil {
		return fmt.Errorf("substrate/engine: prune operator reservations: %w", err)
	}
	return nil
}

// operatorSpendSince sums the reservations opened at or after since: each at
// its settled cost, or at its ceiling while it is open.
func operatorSpendSince(ctx context.Context, q dbx, since time.Time) (float64, error) {
	var used float64
	if err := q.QueryRowContext(ctx, `
		SELECT coalesce(sum(coalesce(settled_cents, ceiling_cents)), 0)::float8
		  FROM operator_spend_reservations WHERE opened_at >= $1`, since).Scan(&used); err != nil {
		return 0, fmt.Errorf("substrate/engine: read operator spend: %w", err)
	}
	return used, nil
}

// settleOperator records a reservation's cost. A reservation already settled
// (it expired first) keeps what it holds, so a late settle never lowers a
// ceiling the expiry charged. It runs on a context the call's own
// cancellation does not reach: a stopped turn still settles.
func (ds *dataset) settleOperator(ctx context.Context, r *operatorReservation, cents float64) {
	ds.settleUsage(ctx, r, operatorUsage{cents: cents})
}

func (ds *dataset) settleUsage(ctx context.Context, r *operatorReservation, usage operatorUsage) {
	if r == nil {
		return
	}
	if r.release != nil {
		defer r.release()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), operatorSettleTimeout)
	defer cancel()
	if usage.cents < 0 || math.IsNaN(usage.cents) || math.IsInf(usage.cents, 0) {
		usage.cents = r.ceiling.cents
	}
	if usage.tokens < 0 {
		usage.tokens = r.ceiling.tokens
	}
	if _, err := ds.db.ExecContext(ctx, `
		UPDATE operator_spend_reservations SET settled_cents = $2::float8, settled_at = $3, tokens = $4
		 WHERE id = $1 AND settled_at IS NULL`, r.id, usage.cents, ds.svc.operatorNow().UTC(), usage.tokens); err != nil {
		// The row stays open and the expiry settles it at its ceiling.
		ds.svc.log.Warn("substrate: an operator-paid call's settle was not written; its ceiling stands",
			"repository", ds.info.ID, "reservation", r.id, "error", err)
	}
}

// settleCall settles r after the call it reserved for. A call counts as
// one request even if unbilled. It settles to the reported cents and
// tokens when whole, even on a reply with no choices or a vector of the
// wrong width. It settles to nothing when it
// reported nothing and failed in a way the endpoint cannot have billed
// (egress.ErrUnprocessed: no request left, or every one was refused with a
// redirect or a 4xx). Otherwise it keeps at least its ceiling for both
// tokens and cents. A dropped answer, a timeout, a
// 5xx, a reply that does not decode and a success with no usage or part of
// it all keep the ceiling: the endpoint may have done the work.
func (ds *dataset) settleCall(ctx context.Context, r *operatorReservation, callErr error, usage operatorUsage, whole bool) {
	unbilled := usage == (operatorUsage{}) && errors.Is(callErr, egress.ErrUnprocessed)
	if !whole && !unbilled {
		usage.cents = max(usage.cents, r.ceiling.cents)
		usage.tokens = max(usage.tokens, r.ceiling.tokens)
	}
	ds.settleUsage(ctx, r, usage)
}

// operatorSpendToday is the day's spend in cents, split by slot.
func (ds *dataset) operatorSpendToday(ctx context.Context) (used float64, bySlot map[string]float64, resets time.Time, err error) {
	start, end := allowanceDay(ds.svc.operatorNow())
	rows, err := ds.db.QueryContext(ctx, `
		SELECT slot, coalesce(sum(coalesce(settled_cents, ceiling_cents)), 0)::float8
		  FROM operator_spend_reservations WHERE opened_at >= $1 GROUP BY slot ORDER BY slot`, start)
	if err != nil {
		return 0, nil, end, fmt.Errorf("substrate/engine: read operator spend: %w", err)
	}
	defer func() { _ = rows.Close() }()
	bySlot = map[string]float64{}
	for rows.Next() {
		var slot string
		var cents float64
		if err := rows.Scan(&slot, &cents); err != nil {
			return 0, nil, end, err
		}
		bySlot[slot] = cents
		used += cents
	}
	return used, bySlot, end, rows.Err()
}

// --- the LLM gate -----------------------------------------------------------

// The reservation estimates a token per three bytes, a
// quarter more on top, and a fixed allowance for the wire's own framing.
const (
	promptBytesPerToken = 3
	promptMargin        = 1.25
	promptFraming       = 256
)

// operatorLLMClient is the client every call on an operator-served row goes
// through: it holds the request to the operator's model list and output
// ceiling, reserves before the call and settles after.
type operatorLLMClient struct {
	ds    *dataset
	entry *operatordefaults.LLM
	price map[string]modelPrice
	inner llm.Client
}

func newOperatorLLMClient(ds *dataset, pc *providerConfig, inner llm.Client) llm.Client {
	return &operatorLLMClient{ds: ds, entry: pc.operator, price: pc.pricing, inner: inner}
}

func (c *operatorLLMClient) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	if _, ok := c.entry.Model(req.Model); !ok {
		return nil, fmt.Errorf("%w: llm/provider row %q runs on %s's key, which does not serve model %q: name one of %s, or add your own key to the row to use any model",
			substrate.ErrValidation, c.entry.ID, c.ds.siteName(), req.Model, strings.Join(c.entry.ModelIDs(), ", "))
	}
	req.Params.MaxTokens = operatorMaxTokens(req.Params.MaxTokens, c.entry.MaxOutputTokens)
	ttl := ""
	if req.Cache != nil {
		ttl = req.Cache.TTL
	}
	price := c.price[req.Model].forTTL(ttl)
	r, err := c.ds.reserveUsage(ctx, substrate.SlotLLM, llmCeiling(req, price))
	if err != nil {
		return nil, err
	}
	res, err := c.inner.Complete(ctx, req, onDelta)
	var usage operatorUsage
	whole := false
	if res != nil && res.Usage != nil {
		u := res.Usage
		usage.cents = price.cost(u) * 100
		usage.tokens = int64(u.PromptTokens) + int64(u.CompletionTokens)
		whole = !u.Partial && u.PromptTokens >= 0 && u.CompletionTokens >= 0 && usage.tokens > 0
	}
	c.ds.settleCall(ctx, r, err, usage, whole)
	return res, err
}

// operatorMaxTokens is the completion ceiling an operator-paid request
// carries: the operator's where the request names none, and the operator's
// where it names more.
func operatorMaxTokens(asked, ceiling int) int {
	if asked <= 0 || asked > ceiling {
		return ceiling
	}
	return asked
}

// llmCeiling prices a request at its worst: the estimated prompt at the
// higher of the input and cache rates, and every completion token the
// request allows at the output rate.
func llmCeiling(req llm.Request, p modelPrice) operatorUsage {
	in := max(p.inPer1M, p.cacheWritePer1M, p.cacheReadPer1M)
	prompt := estimatePromptTokens(req)
	usd := (float64(prompt)*in + float64(req.Params.MaxTokens)*p.outPer1M) / 1e6
	return operatorUsage{cents: usd * 100, tokens: int64(prompt) + int64(req.Params.MaxTokens)}
}

// estimatePromptTokens includes tools and prior reasoning replayed on the wire.
func estimatePromptTokens(req llm.Request) int {
	n := len(req.System)
	images := 0
	for _, m := range req.Messages {
		images += len(m.Images)
		n += len(m.Content) + len(m.Context) + len(m.Reasoning) + len(m.ReasoningBlocks) + len(m.ToolName) + len(m.ToolCallID)
		for _, tc := range m.ToolCalls {
			n += len(tc.Name) + len(tc.Arguments) + len(tc.ID)
		}
	}
	for _, t := range req.Tools {
		n += len(t.Name) + len(t.Description)
		if raw, err := json.Marshal(t.Parameters); err == nil {
			n += len(raw)
		}
	}
	return int(math.Ceil(float64(n)/promptBytesPerToken*promptMargin)) + promptFraming + images*chatImageTokens
}

// --- the embeddings gate ------------------------------------------------------

// embedCeiling prices an embeddings request at its worst, on the same
// generous estimate a prompt takes.
func embedCeiling(texts []string, per1M float64) operatorUsage {
	n := 0
	for _, t := range texts {
		n += len(t)
	}
	tokens := math.Ceil(float64(n)/promptBytesPerToken*promptMargin) + float64(8*len(texts))
	return operatorUsage{cents: tokens * per1M / 1e6 * 100, tokens: int64(tokens)}
}

// operatorEmbed is one embeddings request on the operator's entry: reserved,
// made, settled to the tokens the endpoint reported, which EmbedUsage returns
// beside an answer it then refused. A count of zero is no report.
func (p *embedProvider) operatorEmbed(ctx context.Context, texts []string) ([][]float32, error) {
	r, err := p.gate.reserveUsage(ctx, substrate.SlotEmbeddings, embedCeiling(texts, p.per1M))
	if err != nil {
		return nil, err
	}
	vecs, usage, err := p.request(ctx, texts)
	report := operatorUsage{cents: float64(usage.PromptTokens) * p.per1M / 1e6 * 100, tokens: int64(usage.PromptTokens)}
	p.gate.settleCall(ctx, r, err, report, usage.PromptTokens > 0)
	return vecs, err
}

// --- holding a run before it starts --------------------------------------------

// allowanceHold says why a root run of ag is held at the allowance, or an empty hold
// when it may run. threadID is the thread the run continues, "" for a new
// one, since an agent on runsOn keeps a continued thread on its own row. It
// holds where the row the run takes is operator-served and the day's
// spend leaves less than one completion at the most the agent's requests may
// write. A run admitted here can still meet a refusal at a later call whose
// prompt does not fit, which fails that run with the same words.
func (ds *dataset) allowanceHold(ctx context.Context, ag *vocabulary.Agent, threadID string) (spendHold, error) {
	if ds.svc.operatorDefaults == nil {
		return spendHold{}, nil
	}
	id, model, err := ds.agentRowAndModel(ctx, ag, threadID)
	if err != nil {
		return spendHold{}, err
	}
	entry, err := ds.operatorProviderRow(ctx, id)
	if err != nil || entry == nil {
		return spendHold{}, err
	}
	pc := operatorProviderConfig(entry)
	if model == "" {
		model = vocabulary.PreferredAgentModel(ag.Models, entry.ModelIDs())
	}
	params, err := mergeParams(entry.ID, entry.Defaults, ag.Params)
	if err != nil {
		// Dispatch refuses it with its own words.
		return spendHold{}, nil
	}
	output := operatorMaxTokens(params.MaxTokens, entry.MaxOutputTokens)
	return ds.callAllowanceHold(ctx, operatorUsage{
		cents:  float64(output) * pc.pricing[model].outPer1M / 1e6 * 100,
		tokens: int64(output) + promptFraming,
	})
}

func (ds *dataset) callAllowanceHold(ctx context.Context, floor operatorUsage) (spendHold, error) {
	used, _, resets, err := ds.operatorSpendToday(ctx)
	if err != nil {
		return spendHold{}, err
	}
	cents, err := ds.allowanceCents(ctx)
	if err != nil {
		return spendHold{}, err
	}
	limit := float64(cents)
	if used+floor.cents > limit+allowanceEpsilon {
		return ds.repositoryHold(used, limit, resets), nil
	}
	return ds.globalAllowanceHold(ctx, ds.db, resets.Add(-24*time.Hour), &floor)
}

// globalAllowanceHold checks a proposed call at preflight (pending), or the totals
// already including its reservation in the admitting transaction (nil).
// Only the refusal travels to the caller, never the shared totals or limits.
func (ds *dataset) globalAllowanceHold(ctx context.Context, q dbx, day time.Time, pending *operatorUsage) (spendHold, error) {
	g := ds.svc.operatorDefaults.Budget.Global
	if g == nil {
		return spendHold{}, nil
	}
	if g.MaxConcurrent == 0 || g.RequestsPerDay == 0 {
		return ds.pausedHold(), nil
	}
	if ds.svc.operatorActive.Load() >= g.MaxConcurrent {
		return ds.busyHold(), nil
	}
	var extra operatorUsage
	var requests int64
	if pending != nil {
		extra, requests = *pending, 1
	}
	// Ask only which limits the call crosses. With no reservations today,
	// preflight still has to check whether the first call fits.
	var spend, calls, tokens bool
	err := q.QueryRowContext(ctx, `
		SELECT cents + $2::float8::numeric > $3::bigint, requests > $4::bigint, tokens > $5::bigint
		  FROM operator_usage_days WHERE day = $1::date`,
		day.Format(time.DateOnly), extra.cents, g.CentsPerDay, g.RequestsPerDay-requests, g.TokensPerDay-extra.tokens).Scan(&spend, &calls, &tokens)
	if pending != nil && errors.Is(err, sql.ErrNoRows) {
		spend = extra.cents > float64(g.CentsPerDay)
		tokens = extra.tokens > g.TokensPerDay
	} else if err != nil {
		return spendHold{}, fmt.Errorf("substrate/engine: read global operator usage: %w", err)
	}
	var kind, what string
	switch {
	case spend && g.CentsPerDay == 0, tokens && g.TokensPerDay == 0:
		return ds.pausedHold(), nil
	case spend:
		kind, what = substrate.LimitSharedSpend, "spending"
	case calls:
		kind, what = substrate.LimitSharedRequests, "request"
	case tokens:
		kind, what = substrate.LimitSharedTokens, "token"
	default:
		return spendHold{}, nil
	}
	text := ds.siteName() + " cannot cover this call under the shared daily " + what + " limit. The limit resets at 00:00 UTC. You can add your own key to continue."
	return dailyHold(kind, text, day.Add(24*time.Hour)), nil
}

func (ds *dataset) pausedHold() spendHold {
	return spendHold{
		text:  ds.siteName() + " has paused coverage for this call. You can add your own key to continue.",
		limit: substrate.AllowanceLimit{LimitKind: substrate.LimitPaused},
	}
}

func (ds *dataset) busyHold() spendHold {
	return spendHold{
		text:  ds.siteName() + " is at the concurrent call limit. Try again shortly.",
		limit: substrate.AllowanceLimit{LimitKind: substrate.LimitConcurrent},
	}
}

// isAllowance reports whether err is the allowance refusing a call.
func isAllowance(err error) bool { return errors.Is(err, substrate.ErrAllowance) }
