// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// gcsEndpointCmd returns "gcs endpoint {show,update,role}", matching the
// Python CLI. ("set-subscription-id" is not provided: the SDK has no method for
// the GCS Manager's PUT /endpoint/subscription_id.)
func gcsEndpointCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "endpoint",
		Short: "Manage Globus Connect Server (GCS) endpoints",
	}
	cmd.AddCommand(gcsEndpointShowCmd(), gcsEndpointUpdateCmd(), gcsEndpointRoleCmd())
	return cmd
}

// endpointRecord is the Python CLI's GCS_ENDPOINT_FIELDS record, limited to the
// fields the SDK's gcs.Endpoint carries (it has no allow_udt, contact_info,
// department, earliest_last_access, gridftp_control_channel_port, info_link, or
// max/preferred concurrency and parallelism).
func endpointRecord(ep *gcs.Endpoint) record {
	r := record{
		{"Endpoint ID", ep.ID},
		{"Display Name", orNone(ep.DisplayName)},
		{"Contact Email", orNone(ep.ContactEmail)},
		{"Description", orNone(ep.Description)},
		{"GCS Manager URL", orNone(ep.GCSManagerURL)},
		{"Keywords", joinList(ep.Keywords)},
		{"Network Use", orNone(ep.NetworkUse)},
	}
	// For a custom network use the Python CLI shows the preferred/max
	// concurrency and parallelism, which the SDK does not expose.
	if ep.NetworkUse != "custom" {
		r.add("Network Use (Concurrency)", orNone(ep.NetworkUse))
		r.add("Network Use (Parallelism)", orNone(ep.NetworkUse))
	}
	r.add("Organization", orNone(ep.Organization))
	r.add("Public", pyBool(ep.Public))
	r.add("Subscription ID", orNone(ep.SubscriptionID))
	return r
}

// gcsEndpointShowCmd returns "gcs endpoint show ENDPOINT_ID".
func gcsEndpointShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show ENDPOINT_ID",
		Short: "Display information about a particular GCS Endpoint",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			ep, err := client.GetEndpoint(ctx)
			if err != nil {
				return fmt.Errorf("failed to get endpoint: %w", err)
			}
			return displayRecord(cmd, ep, endpointRecord(ep))
		},
	}
}

// parseClickBool parses a value the way click's BOOL type does.
func parseClickBool(name, value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("Invalid value for '%s': '%s' is not a valid boolean.", name, value)
}

// gcsEndpointUpdateCmd returns "gcs endpoint update ENDPOINT_ID".
func gcsEndpointUpdateCmd() *cobra.Command {
	var (
		allowUDT             string
		contactEmail         string
		contactInfo          string
		department           string
		description          string
		displayName          string
		gridftpPort          string
		infoLink             string
		keywords             []string
		maxConcurrency       int
		maxParallelism       int
		networkUse           string
		organization         string
		preferredConcurrency int
		preferredParallelism int
		public, private      bool
		subscriptionID       string
	)
	cmd := &cobra.Command{
		Use:   "update ENDPOINT_ID",
		Short: "Update a GCS Endpoint",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			doc := &gcs.EndpointDocument{
				ContactEmail: contactEmail,
				ContactInfo:  contactInfo,
				Department:   department,
				Description:  description,
				DisplayName:  displayName,
				InfoLink:     infoLink,
				Organization: organization,
			}
			if changed(cmd, "allow-udt") {
				v, err := parseClickBool("--allow-udt", allowUDT)
				if err != nil {
					return err
				}
				doc.AllowUDT = &v
			}
			if changed(cmd, "gridftp-control-channel-port") {
				if gridftpPort == "" {
					return fmt.Errorf("--gridftp-control-channel-port \"\" (null) is not supported: the SDK's EndpointDocument cannot send an explicit null")
				}
				port, err := strconv.Atoi(gridftpPort)
				if err != nil {
					return fmt.Errorf("Invalid value for '--gridftp-control-channel-port': '%s' is not a valid integer.", gridftpPort)
				}
				doc.GridFTPControlChannelPort = &port
			}
			if changed(cmd, "keywords") {
				doc.Keywords = keywords
			}
			if changed(cmd, "network-use") {
				switch networkUse {
				case "normal", "minimal", "aggressive", "custom":
					doc.NetworkUse = networkUse
				default:
					return fmt.Errorf("Invalid value for '--network-use': '%s' is not one of 'normal', 'minimal', 'aggressive', 'custom'.", networkUse)
				}
			}
			for _, opt := range []struct {
				name string
				val  int
				dst  **int
			}{
				{"max-concurrency", maxConcurrency, &doc.MaxConcurrency},
				{"max-parallelism", maxParallelism, &doc.MaxParallelism},
				{"preferred-concurrency", preferredConcurrency, &doc.PreferredConcurrency},
				{"preferred-parallelism", preferredParallelism, &doc.PreferredParallelism},
			} {
				if changed(cmd, opt.name) {
					v := opt.val
					*opt.dst = &v
				}
			}
			if networkUse == "custom" && (doc.MaxConcurrency == nil || doc.MaxParallelism == nil ||
				doc.PreferredConcurrency == nil || doc.PreferredParallelism == nil) {
				return fmt.Errorf("When network-use is set to custom, you must also supply `--preferred-concurrency`, `--max-concurrency`, `--preferred-parallelism`, and `--max-parallelism`")
			}
			var err error
			if doc.Public, err = pairedBool(cmd, "public", "private"); err != nil {
				return err
			}
			if changed(cmd, "subscription-id") {
				switch {
				case strings.EqualFold(subscriptionID, "null"):
					return fmt.Errorf("--subscription-id null is not supported: the SDK's EndpointDocument cannot send an explicit null")
				case strings.EqualFold(subscriptionID, "default"):
					doc.SubscriptionID = strPtr("DEFAULT")
				case isUUID(subscriptionID):
					doc.SubscriptionID = strPtr(subscriptionID)
				default:
					return fmt.Errorf("Invalid value for '--subscription-id': %s is not a valid Subscription ID", subscriptionID)
				}
			}
			doc.DataType = "endpoint#1.0.0"
			if doc.GridFTPControlChannelPort != nil {
				doc.DataType = "endpoint#1.1.0"
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			ep, err := client.UpdateEndpoint(ctx, doc, &gcs.UpdateEndpointOptions{Include: []string{"endpoint"}})
			if err != nil {
				return fmt.Errorf("failed to update endpoint: %w", err)
			}
			return displayRecord(cmd, ep, endpointRecord(ep))
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&allowUDT, "allow-udt", "", "A flag indicating whether UDT is allowed for this endpoint (true or false)")
	fl.StringVar(&contactEmail, "contact-email", "", "Email address of the end-user-facing support contact for this endpoint")
	fl.StringVar(&contactInfo, "contact-info", "", "Other end-user-facing non-email contact information for the endpoint, e.g. phone and mailing address")
	fl.StringVar(&department, "department", "", "[Searchable] The department within an organization which runs the server(s) represented by this endpoint")
	fl.StringVar(&description, "description", "", "A human-readable description of the endpoint (max: 4096 characters)")
	fl.StringVar(&displayName, "display-name", "", "[Searchable] A human-readable, non-unique name for the endpoint")
	fl.StringVar(&gridftpPort, "gridftp-control-channel-port", "", "The TCP port which the Globus control channel should listen on")
	fl.StringVar(&infoLink, "info-link", "", "An end-user-facing URL for a webpage with more information about the endpoint")
	fl.StringSliceVar(&keywords, "keywords", nil, "[Searchable] A comma-separated list of search keywords")
	fl.IntVar(&maxConcurrency, "max-concurrency", 0, "The endpoint network's custom max concurrency. Requires `network-use` be set to `custom`")
	fl.IntVar(&maxParallelism, "max-parallelism", 0, "The endpoint network's custom max parallelism. Requires `network-use` be set to `custom`")
	fl.StringVar(&networkUse, "network-use", "", "A control valve for how Globus will interact with this endpoint over the network: normal, minimal, aggressive, or custom. If custom, you must also provide max and preferred concurrency as well as max and preferred parallelism")
	fl.StringVar(&organization, "organization", "", "The organization which runs the server(s) represented by the endpoint")
	fl.IntVar(&preferredConcurrency, "preferred-concurrency", 0, "The endpoint network's custom preferred concurrency. Requires `network-use` be set to `custom`")
	fl.IntVar(&preferredParallelism, "preferred-parallelism", 0, "The endpoint network's custom preferred parallelism. Requires `network-use` be set to `custom`")
	fl.BoolVar(&public, "public", false, "Make this endpoint visible to all other Globus users")
	fl.BoolVar(&private, "private", false, "Make this endpoint visible only to users with a role on it, on one of its collections, or in a domain with access to one of its storage gateways")
	fl.StringVar(&subscriptionID, "subscription-id", "", "[<uuid>|DEFAULT] '<uuid>' will set an exact subscription. 'DEFAULT' will instruct GCS to infer and set the subscription from your user (requires that you are a subscription manager of exactly one subscription)")
	return cmd
}

// gcsEndpointRoleCmd returns "gcs endpoint role {list,show,create,delete}".
func gcsEndpointRoleCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "role",
		Short: "Manage Globus Connect Server (GCS) roles",
	}
	cmd.AddCommand(gcsEndpointRoleListCmd(), gcsEndpointRoleShowCmd(), gcsEndpointRoleCreateCmd(), gcsEndpointRoleDeleteCmd())
	return cmd
}

// gcsEndpointRoleListCmd returns "gcs endpoint role list ENDPOINT_ID".
func gcsEndpointRoleListCmd() *cobra.Command {
	var allRoles bool
	cmd := &cobra.Command{
		Use:   "list ENDPOINT_ID",
		Short: "List all roles on a GCS Endpoint associated with you",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			opts := &gcs.RoleListOptions{}
			if allRoles {
				opts.Include = "all_roles"
			}
			roles := []gcs.GCSRole{}
			pager := client.NewRolePager(opts)
			for pager.HasNext() {
				page, err := pager.NextPage(ctx)
				if err != nil {
					return fmt.Errorf("failed to list roles: %w", err)
				}
				roles = append(roles, page...)
			}
			type row struct{ ID, Role, Principal string }
			rows := make([]row, 0, len(roles))
			for _, r := range roles {
				rows = append(rows, row{r.ID, r.Role, r.Principal})
			}
			return displayTable(cmd, dataList[gcs.GCSRole]{Data: roles}, rows, []string{"ID", "Role", "Principal"})
		},
	}
	cmd.Flags().BoolVar(&allRoles, "all-roles", false, "Show all roles, not just yours")
	return cmd
}

// gcsEndpointRoleShowCmd returns "gcs endpoint role show ENDPOINT_ID ROLE_ID".
func gcsEndpointRoleShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show ENDPOINT_ID ROLE_ID",
		Short: "Describe a particular role on a GCS Endpoint",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDs(args, "ENDPOINT_ID", "ROLE_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			role, err := client.GetRole(ctx, args[1])
			if err != nil {
				return fmt.Errorf("failed to get role: %w", err)
			}
			return displayRecord(cmd, role, roleRecord(role))
		},
	}
}

// gcsEndpointRoles are the roles "gcs endpoint role create" accepts.
var gcsEndpointRoles = []string{"administrator", "activity_manager", "activity_monitor"}

// gcsEndpointRoleCreateCmd returns "gcs endpoint role create ENDPOINT_ID ROLE
// PRINCIPAL".
func gcsEndpointRoleCreateCmd() *cobra.Command {
	var principalType string
	cmd := &cobra.Command{
		Use:   "create ENDPOINT_ID ROLE PRINCIPAL",
		Short: "Create a role on a GCS Endpoint",
		Long: `Create a role on a GCS Endpoint.

ROLE must be one of "administrator", "activity_manager", or "activity_monitor".

PRINCIPAL must be a username, UUID, or URN associated with a globus identity or
group. If UUID, use --principal-type to specify the type (defaults to
"identity").`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			endpointID, role, principal := args[0], args[1], args[2]
			if err := requireUUID("ENDPOINT_ID", endpointID); err != nil {
				return err
			}
			valid := false
			for _, r := range gcsEndpointRoles {
				valid = valid || r == role
			}
			if !valid {
				return fmt.Errorf("Invalid value for 'ROLE': '%s' is not one of %s.", role, strings.Join(gcsEndpointRoles, ", "))
			}
			if principalType != "" && principalType != "identity" && principalType != "group" {
				return fmt.Errorf("Invalid value for '--principal-type': '%s' is not one of 'identity', 'group'.", principalType)
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, endpointID)
			if err != nil {
				return err
			}
			urn, err := resolvePrincipalURN(ctx, principalType, principal)
			if err != nil {
				return err
			}
			created, err := client.CreateRole(ctx, &gcs.GCSRoleDocument{DataType: "role#1.0.0", Role: role, Principal: urn})
			if err != nil {
				return fmt.Errorf("failed to create role: %w", err)
			}
			return displayRecord(cmd, created, roleRecord(created))
		},
	}
	cmd.Flags().StringVar(&principalType, "principal-type", "", "Qualifier to specify what type of principal (identity or group) is provided")
	return cmd
}

// gcsEndpointRoleDeleteCmd returns "gcs endpoint role delete ENDPOINT_ID
// ROLE_ID".
func gcsEndpointRoleDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete ENDPOINT_ID ROLE_ID",
		Short: "Delete a role from a GCS Endpoint",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUIDs(args, "ENDPOINT_ID", "ROLE_ID"); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			if err := client.DeleteRole(ctx, args[1]); err != nil {
				return fmt.Errorf("failed to delete role: %w", err)
			}
			// The Python CLI prints the response message, which the SDK's
			// DeleteRole does not return.
			return displaySuccess(cmd, "success")
		},
	}
}
