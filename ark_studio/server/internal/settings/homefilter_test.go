// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func hfJSON(t *testing.T, s string) any {
	t.Helper()
	v, err := pyjson.Loads(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func dump(v any) string { return string(pyjson.DumpsASCII(v)) }

func TestHomeFilterPrefs(t *testing.T) {
	stored, err := UpdateHomeFilter(hfJSON(t, `{"limit": 200, "types": ["task", "claim", "task"], "statuses": [], "days": 7}`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"limit": 200, "types": ["claim", "task"], "statuses": [], "days": 7}`
	if got := dump(stored); got != want {
		t.Fatalf("got %s", got)
	}
	// One filter for every project.
	for _, pid := range []string{"prj_a", "prj_b", ""} {
		f := HomeFilterFor(pyjson.NewObject("home_filter", stored), pid)
		if f.Limit != 200 || f.Days != 7 || len(f.Types) != 2 {
			t.Fatalf("filter in %q: %+v", pid, f)
		}
	}
	if d := HomeFilterFor(nil, "prj_a"); d.Limit != 500 {
		t.Fatalf("default limit: %+v", d)
	}
	if got := dump(HomeFilterPrefs(stored)); got != want {
		t.Fatalf("read back: %s", got)
	}
	// 0 means all; the default (or a partial object equal to it) stores nothing.
	if f, err := UpdateHomeFilter(hfJSON(t, `{"limit": 0}`)); err != nil || dump(f) != `{"limit": 0, "types": [], "statuses": [], "days": 0}` {
		t.Fatalf("all: %v %s", err, dump(f))
	}
	for _, def := range []string{`{}`, `{"limit": 500, "types": [], "statuses": [], "days": 0}`} {
		if f, err := UpdateHomeFilter(hfJSON(t, def)); err != nil || f != nil {
			t.Fatalf("default %s: %v %v", def, err, f)
		}
	}
	for _, bad := range []string{`{"limit": -1}`, `{"limit": 1.5}`, `{"days": 4000}`, `{"types": "task"}`,
		`{"limit": 2, "other": 1}`, `[1]`, `"x"`, `{"types": [1]}`, `{"types": {"a": 1}}`,
		`{"prj": {"limit": -1}}`, `{"prj": {"other": 1}}`} {
		if _, err := UpdateHomeFilter(hfJSON(t, bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	// The read path is lenient: a broken filter reads as the default parts.
	if got := dump(HomeFilterPrefs(hfJSON(t, `{"limit": "x", "days": 30}`))); got != `{"limit": 500, "types": [], "statuses": [], "days": 30}` {
		t.Fatalf("lenient: %s", got)
	}
	if HomeFilterPrefs(hfJSON(t, `{}`)).Len() != 0 || HomeFilterPrefs(hfJSON(t, `3`)).Len() != 0 {
		t.Fatal("empty reads as nothing")
	}
}

// The old shape {project_id: filter} is still read (the project's entry,
// else the first) and an old client's per-project patch is stored as the
// one filter.
func TestHomeFilterOldMap(t *testing.T) {
	old := hfJSON(t, `{"prj_b": {"limit": 1000, "types": [], "statuses": ["open"], "days": 0}, "prj_a": {"limit": 200, "types": ["task"], "statuses": [], "days": 7}, "prj_x": 3}`)
	prefs := pyjson.NewObject("home_filter", old)
	if !IsHomeFilterMap(old) || IsHomeFilterMap(hfJSON(t, `{"limit": 2}`)) || IsHomeFilterMap(hfJSON(t, `{}`)) {
		t.Fatal("shape detection")
	}
	if f := HomeFilterFor(prefs, "prj_b"); f.Limit != 1000 || len(f.Statuses) != 1 {
		t.Fatalf("own entry: %+v", f)
	}
	if f := HomeFilterFor(prefs, "prj_other"); f.Limit != 200 || f.Days != 7 {
		t.Fatalf("first entry for another project: %+v", f)
	}
	if f := HomeFilterFor(prefs, ""); f.Limit != 200 {
		t.Fatalf("first entry without a project: %+v", f)
	}
	// GET /api/me keeps the old shape (cleaned) so the client can convert it.
	if got := dump(HomeFilterPrefs(old)); got != `{"prj_b": {"limit": 1000, "types": [], "statuses": ["open"], "days": 0}, "prj_a": {"limit": 200, "types": ["task"], "statuses": [], "days": 7}}` {
		t.Fatalf("old shape read: %s", got)
	}
	if f := HomeFilterFor(pyjson.NewObject("home_filter", hfJSON(t, `{"prj_x": 3}`)), "prj_x"); f.Limit != DefaultHomeLimit {
		t.Fatalf("no valid entry: %+v", f)
	}
	stored, err := UpdateHomeFilter(hfJSON(t, `{"prj_a": {"limit": 2000, "types": ["claim"]}}`))
	if err != nil || dump(stored) != `{"limit": 2000, "types": ["claim"], "statuses": [], "days": 0}` {
		t.Fatalf("old patch: %v %s", err, dump(stored))
	}
	if stored, err := UpdateHomeFilter(hfJSON(t, `{"prj_a": null}`)); err != nil || stored != nil {
		t.Fatalf("old null patch: %v %v", err, stored)
	}
	// Names a project does not have are kept; they match nothing there.
	stored, err = UpdateHomeFilter(hfJSON(t, `{"types": ["no_such_type"], "statuses": ["no_such_status"]}`))
	if err != nil || len(HomeFilterFor(pyjson.NewObject("home_filter", stored), "prj_a").Types) != 1 {
		t.Fatalf("unknown names: %v %v", err, stored)
	}
}
