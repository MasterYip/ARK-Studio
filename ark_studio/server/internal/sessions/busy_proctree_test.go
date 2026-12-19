// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestBusyProctreeWindowsTreeSimulation(t *testing.T) {
	byPID := map[int]procNode{
		0:    {pid: 0, ppid: 0, comm: "[System Process]", alive: true},
		1000: {pid: 1000, ppid: 500, comm: "claude.exe", cmdline: `"C:\work\.local\bin\claude.exe" --input-format stream-json`, alive: true},
		// Windows OS sidecar console host attached to root session -> plumbing
		1001: {pid: 1001, ppid: 1000, comm: "conhost.exe", cmdline: `\??\C:\WINDOWS\system32\conhost.exe 0x4`, alive: true},
		// Quoted Windows path ark-server session-relay / mcp -> plumbing
		1002: {pid: 1002, ppid: 1000, comm: "ark-server.exe", cmdline: `"C:\Program Files\ARK Studio\ark-server.exe" mcp`, alive: true},
		// Node running Claude Code CLI via Windows backslash path -> plumbing
		1003: {pid: 1003, ppid: 1000, comm: "node.exe", cmdline: `node.exe C:\work\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\cli.js`, alive: true},
		// Wrapper cmd.exe around plumbing MCP + sidecar conhost.exe -> all dropped
		1010: {pid: 1010, ppid: 1000, comm: "cmd.exe", cmdline: `cmd.exe /d /s /c "C:\Tools\ark-server.exe" mcp`, alive: true},
		1011: {pid: 1011, ppid: 1010, comm: "conhost.exe", cmdline: `conhost.exe 0x4`, alive: true},
		1012: {pid: 1012, ppid: 1010, comm: "ark-server.exe", cmdline: `"C:\Tools\ark-server.exe" mcp`, alive: true},
		// Nested wrapper cmd.exe -> powershell.exe -> python.exe train.py -> only python.exe kept
		1020: {pid: 1020, ppid: 1000, comm: "cmd.exe", cmdline: `cmd.exe /c powershell.exe -Command "python.exe train.py"`, alive: true, elapsedSecs: 15},
		1021: {pid: 1021, ppid: 1020, comm: "powershell.exe", cmdline: `powershell.exe -Command "python.exe train.py"`, alive: true, elapsedSecs: 14},
		1022: {pid: 1022, ppid: 1021, comm: "python.exe", cmdline: `python.exe train.py --epochs 5`, alive: true, elapsedSecs: 13},
		1023: {pid: 1023, ppid: 1021, comm: "OpenConsole.exe", cmdline: `OpenConsole.exe`, alive: true},
		// PowerShell running built-in Start-Sleep with only a conhost.exe sidecar -> powershell.exe MUST be kept
		1030: {pid: 1030, ppid: 1000, comm: "powershell.exe", cmdline: `powershell.exe -NoProfile -Command "Start-Sleep 60"`, alive: true, elapsedSecs: 8},
		1031: {pid: 1031, ppid: 1030, comm: "conhost.exe", cmdline: `conhost.exe 0x4`, alive: true},
		// Unrelated process outside root tree
		2000: {pid: 2000, ppid: 500, comm: "python.exe", cmdline: `python.exe unrelated.py`, alive: true},
	}

	snap := buildProctreeSnapshot(1000, byPID, nil)
	if !snap.Supported {
		t.Fatal("expected Supported=true")
	}
	if len(snap.Procs) != 2 {
		t.Fatalf("expected 2 real Windows background processes, got %d: %+v", len(snap.Procs), snap.Procs)
	}
	if snap.Procs[0].PID != 1022 || !strings.Contains(snap.Procs[0].Command, "train.py") || snap.Procs[0].ElapsedSeconds != 13 {
		t.Errorf("proc[0] = %+v, want PID=1022 python.exe train.py elapsed=13", snap.Procs[0])
	}
	if snap.Procs[1].PID != 1030 || !strings.Contains(snap.Procs[1].Command, "Start-Sleep") || snap.Procs[1].ElapsedSeconds != 8 {
		t.Errorf("proc[1] = %+v, want PID=1030 powershell.exe Start-Sleep elapsed=8", snap.Procs[1])
	}
}

func TestBusyProctreeDarwinTreeSimulation(t *testing.T) {
	byPID := map[int]procNode{
		3000: {pid: 3000, ppid: 1, pgrp: 3000, comm: "claude", alive: true},
		// Zombie process -> ignored
		3001: {pid: 3001, ppid: 3000, pgrp: 3000, comm: "sleep", alive: false},
		// Wrapper zsh around gopls -> dropped
		3002: {pid: 3002, ppid: 3000, pgrp: 3000, comm: "zsh", alive: true},
		3003: {pid: 3003, ppid: 3002, pgrp: 3000, comm: "gopls", alive: true},
		// Wrapper zsh around real python3 job -> deduplicated to python3
		3010: {pid: 3010, ppid: 3000, pgrp: 3000, comm: "zsh", alive: true, elapsedSecs: 25},
		3011: {pid: 3011, ppid: 3010, pgrp: 3000, comm: "python3", alive: true, elapsedSecs: 24},
		// Reparented child (ppid=1) still in rootPID's dedicated process group -> captured
		3020: {pid: 3020, ppid: 1, pgrp: 3000, comm: "node", alive: true, elapsedSecs: 10},
		// Unrelated process in another pgrp
		4000: {pid: 4000, ppid: 1, pgrp: 4000, comm: "python3", alive: true},
	}
	cmdlines := map[int]string{
		3002: "/bin/zsh -c gopls serve",
		3003: "/opt/homebrew/bin/gopls serve",
		3010: "/bin/zsh -c python3 train.py",
		3011: "/opt/homebrew/bin/python3 train.py --mps",
		3020: "/opt/homebrew/bin/node scripts/dev-server.js",
	}

	snap := buildProctreeSnapshot(3000, byPID, func(pid int) string { return cmdlines[pid] })
	if !snap.Supported {
		t.Fatal("expected Supported=true")
	}
	if len(snap.Procs) != 2 {
		t.Fatalf("expected 2 real macOS background processes, got %d: %+v", len(snap.Procs), snap.Procs)
	}
	if snap.Procs[0].PID != 3011 || !strings.Contains(snap.Procs[0].Command, "train.py --mps") || snap.Procs[0].ElapsedSeconds != 24 {
		t.Errorf("proc[0] = %+v, want PID=3011 python3 train.py --mps elapsed=24", snap.Procs[0])
	}
	if snap.Procs[1].PID != 3020 || !strings.Contains(snap.Procs[1].Command, "dev-server.js") {
		t.Errorf("proc[1] = %+v, want PID=3020 node dev-server.js", snap.Procs[1])
	}
}

func TestParseDarwinProcArgs2(t *testing.T) {
	buildRaw := func(argc int32, execPath string, padZeros int, argv []string, envp []string) []byte {
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.LittleEndian, argc)
		buf.WriteString(execPath)
		buf.WriteByte(0)
		for i := 0; i < padZeros; i++ {
			buf.WriteByte(0)
		}
		for _, a := range argv {
			buf.WriteString(a)
			buf.WriteByte(0)
		}
		for _, e := range envp {
			buf.WriteString(e)
			buf.WriteByte(0)
		}
		return buf.Bytes()
	}

	// 1. Standard layout: stops strictly at argc so envp secrets are never leaked.
	raw := buildRaw(3, "/opt/homebrew/bin/python3", 4,
		[]string{"python3", "train.py", "--epochs=10"},
		[]string{"ARK_TOKEN=secret_value_must_not_appear", "PATH=/usr/bin"},
	)
	got := parseDarwinProcArgs2(raw)
	if got != "python3 train.py --epochs=10" {
		t.Fatalf("parseDarwinProcArgs2 = %q, want %q", got, "python3 train.py --epochs=10")
	}
	if strings.Contains(got, "secret_value") {
		t.Fatalf("parseDarwinProcArgs2 leaked envp: %q", got)
	}

	// 2. Empty arg inside argc still counts toward argc and never bleeds into envp.
	rawEmptyArg := buildRaw(3, "/bin/sh", 2,
		[]string{"sh", "-c", ""},
		[]string{"SECRET=do_not_leak"},
	)
	if got := parseDarwinProcArgs2(rawEmptyArg); got != "sh -c" {
		t.Fatalf("empty arg inside argc: got %q, want %q", got, "sh -c")
	}

	// 3. argc=0 falls back to exec_path.
	rawZero := buildRaw(0, "/usr/local/bin/worker", 2, nil, []string{"SECRET=1"})
	if got := parseDarwinProcArgs2(rawZero); got != "/usr/local/bin/worker" {
		t.Fatalf("argc=0 fallback: got %q, want %q", got, "/usr/local/bin/worker")
	}

	// 4. Truncated/empty buffer returns empty without panicking.
	if got := parseDarwinProcArgs2(nil); got != "" {
		t.Fatalf("nil raw: got %q", got)
	}
	if got := parseDarwinProcArgs2([]byte{1, 2}); got != "" {
		t.Fatalf("short raw: got %q", got)
	}
}

func TestBusyProctreeCodexCodeModeHostIsPlumbing(t *testing.T) {
	const codexBin = "/home/u/.local/lib/node_modules/@openai/codex/node_modules/@openai/codex-linux-x64/vendor/x86_64-unknown-linux-musl/bin/"
	byPID := map[int]procNode{
		4000: {pid: 4000, ppid: 1, pgrp: 4000, comm: "node", cmdline: "node /home/u/.local/bin/codex exec --json", alive: true},
		4001: {pid: 4001, ppid: 4000, pgrp: 4000, comm: "codex", cmdline: codexBin + "codex exec --json", alive: true},
		4002: {pid: 4002, ppid: 4001, pgrp: 4000, comm: "ark-server", cmdline: "/home/u/.local/bin/ark-server mcp", alive: true},
		// Linux truncates comm to 15 bytes: codex-code-mode-host -> codex-code-mode.
		4003: {pid: 4003, ppid: 4001, pgrp: 4000, comm: "codex-code-mode", cmdline: codexBin + "codex-code-mode-host --listen grpc+stdio://", alive: true},
	}
	snap := buildProctreeSnapshot(4000, byPID, nil)
	if !snap.Supported {
		t.Fatal("expected Supported=true")
	}
	if len(snap.Procs) != 0 {
		t.Fatalf("idle Codex tree: expected no background processes, got %+v", snap.Procs)
	}

	byPID[4010] = procNode{pid: 4010, ppid: 4001, pgrp: 4000, comm: "python3", cmdline: "python3 train.py", alive: true, elapsedSecs: 30}
	snap = buildProctreeSnapshot(4000, byPID, nil)
	if len(snap.Procs) != 1 || snap.Procs[0].PID != 4010 {
		t.Fatalf("expected only the training process, got %+v", snap.Procs)
	}

	for _, comm := range []string{"codex-code-mode", "codex-code-mode-host", "codex-code-mode-host.exe"} {
		if !isPlumbingProcess(comm, "") {
			t.Errorf("isPlumbingProcess(%q) = false, want true", comm)
		}
	}
}
