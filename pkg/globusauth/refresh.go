// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/authorizers"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// refreshThreshold is how long before its expiry an access token is
// refreshed, as the SDK's renewing authorizers do.
const refreshThreshold = 60 * time.Second

// publicClient identifies a native (public) client without authenticating
// it: requests carry no Authorization header, like Python's NullAuthorizer.
// It is a core.ClientAuthorizer, so its config needs no scopes.
type publicClient struct{ id string }

// GetAuthorizationHeader returns no header.
func (publicClient) GetAuthorizationHeader(context.Context) (string, error) { return "", nil }

// HandleMissingAuthorization returns false: there is nothing to renew.
func (publicClient) HandleMissingAuthorization(context.Context) bool { return false }

// ClientID returns the client's ID.
func (c publicClient) ClientID() string { return c.id }

// tokenGrant posts form to the Globus Auth token endpoint
// (POST /v2/oauth2/token) as client c, once, as Python's oauth2_token does:
// a confidential client authenticates with HTTP Basic auth and sends form as
// given; a native client sends its client_id in form and no credentials.
func tokenGrant(ctx context.Context, c Client, form url.Values) (*auth.TokenResponse, error) {
	cfg := singleAttempt()
	if c.Secret != "" {
		cfg.Authorizer = authorizers.NewBasicAuthAuthorizer(c.ID, c.Secret)
	} else {
		form.Set("client_id", c.ID)
		cfg.Authorizer = publicClient{id: c.ID}
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	defer client.Close()
	var tr auth.TokenResponse
	if err := client.DoRequest(ctx, http.MethodPost, "/oauth2/token", nil, form, &tr); err != nil {
		return nil, err
	}
	return &tr, nil
}

// tokenData converts a token response to the stored form of each token it
// holds: the primary token, then the other_tokens. A token without a
// resource_server is Globus Auth's.
func tokenData(tr *auth.TokenResponse, now time.Time) []*tokenstorage.TokenData {
	responses := append([]auth.TokenResponse{*tr}, tr.OtherTokens...)
	out := make([]*tokenstorage.TokenData, 0, len(responses))
	for _, r := range responses {
		rs := r.ResourceServer
		if rs == "" {
			rs = registry[ServiceAuth].resourceServer
		}
		out = append(out, &tokenstorage.TokenData{
			ResourceServer: rs,
			Scope:          r.Scope,
			AccessToken:    r.AccessToken,
			RefreshToken:   r.RefreshToken,
			ExpiresAt:      now.Add(time.Duration(r.ExpiresIn) * time.Second),
			TokenType:      r.TokenType,
		})
	}
	return out
}

// RefreshStoredToken refreshes td, the profile's stored token for its
// resource server in namespace, with its refresh token, as the client it
// was issued to (see IssuingClient), and stores and returns the result. A
// refresh token, scope or token type the response leaves out is kept.
//
// If Globus Auth rejects the profile's templated client (HTTP 401), for
// instance because Globus deleted it, no token issued to it can be
// refreshed: RefreshStoredToken forgets the client, so the next login
// creates a new one, and returns the Python CLI's MissingLoginError for the
// resource server (see MissingLogin).
func RefreshStoredToken(ctx context.Context, profile, namespace string, td *tokenstorage.TokenData, clientID, clientSecret string) (*tokenstorage.TokenData, error) {
	issuer, err := IssuingClient(profile, namespace, td.ResourceServer, clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	return refreshAs(ctx, profile, namespace, issuer, td)
}

// refreshAs is RefreshStoredToken as issuer.
func refreshAs(ctx context.Context, profile, namespace string, issuer Client, td *tokenstorage.TokenData) (*tokenstorage.TokenData, error) {
	if td.RefreshToken == "" {
		return nil, fmt.Errorf("no refresh token is stored for %s", td.ResourceServer)
	}
	tr, err := tokenGrant(ctx, issuer, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {td.RefreshToken},
	})
	if err != nil {
		if issuer.Templated && isClientRejected(err) {
			if ferr := forgetRejectedClient(profile, issuer.ID); ferr != nil {
				return nil, ferr
			}
			return nil, MissingLogin(td.ResourceServer)
		}
		return nil, err
	}

	updated := *td
	updated.AccessToken = tr.AccessToken
	updated.ExpiresAt = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	if tr.RefreshToken != "" {
		updated.RefreshToken = tr.RefreshToken
	}
	if tr.Scope != "" {
		updated.Scope = tr.Scope
	}
	if tr.TokenType != "" {
		updated.TokenType = tr.TokenType
	}
	store, err := NamespaceStore(profile, namespace)
	if err != nil {
		return nil, err
	}
	if err := store.Store(&updated); err != nil {
		return nil, fmt.Errorf("cannot store the refreshed token for %s: %w", td.ResourceServer, err)
	}
	return &updated, nil
}

// tokenAuthorizer returns the authorizer for td, the profile's stored token
// for its resource server in namespace. With a refresh token, it is a
// refreshingAuthorizer, which refreshes as the client the token was issued
// to (see IssuingClient); without one, it presents the access token alone.
func tokenAuthorizer(profile, namespace string, td *tokenstorage.TokenData, clientID, clientSecret string) (core.Authorizer, error) {
	if td.RefreshToken == "" {
		return authorizers.NewAccessTokenAuthorizer(td.AccessToken), nil
	}
	issuer, err := IssuingClient(profile, namespace, td.ResourceServer, clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	return &refreshingAuthorizer{profile: profile, namespace: namespace, issuer: issuer, td: *td}, nil
}

// refreshingAuthorizer presents a stored access token and, when it is about
// to expire, refreshes it as the client it was issued to and stores the
// result, as Python's RefreshTokenAuthorizer with on_refresh=storage.store
// does. It implements core.Authorizer.
type refreshingAuthorizer struct {
	profile, namespace string
	issuer             Client

	mu sync.Mutex
	td tokenstorage.TokenData
}

// GetAuthorizationHeader returns the Bearer header, refreshing the access
// token first if it expires within refreshThreshold.
func (a *refreshingAuthorizer) GetAuthorizationHeader(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.td.AccessToken == "" || time.Now().Add(refreshThreshold).After(a.td.ExpiresAt) {
		if err := a.refresh(ctx); err != nil {
			return "", err
		}
	}
	return "Bearer " + a.td.AccessToken, nil
}

// HandleMissingAuthorization answers a 401 by forgetting the access token
// and returning true, as Python's RenewingAuthorizer does: the SDK then asks
// GetAuthorizationHeader for the retry's header, which refreshes. So a
// failed refresh (e.g. invalid_grant) is the request's error, as Python's
// AuthAPIError is, not the 401.
func (a *refreshingAuthorizer) HandleMissingAuthorization(context.Context) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.td.AccessToken = ""
	return true
}

// refresh refreshes a.td. a.mu must be held.
func (a *refreshingAuthorizer) refresh(ctx context.Context) error {
	td, err := refreshAs(ctx, a.profile, a.namespace, a.issuer, &a.td)
	if err != nil {
		return err
	}
	a.td = *td
	return nil
}
