package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func (a *app) repositoryReindexCommand() *cobra.Command {
	var observed, references bool
	var only []string
	cmd := &cobra.Command{
		Use:   "reindex <repository> --observed | --references [--kind <kind>]...",
		Short: "Queue the background re-derivation of a repository's observed or reference index",
		Long: `Queue records for the background pass that derives one of their indexes
again.

--observed queues every record of every kind that binds the observed trait:
the segments, the rollup rows in every tier the metrics name, and the latest
rows. Aggregate reads over the queued kinds are refused as unavailable (503,
Retry-After) until the pass has finished.

--references queues every record of every kind that declares a reference: what
a filter on a reference and a read of the records that point at one are
answered from. Until the pass has finished, a filter on a property of the
queued kinds reads the records themselves, slower and complete, and a
"referencing" filter leaves out the records the pass has not reached.

--kind queues only that kind, or every kind below a package or a publisher:
--kind providers.substrate.reamde.dev/slack. Queue no more than the fault
touched. While the kind of the chat messages is queued, the end of every agent
run reads all of them, and every other write waits for it.

An index is derived from the records and never read by verify or the export,
so this changes no record and appends nothing to the changelog. It is the
repair for an index a fault left behind its records, short of a rebuild,
which replays the whole changelog. The server logs its progress as it does
for a reshaped kind.

STOP THE SERVER FIRST. The command opens the repository as its changelog
writer, and a running server holds that lock; it refuses rather than queue
work that server would not see before its next restart. The pass starts here
and stops when the command exits; the server resumes it at its next start.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if observed == references {
				return errors.New("name one index to re-derive: --observed or --references")
			}
			svc, err := a.openEngineExclusive(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = svc.Close() }()
			index, queue, meanwhile := "observed", svc.ReindexObserved, "aggregate reads over these kinds answer 503"
			if references {
				index, queue, meanwhile = "reference", svc.ReindexReferences, "filters on the references of these kinds are slow, and \"referencing\" filters incomplete,"
			}
			report, err := queue(cmd.Context(), args[0], only...)
			if err != nil {
				return lockHint(err)
			}
			if len(report.Kinds) == 0 {
				fmt.Fprintf(a.out, "repository %s holds no record of the %s index; nothing queued\n", report.Repository, index)
				return nil
			}
			fmt.Fprintf(a.out, "repository %s: %s index queued for re-derivation\n", report.Repository, index)
			fmt.Fprintf(a.out, "  kinds:   %s\n", strings.Join(report.Kinds, ", "))
			fmt.Fprintf(a.out, "  records: %d\n", report.Records)
			fmt.Fprintf(a.out, "the server re-derives them in the background at its next start; %s until it finishes\n", meanwhile)
			return nil
		},
	}
	cmd.Flags().BoolVar(&observed, "observed", false, "re-derive the observed index (segments, rollups and latest rows)")
	cmd.Flags().BoolVar(&references, "references", false, "re-derive the reference index (which record points at which)")
	cmd.Flags().StringArrayVar(&only, "kind", nil, "queue only this kind, or the kinds below this package or publisher (repeatable)")
	return cmd
}
