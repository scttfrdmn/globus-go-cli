// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// roleRecord is the Python CLI's role record: ID, Role, Principal (the
// principal URN rendered by names, as a username in text output).
func roleRecord(r *gcs.GCSRole, names *identityNames) record {
	return record{{"ID", orNone(r.ID)}, {"Role", orNone(r.Role)}, {"Principal", names.principal(orNone(r.Principal))}}
}

// collectionRoleCmd returns "collection role {list,show,delete}".
func collectionRoleCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "role",
		Short: "Manage Roles on Collections",
	}
	cmd.AddCommand(collectionRoleListCmd(), collectionRoleShowCmd(), collectionRoleDeleteCmd())
	return cmd
}

// collectionRoleListCmd returns "collection role list COLLECTION_ID".
func collectionRoleListCmd() *cobra.Command {
	var allRoles bool
	cmd := &cobra.Command{
		Use:   "list COLLECTION_ID",
		Short: "List roles on a particular Collection",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("COLLECTION_ID", args[0]); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := collectionManager(ctx, args[0])
			if err != nil {
				return err
			}
			opts := &gcs.RoleListOptions{CollectionID: args[0]}
			if allRoles {
				opts.Include = "all_roles"
			}
			resp, err := client.GetRoleList(ctx, opts)
			if err != nil {
				return fmt.Errorf("failed to list roles: %w", err)
			}
			names := newIdentityNames(ctx, cmd)
			for _, r := range resp.Data {
				names.addPrincipals(r.Principal)
			}
			recs := make([]record, 0, len(resp.Data))
			for i := range resp.Data {
				recs = append(recs, roleRecord(&resp.Data[i], names))
			}
			if err := names.Err(); err != nil {
				return err
			}
			return displayRecordList(cmd, resp, recs)
		},
	}
	cmd.Flags().BoolVar(&allRoles, "all-roles", false, "Include all collection roles")
	return cmd
}

// collectionRoleShowCmd returns "collection role show COLLECTION_ID ROLE_ID".
func collectionRoleShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show COLLECTION_ID ROLE_ID",
		Short: "Describe a particular role on a Collection",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDs(args, "COLLECTION_ID", "ROLE_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := collectionManager(ctx, args[0])
			if err != nil {
				return err
			}
			role, err := client.GetRole(ctx, args[1])
			if err != nil {
				return fmt.Errorf("failed to get role: %w", err)
			}
			names := newIdentityNames(ctx, cmd)
			rec := roleRecord(role, names)
			if err := names.Err(); err != nil {
				return err
			}
			return displayRecord(cmd, role, rec)
		},
	}
}

// collectionRoleDeleteCmd returns "collection role delete COLLECTION_ID
// ROLE_ID".
func collectionRoleDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete COLLECTION_ID ROLE_ID",
		Short: "Delete a particular role on a Collection",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDs(args, "COLLECTION_ID", "ROLE_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := collectionManager(ctx, args[0])
			if err != nil {
				return err
			}
			resp, err := client.DeleteRoleWithResponse(ctx, args[1])
			if err != nil {
				return fmt.Errorf("failed to delete role: %w", err)
			}
			return displayResult(cmd, resp, resp.Code)
		},
	}
}

// collectionManager resolves a collection ID to a manage_collections client
// for its owning endpoint.
func collectionManager(ctx context.Context, collectionID string) (*gcs.CollectionClient, error) {
	ent, err := resolveCollection(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	return managerFor(ctx, ent)
}

// requireUUIDs validates positional UUID arguments by name.
func requireUUIDs(args []string, names ...string) error {
	for i, name := range names {
		if i < len(args) {
			if err := requireUUID(name, args[i]); err != nil {
				return err
			}
		}
	}
	return nil
}
