// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package pyos

import "syscall"

func executable(name string) bool { return syscall.Access(name, 1) == nil }
