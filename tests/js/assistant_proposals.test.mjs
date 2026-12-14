// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/assistant_proposals.test.mjs
// Unit tests for T-0582: Tier 2 Assistant action confirmation cards, confirm/cancel
// flows, live SSE action_proposal wiring, new tool target formatting, and asset checks.

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

// Minimal DOM stub sufficient to exercise dom-core.js + assistant-proposals.js + assistant-response.js
class FakeNode {
  constructor(tag = "#text", text = "") {
    this.tagName = tag.toUpperCase();
    this.nodeType = tag === "#text" ? 3 : 1;
    this.children = [];
    this.childNodes = this.children;
    this.parentElement = null;
    this.attrs = {};
    this.dataset = {};
    this.listeners = new Map();
    this.style = { setProperty() {}, removeProperty() {} };
    this.hidden = false;
    this.disabled = false;
    this.open = false;
    this.isConnected = true;
    this._className = "";
    this._text = text;
    this.classList = {
      toggle: (name, force) => {
        const set = new Set(this._className.split(/\s+/).filter(Boolean));
        const add = force === undefined ? !set.has(name) : Boolean(force);
        if (add) set.add(name);
        else set.delete(name);
        this._className = [...set].join(" ");
      },
      add: (...names) => names.forEach((n) => this.classList.toggle(n, true)),
      remove: (...names) => names.forEach((n) => this.classList.toggle(n, false)),
      contains: (name) => this._className.split(/\s+/).includes(name),
    };
  }
  get className() { return this._className; }
  set className(v) { this._className = String(v || ""); }
  get textContent() {
    if (this.nodeType === 3) return this._text;
    return this.children.map((c) => c.textContent).join("");
  }
  set textContent(v) {
    this._text = String(v ?? "");
    this.children.length = 0;
  }
  set innerHTML(v) { this._html = String(v ?? ""); }
  get innerHTML() { return this._html || ""; }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === "class") this._className = String(v);
  }
  getAttribute(k) { return this.attrs[k] ?? null; }
  appendChild(child) {
    if (!child) return child;
    child.parentElement = this;
    this.children.push(child);
    return child;
  }
  append(...nodes) { nodes.forEach((n) => this.appendChild(n)); }
  replaceChildren(...nodes) {
    this.children.length = 0;
    nodes.forEach((n) => this.appendChild(n));
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  async click() {
    if (this.disabled) return;
    for (const fn of this.listeners.get("click") || []) {
      await fn({ stopPropagation() {}, preventDefault() {}, target: this, currentTarget: this });
    }
  }
  querySelectorAll(selector) {
    const out = [];
    const match = (el) => {
      if (el.nodeType !== 1) return false;
      if (selector.startsWith(".")) {
        return selector.slice(1).split(".").every((cls) => el.classList.contains(cls));
      }
      return el.tagName === selector.toUpperCase();
    };
    const walk = (node) => {
      for (const ch of node.children || []) {
        if (match(ch)) out.push(ch);
        walk(ch);
      }
    };
    walk(this);
    return out;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  closest() { return null; }
}

globalThis.Node = FakeNode;
globalThis.NodeFilter = { SHOW_TEXT: 4, FILTER_ACCEPT: 1, FILTER_REJECT: 2 };
globalThis.location ??= { search: "", origin: "http://localhost", href: "http://localhost/" };
globalThis.localStorage ??= { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.sessionStorage ??= { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.matchMedia ??= () => ({ matches: false, addEventListener() {}, removeEventListener() {} });
globalThis.getComputedStyle ??= () => ({ getPropertyValue: () => "" });
globalThis.document = {
  baseURI: "http://localhost/",
  documentElement: {
    lang: "en",
    dataset: {},
    style: { setProperty() {}, removeProperty() {} },
    setAttribute() {},
    getAttribute: () => null,
    classList: { toggle() {}, add() {}, remove() {} },
  },
  createElement: (tag) => new FakeNode(tag),
  createElementNS: (_ns, tag) => new FakeNode(tag),
  createTextNode: (text) => new FakeNode("#text", String(text)),
  createDocumentFragment: () => new FakeNode("#frag"),
  createTreeWalker: () => ({ nextNode: () => false }),
  querySelector: () => null,
};
globalThis.window = globalThis;

const { h } = await import("../../ark_studio/web/js/dom-core.js");
const { icon } = await import("../../ark_studio/web/js/icons.js");
const { t } = await import("../../ark_studio/web/js/i18n.js");
const { S } = await import("../../ark_studio/web/js/state.js");
const { crossRefLabel, toolProjectName, toolUnitRef } = await import("../../ark_studio/web/js/assistant-scope-model.js");

const {
  isValidActionProposal,
  isShellActionProposal,
  normalizeActionProposal,
  upsertActionProposal,
  formatProposalPreviewJson,
  confirmActionProposal,
  cancelActionProposal,
  renderActionProposalCards,
} = await import("../../ark_studio/web/js/assistant-proposals.js");

const {
  describeAssistantToolTarget,
} = await import("../../ark_studio/web/js/assistant-response.js");

async function loadResponseWithRealProposals() {
  const context = vm.createContext({
    console,
    Date,
    Number,
    String,
    Array,
    Map,
    Set,
    Math,
    document: globalThis.document,
    NodeFilter: globalThis.NodeFilter,
  });
  const domMod = new vm.SyntheticModule(["h", "richText", "unitReference", "copyText"], function () {
    this.setExport("h", h);
    this.setExport("richText", (text) => {
      const el = new FakeNode("div");
      el.textContent = String(text || "");
      return el;
    });
    this.setExport("unitReference", (ref) => h("a", null, ref));
    this.setExport("copyText", () => {});
  }, { context });
  const iconsMod = new vm.SyntheticModule(["icon"], function () { this.setExport("icon", icon); }, { context });
  const i18nMod = new vm.SyntheticModule(["t"], function () { this.setExport("t", t); }, { context });
  const stateMod = new vm.SyntheticModule(["S"], function () { this.setExport("S", S); }, { context });
  const scopeMod = new vm.SyntheticModule(["crossRefLabel", "toolProjectName", "toolUnitRef"], function () {
    this.setExport("crossRefLabel", crossRefLabel);
    this.setExport("toolProjectName", toolProjectName);
    this.setExport("toolUnitRef", toolUnitRef);
  }, { context });
  const uiLocMod = new vm.SyntheticModule(["isValidUiAction", "renderUiActionChips"], function () {
    this.setExport("isValidUiAction", () => false);
    this.setExport("renderUiActionChips", () => null);
  }, { context });
  const proposalsMod = new vm.SyntheticModule([
    "isValidActionProposal", "normalizeActionProposal", "upsertActionProposal", "renderActionProposalCards",
  ], function () {
    this.setExport("isValidActionProposal", isValidActionProposal);
    this.setExport("normalizeActionProposal", normalizeActionProposal);
    this.setExport("upsertActionProposal", upsertActionProposal);
    this.setExport("renderActionProposalCards", renderActionProposalCards);
  }, { context });

  const mod = new vm.SourceTextModule(
    fs.readFileSync(path.join(root, "ark_studio/web/js/assistant-response.js"), "utf8"),
    { context },
  );
  const map = {
    "./dom.js": domMod,
    "./icons.js": iconsMod,
    "./i18n.js": i18nMod,
    "./state.js": stateMod,
    "./assistant-scope-model.js": scopeMod,
    "./ui-locator.js": uiLocMod,
    "./assistant-proposals.js": proposalsMod,
  };
  await mod.link((spec) => map[spec]);
  await mod.evaluate();
  return mod.namespace;
}

const samplePending = (overrides = {}) => ({
  proposal_id: "ap_0123456789abcdef",
  id: "ap_0123456789abcdef",
  tier: 2,
  status: "pending",
  summary: "Delete obsolete experiment E-0009",
  method: "DELETE",
  path: "/api/units/E-0009",
  project: "prj_alpha",
  project_name: "Alpha Project",
  preview: {
    method: "DELETE",
    path: "/api/units/E-0009",
    body: { reason: "superseded" },
  },
  created_at: "2026-12-11T13:00:00Z",
  expires_at: "2099-12-11T13:15:00Z",
  ...overrides,
});

test("T-0582 validation, normalization, TTL expiry, and upsert non-regression", () => {
  assert.equal(isValidActionProposal(null), false);
  assert.equal(isValidActionProposal({ proposal_id: "ap_1", method: "BREW", path: "/api/x" }), false);
  assert.equal(isValidActionProposal({ proposal_id: "ap_1", method: "DELETE", path: "relative" }), false);
  assert.equal(isValidActionProposal(samplePending()), true);

  const expired = normalizeActionProposal(samplePending({ expires_at: "2020-01-01T00:00:00Z" }), Date.parse("2026-12-11T00:00:00Z"));
  assert.equal(expired.status, "expired");

  let list = upsertActionProposal([], samplePending());
  assert.equal(list.length, 1);
  assert.equal(list[0].status, "pending");

  // Transition to executed
  list = upsertActionProposal(list, samplePending({ status: "executed", result_status: 200, result_summary: "Executed (200)" }));
  assert.equal(list[0].status, "executed");

  // Stale pending replay from finish() must NOT revert an already executed card
  list = upsertActionProposal(list, samplePending({ status: "pending" }));
  assert.equal(list[0].status, "executed");
  assert.equal(list[0].result_summary, "Executed (200)");

  const previewJson = formatProposalPreviewJson(list[0]);
  assert.match(previewJson, /superseded/);
});

test("T-0582 confirmActionProposal handles 200, 403 rollback, 410 expiry, 409 sync, and 422 target error", async () => {
  // 200 OK
  const calls = [];
  const res200 = await confirmActionProposal("ap_1", {
    project: "prj_alpha",
    requestFn: async (project, url, opts) => {
      calls.push({ project, url, opts });
      return {
        ok: true,
        proposal: samplePending({ proposal_id: "ap_1", id: "ap_1", status: "executed", result_status: 200, result_summary: "Executed (200)" }),
        result: { deleted: true },
      };
    },
  });
  assert.equal(res200.ok, true);
  assert.equal(res200.proposal.status, "executed");
  assert.deepEqual(res200.result, { deleted: true });
  assert.equal(calls[0].url, "/api/chat/proposals/ap_1/confirm");
  assert.equal(calls[0].project, "prj_alpha");

  // 403 revoked permission keeps card pending
  const res403 = await confirmActionProposal("ap_2", {
    requestFn: async () => {
      const e = new Error("Forbidden");
      e.status = 403;
      e.code = "CAPABILITY_FORBIDDEN";
      throw e;
    },
  });
  assert.equal(res403.ok, false);
  assert.equal(res403.keepPending, true);
  assert.equal(res403.code, "CAPABILITY_FORBIDDEN");

  // 410 expired
  const res410 = await confirmActionProposal("ap_3", {
    requestFn: async () => {
      const e = new Error("Expired");
      e.status = 410;
      e.code = "PROPOSAL_EXPIRED";
      throw e;
    },
  });
  assert.equal(res410.ok, false);
  assert.equal(res410.expired, true);

  // 409 conflict triggers GET refetch
  const res409 = await confirmActionProposal("ap_4", {
    requestFn: async (_proj, url) => {
      if (url.endsWith("/confirm")) {
        const e = new Error("Already resolved");
        e.status = 409;
        e.code = "PROPOSAL_ALREADY_RESOLVED";
        throw e;
      }
      return { ok: true, proposal: samplePending({ proposal_id: "ap_4", id: "ap_4", status: "cancelled" }) };
    },
  });
  assert.equal(res409.ok, false);
  assert.equal(res409.proposal.status, "cancelled");

  // Non-auth target 422 returns updated executed proposal with error
  const res422 = await confirmActionProposal("ap_5", {
    requestFn: async () => {
      const e = new Error("Validation failed");
      e.status = 422;
      e.data = {
        ok: false,
        proposal: samplePending({ proposal_id: "ap_5", id: "ap_5", status: "executed", result_status: 422, result_summary: "Validation failed" }),
        result: { error: "bad field" },
      };
      throw e;
    },
  });
  assert.equal(res422.ok, false);
  assert.equal(res422.proposal.status, "executed");
  assert.equal(res422.proposal.result_status, 422);
});

test("T-0582 cancelActionProposal transitions proposal cleanly", async () => {
  const res = await cancelActionProposal("ap_cancel", {
    requestFn: async (_proj, url, opts) => {
      assert.equal(url, "/api/chat/proposals/ap_cancel/cancel");
      assert.equal(opts.method, "POST");
      return { ok: true, proposal: samplePending({ proposal_id: "ap_cancel", id: "ap_cancel", status: "cancelled" }) };
    },
  });
  assert.equal(res.ok, true);
  assert.equal(res.proposal.status, "cancelled");
});

test("T-0582 live action_proposal SSE event renders card, confirms, refreshes bootstrap, and syncs store", async () => {
  const { createAssistantResponse } = await loadResponseWithRealProposals();
  const updatedEvents = [];
  let bootstrapRefreshed = 0;
  const toasts = [];

  const response = createAssistantResponse({ role: "assistant", content: "", meta: {} }, {
    live: true,
    ctx: { toast: (msg, kind) => toasts.push({ msg, kind }) },
    onProposalUpdate: (p) => updatedEvents.push(p),
    refreshBootstrap: () => { bootstrapRefreshed += 1; },
    proposalRequestFn: async (_proj, url) => {
      assert.equal(url, "/api/chat/proposals/ap_0123456789abcdef/confirm");
      return {
        ok: true,
        proposal: samplePending({ status: "executed", result_status: 200, result_summary: "Executed (200)" }),
        result: { ok: true },
      };
    },
  });

  response.push({ type: "action_proposal", proposal: samplePending() });
  const slot = response.el.querySelector(".chat-action-proposals-slot");
  assert.equal(slot.hidden, false);
  const card = slot.querySelector(".chat-proposal-card");
  assert.ok(card);
  assert.equal(card.dataset.status, "pending");

  const confirmBtn = card.querySelector(".chat-proposal-btn.is-confirm");
  assert.ok(confirmBtn);
  assert.equal(confirmBtn.classList.contains("is-danger"), true);

  await confirmBtn.click();
  assert.equal(card.dataset.status, "executed");
  assert.equal(card.querySelector(".chat-proposal-btn.is-confirm"), null);
  assert.equal(bootstrapRefreshed, 1);
  assert.equal(updatedEvents.length, 1);
  assert.equal(updatedEvents[0].status, "executed");
  assert.equal(toasts.length, 1);

  // finish() with stale pending snapshot keeps executed state intact
  response.finish({ role: "assistant", content: "Staged deletion.", meta: { action_proposals: [samplePending()] } });
  assert.equal(slot.querySelector(".chat-proposal-card").dataset.status, "executed");
});

test("T-0582 interactive 403 error on card keeps pending state and displays alert", async () => {
  const cards = renderActionProposalCards([samplePending()], { toast() {} }, {
    requestFn: async () => {
      const e = new Error("Revoked");
      e.status = 403;
      e.code = "PROJECT_FORBIDDEN";
      throw e;
    },
  });
  const card = cards.querySelector(".chat-proposal-card");
  await card.querySelector(".chat-proposal-btn.is-confirm").click();
  assert.equal(card.dataset.status, "pending");
  assert.ok(card.querySelector(".chat-proposal-feedback"));
  assert.ok(card.querySelector(".chat-proposal-btn.is-confirm"));
});

test("T-0582 describeAssistantToolTarget formats ark_api_call, ark_api_list, get_review, and get_gpu_status", () => {
  const projects = [{ id: "p1", name: "Current" }, { id: "p2", name: "PredActor" }];
  assert.equal(
    describeAssistantToolTarget({ name: "ark_api_call", args: { method: "delete", path: "/api/units/T-0001", project: "p2" } }, projects, "p1"),
    "PredActor · DELETE /api/units/T-0001",
  );
  assert.equal(
    describeAssistantToolTarget({ name: "ark_api_list", args: { domain: "gpu" } }, projects, "p1"),
    "gpu",
  );
  assert.equal(
    describeAssistantToolTarget({ name: "get_review", args: { id: "RG-128" } }, projects, "p1"),
    "RG-128",
  );
  assert.equal(
    describeAssistantToolTarget({ name: "get_gpu_status", args: { view: "queue" } }, projects, "p1"),
    "queue",
  );
  assert.equal(
    describeAssistantToolTarget({ name: "run_shell_command", args: { command: "pytest -q", pty: false } }, projects, "p1"),
    "pytest -q",
  );
  assert.equal(
    describeAssistantToolTarget({ name: "run_shell_command", args: { command: "htop", pty: true } }, projects, "p1"),
    "[PTY] htop",
  );
});

test("T-0597 shell Tier 2 confirmation card renders monospace command block, cwd, timeout, PTY badge, and confirms", async () => {
  const shellProposal = samplePending({
    proposal_id: "ap_shell_001",
    id: "ap_shell_001",
    kind: "shell",
    method: "POST",
    path: "/api/assistant/shell",
    summary: "Run migration script in PTY",
    preview: {
      kind: "shell",
      command: "python3 scripts/migrate.py --apply",
      cwd: "/data/workspace/demo",
      timeout_sec: 180,
      pty: true,
    },
  });
  assert.equal(isShellActionProposal(shellProposal), true);

  const cards = renderActionProposalCards([shellProposal], { toast() {} }, {
    requestFn: async (_proj, url) => {
      assert.equal(url, "/api/chat/proposals/ap_shell_001/confirm");
      return {
        ok: true,
        proposal: { ...shellProposal, status: "executed", result_status: 200, result_summary: "Exit 0 (45ms)" },
        result: { ok: true, exit_code: 0, pty: true, stdout: "MIGRATED" },
      };
    },
  });
  const card = cards.querySelector(".chat-proposal-card");
  assert.ok(card);
  assert.equal(card.dataset.kind, "shell");
  assert.equal(card.classList.contains("is-shell"), true);
  assert.ok(card.querySelector(".chat-proposal-method.is-shell"));
  assert.ok(card.querySelector(".chat-proposal-pty-badge"));
  assert.match(card.querySelector(".chat-proposal-shell-timeout").textContent, /180/);
  assert.equal(card.querySelector(".chat-proposal-shell-cwd").textContent, "/data/workspace/demo");
  const cmdPre = card.querySelector(".chat-proposal-shell-cmd");
  assert.ok(cmdPre);
  assert.equal(cmdPre.querySelector("code").textContent, "python3 scripts/migrate.py --apply");

  // Non-PTY shell proposal omits PTY badge
  const nonPtyCards = renderActionProposalCards([{
    ...shellProposal,
    proposal_id: "ap_shell_002",
    id: "ap_shell_002",
    preview: { ...shellProposal.preview, pty: false },
  }], { toast() {} });
  assert.equal(nonPtyCards.querySelector(".chat-proposal-pty-badge"), null);

  // Confirm executes and transitions to executed
  await card.querySelector(".chat-proposal-btn.is-confirm").click();
  assert.equal(card.dataset.status, "executed");
  assert.match(card.querySelector(".chat-proposal-result").textContent, /Exit 0/);
});

test("T-0582 web assets, sw.js cache, CSS backdrop-filter rule, and EN/ZH i18n keys are wired", () => {
  const html = fs.readFileSync(path.join(root, "ark_studio/web/index.html"), "utf8");
  assert.match(html, /\.\/css\/assistant-proposals\.css/);

  const sw = fs.readFileSync(path.join(root, "ark_studio/web/sw.js"), "utf8");
  assert.match(sw, /"\.\/css\/assistant-proposals\.css"/);
  assert.match(sw, /"\.\/js\/assistant-proposals\.js"/);

  const css = fs.readFileSync(path.join(root, "ark_studio/web/css/assistant-proposals.css"), "utf8");
  assert.equal(/backdrop-filter\s*:/.test(css), false, "assistant-proposals.css must not use backdrop-filter");

  const en = fs.readFileSync(path.join(root, "ark_studio/web/js/i18n-en.js"), "utf8");
  const zh = fs.readFileSync(path.join(root, "ark_studio/web/js/i18n-zh.js"), "utf8");
  const requiredKeys = [
    "chat.tool.api_list", "chat.tool.api_call", "chat.tool.unit_comments", "chat.tool.reply_comment",
    "chat.tool.list_reviews", "chat.tool.get_review", "chat.tool.claim_checks", "chat.tool.gpu_status",
    "chat.tool.read_workspace_file", "chat.tool.search_workspace", "chat.tool.my_board", "chat.tool.run_shell",
    "chat.proposal.group_label", "chat.proposal.tier2_badge",
    "chat.proposal.shell_badge", "chat.proposal.pty_badge", "chat.proposal.shell_cwd", "chat.proposal.shell_timeout",
    "chat.proposal.status_pending", "chat.proposal.status_executed",
    "chat.proposal.status_cancelled", "chat.proposal.status_expired",
    "chat.proposal.confirm", "chat.proposal.cancel",
    "chat.proposal.err_forbidden", "chat.proposal.err_expired", "chat.proposal.err_resolved", "chat.proposal.err_terminal_disabled",
    "settings.api.permission_mode", "settings.api.permission_read_only", "settings.api.permission_read_write",
    "settings.api.permission_full_access", "settings.api.permission_mode_help",
  ];
  for (const key of requiredKeys) {
    assert.ok(en.includes(`"${key}"`), `i18n-en.js missing ${key}`);
    assert.ok(zh.includes(`"${key}"`), `i18n-zh.js missing ${key}`);
  }
});
