// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: GET /api/graph/activity[?days=N] answers the force graph's
// activity mode (store.GraphActivity): per live unit the last activity time
// and the number of activity rows in the last N days (1..365, default 7).
// Cached like /api/graph (store CacheKey + today).

import "arkstudio/go/internal/compat/pyjson"

const graphActivityPath = "/api/graph/activity"

var graphActivityGoOnly = []PortedRoute{{"goonly:exact:" + graphActivityPath, "GET,HEAD"}}

func (c *reqCtx) getGraphActivity() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	days := c.qInt("days", 7, 1, 365)
	return c.cachedRead(p, func() (*pyjson.Object, error) { return p.Store.GraphActivity(c.ctx, days) })
}
