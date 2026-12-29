// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Read-only and editable right-hand detail panes for the XMind workbench (T-1177 / T-1184).

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { parseTagInput } from "./xmind-editor-model.js";

/** Maps an XMind model error code to a localized message. */
export function xmindErrorMessage(code) {
  switch (String(code || "")) {
    case "XMIND_CYCLE": return t("media.xmind.edit.cycle_blocked");
    case "XMIND_UNSAFE_URL": return t("media.xmind.edit.unsafe_url");
    default: return t("media.xmind.edit.op_failed");
  }
}

/** Builds the Phase 1 read-only topic detail inspector pane. */
export function buildReadonlyDetailPane(meta, onClose) {
  if (!meta) {
    return h("aside", { class: "iv-xmind-detail is-empty", "aria-label": t("media.xmind.detail_title") },
      h("p", { class: "iv-xmind-detail-hint" }, t("media.xmind.select_hint")));
  }
  const chips = [];
  if (meta.isFloating) chips.push(h("span", { class: "iv-xmind-chip is-float" }, t("media.xmind.floating")));
  if (meta.summaryCount > 0) chips.push(h("span", { class: "iv-xmind-chip" }, t("media.xmind.summary_count", { n: meta.summaryCount })));
  if (meta.boundaryCount > 0) chips.push(h("span", { class: "iv-xmind-chip" }, t("media.xmind.boundary_count", { n: meta.boundaryCount })));
  if (meta.hasImage) chips.push(h("span", { class: "iv-xmind-chip" }, t("media.xmind.has_image")));

  return h("aside", { class: "iv-xmind-detail", "aria-label": t("media.xmind.detail_title") },
    h("div", { class: "iv-xmind-detail-head" },
      h("strong", { class: "iv-xmind-detail-title" }, meta.title),
      h("button", { class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("action.close"), onclick: onClose }, icon("x", "sm"))),
    chips.length ? h("div", { class: "iv-xmind-chips" }, ...chips) : null,
    meta.labels.length ? h("div", { class: "iv-xmind-detail-sec" },
      h("div", { class: "iv-xmind-sec-label" }, t("media.xmind.labels")),
      h("div", { class: "iv-xmind-chips" }, ...meta.labels.map((lbl) => h("span", { class: "iv-xmind-chip is-label" }, lbl)))) : null,
    meta.markers.length ? h("div", { class: "iv-xmind-detail-sec" },
      h("div", { class: "iv-xmind-sec-label" }, t("media.xmind.markers")),
      h("div", { class: "iv-xmind-chips" }, ...meta.markers.map((mk) => h("span", { class: "iv-xmind-chip is-marker" }, mk)))) : null,
    meta.href ? h("div", { class: "iv-xmind-detail-sec" },
      h("div", { class: "iv-xmind-sec-label" }, t("media.xmind.link")),
      h("a", { class: "iv-xmind-link", href: meta.href, target: "_blank", rel: "noopener noreferrer" }, meta.href)) : null,
    meta.notes ? h("div", { class: "iv-xmind-detail-sec" },
      h("div", { class: "iv-xmind-sec-label" }, t("media.xmind.notes")),
      h("pre", { class: "iv-xmind-notes" }, meta.notes)) : null,
    !meta.notes && !meta.labels.length && !meta.markers.length && !meta.href && !chips.length
      ? h("p", { class: "iv-xmind-detail-hint" }, t("media.xmind.no_extra")) : null,
  );
}

/** Builds the Phase 2 editable topic detail form pane. */
export function buildEditDetailPane(meta, actions) {
  if (!meta) {
    return h("aside", { class: "iv-xmind-detail is-empty", "aria-label": t("media.xmind.detail_title") },
      h("p", { class: "iv-xmind-detail-hint" }, t("media.xmind.select_hint")));
  }
  const titleInput = h("input", { class: "iv-xmind-input", type: "text", value: meta.rawTitle, maxlength: "512", "aria-label": t("media.xmind.edit.field_title") });
  const notesInput = h("textarea", { class: "iv-xmind-textarea", rows: "4", "aria-label": t("media.xmind.notes") }, meta.notes);
  notesInput.value = meta.notes;
  const labelsInput = h("input", { class: "iv-xmind-input", type: "text", value: meta.labels.join(", "), placeholder: t("media.xmind.edit.csv_hint"), "aria-label": t("media.xmind.labels") });
  const markersInput = h("input", { class: "iv-xmind-input", type: "text", value: meta.markers.join(", "), placeholder: t("media.xmind.edit.csv_hint"), "aria-label": t("media.xmind.markers") });
  const hrefInput = h("input", { class: "iv-xmind-input", type: "url", value: meta.href, placeholder: "https://...", "aria-label": t("media.xmind.link") });

  const commitFields = () => {
    actions.commitMetadata(meta, {
      title: titleInput.value,
      notes: notesInput.value,
      labels: parseTagInput(labelsInput.value),
      markers: parseTagInput(markersInput.value),
      href: hrefInput.value,
    });
  };
  const onEnterCommit = (ev) => {
    if (ev.key === "Enter" && !ev.isComposing) { ev.preventDefault(); commitFields(); }
  };
  for (const el of [titleInput, labelsInput, markersInput, hrefInput]) el.addEventListener("keydown", onEnterCommit);

  return h("aside", { class: "iv-xmind-detail is-editing", "aria-label": t("media.xmind.detail_title") },
    h("div", { class: "iv-xmind-detail-head" },
      h("strong", { class: "iv-xmind-detail-title" }, t("media.xmind.detail_title")),
      h("button", { class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("action.close"), onclick: actions.onClose }, icon("x", "sm"))),
    h("div", { class: "iv-xmind-quick-actions" },
      h("button", { class: "btn sm ghost", type: "button", onclick: () => actions.addChild(meta.id) }, t("media.xmind.edit.add_child")),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => actions.addSibling(meta.id) }, t("media.xmind.edit.add_sibling")),
      h("button", { class: "btn sm ghost iv-xmind-danger", type: "button", disabled: meta.isRoot ? "disabled" : null, onclick: () => actions.deleteTopic(meta.id) }, t("media.xmind.edit.delete"))),
    h("label", { class: "iv-xmind-detail-sec" }, h("span", { class: "iv-xmind-sec-label" }, t("media.xmind.edit.field_title")), titleInput),
    h("label", { class: "iv-xmind-detail-sec" }, h("span", { class: "iv-xmind-sec-label" }, t("media.xmind.labels")), labelsInput),
    h("label", { class: "iv-xmind-detail-sec" }, h("span", { class: "iv-xmind-sec-label" }, t("media.xmind.markers")), markersInput),
    h("label", { class: "iv-xmind-detail-sec" }, h("span", { class: "iv-xmind-sec-label" }, t("media.xmind.link")), hrefInput),
    h("label", { class: "iv-xmind-detail-sec" }, h("span", { class: "iv-xmind-sec-label" }, t("media.xmind.notes")), notesInput),
    h("div", { class: "iv-xmind-detail-footer" },
      h("button", { class: "btn sm primary", type: "button", onclick: commitFields }, t("media.xmind.edit.apply_fields"))),
    h("p", { class: "iv-xmind-detail-hint" }, t("media.xmind.edit.shortcut_hint")),
  );
}
