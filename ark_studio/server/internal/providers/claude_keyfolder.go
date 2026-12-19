// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Claude Code folders that sign in with a key (T-0735, D-0599).  Claude
// Code applies the "env" block of <CLAUDE_CONFIG_DIR>/settings.json to its
// own environment, so a folder configured with
//
//	{"env": {"ANTHROPIC_AUTH_TOKEN": "...", "ANTHROPIC_BASE_URL": "https://relay/..."}}
//
// talks to that relay with that token, whatever Claude.ai credentials the
// folder also holds.
//
// Precedence (what Claude Code itself does: environment credentials before
// the stored subscription sign-in):
//
//  1. env ANTHROPIC_AUTH_TOKEN  -> Method "api_key", sent as Authorization: Bearer
//  2. env ANTHROPIC_API_KEY     -> Method "api_key", sent as x-api-key
//  3. .credentials.json claudeAiOauth -> Method "claude_ai" (unchanged)
//  4. .claude.json primaryApiKey      -> Method "console"   (unchanged)
//
// Empty and non-string values count as unset.  A missing, oversized or malformed
// settings.json, or one without such a key, leaves the sign-in to the
// files below it.  The key itself and its kind stay in this process: the
// LoginInfo only carries Method "api_key" and the relay's public base URL;
// ClaudeFolderKey hands the key to the server's own requests (model list,
// quota probes).  It never goes into a log line, an error or JSON.

import (
	"net/url"
	"path/filepath"
	"strings"
)

// Kinds of a Claude folder key (how a request sends it).
const (
	ClaudeKeyAuthToken = "auth_token" // ANTHROPIC_AUTH_TOKEN: Authorization: Bearer
	ClaudeKeyAPIKey    = "api_key"    // ANTHROPIC_API_KEY: x-api-key
)

// claudeSettingsKey reads the key of <dir>/settings.json "env" by the
// precedence above, and the raw ANTHROPIC_BASE_URL ("" when unset).
func claudeSettingsKey(dir string) (key, kind, rawBase string) {
	if dir == "" {
		return "", "", ""
	}
	state, data := readJSONStructure(filepath.Join(dir, "settings.json"))
	if state != "present" {
		return "", "", ""
	}
	d, ok := asObject(data)
	if !ok {
		return "", "", ""
	}
	env, ok := asObject(d.Value("env"))
	if !ok || env == nil {
		return "", "", ""
	}
	str := func(name string) string { // env values are strings; others are unset
		s, _ := env.Value(name).(string)
		return strings.TrimSpace(s)
	}
	switch {
	case str("ANTHROPIC_AUTH_TOKEN") != "":
		key, kind = str("ANTHROPIC_AUTH_TOKEN"), ClaudeKeyAuthToken
	case str("ANTHROPIC_API_KEY") != "":
		key, kind = str("ANTHROPIC_API_KEY"), ClaudeKeyAPIKey
	default:
		return "", "", ""
	}
	return key, kind, str("ANTHROPIC_BASE_URL")
}

// applyClaudeSettingsKey makes a folder whose settings.json sets a key a
// key sign-in: the Claude.ai fields describe a sign-in Claude Code does not
// use, so they are dropped.
func applyClaudeSettingsKey(info LoginInfo, dir string) LoginInfo {
	_, kind, rawBase := claudeSettingsKey(dir)
	if kind == "" {
		return info
	}
	return LoginInfo{State: LoginSignedIn, Method: "api_key", BaseURL: PublicBaseURL(rawBase)}
}

// ClaudeFolderKey is the key, its kind (ClaudeKeyAuthToken or
// ClaudeKeyAPIKey) and the relay base URL of a Claude Code folder whose
// settings.json env sets a key ("" key otherwise; "" base when the folder
// uses Anthropic's own API).  A folder whose ANTHROPIC_BASE_URL is set but
// not usable has no key here, so its key is never sent elsewhere.  For
// server-side requests only.
func ClaudeFolderKey(dir string) (key, kind, baseURL string) {
	key, kind, rawBase := claudeSettingsKey(dir)
	if key == "" {
		return "", "", ""
	}
	base := claudeRelayBaseURL(rawBase)
	if rawBase != "" && base == "" {
		// A relay ARK cannot use: never send its key to Anthropic instead.
		return "", "", ""
	}
	return key, kind, base
}

// claudeRelayBaseURL is ANTHROPIC_BASE_URL as a request uses it: http(s)
// with a host, no user info, query or fragment ("" otherwise).
func claudeRelayBaseURL(raw string) string {
	u, err := url.Parse(raw)
	if raw == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return strings.TrimRight(raw, "/")
}
