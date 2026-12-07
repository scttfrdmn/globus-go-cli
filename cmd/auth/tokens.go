// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// TokensCmd returns the tokens command
func TokensCmd() *cobra.Command {
	// tokensCmd represents the tokens command
	tokensCmd := &cobra.Command{
		Use:   "tokens",
		Short: "Commands for Globus Auth tokens",
		Long: `Commands for working with Globus Auth tokens.

This command group provides subcommands for managing your Globus Auth
tokens including listing, viewing details, and revoking tokens.`,
	}

	// Add subcommands
	tokensCmd.AddCommand(
		tokensShowCmd(),
		tokensRevokeCmd(),
		tokensIntrospectCmd(),
	)

	return tokensCmd
}

// tokensShowCmd returns the tokens show command
func tokensShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show token information",
		Long: `Show information about the stored Globus Auth tokens.

This command lists the stored tokens (one per resource server) for the
current profile, including when each expires and its scopes.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Get the current profile
			profile := viper.GetString("profile")
			fmt.Printf("Using profile: %s\n", profile)

			tokens, err := globusauth.AllTokens(profile)
			if err != nil {
				return fmt.Errorf("not logged in: %w", err)
			}
			if len(tokens) == 0 {
				fmt.Println("No stored tokens.")
				return nil
			}

			for _, td := range tokens {
				fmt.Printf("\nResource Server: %s\n", td.ResourceServer)
				fmt.Printf("  Expires At: %s\n", td.ExpiresAt.Format(time.RFC3339))
				fmt.Printf("  Expires In: %s\n", time.Until(td.ExpiresAt).Round(time.Second))
				if td.Scope != "" {
					fmt.Printf("  Scopes: %s\n", td.Scope)
				}
				fmt.Printf("  Has Refresh Token: %t\n", td.RefreshToken != "")
			}
			return nil
		},
	}
}

// introspectClientHelp explains, in the help of the commands that introspect
// tokens, which client authenticates the introspection.
const introspectClientHelp = `Globus Auth only lets the confidential client a token was issued to
introspect it. As in Python globus-cli, 'globus login' logs in through a
templated confidential client that the CLI creates for the profile from its
native client, and stores in ~/.globus-cli/clients/<profile>.json; that client
introspects the tokens. A login made as the native client by an earlier
version of the CLI cannot be introspected: run 'globus login' again. If
GLOBUS_CLIENT_SECRET (or the profile's client secret) is set, the configured
client logs in and introspects. A token Globus Auth reports as not active is
an error.`

// introspectLogin introspects the current profile's stored Auth token as
// the client it was issued to, refreshing it first if it has expired (see
// globusauth.IntrospectLogin). A login that cannot be introspected, and a
// token that is not active, are MissingLoginErrors.
func introspectLogin(ctx context.Context, opts *auth.IntrospectOptions) (*auth.TokenIntrospection, error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	return globusauth.IntrospectLogin(ctx, viper.GetString("profile"), clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceAuth, opts)
}

// tokensRevokeCmd returns the tokens revoke command
func tokensRevokeCmd() *cobra.Command {
	var tokenType string

	cmd := &cobra.Command{
		Use:   "revoke",
		Short: "Revoke a token",
		Long: `Revoke Globus Auth tokens.

This command revokes the access token, refresh token, or all tokens for the
Auth resource server, invalidating them with Globus Auth, as the client they
were issued to. Use 'globus logout' to revoke and remove tokens for every
service.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Get the current profile
			profile := viper.GetString("profile")
			fmt.Printf("Using profile: %s\n", profile)

			if tokenType == "all" {
				return logout(cmd, false, false)
			}

			// Load the stored auth token.
			td, err := globusauth.TokenFor(profile, globusauth.ServiceAuth)
			if err != nil {
				return fmt.Errorf("not logged in: %w", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			clientCfg, err := config.LoadClientConfig()
			if err != nil {
				return fmt.Errorf("failed to load client configuration: %w", err)
			}
			// Revoke as the client the token was issued to.
			issuer, err := globusauth.IssuingClient(profile, globusauth.LoginNamespace, td.ResourceServer, clientCfg.ClientID, clientCfg.ClientSecret)
			if err != nil {
				return err
			}
			revoke := func(token string) error {
				return globusauth.RevokeToken(ctx, issuer, token)
			}

			switch tokenType {
			case "access":
				fmt.Println("Revoking access token...")
				if err := revoke(td.AccessToken); err != nil {
					return fmt.Errorf("failed to revoke access token: %w", err)
				}
				fmt.Println("Access token revoked successfully")
			case "refresh":
				if td.RefreshToken == "" {
					return fmt.Errorf("no refresh token available")
				}
				fmt.Println("Revoking refresh token...")
				if err := revoke(td.RefreshToken); err != nil {
					return fmt.Errorf("failed to revoke refresh token: %w", err)
				}
				fmt.Println("Refresh token revoked successfully")
			default:
				return fmt.Errorf("invalid token type: %s. Must be 'access', 'refresh', or 'all'", tokenType)
			}

			return nil
		},
	}

	// Add flags
	cmd.Flags().StringVar(&tokenType, "type", "access", "Token type to revoke (access, refresh, all)")

	return cmd
}

// tokensIntrospectCmd returns the tokens introspect command
func tokensIntrospectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "introspect",
		Short: "Introspect the current token",
		Long: `Introspect the current Globus Auth token.

This command shows detailed information about your current Auth access token
by introspecting it with Globus Auth, after refreshing it if it has expired.

` + introspectClientHelp,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			// Get the current profile
			profile := viper.GetString("profile")
			fmt.Fprintf(out, "Using profile: %s\n", profile)

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			// Introspect the stored Auth token; an inactive one is an error.
			introspection, err := introspectLogin(ctx, nil)
			if err != nil {
				return fmt.Errorf("failed to introspect token: %w", err)
			}

			fmt.Fprintln(out, "\nToken Introspection:")
			fmt.Fprintf(out, "  Active: %t\n", introspection.Active)
			fmt.Fprintf(out, "  Scope: %s\n", introspection.Scope)
			fmt.Fprintf(out, "  Client ID: %s\n", introspection.ClientID)
			fmt.Fprintf(out, "  Username: %s\n", introspection.Username)
			fmt.Fprintf(out, "  Email: %s\n", introspection.Email)
			fmt.Fprintf(out, "  Subject: %s\n", introspection.Sub)
			fmt.Fprintf(out, "  Expires At: %d\n", introspection.Exp)

			if len(introspection.IdentitySet) > 0 {
				fmt.Fprintln(out, "  Identity Set:")
				for _, identity := range introspection.IdentitySet {
					fmt.Fprintf(out, "    - %s\n", identity)
				}
			}

			return nil
		},
	}
}
