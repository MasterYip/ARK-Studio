// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Unified per-harness context & rules delivery abstraction (T-0941).
// Every supported harness implements HarnessContextDriver and registers in
// contextDriverRegistry, replacing scattered `switch platformID` checks across
// launch.go, preamble.go, mcp_launch.go, relay.go, and provider adapters.
package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// DeliveryMode describes the primary channel used to inject ARK rules into a harness.
type DeliveryMode string

const (
	DeliverySystemPromptFile      DeliveryMode = "system_prompt_file"
	DeliveryDeveloperInstructions DeliveryMode = "developer_instructions"
	DeliverySystemEnvMD           DeliveryMode = "system_env_md"
	DeliveryBridgeSystem          DeliveryMode = "bridge_system"
	DeliveryUserPrepend           DeliveryMode = "user_prepend"
)

// ContextCapabilities declares what context/rules mechanisms a harness natively supports.
type ContextCapabilities struct {
	SystemChannel            DeliveryMode
	SurvivesCompaction       bool
	DefaultTurnReminder      bool // true for harnesses whose initial block lives only in turn 1 user msg
	SupportsNativeMCP        bool
	SupportsCompactionEvent  bool
	SupportsSteer            bool
	SupportsProjectIsolation bool
	PromptArgMaxBytes        int
}

// ContextBundle carries the resolved session context inputs for startup or lifecycle rebuild.
type ContextBundle struct {
	SessionID    string
	PlatformID   string
	ProjectID    string
	ProjectName  string
	Workspace    string
	SessionDir   string
	Preamble     string
	CompactRules string
	RulesVersion string
	ResumeID     string
	ForkID       string
	CodexApp     bool
	IsACP        bool
}

// StartupPatch captures argv/env/thread/file mutations prepared by a HarnessContextDriver.
type StartupPatch struct {
	Argv                  []string
	Env                   []string
	SystemPromptFile      string
	DeveloperInstructions string
	PrependUserPreamble   bool
}

// TurnContext describes a single outgoing turn for DecorateTurnInput.
type TurnContext struct {
	TurnNumber       int
	PromptsSent      int
	RulesFrom        int
	Steering         bool
	Resumed          bool
	PendingReason    string
	ReminderEnabled  bool
	CompactReminder  string
	FallbackPreamble string
}

// LifecycleEventKind identifies a session lifecycle transition requiring context reconstruction.
type LifecycleEventKind string

const (
	LifecycleReattach          LifecycleEventKind = "reattach"
	LifecycleResumeFallbackNew LifecycleEventKind = "resume_fallback_new"
	LifecycleNativeFork        LifecycleEventKind = "native_fork"
	LifecycleAwaitingFirst     LifecycleEventKind = "awaiting_first"
	LifecycleProviderSwitch    LifecycleEventKind = "provider_switch"
	LifecycleCompaction        LifecycleEventKind = "compaction"
)

// LifecycleEvent carries details of a lifecycle transition.
type LifecycleEvent struct {
	Kind   LifecycleEventKind
	Detail string
}

// LifecyclePatch describes context updates to apply after a lifecycle event.
type LifecyclePatch struct {
	PrependPrompt string
	ArmAnchor     string
	RestoreMemory bool
}

// MCPConfig holds inputs for attaching `ark-server mcp` to a harness.
type MCPConfig struct {
	SessionDir string
	Workspace  string
	BinaryPath string
	ConfigPath string
	CodexApp   bool
	IsACP      bool
}

// MCPPatch is the result of AttachMCP.
type MCPPatch struct {
	Argv     []string
	Env      []string
	Attached bool
}

// CompactionSignal represents a normalized context-compaction event from any harness.
type CompactionSignal struct {
	Source     string // "claude_compact_boundary", "codex_context_compaction", "token_drop"
	PreTokens  int64
	PostTokens int64
}

// HarnessContextDriver abstracts startup rule injection, per-turn re-anchoring,
// lifecycle recovery, MCP wiring, and compaction detection for one harness.
type HarnessContextDriver interface {
	ID() string
	Capabilities() ContextCapabilities
	PrepareStartupContext(bundle ContextBundle, argv []string, env []string) StartupPatch
	DecorateTurnInput(turn TurnContext, text string) (string, bool)
	RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch
	AttachMCP(cfg MCPConfig, argv []string, env []string) MCPPatch
	DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool)
}

// DriverFor returns the registered HarnessContextDriver for a platform ID.
func DriverFor(platformID string) HarnessContextDriver {
	return DriverForMode(platformID, false)
}

// DriverForMode returns the registered HarnessContextDriver taking ACP/stream mode into account.
func DriverForMode(platformID string, acp bool) HarnessContextDriver {
	id := strings.ToLower(strings.TrimSpace(platformID))
	switch {
	case id == "claude":
		return claudeContextDriver{}
	case id == "codex":
		return codexContextDriver{}
	case id == PlatformAntigravity && acp:
		return antigravityACPContextDriver{}
	case id == PlatformAntigravity:
		return antigravityPrintContextDriver{}
	case id == "gemini":
		return geminiContextDriver{}
	case id == "dsh":
		return dshContextDriver{}
	case id == "opencode":
		return opencodeContextDriver{}
	case id == "cursor":
		return cursorContextDriver{}
	case isGenericACPPlatform(id):
		return genericACPContextDriver{id: id}
	default:
		return genericUserPrependDriver{id: id}
	}
}

// AllRegisteredDrivers returns all 9 canonical harness drivers for matrix tests & introspection.
func AllRegisteredDrivers() []HarnessContextDriver {
	return []HarnessContextDriver{
		claudeContextDriver{},
		codexContextDriver{},
		antigravityACPContextDriver{},
		antigravityPrintContextDriver{},
		geminiContextDriver{},
		dshContextDriver{},
		opencodeContextDriver{},
		cursorContextDriver{},
		genericACPContextDriver{id: "acp:generic"},
	}
}

// --- Shared helpers ---

func decorateCommonTurn(caps ContextCapabilities, turn TurnContext, text string) (string, bool) {
	if turn.Steering || !turn.ReminderEnabled || strings.TrimSpace(text) == "" {
		return text, false
	}
	if turn.FallbackPreamble != "" {
		return turn.FallbackPreamble + "\n\n---\n\n" + text, true
	}
	if turn.CompactReminder == "" {
		return text, false
	}
	shouldInject := false
	if turn.PendingReason != "" {
		shouldInject = true
	} else if caps.DefaultTurnReminder && turn.PromptsSent >= turn.RulesFrom {
		shouldInject = true
	}
	if !shouldInject {
		return text, false
	}
	return turn.CompactReminder + "\n\n---\n\n" + text, true
}

func commonLifecyclePatch(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	switch ev.Kind {
	case LifecycleResumeFallbackNew:
		if bundle.Preamble != "" {
			return LifecyclePatch{PrependPrompt: bundle.Preamble, ArmAnchor: "resume_fallback"}
		}
		return LifecyclePatch{ArmAnchor: "resume_fallback"}
	case LifecycleNativeFork:
		if bundle.Preamble != "" {
			return LifecyclePatch{PrependPrompt: compactForkIdentityAnchor(bundle), ArmAnchor: "native_fork"}
		}
		return LifecyclePatch{ArmAnchor: "native_fork"}
	case LifecycleReattach:
		return LifecyclePatch{ArmAnchor: "reattach", RestoreMemory: true}
	case LifecycleCompaction:
		return LifecyclePatch{ArmAnchor: "compaction"}
	case LifecycleProviderSwitch:
		return LifecyclePatch{ArmAnchor: "switch"}
	case LifecycleAwaitingFirst:
		return LifecyclePatch{PrependPrompt: bundle.Preamble}
	default:
		return LifecyclePatch{}
	}
}

func compactForkIdentityAnchor(bundle ContextBundle) string {
	var b strings.Builder
	b.WriteString("ARK SESSION FORK IDENTITY (added by ARK, not typed by the person):\n")
	b.WriteString("- This is a newly forked ARK session: use ARK_SESSION_ID=")
	b.WriteString(bundle.SessionID)
	if bundle.ProjectID != "" {
		b.WriteString(" in project ")
		b.WriteString(bundle.ProjectName)
		b.WriteString(" (")
		b.WriteString(bundle.ProjectID)
		b.WriteString(")")
	}
	b.WriteString(" with $ARKT and X-ARK-Session: $ARK_SESSION_ID.\n")
	b.WriteString("- Do NOT write under the parent session's ID or claim parent checkouts without checking ownership.\n")
	if bundle.CompactRules != "" {
		b.WriteString(bundle.CompactRules)
	}
	return strings.TrimSpace(b.String())
}

func detectTokenDropCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	if prevTokens < 60000 {
		return CompactionSignal{}, false
	}
	obj, ok := jsonLineObject(line)
	if !ok {
		return CompactionSignal{}, false
	}
	usage := objOr(obj.Value("usage"))
	if usage == nil {
		if msg := objOr(obj.Value("message")); msg != nil {
			usage = objOr(msg.Value("usage"))
		}
	}
	if usage == nil {
		return CompactionSignal{}, false
	}
	cur := intOr(usage.Value("input_tokens"), 0) + intOr(usage.Value("cache_read_input_tokens"), 0)
	if cur <= 0 {
		cur = intOr(usage.Value("prompt_tokens"), 0)
	}
	if cur > 0 && cur*2 < prevTokens {
		return CompactionSignal{Source: "token_drop", PreTokens: prevTokens, PostTokens: cur}, true
	}
	return CompactionSignal{}, false
}

func setEnvKV(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			out = append(out, prefix+value)
			replaced = true
		} else {
			out = append(out, kv)
		}
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func hasEnvKV(env []string, key string) bool {
	prefix := key + "="
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) && len(kv) > len(prefix) {
			return true
		}
	}
	return false
}

// mergeClaudeSystemPromptArgs ensures ARK's session block is merged even if a
// custom Claude command already supplies --append-system-prompt(-file).
func mergeClaudeSystemPromptArgs(argv []string, preamble, workspace string) []string {
	if preamble == "" || workspace == "" {
		return argv
	}
	idxInline := indexOf(argv, "--append-system-prompt")
	idxFile := indexOf(argv, "--append-system-prompt-file")
	if idxInline < 0 && idxFile < 0 {
		return append(argv, systemPromptArgs(preamble, workspace)...)
	}
	var existing string
	out := make([]string, 0, len(argv)+2)
	for i := 0; i < len(argv); i++ {
		if argv[i] == "--append-system-prompt" && i+1 < len(argv) {
			existing = strings.TrimSpace(existing + "\n\n" + argv[i+1])
			i++
			continue
		}
		if argv[i] == "--append-system-prompt-file" && i+1 < len(argv) {
			if raw, err := os.ReadFile(argv[i+1]); err == nil {
				existing = strings.TrimSpace(existing + "\n\n" + string(raw))
			}
			i++
			continue
		}
		out = append(out, argv[i])
	}
	combined := preamble
	if existing != "" {
		combined = existing + "\n\n---\n\n" + preamble
	}
	return append(out, systemPromptArgs(combined, workspace)...)
}

// --- 1. Claude Code Driver ---

type claudeContextDriver struct{}

func (claudeContextDriver) ID() string { return "claude" }
func (claudeContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:            DeliverySystemPromptFile,
		SurvivesCompaction:       true,
		DefaultTurnReminder:      false,
		SupportsNativeMCP:        true,
		SupportsCompactionEvent:  true,
		SupportsSteer:            true,
		SupportsProjectIsolation: true,
		PromptArgMaxBytes:        argPromptMax,
	}
}
func (claudeContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	patch := StartupPatch{Argv: argv, Env: env}
	if bundle.Preamble != "" && bundle.Workspace != "" {
		patch.Argv = mergeClaudeSystemPromptArgs(argv, bundle.Preamble, bundle.Workspace)
		patch.SystemPromptFile = filepath.Join(bundle.Workspace, sessionBlockFileName)
	}
	// Isolate project-scoped Claude auto-memory unless explicitly disabled,
	// preventing cross-project memory leakage under shared runtime/agent-sessions/.
	if strings.ToLower(strings.TrimSpace(os.Getenv("ARK_CLAUDE_ISOLATE_MEMORY"))) != "0" &&
		bundle.ProjectID != "" && bundle.SessionDir != "" && !hasEnvKV(env, "ARK_CLAUDE_MEMORY_DIR") {
		memDir := filepath.Join(filepath.Dir(bundle.SessionDir), ".claude-project-memory", bundle.ProjectID)
		_ = os.MkdirAll(memDir, 0o700)
		patch.Env = setEnvKV(patch.Env, "ARK_CLAUDE_MEMORY_DIR", memDir)
	}
	return patch
}
func (d claudeContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (claudeContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (claudeContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	if len(argv) > 0 && cfg.ConfigPath != "" && !contains(argv, "--mcp-config") {
		out := make([]string, 0, len(argv)+2)
		out = append(out, argv[0], "--mcp-config", cfg.ConfigPath)
		out = append(out, argv[1:]...)
		return MCPPatch{Argv: out, Env: env, Attached: true}
	}
	return MCPPatch{Argv: argv, Env: env, Attached: false}
}
func (claudeContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	obj, ok := jsonLineObject(line)
	if !ok {
		return CompactionSignal{}, false
	}
	if strOr(obj.Value("type")) == "system" && strOr(obj.Value("subtype")) == "compact_boundary" {
		meta := objOr(obj.Value("compact_metadata"))
		return CompactionSignal{
			Source:     "claude_compact_boundary",
			PreTokens:  intOr(meta.Value("pre_tokens"), prevTokens),
			PostTokens: intOr(meta.Value("post_tokens"), 0),
		}, true
	}
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 2. Codex Driver (app-server & exec) ---

type codexContextDriver struct{}

func (codexContextDriver) ID() string { return "codex" }
func (codexContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:           DeliveryDeveloperInstructions,
		SurvivesCompaction:      true,
		DefaultTurnReminder:     false,
		SupportsNativeMCP:       true,
		SupportsCompactionEvent: true,
		SupportsSteer:           true,
		PromptArgMaxBytes:       argPromptMax,
	}
}
func (codexContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	patch := StartupPatch{
		Argv:                argv,
		Env:                 env,
		PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == "",
	}
	// Supply compact ARK rules via native developerInstructions so they survive
	// Codex context compaction with system/developer-level hierarchy priority.
	if bundle.CompactRules != "" {
		patch.DeveloperInstructions = bundle.CompactRules
	} else if bundle.Preamble != "" {
		patch.DeveloperInstructions = bundle.Preamble
	}
	return patch
}
func (d codexContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (codexContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (codexContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	if len(argv) == 0 || cfg.BinaryPath == "" {
		return MCPPatch{Argv: argv, Env: env, Attached: false}
	}
	cmdFlag := "mcp_servers.ark.command=" + strconvQuote(cfg.BinaryPath)
	argsFlag := `mcp_servers.ark.args=["mcp"]`
	at := 1
	if !cfg.CodexApp {
		if idx := indexOf(argv, "exec"); idx >= 0 {
			at = idx + 1
		}
	}
	out := make([]string, 0, len(argv)+4)
	out = append(out, argv[:at]...)
	out = append(out, "-c", cmdFlag, "-c", argsFlag)
	out = append(out, argv[at:]...)
	return MCPPatch{Argv: out, Env: env, Attached: true}
}
func (codexContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	obj, ok := jsonLineObject(line)
	if !ok {
		return CompactionSignal{}, false
	}
	if it := objOr(obj.Value("item")); it != nil {
		if strOr(it.Value("type")) == "contextCompaction" ||
			(strOr(it.Value("type")) == "error" && strings.Contains(strOr(it.Value("message")), "Codex compacted")) {
			return CompactionSignal{Source: "codex_context_compaction", PreTokens: prevTokens}, true
		}
	}
	if strOr(obj.Value("method")) == "thread/compacted" {
		return CompactionSignal{Source: "codex_context_compaction", PreTokens: prevTokens}, true
	}
	if strOr(obj.Value("method")) == "item/completed" {
		if p := objOr(obj.Value("params")); p != nil {
			if it := objOr(p.Value("item")); it != nil && strOr(it.Value("type")) == "contextCompaction" {
				return CompactionSignal{Source: "codex_context_compaction", PreTokens: prevTokens}, true
			}
		}
	}
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 3. Antigravity ACP Driver ---

type antigravityACPContextDriver struct{}

func (antigravityACPContextDriver) ID() string { return PlatformAntigravity }
func (antigravityACPContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliveryUserPrepend,
		SurvivesCompaction:  false,
		DefaultTurnReminder: true,
		SupportsNativeMCP:   true,
		SupportsSteer:       true,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (antigravityACPContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	return StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
}
func (d antigravityACPContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (antigravityACPContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (antigravityACPContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	return MCPPatch{Argv: argv, Env: env, Attached: cfg.ConfigPath != ""}
}
func (antigravityACPContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 4. Antigravity Print Driver (`agy -p`) ---

type antigravityPrintContextDriver struct{}

func (antigravityPrintContextDriver) ID() string { return "antigravity_print" }
func (antigravityPrintContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliveryUserPrepend,
		SurvivesCompaction:  false,
		DefaultTurnReminder: true,
		SupportsNativeMCP:   false,
		SupportsSteer:       false,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (antigravityPrintContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	return StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
}
func (d antigravityPrintContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (antigravityPrintContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (antigravityPrintContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	return MCPPatch{Argv: argv, Env: env, Attached: false}
}
func (antigravityPrintContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 5. Gemini CLI Driver ---

type geminiContextDriver struct{}

func (geminiContextDriver) ID() string { return "gemini" }
func (geminiContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliverySystemEnvMD,
		SurvivesCompaction:  true,
		DefaultTurnReminder: true,
		SupportsNativeMCP:   true,
		SupportsSteer:       false,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (geminiContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	patch := StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
	// Write a session-private system prompt file and point GEMINI_SYSTEM_MD to it
	// when unset so Gemini CLI preserves ARK rules across compactions without
	// colliding with workspace files.
	dir := bundle.SessionDir
	if dir == "" {
		dir = bundle.Workspace
	}
	if bundle.Preamble != "" && dir != "" {
		sysPath := filepath.Join(dir, "ark-system-prompt.md")
		if err := os.WriteFile(sysPath, []byte(bundle.Preamble+"\n"), 0o600); err == nil {
			patch.SystemPromptFile = sysPath
			if !hasEnvKV(env, "GEMINI_SYSTEM_MD") {
				patch.Env = setEnvKV(patch.Env, "GEMINI_SYSTEM_MD", sysPath)
			}
		}
	}
	return patch
}
func (d geminiContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (geminiContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (geminiContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	if cfg.Workspace == "" || cfg.BinaryPath == "" {
		return MCPPatch{Argv: argv, Env: env, Attached: false}
	}
	dir := filepath.Join(cfg.Workspace, ".gemini")
	settingsPath := filepath.Join(dir, "settings.json")
	if _, err := os.Stat(settingsPath); err == nil {
		return MCPPatch{Argv: argv, Env: env, Attached: true}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return MCPPatch{Argv: argv, Env: env, Attached: false}
	}
	payload := map[string]any{
		"mcpServers": map[string]any{
			"ark": map[string]any{"command": cfg.BinaryPath, "args": []string{"mcp"}},
		},
	}
	if raw, err := json.MarshalIndent(payload, "", "  "); err == nil {
		if os.WriteFile(settingsPath, raw, 0o600) == nil {
			return MCPPatch{Argv: argv, Env: env, Attached: true}
		}
	}
	return MCPPatch{Argv: argv, Env: env, Attached: false}
}
func (geminiContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 6. DSH Driver (dsh_stream & headless) ---

type dshContextDriver struct{}

func (dshContextDriver) ID() string { return "dsh" }
func (dshContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliveryBridgeSystem,
		SurvivesCompaction:  false,
		DefaultTurnReminder: true,
		SupportsNativeMCP:   true,
		SupportsSteer:       true,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (dshContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	patch := StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
	dir := bundle.SessionDir
	if dir == "" {
		dir = bundle.Workspace
	}
	if bundle.Preamble != "" && dir != "" {
		sysPath := filepath.Join(dir, "ark-system-prompt.md")
		if os.WriteFile(sysPath, []byte(bundle.Preamble+"\n"), 0o600) == nil {
			patch.SystemPromptFile = sysPath
			patch.Env = setEnvKV(patch.Env, "ARK_SYSTEM_PROMPT_FILE", sysPath)
		}
	}
	return patch
}
func (d dshContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (dshContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (dshContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	if cfg.ConfigPath == "" {
		return MCPPatch{Argv: argv, Env: env, Attached: false}
	}
	return MCPPatch{Argv: argv, Env: setEnvKV(env, "ARK_MCP_CONFIG", cfg.ConfigPath), Attached: true}
}
func (dshContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 7. OpenCode Driver ---

type opencodeContextDriver struct{}

func (opencodeContextDriver) ID() string { return "opencode" }
func (opencodeContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliveryUserPrepend,
		SurvivesCompaction:  false,
		DefaultTurnReminder: false,
		SupportsNativeMCP:   true,
		SupportsSteer:       false,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (opencodeContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	return StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
}
func (d opencodeContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (opencodeContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (opencodeContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	if cfg.ConfigPath == "" {
		return MCPPatch{Argv: argv, Env: env, Attached: false}
	}
	return MCPPatch{Argv: argv, Env: setEnvKV(env, "ARK_MCP_CONFIG", cfg.ConfigPath), Attached: true}
}
func (opencodeContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 8. Cursor Driver ---

type cursorContextDriver struct{}

func (cursorContextDriver) ID() string { return "cursor" }
func (cursorContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliveryUserPrepend,
		SurvivesCompaction:  false,
		DefaultTurnReminder: false,
		SupportsNativeMCP:   true,
		SupportsSteer:       false,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (cursorContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	return StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
}
func (d cursorContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (cursorContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (cursorContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	if cfg.ConfigPath == "" {
		return MCPPatch{Argv: argv, Env: env, Attached: false}
	}
	return MCPPatch{Argv: argv, Env: setEnvKV(env, "ARK_MCP_CONFIG", cfg.ConfigPath), Attached: true}
}
func (cursorContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- 9. Generic ACP Driver (`acp:*`) ---

type genericACPContextDriver struct{ id string }

func (d genericACPContextDriver) ID() string { return d.id }
func (genericACPContextDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{
		SystemChannel:       DeliveryUserPrepend,
		SurvivesCompaction:  false,
		DefaultTurnReminder: false,
		SupportsNativeMCP:   true,
		SupportsSteer:       true,
		PromptArgMaxBytes:   argPromptMax,
	}
}
func (genericACPContextDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	return StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
}
func (d genericACPContextDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (genericACPContextDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (genericACPContextDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	return MCPPatch{Argv: argv, Env: env, Attached: cfg.ConfigPath != ""}
}
func (genericACPContextDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// --- Fallback driver for custom presets ---

type genericUserPrependDriver struct{ id string }

func (d genericUserPrependDriver) ID() string { return d.id }
func (genericUserPrependDriver) Capabilities() ContextCapabilities {
	return ContextCapabilities{SystemChannel: DeliveryUserPrepend, PromptArgMaxBytes: argPromptMax}
}
func (genericUserPrependDriver) PrepareStartupContext(bundle ContextBundle, argv, env []string) StartupPatch {
	return StartupPatch{Argv: argv, Env: env, PrependUserPreamble: bundle.ResumeID == "" && bundle.ForkID == ""}
}
func (d genericUserPrependDriver) DecorateTurnInput(turn TurnContext, text string) (string, bool) {
	return decorateCommonTurn(d.Capabilities(), turn, text)
}
func (genericUserPrependDriver) RebuildAfterLifecycleEvent(ev LifecycleEvent, bundle ContextBundle) LifecyclePatch {
	return commonLifecyclePatch(ev, bundle)
}
func (genericUserPrependDriver) AttachMCP(cfg MCPConfig, argv, env []string) MCPPatch {
	return MCPPatch{Argv: argv, Env: env, Attached: false}
}
func (genericUserPrependDriver) DetectCompaction(line string, prevTokens int64) (CompactionSignal, bool) {
	return detectTokenDropCompaction(line, prevTokens)
}

// Suppress unused import warning when pyjson is referenced via helpers.
var _ *pyjson.Object
