// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
)

// Personal preferences that used to stay in one browser and now follow the
// account (users.prefs_json):
//
//	prefs.shortcuts = {"actions": {name: keys}, "tags": {tag: keys}}
//	  keyboard shortcuts that differ from the defaults (web/js/shortcuts.js)
//	  and the tag shortcuts;
//	prefs.guidance = {"status": "new"|"paused"|"dismissed"|"completed", "step": n}
//	  the guided tour's progress (web/js/guidance-model.js);
//	prefs.onboarding = {"completed_at": "<iso-timestamp>"}
//	  Phase 1 setup walkthrough completion marker (web/js/onboarding-flow-model.js);
//	prefs.editor = {"view_first": bool, "auto_reveal": bool, "sync_scroll": bool}
//	  how the Editor opens files, reveals them in the Explorer and syncs
//	  source and preview scrolling (web/js/synced-switches.js);
//	prefs.experiments = {"agent_messages": bool}
//	  experimental features (agent_messages: on unless set to false).
//
// In editor and experiments only the switches a person set are stored; a
// missing one has its default and a null member is dropped.
// Each value replaces the stored one; null clears it.  An empty shortcuts
// object is kept (it records "all defaults" so another browser's old copy
// is not uploaded again).

const (
	maxShortcutActions = 100
	maxShortcutTags    = 100
	maxShortcutKeys    = 64
	maxShortcutTagLen  = 100
	maxShortcutsBytes  = 16 * 1024
	maxGuidanceStep    = 50
)

var shortcutActionRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// SyncPrefsError is an invalid synced preference value.
type SyncPrefsError struct{ Message string }

func (e SyncPrefsError) Error() string { return e.Message }

func visibleText(s string, max int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return r < 32 || r == 127 })
}

// ShortcutPrefs validates prefs.shortcuts and returns its stored form.
func ShortcutPrefs(value any) (*pyjson.Object, error) {
	bad := func(msg string) (*pyjson.Object, error) { return nil, SyncPrefsError{"shortcuts: " + msg} }
	v, ok := value.(*pyjson.Object)
	if !ok || !onlyKeys(v, "actions", "tags") {
		return bad("must be an object with actions and tags")
	}
	out := pyjson.NewObject()
	if raw := v.Value("actions"); raw != nil {
		actions, ok := raw.(*pyjson.Object)
		if !ok || actions.Len() > maxShortcutActions {
			return bad("actions must be an object with at most 100 entries")
		}
		clean := pyjson.NewObject()
		for _, name := range actions.Keys() {
			keys, isStr := actions.Value(name).(string)
			if !shortcutActionRe.MatchString(name) || !isStr || !visibleText(keys, maxShortcutKeys) {
				return bad("invalid shortcut for " + name)
			}
			clean.Set(name, keys)
		}
		if clean.Len() > 0 {
			out.Set("actions", clean)
		}
	}
	if raw := v.Value("tags"); raw != nil {
		tags, ok := raw.(*pyjson.Object)
		if !ok || tags.Len() > maxShortcutTags {
			return bad("tags must be an object with at most 100 entries")
		}
		clean := pyjson.NewObject()
		for _, tag := range tags.Keys() {
			keys, isStr := tags.Value(tag).(string)
			name := strings.TrimSpace(tag)
			if name == "" || !visibleText(name, maxShortcutTagLen) || !isStr || keys == "" || !visibleText(keys, maxShortcutKeys) {
				return bad("invalid tag shortcut")
			}
			clean.Set(name, keys)
		}
		if clean.Len() > 0 {
			out.Set("tags", clean)
		}
	}
	if len(pyjson.Dumps(out)) > maxShortcutsBytes {
		return bad("too large")
	}
	return out, nil
}

var guidanceStatuses = map[string]bool{"new": true, "paused": true, "dismissed": true, "completed": true}

// GuidancePrefs validates prefs.guidance and returns its stored form.
func GuidancePrefs(value any) (*pyjson.Object, error) {
	v, ok := value.(*pyjson.Object)
	if !ok || !onlyKeys(v, "status", "step") {
		return nil, SyncPrefsError{"guidance must be an object with status and step"}
	}
	status, _ := v.Value("status").(string)
	if !guidanceStatuses[status] {
		return nil, SyncPrefsError{"guidance status must be new, paused, dismissed or completed"}
	}
	var step int64
	switch n := v.Value("step").(type) {
	case nil:
	case int64:
		step = n
	case float64:
		if n != float64(int64(n)) {
			return nil, SyncPrefsError{"guidance step must be a whole number"}
		}
		step = int64(n)
	default:
		return nil, SyncPrefsError{"guidance step must be a whole number"}
	}
	if step < 0 || step > maxGuidanceStep {
		return nil, SyncPrefsError{"guidance step is out of range"}
	}
	return pyjson.NewObject("status", status, "step", step), nil
}

// OnboardingPrefs validates prefs.onboarding (Phase 1 setup walkthrough state)
// and returns its stored form.
func OnboardingPrefs(value any) (*pyjson.Object, error) {
	v, ok := value.(*pyjson.Object)
	if !ok || !onlyKeys(v, "completed_at") {
		return nil, SyncPrefsError{"onboarding must be an object with completed_at"}
	}
	out := pyjson.NewObject()
	switch raw := v.Value("completed_at").(type) {
	case nil:
	case string:
		s := strings.TrimSpace(raw)
		if s != "" {
			if !visibleText(s, 64) {
				return nil, SyncPrefsError{"onboarding completed_at is invalid"}
			}
			out.Set("completed_at", s)
		}
	default:
		return nil, SyncPrefsError{"onboarding completed_at must be a string"}
	}
	return out, nil
}

// Switches of prefs.editor and prefs.experiments.
var (
	editorSwitches     = []string{"view_first", "auto_reveal", "sync_scroll"}
	experimentSwitches = []string{"agent_messages"}
)

// switchPrefs validates an object of on/off switches: only the given names,
// each true, false or null (dropped).  The fixed names keep it small.
func switchPrefs(label string, names []string, value any) (*pyjson.Object, error) {
	v, ok := value.(*pyjson.Object)
	if !ok || !onlyKeys(v, names...) {
		return nil, SyncPrefsError{label + " must be an object with " + strings.Join(names, ", ")}
	}
	out := pyjson.NewObject()
	for _, name := range names {
		switch x := v.Value(name).(type) {
		case nil:
		case bool:
			out.Set(name, x)
		default:
			return nil, SyncPrefsError{label + " " + name + " must be true or false"}
		}
	}
	return out, nil
}

// lenientSwitches is the read path: the valid switches of a stored object
// (nil when it is not an object).
func lenientSwitches(names []string, value any) *pyjson.Object {
	v, ok := value.(*pyjson.Object)
	if !ok {
		return nil
	}
	out := pyjson.NewObject()
	for _, name := range names {
		if b, isBool := v.Value(name).(bool); isBool {
			out.Set(name, b)
		}
	}
	return out
}

// EditorPrefs validates prefs.editor and returns its stored form.
func EditorPrefs(value any) (*pyjson.Object, error) {
	return switchPrefs("editor", editorSwitches, value)
}

// ExperimentPrefs validates prefs.experiments and returns its stored form.
func ExperimentPrefs(value any) (*pyjson.Object, error) {
	return switchPrefs("experiments", experimentSwitches, value)
}

// EditorPrefsLenient cleans a stored prefs.editor (nil when absent).
func EditorPrefsLenient(value any) *pyjson.Object { return lenientSwitches(editorSwitches, value) }

// ExperimentPrefsLenient cleans a stored prefs.experiments (nil when absent).
func ExperimentPrefsLenient(value any) *pyjson.Object {
	return lenientSwitches(experimentSwitches, value)
}

var (
	tokenCurveYScales = map[string]bool{"linear": true, "sqrt": true, "log": true}
	tokenCurveStyles  = map[string]bool{"monotone": true, "linear": true}
	tokenCurveWindows = map[string]bool{"6h": true, "24h": true, "3d": true, "7d": true}
	tokenCurveAllKeys = []string{"smoothing", "y_scale", "curve_style", "show_total", "max_lines", "default_window"}
)

func parseCurveInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		if n != float64(int64(n)) {
			return 0, false
		}
		return int64(n), true
	default:
		return 0, false
	}
}

func parseCurveFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}

// TokenCurvePrefs validates prefs.token_curve (T-1059, synced across Web,
// Desktop, and Android APK).
func TokenCurvePrefs(value any) (*pyjson.Object, error) {
	v, ok := value.(*pyjson.Object)
	if !ok || !onlyKeys(v, tokenCurveAllKeys...) {
		return nil, SyncPrefsError{"token_curve must be an object with smoothing, y_scale, curve_style, show_total, max_lines, default_window"}
	}
	out := pyjson.NewObject()
	if raw := v.Value("smoothing"); raw != nil {
		f, ok := parseCurveFloat(raw)
		if !ok || f < 0 || f > 0.95 {
			return nil, SyncPrefsError{"token_curve smoothing must be between 0 and 0.95"}
		}
		out.Set("smoothing", f)
	}
	if raw := v.Value("y_scale"); raw != nil {
		s, ok := raw.(string)
		if !ok || !tokenCurveYScales[s] {
			return nil, SyncPrefsError{"token_curve y_scale must be linear, sqrt, or log"}
		}
		out.Set("y_scale", s)
	}
	if raw := v.Value("curve_style"); raw != nil {
		s, ok := raw.(string)
		if !ok || !tokenCurveStyles[s] {
			return nil, SyncPrefsError{"token_curve curve_style must be monotone or linear"}
		}
		out.Set("curve_style", s)
	}
	if raw := v.Value("show_total"); raw != nil {
		b, ok := raw.(bool)
		if !ok {
			return nil, SyncPrefsError{"token_curve show_total must be true or false"}
		}
		out.Set("show_total", b)
	}
	if raw := v.Value("max_lines"); raw != nil {
		n, ok := parseCurveInt(raw)
		if !ok || n < 3 || n > 12 {
			return nil, SyncPrefsError{"token_curve max_lines must be an integer between 3 and 12"}
		}
		out.Set("max_lines", n)
	}
	if raw := v.Value("default_window"); raw != nil {
		s, ok := raw.(string)
		if !ok || !tokenCurveWindows[s] {
			return nil, SyncPrefsError{"token_curve default_window must be 6h, 24h, 3d, or 7d"}
		}
		out.Set("default_window", s)
	}
	return out, nil
}

// TokenCurvePrefsLenient cleans a stored prefs.token_curve (nil when absent).
func TokenCurvePrefsLenient(value any) *pyjson.Object {
	v, ok := value.(*pyjson.Object)
	if !ok {
		return nil
	}
	out := pyjson.NewObject()
	if f, ok := parseCurveFloat(v.Value("smoothing")); ok && f >= 0 && f <= 0.95 {
		out.Set("smoothing", f)
	}
	if s, ok := v.Value("y_scale").(string); ok && tokenCurveYScales[s] {
		out.Set("y_scale", s)
	}
	if s, ok := v.Value("curve_style").(string); ok && tokenCurveStyles[s] {
		out.Set("curve_style", s)
	}
	if b, ok := v.Value("show_total").(bool); ok {
		out.Set("show_total", b)
	}
	if n, ok := parseCurveInt(v.Value("max_lines")); ok && n >= 3 && n <= 12 {
		out.Set("max_lines", n)
	}
	if s, ok := v.Value("default_window").(string); ok && tokenCurveWindows[s] {
		out.Set("default_window", s)
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}

const (
	maxPluginConfigs       = 64
	maxPluginConfigKeys    = 64
	maxPluginConfigStrLen  = 1000
	maxFallbackChainStrLen = 4096
	maxPluginConfigsBytes  = 32 * 1024
)

var (
	pluginConfigIDRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}[a-z0-9]$`)
	pluginConfigKeyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,80}$`)
)

func pluginConfigTextOK(pluginID, key, s string) bool {
	if pluginID == "fallback-chain" && key == "chain" {
		if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxFallbackChainStrLen {
			return false
		}
		return !strings.ContainsFunc(s, func(r rune) bool {
			return (r < 32 && r != '\n' && r != '\r' && r != '\t') || r == 127
		})
	}
	return visibleText(s, maxPluginConfigStrLen)
}

func normalizePluginConfigScalar(pluginID, key string, value any) (any, bool) {
	switch x := value.(type) {
	case bool:
		return x, true
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, false
		}
		return x, true
	case string:
		if !pluginConfigTextOK(pluginID, key, x) {
			return nil, false
		}
		return x, true
	default:
		return nil, false
	}
}

// PluginConfigPrefs validates prefs.plugin_configs (T-1066 / D-0911, VS Code
// Settings Sync model: non-default overrides keyed by plugin id). An empty
// object is preserved so resetting all plugins to defaults syncs cleanly.
func PluginConfigPrefs(value any) (*pyjson.Object, error) {
	bad := func(msg string) (*pyjson.Object, error) { return nil, SyncPrefsError{"plugin_configs: " + msg} }
	v, ok := value.(*pyjson.Object)
	if !ok || v.Len() > maxPluginConfigs {
		return bad("must be an object with at most 64 plugins")
	}
	out := pyjson.NewObject()
	for _, pluginID := range v.Keys() {
		if !pluginConfigIDRe.MatchString(pluginID) {
			return bad("invalid plugin id " + pluginID)
		}
		raw := v.Value(pluginID)
		if raw == nil {
			continue
		}
		entries, ok := raw.(*pyjson.Object)
		if !ok || entries.Len() > maxPluginConfigKeys {
			return bad("entries for " + pluginID + " must be an object with at most 64 keys")
		}
		clean := pyjson.NewObject()
		for _, key := range entries.Keys() {
			if !pluginConfigKeyRe.MatchString(key) {
				return bad("invalid key " + key + " for " + pluginID)
			}
			rv := entries.Value(key)
			if rv == nil {
				continue
			}
			sv, ok := normalizePluginConfigScalar(pluginID, key, rv)
			if !ok {
				return bad("invalid value for " + pluginID + "." + key)
			}
			clean.Set(key, sv)
		}
		if clean.Len() > 0 {
			out.Set(pluginID, clean)
		}
	}
	if len(pyjson.Dumps(out)) > maxPluginConfigsBytes {
		return bad("too large")
	}
	return out, nil
}

// PluginConfigPrefsLenient cleans a stored prefs.plugin_configs (nil when absent
// or entirely invalid; preserves an explicit empty object).
func PluginConfigPrefsLenient(value any) *pyjson.Object {
	v, ok := value.(*pyjson.Object)
	if !ok {
		return nil
	}
	if v.Len() == 0 {
		return pyjson.NewObject()
	}
	out := pyjson.NewObject()
	for _, pluginID := range v.Keys() {
		if out.Len() >= maxPluginConfigs || !pluginConfigIDRe.MatchString(pluginID) {
			continue
		}
		entries, ok := v.Value(pluginID).(*pyjson.Object)
		if !ok {
			continue
		}
		clean := pyjson.NewObject()
		for _, key := range entries.Keys() {
			if clean.Len() >= maxPluginConfigKeys || !pluginConfigKeyRe.MatchString(key) {
				continue
			}
			if sv, ok := normalizePluginConfigScalar(pluginID, key, entries.Value(key)); ok {
				clean.Set(key, sv)
			}
		}
		if clean.Len() > 0 {
			out.Set(pluginID, clean)
		}
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}
