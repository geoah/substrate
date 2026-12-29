package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/vocabulary"
)

func TestWhichDeclaredIndexesExist(t *testing.T) {
	t.Parallel()
	limits := indexLimits{build: 2000, drop: 1000}
	const plant, seed = "~/garden/plant", "~/garden/seed"
	const ada, ben = "ada.example.com", "ben.example.com"
	index := func(kind, property string, by ...string) wantedIndex {
		return wantedIndex{by: by, indexStmt: indexStmt{
			kind: kind, name: "idx_" + derivedID(kind, property), on: " ON records (" + property + ") WHERE kind = '" + kind + "'",
		}}
	}
	stands := func(ix wantedIndex, name string) standingIndex {
		return standingIndex{name: name, on: ix.on, kind: ix.kind, valid: true}
	}
	byName, byBed, seeds := index(plant, "name", ada), index(plant, "bed", ada), index(seed, "name")
	invalid := stands(byName, byName.name)
	invalid.valid = false
	plants := func(n int) map[holding]int { return map[holding]int{{ada, plant}: n} }

	for _, tc := range []struct {
		name     string
		wanted   []wantedIndex
		standing []standingIndex
		held     map[holding]int
		resting  string
		partly   bool // some declarations could not be read
		build    []wantedIndex
		drop     []string
	}{
		{name: "a kind below the build limit gets none", wanted: []wantedIndex{byName}, held: plants(1999)},
		{name: "a kind at the limit gets all it declares", wanted: []wantedIndex{byName, byBed}, held: plants(2000), build: []wantedIndex{byName, byBed}},
		{
			name: "between the limits what stands stays", wanted: []wantedIndex{byName, byBed}, held: plants(1000),
			standing: []standingIndex{stands(byName, byName.name)},
		},
		{
			name: "below the drop limit it goes", wanted: []wantedIndex{byName}, held: plants(999),
			standing: []standingIndex{stands(byName, byName.name)}, drop: []string{byName.name},
		},
		{
			name: "the records of a repository that declares another index do not count", held: plants(2000),
			wanted: []wantedIndex{byName, index(plant, "email", ben)}, build: []wantedIndex{byName},
		},
		{
			name: "nor keep that index", held: plants(2000), wanted: []wantedIndex{index(plant, "email", ben)},
			standing: []standingIndex{stands(index(plant, "email"), "idx_email")}, drop: []string{"idx_email"},
		},
		{
			name: "one an older release named by its place is not built again", wanted: []wantedIndex{byName}, held: plants(2000),
			standing: []standingIndex{stands(byName, "idx_byplace")},
		},
		{
			name: "the second of one definition goes", wanted: []wantedIndex{byName}, held: plants(2000),
			standing: []standingIndex{stands(byName, "idx_first"), stands(byName, "idx_second")}, drop: []string{"idx_second"},
		},
		{
			name: "one nobody declares goes", wanted: []wantedIndex{byName}, held: map[holding]int{{ada, plant}: 2000, {ada, seed}: 2000},
			standing: []standingIndex{stands(byName, byName.name), stands(seeds, "idx_seed")}, drop: []string{"idx_seed"},
		},
		{
			name: "and stays while a declaration that may ask for it was not read", wanted: []wantedIndex{byName}, partly: true,
			held:     map[holding]int{{ada, plant}: 2000, {ben, seed}: 2000},
			standing: []standingIndex{stands(byName, byName.name), stands(seeds, "idx_seed")},
		},
		{
			name: "an invalid one is replaced by its build and not dropped after it", wanted: []wantedIndex{byName}, held: plants(2000),
			standing: []standingIndex{invalid}, build: []wantedIndex{byName},
		},
		{
			name: "an invalid one whose build failed lately goes", wanted: []wantedIndex{byName, byBed}, held: plants(2000), resting: byName.name,
			standing: []standingIndex{invalid}, build: []wantedIndex{byBed}, drop: []string{byName.name},
		},
		{
			name: "one that names no definition goes", held: plants(2000),
			standing: []standingIndex{{name: "idx_left_new", valid: true}}, partly: true, drop: []string{"idx_left_new"},
		},
	} {
		plan := limits.decide(tc.wanted, tc.standing, tc.held, map[string]bool{tc.resting: true}, !tc.partly)
		var build, wantBuild, drop []string
		for _, stmt := range plan.build {
			build = append(build, stmt.name)
		}
		for _, ix := range tc.build {
			wantBuild = append(wantBuild, ix.name)
		}
		for _, ix := range plan.drop {
			drop = append(drop, ix.name)
		}
		if !slices.Equal(build, wantBuild) || !slices.Equal(drop, tc.drop) {
			t.Errorf("%s: builds %v and drops %v, want %v and %v", tc.name, build, drop, wantBuild, tc.drop)
		}
	}
}

// An entry no index can be built for costs its own index alone.
func TestAnIndexThatCannotBeRenderedKeepsNoOtherBack(t *testing.T) {
	t.Parallel()
	kind := &vocabulary.Kind{Identity: "~/garden/plant", Props: map[string]*vocabulary.Property{"height": {Datatype: vocabulary.DatatypeQuantity}}}
	most := make([]string, maxIndexProperties)
	for i := range most {
		most[i] = fmt.Sprintf("p%d", i)
	}
	kind.Indices = [][]string{{"height"}, append(slices.Clone(most), "name"), most, {"name", "bed"}}
	stmts, refused := indexStatements([]*vocabulary.Kind{kind})
	if len(stmts) != 2 || stmts[0].properties != strings.Join(most, ", ") || stmts[1].properties != "name, bed" {
		t.Fatalf("rendered %+v, want the index over %d properties and the one on name and bed", stmts, maxIndexProperties)
	}
	if len(refused) != 2 || refused[0].properties != "height" || !strings.Contains(refused[1].err.Error(), "names 32 properties") {
		t.Fatalf("refused %+v", refused)
	}
}

// A build that failed is tried again after a pause that doubles, and one that
// worked starts over.
func TestAFailedBuildRestsLongerEachTime(t *testing.T) {
	t.Parallel()
	w := newIndexWork()
	for _, want := range []time.Duration{2 * time.Hour, 4 * time.Hour, indexRetryMax, indexRetryMax} {
		if f := w.fail("idx_a", "no space left on device", 2*time.Hour); f.pause != want {
			t.Fatalf("the pause is %s, want %s", f.pause, want)
		}
	}
	if resting := w.resting(); !resting["idx_a"] || resting["idx_b"] {
		t.Fatalf("resting: %v", resting)
	}
	w.built("idx_a")
	if f := w.fail("idx_a", "no space left on device", 0); f.pause != 0 || w.resting()["idx_a"] {
		t.Fatalf("after a build that worked the pause is %s", f.pause)
	}
}
