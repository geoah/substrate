package commands

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/geoah/substrate/internal/substrate"
)

// pathVocabularyProgress is what the server does about the repository's
// declarations now: the apply under way and the indexes still to be built.
const pathVocabularyProgress = apiPrefix + "/vocabulary/progress"

// progressEvery is how often a request the server may hold for minutes says
// that it is still in flight. The server admits a batch in one transaction and
// answers only at its end, which on a large repository is minutes (issue 720).
const progressEvery = 10 * time.Second

// whileWaiting runs call and, until it returns, prints what is in flight, how
// long it has taken and what the server says it is at to errOut once per
// progressEvery. The lines go to stderr and never to stdout, so a script
// reading the summary reads what it always did, and none prints when the
// answer comes inside one interval. The printer has stopped by the time
// whileWaiting returns, so no progress line lands after the summary.
func (a *app) whileWaiting(ctx context.Context, cl *client, what string, call func() error) error {
	if a.progressEvery <= 0 {
		return call()
	}
	started := a.now()
	asking, stop := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(a.progressEvery)
		defer tick.Stop()
		for {
			select {
			case <-asking.Done():
				return
			case <-tick.C:
			}
			line := fmt.Sprintf("%s, %s elapsed", what, a.now().Sub(started).Round(time.Second))
			if p, err := cl.declarationProgress(asking); err == nil && p.Apply != nil {
				line += ": " + p.Apply.Step + a.waitingFor(p.Apply.WaitingFor)
			}
			if asking.Err() != nil {
				return
			}
			fmt.Fprintln(a.errOut, line)
		}
	}()
	err := call()
	stop()
	<-stopped
	return err
}

// declarationProgress asks where the server is. A server of an earlier
// release does not serve it, and its error leaves the line as it was.
func (c *client) declarationProgress(ctx context.Context) (substrate.DeclarationProgress, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out substrate.DeclarationProgress
	err := c.do(ctx, http.MethodGet, pathVocabularyProgress, nil, nil, &out)
	return out, err
}

// waitingFor says whom the server waits for, after a comma, or nothing.
func (a *app) waitingFor(w *substrate.SessionWait) string {
	if w == nil {
		return ""
	}
	said := ", waiting for a read"
	if w.Writes {
		said = ", waiting for a write"
	}
	if w.Since != nil {
		said += " that started " + humanAge(a.now(), *w.Since) + " ago"
	}
	if w.Application != "" {
		said += " (" + w.Application + ")"
	}
	return said
}

// sayIndexesPending says after an apply that the server still builds indexes
// for the repository's kinds, and which it could not build. The apply is done
// either way.
func (a *app) sayIndexesPending(ctx context.Context, cl *client) {
	p, err := cl.declarationProgress(ctx)
	if err != nil || p.Indexes == nil {
		return
	}
	if p.Indexes.Pending > 0 {
		fmt.Fprintf(a.errOut, "the server builds %s for %s in the background, and reads that would use one are slower until it is done: see substratectl indexes --wait\n",
			countOfIndexes(p.Indexes.Pending), strings.Join(p.Indexes.Kinds, ", "))
	}
	for _, f := range p.Indexes.Failed {
		fmt.Fprintln(a.errOut, indexFailureLine(f))
	}
}

// indexFailureLine says which index the server could not build, and why.
func indexFailureLine(f substrate.IndexFailure) string {
	line := fmt.Sprintf("the index on %s of %s could not be built: %s", f.Properties, f.Kind, f.Reason)
	if f.RetryAt != nil {
		line += " (next try at " + f.RetryAt.Format(time.RFC3339) + ")"
	}
	return line
}

func countOfIndexes(n int) string {
	if n == 1 {
		return "1 index"
	}
	return fmt.Sprintf("%d indexes", n)
}

func (a *app) indexesCommand() *cobra.Command {
	var wait bool
	cmd := &cobra.Command{
		Use:   "indexes",
		Short: "Show the indexes the server still builds for this repository's kinds",
		Long: `An index a declaration asks for is built in the background once the kind
holds enough records to have use for one, and a read answers the same
without it, slower. indexes says how many are left, which one is being
built, and whom the build waits for: a build waits for every transaction
that was open when it began, a long read or a dump included. An index the
server could not build is named with the reason, and keeps no other back.

--wait prints that until none is left to build, and fails where one could not
be built.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, err := a.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			for {
				p, err := cl.declarationProgress(ctx)
				if err != nil {
					return err
				}
				ix := p.Indexes
				if line := a.indexesLine(ix); line != "" {
					fmt.Fprintln(a.out, line)
				}
				if ix == nil {
					return nil
				}
				if wait && ix.Pending > 0 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(a.progressEvery):
					}
					continue
				}
				for _, f := range ix.Failed {
					fmt.Fprintln(a.out, indexFailureLine(f))
				}
				if n := len(ix.Failed); wait && n > 0 {
					return fmt.Errorf("%s could not be built", countOfIndexes(n))
				}
				return nil
			}
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "keep printing until no index of this repository's kinds is left to build")
	return cmd
}

// indexesLine is where the index work stands, in one line: empty where all
// that is missing could not be built.
func (a *app) indexesLine(p *substrate.IndexProgress) string {
	if p == nil {
		return "every index this repository's kinds have use for is built"
	}
	var said []string
	if b := p.Building; b != nil {
		line := fmt.Sprintf("building index %d of %d", b.Number, b.Of)
		if b.Kind != "" {
			line += " for " + b.Kind
		}
		said = append(said, line+", "+humanAge(a.now(), b.StartedAt)+" elapsed"+a.waitingFor(b.WaitingFor))
	}
	if p.Pending > 0 {
		said = append(said, fmt.Sprintf("%s left to build for %s", countOfIndexes(p.Pending), strings.Join(p.Kinds, ", ")))
	}
	return strings.Join(said, "; ")
}
