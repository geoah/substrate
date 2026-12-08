package catalog

import (
	_ "embed"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/geoah/substrate/internal/substrate"
)

//go:embed mcp_presets.yaml
var mcpPresetsYAML []byte

type mcpPresetsFile struct {
	Presets []substrate.MCPPreset `yaml:"presets"`
}

var loadedMCPPresets = mustParseMCPPresets()

func mustParseMCPPresets() []substrate.MCPPreset {
	var file mcpPresetsFile
	if err := yaml.Unmarshal(mcpPresetsYAML, &file); err != nil {
		panic(fmt.Sprintf("catalog: parse mcp_presets.yaml: %v", err))
	}
	seen := make(map[string]bool, len(file.Presets))
	for i := range file.Presets {
		p := &file.Presets[i]
		if p.ID == "" {
			panic("catalog: mcp preset missing id")
		}
		if seen[p.ID] {
			panic(fmt.Sprintf("catalog: duplicate mcp preset %q", p.ID))
		}
		seen[p.ID] = true
		if p.Transport == "" {
			p.Transport = "streamablehttp"
		}
		if p.DefaultPolicy.Mode == "" {
			p.DefaultPolicy.Mode = "readonly"
		}
		if p.DefaultPolicy.TimeoutSeconds <= 0 {
			p.DefaultPolicy.TimeoutSeconds = 20
		}
	}
	return file.Presets
}

// MCPPresets returns a defensive copy of all curated MCP server presets.
func MCPPresets() []substrate.MCPPreset {
	out := make([]substrate.MCPPreset, len(loadedMCPPresets))
	for i, p := range loadedMCPPresets {
		out[i] = cloneMCPPreset(p)
	}
	return out
}

// FindMCPPreset returns the curated preset with the given id, if present.
func FindMCPPreset(id string) (substrate.MCPPreset, bool) {
	for _, p := range loadedMCPPresets {
		if p.ID == id {
			return cloneMCPPreset(p), true
		}
	}
	return substrate.MCPPreset{}, false
}

func cloneMCPPreset(p substrate.MCPPreset) substrate.MCPPreset {
	p.AuthScopes = slices.Clone(p.AuthScopes)
	p.SecretHeaders = slices.Clone(p.SecretHeaders)
	p.DefaultPolicy.AllowedTools = slices.Clone(p.DefaultPolicy.AllowedTools)
	p.DefaultPolicy.DeniedTools = slices.Clone(p.DefaultPolicy.DeniedTools)
	return p
}
