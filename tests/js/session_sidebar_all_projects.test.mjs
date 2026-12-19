// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/session_sidebar_all_projects.test.mjs
// T-0341: MyBoard sessions sidebar trigger, immersiveBypass handling,
// all-projects vs current-project sidebar scope, and cross-project routing.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadBare(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const mod = new vm.SourceTextModule(source, { identifier: name });
  await mod.link(() => { throw new Error(`${name} must stay dependency-free`); });
  await mod.evaluate();
  return mod.namespace;
}

const model = await loadBare("session-sidebar-model.js");
const streamModel = await loadBare("session-stream-model.js");

function memoryStore() {
  const data = new Map();
  return {
    getItem: (key) => data.get(key) ?? null,
    setItem: (key, value) => data.set(key, String(value)),
    data,
  };
}

test("sidebar scope defaults to all on myboard and project on project routes, with independent toggles", () => {
  const store = memoryStore();
  assert.equal(model.resolveSidebarScope({ tab: "myboard", store }), "all");
  assert.equal(model.resolveSidebarScope({ tab: "home", store }), "project");
  assert.equal(model.resolveSidebarScope({ tab: "map", store }), "project");
  assert.equal(model.resolveSidebarScope({ tab: "editor", store }), "project");

  // Explicit toggle on project route sticks for project routes without breaking myboard default.
  assert.equal(model.saveSidebarScope("all", { tab: "home", store }), "all");
  assert.equal(model.resolveSidebarScope({ tab: "map", store }), "all");
  assert.equal(model.resolveSidebarScope({ tab: "myboard", store }), "all");

  // Switching project route back to project keeps myboard on all.
  assert.equal(model.saveSidebarScope("project", { tab: "home", store }), "project");
  assert.equal(model.resolveSidebarScope({ tab: "editor", store }), "project");
  assert.equal(model.resolveSidebarScope({ tab: "myboard", store }), "all");

  // Explicit toggle on myboard to project persists for myboard.
  assert.equal(model.saveSidebarScope("project", { tab: "myboard", store }), "project");
  assert.equal(model.resolveSidebarScope({ tab: "myboard", store }), "project");

  // Legacy plain-string value in SESSION_SIDEBAR_SCOPE_KEY is also accepted.
  store.setItem(model.SESSION_SIDEBAR_SCOPE_KEY, "all");
  assert.equal(model.resolveSidebarScope({ tab: "home", store }), "all");
  assert.equal(model.resolveSidebarScope({ tab: "myboard", store }), "all");
});

test("cross-project session helpers resolve project_id, project_name, filtering, and labels", () => {
  const s1 = { id: "s1", title: "Alpha run", status: "running", project_id: "pA", project_name: "Alpha" };
  const s2 = { id: "s2", title: "Beta run", status: "stopped", project: { id: "pB", name: "Beta" } };
  const s3 = { id: "s3", title: "Gamma run", status: "idle", project: { id: "pC" } };
  const pMap = new Map([["pC", { id: "pC", name: "Gamma Lab" }]]);

  assert.equal(model.sessionProjectId(s1), "pA");
  assert.equal(model.sessionProjectId(s2), "pB");
  assert.equal(model.sessionProjectId(s3), "pC");

  assert.equal(model.sessionProjectName(s1, pMap), "Alpha");
  assert.equal(model.sessionProjectName(s2, pMap), "Beta");
  assert.equal(model.sessionProjectName(s3, pMap), "Gamma Lab");

  assert.equal(model.isCrossProjectSession(s1, "pA"), false);
  assert.equal(model.isCrossProjectSession(s2, "pA"), true);
  assert.equal(model.isCrossProjectSession(s2, ""), false);

  assert.deepEqual(model.filterSessionsByProject([s1, s2, s3], "").map((s) => s.id), ["s1", "s2", "s3"]);
  assert.deepEqual(model.filterSessionsByProject([s1, s2, s3], "pB").map((s) => s.id), ["s2"]);

  const opts = model.sessionProjectOptions([s1, s2, s3, { id: "s4", status: "archived", project_id: "pArch" }], [
    { id: "pC", name: "Gamma Lab" },
  ]);
  assert.equal(opts.length, 3);
  assert.equal(opts.some((o) => o.id === "pArch"), false);
  assert.equal(opts.find((o) => o.id === "pC").name, "Gamma Lab");

  assert.equal(model.formatSessionOptionLabel(s2, "Beta run", { scope: "all", activeMark: "● " }), "● [Beta] Beta run");
  assert.equal(model.formatSessionOptionLabel(s2, "Beta run", { scope: "project", activeMark: "● " }), "● Beta run");
});

test("resolveTargetProjectId chooses valid non-archived writable target project in all scope", () => {
  const projects = [
    { id: "demo", name: "Demo", demo: true, permission: "write" },
    { id: "pArch", name: "Old", archived: true, permission: "admin" },
    { id: "pRO", name: "ReadOnly", permission: "read" },
    { id: "pA", name: "Alpha", permission: "admin" },
    { id: "pB", name: "Beta", permission: "write" },
  ];
  assert.deepEqual(model.launchableProjects(projects).map((p) => p.id), ["pA", "pB"]);
  assert.equal(model.resolveTargetProjectId({ scope: "all", selectedProjectId: "pB", tabProjectId: "pA", projects }), "pB");
  assert.equal(model.resolveTargetProjectId({ scope: "all", selectedProjectId: "pArch", currentSession: { project_id: "pB" }, tabProjectId: "pA", projects }), "pB");
  assert.equal(model.resolveTargetProjectId({ scope: "all", selectedProjectId: "pRO", tabProjectId: "pA", projects }), "pA");
  assert.equal(model.resolveTargetProjectId({ scope: "project", selectedProjectId: "pB", tabProjectId: "pA", projects }), "pA");
});

test("sessionForList with scope=all keeps cross-project selection in __all__ bucket", () => {
  const store = memoryStore();
  let prefs = model.loadSidebarPrefs(store);
  prefs = model.saveSidebarPrefs(model.withProjectSession(prefs, model.ALL_PROJECTS_BUCKET, "sB"), store);
  const allList = [
    { id: "sA", project_id: "pA" },
    { id: "sB", project_id: "pB" },
  ];
  assert.equal(model.sessionForList(allList, { selected: "sB", prefs, project: "pA", switched: false, scope: "all" }), "sB");
  assert.equal(model.sessionForList(allList, { selected: "sOther", prefs, project: "pA", switched: true, scope: "all" }), "sB");
});

test("session-stream-model preserves scope=all on latest payload", async () => {
  const received = [];
  const stream = streamModel.createSessionStream({
    listSessions: async () => ({ scope: "all", sessions: [{ id: "s1", project_id: "pB" }] }),
    fetchTranscript: async () => ({ items: [] }),
    setTimer: () => 1,
    clearTimer: () => {},
  });
  const off = stream.subscribeSessions((data) => received.push(data));
  await new Promise((r) => setImmediate(r));
  off();
  assert.equal(stream.latestSessions().scope, "all");
  assert.equal(received.at(-1).scope, "all");
  assert.equal(received.at(-1).sessions[0].project_id, "pB");
});

test("workbench.js immersiveBypass opens/closes sessions without mutating persisted visibility", async () => {
  const src = await readFile(new URL("../../ark_studio/web/js/workbench.js", import.meta.url), "utf8");
  assert.match(src, /export function viewContainerVisible\(id\)\s*\{\s*const name = layout && containerOf\(layout, id\);\s*return Boolean\(name && effectiveVisible\(name\)\);/);
  assert.match(src, /if \(immersiveMode\)\s*\{\s*if \(visible\)\s*\{\s*immersiveBypass\.add\(name\);\s*const prevVisible = Boolean\(layout\.containers\[name\]\.visible\);\s*const activated = activateView\(layout, id\);\s*const next = setContainerVisible\(activated, name, prevVisible\);/);
  assert.match(src, /window\.dispatchEvent\(new CustomEvent\(WORKBENCH_CHANGED, \{ detail: \{ reason: `view:\$\{id\}` \} \}\)\);/);
  assert.match(src, /window\.dispatchEvent\(new CustomEvent\(WORKBENCH_CHANGED, \{ detail: \{ reason: `container:\$\{name\}` \} \}\)\);/);
  assert.match(src, /if \(active && effectiveVisible\("left"\)\) toggleWorkbenchContainer\("left", false\);\s*else showView\(id, true\);/);
});

test("MyBoard, app.js, session-stream.js, and session-sidebar.js wire T-0341 cleanly", async () => {
  const [boardSrc, appSrc, streamSrc, sidebarSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/board-ui.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-stream.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-sidebar.js", import.meta.url), "utf8"),
  ]);
  // MyBoard header button in both unified and non-unified modes
  assert.match(boardSrc, /"data-mb-sessions-toggle": ""/);
  assert.match(boardSrc, /buildSessionsBtn\(aggPulse\?\.agents\?\.running \|\| 0\)/);
  assert.match(boardSrc, /buildSessionsBtn\(allEntries\.reduce/);
  assert.match(boardSrc, /ctx\.openSessionInSidebar\?\.\(sid, \{ projectId: pid \}\)/);
  // app.js hooks
  assert.match(appSrc, /toggleSessionSidebar:\s*\(\) => toggleSessionSidebar\(\)/);
  assert.match(appSrc, /sessionSidebar\?\.syncRouteScope\?\.\(\)/);
  // session-stream.js dual streams (single-project untouched + allSessionStream)
  assert.match(streamSrc, /export const allSessionStream = createSessionStream/);
  assert.match(streamSrc, /api\.agentSessions\(\{ fresh: true, query: \{ scope: "all" \} \}\)/);
  assert.match(streamSrc, /projectApi\(pid\)/);
  // session-sidebar.js scope toggle + never discard scope=all + cross-project routing
  assert.match(sidebarSrc, /dataset: \{ ssbScope: SCOPE_ALL \}/);
  assert.match(sidebarSrc, /dataset: \{ ssbScope: SCOPE_PROJECT \}/);
  assert.match(sidebarSrc, /if \(fromScope === SCOPE_PROJECT && data\.project && data\.project !== project\) return;/);
  assert.match(sidebarSrc, /startAgentSession\([\s\S]*?\{ project: targetPid \}\)/);
});

test("review regressions: switchProject helper, cross-project context guard, stale-cache reset, mobile CSS, projectFilter sync, polish", async () => {
  const [sidebarSrc, handoffSrc, cssSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/session-sidebar.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/session-handoff.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8"),
  ]);

  // P0: Zero calls to non-existent ctx.openProject(pid, ...); uses switchToProject -> ctx.switchProject(...)
  assert.doesNotMatch(sidebarSrc, /ctx\.openProject\b/);
  assert.match(sidebarSrc, /function switchToProject\(pid, \{ targetHash = "", afterOpen = null \} = \{\}\)/);
  assert.match(sidebarSrc, /ctx\.switchProject\(\{ id: clean, name \}, \{ targetHash, afterOpen \}\)/);
  assert.match(sidebarSrc, /if \(switchToProject\(pid, \{\s*targetHash: "#\/execute\/sessions"/);
  assert.match(sidebarSrc, /if \(switchToProject\(sessPid, \{ targetHash: "#\/home" \}\)\) return;/);
  assert.match(sidebarSrc, /if \(ctx\.S\.tab === "myboard"\) \{[\s\S]*?ctx\.navigateWorkspace\("home"\)/);
  assert.match(sidebarSrc, /if \(switchToProject\(pid, \{ targetHash: `#\/editor\/\$\{encodeURIComponent\(`unit:\$\{session\.task_ref\}`\)\}` \}\)\) return;/);

  // P1: Cross-project unit context guard in paintPicker and paintChips
  assert.match(sidebarSrc, /const isCrossProjectTarget = \(session = current\(\)\) =>/);
  assert.match(sidebarSrc, /function paintPicker\(\) \{\s*clear\(picker\);\s*const cross = isCrossProjectTarget\(\);/);
  assert.match(sidebarSrc, /if \(!isCrossProjectTarget\(\)\) \{\s*options\.appendChild\(h\("button", \{[\s\S]*?"data-ssb-add-context": ""/);

  // P1: Stale-cache reset when switching scope to "project" with mismatched cached project + visible() guard
  assert.match(sidebarSrc, /const usableCache = cached && \(scope === SCOPE_ALL \|\| !cached\.project \|\| cached\.project === curPid\);/);
  assert.match(sidebarSrc, /if \(usableCache\) \{\s*handleSessions\(cached, scope\);\s*\} else \{\s*sessions = \[\];/);
  assert.match(sidebarSrc, /if \(visible\(\)\) followStream\.refreshSessions\(\)\.catch\(\(\) => \{\}\);/);

  // P1: Hide .mb-sessions-btn on narrow mobile where workbench shell is inactive
  assert.match(cssSrc, /body:not\(\.wb-on\)\s+\.mb-sessions-btn\s*\{\s*display:\s*none\s*\}/);

  // P2: projectFilter synced on openSession & startAgentSession, and paintHead keeps selectedId selectable
  assert.match(sidebarSrc, /if \(selectedId && !list\.some\(\(session\) => session\.id === selectedId\)\) \{\s*const cur = current\(\);\s*if \(cur\) list\.push\(cur\);\s*\}/);
  assert.match(sidebarSrc, /if \(projectFilter && createdPid && createdPid !== projectFilter\) projectFilter = "";/);
  assert.match(sidebarSrc, /if \(projectFilter && resolvedPid && resolvedPid !== projectFilter\) projectFilter = "";/);

  // P2: Do not cache failed loadPresets in projectPresetsCache; pass targetPid to openSessionLaunch; clean unused import
  assert.doesNotMatch(sidebarSrc, /catch\s*\{\s*projectPresetsCache\.set\(/);
  const launchCalls = sidebarSrc.match(/ctx\.openSessionLaunch\?\.\(\{\s*\.\.\.\(targetPid \? \{ project: targetPid \} : \{\}\),/g) || [];
  assert.ok(launchCalls.length >= 2, `expected both no-provider and launcher openSessionLaunch calls to forward targetPid, got ${launchCalls.length}`);
  assert.doesNotMatch(handoffSrc, /import\s*\{\s*api\s*\}\s*from\s*"\.\/api\.js";/);

  // T-0348: Scope switch and session switcher live in a single aligned row (.ssb-scope-bar)
  assert.match(sidebarSrc, /const scopeBar = h\("div", \{ class: "ssb-scope-bar" \}, scopeSwitch, projFilterSelect, switcher\);/);
  assert.match(sidebarSrc, /const head = h\("div", \{ class: "ssb-head" \}, scopeBar, statusLine, tabRow\);/);
  assert.match(sidebarSrc, /scopeBar\.classList\.toggle\("has-proj-filter", !projFilterSelect\.hidden\);/);
  assert.match(cssSrc, /\.ssb-scope-bar\{display:flex;align-items:center;gap:6px;min-width:0;flex-wrap:nowrap\}/);
  assert.match(cssSrc, /\.ssb-switch\{flex:1 1 110px;min-width:0;width:auto\}/);
});
