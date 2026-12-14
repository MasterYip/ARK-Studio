// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// HTTP client wrappers for Assistant Auto-Approval APIs (routes_auto_approval.go).
import { projectRequest, tabProjectId, qs } from "./api.js";

function call(path, options = {}, project = "") {
  const pid = String(project || tabProjectId() || "");
  return projectRequest(pid, path, options);
}

const u = (id) => encodeURIComponent(String(id || ""));

export function getAutoApprovalConfig(project = "") {
  return call("/api/auto-approval/config", {}, project);
}

export function patchAutoApprovalConfig(patch, project = "") {
  return call("/api/auto-approval/config", { method: "PATCH", body: patch }, project);
}

export function listAutoApprovalPreferences(project = "") {
  return call("/api/auto-approval/preferences", {}, project);
}

export function createAutoApprovalPreference(body, project = "") {
  return call("/api/auto-approval/preferences", { method: "POST", body }, project);
}

export function updateAutoApprovalPreference(id, body, project = "") {
  return call(`/api/auto-approval/preferences/${u(id)}`, { method: "PATCH", body }, project);
}

export function deleteAutoApprovalPreference(id, project = "") {
  return call(`/api/auto-approval/preferences/${u(id)}`, { method: "DELETE" }, project);
}

export function suggestAutoApprovalPreference(body, project = "") {
  return call("/api/auto-approval/preferences/suggest", { method: "POST", body }, project);
}

export function listAutoApprovalRecords(params = {}, project = "") {
  return call(`/api/auto-approval/records${qs(params)}`, {}, project);
}

export function evaluateAutoApproval(body = {}, project = "") {
  return call("/api/auto-approval/evaluate", { method: "POST", body }, project);
}

export function cancelAutoApprovalRecord(id, project = "") {
  return call(`/api/auto-approval/records/${u(id)}/cancel`, { method: "POST", body: {} }, project);
}

export function undoAutoApprovalRecord(id, body = {}, project = "") {
  return call(`/api/auto-approval/records/${u(id)}/undo`, { method: "POST", body }, project);
}
