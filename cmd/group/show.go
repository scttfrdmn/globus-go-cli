// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// ShowCmd represents the group show command (Python globus-cli 3.45.0).
var ShowCmd = &cobra.Command{
	Use:   "show GROUP_ID",
	Short: "Show a group definition",
	Long:  `Show a group definition.`,
	Args:  cobra.ExactArgs(1),
	RunE:  runShowGroup,
}

// runShowGroup shows a group as the Python CLI's group show does: the group
// document with the caller's memberships (include=my_memberships), printed
// as a record of GROUP_FIELDS, or GROUP_FIELDS_W_SUBSCRIPTION when the group
// has a subscription.
func runShowGroup(cmd *cobra.Command, args []string) error {
	groupID, ok := canonicalUUID(args[0])
	if !ok {
		return fmt.Errorf("Invalid value for 'GROUP_ID': '%s' is not a valid UUID.", args[0])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	group, err := getDoc(ctx, "/groups/"+groupID, url.Values{"include": {"my_memberships"}})
	if err != nil {
		return fmt.Errorf("error getting group: %w", err)
	}

	f := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
	if f.Format == output.FormatJSON || f.Format == output.FormatUnix {
		return f.FormatOutput(group, nil)
	}

	fields := groupFields
	if group["subscription_id"] != nil {
		fields = groupFieldsWithSubscription
	}
	return output.WriteRecord(cmd.OutOrStdout(), docRecord(group, fields))
}
