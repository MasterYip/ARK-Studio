// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"fmt"
	"strings"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
)

// normalizeHumanUser extracts a human username from an actor/assignee string.
// Returns "" for non-human actors (agent:, assistant:, schedule:, inbox:, etc.).
func normalizeHumanUser(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "human:") {
		s = strings.TrimSpace(s[len("human:"):])
		lower = strings.ToLower(s)
	}
	for _, prefix := range []string{"agent:", "assistant:", "schedule:", "inbox:", "system:", "worker:"} {
		if strings.HasPrefix(lower, prefix) {
			return ""
		}
	}
	if s == "__multi__" {
		return ""
	}
	return s
}

func (a *App) defaultAutoApproveUser(raw string) string {
	if u := normalizeHumanUser(raw); u != "" {
		return u
	}
	if a != nil && a.Auth() == nil {
		return org.LocalUsername
	}
	return ""
}

// resolveSubmitterHuman extracts the human owner behind a submitter actor
// (human username, "human:x", or an agent session "agent:s_..." / "s_...").
func (a *App) resolveSubmitterHuman(submitter string) string {
	if u := normalizeHumanUser(submitter); u != "" {
		return u
	}
	s := strings.TrimSpace(submitter)
	lower := strings.ToLower(s)
	sid := ""
	if strings.HasPrefix(lower, "agent:") {
		sid = strings.TrimSpace(s[len("agent:"):])
	} else if strings.HasPrefix(lower, "s_") {
		sid = s
	}
	if sid != "" && a != nil && a.Sessions != nil {
		if sess, err := a.Sessions.Get(sid); err == nil && sess != nil && sess.Meta != nil {
			if owner := normalizeHumanUser(pyjson.Str(sess.Meta.Value("owner"))); owner != "" {
				return owner
			}
		}
	}
	return ""
}

// loadPersonalAutoApprove loads username's personal auto-approval policy and
// preference memory from org.sqlite3 (with in-memory local fallback).
func (a *App) loadPersonalAutoApprove(ctx context.Context, username string) autoapprove.PersonalState {
	svc := a.AutoApprove
	if svc == nil {
		return autoapprove.DefaultPersonalState()
	}
	user := a.defaultAutoApproveUser(username)
	if user == "" {
		return autoapprove.DefaultPersonalState()
	}
	svc.personalMu.Lock()
	defer svc.personalMu.Unlock()
	return a.loadPersonalAutoApproveLocked(ctx, user)
}

func (a *App) loadPersonalAutoApproveLocked(ctx context.Context, user string) autoapprove.PersonalState {
	svc := a.AutoApprove
	key := strings.ToLower(user)
	if a != nil && a.Org != nil {
		if raw, found, err := a.Org.LoadPersonalScopeJSON(ctx, user, personalAutoApproveScope); err == nil && found {
			if st, derr := autoapprove.DecodePersonalState(raw); derr == nil {
				return st
			}
		}
	}
	if cached, ok := svc.localPersonal[key]; ok {
		cached.Config = autoapprove.NormalizeConfig(cached.Config)
		prefs := make([]autoapprove.Preference, len(cached.Preferences))
		copy(prefs, cached.Preferences)
		cached.Preferences = prefs
		return cached
	}
	return autoapprove.DefaultPersonalState()
}

func (a *App) mutatePersonalAutoApprove(ctx context.Context, username string, fn func(*autoapprove.PersonalState) error) (autoapprove.PersonalState, error) {
	svc := a.AutoApprove
	if svc == nil {
		return autoapprove.DefaultPersonalState(), nil
	}
	user := a.defaultAutoApproveUser(username)
	if user == "" {
		return autoapprove.DefaultPersonalState(), fmt.Errorf("auto-approval requires a user account")
	}
	svc.personalMu.Lock()
	defer svc.personalMu.Unlock()

	st := a.loadPersonalAutoApproveLocked(ctx, user)
	if err := fn(&st); err != nil {
		return st, err
	}
	st.Config = autoapprove.NormalizeConfig(st.Config)
	if st.Preferences == nil {
		st.Preferences = []autoapprove.Preference{}
	}
	encoded, err := autoapprove.EncodePersonalState(st)
	if err != nil {
		return st, err
	}
	savedToOrg := false
	if a != nil && a.Org != nil {
		if serr := a.Org.SavePersonalScopeJSON(ctx, user, personalAutoApproveScope, encoded); serr == nil {
			savedToOrg = true
		}
	}
	if !savedToOrg {
		cp := st
		cp.Preferences = append([]autoapprove.Preference(nil), st.Preferences...)
		svc.localPersonal[strings.ToLower(user)] = cp
	}
	return st, nil
}

// resetUserConsecutiveAuto resets username's anti-runaway counter when they
// manually review, decide, or override an item.
func (a *App) resetUserConsecutiveAuto(ctx context.Context, username string) {
	if a == nil || a.AutoApprove == nil {
		return
	}
	user := a.defaultAutoApproveUser(username)
	if user == "" {
		return
	}
	_, _ = a.mutatePersonalAutoApprove(ctx, user, func(st *autoapprove.PersonalState) error {
		st.Config.ConsecutiveAuto = 0
		return nil
	})
}

// personalAutoApproveModelConfig resolves strictly username's personal Assistant
// (never the project assistant: summary is nil, matching inbox_triage.go).
// Returns (resolvedCfg, publicInfo).
func (a *App) personalAutoApproveModelConfig(ctx context.Context, username string) (*pyjson.Object, *pyjson.Object) {
	info := pyjson.NewObject(
		"ready", false,
		"model", "",
		"source", "none",
		"personal_configured", false,
	)
	global, err := assistcfg.Load()
	if err != nil || global == nil {
		global = pyjson.NewObject()
	}
	var cfg *pyjson.Object
	user := a.defaultAutoApproveUser(username)
	if a != nil && a.Org != nil && user != "" {
		if resolved, rerr := a.Org.ResolveAssistant(ctx, nil, user, global); rerr == nil && resolved != nil {
			cfg = resolved
		}
	}
	if cfg == nil && pyjson.Truthy(global.Value("api_key")) {
		cfg = global
	}
	if cfg == nil {
		return nil, info
	}
	hasKey := pyjson.Truthy(cfg.Value("api_key"))
	keySource := "none"
	if sources, ok := cfg.Value("sources").(*pyjson.Object); ok && sources != nil {
		keySource = optStr(sources, "api_key")
	} else if hasKey {
		keySource = "global"
	}
	info.Set("ready", hasKey)
	info.Set("model", optStr(cfg, "model"))
	info.Set("source", keySource)
	info.Set("personal_configured", pyjson.Truthy(cfg.Value("personal_configured")))
	if !hasKey {
		return nil, info
	}
	return cfg, info
}

func (a *App) userCanApproveInProject(ctx context.Context, p *project.Project, username string) bool {
	if a == nil || p == nil {
		return false
	}
	if a.Auth() == nil {
		return true
	}
	user := normalizeHumanUser(username)
	if user == "" || a.Org == nil {
		return false
	}
	caps, err := a.Org.ProjectCapabilities(ctx, user, p.ID())
	if err != nil {
		return false
	}
	return caps.Has(org.CapEditGraph)
}

// responsibleUsersForCandidate determines which user(s) own reviewing cand:
//  1. Explicit assignee -> strictly ONLY that assignee.
//  2. Multi-assignee review group ("__multi__") -> none (escalate to humans).
//  3. Unassigned -> human owner of submitterActor (if any), else LocalUsername
//     in single-user local mode.
func (a *App) responsibleUsersForCandidate(cand autoapprove.Candidate, submitterActor string) []autoApproveTargetUser {
	if strings.TrimSpace(cand.Assignee) == "__multi__" {
		return nil
	}
	if explicit := normalizeHumanUser(cand.Assignee); explicit != "" {
		return []autoApproveTargetUser{{Username: explicit, ExplicitAssignee: true}}
	}
	if owner := a.resolveSubmitterHuman(submitterActor); owner != "" {
		return []autoApproveTargetUser{{Username: owner, ExplicitAssignee: false}}
	}
	if a != nil && a.Auth() == nil {
		return []autoApproveTargetUser{{Username: org.LocalUsername, ExplicitAssignee: false}}
	}
	return nil
}

func (a *App) userOwnsCandidate(ctx context.Context, p *project.Project, cand autoapprove.Candidate, username, submitterActor string, cfg autoapprove.Config) (bool, string) {
	user := a.defaultAutoApproveUser(username)
	if user == "" {
		return false, "未识别到当前审批人账号。"
	}
	if !a.userCanApproveInProject(ctx, p, user) {
		return false, "当前账号在该项目缺少审批权限。"
	}
	if strings.TrimSpace(cand.Assignee) == "__multi__" {
		return false, "该审阅组包含多名不同负责人的成员，保留人工审批。"
	}
	if explicit := normalizeHumanUser(cand.Assignee); explicit != "" {
		if !strings.EqualFold(explicit, user) {
			return false, fmt.Sprintf("该待审批项已指派给 %s，仅由其本人助手处理。", explicit)
		}
		return true, ""
	}
	// Unassigned item:
	if cfg.ScopeMode == autoapprove.ScopeAssignedOnly {
		return false, "个人自动审批范围设为「仅明确指派给我」，跳过未指派事项。"
	}
	if submitter := a.resolveSubmitterHuman(submitterActor); submitter != "" && !strings.EqualFold(submitter, user) {
		return false, fmt.Sprintf("该未指派事项由 %s 的工作流提交，跳过他人自动审批。", submitter)
	}
	return true, ""
}

// onUnitNeedsReview schedules immediate async debounced personal auto-approval
// evaluation whenever a unit/decision is created into pending approval, transitions
