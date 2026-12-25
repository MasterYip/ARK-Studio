// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0748: unsaved Settings edits survive repaints nobody asked for.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  createSettingsKeep, isHiddenOrAutofillEvent, isProfileDraftDirty,
} from "../../ark_studio/web/js/settings-keep.js";

const source = (name) => readFileSync(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
function setup({ answer = true } = {}) {
  const page = { isDirty: false, isMounted: true, mounted() { return this.isMounted; }, dirty() { return this.isDirty; } };
  const env = { shown: page, page, timers: [], asked: [], runs: 0 };
  env.keep = createSettingsKeep({
    page: () => env.shown,
    confirm: async (kind) => { env.asked.push(kind); return answer; },
    setTimer: (fn) => { env.timers = [fn]; return 1; },
    clearTimer: () => { env.timers = []; },
  });
  env.run = () => { env.runs += 1; };
  env.flush = () => { for (const fn of env.timers.splice(0)) fn(); };
  return env;
}
const tick = () => new Promise((resolve) => setImmediate(resolve));

test("a clean page, or another page, repaints at once", () => {
  const env = setup();
  env.keep.render(env.run);
  env.page.isDirty = true; env.shown = null;
  env.keep.render(env.run);
  assert.equal(env.runs, 2);
});

test("with unsaved edits a repaint waits for the save, then runs once", () => {
  const env = setup();
  env.page.isDirty = true;
  env.keep.render(env.run); env.keep.render(env.run);
  assert.equal(env.runs, 0);
  env.page.isDirty = false;
  env.keep.settled(); env.flush();
  env.keep.settled(); env.flush();
  assert.equal(env.runs, 1);
});

test("edited again before the repaint: it keeps waiting", () => {
  const env = setup();
  env.page.isDirty = true; env.keep.render(env.run);
  env.page.isDirty = false; env.keep.settled();
  env.page.isDirty = true; env.flush();
  assert.equal(env.runs, 0);
  env.page.isDirty = false; env.keep.settled(); env.flush();
  assert.equal(env.runs, 1);
});

test("a postponed repaint is dropped when the page was left", () => {
  const env = setup();
  env.page.isDirty = true; env.keep.render(env.run);
  env.page.isDirty = false; env.keep.settled();
  env.page.isMounted = false; env.shown = { mounted: () => true, dirty: () => false };
  env.flush();
  assert.equal(env.runs, 0);
});

test("a switch asks only with unsaved edits; yes repaints, no keeps them", async () => {
  const clean = setup();
  clean.keep.ask(clean.run);
  assert.deepEqual([clean.runs, clean.asked], [1, []]);
  const yes = setup(); yes.page.isDirty = true;
  yes.keep.ask(() => yes.keep.render(yes.run)); await tick();
  assert.deepEqual([yes.runs, yes.asked], [1, ["switch"]]);
  const no = setup({ answer: false }); no.page.isDirty = true;
  let cancelled = 0;
  no.keep.ask(no.run, () => { cancelled += 1; }); await tick();
  assert.deepEqual([no.runs, cancelled], [0, 1]);
});

test("every repaint path of the Settings page goes through it", () => {
  const app = source("app.js"), settings = source("views/settings.js");
  const body = (start) => app.slice(app.indexOf(start), app.indexOf(start) + 700);
  for (const start of ["async function onWorkbenchChange(", "async function changeLanguage(", "addEventListener(UI_MODE_CHANGED"]) {
    assert.match(body(start), /settingsKeep\.render\(\(\) => renderRoute\(/, start);
  }
  assert.match(settings, /if \(!hasAnyDirty\(\)\) ctx\.settingsKeep\?\.settled\(\)/);
});

test("T-0963: isHiddenOrAutofillEvent detects hidden panes, closed details, and unfocused autofill", () => {
  const mkNode = ({ hidden = false, classes = [], tagName = "INPUT", open = false, parent = null, autofill = null, active = null } = {}) => {
    const cls = new Set(classes);
    const node = {
      tagName,
      hidden,
      open,
      parentElement: parent,
      ownerDocument: { activeElement: active },
      classList: { contains: (c) => cls.has(c) },
      matches(sel) {
        if (autofill instanceof Error && sel === ":-webkit-autofill") throw autofill;
        if (sel === ":-webkit-autofill") return autofill === "webkit";
        if (sel === ":autofill") return autofill === "std" || autofill instanceof Error;
        return sel.split(",").map((s) => s.trim()).some((part) => {
          if (part === ".settings-tab-pane.hidden") return cls.has("settings-tab-pane") && cls.has("hidden");
          if (part === ".hidden") return cls.has("hidden");
          if (part === ".view-hidden") return cls.has("view-hidden");
          if (part === ".search-hidden") return cls.has("search-hidden");
          if (part === "[hidden]") return Boolean(node.hidden);
          if (part === "details") return node.tagName === "DETAILS";
          return false;
        });
      },
      closest(sel) {
        for (let cur = node; cur; cur = cur.parentElement) {
          if (cur.matches(sel)) return cur;
        }
        return null;
      },
    };
    return node;
  };

  // Hidden tab pane (.settings-tab-pane.hidden)
  const hiddenPane = mkNode({ tagName: "DIV", classes: ["settings-tab-pane", "hidden"] });
  const hiddenInput = mkNode({ parent: hiddenPane });
  assert.equal(isHiddenOrAutofillEvent({ target: hiddenInput }, hiddenPane), true);

  // Closed <details> (and nested closed outer <details>)
  const visiblePane = mkNode({ tagName: "DIV", classes: ["settings-tab-pane"] });
  const closedDetails = mkNode({ tagName: "DETAILS", open: false, parent: visiblePane });
  const closedInput = mkNode({ parent: closedDetails });
  assert.equal(isHiddenOrAutofillEvent({ target: closedInput }, closedDetails), true);

  const openInnerDetails = mkNode({ tagName: "DETAILS", open: true, parent: closedDetails });
  const nestedInput = mkNode({ parent: openInnerDetails });
  assert.equal(isHiddenOrAutofillEvent({ target: nestedInput }, openInnerDetails), true);

  // Unfocused :autofill / :-webkit-autofill (including throwing vendor selector fallback)
  const webkitAuto = mkNode({ parent: visiblePane, autofill: "webkit", active: null });
  assert.equal(isHiddenOrAutofillEvent({ target: webkitAuto }, visiblePane), true);
  const stdAuto = mkNode({ parent: visiblePane, autofill: "std", active: null });
  assert.equal(isHiddenOrAutofillEvent({ target: stdAuto }, visiblePane), true);
  const throwFallback = mkNode({ parent: visiblePane, autofill: new Error("syntax"), active: null });
  assert.equal(isHiddenOrAutofillEvent({ target: throwFallback }, visiblePane), true);

  // Focused autofill (user actively selected from dropdown) -> NOT ignored
  const focusedAuto = mkNode({ parent: visiblePane, autofill: "webkit" });
  focusedAuto.ownerDocument.activeElement = focusedAuto;
  assert.equal(isHiddenOrAutofillEvent({ target: focusedAuto }, visiblePane), false);

  // Genuine user input in visible active pane and open <details>
  const openDetails = mkNode({ tagName: "DETAILS", open: true, parent: visiblePane });
  const liveInput = mkNode({ parent: openDetails });
  liveInput.ownerDocument.activeElement = liveInput;
  assert.equal(isHiddenOrAutofillEvent({ target: liveInput }, openDetails), false);
});

test("T-0963: isProfileDraftDirty compares against loaded profile and stays false until loaded", () => {
  const saved = {
    username: "alice",
    display_name: "Alice",
    bio: "Researcher",
    email: "alice@example.com",
    prefs: { lang: "en" },
    avatar: { kind: "initials", color: "#4f46e5" },
  };
  assert.equal(isProfileDraftDirty(null, { name: "Autofilled" }), false);
  assert.equal(isProfileDraftDirty(saved, {
    name: " Alice ", bio: "Researcher", email: "alice@example.com", lang: "en",
    avatar: { kind: "initials", color: "#4f46e5" },
  }), false);
  assert.equal(isProfileDraftDirty(saved, {
    name: "Alice 2", bio: "Researcher", email: "alice@example.com", lang: "en",
    avatar: { kind: "initials", color: "#4f46e5" },
  }), true);
  assert.equal(isProfileDraftDirty(saved, {
    name: "Alice", bio: "Researcher", email: "alice@example.com", lang: "en",
    avatar: { kind: "initials", color: "#10b981" },
  }), true);
  assert.equal(isProfileDraftDirty(saved, {
    name: "Alice", bio: "Researcher", email: "alice@example.com", lang: "en",
    avatar: { kind: "image", blob: {} },
  }), true);
});

