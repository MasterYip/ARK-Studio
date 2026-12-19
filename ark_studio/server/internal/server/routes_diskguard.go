// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Disk space guard endpoints and non-essential write shedding helpers (T-0722, D-0568).
//
//   GET /api/system/disk-guard   current level, thresholds, and watched mount free/total bytes

import (
	"path/filepath"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/diskguard"
	"arkstudio/go/internal/org"
)

const (
	diskGuardPath           = "/api/system/disk-guard"
	nonEssentialUploadBytes = int64(1 << 20) // 1 MiB
)

var diskGuardGoOnly = []PortedRoute{
	{"goonly:exact:" + diskGuardPath, "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, diskGuardGoOnly...) }

func (a *App) setupDiskGuard(sessionsRoot string) {
	orgDir := filepath.Dir(org.DefaultPath(a.Root))
	a.DiskGuard = diskguard.New(diskguard.Config{
		Targets: []diskguard.Target{
			{Label: "projects", Path: a.Root},
			{Label: "sessions", Path: sessionsRoot},
			{Label: "org", Path: orgDir},
		},
	})
	a.DiskGuard.Start()
}

// SetDiskGuard swaps the active Guard (used by tests to inject synthetic disk
// headroom without touching host volumes). It stops the previous guard and
// rebinds Blackbox's write guard if configured.
func (a *App) SetDiskGuard(g *diskguard.Guard) {
	if a.DiskGuard != nil && a.DiskGuard != g {
		a.DiskGuard.Stop()
	}
	a.DiskGuard = g
	if a.Blackbox != nil {
		if g != nil {
			a.Blackbox.AllowWrite = g.AllowNonEssentialWrite
		} else {
			a.Blackbox.AllowWrite = nil
		}
	}
}

// diskGuardHealthSummary returns the compact, path-free disk_guard summary
// attached to GET /api/health when the guard is active (nil when disabled).
func (a *App) diskGuardHealthSummary() *pyjson.Object {
	if a.DiskGuard == nil || a.DiskGuard.Disabled() {
		return nil
	}
	st := a.DiskGuard.Status()
	out := pyjson.NewObject(
		"level", string(st.Level),
		"shedding", st.Shedding,
		"warn_bytes", st.WarnBytes,
		"critical_bytes", st.CriticalBytes,
	)
	if st.MinFreeBytes >= 0 {
		out.Set("min_free_bytes", st.MinFreeBytes)
	}
	return out
}

// guardLargeUpload rejects non-essential uploads above 1 MiB with HTTP 507
// DISK_SPACE_LOW when the disk guard is in critical state.
func (c *reqCtx) guardLargeUpload(estimatedBytes int64) error {
	if estimatedBytes <= nonEssentialUploadBytes || c.app.DiskGuard == nil {
		return nil
	}
	return c.app.DiskGuard.AllowNonEssentialWrite(estimatedBytes)
}

func (c *reqCtx) diskGuardCanSeePaths() bool {
	if c.app.Auth() == nil {
		return true
	}
	if c.session == nil || c.actor() == "" || c.app.Org == nil {
		return false
	}
	return c.app.Org.RequireOrgAdmin(c.ctx, c.actor()) == nil
}

// diskGuardGet answers GET /api/system/disk-guard.
func (c *reqCtx) diskGuardGet() error {
	var st diskguard.Status
	if c.app.DiskGuard != nil {
		st = c.app.DiskGuard.Status()
	} else {
		st = diskguard.Status{
			Level:         diskguard.LevelOK,
			Disabled:      true,
			WarnBytes:     diskguard.DefaultWarnBytes,
			CriticalBytes: diskguard.DefaultCriticalBytes,
			MinFreeBytes:  -1,
		}
	}
	showPaths := c.diskGuardCanSeePaths()
	mounts := make([]any, 0, len(st.Mounts))
	for _, m := range st.Mounts {
		item := pyjson.NewObject(
			"label", m.Label,
			"free_bytes", m.FreeBytes,
			"total_bytes", m.TotalBytes,
			"level", string(m.Level),
		)
		if showPaths {
			item.Set("path", m.Path)
		}
		mounts = append(mounts, item)
	}
	out := pyjson.NewObject(
		"level", string(st.Level),
		"disabled", st.Disabled,
		"shedding", st.Shedding,
		"warn_bytes", st.WarnBytes,
		"critical_bytes", st.CriticalBytes,
		"mounts", mounts,
	)
	if st.MinFreeBytes >= 0 {
		out.Set("min_free_bytes", st.MinFreeBytes)
	}
	if st.CheckedAt != "" {
		out.Set("checked_at", st.CheckedAt)
	}
	c.ok(out)
	return nil
}
