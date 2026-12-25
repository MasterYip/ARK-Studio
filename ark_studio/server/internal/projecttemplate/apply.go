// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package projecttemplate

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"arkstudio/go/internal/agentrules"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/promptlib"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/settings"
	"arkstudio/go/internal/store"
)

// Apply previews (DryRun=true) or imports a sanitized Template into a target project.
func Apply(ctx context.Context, in ApplyInput) (ImportReport, error) {
	if in.Store == nil {
		return ImportReport{}, errors.New("target store is required")
	}
	if in.Template.Format != Format || in.Template.Version != Version {
		return ImportReport{}, ErrInvalidTemplate
	}
	policy := strings.ToLower(strings.TrimSpace(in.ConflictPolicy))
	if policy == "" {
		policy = "rename"
	}
	if policy != "rename" && policy != "skip" {
		return ImportReport{}, errors.New(`conflict_policy must be "rename" or "skip"`)
	}
	actor := strings.TrimSpace(in.Actor)
	if actor == "" {
		actor = "human:ui"
	}
	rep := ImportReport{DryRun: in.DryRun, ConflictPolicy: policy, Items: []ImportItem{}}
	record := func(item ImportItem) {
		rep.Items = append(rep.Items, item)
		switch item.Action {
		case "create", "update":
			rep.Created++
		case "rename":
			rep.Renamed++
			rep.Conflicts++
		case "skip":
			rep.Skipped++
			if item.Reason != "" {
				rep.Conflicts++
			}
		}
	}

	// 1. Branches prefix.
	if pref := strings.TrimSpace(in.Template.Branches.Prefix); pref != "" {
		cur := in.Store.BranchPrefix()
		if _, err := settings.Branches(pyjson.NewObject("prefix", pref)); err != nil {
			record(ImportItem{Category: "branches", Name: pref, Action: "skip", Reason: "invalid branch prefix"})
		} else if pref == cur {
			record(ImportItem{Category: "branches", Name: pref, Final: cur, Action: "skip"})
		} else if cur != store.DefaultBranchPrefix && policy == "skip" {
			record(ImportItem{Category: "branches", Name: pref, Final: cur, Action: "skip", Reason: "prefix already customized"})
		} else {
			if !in.DryRun && in.SetBranchPrefix != nil {
				if err := in.SetBranchPrefix(pref); err != nil {
					return rep, fmt.Errorf("set branch prefix: %w", err)
				}
			}
			record(ImportItem{Category: "branches", Name: pref, Final: pref, Action: "update"})
		}
	}

	// 2. Topics (TP-*).
	existingUnits, err := in.Store.UnitsWithTags(ctx)
	if err != nil {
		return rep, fmt.Errorf("read target units: %w", err)
	}
	topicTitles := map[string]bool{}
	topicDefaults := map[string]bool{}
	for _, u := range existingUnits {
		if pyjson.Str(u.Value("type")) != "topic" {
			continue
		}
		topicTitles[strings.ToLower(strings.TrimSpace(pyjson.Str(u.Value("title"))))] = true
		if m, ok := u.Value("meta").(*pyjson.Object); ok && m != nil {
			if dk := strings.TrimSpace(pyjson.Str(m.Value("default"))); dk != "" {
				topicDefaults[dk] = true
			}
		}
	}
	for _, ts := range in.Template.Topics {
		title := strings.TrimSpace(ts.Title)
		if title == "" {
			continue
		}
		conflict := topicTitles[strings.ToLower(title)] || (ts.DefaultKey != "" && topicDefaults[ts.DefaultKey])
		finalTitle, finalDefault, action, reason := title, ts.DefaultKey, "create", ""
		if conflict {
			if policy == "skip" {
				record(ImportItem{Category: "topic", Name: title, Action: "skip", Reason: "topic already exists"})
				continue
			}
			finalTitle = uniqueTitle(title, topicTitles)
			if finalDefault != "" && topicDefaults[finalDefault] {
				finalDefault = ""
			}
			action, reason = "rename", "topic title or default key conflict"
		}
		topicTitles[strings.ToLower(finalTitle)] = true
		if finalDefault != "" {
			topicDefaults[finalDefault] = true
		}
		if !in.DryRun {
			status, imp := ts.Status, ts.Importance
			if status == "" {
				status = "active"
			}
			if imp == "" {
				imp = "p2"
			}
			payload := pyjson.NewObject(
				"type", "topic", "title", finalTitle, "body", ts.Body,
				"status", status, "importance", imp, "origin", "human",
				"tags", stringsToAny(ts.Tags),
			)
			if finalDefault != "" {
				payload.Set("meta", pyjson.NewObject("default", finalDefault))
			}
			if len(ts.SubgraphRule) > 0 || len(ts.SubgraphRelations) > 0 {
				design := pyjson.NewObject()
				if len(ts.SubgraphRule) > 0 {
					design.Set("rule", goToPy(ts.SubgraphRule))
				}
				if len(ts.SubgraphRelations) > 0 {
					design.Set("relations", stringsToAny(ts.SubgraphRelations))
				}
				payload.Set("design", design)
			}
			if _, err := in.Store.CreateUnit(ctx, payload, actor, store.Who{}); err != nil {
				return rep, fmt.Errorf("create topic %q: %w", finalTitle, err)
			}
		}
		record(ImportItem{Category: "topic", Name: title, Final: finalTitle, Action: action, Reason: reason})
	}

	// 3. Project agent rules.
	if in.ProjectDir != "" && (len(in.Template.AgentRules.Rules) > 0 || len(in.Template.AgentRules.Custom) > 0) {
		cat, err := agentrules.Default()
		if err != nil {
			return rep, err
		}
		curAR, err := agentrules.Load(agentrules.ProjectFile(in.ProjectDir))
		if err != nil {
			return rep, err
		}
		if curAR.Rules == nil {
			curAR.Rules = map[string]agentrules.RuleSetting{}
		}
		changed := false
		ruleIDs := make([]string, 0, len(in.Template.AgentRules.Rules))
		for id := range in.Template.AgentRules.Rules {
			ruleIDs = append(ruleIDs, id)
		}
		sort.Strings(ruleIDs)
		for _, id := range ruleIDs {
			rs := in.Template.AgentRules.Rules[id]
			if _, exists := curAR.Rules[id]; exists {
				record(ImportItem{Category: "agent_rule", Name: id, Final: id, Action: "skip", Reason: "rule already configured"})
				continue
			}
			cand := agentrules.Settings{Rules: map[string]agentrules.RuleSetting{id: rs}}
			if err := cat.Validate("project", cand); err != nil {
				record(ImportItem{Category: "agent_rule", Name: id, Action: "skip", Reason: err.Error()})
				continue
			}
			curAR.Rules[id] = rs
			changed = true
			record(ImportItem{Category: "agent_rule", Name: id, Final: id, Action: "create"})
		}
		customIDs := map[string]bool{}
		for _, c := range curAR.Custom {
			customIDs[c.ID] = true
		}
		for _, c := range in.Template.AgentRules.Custom {
			id := strings.TrimSpace(c.ID)
			if !reCustomRuleID.MatchString(id) {
				record(ImportItem{Category: "custom_rule", Name: id, Action: "skip", Reason: "invalid custom rule id"})
				continue
			}
			finalID, action, reason := id, "create", ""
			if customIDs[id] {
				if policy == "skip" {
					record(ImportItem{Category: "custom_rule", Name: id, Action: "skip", Reason: "custom rule id exists"})
					continue
				}
				finalID = uniqueRuleID(id, customIDs)
				action, reason = "rename", "custom rule id conflict"
			}
			next := c
			next.ID = finalID
			cand := curAR
			cand.Custom = append(append([]agentrules.Custom(nil), curAR.Custom...), next)
			if err := cat.Validate("project", cand); err != nil {
				record(ImportItem{Category: "custom_rule", Name: id, Action: "skip", Reason: err.Error()})
				continue
			}
			curAR = cand
			customIDs[finalID] = true
			changed = true
			record(ImportItem{Category: "custom_rule", Name: id, Final: finalID, Action: action, Reason: reason})
		}
		if !in.DryRun && changed {
			if err := agentrules.Save(agentrules.ProjectFile(in.ProjectDir), curAR); err != nil {
				return rep, fmt.Errorf("save agent-rules: %w", err)
			}
		}
	}

	// 4. Schedules (always imported disabled).
	if in.ProjectDir != "" && len(in.Template.Schedules) > 0 {
		sf, err := schedules.Load(in.ProjectDir)
		if err != nil {
			return rep, err
		}
		schedNames := map[string]bool{}
		for _, t := range sf.Tasks {
			schedNames[strings.ToLower(strings.TrimSpace(t.Name))] = true
		}
		var toAdd []schedules.Task
		now := clock.UTCNow()
		for _, ss := range in.Template.Schedules {
			name := strings.TrimSpace(ss.Name)
			if name == "" {
				continue
			}
			finalName, action, reason := name, "create", ""
			if schedNames[strings.ToLower(name)] {
				if policy == "skip" {
					record(ImportItem{Category: "schedule", Name: name, Action: "skip", Reason: "schedule name exists"})
					continue
				}
				finalName = uniqueTitle(name, schedNames)
				action, reason = "rename", "schedule name conflict"
			}
			task := schedules.Task{
				ID: "st_" + rnd.Hex("schedule-tpl", 6), Name: finalName, Prompt: ss.Prompt,
				Template: ss.Template, Spec: ss.Schedule, Mode: ss.Mode, Enabled: false, Owner: actor,
				MaxSteps: ss.MaxSteps, MaxWrites: ss.MaxWrites, MaxTokens: ss.MaxTokens,
				TargetKind: ss.TargetKind, Platform: ss.Platform, Model: ss.Model, AccessMode: ss.AccessMode,
				SkipWhenIdle: ss.SkipWhenIdle, MaxDailyRuns: ss.MaxDailyRuns, MaxDailyUSD: ss.MaxDailyUSD,
				CoalesceWindowSec: ss.CoalesceWindowSec, CreatedAt: now, UpdatedAt: now,
			}
			if err := schedules.Normalize(&task); err != nil {
				record(ImportItem{Category: "schedule", Name: name, Action: "skip", Reason: err.Error()})
				continue
			}
			schedNames[strings.ToLower(finalName)] = true
			toAdd = append(toAdd, task)
			record(ImportItem{Category: "schedule", Name: name, Final: finalName, Action: action, Reason: reason})
		}
		if !in.DryRun && len(toAdd) > 0 {
			if err := schedules.Update(in.ProjectDir, func(f *schedules.File) error {
				f.Tasks = append(f.Tasks, toAdd...)
				return nil
			}); err != nil {
				return rep, fmt.Errorf("save schedules: %w", err)
			}
		}
	}

	// 5. Project prompts.
	if in.ProjectDir != "" && len(in.Template.Prompts) > 0 {
		pf, err := promptlib.Load(promptlib.ProjectFile(in.ProjectDir))
		if err != nil {
			return rep, err
		}
		promptTitles := map[string]bool{}
		for _, p := range pf.Prompts {
			promptTitles[strings.ToLower(strings.TrimSpace(p.Title))] = true
		}
		var toAdd []promptlib.Input
		for _, ps := range in.Template.Prompts {
			title := strings.TrimSpace(ps.Title)
			if title == "" {
				continue
			}
			finalTitle, action, reason := title, "create", ""
			if promptTitles[strings.ToLower(title)] {
				if policy == "skip" {
					record(ImportItem{Category: "prompt", Name: title, Action: "skip", Reason: "prompt title exists"})
					continue
				}
				finalTitle = uniqueTitle(title, promptTitles)
				action, reason = "rename", "prompt title conflict"
			}
			cleaned, _, err := promptlib.Clean(promptlib.Input{Title: finalTitle, Description: ps.Description, Body: ps.Body})
			if err != nil {
				record(ImportItem{Category: "prompt", Name: title, Action: "skip", Reason: err.Error()})
				continue
			}
			promptTitles[strings.ToLower(finalTitle)] = true
			toAdd = append(toAdd, cleaned)
			record(ImportItem{Category: "prompt", Name: title, Final: finalTitle, Action: action, Reason: reason})
		}
		if !in.DryRun && len(toAdd) > 0 {
			if _, err := promptlib.Update(promptlib.ProjectFile(in.ProjectDir), func(f *promptlib.File) error {
				for _, item := range toAdd {
					if _, err := promptlib.Put(f, item, actor); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return rep, fmt.Errorf("save prompts: %w", err)
			}
		}
	}

	// 6. Auto-Research specs.
	if in.ProjectDir != "" && len(in.Template.AutoResearchSpecs) > 0 {
		curSpecs, err := LoadAutoResearchSpecs(in.ProjectDir)
		if err != nil {
			return rep, err
		}
		specLabels := map[string]bool{}
		for _, sp := range curSpecs {
			specLabels[strings.ToLower(strings.TrimSpace(sp.Label))] = true
		}
		changed := false
		for _, sp := range in.Template.AutoResearchSpecs {
			lbl := strings.TrimSpace(sp.Label)
			if lbl == "" {
				lbl = strings.TrimSpace(sp.Config.Metric)
			}
			if lbl == "" {
				continue
			}
			finalLabel, action, reason := lbl, "create", ""
			if specLabels[strings.ToLower(lbl)] {
				if policy == "skip" {
					record(ImportItem{Category: "autoresearch_spec", Name: lbl, Action: "skip", Reason: "spec label exists"})
					continue
				}
				finalLabel = uniqueTitle(lbl, specLabels)
				action, reason = "rename", "spec label conflict"
			}
			cfg := sp.Config.Normalize()
			cfg.GPUServer, cfg.ExperimentUID, cfg.WorktreeBase = "", "", ""
			curSpecs = append(curSpecs, AutoResearchSpec{Label: finalLabel, Config: cfg})
			specLabels[strings.ToLower(finalLabel)] = true
			changed = true
			record(ImportItem{Category: "autoresearch_spec", Name: lbl, Final: finalLabel, Action: action, Reason: reason})
		}
		if !in.DryRun && changed {
			if err := saveAutoResearchSpecs(in.ProjectDir, curSpecs); err != nil {
				return rep, fmt.Errorf("save autoresearch specs: %w", err)
			}
		}
	}

	return rep, nil
}

func uniqueTitle(base string, used map[string]bool) string {
	for i := 2; i < 100; i++ {
		cand := fmt.Sprintf("%s (%d)", base, i)
		if !used[strings.ToLower(cand)] {
			return cand
		}
	}
	return base + "-" + rnd.Hex("tpl-uniq", 3)
}

func uniqueRuleID(base string, used map[string]bool) string {
	for i := 2; i < 100; i++ {
		suf := fmt.Sprintf("-%d", i)
		stem := base
		if len(stem)+len(suf) > 40 {
			stem = strings.TrimRight(stem[:40-len(suf)], "-")
		}
		cand := stem + suf
		if reCustomRuleID.MatchString(cand) && !used[cand] {
			return cand
		}
	}
	return "rule-" + rnd.Hex("rule-uniq", 4)
}

func anyToStrings(v any) []string {
	xs, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if s := strings.TrimSpace(pyjson.Str(x)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func stringsToAny(xs []string) []any {
	out := make([]any, 0, len(xs))
	for _, x := range xs {
		out = append(out, x)
	}
	return out
}

func pyToGo(v any) any {
	switch x := v.(type) {
	case *pyjson.Object:
		if x == nil {
			return nil
		}
		m := make(map[string]any, x.Len())
		for _, k := range x.Keys() {
			m[k] = pyToGo(x.Value(k))
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = pyToGo(x[i])
		}
		return out
	default:
		return v
	}
}

func goToPy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		o := pyjson.NewObject()
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			o.Set(k, goToPy(x[k]))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = goToPy(x[i])
		}
		return out
	default:
		return v
	}
}

func sanitizeAny(v any, scrub func(string) string) any {
	switch x := v.(type) {
	case string:
		return scrub(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = sanitizeAny(val, scrub)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = sanitizeAny(x[i], scrub)
		}
		return out
	default:
		return v
	}
}
