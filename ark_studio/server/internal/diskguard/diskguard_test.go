// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package diskguard

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestGuardLevelsHysteresisAndWriteShedding(t *testing.T) {
	const gib = int64(1 << 30)
	var free atomic.Int64
	free.Store(25 * gib)

	g := New(Config{
		Targets: []Target{
			{Label: "projects", Path: "/vol/projects"},
			{Label: "sessions", Path: "/vol/sessions"},
			{Label: "org", Path: "/vol/org"},
		},
		WarnBytes:       20 * gib,
		CriticalBytes:   10 * gib,
		HysteresisBytes: 1 * gib,
		FreeFunc: func(string) (int64, bool) {
			return free.Load(), true
		},
		StatFunc: func(string) (int64, string, bool) {
			// All three targets live on the same device and should dedupe to 1 mount.
			return 100 * gib, "dev:42", true
		},
		NowFunc: func() time.Time {
			return time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)
		},
	})
	defer g.Stop()

	st := g.Status()
	if st.Disabled || st.Level != LevelOK || st.Shedding {
		t.Fatalf("expected ok state, got %+v", st)
	}
	if len(st.Mounts) != 1 || st.Mounts[0].Label != "projects, sessions, org" || st.Mounts[0].TotalBytes != 100*gib {
		t.Fatalf("expected single deduped mount, got %+v", st.Mounts)
	}
	if err := g.AllowNonEssentialWrite(2 << 20); err != nil {
		t.Fatalf("unexpected write rejection in ok state: %v", err)
	}

	// Drop into warn (15 GiB < 20 GiB).
	free.Store(15 * gib)
	st = g.Refresh()
	if st.Level != LevelWarn || st.Shedding {
		t.Fatalf("expected warn without shedding, got %+v", st)
	}
	if err := g.AllowNonEssentialWrite(2 << 20); err != nil {
		t.Fatalf("unexpected write rejection in warn state: %v", err)
	}

	// Hysteresis: rising to 20.5 GiB stays warn until >= 21 GiB.
	free.Store(20*gib + 512<<20)
	st = g.Refresh()
	if st.Level != LevelWarn {
		t.Fatalf("expected hysteresis to keep warn at 20.5 GiB, got %+v", st)
	}
	free.Store(21 * gib)
	st = g.Refresh()
	if st.Level != LevelOK {
		t.Fatalf("expected recovery to ok at 21 GiB, got %+v", st)
	}

	// Drop into critical (8 GiB < 10 GiB).
	free.Store(8 * gib)
	st = g.Refresh()
	if st.Level != LevelCritical || !st.Shedding {
		t.Fatalf("expected critical shedding state, got %+v", st)
	}
	err := g.AllowNonEssentialWrite(0)
	if !errors.Is(err, ErrDiskSpaceLow) {
		t.Fatalf("expected ErrDiskSpaceLow, got %v", err)
	}
	var low *LowSpaceError
	if !errors.As(err, &low) || low.FreeBytes != 8*gib || low.CriticalBytes != 10*gib {
		t.Fatalf("unexpected LowSpaceError details: %+v", low)
	}

	// Hysteresis: 10.5 GiB stays critical until >= 11 GiB.
	free.Store(10*gib + 512<<20)
	st = g.Refresh()
	if st.Level != LevelCritical || !st.Shedding {
		t.Fatalf("expected hysteresis to keep critical at 10.5 GiB, got %+v", st)
	}
	free.Store(11 * gib)
	st = g.Refresh()
	if st.Level != LevelWarn || st.Shedding {
		t.Fatalf("expected recovery from critical to warn at 11 GiB, got %+v", st)
	}
}

func TestGuardMultipleVolumesUsesWorstMount(t *testing.T) {
	const gib = int64(1 << 30)
	g := New(Config{
		Targets: []Target{
			{Label: "projects", Path: "/volA/projects"},
			{Label: "sessions", Path: "/volB/sessions"},
		},
		WarnBytes:       20 * gib,
		CriticalBytes:   10 * gib,
		HysteresisBytes: 1 * gib,
		FreeFunc: func(p string) (int64, bool) {
			if p == "/volA/projects" {
				return 80 * gib, true
			}
			return 5 * gib, true
		},
		StatFunc: func(p string) (int64, string, bool) {
			if p == "/volA/projects" {
				return 200 * gib, "dev:1", true
			}
			return 50 * gib, "dev:2", true
		},
	})
	defer g.Stop()

	st := g.Status()
	if len(st.Mounts) != 2 || st.Level != LevelCritical || st.MinFreeBytes != 5*gib {
		t.Fatalf("expected 2 mounts and critical min=5GiB, got %+v", st)
	}
	err := g.AllowNonEssentialWrite(2 << 20)
	var low *LowSpaceError
	if !errors.As(err, &low) || low.MountLabel != "sessions" {
		t.Fatalf("expected sessions mount error, got %v", err)
	}
}

func TestGuardDefaultDisabledInGoTestAndEnvOverrides(t *testing.T) {
	// Default New without FreeFunc under `go test` must be safely disabled so
	// unrelated tests never fail on a low-space development host.
	g := New(Config{Targets: []Target{{Label: "projects", Path: t.TempDir()}}})
	defer g.Stop()
	if !g.Disabled() || g.Status().Level != LevelOK {
		t.Fatalf("expected test-safe disabled guard, got %+v", g.Status())
	}
	if err := g.AllowNonEssentialWrite(100 << 20); err != nil {
		t.Fatalf("disabled guard must allow writes, got %v", err)
	}

	// Env overrides for warn/critical thresholds and explicit disable escape hatch.
	t.Setenv("ARK_DISK_WARN_GB", "30")
	t.Setenv("ARK_DISK_CRITICAL_GB", "12")
	g2 := New(Config{
		Targets:  []Target{{Label: "projects", Path: "/x"}},
		FreeFunc: func(string) (int64, bool) { return 15 << 30, true },
		StatFunc: func(string) (int64, string, bool) { return 100 << 30, "dev:1", true },
	})
	defer g2.Stop()
	st := g2.Status()
	if st.WarnBytes != 30<<30 || st.CriticalBytes != 12<<30 || st.Level != LevelWarn {
		t.Fatalf("expected env overrides warn=30GiB crit=12GiB level=warn, got %+v", st)
	}

	t.Setenv("ARK_DISK_GUARD_DISABLED", "1")
	g3 := New(Config{
		Targets:  []Target{{Label: "projects", Path: "/x"}},
		FreeFunc: func(string) (int64, bool) { return 1 << 20, true },
		StatFunc: func(string) (int64, string, bool) { return 100 << 30, "dev:1", true },
	})
	defer g3.Stop()
	if !g3.Disabled() || g3.AllowNonEssentialWrite(10<<20) != nil {
		t.Fatalf("ARK_DISK_GUARD_DISABLED=1 must disable guard, got %+v", g3.Status())
	}
}

func TestGuardStartStopLifecycle(t *testing.T) {
	var polls atomic.Int32
	g := New(Config{
		Targets:  []Target{{Label: "projects", Path: "/x"}},
		Interval: 15 * time.Millisecond,
		FreeFunc: func(string) (int64, bool) {
			polls.Add(1)
			return 50 << 30, true
		},
		StatFunc: func(string) (int64, string, bool) { return 100 << 30, "dev:1", true },
	})
	g.Start()
	deadline := time.Now().Add(time.Second)
	for polls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	g.Stop()
	g.Stop() // idempotent
	if polls.Load() < 3 {
		t.Fatalf("expected background poller to run, got %d polls", polls.Load())
	}
}
