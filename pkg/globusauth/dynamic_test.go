// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

const (
	dynEndpointID   = "4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d"
	dynCollectionID = "9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4"
	dynFlowID       = "1b2c3d4e-5f60-4718-a9b0-c1d2e3f4a5b6"
)

// TestDynamicScopesMatchPython checks the scope builders against the
// strings globus-sdk 4.10.0's scope objects serialize to.
func TestDynamicScopesMatchPython(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		// GCSEndpointScopes(EP).manage_collections
		{"gcs", GCSManageCollectionsScope(dynEndpointID),
			"urn:globus:auth:scope:4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d:manage_collections"},
		// ...with_dependency(GCSCollectionScopes(COLL).data_access)
		{"gcs data_access", GCSManageCollectionsScope(dynEndpointID, dynCollectionID),
			"urn:globus:auth:scope:4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d:manage_collections" +
				"[https://auth.globus.org/scopes/9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4/data_access]"},
		// As uuid.UUID, any case and form names the same endpoint.
		{"gcs canonical", GCSManageCollectionsScope("{4C3A8D2E5F614B7A9E0C2D1F3A4B5C6D}"),
			"urn:globus:auth:scope:4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d:manage_collections"},
		// SpecificFlowScopes(F).user
		{"flow", FlowScope(dynFlowID),
			"https://auth.globus.org/scopes/1b2c3d4e-5f60-4718-a9b0-c1d2e3f4a5b6/flow_1b2c3d4e_5f60_4718_a9b0_c1d2e3f4a5b6_user"},
		// compute_timer_scope(data_access_collection_ids=[C])
		{"timer data_access", TimerScope(dynCollectionID),
			"https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer" +
				"[urn:globus:auth:scope:transfer.api.globus.org:all" +
				"[*https://auth.globus.org/scopes/9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4/data_access]]"},
		// ...with two collections, as given.
		{"timer two", TimerScope("c1", "c2"),
			"https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer" +
				"[urn:globus:auth:scope:transfer.api.globus.org:all" +
				"[*https://auth.globus.org/scopes/c1/data_access *https://auth.globus.org/scopes/c2/data_access]]"},
		// TIMER_SCOPE_WITH_DEPENDENCIES
		{"timer", TimerScope(),
			"https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer[urn:globus:auth:scope:transfer.api.globus.org:all]"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s:\n got  %s\n want %s", tc.name, tc.got, tc.want)
		}
	}
}

func TestRequirements(t *testing.T) {
	req := GCSRequirement(dynEndpointID, dynCollectionID)
	if req.ResourceServer != dynEndpointID || req.Scope != GCSManageCollectionsScope(dynEndpointID, dynCollectionID) ||
		!slices.Equal(req.Namespaces, []string{LoginNamespace, "globus-cli-gcs-data-access-" + dynCollectionID}) {
		t.Errorf("GCSRequirement = %+v", req)
	}
	if req := GCSRequirement(dynEndpointID); !slices.Equal(req.Namespaces, []string{LoginNamespace}) {
		t.Errorf("plain GCSRequirement = %+v; want the login namespace only", req)
	}
	if req := FlowRequirement(dynFlowID); req.ResourceServer != dynFlowID || req.Scope != FlowScope(dynFlowID) ||
		!slices.Equal(req.Namespaces, []string{LoginNamespace}) {
		t.Errorf("FlowRequirement = %+v", req)
	}
}

// TestLoginWithStoresWhereCommandsRead checks that one login requests the
// services' and the requirements' scopes, and stores each requirement's
// token where GCSConfig and FlowConfig read it, recorded as issued to the
// templated client, so they need no other consent.
func TestLoginWithStoresWhereCommandsRead(t *testing.T) {
	f := newFakeAuth(t)
	f.grants = []string{"auth.globus.org", dynEndpointID, dynFlowID}
	f.grantScopes = map[string]string{
		dynEndpointID: GCSManageCollectionsScope(dynEndpointID),
		dynFlowID:     FlowScope(dynFlowID),
	}
	output := withStdio(t, "the-code\n")
	reqs := []Requirement{GCSRequirement(dynEndpointID, dynCollectionID), FlowRequirement(dynFlowID)}
	if err := LoginWith(context.Background(), "", "", "", []Service{ServiceAuth}, reqs...); err != nil {
		t.Fatal(err)
	}
	authScope, _ := Scope(ServiceAuth)
	want := authScope + " " + GCSManageCollectionsScope(dynEndpointID, dynCollectionID) + " " + FlowScope(dynFlowID)
	if got := authorizeURL(t, output()).Query().Get("scope"); got != want {
		t.Errorf("scope\n got  %s\n want %s", got, want)
	}

	if got := issuedList(t, LoginNamespace); !slices.Equal(got, slices.Sorted(slices.Values([]string{"auth.globus.org", dynEndpointID, dynFlowID}))) {
		t.Errorf("issued in the login namespace = %v", got)
	}
	dataAccessNS := GCSNamespace(dynCollectionID)
	if got := issuedList(t, dataAccessNS); !slices.Equal(got, []string{dynEndpointID}) {
		t.Errorf("issued in %s = %v", dataAccessNS, got)
	}
	issuer, err := IssuingClient("", dataAccessNS, dynEndpointID, "", "")
	if err != nil || issuer.ID != "instance-1" {
		t.Errorf("issuer of the data_access token = %+v, %v; want instance-1", issuer, err)
	}

	loginStore, _ := Store("")
	epToken, _ := loginStore.Get(dynEndpointID)
	if epToken == nil || f.issuedTo[epToken.AccessToken] != "instance-1" {
		t.Fatalf("stored endpoint token %+v", epToken)
	}
	flowToken, _ := loginStore.Get(dynFlowID)
	if flowToken == nil || f.issuedTo[flowToken.AccessToken] != "instance-1" {
		t.Fatalf("stored flow token %+v", flowToken)
	}
	ctx := context.Background()
	for name, get := range map[string]func() (string, error){
		"gcs": func() (string, error) {
			cfg, err := GCSConfig("", "", "", dynEndpointID, "")
			if err != nil {
				return "", err
			}
			return cfg.Authorizer.GetAuthorizationHeader(ctx)
		},
		"gcs data_access": func() (string, error) {
			cfg, err := GCSConfig("", "", "", dynEndpointID, dynCollectionID)
			if err != nil {
				return "", err
			}
			return cfg.Authorizer.GetAuthorizationHeader(ctx)
		},
		"flow": func() (string, error) {
			cfg, err := FlowConfig("", "", "", dynFlowID)
			if err != nil {
				return "", err
			}
			return cfg.Authorizer.GetAuthorizationHeader(ctx)
		},
	} {
		header, err := get()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		want := "Bearer " + epToken.AccessToken
		if name == "flow" {
			want = "Bearer " + flowToken.AccessToken
		}
		if header != want {
			t.Errorf("%s authorizes with %q; want the login's token %q", name, header, want)
		}
	}
	if len(f.tokenRequests) != 1 {
		t.Errorf("token requests %d; want only the login's code exchange, no other consent", len(f.tokenRequests))
	}
	if !HasReusableLoginWith("", "", []Service{ServiceAuth}, reqs...) {
		t.Error("after the login, it should be reusable")
	}
}

func TestLoginWithMissingRequirementTokenIsError(t *testing.T) {
	f := newFakeAuth(t)
	f.grants = []string{"auth.globus.org"}
	withStdio(t, "the-code\n")
	err := LoginWith(context.Background(), "", "", "", []Service{ServiceAuth}, GCSRequirement(dynEndpointID))
	if err == nil {
		t.Fatal("a login that returns no endpoint token should fail")
	}
	if !HasLogin("", ServiceAuth) {
		t.Error("the tokens returned should still be stored")
	}
}

// TestGCSConfigMissingLoginMatchesPython checks the MissingLoginError of
// Python's get_gcs_client and get_specific_flow_client.
func TestGCSConfigMissingLoginMatchesPython(t *testing.T) {
	newFakeAuth(t)
	// A plain manage_collections token does not satisfy data_access.
	store, _ := Store("")
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: dynEndpointID, Scope: GCSManageCollectionsScope(dynEndpointID),
		AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := GCSConfig("", "", "", dynEndpointID, ""); err != nil {
		t.Errorf("plain: %v", err)
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"gcs", errOf(GCSConfig("", "", "", "5D1B2C3E-0000-4000-8000-000000000001", "")),
			"Missing 'manage_collections' consent on an endpoint.\nPlease run:\n\n  globus login --gcs 5d1b2c3e-0000-4000-8000-000000000001\n"},
		{"gcs data_access", errOf(GCSConfig("", "", "", dynEndpointID, dynCollectionID)),
			"Missing 'data_access' consent on a mapped collection.\nPlease run:\n\n  globus login --gcs " + dynEndpointID + ":" + dynCollectionID + "\n"},
		{"flow", errOf(FlowConfig("", "", "", dynFlowID)),
			"Missing 'user' consent for a flow.\nPlease run:\n\n  globus login --flow " + dynFlowID + "\n"},
	} {
		var missing *errhooks.MissingLoginError
		if !errors.As(tc.err, &missing) || missing.Message != tc.want {
			t.Errorf("%s: %v; want MissingLoginError %q", tc.name, tc.err, tc.want)
		}
	}
}

// errOf returns the error of a (value, error) result.
func errOf[T any](_ T, err error) error { return err }

// TestHasReusableLoginWithChecksEachNamespace checks that a requirement's
// token must be in each of its namespaces, with its scope, and issued to
// the templated client.
func TestHasReusableLoginWithChecksEachNamespace(t *testing.T) {
	newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	c := issueToTemplatedClient(t, ServiceAuth)
	req := GCSRequirement(dynEndpointID, dynCollectionID)
	if HasReusableLoginWith("", "", []Service{ServiceAuth}, req) {
		t.Error("no endpoint token is stored")
	}
	td := &tokenstorage.TokenData{ResourceServer: dynEndpointID, Scope: GCSManageCollectionsScope(dynEndpointID),
		AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour)}
	if _, err := storeIssued("", LoginNamespace, c, []*tokenstorage.TokenData{td}); err != nil {
		t.Fatal(err)
	}
	if !HasReusableLoginWith("", "", []Service{ServiceAuth}, GCSRequirement(dynEndpointID)) {
		t.Error("the plain requirement is met")
	}
	if HasReusableLoginWith("", "", []Service{ServiceAuth}, req) {
		t.Error("the data_access requirement has no token in the collection's namespace")
	}
	// Stored there, but issued to another client.
	if _, err := storeIssued("", GCSNamespace(dynCollectionID), Client{ID: DefaultClientID}, []*tokenstorage.TokenData{td}); err != nil {
		t.Fatal(err)
	}
	if HasReusableLoginWith("", "", []Service{ServiceAuth}, req) {
		t.Error("a token not issued to the templated client is not reusable")
	}
	if !HasReusableLoginWith("", "conf-secret", []Service{ServiceAuth}, req) {
		t.Error("with a configured secret, any stored token is reusable")
	}
	if _, err := storeIssued("", GCSNamespace(dynCollectionID), c, []*tokenstorage.TokenData{td}); err != nil {
		t.Fatal(err)
	}
	if !HasReusableLoginWith("", "", []Service{ServiceAuth}, req) {
		t.Error("the data_access requirement is met")
	}
	// A token without the scope does not count.
	td.Scope = "openid"
	if _, err := storeIssued("", LoginNamespace, c, []*tokenstorage.TokenData{td}); err != nil {
		t.Fatal(err)
	}
	if HasReusableLoginWith("", "", []Service{ServiceAuth}, req) {
		t.Error("a token without manage_collections does not count")
	}
}
