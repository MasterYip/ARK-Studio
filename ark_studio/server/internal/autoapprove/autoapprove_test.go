// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoapprove

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestActorsAndConfigNormalization(t *testing.T) {
	t.Parallel()
	if got := ActorForUser(""); got != ActorName {
		t.Fatalf("ActorForUser(empty) = %q, want %q", got, ActorName)
	}
	if got := ActorForUser("  alice  "); got != "assistant:alice" {
		t.Fatalf("ActorForUser(alice) = %q, want assistant:alice", got)
	}
	for _, actor := range []string{ActorName, "assistant:bob", "  ASSISTANT:Caro "} {
		if !IsAssistantActor(actor) {
			t.Errorf("IsAssistantActor(%q) = false, want true", actor)
		}
	}
	for _, actor := range []string{"", "human:alice", "agent:claude"} {
		if IsAssistantActor(actor) {
			t.Errorf("IsAssistantActor(%q) = true, want false", actor)
		}
	}

	def := DefaultConfig()
	if def.Mode != ModeOff || def.Threshold != DefaultThreshold || !def.AllowedKinds.PlanApproval || !def.AllowedKinds.DecisionRecommended || def.AllowedKinds.DeliveryAcceptance {
		t.Fatalf("unexpected DefaultConfig: %+v", def)
	}
	if !DefaultProjectPolicy().Enabled {
		t.Fatal("DefaultProjectPolicy().Enabled = false, want true")
	}

	low := NormalizeConfig(Config{
		Mode:               "UNKNOWN",
		Threshold:          -5,
		CooldownSec:        -10,
		MaxConsecutiveAuto: 0,
		ConsecutiveAuto:    -3,
		ScopeMode:          "invalid",
	})
	if low.Mode != ModeOff || low.Threshold != 0 || low.CooldownSec != 0 || low.MaxConsecutiveAuto != DefaultMaxConsecutiveAuto || low.ConsecutiveAuto != 0 || low.ScopeMode != ScopeAssignedOrOwned {
		t.Fatalf("NormalizeConfig(low) = %+v", low)
	}

	high := NormalizeConfig(Config{
		Mode:               " AUTO ",
		Threshold:          150,
		CooldownSec:        9999,
		MaxConsecutiveAuto: 500,
		ConsecutiveAuto:    4,
		ScopeMode:          " ASSIGNED_ONLY ",
	})
	if high.Mode != ModeAuto || high.Threshold != 100 || high.CooldownSec != 3600 || high.MaxConsecutiveAuto != 100 || high.ConsecutiveAuto != 4 || high.ScopeMode != ScopeAssignedOnly {
		t.Fatalf("NormalizeConfig(high) = %+v", high)
	}

	if got := NormalizeConfig(Config{Mode: "SHADOW"}).Mode; got != ModeShadow {
		t.Fatalf("NormalizeConfig(SHADOW).Mode = %q, want shadow", got)
	}
}

func TestEffectiveReviewKindAndKindAllowed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cand Candidate
		want string
	}{
		{Candidate{TargetKind: "decision"}, "decision"},
		{Candidate{UnitType: "DECISION", ReviewKind: "approval"}, "decision"},
		{Candidate{TargetKind: "unit", ReviewKind: "plan_approval"}, "approval"},
		{Candidate{TargetKind: "unit", ReviewKind: "APPROVE"}, "approval"},
		{Candidate{TargetKind: "unit", ReviewKind: "acceptance"}, "acceptance"},
		{Candidate{TargetKind: "unit"}, "acceptance"},
	}
	for _, tc := range cases {
		if got := EffectiveReviewKind(tc.cand); got != tc.want {
			t.Errorf("EffectiveReviewKind(%+v) = %q, want %q", tc.cand, got, tc.want)
		}
	}

	cfg := DefaultConfig()
	if !KindAllowed(cfg, Candidate{ReviewKind: "approval"}) {
		t.Fatal("default config should allow plan approval")
	}
	if !KindAllowed(cfg, Candidate{TargetKind: "decision"}) {
		t.Fatal("default config should allow decision")
	}
	if KindAllowed(cfg, Candidate{ReviewKind: "acceptance"}) {
		t.Fatal("default config should disallow delivery acceptance")
	}
	cfg.AllowedKinds.DeliveryAcceptance = true
	if !KindAllowed(cfg, Candidate{ReviewKind: "acceptance"}) {
		t.Fatal("enabled delivery acceptance should be allowed")
	}
}

func TestDecisionOptionsAndRedlines(t *testing.T) {
	t.Parallel()
	if len(RedlineCatalog()) != 7 {
		t.Fatalf("RedlineCatalog length = %d, want 7", len(RedlineCatalog()))
	}

	body := "Intro text\r\n## Options\r\n- Option A: keep current pipeline\r\n- Option B (Recommended): switch to incremental cache\r\n## Notes\r\n- Not an option\r\n"
	opts := DecisionOptions(body)
	if len(opts) != 2 || opts[0] != "Option A: keep current pipeline" || !strings.Contains(opts[1], "Option B") {
		t.Fatalf("DecisionOptions = %v", opts)
	}
	rec, ok := ExtractRecommendedOption(body)
	if !ok || !strings.Contains(rec, "Option B") {
		t.Fatalf("ExtractRecommendedOption = (%q, %v), want Option B", rec, ok)
	}

	zhBody := "**可选方案**：\n1. 方案一：保守回退\n2. 方案二（推荐）：增量修复\n"
	recZH, okZH := ExtractRecommendedOption(zhBody)
	if !okZH || !strings.Contains(recZH, "方案二") {
		t.Fatalf("ExtractRecommendedOption(ZH) = (%q, %v), want 方案二", recZH, okZH)
	}

	if _, ok := ExtractRecommendedOption("## Options\n- Option A\n- Option B\n"); ok {
		t.Fatal("ExtractRecommendedOption matched without recommendation marker")
	}

	// Clean candidate hits zero redlines.
	clean := Candidate{
		TargetKind: "unit",
		TargetRef:  "T-100",
		Importance: "p2",
		Title:      "Refactor parser helpers",
		Body:       "Pure unit test cleanup",
		ReviewKind: "approval",
		Actor:      "agent:claude",
	}
	if hits := CheckRedlines(clean); len(hits) != 0 {
		t.Fatalf("CheckRedlines(clean) = %v, want empty", hits)
	}

	// Trigger all 6 redlines at once.
	risky := Candidate{
		TargetKind:         "decision",
		TargetRef:          "D-999",
		Importance:         " P0 ",
		Title:              "Deploy to prod with systemctl restart",
		Body:               "## Options\n- Option A\n- Option B\n",
		Tags:               []string{"needs:human"},
		HasFailedClaims:    true,
		HasUnresolvedHuman: true,
		Actor:              "assistant:alice",
	}
	hits := CheckRedlines(risky)
	hitSet := map[string]bool{}
	for _, h := range hits {
		hitSet[h] = true
	}
	for _, want := range []string{
		RedlineP0Importance,
		RedlineExplicitHumanTag,
		RedlineHighRiskDomain,
		RedlineNoRecommendedOption,
		RedlineOpenCommentsOrChecks,
		RedlineConsecutiveLimit,
	} {
		if !hitSet[want] {
			t.Errorf("CheckRedlines(risky) missing %q; got %v", want, hits)
		}
	}

	// Consecutive limit triggers even for non-assistant actor.
	breaker := clean
	breaker.ConsecutiveAuto = 10
	breaker.MaxConsecutiveAuto = 10
	if hits := CheckRedlines(breaker); len(hits) != 1 || hits[0] != RedlineConsecutiveLimit {
		t.Fatalf("CheckRedlines(breaker) = %v, want [%s]", hits, RedlineConsecutiveLimit)
	}
}

func TestPreferencesMatchingAndBuilders(t *testing.T) {
	t.Parallel()
	cand := Candidate{
		TargetKind: "unit",
		TargetRef:  "T-200",
		UnitType:   "task",
		ReviewKind: "approval",
		Title:      "Update unit test fixtures for parser",
		Branches:   []string{"branch:ml/eval", "infra"},
		Tags:       []string{"needs:review", "testing", "parser", "type:task"},
	}

	prefs := []Preference{
		{
			ID:        "p_disabled",
			Polarity:  PolarityPositive,
			RuleText:  "disabled rule",
			Match:     PreferenceMatch{UnitType: "task", ReviewKind: "approval"},
			Enabled:   false,
			UpdatedAt: "2026-12-16T00:00:00Z",
		},
		{
			ID:        "p_structured_pos",
			Polarity:  PolarityPositive,
			RuleText:  "approve ml testing plans",
			Match:     PreferenceMatch{UnitType: "task", ReviewKind: "plan_approval", Branches: []string{"ml"}, Tags: []string{"testing"}},
			Enabled:   true,
			UpdatedAt: "2026-12-16T00:01:00Z",
		},
		{
			ID:        "p_mismatch_branch",
			Polarity:  PolarityPositive,
			RuleText:  "other branch",
			Match:     PreferenceMatch{Branches: []string{"frontend"}},
			Enabled:   true,
			UpdatedAt: "2026-12-16T00:02:00Z",
		},
		{
			ID:        "p_freetext_neg",
			Polarity:  PolarityNegative,
			RuleText:  "never auto approve parser fixtures",
			Enabled:   true,
			UpdatedAt: "2026-12-16T00:03:00Z",
		},
	}

	matched, posBoost, negPenalty := MatchPreferences(cand, prefs, 6)
	if len(matched) != 2 {
		t.Fatalf("MatchPreferences count = %d, want 2: %+v", len(matched), matched)
	}
	if matched[0].Pref.ID != "p_structured_pos" || matched[1].Pref.ID != "p_freetext_neg" {
		t.Fatalf("unexpected match order: %+v", matched)
	}
	if posBoost != 10 || negPenalty != 35 {
		t.Fatalf("boost/penalty = (%d, %d), want (10, 35)", posBoost, negPenalty)
	}

	// Verify caps on posBoost (max 20) and negPenalty (max 70) and tie-breaking (negative first).
	var many []Preference
	for i := 0; i < 4; i++ {
		many = append(many,
			Preference{ID: fmt.Sprintf("pos_%d", i), Polarity: PolarityPositive, Match: PreferenceMatch{UnitType: "task"}, Enabled: true},
			Preference{ID: fmt.Sprintf("neg_%d", i), Polarity: PolarityNegative, Match: PreferenceMatch{UnitType: "task"}, Enabled: true},
		)
	}
	top, posBoost, negPenalty := MatchPreferences(cand, many, 6)
	if len(top) != 6 {
		t.Fatalf("topK=6 returned %d matches", len(top))
	}
	if top[0].Pref.Polarity != PolarityNegative {
		t.Fatalf("tie-breaker did not rank negative preference first: %+v", top[0])
	}
	if posBoost != 20 || negPenalty != 70 {
		t.Fatalf("capped boost/penalty = (%d, %d), want (20, 70)", posBoost, negPenalty)
	}

	// SuggestPreference strips system tags and branch: prefixes.
	rule, match := SuggestPreference(cand)
	if !strings.Contains(rule, "ml/eval") || !strings.Contains(rule, "方案审批") {
		t.Fatalf("unexpected SuggestPreference rule: %q", rule)
	}
	if match.ReviewKind != "approval" || match.UnitType != "task" || len(match.Branches) != 2 || match.Branches[0] != "ml/eval" {
		t.Fatalf("unexpected SuggestPreference match: %+v", match)
	}
	if len(match.Tags) != 2 || match.Tags[0] != "testing" || match.Tags[1] != "parser" {
		t.Fatalf("SuggestPreference tags = %v, want [testing parser]", match.Tags)
	}

	// BuildNegativeRule formats reason and infers decision review kind.
	negRule, negMatch := BuildNegativeRule(Record{
		TargetKind: "decision",
		TargetRef:  "D-12",
		Title:      "Pick storage format",
		UnitType:   "decision",
		Branches:   []string{"branch:core", "core"},
		Tags:       []string{"needs:human", "storage"},
	}, "need manual sign-off")
	if !strings.Contains(negRule, "D-12") || !strings.Contains(negRule, "need manual sign-off") {
		t.Fatalf("unexpected BuildNegativeRule: %q", negRule)
	}
	if negMatch.ReviewKind != "decision" || len(negMatch.Branches) != 1 || len(negMatch.Tags) != 1 || negMatch.Tags[0] != "storage" {
		t.Fatalf("unexpected BuildNegativeRule match: %+v", negMatch)
	}
}

func TestEvaluateGatesHeuristicAndLLM(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Disabled kind gate short-circuits before redlines or LLM.
	llmCalls := 0
	spyRunner := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		llmCalls++
		return `{"decision":"auto_act","action":"accept","confidence":99,"risk":"low","rationale":"ok"}`, 10, nil
	}
	cfg := DefaultConfig()
	cfg.Mode = ModeAuto
	res := Evaluate(ctx, cfg, Candidate{
		TargetKind: "unit",
		TargetRef:  "T-1",
		Importance: "p0", // would trigger redline if gate didn't short-circuit
		ReviewKind: "acceptance",
	}, nil, nil, spyRunner)
	if res.Decision != DecisionEscalateHuman || llmCalls != 0 || len(res.RedlineHits) != 0 {
		t.Fatalf("disabled kind result = %+v (llmCalls=%d)", res, llmCalls)
	}

	// 2. Hard safety redline short-circuits before LLM.
	res = Evaluate(ctx, cfg, Candidate{
		TargetKind: "unit",
		TargetRef:  "T-2",
		Importance: "p0",
		ReviewKind: "approval",
	}, nil, nil, spyRunner)
	if res.Decision != DecisionEscalateHuman || res.Risk != "high" || len(res.RedlineHits) == 0 || llmCalls != 0 {
		t.Fatalf("redline result = %+v (llmCalls=%d)", res, llmCalls)
	}

	// 3. Heuristic evaluation: p1 plan approval starts at 78-12=66 (<75), boosted by positive pref (+10 -> 76 >= 75).
	p1Cand := Candidate{
		TargetKind: "unit",
		TargetRef:  "T-3",
		UnitType:   "task",
		Importance: "p1",
		Title:      "Update docs plan",
		ReviewKind: "approval",
		Tags:       []string{"docs"},
	}
	noPrefRes := Evaluate(ctx, cfg, p1Cand, nil, nil, nil)
	if noPrefRes.Decision != DecisionEscalateHuman || noPrefRes.Confidence != 66 || noPrefRes.UsedLLM {
		t.Fatalf("heuristic p1 without pref = %+v", noPrefRes)
	}
	posPref := Preference{
		ID:       "pref_docs_ok",
		Polarity: PolarityPositive,
		RuleText: "approve docs plans",
		Match:    PreferenceMatch{Tags: []string{"docs"}},
		Enabled:  true,
	}
	posRes := Evaluate(ctx, cfg, p1Cand, []Preference{posPref}, nil, nil)
	if posRes.Decision != DecisionAutoAct || posRes.Action != "accept" || posRes.Confidence != 76 || len(posRes.MatchedPrefIDs) != 1 {
		t.Fatalf("heuristic p1 with positive pref = %+v", posRes)
	}

	// 4. Negative preference forces escalation even when LLM returns auto_act confidence 99.
	negPref := Preference{
		ID:       "pref_docs_no",
		Polarity: PolarityNegative,
		RuleText: "do not auto-approve docs",
		Match:    PreferenceMatch{Tags: []string{"docs"}},
		Enabled:  true,
	}
	llmNeg := Evaluate(ctx, cfg, p1Cand, []Preference{negPref}, nil, spyRunner)
	if !llmNeg.UsedLLM || llmNeg.Decision != DecisionEscalateHuman || llmNeg.Action != "none" || llmNeg.Risk != "medium" || llmNeg.Confidence != 64 {
		t.Fatalf("LLM with negative guardrail = %+v", llmNeg)
	}

	// 5. LLM decision candidate: mismatched chosen option escalates; matching option auto-decides.
	decCand := Candidate{
		TargetKind: "decision",
		TargetRef:  "D-10",
		Importance: "p2",
		Title:      "Choose cache eviction policy",
		Body:       "## Options\n- LRU (Recommended)\n- FIFO\n",
	}
	mismatchRunner := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		return "Here is my verdict:\n```json\n{\"decision\":\"auto_act\",\"action\":\"decide\",\"chosen_option\":\"FIFO\",\"confidence\":95,\"risk\":\"low\",\"rationale\":\"fifo is simple\"}\n```", 12, nil
	}
	mismatchRes := Evaluate(ctx, cfg, decCand, nil, nil, mismatchRunner)
	if !mismatchRes.UsedLLM || mismatchRes.Decision != DecisionEscalateHuman || mismatchRes.Risk != "medium" {
		t.Fatalf("LLM decision mismatch = %+v", mismatchRes)
	}

	matchRunner := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		return `{"decision":"auto_act","action":"","chosen_option":"","confidence":92,"risk":"low","rationale":"safe default"}`, 15, nil
	}
	matchRes := Evaluate(ctx, cfg, decCand, nil, nil, matchRunner)
	if !matchRes.UsedLLM || matchRes.Decision != DecisionAutoAct || matchRes.Action != "decide" || matchRes.ChosenOption != "LRU (Recommended)" {
		t.Fatalf("LLM decision match = %+v", matchRes)
	}

	// 6. LLM error or malformed JSON falls back to deterministic heuristic.
	errRunner := func(_ context.Context, _, _ string, _ *pyjson.Object, _ int, _ int) (string, int64, error) {
		return "", 0, errors.New("upstream unavailable")
	}
	fbRes := Evaluate(ctx, cfg, decCand, nil, nil, errRunner)
	if fbRes.UsedLLM || fbRes.Decision != DecisionAutoAct || fbRes.Action != "decide" || fbRes.ChosenOption != "LRU (Recommended)" {
		t.Fatalf("LLM fallback = %+v", fbRes)
	}
}

func TestPersonalStateAndProjectStore(t *testing.T) {
	t.Parallel()
	// PersonalState decode/encode and CRUD.
	st, err := DecodePersonalState("")
	if err != nil || st.Config.Mode != ModeOff || len(st.Preferences) != 0 {
		t.Fatalf("DecodePersonalState(empty) = (%+v, %v)", st, err)
	}
	if _, err := DecodePersonalState("{bad json"); err == nil {
		t.Fatal("DecodePersonalState(invalid) succeeded, want error")
	}

	p1 := AddPersonalPreference(&st, Preference{
		Polarity: "NEGATIVE",
		RuleText: "  keep manual  ",
		Match:    PreferenceMatch{Branches: []string{"branch:core", "core"}, Tags: []string{"a", "A"}},
		Enabled:  true,
	})
	if !strings.HasPrefix(p1.ID, "pref_") || p1.Polarity != PolarityNegative || p1.RuleText != "keep manual" || len(p1.Match.Branches) != 1 || len(p1.Match.Tags) != 1 {
		t.Fatalf("AddPersonalPreference normalized = %+v", p1)
	}

	updated, err := PatchPersonalPreference(&st, p1.ID, func(p *Preference) {
		p.RuleText = "  updated rule  "
		p.Polarity = "positive"
	})
	if err != nil || updated.RuleText != "updated rule" || updated.Polarity != PolarityPositive {
		t.Fatalf("PatchPersonalPreference = (%+v, %v)", updated, err)
	}
	if _, err := PatchPersonalPreference(&st, "pref_missing", func(p *Preference) {}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("PatchPersonalPreference(missing) err = %v, want ErrNotFound", err)
	}
	if !IncrementPersonalPreferenceHits(&st, []string{p1.ID}) || st.Preferences[0].Hits != 1 {
		t.Fatalf("IncrementPersonalPreferenceHits failed: %+v", st.Preferences)
	}
	if IncrementPersonalPreferenceHits(&st, nil) {
		t.Fatal("IncrementPersonalPreferenceHits(nil) = true, want false")
	}

	encoded, err := EncodePersonalState(st)
	if err != nil {
		t.Fatalf("EncodePersonalState: %v", err)
	}
	roundTrip, err := DecodePersonalState(encoded)
	if err != nil || len(roundTrip.Preferences) != 1 || roundTrip.Preferences[0].Hits != 1 {
		t.Fatalf("PersonalState round-trip = (%+v, %v)", roundTrip, err)
	}

	if err := RemovePersonalPreference(&st, p1.ID); err != nil || len(st.Preferences) != 0 {
		t.Fatalf("RemovePersonalPreference = %v, len=%d", err, len(st.Preferences))
	}
	if err := RemovePersonalPreference(&st, p1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second RemovePersonalPreference err = %v, want ErrNotFound", err)
	}

	// Per-project Store persistence and concurrency.
	dir := t.TempDir()
	store := NewStore()
	if !store.ProjectEnabled(dir) {
		t.Fatal("ProjectEnabled on fresh dir = false, want true")
	}
	if pol, err := store.SetProjectEnabled(dir, false); err != nil || pol.Enabled || store.ProjectEnabled(dir) {
		t.Fatalf("SetProjectEnabled(false) = (%+v, %v), enabled=%v", pol, err, store.ProjectEnabled(dir))
	}

	cfg, err := store.UpdateConfig(dir, func(c *Config) {
		c.Mode = ModeAuto
		c.ConsecutiveAuto = 3
	})
	if err != nil || cfg.Mode != ModeAuto || cfg.ConsecutiveAuto != 3 {
		t.Fatalf("UpdateConfig = (%+v, %v)", cfg, err)
	}
	store.ResetConsecutiveAuto(dir)
	loaded, err := store.Load(dir)
	if err != nil || loaded.Config.ConsecutiveAuto != 0 {
		t.Fatalf("after ResetConsecutiveAuto: (%+v, %v)", loaded.Config, err)
	}

	pref, prefs, err := store.CreatePreference(dir, Preference{RuleText: "auto approve", Enabled: true})
	if err != nil || len(prefs) != 1 {
		t.Fatalf("CreatePreference = (%+v, %d, %v)", pref, len(prefs), err)
	}
	if _, _, err := store.UpdatePreference(dir, pref.ID, func(p *Preference) { p.RuleText = "edited" }); err != nil {
		t.Fatalf("UpdatePreference: %v", err)
	}

	// UpsertRecord replaces active pending record for same (owner, targetRef) and increments pref hits.
	rec1, err := store.UpsertRecord(dir, Record{
		OwnerUser:      "Alice",
		TargetKind:     "unit",
		TargetRef:      "T-50",
		Status:         StatusPendingCooldown,
		MatchedPrefIDs: []string{pref.ID},
	})
	if err != nil || !strings.HasPrefix(rec1.ID, "aa_") {
		t.Fatalf("UpsertRecord(rec1) = (%+v, %v)", rec1, err)
	}
	rec2, err := store.UpsertRecord(dir, Record{
		OwnerUser:  "alice",
		TargetKind: "unit",
		TargetRef:  "T-50",
		Status:     StatusShadow,
		Title:      "Updated shadow",
	})
	if err != nil || rec2.ID != rec1.ID || rec2.CreatedAt != rec1.CreatedAt {
		t.Fatalf("UpsertRecord should replace active record: rec1=%+v rec2=%+v err=%v", rec1, rec2, err)
	}
	got, err := store.GetRecord(dir, rec1.ID)
	if err != nil || got.Title != "Updated shadow" {
		t.Fatalf("GetRecord = (%+v, %v)", got, err)
	}
	if _, err := store.UpdateRecord(dir, rec1.ID, func(_ *State, r *Record) error {
		r.Status = StatusExecuted
		return nil
	}); err != nil {
		t.Fatalf("UpdateRecord: %v", err)
	}
	if _, err := store.GetRecord(dir, "aa_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetRecord(missing) err = %v, want ErrNotFound", err)
	}

	// Terminal record is not overwritten by a subsequent upsert.
	rec3, err := store.UpsertRecord(dir, Record{
		OwnerUser:  "alice",
		TargetKind: "unit",
		TargetRef:  "T-50",
		Status:     StatusShadow,
	})
	if err != nil || rec3.ID == rec1.ID {
		t.Fatalf("terminal record was unexpectedly overwritten: rec1=%s rec3=%s err=%v", rec1.ID, rec3.ID, err)
	}

	// Delete preference and verify hit counter persisted before deletion.
	loaded, err = store.Load(dir)
	if err != nil || len(loaded.Preferences) != 1 || loaded.Preferences[0].Hits != 1 {
		t.Fatalf("expected pref hits=1 before delete, got %+v (err=%v)", loaded.Preferences, err)
	}
	if remaining, err := store.DeletePreference(dir, pref.ID); err != nil || len(remaining) != 0 {
		t.Fatalf("DeletePreference = (%d, %v)", len(remaining), err)
	}

	// Concurrent writes stay race-free and valid JSON on disk.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, _ = store.UpsertRecord(dir, Record{
				OwnerUser:  "bob",
				TargetKind: "unit",
				TargetRef:  fmt.Sprintf("T-%d", 100+n),
				Status:     StatusExecuted,
			})
		}(i)
	}
	wg.Wait()
	finalState, err := store.Load(dir)
	if err != nil || len(finalState.Records) < 10 {
		t.Fatalf("after concurrent writes: len=%d err=%v", len(finalState.Records), err)
	}
}
func TestRoadmapProposalRedlineAndCatalog(t *testing.T) {
	t.Parallel()
	found := false
	for _, spec := range RedlineCatalog() {
		if spec.Code == RedlineRoadmapProposal {
			found = true
			if spec.LabelEN == "" || spec.LabelZH == "" {
				t.Fatalf("roadmap redline labels missing: %+v", spec)
			}
		}
	}
	if !found {
		t.Fatalf("RedlineCatalog missing %s", RedlineRoadmapProposal)
	}
	clean := Candidate{TargetKind: "unit", UnitType: "artifact", Title: "Roadmap proposal", ReviewKind: "acceptance",
		Importance: "p3", Actor: "agent:bot"}
	if hits := CheckRedlines(clean); len(hits) != 0 {
		t.Fatalf("clean candidate redlines: %v", hits)
	}
	clean.IsRoadmapProposal = true
	hits := CheckRedlines(clean)
	if len(hits) != 1 || hits[0] != RedlineRoadmapProposal {
		t.Fatalf("roadmap proposal redlines = %v, want [%s]", hits, RedlineRoadmapProposal)
	}
}
