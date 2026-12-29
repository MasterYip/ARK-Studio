// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// ArkMetricEntry represents one structured experiment round record embedded in
// a fenced ```ark-metrics (or ```ark_metrics) JSON block inside an ARK unit.
type ArkMetricEntry struct {
	RunID        string   `json:"run_id,omitempty"`
	Round        *int     `json:"round,omitempty"`
	Metric       string   `json:"metric,omitempty"`
	Score        *float64 `json:"score"`
	Direction    string   `json:"direction,omitempty"`
	Cost         *float64 `json:"cost,omitempty"`
	Verdict      string   `json:"verdict,omitempty"`
	GPUJobID     string   `json:"gpu_job_id,omitempty"`
	ArtifactPath string   `json:"artifact_path,omitempty"`
	LogPath      string   `json:"log_path,omitempty"`
	Commit       string   `json:"commit,omitempty"`
}

type arkMetricsFenceBlock struct {
	Index    int
	Raw      string
	Unclosed bool
}

var arkMetricsFenceOpenRe = regexp.MustCompile(`^[ \t]{0,3}(` + "`{3,}|~{3,}" + `)[ \t]*([A-Za-z0-9_-]*)(?:[ \t]+.*)?$`)

func extractArkMetricsBlocks(text string) []arkMetricsFenceBlock {
	if text == "" || (!strings.Contains(strings.ToLower(text), "ark-metrics") && !strings.Contains(strings.ToLower(text), "ark_metrics")) {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var blocks []arkMetricsFenceBlock
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	capturing := false
	var buf []string

	for _, line := range lines {
		if !inFence {
			m := arkMetricsFenceOpenRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			inFence = true
			fenceChar = m[1][0]
			fenceLen = len(m[1])
			lang := strings.ToLower(strings.TrimSpace(m[2]))
			capturing = (lang == "ark-metrics" || lang == "ark_metrics")
			buf = buf[:0]
			continue
		}
		trimmed := strings.TrimSpace(line)
		if len(trimmed) >= fenceLen && isFenceClose(trimmed, fenceChar) {
			if capturing {
				blocks = append(blocks, arkMetricsFenceBlock{
					Index: len(blocks) + 1,
					Raw:   strings.TrimSpace(strings.Join(buf, "\n")),
				})
			}
			inFence = false
			capturing = false
			buf = buf[:0]
			continue
		}
		if capturing {
			buf = append(buf, line)
		}
	}
	if inFence && capturing {
		blocks = append(blocks, arkMetricsFenceBlock{
			Index:    len(blocks) + 1,
			Raw:      strings.TrimSpace(strings.Join(buf, "\n")),
			Unclosed: true,
		})
	}
	return blocks
}

func isFenceClose(s string, ch byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ch {
			return false
		}
	}
	return true
}

// ParseArkMetrics extracts all valid ArkMetricEntry records from fenced
// ```ark-metrics blocks in body, returning entries alongside parse errors.
func ParseArkMetrics(body string) ([]ArkMetricEntry, []string) {
	blocks := extractArkMetricsBlocks(body)
	var entries []ArkMetricEntry
	var errs []string
	for _, blk := range blocks {
		if blk.Unclosed {
			errs = append(errs, fmt.Sprintf("ark-metrics#%d: unclosed fenced code block", blk.Index))
			continue
		}
		parsed, blkErrs := parseArkMetricsJSON(blk.Index, blk.Raw)
		entries = append(entries, parsed...)
		errs = append(errs, blkErrs...)
	}
	return entries, errs
}

func parseArkMetricsJSON(blockIdx int, raw string) ([]ArkMetricEntry, []string) {
	if raw == "" {
		return nil, []string{fmt.Sprintf("ark-metrics#%d: block is empty", blockIdx)}
	}
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, []string{fmt.Sprintf("ark-metrics#%d: invalid JSON: %v", blockIdx, err)}
	}
	var rawObjs []map[string]any
	switch v := decoded.(type) {
	case map[string]any:
		rawObjs = []map[string]any{v}
	case []any:
		if len(v) == 0 {
			return nil, []string{fmt.Sprintf("ark-metrics#%d: empty metrics array", blockIdx)}
		}
		for i, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, []string{fmt.Sprintf("ark-metrics#%d[%d]: expected JSON object", blockIdx, i)}
			}
			rawObjs = append(rawObjs, m)
		}
	default:
		return nil, []string{fmt.Sprintf("ark-metrics#%d: expected JSON object or array of objects", blockIdx)}
	}

	var entries []ArkMetricEntry
	var errs []string
	for i, m := range rawObjs {
		tag := fmt.Sprintf("ark-metrics#%d", blockIdx)
		if len(rawObjs) > 1 {
			tag = fmt.Sprintf("ark-metrics#%d[%d]", blockIdx, i)
		}
		e, entryErrs := decodeArkMetricObject(tag, m)
		if len(entryErrs) > 0 {
			errs = append(errs, entryErrs...)
		}
		entries = append(entries, e)
	}
	return entries, errs
}

func decodeArkMetricObject(tag string, m map[string]any) (ArkMetricEntry, []string) {
	var e ArkMetricEntry
	var errs []string

	if rawScore, ok := m["score"]; !ok || rawScore == nil {
		errs = append(errs, tag+": missing required numeric field \"score\"")
	} else if f, ok := rawScore.(float64); !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		errs = append(errs, tag+": field \"score\" must be a finite number")
	} else {
		val := f
		e.Score = &val
	}

	if rawRound, ok := m["round"]; ok && rawRound != nil {
		if f, ok := rawRound.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f {
			r := int(f)
			e.Round = &r
		} else {
			errs = append(errs, tag+": field \"round\" must be an integer")
		}
	}

	if rawCost, ok := m["cost"]; ok && rawCost != nil {
		if f, ok := rawCost.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
			c := f
			e.Cost = &c
		} else {
			errs = append(errs, tag+": field \"cost\" must be a finite number")
		}
	}

	e.RunID = strings.TrimSpace(asString(m["run_id"]))
	e.Metric = strings.TrimSpace(asString(m["metric"]))
	e.Direction = strings.ToLower(strings.TrimSpace(asString(m["direction"])))
	if e.Direction != "" && e.Direction != "higher_is_better" && e.Direction != "lower_is_better" {
		errs = append(errs, fmt.Sprintf("%s: invalid direction %q (must be higher_is_better or lower_is_better)", tag, e.Direction))
	}
	e.Verdict = strings.ToLower(strings.TrimSpace(asString(m["verdict"])))
	e.GPUJobID = strings.TrimSpace(asString(m["gpu_job_id"]))
	e.ArtifactPath = strings.TrimSpace(asString(m["artifact_path"]))
	e.LogPath = strings.TrimSpace(asString(m["log_path"]))
	e.Commit = strings.TrimSpace(asString(m["commit"]))
	return e, errs
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func isCompletedGPUStatus(st string) bool {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "completed", "done", "succeeded", "success", "finished":
		return true
	}
	return false
}

func isFailedGPUStatus(st string) bool {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "failed", "error", "errored", "cancelled", "canceled", "killed", "timed_out", "timeout", "oom":
		return true
	}
	return false
}

func verifyArkMetrics(uid, text string, opts ClaimCheckOptions, statFn func(string) bool, add func(claimItem)) {
	blocks := extractArkMetricsBlocks(text)
	if len(blocks) == 0 {
		return
	}
	for _, blk := range blocks {
		blkTarget := fmt.Sprintf("ark-metrics#%d", blk.Index)
		if blk.Unclosed {
			add(claimItem{
				Kind: "ark_metrics", Severity: "error", Target: blkTarget, Unit: uid,
				Message: "Unclosed ```ark-metrics fenced code block.",
			})
			continue
		}
		entries, parseErrs := parseArkMetricsJSON(blk.Index, blk.Raw)
		for i, msg := range parseErrs {
			errTarget := blkTarget
			if len(parseErrs) > 1 {
				errTarget = fmt.Sprintf("%s#%d", blkTarget, i+1)
			}
			add(claimItem{
				Kind: "ark_metrics", Severity: "error", Target: errTarget, Unit: uid,
				Message: msg,
			})
		}
		for idx, e := range entries {
			entryTarget := arkMetricTarget(blk.Index, idx, len(entries), e)
			if e.Score != nil && (e.Direction == "" || e.Direction == "higher_is_better" || e.Direction == "lower_is_better") {
				label := e.Metric
				if label == "" {
					label = "score"
				}
				add(claimItem{
					Kind: "ark_metrics", Severity: "ok", Target: entryTarget, Label: label, Unit: uid,
					Message: fmt.Sprintf("Parsed structured metric %s=%g.", label, *e.Score),
				})
			}
			if e.GPUJobID != "" {
				verifyArkMetricGPUJob(uid, e, opts, add)
			}
			if e.ArtifactPath != "" {
				verifyArkMetricPath(uid, "artifact_path", e.ArtifactPath, opts, statFn, add)
			}
			if e.LogPath != "" {
				verifyArkMetricPath(uid, "log_path", e.LogPath, opts, statFn, add)
			}
		}
	}
}

func arkMetricTarget(blkIdx, entryIdx, total int, e ArkMetricEntry) string {
	var parts []string
	if total > 1 {
		parts = append(parts, fmt.Sprintf("ark-metrics#%d[%d]", blkIdx, entryIdx))
	} else {
		parts = append(parts, fmt.Sprintf("ark-metrics#%d", blkIdx))
	}
	if e.Round != nil {
		parts = append(parts, fmt.Sprintf("r%d", *e.Round))
	}
	if e.Metric != "" {
		parts = append(parts, e.Metric)
	}
	return strings.Join(parts, ":")
}

func verifyArkMetricGPUJob(uid string, e ArkMetricEntry, opts ClaimCheckOptions, add func(claimItem)) {
	jid := e.GPUJobID
	if opts.GPUJobStatus == nil {
		add(claimItem{
			Kind: "ark_metrics_gpu", Severity: "info", Target: jid, Unit: uid,
			Message: "GPU queue lookup is unavailable on this host; job " + jid + " not verified.",
		})
		return
	}
	st, found := opts.GPUJobStatus(jid)
	if !found {
		add(claimItem{
			Kind: "ark_metrics_gpu", Severity: "error", Target: jid, Unit: uid,
			Message: "Metric block references GPU job " + jid + ", which was not found in the project GPU queue.",
		})
		return
	}
	if isFailedGPUStatus(st) {
		add(claimItem{
			Kind: "ark_metrics_gpu", Severity: "error", Target: jid, Unit: uid,
			Message: "Metric block references GPU job " + jid + " with failed status \"" + st + "\".",
		})
		return
	}
	if isActiveRuntimeStatus(st) {
		if e.Verdict == "keep" || e.Verdict == "accepted" {
			add(claimItem{
				Kind: "ark_metrics_gpu", Severity: "error", Target: jid, Unit: uid,
				Message: "Metric block claims verdict \"" + e.Verdict + "\" while GPU job " + jid + " is still \"" + st + "\".",
			})
			return
		}
		add(claimItem{
			Kind: "ark_metrics_gpu", Severity: "warning", Target: jid, Unit: uid,
			Message: "Metric block references GPU job " + jid + " which is still \"" + st + "\".",
		})
		return
	}
	if isCompletedGPUStatus(st) {
		add(claimItem{
			Kind: "ark_metrics_gpu", Severity: "ok", Target: jid, Unit: uid,
			Message: "Verified GPU job " + jid + " completed (\"" + st + "\").",
		})
		return
	}
	add(claimItem{
		Kind: "ark_metrics_gpu", Severity: "warning", Target: jid, Unit: uid,
		Message: "Metric block references GPU job " + jid + " with unexpected status \"" + st + "\".",
	})
}

func verifyArkMetricPath(uid, field, rawTarget string, opts ClaimCheckOptions, statFn func(string) bool, add func(claimItem)) {
	switch {
	case strings.HasPrefix(rawTarget, "task:"):
		if opts.ResolveTaskPath == nil {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "info", Target: rawTarget, Label: field, Unit: uid,
				Message: "Logical task path not resolved on this host.",
			})
			return
		}
		localPath, ok := opts.ResolveTaskPath(stripLineFragment(rawTarget))
		if !ok || localPath == "" {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "info", Target: rawTarget, Label: field, Unit: uid,
				Message: "Task space root is not mounted on this host; path unverified.",
			})
			return
		}
		if statFn(localPath) {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "ok", Target: rawTarget, Label: field, Unit: uid, Resolved: localPath,
				Message: "Metric " + field + " exists on host.",
			})
		} else {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "error", Target: rawTarget, Label: field, Unit: uid, Resolved: localPath,
				Message: "Metric " + field + " does not exist at resolved path: " + localPath,
			})
		}
	case strings.HasPrefix(rawTarget, "file://"):
		u, err := url.Parse(rawTarget)
		if err != nil {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "error", Target: rawTarget, Label: field, Unit: uid,
				Message: "Invalid file:// URI in metric " + field + ".",
			})
			return
		}
		localPath := stripLineFragment(u.Path)
		if localPath == "" {
			return
		}
		if statFn(localPath) {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "ok", Target: rawTarget, Label: field, Unit: uid, Resolved: localPath,
				Message: "Metric " + field + " exists on host.",
			})
		} else {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "warning", Target: rawTarget, Label: field, Unit: uid, Resolved: localPath,
				Message: "Metric " + field + " does not exist on this host.",
			})
		}
	case strings.HasPrefix(rawTarget, "/"):
		localPath := filepath.Clean(stripLineFragment(rawTarget))
		if statFn(localPath) {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "ok", Target: rawTarget, Label: field, Unit: uid, Resolved: localPath,
				Message: "Metric " + field + " exists on host.",
			})
		} else {
			add(claimItem{
				Kind: "ark_metrics_path", Severity: "warning", Target: rawTarget, Label: field, Unit: uid, Resolved: localPath,
				Message: "Metric " + field + " absolute path not found on this host.",
			})
		}
	default:
		add(claimItem{
			Kind: "ark_metrics_path", Severity: "info", Target: rawTarget, Label: field, Unit: uid,
			Message: "Relative metric " + field + " is not anchored to task: or an absolute path; skipped host stat.",
		})
	}
}
