package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/geoah/substrate/internal/engine"
)

func (a *app) databaseCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "database",
		Short: "Operator commands for the whole substrate database",
	}
	var apply bool
	var table string
	reclaim := &cobra.Command{
		Use:   "reclaim",
		Short: "Measure table sizes, or return unused space to the filesystem with --apply",
		Long: `Measure the tables that grow with sync, replay and compaction across all
repositories. Without --apply this only reports allocated bytes, including
indexes and TOAST. Dead row estimates cannot predict how many bytes will
come back. This command never shortens history.

With --apply, stop the server first and keep a backup. Allow room for a copy
of the largest selected table and its indexes, plus temporary files and WAL.
VACUUM FULL takes an exclusive lock and rewrites one table at a time, smallest
first. A completed table stays done even if the next fails.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("table") && table == "" {
				return fmt.Errorf("--table needs a table name")
			}
			db, err := a.controlPlane()
			if err != nil {
				return err
			}
			defer func() { _ = db.Close() }()
			tables, err := engine.ReclaimDatabase(cmd.Context(), db, table, apply, func(name string) {
				fmt.Fprintf(a.errOut, "rewriting %s\n", name)
			})
			if len(tables) == 0 {
				return err
			}
			var before, after int64
			if apply {
				fmt.Fprintf(a.out, "%-22s %15s %15s %15s\n", "TABLE", "BEFORE BYTES", "AFTER BYTES", "BYTES SAVED")
			} else {
				fmt.Fprintf(a.out, "%-22s %15s %15s %15s\n", "TABLE", "TOTAL BYTES", "INDEX BYTES", "EST. DEAD ROWS")
			}
			for _, t := range tables {
				before += t.Before
				after += t.After
				if apply {
					fmt.Fprintf(a.out, "%-22s %15d %15d %15d\n", t.Table, t.Before, t.After, t.Before-t.After)
				} else {
					fmt.Fprintf(a.out, "%-22s %15d %15d %15d\n", t.Table, t.Before, t.Indexes, t.Dead)
				}
			}
			if apply {
				fmt.Fprintf(a.out, "%-22s %15d %15d %15d\n", "completed", before, after, before-after)
			} else {
				fmt.Fprintf(a.out, "Selected tables occupy %d bytes. No changes made. Stop the server before using --apply.\n", before)
			}
			return err
		},
	}
	reclaim.Flags().BoolVar(&apply, "apply", false, "rewrite the selected tables offline with VACUUM FULL")
	reclaim.Flags().StringVar(&table, "table", "", "limit the operation to one table listed by the preview")
	cmd.AddCommand(reclaim, a.databaseCheckPythonCommand())
	return cmd
}
