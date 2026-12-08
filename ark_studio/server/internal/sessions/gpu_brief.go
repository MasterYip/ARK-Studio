// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// GPUServerBrief is the non-secret summary of one configured queue server
// visible to a project, rendered into ARK-TASK.md so newly launched agents
// immediately understand available targets and their configured notes.
type GPUServerBrief struct {
	Name    string
	Backend string
	Tags    []string
	Note    string
}

const maxBriefGPUServers = 16

func cleanBriefText(s string, maxLen int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if maxLen > 0 && len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

// gpuQueueContractLines renders the generic ### GPU queue section of ARK-TASK.md.
func (m *Manager) gpuQueueContractLines(projectRef *pyjson.Object, actor string) []string {
	lines := []string{
		"### GPU queue",
		"Do not choose a GPU with `nvidia-smi` and do not SSH to a GPU host yourself.",
		"Describe the job and let the queue allocate it:",
		"```http",
		"POST $ARK_URL/api/agent/v1/gpu/jobs",
		"Authorization: Bearer $ARK_AGENT_TOKEN",
		"X-ARK-Project: $ARK_PROJECT",
		"Content-Type: application/json",
		"```",
		"The read token cannot submit or cancel GPU jobs; use the write token above.",
		"Example GPU job body: `{\"job\":\"train\",\"session\":\"$ARK_SESSION_ID\",\"gpu_count\":1,`",
		"`\"min_free_memory_mb\":12000,\"command\":\"python train.py\",`",
		"`\"work_dir\":\"/absolute/path/on/the/gpu/host\"}`.",
		"For remote CPU, git clone, environment setup, or data-prep tasks without allocating GPUs, set `\"gpu_count\": 0` (optionally with `\"server\": \"<name>\"`).",
		"Poll `GET /api/agent/v1/gpu/jobs/<id>` (or `/api/task-agent/v1/gpu/jobs/<id>` with the read token) and read its logs.",
		"The queue handles GPU selection, path mapping, environment setup and remote launch.",
	}
	projectID := ""
	if projectRef != nil {
		projectID = strings.TrimSpace(pyjson.Str(or(projectRef.Value("id"), "")))
	}
	if m.GPUServersForProject != nil && projectID != "" {
		servers := m.GPUServersForProject(projectID, actor)
		if len(servers) > 0 {
			lines = append(lines, "", "Available queue servers for this project:")
			limit := len(servers)
			if limit > maxBriefGPUServers {
				limit = maxBriefGPUServers
			}
			for _, srv := range servers[:limit] {
				name := cleanBriefText(srv.Name, 80)
				if name == "" {
					continue
				}
				entry := "- `" + name + "`"
				tags := make([]string, 0, len(srv.Tags))
				for _, t := range srv.Tags {
					if ct := cleanBriefText(t, 40); ct != "" {
						tags = append(tags, ct)
					}
				}
				if len(tags) > 0 {
					entry += " [" + strings.Join(tags, ", ") + "]"
				}
				if note := cleanBriefText(srv.Note, 220); note != "" {
					entry += " — " + note
				}
				lines = append(lines, entry)
			}
			if len(servers) > maxBriefGPUServers {
				lines = append(lines, "- ... (more servers configured; check project Setup or GPU tab)")
			}
		}
	}
	lines[len(lines)-1] += "\n"
	return lines
}
