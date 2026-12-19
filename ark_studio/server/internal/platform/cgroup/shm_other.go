// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux

package cgroup

import "time"

func ensureSHMDir(string) string             { return "" }
func cleanupSHM(string, time.Time) int       { return 0 }
func hasConflictingOwner([]int, string) bool { return false }
