// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// identityBatchSize is the most identity IDs one Auth lookup asks for, the
// default batch size of globus-sdk-python's IdentityMap.
const identityBatchSize = 100

// identityNames renders identities for text output as the Python CLI's
// IdentityIDFormatter and PrincipalURNFormatter do: identity IDs become
// usernames, looked up in Globus Auth as globus-sdk-python's IdentityMap
// does.
//
// Lookups are lazy and batched. IDs registered with add or addPrincipals are
// queued; the first username or principal call that needs an ID not looked
// up yet makes one GET /api/identities for it and up to 99 more queued IDs.
// An ID Auth does not return is rendered as is. Other output formats print
// the service document (or the raw values), so for them nothing is looked
// up.
//
// A failed lookup (no Auth login, or an Auth error) fails the command, as in
// Python: Err returns it, and no more lookups are made.
type identityNames struct {
	ctx     context.Context
	enabled bool
	// pending holds the queued IDs not yet looked up, in the order added.
	pending []string
	// queued holds every ID queued or looked up.
	queued map[string]bool
	// looked holds every ID looked up.
	looked map[string]bool
	// names maps the IDs Auth returned to their usernames.
	names map[string]string
	ac    *auth.Client
	err   error
}

// newIdentityNames returns the identity renderer for cmd's output, which
// looks identities up only for text output.
func newIdentityNames(ctx context.Context, cmd *cobra.Command) *identityNames {
	return &identityNames{
		ctx:     ctx,
		enabled: formatter(cmd).Format == output.FormatText,
		queued:  map[string]bool{},
		looked:  map[string]bool{},
		names:   map[string]string{},
	}
}

// add queues identity IDs for lookup. Values that are not UUIDs are never
// looked up (they are rendered as is).
func (n *identityNames) add(ids ...string) {
	if !n.enabled {
		return
	}
	for _, id := range ids {
		if isUUID(id) && !n.queued[id] {
			n.queued[id] = true
			n.pending = append(n.pending, id)
		}
	}
}

// addPrincipals queues the identity IDs of identity URNs for lookup.
func (n *identityNames) addPrincipals(urns ...string) {
	for _, urn := range urns {
		if id, ok := strings.CutPrefix(urn, identityURNPrefix); ok {
			n.add(id)
		}
	}
}

// username renders an identity ID (IdentityIDFormatter): its username, or the
// ID itself when Auth does not know it.
func (n *identityNames) username(id string) string {
	if !n.enabled || !isUUID(id) {
		return id
	}
	if !n.looked[id] {
		n.lookup(id)
	}
	if name, ok := n.names[id]; ok {
		return name
	}
	return id
}

// principal renders a principal URN (PrincipalURNFormatter): an identity URN
// as the identity's username (or its bare ID when Auth does not know it), a
// group URN as "Globus Group (ID)", and anything else as is.
func (n *identityNames) principal(urn string) string {
	if id, ok := strings.CutPrefix(urn, identityURNPrefix); ok {
		return n.username(id)
	}
	if id, ok := strings.CutPrefix(urn, groupURNPrefix); ok {
		return fmt.Sprintf("Globus Group (%s)", id)
	}
	return urn
}

// Err returns the error of a failed lookup, or nil.
func (n *identityNames) Err() error {
	if n.err != nil {
		return fmt.Errorf("failed to look up identities: %w", n.err)
	}
	return nil
}

// lookup asks Auth for id and up to identityBatchSize-1 more queued IDs, as
// IdentityMap's _fetch_batch_including does, and records the usernames it
// returns.
func (n *identityNames) lookup(id string) {
	n.queued[id] = true
	n.looked[id] = true
	batch := []string{id}
	rest := n.pending[:0]
	for _, p := range n.pending {
		switch {
		case n.looked[p]:
		case len(batch) < identityBatchSize:
			n.looked[p] = true
			batch = append(batch, p)
		default:
			rest = append(rest, p)
		}
	}
	n.pending = rest
	if n.err != nil {
		return
	}

	if n.ac == nil {
		ac, err := getAuthClient(n.ctx)
		if err != nil {
			n.err = err
			return
		}
		n.ac = ac
	}
	identities, err := n.ac.GetIdentities(n.ctx, &auth.GetIdentitiesOptions{IDs: batch})
	if err != nil {
		n.err = err
		return
	}
	for _, identity := range identities {
		n.names[identity.ID] = identity.Username
	}
}
