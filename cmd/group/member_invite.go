// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
	"github.com/spf13/cobra"
)

var (
	inviteRole      string
	inviteProvision bool
)

// MemberInviteCmd represents the member invite command
var MemberInviteCmd = &cobra.Command{
	Use:   "invite GROUP_ID USER",
	Short: "Invite a member to join a group",
	Long: `Invite a user to join a Globus group.

USER may be an identity ID or a username. A username is looked up in Globus
Auth; with --provision-identity, an identity that does not exist yet is
created.

Available roles:
  - member: Basic group membership (default)
  - manager: Can manage group membership
  - admin: Full administrative access

Examples:
  # Invite a basic member
  globus group member invite GROUP_ID IDENTITY_ID

  # Invite with a specific role
  globus group member invite GROUP_ID IDENTITY_ID --role manager`,
	Args: cobra.ExactArgs(2),
	RunE: runMemberInvite,
}

func init() {
	MemberInviteCmd.Flags().StringVar(&inviteRole, "role", "member", "Role for the invited member (member, manager, admin)")
	MemberInviteCmd.Flags().BoolVar(&inviteProvision, "provision-identity", false, "The invited identity will be provisioned if it does not exist")
}

func runMemberInvite(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	identityID, err := resolveIdentity(ctx, args[1], inviteProvision, "user value")
	if err != nil {
		return err
	}

	// Invite member via a single batch membership action
	// (POST /groups/{id}); the API has no dedicated invite route.
	return batchAction{
		action:    "invite",
		errPrefix: "error inviting member",
		fallback:  "Could not invite the user to the group",
		text:      memberRecord("invite", "Invited User ID", "Invited User Username"),
	}.apply(ctx, cmd, groupID, &groups.BatchMembershipActions{
		Invite: []groups.MemberWithRole{{IdentityID: identityID, Role: inviteRole}},
	})
}
