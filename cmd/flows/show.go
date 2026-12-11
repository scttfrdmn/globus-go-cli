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

// ShowCmd represents the flows show command
var ShowCmd = &cobra.Command{
	Use:   "show FLOW_ID",
	Short: "Show details of a Globus Flow",
	Long: `Display detailed information about a specific flow.

Text output is a record of the flow's ID, title, subtitle, description,
keywords, owner, authentication policy, subscription, timestamps and roles,
with principals shown as usernames. JSON output is the flow document as the
service returns it, including its definition and input schema.

Examples:
  # Show flow details
  globus flows show FLOW_ID

  # Show the flow document, with its definition and input schema
  globus flows show FLOW_ID --format json`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsShow,
}

// runFlowsShow shows a flow as the Python CLI's flows show does: GET
// /flows/{flow_id}, printed as a record of flow_format_fields.
func runFlowsShow(cmd *cobra.Command, args []string) error {
	flowID := uuidArg(args[0])

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}
	raw, err := getRaw(ctx, client, "/flows/"+url.PathEscape(flowID), nil)
	if err != nil {
		return fmt.Errorf("error getting flow: %w", forFlow(err, flowID))
	}
	return displayRecord(ctx, cmd, raw, flowFields)
}
