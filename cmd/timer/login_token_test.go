// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package timer

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// TestTimerListUsesConsentedTimersToken checks that timer list authorizes
// with the Timers token `session consent --timer-data-access` stores (#120,
// #127): stored in the login namespace under the Timers resource server,
// granted the Timers scope string as Globus Auth grants it, or stored with
// its dependencies.
func TestTimerListUsesConsentedTimersToken(t *testing.T) {
	for _, scope := range []string{
		"https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer",
		globusauth.TimerScope("9e8d7c6b-5a49-4382-a1b0-c9d8e7f6a5b4"),
	} {
		t.Run(scope, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
			t.Setenv("GLOBUS_CLIENT_ID", "")
			t.Setenv("GLOBUS_CLIENT_SECRET", "")
			viper.Set("profile", "")
			viper.Set("format", "json")
			t.Cleanup(func() { viper.Set("format", "") })

			var auths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/jobs/" {
					t.Errorf("unexpected Timers request %s %s", r.Method, r.URL.Path)
				}
				auths = append(auths, r.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"jobs": []}`)
			}))
			t.Cleanup(srv.Close)
			orig := timersBaseURL
			timersBaseURL = srv.URL
			t.Cleanup(func() { timersBaseURL = orig })

			rs, _ := globusauth.ResourceServer(globusauth.ServiceTimers)
			if err := globusauth.StoreTokens("", time.Now(), globusauth.StoredToken{ResourceServer: rs,
				AccessToken: "at-timer-consent", RefreshToken: "rt-timer-consent", Scope: scope,
				ExpiresIn: 3600, TokenType: "Bearer"}); err != nil {
				t.Fatal(err)
			}
			if err := globusauth.RequireLogin("", globusauth.ServiceTimers); err != nil {
				t.Errorf("the timer commands' login check: %v", err)
			}
			ListCmd.SetOut(&bytes.Buffer{})
			ListCmd.SetErr(io.Discard)
			if err := ListCmd.RunE(ListCmd, nil); err != nil {
				t.Fatal(err)
			}
			if len(auths) != 1 || auths[0] != "Bearer at-timer-consent" {
				t.Errorf("Timers requests authorized with %q; want the consent's token", auths)
			}
		})
	}
}
