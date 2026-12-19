// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package diskguard monitors free disk space across ARK Studio's data volumes
// (projects root, agent sessions root, and organization database directory)
// and sheds non-essential writes (blackbox snapshots, large uploads) when free
// space drops below a configurable critical threshold (D-0568).
package diskguard

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/platform/diskfree"
)

// Level describes the current disk headroom severity.
type Level string

const (
	LevelOK       Level = "ok"
	LevelWarn     Level = "warn"
	LevelCritical Level = "critical"
)

const (
	// DefaultWarnBytes is the default warning threshold (20 GiB, D-0568=A).
	DefaultWarnBytes int64 = 20 << 30
	// DefaultCriticalBytes is the default critical threshold (10 GiB, D-0568=A).
	DefaultCriticalBytes int64 = 10 << 30
	// DefaultPollInterval is the default background polling period.
	DefaultPollInterval = 30 * time.Second
	// CodeDiskSpaceLow is the HTTP 507 error code returned when shedding writes.
	CodeDiskSpaceLow = "DISK_SPACE_LOW"
)

// ErrDiskSpaceLow is the sentinel wrapped by LowSpaceError.
var ErrDiskSpaceLow = errors.New("disk space critically low")

// LowSpaceError is returned by AllowNonEssentialWrite when disk space is
// critically low (HTTP 507 DISK_SPACE_LOW).
type LowSpaceError struct {
	FreeBytes     int64
	CriticalBytes int64
	MountLabel    string
}

func (e *LowSpaceError) Error() string {
	freeGiB := float64(e.FreeBytes) / float64(1<<30)
	critGiB := float64(e.CriticalBytes) / float64(1<<30)
	if e.MountLabel != "" {
		return fmt.Sprintf("disk space critically low on %s (%.2f GiB free, critical threshold %.1f GiB); non-essential writes are paused", e.MountLabel, freeGiB, critGiB)
	}
	return fmt.Sprintf("disk space critically low (%.2f GiB free, critical threshold %.1f GiB); non-essential writes are paused", freeGiB, critGiB)
}

func (e *LowSpaceError) Unwrap() error { return ErrDiskSpaceLow }

// Target identifies one watched directory and its human-readable role label.
type Target struct {
	Label string
	Path  string
}

// MountStatus is the last measured headroom of one deduplicated volume.
type MountStatus struct {
	Label      string
	Path       string
	FreeBytes  int64
	TotalBytes int64
	Level      Level
}

// Status is an immutable snapshot of the guard's state.
type Status struct {
	Level         Level
	Disabled      bool
	Shedding      bool
	WarnBytes     int64
	CriticalBytes int64
	MinFreeBytes  int64
	Mounts        []MountStatus
	CheckedAt     string
}

// Config configures a disk space Guard.
type Config struct {
	Targets         []Target
	WarnBytes       int64
	CriticalBytes   int64
	HysteresisBytes int64
	Interval        time.Duration
	Disabled        bool
	// ForceEnable opts in to real-filesystem checks even under `go test`.
	ForceEnable bool
	// FreeFunc overrides diskfree.Available for deterministic tests.
	FreeFunc func(path string) (int64, bool)
	// StatFunc overrides platform total-bytes + device-ID lookup for tests.
	StatFunc func(path string) (totalBytes int64, devID string, ok bool)
	// NowFunc overrides time.Now for deterministic timestamps in tests.
	NowFunc func() time.Time
}

// Guard polls unique watched mounts and answers non-essential write admission.
type Guard struct {
	cfg      Config
	freeFn   func(string) (int64, bool)
	statFn   func(string) (int64, string, bool)
	nowFn    func() time.Time
	disabled bool

	mu        sync.RWMutex
	status    Status
	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   bool
}

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func envGiB(name string) (int64, bool) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return int64(v * float64(1<<30)), true
}

func defaultHysteresis(warnBytes, critBytes int64) int64 {
	const maxHyst int64 = 1 << 30
	if warnBytes > critBytes {
		h := (warnBytes - critBytes) / 4
		if h <= 0 {
			h = 1
		}
		if h > maxHyst {
			h = maxHyst
		}
		return h
	}
	h := critBytes / 10
	if h > maxHyst {
		h = maxHyst
	}
	if h < 0 {
		return 0
	}
	return h
}

func existingAncestor(path string) string {
	cur := filepath.Clean(path)
	if cur == "" || cur == "." {
		return cur
	}
	for {
		if _, err := os.Stat(cur); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		cur = parent
	}
}

func defaultFree(path string) (int64, bool) {
	return diskfree.Available(existingAncestor(path))
}

func defaultStat(path string) (int64, string, bool) {
	return volumeMeta(existingAncestor(path))
}

// New builds a Guard and performs an initial synchronous poll (unless disabled).
func New(cfg Config) *Guard {
	warnBytes := cfg.WarnBytes
	if warnBytes <= 0 {
		warnBytes = DefaultWarnBytes
		if v, ok := envGiB("ARK_DISK_WARN_GB"); ok {
			warnBytes = v
		}
	}
	critBytes := cfg.CriticalBytes
	if critBytes <= 0 {
		critBytes = DefaultCriticalBytes
		if v, ok := envGiB("ARK_DISK_CRITICAL_GB"); ok {
			critBytes = v
		}
	}
	if critBytes > warnBytes {
		warnBytes = critBytes
	}
	hyst := cfg.HysteresisBytes
	if hyst == 0 {
		hyst = defaultHysteresis(warnBytes, critBytes)
	} else if hyst < 0 {
		hyst = 0
	}
	interval := cfg.Interval
	if interval <= 0 {
		interval = DefaultPollInterval
	}

	disabled := cfg.Disabled || envBool("ARK_DISK_GUARD_DISABLED")
	// Under `go test`, real host disk pressure must not break unrelated tests
	// unless the test injects a fake FreeFunc/StatFunc or sets ForceEnable.
	if !disabled && testing.Testing() && cfg.FreeFunc == nil && cfg.StatFunc == nil && !cfg.ForceEnable && !envBool("ARK_DISK_GUARD_FORCE_IN_TEST") {
		disabled = true
	}

	freeFn := cfg.FreeFunc
	if freeFn == nil {
		freeFn = defaultFree
	}
	statFn := cfg.StatFunc
	if statFn == nil {
		statFn = defaultStat
	}
	nowFn := cfg.NowFunc
	if nowFn == nil {
		nowFn = time.Now
	}

	cfg.WarnBytes = warnBytes
	cfg.CriticalBytes = critBytes
	cfg.HysteresisBytes = hyst
	cfg.Interval = interval

	g := &Guard{
		cfg:      cfg,
		freeFn:   freeFn,
		statFn:   statFn,
		nowFn:    nowFn,
		disabled: disabled,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
		status: Status{
			Level:         LevelOK,
			Disabled:      disabled,
			WarnBytes:     warnBytes,
			CriticalBytes: critBytes,
			MinFreeBytes:  -1,
		},
	}
	if !disabled {
		g.Refresh()
	}
	return g
}

// Start begins periodic background polling. Calling Start multiple times is safe.
func (g *Guard) Start() {
	if g == nil || g.disabled {
		return
	}
	g.startOnce.Do(func() {
		g.mu.Lock()
		g.started = true
		g.mu.Unlock()
		go g.loop()
	})
}

// Stop terminates background polling and waits for the poller goroutine to exit.
func (g *Guard) Stop() {
	if g == nil {
		return
	}
	g.stopOnce.Do(func() {
		close(g.stopCh)
	})
	g.mu.RLock()
	started := g.started
	g.mu.RUnlock()
	if started {
		<-g.doneCh
	}
}

func (g *Guard) loop() {
	defer close(g.doneCh)
	ticker := time.NewTicker(g.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-g.stopCh:
			return
		case <-ticker.C:
			g.Refresh()
		}
	}
}

func nextLevel(prev Level, freeBytes, warnBytes, critBytes, hyst int64) Level {
	switch prev {
	case LevelCritical:
		if freeBytes >= warnBytes+hyst {
			return LevelOK
		}
		if freeBytes >= critBytes+hyst {
			return LevelWarn
		}
		return LevelCritical
	case LevelWarn:
		if freeBytes < critBytes {
			return LevelCritical
		}
		if freeBytes >= warnBytes+hyst {
			return LevelOK
		}
		return LevelWarn
	default:
		if freeBytes < critBytes {
			return LevelCritical
		}
		if freeBytes < warnBytes {
			return LevelWarn
		}
		return LevelOK
	}
}

func rawLevel(freeBytes, warnBytes, critBytes int64) Level {
	if freeBytes < critBytes {
		return LevelCritical
	}
	if freeBytes < warnBytes {
		return LevelWarn
	}
	return LevelOK
}

// Refresh synchronously polls all unique watched mounts and updates status.
func (g *Guard) Refresh() Status {
	if g == nil {
		return Status{Level: LevelOK, Disabled: true, MinFreeBytes: -1}
	}
	if g.disabled {
		return g.Status()
	}

	type dedupEntry struct {
		labels []string
		path   string
		free   int64
		total  int64
		hasOK  bool
	}
	byDev := map[string]*dedupEntry{}
	var order []string

	for _, t := range g.cfg.Targets {
		p := strings.TrimSpace(t.Path)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		label := strings.TrimSpace(t.Label)
		if label == "" {
			label = filepath.Base(clean)
		}
		total, devID, statOK := g.statFn(clean)
		if !statOK || devID == "" {
			devID = "path:" + clean
		}
		if entry, exists := byDev[devID]; exists {
			found := false
			for _, existing := range entry.labels {
				if existing == label {
					found = true
					break
				}
			}
			if !found {
				entry.labels = append(entry.labels, label)
			}
			continue
		}
		free, ok := g.freeFn(clean)
		entry := &dedupEntry{
			labels: []string{label},
			path:   clean,
			free:   free,
			total:  total,
			hasOK:  ok,
		}
		byDev[devID] = entry
		order = append(order, devID)
	}

	mounts := make([]MountStatus, 0, len(order))
	minFree := int64(-1)
	for _, devID := range order {
		e := byDev[devID]
		if !e.hasOK {
			continue
		}
		if minFree < 0 || e.free < minFree {
			minFree = e.free
		}
		mounts = append(mounts, MountStatus{
			Label:      strings.Join(e.labels, ", "),
			Path:       e.path,
			FreeBytes:  e.free,
			TotalBytes: e.total,
			Level:      rawLevel(e.free, g.cfg.WarnBytes, g.cfg.CriticalBytes),
		})
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	prev := g.status.Level
	level := LevelOK
	if minFree >= 0 {
		level = nextLevel(prev, minFree, g.cfg.WarnBytes, g.cfg.CriticalBytes, g.cfg.HysteresisBytes)
	}
	g.status = Status{
		Level:         level,
		Disabled:      false,
		Shedding:      level == LevelCritical,
		WarnBytes:     g.cfg.WarnBytes,
		CriticalBytes: g.cfg.CriticalBytes,
		MinFreeBytes:  minFree,
		Mounts:        mounts,
		CheckedAt:     g.nowFn().UTC().Format(time.RFC3339),
	}
	return g.cloneStatusLocked()
}

func (g *Guard) cloneStatusLocked() Status {
	s := g.status
	if len(s.Mounts) > 0 {
		cp := make([]MountStatus, len(s.Mounts))
		copy(cp, s.Mounts)
		s.Mounts = cp
	}
	return s
}

// Status returns the most recently polled disk guard state.
func (g *Guard) Status() Status {
	if g == nil {
		return Status{Level: LevelOK, Disabled: true, MinFreeBytes: -1}
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cloneStatusLocked()
}

// Disabled reports whether disk guard enforcement is disabled.
func (g *Guard) Disabled() bool {
	return g == nil || g.disabled
}

// AllowNonEssentialWrite returns a *LowSpaceError (wrapping ErrDiskSpaceLow,
// HTTP 507 DISK_SPACE_LOW) when disk space is in the critical state or when
// estimatedBytes would push any watched volume below the critical threshold.
func (g *Guard) AllowNonEssentialWrite(estimatedBytes int64) error {
	if g == nil || g.disabled {
		return nil
	}
	st := g.Status()
	if st.MinFreeBytes < 0 {
		return nil
	}
	wouldDropBelow := estimatedBytes > 0 && st.MinFreeBytes-estimatedBytes < st.CriticalBytes
	if st.Level != LevelCritical && !wouldDropBelow {
		return nil
	}
	label := ""
	for _, m := range st.Mounts {
		if m.FreeBytes == st.MinFreeBytes {
			label = m.Label
			break
		}
	}
	return &LowSpaceError{
		FreeBytes:     st.MinFreeBytes,
		CriticalBytes: st.CriticalBytes,
		MountLabel:    label,
	}
}
