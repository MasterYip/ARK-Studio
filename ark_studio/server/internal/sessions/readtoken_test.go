// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"errors"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// D-0043: a Linux account the server cannot determine refuses the launch;
// the process never starts as the server account.
func TestLinuxAccountHookErrorFailsClosed(t *testing.T) {
	m := streamManager(t)
	h := &Hooks{LinuxAccount: func(string) (string, error) {
		return "", &Error{Message: "lookup failed", Status: 503, Code: "LINUX_ACCOUNT_UNAVAILABLE"}
	}}
	_, err := m.Start(h, pyjson.NewObject("platform", "claude", "prompt", "hi"), "http://127.0.0.1:1", "alice")
	var se *Error
	if !errors.As(err, &se) || se.Code != "LINUX_ACCOUNT_UNAVAILABLE" || se.Status != 503 {
		t.Fatalf("start: %v", err)
	}
	for _, s := range m.Sessions() {
		if m.IsActive(s) || metaOf(m, s, "pid") != nil || metaOf(m, s, "read_token") != nil {
			t.Fatalf("a refused launch left a process or a token: %v", s.Meta)
		}
	}
}

func TestReadTokenIdleTTL(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "slow start"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	token, _ := metaOf(m, s, "read_token").(string)
	if token == "" || m.ForReadToken(token) != s {
		t.Fatal("a running session's token works")
	}
	old := ReadTokenIdleTTL
	defer func() { ReadTokenIdleTTL = old }()
	m.SetMeta(s, "last_activity_at", time.Now().UTC().Add(-2*time.Hour).Format("2006-01-02T15:04:05+00:00"))
	ReadTokenIdleTTL = time.Hour
	if m.ForReadToken(token) != nil {
		t.Fatal("idle past the TTL: refused")
	}
}
