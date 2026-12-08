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
		GPUServersForProject: func(projectID, actor string) []GPUServerBrief {
			if projectID != "prj_demo" {
				return nil
			}
			servers := []GPUServerBrief{
				{
					Name: "cluster-a",
					Tags: []string{"h200", "shared-fs"},
					Note: "gpu_count=0 runs on networked CPU host;\ngpu_count>=1 allocates GPUs on same shared FS",
				},
			}
			if actor == "alice" {
				servers = append(servers, GPUServerBrief{
					Name: "alice-personal-4090",
					Tags: []string{"4090"},
				})
			}
			return servers
		},
	}
	preset := pyjson.NewObject("id", "codex", "label", "Codex")
	projectRef := pyjson.NewObject("id", "prj_demo", "name", "Demo", "path", "/tmp/demo.ark")

	gotAlice := m.contract("s_1", preset, projectRef, "T-1", ".", "http://127.0.0.1:8080/api/task-agent/v1", "full_access", nil, "/tmp/ws", nil, "alice")
	for _, want := range []string{
		"### GPU queue",
		`"gpu_count": 0`,
		"Available queue servers for this project:",
		"- `cluster-a` [h200, shared-fs] — gpu_count=0 runs on networked CPU host; gpu_count>=1 allocates GPUs on same shared FS",
		"- `alice-personal-4090` [4090]",
	} {
		if !strings.Contains(gotAlice, want) {
			t.Fatalf("alice contract missing %q\n--- got ---\n%s", want, gotAlice)
		}
	}

	gotBob := m.contract("s_2", preset, projectRef, "T-2", ".", "http://127.0.0.1:8080/api/task-agent/v1", "full_access", nil, "/tmp/ws", nil, "bob")
	if !strings.Contains(gotBob, "- `cluster-a`") {
		t.Fatalf("bob contract missing shared server:\n%s", gotBob)
	}
	if strings.Contains(gotBob, "alice-personal-4090") {
		t.Fatalf("bob contract leaked alice's personal GPU:\n%s", gotBob)
	}
}

func TestContractOmitsServerListWhenNoneVisible(t *testing.T) {
	m := &Manager{}
	preset := pyjson.NewObject("id", "codex", "label", "Codex")
	projectRef := pyjson.NewObject("id", "prj_demo", "name", "Demo", "path", "/tmp/demo.ark")

	got := m.contract("s_1", preset, projectRef, "T-1", ".", "http://127.0.0.1:8080/api/task-agent/v1", "full_access", nil, "/tmp/ws", nil, "bob")
	if !strings.Contains(got, `"gpu_count": 0`) {
		t.Fatalf("expected generic gpu_count=0 guidance in contract")
	}
	if strings.Contains(got, "Available queue servers for this project:") {
		t.Fatalf("unexpected server list when GPUServersForProject is nil")
	}
}
