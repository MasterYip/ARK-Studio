// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"testing"

	"arkstudio/go/internal/platform/testpath"
)

// TestMain keeps PATH to the tools the tests run (see testpath).
func TestMain(m *testing.M) {
	os.Exit(testpath.Run(m.Run))
}
