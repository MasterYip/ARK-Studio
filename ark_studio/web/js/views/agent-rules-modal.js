// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Two-column independent-scroll modal for editing or viewing agent preferences
// (split out of views/agent-rules-panel.js for T-1151).
// Left column: active preferences (catalog rules + own enabled custom rules +
// read-only inherited project custom rules in personal scope).
// Right column: preference library with inline "+ New preference" creator,
// category/filter/search toolbar, and scrolling card grid.
import { h, clear, append } from "../dom.js";
import { t } from "../i18n.js";
import { api } from "../api.js";
import {
  CATEGORY_ORDER, ruleCategory, isRuleActive, categoryCounts, filterLibraryRules,
  scopeRules, draftFrom, setEnabled, setParam, ruleParam, hasRuleEntry, ruleOrigin,
  resetRule, addCustom, updateCustom, removeCustom, cleanDraft, estimateTokens,
  pickText, listItems, toggleListItem,
} from "../agent-rules-model.js";

const TWO_COL_BREAKPOINT = 860;
const NEW_PREF_CATEGORIES = ["custom", "workflow", "records", "engineering", "compute", "other"];
const isWideViewport = () => (typeof window === "undefined" ? 1200 : window.innerWidth) >= TWO_COL_BREAKPOINT;

const S = {
  colTitle: { fontSize: "var(--fs-heading)", fontWeight: "var(--fw-semibold, 600)", lineHeight: "var(--lh-snug, 1.3)", color: "var(--ink)", margin: "0" },
  colHead: { display: "flex", alignItems: "center", justifyContent: "space-between", gap: "8px", minHeight: "32px" },
  note: { margin: "0", fontSize: "var(--fs-xs)" },
  row: { display: "flex", flexDirection: "column", gap: "6px", padding: "10px 0", borderBottom: "1px solid var(--line-soft)" },
  rowHead: { display: "flex", alignItems: "center", justifyContent: "space-between", gap: "8px", flexWrap: "wrap" },
  titleGroup: { display: "flex", alignItems: "center", flexWrap: "wrap", gap: "6px", flex: "1", minWidth: "0" },
  actions: { display: "inline-flex", alignItems: "center", gap: "6px", flex: "0 0 auto", flexWrap: "wrap" },
  title: { fontSize: "var(--fs-sm)", fontWeight: "600", color: "var(--ink)", lineHeight: "1.35", minWidth: "0" },
  desc: { fontSize: "var(--fs-xs)", color: "var(--sub)", lineHeight: "1.45" },
  descClamp: { fontSize: "var(--fs-xs)", color: "var(--sub)", lineHeight: "1.45", display: "-webkit-box", webkitLineClamp: "2", webkitBoxOrient: "vertical", overflow: "hidden" },
  cardHead: { display: "flex", alignItems: "flex-start", justifyContent: "space-between", gap: "8px" },
  cardFoot: { display: "flex", alignItems: "center", justifyContent: "space-between", gap: "6px", flexWrap: "wrap", marginTop: "auto" },
  inset: { display: "flex", flexDirection: "column", gap: "8px", padding: "10px 12px", borderRadius: "8px", border: "1px solid var(--line-soft)", background: "var(--bg2)" },
  formCard: { display: "flex", flexDirection: "column", gap: "8px", padding: "12px", borderRadius: "10px", border: "1px solid var(--line)", background: "var(--card)" },
  fieldRow: { display: "flex", gap: "8px", flexWrap: "wrap", alignItems: "flex-end" },
  fieldTitle: { flex: "1 1 160px", minWidth: "140px", margin: "0" },
  fieldCat: { flex: "0 0 150px", margin: "0" },
  groupHead: { display: "flex", alignItems: "center", gap: "6px", fontSize: "var(--fs-xs)", fontWeight: "600", color: "var(--sub)", marginTop: "4px" },
  grid: { display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(220px, 1fr))", gap: "10px" },
  inlineWrap: { display: "inline-flex", alignItems: "center", gap: "6px", flexWrap: "wrap" },
};

const cardStyle = (active) => ({
  display: "flex", flexDirection: "column", gap: "8px", padding: "12px", borderRadius: "10px", minWidth: "0",
  border: active ? "1px solid var(--line-soft)" : "1px solid var(--line)",
  background: active ? "var(--lane)" : "var(--card)",
  opacity: active ? "0.92" : "1",
});

function findModalBody(modalRoot) {
  const viaClosest = modalRoot.closest?.(".modal-body");
  if (viaClosest) return viaClosest;
  const parent = modalRoot.parentElement || modalRoot.parentNode;
  if (!parent) return null;
  if (parent.classList?.contains?.("modal-body")) return parent;
  return String(parent.className || "").split(/\s+/).includes("modal-body") ? parent : null;
}

export function applyModalLayout(wide, { modalEl, modalBodyEl, modalRoot, columnsEl, leftCol, rightCol, libraryScroll }) {
  if (modalEl) {
    Object.assign(modalEl.style, {
      width: "min(1160px, 94vw)", maxWidth: "94vw", maxHeight: wide ? "90vh" : "92vh",
      display: "flex", flexDirection: "column", overflow: "hidden",
    });
  }
  const apply = (el, styles) => { if (el) Object.assign(el.style, styles); };
  if (wide) {
    apply(modalBodyEl, { flex: "1 1 auto", minHeight: "0", display: "flex", flexDirection: "column", overflow: "hidden", overflowY: "hidden", padding: "14px 18px 8px" });
    apply(modalRoot, { display: "flex", flexDirection: "column", flex: "1 1 auto", minHeight: "0", overflow: "hidden", gap: "10px" });
    apply(columnsEl, { display: "grid", gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1.15fr)", flexDirection: "", gap: "18px", flex: "1 1 auto", height: "", maxHeight: "", minHeight: "0", overflow: "hidden", overflowY: "", paddingRight: "" });
    apply(leftCol, { display: "flex", flexDirection: "column", gap: "10px", minWidth: "0", minHeight: "0", overflowY: "auto", paddingRight: "10px", borderRight: "1px solid var(--line-soft)" });
    apply(rightCol, { display: "flex", flexDirection: "column", gap: "10px", minWidth: "0", minHeight: "0", overflow: "hidden" });
    apply(libraryScroll, { flex: "1 1 auto", minHeight: "0", overflowY: "auto", paddingRight: "6px" });
    return;
  }
  apply(modalBodyEl, { flex: "1 1 auto", minHeight: "0", display: "block", overflow: "auto", overflowY: "auto", padding: "12px 14px" });
  apply(modalRoot, { display: "flex", flexDirection: "column", flex: "none", minHeight: "", overflow: "visible", gap: "10px" });
  apply(columnsEl, { display: "flex", flexDirection: "column", gridTemplateColumns: "", gap: "14px", flex: "none", height: "", maxHeight: "", minHeight: "0", overflow: "visible", overflowY: "visible", paddingRight: "0" });
  apply(leftCol, { display: "flex", flexDirection: "column", gap: "10px", minWidth: "0", minHeight: "", overflowY: "visible", paddingRight: "0", borderRight: "" });
  apply(rightCol, { display: "flex", flexDirection: "column", gap: "10px", minWidth: "0", minHeight: "", overflow: "visible" });
  apply(libraryScroll, { flex: "none", minHeight: "", overflowY: "visible", paddingRight: "0" });
}

const truncate = (value, max = 28) => {
  const s = String(value || "").trim();
  return s.length > max ? `${s.slice(0, max - 1)}…` : s;
};

export const originPillClass = (origin) => (origin === "personal" ? "pill warn" : origin === "project" ? "pill ok" : "pill");
export const customCategory = (item) => ruleCategory({ id: item?.id, category: item?.category || "custom" });
export const customDisplayTitle = (item, lang) => pickText(item?.title, lang) || item?.id || "";
export const customDisplayText = (item, lang) => pickText(item?.text, lang);

export function inheritedProjectCustomRules(reply, scope) {
  if (scope !== "personal") return [];
  return (reply?.project?.custom || []).filter((item) => item && item.enabled !== false && String(item.text?.en || item.text?.zh || "").trim());
}

function paramDisplayValue(param, value) {
  if (param.multi) {
    const items = listItems(value);
    return !items.length || items.includes("all") ? t("settings.agent_rules.all_repos") : items.join(", ");
  }
  return param.choices?.length ? t(`settings.agent_rules.choice.${value}`) : String(value || "").trim();
}

const paramCountLabel = (rule) => {
  const n = (rule.params || []).length;
  return n === 1 ? t("settings.agent_rules.param_count_one") : n > 1 ? t("settings.agent_rules.params_count", { n }) : "";
};

export function ruleDescription(rule, active, lang, currentDraft = null, base = null) {
  if (active || !rule.off_text) {
    if (rule.text_by && rule.texts) {
      const param = (rule.params || []).find((p) => p.id === rule.text_by);
      const selected = param ? ruleParam(currentDraft, rule, param, base) : "";
      const picked = pickText(rule.texts[selected] || rule.texts[param?.default], lang);
      if (picked) return picked;
    }
    return rule.text?.en || rule.text?.zh ? pickText(rule.text, lang) : t("settings.agent_rules.silent_desc");
  }
  return pickText(rule.off_text, lang);
}

export const formatPreviewMeta = (effective, text) => t("settings.agent_rules.preview_meta", {
  version: effective?.version || "",
  tokens: estimateTokens(text),
});

export function buildParamChips(rule, currentDraft, base, lang) {
  const chips = [];
  for (const param of rule.params || []) {
    const val = paramDisplayValue(param, ruleParam(currentDraft, rule, param, base));
    if (val) chips.push(h("span", { class: "pill", "data-rule-param-summary": `${rule.id}.${param.id}` }, `${pickText(param.label, lang)}: ${truncate(val, 28)}`));
  }
  return chips;
}

function customMatchesLibrary(item, { query, category, origin, lang }) {
  if (category && category !== "all" && customCategory(item) !== category) return false;
  if (origin === "disabled" && item.enabled !== false) return false;
  if (origin && origin !== "all" && origin !== "disabled" && origin !== "personal") return false;
  const q = String(query || "").trim().toLowerCase();
  if (!q) return true;
  return [item.id || "", customDisplayTitle(item, lang), customDisplayText(item, lang)].join("\n").toLowerCase().includes(q);
}

function combinedCounts(allPrefs, customItems, modalDraft, base) {
  const counts = categoryCounts(allPrefs, modalDraft, base);
  for (const item of customItems || []) {
    const cat = customCategory(item);
    counts[cat].total += 1;
    if (item.enabled !== false) counts[cat].active += 1;
  }
  return counts;
}

function categorySelect(selectedValue, disabled, attrs, onChange) {
  const sel = h("select", { class: "select", disabled, ...attrs },
    NEW_PREF_CATEGORIES.map((cat) => h("option", { value: cat, selected: cat === selectedValue }, t(`settings.agent_rules.cat.${cat}`))));
  sel.addEventListener("change", () => onChange(sel.value));
  return sel;
}

export async function openAgentRulesModal({
  scope, lang, reply, draft, savedSnap, snapDraft, editable,
  previewMetaText, expandedRules, getRepoOptions, onSaved, onRegisterRefresh,
}) {
  const { openModal } = await import("../components.js");
  const disabled = !editable();
  const base = scope === "personal" ? (reply?.project || null) : null;
  const inheritedCustom = inheritedProjectCustomRules(reply, scope);
  const allPrefs = scopeRules(reply.catalog, scope);
  let modalDraft = draftFrom({ [scope]: draft }, scope);
  let modalCategory = "all";
  let modalQuery = "";
  let modalOrigin = "all";
  let modalPreviewTimer = 0;
  let showNewPrefForm = false;
  let newPref = { title: "", text: "", category: "custom", error: "" };
  const editingCustomIds = new Set();

  const modalStatus = h("span", { class: "settings-status", "data-modal-status": "" });
  const modalDirtyNote = h("span", { class: "pill warn", "data-modal-dirty": "" }, t("settings.agent_rules.unsaved_changes"));
  const modalPreviewMeta = h("div", { class: "muted", "data-modal-preview-meta": "" }, previewMetaText);
  const leftCol = h("div", { "data-modal-col": "active" });
  const libraryScroll = h("div", { "data-modal-library-scroll": "" });
  const rightCol = h("div", { "data-modal-col": "library", "data-modal-zone": "library" });
  const columnsEl = h("div", { "data-modal-columns": "1" }, leftCol, rightCol);
  const modalBarLeft = h("div", { style: { ...S.inlineWrap, gap: "8px" } });
  const modalBar = h("div", { style: { ...S.rowHead, flex: "0 0 auto", paddingTop: "8px", borderTop: "1px solid var(--line-soft)" } }, modalBarLeft, modalStatus);
  const modalRoot = h("div", { "data-agent-rules-modal": scope }, columnsEl, modalBar);

  const layoutEls = { modalEl: null, modalBodyEl: null, modalRoot, columnsEl, leftCol, rightCol, libraryScroll };
  const syncColumns = () => applyModalLayout(isWideViewport(), layoutEls);
  const onResize = () => {
    if (modalRoot.isConnected === false) window.removeEventListener?.("resize", onResize);
    else syncColumns();
  };
  const syncModalDirty = () => {
    clear(modalBarLeft);
    append(modalBarLeft, [modalPreviewMeta, snapDraft(modalDraft) !== savedSnap ? modalDirtyNote : null]);
  };
  const refreshModalPreview = () => {
    clearTimeout(modalPreviewTimer);
    modalPreviewTimer = setTimeout(async () => {
      try {
        const effective = (await api.previewAgentRules(scope, cleanDraft(modalDraft))).effective;
        modalPreviewMeta.textContent = formatPreviewMeta(effective, (effective?.lines?.[lang] || []).join("\n"));
      } catch (err) {
        modalStatus.textContent = err.message;
      }
    }, 250);
  };
  const findCustomIndex = (id) => (modalDraft.custom || []).findIndex((c) => c.id === id);

  const renderModal = () => {
    clear(leftCol);
    clear(rightCol);
    clear(libraryScroll);
    const customItems = modalDraft.custom || [];
    const activeCustomItems = customItems.filter((item) => item.enabled !== false);
    const counts = combinedCounts(allPrefs, customItems, modalDraft, base);
    const activeRules = allPrefs.filter((rule) => isRuleActive(modalDraft, rule, base));
    const activeCount = activeRules.length + activeCustomItems.length + inheritedCustom.length;
    const totalCount = allPrefs.length + customItems.length + inheritedCustom.length;
    const libraryGridHost = h("div", { class: "stack", "data-agent-rules-library": "", style: { gap: "10px" } });

    const commitAndRerender = () => { syncModalDirty(); renderModal(); refreshModalPreview(); };
    const deleteCustom = (id) => {
      const idx = findCustomIndex(id);
      if (idx < 0) return;
      editingCustomIds.delete(id);
      modalDraft = removeCustom(modalDraft, idx);
      commitAndRerender();
    };
    const toggleCustomEdit = (id) => {
      if (editingCustomIds.has(id)) editingCustomIds.delete(id);
      else editingCustomIds.add(id);
      renderModal();
    };
    const renderResetButton = (rule, origin) => {
      if (scope !== "personal" || origin !== "personal" || disabled) return null;
      const key = hasRuleEntry(base, rule) ? "settings.agent_rules.reset_to_project" : "settings.agent_rules.reset_to_default";
      return h("button", { class: "btn sm ghost", type: "button", "data-rule-reset": rule.id,
        onclick: () => { modalDraft = resetRule(modalDraft, rule); commitAndRerender(); } }, t(key));
    };

    const buildCustomEditor = (item, onLiveUpdate) => {
      const titleInput = h("input", { class: "input", value: pickText(item.title, lang), maxlength: 80, disabled,
        placeholder: t("settings.agent_rules.new_pref_title_ph"), "data-custom-title": item.id });
      const catSelect = categorySelect(customCategory(item), disabled, { "data-custom-category": item.id }, (nextCat) => {
        const idx = findCustomIndex(item.id);
        if (idx < 0) return;
        modalDraft = updateCustom(modalDraft, idx, { category: nextCat });
        commitAndRerender();
      });
      const area = h("textarea", { class: "textarea", rows: 2, disabled, maxlength: 600,
        placeholder: t("settings.agent_rules.new_pref_text_ph"), "data-custom-rule": item.id }, customDisplayText(item, lang));
      const patchField = (field, value) => {
        const idx = findCustomIndex(item.id);
        if (idx < 0) return;
        const cur = modalDraft.custom[idx];
        modalDraft = updateCustom(modalDraft, idx, { [field]: { en: cur[field]?.en || "", zh: cur[field]?.zh || "", [lang]: value } });
        syncModalDirty();
        onLiveUpdate(modalDraft.custom[idx]);
        refreshModalPreview();
      };
      titleInput.addEventListener("input", () => patchField("title", titleInput.value));
      area.addEventListener("input", () => patchField("text", area.value));
      return h("div", { style: S.inset },
        h("div", { style: S.fieldRow },
          h("label", { class: "field", style: S.fieldTitle }, h("span", null, t("settings.agent_rules.new_pref_title")), titleInput),
          h("label", { class: "field", style: S.fieldCat }, h("span", null, t("settings.agent_rules.new_pref_category")), catSelect)),
        h("label", { class: "field", style: { margin: "0" } }, h("span", null, t("settings.agent_rules.new_pref_text")), area),
        h("div", { style: S.rowHead },
          h("button", { class: "btn sm ghost", type: "button", "data-custom-delete": item.id, onclick: () => deleteCustom(item.id) }, t("settings.agent_rules.remove")),
          h("button", { class: "btn sm primary", type: "button", "data-custom-done": item.id, onclick: () => { editingCustomIds.delete(item.id); renderModal(); } }, t("settings.agent_rules.done_action"))));
    };

    const renderCustomCard = (item) => {
      const active = item.enabled !== false;
      const isEditing = !active && editingCustomIds.has(item.id);
      const titleEl = h("span", { style: S.title }, customDisplayTitle(item, lang));
      const descEl = h("div", { style: S.descClamp }, customDisplayText(item, lang));
      const footRight = h("div", { style: S.inlineWrap });
      if (!disabled) {
        footRight.append(
          h("button", { class: "btn sm ghost", type: "button", "data-custom-edit": item.id, onclick: () => toggleCustomEdit(item.id) },
            t(editingCustomIds.has(item.id) ? "settings.agent_rules.collapse" : "settings.agent_rules.edit_action")),
          h("button", { class: "btn sm ghost", type: "button", "data-custom-delete": item.id, onclick: () => deleteCustom(item.id) },
            t("settings.agent_rules.remove")),
        );
      }
      footRight.append(h("button", {
        class: active ? "btn sm ghost" : "btn sm primary", type: "button",
        "data-library-toggle": `custom:${item.id}`, "aria-pressed": active ? "true" : "false", disabled,
        onclick: () => {
          const idx = findCustomIndex(item.id);
          if (idx < 0) return;
          modalDraft = updateCustom(modalDraft, idx, { enabled: !active });
          commitAndRerender();
        },
      }, t(active ? "settings.agent_rules.enabled_state" : "settings.agent_rules.enable_action")));
      const parts = [h("div", { style: S.cardHead }, titleEl, h("span", { class: "pill" }, t("settings.agent_rules.origin_custom"))), descEl];
      if (isEditing) parts.push(buildCustomEditor(item, (u) => { titleEl.textContent = customDisplayTitle(u, lang); descEl.textContent = customDisplayText(u, lang); }));
      parts.push(h("div", { style: { ...S.cardFoot, justifyContent: "flex-end" } }, footRight));
      return h("div", { "data-library-card": `custom:${item.id}`, "data-library-active": active ? "true" : "false", style: cardStyle(active) }, ...parts);
    };

    const renderRuleCard = (rule) => {
      const active = isRuleActive(modalDraft, rule, base);
      const origin = ruleOrigin(modalDraft, rule, base);
      const originBadge = scope === "personal"
        ? (!active ? h("span", { class: originPillClass(origin), "data-rule-origin": origin }, t(`settings.agent_rules.origin_${origin}`))
          : (origin !== "default" ? h("span", { class: originPillClass(origin) }, t(`settings.agent_rules.origin_${origin}`)) : null))
        : null;
      const metaPill = paramCountLabel(rule) ? h("span", { class: "pill" }, paramCountLabel(rule))
        : (rule.silent ? h("span", { class: "pill" }, t("settings.agent_rules.always_on")) : null);
      const actionRight = rule.silent ? h("span", { class: "pill" }, t("settings.agent_rules.always_on"))
        : h("button", {
          class: active ? "btn sm ghost" : "btn sm primary", type: "button",
          "data-library-toggle": rule.id, "aria-pressed": active ? "true" : "false", disabled,
          onclick: () => { modalDraft = setEnabled(modalDraft, rule, !active, base); commitAndRerender(); },
        }, t(active ? "settings.agent_rules.enabled_state" : "settings.agent_rules.enable_action"));
      const headRow = h("div", { style: S.cardHead });
      append(headRow, [h("span", { style: S.title }, pickText(rule.title, lang)), originBadge]);
      const footRight = h("div", { style: S.inlineWrap });
      append(footRight, [!active ? renderResetButton(rule, origin) : null, actionRight]);
      const footRow = h("div", { style: S.cardFoot });
      append(footRow, [metaPill || h("span"), footRight]);
      return h("div", { "data-library-card": rule.id, "data-library-active": active ? "true" : "false", style: cardStyle(active) },
        headRow, h("div", { style: S.descClamp }, ruleDescription(rule, active, lang, modalDraft, base)), footRow);
    };

    const renderLibraryGrid = () => {
      clear(libraryGridHost);
      const currentCustom = modalDraft.custom || [];
      const liveCounts = combinedCounts(allPrefs, currentCustom, modalDraft, base);
      const filteredRules = filterLibraryRules(allPrefs, { query: modalQuery, category: modalCategory, origin: modalOrigin, lang, draft: modalDraft, base });
      const filteredCustom = currentCustom.filter((item) => customMatchesLibrary(item, { query: modalQuery, category: modalCategory, origin: modalOrigin, lang }));
      if (!filteredRules.length && !filteredCustom.length) {
        libraryGridHost.append(h("p", { class: "muted", "data-library-empty": "" }, t("settings.agent_rules.no_matches")));
        return;
      }
      const groups = new Map();
      const push = (cat, entry) => { if (!groups.has(cat)) groups.set(cat, []); groups.get(cat).push(entry); };
      for (const rule of filteredRules) push(ruleCategory(rule), { kind: "rule", data: rule });
      for (const item of filteredCustom) push(customCategory(item), { kind: "custom", data: item });
      for (const cat of CATEGORY_ORDER) {
        const entries = groups.get(cat);
        if (!entries?.length) continue;
        libraryGridHost.append(h("div", { class: "stack", "data-library-group": cat, style: { gap: "6px" } },
          h("div", { style: S.groupHead }, h("span", null, t(`settings.agent_rules.cat.${cat}`)), h("span", { class: "pill" }, `${liveCounts[cat].active}/${liveCounts[cat].total}`)),
          h("div", { style: S.grid }, entries.map((e) => (e.kind === "custom" ? renderCustomCard(e.data) : renderRuleCard(e.data))))));
      }
    };

    const renderParamControls = (rule, syncMeta, syncParamChips, syncDesc) => (rule.params || []).map((param) => {
      const value = ruleParam(modalDraft, rule, param, base);
      if (param.multi) {
        const options = [{ id: "all", name: t("settings.agent_rules.all_repos") }, ...(param.source === "git_repos" ? getRepoOptions() : [])];
        for (const item of listItems(value)) if (!options.some((o) => o.id === item)) options.push({ id: item, name: item });
        const chosen = new Set(listItems(value));
        return h("div", { class: "field" }, h("span", null, pickText(param.label, lang)),
          h("div", { class: "stack tight" }, options.map((option) => h("label", { class: "row tight" },
            h("input", { type: "checkbox", disabled, checked: chosen.has(option.id), "data-rule-param": `${rule.id}.${param.id}`, "data-list-item": option.id,
              onchange: (ev) => { modalDraft = setParam(modalDraft, rule, param, toggleListItem(ruleParam(modalDraft, rule, param, base), option.id, ev.target.checked), base); commitAndRerender(); } }),
            h("span", null, option.name)))));
      }
      const input = param.choices?.length
        ? h("select", { class: "select", disabled, "data-rule-param": `${rule.id}.${param.id}` },
          param.choices.map((choice) => h("option", { value: choice, selected: choice === value }, t(`settings.agent_rules.choice.${choice}`))))
        : h("input", { class: "input", value, maxlength: param.max || 200, disabled, "data-rule-param": `${rule.id}.${param.id}` });
      input.addEventListener(param.choices?.length ? "change" : "input", () => {
        modalDraft = setParam(modalDraft, rule, param, input.value, base);
        syncModalDirty(); syncMeta(); syncParamChips(); syncDesc(); renderLibraryGrid(); refreshModalPreview();
      });
      return h("label", { class: "field" }, h("span", null, pickText(param.label, lang)), input);
    });

    const activeRuleRows = activeRules.map((rule) => {
      const cat = ruleCategory(rule);
      const isExpanded = expandedRules.has(rule.id);
      const hasParams = Boolean(rule.params?.length);
      const originBadge = scope === "personal" ? h("span") : null;
      const resetSlot = scope === "personal" ? h("span") : null;
      const paramChips = h("span", { style: { display: "inline-flex", flexWrap: "wrap", gap: "4px" } });
      const descEl = h("div", { class: "settings-toggle-desc", style: isExpanded ? S.desc : S.descClamp });
      const syncMeta = () => {
        if (scope !== "personal") return;
        const origin = ruleOrigin(modalDraft, rule, base);
        originBadge.className = originPillClass(origin);
        originBadge.setAttribute("data-rule-origin", origin);
        originBadge.textContent = t(`settings.agent_rules.origin_${origin}`);
        clear(resetSlot);
        const btn = renderResetButton(rule, origin);
        if (btn) resetSlot.append(btn);
      };
      const syncParamChips = () => { clear(paramChips); append(paramChips, buildParamChips(rule, modalDraft, base, lang)); };
      const syncDesc = () => { descEl.textContent = ruleDescription(rule, true, lang, modalDraft, base); };
      syncMeta(); syncParamChips(); syncDesc();
      const expandBtn = h("button", { class: "btn sm ghost", type: "button", "data-rule-configure": rule.id, "aria-expanded": isExpanded ? "true" : "false",
        onclick: () => { if (expandedRules.has(rule.id)) expandedRules.delete(rule.id); else expandedRules.add(rule.id); renderModal(); } },
      t(isExpanded ? "settings.agent_rules.collapse" : hasParams ? "settings.agent_rules.configure" : "settings.agent_rules.details"));
      const removeBtn = rule.silent || disabled ? null : h("button", { class: "btn sm ghost", type: "button", "data-rule-remove": rule.id,
        onclick: () => { modalDraft = setEnabled(modalDraft, rule, false, base); commitAndRerender(); } }, t("settings.agent_rules.remove_action"));
      const titleGroup = h("div", { style: S.titleGroup });
      append(titleGroup, [h("span", { style: S.title }, pickText(rule.title, lang)),
        h("span", { class: "pill", "data-rule-category": cat }, t(`settings.agent_rules.cat.${cat}`)),
        originBadge, rule.silent ? h("span", { class: "pill" }, t("settings.agent_rules.always_on")) : null, hasParams ? paramChips : null]);
      const actionsGroup = h("div", { style: S.actions });
      append(actionsGroup, [resetSlot, expandBtn, removeBtn]);
      const children = [h("div", { style: S.rowHead }, titleGroup, actionsGroup)];
      if (descEl.textContent) children.push(descEl);
      if (isExpanded) {
        const params = renderParamControls(rule, syncMeta, syncParamChips, syncDesc);
        if (params.length) children.push(h("div", { class: "agent-rule-params", style: S.inset }, ...params));
      }
      return h("div", { "data-active-rule": rule.id, style: S.row }, ...children);
    });

    const activeCustomRows = activeCustomItems.map((item) => {
      const cat = customCategory(item);
      const isEditing = editingCustomIds.has(item.id);
      const titleEl = h("span", { style: S.title }, customDisplayTitle(item, lang));
      const descEl = h("div", { style: isEditing ? S.desc : S.descClamp }, customDisplayText(item, lang));
      const titleGroup = h("div", { style: S.titleGroup }, titleEl,
        h("span", { class: "pill", "data-rule-category": cat }, t(`settings.agent_rules.cat.${cat}`)),
        h("span", { class: "pill" }, t("settings.agent_rules.origin_custom")));
      const actionsGroup = h("div", { style: S.actions });
      if (!disabled) {
        actionsGroup.append(
          h("button", { class: "btn sm ghost", type: "button", "data-custom-edit": item.id, onclick: () => toggleCustomEdit(item.id) },
            t(isEditing ? "settings.agent_rules.collapse" : "settings.agent_rules.edit_action")),
          h("button", { class: "btn sm ghost", type: "button", "data-rule-remove": `custom:${item.id}`,
            onclick: () => { const idx = findCustomIndex(item.id); if (idx < 0) return; editingCustomIds.delete(item.id); modalDraft = updateCustom(modalDraft, idx, { enabled: false }); commitAndRerender(); } },
          t("settings.agent_rules.remove_action")),
        );
      }
      const children = [h("div", { style: S.rowHead }, titleGroup, actionsGroup)];
      if (descEl.textContent) children.push(descEl);
      if (isEditing && !disabled) children.push(buildCustomEditor(item, (u) => { titleEl.textContent = customDisplayTitle(u, lang); descEl.textContent = customDisplayText(u, lang); renderLibraryGrid(); }));
      return h("div", { "data-active-rule": `custom:${item.id}`, style: S.row }, ...children);
    });

    const inheritedCustomRows = inheritedCustom.map((item) => h("div", {
      "data-active-rule": `project:${item.id}`, "data-inherited-custom": item.id, style: S.row,
    }, h("div", { style: S.titleGroup },
      h("span", { style: S.title }, customDisplayTitle(item, lang)),
      h("span", { class: "pill", "data-rule-category": customCategory(item) }, t(`settings.agent_rules.cat.${customCategory(item)}`)),
      h("span", { class: originPillClass("project"), "data-rule-origin": "project" }, t("settings.agent_rules.origin_project")),
      h("span", { class: "pill" }, t("settings.agent_rules.origin_custom"))),
    h("div", { style: S.descClamp }, customDisplayText(item, lang))));

    const allActiveRows = [...activeRuleRows, ...activeCustomRows, ...inheritedCustomRows];
    const activeList = allActiveRows.length
      ? h("div", { "data-agent-rules-active": "", style: { display: "flex", flexDirection: "column", borderTop: "1px solid var(--line-soft)" } }, allActiveRows)
      : h("p", { class: "muted", "data-active-empty": "" }, t("settings.agent_rules.active_empty"));

    const visibleCats = ["all", ...CATEGORY_ORDER.filter((cat) => (cat !== "other" && cat !== "custom") || counts[cat].total > 0)];
    const filterIds = scope === "personal" ? ["all", "disabled", "personal"] : ["all", "disabled"];
    const chipEls = (ids, activeId, attr, labelOf, onPick) => ids.map((id) => h("button", {
      class: activeId === id ? "chip on" : "chip", type: "button", [attr]: id, "aria-pressed": activeId === id ? "true" : "false", onclick: () => onPick(id),
    }, labelOf(id)));
    const syncChipList = (els, ids, activeId) => ids.forEach((id, i) => {
      els[i].className = activeId === id ? "chip on" : "chip";
      els[i].setAttribute("aria-pressed", activeId === id ? "true" : "false");
    });
    const catChipEls = chipEls(visibleCats, modalCategory, "data-category-chip",
      (cat) => (cat === "all" ? `${t("settings.agent_rules.cat.all")} ${activeRules.length + activeCustomItems.length}/${allPrefs.length + customItems.length}`
        : `${t(`settings.agent_rules.cat.${cat}`)} ${counts[cat].active}/${counts[cat].total}`),
      (cat) => { modalCategory = cat; syncChipList(catChipEls, visibleCats, modalCategory); renderLibraryGrid(); });
    const filterChipEls = chipEls(filterIds, modalOrigin, "data-library-filter",
      (id) => t(`settings.agent_rules.filter.${id}`),
      (id) => { modalOrigin = id; syncChipList(filterChipEls, filterIds, modalOrigin); renderLibraryGrid(); });
    const searchInput = h("input", { class: "input", type: "search", value: modalQuery, placeholder: t("settings.agent_rules.search_placeholder"),
      "data-library-search": "", style: { flex: "1 1 200px", minWidth: "160px", height: "32px" },
      oninput: () => { modalQuery = searchInput.value; renderLibraryGrid(); } });
    const toolbar = h("div", { "data-agent-rules-toolbar": "", style: S.inset },
      h("div", { class: "chips" }, catChipEls),
      h("div", { style: { display: "flex", flexWrap: "wrap", alignItems: "center", gap: "8px" } }, searchInput, h("div", { class: "chips" }, filterChipEls)));

    let newPrefForm = null;
    if (showNewPrefForm && !disabled) {
      const titleInput = h("input", { class: "input", value: newPref.title, maxlength: 80, placeholder: t("settings.agent_rules.new_pref_title_ph"), "data-new-pref-title": "", oninput: () => { newPref.title = titleInput.value; } });
      const textArea = h("textarea", { class: "textarea", rows: 2, maxlength: 600, placeholder: t("settings.agent_rules.new_pref_text_ph"), "data-new-pref-text": "", oninput: () => { newPref.text = textArea.value; } }, newPref.text);
      const errEl = h("span", { class: "settings-status", "data-new-pref-error": "" }, newPref.error);
      const resetNewPref = () => { showNewPrefForm = false; newPref = { title: "", text: "", category: "custom", error: "" }; };
      const submitNewPref = () => {
        const cleanTitle = String(titleInput.value || "").replace(/[\r\n]+/g, " ").trim();
        const cleanText = String(textArea.value || "").trim();
        newPref.title = titleInput.value; newPref.text = textArea.value;
        if (!cleanTitle || !cleanText) { newPref.error = t("settings.agent_rules.new_pref_required"); errEl.textContent = newPref.error; return; }
        modalDraft = addCustom(modalDraft, { title: cleanTitle, text: cleanText, category: newPref.category, lang });
        resetNewPref(); modalCategory = "all"; modalOrigin = "all"; commitAndRerender();
      };
      newPrefForm = h("div", { "data-new-pref-form": "", style: S.formCard },
        h("div", { style: S.fieldRow },
          h("label", { class: "field", style: S.fieldTitle }, h("span", null, t("settings.agent_rules.new_pref_title")), titleInput),
          h("label", { class: "field", style: S.fieldCat }, h("span", null, t("settings.agent_rules.new_pref_category")),
            categorySelect(newPref.category, false, { "data-new-pref-category": "" }, (val) => { newPref.category = val; }))),
        h("label", { class: "field", style: { margin: "0" } }, h("span", null, t("settings.agent_rules.new_pref_text")), textArea),
        h("div", { style: S.rowHead }, errEl, h("div", { style: S.inlineWrap },
          h("button", { class: "btn sm ghost", type: "button", "data-new-pref-cancel": "", onclick: () => { resetNewPref(); renderModal(); } }, t("action.cancel")),
          h("button", { class: "btn sm primary", type: "button", "data-new-pref-submit": "", onclick: submitNewPref }, t("settings.agent_rules.add_and_enable")))));
    }

    renderLibraryGrid();

    const zoneActive = h("div", { "data-modal-zone": "active", style: { display: "flex", flexDirection: "column", gap: "6px" } });
    append(zoneActive, [
      h("div", { style: S.colHead }, h("div", { style: { ...S.inlineWrap, gap: "8px" } },
        h("h4", { "data-modal-col-title": "active", style: S.colTitle }, t("settings.agent_rules.active_title")),
        h("span", { class: "pill", "data-active-count": "" }, `${activeCount}/${totalCount}`))),
      h("p", { class: "muted", "data-agent-rules-inherit-note": scope, style: S.note }, t(`settings.agent_rules.inherit_note_${scope}`)),
      disabled ? h("p", { class: "muted", style: S.note }, t("settings.agent_rules.admin_only")) : null,
      activeList,
    ]);
    const libTitleRow = h("div", { style: S.colHead });
    append(libTitleRow, [
      h("h4", { "data-modal-col-title": "library", style: S.colTitle }, t("settings.agent_rules.library_title")),
      disabled ? null : h("button", { class: showNewPrefForm ? "btn sm ghost" : "btn sm primary", type: "button", "data-library-add-pref": "",
        onclick: () => { showNewPrefForm = !showNewPrefForm; newPref.error = ""; renderModal(); } }, `+ ${t("settings.agent_rules.add_pref")}`),
    ]);
    const libraryHead = h("div", { style: { display: "flex", flexDirection: "column", gap: "6px", flex: "0 0 auto" } });
    append(libraryHead, [libTitleRow, h("p", { class: "muted", style: S.note }, t("settings.agent_rules.library_hint")), newPrefForm, toolbar]);
    leftCol.append(zoneActive);
    libraryScroll.append(libraryGridHost);
    append(rightCol, [libraryHead, libraryScroll]);
  };

  onRegisterRefresh(renderModal);
  syncModalDirty();
  renderModal();

  const actions = disabled ? [{ label: t("action.close"), primary: true }] : [
    { label: t("action.cancel"), ghost: true },
    { label: t("action.save"), primary: true, close: false,
      onClick: async (_event, close) => {
        modalStatus.textContent = "";
        try {
          onSaved(await api.saveAgentRules(scope, cleanDraft(modalDraft)));
          close(true);
        } catch (err) {
          modalStatus.textContent = err.message;
          return false;
        }
      } },
  ];

  openModal({
    title: t(disabled ? "settings.agent_rules.modal_title_project_readonly" : `settings.agent_rules.modal_title_${scope}`),
    wide: true,
    body: modalRoot,
    actions,
    onClose: () => {
      clearTimeout(modalPreviewTimer);
      if (typeof window !== "undefined") window.removeEventListener?.("resize", onResize);
      onRegisterRefresh(null, renderModal);
    },
  });
  layoutEls.modalEl = modalRoot.closest?.(".modal");
  layoutEls.modalBodyEl = findModalBody(modalRoot);
  syncColumns();
  if (typeof window !== "undefined") window.addEventListener?.("resize", onResize);
  actions.find((a) => a.primary && a.close === false)?._btn?.setAttribute?.("data-save-agent-rules", "");
}
