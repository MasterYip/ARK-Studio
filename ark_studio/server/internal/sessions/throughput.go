// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Real-time token throughput (tok/s) engine for Agent Sessions (T-0720).
//
// Event-driven monotonic-clock state machine per active session (zero
// background goroutines, zero extra per-line disk writes):
//
//   idle -> awaiting_first_token -> generating <-> tool_executing -> settled
//
// Accuracy invariants (D-0558):
//   - Strictly output-only numerator (never input or cache tokens).
//   - Never double-counts thinking/reasoning tokens already inside output_tokens.
//   - Excludes tool execution, approval waits, retries, and background waits.
//   - Tier 1 live streaming: 3s sliding window + EWMA (tau=2.5s) + CJK/ASCII
//     mixed estimator + per-(harness,model) online calib_factor, upgrading to
//     reported on step/turn exact usage.
//   - Tier 2 settled metrics persist in meta.json via existing saveLocked.

import (
	"math"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

const (
	tpWindow         = 3 * time.Second
	tpMinWindowSpan  = 350 * time.Millisecond
	tpEWMATauSec     = 2.5
	tpSpikeMinGen    = 300 * time.Millisecond
	tpSpikeMinTokens = 8.0
	tpStallThreshold = 5 * time.Second
	tpCalibMinRaw    = 20.0
	tpCalibMin       = 0.5
	tpCalibMax       = 2.0
)

type tpSample struct {
	at       time.Time
	tokens   float64
	reported bool
}

type throughputTracker struct {
	mu    sync.Mutex
	nowFn func() time.Time // nil => time.Now

	harness string
	model   string
	phase   string // idle|awaiting_first_token|generating|tool_executing|settled

	// Native timestamp alignment (Gemini ISO ms, OpenCode Unix ms).
	nativeOrigin time.Time
	monoOrigin   time.Time
	lastEffNow   time.Time

	// Current turn state.
	turnStart       time.Time
	stepStart       time.Time
	genSegStart     time.Time
	toolSegStart    time.Time
	postToolAt      time.Time
	lastEventAt     time.Time
	lastWallEventAt time.Time
	turnActiveGenNs int64
	turnToolWaitNs  int64
	stepToolNs      int64
	ttftNs          int64
	hasTTFT         bool
	ttftExact       bool
	sawStreamDelta  bool
	activeTools     map[string]bool
	turnPartial     bool

	// Live rate window + EWMA.
	samples          []tpSample
	ewmaTPS          float64
	ewmaAt           time.Time
	hasEWMA          bool
	liveSource       string // "reported" | "estimated"
	frozenLiveTPS    float64
	frozenLiveSource string
	hasFrozenLive    bool

	// Current turn token accumulators.
	turnReportedOut int64
	turnRawEstOut   float64
	stepRawEstOut   float64
	turnEstOut      float64

	// Harness-specific dedup / diff state.
	calibByKey        map[string]float64
	calibFactor       float64
	claudeMsgOut      map[string]int64
	claudePartialOut  int64
	claudeSawPartial  bool
	claudeThinkingEst int64
	agyConvCumOut     map[string]int64
	turnSettled       bool

	// Settled / cumulative session metrics.
	hasAnyActivity       bool
	hasLastTurn          bool
	lastTurnTPS          float64
	lastTurnSource       string
	lastTTFTMs           int64
	lastTTFTExact        bool
	hasLastTTFT          bool
	lastTurnActiveGenNs  int64
	lastTurnToolWaitNs   int64
	lastTurnOutputTokens int64
	sessionReportedOut   int64
	sessionReportedGenNs int64
	sessionTotalOut      int64
	sessionTotalGenNs    int64
	updatedMs            int64
}

// throughputRegistry attaches trackers to *Session without touching sessions.go.
var throughputRegistry sync.Map // *Session -> *throughputTracker

func newThroughputTracker(harness, model string, persisted *pyjson.Object) *throughputTracker {
	t := &throughputTracker{
		harness:       harness,
		model:         model,
		phase:         "idle",
		calibFactor:   1.0,
		calibByKey:    map[string]float64{},
		activeTools:   map[string]bool{},
		claudeMsgOut:  map[string]int64{},
		agyConvCumOut: map[string]int64{},
	}
	if persisted != nil {
		t.hydrateFromSummary(persisted)
	}
	return t
}

func (t *throughputTracker) hydrateFromSummary(sum *pyjson.Object) {
	if sum == nil || sum.Len() == 0 {
		return
	}
	if h := strOr(sum.Value("harness")); h != "" && t.harness == "" {
		t.harness = h
	}
	if cf, ok := pyFloatValue(sum.Value("calib_factor")); ok && cf >= tpCalibMin && cf <= tpCalibMax {
		t.calibFactor = cf
		t.calibByKey[t.calibKey()] = cf
	}
	if v, ok := pyFloatValue(sum.Value("last_turn_tps")); ok && v > 0 {
		t.lastTurnTPS = v
		t.lastTurnSource = strOr(sum.Value("last_turn_source"))
		if t.lastTurnSource == "" {
			t.lastTurnSource = "reported"
		}
		t.hasLastTurn = true
		t.hasAnyActivity = true
		t.phase = "settled"
	}
	if n, ok := pyIntValue(sum.Value("ttft_ms")); ok && n > 0 {
		t.lastTTFTMs, t.lastTTFTExact, t.hasLastTTFT = n, pyjson.Truthy(sum.Value("ttft_exact")), true
	}
	if n, ok := pyIntValue(sum.Value("active_gen_ms")); ok && n >= 0 {
		t.lastTurnActiveGenNs = n * int64(time.Millisecond)
	}
	if n, ok := pyIntValue(sum.Value("tool_wait_ms")); ok && n >= 0 {
		t.lastTurnToolWaitNs = n * int64(time.Millisecond)
	}
	if n, ok := pyIntValue(sum.Value("turn_output_tokens")); ok && n >= 0 {
		t.lastTurnOutputTokens = n
	}
	if n, ok := pyIntValue(sum.Value("session_output_tokens")); ok && n > 0 {
		t.sessionTotalOut, t.hasAnyActivity = n, true
	}
	if n, ok := pyIntValue(sum.Value("session_active_gen_ms")); ok && n > 0 {
		t.sessionTotalGenNs = n * int64(time.Millisecond)
	}
	if strOr(sum.Value("session_source")) != "estimated" && t.sessionTotalOut > 0 && t.sessionTotalGenNs > 0 {
		t.sessionReportedOut, t.sessionReportedGenNs = t.sessionTotalOut, t.sessionTotalGenNs
	}
	if n, ok := pyIntValue(sum.Value("updated_ms")); ok && n > 0 {
		t.updatedMs = n
	}
}

func (t *throughputTracker) now() time.Time {
	if t.nowFn != nil {
		return t.nowFn()
	}
	return time.Now()
}

func (t *throughputTracker) calibKey() string { return t.harness + ":" + t.model }

func (t *throughputTracker) setHarnessModel(harness, model string) {
	changed := false
	if harness != "" && harness != t.harness {
		t.harness = harness
		t.agyConvCumOut = map[string]int64{} // reset cumulative baseline on provider switch
		changed = true
	}
	if model != "" && model != t.model {
		t.model = model
		changed = true
	}
	if changed {
		if cf, ok := t.calibByKey[t.calibKey()]; ok {
			t.calibFactor = cf
		} else {
			t.calibFactor = 1.0
		}
	}
}

func (t *throughputTracker) resolveTime(wallNow, nativeTs time.Time) time.Time {
	eff := wallNow
	if !nativeTs.IsZero() {
		if t.nativeOrigin.IsZero() {
			t.nativeOrigin, t.monoOrigin = nativeTs, wallNow
		} else if d := nativeTs.Sub(t.nativeOrigin); d >= 0 && d < 6*time.Hour {
			eff = t.monoOrigin.Add(d)
		}
	}
	if !t.lastEffNow.IsZero() && eff.Before(t.lastEffNow) {
		eff = t.lastEffNow
	}
	t.lastEffNow = eff
	return eff
}

func (t *throughputTracker) startTurn(wallNow, nativeTs time.Time, harness, model string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.setHarnessModel(harness, model)
	t.nativeOrigin, t.monoOrigin, t.lastEffNow = time.Time{}, time.Time{}, time.Time{}
	eff := t.resolveTime(wallNow, nativeTs)
	t.beginTurnLocked(eff, wallNow)
}

func (t *throughputTracker) beginTurnLocked(eff, wallNow time.Time) {
	t.phase = "awaiting_first_token"
	t.turnStart, t.stepStart = eff, eff
	t.genSegStart, t.toolSegStart, t.postToolAt, t.lastEventAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	t.lastWallEventAt = wallNow
	t.turnActiveGenNs, t.turnToolWaitNs, t.stepToolNs, t.ttftNs = 0, 0, 0, 0
	t.hasTTFT, t.ttftExact, t.sawStreamDelta, t.turnPartial, t.turnSettled = false, false, false, false, false
	t.activeTools = map[string]bool{}
	t.samples = t.samples[:0]
	t.ewmaTPS, t.ewmaAt, t.hasEWMA, t.liveSource = 0, time.Time{}, false, ""
	t.frozenLiveTPS, t.frozenLiveSource, t.hasFrozenLive = 0, "", false
	t.turnReportedOut, t.turnRawEstOut, t.stepRawEstOut, t.turnEstOut = 0, 0, 0, 0
	t.claudeMsgOut = map[string]int64{}
	t.claudePartialOut, t.claudeSawPartial, t.claudeThinkingEst = 0, false, 0
	t.updatedMs = wallNow.UnixMilli()
}

func (t *throughputTracker) ensureTurnLocked(eff, wallNow time.Time) {
	if t.phase == "idle" || t.phase == "settled" {
		t.beginTurnLocked(eff, wallNow)
	}
}

func (t *throughputTracker) closeGenLocked(eff time.Time) {
	if !t.genSegStart.IsZero() {
		if d := eff.Sub(t.genSegStart); d > 0 {
			t.turnActiveGenNs += d.Nanoseconds()
		}
		t.genSegStart = time.Time{}
	}
}

func (t *throughputTracker) closeToolLocked(eff time.Time) {
	if !t.toolSegStart.IsZero() {
		if d := eff.Sub(t.toolSegStart); d > 0 {
			ns := d.Nanoseconds()
			t.turnToolWaitNs += ns
			t.stepToolNs += ns
		}
		t.toolSegStart = time.Time{}
	}
}

func (t *throughputTracker) enterToolLocked(eff, wallNow time.Time, toolID string) {
	t.ensureTurnLocked(eff, wallNow)
	// Inter-tool LLM call generation (e.g. Gemini emitting tool_use right after tool_result).
	if t.sawStreamDelta && t.phase == "awaiting_first_token" && !t.postToolAt.IsZero() {
		if d := eff.Sub(t.postToolAt); d > 0 {
			t.turnActiveGenNs += d.Nanoseconds()
		}
		t.postToolAt = time.Time{}
	}
	t.closeGenLocked(eff)
	if t.hasEWMA && t.ewmaTPS > 0 {
		t.frozenLiveTPS, t.frozenLiveSource, t.hasFrozenLive = t.ewmaTPS, t.liveSource, true
	}
	if toolID != "" {
		t.activeTools[toolID] = true
	}
	if t.phase != "tool_executing" {
		t.phase = "tool_executing"
		t.toolSegStart = eff
	}
	t.lastWallEventAt, t.updatedMs = wallNow, wallNow.UnixMilli()
}

func (t *throughputTracker) leaveToolLocked(eff, wallNow time.Time, toolID string) {
	if toolID != "" {
		delete(t.activeTools, toolID)
		if len(t.activeTools) > 0 {
			t.lastWallEventAt, t.updatedMs = wallNow, wallNow.UnixMilli()
			return
		}
	} else {
		clear(t.activeTools)
	}
	if t.phase == "tool_executing" {
		t.closeToolLocked(eff)
		t.phase = "awaiting_first_token"
		t.postToolAt = eff
	}
	t.lastWallEventAt, t.updatedMs = wallNow, wallNow.UnixMilli()
}

func (t *throughputTracker) updateEWMALocked(eff time.Time, instTPS float64) {
	if instTPS <= 0 || math.IsNaN(instTPS) || math.IsInf(instTPS, 0) {
		return
	}
	if !t.hasEWMA || t.ewmaAt.IsZero() {
		t.ewmaTPS, t.ewmaAt, t.hasEWMA = instTPS, eff, true
		return
	}
	dt := clampFloat(eff.Sub(t.ewmaAt).Seconds(), 0.05, 5.0)
	alpha := 1.0 - math.Exp(-dt/tpEWMATauSec)
	t.ewmaTPS = alpha*instTPS + (1.0-alpha)*t.ewmaTPS
	t.ewmaAt = eff
}

func (t *throughputTracker) pruneSamplesLocked(now time.Time) {
	cutoff := now.Add(-tpWindow)
	i := 0
	for i < len(t.samples) && t.samples[i].at.Before(cutoff) {
		i++
	}
	if i > 0 {
		t.samples = append(t.samples[:0], t.samples[i:]...)
	}
}

func (t *throughputTracker) pushEstimatedLocked(eff, wallNow time.Time, raw, est float64, exactTTFT, isStream bool) {
	if est <= 0 {
		return
	}
	t.ensureTurnLocked(eff, wallNow)
	if t.phase == "tool_executing" {
		t.closeToolLocked(eff)
		clear(t.activeTools)
	}
	if t.phase != "generating" {
		if !t.hasTTFT && !t.turnStart.IsZero() {
			if d := eff.Sub(t.turnStart); d >= 0 {
				t.ttftNs, t.hasTTFT, t.ttftExact = d.Nanoseconds(), true, exactTTFT
			}
		}
		t.phase, t.genSegStart, t.postToolAt = "generating", eff, time.Time{}
	}
	if isStream && exactTTFT {
		t.sawStreamDelta = true
	}
	t.turnRawEstOut += raw
	t.stepRawEstOut += raw
	t.turnEstOut += est
	t.hasAnyActivity = true
	t.lastEventAt, t.lastWallEventAt, t.updatedMs = eff, wallNow, wallNow.UnixMilli()

	t.samples = append(t.samples, tpSample{at: eff, tokens: est, reported: false})
	t.pruneSamplesLocked(eff)
	var sum float64
	for _, s := range t.samples {
		sum += s.tokens
	}
	span := math.Max(eff.Sub(t.samples[0].at).Seconds(), tpMinWindowSpan.Seconds())
	t.updateEWMALocked(eff, sum/span)
	t.liveSource = "estimated"
	t.frozenLiveTPS, t.frozenLiveSource, t.hasFrozenLive = t.ewmaTPS, "estimated", true
}

func (t *throughputTracker) onStreamDeltaLocked(eff, wallNow time.Time, text string, exactTTFT bool) {
	if text == "" {
		return
	}
	raw := estimateTokensRaw(text)
	t.pushEstimatedLocked(eff, wallNow, raw, raw*t.calibFactor, exactTTFT, true)
}

func (t *throughputTracker) onEstimatedCountLocked(eff, wallNow time.Time, estTokens float64, exactTTFT bool) {
	t.pushEstimatedLocked(eff, wallNow, estTokens, estTokens, exactTTFT, false)
}

func (t *throughputTracker) calibrateLocked(reported int64, rawEst float64) {
	if reported <= 0 || rawEst < tpCalibMinRaw {
		return
	}
	ratio := clampFloat(float64(reported)/rawEst, tpCalibMin, tpCalibMax)
	t.calibFactor = clampFloat(0.7*t.calibFactor+0.3*ratio, tpCalibMin, tpCalibMax)
	t.calibByKey[t.calibKey()] = t.calibFactor
}

// onReportedStepLocked records exact reported output tokens from a step or message_delta.
func (t *throughputTracker) onReportedStepLocked(eff, wallNow time.Time, deltaOut int64, hintDur time.Duration, stepComplete bool) {
	if deltaOut <= 0 {
		return
	}
	t.ensureTurnLocked(eff, wallNow)
	t.hasAnyActivity = true
	t.turnReportedOut += deltaOut
	if t.stepRawEstOut >= tpCalibMinRaw {
		t.calibrateLocked(deltaOut, t.stepRawEstOut)
		t.stepRawEstOut = 0
	}

	var stepDur time.Duration
	durIsFullTurn := false
	if hintDur > 0 && t.stepToolNs == 0 {
		stepDur = hintDur
		if !t.sawStreamDelta {
			t.turnActiveGenNs += hintDur.Nanoseconds()
		}
	} else if !t.sawStreamDelta {
		if t.phase == "tool_executing" {
			t.closeToolLocked(eff)
			clear(t.activeTools)
		}
		t.closeGenLocked(eff)
		if !t.stepStart.IsZero() {
			if raw := eff.Sub(t.stepStart) - time.Duration(t.stepToolNs); raw > 0 {
				stepDur = raw
				t.turnActiveGenNs += raw.Nanoseconds()
			}
		}
	} else if curGen := t.currentActiveGenNsLocked(eff); curGen > 0 {
		stepDur, durIsFullTurn = time.Duration(curGen), true
	}

	t.samples = append(t.samples, tpSample{at: eff, tokens: float64(deltaOut), reported: true})
	t.pruneSamplesLocked(eff)
	var repSum float64
	var firstRep time.Time
	repCount := 0
	for _, s := range t.samples {
		if s.reported {
			if repCount == 0 {
				firstRep = s.at
			}
			repSum += s.tokens
			repCount++
		}
	}
	var instTPS float64
	if repCount >= 2 && eff.Sub(firstRep) >= tpMinWindowSpan {
		instTPS = repSum / eff.Sub(firstRep).Seconds()
	} else if stepDur > 0 {
		durSec := math.Max(stepDur.Seconds(), tpMinWindowSpan.Seconds())
		if durIsFullTurn && t.turnReportedOut > deltaOut {
			instTPS = float64(t.turnReportedOut) / durSec
		} else {
			instTPS = float64(deltaOut) / durSec
		}
	} else {
		instTPS = float64(deltaOut) / tpMinWindowSpan.Seconds()
	}

	t.updateEWMALocked(eff, instTPS)
	t.liveSource = "reported"
	t.frozenLiveTPS, t.frozenLiveSource, t.hasFrozenLive = t.ewmaTPS, "reported", true
	if t.phase == "awaiting_first_token" {
		t.phase = "generating"
	}
	t.lastEventAt, t.lastWallEventAt, t.updatedMs = eff, wallNow, wallNow.UnixMilli()

	if stepComplete {
		t.stepStart, t.stepToolNs, t.stepRawEstOut = eff, 0, 0
		if !t.sawStreamDelta && t.phase != "tool_executing" {
			t.phase = "generating"
		}
	}
}

func (t *throughputTracker) currentActiveGenNsLocked(now time.Time) int64 {
	ns := t.turnActiveGenNs
	if t.phase == "generating" && !t.genSegStart.IsZero() {
		if d := now.Sub(t.genSegStart); d > 0 {
			ns += d.Nanoseconds()
		}
	}
	return ns
}

func (t *throughputTracker) currentToolWaitNsLocked(now time.Time) int64 {
	ns := t.turnToolWaitNs
	if t.phase == "tool_executing" && !t.toolSegStart.IsZero() {
		if d := now.Sub(t.toolSegStart); d > 0 {
			ns += d.Nanoseconds()
		}
	}
	return ns
}

func (t *throughputTracker) settleTurnLocked(eff, wallNow time.Time, reportedOut int64, hasReported, partial bool) *pyjson.Object {
	if t.turnSettled && !hasReported && reportedOut == 0 {
		return nil
	}
	t.closeGenLocked(eff)
	t.closeToolLocked(eff)
	clear(t.activeTools)
	t.turnPartial = partial

	if t.turnActiveGenNs == 0 && !t.turnStart.IsZero() && (reportedOut > 0 || t.turnReportedOut > 0 || t.turnEstOut > 0) {
		if raw := eff.Sub(t.turnStart) - time.Duration(t.turnToolWaitNs); raw > 0 {
			t.turnActiveGenNs = raw.Nanoseconds()
		}
	}

	var finalOut int64
	var source string
	if hasReported && reportedOut > 0 {
		finalOut, source, t.turnReportedOut = reportedOut, "reported", reportedOut
		if t.turnRawEstOut >= tpCalibMinRaw {
			t.calibrateLocked(reportedOut, t.turnRawEstOut)
		}
	} else if t.turnReportedOut > 0 {
		finalOut, source = t.turnReportedOut, "reported"
		if t.turnRawEstOut >= tpCalibMinRaw {
			t.calibrateLocked(t.turnReportedOut, t.turnRawEstOut)
		}
	} else if t.turnEstOut > 0 {
		finalOut = maxInt64(1, int64(math.Round(t.turnEstOut)))
		source = "estimated"
	}

	t.samples = t.samples[:0]
	t.hasEWMA, t.hasFrozenLive, t.turnSettled = false, false, true
	t.updatedMs = wallNow.UnixMilli()

	if finalOut <= 0 || t.turnActiveGenNs <= 0 {
		if t.hasLastTurn || t.sessionTotalOut > 0 {
			t.phase = "settled"
		} else {
			t.phase = "idle"
		}
		return nil
	}

	t.hasAnyActivity, t.phase = true, "settled"
	t.lastTurnActiveGenNs = t.turnActiveGenNs
	t.lastTurnToolWaitNs = t.turnToolWaitNs
	t.lastTurnOutputTokens = finalOut
	if t.hasTTFT {
		t.lastTTFTMs, t.lastTTFTExact, t.hasLastTTFT = t.ttftNs/int64(time.Millisecond), t.ttftExact, true
	}

	if t.turnActiveGenNs >= tpSpikeMinGen.Nanoseconds() || float64(finalOut) >= tpSpikeMinTokens {
		genSec := float64(t.turnActiveGenNs) / 1e9
		if tps := float64(finalOut) / genSec; tps > 0 && !math.IsNaN(tps) && !math.IsInf(tps, 0) {
			t.lastTurnTPS, t.lastTurnSource, t.hasLastTurn = round1(tps), source, true
		}
	}
	if source == "reported" {
		t.sessionReportedOut += finalOut
		t.sessionReportedGenNs += t.turnActiveGenNs
	}
	t.sessionTotalOut += finalOut
	t.sessionTotalGenNs += t.turnActiveGenNs
	return t.summaryLocked()
}

func (t *throughputTracker) sessionAvgLocked() (float64, string, bool) {
	if t.sessionReportedOut > 0 && t.sessionReportedGenNs > 0 {
		if tps := float64(t.sessionReportedOut) / (float64(t.sessionReportedGenNs) / 1e9); tps > 0 && !math.IsNaN(tps) && !math.IsInf(tps, 0) {
			return round1(tps), "reported", true
		}
	}
	if t.sessionTotalOut > 0 && t.sessionTotalGenNs > 0 {
		if tps := float64(t.sessionTotalOut) / (float64(t.sessionTotalGenNs) / 1e9); tps > 0 && !math.IsNaN(tps) && !math.IsInf(tps, 0) {
			return round1(tps), "estimated", true
		}
	}
	return 0, "", false
}

func (t *throughputTracker) summaryLocked() *pyjson.Object {
	if !t.hasAnyActivity {
		return nil
	}
	out := pyjson.NewObject(
		"active_gen_ms", t.lastTurnActiveGenNs/int64(time.Millisecond),
		"tool_wait_ms", t.lastTurnToolWaitNs/int64(time.Millisecond),
		"turn_output_tokens", t.lastTurnOutputTokens,
		"session_output_tokens", t.sessionTotalOut,
		"session_active_gen_ms", t.sessionTotalGenNs/int64(time.Millisecond),
		"calib_factor", round2(t.calibFactor),
		"harness", t.harness,
		"updated_ms", t.updatedMs,
	)
	if t.hasLastTurn {
		out.Set("last_turn_tps", t.lastTurnTPS).Set("last_turn_source", t.lastTurnSource)
	}
	if avg, src, ok := t.sessionAvgLocked(); ok {
		out.Set("session_avg_tps", avg).Set("session_source", src)
	}
	if t.hasLastTTFT && t.lastTTFTMs > 0 {
		out.Set("ttft_ms", t.lastTTFTMs).Set("ttft_exact", t.lastTTFTExact)
	}
	if t.turnPartial {
		out.Set("partial", true)
	}
	return out
}

func (t *throughputTracker) snapshot(wallNow time.Time) *pyjson.Object {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hasAnyActivity && t.phase == "idle" {
		return nil
	}
	eff := wallNow
	if !t.lastEffNow.IsZero() && eff.Before(t.lastEffNow) {
		eff = t.lastEffNow
	}
	var liveTPS any
	liveSrc := ""
	var stalledMs int64
	activeGenNs, toolWaitNs, turnOut := t.lastTurnActiveGenNs, t.lastTurnToolWaitNs, t.lastTurnOutputTokens
	sessionOut := t.sessionTotalOut
	ttftMs, ttftExact, hasTTFT := t.lastTTFTMs, t.lastTTFTExact, t.hasLastTTFT

	switch t.phase {
	case "generating", "tool_executing", "awaiting_first_token":
		activeGenNs = t.currentActiveGenNsLocked(eff)
		toolWaitNs = t.currentToolWaitNsLocked(eff)
		if t.turnReportedOut > 0 {
			turnOut = t.turnReportedOut
		} else {
			turnOut = int64(math.Round(t.turnEstOut))
		}
		sessionOut = t.sessionTotalOut + turnOut
		if t.hasTTFT {
			ttftMs, ttftExact, hasTTFT = t.ttftNs/int64(time.Millisecond), t.ttftExact, true
		}
		meets := activeGenNs >= tpSpikeMinGen.Nanoseconds() || float64(turnOut) >= tpSpikeMinTokens
		if t.phase == "generating" && t.hasEWMA && t.ewmaTPS > 0 && meets {
			liveTPS, liveSrc = round1(t.ewmaTPS), t.liveSource
			if !t.lastWallEventAt.IsZero() {
				if gap := wallNow.Sub(t.lastWallEventAt); gap > tpStallThreshold {
					stalledMs = gap.Milliseconds()
				}
			}
		} else if t.phase == "tool_executing" && t.hasFrozenLive && t.frozenLiveTPS > 0 && meets {
			liveTPS, liveSrc = round1(t.frozenLiveTPS), t.frozenLiveSource
		}
	}

	out := pyjson.NewObject(
		"phase", t.phase, "live_tps", liveTPS, "live_source", liveSrc,
		"live_window_ms", int64(tpWindow/time.Millisecond),
		"active_gen_ms", activeGenNs/int64(time.Millisecond),
		"tool_wait_ms", toolWaitNs/int64(time.Millisecond),
		"turn_output_tokens", turnOut, "session_output_tokens", sessionOut,
		"calib_factor", round2(t.calibFactor), "stalled_ms", stalledMs,
		"harness", t.harness, "updated_ms", maxInt64(t.updatedMs, wallNow.UnixMilli()),
	)
	if t.hasLastTurn {
		out.Set("last_turn_tps", t.lastTurnTPS).Set("last_turn_source", t.lastTurnSource)
	} else {
		out.Set("last_turn_tps", nil).Set("last_turn_source", "")
	}
	if avg, src, ok := t.sessionAvgLocked(); ok {
		out.Set("session_avg_tps", avg).Set("session_source", src)
	} else {
		out.Set("session_avg_tps", nil).Set("session_source", "")
	}
	if hasTTFT && ttftMs > 0 {
		out.Set("ttft_ms", ttftMs).Set("ttft_exact", ttftExact)
	} else {
		out.Set("ttft_ms", nil).Set("ttft_exact", false)
	}
	if t.turnPartial {
		out.Set("partial", true)
	}
	return out
}

// ------------------------------------------------------------ Manager hooks

func (m *Manager) getThroughputTracker(s *Session, create bool) *throughputTracker {
	if s == nil {
		return nil
	}
	if v, ok := throughputRegistry.Load(s); ok {
		return v.(*throughputTracker)
	}
	if !create {
		return nil
	}
	m.mu.Lock()
	platform := normalizeThroughputHarness(strOr(s.Meta.Value("platform")))
	model := strOr(s.Meta.Value("model"))
	persisted, _ := s.Meta.Value("throughput_summary").(*pyjson.Object)
	if persisted != nil {
		persisted = persisted.Copy()
	}
	m.mu.Unlock()
	tr := newThroughputTracker(platform, model, persisted)
	actual, _ := throughputRegistry.LoadOrStore(s, tr)
	return actual.(*throughputTracker)
}

func (m *Manager) throughputTurnStart(s *Session) {
	if s == nil {
		return
	}
	m.mu.Lock()
	platform := normalizeThroughputHarness(strOr(s.Meta.Value("platform")))
	model := strOr(s.Meta.Value("model"))
	m.mu.Unlock()
	tr := m.getThroughputTracker(s, true)
	tr.startTurn(tr.now(), time.Time{}, platform, model)
}

// throughputSnapshotLocked builds the public `throughput` payload while caller holds m.mu.
// Lock hierarchy: m.mu -> tr.mu (tr.mu never acquires m.mu).
func (m *Manager) throughputSnapshotLocked(s *Session, meta *pyjson.Object) *pyjson.Object {
	if s == nil {
		return nil
	}
	if v, ok := throughputRegistry.Load(s); ok {
		tr := v.(*throughputTracker)
		return tr.snapshot(tr.now())
	}
	if meta == nil {
		return nil
	}
	sum, ok := meta.Value("throughput_summary").(*pyjson.Object)
	if !ok || sum == nil || sum.Len() == 0 {
		return nil
	}
	return throughputSnapshotFromSummary(sum)
}

func throughputSnapshotFromSummary(sum *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject(
		"phase", "settled", "live_tps", nil, "live_source", "",
		"live_window_ms", int64(tpWindow/time.Millisecond),
		"last_turn_tps", sum.Value("last_turn_tps"), "last_turn_source", strOr(sum.Value("last_turn_source")),
		"session_avg_tps", sum.Value("session_avg_tps"), "session_source", strOr(sum.Value("session_source")),
		"ttft_ms", sum.Value("ttft_ms"), "ttft_exact", pyjson.Truthy(sum.Value("ttft_exact")),
		"active_gen_ms", intOr(sum.Value("active_gen_ms"), 0), "tool_wait_ms", intOr(sum.Value("tool_wait_ms"), 0),
		"turn_output_tokens", intOr(sum.Value("turn_output_tokens"), 0),
		"session_output_tokens", intOr(sum.Value("session_output_tokens"), 0),
		"calib_factor", or(sum.Value("calib_factor"), 1.0), "stalled_ms", int64(0),
		"harness", strOr(sum.Value("harness")), "updated_ms", intOr(sum.Value("updated_ms"), 0),
	)
	if pyjson.Truthy(sum.Value("partial")) {
		out.Set("partial", true)
	}
	return out
}

func (m *Manager) finishThroughput(s *Session, partial bool) *pyjson.Object {
	tr := m.getThroughputTracker(s, false)
	if tr == nil {
		return nil
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.phase == "idle" || tr.phase == "settled" {
		return nil
	}
	wallNow := tr.now()
	eff := tr.resolveTime(wallNow, time.Time{})
	return tr.settleTurnLocked(eff, wallNow, 0, false, partial)
}

func (m *Manager) persistThroughputSummary(s *Session, summary *pyjson.Object) {
	if s == nil || summary == nil {
		return
	}
	m.mu.Lock()
	s.Meta.Set("throughput_summary", summary)
	m.mu.Unlock()
}
