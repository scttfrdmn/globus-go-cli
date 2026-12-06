// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// collectionFlags holds the collection document options shared by
// "collection create mapped|guest" and "collection update", mirroring the
// Python CLI's endpointish_params plus the collection-specific options.
type collectionFlags struct {
	displayName      string
	description      string
	infoLink         string
	contactInfo      string
	contactEmail     string
	organization     string
	department       string
	keywords         []string
	defaultDirectory string
	userMessage      string
	userMessageLink  string
	verify           string
	identityID       string

	// Mapped-only options.
	sharingRestrictPaths string
	domainName           string
	sharingUsersAllow    []string
	sharingUsersDeny     []string

	// Guest-only option.
	activityNotifications string

	// Paired --x/--no-x flags are read back with pairedBool; these are only
	// bind targets.
	public, private                     bool
	forceEncryption, noForceEncryption  bool
	enableHTTPS, disableHTTPS           bool
	allowGuest, noAllowGuest            bool
	disableAnonWrites, enableAnonWrites bool
}

// registerCommonFlags adds the options every collection create/update accepts
// (endpointish_params in the Python CLI). displayNameOption adds
// --display-name (update; create takes DISPLAY_NAME as an argument).
func (f *collectionFlags) registerCommonFlags(cmd *cobra.Command, displayNameOption bool) {
	fl := cmd.Flags()
	if displayNameOption {
		fl.StringVar(&f.displayName, "display-name", "", "Name for the collection")
	}
	fl.StringVar(&f.description, "description", "", "Description for the collection")
	fl.StringVar(&f.infoLink, "info-link", "", "Link for info about the collection")
	fl.StringVar(&f.contactInfo, "contact-info", "", "Contact info for the collection")
	fl.StringVar(&f.contactEmail, "contact-email", "", "Contact email for the collection")
	fl.StringVar(&f.organization, "organization", "", "Organization for the collection")
	fl.StringVar(&f.department, "department", "", "Department which operates the collection")
	fl.StringSliceVar(&f.keywords, "keywords", nil, "Comma separated list of keywords to help searches for the collection")
	fl.StringVar(&f.defaultDirectory, "default-directory", "", "Default directory when browsing or executing tasks on the collection")
	fl.BoolVar(&f.forceEncryption, "force-encryption", false, "Force the collection to encrypt transfers")
	fl.BoolVar(&f.noForceEncryption, "no-force-encryption", false, "Do not force the collection to encrypt transfers")
	fl.StringVar(&f.userMessage, "user-message", "", "A message for clients to display to users when interacting with this collection")
	fl.StringVar(&f.userMessageLink, "user-message-link", "", "Link to additional messaging for clients to display to users when interacting with this collection. Should be an HTTP or HTTPS URL")
	fl.BoolVar(&f.public, "public", false, "Set the collection to be public")
	fl.BoolVar(&f.private, "private", false, "Set the collection to be private")
	fl.StringVar(&f.verify, "verify", "", "Set the policy for this collection for file integrity verification after transfer: force, disable, or default. When set on mapped collections, this policy is inherited by any guest collections")
}

// registerIdentityFlag adds --identity-id (create commands).
func (f *collectionFlags) registerIdentityFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.identityID, "identity-id", "", "User who should own the collection (defaults to the current user)")
}

// registerHTTPSFlags adds --enable-https/--disable-https.
func (f *collectionFlags) registerHTTPSFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.enableHTTPS, "enable-https", false, "Explicitly enable HTTPS support (requires a managed endpoint with API v1.1.0)")
	cmd.Flags().BoolVar(&f.disableHTTPS, "disable-https", false, "Explicitly disable HTTPS support (requires a managed endpoint with API v1.1.0)")
}

// registerMappedFlags adds the mapped-collection-only options shared by
// "collection create mapped" and "collection update".
func (f *collectionFlags) registerMappedFlags(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&f.sharingRestrictPaths, "sharing-restrict-paths", "", "Path restrictions for sharing data on guest collections based on this collection [JSON_FILE|JSON|file:JSON_FILE]; \"null\" clears them (mapped collections only)")
	fl.BoolVar(&f.allowGuest, "allow-guest-collections", false, "Allow Guest Collections to be created on this Collection (mapped collections only)")
	fl.BoolVar(&f.noAllowGuest, "no-allow-guest-collections", false, "Do not allow Guest Collections to be created on this Collection (mapped collections only)")
	fl.BoolVar(&f.disableAnonWrites, "disable-anonymous-writes", false, "Disallow anonymous write ACLs on Guest Collections attached to this Mapped Collection (requires an endpoint with API v1.8.0)")
	fl.BoolVar(&f.enableAnonWrites, "enable-anonymous-writes", false, "Allow anonymous write ACLs on Guest Collections attached to this Mapped Collection (the default)")
	fl.StringVar(&f.domainName, "domain-name", "", "DNS host name for the collection (mapped collections only); a host name or a subdomain of the endpoint's domain")
	fl.StringArrayVar(&f.sharingUsersAllow, "sharing-user-allow", nil, "Connector-specific username allowed to create guest collections. Give this option multiple times to allow multiple users")
	fl.StringArrayVar(&f.sharingUsersDeny, "sharing-user-deny", nil, "Connector-specific username denied permission to create guest collections. Give this option multiple times to deny multiple users")
}

// registerActivityNotificationsFlag adds --activity-notifications (guest
// collections).
func (f *collectionFlags) registerActivityNotificationsFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.activityNotifications, "activity-notifications", "", "Comma-separated list of conditions {all,succeeded,failed,source,destination}. Activity-monitoring roles on a guest collection will receive email notifications when a matching transfer task completes. Use \"\" to remove the activity notification policy")
}

// pairedBool resolves a --x/--no-x flag pair: nil when neither was given.
func pairedBool(cmd *cobra.Command, on, off string) (*bool, error) {
	onSet, offSet := cmd.Flags().Changed(on), cmd.Flags().Changed(off)
	if onSet && offSet {
		return nil, fmt.Errorf("--%s and --%s are mutually exclusive", on, off)
	}
	switch {
	case onSet:
		v, _ := cmd.Flags().GetBool(on)
		return &v, nil
	case offSet:
		v, _ := cmd.Flags().GetBool(off)
		v = !v
		return &v, nil
	}
	return nil, nil
}

// changed reports whether the named flag exists on cmd and was given.
func changed(cmd *cobra.Command, name string) bool {
	fl := cmd.Flags().Lookup(name)
	return fl != nil && fl.Changed
}

// strPtr returns a pointer to s.
func strPtr(s string) *string { return &s }

// boolPtr returns a pointer to b.
func boolPtr(b bool) *bool { return &b }

// applyCollectionFlags sets the CollectionDocument fields for the options the
// user gave. publicDefault is the value --public/--private defaults to (true
// on create, nil — omitted — on update).
func applyCollectionFlags(cmd *cobra.Command, f *collectionFlags, doc *gcs.CollectionDocument, publicDefault *bool) error {
	// Plain string options: "" is sent as given (the typed fields would omit
	// it).
	for _, opt := range []struct {
		name, key, val string
		dst            *string
	}{
		{"display-name", "display_name", f.displayName, &doc.DisplayName},
		{"domain-name", "domain_name", f.domainName, &doc.DomainName},
	} {
		switch {
		case !changed(cmd, opt.name):
		case opt.val == "":
			setAdditional(&doc.AdditionalFields, opt.key, "")
		default:
			*opt.dst = opt.val
		}
	}
	// StringOrNull options: "" sends an explicit null, clearing the field.
	for _, opt := range []struct {
		name, key, val string
		set            func(string)
	}{
		{"description", "description", f.description, func(v string) { doc.Description = &v }},
		{"info-link", "info_link", f.infoLink, func(v string) { doc.InfoLink = &v }},
		{"contact-info", "contact_info", f.contactInfo, func(v string) { doc.ContactInfo = &v }},
		{"contact-email", "contact_email", f.contactEmail, func(v string) { doc.ContactEmail = &v }},
		{"organization", "organization", f.organization, func(v string) { doc.Organization = v }},
		{"department", "department", f.department, func(v string) { doc.Department = &v }},
		{"default-directory", "default_directory", f.defaultDirectory, func(v string) { doc.DefaultDirectory = v }},
		{"user-message", "user_message", f.userMessage, func(v string) { doc.UserMessage = &v }},
		{"user-message-link", "user_message_link", f.userMessageLink, func(v string) { doc.UserMessageLink = &v }},
	} {
		switch {
		case !changed(cmd, opt.name):
		case opt.val == "":
			setAdditional(&doc.AdditionalFields, opt.key, nil)
		default:
			opt.set(opt.val)
		}
	}
	if changed(cmd, "user-message-link") && f.userMessageLink != "" {
		if u, err := url.Parse(f.userMessageLink); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("'%s' is not a well-formed http or https URL", f.userMessageLink)
		}
	}
	if changed(cmd, "keywords") {
		if len(f.keywords) == 0 {
			// --keywords "" clears the keywords.
			setAdditional(&doc.AdditionalFields, "keywords", []string{})
		} else {
			doc.Keywords = f.keywords
		}
	}

	var err error
	if doc.Public, err = pairedBool(cmd, "public", "private"); err != nil {
		return err
	}
	if doc.Public == nil {
		doc.Public = publicDefault
	}
	if doc.ForceEncryption, err = pairedBool(cmd, "force-encryption", "no-force-encryption"); err != nil {
		return err
	}
	if changed(cmd, "enable-https") || changed(cmd, "disable-https") {
		if doc.EnableHTTPS, err = pairedBool(cmd, "enable-https", "disable-https"); err != nil {
			return err
		}
	}
	if changed(cmd, "allow-guest-collections") || changed(cmd, "no-allow-guest-collections") {
		if doc.AllowGuestCollections, err = pairedBool(cmd, "allow-guest-collections", "no-allow-guest-collections"); err != nil {
			return err
		}
	}
	if changed(cmd, "disable-anonymous-writes") || changed(cmd, "enable-anonymous-writes") {
		if doc.DisableAnonymousWrites, err = pairedBool(cmd, "disable-anonymous-writes", "enable-anonymous-writes"); err != nil {
			return err
		}
	}

	if changed(cmd, "verify") {
		switch strings.ToLower(f.verify) {
		case "force", "disable", "default":
			v := strings.ToLower(f.verify)
			doc.ForceVerify = boolPtr(v == "force")
			doc.DisableVerify = boolPtr(v == "disable")
		default:
			return fmt.Errorf("invalid value for '--verify': '%s' is not one of 'force', 'disable', 'default'", f.verify)
		}
	}

	for _, opt := range []struct {
		name, key string
		vals      []string
		dst       *[]string
	}{
		{"sharing-user-allow", "sharing_users_allow", f.sharingUsersAllow, &doc.SharingUsersAllow},
		{"sharing-user-deny", "sharing_users_deny", f.sharingUsersDeny, &doc.SharingUsersDeny},
	} {
		if !changed(cmd, opt.name) {
			continue
		}
		if vals := emptyableList(opt.vals); len(vals) > 0 {
			*opt.dst = vals
		} else {
			setAdditional(&doc.AdditionalFields, opt.key, []string{})
		}
	}
	if changed(cmd, "sharing-restrict-paths") {
		raw, err := readJSONObjectOrNull(f.sharingRestrictPaths, "--sharing-restrict-paths")
		if err != nil {
			return err
		}
		doc.SharingRestrictPaths = raw
	}
	if changed(cmd, "activity-notifications") {
		raw, err := activityNotificationPolicy(f.activityNotifications)
		if err != nil {
			return err
		}
		doc.ActivityNotificationPolicy = raw
	}
	return nil
}

// emptyableList mirrors the Python CLI's emptyable_opt_list_callback: a single
// "" means "clear the list" (sent as []).
func emptyableList(vals []string) []string {
	if len(vals) == 1 && vals[0] == "" {
		return []string{}
	}
	return vals
}

// readJSONArg resolves a [JSON_FILE|JSON|file:JSON_FILE] value (the Python
// CLI's JSONStringOrFile): a "file:" prefix, an existing path or "-" (stdin)
// is read from disk; anything else is parsed as inline JSON.
func readJSONArg(value, name string) (json.RawMessage, error) {
	var data []byte
	var err error
	path := ""
	switch {
	case strings.HasPrefix(value, "file:"):
		path = strings.TrimPrefix(value, "file:")
	case value == "-":
		path = "-"
	default:
		if _, statErr := os.Stat(value); statErr == nil {
			path = value
		}
	}
	switch {
	case path == "-":
		if data, err = io.ReadAll(os.Stdin); err != nil {
			return nil, fmt.Errorf("could not read stdin: %w", err)
		}
		if !json.Valid(data) {
			return nil, fmt.Errorf("stdin did not contain valid JSON")
		}
	case path != "":
		if data, err = os.ReadFile(path); err != nil {
			return nil, fmt.Errorf("FileNotFound: %s does not exist", path)
		}
		if !json.Valid(data) {
			return nil, fmt.Errorf("%s did not contain valid JSON", path)
		}
	default:
		data = []byte(value)
		if !json.Valid(data) {
			if strings.HasPrefix(value, "{") {
				return nil, fmt.Errorf("%s: parameter value did not contain valid JSON", name)
			}
			return nil, fmt.Errorf("%s: FileNotFound: %s does not exist", name, value)
		}
	}
	return json.RawMessage(data), nil
}

// readJSONObjectOrNull reads a JSONStringOrFile(null="null") value that must
// be a JSON object; "null" yields an explicit JSON null.
func readJSONObjectOrNull(value, name string) (json.RawMessage, error) {
	if value == "null" {
		return json.RawMessage("null"), nil
	}
	raw, err := readJSONArg(value, name)
	if err != nil {
		return nil, err
	}
	var obj map[string]interface{}
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, fmt.Errorf("%s must be a JSON object", name)
	}
	return raw, nil
}

// activityNotificationPolicy converts --activity-notifications into a GCS
// activity_notification_policy, as the Python CLI's
// GCSManagerGuestActivityNotificationParamType does.
func activityNotificationPolicy(value string) (json.RawMessage, error) {
	statuses := []string{"failed", "succeeded"}
	uses := []string{"destination", "source"}
	policy := struct {
		Status      []string `json:"status"`
		TransferUse []string `json:"transfer_use"`
	}{Status: []string{}, TransferUse: []string{}}

	switch {
	case value == "":
		// Disable all notifications.
	case strings.EqualFold(value, "all"):
		policy.Status, policy.TransferUse = statuses, uses
	default:
		seen := map[string]bool{}
		var invalid []string
		for _, part := range strings.Split(value, ",") {
			v := strings.ToLower(strings.TrimSpace(part))
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			switch v {
			case "all":
				return nil, fmt.Errorf("--activity-notifications cannot accept \"all\" with other values")
			case "succeeded", "failed":
				policy.Status = append(policy.Status, v)
			case "source", "destination":
				policy.TransferUse = append(policy.TransferUse, v)
			default:
				invalid = append(invalid, v)
			}
		}
		if len(invalid) > 0 {
			sort.Strings(invalid)
			return nil, fmt.Errorf("--activity-notifications received these invalid values: %v", invalid)
		}
		sort.Strings(policy.Status)
		sort.Strings(policy.TransferUse)
		// Statuses given but no uses means all uses, and vice versa.
		if len(policy.Status) == 0 {
			policy.Status = statuses
		}
		if len(policy.TransferUse) == 0 {
			policy.TransferUse = uses
		}
	}
	raw, err := json.Marshal(policy)
	return raw, err
}

// collectionVersionImplications are the minimum collection document versions
// implied by individual fields, from globus-sdk-python's CollectionDocument.
var collectionVersionImplications = map[string][3]int{
	"associated_flow_policy":               {1, 15, 0},
	"activity_notification_policy":         {1, 14, 0},
	"auto_delete_timeout":                  {1, 13, 0},
	"skip_auto_delete":                     {1, 13, 0},
	"restrict_transfers_to_high_assurance": {1, 12, 0},
	"acl_expiration_mins":                  {1, 10, 0},
	"delete_protected":                     {1, 8, 0},
	"guest_auth_policy_id":                 {1, 6, 0},
	"disable_anonymous_writes":             {1, 5, 0},
	"force_verify":                         {1, 4, 0},
	"sharing_users_allow":                  {1, 2, 0},
	"sharing_users_deny":                   {1, 2, 0},
	"enable_https":                         {1, 1, 0},
	"user_message":                         {1, 1, 0},
	"user_message_link":                    {1, 1, 0},
}

// setCollectionDatatype sets DATA_TYPE to the lowest collection document
// version supporting the fields present, as globus-sdk-python does; without
// it GCS would assume collection#1.0.0 and reject newer fields.
func setCollectionDatatype(doc *gcs.CollectionDocument) error {
	doc.DataType = ""
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	var present map[string]json.RawMessage
	if err := json.Unmarshal(raw, &present); err != nil {
		return err
	}
	best := [3]int{1, 0, 0}
	for field, v := range collectionVersionImplications {
		if _, ok := present[field]; ok && versionLess(best, v) {
			best = v
		}
	}
	if doc.UserMessage != nil && len(*doc.UserMessage) > 64 && versionLess(best, [3]int{1, 7, 0}) {
		best = [3]int{1, 7, 0}
	}
	doc.DataType = fmt.Sprintf("collection#%d.%d.%d", best[0], best[1], best[2])
	return nil
}

// versionLess reports whether a < b.
func versionLess(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
