// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Cloudflare Tunnel pairing: pure helpers shared by Settings › Mobile and the
// phone's claim flow (no DOM, no imports; tests/js/mobile_tunnel_model.test.mjs).

// Tunnel states from GET /api/mobile/tunnel → i18n key suffix and pill tone.
const STATES = {
  off: ["off", ""],
  starting: ["starting", "warn"],
  downloading: ["downloading", "warn"],
  restarting: ["restarting", "warn"],
  running: ["running", "ok"],
  error: ["error", "bad"],
  stopped: ["off", ""],
};

export function tunnelStateView(status) {
  const [key, tone] = STATES[status?.state] || STATES.off;
  return { key: `settings.tunnel.state_${key}`, tone };
}

// True while Settings should poll the tunnel (it is changing on its own).
export function tunnelBusy(status) {
  return Boolean(status?.enabled) && ["starting", "downloading", "restarting"].includes(status?.state);
}

function isLoopbackHost(hostname) {
  const host = String(hostname || "").toLowerCase().replace(/^\[|\]$/g, "");
  return host === "localhost" || host === "127.0.0.1" || host === "::1";
}

// Whether a local ARK window without an external/public URL should prompt the
// user to turn on the Cloudflare Tunnel before pairing a phone.
// Returns "enable" (tunnel off/errored), "starting" (tunnel starting up), or
// "none" (already reachable via public URL / running tunnel, or not local).
export function tunnelPromptState(connection, tunnel, { local = false, hostname = "" } = {}) {
  const isLocalWindow = Boolean(local || isLoopbackHost(hostname));
  if (!isLocalWindow) return "none";
  if (tunnel && tunnel.available === false) return "none";
  if (tunnel?.state === "running" && tunnel?.url) return "none";
  if (connection?.public_url) return "none";
  const lacksUrl = !connection || Boolean(connection.loopback_only) || !connection.pairing_auto;
  if (!lacksUrl) return "none";
  if (tunnel?.enabled && tunnelBusy(tunnel)) return "starting";
  return "enable";
}

// Self-contained Personal › Mobile 4-step flow state.
// Step 1 (tunnel) is shown only on local machines when the tunnel is not yet
// running; skipped automatically once running or on remote/public/LAN servers.
export function mobilePairingFlowState(connection, tunnel, pending = [], { local = false, hostname = "" } = {}) {
  const isLocalWindow = Boolean(local || isLoopbackHost(hostname));
  const promptKind = tunnelPromptState(connection, tunnel, { local, hostname });
  const tunnelInProgressOrError = isLocalWindow && tunnel?.available !== false
    && Boolean(tunnel?.enabled) && ["downloading", "starting", "restarting", "error"].includes(tunnel?.state);
  const showTunnelStep = promptKind !== "none" || tunnelInProgressOrError;
  const tunnelError = showTunnelStep && tunnel?.state === "error";
  const tunnelStarting = showTunnelStep && (promptKind === "starting" || tunnelBusy(tunnel));
  const pendingCount = Array.isArray(pending) ? pending.length : 0;
  const confirmRequired = tunnel?.require_confirm !== false;
  const showConfirmStep = pendingCount > 0
    || (confirmRequired && (
      connection?.pairing_source === "cf_tunnel"
      || Boolean(tunnel?.enabled)
      || tunnel?.state === "running"
      || (isLocalWindow && tunnel?.available !== false)
    ));
  return {
    promptKind,
    showTunnelStep,
    tunnelStarting,
    tunnelError,
    tunnelReady: !showTunnelStep && Boolean(connection?.pairing_auto),
    showConfirmStep,
    relink: relinkNotice(tunnel),
  };
}

// Polling interval (ms) for GET /api/mobile/tunnel inside Personal › Mobile:
// 2 s while downloading/starting/restarting, 5 s while running, 0 when idle.
export function tunnelPollIntervalMs(tunnel) {
  if (!tunnel || tunnel.available === false) return 0;
  if (tunnelBusy(tunnel)) return 2000;
  if (tunnel.enabled || tunnel.state === "running") return 5000;
  return 0;
}

// Polling interval (ms) for GET /api/mobile/pairs/pending while Mobile is active.
export function pendingPollIntervalMs({ active = false, pendingCount = 0, hasActiveQr = false, tunnel = null, connection = null } = {}) {
  if (!active) return 0;
  if (pendingCount > 0 || hasActiveQr || connection?.pairing_source === "cf_tunnel" || tunnel?.state === "running" || tunnel?.enabled) {
    return 2000;
  }
  return 5000;
}

// The re-link notice: shown when the tunnel's address changed since a phone
// may have paired (the previous address is known and differs).
export function relinkNotice(status) {
  if (!status || status.state !== "running" || !status.url || !status.previous_url) return null;
  if (status.previous_url === status.url) return null;
  return { previous: status.previous_url, url: status.url, code: status.relink_code || "", qr: status.relink_qr_svg || "" };
}

// A short re-link code ("able-baker-charlie-delta") or a pasted address →
// the tunnel's base URL, or "" when it is neither.
export function relinkBaseFromInput(input) {
  const text = String(input || "").trim().toLowerCase();
  if (!text) return "";
  if (/^[a-z0-9]+(?:-[a-z0-9]+)+$/.test(text)) return `https://${text}.trycloudflare.com/`;
  try {
    const url = new URL(text.includes("://") ? text : `https://${text}`);
    if (url.protocol !== "https:" || !url.hostname.includes(".")) return "";
    return `${url.origin}/`;
  } catch {
    return "";
  }
}

// Waits for the computer to confirm a pending claim (202 from
// /api/mobile/pair/claim). post(path, body) performs one request and returns
// the parsed reply; onPending(code, secondsLeft) updates the UI; sleep and
// isCancelled are injectable for tests. Resolves with the final claim reply
// (mobile_token) or throws the server's error.
export async function awaitConfirmedClaim(first, code, { post, onPending, sleep, isCancelled }) {
  let reply = first;
  const cancel = () => {
    post("api/mobile/pair/claim/status", { claim_id: first.claim_id, claim_secret: first.claim_secret, cancel: true })
      .catch(() => {});
    return Object.assign(new Error("cancelled"), { cancelled: true });
  };
  const pause = sleep || ((ms) => new Promise((resolve) => setTimeout(resolve, ms)));
  const deadline = Date.now() + Math.max(30, Number(first?.expires_in) || 180) * 1000;
  while (reply?.pending) {
    onPending?.(reply.confirm_code || first.confirm_code || "", Math.max(0, Number(reply.expires_in) || 0));
    if (isCancelled?.()) throw cancel();
    if (Date.now() > deadline) throw Object.assign(new Error("expired"), { code: "PAIRING_CONFIRM_EXPIRED" });
    await pause(Math.max(1, Number(reply.poll_after) || 2) * 1000);
    if (isCancelled?.()) throw cancel();
    reply = await post("api/mobile/pair/claim/status",
      { code, claim_id: first.claim_id, claim_secret: first.claim_secret });
  }
  return reply;
}
