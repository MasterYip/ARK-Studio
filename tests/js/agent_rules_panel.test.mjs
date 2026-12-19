// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/agent_rules_panel.test.mjs
// The agent rules panel renders with the real dom.js helpers on a small fake
// DOM whose Element.append behaves like the browser's: it turns null into the
// text "null".  An editable panel must not show that stray "null".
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
  constructor(tag) { super(); this.tagName = tag.toUpperCase(); this.attrs = {}; this.dataset = {}; this.style = {}; this.listeners = {}; this.checked = false; }
  setAttribute(key, value) { this.attrs[key] = String(value); }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  set className(value) { this.attrs.class = value; }
}

function findAll(node, pred, out = []) {
  if (node instanceof FakeElement && pred(node)) out.push(node);
  for (const child of node.childNodes || []) findAll(child, pred, out);
  return out;
}

const context = vm.createContext({
  Node: FakeNode,
  document: { createElement: (tag) => new FakeElement(tag), createTextNode: (text) => new FakeText(text) },
  setTimeout: () => 0, clearTimeout: () => {}, requestAnimationFrame: () => 0, console,
});

const STUBS = {
  "./i18n.js": "export const t = (key) => key; export const getLang = () => 'en'; export const locale = () => 'en'; export const typeLabel = (x) => x;",
  "../i18n.js": "export const t = (key) => key; export const getLang = () => 'en';",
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
  };`,
  "./onboarding.js": "export const setComposedRules = () => {};",
};

const cache = new Map();
async function load(path, specifier) {
  const key = STUBS[specifier] ? `stub:${specifier}` : path;
  if (cache.has(key)) return cache.get(key);
  const source = STUBS[specifier] ?? await readFile(new URL(`../../ark_studio/web/js/${path}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: key, context });
  cache.set(key, module);
  const dir = path.includes("/") ? path.slice(0, path.lastIndexOf("/") + 1) : "";
  await module.link((spec) => {
    if (STUBS[spec]) return load(spec, spec);
    const resolved = new URL(spec, `file:///${dir}`).pathname.slice(1);
    return load(resolved, spec);
  });
  return module;
}

const panelModule = await load("views/agent-rules-panel.js", "views/agent-rules-panel.js");
await panelModule.evaluate();
const { agentRulesPanel } = panelModule.namespace;

test("an editable agent rules panel shows no stray null", async () => {
  context.__reply = {
    catalog: { rules: [{ id: "req", kind: "required", title: { en: "Req" }, text: { en: "Always" } }] },
    personal: { custom: [{ id: "c1", enabled: true, text: { en: "My rule" } }] },
    effective: { version: "v1", lines: { en: ["Always"] } },
  };
  const panel = agentRulesPanel({ S: {} }, "personal");
  await new Promise((resolve) => setImmediate(resolve));
  const text = panel.textContent;
  assert.match(text, /settings\.agent_rules\.custom/);
  assert.match(text, /settings\.agent_rules\.add_custom/);
  assert.doesNotMatch(text, /null|undefined/);
});

test("personal panel shows inherited project baseline, override badges, and reset action", async () => {
  context.__reply = {
    can_edit_project: true,
    catalog: {
      rules: [
        { id: "req", kind: "required", scope: "ark", title: { en: "Req" }, text: { en: "Always" } },
        { id: "plan-approval", kind: "preference", scope: "both", default: true,
          title: { en: "Plan approval" }, text: { en: "Wait for approval" }, off_text: { en: "Start immediately" } },
        { id: "taskspace-git-sync", kind: "preference", scope: "both", default: true,
          title: { en: "Taskspace sync" }, text: { en: "Sync" },
          params: [{ id: "sync_days", default: "3", label: { en: "Days" } }] },
        { id: "no-kill-by-name", kind: "preference", scope: "both", default: false,
          title: { en: "PID only" }, text: { en: "By PID" } },
      ],
    },
    project: {
      rules: {
        "plan-approval": { enabled: false },
        "taskspace-git-sync": { params: { sync_days: "7" } },
      },
    },
    personal: {
      rules: {
        "taskspace-git-sync": { params: { sync_days: "5" } },
      },
    },
    effective: { version: "v2", lines: { en: ["Always"] } },
  };

  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "personal");
  await new Promise((resolve) => setImmediate(resolve));

  const text = panel.textContent;
  assert.doesNotMatch(text, /null|undefined/);
  assert.match(text, /settings\.agent_rules\.inherit_note_personal/);

  // Inherited from project: plan-approval checkbox reflects project's false + off_text + project badge.
  const planBox = findAll(panel, (el) => el.attrs["data-rule"] === "plan-approval")[0];
  assert.equal(planBox.checked, false);
  assert.match(text, /Start immediately/);

  // Origins: plan-approval=project, taskspace-git-sync=personal, no-kill-by-name=default.
  const origins = findAll(panel, (el) => el.attrs["data-rule-origin"]).map((el) => el.attrs["data-rule-origin"]);
  assert.deepEqual(origins, ["project", "personal", "default"]);

  // Personal override shows reset button to inherit project; clicking it restores project's sync_days="7".
  const resetBtns = findAll(panel, (el) => el.attrs["data-rule-reset"]);
  assert.equal(resetBtns.length, 1);
  assert.equal(resetBtns[0].attrs["data-rule-reset"], "taskspace-git-sync");
  assert.equal(resetBtns[0].textContent, "settings.agent_rules.reset_to_project");

  const syncInputBefore = findAll(panel, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days")[0];
  assert.equal(syncInputBefore.value, "5");

  // Click reset -> reverts to inherited project value "7" and removes reset button.
  resetBtns[0].listeners.click[0]();
  const syncInputAfter = findAll(panel, (el) => el.attrs["data-rule-param"] === "taskspace-git-sync.sync_days")[0];
  assert.equal(syncInputAfter.value, "7");
  assert.equal(findAll(panel, (el) => el.attrs["data-rule-reset"]).length, 0);
  const originsAfter = findAll(panel, (el) => el.attrs["data-rule-origin"]).map((el) => el.attrs["data-rule-origin"]);
  assert.deepEqual(originsAfter, ["project", "project", "default"]);

  // Typing a new param value updates origin badge and reset button in-place without re-rendering the input.
  syncInputAfter.value = "10";
  syncInputAfter.listeners.input[0]();
  const originsEdited = findAll(panel, (el) => el.attrs["data-rule-origin"]).map((el) => el.attrs["data-rule-origin"]);
  assert.deepEqual(originsEdited, ["project", "personal", "default"]);
  assert.equal(findAll(panel, (el) => el.attrs["data-rule-reset"]).length, 1);
});

test("project panel shows all preferences and baseline inheritance helper note", async () => {
  context.__reply = {
    can_edit_project: true,
    catalog: {
      rules: [
        { id: "plan-approval", kind: "preference", scope: "both", default: true, title: { en: "Plan" }, text: { en: "Wait" } },
        { id: "no-kill-by-name", kind: "preference", scope: "both", default: false, title: { en: "PID" }, text: { en: "By PID" } },
      ],
    },
    project: {},
    personal: { rules: { "plan-approval": { enabled: false } } },
    effective: { version: "v3", lines: { en: ["C1"] } },
  };

  const panel = agentRulesPanel({ S: { project: { id: "p1" } } }, "project");
  await new Promise((resolve) => setImmediate(resolve));

  const text = panel.textContent;
  assert.doesNotMatch(text, /null|undefined/);
  assert.match(text, /settings\.agent_rules\.inherit_note_project/);
  // Project panel shows all preference rules and does NOT inherit personal overrides into the project draft.
  const boxes = findAll(panel, (el) => el.attrs["data-rule"]);
  assert.deepEqual(boxes.map((el) => el.attrs["data-rule"]), ["plan-approval", "no-kill-by-name"]);
  assert.equal(boxes[0].checked, true);
  assert.equal(findAll(panel, (el) => el.attrs["data-rule-origin"]).length, 0);
});
