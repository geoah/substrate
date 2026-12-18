package commands

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/geoah/substrate/internal/substrate"
)

// bundlePath is /api/v1/substrate.reamde.dev/core/bundle/{segments…} — a
// bundle record and the sub-resources hanging off it (decision 0033).
func bundlePath(segments ...string) string {
	return recordPath(corePackage, "bundle", segments...)
}

// patchBundleState PATCHes the bundle record with one runtime-state transition
// (disabled/uninstalled/purging), the shape the lifecycle takes now that it is
// record state, not a verb.
func (a *app) patchBundleState(cmd *cobra.Command, id, prop string, value, out any) error {
	cl, err := a.client()
	if err != nil {
		return err
	}
	body := map[string]any{"properties": map[string]any{prop: value}}
	return cl.do(cmd.Context(), http.MethodPatch, bundlePath(id), nil, body, out)
}

func (a *app) bundleCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "bundle",
		Short:   "Inspect and drive installed bundles",
		Aliases: []string{"bundles"},
		Long: `Bundles are the install unit: one atomic apply of a whole closure (kinds,
traits, mappings, functions, agents) under an owned authority. Lifecycle is
three verbs, walked in order — disable stops execution reversibly and keeps
the data and vocabulary; purge is the explicit, separately confirmed deletion of
the authority's data through the finalizer flow (refused while running, so
disable first); uninstall tears down the vocabulary and callables (refused while
data lives, so purge first). Install and upgrade are ` + "`substratectl apply`" + ` of the
closure. connect starts the host OAuth flow for an account record.`,
	}
	cmd.AddCommand(
		a.bundleListCommand(),
		a.bundleStatusCommand(),
		a.bundleDisableCommand("disable", true, "Stop a bundle's execution (reversible): triggers pause, functions refuse, accounts freeze"),
		a.bundleDisableCommand("enable", false, "Reverse a disable; backlogged triggers resume from their cursors"),
		a.bundleUninstallCommand(),
		a.bundlePurgeCommand(),
		a.bundleConnectCommand(),
	)
	return cmd
}

func (a *app) bundleListCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Every installed bundle's lifecycle, configuration state and counts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, err := a.client()
			if err != nil {
				return err
			}
			var res substrate.OperationalList[substrate.BundleStatus]
			if err := cl.do(cmd.Context(), http.MethodGet, bundlePath("status"), nil, nil, &res); err != nil {
				return err
			}
			err = printList(a, output, res.Items, func() error {
				tw := newTable(a.out)
				fmt.Fprintln(tw, "ID\tINSTALLED\tENABLED\tSETUP\tACCOUNTS\tFUNCTIONS\tKINDS\tRECORDS")
				for _, b := range res.Items {
					fmt.Fprintf(tw, "%s\t%t\t%t\t%s\t%d\t%d\t%d\t%d\n",
						b.ID, b.Installed, b.Enabled, setupSummary(b), b.Accounts, b.Functions, b.Kinds, b.LiveRecords)
				}
				return tw.Flush()
			})
			if err != nil {
				return err
			}
			// A reason is a sentence, too long for a column, so each
			// quarantined bundle gets its own line under the table. Under -o
			// json or yaml the lines go to stderr, so stdout stays one
			// document.
			notes := a.out
			if output == "json" || output == "yaml" {
				notes = a.errOut
			}
			for _, b := range res.Items {
				if b.Quarantined {
					fmt.Fprintf(notes, "quarantined: %s: %s\n", b.ID, b.QuarantineReason)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output format: table|json|yaml")
	return cmd
}

func (a *app) bundleStatusCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "status <id>",
		Short: "One bundle's computed runtime state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.client()
			if err != nil {
				return err
			}
			var st substrate.BundleStatus
			if err := cl.do(cmd.Context(), http.MethodGet, bundlePath(args[0], "status"), nil, nil, &st); err != nil {
				return err
			}
			return printAs(a, output, st, func() error {
				printBundleStatus(a, st)
				return nil
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output format: json|yaml, one object (default: one field per line)")
	return cmd
}

func printBundleStatus(a *app, st substrate.BundleStatus) {
	fmt.Fprintf(a.out, "bundle:      %s\n", st.ID)
	fmt.Fprintf(a.out, "installed:   %t\n", st.Installed)
	fmt.Fprintf(a.out, "enabled:     %t\n", st.Enabled)
	if st.Quarantined {
		fmt.Fprintf(a.out, "quarantined: %s — re-install the bundle to clear it\n", st.QuarantineReason)
	}
	for _, in := range st.Inputs {
		if in.Record != "" {
			fmt.Fprintf(a.out, "input:       %s → %s/%s (%s)\n", in.Name, in.Kind, in.Record, in.Via)
		} else {
			fmt.Fprintf(a.out, "input:       %s (%s) unresolved\n", in.Name, in.Kind)
		}
	}
	for _, s := range st.Setup {
		fmt.Fprintf(a.out, "setup:       [%s] %s\n", s.Code, s.Message)
	}
	fmt.Fprintf(a.out, "accounts:    %d\n", st.Accounts)
	fmt.Fprintf(a.out, "functions:   %d\n", st.Functions)
	fmt.Fprintf(a.out, "kinds:       %d\n", st.Kinds)
	fmt.Fprintf(a.out, "records:    %d\n", st.LiveRecords)
}

// setupSummary compresses a status's setup list for the table: "ready", or
// the item count.
func setupSummary(st substrate.BundleStatus) string {
	if len(st.Setup) == 0 {
		return "ready"
	}
	return fmt.Sprintf("%d steps", len(st.Setup))
}

// bundleDisableCommand PATCHes the bundle record's `disabled` state: enable and
// disable are the two directions of one transition (decision 0033).
func (a *app) bundleDisableCommand(verb string, disabled bool, short string) *cobra.Command {
	return &cobra.Command{
		Use:   verb + " <id>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var st substrate.BundleStatus
			if err := a.patchBundleState(cmd, args[0], "disabled", disabled, &st); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "bundle %s: %s applied\n", args[0], verb)
			printBundleStatus(a, st)
			return nil
		},
	}
}

// bundleUninstallCommand PATCHes the `uninstalled` state: uninstall tears the
// bundle row down, so there is no status to decode — the server acks.
func (a *app) bundleUninstallCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall <id>",
		Short: "Tear down the vocabulary, callables and runtime registration; refused while live data remains (purge first)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res struct {
				Uninstalled bool `json:"uninstalled"`
			}
			if err := a.patchBundleState(cmd, args[0], "uninstalled", true, &res); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "bundle %s: uninstalled\n", args[0])
			return nil
		},
	}
}

func (a *app) bundlePurgeCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "purge <id>",
		Short: "DELETE the bundle's package data (soft delete + finalizers + GC); requires --yes",
		Long: `Purge tombstones every live data record in the bundle's owned package. It runs
BEFORE uninstall — uninstall is refused while data lives — and is separately
confirmed with --yes, refused while the bundle is still running (disable it
first). Provider tokens are revoked through the finalizer flow before GC
collects.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes {
				return fmt.Errorf("purge deletes data — confirm with --yes")
			}
			var res struct {
				Purged int `json:"purged"`
			}
			if err := a.patchBundleState(cmd, args[0], "purging", true, &res); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "bundle %s: %d records tombstoned (finalizers and GC take it from here)\n", args[0], res.Purged)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm the deletion")
	return cmd
}

func (a *app) bundleConnectCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "connect <authority>/<package>/<kind>/<id>",
		Short: "Print a browser pairing link for one account",
		Long: `Open the printed link in a browser and sign in as the same person to the same
repository. Pair the browser, approve at the provider and confirm the connection
within 15 minutes. The account is named in full, <authority>/<package>/<kind>/<id>, the
record path ` + "`substratectl get`" + ` prints. A bare id is refused, and the
refusal lists every account the repository holds under it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.client()
			if err != nil {
				return err
			}
			var res struct {
				URL string `json:"url"`
			}
			body := map[string]any{"record": args[0]}
			if err := cl.do(cmd.Context(), http.MethodPost, pathOAuthStart, url.Values{"pair": {"1"}}, body, &res); err != nil {
				return err
			}
			u, err := url.Parse(res.URL)
			if err != nil || !strings.HasPrefix(u.Path, "/connect/pair-") || !strings.HasPrefix(res.URL, cl.server+"/connect/pair-") {
				return fmt.Errorf("expected a pairing link on this server, check the callback host and upgrade the server")
			}
			fmt.Fprintln(a.out, res.URL)
			return nil
		},
	}
}
