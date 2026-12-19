// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !windows

package cgroup

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"arkstudio/go/internal/platform/procx"
)

func platformAvailable() bool    { return false }
func systemdUserAvailable() bool { return false }

func resolveSelfExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, rerr := filepath.EvalSymlinks(exe); rerr == nil && real != "" {
		return real, nil
	}
	return exe, nil
}

func wrapCommand(spec Spec, argv []string) ([]string, Scope, bool) {
	return argv, Scope{Slice: spec.Slice, StartedAt: time.Now()}, false
}

func ensureSystemdEnv(env []string) []string { return env }
func selfCgroupPath() string                 { return "" }
func processCgroupPath(int) string           { return "" }
func scopeCgroupPath(string, string) string  { return "" }

func reclaim(_ context.Context, scope Scope, grace time.Duration) ReclaimResult {
	var res ReclaimResult
	if scope.FallbackPID > 1 {
		res.Empty = procx.GracefulKillTree(scope.FallbackPID, grace)
	} else {
		res.Empty = true
	}
	return res
}

func listScopes(string, string) ([]ScopeInfo, error) { return nil, nil }
func enableSubreaper() error                         { return nil }
