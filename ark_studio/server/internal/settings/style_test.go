// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestStyleDefaultsOmittedFromPersonalAppearance(t *testing.T) {
	merged, err := UpdatePersonalAppearance(nil, gdLoad(t, `{"style": {"preset": "ark-classic", "dark_soft_mode": "inherit", "tokens": {}, "custom_css": "   "}}`))
	if err != nil {
		t.Fatalf("default style must succeed: %v", err)
	}
	if merged.Has("style") || merged.Len() != 0 {
		t.Fatalf("default style must be omitted, got %s", pyjson.Dumps(merged))
	}
}

func TestStyleStrictValidationAndRoundTrip(t *testing.T) {
	input := `{
		"style": {
			"preset": "editorial-paper",
			"dark_soft_mode": "off",
			"tokens": {
				"font_preset": "editorial",
				"type_scale": 1.04,
				"radius_scale": "small",
				"border_width": 1.5,
				"shadow_style": "subtle",
				"density": "comfortable",
				"motion_scale": 0.85,
				"surface_blur": 0,
				"card_bg_mode": "solid"
			},
			"custom_css": "/* warm headings */\n.page-title { letter-spacing: -0.02em; background-image: url(\"data:image/png;base64,AA==\"); }\n.logo { background-image: url(./brand/ark-mark.svg); }"
		}
	}`
	merged, err := UpdatePersonalAppearance(nil, gdLoad(t, input))
	if err != nil {
		t.Fatalf("valid style rejected: %v", err)
	}
	if !merged.Has("style") {
		t.Fatalf("expected style in merged appearance")
	}
	read := PersonalAppearance(merged)
	if string(pyjson.Dumps(read)) != string(pyjson.Dumps(merged)) {
		t.Fatalf("roundtrip mismatch:\n got: %s\nwant: %s", pyjson.Dumps(read), pyjson.Dumps(merged))
	}
	// Null clears style while keeping other groups intact.
	merged.Set("graph", pyjson.NewObject("repulsion", 1000.0, "distance", 10.0, "gravity", 0.01, "damping", 0.3))
	cleared, err := UpdatePersonalAppearance(merged, gdLoad(t, `{"style": null}`))
	if err != nil || cleared.Has("style") || !cleared.Has("graph") {
		t.Fatalf("null clear failed: %v %s", err, pyjson.Dumps(cleared))
	}
}

func TestStyleRejectsInvalidBoundsAndDangerousCSS(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{`{"style": {"preset": "unknown-theme"}}`, "style.preset"},
		{`{"style": {"dark_soft_mode": "maybe"}}`, "style.dark_soft_mode"},
		{`{"style": {"extra": 1}}`, "unknown style field"},
		{`{"style": {"tokens": {"type_scale": 2.0}}}`, "style.tokens.type_scale"},
		{`{"style": {"tokens": {"border_width": 5}}}`, "style.tokens.border_width"},
		{`{"style": {"tokens": {"motion_scale": -0.5}}}`, "style.tokens.motion_scale"},
		{`{"style": {"tokens": {"surface_blur": 40}}}`, "style.tokens.surface_blur"},
		{`{"style": {"tokens": {"font_sans": "Arial; body{display:none}"}}}`, "font_sans"},
		{`{"style": {"custom_css": "@import url('https://evil.test/a.css');"}}`, "@import"},
		{`{"style": {"custom_css": "@im/**/port 'foo.css';"}}`, "@import"},
		{`{"style": {"custom_css": "@\\69 mport 'foo.css';"}}`, "@import"},
		{`{"style": {"custom_css": "@charset \"utf-8\";"}}`, "@charset"},
		{`{"style": {"custom_css": ".a { width: expression(alert(1)); }"}}`, "expression("},
		{`{"style": {"custom_css": ".a { -moz-binding: url(./x.xml); }"}}`, "-moz-binding"},
		{`{"style": {"custom_css": ".a { behavior: url(./x.htc); }"}}`, "behavior:"},
		{`{"style": {"custom_css": ".a { background: url(javascript:alert(1)); }"}}`, "javascript:"},
		{`{"style": {"custom_css": ".a { background: url(vbscript:msgbox(1)); }"}}`, "vbscript:"},
		{`{"style": {"custom_css": "body { color: red; } </style><script>alert(1)</script>"}}`, "</style"},
		{`{"style": {"custom_css": "input[value^=\"a\"] { background: url(https://evil.test/leak); }"}}`, "external url()"},
		{`{"style": {"custom_css": ".a { background: url(http://evil.test/a.png); }"}}`, "external url()"},
		{`{"style": {"custom_css": ".a { background: url(//evil.test/a.png); }"}}`, "external url()"},
		{`{"style": {"custom_css": ".a { background: url(data:text/html,hi); }"}}`, "data:image/"},
		{`{"style": {"custom_css": ".a { background: url(./../../etc/passwd); }"}}`, "parent directories"},
		{`{"style": {"custom_css": ".a { color: red;"}}`, "unclosed brace"},
		{`{"style": {"custom_css": ".a { color: red; } }"}}`, "unmatched closing brace"},
		{`{"style": {"custom_css": "/* unclosed comment"}}`, "unclosed /* comment"},
		{`{"style": {"custom_css": ".a { content: \"unclosed; }"}}`, "unclosed string"},
	}
	for _, tc := range cases {
		if _, err := UpdatePersonalAppearance(nil, gdLoad(t, tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("body=%s: got err=%v, want substring %q", tc.body, err, tc.want)
		}
	}
	// Oversized CSS (> 32KB) is rejected.
	big := ".x{" + strings.Repeat("a:1;", 9000) + "}"
	if _, err := ValidateCustomCSS(big); err == nil || !strings.Contains(err.Error(), "32768") {
		t.Fatalf("expected size error for %d bytes, got %v", len(big), err)
	}
	// Control char rejected.
	if _, err := ValidateCustomCSS(".a{color:red;\x00}"); err == nil {
		t.Fatal("expected control character rejection")
	}
}

func TestStyleLenientReadDropsInvalidFields(t *testing.T) {
	read := PersonalAppearance(gdLoad(t, `{"style": {"preset": "nordic-minimal", "tokens": {"density": "compact", "type_scale": 99}, "custom_css": "@import 'bad';"}}`))
	st, ok := read.Value("style").(*pyjson.Object)
	if !ok {
		t.Fatalf("expected valid preset/density to survive lenient read, got %s", pyjson.Dumps(read))
	}
	if st.Value("preset") != "nordic-minimal" || st.Has("custom_css") {
		t.Fatalf("unexpected lenient result: %s", pyjson.Dumps(st))
	}
	toks := st.Value("tokens").(*pyjson.Object)
	if toks.Value("density") != "compact" || toks.Has("type_scale") {
		t.Fatalf("unexpected tokens: %s", pyjson.Dumps(toks))
	}
}

func TestStyleSavedStylesRoundTripAndCaps(t *testing.T) {
	input := `{
		"style": {
			"preset": "editorial-paper",
			"active_custom_id": "cs_warm_1",
			"tokens": {"radius_scale": "large", "border_width": 1.5},
			"saved_styles": [
				{
					"id": "cs_warm_1",
					"name": "暖光精读",
					"base_preset": "editorial-paper",
					"dark_soft_mode": "off",
					"tokens": {"radius_scale": "large", "border_width": 1.5},
					"palette": {
						"enabled": true,
						"light": {"preset": "custom", "background": "#f8f4ec", "surface": "#fffdf8", "text": "#231d18", "muted": "#62584e", "line": "#e2d9cb", "accent": "#b44a22", "accent2": "#8f3817", "accent_soft": "#f7e8df", "success": "#15803d", "warning": "#a16207", "danger": "#b91c1c"},
						"dark": {"preset": "custom", "background": "#171412", "surface": "#221d19", "text": "#f1ebe2", "muted": "#a69c90", "line": "#383029", "accent": "#e27d5f", "accent2": "#f0a088", "accent_soft": "#33221c", "success": "#4ade80", "warning": "#f59e0b", "danger": "#f87171"}
					},
					"custom_css": ".sf-card { border-width: 2px; }",
					"updated_at": "2026-12-16T09:00:00Z"
				}
			]
		}
	}`
	merged, err := UpdatePersonalAppearance(nil, gdLoad(t, input))
	if err != nil {
		t.Fatalf("valid saved_styles rejected: %v", err)
	}
	read := PersonalAppearance(merged)
	if string(pyjson.Dumps(read)) != string(pyjson.Dumps(merged)) {
		t.Fatalf("saved_styles roundtrip mismatch:\n got: %s\nwant: %s", pyjson.Dumps(read), pyjson.Dumps(merged))
	}
	st := read.Value("style").(*pyjson.Object)
	if st.Value("active_custom_id") != "cs_warm_1" {
		t.Fatalf("expected active_custom_id=cs_warm_1, got %v", st.Value("active_custom_id"))
	}
	// Even with preset=ark-classic and no active overrides, saved_styles keeps style persisted.
	kept, err := UpdatePersonalAppearance(nil, gdLoad(t, `{"style": {"preset": "ark-classic", "saved_styles": [{"id": "s1", "name": "Mine", "base_preset": "ark-classic"}]}}`))
	if err != nil || !kept.Has("style") {
		t.Fatalf("saved_styles must not be omitted when preset is ark-classic: err=%v out=%s", err, pyjson.Dumps(kept))
	}
	// Rejects dangling active_custom_id in strict mode, drops in lenient read.
	if _, err := UpdatePersonalAppearance(nil, gdLoad(t, `{"style": {"preset": "ark-classic", "active_custom_id": "missing"}}`)); err == nil {
		t.Fatal("expected strict error for dangling active_custom_id")
	}
	lenient := PersonalAppearance(gdLoad(t, `{"style": {"preset": "nordic-minimal", "active_custom_id": "missing", "saved_styles": [{"id": "bad id!", "name": "x"}, {"id": "ok_1", "name": "OK", "base_preset": "nordic-minimal"}]}}`))
	lst := lenient.Value("style").(*pyjson.Object)
	if lst.Has("active_custom_id") {
		t.Fatalf("expected lenient read to drop dangling active_custom_id: %s", pyjson.Dumps(lst))
	}
	items := lst.Value("saved_styles").([]any)
	if len(items) != 1 || items[0].(*pyjson.Object).Value("id") != "ok_1" {
		t.Fatalf("expected lenient read to keep only ok_1: %s", pyjson.Dumps(lst))
	}
	// Cap > 20 rejected in strict mode.
	var parts []string
	for i := 0; i < MaxSavedStyles+1; i++ {
		parts = append(parts, `{"id": "s_`+strings.Repeat("a", 1)+string(rune('a'+i))+`", "name": "Style", "base_preset": "ark-classic"}`)
	}
	if _, err := UpdatePersonalAppearance(nil, gdLoad(t, `{"style": {"preset": "ark-classic", "saved_styles": [`+strings.Join(parts, ",")+`]}}`)); err == nil || !strings.Contains(err.Error(), "20") {
		t.Fatalf("expected cap error for 21 saved styles, got %v", err)
	}
	// Duplicate IDs rejected in strict mode.
	if _, err := UpdatePersonalAppearance(nil, gdLoad(t, `{"style": {"preset": "ark-classic", "saved_styles": [{"id": "dup", "name": "A"}, {"id": "dup", "name": "B"}]}}`)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}
