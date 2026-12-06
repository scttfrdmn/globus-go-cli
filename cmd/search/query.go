// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/search"
)

// readJSONArg resolves a [JSON_FILE|JSON|file:JSON_FILE] argument into raw
// JSON bytes, as the Python CLI's JSONStringOrFile does: a "file:" prefix, an
// existing path, or "-" (stdin) is read and must contain JSON; anything else
// is parsed as inline JSON.
func readJSONArg(arg string, stdin io.Reader) ([]byte, error) {
	path := ""
	switch {
	case strings.HasPrefix(arg, "file:"):
		path = strings.TrimPrefix(arg, "file:")
	case arg == "-":
		path = "-"
	default:
		if _, err := os.Stat(arg); err == nil {
			path = arg
		}
	}

	switch path {
	case "":
		if !json.Valid([]byte(arg)) {
			// Python's heuristic: what looks like JSON is reported as bad
			// JSON, anything else as a missing file.
			if strings.HasPrefix(arg, "{") {
				return nil, fmt.Errorf("parameter value did not contain valid JSON")
			}
			return nil, fmt.Errorf("FileNotFound: %s does not exist", arg)
		}
		return []byte(arg), nil
	case "-":
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("could not read stdin: %w", err)
		}
		if !json.Valid(data) {
			return nil, fmt.Errorf("stdin did not contain valid JSON")
		}
		return data, nil
	default:
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("FileNotFound: %s does not exist", path)
		}
		if err != nil {
			return nil, fmt.Errorf("could not read %s: %w", path, err)
		}
		if !json.Valid(data) {
			return nil, fmt.Errorf("%s did not contain valid JSON", path)
		}
		return data, nil
	}
}

// defaultQueryLimit is the limit the Python CLI sends with a -q query when
// --limit is not given.
const defaultQueryLimit = 10

var (
	queryString              string
	queryDocument            string
	queryLimit               int
	queryOffset              int
	queryAdvanced            bool
	queryBypassVisibleTo     bool
	queryFilterPrincipalSets string
)

// QueryCmd represents the search query command
var QueryCmd = &cobra.Command{
	Use:   "query INDEX_ID",
	Short: "Query a Globus Search index",
	Long: `Query a Globus Search index by ID using either a simple query string, or a
complex query document. Exactly one of -q or --query-document must be
provided.

With -q, the query is a GET of /v1/index/INDEX_ID/search with the query string
and options as query parameters (limit 10 unless --limit is given). With
--query-document, the document is POSTed to /v1/index/INDEX_ID/search as given,
including fields this CLI doesn't know about.

If a query document and command-line options are provided, the options used
will override any options which were present on the query document.

Text output shows only the subject which identifies each matching document,
one per line. For more complete output, use --format json, which prints the
whole response document.

Examples:
  # Simple keyword search
  globus search query INDEX_ID -q "climate data"

  # Limit results
  globus search query INDEX_ID -q "research" --limit 20

  # Advanced query syntax
  globus search query INDEX_ID -q 'subject:biology' --advanced

  # A query document (from a file, or - for stdin), with a CLI limit
  globus search query INDEX_ID --query-document query.json --limit 5

  # JSON output for scripting
  globus search query INDEX_ID -q "data" --format json`,
	Args: cobra.ExactArgs(1),
	RunE: runSearchQuery,
}

func init() {
	QueryCmd.Flags().StringVarP(&queryString, "query", "q", "", "The query-string to use to search the index")
	QueryCmd.Flags().StringVar(&queryDocument, "query-document", "", "A complete query document to use to search the index (inline JSON, a path, or file:PATH). Use the special value '-' to read from stdin instead of a file")
	QueryCmd.Flags().IntVar(&queryLimit, "limit", 0, "Limit the number of results to return (with -q, 10 if not given)")
	QueryCmd.Flags().IntVar(&queryOffset, "offset", 0, "Offset into the results, for pagination (not in the Python CLI)")
	QueryCmd.Flags().BoolVar(&queryAdvanced, "advanced", false, "Perform the search using the advanced query syntax")
	QueryCmd.Flags().BoolVar(&queryBypassVisibleTo, "bypass-visible-to", false, "Bypass the visible_to restriction on searches. This option is only available to the admins of an index")
	QueryCmd.Flags().StringVar(&queryFilterPrincipalSets, "filter-principal-sets", "", "A principal-sets filter to apply to the results, allowing filtering by predefined sets of identities or groups. Supplied as a comma-delimited list")
}

func runSearchQuery(cmd *cobra.Command, args []string) error {
	indexID := args[0]
	flags := cmd.Flags()
	docGiven := flags.Changed("query-document")

	// Python's mutex_option_group: an empty -q doesn't count as given.
	if queryString != "" && docGiven {
		return fmt.Errorf("-q and --query-document are mutually exclusive")
	}

	var (
		method = http.MethodGet
		query  url.Values
		body   json.RawMessage
	)
	switch {
	case queryString != "":
		query = searchQueryParams(flags)
	case docGiven:
		doc, err := searchQueryDocument(cmd)
		if err != nil {
			return err
		}
		method, body = http.MethodPost, doc
	default:
		return fmt.Errorf("either '-q' or '--query-document' must be provided")
	}

	out := cmd.OutOrStdout()
	formatter := output.NewFormatter(viper.GetString("format"), out)
	if formatter.Format == output.FormatText {
		output.PrintCommandHint(out, cmd.ErrOrStderr(),
			"Text output for queries only shows the 'subject' which identifies each document.\n"+
				"For more complete output, use `--format JSON`")
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	raw, err := doRaw(ctx, method, "/index/"+url.PathEscape(indexID)+"/search", query, body)
	if err != nil {
		return fmt.Errorf("error executing search: %w", err)
	}
	return printSearchResults(formatter, raw)
}

// pyBool writes a boolean query parameter as the Python SDK does: requests
// encodes it as str(value).
func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// searchQueryParams builds the query parameters of a -q search as Python's
// SearchClient.search does for the CLI: q, limit (10 unless --limit is
// given), advanced (always, True or False), and filter_principal_sets and
// bypass_visible_to when set. offset, a Go extension, is sent when given.
func searchQueryParams(flags *pflag.FlagSet) url.Values {
	limit := defaultQueryLimit
	if flags.Changed("limit") {
		limit = queryLimit
	}
	params := url.Values{
		"q":        {queryString},
		"limit":    {strconv.Itoa(limit)},
		"advanced": {pyBool(queryAdvanced)},
	}
	if flags.Changed("offset") {
		params.Set("offset", strconv.Itoa(queryOffset))
	}
	// Python sends the comma-delimited list joined back with commas, and
	// nothing for an empty one.
	if queryFilterPrincipalSets != "" {
		params.Set("filter_principal_sets", queryFilterPrincipalSets)
	}
	if queryBypassVisibleTo {
		params.Set("bypass_visible_to", pyBool(true))
	}
	return params
}

// principalSets splits --filter-principal-sets as Python's CommaDelimitedList
// does: on every comma, with "" meaning the empty list.
func principalSets(value string) []string {
	if value == "" {
		return []string{}
	}
	return strings.Split(value, ",")
}

// searchQueryDocument reads --query-document and merges the command-line
// options into it, as the Python CLI does: --limit (and the Go --offset) when
// given, advanced and bypass_visible_to when their flags are set, and
// filter_principal_sets when given, each replacing the document's value. The
// rest of the document is sent as given, so fields the SDK doesn't model
// reach the service.
func searchQueryDocument(cmd *cobra.Command) (json.RawMessage, error) {
	raw, err := readJSONArg(queryDocument, cmd.InOrStdin())
	if err != nil {
		return nil, fmt.Errorf("failed to read query document: %w", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, fmt.Errorf("--query-document must be a JSON object")
	}

	flags := cmd.Flags()
	if flags.Changed("limit") {
		doc["limit"] = json.RawMessage(strconv.Itoa(queryLimit))
	}
	if flags.Changed("offset") {
		doc["offset"] = json.RawMessage(strconv.Itoa(queryOffset))
	}
	if queryAdvanced {
		doc["advanced"] = json.RawMessage("true")
	}
	if queryBypassVisibleTo {
		doc["bypass_visible_to"] = json.RawMessage("true")
	}
	if flags.Changed("filter-principal-sets") {
		sets, err := json.Marshal(principalSets(queryFilterPrincipalSets))
		if err != nil {
			return nil, fmt.Errorf("failed to encode --filter-principal-sets: %w", err)
		}
		doc["filter_principal_sets"] = sets
	}

	merged, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("failed to encode query document: %w", err)
	}
	return merged, nil
}

// printSearchResults prints a search response document. Text output is the
// subject of each result, one per line, as Python prints it. -F json (and
// --jmespath) prints the whole document as returned, as Python's JSON printer
// writes it. CSV and unix output are rows of the results.
func printSearchResults(formatter *output.Formatter, raw json.RawMessage) error {
	switch formatter.Format {
	case output.FormatText:
		var results struct {
			GMeta []struct {
				Subject string `json:"subject"`
			} `json:"gmeta"`
		}
		if err := json.Unmarshal(raw, &results); err != nil {
			return fmt.Errorf("failed to decode search results: %w", err)
		}
		for _, result := range results.GMeta {
			if _, err := fmt.Fprintln(formatter.Writer, result.Subject); err != nil {
				return err
			}
		}
		return nil
	case output.FormatJSON:
		if err := formatter.FormatOutput(raw, nil); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		return nil
	default:
		var results search.SearchResults
		if err := json.Unmarshal(raw, &results); err != nil {
			return fmt.Errorf("failed to decode search results: %w", err)
		}
		if err := formatter.FormatOutput(results.GMeta, []string{"Subject", "Content", "Entries"}); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		return nil
	}
}
