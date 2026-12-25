// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"arkstudio/go/internal/providers"
)

const (
	// Strict per-file and total byte ceilings for cloned auth/config files.
	// Auth/config files are tiny (KiB); capping at 8 MiB prevents accidentally
	// copying large state blobs even if a future allowlist entry grows.
	maxAccountCopyBytes    = 8 << 20
	maxClaudeMetadataBytes = 4 << 20
	maxGeminiSettingsBytes = 1 << 20
)

// claudeSafeJSONKeys is the strict allowlist of top-level keys retained when
// cloning ~/.claude.json (or <CLAUDE_CONFIG_DIR>/.claude.json) into a shared
// project account. Personal per-project conversation history ("projects"),
// Console API keys ("primaryApiKey", "customApiKeyResponses"), tip/history
// caches, and arbitrary state are deliberately stripped (T-0991 / T-0992).
var claudeSafeJSONKeys = []string{
	"oauthAccount",
	"hasCompletedOnboarding",
	"numStartups",
	"installMethod",
	"theme",
	"autoUpdates",
	"firstStartTime",
	"lastOnboardingVersion",
}

func readRegularFileBounded(srcPath string, maxBytes int64) ([]byte, bool, error) {
	f, info, ok, err := openRegularNoFollow(srcPath)
	if err != nil || !ok {
		return nil, false, err
	}
	defer f.Close()
	if info.Size() > maxBytes {
		return nil, false, errf(413, "MODEL_ACCOUNT_COPY_TOO_LARGE", "The account credential file is too large to copy.")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, false, errf(413, "MODEL_ACCOUNT_COPY_TOO_LARGE", "The account credential file is too large to copy.")
	}
	return raw, true, nil
}

func writeAccountFile0600(dstPath string, data []byte, copiedBytes *int64) error {
	if copiedBytes != nil {
		if *copiedBytes+int64(len(data)) > maxAccountCopyBytes {
			return errf(413, "MODEL_ACCOUNT_COPY_TOO_LARGE", "The account credential file is too large to copy.")
		}
		*copiedBytes += int64(len(data))
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(filepath.Dir(dstPath), 0o700)
	}
	if err := os.WriteFile(dstPath, data, 0o600); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dstPath, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func copyAccountRegularFile(srcPath, dstPath string, copiedBytes *int64) (bool, error) {
	in, info, ok, err := openRegularNoFollow(srcPath)
	if err != nil || !ok {
		return false, err
	}
	defer in.Close()
	if copiedBytes != nil && *copiedBytes+info.Size() > maxAccountCopyBytes {
		return false, errf(413, "MODEL_ACCOUNT_COPY_TOO_LARGE", "The account credential file is too large to copy.")
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o700); err != nil {
		return false, err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(filepath.Dir(dstPath), 0o700)
	}
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, maxAccountCopyBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dstPath)
		return false, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return false, closeErr
	}
	if copiedBytes != nil {
		*copiedBytes += n
		if *copiedBytes > maxAccountCopyBytes {
			_ = os.Remove(dstPath)
			return false, errf(413, "MODEL_ACCOUNT_COPY_TOO_LARGE", "The account credential file is too large to copy.")
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dstPath, 0o600); err != nil {
			return false, err
		}
	}
	return true, nil
}

// copySanitizedClaudeJSON copies ONLY non-history OAuth account/onboarding
// metadata from srcPath into dstPath (0600), stripping personal project
// histories, Console API keys, and arbitrary personal state.
func copySanitizedClaudeJSON(srcPath, dstPath string, copiedBytes *int64) (bool, error) {
	raw, ok, err := readRegularFileBounded(srcPath, maxClaudeMetadataBytes)
	if err != nil || !ok {
		return false, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		// Unparseable .claude.json: skip rather than copying raw personal state.
		return false, nil
	}
	clean := make(map[string]any, len(claudeSafeJSONKeys))
	for _, key := range claudeSafeJSONKeys {
		if val, exists := parsed[key]; exists {
			clean[key] = val
		}
	}
	if len(clean) == 0 {
		return false, nil
	}
	outBytes, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return false, err
	}
	outBytes = append(outBytes, '\n')
	if err := writeAccountFile0600(dstPath, outBytes, copiedBytes); err != nil {
		return false, err
	}
	return true, nil
}

// copySanitizedGeminiSettingsJSON copies ONLY the auth-type selector fields
// (security.auth.selectedType and/or top-level selectedAuthType) from a Gemini
// settings.json into dstPath (0600). All execution/secret surfaces (mcpServers,
// hooks, env, tools, extensions, custom commands) are stripped (T-0992 / F-0306).
func copySanitizedGeminiSettingsJSON(srcPath, dstPath string, copiedBytes *int64) error {
	raw, ok, err := readRegularFileBounded(srcPath, maxGeminiSettingsBytes)
	if err != nil || !ok {
		return err
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	clean := map[string]any{}
	if sel, ok := parsed["selectedAuthType"].(string); ok && strings.TrimSpace(sel) != "" {
		clean["selectedAuthType"] = strings.TrimSpace(sel)
	}
	if sec, ok := parsed["security"].(map[string]any); ok {
		if auth, ok := sec["auth"].(map[string]any); ok {
			if sel, ok := auth["selectedType"].(string); ok && strings.TrimSpace(sel) != "" {
				clean["security"] = map[string]any{
					"auth": map[string]any{
						"selectedType": strings.TrimSpace(sel),
					},
				}
			}
		}
	}
	if len(clean) == 0 {
		return nil
	}
	outBytes, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	outBytes = append(outBytes, '\n')
	return writeAccountFile0600(dstPath, outBytes, copiedBytes)
}

func copyCodexAllowlist(srcDir, dstDir string, copied *int64) error {
	// Refuse custom relay key-folders configured in config.toml so we neither
	// leak arbitrary config.toml sections (mcp_servers, hooks, env, relays) nor
	// silently break a relay account by stripping its base_url (T-0992 / F-0306).
	if info := providers.CodexLogin(srcDir); info.Provider != "" || info.BaseURL != "" {
		return errf(
			409,
			"MODEL_ACCOUNT_SUBSCRIPTION_IMPORT_UNSUPPORTED",
			"This Codex folder uses a custom model_provider relay in config.toml and cannot be cloned as a subscription account. Add it as a project API key account with its relay base URL instead.",
		)
	}
	// Copy ONLY auth.json; never copy config.toml, *.config.toml, sessions/,
	// history.jsonl, log/, symlinks, or locks.
	_, err := copyAccountRegularFile(filepath.Join(srcDir, "auth.json"), filepath.Join(dstDir, "auth.json"), copied)
	return err
}

func copyClaudeAllowlist(srcDir, dstDir string, isHost bool, copied *int64) error {
	// Copy ONLY .credentials.json and sanitized .claude.json; NEVER copy
	// settings.json (which may carry personal env tokens, hooks, mcpServers,
	// or apiKeyHelper commands) (T-0992 / F-0306).
	copiedCreds, err := copyAccountRegularFile(
		filepath.Join(srcDir, ".credentials.json"),
		filepath.Join(dstDir, ".credentials.json"),
		copied,
	)
	if err != nil {
		return err
	}
	if !copiedCreds {
		if key, _, _ := claudeFolderKey(srcDir); key != "" {
			return errf(
				409,
				"MODEL_ACCOUNT_SUBSCRIPTION_IMPORT_UNSUPPORTED",
				"This Claude folder signs in through settings.json environment keys/relay rather than OAuth credentials and cannot be cloned as a subscription account. Add it as a project API key account instead.",
			)
		}
	}
	dstClaudeJSON := filepath.Join(dstDir, ".claude.json")
	srcClaudeJSON := filepath.Join(srcDir, ".claude.json")
	copiedMeta, err := copySanitizedClaudeJSON(srcClaudeJSON, dstClaudeJSON, copied)
	if err != nil {
		return err
	}
	if !copiedMeta && isHost {
		hostClaudeJSON := filepath.Join(ServerHome(), ".claude.json")
		if _, err := copySanitizedClaudeJSON(hostClaudeJSON, dstClaudeJSON, copied); err != nil {
			return err
		}
	}
	return nil
}

func copyGeminiAllowlist(srcDir, dstDir string, isHost bool, copied *int64) error {
	srcGemini := filepath.Join(srcDir, ".gemini")
	if isHost && strings.EqualFold(filepath.Base(filepath.Clean(srcDir)), ".gemini") {
		srcGemini = srcDir
	}
	dstGemini := filepath.Join(dstDir, ".gemini")
	copiedOAuth, err := copyAccountRegularFile(
		filepath.Join(srcGemini, "oauth_creds.json"),
		filepath.Join(dstGemini, "oauth_creds.json"),
		copied,
	)
	if err != nil {
		return err
	}
	if !copiedOAuth {
		if info := providers.GeminiLogin(srcGemini); info.Method == "api_key" {
			return errf(
				409,
				"MODEL_ACCOUNT_SUBSCRIPTION_IMPORT_UNSUPPORTED",
				"This Gemini folder signs in through .env API keys rather than Google OAuth credentials and cannot be cloned as a subscription account. Add it as a project API key account instead.",
			)
		}
	}
	if _, err := copyAccountRegularFile(
		filepath.Join(srcGemini, "google_accounts.json"),
		filepath.Join(dstGemini, "google_accounts.json"),
		copied,
	); err != nil {
		return err
	}
	return copySanitizedGeminiSettingsJSON(
		filepath.Join(srcGemini, "settings.json"),
		filepath.Join(dstGemini, "settings.json"),
		copied,
	)
}

func copyAntigravityAllowlist(srcDir, dstDir string, copied *int64) error {
	// Copy ONLY the OAuth token file; never copy settings.json, brain/, or
	// conversations/ (T-0992 / F-0306).
	tokenRel := filepath.FromSlash(providers.AntigravityTokenFile)
	_, err := copyAccountRegularFile(filepath.Join(srcDir, tokenRel), filepath.Join(dstDir, tokenRel), copied)
	return err
}

func copyOpenCodeAllowlist(srcDir, dstDir string, copied *int64) error {
	srcOC := filepath.Join(srcDir, "opencode")
	if strings.EqualFold(filepath.Base(filepath.Clean(srcDir)), "opencode") {
		srcOC = srcDir
	}
	dstOC := filepath.Join(dstDir, "opencode")
	copiedAuth, err := copyAccountRegularFile(filepath.Join(srcOC, "auth.json"), filepath.Join(dstOC, "auth.json"), copied)
	if err != nil {
		return err
	}
	if !copiedAuth {
		f, _, hasDB, err := openRegularNoFollow(filepath.Join(srcOC, "opencode.db"))
		if err != nil {
			return err
		}
		if f != nil {
			_ = f.Close()
		}
		if hasDB {
			return errf(
				409,
				"MODEL_ACCOUNT_SUBSCRIPTION_IMPORT_UNSUPPORTED",
				"This OpenCode sign-in stores credentials and personal conversation history together in opencode.db and cannot be cloned into a shared project account. Sign in a dedicated project account instead.",
			)
		}
	}
	return nil
}

// CopyAccountDir copies ONLY the strict per-harness allowlist of login
// credentials and sanitized auth metadata from a subscription account into
// dstDir (already created with EnsureDir). Personal conversation histories
// (CODEX_HOME/sessions, Claude projects/ and .claude.json project history,
// Gemini tmp/chats, Antigravity brain/conversations, OpenCode opencode.db),
// executable or secret settings surfaces (Claude/Antigravity settings.json,
// Codex config.toml / *.config.toml, Gemini settings.json mcpServers/hooks/env),
// symlinks, sockets, FIFOs, and lock files are NEVER copied (T-0991 / T-0992).
func CopyAccountDir(root string, src Account, dstDir string) error {
	if dstDir == "" {
		return fmt.Errorf("destination account folder is empty")
	}
	srcDir := AccountDir(root, src)
	if src.Host && srcDir == "" {
		srcDir = HostDir(src.Harness, ServerHome())
	}
	if srcDir == "" {
		return nil
	}
	fi, err := os.Stat(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !fi.IsDir() {
		return nil
	}
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dstDir, 0o700); err != nil {
			return err
		}
	}
	var copied int64
	switch src.Harness {
	case HarnessCodex:
		return copyCodexAllowlist(srcDir, dstDir, &copied)
	case HarnessClaude:
		return copyClaudeAllowlist(srcDir, dstDir, src.Host, &copied)
	case HarnessGemini:
		return copyGeminiAllowlist(srcDir, dstDir, src.Host, &copied)
	case HarnessAntigravity:
		return copyAntigravityAllowlist(srcDir, dstDir, &copied)
	case HarnessOpenCode:
		return copyOpenCodeAllowlist(srcDir, dstDir, &copied)
	default:
		return errf(
			400,
			"MODEL_ACCOUNT_SUBSCRIPTION_IMPORT_UNSUPPORTED",
			"Importing subscription credentials is not supported for harness %s.",
			src.Harness,
		)
	}
}
