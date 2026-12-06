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
)

// TemplatedClientName is the name given to the native app instance the CLI
// creates for a profile. Python globus-cli uses the same fixed name.
const TemplatedClientName = "Globus CLI"

// templatedClientRecord is the on-disk form of a profile's templated client
// (~/.globus-cli/clients/<profile>.json). TemplateID records the native
// client the instance was created from, so a change of GLOBUS_CLIENT_ID makes
// a new instance instead of reusing one with a different parent.
type templatedClientRecord struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	TemplateID   string `json:"template_id"`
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

// IntrospectToken introspects token at Globus Auth
// (POST /v2/oauth2/token/introspect). Introspection must be authenticated by
// a confidential client: with a clientSecret, the request authenticates as
// clientID, as before; without one, it authenticates as the profile's
// templated client (see TemplatedClient), made from clientID as the template
// and created on first use. If Auth rejects a stored templated client with
// HTTP 401 (for example, Globus deleted an unused instance), IntrospectToken
// forgets it, creates a new one and tries once more.
func IntrospectToken(ctx context.Context, profile, clientID, clientSecret, token string, opts *auth.IntrospectOptions) (*auth.TokenIntrospection, error) {
	if clientID == "" {
		clientID = DefaultClientID
	}
	if clientSecret != "" {
		return introspectAs(ctx, clientID, clientSecret, token, opts)
	}

	rec, created, err := templatedClient(ctx, profile, clientID)
	if err != nil {
		return nil, err
	}
	res, err := introspectAs(ctx, rec.ClientID, rec.ClientSecret, token, opts)
	if err == nil || created || !isClientRejected(err) {
		return res, err
	}

	// Auth no longer accepts the stored instance: replace it and retry once.
	if err := RemoveTemplatedClient(profile); err != nil {
		return nil, err
	}
	if rec, _, err = templatedClient(ctx, profile, clientID); err != nil {
		return nil, err
	}
	return introspectAs(ctx, rec.ClientID, rec.ClientSecret, token, opts)
}
