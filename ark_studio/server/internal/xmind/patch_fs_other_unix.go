// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !windows

package xmind

func renameNoReplaceAt(oldDirFD int, oldName string, newDirFD int, newName string) error {
	return linkNoReplaceAt(oldDirFD, oldName, newDirFD, newName)
}
