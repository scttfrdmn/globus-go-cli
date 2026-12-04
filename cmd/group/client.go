// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"fmt"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
)

// getClient builds a v4 Groups client authorized for the current profile from
// the per-resource-server GlobusApp token store. It replaces the previous
// per-command recipe of loading the legacy token file and wrapping a static
// authorizer. On a missing/expired token it returns an error advising login.
//
// It is a variable so tests can substitute a client pointed at a mock server.
var getClient = defaultClient

// getBatchConfig returns the core config used to POST batch membership
// actions directly (see batchMembershipAction). It is a variable so tests can
// point those requests at a mock server.
var getBatchConfig = groupsConfig

// getAuthClient builds a v4 Auth client for the current profile, used to
// resolve usernames to identity IDs. It is a variable so tests can substitute
// a client pointed at a mock server.
var getAuthClient = defaultAuthClient

// groupsConfig builds a core config for the Groups service, authorized for the
// current profile.
func groupsConfig(ctx context.Context) (*core.Config, error) {
	profile := viper.GetString("profile")

	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}

	cfg, err := globusauth.ClientConfig(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceGroups)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// defaultClient is the production getClient.
func defaultClient(ctx context.Context) (*groups.Client, error) {
	cfg, err := groupsConfig(ctx)
	if err != nil {
		return nil, err
	}

	client, err := groups.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create groups client: %w", err)
	}
	return client, nil
}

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

	client, err := auth.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	return client, nil
}
