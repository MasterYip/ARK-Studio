// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// ClaimCheckOptions injects host/runtime lookups for Delivery Claim Verification
// without pulling server, setup, sessions, or gpu packages into internal/store.
type ClaimCheckOptions struct {
	// ResolveTaskPath turns a `task:...` logical path into a local filesystem path
	// when available on the current host. Returning ("", false) marks the path as
	// unverified (info) instead of a hard error.
	ResolveTaskPath func(logical string) (localPath string, ok bool)
	// StatLocal checks whether a local filesystem path exists (defaults to os.Stat).
	StatLocal func(path string) bool
	// SessionStatus returns (status, found) for an ARK session id (e.g. s_...).
	SessionStatus func(id string) (status string, found bool)
	// GPUJobStatus returns (status, found) for a GPU queue job id.
	GPUJobStatus func(id string) (status string, found bool)
}

type claimItem struct {
	Kind     string
	Severity string // "ok" | "info" | "warning" | "error"
	Target   string
	Label    string
	Message  string
	Unit     string
	Resolved string
}

var (
	claimWikiRefRe     = regexp.MustCompile(`\[\[([A-Z]{1,4}-\d{1,9})(?:#([^\]|#]+))?(?:\|([^\]]*))?\]\]`)
	claimMediaRe       = regexp.MustCompile(`(?:^|[^\w/:])media:(\d+)(?:@[0-9:.]+(?:-[0-9:.]+)?)?`)
	claimMdLinkRe      = regexp.MustCompile(`\[([^\]\n]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	claimInlineCodeRe  = regexp.MustCompile("`[^`\n]+`")
	claimSessionIDRe   = regexp.MustCompile(`\bs_[0-9a-zA-Z]{8,}\b`)
	claimGPUJobIDRe    = regexp.MustCompile(`\b(?:job|gpu)_[0-9a-zA-Z_-]{4,}\b`)
	claimRunningHintRe = regexp.MustCompile(`(?i)(?:\b(?:still\s+running|is\s+running|currently\s+running|running\s+in\s+(?:the\s+)?background|in\s+progress)\b|正在运行|运行中|后台运行|后台已启动|正在训练|训练中)`)
)

// stripClaimCode removes fenced code blocks and inline code spans so examples
// inside code do not generate false-positive claim warnings.
func stripClaimCode(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var kept []string
	fence := ""
	for _, line := range lines {
		if m := anchorFenceRe.FindStringSubmatch(line); m != nil {
			marker := m[1][:3]
			if fence == "" {
				fence = marker
				continue
			}
			if marker == fence {
				fence = ""
				continue
			}
		}
		if fence != "" {
			continue
		}
		kept = append(kept, claimInlineCodeRe.ReplaceAllString(line, " "))
	}
	return strings.Join(kept, "\n")
}

// VerifyUnitClaims performs deterministic zero-LLM verification on a unit's
// body and review note: [[UID]] / #anchor links, media:<id> attachments,
// explicit Markdown file/task links, and claimed-running session/GPU jobs.
func (s *Store) VerifyUnitClaims(ctx context.Context, ref string, reviewNote string, opts ClaimCheckOptions) (*pyjson.Object, error) {
	u, err := s.GetUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	uid := pyjson.Str(u.Value("uid"))
	body := pyjson.Str(u.Value("body"))
	if reviewNote == "" {
		if info, err := s.ReviewInfo(ctx, uid); err == nil && info != nil {
			reviewNote = pyjson.Str(info.Value("note"))
		}
	}
	items := s.collectUnitClaims(ctx, uid, body, reviewNote, opts)
	return buildClaimReport(items), nil
}

// VerifyTextsClaims runs the same claim verification over multiple (uid, body)
// pairs plus a shared review note (used for RG-* review groups).
func (s *Store) VerifyTextsClaims(ctx context.Context, members []struct{ UID, Body string }, groupNote string, opts ClaimCheckOptions) *pyjson.Object {
	var all []claimItem
	seen := map[string]bool{}
	appendUnique := func(list []claimItem) {
		for _, it := range list {
			key := it.Kind + "|" + it.Severity + "|" + it.Target + "|" + it.Unit
			if seen[key] {
				continue
			}
			seen[key] = true
			all = append(all, it)
		}
	}
	for _, m := range members {
		appendUnique(s.collectUnitClaims(ctx, m.UID, m.Body, "", opts))
	}
	if strings.TrimSpace(groupNote) != "" {
		defaultUID := ""
		if len(members) > 0 {
			defaultUID = members[0].UID
		}
		appendUnique(s.collectUnitClaims(ctx, defaultUID, "", groupNote, opts))
	}
	return buildClaimReport(all)
}

func (s *Store) collectUnitClaims(ctx context.Context, uid, body, reviewNote string, opts ClaimCheckOptions) []claimItem {
	statFn := opts.StatLocal
	if statFn == nil {
		statFn = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}

	var items []claimItem
	seen := map[string]bool{}
	add := func(it claimItem) {
		key := it.Kind + "|" + it.Target + "|" + it.Severity
		if seen[key] {
			return
		}
		seen[key] = true
		if it.Unit == "" {
			it.Unit = uid
		}
		items = append(items, it)
	}

	// 0. Structured ```ark-metrics and ```ark-preflight JSON blocks (extracted before code stripping)
	verifyArkMetrics(uid, body, opts, statFn, add)
	verifyArkPreflight(uid, body, add)
	if strings.TrimSpace(reviewNote) != "" {
		verifyArkMetrics(uid, reviewNote, opts, statFn, add)
		verifyArkPreflight(uid, reviewNote, add)
	}

	combined := stripClaimCode(body) + "\n" + stripClaimCode(reviewNote)

	// 1. [[UID]] and [[UID#anchor]] references
	for _, m := range claimWikiRefRe.FindAllStringSubmatch(combined, -1) {
		targetUID := strings.TrimSpace(m[1])
		slug := strings.TrimSpace(m[2])
		label := strings.TrimSpace(m[3])
		raw := targetUID
		if slug != "" {
			raw += "#" + slug
		}
		target, err := s.GetUnit(ctx, targetUID)
		if err != nil || target == nil {
			add(claimItem{
				Kind: "unit_ref", Severity: "error", Target: raw, Label: label,
				Message: "Referenced unit " + targetUID + " does not exist in this project.",
			})
			continue
		}
		if slug != "" {
			anchors := scanBodyAnchors(strings.Split(strings.ReplaceAll(pyjson.Str(target.Value("body")), "\r\n", "\n"), "\n"))
			if _, _, ok := resolveHeading(slug, label, anchors); !ok {
				add(claimItem{
					Kind: "anchor_ref", Severity: "error", Target: raw, Label: label,
					Message: "Anchor #" + slug + " was not found in " + targetUID + ".",
				})
				continue
			}
		}
		add(claimItem{
			Kind: "unit_ref", Severity: "ok", Target: raw, Label: label,
			Message: "Verified reference to " + targetUID + ".",
		})
	}

	// 2. Review note Markdown anchors ([label](UID#slug) / #slug)
	if strings.TrimSpace(reviewNote) != "" {
		for _, a := range ParseAnchors(reviewNote) {
			switch a.Kind {
			case "unit", "heading":
				targetUID := a.Unit
				if targetUID == "" {
					targetUID = uid
				}
				if targetUID == "" {
					continue
				}
				target, err := s.GetUnit(ctx, targetUID)
				if err != nil || target == nil {
					add(claimItem{
						Kind: "anchor_ref", Severity: "error", Target: a.Raw, Label: a.Label,
						Message: "Review anchor target unit " + targetUID + " does not exist.",
					})
					continue
				}
				if a.Slug != "" {
					anchors := scanBodyAnchors(strings.Split(strings.ReplaceAll(pyjson.Str(target.Value("body")), "\r\n", "\n"), "\n"))
					if _, _, ok := resolveHeading(a.Slug, a.Label, anchors); !ok {
						add(claimItem{
							Kind: "anchor_ref", Severity: "error", Target: a.Raw, Label: a.Label,
							Message: "Review anchor " + a.Raw + " could not be resolved in " + targetUID + ".",
						})
						continue
					}
				}
				add(claimItem{
					Kind: "anchor_ref", Severity: "ok", Target: a.Raw, Label: a.Label,
					Message: "Verified review anchor " + a.Raw + ".",
				})
			}
		}
	}

	// 3. media:<id> references
	for _, m := range claimMediaRe.FindAllStringSubmatch(combined, -1) {
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			continue
		}
		target := "media:" + m[1]
		_, ok, err := s.MediaRow(ctx, id)
		if err != nil || !ok {
			add(claimItem{
				Kind: "media_ref", Severity: "error", Target: target,
				Message: "Referenced media attachment " + target + " does not exist.",
			})
			continue
		}
		add(claimItem{
			Kind: "media_ref", Severity: "ok", Target: target,
			Message: "Verified media attachment " + target + ".",
		})
	}

	// 4. Explicit Markdown file/task links [label](path)
	for _, m := range claimMdLinkRe.FindAllStringSubmatch(combined, -1) {
		label := strings.TrimSpace(m[1])
		rawTarget := strings.TrimSpace(m[2])
		if rawTarget == "" || strings.HasPrefix(rawTarget, "#") || strings.HasPrefix(rawTarget, "http://") ||
			strings.HasPrefix(rawTarget, "https://") || strings.HasPrefix(rawTarget, "mailto:") ||
			strings.HasPrefix(rawTarget, "media:") || anchorUnitRe.MatchString(rawTarget) {
			continue
		}
		switch {
		case strings.HasPrefix(rawTarget, "file://"):
			u, err := url.Parse(rawTarget)
			if err != nil {
				continue
			}
			localPath := stripLineFragment(u.Path)
			if localPath == "" {
				continue
			}
			if statFn(localPath) {
				add(claimItem{
					Kind: "file_path", Severity: "ok", Target: rawTarget, Label: label, Resolved: localPath,
					Message: "File exists on host.",
				})
			} else {
				add(claimItem{
					Kind: "file_path", Severity: "warning", Target: rawTarget, Label: label, Resolved: localPath,
					Message: "Local file path does not exist on this host (may live on another device or was not written).",
				})
			}
		case strings.HasPrefix(rawTarget, "task:"):
			if opts.ResolveTaskPath == nil {
				add(claimItem{
					Kind: "task_path", Severity: "info", Target: rawTarget, Label: label,
					Message: "Logical task path not resolved on this host.",
				})
				continue
			}
			localPath, ok := opts.ResolveTaskPath(stripLineFragment(rawTarget))
			if !ok || localPath == "" {
				add(claimItem{
					Kind: "task_path", Severity: "info", Target: rawTarget, Label: label,
					Message: "Task space root is not mounted on this host; path unverified.",
				})
				continue
			}
			if statFn(localPath) {
				add(claimItem{
					Kind: "task_path", Severity: "ok", Target: rawTarget, Label: label, Resolved: localPath,
					Message: "Task file exists on host.",
				})
			} else {
				add(claimItem{
					Kind: "task_path", Severity: "error", Target: rawTarget, Label: label, Resolved: localPath,
					Message: "Task file does not exist at resolved path: " + localPath,
				})
			}
		case strings.HasPrefix(rawTarget, "/"):
			localPath := filepath.Clean(stripLineFragment(rawTarget))
			if statFn(localPath) {
				add(claimItem{
					Kind: "file_path", Severity: "ok", Target: rawTarget, Label: label, Resolved: localPath,
					Message: "File exists on host.",
				})
			} else {
				add(claimItem{
					Kind: "file_path", Severity: "warning", Target: rawTarget, Label: label, Resolved: localPath,
					Message: "Absolute path not found on this host.",
				})
			}
		}
	}

	// 5. Runtime status claims (lines claiming something is currently running)
	for _, line := range strings.Split(combined, "\n") {
		if !claimRunningHintRe.MatchString(line) {
			continue
		}
		if opts.SessionStatus != nil {
			for _, sid := range claimSessionIDRe.FindAllString(line, -1) {
				st, found := opts.SessionStatus(sid)
				if !found {
					add(claimItem{
						Kind: "session_runtime", Severity: "warning", Target: sid,
						Message: "Text claims session " + sid + " is running, but no such session was found.",
					})
				} else if !isActiveRuntimeStatus(st) {
					add(claimItem{
						Kind: "session_runtime", Severity: "warning", Target: sid,
						Message: "Text claims session " + sid + " is running, but its live status is \"" + st + "\".",
					})
				} else {
					add(claimItem{
						Kind: "session_runtime", Severity: "ok", Target: sid,
						Message: "Verified session " + sid + " is currently " + st + ".",
					})
				}
			}
		}
		if opts.GPUJobStatus != nil {
			for _, jid := range claimGPUJobIDRe.FindAllString(line, -1) {
				st, found := opts.GPUJobStatus(jid)
				if !found {
					add(claimItem{
						Kind: "gpu_runtime", Severity: "warning", Target: jid,
						Message: "Text claims GPU job " + jid + " is running, but no such job was found.",
					})
				} else if !isActiveRuntimeStatus(st) {
					add(claimItem{
						Kind: "gpu_runtime", Severity: "warning", Target: jid,
						Message: "Text claims GPU job " + jid + " is running, but its live status is \"" + st + "\".",
					})
				} else {
					add(claimItem{
						Kind: "gpu_runtime", Severity: "ok", Target: jid,
						Message: "Verified GPU job " + jid + " is currently " + st + ".",
					})
				}
			}
		}
	}

	return items
}

func stripLineFragment(p string) string {
	if i := strings.IndexByte(p, '#'); i >= 0 {
		return p[:i]
	}
	return p
}

func isActiveRuntimeStatus(st string) bool {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "running", "active", "starting", "queued", "pending", "working":
		return true
	}
	return false
}

func buildClaimReport(items []claimItem) *pyjson.Object {
	var passed, errs, warns, infos int
	arr := make([]any, 0, len(items))
	for _, it := range items {
		switch it.Severity {
		case "ok":
			passed++
		case "error":
			errs++
		case "warning":
			warns++
		default:
			infos++
		}
		obj := pyjson.NewObject(
			"kind", it.Kind,
			"severity", it.Severity,
			"target", it.Target,
			"message", it.Message,
		)
		if it.Label != "" {
			obj.Set("label", it.Label)
		}
		if it.Unit != "" {
			obj.Set("unit", it.Unit)
		}
		if it.Resolved != "" {
			obj.Set("resolved", it.Resolved)
		}
		arr = append(arr, obj)
	}
	summary := pyjson.NewObject(
		"total", len(items),
		"passed", passed,
		"errors", errs,
		"warnings", warns,
		"info", infos,
	)
	return pyjson.NewObject(
		"ok", errs == 0 && warns == 0,
		"checked_at", time.Now().UTC().Format(time.RFC3339),
		"summary", summary,
		"items", arr,
	)
}
