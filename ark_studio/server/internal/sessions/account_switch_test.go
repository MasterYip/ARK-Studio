// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// switchHooks: accounts ma_aaaaaa / ma_bbbbbb whose launches tell the fake
// agent their id; the policy is `mode`, the next account the first one
// not current and not tried.
func switchHooks(mode string) (*Hooks, *[]string) {
	var used []string
	h := &Hooks{
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			return &modelaccounts.Launch{ID: id, Label: "L-" + id, Env: [][2]string{{"ARK_FAKE_ACCT", id}}}, nil
		},
		ModelAccountSwitch: func(actor, platform, current string, tried []string) (string, string, string) {
			next := modelaccounts.NextAfter([]string{"ma_aaaaaa", "ma_bbbbbb"}, current, tried, nil)
			return mode, next, "L-" + next
		},
		OnModelAccountUse: func(actor, sessionID, accountID, platform string) { used = append(used, accountID) },
	}
	return h, &used
}

// quotaEnd makes the session's last turn one that ran out of usage on id.
func quotaEnd(m *Manager, s *Session, id string) {
	m.mu.Lock()
	s.Meta.Set("model_account", id).Set("model_account_label", "L-"+id).Set("status", "errored").
		Set("error", "You have hit your usage limit. Try again in 2 hours.")
	setTurnEndLocked(s, "error", "You have hit your usage limit. Try again in 2 hours.")
	m.saveLocked(s)
	m.mu.Unlock()
}

// Auto: the session continues by itself with the next account, and says so.
func TestAccountSwitchAuto(t *testing.T) {
	m, turns, _ := turnManager(t)
	h, used := switchHooks(modelaccounts.SwitchAuto)
	m.TurnHooks = func(*Session) *Hooks { return h }
	s, err := m.Start(nil, pyjson.NewObject("platform", "oneturn", "prompt", "first"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return len(turnLines(turns)) == 1 && !m.IsActive(s) })
	quotaEnd(m, s, "ma_aaaaaa")
	if got := m.switchAccountAfterQuota(s); got != "ma_bbbbbb" {
		t.Fatalf("switched to %q", got)
	}
	waitFor(t, "the turn with the next account", func() bool { return len(turnLines(turns)) == 2 && !m.IsActive(s) })
	if got := turnLines(turns)[1]; !strings.HasSuffix(got, "@ma_bbbbbb") {
		t.Fatalf("the next turn ran with %s", got)
	}
	if metaOf(m, s, "model_account") != "ma_bbbbbb" || metaOf(m, s, "model_account_label") != "L-ma_bbbbbb" {
		t.Fatalf("meta: %v", metaOf(m, s, "model_account"))
	}
	switches := metaOf(m, s, "account_switches").([]any)
	rec := switches[0].(*pyjson.Object)
	if len(switches) != 1 || rec.Value("from") != "ma_aaaaaa" || rec.Value("to") != "ma_bbbbbb" || rec.Value("resets_at") == nil {
		t.Fatalf("record: %s", pyjson.Dumps(rec))
	}
	if !modelaccounts.CoolingDown("ma_aaaaaa") {
		t.Fatal("the used-up account cools down")
	}
	modelaccounts.NoteCooldown("ma_aaaaaa", modelaccounts.Now().AddDate(-1, 0, 0))
	if strings.Join(*used, ",") != "ma_bbbbbb" {
		t.Fatalf("audit: %v", *used)
	}
	log, _ := os.ReadFile(filepath.Join(s.Folder, "stdout.jsonl"))
	if !strings.Contains(string(log), "Switched model account: L-ma_aaaaaa") {
		t.Fatalf("no notice in the transcript: %s", log)
	}
	// The next account runs out too: both were tried, the chain stops.
	quotaEnd(m, s, "ma_bbbbbb")
	if got := m.switchAccountAfterQuota(s); got != "" {
		t.Fatalf("switched again to %q", got)
	}
	if n := len(turnLines(turns)); n != 2 {
		t.Fatalf("turns: %d", n)
	}
	// A turn the person starts lets every account be tried again.
	if _, err := m.ContinueSession(h, s.ID, "go on", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the person's turn", func() bool { return len(turnLines(turns)) == 3 && !m.IsActive(s) })
	if metaOf(m, s, "account_switch_tried") != nil {
		t.Fatal("tried list kept")
	}
}

// Ask and never: nothing changes by itself.
func TestAccountSwitchAskNever(t *testing.T) {
	for _, mode := range []string{modelaccounts.SwitchAsk, modelaccounts.SwitchNever} {
		m, turns, _ := turnManager(t)
		h, _ := switchHooks(mode)
		m.TurnHooks = func(*Session) *Hooks { return h }
		s, err := m.Start(nil, pyjson.NewObject("platform", "oneturn", "prompt", "first"), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "first turn", func() bool { return len(turnLines(turns)) == 1 && !m.IsActive(s) })
		quotaEnd(m, s, "ma_aaaaaa")
		if got := m.switchAccountAfterQuota(s); got != "" {
			t.Fatalf("%s switched to %q", mode, got)
		}
		if metaOf(m, s, "model_account") != "ma_aaaaaa" || metaOf(m, s, "account_switch_mode") != mode {
			t.Fatalf("%s: %v %v", mode, metaOf(m, s, "model_account"), metaOf(m, s, "account_switch_mode"))
		}
		modelaccounts.NoteCooldown("ma_aaaaaa", modelaccounts.Now().AddDate(-1, 0, 0))
	}
}

// A Codex error event says why the turn failed (not just the exit code).
func TestLastFailureText(t *testing.T) {
	s := &Session{Folder: t.TempDir()}
	rows := []string{
		`{"t":"x","line":"{\"type\":\"turn.started\"}"}`,
		`{"t":"x","line":"{\"type\":\"error\",\"message\":\"You've hit your usage limit. Try again in 3 hours.\"}"}`,
		`{"t":"x","line":"plain text"}`,
	}
	if err := os.WriteFile(filepath.Join(s.Folder, "stdout.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := lastFailureText(s); !strings.Contains(got, "usage limit") {
		t.Fatalf("failure: %q", got)
	}
}

// New sessions: the pick applies only when nothing names an account.
func TestStartAccountPick(t *testing.T) {
	m := &Manager{}
	h := &Hooks{
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			return &modelaccounts.Launch{ID: id}, nil
		},
		ModelAccountPick: func(actor, platform string) string { return "ma_picked" },
		ModelAccountServer: func(platform string) *modelaccounts.Launch {
			return &modelaccounts.Launch{Proxy: "http://proxy.example:1"}
		},
	}
	if l, err := m.startAccount(h, "ann", "codex", ""); err != nil || l.ID != "ma_picked" {
		t.Fatalf("picked: %+v %v", l, err)
	}
	if l, err := m.startAccount(h, "ann", "codex", AccountServer); err != nil || l == nil || l.ID != "" || l.Proxy == "" {
		t.Fatalf("server setup with its proxy: %+v %v", l, err)
	}
}
