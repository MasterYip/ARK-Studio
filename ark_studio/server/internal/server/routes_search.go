// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import searchapi "arkstudio/go/internal/api/search"

// Workbench Search routes live in internal/api/search (GET /api/workspace/grep
// goes through internal/api/workspace); this is the registration entry point
// for router.go.

func (c *reqCtx) searchNodes() error { return searchapi.Nodes(c) }
