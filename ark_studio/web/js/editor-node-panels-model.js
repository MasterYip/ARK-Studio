// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, DOM-free state and classification helpers for the Editor's Outline
// and Timeline side panels across project files and ARK node tabs.

/** Return the i18n empty/status key for the Outline panel, or "" when items should render. */
export function outlineEmptyKey(doc) {
  if (!doc) return "editor.outline.no_file";
  if (doc.loading) return "action.loading";
  if (!doc.supported) return "editor.outline.unsupported";
  if (!doc.items?.length) {
    if (doc.viewer === "node") return "editor.outline.node_no_headings";
    return doc.viewer === "markdown" ? "editor.outline.no_headings" : "editor.outline.no_symbols";
  }
  return "";
}

/** Resolve what the Timeline panel should load for the focused editor document. */
export function timelineTargetFor(doc) {
  if (!doc) return { kind: "none", cacheKey: "" };
  if (doc.historyPath) {
    return {
      kind: "file",
      cacheKey: `file:${doc.historyPath}`,
      path: doc.historyPath,
      rev: doc.rev || "",
    };
  }
  if (doc.viewer === "node" && doc.nodeUid) {
    const projectId = doc.projectId || "";
    return {
      kind: "node",
      cacheKey: `node:${projectId}:${doc.nodeUid}`,
      tabKey: doc.key || "",
      uid: doc.nodeUid,
      projectId,
      unit: doc.nodeUnit || { uid: doc.nodeUid },
      rev: doc.rev || "",
      dirty: Boolean(doc.dirty),
    };
  }
  return { kind: "none", cacheKey: "" };
}

/** Classify a node text history commit message into a display kind and optional i18n key. */
export function classifyNodeHistoryMessage(message) {
  const raw = String(message || "").trim();
  const body = raw.replace(/^[A-Za-z][A-Za-z0-9_-]*-\d+:\s*/, "");
  if (body === "Enable history") return { kind: "enable", labelKey: "editor.timeline.node_rev_enable", params: null, raw };
  if (body === "Manual checkpoint") return { kind: "checkpoint", labelKey: "editor.timeline.node_rev_checkpoint", params: null, raw };
  if (body === "Save after editing pause") return { kind: "autosave", labelKey: "editor.timeline.node_rev_autosave", params: null, raw };
  if (body === "Save text") return { kind: "save", labelKey: "editor.timeline.node_rev_save", params: null, raw };
  if (body === "Move paths") return { kind: "move", labelKey: "editor.timeline.node_rev_move", params: null, raw };
  const restore = /^Restore\s+([0-9a-fA-F]{4,40})/.exec(body);
  if (restore) return { kind: "restore", labelKey: "editor.timeline.node_rev_restore", params: { rev: restore[1].slice(0, 8) }, raw };
  if (/^Apply\b/i.test(body)) return { kind: "apply", labelKey: "editor.timeline.node_rev_apply", params: null, raw };
  return { kind: "other", labelKey: "", params: null, raw: body || raw };
}

/** Classify a node history author string as agent vs human. */
export function classifyNodeHistoryActor(author) {
  const raw = String(author || "").trim();
  if (raw.startsWith("agent:")) {
    return { kind: "agent", name: raw.slice("agent:".length) || raw, raw };
  }
  if (raw.startsWith("human:")) {
    const name = raw.slice("human:".length);
    if (!name || name === "ui") return { kind: "human_ui", name: name || "ui", raw };
    return { kind: "human", name, raw };
  }
  return { kind: "human", name: raw, raw };
}

/** Derive the UI state for a node tab's Timeline entry. */
export function nodeTimelineState(entry) {
  if (!entry) return { status: "idle" };
  if (entry.loading) return { status: "loading" };
  if (entry.error) return { status: "error", error: entry.error };
  const data = entry.data || {};
  if (data.available === false) return { status: "unavailable" };
  const versions = Array.isArray(data.versions) ? data.versions : [];
  if (!data.enabled) {
    return {
      status: "disabled",
      versions,
      head: data.head || "",
      hasMore: Boolean(data.has_more),
    };
  }
  if (!versions.length) {
    return { status: "empty", pending: Boolean(data.pending) };
  }
  return {
    status: "ready",
    versions,
    head: data.head || "",
    pending: Boolean(data.pending),
    hasMore: Boolean(data.has_more),
  };
}

/**
 * Race-guarded cache for Timeline fetches (both Git file timelines and ARK node
 * histories).  Rapid tab switches or force-refreshes advance per-key sequence
 * numbers so out-of-order responses can never clobber fresher state.
 */
export function createTimelineStore({ loadFile, loadNode, formatError = (err) => err?.message || String(err) }) {
  const cache = new Map();     // cacheKey -> { loading?, data?, error?, seq }
  const seqByKey = new Map();  // cacheKey -> monotonic request seq

  function nextSeq(key) {
    const seq = (seqByKey.get(key) || 0) + 1;
    seqByKey.set(key, seq);
    return seq;
  }

  return {
    get(key) {
      return key ? cache.get(key) || null : null;
    },
    setData(key, data) {
      if (!key) return;
      const seq = nextSeq(key);
      cache.set(key, { data, seq });
    },
    forget(key) {
      if (!key) return;
      nextSeq(key);
      cache.delete(key);
    },
    forgetFile(path) {
      if (path) this.forget(`file:${path}`);
    },
    forgetNode(uid, projectId = "") {
      if (!uid) return;
      const suffix = `:${uid}`;
      const exact = projectId ? `node:${projectId}:${uid}` : "";
      for (const key of [...cache.keys(), ...seqByKey.keys()]) {
        if (!key.startsWith("node:")) continue;
        if (exact ? key === exact : key.endsWith(suffix)) {
          nextSeq(key);
          cache.delete(key);
        }
      }
    },
    async load(target, { force = false, onStateChange } = {}) {
      if (!target || target.kind === "none" || !target.cacheKey) {
        return { key: "", stale: false, entry: null };
      }
      const key = target.cacheKey;
      const known = cache.get(key);
      if (known && !force && (known.loading || known.data)) {
        return { key, stale: false, entry: known };
      }
      const seq = nextSeq(key);
      const pending = { loading: true, seq };
      cache.set(key, pending);
      onStateChange?.(key, pending);
      let next;
      try {
        const data = target.kind === "node" ? await loadNode(target) : await loadFile(target);
        next = { data, seq };
      } catch (err) {
        next = { error: formatError(err), seq };
      }
      if (seqByKey.get(key) !== seq) {
        return { key, stale: true, entry: cache.get(key) || null };
      }
      cache.set(key, next);
      onStateChange?.(key, next);
      return { key, stale: false, entry: next };
    },
  };
}

/** Return the Markdown body currently displayed by a node tab (historical snapshot or live draft). */
export function activeNodeBody(state) {
  if (!state) return "";
  if (state.viewingRev?.status === "ready") return String(state.viewingRev.body ?? "");
  return String(state.draft?.body ?? state.unit?.body ?? "");
}

/**
 * Race-guarded per-tab controller for in-place historical revision viewing in
 * ARK node tabs.  Rapid clicks between revisions, returning to the live version,
 * or closing the tab invalidate older in-flight revision fetches cleanly.
 */
export function createNodeRevisionController({ loadRevision, formatError = (err) => err?.message || String(err) }) {
  const seqByTab = new Map(); // tabKey -> monotonic sequence number
  const states = new Map();   // tabKey -> { id, status, meta, title, body, error }

  function nextSeq(tabKey) {
    const seq = (seqByTab.get(tabKey) || 0) + 1;
    seqByTab.set(tabKey, seq);
    return seq;
  }

  return {
    get(tabKey) {
      return tabKey ? states.get(tabKey) || null : null;
    },
    clear(tabKey, { onChange } = {}) {
      if (!tabKey) return false;
      nextSeq(tabKey);
      const had = Boolean(states.get(tabKey));
      states.delete(tabKey);
      if (had) onChange?.(tabKey, null);
      return had;
    },
    drop(tabKey) {
      if (!tabKey) return;
      nextSeq(tabKey);
      states.delete(tabKey);
      seqByTab.delete(tabKey);
    },
    async select(tabKey, version, { uid, projectId = "", toggle = true, onChange } = {}) {
      if (!tabKey) return { stale: false, state: null, cleared: false };
      if (!version || !version.id) {
        this.clear(tabKey, { onChange });
        return { stale: false, state: null, cleared: true };
      }
      const current = states.get(tabKey);
      if (toggle && current && current.id === version.id) {
        this.clear(tabKey, { onChange });
        return { stale: false, state: null, cleared: true };
      }
      const seq = nextSeq(tabKey);
      const loading = {
        id: version.id,
        status: "loading",
        meta: version,
        title: "",
        body: "",
        error: "",
      };
      states.set(tabKey, loading);
      onChange?.(tabKey, loading);
      let next;
      try {
        const res = await loadRevision({ uid, revision: version.id, projectId });
        const rev = res?.revision || res || {};
        next = {
          id: version.id,
          status: "ready",
          meta: version,
          title: String(rev.title ?? ""),
          body: String(rev.body ?? ""),
          error: "",
        };
      } catch (err) {
        next = {
          id: version.id,
          status: "error",
          meta: version,
          title: "",
          body: "",
          error: formatError(err),
        };
      }
      if (seqByTab.get(tabKey) !== seq) {
        return { stale: true, state: states.get(tabKey) || null, cleared: false };
      }
      states.set(tabKey, next);
      onChange?.(tabKey, next);
      return { stale: false, state: next, cleared: false };
    },
  };
}
