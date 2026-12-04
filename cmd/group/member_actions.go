// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
	"github.com/spf13/cobra"
)

// runMemberAction resolves the USER argument (an identity ID or username),
// applies the batch action built for it to the group and prints the result.
// It centralizes the shared context/identity/error handling for the
// approve/reject/remove/accept/decline commands.
func runMemberAction(a batchAction, buildActions func(identityID string) *groups.BatchMembershipActions) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		groupID := args[0]

		// Create context with timeout
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		identityID, err := resolveIdentity(ctx, args[1], false, "user value")
		if err != nil {
			return err
		}

		// Apply the membership action via a single batch action
		// (POST /groups/{id}); the API has no dedicated per-action route.
		return a.apply(ctx, cmd, groupID, buildActions(identityID))
	}
}

// memberApproveCmd approves a pending membership request.
func memberApproveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "approve GROUP_ID USER",
		Short: "Approve a pending membership request",
		Long: `Approve a pending request to join a Globus group.

USER may be an identity ID or a username.

Examples:
  # Approve a membership request
  globus group member approve GROUP_ID IDENTITY_ID`,
		Args: cobra.ExactArgs(2),
		RunE: runMemberAction(batchAction{
			action:    "approve",
			errPrefix: "error applying approve to member",
			fallback:  "Could not approve the user to join the group",
			text:      memberRecord("approve", "Approved User ID", "Approved User Username"),
		}, func(identityID string) *groups.BatchMembershipActions {
			return &groups.BatchMembershipActions{Approve: memberIDs(identityID)}
		}),
	}
}

// memberRejectCmd rejects a pending membership request.
func memberRejectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reject GROUP_ID USER",
		Short: "Reject a pending membership request",
		Long: `Reject a pending request to join a Globus group.

USER may be an identity ID or a username.

Examples:
  # Reject a membership request
  globus group member reject GROUP_ID IDENTITY_ID`,
		Args: cobra.ExactArgs(2),
		RunE: runMemberAction(batchAction{
			action:    "reject",
			errPrefix: "error applying reject to member",
			fallback:  "Could not reject the user from the group",
			text:      memberRecord("reject", "Rejected User ID", "Rejected User Username"),
		}, func(identityID string) *groups.BatchMembershipActions {
			return &groups.BatchMembershipActions{Reject: memberIDs(identityID)}
		}),
	}
}

// memberAcceptCmd accepts a pending invitation to join a group. It is the
// single-identity form of "group invite accept --identity".
func memberAcceptCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "accept GROUP_ID USER",
		Short: "Accept a pending group invitation",
		Long: `Accept a pending invitation to join a Globus group.

USER may be an identity ID or a username. "globus group invite accept" can
accept every pending invitation at once.

Examples:
  # Accept an invitation
  globus group member accept GROUP_ID IDENTITY_ID`,
		Args: cobra.ExactArgs(2),
		RunE: runMemberAction(inviteAction("accept"), func(identityID string) *groups.BatchMembershipActions {
			return inviteActions("accept", identityID)
		}),
	}
}

// memberDeclineCmd declines a pending invitation to join a group. It is the
// single-identity form of "group invite decline --identity".
func memberDeclineCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "decline GROUP_ID USER",
		Short: "Decline a pending group invitation",
		Long: `Decline a pending invitation to join a Globus group.

USER may be an identity ID or a username. "globus group invite decline" can
decline every pending invitation at once.

Examples:
  # Decline an invitation
  globus group member decline GROUP_ID IDENTITY_ID`,
		Args: cobra.ExactArgs(2),
		RunE: runMemberAction(inviteAction("decline"), func(identityID string) *groups.BatchMembershipActions {
			return inviteActions("decline", identityID)
		}),
	}
}
