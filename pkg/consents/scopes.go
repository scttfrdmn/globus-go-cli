// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package consents checks a user's Globus Auth consents against scope
// requirements, as globus-sdk-python's ConsentForest does
// (globus_sdk/scopes/consents), with scope strings parsed as its
// ScopeParser parses them. It backs the inactive-reason check of the
// Python CLI's resume commands (flows run resume, timer resume).
package consents

import (
	"errors"
	"fmt"
	"strings"
)

// Scope is a parsed scope: its scope string, whether it is optional (it had
// a leading "*"), and the scopes it depends on (those in brackets after
// it).
type Scope struct {
	Name         string
	Optional     bool
	Dependencies []Scope
}

// ParseScopes parses a scope string into its top-level scopes, as
// globus-sdk-python's ScopeParser.parse does. A scope string names zero or
// more space-separated scopes, each optionally followed by its
// dependencies in brackets and preceded by "*" when optional.
//
// As in Python, parsing goes through a graph of scopes: a scope's
// dependencies are those it is given anywhere in the string, a dependency
// given both as optional and as required is required, and a scope that
// depends on itself, directly or not, is an error. The top-level scopes are
// returned in the order they first appear (Python returns them from a set).
func ParseScopes(s string) ([]Scope, error) {
	tokens, err := tokenize(s)
	if err != nil {
		return nil, err
	}
	trees, err := parseTokens(tokens)
	if err != nil {
		return nil, err
	}
	g := newScopeGraph(trees)
	if err := g.checkCycles(); err != nil {
		return nil, err
	}
	scopes := make([]Scope, len(g.roots))
	for i, root := range g.roots {
		scopes[i] = g.build(root.name, root.optional)
	}
	return scopes, nil
}

// scopeTreeNode is ScopeTreeNode, the intermediate form of a parse: a scope
// as written, with the dependencies written after it.
type scopeTreeNode struct {
	name         string
	optional     bool
	dependencies []*scopeTreeNode
}

// tokenize is _tokenize: it splits s into scope strings and the special
// tokens "[", "]" and "*", dropping spaces.
func tokenize(s string) ([]string, error) {
	var tokens []string
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !strings.ContainsRune("[]* ", rune(c)) {
			continue
		}
		if i+1 < len(s) {
			if err := rejectBadAdjacentCharacters(c, s[i+1]); err != nil {
				return nil, err
			}
		}
		if start != i {
			tokens = append(tokens, s[start:i])
		}
		start = i + 1
		if c != ' ' {
			tokens = append(tokens, string(c))
		}
	}
	if remainder := strings.TrimSpace(s[start:]); remainder != "" {
		tokens = append(tokens, remainder)
	}
	return tokens, nil
}

// rejectBadAdjacentCharacters is _reject_bad_adjacent_characters.
func rejectBadAdjacentCharacters(c, next byte) error {
	switch {
	case c == '*' && next == ' ':
		return errors.New("'*' must not be followed by a space")
	case c == ']' && next != ' ' && next != ']':
		return errors.New("']' may only be followed by a space or ']'")
	case c == ' ' && next == '[':
		return errors.New("'[' cannot have a preceding space")
	}
	return nil
}

// parseTokens is _parse_tokens: it builds the scope trees the tokens
// describe.
func parseTokens(tokens []string) ([]*scopeTreeNode, error) {
	var roots, parents []*scopeTreeNode
	var current *scopeTreeNode
	optional := false
	for i, token := range tokens {
		next, hasNext := "", i+1 < len(tokens)
		if hasNext {
			next = tokens[i+1]
		}
		if err := rejectBadAdjacentTokens(token, next, hasNext); err != nil {
			return nil, err
		}
		switch token {
		case "*":
			optional = true
		case "[":
			if current == nil {
				return nil, errors.New("found '[' without a preceding scope string")
			}
			parents = append(parents, current)
		case "]":
			if len(parents) == 0 {
				return nil, errors.New("found ']' with no matching '[' preceding it")
			}
			parents = parents[:len(parents)-1]
		default:
			current = &scopeTreeNode{name: token, optional: optional}
			optional = false
			if len(parents) > 0 {
				parent := parents[len(parents)-1]
				parent.dependencies = append(parent.dependencies, current)
			} else {
				roots = append(roots, current)
			}
		}
	}
	if len(parents) > 0 {
		return nil, errors.New("unclosed brackets, missing ']'")
	}
	return roots, nil
}

// rejectBadAdjacentTokens is _reject_bad_adjacent_tokens; hasNext is false
// for the last token.
func rejectBadAdjacentTokens(token, next string, hasNext bool) error {
	switch {
	case token == "*" && !hasNext:
		return errors.New("ended in optional marker")
	case token == "*" && (next == "[" || next == "]" || next == "*"):
		return errors.New("a scope string must always follow an optional marker")
	case token == "[" && !hasNext:
		return errors.New("ended in left bracket")
	case token == "[" && next == "]":
		return errors.New("found empty brackets")
	case token == "[" && next == "[":
		return errors.New("found double left-bracket")
	}
	return nil
}

// scopeRef is a scope string and whether it is optional: a top-level scope
// or an edge's destination in a scopeGraph.
type scopeRef struct {
	name     string
	optional bool
}

// scopeGraph is ScopeGraph: the top-level scopes, and for each scope string
// the scopes it depends on, wherever in the string they were given.
type scopeGraph struct {
	roots []scopeRef
	// deps maps a scope string to its dependencies, in the order first
	// given. An optional dependency also given as required is required.
	deps map[string][]scopeRef
}

// newScopeGraph is ScopeGraph._convert_trees followed by
// _normalize_optionals.
func newScopeGraph(trees []*scopeTreeNode) *scopeGraph {
	g := &scopeGraph{deps: map[string][]scopeRef{}}
	seenRoot := map[scopeRef]bool{}
	for _, tree := range trees {
		ref := scopeRef{tree.name, tree.optional}
		if !seenRoot[ref] {
			seenRoot[ref] = true
			g.roots = append(g.roots, ref)
		}
	}
	var addEdges func(n *scopeTreeNode)
	addEdges = func(n *scopeTreeNode) {
		for _, dep := range n.dependencies {
			g.addEdge(n.name, scopeRef{dep.name, dep.optional})
			addEdges(dep)
		}
	}
	for _, tree := range trees {
		addEdges(tree)
	}
	return g
}

// addEdge records that src depends on dest. Edges form a set, and a
// required edge supersedes an optional one to the same scope.
func (g *scopeGraph) addEdge(src string, dest scopeRef) {
	for i, have := range g.deps[src] {
		if have.name == dest.name {
			if have.optional && !dest.optional {
				g.deps[src][i].optional = false
			}
			return
		}
	}
	g.deps[src] = append(g.deps[src], dest)
}

// checkCycles is ScopeGraph._check_cycles: an error if a scope reachable
// from a top-level scope depends on itself.
func (g *scopeGraph) checkCycles() error {
	const (
		onPath = iota + 1
		proven
	)
	state := map[string]int{}
	var visit func(name string) error
	visit = func(name string) error {
		state[name] = onPath
		for _, dep := range g.deps[name] {
			switch state[dep.name] {
			case onPath:
				return fmt.Errorf("A cycle was found involving '%s'", dep.name)
			case 0:
				if err := visit(dep.name); err != nil {
					return err
				}
			}
		}
		state[name] = proven
		return nil
	}
	for _, root := range g.roots {
		if state[root.name] == 0 {
			if err := visit(root.name); err != nil {
				return err
			}
		}
	}
	return nil
}

// build returns the Scope for name, with its dependencies from the graph.
// The graph has no cycles (see checkCycles).
func (g *scopeGraph) build(name string, optional bool) Scope {
	s := Scope{Name: name, Optional: optional}
	for _, dep := range g.deps[name] {
		s.Dependencies = append(s.Dependencies, g.build(dep.name, dep.optional))
	}
	return s
}
