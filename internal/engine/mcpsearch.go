package engine

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	mcpSearchBuiltin = "search_mcp_tools"
	mcpSearchPage    = 8
)

// Only an overflowing catalog needs a search card. Each loop owns its
// selection so a sibling, a resume or a second agent inherits no grants.
type mcpToolSearch struct {
	catalog  []*resolvedMCPTool
	selected []*resolvedMCPTool
	dirty    bool
}

func (l *agentLoop) addMCPSearch(catalog []*resolvedMCPTool, prefixes []string, taken map[string]bool) {
	name := uniqueModelToolName(mcpSearchBuiltin, taken)
	if len(prefixes) > 16 {
		prefixes = append(prefixes[:16:16], "…")
	}
	l.mcpSearch = &mcpToolSearch{catalog: catalog}
	l.byName[name] = agentTool{builtin: mcpSearchBuiltin}
	l.defs = append(l.defs, llm.Tool{
		Name: name,
		Description: fmt.Sprintf("Find tools on connected MCP servers (%s). Search for an operation before using it. "+
			"All query words must occur in the server, tool name or description. Use * to browse. "+
			"Up to %d matching tools become callable on your next turn. The latest %d selections stay loaded for this run. "+
			"Search again if a tool is missing. Searching never calls a remote server.", strings.Join(prefixes, ", "), mcpSearchPage, vocabulary.MaxAgentMCPTools),
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"query":  map[string]any{"type": "string", "minLength": 1, "maxLength": 256},
				"offset": map[string]any{"type": "integer", "minimum": 0, "description": "nextOffset from an earlier search for the same query"},
			},
			"required": []any{"query"},
		},
	})
	// Selecting an environment is already a choice of tools. Start with
	// its authorized operations visible even in a large catalog. Use the
	// normal selection so subsequent searches share the same bound.
	if id := l.in.environment; id != "" && id != noSandbox {
		for _, tool := range catalog {
			if tool.sandbox && tool.registered && tool.serverID == id {
				l.mcpSearch.selected = append(l.mcpSearch.selected, tool)
				if len(l.mcpSearch.selected) == vocabulary.MaxAgentMCPTools {
					break
				}
			}
		}
		l.mountMCPTools(l.mcpSearch.selected)
	}
}

func (s *mcpToolSearch) search(args map[string]any) (string, bool) {
	query, _ := args["query"].(string)
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > 256 {
		return toolError("query must be 1 to 256 characters. Use * to browse."), false
	}
	offset := 0
	if v, exists := args["offset"]; exists {
		n, ok := anyFloat(v)
		if !ok || n < 0 || n > float64(len(s.catalog)) || n != float64(int(n)) {
			return toolError("offset must be a nonnegative integer within the catalog"), false
		}
		offset = int(n)
	}
	matches := s.matches(strings.ToLower(query))
	end := min(offset+mcpSearchPage, len(matches))
	tools := make([]map[string]string, 0, mcpSearchPage)
	for _, tool := range matches[min(offset, end):end] {
		tools = append(tools, map[string]string{
			"name": tool.wireName, "server": tool.serverID, "effect": tool.effect, "approval": tool.approval,
		})
		if i := slices.Index(s.selected, tool); i >= 0 {
			s.selected = slices.Delete(s.selected, i, i+1)
		}
		s.selected = append(s.selected, tool)
		if len(s.selected) > vocabulary.MaxAgentMCPTools {
			s.selected = slices.Delete(s.selected, 0, 1)
		}
		s.dirty = true
	}
	out := map[string]any{"tools": tools, "total": len(matches)}
	if end < len(matches) {
		out["nextOffset"] = end
	}
	return toolJSON(out), true
}

// Exact tool names outrank partial names, then description-only hits.
// A tie keeps catalog order so paging cannot skip or repeat a match.
func (s *mcpToolSearch) matches(query string) []*resolvedMCPTool {
	if query == "*" {
		return s.catalog
	}
	terms := strings.Fields(query)
	var matches []*resolvedMCPTool
	scores := make(map[*resolvedMCPTool]int)
nextTool:
	for _, t := range s.catalog {
		name := strings.ToLower(t.wireName + " " + t.remoteName + " " + t.serverLabel + " " + t.serverID)
		description := strings.ToLower(t.description)
		score := 0
		for _, term := range terms {
			switch {
			case strings.Contains(name, term):
				score++
			case !strings.Contains(description, term):
				continue nextTool
			}
		}
		switch {
		case strings.EqualFold(t.wireName, query):
			score += 2
		case strings.EqualFold(t.remoteName, query):
			score++
		}
		matches = append(matches, t)
		scores[t] = score
	}
	sort.SliceStable(matches, func(i, j int) bool { return scores[matches[i]] > scores[matches[j]] })
	return matches
}

// A model may issue a search and other calls in one response. Every call
// must resolve against exactly the cards that request carried. Background
// jobs can still hold the previous dispatch table, so publish a new one.
func (l *agentLoop) publishMCPSelection() {
	s := l.mcpSearch
	if s == nil || !s.dirty {
		return
	}
	s.dirty = false
	l.byName = maps.Clone(l.byName)
	l.defs = slices.DeleteFunc(slices.Clone(l.defs), func(def llm.Tool) bool {
		if l.byName[def.Name].mcp == nil {
			return false
		}
		delete(l.byName, def.Name)
		return true
	})
	l.mountMCPTools(s.selected)
}

func (l *agentLoop) mountMCPTools(tools []*resolvedMCPTool) {
	for _, tool := range tools {
		desc := tool.description
		if desc == "" {
			desc = fmt.Sprintf("MCP tool %s on %s", tool.remoteName, tool.serverLabel)
		}
		// Two workers may have the same prefix and different grants. Alias
		// suffixes are assigned per operation and cannot identify a worker.
		if tool.sandbox {
			desc = fmt.Sprintf("Sandbox connection %q. %s", tool.serverID, desc)
		}
		l.byName[tool.wireName] = agentTool{mcp: tool}
		l.defs = append(l.defs, llm.Tool{
			Name: tool.wireName, Description: desc, Parameters: mcp.SanitizeSchema(tool.inputSchema),
		})
	}
}
