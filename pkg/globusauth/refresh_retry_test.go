// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// rejectingAPI is a service that answers 401 to the access token in reject
// and 200 to any other, recording each Authorization header it is sent.
type rejectingAPI struct {
	mu      sync.Mutex
	reject  string
	headers []string
}

func (a *rejectingAPI) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h := r.Header.Get("Authorization")
	a.headers = append(a.headers, h)
	w.Header().Set("Content-Type", "application/json")
	if h == "Bearer "+a.reject {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code": "AuthenticationFailed", "message": "Token is not active"}`))
		return
	}
	_, _ = w.Write([]byte(`{"ok": true}`))
}

// rejectingClient returns a client for the default profile's transfer login
// token, sending to a rejectingAPI that rejects at.
func rejectingClient(t *testing.T, at string) (*core.Client, *rejectingAPI) {
	t.Helper()
	api := &rejectingAPI{reject: at}
	srv := httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(srv.Close)
	cfg, err := ClientConfig(context.Background(), "", "", "", ServiceTransfer)
	if err != nil {
		t.Fatal(err)
	}
	cfg.BaseURL = srv.URL
	cfg.RetryConfig = &core.RetryConfig{MaxRetries: 1, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond, BackoffMultiplier: 1}
	c, err := core.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, api
}

// A token revoked before its recorded expiry gets a 401; the CLI refreshes
// it as the client it was issued to, stores it, and resends the request.
func TestRevokedTokenRefreshesAndRetries(t *testing.T) {
	f := newFakeAuth(t)
	storeLoginToken(t, ServiceTransfer, "at-revoked", "rt-transfer", time.Now().Add(time.Hour))
	c := issueToTemplatedClient(t, ServiceTransfer)
	f.issuedTo["rt-transfer"] = c.ID

	client, api := rejectingClient(t, "at-revoked")
	var out map[string]any
	if err := client.DoRequest(context.Background(), http.MethodGet, "/x", nil, nil, &out); err != nil {
		t.Fatalf("request: %v", err)
	}
	if len(api.headers) != 2 || api.headers[0] != "Bearer at-revoked" || api.headers[1] != "Bearer at-1" {
		t.Errorf("sent %v; want the revoked token, then the refreshed one", api.headers)
	}
	if len(f.tokenRequests) != 1 || f.tokenRequests[0].user != c.ID {
		t.Errorf("token requests %+v; want one refresh as %s", f.tokenRequests, c.ID)
	}
	td, err := TokenFor("", ServiceTransfer)
	if err != nil {
		t.Fatal(err)
	}
	if td.AccessToken != "at-1" {
		t.Errorf("stored access token %q; want the refreshed at-1", td.AccessToken)
	}
}

// When the 401's refresh fails, the request's error is the token endpoint's
// (invalid_grant), as Python raises its AuthAPIError, not the 401.
func TestRevokedTokenFailedRefreshIsTheError(t *testing.T) {
	newFakeAuth(t)
	storeLoginToken(t, ServiceTransfer, "at-revoked", "rt-unknown", time.Now().Add(time.Hour))
	issueToTemplatedClient(t, ServiceTransfer)

	client, api := rejectingClient(t, "at-revoked")
	var out map[string]any
	err := client.DoRequest(context.Background(), http.MethodGet, "/x", nil, nil, &out)
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "invalid_grant" {
		t.Fatalf("got %v; want the refresh's invalid_grant", err)
	}
	if len(api.headers) != 1 {
		t.Errorf("sent %d requests; want only the first", len(api.headers))
	}
}
