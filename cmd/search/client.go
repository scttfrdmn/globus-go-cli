// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package search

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
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/search"
)

// defaultSearchBaseURL is the Search API root, the same default
// search.NewClient applies when the config has no BaseURL.
const defaultSearchBaseURL = "https://search.api.globus.org/v1"

// getClient builds a v4 Search client authorized for the current profile from
// the per-resource-server GlobusApp token store. It replaces the previous
// per-command recipe of loading the legacy token file and wrapping a static
// authorizer. On a missing/expired token it returns an error advising login.
//
// It is a variable so tests can substitute a client pointed at a mock server.
var getClient = defaultClient

// getRawConfig returns the core config for requests whose response document
// is printed as returned (see getRaw). It is a variable so tests can point
// those requests at a mock server.
var getRawConfig = searchConfig

// searchConfig builds a core config for the Search service, authorized for
// the current profile.
func searchConfig(ctx context.Context) (*core.Config, error) {
	profile := viper.GetString("profile")

	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}

	cfg, err := globusauth.ClientConfig(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceSearch)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// defaultClient is the production getClient.
func defaultClient(ctx context.Context) (*search.Client, error) {
	cfg, err := searchConfig(ctx)
	if err != nil {
		return nil, err
	}

	client, err := search.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create search client: %w", err)
	}
	return client, nil
}

// getRaw GETs path from the Search API and returns the response document as
// returned. The typed SDK calls decode documents into Go structs and maps,
// which drops unknown fields and loses the key order the Python CLI prints
// when it calls json.dumps without sort_keys.
func getRaw(ctx context.Context, path string, query url.Values) (json.RawMessage, error) {
	return doRaw(ctx, http.MethodGet, path, query, nil)
}

// doRaw sends a request to the Search API and returns the response document
// as returned. A non-nil body is sent as the JSON request body as given, so
// fields the SDK's request types don't model reach the service.
func doRaw(ctx context.Context, method, path string, query url.Values, body json.RawMessage) (json.RawMessage, error) {
	cfg, err := getRawConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultSearchBaseURL
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create search client: %w", err)
	}
	// A nil json.RawMessage in an interface{} is not nil, and would be sent
	// as the body "null".
	var reqBody interface{}
	if body != nil {
		reqBody = body
	}
	var raw json.RawMessage
	if err := client.DoRequest(ctx, method, path, query, reqBody, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
