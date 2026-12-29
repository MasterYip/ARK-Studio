// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

func busyStringSlice(v any) []string {
	switch list := v.(type) {
	case []any:
		out := make([]string, 0, len(list))
		for _, raw := range list {
			if id := pytext.Strip(strOr(raw)); id != "" {
				out = append(out, id)
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(list))
		for _, raw := range list {
			if id := pytext.Strip(raw); id != "" {
				out = append(out, id)
			}
		}
		return out
	}
	return nil
}

// hasRecentSubagentActivity reports whether any currently running native
// sub-agent recorded fresh transcript/child activity within maxAge of now,
// preventing staleSubIdle from clearing active long-running children.
func hasRecentSubagentActivity(items []*pyjson.Object, platform string, now time.Time, maxAge time.Duration) bool {
	if maxAge <= 0 {
		return false
	}
	cutoff := now.Add(-maxAge)
	isAgy := strings.EqualFold(platform, PlatformAntigravity)
	for _, it := range items {
		if it == nil || !isSubagentToolItem(it) {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task != nil && !taskRunning(strOr(task.Value("status"))) {
			continue
		}
		for _, rawAt := range []any{it.Value("last_at"), nil} {
			if rawAt == nil && task != nil {
				rawAt = task.Value("last_at")
			}
			if t, ok := parseActivityTime(rawAt); ok && !t.Before(cutoff) {
				return true
			}
		}
		if isAgy || strings.HasPrefix(strOr(it.Value("id")), "agy-") {
			if ref, ok := antigravityChildRef(PlatformAntigravity, it); ok && (ref.convID != "" || ref.logURI != "") {
				if p := agyChildPath(ref.logURI, ref.convID); p != "" {
					if fi, err := os.Stat(p); err == nil && !fi.ModTime().Before(cutoff) {
						return true
					}
					c := agyChildFor(p, ref.convID)
					c.mu.Lock()
					lastAt := firstNonEmpty(c.lastActiveAt, c.lastAt)
					c.mu.Unlock()
					if t, ok := agyParseTime(lastAt); ok && !t.Before(cutoff) {
						return true
					}
				}
			}
		}
	}
	return false
}

func agyFileURI(path string) string {
	if path == "" {
		return ""
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func agyMergeWakeTime(dst map[string]string, cid, at string) {
	if cid == "" {
		return
	}
	if prev := dst[cid]; prev == "" {
		dst[cid] = at
		return
	}
	if wt, okW := agyParseTime(at); okW {
		if pt, okP := agyParseTime(dst[cid]); !okP || wt.After(pt) {
			dst[cid] = at
		}
	}
}

func agyCollectItemWakes(items []*pyjson.Object, parentConv, fallbackParentConv string, used map[string]bool) (map[string]string, map[string]int, string) {
	itemWakes := map[string]string{}
	itemWakeIdx := map[string]int{}
	for idx, it := range items {
		typ := it.Value("type")
		if typ == "task" {
			if ref, ok := antigravityChildRef(PlatformAntigravity, it); ok && ref.convID != "" {
				used[ref.convID] = true
			}
			continue
		}
		if typ != "tool" {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		if name == "send_message" && strOr(it.Value("status")) != "error" {
			in := objOr(it.Value("input"))
			rec := firstString(in, "Recipient", "recipient", "to")
			if rec != "" && rec != parentConv && rec != fallbackParentConv && nativeIDRe.MatchString(rec) && agyChildPath("", rec) != "" {
				itemWakeIdx[rec] = idx
				agyMergeWakeTime(itemWakes, rec, strOr(or(it.Value("completed_at"), it.Value("at"))))
			}
			continue
		}
		if name != "invoke_subagent" {
			continue
		}
		if fallbackParentConv == "" {
			fallbackParentConv = agyConvFromToolID(strOr(it.Value("id")))
		}
		if ref, ok := antigravityChildRef(PlatformAntigravity, it); ok && ref.convID != "" {
			used[ref.convID] = true
		}
	}
	return itemWakes, itemWakeIdx, fallbackParentConv
}

// agySynthesizeOrphanSubagents appends a single hidden {type: "task"} entry
// for each valid woken child conversation whose original invoke_subagent call
// is absent from this transcript.
func agySynthesizeOrphanSubagents(b *transcriptBuilder, fallbackParentConv, geminiDir string, wakes map[string]string, managed map[string]agyManagedSubagentState, used map[string]bool, alive bool, turnAt time.Time) bool {
	if len(wakes) == 0 {
		return false
	}
	wakeIDs := make([]string, 0, len(wakes))
	for cid := range wakes {
		if !used[cid] && (b.tasks == nil || b.tasks[cid] == nil) {
			wakeIDs = append(wakeIDs, cid)
		}
	}
	if len(wakeIDs) == 0 {
		return false
	}
	sort.Strings(wakeIDs)
	changed := false
	for _, cid := range wakeIDs {
		childPath := agyChildPath("", cid)
		if childPath == "" {
			continue
		}
		logURI := agyFileURI(childPath)
		desc, subType, prompt, startedAt := cid, "", "", wakes[cid]
		if entry, ok := agyParentEntryForConv(fallbackParentConv, geminiDir, cid); ok {
			if entry.Role != "" {
				desc = entry.Role
			} else if entry.TypeName != "" {
				desc = entry.TypeName
			}
			subType = entry.TypeName
			prompt = entry.Prompt
			if entry.LogURI != "" {
				logURI = entry.LogURI
			}
			if entry.CreatedAt != "" {
				startedAt = entry.CreatedAt
			}
		}
		c := agyChildFor(childPath, cid)
		c.mu.Lock()
		c.sync(prompt)
		cst := c.state()
		c.mu.Unlock()
		if ms, ok := managed[cid]; ok {
			agyApplyManagedStateWithWake(&cst, ms, wakes[cid])
		}
		status, reason := agyEffectiveStatus(cst.Status, cst.LastAt, alive, turnAt)
		if reason == "" {
			reason = cst.Reason
		}
		if startedAt == "" {
			startedAt = cst.StartedAt
		}
		task := pyjson.NewObject("id", cid, "type", "agent", "background", true, "status", status,
			"description", truncate(desc, maxTaskText), "log_uri", logURI, "started_at", startedAt)
		if subType != "" {
			task.Set("subagent_type", truncate(subType, 80))
		}
		if status != "running" {
			if ended := firstNonEmpty(cst.EndedAt, cst.LastAt); ended != "" {
				task.Set("ended_at", ended)
			}
			if reason != "" {
				task.Set("reason", reason)
			}
		}
		if cst.Model != "" {
			task.Set("model", cst.Model)
		}
		if cst.TotalTokens > 0 {
			task.Set("total_tokens", cst.TotalTokens)
		}
		if cst.Last != "" {
			task.Set("last", truncate(cst.Last, maxTaskText))
		}
		if cst.LastMessage != "" {
			task.Set("summary", codexSummary(cst.LastMessage))
		}
		itemID := "agy-subagent-" + cid
		item := pyjson.NewObject("id", itemID, "type", "task", "task", task, "at", startedAt, "source", "stdout")
		b.items = append(b.items, item)
		if b.tools == nil {
			b.tools = map[string]*pyjson.Object{}
		}
		b.tools[itemID] = item
		b.agyRememberSubagent(cid, item, task)
		used[cid] = true
		changed = true
	}
	return changed
}

func agyAllowChildReread(curStatus, curReason, wakeAt, childPath, convID, prompt string, task *pyjson.Object) bool {
	if curStatus == "" || curStatus == "running" || (curStatus == "stopped" && (curReason == "" || curReason == "interrupted")) {
		return true
	}
	if childPath == "" {
		return false
	}
	if wakeAt != "" {
		fi, err := os.Stat(childPath)
		if err != nil {
			return true
		}
		c := agyChildFor(childPath, convID)
		c.mu.Lock()
		unchanged := c.hasSynced && c.prompt == prompt && c.lastSize == fi.Size() && c.lastModTime == fi.ModTime().UnixNano()
		lastAct := firstNonEmpty(c.lastActiveAt, c.lastAt)
		c.mu.Unlock()
		if unchanged {
			if endedAtStr := strOr(task.Value("ended_at")); endedAtStr != "" {
				if endT, okE := agyParseTime(endedAtStr); okE {
					if lastT, okL := agyParseTime(lastAct); !okL || !lastT.After(endT) {
						return false
					}
				}
			}
		}
		return true
	}
	endedAtStr := strOr(task.Value("ended_at"))
	endT, okE := agyParseTime(endedAtStr)
	if !okE {
		return false
	}
	if fi, err := os.Stat(childPath); err == nil && fi.ModTime().After(endT) {
		return true
	}
	c := agyChildFor(childPath, convID)
	c.mu.Lock()
	c.sync(prompt)
	lastAct := firstNonEmpty(c.lastActiveAt, c.lastAt)
	c.mu.Unlock()
	lastT, okL := agyParseTime(lastAct)
	return okL && lastT.After(endT)
}

func agyHasPostKillActivity(childPath, convID, prompt string, killedAt any) bool {
	if childPath == "" {
		return false
	}
	kt, okK := agyParseTime(strOr(killedAt))
	if !okK {
		return false
	}
	c := agyChildFor(childPath, convID)
	c.mu.Lock()
	c.sync(prompt)
	lastAct := c.lastActiveAt
	c.mu.Unlock()
	lastT, okL := agyParseTime(lastAct)
	return okL && lastT.After(kt)
}
