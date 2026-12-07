// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/authorizers"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// TemplatedClientName is the name given to the native app instance the CLI
// creates for a profile. Python globus-cli uses the same fixed name.
const TemplatedClientName = "Globus CLI"

// templatedClientRecord is the on-disk form of a profile's templated client
// (~/.globus-cli/clients/<profile>.json). TemplateID records the native
// client the instance was created from, so a change of GLOBUS_CLIENT_ID makes
// a new instance instead of reusing one with a different parent. Issued
// lists, by token namespace, the resource servers whose stored tokens a
// login through the instance was issued (see IssuingClient).
type templatedClientRecord struct {
	ClientID     string              `json:"client_id"`
	ClientSecret string              `json:"client_secret"`
	TemplateID   string              `json:"template_id"`
	Issued       map[string][]string `json:"issued,omitempty"`
}

// templatedClientPath returns the profile's templated-client file,
// ~/.globus-cli/clients/<profile>.json. It is deliberately outside the tokens
// directory, which Profiles scans for profile names. The directory is not
// created here.
func templatedClientPath(profile string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	if profile == "" {
		profile = "default"
	}
	if profile == "." || profile == ".." || strings.ContainsAny(profile, `/\`) {
		return "", fmt.Errorf("invalid profile name %q", profile)
	}
	return filepath.Join(home, ".globus-cli", "clients", profile+".json"), nil
}

// loadTemplatedClient reads the profile's stored templated client. It returns
// nil, with no error, when none is stored or the file does not hold a usable
// credential (which is then replaced on the next save).
func loadTemplatedClient(profile string) (*templatedClientRecord, error) {
	path, err := templatedClientPath(profile)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read templated client data: %w", err)
	}
	var rec templatedClientRecord
	if err := json.Unmarshal(raw, &rec); err != nil || rec.ClientID == "" || rec.ClientSecret == "" {
		return nil, nil
	}
	return &rec, nil
}

// saveTemplatedClient writes the profile's templated client atomically: the
// data goes to a temporary file in the same directory, created with mode 0600
// (the directory with 0700), which is then renamed over the target.
func saveTemplatedClient(profile string, rec *templatedClientRecord) error {
	path, err := templatedClientPath(profile)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create templated client directory: %w", err)
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot encode templated client data: %w", err)
	}
	// os.CreateTemp creates the file with mode 0600.
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("cannot write templated client data: %w", err)
	}
	tmp := f.Name()
	_, werr := f.Write(append(data, '\n'))
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot write templated client data: %w", werr)
	}
	return nil
}

// RemoveTemplatedClient forgets the profile's templated client by removing its
// stored credential, without contacting Globus Auth. Nothing stored is not an
// error.
func RemoveTemplatedClient(profile string) error {
	path, err := templatedClientPath(profile)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot remove templated client data: %w", err)
	}
	return nil
}

// authV2URL is the Globus Auth v2 API base URL, from AuthBaseURL.
func authV2URL() string { return strings.TrimRight(AuthBaseURL, "/") + "/v2" }

// singleAttempt returns an Auth client config that makes one attempt per
// request, for calls that should not be repeated: creating a client, and
// deleting one, which a repeat would report as a failure.
func singleAttempt() *core.Config {
	return &core.Config{BaseURL: authV2URL(), HTTPClient: authHTTPClient, RetryConfig: &core.RetryConfig{}}
}

// createTemplatedClient creates a native app instance of templateID named
// TemplatedClientName (POST /v2/api/clients, sent by the template as a native
// app, without credentials) and returns its credential.
func createTemplatedClient(ctx context.Context, templateID string) (*templatedClientRecord, error) {
	native, err := auth.NewNativeAppClient(ctx, templateID, singleAttempt())
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	defer native.Close()
	inst, err := native.CreateNativeAppInstanceWithCredential(ctx, templateID, TemplatedClientName)
	if err != nil {
		return nil, fmt.Errorf("cannot create the CLI's templated client from client %s: %w", templateID, err)
	}
	cred := inst.Credential
	if cred == nil || cred.Client == "" || cred.Secret == nil || *cred.Secret == "" {
		return nil, fmt.Errorf("cannot create the CLI's templated client from client %s: Globus Auth returned no client credential", templateID)
	}
	return &templatedClientRecord{ClientID: cred.Client, ClientSecret: *cred.Secret, TemplateID: templateID}, nil
}

// templatedClient returns the profile's templated client for templateID,
// creating and storing one if none is stored or the stored one was made from
// another template. created reports whether it was just created.
func templatedClient(ctx context.Context, profile, templateID string) (rec *templatedClientRecord, created bool, err error) {
	if templateID == "" {
		templateID = DefaultClientID
	}
	rec, err = loadTemplatedClient(profile)
	if err != nil {
		return nil, false, err
	}
	if rec != nil && rec.TemplateID == templateID {
		return rec, false, nil
	}
	rec, err = createTemplatedClient(ctx, templateID)
	if err != nil {
		return nil, false, err
	}
	if err := saveTemplatedClient(profile, rec); err != nil {
		// Unsaved, the new instance could never be used or deleted again.
		_ = deleteClientAsItself(ctx, rec.ClientID, rec.ClientSecret)
		return nil, false, err
	}
	return rec, true, nil
}

// TemplatedClient returns the ID and secret of the profile's templated
// client: a confidential client that Globus Auth creates as an instance of the
// native client templateID (DefaultClientID if empty), as Python globus-cli
// does for the confidential-client calls a native client cannot make, such as
// token introspection. The credential is created on first use and stored per
// profile in ~/.globus-cli/clients/<profile>.json (mode 0600). A stored
// client created from a different template is replaced by a new one.
func TemplatedClient(ctx context.Context, profile, templateID string) (id, secret string, err error) {
	rec, _, err := templatedClient(ctx, profile, templateID)
	if err != nil {
		return "", "", err
	}
	return rec.ClientID, rec.ClientSecret, nil
}

// deleteClientAsItself deletes client id at Globus Auth, authenticated as that
// client with HTTP Basic auth.
func deleteClientAsItself(ctx context.Context, id, secret string) error {
	cfg := singleAttempt()
	cfg.Authorizer = authorizers.NewBasicAuthAuthorizer(id, secret)
	client, err := auth.NewClient(ctx, cfg)
	if err != nil {
		return fmt.Errorf("failed to create auth client: %w", err)
	}
	defer client.Close()
	if err := client.DeleteClient(ctx, id); err != nil {
		var netErr *core.NetworkError
		if errors.As(err, &netErr) {
			return &NetworkError{Err: err}
		}
		return err
	}
	return nil
}

// DeleteTemplatedClient deletes the profile's templated client at Globus Auth
// (DELETE /v2/api/clients/{id}, authenticated as the client itself), then
// removes its stored credential. It returns the deleted client's ID, or ""
// if none is stored, in which case it does nothing. If Auth does not delete
// the client, the credential stays stored (so the deletion can be retried)
// and the error is returned with the client's ID; RemoveTemplatedClient
// forgets it regardless.
func DeleteTemplatedClient(ctx context.Context, profile string) (id string, err error) {
	rec, err := loadTemplatedClient(profile)
	if err != nil || rec == nil {
		return "", err
	}
	if err := deleteClientAsItself(ctx, rec.ClientID, rec.ClientSecret); err != nil {
		return rec.ClientID, fmt.Errorf("cannot delete the CLI's templated client %s: %w", rec.ClientID, err)
	}
	return rec.ClientID, RemoveTemplatedClient(profile)
}

// isClientRejected reports whether err is Globus Auth rejecting the client's
// credentials (HTTP 401, OAuth "invalid_client").
func isClientRejected(err error) bool {
	var apiErr *core.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized
}

// introspectAs introspects token authenticated as client id with Basic auth.
func introspectAs(ctx context.Context, id, secret, token string, opts *auth.IntrospectOptions) (*auth.TokenIntrospection, error) {
	client, err := auth.NewClient(ctx, &core.Config{
		BaseURL:    authV2URL(),
		Authorizer: authorizers.NewBasicAuthAuthorizer(id, secret),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}
	defer client.Close()
	return client.IntrospectToken(ctx, token, opts)
}

// errNotIntrospectable returns the MissingLoginError for a login whose
// tokens were issued to a native client: Globus Auth lets only the confidential
// client a token was issued to introspect it, so the user must log in
// again, through the templated client.
func errNotIntrospectable() error {
	return errhooks.NewMissingLoginError(
		"Your login cannot be introspected: its tokens were issued to the CLI's native client. "+
			"Log in again to enable introspection.",
		"globus login")
}

// errInactiveToken returns the MissingLoginError for a token that Globus
// Auth introspects as not active: revoked, expired, or issued to another
// client. A plain `globus login` would keep the stored login, hence
// --force.
func errInactiveToken(resourceServer string) error {
	name := resourceServer
	if svc, ok := serviceOf(resourceServer); ok {
		name = registry[svc].niceName
	}
	return errhooks.NewMissingLoginError(
		fmt.Sprintf("Globus Auth reports that your %s token is not active.", name),
		"globus login --force")
}

// IntrospectLogin introspects the profile's stored login token for svc at
// Globus Auth (POST /v2/oauth2/token/introspect) as the client it was
// issued to (see IssuingClient), which must be a confidential client: the
// profile's templated client after a login through it, or the configured
// client if clientSecret is set. As Python's session show does, it first
// refreshes the access token if it has expired.
//
// The errors are MissingLoginErrors (see errhooks) for: no stored login; a
// token issued to a native client (a login from before the CLI logged in
// through its templated client), with no request made; a templated client
// that Auth rejects while refreshing; and a token Auth reports as not
// active, which is never returned as an empty result. If Auth rejects the
// templated client (HTTP 401) while introspecting, IntrospectLogin forgets
// it, creates a new one and tries once more.
func IntrospectLogin(ctx context.Context, profile, clientID, clientSecret string, svc Service, opts *auth.IntrospectOptions) (*auth.TokenIntrospection, error) {
	if clientID == "" {
		clientID = DefaultClientID
	}
	td, err := TokenFor(profile, svc)
	if err != nil {
		return nil, err
	}
	issuer, err := IssuingClient(profile, LoginNamespace, td.ResourceServer, clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	if issuer.Secret == "" {
		return nil, errNotIntrospectable()
	}

	// Refresh an expired access token first, as the issuing client.
	authz, err := tokenAuthorizer(profile, LoginNamespace, td, clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	header, err := authz.GetAuthorizationHeader(ctx)
	if err != nil {
		return nil, err
	}
	token := strings.TrimPrefix(header, "Bearer ")

	res, err := introspectAs(ctx, issuer.ID, issuer.Secret, token, opts)
	if err != nil && issuer.Templated && isClientRejected(err) {
		// Auth no longer accepts the stored instance: replace it and retry
		// once.
		if err := forgetRejectedClient(profile, issuer.ID); err != nil {
			return nil, err
		}
		rec, _, err := templatedClient(ctx, profile, clientID)
		if err != nil {
			return nil, err
		}
		res, err = introspectAs(ctx, rec.ClientID, rec.ClientSecret, token, opts)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if !res.Active {
		return nil, errInactiveToken(td.ResourceServer)
	}
	return res, nil
}
