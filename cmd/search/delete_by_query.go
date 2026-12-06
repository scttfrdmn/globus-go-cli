// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// DeleteByQueryCmd returns the `search delete-by-query INDEX_ID` command
// (Python globus-cli `globus search delete-by-query`).
func DeleteByQueryCmd() *cobra.Command {
	var (
		q             string
		queryDocument string
		advanced      bool
	)

	cmd := &cobra.Command{
		Use:   "delete-by-query INDEX_ID",
		Short: "Perform a delete-by-query",
		Long: `Perform a Delete-By-Query on a Globus Search index using either a simple
query string or a complex query document. The operation will be submitted as a
task and can be monitored via the task_id returned.

At least one of -q or --query-document must be provided. If a query document
and command-line options are provided, the options used will override any
options which were present on the query document.

Examples:
  globus search delete-by-query INDEX_ID -q 'subject:old-*'
  globus search delete-by-query INDEX_ID --query-document query.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			indexID := args[0]

			var doc map[string]interface{}
			switch {
			case q != "":
				doc = map[string]interface{}{"q": q}
			case queryDocument != "":
				raw, err := readJSONArg(queryDocument, cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("failed to read query document: %w", err)
				}
				if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
					return fmt.Errorf("--query-document must be a JSON object")
				}
			default:
				return fmt.Errorf("either '-q' or '--query-document' must be provided")
			}
			if advanced {
				doc["advanced"] = true
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			searchClient, err := getClient(ctx)
			if err != nil {
				return err
			}

			resp, err := searchClient.DeleteByQuery(ctx, indexID, doc)
			if err != nil {
				return fmt.Errorf("error submitting delete-by-query: %w", err)
			}

			formatter := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
			if formatter.Format != output.FormatText {
				return formatter.FormatOutput(resp, []string{"TaskID"})
			}
			// Python's record layout: keys padded to the longest key + 2.
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "Message: delete-by-query task successfully submitted")
			fmt.Fprintf(out, "Task ID: %s\n", resp.TaskID)
			return nil
		},
	}

	cmd.Flags().StringVarP(&q, "query", "q", "", "The query-string to use to search the index")
	cmd.Flags().StringVar(&queryDocument, "query-document", "", "A complete query document to use to search the index (inline JSON, a path, or file:PATH)")
	cmd.Flags().BoolVar(&advanced, "advanced", false, "Perform the search using the advanced query syntax")
	cmd.MarkFlagsMutuallyExclusive("query", "query-document")

	return cmd
}
