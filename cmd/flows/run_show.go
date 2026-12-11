// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/spf13/cobra"
)

var runShowIncludeFlowDescription bool

// RunShowCmd represents the flows run show command
var RunShowCmd = &cobra.Command{
	Use:   "show RUN_ID",
	Short: "Show details of a flow run",
	Long: `Display detailed information about a specific flow run.

Text output is a record of the run's ID, label, tags, status, timestamps,
flow and roles, with principals shown as usernames; with
--include-flow-description it includes the flow's subtitle, description and
keywords. JSON output is the run document as the service returns it,
including its details.

Examples:
  # Show run details
  globus flows run show RUN_ID

  # Show run with JSON output
  globus flows run show RUN_ID --format json`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsRunShow,
}

func init() {
	RunShowCmd.Flags().BoolVar(&runShowIncludeFlowDescription, "include-flow-description", false, "Include the flow's subtitle, description and keywords")
}

// runFlowsRunShow shows a run as the Python CLI's flows run show does: GET
// /runs/{run_id}, printed as a record of flow_run_format_fields.
func runFlowsRunShow(cmd *cobra.Command, args []string) error {
	runID := uuidArg(args[0])

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}
	// The Python SDK sends the flag only when it is given, as Python's
	// str(True).
	var query url.Values
	if runShowIncludeFlowDescription {
		query = url.Values{"include_flow_description": {"True"}}
	}
	raw, err := getRaw(ctx, client, "/runs/"+url.PathEscape(runID), query)
	if err != nil {
		return fmt.Errorf("error getting run: %w", forRun(ctx, err, runID))
	}
	return displayRecord(ctx, cmd, raw, runFields)
}
