// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package compute

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// TaskShowCmd represents the compute task show command
var TaskShowCmd = &cobra.Command{
	Use:   "show TASK_ID",
	Short: "Show status and results of a task",
	Long: `Display detailed information about a task execution.

This includes the task's status, result (if completed), and any error
information if the task failed.

Examples:
  # Show task status
  globus compute task show TASK_ID

  # Show task with JSON output
  globus compute task show TASK_ID --format json`,
	Args: cobra.ExactArgs(1),
	RunE: runTaskShow,
}

func runTaskShow(cmd *cobra.Command, args []string) error {
	taskID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Build a v4 Compute client authorized for the current profile.
	computeClient, err := getClient(ctx)
	if err != nil {
		return err
	}

	// Get task status (GET /v2/tasks/{id}); the response is an open-ended document.
	taskStatus, err := computeClient.GetTask(ctx, taskID)
	if err != nil {
		return fmt.Errorf("error getting task status: %w", err)
	}

	// Format output
	format := viper.GetString("format")
	out := cmd.OutOrStdout()

	if format == "text" {
		// Text output - human readable
		fmt.Fprintf(out, "Task Details\n")
		fmt.Fprintf(out, "============\n\n")

		id := mapStr(taskStatus, "task_id")
		if id == "" {
			id = taskID
		}
		fmt.Fprintf(out, "Task ID:       %s\n", id)
		fmt.Fprintf(out, "Status:        %s\n", mapStr(taskStatus, "status"))

		// Display result if available, as the JSON printer writes it:
		// json.dumps(result, indent=2, sort_keys=True), indented two spaces.
		if result, ok := taskStatus["result"]; ok && result != nil {
			resultJSON, err := output.MarshalPython(result, true)
			if err != nil {
				return fmt.Errorf("error formatting output: %w", err)
			}
			fmt.Fprintf(out, "\nResult:\n  %s\n", strings.ReplaceAll(string(resultJSON), "\n", "\n  "))
		}

		// Display exception if task failed
		if ex := mapStr(taskStatus, "exception"); ex != "" {
			fmt.Fprintf(out, "\nException:\n%s\n", ex)
		}
	} else {
		// JSON or CSV output — emit the raw passthrough document.
		formatter := output.NewFormatter(format, out)
		headers := []string{"task_id", "status", "completion_t"}
		if err := formatter.FormatOutput(taskStatus, headers); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
	}

	return nil
}
