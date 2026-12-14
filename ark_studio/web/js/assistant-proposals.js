// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tier 2 Assistant high-impact action confirmation cards (T-0582 / D-0384).
// Renders live & persisted action_proposal cards inside Assistant messages and
// wires owner-only Confirm / Cancel calls to /api/chat/proposals/{id}/*.

import { h } from "./dom-core.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { api, projectRequest, tabProjectId } from "./api.js";
import { S } from "./state.js";

const VALID_METHODS = new Set(["GET", "POST", "PATCH", "PUT", "DELETE"]);
const VALID_STATUSES = new Set(["pending", "executed", "cancelled", "expired"]);
const PROPOSAL_ERROR_KEYS = {
  PROPOSAL_NOT_FOUND: "chat.proposal.err_not_found",
  PROPOSAL_FORBIDDEN: "chat.proposal.err_forbidden",
  PROPOSAL_EXPIRED: "chat.proposal.err_expired",
  PROPOSAL_ALREADY_RESOLVED: "chat.proposal.err_resolved",
  FORBIDDEN_TIER3: "chat.proposal.err_forbidden_tier3",
  PROJECT_FORBIDDEN: "chat.proposal.err_project_forbidden",
  CAPABILITY_FORBIDDEN: "chat.proposal.err_capability_forbidden",
  TERMINAL_DISABLED: "chat.proposal.err_terminal_disabled",
};

export function isShellActionProposal(proposal) {
  if (!proposal || typeof proposal !== "object") return false;
  const kind = String(proposal.kind || proposal.preview?.kind || "").trim().toLowerCase();
  return kind === "shell" || String(proposal.path || "").trim() === "/api/assistant/shell";
}

export function isValidActionProposal(proposal) {
  if (!proposal || typeof proposal !== "object") return false;
  const id = String(proposal.proposal_id || proposal.id || "").trim();
  const method = String(proposal.method || "").trim().toUpperCase();
  const path = String(proposal.path || "").trim();
  return Boolean(id && VALID_METHODS.has(method) && path.startsWith("/"));
}

export function normalizeActionProposal(proposal, nowMs = Date.now()) {
  if (!isValidActionProposal(proposal)) return null;
  const id = String(proposal.proposal_id || proposal.id || "").trim();
  const method = String(proposal.method || "").trim().toUpperCase();
  const path = String(proposal.path || "").trim();
  const rawStatus = String(proposal.status || "pending").trim().toLowerCase();
  let status = VALID_STATUSES.has(rawStatus) ? rawStatus : "pending";
  const expiresAt = String(proposal.expires_at || "").trim();
  if (status === "pending" && expiresAt) {
    const expMs = Date.parse(expiresAt);
    if (Number.isFinite(expMs) && nowMs >= expMs) {
      status = "expired";
    }
  }
  const tier = Number(proposal.tier);
  const resultStatus = Number(proposal.result_status);
  return {
    proposal_id: id,
    id,
    kind: String(proposal.kind || proposal.preview?.kind || "").trim().toLowerCase(),
    tier: Number.isFinite(tier) && tier > 0 ? tier : 2,
    status,
    summary: String(proposal.summary || "").trim(),
    method,
    path,
    project: String(proposal.project || "").trim(),
    project_name: String(proposal.project_name || "").trim(),
    query: proposal.query && typeof proposal.query === "object" && !Array.isArray(proposal.query)
      ? { ...proposal.query }
      : null,
    preview: proposal.preview && typeof proposal.preview === "object" ? proposal.preview : null,
    created_at: String(proposal.created_at || "").trim(),
    expires_at: expiresAt,
    resolved_at: String(proposal.resolved_at || "").trim(),
    result_status: Number.isFinite(resultStatus) && resultStatus > 0 ? resultStatus : 0,
    result_summary: String(proposal.result_summary || "").trim(),
  };
}

export function upsertActionProposal(list, incoming, nowMs = Date.now()) {
  const norm = normalizeActionProposal(incoming, nowMs);
  const prev = Array.isArray(list) ? list : [];
  if (!norm) return prev;
  const idx = prev.findIndex((item) => item && (item.proposal_id || item.id) === norm.proposal_id);
  if (idx < 0) return [...prev, norm];
  const existing = prev[idx];
  // Never regress a locally resolved proposal back to stale pending state.
  const keepResolved = existing.status !== "pending" && norm.status === "pending";
  const merged = keepResolved
    ? { ...norm, status: existing.status, resolved_at: existing.resolved_at, result_status: existing.result_status, result_summary: existing.result_summary }
    : norm;
  const next = [...prev];
  next[idx] = merged;
  return next;
}

export function formatProposalPreviewJson(proposal) {
  if (!proposal || typeof proposal !== "object") return "";
  const preview = proposal.preview && typeof proposal.preview === "object" ? proposal.preview : {};
  const payload = {};
  const query = proposal.query || (preview.query && typeof preview.query === "object" ? preview.query : null);
  if (query && Object.keys(query).length) payload.query = query;
  if (preview.body !== undefined && preview.body !== null) {
    const isEmptyObj = typeof preview.body === "object" && !Array.isArray(preview.body) && !Object.keys(preview.body).length;
    if (!isEmptyObj) payload.body = preview.body;
  }
  if (!Object.keys(payload).length) return "";
  try {
    return JSON.stringify(payload, null, 2);
  } catch {
    return "";
  }
}

function formatProposalResultJson(result) {
  if (result === undefined || result === null) return "";
  if (typeof result === "string") return result.trim();
  try {
    const text = JSON.stringify(result, null, 2);
    return text.length > 4000 ? `${text.slice(0, 4000)}…` : text;
  } catch {
    return "";
  }
}

function formatProposalErrorMessage(err) {
  const code = String(err?.code || "").trim();
  if (code && PROPOSAL_ERROR_KEYS[code]) {
    return t(PROPOSAL_ERROR_KEYS[code]);
  }
  return String(err?.message || t("chat.proposal.err_failed"));
}

function defaultProposalRequest(project, path, options) {
  return projectRequest(project || tabProjectId(), path, options);
}

export async function fetchActionProposal(id, { project = "", requestFn = defaultProposalRequest } = {}) {
  const safeId = encodeURIComponent(String(id || "").trim());
  const data = await requestFn(project, `/api/chat/proposals/${safeId}`, { method: "GET" });
  return normalizeActionProposal(data?.proposal);
}

export async function confirmActionProposal(id, { project = "", requestFn = defaultProposalRequest } = {}) {
  const safeId = encodeURIComponent(String(id || "").trim());
  try {
    const data = await requestFn(project, `/api/chat/proposals/${safeId}/confirm`, {
      method: "POST",
      body: {},
    });
    return {
      ok: true,
      proposal: normalizeActionProposal(data?.proposal),
      result: data?.result ?? null,
    };
  } catch (err) {
    const status = Number(err?.status) || 0;
    const code = String(err?.code || "").trim();
    const message = formatProposalErrorMessage(err);
    if (status === 401 || status === 403) {
      return { ok: false, keepPending: true, status, code, error: message };
    }
    if (err?.data?.proposal && isValidActionProposal(err.data.proposal)) {
      return {
        ok: false,
        proposal: normalizeActionProposal(err.data.proposal),
        result: err.data.result ?? null,
        status,
        code,
        error: message,
      };
    }
    if (status === 410 || code === "PROPOSAL_EXPIRED") {
      return { ok: false, expired: true, status: 410, code: "PROPOSAL_EXPIRED", error: message };
    }
    if (status === 409 || code === "PROPOSAL_ALREADY_RESOLVED") {
      try {
        const latest = await fetchActionProposal(id, { project, requestFn });
        if (latest) return { ok: false, proposal: latest, status: 409, code: "PROPOSAL_ALREADY_RESOLVED", error: message };
      } catch { /* fall through with conflict message */ }
    }
    return { ok: false, keepPending: true, status, code, error: message };
  }
}

export async function cancelActionProposal(id, { project = "", requestFn = defaultProposalRequest } = {}) {
  const safeId = encodeURIComponent(String(id || "").trim());
  try {
    const data = await requestFn(project, `/api/chat/proposals/${safeId}/cancel`, {
      method: "POST",
      body: {},
    });
    return {
      ok: true,
      proposal: normalizeActionProposal(data?.proposal),
    };
  } catch (err) {
    const status = Number(err?.status) || 0;
    const code = String(err?.code || "").trim();
    const message = formatProposalErrorMessage(err);
    if (status === 410 || code === "PROPOSAL_EXPIRED") {
      return { ok: false, expired: true, status: 410, code: "PROPOSAL_EXPIRED", error: message };
    }
    if (status === 409 || code === "PROPOSAL_ALREADY_RESOLVED") {
      try {
        const latest = await fetchActionProposal(id, { project, requestFn });
        if (latest) return { ok: false, proposal: latest, status: 409, code: "PROPOSAL_ALREADY_RESOLVED", error: message };
      } catch { /* fall through */ }
    }
    return { ok: false, keepPending: true, status, code, error: message };
  }
}

function resolveProjectLabel(proposal) {
  if (proposal.project_name) return proposal.project_name;
  if (!proposal.project || !Array.isArray(S?.projects)) return "";
  const match = S.projects.find((p) => p && p.id === proposal.project);
  return match?.name || "";
}

function statusMeta(status) {
  if (status === "executed") return { iconName: "check", key: "chat.proposal.status_executed" };
  if (status === "cancelled") return { iconName: "x", key: "chat.proposal.status_cancelled" };
  if (status === "expired") return { iconName: "clock", key: "chat.proposal.status_expired" };
  return { iconName: "shield", key: "chat.proposal.status_pending" };
}

function formatExpiryClock(iso) {
  if (!iso) return "";
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  try {
    return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  } catch {
    return "";
  }
}

function createProposalCard(initialProposal, ctx, opts = {}) {
  let proposal = normalizeActionProposal(initialProposal);
  let busy = "";
  let feedback = "";
  let liveResult = null;

  const card = h("article", {
    class: "chat-proposal-card",
    dataset: { proposalId: proposal.proposal_id, status: proposal.status },
  });

  const requestFn = opts.requestFn || defaultProposalRequest;
  const refreshBootstrap = opts.refreshBootstrap || (() => {
    if (ctx?.applyBootstrap && typeof api?.bootstrap === "function") {
      api.bootstrap().then((boot) => ctx.applyBootstrap(boot)).catch(() => {});
    }
  });

  function emitChange(next) {
    proposal = next;
    opts.onProposalChange?.(proposal);
  }

  async function onConfirm() {
    if (busy || proposal.status !== "pending") return;
    busy = "confirm";
    feedback = "";
    render();
    const res = await confirmActionProposal(proposal.proposal_id, {
      project: proposal.project,
      requestFn,
    });
    busy = "";
    if (res.ok && res.proposal) {
      liveResult = res.result;
      emitChange(res.proposal);
      refreshBootstrap();
      ctx?.toast?.(t("chat.proposal.executed_toast"), "ok");
    } else if (res.proposal) {
      liveResult = res.result ?? null;
      feedback = res.error || "";
      emitChange(res.proposal);
      if (res.error) ctx?.toast?.(res.error, "err");
    } else if (res.expired) {
      feedback = res.error || t("chat.proposal.err_expired");
      emitChange({ ...proposal, status: "expired" });
    } else {
      feedback = res.error || t("chat.proposal.err_failed");
      ctx?.toast?.(feedback, "err");
    }
    render();
  }

  async function onCancel() {
    if (busy || proposal.status !== "pending") return;
    busy = "cancel";
    feedback = "";
    render();
    const res = await cancelActionProposal(proposal.proposal_id, {
      project: proposal.project,
      requestFn,
    });
    busy = "";
    if (res.ok && res.proposal) {
      emitChange(res.proposal);
      ctx?.toast?.(t("chat.proposal.cancelled_toast"), "info");
    } else if (res.proposal) {
      emitChange(res.proposal);
    } else if (res.expired) {
      feedback = res.error || t("chat.proposal.err_expired");
      emitChange({ ...proposal, status: "expired" });
    } else {
      feedback = res.error || t("chat.proposal.err_failed");
      ctx?.toast?.(feedback, "err");
    }
    render();
  }

  function render() {
    const isShell = isShellActionProposal(proposal);
    const isDelete = proposal.method === "DELETE";
    const isPending = proposal.status === "pending";
    const isFailedExec = proposal.status === "executed" && proposal.result_status >= 400;
    const st = statusMeta(proposal.status);
    const projectLabel = resolveProjectLabel(proposal);
    const defaultSummary = `${proposal.method} ${proposal.path}`;
    const showSummary = Boolean(proposal.summary && proposal.summary !== defaultSummary);
    const previewJson = isShell ? "" : formatProposalPreviewJson(proposal);
    const resultJson = formatProposalResultJson(liveResult);
    const expiryClock = isPending ? formatExpiryClock(proposal.expires_at) : "";
    const shellPreview = isShell && proposal.preview && typeof proposal.preview === "object" ? proposal.preview : null;
    const shellCommand = String(shellPreview?.command || "").trim();
    const shellCwd = String(shellPreview?.cwd || "").trim();
    const shellTimeoutSec = Number(shellPreview?.timeout_sec);
    const shellUsePty = Boolean(shellPreview?.pty);

    card.className = [
      "chat-proposal-card",
      `is-${proposal.status}`,
      isShell ? "is-shell" : "",
      isDelete ? "is-danger" : "",
      isFailedExec ? "is-exec-error" : "",
    ].filter(Boolean).join(" ");
    card.dataset.status = proposal.status;
    if (isShell) card.dataset.kind = "shell";

    const head = isShell
      ? h("div", { class: "chat-proposal-head" },
        h("span", { class: "chat-proposal-tier" }, icon("shield", "sm"), t("chat.proposal.tier2_badge")),
        h("span", { class: "chat-proposal-method is-shell" }, t("chat.proposal.shell_badge")),
        shellUsePty ? h("span", { class: "chat-proposal-pty-badge" }, t("chat.proposal.pty_badge")) : null,
        Number.isFinite(shellTimeoutSec) && shellTimeoutSec > 0
          ? h("span", { class: "chat-proposal-shell-timeout" }, t("chat.proposal.shell_timeout", { sec: Math.round(shellTimeoutSec) }))
          : null,
        projectLabel ? h("span", { class: "chat-proposal-project" }, projectLabel) : null,
        h("span", { class: `chat-proposal-status is-${proposal.status}` }, icon(st.iconName, "sm"), t(st.key)))
      : h("div", { class: "chat-proposal-head" },
        h("span", { class: "chat-proposal-tier" }, icon("shield", "sm"), t("chat.proposal.tier2_badge")),
        h("span", { class: `chat-proposal-method is-${proposal.method.toLowerCase()}` }, proposal.method),
        h("code", { class: "chat-proposal-path" }, proposal.path),
        projectLabel ? h("span", { class: "chat-proposal-project" }, projectLabel) : null,
        h("span", { class: `chat-proposal-status is-${proposal.status}` }, icon(st.iconName, "sm"), t(st.key)));

    const summaryEl = showSummary ? h("div", { class: "chat-proposal-summary" }, proposal.summary) : null;

    const shellBlockEl = isShell && shellCommand
      ? h("div", { class: "chat-proposal-shell-block" },
        shellCwd
          ? h("div", { class: "chat-proposal-shell-meta-row" },
            h("span", { class: "chat-proposal-shell-cwd-label" }, t("chat.proposal.shell_cwd")),
            h("code", { class: "chat-proposal-shell-cwd" }, shellCwd))
          : null,
        h("pre", { class: "chat-proposal-shell-cmd" }, h("code", null, shellCommand)))
      : null;

    const detailsEl = previewJson
      ? h("details", { class: "chat-proposal-details" },
        h("summary", null, t("chat.proposal.payload_preview")),
        h("pre", { class: "chat-proposal-code" }, previewJson))
      : null;

    const resultSummaryEl = proposal.result_summary
      ? h("div", { class: `chat-proposal-result${isFailedExec ? " is-error" : ""}` },
        icon(isFailedExec ? "alert" : "check", "sm"),
        h("span", null, proposal.result_summary))
      : null;

    const resultDetailsEl = resultJson
      ? h("details", { class: "chat-proposal-details" },
        h("summary", null, t("chat.proposal.response_preview")),
        h("pre", { class: "chat-proposal-code" }, resultJson))
      : null;

    const feedbackEl = feedback
      ? h("div", { class: "chat-proposal-feedback", role: "alert" },
        icon("alert", "sm"),
        h("span", null, feedback))
      : null;

    const actionsEl = isPending
      ? h("div", { class: "chat-proposal-actions" },
        h("button", {
          type: "button",
          class: `chat-proposal-btn is-confirm${isDelete ? " is-danger" : ""}`,
          disabled: Boolean(busy),
          onclick: onConfirm,
        }, icon("check", "sm"), busy === "confirm" ? t("chat.proposal.confirming") : t("chat.proposal.confirm")),
        h("button", {
          type: "button",
          class: "chat-proposal-btn is-cancel",
          disabled: Boolean(busy),
          onclick: onCancel,
        }, icon("x", "sm"), busy === "cancel" ? t("chat.proposal.cancelling") : t("chat.proposal.cancel")),
        expiryClock ? h("span", { class: "chat-proposal-ttl" }, t("chat.proposal.expires_at", { time: expiryClock })) : null)
      : null;

    card.replaceChildren(
      ...[head, summaryEl, shellBlockEl, detailsEl, resultSummaryEl, resultDetailsEl, feedbackEl, actionsEl].filter(Boolean),
    );
  }

  render();
  return card;
}

export function renderActionProposalCards(proposals, ctx, opts = {}) {
  const valid = Array.isArray(proposals)
    ? proposals.map((p) => normalizeActionProposal(p)).filter(Boolean)
    : [];
  if (!valid.length) return null;
  return h("div", {
    class: "chat-action-proposals",
    role: "region",
    "aria-label": t("chat.proposal.group_label"),
  }, ...valid.map((proposal) => createProposalCard(proposal, ctx, opts)));
}
