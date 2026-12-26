// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Manifest v2 navigation tabs and Home dashboard widget contributions
// (T-1008: contributes.homeWidgets). Mirrors web/js/plugin-api.js and
// web/js/view-plugins.js so server and client enforce identical bounds.
package plugins

import (
	"regexp"
	"strings"
)

const (
	HomeWidgetMinCols = 2
	HomeWidgetMaxCols = 12
	HomeWidgetMinRows = 2
	HomeWidgetMaxRows = 12
	HomeWidgetDefCols = 4
	HomeWidgetDefRows = 4
	HomeWidgetMinPx   = 160
	HomeWidgetMaxPx   = 800
	HomeWidgetDefPx   = 220
)

var (
	// homeWidgetIDRe matches the local widget id segment in "plugin:<plugin-id>:<widget-id>".
	homeWidgetIDRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

	// AllowedHomeWidgetScopes lists boards where a plugin home widget may appear.
	AllowedHomeWidgetScopes = []string{"project", "global"}

	// AllowedHomeWidgetHeightModes lists supported card height sizing modes.
	AllowedHomeWidgetHeightModes = []string{"scroll", "flow"}
)

// HomeWidgetContribution declares a sandboxed Home dashboard widget
// (contributes.homeWidgets). Its board widget id is "plugin:<plugin-id>:<id>".
type HomeWidgetContribution struct {
	ID         string            `json:"id"`
	Title      string            `json:"title,omitempty"`
	Titles     map[string]string `json:"titles,omitempty"`
	Icon       string            `json:"icon,omitempty"`
	Entry      string            `json:"entry,omitempty"`
	DefaultW   int               `json:"defaultW,omitempty"`
	DefaultH   int               `json:"defaultH,omitempty"`
	MinW       int               `json:"minW,omitempty"`
	MaxW       int               `json:"maxW,omitempty"`
	MinH       int               `json:"minH,omitempty"`
	MaxH       int               `json:"maxH,omitempty"`
	MinPxWidth int               `json:"minPxWidth,omitempty"`
	HeightMode string            `json:"heightMode,omitempty"`
	Scopes     []string          `json:"scopes,omitempty"`
	When       string            `json:"when,omitempty"`
}

func parseLocalizedTitles(raw any) map[string]string {
	titles := map[string]string{}
	rawMap, ok := raw.(map[string]any)
	if !ok {
		return titles
	}
	for lang, v := range rawMap {
		if !langRe.MatchString(lang) {
			continue
		}
		s, ok := v.(string)
		if !ok {
			continue
		}
		t := strings.TrimSpace(s)
		if t != "" && len([]rune(t)) <= MaxTitleLen {
			titles[lang] = t
		}
	}
	return titles
}

func parseNavTabsContrib(rawTabs any, fail func(key, field string)) []NavTabContribution {
	list, ok := rawTabs.([]any)
	if !ok || len(list) > MaxContribItems {
		fail("plugins.err.contributes", "contributes.navTabs")
		return nil
	}
	var out []NavTabContribution
	seen := map[string]bool{}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			fail("plugins.err.contributes", "contributes.navTabs")
			continue
		}
		tid := strField(m, "id")
		title := strField(m, "title")
		entry := strField(m, "entry")
		when := strField(m, "when")
		order, ordOK := intField(m, "order", 0)
		titles := parseLocalizedTitles(m["titles"])
		if title != "" && len([]rune(title)) > MaxTitleLen {
			fail("plugins.err.contributes", "contributes.navTabs.title")
			continue
		}
		if !contribIDRe.MatchString(tid) || seen[tid] || (title == "" && len(titles) == 0) || !ordOK || len([]rune(when)) > MaxWhenLen {
			fail("plugins.err.contributes", "contributes.navTabs")
			continue
		}
		if entry != "" && !validEntryPath(entry) {
			fail("plugins.err.contributes", "contributes.navTabs.entry")
			continue
		}
		seen[tid] = true
		tab := NavTabContribution{
			ID:    tid,
			Title: title,
			Icon:  cleanIconOptional(strField(m, "icon")),
			Entry: entry,
			Order: order,
			When:  when,
		}
		if len(titles) > 0 {
			tab.Titles = titles
		}
		out = append(out, tab)
	}
	return out
}

func parseHomeWidgetsContrib(rawWidgets any, fail func(key, field string)) []HomeWidgetContribution {
	list, ok := rawWidgets.([]any)
	if !ok || len(list) > MaxContribItems {
		fail("plugins.err.contributes", "contributes.homeWidgets")
		return nil
	}
	var out []HomeWidgetContribution
	seen := map[string]bool{}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			fail("plugins.err.contributes", "contributes.homeWidgets")
			continue
		}
		wid := strField(m, "id")
		title := strField(m, "title")
		entry := strField(m, "entry")
		when := strField(m, "when")
		titles := parseLocalizedTitles(m["titles"])
		if title != "" && len([]rune(title)) > MaxTitleLen {
			fail("plugins.err.contributes", "contributes.homeWidgets.title")
			continue
		}
		if !homeWidgetIDRe.MatchString(wid) || seen[wid] || (title == "" && len(titles) == 0) || len([]rune(when)) > MaxWhenLen {
			fail("plugins.err.contributes", "contributes.homeWidgets")
			continue
		}
		if entry != "" && !validEntryPath(entry) {
			fail("plugins.err.contributes", "contributes.homeWidgets.entry")
			continue
		}
		minW, okMinW := intField(m, "minW", HomeWidgetMinCols)
		maxW, okMaxW := intField(m, "maxW", HomeWidgetMaxCols)
		minH, okMinH := intField(m, "minH", HomeWidgetMinRows)
		maxH, okMaxH := intField(m, "maxH", HomeWidgetMaxRows)
		if !okMinW || !okMaxW || !okMinH || !okMaxH ||
			minW < HomeWidgetMinCols || maxW > HomeWidgetMaxCols || minW > maxW ||
			minH < HomeWidgetMinRows || maxH > HomeWidgetMaxRows || minH > maxH {
			fail("plugins.err.contributes", "contributes.homeWidgets.size")
			continue
		}
		fallbackW := HomeWidgetDefCols
		if fallbackW < minW {
			fallbackW = minW
		} else if fallbackW > maxW {
			fallbackW = maxW
		}
		fallbackH := HomeWidgetDefRows
		if fallbackH < minH {
			fallbackH = minH
		} else if fallbackH > maxH {
			fallbackH = maxH
		}
		defW, okDefW := intField(m, "defaultW", fallbackW)
		defH, okDefH := intField(m, "defaultH", fallbackH)
		if !okDefW || !okDefH || defW < minW || defW > maxW || defH < minH || defH > maxH {
			fail("plugins.err.contributes", "contributes.homeWidgets.size")
			continue
		}
		minPx, okMinPx := intField(m, "minPxWidth", HomeWidgetDefPx)
		if !okMinPx || minPx < HomeWidgetMinPx || minPx > HomeWidgetMaxPx {
			fail("plugins.err.contributes", "contributes.homeWidgets.minPxWidth")
			continue
		}
		heightMode := strField(m, "heightMode")
		if heightMode == "" {
			heightMode = "scroll"
		}
		if !contains(AllowedHomeWidgetHeightModes, heightMode) {
			fail("plugins.err.contributes", "contributes.homeWidgets.heightMode")
			continue
		}
		scopes := []string{"project"}
		if rawScopes, hasScopes := m["scopes"]; hasScopes && rawScopes != nil {
			slist, ok := rawScopes.([]any)
			if !ok || len(slist) == 0 || len(slist) > MaxContribItems {
				fail("plugins.err.contributes", "contributes.homeWidgets.scopes")
				continue
			}
			scopes = scopes[:0]
			badScope := false
			for _, sv := range slist {
				s, ok := sv.(string)
				s = strings.TrimSpace(s)
				if !ok || !contains(AllowedHomeWidgetScopes, s) {
					badScope = true
					break
				}
				if !contains(scopes, s) {
					scopes = append(scopes, s)
				}
			}
			if badScope || len(scopes) == 0 {
				fail("plugins.err.contributes", "contributes.homeWidgets.scopes")
				continue
			}
		}
		seen[wid] = true
		hw := HomeWidgetContribution{
			ID:         wid,
			Title:      title,
			Icon:       cleanIconOptional(strField(m, "icon")),
			Entry:      entry,
			DefaultW:   defW,
			DefaultH:   defH,
			MinW:       minW,
			MaxW:       maxW,
			MinH:       minH,
			MaxH:       maxH,
			MinPxWidth: minPx,
			HeightMode: heightMode,
			Scopes:     scopes,
			When:       when,
		}
		if len(titles) > 0 {
			hw.Titles = titles
		}
		out = append(out, hw)
	}
	return out
}
