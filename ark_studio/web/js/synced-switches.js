// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// On/off preferences that follow a savable account (prefs.editor and
// prefs.experiments, settings/syncprefs.go) and are cached in this browser
// under their old localStorage keys.  The getters keep reading this cache
// synchronously; profile.js fills it from the account at sign-in (or uploads
// this browser's values once when the account has none) and saves each
// change.  Without an account that can save, the cache is all there is.
// Every switch is on unless set to "0".  Pure apart from the storage passed
// in: tested in Node (tests/js/synced_switches.test.mjs).

export const SYNCED_SWITCHES = Object.freeze({
  editor: Object.freeze({
    view_first: "ark.editor.viewFirst",
    auto_reveal: "ark.editor.autoReveal",
    sync_scroll: "ark.editor.syncScroll",
  }),
  experiments: Object.freeze({
    agent_messages: "ark.exp.agentMessages",
  }),
});

const local = () => (typeof localStorage === "undefined" ? null : localStorage);
let listener = null;

/** Whether a switch is on in `storage` (on unless "0"). */
export function switchOn(key, storage = local()) {
  try { return storage?.getItem(key) !== "0"; } catch { return true; }
}

/** The switches of a group this browser has set: `{name: bool}`. */
export function switchGroupValue(group, storage = local()) {
  const out = {};
  for (const [name, key] of Object.entries(SYNCED_SWITCHES[group] || {})) {
    let raw = null;
    try { raw = storage?.getItem(key) ?? null; } catch { /* storage unavailable */ }
    if (raw === "0") out[name] = false;
    else if (raw !== null) out[name] = true;
  }
  return out;
}

export function hasSwitchValues(group, storage = local()) {
  return Object.keys(switchGroupValue(group, storage)).length > 0;
}

/** Set a switch in this browser and tell the account (profile.js). */
export function writeSwitch(group, name, on, storage = local()) {
  const key = SYNCED_SWITCHES[group]?.[name];
  if (!key) return;
  try { storage?.setItem(key, on ? "1" : "0"); } catch { /* storage unavailable */ }
  listener?.(group, switchGroupValue(group, storage));
}

/**
 * Take the account's copy of a group (`{name: bool}`): its switches replace
 * this browser's, a missing one goes back to its default.  Returns the names
 * whose state changed.
 */
export function adoptSwitchGroup(group, value, storage = local()) {
  const changed = [];
  const source = value && typeof value === "object" && !Array.isArray(value) ? value : {};
  for (const [name, key] of Object.entries(SYNCED_SWITCHES[group] || {})) {
    const before = switchOn(key, storage);
    try {
      if (typeof source[name] === "boolean") storage?.setItem(key, source[name] ? "1" : "0");
      else storage?.removeItem(key);
    } catch { /* storage unavailable */ }
    if (switchOn(key, storage) !== before) changed.push(name);
  }
  return changed;
}

/**
 * Sign-in with an account that can save (profile.js): each group the
 * account has replaces this browser's copy; for a group it lacks, this
 * browser's set switches are returned to upload once (`{group: value}`).
 */
export function adoptSwitches(prefs, storage = local()) {
  const upload = {};
  for (const group of Object.keys(SYNCED_SWITCHES)) {
    if (prefs && Object.hasOwn(prefs, group)) adoptSwitchGroup(group, prefs[group], storage);
    else if (hasSwitchValues(group, storage)) upload[group] = switchGroupValue(group, storage);
  }
  return upload;
}

/** `fn(group, value)` after each change made here (one listener). */
export function onSwitchChange(fn) { listener = typeof fn === "function" ? fn : null; }
