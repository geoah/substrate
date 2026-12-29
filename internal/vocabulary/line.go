package vocabulary

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/substrate"
)

// A tool line is how one call of a tool reads to a person (decision record
// 0381). A function declares it as `line:`, a remote MCP tool under `_meta`,
// and both are read, checked and rendered here. A line shows text and numbers
// of the call's arguments and nothing of its result.

// LineIcons is the closed list a line's icon comes from, in the order the
// docs list them.
var LineIcons = []string{"web", "records", "write", "command", "files", "agent", "plan", "tools", "message", "time", LineIconTool}

// LineIconTool is the icon of a line that names none.
const LineIconTool = "tool"

// The bounds of a line. A character is a Unicode code point.
const (
	LineValueMax     = 60       // characters of one placed value
	LineMax          = 100      // characters of a rendered form
	LineFormMax      = 100      // characters of a declared form, as written
	LineNumberMax    = 20       // characters of a number as the model wrote it
	LineArgumentsMax = 64 << 10 // bytes of arguments a line is rendered from
)

// LinePlainNames are the arguments the line of a tool that declares none may
// show, in order: the first that holds text is shown.
var LinePlainNames = []string{"query", "q", "search", "title", "name", "subject", "goal", "path", "repository", "url"}

// Line is a declared line, read by ParseLine: its icon and its three forms as
// written, and the forms parsed, so that a call renders without parsing again.
type Line struct {
	Icon, Action, Doing, Done string

	action, doing, done lineForm
}

// lineForm is one parsed form: its text and the phrases that may go.
type lineForm []lineSpan

// lineSpan is a stretch of a form: outside brackets, or one bracketed phrase,
// which appears only when each of its placeholders has a value.
type lineSpan struct {
	optional bool
	parts    []linePart
}

// linePart is literal text, or a placeholder and the arguments it takes the
// first value of.
type linePart struct {
	text  string
	names []string
}

// ParseLine reads a declared line: its shape and the grammar of its forms. A
// key it does not know is left for the caller to refuse, which the loader does
// and discovery of a remote tool does not.
func ParseLine(raw any) (*Line, error) {
	data, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("a map of icon, action, doing and done")
	}
	ln := &Line{Icon: LineIconTool}
	if icon, declared := data["icon"]; declared {
		word, isText := icon.(string)
		if !isText || !slices.Contains(LineIcons, word) {
			return nil, fmt.Errorf("icon: %v is not one of %s", icon, strings.Join(LineIcons, ", "))
		}
		ln.Icon = word
	}
	for _, f := range []struct {
		key    string
		text   *string
		parsed *lineForm
	}{{"action", &ln.Action, &ln.action}, {"doing", &ln.Doing, &ln.doing}, {"done", &ln.Done, &ln.done}} {
		text, isText := data[f.key].(string)
		if !isText {
			return nil, fmt.Errorf("%s: required, one sentence of 1 to %d characters", f.key, LineFormMax)
		}
		parsed, err := parseLineForm(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.key, err)
		}
		*f.text, *f.parsed = text, parsed
	}
	return ln, nil
}

var reLineArgument = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// parseLineForm reads one form: literal text, `{argument}` or `{a|b}`, and
// `[an optional phrase]`, which does not nest. There are no escapes.
func parseLineForm(form string) (lineForm, error) {
	if n := utf8.RuneCountInString(form); n < 1 || n > LineFormMax {
		return nil, fmt.Errorf("%d characters, expected 1 to %d", n, LineFormMax)
	}
	if strings.TrimSpace(form) != form {
		return nil, errors.New("no space at the start or the end")
	}
	if strings.ContainsFunc(form, func(r rune) bool { return isLineBreak(r) || isLineControl(r) }) {
		return nil, errors.New("one line of plain text, without control characters")
	}
	var spans lineForm
	var parts []linePart
	inPhrase, says := false, false
	closeSpan := func(optional bool) {
		if len(parts) > 0 {
			spans = append(spans, lineSpan{optional: optional, parts: parts})
		}
		parts = nil
	}
	for rest := form; rest != ""; {
		switch rest[0] {
		case '[':
			if inPhrase {
				return nil, errors.New("a bracketed phrase does not hold another")
			}
			closeSpan(false)
			inPhrase, rest = true, rest[1:]
		case ']':
			if !inPhrase {
				return nil, errors.New("a ] without its [")
			}
			if !slices.ContainsFunc(parts, func(p linePart) bool { return p.names != nil }) {
				return nil, errors.New("a bracketed phrase places an argument, or it needs no brackets")
			}
			closeSpan(true)
			inPhrase, rest = false, rest[1:]
		case '{':
			inside, after, closed := strings.Cut(rest[1:], "}")
			if !closed {
				return nil, errors.New("a { without its }")
			}
			names := strings.Split(inside, "|")
			for _, name := range names {
				if !reLineArgument.MatchString(name) {
					return nil, fmt.Errorf("{%s}: a placeholder names an argument, {query}, or alternatives, {text|q}", inside)
				}
			}
			parts, rest = append(parts, linePart{names: names}), after
		case '}':
			return nil, errors.New("a } without its {")
		default:
			end := strings.IndexAny(rest, "[]{}")
			if end < 0 {
				end = len(rest)
			}
			parts = append(parts, linePart{text: rest[:end]})
			says = says || (!inPhrase && strings.ContainsFunc(rest[:end], unicode.IsLetter))
			rest = rest[end:]
		}
	}
	if inPhrase {
		return nil, errors.New("a [ without its ]")
	}
	closeSpan(false)
	if !says {
		return nil, errors.New("say what the tool does outside the placeholders and brackets")
	}
	return spans, nil
}

// Check holds the line's placeholders to the tool's input schema: each names
// a declared top-level argument that is text or a number, and one outside
// brackets has a required argument among its alternatives, so the sentence
// never has a hole.
func (ln *Line) Check(input map[string]any) error {
	props, _ := input["properties"].(map[string]any)
	required := lineRequired(input["required"])
	for _, f := range []struct {
		key  string
		form lineForm
	}{{"action", ln.action}, {"doing", ln.doing}, {"done", ln.done}} {
		for _, span := range f.form {
			for _, part := range span.parts {
				for _, name := range part.names {
					prop, declared := props[name]
					if !declared {
						return fmt.Errorf("%s: {%s} is not a declared argument", f.key, name)
					}
					if !lineShows(prop) {
						return fmt.Errorf("%s: {%s} is not text or a number, and a line shows nothing else", f.key, name)
					}
				}
				if part.names != nil && !span.optional && !slices.ContainsFunc(part.names, func(name string) bool { return required[name] }) {
					return fmt.Errorf("%s: {%s} is optional, so its phrase goes in [brackets]", f.key, strings.Join(part.names, "|"))
				}
			}
		}
	}
	return nil
}

// lineRequired reads a schema's `required`: a compiled function's is []any, a
// Go tool's []string.
func lineRequired(raw any) map[string]bool {
	out := map[string]bool{}
	switch list := raw.(type) {
	case []string:
		for _, name := range list {
			out[name] = true
		}
	case []any:
		for _, v := range list {
			if name, ok := v.(string); ok {
				out[name] = true
			}
		}
	}
	return out
}

// lineShows reports whether a property's schema is text or a number, alone or
// beside null.
func lineShows(prop any) bool {
	schema, _ := prop.(map[string]any)
	shown := func(v any) bool { return v == "string" || v == "number" || v == "integer" }
	types, isList := schema["type"].([]any)
	if !isList {
		return shown(schema["type"])
	}
	return slices.ContainsFunc(types, shown) &&
		!slices.ContainsFunc(types, func(v any) bool { return !shown(v) && v != "null" })
}

// Places reports whether one of the line's placeholders names an argument
// that match holds for.
func (ln *Line) Places(match func(argument string) bool) bool {
	for _, form := range []lineForm{ln.action, ln.doing, ln.done} {
		for _, span := range form {
			for _, part := range span.parts {
				if slices.ContainsFunc(part.names, match) {
					return true
				}
			}
		}
	}
	return false
}

// Declared is the line as its author wrote it, with its placeholders.
func (ln *Line) Declared() substrate.ToolLine {
	return substrate.ToolLine{Icon: ln.Icon, Action: ln.Action, Doing: ln.Doing, Done: ln.Done}
}

// LineCall is what a line is rendered from.
type LineCall struct {
	// Name is the name the model called, Title the tool's title if it has one.
	Name, Title string
	// Callable is what the rows stamp: a remote tool is named by its own name,
	// the end of its `mcp:` callable, not by the agent's alias for it.
	Callable string
	// Arguments is the call's arguments as the model wrote them.
	Arguments string
	// Input is the tool's input schema, nil where nobody knows it, and Secrets
	// the arguments it marked as secrets before it was cleaned (LineSecrets).
	Input   map[string]any
	Secrets []string
}

// Render places the call's arguments. When a placeholder outside brackets has
// no value the three forms are the plain line, under the declared icon.
func (ln *Line) Render(call LineCall) substrate.ToolLine {
	args := LineArguments(call.Arguments)
	place := func(name string) string {
		if call.secret(name) {
			return ""
		}
		return LineValue(args[name])
	}
	action, okAction := ln.action.render(place)
	doing, okDoing := ln.doing.render(place)
	done, okDone := ln.done.render(place)
	if !okAction || !okDoing || !okDone {
		plain := PlainLine(call)
		plain.Icon = ln.Icon
		return plain
	}
	return substrate.ToolLine{Icon: ln.Icon, Action: action, Doing: doing, Done: done}
}

// render is the form with its values placed, and whether every placeholder
// outside brackets had one.
func (f lineForm) render(place func(string) string) (string, bool) {
	var out strings.Builder
	for _, span := range f {
		var phrase strings.Builder
		whole := true
		for _, part := range span.parts {
			if part.names == nil {
				phrase.WriteString(part.text)
				continue
			}
			value := ""
			for _, name := range part.names {
				if value = place(name); value != "" {
					break
				}
			}
			whole = whole && value != ""
			phrase.WriteString(value)
		}
		switch {
		case whole:
			out.WriteString(phrase.String())
		case !span.optional:
			return "", false
		}
	}
	return CutLine(collapseSpaces(out.String())), true
}

// PlainLine is the line of a tool that declares none: its title, or its name
// in words, and its first text argument of LinePlainNames. Where nobody knows
// which arguments are secret, it shows none.
func PlainLine(call LineCall) substrate.ToolLine {
	head := capitalized(LineText(call.Title))
	if head == "" {
		name := call.Name
		if strings.HasPrefix(call.Callable, "mcp:") {
			name = call.Callable
		}
		if head = capitalized(ToolWords(name)); head == "" {
			head = "Tool"
		}
	}
	args := LineArguments(call.Arguments)
	if !call.marksKnown() {
		args = nil
	}
	for _, name := range LinePlainNames {
		text, isText := args[name].(string)
		if !isText || call.secret(name) {
			continue
		}
		if value := LineText(text); value != "" {
			head += ": “" + value + "”"
			break
		}
	}
	line := CutLine(head)
	return substrate.ToolLine{Icon: LineIconTool, Action: line, Doing: line, Done: line}
}

// marksKnown reports whether the call says which of its arguments are secret:
// a function's cannot be marked, and every other tool brings its schema.
func (call LineCall) marksKnown() bool {
	return call.Input != nil || strings.HasPrefix(call.Callable, CoreKind(DocFunction)+"/")
}

// secret reports whether an argument is marked as a secret, which no line
// shows.
func (call LineCall) secret(name string) bool {
	return slices.Contains(call.Secrets, name) || lineSecret(call.Input, name)
}

// LineSecrets are the top-level arguments an input schema marks as secrets. A
// schema that is cleaned for a model loses some of the marks, so they are read
// from the schema as its tool sent it.
func LineSecrets(input map[string]any) []string {
	names := []string{}
	for _, schema := range append(schemaChoices(input), input) {
		props, _ := schema["properties"].(map[string]any)
		for name := range props {
			if lineSecret(input, name) && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}

// lineSecret reports whether an input schema marks an argument as a secret, in
// its own properties or in those of a choice.
func lineSecret(input map[string]any, name string) bool {
	props, _ := input["properties"].(map[string]any)
	prop, _ := props[name].(map[string]any)
	return marksSecret(prop) ||
		slices.ContainsFunc(schemaChoices(input), func(choice map[string]any) bool { return lineSecret(choice, name) })
}

// marksSecret reports whether a value's schema, or one of its choices, is a
// password or may only be written. A reference to another schema is not
// followed, and counts as a secret.
func marksSecret(schema map[string]any) bool {
	return schema["format"] == "password" || schema["writeOnly"] == true || schema["$ref"] != nil ||
		slices.ContainsFunc(schemaChoices(schema), marksSecret)
}

// schemaChoices are the schemas under `anyOf`, `oneOf` and `allOf`.
func schemaChoices(schema map[string]any) []map[string]any {
	var out []map[string]any
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		list, _ := schema[key].([]any)
		for _, item := range list {
			if choice, isMap := item.(map[string]any); isMap {
				out = append(out, choice)
			}
		}
	}
	return out
}

// LineArguments decodes a call's arguments for a line: an object with its
// numbers as written, or nil when they are too long, not JSON or no object.
func LineArguments(raw string) map[string]any {
	if len(raw) > LineArgumentsMax {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var args map[string]any
	if err := dec.Decode(&args); err != nil {
		return nil
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil
	}
	return args
}

// LineValue is what a line shows of one argument: text, or a short number as
// the model wrote it. Everything else is "", which counts as missing.
func LineValue(v any) string {
	switch v := v.(type) {
	case string:
		return LineText(v)
	case json.Number:
		if utf8.RuneCountInString(v.String()) <= LineNumberMax {
			return v.String()
		}
	}
	return ""
}

// reLineAddress finds an address with everything that hangs on it, up to the
// next space: after a scheme, after `//` or `www.`, and a host alone that a
// path, a query or a fragment follows. The last three start where a word does,
// so the folders of a path are none.
var reLineAddress = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^ ]*` +
	`|(^|[^\p{L}\p{N}._/@%+~-])(?:` +
	`//(?:[^ /?#]*@[^ ]+|[^ /?#;:]+(?:[./?#;]|:[0-9])[^ ]*)` +
	`|www\.[^ ]+` +
	`|(?:[^ /?#]*@)?(?:(?:[\p{L}\p{N}_-]+\.)+\p{L}[\p{L}\p{N}-]+|localhost|(?:[0-9]{1,3}\.){3}[0-9]{1,3}|\[[0-9a-f:.]+\])\.?(?::[0-9]+)?(?:[/\\][^ ]*|[?#;][^ ]+)` +
	`)`)

// LineText is a text as a line shows it: its first line that says something,
// without control characters, an address as its host, 60 characters.
func LineText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case isLineBreak(r):
			return '\n'
		case isLineControl(r) && r != '\t':
			return -1
		}
		return r
	}, s)
	for line := range strings.SplitSeq(s, "\n") {
		if line = collapseSpaces(line); line != "" {
			return cutCharacters(collapseSpaces(hostsOnly(line)), LineValueMax)
		}
	}
	return ""
}

// hostsOnly is a text with each address in it cut to its host.
func hostsOnly(text string) string {
	var out strings.Builder
	end := 0
	for _, at := range reLineAddress.FindAllStringSubmatchIndex(text, -1) {
		start := at[0]
		if at[3] > start { // the character before an address without a scheme
			start = at[3]
		}
		out.WriteString(text[end:start])
		out.WriteString(addressHost(text[start:at[1]]))
		end = at[1]
	}
	return out.String() + text[end:]
}

var (
	reLineScheme = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9+.-]*:)?//`)
	reLineHost   = regexp.MustCompile(`^(?:\[[^\]]*\]|[\p{L}\p{N}._-]*)`)
)

// addressHost is an address's host alone: its sign-in, its path and what
// follows can hold a token.
func addressHost(address string) string {
	rest := reLineScheme.ReplaceAllString(address, "")
	if end := strings.IndexAny(rest, `/?#\`); end >= 0 {
		rest = rest[:end]
	}
	rest = rest[strings.LastIndexByte(rest, '@')+1:]
	host := strings.TrimRight(strings.ToLower(reLineHost.FindString(rest)), ".")
	return strings.TrimPrefix(host, "www.")
}

// CutLine cuts a line to LineMax characters.
func CutLine(s string) string { return cutCharacters(s, LineMax) }

// cutCharacters keeps a text of at most limit characters whole. A longer one
// is cut at a word where that leaves more than half of the limit, and ends in
// the mark, which the limit includes.
func cutCharacters(s string, limit int) string {
	chars := []rune(s)
	if len(chars) <= limit {
		return s
	}
	chars = chars[:limit-1]
	for word := len(chars) - 1; word > limit/2; word-- {
		if chars[word] == ' ' {
			chars = chars[:word]
			break
		}
	}
	return strings.TrimRight(string(chars), " ") + "…"
}

// collapseSpaces trims a line and makes each run of tabs and spaces one space.
func collapseSpaces(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) }), " ")
}

// capitalized raises the first character, of any alphabet: a title is a
// server's text, where upperFirst takes a declared name.
func capitalized(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

func isLineBreak(r rune) bool {
	return r == '\u2028' || r == '\u2029' || r == '\u0085' || (r >= '\n' && r <= '\r')
}

// isLineControl reports a control or a format character: the ones that hide,
// or that turn the direction of the text around them.
func isLineControl(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf) }
