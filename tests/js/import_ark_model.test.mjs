// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Ideas › Import from another ARK project: the source picker, the mapping
// of ARK's filter model onto the source graph request, the preview rows,
// the [[prj_xxx/UID]] references and the strings in both languages.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";


const context = vm.createContext({});
const modules = new Map();
async function load(url) {
  if (modules.has(url.href)) return modules.get(url.href);
  const module = new vm.SourceTextModule(await readFile(url, "utf8"), { context, identifier: url.href });
  modules.set(url.href, module);
  await module.link((specifier, parent) => load(new URL(specifier, parent.identifier)));
  return module;
}
// The model imports state.js (the filter model), which reads a few browser
// globals when it loads: run it in its own context, as filter_store.test does.
const browser = vm.createContext({ URLSearchParams, location: { search: "" },
  localStorage: { getItem() { return null; }, setItem() {}, removeItem() {} }, document: { documentElement: { dataset: {} } } });
const loaded = new Map();
async function loadIn(url) {
  if (loaded.has(url.href)) return loaded.get(url.href);
  const module = new vm.SourceTextModule(await readFile(url, "utf8"), { context: browser, identifier: url.href });
  loaded.set(url.href, module);
  await module.link((specifier, parent) => {
    // As in filter_store.test: no theme or language machinery.
    if (specifier === "./appearance.js") return new vm.SyntheticModule(["applyAppearance", "readThemePref", "resolveTheme"], function () {
      this.setExport("applyAppearance", () => {});
      this.setExport("readThemePref", () => null);
      this.setExport("resolveTheme", () => "light");
    }, { context: browser });
    if (specifier === "./i18n.js") return new vm.SyntheticModule(["getLang", "setLang"], function () {
      this.setExport("getLang", () => "en");
      this.setExport("setLang", (lang) => lang);
    }, { context: browser });
    return loadIn(new URL(specifier, parent.identifier));
  });
  return module;
}
const model = await loadIn(new URL("../../ark_studio/web/js/import-ark-model.js", import.meta.url));
await model.evaluate();
const stateModule = await loadIn(new URL("../../ark_studio/web/js/state.js", import.meta.url));
const {
  INFOHUB_SOURCE, importSources, pickImportSource, isArkSource, importGraphParams, importRequest, parseCrossRef,
  markImported, IMPORTED_COLOR, INFOHUB_PATH_KEY, readInfoHubPath, rememberInfoHubPath,
} = model.namespace;
const { emptyFilters } = stateModule.namespace;
// Values from the vm realm compare by JSON (another realm's Array and Object).
const same = (a, b) => assert.equal(JSON.stringify(a), JSON.stringify(b));
const markdown = await load(new URL("../../ark_studio/web/js/markdown.js", import.meta.url));
await markdown.evaluate();
const { markdownInlineTokens } = markdown.namespace;

test("source picker: InfoHub always first, then other projects, no demo or current", () => {
  const projects = [{ id: "prj_a", name: "A" }, { id: "prj_b", name: "B" }, { id: "ark-demo", name: "Demo", demo: true }];
  same(importSources(projects, "prj_a").map((s) => s.id), [INFOHUB_SOURCE, "prj_b"]);
  // InfoHub is offered even with no other project (it used to need "Show advanced features").
  same(importSources([], "prj_a").map((s) => [s.id, s.name, s.kind]), [[INFOHUB_SOURCE, "InfoHub", "infohub"]]);
  const sources = importSources(projects, "prj_a");
  assert.equal(pickImportSource("prj_b", sources), "prj_b");
  assert.equal(pickImportSource("prj_gone", sources), INFOHUB_SOURCE);
  assert.equal(pickImportSource("", []), "");
  assert.equal(isArkSource("prj_b"), true);
  assert.equal(isArkSource(INFOHUB_SOURCE), false);
  assert.equal(isArkSource(""), false);
});

test("ARK filters map onto the source graph request", () => {
  same(importGraphParams("prj_b", emptyFilters()), { project: "prj_b", limit: 1000 });
  const f = { ...emptyFilters(), q: "tokenizer", types: ["idea", "task"], statuses: ["open"], importanceLevels: ["p1"],
    tags: ["topic:nlp"], assignees: ["me"], timeMode: "overdue", context: true, roots: true };
  const p = importGraphParams("prj_b", f);
  assert.equal(p.project, "prj_b");
  assert.equal(p.q, "tokenizer");
  same(p.types, ["idea", "task"]);
  same(p.statuses, ["open"]);
  same(p.importance, ["p1"]);
  same(p.tags, ["topic:nlp"]);
  same(p.assignee, ["me"]);
  assert.equal(p.overdue, "1");
  assert.equal(p.roots, "1");
  assert.equal(p.context, "1");
});

test("request body", () => {
  same(importRequest({ project: "prj_b", uids: ["I-0001", "I-0001", "", "T-0002"], withChildren: 1, lang: "zh" }),
    { project: "prj_b", units: ["I-0001", "T-0002"], with_children: true, lang: "zh" });
  same(importRequest({ project: "prj_b", uids: ["I-0001"] }), { project: "prj_b", units: ["I-0001"], with_children: false, lang: "en" });
});

test("InfoHub dataset path: remembered in this browser, empty means auto-detect", () => {
  const data = new Map();
  const storage = { getItem: (k) => (data.has(k) ? data.get(k) : null), setItem: (k, v) => data.set(k, String(v)), removeItem: (k) => data.delete(k) };
  assert.equal(INFOHUB_PATH_KEY, "ark.infoHubPath", "the key existing browsers already use");
  assert.equal(readInfoHubPath(storage), "");
  assert.equal(rememberInfoHubPath(storage, "  D:/ark "), "D:/ark");
  assert.equal(data.get("ark.infoHubPath"), "D:/ark");
  assert.equal(readInfoHubPath(storage), "D:/ark");
  assert.equal(rememberInfoHubPath(storage, ""), "");
  assert.equal(data.has("ark.infoHubPath"), false);
  const broken = { getItem() { throw new Error("denied"); }, setItem() { throw new Error("denied"); }, removeItem() { throw new Error("denied"); } };
  assert.equal(readInfoHubPath(broken), "");
  assert.equal(rememberInfoHubPath(broken, "x"), "x");
});

test("a click on a source node shows its details and does not import", async () => {
  const src = await readFile(new URL("../../ark_studio/web/js/import-ark.js", import.meta.url), "utf8");
  const select = /onSelect: \(node, dbl, event\) => \{([\s\S]*?)\n    \},/.exec(src);
  assert.ok(select, "the source graph has an onSelect handler");
  assert.match(select[1], /openSourceCard\(/);
  assert.doesNotMatch(select[1], /import(Now|ArkApply)|dropImport/);
  // The card imports only from its buttons.
  const card = src.slice(src.indexOf("export async function openSourceCard"), src.indexOf("async function importNow("));
  assert.ok(card.length > 200);
  const calls = [...card.matchAll(/importNow\(/g)].length;
  assert.equal(calls, 1, "one import call, inside the buttons' handler");
  assert.match(card, /const run = \(withChildren\) => async \(\) => \{\s*closeSourceCard\(\);\s*await importNow\(/);
  assert.doesNotMatch(card, /importArkApply/);
  // No bulk import controls in the pane head.
  assert.doesNotMatch(src, /data-import-filtered|importWithChildren|openImportPreview/);
  // A drag copies the dragged nodes only.
  const drop = src.slice(src.indexOf("async function dropImport"), src.indexOf("// ------------------------------------------------------------------ card"));
  assert.match(drop, /importRequest\(\{ project, uids: nodes\.map\(\(n\) => n\.uid\), lang: getLang\(\) \}\)/);
});

test("the source node card closes when it loses focus", async () => {
  // Run openSourceCard against a minimal DOM: listeners are recorded so the
  // test can fire the events the browser would.
  const listeners = { document: new Map(), window: new Map() };
  const on = (map) => (type, fn) => { map.set(type, [...(map.get(type) || []), fn]); };
  const off = (map) => (type, fn) => { map.set(type, (map.get(type) || []).filter((f) => f !== fn)); };
  const fire = (map, type, event) => { for (const fn of [...(map.get(type) || [])]) fn(event); };
  const src = await readFile(new URL("../../ark_studio/web/js/import-ark.js", import.meta.url), "utf8");
  const start = src.indexOf("let sourceCard = null;");
  const end = src.indexOf("  let data;\n  try { data = await api.importArkUnit");
  assert.ok(start > 0 && end > start);
  const part = src.slice(start, end) + "\n}\nreturn { openSourceCard, closeSourceCard, get card() { return sourceCard; } };";
  const removed = [];
  const makeEl = () => {
    const el = { children: [], remove() { removed.push(el); }, contains: (x) => x === el || el.children.includes(x),
      appendChild(c) { el.children.push(c); }, style: {} };
    return el;
  };
  const h = () => makeEl();
  const document = { addEventListener: on(listeners.document), removeEventListener: off(listeners.document),
    getElementById: () => makeEl(), body: makeEl() };
  const window = { addEventListener: on(listeners.window), removeEventListener: off(listeners.window) };
  const body = part.replace("export async function openSourceCard", "async function openSourceCard").replace("export function closeSourceCard", "function closeSourceCard");
  const mod = new Function("h", "t", "icon", "placeFloating", "document", "window", body)(h, (k) => k, () => makeEl(), () => {}, document, window);
  const count = () => (listeners.document.get("pointerdown") || []).length + (listeners.window.get("blur") || []).length;

  const cases = [
    ["a press outside (graph background, other pane, toolbar, or a drag start)", () => fire(listeners.document, "pointerdown", { target: {} })],
    ["Esc", () => fire(listeners.document, "keydown", { key: "Escape", stopPropagation() {} })],
    ["the window losing focus", () => fire(listeners.window, "blur", {})],
  ];
  for (const [what, act] of cases) {
    mod.openSourceCard({}, "prj_b", { uid: "I-0001", title: "x" });
    const card = mod.card;
    assert.ok(card, what);
    // A press inside the card keeps it.
    fire(listeners.document, "pointerdown", { target: card });
    assert.equal(mod.card, card, `${what}: a press inside keeps the card`);
    act();
    assert.equal(mod.card, null, `${what}: closes the card`);
    assert.ok(removed.includes(card), `${what}: removed from the page`);
    assert.equal(count(), 0, `${what}: listeners removed`);
  }
  // Another node replaces the card.
  mod.openSourceCard({}, "prj_b", { uid: "I-0001" });
  const first = mod.card;
  mod.openSourceCard({}, "prj_b", { uid: "I-0002" });
  assert.notEqual(mod.card, first);
  assert.ok(removed.includes(first));
  assert.equal((listeners.document.get("pointerdown") || []).length, 1, "one card, one set of listeners");
  mod.closeSourceCard();
});

test("InfoHub's dataset path is set in the Import filters, not in Settings", async () => {
  const read = (rel) => readFile(new URL(`../../ark_studio/web/js/${rel}`, import.meta.url), "utf8");
  const [settings, tabs, components] = await Promise.all([read("views/settings.js"), read("settings-tabs.js"), read("components.js")]);
  assert.doesNotMatch(settings, /infoHubPath|settings\.infohub\./);
  assert.doesNotMatch(tabs, /infohubSource/);
  assert.match(components, /function infoHubPathField\(/);
  assert.match(components, /rememberInfoHubPath\(/);
  for (const key of ["filters.infohub.path_server", "filters.infohub.path_local", "filters.infohub.path_auto", "import_ark.import_this", "import_ark.hint"]) {
    assert.ok(EN[key] && ZH[key], key);
  }
  assert.ok(!Object.keys(EN).some((k) => k.startsWith("settings.infohub.")));
});

test("cross-project references parse and render as references", () => {
  same(parseCrossRef("prj_0a1b2c3d4e/T-0042"), { project: "prj_0a1b2c3d4e", uid: "T-0042" });
  assert.equal(parseCrossRef("T-0042"), null);
  const refs = markdownInlineTokens("from [[prj_ab12/I-0003]] and [[T-0001]]").filter((tk) => tk.type === "arkReference");
  assert.equal(refs.map((tk) => tk.text).join(" "), "prj_ab12/I-0003 T-0001"); // the vm realm has its own Array
});

test("every import string exists in English and Chinese", () => {
  const keys = Object.keys(EN).filter((k) => k.startsWith("import_ark.")).concat("refs.other_project", "ideas.import_toggle_title");
  assert.ok(keys.length > 10);
  for (const key of keys) assert.ok(ZH[key], `missing zh: ${key}`);
  for (const key of Object.keys(ZH).filter((k) => k.startsWith("import_ark."))) assert.ok(EN[key], `missing en: ${key}`);
  assert.equal(ZH["ideas.import"], "导入");
  assert.equal(EN["ideas.import"], "Import");
});

test("source nodes with a copy here are greyed and name the copy; others stay as they are", () => {
  const nodes = [{ uid: "I-0001", title: "a" }, { uid: "I-0002", title: "b", customColor: "#123" }];
  const out = markImported(nodes, { "I-0002": "I-0007" });
  assert.equal(out.count, 1);
  assert.equal(out.nodes[0], nodes[0]);
  assert.equal(out.nodes[1].importedAs, "I-0007");
  assert.equal(out.nodes[1].customColor, IMPORTED_COLOR);
  assert.equal(nodes[1].customColor, "#123", "input not mutated");
  assert.equal(markImported(nodes, null).count, 0);
});

