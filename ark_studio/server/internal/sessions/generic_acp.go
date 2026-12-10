// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

// isGenericACPPlatform reports whether a session platform id selects a
// declarative generic ACP stdio CLI ("acp:<engine-id>").
func isGenericACPPlatform(id string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), "acp:")
}

// resolveGenericACPPreset returns a synthetic session preset for an "acp:<id>" platform.
func resolveGenericACPPreset(id string) *pyjson.Object {
	if !isGenericACPPlatform(id) {
		return nil
	}
	if eng, ok := providers.ResolveACPEngine(id); ok {
		return providers.ACPEnginePreset(eng)
	}
	return nil
}

// genericACPBuildArgv builds the launch argv for a declarative ACP engine.
func genericACPBuildArgv(preset *pyjson.Object, argv []string) []string {
	if preset == nil {
		return argv
	}
	rawCmd, ok := preset.Value("command").([]any)
	if !ok || len(rawCmd) == 0 {
		return argv
	}
	out := make([]string, 0, len(rawCmd))
	for _, item := range rawCmd {
		if s := strings.TrimSpace(strOr(item)); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return argv
	}
	if resolved := providers.ResolveProgram(out[0]); resolved != "" {
		out[0] = resolved
	}
	return out
}

// applyGenericACPEnv filters any env_blocklist variables and isolates an
// engine's config directory (when ConfigDirEnv is declared) inside the session.
func applyGenericACPEnv(env []string, platformID, sessionFolder string) []string {
	if !isGenericACPPlatform(platformID) {
		return env
	}
	eng, ok := providers.ResolveACPEngine(platformID)
	if !ok {
		return env
	}
	drop := map[string]bool{}
	for _, k := range eng.EnvBlocklist {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			drop[trimmed] = true
		}
	}
	var out []string
	if len(drop) > 0 {
		out = make([]string, 0, len(env)+1)
		for _, kv := range env {
			k, _, _ := strings.Cut(kv, "=")
			if drop[k] {
				continue
			}
			out = append(out, kv)
		}
	} else {
		out = append([]string(nil), env...)
	}
	if eng.ConfigDirEnv != "" && sessionFolder != "" {
		cfgDir := filepath.Join(sessionFolder, "acp-config")
		_ = os.MkdirAll(cfgDir, 0o700)
		// Only set if not already explicitly provided by user override.
		has := false
		for _, kv := range out {
			if strings.HasPrefix(kv, eng.ConfigDirEnv+"=") {
				has = true
				break
			}
		}
		if !has {
			out = append(out, eng.ConfigDirEnv+"="+cfgDir)
		}
	}
	return out
}
