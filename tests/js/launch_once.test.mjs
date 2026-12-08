// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/launch_once.test.mjs
// One click, one session (2026-11-30): modal actions run once at a time
// (single-flight.js, used by components.js openModal), and the launch
// dialog sends one client_request_id for all clicks of the dialog.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const web = new URL("../../ark_studio/web/js/", import.meta.url);
const context = vm.createContext({});
const mod = new vm.SourceTextModule(await readFile(new URL("single-flight.js", web), "utf8"), { context });
await mod.link(() => { throw new Error("single-flight.js has no imports"); });
await mod.evaluate();
const { singleFlight, newRequestId } = mod.namespace;

test("a second click while the first run is pending does not run again", async () => {
  let runs = 0;
  let release;
  const click = singleFlight(() => { runs += 1; return new Promise((resolve) => { release = resolve; }); });
  const first = click();
  const second = click();
  const enter = click();
  assert.equal(runs, 1);
  release(true);
  assert.equal(await first, true);
  assert.equal(await second, true);
  assert.equal(await enter, true);
  click();
  assert.equal(runs, 2, "after the run, a new click runs again");
  release(false);
});

test("a failed run frees the button", async () => {
  let runs = 0;
  const click = singleFlight(async () => { runs += 1; throw new Error("502"); });
  await assert.rejects(click(), /502/);
  await assert.rejects(click(), /502/);
  assert.equal(runs, 2);
});

test("request ids are distinct and accepted by the server pattern", () => {
  const pattern = /^[A-Za-z0-9._:-]{8,80}$/; // reClientRequestID in launch_once.go
  const ids = new Set(Array.from({ length: 200 }, () => newRequestId()));
  assert.equal(ids.size, 200);
  for (const id of ids) assert.match(id, pattern);
});

test("openModal guards its actions; the launch dialog sends one id per dialog", async () => {
  const components = await readFile(new URL("components.js", web), "utf8");
  assert.match(components, /onclick: singleFlight\(async \(e\) => \{\s*if \(action\.onClick\) \{\s*btn\.disabled = true;/);
  const tasks = await readFile(new URL("views/tasks.js", web), "utf8");
  const dialog = tasks.slice(tasks.indexOf("const clientRequestId = newRequestId();\n  const launchAction"));
  assert.ok(dialog.length > 0, "the id is made once, before the action");
  const action = dialog.slice(0, dialog.indexOf("openModal({"));
  assert.match(action, /client_request_id: clientRequestId/);
  assert.doesNotMatch(action.slice(action.indexOf("onClick")), /newRequestId\(/, "no new id per click");
  assert.match(tasks, /if \(startingTasks\.has\(uid\)\) return;/);
  const sw = await readFile(new URL("../sw.js", web), "utf8");
  assert.match(sw, /"\.\/js\/single-flight\.js"/);
});
