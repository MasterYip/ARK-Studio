// Desktop Simple Mode Feed ("首页" for current project, "总看板" for all projects):
// Combines Zhihu-style Reading Feed (with inline "阅读全文/收起" + floating Comments/Attachments
// modal + visual media strip), Hot List, and Xiaohongshu Multi-Column Waterfall,
// with full NeedsYou interactive actions and Property Inspector Drawer via ctx.openUnit.
import { h, clear, relativeTime, fmtDateTime, richText } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api, apiFor, projectApi, authenticatedUrl } from "../api.js";
import { toast } from "../components.js";
import { displayName, userAvatar } from "../users.js";
import { assigneeChip } from "../assignee.js";
import { keepDraft, dropDraft } from "../drafts.js";
import { attachImagePaste } from "../image-paste.js";
import { openMediaLightbox } from "../image-viewer.js";
import { attachImageContextMenu } from "../image-copy.js";
import { openConversation } from "../agent-messages.js";
import { revealComment } from "../comment-reveal.js";
import { replyPayload } from "../comments-model.js";
import { commentsSection } from "../comments.js";
import { mediaKinds } from "../node-model.js";
import { reviewAcceptLabelKey } from "../review-model.js";
import {
  NEEDS_CHANGED,
  acceptUnit,
  sendBackUnit,
  decideUnit,
  commentUnit,
  reviewGroupDialog,
  reviewGroupComment,
  revealAnchor,
  markOpened,
  refreshNeeds,
  stripWheel,
} from "../needs-ui.js";
import { projectCtx } from "../board-ui.js";
import {
  SIMPLE_FEED_CHANNELS,
  SIMPLE_FEED_LAYOUTS,
  loadSimpleFeedLayout,
  saveSimpleFeedLayout,
  parseBoardFeed,
  parseProjectFallbackFeed,
  extractProjectOptions,
  extractBranchOptions,
  extractMediaRefs,
  filterFeedItems,
  channelCounts,
  hotHeatValue,
  isCriticalImportance,
  isHighImportance,
} from "../simple-feed-model.js";

const KIND_TONE = {
  decision: "warn",
  approval: "warn",
  acceptance: "info",
  delivery: "info",
  comment: "violet",
  assigned: "teal",
  session: "ok",
  other: "",
};

const COVER_PALETTES = [
  "sf-cover-blue",
  "sf-cover-teal",
  "sf-cover-violet",
  "sf-cover-amber",
];

function coverPaletteFor(key) {
  let hash = 0;
  for (let i = 0; i < key.length; i += 1) hash = ((hash << 5) - hash + key.charCodeAt(i)) | 0;
  return COVER_PALETTES[Math.abs(hash) % COVER_PALETTES.length];
}

function kindLabel(item) {
  if (item.targetKind === "review_group") {
    if (item.reviewKind === "approval") return t("review_req.group_approval");
    if (item.reviewKind === "acceptance") return t("review_req.group_acceptance");
    return t("review_req.group");
  }
  if (item.kind === "comment") {
    if (item.replyKind === "mention") return t("simple_feed.kind.mention");
    if (item.replyKind === "agent_reply") return t("simple_feed.kind.agent_reply");
    return t("simple_feed.kind.comment");
  }
  return t(`simple_feed.kind.${item.kind || "other"}`);
}

function channelLabel(ch) {
  return t(`simple_feed.tab.${ch}`);
}

function fileExtLabel(mediaRef) {
  const candidates = [mediaRef?.raw_url, mediaRef?.url, mediaRef?.caption];
  for (const raw of candidates) {
    const clean = String(raw || "").split("?")[0].split("#")[0];
    const m = clean.match(/\.([A-Za-z0-9]{2,6})$/);
    if (m) return m[1].toUpperCase();
  }
  return "";
}

export function renderSimpleHome(ctx, ov, { banners = [], scope = "project", renderLinesView = null, externalBoard = false } = {}) {
  const S = ctx.S;
  const currentProjectId = S.project?.id || "";
  const isLocal = Boolean(S.session?.local);
  const projectScoped = scope === "project" && Boolean(currentProjectId);

  const page = h("div", {
    class: externalBoard ? "sf-page sf-embedded" : "page home-page ov-page sf-page",
    "data-simple-home": "1",
    "data-simple-scope": projectScoped ? "project" : "all",
  });
  for (const b of banners) if (b) page.appendChild(b);

  let selectedChannel = "all";
  let selectedBranch = "";
  let externalOnlyUnread = false;
  let externalSelectedProjects = null; // null = all, string[] = filtered project IDs
  let layout = loadSimpleFeedLayout();
  if (!renderLinesView && layout === "lines") layout = "reading";
  let mountedLinesEl = null;
  let searchQuery = "";
  const selectedProjects = new Set();
  let allItems = [];
  let projectOptions = [];
  let loading = false;
  let lastBoardData = null;

  // Zhihu-style inline expand state (preserved across filter toggles).
  const expandedKeys = new Set();
  const unitDetailCache = new Map(); // `${projectId}\n${unitUid}` -> unit object
  const crossNeedsCache = new Map(); // `${projectId}\n${uid}` -> needs_you record
  const crossHydratedProjects = new Set();
  // Pin displayed order per channel until next view entry, channel switch, or explicit refresh
  // so clicking a card (unread -> read) never teleports items while reading.
  const pinnedOrderByChannel = new Map(); // channel -> Map<stableKey, rankIndex>
  let hasLoadedBoard = false;
  let lastRenderedSig = "";

  const stabilizeChannelOrder = (channel, items) => {
    if (!items.length) return items;
    let order = pinnedOrderByChannel.get(channel);
    if (!order) {
      order = new Map(items.map((it, idx) => [it.stableKey, idx]));
      pinnedOrderByChannel.set(channel, order);
      return items;
    }
    for (const it of items) {
      if (!order.has(it.stableKey)) order.set(it.stableKey, order.size);
    }
    return items.slice().sort((a, b) => (order.get(a.stableKey) ?? 0) - (order.get(b.stableKey) ?? 0));
  };

  const targetCtxFor = (item) => {
    if (!item?.projectId || item.projectId === currentProjectId) return ctx;
    return projectCtx(ctx, { id: item.projectId, name: item.projectName || item.projectId });
  };

  const buildNeedsLookup = () => {
    const map = new Map(crossNeedsCache);
    for (const n of S.needsYou || []) {
      const u = n?.uid || n?.unit_uid || n?.id;
      if (!u) continue;
      map.set(u, n);
      if (currentProjectId) map.set(`${currentProjectId}\n${u}`, n);
    }
    return map;
  };

  const rawUnitFor = (item) => {
    const base = item.rawItem && typeof item.rawItem === "object" ? item.rawItem : {};
    return {
      ...base,
      uid: item.unitUid || base.uid || item.uid,
      title: item.title || base.title || "",
      status: item.status || base.status || (item.kind === "acceptance" || item.kind === "approval" ? "review" : ""),
      review_kind: item.reviewKind || base.review_kind || (item.kind === "approval" ? "approval" : ""),
      kind: item.kind === "decision" ? "decision" : (base.kind || item.kind),
    };
  };

  const fetchFullUnit = async (item) => {
    if (!item?.unitUid) return null;
    const key = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    if (unitDetailCache.has(key)) return unitDetailCache.get(key);
    const pCtx = targetCtxFor(item);
    const res = await apiFor(pCtx).unit(item.unitUid);
    const unit = res?.unit || null;
    if (unit) {
      unitDetailCache.set(key, unit);
      // Also hydrate card media & comment count from full unit
      const richMedia = extractMediaRefs(unit, unit.body || "", unit.review_note || "", {
        projectId: item.projectId,
        currentProjectId,
      });
      if (richMedia.length > (item.media?.length || 0)) item.media = richMedia;
      if (Array.isArray(unit.comments)) item.commentCount = Math.max(item.commentCount || 0, unit.comments.length);
    }
    return unit;
  };

  const buildFallback = () => {
    const fallback = parseProjectFallbackFeed({
      project: S.project,
      needsYou: S.needsYou || [],
      needsReplies: S.needsReplies || [],
      needsAssigned: S.needsAssigned || [],
      units: S.units || [],
      sessions: [],
    }).filter((it) => it.kind !== "session" && it.targetKind !== "session");
    allItems = fallback;
    projectOptions = projectScoped ? [] : extractProjectOptions(null, fallback);
  };

  const applyLinesSearchFilter = () => {
    if (!mountedLinesEl || !mountedLinesEl.isConnected) return;
    const needle = String(searchQuery || "").trim().toLowerCase();
    const rows = mountedLinesEl.querySelectorAll(".needs-row, .needs-card, .hc-row, .mb-card, .needs-entry");
    for (const row of rows) {
      if (!needle) {
        row.hidden = false;
        continue;
      }
      const text = `${row.dataset?.unitRef || ""} ${row.textContent || ""}`.toLowerCase();
      row.hidden = !text.includes(needle);
    }
    const groups = [...mountedLinesEl.querySelectorAll(".line-tree-node, .needs-group, .hc-group")].reverse();
    for (const group of groups) {
      if (!needle) {
        group.hidden = false;
        continue;
      }
      const groupRows = group.querySelectorAll(".needs-row, .needs-card, .hc-row, .mb-card, .needs-entry");
      if (!groupRows.length) continue;
      const anyVisible = [...groupRows].some((r) => !r.hidden);
      group.hidden = !anyVisible;
    }
  };

  // Persistent top search & quick-action bar so live typing never loses focus
  const searchPlaceholder = projectScoped
    ? t("simple_feed.search_placeholder_project")
    : t("simple_feed.search_placeholder");
  const searchInput = h("input", {
    class: "sf-search-input",
    type: "search",
    placeholder: searchPlaceholder,
    "aria-label": searchPlaceholder,
    "data-sf-search": "1",
    oninput: (e) => {
      searchQuery = e.target.value;
      clearBtn.hidden = !searchQuery;
      if (layout === "lines" && renderLinesView) {
        applyLinesSearchFilter();
        return;
      }
      renderChannels();
      renderBody();
    },
  });
  const clearBtn = h("button", {
    class: "sf-search-clear",
    type: "button",
    hidden: true,
    title: t("action.clear"),
    onclick: () => {
      searchQuery = "";
      searchInput.value = "";
      clearBtn.hidden = true;
      searchInput.focus();
      if (layout === "lines" && renderLinesView) {
        applyLinesSearchFilter();
        return;
      }
      renderChannels();
      renderBody();
    },
  }, icon("x", "xs"));

  const statusPill = h("span", { class: "sf-status-pill" });
  const layoutToggle = h("div", { class: "sf-layout-toggle", role: "group", "aria-label": t("simple_feed.layout_aria") });

  const searchBox = h("div", { class: "sf-search-box" },
    icon("search", "sm"),
    searchInput,
    clearBtn);

  const topBar = h("div", { class: "sf-topbar" },
    searchBox,
    h("div", { class: "sf-top-actions" },
      statusPill,
      h("button", {
        class: "primary-btn sm",
        type: "button",
        onclick: () => (ctx.openAssistantSidebar ? ctx.openAssistantSidebar() : ctx.navigate?.("chat")),
      }, icon("sparkles", "sm"), t("ui_mode.simple.ask_assistant")),
      layoutToggle));

  const projectBar = h("div", { class: "sf-projects", "data-sf-projects": "1" });
  const channelBar = h("div", { class: "sf-channels-bar" });
  const channelTabs = h("div", { class: "sf-channels", role: "tablist" });
  const channelTools = h("div", { class: "sf-channel-tools" });
  channelBar.append(channelTabs, channelTools);

  const feedHost = h("div", { class: "sf-body", "data-sf-body": "1" });

  // ------------------------------------------------------------------ Actions
  const markCardReadLocal = (item) => {
    if (!item?.unread) return;
    item.unread = false;
  };

  const dropItemLocal = (item) => {
    allItems = allItems.filter((x) => x.stableKey !== item.stableKey);
    renderAll();
  };

  const openLightbox = (item, visualMedia, index = 0) => {
    if (!visualMedia?.length) return;
    const lbItems = visualMedia.map((m) => ({
      ...m,
      kind: m.isVideo ? "video" : "image",
      raw_url: m.raw_url || m.url,
      caption: m.caption || item.title || item.uid || "",
    }));
    const srcOf = (m) => authenticatedUrl(m.raw_url || m.url || "", { project: item.projectId || "" });
    openMediaLightbox({
      items: lbItems,
      index,
      title: item.title || item.uid || "",
      srcOf,
      onOpen: (m) => {
        const src = srcOf(m);
        if (src) window.open(src, "_blank", "noopener");
      },
    });
  };

  const markReplyRead = async (item, { silent = false } = {}) => {
    const pCtx = targetCtxFor(item);
    const key = item.replyKey;
    dropItemLocal(item);
    if (!key) return;
    try {
      await apiFor(pCtx).markNeedsSeen({ items: [key] });
      if (!silent) toast(t("needs.replies.read_done"), "ok");
      refreshNeeds(pCtx);
    } catch (err) {
      if (!silent) toast(err?.message || t("simple_feed.error"), "err");
      loadFeed(true);
    }
  };

  const clearAssignedItem = async (item) => {
    const pCtx = targetCtxFor(item);
    const key = item.assignedKey || (item.unitUid ? `a:${item.unitUid}` : "");
    dropItemLocal(item);
    if (!key) return;
    try {
      await apiFor(pCtx).markNeedsSeen({ clear: [key] });
      toast(t("needs.cleared_n", { n: 1 }), "ok");
      refreshNeeds(pCtx);
    } catch (err) {
      toast(err?.message || t("simple_feed.error"), "err");
      loadFeed(true);
    }
  };

  /** Opens the right-side Property Inspector (same logic as NeedsYou), comment, or session. */
  const openItem = async (item) => {
    if (!item) return;
    const pCtx = targetCtxFor(item);

    if (item.kind === "comment") {
      markCardReadLocal(item);
      if (item.replyKey) {
        apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
      }
      if (item.replyKind === "agent_reply") {
        openConversation(item.replyTarget || "mine", {
          unit: item.unitUid || "",
          projectId: item.projectId || currentProjectId,
          label: item.authorLabel || "",
        });
        renderBody();
        return;
      }
      if (item.unitUid) {
        await pCtx.openUnit?.(item.unitUid, null, { revealPane: true });
        if (item.replyId) revealComment(item.replyId);
        renderBody();
        return;
      }
    }

    if (item.targetKind === "session" && item.sessionId) {
      if (item.projectId && item.projectId !== currentProjectId && ctx.switchProject) {
        await ctx.switchProject({ id: item.projectId, name: item.projectName }, {
          targetHash: "#/execute/sessions",
          afterOpen: () => ctx.openAgentSession?.(item.sessionId),
        });
        return;
      }
      if (ctx.openAgentSession) ctx.openAgentSession(item.sessionId);
      else ctx.navigateWorkspace?.("execute", "sessions");
      return;
    }

    if (item.targetKind === "review_group" && item.rawItem) {
      const firstMember = (item.rawItem.members || []).find((m) => m?.uid);
      if (firstMember) {
        await pCtx.openUnit?.(firstMember.uid, null, { revealPane: true });
      } else {
        reviewGroupDialog(pCtx, item.rawItem, true);
      }
      return;
    }

    if (item.unitUid) {
      markCardReadLocal(item);
      if (item.projectId === currentProjectId) {
        markOpened(ctx, [item.unitUid]);
      } else {
        apiFor(pCtx).markNeedsSeen({ items: [item.unitUid], opened: [item.unitUid] }).catch(() => {});
      }
      const firstHeading = (item.reviewAnchors || []).find(
        (a) => a && a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === item.unitUid),
      );
      if (firstHeading) {
        await revealAnchor(pCtx, firstHeading, item.unitUid);
      } else {
        await pCtx.openUnit?.(item.unitUid, null, { revealPane: true });
      }
      renderBody();
      return;
    }

    if (item.projectId && item.projectId !== currentProjectId && ctx.switchProject) {
      await ctx.switchProject({ id: item.projectId, name: item.projectName });
    }
  };

  /** Inline reply box inside a comment/@mention/agent_reply card (mirrors needs-ui.js replyRow). */
  const toggleInlineReply = (cardEl, item) => {
    const existing = cardEl.querySelector(".sf-reply-box");
    if (existing) {
      existing.remove();
      return;
    }
    const pCtx = targetCtxFor(item);
    const who = item.authorLabel || t("comments.author.user");
    const area = h("textarea", {
      class: "textarea comments-input comment-reply-input",
      rows: "2",
      placeholder: t("comments.reply_placeholder", { name: who }),
      "aria-label": t("comments.reply_to", { name: who }),
    });
    keepDraft(area, `sf:reply:${item.unitUid || ""}:${item.replyId ?? item.replyKey ?? ""}`, item.projectId || currentProjectId);
    attachImagePaste(area, { unit: item.unitUid || "", project: item.projectId || currentProjectId });
    const sendBtn = h("button", { class: "btn sm primary", type: "button" }, icon("send", "sm"), t("comments.reply_send"));
    const closeBox = () => box.remove();
    const submit = async () => {
      const replyObj = { ...(item.rawItem || {}), id: item.replyId, kind: item.replyKind, uid: item.unitUid };
      const payload = replyPayload(replyObj, area.value);
      if (!payload) { area.focus(); return; }
      sendBtn.disabled = true;
      try {
        if (item.replyKind === "agent_reply") {
          await apiFor(pCtx).sendAgentMessage({
            body: payload.body,
            target: item.replyTarget || "mine",
            ...(item.unitUid ? { unit: item.unitUid } : {}),
          });
          if (item.replyKey) await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
        } else if (item.unitUid) {
          await apiFor(pCtx).addComment(item.unitUid, payload);
        }
        dropDraft(area);
        toast(t("needs.replies.sent"), "ok");
        closeBox();
        dropItemLocal(item);
        refreshNeeds(pCtx);
      } catch (err) {
        toast(err?.message || t("simple_feed.error"), "err");
        sendBtn.disabled = false;
      }
    };
    sendBtn.addEventListener("click", (e) => { e.stopPropagation(); submit(); });
    area.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); e.stopPropagation(); submit(); }
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeBox(); }
    });
    const box = h("div", { class: "comment-reply-box sf-reply-box", onclick: (e) => e.stopPropagation() },
      area,
      h("div", { class: "comment-reply-actions" },
        h("span", { class: "muted comments-hint" }, t("comments.reply_hint")),
        h("button", { class: "btn sm ghost", type: "button", onclick: (e) => { e.stopPropagation(); closeBox(); } }, t("action.cancel")),
        sendBtn));
    cardEl.appendChild(box);
    area.focus();
  };

  /** Builds the full NeedsYou-equivalent action buttons for any FeedItem. */
  const buildCardActions = (item, cardEl, { compact = false, onOpenModal = null } = {}) => {
    const pCtx = targetCtxFor(item);
    const stop = (fn) => (e) => { e.stopPropagation(); fn(e); };
    const sizeCls = compact ? "xs" : "sm";
    const mkBtn = (label, fn, { primary = false, active = false, iconName = "", action = "", title = "" } = {}) => h("button", {
      class: `${primary ? "primary-btn" : "ghost-btn"} ${sizeCls}${active ? " is-active" : ""}`.trim(),
      type: "button",
      title: title || label,
      dataset: action ? { sfAction: action } : {},
      onclick: stop(fn),
    }, iconName ? icon(iconName, compact ? "xs" : "sm") : null, label);

    const onMutated = () => {
      dropItemLocal(item);
      setTimeout(() => loadFeed(true), 250);
    };

    const commentBtnForUnit = (raw) => {
      const cnt = Number(item.commentCount) || 0;
      const lbl = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("needs.comment");
      if (onOpenModal) {
        return mkBtn(lbl, () => onOpenModal("comments"), { iconName: "message", action: "open-comments" });
      }
      return mkBtn(lbl, () => commentUnit(pCtx, raw), { iconName: "message", action: "comment" });
    };

    const attachBtnForUnit = () => {
      const mediaCnt = (item.media || []).length;
      if (!onOpenModal || mediaCnt <= 0) return null;
      return mkBtn(t("simple_feed.attachments_n", { n: mediaCnt }), () => onOpenModal("attachments"), {
        iconName: "file",
        action: "open-attachments",
      });
    };

    if (item.targetKind === "review_group" && item.rawItem) {
      const cnt = Number(item.commentCount) || 0;
      const commentLbl = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("needs.comment");
      return [
        mkBtn(t(reviewAcceptLabelKey(item.rawItem)), () => reviewGroupDialog(pCtx, item.rawItem, true), { primary: true, iconName: "check", action: "accept" }),
        mkBtn(t("needs.send_back"), () => reviewGroupDialog(pCtx, item.rawItem, false), { iconName: "arrowLeft", action: "send-back" }),
        compact ? null : mkBtn(commentLbl, () => reviewGroupComment(pCtx, item.rawItem), { iconName: "message", action: "comment" }),
      ].filter(Boolean);
    }

    if (item.kind === "comment") {
      return [
        mkBtn(t("needs.replies.reply"), () => toggleInlineReply(cardEl, item), { primary: true, iconName: "message", action: "reply" }),
        item.replyKey ? mkBtn(t("needs.replies.mark_read"), () => markReplyRead(item), { iconName: "check", action: "mark-read" }) : null,
        !compact && item.replyKind === "agent_reply" ? mkBtn(t("conv.open"), () => openItem(item), { action: "open" }) : null,
      ].filter(Boolean);
    }

    if (item.kind === "decision" && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(t("needs.decide"), () => decideUnit(pCtx, raw), { primary: true, iconName: "check", action: "decide" }),
        compact ? null : commentBtnForUnit(raw),
        compact ? null : attachBtnForUnit(),
      ].filter(Boolean);
    }

    if ((item.kind === "approval" || item.kind === "acceptance" || item.kind === "delivery") && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(t(reviewAcceptLabelKey(raw)), () => acceptUnit(pCtx, raw, { onDone: onMutated }), { primary: true, iconName: "check", action: "accept" }),
        mkBtn(t("needs.send_back"), () => sendBackUnit(pCtx, raw, { onDone: onMutated }), { iconName: "arrowLeft", action: "send-back" }),
        compact ? null : commentBtnForUnit(raw),
        compact ? null : attachBtnForUnit(),
      ].filter(Boolean);
    }

    if (item.kind === "assigned" && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        compact ? null : commentBtnForUnit(raw),
        compact ? null : attachBtnForUnit(),
        mkBtn(t("needs.assigned.clear"), () => clearAssignedItem(item), { primary: true, iconName: "check", action: "clear-assigned" }),
      ].filter(Boolean);
    }

    if (item.targetKind === "session" && item.sessionId) {
      return [mkBtn(t("conv.open"), () => openItem(item), { primary: true, iconName: "external", action: "open-session" })];
    }

    return [];
  };

  // ------------------------------------------------------------------ Render
  const renderStatus = () => {
    const pending = allItems.filter((it) => it.kind !== "session").length;
    const running = projectScoped
      ? (ov?.runtime_pulse?.agents?.running != null
        ? Number(ov.runtime_pulse.agents.running) || 0
        : allItems.filter((it) => it.kind === "session").length)
      : (projectOptions.reduce((sum, p) => sum + (p.runningAgents || 0), 0)
        || Number(ov?.runtime_pulse?.agents?.running) || 0);
    statusPill.textContent = t("simple_feed.status_summary", { pending, running });
  };

  const renderProjects = () => {
    clear(projectBar);
    if (externalBoard || layout === "lines" || projectScoped || projectOptions.length <= 1) {
      projectBar.hidden = true;
      return;
    }
    projectBar.hidden = false;
    const allChip = h("button", {
      type: "button",
      class: `sf-proj-chip ${selectedProjects.size === 0 ? "is-active" : ""}`.trim(),
      onclick: () => {
        selectedProjects.clear();
        renderProjects();
        renderChannels();
        renderBody();
      },
    }, t("simple_feed.all_projects"), h("span", { class: "sf-proj-cnt" }, String(allItems.length)));
    projectBar.appendChild(allChip);

    for (const p of projectOptions) {
      const active = selectedProjects.has(p.id);
      projectBar.appendChild(h("button", {
        type: "button",
        class: `sf-proj-chip ${active ? "is-active" : ""}`.trim(),
        "data-sf-proj": p.id,
        onclick: () => {
          if (selectedProjects.has(p.id)) selectedProjects.delete(p.id);
          else selectedProjects.add(p.id);
          renderProjects();
          renderChannels();
          renderBody();
        },
      },
      p.runningAgents > 0 ? h("i", { class: "sf-dot-live", title: t("simple_feed.running_n", { n: p.runningAgents }) }) : null,
      h("span", null, `#${p.name}`),
      p.itemCount > 0 ? h("span", { class: "sf-proj-cnt" }, String(p.itemCount)) : null));
    }
  };

  const renderChannels = () => {
    const inLines = layout === "lines" && Boolean(renderLinesView);
    channelBar.hidden = inLines;
    clear(channelTabs);
    clear(channelTools);
    if (!inLines) {
      const branches = extractBranchOptions(allItems, { projectIds: selectedProjects });
      if (selectedBranch && !branches.some((b) => b.name === selectedBranch)) selectedBranch = "";
      const counts = channelCounts(allItems, { projectIds: selectedProjects, branch: selectedBranch, query: searchQuery });
      for (const ch of SIMPLE_FEED_CHANNELS) {
        const active = selectedChannel === ch;
        const n = counts[ch] || 0;
        const showCount = ch !== "all" && ch !== "hot" && n > 0;
        channelTabs.appendChild(h("button", {
          type: "button",
          role: "tab",
          class: `sf-ch-btn ${active ? "is-active" : ""}`.trim(),
          "aria-selected": active ? "true" : "false",
          "data-sf-channel": ch,
          onclick: () => {
            if (selectedChannel === ch) return;
            selectedChannel = ch;
            pinnedOrderByChannel.delete(ch);
            renderChannels();
            renderBody();
          },
        },
        channelLabel(ch),
        showCount ? h("span", { class: "sf-ch-cnt" }, String(n)) : null));
      }
      if (branches.length) {
        const branchSel = h("select", {
          class: `sf-branch-filter ${selectedBranch ? "is-active" : ""}`.trim(),
          "aria-label": t("needs.filter.branch"),
          title: t("needs.filter.branch"),
          onchange: (e) => {
            selectedBranch = e.target.value;
            renderChannels();
            renderBody();
          },
        },
        h("option", { value: "", selected: !selectedBranch ? true : undefined }, `${t("needs.filter.branch")} · ${t("filters.all")}`),
        ...branches.map((b) => h("option", { value: b.name, selected: selectedBranch === b.name ? true : undefined }, `${b.name} (${b.count})`)));
        channelTools.appendChild(branchSel);
      }
    }

    clear(layoutToggle);
    const availableLayouts = renderLinesView ? SIMPLE_FEED_LAYOUTS : ["reading", "waterfall"];
    const layoutIcon = { reading: "list", waterfall: "overview", lines: "layers" };
    for (const mode of availableLayouts) {
      const active = layout === mode;
      layoutToggle.appendChild(h("button", {
        type: "button",
        class: `sf-layout-btn ${active ? "is-active" : ""}`.trim(),
        "aria-pressed": active ? "true" : "false",
        "data-sf-layout": mode,
        onclick: () => {
          if (layout === mode) return;
          layout = saveSimpleFeedLayout(mode);
          if (layout !== "lines") mountedLinesEl = null;
          renderProjects();
          renderChannels();
          renderBody();
        },
      }, icon(layoutIcon[mode] || "list", "xs"), t(`simple_feed.layout.${mode}`)));
    }
  };

  /** Clickable visual thumbnail (image/video) opening the full Media Lightbox across all visuals. */
  const renderMediaThumb = (item, visualMedia, mediaRef, index, extraCount = 0, cls = "sf-thumb") => {
    const authOpts = item.projectId ? { project: item.projectId } : {};
    const rawSrc = authenticatedUrl(mediaRef.raw_url || mediaRef.url || "", authOpts);
    const fallbackThumb = authenticatedUrl(mediaRef.thumb_url || "", authOpts);
    const posterSrc = authenticatedUrl(mediaRef.poster_url || "", authOpts);
    let inner;
    if (mediaRef.isVideo) {
      const visual = posterSrc
        ? h("img", { src: posterSrc, alt: mediaRef.caption || "", loading: "lazy", decoding: "async" })
        : h("video", { src: `${rawSrc}#t=0.1`, muted: true, preload: "metadata", playsInline: true });
      inner = h("div", { class: "sf-thumb-video" },
        visual,
        h("span", { class: "sf-video-badge" }, icon("play", "xs"), t("simple_feed.video_tag")));
    } else {
      // Always prefer full-resolution rawSrc so waterfall covers & strips stay crisp on HiDPI screens.
      const imgSrc = rawSrc || fallbackThumb;
      const img = h("img", { src: imgSrc, alt: mediaRef.caption || "", loading: "lazy", decoding: "async" });
      if (fallbackThumb && imgSrc !== fallbackThumb) {
        img.addEventListener("error", () => { if (img.getAttribute("src") !== fallbackThumb) img.src = fallbackThumb; }, { once: true });
      }
      inner = img;
    }
    const cap = mediaRef.caption || (mediaRef.from ? t("needs.from", { uid: mediaRef.from.uid }) : "");
    const btn = h("button", {
      type: "button",
      class: `${cls} sf-thumb-btn`,
      title: cap || (mediaRef.isVideo ? t("needs.play_video") : t("simple_feed.preview_media")),
      "aria-label": cap || (mediaRef.isVideo ? t("needs.play_video") : t("simple_feed.preview_media")),
      dataset: { sfMediaIndex: String(index) },
      onclick: (e) => {
        e.stopPropagation();
        openLightbox(item, visualMedia, index);
      },
    },
    inner,
    mediaRef.isNew ? h("span", { class: "needs-new-badge" }, t("review_req.new_badge")) : null,
    cap && (cls === "sf-strip-item" || cls === "sf-ca-media-tile") ? h("span", { class: "sf-strip-cap" }, cap) : null,
    extraCount > 0 ? h("span", { class: "sf-thumb-more" }, `+${extraCount}`) : null);
    if (!mediaRef.isVideo) {
      attachImageContextMenu(btn, () => ({ src: rawSrc, kind: "image", caption: cap }));
    }
    return btn;
  };

  /** Renders ONLY visual previews (images & videos) as a clean horizontal scrollable strip. */
  const renderVisualMediaStrip = (item, mediaList) => {
    const visuals = (mediaList || []).filter((m) => m.isImage || m.isVideo);
    if (!visuals.length) return null;
    const strip = h("div", { class: "sf-media-strip", "data-sf-media-strip": "1" },
      ...visuals.map((m, idx) => renderMediaThumb(item, visuals, m, idx, 0, "sf-strip-item")));
    strip.addEventListener("wheel", (event) => stripWheel(strip, event), { passive: false });
    return h("div", { class: "sf-media-block", onclick: (e) => e.stopPropagation() }, strip);
  };

  const updateCardCommentButton = (item, cnt) => {
    if (!feedHost.isConnected || !item?.uid) return;
    const cards = feedHost.querySelectorAll(`[data-sf-uid="${CSS.escape(item.uid)}"]`);
    const nextLabel = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("needs.comment");
      for (const cardEl of cards) {
        const btn = cardEl.querySelector('[data-sf-action="open-comments"]');
        if (btn) {
          const ico = btn.querySelector("svg");
          clear(btn);
          if (ico) btn.appendChild(ico);
          const isWf = cardEl.classList.contains("sf-wf-card");
          const txt = isWf ? (cnt > 0 ? String(cnt) : "") : nextLabel;
          if (txt) btn.appendChild(document.createTextNode(txt));
          btn.title = nextLabel;
        }
      }
  };

  /** Compact quick-comment composer embedded in the sticky footer of expanded Reading Cards. */
  const buildQuickCommentBox = (item) => {
    const pCtx = targetCtxFor(item);
    const input = h("input", {
      type: "text",
      class: "sf-quick-comment-input",
      placeholder: t("simple_feed.quick_comment_placeholder"),
      "aria-label": t("simple_feed.quick_comment_placeholder"),
    });
    keepDraft(input, `sf:quick:${item.unitUid}`, item.projectId || currentProjectId);
    attachImagePaste(input, { unit: item.unitUid, project: item.projectId || currentProjectId });
    const sendBtn = h("button", {
      type: "button",
      class: "sf-quick-comment-send",
      title: t("simple_feed.quick_comment_send"),
      "aria-label": t("simple_feed.quick_comment_send"),
      disabled: !input.value.trim(),
    }, icon("send", "xs"));
    const syncBtn = () => { sendBtn.disabled = !input.value.trim(); };
    input.addEventListener("input", syncBtn);
    let sending = false;
    const submit = async () => {
      const text = input.value.trim();
      if (!text || sending) { input.focus(); return; }
      sending = true;
      sendBtn.disabled = true;
      try {
        const data = await apiFor(pCtx).addComment(item.unitUid, { body: text, kind: "comment" });
        const fresh = Array.isArray(data?.comments) ? data.comments : null;
        dropDraft(input);
        input.value = "";
        const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
        const cached = unitDetailCache.get(cachedKey);
        if (cached && fresh) cached.comments = fresh;
        const nextCnt = fresh ? fresh.length : (Number(item.commentCount) || 0) + 1;
        item.commentCount = nextCnt;
        updateCardCommentButton(item, nextCnt);
        toast(t("comments.added"), "ok");
      } catch (err) {
        toast(err?.message || t("simple_feed.error"), "err");
      } finally {
        sending = false;
        syncBtn();
      }
    };
    sendBtn.addEventListener("click", (e) => { e.stopPropagation(); submit(); });
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        e.stopPropagation();
        submit();
      } else if (e.key === "Escape") {
        e.stopPropagation();
        input.blur();
      }
    });
    return h("div", {
      class: "sf-quick-comment",
      "data-sf-quick-comment": "1",
      onclick: (e) => e.stopPropagation(),
    }, input, sendBtn);
  };

  /** Zhihu-style centered floating modal with dual tabs: Comments & Attachments. */
  const openCommentsAttachmentsModal = (item, { initialTab = "comments" } = {}) => {
    if (!item?.unitUid) return;
    document.querySelector(".sf-ca-backdrop")?.__sfCaClose?.();
    const pCtx = targetCtxFor(item);
    const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    let loadedUnit = unitDetailCache.get(cachedKey) || null;
    let activeTab = initialTab === "attachments" ? "attachments" : "comments";
    let closed = false;
    let loadErr = "";
    const previousFocus = document.activeElement;

    const getMediaList = () => {
      if (loadedUnit) {
        const extracted = extractMediaRefs(loadedUnit, loadedUnit.body || "", loadedUnit.review_note || "", {
          projectId: item.projectId,
          currentProjectId,
        });
        if (extracted.length) return extracted;
      }
      return Array.isArray(item.media) ? item.media : [];
    };

    const getCommentCount = () => (Array.isArray(loadedUnit?.comments)
      ? loadedUnit.comments.length
      : (Number(item.commentCount) || 0));

    const commentsCntEl = h("span", { class: "sf-ca-tab-cnt" }, String(getCommentCount()));
    const attachCntEl = h("span", { class: "sf-ca-tab-cnt" }, String(getMediaList().length));
    const tabCommentsBtn = h("button", {
      type: "button",
      role: "tab",
      class: "sf-ca-tab",
      dataset: { sfCaTab: "comments" },
      onclick: () => switchTab("comments"),
    }, t("simple_feed.modal.tab_comments"), commentsCntEl);
    const tabAttachmentsBtn = h("button", {
      type: "button",
      role: "tab",
      class: "sf-ca-tab",
      dataset: { sfCaTab: "attachments" },
      onclick: () => switchTab("attachments"),
    }, t("simple_feed.modal.tab_attachments"), attachCntEl);

    const bodyEl = h("div", { class: "sf-ca-body" });

    const syncCardCommentLabel = (cnt) => {
      updateCardCommentButton(item, cnt);
    };

    const syncCounts = () => {
      commentsCntEl.textContent = String(getCommentCount());
      attachCntEl.textContent = String(getMediaList().length);
    };

    const syncTabState = () => {
      const inComments = activeTab === "comments";
      tabCommentsBtn.classList.toggle("is-active", inComments);
      tabCommentsBtn.setAttribute("aria-selected", inComments ? "true" : "false");
      tabAttachmentsBtn.classList.toggle("is-active", !inComments);
      tabAttachmentsBtn.setAttribute("aria-selected", !inComments ? "true" : "false");
    };

    const renderAttachmentsPane = () => {
      bodyEl.classList.remove("is-comments");
      clear(bodyEl);
      const media = getMediaList();
      if (!loadedUnit && !loadErr && !media.length) {
        bodyEl.appendChild(h("div", { class: "sf-ca-loading muted" }, icon("refresh", "sm"), t("action.loading")));
        return;
      }
      const visuals = media.filter((m) => m.isImage || m.isVideo);
      const others = media.filter((m) => !m.isImage && !m.isVideo);
      const pane = h("div", { class: "sf-ca-attach-pane" });

      if (!visuals.length && !others.length) {
        pane.appendChild(h("div", { class: "sf-ca-empty muted" },
          icon("file", "md"),
          h("span", null, t("simple_feed.modal.attachments_empty"))));
        bodyEl.appendChild(pane);
        return;
      }

      if (visuals.length) {
        pane.appendChild(h("div", { class: "sf-ca-section" },
          h("div", { class: "sf-ca-section-head" },
            h("span", null, t("simple_feed.modal.attachments_visuals")),
            h("span", { class: "sf-ca-section-cnt" }, String(visuals.length))),
          h("div", { class: "sf-ca-media-grid" },
            ...visuals.map((m, idx) => renderMediaThumb(item, visuals, m, idx, 0, "sf-ca-media-tile")))));
      }

      if (others.length) {
        pane.appendChild(h("div", { class: "sf-ca-section" },
          h("div", { class: "sf-ca-section-head" },
            h("span", null, t("simple_feed.modal.attachments_files")),
            h("span", { class: "sf-ca-section-cnt" }, String(others.length))),
          h("div", { class: "sf-ca-file-list" },
            ...others.map((m) => {
              const href = authenticatedUrl(m.raw_url || m.url || "", item.projectId ? { project: item.projectId } : {});
              const fallbackName = String(m.url || m.raw_url || "").split("?")[0].split("/").pop() || t("inspector.media");
              const name = m.caption || fallbackName;
              const ext = fileExtLabel(m);
              if (m.isAudio) {
                return h("div", { class: "sf-ca-file-row is-audio" },
                  h("div", { class: "sf-ca-file-main" },
                    h("span", { class: "sf-ca-file-icon" }, icon("play", "sm")),
                    h("div", { class: "sf-ca-file-info" },
                      h("span", { class: "sf-ca-file-name", title: name }, name),
                      ext ? h("span", { class: "sf-ca-file-ext" }, ext) : null),
                    h("a", {
                      class: "ghost-btn xs sf-ca-file-dl",
                      href,
                      target: "_blank",
                      rel: "noopener",
                      download: "",
                      title: t("action.download"),
                    }, icon("download", "xs"), t("action.download"))),
                  h("audio", { class: "sf-ca-audio", src: href, controls: true, preload: "none" }));
              }
              return h("div", { class: "sf-ca-file-row" },
                h("div", { class: "sf-ca-file-main" },
                  h("span", { class: "sf-ca-file-icon" }, icon("file", "sm")),
                  h("div", { class: "sf-ca-file-info" },
                    h("span", { class: "sf-ca-file-name", title: name }, name),
                    ext ? h("span", { class: "sf-ca-file-ext" }, ext) : null),
                  h("a", {
                    class: "ghost-btn xs sf-ca-file-dl",
                    href,
                    target: "_blank",
                    rel: "noopener",
                    download: "",
                    title: t("action.download"),
                  }, icon("download", "xs"), t("action.download"))));
            }))));
      }

      bodyEl.appendChild(pane);
    };

    const renderCommentsPane = () => {
      bodyEl.classList.add("is-comments");
      clear(bodyEl);
      if (!loadedUnit && !loadErr) {
        bodyEl.appendChild(h("div", { class: "sf-ca-loading muted" }, icon("refresh", "sm"), t("action.loading")));
        return;
      }
      if (!loadedUnit) {
        bodyEl.appendChild(h("div", { class: "sf-ca-empty muted" }, loadErr || t("comments.empty")));
        return;
      }
      bodyEl.appendChild(commentsSection(loadedUnit, {
        heading: "h4",
        hideHeading: true,
        foldThreads: false,
        className: "sf-ca-comments-sec",
        ctx: pCtx,
        onChange: (fresh) => {
          loadedUnit.comments = fresh;
          item.commentCount = fresh.length;
          syncCounts();
          syncCardCommentLabel(fresh.length);
        },
      }));
    };

    const renderModalBody = () => {
      syncTabState();
      syncCounts();
      if (activeTab === "attachments") renderAttachmentsPane();
      else renderCommentsPane();
    };

    const switchTab = (nextTab) => {
      if (activeTab === nextTab) return;
      activeTab = nextTab;
      renderModalBody();
    };

    const close = () => {
      if (closed) return;
      closed = true;
      backdrop.remove();
      document.removeEventListener("keydown", onKey);
      previousFocus?.focus?.({ preventScroll: true });
    };

    const onKey = (ev) => {
      if (ev.key !== "Escape") return;
      if (document.querySelector(".iv-overlay, .modal-backdrop, .mention-pop")) return;
      ev.preventDefault();
      close();
    };

    const closeBtn = h("button", {
      type: "button",
      class: "icon-btn sf-ca-close",
      title: t("action.close"),
      "aria-label": t("action.close"),
      onclick: close,
    }, icon("x", "sm"));

    const modal = h("div", {
      class: "sf-ca-modal",
      role: "dialog",
      "aria-modal": "true",
      "aria-label": item.title || item.uid || t("simple_feed.modal.tab_comments"),
      onclick: (ev) => ev.stopPropagation(),
    },
    h("div", { class: "sf-ca-head" },
      h("div", { class: "sf-ca-tabs", role: "tablist" }, tabCommentsBtn, tabAttachmentsBtn),
      h("div", { class: "sf-ca-head-right" },
        item.unitUid ? h("code", { class: "sf-uid sf-ca-uid", title: item.title || item.unitUid }, item.unitUid) : null,
        closeBtn)),
    item.title ? h("div", { class: "sf-ca-subhead", title: item.title }, item.title) : null,
    bodyEl);

    const backdrop = h("div", {
      class: "sf-ca-backdrop",
      "data-sf-ca-modal": "1",
      onclick: (ev) => { if (ev.target === backdrop) close(); },
    }, modal);
    backdrop.__sfCaClose = close;

    (document.getElementById("overlay-root") || document.body).appendChild(backdrop);
    document.addEventListener("keydown", onKey);
    renderModalBody();

    if (!loadedUnit) {
      fetchFullUnit(item).then((unit) => {
        if (closed) return;
        loadedUnit = unit;
        if (!unit) loadErr = t("comments.empty");
        renderModalBody();
      }).catch((err) => {
        if (closed) return;
        loadErr = err?.message || t("simple_feed.error");
        renderModalBody();
      });
    }
  };

  const renderSubmitterEl = (item) => {
    const rawLabel = String(item.authorLabel || "").trim();
    const user = String(item.authorUser || "").trim();
    if (!rawLabel && !user) return null;
    const isAgent = Boolean(item.authorIsAgent);
    const shownName = rawLabel
      ? (rawLabel.startsWith("agent:") && user ? displayName(user) : (rawLabel === user ? displayName(user) : rawLabel))
      : displayName(user);
    const avatarEl = user
      ? userAvatar(user, { size: "xs", cls: "sf-submitter-avatar", title: false })
      : h("span", { class: "sf-submitter-avatar sf-submitter-agent-ico", "aria-hidden": "true" }, icon(isAgent ? "cpu" : "user", "xs"));
    return h("span", { class: `sf-submitter${isAgent ? " is-agent" : ""}`, title: rawLabel || shownName },
      avatarEl,
      h("span", { class: "sf-submitter-name" }, shownName));
  };

  const renderAssigneeEl = (item) => {
    const name = item.assignee || item.rawItem?.assignee_effective || item.rawItem?.assignee || "";
    if (!name) return null;
    const chip = assigneeChip({
      assignee: item.rawItem?.assignee || name,
      assignee_effective: name,
      assignee_from: item.assigneeFrom || item.rawItem?.assignee_from || null,
    });
    if (!chip) return null;
    chip.classList.add("sf-assignee-avatar");
    return chip;
  };

  const importanceBadge = (item) => {
    if (item.overdue) return h("span", { class: "sf-imp bad" }, t("simple_feed.tag.overdue"));
    if (item.blocked) return h("span", { class: "sf-imp bad" }, t("simple_feed.tag.blocked"));
    if (isCriticalImportance(item)) return h("span", { class: "sf-imp bad" }, "P0");
    if (isHighImportance(item)) return h("span", { class: "sf-imp warn" }, "P1");
    return null;
  };

  const renderHotRow = (item, idx) => {
    const rank = idx + 1;
    const rankCls = rank === 1 ? "r1" : rank === 2 ? "r2" : rank === 3 ? "r3" : "";
    const heat = hotHeatValue(item);
    const visuals = (item.media || []).filter((m) => m.isImage || m.isVideo);
    const cover = visuals[0] || null;
    const card = h("article", {
      class: `sf-hot-row ${item.unread ? "is-unread" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-unit-ref": item.unitUid || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input, audio, video")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    });
    const actionsRow = h("div", { class: "sf-card-actions" }, ...buildCardActions(item, card, { compact: true }));
    card.append(
      h("div", { class: `sf-hot-rank ${rankCls}`.trim() }, String(rank)),
      h("div", { class: "sf-hot-main" },
        h("div", { class: "sf-card-badges" },
          item.unread ? h("i", { class: "sf-unread-dot" }) : null,
          h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
          importanceBadge(item),
          item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
          item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
          !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
        h("h3", { class: "sf-card-title" }, item.title),
        item.excerpt ? h("p", { class: "sf-card-excerpt is-hot" }, item.excerpt) : null,
        h("div", { class: "sf-card-foot" },
          h("div", { class: "sf-card-meta" },
            h("span", { class: "sf-heat" }, t("simple_feed.heat_value", { n: heat })),
            item.unitUid && item.commentCount > 0 ? h("button", {
              type: "button",
              class: "ghost-btn xs sf-meta-link-btn",
              dataset: { sfAction: "open-comments" },
              onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "comments" }); },
            }, icon("message", "xs"), t("simple_feed.comments_n", { n: item.commentCount })) : (
              item.commentCount > 0 ? h("span", { class: "muted" }, t("simple_feed.comments_n", { n: item.commentCount })) : null
            ),
            item.unitUid && (item.media || []).length > 0 ? h("button", {
              type: "button",
              class: "ghost-btn xs sf-meta-link-btn",
              dataset: { sfAction: "open-attachments" },
              onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "attachments" }); },
            }, icon("file", "xs"), t("simple_feed.attachments_n", { n: item.media.length })) : null,
            item.updatedAt ? h("span", { class: "muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt)) : null),
          actionsRow)),
      cover ? renderMediaThumb(item, visuals, cover, 0, Math.max(0, visuals.length - 1), "sf-hot-thumb") : null);
    return card;
  };

  /** Zhihu-style Reading Card: folded excerpt + "阅读全文 ⌄ / 收起 ⌃", visual preview strip, floating Comments/Attachments modal, and full Review Group member cards. */
  const renderReadingCard = (item) => {
    const isGroup = item.targetKind === "review_group";
    const groupMembers = isGroup ? (Array.isArray(item.members) ? item.members : (Array.isArray(item.rawItem?.members) ? item.rawItem.members : [])) : [];
    const canExpand = Boolean(item.unitUid) || (isGroup && (groupMembers.length > 4 || Boolean(item.summary && item.summary.length > 160)));
    const expanded = canExpand && expandedKeys.has(item.stableKey);
    const pCtx = targetCtxFor(item);

    const card = h("article", {
      class: `sf-card ${item.unread ? "is-unread" : ""} ${expanded ? "is-expanded" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-unit-ref": item.unitUid || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input, audio, video, .sf-full-body")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    });

    const bodySlot = h("div", { class: "sf-card-content-slot" });

    const renderFullMarkdown = (unit) => {
      const content = richText(unit?.body || item.bodyText || "", {
        mediaKinds: mediaKinds(unit?.media || []),
        ...(item.projectId && item.projectId !== currentProjectId ? { project: item.projectId } : {}),
      });
      // Wire embedded markdown images to open Lightbox on click.
      const imgs = [...content.querySelectorAll("img.rich-img")];
      imgs.forEach((img, idx) => {
        img.style.cursor = "zoom-in";
        img.addEventListener("click", (ev) => {
          ev.stopPropagation();
          openMediaLightbox({
            items: imgs.map((el) => ({ kind: "image", raw_url: el.currentSrc || el.src, caption: el.alt || "" })),
            index: idx,
            title: item.title || item.uid || "",
            srcOf: (m) => m.raw_url,
            onOpen: (m) => { if (m.raw_url) window.open(m.raw_url, "_blank", "noopener"); },
          });
        });
      });
      return content;
    };

    const paintExpandedUnit = (unit) => {
      clear(bodySlot);
      const fullMedia = unit ? extractMediaRefs(unit, unit.body || "", unit.review_note || "", {
        projectId: item.projectId, currentProjectId,
      }) : (item.media || []);
      const mergedMedia = fullMedia.length ? fullMedia : (item.media || []);
      const mediaEl = renderVisualMediaStrip(item, mergedMedia);
      if (mediaEl) bodySlot.appendChild(mediaEl);
      bodySlot.appendChild(h("div", { class: "sf-full-body read-body" }, renderFullMarkdown(unit)));
    };

    const mountExpanded = () => {
      const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
      const cached = unitDetailCache.get(cachedKey);
      if (cached) {
        // Render synchronously before card insertion so expanded content never blanks out or collapses height.
        paintExpandedUnit(cached);
        return;
      }
      clear(bodySlot);
      bodySlot.appendChild(h("div", { class: "sf-inline-loading muted" }, icon("refresh", "sm"), t("action.loading")));
      fetchFullUnit(item).then((unit) => {
        if (!card.isConnected || !expandedKeys.has(item.stableKey)) return;
        paintExpandedUnit(unit);
      }).catch((err) => {
        if (!card.isConnected) return;
        clear(bodySlot);
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.bodyText || item.excerpt || err.message));
      });
    };

    const toggleExpand = (e) => {
      e?.stopPropagation?.();
      if (!canExpand) return;
      const collapsing = expandedKeys.has(item.stableKey);
      if (collapsing) expandedKeys.delete(item.stableKey);
      else expandedKeys.add(item.stableKey);
      renderBody();
      if (collapsing) {
        requestAnimationFrame(() => {
          const el = feedHost.querySelector(`.sf-card[data-sf-uid="${CSS.escape(item.uid)}"]`);
          if (el) {
            const rect = el.getBoundingClientRect();
            if (rect.top < 64) el.scrollIntoView({ block: "nearest", behavior: "smooth" });
          }
        });
      }
    };

    const openModal = (tab = "comments") => {
      if (!canExpand) return;
      openCommentsAttachmentsModal(item, { initialTab: tab });
    };

    const reviewNoteEl = (item.kind === "acceptance" || item.kind === "approval" || item.kind === "delivery" || isGroup) && item.reviewNote
      ? h("div", { class: "sf-review-note" },
        h("b", { class: "sf-review-note-label" }, t("review_req.look_here")),
        h("span", null, item.reviewNote))
      : null;

    const renderGroupMembers = () => {
      if (!isGroup || !groupMembers.length) return null;
      const limit = expanded ? groupMembers.length : 4;
      const visible = groupMembers.slice(0, limit);
      const openMember = async (m) => {
        if (!m?.uid) return;
        const anchors = m.review_anchors || m.anchors || [];
        const firstHeading = anchors.find((a) => a && a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === m.uid));
        if (firstHeading) await revealAnchor(pCtx, firstHeading, m.uid);
        else await pCtx.openUnit?.(m.uid, null, { revealPane: true });
      };
      return h("div", { class: "sf-group-members", onclick: (e) => e.stopPropagation() },
        ...visible.map((m) => {
          const note = String(m.note || m.review_note || "").trim();
          const verdict = String(m.verdict || "").trim();
          return h("button", {
            type: "button",
            class: `sf-group-member-row${m.outcome ? ` is-outcome outcome-${m.outcome}` : ""}`,
            "data-unit-ref": m.uid || "",
            title: `${m.uid || ""} · ${m.title || ""}`,
            onclick: () => openMember(m),
          },
          m.uid ? h("code", { class: "sf-uid sf-group-member-uid" }, m.uid) : null,
          m.outcome ? h("span", { class: `sf-group-member-outcome outcome-${m.outcome}` }, t(`needs.value.${m.outcome}`)) : null,
          h("span", { class: "sf-group-member-title" }, m.title || m.uid || ""),
          verdict ? h("span", { class: "sf-group-member-verdict" }, verdict) : null,
          note ? h("span", { class: "sf-group-member-note muted" }, note) : null);
        }),
        !expanded && groupMembers.length > limit ? h("button", {
          type: "button",
          class: "sf-read-more-inline sf-group-more-btn",
          onclick: toggleExpand,
        }, t("simple_feed.group_more_members", { n: groupMembers.length }), icon("chevron", "xs")) : null);
    };

    const renderGroupCommentsPreview = () => {
      if (!isGroup) return null;
      const list = (item.groupComments || item.rawItem?.comments || []).filter((c) => c && c.kind !== "agent_reply" && c.body);
      if (!list.length) return null;
      return h("div", { class: "sf-group-comments", onclick: (e) => e.stopPropagation() },
        ...list.slice(-3).map((c) => h("span", { class: `sf-group-comment-pill ${c.resolved ? "is-resolved" : ""}`.trim() },
          h("i", null, c.resolved ? "✓" : "●"),
          " ",
          String(c.body).replace(/\s+/g, " ").trim().slice(0, 120))));
    };

    if (isGroup) {
      if (expanded && (item.summary || item.bodyText)) {
        bodySlot.appendChild(h("div", { class: "sf-full-body read-body" }, richText(item.summary || item.bodyText || "", {
          ...(item.projectId && item.projectId !== currentProjectId ? { project: item.projectId } : {}),
        })));
      } else if (item.excerpt && (!reviewNoteEl || item.excerpt !== item.reviewNote)) {
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.excerpt));
        if (canExpand && groupMembers.length <= 4) {
          bodySlot.appendChild(h("div", { class: "sf-read-more-row" },
            h("button", {
              class: "sf-read-more-inline",
              type: "button",
              "data-sf-expand": "1",
              onclick: toggleExpand,
            }, t("simple_feed.read_full"), icon("chevron", "xs"))));
        }
      }
      const mediaEl = renderVisualMediaStrip(item, item.media || []);
      if (mediaEl) bodySlot.appendChild(mediaEl);
      const membersEl = renderGroupMembers();
      if (membersEl) bodySlot.appendChild(membersEl);
      const commentsEl = renderGroupCommentsPreview();
      if (commentsEl) bodySlot.appendChild(commentsEl);
    } else if (expanded) {
      mountExpanded();
    } else {
      if (item.excerpt && (!reviewNoteEl || item.excerpt !== item.reviewNote)) {
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.excerpt));
      }
      if (canExpand) {
        bodySlot.appendChild(h("div", { class: "sf-read-more-row" },
          h("button", {
            class: "sf-read-more-inline",
            type: "button",
            "data-sf-expand": "1",
            onclick: toggleExpand,
          }, t("simple_feed.read_full"), icon("chevron", "xs"))));
      }
      const mediaEl = renderVisualMediaStrip(item, item.media || []);
      if (mediaEl) bodySlot.appendChild(mediaEl);
    }

    const topCollapseBtn = expanded ? h("button", {
      class: "ghost-btn xs sf-collapse-btn sf-collapse-top",
      type: "button",
      "data-sf-collapse-top": "1",
      onclick: toggleExpand,
    }, t("simple_feed.collapse_full"), icon("chevron", "xs")) : null;

    const collapseBtn = expanded ? h("button", {
      class: "ghost-btn sm sf-collapse-btn",
      type: "button",
      "data-sf-collapse": "1",
      onclick: toggleExpand,
    }, t("simple_feed.collapse_full"), icon("chevron", "xs")) : null;

    const quickCommentEl = Boolean(item.unitUid) ? buildQuickCommentBox(item) : null;
    const submitterEl = renderSubmitterEl(item);
    const assigneeEl = renderAssigneeEl(item);
    const updatedEl = item.updatedAt
      ? h("span", { class: "sf-card-updated muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt))
      : null;

    const topMetaRow = (submitterEl || updatedEl || assigneeEl || topCollapseBtn || item.unread)
      ? h("div", { class: "sf-card-top" },
        h("div", { class: "sf-card-top-left" },
          item.unread ? h("i", { class: "sf-unread-dot" }) : null,
          submitterEl,
          submitterEl && updatedEl ? h("span", { class: "sf-meta-sep muted" }, "·") : null,
          updatedEl),
        h("div", { class: "sf-card-top-right" },
          assigneeEl,
          topCollapseBtn))
      : null;

    card.append(
      h("div", { class: "sf-card-body" },
        h("div", { class: "sf-card-main" },
          topMetaRow,
          h("div", { class: "sf-card-badges" },
            h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
            importanceBadge(item),
            item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
            isGroup && groupMembers.length > 0 ? h("span", { class: "sf-round-pill" }, t("simple_feed.group_members_n", { n: groupMembers.length })) : null,
            item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
            !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
          h("h3", { class: "sf-card-title" }, item.title),
          reviewNoteEl,
          bodySlot)),
      h("div", { class: `sf-card-foot ${expanded ? "is-sticky" : ""}`.trim() },
        quickCommentEl,
        h("div", { class: `sf-card-actions${quickCommentEl ? "" : " is-right"}` },
          ...buildCardActions(item, card, { compact: false, onOpenModal: item.unitUid ? openModal : null }),
          collapseBtn)));
    return card;
  };

  const renderWaterfallCard = (item) => {
    const visuals = (item.media || []).filter((m) => m.isImage || m.isVideo);
    const cover = visuals[0] || null;
    const coverEl = cover
      ? renderMediaThumb(item, visuals, cover, 0, Math.max(0, visuals.length - 1), "sf-wf-cover")
      : h("div", { class: `sf-wf-quote ${coverPaletteFor(item.stableKey)}` },
        h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
        h("p", { class: "sf-wf-quote-text" }, item.reviewNote || item.excerpt || item.title));

    const submitterEl = renderSubmitterEl(item);
    const assigneeEl = renderAssigneeEl(item);
    const updatedEl = item.updatedAt
      ? h("span", { class: "sf-card-updated muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt))
      : null;

    const wfTop = h("div", { class: "sf-wf-top" },
      h("div", { class: "sf-card-top-left" },
        item.unread ? h("i", { class: "sf-unread-dot" }) : null,
        submitterEl,
        submitterEl && updatedEl ? h("span", { class: "sf-meta-sep muted" }, "·") : null,
        updatedEl),
      h("div", { class: "sf-card-top-right" }, assigneeEl));

    const card = h("article", {
      class: `sf-wf-card ${item.unread ? "is-unread" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-unit-ref": item.unitUid || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    });
    const wfQuickComment = Boolean(item.unitUid) ? buildQuickCommentBox(item) : null;
    if (wfQuickComment) wfQuickComment.classList.add("is-compact");
    const wfActions = buildCardActions(item, card, {
      compact: true,
      onOpenModal: item.unitUid ? (tab) => openCommentsAttachmentsModal(item, { initialTab: tab }) : null,
    });
    const wfCommentBtn = item.unitUid ? h("button", {
      type: "button",
      class: "ghost-btn xs",
      dataset: { sfAction: "open-comments" },
      title: item.commentCount > 0 ? t("simple_feed.comments_n", { n: item.commentCount }) : t("needs.comment"),
      onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "comments" }); },
    }, icon("message", "xs"), item.commentCount > 0 ? String(item.commentCount) : null) : null;
    const wfAttachBtn = item.unitUid && (item.media || []).length > 0 ? h("button", {
      type: "button",
      class: "ghost-btn xs",
      dataset: { sfAction: "open-attachments" },
      title: t("simple_feed.attachments_n", { n: item.media.length }),
      onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "attachments" }); },
    }, icon("file", "xs"), String(item.media.length)) : null;

    card.append(
      wfTop,
      coverEl,
      h("div", { class: "sf-wf-body" },
        h("div", { class: "sf-card-badges" },
          cover ? h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)) : null,
          importanceBadge(item),
          item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
          !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
        h("h3", { class: "sf-wf-title" }, item.title),
        wfQuickComment,
        h("div", { class: "sf-wf-actions" }, ...wfActions, wfCommentBtn, wfAttachBtn)));
    return card;
  };

  const renderBody = ({ background = false } = {}) => {
    if (layout === "lines" && renderLinesView) {
      if (mountedLinesEl && mountedLinesEl.parentElement === feedHost) {
        applyLinesSearchFilter();
        return;
      }
      lastRenderedSig = "";
      clear(feedHost);
      mountedLinesEl = renderLinesView();
      if (mountedLinesEl) {
        feedHost.appendChild(mountedLinesEl);
        applyLinesSearchFilter();
      }
      return;
    }
    mountedLinesEl = null;
    const filtered = stabilizeChannelOrder(selectedChannel, filterFeedItems(allItems, {
      projectIds: selectedProjects,
      channel: selectedChannel,
      branch: selectedBranch,
      query: searchQuery,
    }));
    const sig = [
      layout,
      selectedChannel,
      selectedBranch,
      searchQuery,
      loading ? "1" : "0",
      ...filtered.map((it) => `${it.stableKey}:${it.unread ? 1 : 0}:${it.commentCount || 0}:${(it.media || []).length}:${(it.members || []).length}:${it.reviewNote ? it.reviewNote.length : 0}:${expandedKeys.has(it.stableKey) ? 1 : 0}:${it.updatedAt || ""}`),
    ].join("|");
    // Skip redundant DOM teardown on background refreshes (e.g. 30s poll or NEEDS_CHANGED)
    // so expanded reading cards & quick-comment inputs never jump or lose focus.
    if (background && sig === lastRenderedSig && feedHost.childElementCount > 0) return;
    // Also skip background DOM teardown while user is actively typing inside a card.
    if (background && feedHost.contains(document.activeElement)
        && document.activeElement?.closest?.(".sf-quick-comment, .sf-reply-box")) return;
    lastRenderedSig = sig;
    clear(feedHost);
    if (!filtered.length) {
      feedHost.appendChild(h("div", { class: "sf-empty" },
        icon(loading ? "refresh" : "check", "md"),
        h("b", null, loading ? t("simple_feed.loading") : t("simple_feed.empty_title")),
        h("p", { class: "muted" }, t("simple_feed.empty_hint"))));
      return;
    }
    if (selectedChannel === "hot" && layout === "reading") {
      feedHost.appendChild(h("div", { class: "sf-hot-list" }, ...filtered.map(renderHotRow)));
      return;
    }
    if (layout === "waterfall") {
      feedHost.appendChild(h("div", { class: "sf-waterfall" }, ...filtered.map(renderWaterfallCard)));
      return;
    }
    feedHost.appendChild(h("div", { class: "sf-reading-list" }, ...filtered.map(renderReadingCard)));
  };

  const renderAll = ({ background = false } = {}) => {
    renderStatus();
    renderProjects();
    renderChannels();
    renderBody({ background });
  };

  const applyBoardData = (data) => {
    const unitLookup = new Map((S.units || []).map((u) => [u.uid || u.id, u]));
    const needsLookup = buildNeedsLookup();
    let rawParsed = parseBoardFeed(data, { currentProjectId, unitLookup, needsLookup })
      .filter((it) => it.kind !== "session" && it.targetKind !== "session");
    if (Array.isArray(externalSelectedProjects)) {
      const allowed = new Set(externalSelectedProjects);
      rawParsed = rawParsed.filter((it) => allowed.has(it.projectId));
    }
    if (externalOnlyUnread) {
      rawParsed = rawParsed.filter((it) => Boolean(it.unread));
    }
    const parsed = projectScoped
      ? rawParsed.filter((it) => !it.projectId || it.projectId === currentProjectId)
      : rawParsed;
    if (parsed.length || externalBoard) {
      allItems = parsed;
      projectOptions = projectScoped || externalBoard ? [] : extractProjectOptions(data, parsed);
    } else {
      buildFallback();
      if (projectScoped) projectOptions = [];
    }
  };

  // In cross-project My Board, lazily hydrate other projects' needs_you media previews.
  const hydrateCrossProjectMedia = async (data) => {
    if (projectScoped || isLocal || !Array.isArray(data?.projects)) return;
    const pids = data.projects
      .map((p) => p?.id)
      .filter((pid) => pid && pid !== currentProjectId && !crossHydratedProjects.has(pid))
      .slice(0, 20);
    if (!pids.length) return;
    let changed = false;
    await Promise.all(pids.map(async (pid) => {
      crossHydratedProjects.add(pid);
      try {
        const res = await projectApi(pid).project();
        for (const n of res?.needs_you || []) {
          const u = n?.uid || n?.unit_uid || n?.id;
          if (!u) continue;
          crossNeedsCache.set(`${pid}\n${u}`, n);
          changed = true;
        }
      } catch { /* ignore inaccessible project */ }
    }));
    if (changed && page.isConnected && lastBoardData) {
      applyBoardData(lastBoardData);
      renderAll({ background: true });
    }
  };

  const loadFeed = async (fresh = false) => {
    if (fresh) pinnedOrderByChannel.clear();
    if (isLocal || typeof api?.meBoard !== "function") {
      buildFallback();
      renderAll();
      return;
    }
    loading = true;
    try {
      const data = await api.meBoard(projectScoped ? { project: currentProjectId, fresh } : { fresh });
      if (!page.isConnected) return;
      if (!hasLoadedBoard) {
        hasLoadedBoard = true;
        pinnedOrderByChannel.clear();
      }
      lastBoardData = data;
      applyBoardData(data);
      hydrateCrossProjectMedia(data);
    } catch {
      buildFallback();
      if (projectScoped) projectOptions = [];
    } finally {
      loading = false;
      if (page.isConnected) renderAll({ background: !fresh });
    }
  };

  // Keep feed live when actions complete in dialogs or the Property Inspector.
  const onNeedsChanged = () => {
    if (!page.isConnected) {
      document.removeEventListener(NEEDS_CHANGED, onNeedsChanged);
      return;
    }
    loadFeed(false);
  };
  document.addEventListener(NEEDS_CHANGED, onNeedsChanged);

  const feedShell = h("section", { class: "sf-feed-shell" }, topBar, projectBar, channelBar, feedHost);
  page.append(feedShell);
  page.reload = loadFeed;
  page.syncExternalBoard = ({ data = null, selectedProjects: extProjects = null, onlyUnread = false, fresh = false, needsByProject = null } = {}) => {
    if (fresh) pinnedOrderByChannel.clear();
    externalSelectedProjects = Array.isArray(extProjects) ? extProjects : null;
    externalOnlyUnread = Boolean(onlyUnread);
    if (needsByProject instanceof Map) {
      for (const [pid, items] of needsByProject) {
        if (!pid || !Array.isArray(items)) continue;
        crossHydratedProjects.add(pid);
        for (const n of items) {
          const u = n?.uid || n?.unit_uid || n?.id;
          if (!u) continue;
          crossNeedsCache.set(`${pid}\n${u}`, n);
        }
      }
    }
    if (data) {
      if (!hasLoadedBoard) {
        hasLoadedBoard = true;
        pinnedOrderByChannel.clear();
      }
      lastBoardData = data;
      applyBoardData(data);
      // When board-ui.js already supplies needsByProject, avoid firing a duplicate wave of project fetches.
      if (!(needsByProject instanceof Map)) hydrateCrossProjectMedia(data);
    }
    renderAll({ background: !fresh });
  };
  page.focusChannel = (kind) => {
    if (layout === "lines") return false;
    const map = {
      approval: "approval",
      acceptance: "acceptance",
      decision: "decision",
      replies: "comment",
      assigned: "assigned",
    };
    const targetCh = map[kind];
    if (!targetCh) return false;
    selectedChannel = targetCh;
    renderChannels();
    renderBody();
    feedShell.scrollIntoView?.({ block: "start", behavior: "smooth" });
    return true;
  };
  if (!externalBoard) {
    buildFallback();
    if (projectScoped) projectOptions = [];
  }
  renderAll();
  if (!isLocal && !externalBoard) loadFeed(false);
  return page;
}
