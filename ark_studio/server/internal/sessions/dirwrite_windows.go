// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package sessions

// canWriteDir: the Windows sandbox has no mount points to create; every
// registered place is passed on (dirwrite_unix.go).
var canWriteDir = func(string) bool { return true }
