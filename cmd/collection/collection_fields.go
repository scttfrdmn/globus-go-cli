// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"encoding/json"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
)

// collectionRecord builds the Python CLI's standard_collection_fields record
// (filtered to the fields present), plus its PRIVATE_FIELDS when
// includePrivate is set.
//
// Identities are printed as IDs (the Python CLI resolves them to usernames).
// The SDK's gcs.Collection has no disable_anonymous_writes, require_mfa,
// user_message, user_message_link, sharing_users_allow or sharing_users_deny
// fields, so those rows are not shown.
func collectionRecord(c *gcs.Collection, includePrivate bool) record {
	var r record
	r.addIf("Display Name", c.DisplayName)
	r.addIf("Owner", c.IdentityID)
	r.addIf("ID", c.ID)
	r.addIf("Collection Type", c.CollectionType)
	r.addIf("Mapped Collection ID", c.MappedCollectionID)
	r.addIf("User Credential ID", c.UserCredentialID)
	r.addIf("Storage Gateway ID", c.StorageGatewayID)
	r.addIf("Connector", connectorName(c.ConnectorID))
	if c.CollectionType == "mapped" {
		r.addIf("Allow Guest Collections", pyBoolIf(c.AllowGuests))
	}
	r.addIf("High Assurance", pyBoolIf(c.HighAssurance))
	r.addIf("Authentication Timeout (Minutes)", itoaNonZero(c.AuthenticationTimeoutMins))
	r.addIf("Manager URL", c.ManagerURL)
	r.addIf("HTTPS URL", c.HTTPSURL)
	r.addIf("TLSFTP URL", c.TLSFTPURL)
	r.addIf("Force Encryption", pyBoolIf(c.ForceEncryption))
	r.addIf("Public", pyBoolIf(c.PubliclyVisible))
	r.addIf("Organization", c.Organization)
	r.addIf("Department", c.Department)
	if len(c.Keywords) > 0 {
		r.add("Keywords", strings.Join(c.Keywords, ","))
	}
	r.addIf("Description", c.Description)
	r.addIf("Contact E-mail", c.ContactEmail)
	r.addIf("Contact Info", c.ContactInfo)
	r.addIf("Collection Info Link", c.InfoLink)

	if includePrivate {
		r.addIf("Root Path", c.RootPath)
		r.addIf("Default Directory", c.DefaultDirectory)
		if len(c.SharingRestrictPaths) > 0 {
			r.add("Sharing Path Restrictions", sortedJSON(c.SharingRestrictPaths))
		}
		var pol struct {
			SharingGroupsAllow []string `json:"sharing_groups_allow"`
			SharingGroupsDeny  []string `json:"sharing_groups_deny"`
		}
		if len(c.Policies) > 0 && json.Unmarshal(c.Policies, &pol) == nil {
			if pol.SharingGroupsAllow != nil {
				r.add("Sharing Allowed POSIX Groups", strings.Join(pol.SharingGroupsAllow, ","))
			}
			if pol.SharingGroupsDeny != nil {
				r.add("Sharing Denied POSIX Groups", strings.Join(pol.SharingGroupsDeny, ","))
			}
		}
	}
	return r
}
