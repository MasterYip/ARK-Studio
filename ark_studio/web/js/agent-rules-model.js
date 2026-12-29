// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for the agent rules settings (views/agent-rules-panel.js).
// The server owns the catalog and the composition (internal/agentrules);
// this module only edits one scope's draft settings:
//   { rules: { <id>: { enabled?: bool, params?: { <param>: string } } },
//     custom: [{ id, enabled, title?: { en, zh }, category?: string, text: { en, zh } }] }

export const CATEGORY_ORDER = ["workflow", "records", "engineering", "compute", "custom", "other"];

/** Fallback category map for older servers or test fixtures lacking rule.category. */
export const CATEGORY_BY_ID = {
  "plan-approval": "workflow",
  "review-groups": "workflow",
  "parallel-subagents": "workflow",
  "summary-comment": "workflow",
  language: "records",
  "progress-format": "records",
  "task-folder": "records",
  "plain-copy": "records",
  "plain-acceptance-summary": "records",
  "evidence-command": "records",
  "git-push": "engineering",
  "test-gate": "engineering",
  "deploy-policy": "engineering",
  "taskspace-git-sync": "engineering",
  "external-queue": "compute",
  "worker-model": "compute",
  "no-kill-by-name": "compute",
};

const KNOWN_CATEGORIES = new Set(CATEGORY_ORDER);

/** Preference rule category (falls back to CATEGORY_BY_ID, then "other"). */
export function ruleCategory(rule) {
  const explicit = rule?.category;
  if (explicit && KNOWN_CATEGORIES.has(explicit)) return explicit;
  return CATEGORY_BY_ID[rule?.id] || "other";
}

export function pickText(text, lang) {
  if (!text) return "";
  return (lang === "zh" ? text.zh || text.en : text.en || text.zh) || "";
}

/** ARK's required protocol, in catalog order. */
export function requiredRules(catalog) {
  return (catalog?.rules || []).filter((rule) => rule.kind === "required");
}

/** Preference rules (same complete set for both "project" and "personal" scopes;
 * project provides the baseline and personal overrides on top). */
export function scopeRules(catalog) {
  return (catalog?.rules || []).filter((rule) => rule.kind === "preference");
}

/** The items of a multi param value ("a, b" -> ["a", "b"]). */
export function listItems(value) {
  return [...new Set(String(value || "").split(",").map((x) => x.trim()).filter(Boolean))];
}

/** Switch one item of a multi value; "all" stands alone. */
export function toggleListItem(value, item, on) {
  if (item === "all") return on ? "all" : "";
  const items = listItems(value).filter((x) => x !== "all" && x !== item);
  if (on) items.push(item);
  return items.join(", ");
}

const GIT_KINDS = new Set(["repository", "task_space"]);

/** Git repositories a project registered in its setup (GET /api/skills/setup/state):
 * repositories and task spaces of every layer, by resource id. */
export function gitRepoOptions(state) {
  const seen = new Map();
  const lists = [state?.resources, state?.project_layer?.profile?.resources, state?.mine?.profile?.resources];
  for (const list of lists) {
    for (const item of list || []) {
      const id = String(item?.id || item?.key || "").trim();
      if (!id || seen.has(id)) continue;
      if (!GIT_KINDS.has(item.kind) && !item.details?.remote) continue;
      seen.set(id, { id, name: item.name || id, kind: item.kind || "" });
    }
  }
  return [...seen.values()];
}

/** A deep copy of the stored settings of one scope, normalised. */
export function draftFrom(reply, scope) {
  const stored = reply?.[scope] || {};
  return {
    rules: Object.fromEntries(Object.entries(stored.rules || {}).map(([id, value]) =>
      [id, { ...(value.enabled === undefined ? {} : { enabled: Boolean(value.enabled) }),
        ...(value.params ? { params: { ...value.params } } : {}) }])),
    custom: (stored.custom || []).map((item) => {
      const out = {
        id: item.id,
        enabled: item.enabled !== false,
        text: { en: item.text?.en || "", zh: item.text?.zh || "" },
      };
      const titleEn = item.title?.en || "";
      const titleZh = item.title?.zh || "";
      if (titleEn || titleZh) out.title = { en: titleEn, zh: titleZh };
      if (item.category) out.category = item.category;
      return out;
    }),
  };
}

/** Whether a settings layer explicitly sets a rule's toggle or any parameter. */
export function hasRuleEntry(settings, rule) {
  const entry = settings?.rules?.[rule.id];
  if (!entry) return false;
  if (entry.enabled !== undefined) return true;
  return Boolean(entry.params && Object.keys(entry.params).length > 0);
}

/** Which layer currently provides a rule's value in personal scope:
 * "personal" (explicit override), "project" (inherited baseline), or "default". */
export function ruleOrigin(draft, rule, base = null) {
  if (hasRuleEntry(draft, rule)) return "personal";
  if (hasRuleEntry(base, rule)) return "project";
  return "default";
}

function baselineEnabled(rule, base) {
  const inherited = base?.rules?.[rule.id]?.enabled;
  return inherited === undefined ? Boolean(rule.default) : Boolean(inherited);
}

function baselineParam(rule, param, base) {
  const inherited = base?.rules?.[rule.id]?.params?.[param.id];
  return inherited === undefined ? param.default || "" : String(inherited);
}

export function ruleEnabled(draft, rule, base = null) {
  const value = draft?.rules?.[rule.id]?.enabled;
  return value === undefined ? baselineEnabled(rule, base) : Boolean(value);
}

export function ruleParam(draft, rule, param, base = null) {
  const value = draft?.rules?.[rule.id]?.params?.[param.id];
  return value === undefined ? baselineParam(rule, param, base) : String(value);
}

/** Whether a preference rule is currently active/enabled (silent rules are always active). */
export function isRuleActive(draft, rule, base = null) {
  return Boolean(rule?.silent) || ruleEnabled(draft, rule, base);
}

/** Per-category { total, active } counts across preference rules. */
export function categoryCounts(rules, draft = null, base = null) {
  const counts = Object.fromEntries(CATEGORY_ORDER.map((cat) => [cat, { total: 0, active: 0 }]));
  for (const rule of rules || []) {
    const cat = ruleCategory(rule);
    counts[cat].total += 1;
    if (isRuleActive(draft, rule, base)) counts[cat].active += 1;
  }
  return counts;
}

/** Filter preference library rules by search query (title, desc, id), category, and origin/status. */
export function filterLibraryRules(rules, {
  query = "",
  category = "all",
  origin = "all",
  lang = "en",
  draft = null,
  base = null,
} = {}) {
  const q = String(query || "").trim().toLowerCase();
  return (rules || []).filter((rule) => {
    if (category && category !== "all" && ruleCategory(rule) !== category) return false;
    if (origin && origin !== "all") {
      if (origin === "disabled") {
        if (isRuleActive(draft, rule, base)) return false;
      } else if (ruleOrigin(draft, rule, base) !== origin) {
        return false;
      }
    }
    if (!q) return true;
    const haystack = [
      rule.id || "",
      pickText(rule.title, lang),
      pickText(rule.text, lang),
      pickText(rule.off_text, lang),
    ].join("\n").toLowerCase();
    return haystack.includes(q);
  });
}

function withRule(draft, id, change) {
  const rules = { ...(draft.rules || {}) };
  const next = change({ ...(rules[id] || {}) });
  if (Object.keys(next).length) rules[id] = next;
  else delete rules[id];
  return { ...draft, rules };
}

/** Switch a rule; going back to its baseline (project or default) removes the stored override. */
export function setEnabled(draft, rule, enabled, base = null) {
  return withRule(draft, rule.id, (entry) => {
    if (Boolean(enabled) === baselineEnabled(rule, base)) delete entry.enabled;
    else entry.enabled = Boolean(enabled);
    return entry;
  });
}

/** Set a parameter; one line, trimmed; matching the baseline removes the stored override. */
export function setParam(draft, rule, param, value, base = null) {
  const text = String(value ?? "").replace(/[\r\n]+/g, " ").trim();
  const baseVal = baselineParam(rule, param, base);
  return withRule(draft, rule.id, (entry) => {
    const params = { ...(entry.params || {}) };
    if (!text || text === baseVal) delete params[param.id];
    else params[param.id] = text;
    if (Object.keys(params).length) entry.params = params;
    else delete entry.params;
    return entry;
  });
}

/** Clear all stored overrides (toggle and parameters) for a rule so it inherits the baseline. */
export function resetRule(draft, rule) {
  const rules = { ...(draft.rules || {}) };
  delete rules[rule.id];
  return { ...draft, rules };
}

/** A new custom rule with the next free id custom-<n>. */
export function addCustom(draft, { title = "", text = "", category = "custom", lang = "zh" } = {}) {
  const used = new Set((draft.custom || []).map((item) => item.id));
  let n = 1;
  while (used.has(`custom-${n}`)) n += 1;
  const cleanLang = lang === "en" ? "en" : "zh";
  const cleanTitle = String(title || "").replace(/[\r\n]+/g, " ").trim();
  const cleanText = String(text || "").trim();
  const cleanCategory = KNOWN_CATEGORIES.has(category) ? category : "custom";
  return {
    ...draft,
    custom: [
      ...(draft.custom || []),
      {
        id: `custom-${n}`,
        enabled: true,
        title: { en: cleanLang === "en" ? cleanTitle : "", zh: cleanLang === "zh" ? cleanTitle : "" },
        category: cleanCategory,
        text: { en: cleanLang === "en" ? cleanText : "", zh: cleanLang === "zh" ? cleanText : "" },
      },
    ],
  };
}

export function updateCustom(draft, index, change) {
  const custom = (draft.custom || []).map((item, i) => (i === index ? { ...item, ...change } : item));
  return { ...draft, custom };
}

export function removeCustom(draft, index) {
  return { ...draft, custom: (draft.custom || []).filter((_, i) => i !== index) };
}

/** Settings ready to send: empty rule entries and empty custom rules dropped. */
export function cleanDraft(draft) {
  const rules = Object.fromEntries(Object.entries(draft.rules || {}).filter(([, value]) => Object.keys(value).length));
  const custom = (draft.custom || [])
    .filter((item) => (item.text?.en || item.text?.zh || "").trim())
    .map((item) => {
      const out = {
        id: item.id,
        enabled: item.enabled !== false,
        text: { en: item.text?.en || "", zh: item.text?.zh || "" },
      };
      const titleEn = String(item.title?.en || "").replace(/[\r\n]+/g, " ").trim();
      const titleZh = String(item.title?.zh || "").replace(/[\r\n]+/g, " ").trim();
      if (titleEn || titleZh) out.title = { en: titleEn, zh: titleZh };
      const cat = String(item.category || "").trim();
      if (cat && KNOWN_CATEGORIES.has(cat)) out.category = cat;
      return out;
    });
  return { rules, custom };
}

/** Rough prompt cost: about four characters per token, CJK about one each. */
export function estimateTokens(text) {
  const s = String(text || "");
  const cjk = (s.match(/[　-鿿＀-￯]/g) || []).length;
  return Math.ceil((s.length - cjk) / 4 + cjk);
}

/**
 * What a composed rule text contains, for the collapsed summary: numbered
 * rule ids grouped by their letter ("C1".."C12" -> {prefix: "C", from: 1,
 * to: 12, count: 12}) in order of appearance, plus the number of lines.
 */
export function ruleOutline(lines) {
  const groups = new Map();
  for (const line of lines || []) {
    const match = /^\s*([A-Z])(\d{1,3})[.:：、)\s]/.exec(String(line));
    if (!match) continue;
    const [, prefix, digits] = match;
    const n = Number(digits);
    const group = groups.get(prefix) || { prefix, from: n, to: n, count: 0 };
    group.from = Math.min(group.from, n);
    group.to = Math.max(group.to, n);
    group.count += 1;
    groups.set(prefix, group);
  }
  return { groups: [...groups.values()], lines: (lines || []).length };
}
