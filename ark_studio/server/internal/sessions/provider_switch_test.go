// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestContinueAcrossProvidersPreservesHistoryAndResetsNativeIdentity(t *testing.T) {
	m, report := echoManager(t, echoPreset("custom", "{prompt}"), echoPreset("codex", "exec", "{prompt}"), echoPreset("shell", "{prompt}"))
	s, err := m.Start(nil, pyjson.NewObject("platform", "custom", "prompt", "use dataset cobalt", "model", "source-model"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "source process to exit", func() bool { return !m.IsActive(s) })
	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}
	m.SetMeta(s, "native_session_id", "native-on-old-provider", "model_account", "old-account")
	m.appendEvent(s, "stdout", "early result: cobalt has 17 rows", "output")
	if _, err := m.ContinueSession(nil, s.ID, "continue", ContinueOptions{Platform: "shell"}); err == nil {
		t.Fatal("conversation accepted as shell input")
	}
	if metaOf(m, s, "native_session_id") != "native-on-old-provider" {
		t.Fatal("failed switch discarded source identity")
	}
	got, err := m.ContinueSession(nil, s.ID, "compute the mean", ContinueOptions{Platform: "codex", Actor: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Value("id") != s.ID || got.Value("platform") != "codex" || strOr(got.Value("model")) != "" || strOr(got.Value("model_account")) != "" {
		t.Fatalf("wrong continuation metadata: %v %v %v", got.Value("platform"), got.Value("model"), got.Value("model_account"))
	}
	r := readReport(t, report)
	received := strings.Join(r.Args, " ") + " " + r.Stdin
	for _, part := range []string{"use dataset cobalt", "early result: cobalt has 17 rows", "compute the mean"} {
		if !strings.Contains(received, part) {
			t.Errorf("target missing %q", part)
		}
	}
	if strings.Contains(received, "resume native-on-old-provider") || strOr(metaOf(m, s, "native_session_id")) != "" {
		t.Error("old provider identity survived change")
	}
}
