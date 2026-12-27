// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package settings

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestTokenCurvePrefsValidateAndLenient(t *testing.T) {
	obj, err := TokenCurvePrefs(pyjson.NewObject(
		"smoothing", 0.45,
		"y_scale", "sqrt",
		"curve_style", "monotone",
		"show_total", false,
		"max_lines", int64(6),
		"default_window", "24h",
	))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if obj.Value("y_scale") != "sqrt" || obj.Value("show_total") != false || obj.Value("default_window") != "24h" {
		t.Fatalf("unexpected normalized object: %v", obj)
	}
	if _, err := TokenCurvePrefs(pyjson.NewObject("smoothing", 1.2)); err == nil {
		t.Fatalf("expected error for smoothing > 0.95")
	}
	if _, err := TokenCurvePrefs(pyjson.NewObject("y_scale", "exp")); err == nil {
		t.Fatalf("expected error for unknown y_scale")
	}
	if _, err := TokenCurvePrefs(pyjson.NewObject("max_lines", int64(20))); err == nil {
		t.Fatalf("expected error for max_lines > 12")
	}
	if _, err := TokenCurvePrefs(pyjson.NewObject("default_window", "90d")); err == nil {
		t.Fatalf("expected error for invalid default_window")
	}
	if _, err := TokenCurvePrefs(pyjson.NewObject("unknown", true)); err == nil {
		t.Fatalf("expected error for unknown key")
	}
	cleaned := TokenCurvePrefsLenient(pyjson.NewObject("smoothing", 0.3, "y_scale", "bogus", "max_lines", int64(10)))
	if cleaned == nil || cleaned.Value("smoothing") != 0.3 || cleaned.Has("y_scale") || cleaned.Value("max_lines") != int64(10) {
		t.Fatalf("unexpected lenient clean: %v", cleaned)
	}
}
