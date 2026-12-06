// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"errors"
	"fmt"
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
	Long: `Join a group in which you are not a member.

By default you join as your own identity. Use --identity (an identity ID or a
username) to join as another identity in your identity set.

Examples:
  # Join a group
  globus group join GROUP_ID

  # Join a group as a specific identity
  globus group join GROUP_ID --identity IDENTITY_ID

  # Ask a group administrator to approve your joining
  globus group join GROUP_ID --request`,
	Args: cobra.ExactArgs(1),
	RunE: runJoinGroup,
}

func init() {
	JoinCmd.Flags().StringVar(&joinIdentity, "identity", "", "Join as a specific identity (ID or username), rather than the default")
	JoinCmd.Flags().BoolVar(&joinRequest, "request", false, "Create a join request to be approved by a group administrator instead of joining directly")
}

func runJoinGroup(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Without --identity, join as the caller (the userinfo sub), as the
	// Python CLI does.
	var identityID string
	var err error
	if joinIdentity != "" {
		identityID, err = resolveIdentity(ctx, joinIdentity, false, "value")
	} else {
		identityID, err = currentIdentityID(ctx)
	}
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

// currentIdentityID returns the logged-in user's primary identity ID (the
// userinfo sub).
func currentIdentityID(ctx context.Context) (string, error) {
	client, err := getAuthClient(ctx)
	if err != nil {
		return "", err
	}
	info, err := client.GetUserInfo(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to determine the current identity: %w", err)
	}
	if info.Sub == "" {
		return "", errors.New("failed to determine the current identity: userinfo has no sub")
	}
	return info.Sub, nil
}
