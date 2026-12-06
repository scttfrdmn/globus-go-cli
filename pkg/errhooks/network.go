// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// networkError is a failed request as globus-sdk-python reports it: the
// NetworkError subclass convert_request_exception picks, and its message.
type networkError struct {
	class, message string
}

// newNetworkError classifies e, the SDK's error for a request that got no
// response, as convert_request_exception classifies the requests exception:
// a timeout while connecting, another timeout, a connection error (refused,
// reset, DNS, TLS), or another request error. It returns nil for a
// NetworkError that is not a failed request (e.g. a cancelled context, or
// retries exhausted on an error status, which Python reports as the API
// error).
func newNetworkError(e *core.NetworkError) *networkError {
	var urlErr *url.Error
	if !errors.As(e.Err, &urlErr) || errors.Is(urlErr, context.Canceled) {
		return nil
	}
	var opErr *net.OpError
	isOp := errors.As(urlErr, &opErr)
	switch {
	case urlErr.Timeout() && isOp && opErr.Op == "dial":
		return &networkError{"GlobusConnectionTimeoutError", "ConnectTimeoutError on request"}
	case urlErr.Timeout():
		return &networkError{"GlobusTimeoutError", "TimeoutError on request"}
	case isOp || isConnectionError(urlErr):
		return &networkError{"GlobusConnectionError", "ConnectionError on request"}
	}
	return &networkError{"NetworkError", "NetworkError on request"}
}

// isConnectionError reports whether err is one requests reports as a
// ConnectionError: a DNS failure, a connection closed early, or a TLS
// failure.
func isConnectionError(err error) bool {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	return errors.As(err, &dnsErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.As(err, &certErr) || errors.As(err, &recordErr) || errors.As(err, &unknownAuthority) ||
		errors.As(err, &hostnameErr) || errors.As(err, &invalidCert)
}
