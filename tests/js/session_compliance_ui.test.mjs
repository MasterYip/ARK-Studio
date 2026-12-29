// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

// Minimal DOM shim for pure module rendering checks.
class FakeEl {
  constructor(tag) {
    this.tagName = String(tag).toUpperCase();
    this.className = "";
    this.attributes = {};
    this.dataset = {};
    this.style = {};
    this.children = [];
    this.textContent = "";
    this.checked = false;
    this.disabled = false;
    this.value = "";
    this.onchange = null;
  }
  setAttribute(k, v) {
    this.attributes[k] = String(v);
    if (k === "class") this.className = String(v);
  }
  getAttribute(k) { return this.attributes[k] ?? null; }
  addEventListener(ev, fn) { this[`on${ev}`] = fn; }
  appendChild(c) {
    if (c !== null && c !== undefined) this.children.push(c);
    return c;
  }
  append(...items) {
    for (const c of items) {
      if (c === null || c === undefined) continue;
      this.children.push(c);
    }
  }
  querySelectorAll(pred) {
    const out = [];
    const walk = (n) => {
      if (!n || typeof n !== "object") return;
      if (pred(n)) out.push(n);
      for (const ch of n.children || []) walk(ch);
    };
    walk(this);
    return out;
  }
}

globalThis.Node = FakeEl;
globalThis.document = {
  baseURI: "http://127.0.0.1:8787/",
  documentElement: { lang: "zh-CN", dataset: {}, setAttribute: () => {}, getAttribute: () => null },
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener: () => {},
  createElement: (tag) => new FakeEl(tag),
  createElementNS: (_ns, tag) => new FakeEl(tag),
  createTextNode: (txt) => ({ nodeType: 3, textContent: String(txt) }),
  createDocumentFragment: () => new FakeEl("#fragment"),
};
globalThis.window = { location: { href: "http://127.0.0.1:8787/", hostname: "127.0.0.1" } };
globalThis.location = globalThis.window.location;
globalThis.sessionStorage = { getItem: () => "", setItem: () => {}, removeItem: () => {} };
globalThis.localStorage = { getItem: () => "", setItem: () => {}, removeItem: () => {} };
globalThis.navigator = { language: "zh-CN", languages: ["zh-CN"] };

const {
  complianceBadgeDescriptors,
  renderComplianceBadges,
  renderComplianceToggle,
} = await import("../../ark_studio/web/js/session-compliance-ui.js");
const {
  ASSISTANT_TASK_BUDGET_TIERS,
  DEFAULT_ASSISTANT_TASK_BUDGET_TIER,
  ASSISTANT_TASK_BUDGET_SPECS,
  normalizeAssistantBudgetTier,
  readAssistantBudgetTier,
  assistantBudgetPanel,
} = await import("../../ark_studio/web/js/assistant-budget-ui.js");

function makeStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
  };
}

test("complianceBadgeDescriptors emits violation, warning, auto_correcting, and escalated flags", () => {
  assert.deepEqual(complianceBadgeDescriptors({}), []);
  assert.deepEqual(complianceBadgeDescriptors({ turn_end: { outcome: "done" } }), []);

  const list = complianceBadgeDescriptors({
    turn_end: {
      violation_kind: "unpushed_review",
      rule_warning: "edit_without_approval",
      auto_correcting: true,
      compliance_escalated: true,
    },
  });
  assert.deepEqual(
    list.map((b) => b.id),
    ["unpushed_review", "edit_without_approval", "auto_correcting", "compliance_escalated"],
  );

  const compact = renderComplianceBadges({
    turn_end: { violation_kind: "unpushed_question", rule_warning: "edit_without_approval" },
  }, { compact: true });
  assert.ok(compact.className.includes("pill"));
  assert.equal(compact.dataset.complianceBadge, "unpushed_question");
});

test("renderComplianceToggle defaults on and patches compliance_auto_correct", async () => {
  const calls = [];
  const patchFn = async (id, pid, body) => {
    calls.push({ id, pid, body });
    return { session: { id, compliance_auto_correct: body.compliance_auto_correct } };
  };
  let updated = null;
  const label = renderComplianceToggle(
    { id: "s_1", project: { id: "prj_1" } },
    { patchFn, onChanged: (s) => { updated = s; } },
  );
  const checkbox = label.querySelectorAll((n) => n.tagName === "INPUT")[0];
  assert.equal(checkbox.checked, true);
  checkbox.checked = false;
  await checkbox.onchange();
  assert.deepEqual(calls, [{ id: "s_1", pid: "prj_1", body: { compliance_auto_correct: false } }]);
  assert.equal(updated.compliance_auto_correct, false);

  const offLabel = renderComplianceToggle({ id: "s_2", compliance_auto_correct: false }, { patchFn });
  assert.equal(offLabel.querySelectorAll((n) => n.tagName === "INPUT")[0].checked, false);
});

test("assistant-budget-ui presets default to unlimited and persist via updateMe", async () => {
  assert.deepEqual(ASSISTANT_TASK_BUDGET_TIERS, ["economy", "balanced", "high", "unlimited"]);
  assert.equal(DEFAULT_ASSISTANT_TASK_BUDGET_TIER, "unlimited");
  assert.equal(ASSISTANT_TASK_BUDGET_SPECS.unlimited.max_output, 0);
  assert.equal(normalizeAssistantBudgetTier("unknown"), "unlimited");
  assert.equal(normalizeAssistantBudgetTier({ tier: "economy" }), "economy");

  const storage = makeStorage();
  assert.equal(readAssistantBudgetTier({}, storage), "unlimited");
  storage.setItem("ark.assistantTaskBudget", "balanced");
  assert.equal(readAssistantBudgetTier({}, storage), "balanced");
  assert.equal(readAssistantBudgetTier({ prefs: { assistant_task_budget: { tier: "high" } } }, storage), "high");

  const updates = [];
  const ctx = { S: { profile: { prefs: {} } } };
  const panel = assistantBudgetPanel(ctx, {
    storage,
    apiClient: { updateMe: async (body) => { updates.push(body); } },
  });
  const select = panel.querySelectorAll((n) => n.tagName === "SELECT")[0];
  assert.equal(select.value, "balanced");
  select.value = "unlimited";
  await select.onchange();
  assert.deepEqual(updates, [{ prefs: { assistant_task_budget: { tier: "unlimited" } } }]);
  assert.equal(ctx.S.profile.prefs.assistant_task_budget.tier, "unlimited");
  assert.equal(storage.getItem("ark.assistantTaskBudget"), "unlimited");
});
