// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// forbiddenPersonalAgentEnvExact lists environment variable names that can
// hijack dynamic linkers, shells, interpreters, SSH/git helpers, or ARK auth
// tokens if injected into a coding-agent subprocess (T-0985).
var forbiddenPersonalAgentEnvExact = map[string]bool{
	"LD_PRELOAD":       true,
	"LD_LIBRARY_PATH":  true,
	"LD_AUDIT":         true,
	"LD_DEBUG":         true,
	"PATH":             true,
	"NODE_OPTIONS":     true,
	"NODE_PATH":        true,
	"PYTHONPATH":       true,
	"PYTHONSTARTUP":    true,
	"PYTHONHOME":       true,
	"RUBYOPT":          true,
	"PERL5OPT":         true,
	"BASH_ENV":         true,
	"ENV":              true,
	"IFS":              true,
	"PROMPT_COMMAND":   true,
	"GIT_SSH_COMMAND":  true,
	"GIT_SSH":          true,
	"GIT_EXEC_PATH":    true,
	"GIT_TEMPLATE_DIR": true,
	"GIT_ASKPASS":      true,
	"SSH_AUTH_SOCK":    true,
	"SSH_AGENT_PID":    true,
	"SSH_ASKPASS":      true,
	"EDITOR":           true,
	"VISUAL":           true,
	"SHELLOPTS":        true,
	"PS4":              true,
	"ARKT":             true,
}

// IsForbiddenPersonalAgentEnv reports whether name is a dangerous process,
// loader, runtime, or ARK internal environment variable that must not be set
// via personal provider overrides.
func IsForbiddenPersonalAgentEnv(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return false
	}
	if forbiddenPersonalAgentEnvExact[upper] {
		return true
	}
	return strings.HasPrefix(upper, "DYLD_") || strings.HasPrefix(upper, "ARK_")
}

// HasPersonalAgentCommand reports whether a personal agents settings patch
// attempts to set a non-empty command override for any provider. Clearing an
// existing command (null, "", or []) is allowed.
func HasPersonalAgentCommand(body *pyjson.Object) bool {
	if body == nil {
		return false
	}
	patch, ok := body.Value("providers").(*pyjson.Object)
	if !ok || patch == nil {
		return false
	}
	for _, rawID := range patch.Keys() {
		rawObj, ok := patch.Value(rawID).(*pyjson.Object)
		if !ok || rawObj == nil || !rawObj.Has("command") {
			continue
		}
		cmd := rawObj.Value("command")
		if cmd == nil {
			continue
		}
		if list, ok := cmd.([]any); ok {
			if len(list) > 0 {
				return true
			}
			continue
		}
		if pytext.Strip(anyAsStr(cmd)) != "" {
			return true
		}
	}
	return false
}
