// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
)

// sessionGPUServers returns non-secret queue server summaries visible to
// projectID (strictly respecting per-project GPU scope and excluding disabled
// entries and connection credentials).
func (a *App) sessionGPUServers(projectID string) []sessions.GPUServerBrief {
	if a == nil || projectID == "" {
		return nil
	}
	sc := a.gpuQueueScope(projectID, "")
	payload, err := a.gpu().ServersFor(sc, projectID)
	if err != nil || payload == nil {
		return nil
	}
	rawList, _ := payload.Value("servers").([]any)
	if len(rawList) == 0 {
		return nil
	}
	out := make([]sessions.GPUServerBrief, 0, len(rawList))
	for _, item := range rawList {
		obj, ok := item.(*pyjson.Object)
		if !ok || !pyjson.Truthy(obj.Value("enabled")) {
			continue
		}
		name := pyjson.Str(orEmpty(obj.Value("name")))
		if name == "" {
			continue
		}
		var tags []string
		if rawTags, ok := obj.Value("tags").([]any); ok {
			for _, t := range rawTags {
				if s := pyjson.Str(t); s != "" {
					tags = append(tags, s)
				}
			}
		}
		out = append(out, sessions.GPUServerBrief{
			Name:    name,
			Backend: pyjson.Str(orEmpty(obj.Value("backend"))),
			Tags:    tags,
			Note:    pyjson.Str(orEmpty(obj.Value("note"))),
		})
	}
	return out
}
