// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home "Run in an ARK session": the Run dialog opens with the card's prompt
// as its start option (no pasted prompt), for people who may start sessions.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { canRunInArk, runPrefill } from "../../ark_studio/web/js/prompt-run-model.js";
import { ARK_CONFIG_PROMPT, STARTER_PROMPTS, arkConfigEntry } from "../../ark_studio/web/js/starter-prompts.js";
import { entryWhen } from "../../ark_studio/web/js/prompt-library-model.js";

const WEB = new URL("../../ark_studio/web/", import.meta.url);
const read = (path) => readFile(new URL(path, WEB), "utf8");
const project = { id: "p1" };
const setup = STARTER_PROMPTS.find((p) => p.id === "setup");

test("writers and local mode may run a card in an ARK session", () => {
  assert.equal(canRunInArk({ project, session: { project_permission: "write" }, entry: setup }), true);
  assert.equal(canRunInArk({ project, session: { local: true }, entry: ARK_CONFIG_PROMPT }), true);
  assert.equal(canRunInArk({ project, session: { project_permission: "read" }, entry: setup }), false);
  assert.equal(canRunInArk({ project: { id: "ark-demo" }, session: { local: true }, entry: setup }), false);
  assert.equal(canRunInArk({ project: { id: "x", demo: true }, session: { local: true }, entry: setup }), false);
  assert.equal(canRunInArk({ project, session: { local: true }, entry: null }), false);
});

test("the prefill names the start option; a card outside the library brings its entry", () => {
  assert.deepEqual(runPrefill(setup), { start: "setup", reveal: "sidebar" });
  const ark = arkConfigEntry("server");
  assert.deepEqual(runPrefill(ark, { inLibrary: false }), { start: "ark-config", reveal: "sidebar", startEntry: ark });
});

test("when each starter prompt is run", () => {
  assert.equal(entryWhen(setup, "zh"), "每个项目、每个设备一次");
  assert.equal(entryWhen(setup, "en"), "Once per project and device");
  assert.equal(entryWhen(arkConfigEntry("server"), "zh"), "主服务器首次安装时配置一次");
  assert.equal(entryWhen(arkConfigEntry("local"), "en"), "Once, when ARK is first installed");
  assert.equal(entryWhen({ custom: true, when: "x" }, "en"), "");
});

test("Home wires the button to the Run dialog and the dialog takes the start", async () => {
  const home = await read("js/views/onboarding.js");
  assert.match(home, /"data-start-run": item\.id/);
  assert.match(home, /ctx\.openSessionLaunch\?\.\(runPrefill\(item, \{ inLibrary \}\)\)/);
  assert.doesNotMatch(home, /createSession/);
  const tasks = await read("js/views/tasks.js");
  assert.match(tasks, /\[\.\.\.extraStart, \.\.\.libraryEntries\(promptsData \|\| \{\}\)\]/);
  assert.match(tasks, /if \(prefill\.start && startChoices\.some\(\(o\) => o\.id === prefill\.start\)\)/);
  const sw = await read("sw.js");
  assert.ok(sw.includes('"./js/prompt-run-model.js"'));
  for (const file of ["js/i18n-en.js", "js/i18n-zh.js"]) {
    const text = await read(file);
    assert.match(text, /"start\.run": "/, file);
    assert.doesNotMatch(text, /"start\.subtitle": "[^"]*干活/, file);
  }
});
