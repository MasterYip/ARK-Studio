// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package publicshare implements strictly whitelisted, secret-and-path-scrubbed
// public read-only project/roadmap shares and optional Quest claim views (T-0765).
package publicshare

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/secretredact"
)

// PublicProject is the strictly whitelisted public metadata for a shared project.
type PublicProject struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	QuestMode   bool   `json:"quest_mode"`
}

// PublicLane is a whitelisted roadmap lane (no internal actor/session info).
type PublicLane struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Question string `json:"question,omitempty"`
	Now      string `json:"now,omitempty"`
	Next     string `json:"next,omitempty"`
}

// PublicPointUnit is a minimal whitelisted unit reference attached to a roadmap point.
type PublicPointUnit struct {
	UID   string `json:"uid"`
	Title string `json:"title"`
}

// PublicPoint is a whitelisted roadmap milestone node (owner/actor stripped).
type PublicPoint struct {
	ID     string            `json:"id"`
	Lane   string            `json:"lane"`
	Branch string            `json:"branch,omitempty"`
	Date   string            `json:"date"`
	Kind   string            `json:"kind"`
	Label  string            `json:"label"`
	Note   string            `json:"note,omitempty"`
	From   []string          `json:"from,omitempty"`
	Linked []string          `json:"linked,omitempty"`
	Units  []PublicPointUnit `json:"units,omitempty"`
}

// PublicRoadmap is the whitelisted public roadmap projection.
type PublicRoadmap struct {
	Revision  int64         `json:"revision"`
	UpdatedAt string        `json:"updated_at,omitempty"`
	Goal      string        `json:"goal,omitempty"`
	Lanes     []PublicLane  `json:"lanes"`
	Points    []PublicPoint `json:"points"`
}

// PublicUnit is a whitelisted public unit card (explicitly tagged public:true or tag:quest).
type PublicUnit struct {
	UID        string   `json:"uid"`
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Importance string   `json:"importance,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	UpdatedAt  string   `json:"updated_at,omitempty"`
}

// PublicQuest is a whitelisted claimable quest card (only emitted when QuestEnabled is true).
type PublicQuest struct {
	UID        string   `json:"uid"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Importance string   `json:"importance,omitempty"`
	Recurring  bool     `json:"recurring"`
	Summary    string   `json:"summary,omitempty"`
	Checklist  []string `json:"checklist,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	ClaimHint  string   `json:"claim_hint"`
	UpdatedAt  string   `json:"updated_at,omitempty"`
}

// PublicUnitMedia is a whitelisted, anonymously proxied attachment for a shared unit (T-0958).
type PublicUnitMedia struct {
	ID        int64  `json:"id"`
	URL       string `json:"url"`
	Filename  string `json:"filename,omitempty"`
	Mime      string `json:"mime,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Caption   string `json:"caption,omitempty"`
	IsImage   bool   `json:"is_image,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

// PublicUnitComment is a whitelisted comment entry (only emitted when include_comments is true).
type PublicUnitComment struct {
	Author    string `json:"author"`
	CreatedAt string `json:"created_at,omitempty"`
	Body      string `json:"body"`
}

// PublicUnitDetail is the strictly whitelisted single-unit read-only projection (T-0958 / D-0798).
// Internal sessions, credentials, review internals, source_ref, meta, links, and unrelated units are never included.
type PublicUnitDetail struct {
	UID        string              `json:"uid"`
	Type       string              `json:"type"`
	Title      string              `json:"title"`
	Status     string              `json:"status"`
	Importance string              `json:"importance,omitempty"`
	Tags       []string            `json:"tags,omitempty"`
	Body       string              `json:"body"`
	CreatedAt  string              `json:"created_at,omitempty"`
	UpdatedAt  string              `json:"updated_at,omitempty"`
	Media      []PublicUnitMedia   `json:"media,omitempty"`
	Comments   []PublicUnitComment `json:"comments,omitempty"`
}

// PublicSharePayload is the top-level JSON served by GET /api/public/share/{token} for project shares.
type PublicSharePayload struct {
	Scope        string         `json:"scope,omitempty"`
	ShareLabel   string         `json:"share_label,omitempty"`
	ReadOnly     bool           `json:"read_only"`
	ExpiresAt    string         `json:"expires_at,omitempty"`
	QuestEnabled bool           `json:"quest_enabled"`
	Project      PublicProject  `json:"project"`
	Roadmap      *PublicRoadmap `json:"roadmap,omitempty"`
	Units        []PublicUnit   `json:"units"`
	Quests       []PublicQuest  `json:"quests,omitempty"`
}

// PublicUnitSharePayload is the top-level JSON served by GET /api/public/share/{token} for unit shares (T-0958).
type PublicUnitSharePayload struct {
	Scope              string           `json:"scope"`
	ShareLabel         string           `json:"share_label,omitempty"`
	ReadOnly           bool             `json:"read_only"`
	ProjectName        string           `json:"project_name"`
	ExpiresAt          string           `json:"expires_at,omitempty"`
	IncludeAttachments bool             `json:"include_attachments"`
	IncludeComments    bool             `json:"include_comments"`
	ScrubSensitive     bool             `json:"scrub_sensitive"`
	Unit               PublicUnitDetail `json:"unit"`
}

var (
	reFileURI      = regexp.MustCompile(`(?i)file:///[^\s\)\]"'<>|]+`)
	reUnixPath     = regexp.MustCompile(`(?:^|[\s(\["'` + "`" + `=:,;|])((?:/(?:home|Users|data|root|var|etc|opt|srv|mnt|tmp|private|Volumes|proc|sys)|~)/[^\s\)\]"'` + "`" + `<>|]+)`)
	reWinPath      = regexp.MustCompile(`(?i)\b[A-Z]:\\+[^\s\)\]"'` + "`" + `<>|]+`)
	reWinSlash     = regexp.MustCompile(`(?i)\b[A-Z]:/(?:Users|Program Files|Windows|ark|work|temp|scratch|data)[^\s\)\]"'` + "`" + `<>|]*`)
	reUNCPath      = regexp.MustCompile(`\\\\[A-Za-z0-9._-]+\\[^\s\)\]"'` + "`" + `<>|]+`)
	reEmail        = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	reSSHTarget    = regexp.MustCompile(`\b[a-z_][a-z0-9._-]{1,31}@[a-z0-9][a-z0-9._-]{1,63}\b`)
	rePrivIPv4     = regexp.MustCompile(`\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|127\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}|169\.254\.\d{1,3}\.\d{1,3}|100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3})\b`)
	reLocalHost    = regexp.MustCompile(`(?i)\b[a-z0-9][a-z0-9-]*\.(?:local|internal|lan|home\.arpa)\b`)
	reChecklist    = regexp.MustCompile(`^\s*[-*]\s+\[[ xX]\]\s+(.+)$`)
	reBodyMediaRaw = regexp.MustCompile(`(?:\.)?/api/media/(\d+)/raw(?:\?[^\s\)\]"'<>]*)?`)
	reBodyMediaRef = regexp.MustCompile(`\]\(media:(\d+)\)`)
)

// ScrubReport summarizes automated redactions applied to exported or public text.
type ScrubReport struct {
	SecretsRedacted int `json:"secrets_redacted"`
	PathsScrubbed   int `json:"paths_scrubbed"`
}

// ScrubText applies secretredact.Text plus strict filesystem path, email,
// private IP, and internal hostname scrubbing.
func ScrubText(text string, extraSecrets, extraForbidden []string) (string, ScrubReport) {
	var rep ScrubReport
	if text == "" {
		return "", rep
	}
	clean, nSec := secretredact.Text(text, extraSecrets)
	rep.SecretsRedacted += nSec

	// Strip caller-supplied forbidden hostnames / workspace paths / local usernames.
	for _, lit := range extraForbidden {
		lit = strings.TrimSpace(lit)
		if len([]rune(lit)) < 4 {
			continue
		}
		if strings.Contains(clean, lit) {
			rep.PathsScrubbed += strings.Count(clean, lit)
			clean = strings.ReplaceAll(clean, lit, "[redacted]")
		}
	}

	replaceAll := func(re *regexp.Regexp, repl string) {
		matches := re.FindAllString(clean, -1)
		if len(matches) > 0 {
			rep.PathsScrubbed += len(matches)
			clean = re.ReplaceAllString(clean, repl)
		}
	}
	replaceAll(reFileURI, "[redacted-link]")
	// Preserve leading delimiter on Unix path matches.
	clean = reUnixPath.ReplaceAllStringFunc(clean, func(m string) string {
		rep.PathsScrubbed++
		idx := strings.IndexAny(m, "/~")
		if idx <= 0 {
			return "[path]"
		}
		return m[:idx] + "[path]"
	})
	replaceAll(reWinPath, "[path]")
	replaceAll(reWinSlash, "[path]")
	replaceAll(reUNCPath, "[path]")
	replaceAll(reEmail, "[redacted-email]")
	replaceAll(reSSHTarget, "[redacted-host]")
	replaceAll(rePrivIPv4, "[redacted-ip]")
	replaceAll(reLocalHost, "[redacted-host]")
	return clean, rep
}

// ScanLeaks verifies a serialized public share or template payload contains
// zero residual secrets, absolute paths, emails, private IPs, or forbidden tokens.
func ScanLeaks(raw string, extraForbidden []string) []string {
	var hits []string
	if _, n := secretredact.Text(raw, nil); n > 0 {
		hits = append(hits, "secretredact_pattern_hit")
	}
	if reFileURI.MatchString(raw) {
		hits = append(hits, "file_uri")
	}
	if reUnixPath.MatchString(raw) {
		hits = append(hits, "unix_abs_path")
	}
	if reWinPath.MatchString(raw) || reWinSlash.MatchString(raw) || reUNCPath.MatchString(raw) {
		hits = append(hits, "windows_abs_path")
	}
	if reEmail.MatchString(raw) {
		hits = append(hits, "email_address")
	}
	if reSSHTarget.MatchString(raw) {
		hits = append(hits, "ssh_target")
	}
	if rePrivIPv4.MatchString(raw) {
		hits = append(hits, "private_ipv4")
	}
	if reLocalHost.MatchString(raw) {
		hits = append(hits, "internal_hostname")
	}
	for _, lit := range extraForbidden {
		lit = strings.TrimSpace(lit)
		if len([]rune(lit)) >= 4 && strings.Contains(raw, lit) {
			hits = append(hits, "forbidden_literal")
		}
	}
	return hits
}

// IsPublicTag reports whether a tag opts a unit into public read-only sharing.
func IsPublicTag(tag string) bool {
	low := strings.ToLower(strings.TrimSpace(tag))
	return low == "public:true" || low == "tag:public" || low == "tag:quest" || low == "quest:open"
}

// IsQuestTag reports whether a tag marks a unit as a claimable Quest.
func IsQuestTag(tag string) bool {
	low := strings.ToLower(strings.TrimSpace(tag))
	return low == "tag:quest" || low == "quest:open"
}

// IsRecurringTag reports whether a tag marks a Quest as recurring.
func IsRecurringTag(tag string) bool {
	low := strings.ToLower(strings.TrimSpace(tag))
	return low == "tag:recurring" || low == "quest:recurring"
}

// FilterPublicTags keeps ONLY safe, explicitly public-facing tags.
func FilterPublicTags(tags []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		low := strings.ToLower(t)
		if t == "" || seen[low] {
			continue
		}
		if IsPublicTag(low) || IsRecurringTag(low) ||
			strings.HasPrefix(low, "area:") || strings.HasPrefix(low, "quest:") ||
			strings.HasPrefix(low, "difficulty:") {
			seen[low] = true
			out = append(out, t)
		}
	}
	return out
}

// ExtractChecklist extracts sanitized markdown checklist items (`- [ ] ...`) from body.
func ExtractChecklist(body string, extraSecrets, extraForbidden []string) []string {
	var out []string
	for _, line := range strings.Split(body, "\n") {
		if m := reChecklist.FindStringSubmatch(line); len(m) == 2 {
			clean, _ := ScrubText(strings.TrimSpace(m[1]), extraSecrets, extraForbidden)
			if clean != "" {
				out = append(out, clean)
				if len(out) >= 12 {
					break
				}
			}
		}
	}
	return out
}

// SanitizedSummary produces a concise, scrubbed excerpt of a unit body.
func SanitizedSummary(body string, maxRunes int, extraSecrets, extraForbidden []string) string {
	if maxRunes <= 0 {
		maxRunes = 280
	}
	var lines []string
	for _, raw := range strings.Split(body, "\n") {
		s := strings.TrimSpace(raw)
		if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "![") {
			continue
		}
		lines = append(lines, s)
		if len(lines) >= 4 {
			break
		}
	}
	clean, _ := ScrubText(strings.Join(lines, " "), extraSecrets, extraForbidden)
	r := []rune(clean)
	if len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return clean
}

// SafePublicHTTPS returns urlStr only if it is a public https:// URL with no embedded creds.
func SafePublicHTTPS(urlStr string) string {
	u, err := url.Parse(strings.TrimSpace(urlStr))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return ""
	}
	return u.String()
}

var unitShareBlockedTagPrefixes = []string{
	"type:", "status:", "importance:",
	"owner:", "assignee:", "secret:", "token:", "credential:", "password:",
	"session:", "agent:", "branch:", "origin:", "marker:", "bookmark:",
}

// FilterUnitShareTags removes internal/sensitive tag namespaces from a shared unit
// and scrubs remaining tag values when scrub is true.
func FilterUnitShareTags(tags []string, scrub bool, extraSecrets, extraForbidden []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		blocked := false
		for _, pre := range unitShareBlockedTagPrefixes {
			if strings.HasPrefix(low, pre) {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		if scrub {
			t, _ = ScrubText(t, extraSecrets, extraForbidden)
			t = strings.TrimSpace(t)
			if t == "" || t == "[redacted]" {
				continue
			}
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out
}

// RewriteUnitBodyMediaURLs rewrites inline /api/media/{id}/raw and ](media:{id})
// references inside a shared unit's markdown body so allowed attachments belonging
// to the shared unit resolve via the anonymous share proxy, while cross-unit or
// disabled media links are neutralized and never hit authenticated /api/media paths.
func RewriteUnitBodyMediaURLs(body, token string, allowedMediaIDs map[int64]bool, includeAttachments bool) string {
	if body == "" {
		return ""
	}
	proxyTarget := func(idStr string) string {
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || !includeAttachments || !allowedMediaIDs[id] || token == "" {
			return "#attachment-unavailable"
		}
		return "/api/public/share/" + token + "/media/" + idStr
	}
	out := reBodyMediaRaw.ReplaceAllStringFunc(body, func(match string) string {
		sub := reBodyMediaRaw.FindStringSubmatch(match)
		if len(sub) < 2 {
			return "#attachment-unavailable"
		}
		return proxyTarget(sub[1])
	})
	out = reBodyMediaRef.ReplaceAllStringFunc(out, func(match string) string {
		sub := reBodyMediaRef.FindStringSubmatch(match)
		if len(sub) < 2 {
			return "](#attachment-unavailable)"
		}
		return "](" + proxyTarget(sub[1]) + ")"
	})
	return out
}
