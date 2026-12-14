// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

func scoreUITarget(t UITarget, lowerQuery string, direct, expanded []string) int {
	score := 0
	idL := strings.ToLower(t.ID)
	enL := strings.ToLower(t.LabelEN + " " + t.BreadcrumbEN)
	zhL := strings.ToLower(t.LabelZH + " " + t.BreadcrumbZH)
	sumL := strings.ToLower(t.SummaryEN + " " + t.SummaryZH)
	kwJoined := strings.ToLower(strings.Join(t.Keywords, " "))

	if idL == lowerQuery {
		return 1000
	}
	if len(lowerQuery) >= 2 {
		if strings.Contains(idL, lowerQuery) {
			score += 50
		}
		if strings.Contains(enL, lowerQuery) || strings.Contains(zhL, lowerQuery) {
			score += 45
		}
		if strings.Contains(kwJoined, lowerQuery) {
			score += 35
		}
		if strings.Contains(sumL, lowerQuery) {
			score += 20
		}
	}

	for _, kw := range t.Keywords {
		kwL := strings.ToLower(kw)
		if kwL == lowerQuery {
			score += 40
		} else if len(kwL) >= 2 && strings.Contains(lowerQuery, kwL) {
			score += 24
		}
	}

	for _, tok := range direct {
		if strings.Contains(idL, tok) {
			score += 18
		}
		if strings.Contains(enL, tok) || strings.Contains(zhL, tok) {
			score += 16
		}
		if strings.Contains(kwJoined, tok) {
			score += 14
		}
		if strings.Contains(sumL, tok) {
			score += 8
		}
	}
	for _, tok := range expanded {
		if strings.Contains(idL, tok) {
			score += 10
		}
		if strings.Contains(enL, tok) || strings.Contains(zhL, tok) {
			score += 9
		}
		if strings.Contains(kwJoined, tok) {
			score += 8
		}
		if strings.Contains(sumL, tok) {
			score += 4
		}
	}
	return score
}

func (e *Env) searchUITargets(args *pyjson.Object) (*pyjson.Object, error) {
	query := pytext.Strip(orEmpty(args.Value("query")))
	if query == "" {
		views := []any{}
		personal := []any{}
		project := []any{}
		admin := []any{}
		device := []any{}
		for _, t := range UITargets {
			item := pyjson.NewObject(
				"id", t.ID,
				"label_en", t.LabelEN,
				"label_zh", t.LabelZH,
				"breadcrumb_en", t.BreadcrumbEN,
				"breadcrumb_zh", t.BreadcrumbZH,
				"full_mode_only", t.FullModeOnly,
				"requires_admin", t.RequiresAdmin,
			)
			switch {
			case t.Kind != "settings":
				views = append(views, item)
			case t.SettingsScope == "personal" || t.SettingsScope == "home":
				personal = append(personal, item)
			case t.SettingsScope == "project":
				project = append(project, item)
			case t.SettingsScope == "admin":
				admin = append(admin, item)
			default:
				device = append(device, item)
			}
		}
		return pyjson.NewObject(
			"total", int64(len(UITargets)),
			"groups", pyjson.NewObject(
				"views", views,
				"settings_personal", personal,
				"settings_project", project,
				"settings_admin", admin,
				"settings_device_and_about", device,
			),
		), nil
	}

	limit, err := intArg(args.Value("limit"), 8)
	if err != nil {
		return nil, err
	}
	limit = clampInt(limit, 1, 20)

	lower := strings.ToLower(query)
	direct, expanded := extractQueryTerms(query)

	type scored struct {
		target UITarget
		score  int
	}
	var matches []scored
	for _, t := range UITargets {
		if s := scoreUITarget(t, lower, direct, expanded); s > 0 {
			matches = append(matches, scored{target: t, score: s})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].target.ID < matches[j].target.ID
	})
	total := len(matches)
	if len(matches) > int(limit) {
		matches = matches[:limit]
	}
	out := make([]any, 0, len(matches))
	for _, m := range matches {
		out = append(out, uiTargetSummaryObj(m.target))
	}
	return pyjson.NewObject("query", query, "total", int64(total), "targets", out), nil
}

func (e *Env) locateUI(args *pyjson.Object) (*pyjson.Object, error) {
	targetID := pytext.Strip(orEmpty(args.Value("target_id")))
	if targetID == "" {
		return nil, valueErr("target_id is required")
	}
	target, ok := LookupUITarget(targetID)
	if !ok {
		// Suggest closest valid target IDs so the model can self-correct.
		lower := strings.ToLower(targetID)
		direct, expanded := extractQueryTerms(targetID)
		type cand struct {
			id    string
			score int
		}
		var cands []cand
		for _, t := range UITargets {
			if s := scoreUITarget(t, lower, direct, expanded); s > 0 {
				cands = append(cands, cand{id: t.ID, score: s})
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].score != cands[j].score {
				return cands[i].score > cands[j].score
			}
			return cands[i].id < cands[j].id
		})
		var sug []string
		for i := 0; i < len(cands) && i < 5; i++ {
			sug = append(sug, cands[i].id)
		}
		msg := "Unknown UI target_id: " + targetID + ". Use search_ui_targets to find valid whitelisted target IDs."
		if len(sug) > 0 {
			msg += " Closest matches: " + strings.Join(sug, ", ")
		}
		return pyjson.NewObject("error", msg), nil
	}
	reason := pytext.Strip(orEmpty(args.Value("reason")))
	reason, _ = truncateRunes(reason, 200)
	action := uiActionObj(target, reason)
	return pyjson.NewObject("ok", true, "ui_action", action), nil
}
