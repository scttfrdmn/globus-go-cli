// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// commandTimeout bounds each GCS command (Transfer lookup, possible consent
// prompt, and the GCS Manager calls).
const commandTimeout = 5 * time.Minute

// dataList is the {"DATA": [...]} document the Python CLI emits for -F json on
// paginated list commands.
type dataList[T any] struct {
	Data []T `json:"DATA"`
}

// CollectionCmd returns the `collection` command tree (also mounted as
// `gcs collection`), matching the Python Globus CLI: commands that act on a
// collection take its ID and resolve the owning endpoint and GCS Manager from
// it; `list` and `create mapped` take the endpoint ID.
func CollectionCmd() *cobra.Command {
	collectionCmd := &cobra.Command{
		Use:   "collection",
		Short: "Manage your Collections",
		Long: `Manage Globus Connect Server v5 mapped and guest collections through the
owning endpoint's GCS Manager.

Commands that act on an existing collection take its COLLECTION_ID; the CLI
looks up the collection's endpoint and GCS Manager URL from it. The commands
need the endpoint's manage_collections consent; grant it with 'globus login
--gcs ENDPOINT_ID'.

For compatibility with earlier releases of this CLI, show, update, delete and
cat also accept the owning ENDPOINT_ID before the COLLECTION_ID, and
"create ENDPOINT_ID --type mapped|guest ..." still works.`,
	}

	collectionCmd.AddCommand(
		collectionListCmd(),
		collectionShowCmd(),
		collectionCreateCmd(),
		collectionUpdateCmd(),
		collectionDeleteCmd(),
		collectionRoleCmd(),
		collectionCatCmd(),
	)
	suggestCommands(collectionCmd)

	return collectionCmd
}

// collectionListFilters are the --filter choices, as the Python CLI shows them.
var collectionListFilters = []string{"mapped-collections", "guest-collections", "managed-by-me", "created-by-me"}

// collectionListCmd returns "collection list ENDPOINT_ID".
func collectionListCmd() *cobra.Command {
	var (
		mappedID    string
		filters     []string
		inclPrivate bool
		limit       int
		pageSize    int
	)
	cmd := &cobra.Command{
		Use:   "list ENDPOINT_ID",
		Short: "List all Collections on an Endpoint",
		Long:  `List the Collections on a given Globus Connect Server v5 Endpoint.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			if mappedID != "" {
				if err := requireUUID("--mapped-collection-id", mappedID); err != nil {
					return err
				}
			}
			if limit < 1 {
				return fmt.Errorf("Invalid value for '--limit': %d is not in the range x>=1.", limit)
			}
			filterVals, err := normalizeCollectionFilters(filters)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}

			opts := &gcs.ListCollectionsOptions{
				MappedCollectionID: mappedID,
				Filter:             filterVals,
				PageSize:           pageSize,
			}
			if inclPrivate {
				opts.Include = []string{"private_policies"}
			}
			items := []gcs.Collection{}
			for {
				page, err := client.ListCollections(ctx, opts)
				if err != nil {
					return fmt.Errorf("failed to list collections: %w", err)
				}
				items = append(items, page.Data...)
				if len(items) >= limit {
					items = items[:limit]
					break
				}
				if !page.HasNextPage || page.Marker == "" {
					break
				}
				opts.Marker = page.Marker
			}

			// Python CLI fields: ID, Display Name, Owner (a username in text
			// output), Collection Type, Storage Gateway ID.
			names := newIdentityNames(ctx, cmd)
			for _, c := range items {
				names.add(c.IdentityID)
			}
			type row struct {
				ID               string
				DisplayName      string
				Owner            string
				CollectionType   string
				StorageGatewayID string
			}
			rows := make([]row, 0, len(items))
			for _, c := range items {
				rows = append(rows, row{c.ID, c.DisplayName, orNone(names.username(c.IdentityID)), c.CollectionType, orNone(c.StorageGatewayID)})
			}
			if err := names.Err(); err != nil {
				return err
			}
			return displayTable(cmd, dataList[gcs.Collection]{Data: items}, rows,
				[]string{"ID", "DisplayName", "Owner", "CollectionType", "StorageGatewayID"})
		},
	}

	cmd.Flags().StringSliceVar(&filters, "filter", nil, "Filter results to one of the specified categories of collections (mapped-collections, guest-collections, managed-by-me, created-by-me). Can be applied multiple times")
	cmd.Flags().BoolVar(&inclPrivate, "include-private-policies", false, "Include private policies. Requires administrator role on the endpoint. Some policy data may only be visible in --format JSON output")
	cmd.Flags().StringVar(&mappedID, "mapped-collection-id", "", "Filter results to Guest Collections on a specific Mapped Collection. This is the ID of the Mapped Collection")
	cmd.Flags().IntVar(&limit, "limit", 25, "The maximum number of results to return")
	cmd.Flags().IntVar(&pageSize, "page-size", 0, "GCS Manager page size (default: the service's)")
	return cmd
}

// normalizeCollectionFilters validates --filter values case-insensitively,
// accepting hyphens or underscores, and returns them in the underscore form
// the GCS Manager expects (as the Python CLI's ChoiceSlugified does).
func normalizeCollectionFilters(filters []string) ([]string, error) {
	out := make([]string, 0, len(filters))
	for _, f := range filters {
		v := strings.ReplaceAll(strings.ToLower(f), "_", "-")
		ok := false
		for _, choice := range collectionListFilters {
			if v == choice {
				ok = true
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("Invalid value for '--filter': '%s' is not one of %s.", f, strings.Join(collectionListFilters, ", "))
		}
		out = append(out, strings.ReplaceAll(v, "-", "_"))
	}
	return out, nil
}

// collectionShowCmd returns "collection show COLLECTION_ID".
func collectionShowCmd() *cobra.Command {
	var inclPrivate bool
	cmd := &cobra.Command{
		Use:   "show COLLECTION_ID",
		Short: "Show a Collection definition",
		Long: `Display a Mapped or Guest Collection.

The legacy form "show ENDPOINT_ID COLLECTION_ID" is also accepted.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDArgs(args, "COLLECTION_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()

			ent, collectionID, err := resolveCollectionArgs(ctx, args)
			if err != nil {
				return err
			}
			client, err := managerFor(ctx, ent)
			if err != nil {
				return err
			}
			var opts *gcs.GetCollectionOptions
			if inclPrivate {
				opts = &gcs.GetCollectionOptions{QueryParams: map[string]string{"include": "private_policies"}}
			}
			col, err := client.GetCollection(ctx, collectionID, opts)
			if err != nil {
				return fmt.Errorf("failed to get collection: %w", err)
			}
			names := newIdentityNames(ctx, cmd)
			rec := collectionRecord(col, inclPrivate, names)
			if err := names.Err(); err != nil {
				return err
			}
			return displayRecord(cmd, col, rec)
		},
	}
	cmd.Flags().BoolVar(&inclPrivate, "include-private-policies", false, "Include private policies. Requires administrator role on the endpoint. Some policy data may only be visible in --format JSON output")
	return cmd
}

// requireUUIDArgs validates "[ENDPOINT_ID] <last>" positional IDs.
func requireUUIDArgs(args []string, lastName string) error {
	if len(args) == 2 {
		if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
			return err
		}
	}
	return requireUUID(lastName, args[len(args)-1])
}

// guestUnsupportedFlags are the update options a guest collection rejects.
var guestUnsupportedFlags = []string{
	"sharing-restrict-paths",
	"allow-guest-collections", "no-allow-guest-collections",
	"disable-anonymous-writes", "enable-anonymous-writes",
	"domain-name", "sharing-user-allow", "sharing-user-deny",
}

// mappedUnsupportedFlags are the update options a mapped collection rejects.
var mappedUnsupportedFlags = []string{"activity-notifications"}

// collectionUpdateCmd returns "collection update COLLECTION_ID".
func collectionUpdateCmd() *cobra.Command {
	f := &collectionFlags{}
	cmd := &cobra.Command{
		Use:   "update COLLECTION_ID",
		Short: "Update a Collection definition",
		Long: `Update a Mapped or Guest Collection. Only the options you give are changed.

An empty value ("") clears --description, --info-link, --contact-info,
--contact-email, --organization, --department, --default-directory,
--user-message and --user-message-link (sends null), and --keywords,
--sharing-user-allow and --sharing-user-deny (sends an empty list).

The legacy form "update ENDPOINT_ID COLLECTION_ID" is also accepted (the
collection type is then not checked against the options given).`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDArgs(args, "COLLECTION_ID"); err != nil {
				return err
			}
			doc := &gcs.CollectionDocument{}
			if err := applyCollectionFlags(cmd, f, doc, nil); err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			ent, collectionID, err := resolveCollectionArgs(ctx, args)
			if err != nil {
				return err
			}

			var unsupported []string
			switch ent.Kind {
			case kindGCSv5Guest:
				doc.CollectionType = "guest"
				unsupported = guestUnsupportedFlags
			case kindGCSv5Mapped:
				doc.CollectionType = "mapped"
				unsupported = mappedUnsupportedFlags
			}
			var bad []string
			for _, name := range unsupported {
				if changed(cmd, name) {
					bad = append(bad, "--"+name)
				}
			}
			if len(bad) > 0 {
				return fmt.Errorf("Use of incompatible options with %s.\nThe following options are not supported on this collection type:\n  %s",
					ent.Kind.niceName(), strings.Join(bad, "\n  "))
			}
			if err := setCollectionDatatype(doc); err != nil {
				return err
			}

			client, err := managerFor(ctx, ent)
			if err != nil {
				return err
			}
			_, resp, err := client.UpdateCollectionWithResponse(ctx, collectionID, doc)
			if err != nil {
				return fmt.Errorf("failed to update collection: %w", err)
			}
			// The Python CLI prints the response's result code (and the
			// updated collection for -F json).
			return displayRecord(cmd, unpackedDoc(resp, "collection"), record{{"code", orNone(resp.Code)}})
		},
	}
	f.registerCommonFlags(cmd, true)
	f.registerMappedFlags(cmd)
	f.registerHTTPSFlags(cmd)
	f.registerActivityNotificationsFlag(cmd)
	for _, name := range []string{"sharing-user-allow", "sharing-user-deny"} {
		cmd.Flags().Lookup(name).Usage += `. Set a value of "" to clear this`
	}
	return cmd
}

// collectionDeleteCmd returns "collection delete COLLECTION_ID".
func collectionDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete COLLECTION_ID",
		Short: "Delete an existing Collection",
		Long: `Delete an existing Collection.

This requires that you are an owner or administrator on the Collection.

Endpoint owners and administrators may delete Collections on the Endpoint.
For Guest Collections, administrators of the Mapped Collection may also delete.

If the collection has the 'delete_protection' property set to true, the
Collection can not be deleted.

All Collection-specific roles and 'sharing_policies' are also deleted.

If a Mapped Collection is deleted, then all Guest Collections and roles
associated with it are also deleted.

The legacy form "delete ENDPOINT_ID COLLECTION_ID" is also accepted.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDArgs(args, "COLLECTION_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			ent, collectionID, err := resolveCollectionArgs(ctx, args)
			if err != nil {
				return err
			}
			client, err := managerFor(ctx, ent)
			if err != nil {
				return err
			}
			resp, err := client.DeleteCollectionWithResponse(ctx, collectionID)
			if err != nil {
				return fmt.Errorf("failed to delete collection: %w", err)
			}
			return displayResult(cmd, resp, resp.Code)
		},
	}
}
