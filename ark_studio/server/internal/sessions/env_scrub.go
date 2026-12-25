// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import "strings"

// inheritedHostSecretEnv names host infrastructure paths, SSH agent handles,
// and cloud/cluster credentials that must never leak from the ark-server
// process environment into spawned coding-agent subprocesses (T-0985).
var inheritedHostSecretEnv = map[string]bool{
	"ARK_ORG_DB":                     true,
	"ARK_GPU_SERVERS_CONFIG":         true,
	"ARK_GPU_QUEUE_DB":               true,
	"ARK_PRIVATE_DIR":                true,
	"ARK_SERVER_AGENT_TOKEN":         true,
	"SSH_AUTH_SOCK":                  true,
	"SSH_AGENT_PID":                  true,
	"KUBECONFIG":                     true,
	"AWS_ACCESS_KEY_ID":              true,
	"AWS_SECRET_ACCESS_KEY":          true,
	"AWS_SESSION_TOKEN":              true,
	"AWS_PROFILE":                    true,
	"GOOGLE_APPLICATION_CREDENTIALS": true,
}

func isInheritedHostSecret(name string) bool {
	return inheritedHostSecretEnv[strings.ToUpper(strings.TrimSpace(name))]
}

// forbiddenOverrideEnv mirrors org.IsForbiddenPersonalAgentEnv as a
// defense-in-depth guardrail inside Manager.buildEnv so dangerous loader,
// shell, runtime, or ARK internal overrides can never take effect at spawn.
var forbiddenOverrideEnv = map[string]bool{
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

func isForbiddenOverrideEnv(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return false
	}
	if forbiddenOverrideEnv[upper] {
		return true
	}
	return strings.HasPrefix(upper, "DYLD_") || strings.HasPrefix(upper, "ARK_")
}
