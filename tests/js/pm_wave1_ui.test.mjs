// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";

import { sessionInfoFacts } from "../../ark_studio/web/js/session-model.js";

if (typeof globalThis.location === "undefined") {
  globalThis.location = { search: "", href: "http://127.0.0.1:8080/", origin: "http://127.0.0.1:8080", pathname: "/" };
}
if (typeof globalThis.localStorage === "undefined") {
  globalThis.localStorage = { getItem: () => null, setItem: () => {} };
}
if (typeof globalThis.document === "undefined") {
  globalThis.document = { baseURI: "http://127.0.0.1:8080/", documentElement: { lang: "en", dataset: {} } };
}
if (typeof globalThis.window === "undefined") {
  globalThis.window = globalThis;
}
if (typeof globalThis.navigator === "undefined") {
  globalThis.navigator = { language: "en-US" };
}

const { shortSessionLabel, formatLeaseRemaining, canForceReleaseCheckout } = await import("../../ark_studio/web/js/pm-wave1-ui.js");

const mockT = (k, vars = {}) => {
  if (k === "checkout.ttl_less_min") return "<1m";
  if (k === "checkout.ttl_mins") return `${vars.m}m`;
  if (k === "checkout.ttl_hours") return `${vars.h}h ${vars.m}m`;
  return k;
};

test("shortSessionLabel abbreviates long session IDs and keeps short ones", () => {
  assert.equal(shortSessionLabel("s_short"), "s_short");
  assert.equal(shortSessionLabel("s_2026121715191587c510"), "s_20261…87c510");
  assert.equal(shortSessionLabel(""), "");
});

test("formatLeaseRemaining formats sub-minute, minute, and hour leases", () => {
  const now = Date.parse("2026-12-18T02:00:00Z");
  assert.equal(formatLeaseRemaining({ expires_at: "2026-12-18T02:00:30Z" }, mockT, now), "<1m");
  assert.equal(formatLeaseRemaining({ expires_at: "2026-12-18T02:29:00Z" }, mockT, now), "29m");
  assert.equal(formatLeaseRemaining({ expires_at: "2026-12-18T03:15:00Z" }, mockT, now), "1h 15m");
});

test("canForceReleaseCheckout enforces manage_project capability when session is present", () => {
  assert.equal(canForceReleaseCheckout({ S: { session: { local: true } } }), true);
  assert.equal(canForceReleaseCheckout({ S: { session: { project_capabilities: { manage_project: true } } } }), true);
  assert.equal(canForceReleaseCheckout({ S: { session: { project_permission: "write", project_capabilities: { manage_project: false } } } }), false);
});

test("sessionInfoFacts includes Goal ancestry fact when session.start.ancestry is set", () => {
  const facts = sessionInfoFacts({
    id: "s_test",
    platform: "claude",
    start: {
      ancestry: {
        summary: "ARK_Develop > TP-0009 > T-0758 > T-0760 | Decisions: D-0647",
      },
    },
  });
  const anc = facts.find((f) => f.id === "ancestry");
  assert.ok(anc, "expected ancestry fact in sessionInfoFacts");
  assert.equal(anc.value, "ARK_Develop > TP-0009 > T-0758 > T-0760 | Decisions: D-0647");
});
