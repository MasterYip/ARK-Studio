// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package xmind

import (
	"errors"

	"golang.org/x/sys/unix"
)

func renameNoReplaceAt(oldDirFD int, oldName string, newDirFD int, newName string) error {
	err := unix.Renameat2(oldDirFD, oldName, newDirFD, newName, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
		return linkNoReplaceAt(oldDirFD, oldName, newDirFD, newName)
	}
	return err
}
