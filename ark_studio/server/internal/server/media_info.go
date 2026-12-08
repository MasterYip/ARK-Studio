// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// GET /api/media/{id} (Go only): an attachment and the unit it belongs to
// ({id, url, kind, caption, raw_url, unit, unit_title, ...}).  A link to an
// attachment (media:7, /api/media/7/raw) opens in the app at its unit, with
// the file in the Editor (web/js/ark-links.js).

import (
	"regexp"

	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/pyerr"
)

var reMediaInfo = regexp.MustCompile(`\A/api/media/(\d+)\z`)

// mediaInfoGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var mediaInfoGoOnly = []PortedRoute{{`goonly:regex:^/api/media/(\d+)$`, "GET,HEAD"}}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, mediaInfoGoOnly...) }

func (c *reqCtx) mediaInfo(idText string) error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	id, err := pytext.Int(idText)
	if err != nil {
		return &pyerr.ValueError{Message: err.Error()}
	}
	item, ok, err := p.Store.MediaInfo(c.ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return apiErr(404, "Media not found", "")
	}
	c.ok(item)
	return nil
}
