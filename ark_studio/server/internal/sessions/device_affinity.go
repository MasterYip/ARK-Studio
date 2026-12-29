// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// External tunnel device discovery and soft session affinity (T-0929 / D-0775):
//   - Every authorized session sees all visible external devices by default
//     (in preamble, ARK-TASK.md, /api/agent/v1/devices, and MCP tools).
//   - Explicit device selection (`preferred_devices`) is a soft affinity hint
//     telling the agent this task is closely related to those device(s),
//     without hijacking cwd, blocking Git worktrees, failing when offline,
//     or restricting access to other authorized devices.

import (
	"fmt"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// ExternalDeviceSummary is the concise device view passed from the server's
// remoteworker.Hub into session prompts, ARK-TASK.md, and environment hooks.
type ExternalDeviceSummary struct {
	ID                  string
	Name                string
	OS                  string
	Arch                string
	Mode                string
	Scope               string
	Online              bool
	AllowExec           bool
	AllowUnrestrictedFS bool
	ReadOnly            bool
	HasGPU              bool
	GPUCount            int
	Labels              []string
	WorkRoots           []string
	HomeDir             string
}

// ParsePreferredDevices extracts a normalized list of preferred device IDs
// from a request body ("preferred_devices" array or comma-separated string).
func ParsePreferredDevices(body *pyjson.Object) ([]string, bool) {
	if body == nil || !body.Has("preferred_devices") {
		return nil, false
	}
	return normalizeDeviceIDList(body.Value("preferred_devices")), true
}

func normalizeDeviceIDList(raw any) []string {
	var items []string
	switch v := raw.(type) {
	case []any:
		for _, el := range v {
			if s := limit(pytext.Strip(strOr(el)), 80); s != "" {
				items = append(items, s)
			}
		}
	case []string:
		for _, el := range v {
			if s := limit(pytext.Strip(el), 80); s != "" {
				items = append(items, s)
			}
		}
	case string:
		for _, part := range strings.Split(v, ",") {
			if s := limit(pytext.Strip(part), 80); s != "" {
				items = append(items, s)
			}
		}
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, id := range items {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= 16 {
			break
		}
	}
	return out
}

// PreferredDeviceIDs returns the session's preferred device IDs (including any
// legacy mounted remote_worker ID so callers get a unified affinity view).
func PreferredDeviceIDs(meta *pyjson.Object) []string {
	if meta == nil {
		return nil
	}
	ids := normalizeDeviceIDList(meta.Value("preferred_devices"))
	if rw, ok := meta.Value("remote_worker").(*pyjson.Object); ok {
		if id := limit(pytext.Strip(strOr(rw.Value("id"))), 80); id != "" {
			if !contains(ids, id) {
				ids = append([]string{id}, ids...)
			}
		}
	}
	return ids
}

// SetPreferredDevices updates meta["preferred_devices"] cleanly.
func SetPreferredDevices(meta *pyjson.Object, ids []string) {
	if meta == nil {
		return
	}
	clean := normalizeDeviceIDList(ids)
	if len(clean) == 0 {
		meta.Delete("preferred_devices")
		return
	}
	meta.Set("preferred_devices", strList(clean))
}

// UpdatePreferredDevices hot-updates a session's soft device preferences
// without killing or resetting the running provider process.
func (m *Manager) UpdatePreferredDevices(id string, preferred []string) (*pyjson.Object, error) {
	m.mu.Lock()
	s := m.sessions[id]
	if s == nil {
		m.mu.Unlock()
		return nil, serr("agent session not found", 404, "")
	}
	SetPreferredDevices(s.Meta, preferred)
	m.saveLocked(s)
	m.mu.Unlock()
	return m.Public(s, true), nil
}

// PreferredDevicesOf returns the preferred device IDs of session id (used by
// /api/agent/v1/devices to annotate preferred=true for the calling session).
func (m *Manager) PreferredDevicesOf(id string) []string {
	if m == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[id]
	if s == nil {
		return nil
	}
	return PreferredDeviceIDs(s.Meta)
}

func (m *Manager) resolveVisibleDevices(h *Hooks, s *Session, actor, projectID string) ([]ExternalDeviceSummary, []string) {
	var pref []string
	if s != nil {
		m.mu.Lock()
		pref = PreferredDeviceIDs(s.Meta)
		m.mu.Unlock()
	}
	if h != nil && h.ListDevices != nil {
		return h.ListDevices(actor, projectID), pref
	}
	if m != nil && m.ListExternalDevices != nil {
		return m.ListExternalDevices(projectID, actor), pref
	}
	return nil, pref
}

func (m *Manager) devicePreambleLines(h *Hooks, s *Session, actor, projectID, access string) []string {
	devices, pref := m.resolveVisibleDevices(h, s, actor, projectID)
	if len(devices) == 0 && len(pref) == 0 {
		return nil
	}
	prefSet := make(map[string]bool, len(pref))
	for _, id := range pref {
		prefSet[id] = true
	}
	readOnly := access != "full_access"
	var entries []string
	for _, d := range devices {
		status := "offline"
		if d.Online {
			status = "online"
		}
		tag := ""
		if prefSet[d.ID] {
			tag = " ★preferred"
		}
		extra := d.OS + "/" + d.Arch
		if d.HasGPU {
			extra += fmt.Sprintf(",gpu:%d", max(1, d.GPUCount))
		}
		if d.AllowUnrestrictedFS {
			extra += ",fs=unrestricted"
		}
		if !d.AllowExec {
			extra += ",no-exec"
		}
		entries = append(entries, fmt.Sprintf("%s (%s, %s, %s%s)", d.ID, d.Name, status, extra, tag))
		if len(entries) >= 8 {
			if len(devices) > 8 {
				entries = append(entries, fmt.Sprintf("... +%d more", len(devices)-8))
			}
			break
		}
	}
	lines := []string{
		"- External tunnel devices (SSH-equivalent device list; accessible without explicit binding):",
	}
	if len(entries) > 0 {
		lines = append(lines, "  Available: "+strings.Join(entries, "; ")+".")
	}
	if len(pref) > 0 {
		lines = append(lines, "  Preferred for this session (ARK_PREFERRED_DEVICES): "+strings.Join(pref, ", ")+" — the person indicated this task is closely related to these device(s); prioritize them while other listed authorized devices remain accessible.")
	}
	if readOnly {
		lines = append(lines, "  Read-only session: inspect devices via GET $ARK_URL/api/agent/v1/devices or MCP ark_device_list / ark_device_fs (stat/list/read); remote command execution and writes are disabled.")
	} else {
		lines = append(lines, "  Access via MCP tools (ark_device_list, ark_device_exec, ark_device_job, ark_device_fs), REST ($ARK_URL/api/agent/v1/devices/<id>/exec|jobs|fs), or CLI (`ark-server device list|exec|ls|cat|cp`).")
	}
	return lines
}

func (m *Manager) deviceContractLines(h *Hooks, s *Session, actor, projectID, access string) []string {
	devices, pref := m.resolveVisibleDevices(h, s, actor, projectID)
	if len(devices) == 0 && len(pref) == 0 {
		return nil
	}
	prefSet := make(map[string]bool, len(pref))
	for _, id := range pref {
		prefSet[id] = true
	}
	lines := []string{
		"\n### External tunnel devices (SSH-equivalent)",
		"- All authorized external devices connected via `ark-server tunnel` are accessible by default without explicit session binding.",
	}
	if len(pref) > 0 {
		lines = append(lines, "- **Preferred devices for this session**: `"+strings.Join(pref, "`, `")+"` (soft affinity hint — prioritize these when relevant; other authorized devices remain available).")
	}
	for _, d := range devices {
		state := "offline"
		if d.Online {
			state = "online"
		}
		mark := ""
		if prefSet[d.ID] {
			mark = " **[preferred]**"
		}
		fsNote := ""
		if d.AllowUnrestrictedFS {
			fsNote = ", fs=unrestricted (non-mirrored)"
		} else if len(d.WorkRoots) > 0 {
			fsNote = fmt.Sprintf(", roots=%d", len(d.WorkRoots))
		}
		lines = append(lines, fmt.Sprintf("- `%s` (%s) — %s, %s/%s, mode=%s, scope=%s, exec=%v%s%s", d.ID, d.Name, state, d.OS, d.Arch, d.Mode, d.Scope, d.AllowExec, fsNote, mark))
	}
	if access == "full_access" {
		lines = append(lines, "- Run commands: `POST $ARK_URL/api/agent/v1/devices/<id>/exec` (`{\"cmd\":\"...\",\"cwd\":\"\"}`), detached jobs `POST .../jobs`, files `GET/POST .../fs`, MCP `ark_device_*`, or `ark-server device exec <id> -- <cmd>`.\n")
	} else {
		lines = append(lines, "- Read-only session: device listing and read-only file inspection (`GET .../devices`, `GET .../fs?op=stat|list|read`) are allowed; command execution and writes require full access.\n")
	}
	return lines
}

func (m *Manager) deviceContractLinesForSession(sessionID string, project *pyjson.Object, actor, access string) []string {
	pid := ""
	if project != nil {
		pid = strOr(project.Value("id"))
	}
	var s *Session
	if m != nil && sessionID != "" {
		m.mu.Lock()
		s = m.sessions[sessionID]
		m.mu.Unlock()
	}
	return m.deviceContractLines(nil, s, actor, pid, access)
}

func setRemoteWorkerEnv(env *envMap, rwObj *pyjson.Object, pref []string) {
	if rwObj != nil {
		for _, kv := range [][2]string{{"id", "ARK_WORKER_ID"}, {"name", "ARK_WORKER_NAME"}, {"os", "ARK_WORKER_OS"}, {"mirror_dir", "ARK_WORKER_MIRROR_DIR"}} {
			if v := strOr(rwObj.Value(kv[0])); v != "" {
				env.set(kv[1], v)
			}
		}
	}
	if len(pref) > 0 {
		env.set("ARK_PREFERRED_DEVICES", strings.Join(pref, ","))
	}
}
