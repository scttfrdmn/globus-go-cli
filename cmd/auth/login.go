// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

var (
	loginScopes   []string
	noLocalServer bool
	noSaveTokens  bool
	noOpenBrowser bool
	forceLogin    bool
)

// LoginCmd returns the login command
func LoginCmd() *cobra.Command {
	var (
		gcsServers gcsServersValue
		flowIDs    uuidsValue
	)
	// loginCmd represents the login command
	loginCmd := &cobra.Command{
		Use:   "login",
		Short: "Login to Globus",
		Long: `Log in to Globus to get credentials for the CLI.

This command runs the OAuth2 authorization-code flow with Globus Auth. It
prints an authorization URL to open in your browser; after you consent, paste
the resulting authorization code back into the CLI. Tokens are stored per
resource server so each service is authorized independently.

As Python globus-cli does, the CLI logs in through a templated confidential
client of its own for the profile, made from the configured native client
the first time one is needed, and stores its credentials in
~/.globus-cli/clients/<profile>.json. The tokens are issued to that client,
which also refreshes, revokes and introspects them. A login made as the
native client by an earlier version of the CLI keeps working until the next
'globus login', which logs in again through the templated client; 'session
show' and 'tokens introspect' need that. If GLOBUS_CLIENT_SECRET (or the
profile's client secret) is set, the configured client logs in instead.

As in Python, --gcs and --flow add the consents that commands for a Globus
Connect Server endpoint or a flow need: a GCS endpoint's manage_collections
scope (with a dependent data_access scope on a mapped collection given as
ENDPOINT_ID:COLLECTION_ID), and a flow's own scope. The login requests them
with the services' scopes, and runs if any of them is missing. --force logs
in again even if nothing is missing, which also re-authenticates, as a
high-assurance collection whose session has timed out needs.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return login(cmd, loginRequirements(gcsServers.servers, flowIDs.ids))
		},
	}

	// Add login flags
	loginCmd.Flags().StringSliceVar(&loginScopes, "scopes", []string{}, "comma-separated services to request tokens for: auth,transfer,groups,search,flows,compute,timers (default: all except timers)")
	loginCmd.Flags().BoolVar(&noLocalServer, "no-local-server", false, "do not start a local server for the OAuth callback")
	loginCmd.Flags().BoolVar(&noSaveTokens, "no-save-tokens", false, "do not save tokens to disk")
	loginCmd.Flags().BoolVar(&noOpenBrowser, "no-browser", false, "do not automatically open the browser")
	loginCmd.Flags().BoolVar(&forceLogin, "force", false, "Do a fresh login, ignoring any existing credentials")
	loginCmd.Flags().Var(&gcsServers, "gcs", "A GCS Endpoint ID and optional GCS Mapped Collection ID (<endpoint_id>[:<collection_id>]). For each endpoint, a 'manage_collections' scope will be added with a dependent 'data_access' scope if the collection id is specified. This option may be given multiple times.")
	loginCmd.Flags().Var(&flowIDs, "flow", "A flow ID, for which permissions will be requested. This option may be given multiple times.")

	return loginCmd
}

// login handles the login command with globusauth.LoginWith, which runs the
// OAuth2 authorization-code flow as the profile's templated client (or the
// configured confidential client) and stores one token per resource server,
// and the token of each of reqs, the requirements of --gcs and --flow, where
// the commands that need it read it.
func login(cmd *cobra.Command, reqs []globusauth.Requirement) error {
	profile := viper.GetString("profile")
	fmt.Printf("Using profile: %s\n", profile)

	// Load client configuration (client ID/secret; native client by default).
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return fmt.Errorf("failed to load client configuration: %w", err)
	}

	// Resolve which services to request. Default (no --scopes) is the safe set
	// that every scope of works with the default native client; Timers is
	// opt-in because its client-specific scope isn't requestable by a generic
	// client (issue #40).
	services := globusauth.DefaultLoginServices
	if len(loginScopes) > 0 {
		services = nil
		var unknown []string
		for _, name := range loginScopes {
			if svc, ok := globusauth.ServiceByName(name); ok {
				services = append(services, svc)
			} else {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			return fmt.Errorf("unknown service(s) in --scopes: %v (valid: auth,transfer,groups,search,flows,compute,timers)", unknown)
		}
	}

	// Already-logged-in short-circuit: unless --force is given, do nothing if
	// every requested service has a stored token granted all of its login
	// scopes and issued to the client this login would run as, and so has
	// each --gcs and --flow requirement where its commands read it. A login
	// from before a scope was added (such as Auth's view_identity_set), or
	// made as the native client before the CLI logged in through its
	// templated client, runs again, as in the Python CLI.
	if !forceLogin && globusauth.HasReusableLoginWith(profile, clientCfg.ClientSecret, services, reqs...) {
		fmt.Println("You are already logged in. Use --force to log in again.")
		return nil
	}

	fmt.Println()
	fmt.Println("You will be prompted to open a URL in your browser, authenticate,")
	fmt.Println("and paste back the resulting authorization code.")
	fmt.Println()

	// The v4 CommandLineLoginFlowManager prints the auth URL and reads the code
	// from stdin. A future enhancement can add a loopback local-server flow;
	// --no-local-server / --no-browser are accepted now for forward
	// compatibility with that behavior.
	_ = noLocalServer
	_ = noOpenBrowser

	if err := globusauth.LoginWith(context.Background(), profile, clientCfg.ClientID, clientCfg.ClientSecret, services, reqs...); err != nil {
		return fmt.Errorf("login failed: %w", err)
	}

	fmt.Println()
	fmt.Println("Login successful! You are now authenticated with Globus.")
	return nil
}
