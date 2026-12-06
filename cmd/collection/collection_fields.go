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
// includePrivate is set. The owner is rendered by names (as a username in
// text output), and lists are comma-joined.
func collectionRecord(c *gcs.Collection, includePrivate bool, names *identityNames) record {
	var r record
	r.addIf("Display Name", c.DisplayName)
	r.addIf("Owner", names.username(c.IdentityID))
	r.addIf("ID", c.ID)
	r.addIf("Collection Type", c.CollectionType)
	r.addIf("Mapped Collection ID", c.MappedCollectionID)
	r.addIf("User Credential ID", c.UserCredentialID)
	r.addIf("Storage Gateway ID", c.StorageGatewayID)
	r.addIf("Connector", connectorName(c.ConnectorID))
	r.addIf("Allow Guest Collections", pyBoolIf(c.AllowGuests))
	r.addIf("Disable Anonymous Writes", pyBoolIf(c.DisableAnonymousWrites))
	r.addIf("High Assurance", pyBoolIf(c.HighAssurance))
	r.addIf("Authentication Timeout (Minutes)", itoaNonZero(c.AuthenticationTimeoutMins))
	r.addIf("Multi-factor Authentication", pyBoolIf(c.RequireMFA))
	r.addIf("Manager URL", c.ManagerURL)
	r.addIf("HTTPS URL", c.HTTPSURL)
	r.addIf("TLSFTP URL", c.TLSFTPURL)
	r.addIf("Force Encryption", pyBoolIf(c.ForceEncryption))
	r.addIf("Public", pyBoolIf(c.PubliclyVisible))
	r.addIf("Organization", c.Organization)
	r.addIf("Department", c.Department)
	if c.Keywords != nil {
		r.add("Keywords", strings.Join(c.Keywords, ","))
	}
	r.addIf("Description", c.Description)
	r.addIf("Contact E-mail", c.ContactEmail)
	r.addIf("Contact Info", c.ContactInfo)
	r.addIf("Collection Info Link", c.InfoLink)
	r.addIf("User Message", c.UserMessage)
	r.addIf("User Message Link", c.UserMessageLink)

	if includePrivate {
		r.addIf("Root Path", c.RootPath)
		r.addIf("Default Directory", c.DefaultDirectory)
		if jsonPresent(c.SharingRestrictPaths) {
			r.add("Sharing Path Restrictions", sortedJSON(c.SharingRestrictPaths))
		}
		if c.SharingUsersAllow != nil {
			r.add("Sharing Allowed Users", strings.Join(c.SharingUsersAllow, ","))
		}
		if c.SharingUsersDeny != nil {
			r.add("Sharing Denied Users", strings.Join(c.SharingUsersDeny, ","))
		}
		var pol struct {
			SharingGroupsAllow []string `json:"sharing_groups_allow"`
			SharingGroupsDeny  []string `json:"sharing_groups_deny"`
		}
		if jsonPresent(c.Policies) && json.Unmarshal(c.Policies, &pol) == nil {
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
