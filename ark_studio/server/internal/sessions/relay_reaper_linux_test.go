// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package sessions

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRelayReapsAdoptedOrphans (T-0736): the relay is a subreaper, so the
// agent's backgrounded / double-forked grandchildren are re-parented to it.
// Once they end they must be reaped (no zombie under the relay), while the
// agent's own exit status still reaches the relay's waiter.
func TestRelayReapsAdoptedOrphans(t *testing.T) {
	dir := t.TempDir()
	// Each orphan records its pid, then (after its parent is gone) its ppid.
	orphan := `echo $$ > "$1/pid$2"; sleep 0.3; awk '{print $4}' /proc/$$/stat > "$1/ppid$2.tmp"; mv "$1/ppid$2.tmp" "$1/ppid$2"`
	script := `( sh -c '` + strings.ReplaceAll(orphan, `'`, `'\''`) + `' _ "$0" 1 & )
( setsid sh -c '` + strings.ReplaceAll(orphan, `'`, `'\''`) + `' _ "$0" 2 & )
sleep 3
exit 7`
	p, err := startRelay(dir, "s_reaptest1", []string{"/bin/sh", "-c", script, dir}, dir, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	info, ok := readRelayInfo(dir)
	if !ok || info.RelayPID <= 0 {
		t.Fatal("relay.json has no relay pid")
	}
	t.Cleanup(func() { reapTestRelayDir(dir, dir); killGroup(p.childPID) })
	read := func(name string) int {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
		return n
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (read("ppid1") == 0 || read("ppid2") == 0) {
		time.Sleep(20 * time.Millisecond)
	}
	for _, i := range []string{"1", "2"} {
		if got := read("ppid" + i); got != info.RelayPID {
			t.Fatalf("orphan %s was adopted by %d, want the relay %d", i, got, info.RelayPID)
		}
	}
	// The orphans have ended; the agent (sleep 3) still runs.
	for _, i := range []string{"1", "2"} {
		pid := read("pid" + i)
		for time.Now().Before(deadline.Add(time.Second)) {
			if _, err := os.Stat("/proc/" + strconv.Itoa(pid)); os.IsNotExist(err) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if _, err := os.Stat("/proc/" + strconv.Itoa(pid)); err == nil {
			t.Fatalf("orphan %s (pid %d) was not reaped by the relay", i, pid)
		}
	}
	if z := zombieChildren(info.RelayPID); len(z) != 0 {
		t.Fatalf("zombies under the relay %d: %v", info.RelayPID, z)
	}
	if !alive(p.childPID) {
		t.Fatal("the agent ended before the orphans were checked")
	}
	code, known := p.relay.wait(dir)
	if !known || code == nil || *code != 7 {
		t.Fatalf("agent exit code: %v %v, want 7", code, known)
	}
}
