// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestHarnessContextMatrix_9HarnessesBy8Scenarios(t *testing.T) {
	drivers := AllRegisteredDrivers()
	if len(drivers) != 9 {
		t.Fatalf("expected 9 registered harness drivers, got %d", len(drivers))
	}

	// Build a realistic >16 KB production rules text to prove compact distillation.
	longRules := "CORE RULES (rules r-test):\n" + strings.Repeat("C-detail: follow ARK workflow strictly and record every artifact.\n", 280)
	if len(longRules) < 16000 {
		t.Fatalf("test fixture rules unexpectedly short: %d", len(longRules))
	}

	for _, drv := range drivers {
		id := drv.ID()
		caps := drv.Capabilities()
		isACP := id == "antigravity" || id == "acp:generic"
		platform := id
		if id == "antigravity_print" {
			platform = PlatformAntigravity
		}

		t.Run(id, func(t *testing.T) {
			tmp := t.TempDir()
			m, err := Open(tmp)
			if err != nil {
				t.Fatal(err)
			}
			projRef := pyjson.NewObject("id", "prj_matrix", "name", "MatrixProj")
			hooks := &Hooks{
				Project:          func() (*pyjson.Object, error) { return projRef, nil },
				CoreRules:        func(_, _ string) string { return longRules },
				CoreRulesVersion: func(_, _ string) string { return "r-matrix-v1" },
			}
			m.TurnHooks = func(*Session) *Hooks { return hooks }

			s := &Session{
				ID:     "s_mat_" + strings.ReplaceAll(id, ":", "_"),
				Folder: filepath.Join(tmp, "sess_"+strings.ReplaceAll(id, ":", "_")),
				m:      m,
				Meta: pyjson.NewObject(
					"id", "s_mat_"+strings.ReplaceAll(id, ":", "_"),
					"platform", platform,
					"owner", "tester",
					"actor", "tester",
					"title", "Matrix test "+id,
					"task_ref", "T-0941",
					"access_mode", "full_access",
					"project", projRef,
					"turn", int64(2),
					"rules_reminder", true,
				),
			}
			if err := os.MkdirAll(filepath.Join(s.Folder, "workspace"), 0o755); err != nil {
				t.Fatal(err)
			}
			if isACP && id == "antigravity" {
				s.Meta.Set("antigravity_acp", pyjson.NewObject("phase", "ready")).Set("stream_input", true)
			}
			if id == "dsh" {
				s.Meta.Set("dsh_stream", true).Set("stream_input", true)
			}
			m.mu.Lock()
			m.sessions[s.ID] = s
			m.mu.Unlock()

			// S1: Startup context + MCP attachment
			bundle := ContextBundle{
				SessionID:    s.ID,
				PlatformID:   platform,
				ProjectID:    "prj_matrix",
				ProjectName:  "MatrixProj",
				Workspace:    filepath.Join(s.Folder, "workspace"),
				SessionDir:   s.Folder,
				Preamble:     "ARK SESSION (test preamble)\n" + compactRulesText(longRules, "r-matrix-v1"),
				CompactRules: compactRulesText(longRules, "r-matrix-v1"),
				RulesVersion: "r-matrix-v1",
				IsACP:        isACP,
			}
			s1Patch := drv.PrepareStartupContext(bundle, []string{"bin", "--existing"}, []string{"PATH=/usr/bin"})
			if len(s1Patch.Argv) == 0 {
				t.Fatalf("[%s/S1] expected startup args preserved", id)
			}
			s1Env := envMapOf(s1Patch.Env)
			mcpCfgPath := filepath.Join(s.Folder, "mcp-config.json")
			_ = os.WriteFile(mcpCfgPath, []byte(`{"mcpServers":{"ark":{"command":"/usr/local/bin/ark-server","args":["mcp"]}}}`), 0o600)
			mcpPatch := drv.AttachMCP(MCPConfig{
				SessionDir: s.Folder,
				Workspace:  filepath.Join(s.Folder, "workspace"),
				BinaryPath: "/usr/local/bin/ark-server",
				ConfigPath: mcpCfgPath,
				CodexApp:   id == "codex",
				IsACP:      isACP,
			}, s1Patch.Argv, s1Patch.Env)
			mcpEnv := envMapOf(mcpPatch.Env)
			switch id {
			case "claude":
				if s1Env["ARK_CLAUDE_MEMORY_DIR"] == "" {
					t.Fatalf("[claude/S1] expected ARK_CLAUDE_MEMORY_DIR project isolation")
				}
				if !mcpPatch.Attached || !strings.Contains(strings.Join(mcpPatch.Argv, " "), "--mcp-config") {
					t.Fatalf("[claude/S1] expected --mcp-config in MCP args: %v", mcpPatch.Argv)
				}
				merged := mergeClaudeSystemPromptArgs([]string{"claude", "--append-system-prompt", "user-note"}, bundle.Preamble, bundle.Workspace)
				if !strings.Contains(strings.Join(merged, " "), "--append-system-prompt") {
					t.Fatalf("[claude/S1] mergeClaudeSystemPromptArgs failed: %v", merged)
				}
			case "gemini":
				if s1Env["GEMINI_SYSTEM_MD"] == "" {
					t.Fatalf("[gemini/S1] expected GEMINI_SYSTEM_MD in env")
				}
				if _, err := os.Stat(s1Env["GEMINI_SYSTEM_MD"]); err != nil {
					t.Fatalf("[gemini/S1] GEMINI_SYSTEM_MD file missing: %v", err)
				}
				if !mcpPatch.Attached {
					t.Fatalf("[gemini/S1] expected AttachMCP attached=true")
				}
				if _, err := os.Stat(filepath.Join(s.Folder, "workspace", ".gemini", "settings.json")); err != nil {
					t.Fatalf("[gemini/S1] .gemini/settings.json missing: %v", err)
				}
			case "dsh":
				if s1Env["ARK_SYSTEM_PROMPT_FILE"] == "" || mcpEnv["ARK_MCP_CONFIG"] == "" || !mcpPatch.Attached {
					t.Fatalf("[dsh/S1] expected ARK_SYSTEM_PROMPT_FILE and ARK_MCP_CONFIG")
				}
			case "codex":
				if !mcpPatch.Attached || !strings.Contains(strings.Join(mcpPatch.Argv, " "), "mcp_servers.ark") {
					t.Fatalf("[codex/S1] expected codex mcp_servers.ark -c flag: %v", mcpPatch.Argv)
				}
			case "opencode", "cursor":
				if !mcpPatch.Attached || mcpEnv["ARK_MCP_CONFIG"] == "" {
					t.Fatalf("[%s/S1] expected ARK_MCP_CONFIG env", id)
				}
			}

			// S2: Awaiting-first prompt consumption & compact anchor build
			anchor := m.buildCompactAnchor(hooks, s, pyjson.NewObject("id", platform), projRef, "tester", "")
			if !strings.Contains(anchor, "ARK RULES REMINDER (rules r-matrix-v1)") {
				t.Fatalf("[%s/S2] missing reminder header: %q", id, anchor)
			}
			if len(anchor) > 1500 {
				t.Fatalf("[%s/S2] compact anchor bloated (%d bytes > 1500 B)", id, len(anchor))
			}

			// S3: Normal multi-turn vs steering==true skip
			m.mu.Lock()
			steerOut, steerInjected := prepareTurnAnchorLocked(s, platform, isACP, 1, 1, true, anchor, "", "r-matrix-v1", "mid-turn steer")
			m.mu.Unlock()
			if steerInjected || steerOut != "mid-turn steer" {
				t.Fatalf("[%s/S3] steering==true must NEVER inject reminder; injected=%v out=%q", id, steerInjected, steerOut)
			}
			m.mu.Lock()
			normalOut, normalInjected := prepareTurnAnchorLocked(s, platform, isACP, 1, 1, false, anchor, "", "r-matrix-v1", "normal follow-up")
			m.mu.Unlock()
			if caps.DefaultTurnReminder && !normalInjected {
				t.Fatalf("[%s/S3] DefaultTurnReminder harness must inject compact anchor on normal follow-up", id)
			}
			if !caps.DefaultTurnReminder && normalInjected {
				t.Fatalf("[%s/S3] non-DefaultTurnReminder harness must NOT inject on normal turn 2 (got %q)", id, normalOut)
			}

			// S4: Compaction detection -> event-driven compact re-anchor
			var compactLine string
			switch id {
			case "claude":
				compactLine = `{"type":"system","subtype":"compact_boundary","compact_metadata":{"pre_tokens":140000}}`
			case "codex":
				compactLine = `{"method":"thread/compacted","params":{"threadId":"thr_1"}}`
			default:
				// Seed high-water token mark then emit >40% drop.
				m.mu.Lock()
				contextStateLocked(s).Set("last_input_tokens", int64(120000))
				m.mu.Unlock()
				compactLine = `{"usage":{"input_tokens":32000}}`
			}
			m.observeContextStreamLine(s, compactLine)
			m.mu.Lock()
			st := contextStateLocked(s)
			if intOr(st.Value("compaction_count"), 0) < 1 || strOr(st.Value("pending_anchor_reason")) != "compaction" {
				m.mu.Unlock()
				t.Fatalf("[%s/S4] compaction signal not recorded: %v", id, pyjson.Dumps(st))
			}
			postCompactOut, postCompactInjected := prepareTurnAnchorLocked(s, platform, isACP, 2, 1, false, anchor, "", "r-matrix-v1", "continue work")
			afterReason := strOr(st.Value("pending_anchor_reason"))
			m.mu.Unlock()
			if !postCompactInjected || !strings.Contains(postCompactOut, "ARK RULES REMINDER") {
				t.Fatalf("[%s/S4] post-compaction re-anchor did not fire: injected=%v", id, postCompactInjected)
			}
			if afterReason != "" {
				t.Fatalf("[%s/S4] pending_anchor_reason not cleared after re-anchor: %q", id, afterReason)
			}

			// S5: Cross-harness switch <=16 KB structured handoff + base64 stripping
			hugeB64 := strings.Repeat("QUJDREVGR0hJSktMTU5PUA==", 80)
			rawLine := `{"type":"image","data":"` + hugeB64 + `","uri":"data:image/png;base64,` + hugeB64 + `"}`
			stripped := StripHandoffBase64(rawLine)
			if strings.Contains(stripped, hugeB64[:64]) || !strings.Contains(stripped, "[base64-omitted]") {
				t.Fatalf("[%s/S5] StripHandoffBase64 failed to strip payload", id)
			}
			var turns []HandoffTurn
			for i := 0; i < 25; i++ {
				turns = append(turns, HandoffTurn{Role: "assistant", Text: strings.Repeat("verified metric pass ", 120)})
			}
			summary := (defaultHandoffSummaryBuilder{}).BuildSummary(s, turns, "/tmp/raw.txt")
			if len(summary) > maxStructuredHandoffBytes || !strings.Contains(summary, "T-0941") {
				t.Fatalf("[%s/S5] structured handoff violated 16KB bound or dropped task_ref: len=%d", id, len(summary))
			}

			// S6: Native fork identity anchor
			forkPatch := drv.RebuildAfterLifecycleEvent(LifecycleEvent{Kind: LifecycleNativeFork}, bundle)
			if !strings.Contains(forkPatch.PrependPrompt, s.ID) || !strings.Contains(forkPatch.PrependPrompt, "ARK SESSION FORK IDENTITY") {
				t.Fatalf("[%s/S6] bad fork identity anchor: %q", id, forkPatch.PrependPrompt)
			}

			// S7: Server restart reattach recovery (relay.go:reattach)
			m.restoreContextAfterReattach(s)
			m.mu.Lock()
			reattachReason := strOr(contextStateLocked(s).Value("pending_anchor_reason"))
			agyRem := s.agyRulesReminder
			dshRem := s.dsh.rulesReminder
			m.mu.Unlock()
			if reattachReason != "reattach" {
				t.Fatalf("[%s/S7] expected pending_anchor_reason=reattach, got %q", id, reattachReason)
			}
			if id == "antigravity" && agyRem == "" {
				t.Fatalf("[antigravity/S7] agyRulesReminder not rebuilt after reattach")
			}
			if id == "dsh" && dshRem == "" {
				t.Fatalf("[dsh/S7] dsh.rulesReminder not rebuilt after reattach")
			}

			// S8: Waiting-state compliance corrector closed-loop check
			var delivered []string
			m.ComplianceDeliver = func(_ *Session, prompt string) error {
				delivered = append(delivered, prompt)
				return nil
			}
			turnAt := NowISO()
			m.mu.Lock()
			s.Meta.Set("turn_end", pyjson.NewObject("at", turnAt, "outcome", "waiting", "inspected_by", "assistant"))
			m.mu.Unlock()
			fired := m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, turnAt, &TurnInspectResult{
				Outcome:       "waiting",
				ViolationKind: "unpushed_question",
				Reason:        "Asked scope choice only in chat",
				Questions:     []string{"Should we use A or B?"},
				InspectedBy:   "assistant",
			})
			if !fired || len(delivered) != 1 || !strings.Contains(delivered[0], "ark_ask") {
				t.Fatalf("[%s/S8] compliance corrector failed to fire: fired=%v delivered=%v", id, fired, delivered)
			}
			// Legitimate blocker must NEVER fire.
			turnAt2 := NowISO() + "_b"
			m.mu.Lock()
			s.Meta.Set("turn_end", pyjson.NewObject("at", turnAt2, "outcome", "waiting", "inspected_by", "assistant"))
			m.mu.Unlock()
			if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, turnAt2, &TurnInspectResult{
				Outcome:       "waiting",
				ViolationKind: "legitimate_blocker",
				Reason:        "Need SSH key passphrase",
				InspectedBy:   "assistant",
			}) {
				t.Fatalf("[%s/S8] legitimate_blocker must NEVER trigger auto-correction", id)
			}
		})
	}
}

func TestCompactRulesTextPreservesShortAndDistillsLong(t *testing.T) {
	short := "C1. Read context.\nC2. Write task."
	if got := compactRulesText(short, "r-1"); got != short {
		t.Fatalf("short rules must stay verbatim, got %q", got)
	}
	long := strings.Repeat("Rule line with lots of detail for production prompt.\n", 300)
	got := compactRulesText(long, "r-prod")
	if len(got) >= 1200 {
		t.Fatalf("long rules must distill to <1200 B, got %d B", len(got))
	}
	for _, want := range []string{"r-prod", "C1/C7", "C2/C3/C4", "C5/P1/P6", "ark_*"} {
		if !strings.Contains(got, want) {
			t.Fatalf("distilled rules missing %q: %s", want, got)
		}
	}
}

func TestComplianceCorrectorGuardrailsAndAntiLoop(t *testing.T) {
	tmp := t.TempDir()
	m, err := Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_comp_1",
		Folder: filepath.Join(tmp, "s_comp_1"),
		m:      m,
		Meta: pyjson.NewObject(
			"id", "s_comp_1",
			"platform", "claude",
			"access_mode", "full_access",
			"status", "finished",
		),
	}
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	var mu sync.Mutex
	var prompts []string
	m.ComplianceDeliver = func(_ *Session, p string) error {
		mu.Lock()
		prompts = append(prompts, p)
		mu.Unlock()
		return nil
	}

	// 1. Read-only access mode blocked.
	t1 := "2026-12-24T01:00:00Z"
	m.mu.Lock()
	s.Meta.Set("access_mode", "read_only")
	s.Meta.Set("turn_end", pyjson.NewObject("at", t1, "outcome", "waiting", "inspected_by", "assistant"))
	m.mu.Unlock()
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t1, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_review", InspectedBy: "assistant"}) {
		t.Fatal("read_only session must not auto-correct")
	}

	// 2. Setup mode blocked.
	m.mu.Lock()
	s.Meta.Set("access_mode", "full_access").Set("mode", "setup")
	m.mu.Unlock()
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t1, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_review", InspectedBy: "assistant"}) {
		t.Fatal("setup mode session must not auto-correct")
	}

	// 3. Opt-out flag respected.
	m.mu.Lock()
	s.Meta.Delete("mode")
	s.Meta.Set("compliance_auto_correct", false)
	m.mu.Unlock()
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t1, &TurnInspectResult{Outcome: "waiting", ViolationKind: "announcement_only", InspectedBy: "assistant"}) {
		t.Fatal("opt-out compliance_auto_correct=false must disable auto-correct")
	}

	// 4. Full-access main session: max 1/turn and max 2 consecutive nudges, then cap stops 3rd.
	m.mu.Lock()
	s.Meta.Delete("compliance_auto_correct")
	m.mu.Unlock()
	if !m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t1, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_review", InspectedBy: "assistant"}) {
		t.Fatal("expected 1st nudge on turn 1")
	}
	// Duplicate on same turn must be rejected.
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t1, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_review", InspectedBy: "assistant"}) {
		t.Fatal("duplicate nudge on same turnAt must be rejected")
	}
	// 2nd consecutive turn succeeds.
	t2 := "2026-12-24T01:01:00Z"
	m.mu.Lock()
	s.Meta.Set("turn_end", pyjson.NewObject("at", t2, "outcome", "waiting", "inspected_by", "assistant"))
	m.mu.Unlock()
	if !m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t2, &TurnInspectResult{Outcome: "waiting", ViolationKind: "announcement_only", InspectedBy: "assistant"}) {
		t.Fatal("expected 2nd consecutive nudge on turn 2")
	}
	// 3rd consecutive turn MUST hit anti-loop cap!
	t3 := "2026-12-24T01:02:00Z"
	m.mu.Lock()
	s.Meta.Set("turn_end", pyjson.NewObject("at", t3, "outcome", "waiting", "inspected_by", "assistant"))
	m.mu.Unlock()
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t3, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_question", InspectedBy: "assistant"}) {
		t.Fatal("3rd consecutive nudge must be blocked by maxConsecutiveCompliance=2")
	}
	// Human input resets consecutive counter so a subsequent turn can recover again.
	m.mu.Lock()
	resetComplianceNudgesLocked(s, "human follow-up message")
	m.mu.Unlock()
	if !m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t3, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_question", InspectedBy: "assistant"}) {
		t.Fatal("expected nudge to resume after human turn resets consecutive counter")
	}

	// Verify RunTurnInspect invokes ComplianceCorrector asynchronously end-to-end.
	var wg sync.WaitGroup
	wg.Add(1)
	m.ComplianceDeliver = func(_ *Session, p string) error {
		mu.Lock()
		prompts = append(prompts, p)
		mu.Unlock()
		wg.Done()
		return nil
	}
	m.TurnInspector = func(_ context.Context, _ TurnInspectInput) (*TurnInspectResult, error) {
		return &TurnInspectResult{
			Outcome:       "waiting",
			ViolationKind: "unpushed_review",
			Reason:        "Asked for review in chat without calling ark_review_submit",
			InspectedBy:   "assistant",
		}, nil
	}
	t4 := "2026-12-24T01:03:00Z"
	m.mu.Lock()
	resetComplianceNudgesLocked(s, "human reset")
	s.Meta.Set("turn_end", pyjson.NewObject("at", t4, "outcome", "done"))
	m.scheduleTurnInspectLocked(s, "I finished the plan, please approve it here in chat?", t4, nil)
	m.mu.Unlock()

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for async TurnInspector -> ComplianceCorrector")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(prompts) != 4 {
		b, _ := json.Marshal(prompts)
		t.Fatalf("expected 4 total corrective prompts, got %d: %s", len(prompts), string(b))
	}
}

func TestComplianceCorrectorCoveredCheckSuppressesDelivery(t *testing.T) {
	tmp := t.TempDir()
	m, err := Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_comp_cov",
		Folder: filepath.Join(tmp, "s_comp_cov"),
		m:      m,
		Meta: pyjson.NewObject(
			"id", "s_comp_cov",
			"platform", "claude",
			"access_mode", "full_access",
			"status", "finished",
			"project", pyjson.NewObject("id", "proj_cov"),
		),
	}
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	delivered := 0
	m.ComplianceDeliver = func(_ *Session, _ string) error {
		delivered++
		return nil
	}
	var gotArgs [5]string
	var gotQs []string
	coverReturn := true
	m.ComplianceCoveredCheck = func(sessionID, projectID, kind, turnAt, lastAnswer string, questions []string) bool {
		gotArgs = [5]string{sessionID, projectID, kind, turnAt, lastAnswer}
		gotQs = questions
		return coverReturn
	}

	t1 := "2026-12-29T01:00:00Z"
	m.mu.Lock()
	s.Meta.Set("turn_end", pyjson.NewObject("at", t1, "outcome", "waiting", "inspected_by", "assistant"))
	m.mu.Unlock()

	res := &TurnInspectResult{
		Outcome:       "waiting",
		ViolationKind: "unpushed_review",
		Reason:        "T-1151 approval",
		Questions:     []string{"Approve T-1151?"},
		InspectedBy:   "assistant",
	}
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID, LastAnswerText: "Submitted T-1151."}, t1, res) {
		t.Fatal("expected covered check=true to suppress compliance correction")
	}
	if delivered != 0 {
		t.Fatalf("expected 0 delivered prompts when covered, got %d", delivered)
	}
	if gotArgs[0] != s.ID || gotArgs[1] != "proj_cov" || gotArgs[2] != "unpushed_review" || gotArgs[3] != t1 || gotArgs[4] != "Submitted T-1151." {
		t.Fatalf("unexpected ComplianceCoveredCheck args: %+v", gotArgs)
	}
	if len(gotQs) != 1 || gotQs[0] != "Approve T-1151?" {
		t.Fatalf("unexpected ComplianceCoveredCheck questions: %v", gotQs)
	}
	// Slot must not have been consumed while suppressed.
	m.mu.Lock()
	st := contextStateLocked(s)
	lastCorrected := strOr(st.Value("last_corrected_turn_at"))
	consec := intOr(st.Value("consecutive_compliance_nudges"), 0)
	m.mu.Unlock()
	if lastCorrected != "" || consec != 0 {
		t.Fatalf("expected slot/counter untouched when suppressed, got last=%q consec=%d", lastCorrected, consec)
	}

	// When covered check returns false, delivery proceeds normally.
	coverReturn = false
	if !m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID, LastAnswerText: "Please approve."}, t1, res) {
		t.Fatal("expected delivery to proceed when covered check returns false")
	}
	if delivered != 1 {
		t.Fatalf("expected 1 delivered prompt, got %d", delivered)
	}
}
