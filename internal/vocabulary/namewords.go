package vocabulary

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The names of kinds and tools are often two words written as one,
// `calendarevent` and `websearch`. These rules put the words back. The chat
// package has the same ones (apps/kit/web/chat/src/name-words.ts), and `names`
// in apps/kit/web/chat/cases/tool-lines.json holds both to one list.

// nameWords are the words a name is split into. A name that does not split
// into them as a whole reads as it is: a wrong split is worse than none.
var nameWords = wordSet(`
account action actor address advice agent alert allergy analyte api app
appointment approval artifact attachment authority balance batch blob block
book bot bridge budget bundle calendar chat check client code collection
comment communication condition conduct config connection console contact
conversation conversion correction counterparty credential cycle data
database device dictation digest dispense document dossier drive ecg email
encounter environment event export file financial function gmail grant group
health heart html id immunization ink institution instruction interaction
issue item key kind lab label license link list llm log mapping mark markup
mcp medication memory merge message metric milestone mind model note
notification oauth observation occurrence of order organization override
package page patch patient person plan point policy preference preparation
project property provider pull rate reaction reading receipt record
recording recovery referral release reminder report repository request
result retention return review role routine rule run schedule scheduled
scrape scratchpad search secret series server session setting share sleep
source split state status store symptom sync target task team thread token tool
trace trait transaction transcript trigger type unit urgent url user view
visit voice watch web workflow workout workspace
`)

// nameVerbs are the verbs a tool's name commonly opens with. What follows one
// needs no word of the list: `listorders` reads "list orders".
var nameVerbs = strings.Fields(`
archive classify count create delete export fetch find get import list make
mark merge save search send set summarize sync tag update
`)

// nameSpelling are the words that keep their own spelling inside a sentence.
var nameSpelling = map[string]string{
	"api": "API", "ecg": "ECG", "hrv": "HRV", "html": "HTML", "id": "ID", "iq": "IQ",
	"json": "JSON", "llm": "LLM", "mcp": "MCP", "oauth": "OAuth", "url": "URL",

	"applehealth": "Apple Health", "beeper": "Beeper", "drive": "Drive", "github": "GitHub",
	"gmail": "Gmail", "google": "Google", "linear": "Linear", "notion": "Notion",
	"slack": "Slack", "synci": "Synci", "whoop": "WHOOP",
}

// namePlurals are the plurals no rule makes.
var namePlurals = map[string]string{"child": "children", "data": "data", "person": "people", "series": "series"}

func wordSet(list string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(list) {
		set[word] = true
	}
	return set
}

// KindWords is what one record of a kind and its collection are called inside
// a sentence, from the kind's name: "calendar event" and "calendar events".
func KindWords(name string) (one, many string) {
	words := spelledAll(splitName(name))
	one = strings.Join(words, " ")
	// "codes of conduct": the word before "of" takes the plural.
	last := len(words) - 1
	if of := slices.Index(words, "of"); of > 0 {
		last = of - 1
	}
	words[last] = pluralWord(words[last])
	return one, strings.Join(words, " ")
}

// LowerLabel makes a label fit the middle of a sentence: "Calendar event"
// loses its capital, and "PR review" and "Gmail message" keep theirs.
func LowerLabel(label string) string {
	first, _, _ := strings.Cut(label, " ")
	initial, size := utf8.DecodeRuneInString(first)
	if size == 0 || strings.ContainsFunc(first[size:], unicode.IsUpper) {
		return label
	}
	for _, own := range nameSpelling {
		if first == pluralWord(own) || strings.HasPrefix(label+" ", own+" ") {
			return label
		}
	}
	return string(unicode.ToLower(initial)) + label[size:]
}

var (
	reNameHump = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	reNameGap  = regexp.MustCompile(`[\s\p{Z}_.\-]+`)
)

// nameParts is the last part of a reference, cut where its author did, at a
// capital or a separator, in lower case.
func nameParts(name string) []string {
	name = name[strings.LastIndexAny(name, "/:")+1:]
	name = reNameGap.ReplaceAllString(reNameHump.ReplaceAllString(name, "$1 $2"), " ")
	name = strings.Map(func(r rune) rune {
		if isLineControl(r) {
			return -1
		}
		return r
	}, name)
	return strings.Fields(strings.ToLower(name))
}

// NameInWords is an agent's name as words: `codeReviewer` and
// `code-reviewer` both read "Code reviewer".
func NameInWords(name string) string {
	var words []string
	for _, part := range nameParts(name) {
		words = append(words, spelledAll(splitName(part))...)
	}
	return capitalized(strings.Join(words, " "))
}

// ToolWords is a tool's name as words, as they read inside a sentence:
// `list_issues`, `listIssues` and `mcp:01J/listissues` are all "list issues".
func ToolWords(name string) string {
	var words []string
	parts := nameParts(name)
	for _, part := range parts {
		split := splitName(part)
		if len(parts) == 1 {
			split = splitVerb(part)
		}
		words = append(words, spelledAll(split)...)
	}
	return strings.Join(words, " ")
}

var reNotAfterVerb = regexp.MustCompile(`^(en|er|ing)`)

// splitVerb splits a name of one part, and the verb off one the list does not
// hold as a whole. What follows the verb is long enough to be a word and is no
// ending, as in `listener`.
func splitVerb(name string) []string {
	if words := splitWords(name); words != nil {
		return words
	}
	verb := ""
	for _, v := range nameVerbs {
		if len(v) > len(verb) && strings.HasPrefix(name, v) {
			verb = v
		}
	}
	rest := name[len(verb):]
	if words := splitWords(rest); verb != "" && words != nil {
		return append([]string{verb}, words...)
	}
	if verb == "" || len(rest) < 4 || reNotAfterVerb.MatchString(rest) {
		return []string{name}
	}
	return []string{verb, rest}
}

// splitName is a name's words, or the name alone.
func splitName(name string) []string {
	if words := splitWords(name); words != nil {
		return words
	}
	return []string{name}
}

// splitWords is the fewest known words that make up the whole of name, the
// longer first word winning a tie, or nil.
func splitWords(name string) []string {
	if name == "" || len(name) > 60 {
		return nil
	}
	best := make([][]string, len(name)+1)
	best[len(name)] = []string{}
	for from := len(name) - 1; from >= 0; from-- {
		for to := len(name); to > from; to-- {
			rest := best[to]
			if rest == nil || !knownWord(name[from:to]) || (best[from] != nil && len(rest)+1 >= len(best[from])) {
				continue
			}
			best[from] = append([]string{name[from:to]}, rest...)
		}
	}
	return best[0]
}

// knownWord reports whether a word of the list, or its regular plural, is
// word.
func knownWord(word string) bool {
	if nameWords[word] {
		return true
	}
	for _, end := range [][2]string{{"ies", "y"}, {"es", ""}, {"s", ""}} {
		if stem, cut := strings.CutSuffix(word, end[0]); cut && nameWords[stem+end[1]] && pluralWord(stem+end[1]) == word {
			return true
		}
	}
	return false
}

// spelledAll gives the words that have a spelling of their own that spelling.
func spelledAll(words []string) []string {
	out := slices.Clone(words)
	for i, word := range words {
		if own := nameSpelling[word]; own != "" {
			out[i] = own
		}
	}
	return out
}

var (
	rePluralIes = regexp.MustCompile(`(?i)[^aeiou]y$`)
	rePluralEs  = regexp.MustCompile(`(?i)(s|x|z|ch|sh)$`)
)

// pluralWord is one word's plural. A plural of the list stays as it is.
func pluralWord(word string) string {
	switch irregular := namePlurals[word]; {
	case !nameWords[word] && knownWord(word):
		return word
	case irregular != "":
		return irregular
	case rePluralIes.MatchString(word):
		return word[:len(word)-1] + "ies"
	case rePluralEs.MatchString(word):
		return word + "es"
	}
	return word + "s"
}
