// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package skillkit

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// RepoMaintenanceModes lists the supported preflight verification modes.
var RepoMaintenanceModes = []string{"staged", "push", "pr", "deploy", "release"}

// RepoMaintenanceStatuses lists the allowed step statuses in a preflight report.
var RepoMaintenanceStatuses = []string{"PASS", "FAIL", "WARN", "SKIP"}

var (
	rmHexSHARe   = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	rmBranchWSRe = regexp.MustCompile(`\s`)

	rmVersionPaths = map[string]bool{
		"VERSION":                                      true,
		"ark_studio/desktop/package.json":              true,
		"ark_studio/desktop/src-tauri/Cargo.toml":      true,
		"ark_studio/desktop/src-tauri/tauri.conf.json": true,
		"ark_studio/server/cmd/ark-server/release.go":  true,
		"ark_studio/android/app/build.gradle":          true,
		"ark_studio/python/pyproject.toml":             true,
		"ark_studio/python/arkstudio/__init__.py":      true,
	}

	rmOptionalGates = map[string]bool{
		"golangci-lint":       true,
		"biome":               true,
		"ruff":                true,
		"gitleaks":            true,
		"shellcheck":          true,
		"actionlint":          true,
		"contracts-benchmark": true,
		"public-export":       true,
		"ios-swift":           true,
		"staged-js-and-sw":    true,
		"staged-check-hosts":  true,
		"staged-spdx-headers": true,
	}
)

func rmStr(raw any) string {
	if raw == nil {
		return ""
	}
	return strings.TrimSpace(str(raw))
}

func rmOptInt(raw any, name string) (int64, bool, error) {
	if raw == nil {
		return 0, false, nil
	}
	if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
		return 0, false, nil
	}
	switch v := raw.(type) {
	case bool:
		return 0, false, errf(name + " must be an integer")
	case int64:
		return v, true, nil
	case int:
		return int64(v), true, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, false, errf(name + " must be an integer")
		}
		return int64(v), true, nil
	default:
		return 0, false, errf(name + " must be an integer")
	}
}

// ClassifyRepoMaintenanceDomains maps repo-relative paths to affected gate domains.
func ClassifyRepoMaintenanceDomains(changedPaths []string) []string {
	set := map[string]bool{}
	for _, rel := range changedPaths {
		if strings.HasPrefix(rel, "ark_studio/server/") {
			set["go"] = true
		}
		if strings.HasPrefix(rel, "ark_studio/web/") || strings.HasPrefix(rel, "tests/js/") || strings.HasPrefix(rel, "tests/browser/") {
			set["web"] = true
		}
		if strings.HasPrefix(rel, "ark_studio/desktop/") {
			set["desktop"] = true
		}
		if strings.HasPrefix(rel, "ark_studio/android/") {
			set["android"] = true
		}
		if strings.HasPrefix(rel, "ark_studio/ios/") {
			set["ios"] = true
		}
		if rmVersionPaths[rel] || strings.HasPrefix(rel, "scripts/release/") {
			set["version"] = true
		}
		if strings.HasPrefix(rel, "tests/python/contract/") ||
			strings.HasPrefix(rel, "ark_studio/python/") ||
			strings.HasPrefix(rel, "docs/development/go-port/") ||
			strings.HasPrefix(rel, "docs/agents/") ||
			strings.HasPrefix(rel, "ark_studio/server/internal/skillkit/") ||
			strings.HasPrefix(rel, "ark_studio/server/internal/sessions/") ||
			strings.HasPrefix(rel, "ark_studio/server/internal/server/routes") ||
			strings.HasPrefix(rel, "ark_studio/web/js/feed/") ||
			rel == "ark_studio/server/internal/store/needscards.go" ||
			rel == "ark_studio/web/js/session-activity-model.js" ||
			rel == "ark_studio/web/js/simple-feed-model.js" {
			set["contract"] = true
		}
		if strings.HasPrefix(rel, "scripts/") || strings.HasPrefix(rel, ".githooks/") || strings.HasPrefix(rel, ".github/") {
			set["tooling"] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func rmRequiredGatesFor(mode string, domains []string) ([]string, [][]string) {
	doms := map[string]bool{}
	for _, d := range domains {
		doms[d] = true
	}
	var exact []string
	var anyOf [][]string
	addExact := func(names ...string) {
		for _, n := range names {
			if !inList(n, exact) {
				exact = append(exact, n)
			}
		}
	}

	if mode == "staged" {
		addExact("staged-secret-blocklist", "staged-large-files", "staged-conflict-markers", "arch-ratchet")
		anyOf = append(anyOf, []string{"staged-spdx-headers", "spdx-headers"})
		if doms["go"] {
			addExact("gofmt")
		}
		if doms["web"] {
			anyOf = append(anyOf, []string{"staged-sw-manifest", "web-js-tests"})
		}
		return exact, anyOf
	}

	addExact("spdx-headers", "arch-ratchet", "conflict-markers", "check-hosts", "version-parity")
	if mode == "deploy" {
		addExact("gofmt", "go-vet", "go-arch-and-docs", "web-js-tests", "i18n-audit")
		anyOf = append(anyOf, []string{"go-core-race", "go-server-integration", "go-test"})
		return exact, anyOf
	}

	if mode == "pr" || mode == "release" {
		if len(doms) == 0 {
			doms = map[string]bool{"go": true, "web": true, "contract": true, "version": true}
		}
		if mode == "release" {
			addExact("release-changelog")
		}
	}

	if doms["go"] {
		addExact("gofmt", "go-vet", "go-arch-and-docs")
		anyOf = append(anyOf, []string{"go-core-race", "go-affected-short", "go-server-fast-race", "go-server-integration", "go-sessions-fast-race", "go-test"})
	}
	if doms["web"] {
		addExact("web-js-tests", "i18n-audit")
	}
	if doms["contract"] {
		addExact("contract-generators", "contract-go-only")
	}
	if doms["desktop"] {
		addExact("desktop-rust")
	}
	if doms["android"] {
		addExact("android-perf-ratchet")
	}
	return exact, anyOf
}

// ExampleMaintenanceChecklist returns a parsed copy of maintenance_checklist.json.
func ExampleMaintenanceChecklist(project *obj) *obj {
	raw, ok := assets["repo-maintenance/templates/maintenance_checklist.json"]
	if !ok {
		return pyjson.NewObject("schema", "ark-repo-maintenance-checklist/v1", "mode", "pr")
	}
	v, err := pyjson.Loads(raw)
	if err != nil {
		return pyjson.NewObject("schema", "ark-repo-maintenance-checklist/v1", "mode", "pr")
	}
	o, ok := v.(*obj)
	if !ok || o == nil {
		return pyjson.NewObject("schema", "ark-repo-maintenance-checklist/v1", "mode", "pr")
	}
	if project != nil && pyjson.Truthy(project.Value("name")) {
		o.Set("project_name", str(project.Value("name")))
	}
	return o
}

func rmFormatBullets(val any) string {
	if list, ok := val.([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			s := strings.TrimSpace(str(item))
			if s != "" {
				parts = append(parts, "- `"+s+"`")
			}
		}
		if len(parts) == 0 {
			return "_none_"
		}
		return strings.Join(parts, "\n")
	}
	s := strings.TrimSpace(str(val))
	if s == "" {
		return "_none_"
	}
	return s
}

func rmFormatStepsTable(val any) string {
	list, ok := val.([]any)
	if !ok || len(list) == 0 {
		return "_no executed steps recorded_"
	}
	lines := []string{"| Gate | Status | Exit | Duration (s) | Command |", "|---|---|---:|---:|---|"}
	for _, raw := range list {
		item, ok := raw.(*obj)
		if !ok || item == nil {
			continue
		}
		name := strings.TrimSpace(str(item.Value("name")))
		if name == "" {
			name = "unnamed"
		}
		status := strings.ToUpper(strings.TrimSpace(str(item.Value("status"))))
		if status == "" {
			status = "UNKNOWN"
		}
		codeS := "-"
		if item.Has("exit_code") && item.Value("exit_code") != nil {
			codeS = str(item.Value("exit_code"))
		} else if status == "PASS" {
			codeS = "0"
		}
		durS := "-"
		if item.Has("duration_s") && item.Value("duration_s") != nil {
			durS = str(item.Value("duration_s"))
		}
		cmd := strings.ReplaceAll(rmStr(item.Value("command")), "|", `\|`)
		lines = append(lines, fmt.Sprintf("| `%s` | `%s` | %s | %s | `%s` |", name, status, codeS, durS, cmd))
	}
	return strings.Join(lines, "\n")
}

// RenderPreflightReport renders repo-maintenance/templates/preflight_report.md.
func RenderPreflightReport(context *obj) (string, error) {
	tmpl, ok := assets["repo-maintenance/templates/preflight_report.md"]
	if !ok {
		return "", &SkillError{"missing asset: repo-maintenance/templates/preflight_report.md"}
	}
	merged := ExampleMaintenanceChecklist(nil)
	if context != nil {
		for _, k := range context.Keys() {
			merged.Set(k, context.Value(k))
		}
	}
	changed := asList(merged.Value("changed_paths"))
	domList := asList(merged.Value("domains"))
	if len(domList) == 0 {
		domList = asList(merged.Value("required_domains"))
	}
	if len(domList) == 0 && len(changed) > 0 {
		paths := make([]string, 0, len(changed))
		for _, c := range changed {
			if s := strings.TrimSpace(str(c)); s != "" {
				paths = append(paths, s)
			}
		}
		domList = strList(ClassifyRepoMaintenanceDomains(paths))
	}
	domParts := make([]string, 0, len(domList))
	for _, d := range domList {
		if s := strings.TrimSpace(str(d)); s != "" {
			domParts = append(domParts, "`"+s+"`")
		}
	}
	domStr := "_none_"
	if len(domParts) > 0 {
		domStr = strings.Join(domParts, ", ")
	}
	headSHA := str(or(merged.Value("head_sha"), or(merged.Value("git_rev"), "01234567")))
	mode := str(or(merged.Value("mode"), "pr"))
	branch := str(or(merged.Value("branch"), "feat/example-maintenance"))
	exitCode := get(merged, "exit_code", int64(0))
	steps := asList(merged.Value("steps"))
	preflightObj := pyjson.NewObject(
		"mode", mode,
		"head_sha", headSHA,
		"branch", branch,
		"exit_code", exitCode,
		"changed_paths", changed,
		"steps", steps,
	)
	repl := map[string]string{
		"task_id":            str(or(merged.Value("task_id"), "T-0001")),
		"mode":               mode,
		"branch":             branch,
		"head_sha":           headSHA,
		"exit_code":          str(exitCode),
		"domains":            domStr,
		"changed_paths":      rmFormatBullets(changed),
		"steps_table":        rmFormatStepsTable(steps),
		"preflight_json":     string(pyjson.DumpsIndent(preflightObj, 2)),
		"review_correctness": str(or(merged.Value("review_correctness"), "verified")),
		"review_concurrency": str(or(merged.Value("review_concurrency"), "verified")),
		"review_contracts":   str(or(merged.Value("review_contracts"), "verified")),
		"review_security":    str(or(merged.Value("review_security"), "verified")),
		"review_ratchets":    str(or(merged.Value("review_ratchets"), "verified")),
		"residual_risks":     str(or(merged.Value("residual_risks"), "none noted")),
		"rollback":           str(or(merged.Value("rollback"), "git revert <commit>")),
	}
	text := tmpl
	for k, v := range repl {
		text = strings.ReplaceAll(text, "{{"+k+"}}", v)
	}
	return text, nil
}

// RenderBugTriageReport renders repo-maintenance/templates/bug_triage_report.md.
func RenderBugTriageReport(context *obj) (string, error) {
	tmpl, ok := assets["repo-maintenance/templates/bug_triage_report.md"]
	if !ok {
		return "", &SkillError{"missing asset: repo-maintenance/templates/bug_triage_report.md"}
	}
	merged := pyjson.NewObject(
		"task_id", "T-0001",
		"branch", "fix/example-bug",
		"head_sha", "01234567",
		"domains", []any{"go"},
		"failure_class", "spec",
		"symptom", "Describe the observed failing behaviour.",
		"repro_command", "go test -race -count=1 ./internal/skillkit",
		"observed_error", "exit status 1",
		"divergence_boundary", "function/file where actual diverges from expected",
		"changed_paths", []any{"ark_studio/server/internal/skillkit/repomaintenance.go"},
		"hypothesis", "State one falsifiable root-cause hypothesis.",
		"hypothesis_evidence", "Record the targeted probe or stack trace confirming the cause.",
		"fix_summary", "Describe the minimal root-cause change.",
		"regression_test", "TestRepoMaintenanceValidatePreflight",
		"verification_command", "python3 -B scripts/dev/preflight.py --pr",
		"verification_result", "PASS (0 fail)",
	)
	if context != nil {
		for _, k := range context.Keys() {
			merged.Set(k, context.Value(k))
		}
	}
	domStr := "_none_"
	if domList, ok := merged.Value("domains").([]any); ok && len(domList) > 0 {
		parts := make([]string, 0, len(domList))
		for _, d := range domList {
			if s := strings.TrimSpace(str(d)); s != "" {
				parts = append(parts, "`"+s+"`")
			}
		}
		if len(parts) > 0 {
			domStr = strings.Join(parts, ", ")
		}
	} else if s := rmStr(merged.Value("domains")); s != "" {
		domStr = s
	}
	repl := map[string]string{
		"task_id":              str(or(merged.Value("task_id"), "T-0001")),
		"branch":               str(or(merged.Value("branch"), "fix/example-bug")),
		"head_sha":             str(or(merged.Value("head_sha"), "01234567")),
		"domains":              domStr,
		"failure_class":        str(or(merged.Value("failure_class"), "spec")),
		"symptom":              rmStr(merged.Value("symptom")),
		"repro_command":        rmStr(merged.Value("repro_command")),
		"observed_error":       rmStr(merged.Value("observed_error")),
		"divergence_boundary":  rmStr(merged.Value("divergence_boundary")),
		"changed_paths":        rmFormatBullets(merged.Value("changed_paths")),
		"hypothesis":           rmStr(merged.Value("hypothesis")),
		"hypothesis_evidence":  rmStr(merged.Value("hypothesis_evidence")),
		"fix_summary":          rmStr(merged.Value("fix_summary")),
		"regression_test":      rmStr(merged.Value("regression_test")),
		"verification_command": rmStr(merged.Value("verification_command")),
		"verification_result":  rmStr(merged.Value("verification_result")),
	}
	text := tmpl
	for k, v := range repl {
		text = strings.ReplaceAll(text, "{{"+k+"}}", v)
	}
	return text, nil
}

// ValidatePreflightReport deterministically validates a repo-maintenance
// preflight report for required executed commands, git HEAD SHA and branch,
// zero silent-skipped mandatory gates, exit codes == 0, and domain-matched
// minimum gate coverage.
func ValidatePreflightReport(payload *obj) (*obj, error) {
	if payload == nil {
		return nil, errf("preflight report payload must be an object")
	}
	errs := []any{}
	warnings := []any{}

	rawMode := payload.Value("mode")
	mode := "pr"
	if rawMode == nil || strings.TrimSpace(str(rawMode)) == "" {
		warnings = append(warnings, "mode was omitted; defaulting to 'pr'")
	} else {
		mode = pytext.Lower(pytext.Strip(str(rawMode)))
		if !inList(mode, RepoMaintenanceModes) {
			errs = append(errs, "mode must be one of staged, push, pr, deploy, release: "+pyjson.Repr(rawMode))
			mode = "pr"
		}
	}

	headSHA := ""
	for _, key := range []string{"head_sha", "git_rev", "commit", "revision"} {
		if v := rmStr(payload.Value(key)); v != "" {
			headSHA = v
			break
		}
	}
	if headSHA == "" {
		errs = append(errs, "head_sha (or git_rev) is required")
	} else if !rmHexSHARe.MatchString(headSHA) {
		errs = append(errs, "head_sha must be a 7-40 char hex git commit SHA: "+pyjson.Repr(headSHA))
	}

	branch := rmStr(payload.Value("branch"))
	if branch == "" {
		errs = append(errs, "branch is required")
	} else {
		low := strings.ToLower(branch)
		if low == "unknown" || low == "none" || low == "tbd" || rmBranchWSRe.MatchString(branch) {
			errs = append(errs, "branch must be a valid git branch name: "+pyjson.Repr(branch))
		}
	}

	var topExit int64
	if payload.Has("exit_code") {
		v, has, err := rmOptInt(payload.Value("exit_code"), "exit_code")
		if err != nil {
			errs = append(errs, err.Error())
		} else if has {
			topExit = v
			if topExit != 0 {
				errs = append(errs, fmt.Sprintf("exit_code must be 0 (got %d)", topExit))
			}
		}
	}
	if payload.Has("ok") {
		if b, ok := payload.Value("ok").(bool); ok && !b {
			errs = append(errs, "report marks ok=false")
		}
	}

	rawPaths := payload.Value("changed_paths")
	if rawPaths == nil {
		rawPaths = payload.Value("changed_files")
	}
	changedPaths := []string{}
	if rawPaths != nil {
		list, ok := rawPaths.([]any)
		if !ok {
			errs = append(errs, "changed_paths must be a list of repo-relative paths")
		} else {
			for _, item := range list {
				cp, err := arCleanRelPath(item, "changed_paths")
				if err != nil {
					errs = append(errs, err.Error())
				} else {
					changedPaths = append(changedPaths, cp)
				}
			}
		}
	}

	domSet := map[string]bool{}
	for _, d := range ClassifyRepoMaintenanceDomains(changedPaths) {
		domSet[d] = true
	}
	rawDoms := payload.Value("domains")
	if rawDoms == nil {
		rawDoms = payload.Value("required_domains")
	}
	if rawDoms != nil {
		list, ok := rawDoms.([]any)
		if !ok {
			errs = append(errs, "domains must be a list of strings")
		} else {
			for _, item := range list {
				if ds := strings.ToLower(strings.TrimSpace(str(item))); ds != "" {
					domSet[ds] = true
				}
			}
		}
	}
	domains := make([]string, 0, len(domSet))
	for d := range domSet {
		domains = append(domains, d)
	}
	sort.Strings(domains)

	rawSteps := payload.Value("steps")
	if rawSteps == nil {
		rawSteps = payload.Value("gates")
	}
	if rawSteps == nil {
		rawSteps = payload.Value("commands")
	}

	var passed, failed, warned, skipped int64
	stepStatusByName := map[string]string{}
	passedCommands := []string{}

	stepList, ok := rawSteps.([]any)
	if !ok || len(stepList) == 0 {
		errs = append(errs, "steps must be a non-empty list of executed gate records")
	} else {
		for idx, raw := range stepList {
			item, ok := raw.(*obj)
			if !ok || item == nil {
				errs = append(errs, fmt.Sprintf("steps[%d] must be an object", idx))
				continue
			}
			name := rmStr(item.Value("name"))
			if name == "" {
				errs = append(errs, fmt.Sprintf("steps[%d].name is required", idx))
				name = fmt.Sprintf("step-%d", idx)
			}
			status := strings.ToUpper(rmStr(item.Value("status")))
			if !inList(status, RepoMaintenanceStatuses) {
				errs = append(errs, fmt.Sprintf("steps[%d] (%s) has invalid status %s", idx, name, pyjson.Repr(item.Value("status"))))
				continue
			}
			cmd := rmStr(item.Value("command"))
			detail := rmStr(item.Value("detail"))
			if detail == "" {
				detail = rmStr(item.Value("reason"))
			}
			stepExit, hasStepExit, err := rmOptInt(item.Value("exit_code"), fmt.Sprintf("steps[%d].exit_code", idx))
			if err != nil {
				errs = append(errs, err.Error())
				hasStepExit = false
			}

			stepStatusByName[name] = status
			switch status {
			case "PASS":
				passed++
				if cmd == "" {
					errs = append(errs, fmt.Sprintf("step %s claims PASS without an executed command", name))
				} else {
					passedCommands = append(passedCommands, cmd)
				}
				if hasStepExit && stepExit != 0 {
					errs = append(errs, fmt.Sprintf("step %s claims PASS with non-zero exit_code=%d", name, stepExit))
				}
			case "FAIL":
				failed++
				if hasStepExit {
					errs = append(errs, fmt.Sprintf("step %s failed (exit_code=%d)", name, stepExit))
				} else {
					errs = append(errs, fmt.Sprintf("step %s failed", name))
				}
			case "WARN":
				warned++
				if cmd == "" {
					errs = append(errs, fmt.Sprintf("step %s has WARN status without an executed command", name))
				}
				if hasStepExit && stepExit != 0 {
					errs = append(errs, fmt.Sprintf("step %s returned non-zero exit_code=%d", name, stepExit))
				}
			case "SKIP":
				skipped++
				if detail == "" {
					errs = append(errs, fmt.Sprintf("step %s was silently skipped without a detail/reason", name))
				} else if !rmOptionalGates[name] {
					warnings = append(warnings, fmt.Sprintf("non-optional gate %s was skipped: %s", name, detail))
				}
			}
		}
	}

	if passed == 0 {
		errs = append(errs, "at least one passed gate with an executed command is required")
	}

	if cObj, ok := payload.Value("counts").(*obj); ok && cObj != nil {
		if cf, hasCF, err := rmOptInt(cObj.Value("fail"), "counts.fail"); err != nil {
			errs = append(errs, err.Error())
		} else if hasCF && cf > 0 {
			errs = append(errs, fmt.Sprintf("counts.fail must be 0 (got %d)", cf))
		}
	}

	if rawReq := payload.Value("required_commands"); rawReq != nil {
		reqList, ok := rawReq.([]any)
		if !ok {
			errs = append(errs, "required_commands must be a list of strings")
		} else {
			for _, item := range reqList {
				needle := strings.TrimSpace(str(item))
				if needle == "" {
					continue
				}
				found := false
				for _, c := range passedCommands {
					if strings.Contains(c, needle) {
						found = true
						break
					}
				}
				if !found {
					errs = append(errs, "required command not observed in passed steps: "+needle)
				}
			}
		}
	}

	exactReq, anyOfReq := rmRequiredGatesFor(mode, domains)
	missingGates := []string{}
	for _, gate := range exactReq {
		st, present := stepStatusByName[gate]
		switch {
		case !present:
			missingGates = append(missingGates, gate)
			errs = append(errs, fmt.Sprintf("missing mandatory gate for %s: %s", mode, gate))
		case st == "SKIP":
			missingGates = append(missingGates, gate)
			errs = append(errs, "mandatory gate cannot be skipped: "+gate)
		case st != "PASS":
			missingGates = append(missingGates, gate)
			errs = append(errs, fmt.Sprintf("mandatory gate did not pass: %s (status=%s)", gate, st))
		}
	}

	reqAll := append([]string{}, exactReq...)
	for _, group := range anyOfReq {
		label := strings.Join(group, " | ")
		reqAll = append(reqAll, label)
		satisfied := false
		for _, g := range group {
			if stepStatusByName[g] == "PASS" {
				satisfied = true
				break
			}
		}
		if !satisfied {
			missingGates = append(missingGates, label)
			errs = append(errs, "missing mandatory domain gate (need one of: "+label+")")
		}
	}

	return pyjson.NewObject(
		"ok", len(errs) == 0,
		"errors", errs,
		"warnings", warnings,
		"summary", pyjson.NewObject(
			"mode", mode,
			"head_sha", headSHA,
			"branch", branch,
			"exit_code", topExit,
			"domains", strList(domains),
			"required_gates", strList(reqAll),
			"missing_gates", strList(missingGates),
			"passed_gates", passed,
			"failed_gates", failed,
			"skipped_gates", skipped,
			"warn_gates", warned,
		),
	), nil
}

// ValidateMaintenanceChecklist validates a maintenance_checklist.json payload.
func ValidateMaintenanceChecklist(payload *obj) (*obj, error) {
	res, err := ValidatePreflightReport(payload)
	if err != nil {
		return nil, err
	}
	if !payload.Has("review_dimensions") || payload.Value("review_dimensions") == nil {
		w := asList(res.Value("warnings"))
		res.Set("warnings", append(w, "review_dimensions omitted; record reviewed diff lenses"))
		return res, nil
	}
	if list, ok := payload.Value("review_dimensions").([]any); !ok || len(list) == 0 {
		e := asList(res.Value("errors"))
		res.Set("errors", append(e, "review_dimensions must be a non-empty list of strings"))
		res.Set("ok", false)
	}
	return res, nil
}
