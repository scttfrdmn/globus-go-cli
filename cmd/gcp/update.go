// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package gcp

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

// gcpUpdateFlags holds the "gcp update mapped|guest" options, matching the
// Python CLI's endpointish update parameters (keywords as a plain string).
type gcpUpdateFlags struct {
	displayName               string
	description               string
	infoLink                  string
	contactInfo               string
	contactEmail              string
	organization              string
	department                string
	keywords                  string
	defaultDirectory          string
	userMessage               string
	userMessageLink           string
	verify                    string
	public                    bool
	private                   bool
	forceEncryption           bool
	noForceEncryption         bool
	subscriptionAdminVerified string
	subscriptionID            string
	activityNotifications     string
}

// gcpUpdateCmd returns the "gcp update" group (Python globus-cli 3.45.0).
func gcpUpdateCmd() *cobra.Command {
	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Update Globus Connect Personal collections",
	}
	updateCmd.AddCommand(gcpUpdateMappedCmd(), gcpUpdateGuestCmd())
	return updateCmd
}

func gcpUpdateMappedCmd() *cobra.Command {
	var f gcpUpdateFlags
	cmd := &cobra.Command{
		Use:   "mapped COLLECTION_ID",
		Short: "Update a GCP Mapped Collection",
		Long: `Update a Globus Connect Personal Mapped Collection.

In GCP, the Mapped Collection and Endpoint are synonymous.

Passing an empty string to a text option (for example --description "")
clears that field.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGCPUpdate(cmd, args[0], &f, true)
		},
	}
	registerUpdateFlags(cmd, &f, true)
	return cmd
}

func gcpUpdateGuestCmd() *cobra.Command {
	var f gcpUpdateFlags
	cmd := &cobra.Command{
		Use:   "guest COLLECTION_ID",
		Short: "Update a Guest Collection on GCP",
		Long: `Update a Guest Collection on a Globus Connect Personal Mapped Collection.

Passing an empty string to a text option (for example --description "")
clears that field.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGCPUpdate(cmd, args[0], &f, false)
		},
	}
	registerUpdateFlags(cmd, &f, false)
	return cmd
}

// registerUpdateFlags adds the "gcp update" options. Mapped collections also
// take --public/--private, the user-message options and --subscription-id;
// guest collections take --activity-notifications instead.
func registerUpdateFlags(cmd *cobra.Command, f *gcpUpdateFlags, mapped bool) {
	fl := cmd.Flags()
	fl.StringVar(&f.displayName, "display-name", "", "Name for the collection")
	fl.StringVar(&f.description, "description", "", "Description for the collection")
	fl.StringVar(&f.infoLink, "info-link", "", "Link for info about the collection")
	fl.StringVar(&f.contactInfo, "contact-info", "", "Contact info for the collection")
	fl.StringVar(&f.contactEmail, "contact-email", "", "Contact email for the collection")
	fl.StringVar(&f.organization, "organization", "", "Organization for the collection")
	fl.StringVar(&f.department, "department", "", "Department which operates the collection")
	fl.StringVar(&f.keywords, "keywords", "", "Comma separated list of keywords to help searches for the collection")
	fl.StringVar(&f.defaultDirectory, "default-directory", "", "Default directory when browsing or executing tasks on the collection")
	fl.BoolVar(&f.forceEncryption, "force-encryption", false, "Force the collection to encrypt transfers")
	fl.BoolVar(&f.noForceEncryption, "no-force-encryption", false, "Do not force the collection to encrypt transfers")
	fl.StringVar(&f.verify, "verify", "", "File integrity verification policy after transfer: force, disable, or default. "+
		"When set on mapped collections, this policy is inherited by any guest collections")
	fl.StringVar(&f.subscriptionAdminVerified, "subscription-admin-verified", "", "Grant (true) or revoke (false) subscription verification status. "+
		"'true' requires administrator roles on both the collection and the subscription group; "+
		"'false' requires only an administrator role on the collection")
	cmd.MarkFlagsMutuallyExclusive("force-encryption", "no-force-encryption")

	if mapped {
		fl.BoolVar(&f.public, "public", false, "Set the collection to be public")
		fl.BoolVar(&f.private, "private", false, "Set the collection to be private")
		fl.StringVar(&f.userMessage, "user-message", "", "A message for clients to display to users when interacting with this collection")
		fl.StringVar(&f.userMessageLink, "user-message-link", "", "Link to additional messaging for clients to display to users "+
			"when interacting with this collection. Should be an HTTP or HTTPS URL")
		fl.StringVar(&f.subscriptionID, "subscription-id", "", "Set the collection as managed with the given subscription ID")
		cmd.MarkFlagsMutuallyExclusive("public", "private")
		return
	}
	fl.StringVar(&f.activityNotifications, "activity-notifications", "", "Comma-separated list of conditions from all, succeeded, failed, source, destination. "+
		"Activity-monitoring roles on the guest collection receive email notifications when a matching transfer task completes. "+
		`'source'/'destination' filter on the collection's role in the transfer and 'succeeded'/'failed' on the task status; `+
		`'all' enables notifications for all tasks. Use "" to remove the policy`)
}

func runGCPUpdate(cmd *cobra.Command, collectionID string, f *gcpUpdateFlags, mapped bool) error {
	doc, err := buildUpdateDoc(cmd, f, mapped)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := getClient(ctx)
	if err != nil {
		return err
	}
	resp, err := client.UpdateEndpoint(ctx, collectionID, doc)
	if err != nil {
		return fmt.Errorf("failed to update collection: %w", err)
	}
	return renderMessage(cmd.OutOrStdout(), resp)
}

// buildUpdateDoc assembles the endpoint document for "gcp update" from the
// flags the user provided. As in the Python CLI, an empty string clears the
// nullable text fields (sent as JSON null).
func buildUpdateDoc(cmd *cobra.Command, f *gcpUpdateFlags, mapped bool) (map[string]interface{}, error) {
	changed := cmd.Flags().Changed
	doc := map[string]interface{}{"DATA_TYPE": "endpoint"}
	if mapped {
		doc["is_globus_connect"] = true
	}

	setString := func(flag, key, val string) {
		if changed(flag) {
			doc[key] = val
		}
	}
	setNullable := func(flag, key, val string) {
		if !changed(flag) {
			return
		}
		if val == "" {
			doc[key] = nil
			return
		}
		doc[key] = val
	}

	setString("display-name", "display_name", f.displayName)
	setNullable("description", "description", f.description)
	setNullable("info-link", "info_link", f.infoLink)
	setNullable("contact-info", "contact_info", f.contactInfo)
	setNullable("contact-email", "contact_email", f.contactEmail)
	setNullable("organization", "organization", f.organization)
	setNullable("department", "department", f.department)
	setString("keywords", "keywords", f.keywords)
	setNullable("default-directory", "default_directory", f.defaultDirectory)

	if changed("force-encryption") {
		doc["force_encryption"] = f.forceEncryption
	}
	if changed("no-force-encryption") {
		doc["force_encryption"] = !f.noForceEncryption
	}

	if changed("verify") {
		switch strings.ToLower(f.verify) {
		case "force":
			doc["force_verify"], doc["disable_verify"] = true, false
		case "disable":
			doc["force_verify"], doc["disable_verify"] = false, true
		case "default":
			doc["force_verify"], doc["disable_verify"] = false, false
		default:
			return nil, fmt.Errorf("invalid value for --verify: %q is not one of force, disable, default", f.verify)
		}
	}

	if changed("subscription-admin-verified") {
		verified, err := parseBool(f.subscriptionAdminVerified)
		if err != nil {
			return nil, fmt.Errorf("invalid value for --subscription-admin-verified: %w", err)
		}
		doc["subscription_admin_verified"] = verified
	}

	if mapped {
		if changed("public") {
			doc["public"] = f.public
		}
		if changed("private") {
			doc["public"] = !f.private
		}
		setNullable("user-message", "user_message", f.userMessage)
		if changed("user-message-link") && f.userMessageLink != "" && !isHTTPURL(f.userMessageLink) {
			return nil, fmt.Errorf("'%s' is not a well-formed http or https URL", f.userMessageLink)
		}
		setNullable("user-message-link", "user_message_link", f.userMessageLink)
		setString("subscription-id", "subscription_id", f.subscriptionID)
		return doc, nil
	}

	if changed("activity-notifications") {
		policy, err := parseActivityNotifications(f.activityNotifications)
		if err != nil {
			return nil, err
		}
		// A nil policy encodes as JSON null, which removes the policy.
		doc["guest_collection_activity_notification_policy"] = policy
	}
	return doc, nil
}

// Values accepted by --activity-notifications.
var (
	activityStatuses     = []string{"failed", "succeeded"}
	activityTransferUses = []string{"destination", "source"}
)

// parseActivityNotifications converts a --activity-notifications value into a
// Transfer guest_collection_activity_notification_policy. An empty value
// returns nil (the policy is removed). Statuses are uppercase, as the Transfer
// API requires; when only statuses or only transfer uses are given, the other
// list is filled with every value.
func parseActivityNotifications(value string) (map[string][]string, error) {
	if value == "" {
		return nil, nil
	}
	var statuses, uses []string
	if strings.EqualFold(value, "all") {
		statuses, uses = activityStatuses, activityTransferUses
	} else {
		var invalid []string
		seen := map[string]bool{}
		for _, part := range strings.Split(value, ",") {
			v := strings.ToLower(strings.TrimSpace(part))
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			switch {
			case v == "all":
				return nil, fmt.Errorf(`--activity-notifications cannot accept "all" with other values`)
			case slices.Contains(activityStatuses, v):
				statuses = append(statuses, v)
			case slices.Contains(activityTransferUses, v):
				uses = append(uses, v)
			default:
				invalid = append(invalid, v)
			}
		}
		if len(invalid) > 0 {
			sort.Strings(invalid)
			return nil, fmt.Errorf("--activity-notifications received these invalid values: %s", strings.Join(invalid, ", "))
		}
		if len(statuses) == 0 {
			statuses = activityStatuses
		}
		if len(uses) == 0 {
			uses = activityTransferUses
		}
	}

	upper := make([]string, len(statuses))
	for i, s := range statuses {
		upper[i] = strings.ToUpper(s)
	}
	sort.Strings(upper)
	sortedUses := slices.Clone(uses)
	sort.Strings(sortedUses)
	return map[string][]string{"status": upper, "transfer_use": sortedUses}, nil
}

// parseBool parses a boolean the way the Python CLI (click) does:
// 1/true/t/yes/y/on and 0/false/f/no/n/off, case-insensitive.
func parseBool(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("%q is not a valid boolean", value)
}

// isHTTPURL reports whether value parses as an http or https URL.
func isHTTPURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

// renderMessage prints a Transfer response: its "message" field in text mode
// (the Python CLI's RAW display of response_key="message"), or the whole
// document with -F json.
func renderMessage(w io.Writer, resp transfer.GenericResponse) error {
	formatter := output.NewFormatter(viper.GetString("format"), w)
	if formatter.Format == output.FormatJSON {
		return formatter.FormatOutput(resp, nil)
	}
	if msg, ok := resp["message"].(string); ok {
		fmt.Fprintln(w, msg)
	}
	return nil
}
