// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package diskfree reports the space left on the volume holding a folder.
package diskfree

// Available is the number of bytes this process may still write on the
// volume holding path (false when unknown).
func Available(path string) (int64, bool) { return available(path) }
