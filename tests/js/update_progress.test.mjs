// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Update and restart": the download progress as the app reports it
// (src-tauri/src/update_progress.rs), for the web About page
// (web/js/desktop-update-model.js) and the app's settings window
// (desktop/ui/update-progress-model.js, same model, its own strings).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import * as web from "../../ark_studio/web/js/desktop-update-model.js";
import * as ui from "../../ark_studio/desktop/ui/update-progress-model.js";

const MB = 1024 * 1024;
const models = [["web", web, "about.update."], ["desktop ui", ui, "about."]];

for (const [name, m, prefix] of models) {
  test(`${name}: nothing to show while idle or outside the app`, () => {
    assert.equal(m.progressView(null), null);
    assert.equal(m.progressView(undefined), null);
    assert.equal(m.progressView({ phase: "idle" }), null);
    assert.equal(m.progressView({ phase: "something" }), null);
    assert.equal(m.progressBusy(null), false);
  });

  test(`${name}: size, percent and speed while downloading`, () => {
    const view = m.progressView({ phase: "downloading", version: "v2.1.8", downloaded: 12.3 * MB, total: 48 * MB, speed: 2.4 * MB, error: "" });
    assert.equal(view.phase, "downloading");
    assert.equal(view.percent, 25);
    assert.equal(view.size, "12.3 / 48.0 MB · 25%");
    assert.equal(view.speed, "2.4 MB/s");
    assert.deepEqual(view.label, [`${prefix}installing`, {}]);
    assert.equal(m.progressBusy({ phase: "downloading" }), true);
    const quarter = m.progressView({ phase: "downloading", downloaded: 12.5 * MB, total: 48 * MB });
    assert.equal(quarter.size, "12.5 / 48.0 MB · 26%");
    assert.equal(quarter.speed, "");
  });

  test(`${name}: the unit follows the total`, () => {
    assert.equal(m.progressView({ phase: "downloading", downloaded: 300 * 1024, total: 900 * 1024 }).size, "300 / 900 KB · 33%");
    assert.equal(m.progressView({ phase: "downloading", downloaded: 0.5 * 1024 * MB, total: 1.2 * 1024 * MB }).size,
      "0.50 / 1.20 GB · 41%");
    // More than announced: capped at the total.
    assert.equal(m.progressView({ phase: "downloading", downloaded: 50 * MB, total: 48 * MB }).size, "48.0 / 48.0 MB · 100%");
    assert.equal(m.formatBytes(0), "0 KB");
    assert.equal(m.formatBytes(-5), "0 KB");
    assert.equal(m.formatBytes(512), "1 KB");
    assert.equal(m.formatBytes(3.26 * MB), "3.3 MB");
  });

  test(`${name}: unknown total is indeterminate`, () => {
    const view = m.progressView({ phase: "downloading", downloaded: 5 * MB, total: null, speed: 800 * 1024 });
    assert.equal(view.percent, null);
    assert.equal(view.size, "5.0 MB");
    assert.equal(view.speed, "800 KB/s");
    const start = m.progressView({ phase: "downloading", downloaded: 0, total: 0 });
    assert.equal(start.percent, null);
    assert.equal(start.size, "");
    assert.equal(m.updateProgress({ phase: "downloading", total: "abc" }).total, null);
  });

  test(`${name}: installing, then the failure with its message`, () => {
    const installing = m.progressView({ phase: "installing", downloaded: 48 * MB, total: 48 * MB, speed: 99 });
    assert.equal(installing.percent, 100);
    assert.equal(installing.speed, "");
    assert.deepEqual(installing.label, [`${prefix}installing_now`, {}]);
    assert.equal(m.progressBusy({ phase: "installing" }), true);
    const failed = m.progressView({ phase: "failed", error: "connection reset" });
    assert.equal(failed.error, "connection reset");
    assert.deepEqual(failed.label, [`${prefix}install_failed`, { error: "connection reset" }]);
    assert.equal(m.progressBusy({ phase: "failed" }), false);
  });

  test(`${name}: redraws at most every 150 ms, phase changes at once`, () => {
    const throttle = m.progressThrottle(150);
    const down = { phase: "downloading" };
    assert.equal(throttle.due(down, 1000), true);
    assert.equal(throttle.due(down, 1100), false);
    assert.equal(throttle.due(down, 1149), false);
    assert.equal(throttle.due(down, 1150), true);
    assert.equal(throttle.due({ phase: "installing" }, 1160), true);
    assert.equal(throttle.due({ phase: "failed" }, 1161), true);
    assert.equal(throttle.due({ phase: "failed" }, 1162), false);
    let drawn = 0;
    const steady = m.progressThrottle(150);
    for (let at = 0; at < 1000; at += 10) if (steady.due(down, at)) drawn += 1;
    assert.equal(drawn, 7);
  });
}

test("both models share the same code apart from their strings", async () => {
  const body = (src) => src.slice(src.indexOf("const PHASES")).replaceAll("about.update.", "about.");
  const [a, b] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/desktop-update-model.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/desktop/ui/update-progress-model.js", import.meta.url), "utf8"),
  ]);
  assert.equal(body(b), body(a));
});

test("the app, its shell and the pages are wired together", async () => {
  const read = (path) => readFile(new URL(`../../ark_studio/${path}`, import.meta.url), "utf8");
  const [lib, updaterCmds, build, bundled, shell, about, update, settings, html, uiI18n, en, zh] = await Promise.all([
    read("desktop/src-tauri/src/lib.rs"), read("desktop/src-tauri/src/commands_updater.rs"), read("desktop/src-tauri/build.rs"),
    read("desktop/src-tauri/capabilities/bundled.json"), read("desktop/src-tauri/src/shell.js"),
    read("web/js/about.js"), read("web/js/desktop-update.js"), read("desktop/ui/settings.js"),
    read("desktop/ui/index.html"), read("desktop/ui/i18n.js"), read("web/js/i18n-en.js"), read("web/js/i18n-zh.js"),
  ]);
  assert.match(build, /"update_progress"/);
  assert.match(bundled, /"allow-update-progress"/);
  assert.match(lib, /"allow-update-progress"/);
  assert.match(updaterCmds, /update\.download\(on_chunk, on_finish\)/);
  assert.match(updaterCmds, /__ARK_UPDATE_PROGRESS__/);
  assert.match(shell, /"__ARK_UPDATE_PROGRESS__"/);
  assert.match(shell, /ark:desktop-update-progress/);
  assert.match(shell, /updateProgress: function \(\) \{ return invoke\("update_progress"\); \}/);
  assert.match(update, /export const PROGRESS_EVENT = "ark:desktop-update-progress"/);
  assert.match(about, /watchUpdateProgress\(hub,/);
  assert.match(settings, /invoke\("update_progress"\)/);
  assert.match(settings, /"ark:desktop-update-progress"/);
  for (const id of ["update-progress", "update-progress-bar", "update-progress-fill", "update-progress-size", "update-progress-speed"]) {
    assert.match(html, new RegExp(`id="${id}"`));
  }
  for (const key of ["about.installing_now", "about.retry"]) assert.equal(uiI18n.split(`"${key}"`).length - 1, 2, key);
  for (const key of ["about.update.installing_now", "about.update.retry"]) {
    assert.match(en, new RegExp(`"${key.replaceAll(".", "\\.")}"`));
    assert.match(zh, new RegExp(`"${key.replaceAll(".", "\\.")}"`));
  }
});
