// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package pyos

// os.access(name, X_OK) is true for every existing file on Windows.
func executable(string) bool { return true }
