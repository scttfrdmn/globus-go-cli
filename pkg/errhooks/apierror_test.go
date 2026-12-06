// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"errors"
	"net/http"
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// parsed returns the apiError the hooks read from err.
func parsed(t *testing.T, err error) *apiError {
	t.Helper()
	var e *core.APIError
	if !errors.As(err, &e) {
		t.Fatalf("not an API error: %#v", err)
	}
	a := newAPIError(e)
	if a == nil {
		t.Fatal("not read as an API error")
	}
	return a
}

func TestAPIErrorParse(t *testing.T) {
	// AuthAPIError takes the request_id from the errors' one "id".
	a := parsed(t, sdkError(t, authHost, "/v2/oauth2/userinfo", jsonResponse(http.StatusUnauthorized, authUnauthorized)))
	if a.class != classAuth || pyOptional(a.code) != "UNAUTHORIZED" || pyOptional(a.message()) != "Call must be authenticated" ||
		pyOptional(a.requestID) != "8e4f5e3c-1b6c-11ee-9b0c-0242ac120002" {
		t.Errorf("auth: %+v", a)
	}
	a = parsed(t, sdkError(t, authHost, "/v2/x", jsonResponse(http.StatusBadRequest, `{"errors": [{"id": "a"}, {"id": "b"}, {}]}`)))
	if a.requestID != nil {
		t.Errorf("mixed ids: request_id %q", *a.requestID)
	}

	// Type zero: code, message and request_id from the document.
	a = parsed(t, sdkError(t, transferHost, "/v0.10/transfer", jsonResponse(http.StatusBadRequest, transferNoTransferItems)))
	if pyOptional(a.code) != "ClientError.BadRequest.NoTransferItems" || pyOptional(a.requestID) != "oUAA6Sq2P" {
		t.Errorf("type zero: %+v", a)
	}
	// A non-string request_id makes it undefined: no request_id.
	a = parsed(t, sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusBadRequest, `{"code": "C", "message": "m", "request_id": 7}`)))
	if pyOptional(a.code) != "C" || pyOptional(a.message()) != "m" || a.requestID != nil {
		t.Errorf("undefined: %+v", a)
	}
	// Undefined with an empty errors list reads the root document.
	a = parsed(t, sdkError(t, groupsHost, "/v2/x", jsonResponse(http.StatusBadRequest, `{"errors": [], "detail": "root"}`)))
	if a.code != nil || pyOptional(a.message()) != "root" {
		t.Errorf("empty errors: %+v", a)
	}
	// An empty message is still a message.
	a = parsed(t, sdkError(t, groupsHost, "/v2/x", jsonResponse(http.StatusBadRequest, `{"detail": ""}`)))
	if m := a.message(); m == nil || *m != "" {
		t.Errorf("empty message: %v", m)
	}
}
