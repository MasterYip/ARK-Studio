// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func projectWithKeyEnv(name string) *pyjson.Object {
	assistant := pyjson.NewObject()
	if name != "" {
		assistant.Set("api_key_env", name)
	}
	return pyjson.NewObject("settings", pyjson.NewObject("assistant", assistant))
}

// A scheduled task uses the project's key variable, else the server's global
// key when the project names none; a named variable that is not allowed or not
// set never falls back to the global key.
func TestResolveProjectAssistantKey(t *testing.T) {
	t.Setenv("ARK_PROJECT_ASSISTANT_KEY_ENVS", "")
	t.Setenv("DEEPSEEK_API_KEY", "project-value")
	withGlobal := pyjson.NewObject("api_key", "global-value")
	cases := []struct {
		name, env        string
		global           *pyjson.Object
		reason, key, src string
	}{
		{"no variable, server key", "", withGlobal, ProjectKeyReady, "global-value", "global"},
		{"no variable, no server key", "", pyjson.NewObject(), ProjectKeyNoEnv, "", "none"},
		{"no variable, nil global", "", nil, ProjectKeyNoEnv, "", "none"},
		{"variable set", "DEEPSEEK_API_KEY", withGlobal, ProjectKeyReady, "project-value", "project"},
		{"variable not allowed", "ARK_TEST_NOT_LISTED", withGlobal, ProjectKeyNotAllowed, "", "none"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, reason := ResolveProjectAssistant(projectWithKeyEnv(c.env), c.global)
			src := pyjson.Str(out.Value("sources").(*pyjson.Object).Value("api_key"))
			if reason != c.reason || pyjson.Str(out.Value("api_key")) != c.key || src != c.src {
				t.Fatalf("reason %q key %q source %q, want %q %q %q", reason, pyjson.Str(out.Value("api_key")), src, c.reason, c.key, c.src)
			}
			if out.Value("has_key") != (c.key != "") {
				t.Fatalf("has_key %v", out.Value("has_key"))
			}
		})
	}
	t.Run("variable allowed but empty", func(t *testing.T) {
		t.Setenv("DEEPSEEK_API_KEY", "")
		out, reason := ResolveProjectAssistant(projectWithKeyEnv("DEEPSEEK_API_KEY"), withGlobal)
		if reason != ProjectKeyUnset || pyjson.Truthy(out.Value("api_key")) {
			t.Fatalf("an empty named variable must not fall back: reason %q, %s", reason, pyjson.Dumps(out.Value("sources")))
		}
	})
}
