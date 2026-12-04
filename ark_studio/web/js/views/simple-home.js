// Desktop Simple Mode Feed ("首页" for current project, "总看板" for all projects):
// Combines Zhihu-style Reading Feed (with inline "阅读全文/收起" + inline Comments +
// full media preview strip), Hot List, and Xiaohongshu Multi-Column Waterfall,
// with full NeedsYou interactive actions and Property Inspector Drawer via ctx.openUnit.
import { h, clear, relativeTime, fmtDateTime, richText } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api, apiFor, projectApi, authenticatedUrl } from "../api.js";
import { toast } from "../components.js";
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

export function renderSimpleHome(ctx, ov, { banners = [], scope = "project", renderLinesView = null } = {}) {
  const S = ctx.S;
  const currentProjectId = S.project?.id || "";
  const isLocal = Boolean(S.session?.local);
  const projectScoped = scope === "project" && Boolean(currentProjectId);

  const page = h("div", {
    class: "page home-page ov-page sf-page",
    "data-simple-home": "1",
    "data-simple-scope": projectScoped ? "project" : "all",
  });
  for (const b of banners) if (b) page.appendChild(b);

  let selectedChannel = "all";
  let layout = loadSimpleFeedLayout();
  if (!renderLinesView && layout === "lines") layout = "reading";
  let mountedLinesEl = null;
  let searchQuery = "";
  const selectedProjects = new Set();
  let allItems = [];
  let projectOptions = [];
  let loading = false;
  let lastBoardData = null;

  // Zhihu-style inline expand & inline comments state (preserved across filter toggles).
  const expandedKeys = new Set();
  const commentsOpenKeys = new Set();
  const unitDetailCache = new Map(); // `${projectId}\n${unitUid}` -> unit object
  const crossNeedsCache = new Map(); // `${projectId}\n${uid}` -> needs_you record
  const crossHydratedProjects = new Set();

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
      renderChannels();
      renderBody();
    },
  }, icon("x", "xs"));

  const statusPill = h("span", { class: "sf-status-pill" });
  const refreshBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    title: t("action.refresh"),
    onclick: () => {
      unitDetailCache.clear();
      mountedLinesEl = null;
      if (layout === "lines" && projectScoped) refreshNeeds(ctx);
      loadFeed(true);
    },
  }, icon("refresh", "sm"), t("action.refresh"));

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
        onclick: () => (ctx.openSessionSidebar ? ctx.openSessionSidebar() : ctx.navigateWorkspace?.("execute", "sessions")),
      }, icon("sparkles", "sm"), t("ui_mode.simple.ask_assistant")),
      refreshBtn));

  const projectBar = h("div", { class: "sf-projects", "data-sf-projects": "1" });
  const channelBar = h("div", { class: "sf-channels-bar" });
  const channelTabs = h("div", { class: "sf-channels", role: "tablist" });
  const layoutToggle = h("div", { class: "sf-layout-toggle", role: "group", "aria-label": t("simple_feed.layout_aria") });
  channelBar.append(channelTabs, layoutToggle);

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
    const srcOf = (m) => authenticatedUrl(m.raw_url || m.url || "");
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
  const buildCardActions = (item, cardEl, { compact = false, onToggleComments = null, commentsOpen = false } = {}) => {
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
      if (onToggleComments) {
        return mkBtn(lbl, onToggleComments, { active: commentsOpen, iconName: "message", action: "toggle-comments" });
      }
      return mkBtn(lbl, () => commentUnit(pCtx, raw), { iconName: "message", action: "comment" });
    };

    if (item.targetKind === "review_group" && item.rawItem) {
      return [
        mkBtn(t(reviewAcceptLabelKey(item.rawItem)), () => reviewGroupDialog(pCtx, item.rawItem, true), { primary: true, iconName: "check", action: "accept" }),
        mkBtn(t("needs.send_back"), () => reviewGroupDialog(pCtx, item.rawItem, false), { iconName: "arrowLeft", action: "send-back" }),
        compact ? null : mkBtn(t("needs.comment"), () => reviewGroupComment(pCtx, item.rawItem), { iconName: "message", action: "comment" }),
      ].filter(Boolean);
    }

    if (item.kind === "comment") {
      return [
        mkBtn(t("needs.replies.reply"), () => toggleInlineReply(cardEl, item), { primary: true, iconName: "message", action: "reply" }),
        item.replyKey ? mkBtn(t("needs.replies.mark_read"), () => markReplyRead(item), { iconName: "check", action: "mark-read" }) : null,
        compact ? null : mkBtn(t(item.replyKind === "agent_reply" ? "conv.open" : "needs.open"), () => openItem(item), { action: "open" }),
      ].filter(Boolean);
    }

    if (item.kind === "decision" && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(t("needs.decide"), () => decideUnit(pCtx, raw), { primary: true, iconName: "check", action: "decide" }),
        compact ? null : commentBtnForUnit(raw),
        compact ? null : mkBtn(t("needs.open"), () => openItem(item), { action: "open" }),
      ].filter(Boolean);
    }

    if ((item.kind === "approval" || item.kind === "acceptance" || item.kind === "delivery") && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(t(reviewAcceptLabelKey(raw)), () => acceptUnit(pCtx, raw, { onDone: onMutated }), { primary: true, iconName: "check", action: "accept" }),
        mkBtn(t("needs.send_back"), () => sendBackUnit(pCtx, raw, { onDone: onMutated }), { iconName: "arrowLeft", action: "send-back" }),
        compact ? null : commentBtnForUnit(raw),
        compact ? null : mkBtn(t("needs.open"), () => openItem(item), { action: "open" }),
      ].filter(Boolean);
    }

    if (item.kind === "assigned" && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(t("needs.open"), () => openItem(item), { primary: true, action: "open" }),
        compact ? null : commentBtnForUnit(raw),
        mkBtn(t("needs.assigned.clear"), () => clearAssignedItem(item), { iconName: "check", action: "clear-assigned" }),
      ].filter(Boolean);
    }

    if (item.targetKind === "session" && item.sessionId) {
      return [mkBtn(t("conv.open"), () => openItem(item), { primary: true, iconName: "external", action: "open-session" })];
    }

    return [mkBtn(t("needs.open"), () => openItem(item), { action: "open" })];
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
    if (layout === "lines" || projectScoped || projectOptions.length <= 1) {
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
    searchBox.hidden = inLines;
    channelTabs.hidden = inLines;
    channelBar.classList.toggle("is-lines", inLines);
    clear(channelTabs);
    if (!inLines) {
      const counts = channelCounts(allItems, { projectIds: selectedProjects, query: searchQuery });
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
            renderChannels();
            renderBody();
          },
        },
        channelLabel(ch),
        showCount ? h("span", { class: "sf-ch-cnt" }, String(n)) : null));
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
    const rawSrc = authenticatedUrl(mediaRef.raw_url || mediaRef.url || "");
    const fallbackThumb = authenticatedUrl(mediaRef.thumb_url || "");
    const posterSrc = authenticatedUrl(mediaRef.poster_url || "");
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
    cap && cls === "sf-strip-item" ? h("span", { class: "sf-strip-cap" }, cap) : null,
    extraCount > 0 ? h("span", { class: "sf-thumb-more" }, `+${extraCount}`) : null);
    if (!mediaRef.isVideo) {
      attachImageContextMenu(btn, () => ({ src: rawSrc, kind: "image", caption: cap }));
    }
    return btn;
  };

  /** Renders ALL media of a card: horizontal scrollable visual strip + audio/file attachment chips. */
  const renderAllMediaStrip = (item, mediaList) => {
    const visuals = (mediaList || []).filter((m) => m.isImage || m.isVideo);
    const others = (mediaList || []).filter((m) => !m.isImage && !m.isVideo);
    if (!visuals.length && !others.length) return null;

    const wrap = h("div", { class: "sf-media-block", onclick: (e) => e.stopPropagation() });
    if (visuals.length) {
      const strip = h("div", { class: "sf-media-strip", "data-sf-media-strip": "1" },
        ...visuals.map((m, idx) => renderMediaThumb(item, visuals, m, idx, 0, "sf-strip-item")));
      strip.addEventListener("wheel", (event) => stripWheel(strip, event), { passive: false });
      wrap.appendChild(strip);
    }
    if (others.length) {
      wrap.appendChild(h("div", { class: "sf-file-strip" }, ...others.map((m) => {
        const href = authenticatedUrl(m.raw_url || m.url || "");
        const name = m.caption || String(m.url || "").split("/").pop() || t("inspector.media");
        if (m.isAudio) {
          return h("div", { class: "sf-audio-chip", title: name },
            h("span", { class: "sf-audio-name" }, icon("play", "xs"), name),
            h("audio", { src: href, controls: true, preload: "none" }));
        }
        return h("a", {
          class: "sf-file-attach-chip",
          href,
          target: "_blank",
          rel: "noopener",
          title: name,
        }, icon("file", "xs"), h("span", null, name));
      })));
    }
    return wrap;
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
            item.commentCount > 0 ? h("span", { class: "muted" }, t("simple_feed.comments_n", { n: item.commentCount })) : null,
            item.updatedAt ? h("span", { class: "muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt)) : null),
          actionsRow)),
      cover ? renderMediaThumb(item, visuals, cover, 0, Math.max(0, visuals.length - 1), "sf-hot-thumb") : null);
    return card;
  };

  /** Zhihu-style Reading Card: folded excerpt + "阅读全文 ⌄ / 收起 ⌃", ALL media previews, inline comments. */
  const renderReadingCard = (item) => {
    const canExpand = Boolean(item.unitUid);
    const expanded = canExpand && expandedKeys.has(item.stableKey);
    const commentsOpen = canExpand && commentsOpenKeys.has(item.stableKey);
    const pCtx = targetCtxFor(item);

    const card = h("article", {
      class: `sf-card ${item.unread ? "is-unread" : ""} ${expanded ? "is-expanded" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-unit-ref": item.unitUid || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input, audio, video, .sf-inline-comments, .sf-full-body")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    });

    const bodySlot = h("div", { class: "sf-card-content-slot" });
    const commentsSlot = h("div", { class: "sf-inline-comments", hidden: !commentsOpen, onclick: (e) => e.stopPropagation() });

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

    const mountExpanded = async () => {
      clear(bodySlot);
      const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
      const cached = unitDetailCache.get(cachedKey);
      if (!cached) {
        bodySlot.appendChild(h("div", { class: "sf-inline-loading muted" }, icon("refresh", "sm"), t("action.loading")));
      }
      try {
        const unit = cached || await fetchFullUnit(item);
        if (!card.isConnected || !expandedKeys.has(item.stableKey)) return;
        clear(bodySlot);
        const fullMedia = unit ? extractMediaRefs(unit, unit.body || "", unit.review_note || "", {
          projectId: item.projectId, currentProjectId,
        }) : (item.media || []);
        const mergedMedia = fullMedia.length ? fullMedia : (item.media || []);
        const mediaEl = renderAllMediaStrip(item, mergedMedia);
        if (mediaEl) bodySlot.appendChild(mediaEl);
        bodySlot.appendChild(h("div", { class: "sf-full-body read-body" }, renderFullMarkdown(unit)));
      } catch (err) {
        if (!card.isConnected) return;
        clear(bodySlot);
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.bodyText || item.excerpt || err.message));
      }
    };

    const mountInlineComments = async () => {
      commentsSlot.hidden = false;
      clear(commentsSlot);
      commentsSlot.appendChild(h("div", { class: "sf-inline-loading muted" }, icon("refresh", "sm"), t("action.loading")));
      try {
        const unit = await fetchFullUnit(item);
        if (!card.isConnected || !commentsOpenKeys.has(item.stableKey)) return;
        clear(commentsSlot);
        if (!unit) {
          commentsSlot.appendChild(h("p", { class: "muted small" }, t("comments.empty")));
          return;
        }
        commentsSlot.appendChild(commentsSection(unit, {
          heading: "h4",
          className: "sf-inline-comments-inner",
          ctx: pCtx,
          onChange: (fresh) => {
            unit.comments = fresh;
            item.commentCount = fresh.length;
          },
        }));
      } catch (err) {
        if (!card.isConnected) return;
        clear(commentsSlot);
        commentsSlot.appendChild(h("p", { class: "muted small" }, err?.message || t("simple_feed.error")));
      }
    };

    const toggleExpand = (e) => {
      e?.stopPropagation?.();
      if (!canExpand) return;
      if (expandedKeys.has(item.stableKey)) expandedKeys.delete(item.stableKey);
      else expandedKeys.add(item.stableKey);
      renderBody();
    };

    const toggleComments = () => {
      if (!canExpand) return;
      if (commentsOpenKeys.has(item.stableKey)) commentsOpenKeys.delete(item.stableKey);
      else commentsOpenKeys.add(item.stableKey);
      renderBody();
    };

    const reviewNoteEl = (item.kind === "acceptance" || item.kind === "approval") && item.reviewNote
      ? h("div", { class: "sf-review-note" },
        h("b", { class: "sf-review-note-label" }, t("review_req.look_here")),
        h("span", null, item.reviewNote))
      : null;

    if (expanded) {
      mountExpanded();
    } else {
      if (item.excerpt && (!reviewNoteEl || item.excerpt !== item.reviewNote)) {
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" },
          item.excerpt,
          canExpand ? h("button", {
            class: "sf-read-more-inline",
            type: "button",
            "data-sf-expand": "1",
            onclick: toggleExpand,
          }, t("simple_feed.read_full"), icon("chevron", "xs")) : null));
      } else if (canExpand && item.bodyText) {
        bodySlot.appendChild(h("button", {
          class: "sf-read-more-inline",
          type: "button",
          "data-sf-expand": "1",
          onclick: toggleExpand,
        }, t("simple_feed.read_full"), icon("chevron", "xs")));
      }
      const mediaEl = renderAllMediaStrip(item, item.media || []);
      if (mediaEl) bodySlot.appendChild(mediaEl);
    }

    if (commentsOpen) mountInlineComments();

    const collapseBtn = expanded ? h("button", {
      class: "ghost-btn sm sf-collapse-btn",
      type: "button",
      "data-sf-collapse": "1",
      onclick: toggleExpand,
    }, t("simple_feed.collapse_full"), icon("chevron", "xs")) : null;

    card.append(
      h("div", { class: "sf-card-body" },
        h("div", { class: "sf-card-main" },
          h("div", { class: "sf-card-badges" },
            item.unread ? h("i", { class: "sf-unread-dot" }) : null,
            h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
            importanceBadge(item),
            item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
            item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
            !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
          h("h3", { class: "sf-card-title" }, item.title),
          reviewNoteEl,
          bodySlot)),
      h("div", { class: `sf-card-foot ${expanded ? "is-sticky" : ""}`.trim() },
        h("div", { class: "sf-card-meta" },
          item.authorLabel ? h("span", { class: "sf-author" }, item.authorLabel) : null,
          item.updatedAt ? h("span", { class: "muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt)) : null),
        h("div", { class: "sf-card-actions" },
          ...buildCardActions(item, card, { compact: false, onToggleComments: canExpand ? toggleComments : null, commentsOpen }),
          collapseBtn)),
      commentsSlot);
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

    const card = h("article", {
      class: `sf-wf-card ${item.unread ? "is-unread" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-unit-ref": item.unitUid || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    });
    card.append(
      coverEl,
      h("div", { class: "sf-wf-body" },
        h("div", { class: "sf-card-badges" },
          item.unread ? h("i", { class: "sf-unread-dot" }) : null,
          cover ? h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)) : null,
          importanceBadge(item),
          item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null),
        h("h3", { class: "sf-wf-title" }, item.title),
        h("div", { class: "sf-wf-foot" },
          h("span", { class: "sf-wf-proj" },
            !projectScoped && item.projectName ? `#${item.projectName}` : (item.authorLabel || "")),
          h("span", { class: "muted", title: item.updatedAt ? fmtDateTime(item.updatedAt) : "" },
            item.updatedAt ? relativeTime(item.updatedAt) : "")),
        h("div", { class: "sf-wf-actions" }, ...buildCardActions(item, card, { compact: true }))));
    return card;
  };

  const renderBody = () => {
    if (layout === "lines" && renderLinesView) {
      if (mountedLinesEl && mountedLinesEl.parentElement === feedHost) return;
      clear(feedHost);
      mountedLinesEl = renderLinesView();
      if (mountedLinesEl) feedHost.appendChild(mountedLinesEl);
      return;
    }
    mountedLinesEl = null;
    clear(feedHost);
    const filtered = filterFeedItems(allItems, {
      projectIds: selectedProjects,
      channel: selectedChannel,
      query: searchQuery,
    });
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

  const renderAll = () => {
    renderStatus();
    renderProjects();
    renderChannels();
    renderBody();
  };

  const applyBoardData = (data) => {
    const unitLookup = new Map((S.units || []).map((u) => [u.uid || u.id, u]));
    const needsLookup = buildNeedsLookup();
    const rawParsed = parseBoardFeed(data, { currentProjectId, unitLookup, needsLookup })
      .filter((it) => it.kind !== "session" && it.targetKind !== "session");
    const parsed = projectScoped
      ? rawParsed.filter((it) => !it.projectId || it.projectId === currentProjectId)
      : rawParsed;
    if (parsed.length) {
      allItems = parsed;
      projectOptions = projectScoped ? [] : extractProjectOptions(data, parsed);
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
      .slice(0, 6);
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
      renderAll();
    }
  };

  const loadFeed = async (fresh = false) => {
    if (isLocal || typeof api?.meBoard !== "function") {
      buildFallback();
      renderAll();
      return;
    }
    loading = true;
    refreshBtn.disabled = true;
    try {
      const data = await api.meBoard(projectScoped ? { project: currentProjectId, fresh } : { fresh });
      if (!page.isConnected) return;
      lastBoardData = data;
      applyBoardData(data);
      hydrateCrossProjectMedia(data);
    } catch {
      buildFallback();
      if (projectScoped) projectOptions = [];
    } finally {
      loading = false;
      refreshBtn.disabled = false;
      if (page.isConnected) renderAll();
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
  buildFallback();
  if (projectScoped) projectOptions = [];
  renderAll();
  if (!isLocal) loadFeed(false);
  return page;
}
