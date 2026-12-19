// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";

const ROOT = path.resolve(import.meta.dirname, "../..");
const WEB = path.join(ROOT, "ark_studio/web");

test("T-0373: Assistant page prompt groups have EN/ZH i18n parity and cover all core capabilities", async () => {
  const { ZH: zh } = await import(path.join(WEB, "js/i18n-zh.js"));
  const { EN: en } = await import(path.join(WEB, "js/i18n-en.js"));
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");

  const expectedGroups = [
    "chat.prompt_group.guide",
    "chat.prompt_group.progress",
    "chat.prompt_group.sessions",
    "chat.prompt_group.locate",
    "chat.prompt_group.graph",
  ];
  const expectedPrompts = [
    "chat.prompt.guide_mode",
    "chat.prompt.guide_mobile",
    "chat.prompt.progress_next",
    "chat.prompt.progress_pending",
    "chat.prompt.sessions_health",
    "chat.prompt.sessions_handoff",
    "chat.prompt.locate_tokens",
    "chat.prompt.locate_prefs",
    "chat.prompt.graph_search",
    "chat.prompt.graph_dispatch",
  ];
  const expectedUI = [
    "chat.prompt_send_now",
    "chat.prompt_fill_hint",
  ];

  for (const key of [...expectedGroups, ...expectedPrompts, ...expectedUI]) {
    assert.equal(typeof zh[key], "string", `missing zh key ${key}`);
    assert.ok(zh[key].trim().length > 0, `empty zh key ${key}`);
    assert.equal(typeof en[key], "string", `missing en key ${key}`);
    assert.ok(en[key].trim().length > 0, `empty en key ${key}`);
    assert.ok(chatSrc.includes(`"${key}"`), `chat.js does not reference ${key}`);
  }
});

test("T-0373: Assistant page locks viewport (no main scrollbar), uses Sessions aesthetic, and has no bare hex/blur", () => {
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");
  const cssSrc = fs.readFileSync(path.join(WEB, "css/app.css"), "utf8");

  // chat.js mounts and cleans up chat-page class on host and keeps right-rail Try visible.
  assert.ok(chatSrc.includes('host.classList.add("chat-page")'));
  assert.ok(chatSrc.includes('host.classList.remove("chat-page")'));
  assert.ok(!chatSrc.includes("sideSuggest.hidden = !messages.length"), "right-rail Try prompts should stay visible when empty");
  assert.ok(chatSrc.includes("chat-prompt-go"), "right-rail prompts should include direct-send action");
  assert.ok(chatSrc.includes("chat-main-head"), "compact Sessions-style main header required");
  assert.ok(chatSrc.includes("chat-composer-dock"), "centered Sessions-style composer dock required");
  assert.ok(chatSrc.includes('panel chat-side-card chat-side-suggest'), "Try prompts must sit in its own dedicated panel card");
  assert.ok(!chatSrc.includes("chat-composer-modern"), "legacy border-top chat-composer-modern class must not be used");

  // CSS locks viewport for body[data-tab="chat"] and forbids bare hex / backdrop-filter blur in chat section.
  assert.ok(cssSrc.includes('body[data-tab="chat"]{overflow:hidden}'));
  assert.ok(cssSrc.includes('body[data-tab="chat"] .content,body.wb-on[data-tab="chat"] .content'));
  assert.ok(cssSrc.includes(".chat-composer-modern{border-top:0;"), "chat-composer-modern must not draw a border-top line");
  assert.ok(cssSrc.includes(".chat-composer .ai-composer{border:1px solid var(--line);border-radius:24px;"), "composer must match Sessions 24px rounded elevated box");
  assert.ok(cssSrc.includes(".page.chat-shell{flex:1;min-height:0;height:100%;width:100%;max-width:none;margin:0;"), "chat-shell must span 100% width with margin:0 so flex column never shrink-wraps during streaming");
  assert.ok(cssSrc.includes(".chat-thread-panel{min-width:0;min-height:0;height:100%;background:transparent;border:0;border-radius:0;"), "main Assistant pane must be borderless like Sessions");
  assert.ok(cssSrc.includes(".chat-main{display:grid;grid-template-columns:minmax(0,1fr) 320px;"), "main Assistant grid must keep fixed right rail width to prevent streaming width shift");
  assert.ok(cssSrc.includes(".chat-thread{flex:1;min-height:0;overflow-y:auto;overflow-x:hidden;padding:22px 20px 20px;scroll-behavior:auto;overflow-anchor:none;scrollbar-gutter:stable}"), "chat thread must reserve scrollbar gutter");
  assert.ok(cssSrc.includes(".chat-column{width:100%;max-width:none;margin:0;"), "chat column must be full-width and stable during streaming");
  assert.ok(cssSrc.includes(".chat-composer-dock{width:100%;max-width:none;margin:0}"), "chat composer dock must match full-width chat column");
  assert.ok(cssSrc.includes(".chat-composer .ai-composer-send.is-stop{background:var(--ink);border:0;color:var(--lane)}"), "main stop button must use solid ink circle + lane square like Sessions");
  assert.ok(cssSrc.includes(".chat-composer .ai-composer-send.is-stop .icon path{fill:currentColor}"), "main stop icon must render a solid filled square");
  assert.ok(cssSrc.includes(".assistant-composer .ai-composer-send.is-stop .icon path{fill:currentColor}"), "sidebar stop icon must render a solid filled square");
  assert.ok(cssSrc.includes(".assistant-composer{padding:4px 12px 12px;border-top:0;"), "sidebar assistant composer must have no top divider line");
  assert.ok(cssSrc.includes(".page.chat-shell,.assistant-dock{--chat-bubble:"), "sidebar assistant dock must define --chat-bubble token for user bubbles");
  const start = cssSrc.indexOf("/* Chat: project-scoped assistant harness");
  const end = cssSrc.indexOf("@media(max-width:1500px)", start);
  assert.ok(start > 0 && end > start, "chat CSS section found");
  const chatCss = cssSrc.slice(start, end);
  assert.ok(!/#[0-9a-fA-F]{3,8}\b/.test(chatCss), "chat CSS must not contain bare hex colors");
  assert.ok(!/backdrop-filter\s*:\s*blur/i.test(chatCss), "chat CSS must not use backdrop-filter: blur");
});

test("T-0397: Assistant composer, dock, full chat page, and API wire Stop and mid-turn Steer with EN/ZH parity", async () => {
  const { ZH: zh } = await import(path.join(WEB, "js/i18n-zh.js"));
  const { EN: en } = await import(path.join(WEB, "js/i18n-en.js"));
  const keys = [
    "chat.stop",
    "chat.stopping",
    "chat.stopped",
    "chat.steer_placeholder",
    "chat.steer_send",
    "chat.steer_badge",
    "chat.steer_applied",
  ];
  for (const k of keys) {
    assert.equal(typeof zh[k], "string", `missing zh ${k}`);
    assert.ok(zh[k].trim().length > 0, `empty zh ${k}`);
    assert.equal(typeof en[k], "string", `missing en ${k}`);
    assert.ok(en[k].trim().length > 0, `empty en ${k}`);
  }

  const apiSrc = fs.readFileSync(path.join(WEB, "js/api.js"), "utf8");
  assert.match(apiSrc, /chatStop:\s*\(streamId\s*=\s*""\)/);
  assert.match(apiSrc, /chatSteer:\s*\(message,\s*streamId\s*=\s*"",\s*extra\s*=\s*\{\}\)/);
  assert.match(apiSrc, /chatAttachStream:/);

  const composerSrc = fs.readFileSync(path.join(WEB, "js/assistant-composer.js"), "utf8");
  assert.ok(composerSrc.includes("onStop = null"), "composer accepts onStop");
  assert.ok(composerSrc.includes("onSteer = null"), "composer accepts onSteer");
  assert.ok(composerSrc.includes("is-stop"), "composer morphs send button into stop button when idle input during busy");
  assert.ok(!composerSrc.includes("ai-composer-stop"), "composer uses single morphed action button instead of a second stop button");
  assert.ok(composerSrc.includes("allowDropOrPaste"), "composer allows attaching images/files while steering");
  assert.ok(composerSrc.includes("setStopping"), "composer exposes setStopping");

  const storeSrc = fs.readFileSync(path.join(WEB, "js/assistant-store.js"), "utf8");
  assert.ok(storeSrc.includes('event.type === "stream_start"'), "assistant-store tracks stream_start");
  assert.ok(storeSrc.includes("api.chatStop("), "assistant-store calls api.chatStop");
  assert.ok(storeSrc.includes("api.chatSteer("), "assistant-store calls api.chatSteer with attachments");
  assert.ok(storeSrc.includes("api.chatAttachStream("), "assistant-store re-attaches detached runs");
  assert.ok(storeSrc.includes("event.interrupted"), "assistant-store handles clean interrupted completion");

  for (const rel of ["js/session-dock.js", "js/views/chat.js"]) {
    const src = fs.readFileSync(path.join(WEB, rel), "utf8");
    assert.ok(src.includes("subscribeAssistantStore"), `${rel} subscribes to unified assistant-store`);
    assert.ok(src.includes("renderAssistantMessage"), `${rel} uses shared message renderer for consistent style`);
    assert.ok(src.includes("openSettingsAt"), `${rel} navigates settings directly to Assistant API`);
  }

  const simpleHomeSrc = fs.readFileSync(path.join(WEB, "js/views/simple-home.js"), "utf8");
  assert.ok(simpleHomeSrc.includes("ephemeral: true"), "AI Search marks stream ephemeral so it does not pollute Assistant session");

  const respSrc = fs.readFileSync(path.join(WEB, "js/assistant-response.js"), "utf8");
  assert.ok(respSrc.includes('t("chat.stopped")'), "assistant-response renders stopped status cleanly");
  assert.ok(respSrc.includes("steer_applied"), "assistant-response handles steer_applied status");
});

test("Assistant composer imports clear and morphs send/stop/steer without ReferenceError", async () => {
  class MockEl {
    constructor(tag) {
      this.tagName = String(tag).toUpperCase();
      this.children = [];
      this.attrs = {};
      this.style = {};
      this.value = "";
      this.scrollHeight = 32;
      this.disabled = false;
      this._classes = new Set();
      this.classList = {
        add: (...cs) => cs.forEach((c) => this._classes.add(c)),
        remove: (...cs) => cs.forEach((c) => this._classes.delete(c)),
        toggle: (c, force) => (force === undefined ? (this._classes.has(c) ? this._classes.delete(c) : this._classes.add(c)) : (force ? this._classes.add(c) : this._classes.delete(c))),
        contains: (c) => this._classes.has(c),
      };
      this.listeners = new Map();
    }
    appendChild(child) { this.children.push(child); return child; }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return this.attrs[k] ?? null; }
    addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, []); this.listeners.get(type).push(fn); }
    focus() {}
  }

  const context = vm.createContext({ console, Event: class { constructor(type) { this.type = type; } } });
  const dom = new vm.SyntheticModule(["h", "clear"], function () {
    this.setExport("h", (tag, props, ...children) => {
      const el = new MockEl(tag);
      for (const [k, v] of Object.entries(props || {})) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") String(v).split(/\s+/).filter(Boolean).forEach((c) => el.classList.add(c));
        else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
        else el.setAttribute(k, v);
      }
      for (const child of children.flat(Infinity)) {
        if (child !== null && child !== undefined && child !== false) el.appendChild(child);
      }
      return el;
    });
    this.setExport("clear", (el) => { el.children = []; });
  }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () {
    this.setExport("icon", (name) => { const el = new MockEl("svg"); el.setAttribute("data-icon", name); return el; });
  }, { context });
  const i18n = new vm.SyntheticModule(["t"], function () {
    this.setExport("t", (key) => key);
  }, { context });

  const imeGuard = new vm.SourceTextModule(fs.readFileSync(path.join(WEB, "js/ime-guard.js"), "utf8"), { context });
  const mod = new vm.SourceTextModule(fs.readFileSync(path.join(WEB, "js/assistant-composer.js"), "utf8"), { context });
  const mods = { "./dom.js": dom, "./icons.js": icons, "./i18n.js": i18n, "./ime-guard.js": imeGuard };
  await mod.link((spec) => mods[spec]);
  await mod.evaluate();

  const ui = mod.namespace.createAssistantComposer({
    placeholder: "chat.placeholder",
    onSubmit() {},
    onStop() {},
    onSteer() {},
  });

  // Initial idle state: send icon
  assert.equal(ui.send.children[0].getAttribute("data-icon"), "send");
  // Busy + empty input: morphs to stop icon (calls clear(send))
  ui.setBusy(true);
  assert.equal(ui.send.children[0].getAttribute("data-icon"), "stop");
  assert.ok(ui.send.classList.contains("is-stop"));
  // Busy + text input: morphs to steer (send icon)
  ui.input.value = "steer message";
  ui.resize();
  assert.equal(ui.send.children[0].getAttribute("data-icon"), "send");
  assert.ok(ui.send.classList.contains("is-steer"));
  // Busy + cleared text: morphs back to stop
  ui.input.value = "";
  ui.resize();
  assert.equal(ui.send.children[0].getAttribute("data-icon"), "stop");
  // Idle again: morphs back to send
  ui.setBusy(false);
  assert.equal(ui.send.children[0].getAttribute("data-icon"), "send");
  assert.ok(!ui.send.classList.contains("is-stop"));
});

test("createAssistantResponse isolates message state so two mounted views never duplicate streaming chunks", async () => {
  class MockEl {
    constructor(tag) {
      this.tagName = String(tag).toUpperCase();
      this.children = [];
      this.attrs = {};
      this.dataset = {};
      this.style = {};
      this.textContent = "";
      this.hidden = false;
      this.scrollHeight = 0;
      this.scrollTop = 0;
      this.clientHeight = 100;
      this._classes = new Set();
      this.classList = {
        add: (...cs) => cs.forEach((c) => this._classes.add(c)),
        remove: (...cs) => cs.forEach((c) => this._classes.delete(c)),
        toggle: (c, force) => (force === undefined ? (this._classes.has(c) ? this._classes.delete(c) : this._classes.add(c)) : (force ? this._classes.add(c) : this._classes.delete(c))),
      };
      this.listeners = new Map();
    }
    appendChild(child) { this.children.push(child); return child; }
    replaceChildren(...items) { this.children = items; }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, []); this.listeners.get(type).push(fn); }
    querySelectorAll() { return []; }
  }

  const rafQueue = [];
  const context = vm.createContext({
    console,
    document: {
      createTextNode: (text) => ({ nodeType: 3, nodeValue: String(text) }),
      createTreeWalker: () => ({ nextNode: () => false }),
      createDocumentFragment: () => new MockEl("fragment"),
    },
    NodeFilter: { SHOW_TEXT: 4, FILTER_ACCEPT: 1, FILTER_REJECT: 2 },
    requestAnimationFrame: (fn) => { rafQueue.push(fn); },
  });

  const dom = new vm.SyntheticModule(["h", "richText", "unitReference", "copyText"], function () {
    this.setExport("h", (tag, props, ...children) => {
      const el = new MockEl(tag);
      for (const [k, v] of Object.entries(props || {})) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") String(v).split(/\s+/).filter(Boolean).forEach((c) => el.classList.add(c));
        else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
        else el.setAttribute(k, v);
      }
      for (const child of children.flat(Infinity)) {
        if (child !== null && child !== undefined && child !== false) el.appendChild(child);
      }
      return el;
    });
    this.setExport("richText", (text) => {
      const el = new MockEl("div");
      el.textContent = String(text || "");
      return el;
    });
    this.setExport("unitReference", (ref) => { const el = new MockEl("a"); el.textContent = ref; return el; });
    this.setExport("copyText", () => {});
  }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () {
    this.setExport("icon", (name) => { const el = new MockEl("svg"); el.setAttribute("data-icon", name); return el; });
  }, { context });
  const i18n = new vm.SyntheticModule(["t"], function () { this.setExport("t", (key) => key); }, { context });
  const stateMod = new vm.SyntheticModule(["S"], function () { this.setExport("S", { projects: [], project: null }); }, { context });
  const scopeMod = new vm.SyntheticModule(["crossRefLabel", "toolProjectName", "toolUnitRef"], function () {
    this.setExport("crossRefLabel", () => "");
    this.setExport("toolProjectName", () => "");
    this.setExport("toolUnitRef", () => "");
  }, { context });
  const uiLocMod = new vm.SyntheticModule(["isValidUiAction", "renderUiActionChips"], function () {
    this.setExport("isValidUiAction", () => false);
    this.setExport("renderUiActionChips", () => null);
  }, { context });
  const proposalsMod = new vm.SyntheticModule([
    "isValidActionProposal", "normalizeActionProposal", "upsertActionProposal", "renderActionProposalCards",
  ], function () {
    this.setExport("isValidActionProposal", () => false);
    this.setExport("normalizeActionProposal", () => null);
    this.setExport("upsertActionProposal", (list) => list);
    this.setExport("renderActionProposalCards", () => null);
  }, { context });

  const mod = new vm.SourceTextModule(fs.readFileSync(path.join(WEB, "js/assistant-response.js"), "utf8"), { context });
  const mods = {
    "./dom.js": dom,
    "./icons.js": icons,
    "./i18n.js": i18n,
    "./state.js": stateMod,
    "./assistant-scope-model.js": scopeMod,
    "./ui-locator.js": uiLocMod,
    "./assistant-proposals.js": proposalsMod,
  };
  await mod.link((spec) => mods[spec]);
  await mod.evaluate();

  const sharedPending = { role: "assistant", content: "", meta: {} };
  const mainView = mod.namespace.createAssistantResponse(sharedPending, { live: true });
  const dockView = mod.namespace.createAssistantResponse(sharedPending, { live: true });

  const chunks = ["**结论：**", "整体健康，", "\n| 会话 | 状态 |\n|---|---|\n| s_1 | ok |"];
  for (const text of chunks) {
    mainView.push({ type: "content", text });
    dockView.push({ type: "content", text });
  }
  while (rafQueue.length) rafQueue.shift()();

  const want = chunks.join("");
  // Shared object must remain unmutated.
  assert.equal(sharedPending.content, "");
  // Both views must render the exact text once (never doubled).
  const mainAnswer = mainView.el.children[3].children[0].textContent;
  const dockAnswer = dockView.el.children[3].children[0].textContent;
  assert.equal(mainAnswer, want);
  assert.equal(dockAnswer, want);
});

test("Unconfigured Assistant shows one-click API key setup guidance and generic OpenAI-compatible presets", async () => {
  const { ZH: zh } = await import(path.join(WEB, "js/i18n-zh.js"));
  const { EN: en } = await import(path.join(WEB, "js/i18n-en.js"));
  for (const key of [
    "chat.setup_banner_title",
    "chat.setup_banner_desc",
    "chat.setup_banner_short",
    "chat.configure_api_cta",
    "chat.configure_api_short",
    "chat.unconfigured_badge",
    "chat.api_generic_short",
    "settings.api.generic_hint",
    "settings.api.presets_label",
  ]) {
    assert.equal(typeof zh[key], "string", `missing zh ${key}`);
    assert.ok(zh[key].trim().length > 0, `empty zh ${key}`);
    assert.equal(typeof en[key], "string", `missing en ${key}`);
    assert.ok(en[key].trim().length > 0, `empty en ${key}`);
  }
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");
  const dockSrc = fs.readFileSync(path.join(WEB, "js/session-dock.js"), "utf8");
  const panelSrc = fs.readFileSync(path.join(WEB, "js/views/assistant-settings-panel.js"), "utf8");
  const modelSrc = fs.readFileSync(path.join(WEB, "js/assistant-models-model.js"), "utf8");
  assert.ok(chatSrc.includes("chat-setup-banner"), "main Assistant view renders one-click API setup banner");
  assert.ok(dockSrc.includes("assistant-setup-banner"), "sidebar Assistant dock renders compact API setup banner");
  assert.ok(modelSrc.includes("API_PROVIDER_PRESETS"), "Assistant models module offers generic provider presets");
  assert.ok(panelSrc.includes("ark:assistant-config-saved"), "Settings notifies Assistant store on API key save/clear");
});

test("T-0727: Assistant composer model popover opens, switches model, filters >8 models, and falls back to Settings when unconfigured", async () => {
  class MockEl {
    constructor(tag) {
      this.tagName = String(tag).toUpperCase();
      this.children = [];
      this.attrs = {};
      this.style = {};
      this.value = "";
      this.textContent = "";
      this.hidden = false;
      this.scrollHeight = 32;
      this.disabled = false;
      this._classes = new Set();
      this.classList = {
        add: (...cs) => cs.forEach((c) => this._classes.add(c)),
        remove: (...cs) => cs.forEach((c) => this._classes.delete(c)),
        toggle: (c, force) => (force === undefined ? (this._classes.has(c) ? this._classes.delete(c) : this._classes.add(c)) : (force ? this._classes.add(c) : this._classes.delete(c))),
        contains: (c) => this._classes.has(c),
      };
      this.listeners = new Map();
    }
    appendChild(child) { this.children.push(child); return child; }
    setAttribute(k, v) { this.attrs[k] = String(v); }
    getAttribute(k) { return this.attrs[k] ?? null; }
    addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, []); this.listeners.get(type).push(fn); }
    dispatch(type, ev = {}) { for (const fn of this.listeners.get(type) || []) fn(ev); }
    focus() {}
  }

  const context = vm.createContext({
    console,
    setTimeout: (fn) => { fn(); return 0; },
    Event: class { constructor(type) { this.type = type; } },
  });
  const dom = new vm.SyntheticModule(["h", "clear"], function () {
    this.setExport("h", (tag, props, ...children) => {
      const el = new MockEl(tag);
      for (const [k, v] of Object.entries(props || {})) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") String(v).split(/\s+/).filter(Boolean).forEach((c) => el.classList.add(c));
        else if (k === "hidden") el.hidden = Boolean(v);
        else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
        else el.setAttribute(k, v);
      }
      for (const child of children.flat(Infinity)) {
        if (child !== null && child !== undefined && child !== false) el.appendChild(child);
      }
      return el;
    });
    this.setExport("clear", (el) => { el.children = []; });
  }, { context });
  const icons = new vm.SyntheticModule(["icon"], function () {
    this.setExport("icon", (name) => { const el = new MockEl("svg"); el.setAttribute("data-icon", name); return el; });
  }, { context });
  const i18n = new vm.SyntheticModule(["t"], function () {
    this.setExport("t", (key) => key);
  }, { context });

  const imeGuard = new vm.SourceTextModule(fs.readFileSync(path.join(WEB, "js/ime-guard.js"), "utf8"), { context });
  const mod = new vm.SourceTextModule(fs.readFileSync(path.join(WEB, "js/assistant-composer.js"), "utf8"), { context });
  await mod.link((spec) => ({ "./dom.js": dom, "./icons.js": icons, "./i18n.js": i18n, "./ime-guard.js": imeGuard }[spec]));
  await mod.evaluate();

  const selected = [];
  let settingsClicks = 0;
  const ui = mod.namespace.createAssistantComposer({
    placeholder: "chat.placeholder",
    onSubmit() {},
    onModelSelect: (m) => selected.push(m),
    onModelClick: () => { settingsClicks += 1; },
  });

  // Configured with 10 models -> opens popover with search visible (>8 models).
  const manyModels = Array.from({ length: 10 }, (_, i) => `model-${i + 1}`);
  ui.setModel("model-1", { unconfigured: false, models: manyModels, selectedModel: "model-1", defaultModel: "model-1" });
  ui.modelBtn.dispatch("click");
  assert.equal(ui.isModelPopoverOpen(), true);
  assert.equal(ui.modelPopover.hidden, false);
  assert.equal(ui.modelPopover.children[0].hidden, false, "search bar must show when >8 models");

  // Click option model-3 -> calls onModelSelect and closes popover.
  const listEl = ui.modelPopover.children[1];
  const opt3 = listEl.children.find((c) => c.getAttribute("data-model-option") === "model-3");
  assert.ok(opt3, "model-3 option rendered");
  opt3.dispatch("click");
  assert.deepEqual(selected, ["model-3"]);
  assert.equal(ui.isModelPopoverOpen(), false);

  // Open again and click footer "Configure API & models..." -> calls onModelClick.
  ui.modelBtn.dispatch("click");
  assert.equal(ui.isModelPopoverOpen(), true);
  const footerBtn = ui.modelPopover.children[2].children[0];
  footerBtn.dispatch("click");
  assert.equal(settingsClicks, 1);
  assert.equal(ui.isModelPopoverOpen(), false);

  // When unconfigured, clicking modelBtn jumps directly to Settings without opening popover.
  ui.setModel("Configure API", { unconfigured: true, models: [] });
  ui.modelBtn.dispatch("click");
  assert.equal(ui.isModelPopoverOpen(), false);
  assert.equal(settingsClicks, 2);

  // Verify assistant-store passes selectedModel in sendAssistantMessage extra payload.
  const storeSrc = fs.readFileSync(path.join(WEB, "js/assistant-store.js"), "utf8");
  assert.ok(storeSrc.includes("extra.model = state.selectedModel"), "assistant-store must send per-turn model override");
  assert.ok(storeSrc.includes("export function setSelectedModel("), "assistant-store must export setSelectedModel");
});

test("T-0575: Mobile Web Assistant prefetches chat module, shows explicit loading before hydration, defers mount via rAF, and avoids auto-focusing keyboard on phone", () => {
  const appSrc = fs.readFileSync(path.join(WEB, "js/app.js"), "utf8");
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");

  assert.match(appSrc, /for\s*\(const tab of \[[^\]]*"chat"[^\]]*\]\)\s*preloadView\(tab\)/,
    "prefetchViewModules must prefetch the chat view module");
  assert.ok(chatSrc.includes('if (!st.loaded)'),
    "renderThread must display explicit loading state instead of flashing empty welcome before first load");
  assert.ok(chatSrc.includes('class: "loading chat-loading"') && chatSrc.includes('t("action.loading")'),
    "chat view must mount an accessible loading indicator on frame 1");
  assert.ok(chatSrc.includes("requestAnimationFrame"),
    "chat view must defer initial heavy history mount past frame 1 via requestAnimationFrame");
  assert.match(chatSrc, /if\s*\(!phone\)\s*\{\s*focusTimer\s*=\s*setTimeout\(/,
    "phone viewport must not auto-focus composer after 30ms and pop the soft keyboard on entry");
});
