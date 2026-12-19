package engine

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
)

const defaultCreditWindowDays = 30

// creditSpendLedger tracks in-flight plan-credit spend per provider row so
// concurrent turns, compaction, titles, and subagents cannot overshoot a
// configured creditCeilingCents before threads settle.
type creditSpendLedger struct {
	mu      sync.Mutex
	pending map[string]float64 // providerID -> unsettled USD
}

func (c *creditSpendLedger) add(providerID string, usd float64) {
	if providerID == "" || usd <= 0 {
		return
	}
	c.mu.Lock()
	if c.pending == nil {
		c.pending = map[string]float64{}
	}
	c.pending[providerID] += usd
	c.mu.Unlock()
}

func (c *creditSpendLedger) sub(providerID string, usd float64) {
	if providerID == "" || usd <= 0 {
		return
	}
	c.mu.Lock()
	if c.pending != nil {
		next := c.pending[providerID] - usd
		if next <= spendEpsilon {
			delete(c.pending, providerID)
		} else {
			c.pending[providerID] = next
		}
	}
	c.mu.Unlock()
}

func (c *creditSpendLedger) get(providerID string) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		return 0
	}
	return c.pending[providerID]
}

// providerCreditCeiling reads creditCeilingCents and creditWindowDays from a
// live llm/provider row. A nil ceiling means no local ceiling is configured.
func providerCreditCeiling(row *erow) (*int64, int) {
	if row == nil {
		return nil, defaultCreditWindowDays
	}
	window := defaultCreditWindowDays
	if w, ok := anyFloat(row.Props["creditWindowDays"]); ok && w >= 1 {
		window = int(w)
	}
	if row.Props["creditCeilingCents"] == nil {
		return nil, window
	}
	if c, ok := anyFloat(row.Props["creditCeilingCents"]); ok && c >= 0 {
		v := int64(c)
		return &v, window
	}
	return nil, window
}

// providerCreditUsedUSD sums settled root-thread planCreditCostUSD stamped with
// provider id over the rolling windowDays window, plus any in-flight charges
// recorded in memory.
func (ds *dataset) providerCreditUsedUSD(ctx context.Context, providerID string, windowDays int) (float64, error) {
	if windowDays <= 0 {
		windowDays = defaultCreditWindowDays
	}
	since := nowUTC().Add(-time.Duration(windowDays) * 24 * time.Hour)
	var settled float64
	err := ds.db.QueryRowContext(ctx, `
		SELECT coalesce(sum(coalesce((props->>'planCreditCostUSD')::float8, 0)), 0)::float8
		  FROM records
		 WHERE kind = $1
		   AND coalesce(props->>'agentDepth', '0') = '0'
		   AND props->>'provider' = $2
		   AND updated_at >= $3::timestamptz - interval '1 minute'
		   AND (props->>'finishedAt')::timestamptz >= $3::timestamptz`,
		typeThread, providerID, since,
	).Scan(&settled)
	if err != nil {
		return 0, fmt.Errorf("substrate/engine: read plan credit usage for provider %q: %w", providerID, err)
	}
	return settled + ds.creditSpend.get(providerID), nil
}

// creditCeilingHold checks whether a provider row's configured rolling
// creditCeilingCents has been reached. Returns "" when admitted.
func (ds *dataset) creditCeilingHold(ctx context.Context, row *erow) (string, error) {
	ceiling, windowDays := providerCreditCeiling(row)
	if ceiling == nil {
		return "", nil
	}
	usedUSD, err := ds.providerCreditUsedUSD(ctx, row.ID, windowDays)
	if err != nil {
		return "", err
	}
	usedCents := int64(math.Ceil(usedUSD*100 - spendEpsilon))
	if *ceiling == 0 || usedUSD*100 >= float64(*ceiling)-spendEpsilon {
		return fmt.Sprintf("plan credit ceiling reached for provider %q: spent %d of %d cents in the last %d days; no fallback provider will be used",
			row.ID, usedCents, *ceiling, windowDays), nil
	}
	return "", nil
}

func creditCeilingRefusal(msg string) error {
	return substrate.WithReason(fmt.Errorf("%w: %s", errSpendHeld, msg), substrate.ReasonProviderBilling)
}

// creditCeilingClient enforces creditCeilingCents before every model call
// (root turns, subagents, compaction, and thread titles) and fails with
// llm.FailureBilling / ReasonProviderBilling without touching any fallback.
type creditCeilingClient struct {
	ds         *dataset
	providerID string
	ceiling    int64
	windowDays int
	pricing    map[string]modelPrice
	inner      llm.Client
}

func (c *creditCeilingClient) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	usedUSD, err := c.ds.providerCreditUsedUSD(ctx, c.providerID, c.windowDays)
	if err != nil {
		return nil, err
	}
	usedCents := int64(math.Ceil(usedUSD*100 - spendEpsilon))
	if c.ceiling == 0 || usedUSD*100 >= float64(c.ceiling)-spendEpsilon {
		msg := fmt.Sprintf("plan credit ceiling reached for provider %q: spent %d of %d cents in the last %d days; stopping without fallback",
			c.providerID, usedCents, c.ceiling, c.windowDays)
		return nil, &substrate.AgentFailure{
			Cause: substrate.CauseProviderBilling,
			Err:   creditCeilingRefusal(msg),
		}
	}
	res, err := c.inner.Complete(ctx, req, onDelta)
	if res != nil && res.Usage != nil {
		var ttl string
		if req.Cache != nil {
			ttl = req.Cache.TTL
		}
		cost := c.pricing[req.Model].forTTL(ttl).cost(res.Usage)
		c.ds.creditSpend.add(c.providerID, cost)
	}
	return res, err
}
