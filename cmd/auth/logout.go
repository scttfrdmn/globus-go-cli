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
	var yes, ignoreErrors, deleteClient bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Logout of the Globus CLI",
		Long: `Log out of the Globus CLI.

This revokes every token the CLI holds for the current profile (login tokens,
including those 'login --gcs' and 'login --flow' add, and any scoped
consents, such as manage_projects or collection data access), each as the
client it was issued to, and removes them from local storage.
The CLI's templated client for the profile is kept.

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
			return logout(cmd, ignoreErrors, deleteClient)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, `Automatically say "yes" to all prompts`)
	cmd.Flags().BoolVar(&ignoreErrors, "ignore-errors", false, "Ignore any errors encountered during logout")
	// Hidden, as in Python globus-cli (which gives it no help text): also
	// delete the profile's templated client, which logout otherwise keeps.
	cmd.Flags().BoolVar(&deleteClient, "delete-client", false, "Also delete the CLI's templated client for this profile")
	_ = cmd.Flags().MarkHidden("delete-client")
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
// CLI does), each as the client it was issued to (see
// globusauth.IssuingClient). With deleteClient, and no configured client
// secret, it then also deletes the profile's templated client (see
// deleteTemplatedClient).
func logout(cmd *cobra.Command, ignoreErrors, deleteClient bool) error {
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
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	removed := 0
	// A token stored in more than one namespace (such as the token of
	// `login --gcs ENDPOINT_ID:COLLECTION_ID`, which the login namespace and
	// the collection's both hold) is revoked once.
	revoked := map[string]bool{}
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
			issuer, err := globusauth.IssuingClient(profile, ns, td.ResourceServer, clientCfg.ClientID, clientCfg.ClientSecret)
			if err != nil {
				return err
			}
			for _, tok := range []struct{ kind, value string }{
				{"access", td.AccessToken}, {"refresh", td.RefreshToken},
			} {
				if tok.value == "" || revoked[tok.value] {
					continue
				}
				rerr := globusauth.RevokeToken(ctx, issuer, tok.value)
				switch {
				case rerr == nil:
					revoked[tok.value] = true
				case globusauth.IsNetworkError(rerr) && !ignoreErrors:
					return fmt.Errorf("failed to reach Globus to revoke tokens; because they cannot be revoked, logout is cancelled (retry, or pass --ignore-errors): %w", rerr)
				default:
					fmt.Fprintf(errOut, "Warning: failed to revoke %s token for %s: %v\n", tok.kind, td.ResourceServer, rerr)
				}
			}
			if err := globusauth.RemoveStoredToken(profile, ns, td.ResourceServer); err != nil {
				return err
			}
			removed++
		}
	}

	if removed == 0 {
		fmt.Fprintln(out, "No stored credentials; already logged out.")
	} else {
		name := profile
		if name == "" {
			name = "default"
		}
		fmt.Fprintf(out, "Logged out of profile %q: revoked and removed tokens for %d resource server(s).\n", name, removed)
	}

	// Like Python, which skips this for client logins: with a configured
	// client secret the CLI never uses a templated client.
	if deleteClient && clientCfg.ClientSecret == "" {
		return deleteTemplatedClient(ctx, out, errOut, profile, ignoreErrors)
	}
	return nil
}

// deleteTemplatedClient deletes the profile's templated client at Globus Auth,
// authenticated as itself, and then forgets its stored credential; with none
// stored it does nothing. If Auth cannot delete it, logout fails and keeps the
// credential so the deletion can be retried, unless ignoreErrors, which warns
// and forgets the credential anyway, as Python's --ignore-errors does.
func deleteTemplatedClient(ctx context.Context, out, errOut io.Writer, profile string, ignoreErrors bool) error {
	id, err := globusauth.DeleteTemplatedClient(ctx, profile)
	switch {
	case err == nil && id == "":
		return nil
	case err == nil:
		fmt.Fprintf(out, "Deleted the CLI's templated client %s.\n", id)
		return nil
	case id == "":
		// The stored credential could not be read: nothing reached Auth.
		return err
	case !ignoreErrors:
		return fmt.Errorf("failure while deleting internal client; please try logging out again, or pass --ignore-errors to forget it anyway: %w", err)
	}
	fmt.Fprintf(errOut, "Warning: Failed to delete internal client. Continuing... (--ignore-errors): %v\n", err)
	if err := globusauth.RemoveTemplatedClient(profile); err != nil {
		return err
	}
	fmt.Fprintf(out, "Removed the stored credentials of the CLI's templated client %s.\n", id)
	return nil
}
