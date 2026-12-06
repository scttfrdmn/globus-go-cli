// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"fmt"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// ShowCmd represents the group show command
var ShowCmd = &cobra.Command{
	Use:   "show GROUP_ID",
	Short: "Show details for a specific group",
	Long: `Show detailed information about a specific Globus group.

This displays comprehensive information including group metadata, policies,
membership counts, and administrative settings.

Examples:
  # Show group details
  globus group show 12345678-1234-1234-1234-123456789abc

  # Show with JSON output
  globus group show 12345678-1234-1234-1234-123456789abc --format=json

Output Formats:
  --format=text    Human-readable output (default)
  --format=json    JSON format
  --format=csv     CSV format`,
	Args: cobra.ExactArgs(1),
	RunE: runShowGroup,
}

func runShowGroup(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Build a v4 Groups client authorized for the current profile.
	groupsClient, err := getClient(ctx)
	if err != nil {
		return err
	}

	// Get group details (include memberships/policies via GetGroupOptions;
	// nil requests the default representation).
	group, err := groupsClient.GetGroup(ctx, groupID, nil)
	if err != nil {
		return fmt.Errorf("error getting group: %w", err)
	}

	// Format output
	format := viper.GetString("format")
	w := cmd.OutOrStdout()

	if format == "text" {
		// Text output - human readable
		fmt.Fprintf(w, "Group Information\n")
		fmt.Fprintf(w, "=================\n\n")
		fmt.Fprintf(w, "ID:              %s\n", group.ID)
		fmt.Fprintf(w, "Name:            %s\n", group.Name)
		fmt.Fprintf(w, "Description:     %s\n", group.Description)
		fmt.Fprintf(w, "Identity ID:     %s\n", group.IdentityID)
		fmt.Fprintf(w, "Member Count:    %d\n", group.MemberCount)
		fmt.Fprintf(w, "\nPermissions\n")
		fmt.Fprintf(w, "-----------\n")
		fmt.Fprintf(w, "Is Group Admin:  %v\n", group.IsGroupAdmin)
		fmt.Fprintf(w, "Is Member:       %v\n", group.IsMember)
		fmt.Fprintf(w, "\nSettings\n")
		fmt.Fprintf(w, "--------\n")
		fmt.Fprintf(w, "Public Group:    %v\n", group.PublicGroup)
		fmt.Fprintf(w, "Requires Agreement: %v\n", group.RequiresSignAgreement)
		if group.RequiresSignAgreement && group.SignAgreementMessage != "" {
			fmt.Fprintf(w, "Agreement Message: %s\n", group.SignAgreementMessage)
		}
		// Shown as by the Python CLI's group show.
		sessionEnforcement := "not strict"
		if group.EnforceSession {
			sessionEnforcement = "strict"
		}
		fmt.Fprintf(w, "Session Enforcement: %s\n", sessionEnforcement)
		terms := group.TermsAndConditions
		if terms == "" {
			terms = "None"
		}
		fmt.Fprintf(w, "Terms and Conditions: %s\n", terms)
		if group.ParentID != "" {
			fmt.Fprintf(w, "Parent Group ID: %s\n", group.ParentID)
		}
		fmt.Fprintf(w, "\nTimestamps\n")
		fmt.Fprintf(w, "----------\n")
		fmt.Fprintf(w, "Created:         %s\n", group.Created.Format(time.RFC3339))
		fmt.Fprintf(w, "Last Updated:    %s\n", group.LastUpdated.Format(time.RFC3339))
	} else {
		// JSON or CSV output
		formatter := output.NewFormatter(format, w)
		headers := []string{"ID", "Name", "Description", "IdentityID", "MemberCount", "IsGroupAdmin", "IsMember", "PublicGroup"}
		if err := formatter.FormatOutput(group, headers); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
	}

	return nil
}
