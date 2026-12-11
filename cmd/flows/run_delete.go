// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/spf13/cobra"
)

// RunDeleteCmd represents the flows run delete command
var RunDeleteCmd = &cobra.Command{
	Use:   "delete RUN_ID",
	Short: "Delete a flow run",
	Long: `Delete a flow run and its associated data.

Examples:
  # Delete a run
  globus flows run delete RUN_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsRunDelete,
}

func runFlowsRunDelete(cmd *cobra.Command, args []string) error {
	runID := uuidArg(args[0])

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}

	// Delete the run (POST /runs/{run_id}/release) and print the run document
	// the service returns as the Python CLI does: a record of
	// flow_run_format_fields.
	raw, err := doRaw(ctx, client, http.MethodPost, "/runs/"+url.PathEscape(runID)+"/release", nil, nil)
	if err != nil {
		return fmt.Errorf("error deleting run: %w", forRun(ctx, err, runID))
	}
	return displayRecord(ctx, cmd, raw, runFields)
}
