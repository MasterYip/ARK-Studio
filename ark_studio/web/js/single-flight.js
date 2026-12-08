// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// One run at a time for a button whose action is async (the modal actions
// in components.js): a second click, Enter or Ctrl+Enter while the first
// run is pending is ignored.  A slow 启动会话 used to start two sessions.
// No DOM and no imports (tests load it in a bare VM).

/** Wrap `fn` so calls while a previous call is pending return that call's promise. */
export function singleFlight(fn) {
  let pending = null;
  return function run(...args) {
    if (pending) return pending;
    pending = (async () => {
      try { return await fn.apply(this, args); } finally { pending = null; }
    })();
    return pending;
  };
}

/** A client request id (POST /api/agent-sessions client_request_id): the
 * server starts one session per id, so every click of one dialog sends the
 * same id. */
export function newRequestId(random = Math.random, now = Date.now) {
  let tail = "";
  while (tail.length < 12) tail += Math.floor(random() * 36).toString(36);
  return `req-${now().toString(36)}-${tail.slice(0, 12)}`;
}
