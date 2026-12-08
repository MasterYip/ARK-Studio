// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/mobile_tunnel_model.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const source = await readFile(new URL("../../ark_studio/web/js/mobile-tunnel-model.js", import.meta.url), "utf8");
const module = new vm.SourceTextModule(source, { identifier: "mobile-tunnel-model.js" });
await module.link(() => { throw new Error("mobile-tunnel-model must stay dependency-free"); });
await module.evaluate();
const m = module.namespace;

test("tunnel state labels and polling", () => {
  assert.deepEqual({ ...m.tunnelStateView({ state: "running" }) }, { key: "settings.tunnel.state_running", tone: "ok" });
  assert.equal(m.tunnelStateView({ state: "error" }).tone, "bad");
  assert.equal(m.tunnelStateView({ state: "weird" }).key, "settings.tunnel.state_off");
  assert.equal(m.tunnelStateView(null).key, "settings.tunnel.state_off");
  assert.equal(m.tunnelBusy({ enabled: true, state: "downloading" }), true);
  assert.equal(m.tunnelBusy({ enabled: true, state: "running" }), false);
  assert.equal(m.tunnelBusy({ enabled: false, state: "starting" }), false);
});

test("tunnelPromptState prompts only for local ARK without a public/tunnel URL", () => {
  const loopback = { mode: "loopback", loopback_only: true, public_url: null, pairing_auto: false };
  const pub = { mode: "public", loopback_only: false, public_url: "https://ark.example.com", pairing_auto: true };
  // Local loopback with tunnel off -> prompt to enable
  assert.equal(m.tunnelPromptState(loopback, { available: true, enabled: false, state: "off", url: "" }, { local: true }), "enable");
  assert.equal(m.tunnelPromptState(loopback, null, { local: false, hostname: "127.0.0.1" }), "enable");
  // Tunnel starting -> show starting state
  assert.equal(m.tunnelPromptState(loopback, { available: true, enabled: true, state: "starting", url: "" }, { local: true }), "starting");
  assert.equal(m.tunnelPromptState(loopback, { available: true, enabled: true, state: "downloading", url: "" }, { local: true }), "starting");
  // Tunnel already running or explicit public URL -> no prompt
  assert.equal(m.tunnelPromptState(loopback, { available: true, enabled: true, state: "running", url: "https://a.trycloudflare.com" }, { local: true }), "none");
  assert.equal(m.tunnelPromptState(pub, { available: true, enabled: false, state: "off", url: "" }, { local: true }), "none");
  // Remote server -> never prompt
  assert.equal(m.tunnelPromptState(loopback, { available: false, enabled: false, state: "off", url: "" }, { local: true }), "none");
  assert.equal(m.tunnelPromptState(loopback, { available: true, enabled: false, state: "off", url: "" }, { local: false, hostname: "ark.example.com" }), "none");
});

test("re-link notice only after the address changed", () => {
  const base = { state: "running", url: "https://b.trycloudflare.com/", relink_code: "b-c-d-e", relink_qr_svg: "<svg/>" };
  assert.equal(m.relinkNotice(base), null);
  assert.equal(m.relinkNotice({ ...base, previous_url: base.url }), null);
  assert.equal(m.relinkNotice({ ...base, previous_url: "https://a.trycloudflare.com/", state: "starting" }), null);
  const n = m.relinkNotice({ ...base, previous_url: "https://a.trycloudflare.com/" });
  assert.equal(n.code, "b-c-d-e");
  assert.equal(n.previous, "https://a.trycloudflare.com/");
});

test("re-link input: short code or address", () => {
  assert.equal(m.relinkBaseFromInput(" Able-Baker-Charlie-Delta "), "https://able-baker-charlie-delta.trycloudflare.com/");
  assert.equal(m.relinkBaseFromInput("https://x-y.trycloudflare.com/#relink=abc"), "https://x-y.trycloudflare.com/");
  assert.equal(m.relinkBaseFromInput("ark.example.com"), "https://ark.example.com/");
  assert.equal(m.relinkBaseFromInput("http://insecure.example.com"), "");
  assert.equal(m.relinkBaseFromInput("nodots"), "");
  assert.equal(m.relinkBaseFromInput(""), "");
});

test("awaitConfirmedClaim polls until the computer confirms", async () => {
  const first = { pending: true, claim_id: "c1", claim_secret: "s1", confirm_code: "123456", expires_in: 180, poll_after: 2 };
  const replies = [{ pending: true, confirm_code: "123456", expires_in: 170 }, { mobile_token: "arkm_x" }];
  const posts = [];
  const shown = [];
  const out = await m.awaitConfirmedClaim(first, "arkp_code", {
    post: async (path, body) => { posts.push([path, body]); return replies.shift(); },
    onPending: (code, left) => shown.push([code, left]),
    sleep: async () => {},
  });
  assert.equal(out.mobile_token, "arkm_x");
  assert.equal(posts.length, 2);
  assert.deepEqual(posts[0], ["api/mobile/pair/claim/status", { code: "arkp_code", claim_id: "c1", claim_secret: "s1" }]);
  assert.deepEqual(shown[0], ["123456", 180]);
});

test("awaitConfirmedClaim stops when cancelled and passes errors on", async () => {
  const first = { pending: true, claim_id: "c1", claim_secret: "s1", confirm_code: "1", expires_in: 180 };
  const sent = [];
  await assert.rejects(m.awaitConfirmedClaim(first, "c", {
    post: async (path, body) => { sent.push(body); return { pending: true }; }, sleep: async () => {}, isCancelled: () => true,
  }), (err) => err.cancelled === true);
  assert.deepEqual(sent, [{ claim_id: "c1", claim_secret: "s1", cancel: true }]);
  await assert.rejects(m.awaitConfirmedClaim(first, "c", {
    post: async () => { throw Object.assign(new Error("declined"), { code: "PAIRING_REJECTED" }); }, sleep: async () => {},
  }), (err) => err.code === "PAIRING_REJECTED");
  // A server without confirmation answers with the token at once.
  assert.deepEqual(await m.awaitConfirmedClaim({ mobile_token: "t" }, "c", { post: async () => null }), { mobile_token: "t" });
});

test("mobilePairingFlowState drives the 4-step local flow and skips Step 1 when ready or remote", () => {
  const loopback = { mode: "loopback", loopback_only: true, public_url: null, pairing_auto: false };
  const cfReady = { mode: "public", loopback_only: false, public_url: "https://a.trycloudflare.com", pairing_auto: true, pairing_source: "cf_tunnel" };
  const remotePub = { mode: "public", loopback_only: false, public_url: "https://ark.example.com", pairing_auto: true, pairing_source: "public_url" };

  // Local loopback, tunnel off -> Step 1 shown (enable), Step 4 shown
  const off = m.mobilePairingFlowState(loopback, { available: true, enabled: false, state: "off", url: "" }, [], { local: true });
  assert.equal(off.showTunnelStep, true);
  assert.equal(off.tunnelStarting, false);
  assert.equal(off.tunnelError, false);
  assert.equal(off.showConfirmStep, true);

  // Downloading / starting -> Step 1 shows inline progress
  const dl = m.mobilePairingFlowState(loopback, { available: true, enabled: true, state: "downloading", url: "" }, [], { local: true });
  assert.equal(dl.showTunnelStep, true);
  assert.equal(dl.tunnelStarting, true);

  // Error -> Step 1 shows inline error + retry
  const err = m.mobilePairingFlowState(loopback, { available: true, enabled: true, state: "error", url: "", error: "boom" }, [], { local: true });
  assert.equal(err.showTunnelStep, true);
  assert.equal(err.tunnelError, true);

  // Tunnel running -> Step 1 automatically skipped; relink notice surfaced if URL changed
  const running = m.mobilePairingFlowState(
    cfReady,
    { available: true, enabled: true, state: "running", url: "https://b.trycloudflare.com/", previous_url: "https://a.trycloudflare.com/", relink_code: "b", relink_qr_svg: "<svg/>" },
    [],
    { local: true },
  );
  assert.equal(running.showTunnelStep, false);
  assert.equal(running.tunnelReady, true);
  assert.equal(running.showConfirmStep, true);
  assert.equal(running.relink?.code, "b");

  // Remote public server -> Step 1 skipped, Step 4 hidden unless pending claims exist
  const remote = m.mobilePairingFlowState(remotePub, { available: false }, [], { local: false, hostname: "ark.example.com" });
  assert.equal(remote.showTunnelStep, false);
  assert.equal(remote.tunnelReady, true);
  assert.equal(remote.showConfirmStep, false);

  const remotePending = m.mobilePairingFlowState(remotePub, { available: false }, [{ id: "c1" }], { local: false, hostname: "ark.example.com" });
  assert.equal(remotePending.showConfirmStep, true);
});

test("tunnelPollIntervalMs and pendingPollIntervalMs tune polling cadence cleanly", () => {
  assert.equal(m.tunnelPollIntervalMs({ available: true, enabled: true, state: "downloading" }), 2000);
  assert.equal(m.tunnelPollIntervalMs({ available: true, enabled: true, state: "starting" }), 2000);
  assert.equal(m.tunnelPollIntervalMs({ available: true, enabled: true, state: "restarting" }), 2000);
  assert.equal(m.tunnelPollIntervalMs({ available: true, enabled: true, state: "running" }), 5000);
  assert.equal(m.tunnelPollIntervalMs({ available: true, enabled: false, state: "off" }), 0);
  assert.equal(m.tunnelPollIntervalMs({ available: false, enabled: true, state: "running" }), 0);

  assert.equal(m.pendingPollIntervalMs({ active: false, pendingCount: 1 }), 0);
  assert.equal(m.pendingPollIntervalMs({ active: true, pendingCount: 1 }), 2000);
  assert.equal(m.pendingPollIntervalMs({ active: true, hasActiveQr: true }), 2000);
  assert.equal(m.pendingPollIntervalMs({ active: true, connection: { pairing_source: "cf_tunnel" } }), 2000);
  assert.equal(m.pendingPollIntervalMs({ active: true }), 5000);
});
