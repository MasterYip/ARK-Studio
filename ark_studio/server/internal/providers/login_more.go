// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Sign-ins of Gemini CLI and OpenCode folders (D-0064, every harness with
// accounts), read like CodexLogin / ClaudeLogin: descriptive fields only,
// never a token or key.
//
//   Gemini CLI  <GEMINI_CLI_HOME>/.gemini (else ~/.gemini):
//               oauth_creds.json (the Google login: access_token,
//               refresh_token, expiry_date in ms) and google_accounts.json
//               ({"active": e-mail, "old": [...]}); a GEMINI_API_KEY in the
//               folder's .env counts as a stored key.
//   OpenCode    <XDG_DATA_HOME>/opencode/auth.json (else
//               ~/.local/share/opencode): {provider: {type: oauth|api|...}};
//               the provider ids are shown.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// OpenCodeLogin reads <dataHome>/opencode/auth.json.  Provider lists the
// providers signed in; Method is "opencode" when one of them is an account
// sign-in (OAuth), "api_key" when all are stored keys.
func OpenCodeLogin(dataHome string) LoginInfo {
	info := LoginInfo{State: LoginSignedOut}
	state, data := readJSONStructure(filepath.Join(dataHome, "opencode", "auth.json"))
	switch state {
	case "unreadable":
		info.State = LoginUnreadable
		return info
	case "present":
	default:
		return info
	}
	d, ok := asObject(data)
	if !ok {
		info.State = LoginUnreadable
		return info
	}
	var names []string
	oauth := false
	for _, k := range d.Keys() {
		entry, _ := asObject(d.Value(k))
		if entry == nil {
			continue
		}
		if name := cleanField(k, 40); name != "" {
			names = append(names, name)
		}
		if strStrip(entry.Value("type")) != "api" {
			oauth = true
		}
	}
	if len(names) == 0 {
		return info
	}
	sort.Strings(names)
	info.State, info.Method = LoginSignedIn, "api_key"
	if oauth {
		info.Method = "opencode"
	}
	info.Provider = strings.Join(names, ", ")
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

// OpenCodeDataHome is the XDG data folder OpenCode keeps auth.json under.
func OpenCodeDataHome(home string) string {
	if h := pytext.Strip(os.Getenv("XDG_DATA_HOME")); h != "" {
		return h
	}
	return filepath.Join(home, ".local", "share")
}
