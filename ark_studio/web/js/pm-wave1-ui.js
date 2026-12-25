// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Wave 1 PM UI helpers (T-0759 atomic checkout badge + force-release;
// T-0760 goal ancestry breadcrumb preview strip).

import { h, clear } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { canCap } from "./capabilities.js";

/**
 * Shorten a long session identifier (e.g. s_2026121715191587c510 -> s_2026…87c510)
 * while keeping short IDs verbatim.
 */
export function shortSessionLabel(sid = "") {
  const s = String(sid || "").trim();
  if (!s) return "";
  if (s.length <= 16) return s;
  return `${s.slice(0, 7)}…${s.slice(-6)}`;
}

/**
 * Format remaining lease duration from checkout.remaining_seconds or expires_at.
 */
export function formatLeaseRemaining(checkout, translate = t, nowMs = Date.now()) {
  if (!checkout) return "";
  let sec = Number(checkout.remaining_seconds);
  if (checkout.expires_at) {
    const expMs = Date.parse(checkout.expires_at);
    if (Number.isFinite(expMs)) {
      sec = Math.max(0, Math.floor((expMs - nowMs) / 1000));
    }
  }
  if (!Number.isFinite(sec) || sec < 60) return translate("checkout.ttl_less_min");
  const mins = Math.floor(sec / 60);
  if (mins < 60) return translate("checkout.ttl_mins", { m: mins });
  const hrs = Math.floor(mins / 60);
  return translate("checkout.ttl_hours", { h: hrs, m: mins % 60 });
}

export function canForceReleaseCheckout(ctx) {
  const session = ctx?.S?.session;
  if (!session) return true;
  return canCap(session, "manage_project");
}

/**
 * Render an active checkout lock badge (with optional administrator force-release
 * button) for task cards and the unit editor header bar.
 */
export function checkoutBadge(ctx, unit, { compact = false, api = null, onReleased = null, variant = "card" } = {}) {
  const co = unit?.checkout;
  if (!co || !co.session_id) return null;

  const stale = co.session_alive === false;
  const sessionShort = shortSessionLabel(co.session_id);
  const ttl = formatLeaseRemaining(co, t);
  const label = stale
    ? t("checkout.badge_stale", { session: sessionShort })
    : t("checkout.badge", { session: sessionShort, ttl });

  const tipParts = [t("checkout.tooltip", {
    session: co.session_id,
    actor: co.actor || "agent",
    expires: co.expires_at || "—",
  })];
  if (co.note) tipParts.push(t("checkout.tooltip_note", { note: co.note }));
  const tip = tipParts.join("\n");

  const allowForce = Boolean(api?.forceReleaseCheckout) && canForceReleaseCheckout(ctx);
  let forceBtn = null;
  if (allowForce) {
    forceBtn = h("button", {
      type: "button",
      class: "checkout-force-btn",
      "data-checkout-force-release": unit.uid,
      title: t("checkout.force_release_title"),
      onclick: async (e) => {
        e.preventDefault();
        e.stopPropagation();
        if (forceBtn.disabled) return;
        forceBtn.disabled = true;
        forceBtn.textContent = t("checkout.releasing");
        try {
          await api.forceReleaseCheckout(unit.uid);
          ctx?.toast?.(t("checkout.released_toast", { uid: unit.uid }), "ok");
          onReleased?.();
        } catch (err) {
          forceBtn.disabled = false;
          forceBtn.textContent = t("checkout.force_release");
          ctx?.toast?.(err?.message || String(err), "err");
        }
      },
    }, t("checkout.force_release"));
  }

  return h("div", {
    class: `checkout-badge checkout-variant-${variant}${compact ? " compact" : ""}${stale ? " stale" : ""}`,
    "data-checkout-badge": unit.uid,
    "data-checkout-session": co.session_id,
    title: tip,
  },
    h("span", { class: "checkout-badge-main" }, icon(stale ? "alert" : "key", "sm"), h("span", { class: "checkout-badge-text" }, label)),
    forceBtn);
}

/**
 * Build a compact Goal Ancestry breadcrumb strip for session launch / context preview.
 */
export function renderAncestryStrip(ancestry, { onOpenUnit = null } = {}) {
  if (!ancestry || !ancestry.summary) return null;
  const chain = Array.isArray(ancestry.chain) ? ancestry.chain : [];
  const decisions = Array.isArray(ancestry.decisions) ? ancestry.decisions : [];

  const trail = h("div", { class: "ancestry-trail" });
  const pushSep = () => {
    if (trail.childNodes.length > 0) trail.appendChild(h("span", { class: "ancestry-sep", "aria-hidden": "true" }, "›"));
  };
  if (ancestry.project) {
    trail.appendChild(h("span", { class: "ancestry-crumb ancestry-project" }, ancestry.project));
  }
  if (chain.length > 0) {
    chain.forEach((node, idx) => {
      pushSep();
      const isLast = idx === chain.length - 1;
      const text = node.title ? `${node.uid} ${node.title}` : node.uid;
      if (onOpenUnit && !isLast) {
        trail.appendChild(h("button", {
          type: "button",
          class: `ancestry-crumb ancestry-link type-${node.type || "unit"}`,
          title: text,
          onclick: () => onOpenUnit(node.uid),
        }, h("strong", null, node.uid), node.title ? h("span", { class: "ancestry-title" }, node.title) : null));
      } else {
        trail.appendChild(h("span", {
          class: `ancestry-crumb${isLast ? " current" : ""} type-${node.type || "unit"}`,
          title: text,
        }, h("strong", null, node.uid), node.title ? h("span", { class: "ancestry-title" }, node.title) : null));
      }
    });
  } else {
    pushSep();
    trail.appendChild(h("span", { class: "ancestry-crumb current" }, ancestry.summary));
  }

  let decRow = null;
  if (decisions.length > 0) {
    decRow = h("div", { class: "ancestry-decisions" },
      h("span", { class: "ancestry-decisions-label" }, t("ancestry.decisions_label")),
      ...decisions.map((d) => h("span", { class: "ancestry-decision-chip", title: `${d.uid} ${d.title || ""}`.trim() },
        h("strong", null, d.uid), d.title ? h("span", null, d.title) : null)));
  }

  return h("div", {
    class: "ancestry-strip",
    "data-goal-ancestry": "",
    title: ancestry.summary,
  },
    h("div", { class: "ancestry-head" },
      icon("git", "sm"),
      h("span", { class: "ancestry-label" }, t("ancestry.label")),
      ancestry.truncated ? h("span", { class: "ancestry-truncated" }, t("ancestry.truncated")) : null,
      h("span", { class: "ancestry-hint" }, t("ancestry.preview_hint"))),
    trail,
    decRow);
}

/**
 * Update a host container element with the latest Goal Ancestry preview.
 */
export function syncAncestryPreview(host, ancestry, opts = {}) {
  if (!host) return;
  clear(host);
  const strip = renderAncestryStrip(ancestry, opts);
  host.classList.toggle("hidden", !strip);
  if (strip) host.appendChild(strip);
}
