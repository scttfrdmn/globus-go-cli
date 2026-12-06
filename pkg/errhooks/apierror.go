// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// errorClass is the globus-sdk-python error class of an API error: the
// error_class of the client that made the request.
type errorClass string

const (
	classGlobus   errorClass = "GlobusAPIError"
	classAuth     errorClass = "AuthAPIError"
	classTransfer errorClass = "TransferAPIError"
	classFlows    errorClass = "FlowsAPIError"
	classSearch   errorClass = "SearchAPIError"
	classGroups   errorClass = "GroupsAPIError"
	classTimers   errorClass = "TimersAPIError"
	classCompute  errorClass = "ComputeAPIError"
	classGCS      errorClass = "GCSAPIError"
)

// serviceHosts maps the hosts of the services' API URLs (the SDK's client
// defaults, and Python's Flows URL) to their error classes.
var serviceHosts = map[string]errorClass{
	"auth.globus.org":           classAuth,
	"transfer.api.globus.org":   classTransfer,
	"flows.globus.org":          classFlows,
	"flows.automate.globus.org": classFlows,
	"search.api.globus.org":     classSearch,
	"groups.api.globus.org":     classGroups,
	"timer.automate.globus.org": classTimers,
	"compute.api.globus.org":    classCompute,
}

// classOf returns the error class for the service e's request went to: by
// host, and otherwise GCSAPIError for a GCS Manager API path (/api/...).
func classOf(e *core.APIError) errorClass {
	if e.HTTPResponse == nil || e.HTTPResponse.Request == nil || e.HTTPResponse.Request.URL == nil {
		return classGlobus
	}
	u := e.HTTPResponse.Request.URL
	if class, ok := serviceHosts[strings.ToLower(u.Hostname())]; ok {
		return class
	}
	if strings.HasPrefix(u.Path, "/api/") {
		return classGCS
	}
	return classGlobus
}

// apiError is an API error as globus-sdk-python's GlobusAPIError (and the
// service's subclass) reads the response.
type apiError struct {
	class  errorClass
	status int
	// hasJSON is false when Python's raw_json is None: the response is not
	// JSON (by Content-Type) or does not parse.
	hasJSON bool
	// raw is the JSON document: the response body when the SDK kept it
	// (core.APIError keeps it as the Message when the document has no
	// "message"), and otherwise the parsed document re-encoded, which loses
	// its key order.
	raw []byte
	// doc is raw_json when it is an object, else nil.
	doc map[string]interface{}

	code      *string
	messages  []string
	requestID *string
	errors    []subdocument
	// errorData is SearchAPIError's error_data (nil for None).
	errorData interface{}
}

// newAPIError reads e as globus-sdk-python would. It returns nil for an
// error that did not come from a response (no HTTP response and no parsed
// document), which has no Python counterpart.
func newAPIError(e *core.APIError) *apiError {
	if e.HTTPResponse == nil && e.Details == nil {
		return nil
	}
	a := &apiError{class: classOf(e), status: e.StatusCode}
	a.loadJSON(e)
	if a.doc != nil {
		a.parse(e)
	}
	return a
}

// loadJSON sets raw, doc and hasJSON as GlobusAPIError.raw_json is read:
// only a response with a JSON Content-Type (application/json or
// application/*+json) has a document.
func (a *apiError) loadJSON(e *core.APIError) {
	if e.HTTPResponse != nil && !jsonMimetype(e.HTTPResponse.Header.Get("Content-Type")) {
		return
	}
	body := []byte(e.Message)
	if e.Details != nil {
		a.hasJSON, a.doc = true, e.Details
		var doc map[string]interface{}
		if json.Unmarshal(body, &doc) == nil && reflect.DeepEqual(doc, e.Details) {
			a.raw = body
		} else {
			a.raw, _ = json.Marshal(e.Details)
		}
		return
	}
	// A document that is not an object (the SDK parses only objects).
	var doc interface{}
	if json.Unmarshal(body, &doc) == nil && doc != nil {
		a.hasJSON, a.raw = true, body
	}
}

// mimetype returns the media type of a Content-Type value.
func mimetype(contentType string) string {
	mt, _, _ := strings.Cut(contentType, ";")
	return strings.TrimSpace(mt)
}

// jsonMimetype reports whether contentType is a JSON media type, as
// GlobusAPIError._json_mimetype decides.
func jsonMimetype(contentType string) bool {
	mt := mimetype(contentType)
	return mt == "application/json" || (strings.HasPrefix(mt, "application/") && strings.HasSuffix(mt, "+json"))
}

// message is GlobusAPIError.message: the messages joined with "; ", or nil
// if there are none.
func (a *apiError) message() *string {
	if len(a.messages) == 0 {
		return nil
	}
	m := strings.Join(a.messages, "; ")
	return &m
}

// subdocument is globus-sdk-python's ErrorSubdocument: an error document
// and the fields its message is read from.
type subdocument struct {
	raw           map[string]interface{}
	messageFields []string
}

var (
	// defaultMessageFields is ErrorSubdocument.DEFAULT_MESSAGE_FIELDS.
	defaultMessageFields = []string{"detail", "title"}
	// apiMessageFields is GlobusAPIError.MESSAGE_FIELDS.
	apiMessageFields = []string{"message", "detail", "title"}
)

// message is the first of the message fields that is a string.
func (d subdocument) message() (string, bool) {
	for _, f := range d.messageFields {
		if s, ok := d.raw[f].(string); ok {
			return s, true
		}
	}
	return "", false
}

// code is the document's code, if it is a string.
func (d subdocument) code() (string, bool) {
	s, ok := d.raw["code"].(string)
	return s, ok
}

// subdocuments wraps each document with the given message fields.
func subdocuments(docs []map[string]interface{}, fields []string) []subdocument {
	out := make([]subdocument, len(docs))
	for i, d := range docs {
		out[i] = subdocument{raw: d, messageFields: fields}
	}
	return out
}

// listOfObjects returns v as a list of objects (globus-sdk-python's
// is_list_of(v, dict)); an empty list qualifies.
func listOfObjects(v interface{}) ([]map[string]interface{}, bool) {
	items, ok := v.([]interface{})
	if !ok {
		return nil, false
	}
	out := make([]map[string]interface{}, len(items))
	for i, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok {
			return nil, false
		}
		out[i] = m
	}
	return out, true
}

// stringList returns v as a list of strings (is_list_of(v, str)); an empty
// list qualifies.
func stringList(v interface{}) ([]string, bool) {
	items, ok := v.([]interface{})
	if !ok {
		return nil, false
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

// uniqueCode is _extract_code_from_error_array: the code all documents that
// have one share, or nil.
func uniqueCode(docs []subdocument) *string {
	codes := map[string]bool{}
	var last string
	for _, d := range docs {
		if c, ok := d.code(); ok {
			codes[c], last = true, c
		}
	}
	if len(codes) == 1 {
		return &last
	}
	return nil
}

// messagesOf is _extract_messages_from_error_array.
func messagesOf(docs []subdocument) []string {
	var out []string
	for _, d := range docs {
		if m, ok := d.message(); ok {
			out = append(out, m)
		}
	}
	return out
}

// parse reads code, messages, request_id and errors from the document as
// GlobusAPIError._parse_response does: JSON:API, "type zero" or undefined
// format, then the service class's post-parse hook.
func (a *apiError) parse(e *core.APIError) {
	contentType := ""
	if e.HTTPResponse != nil {
		contentType = e.HTTPResponse.Header.Get("Content-Type")
	}
	switch {
	case mimetype(contentType) == "application/vnd.api+json":
		if docs, ok := listOfObjects(a.doc["errors"]); ok && len(docs) > 0 {
			a.errors = subdocuments(docs, defaultMessageFields)
			a.code = uniqueCode(a.errors)
			a.messages = messagesOf(a.errors)
		} else {
			a.parseUndefined()
		}
	case a.isTypeZero():
		code, message := a.doc["code"].(string), a.doc["message"].(string)
		a.code, a.messages = &code, []string{message}
		if rid, ok := a.doc["request_id"].(string); ok {
			a.requestID = &rid
		}
		a.errors = subdocuments(a.rootOrErrors(), apiMessageFields)
	default:
		a.parseUndefined()
	}
	a.postParse()
}

// isTypeZero reports whether the document is a "type zero" error: string
// code and message, and a string request_id if any.
func (a *apiError) isTypeZero() bool {
	if _, ok := a.doc["code"].(string); !ok {
		return false
	}
	if _, ok := a.doc["message"].(string); !ok {
		return false
	}
	if rid, present := a.doc["request_id"]; present {
		if _, ok := rid.(string); !ok {
			return false
		}
	}
	return true
}

// rootOrErrors returns the document's "errors" if it is a list of objects,
// and otherwise the document itself as the only error.
func (a *apiError) rootOrErrors() []map[string]interface{} {
	if docs, ok := listOfObjects(a.doc["errors"]); ok {
		return docs
	}
	return []map[string]interface{}{a.doc}
}

// parseUndefined is _parse_undefined_error_format, with the FlowsAPIError
// and TimersAPIError overrides.
func (a *apiError) parseUndefined() {
	switch a.class {
	case classFlows:
		if errDoc, ok := a.doc["error"].(map[string]interface{}); ok {
			a.errors = subdocuments([]map[string]interface{}{errDoc}, defaultMessageFields)
			a.code = uniqueCode(a.errors)
			if details, ok := listOfObjects(errDoc["detail"]); ok {
				a.messages = nil
				for _, d := range details {
					if msg, ok := d["msg"].(string); ok {
						a.messages = append(a.messages, msg)
					}
				}
			} else {
				a.messages = messagesOf(a.errors)
			}
			return
		}
	case classTimers:
		if errDoc, ok := a.doc["error"].(map[string]interface{}); ok {
			a.errors = subdocuments([]map[string]interface{}{errDoc}, defaultMessageFields)
			a.code = uniqueCode(a.errors)
			a.messages = messagesOf(a.errors)
			return
		}
		if details, ok := listOfObjects(a.doc["detail"]); ok {
			a.errors = subdocuments(details, []string{"msg"})
			a.code = uniqueCode(a.errors)
			for _, d := range a.errors {
				msg, ok := d.message()
				if !ok {
					continue
				}
				if loc, ok := stringList(d.raw["loc"]); ok {
					a.messages = append(a.messages, msg+": "+strings.Join(loc, "."))
				}
			}
			return
		}
	}

	a.errors = subdocuments(a.rootOrErrors(), apiMessageFields)
	if code, ok := a.doc["code"].(string); ok {
		a.code = &code
	} else if len(a.errors) > 0 {
		a.code = uniqueCode(a.errors)
	}
	if len(a.errors) > 0 {
		a.messages = messagesOf(a.errors)
	} else {
		a.messages = messagesOf(subdocuments([]map[string]interface{}{a.doc}, apiMessageFields))
	}
}

// postParse is the service class's _post_parse_hook: AuthAPIError takes the
// request_id from the errors' single "id", SearchAPIError keeps error_data.
func (a *apiError) postParse() {
	switch a.class {
	case classAuth:
		ids := map[string]interface{}{}
		for _, d := range a.errors {
			id, present := d.raw["id"]
			if !present || id == nil {
				continue
			}
			key, _ := json.Marshal(id)
			ids[string(key)] = id
		}
		if len(ids) == 1 {
			for _, id := range ids {
				if s, ok := id.(string); ok {
					a.requestID = &s
				}
			}
		}
	case classSearch:
		a.errorData = a.doc["error_data"]
	}
}

// pyOptional is Python's str() of an optional string: None when nil.
func pyOptional(s *string) string {
	if s == nil {
		return "None"
	}
	return *s
}

// statusText is the HTTP status as Python prints the int.
func (a *apiError) statusText() string { return strconv.Itoa(a.status) }
