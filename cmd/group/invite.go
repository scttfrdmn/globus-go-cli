// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
)

// InviteCmd returns "group invite" (Python globus-cli 3.45.0), whose accept
// and decline subcommands answer invitations to a group.
func InviteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "invite",
		Short: "Manage invitations to a Globus Group",
		Long:  `Manage invitations to a Globus Group.`,
	}
	cmd.AddCommand(inviteAcceptCmd(), inviteDeclineCmd())
	return cmd
}

// inviteAcceptCmd returns "group invite accept".
func inviteAcceptCmd() *cobra.Command {
	return inviteResponseCmd("accept", "Accept", "accepted")
}

// inviteDeclineCmd returns "group invite decline".
func inviteDeclineCmd() *cobra.Command {
	return inviteResponseCmd("decline", "Decline", "declined")
}

// inviteResponseCmd builds "group invite accept|decline GROUP_ID". Without
// --identity it answers every invitation the caller's identities have for the
// group, as the Python CLI does.
func inviteResponseCmd(action, verb, pastTense string) *cobra.Command {
	var identity string
	cmd := &cobra.Command{
		Use:   action + " GROUP_ID",
		Short: verb + " an invitation",
		Long: fmt.Sprintf(`%s an invitation to a group

By default, all invitations to the group are %s. To restrict this action to
only specific invitations when there are multiple, use the --identity flag,
which takes an identity ID or a username.`, verb, pastTense),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			groupID := args[0]
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			var ids []string
			if identity != "" {
				id, err := resolveIdentity(ctx, identity, false, "value")
				if err != nil {
					return err
				}
				ids = []string{id}
			} else {
				var err error
				ids, err = myMembershipIDs(ctx, groupID, "invited")
				if err != nil {
					return err
				}
				if len(ids) == 0 {
					return fmt.Errorf("You have no invitations for %s", groupID)
				}
			}
			return inviteAction(action).apply(ctx, cmd, groupID, inviteActions(action, ids...))
		},
	}
	cmd.Flags().StringVar(&identity, "identity", "", "Only "+action+" invitations for a specific identity")
	return cmd
}

// inviteAction describes an accept or decline batch action, reported as the
// Python CLI does: "Accepted invitation as <identity_id> (<username>)".
func inviteAction(action string) batchAction {
	a := batchAction{
		action:    "accept",
		errPrefix: "error accepting invitation",
		fallback:  "Could not accept invite",
	}
	prefix := "Accepted invitation as"
	if action == "decline" {
		a.action = "decline"
		a.errPrefix = "error declining invitation"
		a.fallback = "Could not decline invite"
		prefix = "Declined invitation as"
	}
	a.text = func(w io.Writer, r *batchResponse) {
		identityList(w, prefix, r.members[a.action])
	}
	return a
}

// inviteActions builds an accept or decline batch document for the given
// identity IDs.
func inviteActions(action string, ids ...string) *groups.BatchMembershipActions {
	if action == "decline" {
		return &groups.BatchMembershipActions{Decline: memberIDs(ids...)}
	}
	return &groups.BatchMembershipActions{Accept: memberIDs(ids...)}
}

// myMembershipIDs returns the identity IDs of the caller's memberships in the
// group that have the given status (e.g. "invited"), read from GET
// /groups/{id}?include=my_memberships.
func myMembershipIDs(ctx context.Context, groupID, status string) ([]string, error) {
	client, err := getClient(ctx)
	if err != nil {
		return nil, err
	}
	group, err := client.GetGroup(ctx, groupID, &groups.GetGroupOptions{Include: []string{"my_memberships"}})
	if err != nil {
		return nil, fmt.Errorf("error getting group: %w", err)
	}
	var ids []string
	for _, m := range group.MyMemberships {
		if m.Status == status {
			ids = append(ids, m.IdentityID)
		}
	}
	return ids, nil
}
