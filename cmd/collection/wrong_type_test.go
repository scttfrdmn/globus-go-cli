// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package collection

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// IDs of the non-GCSv5 entities in the wrong-type tests.
const (
	gcpMappedID = "0b9f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	gcpGuestID  = "1c0a3d4e-5f6a-4b7c-9d8e-0f1a2b3c4d5e"
	gcsv4HostID = "2d1b4e5f-6a7b-4c8d-8e9f-1a2b3c4d5e6f"
)

// wrongTypeServices is newMockServices with a GCP mapped and guest
// collection and a GCSv4 host endpoint added.
func wrongTypeServices(t *testing.T) *mockServices {
	t.Helper()
	m := newMockServices(t)
	for id, entityType := range map[string]string{
		gcpMappedID: "GCP_mapped_collection",
		gcpGuestID:  "GCP_guest_collection",
		gcsv4HostID: "GCSv4_host",
	} {
		m.transferDocs[id] = fmt.Sprintf(`{"DATA_TYPE": "endpoint", "id": %q, "entity_type": %q,
		  "gcs_manager_url": null, "non_functional": false, "high_assurance": false, "public": false}`, id, entityType)
	}
	return m
}

// globusRoot returns cmd mounted under a "globus" root, so command paths
// are the CLI's.
func globusRoot(cmd *cobra.Command) *cobra.Command {
	root := &cobra.Command{Use: "globus"}
	root.AddCommand(cmd)
	return root
}

// wrongTypeText is the hook's stderr for a WrongEntityTypeError.
func wrongTypeText(id, expected, actual, use string) string {
	text := fmt.Sprintf("Expected %s to be %s.\nInstead, found it was of type '%s'.\n\n\n", id, expected, actual)
	if use == "" {
		return text + "This operation is not supported on objects of this type.\n"
	}
	return text + "Please run the following command instead:\n\n    " + use + " " + id + "\n\n"
}

func TestWrongEntityTypeMatchesPython(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cmd    func() *cobra.Command
		args   []string
		stderr string
	}{
		{"collection show of a GCP collection", CollectionCmd, []string{"collection", "show", gcpMappedID},
			wrongTypeText(gcpMappedID, "a collection ID", "Globus Connect Personal Mapped Collection", "globus endpoint show")},
		{"collection show of a GCSv5 endpoint", CollectionCmd, []string{"collection", "show", testEndpointID},
			wrongTypeText(testEndpointID, "a collection ID", "Globus Connect Server v5 Endpoint", "globus endpoint show")},
		{"gcs collection show", GCSCmd, []string{"gcs", "collection", "show", gcsv4HostID},
			wrongTypeText(gcsv4HostID, "a collection ID", "Globus Connect Server v4 Host Endpoint", "globus endpoint show")},
		{"collection update of a GCP mapped collection", CollectionCmd, []string{"collection", "update", gcpMappedID, "--display-name", "x"},
			wrongTypeText(gcpMappedID, "a collection ID", "Globus Connect Personal Mapped Collection", "globus gcp update mapped")},
		{"gcs collection update of a GCP guest collection", GCSCmd, []string{"gcs", "collection", "update", gcpGuestID, "--display-name", "x"},
			wrongTypeText(gcpGuestID, "a collection ID", "Globus Connect Personal Guest Collection", "globus gcp update guest")},
		{"collection update of a GCSv4 endpoint", CollectionCmd, []string{"collection", "update", gcsv4HostID, "--display-name", "x"},
			wrongTypeText(gcsv4HostID, "a collection ID", "Globus Connect Server v4 Host Endpoint", "globus endpoint update")},
		{"collection update of a GCSv5 endpoint", CollectionCmd, []string{"collection", "update", testEndpointID, "--display-name", "x"},
			wrongTypeText(testEndpointID, "a collection ID", "Globus Connect Server v5 Endpoint", "")},
		{"collection delete of a GCP collection", CollectionCmd, []string{"collection", "delete", gcpGuestID},
			wrongTypeText(gcpGuestID, "a collection ID", "Globus Connect Personal Guest Collection", "globus endpoint delete")},
		{"collection delete of a GCSv5 endpoint", CollectionCmd, []string{"collection", "delete", testEndpointID},
			wrongTypeText(testEndpointID, "a collection ID", "Globus Connect Server v5 Endpoint", "")},
		{"collection list of a collection", CollectionCmd, []string{"collection", "list", testMappedID},
			wrongTypeText(testMappedID, "a Globus Connect Server v5 Endpoint", "Globus Connect Server v5 Mapped Collection", "")},
		{"gcs endpoint show of a collection", GCSCmd, []string{"gcs", "endpoint", "show", testMappedID},
			wrongTypeText(testMappedID, "a Globus Connect Server v5 Endpoint", "Globus Connect Server v5 Mapped Collection", "")},
		// Python checks for a collection, then for a mapped one.
		{"create guest on an endpoint", CollectionCmd, []string{"collection", "create", "guest", testEndpointID, "/", "Guest"},
			wrongTypeText(testEndpointID, "a collection ID", "Globus Connect Server v5 Endpoint", "")},
		{"create guest on a guest collection", CollectionCmd, []string{"collection", "create", "guest", testGuestID, "/", "Guest"},
			wrongTypeText(testGuestID, "a Globus Connect Server v5 Mapped Collection", "Globus Connect Server v5 Guest Collection", "")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := wrongTypeServices(t)
			for _, format := range []string{"text", "json"} {
				out, errOut, err := runCapture(t, globusRoot(tc.cmd()), format, tc.args...)
				requireStatus(t, err, 3)
				if errOut != tc.stderr {
					t.Errorf("%s stderr:\n got  %q\n want %q", format, errOut, tc.stderr)
				}
				if out != "" {
					t.Errorf("%s: unexpected stdout %q", format, out)
				}
				var wrong *errhooks.WrongEntityTypeError
				if !errors.As(err, &wrong) {
					t.Errorf("%s: got %#v", format, err)
				}
			}
			if len(m.gcsReqs) != 0 || len(m.managerCalls) != 0 {
				t.Error("no GCS client should be built for the wrong entity type")
			}
		})
	}
}

func TestWrongTypeErrorNamesTheCanonicalID(t *testing.T) {
	err := wrongTypeError("{"+strings.ToUpper(strings.ReplaceAll(testMappedID, "-", ""))+"}", "a collection ID", kindGCPMapped)
	var wrong *errhooks.WrongEntityTypeError
	if !errors.As(err, &wrong) || wrong.EndpointID != testMappedID ||
		wrong.ExpectedMessage != "Expected "+testMappedID+" to be a collection ID." {
		t.Errorf("got %#v", err)
	}
}

func TestShouldUseCommandPrecedence(t *testing.T) {
	// The GCP-specific update commands come before "globus endpoint update".
	for _, tc := range []struct {
		path string
		kind entityKind
		want string
	}{
		{"globus collection update", kindGCPMapped, "globus gcp update mapped"},
		{"globus collection update", kindGCSv4Share, "globus endpoint update"},
		{"globus gcs collection delete", kindGCSv4Share, "globus endpoint delete"},
		{"globus collection show", kindUnrecognized, "globus endpoint show"},
		{"globus collection show", kindGCSv5Guest, ""},
		{"globus collection role list", kindGCPMapped, ""},
		{"collection show", kindGCPMapped, ""},
	} {
		if got := shouldUseCommand(tc.path, tc.kind); got != tc.want {
			t.Errorf("shouldUseCommand(%q, %v) = %q, want %q", tc.path, tc.kind, got, tc.want)
		}
	}
}
