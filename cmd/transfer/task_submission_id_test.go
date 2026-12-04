// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package transfer

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// submissionIDResponse is the Transfer GET /v0.10/submission_id document.
const submissionIDResponse = `{"DATA_TYPE": "submission_id", "value": "9f5a2c3e-1b7d-11ef-9a41-0242ac120002"}`

func TestTaskGenerateSubmissionIDText(t *testing.T) {
	seen := useMockTransfer(t, func(request) string { return submissionIDResponse })
	out, err := execute(t, TaskCmd(), "generate-submission-id")
	if err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 1 || (*seen)[0].Method != "GET" || (*seen)[0].Path != "/v0.10/submission_id" {
		t.Fatalf("unexpected requests: %+v", *seen)
	}
	// Text mode prints only the UUID, so `$(globus task generate-submission-id)` works.
	if out != "9f5a2c3e-1b7d-11ef-9a41-0242ac120002\n" {
		t.Errorf("text output = %q, want the bare UUID", out)
	}
}

func TestTaskGenerateSubmissionIDJSONAndUnix(t *testing.T) {
	useMockTransfer(t, func(request) string { return submissionIDResponse })

	out, err := executeFormat(t, "json", "generate-submission-id")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]string
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if doc["DATA_TYPE"] != "submission_id" || doc["value"] != "9f5a2c3e-1b7d-11ef-9a41-0242ac120002" {
		t.Errorf("unexpected JSON document: %v", doc)
	}

	// The Python unix printer emits the document's values in sorted-key order.
	out, err = executeFormat(t, "unix", "generate-submission-id")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "submission_id\t9f5a2c3e-1b7d-11ef-9a41-0242ac120002" {
		t.Errorf("unix output = %q", out)
	}
}

func TestTaskGenerateSubmissionIDRejectsArgs(t *testing.T) {
	useMockTransfer(t, func(request) string {
		t.Error("no request expected")
		return "{}"
	})
	if _, err := execute(t, TaskCmd(), "generate-submission-id", "extra"); err == nil {
		t.Error("expected an error for a positional argument")
	}
}

// executeFormat runs `task ARGS...` with the given output format and returns
// stdout.
func executeFormat(t *testing.T, format string, args ...string) (string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	cmd := TaskCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}
