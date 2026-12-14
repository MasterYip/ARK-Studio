// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: GET /api/graph/activity[?days=N&ignore_tags=1|0|prefix1,prefix2]
// answers the force graph's activity mode (store.GraphActivityWithOptions):
// per live unit the last substantive activity time and the number of activity
// rows in the last N days (1..365, default 7).
// Cached like /api/graph (store CacheKey + today + query string).

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

const graphActivityPath = "/api/graph/activity"

var graphActivityGoOnly = []PortedRoute{{"goonly:exact:" + graphActivityPath, "GET,HEAD"}}

func (c *reqCtx) graphActivityOptions() store.GraphActivityOptions {
	raw := strings.TrimSpace(c.query.First("ignore_tags", ""))
	low := strings.ToLower(raw)
	switch low {
	case "", "1", "true", "yes", "on", "default":
		return store.GraphActivityOptions{IgnoreMetaTags: true}
	case "0", "false", "no", "off", "none":
		return store.GraphActivityOptions{IgnoreMetaTags: false}
	default:
		prefixes := store.ParseIgnoredTagPrefixes(raw)
		if len(prefixes) == 0 {
			return store.GraphActivityOptions{IgnoreMetaTags: false}
		}
		return store.GraphActivityOptions{IgnoreMetaTags: true, IgnoredTagPrefixes: prefixes}
	}
}

func (c *reqCtx) getGraphActivity() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	days := c.qInt("days", 7, 1, 365)
	opts := c.graphActivityOptions()
	return c.cachedRead(p, func() (*pyjson.Object, error) { return p.Store.GraphActivityWithOptions(c.ctx, days, opts) })
}
