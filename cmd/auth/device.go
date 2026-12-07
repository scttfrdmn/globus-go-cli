// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// DeviceCmd returns the device command
func DeviceCmd() *cobra.Command {
	// deviceCmd represents the device command
	deviceCmd := &cobra.Command{
		Use:   "device",
		Short: "Login using device code flow",
		Long: `Log in to Globus using the OAuth2 device code flow.

This method is useful for environments without a web browser or when browser-based
login is not possible. It provides a code to enter at a URL using another device
with a web browser.

Like 'globus login', it runs as the CLI's templated client for the profile
(or, if GLOBUS_CLIENT_SECRET is set, the configured client), so the tokens are
issued to that client.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return deviceLogin(cmd)
		},
	}

	// Add device login flags
	deviceCmd.Flags().StringSliceVar(&loginScopes, "scopes", []string{}, "comma-separated list of scopes to request (default: all)")
	deviceCmd.Flags().BoolVar(&noSaveTokens, "no-save-tokens", false, "do not save tokens to disk")

	return deviceCmd
}

// deviceLogin handles the device code flow login using the v4 SDK.
func deviceLogin(cmd *cobra.Command) error {
	// Get the current profile
	profile := viper.GetString("profile")
	fmt.Printf("Using profile: %s\n", profile)

	// Load client configuration.
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return fmt.Errorf("failed to load client configuration: %w", err)
	}

	// Check if we already have a Transfer login issued to the client this
	// login would run as.
	if !forceLogin && globusauth.HasReusableLogin(profile, clientCfg.ClientSecret, globusauth.ServiceTransfer) {
		fmt.Println("You are already logged in with valid tokens.")
		fmt.Println("Use --force to force a new login.")
		return nil
	}

	// Determine which services to request tokens for. --scopes names services
	// (auth,transfer,…,timers); the default set excludes Timers because its
	// client-specific scope isn't requestable by a generic client (issue #40).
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
	var scopes []string
	for _, svc := range services {
		if s, ok := globusauth.Scope(svc); ok {
			scopes = append(scopes, s)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// Like every login, the device flow runs as the profile's templated
	// client (created on first use), or the configured confidential client.
	// The device authorization endpoints authenticate it with Basic auth.
	loginClient, err := globusauth.LoginClient(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret)
	if err != nil {
		return err
	}
	authClient, err := globusauth.AuthClientAs(ctx, loginClient)
	if err != nil {
		return err
	}
	defer authClient.Close()
	clientID := loginClient.ID

	fmt.Println("Starting device code flow...")
	deviceResp, err := authClient.StartDeviceAuthorization(ctx, clientID, scopes)
	if err != nil {
		return fmt.Errorf("failed to start device authorization: %w", err)
	}

	// Prompt the user to visit the verification URL and enter the code.
	fmt.Println("\nPlease go to this URL on any device with a web browser:")
	if deviceResp.VerificationURIComplete != "" {
		color.Cyan("  %s", deviceResp.VerificationURIComplete)
		fmt.Println("\n(or enter the code below at the base URL)")
	}
	color.Cyan("  %s", deviceResp.VerificationURI)
	fmt.Printf("\nEnter this code when prompted: ")
	color.Green("%s", deviceResp.UserCode)
	fmt.Println("\nWaiting for authorization...")

	// Poll until the user completes authorization (or the code expires).
	tokenResp, err := authClient.WaitForDeviceAuthorization(ctx, clientID, deviceResp)
	if err != nil {
		return fmt.Errorf("device authorization failed: %w", err)
	}

	// Persist the returned tokens (primary + per-resource-server other_tokens).
	if !noSaveTokens {
		now := time.Now()
		toStore := []globusauth.StoredToken{tokenResponseToStored(tokenResp)}
		for i := range tokenResp.OtherTokens {
			toStore = append(toStore, tokenResponseToStored(&tokenResp.OtherTokens[i]))
		}
		if err := globusauth.StoreIssuedTokens(profile, loginClient, now, toStore...); err != nil {
			return fmt.Errorf("error saving tokens: %w", err)
		}
	}

	fmt.Println("\nLogin successful! You are now authenticated with Globus.")
	return nil
}

// tokenResponseToStored maps a v4 auth TokenResponse to a globusauth.StoredToken.
func tokenResponseToStored(tr *auth.TokenResponse) globusauth.StoredToken {
	return globusauth.StoredToken{
		ResourceServer: tr.ResourceServer,
		AccessToken:    tr.AccessToken,
		RefreshToken:   tr.RefreshToken,
		Scope:          tr.Scope,
		ExpiresIn:      tr.ExpiresIn,
		TokenType:      tr.TokenType,
	}
}
