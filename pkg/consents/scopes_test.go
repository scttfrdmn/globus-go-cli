// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package consents

import (
	"reflect"
	"strings"
	"testing"
)

// render writes scopes back as a scope string: each scope's dependencies in
// brackets, optional scopes with a leading "*".
func render(scopes []Scope) string {
	parts := make([]string, len(scopes))
	for i, s := range scopes {
		var b strings.Builder
		if s.Optional {
			b.WriteString("*")
		}
		b.WriteString(s.Name)
		if len(s.Dependencies) > 0 {
			b.WriteString("[" + render(s.Dependencies) + "]")
		}
		parts[i] = b.String()
	}
	return strings.Join(parts, " ")
}

func TestParseScopes(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "",
		"   ":               "",
		"foo":               "foo",
		" foo  bar ":        "foo bar",
		"foo[bar]":          "foo[bar]",
		"foo[bar baz[qux]]": "foo[bar baz[qux]]",
		"*foo[*bar]":        "*foo[*bar]",
		// The timer fixture's required scope.
		"https://auth.globus.org/scopes/actions.globus.org/transfer/transfer" +
			"[urn:globus:auth:scope:transfer.api.globus.org:all" +
			"[*https://auth.globus.org/scopes/543aade1-db97-4a4b-9bdf-0b58e78dfa69/data_access]]": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer" +
			"[urn:globus:auth:scope:transfer.api.globus.org:all" +
			"[*https://auth.globus.org/scopes/543aade1-db97-4a4b-9bdf-0b58e78dfa69/data_access]]",
		// A scope has every dependency it is given anywhere, and a
		// dependency given as both optional and required is required.
		"foo[bar] baz[foo[qux]]": "foo[bar qux] baz[foo[bar qux]]",
		"foo[*bar] foo[bar]":     "foo[bar]",
		"foo[bar] foo[*bar]":     "foo[bar]",
		// Top-level scopes are kept once each, by name and optionality.
		"foo foo *foo": "foo *foo",
	} {
		got, err := ParseScopes(in)
		if err != nil {
			t.Errorf("ParseScopes(%q): %v", in, err)
			continue
		}
		if r := render(got); r != want {
			t.Errorf("ParseScopes(%q) = %q, want %q", in, r, want)
		}
	}
}

func TestParseScopesStructure(t *testing.T) {
	got, err := ParseScopes("*a[b *c]")
	if err != nil {
		t.Fatal(err)
	}
	want := []Scope{{Name: "a", Optional: true, Dependencies: []Scope{{Name: "b"}, {Name: "c", Optional: true}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

// TestParseScopesErrors checks the strings ScopeParser.parse rejects, with
// its messages.
func TestParseScopesErrors(t *testing.T) {
	for in, want := range map[string]string{
		"* foo":      "'*' must not be followed by a space",
		"foo[bar]x":  "']' may only be followed by a space or ']'",
		"foo [bar]":  "'[' cannot have a preceding space",
		"foo*":       "ended in optional marker",
		"*[foo]":     "a scope string must always follow an optional marker",
		"foo[":       "ended in left bracket",
		"foo[]":      "found empty brackets",
		"foo[[bar]":  "found double left-bracket",
		"[foo]":      "found '[' without a preceding scope string",
		"foo]":       "found ']' with no matching '[' preceding it",
		"foo[bar":    "unclosed brackets, missing ']'",
		"foo[foo]":   "A cycle was found involving 'foo'",
		"a[b[c[a]]]": "A cycle was found involving 'a'",
	} {
		_, err := ParseScopes(in)
		if err == nil || err.Error() != want {
			t.Errorf("ParseScopes(%q) error = %v, want %q", in, err, want)
		}
	}
}
