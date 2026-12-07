// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// gcsServer is one value of login's --gcs option: a GCS endpoint ID and,
// optionally, the ID of one of its mapped collections.
type gcsServer struct {
	endpointID, collectionID string
}

// gcsServersValue is login's --gcs option, Python's GCSEndpointType given
// multiple=True: each value is ENDPOINT_ID[:COLLECTION_ID], with each ID in
// the canonical form of Python's uuid.UUID. It implements pflag.SliceValue.
type gcsServersValue struct {
	servers []gcsServer
}

// Set parses one ENDPOINT_ID[:COLLECTION_ID] value and adds it, failing
// with Python's GCSEndpointType messages.
func (v *gcsServersValue) Set(value string) error {
	parts := strings.Split(value, ":")
	if len(parts) > 2 {
		return errors.New("Invalid GCS Specification. Must be supplied in the form <endpoint_id>[:<collection_id>]")
	}
	endpointID, ok := parseUUID(parts[0])
	if !ok {
		return fmt.Errorf("Endpoint ID (%s) is not a valid UUID", parts[0])
	}
	server := gcsServer{endpointID: endpointID}
	if len(parts) == 2 {
		if server.collectionID, ok = parseUUID(parts[1]); !ok {
			return fmt.Errorf("Collection ID (%s) is not a valid UUID", parts[1])
		}
	}
	v.servers = append(v.servers, server)
	return nil
}

// Type returns the option's metavar, as Python's GCSEndpointType names it.
func (v *gcsServersValue) Type() string { return "<endpoint_id>[:<collection_id>]" }

// String returns the values given, comma-separated: "" for none, which
// pflag's help takes as no default.
func (v *gcsServersValue) String() string { return strings.Join(v.GetSlice(), ",") }

// Append adds a value, as Set does.
func (v *gcsServersValue) Append(value string) error { return v.Set(value) }

// Replace replaces the values given with values.
func (v *gcsServersValue) Replace(values []string) error {
	v.servers = nil
	for _, value := range values {
		if err := v.Set(value); err != nil {
			return err
		}
	}
	return nil
}

// GetSlice returns the values given, in canonical form.
func (v *gcsServersValue) GetSlice() []string {
	out := make([]string, len(v.servers))
	for i, s := range v.servers {
		out[i] = s.endpointID
		if s.collectionID != "" {
			out[i] += ":" + s.collectionID
		}
	}
	return out
}

// uuidsValue is an option that takes a UUID and may be given more than
// once, as a click.UUID option with multiple=True: each value, stripped of
// surrounding whitespace, must be a UUID, and is kept in the canonical form
// of Python's uuid.UUID. It implements pflag.SliceValue.
type uuidsValue struct {
	ids []string
}

// Set parses one UUID and adds it, failing with click.UUID's message.
func (v *uuidsValue) Set(value string) error {
	value = strings.TrimSpace(value)
	id, ok := parseUUID(value)
	if !ok {
		return fmt.Errorf("%s is not a valid UUID.", output.PyRepr(value))
	}
	v.ids = append(v.ids, id)
	return nil
}

// Type returns the option's metavar, as click names a UUID option's.
func (v *uuidsValue) Type() string { return "UUID" }

// String returns the values given, comma-separated: "" for none, which
// pflag's help takes as no default.
func (v *uuidsValue) String() string { return strings.Join(v.ids, ",") }

// Append adds a value, as Set does.
func (v *uuidsValue) Append(value string) error { return v.Set(value) }

// Replace replaces the values given with values.
func (v *uuidsValue) Replace(values []string) error {
	v.ids = nil
	for _, value := range values {
		if err := v.Set(value); err != nil {
			return err
		}
	}
	return nil
}

// GetSlice returns the values given, in canonical form.
func (v *uuidsValue) GetSlice() []string { return slices.Clone(v.ids) }

// parseUUID returns s in the canonical form of Python's str(uuid.UUID(s)),
// lowercase and hyphenated, and whether it is a UUID: 32 hex digits once
// "urn:" and "uuid:", surrounding braces and hyphens are removed.
func parseUUID(s string) (string, bool) {
	h := strings.ReplaceAll(strings.ReplaceAll(s, "urn:", ""), "uuid:", "")
	h = strings.ReplaceAll(strings.Trim(h, "{}"), "-", "")
	if len(h) != 32 {
		return "", false
	}
	if _, err := hex.DecodeString(h); err != nil {
		return "", false
	}
	h = strings.ToLower(h)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
}

// loginRequirements returns the dynamic login requirements of login's
// --gcs and --flow values, as Python's login adds them with
// add_requirement: for each endpoint, its manage_collections scope with a
// dependent data_access scope on each mapped collection given with it, and
// for each flow its user scope. Python keeps only the last --gcs value for
// an endpoint; these requirements merge them, so no collection given is
// dropped.
func loginRequirements(servers []gcsServer, flowIDs []string) []globusauth.Requirement {
	var endpoints []string
	collections := map[string][]string{}
	for _, s := range servers {
		if !slices.Contains(endpoints, s.endpointID) {
			endpoints = append(endpoints, s.endpointID)
		}
		if s.collectionID != "" && !slices.Contains(collections[s.endpointID], s.collectionID) {
			collections[s.endpointID] = append(collections[s.endpointID], s.collectionID)
		}
	}
	var reqs []globusauth.Requirement
	for _, ep := range endpoints {
		reqs = append(reqs, globusauth.GCSRequirement(ep, collections[ep]...))
	}
	var flows []string
	for _, id := range flowIDs {
		if !slices.Contains(flows, id) {
			flows = append(flows, id)
			reqs = append(reqs, globusauth.FlowRequirement(id))
		}
	}
	return reqs
}
