// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"slices"
	"testing"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// pyTimerScope is Python's TIMER_SCOPE_WITH_DEPENDENCIES (#127).
const pyTimerScope = "https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer[urn:globus:auth:scope:transfer.api.globus.org:all]"

// TestDefaultLoginServicesMatchPython checks that, as Python's
// CLI_SCOPE_REQUIREMENTS, a plain login requests every service, Timers with
// Python's scope (#127), in Python's order.
func TestDefaultLoginServicesMatchPython(t *testing.T) {
	want := []Service{ServiceAuth, ServiceTransfer, ServiceGroups, ServiceSearch, ServiceTimers, ServiceFlows, ServiceCompute}
	if !slices.Equal(DefaultLoginServices, want) {
		t.Errorf("DefaultLoginServices = %v, want %v", DefaultLoginServices, want)
	}
	if len(registry) != len(DefaultLoginServices) {
		t.Errorf("every service should be in the default login")
	}
	if scope, _ := Scope(ServiceTimers); scope != pyTimerScope {
		t.Errorf("Timers scope = %q, want %q", scope, pyTimerScope)
	}
	if rs, _ := ResourceServer(ServiceTimers); rs != "524230d7-ea86-4a52-8312-86065a9e0417" {
		t.Errorf("Timers resource server = %q", rs)
	}
}

func TestSplitScopes(t *testing.T) {
	for _, tc := range []struct {
		in           string
		split, roots []string
	}{
		{"", nil, nil},
		{"openid  profile\temail", []string{"openid", "profile", "email"}, []string{"openid", "profile", "email"}},
		{pyTimerScope, []string{pyTimerScope}, []string{"https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer"}},
		{"a[b c[*d e]] *f g[h]", []string{"a[b c[*d e]]", "*f", "g[h]"}, []string{"a", "f", "g"}},
	} {
		if got := splitScopes(tc.in); !slices.Equal(got, tc.split) {
			t.Errorf("splitScopes(%q) = %q, want %q", tc.in, got, tc.split)
		}
		if got := scopeStrings(tc.in); !slices.Equal(got, tc.roots) {
			t.Errorf("scopeStrings(%q) = %q, want %q", tc.in, got, tc.roots)
		}
	}
	if got := LoginScopes(ServiceTimers); !slices.Equal(got, []string{pyTimerScope}) {
		t.Errorf("LoginScopes(timers) = %q", got)
	}
}

// TestTimerTokenMeetsLoginCheck checks that a Timers token as Globus Auth
// grants it (the scope string, without the Transfer dependency) passes the
// login check timer commands make, as in Python's has_login; so does one
// stored with its dependencies, such as the --timer-data-access scope; and
// one with the scope this CLI requested before #127 does not.
func TestTimerTokenMeetsLoginCheck(t *testing.T) {
	newFakeAuth(t)
	for _, tc := range []struct {
		scope string
		ok    bool
	}{
		{"https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer", true},
		{TimerScope("9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4"), true},
		{"https://auth.globus.org/scopes/a1a171d5-48fb-4c77-a7ba-b8c628c20fd5/timers.api", false},
		{"", false},
	} {
		store, _ := Store("")
		if err := store.Store(&tokenstorage.TokenData{ResourceServer: "524230d7-ea86-4a52-8312-86065a9e0417",
			Scope: tc.scope, AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if got := RequireLogin("", ServiceTimers) == nil; got != tc.ok {
			t.Errorf("token scope %q: RequireLogin ok = %v, want %v", tc.scope, got, tc.ok)
		}
		if _, err := Authorizer(t.Context(), "", "", "", ServiceTimers); (err == nil) != tc.ok {
			t.Errorf("token scope %q: Authorizer error %v, want ok %v", tc.scope, err, tc.ok)
		}
	}
}

func TestServiceByName(t *testing.T) {
	tests := []struct {
		name    string
		wantOK  bool
		wantSvc Service
	}{
		{"transfer", true, ServiceTransfer},
		{"timers", true, ServiceTimers},
		{"auth", true, ServiceAuth},
		{"bogus", false, ""},
		{"", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ServiceByName(tt.name)
			if ok != tt.wantOK || got != tt.wantSvc {
				t.Errorf("ServiceByName(%q) = (%q, %v), want (%q, %v)", tt.name, got, ok, tt.wantSvc, tt.wantOK)
			}
		})
	}
}
