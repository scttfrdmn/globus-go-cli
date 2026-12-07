// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"fmt"
	"slices"
)

// LoginNamespace is the token-storage namespace of the login tokens, the
// ones `login`, `session update` and `session consent` store. Scoped
// consents use namespaces of their own.
const LoginNamespace = "globus-cli"

// Client is a Globus Auth OAuth2 client the CLI acts as: the one an
// interactive login runs as (see LoginClient), or the one a stored token
// was issued to (see IssuingClient), which must refresh, revoke and
// introspect it.
type Client struct {
	// ID is the client ID.
	ID string
	// Secret is the client secret, empty for a native client.
	Secret string
	// Templated reports whether the client is the profile's templated
	// client (see TemplatedClient).
	Templated bool
}

// LoginClient returns the client an interactive login for the profile runs
// as, so the client Globus Auth issues its tokens to. With a clientSecret,
// that is the configured client clientID. Without one, it is, as in Python
// globus-cli, the profile's templated client, an instance of the native
// client clientID (DefaultClientID if empty), which is created and stored
// on first use (see TemplatedClient).
func LoginClient(ctx context.Context, profile, clientID, clientSecret string) (Client, error) {
	if clientID == "" {
		clientID = DefaultClientID
	}
	if clientSecret != "" {
		return Client{ID: clientID, Secret: clientSecret}, nil
	}
	rec, _, err := templatedClient(ctx, profile, clientID)
	if err != nil {
		return Client{}, err
	}
	return rec.client(), nil
}

// IssuingClient returns the client that Globus Auth issued the profile's
// stored token for resourceServer, in token namespace, to: the profile's
// templated client if a login through it stored the token, and otherwise
// the configured client clientID (DefaultClientID if empty) with
// clientSecret. Every refresh, revocation and introspection of a stored
// token authenticates as this client.
//
// The profile's templated-client record lists, by namespace, the resource
// servers whose stored tokens a login through it issued (see
// recordIssuer). A token not listed there, such as one from a login made
// as the native client before the CLI logged in through its templated
// client, is the configured client's.
func IssuingClient(profile, namespace, resourceServer, clientID, clientSecret string) (Client, error) {
	if clientID == "" {
		clientID = DefaultClientID
	}
	rec, err := loadTemplatedClient(profile)
	if err != nil {
		return Client{}, err
	}
	if rec != nil && rec.issued(namespace, resourceServer) {
		return rec.client(), nil
	}
	return Client{ID: clientID, Secret: clientSecret}, nil
}

// HasReusableLogin reports whether `login` may keep the profile's stored
// login for services: HasLogin holds and, with no clientSecret configured,
// every service's token was issued to the profile's templated client. A
// login made as the native client, before the CLI logged in through its
// templated client, does not count, so `login` runs again, as Python's
// has_login (which validates the tokens as the templated client) decides.
func HasReusableLogin(profile, clientSecret string, services ...Service) bool {
	if !HasLogin(profile, services...) {
		return false
	}
	if clientSecret != "" {
		return true
	}
	rec, err := loadTemplatedClient(profile)
	if err != nil || rec == nil {
		return false
	}
	for _, svc := range services {
		if !rec.issued(LoginNamespace, registry[svc].resourceServer) {
			return false
		}
	}
	return true
}

// client returns the record's client.
func (r *templatedClientRecord) client() Client {
	return Client{ID: r.ClientID, Secret: r.ClientSecret, Templated: true}
}

// issued reports whether the record lists the token for resourceServer in
// namespace as issued to its client.
func (r *templatedClientRecord) issued(namespace, resourceServer string) bool {
	return slices.Contains(r.Issued[namespace], resourceServer)
}

// setIssued lists (or, if !on, unlists) the token for resourceServer in
// namespace as issued to the record's client, and reports whether that
// changed the record.
func (r *templatedClientRecord) setIssued(namespace, resourceServer string, on bool) bool {
	if r.issued(namespace, resourceServer) == on {
		return false
	}
	list := r.Issued[namespace]
	if on {
		if r.Issued == nil {
			r.Issued = map[string][]string{}
		}
		list = append(list, resourceServer)
		slices.Sort(list)
		r.Issued[namespace] = list
		return true
	}
	list = slices.DeleteFunc(slices.Clone(list), func(rs string) bool { return rs == resourceServer })
	if len(list) == 0 {
		delete(r.Issued, namespace)
	} else {
		r.Issued[namespace] = list
	}
	return true
}

// recordIssuer records that Globus Auth issued the profile's stored tokens
// for resourceServers, in namespace, to issuer: in the profile's
// templated-client record, they are listed as its client's if issuer is
// that client, and unlisted otherwise.
func recordIssuer(profile, namespace string, issuer Client, resourceServers []string) error {
	rec, err := loadTemplatedClient(profile)
	if err != nil {
		return err
	}
	if rec == nil {
		if issuer.Templated {
			return fmt.Errorf("cannot record the tokens issued to the CLI's templated client %s: its credentials are no longer stored", issuer.ID)
		}
		return nil
	}
	ours := issuer.Templated && issuer.ID == rec.ClientID
	changed := false
	for _, rs := range resourceServers {
		if rec.setIssued(namespace, rs, ours) {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return saveTemplatedClient(profile, rec)
}

// RemoveStoredToken removes the profile's stored token for resourceServer
// in namespace, and the record of the client it was issued to. It does not
// revoke the token.
func RemoveStoredToken(profile, namespace, resourceServer string) error {
	store, err := NamespaceStore(profile, namespace)
	if err != nil {
		return err
	}
	if err := store.Remove(resourceServer); err != nil {
		return fmt.Errorf("failed to remove stored tokens for %s: %w", resourceServer, err)
	}
	return recordIssuer(profile, namespace, Client{}, []string{resourceServer})
}

// forgetRejectedClient removes the profile's templated-client record if it
// still holds client id, which Globus Auth has rejected: the tokens issued
// to it are then the configured client's, and the next login creates a new
// templated client.
func forgetRejectedClient(profile, id string) error {
	rec, err := loadTemplatedClient(profile)
	if err != nil {
		return err
	}
	if rec == nil || rec.ClientID != id {
		return nil
	}
	return RemoveTemplatedClient(profile)
}
