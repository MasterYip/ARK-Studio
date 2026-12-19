// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"sort"
	"strings"

	"arkstudio/go/internal/secretredact"
)

// LiveBgProcess describes a real, currently alive OS child process owned by a
// session (excluding fixed CLI/MCP/LSP/watcher plumbing).
type LiveBgProcess struct {
	PID            int    `json:"pid"`
	PPID           int    `json:"ppid"`
	Command        string `json:"command"`
	ElapsedSeconds int64  `json:"elapsed_seconds,omitempty"`
}

type proctreeSnapshot struct {
	Supported bool
	Procs     []LiveBgProcess
}

type procNode struct {
	pid         int
	ppid        int
	pgrp        int
	comm        string
	cmdline     string
	alive       bool
	elapsedSecs int64
}

var (
	plumbingCmdRe = regexp.MustCompile(`(?i)(?:^|[\s/\\"'])(?:ark[-_ ]?server(?:\.exe)?["']?\s+(?:session-relay|mcp|agent\s+watch)|mcp[-_]?server|modelcontextprotocol|merge[-_]?mcp|typescript-language-server|vscode-.*language-server|lang(?:uage)?[-_]?server|gopls(?:\.exe)?|(?:based)?pyright(?:[-_]langserver)?(?:\.exe)?|rust-analyzer(?:\.exe)?|clangd(?:\.exe)?|jdtls|tsserver|esbuild(?:\.exe)?["']?\s+--service|gitstatusd(?:\.exe)?|crashpad_handler(?:\.exe)?|dsh_stream_bridge\.mjs|chrome_crashpad_handler(?:\.exe)?)(?:[\s"']|$)`)
	// sidecarPlumbingCommNames are OS-injected helper processes (console hosts,
	// crashpad handlers) that attach to arbitrary shells/processes on Windows/macOS
	// without representing a plumbing command wrapped by a shell.
	sidecarPlumbingCommNames = map[string]bool{
		"conhost":                 true,
		"openconsole":             true,
		"crashpad_handler":        true,
		"chrome_crashpad_handler": true,
	}
	plumbingCommNames = map[string]bool{
		"claude":                     true,
		"codex":                      true,
		"codex-code-mode":            true, // Linux /proc comm (15 bytes) of codex-code-mode-host
		"codex-code-mode-host":       true,
		"agy":                        true,
		"antigravity":                true,
		"gemini":                     true,
		"dsh":                        true,
		"opencode":                   true,
		"ark-server":                 true,
		"gopls":                      true,
		"rust-analyzer":              true,
		"clangd":                     true,
		"jdtls":                      true,
		"tsserver":                   true,
		"pyright-langserver":         true,
		"basedpyright-langserver":    true,
		"typescript-language-server": true,
		"gitstatusd":                 true,
		"conhost":                    true,
		"openconsole":                true,
		"crashpad_handler":           true,
		"chrome_crashpad_handler":    true,
	}
	shellCommNames = map[string]bool{
		"sh":         true,
		"bash":       true,
		"zsh":        true,
		"dash":       true,
		"fish":       true,
		"ash":        true,
		"csh":        true,
		"tcsh":       true,
		"ksh":        true,
		"mksh":       true,
		"cmd":        true,
		"powershell": true,
		"pwsh":       true,
		"wsl":        true,
		"git-bash":   true,
	}
	runtimeCommNames = map[string]bool{
		"node":    true,
		"nodejs":  true,
		"bun":     true,
		"deno":    true,
		"python":  true,
		"python3": true,
		"py":      true,
	}
	cliScriptRe = regexp.MustCompile(`(?i)(?:@anthropic-ai[/\\]claude-code|@openai[/\\]codex|@google[/\\]gemini-cli|@deepseek-ai[/\\]dsh|antigravity-cli|claude-code[/\\]bin[/\\]claude|dsh_stream_bridge\.mjs|mcp[-_]?server|language-server)`)
)

func normalizeComm(comm string) string {
	low := strings.ToLower(strings.TrimSpace(comm))
	return strings.TrimSuffix(low, ".exe")
}

func isSidecarPlumbing(comm string) bool {
	return sidecarPlumbingCommNames[normalizeComm(comm)]
}

func isPlumbingProcess(comm, cmdline string) bool {
	if IsWatcher(comm, cmdline) {
		return true
	}
	lowComm := normalizeComm(comm)
	if plumbingCommNames[lowComm] {
		return true
	}
	if plumbingCmdRe.MatchString(cmdline) {
		return true
	}
	if runtimeCommNames[lowComm] && cliScriptRe.MatchString(cmdline) {
		return true
	}
	return false
}

// buildProctreeSnapshot extracts live, non-plumbing background child processes
// owned by rootPID from a platform-collected process table.
func buildProctreeSnapshot(rootPID int, byPID map[int]procNode, readCmdline func(pid int) string) proctreeSnapshot {
	if rootPID <= 0 {
		return proctreeSnapshot{}
	}
	root, ok := byPID[rootPID]
	if !ok || !root.alive {
		return proctreeSnapshot{}
	}
	children := make(map[int][]int, len(byPID))
	for pid, st := range byPID {
		if !st.alive || pid <= 0 || st.ppid == pid {
			continue
		}
		children[st.ppid] = append(children[st.ppid], pid)
	}
	// BFS all descendants of rootPID, plus any live member of rootPID's
	// dedicated POSIX process group (Setpgid: true) and its descendants.
	owned := make(map[int]bool)
	queue := append([]int(nil), children[rootPID]...)
	if root.pgrp > 0 && root.pgrp == rootPID {
		for pid, st := range byPID {
			if st.alive && pid != rootPID && st.pgrp == rootPID {
				queue = append(queue, pid)
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == rootPID || owned[cur] {
			continue
		}
		st, exists := byPID[cur]
		if !exists || !st.alive {
			continue
		}
		owned[cur] = true
		queue = append(queue, children[cur]...)
	}
	// Filter out plumbing/helper processes.
	kept := make(map[int]string, len(owned))
	plumbing := make(map[int]bool, len(owned))
	for pid := range owned {
		st, exists := byPID[pid]
		if !exists || !st.alive {
			continue
		}
		cmd := strings.TrimSpace(st.cmdline)
		if cmd == "" && readCmdline != nil {
			cmd = strings.TrimSpace(readCmdline(pid))
		}
		if cmd == "" {
			cmd = st.comm
		}
		if isPlumbingProcess(st.comm, cmd) {
			plumbing[pid] = true
			continue
		}
		kept[pid] = cmd
	}
	// Deduplicate wrapper shells (e.g. `bash -c "python train.py"` or
	// `cmd.exe /c python.exe train.py`) when a non-plumbing child is already
	// kept in the set, and drop shells that only wrap filtered non-sidecar
	// plumbing processes (while preserving shells that run built-ins such as
	// `powershell.exe -Command "Start-Sleep 30"` with only a `conhost.exe` sidecar).
	hasKeptChild := make(map[int]bool, len(kept))
	for pid := range kept {
		if st, exists := byPID[pid]; exists && kept[st.ppid] != "" {
			hasKeptChild[st.ppid] = true
		}
	}
	var onlyWrapsPlumbing func(pid int, seen map[int]bool) bool
	onlyWrapsPlumbing = func(pid int, seen map[int]bool) bool {
		if seen[pid] {
			return false
		}
		seen[pid] = true
		kids := children[pid]
		wrappedCount := 0
		for _, kid := range kids {
			kst, exists := byPID[kid]
			if !exists || !kst.alive {
				continue
			}
			if isSidecarPlumbing(kst.comm) {
				continue
			}
			wrappedCount++
			if plumbing[kid] {
				continue
			}
			if shellCommNames[normalizeComm(kst.comm)] && onlyWrapsPlumbing(kid, seen) {
				continue
			}
			return false
		}
		return wrappedCount > 0
	}

	procs := make([]LiveBgProcess, 0, len(kept))
	for pid, cmd := range kept {
		st := byPID[pid]
		if shellCommNames[normalizeComm(st.comm)] {
			if hasKeptChild[pid] || onlyWrapsPlumbing(pid, make(map[int]bool)) {
				continue
			}
		}
		elapsed := st.elapsedSecs
		if elapsed < 0 {
			elapsed = 0
		}
		redactedCmd, _ := secretredact.Text(strings.TrimSpace(cmd), nil)
		procs = append(procs, LiveBgProcess{
			PID:            pid,
			PPID:           st.ppid,
			Command:        truncate(redactedCmd, 120),
			ElapsedSeconds: elapsed,
		})
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].PID < procs[j].PID })
	return proctreeSnapshot{Supported: true, Procs: procs}
}

// parseDarwinProcArgs2 parses the raw buffer returned by macOS KERN_PROCARGS2
// sysctl: [4-byte little-endian argc][exec_path\0][\0 padding][argv[0]\0 ... argv[argc-1]\0][envp...].
// It stops strictly at argc so environment variables (which may contain secrets)
// are never included.
func parseDarwinProcArgs2(raw []byte) string {
	if len(raw) < 4 {
		return ""
	}
	argc := int(int32(binary.LittleEndian.Uint32(raw[:4])))
	rest := raw[4:]
	nul := bytes.IndexByte(rest, 0)
	if nul < 0 {
		return strings.TrimSpace(string(rest))
	}
	execPath := strings.TrimSpace(string(rest[:nul]))
	rest = rest[nul+1:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	if argc <= 0 {
		return execPath
	}
	args := make([]string, 0, min(argc, 32))
	for i := 0; i < argc && len(rest) > 0; i++ {
		end := bytes.IndexByte(rest, 0)
		var tok string
		if end < 0 {
			tok = string(rest)
			rest = nil
		} else {
			tok = string(rest[:end])
			rest = rest[end+1:]
		}
		if tok != "" {
			args = append(args, tok)
		}
	}
	if len(args) > 0 {
		return strings.Join(args, " ")
	}
	return execPath
}
