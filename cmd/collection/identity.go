// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/identity"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// identityNames renders identities for text output as the Python CLI's
// IdentityIDFormatter and PrincipalURNFormatter do (see identity.Names):
// identity IDs become usernames, looked up lazily and in batches in Globus
// Auth. Other output formats print the service document (or the raw
// values), so for them nothing is looked up.
//
// A failed lookup (no Auth login, or an Auth error) fails the command, as in
// Python: Err returns it, and no more lookups are made.
type identityNames struct {
	*identity.Names
}

// newIdentityNames returns the identity renderer for cmd's output, which
// looks identities up only for text output.
func newIdentityNames(ctx context.Context, cmd *cobra.Command) *identityNames {
	enabled := formatter(cmd).Format == output.FormatText
	client := func(ctx context.Context) (*auth.Client, error) { return getAuthClient(ctx) }
	return &identityNames{identity.NewNames(ctx, enabled, client)}
}

// add queues identity IDs for lookup. Values that are not UUIDs are never
// looked up (they are rendered as is).
func (n *identityNames) add(ids ...string) { n.Add(ids...) }

// addPrincipals queues the identity IDs of identity URNs for lookup.
func (n *identityNames) addPrincipals(urns ...string) { n.AddPrincipals(urns...) }

// username renders an identity ID (IdentityIDFormatter): its username, or the
// ID itself when Auth does not know it.
func (n *identityNames) username(id string) string { return n.Username(id) }

// principal renders a principal URN (PrincipalURNFormatter): an identity URN
// as the identity's username (or its bare ID when Auth does not know it), a
// group URN as "Globus Group (ID)", and anything else as is.
func (n *identityNames) principal(urn string) string { return n.Principal(urn) }
