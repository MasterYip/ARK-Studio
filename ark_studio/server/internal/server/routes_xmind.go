// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// XMind (.xmind) projection and controlled patch endpoints (T-1177 / T-1184 / D-0998):
//   GET  /api/media/{id}/xmind                 (project read auth, Web previewer)
//   GET  /api/agent/v1/media/{id}/xmind        (agent token + project read auth)
//   POST /api/media/{id}/xmind/patch           (project write auth, conditional patch)
//   POST /api/agent/v1/media/{id}/xmind/patch  (agent write token + project write auth)
//
// All routes reuse resolveMedia() so project isolation, --media-root, and
// regular-file checks match /api/media/{id}/raw. Mutations require expected_sha256,
// preserve unknown keys and untouched ZIP entries, and write backups atomically.

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/xmind"
)

var (
	reMediaXmind           = regexp.MustCompile(`\A/api/media/(\d+)/xmind\z`)
	reAgentMediaXmind      = regexp.MustCompile(`\A/api/agent/v1/media/(\d+)/xmind\z`)
	reMediaXmindPatch      = regexp.MustCompile(`\A/api/media/(\d+)/xmind/patch\z`)
	reAgentMediaXmindPatch = regexp.MustCompile(`\A/api/agent/v1/media/(\d+)/xmind/patch\z`)
)

var xmindGoOnly = []PortedRoute{
	{`goonly:regex:^/api/media/(\d+)/xmind$`, "GET,HEAD"},
	{`goonly:regex:^/api/agent/v1/media/(\d+)/xmind$`, "GET,HEAD"},
	{`goonly:regex:^/api/media/(\d+)/xmind/patch$`, "POST"},
	{`goonly:regex:^/api/agent/v1/media/(\d+)/xmind/patch$`, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, xmindGoOnly...) }

func (c *reqCtx) mediaXmind(idText string) error {
	return c.serveMediaXmind(idText)
}

func (c *reqCtx) agentMediaXmind(idText string) error {
	if err := c.requireAgent(); err != nil {
		return err
	}
	return c.serveMediaXmind(idText)
}

func (c *reqCtx) mediaXmindPatch(idText string, body *pyjson.Object) error {
	return c.serveMediaXmindPatch(idText, body)
}

func (c *reqCtx) agentMediaXmindPatch(idText string, body *pyjson.Object) error {
	if err := c.requireAgent(); err != nil {
		return err
	}
	return c.serveMediaXmindPatch(idText, body)
}

func (c *reqCtx) serveMediaXmind(idText string) error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	id, err := pytext.Int(idText)
	if err != nil {
		return &pyerr.ValueError{Message: err.Error()}
	}
	path, _, err := c.resolveMedia(p, idText)
	if err != nil {
		return err
	}
	wb, err := xmind.ParseFile(path)
	if err != nil {
		var xe *xmind.Error
		if errors.As(err, &xe) {
			return apiErr(xe.Status, xe.Message, xe.Code)
		}
		return err
	}
	raw, err := json.Marshal(wb)
	if err != nil {
		return err
	}
	obj, ok := pyjson.LoadsObject(string(raw))
	if !ok {
		return apiErr(500, "Failed to encode XMind projection.", "XMIND_ENCODE_ERROR")
	}
	hdr := c.w.Header()
	hdr.Set("Cache-Control", "private, no-store")
	hdr.Set("X-Content-Type-Options", "nosniff")
	out := pyjson.NewObject(
		"media_id", id,
		"filename", filepath.Base(path),
		"raw_url", "/api/media/"+idText+"/raw",
		"revision", wb.Revision,
		"workbook", obj,
	)
	c.ok(out)
	return nil
}

func (c *reqCtx) serveMediaXmindPatch(idText string, body *pyjson.Object) error {
	p, err := c.require("write")
	if err != nil {
		return err
	}
	id, err := pytext.Int(idText)
	if err != nil {
		return &pyerr.ValueError{Message: err.Error()}
	}
	path, _, err := c.resolveMedia(p, idText)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(path), ".xmind") {
		return apiErr(415, "Only .xmind files can be patched through this endpoint.", "XMIND_INVALID_FORMAT")
	}
	var req xmind.PatchRequest
	if body == nil {
		return apiErr(400, "Request body must be a JSON object.", "XMIND_INVALID_OP")
	}
	if err := json.Unmarshal([]byte(pyjson.Dumps(body)), &req); err != nil {
		return apiErr(400, "Invalid XMind patch payload.", "XMIND_INVALID_OP")
	}
	res, err := xmind.PatchFile(path, req)
	if err != nil {
		var xe *xmind.Error
		if errors.As(err, &xe) {
			return apiErr(xe.Status, xe.Message, xe.Code)
		}
		return err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return err
	}
	obj, ok := pyjson.LoadsObject(string(raw))
	if !ok {
		return apiErr(500, "Failed to encode XMind patch result.", "XMIND_ENCODE_ERROR")
	}
	hdr := c.w.Header()
	hdr.Set("Cache-Control", "private, no-store")
	hdr.Set("X-Content-Type-Options", "nosniff")
	obj.Set("media_id", id)
	obj.Set("filename", filepath.Base(path))
	obj.Set("revision", res.RevisionAfter)
	c.ok(obj)
	return nil
}
