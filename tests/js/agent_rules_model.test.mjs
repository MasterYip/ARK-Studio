// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  CATEGORY_ORDER, CATEGORY_BY_ID, ruleCategory, isRuleActive, categoryCounts, filterLibraryRules,
  pickText, requiredRules, scopeRules, draftFrom, ruleEnabled, ruleParam, setEnabled, setParam,
  hasRuleEntry, ruleOrigin, resetRule,
  addCustom, updateCustom, removeCustom, cleanDraft, estimateTokens,
} from "../../ark_studio/web/js/agent-rules-model.js";

const CATALOG = {
  rules: [
    { id: "progress-body", kind: "required", scope: "ark", title: { en: "Progress", zh: "进展" } },
    { id: "plan-approval", kind: "preference", scope: "both", default: true, title: { en: "Plan", zh: "计划" } },
    { id: "language", kind: "preference", scope: "both", default: true,
      params: [{ id: "records_language", default: "auto", choices: ["auto", "zh", "en"] }] },
    { id: "no-kill-by-name", kind: "preference", scope: "both", default: false },
  ],
};

test("rules split by kind and both scopes expose the complete preference set", () => {
  assert.deepEqual(requiredRules(CATALOG).map((r) => r.id), ["progress-body"]);
  assert.deepEqual(scopeRules(CATALOG, "personal").map((r) => r.id), ["plan-approval", "language", "no-kill-by-name"]);
  assert.deepEqual(scopeRules(CATALOG, "project").map((r) => r.id), ["plan-approval", "language", "no-kill-by-name"]);
  assert.equal(pickText({ en: "a", zh: "甲" }, "zh"), "甲");
  assert.equal(pickText({ en: "a", zh: "" }, "zh"), "a");
});

test("personal scope inherits project baseline and overrides cleanly on top", () => {
  const [plan, lang, noKill] = scopeRules(CATALOG, "personal");
  const projectBase = {
    rules: {
      "no-kill-by-name": { enabled: true },
      "plan-approval": { enabled: false },
      language: { params: { records_language: "zh" } },
    },
  };
  let d = draftFrom({ project: projectBase, personal: {} }, "personal");
  // Without personal overrides, personal sees the project baseline and reports origin="project".
  assert.equal(ruleEnabled(d, noKill, projectBase), true);
  assert.equal(ruleEnabled(d, plan, projectBase), false);
  assert.equal(ruleParam(d, lang, lang.params[0], projectBase), "zh");
  assert.equal(ruleOrigin(d, noKill, projectBase), "project");
  assert.equal(ruleOrigin(d, plan, projectBase), "project");
  assert.equal(ruleOrigin(d, lang, projectBase), "project");
  assert.equal(hasRuleEntry(projectBase, noKill), true);
  assert.equal(hasRuleEntry(d, noKill), false);

  // Overriding back to catalog default MUST still be stored because it differs from the project baseline!
  d = setEnabled(d, noKill, false, projectBase);
  assert.deepEqual(d.rules["no-kill-by-name"], { enabled: false });
  assert.equal(ruleEnabled(d, noKill, projectBase), false);
  assert.equal(ruleOrigin(d, noKill, projectBase), "personal");

  d = setParam(d, lang, lang.params[0], "auto", projectBase);
  assert.deepEqual(d.rules.language, { params: { records_language: "auto" } });
  assert.equal(ruleParam(d, lang, lang.params[0], projectBase), "auto");
  assert.equal(ruleOrigin(d, lang, projectBase), "personal");

  // Matching the project baseline clears the personal override.
  d = setEnabled(d, noKill, true, projectBase);
  assert.equal(d.rules["no-kill-by-name"], undefined);
  assert.equal(ruleOrigin(d, noKill, projectBase), "project");

  // resetRule clears personal overrides completely to restore inheritance.
  d = resetRule(d, lang);
  assert.equal(d.rules.language, undefined);
  assert.equal(ruleParam(d, lang, lang.params[0], projectBase), "zh");
  assert.equal(ruleOrigin(d, lang, projectBase), "project");

  // When neither project nor personal sets a rule, origin is "default".
  assert.equal(ruleOrigin(d, plan, {}), "default");
});

test("a draft stores only what differs from the defaults", () => {
  const [plan, lang] = scopeRules(CATALOG, "personal");
  let d = draftFrom({ personal: {} }, "personal");
  assert.equal(ruleEnabled(d, plan), true);
  d = setEnabled(d, plan, false);
  assert.deepEqual(d.rules, { "plan-approval": { enabled: false } });
  d = setEnabled(d, plan, true);
  assert.deepEqual(cleanDraft(d).rules, {});
  d = setParam(d, lang, lang.params[0], " zh \n");
  assert.equal(ruleParam(d, lang, lang.params[0]), "zh");
  d = setParam(d, lang, lang.params[0], "auto");
  assert.deepEqual(cleanDraft(d).rules, {});
});

test("custom rules get free ids, preserve title/category, and omit empty optional fields", () => {
  let d = draftFrom({
    project: {
      custom: [
        { id: "custom-1", enabled: true, text: { en: "x" } },
        { id: "custom-2", enabled: false, title: { en: "Labels", zh: "标注" }, category: "records", text: { en: "Use zh" } },
      ],
    },
  }, "project");
  assert.deepEqual(d.custom[0], { id: "custom-1", enabled: true, text: { en: "x", zh: "" } });
  assert.deepEqual(d.custom[1], {
    id: "custom-2", enabled: false, title: { en: "Labels", zh: "标注" }, category: "records", text: { en: "Use zh", zh: "" },
  });
  assert.deepEqual(cleanDraft(d).custom[0], { id: "custom-1", enabled: true, text: { en: "x", zh: "" } });

  // Backward-compatible call without options defaults to category "custom" and empty text.
  d = addCustom(d);
  assert.equal(d.custom[2].id, "custom-3");
  assert.equal(d.custom[2].category, "custom");
  assert.deepEqual(d.custom[2].title, { en: "", zh: "" });
  assert.equal(cleanDraft(d).custom.length, 2);

  // Full options call stores title/text in the active lang and sanitizes invalid category / newlines.
  d = addCustom(d, { title: "图表标注\n换行", text: "优先用中文", category: "records", lang: "zh" });
  assert.deepEqual(d.custom[3], {
    id: "custom-4",
    enabled: true,
    title: { en: "", zh: "图表标注 换行" },
    category: "records",
    text: { en: "", zh: "优先用中文" },
  });
  d = addCustom(d, { title: "Keep short", text: "Concise replies", category: "bogus", lang: "en" });
  assert.deepEqual(d.custom[4], {
    id: "custom-5",
    enabled: true,
    title: { en: "Keep short", zh: "" },
    category: "custom",
    text: { en: "Concise replies", zh: "" },
  });

  d = updateCustom(d, 2, { text: { en: "", zh: "规则" } });
  assert.equal(cleanDraft(d).custom.length, 5);
  assert.deepEqual(cleanDraft(d).custom[2], { id: "custom-3", enabled: true, category: "custom", text: { en: "", zh: "规则" } });
  d = removeCustom(d, 0);
  assert.deepEqual(d.custom.map((c) => c.id), ["custom-2", "custom-3", "custom-4", "custom-5"]);
});

test("token estimate counts CJK characters one each", () => {
  assert.equal(estimateTokens("abcd"), 1);
  assert.equal(estimateTokens("中文"), 2);
  assert.equal(estimateTokens(""), 0);
});

test("multi params: list items, all stands alone, repo options from setup", async () => {
  const m = await import("../../ark_studio/web/js/agent-rules-model.js");
  assert.deepEqual(m.listItems(" a, b,a,, "), ["a", "b"]);
  assert.equal(m.toggleListItem("all", "repo", true), "repo");
  assert.equal(m.toggleListItem("repo", "tasks", true), "repo, tasks");
  assert.equal(m.toggleListItem("repo, tasks", "repo", false), "tasks");
  assert.equal(m.toggleListItem("repo", "all", true), "all");
  const state = {
    resources: [{ key: "ark-studio", kind: "repository", name: "ARK" }, { id: "local", kind: "compute" }],
    project_layer: { profile: { resources: [{ id: "agent-team-tasks", kind: "task_space" }, { id: "ark-studio", kind: "repository" }] } },
    mine: { profile: { resources: [{ id: "notes", kind: "dataset", details: { remote: "git@x:notes" } }] } },
  };
  assert.deepEqual(m.gitRepoOptions(state).map((o) => o.id), ["ark-studio", "agent-team-tasks", "notes"]);
  assert.deepEqual(m.gitRepoOptions(null), []);
  // A rule both scopes may set shows in each.
  const catalog = { rules: [{ id: "git-push", kind: "preference", scope: "both" }] };
  assert.equal(m.scopeRules(catalog, "project").length, 1);
  assert.equal(m.scopeRules(catalog, "personal").length, 1);
});

test("category metadata, active state, counts, and library filtering", () => {
  assert.deepEqual(CATEGORY_ORDER, ["workflow", "records", "engineering", "compute", "custom", "other"]);
  assert.equal(CATEGORY_BY_ID["external-queue"], "compute");
  assert.equal(ruleCategory({ id: "custom-x", category: "workflow" }), "workflow");
  assert.equal(ruleCategory({ id: "custom-y", category: "custom" }), "custom");
  assert.equal(ruleCategory({ id: "git-push" }), "engineering");
  assert.equal(ruleCategory({ id: "unknown-rule" }), "other");
  assert.equal(ruleCategory({ id: "git-push", category: "invalid" }), "engineering");

  const rules = [
    { id: "plan-approval", kind: "preference", category: "workflow", default: true,
      title: { en: "Plan approval", zh: "计划需要我批准" }, text: { en: "Wait", zh: "等待" } },
    { id: "progress-format", kind: "preference", category: "records", default: false, silent: true,
      title: { en: "Timestamp", zh: "时间格式" } },
    { id: "git-push", kind: "preference", category: "engineering", default: false,
      title: { en: "Push branches", zh: "提交后推送分支" }, text: { en: "Push git", zh: "推送" } },
    { id: "external-queue", kind: "preference", category: "compute", default: true,
      title: { en: "External queue", zh: "外部队列" }, text: { en: "Watch jobs", zh: "托管任务" } },
    { id: "mystery", kind: "preference", default: false,
      title: { en: "Mystery", zh: "神秘" }, text: { en: "Fallback", zh: "兜底" } },
  ];
  const base = { rules: { "git-push": { enabled: true } } };
  const draft = { rules: { "external-queue": { enabled: false } } };

  // Silent rule is always active even if default is false.
  assert.equal(isRuleActive(draft, rules[1], base), true);
  assert.equal(isRuleActive(draft, rules[2], base), true);
  assert.equal(isRuleActive(draft, rules[3], base), false);

  const counts = categoryCounts(rules, draft, base);
  assert.deepEqual(counts.workflow, { total: 1, active: 1 });
  assert.deepEqual(counts.records, { total: 1, active: 1 });
  assert.deepEqual(counts.engineering, { total: 1, active: 1 });
  assert.deepEqual(counts.compute, { total: 1, active: 0 });
  assert.deepEqual(counts.other, { total: 1, active: 0 });

  assert.deepEqual(
    filterLibraryRules(rules, { query: "推送", lang: "zh", draft, base }).map((r) => r.id),
    ["git-push"],
  );
  assert.deepEqual(
    filterLibraryRules(rules, { query: "mystery", lang: "en", draft, base }).map((r) => r.id),
    ["mystery"],
  );
  assert.deepEqual(
    filterLibraryRules(rules, { category: "compute", draft, base }).map((r) => r.id),
    ["external-queue"],
  );
  assert.deepEqual(
    filterLibraryRules(rules, { origin: "disabled", draft, base }).map((r) => r.id),
    ["external-queue", "mystery"],
  );
  assert.deepEqual(
    filterLibraryRules(rules, { origin: "personal", draft, base }).map((r) => r.id),
    ["external-queue"],
  );
  assert.deepEqual(
    filterLibraryRules(rules, { origin: "project", draft, base }).map((r) => r.id),
    ["git-push"],
  );
});
