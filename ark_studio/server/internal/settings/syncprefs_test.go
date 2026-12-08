// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestShortcutPrefsSizeCap(t *testing.T) {
	tags := pyjson.NewObject()
	for i := 0; i < 100; i++ {
		tags.Set(fmt.Sprintf("%03d%s", i, strings.Repeat("t", 97)), strings.Repeat("K", 64))
	}
	if _, err := ShortcutPrefs(pyjson.NewObject("tags", tags)); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("size cap: %v", err)
	}
	small := pyjson.NewObject("actions", pyjson.NewObject("palette", "Ctrl+P"), "tags", nil)
	got, err := ShortcutPrefs(small)
	if err != nil || string(pyjson.Dumps(got)) != `{"actions": {"palette": "Ctrl+P"}}` {
		t.Fatalf("%s %v", pyjson.Dumps(got), err)
	}
	if g, err := GuidancePrefs(pyjson.NewObject("status", "completed")); err != nil || g.Value("step") != int64(0) {
		t.Fatalf("step defaults to 0: %v %v", g, err)
	}
}

func TestEditorAndExperimentPrefs(t *testing.T) {
	load := func(s string) any {
		v, err := pyjson.Loads(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v, err := EditorPrefs(load(`{"view_first": false, "auto_reveal": true, "sync_scroll": null}`))
	if err != nil || string(pyjson.DumpsASCII(v)) != `{"view_first": false, "auto_reveal": true}` {
		t.Fatalf("editor: %v %s", err, pyjson.DumpsASCII(v))
	}
	if v, err := EditorPrefs(load(`{}`)); err != nil || v.Len() != 0 {
		t.Fatalf("empty editor: %v %v", err, v)
	}
	if v, err := ExperimentPrefs(load(`{"agent_messages": false}`)); err != nil || v.Value("agent_messages") != false {
		t.Fatalf("experiments: %v %v", err, v)
	}
	for _, bad := range []string{`{"view_first": 1}`, `{"view_first": "0"}`, `{"other": true}`, `[true]`, `true`} {
		if _, err := EditorPrefs(load(bad)); err == nil {
			t.Fatalf("editor accepted %s", bad)
		}
	}
	for _, bad := range []string{`{"agent_messages": "1"}`, `{"agent_messages": true, "x": true}`, `"on"`} {
		if _, err := ExperimentPrefs(load(bad)); err == nil {
			t.Fatalf("experiments accepted %s", bad)
		}
	}
	if v := EditorPrefsLenient(load(`{"view_first": false, "auto_reveal": "x", "old": true}`)); string(pyjson.DumpsASCII(v)) != `{"view_first": false}` {
		t.Fatalf("lenient: %s", pyjson.DumpsASCII(v))
	}
	if EditorPrefsLenient(nil) != nil || ExperimentPrefsLenient(load(`3`)) != nil {
		t.Fatal("absent reads as nil")
	}
}
