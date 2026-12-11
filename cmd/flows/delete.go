// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var deleteYes bool

// DeleteCmd represents the flows delete command
var DeleteCmd = &cobra.Command{
	Use:   "delete FLOW_ID",
	Short: "Delete a Globus Flow",
	Long: `Delete a flow that you own.

WARNING: This action cannot be undone. All flow metadata and definition
will be permanently deleted. Existing run history will be preserved.

Examples:
  # Delete a flow (with confirmation)
  globus flows delete FLOW_ID

  # Delete without confirmation prompt
  globus flows delete FLOW_ID --yes`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsDelete,
}

func init() {
	DeleteCmd.Flags().BoolVarP(&deleteYes, "yes", "y", false, "Skip confirmation prompt")
}

func runFlowsDelete(cmd *cobra.Command, args []string) error {
	flowID := uuidArg(args[0])

	// Confirm deletion unless --yes flag is set
	if !deleteYes {
		fmt.Fprintf(os.Stderr, "Are you sure you want to delete flow %s? This cannot be undone.\n", flowID)
		fmt.Fprintf(os.Stderr, "Type 'yes' to confirm: ")

		reader := bufio.NewReader(os.Stdin)
		response, err := reader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("failed to read confirmation: %w", err)
		}

		response = strings.TrimSpace(strings.ToLower(response))
		if response != "yes" {
			fmt.Println("Deletion cancelled.")
			return nil
		}
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}

	// Delete the flow (DELETE /flows/{flow_id}) and print the deleted flow
	// document the service returns as the Python CLI does: a record of
	// whether it was deleted, then flow_format_fields.
	raw, err := doRaw(ctx, client, http.MethodDelete, "/flows/"+url.PathEscape(flowID), nil, nil)
	if err != nil {
		return fmt.Errorf("error deleting flow: %w", forFlow(err, flowID))
	}
	return displayRecord(ctx, cmd, raw, deletedFlowFields)
}
