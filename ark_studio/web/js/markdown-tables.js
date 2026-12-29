// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Shared DOM post-processing for the Web rich renderer and Android's bundled
// document renderer. Keeping this helper DOM-API-only lets esbuild inline it
// without pulling the Web renderer into the Android asset.
export function wrapMarkdownTables(root) {
  if (!root || typeof root.querySelectorAll !== "function") return root;
  for (const table of [...root.querySelectorAll("table")]) {
    table.classList.add("md-table");
    if (table.parentElement?.classList?.contains("md-table-wrap")) continue;
    const wrap = root.ownerDocument.createElement("div");
    wrap.className = "md-table-wrap";
    table.replaceWith(wrap);
    wrap.appendChild(table);
  }
  return root;
}
