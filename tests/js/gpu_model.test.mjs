// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { gpuOwnership, serverOccupied, jobBadges, filterQueueJobs } from "../../ark_studio/web/js/gpu-model.js";

const gpu = { index: 0, memory_total_mb: 24000, memory_used_mb: 13000, utilization_pct: 100 };
const job = (id, extra = {}) => ({ id, status: "running", gpu_indices: [0], ...extra });

test("measured compute share comes from pmon, not memory share", () => {
  const own = gpuOwnership(gpu, [{ gpu_index: 0, job_id: "j1", memory_mb: 12000, sm_pct: 97 }],
    [job("j1")], { processUtilAvailable: true });
  assert.equal(own.utilPct, 97);           // old formula showed 100 * 12000/24000 = 50
  assert.equal(own.utilEstimated, false);
  assert.equal(own.memPct, 50);
});

test("without pmon, utilization is split by share of used memory", () => {
  const own = gpuOwnership(gpu, [{ gpu_index: 0, job_id: "j1", memory_mb: 12000, sm_pct: null }],
    [job("j1")], { processUtilAvailable: false });
  assert.equal(Math.round(own.utilPct), 92); // 100 * 12000 / 13000
  assert.equal(own.utilEstimated, true);
});

test("a running job counts regardless of task filters or task status", () => {
  const own = gpuOwnership(gpu, [{ gpu_index: 0, job_id: "j1", memory_mb: 6000, sm_pct: 40 }],
    [job("j1", { task: "T-0099" })], { processUtilAvailable: true });
  assert.equal(own.memMb, 6000);
  assert.deepEqual(own.jobIds, ["j1"]);
});

test("unknown memory is reported, other GPUs and foreign processes are ignored", () => {
  const own = gpuOwnership(gpu, [
    { gpu_index: 0, job_id: "j1", memory_mb: null, sm_pct: 10 },
    { gpu_index: 0, job_id: "j1", memory_mb: 2000, sm_pct: 20 },
    { gpu_index: 1, job_id: "j1", memory_mb: 9000, sm_pct: 90 },
    { gpu_index: 0, job_id: "", memory_mb: 5000, sm_pct: 50 },
    { gpu_index: 0, job_id: "other", memory_mb: 1000, sm_pct: 5 },
  ], [job("j1"), job("done", { status: "succeeded" })], { processUtilAvailable: true });
  assert.equal(own.memMb, 2000);
  assert.equal(own.unknownMemory, 1);
  assert.equal(own.utilPct, 30);
});

test("total bar never drops below the owned share and caps at 100", () => {
  const quiet = { ...gpu, utilization_pct: 20 };
  const own = gpuOwnership(quiet, [
    { gpu_index: 0, job_id: "j1", memory_mb: 1000, sm_pct: 70 },
    { gpu_index: 0, job_id: "j1", memory_mb: 1000, sm_pct: 60 },
  ], [job("j1")], { processUtilAvailable: true });
  assert.equal(own.utilPct, 100);
  assert.equal(own.totalUtilPct, 100);
});

test("no owned processes means nothing highlighted on bars, but allocated job owns GPU", () => {
  const own = gpuOwnership(gpu, [], [job("j1")], { processUtilAvailable: true });
  assert.equal(own.utilPct, 0);
  assert.equal(own.memPct, 0);
  assert.equal(own.utilEstimated, false);
  assert.equal(own.processAttributed, false);
  assert.equal(own.allocatedOnly, true);
  assert.deepEqual(own.jobIds, ["j1"]);
});

test("external_script job with empty gpu_indices matches proc.job_id via job.external_id", () => {
  const h200 = { index: 2, memory_total_mb: 143771, memory_used_mb: 120000, utilization_pct: 99 };
  const extJob = {
    id: "gpu_a76b6f040cad4695",
    external_id: "j_20261215T013346_11184742",
    status: "running",
    server: "qz-h200-4x",
    gpu_indices: [],
  };
  const procs = [
    { gpu_index: 2, job_id: "j_20261215T013346_11184742", memory_mb: 115000, sm_pct: 96 },
  ];
  const own = gpuOwnership(h200, procs, [extJob], { processUtilAvailable: true });
  assert.equal(own.processAttributed, true);
  assert.equal(own.allocatedOnly, false);
  assert.equal(own.memMb, 115000);
  assert.equal(own.utilPct, 96);
  assert.deepEqual(own.jobIds, ["gpu_a76b6f040cad4695"]);
  assert.equal(own.memByJob["gpu_a76b6f040cad4695"], 115000);
  assert.equal(own.jobs[0], extJob);

  const srv = {
    server: "qz-h200-4x",
    backend: "external_script",
    telemetry_level: "rich",
    gpus: [h200],
    system: { processes: procs, process_util_available: true },
  };
  assert.equal(serverOccupied(srv, [extJob]), true);
});

test("processes using job.id and job.external_id coalesce to canonical job.id and id wins on collision", () => {
  const extJob = { id: "gpu_1", external_id: "ext_1", status: "running", gpu_indices: [] };
  const own = gpuOwnership(gpu, [
    { gpu_index: 0, job_id: "gpu_1", memory_mb: 4000, sm_pct: 30 },
    { gpu_index: 0, job_id: "ext_1", memory_mb: 6000, sm_pct: 45 },
  ], [extJob], { processUtilAvailable: true });
  assert.deepEqual(own.jobIds, ["gpu_1"]);
  assert.equal(own.memMb, 10000);
  assert.equal(own.memByJob["gpu_1"], 10000);
  assert.equal(own.utilPct, 75);

  const jobA = { id: "gpu_a", external_id: "gpu_b", status: "running", gpu_indices: [] };
  const jobB = { id: "gpu_b", external_id: "ext_b", status: "running", gpu_indices: [] };
  const col = gpuOwnership(gpu, [
    { gpu_index: 0, job_id: "gpu_b", memory_mb: 3000, sm_pct: 20 },
  ], [jobA, jobB], { processUtilAvailable: true });
  assert.deepEqual(col.jobIds, ["gpu_b"]);
  assert.equal(col.jobs[0], jobB);
});

test("external_watch jobs never mark local servers occupied and expose provider/webhook badges + filtering", () => {
  const extWatch = {
    id: "gpu_ext_1",
    execution_mode: "external_watch",
    provider: "inspire",
    external_id: "convex-run-015",
    status: "running",
    server: "local-a",
    callback_enabled: true,
    gpu_indices: [],
  };
  const srv = { server: "local-a", backend: "ssh_gpu", gpus: [gpu], system: { processes: [] } };
  assert.equal(serverOccupied(srv, [extWatch]), false);

  const badges = jobBadges(extWatch);
  assert.equal(badges.some((b) => b.kind === "provider" && b.rawLabel === "Inspire"), true);
  assert.equal(badges.some((b) => b.kind === "external_watch" && b.labelKey === "tasks.gpu.badge_external_watch"), true);
  assert.equal(badges.some((b) => b.kind === "webhook" && b.labelKey === "tasks.gpu.badge_webhook"), true);

  const localJob = { id: "gpu_loc_1", execution_mode: "managed", status: "running", gpu_count: 1 };
  assert.equal(filterQueueJobs([extWatch, localJob], "all").length, 2);
  assert.deepEqual(filterQueueJobs([extWatch, localJob], "external").map((j) => j.id), ["gpu_ext_1"]);
  assert.deepEqual(filterQueueJobs([extWatch, localJob], "local").map((j) => j.id), ["gpu_loc_1"]);
});

