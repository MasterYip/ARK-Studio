// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tab 3 (Agent Style Customization Prompt + Personal Custom CSS + ark.style.v1 Pack)
// inside unified Style Design panel (T-0723 Phase 4, D-0587).

import { h, copyText, download } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { openModal } from "./components.js";
import {
  MAX_CUSTOM_CSS_BYTES,
  exportStylePack,
  importStylePack,
  utf8ByteLength,
  validateCustomCss,
} from "./style-tokens-model.js";
import { resolveEffectivePaletteForStyle } from "./style-custom-library.js";
import { buildAgentStylePrompt } from "./style-prompt-builder.js";

const CSS_SNIPPETS = [
  { key: "style.css.snip_accent", code: ":root {\n  --accent-glow: 0 6px 20px color-mix(in srgb, var(--accent) 32%, transparent);\n}\n" },
  { key: "style.css.snip_cards", code: ".sf-card, .panel {\n  border-width: 1.5px;\n}\n" },
  { key: "style.css.snip_headings", code: ".page-title, .sf-card-title {\n  letter-spacing: -0.025em;\n}\n" },
  { key: "style.css.snip_topbar", code: ".topbar {\n  border-bottom-width: 2px;\n}\n" },
];

/**
 * Create Tab 3: Agent Style Customization Prompt, Personal Custom CSS editor,
 * and ark.style.v1 JSON Style Pack Import/Export.
 */
export function createStyleCssTab({
  ctx,
  getDraft,
  getPalette,
  getActiveName,
  isModified,
  onCssChange,
  onPreviewCss,
  onImportPack,
} = {}) {
  const agentGoalInput = h("input", {
    class: "input",
    type: "text",
    "data-no-dirty": "",
    "data-style-agent-goal": "1",
    placeholder: t("style.agent.goal_placeholder"),
    "aria-label": t("style.agent.goal_placeholder"),
  });

  const buildCurrentAgentPrompt = () => buildAgentStylePrompt({
    lang: getLang(),
    style: getDraft(),
    palette: getPalette(),
    activeName: getActiveName?.() || "",
    isModified: Boolean(isModified?.()),
    userGoal: agentGoalInput.value,
  });

  const copyAgentPrompt = async () => {
    const prompt = buildCurrentAgentPrompt();
    await copyText(prompt);
    ctx.toast(t("style.agent.copied"), "ok");
    return prompt;
  };

  const openAgentPromptPreview = () => {
    const prompt = buildCurrentAgentPrompt();
    const area = h("textarea", {
      class: "style-prompt-preview",
      readonly: true,
      "data-style-prompt-textarea": "1",
      "aria-label": t("style.agent.title"),
    }, prompt);
    openModal({
      title: t("style.agent.title"),
      wide: true,
      body: h("div", { class: "stack" },
        h("p", { class: "settings-lead" }, t("style.agent.hint")),
        area,
        h("div", { class: "style-actions-row" },
          h("button", {
            class: "primary-btn",
            type: "button",
            "data-style-prompt-modal-copy": "1",
            onclick: async () => { await copyText(area.value); ctx.toast(t("style.agent.copied"), "ok"); },
          }, icon("copy", "sm"), t("style.agent.copy_btn")))),
    });
  };

  const cssArea = h("textarea", {
    class: "style-css-editor",
    spellcheck: "false",
    "data-style-css-input": "1",
    placeholder: t("style.css.placeholder"),
    "aria-label": t("style.css.title"),
  });
  const cssByteLabel = h("span", { class: "style-control-val" });
  const cssStatus = h("div", { class: "style-css-status", role: "status" });

  const syncCssStatus = () => {
    const raw = cssArea.value;
    const bytes = utf8ByteLength(raw);
    cssByteLabel.textContent = `${bytes} / ${MAX_CUSTOM_CSS_BYTES} B`;
    const check = validateCustomCss(raw);
    if (!check.ok) {
      cssStatus.className = "style-css-status is-error";
      cssStatus.textContent = check.line ? `L${check.line}: ${check.error}` : check.error;
    } else if (check.warnings.length) {
      cssStatus.className = "style-css-status is-warn";
      cssStatus.textContent = check.warnings[0];
    } else if (raw.trim()) {
      cssStatus.className = "style-css-status is-ok";
      cssStatus.textContent = t("style.css.valid");
    } else {
      cssStatus.className = "style-css-status";
      cssStatus.textContent = t("style.css.empty_hint");
    }
    return check;
  };

  cssArea.addEventListener("input", () => {
    getDraft().custom_css = cssArea.value;
    syncCssStatus();
    onCssChange?.();
  });

  const buildCurrentPack = () => {
    const cur = getDraft();
    const effPal = resolveEffectivePaletteForStyle(cur, getPalette());
    return exportStylePack({
      meta: { id: cur.active_custom_id || cur.preset, name: getActiveName?.() || cur.preset, author: ctx.S.session?.user || "" },
      style: cur,
      palette: effPal,
    });
  };

  const openImportDialog = () => {
    const area = h("textarea", {
      class: "style-pack-textarea",
      placeholder: t("style.pack.import_placeholder"),
      "aria-label": t("style.pack.import"),
    });
    const fileInput = h("input", {
      type: "file",
      accept: ".json,application/json",
      onchange: async () => {
        const f = fileInput.files?.[0];
        if (!f) return;
        area.value = await f.text();
      },
    });
    const modal = openModal({
      title: t("style.pack.import"),
      body: h("div", { class: "stack" },
        h("p", { class: "settings-lead" }, t("style.pack.import_hint")),
        fileInput,
        area,
        h("div", { class: "style-actions-row" },
          h("button", {
            class: "primary-btn",
            type: "button",
            onclick: () => {
              const res = importStylePack(area.value);
              if (!res.ok) { ctx.toast(res.error, "err"); return; }
              onImportPack?.(res);
              if (res.warnings.length) ctx.toast(res.warnings[0], "");
              else ctx.toast(t("style.pack.imported", { name: res.meta.name }), "ok");
              modal?.close?.();
            },
          }, t("style.pack.apply_import")))),
    });
  };

  const el = h("div", { class: "stack", "data-style-css-tab": "1" },
    h("div", { class: "style-sub-box style-agent-box", "data-style-agent-box": "1" },
      h("div", { class: "style-sub-head" },
        h("span", { class: "style-sub-title" }, icon("sparkles", "sm"), " ", t("style.agent.title")),
        h("div", { class: "style-actions-row" },
          h("button", {
            class: "primary-btn sm",
            type: "button",
            "data-style-copy-agent-prompt": "1",
            onclick: copyAgentPrompt,
          }, icon("copy", "sm"), t("style.agent.copy_btn")),
          h("button", {
            class: "ghost-btn sm",
            type: "button",
            "data-style-preview-agent-prompt": "1",
            onclick: openAgentPromptPreview,
          }, icon("eye", "sm"), t("style.agent.preview_btn")))),
      h("p", { class: "style-safe-note" }, t("style.agent.hint")),
      agentGoalInput),
    h("div", { class: "style-sub-box", "data-style-css-section": "1" },
      h("div", { class: "style-sub-head" },
        h("span", { class: "style-sub-title" }, t("style.css.title")),
        cssByteLabel),
      h("p", { class: "style-safe-note" }, t("style.css.policy_hint")),
      h("div", { class: "style-snippets" },
        ...CSS_SNIPPETS.map((item) => h("button", {
          class: "ghost-btn sm",
          type: "button",
          onclick: () => {
            const sep = cssArea.value && !cssArea.value.endsWith("\n") ? "\n" : "";
            cssArea.value = `${cssArea.value}${sep}${item.code}`;
            getDraft().custom_css = cssArea.value;
            syncCssStatus();
            onCssChange?.();
          },
        }, t(item.key)))),
      cssArea,
      cssStatus,
      h("div", { class: "style-actions-row" },
        h("button", {
          class: "btn sm",
          type: "button",
          "data-style-preview-css": "1",
          onclick: () => {
            const check = syncCssStatus();
            if (!check.ok) { ctx.toast(check.error, "err"); return; }
            onPreviewCss?.();
            ctx.toast(t("style.css.preview_applied"), "ok");
          },
        }, icon("play", "sm"), t("style.css.preview")),
        h("button", {
          class: "ghost-btn sm",
          type: "button",
          "data-style-clear-css": "1",
          onclick: () => {
            getDraft().custom_css = "";
            cssArea.value = "";
            syncCssStatus();
            onCssChange?.({ applyPreview: true });
          },
        }, icon("trash", "sm"), t("style.css.clear")))),
    h("div", { class: "style-sub-box", "data-style-pack-section": "1" },
      h("div", { class: "style-sub-head" },
        h("span", { class: "style-sub-title" }, t("style.pack.title")),
        h("div", { class: "style-actions-row" },
          h("button", {
            class: "ghost-btn sm",
            type: "button",
            "data-style-export-copy": "1",
            onclick: async () => {
              await copyText(JSON.stringify(buildCurrentPack(), null, 2));
              ctx.toast(t("style.pack.copied"), "ok");
            },
          }, icon("copy", "sm"), t("style.pack.copy")),
          h("button", {
            class: "ghost-btn sm",
            type: "button",
            "data-style-export-download": "1",
            onclick: () => {
              const pack = buildCurrentPack();
              download(`${pack.meta.id || "ark-style"}.ark-style.json`, JSON.stringify(pack, null, 2), "application/json");
            },
          }, icon("download", "sm"), t("style.pack.download")),
          h("button", {
            class: "ghost-btn sm",
            type: "button",
            "data-style-import": "1",
            onclick: openImportDialog,
          }, icon("upload", "sm"), t("style.pack.import")))),
      h("p", { class: "style-safe-note" }, t("style.pack.hint"))));

  const sync = () => {
    cssArea.value = getDraft().custom_css || "";
    syncCssStatus();
  };

  sync();
  return { el, sync, syncCssStatus, copyAgentPrompt };
}
