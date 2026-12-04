// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
	"github.com/spf13/cobra"
)

var leaveIdentity string

// LeaveCmd represents the group leave command
var LeaveCmd = &cobra.Command{
	Use:   "leave GROUP_ID",
	Short: "Leave a Globus group",
	Long: `Leave a Globus group where you are currently a member.

The --identity flag specifies the identity (an identity ID or a username)
that leaves the group.

Note: If you are the last administrator, you may not be able to leave
the group without first assigning another administrator.

Examples:
  # Leave a group as a specific identity
  globus group leave GROUP_ID --identity IDENTITY_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runLeaveGroup,
}

func init() {
	LeaveCmd.Flags().StringVar(&leaveIdentity, "identity", "", "Identity ID or username to leave the group as (required)")
	_ = LeaveCmd.MarkFlagRequired("identity")
}

func runLeaveGroup(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	identityID, err := resolveIdentity(ctx, leaveIdentity, false, "value")
	if err != nil {
		return err
	}

	// Leave the group via a single batch membership action
	// (POST /groups/{id}); the API has no dedicated leave route.
	return batchAction{
		action:    "leave",
		errPrefix: "error leaving group",
		fallback:  "Could not leave group",
		text:      printLeave,
	}.apply(ctx, cmd, groupID, &groups.BatchMembershipActions{Leave: memberIDs(identityID)})
}

// printLeave prints a leave response as the Python CLI does: any reported
// errors first (as a partial success), then the identities that left.
func printLeave(w io.Writer, r *batchResponse) {
	if _, ok := r.doc["errors"]; ok {
		fmt.Fprintln(w, "Encountered errors leaving group, partial success")
		for _, e := range r.errors["leave"] {
			if e.Detail == "" || e.IdentityID == "" {
				fmt.Fprintln(w, "  error: <<no detail>>")
				continue
			}
			fmt.Fprintf(w, "  error: %s (%s)\n", e.Detail, e.IdentityID)
		}
		fmt.Fprintln(w)
	}
	identityList(w, "Left group as", r.members["leave"])
}
