// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// HTTP client wrappers for Assistant Auto-Approval APIs (routes_auto_approval.go,
// T-0598 + T-0663 personal settings + project guardrail).
import { projectRequest, tabProjectId, qs } from "./api.js";

function callProject(path, options = {}, project = "") {
  const pid = String(project || tabProjectId() || "");
  return projectRequest(pid, path, options);
}

function callPersonal(path, options = {}, project = "") {
  const pid = String(project || tabProjectId() || "");
  return projectRequest(pid, path, options);
}

const u = (id) => encodeURIComponent(String(id || ""));

export function getAutoApprovalConfig(project = "") {
  return callPersonal("/api/auto-approval/config", {}, project);
}

export function patchAutoApprovalConfig(patch, project = "") {
  return callPersonal("/api/auto-approval/config", { method: "PATCH", body: patch }, project);
}

export function getAutoApprovalProjectPolicy(project = "") {
  return callProject("/api/auto-approval/project-policy", {}, project);
}

export function patchAutoApprovalProjectPolicy(patch, project = "") {
  return callProject("/api/auto-approval/project-policy", { method: "PATCH", body: patch }, project);
}

export function listAutoApprovalPreferences(project = "") {
  return callPersonal("/api/auto-approval/preferences", {}, project);
}

export function createAutoApprovalPreference(body, project = "") {
  return callPersonal("/api/auto-approval/preferences", { method: "POST", body }, project);
}

export function updateAutoApprovalPreference(id, body, project = "") {
  return callPersonal(`/api/auto-approval/preferences/${u(id)}`, { method: "PATCH", body }, project);
}

export function deleteAutoApprovalPreference(id, project = "") {
  return callPersonal(`/api/auto-approval/preferences/${u(id)}`, { method: "DELETE" }, project);
}

export function suggestAutoApprovalPreference(body, project = "") {
  return callProject("/api/auto-approval/preferences/suggest", { method: "POST", body }, project);
}

export function listAutoApprovalRecords(params = {}, project = "") {
  return callProject(`/api/auto-approval/records${qs(params)}`, {}, project);
}

export function evaluateAutoApproval(body = {}, project = "") {
  return callProject("/api/auto-approval/evaluate", { method: "POST", body }, project);
}

export function cancelAutoApprovalRecord(id, project = "") {
  return callProject(`/api/auto-approval/records/${u(id)}/cancel`, { method: "POST", body: {} }, project);
}

export function undoAutoApprovalRecord(id, body = {}, project = "") {
  return callProject(`/api/auto-approval/records/${u(id)}/undo`, { method: "POST", body }, project);
}
