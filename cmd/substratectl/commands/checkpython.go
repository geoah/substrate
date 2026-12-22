package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/vocabulary"
)

func (a *app) databaseCheckPythonCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "check-python",
		Short: "Check all stored Python dependencies against this host's wheel support",
		Long: `Check each repository's live Python functions before upgrading. Run in
the target server image with its sandbox and package index access. This reads
Postgres without opening a writer or applying migrations. Each script block
gets a fresh, temporary wheel install. No function is started. A failed check
names the repository id and function and makes the command exit nonzero.

A function whose script block names a package source other than PyPI is listed
with the hosts. That is not a failure. Those are the hosts to add to
SUBSTRATE_PYTHON_PACKAGE_HOSTS before restricting where packages come from.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			db, err := a.controlPlane()
			if err != nil {
				return err
			}
			defer func() { _ = db.Close() }()
			repos, err := listRepositoryRows(cmd.Context(), db)
			if err != nil {
				return err
			}
			var checked, failed, elsewhere int
			for _, repo := range repos {
				n, failures, other, err := a.checkPython(cmd.Context(), repo.ID)
				if err != nil {
					return fmt.Errorf("check repository %s: %w", repo.ID, err)
				}
				checked += n
				failed += failures
				elsewhere += other
			}
			fmt.Fprintf(a.out, "repositories checked %d, Python environments checked %d, failures %d\n", len(repos), checked, failed)
			fmt.Fprintf(a.out, "functions that name a package source other than PyPI %d\n", elsewhere)
			if failed != 0 {
				return fmt.Errorf("wheel check failed, fix the requirements or toolchain and rerun before upgrading")
			}
			return nil
		},
	}
}

func (a *app) checkPython(ctx context.Context, repository string) (checked, failed, elsewhere int, err error) {
	db, err := a.openScoped(ctx, repository)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `
		SELECT id, props->>'source' FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND props->>'runtime' = $2
		ORDER BY id`, corePackage+"/function", vocabulary.RuntimePython)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, source string
		if err := rows.Scan(&id, &source); err != nil {
			return 0, 0, 0, err
		}
		hasBlock, err := runner.CheckPythonWheels(ctx, source)
		if ctx.Err() != nil {
			return 0, 0, 0, ctx.Err()
		}
		if !hasBlock {
			continue
		}
		checked++
		if hosts := runner.OtherPackageHosts(source); len(hosts) > 0 {
			elsewhere++
			fmt.Fprintf(a.out, "%s %s: names a package source other than PyPI: %s\n", repository, id, strings.Join(hosts, ", "))
		}
		if err != nil {
			failed++
			fmt.Fprintf(a.errOut, "%s %s: %v\n", repository, id, err)
		}
	}
	return checked, failed, elsewhere, rows.Err()
}
