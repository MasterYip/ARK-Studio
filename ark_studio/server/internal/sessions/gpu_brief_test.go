// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestContractIncludesGenericGPUQueueGuidanceAndVisibleServers(t *testing.T) {
	m := &Manager{
		GPUServersForProject: func(projectID string) []GPUServerBrief {
			if projectID != "prj_demo" {
				return nil
			}
			return []GPUServerBrief{
				{
					Name: "cluster-a",
					Tags: []string{"h200", "shared-fs"},
					Note: "gpu_count=0 runs on networked CPU host;\ngpu_count>=1 allocates GPUs on same shared FS",
				},
				{
					Name: "box-b",
					Tags: []string{"4090"},
				},
			}
		},
	}
	preset := pyjson.NewObject("id", "codex", "label", "Codex")
	projectRef := pyjson.NewObject("id", "prj_demo", "name", "Demo", "path", "/tmp/demo.ark")

	got := m.contract("s_1", preset, projectRef, "T-1", ".", "http://127.0.0.1:8080/api/task-agent/v1", "full_access", nil, "/tmp/ws", nil)
	for _, want := range []string{
		"### GPU queue",
		`"gpu_count": 0`,
		"Available queue servers for this project:",
		"- `cluster-a` [h200, shared-fs] — gpu_count=0 runs on networked CPU host; gpu_count>=1 allocates GPUs on same shared FS",
		"- `box-b` [4090]",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("contract missing %q\n--- got ---\n%s", want, got)
		}
	}
}

func TestContractOmitsServerListWhenNoneVisible(t *testing.T) {
	m := &Manager{}
	preset := pyjson.NewObject("id", "codex", "label", "Codex")
	projectRef := pyjson.NewObject("id", "prj_demo", "name", "Demo", "path", "/tmp/demo.ark")

	got := m.contract("s_1", preset, projectRef, "T-1", ".", "http://127.0.0.1:8080/api/task-agent/v1", "full_access", nil, "/tmp/ws", nil)
	if !strings.Contains(got, `"gpu_count": 0`) {
		t.Fatalf("expected generic gpu_count=0 guidance in contract")
	}
	if strings.Contains(got, "Available queue servers for this project:") {
		t.Fatalf("unexpected server list when GPUServersForProject is nil")
	}
}
