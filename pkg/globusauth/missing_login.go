// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// MissingLogin returns the Python CLI's MissingLoginError for resource
// servers the profile has no login for: "Missing login for Globus Auth."
// (or "Missing logins for Globus Auth and Globus Transfer."), then the
// command to run. A service's resource server is named as the Python CLI's
// nice_server_name names it ("Globus Compute" for this CLI's compute
// service), and any other resource server by its ID. The command is, as in
// Python, "globus login", which requests every service.
func MissingLogin(resourceServers ...string) *errhooks.MissingLoginError {
	names := make([]string, len(resourceServers))
	for i, rs := range resourceServers {
		names[i] = rs
		if svc, ok := serviceOf(rs); ok {
			names[i] = registry[svc].niceName
		}
	}
	sort.Strings(names)
	login := "login"
	if len(resourceServers) != 1 {
		login = "logins"
	}
	return errhooks.NewMissingLoginError(fmt.Sprintf("Missing %s for %s.", login, formatListOfWords(names)), "globus login")
}

// RequireLogin is the Python CLI's LoginManager.assert_logins: it returns
// a MissingLoginError (see MissingLogin) naming each of the services the
// profile has no login for, as HasLogin decides, or nil if it has them all.
func RequireLogin(profile string, services ...Service) error {
	var missing []string
	for _, svc := range services {
		rs, ok := ResourceServer(svc)
		if ok && !slices.Contains(missing, rs) && !HasLogin(profile, svc) {
			missing = append(missing, rs)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return MissingLogin(missing...)
}

// formatListOfWords joins words as the Python CLI's format_list_of_words
// does: "a", "a and b", or "a, b, and c".
func formatListOfWords(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	case 2:
		return words[0] + " and " + words[1]
	default:
		return strings.Join(words[:len(words)-1], ", ") + ", and " + words[len(words)-1]
	}
}
