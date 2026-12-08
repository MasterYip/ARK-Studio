// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package plugins validates user plugin manifests and permission declarations
// for ARK Studio's Plugin Platform v2 (P0: T-0288, D-0116; P1: T-0289, D-0121).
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
	APIVersion         = 1
	ManifestVersionV1  = 1
	ManifestVersionV2  = 2
	MaxNameLen         = 60
	MaxTitleLen        = 40
	MaxDescLen         = 300
	MaxWhenLen         = 200
	MaxContribItems    = 100
	UserViewPrefix     = "u-"
)

var (
	// ManifestIDRe matches web/js/view-plugins.js PLUGIN_ID_RE and server/handler.go pluginIDRe.
	ManifestIDRe      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,28}[a-z0-9]$`)
	versionRe         = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}(?:[-+][0-9A-Za-z.-]{1,32})?$`)
	langRe            = regexp.MustCompile(`^[a-z]{2}(?:-[A-Za-z]{2,4})?$`)
	entryRe           = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,120}$`)
	entryExtRe        = regexp.MustCompile(`(?i)\.(?:html?|js)$`)
	contribIDRe       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,80}$`)
	configKeyRe       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,80}$`)
	activationEventRe = regexp.MustCompile(`^(?:\*|onStartupFinished|onCommand:[A-Za-z0-9._:/-]{1,80}|onView:[A-Za-z0-9._-]{1,80}|onUnitType:[a-z][a-z0-9_]{0,31})$`)
)

// AllowedLocations are the workbench containers a plugin view may target.
// "left", "right", "bottom" dock in workbench sidebars/panel; "main" / "top"
// mount in the top navigation bar and occupy the full center stage.
var AllowedLocations = []string{"left", "right", "bottom", "main", "top"}

// AllowedIcons are the icon names a plugin manifest may request.
var AllowedIcons = []string{
	"puzzle", "file", "folder", "search", "graph", "info", "list", "layers",
	"sparkles", "terminal", "message", "check", "clock", "link", "pen", "filter", "eye",
	"columns",
}

// DefaultPluginIcon is used when the manifest omits or requests an unknown icon.
const DefaultPluginIcon = "puzzle"

// AllowedPermissions lists every permission a user plugin may declare.
// Mirrors web/js/view-plugins.js PLUGIN_PERMISSIONS (v1 + P0 + P1).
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
	"commands:register",
	"ui:split",
	"ui:statusbar",
	"config:write",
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

// AllowedMenuLocations are the supported VS Code–style menu extension points.
var AllowedMenuLocations = []string{
	"node/context",
	"inspector/title",
	"editor/title",
	"statusBar/menu",
}

// AllowedSlotTargets are the supported UI slot targets.
var AllowedSlotTargets = []string{
	"inspector.header",
	"inspector.body",
	"inspector.comments",
	"inspector.media",
	"inspector.footer",
	"workbench.status",
	"workbench.panel",
	"main.top",
	"main.bottom",
	"home.top",
	"home.hero",
}

// AllowedSlotModes are the supported UI slot mount modes.
var AllowedSlotModes = []string{
	"before",
	"after",
	"replace",
}

// AllowedConfigTypes are the supported configuration property types.
var AllowedConfigTypes = []string{
	"string",
	"boolean",
	"number",
	"enum",
}

// AllowedStatusBarAlignments are the supported status bar alignments.
var AllowedStatusBarAlignments = []string{"left", "right"}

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

// CommandContribution defines a declarative plugin command (contributes.commands).
type CommandContribution struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Icon     string `json:"icon,omitempty"`
	Category string `json:"category,omitempty"`
}

// MenuContribution defines an item in a host menu (contributes.menus).
type MenuContribution struct {
	Command string `json:"command"`
	When    string `json:"when,omitempty"`
	Group   string `json:"group,omitempty"`
	Title   string `json:"title,omitempty"`
	Icon    string `json:"icon,omitempty"`
}

// KeybindingContribution defines a keyboard shortcut bound to a command.
type KeybindingContribution struct {
	Command string `json:"command"`
	Key     string `json:"key"`
	Mac     string `json:"mac,omitempty"`
	When    string `json:"when,omitempty"`
}

// ViewContainerContribution defines a custom view container.
type ViewContainerContribution struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Icon     string `json:"icon,omitempty"`
	Location string `json:"location,omitempty"`
}

// ViewContribution defines a plugin view attached to a container or slot.
type ViewContribution struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Container string `json:"container,omitempty"`
	Slot      string `json:"slot,omitempty"`
	Entry     string `json:"entry,omitempty"`
	When      string `json:"when,omitempty"`
}

// StatusBarContribution defines a status bar item.
type StatusBarContribution struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Tooltip   string `json:"tooltip,omitempty"`
	Command   string `json:"command,omitempty"`
	Alignment string `json:"alignment,omitempty"`
	Priority  int    `json:"priority,omitempty"`
	When      string `json:"when,omitempty"`
}

// ConfigProperty defines one configuration setting declared by a plugin.
type ConfigProperty struct {
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Label       string   `json:"label,omitempty"`
}

// ConfigContribution defines declarative plugin configuration schema.
type ConfigContribution struct {
	Title      string                    `json:"title,omitempty"`
	Properties map[string]ConfigProperty `json:"properties"`
}

// SlotContribution defines a declarative slot injection (before/after/replace).
type SlotContribution struct {
	Target    string `json:"target"`
	Mode      string `json:"mode"`
	Entry     string `json:"entry,omitempty"`
	Component string `json:"component,omitempty"`
	Height    int    `json:"height,omitempty"`
	When      string `json:"when,omitempty"`
}

// NavTabContribution defines a top navigation bar tab that mounts a full center-stage workspace.
type NavTabContribution struct {
	ID     string            `json:"id"`
	Title  string            `json:"title,omitempty"`
	Titles map[string]string `json:"titles,omitempty"`
	Icon   string            `json:"icon,omitempty"`
	Entry  string            `json:"entry,omitempty"`
	Order  int               `json:"order,omitempty"`
	When   string            `json:"when,omitempty"`
}

// Contributes groups all VS Code–style declarative extension points (Manifest v2).
type Contributes struct {
	Commands        []CommandContribution         `json:"commands,omitempty"`
	Menus           map[string][]MenuContribution `json:"menus,omitempty"`
	Keybindings     []KeybindingContribution      `json:"keybindings,omitempty"`
	ViewsContainers []ViewContainerContribution   `json:"viewsContainers,omitempty"`
	Views           []ViewContribution            `json:"views,omitempty"`
	StatusBar       []StatusBarContribution       `json:"statusBar,omitempty"`
	Configuration   *ConfigContribution           `json:"configuration,omitempty"`
	Slots           []SlotContribution            `json:"slots,omitempty"`
	NavTabs         []NavTabContribution          `json:"navTabs,omitempty"`
}

func (c *Contributes) isEmpty() bool {
	if c == nil {
		return true
	}
	return len(c.Commands) == 0 &&
		len(c.Menus) == 0 &&
		len(c.Keybindings) == 0 &&
		len(c.ViewsContainers) == 0 &&
		len(c.Views) == 0 &&
		len(c.StatusBar) == 0 &&
		c.Configuration == nil &&
		len(c.Slots) == 0 &&
		len(c.NavTabs) == 0
}

// Manifest is the cleaned, validated user plugin manifest (v1 and v2).
type Manifest struct {
	ManifestVersion  int               `json:"manifest_version,omitempty"`
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Version          string            `json:"version"`
	Icon             string            `json:"icon"`
	Location         string            `json:"location"`
	Titles           map[string]string `json:"titles"`
	Entry            string            `json:"entry"`
	Permissions      []string          `json:"permissions"`
	Description      string            `json:"description"`
	APIVersion       int               `json:"apiVersion"`
	HideSections     []string          `json:"hide_sections,omitempty"`
	ActivationEvents []string          `json:"activationEvents,omitempty"`
	Contributes      *Contributes      `json:"contributes,omitempty"`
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
// Per D-0116, all v2 comments:*, review:*, commands:*, ui:*, and config:* permissions
// are install-time grants ("none").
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

func intField(raw map[string]any, key string, fallback int) (int, bool) {
	v, exists := raw[key]
	if !exists || v == nil {
		return fallback, true
	}
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	default:
		return 0, false
	}
}

func runeTruncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func validEntryPath(entry string) bool {
	return entryRe.MatchString(entry) && !strings.Contains(entry, "..") && !strings.HasPrefix(entry, "/") && entryExtRe.MatchString(entry)
}

func cleanIconOptional(raw string) string {
	if raw == "" {
		return ""
	}
	if contains(AllowedIcons, raw) {
		return raw
	}
	return DefaultPluginIcon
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

// ValidateManifest validates a decoded JSON object as a plugin manifest (v1 or v2)
// and returns a clean copy (dropping unknown fields) or validation errors.
func ValidateManifest(raw map[string]any, reserved []string) (*Manifest, []ValidationError) {
	if raw == nil {
		return nil, []ValidationError{{Key: "plugins.err.manifest", Field: ""}}
	}
	var errs []ValidationError
	fail := func(key, field string) {
		errs = append(errs, ValidationError{Key: key, Field: field})
	}

	manifestVersion, mvOK := intField(raw, "manifest_version", ManifestVersionV1)
	if !mvOK || (manifestVersion != ManifestVersionV1 && manifestVersion != ManifestVersionV2) {
		fail("plugins.err.manifest_version", "manifest_version")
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
	if !validEntryPath(entry) {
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

	apiVersion, avOK := intField(raw, "apiVersion", APIVersion)
	if !avOK || apiVersion != APIVersion {
		fail("plugins.err.api_version", "apiVersion")
	}

	// Optional Manifest v2 activationEvents.
	activationEvents := []string{}
	if rawAct, exists := raw["activationEvents"]; exists && rawAct != nil {
		list, ok := rawAct.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.activation_events", "activationEvents")
		} else {
			for _, item := range list {
				s, ok := item.(string)
				ev := strings.TrimSpace(s)
				if !ok || !activationEventRe.MatchString(ev) {
					fail("plugins.err.activation_events", ev)
					continue
				}
				if !contains(activationEvents, ev) {
					activationEvents = append(activationEvents, ev)
				}
			}
		}
	}

	// Optional Manifest v2 contributes.
	var contributes *Contributes
	if rawContrib, exists := raw["contributes"]; exists && rawContrib != nil {
		obj, ok := rawContrib.(map[string]any)
		if !ok {
			fail("plugins.err.contributes", "contributes")
		} else {
			contributes = parseContributes(obj, fail)
		}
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
	if _, hasMV := raw["manifest_version"]; hasMV || len(activationEvents) > 0 || (contributes != nil && !contributes.isEmpty()) {
		if _, hasMV := raw["manifest_version"]; hasMV {
			m.ManifestVersion = manifestVersion
		} else {
			m.ManifestVersion = ManifestVersionV2
		}
	}
	if len(hideSections) > 0 {
		m.HideSections = hideSections
	}
	if len(activationEvents) > 0 {
		m.ActivationEvents = activationEvents
	}
	if contributes != nil && !contributes.isEmpty() {
		m.Contributes = contributes
	}
	return m, nil
}

func parseContributes(obj map[string]any, fail func(key, field string)) *Contributes {
	c := &Contributes{}

	// contributes.commands
	if rawCmds, ok := obj["commands"]; ok && rawCmds != nil {
		list, ok := rawCmds.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.commands")
		} else {
			seen := map[string]bool{}
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.commands")
					continue
				}
				cid := strField(m, "id")
				title := strField(m, "title")
				if !contribIDRe.MatchString(cid) || seen[cid] {
					fail("plugins.err.contributes", "contributes.commands.id")
					continue
				}
				if title == "" || len([]rune(title)) > 80 {
					fail("plugins.err.contributes", "contributes.commands.title")
					continue
				}
				seen[cid] = true
				c.Commands = append(c.Commands, CommandContribution{
					ID:       cid,
					Title:    title,
					Icon:     cleanIconOptional(strField(m, "icon")),
					Category: runeTruncate(strField(m, "category"), MaxTitleLen),
				})
			}
		}
	}

	// contributes.menus
	if rawMenus, ok := obj["menus"]; ok && rawMenus != nil {
		menuMap, ok := rawMenus.(map[string]any)
		if !ok {
			fail("plugins.err.contributes", "contributes.menus")
		} else {
			parsed := map[string][]MenuContribution{}
			for loc, rawList := range menuMap {
				if !contains(AllowedMenuLocations, loc) {
					fail("plugins.err.contributes", "contributes.menus."+loc)
					continue
				}
				list, ok := rawList.([]any)
				if !ok || len(list) > MaxContribItems {
					fail("plugins.err.contributes", "contributes.menus."+loc)
					continue
				}
				var items []MenuContribution
				for _, entry := range list {
					m, ok := entry.(map[string]any)
					if !ok {
						fail("plugins.err.contributes", "contributes.menus."+loc)
						continue
					}
					cmd := strField(m, "command")
					if !contribIDRe.MatchString(cmd) {
						fail("plugins.err.contributes", "contributes.menus.command")
						continue
					}
					when := strField(m, "when")
					if len([]rune(when)) > MaxWhenLen {
						fail("plugins.err.contributes", "contributes.menus.when")
						continue
					}
					items = append(items, MenuContribution{
						Command: cmd,
						When:    when,
						Group:   runeTruncate(strField(m, "group"), 40),
						Title:   runeTruncate(strField(m, "title"), 80),
						Icon:    cleanIconOptional(strField(m, "icon")),
					})
				}
				if len(items) > 0 {
					parsed[loc] = items
				}
			}
			if len(parsed) > 0 {
				c.Menus = parsed
			}
		}
	}

	// contributes.keybindings
	if rawKB, ok := obj["keybindings"]; ok && rawKB != nil {
		list, ok := rawKB.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.keybindings")
		} else {
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.keybindings")
					continue
				}
				cmd := strField(m, "command")
				key := strField(m, "key")
				mac := strField(m, "mac")
				when := strField(m, "when")
				if !contribIDRe.MatchString(cmd) || key == "" || len([]rune(key)) > 60 || len([]rune(mac)) > 60 || len([]rune(when)) > MaxWhenLen {
					fail("plugins.err.contributes", "contributes.keybindings")
					continue
				}
				c.Keybindings = append(c.Keybindings, KeybindingContribution{
					Command: cmd,
					Key:     key,
					Mac:     mac,
					When:    when,
				})
			}
		}
	}

	// contributes.viewsContainers
	if rawVC, ok := obj["viewsContainers"]; ok && rawVC != nil {
		list, ok := rawVC.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.viewsContainers")
		} else {
			seen := map[string]bool{}
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.viewsContainers")
					continue
				}
				vid := strField(m, "id")
				title := strField(m, "title")
				loc := strField(m, "location")
				if loc == "" {
					loc = "right"
				}
				if !contribIDRe.MatchString(vid) || seen[vid] || title == "" || len([]rune(title)) > 60 || !contains(AllowedLocations, loc) {
					fail("plugins.err.contributes", "contributes.viewsContainers")
					continue
				}
				seen[vid] = true
				c.ViewsContainers = append(c.ViewsContainers, ViewContainerContribution{
					ID:       vid,
					Title:    title,
					Icon:     cleanIconOptional(strField(m, "icon")),
					Location: loc,
				})
			}
		}
	}

	// contributes.views
	if rawViews, ok := obj["views"]; ok && rawViews != nil {
		list, ok := rawViews.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.views")
		} else {
			seen := map[string]bool{}
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.views")
					continue
				}
				vid := strField(m, "id")
				name := strField(m, "name")
				entry := strField(m, "entry")
				slot := strField(m, "slot")
				when := strField(m, "when")
				if !contribIDRe.MatchString(vid) || seen[vid] || name == "" || len([]rune(name)) > 60 || len([]rune(when)) > MaxWhenLen {
					fail("plugins.err.contributes", "contributes.views")
					continue
				}
				if entry != "" && !validEntryPath(entry) {
					fail("plugins.err.contributes", "contributes.views.entry")
					continue
				}
				if slot != "" && !contains(AllowedSlotTargets, slot) {
					fail("plugins.err.contributes", "contributes.views.slot")
					continue
				}
				seen[vid] = true
				c.Views = append(c.Views, ViewContribution{
					ID:        vid,
					Name:      name,
					Container: runeTruncate(strField(m, "container"), 60),
					Slot:      slot,
					Entry:     entry,
					When:      when,
				})
			}
		}
	}

	// contributes.statusBar
	if rawSB, ok := obj["statusBar"]; ok && rawSB != nil {
		list, ok := rawSB.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.statusBar")
		} else {
			seen := map[string]bool{}
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.statusBar")
					continue
				}
				sid := strField(m, "id")
				text := strField(m, "text")
				align := strField(m, "alignment")
				if align == "" {
					align = "right"
				}
				cmd := strField(m, "command")
				when := strField(m, "when")
				priority, priOK := intField(m, "priority", 0)
				if !contribIDRe.MatchString(sid) || seen[sid] || text == "" || len([]rune(text)) > 60 ||
					!contains(AllowedStatusBarAlignments, align) || !priOK || len([]rune(when)) > MaxWhenLen ||
					(cmd != "" && !contribIDRe.MatchString(cmd)) {
					fail("plugins.err.contributes", "contributes.statusBar")
					continue
				}
				seen[sid] = true
				c.StatusBar = append(c.StatusBar, StatusBarContribution{
					ID:        sid,
					Text:      text,
					Tooltip:   runeTruncate(strField(m, "tooltip"), 160),
					Command:   cmd,
					Alignment: align,
					Priority:  priority,
					When:      when,
				})
			}
		}
	}

	// contributes.configuration
	if rawCfg, ok := obj["configuration"]; ok && rawCfg != nil {
		cfgObj, ok := rawCfg.(map[string]any)
		if !ok {
			fail("plugins.err.contributes", "contributes.configuration")
		} else {
			rawProps, ok := cfgObj["properties"].(map[string]any)
			if !ok || len(rawProps) == 0 || len(rawProps) > MaxContribItems {
				fail("plugins.err.contributes", "contributes.configuration.properties")
			} else {
				props := map[string]ConfigProperty{}
				for k, pv := range rawProps {
					if !configKeyRe.MatchString(k) {
						fail("plugins.err.contributes", "contributes.configuration."+k)
						continue
					}
					pm, ok := pv.(map[string]any)
					if !ok {
						fail("plugins.err.contributes", "contributes.configuration."+k)
						continue
					}
					ptype := strField(pm, "type")
					if !contains(AllowedConfigTypes, ptype) {
						fail("plugins.err.contributes", "contributes.configuration."+k)
						continue
					}
					prop := ConfigProperty{
						Type:        ptype,
						Description: runeTruncate(strField(pm, "description"), 240),
						Label:       runeTruncate(strField(pm, "label"), 80),
					}
					if ptype == "enum" {
						rawEnum, ok := pm["enum"].([]any)
						if !ok || len(rawEnum) == 0 || len(rawEnum) > 50 {
							fail("plugins.err.contributes", "contributes.configuration."+k+".enum")
							continue
						}
						for _, ev := range rawEnum {
							s, ok := ev.(string)
							s = strings.TrimSpace(s)
							if !ok || s == "" {
								fail("plugins.err.contributes", "contributes.configuration."+k+".enum")
								break
							}
							prop.Enum = append(prop.Enum, s)
						}
					}
					if def, hasDef := pm["default"]; hasDef && def != nil {
						if !validConfigDefault(ptype, def, prop.Enum) {
							fail("plugins.err.contributes", "contributes.configuration."+k+".default")
							continue
						}
						prop.Default = def
					}
					props[k] = prop
				}
				if len(props) > 0 {
					c.Configuration = &ConfigContribution{
						Title:      runeTruncate(strField(cfgObj, "title"), 80),
						Properties: props,
					}
				}
			}
		}
	}

	// contributes.slots
	if rawSlots, ok := obj["slots"]; ok && rawSlots != nil {
		list, ok := rawSlots.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.slots")
		} else {
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.slots")
					continue
				}
				target := strField(m, "target")
				mode := strField(m, "mode")
				entry := strField(m, "entry")
				comp := strField(m, "component")
				when := strField(m, "when")
				if !contains(AllowedSlotTargets, target) || !contains(AllowedSlotModes, mode) || len([]rune(when)) > MaxWhenLen {
					fail("plugins.err.contributes", "contributes.slots")
					continue
				}
				if entry != "" && !validEntryPath(entry) {
					fail("plugins.err.contributes", "contributes.slots.entry")
					continue
				}
				height, hOK := intField(m, "height", 0)
				if !hOK || height < 0 || height > 800 {
					fail("plugins.err.contributes", "contributes.slots.height")
					continue
				}
				c.Slots = append(c.Slots, SlotContribution{
					Target:    target,
					Mode:      mode,
					Entry:     entry,
					Component: runeTruncate(comp, 80),
					Height:    height,
					When:      when,
				})
			}
		}
	}

	// contributes.navTabs
	if rawTabs, ok := obj["navTabs"]; ok && rawTabs != nil {
		list, ok := rawTabs.([]any)
		if !ok || len(list) > MaxContribItems {
			fail("plugins.err.contributes", "contributes.navTabs")
		} else {
			seen := map[string]bool{}
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					fail("plugins.err.contributes", "contributes.navTabs")
					continue
				}
				tid := strField(m, "id")
				title := strField(m, "title")
				entry := strField(m, "entry")
				when := strField(m, "when")
				order, ordOK := intField(m, "order", 0)
				titles := map[string]string{}
				if rawTitles, ok := m["titles"].(map[string]any); ok {
					for lang, v := range rawTitles {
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
				if title != "" && len([]rune(title)) > MaxTitleLen {
					fail("plugins.err.contributes", "contributes.navTabs.title")
					continue
				}
				if !contribIDRe.MatchString(tid) || seen[tid] || (title == "" && len(titles) == 0) || !ordOK || len([]rune(when)) > MaxWhenLen {
					fail("plugins.err.contributes", "contributes.navTabs")
					continue
				}
				if entry != "" && !validEntryPath(entry) {
					fail("plugins.err.contributes", "contributes.navTabs.entry")
					continue
				}
				seen[tid] = true
				tab := NavTabContribution{
					ID:    tid,
					Title: title,
					Icon:  cleanIconOptional(strField(m, "icon")),
					Entry: entry,
					Order: order,
					When:  when,
				}
				if len(titles) > 0 {
					tab.Titles = titles
				}
				c.NavTabs = append(c.NavTabs, tab)
			}
		}
	}

	return c
}

func validConfigDefault(ptype string, val any, enumVals []string) bool {
	switch ptype {
	case "string":
		_, ok := val.(string)
		return ok
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "number":
		switch val.(type) {
		case float64, int:
			return true
		default:
			return false
		}
	case "enum":
		s, ok := val.(string)
		return ok && contains(enumVals, s)
	default:
		return false
	}
}
