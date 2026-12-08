// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Inline Markdown rendering helper for interactive controls (such as Decision
// option buttons) where block tags or nested interactive <a>/<button> elements
// would be invalid HTML or hijack click selection.
import { inlineRichText } from "./dom.js";

/**
 * Normalizes minor LLM spacing quirks inside inline Markdown (e.g. a trailing
 * space right before a closing `**` followed by CJK punctuation: `... (Phase 3) **；`)
 * while leaving inline code spans untouched.
 */
export function normalizeInlineOptionMarkdown(text = "") {
  const src = String(text ?? "");
  if (!src || (!src.includes("**") && !src.includes("__"))) return src;
  const spans = [];
  const masked = src.replace(/(`+)([\s\S]*?)\1/g, (m) => {
    const idx = spans.push(m) - 1;
    return `\uE000${idx}\uE001`;
  });
  const fixed = masked
    .replace(/\*\*([^*\n]+?)[ \t]+\*\*/g, "**$1**")
    .replace(/\*\*[ \t]+([^*\n]+?)\*\*/g, "**$1**");
  return fixed.replace(/\uE000(\d+)\uE001/g, (_, idx) => spans[Number(idx)] ?? "");
}

/**
 * Renders inline Markdown into a DocumentFragment safe to place inside a
 * `<button>`: keeps `<strong>`, `<em>`, `<code>`, `<del>`, math, and unit
 * badges while demoting nested `<a>`/`<button>` elements to inert `<span>`s so
 * clicking anywhere on the option fills the input cleanly.
 */
export function optionMarkdownNodes(text = "", opts = {}) {
  const frag = inlineRichText(normalizeInlineOptionMarkdown(text), opts);
  if (typeof frag?.querySelectorAll !== "function") return frag;
  for (const el of [...frag.querySelectorAll("a, button")]) {
    const span = document.createElement("span");
    if (el.className) span.className = el.className;
    while (el.firstChild) span.appendChild(el.firstChild);
    el.replaceWith(span);
  }
  return frag;
}
