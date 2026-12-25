// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build !windows

package modelaccounts

import (
	"errors"
	"os"
	"syscall"
)

// openRegularNoFollow opens path without following symlinks and verifies on
// the open file descriptor that the target is a regular file, closing the
// Lstat-to-Open TOCTOU window (T-0992 / F-0306).
func openRegularNoFollow(path string) (*os.File, os.FileInfo, bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
			return nil, nil, false, nil
		}
		return nil, nil, false, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, false, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, info, false, nil
	}
	return f, info, true, nil
}
