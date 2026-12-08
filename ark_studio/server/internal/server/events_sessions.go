// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/blake2b"
	"arkstudio/go/internal/project"
)

// eventsSessionsEvery is how often the stream compares the session list, the
// external agents and the Inbox (in-memory or one indexed read each), so a
// change reaches the open views within about a second.
const eventsSessionsEvery = time.Second

// sessionsToken is Handler._sessions_token: blake2b-64 of the sorted
// "id:status" list of the sessions this account sees in p (Go: with the
// title, closed and shared flags, so a rename or close refreshes the lists).
func (c *reqCtx) sessionsToken(p *project.Project) string {
	if c.app.Sessions == nil {
		return ""
	}
	user, admin, err := c.sessionViewer() // routes_providers.go
	if err != nil {
		return "" // except ApiError: return ""
	}
	items := c.app.Sessions.Visible(p.ID(), user, admin)
	sort.SliceStable(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = it.ID + ":" + it.Status
		if it.Title != "" || it.Closed || it.Shared {
			parts[i] += ":" + it.Title + ":" + strconv.FormatBool(it.Closed) + ":" + strconv.FormatBool(it.Shared)
		}
	}
	return hex.EncodeToString(blake2b.Sum([]byte(strings.Join(parts, "|")), 8))
}
