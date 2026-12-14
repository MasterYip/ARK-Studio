// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)


func (a *App) scheduleCooldownExecution(p *project.Project, recordID, ownerUser string, dur time.Duration) {
	svc := a.AutoApprove
	svc.mu.Lock()
	if svc.closed {
		svc.mu.Unlock()
		return
	}
	if old, ok := svc.timers[recordID]; ok && old.timer != nil {
		old.timer.Stop()
	}
	t := time.AfterFunc(dur, func() {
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
	svc.timers[recordID] = cooldownTimerEntry{
		timer:       t,
		projectPath: p.Path,
		ownerUser:   ownerUser,
	}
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

	if !st.EffectiveProjectPolicy().Enabled {
		return cancelWith("冷静期结束前项目管理员已禁用本项目自动审批，已自动中止。", nil)
	}

	ownerUser := a.defaultAutoApproveUser(rec.OwnerUser)
	pst := a.loadPersonalAutoApprove(ctx, ownerUser)

	// Re-check personal config mode right before executing!
	if pst.Config.Mode != autoapprove.ModeAuto {
		return cancelWith("冷静期结束前个人自动审批模式已变更，已自动中止。", nil)
	}
	if !a.userCanApproveInProject(ctx, p, ownerUser) {
		return cancelWith("冷静期结束前该账号已失去项目审批权限，已自动中止。", nil)
	}

	// Re-check live state, responsibility, allow-list, negative preferences & hard safety redlines!
	cand, waiting, err := a.buildAutoApproveCandidate(ctx, p, rec.TargetKind, rec.TargetRef, pst.Config)
	if err != nil {
		return rec, err
	}
	if !waiting {
		return cancelWith("", nil)
	}
	if ok, reason := a.userOwnsCandidate(ctx, p, cand, ownerUser, "", pst.Config); !ok {
		return cancelWith("冷静期结束前事项负责人已变更："+reason, nil)
	}
	if !autoapprove.KindAllowed(pst.Config, cand) {
		return cancelWith("冷静期结束前该审批类型已被个人策略关闭，已自动中止。", nil)
	}
	if matched, _, _ := autoapprove.MatchPreferences(cand, pst.Preferences, 6); len(matched) > 0 {
		for _, m := range matched {
			if m.Pref.Polarity == autoapprove.PolarityNegative {
				return cancelWith("冷静期结束前命中个人反向纠偏偏好，已自动中止。", nil)
			}
		}
	}
	if hits := autoapprove.CheckRedlines(cand); len(hits) > 0 {
		return cancelWith(fmt.Sprintf("冷静期结束前复核命中硬安全红线（%s），已自动中止。", strings.Join(hits, ", ")), hits)
	}

	execActor := autoapprove.ActorForUser(ownerUser)
	note := fmt.Sprintf("🤖 个人助手（%s）已自动处理（置信度 %d%%）：%s", ownerUser, rec.Confidence, rec.Rationale)
	switch rec.TargetKind {
	case "review_group":
		_, err = p.Store.DecideReviewGroup(ctx, rec.TargetRef,
			pyjson.NewObject("action", "accept", "note", note),
			execActor, execActor, store.Who{})
	case "decision":
		msg := note
		if rec.ChosenOption != "" {
			msg = fmt.Sprintf("选择推荐方案：%s\n\n%s", rec.ChosenOption, note)
		}
		if _, err = p.Store.AddComment(ctx, rec.TargetRef, msg, "decided", nil, execActor, execActor); err == nil {
			_, err = p.Store.UpdateUnit(ctx, rec.TargetRef, pyjson.NewObject("status", "done"), execActor, store.Who{})
		}
	default:
		nextStatus := "done"
		if rec.ReviewKind == "approval" {
			nextStatus = "active"
		}
		if _, err = p.Store.AddComment(ctx, rec.TargetRef, note, "accepted", nil, execActor, execActor); err == nil {
			_, err = p.Store.UpdateUnit(ctx, rec.TargetRef, pyjson.NewObject("status", nextStatus), execActor, store.Who{})
		}
	}
	if err != nil {
		return rec, err
	}
	_ = p.Store.LogActivity(ctx, execActor, "assistant.auto_approve", nil,
		pyjson.NewObject("record_id", rec.ID, "owner_user", ownerUser, "target_kind", rec.TargetKind,
			"target_ref", rec.TargetRef, "confidence", int64(rec.Confidence), "action", rec.Action,
			"chosen_option", rec.ChosenOption))
	invalidateBoardCache()

	_, _ = a.mutatePersonalAutoApprove(ctx, ownerUser, func(st *autoapprove.PersonalState) error {
		st.Config.ConsecutiveAuto++
		return nil
	})

	return svc.store.UpdateRecord(p.Path, recordID, func(_ *autoapprove.State, r *autoapprove.Record) error {
		if r.Status != autoapprove.StatusPendingCooldown {
			return fmt.Errorf("record is no longer pending cooldown (status=%s)", r.Status)
		}
		r.Status = autoapprove.StatusExecuted
		r.Actor = execActor
		r.ExecutedAt = time.Now().UTC().Format(time.RFC3339)
		return nil
	})
}

func (a *App) cancelAutoApproveRecord(ctx context.Context, p *project.Project, recordID, callerUser string) (autoapprove.Record, error) {
	svc := a.AutoApprove
	svc.stopTimer(recordID)
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	user := a.defaultAutoApproveUser(callerUser)
	rec, err := svc.store.UpdateRecord(p.Path, recordID, func(_ *autoapprove.State, r *autoapprove.Record) error {
		if r.OwnerUser != "" && user != "" && !strings.EqualFold(r.OwnerUser, user) {
			return fmt.Errorf("record belongs to %s", r.OwnerUser)
		}
		if r.Status != autoapprove.StatusPendingCooldown {
			return fmt.Errorf("record is not pending cooldown (status=%s)", r.Status)
		}
		r.Status = autoapprove.StatusCancelled
		r.CancelledAt = time.Now().UTC().Format(time.RFC3339)
		return nil
	})
	if err == nil && user != "" {
		a.resetUserConsecutiveAuto(ctx, user)
	}
	return rec, err
}

var errAutoApproveNoChange = errors.New("autoapprove: no change")

// reconcileUserConfigChange applies a personal config change (mode or
// allowed_kinds) across currentProjectDir and any projects with active
// cooldown timers owned by username. Lock order is strictly evalMu -> mu.
func (a *App) reconcileUserConfigChange(currentProjectDir, username string, cfg autoapprove.Config) int {
	svc := a.AutoApprove
	if svc == nil {
		return 0
	}
	user := a.defaultAutoApproveUser(username)
	if user == "" {
		return 0
	}
	cfg = autoapprove.NormalizeConfig(cfg)

	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()

	projectDirs := map[string]bool{}
	if currentProjectDir != "" {
		projectDirs[currentProjectDir] = true
	}
	svc.mu.Lock()
	for _, entry := range svc.timers {
		if strings.EqualFold(entry.ownerUser, user) && entry.projectPath != "" {
			projectDirs[entry.projectPath] = true
		}
	}
	svc.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339)
	var cancelledIDs []string
	changedCount := 0
	for dir := range projectDirs {
		var dirCancelled []string
		dirChanged := 0
		_, err := svc.store.Mutate(dir, func(st *autoapprove.State) error {
			kept := make([]autoapprove.Record, 0, len(st.Records))
			for _, r := range st.Records {
				owns := r.OwnerUser == "" || strings.EqualFold(r.OwnerUser, user)
				if !owns {
					kept = append(kept, r)
					continue
				}
				switch r.Status {
				case autoapprove.StatusPendingCooldown:
					if cfg.Mode != autoapprove.ModeAuto || !autoapprove.RecordKindAllowed(cfg, r) {
						r.Status = autoapprove.StatusCancelled
						r.CancelledAt = now
						r.UpdatedAt = now
						if cfg.Mode != autoapprove.ModeAuto {
							r.Rationale = "个人自动审批模式已关闭或切换，冷静期任务已自动取消。"
						} else {
							r.Rationale = "个人策略已关闭该审批类型，冷静期任务已自动取消。"
						}
						dirCancelled = append(dirCancelled, r.ID)
						dirChanged++
					}
					kept = append(kept, r)
				case autoapprove.StatusShadow:
					if cfg.Mode == autoapprove.ModeOff || !autoapprove.RecordKindAllowed(cfg, r) {
						dirChanged++
						continue
					}
					kept = append(kept, r)
				default:
					kept = append(kept, r)
				}
			}
			if dirChanged == 0 {
				return errAutoApproveNoChange
			}
			st.Records = kept
			return nil
		})
		if err == nil {
			cancelledIDs = append(cancelledIDs, dirCancelled...)
			changedCount += dirChanged
		}
	}
	for _, id := range cancelledIDs {
		svc.stopTimer(id)
	}
	if changedCount > 0 {
		invalidateBoardCache()
	}
	return changedCount
}

// cancelPendingCooldownsForUser stops all active cooldown timers owned by
// username across all projects (plus currentProjectDir if provided) when the
// user switches their personal mode away from ModeAuto.
func (a *App) cancelPendingCooldownsForUser(currentProjectDir, username string) int {
	return a.reconcileUserConfigChange(currentProjectDir, username, autoapprove.Config{
		Mode: autoapprove.ModeShadow,
		AllowedKinds: autoapprove.AllowedKinds{
			PlanApproval:        true,
			DecisionRecommended: true,
			DeliveryAcceptance:  true,
		},
	})
}

// cancelPendingCooldownsForProject stops all pending cooldown timers and marks
// pending cooldown records as cancelled when a project admin disables project policy.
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
				st.Records[i].Rationale = "项目管理员已禁用本项目自动审批，冷静期任务已自动取消。"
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
// comment waking the owning agent session, resets the user's consecutive_auto,
// records a personal negative preference correction, and demotes matching
// personal positive rules.
func (a *App) undoAutoApproveRecord(ctx context.Context, p *project.Project, recordID, reason, restoreStatus, humanActor, humanWriter string) (autoapprove.Record, autoapprove.Preference, []string, error) {
	svc := a.AutoApprove
	svc.evalMu.Lock()
	defer svc.evalMu.Unlock()
	rec, err := svc.store.GetRecord(p.Path, recordID)
	if err != nil {
		return autoapprove.Record{}, autoapprove.Preference{}, nil, err
	}
	ownerUser := a.defaultAutoApproveUser(humanActor)
	if rec.OwnerUser != "" && ownerUser != "" && !strings.EqualFold(rec.OwnerUser, ownerUser) {
		return rec, autoapprove.Preference{}, nil, fmt.Errorf("record belongs to %s", rec.OwnerUser)
	}
	if rec.Status != autoapprove.StatusExecuted {
		return rec, autoapprove.Preference{}, nil, fmt.Errorf("only executed records can be undone (status=%s)", rec.Status)
	}
	svc.stopDebounce(p.Path, ownerUser, rec.TargetRef)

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
		pyjson.NewObject("record_id", rec.ID, "owner_user", ownerUser, "target_kind", rec.TargetKind,
			"target_ref", rec.TargetRef, "reason", reason))
	invalidateBoardCache()

	updated, err := svc.store.UpdateRecord(p.Path, recordID, func(_ *autoapprove.State, r *autoapprove.Record) error {
		r.Status = autoapprove.StatusUndone
		r.UndoneAt = time.Now().UTC().Format(time.RFC3339)
		r.UndoReason = strings.TrimSpace(reason)
		return nil
	})
	if err != nil {
		return rec, autoapprove.Preference{}, nil, err
	}

	negText, negMatch := autoapprove.BuildNegativeRule(rec, reason)
	var demoted []string
	var negPref autoapprove.Preference
	prefOwner := ownerUser
	if prefOwner == "" {
		prefOwner = rec.OwnerUser
	}
	if _, merr := a.mutatePersonalAutoApprove(ctx, prefOwner, func(st *autoapprove.PersonalState) error {
		st.Config.ConsecutiveAuto = 0
		matchedSet := map[string]bool{}
		for _, id := range rec.MatchedPrefIDs {
			matchedSet[id] = true
		}
		for i := range st.Preferences {
			if matchedSet[st.Preferences[i].ID] && st.Preferences[i].Polarity == autoapprove.PolarityPositive && st.Preferences[i].Enabled {
				st.Preferences[i].Enabled = false
				st.Preferences[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
				demoted = append(demoted, st.Preferences[i].ID)
			}
		}
		negPref = autoapprove.AddPersonalPreference(st, autoapprove.Preference{
			Polarity:  autoapprove.PolarityNegative,
			RuleText:  negText,
			SourceUID: rec.TargetRef,
			Match:     negMatch,
			Enabled:   true,
		})
		return nil
	}); merr != nil {
		return updated, autoapprove.Preference{}, demoted, merr
	}
	return updated, negPref, demoted, nil
}
