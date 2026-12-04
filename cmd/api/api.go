// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package api implements the top-level "globus api" raw-passthrough command
// group. It mirrors the Python Globus CLI's `globus api <service> <METHOD>
// <PATH>` (and `globus api gcs <ENDPOINT_ID> <METHOD> <PATH>`): each
// subcommand issues an authenticated raw HTTP request to a Globus service API
// and prints the JSON response. It is an escape hatch for calling endpoints the
// typed commands do not yet cover.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

// serviceSpec describes one "globus api <service>" subcommand: the CLI name,
// the globusauth.Service used to mint a token, and the base URL relative paths
// resolve against. Base URLs match the v4 SDK's service defaults. For auth,
// groups, and search the base already includes a version segment (/v2, /v1);
// PATH is joined onto it as given.
type serviceSpec struct {
	name    string
	aliases []string
	svc     globusauth.Service
	baseURL string
	// resolvePath, when set, maps the user-supplied PATH onto the request
	// path (e.g. adding Transfer's /v0.10 version prefix).
	resolvePath func(path string) string
}

// specs is the fixed set of raw-passthrough subcommands, one per service,
// mirroring the Python CLI's names ("groups", and "timers" with a hidden
// "timer" spelling, which is an alias here). "gcs" is added separately because
// its base URL depends on the endpoint.
var specs = []serviceSpec{
	{name: "auth", svc: globusauth.ServiceAuth, baseURL: "https://auth.globus.org/v2"},
	{name: "transfer", svc: globusauth.ServiceTransfer, baseURL: "https://transfer.api.globus.org", resolvePath: transferPath},
	{name: "groups", svc: globusauth.ServiceGroups, baseURL: "https://groups.api.globus.org/v2"},
	{name: "search", svc: globusauth.ServiceSearch, baseURL: "https://search.api.globus.org/v1"},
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

// transferPath resolves a Transfer PATH the way the Python CLI does: paths are
// relative to /v0.10, except /v2/ paths (Streams tunnels and access points),
// which are left as-is (globus-cli 3.42.0). A path that already carries the
// /v0.10 prefix is not prefixed twice.
func transferPath(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	for _, versioned := range []string{"/v2", "/v0.10"} {
		if path == versioned || strings.HasPrefix(path, versioned+"/") {
			return path
		}
	}
	return "/v0.10" + path
}

// pathNote returns any service-specific PATH resolution note for help text.
func pathNote(spec serviceSpec) string {
	if spec.name == "transfer" {
		return "\n\nTransfer paths are relative to /v0.10 (as in the Python CLI), except\npaths starting with /v2/ (Streams), which are sent unchanged."
	}
	return ""
}

// APICmd returns the "api" command group with one raw-passthrough subcommand
// per Globus service. It is exported for wiring into the root command.
func APICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "api",
		Short: "Make authenticated raw HTTP requests to Globus service APIs",
		Long: `Make authenticated raw HTTP requests to Globus service APIs.

Each subcommand targets one service and takes an HTTP METHOD and a PATH,
issuing the request with the current profile's stored token for that service
and printing the JSON response. This is an escape hatch for endpoints not yet
covered by the typed commands.

Examples:
  globus api transfer GET /endpoint_search --query filter_fulltext=example
  globus api groups GET /groups/GROUP_ID
  globus api flows POST /flows --body '{"title":"my flow"}'
  globus api gcs ENDPOINT_ID GET /storage_gateways`,
	}

	for _, spec := range specs {
		cmd.AddCommand(newServiceCmd(spec))
	}
	cmd.AddCommand(newGCSCmd())

	return cmd
}

// requestFlags are the request options shared by every api subcommand.
type requestFlags struct {
	body        string
	queryParams []string
}

// bind registers the shared flags on c.
func (f *requestFlags) bind(c *cobra.Command) {
	c.Flags().StringVar(&f.body, "body", "", "Raw JSON request body")
	c.Flags().StringArrayVar(&f.queryParams, "query", nil, "Query parameter as key=value (repeatable)")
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
request path relative to %s (a leading slash is optional; any version prefix in
the base URL is preserved). The JSON response is printed to stdout.%s`, spec.name, spec.baseURL, pathNote(spec)),
		Args: methodArgs(2, 0),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			cfg, err := serviceConfig(ctx, spec)
			if err != nil {
				return err
			}
			return doRequest(ctx, cmd, cfg, args[0], args[1], flags, spec.resolvePath)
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

sends a GET request to https://GCS_MANAGER/api/endpoint. The JSON response is
printed to stdout.

The request is authorized with the endpoint's manage_collections consent; if
it has not been granted yet, you are asked to log in to grant it.`,
		Args: methodArgs(3, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			return doRequest(ctx, cmd, cfg, args[1], args[2], flags, nil)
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

// doRequest sends METHOD rawPath with the shared flags using cfg (whose
// BaseURL the path is joined onto) and prints the response.
func doRequest(ctx context.Context, cmd *cobra.Command, cfg *core.Config, method, rawPath string, flags *requestFlags, resolvePath func(string) string) error {
	method = strings.ToUpper(method)

	client, err := core.NewClient(cfg)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	// Separate any query string embedded in PATH from the path itself,
	// then merge in the repeated --query key=value entries.
	path := rawPath
	query := url.Values{}
	if i := strings.IndexByte(rawPath, '?'); i >= 0 {
		path = rawPath[:i]
		embedded, perr := url.ParseQuery(rawPath[i+1:])
		if perr != nil {
			return fmt.Errorf("invalid query string in path: %w", perr)
		}
		for k, vs := range embedded {
			for _, v := range vs {
				query.Add(k, v)
			}
		}
	}
	for _, q := range flags.queryParams {
		k, v, found := strings.Cut(q, "=")
		if !found {
			return fmt.Errorf("invalid --query %q: expected key=value", q)
		}
		query.Add(k, v)
	}
	if len(query) == 0 {
		query = nil
	}
	if resolvePath != nil {
		path = resolvePath(path)
	}

	// Parse --body into a generic value so DoRequest JSON-encodes it.
	var reqBody interface{}
	if flags.body != "" {
		if err := json.Unmarshal([]byte(flags.body), &reqBody); err != nil {
			return fmt.Errorf("invalid --body JSON: %w", err)
		}
	}

	// A HEAD response has no body to decode or print.
	if method == http.MethodHead {
		if err := client.DoRequest(ctx, method, path, query, reqBody, nil); err != nil {
			return fmt.Errorf("request failed: %w", err)
		}
		return nil
	}

	var result interface{}
	if err := client.DoRequest(ctx, method, path, query, reqBody, &result); err != nil {
		return fmt.Errorf("request failed: %w", err)
	}

	// The response is arbitrary JSON, so text output is the JSON document
	// (Python prints the raw response body in text mode).
	formatter := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
	if formatter.Format == output.FormatText {
		formatter.Format = output.FormatJSON
	}
	return formatter.FormatOutput(result, nil)
}
