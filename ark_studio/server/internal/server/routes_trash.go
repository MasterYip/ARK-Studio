// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import "arkstudio/go/internal/org"

// Recycle bin (Go only; store/trash.go).
//
//   GET    /api/trash         the deleted units (read access)
//   DELETE /api/trash         empty the bin: delete every unit in it for good
//   DELETE /api/trash/{ref}   delete one unit in the bin for good
//
// Deleting a node (DELETE /api/units/{id}, POST /api/units/{id}/archive) puts
// it in the bin; POST /api/units/{id}/restore takes it out again.  Permanent
// deletes (DELETE /api/trash and DELETE /api/trash/{ref}) require write access
// with both edit_graph and edit_files capabilities (matching Web trash-model.js).

const trashPath = "/api/trash"

var reTrashUnit = pyRe(`^/api/trash/([^/]+)$`, false)

// trashRoutesGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var trashRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + trashPath, "DELETE,GET,HEAD"},
	{`goonly:regex:^/api/trash/([^/]+)$`, "DELETE"},
}

// trashGet is GET /api/trash.
func (c *reqCtx) trashGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	out, err := p.Store.Trash(c.ctx)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// requireTrashPermanentDelete enforces both edit_graph and edit_files for
// permanent deletion from the recycle bin (F-09).
func (c *reqCtx) requireTrashPermanentDelete() error {
	if err := c.requireCap(org.CapEditGraph); err != nil {
		return err
	}
	return c.requireCap(org.CapEditFiles)
}

// trashEmpty is DELETE /api/trash.
func (c *reqCtx) trashEmpty() error {
	p, err := c.require("write")
	if err != nil {
		return err
	}
	if err := c.requireTrashPermanentDelete(); err != nil {
		return err
	}
	out, err := p.Store.EmptyTrash(c.ctx, c.writer)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// trashPurge is DELETE /api/trash/{ref}.
func (c *reqCtx) trashPurge(m []string) error {
	p, err := c.require("write")
	if err != nil {
		return err
	}
	if err := c.requireTrashPermanentDelete(); err != nil {
		return err
	}
	out, err := p.Store.PurgeUnit(c.ctx, m[1], c.writer)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}
