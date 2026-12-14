// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Timeline Graph lane folding UI & canvas interaction (T-0610).
// Loaded on demand by graph.js when layout === "timeline".
import { h, clear, clamp } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { openContextMenu } from "./context-menu.js";
import { TIMELINE_COL_GAP } from "./node-graph-layout.js";
import {
  applyTimelineLaneFolding,
  buildTimelineRootIndexMap,
  hitTestTimelineLaneHeader,
  loadTimelineLaneSettings,
  resetTimelineLaneSettings,
  saveTimelineLaneSettings,
  setTimelineMaxDepth,
  timelineLaneBadge,
  timelineLaneStyle,
  toggleTimelineLineFold,
} from "./timeline-lanes-model.js";

function withAlpha(color, alpha) {
  const text = String(color || "").trim();
  if (text.startsWith("#")) {
    const hex = text.slice(1);
    const value = hex.length === 3 ? hex.split("").map((c) => c + c).join("") : hex.padEnd(6, "0").slice(0, 6);
    const n = parseInt(value, 16);
    if (Number.isFinite(n)) return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${alpha})`;
  }
  if (text.startsWith("rgb")) return text.replace(/^rgba?\(/, "rgba(").replace(/\)$/, `,${alpha})`);
  return `rgba(148,163,184,${alpha})`;
}

function formatLine(path) {
  return String(path || "").split("/").join(" › ");
}

function isDarkTheme(pal = null) {
  const theme = globalThis.document?.documentElement?.dataset?.theme;
  if (theme === "dark") return true;
  if (theme === "light") return false;
  const bg = String(pal?.bg || "").trim();
  if (bg.startsWith("#")) {
    const hex = bg.slice(1);
    const val = hex.length === 3 ? hex.split("").map((c) => c + c).join("") : hex.slice(0, 6);
    const n = parseInt(val, 16);
    if (Number.isFinite(n)) {
      const lum = 0.299 * ((n >> 16) & 255) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255);
      return lum < 128;
    }
  }
  return false;
}

function hasSiblingAfter(lanes, index, parentPrefix, branchPrefix) {
  const pSlash = `${parentPrefix}/`;
  const bSlash = `${branchPrefix}/`;
  for (let j = index + 1; j < lanes.length; j += 1) {
    const other = lanes[j];
    if (!other || (other.kind !== "line" && other.kind !== "line_header")) break;
    if (!other.name.startsWith(pSlash)) break;
    if (other.name !== branchPrefix && !other.name.startsWith(bSlash)) return true;
  }
  return false;
}

function drawChevron(ctx, cx, cy, size, collapsed, color) {
  ctx.save();
  ctx.fillStyle = color;
  ctx.beginPath();
  if (collapsed) {
    ctx.moveTo(cx - size * 0.35, cy - size * 0.55);
    ctx.lineTo(cx + size * 0.5, cy);
    ctx.lineTo(cx - size * 0.35, cy + size * 0.55);
  } else {
    ctx.moveTo(cx - size * 0.55, cy - size * 0.35);
    ctx.lineTo(cx + size * 0.55, cy - size * 0.35);
    ctx.lineTo(cx, cy + size * 0.5);
  }
  ctx.closePath();
  ctx.fill();
  ctx.restore();
}

function drawRoundedRect(ctx, x, y, w, hgt, r) {
  const rad = Math.max(0, Math.min(r, w / 2, hgt / 2));
  ctx.beginPath();
  ctx.moveTo(x + rad, y);
  ctx.arcTo(x + w, y, x + w, y + hgt, rad);
  ctx.arcTo(x + w, y + hgt, x, y + hgt, rad);
  ctx.arcTo(x, y + hgt, x, y, rad);
  ctx.arcTo(x, y, x + w, y, rad);
  ctx.closePath();
}

export function attachTimelineLanes(view) {
  const storage = globalThis.localStorage;
  const storeKey = () => view.cameraKey || view.nodeGraphKey || "default";
  let settings = loadTimelineLaneSettings(storage, storeKey());
  let hits = [];
  let hoverHit = null;
  let destroyed = false;

  const menu = h("div", {
    class: "graph-edge-filter graph-lanes-menu hidden",
    role: "dialog",
    "aria-label": t("graph.lanes.title"),
  });
  view.host.appendChild(menu);

  const button = () => view.timelineLanesBtn;
  const isActive = () => Boolean(settings.maxDepth > 0 || settings.collapsed.length > 0);
  const hoverKey = (hit) => (hit ? `${hit.kind}:${hit.path}:${hit.laneName || ""}` : "");

  const syncButton = () => {
    const btn = button();
    if (!btn) return;
    const on = isActive();
    btn.classList.toggle("on", on);
    btn.setAttribute("aria-pressed", String(on));
    const badge = btn.querySelector(".graph-lanes-badge");
    if (badge) {
      const text = timelineLaneBadge(settings, getLang());
      badge.textContent = text;
      badge.classList.toggle("hidden", !text);
    }
  };

  const applySettings = (next, { animate = true } = {}) => {
    settings = saveTimelineLaneSettings(storage, storeKey(), next);
    hoverHit = null;
    syncButton();
    if (!destroyed && view.layout === "timeline" && view.nodes.length) {
      view._layoutTimeline(false, { animate });
    }
    renderMenu();
  };

  function renderMenu() {
    if (menu.classList.contains("hidden")) return;
    clear(menu);
    const tl = view._timeline || {};
    const maxObserved = Math.max(tl.maxLineDepth || 0, settings.maxDepth || 0);
    const maxChoice = Math.max(3, Math.min(6, maxObserved));
    const depthButtons = [
      h("button", {
        type: "button",
        class: `graph-lanes-pill${settings.maxDepth === 0 ? " on" : ""}`,
        "aria-pressed": String(settings.maxDepth === 0),
        "data-lanes-depth": "0",
        onclick: () => applySettings(setTimelineMaxDepth(settings, 0)),
      }, t("graph.lanes.depth_all")),
    ];
    for (let d = 1; d <= maxChoice; d += 1) {
      depthButtons.push(h("button", {
        type: "button",
        class: `graph-lanes-pill${settings.maxDepth === d ? " on" : ""}`,
        "aria-pressed": String(settings.maxDepth === d),
        "data-lanes-depth": String(d),
        onclick: () => applySettings(setTimelineMaxDepth(settings, d)),
      }, t("graph.lanes.depth_n", { n: d })));
    }

    const collapsible = Array.isArray(tl.collapsible) ? tl.collapsible : [];
    const menuRootMap = buildTimelineRootIndexMap(tl.lanes || []);
    const darkMenu = isDarkTheme();
    const listBody = collapsible.length
      ? h("div", { class: "graph-lanes-list", role: "list" }, collapsible.map((item) => {
        const seg = item.path.split("/").at(-1) || item.path;
        const fullLabel = formatLine(item.path);
        const disabled = Boolean(item.hiddenByAncestor);
        const itemStyle = timelineLaneStyle(
          { kind: "line", name: item.path, depth: Math.max(0, item.depth - 1) },
          { rootIndexMap: menuRootMap, dark: darkMenu },
        );
        return h("button", {
          type: "button",
          class: `graph-lanes-item${item.collapsed ? " collapsed" : ""}${disabled ? " dimmed" : ""}`,
          style: { paddingLeft: `${8 + (item.depth - 1) * 14}px` },
          disabled: disabled ? true : undefined,
          title: disabled ? t("graph.lanes.hidden_by_ancestor", { line: fullLabel }) : fullLabel,
          "data-lane-path": item.path,
          "aria-pressed": String(Boolean(item.collapsed)),
          onclick: () => applySettings(toggleTimelineLineFold(settings, item.path, { currentlyCollapsed: Boolean(item.collapsed) })),
        },
          h("span", {
            class: "graph-lanes-caret",
            "aria-hidden": "true",
            style: itemStyle.accent ? { color: itemStyle.accent } : undefined,
          }, item.collapsed ? "▸" : "▾"),
          h("span", { class: "graph-lanes-name" }, seg),
          h("em", { class: "graph-lanes-meta" }, `${item.collapsed ? "+" : ""}${item.childLines} ${t("graph.lanes.sub_unit")} · ${item.nodeCount}`),
        );
      }))
      : h("div", { class: "graph-edge-filter-note" }, t("graph.lanes.empty"));

    menu.append(...[
      h("div", { class: "graph-edge-filter-head" },
        h("b", null, t("graph.lanes.title")),
        h("button", { class: "icon-btn", type: "button", title: t("action.close"), onclick: () => toggleMenu(false) }, icon("x", "sm"))),
      h("div", { class: "graph-lanes-section" },
        h("span", { class: "graph-lanes-section-label" }, t("graph.lanes.depth_label")),
        h("div", { class: "graph-lanes-pills", role: "group", "aria-label": t("graph.lanes.depth_label") }, ...depthButtons)),
      h("div", { class: "graph-lanes-section" },
        h("span", { class: "graph-lanes-section-label" }, t("graph.lanes.lines_label")),
        listBody),
      h("div", { class: "graph-edge-filter-note" }, t("graph.lanes.note")),
      isActive() || settings.expanded.length > 0
        ? h("button", {
          type: "button",
          class: "graph-edge-filter-reset",
          "data-lanes-reset": "",
          onclick: () => applySettings(resetTimelineLaneSettings()),
        }, t("graph.lanes.expand_all"))
        : null,
    ].filter(Boolean));
  }

  function toggleMenu(force = null) {
    const show = force === null ? menu.classList.contains("hidden") : Boolean(force);
    if (show && view.layout !== "timeline") return;
    if (show) {
      view._toggleEdgeFilter?.(false);
      view._activity?.toggleMenu(false);
    }
    menu.classList.toggle("hidden", !show);
    if (show && view.tools) menu.style.top = `${view.tools.offsetTop + view.tools.offsetHeight + 6}px`;
    button()?.setAttribute("aria-expanded", String(show));
    if (show) renderMenu();
  }

  function draw(ctx, tr, pal) {
    hits = [];
    const timeline = view._timeline;
    if (!timeline?.lanes.length || !timeline.columns.length) return;
    const w = view.width, hgt = view.height;
    const sx = (x) => x * tr.z + tr.x, sy = (y) => y * tr.z + tr.y;
    const margin = 60;
    const x0 = sx(timeline.columns[0].x0 - margin), x1 = sx(timeline.columns.at(-1).x1 + margin);
    const top = sy(timeline.lanes[0].y0), bottom = sy(timeline.lanes.at(-1).y1);
    if (x1 < 0 || x0 > w || bottom < 0 || top > hgt) return;
    ctx.save();
    const font = Math.max(10, Math.min(14, 13 * tr.z));
    const badgeFont = Math.max(9.5, font - 1.5);
    const hitHalfH = Math.max(9, font * 0.78);
    const curHoverKey = hoverKey(hoverHit);
    const dark = isDarkTheme(pal);
    const rootIndexMap = buildTimelineRootIndexMap(timeline.lanes);

    timeline.lanes.forEach((lane, i) => {
      const y0 = sy(lane.y0), y1 = sy(lane.y1);
      if (y1 < 0 || y0 > hgt) return;
      const isHeader = lane.kind === "line_header";
      const isLineFamily = lane.kind === "line" || isHeader;
      const style = timelineLaneStyle(lane, { rootIndexMap, dark });

      if (!isLineFamily) {
        ctx.fillStyle = withAlpha(pal.sub, style.bgAlpha);
        ctx.fillRect(x0, y0, x1 - x0, y1 - y0);
        ctx.fillStyle = withAlpha(pal.sub, style.dividerAlpha);
        ctx.fillRect(x0, y1 - 1, x1 - x0, 1);

        const lx = Math.max(x0 + 12, 12);
        const ly = y0 + Math.min(17 * tr.z, (y1 - y0) / 2);
        const label = lane.kind === "group"
          ? (view.byId.get(lane.root)?.title || String(lane.root))
          : t("graph.timeline.loose");
        ctx.textAlign = "left";
        ctx.textBaseline = "middle";
        ctx.font = `${style.fontWeight} ${font}px system-ui, sans-serif`;
        ctx.fillStyle = lane.kind === "loose" ? pal.sub : pal.ink;
        ctx.fillText(`${label}  ·  ${lane.count}`, lx, ly);
        return;
      }

      const hasToggle = Boolean(isHeader || lane.collapsed || lane.hasChildren);
      const isLaneToggleHovered = Boolean(
        hoverHit && hoverHit.kind === "toggle" && hoverHit.path === lane.name,
      );
      const bgAlpha = isHeader && isLaneToggleHovered
        ? Math.min(0.26, style.bgAlpha + (dark ? 0.06 : 0.045))
        : style.bgAlpha;

      // 1. Family-tinted, depth-graded background band.
      ctx.fillStyle = withAlpha(style.accent, bgAlpha);
      ctx.fillRect(x0, y0, x1 - x0, y1 - y0);
      if (!isHeader && isLaneToggleHovered) {
        ctx.fillStyle = withAlpha(style.accent, dark ? 0.09 : 0.06);
        ctx.fillRect(x0, y0, x1 - x0, Math.min(y1 - y0, Math.max(24, 28 * tr.z)));
      }

      // 2. Left-edge vertical family color stripe.
      ctx.fillStyle = withAlpha(
        style.accent,
        isLaneToggleHovered ? Math.min(1, style.stripeAlpha + 0.15) : style.stripeAlpha,
      );
      ctx.fillRect(x0, y0, style.stripeWidth, y1 - y0);

      // 3. Bottom separator rule (crisper between different top-level families).
      const nextLane = timeline.lanes[i + 1];
      const laneRoot = lane.rootLine || lane.name.split("/")[0];
      const nextRoot = nextLane && (nextLane.kind === "line" || nextLane.kind === "line_header")
        ? (nextLane.rootLine || nextLane.name.split("/")[0])
        : "";
      const sameFamily = Boolean(nextRoot && nextRoot === laneRoot);
      const divAlpha = sameFamily ? style.dividerAlpha : Math.min(0.48, style.dividerAlpha * 2.1);
      const divH = sameFamily ? 1 : 1.5;
      ctx.fillStyle = withAlpha(style.accent, divAlpha);
      ctx.fillRect(x0, y1 - divH, x1 - x0, divH);

      const lx = Math.max(x0 + 12 + style.indentPx, 12 + lane.depth * 20);
      const ly = isHeader ? (y0 + y1) / 2 : y0 + Math.min(17 * tr.z, (y1 - y0) / 2);
      const parts = lane.name.split("/");

      // 4. Vertical tree guide lines + elbow tick for nested sub-lines.
      if (lane.depth > 0) {
        ctx.save();
        ctx.strokeStyle = withAlpha(style.accent, style.guideAlpha);
        ctx.lineWidth = 1;
        for (let d = 0; d < lane.depth; d += 1) {
          const gx = Math.round(Math.max(x0 + 12 + d * 24, 12 + d * 20) + 4) + 0.5;
          const ancPrefix = parts.slice(0, d + 1).join("/");
          const branchPrefix = parts.slice(0, d + 2).join("/");
          const moreSiblings = hasSiblingAfter(timeline.lanes, i, ancPrefix, branchPrefix);
          if (d === lane.depth - 1) {
            const endY = moreSiblings ? y1 : ly;
            const tickY = Math.round(ly) + 0.5;
            ctx.beginPath();
            ctx.moveTo(gx, y0);
            ctx.lineTo(gx, endY);
            ctx.moveTo(gx, tickY);
            ctx.lineTo(Math.max(gx + 4, lx - 5), tickY);
            ctx.stroke();
          } else if (moreSiblings) {
            ctx.beginPath();
            ctx.moveTo(gx, y0);
            ctx.lineTo(gx, y1);
            ctx.stroke();
          }
        }
        ctx.restore();
      }

      ctx.textAlign = "left";
      ctx.textBaseline = "middle";
      let curX = lx;
      if (hasToggle) {
        const chevSize = Math.max(7, Math.min(10, font * 0.68));
        drawChevron(
          ctx,
          curX + chevSize * 0.5,
          ly,
          chevSize,
          Boolean(lane.collapsed),
          isLaneToggleHovered ? style.accent : withAlpha(style.accent, lane.collapsed ? 0.96 : 0.8),
        );
        curX += chevSize + 5;
      }

      ctx.font = `${style.fontWeight} ${font}px system-ui, sans-serif`;
      if (lane.parentVisible || parts.length <= 1) {
        const displayLabel = lane.parentVisible ? (lane.shortName || parts.at(-1)) : lane.name;
        ctx.fillStyle = isLaneToggleHovered ? style.accent : pal.ink;
        ctx.fillText(displayLabel, curX, ly);
        curX += ctx.measureText(displayLabel).width;
      } else {
        const sepText = " › ";
        const sepW = ctx.measureText(sepText).width;
        for (let idx = 0; idx < parts.length; idx += 1) {
          const seg = parts[idx];
          const prefix = parts.slice(0, idx + 1).join("/");
          const isAncestor = idx < parts.length - 1;
          if (idx > 0) {
            ctx.fillStyle = withAlpha(pal.sub, 0.72);
            ctx.fillText(sepText, curX, ly);
            curX += sepW;
          }
          const segW = ctx.measureText(seg).width;
          const segKey = `segment:${prefix}:${lane.name}`;
          const segHovered = isAncestor
            ? (curHoverKey === segKey || (hoverHit?.kind === "segment" && hoverHit.laneName === lane.name && hoverHit.path.startsWith(`${prefix}/`)))
            : isLaneToggleHovered;
          ctx.fillStyle = segHovered ? style.accent : pal.ink;
          ctx.fillText(seg, curX, ly);
          if (isAncestor && curHoverKey === segKey) {
            ctx.fillStyle = withAlpha(style.accent, 0.8);
            ctx.fillRect(curX, ly + font * 0.55, segW, 1.2);
          }
          if (isAncestor) {
            hits.push({
              kind: "segment",
              path: prefix,
              laneName: lane.name,
              collapsed: false,
              x0: curX - 1,
              y0: ly - hitHalfH,
              x1: curX + segW + 2,
              y1: ly + hitHalfH,
            });
          }
          curX += segW;
        }
      }

      const countText = `  ·  ${lane.count}`;
      ctx.font = `500 ${Math.max(9.5, font - 0.5)}px system-ui, sans-serif`;
      ctx.fillStyle = pal.sub;
      ctx.fillText(countText, curX, ly);
      curX += ctx.measureText(countText).width;

      if (lane.foldedChildren > 0) {
        const pillText = `+${lane.foldedChildren} ${t("graph.lanes.sub_unit")}`;
        ctx.font = `600 ${badgeFont}px ui-monospace, SFMono-Regular, Menlo, monospace`;
        const padX = 6;
        const pillH = Math.max(15, badgeFont + 5);
        const pillW = ctx.measureText(pillText).width + padX * 2;
        const pillX = curX + 8;
        const pillY = ly - pillH / 2;
        drawRoundedRect(ctx, pillX, pillY, pillW, pillH, pillH / 2);
        ctx.fillStyle = withAlpha(style.accent, isLaneToggleHovered ? 0.25 : 0.14);
        ctx.fill();
        ctx.strokeStyle = withAlpha(style.accent, isLaneToggleHovered ? 0.72 : 0.42);
        ctx.lineWidth = 1;
        ctx.stroke();
        ctx.fillStyle = style.accent;
        ctx.fillText(pillText, pillX + padX, ly + 0.5);
        curX = pillX + pillW;
      }

      if (hasToggle) {
        hits.push({
          kind: "toggle",
          path: lane.name,
          laneName: lane.name,
          collapsed: Boolean(lane.collapsed),
          hasChildren: Boolean(lane.hasChildren || isHeader),
          foldedChildren: lane.foldedChildren || 0,
          x0: isHeader ? Math.min(x0, lx - 6) : lx - 6,
          y0: isHeader ? y0 : ly - hitHalfH,
          x1: isHeader ? Math.max(x1, curX + 12) : curX + 8,
          y1: isHeader ? y1 : ly + hitHalfH,
        });
      } else {
        hits.push({
          kind: "header",
          path: lane.name,
          laneName: lane.name,
          collapsed: false,
          hasChildren: false,
          foldedChildren: 0,
          parentVisible: Boolean(lane.parentVisible),
          x0: lx - 4,
          y0: ly - hitHalfH,
          x1: curX + 6,
          y1: ly + hitHalfH,
        });
      }
    });

    // Dates where the latest day reached so far changes.
    ctx.font = `500 ${Math.max(10, Math.min(12, 12 * tr.z))}px system-ui, sans-serif`;
    ctx.textBaseline = "bottom";
    ctx.setLineDash([3, 4]);
    let lastDay = "", lastYear = "", lastX = -Infinity, reached = -Infinity;
    const gap = TIMELINE_COL_GAP / 2;
    for (const column of timeline.columns) {
      if (!(column.time > reached)) continue;
      reached = column.time;
      const date = new Date(reached);
      const year = String(date.getFullYear());
      const day = `${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
      if (`${year}-${day}` === lastDay) continue;
      const x = sx(column.x0 - gap);
      lastDay = `${year}-${day}`;
      if (x - lastX < 80) continue;
      lastX = x;
      if (x < -40 || x > w + 40) { lastYear = year; continue; }
      ctx.strokeStyle = withAlpha(pal.sub, 0.3);
      ctx.beginPath();
      ctx.moveTo(x + 0.5, Math.max(top, 0));
      ctx.lineTo(x + 0.5, Math.min(bottom, hgt));
      ctx.stroke();
      ctx.fillStyle = pal.sub;
      ctx.fillText(year !== lastYear ? `${year}-${day}` : day, x + 4, top - 4);
      lastYear = year;
    }
    ctx.restore();
  }

  function pointFromEvent(event) {
    const rect = view.canvas.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  }

  function showLaneTooltip(hit, px, py) {
    if (!view.tooltip || view.pinnedTip || view._tooltipPinOnly) return;
    clear(view.tooltip);
    const sub = hit.kind === "segment"
      ? t("graph.lanes.tip_fold_to")
      : hit.kind === "header"
        ? ""
        : hit.collapsed
          ? t("graph.lanes.tip_expand", { n: hit.foldedChildren || 1 })
          : t("graph.lanes.tip_collapse");
    view.tooltip.append(h("b", null, formatLine(hit.path)));
    if (sub) view.tooltip.append(h("div", { style: { color: "var(--mute)", marginTop: "2px" } }, sub));
    view.tooltip.classList.remove("hidden");
    view.tooltip.style.left = `${clamp(px + 14, 6, Math.max(6, view.width - 250))}px`;
    view.tooltip.style.top = `${clamp(py + 14, 6, Math.max(6, view.height - 64))}px`;
  }

  function handlePointerDown(event) {
    if (view.layout !== "timeline" || event.button !== 0 || !hits.length) return false;
    if (view._hit(event)) return false;
    const { x, y } = pointFromEvent(event);
    const hit = hitTestTimelineLaneHeader(hits, x, y);
    if (!hit || hit.kind === "header") return false;
    if (hit.kind === "toggle") {
      applySettings(toggleTimelineLineFold(settings, hit.path, { currentlyCollapsed: Boolean(hit.collapsed) }));
      return true;
    }
    if (hit.kind === "segment") {
      applySettings(toggleTimelineLineFold(settings, hit.path, { currentlyCollapsed: false }));
      return true;
    }
    return false;
  }

  function handleHover(event, px, py) {
    if (view.layout !== "timeline" || !hits.length) {
      if (hoverHit) { hoverHit = null; view._draw(); }
      return false;
    }
    const hit = hitTestTimelineLaneHeader(hits, px, py);
    const interactive = hit && hit.kind !== "header" ? hit : null;
    if (hoverKey(interactive) !== hoverKey(hoverHit)) {
      hoverHit = interactive;
      view._draw();
    }
    if (interactive) {
      view.canvas.style.cursor = "pointer";
      showLaneTooltip(interactive, px, py);
      return true;
    }
    if (hit && hit.kind === "header" && (hit.parentVisible || hit.path.includes("/"))) {
      view.canvas.style.cursor = "";
      showLaneTooltip(hit, px, py);
      return true;
    }
    return false;
  }

  function openLaneContextMenu(event) {
    if (view.layout !== "timeline" || !hits.length) return false;
    const { x, y } = pointFromEvent(event);
    const hit = hitTestTimelineLaneHeader(hits, x, y);
    if (!hit) return false;
    const laneName = hit.laneName || hit.path;
    const lane = (view._timeline?.lanes || []).find((item) => (item.kind === "line" || item.kind === "line_header") && item.name === laneName);
    const items = [];
    if (lane?.collapsed) {
      items.push({
        label: t("graph.lanes.ctx_expand", { line: formatLine(lane.name) }),
        icon: "chevron",
        onClick: () => applySettings(toggleTimelineLineFold(settings, lane.name, { currentlyCollapsed: true })),
      });
    } else if (lane?.hasChildren) {
      items.push({
        label: t("graph.lanes.ctx_collapse", { line: formatLine(lane.name) }),
        icon: "chevronRight",
        onClick: () => applySettings(toggleTimelineLineFold(settings, lane.name, { currentlyCollapsed: false })),
      });
    }
    const parts = laneName.split("/");
    for (let k = parts.length - 1; k >= 1; k -= 1) {
      const prefix = parts.slice(0, k).join("/");
      items.push({
        label: t("graph.lanes.ctx_fold_to", { line: formatLine(prefix) }),
        icon: "layers",
        onClick: () => applySettings(toggleTimelineLineFold(settings, prefix, { currentlyCollapsed: false })),
      });
    }
    if (items.length) items.push({ divider: true });
    items.push({
      label: t("graph.lanes.open_settings"),
      icon: "layers",
      onClick: () => toggleMenu(true),
    });
    if (isActive() || settings.expanded.length > 0) {
      items.push({
        label: t("graph.lanes.expand_all"),
        icon: "expandAll",
        onClick: () => applySettings(resetTimelineLaneSettings()),
      });
    }
    openContextMenu({ x: event.clientX, y: event.clientY, items, returnFocus: view.host });
    return true;
  }

  const outside = (event) => {
    if (menu.classList.contains("hidden")) return;
    if (menu.contains(event.target) || button()?.contains(event.target)) return;
    toggleMenu(false);
  };
  document.addEventListener("pointerdown", outside, true);

  syncButton();

  return {
    foldLines: (rawLines) => applyTimelineLaneFolding(rawLines, settings),
    hasCustomSettings: () => isActive() || settings.expanded.length > 0,
    draw,
    toggleMenu,
    handlePointerDown,
    handleHover,
    openContextMenu: openLaneContextMenu,
    layoutChanged() {
      syncButton();
      if (view.layout !== "timeline") {
        toggleMenu(false);
        hoverHit = null;
        hits = [];
      } else if (!menu.classList.contains("hidden")) {
        renderMenu();
      }
    },
    clearHover() {
      if (hoverHit) { hoverHit = null; view._draw(); }
    },
    refreshMenu() {
      syncButton();
      if (!menu.classList.contains("hidden")) renderMenu();
    },
    destroy() {
      destroyed = true;
      document.removeEventListener("pointerdown", outside, true);
      menu.remove();
    },
  };
}
