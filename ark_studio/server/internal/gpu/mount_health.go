// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// mount_health.go implements remote probe concurrency locking (flock -n),
// bounded timeout-protected NFS/path_map mount responsiveness checks, and
// scheduling health evaluation (T-0722 A8 + C3).

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	probeLockPath     = "/tmp/ark-gpu-probe-$(id -u).lock"
	probeBusyMarker   = "__ARK_PROBE_BUSY__"
	mountHealthMarker = "__ARK_MOUNT__"
	probeBusyMessage  = "previous remote probe still in progress (flock busy)"
)

// probeLockEnv overrides the probe lock file used by probes run on THIS host
// (RunLocalCommandContext: local_exec / local slurm). Unset in production, so
// the machine-wide per-user default applies; tests point it at a per-test
// t.TempDir() file so they never contend with a live ark-server of the same
// uid (T-0734). Remote SSH probes always use the remote default path.
const probeLockEnv = "ARK_GPU_PROBE_LOCK"

const (
	probeFlockHead = `if command -v flock >/dev/null 2>&1; then exec 9>`
	probeFlockTail = `; flock -n 9 || { echo ` + probeBusyMarker + `; exit 75; }; fi` + "\n"
)

// probeFlockPrefix serializes overlapping remote probe scripts per remote user
// without blocking: if an earlier probe is stuck in D-state holding the lock,
// the new SSH call exits immediately with probeBusyMarker instead of piling up
// hung remote processes.
const probeFlockPrefix = probeFlockHead + `"` + probeLockPath + `"` + probeFlockTail

// localProbeCommand rewrites the flock guard of a probe command to use the
// ARK_GPU_PROBE_LOCK path (shell-quoted) when that variable is set. Commands
// without the guard, or with the variable unset, are returned unchanged.
func localProbeCommand(command string) string {
	path := strings.TrimSpace(os.Getenv(probeLockEnv))
	if path == "" || !strings.HasPrefix(command, probeFlockPrefix) {
		return command
	}
	return probeFlockHead + ShlexQuote(path) + probeFlockTail + command[len(probeFlockPrefix):]
}

// IsProbeBusy reports whether remote probe stdout indicates another probe
// currently holds the per-user remote flock.
func IsProbeBusy(stdout string) bool {
	return strings.Contains(stdout, probeBusyMarker)
}

func cleanMountPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" || !strings.HasPrefix(p, "/") {
			continue
		}
		p = filepath.ToSlash(filepath.Clean(p))
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// MountHealthSection builds the remote shell fragment that probes each
// configured path_map target directory with `timeout -k 1 -s KILL 2 stat <to>`.
// Returns "" when paths has no valid absolute directories.
func MountHealthSection(paths []string) string {
	clean := cleanMountPaths(paths)
	if len(clean) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("echo ")
	b.WriteString(mountHealthMarker)
	b.WriteByte('\n')
	for _, p := range clean {
		q := ShlexQuote(p)
		b.WriteString("timeout -k 1 -s KILL 2 stat ")
		b.WriteString(q)
		b.WriteString(" >/dev/null 2>&1 && echo \"OK ")
		b.WriteString(p)
		b.WriteString("\" || echo \"FAIL $? ")
		b.WriteString(p)
		b.WriteString("\"\n")
	}
	return b.String()
}

// MountHealthCommand returns a standalone remote mount health probe wrapped in
// the per-user non-blocking flock guard.
func MountHealthCommand(paths []string) string {
	sec := MountHealthSection(paths)
	if sec == "" {
		return ""
	}
	return probeFlockPrefix + sec + "true"
}

// AllocationCommandForPaths returns AllocationCommand augmented with path_map
// mount checks inside the same flock-guarded SSH round-trip when paths is
// non-empty.
func AllocationCommandForPaths(paths []string) string {
	sec := MountHealthSection(paths)
	if sec == "" {
		return AllocationCommand
	}
	const marker = "echo __ARK_GPU__\n"
	if i := strings.Index(AllocationCommand, marker); i >= 0 {
		return AllocationCommand[:i] + sec + AllocationCommand[i:]
	}
	return AllocationCommand + "\n" + sec
}

// SystemOnlyCommandForPaths returns SystemOnlyCommand augmented with path_map
// mount checks inside the same flock-guarded round-trip when paths is non-empty.
func SystemOnlyCommandForPaths(paths []string) string {
	sec := MountHealthSection(paths)
	if sec == "" {
		return SystemOnlyCommand
	}
	return strings.TrimSuffix(SystemOnlyCommand, "\ntrue") + "\n" + sec + "true"
}

// SystemCommandForPaths returns SystemCommand augmented with path_map mount
// checks inside the same flock-guarded round-trip when paths is non-empty.
func SystemCommandForPaths(paths []string) string {
	sec := MountHealthSection(paths)
	if sec == "" {
		return SystemCommand
	}
	return strings.TrimSuffix(SystemCommand, "\ntrue") + "\n" + sec + "true"
}

// ParseMountHealth parses the __ARK_MOUNT__ section of remote probe stdout.
// Returns nil when the marker is absent (backward-compatible with probes that
// did not run mount checks).
func ParseMountHealth(text string) *pyjson.Object {
	idx := strings.Index(text, mountHealthMarker+"\n")
	if idx < 0 {
		return nil
	}
	section := text[idx+len(mountHealthMarker)+1:]
	if j := strings.Index(section, "\n__ARK_"); j >= 0 {
		section = section[:j]
	}
	checked := []any{}
	unhealthy := []any{}
	var reasons []string
	for _, raw := range pytext.SplitLines(section, false) {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "OK ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "OK "))
			if path != "" {
				checked = append(checked, path)
			}
			continue
		}
		if strings.HasPrefix(line, "FAIL ") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "FAIL "))
			code, path, ok := strings.Cut(rest, " ")
			if !ok {
				continue
			}
			path = strings.TrimSpace(path)
			if path == "" {
				continue
			}
			checked = append(checked, path)
			cause := "stat failed (exit " + code + ")"
			if code == "124" || code == "137" {
				cause = "mount stat timed out"
			}
			unhealthy = append(unhealthy, pyjson.NewObject("path", path, "code", code, "reason", cause))
			reasons = append(reasons, path+" ("+cause+")")
		}
	}
	if len(checked) == 0 {
		return nil
	}
	healthy := len(unhealthy) == 0
	out := pyjson.NewObject(
		"healthy", healthy,
		"checked", checked,
		"unhealthy", unhealthy,
	)
	if !healthy {
		out.Set("reason", "unhealthy mount(s): "+strings.Join(reasons, ", "))
	}
	return out
}

// IsMountUnhealthy reports whether a probe result indicates an unhealthy/hung
// mount or a probe-busy lock contention that makes the host unschedulable.
func IsMountUnhealthy(result *pyjson.Object) bool {
	if result == nil {
		return false
	}
	if errObj, ok := result.Value("error").(*pyjson.Object); ok && errObj != nil {
		if pyjson.Str(orEmpty(errObj.Value("kind"))) == "probe_busy" {
			return true
		}
	}
	mh, ok := result.Value("mount_health").(*pyjson.Object)
	if !ok || mh == nil {
		return false
	}
	if healthy, exists := mh.Get("healthy"); exists && !pyjson.Truthy(healthy) {
		return true
	}
	return false
}

// UnhealthyMountReason returns a human-readable unschedulable reason when
// IsMountUnhealthy(result) is true, or "" otherwise.
func UnhealthyMountReason(result *pyjson.Object) string {
	if result == nil {
		return ""
	}
	if errObj, ok := result.Value("error").(*pyjson.Object); ok && errObj != nil {
		if pyjson.Str(orEmpty(errObj.Value("kind"))) == "probe_busy" {
			if msg := pyjson.Str(orEmpty(errObj.Value("message"))); msg != "" {
				return msg
			}
			return probeBusyMessage
		}
	}
	if mh, ok := result.Value("mount_health").(*pyjson.Object); ok && mh != nil {
		if healthy, exists := mh.Get("healthy"); exists && !pyjson.Truthy(healthy) {
			if r := pyjson.Str(orEmpty(mh.Value("reason"))); r != "" {
				return r
			}
			return "unhealthy configured path_map mount"
		}
	}
	return ""
}

func attachMountHealth(payload *pyjson.Object, stdout string) {
	mh := ParseMountHealth(stdout)
	if mh == nil {
		return
	}
	payload.Set("mount_health", mh)
	if !pyjson.Truthy(mh.Value("healthy")) {
		reason := UnhealthyMountReason(payload)
		if reason != "" {
			warnings, _ := payload.Value("warnings").([]any)
			payload.Set("warnings", append(warnings, reason))
		}
	}
}

type mountAwareQueueBackend interface {
	ProbeForQueueWithPaths(ctx context.Context, server *pyjson.Object, timeout int, dataPaths []string) (*pyjson.Object, error)
}
