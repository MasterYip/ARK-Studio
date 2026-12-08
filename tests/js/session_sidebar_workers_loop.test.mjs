// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/session_sidebar_workers_loop.test.mjs
// 2.1.14 froze paired phones: the Sessions sidebar composer read the remote-PC
// list (GET /api/workers) from its paint while the list was "not loaded".  A
// paired phone is refused that call before any request goes out, the read
// failed, "not loaded" stayed true, and the repaint after the failure started
// the next read: an endless microtask loop that never let the page handle a
// tap.  A failed read must count as a read.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function load(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: name });
  await module.link(() => { throw new Error(`${name} must stay dependency-free`); });
  await module.evaluate();
  return module.namespace;
}

const model = await load("session-sidebar-model.js");
const macrotask = () => new Promise((resolve) => setImmediate(resolve));

// Like desktopOnlyError(): rejected before any network round trip.
const refusedOnPhone = async () => { const error = new Error("desktop only"); error.desktopOnly = true; throw error; };

test("a refused worker read is not restarted by the repaint after it (paired phone)", async () => {
  assert.equal(typeof model.createWorkerListLoader, "function", "the composer reads workers through createWorkerListLoader");
  let reads = 0;
  let paints = 0;
  const errors = [];
  const list = model.createWorkerListLoader({
    load: () => { reads += 1; return refusedOnPhone(); },
    onError: (error) => errors.push(error),
    // The composer repaints after every read, and the paint asks for the list.
    onSettled: () => { paints += 1; if (paints < 1000) list.ensure(); },
  });
  list.ensure();
  // A loop would stay in microtasks: one macrotask later it must be over.
  await macrotask();
  assert.equal(reads, 1, "one automatic read per sidebar");
  assert.equal(paints, 1);
  assert.equal(list.loading, false);
  assert.equal(list.tried, true);
  assert.equal(errors.length, 1);
  assert.equal(errors[0].desktopOnly, true);
  // More paints (every session tick repaints the composer) read nothing more.
  for (let i = 0; i < 5; i += 1) list.ensure();
  await macrotask();
  assert.equal(reads, 1);
});

test("explicit refresh reads again; reads never overlap; errors reach onError with the options", async () => {
  let reads = 0;
  let fail = true;
  let release;
  const seen = [];
  const list = model.createWorkerListLoader({
    load: () => { reads += 1; if (fail) return refusedOnPhone(); return new Promise((resolve) => { release = resolve; }); },
    onError: (_error, options) => seen.push(options),
    onSettled: () => { if (reads < 1000) list.ensure(); },
  });
  await list.refresh({ toastErr: true });
  assert.equal(reads, 1);
  assert.deepEqual(seen, [{ toastErr: true }], "the drawer's Refresh still reports its error");
  fail = false;
  const pending = list.refresh();
  assert.equal(list.loading, true);
  list.refresh();
  list.ensure();
  assert.equal(reads, 2, "no second read while one is on its way");
  release({ workers: [] });
  await pending;
  assert.equal(list.loading, false);
  assert.equal(reads, 2);
});

test("the sidebar composer reads workers only through the loader, never straight from a paint", async () => {
  const source = await readFile(new URL("../../ark_studio/web/js/session-sidebar.js", import.meta.url), "utf8");
  const paintOptions = source.slice(source.indexOf("function paintOptions("), source.indexOf("function paintComposer("));
  assert.ok(paintOptions.length > 0, "paintOptions found");
  // Statements of paintOptions itself (4-space indent), not its click handlers.
  assert.ok(!/^ {4}\S.*refreshWorkers\(/m.test(paintOptions), "painting must not start a worker read directly");
  assert.ok(/workerList\.ensure\(\)/.test(paintOptions), "painting asks the loader (one read per sidebar)");
  assert.ok(!/workersLoaded/.test(source), "no success-only 'loaded' flag gating automatic reads");
});
