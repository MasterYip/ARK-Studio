// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
)

// ArkPreflightStep describes one gate entry inside a fenced ```ark-preflight
// JSON block in a delivery artifact or review report.
type ArkPreflightStep struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Command  string `json:"command,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// ArkPreflightReport represents one structured preflight verification record
// embedded in a fenced ```ark-preflight (or ```ark_preflight) JSON block.
type ArkPreflightReport struct {
	Mode        string             `json:"mode,omitempty"`
	HeadSHA     string             `json:"head_sha"`
	Branch      string             `json:"branch,omitempty"`
	ExitCode    *int               `json:"exit_code,omitempty"`
	OK          *bool              `json:"ok,omitempty"`
	PassedGates int                `json:"passed_gates"`
	FailedGates int                `json:"failed_gates"`
	Skipped     int                `json:"skipped_gates"`
	Steps       []ArkPreflightStep `json:"steps,omitempty"`
}

type arkPreflightFenceBlock struct {
	Index    int
	Raw      string
	Unclosed bool
}

var arkPreflightHexSHARe = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)

func extractArkPreflightBlocks(text string) []arkPreflightFenceBlock {
	low := strings.ToLower(text)
	if text == "" || (!strings.Contains(low, "ark-preflight") && !strings.Contains(low, "ark_preflight")) {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var blocks []arkPreflightFenceBlock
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
			capturing = (lang == "ark-preflight" || lang == "ark_preflight")
			buf = buf[:0]
			continue
		}
		trimmed := strings.TrimSpace(line)
		if len(trimmed) >= fenceLen && isFenceClose(trimmed, fenceChar) {
			if capturing {
				blocks = append(blocks, arkPreflightFenceBlock{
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
		blocks = append(blocks, arkPreflightFenceBlock{
			Index:    len(blocks) + 1,
			Raw:      strings.TrimSpace(strings.Join(buf, "\n")),
			Unclosed: true,
		})
	}
	return blocks
}

// ParseArkPreflight extracts and validates all fenced ```ark-preflight JSON
// blocks from body, returning parsed reports alongside deterministic errors.
func ParseArkPreflight(body string) ([]ArkPreflightReport, []string) {
	blocks := extractArkPreflightBlocks(body)
	var reports []ArkPreflightReport
	var errs []string
	for _, blk := range blocks {
		if blk.Unclosed {
			errs = append(errs, fmt.Sprintf("ark-preflight#%d: unclosed fenced code block", blk.Index))
			continue
		}
		parsed, blkErrs := parseArkPreflightJSON(blk.Index, blk.Raw)
		reports = append(reports, parsed...)
		errs = append(errs, blkErrs...)
	}
	return reports, errs
}

func parseArkPreflightJSON(blockIdx int, raw string) ([]ArkPreflightReport, []string) {
	if raw == "" {
		return nil, []string{fmt.Sprintf("ark-preflight#%d: block is empty", blockIdx)}
	}
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, []string{fmt.Sprintf("ark-preflight#%d: invalid JSON: %v", blockIdx, err)}
	}
	var rawObjs []map[string]any
	switch v := decoded.(type) {
	case map[string]any:
		rawObjs = []map[string]any{v}
	case []any:
		if len(v) == 0 {
			return nil, []string{fmt.Sprintf("ark-preflight#%d: empty preflight array", blockIdx)}
		}
		for i, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, []string{fmt.Sprintf("ark-preflight#%d[%d]: expected JSON object", blockIdx, i)}
			}
			rawObjs = append(rawObjs, m)
		}
	default:
		return nil, []string{fmt.Sprintf("ark-preflight#%d: expected JSON object or array of objects", blockIdx)}
	}

	var reports []ArkPreflightReport
	var errs []string
	for i, m := range rawObjs {
		tag := fmt.Sprintf("ark-preflight#%d", blockIdx)
		if len(rawObjs) > 1 {
			tag = fmt.Sprintf("ark-preflight#%d[%d]", blockIdx, i)
		}
		rep, rErrs := decodeArkPreflightObject(tag, m)
		errs = append(errs, rErrs...)
		reports = append(reports, rep)
	}
	return reports, errs
}

func jsonOptInt(v any) (int, bool, bool) {
	if v == nil {
		return 0, false, true
	}
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, false, false
	}
	return int(f), true, true
}

func decodeArkPreflightObject(tag string, m map[string]any) (ArkPreflightReport, []string) {
	var rep ArkPreflightReport
	var errs []string

	rep.Mode = strings.ToLower(strings.TrimSpace(asString(m["mode"])))
	rep.Branch = strings.TrimSpace(asString(m["branch"]))

	for _, key := range []string{"head_sha", "git_rev", "commit", "revision"} {
		if s := strings.TrimSpace(asString(m[key])); s != "" {
			rep.HeadSHA = s
			break
		}
	}
	if rep.HeadSHA == "" {
		errs = append(errs, tag+": missing required non-empty \"head_sha\" (or \"git_rev\")")
	} else if !arkPreflightHexSHARe.MatchString(rep.HeadSHA) {
		errs = append(errs, fmt.Sprintf("%s: \"head_sha\" %q must be a 7-40 char hex git SHA", tag, rep.HeadSHA))
	}

	if rawOK, ok := m["ok"]; ok && rawOK != nil {
		if b, ok := rawOK.(bool); ok {
			rep.OK = &b
			if !b {
				errs = append(errs, tag+": report marks ok=false")
			}
		} else {
			errs = append(errs, tag+": field \"ok\" must be a boolean")
		}
	}

	if rawExit, ok := m["exit_code"]; ok && rawExit != nil {
		code, has, valid := jsonOptInt(rawExit)
		if !valid {
			errs = append(errs, tag+": field \"exit_code\" must be an integer")
		} else if has {
			rep.ExitCode = &code
			if code != 0 {
				errs = append(errs, fmt.Sprintf("%s: exit_code must be 0 (got %d)", tag, code))
			}
		}
	}

	rawSteps := m["steps"]
	if rawSteps == nil {
		rawSteps = m["gates"]
	}
	if rawSteps != nil {
		list, ok := rawSteps.([]any)
		if !ok {
			errs = append(errs, tag+": field \"steps\" must be an array")
		} else {
			for i, raw := range list {
				sm, ok := raw.(map[string]any)
				if !ok {
					errs = append(errs, fmt.Sprintf("%s: steps[%d] must be a JSON object", tag, i))
					continue
				}
				step := ArkPreflightStep{
					Name:    strings.TrimSpace(asString(sm["name"])),
					Status:  strings.ToUpper(strings.TrimSpace(asString(sm["status"]))),
					Command: strings.TrimSpace(asString(sm["command"])),
					Detail:  strings.TrimSpace(asString(sm["detail"])),
				}
				if step.Detail == "" {
					step.Detail = strings.TrimSpace(asString(sm["reason"]))
				}
				if rawSE, ok := sm["exit_code"]; ok && rawSE != nil {
					sc, has, valid := jsonOptInt(rawSE)
					if !valid {
						errs = append(errs, fmt.Sprintf("%s: steps[%d].exit_code must be an integer", tag, i))
					} else if has {
						step.ExitCode = &sc
						if sc != 0 {
							errs = append(errs, fmt.Sprintf("%s: step %q returned non-zero exit_code=%d", tag, step.Name, sc))
						}
					}
				}
				switch step.Status {
				case "PASS":
					rep.PassedGates++
					if step.Command == "" {
						errs = append(errs, fmt.Sprintf("%s: step %q claims PASS without an executed command", tag, step.Name))
					}
				case "FAIL":
					rep.FailedGates++
					errs = append(errs, fmt.Sprintf("%s: step %q failed", tag, step.Name))
				case "SKIP":
					rep.Skipped++
					if step.Detail == "" {
						errs = append(errs, fmt.Sprintf("%s: step %q was silently skipped without detail/reason", tag, step.Name))
					}
				case "WARN":
					if step.Command == "" {
						errs = append(errs, fmt.Sprintf("%s: step %q has WARN without an executed command", tag, step.Name))
					}
				default:
					errs = append(errs, fmt.Sprintf("%s: step %q has invalid status %q", tag, step.Name, step.Status))
				}
				rep.Steps = append(rep.Steps, step)
			}
		}
	}

	if counts, ok := m["counts"].(map[string]any); ok {
		if cp, has, valid := jsonOptInt(counts["pass"]); valid && has && cp > rep.PassedGates {
			rep.PassedGates = cp
		}
		if cf, has, valid := jsonOptInt(counts["fail"]); valid && has {
			if cf > rep.FailedGates {
				rep.FailedGates = cf
			}
			if cf > 0 {
				errs = append(errs, fmt.Sprintf("%s: counts.fail must be 0 (got %d)", tag, cf))
			}
		}
	}
	if pg, has, valid := jsonOptInt(m["passed_gates"]); valid && has && pg > rep.PassedGates {
		rep.PassedGates = pg
	}

	if rep.PassedGates <= 0 {
		errs = append(errs, tag+": must record at least one passed gate")
	}
	return rep, errs
}

func verifyArkPreflight(uid, text string, add func(claimItem)) {
	blocks := extractArkPreflightBlocks(text)
	if len(blocks) == 0 {
		return
	}
	for _, blk := range blocks {
		blkTarget := fmt.Sprintf("ark-preflight#%d", blk.Index)
		if blk.Unclosed {
			add(claimItem{
				Kind: "ark_preflight", Severity: "error", Target: blkTarget, Unit: uid,
				Message: "Unclosed ```ark-preflight fenced code block.",
			})
			continue
		}
		reports, parseErrs := parseArkPreflightJSON(blk.Index, blk.Raw)
		for i, msg := range parseErrs {
			errTarget := blkTarget
			if len(parseErrs) > 1 {
				errTarget = fmt.Sprintf("%s#%d", blkTarget, i+1)
			}
			add(claimItem{
				Kind: "ark_preflight", Severity: "error", Target: errTarget, Unit: uid,
				Message: msg,
			})
		}
		if len(parseErrs) == 0 {
			for i, rep := range reports {
				target := blkTarget
				if len(reports) > 1 {
					target = fmt.Sprintf("%s[%d]", blkTarget, i)
				}
				label := rep.Mode
				if label == "" {
					label = "preflight"
				}
				add(claimItem{
					Kind: "ark_preflight", Severity: "ok", Target: target, Label: label, Unit: uid,
					Message: fmt.Sprintf("Verified preflight report (%s @ %s): %d passed gate(s), exit_code=0.", label, rep.HeadSHA, rep.PassedGates),
				})
			}
		}
	}
}
