// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0963: browser password-manager autofill on hidden
// Settings tab panes or closed <details> must not poison Settings dirty state
// or trigger confirmLeaveDirtySettings when finishing the Spotlight Tour.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

class FakeClassList {
  constructor(el) {
    this.el = el;
    this.set = new Set();
  }
  add(...names) { for (const n of names) if (n) this.set.add(n); }
  remove(...names) { for (const n of names) this.set.delete(n); }
  contains(name) { return this.set.has(name); }
  toggle(name, force) {
    const next = force === undefined ? !this.set.has(name) : Boolean(force);
    if (next) this.set.add(name);
    else this.set.delete(name);
    return next;
  }
  get value() { return [...this.set].join(" "); }
  set value(str) {
    this.set = new Set(String(str || "").split(/\s+/).filter(Boolean));
  }
}

class FakeNode {
  constructor(nodeType) {
    this.nodeType = nodeType;
    this.parentElement = null;
    this.childNodes = [];
  }
}

class FakeTextNode extends FakeNode {
  constructor(text) {
    super(3);
    this.textContent = String(text ?? "");
  }
}

class FakeElement extends FakeNode {
  constructor(tagName) {
    super(1);
    this.tagName = String(tagName || "div").toUpperCase();
    this.children = [];
    this.attributes = new Map();
    this.dataset = {};
    this.style = { setProperty: () => {}, removeProperty: () => {} };
    this.classList = new FakeClassList(this);
    this.listeners = new Map();
    this.hidden = false;
    this.disabled = false;
    this.checked = false;
    this.open = false;
    this.value = "";
    this.placeholder = "";
    this.autofillPseudo = null;
    this.isConnected = true;
  }
  get ownerDocument() { return documentShim; }
  get className() { return this.classList.value; }
  set className(val) { this.classList.value = val; }
  setAttribute(name, value) {
    const next = String(value);
    this.attributes.set(name, next);
    if (name === "class") this.className = next;
    if (name === "hidden") this.hidden = true;
    if (name.startsWith("data-")) {
      const key = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[key] = next;
    }
  }
  getAttribute(name) { return this.attributes.has(name) ? this.attributes.get(name) : null; }
  hasAttribute(name) { return this.attributes.has(name); }
  removeAttribute(name) {
    this.attributes.delete(name);
    if (name === "hidden") this.hidden = false;
  }
  appendChild(node) {
    if (!node) return node;
    node.parentElement = this;
    this.childNodes.push(node);
    if (node.nodeType === 1) this.children.push(node);
    return node;
  }
  append(...nodes) {
    for (const node of nodes) {
      if (node == null || node === false) continue;
      if (typeof node === "string" || typeof node === "number") this.appendChild(new FakeTextNode(node));
      else this.appendChild(node);
    }
  }
  replaceChildren(...nodes) {
    this.childNodes = [];
    this.children = [];
    this.append(...nodes);
  }
  remove() {
    if (!this.parentElement) return;
    this.parentElement.childNodes = this.parentElement.childNodes.filter((n) => n !== this);
    this.parentElement.children = this.parentElement.children.filter((n) => n !== this);
    this.parentElement = null;
  }
  contains(node) {
    if (node === this) return true;
    return this.children.some((c) => c.contains?.(node));
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  removeEventListener(type, fn) {
    this.listeners.set(type, (this.listeners.get(type) || []).filter((f) => f !== fn));
  }
  dispatchEvent(event) {
    const evt = {
      type: event.type,
      bubbles: Boolean(event.bubbles),
      target: event.target || this,
      currentTarget: this,
    };
    let cur = this;
    while (cur) {
      evt.currentTarget = cur;
      const prop = cur[`on${evt.type}`];
      if (typeof prop === "function") prop(evt);
      for (const fn of [...(cur.listeners.get(evt.type) || [])]) fn(evt);
      if (!evt.bubbles) break;
      cur = cur.parentElement;
    }
    return true;
  }
  focus() { documentShim.activeElement = this; }
  get textContent() { return this.childNodes.map((n) => n.textContent).join(""); }
  set textContent(val) {
    this.childNodes = [];
    this.children = [];
    if (val !== "" && val != null) this.appendChild(new FakeTextNode(val));
  }
  matches(selector) {
    return String(selector).split(",").map((s) => s.trim()).filter(Boolean).some((part) => {
      if (part === ":-webkit-autofill") return this.autofillPseudo === "webkit";
      if (part === ":autofill") return this.autofillPseudo === "std" || this.autofillPseudo === "webkit";
      let rest = part;
      const attrRe = /\[([^\]=]+)(?:="([^"]*)")?\]/g;
      let m;
      while ((m = attrRe.exec(rest))) {
        const [, attr, expected] = m;
        if (attr === "hidden") {
          if (!this.hidden && !this.hasAttribute("hidden")) return false;
        } else {
          const actual = this.getAttribute(attr);
          if (expected === undefined ? actual === null : actual !== expected) return false;
        }
      }
      rest = rest.replace(attrRe, "");
      const classes = [...rest.matchAll(/\.([a-zA-Z0-9_-]+)/g)].map((x) => x[1]);
      const tag = rest.replace(/\.[a-zA-Z0-9_-]+/g, "").trim();
      if (tag && this.tagName !== tag.toUpperCase()) return false;
      return classes.every((c) => this.classList.contains(c));
    });
  }
  closest(selector) {
    for (let cur = this; cur; cur = cur.parentElement) {
      if (cur.matches(selector)) return cur;
    }
    return null;
  }
  querySelectorAll(selector) {
    const out = [];
    const walk = (el) => {
      for (const child of el.children) {
        if (child.matches(selector)) out.push(child);
        walk(child);
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
}

const bodyEl = new FakeElement("body");
const documentShim = {
  body: bodyEl,
  baseURI: "http://localhost/",
  documentElement: new FakeElement("html"),
  activeElement: bodyEl,
  createElement: (tag) => new FakeElement(tag),
  createElementNS: (_ns, tag) => new FakeElement(tag),
  createTextNode: (text) => new FakeTextNode(text),
  addEventListener: () => {},
  removeEventListener: () => {},
  dispatchEvent: () => true,
  querySelector: () => null,
  querySelectorAll: () => [],
  getElementById: () => null,
};

globalThis.Node = FakeNode;
globalThis.document = documentShim;
globalThis.location = { href: "http://localhost/", search: "", hash: "", pathname: "/", origin: "http://localhost", hostname: "localhost" };
globalThis.localStorage = { getItem: () => null, setItem: () => {}, removeItem: () => {} };
globalThis.window = {
  document: documentShim,
  location: globalThis.location,
  addEventListener: () => {},
  removeEventListener: () => {},
  dispatchEvent: () => true,
  matchMedia: () => ({ matches: false, addEventListener: () => {} }),
};
globalThis.getComputedStyle = () => ({ getPropertyValue: () => "" });
globalThis.addEventListener = () => {};
globalThis.removeEventListener = () => {};
globalThis.dispatchEvent = () => true;
globalThis.requestAnimationFrame = (fn) => setTimeout(fn, 0);
globalThis.CustomEvent = class CustomEvent { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } };
globalThis.Event = class FakeEvent { constructor(type, init = {}) { this.type = type; this.bubbles = Boolean(init.bubbles); } };

const { createSettingsKeep, isHiddenOrAutofillEvent } = await import("../../ark_studio/web/js/settings-keep.js");
const { api } = await import("../../ark_studio/web/js/api.js");
const { S } = await import("../../ark_studio/web/js/state.js");
const { renderProfilePanels } = await import("../../ark_studio/web/js/profile.js");
const { mobileTunnelPanel } = await import("../../ark_studio/web/js/views/mobile-tunnel-panel.js");

const flushMicrotasks = () => new Promise((resolve) => setImmediate(resolve));

function createSettingsDirtyHarness() {
  const dirtyMap = new Map();
  const hasAnyDirty = () => [...dirtyMap.values()].some(Boolean);
  const confirmed = [];
  const keep = createSettingsKeep({
    page: () => ({ mounted: () => true, dirty: hasAnyDirty }),
    confirm: async (kind) => { confirmed.push(kind); return false; },
  });
  return {
    dirtyMap,
    confirmed,
    hasAnyDirty,
    setDirty: (id, value = true) => dirtyMap.set(id, Boolean(value)),
    confirmLeaveDirtySettings: (onConfirmed) => keep.guard(onConfirmed),
  };
}

test("T-0963: autofill on hidden passwordPanel & profilePanel keeps dirty=false and never triggers confirmLeaveDirtySettings", async () => {
  const prevMe = api.me;
  const prevSession = S.session;
  S.session = { authenticated: true, local: false, user: "alice" };
  api.me = async () => ({
    profile: {
      username: "alice",
      display_name: "Alice",
      bio: "Bio",
      email: "alice@example.com",
      prefs: { lang: "en" },
      avatar: { kind: "initials", color: "#4f46e5" },
    },
    options: { palette: ["#4f46e5", "#10b981"] },
  });
  try {
    const harness = createSettingsDirtyHarness();
    const [profilePanel, passwordPanel] = renderProfilePanels(
      { S, toast: () => {}, renderTopbar: () => {} },
      { onPasswordDirtyChange: (dirty) => harness.setDirty("password", dirty) },
    );

    // Mount inside a hidden Settings tab pane (user is currently on Settings › Mobile).
    const hiddenPane = document.createElement("div");
    hiddenPane.className = "settings-tab-pane hidden";
    hiddenPane.append(profilePanel, passwordPanel);

    // Wire the exact same trackDirty guard used by settings.js.
    const markProfile = (event) => {
      if (event.target?.closest?.("[data-no-dirty]")) return;
      if (event.target?.disabled) return;
      if (isHiddenOrAutofillEvent(event, profilePanel)) return;
      harness.setDirty("profile", profilePanel.arkIsDirty());
    };
    profilePanel.addEventListener("input", markProfile);
    profilePanel.addEventListener("change", markProfile);

    // Before api.me() resolves, arkIsDirty must stay false.
    assert.equal(profilePanel.arkIsDirty(), false);
    await flushMicrotasks();

    // Browser password manager silently autofills current-password & email while tab is hidden.
    documentShim.activeElement = bodyEl;
    const currentPw = passwordPanel.querySelector('[data-password-field="current"]');
    const newPw = passwordPanel.querySelector('[data-password-field="new"]');
    const emailInput = profilePanel.querySelector('[data-profile-field="email"]');
    const nameInput = profilePanel.querySelector('[data-profile-field="display_name"]');
    assert.ok(currentPw && newPw && emailInput && nameInput);

    currentPw.value = "saved-browser-password";
    currentPw.autofillPseudo = "webkit";
    currentPw.dispatchEvent(new Event("input", { bubbles: true }));

    newPw.value = "autofill-next";
    newPw.autofillPseudo = "std";
    newPw.dispatchEvent(new Event("input", { bubbles: true }));

    emailInput.value = "autofilled@example.com";
    emailInput.autofillPseudo = "webkit";
    emailInput.dispatchEvent(new Event("input", { bubbles: true }));

    nameInput.value = "Autofilled Name";
    nameInput.dispatchEvent(new Event("input", { bubbles: true }));

    assert.equal(harness.hasAnyDirty(), false, "hidden autofill must leave Settings dirty=false");
    let leftCleanly = false;
    const blocked = harness.confirmLeaveDirtySettings(() => { leftCleanly = true; });
    assert.equal(blocked, false, "tour exit must NOT trigger confirmLeaveDirtySettings");
    assert.equal(harness.confirmed.length, 0);
    assert.equal(leftCleanly, false);

    // Even when Profile tab becomes visible, unfocused browser autofill on password input stays clean.
    hiddenPane.classList.remove("hidden");
    currentPw.value = "browser-silent-autofill";
    currentPw.autofillPseudo = "webkit";
    documentShim.activeElement = bodyEl;
    currentPw.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), false, "unfocused :-webkit-autofill on visible password panel must stay clean");
  } finally {
    api.me = prevMe;
    S.session = prevSession;
  }
});

test("T-0963: genuine user edits in visible profilePanel & passwordPanel mark dirty=true and revert to dirty=false", async () => {
  const prevMe = api.me;
  const prevSession = S.session;
  S.session = { authenticated: true, local: false, user: "alice" };
  api.me = async () => ({
    profile: {
      username: "alice",
      display_name: "Alice",
      bio: "Bio",
      email: "alice@example.com",
      prefs: { lang: "en" },
      avatar: { kind: "initials", color: "#4f46e5" },
    },
    options: { palette: ["#4f46e5", "#10b981"] },
  });
  try {
    const harness = createSettingsDirtyHarness();
    const [profilePanel, passwordPanel] = renderProfilePanels(
      { S, toast: () => {}, renderTopbar: () => {} },
      { onPasswordDirtyChange: (dirty) => harness.setDirty("password", dirty) },
    );
    const visiblePane = document.createElement("div");
    visiblePane.className = "settings-tab-pane";
    visiblePane.append(profilePanel, passwordPanel);

    const markProfile = (event) => {
      if (isHiddenOrAutofillEvent(event, profilePanel)) return;
      harness.setDirty("profile", profilePanel.arkIsDirty());
    };
    profilePanel.addEventListener("input", markProfile);
    profilePanel.addEventListener("change", markProfile);
    profilePanel.querySelector(".profile-avatar-controls")?.addEventListener("click", (event) => {
      if (isHiddenOrAutofillEvent(event, profilePanel)) return;
      if (event.target.closest(".profile-swatches button, button")) harness.setDirty("profile", profilePanel.arkIsDirty());
    });

    await flushMicrotasks();

    // Genuine edit on profile name marks dirty=true; reverting restores dirty=false.
    const nameInput = profilePanel.querySelector('[data-profile-field="display_name"]');
    nameInput.focus();
    nameInput.value = "Alice Updated";
    nameInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), true);
    assert.equal(harness.confirmLeaveDirtySettings(() => {}), true);
    assert.equal(harness.confirmed.length, 1);

    nameInput.value = "Alice";
    nameInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), false, "reverting profile display_name must restore dirty=false");

    // Genuine swatch change marks dirty=true; clicking saved color back restores dirty=false.
    const swatches = profilePanel.querySelectorAll(".profile-swatch");
    assert.equal(swatches.length, 2);
    swatches[1].dispatchEvent(new Event("click", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), true);
    swatches[0].dispatchEvent(new Event("click", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), false);

    // Genuine edit on visible passwordPanel marks dirty=true; clearing restores dirty=false.
    const currentPw = passwordPanel.querySelector('[data-password-field="current"]');
    currentPw.focus();
    currentPw.value = "typed-by-user";
    currentPw.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), true);

    currentPw.value = "";
    currentPw.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(harness.hasAnyDirty(), false, "clearing password fields must restore dirty=false");
  } finally {
    api.me = prevMe;
    S.session = prevSession;
  }
});

test("T-0963: mobileTunnelPanel ignores autofill inside closed <details> and tracks genuine edits when open", async () => {
  const prevTunnel = api.mobileTunnel;
  const prevPending = api.pendingClaims;
  api.mobileTunnel = async () => ({
    available: true,
    enabled: false,
    mode: "quick",
    hostname: "ark.example.com",
    cloudflared: { custom: "" },
    token_set: false,
  });
  api.pendingClaims = async () => ({ pending: [] });
  try {
    const harness = createSettingsDirtyHarness();
    const panel = mobileTunnelPanel(
      { toast: () => {} },
      {
        isActive: () => true,
        onDirtyChange: (dirty) => harness.setDirty("mobileTunnel.advanced", dirty),
      },
    );
    const tabPane = document.createElement("div");
    tabPane.className = "settings-tab-pane";
    tabPane.appendChild(panel.el);

    await panel.refresh();
    const advanced = panel.el.querySelector("details.tunnel-advanced");
    const inputs = advanced.querySelectorAll("input");
    const hostInput = inputs[0];
    const tokenInput = inputs[1];
    assert.ok(advanced && hostInput && tokenInput);
    assert.equal(advanced.open, false);

    // Simulated browser autofill while <details class="tunnel-advanced"> is closed -> dirty stays false.
    documentShim.activeElement = bodyEl;
    tokenInput.value = "autofilled-secret-token";
    tokenInput.autofillPseudo = "webkit";
    tokenInput.dispatchEvent(new Event("input", { bubbles: true }));
    hostInput.value = "autofilled.host";
    hostInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(panel.isDirty(), false);
    assert.equal(harness.hasAnyDirty(), false);
    assert.equal(harness.confirmLeaveDirtySettings(() => {}), false);

    // Open <details>, clear autofill simulation, perform genuine edit -> dirty=true; revert -> dirty=false.
    advanced.open = true;
    tokenInput.value = "";
    tokenInput.autofillPseudo = null;
    hostInput.value = "ark.example.com";

    hostInput.focus();
    hostInput.value = "custom.ark.example.com";
    hostInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(panel.isDirty(), true);
    assert.equal(harness.hasAnyDirty(), true);

    hostInput.value = "ark.example.com";
    hostInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(panel.isDirty(), false);
    assert.equal(harness.hasAnyDirty(), false);

    // Genuine token input when open -> dirty=true; clearing restores dirty=false.
    tokenInput.focus();
    tokenInput.value = "real-token";
    tokenInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(panel.isDirty(), true);
    assert.equal(harness.hasAnyDirty(), true);

    tokenInput.value = "";
    tokenInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(panel.isDirty(), false);
    assert.equal(harness.hasAnyDirty(), false);

    // If tab pane is hidden again even with open <details>, autofill is still ignored.
    tabPane.classList.add("hidden");
    tokenInput.value = "hidden-pane-autofill";
    tokenInput.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(panel.isDirty(), false);
    assert.equal(harness.hasAnyDirty(), false);
  } finally {
    api.mobileTunnel = prevTunnel;
    api.pendingClaims = prevPending;
  }
});

test("T-0963: settings.js, profile.js, and mobile-tunnel-panel.js wire isHiddenOrAutofillEvent and Mobile tab adds no dirty source", () => {
  const web = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");
  const settingsSrc = web("js/views/settings.js");
  const profileSrc = web("js/profile.js");
  const tunnelSrc = web("js/views/mobile-tunnel-panel.js");

  assert.match(settingsSrc, /import\s+\{\s*isHiddenOrAutofillEvent\s*\}\s+from\s+"\.\.\/settings-keep\.js"/);
  assert.match(settingsSrc, /if\s*\(isHiddenOrAutofillEvent\(event,\s*root\)\)\s*return;/);
  assert.match(settingsSrc, /profileCard\.arkIsDirty/);
  assert.match(profileSrc, /isHiddenOrAutofillEvent/);
  assert.match(profileSrc, /profilePanel\.arkIsDirty\s*=/);
  assert.match(tunnelSrc, /if\s*\(event\s*&&\s*isHiddenOrAutofillEvent\(event,\s*advanced\)\)\s*return;/);

  // Confirm Mobile tab section registers no dirty tracker on permissionSelect/sessionSelect/expirySelect/maybeAutoPair.
  const mobileStart = settingsSrc.indexOf("// ------------------------------------------------------ mobile / pair phone");
  const mobileEnd = settingsSrc.indexOf("// ------------------------------------------------------------ editor", mobileStart);
  assert.ok(mobileStart > 0 && mobileEnd > mobileStart);
  const mobileBody = settingsSrc.slice(mobileStart, mobileEnd);
  assert.doesNotMatch(mobileBody, /trackDirty\(|registerSave\(|setDirty\(/);
});
