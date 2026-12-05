// Package plugins validates user plugin manifests and permission declarations
// for ARK Studio's Plugin Platform v2 (P0: T-0288, decision D-0116).
//
// Permissions are declared in the plugin manifest and granted once at
// install/enable time (no runtime confirmation popups for v2 capabilities).
package plugins

import (
	"encoding/json"
	"regexp"
	"strings"
)

const (
	APIVersion     = 1
	MaxNameLen     = 60
	MaxTitleLen    = 40
	MaxDescLen     = 300
	UserViewPrefix = "u-"
)

var (
	// ManifestIDRe matches web/js/view-plugins.js PLUGIN_ID_RE and server/handler.go pluginIDRe.
	ManifestIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,28}[a-z0-9]$`)
	versionRe    = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}(?:[-+][0-9A-Za-z.-]{1,32})?$`)
	langRe       = regexp.MustCompile(`^[a-z]{2}(?:-[A-Za-z]{2,4})?$`)
	entryRe      = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,120}$`)
	entryExtRe   = regexp.MustCompile(`(?i)\.(?:html?|js)$`)
)

// AllowedLocations are the workbench containers a plugin view may target.
var AllowedLocations = []string{"left", "right", "bottom"}

// AllowedIcons are the icon names a plugin manifest may request.
var AllowedIcons = []string{
	"puzzle", "file", "folder", "search", "graph", "info", "list", "layers",
	"sparkles", "terminal", "message", "check", "clock", "link", "pen", "filter", "eye",
}

// DefaultPluginIcon is used when the manifest omits or requests an unknown icon.
const DefaultPluginIcon = "puzzle"

// AllowedPermissions lists every permission a user plugin may declare.
// Mirrors web/js/view-plugins.js PLUGIN_PERMISSIONS (v1 + P0 v2 comments/review).
var AllowedPermissions = []string{
	"selection:read",
	"graph:read",
	"events",
	"project:read",
	"storage",
	"node:open",
	"notify",
	"clipboard:write",
	"comment:write",
	"node:write",
	"link:open",
	"ai:chat",
	"comments:read",
	"comments:write",
	"comments:resolve",
	"review:read",
	"review:decide",
}

// AllowedHideSections lists the native inspector sections a plugin may hide
// when replacing or complementing them (e.g. ["body"] or ["comments"]).
var AllowedHideSections = []string{
	"body",
	"comments",
	"review",
	"metadata",
	"media",
	"links",
	"activity",
}

// BuiltinViewIDs are reserved by ARK's first-party workbench views.
var BuiltinViewIDs = []string{
	"filters", "explorer", "search", "changes", "topics",
	"details", "localgraph", "sessions", "sessionprops", "assistant", "terminal",
}

// ValidationError matches the JS validateManifest error shape ({key, field}).
type ValidationError struct {
	Key   string `json:"key"`
	Field string `json:"field"`
}

func (e ValidationError) Error() string {
	if e.Field == "" {
		return e.Key
	}
	return e.Key + ": " + e.Field
}

// Manifest is the cleaned, validated user plugin manifest.
type Manifest struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Icon         string            `json:"icon"`
	Location     string            `json:"location"`
	Titles       map[string]string `json:"titles"`
	Entry        string            `json:"entry"`
	Permissions  []string          `json:"permissions"`
	Description  string            `json:"description"`
	APIVersion   int               `json:"apiVersion"`
	HideSections []string          `json:"hide_sections,omitempty"`
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// IsAllowedPermission reports whether perm is in AllowedPermissions.
func IsAllowedPermission(perm string) bool {
	return contains(AllowedPermissions, perm)
}

// IsAllowedHideSection reports whether section is in AllowedHideSections.
func IsAllowedHideSection(section string) bool {
	return contains(AllowedHideSections, section)
}

// ConfirmMode returns the post-install confirmation policy for a permission.
// Per D-0116, all v2 comments:* and review:* permissions are install-time grants ("none").
func ConfirmMode(perm string) string {
	switch perm {
	case "comment:write", "link:open":
		return "each"
	case "node:write":
		return "session"
	default:
		return "none"
	}
}

// HasPermission reports whether manifest m declares permission perm.
func HasPermission(m *Manifest, perm string) bool {
	if m == nil {
		return false
	}
	return contains(m.Permissions, perm)
}

// HidesSection reports whether manifest m requests hiding inspector section.
func HidesSection(m *Manifest, section string) bool {
	if m == nil {
		return false
	}
	return contains(m.HideSections, section)
}

func strField(raw map[string]any, key string) string {
	v, ok := raw[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func runeTruncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// ParseManifest decodes JSON bytes and validates the plugin manifest.
func ParseManifest(data []byte, reserved ...string) (*Manifest, []ValidationError) {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, []ValidationError{{Key: "plugins.err.manifest_json", Field: ""}}
	}
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return nil, []ValidationError{{Key: "plugins.err.manifest", Field: ""}}
	}
	return ValidateManifest(obj, reserved)
}

// ValidateManifest validates a decoded JSON object as a plugin manifest and
// returns a clean copy (dropping unknown fields) or validation errors.
func ValidateManifest(raw map[string]any, reserved []string) (*Manifest, []ValidationError) {
	if raw == nil {
		return nil, []ValidationError{{Key: "plugins.err.manifest", Field: ""}}
	}
	var errs []ValidationError
	fail := func(key, field string) {
		errs = append(errs, ValidationError{Key: key, Field: field})
	}

	id := strField(raw, "id")
	switch {
	case !ManifestIDRe.MatchString(id):
		fail("plugins.err.id", "id")
	case contains(BuiltinViewIDs, id) || strings.HasPrefix(id, UserViewPrefix):
		fail("plugins.err.id_reserved", "id")
	case contains(reserved, id):
		fail("plugins.err.id_taken", "id")
	}

	name := strField(raw, "name")
	if name == "" || len([]rune(name)) > MaxNameLen {
		fail("plugins.err.name", "name")
	}

	version := strField(raw, "version")
	if !versionRe.MatchString(version) {
		fail("plugins.err.version", "version")
	}

	location := strField(raw, "location")
	if location == "" {
		location = "right"
	}
	if !contains(AllowedLocations, location) {
		fail("plugins.err.location", "location")
	}

	icon := strField(raw, "icon")
	if !contains(AllowedIcons, icon) {
		icon = DefaultPluginIcon
	}

	titles := map[string]string{}
	switch tv := raw["titles"].(type) {
	case string:
		t := strings.TrimSpace(tv)
		if t != "" && len([]rune(t)) <= MaxTitleLen {
			titles["en"] = t
		}
	case map[string]any:
		for lang, v := range tv {
			if !langRe.MatchString(lang) {
				continue
			}
			s, ok := v.(string)
			if !ok {
				continue
			}
			t := strings.TrimSpace(s)
			if t != "" && len([]rune(t)) <= MaxTitleLen {
				titles[lang] = t
			}
		}
	}
	if len(titles) == 0 {
		fail("plugins.err.titles", "titles")
	}

	entry := strField(raw, "entry")
	if entry == "" {
		entry = "index.html"
	}
	if !entryRe.MatchString(entry) || strings.Contains(entry, "..") || strings.HasPrefix(entry, "/") || !entryExtRe.MatchString(entry) {
		fail("plugins.err.entry", "entry")
	}

	permissions := []string{}
	if rawPerms, exists := raw["permissions"]; exists && rawPerms != nil {
		list, ok := rawPerms.([]any)
		if !ok {
			fail("plugins.err.permission", "permissions")
		} else {
			for _, item := range list {
				s, _ := item.(string)
				perm := strings.TrimSpace(s)
				if !IsAllowedPermission(perm) {
					fail("plugins.err.permission", perm)
					continue
				}
				if !contains(permissions, perm) {
					permissions = append(permissions, perm)
				}
			}
		}
	}

	// Optional inspector section hiding: top-level `hide_sections` or `inspector.hide_sections`.
	hideSections := []string{}
	rawHide, hasHide := raw["hide_sections"]
	if !hasHide || rawHide == nil {
		if insp, ok := raw["inspector"].(map[string]any); ok {
			if nested, ok := insp["hide_sections"]; ok && nested != nil {
				rawHide, hasHide = nested, true
			}
		}
	}
	if hasHide && rawHide != nil {
		list, ok := rawHide.([]any)
		if !ok {
			fail("plugins.err.hide_sections", "hide_sections")
		} else {
			for _, item := range list {
				s, _ := item.(string)
				sec := strings.TrimSpace(s)
				if !IsAllowedHideSection(sec) {
					fail("plugins.err.hide_sections", sec)
					continue
				}
				if !contains(hideSections, sec) {
					hideSections = append(hideSections, sec)
				}
			}
		}
	}

	apiVersion := APIVersion
	if v, exists := raw["apiVersion"]; exists && v != nil {
		switch n := v.(type) {
		case float64:
			if n != float64(int(n)) {
				apiVersion = -1
			} else {
				apiVersion = int(n)
			}
		case int:
			apiVersion = n
		default:
			apiVersion = -1
		}
	}
	if apiVersion != APIVersion {
		fail("plugins.err.api_version", "apiVersion")
	}

	if len(errs) > 0 {
		return nil, errs
	}

	m := &Manifest{
		ID:          id,
		Name:        name,
		Version:     version,
		Icon:        icon,
		Location:    location,
		Titles:      titles,
		Entry:       entry,
		Permissions: permissions,
		Description: runeTruncate(strField(raw, "description"), MaxDescLen),
		APIVersion:  APIVersion,
	}
	if len(hideSections) > 0 {
		m.HideSections = hideSections
	}
	return m, nil
}
