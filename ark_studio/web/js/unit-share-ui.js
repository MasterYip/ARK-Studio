// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0958 / D-0798 Option A: Single-unit read-only public share link API helpers,
// Inspector top-bar button, unit menu item, and share management modal.

import { h, clear, copyText, fmtDateTime, relativeTime } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { projectRequest, tabProjectId } from "./api.js";
import { confirmDialog, openModal, toast } from "./components.js";
import { canCap } from "./capabilities.js";
import {
  SHARE_EXPIRY_DAYS,
  UNIT_SHARE_DEFAULTS,
  shareLinkState,
  shareUrlFor,
  sortShareLinks,
  unitShareCreateBody,
} from "./pm-wave3-model.js";

function unitShareRequest(ctx, path, { method = "GET", body = null } = {}) {
  const pid = ctx?.S?.project?.id || tabProjectId() || "";
  return projectRequest(pid, path, { method, ...(body !== null ? { body } : {}) });
}

/** List single-unit public share links for `uid`. */
export function listUnitPublicShares(ctx, uid) {
  return unitShareRequest(ctx, `/api/units/${encodeURIComponent(uid)}/public-shares`);
}

/** Create a revocable single-unit public share link for `uid`. */
export function createUnitPublicShare(ctx, uid, form = {}) {
  return unitShareRequest(ctx, `/api/units/${encodeURIComponent(uid)}/public-shares`, {
    method: "POST",
    body: unitShareCreateBody(form),
  });
}

/** Immediately revoke single-unit public share link `id` belonging to `uid`. */
export function revokeUnitPublicShare(ctx, uid, id) {
  return unitShareRequest(ctx, `/api/units/${encodeURIComponent(uid)}/public-shares/${encodeURIComponent(id)}/revoke`, {
    method: "POST",
    body: {},
  });
}

/** Whether the active session can manage public share links for this unit. */
export function canShareUnit(ctx, unit) {
  const uid = String(unit?.uid || "").trim();
  if (!uid) return false;
  return canCap(ctx?.S?.session, "manage_project");
}

function when(iso) {
  return iso ? fmtDateTime(iso) : "—";
}

function copyLinkBtn(url) {
  return h("button", {
    type: "button",
    class: "btn sm ghost",
    onclick: async () => {
      toast(await copyText(url) ? t("action.copied") : t("pshare.copy_failed"), "ok");
    },
  }, icon("copy", "sm"), t("action.copy"));
}

/** Open the single-unit read-only public share link management modal. */
export function openUnitShareModal(ctx, unit) {
  const uid = String(unit?.uid || "").trim();
  if (!uid) return null;
  const body = h("div", { class: "w3-panel-body", "data-unit-share-modal": uid },
    h("div", { class: "muted" }, t("topic.loading")));
  const form = {
    label: "",
    include_attachments: UNIT_SHARE_DEFAULTS.include_attachments,
    include_comments: UNIT_SHARE_DEFAULTS.include_comments,
    scrub_sensitive: UNIT_SHARE_DEFAULTS.scrub_sensitive,
    expiry_days: UNIT_SHARE_DEFAULTS.expiry_days,
  };
  let reveal = null;

  const check = (key, label, hint) => {
    const input = h("input", {
      type: "checkbox",
      checked: form[key] ? true : undefined,
      [`data-unit-share-${key}`]: "",
    });
    input.addEventListener("change", () => { form[key] = input.checked; });
    return h("label", { class: "w3-check", title: hint || undefined }, input, label);
  };

  const load = async () => {
    try {
      paint(await listUnitPublicShares(ctx, uid));
    } catch (err) {
      clear(body);
      body.appendChild(h("div", { class: "muted" }, err.message));
    }
  };

  const paint = (data) => {
    clear(body);
    body.appendChild(h("p", { class: "settings-lead" }, t("ushare.lead")));

    const labelInput = h("input", {
      class: "input",
      maxlength: 120,
      placeholder: unit?.title || t("ushare.label_placeholder"),
      value: form.label,
      "data-unit-share-label": "",
    });
    labelInput.addEventListener("input", () => { form.label = labelInput.value; });

    const expirySel = h("select", { class: "select", "data-unit-share-expiry": "" },
      ...SHARE_EXPIRY_DAYS.map((d) => h("option", {
        value: String(d),
        selected: form.expiry_days === d ? true : undefined,
      }, t(`pshare.expiry.${d}`))));
    expirySel.addEventListener("change", () => { form.expiry_days = Number(expirySel.value); });

    const createBtn = h("button", {
      type: "button",
      class: "btn sm primary",
      "data-unit-share-create": "",
      onclick: async () => {
        createBtn.disabled = true;
        try {
          const res = await createUnitPublicShare(ctx, uid, form);
          reveal = {
            url: shareUrlFor(data?.share_base_url, res.token) || res.share_url,
            label: res.share?.label || "",
          };
          toast(t("ushare.created"), "ok");
          form.label = "";
          await load();
        } catch (err) {
          toast(err.message, "err");
        } finally {
          createBtn.disabled = false;
        }
      },
    }, icon("link", "sm"), t("ushare.create"));

    body.appendChild(h("div", { class: "w3-form" },
      h("div", { class: "w3-form-row" }, labelInput, expirySel),
      h("div", { class: "w3-form-row" },
        check("include_attachments", t("ushare.include_attachments"), t("ushare.include_attachments_hint")),
        check("include_comments", t("ushare.include_comments"), t("ushare.include_comments_hint")),
        check("scrub_sensitive", t("ushare.scrub_sensitive"), t("ushare.scrub_sensitive_hint"))),
      h("div", { class: "w3-form-row" }, createBtn, h("span", { class: "muted small" }, t("ushare.defaults_note")))));

    if (reveal?.url) {
      body.appendChild(h("div", { class: "w3-reveal", "data-unit-share-reveal": "" },
        h("strong", null, t("pshare.reveal_title")),
        h("span", { class: "muted small" }, t("pshare.reveal_hint")),
        h("div", { class: "w3-endpoint" },
          h("code", null, reveal.url),
          copyLinkBtn(reveal.url),
          h("a", {
            class: "btn sm ghost",
            href: reveal.url,
            target: "_blank",
            rel: "noopener noreferrer",
          }, icon("external", "sm"), t("pshare.open")))));
    }

    const links = sortShareLinks(data?.shares || []);
    if (!links.length) {
      body.appendChild(h("div", { class: "empty sm" }, t("ushare.empty")));
      return;
    }

    body.appendChild(h("div", { class: "w3-list" }, ...links.map((l) => {
      const state = shareLinkState(l);
      return h("div", { class: `w3-item state-${state}`, "data-unit-share-id": l.id },
        h("div", { class: "w3-item-main" },
          h("div", { class: "w3-item-title" },
            h("strong", null, l.label || t("pshare.untitled")),
            h("code", null, `${l.token_hint || ""}…`),
            h("span", { class: `w3-state ${state}` }, t(`pshare.state.${state}`)),
            l.include_attachments ? h("span", { class: "pill" }, t("pshare.flag.attachments")) : null,
            l.include_comments ? h("span", { class: "pill" }, t("pshare.flag.comments")) : null,
            l.scrub_sensitive ? h("span", { class: "pill ok" }, t("pshare.flag.scrubbed")) : null),
          h("div", { class: "w3-item-meta" },
            h("span", null, t("pshare.meta.created", { date: when(l.created_at) })),
            h("span", null, t("pshare.meta.views", { n: Number(l.access_count) || 0 })),
            h("span", null, t("pshare.meta.last", { date: l.last_accessed_at ? relativeTime(l.last_accessed_at) : t("pshare.never") })),
            h("span", null, t("pshare.meta.expires", { date: l.expires_at ? when(l.expires_at) : t("pshare.expiry.0") })))),
        state === "active" ? h("button", {
          type: "button",
          class: "ghost-btn danger sm",
          "data-unit-share-revoke": l.id,
          onclick: async () => {
            if (!await confirmDialog(t("pshare.revoke_confirm"), { danger: true })) return;
            try {
              await revokeUnitPublicShare(ctx, uid, l.id);
              toast(t("pshare.revoked"), "ok");
              reveal = null;
              await load();
            } catch (err) {
              toast(err.message, "err");
            }
          },
        }, icon("ban", "sm"), t("pshare.revoke")) : null);
    })));
  };

  load();
  return openModal({
    title: t("ushare.modal_title", { uid }),
    body,
    wide: true,
    actions: [{ label: t("action.close") }],
  });
}

/** Right-click / overflow unit menu item for opening the single-unit share link modal. */
export function unitShareMenuItem(ctx, unit) {
  if (!canShareUnit(ctx, unit)) return null;
  return {
    id: "unit-share",
    label: t("ushare.menu_label"),
    icon: "link",
    onClick: () => openUnitShareModal(ctx, unit),
  };
}
