// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/agent_rules_panel.test.mjs
// The agent rules panel renders with the real dom.js helpers on a small fake
// DOM whose Element.append behaves like the browser's: it turns null into the
// text "null".  An editable panel must not show that stray "null".
// Since T-1148, the main panel renders a compact summary and opens a wide
// modal (via components.js openModal) for active details, the categorized
// preference library (with search/filters), and custom rules.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

class FakeNode {
  constructor() { this.childNodes = []; this.parentNode = null; }
  appendChild(child) {
    child.parentNode?.removeChild(child);
    child.parentNode = this;
    this.childNodes.push(child);
    return child;
  }
  removeChild(child) {
    this.childNodes = this.childNodes.filter((c) => c !== child);
    child.parentNode = null;
    return child;
  }
  get firstChild() { return this.childNodes[0] || null; }
  // Like the DOM: anything that is not a Node becomes a text node via String().
  append(...items) {
    for (const item of items) this.appendChild(item instanceof FakeNode ? item : new FakeText(String(item)));
  }
  get textContent() { return this.childNodes.map((c) => c.textContent).join(""); }
  set textContent(value) { this.childNodes = []; if (value !== "") this.appendChild(new FakeText(String(value))); }
}
class FakeText extends FakeNode {
  constructor(text) { super(); this.text = text; }
  get textContent() { return this.text; }
  set textContent(value) { this.text = String(value); }
}
class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = tag.toUpperCase();
    this.attrs = {};
    this.dataset = {};
    this.style = {};
    this.listeners = {};
    this.checked = false;
    this.disabled = false;
    this.value = "";
  }
  setAttribute(key, value) { this.attrs[key] = String(value); }
  getAttribute(key) { return this.attrs[key]; }
  closest(selector) {
    const wantClass = selector.startsWith(".") ? selector.slice(1) : "";
    for (let cur = this; cur instanceof FakeElement; cur = cur.parentNode) {
      if (wantClass && cur.className.split(/\s+/).includes(wantClass)) return cur;
    }
    return null;
  }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  set className(value) { this.attrs.class = value; }
  get className() { return this.attrs.class || ""; }
}

function findAll(node, pred, out = []) {
  if (node instanceof FakeElement && pred(node)) out.push(node);
  for (const child of node.childNodes || []) findAll(child, pred, out);
  return out;
}

const flush = () => new Promise((resolve) => setImmediate(resolve));

const fakeWindowListeners = new Map();
const fakeWindow = {
  innerWidth: 1280,
  addEventListener(type, fn) {
    const list = fakeWindowListeners.get(type) || [];
    list.push(fn);
    fakeWindowListeners.set(type, list);
  },
  removeEventListener(type, fn) {
    const list = fakeWindowListeners.get(type) || [];
    fakeWindowListeners.set(type, list.filter((item) => item !== fn));
  },
  dispatch(type) {
    for (const fn of [...(fakeWindowListeners.get(type) || [])]) fn();
  },
};

const context = vm.createContext({
  Node: FakeNode,
  window: fakeWindow,
  document: { createElement: (tag) => new FakeElement(tag), createTextNode: (text) => new FakeText(text) },
  setTimeout: () => 0, clearTimeout: () => {}, requestAnimationFrame: () => 0, console,
});

const STUBS = {
  "./i18n.js": "export const t = (key, vars) => vars ? `${key}:${JSON.stringify(vars)}` : key; export const getLang = () => 'en'; export const locale = () => 'en'; export const typeLabel = (x) => x;",
  "../i18n.js": "export const t = (key, vars) => vars ? `${key}:${JSON.stringify(vars)}` : key; export const getLang = () => 'en';",
  "./icons.js": "export const icon = () => null;",
  "./api.js": "export const authenticatedUrl = (x) => x;",
  "./download-link.js": "export const saveDownload = () => {};",
  "./rich-model.js": "export const resolveRichUrl = 0, embedKind = 0, hashText = 0, isVizLang = 0, EXPLICIT_ANCHOR_RE = /x/, headingAnchors = 0, mermaidNaturalSize = 0, bareWebLinks = (s) => [s], standaloneWebUrl = () => '';",
  "./viz.js": "export const vizBlock = 0;",
  "./rich-html.js": "export const sanitizeRichHtml = 0;",
  "./video-preview.js": "export const attachInlineVideoAutoplay = () => {}, attachVideoPreview = () => {}, tryAutoplayVideo = () => {};",
  "./markdown.js": "export const markdownTokens = 0, markdownInlineTokens = 0, unitLinkRef = 0, bareUnitRefs = 0;",
  "./dark-soft.js": "export const displayColor = (x) => x;",
  "./graph-core.js": "export const TYPE_COLORS = {}; export const typeColor = () => '';",
  "../api.js": `export const api = {
    setupState: () => new Promise(() => {}),
    agentRules: () => Promise.resolve(globalThis.__reply),
    previewAgentRules: () => new Promise(() => {}),
    saveAgentRules: (scope, draft) => globalThis.__saveAgentRules(scope, draft),
  };`,
  "./onboarding.js": "export const setComposedRules = () => {};",
  "../components.js": `export function openModal(opts) {
    const modal = document.createElement("div");
    modal.className = opts.wide ? "modal wide" : "modal";
    const bodyEl = document.createElement("div");
    bodyEl.className = "modal-body";
    if (opts.body) bodyEl.appendChild(opts.body);
    modal.appendChild(bodyEl);
    const foot = document.createElement("div");
    const state = {
      ...opts,
      modal,
      closed: false,
      closedWith: undefined,
      foot,
      close(ok) {
        if (state.closed) return;
        state.closed = true;
        state.closedWith = ok;
        opts.onClose?.(ok);
      },
    };
    for (const action of opts.actions || []) {
      const btn = document.createElement("button");
      btn.textContent = action.label;
      btn.addEventListener("click", async (event) => {
        const res = action.onClick ? await action.onClick(event, state.close) : undefined;
        if (res === false) return;
        if (action.close !== false) state.close(true);
      });
      action._btn = btn;
      foot.appendChild(btn);
    }
    modal.appendChild(foot);
    globalThis.__lastModal = state;
    return state;
  }`,
};

const cache = new Map();
const linkPromises = new Map();
async function linker(spec, referencingModule) {
  const refId = referencingModule?.identifier || "";
  const dir = !refId.startsWith("stub:") && refId.includes("/") ? refId.slice(0, refId.lastIndexOf("/") + 1) : "";
  if (STUBS[spec]) return load(spec, spec);
  const resolved = new URL(spec, `file:///${dir}`).pathname.slice(1);
  return load(resolved, spec);
}
async function load(path, specifier) {
  const key = STUBS[specifier] ? `stub:${specifier}` : path;
  if (linkPromises.has(key)) {
    await linkPromises.get(key);
    return cache.get(key);
  }
  const source = STUBS[specifier] ?? await readFile(new URL(`../../ark_studio/web/js/${path}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, {
    identifier: key,
    context,
    importModuleDynamically: async (spec, ref) => {
      const mod = await linker(spec, ref);
      if (mod.status === "unlinked") await mod.link(linker);
      if (mod.status === "linked") await mod.evaluate();
      return mod;
    },
  });
  cache.set(key, module);
  const p = module.link(linker);
  linkPromises.set(key, p);
  await p;
  return module;
}

const panelModule = await load("views/agent-rules-panel.js", "views/agent-rules-panel.js");
await panelModule.evaluate();
const { agentRulesPanel } = panelModule.namespace;

const SAMPLE_CATALOG = {
  rules: [
    { id: "req", kind: "required", scope: "ark", title: { en: "Req" }, text: { en: "Always" } },
    { id: "plan-approval", kind: "preference", scope: "both", category: "workflow", default: true,
      title: { en: "Plan approval" }, text: { en: "Wait for approval" }, off_text: { en: "Start immediately" } },
    { id: "language", kind: "preference", scope: "both", category: "records", default: true,
      title: { en: "Language of records" },
      params: [{ id: "records_language", choices: ["auto", "zh", "en"], default: "auto", label: { en: "Language" } }],
      text_by: "records_language",
      texts: {
        auto: { en: "Use the language I write to you in." },
        zh: { en: "Always write records in Chinese." },
        en: { en: "Always write records in English." },
      } },
    { id: "taskspace-git-sync", kind: "preference", scope: "both", category: "engineering", default: true,
      title: { en: "Taskspace sync" }, text: { en: "Sync" },
      params: [{ id: "sync_days", default: "3", label: { en: "Days" } }] },
    { id: "progress-format", kind: "preference", scope: "both", category: "records", default: true, silent: true,
      title: { en: "Timestamp format" },
      params: [{ id: "progress_format", default: "YYYY-MM-DD", label: { en: "Format" } }] },
    { id: "no-kill-by-name", kind: "preference", scope: "both", category: "compute", default: false,
      title: { en: "PID only" }, text: { en: "By PID" } },
    { id: "extra-rule", kind: "preference", scope: "both", default: false,
      title: { en: "Extra fallback" }, text: { en: "Other category" } },
  ],
};

async function openModalFrom(panel) {
  context.__lastModal = null;
  const btn = findAll(panel, (el) => el.attrs["data-edit-preferences"] !== undefined)[0];
  assert.ok(btn, "expected [data-edit-preferences] button on main panel");
  btn.listeners.click[0]();
  await flush();
  assert.ok(context.__lastModal, "expected openModal to be called");
  return context.__lastModal;
}

test("main panel renders a compact summary with no stray null, library, inline params, or custom editors", async () => {
  context.__saveAgentRules = async () => { throw new Error("unexpected save"); };
  context.__reply = {
    catalog: { rules: [{ id: "req", kind: "required", title: { en: "Req" }, text: { en: "Always" } }] },
    personal: { custom: [{ id: "c1", enabled: true, text: { en: "My rule" } }] },
    effective: { version: "v1", lines: { en: ["Always"] } },
  };
  const panel = agentRulesPanel({ S: {} }, "personal");
  await flush();
  const text = panel.textContent;
  assert.match(text, /settings\.agent_rules\.active_empty_summary/);
  assert.match(text, /settings\.agent_rules\.custom_summary/);
  assert.match(text, /settings\.agent_rules\.edit_prefs/);
  assert.doesNotMatch(text, /null|undefined/);
  assert.equal(findAll(panel, (el) => el.attrs["data-library-card"]).length, 0);
  assert.equal(findAll(panel, (el) => el.attrs["data-agent-rules-toolbar"] !== undefined).length, 0);
  assert.equal(findAll(panel, (el) => el.attrs["data-rule-param"]).length, 0);
  assert.equal(findAll(panel, (el) => el.attrs["data-add-custom-rule"] !== undefined).length, 0);
  assert.equal(findAll(panel, (el) => el.attrs["data-custom-rule"]).length, 0);
  assert.equal(findAll(panel, (el) => el.attrs["data-agent-rules-version"] !== undefined).length, 1);
  assert.equal(findAll(panel, (el) => el.attrs["data-agent-rules-outline"] !== undefined).length, 1);
  assert.equal(findAll(panel, (el) => el.attrs["data-agent-rules-full"] !== undefined).length, 1);
});

test("personal modal removes redundant checkboxes, uses heading column titles, shows inherited project custom rules, and handles language text_by", async () => {
  context.__saveAgentRules = async () => { throw new Error("unexpected save"); };
  context.__reply = {
    can_edit_project: true,
    catalog: SAMPLE_CATALOG,
    project: {
      rules: {
        "plan-approval": { enabled: false },
        "taskspace-git-sync": { params: { sync_days: "7" } },
      },
      custom: [
        { id: "proj-c1", enabled: true, title: { en: "Cite device paths" }, category: "records", text: { en: "Always cite device" } },
        { id: "proj-off", enabled: false, title: { en: "Disabled project rule" }, text: { en: "Hidden" } },
      ],
    },
    personal: {
      rules: {
        "taskspace-git-sync": { params: { sync_days: "5" } },
      },
    },
    effective: { version: "v2", lines: { en: ["Always"] } },
  };

  const dirtyChanges = [];
  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal", {
    onDirtyChange: (next) => dirtyChanges.push(next),
  });
  await flush();

  // Main page is compact and shows inherited enabled project custom rule with origin="project".
  assert.match(panel.textContent, /settings\.agent_rules\.custom_none/);
  assert.match(panel.textContent, /settings\.agent_rules\.custom_inherited_summary/);
  assert.deepEqual(
    findAll(panel, (el) => el.attrs["data-active-rule-summary"]).map((el) => el.attrs["data-active-rule-summary"]),
    ["language", "taskspace-git-sync", "progress-format", "project:proj-c1"],
  );
  const inheritedSummary = findAll(panel, (el) => el.attrs["data-inherited-custom"] === "proj-c1")[0];
  assert.ok(inheritedSummary);
  assert.equal(findAll(inheritedSummary, (el) => el.attrs["data-rule-origin"] === "project").length, 1);
  assert.equal(findAll(panel, (el) => el.attrs["data-library-card"]).length, 0);

  const modal = await openModalFrom(panel);
  assert.equal(modal.wide, true);
  assert.equal(modal.title, "settings.agent_rules.modal_title_personal");
  assert.doesNotMatch(modal.body.textContent, /null|undefined/);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-modal-zone"] === "active").length, 1);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-modal-zone"] === "library").length, 1);
  assert.match(modal.body.textContent, /settings\.agent_rules\.inherit_note_personal/);

  // Both column titles use heading typography tokens.
  const activeColTitle = findAll(modal.body, (el) => el.attrs["data-modal-col-title"] === "active")[0];
  const libraryColTitle = findAll(modal.body, (el) => el.attrs["data-modal-col-title"] === "library")[0];
  for (const titleEl of [activeColTitle, libraryColTitle]) {
    assert.ok(titleEl);
    assert.equal(titleEl.style.fontSize, "var(--fs-heading)");
    assert.equal(titleEl.style.fontWeight, "var(--fw-semibold, 600)");
    assert.equal(titleEl.style.color, "var(--ink)");
  }

  // Zero checkboxes anywhere on active rows or library cards.
  assert.equal(findAll(modal.body, (el) => el.tagName === "INPUT" && el.attrs.type === "checkbox").length, 0);

  // Non-silent active rules use right-side Remove button; silent rule omits Remove and shows Always active.
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-remove"] === "language").length, 1);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-remove"] === "progress-format").length, 0);
  const silentRow = findAll(modal.body, (el) => el.attrs["data-active-rule"] === "progress-format")[0];
  assert.match(silentRow.textContent, /settings\.agent_rules\.always_on/);

  // Inherited project custom rule is read-only with pill ok origin="project"; disabled one is excluded.
  const inheritedRow = findAll(modal.body, (el) => el.attrs["data-inherited-custom"] === "proj-c1")[0];
  assert.ok(inheritedRow);
  assert.equal(findAll(inheritedRow, (el) => el.attrs["data-rule-origin"] === "project" && el.className === "pill ok").length, 1);
  assert.equal(findAll(inheritedRow, (el) => el.attrs["data-rule-remove"]).length, 0);
  assert.equal(findAll(inheritedRow, (el) => el.attrs["data-custom-edit"]).length, 0);
  assert.equal(findAll(inheritedRow, (el) => el.attrs["data-custom-delete"]).length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-inherited-custom"] === "proj-off").length, 0);

  // Language card & active row render real text_by description, never silent_desc.
  const langCard = findAll(modal.body, (el) => el.attrs["data-library-card"] === "language")[0];
  assert.match(langCard.textContent, /Use the language I write to you in\./);
  assert.doesNotMatch(langCard.textContent, /silent_desc/);
  const langActive = findAll(modal.body, (el) => el.attrs["data-active-rule"] === "language")[0];
  assert.match(langActive.textContent, /Use the language I write to you in\./);

  // Expanding language and switching records_language updates both Zone A and Zone B descriptions live.
  findAll(modal.body, (el) => el.attrs["data-rule-configure"] === "language")[0].listeners.click[0]();
  const langSelect = findAll(modal.body, (el) => el.attrs["data-rule-param"] === "language.records_language")[0];
  langSelect.value = "zh";
  langSelect.listeners.change[0]();
  assert.match(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "language")[0].textContent, /Always write records in Chinese\./);
  assert.match(findAll(modal.body, (el) => el.attrs["data-library-card"] === "language")[0].textContent, /Always write records in Chinese\./);

  // Inactive rule appears in library card with off_text and crisp Enable button (no checkbox).
  const planCard = findAll(modal.body, (el) => el.attrs["data-library-card"] === "plan-approval")[0];
  assert.equal(planCard.attrs["data-library-active"], "false");
  assert.match(planCard.textContent, /Start immediately/);
  assert.equal(findAll(planCard, (el) => el.tagName === "INPUT").length, 0);
  const planEnableBtn = findAll(planCard, (el) => el.attrs["data-library-toggle"] === "plan-approval")[0];
  assert.equal(planEnableBtn.className, "btn sm primary");

  // Origins remain unique per catalog rule across Zone A and Zone B.
  const originMap = Object.fromEntries(
    findAll(modal.body, (el) => el.attrs["data-rule-origin"]).map((el) => {
      let cur = el;
      let ruleId = "";
      while (cur && !ruleId) {
        ruleId = cur.attrs?.["data-library-card"] || cur.attrs?.["data-active-rule"] || "";
        cur = cur.parentNode;
      }
      return [ruleId, el.attrs["data-rule-origin"]];
    }),
  );
  assert.equal(originMap["taskspace-git-sync"], "personal");
  assert.equal(originMap["plan-approval"], "project");
  assert.equal(originMap["no-kill-by-name"], "default");
  assert.equal(originMap["progress-format"], "default");
  assert.equal(originMap["project:proj-c1"], "project");

  // Parameters are collapsed by default; expand taskspace-git-sync inline.
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days").length, 0);
  findAll(modal.body, (el) => el.attrs["data-rule-configure"] === "taskspace-git-sync")[0].listeners.click[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days")[0].value, "5");

  // Toggling another rule preserves expandedRules state and shows modal dirty pill without polluting main page.
  findAll(modal.body, (el) => el.attrs["data-library-toggle"] === "no-kill-by-name")[0].listeners.click[0]();
  assert.deepEqual(
    findAll(modal.body, (el) => el.attrs["data-active-rule"]).map((el) => el.attrs["data-active-rule"]),
    ["language", "taskspace-git-sync", "progress-format", "no-kill-by-name", "project:proj-c1"],
  );
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days").length, 1);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-modal-dirty"] !== undefined).length, 1);
  assert.equal(dirtyChanges.includes(true), false);

  // Clicking Remove on an active rule moves it back to inactive library state.
  findAll(modal.body, (el) => el.attrs["data-rule-remove"] === "no-kill-by-name")[0].listeners.click[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "no-kill-by-name").length, 0);
  assert.equal(
    findAll(modal.body, (el) => el.attrs["data-library-card"] === "no-kill-by-name")[0].attrs["data-library-active"],
    "false",
  );

  // Re-enable then reset taskspace-git-sync back to project baseline sync_days="7".
  const resetBtn = findAll(modal.body, (el) => el.attrs["data-rule-reset"] === "taskspace-git-sync")[0];
  assert.equal(resetBtn.textContent, "settings.agent_rules.reset_to_project");
  resetBtn.listeners.click[0]();
  const syncInputAfter = findAll(modal.body, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days")[0];
  assert.equal(syncInputAfter.value, "7");
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-reset"] === "taskspace-git-sync").length, 0);

  // Typing a new param updates origin badge, summary chip, and reset button in-place.
  syncInputAfter.value = "10";
  syncInputAfter.listeners.input[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-reset"] === "taskspace-git-sync").length, 1);
  assert.match(
    findAll(modal.body, (el) => el.attrs["data-rule-param-summary"] === "taskspace-git-sync.sync_days")[0].textContent,
    /10/,
  );

  // Main page summary was never mutated by unsaved modal edits.
  assert.match(
    findAll(panel, (el) => el.attrs["data-rule-param-summary"] === "taskspace-git-sync.sync_days")[0].textContent,
    /5/,
  );
});

test("modal library groups by category and filters by category, status, and search query", async () => {
  context.__reply = {
    can_edit_project: true,
    catalog: SAMPLE_CATALOG,
    project: { rules: { "plan-approval": { enabled: false } } },
    personal: { rules: { "no-kill-by-name": { enabled: true } } },
    effective: { version: "v3", lines: { en: ["C1"] } },
  };
  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal");
  await flush();
  const modal = await openModalFrom(panel);

  const groups = findAll(modal.body, (el) => el.attrs["data-library-group"]).map((el) => el.attrs["data-library-group"]);
  assert.deepEqual(groups, ["workflow", "records", "engineering", "compute", "other"]);

  findAll(modal.body, (el) => el.attrs["data-category-chip"] === "compute")[0].listeners.click[0]();
  assert.deepEqual(
    findAll(modal.body, (el) => el.attrs["data-library-card"]).map((el) => el.attrs["data-library-card"]),
    ["no-kill-by-name"],
  );

  findAll(modal.body, (el) => el.attrs["data-category-chip"] === "all")[0].listeners.click[0]();
  findAll(modal.body, (el) => el.attrs["data-library-filter"] === "disabled")[0].listeners.click[0]();
  assert.deepEqual(
    findAll(modal.body, (el) => el.attrs["data-library-card"]).map((el) => el.attrs["data-library-card"]),
    ["plan-approval", "extra-rule"],
  );

  findAll(modal.body, (el) => el.attrs["data-library-filter"] === "personal")[0].listeners.click[0]();
  assert.deepEqual(
    findAll(modal.body, (el) => el.attrs["data-library-card"]).map((el) => el.attrs["data-library-card"]),
    ["no-kill-by-name"],
  );

  findAll(modal.body, (el) => el.attrs["data-library-filter"] === "all")[0].listeners.click[0]();
  const search = findAll(modal.body, (el) => el.attrs["data-library-search"] !== undefined)[0];
  search.value = "extra-rule";
  search.listeners.input[0]();
  assert.deepEqual(
    findAll(modal.body, (el) => el.attrs["data-library-card"]).map((el) => el.attrs["data-library-card"]),
    ["extra-rule"],
  );

  search.value = "does-not-exist";
  search.listeners.input[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-library-empty"] !== undefined).length, 1);
});

test("New preference inline form validates input, adds to both columns, supports remove/re-enable/edit, and Cancel discards", async () => {
  let saveCalls = 0;
  context.__saveAgentRules = async () => { saveCalls += 1; return context.__reply; };
  context.__reply = {
    can_edit_project: true,
    catalog: SAMPLE_CATALOG,
    project: {},
    personal: {},
    effective: { version: "v1", lines: { en: ["C1"] } },
  };
  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal");
  await flush();

  const modal = await openModalFrom(panel);
  findAll(modal.body, (el) => el.attrs["data-library-add-pref"] !== undefined)[0].listeners.click[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-new-pref-form"] !== undefined).length, 1);

  // Validation rejects empty title/content without closing the form.
  findAll(modal.body, (el) => el.attrs["data-new-pref-submit"] !== undefined)[0].listeners.click[0]();
  assert.match(findAll(modal.body, (el) => el.attrs["data-new-pref-error"] !== undefined)[0].textContent, /new_pref_required/);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "custom:custom-1").length, 0);

  // Valid creation auto-enables in both Active List and Preference Library.
  const titleInput = findAll(modal.body, (el) => el.attrs["data-new-pref-title"] !== undefined)[0];
  const textArea = findAll(modal.body, (el) => el.attrs["data-new-pref-text"] !== undefined)[0];
  titleInput.value = "Chart labels";
  textArea.value = "Keep notes brief";
  findAll(modal.body, (el) => el.attrs["data-new-pref-submit"] !== undefined)[0].listeners.click[0]();

  assert.equal(findAll(modal.body, (el) => el.attrs["data-new-pref-form"] !== undefined).length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "custom:custom-1").length, 1);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-library-card"] === "custom:custom-1").length, 1);
  assert.equal(
    findAll(modal.body, (el) => el.attrs["data-library-card"] === "custom:custom-1")[0].attrs["data-library-active"],
    "true",
  );

  // Removing from active list keeps it in library as disabled, where it can be re-enabled.
  findAll(modal.body, (el) => el.attrs["data-rule-remove"] === "custom:custom-1")[0].listeners.click[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "custom:custom-1").length, 0);
  assert.equal(
    findAll(modal.body, (el) => el.attrs["data-library-card"] === "custom:custom-1")[0].attrs["data-library-active"],
    "false",
  );
  findAll(modal.body, (el) => el.attrs["data-library-toggle"] === "custom:custom-1")[0].listeners.click[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "custom:custom-1").length, 1);

  // Editing an active custom preference updates title and content live in both columns.
  findAll(modal.body, (el) => el.attrs["data-custom-edit"] === "custom-1")[0].listeners.click[0]();
  const editTitle = findAll(modal.body, (el) => el.attrs["data-custom-title"] === "custom-1")[0];
  const editText = findAll(modal.body, (el) => el.attrs["data-custom-rule"] === "custom-1")[0];
  editTitle.value = "Short chart labels";
  editTitle.listeners.input[0]();
  editText.value = "Keep labels concise";
  editText.listeners.input[0]();
  assert.match(findAll(modal.body, (el) => el.attrs["data-active-rule"] === "custom:custom-1")[0].textContent, /Short chart labels/);
  assert.match(findAll(modal.body, (el) => el.attrs["data-library-card"] === "custom:custom-1")[0].textContent, /Keep labels concise/);
  findAll(modal.body, (el) => el.attrs["data-custom-done"] === "custom-1")[0].listeners.click[0]();
  assert.equal(findAll(modal.body, (el) => el.attrs["data-custom-rule"] === "custom-1").length, 0);

  // Cancel discards everything.
  findAll(modal.body, (el) => el.attrs["data-library-toggle"] === "no-kill-by-name")[0].listeners.click[0]();
  const cancelBtn = findAll(modal.foot, (el) => el.textContent === "action.cancel")[0];
  await cancelBtn.listeners.click[0]();

  assert.equal(modal.closed, true);
  assert.equal(saveCalls, 0);
  assert.equal(
    findAll(panel, (el) => el.attrs["data-active-rule-summary"] === "no-kill-by-name").length,
    0,
  );
  assert.match(panel.textContent, /settings\.agent_rules\.custom_none/);
});

test("Save persists new custom preference with title and category, updates main page summary, and keeps modal open on errors", async () => {
  const savedPayloads = [];
  let shouldFail = true;
  context.__saveAgentRules = async (scope, payload) => {
    savedPayloads.push({ scope, payload });
    if (shouldFail) throw new Error("boom-save-error");
    return {
      can_edit_project: true,
      catalog: SAMPLE_CATALOG,
      project: {},
      personal: payload,
      effective: { version: "v9", lines: { en: ["C1. Always", "P1. By PID"] } },
    };
  };
  context.__reply = {
    can_edit_project: true,
    catalog: SAMPLE_CATALOG,
    project: {},
    personal: {},
    effective: { version: "v1", lines: { en: ["C1. Always"] } },
  };
  const dirtyChanges = [];
  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal", {
    onDirtyChange: (next) => dirtyChanges.push(next),
  });
  await flush();

  const modal = await openModalFrom(panel);
  findAll(modal.body, (el) => el.attrs["data-library-toggle"] === "no-kill-by-name")[0].listeners.click[0]();
  findAll(modal.body, (el) => el.attrs["data-library-add-pref"] !== undefined)[0].listeners.click[0]();
  findAll(modal.body, (el) => el.attrs["data-new-pref-title"] !== undefined)[0].value = "Cite paths";
  findAll(modal.body, (el) => el.attrs["data-new-pref-text"] !== undefined)[0].value = "Always cite paths";
  const catSelect = findAll(modal.body, (el) => el.attrs["data-new-pref-category"] !== undefined)[0];
  catSelect.value = "records";
  catSelect.listeners.change[0]();
  findAll(modal.body, (el) => el.attrs["data-new-pref-submit"] !== undefined)[0].listeners.click[0]();

  const saveBtn = findAll(modal.foot, (el) => el.attrs["data-save-agent-rules"] !== undefined)[0];
  assert.ok(saveBtn, "expected Save button with [data-save-agent-rules]");

  // Failed save keeps modal open and surfaces the error inside modal status.
  await saveBtn.listeners.click[0]();
  assert.equal(modal.closed, false);
  assert.match(findAll(modal.body, (el) => el.attrs["data-modal-status"] !== undefined)[0].textContent, /boom-save-error/);

  // Retrying after clearing error commits changes, updates main panel, and closes modal.
  shouldFail = false;
  await saveBtn.listeners.click[0]();
  assert.equal(modal.closed, true);
  assert.equal(savedPayloads.length, 2);
  assert.deepEqual(JSON.parse(JSON.stringify(savedPayloads[1])), {
    scope: "personal",
    payload: {
      rules: { "no-kill-by-name": { enabled: true } },
      custom: [{
        id: "custom-1",
        enabled: true,
        text: { en: "Always cite paths", zh: "" },
        title: { en: "Cite paths", zh: "" },
        category: "records",
      }],
    },
  });
  assert.equal(dirtyChanges.at(-1), false);
  assert.equal(
    findAll(panel, (el) => el.attrs["data-active-rule-summary"] === "no-kill-by-name").length,
    1,
  );
  assert.match(panel.textContent, /settings\.agent_rules\.custom_summary/);
  assert.match(panel.textContent, /v9/);
  assert.match(panel.textContent, /settings\.agent_rules\.saved/);
});

test("read-only project panel renders View preferences, skips inherited duplication, and disables edits inside modal", async () => {
  context.__reply = {
    can_edit_project: false,
    catalog: {
      rules: [
        { id: "plan-approval", kind: "preference", scope: "both", category: "workflow", default: true,
          title: { en: "Plan" }, text: { en: "Wait" } },
        { id: "no-kill-by-name", kind: "preference", scope: "both", category: "compute", default: false,
          title: { en: "PID" }, text: { en: "By PID" } },
      ],
    },
    project: { custom: [{ id: "proj-c1", enabled: true, title: { en: "Proj rule" }, text: { en: "Do X" } }] },
    personal: { rules: { "plan-approval": { enabled: false } } },
    effective: { version: "v3", lines: { en: ["C1"] } },
  };

  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "project");
  await flush();

  const text = panel.textContent;
  assert.doesNotMatch(text, /null|undefined/);
  assert.match(text, /settings\.agent_rules\.view_prefs/);
  assert.match(text, /settings\.agent_rules\.admin_only/);
  assert.deepEqual(
    findAll(panel, (el) => el.attrs["data-active-rule-summary"]).map((el) => el.attrs["data-active-rule-summary"]),
    ["plan-approval"],
  );
  assert.equal(findAll(panel, (el) => el.attrs["data-rule-origin"]).length, 0);
  assert.equal(findAll(panel, (el) => el.attrs["data-inherited-custom"]).length, 0);

  const modal = await openModalFrom(panel);
  assert.equal(modal.title, "settings.agent_rules.modal_title_project_readonly");
  assert.match(modal.body.textContent, /settings\.agent_rules\.inherit_note_project/);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-library-filter"] === "personal").length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-library-add-pref"] !== undefined).length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-rule-remove"]).length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-inherited-custom"]).length, 0);
  assert.equal(findAll(modal.foot, (el) => el.attrs["data-save-agent-rules"] !== undefined).length, 0);
  assert.deepEqual(modal.foot.childNodes.map((b) => b.textContent), ["action.close"]);

  assert.equal(findAll(modal.body, (el) => el.tagName === "INPUT" && el.attrs.type === "checkbox").length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-library-toggle"] === "no-kill-by-name")[0].disabled, true);
  modal.close(true);
});

test("desktop modal eliminates outer .modal-body scrollbar and pins status bar outside independent scroll columns", async () => {
  fakeWindow.innerWidth = 1280;
  const listenersBefore = (fakeWindowListeners.get("resize") || []).length;
  context.__reply = {
    can_edit_project: true,
    catalog: SAMPLE_CATALOG,
    project: { rules: { "taskspace-git-sync": { params: { sync_days: "7" } } } },
    personal: {},
    effective: { version: "v4", lines: { en: ["C1"] } },
  };
  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal");
  await flush();
  const modal = await openModalFrom(panel);

  assert.equal(modal.modal.style.width, "min(1160px, 94vw)");
  assert.equal(modal.modal.style.maxWidth, "94vw");
  assert.equal(modal.modal.style.maxHeight, "90vh");
  assert.equal(modal.modal.style.display, "flex");
  assert.equal(modal.modal.style.flexDirection, "column");
  assert.equal(modal.modal.style.overflow, "hidden");

  const modalBodyEl = modal.body.closest(".modal-body");
  assert.ok(modalBodyEl);
  assert.equal(modalBodyEl.style.flex, "1 1 auto");
  assert.equal(modalBodyEl.style.minHeight, "0");
  assert.equal(modalBodyEl.style.display, "flex");
  assert.equal(modalBodyEl.style.flexDirection, "column");
  assert.equal(modalBodyEl.style.overflow, "hidden");
  assert.equal(modalBodyEl.style.padding, "14px 18px 8px");

  assert.equal(modal.body.style.flex, "1 1 auto");
  assert.equal(modal.body.style.minHeight, "0");
  assert.equal(modal.body.style.overflow, "hidden");

  const columns = findAll(modal.body, (el) => el.attrs["data-modal-columns"] === "1")[0];
  assert.ok(columns);
  assert.equal(columns.style.display, "grid");
  assert.equal(columns.style.gridTemplateColumns, "minmax(0, 1fr) minmax(0, 1.15fr)");
  assert.equal(columns.style.flex, "1 1 auto");
  assert.equal(columns.style.height, "");
  assert.equal(columns.style.minHeight, "0");
  assert.equal(columns.style.overflow, "hidden");

  const leftCol = findAll(columns, (el) => el.attrs["data-modal-col"] === "active")[0];
  assert.ok(leftCol);
  assert.equal(leftCol.style.overflowY, "auto");
  assert.equal(leftCol.style.minHeight, "0");
  assert.equal(leftCol.style.borderRight, "1px solid var(--line-soft)");
  assert.equal(findAll(leftCol, (el) => el.attrs["data-modal-zone"] === "active").length, 1);
  assert.equal(findAll(leftCol, (el) => el.attrs["data-library-card"]).length, 0);

  const rightCol = findAll(columns, (el) => el.attrs["data-modal-col"] === "library")[0];
  assert.ok(rightCol);
  assert.equal(rightCol.style.overflow, "hidden");
  const toolbar = findAll(rightCol, (el) => el.attrs["data-agent-rules-toolbar"] !== undefined)[0];
  const libScroll = findAll(rightCol, (el) => el.attrs["data-modal-library-scroll"] !== undefined)[0];
  assert.ok(toolbar && libScroll);
  assert.equal(libScroll.style.flex, "1 1 auto");
  assert.equal(libScroll.style.minHeight, "0");
  assert.equal(libScroll.style.overflowY, "auto");
  assert.equal(findAll(libScroll, (el) => el.attrs["data-agent-rules-toolbar"] !== undefined).length, 0);
  assert.ok(findAll(libScroll, (el) => el.attrs["data-library-card"]).length > 0);
  const groupGrid = findAll(libScroll, (el) => el.style.gridTemplateColumns)[0];
  assert.equal(groupGrid.style.gridTemplateColumns, "repeat(auto-fill, minmax(220px, 1fr))");

  // Status bar stays pinned below the scrolling columns wrapper.
  assert.equal(findAll(columns, (el) => el.attrs["data-modal-status"] !== undefined).length, 0);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-modal-status"] !== undefined).length, 1);
  assert.equal(findAll(modal.body, (el) => el.attrs["data-modal-preview-meta"] !== undefined).length, 1);

  // Searching and filtering right column preserves left column's expanded rule node.
  findAll(leftCol, (el) => el.attrs["data-rule-configure"] === "taskspace-git-sync")[0].listeners.click[0]();
  const expandedInput = findAll(leftCol, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days")[0];
  assert.ok(expandedInput);
  const search = findAll(rightCol, (el) => el.attrs["data-library-search"] !== undefined)[0];
  search.value = "extra-rule";
  search.listeners.input[0]();
  assert.deepEqual(
    findAll(libScroll, (el) => el.attrs["data-library-card"]).map((el) => el.attrs["data-library-card"]),
    ["extra-rule"],
  );
  findAll(rightCol, (el) => el.attrs["data-category-chip"] === "compute")[0].listeners.click[0]();
  findAll(rightCol, (el) => el.attrs["data-library-filter"] === "disabled")[0].listeners.click[0]();
  assert.equal(findAll(leftCol, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days")[0], expandedInput);

  assert.equal((fakeWindowListeners.get("resize") || []).length, listenersBefore + 1);
  modal.close(true);
  assert.equal((fakeWindowListeners.get("resize") || []).length, listenersBefore);
});

test("narrow viewport restores .modal-body scroll and stacks columns cleanly", async () => {
  fakeWindow.innerWidth = 720;
  context.__reply = {
    can_edit_project: true,
    catalog: SAMPLE_CATALOG,
    project: {},
    personal: {},
    effective: { version: "v4", lines: { en: ["C1"] } },
  };
  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal");
  await flush();
  const modal = await openModalFrom(panel);

  const modalBodyEl = modal.body.closest(".modal-body");
  const columns = findAll(modal.body, (el) => el.attrs["data-modal-columns"] === "1")[0];
  const leftCol = findAll(columns, (el) => el.attrs["data-modal-col"] === "active")[0];
  const rightCol = findAll(columns, (el) => el.attrs["data-modal-col"] === "library")[0];
  const libScroll = findAll(rightCol, (el) => el.attrs["data-modal-library-scroll"] !== undefined)[0];

  assert.equal(modalBodyEl.style.overflowY, "auto");
  assert.equal(modalBodyEl.style.display, "block");
  assert.equal(columns.style.display, "flex");
  assert.equal(columns.style.flexDirection, "column");
  assert.equal(columns.style.overflowY, "visible");
  assert.equal(leftCol.style.borderRight, "");
  assert.equal(leftCol.style.overflowY, "visible");
  assert.equal(rightCol.style.overflow, "visible");
  assert.equal(libScroll.style.overflowY, "visible");

  // Growing viewport past 860 switches live to two-column independent scroll with hidden outer overflow.
  fakeWindow.innerWidth = 1100;
  fakeWindow.dispatch("resize");
  assert.equal(modalBodyEl.style.overflow, "hidden");
  assert.equal(modalBodyEl.style.display, "flex");
  assert.equal(columns.style.display, "grid");
  assert.equal(leftCol.style.borderRight, "1px solid var(--line-soft)");
  assert.equal(leftCol.style.overflowY, "auto");
  assert.equal(libScroll.style.overflowY, "auto");

  modal.close(true);
  fakeWindow.innerWidth = 1280;
});
