// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only (D-0062): images of the project that belong to no unit, and the
// attachments of the agent update feed.
//
//   POST /api/media/project/upload           {filename, data (base64), caption?}
//   POST /api/agent/v1/media/project/upload  the same for agents
//   GET  /api/media/project/{id}/raw
//   GET  /api/agent/v1/media/project/{id}/raw
//
// Uploads need write access to the project (the POST guard), downloads read
// access, as unit attachments do; the limits are those of
// /api/media/upload (12 MB; jpg, jpeg, png, gif, svg, webp).

import (
	"context"
	"regexp"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const (
	projectMediaUploadPath      = "/api/media/project/upload"
	agentProjectMediaUploadPath = "/api/agent/v1/media/project/upload"
)

var (
	reProjectMediaRaw      = regexp.MustCompile(`\A/api/media/project/(\d+)/raw\z`)
	reAgentProjectMediaRaw = regexp.MustCompile(`\A/api/agent/v1/media/project/(\d+)/raw\z`)
)

// projectMediaGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var projectMediaGoOnly = []PortedRoute{
	{"goonly:exact:" + projectMediaUploadPath, "POST"},
	{"goonly:exact:" + agentProjectMediaUploadPath, "POST"},
	{`goonly:regex:^/api/media/project/(\d+)/raw$`, "GET,HEAD"},
	{`goonly:regex:^/api/agent/v1/media/project/(\d+)/raw$`, "GET,HEAD"},
}

// projectMediaUpload stores an image of the project (no unit).
func (c *reqCtx) projectMediaUpload(body *pyjson.Object, actor string) error {
	raw, filename, suffix, err := embeddedImage(body)
	if err != nil {
		return err
	}
	if err := c.guardLargeUpload(int64(len(raw))); err != nil {
		return err
	}
	p, err := c.require("write")
	if err != nil {
		return err
	}
	rel, err := saveEmbedded(p.Path, raw, suffix)
	if err != nil {
		return err
	}
	caption := pytext.Strip(pyjson.Str(orDefault(body.Value("caption"), "")))
	if caption == "" {
		caption = pytext.Prefix(pathName(filename), 300)
	}
	out, err := p.Store.AddProjectMedia(c.ctx, rel, "image", caption, int64(len(raw)), actor)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// projectMediaRaw serves an image of the project.
func (c *reqCtx) projectMediaRaw(idText string) error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	path, ctype, err := c.resolveProjectMedia(p, idText)
	if err != nil {
		return err
	}
	d := c.query.First("download", "")
	return c.sendFile(path, ctype, d == "1" || d == "true")
}

func (c *reqCtx) resolveProjectMedia(p *project.Project, idText string) (string, string, error) {
	id, err := pytext.Int(idText)
	if err != nil {
		return "", "", apiErr(404, "Media not found", "")
	}
	row, ok, err := p.Store.ProjectMediaRow(c.ctx, id)
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "", apiErr(404, "Media not found", "")
	}
	return c.resolveMediaURL(p, row.Str("url"))
}

// withAttachments adds "attachments" to update items whose comment, message
// or review note refers to images of this project (D-0062).
func withAttachments(ctx context.Context, st *store.Store, items []*pyjson.Object) error {
	for _, it := range items {
		var texts []string
		for _, key := range []string{"comment", "message"} {
			if o, ok := it.Value(key).(*pyjson.Object); ok {
				texts = append(texts, pyjson.Str(orDefault(o.Value("body"), "")))
			}
		}
		if o, ok := it.Value("review").(*pyjson.Object); ok {
			texts = append(texts, pyjson.Str(orDefault(o.Value("note"), "")))
		}
		if len(texts) == 0 {
			continue
		}
		list, err := st.Attachments(ctx, texts...)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			it.Set("attachments", list)
		}
	}
	return nil
}
