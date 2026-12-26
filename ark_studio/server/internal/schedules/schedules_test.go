// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package schedules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestSpecCheckAndNext(t *testing.T) {
	bad := []Spec{{Kind: "monthly"}, {Kind: "daily", At: "25:00"}, {Kind: "daily", At: "7:00"}, {Kind: "weekly", At: "07:00", Weekday: 7},
		{Kind: "hours", Every: 0}, {Kind: "hours", Every: 200}, {Kind: "daily", At: "07:00", TZOffset: 15 * 60}}
	for _, s := range bad {
		if s.Check() == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	// Daily 07:00 in UTC+8 is 23:00 UTC the day before.
	daily := Spec{Kind: "daily", At: "07:00", TZOffset: 480}
	if got := daily.Next(at("2026-11-26T08:00:00Z")); !got.Equal(at("2026-11-26T23:00:00Z")) {
		t.Errorf("daily next = %v", got)
	}
	if got := daily.Next(at("2026-11-26T22:59:00Z")); !got.Equal(at("2026-11-26T23:00:00Z")) {
		t.Errorf("daily just before = %v", got)
	}
	if got := daily.Next(at("2026-11-26T23:00:00Z")); !got.Equal(at("2026-11-27T23:00:00Z")) {
		t.Errorf("daily at the time is the next day: %v", got)
	}
	// Weekly Monday 08:00 UTC; 2026-11-26 is a Thursday.
	weekly := Spec{Kind: "weekly", At: "08:00", Weekday: 1}
	if got := weekly.Next(at("2026-11-26T10:00:00Z")); !got.Equal(at("2026-11-30T08:00:00Z")) {
		t.Errorf("weekly next = %v", got)
	}
	hours := Spec{Kind: "hours", Every: 6}
	if got := hours.Next(at("2026-11-26T10:00:00Z")); !got.Equal(at("2026-11-26T16:00:00Z")) {
		t.Errorf("hours next = %v", got)
	}
}

// A server down for three days runs a daily task once, then waits for the
// next day.
func TestDueRunsMissedTaskOnce(t *testing.T) {
	task := Task{ID: "st_1", Enabled: true, Spec: Spec{Kind: "daily", At: "07:00"}, CreatedAt: "2026-11-20T00:00:00Z"}
	st := State{LastRunAt: "2026-11-22T07:00:05Z"}
	now := at("2026-11-26T09:00:00Z")
	if due, _ := Due(task, st, now); !due {
		t.Fatal("missed task is not due")
	}
	st.LastRunAt = now.Format(time.RFC3339)
	due, next := Due(task, st, now.Add(time.Minute))
	if due || !next.Equal(at("2026-11-27T07:00:00Z")) {
		t.Fatalf("after the catch-up run: due %v next %v", due, next)
	}
	// Disabled or running: not due.
	task.Enabled = false
	if due, _ := Due(task, State{}, now); due {
		t.Fatal("disabled task due")
	}
	task.Enabled = true
	if due, _ := Due(task, State{LastRunAt: "2026-11-22T07:00:05Z", RunningFrom: now.Add(-time.Minute).Format(time.RFC3339)}, now); due {
		t.Fatal("running task due again")
	}
}

func TestBeginNeverOverlaps(t *testing.T) {
	dir := t.TempDir()
	task := Task{ID: "st_1", Name: "x"}
	now := at("2026-11-26T09:00:00Z")
	var wg sync.WaitGroup
	var mu sync.Mutex
	started := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok, err := Begin(dir, task, Run{ID: "sr_" + string(rune('a'+i)), Task: task.ID}, now)
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				started++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if started != 1 {
		t.Fatalf("%d runs started at once", started)
	}
	f, _ := Load(dir)
	run := f.Runs[0]
	run.Status = "ok"
	if err := Finish(dir, run, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Begin(dir, task, Run{ID: "sr_z", Task: task.ID}, now.Add(2*time.Minute)); !ok {
		t.Fatal("cannot start after the run finished")
	}
}

// A run left "running" by a stopped server is closed as failed on start,
// and the task can run again.
func TestRecoverStale(t *testing.T) {
	dir := t.TempDir()
	task := Task{ID: "st_1", Name: "x", Enabled: true, Spec: Spec{Kind: "hours", Every: 1}, CreatedAt: "2026-11-26T00:00:00Z"}
	start := at("2026-11-26T09:00:00Z")
	if err := Update(dir, func(f *File) error { f.Tasks = append(f.Tasks, task); return nil }); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Begin(dir, task, Run{ID: "sr_a", Task: task.ID, StartedAt: start.Format(time.RFC3339)}, start); !ok {
		t.Fatal("begin")
	}
	later := start.Add(2 * time.Hour)
	if err := RecoverStale(dir, later); err != nil {
		t.Fatal(err)
	}
	f, _ := Load(dir)
	if f.Runs[0].Status != "failed" || f.State[task.ID].RunningFrom != "" {
		t.Fatalf("stale run: %+v %+v", f.Runs[0], f.State[task.ID])
	}
	if due, _ := Due(task, f.State[task.ID], later); !due {
		t.Fatal("not due after recovery")
	}
}

func TestNormalizeCaps(t *testing.T) {
	task := Task{Name: " x ", Prompt: "p", Spec: Spec{Kind: "hours", Every: 2}, MaxSteps: 999, MaxWrites: 9999, MaxTokens: 10_000_000}
	if err := Normalize(&task); err != nil {
		t.Fatal(err)
	}
	if task.Name != "x" || task.Mode != "suggest" || task.MaxSteps != MaxSteps || task.MaxWrites != MaxWrites || task.MaxTokens != MaxTokens {
		t.Fatalf("normalized: %+v", task)
	}
	for _, bad := range []Task{
		{Prompt: "p", Spec: task.Spec},
		{Name: "n", Spec: task.Spec},
		{Name: "n", Prompt: "p", Mode: "auto", Spec: task.Spec},
		{Name: "n", Prompt: "p", Spec: task.Spec, MaxSteps: -1},
		{Name: "n", Prompt: "p", Spec: task.Spec, MaxWrites: -1},
		{Name: "n", Prompt: "p", Spec: task.Spec, MaxTokens: -1},
	} {
		if Normalize(&bad) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for _, tpl := range Templates {
		tt := Task{Name: tpl.Name, Prompt: tpl.Prompt, Spec: tpl.Spec, Mode: tpl.Mode}
		if err := Normalize(&tt); err != nil {
			t.Errorf("template %s: %v", tpl.ID, err)
		}
	}
}

func TestNormalizeLeavesZeroTokensUnlimited(t *testing.T) {
	task := Task{Name: "roadmap", Prompt: "p", Spec: Spec{Kind: "hours", Every: 2}}
	if err := Normalize(&task); err != nil {
		t.Fatal(err)
	}
	if task.MaxSteps != 0 || task.MaxWrites != 0 || task.MaxTokens != 0 {
		t.Fatalf("default limits = (steps=%d, writes=%d, tokens=%d), want all unlimited (0)", task.MaxSteps, task.MaxWrites, task.MaxTokens)
	}
	explicit := task
	explicit.MaxSteps = 12
	explicit.MaxWrites = 30
	explicit.MaxTokens = 2_000_000
	if err := Normalize(&explicit); err != nil {
		t.Fatal(err)
	}
	if explicit.MaxSteps != 12 || explicit.MaxWrites != 30 || explicit.MaxTokens != 2_000_000 {
		t.Fatalf("explicit positive limits altered: %+v", explicit)
	}
	negative := task
	negative.MaxTokens = -1
	if err := Normalize(&negative); err == nil {
		t.Fatalf("negative token limit should fail closed, got nil error (%+v)", negative)
	}
}

func TestOnlyOneRoadmapTemplate(t *testing.T) {
	tpl, ok := TemplateByID(RoadmapTemplate)
	if !ok || !tpl.Builtin {
		t.Fatalf("roadmap template = (%+v, %v), want builtin template", tpl, ok)
	}
	if _, dup := TemplateByID(LineRoadmapTemplate); dup {
		t.Fatal("duplicate line-roadmaps template should not be listed in Templates")
	}
	builtins := 0
	for _, candidate := range Templates {
		if candidate.Builtin {
			builtins++
		}
	}
	if builtins != 1 {
		t.Fatalf("builtin template count = %d, want 1", builtins)
	}
}

func TestRoadmapTemplatePromptStyle(t *testing.T) {
	tpl, ok := TemplateByID(RoadmapTemplate)
	if !ok {
		t.Fatal("roadmap template missing")
	}
	if got := len([]rune(legacyRoadmapPrompt)); got != 567 {
		t.Fatalf("legacy roadmap prompt length = %d, want 567", got)
	}
	if tpl.Prompt == legacyRoadmapPrompt || tpl.Prompt == "" {
		t.Fatal("roadmap template prompt was not updated")
	}
	for _, want := range []string{
		"用语", "语言平实", "晦涩行话", "自行编造的缩写",
		"专有名词", "通用领域术语", "DAgger", "BC", "PPO",
		"第一次出现时", "全称", "标题", "说明", "总结",
		"merge", "合流", "branch_purpose", "研究目的", "支线",
		"缩并", "严禁为了压点数而直接删除", "sqrt", "linear",
	} {
		if !strings.Contains(tpl.Prompt, want) {
			t.Errorf("roadmap prompt missing %q", want)
		}
	}
	if strings.Contains(strings.ToLower(tpl.Prompt), "git") {
		t.Errorf("roadmap prompt must stay in plain research wording without git jargon")
	}
	if err := Normalize(&Task{Name: tpl.Name, Prompt: tpl.Prompt, Spec: tpl.Spec, Mode: tpl.Mode}); err != nil {
		t.Fatalf("roadmap template prompt invalid: %v", err)
	}
}

func writeScheduleFile(t *testing.T, dir string, f *File) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return raw
}

// Saved roadmap tasks still on the old default prompt are upgraded on Load
// (and persisted), while customized prompts and other templates stay intact.
func TestRoadmapPromptMigrationOnLoad(t *testing.T) {
	tpl, _ := TemplateByID(RoadmapTemplate)
	dir := t.TempDir()
	base := Task{
		Name: tpl.Name, Template: RoadmapTemplate, Spec: tpl.Spec, Mode: "suggest",
		Owner: "owner", CreatedAt: "2026-12-01T00:00:00Z", UpdatedAt: "2026-12-01T00:00:00Z",
	}
	oldTask := base
	oldTask.ID, oldTask.Prompt = "st_old", legacyRoadmapPrompt
	customTask := base
	customTask.ID, customTask.Prompt = "st_custom", legacyRoadmapPrompt+"\n自定义补充"
	otherTask := base
	otherTask.ID, otherTask.Template, otherTask.Prompt = "st_other", "branch-tags", legacyRoadmapPrompt
	writeScheduleFile(t, dir, &File{
		Tasks: []Task{oldTask, customTask, otherTask},
		State: map[string]State{"st_old": {LastStatus: "ok", LastRunID: "sr_1"}},
		Runs:  []Run{{ID: "sr_1", Task: "st_old", Status: "ok"}},
	})

	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Tasks[0].Prompt; got != tpl.Prompt {
		t.Fatalf("old roadmap prompt not migrated on Load: got %d runes, want %d runes", len([]rune(got)), len([]rune(tpl.Prompt)))
	}
	if f.Tasks[1].Prompt != customTask.Prompt {
		t.Fatal("custom roadmap prompt was modified on Load")
	}
	if f.Tasks[2].Prompt != legacyRoadmapPrompt {
		t.Fatal("non-roadmap task prompt was modified on Load")
	}
	if st := f.State["st_old"]; st.LastStatus != "ok" || st.LastRunID != "sr_1" || len(f.Runs) != 1 {
		t.Fatalf("migration disturbed state/runs: %+v %+v", st, f.Runs)
	}

	// Persisted: the file on disk is migrated and a second Load is a no-op.
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	var disk File
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.Tasks[0].Prompt != tpl.Prompt {
		t.Fatal("migrated prompt was not persisted on Load")
	}
	if disk.Tasks[1].Prompt != customTask.Prompt || disk.Tasks[2].Prompt != legacyRoadmapPrompt {
		t.Fatal("Load persistence changed custom or non-roadmap prompts")
	}
	if _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
	raw2, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw2) != string(raw) {
		t.Fatal("second Load rewrote an already migrated file")
	}
}

// Update (save path) also upgrades a legacy default prompt before writing.
func TestRoadmapPromptMigrationOnUpdate(t *testing.T) {
	tpl, _ := TemplateByID(RoadmapTemplate)
	dir := t.TempDir()
	oldTask := Task{
		ID: "st_old", Name: tpl.Name, Prompt: legacyRoadmapPrompt, Template: RoadmapTemplate,
		Spec: tpl.Spec, Mode: "suggest", Owner: "owner",
	}
	customPrompt := "我的自定义路线图提示词"
	customTask := Task{
		ID: "st_custom", Name: tpl.Name, Prompt: customPrompt, Template: RoadmapTemplate,
		Spec: tpl.Spec, Mode: "suggest", Owner: "owner",
	}
	writeScheduleFile(t, dir, &File{Tasks: []Task{oldTask, customTask}, State: map[string]State{}})

	if err := Update(dir, func(f *File) error { return nil }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	var disk File
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.Tasks[0].Prompt != tpl.Prompt {
		t.Fatal("Update did not migrate the legacy roadmap prompt")
	}
	if disk.Tasks[1].Prompt != customPrompt {
		t.Fatal("Update changed a customized roadmap prompt")
	}
}

func TestRoadmapPromptV2MigrationOnLoad(t *testing.T) {
	tpl, _ := TemplateByID(RoadmapTemplate)
	dir := t.TempDir()
	v2Task := Task{
		ID: "st_v2", Name: tpl.Name, Prompt: legacyRoadmapPromptV2, Template: RoadmapTemplate,
		Spec: tpl.Spec, Mode: "suggest", Owner: "owner",
	}
	writeScheduleFile(t, dir, &File{Tasks: []Task{v2Task}, State: map[string]State{}})
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.Tasks[0].Prompt != tpl.Prompt {
		t.Fatalf("legacyRoadmapPromptV2 was not migrated on Load")
	}
}

func TestRoadmapPromptV3MigrationOnLoad(t *testing.T) {
	tpl, _ := TemplateByID(RoadmapTemplate)
	dir := t.TempDir()
	v3Task := Task{
		ID: "st_v3", Name: tpl.Name, Prompt: legacyRoadmapPromptV3, Template: RoadmapTemplate,
		Spec: tpl.Spec, Mode: "suggest", Owner: "owner",
	}
	customTask := Task{
		ID: "st_custom", Name: tpl.Name, Prompt: legacyRoadmapPromptV3 + "\n自定义", Template: RoadmapTemplate,
		Spec: tpl.Spec, Mode: "suggest", Owner: "owner",
	}
	writeScheduleFile(t, dir, &File{Tasks: []Task{v3Task, customTask}, State: map[string]State{}})
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.Tasks[0].Prompt != tpl.Prompt {
		t.Fatalf("legacyRoadmapPromptV3 was not migrated on Load")
	}
	if f.Tasks[1].Prompt != customTask.Prompt {
		t.Fatalf("customized roadmap prompt was unexpectedly overwritten")
	}
}
