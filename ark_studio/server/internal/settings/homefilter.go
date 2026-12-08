// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"sort"

	"arkstudio/go/internal/compat/pyjson"
)

// prefs.home_filter = {"limit", "types", "statuses", "days"}: which nodes
// one person's Home graph shows, the same in every project.  (It used to be
// one filter per project, {project_id: filter}; that shape is still read,
// see HomeFilterFor, and converted on the next save.)  "limit" keeps the
// most recently updated nodes (0 = all of them), "types" / "statuses" keep
// only those values (empty = any), "days" only nodes updated in that many
// days (0 = any time).  The overview applies it on the server, so a large
// project's Home fetches only what it draws.

// HomeFilterLimits are the limits the UI offers (0 = all).
var HomeFilterLimits = []int64{200, 500, 1000, 2000, 0}

// HomeFilterDays are the time windows the UI offers (0 = any time).
var HomeFilterDays = []int64{0, 7, 30, 90}

// DefaultHomeLimit is the limit when a person has not chosen one: Home stays
// fast on large projects (docs/guide/home-overview.md, "Home shows").
const DefaultHomeLimit int64 = 500

const (
	maxHomeFilterProjects = 50
	maxHomeFilterValues   = 40
	maxHomeFilterLimit    = 1_000_000
	maxHomeFilterDays     = 3650
	maxHomeFilterValueLen = 64
)

// HomeFilter is a person's Home graph filter.
type HomeFilter struct {
	Limit    int64
	Types    []string
	Statuses []string
	Days     int64
}

// DefaultHomeFilter is the filter before a person changes anything.
func DefaultHomeFilter() HomeFilter { return HomeFilter{Limit: DefaultHomeLimit} }

// Object is the stored / reported form.
func (f HomeFilter) Object() *pyjson.Object {
	return pyjson.NewObject("limit", f.Limit, "types", stringsAny(f.Types), "statuses", stringsAny(f.Statuses), "days", f.Days)
}

func stringsAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// HomeFilterError is an invalid prefs.home_filter value.
type HomeFilterError struct{ Message string }

func (e HomeFilterError) Error() string { return e.Message }

func homeFilterErr(msg string) error {
	return HomeFilterError{"invalid Home filter preferences: " + msg}
}

func homeInt(v any, lo, hi int64) (int64, bool) {
	n, ok := gdNumberValue(v)
	if !ok || n != float64(int64(n)) {
		return 0, false
	}
	return int64(n), int64(n) >= lo && int64(n) <= hi
}

func homeValues(v any) ([]string, bool) {
	if v == nil {
		return nil, true
	}
	list, ok := v.([]any)
	if !ok || len(list) > maxHomeFilterValues {
		return nil, false
	}
	seen := map[string]bool{}
	var out []string
	for _, item := range list {
		s, ok := item.(string)
		if !ok || s == "" || len([]rune(s)) > maxHomeFilterValueLen || !validProjectID(s) {
			return nil, false
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, true
}

// ParseHomeFilter cleans one filter; strict refuses any invalid
// part, lenient falls back to the default for it.
func ParseHomeFilter(value any, strict bool) (HomeFilter, error) {
	f := DefaultHomeFilter()
	v, ok := value.(*pyjson.Object)
	if !ok || (strict && !onlyKeys(v, "limit", "types", "statuses", "days")) {
		if strict {
			return f, homeFilterErr("the filter has limit, types, statuses and days")
		}
		return f, nil
	}
	if raw, has := v.Get("limit"); has {
		if n, ok := homeInt(raw, 0, maxHomeFilterLimit); ok {
			f.Limit = n
		} else if strict {
			return f, homeFilterErr("limit must be a whole number from 0 (all) up")
		}
	}
	if raw, has := v.Get("days"); has {
		if n, ok := homeInt(raw, 0, maxHomeFilterDays); ok {
			f.Days = n
		} else if strict {
			return f, homeFilterErr("days must be a whole number from 0 (any time) to 3650")
		}
	}
	for _, key := range []string{"types", "statuses"} {
		list, ok := homeValues(v.Value(key))
		if !ok {
			if strict {
				return f, homeFilterErr(key + " must be a list of at most 40 names")
			}
			continue
		}
		if key == "types" {
			f.Types = list
		} else {
			f.Statuses = list
		}
	}
	return f, nil
}

// homeFilterFields are the members of one filter.
var homeFilterFields = []string{"limit", "types", "statuses", "days"}

// IsHomeFilterMap reports whether a stored or patched prefs.home_filter is
// the old per-project map ({project_id: filter}) rather than one filter: a
// filter has only the filter members and none of them is an object.
func IsHomeFilterMap(value any) bool {
	v, ok := value.(*pyjson.Object)
	if !ok {
		return false
	}
	if !onlyKeys(v, homeFilterFields...) {
		return true
	}
	for _, k := range v.Keys() {
		if _, isObj := v.Value(k).(*pyjson.Object); isObj {
			return true
		}
	}
	return false
}

// legacyHomeFilterEntry picks one entry of an old per-project map: the
// project's own, else the first valid one in key order (nil when none).
func legacyHomeFilterEntry(all *pyjson.Object, projectID string) *pyjson.Object {
	if entry, ok := all.Value(projectID).(*pyjson.Object); ok && projectID != "" {
		return entry
	}
	keys := append([]string(nil), all.Keys()...)
	sort.Strings(keys)
	for _, pid := range keys {
		if entry, ok := all.Value(pid).(*pyjson.Object); ok && validProjectID(pid) {
			return entry
		}
	}
	return nil
}

// HomeFilterPrefs cleans a stored prefs.home_filter for GET /api/me
// (lenient).  The one filter comes back in full; an old per-project map is
// returned cleaned in its old shape, so the client can keep the entry of the
// project it has open (home-filter-model.js) and save that as the filter.
func HomeFilterPrefs(value any) *pyjson.Object {
	out := pyjson.NewObject()
	v, ok := value.(*pyjson.Object)
	if !ok {
		return out
	}
	if !IsHomeFilterMap(v) {
		if v.Len() == 0 {
			return out
		}
		f, _ := ParseHomeFilter(v, false)
		return f.Object()
	}
	for _, pid := range v.Keys() {
		if !validProjectID(pid) {
			continue
		}
		if _, ok := v.Value(pid).(*pyjson.Object); !ok {
			continue
		}
		f, _ := ParseHomeFilter(v.Value(pid), false)
		out.Set(pid, f.Object())
	}
	for out.Len() > maxHomeFilterProjects {
		out.Delete(out.Keys()[0])
	}
	return out
}

// HomeFilterFor is the filter a person's Home graph uses in a project: the
// one prefs.home_filter (the same in every project).  An old per-project
// map not converted yet gives the project's entry, else the first one.
// Types or statuses a project does not have simply match nothing there.
func HomeFilterFor(prefs *pyjson.Object, projectID string) HomeFilter {
	if prefs == nil {
		return DefaultHomeFilter()
	}
	stored, ok := prefs.Value("home_filter").(*pyjson.Object)
	if !ok {
		return DefaultHomeFilter()
	}
	if IsHomeFilterMap(stored) {
		stored = legacyHomeFilterEntry(stored, projectID)
		if stored == nil {
			return DefaultHomeFilter()
		}
	}
	f, _ := ParseHomeFilter(stored, false)
	return f
}

// UpdateHomeFilter validates a PATCH /api/me prefs.home_filter value and
// returns what to store: the one filter, or nil for the default (the key
// is then removed).  An old client's per-project patch ({project_id:
// filter | null}) is still accepted: its first filter becomes the one
// filter, all-null restores the default.  Only the new shape is written.
func UpdateHomeFilter(patch any) (*pyjson.Object, error) {
	p, ok := patch.(*pyjson.Object)
	if !ok {
		return nil, homeFilterErr("expected an object with limit, types, statuses and days")
	}
	if IsHomeFilterMap(p) {
		if p.Len() > maxHomeFilterProjects {
			return nil, homeFilterErr("too many projects in one update")
		}
		var entry any
		for _, pid := range p.Keys() {
			if !validProjectID(pid) {
				return nil, homeFilterErr("invalid project id")
			}
			raw := p.Value(pid)
			if raw == nil {
				continue
			}
			if _, err := ParseHomeFilter(raw, true); err != nil {
				return nil, err
			}
			if entry == nil {
				entry = raw
			}
		}
		if entry == nil {
			return nil, nil
		}
		p = entry.(*pyjson.Object)
	}
	f, err := ParseHomeFilter(p, true)
	if err != nil {
		return nil, err
	}
	if f.isDefault() {
		return nil, nil
	}
	return f.Object(), nil
}

func (f HomeFilter) isDefault() bool {
	return f.Limit == DefaultHomeLimit && len(f.Types) == 0 && len(f.Statuses) == 0 && f.Days == 0
}
