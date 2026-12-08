// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows && !linux && !darwin

package diskfree

func available(string) (int64, bool) { return 0, false }
