// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package consents

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

const (
	// sdkConsentsIdentity and sdkConsentsDoc are globus-sdk 4.10.0's
	// auth.get_consents fixture: a Transfer consent and a data_access
	// consent that depends on it.
	sdkConsentsIdentity = "8ca28797-3541-4a5d-a264-05b00f91e608"
	sdkConsentsDoc      = `{"consents": [
	  {"created": "2022-09-21T17:10:14.270581+00:00", "id": 142632, "status": "approved",
	   "updated": "2022-09-21T17:10:14.270581+00:00", "allows_refresh": true, "dependency_path": [142632],
	   "scope_name": "urn:globus:auth:scope:transfer.api.globus.org:all", "atomically_revocable": false,
	   "effective_identity": "8ca28797-3541-4a5d-a264-05b00f91e608", "auto_approved": false,
	   "last_used": "2024-03-18T17:34:04.719126+00:00", "scope": "89ecabba-4acf-4e2e-a98d-ce592ccc2818",
	   "client": "065db752-2f43-4fe1-a633-2ee68c9da889"},
	  {"created": "2024-03-18T17:32:51.496893+00:00", "id": 433892, "status": "approved",
	   "updated": "2024-03-18T17:32:51.496893+00:00", "allows_refresh": true, "dependency_path": [142632, 433892],
	   "scope_name": "https://auth.globus.org/scopes/542a86fc-1766-450d-841f-065488a2ec01/data_access",
	   "atomically_revocable": true, "effective_identity": "8ca28797-3541-4a5d-a264-05b00f91e608",
	   "auto_approved": false, "last_used": "2024-03-18T17:33:05.178254+00:00",
	   "scope": "fe334c19-4fe6-4d03-ac73-8992beb231b6", "client": "2fbdda78-a599-4cb5-ac3d-1fbcfbc6a754"}]}`

	transferAll = "urn:globus:auth:scope:transfer.api.globus.org:all"
	dataAccess  = "https://auth.globus.org/scopes/542a86fc-1766-450d-841f-065488a2ec01/data_access"
)

// sdkConsents decodes sdkConsentsDoc as the SDK's GetConsents does.
func sdkConsents(t *testing.T) []auth.Consent {
	t.Helper()
	var doc struct {
		Consents []auth.Consent `json:"consents"`
	}
	if err := json.Unmarshal([]byte(sdkConsentsDoc), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Consents
}

func TestForestMeetsScopeRequirements(t *testing.T) {
	forest, err := NewForest(sdkConsents(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scopes []string
		want   bool
	}{
		{nil, true},
		{[]string{transferAll}, true},
		{[]string{transferAll + "[" + dataAccess + "]"}, true},
		// Optionality does not matter.
		{[]string{transferAll + "[*" + dataAccess + "]"}, true},
		// Several scopes in one string, or in several, must all be met.
		{[]string{transferAll + " " + transferAll + "[" + dataAccess + "]"}, true},
		{[]string{transferAll, "urn:globus:auth:scope:groups.api.globus.org:all"}, false},
		// The data_access consent is not a root.
		{[]string{dataAccess}, false},
		{[]string{transferAll + "[https://auth.globus.org/scopes/other/data_access]"}, false},
		{[]string{transferAll + "[" + dataAccess + "[more]]"}, false},
		{[]string{"https://auth.globus.org/scopes/actions.globus.org/transfer/transfer[" + transferAll + "]"}, false},
	} {
		got, err := forest.MeetsScopeRequirements(tc.scopes)
		if err != nil {
			t.Errorf("%q: %v", tc.scopes, err)
		} else if got != tc.want {
			t.Errorf("%q: got %v, want %v", tc.scopes, got, tc.want)
		}
	}
}

// TestForestDeepTree checks a requirement a few levels deep, as in the
// Python CLI's timer resume tests: a consent at each level, each depending
// on the one above it, with a sibling at the second level that does not
// help.
func TestForestDeepTree(t *testing.T) {
	consents := []auth.Consent{
		{ID: 100, ScopeName: "timers", DependencyPath: []int{100}},
		{ID: 101, ScopeName: "transfer-ap", DependencyPath: []int{100, 101}},
		{ID: 104, ScopeName: "transfer-ap", DependencyPath: []int{100, 104}},
		{ID: 102, ScopeName: transferAll, DependencyPath: []int{100, 101, 102}},
		{ID: 103, ScopeName: dataAccess, DependencyPath: []int{100, 101, 102, 103}},
	}
	forest, err := NewForest(consents)
	if err != nil {
		t.Fatal(err)
	}
	scope := "timers[transfer-ap[" + transferAll + "[*" + dataAccess + "]]]"
	if met, err := forest.MeetsScopeRequirements([]string{scope}); err != nil || !met {
		t.Errorf("got %v, %v; want met", met, err)
	}
	forest, err = NewForest(consents[:3])
	if err != nil {
		t.Fatal(err)
	}
	if met, err := forest.MeetsScopeRequirements([]string{scope}); err != nil || met {
		t.Errorf("got %v, %v; want not met", met, err)
	}
}

func TestNewForestMissingParent(t *testing.T) {
	_, err := NewForest([]auth.Consent{{ID: 2, ScopeName: "s", DependencyPath: []int{1, 2}}})
	if err == nil || err.Error() != "Failed to compute forest edges. Missing parent node: 1." {
		t.Errorf("err = %v", err)
	}
}

func TestMeetsScopeRequirementsInvalidScope(t *testing.T) {
	forest, err := NewForest(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = forest.MeetsScopeRequirements([]string{"foo["})
	if err == nil || !strings.Contains(err.Error(), "ended in left bracket") {
		t.Errorf("err = %v", err)
	}
}
