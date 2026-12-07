// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package timer

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/timers"
)

// defaultTimersBaseURL is the Timers API root, the same default
// timers.NewClient applies when the config has no BaseURL.
const defaultTimersBaseURL = "https://timer.automate.globus.org"

// timersBaseURL is the Timers API root getClient's clients use. It is a
// variable so tests can point them at a mock server.
var timersBaseURL = defaultTimersBaseURL

// getClient builds a v4 Timers client authorized for the current profile from
// the per-resource-server GlobusApp token store. It replaces the previous
// per-command recipe of loading the legacy token file and wrapping a static
// authorizer. On a missing/expired token it returns an error advising login.
func getClient(ctx context.Context) (*timers.Client, error) {
	cfg, err := timersConfig(ctx)
	if err != nil {
		return nil, err
	}
	cfg.BaseURL = timersBaseURL

	client, err := timers.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create timers client: %w", err)
	}
	return client, nil
}

// timersConfig builds a core config for the Timers service, authorized for
// the current profile.
func timersConfig(ctx context.Context) (*core.Config, error) {
	profile := viper.GetString("profile")

	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}

	cfg, err := globusauth.ClientConfig(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceTimers)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// getRawConfig returns the core config for requests whose response document
// is printed as returned (see rawClient). It is a variable so tests can
// point those requests at a mock server.
var getRawConfig = timersConfig

// rawClient builds a core client for the Timers API from getRawConfig, for
// commands that print a response document as returned rather than decode it
// into the SDK's types.
func rawClient(ctx context.Context) (*core.Client, error) {
	cfg, err := getRawConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultTimersBaseURL
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create timers client: %w", err)
	}
	return client, nil
}

// doRaw sends a method request for path to the Timers API with client, with
// body (if not nil) as its JSON body, and returns the response document as
// returned.
func doRaw(ctx context.Context, client *core.Client, method, path string, body interface{}) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := client.DoRequest(ctx, method, path, nil, body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// getAuthClient builds the Auth client the inactive-reason check of timer
// resume looks the user's consents up with. It is a variable so tests can
// point it at a mock server.
var getAuthClient = defaultAuthClient

// defaultAuthClient is the production getAuthClient.
func defaultAuthClient(ctx context.Context) (*auth.Client, error) {
	profile := viper.GetString("profile")
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	cfg, err := globusauth.AuthClientConfig(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	ac, err := auth.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	return ac, nil
}
