// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package identity renders Globus Auth identities and principal URNs for text
// output as the Python CLI's IdentityIDFormatter and PrincipalURNFormatter
// do, looking usernames up in Globus Auth as globus-sdk-python's IdentityMap
// does.
package identity

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

const (
	// IdentityURNPrefix starts the principal URN of a Globus Auth identity.
	IdentityURNPrefix = "urn:globus:auth:identity:"
	// GroupURNPrefix starts the principal URN of a Globus group.
	GroupURNPrefix = "urn:globus:groups:id:"
	// BatchSize is the most identity IDs one Auth lookup asks for, the
	// default batch size of globus-sdk-python's IdentityMap.
	BatchSize = 100
)

// ClientFunc returns the Auth client lookups are made with. Names calls it
// at most once, on its first lookup.
type ClientFunc func(ctx context.Context) (*auth.Client, error)

// Names renders identities for text output: identity IDs become usernames,
// looked up in Globus Auth.
//
// Lookups are lazy and batched. IDs registered with Add or AddPrincipals are
// queued; the first Username or Principal call that needs an ID not looked
// up yet makes one GET /api/identities for it and up to BatchSize-1 more
// queued IDs. An ID Auth does not return is rendered as is. A disabled Names
// (other output formats print the service document, or the raw values)
// looks nothing up and renders every ID as is.
//
// A failed lookup (no Auth login, or an Auth error) fails the command, as in
// Python: Err returns it, and no more lookups are made.
type Names struct {
	ctx     context.Context
	enabled bool
	client  ClientFunc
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

// NewNames returns an identity renderer that looks identities up with the
// Auth client from client, when enabled.
func NewNames(ctx context.Context, enabled bool, client ClientFunc) *Names {
	return &Names{
		ctx:     ctx,
		enabled: enabled,
		client:  client,
		queued:  map[string]bool{},
		looked:  map[string]bool{},
		names:   map[string]string{},
	}
}

// Add queues identity IDs for lookup. Values that are not UUIDs are never
// looked up (they are rendered as is).
func (n *Names) Add(ids ...string) {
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

// AddPrincipals queues the identity IDs of identity URNs for lookup, as
// PrincipalFormatter.add_items does; other principals are ignored.
func (n *Names) AddPrincipals(urns ...string) {
	for _, urn := range urns {
		if id, ok := strings.CutPrefix(urn, IdentityURNPrefix); ok {
			n.Add(id)
		}
	}
}

// Username renders an identity ID (IdentityIDFormatter): its username, or the
// ID itself when Auth does not know it.
func (n *Names) Username(id string) string {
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

// Principal renders a principal URN (PrincipalURNFormatter): an identity URN
// as the identity's username (or its bare ID when Auth does not know it), a
// group URN as "Globus Group (ID)", and anything else as is.
func (n *Names) Principal(urn string) string {
	if id, ok := strings.CutPrefix(urn, IdentityURNPrefix); ok {
		return n.Username(id)
	}
	if id, ok := strings.CutPrefix(urn, GroupURNPrefix); ok {
		return fmt.Sprintf("Globus Group (%s)", id)
	}
	return urn
}

// Err returns the error of a failed lookup, or nil.
func (n *Names) Err() error {
	if n.err != nil {
		return fmt.Errorf("failed to look up identities: %w", n.err)
	}
	return nil
}

// lookup asks Auth for id and up to BatchSize-1 more queued IDs, as
// IdentityMap's _fetch_batch_including does, and records the usernames it
// returns.
func (n *Names) lookup(id string) {
	n.queued[id] = true
	n.looked[id] = true
	batch := []string{id}
	rest := n.pending[:0]
	for _, p := range n.pending {
		switch {
		case n.looked[p]:
		case len(batch) < BatchSize:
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
		ac, err := n.client(n.ctx)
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

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

// isUUID reports whether s parses as a UUID, which IdentityMap looks up by
// ID (anything else it would look up as a username).
func isUUID(s string) bool { return uuidPattern.MatchString(strings.Trim(s, "{}")) }
