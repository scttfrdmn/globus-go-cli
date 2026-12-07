// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/authorizers"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// AuthBaseURL is the Globus Auth base URL used for the login flows, token
// refresh, revocation and introspection, and the templated client. Tests
// point it at a mock server.
var AuthBaseURL = "https://auth.globus.org"

// authHTTPClient performs the single-attempt requests: token grants,
// revocation, and creating and deleting the templated client.
var authHTTPClient = &http.Client{Timeout: 30 * time.Second}

// NetworkError reports that Globus Auth could not be reached at all, as
// opposed to Auth answering with an error status. Logout aborts on it (the
// tokens may still be live) unless told to ignore errors, as the Python CLI
// does.
type NetworkError struct{ Err error }

func (e *NetworkError) Error() string { return "cannot reach Globus Auth: " + e.Err.Error() }
func (e *NetworkError) Unwrap() error { return e.Err }

// RevokeToken revokes one access or refresh token at Globus Auth
// (POST /v2/oauth2/token/revoke, RFC 7009) as issuer, the client the token
// was issued to (see IssuingClient), with the SDK's Auth client. A
// confidential client (non-empty Secret) authenticates with HTTP Basic auth;
// a native client sends its client_id in the form body. Basic auth with an
// empty secret is not a valid native-client credential, which is the bug
// Python globus-cli 3.45.0 fixed. An unreachable Auth is a *NetworkError.
func RevokeToken(ctx context.Context, issuer Client, token string) error {
	client, err := revocationClient(ctx, issuer)
	if err != nil {
		return fmt.Errorf("failed to create auth client: %w", err)
	}
	defer client.Close()
	if err := client.RevokeToken(ctx, token); err != nil {
		var netErr *core.NetworkError
		if errors.As(err, &netErr) {
			return &NetworkError{Err: err}
		}
		return fmt.Errorf("revoke failed: %w", err)
	}
	return nil
}

// revocationClient builds the Auth client RevokeToken uses: the SDK's native
// app client without a secret, or a Basic-auth confidential client (which
// needs no scopes) with one. It makes a single attempt with no retries, so an
// error status is reported as such rather than retried into a network error.
func revocationClient(ctx context.Context, issuer Client) (*auth.Client, error) {
	id := issuer.ID
	if id == "" {
		id = DefaultClientID
	}
	cfg := &core.Config{
		BaseURL:     authV2URL(),
		HTTPClient:  authHTTPClient,
		RetryConfig: &core.RetryConfig{},
	}
	if issuer.Secret == "" {
		return auth.NewNativeAppClient(ctx, id, cfg)
	}
	cfg.Authorizer = authorizers.NewBasicAuthAuthorizer(id, issuer.Secret)
	return auth.NewClient(ctx, cfg)
}

// IsNetworkError reports whether err (or anything it wraps) is a NetworkError.
func IsNetworkError(err error) bool {
	var ne *NetworkError
	return errors.As(err, &ne)
}

// TokenNamespaces lists every token-storage namespace present in the
// profile's token file: LoginNamespace for the login tokens, plus any dedicated
// namespaces used for scoped consents (e.g. manage_projects, per-collection
// data access). Missing file means no namespaces.
func TokenNamespaces(profile string) ([]string, error) {
	path, err := tokenStoragePath(profile)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read token storage: %w", err)
	}
	var doc struct {
		ByRS map[string]json.RawMessage `json:"by_rs"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("cannot parse token storage %s: %w", path, err)
		}
	}
	names := make([]string, 0, len(doc.ByRS))
	for ns := range doc.ByRS {
		names = append(names, ns)
	}
	sort.Strings(names)
	return names, nil
}

// NamespaceStore opens the profile's token storage for one namespace.
func NamespaceStore(profile, namespace string) (*tokenstorage.JSONTokenStorage, error) {
	path, err := tokenStoragePath(profile)
	if err != nil {
		return nil, err
	}
	store, err := tokenstorage.NewJSONTokenStorageWithNamespace(path, namespace)
	if err != nil {
		return nil, fmt.Errorf("cannot open token storage: %w", err)
	}
	return store, nil
}
