// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";
import {
  DEFAULT_CAPABILITIES, resolvePresetCapabilities, diffCapabilitiesFromPreset,
  capabilityBadges, canManageInvites,
} from "../../ark_studio/web/js/invites-model.js";
import { resolveGpuServerScope } from "../../ark_studio/web/js/gpu-model.js";
import { sectionPermission, visibleSections, defaultView } from "../../ark_studio/web/js/settings-tabs.js";
import { canCap, isProjectAdmin } from "../../ark_studio/web/js/capabilities.js";
import { settingsViewKey } from "../../ark_studio/web/js/settings-sync-model.js";
if (typeof globalThis.document === "undefined") globalThis.document = { baseURI: "http://localhost/", querySelector: () => null, querySelectorAll: () => [], addEventListener() {}, documentElement: { lang: "", dataset: {}, style: { setProperty() {}, removeProperty() {} } } };
if (typeof globalThis.getComputedStyle === "undefined") globalThis.getComputedStyle = () => ({ getPropertyValue: () => "", colorScheme: "" });
if (typeof globalThis.location === "undefined") globalThis.location = { search: "" };
if (typeof globalThis.localStorage === "undefined") globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} };
const { canEditProjectInfo } = await import("../../ark_studio/web/js/views/project-info-panel.js");
const { canArchiveProject } = await import("../../ark_studio/web/js/views/archive-panel.js");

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

// T-0571: project_capabilities is the single source of truth, overriding the
// project_permission rank in either direction.
test("canCap: capabilities override the permission rank, up or down", () => {
  // Read permission, but the server delegated edit_graph: the capability wins.
  const upward = { local: false, project_permission: "read", project_capabilities: { edit_graph: true } };
  assert.equal(canCap(upward, "edit_graph"), true);
  // Write permission, but the server has withdrawn edit_graph: the capability wins.
  const downward = { local: false, project_permission: "write", project_capabilities: { edit_graph: false } };
  assert.equal(canCap(downward, "edit_graph"), false);
  // A capability absent from project_capabilities still falls back to the rank.
  const partial = { local: false, project_permission: "write", project_capabilities: { edit_graph: true } };
  assert.equal(canCap(partial, "manage_project"), false);
  assert.equal(canCap(partial, "edit_graph"), true);
});

test("write with manage_project cannot archive or delete the project (admin-only, not a capability)", () => {
  const session = {
    local: false, project_permission: "write",
    project_capabilities: { edit_graph: true, edit_files: true, run_agents: true, use_gpu: true, manage_project: true, manage_members: true },
  };
  // manage_project does not grant project admin: archive/delete/the shell stay tied to project_permission === "admin".
  assert.equal(isProjectAdmin(session), false);
  assert.equal(canArchiveProject({ project: { id: "prj_1" }, session }), false);
  // The same session may still change manage_project settings and run the Lines section (edit_graph).
  assert.equal(canCap(session, "manage_project"), true);
  assert.equal(sectionPermission("markers", session).ok, true);
  assert.equal(sectionPermission("archiveProject", session).ok, false); // archive/delete stay admin-only (no capability mapping)
  assert.equal(sectionPermission("deleteProject", session).ok, false);
  assert.deepEqual(sectionPermission("archiveProject", session), { need: "admin", ok: false });
  // An actual project admin may.
  const admin = { local: false, project_permission: "admin" };
  assert.equal(isProjectAdmin(admin), true);
  assert.equal(canArchiveProject({ project: { id: "prj_1" }, session: admin }), true);
});

test("viewer ceiling: an org viewer's all-false capabilities hold even on a project they could otherwise write to", () => {
  const viewerCaps = { edit_graph: false, edit_files: false, run_agents: false, use_gpu: false, manage_project: false, manage_members: false };
  // Even if an older project_permission field says "write" (should not happen server-side,
  // but the client must not infer anything beyond what project_capabilities says).
  const viewer = { local: false, project_permission: "write", project_capabilities: viewerCaps };
  for (const cap of Object.keys(viewerCaps)) assert.equal(canCap(viewer, cap), false, cap);
  assert.equal(canEditProjectInfo({ project: { id: "prj_1" }, session: viewer }), false);
  assert.equal(canManageInvites(viewer, { id: "prj_1" }), false);
  // Caps stay false on the Demo project too.
  assert.equal(canCap({ ...viewer }, "edit_graph"), false);
});

test("settingsViewKey (the Settings repaint fingerprint) changes when capabilities change", () => {
  const base = { project: { id: "prj_1", name: "P" }, session: { user: "alice", project_permission: "write",
    project_capabilities: { edit_graph: true, manage_project: false } } };
  const changedCap = { ...base, session: { ...base.session, project_capabilities: { edit_graph: true, manage_project: true } } };
  const samePerm = { ...base, session: { ...base.session, project_permission: "write" } };
  assert.notEqual(settingsViewKey(base), settingsViewKey(changedCap));
  assert.equal(settingsViewKey(base), settingsViewKey(samePerm));
});

test("single-user / local sessions and sessions without project_capabilities keep full functionality", () => {
  // No server auth at all: no session object.
  assert.equal(canCap(null, "manage_project"), true);
  assert.equal(canCap(undefined, "edit_graph"), true);
  assert.equal(isProjectAdmin(null), false); // isProjectAdmin needs a session; absent session is handled per call site.
  // Local / single-user session: full functionality regardless of any permission field.
  const local = { local: true, project_permission: "read" };
  assert.equal(canCap(local, "manage_project"), true);
  assert.equal(canCap(local, "edit_graph"), true);
  assert.equal(isProjectAdmin(local), true);
  assert.equal(canArchiveProject({ project: { id: "prj_1" }, session: local }), true);
  assert.equal(defaultView(local), "project");
});
