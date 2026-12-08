// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func loadObject(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	return mustLoad(t, text).(*pyjson.Object)
}

// D-0055: retired project settings in an older project.json still load and
// are no longer returned.
func TestRetiredProjectSettingsLoadAndAreDropped(t *testing.T) {
	manifest := loadObject(t, `{"settings": {
		"sessions": {"accept_uploads": true, "nudge_idle": false},
		"assistant": {"model": "m1", "timeout": 999, "enabled": false},
		"palette": {"enabled": true, "preset": "custom", "background": "#101222", "text": "#ecebff",
			"light": {"preset": "ark-light"}, "dark": {"preset": "custom", "background": "#202020"}}}}`)
	got, err := ProjectSettings(manifest)
	if err != nil {
		t.Fatalf("old settings must load: %v", err)
	}
	sessions := got.Value("sessions").(*pyjson.Object)
	if sessions.Has("nudge_idle") || sessions.Value("accept_uploads") != true {
		t.Fatalf("sessions: %s", pyjson.Dumps(sessions))
	}
	assistant := got.Value("assistant").(*pyjson.Object)
	if assistant.Has("timeout") || assistant.Has("enabled") || assistant.Value("model") != "m1" {
		t.Fatalf("assistant: %s", pyjson.Dumps(assistant))
	}
	palette := got.Value("palette").(*pyjson.Object)
	if keys := palette.Keys(); len(keys) != 4 || keys[0] != "enabled" || keys[1] != "light" || keys[2] != "dark" || keys[3] != "saved" {
		t.Fatalf("palette keys: %v", keys)
	}
	if palette.Value("dark").(*pyjson.Object).Value("background") != "#202020" {
		t.Fatalf("flat keys beside light/dark must be ignored: %s", pyjson.Dumps(palette))
	}
}

// A palette from before light/dark (flat colours only) becomes the mode its
// background belongs to; the other mode keeps its default.
func TestFlatOnlyPaletteConvertsOnRead(t *testing.T) {
	for _, c := range []struct{ background, mode, other, otherPreset string }{
		{"#101222", "dark", "light", "ark-light"},
		{"#f6f5fb", "light", "dark", "ark"},
	} {
		manifest := loadObject(t, `{"settings": {"palette": {"enabled": true, "preset": "custom", "background": "`+
			c.background+`", "accent": "#6366f1"}}}`)
		got, err := ProjectSettings(manifest)
		if err != nil {
			t.Fatal(err)
		}
		palette := got.Value("palette").(*pyjson.Object)
		if palette.Has("background") || palette.Has("preset") || palette.Value("enabled") != true {
			t.Fatalf("flat keys must not be returned: %s", pyjson.Dumps(palette))
		}
		mode := palette.Value(c.mode).(*pyjson.Object)
		if mode.Value("background") != c.background || mode.Value("accent") != "#6366f1" || mode.Value("preset") != "custom" {
			t.Fatalf("%s: %s", c.mode, pyjson.Dumps(palette))
		}
		if palette.Value(c.other).(*pyjson.Object).Value("preset") != c.otherPreset {
			t.Fatalf("%s: %s", c.other, pyjson.Dumps(palette))
		}
	}
}

// Older clients still PATCH the retired fields: 200, values dropped.
func TestRetiredSettingsPatchIsAccepted(t *testing.T) {
	manifest := loadObject(t, `{"settings": {"palette": {"enabled": true, "preset": "custom", "background": "#101222"}}}`)
	body := loadObject(t, `{"sessions": {"nudge_idle": "not a bool", "accept_uploads": true},
		"assistant": {"timeout": 2, "enabled": true, "model": "m2"},
		"palette": {"preset": "nope", "background": "#ffffff", "light": {"accent": "#4f46e5"}}}`)
	got, err := SettingsPatch(manifest, body, nil)
	if err != nil {
		t.Fatalf("retired fields must be accepted: %v", err)
	}
	if s := got.Value("sessions").(*pyjson.Object); s.Has("nudge_idle") || s.Value("accept_uploads") != true {
		t.Fatalf("sessions: %s", pyjson.Dumps(s))
	}
	if a := got.Value("assistant").(*pyjson.Object); a.Has("timeout") || a.Has("enabled") || a.Value("model") != "m2" {
		t.Fatalf("assistant: %s", pyjson.Dumps(a))
	}
	palette := got.Value("palette").(*pyjson.Object)
	if palette.Has("background") || palette.Has("preset") {
		t.Fatalf("no flat mirror is written: %s", pyjson.Dumps(palette))
	}
	if palette.Value("dark").(*pyjson.Object).Value("background") != "#101222" {
		t.Fatalf("the old flat dark palette must carry over: %s", pyjson.Dumps(palette))
	}
	if palette.Value("light").(*pyjson.Object).Value("accent") != "#4f46e5" {
		t.Fatalf("light: %s", pyjson.Dumps(palette))
	}
	if _, err := SettingsPatch(manifest, loadObject(t, `{"sessions": {"other": 1}}`), nil); err == nil {
		t.Fatal("unknown sessions settings still fail")
	}
}
