// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// contentTypes are the --content-type choices, as in the Python CLI.
var contentTypes = []string{"json", "form", "text", "none", "auto"}

// errScopeString is Python's usage error for --scope-string. Python honors the
// option only for a client-credentials login (GLOBUS_CLI_CLIENT_ID and
// GLOBUS_CLI_CLIENT_SECRET); the Go CLI only has user logins, so it always
// refuses it.
var errScopeString = errors.New("Scope requirements (--scope-string) are currently only supported for confidential-client authorized calls.")

// requestFlags are the request options shared by every api subcommand. Their
// names, defaults and meaning follow Python globus-cli 3.45.0's `globus api`.
type requestFlags struct {
	queryParams    []string
	legacyQuery    []string
	headers        []string
	body           string
	bodyFile       string
	contentType    string
	allowErrors    bool
	allowRedirects bool
	noRetry        bool
	scopeStrings   []string
}

// bind registers the shared flags on c.
func (f *requestFlags) bind(c *cobra.Command) {
	fs := c.Flags()
	fs.StringArrayVarP(&f.queryParams, "query-param", "Q", nil,
		"A query parameter, given as `Key=Value`. Use this option multiple times to pass multiple query parameters.")
	// --query is the Go CLI's earlier spelling of --query-param. It is kept,
	// hidden, so existing scripts still work.
	fs.StringArrayVar(&f.legacyQuery, "query", nil, "Alias for --query-param")
	_ = fs.MarkHidden("query")
	fs.StringVar(&f.contentType, "content-type", "auto",
		"Use a specific Content-Type header for the request: `json|form|text|none|auto`. "+
			"The default (auto) detects a content type from the data being included in the request body, "+
			"while the other names refer to common data encodings. "+
			"Any explicit Content-Type header set via '--header' will override this")
	fs.StringArrayVarP(&f.headers, "header", "H", nil,
		"A header, specified as `Key:Value` (one space after the colon is dropped, so 'Key: Value' works). "+
			"Use this option multiple times to pass multiple headers.")
	fs.StringVar(&f.body, "body", "", "A request body to include, as `text`")
	fs.StringVar(&f.bodyFile, "body-file", "",
		"A request body to include, as a file (`FILENAME`, or - for stdin). Mutually exclusive with --body")
	fs.BoolVar(&f.allowErrors, "allow-errors", false,
		"Allow error responses (4xx and 5xx) to be displayed without triggering normal error handling")
	fs.BoolVarP(&f.allowRedirects, "allow-redirects", "L", false,
		"If the server responds with a redirect (a 3xx response with a Location header), follow the redirect. "+
			"By default, redirects are not followed. Also spelled --location")
	fs.BoolVar(&f.allowRedirects, "location", false, "Alias for --allow-redirects")
	_ = fs.MarkHidden("location")
	fs.BoolVar(&f.noRetry, "no-retry", false, "Disable built-in request retries")
	fs.StringArrayVar(&f.scopeStrings, "scope-string", nil,
		"A scope `string` that will be used when making the api call. "+
			"At present, only supported for confidential-client based authorization "+
			"(a client-credentials login, which the Go CLI does not have, so it is always rejected). "+
			"Pass this option multiple times to specify multiple scopes.")
}

// rawRequest validates the flags and builds the request for METHOD rawPath.
// resolvePath, if set, maps the path (without its query string) onto the
// request path. Everything is checked here, before any login or network call.
func (f *requestFlags) rawRequest(cmd *cobra.Command, method, rawPath string, resolvePath func(string) string) (*core.RawRequest, error) {
	if !slices.Contains(contentTypes, f.contentType) {
		return nil, fmt.Errorf("invalid --content-type %q: must be one of %s", f.contentType, strings.Join(contentTypes, ", "))
	}

	// Separate any query string embedded in PATH from the path itself, then
	// merge in the repeated -Q/--query-param Key=Value entries.
	path := rawPath
	query := url.Values{}
	if i := strings.IndexByte(rawPath, '?'); i >= 0 {
		path = rawPath[:i]
		embedded, err := url.ParseQuery(rawPath[i+1:])
		if err != nil {
			return nil, fmt.Errorf("invalid query string in path: %w", err)
		}
		for k, vs := range embedded {
			for _, v := range vs {
				query.Add(k, v)
			}
		}
	}
	for _, q := range append(append([]string{}, f.queryParams...), f.legacyQuery...) {
		k, v, found := strings.Cut(q, "=")
		if !found {
			return nil, fmt.Errorf("invalid --query-param %q: invalid query param, expected Key=Value", q)
		}
		query.Add(k, v)
	}
	if len(query) == 0 {
		query = nil
	}
	if resolvePath != nil {
		path = resolvePath(path)
	}

	// Headers are 'Key: Value', split at the first colon, dropping one space
	// after it. A later header replaces an earlier one with the same name.
	var headers http.Header
	for _, h := range f.headers {
		k, v, found := strings.Cut(h, ":")
		if !found {
			return nil, fmt.Errorf("invalid --header %q: invalid header param, expected Key:Value", h)
		}
		if headers == nil {
			headers = http.Header{}
		}
		headers.Set(k, strings.TrimPrefix(v, " "))
	}

	if cmd.Flags().Changed("body") && cmd.Flags().Changed("body-file") {
		return nil, errors.New("--body and --body-file are mutually exclusive")
	}
	if len(f.scopeStrings) > 0 {
		return nil, errScopeString
	}

	// With neither --body nor --body-file there is no body at all; an empty
	// --body sends an empty one.
	var body []byte
	hasBody := false
	switch {
	case cmd.Flags().Changed("body"):
		body, hasBody = []byte(f.body), true
	case cmd.Flags().Changed("body-file"):
		data, err := readBodyFile(cmd.InOrStdin(), f.bodyFile)
		if err != nil {
			return nil, err
		}
		body, hasBody = data, true
	}

	req := &core.RawRequest{
		Method:      strings.ToUpper(method),
		Path:        path,
		Query:       query,
		Headers:     headers,
		NoRetry:     f.noRetry,
		NoRedirects: !f.allowRedirects,
		AllowErrors: f.allowErrors,
	}
	// Any -H Content-Type is applied over this, so it wins.
	if f.contentType != "none" {
		req.ContentType = detectContentType(f.contentType, body, hasBody)
	}
	if hasBody {
		req.Body = bytes.NewReader(body)
	}
	return req, nil
}

// readBodyFile reads --body-file ("-" is stdin). Like Python, which reads it
// as a text file, it translates \r\n and \r line endings to \n.
func readBodyFile(stdin io.Reader, name string) ([]byte, error) {
	var data []byte
	var err error
	if name == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(name)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read --body-file: %w", err)
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(data, []byte("\r"), []byte("\n")), nil
}

// detectContentType maps a --content-type choice to a Content-Type header
// value, or "" for none. "auto" sends application/json for a JSON body and
// application/x-www-form-urlencoded for a single line containing "=", as the
// Python CLI does.
func detectContentType(choice string, body []byte, hasBody bool) string {
	switch choice {
	case "json":
		return "application/json"
	case "form":
		return "application/x-www-form-urlencoded"
	case "text":
		return "text/plain"
	case "auto":
		if !hasBody {
			return ""
		}
		if json.Valid(body) {
			return "application/json"
		}
		if trimmed := bytes.TrimSpace(body); !bytes.Contains(trimmed, []byte("\n")) && bytes.Contains(trimmed, []byte("=")) {
			return "application/x-www-form-urlencoded"
		}
	}
	return ""
}

// send issues req with a client built from cfg and prints the response.
func send(ctx context.Context, cmd *cobra.Command, cfg *core.Config, req *core.RawRequest) error {
	client, err := core.NewClient(cfg)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	resp, err := client.DoRawRequest(ctx, req)
	if err != nil {
		// An error status is an *core.APIError, so --map-http-status applies.
		return fmt.Errorf("request failed: %w", err)
	}
	return printResponse(cmd.OutOrStdout(), resp)
}

// printResponse prints resp as the Python CLI does. With -v the status line
// and headers come first. An error response (reached only with
// --allow-errors) is printed as its raw body in every format. Otherwise text
// output is the raw body, JSON output the pretty-printed document (null if
// the body is not JSON), and unix output the document's lines.
func printResponse(out io.Writer, resp *core.RawResponse) error {
	if viper.GetBool("verbose") && !viper.GetBool("quiet") {
		writeStatusAndHeaders(out, resp)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		_, err := fmt.Fprintln(out, string(resp.Body))
		return err
	}

	formatter := output.NewFormatter(viper.GetString("format"), out)
	switch formatter.Format {
	case output.FormatText:
		_, err := fmt.Fprintln(out, string(resp.Body))
		return err
	case output.FormatJSON:
		return formatter.FormatOutput(responseData(resp.Body), nil)
	default:
		data := responseData(resp.Body)
		if data == nil {
			// Python's unix printer renders a missing document as None.
			_, err := fmt.Fprintln(out, "None")
			return err
		}
		return formatter.FormatOutput(data, nil)
	}
}

// writeStatusAndHeaders reconstructs the status line and prints the response
// headers, then a blank line, as Python does under --verbose. Headers are
// sorted by name; repeated values are joined with ", ".
func writeStatusAndHeaders(out io.Writer, resp *core.RawResponse) {
	fmt.Fprintf(out, "HTTP/1.1 %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	names := make([]string, 0, len(resp.Header))
	for name := range resp.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(out, "%s: %s\n", name, strings.Join(resp.Header[name], ", "))
	}
	fmt.Fprintln(out)
}

// responseData decodes body the way Python's GlobusHTTPResponse.data does: the
// JSON document, or nil if the body is empty or not a single JSON value.
// Numbers print as Python re-encodes them: integers exactly, however large,
// and floats in Python's repr form (1.50 is 1.5, 2.0 stays 2.0).
func responseData(body []byte) interface{} {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var data interface{}
	if err := dec.Decode(&data); err != nil {
		return nil
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil
	}
	return pythonNumbers(data)
}

// pythonNumbers rewrites the float literals in v (decoded with UseNumber) to
// Python's float repr, leaving integer literals as they are.
func pythonNumbers(v interface{}) interface{} {
	switch v := v.(type) {
	case map[string]interface{}:
		for k, item := range v {
			v[k] = pythonNumbers(item)
		}
	case []interface{}:
		for i, item := range v {
			v[i] = pythonNumbers(item)
		}
	case json.Number:
		if strings.ContainsAny(string(v), ".eE") {
			if f, err := v.Float64(); err == nil && !math.IsInf(f, 0) {
				return json.Number(pyFloatRepr(f))
			}
		}
	}
	return v
}

// pyFloatRepr formats a finite f as Python's repr(float) does: the shortest
// digits that round-trip, in fixed notation with at least one fractional
// digit, or in exponent notation (two-digit exponent) when the decimal
// exponent is below -4 or above 15.
func pyFloatRepr(f float64) string {
	// "-d.ddde±XX": split into sign, digits and the decimal point position.
	s := strconv.FormatFloat(f, 'e', -1, 64)
	sign := ""
	if s[0] == '-' {
		sign, s = "-", s[1:]
	}
	mantissa, expStr, _ := strings.Cut(s, "e")
	exp, _ := strconv.Atoi(expStr)
	digits := strings.Replace(mantissa, ".", "", 1)
	point := exp + 1 // digits before the decimal point

	if point <= -4 || point > 16 {
		m := digits[:1]
		if len(digits) > 1 {
			m += "." + digits[1:]
		}
		esign := "+"
		if exp < 0 {
			esign, exp = "-", -exp
		}
		return fmt.Sprintf("%s%se%s%02d", sign, m, esign, exp)
	}
	switch {
	case point <= 0:
		return sign + "0." + strings.Repeat("0", -point) + digits
	case point >= len(digits):
		return sign + digits + strings.Repeat("0", point-len(digits)) + ".0"
	default:
		return sign + digits[:point] + "." + digits[point:]
	}
}
