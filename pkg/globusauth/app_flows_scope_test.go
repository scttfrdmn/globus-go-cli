// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package globusauth

import "testing"

// TestFlowsScopeIsAll pins the Flows login scope to the "all" scope that
// Python globus-cli requests since 3.41.0 (#52). manage_flows does not cover
// flow runs or web inputs.
func TestFlowsScopeIsAll(t *testing.T) {
	got, ok := Scope(ServiceFlows)
	if !ok || got != "https://auth.globus.org/scopes/eec9b274-0c81-4334-bdc2-54e90e689b9a/all" {
		t.Fatalf("flows scope = %q, %v", got, ok)
	}
}
