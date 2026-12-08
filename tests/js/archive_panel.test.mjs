// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/archive_panel.test.mjs
// Settings › Project › Data › Archive project (views/archive-panel.js): who
// sees the panel, what it says in each state, and what a click does (confirm
// first, then the API, the app state, a toast and a redraw).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const web = new URL("../../ark_studio/web/js/", import.meta.url);
const STUBS = {
  "../dom.js": `export function h(tag, attrs, ...children) {
    return { tag, attrs: attrs || {}, children: children.flat().filter((c) => c != null && c !== false) };
  }`,
  "../icons.js": "export const icon = (name) => ({ tag: 'icon', attrs: { name }, children: [] });",
  "../i18n.js": "export const t = (key, params) => params ? `${key} ${JSON.stringify(params)}` : key;",
  "../api.js": `export const api = {
    archiveProject: () => { globalThis.__calls.push('archive'); return globalThis.__reply(); },
    unarchiveProject: () => { globalThis.__calls.push('unarchive'); return globalThis.__reply(); },
  };`,
  "../components.js": "export const confirmDialog = async (message, options) => { globalThis.__confirms.push({ message, options }); return globalThis.__confirm; };",
};

const context = vm.createContext({ console, globalThis: null });
context.globalThis = context;
async function load(spec) {
  const source = STUBS[spec] ?? await readFile(new URL(spec.replace(/^\.\.\//, ""), web), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: spec, context });
  await module.link((child) => load(child));
  return module;
}
const root = new vm.SourceTextModule(await readFile(new URL("views/archive-panel.js", web), "utf8"), { identifier: "archive-panel.js", context });
await root.link((spec) => load(spec));
await root.evaluate();
const m = root.namespace;

const state = (extra = {}, project = {}) => ({
  session: { project_permission: "admin" },
  project: { id: "prj_1", name: "Team", ...project },
  projects: [{ id: "prj_1", name: "Team", ...project }, { id: "prj_2", name: "Other" }],
  ...extra,
});

function find(node, pred) {
  if (!node || typeof node !== "object") return null;
  if (pred(node)) return node;
  for (const c of node.children || []) {
    const hit = find(c, pred);
    if (hit) return hit;
  }
  return null;
}
const text = (node) => (typeof node === "string" ? node : (node?.children || []).map(text).join(""));

function setup({ confirm = true, reply = {} } = {}) {
  context.__calls = [];
  context.__confirms = [];
  context.__confirm = confirm;
  context.__reply = typeof reply === "function" ? reply : () => Promise.resolve(reply);
}

test("only project admins of a real project get the panel", () => {
  assert.equal(m.archivePanel({ S: state({ session: { project_permission: "write" } }) }), null);
  assert.equal(m.archivePanel({ S: state({ session: { project_permission: "read" } }) }), null);
  assert.equal(m.archivePanel({ S: state({ session: null }) }), null);
  assert.equal(m.archivePanel({ S: state({}, { id: "ark-demo" }) }), null);
  assert.equal(m.archivePanel({ S: state({}, { demo: true }) }), null);
  assert.equal(m.archivePanel({ S: { session: { project_permission: "admin" }, project: null } }), null);
  const panel = m.archivePanel({ S: state() });
  assert.equal(panel.tag, "section");
  assert.match(panel.attrs.class, /\bpanel\b/);
  assert.match(panel.attrs.class, /\bsettings-panel\b/);
  assert.ok(find(panel, (n) => n.attrs?.class === "panel-head" && find(n, (c) => c.tag === "h3")));
  assert.ok(find(panel, (n) => n.attrs?.class === "settings-lead"));
});

test("the wording follows the state", () => {
  const active = m.archivePanelModel(state());
  assert.equal(active.archived, false);
  assert.equal(active.button, "settings.archive.button");
  assert.equal(active.lead, "settings.archive.lead");
  assert.match(active.confirm, /^settings\.archive\.confirm .*Team/);
  const archived = m.archivePanelModel(state({}, { archived: true }));
  assert.equal(archived.archived, true);
  assert.equal(archived.button, "settings.archive.unarchive");
  assert.equal(archived.lead, "settings.archive.lead_archived");
  assert.match(archived.confirm, /^settings\.archive\.confirm_unarchive /);
  const panel = m.archivePanel({ S: state({}, { archived: true }) });
  assert.ok(find(panel, (n) => /project-archived-pill/.test(n.attrs?.class || "")), "archived badge in the head");
});

test("archive: confirm, call the API, mark the project, toast and redraw", async () => {
  const S = state();
  setup({ reply: { archived: true, sessions_closed: 2, summary: { id: "prj_1", name: "Team", archived: true, archived_by: "owner" } } });
  const toasts = [];
  let redraws = 0, topbars = 0;
  const panel = m.archivePanel({ S, toast: (msg, kind) => toasts.push([msg, kind]), refresh: () => { redraws += 1; }, renderTopbar: () => { topbars += 1; } });
  const button = find(panel, (n) => n.tag === "button");
  assert.match(text(button), /settings\.archive\.button/);
  await button.attrs.onclick();
  assert.deepEqual(context.__calls, ["archive"]);
  assert.equal(context.__confirms.length, 1);
  assert.equal(S.project.archived, true);
  assert.equal(S.projects.find((p) => p.id === "prj_1").archived, true);
  assert.equal(S.projects.find((p) => p.id === "prj_2").archived, undefined);
  assert.equal(toasts.length, 1);
  assert.match(toasts[0][0], /settings\.archive\.done_sessions .*"n":2/);
  assert.equal(toasts[0][1], "ok");
  assert.equal(redraws, 1);
  assert.equal(topbars, 1);
});

test("unarchive clears the marks the summary no longer has", async () => {
  const S = state({}, { archived: true, archived_at: "2026-11-30T00:00:00Z", archived_by: "owner" });
  setup({ reply: { archived: false, summary: { id: "prj_1", name: "Team" } } });
  const toasts = [];
  await find(m.archivePanel({ S, toast: (msg) => toasts.push(msg), refresh: () => {} }), (n) => n.tag === "button").attrs.onclick();
  assert.deepEqual(context.__calls, ["unarchive"]);
  assert.equal("archived" in S.project, false);
  assert.equal("archived_at" in S.project, false);
  assert.equal("archived" in S.projects[0], false);
  assert.match(toasts[0], /settings\.archive\.undone/);
});

test("cancelled confirmation changes nothing; a failed call toasts the error", async () => {
  const S = state();
  setup({ confirm: false });
  let redraws = 0;
  await find(m.archivePanel({ S, toast: () => {}, refresh: () => { redraws += 1; } }), (n) => n.tag === "button").attrs.onclick();
  assert.deepEqual(context.__calls, []);
  assert.equal(redraws, 0);
  assert.equal(S.project.archived, undefined);

  setup({ reply: () => Promise.reject(new Error("This action needs admin access")) });
  const toasts = [];
  const button = find(m.archivePanel({ S, toast: (msg, kind) => toasts.push([msg, kind]), refresh: () => { redraws += 1; } }), (n) => n.tag === "button");
  await button.attrs.onclick();
  assert.deepEqual(toasts, [["This action needs admin access", "err"]]);
  assert.equal(S.project.archived, undefined);
  assert.equal(button.disabled, false);
  assert.equal(redraws, 0);
});
