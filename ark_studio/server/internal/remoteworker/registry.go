// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

// Persistent external device registry (T-0929): stores device metadata,
// ownership, sharing scope, capabilities, and last-seen timestamps on disk
// under <mirrorRoot>/device_registry.json so devices remain visible across
// server restarts with accurate online/offline status.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type persistedDevice struct {
	ID                  string               `json:"id"`
	Name                string               `json:"name"`
	Owner               string               `json:"owner"`
	OS                  string               `json:"os,omitempty"`
	Arch                string               `json:"arch,omitempty"`
	Hostname            string               `json:"hostname,omitempty"`
	HomeDir             string               `json:"home_dir,omitempty"`
	RootName            string               `json:"root_name,omitempty"`
	MirrorDir           string               `json:"mirror_dir,omitempty"`
	Mode                string               `json:"mode,omitempty"`
	Scope               string               `json:"scope,omitempty"`
	ProjectID           string               `json:"project_id,omitempty"`
	AllowExec           bool                 `json:"allow_exec"`
	AllowUnrestrictedFS bool                 `json:"allow_unrestricted_fs,omitempty"`
	ReadOnly            bool                 `json:"read_only"`
	LegacyIDs           []string             `json:"legacy_ids,omitempty"`
	ClientVersion       string               `json:"client_version,omitempty"`
	LastSeenAt          string               `json:"last_seen_at,omitempty"`
	Capabilities        *ComputeCapabilities `json:"capabilities,omitempty"`
}

type persistedRegistryFile struct {
	Version         int               `json:"version"`
	Devices         []persistedDevice `json:"devices"`
	LegacyRedirects map[string]string `json:"legacy_redirects,omitempty"`
}

func (h *Hub) registryPath() string {
	if h == nil || h.mirrorRoot == "" {
		return ""
	}
	return filepath.Join(h.mirrorRoot, "device_registry.json")
}

func (h *Hub) loadRegistry() {
	path := h.registryPath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var reg persistedRegistryFile
	if err := json.Unmarshal(raw, &reg); err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, d := range reg.Devices {
		if d.ID == "" {
			continue
		}
		if _, exists := h.workers[d.ID]; exists {
			continue
		}
		var lastSeen time.Time
		if d.LastSeenAt != "" {
			if ts, err := time.Parse(time.RFC3339, d.LastSeenAt); err == nil {
				lastSeen = ts
			}
		}
		h.workers[d.ID] = &workerState{
			id:                  d.ID,
			name:                firstNonEmpty(d.Name, d.Hostname, d.ID),
			owner:               sanitizeID(d.Owner, "local"),
			osName:              d.OS,
			arch:                d.Arch,
			hostname:            d.Hostname,
			homeDir:             d.HomeDir,
			rootName:            d.RootName,
			mirrorDir:           d.MirrorDir,
			mode:                firstNonEmpty(d.Mode, ModeDevice),
			scope:               firstNonEmpty(d.Scope, ScopePersonal),
			projectID:           d.ProjectID,
			allowExec:           d.AllowExec,
			allowUnrestrictedFS: d.AllowUnrestrictedFS,
			readOnly:            d.ReadOnly,
			legacyIDs:           dedupStrings(d.LegacyIDs),
			clientVersion:       d.ClientVersion,
			online:              false,
			lastSeenAt:          lastSeen,
			capabilities:        cloneCapabilities(d.Capabilities),
			jobs:                map[string]*jobRecord{},
			pendingRPC:          map[string]chan Envelope{},
		}
	}
	if h.legacyRedirect == nil {
		h.legacyRedirect = map[string]string{}
	}
	for lid, target := range reg.LegacyRedirects {
		cleanLid := sanitizeID(lid, "")
		cleanTarget := sanitizeID(target, "")
		if cleanLid == "" || cleanTarget == "" || cleanLid == cleanTarget {
			continue
		}
		targetW, ok := h.workers[cleanTarget]
		if !ok {
			continue
		}
		if existing, exists := h.workers[cleanLid]; exists && existing.owner != targetW.owner {
			continue
		}
		h.legacyRedirect[cleanLid] = cleanTarget
	}
}

func (h *Hub) saveRegistry() {
	path := h.registryPath()
	if path == "" {
		return
	}
	h.mu.RLock()
	items := make([]persistedDevice, 0, len(h.workers))
	for _, w := range h.workers {
		w.mu.Lock()
		lastSeen := ""
		if !w.lastSeenAt.IsZero() {
			lastSeen = w.lastSeenAt.UTC().Format(time.RFC3339)
		} else if !w.connectedAt.IsZero() {
			lastSeen = w.connectedAt.UTC().Format(time.RFC3339)
		}
		items = append(items, persistedDevice{
			ID:                  w.id,
			Name:                w.name,
			Owner:               w.owner,
			OS:                  w.osName,
			Arch:                w.arch,
			Hostname:            w.hostname,
			HomeDir:             w.homeDir,
			RootName:            w.rootName,
			MirrorDir:           w.mirrorDir,
			Mode:                w.mode,
			Scope:               w.scope,
			ProjectID:           w.projectID,
			AllowExec:           w.allowExec,
			AllowUnrestrictedFS: w.allowUnrestrictedFS,
			ReadOnly:            w.readOnly,
			LegacyIDs:           append([]string(nil), w.legacyIDs...),
			ClientVersion:       w.clientVersion,
			LastSeenAt:          lastSeen,
			Capabilities:        cloneCapabilities(w.capabilities),
		})
		w.mu.Unlock()
	}
	var redirects map[string]string
	if len(h.legacyRedirect) > 0 {
		redirects = make(map[string]string, len(h.legacyRedirect))
		for k, v := range h.legacyRedirect {
			redirects[k] = v
		}
	}
	h.mu.RUnlock()

	raw, err := json.MarshalIndent(persistedRegistryFile{Version: 1, Devices: items, LegacyRedirects: redirects}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".tmp-" + randomID("")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}
