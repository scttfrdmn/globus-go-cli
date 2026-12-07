// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// timerScope is globus-sdk's TimersScopes.timer, the Timers scope the
// Python CLI requests.
const timerScope = "https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer"

// gcsDataAccessNamespacePrefix starts the name of the token-storage
// namespace of a GCS endpoint's manage_collections token with a dependent
// data_access scope on a mapped collection; the collection ID ends it.
const gcsDataAccessNamespacePrefix = "globus-cli-gcs-data-access-"

// Requirement is a login requirement whose scope depends on a command's
// arguments, as Python's LoginManager.add_requirement adds one: a GCS
// endpoint's manage_collections scope (see GCSRequirement) or a flow's own
// scope (see FlowRequirement). LoginWith requests Scope and stores the
// token Globus Auth issues for ResourceServer in each of Namespaces, where
// the commands that need the token read it.
type Requirement struct {
	// ResourceServer is the resource server of the token: the endpoint or
	// flow ID.
	ResourceServer string
	// Scope is the scope requested, with any dependent scopes.
	Scope string
	// Namespaces are the token-storage namespaces the token is stored and
	// read in: LoginNamespace, where Python stores every token, first.
	Namespaces []string
}

// GCSRequirement is the requirement of `globus login --gcs
// ENDPOINT_ID[:COLLECTION_ID]`: the endpoint's manage_collections scope,
// with a dependent data_access scope on each of dataAccessCollectionIDs
// (see GCSManageCollectionsScope). Its token is the one GCSConfig reads for
// the endpoint, with no collection or with any of them.
func GCSRequirement(endpointID string, dataAccessCollectionIDs ...string) Requirement {
	ep := canonicalUUID(endpointID)
	namespaces := []string{LoginNamespace}
	for _, id := range dataAccessCollectionIDs {
		if ns := GCSNamespace(id); !slices.Contains(namespaces, ns) {
			namespaces = append(namespaces, ns)
		}
	}
	return Requirement{
		ResourceServer: ep,
		Scope:          GCSManageCollectionsScope(ep, dataAccessCollectionIDs...),
		Namespaces:     namespaces,
	}
}

// FlowRequirement is the requirement of `globus login --flow FLOW_ID`:
// the flow's user scope (see FlowScope), whose token is the one FlowConfig
// reads.
func FlowRequirement(flowID string) Requirement {
	id := canonicalUUID(flowID)
	return Requirement{ResourceServer: id, Scope: FlowScope(id), Namespaces: []string{LoginNamespace}}
}

// GCSManageCollectionsScope returns a GCS endpoint's manage_collections
// scope, globus-sdk's GCSEndpointScopes(endpointID).manage_collections,
// with a dependent data_access scope (GCSCollectionScopes(id).data_access)
// on each of dataAccessCollectionIDs: for one collection,
// "urn:globus:auth:scope:ENDPOINT_ID:manage_collections[https://auth.globus.org/scopes/COLLECTION_ID/data_access]".
// IDs are in the canonical form Python's uuid.UUID gives them.
func GCSManageCollectionsScope(endpointID string, dataAccessCollectionIDs ...string) string {
	var deps []string
	for _, id := range dataAccessCollectionIDs {
		_, dataAccess := gcs.CollectionScopes(canonicalUUID(id))
		if !slices.Contains(deps, dataAccess) {
			deps = append(deps, dataAccess)
		}
	}
	return withDependencies(gcs.EndpointManageCollectionsScope(canonicalUUID(endpointID)), deps)
}

// GCSNamespace returns the token-storage namespace a GCS endpoint's
// manage_collections token is read from: LoginNamespace, where Python
// stores it, for the plain scope, and for the scope with a dependent
// data_access scope on dataAccessCollectionID, a namespace of that
// collection's. A token there was issued with the data_access consent,
// which a plain one may lack; Python asks Globus Auth's consents instead.
func GCSNamespace(dataAccessCollectionID string) string {
	if dataAccessCollectionID == "" {
		return LoginNamespace
	}
	return gcsDataAccessNamespacePrefix + canonicalUUID(dataAccessCollectionID)
}

// FlowScope returns a flow's user scope, globus-sdk's
// SpecificFlowScopes(flowID).user, which the Python CLI's
// SpecificFlowClient runs and resumes the flow with:
// "https://auth.globus.org/scopes/FLOW_ID/flow_FLOW_ID_user", the ID's
// hyphens replaced by underscores in the scope name.
func FlowScope(flowID string) string {
	id := canonicalUUID(flowID)
	return fmt.Sprintf("https://auth.globus.org/scopes/%s/flow_%s_user", id, strings.ReplaceAll(id, "-", "_"))
}

// TimerScope returns the Python CLI's compute_timer_scope: the Timers
// scope with a dependent Transfer scope, which in turn has an optional
// dependent data_access scope on each of dataAccessCollectionIDs, as given
// (Python does not parse them):
// "https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer[urn:globus:auth:scope:transfer.api.globus.org:all[*https://auth.globus.org/scopes/COLLECTION_ID/data_access]]".
func TimerScope(dataAccessCollectionIDs ...string) string {
	deps := make([]string, len(dataAccessCollectionIDs))
	for i, id := range dataAccessCollectionIDs {
		_, dataAccess := gcs.CollectionScopes(id)
		deps[i] = "*" + dataAccess
	}
	return withDependencies(timerScope, []string{withDependencies(registry[ServiceTransfer].scope, deps)})
}

// withDependencies returns scope with dependencies deps, as globus-sdk's
// Scope.__str__ writes them: "scope[dep1 dep2]", or scope alone.
func withDependencies(scope string, deps []string) string {
	if len(deps) == 0 {
		return scope
	}
	return scope + "[" + strings.Join(deps, " ") + "]"
}

// rootScope returns the scope string of scope, a scope that may have
// dependencies or be optional: what Globus Auth lists in the token's
// scope.
func rootScope(scope string) string {
	root, _, _ := strings.Cut(strings.TrimPrefix(scope, "*"), "[")
	return root
}

// GCSConfig returns a *core.Config authorized with the profile's
// manage_collections token for a GCS endpoint, with a dependent data_access
// scope on dataAccessCollectionID if it is not empty: the token `globus
// login --gcs ENDPOINT_ID[:COLLECTION_ID]` stores (see GCSRequirement and
// GCSNamespace). If none is stored, the error is the MissingLoginError of
// Python's LoginManager.get_gcs_client: "Missing 'manage_collections'
// consent on an endpoint." (or "Missing 'data_access' consent on a mapped
// collection.") and the `globus login --gcs` command to run. Like the
// CLI's other login checks, it reads only the token store.
func GCSConfig(profile, clientID, clientSecret, endpointID, dataAccessCollectionID string) (*core.Config, error) {
	ep := canonicalUUID(endpointID)
	message, command := "Missing 'manage_collections' consent on an endpoint.", "globus login --gcs "+ep
	var deps []string
	if dataAccessCollectionID != "" {
		deps = []string{dataAccessCollectionID}
		message = "Missing 'data_access' consent on a mapped collection."
		command += ":" + canonicalUUID(dataAccessCollectionID)
	}
	scope := GCSManageCollectionsScope(ep, deps...)
	return requirementConfig(profile, clientID, clientSecret, ep, scope, GCSNamespace(dataAccessCollectionID), message, command)
}

// FlowConfig returns a *core.Config authorized with the profile's token for
// a flow's user scope (see FlowScope), the token `globus login --flow
// FLOW_ID` stores, as Python's LoginManager.get_specific_flow_client builds
// a SpecificFlowClient's. If none is stored, the error is its
// MissingLoginError: "Missing 'user' consent for a flow." and the `globus
// login --flow` command to run. Like the CLI's other login checks, it reads
// only the token store.
func FlowConfig(profile, clientID, clientSecret, flowID string) (*core.Config, error) {
	id := canonicalUUID(flowID)
	return requirementConfig(profile, clientID, clientSecret, id, FlowScope(id), LoginNamespace,
		"Missing 'user' consent for a flow.", "globus login --flow "+id)
}

// requirementConfig returns a *core.Config authorized with the profile's
// token for resourceServer in namespace, which must have been granted
// scope's scope string, as Python's has_login requires of a nonstatic
// requirement's token. If there is no such token, the error is a
// MissingLoginError with message and command.
func requirementConfig(profile, clientID, clientSecret, resourceServer, scope, namespace, message, command string) (*core.Config, error) {
	store, err := NamespaceStore(profile, namespace)
	if err != nil {
		return nil, err
	}
	td, err := store.Get(resourceServer)
	if err != nil {
		return nil, fmt.Errorf("token storage error: %w", err)
	}
	if td == nil || !slices.Contains(strings.Fields(td.Scope), rootScope(scope)) {
		return nil, errhooks.NewMissingLoginError(message, command)
	}
	authz, err := tokenAuthorizer(profile, namespace, td, clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	return &core.Config{Authorizer: authz, Scopes: []string{scope}}, nil
}

// HasReusableLoginWith is HasReusableLogin for services and the dynamic
// requirements reqs, as Python's is_logged_in checks its static and
// nonstatic requirements: each requirement's token must also be stored in
// each of its namespaces, granted its scope's scope string and, with no
// clientSecret, issued to the profile's templated client.
func HasReusableLoginWith(profile, clientSecret string, services []Service, reqs ...Requirement) bool {
	if !HasReusableLogin(profile, clientSecret, services...) {
		return false
	}
	var rec *templatedClientRecord
	if clientSecret == "" && len(reqs) > 0 {
		var err error
		if rec, err = loadTemplatedClient(profile); err != nil || rec == nil {
			return false
		}
	}
	for _, req := range reqs {
		for _, ns := range req.Namespaces {
			store, err := NamespaceStore(profile, ns)
			if err != nil {
				return false
			}
			td, err := store.Get(req.ResourceServer)
			if err != nil || td == nil || !slices.Contains(strings.Fields(td.Scope), rootScope(req.Scope)) {
				return false
			}
			if rec != nil && !rec.issued(ns, req.ResourceServer) {
				return false
			}
		}
	}
	return true
}

// canonicalUUID returns id in the form Python's str(uuid.UUID(id)) gives
// it, lowercase and hyphenated, if it is a UUID (32 hex digits, in any case,
// once "urn:" and "uuid:", surrounding braces and hyphens are removed), and
// id unchanged otherwise. Python
// names an endpoint's or a flow's scopes, and keys its tokens, by this
// form, which is also how Globus Auth names their resource servers.
func canonicalUUID(id string) string {
	h := strings.ReplaceAll(strings.ReplaceAll(id, "urn:", ""), "uuid:", "")
	h = strings.ReplaceAll(strings.Trim(h, "{}"), "-", "")
	if len(h) != 32 {
		return id
	}
	if _, err := hex.DecodeString(h); err != nil {
		return id
	}
	h = strings.ToLower(h)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
