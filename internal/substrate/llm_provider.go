package substrate

import "time"

// LLMProviderOAuthStart is the answer of POST /api/v1/llm/providers/{id}/oauth/start.
type LLMProviderOAuthStart struct {
	AuthorizeURL string `json:"authorizeURL"`
}

// LLMProviderDisconnect is the answer of POST /api/v1/llm/providers/{id}/disconnect.
type LLMProviderDisconnect struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	RemoteRevoked bool   `json:"remoteRevoked"`
	Warning       string `json:"warning,omitempty"`
}

// LLMProviderDiscoveredModel is one model returned by a provider account's
// /models endpoint.
type LLMProviderDiscoveredModel struct {
	ID            string `json:"id"`
	DisplayName   string `json:"displayName,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	RecordID      string `json:"recordId,omitempty"`
}

// LLMProviderDiscoverModels is the answer of
// POST /api/v1/llm/providers/{id}/models/discover.
type LLMProviderDiscoverModels struct {
	ID           string                       `json:"id"`
	DiscoveredAt time.Time                    `json:"discoveredAt"`
	Models       []LLMProviderDiscoveredModel `json:"models"`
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
	UsedCreditCents    int64                        `json:"usedCreditCents,omitempty"`
	CreditCeilingCents *int64                       `json:"creditCeilingCents,omitempty"`
	CreditWindowDays   int                          `json:"creditWindowDays,omitempty"`
	Warnings           []string                     `json:"warnings,omitempty"`
	Models             []LLMProviderDiscoveredModel `json:"models,omitempty"`
	Error              string                       `json:"error,omitempty"`
}
