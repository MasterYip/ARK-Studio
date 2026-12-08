// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package server

// readRegistryMimes: only Windows has a registry; other hosts use the
// mime.types files.
func readRegistryMimes(func(ctype, ext string)) {}
