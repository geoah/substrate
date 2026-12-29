package engine

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// StatementGate is a tracer (WithTestQueryTracer) that holds every statement
// with its text in it until the gate is opened, or the statement given up.
type StatementGate struct {
	text    string
	reached chan struct{}
	open    chan struct{}
}

func NewStatementGate(text string) *StatementGate {
	return &StatementGate{text: text, reached: make(chan struct{}, 64), open: make(chan struct{})}
}

// Wait returns once a statement was held, or ctx is done.
func (g *StatementGate) Wait(ctx context.Context) {
	select {
	case <-g.reached:
		g.reached <- struct{}{}
	case <-ctx.Done():
	}
}

// Held is how many statements got to the gate.
func (g *StatementGate) Held() int { return len(g.reached) }

func (g *StatementGate) Open() { close(g.open) }

func (g *StatementGate) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, g.text) {
		g.reached <- struct{}{}
		select {
		case <-g.open:
		case <-ctx.Done():
		}
	}
	return ctx
}

func (*StatementGate) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
