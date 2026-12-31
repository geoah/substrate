package commands

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/geoah/substrate/internal/substrate"
)

func (a *app) tokenCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "token",
		Short:   "Mint, list and revoke tokens",
		Aliases: []string{"tokens"},
	}
	cmd.AddCommand(a.tokenCreateCommand(), a.tokenListCommand(), a.tokenRevokeCommand())
	return cmd
}

func (a *app) tokenCreateCommand() *cobra.Command {
	var (
		label   string
		expires string
		scopes  []string
	)
	cmd := &cobra.Command{
		Use:   "create --label LABEL",
		Short: "Mint a token for a script or a device",
		Long: `Without --scope, mint a full-access token using the current context.
--expires takes a duration (720h) or an RFC3339 instant.

Repeat --scope to request access to specific kinds through browser approval.
For example, --scope 'write:~/notes/note'. Choose the lifetime during approval.
The secret is printed once.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if label == "" {
				return errors.New("a token label is required: pass --label")
			}
			if cmd.Flags().Changed("scope") {
				if cmd.Flags().Changed("expires") {
					return errors.New("choose the lifetime on the approval page when using --scope")
				}
				return a.scopedToken(cmd.Context(), label, scopes, openApproval)
			}
			expiresAt, err := parseExpiry(expires, a.now())
			if err != nil {
				return err
			}
			cl, err := a.client()
			if err != nil {
				return err
			}
			res, err := cl.mintToken(cmd.Context(), label, expiresAt)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.out, "token %s created\n", dash(firstNonEmpty(res.Token.Label, label)))
			if res.Token.ID != "" {
				fmt.Fprintf(a.out, "  id:      %s\n", res.Token.ID)
			}
			if res.Token.ExpiresAt != nil {
				fmt.Fprintf(a.out, "  expires: %s\n", res.Token.ExpiresAt.UTC().Format(time.RFC3339))
			}
			if res.Secret == "" {
				fmt.Fprintln(a.errOut, "warning: the response carried no secret")
				return nil
			}
			fmt.Fprintf(a.out, "\n  secret (shown once, stored hashed): %s\n", res.Secret)
			fmt.Fprintln(a.out, "  store it now; minting another is the only way to get one again")
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&label, "label", "", "what this token is for")
	f.StringArrayVar(&scopes, "scope", nil, "request read:<kind> or write:<kind> through browser approval (repeatable)")
	f.StringVar(&expires, "expires", "", "expiry as a duration (720h) or an RFC3339 instant")
	return cmd
}

func (a *app) tokenListCommand() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List this repository's tokens (never a secret)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, err := a.client()
			if err != nil {
				return err
			}
			tokens, err := cl.tokens(cmd.Context())
			if err != nil {
				return err
			}
			switch output {
			case "", "table":
				return printTokenTable(a.out, tokens, a.now())
			case "json":
				return printJSON(a.out, tokens)
			}
			return fmt.Errorf("unknown output format %q: use table or json", output)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output format: table|json")
	return cmd
}

func (a *app) tokenRevokeCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "revoke <id>",
		Short:   "Revoke a token by deleting its record",
		Aliases: []string{"delete"},
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.client()
			if err != nil {
				return err
			}
			if err := cl.revokeToken(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "token %s revoked\n", args[0])
			return nil
		},
	}
}

// parseExpiry reads --expires as either a duration from now or an instant.
// Both forms are useful and neither is guessable from the other, so the CLI
// takes both rather than making the caller do date arithmetic.
func parseExpiry(in string, now time.Time) (*time.Time, error) {
	if in == "" {
		return nil, nil
	}
	if d, err := time.ParseDuration(in); err == nil {
		if d <= 0 {
			return nil, fmt.Errorf("--expires %q is not in the future", in)
		}
		t := now.Add(d).UTC()
		return &t, nil
	}
	t, err := time.Parse(time.RFC3339, in)
	if err != nil {
		return nil, fmt.Errorf("--expires %q is neither a duration (720h) nor an RFC3339 instant", in)
	}
	t = t.UTC()
	return &t, nil
}

func printTokenTable(w io.Writer, tokens []substrate.TokenInfo, now time.Time) error {
	tw := newTable(w)
	fmt.Fprintln(tw, "ID\tLABEL\tCREATED\tLAST USED\tEXPIRES")
	for _, t := range tokens {
		label := t.Label
		if t.AppLocal {
			if name := scriptLabel(t.ClientID); name != "" {
				label = fmt.Sprintf("Local script %q (%s)", name, t.Label)
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			dash(t.ID), dash(label), humanAge(now, t.Created), lastUsed(now, t),
			instant(t.ExpiresAt))
	}
	return tw.Flush()
}

// lastUsed is a token's last use as an age. The server notes one use a day, so
// a use inside the last day reads as that and no finer. "never" is said only of
// a token whose uses were recorded from its mint: one from before that may have
// been used earlier, and reads as not used since the recording began. A server
// that does not record uses sends neither instant.
func lastUsed(now time.Time, t substrate.TokenInfo) string {
	switch {
	case t.LastUsedAt != nil && now.Sub(*t.LastUsedAt) < 24*time.Hour:
		return "<1d"
	case t.LastUsedAt != nil:
		return humanAge(now, *t.LastUsedAt)
	case t.UsesRecordedFrom == nil:
		return dash("")
	case !t.UsesRecordedFrom.After(t.Created):
		return "never"
	}
	return "not since " + t.UsesRecordedFrom.UTC().Format(time.DateOnly)
}

// instant renders an optional timestamp; a token without an expiry lives until
// it is deleted, and "never" says so.
func instant(t *time.Time) string {
	if t == nil {
		return "never"
	}
	return t.UTC().Format(time.RFC3339)
}
