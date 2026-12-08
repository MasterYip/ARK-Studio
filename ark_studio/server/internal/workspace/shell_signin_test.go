// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package workspace

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/linuxacct"
)

// The marker is taken out of the output even when it arrives in pieces;
// output around it is kept in order.
func TestSignInMarkerScan(t *testing.T) {
	marker := []byte(linuxacct.SignInMarker("n0nce"))
	s := &Shell{signIn: SignInPending, marker: marker}
	stream := append(append([]byte("Password: \r\n"), marker...), []byte("bob@host:~$ ")...)
	var out []byte
	signed := 0
	for i := 0; i < len(stream); i += 3 { // three bytes per read
		chunk, ok := s.scanSignInLocked(stream[i:min(i+3, len(stream))])
		out = append(out, chunk...)
		if ok {
			signed++
			out = append(out, stream[min(i+3, len(stream)):]...)
			break
		}
	}
	if signed != 1 || s.signIn != SignInOK {
		t.Fatalf("signed %d, state %q", signed, s.signIn)
	}
	if string(out) != "Password: \r\nbob@host:~$ " {
		t.Fatalf("output %q", out)
	}
	// Bytes that only look like the start of the marker are not lost.
	s = &Shell{signIn: SignInPending, marker: marker}
	a, _ := s.scanSignInLocked([]byte("x\x1b]69"))
	b, _ := s.scanSignInLocked([]byte("Z"))
	if got := string(a) + string(b); got != "x\x1b]69Z" {
		t.Fatalf("held bytes lost: %q", got)
	}
	if markerPrefixLen([]byte("abc"), marker) != 0 || markerPrefixLen([]byte("a\x1b]"), marker) != 2 {
		t.Fatal("markerPrefixLen")
	}
}

// fakeSu stands in for su(1): it asks for a password with echo off and
// runs the -c script only for the right one.
func fakeSu(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("sign-in terminals are for Linux servers")
	}
	path := filepath.Join(t.TempDir(), "su")
	script := "#!/bin/sh\nprintf 'Password: '\nstty -echo 2>/dev/null\nIFS= read -r pw\nstty echo 2>/dev/null\necho\n" +
		"[ \"$pw\" = open-sesame ] || { echo 'su: Authentication failure'; exit 1; }\nexec /bin/sh -c \"$3\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func signInShell(t *testing.T, m *ShellManager, tools linuxacct.SignInTools, account string) *Shell {
	t.Helper()
	s, err := m.Create(ShellSpec{ProjectID: "p1", ProjectPath: t.TempDir(), Creator: "ana", Account: account,
		SignIn: &tools, Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		m.Kill(s, "test")
		select {
		case <-s.Done():
		case <-time.After(10 * time.Second):
		}
	})
	return s
}

func waitShellDone(t *testing.T, s *Shell) {
	t.Helper()
	select {
	case <-s.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the terminal did not end")
	}
}

func TestShellSignIn(t *testing.T) {
	tools := linuxacct.SignInTools{Su: fakeSu(t)}
	m := NewShellManager()
	var mu sync.Mutex
	var events []ShellEvent
	m.OnEvent = func(e ShellEvent) { mu.Lock(); events = append(events, e); mu.Unlock() }
	actions := func() string {
		mu.Lock()
		defer mu.Unlock()
		var out []string
		for _, e := range events {
			out = append(out, e.Action+":"+e.Reason)
		}
		return strings.Join(out, " ")
	}

	// Right password: the shell starts, the marker never reaches the client.
	s := signInShell(t, m, tools, "ghost")
	if s.SignIn() != SignInPending || m.PendingSignIns("ana") != 1 {
		t.Fatalf("state %q, pending %d", s.SignIn(), m.PendingSignIns("ana"))
	}
	waitOutput(t, s, "Password:", 10*time.Second)
	s.Write(line("open-sesame"))
	s.Write(line(`echo ARK_$((40+2))`))
	out := waitOutput(t, s, "ARK_42", 20*time.Second)
	if s.SignIn() != SignInOK || strings.Contains(out, "6973") || strings.Contains(out, "open-sesame") {
		t.Fatalf("state %q, output %q", s.SignIn(), out)
	}
	if s.Public().Value("signin") != SignInOK || m.PendingSignIns("ana") != 0 {
		t.Fatalf("public %v", s.Public())
	}
	m.Kill(s, "closed")
	waitShellDone(t, s)

	// Wrong password: su ends, and the terminal with it; no shell ran.
	s = signInShell(t, m, tools, "ghost")
	waitOutput(t, s, "Password:", 10*time.Second)
	s.Write(line("guess"))
	waitShellDone(t, s)
	data, _, _ := s.ReadFrom(0, ShellScrollback)
	if s.SignIn() != SignInFailed || s.Public().Value("reason") != "signin_failed" || bytes.Contains(data, []byte("guess")) {
		t.Fatalf("state %q, public %v, output %q", s.SignIn(), s.Public(), data)
	}
	if got := actions(); !strings.Contains(got, "signin:") || !strings.Contains(got, "close:signin_failed") {
		t.Fatalf("events %s", got)
	}

	// Nobody types the password: hung up after SignInTTL, not counted as a failure.
	m.SignInTTL = time.Millisecond
	s = signInShell(t, m, tools, "ghost")
	waitOutput(t, s, "Password:", 10*time.Second)
	m.SweepNow()
	waitShellDone(t, s)
	if s.Public().Value("reason") != "signin_timeout" || s.SignIn() != SignInPending {
		t.Fatalf("timeout: %v", s.Public())
	}
}

// The real su(1) with an account that does not exist: refused, the
// terminal ends without a shell. No account is created or touched.
func TestShellSignInRealSuUnknownAccount(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	su, err := exec.LookPath("su")
	if err != nil {
		t.Skip("no su")
	}
	m := NewShellManager()
	s := signInShell(t, m, linuxacct.SignInTools{Su: su}, "arknosuchuser")
	waitShellDone(t, s)
	data, _, _ := s.ReadFrom(0, ShellScrollback)
	if s.SignIn() != SignInFailed {
		t.Fatalf("state %q, output %q", s.SignIn(), data)
	}
}
