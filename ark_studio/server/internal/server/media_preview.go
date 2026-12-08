// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// GET /api/media/{id}/preview-token (Go only): the interactive preview of an
// HTML attachment.  Like /api/workspace/preview-token it issues an expiring
// token for GET /api/workspace/preview/<token>/<name> (routes_preview.go), so
// the Editor loads the whole file into its sandboxed frame by URL instead of
// a truncated srcdoc.  An attachment that is an ordinary project file gets a
// token for its folder (relative css/js/images next to it load); an uploaded
// attachment (assets/files, assets/media) or one under a --media-root gets a
// token for that one file, so the page never reads other uploads.

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	wsapi "arkstudio/go/internal/api/workspace"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/workspace"
)

var reMediaPreviewToken = regexp.MustCompile(`\A/api/media/(\d+)/preview-token\z`)

// mediaPreviewGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var mediaPreviewGoOnly = []PortedRoute{{`goonly:regex:^/api/media/(\d+)/preview-token$`, "GET,HEAD"}}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, mediaPreviewGoOnly...) }

// uploadFolders hold files of many units side by side: a preview there may
// read only its own file.
var uploadFolders = []string{"assets/files/", "assets/media/"}

func (c *reqCtx) mediaPreviewToken(idText string) error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	path, _, err := c.resolveMedia(p, idText)
	if err != nil {
		return err
	}
	var (
		prev *workspace.Preview
		name string
	)
	if rel, ok := folderScopedMedia(project.Resolve(p.Path), path); ok {
		prev, name, err = workspace.IssuePreview(p.Path, p.ID(), c.actor(), rel)
	}
	if prev == nil {
		prev, name, err = workspace.IssueFilePreview(p.ID(), c.actor(), path)
	}
	if err != nil {
		return err
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	c.ok(pyjson.NewObject("token", prev.Token, "expires_in", int64(workspace.PreviewTTL.Seconds()),
		"url", wsapi.PreviewPrefix+prev.Token+"/"+strings.Join(parts, "/")))
	return nil
}

// folderScopedMedia: the project-relative path of an attachment that is an
// ordinary project file (not in a shared upload folder).
func folderScopedMedia(projectPath, file string) (string, bool) {
	rel, err := filepath.Rel(projectPath, file)
	if err != nil || rel == "" || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	for _, folder := range uploadFolders {
		if strings.HasPrefix(strings.ToLower(rel), folder) {
			return "", false
		}
	}
	return rel, true
}
