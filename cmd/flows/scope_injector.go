// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// runIndexID is the Search index of Flows runs that the Python CLI looks a
// run's flow up in (FlowIdResolver.RUN_INDEX).
const runIndexID = "2a318659-a547-4b48-a0fc-e0c19081a960"

// defaultSearchHostURL is the Search API host, the base URL of
// globus-sdk-python's SearchClient, which post_search's path
// ("v1/index/INDEX_ID/search") is joined onto.
const defaultSearchHostURL = "https://search.api.globus.org"

// getSearchConfig returns the core config for the Search request that
// looks a run's flow up (see resolveRunFlowID). It is a variable so tests
// can point that request at a mock server.
var getSearchConfig = searchConfig

// searchConfig is the production getSearchConfig: a core config authorized
// with the profile's Search token.
func searchConfig(ctx context.Context) (*core.Config, error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	cfg, err := globusauth.ClientConfig(ctx, viper.GetString("profile"), clientCfg.ClientID, clientCfg.ClientSecret, globusauth.ServiceSearch)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// forFlow is the Python CLI's FlowScopeInjector.for_flow for err, the
// error of a request about the flow flowID: if err is an API error that is
// a Globus Auth Requirements Error, it returns the requirements with the
// flow's own scope added (see injectFlowScope). Any other error is returned
// unchanged.
func forFlow(err error, flowID string) error {
	return injectFlowScope(err, func() (string, bool) { return flowID, true })
}

// forRun is the Python CLI's FlowScopeInjector.for_run for err, the error
// of a request about the run runID: as forFlow, for the flow the run's
// entry in Search names (see resolveRunFlowID). If that lookup fails, err
// is returned unchanged, as are errors that are not GAREs, which are not
// looked up.
func forRun(ctx context.Context, err error, runID string) error {
	return injectFlowScope(err, func() (string, bool) { return resolveRunFlowID(ctx, runID) })
}

// injectFlowScope is FlowScopeInjector._inject_and_raise: if err is an API
// error that is a Globus Auth Requirements Error (globus-sdk-python's
// gare.to_gare of a GlobusAPIError, see errhooks.APIErrorGARE) and
// resolveFlowID finds the flow, it returns an
// errhooks.AuthRequirementsError (CLIAuthRequirementsError) for the GARE
// with the flow's user scope (globusauth.FlowScope) first among its
// required scopes, unless one already starts with it, and err as its
// origin. The hooks then suggest the "globus session" command that also
// renews the flow's own token, with the default message. Otherwise err is
// returned unchanged.
func injectFlowScope(err error, resolveFlowID func() (string, bool)) error {
	gare, _ := errhooks.APIErrorGARE(err)
	if gare == nil {
		return err
	}
	flowID, ok := resolveFlowID()
	if !ok {
		return err
	}
	scope := globusauth.FlowScope(flowID)
	scopes := gare.AuthorizationParameters.RequiredScopes
	if !slices.ContainsFunc(scopes, func(s string) bool { return strings.HasPrefix(s, scope) }) {
		scopes = append([]string{scope}, scopes...)
	}
	gare.AuthorizationParameters.RequiredScopes = scopes
	return &errhooks.AuthRequirementsError{GARE: gare, Origin: err}
}

// runSearchFilter is a Search query filter, its fields in the order the
// Python CLI writes them.
type runSearchFilter struct {
	Type      string   `json:"type"`
	FieldName string   `json:"field_name"`
	Values    []string `json:"values"`
}

// runSearchQuery is the Search query document the Python CLI's
// FlowIdResolver posts.
type runSearchQuery struct {
	Filters []runSearchFilter `json:"filters"`
	Limit   int               `json:"limit"`
}

// runSearchResult is the part of a Search result that FlowIdResolver
// reads: gmeta[0].entries[0].content.flow_id.
type runSearchResult struct {
	Gmeta []struct {
		Entries []struct {
			Content map[string]interface{} `json:"content"`
		} `json:"entries"`
	} `json:"gmeta"`
}

// resolveRunFlowID is the Python CLI's FlowIdResolver.resolve: a
// best-effort lookup of the flow of the run runID in the Flows run index
// (POST /v1/index/RUN_INDEX/search, filtered to the run, limit 1). It
// returns the flow ID of the first entry, in canonical form, and false if
// the lookup fails for any reason, so a failure here does not hide the
// Flows error.
//
// Python fails differently in two cases, which are lookup failures here:
// without a Search login (possible only for show-logs, which requires a
// Flows login alone), building the Search client raises a ValueError, and
// a flow_id that is not a UUID raises one from uuid.UUID.
func resolveRunFlowID(ctx context.Context, runID string) (string, bool) {
	cfg, err := getSearchConfig(ctx)
	if err != nil {
		return "", false
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultSearchHostURL
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return "", false
	}
	query := runSearchQuery{
		Filters: []runSearchFilter{{Type: "match_any", FieldName: "run_id", Values: []string{runID}}},
		Limit:   1,
	}
	var result runSearchResult
	if err := client.DoRequest(ctx, http.MethodPost, "/v1/index/"+runIndexID+"/search", nil, query, &result); err != nil {
		return "", false
	}
	if len(result.Gmeta) == 0 || len(result.Gmeta[0].Entries) == 0 {
		return "", false
	}
	flowID, ok := result.Gmeta[0].Entries[0].Content["flow_id"].(string)
	if !ok {
		return "", false
	}
	return parseUUID(flowID)
}

// parseUUID parses s as Python's uuid.UUID does (32 hex digits, in any
// case, once "urn:" and "uuid:", surrounding braces and hyphens are
// removed) and returns it in the canonical form str(uuid.UUID(s)) has:
// lowercase and hyphenated. ok is false if s is not a UUID.
func parseUUID(s string) (id string, ok bool) {
	h := strings.ReplaceAll(strings.ReplaceAll(s, "urn:", ""), "uuid:", "")
	h = strings.ReplaceAll(strings.Trim(h, "{}"), "-", "")
	if len(h) != 32 {
		return "", false
	}
	if _, err := hex.DecodeString(h); err != nil {
		return "", false
	}
	h = strings.ToLower(h)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
}

// uuidArg returns a FLOW_ID or RUN_ID argument as Python's click.UUID gives
// it to the command: stripped of surrounding whitespace and, if it is a
// UUID, in canonical form (see parseUUID), which is how the Python CLI
// sends and echoes it. An argument that is not a UUID, which click rejects
// as a usage error, is returned as given.
func uuidArg(arg string) string {
	if id, ok := parseUUID(strings.TrimSpace(arg)); ok {
		return id
	}
	return arg
}
