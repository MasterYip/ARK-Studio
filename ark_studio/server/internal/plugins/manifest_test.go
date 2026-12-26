// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package plugins

import (
	"reflect"
	"testing"
)

func validJSON(extra string) []byte {
	base := `{"id":"review-dock","name":"Review Dock","version":"1.0.0","icon":"message","location":"right","titles":{"en":"Review Dock","zh":"审阅面板"},"entry":"index.html"`
	if extra != "" {
		base += "," + extra
	}
	return []byte(base + "}")
}

func TestPluginManifestCommentsAndReviewPermissions(t *testing.T) {
	perms := []string{"comments:read", "comments:write", "comments:resolve", "review:read", "review:decide"}
	m, errs := ParseManifest(validJSON(`"permissions":["comments:read","comments:write","comments:resolve","review:read","review:decide","comments:read"]`))
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if !reflect.DeepEqual(m.Permissions, perms) {
		t.Fatalf("permissions = %v, want %v", m.Permissions, perms)
	}
	for _, p := range perms {
		if !HasPermission(m, p) {
			t.Errorf("HasPermission(%q) = false, want true", p)
		}
		if mode := ConfirmMode(p); mode != "none" {
			t.Errorf("ConfirmMode(%q) = %q, want %q (D-0116 install-time grant)", p, mode, "none")
		}
	}
	if HasPermission(m, "node:write") {
		t.Errorf("HasPermission(undeclared node:write) = true, want false")
	}
}

func TestPluginManifestRejectsUnknownPermissions(t *testing.T) {
	_, errs := ParseManifest(validJSON(`"permissions":["comments:read","comments:delete","cookies:read"]`))
	if len(errs) != 2 {
		t.Fatalf("got %d errors (%v), want 2", len(errs), errs)
	}
	if errs[0].Key != "plugins.err.permission" || errs[0].Field != "comments:delete" {
		t.Errorf("errs[0] = %+v, want plugins.err.permission / comments:delete", errs[0])
	}
	if errs[1].Key != "plugins.err.permission" || errs[1].Field != "cookies:read" {
		t.Errorf("errs[1] = %+v, want plugins.err.permission / cookies:read", errs[1])
	}
}

func TestPluginManifestHideSections(t *testing.T) {
	// Top-level hide_sections with deduplication.
	m, errs := ParseManifest(validJSON(`"hide_sections":["body","comments","body"]`))
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := []string{"body", "comments"}
	if !reflect.DeepEqual(m.HideSections, want) {
		t.Fatalf("hide_sections = %v, want %v", m.HideSections, want)
	}
	if !HidesSection(m, "body") || !HidesSection(m, "comments") || HidesSection(m, "media") {
		t.Errorf("HidesSection mismatch for %v", m.HideSections)
	}

	// Nested inspector.hide_sections fallback.
	m2, errs2 := ParseManifest(validJSON(`"inspector":{"hide_sections":["comments","review"]}`))
	if len(errs2) != 0 {
		t.Fatalf("unexpected nested errors: %v", errs2)
	}
	if !reflect.DeepEqual(m2.HideSections, []string{"comments", "review"}) {
		t.Fatalf("nested hide_sections = %v, want [comments review]", m2.HideSections)
	}

	// Unknown section rejected.
	_, badErrs := ParseManifest(validJSON(`"hide_sections":["body","topbar"]`))
	if len(badErrs) != 1 || badErrs[0].Key != "plugins.err.hide_sections" || badErrs[0].Field != "topbar" {
		t.Fatalf("bad hide_sections errors = %+v, want plugins.err.hide_sections / topbar", badErrs)
	}

	// Non-array hide_sections rejected.
	_, typeErrs := ParseManifest(validJSON(`"hide_sections":"body"`))
	if len(typeErrs) != 1 || typeErrs[0].Key != "plugins.err.hide_sections" {
		t.Fatalf("non-array hide_sections errors = %+v", typeErrs)
	}
}

func TestPluginManifestReservedAndValidation(t *testing.T) {
	_, errs := ParseManifest(validJSON(``), "review-dock")
	if len(errs) != 1 || errs[0].Key != "plugins.err.id_taken" {
		t.Fatalf("reserved id errors = %+v, want id_taken", errs)
	}
	_, badEntry := ParseManifest([]byte(`{"id":"ok-plugin","name":"Ok","version":"1.0.0","titles":"Ok","entry":"../evil.html"}`))
	if len(badEntry) != 1 || badEntry[0].Key != "plugins.err.entry" {
		t.Fatalf("bad entry errors = %+v", badEntry)
	}
}

func TestPluginManifestV1BackwardCompatible(t *testing.T) {
	m, errs := ParseManifest(validJSON(``))
	if len(errs) != 0 {
		t.Fatalf("v1 manifest failed: %v", errs)
	}
	if m.ManifestVersion != 0 || m.Contributes != nil || len(m.ActivationEvents) != 0 {
		t.Fatalf("v1 manifest should omit v2 fields by default: %+v", m)
	}
	m1, errs1 := ParseManifest(validJSON(`"manifest_version":1`))
	if len(errs1) != 0 || m1.ManifestVersion != 1 {
		t.Fatalf("explicit manifest_version=1 failed: m=%+v errs=%v", m1, errs1)
	}
}

func TestPluginManifestV2FullContributionsAndPermissions(t *testing.T) {
	v2 := `"manifest_version":2,` +
		`"permissions":["selection:read","comments:read","commands:register","ui:split","ui:statusbar","config:write"],` +
		`"activationEvents":["onStartupFinished","onCommand:review.open","onView:review.pane","onUnitType:task","*","onStartupFinished"],` +
		`"contributes":{` +
		`  "commands":[{"id":"review.open","title":"Open Review Studio","icon":"columns","category":"Review"}],` +
		`  "menus":{` +
		`    "node/context":[{"command":"review.open","when":"unitType == 'task'","group":"navigation","title":"Review in Split","icon":"columns"}],` +
		`    "inspector/title":[{"command":"review.open","when":"inspectorOpen","icon":"columns"}]` +
		`  },` +
		`  "keybindings":[{"command":"review.open","key":"Ctrl+Shift+M","mac":"Cmd+Shift+M","when":"inspectorOpen"}],` +
		`  "viewsContainers":[{"id":"review-studio","title":"Review Studio","icon":"columns","location":"right"}],` +
		`  "views":[{"id":"review.pane","name":"Review Pane","container":"review-studio","slot":"inspector.body","entry":"pane.html","when":"inspectorOpen"}],` +
		`  "statusBar":[{"id":"review.status","text":"Review Studio","tooltip":"Open Multi-Pane Review","command":"review.open","alignment":"right","priority":50,"when":"inspectorOpen"}],` +
		`  "configuration":{"title":"Review Studio Settings","properties":{` +
		`    "splitRatio":{"type":"number","default":0.55,"label":"Split Ratio","description":"Default horizontal split"},` +
		`    "showMedia":{"type":"boolean","default":true,"label":"Show Media"},` +
		`    "layoutPreset":{"type":"enum","enum":["triple","quad"],"default":"quad","label":"Preset"},` +
		`    "customLabel":{"type":"string","default":"Studio","label":"Label"}` +
		`  }},` +
		`  "slots":[{"target":"inspector.header","mode":"after","entry":"slot.html","component":"review-badge","when":"inspectorOpen"}]` +
		`}`

	m, errs := ParseManifest(validJSON(v2))
	if len(errs) != 0 {
		t.Fatalf("unexpected v2 errors: %v", errs)
	}
	if m.ManifestVersion != 2 {
		t.Fatalf("ManifestVersion = %d, want 2", m.ManifestVersion)
	}
	for _, perm := range []string{"commands:register", "ui:split", "ui:statusbar", "config:write"} {
		if !HasPermission(m, perm) {
			t.Errorf("expected permission %s", perm)
		}
		if ConfirmMode(perm) != "none" {
			t.Errorf("expected ConfirmMode(%s) == none (D-0116)", perm)
		}
	}
	wantEvents := []string{"onStartupFinished", "onCommand:review.open", "onView:review.pane", "onUnitType:task", "*"}
	if !reflect.DeepEqual(m.ActivationEvents, wantEvents) {
		t.Fatalf("activationEvents = %v, want %v", m.ActivationEvents, wantEvents)
	}
	if m.Contributes == nil {
		t.Fatalf("Contributes is nil")
	}
	if len(m.Contributes.Commands) != 1 || m.Contributes.Commands[0].ID != "review.open" {
		t.Fatalf("Commands = %+v", m.Contributes.Commands)
	}
	if len(m.Contributes.Menus["node/context"]) != 1 || len(m.Contributes.Menus["inspector/title"]) != 1 {
		t.Fatalf("Menus = %+v", m.Contributes.Menus)
	}
	if len(m.Contributes.Keybindings) != 1 || m.Contributes.Keybindings[0].Mac != "Cmd+Shift+M" {
		t.Fatalf("Keybindings = %+v", m.Contributes.Keybindings)
	}
	if len(m.Contributes.ViewsContainers) != 1 || len(m.Contributes.Views) != 1 {
		t.Fatalf("Views = %+v / %+v", m.Contributes.ViewsContainers, m.Contributes.Views)
	}
	if len(m.Contributes.StatusBar) != 1 || m.Contributes.StatusBar[0].Priority != 50 {
		t.Fatalf("StatusBar = %+v", m.Contributes.StatusBar)
	}
	if m.Contributes.Configuration == nil || len(m.Contributes.Configuration.Properties) != 4 {
		t.Fatalf("Configuration = %+v", m.Contributes.Configuration)
	}
	if len(m.Contributes.Slots) != 1 || m.Contributes.Slots[0].Mode != "after" {
		t.Fatalf("Slots = %+v", m.Contributes.Slots)
	}
}

func TestPluginManifestV2RejectsInvalidFields(t *testing.T) {
	cases := []struct {
		name  string
		extra string
		key   string
	}{
		{"bad manifest_version", `"manifest_version":3`, "plugins.err.manifest_version"},
		{"bad activationEvent", `"activationEvents":["onHack:evil"]`, "plugins.err.activation_events"},
		{"bad menu location", `"contributes":{"menus":{"topbar/hack":[{"command":"a.b"}]}}`, "plugins.err.contributes"},
		{"bad slot target", `"contributes":{"slots":[{"target":"topbar.root","mode":"after"}]}`, "plugins.err.contributes"},
		{"bad slot mode", `"contributes":{"slots":[{"target":"inspector.body","mode":"inject"}]}`, "plugins.err.contributes"},
		{"bad slot entry traversal", `"contributes":{"slots":[{"target":"inspector.body","mode":"after","entry":"../pwn.html"}]}`, "plugins.err.contributes"},
		{"bad config type", `"contributes":{"configuration":{"properties":{"x":{"type":"object"}}}}`, "plugins.err.contributes"},
		{"bad config enum default", `"contributes":{"configuration":{"properties":{"x":{"type":"enum","enum":["a","b"],"default":"c"}}}}`, "plugins.err.contributes"},
		{"bad statusBar alignment", `"contributes":{"statusBar":[{"id":"s1","text":"hi","alignment":"center"}]}`, "plugins.err.contributes"},
		{"duplicate command id", `"contributes":{"commands":[{"id":"c.1","title":"One"},{"id":"c.1","title":"Two"}]}`, "plugins.err.contributes"},
		{"empty keybinding key", `"contributes":{"keybindings":[{"command":"c.1","key":""}]}`, "plugins.err.contributes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := ParseManifest(validJSON(tc.extra))
			if len(errs) == 0 {
				t.Fatalf("expected error %q, got none", tc.key)
			}
			if errs[0].Key != tc.key {
				t.Fatalf("got error %+v, want key %q", errs[0], tc.key)
			}
		})
	}
}

func TestPluginManifestNavTabsAndMainLocation(t *testing.T) {
	raw := []byte(`{
		"manifest_version": 2,
		"id": "center-studio",
		"name": "Center Studio",
		"version": "1.0.0",
		"icon": "columns",
		"location": "main",
		"titles": {"en": "Studio", "zh": "工作台"},
		"entry": "index.html",
		"permissions": ["graph:read", "ui:split"],
		"contributes": {
			"navTabs": [
				{"id": "studio", "title": "Studio", "titles": {"en": "Studio", "zh": "工作台"}, "icon": "columns", "entry": "index.html", "order": 10},
				{"id": "hub", "titles": {"en": "Hub", "zh": "总控台"}, "icon": "layers", "entry": "hub.html", "order": 20, "when": "tab != 'settings'"}
			],
			"slots": [
				{"target": "main.top", "mode": "before", "entry": "ribbon.html", "height": 64},
				{"target": "home.hero", "mode": "replace", "entry": "hero.html", "height": 180}
			]
		}
	}`)
	m, errs := ParseManifest(raw)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if m.Location != "main" {
		t.Fatalf("Location = %q, want main", m.Location)
	}
	if m.Contributes == nil || len(m.Contributes.NavTabs) != 2 {
		t.Fatalf("NavTabs = %+v, want 2", m.Contributes)
	}
	if m.Contributes.NavTabs[0].ID != "studio" || m.Contributes.NavTabs[1].Titles["zh"] != "总控台" {
		t.Fatalf("unexpected NavTabs: %+v", m.Contributes.NavTabs)
	}
	if len(m.Contributes.Slots) != 2 || m.Contributes.Slots[0].Height != 64 || m.Contributes.Slots[1].Target != "home.hero" {
		t.Fatalf("unexpected Slots: %+v", m.Contributes.Slots)
	}

	// Reject bad navTab & slot height
	_, badTab := ParseManifest(validJSON(`"contributes":{"navTabs":[{"id":"t1","title":""}]}`))
	if len(badTab) == 0 || badTab[0].Key != "plugins.err.contributes" {
		t.Fatalf("expected error for empty navTab title, got %v", badTab)
	}
	_, badHeight := ParseManifest(validJSON(`"contributes":{"slots":[{"target":"main.top","mode":"before","height":9999}]}`))
	if len(badHeight) == 0 || badHeight[0].Key != "plugins.err.contributes" {
		t.Fatalf("expected error for oversized slot height, got %v", badHeight)
	}
}

func TestPluginManifestHomeWidgets(t *testing.T) {
	raw := []byte(`{
		"manifest_version": 2,
		"id": "ops-radar",
		"name": "Ops Radar",
		"version": "1.0.0",
		"icon": "layers",
		"location": "right",
		"titles": {"en": "Ops Radar", "zh": "运维雷达"},
		"entry": "index.html",
		"permissions": ["project:read"],
		"contributes": {
			"homeWidgets": [
				{
					"id": "deploy_status",
					"title": "Deploy Status",
					"titles": {"en": "Deploy Status", "zh": "部署状态"},
					"icon": "activity",
					"entry": "widgets/deploy.html",
					"defaultW": 6,
					"defaultH": 4,
					"minW": 3,
					"maxW": 12,
					"minH": 2,
					"maxH": 8,
					"minPxWidth": 240,
					"heightMode": "scroll",
					"scopes": ["project", "global", "project"],
					"when": "theme != ''"
				},
				{
					"id": "compact_note",
					"titles": {"zh": "便签"},
					"minW": 5,
					"maxW": 8
				}
			]
		}
	}`)
	m, errs := ParseManifest(raw)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if m.Contributes == nil || len(m.Contributes.HomeWidgets) != 2 {
		t.Fatalf("HomeWidgets = %+v, want 2", m.Contributes)
	}
	w0 := m.Contributes.HomeWidgets[0]
	if w0.ID != "deploy_status" || w0.Entry != "widgets/deploy.html" || w0.DefaultW != 6 || w0.MinPxWidth != 240 ||
		w0.HeightMode != "scroll" || w0.Icon != DefaultPluginIcon || !reflect.DeepEqual(w0.Scopes, []string{"project", "global"}) {
		t.Fatalf("unexpected w0: %+v", w0)
	}
	w1 := m.Contributes.HomeWidgets[1]
	if w1.DefaultW != 5 || w1.DefaultH != 4 || w1.MinW != 5 || w1.MaxW != 8 || w1.HeightMode != "scroll" ||
		!reflect.DeepEqual(w1.Scopes, []string{"project"}) {
		t.Fatalf("unexpected w1 defaults: %+v", w1)
	}

	badCases := []struct {
		name  string
		extra string
	}{
		{"bad_id_uppercase", `"contributes":{"homeWidgets":[{"id":"BadID","title":"X"}]}`},
		{"duplicate_id", `"contributes":{"homeWidgets":[{"id":"dup","title":"A"},{"id":"dup","title":"B"}]}`},
		{"missing_title", `"contributes":{"homeWidgets":[{"id":"no_title"}]}`},
		{"bad_entry_traversal", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","entry":"../secret.html"}]}`},
		{"minW_gt_maxW", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","minW":8,"maxW":4}]}`},
		{"defaultW_out_of_range", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","minW":4,"maxW":6,"defaultW":2}]}`},
		{"minPxWidth_too_small", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","minPxWidth":80}]}`},
		{"bad_heightMode", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","heightMode":"stretch"}]}`},
		{"bad_scope", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","scopes":["project","admin"]}]}`},
		{"empty_scopes", `"contributes":{"homeWidgets":[{"id":"w1","title":"X","scopes":[]}]}`},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, errs := ParseManifest(validJSON(tc.extra)); len(errs) == 0 || errs[0].Key != "plugins.err.contributes" {
				t.Fatalf("case %s: got errs=%v, want plugins.err.contributes", tc.name, errs)
			}
		})
	}
}

func TestPluginManifestMenuLocations(t *testing.T) {
	wantAll := []string{
		"node/context",
		"inspector/title",
		"editor/title",
		"statusBar/menu",
		"resource/context",
		"session/context",
		"explorer/context",
		"topic/context",
		"home/widget/context",
	}
	if !reflect.DeepEqual(AllowedMenuLocations, wantAll) {
		t.Fatalf("AllowedMenuLocations = %v, want %v", AllowedMenuLocations, wantAll)
	}

	raw := `"manifest_version":2,"contributes":{"commands":[{"id":"demo.act","title":"Demo Act"}],"menus":{` +
		`"node/context":[{"command":"demo.act","when":"unitType == 'task'","group":"navigation"}],` +
		`"inspector/title":[{"command":"demo.act","when":"inspectorOpen"}],` +
		`"editor/title":[{"command":"demo.act","when":"fileExt == 'md'"}],` +
		`"statusBar/menu":[{"command":"demo.act"}],` +
		`"resource/context":[{"command":"demo.act","when":"resourceKind == 'repository' || resourceKind == 'task_space'","group":"navigation"}],` +
		`"session/context":[{"command":"demo.act","when":"sessionPlatform == 'claude'"}],` +
		`"explorer/context":[{"command":"demo.act","when":"!isDir && fileExt == 'go'"}],` +
		`"topic/context":[{"command":"demo.act","when":"topicId != ''"}],` +
		`"home/widget/context":[{"command":"demo.act","when":"widgetId != ''"}]` +
		`}}`
	m, errs := ParseManifest(validJSON(raw))
	if len(errs) != 0 {
		t.Fatalf("expected all 9 menu locations valid, got errors: %v", errs)
	}
	if m.Contributes == nil || len(m.Contributes.Menus) != len(wantAll) {
		t.Fatalf("got %d menu locations, want %d: %+v", len(m.Contributes.Menus), len(wantAll), m.Contributes)
	}
	for _, loc := range wantAll {
		if len(m.Contributes.Menus[loc]) != 1 {
			t.Errorf("missing parsed menu location %q", loc)
		}
	}

	for _, badLoc := range []string{"topbar/hack", "resource/unknown", "home/context", "session/title", "invalid"} {
		t.Run("reject_"+badLoc, func(t *testing.T) {
			_, badErrs := ParseManifest(validJSON(`"manifest_version":2,"contributes":{"menus":{"` + badLoc + `":[{"command":"demo.act"}]}}`))
			if len(badErrs) == 0 || badErrs[0].Key != "plugins.err.contributes" || badErrs[0].Field != "contributes.menus."+badLoc {
				t.Fatalf("bad menu location %q: got errs=%+v", badLoc, badErrs)
			}
		})
	}
}
