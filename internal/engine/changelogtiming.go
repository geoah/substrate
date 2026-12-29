package engine

import (
	"cmp"
	"log/slog"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// Report the wait separately from the time spent inside the serialized
// write. Postgres logs the slow statement of a waiter, but the holder can
// spend that whole time on many short statements.
type changelogTiming struct {
	waiting, acquired, finished time.Time
}

func (c *changelogTiming) report(log *slog.Logger, repository string, t *txn) {
	if c.waiting.IsZero() {
		return
	}
	end := c.finished
	if end.IsZero() {
		end = time.Now()
	}
	wait, held := end.Sub(c.waiting), time.Duration(0)
	if !c.acquired.IsZero() {
		wait = c.acquired.Sub(c.waiting)
		held = end.Sub(c.acquired)
	}
	if wait < time.Second && held < time.Second {
		return
	}
	// Resolve the operation and its work only on the slow path. Include code
	// names, declared kinds and sizes only, never SQL, request parameters,
	// record ids or contents, or a stack dump.
	var pcs [16]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	op := "unknown"
	for {
		f, more := frames.Next()
		_, name, ok := strings.Cut(f.Function, "/internal/engine.")
		if ok && !strings.HasPrefix(name, "(*dataset).inTx") && !strings.HasPrefix(name, "(*dataset).runRecordTx") && !strings.HasPrefix(name, "(*dataset).withCompactionTx") {
			op = name
			break
		}
		if !more {
			break
		}
	}
	attrs := []any{"repository", repository, "operation", op, "lockWait", wait, "lockHeld", held, "acquired", !c.acquired.IsZero()}
	log.Warn("substrate: slow changelog write", append(attrs, t.workAttrs()...)...)
}

// workAttrs says whose work the transaction did and how much of it: the
// function most of its effects are of (one a body called writes in the
// caller's list), the trigger's source or the request's route behind it, the kinds
// it wrote, and the effects, entries and payload bytes. A part it does not
// have is left out.
func (t *txn) workAttrs() []any {
	if t == nil {
		return nil
	}
	var attrs []any
	kinds, functions := map[string]int{}, map[string]int{}
	effects, bytes := 0, 0
	for _, list := range t.applied {
		effects += len(list)
		for _, ef := range list {
			kinds[ef.Type]++
			if ef.by != nil {
				functions[ef.by.Identity()]++
			}
		}
	}
	for _, e := range t.pending {
		kinds[e.Kind]++
		bytes += len(e.PayloadText)
	}
	for _, name := range [][2]string{
		{"function", mostOf(functions, 1)}, {"trigger", t.trigger}, {"route", substrate.RouteFrom(t.ctx)}, {"kinds", mostOf(kinds, 5)},
	} {
		if name[1] != "" {
			attrs = append(attrs, name[0], name[1])
		}
	}
	return append(attrs, "effects", effects, "entries", len(t.pending), "bytes", bytes)
}

// mostOf names what was counted most, limit names at most and how many more
// there are.
func mostOf(counts map[string]int, limit int) string {
	names := sortedKeys(counts)
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(counts[b], counts[a]) })
	if more := len(names) - limit; more > 0 {
		names = append(names[:limit], strconv.Itoa(more)+" more")
	}
	return strings.Join(names, ", ")
}
