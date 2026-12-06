// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package api implements the top-level "globus api" raw-passthrough command
// group. It mirrors the Python Globus CLI's `globus api <service> <METHOD>
// <PATH>` (and `globus api gcs <ENDPOINT_ID> <METHOD> <PATH>`): each
// subcommand issues an authenticated raw HTTP request to a Globus service API
// and prints the response body. It is an escape hatch for calling endpoints
// the typed commands do not yet cover.
package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/usage"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

// serviceSpec describes one "globus api <service>" subcommand: the CLI name,
// the globusauth.Service used to mint a token, and the base URL relative paths
// resolve against.
type serviceSpec struct {
	name    string
	aliases []string
	svc     globusauth.Service
	baseURL string
	// version, when set, is the API version prefix resolvePath adds to PATH
	// (e.g. Transfer's /v0.10). It is shown in help text.
	version string
	// resolvePath, when set, maps the user-supplied PATH onto the request
	// path (e.g. adding Transfer's /v0.10 version prefix).
	resolvePath func(path string) string
}

// specs is the fixed set of raw-passthrough subcommands, one per service,
// mirroring the Python CLI's names ("groups", and "timers" with a hidden
// "timer" spelling, which is an alias here). "gcs" is added separately because
// its base URL depends on the endpoint.
//
// Auth, Groups, Search and Transfer paths get their API version prefix unless
// they already carry it, so both the Go CLI's short paths (/api/identities)
// and the Python CLI's paths (/v2/api/identities) work.
var specs = []serviceSpec{
	{name: "auth", svc: globusauth.ServiceAuth, baseURL: "https://auth.globus.org", version: "/v2", resolvePath: versionedPath("/v2")},
	{name: "transfer", svc: globusauth.ServiceTransfer, baseURL: "https://transfer.api.globus.org", version: "/v0.10", resolvePath: transferPath},
	{name: "groups", svc: globusauth.ServiceGroups, baseURL: "https://groups.api.globus.org", version: "/v2", resolvePath: versionedPath("/v2")},
	{name: "search", svc: globusauth.ServiceSearch, baseURL: "https://search.api.globus.org", version: "/v1", resolvePath: versionedPath("/v1")},
	{name: "flows", svc: globusauth.ServiceFlows, baseURL: "https://flows.globus.org"},
	{name: "timers", aliases: []string{"timer"}, svc: globusauth.ServiceTimers, baseURL: "https://timer.automate.globus.org"},
	{name: "compute", svc: globusauth.ServiceCompute, baseURL: "https://compute.api.globus.org"},
}

// methods are the HTTP methods the Python CLI accepts for METHOD
// (case-insensitive).
var methods = []string{http.MethodHead, http.MethodGet, http.MethodPut, http.MethodPost, http.MethodPatch, http.MethodDelete}

// serviceConfig returns an authorized client config for spec, with BaseURL set
// to the service's base URL. It is a variable so tests can substitute a config
// pointed at a mock server.
var serviceConfig = defaultServiceConfig

// defaultServiceConfig is the production serviceConfig.
func defaultServiceConfig(ctx context.Context, spec serviceSpec) (*core.Config, error) {
	cfg, err := loginConfig(ctx, spec.svc)
	if err != nil {
		return nil, err
	}
	cfg.BaseURL = spec.baseURL
	return cfg, nil
}

// getTransferClient builds the Transfer client `api gcs` uses to look up an
// endpoint's GCS Manager URL. It is a variable so tests can substitute a client
// pointed at a mock server.
var getTransferClient = defaultTransferClient

// defaultTransferClient is the production getTransferClient.
func defaultTransferClient(ctx context.Context) (*transfer.Client, error) {
	cfg, err := loginConfig(ctx, globusauth.ServiceTransfer)
	if err != nil {
		return nil, err
	}
	client, err := transfer.NewClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create transfer client: %w", err)
	}
	return client, nil
}

// gcsConfig returns a client config authorized with the endpoint's
// manage_collections consent. It is a variable so tests can substitute one.
var gcsConfig = defaultGCSConfig

// defaultGCSConfig is the production gcsConfig. As with the `gcs` and
// `collection` commands, the token is keyed on the endpoint ID as resource
// server, and consent is requested (a login prompt) on first use.
func defaultGCSConfig(ctx context.Context, endpointID string) (*core.Config, error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	scope := gcs.EndpointManageCollectionsScope(endpointID)
	return globusauth.ScopedClientConfig(ctx, viper.GetString("profile"), clientCfg.ClientID, clientCfg.ClientSecret, endpointID, scope, true)
}

// loginConfig returns the current profile's stored-token config for svc.
func loginConfig(ctx context.Context, svc globusauth.Service) (*core.Config, error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	cfg, err := globusauth.ClientConfig(ctx, viper.GetString("profile"), clientCfg.ClientID, clientCfg.ClientSecret, svc)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// versionedPath returns a resolvePath that makes PATH relative to an API
// version prefix, as the Python CLI does for Transfer (/v0.10) and Groups
// (/v2). A PATH that already starts with version, or with one of the
// passthrough prefixes, is sent unchanged, so it is never prefixed twice. A
// leading slash is optional.
func versionedPath(version string, passthrough ...string) func(string) string {
	prefixes := append([]string{version}, passthrough...)
	return func(path string) string {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		for _, p := range prefixes {
			if path == p || strings.HasPrefix(path, p+"/") {
				return path
			}
		}
		return version + path
	}
}

// transferPath resolves a Transfer PATH the way the Python CLI does: paths are
// relative to /v0.10, except /v2/ paths (Streams tunnels and access points),
// which are left as-is (globus-cli 3.42.0). A path that already carries the
// /v0.10 prefix is not prefixed twice.
var transferPath = versionedPath("/v0.10", "/v2")

// pathNote returns any service-specific PATH resolution note for help text.
func pathNote(spec serviceSpec) string {
	switch {
	case spec.name == "transfer":
		return "\n\nTransfer paths are relative to /v0.10 (as in the Python CLI), except\npaths starting with /v2/ (Streams), which are sent unchanged."
	case spec.version != "":
		return fmt.Sprintf("\n\nA PATH that already starts with %s, as the Python CLI's %s paths do, is\nnot prefixed again.", spec.version, spec.name)
	}
	return ""
}

// outputHelp describes how a response is printed, for help text.
const outputHelp = `The response body is printed as-is. With -F json it is pretty-printed as
JSON (null if the body is not JSON) and --jmespath applies to it. With -v,
the HTTP status line and the response headers are printed first.

An error response (4xx or 5xx) fails the command, and --map-http-status can
map its status to an exit code; with --allow-errors the error body is printed
instead and the command succeeds. Redirects are not followed unless
--allow-redirects (-L) is given.`

// APICmd returns the "api" command group with one raw-passthrough subcommand
// per Globus service. It is exported for wiring into the root command.
func APICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "api",
		Short: "Make authenticated raw HTTP requests to Globus service APIs",
		Long: `Make authenticated raw HTTP requests to Globus service APIs.

Each subcommand targets one service and takes an HTTP METHOD and a PATH,
issuing the request with the current profile's stored token for that service
and printing the response body. This is an escape hatch for endpoints not yet
covered by the typed commands.

Examples:
  globus api transfer GET /endpoint_search -Q filter_fulltext=example
  globus api groups GET /groups/GROUP_ID
  globus api flows POST /flows --body '{"title": "my flow"}'
  globus api search POST /v1/index/INDEX_ID/search --body-file query.json
  globus api gcs ENDPOINT_ID GET /storage_gateways -F json`,
		// Python's api group registers its commands up front, so click
		// suggests close names for an unknown one.
		Annotations: map[string]string{usage.SuggestCommandsAnnotation: "true"},
	}

	for _, spec := range specs {
		cmd.AddCommand(newServiceCmd(spec))
	}
	cmd.AddCommand(newGCSCmd())

	return cmd
}

// methodArgs requires exactly n positional args, the one at methodIdx being a
// supported HTTP method (case-insensitive), as the Python CLI's METHOD choice
// does.
func methodArgs(n, methodIdx int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(n)(cmd, args); err != nil {
			return err
		}
		m := strings.ToUpper(args[methodIdx])
		for _, ok := range methods {
			if m == ok {
				return nil
			}
		}
		return fmt.Errorf("invalid METHOD %q: must be one of %s", args[methodIdx], strings.ToLower(strings.Join(methods, ", ")))
	}
}

// newServiceCmd builds the raw-passthrough subcommand for a single service.
func newServiceCmd(spec serviceSpec) *cobra.Command {
	flags := &requestFlags{}

	c := &cobra.Command{
		Use:     fmt.Sprintf("%s METHOD PATH", spec.name),
		Aliases: spec.aliases,
		Short:   fmt.Sprintf("Make a raw HTTP request to the Globus %s API", spec.name),
		Long: fmt.Sprintf(`Make a raw, authenticated HTTP request to the Globus %s API.

METHOD is an HTTP verb (HEAD, GET, PUT, POST, PATCH, DELETE). PATH is the
request path relative to

    %s%s

A leading slash is optional, and a query string in PATH is merged with any
-Q/--query-param values.%s

%s`, spec.name, spec.baseURL, spec.version, pathNote(spec), outputHelp),
		Args: methodArgs(2, 0),
		RunE: func(cmd *cobra.Command, args []string) error {
			req, err := flags.rawRequest(cmd, args[0], args[1], spec.resolvePath)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			cfg, err := serviceConfig(ctx, spec)
			if err != nil {
				return err
			}
			return send(ctx, cmd, cfg, req)
		},
	}

	flags.bind(c)
	return c
}

// newGCSCmd builds `api gcs ENDPOINT_ID METHOD PATH`, which targets the GCS
// Manager API of a Globus Connect Server v5 endpoint.
func newGCSCmd() *cobra.Command {
	flags := &requestFlags{}

	c := &cobra.Command{
		Use:   "gcs ENDPOINT_ID METHOD PATH",
		Short: "Make a raw HTTP request to a GCS endpoint's GCS Manager API",
		Long: `Make a raw, authenticated HTTP request to the GCS Manager API of a Globus
Connect Server v5 endpoint.

The endpoint's GCS Manager URL (GCS_MANAGER) is looked up from ENDPOINT_ID via
the Transfer API. METHOD is an HTTP verb (HEAD, GET, PUT, POST, PATCH, DELETE).
PATH is joined onto the manager's API root, as in the Python CLI, so

    globus api gcs ENDPOINT_ID GET /endpoint

sends a GET request to https://GCS_MANAGER/api/endpoint.

The request is authorized with the endpoint's manage_collections consent; if
it has not been granted yet, you are asked to log in to grant it.

` + outputHelp,
		Args: methodArgs(3, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req, err := flags.rawRequest(cmd, args[1], args[2], nil)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			endpointID := args[0]
			managerURL, err := resolveManagerURL(ctx, endpointID)
			if err != nil {
				return err
			}
			cfg, err := gcsConfig(ctx, endpointID)
			if err != nil {
				return err
			}
			cfg.BaseURL = strings.TrimRight(managerURL, "/") + "/api"
			return send(ctx, cmd, cfg, req)
		},
	}

	flags.bind(c)
	return c
}

// resolveManagerURL looks up a GCSv5 endpoint's GCS Manager URL via Transfer.
func resolveManagerURL(ctx context.Context, endpointID string) (string, error) {
	tc, err := getTransferClient(ctx)
	if err != nil {
		return "", err
	}
	ep, err := tc.GetEndpoint(ctx, endpointID)
	if err != nil {
		return "", fmt.Errorf("failed to look up endpoint %s: %w", endpointID, err)
	}
	if !strings.HasPrefix(ep.GCSManagerURL, "https://") {
		return "", fmt.Errorf("endpoint %s is not a Globus Connect Server v5 endpoint (gcs_manager_url is missing or malformed: %q)", endpointID, ep.GCSManagerURL)
	}
	return ep.GCSManagerURL, nil
}
