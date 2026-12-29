// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// ARK Studio service worker: cache the app shell, plus project images for the
// signed-in account (see MEDIA below).  Other API responses are never cached
// here; the page keeps project data in IndexedDB (web/js/client-cache.js).
//
// The shell list is intentionally explicit.  A Python test compares it with the
// files under web/js so a new module cannot silently be missing from offline
// mode.  Bump CACHE_VERSION whenever the shell changes.
const CACHE_VERSION = "ark-shell-v879";
const SHELL_ASSETS = [
  "./vendor/dompurify/purify.es.js",
  "./vendor/marked/marked.esm.js",
  "./js/capabilities.js",
  "./js/map-scope-ui.js",
  "./js/simple-mode-ui.js",
  "./js/roadmap-dispatch-ui.js",
  "./js/auto-research-model.js",
  "./js/auto-research-setup-modal.js",
  "./js/auto-research-ui.js",
  "./js/pm-wave1-ui.js",
  "./js/pm-wave2-model.js",
  "./js/pm-wave2-ui.js",
  "./js/views/pm-wave2-panels.js",
  "./js/pm-wave3-model.js",
  "./js/views/pm-wave3-panels.js",
  "./js/public-share-model.js",
  "./js/public-share-app.js",
  "./js/unit-share-ui.js",
  "./js/rich-html.js",
  "./js/markdown.js",
  "./js/inline-md.js",
  "./js/history-model.js",
  "./js/bookmarks-model.js",
  "./js/bookmark-picker.js",
  "./js/tag-picker.js",
  "./js/feed/feed-bookmarks-view.js",
  "./js/feed/feed-hydrator.js",
  "./js/feed/feed-history-view.js",
  "./js/feed/feed-marker-filter.js",
  "./js/views/setup-compute-card.js",
  "./js/node-history.js",
  "./js/history-diff.js",
  "./js/history-diff-view.js",
  "./vendor/jsdiff/character.js",
  "./vendor/jsdiff/array.js",
  "./vendor/jsdiff/base.js",
  "./",
  "./index.html",
  "./manifest.webmanifest",
  "./favicon.svg",
  "./brand/ark-mark.svg",
  "./brand/ark-lockup-loading.svg",
  "./brand/ark-lockup-loading-dark.svg",
  "./brand/ark-lockup-corner.svg",
  "./brand/ark-lockup-corner-dark.svg",
  "./brand/logos/roboparty.svg",
  "./brand/logos/hit.svg",
  "./brand/logos/sii.svg",
  "./brand/logos/sftr.svg",
  "./brand/ark-mark.png",
  "./brand/icon-180.png",
  "./brand/icon-192.png",
  "./brand/icon-512.png",
  "./brand/icon-maskable-512.png",
  "./css/color-tokens.css",
  "./css/app.css",
  "./css/git-graph.css",
  "./css/git-graph-diff.css",
  "./css/bookmarks.css",
  "./css/tag-picker.css",
  "./css/dsbot-features.css",
  "./css/notifications.css",
  "./css/assistant-proposals.css",
  "./css/assistant-models.css",
  "./css/auto-approval.css",
  "./css/auto-research.css",
  "./css/node-history-inline.css",
  "./css/timeline-lanes.css",
  "./css/graph-roadmap.css",
  "./css/roadmap-proposal.css",
  "./css/pm-wave1.css",
  "./css/pm-wave2.css",
  "./css/pm-wave3.css",
  "./css/quota-bar.css",
  "./css/demo-preview.css",
  "./css/concept-help.css",
  "./css/preview-doc.css",
  "./css/session-throughput.css",
  "./css/session-activity.css",
  "./css/disk-guard.css",
  "./css/login.css",
  "./css/startup.css",
  "./css/pwa-status.css",
  "./css/home-layout.css",
  "./css/sticky-notes.css",
  "./css/plugin-settings.css",
  "./css/agent-tokens.css",
  "./css/my-devices.css",
  "./css/mobile.css",
  "./css/style-tokens.css",
  "./css/style-presets.css",
  "./css/style-editor.css",
  "./css/quick-dispatch.css",
  "./css/prompt-picker.css",
  "./vendor/katex/katex.min.css",
  "./vendor/katex/katex.min.js",
  "./js/app.js",
  "./js/plugin-api.js",
  "./js/plugin-core.js",
  "./js/split-layout-model.js",
  "./js/split-layout-ui.js",
  "./js/sticky-notes-model.js",
  "./js/plugin-sticky-notes.js",
  "./js/plugin-auto-research.js",
  "./js/plugin-fallback-chain.js",
  "./js/fallback-chain-editor-model.js",
  "./js/fallback-chain-editor.js",
  "./js/view-plugins.js",
  "./js/plugin-bundle.js",
  "./js/plugin-store.js",
  "./js/plugin-home-widgets.js",
  "./js/plugin-menus.js",
  "./js/plugin-host.js",
  "./js/plugin-configs.js",
  "./js/plugin-settings-ui.js",
  "./js/plugins-panel.js",
  "./js/git-graph-model.js",
  "./js/git-graph-detail.js",
  "./js/git-graph-diff.js",
  "./js/git-graph-view.js",
  "./js/git-graph-plugin.js",
  "./plugin-frame.html",
  "./plugins/sticky-notes/manifest.json",
  "./plugins/sticky-notes/index.html",
  "./js/admin-panel.js",
  "./js/invites.js",
  "./js/invites-model.js",
  "./js/advanced.js",
  "./js/agent-rules-model.js",
  "./js/api.js",
  "./js/device-merge.js",
  "./js/deploy-command-model.js",
  "./js/tunnel-devices-panel.js",
  "./js/client-cache.js",
  "./js/client-cache-model.js",
  "./js/live-sync.js",
  "./js/live-sync-model.js",
  "./js/connectivity.js",
  "./js/sync-status.js",
  "./js/standby.js",
  "./js/disk-guard.js",
  "./js/sync-now.js",
  "./js/sync-now-model.js",
  "./js/pull-to-sync.js",
  "./js/cache-panel.js",
  "./js/appearance.js",
  "./js/dark-soft.js",
  "./js/style-tokens-model.js",
  "./js/style-presets.js",
  "./js/style-custom-library.js",
  "./js/style-prompt-builder.js",
  "./js/style-color-schemes.js",
  "./js/style-palette-tab.js",
  "./js/style-tokens-tab.js",
  "./js/style-css-tab.js",
  "./js/style-gallery-modal.js",
  "./js/style-system.js",
  "./js/style-editor-panel.js",
  "./js/appearance-panel.js",
  "./js/assistant-composer.js",
  "./js/assistant-store.js",
  "./js/gpu-note.js",
  "./js/support-model.js",
  "./js/agent-names.js",
  "./js/support-panel.js",
  "./js/assistant-response.js",
  "./js/assistant-proposals.js",
  "./js/auto-approval-model.js",
  "./js/auto-approval-api.js",
  "./js/auto-approval-ui.js",
  "./js/views/auto-approval-panel.js",
  "./js/assistant-history-model.js",
  "./js/assistant-scope-model.js",
  "./js/boot.js",
  "./js/reload-guard.js",
  "./js/startup-graph.js",
  "./js/startup-force.js",
  "./js/graph-core.js",
  "./js/node-graph-layout.js",
  "./js/timeline-lanes-model.js",
  "./js/timeline-lanes.js",
  "./js/graph-roadmap-model.js",
  "./js/graph-roadmap-lane-labels.js",
  "./js/roadmap-view-model.js",
  "./js/graph-roadmap-popover.js",
  "./js/graph-roadmap.js",
  "./js/roadmap-proposal.js",
  "./js/roadmap-run-ui.js",
  "./js/node-card.js",
  "./js/graph-sprites.js",
  "./js/mind-layout.js",
  "./js/resources-model.js",
  "./js/resources-grid-layout.js",
  "./js/resources-view.js",
  "./js/arrows.js",
  "./js/floating-position.js",
  "./js/assign-menu.js",
  "./js/assign-model.js",
  "./js/quick-dispatch.js",
  "./js/assignee.js",
  "./js/assistant-notices.js",
  "./js/assistant-notices-model.js",
  "./js/profile.js",
  "./js/profile-avatar.js",
  "./js/home-board-dnd.js",
  "./js/home-board-packer.js",
  "./js/home-layout-model.js",
  "./js/home-layout-ui.js",
  "./js/home-widget-registry.js",
  "./js/home-widget-board-chrome.js",
  "./js/home-widget-board.js",
  "./js/myboard-widget-board.js",
  "./js/session-steer-pref.js",
  "./js/users.js",
  "./js/ui-mode.js",
  "./js/ui-locator.js",
  "./js/simple-feed-model.js",
  "./js/submitter-model.js",
  "./js/submitter-session.js",
  "./js/feed/feed-storage.js",
  "./js/feed/feed-media.js",
  "./js/feed/feed-parse.js",
  "./js/feed/feed-search.js",
  "./js/feed/feed-view-state.js",
  "./js/feed/feed-labels.js",
  "./js/feed/feed-remote-sync.js",
  "./js/widgets/widget-shared.js",
  "./js/widgets/widget-menus.js",
  "./js/widgets/widget-curves.js",
  "./js/widgets/widget-agents.js",
  "./js/widgets/widget-gpu-devices.js",
  "./js/widgets/widget-quota-model.js",
  "./js/widgets/widget-quota.js",
  "./js/token-series-session.js",
  "./js/token-series-store.js",
  "./js/usage-telemetry-model.js",
  "./js/usage-telemetry.js",
  "./js/usage-telemetry-panel.js",
  "./js/comments.js",
  "./js/review-comments.js",
  "./js/comment-reveal.js",
  "./js/comments-model.js",
  "./js/components.js",
  "./js/concept-help.js",
  "./js/context-menu.js",
  "./js/desktop-shell.js",
  "./js/desktop-hub.js",
  "./js/desktop-hub-model.js",
  "./js/desktop-update.js",
  "./js/desktop-update-model.js",
  "./js/download-link.js",
  "./js/media-ext.js",
  "./js/media-fallback.js",
  "./js/media-keep.js",
  "./js/video-preview-model.js",
  "./js/video-preview.js",
  "./js/update-state.js",
  "./js/about.js",
  "./js/dom-core.js",
  "./js/ime-guard.js",
  "./js/dom.js",
  "./js/markdown-tables.js",
  "./js/drafts.js",
  "./js/editor-model.js",
  "./js/synced-switches.js",
  "./js/editor-layout.js",
  "./js/breadcrumb-model.js",
  "./js/outline-model.js",
  "./js/editor-node-panels-model.js",
  "./js/explorer-sections-model.js",
  "./js/files-model.js",
  "./js/filter-store.js",
  "./js/scroll-keep.js",
  "./js/gantt.js",
  "./js/graph.js",
  "./js/guidance.js",
  "./js/guidance-model.js",
  "./js/checklist-tours-model.js",
  "./js/demo-preview-guard.js",
  "./js/onboarding-flow-model.js",
  "./js/home-model.js",
  "./js/home-filter-model.js",
  "./js/home-filter-ui.js",
  "./js/home-widgets-model.js",
  "./js/home-widgets.js",
  "./js/progressive-list.js",
  "./js/settings-keep.js",
  "./js/settings-sync-model.js",
  "./js/settings-tabs.js", "./js/schedules-model.js",
  "./js/trash-model.js",
  "./js/fold-section.js",
  "./js/appearance-overrides.js",
  "./js/graph-change.js",
  "./js/graph-presence.js",
  "./js/presence-model.js",
  "./js/presence.js",
  "./js/presence-ui.js",
  "./js/graph-filter.js",
  "./js/graph-force.js",
  "./js/graph-layout-cache.js",
  "./js/activity-data.js",
  "./js/graph-activity.js",
  "./js/graph-activity-model.js",
  "./js/graph3d.js",
  "./js/graph3d-force.js",
  "./js/graph3d-model.js",
  "./js/graph-viewport-model.js",
  "./js/graph-display.js",
  "./js/graph-display-panel.js",
  "./js/graph-demo.js",
  "./js/graph-demo-script.js",
  "./vendor/d3-quadtree/d3-quadtree.js",
  "./js/i18n.js",
  "./js/i18n_server.js",
  "./js/i18n-en.js",
  "./js/i18n-zh.js",
  "./js/i18n_server_zh.js",
  "./js/editor-entry.js",
  "./js/editor-media.js",
  "./js/icons.js",
  "./js/image-viewer.js",
  "./js/pdf-preview.js",
  "./js/xmind-detail-ui.js",
  "./js/xmind-editor-model.js",
  "./js/xmind-preview.js",
  "./js/image-copy.js",
  "./js/image-copy-model.js",
  "./js/image-paste.js",
  "./js/image-paste-model.js",
  "./js/review-model.js",
  "./js/image-viewer-model.js",
  "./js/infohub-panel.js",
  "./js/inspector.js",
  "./js/inspector-body.js",
  "./js/inspector-multi.js",
  "./js/selection-model.js",
  "./js/inspector-width.js",
  "./js/read-edit-mode.js",
  "./js/login.js",
  "./js/marker-actions.js",
  "./js/markers.js",
  "./js/mind-settings.js",
  "./js/mind-node-state.js",
  "./js/mind.js",
  "./js/mobile-core.js",
  "./js/mobile-ui.js",
  "./js/mobile-scope-model.js",
  "./js/assistant-inherit-model.js",
  "./js/assistant-models-model.js",
  "./js/assistant-models-ui.js",
  "./js/assistant-models-modal.js",
  "./js/mobile-tunnel-model.js",
  "./js/remote-access-model.js",
  "./js/needs-model.js",
  "./js/needs-ui.js",
  "./js/line-fold-scroll.js",
  "./js/review-claims.js",
  "./js/acp-engines-panel.js",
  "./js/agent-messages.js",
  "./js/agent-messages-model.js",
  "./js/agent-conversation.js",
  "./js/agent-conversation-model.js",
  "./js/node-model.js",
  "./js/physics.js",
  "./js/providers-panel.js",
  "./js/rich-model.js",
  "./js/ark-link-model.js",
  "./js/ark-links.js",
  "./js/session-context-model.js",
  "./js/setup-review-model.js",
  "./js/setup-health-model.js",
  "./js/setup-devices-model.js",
  "./js/location-size-model.js",
  "./js/location-size.js",
  "./js/resource-open-model.js",
  "./js/resource-open.js",
  "./js/starter-prompts.js",
  "./js/prompt-library-model.js",
  "./js/starter-token-store.js",
  "./js/session-dock.js",
  "./js/session-sideask.js",
  "./js/session-notes.js",
  "./js/session-library.js",
  "./js/session-model.js",
  "./js/session-notices.js",
  "./js/session-notices-model.js",
  "./js/session-notices-panel.js",
  "./js/agent-questions-ui.js",
  "./js/gpu-model.js",
  "./js/gpu-panel.js",
  "./js/views/gpu-admin-modal.js",
  "./js/session-workspace.js",
  "./js/session-steer-uptake.js",
  "./js/session-throughput.js",
  "./js/session-handoff.js",
  "./js/session-sidebar.js",
  "./js/remote-worker-card.js",
  "./js/notifications-center.js",
  "./js/session-presets.js",
  "./js/session-composer-store.js",
  "./js/session-compliance-ui.js",
  "./js/assistant-budget-ui.js",
  "./js/rename-dialogs.js",
  "./js/session-sidebar-model.js",
  "./js/launch-dialog-model.js",
  "./js/single-flight.js",
  "./js/model-accounts-host.js",
  "./js/model-accounts-model.js",
  "./js/model-accounts-project-model.js",
  "./js/model-accounts-import-modal.js",
  "./js/model-account-manager.js",
  "./js/quota-bar-model.js",
  "./js/quota-bar.js",
  "./js/model-accounts-panel.js",
  "./js/personal-model-accounts-panel.js",
  "./js/prompt-run-model.js",
  "./js/session-stream.js",
  "./js/session-stream-model.js",
  "./js/session-thread-parts.js",
  "./js/session-activity-fold.js",
  "./js/session-activity.js",
  "./js/session-activity-model.js",
  "./js/session-jump-pill.js",
  "./js/session-jump-pill-model.js",
  "./js/session-images.js",
  "./js/session-menu.js",
  "./js/session-list-dom.js",
  "./js/session-touch.js",
  "./js/shortcuts.js",
  "./js/skills-panel.js",
  "./js/state.js",
  "./js/text-zoom.js",
  "./js/text-zoom-model.js",
  "./js/topic-actions.js",
  "./js/topic-explorer-model.js",
  "./js/topic-explorer.js",
  "./js/topic-model.js",
  "./js/unit-edit.js",
  "./js/unit-menu.js",
  "./js/import-ark.js",
  "./js/board-model.js",
  "./js/board-prefs.js",
  "./js/board-ui.js",
  "./js/workspace-routes.js",
  "./js/show-more.js",
  "./js/home-flags.js",
  "./js/home-center.js",
  "./js/home-center-model.js",
  "./js/mention-model.js",
  "./js/mention-picker.js",
  "./js/prompt-picker-model.js",
  "./js/prompt-picker.js",
  "./js/import-ark-model.js",
  "./js/project-move.js",
  "./js/project-move-model.js",
  "./js/export-menu.js",
  "./js/unit-references.js",
  "./js/viz.js",
  "./js/workbench.js",
  "./js/terminal-panel.js",
  "./js/terminal-model.js",
  "./vendor/xterm/xterm.js",
  "./vendor/xterm/xterm.css",
  "./vendor/xterm/addon-fit.js",
  "./vendor/xterm/addon-web-links.js",
  "./vendor/xterm/addon-unicode11.js",
  "./vendor/xterm/addon-search.js",
  "./js/changes-panel.js",
  "./js/search-model.js",
  "./js/search-view.js",
  "./js/node-reveal.js",
  "./js/locate-map.js",
  "./js/topic-menu.js",
  "./js/locate-map-model.js",
  "./js/filter-group-model.js",
  "./js/filter-chip-menu.js",
  "./js/tag-tree.js",
  "./js/tag-tree-model.js",
  "./js/scroll-sync-model.js",
  "./js/scroll-sync.js",
  "./js/local-graph-model.js",
  "./js/local-graph-view.js",
  "./js/layout-presets.js",
  "./js/workbench-model.js",
  "./js/views/agent-connect.js",
  "./js/project-picker-model.js",
  "./js/project-state-model.js",
  "./js/project-switch-model.js",
  "./js/project-picker.js",
  "./js/project-storage-model.js",
  "./js/project-storage-panel.js",
  "./js/views/agent-tokens-model.js",
  "./js/views/agent-tokens.js",
  "./js/token-curve-prefs.js",
  "./js/token-curve-settings-ui.js",
  "./js/views/inbox-tokens.js",
  "./js/views/terminal-account-panel.js",
  "./js/inbox-model.js",
  "./js/task-handoff-model.js",
  "./js/inbox.js",
  "./js/views/agent-rules-panel.js",
  "./js/views/agent-rules-modal.js",
  "./js/views/projects-list-panel.js",
  "./js/views/archive-panel.js",
  "./js/views/project-info-panel.js",
  "./js/agent-list-model.js",
  "./js/projects-list-model.js",
  "./js/views/trash-panel.js",
  "./js/views/chat.js",
  "./js/views/distribution.js",
  "./js/views/editor.js",
  "./js/views/editor-panels.js",
  "./js/views/myboard.js",
  "./js/views/ideas.js",
  "./js/views/map-page.js",
  "./js/views/map.js",
  "./js/views/node-editor.js",
  "./js/views/node-outline-bridge.js",
  "./js/views/node-revision-view.js",
  "./js/views/onboarding.js",
  "./js/views/onboarding-quick-start.js",
  "./js/views/onboarding-showcase-model.js",
  "./js/views/onboarding-showcase.js",
  "./js/views/onboarding-walkthrough.js",
  "./js/views/prompt-library.js",
  "./js/views/overview.js",
  "./js/views/home-banners.js",
  "./js/views/home-summary.js",
  "./js/views/simple-home.js",
  "./js/views/simple-home-comments.js",
  "./js/views/plan.js",
  "./js/views/production.js",
  "./js/views/review.js",
  "./js/views/settings-markers.js", "./js/views/settings-lines.js",
  "./js/views/settings-layout-model.js",
  "./js/views/settings.js",
  "./js/views/mobile-tunnel-panel.js",
  "./js/views/remote-access-panel.js",
  "./js/views/setup-relocate.js",
  "./js/views/setup-health.js",
  "./js/views/server-settings.js",
  "./js/views/assistant-settings-panel.js",
  "./js/views/setup-resources.js",
  "./js/views/deploy-command-panel.js",
  "./js/views/tasks.js",
  "./js/views/topic-layout.js",
  "./js/views/topics.js",
  "./js/workspace-subtab-cache.js",
];

self.ARK_SHELL_ASSETS = SHELL_ASSETS;
const BASE = new URL("./", self.location.href);
const INDEX = new URL("./index.html", BASE).href;

function isApiRequest(url) {
  return url.pathname.includes("/api/");
}

function isStaticDestination(request) {
  return ["script", "style", "image", "font", "manifest"].includes(request.destination);
}

async function cacheShell() {
  const cache = await caches.open(CACHE_VERSION);
  const response = await fetch(INDEX, { cache: "no-store" });
  if (!response.ok || response.redirected) return;
  const html = await response.clone().text();
  const version = html.match(/name="ark-build" content="([A-Za-z0-9_.-]+)"/)?.[1];
  if (!version || html.includes('class="login-form"')) return; // Never store a sign-in form/CSRF token as the shell.
  // Reuse versioned HTTP-cache entries from the completed first visit. Bound
  // concurrency so offline preparation cannot saturate a slow connection.
  const assets = SHELL_ASSETS.filter((path) => path !== "./" && path !== "./index.html");
  let cursor = 0;
  await Promise.all(Array.from({ length: 3 }, async () => {
    while (cursor < assets.length) {
      const url = new URL(assets[cursor++], BASE);
      url.searchParams.set("v", version);
      const asset = await fetch(url.href);
      if (!asset.ok || asset.redirected || !asset.headers.get("Cache-Control")?.includes("immutable")) throw new Error("Shell asset unavailable or release changed");
      await cache.put(url.href, asset);
    }
  }));
  await cache.put(INDEX, response);
}

self.addEventListener("install", (event) => {
  event.waitUntil((async () => {
    await cacheShell().catch(() => {});
    await self.skipWaiting();
  })());
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    const keys = await caches.keys();
    const previous = keys.filter((key) => key.startsWith("ark-shell-") && key !== CACHE_VERSION).at(-1);
    await Promise.all(keys.filter((key) => key.startsWith("ark-shell-") && key !== CACHE_VERSION && key !== previous).map((key) => caches.delete(key)));
    await self.clients.claim();
    // Never navigate open windows here: a forced reload mid-session threw
    // users back to the boot screen and lost unsaved input.  Requests are
    // versioned, so an open tab keeps working; the page offers a reload
    // (see mobile-ui.js "ark:update-ready") and the new shell applies on the
    // next navigation.
  })());
});

// ------------------------------------------------------------------ media
// Project images (GET /api/media/<id>/raw, /thumb, /project/<id>/raw requested
// as an image) are served cache-first and revalidated in the background.  The
// cache belongs to one account: the page sends the server's opaque cache_id
// ("ark-media-identity") after sign-in and "ark-media-clear" on sign-out;
// images of any other account are deleted then.  Without a known account
// nothing is cached.  A revalidation answered 401/403/404 (signed out, grant
// revoked) deletes the entry.  Bounded to MEDIA_MAX_ENTRIES / MEDIA_MAX_BYTES
// (oldest first).
const MEDIA_PREFIX = "ark-media-";
const MEDIA_META = "ark-media-meta";
const MEDIA_MAX_ENTRIES = 800;
const MEDIA_MAX_BYTES = 256 * 1024 * 1024;
const MEDIA_MAX_ITEM = 6 * 1024 * 1024;
// A cached image is shown without a request; it is revalidated in the
// background at most this often (a page full of thumbnails must not occupy
// every connection with revalidations on a slow link).
const MEDIA_RECHECK_MS = 30 * 60 * 1000;
let trimTimer = 0;
const MEDIA_RE = /\/api\/media\/(?:project\/)?\d+\/(?:raw|thumb)$/;
let mediaIdentity = null;

async function mediaId() {
  if (mediaIdentity !== null) return mediaIdentity;
  try {
    const meta = await caches.open(MEDIA_META);
    const stored = await meta.match(new URL("./__media_identity", BASE).href);
    mediaIdentity = stored ? await stored.text() : "";
  } catch { mediaIdentity = ""; }
  return mediaIdentity;
}

async function setMediaIdentity(id) {
  mediaIdentity = String(id || "");
  const keep = mediaIdentity ? MEDIA_PREFIX + mediaIdentity : "";
  const keys = await caches.keys();
  await Promise.all(keys.filter((key) => key.startsWith(MEDIA_PREFIX) && key !== MEDIA_META && key !== keep)
    .map((key) => caches.delete(key)));
  const meta = await caches.open(MEDIA_META);
  await meta.put(new URL("./__media_identity", BASE).href, new Response(mediaIdentity));
}

function mediaKey(url) {
  const clean = new URL(url);
  clean.searchParams.delete("mobile_token");
  return clean.href;
}

function isMediaRequest(request, url) {
  return MEDIA_RE.test(url.pathname) && request.destination === "image"
    && !url.searchParams.has("download") && !request.headers?.get?.("Range");
}

function scheduleTrim(cache) {
  if (trimTimer) return;
  trimTimer = setTimeout(() => { trimTimer = 0; trimMedia(cache).catch(() => {}); }, 5000);
}

async function trimMedia(cache) {
  const keys = await cache.keys();
  let total = 0;
  const sizes = [];
  for (const key of keys) {
    const response = await cache.match(key);
    const size = Number(response?.headers.get("Content-Length") || 0);
    sizes.push([key, size]);
    total += size;
  }
  let index = 0;
  while ((sizes.length - index > MEDIA_MAX_ENTRIES || total > MEDIA_MAX_BYTES) && index < sizes.length) {
    total -= sizes[index][1];
    await cache.delete(sizes[index][0]);
    index += 1;
  }
}

async function cachedMedia(request, event) {
  const id = await mediaId();
  if (!id) return fetch(request);
  const cache = await caches.open(MEDIA_PREFIX + id);
  const key = mediaKey(request.url);
  const cached = await cache.match(key);
  const refresh = async () => {
    const headers = {};
    const etag = cached?.headers.get("ETag");
    if (etag) headers["If-None-Match"] = etag;
    const response = await fetch(request.url, { credentials: "same-origin", headers, cache: "no-store" });
    if ([401, 403, 404].includes(response.status)) {
      await cache.delete(key);
      return response;
    }
    if (response.status === 304 && cached) {
      const headers = new Headers(cached.headers);
      headers.set("X-ARK-Cached-At", String(Date.now()));
      await cache.put(key, new Response(await cached.clone().arrayBuffer(), { status: 200, headers }));
      return cached;
    }
    const size = Number(response.headers.get("Content-Length") || 0);
    if (response.ok && !response.redirected && (await mediaId()) === id
        && String(response.headers.get("Content-Type") || "").startsWith("image/")
        && size > 0 && size <= MEDIA_MAX_ITEM) {
      const headers = new Headers(response.headers);
      headers.set("X-ARK-Cached-At", String(Date.now()));
      const body = await response.clone().arrayBuffer();
      await cache.put(key, new Response(body, { status: 200, headers }));
      scheduleTrim(cache);
    }
    return response;
  };
  if (cached) {
    const checked = Number(cached.headers.get("X-ARK-Cached-At") || 0);
    if (Date.now() - checked > MEDIA_RECHECK_MS) event.waitUntil(refresh().catch(() => {}));
    return cached;
  }
  return refresh();
}

self.addEventListener("message", (event) => {
  if (event.data && event.data.type === "SKIP_WAITING") self.skipWaiting();
  if (event.data && event.data.type === "ark-media-identity") {
    event.waitUntil?.(setMediaIdentity(event.data.id));
  }
  if (event.data && event.data.type === "ark-media-clear") {
    event.waitUntil?.(setMediaIdentity(""));
  }
});

async function clearAllShellIndex() {
  try {
    const keys = await caches.keys();
    await Promise.all(keys.filter((k) => k.startsWith("ark-shell-")).map(async (k) => {
      const c = await caches.open(k);
      await c.delete(INDEX).catch(() => {});
    }));
  } catch { /* ignore */ }
}

const STATIC_RETRY_DELAYS = [150, 450];
const RETRYABLE_STATIC_STATUS = new Set([429, 502, 503, 504]);

async function fetchStaticWithRetry(request, init) {
  let lastResponse = null;
  let lastError = null;
  for (let attempt = 0; attempt <= STATIC_RETRY_DELAYS.length; attempt++) {
    try {
      const response = await fetch(request, init);
      if (!RETRYABLE_STATIC_STATUS.has(response?.status) || attempt === STATIC_RETRY_DELAYS.length) {
        return response;
      }
      lastResponse = response;
    } catch (err) {
      lastError = err;
      if (attempt === STATIC_RETRY_DELAYS.length) throw err;
    }
    await new Promise((resolve) => setTimeout(resolve, STATIC_RETRY_DELAYS[attempt]));
  }
  if (lastResponse) return lastResponse;
  throw lastError || new Error("Static fetch failed");
}

async function networkFirstNavigation(request, event) {
  const cache = await caches.open(CACHE_VERSION);
  const network = (async () => {
    const response = await fetch(request, { cache: "no-store" });
    if (response.redirected && response.url) {
      if (/\/login(\?|$)/.test(response.url)) await clearAllShellIndex();
      return Response.redirect(response.url, 302);
    }
    if (response.ok && !response.redirected && response.headers.get("Content-Type")?.includes("text/html")) {
      const html = await response.clone().text();
      if (html.includes('name="ark-build"') && html.includes('id="app"') && !html.includes('class="login-form"')) {
        await cache.put(INDEX, response.clone());
      }
    }
    return response;
  })();
  event.waitUntil(network.catch(() => {}));
  const fallback = await cache.match(INDEX);
  if (!fallback) {
    return network.catch(async (err) => {
      const anyCached = await caches.match(INDEX);
      if (anyCached) return anyCached;
      throw err;
    });
  }
  let timer;
  try {
    return await Promise.race([
      network.catch(() => fallback),
      new Promise((resolve) => { timer = setTimeout(() => resolve(fallback), 2500); }),
    ]);
  } finally { clearTimeout(timer); }
}

async function cachedStatic(request) {
  const cache = await caches.open(CACHE_VERSION);
  const versioned = new URL(request.url).searchParams.has("v");
  if (versioned) {
    const cached = await caches.match(request);
    if (cached) return cached;
  }
  try {
    const response = await fetchStaticWithRetry(request, { cache: versioned ? "default" : "no-cache" });
    if (response?.redirected && /\/login(\?|$)/.test(response.url || "")) {
      await clearAllShellIndex();
      return new Response("", { status: 401, statusText: "Authentication required" });
    }
    const stale = response?.headers?.get?.("X-ARK-Stale-Build") === "1";
    if (stale) {
      await clearAllShellIndex();
      const build = response.headers.get("X-ARK-Build") || "";
      try {
        const windows = await self.clients?.matchAll?.({ type: "window" });
        if (Array.isArray(windows)) {
          for (const client of windows) {
            client.postMessage?.({ type: "ark-stale-build", build });
          }
        }
      } catch { /* ignore */ }
      return response;
    }
    if (response?.ok && !response.redirected && (!versioned || response.headers.get("Cache-Control")?.includes("immutable")) && !response.headers.get("Content-Type")?.includes("text/html")) {
      cache.put(request, response.clone()).catch(() => {});
    }
    return response;
  } catch {
    // Matching a different ?v can mix module versions after a deployment.
    const cached = await caches.match(request);
    return cached || Response.error();
  }
}

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;
  let url;
  try {
    url = new URL(request.url);
  } catch {
    return;
  }
  if (url.origin !== self.location.origin) return;
  // Other API requests (including streams and artifacts) always go to the
  // network.  Project data in the shell cache would leak between accounts.
  if (isMediaRequest(request, url)) {
    event.respondWith(cachedMedia(request, event));
    return;
  }
  if (isApiRequest(url)) return;
  if (url.pathname === new URL("./login", BASE).pathname || url.pathname === new URL("./logout", BASE).pathname) return;
  // The desktop app's one-time sign-in (/__ark_desktop/...) goes straight to
  // the server: fetched here, its cookie was lost on WebKitGTK and the window
  // showed the "belongs to the desktop app" page.
  if (url.pathname.startsWith("/__ark_desktop/")) return;
  if (request.mode === "navigate") {
    if (request.destination === "iframe" || url.pathname.startsWith(new URL("./onboarding-showcase/", BASE).pathname) || url.pathname.endsWith("/plugin-frame.html") || url.pathname.endsWith("/viz-frame.html")) return;
    event.respondWith(networkFirstNavigation(request, event));
    return;
  }
  if (isStaticDestination(request)) {
    event.respondWith(cachedStatic(request));
  }
});
