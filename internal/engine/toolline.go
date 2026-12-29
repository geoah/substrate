package engine

import (
	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// Every tool call carries a line that says what it does (decision record
// 0381). It is written once, before the call's assistant row, from the
// arguments the model wrote: never from what the engine adds to them, and
// never from the result. It is not replayed to a model with the call.

// lineOf is the line of a call the model made. The tool declares it; the
// engine words its own tools and sub-agents (toolline_engine.go); a tool that
// declares nothing, or a name the agent carries no tool for, reads plainly.
func (l *agentLoop) lineOf(tc llm.ToolCall) substrate.ToolLine {
	tool := l.byName[tc.Name]
	call := vocabulary.LineCall{Name: tc.Name, Callable: tool.callable(), Arguments: tc.Arguments}
	switch {
	case tool.sub != nil:
		return subagentLine(tool.sub, call)
	case tool.fn != nil:
		return functionLine(tool.fn, call, l.ds.kindLabel)
	case tool.mcp != nil:
		call.Title, call.Secrets = tool.mcp.title, tool.mcp.secrets
		if call.Secrets != nil {
			call.Input = tool.mcp.inputSchema
		}
		return declaredLine(tool.mcp.line, call)
	case tool.builtin == loadToolsBuiltin:
		return loadToolsLine(vocabulary.LineArguments(tc.Arguments))
	case tool.builtin == chooseSandboxBuiltin:
		return chooseSandboxLine(vocabulary.LineArguments(tc.Arguments), l.choice.label)
	case tool.builtin == mcpEvidenceBuiltin:
		return readResultLine()
	}
	return vocabulary.PlainLine(call)
}

// functionLine is the line of a function's call: the engine's own words for a
// host function where it has them, else what the function declares.
func functionLine(fn *vocabulary.Function, call vocabulary.LineCall, labels kindLabels) substrate.ToolLine {
	if fn.IsHost() {
		if line, ok := hostLine(fn.Name, call.Arguments, labels); ok {
			return line
		}
	}
	call.Input = fn.Input
	return declaredLine(fn.Line, call)
}

// declaredLine is the line a tool declares, or the plain one where it declares
// none.
func declaredLine(line *vocabulary.Line, call vocabulary.LineCall) substrate.ToolLine {
	if line == nil {
		return vocabulary.PlainLine(call)
	}
	return line.Render(call)
}

// kindLabel is the display label a kind declares, or the zero one.
func (ds *dataset) kindLabel(kind string) vocabulary.KindLabel {
	if k, err := ds.registry().Resolve(kind); err == nil {
		return k.Label
	}
	return vocabulary.KindLabel{}
}

// lineProps is a line as a record holds it.
func lineProps(line substrate.ToolLine) map[string]any {
	return map[string]any{"icon": line.Icon, "action": line.Action, "doing": line.Doing, "done": line.Done}
}
