package substrate

import "time"

// MCPPresetSecretHeader names one secret HTTP header expected by a curated
// MCP preset (stored sealed in llm/mcpserver.authSecretHeaders).
type MCPPresetSecretHeader struct {
	Name        string `json:"name" yaml:"name"`
	Label       string `json:"label" yaml:"label"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// MCPPresetPolicy holds the conservative default policy applied when creating
// an llm/mcpserver record from a preset.
type MCPPresetPolicy struct {
	Mode              string   `json:"mode" yaml:"mode"`
	TrustReadOnlyHint bool     `json:"trustReadOnlyHint" yaml:"trustReadOnlyHint"`
	AllowedTools      []string `json:"allowedTools,omitempty" yaml:"allowedTools,omitempty"`
	DeniedTools       []string `json:"deniedTools,omitempty" yaml:"deniedTools,omitempty"`
	TimeoutSeconds    int      `json:"timeoutSeconds" yaml:"timeoutSeconds"`
}

// MCPPreset describes one curated remote MCP integration surfaced by
// GET /api/v1/mcp/presets and the Providers UI.
type MCPPreset struct {
	ID            string                  `json:"id" yaml:"id"`
	Label         string                  `json:"label" yaml:"label"`
	Description   string                  `json:"description" yaml:"description"`
	DocsURL       string                  `json:"docsURL,omitempty" yaml:"docsURL,omitempty"`
	Transport     string                  `json:"transport" yaml:"transport"`
	DefaultURL    string                  `json:"defaultURL,omitempty" yaml:"defaultURL,omitempty"`
	ToolPrefix    string                  `json:"toolPrefix,omitempty" yaml:"toolPrefix,omitempty"`
	AuthType      string                  `json:"authType" yaml:"authType"`
	AuthScopes    []string                `json:"authScopes,omitempty" yaml:"authScopes,omitempty"`
	SecretHeaders []MCPPresetSecretHeader `json:"secretHeaders,omitempty" yaml:"secretHeaders,omitempty"`
	DefaultPolicy MCPPresetPolicy         `json:"defaultPolicy" yaml:"defaultPolicy"`
}

// MCPOAuthStart is the answer of POST /api/v1/mcp/servers/{id}/oauth/start.
type MCPOAuthStart struct {
	AuthorizeURL string `json:"authorizeURL"`
}

// MCPServerInfo mirrors llm/mcpserver.serverInfo reported during discovery.
type MCPServerInfo struct {
	Name            string `json:"name,omitempty"`
	Version         string `json:"version,omitempty"`
	ProtocolVersion string `json:"protocolVersion,omitempty"`
}

// MCPDiscoveredTool is one sanitized tool discovered from a remote MCP server.
type MCPDiscoveredTool struct {
	Name            string         `json:"name"`
	Title           string         `json:"title,omitempty"`
	Description     string         `json:"description,omitempty"`
	InputSchema     map[string]any `json:"inputSchema,omitempty"`
	ReadOnlyHint    bool           `json:"readOnlyHint,omitempty"`
	DestructiveHint bool           `json:"destructiveHint,omitempty"`
	IdempotentHint  bool           `json:"idempotentHint,omitempty"`
	OpenWorldHint   bool           `json:"openWorldHint,omitempty"`
	// Line is the line its server declares, with its placeholders.
	Line *ToolLine `json:"line,omitempty"`
}

// MCPServerRefresh is the answer of POST /api/v1/mcp/servers/{id}/refresh.
type MCPServerRefresh struct {
	ID           string              `json:"id"`
	Status       string              `json:"status"`
	DiscoveredAt *time.Time          `json:"discoveredAt,omitempty"`
	ServerInfo   *MCPServerInfo      `json:"serverInfo,omitempty"`
	ToolCount    int                 `json:"toolCount"`
	LastError    string              `json:"lastError,omitempty"`
	Tools        []MCPDiscoveredTool `json:"tools,omitempty"`
}
