// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

const (
	loginEP   = "4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d"
	loginColl = "9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4"
	loginFlow = "1b2c3d4e-5f60-4718-a9b0-c1d2e3f4a5b6"
	timersRS  = "524230d7-ea86-4a52-8312-86065a9e0417"
)

// The scope strings Python globus-cli 3.45.0 (globus-sdk 4.10.0) requests
// for `login --gcs loginEP`, `--gcs loginEP:loginColl`, `--flow loginFlow`
// and `session consent --timer-data-access loginColl`.
const (
	pyGCSScope           = "urn:globus:auth:scope:4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d:manage_collections"
	pyGCSDataAccessScope = pyGCSScope + "[https://auth.globus.org/scopes/9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4/data_access]"
	pyFlowScope          = "https://auth.globus.org/scopes/1b2c3d4e-5f60-4718-a9b0-c1d2e3f4a5b6/flow_1b2c3d4e_5f60_4718_a9b0_c1d2e3f4a5b6_user"
	pyTimerScope         = "https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer"
	pyTimerDataAccess    = pyTimerScope + "[urn:globus:auth:scope:transfer.api.globus.org:all" +
		"[*https://auth.globus.org/scopes/9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4/data_access]]"
	// pyAuthScopes are Python's always_required_scopes.
	pyAuthScopes = "openid profile email urn:globus:auth:scope:auth.globus.org:view_identity_set"
)

// authorizeScope returns the scope of the authorization URL printed in out.
func authorizeScope(t *testing.T, out string) string {
	t.Helper()
	prefix := globusauth.AuthBaseURL + "/v2/oauth2/authorize?"
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, prefix) {
			u, err := url.Parse(line)
			if err != nil {
				t.Fatal(err)
			}
			return u.Query().Get("scope")
		}
	}
	t.Fatalf("no authorization URL in %q", out)
	return ""
}

// gcsGrant and flowGrant are the tokens Globus Auth issues for the
// endpoint's manage_collections scope and the flow's scope.
var (
	gcsGrant  = codeGrant{loginEP, pyGCSScope}
	flowGrant = codeGrant{loginFlow, pyFlowScope}
)

// TestLoginDynamicScopes checks the scopes login --gcs and --flow request
// against Python's, after the services' scopes.
func TestLoginDynamicScopes(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		grants []codeGrant
		want   string
	}{
		{[]string{"--gcs", loginEP}, []codeGrant{gcsGrant}, pyGCSScope},
		// As Python's uuid.UUID, any case is the same endpoint.
		{[]string{"--gcs", strings.ToUpper(loginEP) + ":" + loginColl}, []codeGrant{gcsGrant}, pyGCSDataAccessScope},
		{[]string{"--flow", loginFlow}, []codeGrant{flowGrant}, pyFlowScope},
		{[]string{"--gcs", loginEP + ":" + loginColl, "--flow", " " + loginFlow + " "}, []codeGrant{gcsGrant, flowGrant},
			pyGCSDataAccessScope + " " + pyFlowScope},
		// An endpoint given twice is requested once, with each collection.
		{[]string{"--gcs", loginEP, "--gcs", loginEP + ":" + loginColl, "--gcs", loginEP + ":" + loginColl}, []codeGrant{gcsGrant},
			pyGCSDataAccessScope},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			f := setupTemplatedAuth(t)
			f.codeGrants = tc.grants
			output := withStdio(t, "the-code\n")
			if _, _, err := run(LoginCmd(), append([]string{"--scopes", "auth"}, tc.args...)...); err != nil {
				t.Fatal(err)
			}
			if got, want := authorizeScope(t, output()), pyAuthScopes+" "+tc.want; got != want {
				t.Errorf("scope\n got  %s\n want %s", got, want)
			}
		})
	}
}

// TestPlainLoginRequestsPythonScopes checks a plain login's scopes: Python's
// CLI_SCOPE_REQUIREMENTS, in its order, Timers with Python's
// TIMER_SCOPE_WITH_DEPENDENCIES (#127), then this CLI's Compute.
func TestPlainLoginRequestsPythonScopes(t *testing.T) {
	setupTemplatedAuth(t)
	output := withStdio(t, "the-code\n")
	if _, _, err := run(LoginCmd()); err != nil {
		t.Fatal(err)
	}
	want := pyAuthScopes +
		" urn:globus:auth:scope:transfer.api.globus.org:all" +
		" urn:globus:auth:scope:groups.api.globus.org:all" +
		" urn:globus:auth:scope:search.api.globus.org:all" +
		" https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer[urn:globus:auth:scope:transfer.api.globus.org:all]" +
		" https://auth.globus.org/scopes/eec9b274-0c81-4334-bdc2-54e90e689b9a/all" +
		" https://auth.globus.org/scopes/facd7ccc-c5f4-42aa-916b-a0e270e2c2a9/all"
	if got := authorizeScope(t, output()); got != want {
		t.Errorf("scope\n got  %s\n want %s", got, want)
	}
}

// TestLoginDefaultServicesWithGCS checks that, as in Python, login --gcs
// also requests every scope of a plain login.
func TestLoginDefaultServicesWithGCS(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.codeGrants = []codeGrant{gcsGrant}
	output := withStdio(t, "the-code\n")
	if _, _, err := run(LoginCmd(), "--gcs", loginEP); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, svc := range globusauth.DefaultLoginServices {
		scope, _ := globusauth.Scope(svc)
		want = append(want, scope)
	}
	if got, want := authorizeScope(t, output()), strings.Join(append(want, pyGCSScope), " "); got != want {
		t.Errorf("scope\n got  %s\n want %s", got, want)
	}
}

// managerToken returns the access token that the collection commands'
// GCS client for the endpoint (with data access on collection, if not
// empty) authorizes with.
func managerToken(t *testing.T, collection string) (string, error) {
	t.Helper()
	cfg, err := globusauth.GCSConfig("", "", "", loginEP, collection)
	if err != nil {
		return "", err
	}
	header, err := cfg.Authorizer.GetAuthorizationHeader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(header, "Bearer "), nil
}

// TestLoginGCSStoresWhereCollectionCommandsRead checks that the token login
// --gcs ENDPOINT_ID:COLLECTION_ID stores is the one the gcs and collection
// commands read, for the endpoint with and without data access, so they
// ask for no other consent; that it is recorded as the templated client's;
// that login then has nothing to do; and that --force logs in again.
func TestLoginGCSStoresWhereCollectionCommandsRead(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.codeGrants = []codeGrant{gcsGrant}
	withStdio(t, "the-code\n")
	spec := loginEP + ":" + loginColl
	if _, _, err := run(LoginCmd(), "--scopes", "auth", "--gcs", spec); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	for _, coll := range []string{"", loginColl} {
		at, err := managerToken(t, coll)
		if err != nil {
			t.Fatalf("collection %q: %v", coll, err)
		}
		if f.issuedTo[at] != "instance-1" {
			t.Errorf("collection %q: token %q was not the login's", coll, at)
		}
		tokens[coll] = at
	}
	if tokens[""] != tokens[loginColl] {
		t.Errorf("the plain and data_access reads should get the one login token, got %v", tokens)
	}
	if len(f.codes) != 1 || len(f.granted) != 1 {
		t.Errorf("codes %v, grants %v; want only the login, no other consent or refresh", f.codes, f.granted)
	}

	// The issuer is recorded in each namespace the token is stored in.
	issued, _ := templatedRecord(t)["issued"].(map[string]any)
	dataAccessNS := globusauth.GCSNamespace(loginColl)
	if got := fmt.Sprint(issued[globusauth.LoginNamespace]); got != "["+loginEP+" auth.globus.org]" {
		t.Errorf("issued in the login namespace = %s", got)
	}
	if got := fmt.Sprint(issued[dataAccessNS]); got != "["+loginEP+"]" {
		t.Errorf("issued in %s = %s", dataAccessNS, got)
	}
	for _, ns := range []string{globusauth.LoginNamespace, dataAccessNS} {
		if c, err := globusauth.IssuingClient("", ns, loginEP, "", ""); err != nil || c.ID != "instance-1" {
			t.Errorf("issuer in %s = %+v, %v; want instance-1", ns, c, err)
		}
	}

	// Nothing is missing now, with or without the collection.
	for _, args := range [][]string{{"--gcs", spec}, {"--gcs", strings.ToUpper(loginEP)}} {
		output := withStdio(t, "")
		if _, _, err := run(LoginCmd(), append([]string{"--scopes", "auth"}, args...)...); err != nil {
			t.Fatal(err)
		}
		if out := output(); !strings.Contains(out, "already logged in") {
			t.Errorf("%v: %q; want already logged in", args, out)
		}
	}
	if len(f.codes) != 1 {
		t.Fatalf("codes %v; a login with nothing missing must not run", f.codes)
	}

	// --force logs in again, as the hint for a timed-out session says.
	withStdio(t, "code-2\n")
	if _, _, err := run(LoginCmd(), "--scopes", "auth", "--gcs", spec, "--force"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.codes, []string{"the-code", "code-2"}) {
		t.Errorf("codes %v; --force must log in again", f.codes)
	}
	for _, coll := range []string{"", loginColl} {
		if at, err := managerToken(t, coll); err != nil || at == tokens[coll] || f.issuedTo[at] != "instance-1" {
			t.Errorf("collection %q after --force: token %q, %v; want the new login's", coll, at, err)
		}
	}

	// Another collection is missing its data_access consent.
	if _, err := globusauth.GCSConfig("", "", "", loginEP, "0c0c0c0c-0000-4000-8000-000000000000"); err == nil {
		t.Error("a collection not given to login has no data_access token")
	}
}

// TestLoginFlowStoresWhereFlowConfigReads checks that login --flow stores
// the flow's token in the login namespace under the flow ID, where Python
// stores it and globusauth.FlowConfig reads it.
func TestLoginFlowStoresWhereFlowConfigReads(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.codeGrants = []codeGrant{flowGrant}
	withStdio(t, "the-code\n")
	if _, _, err := run(LoginCmd(), "--scopes", "auth", "--flow", strings.ToUpper(loginFlow)); err != nil {
		t.Fatal(err)
	}
	cfg, err := globusauth.FlowConfig("", "", "", loginFlow)
	if err != nil {
		t.Fatal(err)
	}
	header, err := cfg.Authorizer.GetAuthorizationHeader(context.Background())
	if err != nil || f.issuedTo[strings.TrimPrefix(header, "Bearer ")] != "instance-1" {
		t.Errorf("flow token %q, %v; want the login's", header, err)
	}
	if c, err := globusauth.IssuingClient("", globusauth.LoginNamespace, loginFlow, "", ""); err != nil || c.ID != "instance-1" {
		t.Errorf("issuer = %+v, %v; want instance-1", c, err)
	}
}

// TestLogoutRevokesDynamicLoginTokens checks that logout revokes the tokens
// login --gcs and --flow stored, each once though the endpoint's is stored
// in two namespaces, as the client they were issued to, and removes them.
func TestLogoutRevokesDynamicLoginTokens(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.codeGrants = []codeGrant{gcsGrant, flowGrant}
	withStdio(t, "the-code\n")
	if _, _, err := run(LoginCmd(), "--scopes", "auth", "--gcs", loginEP+":"+loginColl, "--flow", loginFlow); err != nil {
		t.Fatal(err)
	}
	store, _ := globusauth.Store("")
	var want []string
	for _, rs := range []string{"auth.globus.org", loginEP, loginFlow} {
		td, err := store.Get(rs)
		if err != nil || td == nil {
			t.Fatalf("%s: %v, %v", rs, td, err)
		}
		want = append(want, td.AccessToken, td.RefreshToken)
	}

	if _, _, err := run(LogoutCmd()); err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(slices.Values(f.revokedTokens))
	if slices.Sort(want); !slices.Equal(got, want) {
		t.Errorf("revoked %v; want each token once: %v", got, want)
	}
	if strings.Join(f.revoked, ",") != strings.TrimSuffix(strings.Repeat("instance-1,", len(want)), ",") {
		t.Errorf("revoked as %v; want the issuing instance-1", f.revoked)
	}
	namespaces, err := globusauth.TokenNamespaces("")
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range namespaces {
		s, _ := globusauth.NamespaceStore("", ns)
		if left, _ := s.GetAll(); len(left) != 0 {
			t.Errorf("namespace %s still holds %d token(s)", ns, len(left))
		}
	}
	if doc := templatedRecord(t); doc["issued"] != nil {
		t.Errorf("after logout, no token is issued to the templated client; record %v", doc)
	}
	var missing *errhooks.MissingLoginError
	if _, err := managerToken(t, loginColl); !errors.As(err, &missing) {
		t.Errorf("after logout, the collection commands should report a missing login, got %v", err)
	}
}

// TestSessionConsentTimerDataAccess checks the scopes session consent
// --timer-data-access requests against Python's, Globus Auth's login
// scopes included, and that the Timers token is stored where Python stores
// it, recorded as the templated client's.
func TestSessionConsentTimerDataAccess(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.codeGrants = []codeGrant{{timersRS, pyTimerScope}}
	output := withStdio(t, "the-code\n")
	out, _, err := run(sessionConsentCmd(), "--timer-data-access", loginColl)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := authorizeScope(t, output()), pyTimerDataAccess+" "+pyAuthScopes; got != want {
		t.Errorf("scope\n got  %s\n want %s", got, want)
	}
	if !strings.Contains(out, "stored tokens for 2 resource server(s)") {
		t.Errorf("output %q", out)
	}
	store, _ := globusauth.Store("")
	td, err := store.Get(timersRS)
	if err != nil || td == nil || td.Scope != pyTimerScope || f.issuedTo[td.AccessToken] != "instance-1" {
		t.Errorf("Timers token %+v, %v; want the consent's", td, err)
	}
	if c, err := globusauth.IssuingClient("", globusauth.LoginNamespace, timersRS, "", ""); err != nil || c.ID != "instance-1" {
		t.Errorf("issuer = %+v, %v; want instance-1", c, err)
	}
}

func TestConsentScopes(t *testing.T) {
	for _, tc := range []struct {
		args, timer []string
		want        []string
	}{
		{nil, nil, nil},
		// As in Python, SCOPES come first, without cmd.exe's single quotes,
		// then the Timers scope and the Auth scopes not already given.
		{[]string{"'s1'", "openid", "'"}, []string{"c1", "c2"}, []string{"s1", "openid", "'",
			pyTimerScope + "[urn:globus:auth:scope:transfer.api.globus.org:all" +
				"[*https://auth.globus.org/scopes/c1/data_access *https://auth.globus.org/scopes/c2/data_access]]",
			"profile", "email", "urn:globus:auth:scope:auth.globus.org:view_identity_set"}},
	} {
		if got := consentScopes(tc.args, tc.timer); !slices.Equal(got, tc.want) {
			t.Errorf("consentScopes(%q, %q)\n got  %q\n want %q", tc.args, tc.timer, got, tc.want)
		}
	}
}
