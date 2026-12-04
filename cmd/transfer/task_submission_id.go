// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package transfer

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// submissionIDDoc is the Transfer submission_id document
// ({"DATA_TYPE": "submission_id", "value": ...}) that the Python CLI prints
// for json and unix output.
type submissionIDDoc struct {
	DataType string `json:"DATA_TYPE"`
	Value    string `json:"value"`
}

// taskGenerateSubmissionIDCmd returns the `task generate-submission-id`
// command (Python globus-cli `globus task generate-submission-id`).
func taskGenerateSubmissionIDCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "generate-submission-id",
		Short: "Get a task submission ID",
		Long: `Generate a new task submission ID for use in "globus transfer" and
"globus delete". Submission IDs allow you to safely retry submission of a task
in the presence of network errors. No matter how many times you submit a task
with a given ID, it will only be accepted and executed once. The response
status may change between submissions.

Important Note: submission IDs are not the same as task IDs.

When text output is requested, the generated UUID is the only output.

Example:
  sub_id="$(globus task generate-submission-id)"
  globus transfer --submission-id "$sub_id" ...`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			transferClient, err := getClient(ctx)
			if err != nil {
				return err
			}

			id, err := transferClient.GetSubmissionID(ctx)
			if err != nil {
				return fmt.Errorf("failed to get submission ID: %w", err)
			}

			// Text output is the bare UUID, so the command composes in shell
			// substitutions. json/unix (and --jmespath) get the service
			// document, as in the Python CLI.
			formatter := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
			if formatter.Format == output.FormatText {
				fmt.Fprintln(cmd.OutOrStdout(), id)
				return nil
			}
			doc := submissionIDDoc{DataType: "submission_id", Value: id}
			return formatter.FormatOutput(doc, []string{"DataType", "Value"})
		},
	}
}
