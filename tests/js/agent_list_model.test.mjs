// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  AGENT_IDS, AGENT_ENV_DEFAULT, projectListed, projectPayload, personalListed, addable, envNameList,
} from "../../ark_studio/web/js/agent-list-model.js";
import { ruleOutline } from "../../ark_studio/web/js/agent-rules-model.js";

test("project agents: listed means enabled; a missing entry is on, enabled:false is off", () => {
  assert.deepEqual(projectListed({}), AGENT_IDS);
  assert.deepEqual(projectListed(null), AGENT_IDS);
  const providers = { claude: { enabled: false }, codex: { env_names: ["OPENAI_API_KEY"], enabled: true }, dsh: { enabled: false } };
  assert.deepEqual(projectListed(providers), ["codex", "opencode", "cursor", "gemini", "antigravity"]);
  // Production shape: every agent switched off -> nothing listed.
  const allOff = Object.fromEntries(AGENT_IDS.map((id) => [id, { enabled: false }]));
  assert.deepEqual(projectListed(allOff), []);
  assert.deepEqual(addable(["codex"]), ["dsh", "claude", "opencode", "cursor", "gemini", "antigravity"]);
});

test("project payload: removed agents are stored off, listed ones on", () => {
  const payload = projectPayload({ claude: "ANTHROPIC_API_KEY, , EXTRA_KEY", codex: "  " });
  assert.deepEqual(payload.claude, { env_names: ["ANTHROPIC_API_KEY", "EXTRA_KEY"], enabled: true });
  assert.equal(payload.codex, null);
  for (const id of ["dsh", "opencode", "cursor", "gemini", "antigravity"]) assert.deepEqual(payload[id], { env_names: [], enabled: false }, id);
  // Round trip: what was saved lists the same agents again.
  const stored = Object.fromEntries(Object.entries(payload).filter(([, v]) => v));
  assert.deepEqual(projectListed(stored), ["claude", "codex"]);
  assert.deepEqual(envNameList(" A ,B,, "), ["A", "B"]);
  assert.equal(AGENT_ENV_DEFAULT.claude, "ANTHROPIC_API_KEY");
});

test("personal agents: listed when this person set something", () => {
  assert.deepEqual(personalListed({}), []);
  assert.deepEqual(personalListed({
    claude: { command: ["claude", "-p"] },
    codex: { env_hints: { OPENAI_API_KEY: "…abcd" } },
    gemini: { enabled: false },
    cursor: { command: "  " },
  }), ["claude", "codex", "gemini"]);
});

test("rule outline groups numbered rules by letter", () => {
  const lines = ["核心规则（规则 r-1）", "C1. one", "C2. two", "C12: twelve", "G1、guide", "  G3 three", "plain text"];
  assert.deepEqual(ruleOutline(lines), {
    groups: [{ prefix: "C", from: 1, to: 12, count: 3 }, { prefix: "G", from: 1, to: 3, count: 2 }],
    lines: 7,
  });
  assert.deepEqual(ruleOutline(null), { groups: [], lines: 0 });
});
