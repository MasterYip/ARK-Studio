// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"flag"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const (
	autoApproveDebounce      = 120 * time.Millisecond
	personalAutoApproveScope = "auto_approve"
)

type cooldownTimerEntry struct {
	timer       *time.Timer
	projectPath string
	ownerUser   string
}

type autoApproveTargetUser struct {
	Username         string
	ExplicitAssignee bool
}

// autoApproveService coordinates per-user personal auto-approval settings &
// preferences (T-0663), per-project team policy & audit records, async
// debounced evaluations triggered immediately on approval-item creation,
// D-0423 Option A cooldown timers, execution, and one-click undo.
type autoApproveService struct {
	store *autoapprove.Store

	personalMu    sync.Mutex
	localPersonal map[string]autoapprove.PersonalState // fallback when Org has no user row (e.g. local mode)

	evalMu     sync.Mutex // serializes evaluate/execute/undo per server to prevent debounce-vs-undo races
	mu         sync.Mutex
	timers     map[string]cooldownTimerEntry // recordID -> cooldown timer + metadata
	debounce   map[string]*time.Timer        // projectPath\nownerUser\ntargetRef -> eval debounce timer
	closed     bool
	runner     autoapprove.LLMRunner // optional override for tests
	cooldownFn func(sec int) time.Duration
}

func newAutoApproveService() *autoApproveService {
	return &autoApproveService{
		store:         autoapprove.NewStore(),
		localPersonal: map[string]autoapprove.PersonalState{},
		timers:        map[string]cooldownTimerEntry{},
		debounce:      map[string]*time.Timer{},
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
	for id, entry := range s.timers {
		if entry.timer != nil {
			entry.timer.Stop()
		}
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

func (s *autoApproveService) stopTimer(recordID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.timers[recordID]; ok {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		delete(s.timers, recordID)
	}
}

func (s *autoApproveService) stopDebounce(projectDir, ownerUser, targetRef string) {
	if s == nil || projectDir == "" || targetRef == "" {
		return
	}
	key := projectDir + "\n" + strings.ToLower(strings.TrimSpace(ownerUser)) + "\n" + targetRef
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.debounce[key]; ok {
		t.Stop()
		delete(s.debounce, key)
	}
}

// liveReviewKindForUnit returns the unit's current review stage ("decision",
// "approval", or "acceptance"), or "" when it is no longer waiting for review.
func liveReviewKindForUnit(ctx context.Context, p *project.Project, unit *pyjson.Object) string {
	if p == nil || unit == nil {
		return ""
	}
	uid := optStr(unit, "uid")
	status := strings.ToLower(optStr(unit, "status"))
	typ := strings.ToLower(optStr(unit, "type"))
	if typ == "decision" && !store.IsClosedStatus(status) {
		return "decision"
	}
	if status != "review" {
		return ""
	}
	rk := optStr(unit, "review_kind")
	if info, err := p.Store.ReviewInfo(ctx, uid); err == nil && info != nil {
		if v := optStr(info, "review_kind"); v != "" {
			rk = v
		} else if rounds, ok := info.Value("rounds").([]any); ok && len(rounds) > 0 {
			if last, ok := rounds[len(rounds)-1].(*pyjson.Object); ok {
				rk = optStr(last, "review_kind")
			}
		}
	}
	return autoapprove.EffectiveReviewKind(autoapprove.Candidate{
		TargetKind: "unit",
		UnitType:   typ,
		ReviewKind: rk,
	})
}

// clearStaleAutoApprovalForTarget clears stale shadow records and cancels
// pending cooldown timers for targetRef that no longer match allowedKind
// ("" clears every active shadow/cooldown record for targetRef) (T-1060).
func (a *App) clearStaleAutoApprovalForTarget(p *project.Project, targetRef, allowedKind string) {
	if a == nil || a.AutoApprove == nil || p == nil || strings.TrimSpace(targetRef) == "" {
		return
	}
	cancelled, err := a.AutoApprove.store.ClearStaleActiveRecords(p.Path, targetRef, allowedKind)
	if err != nil || len(cancelled) == 0 {
		return
	}
	a.AutoApprove.mu.Lock()
	for _, id := range cancelled {
		if entry, ok := a.AutoApprove.timers[id]; ok {
			entry.timer.Stop()
			delete(a.AutoApprove.timers, id)
		}
	}
	a.AutoApprove.mu.Unlock()
}

// shadowRecordMatchesLiveTarget prevents stale shadow records from prior
// review stages (e.g. plan-approval redlines leaking onto acceptance cards)
// from being surfaced by GET /api/auto-approval/records (T-1060).
func (a *App) shadowRecordMatchesLiveTarget(ctx context.Context, p *project.Project, r autoapprove.Record) bool {
	if r.Status != autoapprove.StatusShadow {
		return true
	}
	if p == nil || p.Store == nil || strings.TrimSpace(r.TargetRef) == "" {
		return false
	}
	recKind := autoapprove.EffectiveReviewKind(autoapprove.Candidate{
		TargetKind: r.TargetKind,
		UnitType:   r.UnitType,
		ReviewKind: r.ReviewKind,
	})
	if strings.EqualFold(r.TargetKind, "review_group") || strings.EqualFold(r.UnitType, "review_group") {
		g, err := p.Store.ReviewGroup(ctx, r.TargetRef)
		if err != nil || g == nil || strings.ToLower(optStr(g, "status")) != "review" {
			return false
		}
		liveKind := autoapprove.EffectiveReviewKind(autoapprove.Candidate{
			TargetKind: "review_group",
			UnitType:   "review_group",
			ReviewKind: optStr(g, "review_kind"),
		})
		return liveKind == recKind
	}
	u, err := p.Store.GetUnit(ctx, r.TargetRef)
	if err != nil || u == nil {
		return false
	}
	liveKind := liveReviewKindForUnit(ctx, p, u)
	return liveKind != "" && liveKind == recKind
}

// into review/open decision, or has its assignee updated while pending.
func (a *App) onUnitNeedsReview(p *project.Project, unit *pyjson.Object, submitterActor string) {
	if a == nil || a.AutoApprove == nil || p == nil || unit == nil {
		return
	}
	if unitRoadmapProposal(unit) != nil {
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
		a.clearStaleAutoApprovalForTarget(p, uid, "")
		return
	}
	liveKind := liveReviewKindForUnit(context.Background(), p, unit)
	a.clearStaleAutoApprovalForTarget(p, uid, liveKind)
	assignee := optStr(unit, "assignee")
	a.scheduleAutoApproveEvalForTargets(p, targetKind, uid, assignee, submitterActor)
}

// onReviewGroupSubmitted schedules immediate async debounced personal
// auto-approval evaluation when a review group is created or resubmitted.
func (a *App) onReviewGroupSubmitted(p *project.Project, group *pyjson.Object, submitterActor string) {
	if a == nil || a.AutoApprove == nil || p == nil || group == nil {
		return
	}
	ref := optStr(group, "id")
	if strings.ToLower(optStr(group, "status")) != "review" {
		a.clearStaleAutoApprovalForTarget(p, ref, "")
		return
	}
	liveKind := autoapprove.EffectiveReviewKind(autoapprove.Candidate{
		TargetKind: "review_group",
		UnitType:   "review_group",
		ReviewKind: optStr(group, "review_kind"),
	})
	a.clearStaleAutoApprovalForTarget(p, ref, liveKind)
	if ref == "" {
		return
	}
	a.scheduleAutoApproveEvalForTargets(p, "review_group", ref, "", submitterActor)
}

func (a *App) scheduleAutoApproveEvalForTargets(p *project.Project, targetKind, targetRef, hintAssignee, submitterActor string) {
	svc := a.AutoApprove
	if svc == nil || p == nil || targetRef == "" {
		return
	}
	if !svc.store.ProjectEnabled(p.Path) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Resolve candidate metadata & assignee accurately for units, decisions,
	// and review groups so kind allow-list and responsibility checks use live state.
	cand := autoapprove.Candidate{
		TargetKind: targetKind,
		TargetRef:  targetRef,
		Assignee:   hintAssignee,
	}
	if built, waiting, err := a.buildAutoApproveCandidate(ctx, p, targetKind, targetRef, autoapprove.DefaultConfig()); err == nil {
		if !waiting {
			return
		}
		cand = built
		if cand.Assignee == "" && hintAssignee != "" {
			cand.Assignee = hintAssignee
		}
	}
	targets := a.responsibleUsersForCandidate(cand, submitterActor)
	for _, tgt := range targets {
		pst := a.loadPersonalAutoApprove(ctx, tgt.Username)
		if pst.Config.Mode == autoapprove.ModeOff {
			continue
		}
		if !autoapprove.KindAllowed(pst.Config, cand) {
			continue
		}
		if !tgt.ExplicitAssignee && pst.Config.ScopeMode == autoapprove.ScopeAssignedOnly {
			continue
		}
		if !a.userCanApproveInProject(ctx, p, tgt.Username) {
			continue
		}
		a.scheduleAutoApproveEval(p, targetKind, targetRef, tgt.Username, submitterActor)
	}
}

func (a *App) scheduleAutoApproveEval(p *project.Project, targetKind, targetRef, targetUser, submitterActor string) {
	svc := a.AutoApprove
	if svc == nil || p == nil || targetRef == "" || targetUser == "" {
		return
	}
	key := p.Path + "\n" + strings.ToLower(strings.TrimSpace(targetUser)) + "\n" + targetRef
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
		_, _ = a.evaluateAutoApproveTarget(ctx, p, targetKind, targetRef, targetUser, submitterActor, false)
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
	assignee := optStr(u, "assignee")
	reviewKind := ""
	reviewNote := ""
	actor := optStr(u, "created_by")
	if isDecision {
		reviewKind = "decision"
	} else {
		if info, err := p.Store.ReviewInfo(ctx, uid); err == nil && info != nil {
			reviewKind = optStr(info, "review_kind")
			reviewNote = optStr(info, "review_note")
			if rounds, ok := info.Value("rounds").([]any); ok && len(rounds) > 0 {
				if last, ok := rounds[len(rounds)-1].(*pyjson.Object); ok {
					if ob := optStr(last, "opened_by"); ob != "" {
						actor = ob
					}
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
		Assignee:           assignee,
		Actor:              actor,
		HasFailedClaims:    hasFailedClaims,
		HasUnresolvedHuman: hasUnresolved,
		IsRoadmapProposal:  unitRoadmapProposal(u) != nil,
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
				auth := strings.ToLower(optStr(cm, "author"))
				if !pyjson.Truthy(cm.Value("resolved")) && !strings.HasPrefix(auth, "agent:") && !autoapprove.IsAssistantActor(auth) {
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
	assignees := map[string]string{}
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
				if ua := normalizeHumanUser(optStr(u, "assignee")); ua != "" {
					assignees[strings.ToLower(ua)] = ua
				}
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
	groupAssignee := ""
	if len(assignees) == 1 {
		for _, v := range assignees {
			groupAssignee = v
		}
	} else if len(assignees) > 1 {
		groupAssignee = "__multi__"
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
		Assignee:           groupAssignee,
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
		if strings.HasPrefix(author, "agent:") || autoapprove.IsAssistantActor(author) {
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

// evaluateAutoApproveTarget runs redlines + personal preferences + personal
// Assistant LLM/heuristic for targetUser and either records a shadow suggestion,
// schedules a cooldown timer, or executes immediately.
func (a *App) evaluateAutoApproveTarget(ctx context.Context, p *project.Project, targetKind, targetRef, targetUser, submitterActor string, force bool) (*autoapprove.Record, error) {
	svc := a.AutoApprove
	if svc == nil || p == nil {
		return nil, nil
	}
	user := a.defaultAutoApproveUser(targetUser)
	if user == "" {
		return nil, nil
	}
	svc.stopDebounce(p.Path, user, targetRef)
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()

	if !svc.store.ProjectEnabled(p.Path) {
		return nil, nil
	}
	pst := a.loadPersonalAutoApprove(ctx, user)
	if pst.Config.Mode == autoapprove.ModeOff && !force {
		return nil, nil
	}
	cand, waiting, err := a.buildAutoApproveCandidate(ctx, p, targetKind, targetRef, pst.Config)
	if err != nil || !waiting {
		return nil, err
	}
	// Strictly verify targetUser is responsible for this approval item!
	effSubmitter := submitterActor
	if effSubmitter == "" {
		effSubmitter = cand.Actor
	}
	if ok, _ := a.userOwnsCandidate(ctx, p, cand, user, effSubmitter, pst.Config); !ok {
		return nil, nil
	}
	if !autoapprove.KindAllowed(pst.Config, cand) {
		return nil, nil
	}

	runner := svc.getRunner()
	var llmCfg *pyjson.Object
	if runner == nil && flag.Lookup("test.v") == nil {
		llmCfg, _ = a.personalAutoApproveModelConfig(ctx, user)
		if llmCfg != nil && pyjson.Truthy(llmCfg.Value("api_key")) {
			runner = chat.CompleteJSON
		}
	}

	res := autoapprove.Evaluate(ctx, pst.Config, cand, pst.Preferences, llmCfg, runner)
	if len(res.MatchedPrefIDs) > 0 {
		_, _ = a.mutatePersonalAutoApprove(ctx, user, func(st *autoapprove.PersonalState) error {
			autoapprove.IncrementPersonalPreferenceHits(st, res.MatchedPrefIDs)
			return nil
		})
	}

	effMode := pst.Config.Mode
	if effMode == autoapprove.ModeOff {
		effMode = autoapprove.ModeShadow
	}

	rec := autoapprove.Record{
		OwnerUser:      user,
		ProjectID:      p.ID(),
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
		Actor:          autoapprove.ActorForUser(user),
		Status:         autoapprove.StatusShadow,
	}

	shouldAct := effMode == autoapprove.ModeAuto &&
		res.Decision == autoapprove.DecisionAutoAct &&
		res.Confidence >= pst.Config.Threshold &&
		len(res.RedlineHits) == 0

	if !shouldAct {
		saved, err := svc.store.UpsertRecord(p.Path, rec)
		if err != nil {
			return nil, err
		}
		invalidateBoardCache()
		return &saved, nil
	}

	if pst.Config.CooldownSec > 0 {
		dur := svc.cooldownDuration(pst.Config.CooldownSec)
		rec.Status = autoapprove.StatusPendingCooldown
		rec.ExecuteAt = time.Now().UTC().Add(dur).Format(time.RFC3339)
		saved, err := svc.store.UpsertRecord(p.Path, rec)
		if err != nil {
			return nil, err
		}
		a.scheduleCooldownExecution(p, saved.ID, user, dur)
		invalidateBoardCache()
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
