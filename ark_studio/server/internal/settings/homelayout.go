// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"math"
	"regexp"
	"sort"

	"arkstudio/go/internal/compat/pyjson"
)

// Go-only (T-0865 / T-0873 / D-0749): Home layout preference, profile
// prefs.home_layout. Two wire versions are accepted:
//
//	v1: {"v": 1, "order": [widget id…], "hidden": [widget id…],
//	     "feed": {"simple": mode, "full": mode}}
//	v2: {"v": 2, "widgets": [{"id", "x", "y", "w", "h", "hidden"}],
//	     "feed": {"simple": mode, "full": mode}, "preset"?: preset,
//	     "autoFillWidth"?: bool, "autoFillHeight"?: bool}
//
// Python refuses the unknown preference (tests/python/contract/go_only.py
// FIXES "profile-home-layout").
//
// The default layout lives in the web client (web/js/home-layout-model.js);
// the server validates and echoes what the user saved. Hidden widgets are
// preserved for the widget library without colliding with visible widgets;
// "feed" is always an exclusive full-width row (x=0, w=12) separating upper
// and lower free-form widget zones, compacted deterministically with zero
// overlaps.

const (
	homeLayoutVersion    = 1
	homeLayoutVersionV2  = 2
	maxHomeLayoutEntries = 64
	maxHomeLayoutBytes   = 8192
	maxHomeLayoutColumns = 12
	maxHomeLayoutRows    = 400
	maxHomeLayoutHeight  = 24
)

var (
	homeLayoutIDRe             = regexp.MustCompile(`\A[a-z][a-z0-9_-]{0,31}\z`)
	homeLayoutPluginWidgetIDRe = regexp.MustCompile(`\Aplugin:[a-z][a-z0-9-]{1,28}[a-z0-9]:[a-z][a-z0-9_-]{0,31}\z`)
	homeLayoutFeedKind         = map[string]bool{"reading": true, "waterfall": true, "lines": true}
	homeLayoutPresets          = map[string]bool{"original": true, "current": true, "compact": true, "custom": true}
)

// homeLayoutWidgetSpec is the v2 widget whitelist with structural minimum and
// maximum supported shapes; feed is always an exclusive full-width row, and
// starter/checklist are built-in full-width onboarding banners.
type homeLayoutWidgetSpec struct {
	minW, maxW       int
	minH, maxH       int
	exclusiveRow     bool
	builtInFullWidth bool
	order            int
}

var homeLayoutV2Widgets = map[string]homeLayoutWidgetSpec{
	"hero":         {minW: 2, maxW: 12, minH: 2, maxH: 5, order: 0},
	"pulse":        {minW: 2, maxW: 12, minH: 2, maxH: 5, order: 1},
	"starter":      {minW: 12, maxW: 12, minH: 2, maxH: 5, builtInFullWidth: true, order: 2},
	"agents":       {minW: 2, maxW: 12, minH: 3, maxH: 8, order: 3},
	"gpu":          {minW: 2, maxW: 12, minH: 3, maxH: 8, order: 4},
	"devices":      {minW: 2, maxW: 12, minH: 3, maxH: 8, order: 5},
	"quota_health": {minW: 2, maxW: 12, minH: 2, maxH: 3, order: 6},
	"cost_budget":  {minW: 2, maxW: 12, minH: 2, maxH: 4, order: 7},
	"checklist":    {minW: 12, maxW: 12, minH: 3, maxH: 7, builtInFullWidth: true, order: 8},
	"feed":         {minW: 12, maxW: 12, minH: 6, maxH: 12, exclusiveRow: true, order: 9},
	"pipeline":     {minW: 2, maxW: 12, minH: 3, maxH: 5, order: 10},
	"team":         {minW: 2, maxW: 12, minH: 2, maxH: 6, order: 11},
	"due":          {minW: 2, maxW: 12, minH: 2, maxH: 7, order: 12},
	"research":     {minW: 2, maxW: 12, minH: 2, maxH: 6, order: 13},
	"support":      {minW: 2, maxW: 12, minH: 2, maxH: 6, order: 14},
	"activity":     {minW: 2, maxW: 12, minH: 2, maxH: 7, order: 15},
}

// homeLayoutPluginWidgetSpec defines the structural envelope allowed for
// third-party plugin home widgets ("plugin:<plugin-id>:<widget-id>", T-1008).
// Plugins can never claim exclusiveRow or builtInFullWidth.
var homeLayoutPluginWidgetSpec = homeLayoutWidgetSpec{
	minW: 2, maxW: 12, minH: 2, maxH: 12, order: 1000,
}

func homeLayoutWidgetSpecFor(id string) (homeLayoutWidgetSpec, bool) {
	if spec, ok := homeLayoutV2Widgets[id]; ok {
		return spec, true
	}
	if homeLayoutPluginWidgetIDRe.MatchString(id) {
		return homeLayoutPluginWidgetSpec, true
	}
	return homeLayoutWidgetSpec{}, false
}

func homeLayoutWidgetOrder(id string) int {
	spec, ok := homeLayoutWidgetSpecFor(id)
	if !ok {
		return 10000
	}
	return spec.order
}

func isValidHomeLayoutID(id string) bool {
	return homeLayoutIDRe.MatchString(id) || homeLayoutPluginWidgetIDRe.MatchString(id)
}

const (
	defaultHomeFeedSimple = "reading"
	defaultHomeFeedFull   = "lines"
)

// HomeLayoutError is an invalid prefs.home_layout value.
type HomeLayoutError struct{ Message string }

func (e HomeLayoutError) Error() string {
	if e.Message == "" {
		return "invalid home layout preferences"
	}
	return "invalid home layout preferences: " + e.Message
}

func homeLayoutErr(msg string) error { return HomeLayoutError{msg} }

func homeLayoutVersionIs(v any, want int) bool {
	switch x := v.(type) {
	case int64:
		return x == int64(want)
	case float64:
		return x == float64(want)
	}
	return false
}

func homeLayoutInt(v any) (int, bool) {
	switch x := v.(type) {
	case int64:
		return int(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x != math.Trunc(x) {
			return 0, false
		}
		return int(x), true
	}
	return 0, false
}

func homeLayoutIDList(value any, strict, hidden bool) ([]any, bool) {
	if value == nil {
		return []any{}, true
	}
	items, ok := value.([]any)
	if !ok {
		if strict {
			return nil, false
		}
		return []any{}, true
	}
	if strict && len(items) > maxHomeLayoutEntries {
		return nil, false
	}
	out := []any{}
	seen := map[string]bool{}
	for _, item := range items {
		s, ok := item.(string)
		if !ok || !isValidHomeLayoutID(s) || (hidden && s == "feed") {
			if strict {
				return nil, false
			}
			continue
		}
		if seen[s] {
			if strict {
				return nil, false
			}
			continue
		}
		if len(out) >= maxHomeLayoutEntries {
			if strict {
				return nil, false
			}
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, true
}

func homeLayoutFeed(value any, strict bool) (*pyjson.Object, error) {
	out := pyjson.NewObject("simple", defaultHomeFeedSimple, "full", defaultHomeFeedFull)
	if value == nil {
		return out, nil
	}
	obj, ok := value.(*pyjson.Object)
	if !ok || (strict && !onlyKeys(obj, "simple", "full")) {
		return nil, homeLayoutErr("feed must be an object with simple and full")
	}
	for _, key := range []string{"simple", "full"} {
		raw, has := obj.Get(key)
		if !has || raw == nil {
			continue
		}
		mode, ok := raw.(string)
		if !ok || !homeLayoutFeedKind[mode] {
			if strict {
				return nil, homeLayoutErr("feed." + key + " must be reading, waterfall or lines")
			}
			continue
		}
		out.Set(key, mode)
	}
	return out, nil
}

type homeLayoutValue struct {
	id         string
	x, y, w, h int
	hidden     bool
}

func homeLayoutOverlap(a, b homeLayoutValue) bool {
	return a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y
}

func homeLayoutPackGroup(items []*homeLayoutValue, startY int) int {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].y != items[j].y {
			return items[i].y < items[j].y
		}
		if items[i].x != items[j].x {
			return items[i].x < items[j].x
		}
		oi, oj := homeLayoutWidgetOrder(items[i].id), homeLayoutWidgetOrder(items[j].id)
		if oi != oj {
			return oi < oj
		}
		return items[i].id < items[j].id
	})
	placed := make([]*homeLayoutValue, 0, len(items))
	for _, w := range items {
		if w.y < startY {
			w.y = startY
		}
		for moved, guard := true, 0; moved && guard < maxHomeLayoutRows; guard++ {
			moved = false
			for _, p := range placed {
				if homeLayoutOverlap(*w, *p) {
					next := p.y + p.h
					if next > w.y {
						w.y = next
						moved = true
					}
				}
			}
		}
		placed = append(placed, w)
	}
	// Compact vertically upward to match the client's zero-gap compaction.
	sort.SliceStable(placed, func(i, j int) bool {
		if placed[i].y != placed[j].y {
			return placed[i].y < placed[j].y
		}
		if placed[i].x != placed[j].x {
			return placed[i].x < placed[j].x
		}
		oi, oj := homeLayoutWidgetOrder(placed[i].id), homeLayoutWidgetOrder(placed[j].id)
		if oi != oj {
			return oi < oj
		}
		return placed[i].id < placed[j].id
	})
	settled := make([]*homeLayoutValue, 0, len(placed))
	maxBottom := startY
	for _, w := range placed {
		minY := startY
		for _, p := range settled {
			if w.x < p.x+p.w && w.x+w.w > p.x && p.y+p.h > minY {
				minY = p.y + p.h
			}
		}
		if minY+w.h > maxHomeLayoutRows {
			minY = maxHomeLayoutRows - w.h
			if minY < 0 {
				minY = 0
			}
		}
		w.y = minY
		if w.y+w.h > maxBottom {
			maxBottom = w.y + w.h
		}
		settled = append(settled, w)
	}
	return maxBottom
}

// homeLayoutResolveOverlaps packs visible widgets cleanly above and below the
// exclusive full-width feed band while leaving hidden widgets untouched.
func homeLayoutResolveOverlaps(widgets []homeLayoutValue) []homeLayoutValue {
	out := make([]homeLayoutValue, len(widgets))
	copy(out, widgets)
	var feed *homeLayoutValue
	for i := range out {
		if out[i].id == "feed" {
			feed = &out[i]
			feed.x = 0
			feed.w = maxHomeLayoutColumns
			feed.hidden = false
			break
		}
	}
	if feed == nil {
		visible := make([]*homeLayoutValue, 0, len(out))
		for i := range out {
			if !out[i].hidden {
				visible = append(visible, &out[i])
			}
		}
		homeLayoutPackGroup(visible, 0)
		return out
	}
	upper := make([]*homeLayoutValue, 0, len(out))
	lower := make([]*homeLayoutValue, 0, len(out))
	for i := range out {
		if out[i].id == "feed" || out[i].hidden {
			continue
		}
		if out[i].y < feed.y {
			upper = append(upper, &out[i])
		} else {
			lower = append(lower, &out[i])
		}
	}
	upperBottom := homeLayoutPackGroup(upper, 0)
	feed.y = upperBottom
	if feed.y+feed.h > maxHomeLayoutRows {
		feed.y = maxHomeLayoutRows - feed.h
		if feed.y < 0 {
			feed.y = 0
		}
	}
	homeLayoutPackGroup(lower, feed.y+feed.h)
	return out
}

func homeLayoutPrefsV1(obj *pyjson.Object, strict bool) (*pyjson.Object, error) {
	if strict && !onlyKeys(obj, "v", "order", "hidden", "feed") {
		return nil, homeLayoutErr("unknown member (only v, order, hidden and feed)")
	}
	order, okOrder := homeLayoutIDList(obj.Value("order"), strict, false)
	hidden, okHidden := homeLayoutIDList(obj.Value("hidden"), strict, true)
	if !okOrder || !okHidden {
		return nil, homeLayoutErr("order and hidden must be lists of at most 64 unique widget ids")
	}
	feed, err := homeLayoutFeed(obj.Value("feed"), strict)
	if err != nil {
		return nil, err
	}
	out := pyjson.NewObject("v", int64(homeLayoutVersion), "order", order, "hidden", hidden, "feed", feed)
	if len(pyjson.DumpsASCII(out)) > maxHomeLayoutBytes {
		if strict {
			return nil, homeLayoutErr("the layout is too large (at most 8192 bytes)")
		}
		return pyjson.NewObject(), nil
	}
	return out, nil
}

func homeLayoutPrefsV2(obj *pyjson.Object, strict bool) (*pyjson.Object, error) {
	if strict && !onlyKeys(obj, "v", "widgets", "feed", "preset", "autoFillWidth", "autoFillHeight") {
		return nil, homeLayoutErr("unknown member (only v, widgets, feed, preset, autoFillWidth and autoFillHeight)")
	}
	rawWidgets, hasWidgets := obj.Get("widgets")
	items, ok := rawWidgets.([]any)
	if !hasWidgets || !ok {
		if strict {
			return nil, homeLayoutErr("widgets must be a list of widgets")
		}
		return pyjson.NewObject(), nil
	}
	if strict && len(items) > maxHomeLayoutEntries {
		return nil, homeLayoutErr("widgets must be a list of at most 64 widgets")
	}
	values := make([]homeLayoutValue, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		wobj, ok := item.(*pyjson.Object)
		if !ok {
			if strict {
				return nil, homeLayoutErr("each widget must be an object")
			}
			continue
		}
		if strict && !onlyKeys(wobj, "id", "x", "y", "w", "h", "hidden") {
			return nil, homeLayoutErr("widget has an unknown member (only id, x, y, w, h and hidden)")
		}
		id, ok := wobj.Value("id").(string)
		spec, known := homeLayoutWidgetSpecFor(id)
		if !ok || !known {
			if strict {
				return nil, homeLayoutErr("unknown widget id")
			}
			continue
		}
		if seen[id] {
			if strict {
				return nil, homeLayoutErr("duplicate widget id: " + id)
			}
			continue
		}
		x, okX := homeLayoutInt(wobj.Value("x"))
		y, okY := homeLayoutInt(wobj.Value("y"))
		w, okW := homeLayoutInt(wobj.Value("w"))
		h, okH := homeLayoutInt(wobj.Value("h"))
		if !okX || !okY || !okW || !okH {
			if strict {
				return nil, homeLayoutErr("widget x, y, w and h must be integers")
			}
			continue
		}
		hidden := false
		if rawHidden, has := wobj.Get("hidden"); has && rawHidden != nil {
			b, ok := rawHidden.(bool)
			if !ok {
				if strict {
					return nil, homeLayoutErr("widget hidden must be true or false")
				}
			} else {
				hidden = b
			}
		}
		if id == "feed" && hidden {
			if strict {
				return nil, homeLayoutErr("feed cannot be hidden")
			}
			hidden = false
		}
		maxW := spec.maxW
		if maxW <= 0 || maxW > maxHomeLayoutColumns {
			maxW = maxHomeLayoutColumns
		}
		maxH := spec.maxH
		if maxH <= 0 || maxH > maxHomeLayoutHeight {
			maxH = maxHomeLayoutHeight
		}
		if spec.builtInFullWidth {
			hidden = false
		}
		fixedFull := spec.exclusiveRow || spec.builtInFullWidth
		outOfRange := w < spec.minW || w > maxW || h < spec.minH || h > maxH ||
			x < 0 || x >= maxHomeLayoutColumns || y < 0 || y >= maxHomeLayoutRows ||
			x+w > maxHomeLayoutColumns || y+h > maxHomeLayoutRows ||
			(fixedFull && (x != 0 || w != maxHomeLayoutColumns))
		if outOfRange {
			if strict {
				return nil, homeLayoutErr("widget coordinates or size out of range")
			}
			if fixedFull {
				x = 0
				w = maxHomeLayoutColumns
			} else {
				if w < spec.minW {
					w = spec.minW
				}
				if w > maxW {
					w = maxW
				}
				if x < 0 {
					x = 0
				}
				if x+w > maxHomeLayoutColumns {
					x = maxHomeLayoutColumns - w
				}
				if x < 0 {
					x = 0
				}
			}
			if h < spec.minH {
				h = spec.minH
			}
			if h > maxH {
				h = maxH
			}
			if y < 0 {
				y = 0
			}
			if y+h > maxHomeLayoutRows {
				y = maxHomeLayoutRows - h
			}
			if y < 0 {
				y = 0
			}
		}
		seen[id] = true
		values = append(values, homeLayoutValue{id: id, x: x, y: y, w: w, h: h, hidden: hidden})
		if len(values) >= maxHomeLayoutEntries {
			break
		}
	}
	values = homeLayoutResolveOverlaps(values)
	widgets := make([]any, 0, len(values))
	for _, w := range values {
		widgets = append(widgets, pyjson.NewObject(
			"id", w.id, "x", int64(w.x), "y", int64(w.y), "w", int64(w.w), "h", int64(w.h), "hidden", w.hidden,
		))
	}
	feed, err := homeLayoutFeed(obj.Value("feed"), strict)
	if err != nil {
		return nil, err
	}
	out := pyjson.NewObject("v", int64(homeLayoutVersionV2), "widgets", widgets, "feed", feed)
	if rawPreset, has := obj.Get("preset"); has && rawPreset != nil {
		preset, ok := rawPreset.(string)
		if !ok || !homeLayoutPresets[preset] {
			if strict {
				return nil, homeLayoutErr("preset must be original, current, compact or custom")
			}
		} else {
			out.Set("preset", preset)
		}
	}
	for _, key := range []string{"autoFillWidth", "autoFillHeight"} {
		if rawFlag, has := obj.Get(key); has && rawFlag != nil {
			b, ok := rawFlag.(bool)
			if !ok {
				if strict {
					return nil, homeLayoutErr(key + " must be true or false")
				}
			} else {
				out.Set(key, b)
			}
		}
	}
	if len(pyjson.DumpsASCII(out)) > maxHomeLayoutBytes {
		if strict {
			return nil, homeLayoutErr("the layout is too large (at most 8192 bytes)")
		}
		return pyjson.NewObject(), nil
	}
	return out, nil
}

// HomeLayoutPrefs validates (strict, PATCH /api/me) or cleans (lenient,
// stored prefs) a prefs.home_layout value. It returns an empty object when
// there is nothing to store or read (the caller then omits the key).
func HomeLayoutPrefs(value any, strict bool) (*pyjson.Object, error) {
	if value == nil {
		if strict {
			return nil, homeLayoutErr("expected an object with v and a layout")
		}
		return pyjson.NewObject(), nil
	}
	obj, ok := value.(*pyjson.Object)
	if !ok {
		if strict {
			return nil, homeLayoutErr("expected an object with v and a layout")
		}
		return pyjson.NewObject(), nil
	}
	if obj.Len() == 0 {
		return pyjson.NewObject(), nil
	}
	rawV, hasV := obj.Get("v")
	if !hasV {
		if strict {
			return nil, homeLayoutErr("v must be 1 or 2")
		}
		return homeLayoutPrefsV1(obj, false)
	}
	if homeLayoutVersionIs(rawV, homeLayoutVersion) {
		return homeLayoutPrefsV1(obj, strict)
	}
	if homeLayoutVersionIs(rawV, homeLayoutVersionV2) {
		return homeLayoutPrefsV2(obj, strict)
	}
	if strict {
		return nil, homeLayoutErr("v must be 1 or 2")
	}
	return pyjson.NewObject(), nil
}

// UpdateHomeLayout validates a PATCH /api/me prefs.home_layout value and
// returns what to store: nil for null or an empty object (the key is then
// removed, resolving to the client default), else the normalized layout.
func UpdateHomeLayout(patch any) (*pyjson.Object, error) {
	if patch == nil {
		return nil, nil
	}
	obj, ok := patch.(*pyjson.Object)
	if !ok {
		return nil, homeLayoutErr("expected an object with v and a layout")
	}
	if obj.Len() == 0 {
		return nil, nil
	}
	out, err := HomeLayoutPrefs(patch, true)
	if err != nil {
		return nil, err
	}
	if out.Len() == 0 {
		return nil, nil
	}
	return out, nil
}
