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
	Long: `Leave a group in which you are a member.

If multiple identities in your identity set are members, all memberships will
be removed by default. If needed, use the --identity flag (an identity ID or a
username) to control this behavior.

You may not leave a group in which you are the last remaining admin user.

Examples:
  # Leave a group with every identity that is a member
  globus group leave GROUP_ID

  # Leave a group as a specific identity
  globus group leave GROUP_ID --identity IDENTITY_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runLeaveGroup,
}

func init() {
	LeaveCmd.Flags().StringVar(&leaveIdentity, "identity", "", "Only remove membership for a specific identity (ID or username), not all identities")
}

func runLeaveGroup(cmd *cobra.Command, args []string) error {
	groupID := args[0]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Without --identity, leave with every active membership the caller's
	// identities have in the group, as the Python CLI does.
	var ids []string
	if leaveIdentity != "" {
		id, err := resolveIdentity(ctx, leaveIdentity, false, "value")
		if err != nil {
			return err
		}
		ids = []string{id}
	} else {
		var err error
		ids, err = myMembershipIDs(ctx, groupID, "active")
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return fmt.Errorf("You have no memberships in %s", groupID)
		}
	}

	// Leave the group via a single batch membership action
	// (POST /groups/{id}); the API has no dedicated leave route.
	return batchAction{
		action:    "leave",
		errPrefix: "error leaving group",
		fallback:  "Could not leave group",
		text:      printLeave,
	}.apply(ctx, cmd, groupID, &groups.BatchMembershipActions{Leave: memberIDs(ids...)})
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
