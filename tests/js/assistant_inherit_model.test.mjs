// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/assistant_inherit_model.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const source = await readFile(new URL("../../ark_studio/web/js/assistant-inherit-model.js", import.meta.url), "utf8");
const mod = new vm.SourceTextModule(source, { identifier: "assistant-inherit-model.js" });
await mod.link(() => { throw new Error("assistant-inherit-model must stay dependency-free"); });
await mod.evaluate();
const m = mod.namespace;

test("unset personal Assistant fields stay empty and inherit live Global values", () => {
  const globalV1 = {
    base_url: "https://global-a.example/v1",
    model: "deepseek-v4.1-flash-1017",
    reasoning_effort: "high",
    sources: { base_url: "file", model: "file", reasoning_effort: "file" },
    has_key: true,
  };
  const personalEmpty = { scope: "assistant", values: {}, overrides: [], has_key: false, key_hint: "" };
  const effectiveV1 = {
    base_url: globalV1.base_url,
    model: globalV1.model,
    reasoning_effort: globalV1.reasoning_effort,
    has_key: true,
    key_hint: "sk-…1234",
    sources: { base_url: "global", model: "global", reasoning_effort: "global", api_key: "global" },
  };

  const modelSt1 = m.personalAssistantFieldState("model", {
    personal: personalEmpty, globalAssistant: globalV1, effectiveAssistant: effectiveV1,
  });
  assert.equal(modelSt1.ownValue, "");
  assert.equal(modelSt1.inherited, true);
  assert.equal(modelSt1.inheritedValue, "deepseek-v4.1-flash-1017");
  assert.equal(modelSt1.inheritedSource, "global");
  assert.equal(modelSt1.activeSource, "global");

  // When Global changes later, unset personal fields automatically follow the new Global value
  const globalV2 = {
    base_url: "https://global-b.example/v1",
    model: "glm-5",
    reasoning_effort: "medium",
    sources: { base_url: "file", model: "file", reasoning_effort: "file" },
    has_key: true,
  };
  const modelSt2 = m.personalAssistantFieldState("model", {
    personal: personalEmpty, globalAssistant: globalV2, effectiveAssistant: effectiveV1,
  });
  assert.equal(modelSt2.ownValue, "");
  assert.equal(modelSt2.inherited, true);
  assert.equal(modelSt2.inheritedValue, "glm-5");
  assert.equal(modelSt2.inheritedSource, "global");

  const effortSt2 = m.personalAssistantFieldState("reasoning_effort", {
    personal: personalEmpty, globalAssistant: globalV2, effectiveAssistant: effectiveV1,
  });
  assert.equal(effortSt2.ownValue, "");
  assert.equal(effortSt2.inheritedValue, "medium");
});

test("project layer overrides global for personal inheritance, while personal override still tracks parent underneath", () => {
  const globalAssistant = {
    base_url: "https://global.example/v1",
    model: "global-model",
    reasoning_effort: "high",
    sources: { base_url: "file", model: "file", reasoning_effort: "file" },
  };
  const projectAssistant = {
    model: "project-model",
  };
  const personal = {
    values: { model: "my-personal-model" },
    has_key: true,
    key_hint: "sk-…9999",
  };

  // Model has personal override, but inheritedValue underneath still reflects live project value
  const modelSt = m.personalAssistantFieldState("model", { personal, projectAssistant, globalAssistant });
  assert.equal(modelSt.ownValue, "my-personal-model");
  assert.equal(modelSt.inherited, false);
  assert.equal(modelSt.activeSource, "personal");
  assert.equal(modelSt.inheritedValue, "project-model");
  assert.equal(modelSt.inheritedSource, "project");

  // base_url is unset in both personal and project -> inherits global
  const baseSt = m.personalAssistantFieldState("base_url", { personal, projectAssistant, globalAssistant });
  assert.equal(baseSt.ownValue, "");
  assert.equal(baseSt.inherited, true);
  assert.equal(baseSt.inheritedValue, "https://global.example/v1");
  assert.equal(baseSt.inheritedSource, "global");

  // Project Assistant itself inherits global for unset fields and marks project for set fields
  const projBase = m.projectAssistantFieldState("base_url", { projectAssistant, globalAssistant });
  assert.equal(projBase.ownValue, "");
  assert.equal(projBase.inheritedValue, "https://global.example/v1");
  assert.equal(projBase.inheritedSource, "global");

  const projModel = m.projectAssistantFieldState("model", { projectAssistant, globalAssistant });
  assert.equal(projModel.ownValue, "project-model");
  assert.equal(projModel.inherited, false);
  assert.equal(projModel.activeSource, "project");
  assert.equal(projModel.inheritedValue, "global-model");
});

test("personalAssistantKeyState distinguishes own personal key from inherited key", () => {
  const inheritedOnly = m.personalAssistantKeyState({
    personal: { has_key: false, key_hint: "" },
    effectiveAssistant: { has_key: true, key_hint: "sk-…glob", sources: { api_key: "global" } },
  });
  assert.equal(inheritedOnly.ownHasKey, false);
  assert.equal(inheritedOnly.inheritedHasKey, true);
  assert.equal(inheritedOnly.inheritedSource, "global");
  assert.equal(inheritedOnly.inheritedHint, "sk-…glob");

  const ownKey = m.personalAssistantKeyState({
    personal: { has_key: true, key_hint: "sk-…mine" },
    effectiveAssistant: { has_key: true, key_hint: "sk-…mine", sources: { api_key: "personal" } },
  });
  assert.equal(ownKey.ownHasKey, true);
  assert.equal(ownKey.ownHint, "sk-…mine");
  assert.equal(ownKey.activeSource, "personal");
});

test("T-0597 permission_mode defaults to read_write, inherits global/project, and is wired in settings views", async () => {
  assert.equal(m.ASSISTANT_DEFAULTS.permission_mode, "read_write");

  const defSt = m.personalAssistantFieldState("permission_mode", {});
  assert.equal(defSt.ownValue, "");
  assert.equal(defSt.inheritedValue, "read_write");
  assert.equal(defSt.inheritedSource, "default");

  const globSt = m.personalAssistantFieldState("permission_mode", {
    personal: { values: {} },
    globalAssistant: { permission_mode: "read_only", sources: { permission_mode: "file" } },
  });
  assert.equal(globSt.inheritedValue, "read_only");
  assert.equal(globSt.inheritedSource, "global");

  const persSt = m.personalAssistantFieldState("permission_mode", {
    personal: { values: { permission_mode: "full_access" } },
    globalAssistant: { permission_mode: "read_only", sources: { permission_mode: "file" } },
  });
  assert.equal(persSt.ownValue, "full_access");
  assert.equal(persSt.activeSource, "personal");
  assert.equal(persSt.inheritedValue, "read_only");

  const modelsModalSrc = await readFile(new URL("../../ark_studio/web/js/assistant-models-modal.js", import.meta.url), "utf8");
  const panelSrc = await readFile(new URL("../../ark_studio/web/js/views/assistant-settings-panel.js", import.meta.url), "utf8");
  const serverSettingsSrc = await readFile(new URL("../../ark_studio/web/js/views/server-settings.js", import.meta.url), "utf8");
  assert.match(modelsModalSrc, /data-assistant-permission-mode/);
  assert.match(modelsModalSrc, /data-server-assistant-permission-mode/);
  assert.match(panelSrc, /permission_mode:\s*draft\.permission_mode/);
  assert.match(serverSettingsSrc, /permission_mode:\s*draft\.permission_mode/);
});
