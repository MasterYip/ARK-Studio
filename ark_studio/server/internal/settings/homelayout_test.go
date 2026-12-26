// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func layoutJSON(t *testing.T, v *pyjson.Object) string {
	t.Helper()
	return string(pyjson.Dumps(v))
}

func TestHomeLayoutPrefsNormalizes(t *testing.T) {
	in := mustLoad(t, `{"v": 1, "order": ["hero", "quota_health", "feed"],
		"hidden": ["cost_budget", "agents"], "feed": {"simple": "waterfall", "full": "lines"}}`)
	out, err := HomeLayoutPrefs(in, true)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"v": 1, "order": ["hero", "quota_health", "feed"], "hidden": ["cost_budget", "agents"], "feed": {"simple": "waterfall", "full": "lines"}}`
	if got := layoutJSON(t, out); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Missing feed modes keep the defaults; v may be written as 1.0.
	out, err = HomeLayoutPrefs(mustLoad(t, `{"v": 1.0, "order": [], "hidden": []}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := layoutJSON(t, out), `{"v": 1, "order": [], "hidden": [], "feed": {"simple": "reading", "full": "lines"}}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	// Null and an empty object mean "nothing stored".
	for _, text := range []string{`null`, `{}`} {
		out, err := HomeLayoutPrefs(mustLoad(t, text), false)
		if err != nil || out.Len() != 0 {
			t.Fatalf("%s: lenient = %v, %v", text, out, err)
		}
	}
}

func TestHomeLayoutPrefsStrictRejects(t *testing.T) {
	bad := []string{
		`[]`,
		`"layout"`,
		`{"v": 2, "order": [], "hidden": []}`,
		`{"v": true, "order": [], "hidden": []}`,
		`{"order": [], "hidden": []}`,
		`{"v": 1, "order": [], "hidden": [], "extra": 1}`,
		`{"v": 1, "order": "hero", "hidden": []}`,
		`{"v": 1, "order": ["Bad Id"], "hidden": []}`,
		`{"v": 1, "order": ["-bad"], "hidden": []}`,
		`{"v": 1, "order": ["hero", "hero"], "hidden": []}`,
		`{"v": 1, "order": [1], "hidden": []}`,
		`{"v": 1, "order": ["hero"], "hidden": ["feed"]}`,
		`{"v": 1, "order": ["hero"], "hidden": ["cost_budget", "cost_budget"]}`,
		`{"v": 1, "order": ["hero"], "hidden": [], "feed": {"simple": "reading", "full": "grid"}}`,
		`{"v": 1, "order": ["hero"], "hidden": [], "feed": {"simple": "reading", "full": "lines", "x": 1}}`,
		`{"v": 1, "order": ["hero"], "hidden": [], "feed": "lines"}`,
	}
	for _, text := range bad {
		if _, err := HomeLayoutPrefs(mustLoad(t, text), true); err == nil {
			t.Errorf("%s: accepted", text)
		}
		if _, err := UpdateHomeLayout(mustLoad(t, text)); err == nil {
			t.Errorf("%s: UpdateHomeLayout accepted", text)
		}
	}
	// More than 64 entries.
	ids := make([]string, 0, maxHomeLayoutEntries+1)
	for i := 0; i < maxHomeLayoutEntries+1; i++ {
		ids = append(ids, fmt.Sprintf(`"w%d"`, i))
	}
	tooMany := `{"v": 1, "order": [` + strings.Join(ids, ",") + `], "hidden": []}`
	if _, err := HomeLayoutPrefs(mustLoad(t, tooMany), true); err == nil {
		t.Error("more than 64 order entries accepted")
	}
	// Total JSON size above 8 KB: 64 order + 64 hidden of 68-character plugin ids.
	bigOrder, bigHidden := make([]string, 0, maxHomeLayoutEntries), make([]string, 0, maxHomeLayoutEntries)
	for i := 0; i < maxHomeLayoutEntries; i++ {
		bigOrder = append(bigOrder, fmt.Sprintf(`"plugin:aaaaaaaaaaaaaaaaaaaaaaaaaaaa0a:o%031d"`, i))
		bigHidden = append(bigHidden, fmt.Sprintf(`"plugin:aaaaaaaaaaaaaaaaaaaaaaaaaaaa0a:h%031d"`, i))
	}
	tooBig := `{"v": 1, "order": [` + strings.Join(bigOrder, ",") + `], "hidden": [` + strings.Join(bigHidden, ",") + `]}`
	if _, err := HomeLayoutPrefs(mustLoad(t, tooBig), true); err == nil {
		t.Error("layout over 8192 bytes accepted")
	}
}

func TestHomeLayoutPrefsLenientCleans(t *testing.T) {
	// A stored value with bad entries is cleaned part by part, feed stays
	// forced visible, duplicates and unknown-shaped ids dropped.
	out, err := HomeLayoutPrefs(mustLoad(t, `{"v": 1, "order": ["hero", "Bad Id", "hero", 3, "feed", "gpu"],
		"hidden": ["feed", "cost_budget", "cost_budget", "nope!"],
		"feed": {"simple": "bogus", "full": "waterfall"}}`), false)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"v": 1, "order": ["hero", "feed", "gpu"], "hidden": ["cost_budget"], "feed": {"simple": "reading", "full": "waterfall"}}`
	if got := layoutJSON(t, out); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// A stored value with a bad version or non-object reads as absent.
	for _, text := range []string{`{"v": 2, "order": ["hero"]}`, `"x"`, `[]`} {
		out, err := HomeLayoutPrefs(mustLoad(t, text), false)
		if err != nil || out.Len() != 0 {
			t.Fatalf("%s: lenient = %v, %v", text, out, err)
		}
	}
	// An old stored value without v reads as v1.
	out, err = HomeLayoutPrefs(mustLoad(t, `{"order": ["hero"]}`), false)
	if err != nil || out.Value("v") != int64(1) {
		t.Fatalf("missing v: %v, %v", out, err)
	}
	// Too large stored values read as absent.
	bigOrder := make([]string, 0, maxHomeLayoutEntries)
	bigHidden := make([]string, 0, maxHomeLayoutEntries)
	for i := 0; i < maxHomeLayoutEntries; i++ {
		bigOrder = append(bigOrder, fmt.Sprintf(`"plugin:aaaaaaaaaaaaaaaaaaaaaaaaaaaa0a:o%031d"`, i))
		bigHidden = append(bigHidden, fmt.Sprintf(`"plugin:aaaaaaaaaaaaaaaaaaaaaaaaaaaa0a:h%031d"`, i))
	}
	text := `{"v": 1, "order": [` + strings.Join(bigOrder, ",") + `], "hidden": [` + strings.Join(bigHidden, ",") + `]}`
	out, err = HomeLayoutPrefs(mustLoad(t, text), false)
	if err != nil || out.Len() != 0 {
		t.Fatalf("oversized stored layout = %v, %v", out, err)
	}
}

func TestHomeLayoutPrefsV2Normalizes(t *testing.T) {
	in := mustLoad(t, `{"v": 2, "widgets": [
		{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": false},
		{"id": "pulse", "x": 6, "y": 0, "w": 5, "h": 3},
		{"id": "feed", "x": 0, "y": 3, "w": 12, "h": 6},
		{"id": "cost_budget", "x": 0, "y": 9, "w": 12, "h": 2, "hidden": true}],
		"feed": {"simple": "waterfall", "full": "lines"}, "preset": "custom"}`)
	out, err := HomeLayoutPrefs(in, true)
	if err != nil {
		t.Fatal(err)
	}
	// Overlapping pulse is pushed below hero; feed compacts right under them
	// as an exclusive full-width row; hidden cost_budget stays untouched and
	// does not collide with visible widgets.
	want := `{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": false}, {"id": "pulse", "x": 6, "y": 3, "w": 5, "h": 3, "hidden": false}, {"id": "feed", "x": 0, "y": 6, "w": 12, "h": 6, "hidden": false}, {"id": "cost_budget", "x": 0, "y": 9, "w": 12, "h": 2, "hidden": true}], "feed": {"simple": "waterfall", "full": "lines"}, "preset": "custom"}`
	if got := layoutJSON(t, out); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Hidden cost_budget sharing y with visible checklist must not push checklist down.
	out, err = HomeLayoutPrefs(mustLoad(t, `{"v": 2, "widgets": [
		{"id": "cost_budget", "x": 0, "y": 0, "w": 12, "h": 2, "hidden": true},
		{"id": "checklist", "x": 0, "y": 0, "w": 12, "h": 5, "hidden": false},
		{"id": "feed", "x": 0, "y": 5, "w": 12, "h": 6, "hidden": false}]}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := layoutJSON(t, out), `{"v": 2, "widgets": [{"id": "cost_budget", "x": 0, "y": 0, "w": 12, "h": 2, "hidden": true}, {"id": "checklist", "x": 0, "y": 0, "w": 12, "h": 5, "hidden": false}, {"id": "feed", "x": 0, "y": 5, "w": 12, "h": 6, "hidden": false}], "feed": {"simple": "reading", "full": "lines"}}`; got != want {
		t.Fatalf("hidden widget pushed visible widget:\ngot  %s\nwant %s", got, want)
	}
	// v may be 2.0; missing feed/preset keep defaults and omit preset.
	out, err = HomeLayoutPrefs(mustLoad(t, `{"v": 2.0, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 12, "h": 3}]}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := layoutJSON(t, out), `{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 12, "h": 3, "hidden": false}], "feed": {"simple": "reading", "full": "lines"}}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	// v1 still round-trips as v1.
	out, err = HomeLayoutPrefs(mustLoad(t, `{"v": 1, "order": ["hero"], "hidden": []}`), true)
	if err != nil || out.Value("v") != int64(1) {
		t.Fatalf("v1 regressed: %v, %v", out, err)
	}
}

func TestHomeLayoutPrefsV2StrictRejects(t *testing.T) {
	bad := []string{
		`{"v": 3, "widgets": []}`,
		`{"v": 2}`,
		`{"v": 2, "widgets": {}}`,
		`{"v": 2, "widgets": [], "order": []}`,
		`{"v": 2, "widgets": [{"id": "nope", "x": 0, "y": 0, "w": 4, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "monitors", "x": 0, "y": 0, "w": 12, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3}, {"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": true, "y": 0, "w": 7, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 1.5, "y": 0, "w": 7, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "extra": 1}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": -1, "y": 0, "w": 7, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 8, "y": 0, "w": 7, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 1, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 13, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 1}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 25}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": "yes"}]}`,
		`{"v": 2, "widgets": [{"id": "feed", "x": 0, "y": 0, "w": 12, "h": 6, "hidden": true}]}`,
		`{"v": 2, "widgets": [{"id": "feed", "x": 0, "y": 0, "w": 7, "h": 6}]}`,
		`{"v": 2, "widgets": [{"id": "starter", "x": 0, "y": 0, "w": 6, "h": 3}]}`,
		`{"v": 2, "widgets": [{"id": "checklist", "x": 0, "y": 0, "w": 6, "h": 5}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 6}]}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3}], "preset": "fancy"}`,
		`{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3}], "feed": {"simple": "reading", "full": "grid"}}`,
	}
	for _, text := range bad {
		if _, err := HomeLayoutPrefs(mustLoad(t, text), true); err == nil {
			t.Errorf("%s: accepted", text)
		}
		if _, err := UpdateHomeLayout(mustLoad(t, text)); err == nil {
			t.Errorf("%s: UpdateHomeLayout accepted", text)
		}
	}
	// More than 64 widget entries.
	items := make([]string, 0, maxHomeLayoutEntries+1)
	for i := 0; i < maxHomeLayoutEntries+1; i++ {
		items = append(items, fmt.Sprintf(`{"id":"hero","x":0,"y":0,"w":7,"h":3}`))
	}
	tooMany := `{"v": 2, "widgets": [` + strings.Join(items, ",") + `]}`
	if _, err := HomeLayoutPrefs(mustLoad(t, tooMany), true); err == nil {
		t.Error("more than 64 widget entries accepted")
	}
}

func TestHomeLayoutPrefsV2LenientCleans(t *testing.T) {
	out, err := HomeLayoutPrefs(mustLoad(t, `{"v": 2, "widgets": [
		"junk", {"id": "nope", "x": 0, "y": 0, "w": 4, "h": 3},
		{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3},
		{"id": "hero", "x": 2, "y": 2, "w": 7, "h": 3},
		{"id": "feed", "x": 10, "y": 999, "w": 3, "h": 99, "hidden": true},
		{"id": "pulse", "x": 0, "y": 0, "w": 5, "h": 3},
		{"id": "team", "x": "bad", "y": 0, "w": 5, "h": 4}],
		"feed": {"simple": "bogus", "full": "waterfall"}, "preset": "bogus"}`), false)
	if err != nil {
		t.Fatal(err)
	}
	// Duplicates/unknown ids dropped; feed clamped to exclusive 12x12, forced
	// visible and compacted right under hero + pulse; preset dropped.
	want := `{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": false}, {"id": "feed", "x": 0, "y": 6, "w": 12, "h": 12, "hidden": false}, {"id": "pulse", "x": 0, "y": 3, "w": 5, "h": 3, "hidden": false}], "feed": {"simple": "reading", "full": "waterfall"}}`
	if got := layoutJSON(t, out); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// A stored value with a bad version or non-object reads as absent.
	for _, text := range []string{`{"v": 3, "widgets": []}`, `{"v": 2, "widgets": {}}`, `[]`} {
		out, err := HomeLayoutPrefs(mustLoad(t, text), false)
		if err != nil || out.Len() != 0 {
			t.Fatalf("%s: lenient = %v, %v", text, out, err)
		}
	}
}

func TestUpdateHomeLayoutClears(t *testing.T) {
	for _, patch := range []any{nil, pyjson.NewObject()} {
		out, err := UpdateHomeLayout(patch)
		if err != nil || out != nil {
			t.Fatalf("clear %v: %v, %v", patch, out, err)
		}
	}
	// A layout with empty lists is meaningful (show everything in default
	// order), not a clear.
	out, err := UpdateHomeLayout(mustLoad(t, `{"v": 1, "order": [], "hidden": []}`))
	if err != nil || out == nil || out.Len() == 0 {
		t.Fatalf("empty lists should store a layout: %v, %v", out, err)
	}
	if got := string(pyjson.Dumps(out.Value("hidden"))); got != `[]` {
		t.Fatalf("hidden = %s", got)
	}
}

func TestHomeLayoutPrefsV2PluginWidgets(t *testing.T) {
	in := mustLoad(t, `{"v": 2, "widgets": [
		{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": false},
		{"id": "plugin:weather-hub:today_card", "x": 7, "y": 0, "w": 5, "h": 4, "hidden": false},
		{"id": "feed", "x": 0, "y": 4, "w": 12, "h": 6, "hidden": false},
		{"id": "plugin:weather-hub:forecast-7d", "x": 0, "y": 10, "w": 6, "h": 5, "hidden": true}],
		"feed": {"simple": "reading", "full": "lines"}, "preset": "custom"}`)
	out, err := HomeLayoutPrefs(in, true)
	if err != nil {
		t.Fatalf("valid plugin widgets rejected: %v", err)
	}
	want := `{"v": 2, "widgets": [{"id": "hero", "x": 0, "y": 0, "w": 7, "h": 3, "hidden": false}, {"id": "plugin:weather-hub:today_card", "x": 7, "y": 0, "w": 5, "h": 4, "hidden": false}, {"id": "feed", "x": 0, "y": 4, "w": 12, "h": 6, "hidden": false}, {"id": "plugin:weather-hub:forecast-7d", "x": 0, "y": 10, "w": 6, "h": 5, "hidden": true}], "feed": {"simple": "reading", "full": "lines"}, "preset": "custom"}`
	if got := layoutJSON(t, out); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// Strict rejects malformed plugin widget ids and out-of-envelope bounds.
	bad := []string{
		`{"v": 2, "widgets": [{"id": "plugin:ab:card", "x": 0, "y": 0, "w": 4, "h": 4}]}`,
		`{"v": 2, "widgets": [{"id": "plugin:BadPlugin:card", "x": 0, "y": 0, "w": 4, "h": 4}]}`,
		`{"v": 2, "widgets": [{"id": "plugin:weather-hub:BadCard", "x": 0, "y": 0, "w": 4, "h": 4}]}`,
		`{"v": 2, "widgets": [{"id": "plugin:weather-hub:", "x": 0, "y": 0, "w": 4, "h": 4}]}`,
		`{"v": 2, "widgets": [{"id": "plugin:weather-hub:a:b", "x": 0, "y": 0, "w": 4, "h": 4}]}`,
		`{"v": 2, "widgets": [{"id": "plugin:weather-hub:today", "x": 0, "y": 0, "w": 1, "h": 4}]}`,
		`{"v": 2, "widgets": [{"id": "plugin:weather-hub:today", "x": 0, "y": 0, "w": 4, "h": 13}]}`,
	}
	for _, text := range bad {
		if _, err := HomeLayoutPrefs(mustLoad(t, text), true); err == nil {
			t.Errorf("%s: strict accepted invalid plugin widget", text)
		}
	}

	// Lenient drops bad plugin widget ids while clamping valid ones into bounds.
	cleaned, err := HomeLayoutPrefs(mustLoad(t, `{"v": 2, "widgets": [
		{"id": "plugin:bad:x:y", "x": 0, "y": 0, "w": 4, "h": 4},
		{"id": "plugin:weather-hub:today", "x": 11, "y": 0, "w": 1, "h": 20}]}`), false)
	if err != nil {
		t.Fatalf("lenient failed: %v", err)
	}
	wantCleaned := `{"v": 2, "widgets": [{"id": "plugin:weather-hub:today", "x": 10, "y": 0, "w": 2, "h": 12, "hidden": false}], "feed": {"simple": "reading", "full": "lines"}}`
	if got := layoutJSON(t, cleaned); got != wantCleaned {
		t.Fatalf("lenient got  %s\nwant %s", got, wantCleaned)
	}
}
