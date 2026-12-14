// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !unix

package gpu

import "os"

func tryFlockExclusive(_ *os.File) (bool, error) {
	return true, nil
}

func unlockFlock(_ *os.File) {}
