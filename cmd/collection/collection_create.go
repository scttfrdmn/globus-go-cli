// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// collectionCreateCmd returns the "collection create" group: "create mapped"
// and "create guest" as in the Python CLI. Run with a single ENDPOINT_ID
// argument it keeps the earlier flag-based form of this CLI
// ("create ENDPOINT_ID --type mapped|guest --display-name NAME ...").
func collectionCreateCmd() *cobra.Command {
	legacy := &legacyCreateFlags{}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new Collection",
		Long: `Create a new Collection:

  globus collection create mapped ENDPOINT_ID DISPLAY_NAME [options]
  globus collection create guest MAPPED_COLLECTION_ID COLLECTION_BASE_PATH DISPLAY_NAME [options]

The earlier form of this CLI,
"create ENDPOINT_ID --type mapped|guest --display-name NAME [options]", is
still accepted for compatibility.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			return legacyCreate(cmd, legacy, args[0])
		},
	}
	cmd.AddCommand(collectionCreateMappedCmd(), collectionCreateGuestCmd())
	legacy.register(cmd)
	return cmd
}

// collectionCreateMappedCmd returns "collection create mapped ENDPOINT_ID
// DISPLAY_NAME".
func collectionCreateMappedCmd() *cobra.Command {
	f := &collectionFlags{}
	var (
		basePath         string
		storageGatewayID string
		googleProjectID  string
		posixAllow       []string
		posixDeny        []string
		stagingAllow     []string
		stagingDeny      []string
	)
	cmd := &cobra.Command{
		Use:   "mapped ENDPOINT_ID DISPLAY_NAME",
		Short: "Create a new Mapped Collection",
		Long: `Create a new Mapped Collection, rooted on some given path within an
existing Storage Gateway.

If the '--storage-gateway-id' option is not used to specify a storage gateway
to use and there is only one storage gateway on the endpoint, that gateway will
be used. Otherwise, '--storage-gateway-id' is required.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			endpointID, displayName := args[0], args[1]
			if err := requireUUID("ENDPOINT_ID", endpointID); err != nil {
				return err
			}

			// --google-project-id, the POSIX and the POSIX Staging policy
			// options are mutually exclusive.
			var groups []string
			if changed(cmd, "google-project-id") {
				groups = append(groups, "--google-project-id")
			}
			if len(posixAllow) > 0 || len(posixDeny) > 0 {
				groups = append(groups, "--posix-sharing-group-allow/--posix-sharing-group-deny")
			}
			if len(stagingAllow) > 0 || len(stagingDeny) > 0 {
				groups = append(groups, "--posix-staging-sharing-group-allow/--posix-staging-sharing-group-deny")
			}
			if len(groups) > 1 {
				return fmt.Errorf("mutually exclusive options: %v", groups)
			}

			doc := &gcs.CollectionDocument{
				CollectionType:     "mapped",
				CollectionBasePath: basePath,
				DisplayName:        displayName,
			}
			if err := applyCollectionFlags(cmd, f, doc, boolPtr(true)); err != nil {
				return err
			}
			var policies interface{}
			switch {
			case changed(cmd, "google-project-id"):
				policies = map[string]interface{}{
					"DATA_TYPE": "google_cloud_storage_collection_policies#1.0.0",
					"project":   googleProjectID,
				}
			case len(posixAllow) > 0 || len(posixDeny) > 0:
				policies = map[string]interface{}{
					"DATA_TYPE":            "posix_collection_policies#1.0.0",
					"sharing_groups_allow": nonNil(posixAllow),
					"sharing_groups_deny":  nonNil(posixDeny),
				}
			case len(stagingAllow) > 0 || len(stagingDeny) > 0:
				policies = map[string]interface{}{
					"DATA_TYPE":            "posix_staging_collection_policies#1.0.0",
					"sharing_groups_allow": nonNil(stagingAllow),
					"sharing_groups_deny":  nonNil(stagingDeny),
				}
			}
			if policies != nil {
				raw, err := json.Marshal(policies)
				if err != nil {
					return err
				}
				doc.Policies = raw
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, endpointID)
			if err != nil {
				return err
			}

			if storageGatewayID == "" {
				gateways, err := allStorageGateways(ctx, client)
				if err != nil {
					return err
				}
				switch len(gateways) {
				case 0:
					return fmt.Errorf("This endpoint does not have any storage gateways. You must create one before you can create a collection.")
				case 1:
					storageGatewayID = gateways[0].ID
				default:
					return fmt.Errorf("This endpoint has multiple storage gateways. You must specify which one to use with the --storage-gateway-id option.")
				}
			}
			doc.StorageGatewayID = storageGatewayID

			if doc.IdentityID, err = identityOrCurrent(ctx, f.identityID); err != nil {
				return err
			}
			if err := setCollectionDatatype(doc); err != nil {
				return err
			}
			return createAndDisplayCollection(ctx, cmd, client, doc, "")
		},
	}

	f.registerCommonFlags(cmd, false)
	f.registerIdentityFlag(cmd)
	fl := cmd.Flags()
	fl.StringVar(&basePath, "base-path", "/", "The location within the storage gateway where the collection is rooted")
	fl.StringVar(&storageGatewayID, "storage-gateway-id", "", "The storage gateway ID to host this collection. If no value is provided but the endpoint has exactly one gateway, that gateway will be used by default")
	f.registerMappedFlags(cmd)
	f.registerHTTPSFlags(cmd)
	fl.StringArrayVar(&posixAllow, "posix-sharing-group-allow", nil, "POSIX group allowed access to create guest collections (POSIX Connector only). Give this option multiple times to allow multiple groups")
	fl.StringArrayVar(&posixDeny, "posix-sharing-group-deny", nil, "POSIX group denied permission to create guest collections (POSIX Connector only). Give this option multiple times to deny multiple groups")
	fl.StringVar(&googleProjectID, "google-project-id", "", "The Google Cloud Platform project ID which is used by this Collection (Google Cloud Storage backed Collections only)")
	fl.StringArrayVar(&stagingAllow, "posix-staging-sharing-group-allow", nil, "POSIX group allowed access to create guest collections (POSIX Staging Connector Only). Give this option multiple times to allow multiple groups")
	fl.StringArrayVar(&stagingDeny, "posix-staging-sharing-group-deny", nil, "POSIX group denied permission to create guest collections (POSIX Staging Connector Only). Give this option multiple times to deny multiple groups")
	return cmd
}

// nonNil returns vals, or an empty (non-nil) slice so it marshals as [].
func nonNil(vals []string) []string {
	if vals == nil {
		return []string{}
	}
	return vals
}

// collectionCreateGuestCmd returns "collection create guest
// MAPPED_COLLECTION_ID COLLECTION_BASE_PATH DISPLAY_NAME".
func collectionCreateGuestCmd() *cobra.Command {
	f := &collectionFlags{}
	var (
		userCredentialID string
		localUsername    string
	)
	cmd := &cobra.Command{
		Use:   "guest MAPPED_COLLECTION_ID COLLECTION_BASE_PATH DISPLAY_NAME",
		Short: "Create a GCSv5 Guest Collection",
		Long: `Create a GCSv5 Guest Collection.

Create a new guest collection, named DISPLAY_NAME, as a child of
MAPPED_COLLECTION_ID. This new guest collection's file system will be rooted at
COLLECTION_BASE_PATH, a file path on the mapped collection.

Without --user-credential-id, the CLI selects your single User Credential on
the mapped collection's storage gateway (narrowed by --local-username). For a
non-high-assurance mapped collection, the endpoint's manage_collections consent
must include data_access on the mapped collection; grant it with 'globus login
--gcs ENDPOINT_ID:MAPPED_COLLECTION_ID'.`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			mappedID, basePath, displayName := args[0], args[1], args[2]
			if err := requireUUID("MAPPED_COLLECTION_ID", mappedID); err != nil {
				return err
			}
			if userCredentialID != "" {
				if err := requireUUID("--user-credential-id", userCredentialID); err != nil {
					return err
				}
			}
			if changed(cmd, "user-credential-id") && changed(cmd, "local-username") {
				return fmt.Errorf("mutually exclusive options: [--user-credential-id --local-username]")
			}

			doc := &gcs.CollectionDocument{
				CollectionType:     "guest",
				MappedCollectionID: mappedID,
				CollectionBasePath: basePath,
				DisplayName:        displayName,
			}
			if err := applyCollectionFlags(cmd, f, doc, boolPtr(true)); err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			// As in Python, the ID must name a collection, and then a
			// mapped one.
			ent, err := resolveCollection(ctx, mappedID)
			if err != nil {
				return err
			}
			if ent.Kind != kindGCSv5Mapped {
				return wrongTypeError(mappedID, "a "+kindGCSv5Mapped.niceName(), ent.Kind)
			}
			client, err := managerFor(ctx, ent)
			if err != nil {
				return err
			}
			if doc.IdentityID, err = identityOrCurrent(ctx, f.identityID); err != nil {
				return err
			}
			mapped, err := client.GetCollection(ctx, mappedID, nil)
			if err != nil {
				return fmt.Errorf("failed to look up mapped collection %s: %w", mappedID, err)
			}
			if userCredentialID == "" {
				if userCredentialID, err = selectUserCredential(ctx, client, ent, mapped, localUsername, doc.IdentityID); err != nil {
					return err
				}
			}
			doc.UserCredentialID = userCredentialID

			// Non-high-assurance mapped collections require a data_access
			// dependency on the manage_collections consent. The Python CLI
			// names the consent it used in the login command it suggests
			// when GCS reports a session timeout.
			loginGCSID := ent.EndpointID
			if !boolValue(mapped.HighAssurance) {
				if client, err = dataAccessManagerFor(ctx, ent, mappedID); err != nil {
					return err
				}
				loginGCSID += ":" + mappedID
			}
			if err := setCollectionDatatype(doc); err != nil {
				return err
			}
			return createAndDisplayCollection(ctx, cmd, client, doc, "globus login --gcs "+loginGCSID+" --force")
		},
	}
	cmd.Flags().StringVar(&userCredentialID, "user-credential-id", "", "ID identifying a registered local user to associate with the new collection")
	cmd.Flags().StringVar(&localUsername, "local-username", "", "[Alternative to --user-credential-id] Local username to associate with the new collection (must match exactly one pre-registered User Credential ID)")
	f.registerCommonFlags(cmd, false)
	f.registerIdentityFlag(cmd)
	f.registerActivityNotificationsFlag(cmd)
	f.registerHTTPSFlags(cmd)
	return cmd
}

// createAndDisplayCollection creates the collection and shows it as the Python
// CLI does: the collection record (fields present only), or for -F json the
// collection document GCS returned.
//
// When timeoutLogin is set (a guest collection), a create GCS refuses because
// the high-assurance session timed out fails as Python's does: with a
// MissingLoginError that suggests timeoutLogin.
func createAndDisplayCollection(ctx context.Context, cmd *cobra.Command, client *gcs.CollectionClient, doc *gcs.CollectionDocument, timeoutLogin string) error {
	col, resp, err := client.CreateCollectionWithResponse(ctx, doc)
	if err != nil {
		if timeoutLogin != "" && isSessionTimeoutError(err) {
			return errhooks.NewMissingLoginError(sessionTimeoutMessage, timeoutLogin)
		}
		return fmt.Errorf("failed to create collection: %w", err)
	}
	if col == nil {
		col = &gcs.Collection{}
	}
	names := newIdentityNames(ctx, cmd)
	rec := collectionRecord(col, false, names)
	if err := names.Err(); err != nil {
		return err
	}
	return displayRecord(cmd, unpackedDoc(resp, "collection"), rec)
}

// identityOrCurrent returns identityID, or the current user's identity when it
// is empty (the Python CLI's --identity-id default).
func identityOrCurrent(ctx context.Context, identityID string) (string, error) {
	if identityID != "" {
		return identityID, nil
	}
	return currentIdentityID(ctx)
}

// selectUserCredential picks the caller's only User Credential on the mapped
// collection's storage gateway, as the Python CLI's _select_user_credential_id
// does.
func selectUserCredential(ctx context.Context, client *gcs.CollectionClient, ent *gcsEntity, mapped *gcs.Collection, localUsername, identityID string) (string, error) {
	creds, err := allUserCredentials(ctx, client, mapped.StorageGatewayID)
	if err != nil {
		return "", err
	}
	var matches []gcs.UserCredential
	for _, uc := range creds {
		if uc.IdentityID == identityID && (localUsername == "" || uc.Username == localUsername) {
			matches = append(matches, uc)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].ID, nil
	case 0:
		return "", fmt.Errorf("No valid gcs user credentials discovered.\n\n"+
			"Please first create a user credential on this endpoint:\n\n"+
			"\tCommand: globus endpoint user-credential create ...\n"+
			"\tEndpoint ID: %s\n"+
			"\tStorage Gateway ID: %s\n", ent.EndpointID, mapped.StorageGatewayID)
	default:
		or := "either --local-username or "
		if localUsername != "" {
			or = ""
		}
		return "", fmt.Errorf("More than one gcs user credential valid for creation. Please specify which user credential you'd like to use with %s--user-credential-id.", or)
	}
}

// allStorageGateways lists every storage gateway on the endpoint.
func allStorageGateways(ctx context.Context, client *gcs.CollectionClient) ([]gcs.StorageGateway, error) {
	pager := client.NewStorageGatewayPager(nil)
	var out []gcs.StorageGateway
	for pager.HasNext() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list storage gateways: %w", err)
		}
		out = append(out, page...)
	}
	return out, nil
}

// allUserCredentials lists every user credential (optionally on one storage
// gateway).
func allUserCredentials(ctx context.Context, client *gcs.CollectionClient, storageGatewayID string) ([]gcs.UserCredential, error) {
	pager := client.NewUserCredentialPager(&gcs.UserCredentialListOptions{StorageGateway: storageGatewayID})
	var out []gcs.UserCredential
	for pager.HasNext() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list user credentials: %w", err)
		}
		out = append(out, page...)
	}
	return out, nil
}

// legacyCreateFlags are the options of the earlier "collection create
// ENDPOINT_ID --type ..." form, kept (hidden) for compatibility.
type legacyCreateFlags struct {
	collectionFlags
	collectionType   string
	storageGatewayID string
	basePath         string
	mappedID         string
	userCredentialID string
}

// register adds the legacy options to the create group, hidden from help.
func (l *legacyCreateFlags) register(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&l.collectionType, "type", "", "Collection type: mapped or guest")
	fl.StringVar(&l.storageGatewayID, "storage-gateway-id", "", "Storage gateway ID (mapped collections)")
	fl.StringVar(&l.basePath, "base-path", "", "The location within the storage gateway where the collection is rooted")
	fl.StringVar(&l.mappedID, "mapped-collection-id", "", "Mapped collection ID (guest collections)")
	fl.StringVar(&l.userCredentialID, "user-credential-id", "", "Registered local user credential to associate with a guest collection")
	l.registerCommonFlags(cmd, true)
	l.registerIdentityFlag(cmd)
	l.registerMappedFlags(cmd)
	l.registerHTTPSFlags(cmd)
	fl.VisitAll(func(flag *pflag.Flag) { flag.Hidden = true })
}

// legacyCreate implements "collection create ENDPOINT_ID --type ...".
func legacyCreate(cmd *cobra.Command, l *legacyCreateFlags, endpointID string) error {
	var missing []string
	if !changed(cmd, "display-name") {
		missing = append(missing, `"display-name"`)
	}
	if !changed(cmd, "type") {
		missing = append(missing, `"type"`)
	}
	if len(missing) > 0 {
		return fmt.Errorf("required flag(s) %v not set (or use \"collection create mapped|guest\")", missing)
	}
	if l.collectionType != "mapped" && l.collectionType != "guest" {
		return fmt.Errorf("invalid --type %q: must be mapped or guest", l.collectionType)
	}
	if err := requireUUID("ENDPOINT_ID", endpointID); err != nil {
		return err
	}

	doc := &gcs.CollectionDocument{
		CollectionType:     l.collectionType,
		StorageGatewayID:   l.storageGatewayID,
		CollectionBasePath: l.basePath,
		MappedCollectionID: l.mappedID,
		UserCredentialID:   l.userCredentialID,
		IdentityID:         l.identityID,
	}
	if err := applyCollectionFlags(cmd, &l.collectionFlags, doc, nil); err != nil {
		return err
	}
	if err := setCollectionDatatype(doc); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	client, err := getManagerClient(ctx, endpointID)
	if err != nil {
		return err
	}
	col, err := client.CreateCollection(ctx, doc)
	if err != nil {
		return fmt.Errorf("failed to create collection: %w", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Created collection %s (%s)\n", col.ID, col.DisplayName)
	return nil
}
