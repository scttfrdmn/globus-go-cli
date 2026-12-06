// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// timeoutError is a net.Error that timed out.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestNetworkErrorClasses(t *testing.T) {
	failed := func(err error) *core.NetworkError {
		return &core.NetworkError{Operation: "http_request", Err: &url.Error{Op: "Get", URL: "https://transfer.api.globus.org", Err: err}}
	}
	for _, tc := range []struct {
		name         string
		err          *core.NetworkError
		class, label string
	}{
		{"connect timeout", failed(&net.OpError{Op: "dial", Err: timeoutError{}}), "GlobusConnectionTimeoutError", "ConnectTimeoutError on request"},
		{"read timeout", failed(&net.OpError{Op: "read", Err: timeoutError{}}), "GlobusTimeoutError", "TimeoutError on request"},
		{"client timeout", failed(timeoutError{}), "GlobusTimeoutError", "TimeoutError on request"},
		{"refused", failed(&net.OpError{Op: "dial", Err: errors.New("connection refused")}), "GlobusConnectionError", "ConnectionError on request"},
		{"DNS", failed(&net.DNSError{Err: "no such host", Name: "x"}), "GlobusConnectionError", "ConnectionError on request"},
		{"closed early", failed(io.ErrUnexpectedEOF), "GlobusConnectionError", "ConnectionError on request"},
		{"other", failed(errors.New("stopped after 10 redirects")), "NetworkError", "NetworkError on request"},
	} {
		got := newNetworkError(tc.err)
		if got == nil || got.class != tc.class || got.message != tc.label {
			t.Errorf("%s: got %#v, want %s %q", tc.name, got, tc.class, tc.label)
		}
	}
	for _, err := range []*core.NetworkError{
		{Operation: "check_context", Err: context.Canceled},
		failed(context.Canceled),
		{Operation: "http_request", Err: errors.New("retryable HTTP status: 503")},
	} {
		if got := newNetworkError(err); got != nil {
			t.Errorf("%v: got %#v, want nil", err, got)
		}
	}
}

func TestGlobusErrorHook(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.Listener.Addr().String()
	srv.Close() // nothing listens now: the connection is refused
	err := requestError(t, transferHost, "/v0.10/task_list", addr)

	check(t, run(t, "text", err), want{
		stderr: "Globus CLI Error: A Globus Error Occurred.\n" +
			"error_type:       GlobusConnectionError\n" +
			"message:          ConnectionError on request\n",
		status: 1,
	})
	check(t, run(t, "json", err), want{
		stderr: "{\n" +
			"  \"error_name\": \"Globus Error\",\n" +
			"  \"error_type\": \"GlobusConnectionError\",\n" +
			"  \"message\": \"ConnectionError on request\"\n" +
			"}\n",
		status: 1,
	})
}
