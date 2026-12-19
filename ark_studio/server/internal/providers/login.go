// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Who a Codex or Claude Code configuration folder is signed in as (D-0064):
// the account's e-mail, plan and organization, read from the CLI's own
// files.  Only these descriptive fields leave this file: tokens, refresh
// tokens and stored API keys are never copied into a LoginInfo.
//
//   Codex        <CODEX_HOME>/auth.json: tokens.id_token (a JWT whose
//                payload names the e-mail and the ChatGPT plan), or an
//                OPENAI_API_KEY stored by `codex login --with-api-key`
//                (auth_mode says which one the CLI uses; without it a
//                stored key wins, as in `codex login status`).  The
//                folder's config.toml may name a model_provider (a relay):
//                its name and base_url are shown, its key never.
//   Claude Code  <CLAUDE_CONFIG_DIR>/.credentials.json (claudeAiOauth:
//                subscriptionType, expiresAt) and the account record
//                (oauthAccount: emailAddress, organizationName) in
//                <CLAUDE_CONFIG_DIR>/.claude.json, or ~/.claude.json for the
//                default folder.  A key in the "env" block of
//                <CLAUDE_CONFIG_DIR>/settings.json (ANTHROPIC_AUTH_TOKEN or
//                ANTHROPIC_API_KEY, with ANTHROPIC_BASE_URL) wins over both,
//                as in Claude Code (claude_keyfolder.go).

import (
	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// Login states.
const (
	LoginSignedIn   = "signed_in"
	LoginSignedOut  = "signed_out"
	LoginExpired    = "expired"
	LoginUnreadable = "unreadable"
)

// LoginInfo describes a CLI sign-in without any secret.
type LoginInfo struct {
	State        string // LoginSignedIn, LoginSignedOut, LoginExpired, LoginUnreadable
	Method       string // "chatgpt", "api_key", "claude_ai", "console" or ""
	Email        string
	Plan         string
	Organization string
	RefreshedAt  string
	ExpiresAt    string
	// Codex: the model_provider of the folder's config.toml ("" = OpenAI)
	// and its base_url (without credentials, query or fragment).
	Provider string
	BaseURL  string
}

// APIKey reports a sign-in that is a key, not a ChatGPT or Claude account.
func (l LoginInfo) APIKey() bool { return l.Method == "api_key" || l.Method == "console" }

// SignedIn reports a usable login.
func (l LoginInfo) SignedIn() bool { return l.State == LoginSignedIn }

// Public is the JSON shape (no secrets: the struct holds none).
func (l LoginInfo) Public() *pyjson.Object {
	state := l.State
	if state == "" {
		state = LoginSignedOut
	}
	return pyjson.NewObject("state", state, "method", l.Method, "email", l.Email, "plan", l.Plan,
		"organization", l.Organization, "refreshed_at", l.RefreshedAt, "expires_at", l.ExpiresAt,
		"provider", l.Provider, "base_url", l.BaseURL)
}

// cleanField keeps a short, printable, non-secret-looking value.
func cleanField(v any, n int) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	s = pytext.Strip(controlChars.ReplaceAllString(s, ""))
	if s == "" || (looksSecret(s) && !strings.Contains(s, "@")) {
		return ""
	}
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// jwtClaims decodes the payload of a JWT without verifying it (the file is
// the CLI's own; only display fields are read from it).
func jwtClaims(token string) *pyjson.Object {
	parts := strings.Split(token, ".")
	if len(parts) < 2 || len(parts[1]) > 64*1024 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	claims, ok := pyjson.LoadsObject(string(raw))
	if !ok {
		return nil
	}
	return claims
}

// CodexLogin reads <dir>/auth.json and the model provider of
// <dir>/config.toml.
func CodexLogin(dir string) LoginInfo {
	info := codexAuth(dir)
	info.Provider, info.BaseURL = codexModelProvider(dir)
	return info
}

func codexAuth(dir string) LoginInfo {
	state, data := readJSONStructure(filepath.Join(dir, "auth.json"))
	switch state {
	case "missing", "empty":
		return LoginInfo{State: LoginSignedOut}
	case "unreadable":
		return LoginInfo{State: LoginUnreadable}
	}
	d, ok := asObject(data)
	if !ok {
		return LoginInfo{State: LoginUnreadable}
	}
	info := LoginInfo{State: LoginSignedOut, RefreshedAt: cleanField(d.Value("last_refresh"), 40)}
	tokens, _ := asObject(d.Value("tokens"))
	hasTokens := tokens != nil && tokens.Len() > 0
	hasKey := strStrip(d.Value("OPENAI_API_KEY")) != ""
	// Which one the CLI uses: auth_mode when it is written, else a stored
	// key (what `codex login status` reports as "API key configured").
	useKey := hasKey
	switch strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(strStrip(d.Value("auth_mode")))) {
	case "apikey":
		useKey = hasKey
	case "chatgpt", "chatgptauthtokens":
		useKey = hasKey && !hasTokens
	}
	if useKey {
		info.State, info.Method = LoginSignedIn, "api_key"
		return info
	}
	if hasTokens {
		info.State, info.Method = LoginSignedIn, "chatgpt"
		if idToken, ok := tokens.Value("id_token").(string); ok {
			if claims := jwtClaims(idToken); claims != nil {
				info.Email = cleanField(claims.Value("email"), 120)
				if auth, ok := asObject(claims.Value("https://api.openai.com/auth")); ok {
					info.Plan = cleanField(auth.Value("chatgpt_plan_type"), 40)
				}
			}
		}
	}
	return info
}

// codexModelProvider is the model_provider of <dir>/config.toml other than
// OpenAI's own, and its base_url ("" when none or not shown safely).
func codexModelProvider(dir string) (string, string) {
	state, text := readTextBounded(filepath.Join(dir, "config.toml"))
	if state != "present" {
		return "", ""
	}
	tables := tomlStrings(text)
	id := pytext.Strip(tables[""]["model_provider"])
	if id == "" || id == "openai" {
		return "", ""
	}
	spec := tables["model_providers."+id]
	name := cleanField(spec["name"], 60)
	if name == "" {
		name = cleanField(id, 60)
	}
	return name, PublicBaseURL(spec["base_url"])
}

// PublicBaseURL is a base URL fit to show: http(s), without user info,
// query or fragment ("" otherwise).
func PublicBaseURL(raw string) string {
	u, err := url.Parse(pytext.Strip(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	out := strings.TrimRight(u.String(), "/")
	if len(out) > 300 || looksSecret(u.Path) {
		return u.Scheme + "://" + u.Host
	}
	return out
}

// ClaudeLogin reads <configDir>/.credentials.json and the account record in
// accountFile (.claude.json); a key in <configDir>/settings.json's env wins
// (claude_keyfolder.go).
func ClaudeLogin(configDir, accountFile string) LoginInfo {
	info := LoginInfo{State: LoginSignedOut}
	state, data := readJSONStructure(filepath.Join(configDir, ".credentials.json"))
	switch state {
	case "unreadable":
		info.State = LoginUnreadable
	case "present":
		d, _ := asObject(data)
		if d == nil {
			info.State = LoginUnreadable
			break
		}
		oauth, _ := asObject(d.Value("claudeAiOauth"))
		if oauth == nil {
			break
		}
		access, refresh := strStrip(oauth.Value("accessToken")), strStrip(oauth.Value("refreshToken"))
		if access == "" && refresh == "" {
			break
		}
		info.State, info.Method = LoginSignedIn, "claude_ai"
		info.Plan = cleanField(oauth.Value("subscriptionType"), 40)
		if f, ok := pytext.FloatValue(oauth.Value("expiresAt")); ok && f > 0 {
			at := time.UnixMilli(int64(f)).UTC()
			info.ExpiresAt = at.Format(time.RFC3339)
			if refresh == "" && at.Before(time.Now()) {
				info.State = LoginExpired
			}
		}
	}
	if accountFile != "" {
		if st, raw := readJSONStructure(accountFile); st == "present" {
			if d, ok := asObject(raw); ok {
				if acct, ok := asObject(d.Value("oauthAccount")); ok {
					info.Email = cleanField(acct.Value("emailAddress"), 120)
					info.Organization = cleanField(acct.Value("organizationName"), 120)
				}
				if info.State == LoginSignedOut && strStrip(d.Value("primaryApiKey")) != "" {
					info.State, info.Method = LoginSignedIn, "console"
				}
			}
		}
	}
	return applyClaudeSettingsKey(info, configDir)
}

// ClaudeAccountFile is where Claude Code keeps its account record for a
// configuration folder: inside it when CLAUDE_CONFIG_DIR names one, else
// ~/.claude.json next to ~/.claude.
func ClaudeAccountFile(configDir, home string) string {
	if home != "" && filepath.Clean(configDir) == filepath.Join(home, ".claude") {
		return filepath.Join(home, ".claude.json")
	}
	return filepath.Join(configDir, ".claude.json")
}

// DefaultLogin is the sign-in of the server's own (unmanaged) setup of a
// harness: $CODEX_HOME or ~/.codex, $CLAUDE_CONFIG_DIR or ~/.claude,
// $GEMINI_CLI_HOME/.gemini or ~/.gemini, OpenCode's auth.json / opencode.db (opencode.go).
func DefaultLogin(harness, home string) (LoginInfo, bool) {
	switch harness {
	case "codex":
		return CodexLogin(codexDir(home)), true
	case "claude":
		dir := claudeConfigDir(home)
		file := filepath.Join(home, ".claude.json")
		if pytext.Strip(os.Getenv("CLAUDE_CONFIG_DIR")) != "" {
			file = filepath.Join(dir, ".claude.json")
		}
		return ClaudeLogin(dir, file), true
	case "gemini":
		return GeminiLogin(geminiDir(home)), true
	case "opencode":
		return OpenCodeLogin(OpenCodeDataHome(home)), true
	case AntigravityID:
		return AntigravityLogin(AntigravityDir(home)), true
	}
	return LoginInfo{}, false
}

// DefaultConfigDir is the folder of the server's own setup of a harness,
// shown as ~/... when it is inside home ("" for other harnesses).
func DefaultConfigDir(harness, home string) string {
	dir := ""
	switch harness {
	case "codex":
		dir = codexDir(home)
	case "claude":
		dir = claudeConfigDir(home)
	case "gemini":
		dir = geminiDir(home)
	case "opencode":
		dir = filepath.Join(OpenCodeDataHome(home), "opencode")
	case AntigravityID:
		dir = AntigravityDir(home)
	default:
		return ""
	}
	if home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return dir
}
