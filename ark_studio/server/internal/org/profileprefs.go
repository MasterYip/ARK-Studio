// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"errors"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/settings"
)

// applyProfilePrefs is OrgManager.update_profile's prefs branch: it merges a
// PATCH /api/me prefs patch into the cleaned current prefs (merged), validates
// and whitelists each member, and returns the 400 PROFILE_INVALID error to
// surface when a member is invalid. It was extracted from admin.go so the
// Home layout preference (T-0865) could be added without growing the file.
func applyProfilePrefs(merged, prefs *pyjson.Object) error {
	if prefs.Has("lang") {
		lang, isStr := prefs.Value("lang").(string)
		if !isStr || !profileLangs[lang] {
			return orgErr(400, "language must be en or zh", "PROFILE_INVALID")
		}
		merged.Set("lang", lang)
	}
	if prefs.Has("theme") {
		theme, isStr := prefs.Value("theme").(string)
		if !isStr || !profileThemes[theme] {
			return orgErr(400, "theme must be system, light or dark", "PROFILE_INVALID")
		}
		merged.Set("theme", theme)
	}
	if prefs.Has("display") {
		display, ok := prefs.Value("display").(*pyjson.Object)
		valid := ok
		if ok {
			for _, k := range display.Keys() {
				if k != "font_scale" && k != "high_contrast" {
					valid = false
				}
			}
		}
		if !valid {
			return orgErr(400, "invalid display preferences", "PROFILE_INVALID")
		}
		current, _ := merged.Value("display").(*pyjson.Object)
		if current == nil {
			current = pyjson.NewObject("font_scale", int64(1), "high_contrast", false)
		}
		scale, has := display.Get("font_scale")
		if !has {
			scale = current.Value("font_scale")
		}
		high, has := display.Get("high_contrast")
		if !has {
			high = current.Value("high_contrast")
		}
		var f float64
		okScale := false
		switch x := scale.(type) {
		case int64:
			f, okScale = float64(x), true
		case float64:
			f, okScale = x, true
		}
		if _, isBool := high.(bool); !okScale || f < 1 || f > 1.5 || !isBool {
			return orgErr(400, "invalid display preferences", "PROFILE_INVALID")
		}
		merged.Set("display", pyjson.NewObject("font_scale", scale, "high_contrast", high))
	}
	if prefs.Has("appearance") {
		appearance, err := settings.UpdatePersonalAppearance(merged.Value("appearance"), prefs.Value("appearance"))
		if err != nil {
			var se *settings.Error
			if errors.As(err, &se) {
				return orgErr(400, se.Message, "PROFILE_INVALID")
			}
			return err
		}
		if appearance.Len() > 0 {
			merged.Set("appearance", appearance)
		} else {
			merged.Delete("appearance")
		}
	}
	if prefs.Has("workbench") {
		// Replaces the saved layout presets; null clears them.
		if prefs.Value("workbench") == nil {
			merged.Delete("workbench")
		} else {
			workbench, err := settings.WorkbenchPrefs(prefs.Value("workbench"), true)
			if err != nil {
				return orgErr(400, err.Error(), "PROFILE_INVALID")
			}
			merged.Set("workbench", workbench)
		}
	}
	if prefs.Has("projects") {
		// Go-only (T-0034): the project picker's pins and hidden
		// projects; null or two empty lists clear them.
		projects, err := settings.ProjectPrefs(prefs.Value("projects"), true)
		if prefs.Value("projects") == nil {
			projects, err = pyjson.NewObject(), nil
		}
		if err != nil {
			return orgErr(400, err.Error(), "PROFILE_INVALID")
		}
		if projects.Len() > 0 {
			merged.Set("projects", projects)
		} else {
			merged.Delete("projects")
		}
	}
	if prefs.Has("mind_layout") {
		// Go-only (T-0036): Mind card widths and pinned images per
		// project ({project_id: entry | null}); null clears them all.
		layout, err := settings.UpdateMindLayout(merged.Value("mind_layout"), prefs.Value("mind_layout"))
		if prefs.Value("mind_layout") == nil {
			layout, err = pyjson.NewObject(), nil
		}
		if err != nil {
			return orgErr(400, err.Error(), "PROFILE_INVALID")
		}
		if layout.Len() > 0 {
			merged.Set("mind_layout", layout)
		} else {
			merged.Delete("mind_layout")
		}
	}
	if prefs.Has("home_filter") {
		// Go-only: what Home's graph shows, one filter for every
		// project ({limit, types, statuses, days}); null or the default
		// clears it.  An old per-project patch is converted.
		var filter *pyjson.Object
		var err error
		if prefs.Value("home_filter") != nil {
			filter, err = settings.UpdateHomeFilter(prefs.Value("home_filter"))
		}
		if err != nil {
			return orgErr(400, err.Error(), "PROFILE_INVALID")
		}
		if filter != nil {
			merged.Set("home_filter", filter)
		} else {
			merged.Delete("home_filter")
		}
	}
	if prefs.Has("home_layout") {
		// Go-only (T-0865): Home widget layout (order, hidden widgets and
		// feed modes); null or an empty object clears it.
		layout, err := settings.UpdateHomeLayout(prefs.Value("home_layout"))
		if err != nil {
			return orgErr(400, err.Error(), "PROFILE_INVALID")
		}
		if layout != nil {
			merged.Set("home_layout", layout)
		} else {
			merged.Delete("home_layout")
		}
	}
	if prefs.Has("seen_version") {
		// Go-only: the server version this person last saw ("This
		// server was updated to ..." once per version); null clears it.
		seen := prefs.Value("seen_version")
		if seen == nil {
			merged.Delete("seen_version")
		} else if v, isStr := seen.(string); !isStr || !seenVersionRe.MatchString(v) {
			return orgErr(400, "seen_version must be a version number", "PROFILE_INVALID")
		} else {
			merged.Set("seen_version", v)
		}
	}
	if prefs.Has("highlight_others_reviews") {
		// Go-only: review items assigned to someone else count as new
		// for this person too (default off: they count as seen).
		switch v := prefs.Value("highlight_others_reviews"); v {
		case true:
			merged.Set("highlight_others_reviews", true)
		case false, nil:
			merged.Delete("highlight_others_reviews")
		default:
			return orgErr(400, "highlight_others_reviews must be true or false", "PROFILE_INVALID")
		}
	}
	if prefs.Has("default_session_access") {
		switch v := prefs.Value("default_session_access"); v {
		case "full_access", "read_only":
			merged.Set("default_session_access", v)
		case nil, "":
			merged.Delete("default_session_access")
		default:
			return orgErr(400, "default_session_access must be full_access or read_only", "PROFILE_INVALID")
		}
	}
	if prefs.Has("session_steer_mode") {
		switch v := prefs.Value("session_steer_mode"); v {
		case "immediate", "queue":
			merged.Set("session_steer_mode", v)
		case nil, "":
			merged.Delete("session_steer_mode")
		default:
			return orgErr(400, "session_steer_mode must be immediate or queue", "PROFILE_INVALID")
		}
	}
	// Go-only (D-0055): keyboard shortcuts, the guided tour's
	// progress, editor preferences and experimental switches follow
	// the account; the value replaces the stored one, null clears it.
	for _, sync := range []struct {
		key   string
		clean func(any) (*pyjson.Object, error)
	}{{"shortcuts", settings.ShortcutPrefs}, {"guidance", settings.GuidancePrefs}, {"onboarding", settings.OnboardingPrefs},
		{"editor", settings.EditorPrefs}, {"experiments", settings.ExperimentPrefs}, {"token_curve", settings.TokenCurvePrefs}, {"plugin_configs", settings.PluginConfigPrefs}, {"assistant_task_budget", settings.AssistantTaskBudgetPrefs}} {
		if !prefs.Has(sync.key) {
			continue
		}
		if prefs.Value(sync.key) == nil {
			merged.Delete(sync.key)
			continue
		}
		value, err := sync.clean(prefs.Value(sync.key))
		if err != nil {
			return orgErr(400, err.Error(), "PROFILE_INVALID")
		}
		merged.Set(sync.key, value)
	}
	// Per-key merged maps (T-1136 / D-0971): unmentioned projects/plugins
	// stay untouched; explicit null deletes the whole map or a single entry.
	for _, patchSync := range []struct {
		key   string
		merge func(existing, incoming any) (*pyjson.Object, error)
	}{{"sticky_notes", settings.MergeStickyNotesPrefs}, {"official_plugins", settings.MergeOfficialPluginsPrefs}} {
		if !prefs.Has(patchSync.key) {
			continue
		}
		if prefs.Value(patchSync.key) == nil {
			merged.Delete(patchSync.key)
			continue
		}
		value, err := patchSync.merge(merged.Value(patchSync.key), prefs.Value(patchSync.key))
		if err != nil {
			return orgErr(400, err.Error(), "PROFILE_INVALID")
		}
		merged.Set(patchSync.key, value)
	}
	var extra []string
	for _, k := range prefs.Keys() {
		if k != "lang" && k != "theme" && k != "display" && k != "appearance" && k != "workbench" && k != "projects" &&
			k != "mind_layout" && k != "home_filter" && k != "home_layout" && k != "seen_version" && k != "highlight_others_reviews" &&
			k != "default_session_access" && k != "session_steer_mode" &&
			k != "shortcuts" && k != "guidance" && k != "onboarding" && k != "editor" && k != "experiments" && k != "token_curve" && k != "plugin_configs" && k != "assistant_task_budget" && k != "sticky_notes" && k != "official_plugins" {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return orgErr(400, "unknown preference: "+strings.Join(extra, ", "), "PROFILE_INVALID")
	}
	return nil
}
