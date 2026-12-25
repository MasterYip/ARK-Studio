// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  importablePersonalAccounts,
  canImportPersonalAccounts,
  groupImportablePersonalAccounts,
  buildImportPersonalRequest,
} from "../../ark_studio/web/js/model-accounts-project-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const readRepo = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

test("importablePersonalAccounts deduplicates and filters invalid rows", () => {
  const data = {
    importable_personal_accounts: [
      { id: "ma_1", label: "My Claude", harness: "claude", method: "api_key", api_key_hint: "...1111" },
      { id: "ma_1", label: "Dup", harness: "claude", method: "api_key" },
      { id: "", label: "Missing ID", harness: "codex" },
      { id: "ma_no_h", label: "Missing Harness", harness: "" },
      null,
      { id: "ma_2", label: "My Codex", harness: "codex", method: "subscription", signed_in: true },
    ],
  };
  assert.deepEqual(importablePersonalAccounts(data).map((a) => a.id), ["ma_1", "ma_2"]);
  assert.deepEqual(importablePersonalAccounts({}), []);
});

test("canImportPersonalAccounts is true only when can_edit and caller has personal accounts", () => {
  const one = [{ id: "ma_1", label: "My Claude", harness: "claude", method: "api_key" }];
  assert.equal(canImportPersonalAccounts({ can_edit: true, importable_personal_accounts: one }), true);
  assert.equal(canImportPersonalAccounts({ can_edit: false, importable_personal_accounts: one }), false);
  assert.equal(canImportPersonalAccounts({ can_edit: true, importable_personal_accounts: [] }), false);
  assert.equal(canImportPersonalAccounts({ can_edit: true }), false);
});

test("groupImportablePersonalAccounts groups by canonical harness order and appends unknown harnesses", () => {
  const data = {
    importable_personal_accounts: [
      { id: "ma_g", label: "Gemini", harness: "gemini" },
      { id: "ma_c1", label: "Codex 1", harness: "codex" },
      { id: "ma_x", label: "Custom", harness: "custom" },
      { id: "ma_c2", label: "Codex 2", harness: "codex" },
    ],
  };
  const groups = groupImportablePersonalAccounts(data, ["codex", "claude", "gemini"]);
  assert.deepEqual(groups.map((g) => g.harness), ["codex", "gemini", "custom"]);
  assert.deepEqual(groups[0].accounts.map((a) => a.id), ["ma_c1", "ma_c2"]);
});

test("buildImportPersonalRequest validates selection and builds payload", () => {
  assert.deepEqual(buildImportPersonalRequest([]), { error: "model_accounts.import_personal.empty" });
  assert.deepEqual(buildImportPersonalRequest(["", "  "]), { error: "model_accounts.import_personal.empty" });
  assert.deepEqual(
    buildImportPersonalRequest(["ma_a", " ma_b ", "ma_a"]),
    { body: { account_ids: ["ma_a", "ma_b"], set_default_if_empty: true } },
  );
  assert.deepEqual(
    buildImportPersonalRequest(["ma_a"], { setDefaultIfEmpty: false }),
    { body: { account_ids: ["ma_a"], set_default_if_empty: false } },
  );
});

test("openImportPersonalModal interactive selection, payload submit, reload, and error handling", async () => {
  // Minimal DOM shim for testing modal construction & interaction in Node.
  class FakeNode {}
  const makeEl = (tag) => {
    const listeners = new Map();
    const attrs = new Map();
    const el = Object.assign(new FakeNode(), {
      tagName: String(tag).toUpperCase(),
      children: [],
      style: { setProperty() {}, removeProperty() {} },
      classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
      dataset: {},
      className: "",
      textContent: "",
      checked: false,
      indeterminate: false,
      disabled: false,
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.get(k) ?? null; },
      append(...nodes) {
        for (const n of nodes) {
          if (n == null || n === false) continue;
          if (typeof n === "string") el.textContent += n;
          else el.children.push(n);
        }
      },
      appendChild(n) { el.append(n); return n; },
      addEventListener(type, fn) {
        if (!listeners.has(type)) listeners.set(type, []);
        listeners.get(type).push(fn);
      },
      dispatch(type) {
        for (const fn of (listeners.get(type) || [])) fn({ target: el });
      },
      findByAttr(attr, value = null) {
        if (attrs.has(attr) && (value === null || attrs.get(attr) === value)) return el;
        for (const child of el.children) {
          if (child && typeof child.findByAttr === "function") {
            const found = child.findByAttr(attr, value);
            if (found) return found;
          }
        }
        return null;
      },
    });
    return el;
  };
  const prevDoc = globalThis.document;
  const prevWin = globalThis.window;
  const prevLoc = globalThis.location;
  const prevStorage = globalThis.localStorage;
  const prevComputed = globalThis.getComputedStyle;
  const prevNode = globalThis.Node;
  const storage = { getItem: () => null, setItem() {}, removeItem() {} };
  const docEl = makeEl("html");
  globalThis.Node = FakeNode;
  globalThis.document = {
    baseURI: "http://127.0.0.1:8765/",
    documentElement: docEl,
    createElement: (tag) => makeEl(tag),
    createElementNS: (_ns, tag) => makeEl(tag),
    createTextNode: (txt) => String(txt),
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
    removeEventListener() {},
  };
  globalThis.location = { href: "http://127.0.0.1:8765/", search: "", pathname: "/", origin: "http://127.0.0.1:8765" };
  globalThis.localStorage = storage;
  globalThis.getComputedStyle = () => ({ getPropertyValue: () => "" });
  globalThis.window = {
    location: globalThis.location,
    localStorage: storage,
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() {},
  };

  try {
    const { openImportPersonalModal } = await import("../../ark_studio/web/js/model-accounts-import-modal.js");
    const data = {
      can_edit: true,
      harnesses: ["codex", "claude"],
      importable_personal_accounts: [
        { id: "ma_1", label: "My Claude", harness: "claude", method: "api_key", api_key_hint: "...1111", signed_in: true },
        { id: "ma_2", label: "My Codex", harness: "codex", method: "subscription", signed_in: true, login: { state: "signed_in", email: "u@example.com" } },
      ],
    };

    let capturedModal = null;
    const calls = [];
    const reloads = [];
    const toasts = [];
    const fakeResponse = { imported_ids: ["ma_p1", "ma_p2"], imported_count: 2, project_owned_accounts: [] };

    openImportPersonalModal(data, async (payload) => reloads.push(payload), {
      importAccounts: async (body) => { calls.push(body); return fakeResponse; },
      modal: (cfg) => { capturedModal = cfg; return cfg; },
      notify: (msg, kind) => toasts.push({ msg, kind }),
    });

    assert.ok(capturedModal, "modal should open");
    assert.ok(capturedModal.body.findByAttr("data-import-personal-notice"), "notice must render");

    const confirm = capturedModal.actions[1];
    assert.equal(confirm.disabled, true, "confirm disabled before selection when >1 account");

    // Toggle select-all on -> selects both accounts.
    const selectAll = capturedModal.body.findByAttr("data-import-personal-select-all");
    selectAll.checked = true;
    selectAll.dispatch("change");
    assert.equal(confirm.disabled, false);

    // Uncheck default toggle, then submit.
    const defBox = capturedModal.body.findByAttr("data-import-personal-set-default");
    assert.equal(defBox.checked, true, "set_default_if_empty checked by default");
    defBox.checked = false;

    const ok = await confirm.onClick();
    assert.equal(ok, true);
    assert.deepEqual(calls, [{ account_ids: ["ma_1", "ma_2"], set_default_if_empty: false }]);
    assert.equal(reloads.length, 1);
    assert.equal(reloads[0], fakeResponse);
    assert.equal(toasts.length, 1);
    assert.equal(toasts[0].kind, "ok");

    // Error path keeps modal open and surfaces error message.
    let errModal = null;
    openImportPersonalModal(
      { can_edit: true, importable_personal_accounts: [data.importable_personal_accounts[0]] },
      async () => {},
      {
        importAccounts: async () => { throw new Error("server refused"); },
        modal: (cfg) => { errModal = cfg; return cfg; },
        notify: () => {},
      },
    );
    assert.equal(errModal.actions[1].disabled, false, "single account pre-selected");
    const errRes = await errModal.actions[1].onClick();
    assert.equal(errRes, false);
    assert.equal(errModal.body.findByAttr("data-import-personal-error").textContent, "server refused");
  } finally {
    globalThis.document = prevDoc;
    globalThis.window = prevWin;
    globalThis.location = prevLoc;
    globalThis.localStorage = prevStorage;
    globalThis.getComputedStyle = prevComputed;
    globalThis.Node = prevNode;
  }
});

test("T-0984 wiring: button selector, api method, service worker entry, and bilingual i18n keys", () => {
  const panelSrc = readRepo("ark_studio/web/js/model-accounts-panel.js");
  assert.match(panelSrc, /data-project-owned-import-personal/);
  assert.match(panelSrc, /canImportPersonalAccounts\(data\)/);
  assert.match(panelSrc, /openImportPersonalModal\(data,\s*reload\)/);

  const apiSrc = readRepo("ark_studio/web/js/api.js");
  assert.match(apiSrc, /importPersonalModelAccountsToProject:\s*\(body\)\s*=>\s*request\("\/api\/project\/model-accounts\/owned\/import-personal"/);

  const swSrc = readRepo("ark_studio/web/sw.js");
  assert.match(swSrc, /\.\/js\/model-accounts-import-modal\.js/);

  for (const key of [
    "model_accounts.import_personal.button",
    "model_accounts.import_personal.title",
    "model_accounts.import_personal.lead",
    "model_accounts.import_personal.select_all",
    "model_accounts.import_personal.set_default_if_empty",
    "model_accounts.import_personal.notice",
    "model_accounts.import_personal.confirm",
    "model_accounts.import_personal.empty",
    "model_accounts.import_personal.done",
  ]) {
    assert.ok(EN[key], `missing EN ${key}`);
    assert.ok(ZH[key], `missing ZH ${key}`);
  }
});
