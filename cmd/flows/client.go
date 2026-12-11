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
	"github.com/scttfrdmn/globus-go-cli/pkg/identity"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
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

// getFlowConfig returns the core config for the requests the Python CLI
// makes with a SpecificFlowClient for the flow flowID, authorized with the
// flow's own token. It is a variable so tests can point those requests at
// a mock server.
var getFlowConfig = specificFlowConfig

// specificFlowConfig is the production getFlowConfig: a core config
// authorized with the profile's token for the flow's user scope, the token
// `globus login --flow FLOW_ID` stores (see globusauth.FlowConfig). Without
// it, the error is the MissingLoginError of Python's
// LoginManager.get_specific_flow_client.
func specificFlowConfig(_ context.Context, flowID string) (*core.Config, error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	return globusauth.FlowConfig(viper.GetString("profile"), clientCfg.ClientID, clientCfg.ClientSecret, flowID)
}

// specificFlowClient is the Python CLI's
// LoginManager.get_specific_flow_client: a core client for the Flows API,
// authorized with the token for flowID's own scope, which the Python CLI
// starts and resumes the flow's runs with. Its error, without that token,
// is a MissingLoginError naming `globus login --flow FLOW_ID`.
func specificFlowClient(ctx context.Context, flowID string) (*core.Client, error) {
	cfg, err := getFlowConfig(ctx, flowID)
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
	return doRaw(ctx, client, http.MethodGet, path, query, nil)
}

// doRaw sends a method request for path to the Flows API with client, with
// body (if not nil) as its JSON body, and returns the response document as
// returned.
func doRaw(ctx context.Context, client *core.Client, method, path string, query url.Values, body interface{}) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := client.DoRequest(ctx, method, path, query, body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// getAuthClient builds the Auth client that record output resolves principal
// URNs to usernames with. It is a variable so tests can point it at a mock
// server.
var getAuthClient identity.ClientFunc = defaultAuthClient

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
