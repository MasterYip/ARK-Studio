// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"strings"
)

// DisableProbesEnv disables external CLI and HTTP probes in NewCatalog when set
// to a truthy value ("1", "true", "yes", "on"). Used by hermetic tests so server
// test suites never spawn real host CLIs (gemini, claude, codex, opencode, agy)
// or issue external HTTP requests.
const DisableProbesEnv = "ARK_DISABLE_PROVIDER_PROBES"

// DisabledRunner is a no-op Catalog runner that never executes external CLIs or
// performs outbound HTTP requests.
type DisabledRunner struct{}

// Version reports probing disabled without spawning any subprocess.
func (DisabledRunner) Version(string) RunResult {
	return RunResult{Error: "probing disabled"}
}

// List reports probing disabled without spawning any subprocess.
func (DisabledRunner) List([]string) RunResult {
	return RunResult{Error: "probing disabled"}
}

// HTTPGet reports probing disabled without issuing any network call.
func (DisabledRunner) HTTPGet(string, [][2]string) HTTPResult {
	return HTTPResult{Error: "probing disabled"}
}

func probesDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(DisableProbesEnv))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
