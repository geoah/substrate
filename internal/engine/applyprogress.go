package engine

// WHERE A DECLARATION STANDS, for the client that waits for it. An apply
// answers at its end, which on a large repository is minutes, so what it does
// meanwhile is asked for beside it (DeclarationProgress): the step the batch
// is at, whom its transaction waits for, and the indexes the pass behind it
// has still to build (indexkeep.go). It is kept in memory, since one process
// writes a repository.

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// applying is one vocabulary batch under way.
type applying struct {
	mu      sync.Mutex
	started time.Time
	step    string
	// pid is the session of the batch's transaction, 0 before it has one.
	pid uint32
}

type applyingKey struct{}

// applyBegins notes that a batch holds the vocabulary mutex. The context it
// answers carries the note to the transaction (noteApplySession), and what it
// returns ends it.
func (ds *dataset) applyBegins(ctx context.Context) (context.Context, func()) {
	a := &applying{started: nowUTC(), step: "checking the documents"}
	ds.applying.Store(a)
	return context.WithValue(ctx, applyingKey{}, a), func() { ds.applying.Store(nil) }
}

// applyStep notes the step the batch under way is at. attrs are a log line's
// pairs; a pair is said as `key value`.
func (ds *dataset) applyStep(step string, attrs ...any) {
	a := ds.applying.Load()
	if a == nil {
		return
	}
	var said []string
	for pair := range slices.Chunk(attrs, 2) {
		if len(pair) == 2 {
			said = append(said, fmt.Sprintf("%v %v", pair[0], pair[1]))
		}
	}
	if len(said) > 0 {
		step += " (" + strings.Join(said, ", ") + ")"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.step = step
}

// noteApplySession notes the session of a vocabulary batch's transaction
// before it takes its first lock, and does nothing on any other write.
func noteApplySession(ctx context.Context, tx *sql.Tx) error {
	a, ok := ctx.Value(applyingKey{}).(*applying)
	if !ok {
		return nil
	}
	var pid int64
	if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pid = uint32(pid)
	return nil
}

// DeclarationProgress implements the read of the same name. Another
// repository's kind is never named: the indexes are built for every
// repository in one pass, and a kind's name carries its owner's.
func (ds *dataset) DeclarationProgress(ctx context.Context) (substrate.DeclarationProgress, error) {
	var out substrate.DeclarationProgress
	if a := ds.applying.Load(); a != nil {
		a.mu.Lock()
		apply, pid := &substrate.ApplyProgress{Step: a.step, StartedAt: a.started}, a.pid
		a.mu.Unlock()
		wait, err := ds.svc.sessionWait(ctx, pid)
		if err != nil {
			return out, err
		}
		if wait != nil {
			// What an apply's transaction waits for is a write's lock.
			wait.Writes = true
		}
		apply.WaitingFor = wait
		out.Apply = apply
	}
	ix, err := ds.indexProgress(ctx)
	out.Indexes = ix
	return out, err
}

// indexProgress is nil where nothing is to be built.
func (ds *dataset) indexProgress(ctx context.Context) (*substrate.IndexProgress, error) {
	declared, refused, _ := ds.declaredIndexes()
	missing, err := ds.missingIndexes(ctx, declared)
	if err != nil {
		return nil, err
	}
	ix := &substrate.IndexProgress{}
	for _, stmt := range missing {
		if f, failed := ds.svc.indexWork.failure(stmt.name); failed {
			at := f.until.UTC()
			ix.Failed = append(ix.Failed, substrate.IndexFailure{Kind: stmt.kind, Properties: stmt.properties, Reason: f.reason, RetryAt: &at})
			continue
		}
		ix.Pending++
		if !slices.Contains(ix.Kinds, stmt.kind) {
			ix.Kinds = append(ix.Kinds, stmt.kind)
		}
	}
	for _, r := range refused {
		ix.Failed = append(ix.Failed, substrate.IndexFailure{Kind: r.kind, Properties: r.properties, Reason: r.err.Error()})
	}
	step := ds.svc.indexWork.now()
	if step != nil && !step.drop {
		b := &substrate.IndexBuild{Number: step.number, Of: step.of, StartedAt: step.since.UTC()}
		if slices.ContainsFunc(declared, func(stmt indexStmt) bool { return stmt.name == step.index }) {
			b.Kind = step.kind
		}
		if b.WaitingFor, err = ds.svc.sessionWait(ctx, step.pid); err != nil {
			return nil, err
		}
		ix.Building = b
	}
	if step == nil && ix.Pending > 0 {
		// Nobody who waits for an index waits for the next pass as well.
		ds.svc.askForIndexes()
	}
	if ix.Pending == 0 && ix.Building == nil && len(ix.Failed) == 0 {
		return nil, nil
	}
	return ix, nil
}
