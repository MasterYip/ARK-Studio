// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

const (
	maxStickyProjects     = 64
	maxStickyItemsPerProj = 48
	maxStickyNotesBytes   = 128 * 1024
	maxStickyTitleRunes   = 200
	maxStickyExcerptRunes = 360
	maxStickyPathRunes    = 400
	maxStickyShortRunes   = 40
	maxStickyUIDRunes     = 512
)

var (
	stickyProjectIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)
	stickySizes       = map[string]bool{"auto": true, "1x1": true, "2x1": true, "1x2": true, "2x2": true}
	stickyColors      = map[string]bool{"neutral": true, "amber": true, "mint": true, "sky": true, "rose": true}
)

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max])
	}
	return string(r)
}

func normalizeStickyItem(raw any) (*pyjson.Object, bool) {
	o, ok := raw.(*pyjson.Object)
	if !ok || o == nil {
		return nil, false
	}
	uid := truncateRunes(pyjson.Str(o.Value("uid")), maxStickyUIDRunes)
	if uid == "" {
		uid = truncateRunes(pyjson.Str(o.Value("id")), maxStickyUIDRunes)
	}
	if uid == "" {
		return nil, false
	}
	kind := "unit"
	if pyjson.Str(o.Value("kind")) == "resource" {
		kind = "resource"
	}
	size := strings.TrimSpace(pyjson.Str(o.Value("size")))
	if !stickySizes[size] {
		size = "auto"
	}
	color := strings.TrimSpace(pyjson.Str(o.Value("color")))
	if !stickyColors[color] {
		color = "neutral"
	}
	title := truncateRunes(pyjson.Str(o.Value("title")), maxStickyTitleRunes)
	if title == "" {
		title = uid
	}
	typ := truncateRunes(pyjson.Str(o.Value("type")), maxStickyShortRunes)
	if typ == "" {
		if kind == "resource" {
			typ = "resource"
		} else {
			typ = "note"
		}
	}
	status := truncateRunes(pyjson.Str(o.Value("status")), maxStickyShortRunes)
	excerpt := truncateRunes(pyjson.Str(o.Value("excerpt")), maxStickyExcerptRunes)
	path := ""
	if kind == "resource" {
		path = truncateRunes(pyjson.Str(o.Value("path")), maxStickyPathRunes)
	}
	pinnedAt := int64Of(o.Value("pinnedAt"))
	updatedAt := int64Of(o.Value("updatedAt"))
	if updatedAt == 0 {
		updatedAt = pinnedAt
	}
	return pyjson.NewObject(
		"uid", uid,
		"kind", kind,
		"title", title,
		"type", typ,
		"status", status,
		"excerpt", excerpt,
		"color", color,
		"size", size,
		"livingDoc", pyjson.Truthy(o.Value("livingDoc")),
		"path", path,
		"pinnedAt", pinnedAt,
		"updatedAt", updatedAt,
	), true
}

func int64Of(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func normalizeStickyProjectState(raw any) (*pyjson.Object, bool) {
	o, ok := raw.(*pyjson.Object)
	if !ok || o == nil {
		return nil, false
	}
	rawItems, ok := o.Value("items").([]any)
	if !ok {
		return nil, false
	}
	seen := make(map[string]bool, len(rawItems))
	items := make([]any, 0, min(len(rawItems), maxStickyItemsPerProj))
	for _, entry := range rawItems {
		item, ok := normalizeStickyItem(entry)
		if !ok {
			continue
		}
		uid := pyjson.Str(item.Value("uid"))
		if seen[uid] {
			continue
		}
		seen[uid] = true
		items = append(items, item)
		if len(items) >= maxStickyItemsPerProj {
			break
		}
	}
	return pyjson.NewObject("version", int64(1), "items", items), true
}

// StickyNotesPrefs validates prefs.sticky_notes (T-1098): project-keyed pinned
// sticky-note items and card layout (color, size, order). Empty object is
// preserved so unpinning everything syncs cleanly across devices.
func StickyNotesPrefs(value any) (*pyjson.Object, error) {
	return MergeStickyNotesPrefs(nil, value)
}

// MergeStickyNotesPrefs merges an incoming prefs.sticky_notes patch into the
// existing stored map per projectId (T-1136): a state object replaces that
// project's entry, explicit null deletes that project, and unmentioned
// projects remain untouched so concurrent edits on different projects merge.
func MergeStickyNotesPrefs(existing, incoming any) (*pyjson.Object, error) {
	bad := func(msg string) (*pyjson.Object, error) { return nil, SyncPrefsError{"sticky_notes: " + msg} }
	v, ok := incoming.(*pyjson.Object)
	if !ok || v.Len() > maxStickyProjects {
		return bad("must be an object with at most 64 projects")
	}
	out := StickyNotesPrefsLenient(existing)
	if out == nil {
		out = pyjson.NewObject()
	}
	for _, pid := range v.Keys() {
		if !stickyProjectIDRe.MatchString(pid) {
			return bad("invalid project id " + pid)
		}
		raw := v.Value(pid)
		if raw == nil {
			out.Delete(pid)
			continue
		}
		st, ok := normalizeStickyProjectState(raw)
		if !ok {
			return bad("state for " + pid + " must be an object with an items array")
		}
		out.Set(pid, st)
	}
	if out.Len() > maxStickyProjects {
		return bad("must be an object with at most 64 projects")
	}
	if len(pyjson.Dumps(out)) > maxStickyNotesBytes {
		return bad("too large")
	}
	return out, nil
}

// StickyNotesPrefsLenient cleans a stored prefs.sticky_notes (nil when absent
// or entirely invalid; preserves an explicit empty object).
func StickyNotesPrefsLenient(value any) *pyjson.Object {
	v, ok := value.(*pyjson.Object)
	if !ok {
		return nil
	}
	if v.Len() == 0 {
		return pyjson.NewObject()
	}
	out := pyjson.NewObject()
	for _, pid := range v.Keys() {
		if out.Len() >= maxStickyProjects || !stickyProjectIDRe.MatchString(pid) {
			continue
		}
		st, ok := normalizeStickyProjectState(v.Value(pid))
		if !ok {
			continue
		}
		out.Set(pid, st)
	}
	if len(pyjson.Dumps(out)) > maxStickyNotesBytes {
		return nil
	}
	return out
}
