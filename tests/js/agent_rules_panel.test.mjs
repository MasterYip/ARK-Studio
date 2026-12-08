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
  constructor(tag) { super(); this.tagName = tag.toUpperCase(); this.attrs = {}; this.dataset = {}; this.style = {}; }
  setAttribute(key, value) { this.attrs[key] = String(value); }
  addEventListener() {}
  set className(value) { this.attrs.class = value; }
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
