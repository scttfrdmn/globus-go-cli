// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/term"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// stdinIsTerminal reports whether logout may prompt for confirmation. It is a
// variable so tests can force either answer.
var stdinIsTerminal = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// LogoutCmd returns the logout command.
func LogoutCmd() *cobra.Command {
	var yes, ignoreErrors bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Logout of the Globus CLI",
		Long: `Log out of the Globus CLI.

This revokes every token the CLI holds for the current profile (login tokens
and any scoped consents, such as manage_projects or collection data access)
and removes them from local storage.

Interactive sessions are asked to confirm; pass --yes to skip the prompt.
If Globus Auth cannot be reached, logout is cancelled so the tokens can still
be revoked later; pass --ignore-errors to remove them locally anyway (then
rescind them at https://auth.globus.org/consents).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes && stdinIsTerminal() {
				if !confirm(cmd.InOrStdin(), cmd.OutOrStdout(), "Are you sure you want to logout?") {
					return fmt.Errorf("aborted")
				}
			}
			return logout(cmd, ignoreErrors)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, `Automatically say "yes" to all prompts`)
	cmd.Flags().BoolVar(&ignoreErrors, "ignore-errors", false, "Ignore any errors encountered during logout")
	return cmd
}

// confirm asks a yes/no question, defaulting to no.
func confirm(in io.Reader, out io.Writer, question string) bool {
	fmt.Fprintf(out, "%s [y/N]: ", question)
	line, _ := bufio.NewReader(in).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

// logout revokes, then removes, every stored token in every token namespace
// of the current profile, resource server by resource server (as the Python
// CLI does).
func logout(cmd *cobra.Command, ignoreErrors bool) error {
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	profile := viper.GetString("profile")

	namespaces, err := globusauth.TokenNamespaces(profile)
	if err != nil {
		return err
	}

	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return fmt.Errorf("failed to load client configuration: %w", err)
	}
	clientID := clientCfg.ClientID
	if clientID == "" {
		clientID = globusauth.DefaultClientID
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	removed := 0
	for _, ns := range namespaces {
		store, err := globusauth.NamespaceStore(profile, ns)
		if err != nil {
			return err
		}
		tokens, err := store.GetAll()
		if err != nil {
			return fmt.Errorf("cannot read tokens: %w", err)
		}
		for _, td := range tokens {
			for _, tok := range []struct{ kind, value string }{
				{"access", td.AccessToken}, {"refresh", td.RefreshToken},
			} {
				if tok.value == "" {
					continue
				}
				rerr := globusauth.RevokeToken(ctx, clientID, clientCfg.ClientSecret, tok.value)
				switch {
				case rerr == nil:
				case globusauth.IsNetworkError(rerr) && !ignoreErrors:
					return fmt.Errorf("failed to reach Globus to revoke tokens; because they cannot be revoked, logout is cancelled (retry, or pass --ignore-errors): %w", rerr)
				default:
					fmt.Fprintf(errOut, "Warning: failed to revoke %s token for %s: %v\n", tok.kind, td.ResourceServer, rerr)
				}
			}
			if err := store.Remove(td.ResourceServer); err != nil {
				return fmt.Errorf("failed to remove stored tokens for %s: %w", td.ResourceServer, err)
			}
			removed++
		}
	}

	if removed == 0 {
		fmt.Fprintln(out, "No stored credentials; already logged out.")
		return nil
	}
	if profile == "" {
		profile = "default"
	}
	fmt.Fprintf(out, "Logged out of profile %q: revoked and removed tokens for %d resource server(s).\n", profile, removed)
	return nil
}
