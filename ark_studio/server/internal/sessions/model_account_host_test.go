// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"errors"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// D-0390: a start that finds no personal or project default does not fall
// back to the server's own sign-in of a sign-in harness (refused with the
// hint); asking for the server's own setup by name means its account entry;
// key-only harnesses keep the fallback; process starts of an existing
// session are not checked again.
func TestStartAccountFallback(t *testing.T) {
	m := &Manager{}
	var asked []string
	serverAsked := 0
	h := &Hooks{
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			return &modelaccounts.Launch{ID: id, Label: "L-" + id}, nil
		},
		ModelAccountServer: func(platform string) *modelaccounts.Launch {
			serverAsked++
			return &modelaccounts.Launch{Proxy: "http://p.example:1"}
		},
		ModelAccountFallback: func(actor, platform string, explicit bool) (string, error) {
			asked = append(asked, actor+":"+platform)
			switch {
			case !modelaccounts.HostHarness(platform):
				return "", nil
			case explicit && actor == "me":
				return "ma_host", nil
			}
			return "", modelaccounts.ErrNoAccount(platform)
		},
	}
	var se *Error
	for _, requested := range []string{"", AccountServer} {
		_, err := m.startAccount(h, "ann", "codex", requested)
		if !errors.As(err, &se) || se.Code != "MODEL_ACCOUNT_REQUIRED" || se.Status != 409 {
			t.Fatalf("%q: %v", requested, err)
		}
	}
	if serverAsked != 0 {
		t.Fatal("refused before the server's setup is used")
	}
	if _, err := m.startAccount(h, "me", "codex", ""); !errors.As(err, &se) || se.Code != "MODEL_ACCOUNT_REQUIRED" {
		t.Fatalf("no implicit fallback, also for the entry's owner: %v", err)
	}
	if l, err := m.startAccount(h, "me", "codex", AccountServer); err != nil || l.ID != "ma_host" {
		t.Fatalf("the server's own setup by name is its entry: %+v %v", l, err)
	}
	if l, err := m.startAccount(h, "ann", "codex", "ma_own"); err != nil || l.ID != "ma_own" {
		t.Fatalf("own account: %+v %v", l, err)
	}
	if l, err := m.startAccount(h, "ann", "dsh", ""); err != nil || l == nil || l.Proxy != "http://p.example:1" {
		t.Fatalf("dsh keeps the server's own setup: %+v %v", l, err)
	}
	// The default hook decides first: an account default is not asked about.
	h.ModelAccountDefault = func(actor, platform string) string { return "ma_def" }
	n := len(asked)
	if l, err := m.startAccount(h, "ann", "codex", ""); err != nil || l.ID != "ma_def" || len(asked) != n {
		t.Fatalf("default account: %+v %v %v", l, err, asked)
	}
	// Harnesses without accounts are never asked about.
	if _, err := m.startAccount(h, "ann", "echo", ""); err != nil || len(asked) != n {
		t.Fatalf("echo: %v", err)
	}
	// A running session (spawnAccount) keeps the server's own setup.
	s := &Session{Meta: pyjson.NewObject()}
	if l, err := m.spawnAccount(h, s, "ann", "codex"); err != nil || l == nil {
		t.Fatalf("running session: %+v %v", l, err)
	}
	// The launch dialog says whether the server's own setup is a choice.
	h.ModelAccountOptions = func(actor, platform string) ([]any, string) { return []any{}, "" }
	for platform, want := range map[string]bool{"codex": false, "dsh": true} {
		item := pyjson.NewObject()
		accountOptionsPublic(h, "ann", platform, item)
		if item.Value("account_server_allowed") != want {
			t.Fatalf("%s: %v", platform, item.Value("account_server_allowed"))
		}
	}
}
