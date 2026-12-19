// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0748: unsaved Settings edits survive repaints nobody asked for.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createSettingsKeep } from "../../ark_studio/web/js/settings-keep.js";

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
