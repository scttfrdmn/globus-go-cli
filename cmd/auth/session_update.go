// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// sessionLogin runs the login flow behind `session update`. It is a
// variable so tests can stub the flow and see the session parameters it
// is given.
var sessionLogin = globusauth.SessionLogin

const (
	// sessionUpdateMessage is the session_message Python's session update
	// sends.
	sessionUpdateMessage = "Authenticate to update your CLI session."
	// sessionUpdateEpilog is what Python prints after a successful update.
	sessionUpdateEpilog = "\nYou have successfully updated your CLI session.\n" +
		"Use 'globus session show' to see the updated session."
	// sessionUpdateArgs is the command's arguments as Python's usage line
	// shows them.
	sessionUpdateArgs = "[IDENTITY_OR_DOMAIN]..."
	// usageErrorStatus is the exit status of a click.UsageError.
	usageErrorStatus = 2
)

// sessionUpdateFlags are the options of `session update`.
type sessionUpdateFlags struct {
	scopes        []string
	policy        string
	all           bool
	noLocalServer bool

	// identities, domain and mfa are the Go CLI's earlier options, kept
	// (deprecated) so existing scripts still work.
	identities []string
	domain     string
	mfa        bool
}

// sessionUpdateCmd returns the `session update` command, a port of Python
// globus-cli 3.45.0's: it re-runs the login flow with session parameters
// so Globus Auth re-authenticates specific identities, a domain, or per
// authentication policies.
func sessionUpdateCmd() *cobra.Command {
	f := &sessionUpdateFlags{}
	cmd := &cobra.Command{
		Use:   "update [IDENTITY_OR_DOMAIN]...",
		Short: "Update your CLI auth session",
		Long: `Update your current CLI auth session by authenticating
with specific identities.

This command starts an authentication flow with Globus Auth similarly to
'globus login' but specifies which identities, domains, or policies to
update the session with. Globus Auth will interpret domains or policies to
determine which of your identities (if any) meet the requirements.

After successful authentication, the user's CLI auth session will be updated
with any new identities and current Auth Times.

Identity values may be identity IDs, identity usernames, or domains. Domains are
mutually exclusive with IDs and usernames.
When usernames or IDs are used, they must be in your identity set.

The --identity, --domain and --mfa options of earlier releases of this CLI
still work but are deprecated: pass identities and domains as arguments.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return sessionUpdate(cmd, args, f)
		},
	}
	fs := cmd.Flags()
	fs.BoolVar(&f.noLocalServer, "no-local-server", false,
		"Manual authorization by copying and pasting an auth code. "+
			"This CLI always authorizes this way; the option is accepted for compatibility.")
	fs.StringArrayVar(&f.scopes, "scope", nil, "One or more additional scope strings to request during authentication")
	fs.StringVar(&f.policy, "policy", "", "Comma separated list of authentication policy UUIDs")
	fs.BoolVar(&f.all, "all", false, "Add every identity in your identity set to your session")

	fs.StringSliceVar(&f.identities, "identity", nil, "Identity IDs or usernames to authenticate with (deprecated: pass them as arguments)")
	fs.StringVar(&f.domain, "domain", "", "A domain to authenticate with (deprecated: pass it as an argument)")
	fs.BoolVar(&f.mfa, "mfa", false, "Require multi-factor authentication (deprecated)")
	_ = fs.MarkDeprecated("identity", "pass identities as IDENTITY_OR_DOMAIN arguments instead")
	_ = fs.MarkDeprecated("domain", "pass the domain as an IDENTITY_OR_DOMAIN argument instead")
	_ = fs.MarkDeprecated("mfa", "Python's globus-cli has no equivalent; require MFA with an authentication policy (--policy) instead")
	return cmd
}

// sessionUpdate runs `session update` as Python's session_update does: an
// Auth login (Python's requires_login("auth")); exactly one of IDENTITY
// values, --all and --policy (or, for this CLI's earlier option, just
// --mfa); then the user's identity set from userinfo; then the login flow
// with the session parameters for the mode chosen.
func sessionUpdate(cmd *cobra.Command, args []string, f *sessionUpdateFlags) error {
	if err := globusauth.RequireLogin(viper.GetString("profile"), globusauth.ServiceAuth); err != nil {
		return err
	}

	identities := make([]parsedIdentity, 0, len(args)+len(f.identities)+1)
	for _, v := range args {
		identities = append(identities, parseIdentity(v))
	}
	for _, v := range f.identities {
		identities = append(identities, parseIdentity(v))
	}
	if f.domain != "" {
		identities = append(identities, parsedIdentity{value: f.domain, idtype: idtypeDomain})
	}
	policies := commaDelimited(f.policy)

	modes := 0
	for _, set := range []bool{len(identities) > 0, len(policies) > 0, f.all} {
		if set {
			modes++
		}
	}
	if modes > 1 {
		return usageError(cmd, sessionUpdateArgs, "IDENTITY values, --all, and --policy are all mutually exclusive")
	}
	if modes < 1 && !f.mfa {
		return usageError(cmd, sessionUpdateArgs, "Either provide IDENTITY values or use the --all or --policy options")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	doc, err := fetchUserInfo(ctx)
	if err != nil {
		return err
	}
	identitySet, ok := doc["identity_set"].([]interface{})
	if !ok {
		return errors.New(missingIdentitySet)
	}

	sp := &globusauth.SessionParams{Message: sessionUpdateMessage, RequiredMFA: f.mfa}
	switch {
	case f.all:
		for _, entry := range identitySet {
			sp.RequiredIdentities = append(sp.RequiredIdentities, identityField(entry, "sub"))
		}
	case len(policies) > 0:
		sp.RequiredPolicies = policies
	case len(identities) > 0:
		if err := identitySessionParams(cmd, identitySet, identities, sp); err != nil {
			return err
		}
	}

	// As in Python, the flow requests the scopes of a full login, so every
	// service's token is renewed in the updated session, and any --scope.
	var scopes []string
	for _, svc := range globusauth.DefaultLoginServices {
		if s, ok := globusauth.Scope(svc); ok {
			scopes = append(scopes, strings.Fields(s)...)
		}
	}
	scopes = append(scopes, f.scopes...)

	clientID, clientSecret, err := loadClientCreds()
	if err != nil {
		return err
	}
	if _, err := sessionLogin(cmd.Context(), viper.GetString("profile"), clientID, clientSecret, scopes, sp); err != nil {
		return fmt.Errorf("session update failed: %w", err)
	}
	fmt.Fprintln(cmd.OutOrStdout(), sessionUpdateEpilog)
	return nil
}

// identitySessionParams sets sp's required identities (or domains) from
// IDENTITY values, as Python's _update_session_params_identities_case
// does: domains cannot be mixed with IDs and usernames; IDs and usernames
// must be in identitySet, which maps each username to its ID; and every
// value not in the set is named on stderr before the command exits with
// status 1.
func identitySessionParams(cmd *cobra.Command, identitySet []interface{}, identities []parsedIdentity, sp *globusauth.SessionParams) error {
	var ids, usernames, domains []string
	for _, id := range identities {
		switch id.idtype {
		case idtypeIdentity:
			ids = append(ids, id.value)
		case idtypeUsername:
			usernames = append(usernames, id.value)
		default:
			domains = append(domains, id.value)
		}
	}
	if len(domains) > 0 && (len(ids) > 0 || len(usernames) > 0) {
		return usageError(cmd, sessionUpdateArgs, "domain-type identities and user-type identities are mutually exclusive")
	}

	inSet := make(map[string]bool, len(identitySet))
	byUsername := make(map[string]string, len(identitySet))
	for _, entry := range identitySet {
		sub := identityField(entry, "sub")
		inSet[sub] = true
		byUsername[identityField(entry, "username")] = sub
	}

	errOut := cmd.ErrOrStderr()
	missing := false
	for _, id := range ids {
		if !inSet[id] {
			fmt.Fprintf(errOut, "'%s' is not in your identity set\n", id)
			missing = true
		}
	}
	for _, name := range usernames {
		sub, ok := byUsername[name]
		if !ok {
			fmt.Fprintf(errOut, "'%s' is not in your identity set\n", name)
			missing = true
			continue
		}
		ids = append(ids, sub)
	}
	if missing {
		cmd.SilenceErrors = true
		return &output.ExitStatusError{Status: 1, Err: errors.New("identities are not in your identity set")}
	}

	if len(ids) > 0 {
		sp.RequiredIdentities = ids
	} else {
		// "single domain" is the parameter's name even for several domains.
		sp.RequiredSingleDomain = domains
	}
	return nil
}

// identityField returns the string field key of an identity_set entry.
func identityField(entry interface{}, key string) string {
	m, _ := entry.(map[string]interface{})
	s, _ := m[key].(string)
	return s
}

// usageError reports msg as click reports a UsageError a command raises,
// on stderr: the usage line (the command path, [OPTIONS] and args), a
// blank line, and "Error: msg". The Python CLI declares its own -h/--help
// option, so click prints no "Try ... for help." hint. The command exits
// with status 2.
func usageError(cmd *cobra.Command, args, msg string) error {
	fmt.Fprintf(cmd.ErrOrStderr(), "Usage: %s [OPTIONS] %s\n\nError: %s\n", cmd.CommandPath(), args, msg)
	cmd.SilenceErrors = true
	return &output.ExitStatusError{Status: usageErrorStatus, Err: errors.New(msg)}
}

// commaDelimited splits an option value on commas, as Python's
// CommaDelimitedList does: an empty value is an empty list.
func commaDelimited(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, ",")
}

// Identity types, as Python's ParsedIdentity names them.
const (
	idtypeIdentity = "identity"
	idtypeUsername = "username"
	idtypeDomain   = "domain"
)

// parsedIdentity is Python's ParsedIdentity: an IDENTITY value as given,
// and its type.
type parsedIdentity struct {
	value, idtype string
}

// parseIdentity classifies an IDENTITY value as Python's
// IdentityType(allow_domains=True) does: a value uuid.UUID accepts is an
// identity ID, one containing "@" a username, and anything else a domain.
// The value is kept as given.
func parseIdentity(value string) parsedIdentity {
	switch {
	case pyIsUUID(value):
		return parsedIdentity{value, idtypeIdentity}
	case strings.Contains(value, "@"):
		return parsedIdentity{value, idtypeUsername}
	default:
		return parsedIdentity{value, idtypeDomain}
	}
}

// pyIsUUID reports whether Python's uuid.UUID(s) accepts s: with every
// "urn:" and then every "uuid:" removed, braces stripped from both ends and
// every "-" removed, 32 characters that int(s, 16) parses.
func pyIsUUID(s string) bool {
	h := strings.ReplaceAll(s, "urn:", "")
	h = strings.ReplaceAll(h, "uuid:", "")
	h = strings.Trim(h, "{}")
	h = strings.ReplaceAll(h, "-", "")
	return utf8.RuneCountInString(h) == 32 && pyIsHexInt(h)
}

// pyIsHexInt reports whether Python's int(s, 16) parses s. Python maps
// Unicode whitespace to spaces and Unicode decimal digits to ASCII digits,
// then accepts surrounding whitespace, a sign, a 0x prefix (optionally
// followed by one underscore) and hex digits with single underscores
// between them.
func pyIsHexInt(s string) bool {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		case unicode.IsDigit(r):
			b.WriteByte('0' + decimalValue(r))
		default:
			return false
		}
	}
	t := strings.Trim(b.String(), " \t\n\v\f\r")
	if strings.HasPrefix(t, "+") || strings.HasPrefix(t, "-") {
		t = t[1:]
	}
	if len(t) >= 2 && t[0] == '0' && (t[1] == 'x' || t[1] == 'X') {
		t = strings.TrimPrefix(t[2:], "_")
	}
	if t == "" || t[0] == '_' || t[len(t)-1] == '_' || strings.Contains(t, "__") {
		return false
	}
	return strings.Trim(t, "0123456789abcdefABCDEF_") == ""
}

// decimalValue returns the value of r, a Unicode decimal digit (category
// Nd). Unicode encodes each script's digits 0 to 9 as a contiguous run, and
// the runs of a range in unicode.Nd follow one another from its first code
// point.
func decimalValue(r rune) byte {
	for _, rg := range unicode.Nd.R16 {
		if lo, hi := rune(rg.Lo), rune(rg.Hi); r >= lo && r <= hi {
			return byte((r - lo) % 10)
		}
	}
	for _, rg := range unicode.Nd.R32 {
		if lo, hi := rune(rg.Lo), rune(rg.Hi); r >= lo && r <= hi {
			return byte((r - lo) % 10)
		}
	}
	return 0
}
