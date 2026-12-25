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

const HIDDEN_ANCESTOR = ".settings-tab-pane.hidden, .hidden, [hidden], .view-hidden, .search-hidden";

function hasHiddenClass(node) {
  const cls = node?.classList;
  if (!cls || typeof cls.contains !== "function") return false;
  return cls.contains("hidden") || cls.contains("view-hidden") || cls.contains("search-hidden");
}

function isNodeHidden(node) {
  if (!node || typeof node !== "object") return false;
  if (node.hidden === true || hasHiddenClass(node)) return true;
  if (typeof node.closest === "function") return Boolean(node.closest(HIDDEN_ANCESTOR));
  for (let cur = node.parentElement; cur; cur = cur.parentElement) {
    if (cur.hidden === true || hasHiddenClass(cur)) return true;
  }
  return false;
}

function isInClosedDetails(node) {
  if (!node || typeof node !== "object") return false;
  if (typeof node.closest === "function") {
    for (let details = node.closest("details"); details; details = details.parentElement?.closest?.("details")) {
      if (!details.open) return true;
    }
    return false;
  }
  for (let cur = node; cur; cur = cur.parentElement) {
    if (String(cur.tagName || "").toUpperCase() === "DETAILS" && !cur.open) return true;
  }
  return false;
}

function isUnfocusedAutofill(target) {
  if (!target || typeof target.matches !== "function") return false;
  let autofilled = false;
  for (const selector of [":-webkit-autofill", ":autofill"]) {
    try {
      if (target.matches(selector)) { autofilled = true; break; }
    } catch { /* unsupported pseudo-class in this engine */ }
  }
  if (!autofilled) return false;
  const active = target.ownerDocument?.activeElement
    ?? (typeof document !== "undefined" ? document.activeElement : null);
  return active !== target;
}

/**
 * True when an input/change event should be ignored by Settings dirty tracking:
 * target/container lives in a hidden tab pane or hidden ancestor, inside a
 * closed <details>, or on an unfocused browser-autofilled input (T-0963).
 */
export function isHiddenOrAutofillEvent(event, container = null) {
  const target = event?.target || null;
  const scope = container || event?.currentTarget || null;
  if (isNodeHidden(target) || isNodeHidden(scope)) return true;
  if (isInClosedDetails(target) || isInClosedDetails(scope)) return true;
  if (isUnfocusedAutofill(target)) return true;
  return false;
}

/** Compares live Profile form fields + avatar draft against the loaded saved profile. */
export function isProfileDraftDirty(profile, { name, bio, email, lang, defaultLang = "", avatar = null } = {}) {
  if (!profile) return false;
  if (String(name || "").trim() !== String(profile.display_name || "").trim()) return true;
  if (String(bio || "").trim() !== String(profile.bio || "").trim()) return true;
  if (String(email || "").trim() !== String(profile.email || "").trim()) return true;
  if (String(lang || "") !== String(profile.prefs?.lang || defaultLang || "")) return true;
  if (!avatar) return false;
  if (avatar.blob) return true;
  const savedKind = profile.avatar?.kind === "image" ? "image" : "initials";
  if (avatar.kind !== savedKind) return true;
  if (savedKind === "initials" && (avatar.color || "") !== (profile.avatar?.color || "")) return true;
  return false;
}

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
