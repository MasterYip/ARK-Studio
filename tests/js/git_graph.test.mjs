// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/git_graph.test.mjs
// Git Graph (T-0559): default-off registration, lane assignment from parent
// hashes, branch filtering, multi-repo rendering and empty states.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);
const PURE = ["workbench-model.js", "plugin-api.js", "view-plugins.js", "git-graph-model.js"];
const cache = new Map();

async function loadPure(name) {
  if (cache.has(name)) return cache.get(name);
  const source = await readFile(new URL(name, WEB), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  cache.set(name, mod);
  await mod.link((specifier) => loadPure(specifier.replace(/^\.\//, "")));
  return mod;
}

async function ns(name) {
  const mod = await loadPure(name);
  if (mod.status !== "evaluated") await mod.evaluate();
  return mod.namespace;
}

const wm = await ns("workbench-model.js");
const vp = await ns("view-plugins.js");
const gm = await ns("git-graph-model.js");

function fakeStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (key) => (map.has(key) ? map.get(key) : null),
    setItem: (key, value) => { map.set(key, String(value)); },
    removeItem: (key) => { map.delete(key); },
    map,
  };
}

test("Git Graph is an official built-in view, disabled by default", () => {
  const view = wm.VIEW_DEFAULTS.find((item) => item.id === "gitgraph");
  assert.ok(view, "VIEW_DEFAULTS has gitgraph");
  assert.equal(view.enabled, false);
  assert.equal(view.icon, "git");
  const manifest = vp.BUILTIN_MANIFESTS.find((item) => item.id === "gitgraph");
  assert.ok(manifest, "BUILTIN_MANIFESTS has gitgraph");
  assert.equal(manifest.builtin, true);
  assert.equal(manifest.enabled, false);

  // A fresh layout does not place it.
  const fresh = wm.createWorkbench();
  for (const name of wm.CONTAINERS) {
    assert.equal(fresh.containers[name].views.includes("gitgraph"), false, `${name} has no Git Graph by default`);
  }
  // A layout that stored its slot while enabled keeps that slot.
  const stored = {
    v: 1,
    containers: {
      left: { views: [], active: "", visible: true, size: 288 },
      right: { views: ["details", "gitgraph"], active: "gitgraph", visible: true, size: 430 },
      bottom: { views: [], active: "", visible: false, size: 260 },
    },
  };
  const kept = wm.normalizeWorkbench(stored);
  assert.ok(kept.containers.right.views.includes("gitgraph"), "stored slot survives disable");

  // Once registered, the catalog marks it enabled and a missing slot is
  // placed like any other view.
  const registry = vp.createRegistry();
  assert.equal(registry.viewDefaults().find((item) => item.id === "gitgraph").enabled, false);
  registry.register(manifest, {});
  const catalog = registry.viewDefaults();
  assert.equal(catalog.find((item) => item.id === "gitgraph").enabled, true);
  const placed = wm.normalizeWorkbench({ v: 1, containers: {} }, catalog);
  assert.ok(placed.containers.right.views.includes("gitgraph"), "enabled view is placed");

  // The per-browser toggle is off until set, and the pure model reads it.
  const storage = fakeStorage();
  assert.equal(gm.isGitGraphEnabled(storage), false);
  gm.setGitGraphEnabled(true, storage);
  assert.equal(gm.isGitGraphEnabled(storage), true);
  gm.setGitGraphEnabled(false, storage);
  assert.equal(gm.isGitGraphEnabled(storage), false);
});

test("lane assignment follows parent hashes through forks and merges", () => {
  const commits = [
    { hash: "c", parents: ["b", "x"] },
    { hash: "b", parents: ["a"] },
    { hash: "x", parents: ["a"] },
    { hash: "a", parents: [] },
  ];
  const layout = gm.laneLayout(commits);
  assert.equal(layout.rows.length, 4);
  assert.equal(layout.rows[0].lane, 0);
  assert.equal(layout.rows[0].parentLanes[0].lane, 0);
  assert.equal(layout.rows[0].parentLanes[1].lane, 1);
  assert.equal(layout.rows[1].lane, 0);
  assert.equal(layout.rows[2].lane, 1);
  assert.equal(layout.rows[2].parentLanes[0].lane, 0, "merge back into the first-parent lane");
  assert.equal(layout.rows[3].lane, 0);
  assert.ok(layout.laneCount >= 2);
  // Terabytes of history do not make the lane count unbounded.
  const wide = gm.laneLayout([{ hash: "root", parents: Array.from({ length: 40 }, (_, i) => `p${i}`) }]);
  assert.ok(wide.laneCount <= 12);
});

test("swimlanes keep branch colours and bend lanes like VS Code", () => {
  const layout = gm.swimlaneLayout([
    { hash: "m", parents: ["a", "b"] },
    { hash: "a", parents: ["root"] },
    { hash: "b", parents: ["root"] },
    { hash: "root", parents: [] },
  ]);
  assert.equal(layout.rows.length, 4);
  assert.equal(layout.rows[0].circleIndex, 0);
  assert.deepEqual(layout.rows[0].output.map((n) => n.id), ["a", "b"]);
  assert.equal(layout.rows[0].circleColor, layout.rows[0].output[0].color);
  assert.equal(layout.rows[1].circleIndex, 0);
  assert.equal(layout.rows[2].circleIndex, 1);
  assert.equal(layout.rows[2].circleColor, layout.rows[0].output[1].color);
  assert.ok(layout.laneCount >= 2);
  const wide = gm.swimlaneLayout([{ hash: "root", parents: Array.from({ length: 40 }, (_, i) => `p${i}`) }]);
  assert.ok(wide.laneCount <= 12);
});

test("branch filtering keeps only commits reachable from the branch tip", () => {
  const commits = [
    { hash: "f2", parents: ["f1"], subject: "feature tip" },
    { hash: "m2", parents: ["m1"], subject: "main tip" },
    { hash: "f1", parents: ["base"], subject: "feature" },
    { hash: "m1", parents: ["base"], subject: "main" },
    { hash: "base", parents: [], subject: "base" },
  ];
  const repo = {
    ok: true, commits,
    branches: [{ name: "main", tip: "m2" }, { name: "feature", tip: "f2" }],
  };
  assert.deepEqual(gm.filterRepoCommits(repo, "feature").map((c) => c.hash), ["f2", "f1", "base"]);
  assert.deepEqual(gm.filterRepoCommits(repo, "main").map((c) => c.hash), ["m2", "m1", "base"]);
  assert.deepEqual(gm.filterRepoCommits(repo, "missing"), []);
  assert.deepEqual(gm.filterRepoCommits(repo, "").map((c) => c.hash), ["f2", "m2", "f1", "m1", "base"]);
});

// ---------------------------------------------------------------- rendering
const HTML_NS = "http://www.w3.org/1999/xhtml";
const SVG_NS = "http://www.w3.org/2000/svg";

class El {
  constructor(tag, namespaceURI = HTML_NS) {
    this.tagName = namespaceURI === SVG_NS ? String(tag) : String(tag).toUpperCase();
    this.namespaceURI = namespaceURI;
    this.children = [];
    this.attrs = {};
    this.style = {};
    this.dataset = {};
    this.listeners = new Map();
    this._className = "";
    this.textContent = "";
    this.value = "";
    this.checked = false;
    const el = this;
    this.classList = {
      add(...names) { el._className = [...new Set([...el._className.split(" ").filter(Boolean), ...names])].join(" "); },
      remove(...names) { el._className = el._className.split(" ").filter((n) => n && !names.includes(n)).join(" "); },
      toggle(name, on) { if (on ?? !this.contains(name)) this.add(name); else this.remove(name); },
      contains(name) { return el._className.split(" ").includes(name); },
    };
  }
  get className() { return this._className; }
  set className(val) {
    if (this.namespaceURI === SVG_NS) throw new TypeError("Cannot assign className on SVGElement; use setAttribute('class', ...)");
    this._className = String(val);
  }
  appendChild(child) { if (child !== null && child !== undefined && child !== false) this.children.push(child); return child; }
  append(...children) { for (const child of children) this.appendChild(child); }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  setAttribute(name, value) {
    this.attrs[name] = String(value);
    if (name === "class") this._className = String(value);
  }
  getAttribute(name) { return this.attrs[name] ?? null; }
  addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, []); this.listeners.get(type).push(fn); }
  removeEventListener() {}
  emit(type, props = {}) {
    const event = { type, target: this, preventDefault() { this.defaultPrevented = true; }, ...props };
    for (const fn of this.listeners.get(type) || []) fn(event);
    return event;
  }
  contains(node) { return node === this || this.children.some((child) => child instanceof El && child.contains(node)); }
  querySelector() { return null; }
  focus() { this.focused = true; }
  get isConnected() { return true; }
  get text() {
    return [this.textContent, ...this.children.map((child) => (child instanceof El ? child.text : String(child)))].join(" ");
  }
  findAll(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const child of this.children) if (child instanceof El) child.findAll(pred, out);
    return out;
  }
}

let testBody = null;

async function panelFor(payload, options = {}) {
  const documentEl = new El("document");
  const body = new El("body");
  testBody = body;
  const context = vm.createContext({
    document: {
      body,
      activeElement: null,
      createElement: (tag) => new El(tag, HTML_NS),
      createElementNS: (ns, tag) => new El(tag, ns),
      addEventListener() {},
      removeEventListener() {},
    },
    console, Date, Math, JSON, Number, String, Array, Object, Set, Map, Promise, Error, Intl,
  });
  const dom = new vm.SyntheticModule(["h", "clear", "fmtDateTime"], function () {
    this.setExport("h", (tag, props, ...children) => {
      const el = new El(tag);
      for (const [key, value] of Object.entries(props || {})) {
        if (value === undefined || value === null || value === false) continue;
        if (key === "class") el.className = value;
        else if (key === "style") Object.assign(el.style, value);
        else if (key === "dataset") Object.assign(el.dataset, value);
        else if (key.startsWith("on") && typeof value === "function") el.addEventListener(key.slice(2), value);
        else if (key === "checked") el.checked = Boolean(value);
        else if (key === "selected") el.selected = Boolean(value);
        else if (key === "value") el.value = value;
        else el.setAttribute(key, value);
      }
      for (const child of children.flat(Infinity)) {
        if (child === null || child === undefined || child === false) continue;
        el.appendChild(child instanceof El ? child : String(child));
      }
      return el;
    });
    this.setExport("clear", (el) => { el.children = []; });
    this.setExport("fmtDateTime", (value) => value || "—");
  }, { context });
  const i18n = new vm.SyntheticModule(["t"], function () {
    this.setExport("t", (key, vars) => (vars && Object.keys(vars).length ? `${key} ${JSON.stringify(vars)}` : key));
  }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () { this.setExport("icon", () => new El("svg")); }, { context });
  const api = new vm.SyntheticModule(["api"], function () {
    this.setExport("api", { gitGraph: async () => payload });
  }, { context });
  const model = new vm.SourceTextModule(await readFile(new URL("git-graph-model.js", WEB), "utf8"), { context });
  await model.link(() => { throw new Error("git-graph-model.js must remain dependency-free"); });
  await model.evaluate();
  const view = new vm.SourceTextModule(await readFile(new URL("git-graph-view.js", WEB), "utf8"), { context });
  await view.link((specifier) => {
    if (specifier === "./dom.js") return dom;
    if (specifier === "./i18n.js") return i18n;
    if (specifier === "./icons.js") return icons;
    if (specifier === "./api.js") return api;
    if (specifier === "./git-graph-model.js") return model;
    throw new Error(`unexpected import ${specifier}`);
  });
  await view.evaluate();
  const panel = view.namespace.createGitGraphPanel({ fetchGraph: async () => payload, ...options });
  await panel.shown();
  return panel;
}

const alpha = {
  name: "Alpha", path: "/work/alpha", root: "/work/alpha", ok: true, branch: "main",
  branches: [{ name: "main", tip: "a2", current: true }],
  commits: [
    { hash: "a2", short: "a2", parents: ["a1"], author: "Ann", date: "2026-01-02T00:00:00Z", subject: "Alpha two", refs: [{ name: "main", kind: "branch" }] },
    { hash: "a1", short: "a1", parents: [], author: "Ann", date: "2026-01-01T00:00:00Z", subject: "Alpha one", refs: [] },
  ],
};
const beta = {
  name: "Beta", path: "/work/beta", root: "/work/beta", ok: true, branch: "dev",
  branches: [{ name: "dev", tip: "b1", current: true }],
  commits: [
    { hash: "b1", short: "b1", parents: [], author: "Bob", date: "2026-02-01T00:00:00Z", subject: "Beta one", refs: [{ name: "dev", kind: "branch" }] },
  ],
};

test("renders every repository with its commits and refs", async () => {
  const panel = await panelFor({ limit: 100, repos: [alpha, beta] });
  const sections = panel.el.findAll((el) => el.className.split(" ").includes("gg-repo"));
  assert.equal(sections.length, 2);
  assert.match(panel.el.text, /Alpha two/);
  assert.match(panel.el.text, /Beta one/);
  assert.match(panel.el.text, /\/work\/alpha/);
  assert.match(panel.el.text, /\/work\/beta/);
  const rows = panel.el.findAll((el) => el.tagName === "TR" && el.className.split(" ").includes("gg-row"));
  assert.equal(rows.length, 3);
  const svgs = panel.el.findAll((el) => el.tagName.toLowerCase() === "svg" && el.className.split(" ").includes("gg-graph"));
  assert.equal(svgs.length, 3);
  const firstSvg = svgs[0];
  assert.equal(firstSvg.namespaceURI, SVG_NS, "graph SVG must use the SVG namespace so browsers render it");
  for (const child of firstSvg.children) {
    assert.equal(child.namespaceURI, SVG_NS, `SVG child <${child.tagName}> must use the SVG namespace`);
  }
  assert.ok(Number.parseFloat(firstSvg.style.width) > 0, "graph SVG has an explicit visible width");
  assert.equal(panel.el.findAll((el) => el.className.split(" ").includes("gg-col-resizer")).length, 10,
    "each repository table exposes five column resize handles");
});

test("swimlane SVG renders pass-through lines, merge forks, and convergence curves in SVG namespace", async () => {
  const branched = {
    name: "Branched", path: "/work/branched", root: "/work/branched", ok: true, branch: "main",
    branches: [{ name: "main", tip: "m", current: true }],
    commits: [
      { hash: "m", short: "m", parents: ["a", "b"], author: "Ann", date: "2026-01-04T00:00:00Z", subject: "Merge b into main", refs: [{ name: "main", kind: "branch" }] },
      { hash: "a", short: "a", parents: ["root"], author: "Ann", date: "2026-01-03T00:00:00Z", subject: "Main commit", refs: [] },
      { hash: "b", short: "b", parents: ["root"], author: "Bob", date: "2026-01-02T00:00:00Z", subject: "Feature commit", refs: [] },
      { hash: "root", short: "root", parents: [], author: "Ann", date: "2026-01-01T00:00:00Z", subject: "Root", refs: [] },
    ],
  };
  const panel = await panelFor({ limit: 100, repos: [branched] });
  const svgs = panel.el.findAll((el) => el.tagName.toLowerCase() === "svg" && el.className.split(" ").includes("gg-graph"));
  assert.equal(svgs.length, 4);
  for (const svg of svgs) assert.equal(svg.namespaceURI, SVG_NS);
  // Row 0 (merge): has a merge-styled circle and a Bezier fork curve to lane 1.
  const mDot = svgs[0].children.find((c) => c.tagName === "circle");
  assert.ok(mDot.className.includes("gg-dot-merge"), "merge commit dot has gg-dot-merge");
  const mPaths = svgs[0].children.filter((c) => c.tagName === "path").map((p) => p.getAttribute("d"));
  assert.ok(mPaths.some((d) => d.includes("C")), "merge row draws a fork curve to the second parent lane");
  // Row 1 (commit `a` on lane 0): lane 1 (`b`) must pass all the way from y=0 to y=30, not stop at y=15.
  const aPaths = svgs[1].children.filter((c) => c.tagName === "path").map((p) => p.getAttribute("d"));
  assert.ok(aPaths.includes("M28 0 L28 30"), `pass-through lane 1 must span full row height, got: ${JSON.stringify(aPaths)}`);
  // Row 2 (commit `b` on lane 1 converging onto `root` in lane 0): must curve from x=28 to x=14.
  const bPaths = svgs[2].children.filter((c) => c.tagName === "path").map((p) => p.getAttribute("d"));
  assert.ok(bPaths.some((d) => d.startsWith("M28 15 C") && d.endsWith(" 14 30")),
    `converging branch must curve to parent lane 0, got: ${JSON.stringify(bPaths)}`);
});

test("uses the VS Code graph columns and opens a full-screen panel", async () => {
  const panel = await panelFor({ limit: 100, repos: [alpha] });
  const headers = panel.el.findAll((el) => el.tagName === "TH").map((el) => el.text.trim());
  assert.deepEqual(headers, [
    "gitgraph.column.graph", "gitgraph.column.description",
    "gitgraph.column.date", "gitgraph.column.author", "gitgraph.column.commit",
  ]);
  const button = panel.el.findAll((el) => el.className.includes("gg-fs-open-btn"))[0];
  assert.ok(button, "toolbar has an open-full-screen action");
  button.emit("click");
  assert.equal(testBody.children.length, 1, "full-screen overlay is mounted on the body");
  assert.ok(testBody.children[0].className.includes("gg-fs-overlay"), "overlay wraps the dialog");
  assert.doesNotMatch(testBody.children[0].text, /\bnull\b/i, "full-screen toolbar does not print a null placeholder");
});

test("branch filter hides commits outside the selected branch", async () => {
  const panel = await panelFor({ limit: 100, repos: [alpha, beta] }, { branch: "dev" });
  assert.match(panel.el.text, /Beta one/);
  assert.doesNotMatch(panel.el.text, /Alpha two/);
  assert.match(panel.el.text, /gitgraph\.empty\.branch/);
});

test("empty state when the project has no registered repository", async () => {
  const panel = await panelFor({ limit: 100, repos: [] });
  assert.equal(panel.el.findAll((el) => el.className.split(" ").includes("gg-repo")).length, 0);
  assert.match(panel.el.text, /gitgraph\.empty\.no_repos/);
});

test("a non-git repository reports its own error without hiding the others", async () => {
  const bad = { name: "Broken", path: "/work/broken", ok: false, error: "not a Git repository", commits: [], branches: [] };
  const panel = await panelFor({ limit: 100, repos: [bad, beta] });
  assert.match(panel.el.text, /gitgraph\.repo_error/);
  assert.match(panel.el.text, /not a Git repository/);
  assert.match(panel.el.text, /Beta one/);
});
