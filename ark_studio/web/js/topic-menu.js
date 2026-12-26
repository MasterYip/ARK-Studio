// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Open topic…" in a node's right-click menu (map and other canvas graphs):
// one picker with the node's own topic graph, the topics that list it and its
// research lines; a single candidate opens directly.

import { t } from "./i18n.js";
import { appContext } from "./locate-map.js";
import { openContextMenu } from "./context-menu.js";
import { appendPluginMenuItems, topicMenuContext } from "./plugin-menus.js";

/** The research lines of a node ("branch:" tags, kept as tags: a line's topic ref). */
export function nodeLineTags(node) {
  return (Array.isArray(node?.tags) ? node.tags : [])
    .map((tag) => String(tag || ""))
    .filter((tag) => tag.startsWith("branch:") && tag.length > "branch:".length);
}

/**
 * The picker entries: the node itself when it is a topic, the topics that
 * list it (`topics`: [{uid, title}]), then its lines.  No duplicates.
 */
export function topicPickEntries(node, topics = []) {
  const out = [];
  const seen = new Set();
  const add = (entry) => { if (!entry.ref || seen.has(entry.ref)) return; seen.add(entry.ref); out.push(entry); };
  const uid = String(node?.uid || node?.id || "");
  if (node?.type === "topic" && uid) add({ kind: "self", ref: uid, label: node.title || uid });
  for (const topic of topics) add({ kind: "topic", ref: String(topic?.uid || ""), label: topic?.title || String(topic?.uid || "") });
  for (const tag of nodeLineTags(node)) add({ kind: "line", ref: tag, label: tag.slice("branch:".length) });
  return out;
}

export function openTopicMenuItem(node, event = null) {
  const ctx = appContext();
  if (!ctx?.openTopic || !node) return null;
  const uid = String(node.uid || node.id || "");
  const x = event?.clientX ?? window.innerWidth / 2;
  const y = event?.clientY ?? window.innerHeight / 3;
  return {
    id: "open-topic", label: t("topic_menu.open"), icon: "layers",
    onClick: async () => {
      let topics = [];
      if (uid && node.type !== "topic") {
        try {
          const { api } = await import("./api.js");
          topics = (await api.unit(uid))?.unit?.topics || [];
        } catch { topics = []; }
      }
      const entries = topicPickEntries(node, topics);
      if (!entries.length) { ctx.toast?.(t("topic_menu.none"), "info"); return; }
      if (entries.length === 1) { ctx.openTopic(entries[0].ref); return; }
      const items = [];
      const group = (kind, heading) => {
        const rows = entries.filter((entry) => entry.kind === kind);
        if (!rows.length) return;
        if (items.length) items.push({ separator: true });
        items.push({ label: heading, disabled: true });
        for (const entry of rows) {
          items.push({ label: entry.label, icon: kind === "line" ? "git" : "layers", onClick: () => ctx.openTopic(entry.ref) });
        }
      };
      group("self", t("topic_menu.this_topic"));
      group("topic", t("topic_menu.topics"));
      group("line", t("topic_menu.lines"));
      const { context: tc, payload: tp } = topicMenuContext({ topic: node });
      openContextMenu({ x, y, items: appendPluginMenuItems(items, "topic/context", tc, tp) });
    },
  };
}
