package engine

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/vocabulary"
)

type catalogueRef struct {
	name, to        string
	repeated, keyed bool
}

// catalogueKind builds a kind the way the loader leaves one: PropOrder is
// sorted by name (vocabulary/load.go), never declaration order.
func catalogueKind(ident, purpose, description string, refs ...catalogueRef) *vocabulary.Kind {
	i := strings.LastIndexByte(ident, '/')
	k := &vocabulary.Kind{
		Name: ident[i+1:], Package: ident[:i], Identity: ident,
		Purpose: purpose, Description: description,
		Props: map[string]*vocabulary.Property{
			"title": {Name: "title", Datatype: vocabulary.DatatypeString},
		},
	}
	for _, r := range refs {
		p := &vocabulary.Property{Name: r.name, Datatype: vocabulary.DatatypeReference, Repeated: r.repeated, Keyed: r.keyed}
		if trait, ok := strings.CutPrefix(r.to, "trait:"); ok {
			p.ToTrait = trait
		} else {
			p.To = r.to
		}
		k.Props[r.name] = p
	}
	for name := range k.Props {
		k.PropOrder = append(k.PropOrder, name)
	}
	sort.Strings(k.PropOrder)
	return k
}

// The registry hands kinds sorted by identity; the list must not depend on
// that, so the fixture is shuffled.
func catalogueRegistry() []*vocabulary.Kind {
	return []*vocabulary.Kind{
		catalogueKind("example.com/tasks/task", "", "A thing to do, e.g. a chore. It has a due date and an owner.",
			catalogueRef{name: "project", to: "example.com/tasks/project"},
			catalogueRef{name: "owner", to: "example.com/people/person"},
			catalogueRef{name: "links", to: "any", repeated: true},
			catalogueRef{name: "byRole", to: "example.com/tasks/project", keyed: true},
			catalogueRef{name: "cursor", to: "example.com/tasks/syncstate"}),
		catalogueKind("example.com/people/person", "", "A person you know."),
		catalogueKind("example.com/tasks/comment", "supporting", "A comment on a task.",
			catalogueRef{name: "task", to: "example.com/tasks/task"},
			catalogueRef{name: "account", to: "trait:substrate.reamde.dev/core/accountconfig"}),
		catalogueKind("example.com/tasks/syncstate", "internal", "Where the task sync stopped."),
		catalogueKind("example.com/tasks/project", "", "A group of tasks."),
		catalogueKind("substrate.reamde.dev/core/token", "", "A bearer token."),
	}
}

func TestKindsCatalogueRendersTheGrant(t *testing.T) {
	got := kindsCatalogue(catalogueRegistry(), []string{"example.com/*"}, true)
	want := catalogueHeader + catalogueFullLegend + catalogueFooter + "\n\n```" + `
example.com/people/
- person: A person you know.

example.com/tasks/
- comment (supporting): A comment on a task. -> account *(substrate.reamde.dev/core/accountconfig), task
- project: A group of tasks.
- task: A thing to do, e.g. a chore. -> byRole{} project, links[] *, owner example.com/people/person, project
` + "```"
	if got != want {
		t.Fatalf("kinds list:\n%s\n\nwant:\n%s", got, want)
	}
}

// A long list is short lines where the agent can read what they leave out in
// the kinds' declarations, and stays whole where its grant or its tools cannot.
func TestALongKindsCatalogueIsShortWhereDeclarationsAreReadable(t *testing.T) {
	kinds := catalogueRegistry()
	const grant = "example.com/*"
	pad := 0
	for size := len(kindsCatalogue(kinds, []string{grant}, true)); size < catalogueFullBytes-300; size = len(kindsCatalogue(kinds, []string{grant}, true)) {
		kinds = append(kinds, catalogueKind(fmt.Sprintf("example.com/more/k%03d", pad), vocabulary.PurposeSupporting,
			"Something to keep, with what it is for and where it was found. It is one of many.",
			catalogueRef{name: "task", to: "example.com/tasks/task"}))
		pad++
	}
	// A package's name is never cut, so one of the right length fills the rest.
	end := len(kinds)
	kinds = append(kinds, catalogueKind("example.com/people/pet", "", ""), catalogueKind("example.com/z/last", "", "The last one."))
	end++
	fill := strings.Repeat("z", 1+catalogueFullBytes-len(kindsCatalogue(kinds, []string{grant}, true)))
	kinds[end] = catalogueKind("example.com/"+fill+"/last", "", "The last one.")
	// Both grants list the same kinds: core has no primary or supporting one here.
	reads := []string{grant, kindKind}
	full := kindsCatalogue(kinds, reads, true)
	if len(full) != catalogueFullBytes || full != kindsCatalogue(kinds, []string{grant}, true) || !strings.HasPrefix(full, catalogueHeader+catalogueFullLegend) {
		t.Fatalf("a list of %d bytes is not whole:\n%s", len(full), full[:900])
	}
	kinds[end] = catalogueKind("example.com/"+fill+"z/last", "", "The last one.")
	if whole := kindsCatalogue(kinds, []string{grant}, true); len(whole) != catalogueFullBytes+1 || !strings.HasPrefix(whole, catalogueHeader+catalogueFullLegend) {
		t.Fatalf("a list of %d bytes is short for an agent without the declarations", len(whole))
	}
	if whole := kindsCatalogue(kinds, reads, false); len(whole) != catalogueFullBytes+1 || !strings.HasPrefix(whole, catalogueHeader+catalogueFullLegend) {
		t.Fatalf("a list of %d bytes is short for an agent that cannot query", len(whole))
	}
	for _, reads := range [][]string{reads, {"*"}} {
		short := kindsCatalogue(kinds, reads, true)
		want := catalogueHeader + catalogueShortLegend + catalogueFooter + "\n\n```" + `
example.com/more/
- k000: Something to keep, with what it is for and where it was…
- k001: `
		if !strings.HasPrefix(short, want) {
			t.Fatalf("under %v the list starts\n%s\nwant\n%s", reads, short[:min(len(short), len(want))], want)
		}
		for _, want := range []string{
			"\nexample.com/people/\n- person: A person you know.\n- pet\n",
			"\nexample.com/tasks/\n- comment: A comment on a task.\n- project: A group of tasks.\n- task: A thing to do, e.g. a chore.\n",
		} {
			if !strings.Contains(short, want) {
				t.Fatalf("under %v the list lacks %q:\n%s", reads, want, short)
			}
		}
		if strings.Contains(short, " -> ") || strings.Count(short, "\n- ") != strings.Count(full, "\n- ") {
			t.Fatalf("the short list has references, or lost a kind:\n%s", short)
		}
	}
}

// A reference to a kind the list does not carry is left out: the agent would
// read it as absent.
func TestKindsCatalogueListsOnlyReferencesItCanFollow(t *testing.T) {
	got := kindsCatalogue(catalogueRegistry(), []string{"example.com/tasks/*"}, true)
	want := "\n- task: A thing to do, e.g. a chore. -> byRole{} project, links[] *, project\n"
	if !strings.Contains(got, want) {
		t.Fatalf("the kinds list lacks %q:\n%s", want, got)
	}
}

// Only a kind of the line's own package is written by its name: the same word
// under another authority or package is another kind, even where the property
// carries that word.
func TestKindsCatalogueShortensOnlyReferencesWithinAPackage(t *testing.T) {
	got := kindsCatalogue([]*vocabulary.Kind{
		catalogueKind("a.example.com/llm/message", "", "A's message.",
			catalogueRef{name: "agent", to: "a.example.com/llmtools/agent"},
			catalogueRef{name: "thread", to: "z.example.com/llm/thread"},
			catalogueRef{name: "threads", to: "a.example.com/llm/thread", repeated: true}),
		catalogueKind("a.example.com/llm/thread", "", "A's thread.",
			catalogueRef{name: "thread", to: "a.example.com/llm/thread", repeated: true}),
		catalogueKind("a.example.com/llmtools/agent", "", "A's agent."),
		catalogueKind("z.example.com/llm/thread", "", "Z's thread."),
	}, []string{"*"}, true)
	for _, want := range []string{
		"\n- message: A's message. -> agent a.example.com/llmtools/agent, thread z.example.com/llm/thread, threads[] thread\n",
		"\n- thread: A's thread. -> thread[]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the kinds list lacks %q:\n%s", want, got)
		}
	}
}

// An internal kind is listed where the allowlist names it, never where only a
// glob reaches it; an auth kind is never reached by a glob at all.
func TestKindsCatalogueListsInternalKindsOnlyWhenNamed(t *testing.T) {
	globbed := kindsCatalogue(catalogueRegistry(), []string{"*"}, true)
	if strings.Contains(globbed, "syncstate") || strings.Contains(globbed, "\n- token") {
		t.Fatalf("a glob listed an internal or auth kind:\n%s", globbed)
	}
	named := kindsCatalogue(catalogueRegistry(), []string{"example.com/tasks/syncstate", "example.com/people/*"}, true)
	if !strings.Contains(named, "\nexample.com/tasks/\n- syncstate (internal): Where the task sync stopped.") {
		t.Fatalf("a named internal kind is missing:\n%s", named)
	}
	if strings.Contains(named, "- task") {
		t.Fatalf("a kind outside the grant is listed:\n%s", named)
	}
	if kindsCatalogue(catalogueRegistry(), nil, true) != "" {
		t.Fatal("no reads grant rendered a kinds list")
	}
	if kindsCatalogue(catalogueRegistry(), []string{"nowhere.example.com/*"}, true) != "" {
		t.Fatal("a grant reaching no kind rendered a kinds list")
	}
}

// Two authorities may publish packages of one name: each group is headed by
// its authority and package, and the order is the full reference, so the
// bytes do not depend on the input order.
func TestKindsCatalogueKeepsAuthoritiesApart(t *testing.T) {
	kinds := []*vocabulary.Kind{
		catalogueKind("z.example.com/llm/thread", "", "Z's thread."),
		catalogueKind("a.example.com/llm/thread", "", "A's thread."),
		catalogueKind("a.example.com/llm/message", "", "A's message."),
	}
	got := kindsCatalogue(kinds, []string{"*"}, true)
	reversed := kindsCatalogue([]*vocabulary.Kind{kinds[2], kinds[1], kinds[0]}, []string{"*"}, true)
	if got != reversed {
		t.Fatal("the input order changed the bytes")
	}
	want := "\na.example.com/llm/\n- message: A's message.\n- thread: A's thread.\n\nz.example.com/llm/\n- thread: Z's thread.\n"
	if !strings.Contains(got, want) {
		t.Fatalf("groups:\n%s", got)
	}
}

func TestKindsCatalogueCutsTheDescriptionToItsFirstSentence(t *testing.T) {
	long := strings.Repeat("ü", 300) + ". Second sentence."
	got := firstSentence(long, catalogueDescriptionRunes)
	if n := len([]rune(got)); n != catalogueDescriptionRunes || !strings.HasSuffix(got, "…") {
		t.Fatalf("cut to %d runes: %q", n, got)
	}
	for in, want := range map[string]string{
		"One. Two.":                  "One.",
		"Version 1.2 is\nhere":       "Version 1.2 is here",
		"A note, e.g. a memo. Then.": "A note, e.g. a memo.",
		"Really? Yes.":               "Really?",
		"Ends with a period.":        "Ends with a period.",
		"Ünïcode. Élan follows.":     "Ünïcode.",
	} {
		if got := firstSentence(in, 120); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
	// What is cut ends where it still reads: after a clause in the second half,
	// else after a word.
	for in, want := range map[string]string{
		"A person or a company, with how to reach them.":        "A person or a company…",
		"Work in progress; somebody else may take it over.":     "Work in progress…",
		"A running task (one a worker took and still has).":     "A running task…",
		"A trip — the flights, the stays, and what to do.":      "A trip — the flights…",
		"One, two and three things in a row after each other.":  "One, two and three things in…",
		"Work to do, by whom, and when it is due at last.":      "Work to do, by whom…",
		"What came of a job, (and of others) in a week.":        "What came of a job…",
		"Exactly thirty runes, and more.":                       "Exactly thirty runes…",
		"Just thirty characters are ok.":                        "Just thirty characters are ok.",
		"Ünïcode wörds öf ä löng dëscriptiön ärë cüt äs wëll.":  "Ünïcode wörds öf ä löng…",
		"Donaudampfschifffahrtsgesellschaftskapitänsmützenband": "Donaudampfschifffahrtsgesells…",
	} {
		if got := firstSentence(in, 30); got != want {
			t.Errorf("firstSentence(%q, 30) = %q, want %q", in, got, want)
		}
	}
}

// Past the size cap the remaining kinds are listed by reference alone, primary
// kinds stay described before supporting ones, and the tail is capped too. The
// package lines count toward the cap.
func TestKindsCatalogueBoundsItsSize(t *testing.T) {
	for name, tc := range map[string]struct {
		pkg   func(i int) string
		grant string
	}{
		"one package":                   {func(int) string { return "example.com/big" }, "example.com/*"},
		"a package each":                {func(i int) string { return fmt.Sprintf("example.com/big%s%04d", strings.Repeat("w", 40), i) }, "example.com/*"},
		"one package, in short":         {func(int) string { return "example.com/big" }, "*"},
		"a package each, also in short": {func(i int) string { return fmt.Sprintf("example.com/big%s%04d", strings.Repeat("w", 40), i) }, "*"},
	} {
		t.Run(name, func(t *testing.T) {
			var kinds []*vocabulary.Kind
			for i := range 4000 {
				purpose, does := "", "Main"
				if i%2 == 1 {
					purpose, does = vocabulary.PurposeSupporting, "Helps"
				}
				kinds = append(kinds, catalogueKind(fmt.Sprintf("%s/k%04d", tc.pkg(i), i), purpose, does+strings.Repeat(" words", 30)+"."))
			}
			got := kindsCatalogue(kinds, []string{tc.grant}, true)
			if short := strings.Contains(got, catalogueShortLegend); short != (tc.grant == "*") {
				t.Fatalf("under %s the list is short: %v", tc.grant, short)
			}
			head, tail, cut := strings.Cut(got, "The list reached its size limit;")
			if !cut {
				t.Fatalf("4000 kinds did not reach the cap (%d bytes)", len(got))
			}
			if len(head) > catalogueMaxBytes+len("\n\n") || len(head) < catalogueMaxBytes-500 {
				t.Fatalf("the described part is %d bytes, want it to fill the %d cap", len(head), catalogueMaxBytes)
			}
			if len(tail) > catalogueTailBytes+200 {
				t.Fatalf("the tail is %d bytes, over the %d cap", len(tail), catalogueTailBytes)
			}
			if !strings.Contains(tail, "\n- "+tc.pkg(0)[:len("example.com/big")]) || !strings.Contains(tail, "\n- and ") {
				t.Fatal("the tail does not name kinds in full and say how many it left out")
			}
			if !strings.Contains(head, ": Main words") || strings.Contains(head, ": Helps words") {
				t.Fatal("a supporting kind is described while primary kinds fell to the tail")
			}
			if strings.Contains(tail, "words") {
				t.Fatal("a kind past the cap carries its description")
			}
		})
	}
}

func TestComposeSystemJoinsTheNonEmptyParts(t *testing.T) {
	for _, tc := range []struct {
		parts []string
		want  string
	}{
		{[]string{"P\n", "", ""}, "P\n"},
		{[]string{"P\n", "C", ""}, "P\n\nC"},
		{[]string{"P", "C", "J"}, "P\n\nC\n\nJ"},
		{[]string{"", "C", "J"}, "C\n\nJ"},
		{[]string{"", "", ""}, ""},
	} {
		if got := composeSystem(tc.parts...); got != tc.want {
			t.Errorf("composeSystem(%q) = %q, want %q", tc.parts, got, tc.want)
		}
	}
}
