// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  SETTINGS_SCOPES, SETTINGS_TABS, DEFAULT_SETTINGS_TAB, GRAPH_SECTION, SECTION_PERMISSION, OVERRIDE_GROUPS,
  SIMPLE_SETTINGS_TAB_IDS, SIMPLE_HIDDEN_SECTION_IDS, isTabVisibleInMode, isSectionVisibleInMode,
  resolveSettingsTab, settingsTabScope, settingsTarget, normalizeSettingsScope, sectionScope, settingsLink,
  visibleScopes, sectionPermission, visibleSections, tabSections, tabHasViews, sectionView, defaultView,
  overriddenGroups, searchTerms, matchesSearch,
} from "../../ark_studio/web/js/settings-tabs.js";

const ids = (scope) => SETTINGS_TABS.filter((tab) => tab.scope === scope).map((tab) => tab.id);
const allSections = () => SETTINGS_TABS.flatMap((tab) => [...tab.sections, ...(tab.mine || [])]);

// N-0004: four scopes (Personal, Project, Admin, This device), Common above
// them and About below.
test("settings are grouped into four scopes", () => {
  assert.deepEqual(SETTINGS_SCOPES, ["personal", "project", "admin", "device"]);
  assert.deepEqual(ids("home"), ["common"]);
  assert.deepEqual(ids("personal"), ["profile", "personalAgents", "display", "graphs", "notifications", "input", "projects", "tokens", "mobile", "plugins"]);
  assert.deepEqual(ids("project"), ["projectInfo", "lines", "schedules", "budgets", "webhooks", "sharing", "agents", "data", "trash", "members", "resources"]);
  assert.deepEqual(ids("admin"), ["admin", "storage", "health", "providers", "gpu", "remoteAccess"]);
  assert.deepEqual(ids("device"), ["app", "browser"]);
  assert.deepEqual(ids("about"), ["about"]);
  assert.equal(DEFAULT_SETTINGS_TAB, "common");
  for (const tab of SETTINGS_TABS) {
    assert.ok([...SETTINGS_SCOPES, "home", "about"].includes(tab.scope), tab.id);
  }
  const sections = allSections();
  assert.equal(new Set(sections).size, sections.length, "each setting is defined in exactly one place");
  assert.equal(SETTINGS_TABS.find((tab) => tab.sections.includes(GRAPH_SECTION)).id, "graphs");
  assert.equal(SETTINGS_TABS.find((tab) => tab.id === "projectInfo").sections.at(-1), "deleteProject");
  assert.deepEqual(SETTINGS_TABS.find((tab) => tab.id === "projectInfo").sections, ["projectInfo", "archiveProject", "deleteProject"]);
});

test("each setting sits in the scope it applies to", () => {
  const where = {
    common: "home", about: "about",
    // Personal: the account on this server.
    profile: "personal", account: "personal", environment: "personal",
    personalAgents: "personal", sessionDefaults: "personal", assistant: "personal", assistantTaskBudget: "personal", autoApproval: "personal", personalAgentRules: "personal",
    display: "personal", homeLayout: "personal", homeFilter: "personal",
    uiTheme: "personal", graph: "personal", notifications: "personal", othersReviews: "personal", agentAccess: "personal",
    mobile: "personal", myProjects: "personal", shortcuts: "personal", guidance: "personal", experimental: "personal", plugins: "personal",
    // Project, including the "Just me" view of shared settings.
    markers: "project", lines: "project", schedules: "project", budgets: "project", webhooks: "project", publicShares: "project", templates: "project", projectAgents: "project", projectModelAccounts: "project",
    agentRules: "project", projectAssistant: "project", projectAutoApprovalPolicy: "project", skills: "project", worktrees: "project",
    projectInfo: "project", data: "project", sessionUploads: "project", blackbox: "project", archiveProject: "project", deleteProject: "project",
    trash: "project", members: "project", setupResources: "project", personalResources: "project",
    // Admin: organization and server.
    admin: "admin", inviteSignup: "admin", projectStorage: "admin", allProjects: "admin", health: "admin", serverEnv: "admin",
    serverTerminal: "admin", globalAssistant: "admin", providers: "admin", gpu: "admin", remoteAccess: "admin", tunnel: "admin",
    // This device.
    app: "device", notifyPermission: "device", cache: "device", localWorker: "device", remote: "device",
  };
  for (const [section, scope] of Object.entries(where)) assert.equal(sectionScope(section), scope, section);
  assert.deepEqual(Object.keys(where).sort(), allSections().sort());
});

test("Resources has a Just me view on its project page; Agents & AI no longer overlaps with Personal", () => {
  assert.deepEqual(SETTINGS_TABS.filter((tab) => tab.mine).map((tab) => tab.id), ["resources"]);
  assert.ok(!tabHasViews("agents"));
  assert.ok(tabHasViews("resources"));
  assert.ok(!tabHasViews("graphs"));
  assert.ok(!tabHasViews("display"));
  assert.ok(!tabHasViews("nope"));
  assert.deepEqual(tabSections("agents"),
    ["projectAgents", "projectModelAccounts", "projectAssistant", "projectAutoApprovalPolicy", "agentRules", "skills", "worktrees"]);
  assert.deepEqual(tabSections("personalAgents"),
    ["personalAgents", "sessionDefaults", "assistant", "assistantTaskBudget", "autoApproval", "personalAgentRules"]);
  assert.deepEqual(tabSections("resources"), ["setupResources", "personalResources"]);
  assert.deepEqual(tabSections("nope"), []);
  assert.equal(sectionView("personalResources"), "mine");
  for (const id of ["uiTheme", "graph", "projectAgents", "personalAgents", "sessionDefaults", "localWorker", "assistant", "personalAgentRules", "setupResources", "display", "appearanceOverride", "nope", ""]) {
    assert.equal(sectionView(id), "project", id);
  }
  // Personal coding agents live once under Personal; no personal page repeats project settings.
  const personal = SETTINGS_TABS.filter((tab) => tab.scope === "personal").flatMap((tab) => tab.sections);
  for (const id of ["appearanceOverride", "graphOverride", "projectAgents", "projectModelAccounts", "projectAssistant", "agentRules", "localWorker"]) {
    assert.ok(!personal.includes(id), id);
  }
  for (const id of ["personalAgents", "sessionDefaults", "assistant", "autoApproval", "personalAgentRules", "plugins"]) {
    assert.ok(personal.includes(id), id);
  }
  assert.deepEqual(OVERRIDE_GROUPS, ["palette", "graph", "arrows", "graph_display"]);
});

test("people who cannot change the project start on their own values", () => {
  assert.equal(defaultView({ project_permission: "admin" }), "project");
  assert.equal(defaultView({ project_permission: "write" }), "mine");
  assert.equal(defaultView({ project_permission: "read" }), "mine");
  assert.equal(defaultView({}), "mine");
  assert.equal(defaultView({ local: true }), "project");
  assert.equal(defaultView(null), "project");
});

test("which appearance groups a person set for themselves", () => {
  assert.deepEqual(overriddenGroups(null), []);
  assert.deepEqual(overriddenGroups({}), []);
  assert.deepEqual(overriddenGroups({ palette: { enabled: true }, graph: null, graph_display: {} }), ["palette"]);
  assert.deepEqual(overriddenGroups({ graph_display: { mind: { x: 1 } }, arrows: { head: "open" }, graph: { gravity: 1 } }),
    ["graph", "arrows", "graph_display"]);
  assert.deepEqual(overriddenGroups({ palette: "x", other: { a: 1 } }), []);
});

test("old settings links and remembered tabs open the new places", () => {
  // Ids from T-0185 and before -> [tab, section, view, scope].
  const old = {
    overview: ["common", "", "", "home"], about: ["about", "", "", "about"], app: ["app", "", "", "device"],
    // Project › Appearance is gone: the palette is the interface theme and
    // graphs are personal; node markers sit with lines of work.
    appearance: ["display", "uiTheme", "", "personal"], graph: ["graphs", "", "", "personal"],
    markers: ["lines", "markers", "", "project"], lines: ["lines", "", "", "project"],
    schedules: ["schedules", "", "", "project"], agents: ["agents", "", "", "project"],
    projectAgents: ["agents", "", "", "project"], agentRules: ["agents", "agentRules", "", "project"],
    projectAssistant: ["agents", "projectAssistant", "", "project"], skills: ["agents", "skills", "", "project"],
    data: ["data", "", "", "project"], blackbox: ["data", "blackbox", "", "project"],
    deleteProject: ["projectInfo", "deleteProject", "", "project"], archiveProject: ["projectInfo", "archiveProject", "", "project"], trash: ["trash", "", "", "project"],
    members: ["members", "", "", "project"], resources: ["resources", "", "", "project"],
    setupResources: ["resources", "", "", "project"], personalResources: ["resources", "", "mine", "project"],
    sessionUploads: ["data", "sessionUploads", "", "project"],
    appearanceOverride: ["display", "uiTheme", "", "personal"],
    graphOverride: ["graphs", "", "", "personal"], myOverrides: ["display", "", "", "personal"],
    personalAI: ["personalAgents", "assistant", "", "personal"], assistant: ["personalAgents", "assistant", "", "personal"],
    personalAgents: ["personalAgents", "", "", "personal"],
    sessionDefaults: ["personalAgents", "sessionDefaults", "", "personal"],
    localWorker: ["browser", "localWorker", "", "device"],
    personalAgentRules: ["personalAgents", "personalAgentRules", "", "personal"],
    // Personal.
    access: ["mobile", "", "", "personal"], mobile: ["mobile", "", "", "personal"],
    profile: ["profile", "", "", "personal"], account: ["profile", "account", "", "personal"],
    environment: ["profile", "environment", "", "personal"],
    notifications: ["notifications", "", "", "personal"], display: ["display", "", "", "personal"],
    agentAccess: ["tokens", "", "", "personal"], browserTheme: ["display", "", "", "personal"],
    // Admin (Organization and Server before).
    admin: ["admin", "", "", "admin"], storage: ["storage", "", "", "admin"],
    projectStorage: ["storage", "", "", "admin"], health: ["health", "", "", "admin"],
    serverEnv: ["health", "serverEnv", "", "admin"], serverTerminal: ["health", "serverTerminal", "", "admin"],
    providers: ["providers", "", "", "admin"],
    gpu: ["gpu", "", "", "admin"], tunnel: ["remoteAccess", "tunnel", "", "admin"],
    serverAssistant: ["health", "globalAssistant", "", "admin"], globalAssistant: ["health", "globalAssistant", "", "admin"],
    // This device.
    shortcuts: ["input", "", "", "personal"], guidance: ["input", "guidance", "", "personal"],
    advanced: ["input", "experimental", "", "personal"], experimental: ["input", "experimental", "", "personal"],
    plugins: ["plugins", "", "", "personal"],
    browser: ["browser", "", "", "device"],
    remote: ["browser", "remote", "", "device"],
  };
  for (const [id, [tab, section, view, scope]] of Object.entries(old)) {
    assert.deepEqual(settingsTarget(id), { tab, section, view, scope }, id);
  }
  for (const id of ["", null, undefined, "nope", "constructor", "__proto__", "hasOwnProperty"]) {
    assert.equal(resolveSettingsTab(id), null, String(id));
  }
  for (const tab of SETTINGS_TABS) assert.equal(resolveSettingsTab(tab.id).tab, tab.id);
  assert.equal(settingsTabScope("nope"), "");
});

test("remembered and linked scopes: Organization and Server are now Admin", () => {
  for (const scope of SETTINGS_SCOPES) assert.equal(normalizeSettingsScope(scope), scope);
  assert.equal(normalizeSettingsScope("org"), "admin");
  assert.equal(normalizeSettingsScope("server"), "admin");
  assert.equal(normalizeSettingsScope("admin"), "admin");
  assert.equal(normalizeSettingsScope("overview"), "personal");
  for (const bad of ["", null, "nope", "__proto__", "constructor", "home", "about"]) {
    assert.equal(normalizeSettingsScope(bad), "", String(bad));
  }
});

test("settings links: ?settings=, ?scope= and #/settings/<id>", () => {
  assert.deepEqual(settingsLink("", "#/settings/gpu"), { id: "gpu", scope: "" });
  assert.deepEqual(settingsLink("", "#/settings/mobile?x=1"), { id: "mobile", scope: "" });
  assert.deepEqual(settingsLink("", "#/settings?settings=access&scope=org"), { id: "access", scope: "admin" });
  assert.deepEqual(settingsLink("?settings=remote", "#/settings"), { id: "remote", scope: "" });
  assert.deepEqual(settingsLink("?scope=server", "#/settings"), { id: "", scope: "admin" });
  assert.deepEqual(settingsLink("", "#/settings/%E0%A4%A"), { id: "", scope: "" });
  assert.deepEqual(settingsLink("", "#/home"), { id: "", scope: "" });
  assert.deepEqual(settingsLink(undefined, undefined), { id: "", scope: "" });
  assert.deepEqual(settingsTarget(settingsLink("", "#/settings/personalAgents").id),
    { tab: "personalAgents", section: "", view: "", scope: "personal" });
});

test("which scopes a session sees", () => {
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: false }), ["personal", "project", "device"]);
  assert.deepEqual(visibleScopes({ hasProject: false, orgAdmin: false }), ["personal", "device"]);
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true }), SETTINGS_SCOPES);
  assert.deepEqual(visibleScopes({ hasProject: false, orgAdmin: true }), ["personal", "admin", "device"]);
  // Simple Mode hides Admin (including local mode) because no admin tabs exist
  // in SIMPLE_SETTINGS_TAB_IDS (tunnel is managed inline in Personal › Mobile).
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true }), ["personal", "project", "device"]);
  assert.deepEqual(visibleScopes({ hasProject: true, orgAdmin: true, simpleMode: true, local: true }), ["personal", "project", "device"]);
  assert.equal(SIMPLE_SETTINGS_TAB_IDS.has("tunnel"), false);
  assert.equal(SIMPLE_SETTINGS_TAB_IDS.has("mobile"), true);
  assert.equal(SIMPLE_SETTINGS_TAB_IDS.has("projectInfo"), true);
  assert.equal(isTabVisibleInMode("tunnel", true), false);
  assert.equal(isTabVisibleInMode("tunnel", false), true);
  assert.equal(isTabVisibleInMode("mobile", true), true);
  assert.equal(isTabVisibleInMode("projectInfo", true), true);
  assert.equal(isTabVisibleInMode("projectInfo", false), true);
  for (const hiddenId of ["assistantTaskBudget", "autoApproval", "projectAutoApprovalPolicy", "agentRules", "personalAgentRules", "skills", "worktrees", "homeFilter"]) {
    assert.ok(SIMPLE_HIDDEN_SECTION_IDS.has(hiddenId), hiddenId);
    assert.equal(isSectionVisibleInMode(hiddenId, true), false, hiddenId);
    assert.equal(isSectionVisibleInMode(hiddenId, false), true, hiddenId);
  }
  const agentsTab = SETTINGS_TABS.find((t) => t.id === "agents");
  assert.deepEqual(
    visibleSections(agentsTab.sections, { local: true }, { simpleMode: true }),
    ["projectAgents", "projectModelAccounts", "projectAssistant"],
  );
  assert.ok(
    visibleSections(agentsTab.sections, { local: true }, { simpleMode: false }).includes("projectAutoApprovalPolicy"),
    "projectAutoApprovalPolicy must be visible in Full Mode",
  );
  assert.equal(agentsTab.mine, undefined);
  const personalAgentsTab = SETTINGS_TABS.find((t) => t.id === "personalAgents");
  assert.deepEqual(
    visibleSections(personalAgentsTab.sections, { local: true }, { simpleMode: true }),
    ["personalAgents", "sessionDefaults", "assistant"],
  );
  assert.ok(
    visibleSections(personalAgentsTab.sections, { local: true }, { simpleMode: false }).includes("assistantTaskBudget"),
    "assistantTaskBudget must be visible in Full Mode under personalAgents",
  );
  assert.ok(
    visibleSections(personalAgentsTab.sections, { local: true }, { simpleMode: false }).includes("autoApproval"),
    "autoApproval must be visible in Full Mode under personalAgents",
  );
  const displayTab = SETTINGS_TABS.find((t) => t.id === "display");
  assert.deepEqual(
    visibleSections(displayTab.sections, { local: true }, { simpleMode: true }),
    ["display", "homeLayout", "uiTheme"],
  );
  assert.ok(!SIMPLE_HIDDEN_SECTION_IDS.has("homeLayout"), "Home layout is visible in Simple Mode");
  assert.equal(isSectionVisibleInMode("homeLayout", true), true);
  assert.equal(resolveSettingsTab("homeLayout").tab, "display");
});

test("project settings a person cannot change are hidden", () => {
  assert.equal(SECTION_PERMISSION.lines, "write");
  assert.equal(SECTION_PERMISSION.trash, "write");
  for (const id of ["markers", "schedules", "projectAgents", "agentRules",
    "projectAssistant", "sessionUploads", "blackbox", "deleteProject", "members"]) {
    assert.equal(SECTION_PERMISSION[id], "admin", id);
  }
  for (const id of ["setupResources", "data", "skills", "assistant", "personalAgents", "appearanceOverride"]) {
    assert.equal(SECTION_PERMISSION[id], undefined, id);
  }
  for (const id of Object.keys(SECTION_PERMISSION)) assert.equal(sectionScope(id), "project", id);
  const writer = { project_permission: "write" };
  assert.deepEqual(sectionPermission("lines", writer), { need: "write", ok: true });
  assert.deepEqual(sectionPermission("markers", writer), { need: "admin", ok: false });
  assert.deepEqual(sectionPermission("trash", { project_permission: "read" }), { need: "write", ok: false });
  assert.equal(sectionPermission("data", writer), null);
  assert.equal(sectionPermission("markers", { local: true }), null);
  assert.equal(sectionPermission("markers", null), null);
  // Settings a person cannot change are not shown at all.
  const all = ["lines", "markers", "trash", "schedules", "projectAgents", "skills", "data", "members"];
  assert.deepEqual(visibleSections(all, { project_permission: "read" }), ["skills", "data"]);
  assert.deepEqual(visibleSections(all, writer), ["lines", "trash", "skills", "data"]);
  assert.deepEqual(visibleSections(all, { project_permission: "admin" }), all);
  assert.deepEqual(visibleSections(all, { local: true }), all);
  assert.deepEqual(visibleSections(["assistant", "personalAgents", "display"], { project_permission: "read" }),
    ["assistant", "personalAgents", "display"]);
  assert.deepEqual(visibleSections(null, writer), []);
});

test("search matches every term, case-insensitive", () => {
  assert.deepEqual(searchTerms("  GPU  server "), ["gpu", "server"]);
  assert.deepEqual(searchTerms(""), []);
  assert.deepEqual(searchTerms(null), []);
  assert.ok(matchesSearch("GPU servers this server can use", searchTerms("gpu SERVER")));
  assert.ok(!matchesSearch("GPU servers", searchTerms("gpu tunnel")));
  assert.ok(matchesSearch("项目 外观 配色方案", searchTerms("配色")));
  assert.ok(matchesSearch("anything", []));
  assert.ok(!matchesSearch(null, ["x"]));
});
