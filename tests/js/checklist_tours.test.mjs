// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  CHECKLIST_STEP_IDS,
  CHECKLIST_TOURS,
  getChecklistTour,
  checklistTourStepKeys,
} from "../../ark_studio/web/js/checklist-tours-model.js";
import { checklistItems } from "../../ark_studio/web/js/home-model.js";
import { guidanceKey, readGuidance, saveGuidance } from "../../ark_studio/web/js/guidance-model.js";

// Lightweight DOM stub for mounting guidance.js in Node.
class FakeNode {
  constructor() {
    this.children = [];
    this.parentNode = null;
  }
  get isConnected() {
    let cur = this;
    while (cur) {
      if (cur === docBody || cur === docEl) return true;
      cur = cur.parentNode;
    }
    return false;
  }
  remove() {
    if (this.parentNode) this.parentNode.removeChild(this);
  }
  contains(node) {
    let cur = node;
    while (cur) {
      if (cur === this) return true;
      cur = cur.parentNode;
    }
    return false;
  }
}

class FakeText extends FakeNode {
  constructor(data) {
    super();
    this.data = String(data);
  }
  get textContent() { return this.data; }
}

class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tagName = String(tag).toUpperCase();
    this.className = "";
    this.dataset = {};
    this.attrs = {};
    this.style = {};
    this.hidden = false;
    this.disabled = false;
    this.offsetParent = {};
    this._rect = { top: 100, left: 40, right: 440, bottom: 260, width: 400, height: 160 };
    this.listeners = new Map();
    this.classList = {
      add: (...cls) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) s.add(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
      remove: (...cls) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        for (const c of cls) s.delete(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
      contains: (c) => this.className.split(/\s+/).includes(c),
      toggle: (c, force) => {
        const s = new Set(this.className.split(/\s+/).filter(Boolean));
        if (force === undefined ? !s.has(c) : force) s.add(c);
        else s.delete(c);
        this.className = [...s].join(" ");
        this.attrs.class = this.className;
      },
    };
  }
  get firstChild() { return this.children[0] || null; }
  appendChild(child) {
    if (child.parentNode) child.parentNode.removeChild(child);
    child.parentNode = this;
    this.children.push(child);
    return child;
  }
  append(...nodes) {
    for (const n of nodes) {
      this.appendChild(typeof n === "string" ? new FakeText(n) : n);
    }
  }
  replaceChildren(...nodes) {
    for (const c of this.children) c.parentNode = null;
    this.children = [];
    this.append(...nodes);
  }
  removeChild(child) {
    const idx = this.children.indexOf(child);
    if (idx >= 0) {
      this.children.splice(idx, 1);
      child.parentNode = null;
    }
    return child;
  }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === "class") this.className = String(v);
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[camel] = String(v);
    }
  }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    const arr = this.listeners.get(type);
    if (!arr) return;
    const idx = arr.indexOf(fn);
    if (idx >= 0) arr.splice(idx, 1);
  }
  click() {
    if (this.disabled) return;
    for (const fn of this.listeners.get("click") || []) fn({ target: this });
    if (typeof this.onclick === "function") this.onclick({ target: this });
  }
  focus() {}
  scrollIntoView() {}
  getBoundingClientRect() {
    return this.hidden ? { top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0 } : this._rect;
  }
  set textContent(v) {
    for (const c of this.children) c.parentNode = null;
    this.children = v ? [new FakeText(v)] : [];
  }
  get textContent() { return this.children.map((c) => c.textContent || "").join(""); }
  set innerHTML(v) { this.textContent = v; }
  matches(sel) {
    const s = String(sel || "").trim();
    if (!s) return false;
    if (s.startsWith(".")) {
      return s.slice(1).split(".").every((cls) => this.classList.contains(cls));
    }
    const hasAttr = (name) => {
      if (Object.prototype.hasOwnProperty.call(this.attrs, name)) return true;
      if (name.startsWith("data-")) {
        const camel = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
        return Object.prototype.hasOwnProperty.call(this.dataset, camel);
      }
      return false;
    };
    const readAttr = (name) => {
      if (Object.prototype.hasOwnProperty.call(this.attrs, name)) return this.attrs[name];
      if (name.startsWith("data-")) {
        const camel = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
        if (Object.prototype.hasOwnProperty.call(this.dataset, camel)) return String(this.dataset[camel]);
      }
      return null;
    };
    const attrEq = s.match(/^\[([a-zA-Z0-9_-]+)=['"]([^'"]+)['"]\]$/);
    if (attrEq) return readAttr(attrEq[1]) === attrEq[2];
    const attrHas = s.match(/^\[([a-zA-Z0-9_-]+)\]$/);
    if (attrHas) return hasAttr(attrHas[1]);
    return this.tagName === s.toUpperCase();
  }
  querySelectorAll(selector) {
    const parts = String(selector).split(",").map((p) => p.trim()).filter(Boolean);
    const out = [];
    const walk = (node) => {
      for (const child of node.children) {
        if (child instanceof FakeElement) {
          if (parts.some((p) => child.matches(p))) out.push(child);
          walk(child);
        }
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
  closest(selector) {
    const parts = String(selector).split(",").map((p) => p.trim()).filter(Boolean);
    let cur = this;
    while (cur && cur instanceof FakeElement) {
      if (parts.some((p) => cur.matches(p))) return cur;
      cur = cur.parentNode;
    }
    return null;
  }
}

const memStorage = new Map();
const docEl = new FakeElement("html");
const docBody = new FakeElement("body");
docEl.appendChild(docBody);

globalThis.Node = FakeNode;
globalThis.innerWidth = 1280;
globalThis.innerHeight = 800;
globalThis.localStorage = {
  getItem: (k) => (memStorage.has(k) ? memStorage.get(k) : null),
  setItem: (k, v) => memStorage.set(k, String(v)),
  removeItem: (k) => memStorage.delete(k),
};
globalThis.window = {
  location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "", hostname: "127.0.0.1" },
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent() {},
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
};
globalThis.location = globalThis.window.location;
globalThis.navigator = { language: "en-US" };
globalThis.document = {
  baseURI: "http://127.0.0.1/",
  documentElement: docEl,
  body: docBody,
  activeElement: null,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeText(text),
  querySelector: (sel) => docBody.querySelector(sel),
  querySelectorAll: (sel) => docBody.querySelectorAll(sel),
  addEventListener() {},
  removeEventListener() {},
};

const { mountGuidance } = await import("../../ark_studio/web/js/guidance.js");

function resetDom(...classNames) {
  docBody.replaceChildren();
  delete docEl.dataset.onboardingLock;
  for (const cls of classNames) {
    const el = new FakeElement("div");
    el.setAttribute("class", cls);
    docBody.appendChild(el);
  }
}

function makeCtx(extra = {}) {
  const S = {
    session: { user: "alice", local: true },
    project: { id: "prj_1", demo: false },
    projects: [{ id: "prj_1", demo: false }, { id: "ark-demo", demo: true }],
    workspace: "home",
    tab: "home",
    ...(extra.S || {}),
  };
  const calls = { workspaces: [], settingsTabs: [], assistant: 0, sessions: 0, switched: [], toasts: [] };
  const ctx = {
    S,
    navigateWorkspace(ws) {
      calls.workspaces.push(ws);
      S.workspace = ws;
      S.tab = ws;
    },
    openSettingsAt(tab) {
      calls.settingsTabs.push(tab);
      S.workspace = "settings";
      S.tab = "settings";
    },
    openAssistantSidebar() { calls.assistant += 1; },
    openSessionSidebar() { calls.sessions += 1; },
    switchProject(proj) {
      calls.switched.push(proj);
      S.project = proj;
    },
    toast(msg, kind) { calls.toasts.push([msg, kind]); },
    ...extra,
  };
  return { ctx, calls };
}

test("CHECKLIST_STEP_IDS defines all 8 steps in exact order and matches checklistItems()", () => {
  assert.deepEqual(CHECKLIST_STEP_IDS, [
    "guide_tour",
    "project_setup",
    "idea_team",
    "review_first",
    "tutorial",
    "assistant",
    "session",
    "mobile",
  ]);
  assert.deepEqual(checklistItems().map((item) => item.id), CHECKLIST_STEP_IDS);
});

test("CHECKLIST_TOURS covers all 8 checklist steps with valid descriptors", () => {
  assert.deepEqual(Object.keys(CHECKLIST_TOURS), CHECKLIST_STEP_IDS);
  assert.deepEqual(getChecklistTour("guide_tour"), { id: "guide_tour", mode: "full_tour" });
  assert.equal(getChecklistTour("nonexistent"), null);
  assert.equal(getChecklistTour("toString"), null);
  assert.equal(getChecklistTour(""), null);

  const expectedSteps = {
    project_setup: ["setup_prompt", "setup_confirm"],
    idea_team: ["idea_capture", "team_launch"],
    review_first: ["review_area", "review_actions"],
    tutorial: ["tutorial_banner", "tutorial_map"],
    assistant: ["assistant_open", "assistant_config"],
    session: ["session_open", "session_launch"],
    mobile: ["mobile_settings", "mobile_pair"],
  };
  for (const [id, stepIds] of Object.entries(expectedSteps)) {
    const tour = getChecklistTour(id);
    assert.equal(tour.id, id);
    assert.equal(tour.mode, "sequence");
    assert.deepEqual(tour.steps.map((s) => s.id), stepIds);
    for (const step of tour.steps) {
      assert.ok(step.workspace, `${id}.${step.id} needs workspace`);
      assert.ok(step.target, `${id}.${step.id} needs target selector`);
    }
  }
  assert.equal(CHECKLIST_TOURS.project_setup.steps[0].openAction, "starter");
  assert.equal(CHECKLIST_TOURS.project_setup.steps[1].openAction, "starter");
  assert.equal(CHECKLIST_TOURS.idea_team.steps[1].openAction, "starter");
  assert.equal(CHECKLIST_TOURS.tutorial.steps[0].openAction, "demo_project");
  assert.equal(CHECKLIST_TOURS.assistant.steps[0].openAction, "assistant");
  assert.equal(CHECKLIST_TOURS.assistant.steps[1].settingsTab, "assistant");
  assert.equal(CHECKLIST_TOURS.session.steps[0].openAction, "sessions");
  assert.equal(CHECKLIST_TOURS.mobile.steps[0].settingsTab, "mobile");
  assert.equal(CHECKLIST_TOURS.mobile.steps[1].settingsTab, "mobile");
});

test("checklistTourStepKeys formats tour.step.<tourId>.<stepId>.* keys", () => {
  assert.deepEqual(checklistTourStepKeys("project_setup", "setup_prompt"), {
    titleKey: "tour.step.project_setup.setup_prompt.title",
    bodyKey: "tour.step.project_setup.setup_prompt.body",
    tipsKey: "tour.step.project_setup.setup_prompt.tips",
    badgeKey: "tour.step.project_setup.setup_prompt.badge",
  });
});

test("startSequence runs ephemeral micro-tour without corrupting main guidance persistence", async () => {
  memStorage.clear();
  const key = guidanceKey("alice");
  saveGuidance(localStorage, key, { status: "paused", step: 2 }, "full");
  const snapshotBefore = localStorage.getItem(key);

  resetDom("needs-panel", "needs-head", "workspace-view-host");
  const { ctx } = makeCtx();
  const guide = mountGuidance(ctx);

  let completed = 0;
  try {
    const started = await guide.startSequence("review_first", { onComplete: () => { completed += 1; } });
    assert.equal(started, true);
    assert.equal(guide.active, true);
    assert.equal(guide.sequence, "review_first");
    assert.equal(guide.step, "review_area");
    assert.equal(localStorage.getItem(key), snapshotBefore, "starting micro-tour must not touch persisted guidance");

    // Step 1 -> Step 2
    let nextBtn = docBody.querySelector("[data-tour-next]");
    assert.equal(nextBtn.disabled, false);
    nextBtn.click();
    await Promise.resolve();
    assert.equal(guide.step, "review_actions");
    assert.equal(localStorage.getItem(key), snapshotBefore, "advancing micro-tour must not touch persisted guidance");

    // Step 2 -> Complete
    nextBtn = docBody.querySelector("[data-tour-next]");
    assert.equal(nextBtn.disabled, false);
    nextBtn.click();
    await Promise.resolve();
    assert.equal(guide.active, false);
    assert.equal(guide.sequence, null);
    assert.equal(completed, 1);
    assert.equal(localStorage.getItem(key), snapshotBefore, "completing micro-tour must preserve main guidance state");
    assert.deepEqual(readGuidance(localStorage, key, "full"), { status: "paused", step: 2 });

    // Closing early does not fire onComplete and does not pop up an invitation.
    await guide.startSequence("review_first", { onComplete: () => { completed += 1; } });
    guide.pause();
    assert.equal(guide.active, false);
    assert.equal(completed, 1);
    assert.equal(docBody.querySelector(".guidance-invite"), null);
    assert.equal(localStorage.getItem(key), snapshotBefore);
  } finally {
    guide.pause();
  }
});

test("startSequence('guide_tour') delegates to full interactive tour and invokes onComplete", async () => {
  memStorage.clear();
  const key = guidanceKey("alice");
  saveGuidance(localStorage, key, { status: "paused", step: 3 }, "full");

  resetDom("start-panel", "sf-feed-shell", "needs-panel", "mobile-panel", "workspace-view-host");
  const host = docBody.querySelector(".workspace-view-host");
  host.appendChild(new FakeElement("div"));

  const { ctx } = makeCtx();
  const guide = mountGuidance(ctx);

  let completed = 0;
  try {
    await guide.startSequence("guide_tour", { onComplete: () => { completed += 1; } });
    assert.equal(guide.active, true);
    assert.equal(guide.sequence, null, "guide_tour runs the main tour, not an ephemeral sequence");

    // Walk through all steps of the main tour.
    for (let i = 0; i < 10 && guide.active; i++) {
      const nextBtn = docBody.querySelector("[data-tour-next]");
      assert.equal(nextBtn.disabled, false, `step ${guide.step} should have Next enabled`);
      nextBtn.click();
      await new Promise((r) => setTimeout(r, 0));
    }
    assert.equal(guide.active, false);
    assert.equal(completed, 1);
    assert.equal(readGuidance(localStorage, key, "full").status, "completed");
  } finally {
    guide.pause();
  }
});

test("startSequence openActions expand starter panel, open sidebars, and switch to demo project", async () => {
  memStorage.clear();
  saveGuidance(localStorage, guidanceKey("alice"), { status: "completed", step: 0 }, "full");

  // 1. starter: expands hidden + collapsed .start-panel and restores on close
  resetDom("workspace-view-host");
  const startPanel = new FakeElement("section");
  startPanel.setAttribute("class", "start-panel collapsed");
  startPanel.hidden = true;
  const setupCard = new FakeElement("div");
  setupCard.setAttribute("class", "start-card-setup");
  startPanel.appendChild(setupCard);
  docBody.appendChild(startPanel);

  const { ctx, calls } = makeCtx();
  const guide = mountGuidance(ctx);
  await guide.startSequence("project_setup");
  assert.equal(startPanel.hidden, false);
  assert.equal(startPanel.classList.contains("collapsed"), false);
  guide.pause();
  assert.equal(startPanel.hidden, true);
  assert.equal(startPanel.classList.contains("collapsed"), true);

  // 2. assistant: opens assistant sidebar and spotlights the actual workbench sidebar container
  resetDom("workspace-view-host");
  const wsHostA = docBody.querySelector(".workspace-view-host");
  wsHostA._rect = { top: 58, left: 320, right: 1260, bottom: 800, width: 940, height: 742 };
  const wbLeftA = new FakeElement("aside");
  wbLeftA.setAttribute("class", "wb-container left open");
  wbLeftA._rect = { top: 58, left: 44, right: 313, bottom: 776, width: 269, height: 718 };
  const asstView = new FakeElement("div");
  asstView.setAttribute("class", "wb-view");
  asstView.setAttribute("data-view", "assistant");
  asstView._rect = { top: 94, left: 44, right: 313, bottom: 776, width: 269, height: 682 };
  wbLeftA.appendChild(asstView);
  docBody.appendChild(wbLeftA);
  await guide.startSequence("assistant");
  assert.equal(calls.assistant, 1);
  assert.equal(docBody.querySelector(".guidance-spotlight").style.left, "44px");
  assert.equal(docBody.querySelector(".guidance-spotlight").style.width, "269px");
  assert.equal(docBody.querySelector(".guidance-spot-tag").style.left, "323px");
  guide.pause();

  // 3. sessions: opens session sidebar and spotlights the actual left sidebar (not .workspace-view-host)
  resetDom("workspace-view-host");
  const wsHostS = docBody.querySelector(".workspace-view-host");
  wsHostS._rect = { top: 58, left: 320, right: 1260, bottom: 800, width: 940, height: 742 };
  const wbLeftS = new FakeElement("aside");
  wbLeftS.setAttribute("class", "wb-container left open");
  wbLeftS._rect = { top: 58, left: 44, right: 313, bottom: 776, width: 269, height: 718 };
  const sessView = new FakeElement("div");
  sessView.setAttribute("class", "wb-view");
  sessView.setAttribute("data-view", "sessions");
  sessView._rect = { top: 94, left: 44, right: 313, bottom: 776, width: 269, height: 682 };
  wbLeftS.appendChild(sessView);
  docBody.appendChild(wbLeftS);
  await guide.startSequence("session");
  assert.equal(calls.sessions, 1);
  assert.equal(docBody.querySelector(".guidance-spotlight").style.left, "44px");
  assert.equal(docBody.querySelector(".guidance-spotlight").style.width, "269px");
  guide.pause();

  // 3b. right-docked assistant sidebar shifts coach card left to avoid overlap
  resetDom("workspace-view-host");
  const wbRight = new FakeElement("aside");
  wbRight.setAttribute("class", "wb-container right open");
  wbRight._rect = { top: 58, left: 926, right: 1280, bottom: 776, width: 354, height: 718 };
  const asstRight = new FakeElement("div");
  asstRight.setAttribute("class", "wb-view");
  asstRight.setAttribute("data-view", "assistant");
  asstRight._rect = { top: 94, left: 926, right: 1280, bottom: 776, width: 354, height: 682 };
  wbRight.appendChild(asstRight);
  docBody.appendChild(wbRight);
  await guide.startSequence("assistant");
  assert.equal(docBody.querySelector(".guidance-spotlight").style.left, "926px");
  assert.equal(docBody.querySelector(".guidance-spotlight").style.width, "348px");
  assert.equal(docBody.querySelector(".guidance-coach").style.right, "370px");
  guide.pause();

  // 4. demo_project: switches to demo project if not already on demo
  resetDom("tutorial-banner", "graph-host-inner", "workspace-view-host");
  await guide.startSequence("tutorial");
  assert.equal(calls.switched.length, 1);
  assert.equal(calls.switched[0].id, "ark-demo");
  guide.pause();

  // 5. fallback when sidebar openers are absent
  resetDom("workspace-view-host");
  const { ctx: noSidebarCtx, calls: noSidebarCalls } = makeCtx({
    openAssistantSidebar: undefined,
    openSessionSidebar: undefined,
  });
  const guide2 = mountGuidance(noSidebarCtx);
  await guide2.startSequence("assistant");
  assert.deepEqual(noSidebarCalls.workspaces, ["assistant"]);
  guide2.pause();
  await guide2.startSequence("session");
  assert.deepEqual(noSidebarCalls.workspaces, ["assistant", "execute"]);
  guide2.pause();

  // 6. unknown tour id is a safe no-op
  assert.equal(await guide2.startSequence("does_not_exist"), false);
  assert.equal(guide2.active, false);
});

test("missing target selector falls back to .workspace-view-host after 1s so Next never deadlocks", async () => {
  memStorage.clear();
  saveGuidance(localStorage, guidanceKey("alice"), { status: "completed", step: 0 }, "full");

  // Only .workspace-view-host exists; neither .needs-panel nor .sf-feed-shell is present.
  resetDom("workspace-view-host");
  const { ctx } = makeCtx();
  const guide = mountGuidance(ctx);

  const realNow = Date.now;
  let fakeNow = 10000;
  Date.now = () => fakeNow;
  try {
    await guide.startSequence("review_first");
    const nextBtn = docBody.querySelector("[data-tour-next]");
    assert.equal(nextBtn.disabled, true, "before 1s grace period, waits for target selector");

    // Advance virtual clock by 1s and wait for a tick interval (200ms).
    fakeNow += 1050;
    await new Promise((r) => setTimeout(r, 250));
    assert.equal(nextBtn.disabled, false, "after 1s grace period, falls back to .workspace-view-host");
  } finally {
    Date.now = realNow;
    guide.pause();
  }
});

test("main interactive tour restores closed left sidebar after leaving execute step", async () => {
  memStorage.clear();
  resetDom("start-panel", "sf-feed-shell", "needs-panel", "mobile-panel", "workspace-view-host");
  docBody.querySelector(".workspace-view-host").appendChild(new FakeElement("div"));
  let leftVisible = false;
  const { ctx } = makeCtx({
    navigateWorkspace(ws) {
      ctx.S.workspace = ws;
      ctx.S.tab = ws;
      if (ws === "execute") leftVisible = true;
    },
    isWorkbenchContainerVisible(name) {
      return name === "left" ? leftVisible : false;
    },
    setWorkbenchContainerVisible(name, vis) {
      if (name === "left") leftVisible = Boolean(vis);
    },
  });
  const guide = mountGuidance(ctx);
  try {
    await guide.start({ restart: true });
    for (let i = 0; i < 10 && guide.active; i++) {
      const nextBtn = docBody.querySelector("[data-tour-next]");
      nextBtn.click();
      await new Promise((r) => setTimeout(r, 0));
    }
    assert.equal(guide.active, false);
    assert.equal(leftVisible, false, "left sidebar must return to closed after main tour leaves execute");
  } finally {
    guide.pause();
  }
});
