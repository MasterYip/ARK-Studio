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
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Owner         string               `json:"owner"`
	OS            string               `json:"os,omitempty"`
	Arch          string               `json:"arch,omitempty"`
	Hostname      string               `json:"hostname,omitempty"`
	HomeDir       string               `json:"home_dir,omitempty"`
	RootName      string               `json:"root_name,omitempty"`
	MirrorDir     string               `json:"mirror_dir,omitempty"`
	Mode          string               `json:"mode,omitempty"`
	Scope         string               `json:"scope,omitempty"`
	ProjectID     string               `json:"project_id,omitempty"`
	AllowExec     bool                 `json:"allow_exec"`
	ReadOnly      bool                 `json:"read_only"`
	ClientVersion string               `json:"client_version,omitempty"`
	LastSeenAt    string               `json:"last_seen_at,omitempty"`
	Capabilities  *ComputeCapabilities `json:"capabilities,omitempty"`
}

type persistedRegistryFile struct {
	Version int               `json:"version"`
	Devices []persistedDevice `json:"devices"`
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
			id:            d.ID,
			name:          firstNonEmpty(d.Name, d.Hostname, d.ID),
			owner:         sanitizeID(d.Owner, "local"),
			osName:        d.OS,
			arch:          d.Arch,
			hostname:      d.Hostname,
			homeDir:       d.HomeDir,
			rootName:      d.RootName,
			mirrorDir:     d.MirrorDir,
			mode:          firstNonEmpty(d.Mode, ModeDevice),
			scope:         firstNonEmpty(d.Scope, ScopePersonal),
			projectID:     d.ProjectID,
			allowExec:     d.AllowExec,
			readOnly:      d.ReadOnly,
			clientVersion: d.ClientVersion,
			online:        false,
			lastSeenAt:    lastSeen,
			capabilities:  cloneCapabilities(d.Capabilities),
			jobs:          map[string]*jobRecord{},
			pendingRPC:    map[string]chan Envelope{},
		}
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
			ID:            w.id,
			Name:          w.name,
			Owner:         w.owner,
			OS:            w.osName,
			Arch:          w.arch,
			Hostname:      w.hostname,
			HomeDir:       w.homeDir,
			RootName:      w.rootName,
			MirrorDir:     w.mirrorDir,
			Mode:          w.mode,
			Scope:         w.scope,
			ProjectID:     w.projectID,
			AllowExec:     w.allowExec,
			ReadOnly:      w.readOnly,
			ClientVersion: w.clientVersion,
			LastSeenAt:    lastSeen,
			Capabilities:  cloneCapabilities(w.capabilities),
		})
		w.mu.Unlock()
	}
	h.mu.RUnlock()

	raw, err := json.MarshalIndent(persistedRegistryFile{Version: 1, Devices: items}, "", "  ")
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
