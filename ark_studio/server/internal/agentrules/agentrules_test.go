// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package agentrules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustCatalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func on(v bool) *bool { return &v }

func TestCatalogIsWellFormed(t *testing.T) {
	c := mustCatalog(t)
	seen := map[string]bool{}
	for _, r := range c.Rules {
		if seen[r.ID] {
			t.Fatalf("duplicate id %s", r.ID)
		}
		seen[r.ID] = true
		if r.Kind != "required" && r.Kind != "preference" {
			t.Fatalf("%s: kind %q", r.ID, r.Kind)
		}
		if r.Kind == "required" && r.Scope != "ark" {
			t.Fatalf("%s: required rules belong to ARK", r.ID)
		}
		if r.Kind == "preference" && r.Scope != "both" {
			t.Fatalf("%s: preference rules must use unified scope \"both\", got %q", r.ID, r.Scope)
		}
		if r.Title.EN == "" || r.Title.ZH == "" {
			t.Fatalf("%s: title in both languages", r.ID)
		}
		texts := []Text{r.Text}
		if r.TextBy != "" {
			texts = nil
			for _, x := range r.Texts {
				texts = append(texts, x)
			}
		}
		if r.OffText != nil {
			texts = append(texts, *r.OffText)
		}
		for _, x := range texts {
			if r.Silent {
				continue
			}
			if x.EN == "" || x.ZH == "" {
				t.Fatalf("%s: text in both languages", r.ID)
			}
			// Every API path, JSON field and placeholder of the English
			// text appears verbatim in the Chinese one.
			for _, tok := range apiTokens(x.EN) {
				if !strings.Contains(x.ZH, tok) {
					t.Fatalf("%s: %q missing from the Chinese text", r.ID, tok)
				}
			}
		}
	}
}

func apiTokens(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		f = strings.Trim(f, ".,;:()")
		if strings.HasPrefix(f, "/api/") || strings.HasPrefix(f, "{{") {
			out = append(out, f)
		}
	}
	return out
}

func TestDefaultsCompose(t *testing.T) {
	c := mustCatalog(t)
	got := c.Compose(Settings{}, Settings{})
	if !strings.HasPrefix(got.Version, "r-") || len(got.Version) != 10 {
		t.Fatalf("version %q", got.Version)
	}
	en := strings.Join(got.Lines.EN, "\n")
	for _, want := range []string{
		"CORE RULES (rules " + got.Version + ")",
		"C1. Read before your first write",
		"C8. If ARK_SESSION_ID is set and ARK_WAKE=ark, ARK launched you and wakes you itself: start no watcher. In an ARK-launched session use $ARKT (your session token); ignore other tokens",
		"C10. Write or change files only in the places registered in setup for this device (repo, task space, storage; an ARK session's own workspace for scratch)",
		"do not pick a place yourself and do not start the work: before your first download or file, POST /api/agent/v1/setup/task-space-decision",
		"In ARK write paths as absolute paths with the device they are on, for example \"Resource paths (device <device id> / <device name>): ",
		"A task: link may be added next to it, never instead of it.",
		"with its absolute path and device written in ARK, and is nothing a task needs left only in the session workspace or the OS temp dir?",
		"as an absolute path link with this device: Resource paths (device <device id> / <device name>): [Task folder](file:///<absolute path>).",
		"C11. Do not write the setup register",
		"P1. Plans need my approval",
		"P2. Post one short summary comment",
		"P3. Write progress lines, results and replies in the language I write to you in.",
		"P4. Task files go in the task's folder YYYYMMDD_<task ID>-<name> inside the task space from GET /api/agent/v1/setup/paths (\"task_folder\" there names it; ask per unit with ?unit=<UID>); for a node with no task above it, the node's own folder",
		"\"YYYY-MM-DD HH:MM UTC · what ran",
		"P5. One delivery, one review",
		"P6. Parallelize independent work",
		"P7. Periodic task-space Git sync",
		"P8. Plain-language acceptance summaries",
		"P9. External queue for third-party jobs",
		"SELF-CHECK before every reply to me",
		"P1-P9?",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("missing %q in\n%s", want, en)
		}
	}
	if strings.Contains(en, "{{") || strings.Contains(strings.Join(got.Lines.ZH, "\n"), "{{") {
		t.Fatalf("unfilled placeholder:\n%s", en)
	}
	if len(got.Lines.EN) != len(got.Lines.ZH) {
		t.Fatal("languages differ in length")
	}
	// Off by default: not in the prompt.
	for _, absent := range []string{"exact command that reproduces", "by PID", "Deployment:"} {
		if strings.Contains(en, absent) {
			t.Fatalf("default prompt has %q", absent)
		}
	}
	if again := c.Compose(Settings{}, Settings{}); again.Version != got.Version || strings.Join(again.Lines.EN, "") != strings.Join(got.Lines.EN, "") {
		t.Fatal("composition is not deterministic")
	}
}

// The web client falls back to the default composition when it talks to an
// older server (web/js/starter-prompts.js START_SHARED.rules); it must be
// this catalog's.  After a catalog change, regenerate those lines.
func TestStarterPromptFallbackIsTheDefaultComposition(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "js", "starter-prompts.js"))
	if err != nil {
		t.Skip("web sources not beside the server:", err)
	}
	got := mustCatalog(t).Compose(Settings{}, Settings{})
	for _, lines := range [][]string{got.Lines.EN, got.Lines.ZH} {
		for _, line := range lines {
			var b strings.Builder
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(line); err != nil {
				t.Fatal(err)
			}
			if lit := strings.TrimSpace(b.String()); !strings.Contains(string(src), lit) {
				t.Fatalf("starter-prompts.js lacks the default rule line %s", lit)
			}
		}
	}
}

func TestPreferencesChangeTextAndVersion(t *testing.T) {
	c := mustCatalog(t)
	base := c.Compose(Settings{}, Settings{})
	personal := Settings{Rules: map[string]RuleSetting{
		"plan-approval":   {Enabled: on(false)},
		"summary-comment": {Enabled: on(false)},
		"language":        {Params: map[string]string{"records_language": "zh"}},
		"progress-format": {Params: map[string]string{"progress_format": "YYYY-MM-DD HH:MM"}},
	}, Custom: []Custom{{ID: "no-periods", Enabled: true, Text: Text{EN: "Promo copy has no full stops."}}}}
	project := Settings{Rules: map[string]RuleSetting{
		"task-folder":      {Params: map[string]string{"folder_pattern": "YYYYMMDD_<PREFIX>-<NAME>-<serial>"}},
		"no-kill-by-name":  {Enabled: on(true)},
		"evidence-command": {Enabled: on(true)},
		// Project sets baseline true; personal overrides to false on top.
		"plan-approval": {Enabled: on(true)},
	}}
	got := c.Compose(project, personal)
	if got.Version == base.Version {
		t.Fatal("version did not change")
	}
	en := strings.Join(got.Lines.EN, "\n")
	for _, want := range []string{
		"P1. Plans do not need my approval",
		"P2. Post no comments except replies to mine",
		"in Chinese (中文)",
		"\"YYYY-MM-DD HH:MM · what ran",
		"YYYYMMDD_<PREFIX>-<NAME>-<serial>",
		"by PID",
		"exact command that reproduces",
		"Promo copy has no full stops.",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("missing %q in\n%s", want, en)
		}
	}
	byID := map[string]Effective{}
	for _, x := range got.Rules {
		byID[x.ID] = x
	}
	if byID["plan-approval"].Source != "personal" {
		t.Fatalf("plan-approval source: want personal, got %q", byID["plan-approval"].Source)
	}
	if byID["no-kill-by-name"].Source != "project" || byID["task-folder"].Source != "project" {
		t.Fatalf("project-only overrides should report project source: %+v %+v", byID["no-kill-by-name"], byID["task-folder"])
	}
	zh := strings.Join(got.Lines.ZH, "\n")
	if !strings.Contains(zh, "Promo copy has no full stops.") {
		t.Fatal("custom rule without Chinese text falls back to English")
	}
}

func TestValidate(t *testing.T) {
	c := mustCatalog(t)
	bad := []struct {
		scope string
		s     Settings
	}{
		{"personal", Settings{Rules: map[string]RuleSetting{"progress-body": {Enabled: on(false)}}}},
		{"project", Settings{Rules: map[string]RuleSetting{"progress-body": {Enabled: on(false)}}}},
		{"personal", Settings{Rules: map[string]RuleSetting{"nope": {}}}},
		{"org", Settings{Rules: map[string]RuleSetting{"plan-approval": {Enabled: on(false)}}}},
		{"personal", Settings{Rules: map[string]RuleSetting{"language": {Params: map[string]string{"records_language": "fr"}}}}},
		{"project", Settings{Rules: map[string]RuleSetting{"task-folder": {Params: map[string]string{"folder_pattern": "a\nb"}}}}},
		{"personal", Settings{Custom: []Custom{{ID: "Bad Id", Text: Text{EN: "x"}}}}},
		{"personal", Settings{Custom: []Custom{{ID: "empty"}}}},
	}
	for i, b := range bad {
		if err := c.Validate(b.scope, b.s); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	// Every preference rule is valid in both project and personal scopes (D-0683).
	allPrefs := Settings{Rules: map[string]RuleSetting{}}
	for _, r := range c.Rules {
		if r.Kind == "preference" {
			allPrefs.Rules[r.ID] = RuleSetting{Enabled: on(!r.Default)}
		}
	}
	for _, scope := range []string{"project", "personal"} {
		if err := c.Validate(scope, allPrefs); err != nil {
			t.Fatalf("%s rejected unified preference rules: %v", scope, err)
		}
	}
	ok := Settings{Rules: map[string]RuleSetting{"plan-approval": {Enabled: on(false)}}, Custom: []Custom{{ID: "x-1", Text: Text{ZH: "规则"}}}}
	if err := c.Validate("personal", ok); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate("project", ok); err != nil {
		t.Fatal(err)
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	path := PersonalFile(dir, "../alice")
	if filepath.Dir(path) != filepath.Join(dir, "agent-rules") {
		t.Fatalf("user name escapes the directory: %s", path)
	}
	s, err := Load(path)
	if err != nil || len(s.Rules) != 0 {
		t.Fatalf("missing file: %v %v", s, err)
	}
	want := Settings{Rules: map[string]RuleSetting{"plan-approval": {Enabled: on(false)}}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Rules["plan-approval"].Enabled == nil || *got.Rules["plan-approval"].Enabled {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
}

func TestGitPushRule(t *testing.T) {
	c := mustCatalog(t)
	base := c.Compose(Settings{}, Settings{})
	if strings.Contains(strings.Join(base.Lines.EN, "\n"), "push the branch") {
		t.Fatal("git-push is on by default")
	}
	// Project enables git-push with narrowed repos/branches/remote as the baseline.
	project := Settings{Rules: map[string]RuleSetting{"git-push": {
		Enabled: on(true),
		Params: map[string]string{
			"git_repos": "ark-studio, agent-team-tasks", "git_branches": "both", "git_remote": "MasterYip/ARK-Studio-Dev",
		},
	}}}
	got := c.Compose(project, Settings{})
	en, zh := strings.Join(got.Lines.EN, "\n"), strings.Join(got.Lines.ZH, "\n")
	for _, want := range []string{"(MasterYip/ARK-Studio-Dev,", "the repositories ark-studio, agent-team-tasks",
		"your work branches and the default branch", "standing approval", "Never force-push"} {
		if !strings.Contains(en, want) {
			t.Fatalf("missing %q in\n%s", want, en)
		}
	}
	if !strings.Contains(zh, "仓库 ark-studio、agent-team-tasks；工作分支和默认分支") {
		t.Fatalf("zh rendering:\n%s", zh)
	}
	if got.Version == base.Version {
		t.Fatal("version unchanged")
	}
	var e Effective
	for _, x := range got.Rules {
		if x.ID == "git-push" {
			e = x
		}
	}
	if !e.Enabled || e.Source != "project" {
		t.Fatalf("project baseline should apply when personal is unset: %+v", e)
	}
	// Personal overrides remote on top of project's enabled/repos/branches baseline.
	personalRemote := Settings{Rules: map[string]RuleSetting{"git-push": {Params: map[string]string{"git_remote": "my-fork"}}}}
	got = c.Compose(project, personalRemote)
	en = strings.Join(got.Lines.EN, "\n")
	if !strings.Contains(en, "(my-fork,") || !strings.Contains(en, "the repositories ark-studio, agent-team-tasks") {
		t.Fatalf("personal param override on project base failed:\n%s", en)
	}
	for _, x := range got.Rules {
		if x.ID == "git-push" {
			e = x
		}
	}
	if !e.Enabled || e.Source != "personal" {
		t.Fatalf("personal should override project: %+v", e)
	}
	// Personal switching it off overrides the project's enabled=true baseline.
	personalOff := Settings{Rules: map[string]RuleSetting{"git-push": {Enabled: on(false)}}}
	if strings.Contains(strings.Join(c.Compose(project, personalOff).Lines.EN, "\n"), "push the branch") {
		t.Fatal("personal off should override project on")
	}
	// Personal turning it on overrides project off.
	projectOff := Settings{Rules: map[string]RuleSetting{"git-push": {Enabled: on(false)}}}
	personalOn := Settings{Rules: map[string]RuleSetting{"git-push": {Enabled: on(true)}}}
	got = c.Compose(projectOff, personalOn)
	if !strings.Contains(strings.Join(got.Lines.EN, "\n"), "every git repository you commit to") {
		t.Fatal("personal on should override project off")
	}
	// "all" among named repositories means all.
	all := Settings{Rules: map[string]RuleSetting{"git-push": {Enabled: on(true), Params: map[string]string{"git_repos": "ark-studio,all"}}}}
	if !strings.Contains(strings.Join(c.Compose(all, Settings{}).Lines.EN, "\n"), "every git repository you commit to") {
		t.Fatal("all should win")
	}
	// Both scopes may set it; bad values are refused.
	for _, scope := range []string{"project", "personal"} {
		if err := c.Validate(scope, project); err != nil {
			t.Fatalf("%s: %v", scope, err)
		}
	}
	for _, bad := range []map[string]string{{"git_branches": "release"}, {"git_repos": "a b"}, {"git_remote": "x\ny"}} {
		if err := c.Validate("project", Settings{Rules: map[string]RuleSetting{"git-push": {Params: bad}}}); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestTaskspaceGitSyncRule(t *testing.T) {
	c := mustCatalog(t)
	base := c.Compose(Settings{}, Settings{})
	en := strings.Join(base.Lines.EN, "\n")
	zh := strings.Join(base.Lines.ZH, "\n")
	for _, want := range []string{
		"P7. Periodic task-space Git sync:",
		"at least 3 days have passed since the last commit",
		"scripts/taskspace.py check",
		"git pull --rebase",
		"never force-push",
		"standing approval",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("default EN missing %q in\n%s", want, en)
		}
	}
	if !strings.Contains(zh, "已满 3 天") || !strings.Contains(zh, "不足 3 天") {
		t.Fatalf("default ZH missing 3-day wording:\n%s", zh)
	}
	findRule := func(comp Composed, id string) Effective {
		for _, x := range comp.Rules {
			if x.ID == id {
				return x
			}
		}
		t.Fatalf("rule %s not found", id)
		return Effective{}
	}
	e := findRule(base, "taskspace-git-sync")
	if !e.Enabled || e.Source != "default" || e.Params["sync_days"] != "3" {
		t.Fatalf("unexpected default effective rule: %+v", e)
	}
	// Project sets interval to 7 days; inherited when personal is unset.
	project := Settings{Rules: map[string]RuleSetting{"taskspace-git-sync": {Params: map[string]string{"sync_days": "7"}}}}
	gotProj := c.Compose(project, Settings{})
	if !strings.Contains(strings.Join(gotProj.Lines.EN, "\n"), "at least 7 days have passed") {
		t.Fatalf("project baseline failed:\n%s", strings.Join(gotProj.Lines.EN, "\n"))
	}
	if e = findRule(gotProj, "taskspace-git-sync"); e.Source != "project" || e.Params["sync_days"] != "7" {
		t.Fatalf("expected project source: %+v", e)
	}
	// Personal overrides project's 7 days with 5 days (default -> project -> personal).
	personal := Settings{Rules: map[string]RuleSetting{"taskspace-git-sync": {Params: map[string]string{"sync_days": "5"}}}}
	got := c.Compose(project, personal)
	if got.Version == base.Version || got.Version == gotProj.Version {
		t.Fatal("version did not change on personal interval override")
	}
	if !strings.Contains(strings.Join(got.Lines.EN, "\n"), "at least 5 days have passed") {
		t.Fatalf("personal interval override failed:\n%s", strings.Join(got.Lines.EN, "\n"))
	}
	if !strings.Contains(strings.Join(got.Lines.ZH, "\n"), "已满 5 天") {
		t.Fatalf("personal ZH interval override failed:\n%s", strings.Join(got.Lines.ZH, "\n"))
	}
	if e = findRule(got, "taskspace-git-sync"); e.Source != "personal" || e.Params["sync_days"] != "5" {
		t.Fatalf("expected personal source: %+v", e)
	}
	// Project turns it off (personal unset) -> explicit off_text with source "project" (not "both").
	projOff := Settings{Rules: map[string]RuleSetting{"taskspace-git-sync": {Enabled: on(false)}}}
	gotOff := c.Compose(projOff, Settings{})
	enOff := strings.Join(gotOff.Lines.EN, "\n")
	zhOff := strings.Join(gotOff.Lines.ZH, "\n")
	if !strings.Contains(enOff, "Do not commit or push task-space Git repositories on a periodic schedule") {
		t.Fatalf("expected off_text in EN:\n%s", enOff)
	}
	if !strings.Contains(zhOff, "不要按定期策略自动提交或推送任务空间 Git 仓库") {
		t.Fatalf("expected off_text in ZH:\n%s", zhOff)
	}
	if e = findRule(gotOff, "taskspace-git-sync"); e.Source != "project" {
		t.Fatalf("project off_text should report source=project, got %+v", e)
	}
	// Project turns it off, personal only sets sync_days (enabled omitted) -> stays off with source "project".
	gotOffWithPersParam := c.Compose(projOff, personal)
	if e = findRule(gotOffWithPersParam, "taskspace-git-sync"); e.Source != "project" || !strings.Contains(e.Text.EN, "Do not commit or push") {
		t.Fatalf("project off with personal param only should keep project off source: %+v", e)
	}
	// Personal turns it off over project on -> off_text with source "personal".
	persOff := Settings{Rules: map[string]RuleSetting{"taskspace-git-sync": {Enabled: on(false)}}}
	gotPersOff := c.Compose(project, persOff)
	if e = findRule(gotPersOff, "taskspace-git-sync"); e.Source != "personal" || !strings.Contains(e.Text.EN, "Do not commit or push") {
		t.Fatalf("personal off_text should report source=personal, got %+v", e)
	}
	// Personal re-enables over project off -> on-text with source "personal".
	persOn := Settings{Rules: map[string]RuleSetting{"taskspace-git-sync": {Enabled: on(true), Params: map[string]string{"sync_days": "2"}}}}
	gotPersOn := c.Compose(projOff, persOn)
	if e = findRule(gotPersOn, "taskspace-git-sync"); e.Source != "personal" || !strings.Contains(e.Text.EN, "at least 2 days") {
		t.Fatalf("personal re-enable should override project off: %+v", e)
	}
	// Both scopes accept valid settings and reject invalid params.
	for _, scope := range []string{"project", "personal"} {
		if err := c.Validate(scope, project); err != nil {
			t.Fatalf("%s: %v", scope, err)
		}
	}
	for _, bad := range []map[string]string{{"sync_days": "3\n7"}, {"sync_days": "12345678901234567"}} {
		if err := c.Validate("project", Settings{Rules: map[string]RuleSetting{"taskspace-git-sync": {Params: bad}}}); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestPlainAcceptanceSummaryRule(t *testing.T) {
	c := mustCatalog(t)
	base := c.Compose(Settings{}, Settings{})
	en := strings.Join(base.Lines.EN, "\n")
	zh := strings.Join(base.Lines.ZH, "\n")
	for _, want := range []string{
		"P8. Plain-language acceptance summaries:",
		"plain-language summary",
		"straightforward, everyday wording",
		"self-invented abbreviations",
		"spell out its full name",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("default EN missing %q in\n%s", want, en)
		}
	}
	for _, want := range []string{
		"P8. 验收时使用白话总结与朴实标题：",
		"白话总结",
		"朴实自然的日常文字",
		"减少自行编造的缩写",
		"括号写出全称",
	} {
		if !strings.Contains(zh, want) {
			t.Fatalf("default ZH missing %q in\n%s", want, zh)
		}
	}
	findRule := func(comp Composed) Effective {
		for _, x := range comp.Rules {
			if x.ID == "plain-acceptance-summary" {
				return x
			}
		}
		t.Fatal("plain-acceptance-summary not found")
		return Effective{}
	}
	e := findRule(base)
	if !e.Enabled || e.Source != "default" || e.Scope != "both" || e.Marker != "P8" {
		t.Fatalf("unexpected default effective rule: %+v", e)
	}
	// Turning it off at project scope switches to explicit off_text with source=project and changes version.
	off := Settings{Rules: map[string]RuleSetting{"plain-acceptance-summary": {Enabled: on(false)}}}
	gotOff := c.Compose(off, Settings{})
	if gotOff.Version == base.Version {
		t.Fatal("version did not change when disabling plain-acceptance-summary")
	}
	enOff := strings.Join(gotOff.Lines.EN, "\n")
	zhOff := strings.Join(gotOff.Lines.ZH, "\n")
	if !strings.Contains(enOff, "concise technical wording and domain abbreviations are fine") {
		t.Fatalf("expected off_text in EN:\n%s", enOff)
	}
	if !strings.Contains(zhOff, "简洁的技术表述和领域缩写") {
		t.Fatalf("expected off_text in ZH:\n%s", zhOff)
	}
	if e = findRule(gotOff); e.Source != "project" {
		t.Fatalf("project off source: want project, got %q", e.Source)
	}
	// Personal can override project's off back to on, or turn off the default on.
	onSetting := Settings{Rules: map[string]RuleSetting{"plain-acceptance-summary": {Enabled: on(true)}}}
	gotPersOn := c.Compose(off, onSetting)
	if e = findRule(gotPersOn); e.Source != "personal" || !strings.Contains(e.Text.EN, "Plain-language acceptance summaries:") {
		t.Fatalf("personal re-enable over project off failed: %+v", e)
	}
	gotPersOff := c.Compose(Settings{}, off)
	if e = findRule(gotPersOff); e.Source != "personal" || !strings.Contains(e.Text.EN, "concise technical wording") {
		t.Fatalf("personal off over default failed: %+v", e)
	}
	// Unified scope: accepted in both project and personal scopes (D-0683).
	for _, scope := range []string{"project", "personal"} {
		if err := c.Validate(scope, off); err != nil {
			t.Fatalf("%s scope rejected valid setting: %v", scope, err)
		}
	}
}

func TestExternalQueuePreferenceRule(t *testing.T) {
	c, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	base := c.Compose(Settings{}, Settings{})
	if len(base.Lines.EN) != len(base.Lines.ZH) {
		t.Fatalf("EN/ZH line count mismatch: %d vs %d", len(base.Lines.EN), len(base.Lines.ZH))
	}
	en := strings.Join(base.Lines.EN, "\n")
	zh := strings.Join(base.Lines.ZH, "\n")
	for _, want := range []string{
		"P9. External queue for third-party jobs:",
		"ark_queue_watch_external",
		"timeout_minutes: 0",
		"enable_callback: true",
		"cbsec_*",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("default EN missing %q in\n%s", want, en)
		}
	}
	for _, want := range []string{
		"P9. 第三方任务优先走 ARK 外部队列：",
		"ark_queue_watch_external",
		"timeout_minutes: 0",
		"enable_callback: true",
		"cbsec_*",
	} {
		if !strings.Contains(zh, want) {
			t.Fatalf("default ZH missing %q in\n%s", want, zh)
		}
	}
	findRule := func(comp Composed) Effective {
		for _, x := range comp.Rules {
			if x.ID == "external-queue" {
				return x
			}
		}
		t.Fatal("external-queue not found")
		return Effective{}
	}
	e := findRule(base)
	if !e.Enabled || e.Source != "default" || e.Scope != "both" || e.Marker != "P9" {
		t.Fatalf("unexpected default effective rule: %+v", e)
	}
	off := Settings{Rules: map[string]RuleSetting{"external-queue": {Enabled: on(false)}}}
	gotOff := c.Compose(off, Settings{})
	if gotOff.Version == base.Version {
		t.Fatal("version did not change when disabling external-queue")
	}
	if e = findRule(gotOff); e.Source != "project" || !strings.Contains(e.Text.EN, "without registering them in ARK's external queue") {
		t.Fatalf("project off failed: %+v", e)
	}
	onSetting := Settings{Rules: map[string]RuleSetting{"external-queue": {Enabled: on(true)}}}
	gotPersOn := c.Compose(off, onSetting)
	if e = findRule(gotPersOn); e.Source != "personal" || !strings.Contains(e.Text.EN, "ark_queue_watch_external") {
		t.Fatalf("personal re-enable over project off failed: %+v", e)
	}
	for _, scope := range []string{"project", "personal"} {
		if err := c.Validate(scope, off); err != nil {
			t.Fatalf("%s scope rejected valid external-queue setting: %v", scope, err)
		}
	}
}

func TestUnifiedInheritanceOrderAndOffTextDefaultSource(t *testing.T) {
	// Synthetic catalog to also verify default-off rule with off_text keeps source="default".
	cat := &Catalog{
		Version: 1,
		Header:  Text{EN: "H {{version}}", ZH: "头 {{version}}"},
		Footer:  Text{EN: "F", ZH: "尾"},
		Rules: []Rule{
			{
				ID:      "opt-off-default",
				Kind:    "preference",
				Scope:   "both",
				Order:   10,
				Default: false,
				Title:   Text{EN: "Opt", ZH: "选项"},
				Text:    Text{EN: "ON", ZH: "开"},
				OffText: &Text{EN: "OFF", ZH: "关"},
			},
		},
	}
	gotDefault := cat.Compose(Settings{}, Settings{})
	if gotDefault.Rules[0].Source != "default" || gotDefault.Rules[0].Text.EN != "OFF" {
		t.Fatalf("default-off off_text should keep source=default: %+v", gotDefault.Rules[0])
	}
	projOn := Settings{Rules: map[string]RuleSetting{"opt-off-default": {Enabled: on(true)}}}
	gotProj := cat.Compose(projOn, Settings{})
	if gotProj.Rules[0].Source != "project" || gotProj.Rules[0].Text.EN != "ON" {
		t.Fatalf("project override failed: %+v", gotProj.Rules[0])
	}
	persOff := Settings{Rules: map[string]RuleSetting{"opt-off-default": {Enabled: on(false)}}}
	gotPers := cat.Compose(projOn, persOff)
	if gotPers.Rules[0].Source != "personal" || gotPers.Rules[0].Text.EN != "OFF" {
		t.Fatalf("personal override off failed: %+v", gotPers.Rules[0])
	}
	// Empty RuleSetting in personal does not clobber project source.
	emptyPers := Settings{Rules: map[string]RuleSetting{"opt-off-default": {}}}
	gotEmpty := cat.Compose(projOn, emptyPers)
	if gotEmpty.Rules[0].Source != "project" || gotEmpty.Rules[0].Text.EN != "ON" {
		t.Fatalf("empty personal entry should not override project source: %+v", gotEmpty.Rules[0])
	}
}

func TestPreferenceCategoriesAndVersionUnchanged(t *testing.T) {
	c := mustCatalog(t)
	valid := map[string]bool{
		"workflow":    true,
		"records":     true,
		"engineering": true,
		"compute":     true,
	}
	prefCount := 0
	for _, r := range c.Rules {
		if r.Kind != "preference" {
			continue
		}
		prefCount++
		if !valid[r.Category] {
			t.Fatalf("%s: invalid or missing category %q", r.ID, r.Category)
		}
	}
	if prefCount != 17 {
		t.Fatalf("expected 17 preference rules, got %d", prefCount)
	}
	// Adding category metadata must not alter the composed version hash.
	got := c.Compose(Settings{}, Settings{})
	if got.Version != "r-80b8fea5" {
		t.Fatalf("composed version changed: want r-80b8fea5, got %s", got.Version)
	}
}

func TestCustomTitleAndCategory(t *testing.T) {
	c := mustCatalog(t)
	for _, cat := range []string{"", "workflow", "records", "engineering", "compute", "custom", "other"} {
		s := Settings{Custom: []Custom{{
			ID:       "custom-1",
			Enabled:  true,
			Title:    Text{EN: "Chart labels", ZH: "图表标注"},
			Category: cat,
			Text:     Text{EN: "Use Chinese labels.", ZH: "优先使用中文图表标注。"},
		}}}
		if err := c.Validate("personal", s); err != nil {
			t.Fatalf("category %q rejected: %v", cat, err)
		}
		if err := c.Validate("project", s); err != nil {
			t.Fatalf("project category %q rejected: %v", cat, err)
		}
	}

	tooLong := strings.Repeat("甲", 81)
	bad := []Custom{
		{ID: "t-long-zh", Title: Text{ZH: tooLong}, Text: Text{ZH: "内容"}},
		{ID: "t-long-en", Title: Text{EN: strings.Repeat("a", 81)}, Text: Text{EN: "body"}},
		{ID: "t-nl-zh", Title: Text{ZH: "标题\n换行"}, Text: Text{ZH: "内容"}},
		{ID: "t-cr-en", Title: Text{EN: "Title\rbreak"}, Text: Text{EN: "body"}},
		{ID: "bad-cat", Category: "invalid", Text: Text{EN: "body"}},
	}
	for _, cu := range bad {
		if err := c.Validate("personal", Settings{Custom: []Custom{cu}}); err == nil {
			t.Fatalf("expected custom rule %q to fail validation", cu.ID)
		}
	}

	// Compose passes non-empty Title through with EN/ZH fallback and keeps ID fallback when empty.
	proj := Settings{Custom: []Custom{
		{ID: "proj-zh", Enabled: true, Title: Text{ZH: "仅中文标题"}, Category: "records", Text: Text{ZH: "中文规则"}},
		{ID: "proj-empty", Enabled: true, Text: Text{EN: "Legacy rule"}},
	}}
	pers := Settings{Custom: []Custom{
		{ID: "pers-en", Enabled: true, Title: Text{EN: "English only"}, Category: "custom", Text: Text{EN: "English body"}},
		{ID: "pers-both", Enabled: true, Title: Text{EN: "Both EN", ZH: "双语标题"}, Category: "workflow", Text: Text{EN: "E", ZH: "Z"}},
	}}
	comp := c.Compose(proj, pers)
	byID := map[string]Effective{}
	for _, r := range comp.Rules {
		byID[r.ID] = r
	}
	if byID["project:proj-zh"].Title != (Text{EN: "仅中文标题", ZH: "仅中文标题"}) {
		t.Fatalf("proj-zh title fallback failed: %+v", byID["project:proj-zh"].Title)
	}
	if byID["project:proj-empty"].Title != (Text{EN: "proj-empty", ZH: "proj-empty"}) {
		t.Fatalf("proj-empty title should fall back to id: %+v", byID["project:proj-empty"].Title)
	}
	if byID["personal:pers-en"].Title != (Text{EN: "English only", ZH: "English only"}) {
		t.Fatalf("pers-en title fallback failed: %+v", byID["personal:pers-en"].Title)
	}
	if byID["personal:pers-both"].Title != (Text{EN: "Both EN", ZH: "双语标题"}) {
		t.Fatalf("pers-both title mismatch: %+v", byID["personal:pers-both"].Title)
	}

	// Default composition version hash remains completely unchanged.
	if def := c.Compose(Settings{}, Settings{}); def.Version != "r-80b8fea5" {
		t.Fatalf("default version changed: want r-80b8fea5, got %s", def.Version)
	}
}
