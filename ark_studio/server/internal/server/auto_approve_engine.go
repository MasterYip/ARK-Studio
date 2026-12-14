// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const autoApproveDebounce = 120 * time.Millisecond

// autoApproveService coordinates per-project auto-approval storage, async
// debounced evaluations, D-0423 Option A cooldown timers, execution, and undo.
type autoApproveService struct {
	store *autoapprove.Store

	evalMu     sync.Mutex // serializes evaluate/execute/undo per server to prevent debounce-vs-undo races
	mu         sync.Mutex
	timers     map[string]*time.Timer // recordID -> cooldown timer
	debounce   map[string]*time.Timer // projectPath\ntargetRef -> eval debounce timer
	closed     bool
	runner     autoapprove.LLMRunner // optional override for tests
	cooldownFn func(sec int) time.Duration
}

func newAutoApproveService() *autoApproveService {
	return &autoApproveService{
		store:    autoapprove.NewStore(),
		timers:   map[string]*time.Timer{},
		debounce: map[string]*time.Timer{},
	}
}

// Close cancels all pending cooldown and debounce timers on server shutdown.
func (s *autoApproveService) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for id, t := range s.timers {
		t.Stop()
		delete(s.timers, id)
	}
	for k, t := range s.debounce {
		t.Stop()
		delete(s.debounce, k)
	}
}

func (s *autoApproveService) cooldownDuration(sec int) time.Duration {
	s.mu.Lock()
	fn := s.cooldownFn
	s.mu.Unlock()
	if fn != nil {
		return fn(sec)
	}
	return time.Duration(sec) * time.Second
}

func (s *autoApproveService) setRunner(r autoapprove.LLMRunner) {
	s.mu.Lock()
	s.runner = r
	s.mu.Unlock()
}

func (s *autoApproveService) getRunner() autoapprove.LLMRunner {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runner
}

func (s *autoApproveService) ResetConsecutive(projectDir string) {
	if s == nil || projectDir == "" {
		return
	}
	s.store.ResetConsecutiveAuto(projectDir)
}

func (s *autoApproveService) stopTimer(recordID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.timers[recordID]; ok {
		t.Stop()
		delete(s.timers, recordID)
	}
}

func (s *autoApproveService) stopDebounce(projectDir, targetRef string) {
	if s == nil || projectDir == "" || targetRef == "" {
		return
	}
	key := projectDir + "\n" + targetRef
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.debounce[key]; ok {
		t.Stop()
		delete(s.debounce, key)
	}
}

// onUnitNeedsReview schedules an async debounced auto-approval evaluation when
// a unit enters review or an open decision is created.
func (a *App) onUnitNeedsReview(p *project.Project, unit *pyjson.Object, owner string) {
	if a == nil || a.AutoApprove == nil || p == nil || unit == nil {
		return
	}
	uid := optStr(unit, "uid")
	if uid == "" {
		return
	}
	status := strings.ToLower(optStr(unit, "status"))
	typ := strings.ToLower(optStr(unit, "type"))
	targetKind := ""
	if typ == "decision" && !store.IsClosedStatus(status) {
		targetKind = "decision"
	} else if status == "review" {
		targetKind = "unit"
	}
	if targetKind == "" {
		return
	}
	a.scheduleAutoApproveEval(p, targetKind, uid, owner)
}

// onReviewGroupSubmitted schedules an async debounced evaluation when a review
// group is created or resubmitted into status "review".
func (a *App) onReviewGroupSubmitted(p *project.Project, group *pyjson.Object, owner string) {
	if a == nil || a.AutoApprove == nil || p == nil || group == nil {
		return
	}
	if strings.ToLower(optStr(group, "status")) != "review" {
		return
	}
	ref := optStr(group, "id")
	if ref == "" {
		return
	}
	a.scheduleAutoApproveEval(p, "review_group", ref, owner)
}

func (a *App) scheduleAutoApproveEval(p *project.Project, targetKind, targetRef, owner string) {
	svc := a.AutoApprove
	if svc == nil || p == nil || targetRef == "" {
		return
	}
	st, err := svc.store.Load(p.Path)
	if err != nil || st.Config.Mode == autoapprove.ModeOff {
		return
	}
	key := p.Path + "\n" + targetRef
	svc.mu.Lock()
	if svc.closed {
		svc.mu.Unlock()
		return
	}
	if old, ok := svc.debounce[key]; ok {
		old.Stop()
	}
	svc.debounce[key] = time.AfterFunc(autoApproveDebounce, func() {
		svc.mu.Lock()
		delete(svc.debounce, key)
		closed := svc.closed
		svc.mu.Unlock()
		if closed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = a.evaluateAutoApproveTarget(ctx, p, targetKind, targetRef, owner, false)
	})
	svc.mu.Unlock()
}

// buildAutoApproveCandidate loads live store state for a unit, decision, or
// review group so CheckRedlines and Evaluate always inspect ground truth.
func (a *App) buildAutoApproveCandidate(ctx context.Context, p *project.Project, targetKind, targetRef string, cfg autoapprove.Config) (autoapprove.Candidate, bool, error) {
	ref := strings.TrimSpace(targetRef)
	if ref == "" {
		return autoapprove.Candidate{}, false, nil
	}
	if targetKind == "review_group" || strings.HasPrefix(strings.ToUpper(ref), store.ReviewGroupPrefix) {
		return a.buildReviewGroupCandidate(ctx, p, ref, cfg)
	}
	return a.buildUnitCandidate(ctx, p, ref, cfg)
}

func (a *App) buildUnitCandidate(ctx context.Context, p *project.Project, ref string, cfg autoapprove.Config) (autoapprove.Candidate, bool, error) {
	u, err := p.Store.GetUnit(ctx, ref)
	if err != nil {
		return autoapprove.Candidate{}, false, err
	}
	if pyjson.Truthy(u.Value("archived")) {
		return autoapprove.Candidate{}, false, nil
	}
	uid := optStr(u, "uid")
	typ := strings.ToLower(optStr(u, "type"))
	status := strings.ToLower(optStr(u, "status"))
	isDecision := typ == "decision" && !store.IsClosedStatus(status)
	isReview := status == "review"
	if !isDecision && !isReview {
		return autoapprove.Candidate{}, false, nil
	}

	tags := jsonStringSlice(u.Value("tags"))
	branches := extractBranches(tags)
	reviewKind := ""
	reviewNote := ""
	actor := ""
	if isDecision {
		reviewKind = "decision"
	} else {
		if info, err := p.Store.ReviewInfo(ctx, uid); err == nil && info != nil {
			reviewKind = optStr(info, "review_kind")
			reviewNote = optStr(info, "review_note")
			if rounds, ok := info.Value("rounds").([]any); ok && len(rounds) > 0 {
				if last, ok := rounds[len(rounds)-1].(*pyjson.Object); ok {
					actor = optStr(last, "opened_by")
					if reviewKind == "" {
						reviewKind = optStr(last, "review_kind")
					}
					if reviewNote == "" {
						reviewNote = optStr(last, "note")
					}
				}
			}
		}
	}

	hasUnresolved := hasUnresolvedHumanComments(ctx, p.Store, uid)
	hasFailedClaims := a.unitHasFailedClaimChecks(ctx, p, uid, reviewNote)

	targetKind := "unit"
	if isDecision {
		targetKind = "decision"
	}

	cand := autoapprove.Candidate{
		TargetKind:         targetKind,
		TargetRef:          uid,
		UnitType:           typ,
		Status:             status,
		Importance:         optStr(u, "importance"),
		Title:              optStr(u, "title"),
		Body:               optStr(u, "body"),
		ReviewKind:         reviewKind,
		ReviewNote:         reviewNote,
		Tags:               tags,
		Branches:           branches,
		Actor:              actor,
		HasFailedClaims:    hasFailedClaims,
		HasUnresolvedHuman: hasUnresolved,
		ConsecutiveAuto:    cfg.ConsecutiveAuto,
		MaxConsecutiveAuto: cfg.MaxConsecutiveAuto,
	}
	return cand, true, nil
}

func (a *App) buildReviewGroupCandidate(ctx context.Context, p *project.Project, ref string, cfg autoapprove.Config) (autoapprove.Candidate, bool, error) {
	g, err := p.Store.ReviewGroup(ctx, ref)
	if err != nil {
		return autoapprove.Candidate{}, false, err
	}
	if strings.ToLower(optStr(g, "status")) != "review" {
		return autoapprove.Candidate{}, false, nil
	}
	id := optStr(g, "id")
	title := optStr(g, "title")
	summary := optStr(g, "summary")
	note := optStr(g, "review_note")
	if note == "" {
		note = optStr(g, "note")
	}
	reviewKind := optStr(g, "review_kind")
	actor := optStr(g, "created_by")

	hasUnresolved := false
	if comments, ok := g.Value("comments").([]any); ok {
		for _, raw := range comments {
			if cm, ok := raw.(*pyjson.Object); ok {
				if !pyjson.Truthy(cm.Value("resolved")) && !strings.HasPrefix(strings.ToLower(optStr(cm, "author")), "agent:") {
					hasUnresolved = true
					break
				}
			}
		}
	}

	importance := "p2"
	var tags []string
	var branches []string
	var memberUIDs []string
	var bodyParts []string
	if summary != "" {
		bodyParts = append(bodyParts, summary)
	}
	hasFailedClaims := false
	if members, ok := g.Value("members").([]any); ok {
		for _, raw := range members {
			m, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			muid := optStr(m, "uid")
			if muid == "" {
				continue
			}
			memberUIDs = append(memberUIDs, muid)
			if u, uerr := p.Store.GetUnit(ctx, muid); uerr == nil && u != nil {
				imp := strings.ToLower(optStr(u, "importance"))
				if imp == "p0" {
					importance = "p0"
				} else if imp == "p1" && importance != "p0" {
					importance = "p1"
				}
				utags := jsonStringSlice(u.Value("tags"))
				tags = append(tags, utags...)
				branches = append(branches, extractBranches(utags)...)
				if ut := optStr(u, "title"); ut != "" {
					bodyParts = append(bodyParts, ut)
				}
				if ub := optStr(u, "body"); ub != "" {
					bodyParts = append(bodyParts, ub)
				}
				if hasUnresolvedHumanComments(ctx, p.Store, muid) {
					hasUnresolved = true
				}
				if a.unitHasFailedClaimChecks(ctx, p, muid, note) {
					hasFailedClaims = true
				}
			}
		}
	}

	cand := autoapprove.Candidate{
		TargetKind:         "review_group",
		TargetRef:          id,
		UnitType:           "review_group",
		Status:             "review",
		Importance:         importance,
		Title:              title,
		Body:               strings.Join(bodyParts, "\n"),
		ReviewKind:         reviewKind,
		ReviewNote:         note,
		Tags:               tags,
		Branches:           branches,
		MemberUIDs:         memberUIDs,
		Actor:              actor,
		HasFailedClaims:    hasFailedClaims,
		HasUnresolvedHuman: hasUnresolved,
		ConsecutiveAuto:    cfg.ConsecutiveAuto,
		MaxConsecutiveAuto: cfg.MaxConsecutiveAuto,
	}
	return cand, true, nil
}

func hasUnresolvedHumanComments(ctx context.Context, s *store.Store, uid string) bool {
	comments, err := s.Comments(ctx, uid)
	if err != nil {
		return false
	}
	for _, raw := range comments {
		cm, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		if pyjson.Truthy(cm.Value("resolved")) {
			continue
		}
		kind := strings.ToLower(optStr(cm, "kind"))
		if kind == "agent_reply" || kind == "accepted" || kind == "decided" {
			continue
		}
		author := strings.ToLower(optStr(cm, "author"))
		if strings.HasPrefix(author, "agent:") || author == autoapprove.ActorName {
			continue
		}
		return true
	}
	return false
}

func (a *App) unitHasFailedClaimChecks(ctx context.Context, p *project.Project, uid, reviewNote string) bool {
	rep, err := p.Store.VerifyUnitClaims(ctx, uid, reviewNote, store.ClaimCheckOptions{})
	if err != nil || rep == nil {
		return false
	}
	if sum, ok := rep.Value("summary").(*pyjson.Object); ok {
		if failed, ok := sum.Value("failed").(int64); ok && failed > 0 {
			return true
		}
	}
	if status := strings.ToLower(optStr(rep, "status")); status == "failed" || status == "fail" {
		return true
	}
	return false
}

// evaluateAutoApproveTarget runs redlines + preferences + LLM/heuristic and
// either records a shadow suggestion, schedules a cooldown timer, or executes.
func (a *App) evaluateAutoApproveTarget(ctx context.Context, p *project.Project, targetKind, targetRef, owner string, force bool) (*autoapprove.Record, error) {
	svc := a.AutoApprove
	if svc == nil || p == nil {
		return nil, nil
	}
	svc.stopDebounce(p.Path, targetRef)
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	st, err := svc.store.Load(p.Path)
	if err != nil {
		return nil, err
	}
	if st.Config.Mode == autoapprove.ModeOff && !force {
		return nil, nil
	}
	cand, waiting, err := a.buildAutoApproveCandidate(ctx, p, targetKind, targetRef, st.Config)
	if err != nil || !waiting {
		return nil, err
	}

	runner := svc.getRunner()
	var llmCfg *pyjson.Object
	if runner == nil && flag.Lookup("test.v") == nil {
		llmCfg = a.turnInspectModelConfig(ctx, p.ID(), owner)
		if llmCfg != nil && pyjson.Truthy(llmCfg.Value("api_key")) {
			runner = chat.CompleteJSON
		}
	}

	res := autoapprove.Evaluate(ctx, st.Config, cand, st.Preferences, llmCfg, runner)
	effMode := st.Config.Mode
	if effMode == autoapprove.ModeOff {
		effMode = autoapprove.ModeShadow
	}

	rec := autoapprove.Record{
		TargetKind:     cand.TargetKind,
		TargetRef:      cand.TargetRef,
		Title:          cand.Title,
		UnitType:       cand.UnitType,
		ReviewKind:     autoapprove.EffectiveReviewKind(cand),
		Branches:       cand.Branches,
		Tags:           cand.Tags,
		MemberUIDs:     cand.MemberUIDs,
		PreviousStatus: cand.Status,
		Decision:       res.Decision,
		Action:         res.Action,
		ChosenOption:   res.ChosenOption,
		Confidence:     res.Confidence,
		Risk:           res.Risk,
		Rationale:      res.Rationale,
		RedlineHits:    res.RedlineHits,
		MatchedPrefIDs: res.MatchedPrefIDs,
		Mode:           effMode,
		Actor:          autoapprove.ActorName,
		Status:         autoapprove.StatusShadow,
	}

	shouldAct := effMode == autoapprove.ModeAuto &&
		res.Decision == autoapprove.DecisionAutoAct &&
		res.Confidence >= st.Config.Threshold &&
		len(res.RedlineHits) == 0

	if !shouldAct {
		saved, err := svc.store.UpsertRecord(p.Path, rec)
		if err != nil {
			return nil, err
		}
		return &saved, nil
	}

	if st.Config.CooldownSec > 0 {
		dur := svc.cooldownDuration(st.Config.CooldownSec)
		rec.Status = autoapprove.StatusPendingCooldown
		rec.ExecuteAt = time.Now().UTC().Add(dur).Format(time.RFC3339)
		saved, err := svc.store.UpsertRecord(p.Path, rec)
		if err != nil {
			return nil, err
		}
		a.scheduleCooldownExecution(p, saved.ID, dur)
		return &saved, nil
	}

	// Cooldown == 0: execute immediately.
	rec.Status = autoapprove.StatusPendingCooldown
	saved, err := svc.store.UpsertRecord(p.Path, rec)
	if err != nil {
		return nil, err
	}
	executed, err := a.executeAutoApproveRecordLocked(ctx, p, saved.ID)
	if err != nil {
		return &saved, err
	}
	return &executed, nil
}

func (a *App) scheduleCooldownExecution(p *project.Project, recordID string, dur time.Duration) {
	svc := a.AutoApprove
	svc.mu.Lock()
	if svc.closed {
		svc.mu.Unlock()
		return
	}
	if old, ok := svc.timers[recordID]; ok {
		old.Stop()
	}
	svc.timers[recordID] = time.AfterFunc(dur, func() {
		svc.mu.Lock()
		delete(svc.timers, recordID)
		closed := svc.closed
		svc.mu.Unlock()
		if closed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = a.executeAutoApproveRecord(ctx, p, recordID)
	})
	svc.mu.Unlock()
}

func (a *App) executeAutoApproveRecord(ctx context.Context, p *project.Project, recordID string) (autoapprove.Record, error) {
	svc := a.AutoApprove
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	return a.executeAutoApproveRecordLocked(ctx, p, recordID)
}

func (a *App) executeAutoApproveRecordLocked(ctx context.Context, p *project.Project, recordID string) (autoapprove.Record, error) {
	svc := a.AutoApprove
	st, err := svc.store.Load(p.Path)
	if err != nil {
		return autoapprove.Record{}, err
	}
	var rec autoapprove.Record
	found := false
	for _, r := range st.Records {
		if r.ID == recordID {
			rec = r
			found = true
			break
		}
	}
	if !found {
		return autoapprove.Record{}, autoapprove.ErrNotFound
	}
	if rec.Status != autoapprove.StatusPendingCooldown {
		return rec, nil
	}

	cancelWith := func(rationale string, hits []string) (autoapprove.Record, error) {
		return svc.store.UpdateRecord(p.Path, recordID, func(_ *autoapprove.State, r *autoapprove.Record) error {
			if r.Status == autoapprove.StatusPendingCooldown {
				r.Status = autoapprove.StatusCancelled
				r.CancelledAt = time.Now().UTC().Format(time.RFC3339)
				if len(hits) > 0 {
					r.RedlineHits = hits
				}
				if rationale != "" {
					r.Rationale = rationale
				}
			}
			return nil
		})
	}

	// Re-check config mode right before executing!
	if st.Config.Mode != autoapprove.ModeAuto {
		return cancelWith("冷静期结束前自动审批模式已变更，已自动中止。", nil)
	}

	// Re-check live state, allow-list, negative preferences & hard safety redlines right before executing!
	cand, waiting, err := a.buildAutoApproveCandidate(ctx, p, rec.TargetKind, rec.TargetRef, st.Config)
	if err != nil {
		return rec, err
	}
	if !waiting {
		return cancelWith("", nil)
	}
	if !autoapprove.KindAllowed(st.Config, cand) {
		return cancelWith("冷静期结束前该审批类型已被策略关闭，已自动中止。", nil)
	}
	if matched, _, _ := autoapprove.MatchPreferences(cand, st.Preferences, 6); len(matched) > 0 {
		for _, m := range matched {
			if m.Pref.Polarity == autoapprove.PolarityNegative {
				return cancelWith("冷静期结束前命中用户反向纠偏偏好，已自动中止。", nil)
			}
		}
	}
	if hits := autoapprove.CheckRedlines(cand); len(hits) > 0 {
		return cancelWith(fmt.Sprintf("冷静期结束前复核命中硬安全红线（%s），已自动中止。", strings.Join(hits, ", ")), hits)
	}

	note := fmt.Sprintf("🤖 助手已自动处理（置信度 %d%%）：%s", rec.Confidence, rec.Rationale)
	switch rec.TargetKind {
	case "review_group":
		_, err = p.Store.DecideReviewGroup(ctx, rec.TargetRef,
			pyjson.NewObject("action", "accept", "note", note),
			autoapprove.ActorName, autoapprove.ActorName, store.Who{})
	case "decision":
		msg := note
		if rec.ChosenOption != "" {
			msg = fmt.Sprintf("选择推荐方案：%s\n\n%s", rec.ChosenOption, note)
		}
		if _, err = p.Store.AddComment(ctx, rec.TargetRef, msg, "decided", nil, autoapprove.ActorName, autoapprove.ActorName); err == nil {
			_, err = p.Store.UpdateUnit(ctx, rec.TargetRef, pyjson.NewObject("status", "done"), autoapprove.ActorName, store.Who{})
		}
	default:
		nextStatus := "done"
		if rec.ReviewKind == "approval" {
			nextStatus = "active"
		}
		if _, err = p.Store.AddComment(ctx, rec.TargetRef, note, "accepted", nil, autoapprove.ActorName, autoapprove.ActorName); err == nil {
			_, err = p.Store.UpdateUnit(ctx, rec.TargetRef, pyjson.NewObject("status", nextStatus), autoapprove.ActorName, store.Who{})
		}
	}
	if err != nil {
		return rec, err
	}
	_ = p.Store.LogActivity(ctx, autoapprove.ActorName, "assistant.auto_approve", nil,
		pyjson.NewObject("record_id", rec.ID, "target_kind", rec.TargetKind, "target_ref", rec.TargetRef,
			"confidence", int64(rec.Confidence), "action", rec.Action, "chosen_option", rec.ChosenOption))
	invalidateBoardCache()

	return svc.store.UpdateRecord(p.Path, recordID, func(st *autoapprove.State, r *autoapprove.Record) error {
		if r.Status != autoapprove.StatusPendingCooldown {
			return fmt.Errorf("record is no longer pending cooldown (status=%s)", r.Status)
		}
		r.Status = autoapprove.StatusExecuted
		r.ExecutedAt = time.Now().UTC().Format(time.RFC3339)
		st.Config.ConsecutiveAuto++
		return nil
	})
}

func (a *App) cancelAutoApproveRecord(p *project.Project, recordID string) (autoapprove.Record, error) {
	svc := a.AutoApprove
	svc.stopTimer(recordID)
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	return svc.store.UpdateRecord(p.Path, recordID, func(st *autoapprove.State, r *autoapprove.Record) error {
		if r.Status != autoapprove.StatusPendingCooldown {
			return fmt.Errorf("record is not pending cooldown (status=%s)", r.Status)
		}
		r.Status = autoapprove.StatusCancelled
		r.CancelledAt = time.Now().UTC().Format(time.RFC3339)
		st.Config.ConsecutiveAuto = 0
		return nil
	})
}

// cancelPendingCooldownsForProject stops all pending cooldown timers and marks
// pending cooldown records as cancelled when auto-approval leaves ModeAuto.
func (a *App) cancelPendingCooldownsForProject(projectDir string) int {
	svc := a.AutoApprove
	if svc == nil || projectDir == "" {
		return 0
	}
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	var cancelledIDs []string
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = svc.store.Mutate(projectDir, func(st *autoapprove.State) error {
		for i := range st.Records {
			if st.Records[i].Status == autoapprove.StatusPendingCooldown {
				st.Records[i].Status = autoapprove.StatusCancelled
				st.Records[i].CancelledAt = now
				st.Records[i].UpdatedAt = now
				st.Records[i].Rationale = "自动审批模式已关闭或切换，冷静期任务已自动取消。"
				cancelledIDs = append(cancelledIDs, st.Records[i].ID)
			}
		}
		return nil
	})
	for _, id := range cancelledIDs {
		svc.stopTimer(id)
	}
	return len(cancelledIDs)
}

// undoAutoApproveRecord reverses an executed auto-approval, posts a sent_back
// comment waking the owning agent session, resets consecutive_auto, records a
// negative preference correction, and demotes matching positive rules.
func (a *App) undoAutoApproveRecord(ctx context.Context, p *project.Project, recordID, reason, restoreStatus, humanActor, humanWriter string) (autoapprove.Record, autoapprove.Preference, []string, error) {
	svc := a.AutoApprove
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	rec, err := svc.store.GetRecord(p.Path, recordID)
	if err != nil {
		return autoapprove.Record{}, autoapprove.Preference{}, nil, err
	}
	if rec.Status != autoapprove.StatusExecuted {
		return rec, autoapprove.Preference{}, nil, fmt.Errorf("only executed records can be undone (status=%s)", rec.Status)
	}
	svc.stopDebounce(p.Path, rec.TargetRef)

	if humanActor == "" {
		humanActor = "user"
	}
	if humanWriter == "" {
		humanWriter = "human:" + humanActor
	}
	note := "已撤回助手自动审批并退回人工处理。"
	if r := strings.TrimSpace(reason); r != "" {
		note += "原因：" + r
	}

	switch rec.TargetKind {
	case "decision":
		nextStatus := normalizeRestoreStatus(restoreStatus, "open")
		_, _ = p.Store.AddComment(ctx, rec.TargetRef, note, "sent_back", nil, humanActor, humanWriter)
		if _, err := p.Store.UpdateUnit(ctx, rec.TargetRef, pyjson.NewObject("status", nextStatus), humanWriter, store.Who{}); err != nil {
			return rec, autoapprove.Preference{}, nil, err
		}
	case "review_group":
		nextStatus := normalizeRestoreStatus(restoreStatus, "review")
		for i, muid := range rec.MemberUIDs {
			if i == 0 {
				_, _ = p.Store.AddComment(ctx, muid, note, "sent_back", nil, humanActor, humanWriter)
			}
			_, _ = p.Store.UpdateUnit(ctx, muid, pyjson.NewObject("status", nextStatus), humanWriter, store.Who{})
		}
	default:
		nextStatus := normalizeRestoreStatus(restoreStatus, "review")
		_, _ = p.Store.AddComment(ctx, rec.TargetRef, note, "sent_back", nil, humanActor, humanWriter)
		if _, err := p.Store.UpdateUnit(ctx, rec.TargetRef, pyjson.NewObject("status", nextStatus), humanWriter, store.Who{}); err != nil {
			return rec, autoapprove.Preference{}, nil, err
		}
	}

	_ = p.Store.LogActivity(ctx, humanWriter, "assistant.auto_approve.undo", nil,
		pyjson.NewObject("record_id", rec.ID, "target_kind", rec.TargetKind, "target_ref", rec.TargetRef, "reason", reason))
	invalidateBoardCache()

	negText, negMatch := autoapprove.BuildNegativeRule(rec, reason)
	var demoted []string
	updated, err := svc.store.UpdateRecord(p.Path, recordID, func(st *autoapprove.State, r *autoapprove.Record) error {
		r.Status = autoapprove.StatusUndone
		r.UndoneAt = time.Now().UTC().Format(time.RFC3339)
		r.UndoReason = strings.TrimSpace(reason)
		st.Config.ConsecutiveAuto = 0

		// Demote (pause) any positive preference rules that contributed to this mistaken auto-approval.
		matchedSet := map[string]bool{}
		for _, id := range r.MatchedPrefIDs {
			matchedSet[id] = true
		}
		for i := range st.Preferences {
			if matchedSet[st.Preferences[i].ID] && st.Preferences[i].Polarity == autoapprove.PolarityPositive && st.Preferences[i].Enabled {
				st.Preferences[i].Enabled = false
				st.Preferences[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
				demoted = append(demoted, st.Preferences[i].ID)
			}
		}
		return nil
	})
	if err != nil {
		return rec, autoapprove.Preference{}, nil, err
	}

	negPref, _, err := svc.store.CreatePreference(p.Path, autoapprove.Preference{
		Polarity:  autoapprove.PolarityNegative,
		RuleText:  negText,
		SourceUID: rec.TargetRef,
		Match:     negMatch,
		Enabled:   true,
	})
	if err != nil {
		return updated, autoapprove.Preference{}, demoted, err
	}
	return updated, negPref, demoted, nil
}
