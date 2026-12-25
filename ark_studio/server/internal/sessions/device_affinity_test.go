// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestDeviceAffinityAndDefaultDiscoveryPreamble(t *testing.T) {
	m := &Manager{
		sessions: map[string]*Session{},
		ListExternalDevices: func(projectID, actor string) []ExternalDeviceSummary {
			return []ExternalDeviceSummary{
				{ID: "lab-4090", Name: "Lab 4090", OS: "linux", Arch: "amd64", Mode: "device", Scope: "personal", Online: true, AllowExec: true, HasGPU: true, GPUCount: 2},
				{ID: "mac-studio", Name: "Mac Studio", OS: "darwin", Arch: "arm64", Mode: "device", Scope: "org", Online: false, AllowExec: true},
			}
		},
	}

	// Unattached session (zero preferred_devices, zero remote_worker) still discovers devices!
	unattached := &Session{ID: "s_unattached", Meta: pyjson.NewObject("id", "s_unattached")}
	lines := m.devicePreambleLines(nil, unattached, "alice", "prj_1", "full_access")
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "lab-4090") || !strings.Contains(joined, "mac-studio") {
		t.Fatalf("unattached session should discover all visible devices, got:\n%s", joined)
	}
	if !strings.Contains(joined, "ark_device_exec") || !strings.Contains(joined, "accessible without explicit binding") {
		t.Fatalf("expected SSH-equivalent access guidance in preamble, got:\n%s", joined)
	}

	// Soft preferred_devices highlights preferred host without restricting other hosts.
	SetPreferredDevices(unattached.Meta, []string{"lab-4090", "lab-4090"})
	if got := PreferredDeviceIDs(unattached.Meta); len(got) != 1 || got[0] != "lab-4090" {
		t.Fatalf("PreferredDeviceIDs = %v, want [lab-4090]", got)
	}
	prefLines := strings.Join(m.devicePreambleLines(nil, unattached, "alice", "prj_1", "full_access"), "\n")
	if !strings.Contains(prefLines, "★preferred") || !strings.Contains(prefLines, "ARK_PREFERRED_DEVICES") {
		t.Fatalf("expected preferred device highlight, got:\n%s", prefLines)
	}

	// Read-only session gets read-only device guidance.
	roLines := strings.Join(m.devicePreambleLines(nil, unattached, "alice", "prj_1", "read_only"), "\n")
	if !strings.Contains(roLines, "Read-only session") {
		t.Fatalf("expected read-only warning in preamble, got:\n%s", roLines)
	}

	// ParsePreferredDevices supports both array and CSV string.
	if ids, ok := ParsePreferredDevices(pyjson.NewObject("preferred_devices", []any{"dev-a", "dev-b", "dev-a"})); !ok || len(ids) != 2 {
		t.Fatalf("ParsePreferredDevices(array) = %v, %v", ids, ok)
	}
	if ids, ok := ParsePreferredDevices(pyjson.NewObject("preferred_devices", "dev-x, dev-y")); !ok || len(ids) != 2 || ids[1] != "dev-y" {
		t.Fatalf("ParsePreferredDevices(csv) = %v, %v", ids, ok)
	}
}
