// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package collection implements the `globus collection`, `globus gcs` and
// `globus endpoint {storage-gateway,user-credential}` command trees over the v4
// SDK's GCS Manager client (gcs.CollectionClient).
//
// GCS management has a different auth model from the fixed-resource-server
// services: the client talks to a specific endpoint's GCS Manager host (its
// gcs_manager_url, discovered via the Transfer API), and management operations
// require that endpoint's dynamic `manage_collections` consent — which the
// normal `globus login` scope set does not include. The helpers here therefore
// (1) resolve the owning endpoint and manager URL from the Transfer document of
// an endpoint or collection ID (see resolve.go) and (2) obtain a
// manage_collections authorizer, escalating consent (paste-code login) on first
// use.
package collection

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

// manageNamespace is the token-storage namespace for plain manage_collections
// consents (one token per endpoint resource server).
const manageNamespace = "globus-cli"

// getTransferClient builds the Transfer client used to look up endpoint and
// collection documents. It is a variable so tests can point it at a mock
// server.
var getTransferClient = defaultTransferClient

// newManagerClient builds a GCS Manager client for managerURL, authorized with
// scope (an endpoint-keyed manage_collections scope, possibly with a dependent
// data_access scope) stored under the given token namespace. It is a variable
// so tests can point it at a mock server.
var newManagerClient = defaultManagerClient

// getAuthClient builds the Auth client used to resolve the current identity
// and usernames. It is a variable so tests can point it at a mock server.
var getAuthClient = defaultAuthClient

// defaultTransferClient is the production getTransferClient.
func defaultTransferClient(ctx context.Context) (*transfer.Client, error) {
	profile := viper.GetString("profile")
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	cfg, err := globusauth.ClientConfig(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceTransfer)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	tc, err := transfer.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create transfer client: %w", err)
	}
	return tc, nil
}

// defaultManagerClient is the production newManagerClient. The scope is keyed
// on the endpoint ID as resource server; consent is escalated (a paste-code
// login) when no token is stored under namespace yet.
func defaultManagerClient(ctx context.Context, managerURL, endpointID, scope, namespace string) (*gcs.CollectionClient, error) {
	profile := viper.GetString("profile")
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	cfg, err := globusauth.ScopedClientConfigWithNamespace(ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret, endpointID, scope, namespace, true)
	if err != nil {
		return nil, err
	}
	// The CollectionClient targets the endpoint's own GCS Manager; the ID it is
	// initialised with is the endpoint ID for management operations.
	client, err := gcs.NewCollectionClient(ctx, managerURL, endpointID, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCS collection client: %w", err)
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
	ac, err := auth.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	return ac, nil
}

// getManagerClient builds a GCS client for managing the given GCSv5 endpoint:
// it resolves the endpoint's manager URL via Transfer and obtains a
// manage_collections authorizer for it.
func getManagerClient(ctx context.Context, endpointID string) (*gcs.CollectionClient, error) {
	ent, err := resolveEndpoint(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	return managerFor(ctx, ent)
}

// managerFor builds a manage_collections GCS client for a resolved entity's
// owning endpoint.
func managerFor(ctx context.Context, ent *gcsEntity) (*gcs.CollectionClient, error) {
	return newManagerClient(ctx, ent.ManagerURL, ent.EndpointID, gcs.EndpointManageCollectionsScope(ent.EndpointID), manageNamespace)
}

// dataAccessManagerFor builds a GCS client whose token carries the endpoint's
// manage_collections scope with a dependent data_access scope on the given
// mapped collection, as the Python CLI requires for creating a guest collection
// on a non-high-assurance mapped collection. The consent is stored in a
// per-collection namespace so it neither overwrites nor is shadowed by the plain
// manage_collections token.
func dataAccessManagerFor(ctx context.Context, ent *gcsEntity, mappedCollectionID string) (*gcs.CollectionClient, error) {
	_, dataAccess := gcs.CollectionScopes(mappedCollectionID)
	scope := fmt.Sprintf("%s[%s]", gcs.EndpointManageCollectionsScope(ent.EndpointID), dataAccess)
	return newManagerClient(ctx, ent.ManagerURL, ent.EndpointID, scope, "globus-cli-gcs-data-access-"+mappedCollectionID)
}

// collectionHTTPSToken obtains a raw access token for a specific collection's
// data-plane `https` scope, escalating consent on first use. Unlike the
// management scope, data access is a collection scope (URL format, keyed on the
// collection ID) — so it gets its own per-collection token namespace. Returns
// the bare access token (no "Bearer " prefix) for the GCS Downloader.
func collectionHTTPSToken(ctx context.Context, collectionID string) (string, error) {
	profile := viper.GetString("profile")
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return "", fmt.Errorf("failed to load client configuration: %w", err)
	}

	httpsScope, _ := gcs.CollectionScopes(collectionID)
	// Namespace per collection so distinct collections' data-access consents
	// don't overwrite each other (they share the data-access resource server
	// pattern but are logically independent).
	namespace := "globus-cli-gcs-https-" + collectionID
	cfg, err := globusauth.ScopedClientConfigWithNamespace(
		ctx, profile, clientCfg.ClientID, clientCfg.ClientSecret,
		collectionID, httpsScope, namespace, true,
	)
	if err != nil {
		return "", fmt.Errorf("could not obtain data-access consent for collection %s: %w", collectionID, err)
	}
	if cfg.Authorizer == nil {
		return "", fmt.Errorf("no authorizer for collection %s data access", collectionID)
	}
	header, err := cfg.Authorizer.GetAuthorizationHeader(ctx)
	if err != nil {
		return "", fmt.Errorf("could not read data-access token: %w", err)
	}
	return strings.TrimPrefix(header, "Bearer "), nil
}
