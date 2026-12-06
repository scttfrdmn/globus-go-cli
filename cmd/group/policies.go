// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// PolicyCmd returns the policies command group for managing a group's policy
// settings (GET/PUT /groups/{id}/policies).
func PolicyCmd() *cobra.Command {
	policiesCmd := &cobra.Command{
		Use:   "policies",
		Short: "Manage group policies",
		Long: `Commands for viewing and updating the policy settings of a Globus group.

Group policies control high-assurance enforcement, visibility, join
requests, and signup fields.

Examples:
  # Show a group's policies
  globus group policies show GROUP_ID

  # Update a group's join-request policy
  globus group policies set GROUP_ID --join-requests`,
	}

	policiesCmd.AddCommand(policiesShowCmd())
	policiesCmd.AddCommand(policiesSetCmd())

	return policiesCmd
}

// policiesShowCmd shows a group's policy settings.
func policiesShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show GROUP_ID",
		Short: "Show a group's policy settings",
		Long: `Show the policy settings for a Globus group.

Examples:
  # Show group policies
  globus group policies show GROUP_ID

  # Show with JSON output
  globus group policies show GROUP_ID --format=json`,
		Args: cobra.ExactArgs(1),
		RunE: runPoliciesShow,
	}
}

func runPoliciesShow(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Build a v4 Groups client authorized for the current profile.
	groupsClient, err := getClient(ctx)
	if err != nil {
		return err
	}

	policies, err := groupsClient.GetGroupPolicies(ctx, groupID)
	if err != nil {
		return fmt.Errorf("error getting group policies: %w", err)
	}

	format := viper.GetString("format")

	if format == "text" {
		fmt.Fprintf(cmd.OutOrStdout(), "Group Policies\n")
		fmt.Fprintf(cmd.OutOrStdout(), "==============\n\n")
		fmt.Fprintf(cmd.OutOrStdout(), "Is High Assurance:        %v\n", policies.IsHighAssurance)
		fmt.Fprintf(cmd.OutOrStdout(), "Group Visibility:         %s\n", policies.GroupVisibility)
		fmt.Fprintf(cmd.OutOrStdout(), "Group Members Visibility: %s\n", policies.GroupMembersVisibility)
		fmt.Fprintf(cmd.OutOrStdout(), "Join Requests:            %v\n", policies.JoinRequests)
		fmt.Fprintf(cmd.OutOrStdout(), "Signup Fields:            %s\n", strings.Join(policies.SignupFields, ", "))
		if policies.AuthenticationAssuranceTimeout != nil {
			fmt.Fprintf(cmd.OutOrStdout(), "Auth Assurance Timeout:   %d\n", *policies.AuthenticationAssuranceTimeout)
		}
		return nil
	}

	// JSON/CSV output emits the policies struct.
	formatter := output.NewFormatter(format, cmd.OutOrStdout())
	headers := []string{"IsHighAssurance", "GroupVisibility", "GroupMembersVisibility", "JoinRequests", "SignupFields", "AuthenticationAssuranceTimeout"}
	if err := formatter.FormatOutput(policies, headers); err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}

	return nil
}

// Choices accepted by the policy-setting commands, matching Python globus-cli
// 3.45.0 ("group set-policies").
var (
	policyVisibilities        = []string{"authenticated", "private"}
	policyMembersVisibilities = []string{"members", "managers"}
	policySignupFields        = []string{
		"address", "address1", "address2", "city", "country", "current_project_name",
		"department", "field_of_science", "institution", "phone", "state", "zip",
	}
)

// policiesSetFlags holds the options of the policy-setting commands.
type policiesSetFlags struct {
	highAssurance     bool
	noHighAssurance   bool
	joinRequests      bool
	noJoinRequests    bool
	visibility        string
	membersVisibility string
	signupFields      []string
	authTimeout       int
}

// policiesSetReporter prints the outcome of a successful policy update.
type policiesSetReporter func(cmd *cobra.Command, groupID string, policies *groups.GroupPolicies) error

// policiesSetCmd returns "group policies set", the original Go path.
func policiesSetCmd() *cobra.Command {
	return newPoliciesSetCmd("set GROUP_ID", `Examples:
  # Enable join requests
  globus group policies set GROUP_ID --join-requests

  # Set group visibility to private
  globus group policies set GROUP_ID --visibility private`,
		func(cmd *cobra.Command, groupID string, _ *groups.GroupPolicies) error {
			fmt.Fprintf(cmd.OutOrStdout(), "Successfully updated policies for group %s.\n", groupID)
			return nil
		})
}

// SetPoliciesCmd returns "group set-policies", the Python globus-cli path for
// "group policies set". It prints the Python CLI's success text and, with
// -F json, the updated policies document.
func SetPoliciesCmd() *cobra.Command {
	return newPoliciesSetCmd("set-policies GROUP_ID", `Examples:
  # Allow join requests and require two signup fields
  globus group set-policies GROUP_ID --join-requests --signup-fields institution,department`,
		func(cmd *cobra.Command, _ string, policies *groups.GroupPolicies) error {
			formatter := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
			if formatter.Format == output.FormatJSON {
				// SetGroupPolicies returns no body; the service echoes the
				// policies document, which is the one just sent.
				return formatter.FormatOutput(policies, nil)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Group policies updated successfully")
			return nil
		})
}

// newPoliciesSetCmd builds a command that updates a group's policy settings.
// It performs a get-modify-put so that flags left unset preserve their
// existing values (the underlying PUT replaces the entire policies document).
func newPoliciesSetCmd(use, examples string, report policiesSetReporter) *cobra.Command {
	var f policiesSetFlags
	setCmd := &cobra.Command{
		Use:   use,
		Short: "Update a group's policy settings",
		Long: `Update the policy settings for a Globus group.

Only the flags you provide are changed; unset fields keep their current
values (the update replaces the whole policies document, so it is applied
on top of the group's existing policies).

` + examples,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPoliciesSet(cmd, args[0], &f, report)
		},
	}

	setCmd.Flags().BoolVar(&f.highAssurance, "high-assurance", false, "Enforce high assurance access policies")
	setCmd.Flags().BoolVar(&f.noHighAssurance, "no-high-assurance", false, "Do not enforce high assurance access policies")
	setCmd.Flags().IntVar(&f.authTimeout, "authentication-timeout", 0, "Time in seconds before a user must re-authenticate to access a high assurance group")
	setCmd.Flags().StringVar(&f.visibility, "visibility", "", "Who can see the group: authenticated (all authenticated users) or private (members and managers only)")
	setCmd.Flags().StringVar(&f.membersVisibility, "members-visibility", "", "Who can see the group's members: members (all members) or managers (managers only)")
	setCmd.Flags().BoolVar(&f.joinRequests, "join-requests", false, "Allow requests to join the group")
	setCmd.Flags().BoolVar(&f.noJoinRequests, "no-join-requests", false, "Do not allow requests to join the group")
	setCmd.Flags().StringSliceVar(&f.signupFields, "signup-fields", nil,
		"Comma-separated list of fields required from users applying for membership, from "+
			strings.Join(policySignupFields, ", ")+" (empty string to require none)")
	setCmd.MarkFlagsMutuallyExclusive("high-assurance", "no-high-assurance")
	setCmd.MarkFlagsMutuallyExclusive("join-requests", "no-join-requests")

	return setCmd
}

func runPoliciesSet(cmd *cobra.Command, groupID string, f *policiesSetFlags, report policiesSetReporter) error {
	flags := cmd.Flags()
	visibility, err := lowerChoice("visibility", f.visibility, policyVisibilities, flags.Changed("visibility"))
	if err != nil {
		return err
	}
	membersVisibility, err := lowerChoice("members-visibility", f.membersVisibility, policyMembersVisibilities, flags.Changed("members-visibility"))
	if err != nil {
		return err
	}
	signupFields, err := lowerChoices("signup-fields", f.signupFields, policySignupFields)
	if err != nil {
		return err
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Build a v4 Groups client authorized for the current profile.
	groupsClient, err := getClient(ctx)
	if err != nil {
		return err
	}

	// Fetch existing policies and apply only the flags the user changed. The
	// PUT replaces the entire policies document, so we must preserve the
	// values of flags left unset.
	policies, err := groupsClient.GetGroupPolicies(ctx, groupID)
	if err != nil {
		return fmt.Errorf("error getting current group policies: %w", err)
	}

	if flags.Changed("high-assurance") {
		policies.IsHighAssurance = f.highAssurance
	}
	if flags.Changed("no-high-assurance") {
		policies.IsHighAssurance = !f.noHighAssurance
	}
	if flags.Changed("join-requests") {
		policies.JoinRequests = f.joinRequests
	}
	if flags.Changed("no-join-requests") {
		policies.JoinRequests = !f.noJoinRequests
	}
	if flags.Changed("visibility") {
		policies.GroupVisibility = visibility
	}
	if flags.Changed("members-visibility") {
		policies.GroupMembersVisibility = membersVisibility
	}
	if flags.Changed("signup-fields") {
		policies.SignupFields = signupFields
	}
	if flags.Changed("authentication-timeout") {
		timeout := f.authTimeout
		policies.AuthenticationAssuranceTimeout = &timeout
	}

	updated, err := groupsClient.SetGroupPolicies(ctx, groupID, policies)
	if err != nil {
		return fmt.Errorf("error setting group policies: %w", err)
	}
	if updated != nil {
		policies = updated
	}

	return report(cmd, groupID, policies)
}

// lowerChoice validates a case-insensitive choice flag and returns its
// lowercase form. An unset flag is returned unchanged.
func lowerChoice(flag, value string, choices []string, changed bool) (string, error) {
	if !changed {
		return value, nil
	}
	lower := strings.ToLower(value)
	if !slices.Contains(choices, lower) {
		return "", fmt.Errorf("invalid value for --%s: %q is not one of %s", flag, value, strings.Join(choices, ", "))
	}
	return lower, nil
}

// lowerChoices lowercases the values of a comma-delimited list flag and
// rejects any that are not among choices.
func lowerChoices(flag string, values, choices []string) ([]string, error) {
	out := make([]string, 0, len(values))
	var bad []string
	for _, v := range values {
		lower := strings.ToLower(v)
		if !slices.Contains(choices, lower) {
			bad = append(bad, v)
			continue
		}
		out = append(out, lower)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("invalid value for --%s: %s not valid (choose from %s)", flag, strings.Join(bad, ", "), strings.Join(choices, ", "))
	}
	return out, nil
}
