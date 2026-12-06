// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jmespath/go-jmespath"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/identity"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// recordField is a field of a Python CLI record (termio.Field): a display
// name, a JMESPath expression into the response document, and the formatter
// for the value found there (nil when the key is missing or null).
type recordField struct {
	name   string
	key    *jmespath.JMESPath
	format func(interface{}) string
}

// field returns a recordField; key must be a valid JMESPath expression.
func field(name, key string, format func(interface{}) string) recordField {
	return recordField{name: name, key: jmespath.MustCompile(key), format: format}
}

// recordFields builds the fields of a record for a response document,
// registering the document's principals with names for a batched lookup, as
// the Python CLI's *_format_fields functions do.
type recordFields func(doc map[string]interface{}, names *identity.Names) []recordField

// flowFields are the Python CLI's flow_format_fields
// (globus_cli/commands/flows/_fields.py), the record of a flow. Like its
// FlowPrincipalFormatter, they register the owner, administrators, viewers,
// run managers and run monitors for one batched lookup; starters are looked
// up as they are rendered.
func flowFields(doc map[string]interface{}, names *identity.Names) []recordField {
	addPrincipals(names, doc["flow_owner"])
	for _, key := range []string{"flow_administrators", "flow_viewers", "run_managers", "run_monitors"} {
		addPrincipalList(names, doc[key])
	}
	principal := principalFormat(names)
	principals := arrayFormat(principal)
	csvList := arrayFormat(strFormat)

	return []recordField{
		field("Flow ID", "id", strFormat),
		field("Title", "title", strFormat),
		field("Subtitle", "subtitle", strFormat),
		field("Description", "description", strFormat),
		field("Keywords", "keywords", csvList),
		field("Owner", "flow_owner", principal),
		field("High Assurance", "authentication_policy_id", fuzzyBoolFormat),
		field("Authentication Policy ID", "authentication_policy_id", strFormat),
		field("Subscription ID", "subscription_id", strFormat),
		field("Created At", "created_at", dateFormat),
		field("Updated At", "updated_at", dateFormat),
		field("Administrators", "flow_administrators", principals),
		field("Viewers", "flow_viewers", principals),
		field("Starters", "flow_starters", principals),
		field("Run Managers", "run_managers", principals),
		field("Run Monitors", "run_monitors", principals),
	}
}

// deletedFlowFields are the fields of the Python CLI's flows delete: whether
// the flow was deleted, then the flow's record.
func deletedFlowFields(doc map[string]interface{}, names *identity.Names) []recordField {
	return append([]recordField{field("Deleted", "DELETED", boolFormat)}, flowFields(doc, names)...)
}

// runFields are the Python CLI's flow_run_format_fields, the record of a
// run. Like its FlowRunPrincipalFormatter, they register the run owner,
// managers and monitors for one batched lookup. The flow's subtitle,
// description and keywords are shown when the document has a
// flow_description (run show --include-flow-description).
func runFields(doc map[string]interface{}, names *identity.Names) []recordField {
	addPrincipals(names, doc["run_owner"])
	addPrincipalList(names, doc["run_managers"])
	addPrincipalList(names, doc["run_monitors"])
	principal := principalFormat(names)
	principals := arrayFormat(principal)
	csvList := arrayFormat(strFormat)

	fields := []recordField{
		field("Run ID", "run_id", strFormat),
		field("Run Label", "label", strFormat),
		field("Run Tags", "tags", csvList),
		field("Status", "status", strFormat),
		field("Started At", "start_time", dateFormat),
		field("Completed At", "completion_time", dateFormat),
		field("Flow ID", "flow_id", strFormat),
		field("Flow Title", "flow_title", strFormat),
	}
	if _, ok := doc["flow_description"]; ok {
		fields = append(fields,
			field("Flow Subtitle", "flow_description.subtitle", strFormat),
			field("Flow Description", "flow_description.description", strFormat),
			field("Flow Keywords", "flow_description.keywords", csvList),
		)
	}
	return append(fields,
		field("Run Owner", "run_owner", principal),
		field("Run Managers", "run_managers", principals),
		field("Run Monitors", "run_monitors", principals),
	)
}

// addPrincipals registers the principal URNs among values with names.
func addPrincipals(names *identity.Names, values ...interface{}) {
	for _, v := range values {
		if s, ok := v.(string); ok {
			names.AddPrincipals(s)
		}
	}
}

// addPrincipalList registers the principal URNs in a JSON array with names.
func addPrincipalList(names *identity.Names, list interface{}) {
	if items, ok := list.([]interface{}); ok {
		addPrincipals(names, items...)
	}
}

// displayRecord prints a response document as the Python CLI's
// display(response, fields=fields, text_mode=display.RECORD) does: -F json
// prints the document as returned (keys sorted, as json.dumps(data,
// indent=2, sort_keys=True) writes it), as do --jmespath and the other
// formats; text prints the record of fields, principals resolved to
// usernames through Auth.
func displayRecord(ctx context.Context, cmd *cobra.Command, raw json.RawMessage, fields recordFields) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc interface{}
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}

	out := cmd.OutOrStdout()
	f := output.NewFormatter(viper.GetString("format"), out)
	if f.Format != output.FormatText {
		if err := f.FormatOutput(doc, nil); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		return nil
	}

	obj, _ := doc.(map[string]interface{})
	names := identity.NewNames(ctx, true, getAuthClient)
	fs := fields(obj, names)
	rec := make([]output.RecordField, len(fs))
	for i, fl := range fs {
		// A key that does not match (a missing key or parent) yields nil,
		// which the formatters print as None.
		value, _ := fl.key.Search(doc)
		rec[i] = output.RecordField{Name: fl.name, Value: fl.format(value)}
	}
	if err := names.Err(); err != nil {
		return err
	}
	return output.WriteRecord(out, rec)
}

// The formatters below are the Python CLI's termio formatters. Each prints
// None for a missing or null value (except FuzzyBool, which parses null),
// and a value it cannot parse as Python's str() does (the Python formatter
// also warns on stderr).

// strFormat is formatters.Str: str(value).
func strFormat(v interface{}) string { return pyStr(v) }

// boolFormat is formatters.Bool: True or False for a boolean.
func boolFormat(v interface{}) string { return pyStr(v) }

// fuzzyBoolFormat is formatters.FuzzyBool: True when the value is truthy in
// Python (null, false, 0, "" and empty arrays and objects are not), False
// otherwise.
func fuzzyBoolFormat(v interface{}) string {
	if pyTruthy(v) {
		return "True"
	}
	return "False"
}

// arrayFormat is formatters.ArrayFormatter(delimiter=", ",
// element_formatter=elem): the elements, each formatted with elem, joined
// with ", ".
func arrayFormat(elem func(interface{}) string) func(interface{}) string {
	return func(v interface{}) string {
		list, ok := v.([]interface{})
		if !ok {
			return pyStr(v)
		}
		items := make([]string, len(list))
		for i, item := range list {
			items[i] = elem(item)
		}
		return strings.Join(items, ", ")
	}
}

// principalFormat is the Python CLI's PrincipalURNFormatter: an identity URN
// as the identity's username (its bare ID when Auth does not know it), a
// group URN as "Globus Group (ID)", and any other string as is.
func principalFormat(names *identity.Names) func(interface{}) string {
	return func(v interface{}) string {
		s, ok := v.(string)
		if !ok {
			return pyStr(v)
		}
		return names.Principal(s)
	}
}

// pyStr renders a JSON value decoded from a response document as Python's
// str() does for the scalars these documents hold: a missing key or null as
// None, a string as is, a boolean as True or False, and a number as Python
// prints the value json.loads gives for it. Objects and arrays, which these
// fields do not hold, print as compact JSON.
func pyStr(v interface{}) string {
	switch v := v.(type) {
	case nil:
		return "None"
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	default:
		b, err := output.MarshalPython(v, false)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

// pyTruthy reports Python's bool() of a JSON value.
func pyTruthy(v interface{}) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		f, err := v.Float64()
		return err != nil || f != 0
	case []interface{}:
		return len(v) > 0
	case map[string]interface{}:
		return len(v) > 0
	default:
		return true
	}
}
