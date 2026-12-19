// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !darwin

package diskguard

import "path/filepath"

func volumeMeta(path string) (totalBytes int64, devID string, ok bool) {
	vol := filepath.VolumeName(path)
	if vol != "" {
		return 0, "vol:" + vol, true
	}
	return 0, "path:" + filepath.Clean(path), true
}
