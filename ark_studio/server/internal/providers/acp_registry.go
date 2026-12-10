// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
)

// ACPEngineSpec declaratively describes an Agent Client Protocol (ACP) stdio CLI
// so ARK Studio can launch, isolate, and stream any ACP-compatible local agent
// without writing a custom Go adapter per CLI.
type ACPEngineSpec struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Command      string   `json:"command"`
	Args         []string `json:"args"`
	EnvBlocklist []string `json:"env_blocklist,omitempty"`
	ConfigDirEnv string   `json:"config_dir_env,omitempty"`
	LoginHint    string   `json:"login_hint,omitempty"`
	Description  string   `json:"description,omitempty"`
	Builtin      bool     `json:"builtin"`
}

// ACPEngineStatus enriches an ACPEngineSpec with live PATH resolution on this host.
type ACPEngineStatus struct {
	ACPEngineSpec
	PlatformID   string `json:"platform_id"`
	Available    bool   `json:"available"`
	ResolvedPath string `json:"resolved_path,omitempty"`
}

var (
	acpEngineIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	acpRegistryMu sync.Mutex
)

// BuiltinACPEngines lists well-known ACP stdio CLI harnesses supported out of the box.
func BuiltinACPEngines() []ACPEngineSpec {
	return []ACPEngineSpec{
		{ID: "kiro", Label: "Kiro CLI", Command: "kiro-cli", Args: []string{"acp"}, LoginHint: "kiro-cli login", Description: "AWS Kiro agent via standard ACP stdio", Builtin: true},
		{ID: "qwen-code", Label: "Qwen Code", Command: "qwen", Args: []string{"--acp"}, ConfigDirEnv: "QWEN_CONFIG_DIR", LoginHint: "qwen auth login", Description: "Alibaba Qwen Code CLI via ACP stdio", Builtin: true},
		{ID: "kimi", Label: "Kimi CLI", Command: "kimi", Args: []string{"--acp"}, ConfigDirEnv: "KIMI_CONFIG_DIR", LoginHint: "kimi login", Description: "Moonshot Kimi coding agent via ACP stdio", Builtin: true},
		{ID: "cline", Label: "Cline CLI", Command: "cline", Args: []string{"--acp"}, LoginHint: "cline auth", Description: "Cline autonomous coding agent via ACP stdio", Builtin: true},
		{ID: "goose", Label: "Goose", Command: "goose", Args: []string{"acp"}, ConfigDirEnv: "GOOSE_CONFIG_DIR", LoginHint: "goose configure", Description: "Block Goose developer agent via ACP stdio", Builtin: true},
		{ID: "mistral-vibe", Label: "Mistral Vibe", Command: "vibe-acp", Args: []string{}, LoginHint: "vibe login", Description: "Mistral Vibe CLI via ACP stdio", Builtin: true},
		{ID: "opencode-acp", Label: "OpenCode (ACP)", Command: "opencode", Args: []string{"acp"}, LoginHint: "opencode auth login", Description: "OpenCode CLI over standard ACP stdio", Builtin: true},
		{ID: "factory-droid", Label: "Factory Droid", Command: "droid", Args: []string{"acp"}, LoginHint: "droid login", Description: "Factory Droid CLI via ACP stdio", Builtin: true},
		{ID: "auggie", Label: "Augment Auggie", Command: "auggie", Args: []string{"--acp"}, LoginHint: "auggie login", Description: "Augment Code CLI via ACP stdio", Builtin: true},
		{ID: "devin", Label: "Devin CLI", Command: "devin", Args: []string{"acp"}, LoginHint: "devin auth", Description: "Cognition Devin CLI via ACP stdio", Builtin: true},
		{ID: "amp", Label: "Sourcegraph Amp", Command: "amp", Args: []string{"acp"}, LoginHint: "amp login", Description: "Sourcegraph Amp CLI via ACP stdio", Builtin: true},
		{ID: "codex-acp", Label: "Codex ACP", Command: "codex-acp", Args: []string{}, ConfigDirEnv: "CODEX_HOME", LoginHint: "codex login", Description: "Community ACP bridge for Codex", Builtin: true},
	}
}

func acpEnginesConfigPath() string {
	dir := strings.TrimSpace(os.Getenv("ARK_PRIVATE_DIR"))
	if dir == "" {
		dir = filepath.Join(pyos.Home(), ".ark")
	}
	return filepath.Join(dir, "acp-engines.json")
}

// LoadCustomACPEngines reads user-registered declarative ACP engines from disk.
func LoadCustomACPEngines() ([]ACPEngineSpec, error) {
	acpRegistryMu.Lock()
	defer acpRegistryMu.Unlock()
	return loadCustomACPEnginesUnlocked()
}

func loadCustomACPEnginesUnlocked() ([]ACPEngineSpec, error) {
	raw, err := os.ReadFile(acpEnginesConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var specs []ACPEngineSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, err
	}
	for i := range specs {
		specs[i].Builtin = false
	}
	return specs, nil
}

func saveCustomACPEnginesUnlocked(specs []ACPEngineSpec) error {
	p := acpEnginesConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(specs, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// UpsertCustomACPEngine validates and persists a custom ACP engine spec.
func UpsertCustomACPEngine(spec ACPEngineSpec) (ACPEngineSpec, error) {
	spec.ID = strings.ToLower(strings.TrimSpace(spec.ID))
	spec.ID = strings.TrimPrefix(spec.ID, "acp:")
	if !acpEngineIDRe.MatchString(spec.ID) {
		return spec, errors.New("engine id must match ^[a-z0-9][a-z0-9_-]{0,47}$")
	}
	spec.Command = strings.TrimSpace(spec.Command)
	if spec.Command == "" {
		return spec, errors.New("command is required")
	}
	spec.Label = strings.TrimSpace(spec.Label)
	if spec.Label == "" {
		spec.Label = spec.ID
	}
	spec.Builtin = false

	acpRegistryMu.Lock()
	defer acpRegistryMu.Unlock()
	list, err := loadCustomACPEnginesUnlocked()
	if err != nil {
		list = nil
	}
	updated := false
	for i := range list {
		if list[i].ID == spec.ID {
			list[i] = spec
			updated = true
			break
		}
	}
	if !updated {
		list = append(list, spec)
	}
	if err := saveCustomACPEnginesUnlocked(list); err != nil {
		return spec, err
	}
	return spec, nil
}

// DeleteCustomACPEngine removes a user-registered ACP engine by id.
func DeleteCustomACPEngine(id string) (bool, error) {
	id = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(id, "acp:")))
	acpRegistryMu.Lock()
	defer acpRegistryMu.Unlock()
	list, err := loadCustomACPEnginesUnlocked()
	if err != nil {
		return false, err
	}
	out := make([]ACPEngineSpec, 0, len(list))
	removed := false
	for _, s := range list {
		if s.ID == id {
			removed = true
			continue
		}
		out = append(out, s)
	}
	if !removed {
		return false, nil
	}
	return true, saveCustomACPEnginesUnlocked(out)
}

// AllACPEngines returns the merged built-in + custom ACP registry with live PATH checks.
func AllACPEngines() []ACPEngineStatus {
	byID := map[string]ACPEngineSpec{}
	order := []string{}
	for _, b := range BuiltinACPEngines() {
		byID[b.ID] = b
		order = append(order, b.ID)
	}
	if custom, err := LoadCustomACPEngines(); err == nil {
		for _, c := range custom {
			if _, exists := byID[c.ID]; !exists {
				order = append(order, c.ID)
			}
			byID[c.ID] = c
		}
	}
	out := make([]ACPEngineStatus, 0, len(order))
	for _, id := range order {
		spec := byID[id]
		resolved := ResolveProgram(spec.Command)
		out = append(out, ACPEngineStatus{
			ACPEngineSpec: spec,
			PlatformID:    "acp:" + spec.ID,
			Available:     resolved != "",
			ResolvedPath:  resolved,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Available != out[j].Available {
			return out[i].Available
		}
		if out[i].Builtin != out[j].Builtin {
			return !out[i].Builtin
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ResolveACPEngine looks up a declarative ACP engine by "acp:<id>" or "<id>".
func ResolveACPEngine(platformOrID string) (ACPEngineStatus, bool) {
	id := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(platformOrID, "acp:")))
	if id == "" {
		return ACPEngineStatus{}, false
	}
	for _, eng := range AllACPEngines() {
		if eng.ID == id {
			return eng, true
		}
	}
	return ACPEngineStatus{}, false
}

// ACPEnginePreset converts an ACPEngineStatus into a standard ARK session preset object.
func ACPEnginePreset(eng ACPEngineStatus) *pyjson.Object {
	cmd := make([]any, 0, 1+len(eng.Args))
	cmd = append(cmd, eng.Command)
	for _, a := range eng.Args {
		cmd = append(cmd, a)
	}
	return pyjson.NewObject(
		"id", eng.PlatformID,
		"label", eng.Label+" (ACP)",
		"protocol", "acp",
		"acp_engine_id", eng.ID,
		"command", cmd,
		"available", eng.Available,
		"resolved_path", eng.ResolvedPath,
		"followup", true,
		"supports_approval", true,
		"permission_modes", []any{"read_only", "ask", "auto", "full_access"},
		"description", eng.Description,
		"builtin", eng.Builtin,
	)
}
