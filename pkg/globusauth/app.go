// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package globusauth is the CLI's authentication foundation, built on the v4
// SDK, with per-profile, per-resource-server token storage, so that each
// service is authorized with a token minted for its own resource server —
// matching the Python Globus CLI's behavior.
//
// As in Python globus-cli, with no client secret configured every
// interactive login runs as the profile's templated client (a confidential
// native app instance, see TemplatedClient), so its tokens are issued to that
// client, which refreshes, revokes and introspects them. IssuingClient
// resolves, per stored token, the client it was issued to.
package globusauth

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// SessionParams carries the Globus Auth session-enforcement (step-up auth)
// options for SessionLogin — the parameters behind a `session update`.
type SessionParams struct {
	RequiredIdentities   []string
	RequiredSingleDomain []string
	RequiredPolicies     []string
	RequiredMFA          bool
	Message              string
}

// DefaultClientID is the native (public) client used when the user has not
// configured their own. Matches pkg/config.DefaultClientID.
const DefaultClientID = "ccc07ea1-bfff-4ac0-b36e-da0141ca01c5"

// Service identifies a Globus service for scope/resource-server lookup.
type Service string

const (
	ServiceAuth     Service = "auth"
	ServiceTransfer Service = "transfer"
	ServiceGroups   Service = "groups"
	ServiceSearch   Service = "search"
	ServiceFlows    Service = "flows"
	ServiceCompute  Service = "compute"
	ServiceTimers   Service = "timers"
)

// serviceInfo holds the scope and resource-server identifier for a service,
// and its name in missing-login messages (the Python CLI's
// nice_server_name).
type serviceInfo struct {
	scope          string
	resourceServer string
	niceName       string
}

// Scope strings of globus-sdk's TransferScopes.all and TimersScopes.timer.
const (
	transferAllScope = "urn:globus:auth:scope:transfer.api.globus.org:all"
	timerScope       = "https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer"
)

// registry maps each service to the scope requested at login and the
// resource-server key its tokens are stored/retrieved under. A scope may hold
// several space-separated scopes, each with any dependent scopes in brackets
// after it (see splitScopes).
var registry = map[Service]serviceInfo{
	// As in Python globus-cli, the Auth login also requests view_identity_set,
	// which makes userinfo return the linked identities (identity_set) that
	// `whoami --linked-identities` shows.
	ServiceAuth: {
		scope:          "openid profile email " + core.Scopes.AuthViewIdentitySet,
		resourceServer: "auth.globus.org",
		niceName:       "Globus Auth",
	},
	ServiceTransfer: {
		scope:          transferAllScope,
		resourceServer: "transfer.api.globus.org",
		niceName:       "Globus Transfer",
	},
	ServiceGroups: {
		scope:          "urn:globus:auth:scope:groups.api.globus.org:all",
		resourceServer: "groups.api.globus.org",
		niceName:       "Globus Groups",
	},
	ServiceSearch: {
		scope:          "urn:globus:auth:scope:search.api.globus.org:all",
		resourceServer: "search.api.globus.org",
		niceName:       "Globus Search",
	},
	ServiceFlows: {
		scope:          "https://auth.globus.org/scopes/eec9b274-0c81-4334-bdc2-54e90e689b9a/all",
		resourceServer: "flows.globus.org",
		niceName:       "Globus Flows",
	},
	ServiceCompute: {
		scope:          "https://auth.globus.org/scopes/facd7ccc-c5f4-42aa-916b-a0e270e2c2a9/all",
		resourceServer: "funcx_service",
		niceName:       "Globus Compute",
	},
	// Python's TIMER_SCOPE_WITH_DEPENDENCIES: the Timers scope with a
	// dependent Transfer scope, so a timer can run transfers. Globus Auth
	// grants the token the Timers scope string alone (see
	// hasLoginScopes).
	ServiceTimers: {
		scope:          timerScope + "[" + transferAllScope + "]",
		resourceServer: "524230d7-ea86-4a52-8312-86065a9e0417",
		niceName:       "Globus Timers",
	},
}

// DefaultLoginServices is the set a plain `globus login` requests: every
// service, in the order of the Python CLI's CLI_SCOPE_REQUIREMENTS (Auth,
// Transfer, Groups, Search, Timers, Flows), then this CLI's Compute.
var DefaultLoginServices = []Service{
	ServiceAuth, ServiceTransfer, ServiceGroups, ServiceSearch,
	ServiceTimers, ServiceFlows, ServiceCompute,
}

// ServiceByName maps a service name (the registry key, e.g. "transfer",
// "timers") to its Service. Used to resolve `login --scopes` entries.
func ServiceByName(name string) (Service, bool) {
	svc := Service(name)
	if _, ok := registry[svc]; ok {
		return svc, true
	}
	return "", false
}

// ResourceServer returns the resource-server identifier for a service.
func ResourceServer(s Service) (string, bool) {
	info, ok := registry[s]
	return info.resourceServer, ok
}

// Scope returns the login scope for a service.
func Scope(s Service) (string, bool) {
	info, ok := registry[s]
	return info.scope, ok
}

// serviceOf returns the service whose tokens are stored under
// resourceServer.
func serviceOf(resourceServer string) (Service, bool) {
	for svc, info := range registry {
		if info.resourceServer == resourceServer {
			return svc, true
		}
	}
	return "", false
}

// tokenStoragePath returns the per-profile token file path
// (~/.globus-cli/tokens/<profile>.json).
func tokenStoragePath(profile string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	if profile == "" {
		profile = "default"
	}
	dir := filepath.Join(home, ".globus-cli", "tokens")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("cannot create tokens directory: %w", err)
	}
	return filepath.Join(dir, profile+".json"), nil
}

// Profiles returns the names of the CLI profiles that have stored login tokens
// (a ~/.globus-cli/tokens/<profile>.json file holding at least one token),
// sorted by name. Token files that are empty or cannot be parsed are skipped;
// opening a profile's storage creates an empty file, so a file alone does not
// mean the profile was ever logged in. A missing tokens directory yields no
// profiles.
func Profiles() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("cannot determine home directory: %w", err)
	}
	entries, err := os.ReadDir(filepath.Join(home, ".globus-cli", "tokens"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read tokens directory: %w", err)
	}
	var profiles []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || name == "" || !e.Type().IsRegular() {
			continue
		}
		if tokens, err := AllTokens(name); err == nil && len(tokens) > 0 {
			profiles = append(profiles, name)
		}
	}
	sort.Strings(profiles)
	return profiles, nil
}

// Authorizer returns an authorizer for a service's resource server from the
// stored tokens of the given profile. It refreshes the access token, when it
// is about to expire, as the client the tokens were issued to (see
// IssuingClient; clientID and clientSecret are the configured client) and
// stores the result. If no token is stored, or the stored token was not
// granted every login scope of the service, the error is the Python CLI's
// MissingLoginError (see MissingLogin), as its requires_login check reports
// it. The check reads only the token store.
func Authorizer(ctx context.Context, profile, clientID, clientSecret string, svc Service) (core.Authorizer, error) {
	td, err := TokenFor(profile, svc)
	if err != nil {
		return nil, err
	}
	if !hasLoginScopes(td, svc) {
		return nil, MissingLogin(registry[svc].resourceServer)
	}
	return tokenAuthorizer(profile, LoginNamespace, td, clientID, clientSecret)
}

// ClientConfig builds a v4 SDK *core.Config authorized for the given service
// from the stored tokens of the profile. Pass the result straight to a service
// package's NewClient(ctx, cfg), e.g.:
//
//	cfg, err := globusauth.ClientConfig(ctx, profile, clientID, secret, globusauth.ServiceTransfer)
//	client, err := transfer.NewClient(ctx, cfg)
//
// The returned config carries the auto-refreshing per-resource-server
// authorizer and the service's scope, so every migrated command constructs its
// client the same way.
func ClientConfig(ctx context.Context, profile, clientID, clientSecret string, svc Service) (*core.Config, error) {
	authz, err := Authorizer(ctx, profile, clientID, clientSecret, svc)
	if err != nil {
		return nil, err
	}
	cfg := &core.Config{Authorizer: authz}
	if scope, ok := Scope(svc); ok {
		cfg.Scopes = []string{scope}
	}
	return cfg, nil
}

// Store opens the profile's raw JSON token storage for the login namespace.
// Callers that need direct access to stored tokens (to display, revoke, or
// delete them) use this rather than going through an authorizer.
func Store(profile string) (*tokenstorage.JSONTokenStorage, error) {
	return NamespaceStore(profile, LoginNamespace)
}

// TokenFor returns the stored token data for a service's resource server. If
// none is stored, the error is the Python CLI's MissingLoginError (see
// MissingLogin).
func TokenFor(profile string, svc Service) (*tokenstorage.TokenData, error) {
	info, ok := registry[svc]
	if !ok {
		return nil, fmt.Errorf("unknown service %q", svc)
	}
	store, err := Store(profile)
	if err != nil {
		return nil, err
	}
	data, err := store.Get(info.resourceServer)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, MissingLogin(info.resourceServer)
	}
	return data, nil
}

// HasLogin reports whether the profile has a stored token for every service
// and each token was granted all of that service's login scopes, as the Python
// CLI's LoginManager.has_login checks. A token from before a login scope was
// added (such as view_identity_set) does not count, so `login` runs again.
func HasLogin(profile string, services ...Service) bool {
	for _, svc := range services {
		td, err := TokenFor(profile, svc)
		if err != nil || !hasLoginScopes(td, svc) {
			return false
		}
	}
	return true
}

// hasLoginScopes reports whether td was granted every login scope of svc,
// as the Python CLI's _tokens_meet_static_requirements checks (see
// grantedScopes).
func hasLoginScopes(td *tokenstorage.TokenData, svc Service) bool {
	return grantedScopes(td.Scope, registry[svc].scope)
}

// grantedScopes reports whether a token granted tokenScope has every scope
// of required, compared by scope string, as Python's has_login compares
// them: a required scope's dependencies (Timers' "...timer[...transfer...]")
// are consents, which Globus Auth does not list in the token's scope, so
// only its scope string ("...timer") must be there. Each scope of
// tokenScope is taken by its scope string too, so one stored with its
// dependencies counts.
func grantedScopes(tokenScope, required string) bool {
	granted := scopeStrings(tokenScope)
	for _, scope := range scopeStrings(required) {
		if !slices.Contains(granted, scope) {
			return false
		}
	}
	return true
}

// splitScopes splits a scope string into the scopes it names, as
// globus-sdk's ScopeParser reads it: separated by whitespace outside
// brackets, each with its dependencies, in brackets, after it.
func splitScopes(s string) []string {
	var scopes []string
	depth, start := 0, -1
	for i, r := range s {
		switch {
		case r == '[':
			depth++
		case r == ']' && depth > 0:
			depth--
		case unicode.IsSpace(r) && depth == 0:
			if start >= 0 {
				scopes = append(scopes, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		scopes = append(scopes, s[start:])
	}
	return scopes
}

// scopeStrings returns the scope string of each scope s names (see
// splitScopes): the scope without its "*" (optional) marker and
// dependencies, as globus-sdk's Scope.scope_string.
func scopeStrings(s string) []string {
	scopes := splitScopes(s)
	for i, scope := range scopes {
		scopes[i] = rootScope(scope)
	}
	return scopes
}

// LoginScopes returns the scopes a login requests for svc, each with its
// dependencies (see splitScopes), or nil for an unknown service.
func LoginScopes(svc Service) []string {
	return splitScopes(registry[svc].scope)
}

// AllTokens returns every stored token (one per resource server) for a profile.
func AllTokens(profile string) ([]*tokenstorage.TokenData, error) {
	store, err := Store(profile)
	if err != nil {
		return nil, err
	}
	return store.GetAll()
}

// AuthClientConfig builds a *core.Config for the Auth service, minted from the
// profile's stored auth token. Convenience wrapper over ClientConfig with
// ServiceAuth.
func AuthClientConfig(ctx context.Context, profile, clientID, clientSecret string) (*core.Config, error) {
	return ClientConfig(ctx, profile, clientID, clientSecret, ServiceAuth)
}

// StoredToken is a minimal view of an OAuth2 token response for one resource
// server, used by StoreTokens to persist tokens obtained outside the
// interactive login flows (e.g. the device-code flow).
type StoredToken struct {
	ResourceServer string
	AccessToken    string
	RefreshToken   string
	Scope          string
	ExpiresIn      int
	TokenType      string
}

// StoreTokens persists a set of per-resource-server tokens into the profile's
// store, so subsequent commands (which read the store via ClientConfig) find
// them. ExpiresIn is converted to an absolute expiry using the provided now.
func StoreTokens(profile string, now time.Time, tokens ...StoredToken) error {
	store, err := Store(profile)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		if t.ResourceServer == "" || t.AccessToken == "" {
			continue
		}
		if err := store.Store(&tokenstorage.TokenData{
			ResourceServer: t.ResourceServer,
			Scope:          t.Scope,
			AccessToken:    t.AccessToken,
			RefreshToken:   t.RefreshToken,
			ExpiresAt:      now.Add(time.Duration(t.ExpiresIn) * time.Second),
			TokenType:      t.TokenType,
		}); err != nil {
			return err
		}
	}
	return nil
}

// ScopedSessionConsentConfig re-drives a consent for a single (resourceServer,
// scope) pair under a caller-chosen namespace, forcing step-up authentication
// with the given session-enforcement parameters (e.g. session_required_policies
// returned by a 403), then stores the resulting token in that namespace and
// returns a *core.Config authorized with it.
//
// Unlike ScopedClientConfigWithNamespace (which only escalates consent when no
// token is stored), this always runs the login flow — it is meant to be called
// after an operation fails with a session-policy requirement, so the fresh
// token carries the required policies in session. The token is stored in the
// SAME namespace the scoped config reads from, so the retried operation picks
// it up. Like every interactive login, the flow runs as the client a login
// runs as (see LoginClient), which the token's refreshes then use.
func ScopedSessionConsentConfig(ctx context.Context, profile, clientID, clientSecret, resourceServer, scope, namespace string, sp *SessionParams) (*core.Config, error) {
	if _, err := interactiveLogin(ctx, profile, clientID, clientSecret, namespace, []string{scope}, sp); err != nil {
		return nil, fmt.Errorf("consent login failed: %w", err)
	}
	return scopedConfigAfterConsent(profile, clientID, clientSecret, resourceServer, scope, namespace)
}

// scopedConfig returns a *core.Config authorized with the profile's stored
// token for resourceServer in namespace. found is false, with no error, if
// none is stored.
func scopedConfig(profile, clientID, clientSecret, resourceServer, scope, namespace string) (cfg *core.Config, found bool, err error) {
	store, err := NamespaceStore(profile, namespace)
	if err != nil {
		return nil, false, err
	}
	td, err := store.Get(resourceServer)
	if err != nil {
		return nil, false, fmt.Errorf("token storage error: %w", err)
	}
	if td == nil {
		return nil, false, nil
	}
	authz, err := tokenAuthorizer(profile, namespace, td, clientID, clientSecret)
	if err != nil {
		return nil, true, err
	}
	return &core.Config{Authorizer: authz, Scopes: []string{scope}}, true, nil
}

// scopedConfigAfterConsent is scopedConfig after a consent login, when a
// token must be stored.
func scopedConfigAfterConsent(profile, clientID, clientSecret, resourceServer, scope, namespace string) (*core.Config, error) {
	cfg, found, err := scopedConfig(profile, clientID, clientSecret, resourceServer, scope, namespace)
	if err == nil && !found {
		err = fmt.Errorf("no token after consent for %q", resourceServer)
	}
	return cfg, err
}

// ScopedClientConfigWithNamespace returns a *core.Config authorized for a
// dynamic (resourceServer, scope) pair from the profile's stored tokens in
// namespace — used for the Go-only commands' consents, such as a project's
// manage_projects or a collection's https scope. (The GCS and flow
// consents of `globus login --gcs` and `--flow` are read with GCSConfig and
// FlowConfig instead.) If no token is stored for that resource server and
// allowConsent is true, it runs a consent login (the paste-code flow) to
// obtain one; otherwise it returns an error advising the user to run the
// login.
//
// The namespace matters when a dynamic scope shares a resource server with
// the standard login token (e.g. the auth.globus.org manage_projects scope
// vs the login's openid/profile/email token): a distinct namespace keeps
// them from overwriting each other and from authorizing with the wrong
// token. The consent login runs as the client a login runs as (see
// LoginClient), and the token refreshes as the client it was issued to
// (see IssuingClient).
func ScopedClientConfigWithNamespace(ctx context.Context, profile, clientID, clientSecret, resourceServer, scope, namespace string, allowConsent bool) (*core.Config, error) {
	cfg, found, err := scopedConfig(profile, clientID, clientSecret, resourceServer, scope, namespace)
	if err != nil || found {
		return cfg, err
	}
	if !allowConsent {
		return nil, fmt.Errorf("no token for resource server %q (run 'globus login' or retry with consent)", resourceServer)
	}
	// No stored token for this resource server: escalate consent.
	if _, lerr := interactiveLogin(ctx, profile, clientID, clientSecret, namespace, []string{scope}, nil); lerr != nil {
		return nil, fmt.Errorf("consent login failed: %w\n\n"+
			"If the browser rejected the request with \"Invalid client_id\" or "+
			"\"PKCE code_challenge required\", the configured client cannot complete "+
			"this consent. Set a native/public client registered for the "+
			"https://auth.globus.org/v2/web/auth-code redirect via GLOBUS_CLIENT_ID "+
			"or your profile config.", lerr)
	}
	return scopedConfigAfterConsent(profile, clientID, clientSecret, resourceServer, scope, namespace)
}
