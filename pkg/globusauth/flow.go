// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/authorizers"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/login"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// authCodeRedirectPath is the path, on Globus Auth, of the page that shows
// the user the authorization code to paste into the CLI. Python globus-cli
// redirects there (base_url + "v2/web/auth-code"); the templated client
// inherits it from its template's redirect URIs.
const authCodeRedirectPath = "/v2/web/auth-code"

// linkPrompt is what Python's do_link_auth_flow prints above the
// authorization URL.
const linkPrompt = "Please authenticate with Globus here"

// confidentialLoginFlow is Python globus-cli's do_link_auth_flow for its
// templated client (globus_sdk's GlobusAuthorizationCodeFlowManager): an
// authorization-code flow for a confidential client. The authorize URL
// carries no PKCE challenge, requests refresh tokens with
// access_type=offline, and forces a fresh login with prompt=login; the code
// is exchanged with HTTP Basic auth and only grant_type, code and
// redirect_uri in the body. It implements login.LoginFlowManager.
type confidentialLoginFlow struct {
	client Client
	in     io.Reader
	out    io.Writer
}

// RunLoginFlow prints the authorization URL, reads the code the user pastes
// and exchanges it for tokens.
func (f *confidentialLoginFlow) RunLoginFlow(ctx context.Context, params login.AuthParams) (*login.LoginResult, error) {
	redirectURI := strings.TrimRight(AuthBaseURL, "/") + authCodeRedirectPath
	accessType := "online"
	if params.RequestRefresh {
		accessType = "offline"
	}
	ac, err := auth.NewClient(ctx, &core.Config{
		BaseURL:    authV2URL(),
		Authorizer: authorizers.NewBasicAuthAuthorizer(f.client.ID, f.client.Secret),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	defer ac.Close()
	authorizeURL, err := ac.GetAuthorizationURL(&auth.AuthorizationURLOptions{
		ClientID:                    f.client.ID,
		RedirectURI:                 redirectURI,
		Scopes:                      params.Scopes,
		State:                       "_default",
		AccessType:                  accessType,
		Prompt:                      "login",
		SessionRequiredIdentities:   params.SessionRequiredIdentities,
		SessionRequiredSingleDomain: params.SessionRequiredSingleDomain,
		SessionRequiredPolicies:     params.SessionRequiredPolicies,
		SessionRequiredMFA:          params.SessionRequiredMFA,
		SessionMessage:              params.SessionMessage,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot build the authorization URL: %w", err)
	}

	rule := strings.Repeat("-", len(linkPrompt))
	fmt.Fprintf(f.out, "%s:\n%s\n%s\n%s\n\n", linkPrompt, rule, authorizeURL, rule)
	code, err := promptLine(f.in, f.out, "Enter the resulting Authorization Code here: ")
	if err != nil {
		return nil, err
	}

	tr, err := tokenGrant(ctx, f.client, url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {redirectURI},
	})
	if err != nil {
		return nil, fmt.Errorf("cannot exchange the authorization code for tokens: %w", err)
	}
	return &login.LoginResult{Tokens: tokenData(tr, time.Now())}, nil
}

// promptLine prints prompt and reads a line from in, asking again after an
// empty one, as click.prompt does. The line is returned trimmed.
func promptLine(in io.Reader, out io.Writer, prompt string) (string, error) {
	for {
		fmt.Fprint(out, prompt)
		line, err := readLine(in)
		if code := strings.TrimSpace(line); code != "" {
			return code, nil
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", errors.New("login: no authorization code provided")
			}
			return "", fmt.Errorf("login: read authorization code: %w", err)
		}
	}
}

// readLine reads from in up to and including the next newline, which it
// drops. It reads a byte at a time so that it consumes nothing past the
// line: a later login flow in the same command (such as a consent retried
// for a session policy) reads the next line.
func readLine(in io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return string(line), nil
			}
			line = append(line, b[0])
		}
		if err != nil {
			return string(line), err
		}
	}
}

// loginFlow returns the interactive login flow that runs as c: Python's
// confidential flow for the templated client, and for a configured client
// the SDK's command-line flow, as before.
func loginFlow(c Client) login.LoginFlowManager {
	if c.Templated {
		return &confidentialLoginFlow{client: c, in: os.Stdin, out: os.Stdout}
	}
	return login.NewCommandLineLoginFlowManager(c.ID, c.Secret, login.WithCLIAuthBaseURL(AuthBaseURL))
}

// interactiveLogin runs an interactive login for scopes, with the
// session-enforcement parameters sp (if any), as the client a login runs as
// (see LoginClient). It stores the tokens under namespace and records the
// client they were issued to, and returns the resource servers of the
// tokens stored.
func interactiveLogin(ctx context.Context, profile, clientID, clientSecret, namespace string, scopes []string, sp *SessionParams) ([]string, error) {
	c, tokens, err := runLoginFlow(ctx, profile, clientID, clientSecret, scopes, sp)
	if err != nil {
		return nil, err
	}
	return storeIssued(profile, namespace, c, tokens)
}

// runLoginFlow runs an interactive login for scopes, with the
// session-enforcement parameters sp (if any), as the client a login runs as
// (see LoginClient), and returns that client and the tokens Globus Auth
// issued to it, one per resource server. It stores nothing.
func runLoginFlow(ctx context.Context, profile, clientID, clientSecret string, scopes []string, sp *SessionParams) (Client, []*tokenstorage.TokenData, error) {
	c, err := LoginClient(ctx, profile, clientID, clientSecret)
	if err != nil {
		return Client{}, nil, err
	}
	params := login.AuthParams{Scopes: scopes, RequestRefresh: true}
	if sp != nil {
		params.SessionRequiredIdentities = sp.RequiredIdentities
		params.SessionRequiredSingleDomain = sp.RequiredSingleDomain
		params.SessionRequiredPolicies = sp.RequiredPolicies
		params.SessionRequiredMFA = sp.RequiredMFA
		params.SessionMessage = sp.Message
	}
	result, err := loginFlow(c).RunLoginFlow(ctx, params)
	if err != nil {
		return Client{}, nil, err
	}
	return c, result.Tokens, nil
}

// storeIssued stores tokens, which Globus Auth issued to issuer, under
// namespace, records their issuer (see recordIssuer), and returns their
// resource servers.
func storeIssued(profile, namespace string, issuer Client, tokens []*tokenstorage.TokenData) ([]string, error) {
	store, err := NamespaceStore(profile, namespace)
	if err != nil {
		return nil, err
	}
	stored := make([]string, 0, len(tokens))
	for _, td := range tokens {
		if err := store.Store(td); err != nil {
			return stored, fmt.Errorf("store token for %s: %w", td.ResourceServer, err)
		}
		stored = append(stored, td.ResourceServer)
	}
	if err := recordIssuer(profile, namespace, issuer, stored); err != nil {
		return stored, err
	}
	return stored, nil
}

// Login runs the interactive login of `globus login` for services (the
// DefaultLoginServices if none), as the client a login runs as (see
// LoginClient), and stores the tokens, one per resource server, in the
// profile's login namespace with a record of the client they were issued
// to.
func Login(ctx context.Context, profile, clientID, clientSecret string, services ...Service) error {
	return LoginWith(ctx, profile, clientID, clientSecret, services)
}

// LoginWith is Login with the dynamic requirements reqs too (`globus login
// --gcs` and `--flow`): one interactive login requests the services'
// scopes, then each requirement's scope, as Python's run_login_flow
// requests its static and then its nonstatic requirements. As in Python,
// every token is stored in the login namespace; a requirement's token is
// also stored in each other namespace it lists, so each command that reads
// it there finds it (see Requirement). Each namespace records the client
// the tokens were issued to.
func LoginWith(ctx context.Context, profile, clientID, clientSecret string, services []Service, reqs ...Requirement) error {
	if len(services) == 0 {
		services = DefaultLoginServices
	}
	var scopes []string
	add := func(s string) {
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	for _, svc := range services {
		info, ok := registry[svc]
		if !ok {
			return fmt.Errorf("unknown service %q", svc)
		}
		for _, s := range strings.Fields(info.scope) {
			add(s)
		}
	}
	for _, req := range reqs {
		add(req.Scope)
	}
	c, tokens, err := runLoginFlow(ctx, profile, clientID, clientSecret, scopes, nil)
	if err != nil {
		return err
	}
	if _, err := storeIssued(profile, LoginNamespace, c, tokens); err != nil {
		return err
	}
	for _, req := range reqs {
		i := slices.IndexFunc(tokens, func(td *tokenstorage.TokenData) bool { return td.ResourceServer == req.ResourceServer })
		if i < 0 {
			return fmt.Errorf("Globus Auth returned no token for %s, which %s was requested for", req.ResourceServer, req.Scope)
		}
		for _, ns := range req.Namespaces {
			if ns == LoginNamespace {
				continue
			}
			if _, err := storeIssued(profile, ns, c, tokens[i:i+1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// SessionLogin runs the interactive login for the given scopes and
// (optional) session-enforcement parameters, as the client a login runs as
// (see LoginClient), then stores the resulting tokens in the profile's
// login namespace with a record of the client they were issued to. It
// powers `session update` (force step-up re-auth via the session params)
// and `session consent` (grant a specific scope). Scopes must be
// non-empty. Returns the resource servers for which tokens were stored.
func SessionLogin(ctx context.Context, profile, clientID, clientSecret string, scopes []string, sp *SessionParams) ([]string, error) {
	if len(scopes) == 0 {
		return nil, fmt.Errorf("at least one scope is required")
	}
	return interactiveLogin(ctx, profile, clientID, clientSecret, LoginNamespace, scopes, sp)
}

// StoreIssuedTokens is StoreTokens for tokens obtained outside the
// interactive login flows (the device flow) that Globus Auth issued to
// issuer: it also records issuer as the client they were issued to.
func StoreIssuedTokens(profile string, issuer Client, now time.Time, tokens ...StoredToken) error {
	if err := StoreTokens(profile, now, tokens...); err != nil {
		return err
	}
	var stored []string
	for _, t := range tokens {
		if t.ResourceServer != "" && t.AccessToken != "" {
			stored = append(stored, t.ResourceServer)
		}
	}
	return recordIssuer(profile, LoginNamespace, issuer, stored)
}

// AuthClientAs returns a Globus Auth client authenticated as c with HTTP
// Basic auth, for the client-authenticated grants a login runs, such as the
// device flow.
func AuthClientAs(ctx context.Context, c Client) (*auth.Client, error) {
	client, err := auth.NewClient(ctx, &core.Config{
		BaseURL:    authV2URL(),
		Authorizer: authorizers.NewBasicAuthAuthorizer(c.ID, c.Secret),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	return client, nil
}
