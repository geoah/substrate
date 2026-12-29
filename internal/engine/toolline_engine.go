package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// How the engine's own tools read. A declared line places top-level arguments
// and nothing else, and these need more: `op` decides the verb, the kind gives
// the noun, and a new record's title is two levels down. Each function here is
// pure over the call's decoded arguments. They show the names of kinds and
// properties, a search phrase, a status of a fixed list, the title of a record
// that is being added, and the name of a plan, a schedule or a tool: never an
// id, and no other value of a record.
//
// `engine` in apps/kit/web/chat/cases/tool-lines.json holds what they give,
// and the chat package words calls without a line by the same cases.

// kindLabels is the display label a kind declares, or the zero one.
type kindLabels func(kind string) vocabulary.KindLabel

// say is a line whose forms are one verb in three tenses and the same rest.
func say(icon, action, doing, done, rest string) substrate.ToolLine {
	return substrate.ToolLine{
		Icon:   icon,
		Action: vocabulary.CutLine(action + rest),
		Doing:  vocabulary.CutLine(doing + rest),
		Done:   vocabulary.CutLine(done + rest),
	}
}

// hostLine words a call of a host function, or reports false for one its
// declared line says well enough and for arguments it does not understand.
func hostLine(name, arguments string, labels kindLabels) (substrate.ToolLine, bool) {
	args := vocabulary.LineArguments(arguments)
	if args == nil {
		return substrate.ToolLine{}, false
	}
	switch name {
	case vocabulary.AgentToolQuery:
		return queryLine(args, labels), true
	case vocabulary.AgentToolWrite:
		return writeLine(args, writtenProperties(arguments), labels)
	case vocabulary.AgentToolEdit:
		return editLine(args, labels)
	case vocabulary.AgentToolPropose:
		return proposeLine(args, labels)
	case vocabulary.AgentToolVocabulary:
		return vocabularyLine(args), true
	case vocabulary.AgentToolSchedule:
		return scheduleLine(args)
	case vocabulary.AgentToolThreadTask:
		return threadTaskLine(args)
	}
	return substrate.ToolLine{}, false
}

// lineStatuses are the statuses a query's line names: any other value of a
// filter is the owner's data and is not shown.
var lineStatuses = []string{"open", "closed", "pending", "active", "completed", "done", "proposed", "in_progress"}

func queryLine(args map[string]any, labels kindLabels) substrate.ToolLine {
	if kind, _ := args["kind"].(string); kind != "" && nonEmptyText(args["id"]) {
		return say("records", "Read", "Reading", "Read", " "+aRecordOf(kind, labels))
	}
	filter, _ := args["filter"].(map[string]any)
	kinds, isList := filter["kinds"].([]any)
	if !isList {
		kinds = []any{args["kind"]}
	}
	scope := kindsScope(kinds, labels)
	if scope == "" {
		scope = "your records"
	} else if status := filterStatus(filter); status != "" {
		scope = status + " " + scope
	}
	phrase := argText(args["q"])
	if phrase == "" {
		phrase = argText(filter["search"])
	}
	switch {
	case args["count"] == true:
		return say("records", "Count", "Counting", "Counted", " "+scope)
	case argSet(args["aggregate"]):
		return say("records", "Summarize", "Summarizing", "Summarized", " "+scope)
	case phrase != "":
		return say("records", "Search", "Searching", "Searched", " "+scope+" for “"+phrase+"”")
	}
	return say("records", "Look through", "Looking through", "Looked through", " "+scope)
}

// kindsScope is what a query of up to three kinds looks at, "tasks and
// notes", or "" when it cannot be said.
func kindsScope(kinds []any, labels kindLabels) string {
	var words []string
	for _, k := range kinds {
		kind, _ := k.(string)
		if _, many := kindWords(kind, labels); many != "" && !slices.Contains(words, many) {
			words = append(words, many)
		}
	}
	if len(kinds) > 3 || len(words) > 3 {
		return ""
	}
	return joinWords(words)
}

func filterStatus(filter map[string]any) string {
	props, _ := filter["properties"].(map[string]any)
	status := props["status"]
	if cond, ok := status.(map[string]any); ok {
		status = cond["eq"]
	}
	word, _ := status.(string)
	if !slices.Contains(lineStatuses, word) {
		return ""
	}
	return strings.ReplaceAll(word, "_", " ")
}

// writeLine words a write. properties are the names it sets, in the order the
// model wrote them.
func writeLine(args map[string]any, properties []string, labels kindLabels) (substrate.ToolLine, bool) {
	kind, _ := args["kind"].(string)
	what := aRecordOf(kind, labels)
	switch args["op"] {
	case "delete":
		return say("write", "Delete", "Deleting", "Deleted", " "+what), true
	case "put":
		if argSet(args["id"]) {
			return say("write", "Save", "Saving", "Saved", " "+what), true
		}
		input, _ := args["input"].(map[string]any)
		props, _ := input["properties"].(map[string]any)
		title := argText(props["title"])
		if title == "" {
			title = argText(props["name"])
		}
		return say("write", "Add", "Adding", "Added", " "+what+quoted(title)), true
	case "patch":
		return say("write", "Change", "Changing", "Changed", " "+changedFields(properties)+what), true
	}
	return substrate.ToolLine{}, false
}

// writtenProperties are the names under `input.properties` of a write's
// arguments, in the order they are written, which a decoded map forgets.
func writtenProperties(arguments string) []string {
	var write struct {
		Input struct {
			Properties json.RawMessage `json:"properties"`
		} `json:"input"`
	}
	if json.Unmarshal([]byte(arguments), &write) != nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(write.Input.Properties))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return nil
	}
	var names []string
	for dec.More() {
		key, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil {
			return nil
		}
		if name, _ := key.(string); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// changedFields says which properties a patch changes, by name and never by
// value: "the status of ", "the status and due date of ", "3 fields of ".
func changedFields(properties []string) string {
	words := make([]string, 0, len(properties))
	for _, name := range properties {
		if word := propertyWords(name); word != "" {
			words = append(words, word)
		}
	}
	switch n := len(properties); {
	case n == 0:
		return ""
	case n <= 2 && len(words) == n:
		return "the " + strings.Join(words, " and ") + " of "
	case n == 1:
		return "1 field of "
	default:
		return fmt.Sprintf("%d fields of ", n)
	}
}

func editLine(args map[string]any, labels kindLabels) (substrate.ToolLine, bool) {
	kind, _ := args["kind"].(string)
	target := " " + aRecordOf(kind, labels)
	property, _ := args["property"].(string)
	if words := propertyWords(property); words != "" {
		target = " the " + words + " of" + target
	}
	switch args["op"] {
	case "view":
		return say("records", "Read part of", "Reading part of", "Read part of", target), true
	case "replace":
		if edits, _ := args["edits"].([]any); len(edits) > 1 {
			target += fmt.Sprintf(" in %d places", len(edits))
		}
		return say("write", "Edit", "Editing", "Edited", target), true
	}
	return substrate.ToolLine{}, false
}

func proposeLine(args map[string]any, labels kindLabels) (substrate.ToolLine, bool) {
	kind, _ := args["kind"].(string)
	one, _ := kindWords(kind, labels)
	if one == "" {
		return substrate.ToolLine{}, false
	}
	what := ""
	switch op := args["op"]; {
	case op == "create":
		what = " a new " + one
	case op == "delete":
		what = " the deletion of " + withArticle(one)
	case op == "patch" || !argSet(op):
		what = " a change to " + withArticle(one)
	default:
		return substrate.ToolLine{}, false
	}
	return say("write", "Suggest", "Suggesting", "Suggested", what), true
}

func vocabularyLine(args map[string]any) substrate.ToolLine {
	documents := args["documents"]
	if text, isText := documents.(string); isText {
		documents = nil
		_ = json.Unmarshal([]byte(text), &documents)
	}
	var names []string
	for _, doc := range objectRows(documents) {
		meta, _ := doc["metadata"].(map[string]any)
		id, _ := meta["id"].(string)
		if name := kindName(id); doc["kind"] == kindKind && name != "" {
			names = append(names, name)
		}
	}
	rest := ""
	if len(names) > 0 {
		rest = " (" + firstThree(names) + ")"
	}
	if args["plan"] == true {
		rest = " a change to your collections" + rest
		return say("write", "Check", "Checking", "Checked", rest)
	}
	return say("write", "Change", "Changing", "Changed", " your collections"+rest)
}

func scheduleLine(args map[string]any) (substrate.ToolLine, bool) {
	switch args["op"] {
	case "create":
		what := quoted(argText(args["label"]))
		if what == "" {
			what = " something"
		}
		return say("time", "Schedule", "Scheduling", "Scheduled", what), true
	case "cancel":
		return say("time", "Stop", "Stopping", "Stopped", " something scheduled"), true
	case "list":
		return say("time", "Check", "Checking", "Checked", " what is scheduled"), true
	}
	return substrate.ToolLine{}, false
}

func threadTaskLine(args map[string]any) (substrate.ToolLine, bool) {
	name := quoted(argText(args["name"]))
	switch args["op"] {
	case "plan":
		return say("plan", "Update", "Updating", "Updated", " the plan"+name), true
	case "save":
		if name != "" {
			name = " on" + name
		}
		return say("plan", "Save", "Saving", "Saved", " progress"+name), true
	case "list":
		return say("plan", "Check", "Checking", "Checked", " the plan"), true
	case "skill":
		return say("plan", "Read", "Reading", "Read", " a skill"), true
	}
	return substrate.ToolLine{}, false
}

var reNameGaps = regexp.MustCompile(`[_\s]+`)

func loadToolsLine(args map[string]any) substrate.ToolLine {
	names, isList := args["names"].([]any)
	if !isList {
		names = []any{args["names"]}
	}
	var words []string
	for _, n := range names {
		name, _ := n.(string)
		if word := vocabulary.LineText(strings.ToLower(reNameGaps.ReplaceAllString(name, " "))); word != "" {
			words = append(words, word)
		}
	}
	if len(words) > 0 {
		return say("tools", "Load", "Loading", "Loaded", " tools: "+firstThree(words))
	}
	if query := argText(args["query"]); query != "" {
		return say("tools", "Look", "Looking", "Looked", " for tools for “"+query+"”")
	}
	return say("tools", "Load", "Loading", "Loaded", " tools")
}

// chooseSandboxLine names the environment by its label. label answers "" for
// an id the choice does not offer.
func chooseSandboxLine(args map[string]any, label func(id string) string) substrate.ToolLine {
	id, _ := args["sandbox"].(string)
	if name := vocabulary.LineText(label(id)); name != "" {
		return say("tools", "Choose", "Choosing", "Chose", " the environment “"+name+"”")
	}
	return say("tools", "Choose", "Choosing", "Chose", " an environment")
}

func readResultLine() substrate.ToolLine {
	return say(vocabulary.LineIconTool, "Read", "Reading", "Read", " more of a result")
}

// approvalsLine is a voice session's look at what waits for the owner.
func approvalsLine() substrate.ToolLine {
	return say("records", "Check", "Checking", "Checked", " what waits for your approval")
}

// subagentLine is "Ask Helper: " and the first line of what it is asked. The
// tool of every agent takes the same arguments, so an agent declares nothing.
func subagentLine(agent string, args map[string]any) substrate.ToolLine {
	rest := " " + vocabulary.NameInWords(agent)
	if said := argText(args["input"]); said != "" {
		rest += ": " + said
	}
	return say("agent", "Ask", "Asking", "Asked", rest)
}

// argText is a text argument as a line shows it. A number is not placed by
// these lines.
func argText(v any) string {
	text, _ := v.(string)
	return vocabulary.LineText(text)
}

func nonEmptyText(v any) bool {
	text, _ := v.(string)
	return text != ""
}

func quoted(text string) string {
	if text == "" {
		return ""
	}
	return " “" + text + "”"
}

// firstThree lists three words and counts the rest: "a, b, c and 2 more".
func firstThree(words []string) string {
	if len(words) <= 3 {
		return strings.Join(words, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(words[:3], ", "), len(words)-3)
}

func joinWords(words []string) string {
	if len(words) < 3 {
		return strings.Join(words, " and ")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

var (
	reKindName     = regexp.MustCompile(`^[a-z][a-z0-9]{0,30}$`)
	rePropertyName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,40}$`)
	rePropertyHump = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	rePluralIes    = regexp.MustCompile(`[^aeiou]y$`)
	rePluralEs     = regexp.MustCompile(`(s|x|ch|sh)$`)
	// A word that starts with a vowel letter and is said with a consonant
	// ("a user"), and the other way round ("an hour").
	reSaidWithA  = regexp.MustCompile(`(?i)^(uni|use|usu|uti|ure|uro|eu|ewe|one\b|once|url|uri\b|uuid|usb)`)
	reSaidWithAn = regexp.MustCompile(`(?i)^([aeiou]|hour|honest|honou?r|heir)`)
)

// kindName is the last word of a kind reference, or "" when it is no name.
func kindName(kind string) string {
	name := kind[strings.LastIndexByte(kind, '/')+1:]
	if !reKindName.MatchString(name) {
		return ""
	}
	return name
}

// kindWords is what one record of a kind and its collection are called: the
// label the kind declares (decision 0117), else its name and the regular
// plural. Both are "" for a kind with neither.
func kindWords(kind string, labels kindLabels) (one, many string) {
	if label := labels(kind); !label.Empty() {
		return lowerInitial(vocabulary.LineText(label.Singular)), lowerInitial(vocabulary.LineText(label.Plural))
	}
	one = kindName(kind)
	switch {
	case one == "":
		return "", ""
	case rePluralIes.MatchString(one):
		return one, one[:len(one)-1] + "ies"
	case rePluralEs.MatchString(one):
		return one, one + "es"
	}
	return one, one + "s"
}

// lowerInitial makes a label fit the middle of a sentence, and leaves one that
// starts with an acronym ("PR review") alone.
func lowerInitial(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return ""
	}
	if second, _ := utf8.DecodeRuneInString(s[size:]); unicode.IsUpper(second) {
		return s
	}
	return string(unicode.ToLower(first)) + s[size:]
}

func aRecordOf(kind string, labels kindLabels) string {
	one, _ := kindWords(kind, labels)
	if one == "" {
		return "a record"
	}
	return withArticle(one)
}

func withArticle(word string) string {
	if reSaidWithAn.MatchString(word) && !reSaidWithA.MatchString(word) {
		return "an " + word
	}
	return "a " + word
}

// propertyWords is a property's name as words, "dueDate" and "due_date" both
// "due date", or "" for what is no name.
func propertyWords(name string) string {
	if !rePropertyName.MatchString(name) {
		return ""
	}
	return strings.ToLower(reNameGaps.ReplaceAllString(rePropertyHump.ReplaceAllString(name, "$1 $2"), " "))
}
