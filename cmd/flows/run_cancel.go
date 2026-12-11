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

// RunCancelCmd represents the flows run cancel command
var RunCancelCmd = &cobra.Command{
	Use:   "cancel RUN_ID",
	Short: "Cancel a flow run",
	Long: `Cancel an active flow run.

This attempts to gracefully cancel a running flow execution. The flow's
cancellation logic will be invoked if defined.

Examples:
  # Cancel a run
  globus flows run cancel RUN_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsRunCancel,
}

func runFlowsRunCancel(cmd *cobra.Command, args []string) error {
	runID := uuidArg(args[0])

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}

	// Cancel the run (POST /runs/{run_id}/cancel) and print the run document
	// the service returns as the Python CLI does: a record of
	// flow_run_format_fields.
	raw, err := doRaw(ctx, client, http.MethodPost, "/runs/"+url.PathEscape(runID)+"/cancel", nil, nil)
	if err != nil {
		return fmt.Errorf("error canceling run: %w", forRun(ctx, err, runID))
	}
	return displayRecord(ctx, cmd, raw, runFields)
}
