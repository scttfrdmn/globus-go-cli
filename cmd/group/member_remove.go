// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
	"github.com/spf13/cobra"
)

// MemberRemoveCmd represents the member remove command
var MemberRemoveCmd = &cobra.Command{
	Use:   "remove GROUP_ID USER",
	Short: "Remove a member from a group",
	Long: `Remove a member from a Globus group.

You must be an administrator or manager of the group to remove members.
USER may be an identity ID or a username.

Examples:
  # Remove a member
  globus group member remove GROUP_ID IDENTITY_ID`,
	Args: cobra.ExactArgs(2),
	// Remove the member via a single batch membership action
	// (POST /groups/{id}); the API has no dedicated remove-member route.
	RunE: runMemberAction(batchAction{
		action:    "remove",
		errPrefix: "error removing member",
		fallback:  "Could not remove the user from the group",
		text:      memberRecord("remove", "Removed User ID", "Removed User Username"),
	}, func(identityID string) *groups.BatchMembershipActions {
		return &groups.BatchMembershipActions{Remove: memberIDs(identityID)}
	}),
}
