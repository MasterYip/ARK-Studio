// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// P0-1: Delivery Claim Verification Banner for Review Panels & Review Groups.

import { h } from "./dom.js";
import { t } from "./i18n.js";

const KIND_KEY = {
  unit_ref: "claims.kind.unit_ref",
  anchor_ref: "claims.kind.anchor_ref",
  media_ref: "claims.kind.media_ref",
  file_path: "claims.kind.file_path",
  task_path: "claims.kind.task_path",
  session_runtime: "claims.kind.session_runtime",
  gpu_runtime: "claims.kind.gpu_runtime",
};

const SEV_KEY = {
  ok: "claims.sev.ok",
  error: "claims.sev.error",
  warning: "claims.sev.warning",
  info: "claims.sev.info",
};

/**
 * Renders the deterministic Delivery Claim Verification banner for a unit
 * review or review group payload (`claim_checks`). Returns null when no
 * verifiable claims were detected.
 */
export function renderClaimChecksBanner(claimChecks) {
  if (!claimChecks || !claimChecks.summary) return null;
  const s = claimChecks.summary;
  const total = Number(s.total || 0);
  if (total === 0) return null;

  const errors = Number(s.errors || 0);
  const warnings = Number(s.warnings || 0);
  const passed = Number(s.passed || 0);
  const items = Array.isArray(claimChecks.items) ? claimChecks.items : [];

  const tone = errors > 0 ? "err" : warnings > 0 ? "warn" : "ok";
  const headline = errors > 0
    ? t("claims.banner.errors", { e: errors, w: warnings, n: total })
    : warnings > 0
      ? t("claims.banner.warnings", { w: warnings, p: passed, n: total })
      : t("claims.banner.ok", { n: total });

  // Sort issues first (error -> warning -> info -> ok) so reviewers see risks immediately.
  const rank = { error: 0, warning: 1, info: 2, ok: 3 };
  const sorted = [...items].sort((a, b) => (rank[a.severity] ?? 9) - (rank[b.severity] ?? 9));

  let expanded = errors > 0 || warnings > 0;
  const list = h("ul", { class: "claim-checks-list" },
    sorted.map((it) => {
      const sev = it.severity || "info";
      const kindLabel = t(KIND_KEY[it.kind] || "claims.kind.generic");
      return h("li", { class: `claim-checks-item sev-${sev}`, dataset: { claimKind: it.kind, claimSeverity: sev } },
        h("span", { class: `claim-checks-badge sev-${sev}` }, `${t(SEV_KEY[sev] || "claims.sev.info")} · ${kindLabel}`),
        h("code", { class: "claim-checks-target" }, it.target || ""),
        it.message ? h("span", { class: "claim-checks-msg" }, it.message) : null);
    }));
  list.hidden = !expanded;

  const meta = h("span", { class: "claim-checks-meta" },
    expanded ? t("claims.banner.collapse") : t("claims.banner.expand", { n: total }));

  const head = h("button", {
    class: "claim-checks-head",
    type: "button",
    "aria-expanded": String(expanded),
    onclick: () => {
      expanded = !expanded;
      list.hidden = !expanded;
      head.setAttribute("aria-expanded", String(expanded));
      meta.textContent = expanded ? t("claims.banner.collapse") : t("claims.banner.expand", { n: total });
    },
  },
  h("span", { class: "claim-checks-title" },
    h("span", { "aria-hidden": "true" }, tone === "ok" ? "✓" : tone === "err" ? "✕" : "⚠"),
    headline),
  meta);

  return h("div", {
    class: `claim-checks-banner ${tone}`,
    dataset: { claimChecks: tone, claimErrors: String(errors), claimWarnings: String(warnings) },
  }, head, list);
}

/**
 * Renders a concise Delivery Claim Verification status pill plus a collapsed
 * inline detail panel for Simple Feed Reading & Waterfall cards.
 * Returns `{ pill, detail }` or `null` when no verifiable claims exist.
 */
export function createClaimChecksCompact(claimChecks, { compact = false } = {}) {
  if (!claimChecks || !claimChecks.summary) return null;
  const s = claimChecks.summary;
  const total = Number(s.total || 0);
  if (total === 0) return null;

  const errors = Number(s.errors || 0);
  const warnings = Number(s.warnings || 0);
  const passed = Number(s.passed || 0);
  const items = Array.isArray(claimChecks.items) ? claimChecks.items : [];

  const tone = errors > 0 ? "err" : warnings > 0 ? "warn" : "ok";
  const glyph = tone === "ok" ? "✓" : tone === "err" ? "✕" : "⚠";
  const label = errors > 0
    ? (warnings > 0
      ? t("claims.pill.errors_warnings", { e: errors, w: warnings })
      : t("claims.pill.errors", { e: errors }))
    : warnings > 0
      ? t("claims.pill.warnings", { w: warnings })
      : t("claims.pill.ok", { n: total });

  const headline = errors > 0
    ? t("claims.banner.errors", { e: errors, w: warnings, n: total })
    : warnings > 0
      ? t("claims.banner.warnings", { w: warnings, p: passed, n: total })
      : t("claims.banner.ok", { n: total });

  const rank = { error: 0, warning: 1, info: 2, ok: 3 };
  const sorted = [...items].sort((a, b) => (rank[a.severity] ?? 9) - (rank[b.severity] ?? 9));

  const previewIssues = sorted
    .filter((it) => it.severity === "error" || it.severity === "warning")
    .slice(0, 3)
    .map((it) => `• ${t(SEV_KEY[it.severity] || "claims.sev.info")} · ${it.target || ""}${it.message ? ` — ${it.message}` : ""}`);
  const tooltip = previewIssues.length ? `${headline}\n${previewIssues.join("\n")}` : headline;

  const maxRows = compact ? 5 : 8;
  const shown = sorted.slice(0, maxRows);
  const hiddenCount = Math.max(0, sorted.length - shown.length);

  const detail = h("div", {
    class: `sf-claim-popover is-${tone}${compact ? " is-compact" : ""}`,
    dataset: { claimChecksDetail: tone },
    onclick: (e) => e?.stopPropagation?.(),
  },
  h("div", { class: "sf-claim-popover-head" },
    h("span", { "aria-hidden": "true" }, glyph),
    h("span", { class: "sf-claim-popover-title" }, headline)),
  h("ul", { class: "sf-claim-popover-list" },
    ...shown.map((it) => {
      const sev = it.severity || "info";
      const kindLabel = t(KIND_KEY[it.kind] || "claims.kind.generic");
      return h("li", { class: `sf-claim-popover-item sev-${sev}`, dataset: { claimKind: it.kind, claimSeverity: sev } },
        h("span", { class: `claim-checks-badge sev-${sev}` }, `${t(SEV_KEY[sev] || "claims.sev.info")} · ${kindLabel}`),
        h("code", { class: "claim-checks-target" }, it.target || ""),
        it.message ? h("span", { class: "claim-checks-msg" }, it.message) : null);
    }),
    hiddenCount > 0
      ? h("li", { class: "sf-claim-popover-more muted" }, t("claims.pill.more", { n: hiddenCount }))
      : null));
  detail.hidden = true;

  let open = false;
  const pill = h("button", {
    type: "button",
    class: `sf-claim-pill is-${tone}${compact ? " is-compact" : ""}`,
    title: tooltip,
    "aria-label": headline,
    "aria-expanded": "false",
    dataset: {
      claimChecks: tone,
      claimTotal: String(total),
      claimErrors: String(errors),
      claimWarnings: String(warnings),
    },
    onclick: (e) => {
      e?.stopPropagation?.();
      open = !open;
      detail.hidden = !open;
      pill.setAttribute("aria-expanded", String(open));
      pill.classList?.toggle?.("is-open", open);
    },
  },
  h("span", { class: "sf-claim-pill-glyph", "aria-hidden": "true" }, glyph),
  h("span", { class: "sf-claim-pill-text" }, label));

  return { pill, detail };
}
