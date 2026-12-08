// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package workspace

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestShell(t *testing.T, m *ShellManager) *Shell {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("no pseudo-terminal on", runtime.GOOS)
	}
	choice := ""
	if runtime.GOOS == "windows" {
		choice = "powershell" // present on every Windows; pwsh may not be
	} else if _, err := exec.LookPath("bash"); err == nil {
		choice = "bash"
	}
	s, err := m.Create(ShellSpec{ProjectID: "p1", ProjectPath: t.TempDir(), Creator: "ana", Shell: choice, Cols: 100, Rows: 30})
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

// waitOutput reads the shell from offset 0 until want shows up.
func waitOutput(t *testing.T, s *Shell, want string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		data, _, _ := s.ReadFrom(0, ShellScrollback)
		if bytes.Contains(data, []byte(want)) {
			return string(data)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %q in output:\n%q", want, data)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func line(cmd string) []byte { return []byte(cmd + "\r") }

func TestShellEchoResizeInterrupt(t *testing.T) {
	m := NewShellManager()
	var mu sync.Mutex
	var events []ShellEvent
	m.OnEvent = func(e ShellEvent) { mu.Lock(); events = append(events, e); mu.Unlock() }
	s := newTestShell(t, m)

	// Echo through the PTY: the computed value appears, not only the typed text.
	if runtime.GOOS == "windows" {
		s.Write(line(`echo "ARK_$(40+2)"`))
	} else {
		s.Write(line(`echo ARK_$((40+2))`))
	}
	waitOutput(t, s, "ARK_42", 20*time.Second)

	// Resize: the program inside sees the new window size.
	if err := s.Resize(int64(123), int64(37)); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		s.Write(line(`echo "W$($Host.UI.RawUI.WindowSize.Width)x$($Host.UI.RawUI.WindowSize.Height)"`))
		waitOutput(t, s, "W123x37", 20*time.Second)
	} else {
		s.Write(line(`echo "W$(stty size | tr ' ' x)"`))
		waitOutput(t, s, "W37x123", 20*time.Second)
	}
	if err := s.Resize(int64(0), int64(5)); err == nil {
		t.Fatal("cols 0 accepted")
	}

	// Ctrl+C interrupts the foreground program; the shell lives on.
	if runtime.GOOS == "windows" {
		s.Write(line(`Start-Sleep -Seconds 60`))
	} else {
		s.Write(line(`sleep 60`))
	}
	time.Sleep(700 * time.Millisecond)
	start := time.Now()
	s.Write([]byte{0x03})
	time.Sleep(300 * time.Millisecond)
	if runtime.GOOS == "windows" {
		s.Write(line(`echo "AFTER_$(1+1)"`))
	} else {
		s.Write(line(`echo AFTER_$((1+1))`))
	}
	waitOutput(t, s, "AFTER_2", 20*time.Second)
	if time.Since(start) > 30*time.Second || !s.Running() {
		t.Fatalf("Ctrl+C did not interrupt (running=%v)", s.Running())
	}

	// Reattach: from an offset, exactly the bytes after it; from 0, all of them.
	all, end, reset := s.ReadFrom(0, ShellScrollback)
	if reset || end != s.Offset() || len(all) == 0 {
		t.Fatalf("replay: reset=%v end=%d offset=%d", reset, end, s.Offset())
	}
	tail, end2, reset := s.ReadFrom(int64(len(all)/2), ShellScrollback)
	if reset || end2 != end || !bytes.Equal(tail, all[len(all)/2:]) {
		t.Fatalf("partial replay: reset=%v %d", reset, end2)
	}
	if _, _, reset := s.ReadFrom(end+100, 10); !reset {
		t.Fatal("an offset from the future was not reset")
	}

	// exit ends it; the close event carries the exit code.
	s.Write(line("exit 3"))
	select {
	case <-s.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("exit did not end the shell")
	}
	if code, ok := s.ExitCode(); !ok || code != 3 {
		t.Fatalf("exit code %d %v", code, ok)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[0].Action != "open" || events[1].Action != "close" || events[1].ExitCode != 3 || events[1].Reason != "exited" {
		t.Fatalf("events %+v", events)
	}
	if err := s.Write([]byte("x")); err == nil {
		t.Fatal("write to an ended shell")
	}
}

func TestShellKillAndSweep(t *testing.T) {
	m := NewShellManager()
	m.DetachedTTL = 50 * time.Millisecond
	s := newTestShell(t, m)
	if runtime.GOOS == "windows" {
		s.Write(line(`echo "UP_$(1+1)"`))
	} else {
		s.Write(line(`echo UP_$((1+1))`))
	}
	waitOutput(t, s, "UP_2", 20*time.Second)
	_, detach := s.Attach()
	time.Sleep(100 * time.Millisecond)
	m.SweepNow()
	if !s.Running() {
		t.Fatal("an attached shell was swept")
	}
	detach()
	time.Sleep(100 * time.Millisecond)
	m.SweepNow()
	select {
	case <-s.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("a detached shell was not hung up")
	}
	if got := s.Public().Value("reason"); got != "detached" {
		t.Fatalf("reason %v", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for m.Lookup(s.ID) != nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if m.Lookup(s.ID) != nil {
		t.Fatal("a killed shell is still listed")
	}
}

func TestShellOwnerAndLimits(t *testing.T) {
	m := NewShellManager()
	// Fake running shells of ana fill her quota.
	for i := 0; i < ShellMaxPerUser; i++ {
		id := "sh_fake" + string(rune('a'+i))
		m.shells[id] = &Shell{ID: id, ProjectID: "p1", Creator: "Ana", done: make(chan struct{}), subs: map[chan struct{}]struct{}{}}
	}
	_, err := m.Create(ShellSpec{ProjectID: "p1", ProjectPath: t.TempDir(), Creator: "ana"})
	if we, ok := err.(*Error); !ok || we.Status != 409 {
		t.Fatalf("over the per-user limit: %v", err)
	}
	if _, err := m.Get("sh_fakea", "p1", "bob"); err == nil {
		t.Fatal("another person reached ana's terminal")
	}
	if _, err := m.Get("sh_fakea", "p2", "ana"); err == nil {
		t.Fatal("another project reached ana's terminal")
	}
	if _, err := m.Get("sh_fakea", "p1", "ANA"); err != nil {
		t.Fatal(err)
	}
	if n := len(m.List("p1", "bob").Value("terminals").([]any)); n != 0 {
		t.Fatalf("bob sees %d terminals", n)
	}
	// A cwd outside the project is refused before anything starts.
	m2 := NewShellManager()
	if _, err := m2.Create(ShellSpec{ProjectID: "p1", ProjectPath: t.TempDir(), Cwd: "../..", Creator: "ana"}); err == nil {
		t.Fatal("cwd outside the project accepted")
	}
}

func TestShellRing(t *testing.T) {
	s := &Shell{subs: map[chan struct{}]struct{}{}}
	chunk := bytes.Repeat([]byte("0123456789abcde\n"), 1024) // 16 KiB
	for i := 0; i < 100; i++ {                               // 1.6 MiB > the ring
		s.appendLocked(chunk)
	}
	if s.total != int64(100*len(chunk)) || len(s.ring) != ShellScrollback {
		t.Fatalf("total %d ring %d", s.total, len(s.ring))
	}
	data, next, reset := s.ReadFrom(0, ShellScrollback)
	if !reset || next != s.total || len(data) == 0 || data[0] != '0' {
		t.Fatalf("reset=%v next=%d first=%q", reset, next, data[:1])
	}
	if !bytes.HasSuffix(data, chunk[len(chunk)-32:]) {
		t.Fatal("replay does not end with the newest bytes")
	}
	// A recent offset replays exactly the rest across the wrap point.
	from := s.total - 5000
	data, next, reset = s.ReadFrom(from, ShellScrollback)
	if reset || next != s.total || len(data) != 5000 {
		t.Fatalf("recent: reset=%v len=%d", reset, len(data))
	}
	whole := bytes.Repeat(chunk, 100)
	if !bytes.Equal(data, whole[len(whole)-5000:]) {
		t.Fatal("wrapped read differs")
	}
	// Limits are honoured.
	data, next, _ = s.ReadFrom(from, 100)
	if len(data) != 100 || next != from+100 {
		t.Fatalf("limit: %d %d", len(data), next)
	}
	if cleanTitle(" a\x1b]0;x\x07b "+strings.Repeat("z", 200)) != "a]0;xb "+strings.Repeat("z", ShellMaxTitle-7) {
		t.Fatalf("title %q", cleanTitle(" a\x1b]0;x\x07b "+strings.Repeat("z", 200)))
	}
}
