// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestRemoteProbeHardeningTimeoutsAndFlock(t *testing.T) {
	// ProbeCommand itself must wrap nvidia-smi with timeout -k 1 -s KILL 4.
	probeText := ProbeCommandText()
	if !strings.HasPrefix(probeText, "timeout -k 1 -s KILL 4 nvidia-smi ") {
		t.Fatalf("ProbeCommand must wrap nvidia-smi with hard-kill 4s timeout: %s", probeText)
	}

	// StorageCommand must wrap both df fallback branches with timeout -k 1 -s KILL 2.
	if strings.Count(StorageCommand, "timeout -k 1 -s KILL 2 df -PlB1") != 2 {
		t.Fatalf("StorageCommand must wrap both df invocations with timeout -k 1 -s KILL 2: %s", StorageCommand)
	}

	// AllocationCommand: flock -n, nvidia-smi x3 with 4s hard kill, /proc/*/environ with 2s hard kill.
	if !strings.Contains(AllocationCommand, "flock -n 9") || !strings.Contains(AllocationCommand, "/tmp/ark-gpu-probe-$(id -u).lock") {
		t.Fatalf("AllocationCommand must guard with per-user flock -n: %s", AllocationCommand)
	}
	if !strings.Contains(AllocationCommand, probeBusyMarker) {
		t.Fatalf("AllocationCommand must emit %s when lock is busy", probeBusyMarker)
	}
	if strings.Count(AllocationCommand, "timeout -k 1 -s KILL 4 nvidia-smi") != 3 {
		t.Fatalf("AllocationCommand must wrap all 3 nvidia-smi calls with timeout -k 1 -s KILL 4: %s", AllocationCommand)
	}
	if !strings.Contains(AllocationCommand, "timeout -k 1 -s KILL 2 bash -c") || !strings.Contains(AllocationCommand, "/proc/$pid/environ") {
		t.Fatalf("AllocationCommand must wrap /proc/*/environ scan with timeout -k 1 -s KILL 2: %s", AllocationCommand)
	}

	// SystemCommand: flock -n, top 2s, nvidia-smi x2 4s, pmon 2s, environ 2s, df 2s.
	for _, want := range []string{
		"flock -n 9",
		"/tmp/ark-gpu-probe-$(id -u).lock",
		probeBusyMarker,
		"timeout -k 1 -s KILL 2 top -bn2",
		"timeout -k 1 -s KILL 4 nvidia-smi --query-gpu=index,pci.bus_id",
		"timeout -k 1 -s KILL 4 nvidia-smi --query-compute-apps=pid,gpu_bus_id,used_gpu_memory",
		"timeout -k 1 -s KILL 2 nvidia-smi pmon -c 1 -s u",
		"timeout -k 1 -s KILL 2 bash -c",
		"timeout -k 1 -s KILL 2 df -PlB1",
	} {
		if !strings.Contains(SystemCommand, want) {
			t.Fatalf("SystemCommand missing %q", want)
		}
	}

	// SystemOnlyCommand: flock -n, top 2s, df 2s.
	for _, want := range []string{
		"flock -n 9",
		"/tmp/ark-gpu-probe-$(id -u).lock",
		"timeout -k 1 -s KILL 2 top -bn2",
		"timeout -k 1 -s KILL 2 df -PlB1",
	} {
		if !strings.Contains(SystemOnlyCommand, want) {
			t.Fatalf("SystemOnlyCommand missing %q", want)
		}
	}

	// Mount health command: flock -n + timeout -k 1 -s KILL 2 stat <to>.
	mhCmd := MountHealthCommand([]string{"/mnt/shared/data", "/mnt/shared/data/", "/mnt/nas share"})
	if !strings.Contains(mhCmd, "flock -n 9") ||
		strings.Count(mhCmd, "timeout -k 1 -s KILL 2 stat /mnt/shared/data") != 1 ||
		!strings.Contains(mhCmd, "timeout -k 1 -s KILL 2 stat '/mnt/nas share'") {
		t.Fatalf("MountHealthCommand must dedupe paths and wrap stat with flock + timeout: %s", mhCmd)
	}
	allocWithMounts := AllocationCommandForPaths([]string{"/mnt/shared/data"})
	if !strings.Contains(allocWithMounts, mountHealthMarker) || !strings.Contains(allocWithMounts, "timeout -k 1 -s KILL 2 stat /mnt/shared/data") {
		t.Fatalf("AllocationCommandForPaths missing mount check: %s", allocWithMounts)
	}
	if strings.Index(allocWithMounts, mountHealthMarker) > strings.Index(allocWithMounts, "__ARK_GPU__") {
		t.Fatalf("mount section must precede __ARK_GPU__ so GPU CSV split stays intact")
	}
}

func TestParseMountHealthAndSelectPlacementSkipsUnhealthyHost(t *testing.T) {
	out := "__ARK_LOAD__\n0.1 0.1 0.1\n__ARK_NPROC__\n16\n__ARK_MOUNT__\nOK /mnt/good\nFAIL 124 /mnt/hung-nfs\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"
	serverBad := pyjson.NewObject("name", "node-hung", "host", "hung.example", "enabled", true)
	serverGood := pyjson.NewObject("name", "node-good", "host", "good.example", "enabled", true)

	resBad, err := ProbeServerContext(context.Background(), serverBad, func(*pyjson.Object, int) CommandResult {
		return CommandResult{Stdout: out}
	}, 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !IsMountUnhealthy(resBad) {
		t.Fatalf("expected unhealthy mount detected on node-hung: %s", pyjson.Dumps(resBad))
	}
	if reason := UnhealthyMountReason(resBad); !strings.Contains(reason, "/mnt/hung-nfs") || !strings.Contains(reason, "timed out") {
		t.Fatalf("expected clear unhealthy mount reason, got %q", reason)
	}

	resGood, err := ProbeServerContext(context.Background(), serverGood, func(*pyjson.Object, int) CommandResult {
		return CommandResult{Stdout: "__ARK_LOAD__\n0.1 0.1 0.1\n__ARK_NPROC__\n16\n__ARK_MOUNT__\nOK /mnt/good\n__ARK_GPU__\n0, RTX 4090, 24576, 100, 1\n"}
	}, 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if IsMountUnhealthy(resGood) {
		t.Fatalf("expected node-good healthy, got %s", pyjson.Dumps(resGood))
	}

	cfg := pyjson.NewObject(
		"servers", []any{serverBad, serverGood},
		"queue", pyjson.NewObject("enabled", true, "max_jobs_per_gpu", int64(1), "allow_colocation", true),
	)
	job := pyjson.NewObject("gpu_count", int64(1), "min_free_memory_mb", int64(1024), "max_utilization_pct", int64(50))

	// When both are candidates, placement skips node-hung and picks node-good.
	sel := selectPlacement(job, cfg, []*pyjson.Object{resBad, resGood}, map[gpuKey]int64{}, map[gpuKey]int64{}, nil, nil)
	if sel == nil || pyjson.Str(sel.server.Value("name")) != "node-good" {
		t.Fatalf("expected node-good selected when node-hung has unhealthy mount, got %+v", sel)
	}

	// Even if explicitly pinned to node-hung (or in direct mode), unhealthy mount is unschedulable.
	pinned := job.Copy().Set("server", "node-hung")
	if sel := selectPlacement(pinned, cfg, []*pyjson.Object{resBad}, map[gpuKey]int64{}, map[gpuKey]int64{}, nil, nil); sel != nil {
		t.Fatalf("expected nil placement for host with hung mount, got %+v", sel)
	}
	direct := pinned.Copy().Set("execution_mode", "direct").Set("gpu_count", int64(0))
	if sel := selectPlacement(direct, cfg, []*pyjson.Object{resBad}, map[gpuKey]int64{}, map[gpuKey]int64{}, nil, nil); sel != nil {
		t.Fatalf("expected nil direct placement for host with hung mount, got %+v", sel)
	}
}

func TestProbeBusyFlockContentionSkipsScheduling(t *testing.T) {
	server := pyjson.NewObject("name", "node-busy", "host", "busy.example", "enabled", true)
	res, err := ProbeServerContext(context.Background(), server, func(*pyjson.Object, int) CommandResult {
		return CommandResult{ReturnCode: 75, Stdout: probeBusyMarker + "\n", ErrorKind: "probe_busy", Message: probeBusyMessage}
	}, 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pyjson.Truthy(res.Value("ok")) || !IsMountUnhealthy(res) {
		t.Fatalf("expected busy probe marked unschedulable, got %s", pyjson.Dumps(res))
	}
	cfg := pyjson.NewObject("servers", []any{server}, "queue", pyjson.NewObject("enabled", true))
	job := pyjson.NewObject("gpu_count", int64(0), "execution_mode", "direct")
	if sel := selectPlacement(job, cfg, []*pyjson.Object{res}, map[gpuKey]int64{}, map[gpuKey]int64{}, nil, nil); sel != nil {
		t.Fatalf("probe_busy host must not be scheduled even in direct mode: %+v", sel)
	}
}

func TestMountHealthLocalExecLive(t *testing.T) {
	useIsolatedProbeLock(t)
	if runtime.GOOS != "linux" {
		t.Skip("Linux flock/timeout live test")
	}
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("flock not installed")
	}
	goodDir := t.TempDir()
	missingDir := goodDir + "/definitely-missing-mount"
	res := RunLocalCommand(MountHealthCommand([]string{goodDir, missingDir}), 5)
	if !res.OK() {
		t.Fatalf("MountHealthCommand failed: %+v", res)
	}
	mh := ParseMountHealth(res.Stdout)
	if mh == nil || pyjson.Truthy(mh.Value("healthy")) {
		t.Fatalf("expected unhealthy due to missing path, got %v (stdout=%q)", mh, res.Stdout)
	}
	if !strings.Contains(pyjson.Str(mh.Value("reason")), missingDir) {
		t.Fatalf("expected missingDir in reason, got %s", pyjson.Dumps(mh))
	}
}
