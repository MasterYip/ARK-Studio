// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unsaved Settings edits survive a repaint (T-0748).  Rebuilding the Settings
// page drops every draft on it, so each path that repaints the mounted page
// goes through here:
//   - render(): a repaint nobody asked for (the window crosses the layout
//     breakpoint, a tablet turns) waits until nothing is unsaved;
//   - ask(): a switch the person makes (UI mode, language) asks first.
// No DOM, so Node tests cover it.

/** How long the page must stay clean before a postponed repaint runs. */
export const SETTLE_MS = 300;

/**
 * `page()`: the mounted Settings page ({mounted, dirty}) or null;
 * `confirm(kind)`: resolves true when the person accepts losing the edits.
 */
export function createSettingsKeep({ page, confirm, setTimer = setTimeout, clearTimer = clearTimeout }) {
  let pending = null; // { page, run }
  let timer = null;
  let accepted = 0; // inside a switch whose loss was accepted

  const current = () => {
    const shown = page();
    return shown?.mounted() ? shown : null;
  };
  const dirty = () => Boolean(current()?.dirty());

  function guard(run, { onCancel = null, kind = "leave" } = {}) {
    if (accepted || !dirty()) return false;
    Promise.resolve(confirm(kind)).then((ok) => {
      if (!ok) { onCancel?.(); return; }
      accepted += 1;
      try { run(); } finally { accepted -= 1; }
    });
    return true;
  }

  return {
    /** True when a question is shown; `run` then follows a yes. */
    guard,
    /** Runs `run` now, or after a yes when edits would be lost. */
    ask(run, onCancel = null) {
      if (!guard(run, { onCancel, kind: "switch" })) run();
    },
    /** Runs `run` now, or once the page has nothing unsaved. */
    render(run) {
      if (!accepted && dirty()) {
        pending = { page: current(), run };
        return undefined;
      }
      pending = null;
      return run();
    },
    /** The page's drafts were saved or discarded. */
    settled() {
      if (!pending) return;
      clearTimer(timer);
      timer = setTimer(() => {
        const waiting = pending;
        // Edited again: the next save or discard comes back here.
        if (!waiting || (waiting.page === current() && dirty())) return;
        pending = null;
        if (waiting.page === current()) waiting.run();
      }, SETTLE_MS);
    },
  };
}
