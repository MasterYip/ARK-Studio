// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

// attachments.go handles multimodal image & file attachments sent to the ARK
// project Assistant (/api/chat and /api/chat/stream, T-0406):
//   - Images (PNG/JPEG/WebP/GIF) are passed as OpenAI-compatible `image_url`
//     content parts, with automatic plain-text fallback when the configured
//     upstream model/endpoint does not support vision.
//   - Text/code/config/log/Markdown/JSON files (and PDFs when `pdftotext` is
//     installed) are extracted and injected as bounded fenced blocks.
//   - Only lightweight metadata (plus optional safe `/api/media/...` raw_url)
//     is persisted to SQLite chat_messages.meta so history never bloats.

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	MaxAttachments          = 6
	MaxImageAttachmentBytes = 8 << 20  // 8 MiB per image
	MaxFileAttachmentBytes  = 2 << 20  // 2 MiB per document/file
	MaxTotalAttachmentBytes = 14 << 20 // 14 MiB decoded total per message
	MaxAttachmentTextRunes  = 24000    // per-file text injection cap
)

var supportedImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/jpg":  true,
	"image/webp": true,
	"image/gif":  true,
}

// Attachment is one validated user-supplied image or file for an Assistant turn.
type Attachment struct {
	Name       string
	MIME       string
	Kind       string // "image" | "file"
	Size       int64
	DataBase64 string
	Text       string
	RawURL     string
}

func sanitizeAttachmentName(raw string, fallback string) string {
	s := strings.TrimSpace(raw)
	s = filepath.Base(strings.ReplaceAll(s, "\\", "/"))
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r == 127 || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		return fallback
	}
	return pytext.Prefix(out, 120)
}

func safeRawURL(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "/api/media/") && !strings.ContainsAny(s, "\r\n\t\"'<>") {
		return pytext.Prefix(s, 300)
	}
	return ""
}

func normalizeMIME(raw, name string) string {
	m := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	if m == "image/jpg" {
		m = "image/jpeg"
	}
	if m != "" {
		return m
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".pdf":
		return "application/pdf"
	case ".md", ".markdown":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".yaml", ".yml":
		return "text/yaml"
	case ".csv":
		return "text/csv"
	default:
		return "application/octet-stream"
	}
}

func decodeBase64Loose(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, ","); idx >= 0 && strings.HasPrefix(strings.ToLower(s[:idx]), "data:") {
		s = s[idx+1:]
	}
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return nil, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func truncateAttachmentRunes(s string, maxRunes int) (string, bool) {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s, false
	}
	return string(runes[:maxRunes]), true
}

func extractPDFText(data []byte) string {
	path, err := exec.LookPath("pdftotext")
	if err != nil || len(data) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}

func looksLikeUTF8Text(data []byte) bool {
	if len(data) == 0 {
		return true
	}
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return false
	}
	return utf8.Valid(data)
}

// ParseAttachments validates and decodes the optional `attachments` JSON array
// sent with POST /api/chat or POST /api/chat/stream.
func ParseAttachments(raw any) ([]Attachment, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, valueErr("attachments must be a list")
	}
	if len(list) == 0 {
		return nil, nil
	}
	if len(list) > MaxAttachments {
		return nil, valueErr(fmt.Sprintf("at most %d attachments are allowed per message", MaxAttachments))
	}

	var out []Attachment
	var totalBytes int64
	for i, item := range list {
		o, ok := item.(*pyjson.Object)
		if !ok || o == nil {
			return nil, valueErr("each attachment must be an object")
		}
		name := sanitizeAttachmentName(pyjson.Str(orEmpty(o.Value("name"))), fmt.Sprintf("attachment-%d", i+1))
		mime := normalizeMIME(pyjson.Str(orEmpty(o.Value("mime"))), name)
		kind := "file"
		if supportedImageMIMEs[mime] {
			kind = "image"
		}
		b64Raw := strings.TrimSpace(pyjson.Str(orEmpty(o.Value("data_base64"))))
		textRaw := pyjson.Str(orEmpty(o.Value("text")))
		rawURL := safeRawURL(pyjson.Str(orEmpty(o.Value("raw_url"))))

		var decoded []byte
		var size int64
		if b64Raw != "" {
			b, err := decodeBase64Loose(b64Raw)
			if err != nil {
				return nil, valueErr("attachment " + name + " has invalid base64 data")
			}
			decoded = b
			size = int64(len(b))
			b64Raw = base64.StdEncoding.EncodeToString(b)
		} else if textRaw != "" {
			size = int64(len(textRaw))
		} else if sz, ok := o.Value("size").(int64); ok && sz > 0 {
			size = sz
		}

		maxPer := int64(MaxFileAttachmentBytes)
		if kind == "image" {
			maxPer = MaxImageAttachmentBytes
		}
		if size > maxPer {
			return nil, valueErr(fmt.Sprintf("attachment %s exceeds maximum size (%d MiB)", name, maxPer/(1<<20)))
		}
		totalBytes += size
		if totalBytes > MaxTotalAttachmentBytes {
			return nil, valueErr(fmt.Sprintf("total attachments exceed maximum size (%d MiB)", MaxTotalAttachmentBytes/(1<<20)))
		}

		extracted := strings.ReplaceAll(textRaw, "\x00", "")
		if kind == "file" && extracted == "" && len(decoded) > 0 {
			if mime == "application/pdf" || strings.EqualFold(filepath.Ext(name), ".pdf") {
				extracted = extractPDFText(decoded)
			} else if looksLikeUTF8Text(decoded) {
				extracted = string(decoded)
			}
		}
		if extracted != "" {
			trimmed, truncated := truncateAttachmentRunes(extracted, MaxAttachmentTextRunes)
			if truncated {
				trimmed += "\n... [truncated]"
			}
			extracted = trimmed
		}

		out = append(out, Attachment{
			Name:       name,
			MIME:       mime,
			Kind:       kind,
			Size:       size,
			DataBase64: b64Raw,
			Text:       extracted,
			RawURL:     rawURL,
		})
	}
	return out, nil
}

// AttachmentMeta returns compact sanitized metadata for persisting in SQLite chat_messages.meta.
func AttachmentMeta(atts []Attachment) []any {
	if len(atts) == 0 {
		return nil
	}
	out := make([]any, 0, len(atts))
	for _, a := range atts {
		o := pyjson.NewObject(
			"name", a.Name,
			"mime", a.MIME,
			"kind", a.Kind,
			"size", a.Size,
		)
		if a.RawURL != "" {
			o.Set("raw_url", a.RawURL)
		}
		out = append(out, o)
	}
	return out
}

// DefaultAttachmentPrompt returns a fallback user message text when the user sends
// attachments without typing additional prose.
func DefaultAttachmentPrompt(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	names := make([]string, 0, len(atts))
	for _, a := range atts {
		names = append(names, a.Name)
	}
	return "请查看附件：" + strings.Join(names, ", ")
}

// HasImageAttachment reports whether any attachment carries inline image bytes.
func HasImageAttachment(atts []Attachment) bool {
	for _, a := range atts {
		if a.Kind == "image" && a.DataBase64 != "" {
			return true
		}
	}
	return false
}

// BuildUserMessageContent formats the user's text + attachments for the LLM request.
// When allowVision is true and image attachments exist, returns an OpenAI-compatible
// multimodal content array (`text` + `image_url`); otherwise returns a plain string.
func BuildUserMessageContent(text string, atts []Attachment, allowVision bool) any {
	if len(atts) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(text))

	var images []Attachment
	for _, a := range atts {
		if a.Kind == "image" && a.DataBase64 != "" {
			images = append(images, a)
			if !allowVision {
				b.WriteString(fmt.Sprintf("\n\n[Attached image: %s (%s, %d bytes) — NOTE: the currently configured AI model/endpoint does not support multimodal image_url input; let the user know they can switch to a vision-capable model in Settings → Assistant API to analyze images directly.]",
					a.Name, a.MIME, a.Size))
			}
			continue
		}
		if a.Text != "" {
			b.WriteString(fmt.Sprintf("\n\n[Attached file: %s (%s, %d bytes)]\n```\n%s\n```",
				a.Name, a.MIME, a.Size, a.Text))
		} else {
			b.WriteString(fmt.Sprintf("\n\n[Attached binary file: %s (%s, %d bytes) — text could not be extracted automatically.]",
				a.Name, a.MIME, a.Size))
		}
	}

	fullText := strings.TrimSpace(b.String())
	if allowVision && len(images) > 0 {
		parts := make([]any, 0, 1+len(images))
		parts = append(parts, pyjson.NewObject("type", "text", "text", fullText))
		for _, img := range images {
			dataURL := "data:" + img.MIME + ";base64," + img.DataBase64
			parts = append(parts, pyjson.NewObject(
				"type", "image_url",
				"image_url", pyjson.NewObject("url", dataURL),
			))
		}
		return parts
	}
	return fullText
}

// IsVisionUnsupportedErr detects upstream HTTP 400/422 errors indicating that
// the configured OpenAI-compatible model rejects `image_url` multimodal arrays.
func IsVisionUnsupportedErr(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, needle := range []string{
		"image_url",
		"unknown variant",
		"multimodal",
		"vision",
		"does not support image",
		"cannot read image",
		"expected a string",
		"content must be a string",
		"invalid content type",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}
