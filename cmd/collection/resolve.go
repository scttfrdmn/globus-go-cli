// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

// entityKind classifies a Transfer endpoint document the way the Python CLI's
// EntityType does.
type entityKind int

const (
	// kindUnknown is used when the kind was not looked up (legacy
	// ENDPOINT_ID-first invocations name the endpoint explicitly).
	kindUnknown entityKind = iota
	// kindUnrecognized is a document whose entity_type is missing or not
	// one the CLI knows.
	kindUnrecognized
	kindGCPMapped
	kindGCPGuest
	kindGCSv5Endpoint
	kindGCSv5Mapped
	kindGCSv5Guest
	kindGCSv4Host
	kindGCSv4Share
)

// entityKinds maps Transfer's entity_type values to kinds.
var entityKinds = map[string]entityKind{
	"GCP_mapped_collection":   kindGCPMapped,
	"GCP_guest_collection":    kindGCPGuest,
	"GCSv5_endpoint":          kindGCSv5Endpoint,
	"GCSv5_mapped_collection": kindGCSv5Mapped,
	"GCSv5_guest_collection":  kindGCSv5Guest,
	"GCSv4_host":              kindGCSv4Host,
	"GCSv4_share":             kindGCSv4Share,
}

// niceName matches the Python CLI's EntityType.nice_name strings.
func (k entityKind) niceName() string {
	switch k {
	case kindGCPMapped:
		return "Globus Connect Personal Mapped Collection"
	case kindGCPGuest:
		return "Globus Connect Personal Guest Collection"
	case kindGCSv5Endpoint:
		return "Globus Connect Server v5 Endpoint"
	case kindGCSv5Mapped:
		return "Globus Connect Server v5 Mapped Collection"
	case kindGCSv5Guest:
		return "Globus Connect Server v5 Guest Collection"
	case kindGCSv4Host:
		return "Globus Connect Server v4 Host Endpoint"
	case kindGCSv4Share:
		return "Globus Connect Server v4 Shared Endpoint"
	default:
		return "UNRECOGNIZED"
	}
}

// gcsEntity is a Transfer endpoint or collection resolved to the GCSv5
// endpoint and GCS Manager that own it.
type gcsEntity struct {
	ID         string
	Kind       entityKind
	EndpointID string // the owning GCSv5 endpoint (== ID for an endpoint)
	ManagerURL string
}

// classify derives the entity kind from a Transfer document's entity_type, as
// the Python CLI does; an entity_type it does not know is kindUnrecognized.
//
// A document without entity_type falls back to the GCSv5 fields: only GCSv5
// entities have a gcs_manager_url; a GCSv5 collection names its hosting
// (non-functional) endpoint in non_functional_endpoint_id; and only a guest
// collection has a mapped_collection_id.
func classify(ep *transfer.Endpoint) entityKind {
	if ep.EntityType != "" {
		if k, ok := entityKinds[ep.EntityType]; ok {
			return k
		}
		return kindUnrecognized
	}
	switch {
	case ep.GCSManagerURL == "":
		return kindUnrecognized
	case ep.NonFunctionalEndpointID == "":
		return kindGCSv5Endpoint
	case ep.MappedCollectionID != "":
		return kindGCSv5Guest
	default:
		return kindGCSv5Mapped
	}
}

// lookupEntity fetches and classifies the Transfer document for id.
func lookupEntity(ctx context.Context, id string) (*gcsEntity, error) {
	tc, err := getTransferClient(ctx)
	if err != nil {
		return nil, err
	}
	ep, err := tc.GetEndpoint(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to look up %s: %w", id, err)
	}
	ent := &gcsEntity{ID: id, Kind: classify(ep), ManagerURL: ep.GCSManagerURL}
	switch ent.Kind {
	case kindGCSv5Endpoint:
		ent.EndpointID = id
	case kindGCSv5Mapped, kindGCSv5Guest:
		// A GCSv5 collection's owner is its endpoint (the Python CLI uses
		// owner_id); non_functional_endpoint_id names it too.
		ent.EndpointID = ep.OwnerID
		if ent.EndpointID == "" {
			ent.EndpointID = ep.NonFunctionalEndpointID
		}
	}
	return ent, nil
}

// wrongTypeError mirrors the Python CLI's WrongEntityTypeError message.
func wrongTypeError(id, expected string, actual entityKind) error {
	return fmt.Errorf("Expected %s to be %s. Instead, found it was of type '%s'.", id, expected, actual.niceName())
}

// resolveEndpoint resolves endpointID, which must be a GCSv5 endpoint.
func resolveEndpoint(ctx context.Context, endpointID string) (*gcsEntity, error) {
	ent, err := lookupEntity(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	if ent.Kind != kindGCSv5Endpoint {
		return nil, wrongTypeError(endpointID, "a "+kindGCSv5Endpoint.niceName(), ent.Kind)
	}
	return ent, nil
}

// resolveCollection resolves collectionID, which must be a GCSv5 mapped or
// guest collection, to its owning endpoint (as the Python CLI does from the
// collection's Transfer document).
func resolveCollection(ctx context.Context, collectionID string) (*gcsEntity, error) {
	ent, err := lookupEntity(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	if ent.Kind != kindGCSv5Mapped && ent.Kind != kindGCSv5Guest {
		return nil, wrongTypeError(collectionID, "a collection ID", ent.Kind)
	}
	return ent, nil
}

// resolveCollectionArgs handles the "[ENDPOINT_ID] COLLECTION_ID" shape: the
// Python form passes only the collection ID (the endpoint is resolved from it);
// the legacy Go form passes the endpoint first. It returns the entity whose
// endpoint/manager should be used and the collection ID. In the legacy form the
// collection's kind is not looked up (kindUnknown).
func resolveCollectionArgs(ctx context.Context, args []string) (*gcsEntity, string, error) {
	if len(args) == 2 {
		ent, err := resolveEndpoint(ctx, args[0])
		if err != nil {
			return nil, "", err
		}
		return &gcsEntity{ID: args[1], Kind: kindUnknown, EndpointID: ent.EndpointID, ManagerURL: ent.ManagerURL}, args[1], nil
	}
	ent, err := resolveCollection(ctx, args[0])
	if err != nil {
		return nil, "", err
	}
	return ent, args[0], nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

// isUUID reports whether s parses as a UUID.
func isUUID(s string) bool { return uuidPattern.MatchString(strings.Trim(s, "{}")) }

// canonicalUUID returns a UUID accepted by isUUID in its canonical form
// (lowercase, hyphenated), as Python's str(uuid.UUID(s)) does.
func canonicalUUID(s string) string {
	h := strings.ToLower(strings.ReplaceAll(strings.Trim(s, "{}"), "-", ""))
	if len(h) != 32 {
		return s
	}
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// requireUUID validates a UUID-typed argument or option, matching click.UUID.
func requireUUID(name, value string) error {
	if !isUUID(value) {
		return fmt.Errorf("Invalid value for '%s': '%s' is not a valid UUID.", name, value)
	}
	return nil
}

// currentIdentityID returns the logged-in user's primary identity ID.
func currentIdentityID(ctx context.Context) (string, error) {
	ac, err := getAuthClient(ctx)
	if err != nil {
		return "", err
	}
	info, err := ac.GetUserInfo(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to determine the current identity: %w", err)
	}
	return info.Sub, nil
}

// lookupIdentityID mirrors the Python CLI's maybe_lookup_identity_id: a UUID
// is returned as-is; otherwise the value is looked up as a username. It
// returns "" when no identity matches.
func lookupIdentityID(ctx context.Context, name string) (string, error) {
	if isUUID(name) {
		return name, nil
	}
	ac, err := getAuthClient(ctx)
	if err != nil {
		return "", err
	}
	ids, err := ac.GetIdentities(ctx, &auth.GetIdentitiesOptions{Usernames: []string{name}})
	if err != nil {
		return "", fmt.Errorf("failed to look up identity %q: %w", name, err)
	}
	for _, id := range ids {
		if id.ID != "" {
			return id.ID, nil
		}
	}
	return "", nil
}

const (
	identityURNPrefix = "urn:globus:auth:identity:"
	groupURNPrefix    = "urn:globus:groups:id:"
)

// resolvePrincipalURN mirrors the Python CLI's resolve_principal_urn: a UUID,
// URN or username is resolved to an identity or group URN according to
// principalType ("", "identity" or "group").
func resolvePrincipalURN(ctx context.Context, principalType, principal string) (string, error) {
	switch principalType {
	case "":
		if strings.HasPrefix(principal, identityURNPrefix) || strings.HasPrefix(principal, groupURNPrefix) {
			return principal, nil
		}
		id, err := lookupIdentityID(ctx, principal)
		if err != nil {
			return "", err
		}
		if id != "" {
			return identityURNPrefix + id, nil
		}
		return "", fmt.Errorf("'--principal-type' was unspecified and '%s' was not resolvable to a globus identity.", principal)
	case "identity":
		if strings.HasPrefix(principal, identityURNPrefix) {
			return principal, nil
		}
		if !strings.HasPrefix(principal, "urn:") {
			id, err := lookupIdentityID(ctx, principal)
			if err != nil {
				return "", err
			}
			if id != "" {
				return identityURNPrefix + id, nil
			}
		}
		return "", fmt.Errorf("'--principal-type identity' but '%s' is not a valid username, identity UUID, or identity URN", principal)
	case "group":
		if strings.HasPrefix(principal, groupURNPrefix) {
			return principal, nil
		}
		if isUUID(principal) {
			return groupURNPrefix + principal, nil
		}
		return "", fmt.Errorf("'--principal-type group' but '%s' is not a valid group UUID or URN", principal)
	default:
		return "", fmt.Errorf("invalid --principal-type %q: must be identity or group", principalType)
	}
}
