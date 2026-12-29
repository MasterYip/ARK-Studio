// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings > Agents (project) and Settings > Personal AI (personal): the
// rules an external coding agent follows in this project (T-0053, T-1144, T-1148, T-1151).
// The main page shows a compact read-only summary of active preferences,
// custom rules count, required protocol, and prompt preview.  Clicking
// "Edit preferences" / "View preferences" opens the two-column modal in
// ./agent-rules-modal.js.  Model: ../agent-rules-model.js.
import { h, clear, append, copyText } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { api } from "../api.js";
import { setComposedRules } from "./onboarding.js";
import {
  ruleCategory, isRuleActive, scopeRules, requiredRules, draftFrom,
  ruleOrigin, cleanDraft, pickText, gitRepoOptions, ruleOutline,
} from "../agent-rules-model.js";
import {
  originPillClass, formatPreviewMeta, buildParamChips,
  customCategory, customDisplayTitle, inheritedProjectCustomRules,
  openAgentRulesModal,
} from "./agent-rules-modal.js";

export function agentRulesPanel(ctx, scope, { onDirtyChange = null } = {}) {
  const lang = getLang() === "zh" ? "zh" : "en";
  const panel = h("section", { class: "panel settings-panel agent-rules-panel", "data-agent-rules": scope });
  const body = h("div", { class: "stack" });
  const status = h("span", { class: "settings-status" });
  panel.append(
    h("div", { class: "panel-head" }, h("h3", null, t(`settings.agent_rules.title_${scope}`))),
    h("p", { class: "settings-lead" }, t(`settings.agent_rules.lead_${scope}`)),
    body);

  let reply = null;
  let draft = null;
  let savedSnap = "";
  let dirty = false;
  let repoOptions = [];
  const expandedRules = new Set();
  let refreshOpenModal = null;

  const snapDraft = (value) => JSON.stringify(cleanDraft(value || { rules: {}, custom: [] }));
  const syncDirty = () => {
    const next = Boolean(reply) && snapDraft(draft) !== savedSnap;
    if (next !== dirty) {
      dirty = next;
      onDirtyChange?.(dirty);
    }
  };
  let fullText = "";
  const previewMeta = h("div", { class: "muted", "data-agent-rules-version": "" });
  const previewOutline = h("div", { class: "agent-rules-outline", "data-agent-rules-outline": "" });

  const openFull = async () => {
    const { openModal } = await import("../components.js");
    const block = h("pre", { class: "code-box agent-rules-preview", "data-agent-rules-preview": "" }, fullText);
    openModal({
      title: t("settings.agent_rules.preview"), wide: true,
      body: h("div", { class: "agent-rules-full" }, previewMeta.cloneNode(true), block),
      actions: [
        { label: t("action.copy"), ghost: true, close: false, onClick: async () => {
          const ok = await copyText(fullText);
          status.textContent = t(ok ? "settings.agent_rules.copied" : "settings.clipboard_unavailable");
        } },
        { label: t("action.close"), primary: true },
      ],
    });
  };
  const fullButton = h("button", { class: "ghost-btn sm", type: "button", "data-agent-rules-full": "", onclick: openFull },
    t("settings.agent_rules.view_full"));

  const showPreview = (effective) => {
    const lines = effective?.lines?.[lang] || [];
    fullText = lines.join("\n");
    previewMeta.textContent = formatPreviewMeta(effective, fullText);
    const outline = ruleOutline(lines);
    previewOutline.textContent = [
      ...outline.groups.map((group) => (group.from === group.to ? `${group.prefix}${group.from}`
        : `${group.prefix}${group.from}–${group.prefix}${group.to}`)),
      t("settings.agent_rules.outline_lines", { n: outline.lines }),
    ].join(" · ");
  };

  const editable = () => scope === "personal" || Boolean(reply?.can_edit_project);

  const openPreferencesModal = async () => {
    if (!reply) return;
    await openAgentRulesModal({
      scope,
      lang,
      reply,
      draft,
      savedSnap,
      snapDraft,
      editable,
      previewMetaText: previewMeta.textContent,
      expandedRules,
      getRepoOptions: () => repoOptions,
      onRegisterRefresh: (fn, expected) => {
        if (fn === null) {
          if (refreshOpenModal === expected) refreshOpenModal = null;
        } else {
          refreshOpenModal = fn;
        }
      },
      onSaved: (nextReply) => {
        reply = nextReply;
        draft = draftFrom(reply, scope);
        savedSnap = snapDraft(draft);
        syncDirty();
        onDirtyChange?.(false);
        setComposedRules(ctx.S.project?.id || "", reply.effective);
        status.textContent = t("settings.agent_rules.saved", { version: reply.effective?.version || "" });
        render();
        showPreview(reply.effective);
      },
    });
  };

  const render = () => {
    clear(body);
    const catalog = reply.catalog;
    const disabled = !editable();
    const base = scope === "personal" ? (reply?.project || null) : null;
    const allPrefs = scopeRules(catalog, scope);
    const activeRules = allPrefs.filter((rule) => isRuleActive(draft, rule, base));
    const inheritedCustom = inheritedProjectCustomRules(reply, scope);
    const customCount = (draft.custom || []).length;
    const activeCount = activeRules.length + inheritedCustom.length;
    const totalCount = allPrefs.length + inheritedCustom.length;

    const editBtn = h("button", {
      class: disabled ? "btn sm ghost" : "btn sm primary",
      type: "button",
      "data-edit-preferences": "",
      onclick: openPreferencesModal,
    }, t(disabled ? "settings.agent_rules.view_prefs" : "settings.agent_rules.edit_prefs"));

    const summaryRows = activeRules.map((rule) => {
      const cat = ruleCategory(rule);
      const origin = scope === "personal" ? ruleOrigin(draft, rule, base) : "";
      const row = h("div", {
        "data-active-rule-summary": rule.id,
        style: { display: "flex", alignItems: "center", flexWrap: "wrap", gap: "6px",
          padding: "6px 2px", borderBottom: "1px solid var(--line-soft)" },
      });
      append(row, [
        h("span", { style: { fontSize: "var(--fs-sm)", fontWeight: "600", color: "var(--ink)" } },
          pickText(rule.title, lang)),
        h("span", { class: "pill", "data-rule-category": cat }, t(`settings.agent_rules.cat.${cat}`)),
        scope === "personal"
          ? h("span", { class: originPillClass(origin), "data-rule-origin": origin },
            t(`settings.agent_rules.origin_${origin}`))
          : null,
        rule.silent ? h("span", { class: "pill" }, t("settings.agent_rules.always_on")) : null,
        ...buildParamChips(rule, draft, base, lang),
      ]);
      return row;
    });

    for (const item of inheritedCustom) {
      const cat = customCategory(item);
      summaryRows.push(h("div", {
        "data-active-rule-summary": `project:${item.id}`,
        "data-inherited-custom": item.id,
        style: { display: "flex", alignItems: "center", flexWrap: "wrap", gap: "6px",
          padding: "6px 2px", borderBottom: "1px solid var(--line-soft)" },
      },
      h("span", { style: { fontSize: "var(--fs-sm)", fontWeight: "600", color: "var(--ink)" } },
        customDisplayTitle(item, lang)),
      h("span", { class: "pill", "data-rule-category": cat }, t(`settings.agent_rules.cat.${cat}`)),
      h("span", { class: originPillClass("project"), "data-rule-origin": "project" },
        t("settings.agent_rules.origin_project")),
      h("span", { class: "pill" }, t("settings.agent_rules.origin_custom"))));
    }

    const activeSummary = summaryRows.length
      ? h("div", { class: "stack", "data-agent-rules-active-summary": "", style: { gap: "0", borderTop: "1px solid var(--line-soft)" } }, summaryRows)
      : h("p", { class: "muted", "data-active-empty": "" }, t("settings.agent_rules.active_empty_summary"));

    const customMetaParts = [
      customCount > 0
        ? t("settings.agent_rules.custom_summary", { n: customCount })
        : t("settings.agent_rules.custom_none"),
    ];
    if (inheritedCustom.length > 0) {
      customMetaParts.push(t("settings.agent_rules.custom_inherited_summary", { n: inheritedCustom.length }));
    }
    const customSummary = h("p", {
      class: (customCount > 0 || inheritedCustom.length > 0) ? "" : "muted",
      "data-custom-rules-summary": "",
      style: { fontSize: "var(--fs-xs)", margin: "0" },
    }, customMetaParts.join(" · "));

    const headLeft = h("div", { style: { display: "inline-flex", alignItems: "center", gap: "8px", flexWrap: "wrap" } },
      h("span", null, t("settings.agent_rules.active_title")),
      h("span", { class: "pill", "data-active-count": "" }, `${activeCount}/${totalCount}`));
    const headRight = h("div", { style: { display: "inline-flex", alignItems: "center", gap: "8px", flexWrap: "wrap" } },
      status, editBtn);

    const required = h("details", { class: "agent-rules-required" },
      h("summary", null, t("settings.agent_rules.required", { n: requiredRules(catalog).length })),
      h("p", { class: "muted" }, t("settings.agent_rules.required_hint")),
      h("ol", null, requiredRules(catalog).map((rule) => h("li", null, h("b", null, pickText(rule.title, lang)), " ",
        h("span", { class: "muted" }, pickText(rule.text, lang))))));

    // dom.js append skips null children; the native Element.append would
    // print the "admin only" placeholder's null as the text "null".
    append(body, [
      h("div", { class: "settings-sub", style: { display: "flex", alignItems: "center", justifyContent: "space-between", gap: "8px", flexWrap: "wrap" } },
        headLeft, headRight),
      activeSummary,
      customSummary,
      disabled ? h("p", { class: "muted" }, t("settings.agent_rules.admin_only")) : null,
      required,
      h("div", { class: "agent-rules-summary" },
        h("div", null, h("div", { class: "physics-name" }, t("settings.agent_rules.preview")), previewMeta, previewOutline),
        fullButton)]);
  };

  if (ctx.S?.project?.id) {
    api.setupState().then((state) => {
      repoOptions = gitRepoOptions(state);
      if (reply) render();
      refreshOpenModal?.();
    }).catch(() => {});
  }
  api.agentRules().then((data) => {
    reply = data;
    draft = draftFrom(reply, scope);
    savedSnap = snapDraft(draft);
    syncDirty();
    render();
    showPreview(reply.effective);
  }).catch((err) => { body.append(h("p", { class: "muted" }, err.message)); });
  return panel;
}
