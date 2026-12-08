// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import {
  serverOccupied, occupiedView, occupiedKey, loadOccupiedOnly, saveOccupiedOnly,
  serverTelemetryMode, jobBadges,
} from "../../ark_studio/web/js/gpu-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const gpu = (index) => ({ index, memory_total_mb: 24000, memory_used_mb: 8000, utilization_pct: 50 });
const server = (name, processes = []) => ({ server: name, ok: true, gpus: [gpu(0), gpu(1)], system: { processes } });
const job = (id, srv, extra = {}) => ({ id, server: srv, status: "running", gpu_indices: [1], ...extra });

const s1 = server("gpu-n1");
const s2 = server("gpu-n2", [{ gpu_index: 1, job_id: "j2", memory_mb: 4000 }]);
const s3 = server("gpu-n3", [{ gpu_index: 0, job_id: "other", memory_mb: 9000 }]);
const s4 = server("gpu-n4", [{ gpu_index: 1, job_id: "j4", memory_mb: 2000 }]);
const jobs = [job("j2", "gpu-n2"), job("j4", "gpu-n4")];

test("occupied means one of this project's running jobs owns a GPU process (the blue highlight)", () => {
  assert.equal(serverOccupied(s2, jobs), true);
  assert.equal(serverOccupied(s1, jobs), false);
  assert.equal(serverOccupied(s3, jobs), false, "a foreign process is not ours");
  // A queued or finished job, or a job on another server, does not count.
  assert.equal(serverOccupied(s2, [job("j2", "gpu-n2", { status: "queued" })]), false);
  assert.equal(serverOccupied(s2, [job("j2", "gpu-n2", { status: "done" })]), false);
  assert.equal(serverOccupied(s2, [job("j2", "gpu-n1")]), false);
  // A running job allocated to a GPU on the server marks it occupied even when
  // container/Ray processes do not expose ARK_GPU_JOB_ID on host /proc (aligned with Home pulse).
  assert.equal(serverOccupied(s1, [job("j9", "gpu-n1")]), true);
  // Server name matching is case- and whitespace-insensitive (aligned with runtime_pulse.go).
  assert.equal(serverOccupied(s1, [job("j9", " GPU-N1 ")]), true);
  // A job allocated only to an index not on this server does not match.
  assert.equal(serverOccupied(s1, [job("j9", "gpu-n1", { gpu_indices: [7] })]), false);
});

test("off: every server in probe order, with the occupied count", () => {
  const view = occupiedView([s1, s2, s3, s4], jobs, false);
  assert.deepEqual(view.shown.map((x) => x.server.server), ["gpu-n1", "gpu-n2", "gpu-n3", "gpu-n4"]);
  assert.equal(view.count, 2);
  assert.equal(view.empty, false);
});

test("on: only occupied servers, probe order kept among them", () => {
  const view = occupiedView([s4, s1, s2, s3], jobs, true);
  assert.deepEqual(view.shown.map((x) => x.server.server), ["gpu-n4", "gpu-n2"]);
  assert.ok(view.shown.every((x) => x.occupied));
  assert.equal(view.count, 2);
  assert.equal(view.empty, false);
});

test("on with nothing occupied: empty state; off never reports empty", () => {
  const on = occupiedView([s1, s3], jobs, true);
  assert.deepEqual(on.shown, []);
  assert.equal(on.count, 0);
  assert.equal(on.empty, true);
  assert.equal(occupiedView([s1, s3], jobs, false).empty, false);
  // No servers at all is the registration note's case, not this one.
  assert.equal(occupiedView([], jobs, true).empty, false);
});

test("the toggle is remembered per account and project", () => {
  const data = new Map();
  const storage = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => data.set(k, v), removeItem: (k) => data.delete(k) };
  assert.equal(loadOccupiedOnly(storage, "alice", "prj_a"), false);
  saveOccupiedOnly(storage, "alice", "prj_a", true);
  assert.equal(loadOccupiedOnly(storage, "alice", "prj_a"), true);
  assert.equal(loadOccupiedOnly(storage, "alice", "prj_b"), false);
  assert.equal(loadOccupiedOnly(storage, "bob", "prj_a"), false);
  assert.notEqual(occupiedKey("a.b", "c"), occupiedKey("a", "b.c"));
  saveOccupiedOnly(storage, "alice", "prj_a", false);
  assert.equal(loadOccupiedOnly(storage, "alice", "prj_a"), false);
  assert.equal(loadOccupiedOnly(null, "alice", "prj_a"), false);
  const broken = { getItem() { throw new Error("denied"); }, setItem() { throw new Error("full"); } };
  assert.equal(loadOccupiedOnly(broken, "a", "p"), false);
  saveOccupiedOnly(broken, "a", "p", true);
});

test("unified compute: CPU, direct, and external active jobs mark servers occupied", () => {
  const cpuSrv = { server: "cpu-box", ok: true, backend: "ssh_exec", telemetry_level: "process", gpus: [], system: {} };
  const slurmSrv = { server: "slurm-hpc", ok: true, backend: "slurm", telemetry_level: "external", gpus: [] };
  assert.equal(serverOccupied(cpuSrv, [{ id: "j1", server: "cpu-box", status: "running", gpu_count: 0, gpu_indices: [] }]), true);
  assert.equal(serverOccupied(cpuSrv, [{ id: "j1", server: "cpu-box", status: "queued", gpu_count: 0, gpu_indices: [] }]), false);
  assert.equal(serverOccupied(slurmSrv, [{ id: "j2", server: "slurm-hpc", status: "running", backend: "slurm", external_id: "99" }]), true);
  // Direct job or 0-GPU job on a rich GPU host still counts as occupied even without nvidia-smi compute process.
  assert.equal(serverOccupied(s1, [{ id: "j3", server: "gpu-n1", status: "running", execution_mode: "direct", gpu_count: 0, gpu_indices: [] }]), true);
  assert.equal(serverOccupied(s1, [{ id: "j4", server: "gpu-n1", status: "running", gpu_count: 0, gpu_indices: [] }]), true);
});

test("serverTelemetryMode and jobBadges classify unified compute targets honestly", () => {
  assert.equal(serverTelemetryMode({ server: "a" }), "rich");
  assert.equal(serverTelemetryMode({ server: "b", backend: "ssh_exec" }), "process");
  assert.equal(serverTelemetryMode({ server: "c", backend: "local_exec" }), "process");
  assert.equal(serverTelemetryMode({ server: "d", backend: "slurm" }), "external");
  assert.equal(serverTelemetryMode({ server: "e", backend: "external_script", telemetry_level: "none" }), "none");

  assert.deepEqual(jobBadges({ gpu_count: 0 }).map((b) => b.labelKey), ["tasks.gpu.badge_cpu"]);
  assert.deepEqual(jobBadges({ execution_mode: "direct", gpu_count: 0 }).map((b) => b.labelKey), ["tasks.gpu.badge_direct"]);
  assert.deepEqual(
    jobBadges({ gpu_count: 1, cpu_cores: 8, group_id: "wf_1", backend: "slurm" }).map((b) => b.labelKey),
    ["tasks.gpu.badge_mixed", "tasks.gpu.badge_dag", "tasks.gpu.backend_slurm"],
  );
  assert.deepEqual(
    jobBadges({ gpu_count: 0, backend: "external_script" }).map((b) => b.labelKey),
    ["tasks.gpu.badge_cpu", "tasks.gpu.backend_external"],
  );
  assert.deepEqual(
    jobBadges({ gpu_count: 0, backend: "local_exec" }).map((b) => b.labelKey),
    ["tasks.gpu.badge_cpu", "tasks.gpu.backend_local"],
  );
  for (const sample of [
    { gpu_count: 0, backend: "local_exec" },
    { execution_mode: "direct", gpu_count: 0, backend: "external_script" },
    { gpu_count: 1, cpu_cores: 8, group_id: "wf_1", backend: "slurm" },
  ]) {
    for (const badge of jobBadges(sample)) {
      assert.equal(typeof EN[badge.labelKey], "string", `missing EN key ${badge.labelKey}`);
      assert.equal(typeof ZH[badge.labelKey], "string", `missing ZH key ${badge.labelKey}`);
    }
  }
});
