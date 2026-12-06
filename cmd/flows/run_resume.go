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

// RunResumeCmd represents the flows run resume command
var RunResumeCmd = &cobra.Command{
	Use:   "resume RUN_ID",
	Short: "Resume a flow run",
	Long: `Resume a paused or inactive flow run.

Examples:
  # Resume a run
  globus flows run resume RUN_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsRunResume,
}

func runFlowsRunResume(cmd *cobra.Command, args []string) error {
	runID := args[0]

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}

	// Resume the run (POST /runs/{run_id}/resume) and print the run document
	// the service returns as the Python CLI does: a record of
	// flow_run_format_fields.
	raw, err := doRaw(ctx, client, http.MethodPost, "/runs/"+url.PathEscape(runID)+"/resume", nil, nil)
	if err != nil {
		return fmt.Errorf("error resuming run: %w", err)
	}
	return displayRecord(ctx, cmd, raw, runFields)
}
