// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// The "inbox" frame of GET /api/events (Go only): with ?inbox=1 the stream
// announces every change to the signed-in person's Inbox (a pushed or
// added item, a proposal, filing, rejecting, removing, read or unread), so
// the top-bar badge and an open Inbox follow without a reload.  The frame
// carries only a token; the client reads GET /api/inbox(/count) again.

import (
	"encoding/hex"

	"arkstudio/go/internal/blake2b"
)

// inboxStreamUser is the Inbox owner of an event stream: the person the
// Inbox routes would answer (inboxGuard), "" when the stream has no Inbox
// (agent or task tokens, signed out, no account database).
func (c *reqCtx) inboxStreamUser() string {
	if c.app.Org == nil || c.query.First("inbox", "") != "1" {
		return ""
	}
	_, userID, err := c.inboxGuard()
	if err != nil {
		return ""
	}
	return userID
}

// inboxToken hashes the person's Inbox signature ("" on a read error, which
// counts as unchanged).
func (c *reqCtx) inboxToken(userID string) string {
	sig, err := c.app.Org.InboxSignature(c.ctx, userID)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(blake2b.Sum([]byte(sig), 8))
}
