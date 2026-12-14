// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Sign-ins of Gemini CLI folders (D-0064, every harness with accounts;
// OpenCode lives in opencode.go), read like CodexLogin / ClaudeLogin:
// descriptive fields only, never a token or key.
//
//   Gemini CLI  <GEMINI_CLI_HOME>/.gemini (else ~/.gemini):
//               oauth_creds.json (the Google login: access_token,
//               refresh_token, expiry_date in ms) and google_accounts.json
//               ({"active": e-mail, "old": [...]}); a GEMINI_API_KEY in the
//               folder's .env counts as a stored key.

import (
	"os"
	"path/filepath"
	"time"

	"arkstudio/go/internal/compat/pytext"
)

// GeminiLogin reads a Gemini CLI settings folder (the .gemini folder).
func GeminiLogin(dir string) LoginInfo {
	info := LoginInfo{State: LoginSignedOut}
	state, data := readJSONStructure(filepath.Join(dir, "oauth_creds.json"))
	switch state {
	case "unreadable":
		info.State = LoginUnreadable
	case "present":
		d, _ := asObject(data)
		if d == nil {
			info.State = LoginUnreadable
			break
		}
		access, refresh := strStrip(d.Value("access_token")), strStrip(d.Value("refresh_token"))
		if access == "" && refresh == "" {
			break
		}
		info.State, info.Method = LoginSignedIn, "google"
		if f, ok := pytext.FloatValue(d.Value("expiry_date")); ok && f > 0 {
			at := time.UnixMilli(int64(f)).UTC()
			info.ExpiresAt = at.Format(time.RFC3339)
			if refresh == "" && at.Before(time.Now()) {
				info.State = LoginExpired
			}
		}
	}
	if info.State == LoginSignedIn || info.State == LoginExpired {
		if st, raw := readJSONStructure(filepath.Join(dir, "google_accounts.json")); st == "present" {
			if d, ok := asObject(raw); ok {
				info.Email = cleanField(d.Value("active"), 120)
			}
		}
	}
	if info.State == LoginSignedOut && envFileHasKey(filepath.Join(dir, ".env"), "GEMINI_API_KEY", "GOOGLE_API_KEY") {
		info.State, info.Method = LoginSignedIn, "api_key"
	}
	return info
}

// GeminiHome is the folder that holds the server's own .gemini
// ($GEMINI_CLI_HOME, else home).
func GeminiHome(home string) string {
	if h := pytext.Strip(os.Getenv("GEMINI_CLI_HOME")); h != "" {
		return h
	}
	return home
}
