package sessions

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func tool(id, name string, input *pyjson.Object, task *pyjson.Object) *pyjson.Object {
	it := pyjson.NewObject("id", id, "type", "tool", "name", name, "status", "completed", "input", input)
	if task != nil {
		it.Set("task", task)
	}
	return it
}

func TestBusyCountsRunningWorkButNotTheWatcher(t *testing.T) {
	items := []*pyjson.Object{
		tool("a", "Task", pyjson.NewObject("description", "Survey"), pyjson.NewObject("id", "t1", "type", "agent", "status", "running")),
		tool("b", "Task", pyjson.NewObject("description", "Done"), pyjson.NewObject("id", "t2", "type", "agent", "status", "completed")),
		tool("c", "Bash", pyjson.NewObject("command", "npm run build", "run_in_background", true),
			pyjson.NewObject("id", "sh1", "type", "command", "status", "running")),
		tool("d", "Bash", pyjson.NewObject("command", "powershell -File ark-watch.ps1", "run_in_background", true),
			pyjson.NewObject("id", "sh2", "type", "command", "status", "running")),
		tool("e", "Bash", pyjson.NewObject("command", "sleep 600", "run_in_background", true),
			pyjson.NewObject("id", "sh3", "type", "command", "status", "running")),
		tool("f", "KillShell", pyjson.NewObject("shell_id", "sh3"), nil),
		pyjson.NewObject("id", "k1", "type", "task", "task", pyjson.NewObject("id", "t9", "type", "command", "status", "failed")),
	}
	b := busyFromItems(items)
	if b.Subagents != 1 || b.Background != 1 {
		t.Fatalf("busy = %+v, want 1 sub-agent and 1 background task", b)
	}
	if busyFromItems(items[3:4]).Any() {
		t.Fatal("the ARK watcher alone is not background work")
	}
	if !IsWatcher("", "Watch ARK updates (ark-watch.sh)") || IsWatcher("go test ./...") {
		t.Fatal("watcher detection")
	}
}

func TestBusyAndActivityParityAllProviders(t *testing.T) {
	items := []*pyjson.Object{
		// Gemini CLI built-in subagent (tool-only, running)
		pyjson.NewObject("id", "g-1", "type", "tool", "name", "codebase_investigator", "status", "running",
			"input", pyjson.NewObject("objective", "Map auth")),
		// Gemini CLI finished subagent (should be in activityItems, NOT counted as busy)
		pyjson.NewObject("id", "g-2", "type", "tool", "name", "generalist", "status", "ok",
			"input", pyjson.NewObject("prompt", "Refactor")),
		// Gemini CLI background shell command (running)
		pyjson.NewObject("id", "g-3", "type", "tool", "name", "run_shell_command", "status", "ok",
			"input", pyjson.NewObject("command", "npm run dev", "is_background", true)),
		// Gemini CLI foreground shell command with "(none)" Background PIDs -> NOT background
		pyjson.NewObject("id", "g-4", "type", "tool", "name", "run_shell_command", "status", "ok",
			"input", pyjson.NewObject("command", "git status"),
			"output", "Command: git status\nExit Code: 0\nBackground PIDs: (none)"),
		// Antigravity swarm add (active worker) + swarm add (killed worker) + swarm status (ignored)
		pyjson.NewObject("id", "a-1", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "add", "name", "worker-1", "brief", "Verify API")),
		pyjson.NewObject("id", "a-2", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "add", "name", "worker-2", "brief", "Done work")),
		pyjson.NewObject("id", "a-3", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "kill", "name", "worker-2")),
		pyjson.NewObject("id", "a-4", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "status")),
		// Antigravity define_subagent -> NOT a running subagent
		pyjson.NewObject("id", "a-5", "type", "tool", "name", "define_subagent", "status", "ok",
			"input", pyjson.NewObject("Name", "reviewer")),
		// Antigravity run_workflow (running)
		pyjson.NewObject("id", "a-6", "type", "tool", "name", "run_workflow", "status", "running",
			"input", pyjson.NewObject("Description", "Fan out tests")),
		// Antigravity read_file whose contents mention "background task with task id:" -> NEVER false positive!
		pyjson.NewObject("id", "a-7", "type", "tool", "name", "read_file", "status", "ok",
			"input", pyjson.NewObject("Path", "antigravity_tasks.go"),
			"output", `// "Tool is running as a background task with task id: conv/task-14"`),
		// Foreground run_command that printed quoted log line -> NEVER false positive!
		pyjson.NewObject("id", "a-8", "type", "tool", "name", "run_command", "status", "ok",
			"input", pyjson.NewObject("CommandLine", "grep background antigravity_tasks.go"),
			"output", "Command exited with code 0.\nline 12: Tool is running as a background task with task id: x/task-1"),
		// Antigravity schedule (running) -> kept in activityItems AND counted in busy
		pyjson.NewObject("id", "a-9", "type", "tool", "name", "schedule", "status", "ok",
			"input", pyjson.NewObject("DurationSeconds", int64(300), "Prompt", "Check build"),
			"task", pyjson.NewObject("id", "conv/task-9", "type", "command", "background", true, "status", "running")),
	}

	b := busyFromItems(items)
	// Running subagents: g-1 (codebase_investigator), a-1 (swarm worker-1), a-6 (run_workflow) => 3
	// Running background: g-3 (run_shell_command is_background), a-9 (schedule) => 2
	if b.Subagents != 3 || b.NativeSubagents != 3 || b.Background != 2 {
		t.Fatalf("busyFromItems = %+v, want Subagents=3 NativeSubagents=3 Background=2", b)
	}

	act := activityItems(items)
	gotIDs := map[string]bool{}
	for _, raw := range act {
		o := raw.(*pyjson.Object)
		gotIDs[strOr(o.Value("id"))] = true
	}
	for _, want := range []string{"g-1", "g-2", "g-3", "a-1", "a-2", "a-3", "a-6", "a-9"} {
		if !gotIDs[want] {
			t.Errorf("activityItems missing %q; got %v", want, gotIDs)
		}
	}
	for _, drop := range []string{"g-4", "a-4", "a-5", "a-7", "a-8"} {
		if gotIDs[drop] {
			t.Errorf("activityItems should not include %q", drop)
		}
	}
}
