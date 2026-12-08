// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";
import {
  DEFAULT_CAPABILITIES, resolvePresetCapabilities, diffCapabilitiesFromPreset,
  capabilityBadges, canManageInvites,
} from "../../ark_studio/web/js/invites-model.js";
import { resolveGpuServerScope } from "../../ark_studio/web/js/gpu-model.js";
import { sectionPermission, visibleSections } from "../../ark_studio/web/js/settings-tabs.js";
if (typeof globalThis.document === "undefined") globalThis.document = { baseURI: "http://localhost/", documentElement: { lang: "", dataset: {} } };
if (typeof globalThis.location === "undefined") globalThis.location = { search: "" };
if (typeof globalThis.localStorage === "undefined") globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} };
const { canEditProjectInfo } = await import("../../ark_studio/web/js/views/project-info-panel.js");

test("write preset defaults to use_gpu=false and computes minimal overrides", () => {
  assert.equal(DEFAULT_CAPABILITIES.write.use_gpu, false);
  assert.equal(DEFAULT_CAPABILITIES.write.edit_graph, true);
  assert.equal(DEFAULT_CAPABILITIES.admin.use_gpu, true);

  const eff = resolvePresetCapabilities("write", { use_gpu: true, allowed_gpu_servers: ["gpu-a", " "] });
  assert.equal(eff.use_gpu, true);
  assert.deepEqual(eff.allowed_gpu_servers, ["gpu-a"]);

  assert.equal(diffCapabilitiesFromPreset("write", DEFAULT_CAPABILITIES.write), null);
  assert.deepEqual(diffCapabilitiesFromPreset("write", eff), {
    use_gpu: true,
    allowed_gpu_servers: ["gpu-a"],
  });

  const badges = capabilityBadges("write", { use_gpu: true, edit_files: false, allowed_gpu_servers: ["gpu-a"] });
  assert.ok(badges.some(([k]) => k === "cap.badge.gpu_subset"));
  assert.ok(badges.some(([k]) => k === "cap.badge.no_files"));
});

test("GPU server effective scope defaults to owner in multi-user mode", () => {
  assert.equal(resolveGpuServerScope({ name: "g1" }, { authRequired: true }), "owner");
  assert.equal(resolveGpuServerScope({ name: "g1" }, { authRequired: false }), "all");
  assert.equal(resolveGpuServerScope({ name: "g1", scope: "users" }, { authRequired: true }), "users");
  assert.equal(resolveGpuServerScope({ name: "g1", projects: ["prj_1"] }, { authRequired: true }), "projects");
});

test("settings-tabs, project-info, and invites honor fine-grained capabilities", () => {
  const writeNoManage = {
    project: { id: "prj_1" },
    session: {
      local: false,
      project_permission: "write",
      project_capabilities: { edit_graph: true, edit_files: true, run_agents: true, use_gpu: false, manage_project: false, manage_members: false },
    },
  };
  assert.equal(canEditProjectInfo(writeNoManage), false);
  assert.equal(canManageInvites(writeNoManage.session, writeNoManage.project), false);
  assert.equal(sectionPermission("projectInfo", writeNoManage.session).ok, false);
  assert.equal(sectionPermission("projectModelAccounts", writeNoManage.session).ok, false);
  assert.equal(sectionPermission("lines", writeNoManage.session).ok, true);

  const delegated = {
    project: { id: "prj_1" },
    session: {
      local: false,
      project_permission: "write",
      project_capabilities: { edit_graph: true, edit_files: true, run_agents: true, use_gpu: false, manage_project: true, manage_members: true },
    },
  };
  assert.equal(canEditProjectInfo(delegated), true);
  assert.equal(canManageInvites(delegated.session, delegated.project), true);
  assert.deepEqual(
    visibleSections(["projectInfo", "projectModelAccounts", "members"], delegated.session),
    ["projectInfo", "projectModelAccounts", "members"],
  );
});
