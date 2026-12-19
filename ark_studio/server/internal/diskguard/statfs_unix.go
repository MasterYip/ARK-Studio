// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux || darwin

package diskguard

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func volumeMeta(path string) (totalBytes int64, devID string, ok bool) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return 0, "", false
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(path, &fs); err != nil {
		return 0, fmt.Sprintf("dev:%d", st.Dev), true
	}
	return int64(fs.Blocks) * int64(fs.Bsize), fmt.Sprintf("dev:%d", st.Dev), true
}
