// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/device_link_drawer.test.mjs
// Regression tests for T-1147 (D-0979): unify device link drawers around
// hot-updated preferred device chips + compact local device checkbox, keeping
// legacy directory mirror mount collapsed under <details> while surfacing
// status/sync/unmount controls for already-mounted legacy sessions.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const webUrl = new URL("../../ark_studio/web/js/", import.meta.url);

function createFakeDom() {
  class FakeNode {
    constructor(tag) {
      this.nodeType = tag === "#text" ? 3 : 1;
      this.tagName = String(tag || "").toUpperCase();
      this.attrs = {};
      this.children = [];
      this.style = {};
      this.className = "";
      this.textContent = "";
      this.dataset = {};
      this.listeners = {};
      this.disabled = false;
      this.selected = false;
      this.checked = false;
      this.value = "";
      this.classList = {
        toggle() {},
        add() {},
        remove() {},
      };
    }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null; }
    appendChild(c) { this.children.push(c); return c; }
    append(...cs) { this.children.push(...cs); }
    addEventListener(type, fn) { (this.listeners[type] ??= []).push(fn); }
    click() { for (const fn of this.listeners.click || []) fn({ target: this }); }
  }

  function append(el, children) {
    for (const child of children.flat(Infinity)) {
      if (child === null || child === undefined || child === false) continue;
      if (Array.isArray(child)) append(el, child);
      else if (child instanceof FakeNode) el.appendChild(child);
      else {
        const txt = new FakeNode("#text");
        txt.textContent = String(child);
        el.appendChild(txt);
      }
    }
  }

  function h(tag, props, ...children) {
    const el = new FakeNode(tag);
    if (props && typeof props === "object" && !(props instanceof FakeNode) && !Array.isArray(props)) {
      for (const [key, value] of Object.entries(props)) {
        if (value === undefined || value === null || value === false) continue;
        if (key === "class" || key === "className") el.className = value;
        else if (key === "text") el.textContent = value;
        else if (key === "style" && value && typeof value === "object") Object.assign(el.style, value);
        else if (key === "dataset") Object.assign(el.dataset, value);
        else if (key.startsWith("on") && typeof value === "function") {
          el.addEventListener(key.slice(2).toLowerCase(), value);
        } else if (key === "value") el.value = value;
        else if (key === "checked" || key === "disabled" || key === "selected") el[key] = Boolean(value);
        else if (value === true) el.setAttribute(key, "");
        else el.setAttribute(key, value);
      }
    } else if (props !== undefined) {
      children.unshift(props);
    }
    append(el, children);
    return el;
  }

  const findAll = (root, pred, out = []) => {
    if (!root || typeof root !== "object") return out;
    if (pred(root)) out.push(root);
    for (const c of root.children || []) findAll(c, pred, out);
    return out;
  };
  const findOne = (root, pred) => findAll(root, pred)[0] || null;
  const textOf = (node) => {
    if (!node) return "";
    if (node.nodeType === 3) return node.textContent || "";
    return (node.children || []).map(textOf).join("");
  };
  const hasDescendant = (root, target) => findAll(root, (n) => n === target).length > 0;
  return { FakeNode, h, findAll, findOne, textOf, hasDescendant };
}

function makeT(dict) {
  return (key, vars = {}) => String(dict[key] ?? key).replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? `{${k}}`));
}

async function loadTunnelPanel(h, t) {
  const source = await readFile(new URL("./tunnel-devices-panel.js", webUrl), "utf8");
  const deploySource = await readFile(new URL("./deploy-command-model.js", webUrl), "utf8");
  const cache = new Map();
  const makeSynthetic = async (name, exportsObj) => {
    if (cache.has(name)) return cache.get(name);
    const mod = new vm.SyntheticModule(Object.keys(exportsObj), function init() {
      for (const [k, v] of Object.entries(exportsObj)) this.setExport(k, v);
    }, { identifier: name });
    cache.set(name, mod);
    return mod;
  };
  const deployMod = new vm.SourceTextModule(deploySource, { identifier: "deploy-command-model.js" });
  const mod = new vm.SourceTextModule(source, { identifier: "tunnel-devices-panel.js" });
  await mod.link(async (spec) => {
    if (spec === "./deploy-command-model.js") return deployMod;
    if (spec === "./dom.js") return makeSynthetic(spec, { h, clear() {}, copyText: async () => true, relativeTime: () => "" });
    if (spec === "./i18n.js") return makeSynthetic(spec, { t });
    if (spec === "./icons.js") return makeSynthetic(spec, { icon: (name) => h("i", { "data-icon": name }) });
    if (spec === "./api.js") return makeSynthetic(spec, { api: {} });
    if (spec === "./components.js") return makeSynthetic(spec, { toast() {} });
    if (spec === "./remote-worker-card.js") return makeSynthetic(spec, {
      hasUnrestrictedFS: () => false,
      renderLocalWorkerCard: (opts) => h("label", { class: "ssb-worker-toggle" },
        h("input", { type: "checkbox", onchange: () => opts.onToggleAllow?.(true) }),
        t("session.sidebar.worker_allow_label")),
    });
    throw new Error(`Unexpected import: ${spec}`);
  });
  await mod.evaluate();
  return mod.namespace;
}

test("T-1147: i18n keys for legacy mount drawer exist symmetrically in ZH and EN", () => {
  const keys = [
    "session.worker.legacy_mount_title",
    "session.worker.legacy_mount_note",
    "session.worker.legacy_mounted_status",
    "session.worker.detach_mount",
    "session.worker.mounted_badge",
  ];
  for (const key of keys) {
    assert.ok(ZH[key]?.trim(), `ZH missing ${key}`);
    assert.ok(EN[key]?.trim(), `EN missing ${key}`);
  }
});

test("T-1147: renderPreferredDevicesPicker marks mountedWorkerId only when passed (grouped member IDs included)", async () => {
  const dom = createFakeDom();
  const t = makeT(ZH);
  const { renderPreferredDevicesPicker } = await loadTunnelPanel(dom.h, t);
  const devices = [
    { id: "pc-lab1", name: "LabBox", owner: "u1", os: "linux", root_name: "repo", online: true },
    { id: "pc-lab1-a3c3d8", name: "LabBox", owner: "u1", os: "linux", root_name: "docs", online: true },
    { id: "pc-mini2", name: "Mini", owner: "u1", os: "darwin", root_name: "src", online: true },
  ];

  // Caller without mountedWorkerId (e.g. views/tasks.js) is unaffected.
  const plain = renderPreferredDevicesPicker({ devices, selected: ["pc-lab1"] });
  assert.equal(dom.findAll(plain, (n) => n.getAttribute("data-mounted-worker") !== null).length, 0);
  assert.ok(!dom.textOf(plain).includes(ZH["session.worker.mounted_badge"]));

  // Passing a derived member ID highlights the grouped chip with the mounted badge & tooltip.
  const withMount = renderPreferredDevicesPicker({ devices, selected: ["pc-lab1"], mountedWorkerId: "pc-lab1-a3c3d8" });
  const chips = dom.findAll(withMount, (n) => n.getAttribute("data-preferred-device") !== null);
  assert.equal(chips.length, 2);
  const labChip = chips.find((n) => n.getAttribute("data-preferred-device") === "pc-lab1");
  const miniChip = chips.find((n) => n.getAttribute("data-preferred-device") === "pc-mini2");
  assert.equal(labChip.getAttribute("data-mounted-worker"), "1");
  assert.ok(dom.textOf(labChip).includes(ZH["session.worker.mounted_badge"]));
  assert.ok(labChip.getAttribute("title").includes(ZH["session.worker.mounted_badge"]));
  assert.equal(miniChip.getAttribute("data-mounted-worker"), null);
  assert.ok(!dom.textOf(miniChip).includes(ZH["session.worker.mounted_badge"]));
});

test("T-1147: session-workspace renderWorkerConfigSection collapses legacy mount and shows bar for mounted sessions", async () => {
  const wsSrc = await readFile(new URL("./session-workspace.js", webUrl), "utf8");
  const start = wsSrc.indexOf("const renderWorkerConfigSection = () => {");
  const end = wsSrc.indexOf("\n\n    const configButton =", start);
  assert.ok(start >= 0 && end > start, "located renderWorkerConfigSection");
  const fnSource = wsSrc.slice(start, end);
  const dom = createFakeDom();
  const t = makeT(ZH);

  const runSection = ({ session, choices, workers, selectedConfigWorkerId = "", bridge = null }) => {
    const pickerCalls = [];
    const syncedIds = [];
    const notified = [];
    const launched = [];
    const toasts = [];
    let currentSelected = selectedConfigWorkerId;
    const render = vm.runInNewContext(`(function(deps) {
      let { selectedConfigWorkerId } = deps;
      const { h, t, icon, api, ctx, session, choices, workers, workersLoading, localBridge, localBridgeBusy,
        desktopWorkerBridge, groupTunnelDevices, isLocalWorker, visibleWorkerOptions, renderPreferredDevicesPicker,
        renderLocalWorkerCard, buildSessionTypeHelpIcon, localWorkerSettingsTarget, markWorkerSelectChanged,
        startLocalDeviceWorker, stopLocalDeviceWorker, notifySessionChoicesChanged, onLaunch, refreshWorkers,
        destroyed, setSelected } = deps;
      const setComposer = () => {};
      let composerSignature = "";
      const syncComposer = setComposer;
      ${fnSource.replace(/selectedConfigWorkerId = ([^;]+);/g, "selectedConfigWorkerId = $1; setSelected(selectedConfigWorkerId);")}
      return renderWorkerConfigSection();
    })`, { setTimeout, clearTimeout });

    const root = render({
      selectedConfigWorkerId: currentSelected,
      setSelected: (v) => { currentSelected = v; },
      h: dom.h,
      t,
      icon: (name) => dom.h("i", { "data-icon": name }),
      api: {
        syncWorker: async (id) => { syncedIds.push(id); return { pushed: 3, deleted: 1 }; },
        setSessionDevices: async (_id, next) => ({ session: { preferred_devices: next } }),
      },
      ctx: { toast: (msg, kind) => toasts.push([msg, kind]), openSettingsAt() {} },
      session,
      choices,
      workers,
      workersLoading: false,
      localBridge: null,
      localBridgeBusy: false,
      desktopWorkerBridge: () => bridge,
      groupTunnelDevices: (list) => list,
      isLocalWorker: () => false,
      visibleWorkerOptions: (list, activeId) => list.filter((w) => w.online || w.id === activeId),
      renderPreferredDevicesPicker: (opts) => {
        pickerCalls.push(opts);
        return dom.h("div", { "data-preferred-devices-picker": "1", "data-seen-mounted": opts.mountedWorkerId || "" });
      },
      renderLocalWorkerCard: ({ compact }) => dom.h("div", { "data-worker-local-compact": compact ? "" : null },
        dom.h("input", { type: "checkbox" })),
      buildSessionTypeHelpIcon: () => dom.h("span", { "data-help": "1" }),
      localWorkerSettingsTarget: () => "localWorker",
      markWorkerSelectChanged: () => {},
      startLocalDeviceWorker: () => {},
      stopLocalDeviceWorker: () => {},
      notifySessionChoicesChanged: (id) => notified.push(id),
      onLaunch: (payload) => launched.push(payload),
      refreshWorkers: () => {},
      destroyed: false,
    });
    return { root, pickerCalls, syncedIds, notified, launched, toasts, getSelected: () => currentSelected };
  };

  const workers = [{ id: "w1", name: "LabBox", os: "linux", synced_files: 42, allow_exec: true, online: true }];

  // 1. Standard unmounted session: only preferred chips + compact local card outside collapsed <details>.
  const stdChoices = { platform: "claude", worker_id: "", worker_explicit: false, dirty: false };
  const std = runSection({ session: { id: "s1", preferred_devices: ["w1"], remote_worker: null }, choices: stdChoices, workers });
  assert.equal(std.pickerCalls[0].mountedWorkerId, "");
  assert.equal(dom.findOne(std.root, (n) => n.getAttribute("data-sw-legacy-mounted") !== null), null);
  const stdDetails = dom.findOne(std.root, (n) => n.getAttribute("data-sw-legacy-worker") !== null);
  assert.ok(stdDetails);
  assert.equal(stdDetails.tagName, "DETAILS");
  assert.equal(stdDetails.getAttribute("open"), null, "legacy mount <details> must be collapsed by default");
  const stdSelect = dom.findOne(std.root, (n) => n.tagName === "SELECT");
  assert.ok(stdSelect && dom.hasDescendant(stdDetails, stdSelect), "wSel must live inside collapsed <details>");
  assert.ok(dom.textOf(stdDetails).includes(ZH["session.worker.legacy_mount_title"]));
  assert.ok(dom.textOf(stdDetails).includes(ZH["session.worker.legacy_mount_note"]));
  assert.ok(dom.hasDescendant(std.root.children[0], dom.findOne(std.root, (n) => n.getAttribute("data-preferred-devices-picker") !== null)), "Row 1 pairs inline label and preferred chips");
  assert.equal(std.root.children.indexOf(dom.findOne(std.root, (n) => n.getAttribute("data-worker-local-compact") !== null)), 1);
  assert.equal(std.root.children.indexOf(stdDetails), 2);
  assert.equal(std.root.style.borderTop, "1px solid var(--line-soft)");

  // 2. Unmounted session with explicit pending mount choice keeps <details> open and includes "+ remote pc".
  const pendChoices = { platform: "claude", worker_id: "w1", worker_explicit: true, dirty: true };
  const pend = runSection({ session: { id: "s1", preferred_devices: [], remote_worker: null }, choices: pendChoices, workers });
  const pendDetails = dom.findOne(pend.root, (n) => n.getAttribute("data-sw-legacy-worker") !== null);
  assert.equal(pendDetails.getAttribute("open"), "", "pending mount change must keep <details> open");
  const launchBtn = dom.findOne(pend.root, (n) => n.getAttribute("data-sw-launch-remote") !== null);
  assert.ok(launchBtn && dom.hasDescendant(pendDetails, launchBtn), "+ remote pc button must live inside <details>");

  // 3. Legacy mounted session shows mounted bar with sync + detach, passes mountedWorkerId, and detach updates choices.
  const mountedChoices = { platform: "claude", worker_id: "", worker_explicit: false, dirty: false };
  const mountedSession = { id: "s2", preferred_devices: ["w1"], remote_worker: { id: "w1", name: "LabBox" } };
  const mnt = runSection({ session: mountedSession, choices: mountedChoices, workers, selectedConfigWorkerId: "w1" });
  assert.equal(mnt.pickerCalls[0].mountedWorkerId, "w1");
  const bar = dom.findOne(mnt.root, (n) => n.getAttribute("data-sw-legacy-mounted") === "w1");
  assert.ok(bar, "mounted session must render legacy status bar");
  assert.ok(dom.textOf(bar).includes("LabBox"));
  assert.ok(dom.textOf(bar).includes("42"));
  assert.equal(dom.findOne(mnt.root, (n) => n.getAttribute("data-sw-legacy-worker") !== null).getAttribute("open"), null);
  assert.equal(mnt.root.children.indexOf(bar), 1, "mounted bar sits between inline preferred chips row and desktop box");
  assert.equal(bar.style.flexWrap, "wrap");
  assert.equal(mnt.root.children.indexOf(dom.findOne(mnt.root, (n) => n.getAttribute("data-worker-local-compact") !== null)), 2);
  assert.equal(mnt.root.children.indexOf(dom.findOne(mnt.root, (n) => n.getAttribute("data-sw-legacy-worker") !== null)), 3);

  const syncBtn = dom.findOne(bar, (n) => n.getAttribute("data-sw-legacy-sync") !== null);
  const detachBtn = dom.findOne(bar, (n) => n.getAttribute("data-sw-legacy-detach") !== null);
  assert.ok(syncBtn && detachBtn && !detachBtn.disabled);
  syncBtn.click();
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(mnt.syncedIds, ["w1"]);

  detachBtn.click();
  assert.equal(mountedChoices.worker_id, "");
  assert.equal(mountedChoices.worker_explicit, true);
  assert.equal(mountedChoices.dirty, true);
  assert.equal(mnt.getSelected(), "");
  assert.deepEqual(mnt.notified, ["s2"]);

  // Re-render after clicking unmount: <details> opens to show pending unmount & detach button is disabled.
  const afterDetach = runSection({ session: mountedSession, choices: mountedChoices, workers });
  assert.equal(dom.findOne(afterDetach.root, (n) => n.getAttribute("data-sw-legacy-worker") !== null).getAttribute("open"), "");
  assert.equal(dom.findOne(afterDetach.root, (n) => n.getAttribute("data-sw-legacy-detach") !== null).disabled, true);
});

test("T-1147: session-sidebar worker drawer collapses legacy select unless selectedWorkerId is non-empty", async () => {
  const sbSrc = await readFile(new URL("./session-sidebar.js", webUrl), "utf8");
  const start = sbSrc.indexOf("if (workerPanelOpen) {");
  const end = sbSrc.indexOf("\n    }\n  }\n\n  // Viewers and members", start);
  assert.ok(start >= 0 && end > start, "located sidebar workerPanelOpen block");
  const blockSource = sbSrc.slice(start, end + "\n    }".length);
  const dom = createFakeDom();
  const t = makeT(ZH);

  const runSidebarDrawer = (selectedWorkerId) => {
    const configHost = dom.h("div");
    const workers = [{ id: "w1", name: "LabBox", os: "linux", synced_files: 12, allow_exec: false, online: true }];
    const onlineWorkers = workers.filter((w) => w.online);
    const chosenWorker = onlineWorkers.find((w) => w.id === selectedWorkerId) || null;
    vm.runInNewContext(`(function(deps) {
      let { selectedWorkerId, workerPanelOpen } = deps;
      const { h, t, icon, ctx, configHost, workers, onlineWorkers, chosenWorker, workerList, localBridge, localBridgeBusy,
        desktopWorkerBridge, isLocalWorker, renderLocalWorkerCard, buildSessionTypeHelpIcon, localWorkerSettingsTarget,
        markWorkerSelectChanged, startLocalDeviceWorker, stopLocalDeviceWorker, refreshWorkers, paintComposer } = deps;
      ${blockSource}
    })`, { setTimeout, clearTimeout })({
      selectedWorkerId,
      workerPanelOpen: true,
      h: dom.h,
      t,
      icon: (name) => dom.h("i", { "data-icon": name }),
      ctx: { openSettingsAt() {} },
      configHost,
      workers,
      onlineWorkers,
      chosenWorker,
      workerList: { loading: false },
      localBridge: null,
      localBridgeBusy: false,
      desktopWorkerBridge: () => null,
      isLocalWorker: () => false,
      renderLocalWorkerCard: ({ compact }) => dom.h("div", { "data-worker-local-compact": compact ? "" : null }),
      buildSessionTypeHelpIcon: () => dom.h("span", { "data-help": "1" }),
      localWorkerSettingsTarget: () => "localWorker",
      markWorkerSelectChanged: () => {},
      startLocalDeviceWorker: () => {},
      stopLocalDeviceWorker: () => {},
      refreshWorkers: () => {},
      paintComposer: () => {},
    });
    return configHost.children[0];
  };

  const closedDrawer = runSidebarDrawer("");
  const closedDetails = dom.findOne(closedDrawer, (n) => n.getAttribute("data-ssb-legacy-worker") !== null);
  assert.ok(closedDetails && closedDetails.tagName === "DETAILS");
  assert.equal(closedDetails.getAttribute("open"), null, "sidebar legacy <details> must start closed when empty");
  assert.ok(dom.hasDescendant(closedDetails, dom.findOne(closedDrawer, (n) => n.tagName === "SELECT")));
  assert.equal(closedDrawer.children.indexOf(dom.findOne(closedDrawer, (n) => n.getAttribute("data-worker-local-compact") !== null)), 1);
  assert.equal(closedDrawer.children.indexOf(closedDetails), 2);

  const openDrawer = runSidebarDrawer("w1");
  const openDetails = dom.findOne(openDrawer, (n) => n.getAttribute("data-ssb-legacy-worker") !== null);
  assert.equal(openDetails.getAttribute("open"), "", "sidebar legacy <details> must open when selectedWorkerId is non-empty");
  assert.ok(dom.textOf(openDetails).includes("12"));

  // T-1149: sidebar worker drawer uses compact refresh icon button and thin hairline separator above legacy <details>.
  const refreshIconBtn = dom.findOne(closedDrawer, (n) => n.getAttribute("data-ssb-worker-refresh") !== null);
  assert.ok(refreshIconBtn, "sidebar worker drawer must render icon refresh button");
  assert.equal(dom.findAll(closedDrawer, (n) => n.tagName === "BUTTON" && String(n.className).includes("link") && dom.textOf(n) === ZH["action.refresh"]).length, 0);
  assert.equal(closedDetails.style.borderTop, "1px solid var(--line-soft)");
});

test("T-1149: renderPreferredDevicesPicker compact mode moves hint to tooltip and fixes selected chip subtext contrast", async () => {
  const dom = createFakeDom();
  const t = makeT(ZH);
  const { renderPreferredDevicesPicker } = await loadTunnelPanel(dom.h, t);
  const devices = [
    { id: "pc-lab1", name: "LabBox", owner: "u1", os: "windows", arch: "amd64", root_name: "repo", online: true },
    { id: "pc-mini2", name: "Mini", owner: "u1", os: "darwin", arch: "arm64", root_name: "src", online: true },
  ];

  const full = renderPreferredDevicesPicker({ devices, selected: ["pc-lab1"], mountedWorkerId: "pc-lab1" });
  assert.ok(dom.findOne(full, (n) => String(n.className).includes("device-pref-hint")), "default keeps visible hint paragraph");

  const compact = renderPreferredDevicesPicker({ devices, selected: ["pc-lab1"], mountedWorkerId: "pc-lab1", compact: true });
  assert.equal(dom.findOne(compact, (n) => String(n.className).includes("device-pref-hint")), null, "compact must omit visible 2-line hint");
  assert.equal(compact.getAttribute("data-preferred-hint-title"), ZH["devices.preferred_hint"]);
  const hintIcon = dom.findOne(compact, (n) => n.getAttribute("data-preferred-hint-icon") !== null);
  assert.ok(hintIcon && hintIcon.getAttribute("title") === ZH["devices.preferred_hint"]);

  const labChip = dom.findOne(compact, (n) => n.getAttribute("data-preferred-device") === "pc-lab1");
  const labSubSpans = dom.findAll(labChip, (n) => n.tagName === "SPAN" && (dom.textOf(n).includes("windows") || dom.textOf(n).includes(ZH["session.worker.mounted_badge"])));
  assert.equal(labSubSpans.length, 2);
  for (const sp of labSubSpans) {
    assert.equal(sp.style.color, "inherit");
    assert.equal(sp.style.opacity, "0.88");
  }
  const miniChip = dom.findOne(compact, (n) => n.getAttribute("data-preferred-device") === "pc-mini2");
  const miniMeta = dom.findOne(miniChip, (n) => n.tagName === "SPAN" && dom.textOf(n).includes("darwin"));
  assert.ok(String(miniMeta.className).includes("muted"));
  assert.equal(miniMeta.style.color, undefined);
});

test("T-1149: main composer configPanel de-duplicates compactNote & refresh button, and shrinks disabled effort cleanly", async () => {
  const wsSrc = await readFile(new URL("./session-workspace.js", webUrl), "utf8");
  const noteStart = wsSrc.indexOf("let compactNote = null;");
  const noteEnd = wsSrc.indexOf("\n\n    const fallbackModel =", noteStart);
  assert.ok(noteStart >= 0 && noteEnd > noteStart, "located compactNote block");
  const noteBlock = wsSrc.slice(noteStart, noteEnd);

  const workerStart = wsSrc.indexOf("const renderWorkerConfigSection = () => {");
  const workerEnd = wsSrc.indexOf("\n\n    const configButton =", workerStart);
  const workerBlock = wsSrc.slice(workerStart, workerEnd);
  assert.match(workerBlock, /compact:\s*true/);
  assert.doesNotMatch(workerBlock, /refreshWorkers\(\{\s*toastErr:\s*true\s*\}\)/, "no duplicate text refresh button in worker section");

  const dom = createFakeDom();
  const t = makeT(ZH);
  const evalNote = ({ active, nextTurnPending, accessMode, approvalSupported }) => vm.runInNewContext(
    `(function() {
      ${noteBlock}
      return compactNote;
    })()`,
    {
      h: dom.h, t, icon: (name) => dom.h("i", { "data-icon": name }),
      active, nextTurnPending, approvalSupported,
      choices: { access_mode: accessMode },
      isApprovalMode: (m) => m === "ask" || m === "accept_edits",
      permissionModeDescription: (m) => `desc:${m}`,
    },
  );
  assert.equal(evalNote({ active: true, nextTurnPending: false, accessMode: "full_access", approvalSupported: true }), null);
  assert.equal(evalNote({ active: true, nextTurnPending: false, accessMode: "plan", approvalSupported: true }), null);
  assert.equal(evalNote({ active: true, nextTurnPending: false, accessMode: "ask", approvalSupported: true }), null);
  assert.ok(evalNote({ active: true, nextTurnPending: true, accessMode: "full_access", approvalSupported: true }));
  const warn = evalNote({ active: true, nextTurnPending: false, accessMode: "ask", approvalSupported: false });
  assert.ok(warn && dom.textOf(warn).includes(ZH["session.access.approval_unsupported"]));

  // configPanel: disabled effortSelect becomes inline pill in model label row (no orphan half-row).
  const cfgStart = wsSrc.indexOf("const configPanel = composerConfigOpen ? (() => {");
  const cfgEnd = wsSrc.indexOf("\n    for (const option of accessSelect.options)", cfgStart);
  assert.ok(cfgStart >= 0 && cfgEnd > cfgStart, "located T-1149 configPanel block");
  const cfgBlock = wsSrc.slice(cfgStart, cfgEnd);
  const evalCfg = ({ hasAccount, effortDisabled, inlineAccess, hasMode }) => {
    const providerSelect = dom.h("select", { "aria-label": "provider" });
    const accountSelect = hasAccount ? dom.h("select", { "aria-label": "account" }) : null;
    const modelCtrl = dom.h("div", { class: "sw-model-picker" }, dom.h("select", { "aria-label": "model" }));
    const effortSelect = dom.h("select", {
      "aria-label": "effort",
      disabled: effortDisabled,
      title: effortDisabled ? ZH["session.composer.effort_fixed_by_model_hint"] : "",
    }, dom.h("option", { value: "" }, effortDisabled ? ZH["session.composer.effort_fixed_by_model"] : "default"));
    effortSelect.options = effortSelect.children.map((o) => ({ textContent: dom.textOf(o) }));
    const accessSelect = dom.h("select", { "aria-label": "access" });
    const modeSelect = hasMode ? dom.h("select", { "aria-label": "mode" }) : null;
    return {
      effortSelect,
      panel: vm.runInNewContext(
        `(function() {
          ${cfgBlock}
          return configPanel;
        })()`,
        {
          h: dom.h, t, icon: (name) => dom.h("i", { "data-icon": name }),
          composerConfigOpen: true, active: false, nextTurnPending: false, presetsLoading: false,
          providerSelect, accountSelect, modelPicker: { control: modelCtrl, status: null },
          effortSelect, accessSelect, compactNote: null,
          composerUi: { inlineAccessChip: inlineAccess, showWorkerConfig: false },
          session: { id: "s1" }, ctx: {}, railTab: "chat",
          configField: (labelKey, control, extraClass = "") => dom.h("label", { class: `sw-config-field ${extraClass}`.trim() }, dom.h("span", { class: "sw-config-field-label" }, t(labelKey)), control),
          pluginSessionComposerModeControl: () => modeSelect,
          resetChoices() {}, loadPresets() {}, refreshWorkers() {}, renderWorkerConfigSection: () => null,
        },
      ),
    };
  };

  for (const hasAccount of [false, true]) {
    for (const inlineAccess of [true, false]) {
      for (const hasMode of [false, true]) {
        const { panel, effortSelect } = evalCfg({ hasAccount, effortDisabled: true, inlineAccess, hasMode });
        const grid = dom.findOne(panel, (n) => String(n.className).includes("sw-config-grid"));
        assert.ok(!dom.hasDescendant(grid, effortSelect), "disabled effortSelect must not occupy a grid row");
        const pill = dom.findOne(grid, (n) => n.dataset?.effortFixed !== undefined);
        assert.ok(pill && dom.textOf(pill) === ZH["session.composer.effort_fixed_by_model"]);
        const cols = grid.children.reduce((sum, child) => sum + (String(child.className).includes("span-2") ? 2 : 1), 0);
        assert.equal(cols % 2, 0, `expected even grid columns for account=${hasAccount} inline=${inlineAccess} mode=${hasMode}, got ${cols}`);
      }
    }
  }
});

test("T-1149: session-sidebar configOpen shrinks disabled effort into model label pill with zero orphan half-rows", async () => {
  const sbSrc = await readFile(new URL("./session-sidebar.js", webUrl), "utf8");
  const start = sbSrc.indexOf("const effortDisabled = !efforts.length;");
  const end = sbSrc.indexOf("\n      }\n      return;\n    }\n    const launchTargets =", start);
  assert.ok(start >= 0 && end > start, "located sidebar configOpen grid block");
  const block = sbSrc.slice(start, end);
  const dom = createFakeDom();
  const t = makeT(ZH);

  for (const hasAccount of [false, true]) {
    for (const effortDisabled of [true, false]) {
      for (const hasMode of [false, true]) {
        const effortSel = dom.h("select", { "aria-label": "effort", disabled: effortDisabled });
        const workerSel = dom.h("select", { "aria-label": "worker" });
        const runSidebarCfg = (activeWorkerId, extra = {}) => {
          const configHost = dom.h("div");
          const calls = { setDevices: [], notified: [], openedSettings: 0, toggleAllow: [] };
          const renderSidebarDeviceAccessDetails = (opts) => {
            const online = (opts.workers || []).filter((w) => w && w.online);
            const selectedCount = (opts.selected || []).length;
            return dom.h("details", { class: "my-devices-adv", "data-ssb-device-access": "", open: Boolean(opts.open) },
              dom.h("summary", null, t("session.sidebar.worker_drawer_title"),
                online.length ? dom.h("span", { class: "ssb-worker-dot" }, String(online.length)) : null,
                selectedCount ? dom.h("span", { "data-ssb-device-access-selected": "" }, t("devices.preferred_selected_n", { n: selectedCount })) : null),
              dom.h("div", { class: "ssb-worker-drawer" },
                dom.h("div", { "data-preferred-devices-picker": "1" },
                  dom.h("button", { type: "button", "data-preferred-device": "w1", onclick: () => opts.onPreferredChange?.(["w1"]) }, "LabBox")),
                dom.h("label", { class: "ssb-worker-toggle" },
                  dom.h("input", { type: "checkbox", onchange: (e) => opts.onToggleAllow?.(Boolean(e?.target?.checked)) }),
                  t("session.sidebar.worker_allow_label")),
                opts.legacyDetails));
          };
          vm.runInNewContext(`(function() { ${block} })()`, {
            h: dom.h, t, icon: (name) => dom.h("i", { "data-icon": name }),
            configHost, active: false, pending: false, session: extra.session || { id: "s1", preferred_devices: [] },
            efforts: effortDisabled ? [] : ["low", "high"], effortFixed: effortDisabled,
            provSel: dom.h("select"), acctSel: hasAccount ? dom.h("select") : null,
            modelSel: dom.h("select"), effortSel, accessSel: dom.h("select"),
            modeSel: hasMode ? dom.h("select") : null, workerSel, activeWorkerId,
            field: (labelKey, ctrl, cls = "") => dom.h("label", { class: `sw-config-field ${cls}`.trim() }, dom.h("span", { class: "sw-config-field-label" }, t(labelKey)), ctrl),
            resetSessionChoices() {},
            workers: extra.workers || [],
            desktopWorkerBridge: () => ({}),
            localBridge: null,
            localBridgeBusy: false,
            activeDeviceAccessOpen: Boolean(extra.open),
            renderSidebarDeviceAccessDetails,
            api: { setSessionDevices: async (id, next) => { calls.setDevices.push([id, next]); return { session: { preferred_devices: next } }; } },
            notifySessionChoicesChanged: (id) => calls.notified.push(id),
            composerSignature: "",
            paintComposer() {},
            ctx: { toast() {}, openSettingsAt: () => { calls.openedSettings += 1; } },
            localWorkerSettingsTarget: () => ({ section: "devices" }),
            startLocalDeviceWorker: (opts) => calls.toggleAllow.push(["start", opts]),
            stopLocalDeviceWorker: () => calls.toggleAllow.push(["stop"]),
          });
          return { configHost, calls };
        };
        const { configHost } = runSidebarCfg("");
        const grid = dom.findOne(configHost, (n) => String(n.className).includes("sw-config-grid"));
        const cols = grid.children.reduce((sum, child) => sum + (String(child.className).includes("span-2") ? 2 : 1), 0);
        assert.equal(cols % 2, 0, `sidebar grid cols must be even for acct=${hasAccount} effOff=${effortDisabled} mode=${hasMode}, got ${cols}`);
        assert.ok(!dom.hasDescendant(grid, workerSel), "legacy workerSel must not sit open inside active sidebar config grid");
        const deviceAccess = dom.findOne(configHost, (n) => n.getAttribute("data-ssb-device-access") !== null);
        assert.ok(deviceAccess && deviceAccess.tagName === "DETAILS" && deviceAccess.getAttribute("open") === null, "sidebar device access must default collapsed");
        assert.ok(dom.findOne(deviceAccess, (n) => n.getAttribute("data-preferred-devices-picker") === "1"), "sidebar drawer must render preferred devices picker");
        assert.ok(dom.findOne(deviceAccess, (n) => String(n.className).includes("ssb-worker-toggle")), "sidebar drawer must render local device access checkbox");
        const activeLegacy = dom.findOne(deviceAccess, (n) => n.getAttribute("data-ssb-active-legacy-worker") !== null);
        assert.ok(activeLegacy && activeLegacy.tagName === "DETAILS" && activeLegacy.getAttribute("open") === null);
        assert.ok(dom.hasDescendant(activeLegacy, workerSel));
        assert.equal(activeLegacy.style.borderTop, "1px solid var(--line-soft)");
        if (!hasAccount && effortDisabled && !hasMode) {
          const { configHost: mountedHost } = runSidebarCfg("w1");
          const mountedLegacy = dom.findOne(mountedHost, (n) => n.getAttribute("data-ssb-active-legacy-worker") !== null);
          assert.equal(mountedLegacy.getAttribute("open"), "", "active sidebar legacy <details> must auto-open when activeWorkerId is set");
        }
        if (effortDisabled) {
          assert.ok(!dom.hasDescendant(grid, effortSel));
          assert.ok(dom.findOne(grid, (n) => n.dataset?.effortFixed !== undefined));
        } else {
          assert.ok(dom.hasDescendant(grid, effortSel));
          assert.equal(dom.findOne(grid, (n) => n.dataset?.effortFixed !== undefined), null);
        }
      }
    }
  }
});

test("T-1158: renderSidebarDeviceAccessDetails defaults collapsed, displays online/selected badges, and wires preferred/local/legacy controls", async () => {
  const dom = createFakeDom();
  const t = makeT(ZH);
  const { renderSidebarDeviceAccessDetails } = await loadTunnelPanel(dom.h, t);
  let toggled = null;
  let picked = null;
  let allowed = null;
  const legacy = dom.h("details", { "data-ssb-active-legacy-worker": "" }, dom.h("summary", null, "legacy"));
  const el = renderSidebarDeviceAccessDetails({
    workers: [{ id: "w1", name: "LabBox", os: "linux", online: true }, { id: "w2", name: "Mac", os: "darwin", online: false }],
    selected: ["w1"],
    bridge: {},
    open: false,
    onToggle: (v) => { toggled = v; },
    onPreferredChange: (next) => { picked = next; },
    onToggleAllow: (v) => { allowed = v; },
    legacyDetails: legacy,
  });
  assert.equal(el.tagName, "DETAILS");
  assert.equal(el.getAttribute("data-ssb-device-access"), "");
  assert.equal(el.getAttribute("open"), null, "must default collapsed");
  assert.equal(dom.textOf(dom.findOne(el, (n) => n.className === "ssb-worker-dot")), "1");
  assert.equal(dom.textOf(dom.findOne(el, (n) => n.getAttribute("data-ssb-device-access-selected") !== null)), "已选 1");
  assert.ok(dom.findOne(el, (n) => n.getAttribute("data-preferred-devices-picker") === "1"), "preferred devices picker must render");
  assert.equal(dom.findOne(el, (n) => n.getAttribute("data-preferred-hint-icon") !== null), null, "sidebar drawer hides orphan hint icon");
  assert.ok(dom.findOne(el, (n) => n.getAttribute("data-ssb-device-access-chevron") !== null), "summary renders disclosure chevron");
  const chip = dom.findOne(el, (n) => n.getAttribute("data-preferred-device") === "w1");
  assert.equal(chip.style.maxWidth, "100%", "compact preferred chip must clamp width to container");
  assert.equal(chip.style.overflow, "hidden");
  assert.ok(dom.findOne(el, (n) => String(n.className).includes("ssb-worker-toggle")), "local device checkbox must render");
  assert.ok(dom.hasDescendant(el, legacy));
  chip.click();
  assert.deepEqual(picked, []);
  const cb = dom.findOne(el, (n) => n.tagName === "INPUT");
  for (const fn of cb.listeners.change || []) fn({ target: cb });
  assert.equal(allowed, true);
  for (const fn of el.listeners.toggle || []) fn({ currentTarget: { open: true } });
  assert.equal(toggled, true);

  const ssb = await readFile(new URL("./session-sidebar.js", webUrl), "utf8");
  assert.match(ssb, /let activeDeviceAccessOpen = false;/);
  assert.match(ssb, /pickerOpen = false;\s*activeDeviceAccessOpen = false;/);
});
