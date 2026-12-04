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
	joinIdentity string
	joinRequest  bool
)

// JoinCmd represents the group join command
var JoinCmd = &cobra.Command{
	Use:   "join GROUP_ID",
	Short: "Join a Globus group",
	Long: `Join a Globus group as a member.

The --identity flag specifies the identity (an identity ID or a username)
that joins the group.

Examples:
  # Join a group as a specific identity
  globus group join GROUP_ID --identity IDENTITY_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runJoinGroup,
}

func init() {
	JoinCmd.Flags().StringVar(&joinIdentity, "identity", "", "Identity ID or username to join the group as (required)")
	JoinCmd.Flags().BoolVar(&joinRequest, "request", false, "Create a join request to be approved by a group administrator instead of joining directly")
	_ = JoinCmd.MarkFlagRequired("identity")
}

func runJoinGroup(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	identityID, err := resolveIdentity(ctx, joinIdentity, false, "value")
	if err != nil {
		return err
	}

	// Join the group via a single batch membership action
	// (POST /groups/{id}); the API has no dedicated join route. With --request,
	// submit a join request (request_join) instead of joining directly.
	action := "join"
	actions := &groups.BatchMembershipActions{}
	if joinRequest {
		action = "request_join"
		actions.RequestJoin = memberIDs(identityID)
	} else {
		actions.Join = memberIDs(identityID)
	}
	return batchAction{
		action:    action,
		errPrefix: "error joining group",
		fallback:  "Could not join group",
		text:      memberRecord(action, "User ID", "Username"),
	}.apply(ctx, cmd, groupID, actions)
}
