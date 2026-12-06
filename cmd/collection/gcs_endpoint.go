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

// gcsEndpointCmd returns "gcs endpoint {show,update,set-subscription-id,role}",
// matching the Python CLI.
func gcsEndpointCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "endpoint",
		Short: "Manage Globus Connect Server (GCS) endpoints",
	}
	cmd.AddCommand(gcsEndpointShowCmd(), gcsEndpointUpdateCmd(), gcsEndpointSetSubscriptionIDCmd(), gcsEndpointRoleCmd())
	return cmd
}

// endpointRecord is the Python CLI's GCS_ENDPOINT_FIELDS record.
func endpointRecord(ep *gcs.Endpoint) record {
	return record{
		{"Endpoint ID", orNone(ep.ID)},
		{"Display Name", orNone(ep.DisplayName)},
		{"Allow UDT", fuzzyBool(ep.AllowUDT)},
		{"Contact Email", orNone(ep.ContactEmail)},
		{"Contact Info", orNone(ep.ContactInfo)},
		{"Department", orNone(ep.Department)},
		{"Description", orNone(ep.Description)},
		{"Earliest Last Access", pyDate(ep.EarliestLastAccess)},
		{"GCS Manager URL", orNone(ep.GCSManagerURL)},
		{"GridFTP Control Channel Port", intOrNone(ep.GridFTPControlChannelPort)},
		{"Info Link", orNone(ep.InfoLink)},
		{"Keywords", joinList(ep.Keywords)},
		{"Network Use", orNone(ep.NetworkUse)},
		{"Network Use (Concurrency)", networkUse(ep.NetworkUse, ep.PreferredConcurrency, ep.MaxConcurrency)},
		{"Network Use (Parallelism)", networkUse(ep.NetworkUse, ep.PreferredParallelism, ep.MaxParallelism)},
		{"Organization", orNone(ep.Organization)},
		{"Public", fuzzyBool(ep.Public)},
		{"Subscription ID", orNone(ep.SubscriptionID)},
	}
}

// parseSubscriptionID parses a {SUBSCRIPTION_ID|DEFAULT|null} value
// (case-insensitive DEFAULT and null). It returns nil for null, and
// gcs.DefaultSubscriptionID or the UUID (canonicalized) otherwise; ok is false
// when value is none of these.
func parseSubscriptionID(value string) (id *string, ok bool) {
	switch {
	case strings.EqualFold(value, "null"):
		return nil, true
	case strings.EqualFold(value, gcs.DefaultSubscriptionID):
		return strPtr(gcs.DefaultSubscriptionID), true
	case isUUID(value):
		return strPtr(canonicalUUID(value)), true
	}
	return nil, false
}

// gcsEndpointSetSubscriptionIDCmd returns "gcs endpoint set-subscription-id
// ENDPOINT_ID {SUBSCRIPTION_ID|DEFAULT|null}".
func gcsEndpointSetSubscriptionIDCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-subscription-id ENDPOINT_ID {SUBSCRIPTION_ID|DEFAULT|null}",
		Short: "Set a GCS Endpoint's subscription",
		Long: `Update an endpoint's subscription.

SUBSCRIPTION_ID must be one of: (1) A valid subscription ID (UUID), (2) the
value "DEFAULT" (requires that you manage exactly one subscription & assigns
the endpoint to that subscription), or (3) the value "null" (clears the
endpoint's subscription).

Setting a subscription requires that you are a subscription manager for the
subscription being assigned.

Removing a subscription requires that you are either (1) a subscription
manager for the current assigned subscription group or (2) an admin of the
endpoint.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireUUID("ENDPOINT_ID", args[0]); err != nil {
				return err
			}
			subscriptionID, ok := parseSubscriptionID(args[1])
			if !ok {
				return fmt.Errorf(`Invalid value for 'SUBSCRIPTION_ID': %s is invalid. Expected either a UUID or the special values "DEFAULT" or "null"`, args[1])
			}
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			resp, err := client.SetEndpointSubscriptionID(ctx, subscriptionID)
			if err != nil {
				return fmt.Errorf("failed to set endpoint subscription: %w", err)
			}
			return displayResult(cmd, resp, resp.Message)
		},
	}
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
			doc := &gcs.EndpointDocument{}
			// Plain string options: "" is sent as given, as in the Python
			// CLI (the typed fields would omit it).
			for _, opt := range []struct {
				name, key, val string
				dst            *string
			}{
				{"contact-email", "contact_email", contactEmail, &doc.ContactEmail},
				{"contact-info", "contact_info", contactInfo, &doc.ContactInfo},
				{"department", "department", department, &doc.Department},
				{"description", "description", description, &doc.Description},
				{"display-name", "display_name", displayName, &doc.DisplayName},
				{"info-link", "info_link", infoLink, &doc.InfoLink},
				{"organization", "organization", organization, &doc.Organization},
			} {
				switch {
				case !changed(cmd, opt.name):
				case opt.val == "":
					setAdditional(&doc.AdditionalFields, opt.key, "")
				default:
					*opt.dst = opt.val
				}
			}
			if changed(cmd, "allow-udt") {
				v, err := parseClickBool("--allow-udt", allowUDT)
				if err != nil {
					return err
				}
				doc.AllowUDT = &v
			}
			if changed(cmd, "gridftp-control-channel-port") {
				// "null" sends an explicit null: the default port. Like Python,
				// an empty value is rejected.
				if v := strings.TrimSpace(gridftpPort); v == "null" {
					setAdditional(&doc.AdditionalFields, "gridftp_control_channel_port", nil)
				} else {
					port, err := strconv.Atoi(v)
					if err != nil {
						return fmt.Errorf(`Invalid value for '--gridftp-control-channel-port': %s is not a valid integer or the string "null"`, gridftpPort)
					}
					doc.GridFTPControlChannelPort = &port
				}
			}
			if changed(cmd, "keywords") {
				if len(keywords) == 0 {
					// --keywords "" clears the keywords.
					setAdditional(&doc.AdditionalFields, "keywords", []string{})
				} else {
					doc.Keywords = keywords
				}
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
					setAdditional(&doc.AdditionalFields, "subscription_id", nil)
				case strings.EqualFold(subscriptionID, gcs.DefaultSubscriptionID):
					doc.SubscriptionID = strPtr(gcs.DefaultSubscriptionID)
				case isUUID(subscriptionID):
					doc.SubscriptionID = strPtr(subscriptionID)
				default:
					return fmt.Errorf("Invalid value for '--subscription-id': %s is not a valid Subscription ID", subscriptionID)
				}
			}
			// gridftp_control_channel_port (even null) needs endpoint#1.1.0.
			doc.DataType = "endpoint#1.0.0"
			if changed(cmd, "gridftp-control-channel-port") {
				doc.DataType = "endpoint#1.1.0"
			}

			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			client, err := getManagerClient(ctx, args[0])
			if err != nil {
				return err
			}
			ep, resp, err := client.UpdateEndpointWithResponse(ctx, doc, &gcs.UpdateEndpointOptions{Include: []string{"endpoint"}})
			if err != nil {
				return fmt.Errorf("failed to update endpoint: %w", err)
			}
			if ep == nil {
				// No endpoint in the response: the Python CLI then shows
				// the envelope, which has none of the record's fields.
				ep = &gcs.Endpoint{}
			}
			return displayRecord(cmd, unpackedDoc(resp, "endpoint"), endpointRecord(ep))
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&allowUDT, "allow-udt", "", "A flag indicating whether UDT is allowed for this endpoint (true or false)")
	fl.StringVar(&contactEmail, "contact-email", "", "Email address of the end-user-facing support contact for this endpoint")
	fl.StringVar(&contactInfo, "contact-info", "", "Other end-user-facing non-email contact information for the endpoint, e.g. phone and mailing address")
	fl.StringVar(&department, "department", "", "[Searchable] The department within an organization which runs the server(s) represented by this endpoint")
	fl.StringVar(&description, "description", "", "A human-readable description of the endpoint (max: 4096 characters)")
	fl.StringVar(&displayName, "display-name", "", "[Searchable] A human-readable, non-unique name for the endpoint")
	fl.StringVar(&gridftpPort, "gridftp-control-channel-port", "", "[INT|null] The TCP port which the Globus control channel should listen on; \"null\" restores the default (port 443)")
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
	fl.StringVar(&subscriptionID, "subscription-id", "", "[<uuid>|DEFAULT|null] '<uuid>' will set an exact subscription. 'null' will remove the current subscription. 'DEFAULT' will instruct GCS to infer and set the subscription from your user (requires that you are a subscription manager of exactly one subscription)")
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
			names := newIdentityNames(ctx, cmd)
			for _, r := range roles {
				names.addPrincipals(r.Principal)
			}
			type row struct{ ID, Role, Principal string }
			rows := make([]row, 0, len(roles))
			for _, r := range roles {
				rows = append(rows, row{r.ID, r.Role, names.principal(r.Principal)})
			}
			if err := names.Err(); err != nil {
				return err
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
			names := newIdentityNames(ctx, cmd)
			rec := roleRecord(role, names)
			if err := names.Err(); err != nil {
				return err
			}
			return displayRecord(cmd, role, rec)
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
			created, resp, err := client.CreateRoleWithResponse(ctx, &gcs.GCSRoleDocument{DataType: "role#1.0.0", Role: role, Principal: urn})
			if err != nil {
				return fmt.Errorf("failed to create role: %w", err)
			}
			if created == nil {
				created = &gcs.GCSRole{}
			}
			names := newIdentityNames(ctx, cmd)
			rec := roleRecord(created, names)
			if err := names.Err(); err != nil {
				return err
			}
			return displayRecord(cmd, unpackedDoc(resp, "role"), rec)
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
			resp, err := client.DeleteRoleWithResponse(ctx, args[1])
			if err != nil {
				return fmt.Errorf("failed to delete role: %w", err)
			}
			// The Python CLI prints the response message here (and the
			// code for "collection role delete").
			return displayResult(cmd, resp, resp.Message)
		},
	}
}
