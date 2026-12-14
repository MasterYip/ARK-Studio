// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// What a paired phone may call (mobile-scope-model.js) matches the server's
// guard (routes_mobile.go).  Run with: node --test tests/js/mobile_scope_model.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { PHONE_GETS, PHONE_PREFIXES, phoneMayCall } from "../../ark_studio/web/js/mobile-scope-model.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const GO = fs.readFileSync(path.join(ROOT, "ark_studio/server/internal/server/routes_mobile_guards.go"), "utf8");
const strings = (text) => [...text.matchAll(/"(\/api\/[^"]*)"/g)].map((m) => m[1]);

test("the phone lists equal the server's", () => {
  const prefixes = GO.match(/mobileDevicePrefixes = \[\]string\{([\s\S]*?)\}/)[1];
  assert.deepEqual([...PHONE_PREFIXES].sort(), strings(prefixes).sort());
  const gets = GO.match(/mobileScopedGet = map\[string\]bool\{([\s\S]*?)\n\)/)[1];
  const goGets = strings(gets);
  if (/notificationsPath:\s*true/.test(gets)) goGets.push("/api/notifications");
  assert.deepEqual([...PHONE_GETS].sort(), goGets.sort());
});

test("phoneMayCall follows the server's rules", () => {
  for (const [route, method] of [["/api/bootstrap", "GET"], ["/api/units/T-0001", "PATCH"], ["/api/project/overview?x=1", "GET"],
    ["/api/projects", "GET"], ["/api/projects/open", "POST"], ["/api/me", "POST"], ["/api/users/bob/avatar", "GET"],
    ["/api/mobile/session", "GET"], ["/api/health", "GET"], ["/index.html", "GET"],
    // The desktop's work: Needs you, My Board, messages to agents, the Inbox.
    ["/api/needs/replies", "GET"], ["/api/needs/seen", "POST"], ["/api/me/board?project=p", "GET"],
    ["/api/auto-approval/config", "GET"], ["/api/auto-approval/config", "PATCH"],
    ["/api/auto-approval/preferences/suggest", "POST"], ["/api/auto-approval/records/aa_1/undo", "POST"],
    ["/api/agent-messages", "POST"], ["/api/agent-conversations/thread", "GET"], ["/api/reviews/RG-1/decide", "POST"],
    ["/api/inbox", "GET"], ["/api/inbox/items/7/accept", "POST"], ["/api/worktrees", "GET"]]) {
    assert.equal(phoneMayCall(route, method), true, `${method} ${route}`);
  }
  for (const [route, method] of [["/api/settings/effective", "GET"], ["/api/providers", "GET"], ["/api/personal/agent-tokens", "GET"],
    ["/api/org/users", "GET"], ["/api/projects", "POST"], ["/api/me/password", "POST"],
    ["/api/open", "POST"], ["/api/users/bob/avatar", "POST"], ["/api/projectsx", "GET"], ["/api/remote/info", "GET"],
    ["/api/personal/inbox-tokens", "GET"], ["/api/needsx", "GET"]]) {
    assert.equal(phoneMayCall(route, method), false, `${method} ${route}`);
  }
});

test("a paired phone lists and uses the account's computers but cannot register one", () => {
  assert.equal(phoneMayCall("/api/workers"), true);
  assert.equal(phoneMayCall("/api/workers/w1/jobs", "POST"), true);
  assert.equal(phoneMayCall("/api/workers/w1/sync", "POST"), true);
  assert.equal(phoneMayCall("/api/workers/token", "POST"), false);
});
