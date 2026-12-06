// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/flows"
)

// defaultFlowsBaseURL is the Flows API root, the same default flows.NewClient
// applies when the config has no BaseURL.
const defaultFlowsBaseURL = "https://flows.globus.org"

// getClient builds a v4 Flows client authorized for the current profile from the
// per-resource-server GlobusApp token store. It replaces the previous per-command
// recipe of loading the legacy token file and wrapping a static authorizer. On a
// missing/expired token it returns an error advising login.
//
// It is a variable so tests can substitute a client pointed at a mock server.
var getClient = defaultClient

// getRawConfig returns the core config for requests whose response document
// is printed as returned (see getRaw). It is a variable so tests can point
// those requests at a mock server.
var getRawConfig = flowsConfig

// flowsConfig builds a core config for the Flows service, authorized for the
// current profile.
func flowsConfig(ctx context.Context) (*core.Config, error) {
	profile := viper.GetString("profile")

	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}

	cfg, err := globusauth.ClientConfig(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceFlows)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// defaultClient is the production getClient.
func defaultClient(ctx context.Context) (*flows.Client, error) {
	cfg, err := flowsConfig(ctx)
	if err != nil {
		return nil, err
	}

	client, err := flows.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create flows client: %w", err)
	}
	return client, nil
}

// rawClient builds a core client for the Flows API from getRawConfig, for
// commands that print a response document as returned. The typed SDK calls
// decode objects into Go maps, which loses the key order the Python CLI
// prints with sort_json_keys=False or json.dumps, and drop unknown fields.
func rawClient(ctx context.Context) (*core.Client, error) {
	cfg, err := getRawConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultFlowsBaseURL
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create flows client: %w", err)
	}
	return client, nil
}

// getRaw GETs path from the Flows API with client and returns the response
// document as returned.
func getRaw(ctx context.Context, client *core.Client, path string, query url.Values) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := client.DoRequest(ctx, http.MethodGet, path, query, nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
