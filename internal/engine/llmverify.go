package engine

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/providersecret"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// VerifyLLMProvider asks Anthropic which models a plan-credit row's key can
// call, which spends nothing, and records on the row what it answered. The
// vendor says neither whether the credits are the plan's nor how much is
// left, so the answer warns of both.
func (ds *dataset) VerifyLLMProvider(ctx context.Context, actor substrate.Actor, id string, in substrate.LLMProviderVerifyInput) (substrate.LLMProviderVerify, error) {
	none := substrate.LLMProviderVerify{}
	if _, scoped := substrate.ScopesFrom(ctx); scoped {
		return none, fmt.Errorf("%w: an app's token cannot verify a provider", substrate.ErrForbidden)
	}
	ty, err := ds.resolveType(typeProvider)
	if err != nil {
		return none, err
	}
	if err := ds.requestMayWrite(ctx, actor, ty); err != nil {
		return none, err
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeProvider, ID: id})
	if err != nil {
		return none, err
	}
	if row == nil || row.DeletedAt != nil || row.Kind != typeProvider {
		return none, fmt.Errorf("%w: llm/provider %s", substrate.ErrNotFound, id)
	}
	if providerBillingMode(row) != billingModePlanCredits {
		return none, fmt.Errorf("%w: llm/provider row %q does not bill as %s, the only rows this checks", substrate.ErrValidation, id, billingModePlanCredits)
	}
	ceiling, windowDays := providerCreditCeiling(row)
	used, err := ds.providerCreditUsedUSD(ctx, id, windowDays)
	if err != nil {
		return none, err
	}
	now := nowUTC()
	out := substrate.LLMProviderVerify{
		ID: id, BillingMode: billingModePlanCredits, Status: "ready", VerifiedAt: &now,
		UsedCreditCents:    int64(math.Ceil(used*100 - spendEpsilon)),
		CreditCeilingCents: ceiling, CreditWindowDays: windowDays,
	}
	if ceiling == nil {
		out.Warnings = append(out.Warnings, "This row has no ceiling. Once the plan's credits are spent, Anthropic charges credit the organization bought.")
	} else {
		out.Warnings = append(out.Warnings, "The ceiling is an estimate. Turn auto-reload off in the Anthropic Console to be sure that only the plan's credits are used.")
	}

	if ceiling != nil && out.UsedCreditCents >= *ceiling {
		out.Warnings = append(out.Warnings, "The ceiling is reached, so agents on this row have stopped. They go on once calls leave the window or creditCeilingCents on the llm/provider record is raised.")
	}

	var models []llm.DiscoveredModel
	provider, err := ds.resolveProvider(ctx, id)
	if err == nil {
		models, err = llm.VerifyAnthropicKey(ctx, provider.cfg)
		// The answer is about the key a call would carry, so the row's card
		// says it needs attention, or no longer does, as after a call.
		ds.svc.keyRefusals.observe(provider.key, err, ds.svc.operatorNow())
	}
	note := fmt.Sprintf("Verified: the key can call %d models", len(models))
	if len(models) == 1 {
		note = "Verified: the key can call 1 model"
	}
	if err != nil {
		out.Status, out.Error = "error", err.Error()
		if status := providersecret.KeyRefusal(err); status != 0 {
			out.Error = keyRefusedText("Anthropic", status)
		}
		note = "Verification failed: " + out.Error
	}
	out.OK = err == nil
	for _, m := range models {
		found := substrate.LLMProviderDiscoveredModel{ID: m.ID, DisplayName: m.DisplayName}
		if in.SyncModels {
			found.RecordID = ds.upsertDiscoveredModel(ctx, id, m)
		}
		out.Models = append(out.Models, found)
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		_, err := t.patch(eref{Kind: typeProvider, ID: id}, substrate.PatchInput{Properties: map[string]any{
			"verifiedAt": now.Format(time.RFC3339Nano), "verificationNote": note,
		}})
		return err
	}); err != nil {
		return none, err
	}
	return out, nil
}

// upsertDiscoveredModel answers the llm/model record of a model the row's key
// can call, writing one where the row has none. A model the binary ships a
// price for takes that price; any other has to be priced before a ceiling
// lets it run.
func (ds *dataset) upsertDiscoveredModel(ctx context.Context, providerID string, m llm.DiscoveredModel) string {
	recID := providerID + ":" + sanitizeModelSlug(m.ID)
	providerRef := map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(typeProvider, providerID)}
	// Do not overwrite owner-edited records or duplicate an existing (provider, model) pair.
	if existing, err := modelPairHolder(ctx, ds.db, "", map[string]any{
		"provider": providerRef,
		"model":    m.ID,
	}); err == nil && existing != "" {
		return existing
	}
	if row, err := ds.loadRowDB(ctx, eref{Kind: typeModel, ID: recID}); err == nil && row != nil {
		return recID
	}
	props := map[string]any{
		"provider": providerRef,
		"model":    m.ID,
	}
	if m.DisplayName != "" {
		props["label"] = m.DisplayName
	}
	if m.ContextWindow > 0 {
		props["contextWindow"] = m.ContextWindow
	}
	for _, shipped := range ds.svc.shippedRecords {
		if shipped.Kind != typeModel {
			continue
		}
		if sm, _ := shipped.Properties["model"].(string); sm == m.ID {
			if props["label"] == nil {
				if lbl, _ := shipped.Properties["label"].(string); lbl != "" {
					props["label"] = lbl
				}
			}
			if props["contextWindow"] == nil && shipped.Properties["contextWindow"] != nil {
				props["contextWindow"] = shipped.Properties["contextWindow"]
			}
			if shipped.Properties["pricing"] != nil {
				props["pricing"] = shipped.Properties["pricing"]
			}
			break
		}
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		_, err := t.put(substrate.PutInput{Kind: typeModel, ID: recID, Properties: props})
		return err
	}); err != nil {
		ds.svc.log.Warn("substrate: could not create discovered llm/model", "provider", providerID, "model", m.ID, "error", err)
		return ""
	}
	return recID
}

func sanitizeModelSlug(model string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(model) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "model"
	}
	return out
}
