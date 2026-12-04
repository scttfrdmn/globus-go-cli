// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
)

// defaultGroupsBaseURL is the Groups API root, the same default
// groups.NewClient applies when the config has no BaseURL.
const defaultGroupsBaseURL = "https://groups.api.globus.org/v2"

// batchMember is one membership record in a batch-action response, e.g. an
// entry of response["add"].
type batchMember struct {
	GroupID    string `json:"group_id"`
	IdentityID string `json:"identity_id"`
	Username   string `json:"username"`
	Role       string `json:"role"`
	Status     string `json:"status"`
}

// batchError is one entry of a batch-action response's errors map.
type batchError struct {
	Code       string `json:"code"`
	Detail     string `json:"detail"`
	IdentityID string `json:"identity_id"`
}

// batchResponse is a decoded POST /groups/{id} response. Globus Groups
// reports a failed action as HTTP 200 with an empty result list for the
// action and an entry under errors[action], so both are kept.
type batchResponse struct {
	// doc is the full response document, printed for --format json/unix and
	// --jmespath.
	doc map[string]interface{}
	// members maps each action (add, accept, ...) to its result records.
	members map[string][]batchMember
	// errors maps each action to the per-identity errors reported for it.
	errors map[string][]batchError
}

// batchMembershipAction POSTs a batch membership document to
// /groups/{groupID} and decodes the per-action results and errors. The SDK's
// BatchMembershipAction decodes the response as a group and so loses both
// (scttfrdmn/globus-go-sdk#88).
func batchMembershipAction(ctx context.Context, groupID string, actions *groups.BatchMembershipActions) (*batchResponse, error) {
	cfg, err := getBatchConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultGroupsBaseURL
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create groups client: %w", err)
	}

	var raw json.RawMessage
	if err := client.DoRequest(ctx, http.MethodPost, "/groups/"+url.PathEscape(groupID), nil, actions, &raw); err != nil {
		return nil, err
	}
	return decodeBatchResponse(raw)
}

// decodeBatchResponse decodes a batch-action response document.
func decodeBatchResponse(raw []byte) (*batchResponse, error) {
	resp := &batchResponse{members: map[string][]batchMember{}}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&resp.doc); err != nil {
		return nil, fmt.Errorf("failed to decode batch membership response: %w", err)
	}

	var parts map[string]json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, fmt.Errorf("failed to decode batch membership response: %w", err)
	}
	for key, part := range parts {
		if key == "errors" {
			if err := json.Unmarshal(part, &resp.errors); err != nil {
				return nil, fmt.Errorf("failed to decode batch membership errors: %w", err)
			}
			continue
		}
		// Every other key is an action's list of member records; skip
		// anything that is not.
		var members []batchMember
		if json.Unmarshal(part, &members) == nil {
			resp.members[key] = members
		}
	}
	return resp, nil
}

// failure returns nil if the response has at least one result for action.
// Otherwise it returns the detail of the first error reported for the action
// or, if there is none, the fallback message (as the Python CLI does).
func (r *batchResponse) failure(action, fallback string) error {
	if len(r.members[action]) > 0 {
		return nil
	}
	if errs := r.errors[action]; len(errs) > 0 && errs[0].Detail != "" {
		return errors.New(errs[0].Detail)
	}
	return errors.New(fallback)
}

// batchAction describes how one command applies and reports a batch action.
type batchAction struct {
	// action is the batch document key whose results are checked.
	action string
	// errPrefix prefixes transport/API errors, e.g. "error adding member".
	errPrefix string
	// fallback is the error when the response has neither results nor an
	// error detail for action.
	fallback string
	// text prints the successful response in text mode.
	text func(w io.Writer, r *batchResponse)
}

// apply POSTs actions to the group and prints the response. It fails when the
// response holds no result for the action, even though the HTTP status was
// 200. JSON and unix output print the full response document.
func (a batchAction) apply(ctx context.Context, cmd *cobra.Command, groupID string, actions *groups.BatchMembershipActions) error {
	resp, err := batchMembershipAction(ctx, groupID, actions)
	if err != nil {
		return fmt.Errorf("%s: %w", a.errPrefix, err)
	}
	if err := resp.failure(a.action, a.fallback); err != nil {
		return err
	}

	formatter := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
	if formatter.Format == output.FormatJSON || formatter.Format == output.FormatUnix {
		return formatter.FormatOutput(resp.doc, nil)
	}
	a.text(cmd.OutOrStdout(), resp)
	return nil
}

// memberRecord returns a text printer for the first result of action, laid
// out as the Python CLI's RECORD fields: Group ID, then the identity ID and
// username under the given labels.
func memberRecord(action, idLabel, usernameLabel string) func(io.Writer, *batchResponse) {
	return func(w io.Writer, r *batchResponse) {
		m := r.members[action][0]
		printRecord(w, [][2]string{
			{"Group ID", m.GroupID},
			{idLabel, m.IdentityID},
			{usernameLabel, m.Username},
		})
	}
}

// identityList prints "<prefix> <id> (<username>)" for a single result, or
// the prefix followed by one indented "<id> (<username>)" line per result.
func identityList(w io.Writer, prefix string, members []batchMember) {
	if len(members) == 1 {
		fmt.Fprintf(w, "%s %s (%s)\n", prefix, members[0].IdentityID, members[0].Username)
		return
	}
	fmt.Fprintln(w, prefix)
	for _, m := range members {
		fmt.Fprintf(w, "  %s (%s)\n", m.IdentityID, m.Username)
	}
}

// printRecord prints key/value pairs as an aligned record, like the Python
// CLI's RECORD text mode.
func printRecord(w io.Writer, fields [][2]string) {
	width := 0
	for _, f := range fields {
		if len(f[0]) > width {
			width = len(f[0])
		}
	}
	for _, f := range fields {
		fmt.Fprintf(w, "%-*s %s\n", width+1, f[0]+":", f[1])
	}
}

// resolveIdentity returns the identity ID for value, which may be an identity
// ID or a username, as the Python CLI's IdentityType and
// maybe_lookup_identity_id accept. A UUID is returned in canonical form; a
// value containing "@" is looked up in Globus Auth (provisioning the identity
// if provision is set). label names the value in the not-found error, e.g.
// "user value".
func resolveIdentity(ctx context.Context, value string, provision bool, label string) (string, error) {
	if id, ok := canonicalUUID(value); ok {
		return id, nil
	}
	if !strings.Contains(value, "@") {
		return "", fmt.Errorf("'%s' does not appear to be a valid identity", value)
	}

	client, err := getAuthClient(ctx)
	if err != nil {
		return "", err
	}
	identities, err := client.GetIdentities(ctx, &auth.GetIdentitiesOptions{
		Usernames: []string{value},
		Provision: provision,
	})
	if err != nil {
		return "", fmt.Errorf("failed to look up identity %q: %w", value, err)
	}
	if len(identities) == 0 || identities[0].ID == "" {
		return "", fmt.Errorf("Couldn't determine identity from %s: %s", label, value)
	}
	return identities[0].ID, nil
}

// memberIDs returns a batch action list naming each identity ID.
func memberIDs(ids ...string) []groups.MemberID {
	out := make([]groups.MemberID, len(ids))
	for i, id := range ids {
		out[i] = groups.MemberID{IdentityID: id}
	}
	return out
}
