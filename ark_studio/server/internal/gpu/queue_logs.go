// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

func validJobID(s string) bool {
	var rest string
	switch {
	case strings.HasPrefix(s, "gpu_"):
		rest = s[4:]
	case strings.HasPrefix(s, "job_"):
		rest = s[4:]
	default:
		return false
	}
	if len(rest) < 1 || len(rest) > 64 {
		return false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func killCommand(pid int64) string { return killShellCommand(pid, "", "", killGraceDecisec) }

func pidOf(job *pyjson.Object) (int64, bool) {
	pid, ok := job.Value("pid").(int64)
	return pid, ok && pid != 0
}

// Logs is GpuQueue.logs.
func (q *Queue) Logs(id string, limit any) (*pyjson.Object, error) {
	n, err := queueInt(limit, "tail", 1, 500, 200)
	if err != nil {
		return nil, err
	}
	job, err := q.Get(id)
	if err != nil {
		return nil, err
	}
	logPath := pyjson.Str(orEmpty(job.Value("log_path")))
	cached := pyjson.NewObject("log", logTail(pyjson.Str(orDefault(job, "log", "")), int(n)), "path", logPath,
		"cached", true)
	if !pyjson.Truthy(job.Value("server")) {
		return cached, nil
	}
	cfg, err := q.loadConfigOptional()
	if err != nil {
		return nil, err
	}
	server := findServer(cfg, job.Value("server"))
	if server == nil {
		return cached, nil
	}
	if out, err := q.backendFor(server).Logs(context.Background(), server, job, cfg, int(n)); err == nil && out != nil {
		return out, nil
	}
	return cached, nil
}
