// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/jmespath/go-jmespath"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// docField is a field of a Python CLI record (termio.Field): a display name,
// a JMESPath expression into the response document, the formatter for the
// value found there, and whether the value may wrap.
type docField struct {
	name   string
	key    *jmespath.JMESPath
	format func(interface{}) string
	wrap   bool
}

// field returns a docField; key must be a valid JMESPath expression.
func field(name, key string, format func(interface{}) string) docField {
	return docField{name: name, key: jmespath.MustCompile(key), format: format}
}

// wrapped returns a docField whose value may wrap (wrap_enabled).
func wrapped(name, key string) docField {
	f := field(name, key, pyStr)
	f.wrap = true
	return f
}

// subscriptionFields are the Python CLI's SUBSCRIPTION_FIELDS
// (globus_cli/commands/group/_common.py). Its formatters.Bool prints a JSON
// value as str() does: True/False, or None for null.
var subscriptionFields = []docField{
	field("Subscription ID", "subscription_id", pyStr),
	field("BAA", "subscription_info.is_baa", pyStr),
	field("High Assurance", "subscription_info.is_high_assurance", pyStr),
}

// subscriptionInfoFields are the fields get-subscription-info shows, and
// get-by-subscription when the group is not visible.
var subscriptionInfoFields = append([]docField{field("Group ID", "group_id", pyStr)}, subscriptionFields...)

// baseGroupFields are the Python CLI's _BASE_GROUP_RECORD_FIELDS.
var baseGroupFields = []docField{
	field("Name", "name", pyStr),
	wrapped("Description", "description"),
	field("Type", "group_type", pyStr),
	field("Visibility", "policies.group_visibility", pyStr),
	field("Membership Visibility", "policies.group_members_visibility", pyStr),
	field("Session Enforcement", "enforce_session", fuzzyBool("strict", "not strict")),
	field("Join Requests Allowed", "policies.join_requests", pyStr),
	field("Signup Fields", "policies.signup_fields", sortedArray),
	field("Roles", "my_memberships[].role", sortedArray),
	wrapped("Terms and Conditions", "terms_and_conditions"),
}

// groupFields are the Python CLI's GROUP_FIELDS: a group record without a
// subscription.
var groupFields = append([]docField{field("Group ID", "id", pyStr)}, baseGroupFields...)

// groupFieldsWithSubscription are the Python CLI's
// GROUP_FIELDS_W_SUBSCRIPTION: a group record with its subscription.
var groupFieldsWithSubscription = append(append([]docField{field("Group ID", "id", pyStr)}, subscriptionFields...), baseGroupFields...)

// docRecord evaluates fields against doc as the Python CLI's RECORD text mode
// does.
func docRecord(doc interface{}, fields []docField) []output.RecordField {
	rec := make([]output.RecordField, len(fields))
	for i, f := range fields {
		// A key that does not match (e.g. a missing parent) yields nil,
		// which the formatters print as None.
		value, _ := f.key.Search(doc)
		rec[i] = output.RecordField{Name: f.name, Value: f.format(value), Wrap: f.wrap}
	}
	return rec
}

// pyStr formats a JSON value as Python's str() does for the scalars the
// services return: None, True/False, numbers as written, strings as is.
// Objects and arrays, which these fields never hold, print as JSON.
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
	case json.Number:
		return v.String()
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

// fuzzyBool is the Python CLI's FuzzyBoolFormatter: trueStr when the value
// is truthy in Python (null, false, 0, "" and empty arrays/objects are not),
// falseStr otherwise.
func fuzzyBool(trueStr, falseStr string) func(interface{}) string {
	return func(v interface{}) string {
		if pyTruthy(v) {
			return trueStr
		}
		return falseStr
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

// sortedArray is the Python CLI's formatters.SortedArray: the elements
// sorted and comma-joined, None for null, and a non-array value as is.
func sortedArray(v interface{}) string {
	list, ok := v.([]interface{})
	if !ok {
		return pyStr(v)
	}
	items := make([]string, len(list))
	for i, item := range list {
		items[i] = pyStr(item)
	}
	sort.Strings(items)
	return strings.Join(items, ",")
}
