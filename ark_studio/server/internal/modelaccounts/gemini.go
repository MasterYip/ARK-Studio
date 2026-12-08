// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Gemini CLI account folders.  Gemini CLI 0.71 reads its auth type from
// <GEMINI_CLI_HOME>/.gemini/settings.json (security.auth.selectedType)
// before the environment, so:
//
//   - a Google sign-in folder gets selectedType "oauth-personal" before its
//     login terminal starts (when it has no settings.json yet);
//   - an API-key account runs with GEMINI_CLI_HOME = <private
//     dir>/model-accounts/<id>, whose settings.json is the server's own with
//     selectedType "gemini-api-key" (rewritten at each launch, so the
//     server's model and tool settings carry over).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"

	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/providers"
)

// Gemini CLI auth types (security.auth.selectedType).
const (
	geminiAuthGoogle = "oauth-personal"
	geminiAuthKey    = "gemini-api-key"
)

// ServerHome is the home folder of the server's account (tests replace it).
var ServerHome = pyos.Home

// jsonComment strips // line comments Gemini allows in settings.json (only
// at the start of a line, so URLs in values stay).
var jsonComment = regexp.MustCompile(`(?m)^\s*//.*$`)

// geminiSettings is the server's own settings.json as a map ({} when it
// has none or cannot be read).
func geminiSettings() map[string]any {
	path := filepath.Join(providers.GeminiHome(ServerHome()), ".gemini", "settings.json")
	raw, err := os.ReadFile(path)
	out := map[string]any{}
	if err != nil || len(raw) > 512*1024 {
		return out
	}
	if json.Unmarshal(jsonComment.ReplaceAll(raw, nil), &out) != nil {
		return map[string]any{}
	}
	return out
}

// withAuthType sets security.auth.selectedType.
func withAuthType(settings map[string]any, authType string) map[string]any {
	security, _ := settings["security"].(map[string]any)
	if security == nil {
		security = map[string]any{}
	}
	auth, _ := security["auth"].(map[string]any)
	if auth == nil {
		auth = map[string]any{}
	}
	auth["selectedType"] = authType
	security["auth"] = auth
	settings["security"] = security
	return settings
}

// writeGeminiSettings writes <home>/.gemini/settings.json (0600) when its
// content differs.
func writeGeminiSettings(home string, settings map[string]any) error {
	dir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "settings.json")
	if old, err := os.ReadFile(path); err == nil && string(old) == string(raw) {
		return nil
	}
	return os.WriteFile(path, raw, 0o600)
}

// geminiKeyHome prepares the home of a Gemini API-key account.
func geminiKeyHome(root string, a Account) (string, error) {
	if root == "" || !ValidID(a.ID) {
		return "", nil
	}
	home, err := EnsureDir(root, a.ID)
	if err != nil {
		return "", err
	}
	return home, writeGeminiSettings(home, withAuthType(geminiSettings(), geminiAuthKey))
}

// PrepareLogin readies a subscription folder for its login terminal: a
// Gemini folder without settings gets the server's settings with the
// Google sign-in chosen.
func PrepareLogin(a Account, dir string) error {
	if a.Harness != HarnessGemini || dir == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, ".gemini", "settings.json")); err == nil {
		return nil
	}
	return writeGeminiSettings(dir, withAuthType(geminiSettings(), geminiAuthGoogle))
}
