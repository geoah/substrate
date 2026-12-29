package engine

import (
	"slices"
	"strings"
	"testing"
)

func TestWhichDeclaredIndexesExist(t *testing.T) {
	t.Parallel()
	limits := indexLimits{build: 2000, drop: 1000}
	stmt := func(kind, property string) indexStmt {
		return indexStmt{kind: kind, name: "idx_" + derivedID(kind, property), on: " ON records (" + property + ") WHERE kind = '" + kind + "'"}
	}
	stands := func(s indexStmt, name string) standingIndex {
		return standingIndex{name: name, on: s.on, kind: s.kind, valid: true}
	}
	const plant, seed, thread = "example.com/garden/plant", "example.com/garden/seed", "substrate.reamde.dev/llm/thread"
	byName, byBed := stmt(plant, "name"), stmt(plant, "bed")
	invalid := stands(byName, "idx_invalid")
	invalid.valid = false

	for _, tc := range []struct {
		name     string
		stmts    []indexStmt
		standing []standingIndex
		rows     map[string]int
		partly   bool // some declarations could not be read
		build    []indexStmt
		drop     []string
	}{
		{name: "a kind below the build limit gets none", stmts: []indexStmt{byName}, rows: map[string]int{plant: 1999}},
		{name: "a kind at the limit gets all it declares", stmts: []indexStmt{byName, byBed}, rows: map[string]int{plant: 2000}, build: []indexStmt{byName, byBed}},
		{
			name: "between the limits what stands stays", stmts: []indexStmt{byName, byBed}, rows: map[string]int{plant: 1000},
			standing: []standingIndex{stands(byName, byName.name)},
		},
		{
			name: "below the drop limit it goes", stmts: []indexStmt{byName}, rows: map[string]int{plant: 999},
			standing: []standingIndex{stands(byName, byName.name)}, drop: []string{byName.name},
		},
		{
			name: "that of a shipped kind stays, and none is built", stmts: []indexStmt{stmt(thread, "name"), stmt(thread, "agent")},
			standing: []standingIndex{stands(stmt(thread, "name"), "idx_thread")},
		},
		{
			name: "one an older release named by its place is not built again", stmts: []indexStmt{byName}, rows: map[string]int{plant: 2000},
			standing: []standingIndex{stands(byName, "idx_byplace")},
		},
		{
			name: "the second of one definition goes", stmts: []indexStmt{byName}, rows: map[string]int{plant: 2000},
			standing: []standingIndex{stands(byName, "idx_first"), stands(byName, "idx_second")}, drop: []string{"idx_second"},
		},
		{
			name: "one nobody declares goes", stmts: []indexStmt{byName}, rows: map[string]int{plant: 2000, seed: 2000},
			standing: []standingIndex{stands(byName, byName.name), stands(stmt(seed, "name"), "idx_seed")}, drop: []string{"idx_seed"},
		},
		{
			name: "and stays while a declaration that may ask for it was not read", stmts: []indexStmt{byName}, partly: true,
			rows:     map[string]int{plant: 2000, seed: 2000},
			standing: []standingIndex{stands(byName, byName.name), stands(stmt(seed, "name"), "idx_seed")},
		},
		{
			name: "an invalid one goes and is built", stmts: []indexStmt{byName}, rows: map[string]int{plant: 2000},
			standing: []standingIndex{invalid}, build: []indexStmt{byName}, drop: []string{"idx_invalid"},
		},
		{
			name: "one that names no definition goes", rows: map[string]int{plant: 2000},
			standing: []standingIndex{{name: "idx_left_new", valid: true}}, partly: true, drop: []string{"idx_left_new"},
		},
	} {
		plan := limits.decide(tc.stmts, tc.standing, tc.rows, map[string]bool{thread: true}, !tc.partly)
		var drop []string
		for _, ix := range plan.drop {
			drop = append(drop, ix.name)
		}
		if !slices.Equal(plan.build, tc.build) || !slices.Equal(drop, tc.drop) {
			t.Errorf("%s: builds %v and drops %s, want %v and %s", tc.name, plan.build, strings.Join(drop, ","), tc.build, strings.Join(tc.drop, ","))
		}
	}
}
