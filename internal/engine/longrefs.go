package engine

import (
	"maps"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/vocabulary"
)

// longRefEntries is how many entries a repeated reference may hold before a
// write that adds to it is reported. The list is written whole for each entry
// it gains (decision 0900), so a kind whose lists pass it wants the reference
// the other way around: on the records the list names.
const longRefEntries = 1000

// longRefEvery is how often one record's list is reported while it is written.
const longRefEvery = 24 * time.Hour

// longRefs is when each long repeated reference was last reported by this
// process.
type longRefs struct {
	mu   sync.Mutex
	last map[[3]string]time.Time
}

// due reports whether the list is to be reported now, and notes that it was.
func (l *longRefs) due(ref eref, property string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := [3]string{ref.Kind, ref.ID, property}
	if at, seen := l.last[key]; seen && now.Sub(at) < longRefEvery {
		return false
	}
	if l.last == nil {
		l.last = map[[3]string]time.Time{}
	}
	maps.DeleteFunc(l.last, func(_ [3]string, at time.Time) bool { return now.Sub(at) >= longRefEvery })
	l.last[key] = now
	return true
}

// noteLongRefs reports, once the write is committed, each reference it wrote
// more than longRefEntries times in one property, a reference inside an
// object or a list of them by its dotted path. The line names the kind and
// the path, which a declaration's author can act on, and no record.
func (t *txn) noteLongRefs(ref eref, name string, p *vocabulary.Property, value any) {
	if !holdsReference(p) {
		return
	}
	entries := map[string]int{}
	eachReference(p, value, name, func(_ *vocabulary.Property, _ any, path string) { entries[path]++ })
	for _, path := range sortedKeys(entries) {
		n := entries[path]
		if n <= longRefEntries {
			continue
		}
		t.afterCommit = append(t.afterCommit, func() {
			if t.ds.longRefs.due(ref, path, t.now) {
				t.ds.svc.log.Warn("substrate: long repeated reference", "repository", t.ds.scope.Repository,
					"kind", ref.Kind, "property", path, "entries", n)
			}
		})
	}
}
