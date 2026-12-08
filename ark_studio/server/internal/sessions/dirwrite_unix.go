// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package sessions

import "golang.org/x/sys/unix"

// canWriteDir reports whether this process may create entries in dir.
// Codex's Linux sandbox (bubblewrap) creates a `.git` mount point in every
// writable root that has none; in a root it cannot write (a shared /data)
// that fails and every command of the turn fails with "Can't mkdir
// <root>/.git: Permission denied".
var canWriteDir = func(dir string) bool { return unix.Access(dir, unix.W_OK) == nil }
