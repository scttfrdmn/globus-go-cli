// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// UserCredentialCmd returns the "user-credential" group, mounted as both
// "gcs user-credential" and "endpoint user-credential" as in the Python CLI.
func UserCredentialCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "user-credential",
		Short: "Manage User Credentials on a GCS Endpoint",
	}
	cmd.AddCommand(
		userCredentialCreateCmd(),
		userCredentialDeleteCmd(),
		userCredentialListCmd(),
		userCredentialShowCmd(),
	)
	return cmd
}

// userCredentialListCmd returns "user-credential list ENDPOINT_ID".
func userCredentialListCmd() *cobra.Command {
	var storageGateway string
	cmd := &cobra.Command{
		Use:   "list ENDPOINT_ID",
		Short: "List all User Credentials on an Endpoint",
		Long:  `List all of your User Credentials on a Globus Connect Server v5 Endpoint.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			if storageGateway != "" {
				if err := requireUUID("--storage-gateway", storageGateway); err != nil {
					return err
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			resp, err := client.GetUserCredentialList(ctx, &gcs.UserCredentialListOptions{StorageGateway: storageGateway})
			if err != nil {
				return fmt.Errorf("failed to list user credentials: %w", err)
			}
			// Python CLI fields: ID, Display Name, Globus Identity, Local
			// Username, Invalid (identities are printed as IDs).
			type row struct {
				ID             string
				DisplayName    string
				GlobusIdentity string
				LocalUsername  string
				Invalid        string
			}
			rows := make([]row, 0, len(resp.Data))
			for _, uc := range resp.Data {
				rows = append(rows, row{uc.ID, orNone(uc.DisplayName), uc.IdentityID, uc.Username, pyBool(uc.Invalid)})
			}
			return displayTable(cmd, resp, rows, []string{"ID", "DisplayName", "GlobusIdentity", "LocalUsername", "Invalid"})
		},
	}
	cmd.Flags().StringVar(&storageGateway, "storage-gateway", "", "Filter results to User Credentials on a Storage Gateway specified by this UUID")
	return cmd
}

// userCredentialRecord is the Python CLI's user-credential show record.
func userCredentialRecord(uc *gcs.UserCredential) record {
	return record{
		{"ID", uc.ID},
		{"Display Name", orNone(uc.DisplayName)},
		{"Globus Identity", orNone(uc.IdentityID)},
		{"Local Username", orNone(uc.Username)},
		{"Connector", orNone(connectorName(uc.ConnectorID))},
		{"Invalid", pyBool(uc.Invalid)},
		{"Provisioned", pyBool(uc.Provisioned)},
		{"Policies", sortedJSON(uc.Policies)},
	}
}

// userCredentialShowCmd returns "user-credential show ENDPOINT_ID
// USER_CREDENTIAL_ID".
func userCredentialShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show ENDPOINT_ID USER_CREDENTIAL_ID",
		Short: "Show a specific User Credential on an Endpoint",
		Long:  `Show a specific User Credential on a given Globus Connect Server v5 Endpoint.`,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDs(args, "ENDPOINT_ID", "USER_CREDENTIAL_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			uc, err := client.GetUserCredential(ctx, args[1])
			if err != nil {
				return fmt.Errorf("failed to get user credential: %w", err)
			}
			return displayRecord(cmd, uc, userCredentialRecord(uc))
		},
	}
}

// userCredentialDeleteCmd returns "user-credential delete ENDPOINT_ID
// USER_CREDENTIAL_ID".
func userCredentialDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete ENDPOINT_ID USER_CREDENTIAL_ID",
		Short: "Delete a specific User Credential on an Endpoint",
		Long:  `Delete a specific User Credential on a given Globus Connect Server v5 Endpoint.`,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDs(args, "ENDPOINT_ID", "USER_CREDENTIAL_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			if err := client.DeleteUserCredential(ctx, args[1]); err != nil {
				return fmt.Errorf("failed to delete user credential: %w", err)
			}
			// The SDK does not return the response message; this is the text
			// GCS reports for a successful delete.
			return displaySuccess(cmd, "Deleted User Credential "+args[1])
		},
	}
}

// userCredentialCreateCmd returns "user-credential create {posix,s3,from-json}".
func userCredentialCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a User Credential on an Endpoint",
	}
	cmd.AddCommand(userCredentialFromJSONCmd(), userCredentialPosixCmd(), userCredentialS3Cmd())
	return cmd
}

// userCredentialPosixCmd returns "user-credential create posix ENDPOINT_ID
// STORAGE_GATEWAY GLOBUS_IDENTITY LOCAL_USERNAME".
func userCredentialPosixCmd() *cobra.Command {
	var displayName string
	cmd := &cobra.Command{
		Use:   "posix ENDPOINT_ID STORAGE_GATEWAY GLOBUS_IDENTITY LOCAL_USERNAME",
		Short: "Create a User Credential for a POSIX storage gateway",
		Args:  cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			return createUserCredential(cmd, args, displayName, nil)
		},
	}
	cmd.Flags().StringVar(&displayName, "display-name", "", "Display name for the credential")
	return cmd
}

// userCredentialS3Cmd returns "user-credential create s3 ENDPOINT_ID
// STORAGE_GATEWAY GLOBUS_IDENTITY LOCAL_USERNAME S3_KEY_ID S3_SECRET_KEY".
func userCredentialS3Cmd() *cobra.Command {
	var displayName string
	cmd := &cobra.Command{
		Use:   "s3 ENDPOINT_ID STORAGE_GATEWAY GLOBUS_IDENTITY LOCAL_USERNAME S3_KEY_ID S3_SECRET_KEY",
		Short: "Create a User Credential for an S3 Storage Gateway",
		Args:  cobra.ExactArgs(6),
		RunE: func(cmd *cobra.Command, args []string) error {
			policies, err := json.Marshal(map[string]string{
				"DATA_TYPE":     "s3_user_credential_policies#1.0.0",
				"s3_key_id":     args[4],
				"s3_secret_key": args[5],
			})
			if err != nil {
				return err
			}
			return createUserCredential(cmd, args[:4], displayName, policies)
		},
	}
	cmd.Flags().StringVar(&displayName, "display-name", "", "Display name for the credential")
	return cmd
}

// createUserCredential creates a credential from ENDPOINT_ID STORAGE_GATEWAY
// GLOBUS_IDENTITY LOCAL_USERNAME. GLOBUS_IDENTITY may be a username; when it
// does not resolve, identity_id is omitted (GCS then uses the caller), as in
// the Python CLI.
func createUserCredential(cmd *cobra.Command, args []string, displayName string, policies json.RawMessage) error {
	endpointID, storageGateway, identity, username := args[0], args[1], args[2], args[3]
	if err := requireUUIDs(args, "ENDPOINT_ID", "STORAGE_GATEWAY"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	client, err := getManagerClient(ctx, endpointID)
	if err != nil {
		return err
	}
	identityID, err := lookupIdentityID(ctx, identity)
	if err != nil {
		return err
	}
	doc := &gcs.UserCredentialDocument{
		DataType:         "user_credential#1.0.0",
		StorageGatewayID: storageGateway,
		IdentityID:       identityID,
		Username:         username,
		Policies:         policies,
	}
	if changed(cmd, "display-name") {
		doc.DisplayName = displayName
	}
	return submitUserCredential(ctx, cmd, client, doc)
}

// userCredentialDocFields are the JSON fields gcs.UserCredentialDocument
// carries.
var userCredentialDocFields = map[string]bool{
	"DATA_TYPE": true, "identity_id": true, "connector_id": true, "username": true,
	"display_name": true, "storage_gateway_id": true, "policies": true,
}

// userCredentialFromJSONCmd returns "user-credential create from-json
// ENDPOINT_ID USER_CREDENTIAL_JSON".
func userCredentialFromJSONCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "from-json ENDPOINT_ID [JSON_FILE|JSON|file:JSON_FILE]",
		Short: "Create a User Credential from a JSON document",
		Long: `Create a User Credential on an endpoint from a JSON document.

The document may use the fields of a GCS user_credential document that can be
set on creation: DATA_TYPE, identity_id, connector_id, username, display_name,
storage_gateway_id and policies.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			raw, err := readJSONArg(args[1], "USER_CREDENTIAL_JSON")
			if err != nil {
				return err
			}
			var obj map[string]json.RawMessage
			if json.Unmarshal(raw, &obj) != nil || obj == nil {
				return fmt.Errorf("User Credential JSON must be a JSON object")
			}
			// Refuse fields the SDK document would silently drop.
			var unknown []string
			for k := range obj {
				if !userCredentialDocFields[k] {
					unknown = append(unknown, k)
				}
			}
			if len(unknown) > 0 {
				sort.Strings(unknown)
				return fmt.Errorf("User Credential JSON has field(s) not supported by the SDK's UserCredentialDocument: %s", strings.Join(unknown, ", "))
			}
			doc := &gcs.UserCredentialDocument{}
			if err := json.Unmarshal(raw, doc); err != nil {
				return fmt.Errorf("invalid User Credential JSON: %w", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			return submitUserCredential(ctx, cmd, client, doc)
		},
	}
}

// submitUserCredential creates the credential and displays the result: -F
// json emits the credential document; text the creation message.
func submitUserCredential(ctx context.Context, cmd *cobra.Command, client *gcs.CollectionClient, doc *gcs.UserCredentialDocument) error {
	uc, err := client.CreateUserCredential(ctx, doc)
	if err != nil {
		return fmt.Errorf("failed to create user credential: %w", err)
	}
	f := formatter(cmd)
	if f.Format == output.FormatJSON {
		return f.FormatOutput(uc, nil)
	}
	// The SDK does not return the response message; this is the text GCS
	// reports for a successful create.
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created User Credential %s\n", uc.ID)
	return err
}
