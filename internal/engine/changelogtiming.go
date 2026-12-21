package engine

import (
	"log/slog"
	"runtime"
	"strings"
	"time"
)

// Report the wait separately from the time spent inside the serialized
// write. Postgres logs the slow statement of a waiter, but the holder can
// spend that whole time on many short statements.
type changelogTiming struct {
	waiting, acquired, finished time.Time
}

func (c *changelogTiming) report(log *slog.Logger, repository string) {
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
	// Resolve the operation only on the slow path. Include code names only,
	// never SQL, request parameters, record contents or a stack dump.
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
	log.Warn("substrate: slow changelog write", "repository", repository, "operation", op, "lockWait", wait, "lockHeld", held, "acquired", !c.acquired.IsZero())
}
