// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import "arkstudio/go/internal/compat/pyjson"

const maxOfficialPlugins = 32

// OfficialPluginsPrefs validates prefs.official_plugins (T-1136 / D-0971):
// a map of official plugin id -> enabled boolean. Explicit null values are
// skipped so standalone callers receive a clean boolean map.
func OfficialPluginsPrefs(value any) (*pyjson.Object, error) {
	return MergeOfficialPluginsPrefs(nil, value)
}

// MergeOfficialPluginsPrefs merges an incoming prefs.official_plugins patch
// into an existing stored object on a per-plugin basis: true/false updates
// that plugin, explicit null deletes it, and unmentioned plugins stay intact.
func MergeOfficialPluginsPrefs(existing, incoming any) (*pyjson.Object, error) {
	bad := func(msg string) (*pyjson.Object, error) { return nil, SyncPrefsError{"official_plugins: " + msg} }
	v, ok := incoming.(*pyjson.Object)
	if !ok || v.Len() > maxOfficialPlugins {
		return bad("must be an object with at most 32 plugins")
	}
	out := OfficialPluginsPrefsLenient(existing)
	if out == nil {
		out = pyjson.NewObject()
	}
	for _, pluginID := range v.Keys() {
		if !pluginConfigIDRe.MatchString(pluginID) {
			return bad("invalid plugin id " + pluginID)
		}
		switch raw := v.Value(pluginID).(type) {
		case nil:
			out.Delete(pluginID)
		case bool:
			out.Set(pluginID, raw)
		default:
			return bad("value for " + pluginID + " must be true, false, or null")
		}
	}
	if out.Len() > maxOfficialPlugins {
		return bad("must be an object with at most 32 plugins")
	}
	return out, nil
}

// OfficialPluginsPrefsLenient cleans a stored prefs.official_plugins
// (nil when absent or entirely invalid; preserves an explicit empty object).
func OfficialPluginsPrefsLenient(value any) *pyjson.Object {
	v, ok := value.(*pyjson.Object)
	if !ok {
		return nil
	}
	if v.Len() == 0 {
		return pyjson.NewObject()
	}
	out := pyjson.NewObject()
	for _, pluginID := range v.Keys() {
		if out.Len() >= maxOfficialPlugins || !pluginConfigIDRe.MatchString(pluginID) {
			continue
		}
		if b, isBool := v.Value(pluginID).(bool); isBool {
			out.Set(pluginID, b)
		}
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}
