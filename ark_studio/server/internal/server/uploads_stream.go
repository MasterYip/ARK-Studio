// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Streaming uploads for large final-delivery files (T-0482): videos, decks and
// large images belong in ARK as acceptance evidence, but not in the task-space
// git repo.  The JSON upload paths stay for small files; these endpoints stream
// to a temp file with a hard cap, and over a soft limit they require an explicit
// confirmation (413 UPLOAD_CONFIRM_REQUIRED without it).

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/project"
)

const (
	mediaUploadStreamPath  = "/api/media/upload/stream"
	agentMediaUploadStream = "/api/agent/v1/media/upload/stream"
)

// Go-only routes (not in the frozen Python contract).
var streamUploadGoOnly = []PortedRoute{
	{"goonly:exact:" + mediaUploadStreamPath, "POST"},
	{"goonly:exact:" + agentMediaUploadStream, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, streamUploadGoOnly...) }

// defaultUploadLimits: the soft limit asks the person; the hard cap refuses.
// Override with ARK_UPLOAD_SOFT_MB and ARK_UPLOAD_HARD_MB.
const (
	defaultUploadSoftMB = 24
	defaultUploadHardMB = 2048
)

func uploadLimits() (soft, hard int64) {
	soft = int64(defaultUploadSoftMB) << 20
	hard = int64(defaultUploadHardMB) << 20
	if v := strings.TrimSpace(os.Getenv("ARK_UPLOAD_SOFT_MB")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			soft = n << 20
		}
	}
	if v := strings.TrimSpace(os.Getenv("ARK_UPLOAD_HARD_MB")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			hard = n << 20
		}
	}
	if hard <= soft {
		hard = soft * 4
	}
	return soft, hard
}

func confirmLarge(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func uploadTooBig(size, soft, hard int64) *ApiError {
	if size > hard {
		return apiErr(413, fmt.Sprintf("file is %.1f MB, above the %d MB hard limit; upload a smaller file or raise ARK_UPLOAD_HARD_MB", float64(size)/(1<<20), hard>>20), "UPLOAD_TOO_LARGE")
	}
	return apiErr(413, fmt.Sprintf("file is %.1f MB, above the %d MB soft limit; confirm to upload it to ARK (it is not stored in git), hard limit %d MB", float64(size)/(1<<20), soft>>20, hard>>20), "UPLOAD_CONFIRM_REQUIRED")
}

// uploadMediaStream is the browser multipart endpoint.
func (c *reqCtx) uploadMediaStream() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	soft, hard := uploadLimits()
	c.r.Body = http.MaxBytesReader(c.w, c.r.Body, hard+(1<<20))
	if err := c.r.ParseMultipartForm(32 << 20); err != nil {
		return apiErr(413, fmt.Sprintf("upload is above the %d MB hard limit or is not valid multipart data", hard>>20), "UPLOAD_TOO_LARGE")
	}
	if c.r.MultipartForm != nil {
		defer c.r.MultipartForm.RemoveAll()
	}
	file, header, err := c.r.FormFile("file")
	if err != nil {
		return apiErr(400, "upload needs a file field", "")
	}
	defer file.Close()
	filename := pytext.Prefix(pathName(header.Filename), 180)
	if filename == "" {
		filename = "asset"
	}
	confirm := confirmLarge(c.r.FormValue("confirm")) || confirmLarge(c.header("X-ARK-Confirm-Large"))
	unit := c.r.FormValue("unit")
	caption := pytext.Strip(c.r.FormValue("caption"))
	actor := c.writeActor()
	return c.saveStreamed(p, unit, filename, caption, file, header.Size, soft, hard, confirm, actor)
}

// agentUploadMediaStream is the agent octet-stream endpoint: the body is the
// file; filename/unit/caption are headers.
func (c *reqCtx) agentUploadMediaStream() error {
	if err := c.requireAgent(); err != nil {
		return err
	}
	p, err := c.require("read")
	if err != nil {
		return err
	}
	soft, hard := uploadLimits()
	filename := pytext.Prefix(pathName(c.header("X-ARK-Filename")), 180)
	if filename == "" {
		filename = "asset"
	}
	unit := c.header("X-ARK-Unit")
	caption := pytext.Strip(c.header("X-ARK-Caption"))
	confirm := confirmLarge(c.header("X-ARK-Confirm-Large"))
	declared, _ := contentLength(c.header("Content-Length"))
	c.r.Body = http.MaxBytesReader(c.w, c.r.Body, hard+1)
	return c.saveStreamed(p, unit, filename, caption, c.r.Body, declared, soft, hard, confirm, c.writeActor())
}

// saveStreamed copies the body to a temp file, checks the limits, then moves it
// under assets/files and records the media row.
func (c *reqCtx) saveStreamed(p *project.Project, unit, filename, caption string, src io.Reader, declared, soft, hard int64, confirm bool, actor string) error {
	if declared > hard {
		return uploadTooBig(declared, soft, hard)
	}
	if declared > soft && !confirm {
		return uploadTooBig(declared, soft, hard)
	}
	if err := c.guardLargeUpload(declared); err != nil {
		return err
	}
	folder := filepath.Join(p.Path, "assets", "files")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(folder, ".upload-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	n, err := io.Copy(tmp, io.LimitReader(src, hard+1))
	closeErr := tmp.Close()
	if err != nil {
		return apiErr(400, "upload could not be read", "")
	}
	if closeErr != nil {
		return closeErr
	}
	if n > hard {
		return apiErr(413, fmt.Sprintf("file is above the %d MB hard limit", hard>>20), "UPLOAD_TOO_LARGE")
	}
	if n > soft && !confirm {
		return uploadTooBig(n, soft, hard)
	}
	if err := c.guardLargeUpload(n); err != nil {
		return err
	}
	if n == 0 {
		return apiErr(400, "upload is empty", "")
	}
	original := pytext.Prefix(pathName(filename), 180)
	if original == "" {
		original = "asset"
	}
	safe := safeAssetRe.ReplaceAllString(original, "_")
	if safe == "" || strings.HasPrefix(safe, ".") {
		safe = "asset"
	}
	name := uuid4Hex() + "-" + safe
	if err := os.Rename(tmpName, filepath.Join(folder, name)); err != nil {
		return err
	}
	if caption == "" {
		caption = original
	}
	suffix := pytext.Prefix(pytext.Lower(suffixOf(original)), 24)
	out, err := p.Store.AddMedia(c.ctx, unit, "assets/files/"+name, mediaKindForSuffix(suffix), caption, actor)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

func mediaKindForSuffix(suffix string) string {
	switch suffix {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".avif":
		return "image"
	case ".mp4", ".webm", ".mov", ".mkv", ".m4v":
		return "video"
	case ".mp3", ".wav", ".ogg", ".m4a":
		return "audio"
	default:
		return "document"
	}
}
