// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package agentwatch

import (
	"fmt"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/store"
)

// GPUJobFor reports whether a queue job event (gpu.job.done / gpu.job.event)
// is for this viewer. A job queued by an ARK session goes to that session only
// (or to its own token's watcher); a job queued by another agent goes to the
// token that queued it, or with the shared server token to the owner's agents;
// never to an ARK session that did not queue it.
func (v Viewer) GPUJobFor(d *pyjson.Object) bool {
	session, token := detailStr(d, "session"), detailStr(d, "token")
	switch {
	case session != "":
		return (v.Session != "" && v.Session == session) || (v.Session == "" && token != "" && v.TokenID == token)
	case v.Session != "":
		return false
	case token != "":
		return v.TokenID == token
	}
	owner := detailStr(d, "owner")
	return owner == "" || v.User == "" || v.isUser(owner)
}

func (v Viewer) gpuJobItems(r store.UpdateRow) []*pyjson.Object {
	if !v.GPUJobFor(r.Detail) {
		return nil
	}
	id := detailStr(r.Detail, "job")
	it := v.item(r, KindGPUJobDone, GPUJobSummary(r.Detail))
	job := pyjson.NewObject()
	for _, k := range []string{"job", "name", "server", "provider", "execution_mode", "external_id", "external_state", "status_detail", "status", "exit_code", "duration_s", "error", "log_path"} {
		if val, ok := r.Detail.Get(k); ok {
			job.Set(k, val)
		}
	}
	it.Set("job", job)
	if detailStr(r.Detail, "execution_mode") == "external_watch" {
		it.Set("link", "/api/agent/v1/queue/jobs/"+id+"/logs")
	} else {
		it.Set("link", "/api/agent/v1/gpu/jobs/"+id+"/logs")
	}
	return []*pyjson.Object{it}
}

func (v Viewer) gpuJobEventItems(r store.UpdateRow) []*pyjson.Object {
	if !v.GPUJobFor(r.Detail) {
		return nil
	}
	id := detailStr(r.Detail, "job")
	it := v.item(r, KindQueueJobEvent, QueueJobEventSummary(r.Detail))
	job := pyjson.NewObject()
	for _, k := range []string{"job", "name", "server", "provider", "execution_mode", "external_id", "event", "rule", "prev_status", "status", "prev_external_state", "external_state", "status_detail", "elapsed_s", "log_path"} {
		if val, ok := r.Detail.Get(k); ok {
			job.Set(k, val)
		}
	}
	it.Set("job", job)
	it.Set("link", "/api/agent/v1/queue/jobs/"+id+"/logs")
	return []*pyjson.Object{it}
}

// QueueJobEventSummary formats one concise line for a non-terminal queue event.
func QueueJobEventSummary(d *pyjson.Object) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Queue job %s", detailStr(d, "job"))
	if name := detailStr(d, "name"); name != "" {
		fmt.Fprintf(&b, " %q", name)
	}
	if prov := detailStr(d, "provider"); prov != "" {
		fmt.Fprintf(&b, " [%s]", prov)
	}
	ev := detailStr(d, "event")
	status := detailStr(d, "status")
	switch ev {
	case "started":
		fmt.Fprintf(&b, " started (%s)", status)
	case "queue_stall":
		fmt.Fprintf(&b, " queue stalled (%s)", status)
	default:
		if ev != "" {
			fmt.Fprintf(&b, " %s (%s)", ev, status)
		} else {
			fmt.Fprintf(&b, " %s", status)
		}
	}
	if ext := detailStr(d, "external_state"); ext != "" {
		fmt.Fprintf(&b, " [%s]", ext)
	}
	if secs, ok := d.Value("elapsed_s").(int64); ok && secs > 0 {
		fmt.Fprintf(&b, " after %s", Duration(secs))
	}
	if det := detailStr(d, "status_detail"); det != "" {
		fmt.Fprintf(&b, ": %s", pytext.Excerpt(det, 200))
	}
	return b.String()
}

// GPUJobSummary is one line about a finished job: id, name, state, server,
// exit code, duration and the error line.
func GPUJobSummary(d *pyjson.Object) string {
	var b strings.Builder
	fmt.Fprintf(&b, "GPU job %s", detailStr(d, "job"))
	if name := detailStr(d, "name"); name != "" {
		fmt.Fprintf(&b, " %q", name)
	}
	status := detailStr(d, "status")
	fmt.Fprintf(&b, " %s", status)
	if server := detailStr(d, "server"); server != "" {
		fmt.Fprintf(&b, " on %s", server)
	}
	if code, ok := d.Value("exit_code").(int64); ok {
		fmt.Fprintf(&b, " (exit %d)", code)
	}
	if secs, ok := d.Value("duration_s").(int64); ok && secs > 0 {
		fmt.Fprintf(&b, " after %s", Duration(secs))
	}
	if e := detailStr(d, "error"); e != "" && status != "completed" {
		fmt.Fprintf(&b, ": %s", pytext.Excerpt(e, 200))
	}
	return b.String()
}
