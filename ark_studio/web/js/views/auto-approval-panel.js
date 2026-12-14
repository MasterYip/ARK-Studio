// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings > Project > Agents & AI: Compact Assistant Auto-Approval Policy Panel
// with progressive disclosure and View Details modal (Hard Redlines, Learned Preferences, Recent Activity).
import { h, clear } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import { openModal } from "../components.js";
import {
  getAutoApprovalConfig,
  patchAutoApprovalConfig,
  listAutoApprovalPreferences,
  createAutoApprovalPreference,
  updateAutoApprovalPreference,
  deleteAutoApprovalPreference,
  listAutoApprovalRecords,
  evaluateAutoApproval,
  cancelAutoApprovalRecord,
} from "../auto-approval-api.js";
import {
  THRESHOLD_PRESETS,
  COOLDOWN_OPTIONS,
  normalizeAutoApprovalConfig,
  matchingThresholdPreset,
  formatMatchChips,
  formatCooldownRemaining,
} from "../auto-approval-model.js";
import {
  AUTO_APPROVAL_CHANGED,
  emitAutoApprovalChanged,
  openUndoAutoApprovalModal,
} from "../auto-approval-ui.js";

const panelCache = new Map();

const AUTO_APPROVAL_MODES = ["off", "shadow", "auto"];

const DEFAULT_REDLINE_CODES = [
  "p0_importance",
  "explicit_human_tag",
  "high_risk_domain",
  "no_recommended_option",
  "open_comments_or_failed_checks",
  "consecutive_limit",
];

export function autoApprovalPanel(ctx) {
  const panel = h("section", {
    class: "panel settings-panel aa-settings-panel",
    "data-auto-approval-panel": "1",
  });
  const body = h("div", { class: "stack aa-panel-body" });
  const statusEl = h("span", { class: "settings-status" });
  const detailsBadgeEl = h("span", { class: "aa-details-badge", "data-aa-details-badge": "1" });
  const detailsBtn = h("button", {
    type: "button",
    class: "ghost-btn sm aa-details-btn",
    "data-aa-details-btn": "1",
    onclick: () => openDetailsModal(),
  }, icon("info", "xs"), h("span", null, t("auto_approval.details.btn")), detailsBadgeEl);

  panel.append(
    h("div", { class: "panel-head aa-panel-head" },
      h("div", { class: "aa-head-title" },
        h("h3", null, t("auto_approval.panel.title")),
        statusEl),
      detailsBtn),
    h("p", { class: "settings-lead aa-compact-lead" }, t("auto_approval.panel.lead")),
    body,
  );

  const projectId = () => ctx?.S?.project?.id || "";
  const cacheKey = () => projectId() || "_default";
  const toast = (msg, tone) => ctx?.toast?.(msg, tone);
  const lang = () => (getLang() === "zh" ? "zh" : "en");

  const cached = panelCache.get(cacheKey());
  let config = normalizeAutoApprovalConfig(cached?.config);
  let redlines = cached?.redlines || [];
  let preferences = cached?.preferences || [];
  let records = cached?.records || [];
  let canEdit = cached ? cached.canEdit : true;
  let saving = false;
  let evaluating = false;
  let detailsModalBody = null;

  const setStatus = (msg = "") => { statusEl.textContent = msg; };

  const syncCache = () => {
    panelCache.set(cacheKey(), { config, redlines, canEdit, preferences, records });
  };

  const resolvedRedlines = () => {
    if (redlines.length) {
      return redlines.map((r) => ({
        code: r.code,
        label: lang() === "zh"
          ? (r.label_zh || r.label_en || t(`auto_approval.redlines.item.${r.code}`))
          : (r.label_en || r.label_zh || t(`auto_approval.redlines.item.${r.code}`)),
      }));
    }
    return DEFAULT_REDLINE_CODES.map((code) => ({
      code,
      label: t(`auto_approval.redlines.item.${code}`),
    }));
  };

  const updateDetailsBadge = () => {
    detailsBadgeEl.textContent = t("auto_approval.details.badge", {
      redlines: resolvedRedlines().length,
      prefs: preferences.length,
      records: records.length,
    });
  };

  const refreshViews = () => {
    updateDetailsBadge();
    if (panel.isConnected) render();
    if (detailsModalBody?.isConnected) renderDetailsContent(detailsModalBody);
  };

  const loadAll = async () => {
    const pid = projectId();
    try {
      const [cfgRes, prefRes, recRes] = await Promise.all([
        getAutoApprovalConfig(pid),
        listAutoApprovalPreferences(pid),
        listAutoApprovalRecords({ limit: 40 }, pid),
      ]);
      config = normalizeAutoApprovalConfig(cfgRes?.config);
      redlines = Array.isArray(cfgRes?.redlines) ? cfgRes.redlines : [];
      canEdit = cfgRes?.can_edit !== false;
      preferences = Array.isArray(prefRes?.preferences) ? prefRes.preferences : [];
      records = Array.isArray(recRes?.records) ? recRes.records : [];
      syncCache();
      refreshViews();
    } catch (err) {
      setStatus(err?.message || t("auto_approval.toast.error"));
    }
  };

  const saveConfig = async (nextPatch = null) => {
    if (!canEdit || saving) return;
    saving = true;
    setStatus(t("auto_approval.panel.saving"));
    try {
      const payload = nextPatch || {
        mode: config.mode,
        threshold: config.threshold,
        cooldown_sec: config.cooldown_sec,
        max_consecutive_auto: config.max_consecutive_auto,
        allowed_kinds: config.allowed_kinds,
      };
      const res = await patchAutoApprovalConfig(payload, projectId());
      config = normalizeAutoApprovalConfig(res?.config || config);
      syncCache();
      setStatus(t("auto_approval.panel.saved"));
      toast(t("auto_approval.panel.saved"), "ok");
      emitAutoApprovalChanged(projectId());
      refreshViews();
    } catch (err) {
      setStatus(err?.message || t("auto_approval.toast.error"));
      toast(err?.message || t("auto_approval.toast.error"), "err");
    } finally {
      saving = false;
    }
  };

  const openEditPrefModal = (pref = null, { returnToDetails = false } = {}) => {
    const isNew = !pref;
    const ruleArea = h("textarea", {
      class: "input aa-rule-textarea",
      rows: 3,
      "data-aa-pref-edit-text": "1",
      placeholder: t("auto_approval.modal.rule_placeholder"),
    });
    ruleArea.value = pref?.rule_text || "";

    const polaritySel = h("select", { class: "input", "data-aa-pref-edit-polarity": "1" },
      h("option", { value: "positive" }, t("auto_approval.pref.polarity_positive")),
      h("option", { value: "negative" }, t("auto_approval.pref.polarity_negative")));
    polaritySel.value = pref?.polarity || "positive";

    const branchInput = h("input", {
      class: "input",
      type: "text",
      value: (pref?.match?.branches || []).join(", "),
      placeholder: t("auto_approval.pref.branches_placeholder"),
    });
    const tagsInput = h("input", {
      class: "input",
      type: "text",
      value: (pref?.match?.tags || []).join(", "),
      placeholder: t("auto_approval.pref.tags_placeholder"),
    });

    openModal({
      title: isNew ? t("auto_approval.pref.add_title") : t("auto_approval.pref.edit_title"),
      body: h("div", { class: "aa-modal-body" },
        h("label", { class: "aa-field-label" },
          h("span", null, t("auto_approval.pref.polarity_label")),
          polaritySel),
        h("label", { class: "aa-field-label" },
          h("span", null, t("auto_approval.modal.rule_label")),
          ruleArea),
        h("div", { class: "aa-grid-2" },
          h("label", { class: "aa-field-label" },
            h("span", null, t("auto_approval.pref.branches_label")),
            branchInput),
          h("label", { class: "aa-field-label" },
            h("span", null, t("auto_approval.pref.tags_label")),
            tagsInput))),
      onClose: returnToDetails ? () => openDetailsModal() : null,
      actions: [
        { label: t("action.cancel"), ghost: true },
        {
          label: t("action.save"),
          primary: true,
          close: true,
          onClick: async () => {
            const text = ruleArea.value.trim();
            if (!text) {
              toast(t("auto_approval.modal.rule_required"), "err");
              return false;
            }
            const splitList = (v) => String(v || "").split(/[,，]/).map((s) => s.trim()).filter(Boolean);
            const match = {
              ...(pref?.match || {}),
              branches: splitList(branchInput.value),
              tags: splitList(tagsInput.value),
            };
            try {
              if (isNew) {
                const res = await createAutoApprovalPreference({
                  polarity: polaritySel.value,
                  rule_text: text,
                  match,
                  enabled: true,
                }, projectId());
                preferences = Array.isArray(res?.preferences) ? res.preferences : preferences;
              } else {
                const res = await updateAutoApprovalPreference(pref.id, {
                  polarity: polaritySel.value,
                  rule_text: text,
                  match,
                }, projectId());
                preferences = Array.isArray(res?.preferences) ? res.preferences : preferences;
              }
              syncCache();
              toast(t("auto_approval.toast.pref_saved"), "ok");
              refreshViews();
            } catch (err) {
              toast(err?.message || t("auto_approval.toast.error"), "err");
              return false;
            }
          },
        },
      ],
    });
  };

  const renderDetailsContent = (container) => {
    clear(container);
    const items = resolvedRedlines();

    const redlinesSection = h("div", { class: "aa-section-card aa-redlines-card", "data-aa-redlines": "1" },
      h("div", { class: "aa-section-head" },
        h("span", { class: "aa-section-title" }, icon("shield", "xs"), " ", t("auto_approval.redlines.title")),
        h("span", { class: "aa-immutable-badge" }, t("auto_approval.redlines.immutable"))),
      h("ul", { class: "aa-redlines-list" },
        ...items.map((r) => h("li", null,
          h("code", { class: "aa-redline-code" }, r.code),
          h("span", null, r.label)))));

    const prefRows = preferences.length
      ? preferences.map((p) => {
        const isNeg = p.polarity === "negative";
        const toggleBox = h("input", {
          type: "checkbox",
          checked: Boolean(p.enabled),
          "data-aa-pref-toggle": p.id,
          onchange: async () => {
            try {
              const res = await updateAutoApprovalPreference(p.id, { enabled: toggleBox.checked }, projectId());
              preferences = Array.isArray(res?.preferences) ? res.preferences : preferences;
              syncCache();
              refreshViews();
            } catch (err) {
              toast(err?.message || t("auto_approval.toast.error"), "err");
            }
          },
        });
        const chips = formatMatchChips(p.match);
        return h("div", {
          class: `aa-pref-row${isNeg ? " is-negative" : " is-positive"}${p.enabled ? "" : " is-disabled"}`,
          "data-aa-pref-id": p.id,
        },
        h("div", { class: "aa-pref-top" },
          h("label", { class: "aa-pref-switch", title: t("auto_approval.pref.toggle") }, toggleBox),
          h("span", { class: `aa-polarity-badge ${isNeg ? "is-negative" : "is-positive"}` },
            t(isNeg ? "auto_approval.pref.badge_negative" : "auto_approval.pref.badge_positive")),
          p.source_uid ? h("code", { class: "sf-uid" }, p.source_uid) : null,
          h("span", { class: "muted aa-hits" }, t("auto_approval.pref.hits", { n: p.hits || 0 })),
          h("div", { class: "aa-pref-actions" },
            h("button", {
              type: "button",
              class: "ghost-btn xs",
              "data-aa-pref-edit": p.id,
              onclick: () => openEditPrefModal(p, { returnToDetails: true }),
            }, icon("edit", "xs")),
            h("button", {
              type: "button",
              class: "ghost-btn xs",
              "data-aa-pref-delete": p.id,
              onclick: async () => {
                try {
                  const res = await deleteAutoApprovalPreference(p.id, projectId());
                  preferences = Array.isArray(res?.preferences) ? res.preferences : preferences;
                  syncCache();
                  toast(t("auto_approval.toast.pref_deleted"), "ok");
                  refreshViews();
                } catch (err) {
                  toast(err?.message || t("auto_approval.toast.error"), "err");
                }
              },
            }, icon("trash", "xs")))),
        h("p", { class: "aa-pref-text" }, p.rule_text),
        chips.length ? h("div", { class: "aa-chip-row" },
          ...chips.map((c) => h("span", { class: "aa-scope-chip" }, c))) : null);
      })
      : [h("p", { class: "muted aa-empty" }, t("auto_approval.pref.empty"))];

    const prefsSection = h("div", { class: "aa-section-card", "data-aa-prefs-section": "1" },
      h("div", { class: "aa-section-head" },
        h("span", { class: "aa-section-title" }, t("auto_approval.pref.title", { n: preferences.length })),
        h("button", {
          type: "button",
          class: "ghost-btn sm",
          "data-aa-pref-add": "1",
          onclick: () => openEditPrefModal(null, { returnToDetails: true }),
        }, icon("plus", "xs"), " ", t("auto_approval.pref.add_btn"))),
      h("p", { class: "muted aa-hint" }, t("auto_approval.pref.lead")),
      h("div", { class: "stack tight" }, ...prefRows));

    const recRows = records.length
      ? records.slice(0, 20).map((r) => {
        const cd = r.status === "pending_cooldown" ? formatCooldownRemaining(r.execute_at) : null;
        return h("div", { class: `aa-rec-row is-${r.status}`, "data-aa-rec-row": r.id },
          h("div", { class: "aa-rec-head" },
            h("span", { class: `aa-rec-status is-${r.status}` }, t(`auto_approval.status.${r.status}`)),
            h("code", { class: "sf-uid" }, r.target_ref),
            h("strong", { class: "aa-rec-title" }, r.title || r.target_ref),
            h("span", { class: "aa-strip-conf" }, `${r.confidence || 0}%`),
            r.status === "pending_cooldown" ? h("button", {
              type: "button",
              class: "aa-inline-btn is-danger",
              "data-aa-rec-cancel": r.id,
              onclick: async () => {
                try {
                  await cancelAutoApprovalRecord(r.id, projectId());
                  toast(t("auto_approval.toast.cancelled"), "ok");
                  emitAutoApprovalChanged(projectId());
                  await loadAll();
                } catch (err) {
                  toast(err?.message || t("auto_approval.toast.error"), "err");
                }
              },
            }, icon("stop", "xs"), " ", t("auto_approval.action.cancel_now"), cd ? ` (${cd.label})` : "") : null,
            r.status === "executed" ? h("button", {
              type: "button",
              class: "aa-inline-btn is-undo",
              "data-aa-rec-undo": r.id,
              onclick: () => openUndoAutoApprovalModal(r, {
                projectId: projectId(),
                toast,
                onUndone: loadAll,
                onClose: () => openDetailsModal(),
              }),
            }, icon("reply", "xs"), " ", t("auto_approval.action.undo")) : null),
          r.rationale ? h("p", { class: "muted aa-rec-rationale" }, r.rationale) : null);
      })
      : [h("p", { class: "muted aa-empty" }, t("auto_approval.records.empty"))];

    const recsSection = h("div", { class: "aa-section-card", "data-aa-records-section": "1" },
      h("div", { class: "aa-section-head" },
        h("span", { class: "aa-section-title" }, t("auto_approval.records.title", { n: records.length })),
        h("button", {
          type: "button",
          class: "ghost-btn xs",
          "data-aa-rec-refresh": "1",
          onclick: () => loadAll(),
        }, icon("refresh", "xs"), " ", t("action.refresh"))),
      h("div", { class: "stack tight" }, ...recRows));

    const summaryBar = h("div", { class: "aa-details-summary" },
      h("button", {
        type: "button",
        class: "aa-summary-pill is-redline",
        onclick: () => redlinesSection.scrollIntoView?.({ behavior: "smooth", block: "nearest" }),
      }, icon("shield", "xs"), " ", t("auto_approval.details.summary_redlines", { n: items.length })),
      h("button", {
        type: "button",
        class: "aa-summary-pill",
        onclick: () => prefsSection.scrollIntoView?.({ behavior: "smooth", block: "nearest" }),
      }, t("auto_approval.details.summary_prefs", { n: preferences.length })),
      h("button", {
        type: "button",
        class: "aa-summary-pill",
        onclick: () => recsSection.scrollIntoView?.({ behavior: "smooth", block: "nearest" }),
      }, t("auto_approval.details.summary_records", { n: records.length })));

    container.append(summaryBar, redlinesSection, prefsSection, recsSection);
  };

  const openDetailsModal = () => {
    const content = h("div", { class: "aa-details-modal", "data-aa-details-modal": "1" });
    detailsModalBody = content;
    renderDetailsContent(content);
    openModal({
      title: t("auto_approval.details.modal_title"),
      wide: true,
      body: content,
      actions: [{ spacer: true }, { label: t("action.close"), ghost: true }],
      onClose: () => {
        if (detailsModalBody === content) detailsModalBody = null;
      },
    });
  };

  const render = () => {
    clear(body);
    updateDetailsBadge();
    const disabled = !canEdit;
    const isOff = config.mode === "off";

    // 1. Slim 3-Mode Segmented Control + 1-line micro-hint
    const modeBar = h("div", { class: "aa-mode-bar", role: "radiogroup", "data-aa-mode-group": "1" },
      ...AUTO_APPROVAL_MODES.map((id) => h("button", {
        type: "button",
        role: "radio",
        "aria-checked": String(config.mode === id),
        class: `aa-mode-seg${config.mode === id ? " is-active" : ""} is-${id}`,
        "data-aa-mode": id,
        disabled,
        onclick: () => {
          if (config.mode === id) return;
          config.mode = id;
          saveConfig();
        },
      }, t(`auto_approval.mode.${id}`))));

    const evalBtn = !isOff ? h("button", {
      type: "button",
      class: "ghost-btn xs aa-eval-btn",
      "data-aa-eval-now": "1",
      disabled: evaluating,
      onclick: async () => {
        evaluating = true;
        render();
        try {
          const res = await evaluateAutoApproval({}, projectId());
          toast(t("auto_approval.toast.evaluated", { n: res?.evaluated || 0 }), "ok");
          emitAutoApprovalChanged(projectId());
          await loadAll();
        } catch (err) {
          toast(err?.message || t("auto_approval.toast.error"), "err");
        } finally {
          evaluating = false;
          render();
        }
      },
    }, icon("sparkles", "xs"), " ", evaluating ? t("auto_approval.action.evaluating") : t("auto_approval.action.evaluate_now")) : null;

    const modeMeta = h("div", { class: "aa-mode-meta" },
      h("span", { class: "muted aa-mode-desc", "data-aa-mode-desc": "1" }, t(`auto_approval.mode.${config.mode}_desc`)),
      evalBtn);

    if (isOff) {
      body.append(modeBar, modeMeta);
      return;
    }

    // 2. Unified compact config card (only shown when Shadow or Auto is active)
    const activePreset = matchingThresholdPreset(config.threshold);
    const thresholdBadge = h("span", { class: "aa-threshold-val", "data-aa-threshold-value": "1" }, `${config.threshold}`);
    const slider = h("input", {
      type: "range",
      class: "aa-slider",
      min: 0,
      max: 100,
      step: 1,
      value: String(config.threshold),
      disabled,
      "data-aa-threshold-slider": "1",
      oninput: () => {
        config.threshold = Number(slider.value);
        thresholdBadge.textContent = String(config.threshold);
      },
      onchange: () => saveConfig(),
    });
    const presetRow = h("div", { class: "aa-preset-row", "data-aa-presets": "1" },
      ...THRESHOLD_PRESETS.map((p) => h("button", {
        type: "button",
        class: `aa-pill-btn${activePreset === p.id ? " is-active" : ""}`,
        "data-aa-preset": p.id,
        disabled,
        onclick: () => {
          config.threshold = p.value;
          slider.value = String(p.value);
          thresholdBadge.textContent = String(p.value);
          saveConfig();
        },
      }, t(`auto_approval.preset.${p.id}`, { n: p.value }))));

    const thresholdRow = h("div", { class: "aa-cfg-row aa-cfg-threshold" },
      h("div", { class: "aa-cfg-head" },
        h("span", { class: "aa-cfg-label", title: t("auto_approval.threshold.hint") }, t("auto_approval.threshold.title")),
        h("div", { class: "aa-threshold-meta" }, presetRow, thresholdBadge)),
      slider);

    const cooldownRow = h("div", { class: "aa-cooldown-row", "data-aa-cooldown-group": "1" },
      ...COOLDOWN_OPTIONS.map((sec) => h("button", {
        type: "button",
        class: `aa-pill-btn${config.cooldown_sec === sec ? " is-active" : ""}`,
        "data-aa-cooldown": String(sec),
        disabled,
        onclick: () => { config.cooldown_sec = sec; saveConfig(); },
      }, t(`auto_approval.cooldown.s${sec}`))));

    const maxAutoInput = h("input", {
      type: "number",
      class: "input aa-num-input",
      min: 1,
      max: 100,
      value: String(config.max_consecutive_auto),
      disabled,
      onchange: () => {
        config.max_consecutive_auto = Math.max(1, Math.min(100, Number(maxAutoInput.value) || 10));
        saveConfig();
      },
    });

    const middleRow = h("div", { class: "aa-cfg-row aa-compact-grid-2" },
      h("div", { class: "aa-cfg-cell" },
        h("span", { class: "aa-cfg-label", title: t("auto_approval.cooldown.hint") }, t("auto_approval.cooldown.title")),
        cooldownRow),
      h("div", { class: "aa-cfg-cell" },
        h("span", { class: "aa-cfg-label", title: t("auto_approval.max_consecutive.hint") }, t("auto_approval.max_consecutive.title")),
        h("div", { class: "aa-streak-row" },
          maxAutoInput,
          h("span", { class: "muted aa-streak-meta" },
            t("auto_approval.max_consecutive.current", { n: config.consecutive_auto, max: config.max_consecutive_auto })))));

    const makeKindChip = (key) => {
      const box = h("input", {
        type: "checkbox",
        checked: Boolean(config.allowed_kinds[key]),
        disabled,
        "data-aa-kind": key,
        onchange: () => {
          config.allowed_kinds[key] = box.checked;
          saveConfig();
        },
      });
      return h("label", {
        class: `aa-kind-chip${config.allowed_kinds[key] ? " is-checked" : ""}`,
        title: t(`auto_approval.kinds.${key}`),
      }, box, h("span", null, t(`auto_approval.kinds.${key}_short`)));
    };

    const kindsRow = h("div", { class: "aa-cfg-row aa-cfg-kinds" },
      h("span", { class: "aa-cfg-label" }, t("auto_approval.kinds.title")),
      h("div", { class: "aa-kinds-inline" },
        makeKindChip("plan_approval"),
        makeKindChip("decision_recommended"),
        makeKindChip("delivery_acceptance")));

    const configCard = h("div", { class: "aa-config-card", "data-aa-config-card": "1" },
      thresholdRow,
      middleRow,
      kindsRow);

    body.append(modeBar, modeMeta, configCard);
  };

  const onExternalChange = () => {
    if (!panel.isConnected) {
      document.removeEventListener(AUTO_APPROVAL_CHANGED, onExternalChange);
      return;
    }
    loadAll();
  };
  document.addEventListener(AUTO_APPROVAL_CHANGED, onExternalChange);

  render();
  loadAll();

  return panel;
}
