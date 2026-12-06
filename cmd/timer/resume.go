// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package timer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/consents"
	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// resumeSkipInactiveReasonCheck is the timer resume
// --skip-inactive-reason-check flag.
var resumeSkipInactiveReasonCheck bool

// ResumeCmd represents the timer resume command
var ResumeCmd = &cobra.Command{
	Use:   "resume TIMER_ID",
	Short: "Resume a paused timer",
	Long: `Resume a timer.

Before resuming a timer that is inactive because it needs a consent or other
authentication, the timer's "inactive reason" is checked, as in the Python
CLI. If you have not granted the consent it needs, or it needs a session
update, the command prints the "globus session" command to run and exits with
status 4 without resuming the timer. After a session update, resume the timer
with --skip-inactive-reason-check. A timer that was inactive for such a reason
is resumed with your current credentials replacing its own.

Text output is the message the service returns; JSON output is its response
document.

Examples:
  # Resume a paused timer
  globus timer resume TIMER_ID

  # Resume a timer without checking its inactive reason
  globus timer resume --skip-inactive-reason-check TIMER_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runResumeTimer,
}

func init() {
	ResumeCmd.Flags().BoolVar(&resumeSkipInactiveReasonCheck, "skip-inactive-reason-check", false,
		`Skip the check of the timer's "inactive reason", which is used to determine if additional steps are required to successfully resume the timer.`)
}

func runResumeTimer(cmd *cobra.Command, args []string) error {
	timerID := args[0]

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}

	// Get the timer (GET /jobs/{job_id}) for its inactive reason, which,
	// unless told not to, is checked for auth requirements the user has not
	// met.
	jobPath := "/jobs/" + url.PathEscape(timerID)
	raw, err := doRaw(ctx, client, http.MethodGet, jobPath, nil)
	if err != nil {
		return fmt.Errorf("error getting timer: %w", err)
	}
	gare, err := timerInactiveReason(raw)
	if err != nil {
		return err
	}
	if !resumeSkipInactiveReasonCheck {
		epilog := "After updating your session, resume the timer with:\n\n" +
			"    globus timer resume --skip-inactive-reason-check " + timerID + "\n"
		if err := consents.CheckInactiveReason(ctx, gare, getAuthClient, "timer", epilog); err != nil {
			return err
		}
	}

	// Resume the timer (POST /jobs/{job_id}/resume). As in the Python CLI,
	// the user's credentials replace the timer's when it is inactive for
	// auth requirements, and not otherwise.
	body := map[string]interface{}{"update_credentials": gare != nil}
	raw, err = doRaw(ctx, client, http.MethodPost, jobPath+"/resume", body)
	if err != nil {
		return fmt.Errorf("error resuming timer: %w", err)
	}
	return displayMessage(cmd, raw)
}

// timerInactiveReason is the Python CLI's _get_inactive_reason for a timer
// document: the Globus Auth Requirements Error that is the detail of the
// inactive_reason of an inactive timer whose cause is
// globus_auth_requirements, or nil.
func timerInactiveReason(raw json.RawMessage) (*errhooks.GARE, error) {
	var timer map[string]interface{}
	if err := json.Unmarshal(raw, &timer); err != nil {
		return nil, fmt.Errorf("failed to decode timer: %w", err)
	}
	if timer["status"] != "inactive" {
		return nil, nil
	}
	reason, _ := timer["inactive_reason"].(map[string]interface{})
	if reason["cause"] != "globus_auth_requirements" {
		return nil, nil
	}
	detail, _ := reason["detail"].(map[string]interface{})
	return errhooks.ToGARE(detail), nil
}

// displayMessage prints a response document as the Python CLI's
// display(response, text_mode=display.RAW, simple_text=response["message"])
// does: -F json (and --jmespath) and the other formats print the document,
// text prints its message.
func displayMessage(cmd *cobra.Command, raw json.RawMessage) error {
	var doc interface{}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&doc); err != nil {
			return fmt.Errorf("failed to decode response: %w", err)
		}
	}
	out := cmd.OutOrStdout()
	f := output.NewFormatter(viper.GetString("format"), out)
	if f.Format != output.FormatText {
		if err := f.FormatOutput(doc, nil); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		return nil
	}
	var message interface{}
	if obj, ok := doc.(map[string]interface{}); ok {
		message = obj["message"]
	}
	fmt.Fprintln(out, output.PyStr(message))
	return nil
}
