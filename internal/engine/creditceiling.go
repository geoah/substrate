package engine

// THE CREDIT CEILING. A plan's monthly credits are ordinary credit on the
// vendor's side: once they are spent the same key charges what the
// organization bought, where it bought any. The vendor offers no balance to
// read, so the substrate counts what a row's calls cost at the row's prices
// and sends no further call once the count reaches the ceiling. It is an
// estimate, and one call may pass it; an organization with no purchased
// credit and no auto-reload is what cannot be charged at all.

import (
	"context"
	"fmt"
	"math"
	"sync"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
)

const defaultCreditWindowDays = 30

// creditSpendLedger holds what calls cost and no thread stores yet, per
// provider row, so runs under way count against each other.
type creditSpendLedger struct {
	mu      sync.Mutex
	pending map[string]float64
}

func (c *creditSpendLedger) add(providerID string, usd float64) {
	if usd == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[string]float64{}
	}
	if c.pending[providerID] += usd; c.pending[providerID] <= spendEpsilon {
		delete(c.pending, providerID)
	}
}

// settle drops what a thread's committed patch now stores.
func (c *creditSpendLedger) settle(providerID string, usd float64) { c.add(providerID, -usd) }

func (c *creditSpendLedger) get(providerID string) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pending[providerID]
}

// providerCreditCeiling reads a row's ceiling, nil for none, and its window.
func providerCreditCeiling(row *erow) (*int64, int) {
	window := defaultCreditWindowDays
	if w, ok := anyFloat(row.Props["creditWindowDays"]); ok && w >= 1 {
		window = int(w)
	}
	if providerBillingMode(row) != billingModePlanCredits {
		return nil, window
	}
	if c, ok := anyFloat(row.Props["creditCeilingCents"]); ok && c >= 0 {
		v := int64(c)
		return &v, window
	}
	return nil, window
}

// providerCreditUsedUSD is what the row's calls cost in the last windowDays:
// every thread written in the window with all it ever stored, whatever its
// depth, since a thread stores its own calls alone, and what no thread
// stores yet. A thread that spans the window's edge counts whole, and a
// thread running again keeps counting what it stored before.
func (ds *dataset) providerCreditUsedUSD(ctx context.Context, providerID string, windowDays int) (float64, error) {
	pending := ds.creditSpend.get(providerID)
	var settled float64
	err := ds.db.QueryRowContext(ctx, `
		SELECT coalesce(sum((props->>'planCreditCostUSD')::float8), 0)::float8
		  FROM records
		 WHERE kind = $1 AND props->>'provider' = $2
		   AND props->>'billingMode' = $3 AND updated_at >= $4::timestamptz`,
		typeThread, providerID, billingModePlanCredits,
		nowUTC().AddDate(0, 0, -windowDays),
	).Scan(&settled)
	if err != nil {
		return 0, fmt.Errorf("substrate/engine: read plan credit usage for provider %q: %w", providerID, err)
	}
	// Read before the rows: a settle between the two counts twice, never not
	// at all.
	return settled + pending, nil
}

// creditCeilingReached says why a call on the row is not sent, or "".
func (ds *dataset) creditCeilingReached(ctx context.Context, providerID string, ceiling *int64, windowDays int) (string, error) {
	if ceiling == nil {
		return "", nil
	}
	used, err := ds.providerCreditUsedUSD(ctx, providerID, windowDays)
	if err != nil || used*100 < float64(*ceiling)-spendEpsilon {
		return "", err
	}
	return fmt.Sprintf("plan credit ceiling reached for provider %q: spent %d of %d cents in the last %d days; no other provider is charged in its place (creditCeilingCents on the llm/provider record)",
		providerID, int64(math.Ceil(used*100-spendEpsilon)), *ceiling, windowDays), nil
}

func (ds *dataset) creditCeilingHold(ctx context.Context, row *erow) (string, error) {
	ceiling, windowDays := providerCreditCeiling(row)
	return ds.creditCeilingReached(ctx, row.ID, ceiling, windowDays)
}

func creditCeilingRefusal(text string) error {
	return &planRefusal{
		cause: substrate.CauseProviderBilling,
		err:   substrate.WithReason(fmt.Errorf("%w: %s", errSpendHeld, text), substrate.ReasonProviderBilling),
	}
}

// creditCeilingClient holds every call of a plan-credit row to its ceiling:
// a turn's, a summary's, a title's.
type creditCeilingClient struct {
	ds       *dataset
	provider *providerConfig
	inner    llm.Client
}

func (c *creditCeilingClient) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	price, priced := c.provider.pricing[req.Model]
	if c.provider.creditCeilingCents != nil && !priced {
		return nil, &planRefusal{
			cause: substrate.CauseProviderBilling,
			err: fmt.Errorf("%w: llm/provider row %q has a credit ceiling and no price for %q, so nothing could count what it spends: price the model, or take the ceiling off",
				substrate.ErrValidation, c.provider.id, req.Model),
		}
	}
	text, err := c.ds.creditCeilingReached(ctx, c.provider.id, c.provider.creditCeilingCents, c.provider.creditWindowDays)
	if err != nil {
		return nil, err
	}
	if text != "" {
		return nil, creditCeilingRefusal(text)
	}
	res, err := c.inner.Complete(ctx, req, onDelta)
	if res != nil && res.Usage != nil {
		var ttl string
		if req.Cache != nil {
			ttl = req.Cache.TTL
		}
		c.ds.creditSpend.add(c.provider.id, price.forTTL(ttl).cost(res.Usage))
	}
	return res, err
}
