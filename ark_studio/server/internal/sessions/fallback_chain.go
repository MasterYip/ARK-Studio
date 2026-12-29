// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Plan B optional fallback-chain light plugin (T-0937 / D-1000).
//
// When the official "fallback-chain" plugin is enabled in the user's account
// prefs (prefs.official_plugins["fallback-chain"] == true) and configured in
// prefs.plugin_configs["fallback-chain"], a session that opts in (either via
// apply_all=true without per-session "off", or per-session "on") automatically
// falls back along the user's ordered sequence of (platform, model, effort,
// model_account, access_mode) on quota exhaustion and/or turn errors.
//
// Safety invariants:
//   - Disabled by default: nil policy -> zero behavior change.
//   - Never targets "shell" (unsandboxed local shell).
//   - Never escalates access_mode above the session's current rank.
//   - Never re-runs a session stopped by the user (stopRequested) or closed.
//   - Reuses accountUsable() / D-0390 isolation via Hooks.FallbackAccountUsable.
//   - Strict per-hour switch cap and per-streak tried-step tracking (no loops).

import (
	"encoding/json"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
)

const (
	FallbackChainPluginID    = "fallback-chain"
	fallbackChainDefaultMax  = 3
	fallbackChainHardMax     = 20
	fallbackChainMaxSteps    = 16
	fallbackChainDefaultText = "The previous turn hit a limit or failed, so ARK switched to the next fallback entry. Check the current workspace/file state and continue without redoing completed steps."
)

var fallbackAccessRank = map[string]int{
	"read_only":    0,
	"plan":         1,
	"ask":          2,
	"accept_edits": 3,
	"full_access":  4,
}

// FallbackChainStep is one ordered fallback entry.
type FallbackChainStep struct {
	Platform     string `json:"platform"`
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
	ModelAccount string `json:"model_account,omitempty"`
	AccessMode   string `json:"access_mode,omitempty"`
}

func (st FallbackChainStep) key() string {
	return strings.ToLower(strings.TrimSpace(st.Platform)) + "|" +
		strings.TrimSpace(st.Model) + "|" +
		strings.TrimSpace(st.Effort) + "|" +
		strings.TrimSpace(st.ModelAccount)
}

func (st FallbackChainStep) label() string {
	parts := []string{strings.TrimSpace(st.Platform)}
	if m := strings.TrimSpace(st.Model); m != "" {
		parts = append(parts, m)
	}
	if e := strings.TrimSpace(st.Effort); e != "" {
		parts = append(parts, e)
	}
	if a := strings.TrimSpace(st.ModelAccount); a != "" {
		parts = append(parts, a)
	}
	return strings.Join(parts, " / ")
}

// FallbackChainPolicy is the parsed, validated runtime config of one user's
// optional fallback-chain plugin.
type FallbackChainPolicy struct {
	Enabled            bool
	ApplyAll           bool
	TriggerQuota       bool
	TriggerError       bool
	MaxSwitchesPerHour int
	ResumePrompt       string
	Chain              []FallbackChainStep
}

// ParseFallbackChainPolicy reads prefs.official_plugins and prefs.plugin_configs
// and returns nil whenever the plugin is disabled or has no valid entries.
func ParseFallbackChainPolicy(officialPlugins, pluginConfigs *pyjson.Object) *FallbackChainPolicy {
	if officialPlugins == nil || !pyjson.Truthy(officialPlugins.Value(FallbackChainPluginID)) {
		return nil
	}
	cfg := objOr(nil)
	if pluginConfigs != nil {
		cfg = objOr(pluginConfigs.Value(FallbackChainPluginID))
	}
	applyAll := pyjson.Truthy(cfg.Value("apply_all"))
	triggerQuota := true
	if v, ok := cfg.Get("trigger_quota"); ok && v != nil {
		triggerQuota = pyjson.Truthy(v)
	}
	triggerError := true
	if v, ok := cfg.Get("trigger_error"); ok && v != nil {
		triggerError = pyjson.Truthy(v)
	}
	if !triggerQuota && !triggerError {
		return nil
	}
	maxPerHour := intOr(cfg.Value("max_switches_per_hour"), fallbackChainDefaultMax)
	if maxPerHour <= 0 {
		maxPerHour = fallbackChainDefaultMax
	}
	if maxPerHour > fallbackChainHardMax {
		maxPerHour = fallbackChainHardMax
	}
	rawChain := strings.TrimSpace(strOr(cfg.Value("chain")))
	if rawChain == "" {
		return nil
	}
	var parsed []FallbackChainStep
	if err := json.Unmarshal([]byte(rawChain), &parsed); err != nil {
		return nil
	}
	chain := make([]FallbackChainStep, 0, len(parsed))
	for _, st := range parsed {
		if len(chain) >= fallbackChainMaxSteps {
			break
		}
		p := strings.ToLower(strings.TrimSpace(st.Platform))
		if p == "" || p == "shell" {
			continue
		}
		chain = append(chain, FallbackChainStep{
			Platform:     p,
			Model:        limit(strings.TrimSpace(st.Model), 80),
			Effort:       limit(strings.TrimSpace(st.Effort), 40),
			ModelAccount: limit(strings.TrimSpace(st.ModelAccount), 40),
			AccessMode:   strings.ToLower(strings.TrimSpace(st.AccessMode)),
		})
	}
	if len(chain) == 0 {
		return nil
	}
	prompt := limit(strings.TrimSpace(strOr(cfg.Value("resume_prompt"))), 1000)
	if prompt == "" {
		prompt = fallbackChainDefaultText
	}
	return &FallbackChainPolicy{
		Enabled:            true,
		ApplyAll:           applyAll,
		TriggerQuota:       triggerQuota,
		TriggerError:       triggerError,
		MaxSwitchesPerHour: int(maxPerHour),
		ResumePrompt:       prompt,
		Chain:              chain,
	}
}

// SetFallbackChainMode stores the per-session override ("", "on", or "off").
func (m *Manager) SetFallbackChainMode(id, mode string) (*pyjson.Object, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "", "on", "off":
	default:
		return nil, serr("fallback_chain_mode must be '', 'on', or 'off'", 400, "BAD_FALLBACK_CHAIN_MODE")
	}
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if mode == "" {
		s.Meta.Delete("fallback_chain_mode")
	} else {
		s.Meta.Set("fallback_chain_mode", mode)
	}
	m.saveLocked(s)
	out := m.publicLocked(s, false)
	m.mu.Unlock()
	return out, nil
}

// turnErrorTextLocked returns a non-empty failure reason when a turn ended with
// an error (excluding user stops/cancellations). Caller holds m.mu.
func turnErrorTextLocked(meta *pyjson.Object) string {
	if te, ok := meta.Value("turn_end").(*pyjson.Object); ok {
		switch strOr(te.Value("outcome")) {
		case "error":
			if r := strings.TrimSpace(strOr(te.Value("reason"))); r != "" {
				return r
			}
			return "turn failed"
		case "stopped", "cancelled", "ok":
			return ""
		}
	}
	status := strOr(meta.Value("status"))
	if status == "errored" || status == "failed" {
		if e := strings.TrimSpace(strOr(meta.Value("error"))); e != "" {
			return e
		}
		return "session " + status
	}
	return ""
}

// clampFallbackAccess ensures a fallback step never escalates access_mode above
// the session's current access mode and stays valid on preset.
func (m *Manager) clampFallbackAccess(curAccess, requested string, preset *pyjson.Object) string {
	cur := strings.ToLower(strings.TrimSpace(curAccess))
	curRank, ok := fallbackAccessRank[cur]
	if !ok {
		cur, curRank = "read_only", 0
	}
	target := cur
	if req := strings.ToLower(strings.TrimSpace(requested)); req != "" {
		if r, known := fallbackAccessRank[req]; known && r <= curRank {
			target = req
		}
	}
	allowed := presetStrings(preset, "permission_modes")
	if len(allowed) == 0 || contains(allowed, target) {
		return target
	}
	best, bestRank := "", -1
	capRank := fallbackAccessRank[target]
	for _, mode := range allowed {
		if r, known := fallbackAccessRank[mode]; known && r <= capRank && r > bestRank {
			best, bestRank = mode, r
		}
	}
	if best != "" {
		return best
	}
	return ""
}

func recentFallbackCount(history []any, now time.Time) int {
	cutoff := now.Add(-time.Hour)
	n := 0
	for _, raw := range history {
		o, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		if ts, err := time.Parse(time.RFC3339, strOr(o.Value("at"))); err == nil && ts.After(cutoff) {
			n++
		}
	}
	return n
}

func (m *Manager) afterTurnAutoRecovery(s *Session) {
	if m.tryFallbackChainAfterTurn(s) {
		return
	}
	m.switchAccountAfterQuota(s)
}

// tryFallbackChainAfterTurn executes the user's optional Plan B fallback chain
// when enabled for this session. Returns true if it owned handling the turn
// outcome (so legacy quota-only switching should not also fire).
func (m *Manager) tryFallbackChainAfterTurn(s *Session) bool {
	if m.detaching.Load() {
		return false
	}
	var h *Hooks
	if m.TurnHooks != nil {
		h = m.TurnHooks(s)
	}
	if h == nil || h.FallbackChainPolicy == nil {
		return false
	}
	m.mu.Lock()
	if s.stopRequested || pyjson.Truthy(s.Meta.Value("closed")) {
		m.mu.Unlock()
		return false
	}
	actor := strOr(s.Meta.Value("actor"))
	mode := strOr(s.Meta.Value("fallback_chain_mode"))
	curPlatform := strings.ToLower(strings.TrimSpace(strOr(s.Meta.Value("platform"))))
	curModel := strings.TrimSpace(strOr(s.Meta.Value("model")))
	curEffort := strings.TrimSpace(strOr(s.Meta.Value("effort")))
	curAccount := strings.TrimSpace(strOr(s.Meta.Value("model_account")))
	curAccess := strings.TrimSpace(strOr(s.Meta.Value("access_mode")))
	turn := intOr(s.Meta.Value("turn"), 1)
	quotaText := quotaTextLocked(s.Meta)
	errText := ""
	if quotaText == "" {
		errText = turnErrorTextLocked(s.Meta)
	}
	m.mu.Unlock()

	if quotaText == "" && errText == "" {
		return false
	}
	policy := h.FallbackChainPolicy(actor)
	if policy == nil || !policy.Enabled || len(policy.Chain) == 0 {
		return false
	}
	enabledForSession := mode == "on" || (mode != "off" && policy.ApplyAll)
	if !enabledForSession {
		return false
	}
	trigger, reason := "", ""
	switch {
	case quotaText != "" && policy.TriggerQuota:
		trigger, reason = "quota_exhausted", quotaText
	case errText != "" && policy.TriggerError:
		trigger, reason = "session_error", errText
	default:
		return false
	}

	key := "fallback:" + s.ID
	m.mu.Lock()
	if m.draining == nil {
		m.draining = map[string]bool{}
	}
	if m.draining[key] || s.stopRequested || pyjson.Truthy(s.Meta.Value("closed")) {
		m.mu.Unlock()
		return true
	}
	m.draining[key] = true
	startGen := s.stopGen
	tried := map[string]bool{}
	for _, raw := range anyList(s.Meta.Value("fallback_chain_tried")) {
		tried[pyjson.Str(raw)] = true
	}
	history := anyList(s.Meta.Value("fallback_switches"))
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.draining, key)
		m.mu.Unlock()
	}()

	if trigger == "quota_exhausted" {
		modelaccounts.NoteQuotaError(modelaccounts.CooldownKey(curPlatform, curAccount), reason)
	}
	if recentFallbackCount(history, time.Now().UTC()) >= policy.MaxSwitchesPerHour {
		m.appendNotice(s, "warning", "Fallback chain reached its hourly switch limit; waiting for human review.")
		return true
	}

	curStep := FallbackChainStep{Platform: curPlatform, Model: curModel, Effort: curEffort, ModelAccount: curAccount}
	curKey := curStep.key()
	overrides := AgentOverrides(h, actor)
	tried[curKey] = true

	saveTried := func() {
		list := make([]any, 0, len(tried))
		for k := range tried {
			list = append(list, k)
		}
		m.mu.Lock()
		s.Meta.Set("fallback_chain_tried", list)
		m.saveLocked(s)
		m.mu.Unlock()
	}

	for _, step := range policy.Chain {
		sk := step.key()
		if sk == curKey || tried[sk] || step.Platform == "" || step.Platform == "shell" {
			continue
		}
		preset, err := m.Preset(step.Platform, overrides)
		if err != nil || !providers.Available(preset) {
			continue
		}
		if step.ModelAccount != "" && h.FallbackAccountUsable != nil {
			if ok, _ := h.FallbackAccountUsable(actor, step.Platform, step.ModelAccount); !ok {
				continue
			}
		}
		targetAccess := m.clampFallbackAccess(curAccess, step.AccessMode, preset)
		if targetAccess == "" {
			continue
		}
		if aborted := m.stopForFallback(s, startGen); aborted {
			return true
		}
		m.mu.Lock()
		if s.stopRequested || s.stopGen != startGen || pyjson.Truthy(s.Meta.Value("closed")) {
			m.mu.Unlock()
			return true
		}
		m.mu.Unlock()
		tried[sk] = true
		saveTried()
		record := pyjson.NewObject(
			"from_platform", curPlatform, "from_model", curModel, "from_effort", curEffort, "from_account", curAccount,
			"to_platform", step.Platform, "to_model", step.Model, "to_effort", step.Effort, "to_account", step.ModelAccount,
			"access_mode", targetAccess, "trigger", trigger, "reason", limit(reason, 300),
			"at", time.Now().UTC().Format(time.RFC3339), "turn", int64(turn),
		)
		m.mu.Lock()
		if s.stopRequested || s.stopGen != startGen || pyjson.Truthy(s.Meta.Value("closed")) {
			m.mu.Unlock()
			return true
		}
		s.Meta.Set("fallback_switches", append(anyList(s.Meta.Value("fallback_switches")), record))
		m.saveLocked(s)
		m.mu.Unlock()
		m.appendNotice(s, "info", "Switched via fallback chain: "+curStep.label()+" → "+step.label()+" ("+trigger+"). Continuing.")
		if step.ModelAccount != "" && step.ModelAccount != modelaccounts.AccountServer && h.OnModelAccountUse != nil {
			h.OnModelAccountUse(actor, s.ID, step.ModelAccount, step.Platform)
		}
		m.mu.Lock()
		if s.stopRequested || s.stopGen != startGen || pyjson.Truthy(s.Meta.Value("closed")) {
			m.mu.Unlock()
			return true
		}
		m.mu.Unlock()
		opts := ContinueOptions{
			Actor: actor, Fresh: true, AccountSwitch: true,
			Platform: step.Platform, Model: step.Model, Effort: step.Effort,
			ModelAccount: step.ModelAccount, AccessMode: targetAccess,
			ExpectedStopGen: &startGen,
		}
		if _, err := m.ContinueSession(h, s.ID, policy.ResumePrompt, opts); err != nil {
			m.appendNotice(s, "warning", "Fallback entry "+step.label()+" failed: "+err.Error())
			continue
		}
		return true
	}
	saveTried()
	m.appendNotice(s, "warning", "Fallback chain exhausted; no usable entry remained. Waiting for human review.")
	return true
}

func resetAutoRecoveryTried(meta *pyjson.Object) {
	meta.Delete("account_switch_tried")
	meta.Delete("fallback_chain_tried")
}

// lockAndCheckContinueStopGuard acquires m.mu and validates ExpectedStopGen
// atomically inside ContinueSession so a concurrent manual RequestStop is never
// cleared or bypassed (F-0461). On error it releases m.mu before returning.
func (m *Manager) lockAndCheckContinueStopGuard(s *Session, o ContinueOptions) error {
	m.mu.Lock()
	if err := checkContinueStopGuardLocked(s, o); err != nil {
		m.mu.Unlock()
		return err
	}
	return nil
}

func (m *Manager) clearClosedForManualContinueLocked(s *Session, o ContinueOptions) {
	if o.ExpectedStopGen != nil || (!s.Meta.Has("closed") && !s.Meta.Has("user_ended")) {
		return
	}
	s.Meta.Delete("closed")
	s.Meta.Delete("user_ended")
	s.Meta.Delete("closed_at")
	m.saveLocked(s)
}

func checkContinueStopGuardLocked(s *Session, o ContinueOptions) error {
	if o.ExpectedStopGen == nil {
		return nil
	}
	if s.stopRequested || s.stopGen != *o.ExpectedStopGen || isManuallyStoppedMeta(s.Meta) {
		return serr("session was stopped before automatic continuation", 409, "SESSION_STOPPED")
	}
	return nil
}

// recordContinueInput writes transcript, title, and media side effects only
// after ContinueSession has atomically passed its stop guard and committed.
func (m *Manager) recordContinueInput(s *Session, text string, entries []*pyjson.Object) {
	if text == "" && len(entries) == 0 {
		return
	}
	shown := text
	if shown == "" {
		shown = "Use the attached context."
	} else {
		m.autoTitle(s, text)
	}
	m.appendEvent(s, "stdout", "› "+shown, "input")
	m.recordMedia(s, entries)
}

// stopForFallback stops an active session strictly for fallback handoff without
// incrementing s.stopGen, so any concurrent manual RequestStop wins (F-0459).
func (m *Manager) stopForFallback(s *Session, startGen uint64) bool {
	if !m.IsActive(s) {
		return false
	}
	m.mu.Lock()
	if s.stopGen != startGen || s.stopRequested || pyjson.Truthy(s.Meta.Value("closed")) {
		m.mu.Unlock()
		return true
	}
	p := s.proc
	if p == nil || !p.running() {
		m.mu.Unlock()
		return false
	}
	stream := isStream(s)
	s.stopRequested = true
	if !stream {
		s.Meta.Set("status", "stopping")
		m.saveLocked(s)
	}
	m.mu.Unlock()
	if stream {
		m.stopStream(s)
	} else {
		go m.terminate(p)
	}
	deadline := time.Now().Add(maxSwitchStop)
	for m.IsActive(s) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if m.IsActive(s) {
		return true
	}
	m.mu.Lock()
	if s.stopGen != startGen || pyjson.Truthy(s.Meta.Value("closed")) {
		m.mu.Unlock()
		return true
	}
	s.stopRequested = false
	m.mu.Unlock()
	return false
}
