package substrate

import "time"

// LLMProviderDiscoveredModel is one model a provider row's key can call.
type LLMProviderDiscoveredModel struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
	RecordID    string `json:"recordId,omitempty"`
}

// LLMProviderVerifyInput is the optional body of
// POST /api/v1/llm/providers/{id}/verify.
type LLMProviderVerifyInput struct {
	SyncModels bool `json:"syncModels,omitempty"`
}

// LLMProviderVerify is the answer of POST /api/v1/llm/providers/{id}/verify.
type LLMProviderVerify struct {
	ID                 string                       `json:"id"`
	OK                 bool                         `json:"ok"`
	BillingMode        string                       `json:"billingMode"`
	Status             string                       `json:"status"`
	VerifiedAt         *time.Time                   `json:"verifiedAt,omitempty"`
	UsedCreditCents    int64                        `json:"usedCreditCents"`
	CreditCeilingCents *int64                       `json:"creditCeilingCents,omitempty"`
	CreditWindowDays   int                          `json:"creditWindowDays,omitempty"`
	Warnings           []string                     `json:"warnings,omitempty"`
	Models             []LLMProviderDiscoveredModel `json:"models,omitempty"`
	Error              string                       `json:"error,omitempty"`
}
