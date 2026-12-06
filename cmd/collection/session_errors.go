// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"errors"
	"net/http"
	"strings"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// sessionTimeoutMessage is the message of the MissingLoginError the Python
// CLI's "collection create guest" raises for a high-assurance session
// timeout. The root's error hooks (pkg/errhooks) print it.
const sessionTimeoutMessage = "Session timeout detected; Re-authentication required."

// isSessionTimeoutError reports whether err is the GCS Manager's refusal for
// a high-assurance session that has timed out, as the Python CLI's
// _is_session_timeout_error (collection create guest) detects it: HTTP 403
// with a detail document whose DATA_TYPE starts with "authentication_timeout".
func isSessionTimeoutError(err error) bool {
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		return false
	}
	detail, ok := apiErr.Details["detail"].(map[string]interface{})
	if !ok {
		return false
	}
	dataType, ok := detail["DATA_TYPE"].(string)
	return ok && strings.HasPrefix(dataType, "authentication_timeout")
}
