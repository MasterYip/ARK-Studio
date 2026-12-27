// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Assistant Auto-Approval & Bidirectional Preference Learning routes (Go only,
// T-0598 / D-0423 Option A + T-0663 Personal AI Agent Settings):
//
// Personal scope (works with or without an open project):
//   GET    /api/auto-approval/config
//   PATCH  /api/auto-approval/config
//   GET    /api/auto-approval/preferences
//   POST   /api/auto-approval/preferences
//   PATCH  /api/auto-approval/preferences/{id}
//   DELETE /api/auto-approval/preferences/{id}
//
// Project scope (bound to current project):
//   GET    /api/auto-approval/project-policy
//   PATCH  /api/auto-approval/project-policy
//   POST   /api/auto-approval/preferences/suggest
//   GET    /api/auto-approval/records
//   POST   /api/auto-approval/evaluate
//   POST   /api/auto-approval/records/{id}/cancel
//   POST   /api/auto-approval/records/{id}/undo

import (
	"encoding/json"
	"errors"
	"strings"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

const (
	autoApprovalConfigPath        = "/api/auto-approval/config"
	autoApprovalProjectPolicyPath = "/api/auto-approval/project-policy"
	autoApprovalPrefsPath         = "/api/auto-approval/preferences"
	autoApprovalPrefSuggestPath   = "/api/auto-approval/preferences/suggest"
	autoApprovalRecordsPath       = "/api/auto-approval/records"
	autoApprovalEvaluatePath      = "/api/auto-approval/evaluate"
)

var (
	reAutoApprovalPref         = pyRe(`^/api/auto-approval/preferences/([^/]+)$`, false)
	reAutoApprovalRecordCancel = pyRe(`^/api/auto-approval/records/([^/]+)/cancel$`, false)
	reAutoApprovalRecordUndo   = pyRe(`^/api/auto-approval/records/([^/]+)/undo$`, false)
)

var autoApprovalRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + autoApprovalConfigPath, "GET,HEAD,PATCH"},
	{"goonly:exact:" + autoApprovalProjectPolicyPath, "GET,HEAD,PATCH"},
	{"goonly:exact:" + autoApprovalPrefsPath, "GET,HEAD,POST"},
	{"goonly:exact:" + autoApprovalPrefSuggestPath, "POST"},
	{`goonly:regex:^/api/auto-approval/preferences/([^/]+)$`, "PATCH,DELETE"},
	{"goonly:exact:" + autoApprovalRecordsPath, "GET,HEAD"},
	{"goonly:exact:" + autoApprovalEvaluatePath, "POST"},
	{`goonly:regex:^/api/auto-approval/records/([^/]+)/cancel$`, "POST"},
	{`goonly:regex:^/api/auto-approval/records/([^/]+)/undo$`, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, autoApprovalRoutesGoOnly...) }

// isPersonalAutoApprovalPath reports whether path operates on the caller's own
// personal auto-approval settings (valid even when no project is open).
func isPersonalAutoApprovalPath(path string) bool {
	return path == autoApprovalConfigPath || path == autoApprovalPrefsPath || reAutoApprovalPref.MatchString(path)
}

func isAutoApprovalGetPath(path string) bool {
	return path == autoApprovalConfigPath ||
		path == autoApprovalProjectPolicyPath ||
		path == autoApprovalPrefsPath ||
		path == autoApprovalRecordsPath
}

func isAutoApprovalPostPath(path string) bool {
	return path == autoApprovalPrefsPath ||
		path == autoApprovalPrefSuggestPath ||
		path == autoApprovalEvaluatePath ||
		reAutoApprovalRecordCancel.MatchString(path) ||
		reAutoApprovalRecordUndo.MatchString(path)
}

func isAutoApprovalPatchPath(path string) bool {
	return path == autoApprovalConfigPath ||
		path == autoApprovalProjectPolicyPath ||
		reAutoApprovalPref.MatchString(path)
}

func isAutoApprovalDeletePath(path string) bool {
	return reAutoApprovalPref.MatchString(path)
}

func toPyJSON(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	out, err := pyjson.Loads(string(raw))
	if err != nil {
		return nil
	}
	return out
}

func (c *reqCtx) personalAutoApproveUser() (string, error) {
	if c.app.Auth() != nil {
		user := normalizeHumanUser(c.actor())
		if user == "" {
			return "", apiErr(401, "Sign in required", "AUTH_REQUIRED")
		}
		return user, nil
	}
	return c.app.defaultAutoApproveUser(c.actor()), nil
}

func (c *reqCtx) canEditPersonalAutoApproval() bool {
	if c.mobileSession != nil && strings.EqualFold(strings.TrimSpace(c.mobileSession.Permission), "read_only") {
		return false
	}
	if c.token != nil && c.tokenBelow("write") {
		return false
	}
	if c.app.Auth() != nil && normalizeHumanUser(c.actor()) == "" {
		return false
	}
	return true
}

func (c *reqCtx) requirePersonalAutoApprovalWrite() (string, error) {
	user, err := c.personalAutoApproveUser()
	if err != nil {
		return "", err
	}
	if !c.canEditPersonalAutoApproval() {
		return "", apiErr(403, "Read-only session cannot change personal auto-approval settings", codeCapabilityForbidden)
	}
	return user, nil
}

func (c *reqCtx) optionalCurrentProject() *project.Project {
	if c.routeProject != nil {
		return c.routeProject
	}
	p, err := c.currentProject()
	if err != nil || p == nil {
		return nil
	}
	if c.app.Auth() != nil {
		if _, err := c.require("read"); err != nil {
			return nil
		}
	}
	return p
}

func (c *reqCtx) autoApprovalGet(path string) error {
	switch path {
	case autoApprovalConfigPath:
		user, err := c.personalAutoApproveUser()
		if err != nil {
			return err
		}
		pst := c.app.loadPersonalAutoApprove(c.ctx, user)
		_, assistantInfo := c.app.personalAutoApproveModelConfig(c.ctx, user)
		projPolicy := autoapprove.DefaultProjectPolicy()
		canEditProject := false
		if p := c.optionalCurrentProject(); p != nil {
			projPolicy.Enabled = c.app.AutoApprove.store.ProjectEnabled(p.Path)
			canEditProject = c.requireAutoApprovalConfigEdit(p) == nil
		}
		c.ok(pyjson.NewObject(
			"scope", "personal",
			"owner_user", user,
			"config", toPyJSON(pst.Config),
			"redlines", toPyJSON(autoapprove.RedlineCatalog()),
			"can_edit", c.canEditPersonalAutoApproval(),
			"assistant", assistantInfo,
			"project_policy", pyjson.NewObject(
				"enabled", projPolicy.Enabled,
				"can_edit", canEditProject,
			),
		))
		return nil

	case autoApprovalProjectPolicyPath:
		p, err := c.require("read")
		if err != nil {
			return err
		}
		pol := autoapprove.ProjectPolicy{Enabled: c.app.AutoApprove.store.ProjectEnabled(p.Path)}
		c.ok(pyjson.NewObject(
			"project_policy", toPyJSON(pol),
			"can_edit", c.requireAutoApprovalConfigEdit(p) == nil,
		))
		return nil

	case autoApprovalPrefsPath:
		user, err := c.personalAutoApproveUser()
		if err != nil {
			return err
		}
		pst := c.app.loadPersonalAutoApprove(c.ctx, user)
		c.ok(pyjson.NewObject(
			"scope", "personal",
			"owner_user", user,
			"preferences", toPyJSON(pst.Preferences),
		))
		return nil

	case autoApprovalRecordsPath:
		p, err := c.require("read")
		if err != nil {
			return err
		}
		user, err := c.personalAutoApproveUser()
		if err != nil {
			return err
		}
		pst := c.app.loadPersonalAutoApprove(c.ctx, user)
		st, err := c.app.AutoApprove.store.Load(p.Path)
		if err != nil {
			return err
		}
		projPolicy := st.EffectiveProjectPolicy()
		limit := int(c.qInt("limit", 80, 1, 200))
		statusFilter := strings.ToLower(strings.TrimSpace(c.query.First("status", "")))
		filtered := make([]autoapprove.Record, 0, len(st.Records))
		for _, r := range st.Records {
			// Isolate records to the current user (legacy records with empty OwnerUser remain readable).
			if r.OwnerUser != "" && !strings.EqualFold(r.OwnerUser, user) {
				continue
			}
			if !autoapprove.IsShadowRecordActive(pst.Config, projPolicy, r) {
				continue
			}
			if !c.app.shadowRecordMatchesLiveTarget(c.ctx, p, r) {
				continue
			}
			if statusFilter != "" && strings.ToLower(r.Status) != statusFilter {
				continue
			}
			filtered = append(filtered, r)
			if len(filtered) >= limit {
				break
			}
		}
		c.ok(pyjson.NewObject(
			"owner_user", user,
			"records", toPyJSON(filtered),
			"config", toPyJSON(pst.Config),
			"project_policy", toPyJSON(projPolicy),
		))
		return nil
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func (c *reqCtx) autoApprovalPatch(path string) error {
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}

	if path == autoApprovalConfigPath {
		user, err := c.requirePersonalAutoApprovalWrite()
		if err != nil {
			return err
		}
		pst, err := c.app.mutatePersonalAutoApprove(c.ctx, user, func(st *autoapprove.PersonalState) error {
			cfg := &st.Config
			if v, ok := body.Get("mode"); ok && v != nil {
				cfg.Mode = pyjson.Str(v)
			}
			if v, ok := body.Get("threshold"); ok && v != nil {
				if n, ok := asInt(v); ok {
					cfg.Threshold = n
				}
			}
			if v, ok := body.Get("cooldown_sec"); ok && v != nil {
				if n, ok := asInt(v); ok {
					cfg.CooldownSec = n
				}
			}
			if v, ok := body.Get("max_consecutive_auto"); ok && v != nil {
				if n, ok := asInt(v); ok {
					cfg.MaxConsecutiveAuto = n
				}
			}
			if v, ok := body.Get("scope_mode"); ok && v != nil {
				cfg.ScopeMode = pyjson.Str(v)
			}
			if v, ok := body.Get("allowed_kinds"); ok {
				if obj, ok := v.(*pyjson.Object); ok {
					if x, has := obj.Get("plan_approval"); has {
						cfg.AllowedKinds.PlanApproval = pyjson.Truthy(x)
					}
					if x, has := obj.Get("decision_recommended"); has {
						cfg.AllowedKinds.DecisionRecommended = pyjson.Truthy(x)
					}
					if x, has := obj.Get("delivery_acceptance"); has {
						cfg.AllowedKinds.DeliveryAcceptance = pyjson.Truthy(x)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		curProjPath := ""
		if p := c.optionalCurrentProject(); p != nil {
			curProjPath = p.Path
			_ = p.Store.LogActivity(c.ctx, c.writeActor(), "assistant.auto_approve.config", nil,
				pyjson.NewObject("owner_user", user, "mode", pst.Config.Mode, "threshold", int64(pst.Config.Threshold),
					"cooldown_sec", int64(pst.Config.CooldownSec), "scope_mode", pst.Config.ScopeMode))
		}
		c.app.reconcileUserConfigChange(curProjPath, user, pst.Config)
		_, assistantInfo := c.app.personalAutoApproveModelConfig(c.ctx, user)
		c.ok(pyjson.NewObject(
			"scope", "personal",
			"owner_user", user,
			"config", toPyJSON(pst.Config),
			"assistant", assistantInfo,
		))
		return nil
	}

	if path == autoApprovalProjectPolicyPath {
		p := c.routeProject
		if p == nil {
			var err error
			if p, err = c.require("write"); err != nil {
				return err
			}
		}
		if err := c.requireAutoApprovalConfigEdit(p); err != nil {
			return err
		}
		enabled := true
		if v, ok := body.Get("enabled"); ok && v != nil {
			enabled = pyjson.Truthy(v)
		}
		pol, err := c.app.AutoApprove.store.SetProjectEnabled(p.Path, enabled)
		if err != nil {
			return err
		}
		if !pol.Enabled {
			c.app.cancelPendingCooldownsForProject(p.Path)
		}
		_ = p.Store.LogActivity(c.ctx, c.writeActor(), "assistant.auto_approve.project_policy", nil,
			pyjson.NewObject("enabled", pol.Enabled))
		c.ok(pyjson.NewObject("project_policy", toPyJSON(pol)))
		return nil
	}

	if m := reAutoApprovalPref.FindStringSubmatch(path); m != nil {
		user, err := c.requirePersonalAutoApprovalWrite()
		if err != nil {
			return err
		}
		id := m[1]
		var updated autoapprove.Preference
		pst, err := c.app.mutatePersonalAutoApprove(c.ctx, user, func(st *autoapprove.PersonalState) error {
			var perr error
			updated, perr = autoapprove.PatchPersonalPreference(st, id, func(pref *autoapprove.Preference) {
				if v, ok := body.Get("rule_text"); ok && v != nil {
					pref.RuleText = pyjson.Str(v)
				}
				if v, ok := body.Get("polarity"); ok && v != nil {
					pref.Polarity = pyjson.Str(v)
				}
				if v, ok := body.Get("enabled"); ok && v != nil {
					pref.Enabled = pyjson.Truthy(v)
				}
				if v, ok := body.Get("match"); ok {
					if obj, ok := v.(*pyjson.Object); ok {
						pref.Match = decodePreferenceMatch(obj)
					}
				}
			})
			return perr
		})
		if err != nil {
			if errIsNotFound(err) {
				return apiErr(404, "Preference not found: "+id, "")
			}
			return err
		}
		c.ok(pyjson.NewObject("preference", toPyJSON(updated), "preferences", toPyJSON(pst.Preferences)))
		return nil
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func (c *reqCtx) autoApprovalDelete(path string) error {
	m := reAutoApprovalPref.FindStringSubmatch(path)
	if m == nil {
		return apiErr(404, "Unknown endpoint: "+path, "")
	}
	user, err := c.requirePersonalAutoApprovalWrite()
	if err != nil {
		return err
	}
	id := m[1]
	pst, err := c.app.mutatePersonalAutoApprove(c.ctx, user, func(st *autoapprove.PersonalState) error {
		return autoapprove.RemovePersonalPreference(st, id)
	})
	if err != nil {
		if errIsNotFound(err) {
			return apiErr(404, "Preference not found: "+id, "")
		}
		return err
	}
	c.ok(pyjson.NewObject("deleted", id, "preferences", toPyJSON(pst.Preferences)))
	return nil
}

func (c *reqCtx) autoApprovalPost(path string) error {
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}

	if path == autoApprovalPrefsPath {
		user, err := c.requirePersonalAutoApprovalWrite()
		if err != nil {
			return err
		}
		ruleText := optStr(body, "rule_text")
		if ruleText == "" {
			return apiErr(400, "rule_text is required", "")
		}
		enabled := true
		if v, ok := body.Get("enabled"); ok && v != nil {
			enabled = pyjson.Truthy(v)
		}
		var match autoapprove.PreferenceMatch
		if obj, ok := body.Value("match").(*pyjson.Object); ok {
			match = decodePreferenceMatch(obj)
		}
		var pref autoapprove.Preference
		pst, err := c.app.mutatePersonalAutoApprove(c.ctx, user, func(st *autoapprove.PersonalState) error {
			pref = autoapprove.AddPersonalPreference(st, autoapprove.Preference{
				Polarity:  optStr(body, "polarity"),
				RuleText:  ruleText,
				SourceUID: optStr(body, "source_uid"),
				Match:     match,
				Enabled:   enabled,
			})
			return nil
		})
		if err != nil {
			return err
		}
		if p := c.optionalCurrentProject(); p != nil {
			_ = p.Store.LogActivity(c.ctx, c.writeActor(), "assistant.auto_approve.preference", nil,
				pyjson.NewObject("owner_user", user, "id", pref.ID, "polarity", pref.Polarity, "source_uid", pref.SourceUID))
		}
		c.ok(pyjson.NewObject("preference", toPyJSON(pref), "preferences", toPyJSON(pst.Preferences)))
		return nil
	}

	p, err := c.require("write")
	if err != nil {
		return err
	}

	switch {
	case path == autoApprovalPrefSuggestPath:
		user, err := c.personalAutoApproveUser()
		if err != nil {
			return err
		}
		uid := optStr(body, "uid")
		reviewID := optStr(body, "review_id")
		ref := uid
		kind := "unit"
		if reviewID != "" {
			ref = reviewID
			kind = "review_group"
		}
		if ref == "" {
			return apiErr(400, "uid or review_id is required", "")
		}
		pst := c.app.loadPersonalAutoApprove(c.ctx, user)
		cand, _, err := c.app.buildAutoApproveCandidate(c.ctx, p, kind, ref, pst.Config)
		if err != nil {
			return err
		}
		if cand.TargetRef == "" && kind == "unit" {
			u, uerr := p.Store.GetUnit(c.ctx, ref)
			if uerr != nil {
				return uerr
			}
			tags := jsonStringSlice(u.Value("tags"))
			cand = autoapprove.Candidate{
				TargetKind: "unit",
				TargetRef:  optStr(u, "uid"),
				UnitType:   strings.ToLower(optStr(u, "type")),
				Status:     strings.ToLower(optStr(u, "status")),
				Importance: optStr(u, "importance"),
				Title:      optStr(u, "title"),
				Body:       optStr(u, "body"),
				Tags:       tags,
				Branches:   extractBranches(tags),
				Assignee:   optStr(u, "assignee"),
			}
		}
		ruleText, match := autoapprove.SuggestPreference(cand)
		hits := autoapprove.CheckRedlines(cand)
		c.ok(pyjson.NewObject(
			"rule_text", ruleText,
			"match", toPyJSON(match),
			"source_uid", cand.TargetRef,
			"title", cand.Title,
			"unit_type", cand.UnitType,
			"review_kind", autoapprove.EffectiveReviewKind(cand),
			"redline_hits", toPyJSON(hits),
		))
		return nil

	case path == autoApprovalEvaluatePath:
		if err := c.requireCap(org.CapEditGraph); err != nil {
			return err
		}
		user, err := c.requirePersonalAutoApprovalWrite()
		if err != nil {
			return err
		}
		uid := optStr(body, "uid")
		reviewID := optStr(body, "review_id")
		records := []autoapprove.Record{}
		if uid != "" {
			rec, err := c.app.evaluateAutoApproveTarget(c.ctx, p, "unit", uid, user, "", true)
			if err != nil {
				return err
			}
			if rec != nil {
				records = append(records, *rec)
			}
		} else if reviewID != "" {
			rec, err := c.app.evaluateAutoApproveTarget(c.ctx, p, "review_group", reviewID, user, "", true)
			if err != nil {
				return err
			}
			if rec != nil {
				records = append(records, *rec)
			}
		} else {
			var cards []store.NeedsCard
			if err := p.Store.DB.Read(c.ctx, func(q sqlitedb.Querier) error {
				var rerr error
				cards, rerr = store.NeedsCards(c.ctx, q)
				return rerr
			}); err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, card := range cards {
				if card.Ref == "" || seen[card.Ref] {
					continue
				}
				seen[card.Ref] = true
				kind := "unit"
				if card.Kind == "review_group" {
					kind = "review_group"
				} else if card.Kind == "decision" {
					kind = "decision"
				}
				rec, err := c.app.evaluateAutoApproveTarget(c.ctx, p, kind, card.Ref, user, "", true)
				if err == nil && rec != nil {
					records = append(records, *rec)
				}
			}
		}
		c.ok(pyjson.NewObject("records", toPyJSON(records), "evaluated", int64(len(records))))
		return nil

	case reAutoApprovalRecordCancel.MatchString(path):
		if err := c.requireCap(org.CapEditGraph); err != nil {
			return err
		}
		user, err := c.requirePersonalAutoApprovalWrite()
		if err != nil {
			return err
		}
		id := reAutoApprovalRecordCancel.FindStringSubmatch(path)[1]
		rec, err := c.app.cancelAutoApproveRecord(c.ctx, p, id, user)
		if err != nil {
			if errIsNotFound(err) {
				return apiErr(404, "Record not found: "+id, "")
			}
			return apiErr(400, err.Error(), "")
		}
		c.ok(pyjson.NewObject("record", toPyJSON(rec)))
		return nil

	case reAutoApprovalRecordUndo.MatchString(path):
		if err := c.requireCap(org.CapEditGraph); err != nil {
			return err
		}
		user, err := c.requirePersonalAutoApprovalWrite()
		if err != nil {
			return err
		}
		id := reAutoApprovalRecordUndo.FindStringSubmatch(path)[1]
		reason := optStr(body, "reason")
		restoreStatus := optStr(body, "restore_status")
		rec, negPref, demoted, err := c.app.undoAutoApproveRecord(c.ctx, p, id, reason, restoreStatus, user, c.writeActor())
		if err != nil {
			if errIsNotFound(err) {
				return apiErr(404, "Record not found: "+id, "")
			}
			return apiErr(400, err.Error(), "")
		}
		if demoted == nil {
			demoted = []string{}
		}
		c.ok(pyjson.NewObject(
			"record", toPyJSON(rec),
			"negative_preference", toPyJSON(negPref),
			"demoted_preference_ids", toPyJSON(demoted),
		))
		return nil
	}
	return apiErr(404, "Unknown endpoint: "+path, "")
}

func decodePreferenceMatch(obj *pyjson.Object) autoapprove.PreferenceMatch {
	if obj == nil {
		return autoapprove.PreferenceMatch{}
	}
	return autoapprove.PreferenceMatch{
		UnitType:   optStr(obj, "unit_type"),
		ReviewKind: optStr(obj, "review_kind"),
		Branches:   jsonStringSlice(obj.Value("branches")),
		Tags:       jsonStringSlice(obj.Value("tags")),
	}
}

func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int64:
		return int(x), true
	case int:
		return x, true
	case float64:
		return int(x), true
	default:
		return 0, false
	}
}

func normalizeRestoreStatus(raw, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "open", "active", "review":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return fallback
	}
}

func jsonStringSlice(raw any) []string {
	switch list := raw.(type) {
	case []string:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s := strings.TrimSpace(pyjson.Str(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func extractBranches(tags []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range tags {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(lower, "branch:") {
			b := strings.TrimSpace(raw[len("branch:"):])
			if b != "" && !seen[strings.ToLower(b)] {
				seen[strings.ToLower(b)] = true
				out = append(out, b)
			}
		}
	}
	return out
}

func optStr(obj *pyjson.Object, key string) string {
	if obj == nil {
		return ""
	}
	v, ok := obj.Get(key)
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(pyjson.Str(v))
}

func errIsNotFound(err error) bool {
	return errors.Is(err, autoapprove.ErrNotFound)
}
