// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package consents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// mockAuth returns an Auth client func for a mock Auth whose user is
// sdkConsentsIdentity with the consents of sdkConsentsDoc, and the requests
// it receives.
func mockAuth(t *testing.T) (AuthClientFunc, *[]string) {
	t.Helper()
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth2/userinfo":
			_, _ = fmt.Fprintf(w, `{"sub": %q}`, sdkConsentsIdentity)
		case "/api/identities/" + sdkConsentsIdentity + "/consents":
			_, _ = io.WriteString(w, sdkConsentsDoc)
		default:
			t.Errorf("unexpected Auth request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}, &reqs
}

func TestHasRequiredConsent(t *testing.T) {
	client, reqs := mockAuth(t)
	met, err := HasRequiredConsent(context.Background(), client, []string{transferAll + "[" + dataAccess + "]"})
	if err != nil || !met {
		t.Errorf("got %v, %v; want met", met, err)
	}
	want := []string{"GET /oauth2/userinfo", "GET /api/identities/" + sdkConsentsIdentity + "/consents"}
	if !reflect.DeepEqual(*reqs, want) {
		t.Errorf("requests %q, want %q", *reqs, want)
	}
	met, err = HasRequiredConsent(context.Background(), client, []string{"urn:globus:auth:scope:groups.api.globus.org:all"})
	if err != nil || met {
		t.Errorf("got %v, %v; want not met", met, err)
	}
}

func TestHasRequiredConsentAuthFailure(t *testing.T) {
	_, err := HasRequiredConsent(context.Background(), func(context.Context) (*auth.Client, error) {
		return nil, errors.New("no auth login")
	}, []string{transferAll})
	if err == nil || err.Error() != "no auth login" {
		t.Errorf("err = %v", err)
	}
}

func TestCheckInactiveReason(t *testing.T) {
	const epilog = "After updating your session, resume the run with\n\n    globus flows run resume --skip-inactive-reason-check R\n"
	consentGARE := &errhooks.GARE{Code: "ConsentRequired", AuthorizationParameters: errhooks.AuthorizationParameters{
		SessionMessage: "Missing required data_access consent", RequiredScopes: []string{transferAll + "[" + dataAccess + "]"}}}
	missingGARE := &errhooks.GARE{Code: "ConsentRequired", AuthorizationParameters: errhooks.AuthorizationParameters{
		RequiredScopes: []string{transferAll + "[https://auth.globus.org/scopes/other/data_access]"}}}
	sessionGARE := &errhooks.GARE{Code: "AuthorizationParameters", AuthorizationParameters: errhooks.AuthorizationParameters{
		SessionMessage: "m", SessionRequiredIdentities: []string{"shrek@fairytale"}}}
	bothGARE := &errhooks.GARE{Code: "X", AuthorizationParameters: errhooks.AuthorizationParameters{
		RequiredScopes: []string{transferAll}, SessionRequiredPolicies: []string{}}}
	for _, tc := range []struct {
		name     string
		gare     *errhooks.GARE
		want     *errhooks.AuthRequirementsError
		requests int
	}{
		{"no GARE", nil, nil, 0},
		{"consent present", consentGARE, nil, 2},
		{"consent missing", missingGARE, &errhooks.AuthRequirementsError{
			Message: "This run is missing a necessary consent in order to resume.", GARE: missingGARE}, 2},
		{"session requirement", sessionGARE, &errhooks.AuthRequirementsError{
			Message: "This run has additional authentication requirements that must be met in order to resume.",
			GARE:    sessionGARE, Epilog: epilog}, 0},
		// Consents that are met do not meet the other requirements.
		{"consent present and session requirement", bothGARE, &errhooks.AuthRequirementsError{
			Message: "This run has additional authentication requirements that must be met in order to resume.",
			GARE:    bothGARE, Epilog: epilog}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, reqs := mockAuth(t)
			err := CheckInactiveReason(context.Background(), tc.gare, client, "run", epilog)
			if tc.want == nil {
				if err != nil {
					t.Errorf("err = %v, want nil", err)
				}
			} else {
				var got *errhooks.AuthRequirementsError
				if !errors.As(err, &got) || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("err = %#v, want %#v", err, tc.want)
				}
			}
			if len(*reqs) != tc.requests {
				t.Errorf("Auth requests %q, want %d", *reqs, tc.requests)
			}
		})
	}
}

func TestCheckInactiveReasonLookupFailure(t *testing.T) {
	gare := &errhooks.GARE{Code: "ConsentRequired", AuthorizationParameters: errhooks.AuthorizationParameters{RequiredScopes: []string{"s"}}}
	err := CheckInactiveReason(context.Background(), gare, func(context.Context) (*auth.Client, error) {
		return nil, errors.New("no auth login")
	}, "timer", "")
	var authReq *errhooks.AuthRequirementsError
	if err == nil || errors.As(err, &authReq) || !strings.Contains(err.Error(), "no auth login") {
		t.Errorf("err = %v, want the lookup error", err)
	}
}
