// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package consents

import (
	"fmt"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// Forest is globus-sdk-python's ConsentForest: a user's consents (as Auth's
// GET /v2/api/identities/{id}/consents lists them), each linked to the
// consents that depend on it. A consent's dependency_path lists the
// consents from a root consent down to it, so its parent is the
// penultimate entry and a consent whose path has one entry is a root.
type Forest struct {
	nodes map[int]auth.Consent
	// children maps a consent ID to the IDs of the consents whose parent
	// it is.
	children map[int][]int
	roots    []int
}

// NewForest builds the forest of consents. As in Python, it is an error
// for a consent's parent not to be among them.
func NewForest(consents []auth.Consent) (*Forest, error) {
	f := &Forest{nodes: map[int]auth.Consent{}, children: map[int][]int{}}
	for _, c := range consents {
		f.nodes[c.ID] = c
		f.children[c.ID] = nil
	}
	for _, c := range consents {
		path := c.DependencyPath
		switch {
		case len(path) == 1:
			f.roots = append(f.roots, c.ID)
		case len(path) > 1:
			parent := path[len(path)-2]
			if _, ok := f.children[parent]; !ok {
				return nil, fmt.Errorf("Failed to compute forest edges. Missing parent node: %d.", parent)
			}
			f.children[parent] = append(f.children[parent], c.ID)
		}
	}
	return f, nil
}

// MeetsScopeRequirements is ConsentForest.meets_scope_requirements: it
// reports whether every scope in the scope strings (each parsed with
// ParseScopes) is met by some tree of the forest. A tree meets a scope when
// its root consent is for the scope's string and, for each of the scope's
// dependencies, a consent that depends on the root meets the dependency in
// the same way. Whether a scope is optional does not matter.
func (f *Forest) MeetsScopeRequirements(scopeStrings []string) (bool, error) {
	var scopes []Scope
	for _, s := range scopeStrings {
		parsed, err := ParseScopes(s)
		if err != nil {
			return false, fmt.Errorf("invalid scope string %q: %w", s, err)
		}
		scopes = append(scopes, parsed...)
	}
	for _, scope := range scopes {
		met := false
		for _, root := range f.roots {
			if f.meets(root, scope) {
				met = true
				break
			}
		}
		if !met {
			return false, nil
		}
	}
	return true, nil
}

// meets is ConsentTree._meets_scope_requirements_recursive: whether the
// consent id and the consents that depend on it meet scope.
func (f *Forest) meets(id int, scope Scope) bool {
	if f.nodes[id].ScopeName != scope.Name {
		return false
	}
	for _, dep := range scope.Dependencies {
		met := false
		for _, child := range f.children[id] {
			if f.meets(child, dep) {
				met = true
				break
			}
		}
		if !met {
			return false
		}
	}
	return true
}
