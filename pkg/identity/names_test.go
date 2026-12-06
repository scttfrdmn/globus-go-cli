// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package identity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

const (
	knownID   = "ae341a98-d274-11e5-b888-dbae3a8ba545"
	unknownID = "c699d42e-d274-11e5-bf75-1fc5bf53bb24"
	groupID   = "fdb38a24-03c1-11e3-86f7-12313809f035"
)

// mockAuth serves GET /api/identities for known (ID to username) and returns
// a client for it and the ids of each lookup.
func mockAuth(t *testing.T, known map[string]string) (ClientFunc, *[]string) {
	t.Helper()
	var lookups []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids := r.URL.Query().Get("ids")
		lookups = append(lookups, ids)
		var docs []string
		for _, id := range strings.Split(ids, ",") {
			if name, ok := known[id]; ok {
				docs = append(docs, fmt.Sprintf(`{"id": %q, "username": %q}`, id, name))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"identities": [`+strings.Join(docs, ", ")+`]}`)
	}))
	t.Cleanup(srv.Close)
	client := func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "t", Scopes: []string{"t"}})
	}
	return client, &lookups
}

func TestNamesBatchesLookups(t *testing.T) {
	known := map[string]string{}
	var ids []string
	for i := 0; i < 150; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		ids = append(ids, id)
		if i != 7 {
			known[id] = fmt.Sprintf("user%d@globus.org", i)
		}
	}
	client, lookups := mockAuth(t, known)
	names := NewNames(context.Background(), true, client)
	names.Add(ids...)
	names.Add(ids[:10]...)
	if len(*lookups) != 0 {
		t.Fatalf("adding IDs must not look them up, got %q", *lookups)
	}
	for i, id := range ids {
		want := fmt.Sprintf("user%d@globus.org", i)
		if i == 7 {
			want = id
		}
		if got := names.Username(id); got != want {
			t.Errorf("Username(%s) = %q, want %q", id, got, want)
		}
	}
	if err := names.Err(); err != nil {
		t.Fatal(err)
	}
	if len(*lookups) != 2 {
		t.Fatalf("expected 2 batched lookups, got %d", len(*lookups))
	}
	first, second := strings.Split((*lookups)[0], ","), strings.Split((*lookups)[1], ",")
	if len(first) != BatchSize || len(second) != 50 || first[0] != ids[0] || second[0] != ids[100] {
		t.Errorf("batches of %d and %d starting %s and %s", len(first), len(second), first[0], second[0])
	}
}

func TestNamesPrincipals(t *testing.T) {
	client, lookups := mockAuth(t, map[string]string{knownID: "known@globus.org"})
	names := NewNames(context.Background(), true, client)
	names.AddPrincipals(IdentityURNPrefix+knownID, IdentityURNPrefix+unknownID, GroupURNPrefix+groupID, "public")
	for in, want := range map[string]string{
		IdentityURNPrefix + knownID:   "known@globus.org",
		IdentityURNPrefix + unknownID: unknownID,
		IdentityURNPrefix + "x":       "x",
		GroupURNPrefix + groupID:      "Globus Group (" + groupID + ")",
		"all_authenticated_users":     "all_authenticated_users",
		"":                            "",
	} {
		if got := names.Principal(in); got != want {
			t.Errorf("Principal(%q) = %q, want %q", in, got, want)
		}
	}
	if len(*lookups) != 1 {
		t.Errorf("expected one lookup of both identities, got %q", *lookups)
	}
}

func TestNamesDisabled(t *testing.T) {
	client, lookups := mockAuth(t, map[string]string{knownID: "known@globus.org"})
	names := NewNames(context.Background(), false, client)
	names.Add(knownID)
	if got := names.Principal(IdentityURNPrefix + knownID); got != knownID {
		t.Errorf("Principal = %q, want the ID", got)
	}
	if len(*lookups) != 0 {
		t.Errorf("no lookups expected, got %q", *lookups)
	}
}

func TestNamesLookupFailure(t *testing.T) {
	calls := 0
	names := NewNames(context.Background(), true, func(context.Context) (*auth.Client, error) {
		calls++
		return nil, errors.New("not logged in")
	})
	if got := names.Username(knownID); got != knownID {
		t.Errorf("Username = %q, want the ID", got)
	}
	names.Username(unknownID)
	if err := names.Err(); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("Err = %v, want the client error", err)
	}
	if calls != 1 {
		t.Errorf("after a failure no more lookups are made, got %d client calls", calls)
	}
}
