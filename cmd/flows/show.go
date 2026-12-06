// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// ShowCmd represents the flows show command
var ShowCmd = &cobra.Command{
	Use:   "show FLOW_ID",
	Short: "Show details of a Globus Flow",
	Long: `Display detailed information about a specific flow.

This includes the flow's metadata, definition, input schema, and run statistics.

Examples:
  # Show flow details
  globus flows show FLOW_ID

  # Show flow with JSON output
  globus flows show FLOW_ID --format json`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsShow,
}

func runFlowsShow(cmd *cobra.Command, args []string) error {
	flowID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Build a v4 Flows client authorized for the current profile.
	flowsClient, err := getClient(ctx)
	if err != nil {
		return err
	}

	// Get flow
	flow, err := flowsClient.GetFlow(ctx, flowID)
	if err != nil {
		return fmt.Errorf("error getting flow: %w", err)
	}

	// Format output
	format := viper.GetString("format")
	out := cmd.OutOrStdout()

	if format == "text" {
		// Text output - human readable
		fmt.Fprintf(out, "Flow Details\n")
		fmt.Fprintf(out, "============\n\n")

		fmt.Fprintf(out, "Flow ID:       %s\n", flow.ID)
		fmt.Fprintf(out, "Title:         %s\n", flow.Title)
		if flow.Description != "" {
			fmt.Fprintf(out, "Description:   %s\n", flow.Description)
		}
		fmt.Fprintf(out, "Owner:         %s\n", flow.OwnerID)
		fmt.Fprintf(out, "Created:       %s\n", flow.Created.Format(time.RFC3339))
		fmt.Fprintf(out, "Updated:       %s\n", flow.Updated.Format(time.RFC3339))

		// Display definition
		if flow.Definition != nil {
			if err := printIndentedJSON(out, "\nDefinition:", flow.Definition); err != nil {
				return err
			}
		}

		// Display input schema
		if flow.InputSchema != nil {
			if err := printIndentedJSON(out, "\nInput Schema:", flow.InputSchema); err != nil {
				return err
			}
		}
	} else {
		// JSON or CSV output
		formatter := output.NewFormatter(format, out)
		headers := []string{"ID", "Title", "Description", "OwnerID", "Created", "Updated"}
		if err := formatter.FormatOutput(flow, headers); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
	}

	return nil
}

// printIndentedJSON writes the label line, then v as the Python CLI's JSON
// printer writes it, json.dumps(v, indent=2, sort_keys=True), with every line
// indented two spaces.
func printIndentedJSON(w io.Writer, label string, v interface{}) error {
	doc, err := output.MarshalPython(v, true)
	if err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}
	_, err = fmt.Fprintf(w, "%s\n  %s\n", label, strings.ReplaceAll(string(doc), "\n", "\n  "))
	return err
}
