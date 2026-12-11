// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/flows"
)

var (
	startInputFile string
	startInputJSON string
	startLabel     string
	startTags      []string
	startManagers  []string
	startMonitors  []string
	startNotify    []string
	startWait      bool
)

// StartCmd represents the flows start command
var StartCmd = &cobra.Command{
	Use:   "start FLOW_ID",
	Short: "Start a flow execution",
	Long: `Start a new execution (run) of a flow with the specified input.

The input must conform to the flow's input schema. You can provide input
from a JSON file or as a JSON string on the command line.

As in the Python CLI, the run is started with a token for the flow's own
scope. If you have none, the command exits with status 4 and asks you to run
"globus login --flow FLOW_ID" first.

Text output is a record of the new run, with principals shown as usernames;
JSON output is the run document as the service returns it. With --wait, the
run is printed once it has ended.

Examples:
  # Start a flow from an input file
  globus flows start FLOW_ID --input-file input.json

  # Start with inline JSON input
  globus flows start FLOW_ID --input '{"param1": "value1"}'

  # Start with label and tags
  globus flows start FLOW_ID --input-file input.json \
    --label "Production run" \
    --tags "production,automated"

  # Start and wait for completion
  globus flows start FLOW_ID --input-file input.json --wait`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsStart,
}

func init() {
	StartCmd.Flags().StringVar(&startInputFile, "input-file", "", "Path to input JSON file")
	StartCmd.Flags().StringVar(&startInputJSON, "input", "", "Input as JSON string")
	StartCmd.Flags().StringVar(&startLabel, "label", "", "Label for this run")
	StartCmd.Flags().StringSliceVar(&startTags, "tags", []string{}, "Comma-separated tags")
	StartCmd.Flags().StringArrayVar(&startManagers, "manager", nil, "A principal that may manage the execution of the run (repeatable)")
	StartCmd.Flags().StringArrayVar(&startMonitors, "monitor", nil, "A principal that may monitor the execution of the run (repeatable)")
	StartCmd.Flags().StringSliceVar(&startNotify, "activity-notification-policy", nil, "Comma-separated run statuses that trigger notifications (INACTIVE, SUCCEEDED, FAILED)")
	StartCmd.Flags().BoolVar(&startWait, "wait", false, "Wait for the run to end, then print it")
}

func runFlowsStart(cmd *cobra.Command, args []string) error {
	flowID := uuidArg(args[0])

	// Validate input
	if startInputFile == "" && startInputJSON == "" {
		return fmt.Errorf("either --input-file or --input must be provided")
	}
	if startInputFile != "" && startInputJSON != "" {
		return fmt.Errorf("cannot specify both --input-file and --input")
	}

	// Read input
	var inputJSON []byte
	var err error

	if startInputFile != "" {
		inputJSON, err = os.ReadFile(startInputFile)
		if err != nil {
			return fmt.Errorf("failed to read input file: %w", err)
		}
	} else {
		inputJSON = []byte(startInputJSON)
	}

	// Parse input
	var input map[string]interface{}
	if err := json.Unmarshal(inputJSON, &input); err != nil {
		return fmt.Errorf("failed to parse input JSON: %w", err)
	}

	// Create context with timeout
	var ctx context.Context
	var cancel context.CancelFunc
	if startWait {
		// Longer timeout for waiting
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Minute)
	} else {
		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	}
	defer cancel()

	// As in the Python CLI (a SpecificFlowClient), the run is started with
	// the token for the flow's own scope, which `globus login --flow
	// FLOW_ID` stores; without it, a MissingLoginError names that command.
	flowClient, err := specificFlowClient(ctx, flowID)
	if err != nil {
		return err
	}

	// Build run input. In v4 the flow ID is passed to RunFlow directly and the
	// first-state input goes under Body.
	runInput := &flows.FlowInput{
		Body:        input,
		Label:       startLabel,
		Tags:        startTags,
		RunManagers: startManagers,
		RunMonitors: startMonitors,
	}
	if len(startNotify) > 0 {
		runInput.ActivityNotificationPolicy = &flows.RunActivityNotificationPolicy{Status: startNotify}
	}

	// Start the flow (POST /flows/{flow_id}/run) and print the run document
	// the service returns as the Python CLI does: a record of
	// flow_run_format_fields. An auth requirements error suggests the
	// command that also renews the flow's own token (FlowScopeInjector).
	raw, err := doRaw(ctx, flowClient, http.MethodPost, "/flows/"+url.PathEscape(flowID)+"/run", nil, runInput)
	if err != nil {
		return fmt.Errorf("error starting flow: %w", forFlow(err, flowID))
	}

	// --wait (not in the Python CLI) prints the run once it has ended
	// instead, polling it with the Flows token.
	if startWait {
		client, err := rawClient(ctx)
		if err != nil {
			return err
		}
		raw, err = waitForRun(ctx, cmd, client, raw)
		if err != nil {
			return err
		}
	}
	return displayRecord(ctx, cmd, raw, runFields)
}

// startPollInterval is how often start --wait polls the run. It is a
// variable so tests can shorten it.
var startPollInterval = 5 * time.Second

// endedRunStatuses are the statuses of a run that has ended.
var endedRunStatuses = map[string]bool{"SUCCEEDED": true, "FAILED": true, "ENDED": true}

// runStatus is the part of a run document waitForRun reads.
type runStatus struct {
	RunID  string `json:"run_id"`
	Status string `json:"status"`
}

// waitForRun polls GET /runs/{run_id} for the run of the run document raw
// until the run has ended, and returns the last run document.
func waitForRun(ctx context.Context, cmd *cobra.Command, client *core.Client, raw json.RawMessage) (json.RawMessage, error) {
	var run runStatus
	if err := json.Unmarshal(raw, &run); err != nil {
		return nil, fmt.Errorf("failed to decode run: %w", err)
	}
	if run.RunID == "" {
		return nil, fmt.Errorf("the started run has no run_id")
	}
	output.PrintCommandHint(cmd.OutOrStdout(), cmd.ErrOrStderr(), fmt.Sprintf("Waiting for run %s to complete...", run.RunID))
	for !endedRunStatuses[run.Status] {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("error waiting for flow completion: %w", ctx.Err())
		case <-time.After(startPollInterval):
		}
		var err error
		raw, err = getRaw(ctx, client, "/runs/"+url.PathEscape(run.RunID), nil)
		if err != nil {
			return nil, fmt.Errorf("error waiting for flow completion: %w", err)
		}
		if err := json.Unmarshal(raw, &run); err != nil {
			return nil, fmt.Errorf("failed to decode run: %w", err)
		}
	}
	return raw, nil
}
