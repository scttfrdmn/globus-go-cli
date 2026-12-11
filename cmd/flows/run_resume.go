// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/consents"
	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// runResumeSkipInactiveReasonCheck is the flows run resume
// --skip-inactive-reason-check flag.
var runResumeSkipInactiveReasonCheck bool

// RunResumeCmd represents the flows run resume command
var RunResumeCmd = &cobra.Command{
	Use:   "resume RUN_ID",
	Short: "Resume a flow run",
	Long: `Resume a paused or inactive flow run.

Before resuming a run that is inactive because it needs a consent or other
authentication (its details are a Globus Auth requirements error), the run's
"inactive reason" is checked, as in the Python CLI. If you have not granted
the consent it needs, or it needs a session update, the command prints the
"globus session" command to run and exits with status 4 without resuming the
run. After a session update, resume the run with --skip-inactive-reason-check.

As in the Python CLI, the run is resumed with a token for its flow's own
scope. If you have none, the command exits with status 4 and asks you to run
"globus login --flow FLOW_ID" first.

Text output is a record of the resumed run, with principals shown as
usernames; JSON output is the run document as the service returns it.

Examples:
  # Resume a run
  globus flows run resume RUN_ID

  # Resume a run without checking its inactive reason
  globus flows run resume --skip-inactive-reason-check RUN_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsRunResume,
}

func init() {
	RunResumeCmd.Flags().BoolVar(&runResumeSkipInactiveReasonCheck, "skip-inactive-reason-check", false,
		`Skip the check of the run's "inactive reason", which is used to determine what action is required to resume the run.`)
}

func runFlowsRunResume(cmd *cobra.Command, args []string) error {
	runID := uuidArg(args[0])

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}

	// Get the run (GET /runs/{run_id}) with the Flows token first, as the
	// Python CLI does even with --skip-inactive-reason-check, for the flow
	// it is a run of.
	runPath := "/runs/" + url.PathEscape(runID)
	raw, err := getRaw(ctx, client, runPath, nil)
	if err != nil {
		return fmt.Errorf("error getting run: %w", forRun(ctx, err, runID))
	}
	var run map[string]interface{}
	if err := json.Unmarshal(raw, &run); err != nil {
		return fmt.Errorf("failed to decode run: %w", err)
	}
	flowID, ok := run["flow_id"].(string)
	if !ok {
		return fmt.Errorf("the run has no flow_id")
	}

	// The run is resumed, as in the Python CLI (a SpecificFlowClient), with
	// the token for the flow's own scope, which `globus login --flow
	// FLOW_ID` stores; without it, a MissingLoginError names that command,
	// before the inactive reason is checked.
	flowClient, err := specificFlowClient(ctx, flowID)
	if err != nil {
		return err
	}

	// Unless told not to, check whether the run is inactive for auth
	// requirements the user has not met.
	if !runResumeSkipInactiveReasonCheck {
		epilog := "After updating your session, resume the run with\n\n" +
			"    globus flows run resume --skip-inactive-reason-check " + runID + "\n"
		if err := consents.CheckInactiveReason(ctx, runInactiveReason(run), consents.AuthClientFunc(getAuthClient), "run", epilog); err != nil {
			return err
		}
	}

	// Resume the run (POST /runs/{run_id}/resume) and print the run document
	// the service returns as the Python CLI does: a record of
	// flow_run_format_fields.
	raw, err = doRaw(ctx, flowClient, http.MethodPost, runPath+"/resume", nil, nil)
	if err != nil {
		return fmt.Errorf("error resuming run: %w", forFlow(err, flowID))
	}
	return displayRecord(ctx, cmd, raw, runFields)
}

// runInactiveReason is the Python CLI's _get_inactive_reason for a run
// document: the Globus Auth Requirements Error that the details of an
// INACTIVE run are, or nil if the run is not inactive or its details are
// not one.
func runInactiveReason(run map[string]interface{}) *errhooks.GARE {
	if run["status"] != "INACTIVE" {
		return nil
	}
	details, ok := run["details"].(map[string]interface{})
	if !ok {
		return nil
	}
	return errhooks.ToGARE(details)
}
