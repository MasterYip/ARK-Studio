// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Agents are shown as "Person/SessionShortName" wherever an actor is named
// (agent_labels.go, agent-names.js).  A view that prints an agent actor by
// hand ("agent:" stripped, or actorLabel without the row's label) shows the
// bare person again, so the views are checked for those patterns.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const root = new URL("../../ark_studio/web/js/", import.meta.url);

function sources() {
  const out = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory()) { if (entry.name !== "vendor") walk(new URL(`${entry.name}/`, dir)); continue; }
      if (entry.name.endsWith(".js")) out.push([new URL(entry.name, dir), entry.name]);
    }
  };
  walk(root);
  return out;
}

// Where stripping "agent:" by hand is the fallback itself, owner-username
// extraction for avatars/search, or monogram seed generation.
const HELPERS = new Set(["agent-names.js", "components.js", "comments-model.js", "agent-conversation-model.js", "board-model.js",
  "support-model.js", "agent-messages-model.js", "feed-media.js", "submitter-model.js", "users.js"]);

test("views name agent actors through the label helpers", () => {
  const found = [];
  for (const [url, name] of sources()) {
    const text = readFileSync(url, "utf8");
    text.split("\n").forEach((line, i) => {
      const where = `${name}:${i + 1}`;
      // actorLabel(x.actor) without the label: activity rows carry actor_label.
      if (/actorLabel\(\s*[\w.?]+\.actor\s*\)/.test(line)) found.push(`${where} actorLabel without label`);
      // "agent:" stripped in a view.
      if (!HELPERS.has(name) && /replace\(\/\^agent:\/|\.slice\(6\)/.test(line) && /agent/.test(line)) found.push(`${where} strips agent:`);
      // Reply authors printed without author_label.
      if (/author_name \|\| (?:item|reply|r)\.author\b/.test(line) && !/author_label/.test(line)) found.push(`${where} author_name without author_label`);
    });
  }
  assert.deepEqual(found, []);
});
