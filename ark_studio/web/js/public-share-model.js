// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, DOM-free view model and safe Markdown AST parser for the anonymous
// read-only public share page (T-0765 project share & T-0958 single-unit share,
// /share/{token}). It must stay dependency-free: the page is served without a
// session and only the files in publicShareAssets
// (server/internal/server/routes_public_share.go) are reachable, so it cannot
// load the app's i18n bundle. The small bilingual dictionary below is the
// page's own string table; keep EN and ZH keys in parity (tested in
// tests/js/pm_wave3_ui.test.mjs and tests/js/public_share_unit.test.mjs).

/* i18n-ignore-start */
export const PUBLIC_SHARE_STRINGS = {
  en: {
    loading: "Loading read-only view…",
    read_only: "Read-only",
    unit_read_only: "Read-only shared node",
    unit_banner_note: "Anonymous view · no sign-in required · edits disabled",
    scrubbed_badge: "Paths & secrets scrubbed",
    project_label: "Project: {name}",
    roadmap: "Roadmap",
    goal: "Goal",
    now: "Now",
    next: "Next",
    units: "Public items",
    quests: "Open quests",
    quest_hint: "Quests are open tasks the project welcomes help with. Contact the maintainers to claim one.",
    recurring: "Recurring",
    no_roadmap: "No public roadmap milestones yet.",
    no_units: "No public items yet.",
    created: "Created {date}",
    updated: "Updated {date}",
    expires: "Expires {date}",
    attachments: "Attachments",
    comments: "Comments",
    no_comments: "No comments.",
    empty_body: "No content.",
    download: "Download",
    preview: "Preview",
    open_file: "Open",
    close: "Close",
    theme_light: "Light",
    theme_dark: "Dark",
    anonymous: "Anonymous",
    attachment_unavailable: "Attachment unavailable",
    footer: "Shared via ARK Studio · read-only snapshot",
    "err.revoked.title": "Share link revoked",
    "err.revoked.body": "The project owner has revoked this public link.",
    "err.expired.title": "Share link expired",
    "err.expired.body": "This public link has expired. Ask the project owner for a new one.",
    "err.not_found.title": "Share link not found",
    "err.not_found.body": "This public link does not exist or the content is no longer shared.",
    "err.rate_limited.title": "Too many requests",
    "err.rate_limited.body": "Please wait a minute and reload the page.",
    "err.generic.title": "Unable to load",
    "err.generic.body": "The shared view could not be loaded. Please try again later.",
    "kind.start": "Started",
    "kind.ok": "Worked",
    "kind.merge": "Merged",
    "kind.fail": "Failed or stopped",
    "kind.turn": "Changed direction",
    "status.inbox": "Inbox",
    "status.open": "Open",
    "status.active": "In progress",
    "status.review": "In review",
    "status.blocked": "Blocked",
    "status.done": "Done",
    "status.abandoned": "Abandoned",
    "status.archived": "Archived",
    "imp.p0": "P0 · Critical",
    "imp.p1": "P1 · High",
    "imp.p2": "P2 · Normal",
    "imp.p3": "P3 · Low",
    "type.idea": "Idea",
    "type.question": "Question",
    "type.claim": "Claim",
    "type.evidence": "Evidence",
    "type.story": "Story",
    "type.related_work": "Related work",
    "type.topic": "Topic",
    "type.method": "Method",
    "type.experiment": "Experiment",
    "type.run": "Run",
    "type.task": "Task",
    "type.milestone": "Milestone",
    "type.artifact": "Artifact",
    "type.resource": "Resource",
    "type.agent": "Agent",
    "type.host": "Host",
    "type.production": "Production",
    "type.outreach": "Outreach",
    "type.decision": "Decision",
    "type.source": "Source",
    "type.note": "Note",
  },
  zh: {
    loading: "正在加载只读视图…",
    read_only: "只读",
    unit_read_only: "只读节点分享",
    unit_banner_note: "匿名访问 · 无需登录 · 不可修改",
    scrubbed_badge: "已脱敏路径与密钥",
    project_label: "项目：{name}",
    roadmap: "路线图",
    goal: "目标",
    now: "当前",
    next: "下一步",
    units: "公开条目",
    quests: "开放任务",
    quest_hint: "开放任务是项目欢迎外部协助的工作，请联系维护者认领。",
    recurring: "周期性",
    no_roadmap: "暂无公开的路线图节点。",
    no_units: "暂无公开条目。",
    created: "创建于 {date}",
    updated: "更新于 {date}",
    expires: "到期 {date}",
    attachments: "附件",
    comments: "评论",
    no_comments: "暂无评论。",
    empty_body: "暂无正文内容。",
    download: "下载",
    preview: "预览",
    open_file: "打开",
    close: "关闭",
    theme_light: "浅色",
    theme_dark: "深色",
    anonymous: "匿名",
    attachment_unavailable: "附件不可用",
    footer: "通过 ARK Studio 分享 · 只读快照",
    "err.revoked.title": "分享链接已吊销",
    "err.revoked.body": "项目所有者已吊销此公开链接。",
    "err.expired.title": "分享链接已过期",
    "err.expired.body": "此公开链接已过期，请向项目所有者索取新链接。",
    "err.not_found.title": "未找到分享链接",
    "err.not_found.body": "此公开链接不存在，或对应内容已停止分享。",
    "err.rate_limited.title": "请求过于频繁",
    "err.rate_limited.body": "请稍候一分钟后刷新页面。",
    "err.generic.title": "无法加载",
    "err.generic.body": "无法加载分享视图，请稍后重试。",
    "kind.start": "开始",
    "kind.ok": "有效",
    "kind.merge": "合流",
    "kind.fail": "无效或停止",
    "kind.turn": "改变方向",
    "status.inbox": "收件箱",
    "status.open": "待办",
    "status.active": "进行中",
    "status.review": "评审中",
    "status.blocked": "受阻",
    "status.done": "已完成",
    "status.abandoned": "已放弃",
    "status.archived": "已归档",
    "imp.p0": "P0 · 紧急",
    "imp.p1": "P1 · 高",
    "imp.p2": "P2 · 中",
    "imp.p3": "P3 · 低",
    "type.idea": "想法",
    "type.question": "问题",
    "type.claim": "论断",
    "type.evidence": "证据",
    "type.story": "主线",
    "type.related_work": "相关工作",
    "type.topic": "主题",
    "type.method": "方法",
    "type.experiment": "实验",
    "type.run": "运行",
    "type.task": "任务",
    "type.milestone": "里程碑",
    "type.artifact": "成果",
    "type.resource": "资源",
    "type.agent": "智能体",
    "type.host": "主机",
    "type.production": "产出",
    "type.outreach": "外联",
    "type.decision": "决策",
    "type.source": "来源",
    "type.note": "笔记",
  },
};
/* i18n-ignore-end */

/** Pick "zh" or "en" from ?lang=, stored preference, then browser languages. */
export function pickShareLang({ search = "", stored = "", languages = [] } = {}) {
  try {
    const q = new URLSearchParams(search || "").get("lang");
    if (q === "en" || q === "zh") return q;
  } catch { /* ignore malformed query */ }
  if (stored === "en" || stored === "zh") return stored;
  for (const l of Array.isArray(languages) ? languages : []) {
    const s = String(l || "").toLowerCase();
    if (s.startsWith("zh")) return "zh";
    if (s.startsWith("en")) return "en";
  }
  return "en";
}

/** Translator bound to a language; unknown keys fall back to EN, then the key. */
export function shareTranslator(lang) {
  const dict = PUBLIC_SHARE_STRINGS[lang] || PUBLIC_SHARE_STRINGS.en;
  return (key, vars = {}) => {
    let text = dict[key] ?? PUBLIC_SHARE_STRINGS.en[key] ?? key;
    for (const [k, v] of Object.entries(vars)) text = text.replaceAll(`{${k}}`, String(v));
    return text;
  };
}

/** Map an HTTP status + error code from /api/public/share/{token} to an error kind. */
export function shareErrorKind(status, code = "") {
  const c = String(code || "").toUpperCase();
  if (c === "SHARE_REVOKED") return "revoked";
  if (c === "SHARE_EXPIRED") return "expired";
  if (status === 429 || c === "RATE_LIMITED") return "rate_limited";
  if (status === 404 || c === "SHARE_NOT_FOUND" || c === "PROJECT_NOT_FOUND" || c === "UNIT_NOT_FOUND") return "not_found";
  if (status === 403) return "revoked";
  return "generic";
}

/** Read the share token from the page's <meta name="ark-share-token"> value (validated). */
export function validShareToken(raw) {
  const tok = String(raw || "").trim();
  return /^arks_[A-Za-z0-9_-]{8,96}$/.test(tok) ? tok : "";
}

const STATUS_ORDER = ["active", "review", "open", "blocked", "done"];

/**
 * Build the render model for a project share payload. Never trusts shape:
 * every field is coerced, unknown lanes are kept under a fallback lane, and
 * the Quest section is present only when the server says quest_enabled.
 */
export function shareViewModel(payload = {}) {
  const p = payload && typeof payload === "object" ? payload : {};
  const project = p.project && typeof p.project === "object" ? p.project : {};
  const str = (v) => (typeof v === "string" ? v : v == null ? "" : String(v));
  const arr = (v) => (Array.isArray(v) ? v : []);

  let roadmap = null;
  if (p.roadmap && typeof p.roadmap === "object") {
    const lanes = arr(p.roadmap.lanes).map((l) => ({
      id: str(l?.id), name: str(l?.name) || str(l?.id), question: str(l?.question), now: str(l?.now), next: str(l?.next), points: [],
    }));
    const byId = new Map(lanes.map((l) => [l.id, l]));
    let orphan = null;
    for (const pt of arr(p.roadmap.points)) {
      const point = {
        id: str(pt?.id), date: str(pt?.date), kind: str(pt?.kind) || "start", label: str(pt?.label),
        note: str(pt?.note), units: arr(pt?.units).map((u) => ({ uid: str(u?.uid), title: str(u?.title) })),
      };
      let lane = byId.get(str(pt?.lane));
      if (!lane) {
        if (!orphan) { orphan = { id: "", name: "", question: "", now: "", next: "", points: [] }; lanes.push(orphan); }
        lane = orphan;
      }
      lane.points.push(point);
    }
    for (const l of lanes) l.points.sort((a, b) => a.date.localeCompare(b.date) || a.label.localeCompare(b.label));
    roadmap = {
      goal: str(p.roadmap.goal),
      updatedAt: str(p.roadmap.updated_at),
      lanes: lanes.filter((l) => l.points.length || l.now || l.next || l.question),
    };
  }

  const units = arr(p.units).map((u) => ({
    uid: str(u?.uid), type: str(u?.type), title: str(u?.title), status: str(u?.status) || "open",
    importance: str(u?.importance), summary: str(u?.summary), tags: arr(u?.tags).map(str), updatedAt: str(u?.updated_at),
  })).sort((a, b) => {
    const ra = STATUS_ORDER.indexOf(a.status); const rb = STATUS_ORDER.indexOf(b.status);
    return (ra < 0 ? 99 : ra) - (rb < 0 ? 99 : rb) || a.uid.localeCompare(b.uid);
  });

  const questEnabled = p.quest_enabled === true;
  const quests = questEnabled ? arr(p.quests).map((q) => ({
    uid: str(q?.uid), title: str(q?.title), status: str(q?.status) || "open", importance: str(q?.importance),
    recurring: q?.recurring === true, summary: str(q?.summary), checklist: arr(q?.checklist).map(str),
    tags: arr(q?.tags).map(str), claimHint: str(q?.claim_hint),
  })) : [];

  return {
    title: str(p.share_label) || str(project.name),
    projectName: str(project.name),
    description: str(project.description),
    updatedAt: str(project.updated_at),
    roadmap,
    units,
    questEnabled,
    quests,
  };
}

/** Report whether a /api/public/share/{token} payload is a single-unit share (T-0958). */
export function isUnitSharePayload(payload) {
  return Boolean(payload && typeof payload === "object" && payload.scope === "unit" && payload.unit && typeof payload.unit === "object");
}

const SHARE_MEDIA_PATH_RE = /^\/api\/public\/share\/arks_[A-Za-z0-9_-]{8,96}\/media\/\d+(?:\?download=1)?$/;

/** Validate a URL for safe anonymous rendering (never allows javascript:, data:, file:, or /api/media/). */
export function safeShareUrl(rawUrl, kind = "link") {
  const s = String(rawUrl || "").trim();
  if (!s || s === "#attachment-unavailable") return "";
  if (SHARE_MEDIA_PATH_RE.test(s)) return s;
  if (kind === "link" && /^#[A-Za-z0-9_.:-]+$/.test(s)) return s;
  if (/^https:\/\//i.test(s)) return s;
  if (kind === "link" && /^http:\/\//i.test(s)) return s;
  return "";
}

/** Classify a shared attachment for inline rendering: image | video | audio | pdf | file. */
export function classifyShareMedia(item = {}) {
  const mime = String(item?.mime || "").toLowerCase();
  const name = String(item?.filename || "").toLowerCase();
  if (item?.isImage || item?.is_image || mime.startsWith("image/") || /\.(?:png|jpe?g|webp|gif|svg|avif)$/.test(name)) {
    return "image";
  }
  if (mime.startsWith("video/") || /\.(?:mp4|webm|mov|m4v|ogv)$/.test(name)) return "video";
  if (mime.startsWith("audio/") || /\.(?:mp3|wav|ogg|m4a|flac)$/.test(name)) return "audio";
  if (mime === "application/pdf" || name.endsWith(".pdf")) return "pdf";
  return "file";
}

/** Build the render model for a single-unit read-only share payload (T-0958 / D-0798). */
export function unitShareViewModel(payload = {}) {
  const p = payload && typeof payload === "object" ? payload : {};
  const u = p.unit && typeof p.unit === "object" ? p.unit : {};
  const str = (v) => (typeof v === "string" ? v : v == null ? "" : String(v));
  const arr = (v) => (Array.isArray(v) ? v : []);
  const includeAttachments = p.include_attachments === true;
  const includeComments = p.include_comments === true;
  const media = includeAttachments ? arr(u.media).map((m) => {
    const url = safeShareUrl(m?.url, "image");
    const filename = str(m?.filename) || "attachment";
    const mime = str(m?.mime);
    const isImage = m?.is_image === true;
    const category = classifyShareMedia({ filename, mime, isImage });
    const downloadUrl = SHARE_MEDIA_PATH_RE.test(url) ? `${url.split("?")[0]}?download=1` : url;
    return {
      id: Number(m?.id) || 0,
      url,
      downloadUrl,
      filename,
      mime,
      kind: str(m?.kind),
      caption: str(m?.caption),
      isImage,
      category,
      createdAt: str(m?.created_at),
    };
  }).filter((m) => Boolean(m.url)) : [];

  const comments = includeComments ? arr(u.comments).map((c) => ({
    author: str(c?.author),
    createdAt: str(c?.created_at),
    body: str(c?.body),
  })) : [];

  return {
    scope: "unit",
    shareLabel: str(p.share_label),
    projectName: str(p.project_name),
    expiresAt: str(p.expires_at),
    includeAttachments,
    includeComments,
    scrubSensitive: p.scrub_sensitive !== false,
    unit: {
      uid: str(u.uid),
      type: str(u.type) || "note",
      title: str(u.title) || str(u.uid),
      status: str(u.status) || "open",
      importance: str(u.importance),
      tags: arr(u.tags).map(str).filter(Boolean),
      body: str(u.body),
      createdAt: str(u.created_at),
      updatedAt: str(u.updated_at),
      media,
      comments,
    },
  };
}

/** Short YYYY-MM-DD for an ISO timestamp (empty when unparsable). */
export function shortDate(iso) {
  const s = String(iso || "");
  const m = /^(\d{4}-\d{2}-\d{2})/.exec(s);
  return m ? m[1] : "";
}

// ============================================================ Pure Markdown AST parser (CSP-safe, zero HTML sinks)

function splitTableRow(line) {
  let s = line.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|")) s = s.slice(0, -1);
  return s.split("|").map((c) => c.trim());
}

function parseTableAligns(line) {
  if (!line || !line.includes("-")) return null;
  const cells = splitTableRow(line);
  if (!cells.length) return null;
  const aligns = [];
  for (const c of cells) {
    if (!/^:?-{3,}:?$/.test(c)) return null;
    if (c.startsWith(":") && c.endsWith(":")) aligns.push("center");
    else if (c.endsWith(":")) aligns.push("right");
    else if (c.startsWith(":")) aligns.push("left");
    else aligns.push("");
  }
  return aligns;
}

/** Parse inline Markdown tokens into a safe AST (code, images, links, bold, italic, strike). */
export function parseShareInline(text) {
  const s = String(text || "");
  const out = [];
  let i = 0;
  const pushText = (t) => {
    if (!t) return;
    if (out.length && out[out.length - 1].type === "text") out[out.length - 1].text += t;
    else out.push({ type: "text", text: t });
  };
  while (i < s.length) {
    const rest = s.slice(i);
    // Inline code
    if (s[i] === "`") {
      const m = /^(`+)([^`]+?)\1/.exec(rest);
      if (m) {
        out.push({ type: "code", text: m[2] });
        i += m[0].length;
        continue;
      }
    }
    // Image: ![alt](src)
    if (s[i] === "!" && s[i + 1] === "[") {
      const m = /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/.exec(rest);
      if (m) {
        const src = safeShareUrl(m[2], "image");
        if (src) out.push({ type: "image", alt: m[1], src });
        else out.push({ type: "unavailable", label: m[1] });
        i += m[0].length;
        continue;
      }
    }
    // Link: [label](href)
    if (s[i] === "[") {
      const m = /^\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/.exec(rest);
      if (m) {
        const href = safeShareUrl(m[2], "link");
        if (href) out.push({ type: "link", href, children: parseShareInline(m[1]) });
        else if (m[2] === "#attachment-unavailable") out.push({ type: "unavailable", label: m[1] });
        else pushText(m[1]);
        i += m[0].length;
        continue;
      }
    }
    // Bold **...** or __...__ (no regex lookbehind: Safari < 16.4 compatibility)
    if ((s[i] === "*" && s[i + 1] === "*") || (s[i] === "_" && s[i + 1] === "_")) {
      const m = /^(\*\*|__)(\S(?:.*?\S)?)\1/.exec(rest);
      if (m) {
        out.push({ type: "strong", children: parseShareInline(m[2]) });
        i += m[0].length;
        continue;
      }
    }
    // Strikethrough ~~...~~
    if (s[i] === "~" && s[i + 1] === "~") {
      const m = /^~~(\S(?:.*?\S)?)~~/.exec(rest);
      if (m) {
        out.push({ type: "del", children: parseShareInline(m[1]) });
        i += m[0].length;
        continue;
      }
    }
    // Italic *...* or _..._
    if (s[i] === "*" || s[i] === "_") {
      const m = /^(\*|_)(\S(?:[^*_]*?\S)?)\1/.exec(rest);
      if (m) {
        out.push({ type: "em", children: parseShareInline(m[2]) });
        i += m[0].length;
        continue;
      }
    }
    // Bare https:// URL
    if (rest.startsWith("https://") || rest.startsWith("http://")) {
      const m = /^(https?:\/\/[^\s<>()[\]]+)/.exec(rest);
      if (m) {
        const clean = m[1].replace(/[.,;:!?]+$/, "");
        const href = safeShareUrl(clean, "link");
        if (href) out.push({ type: "link", href, children: [{ type: "text", text: clean }] });
        else pushText(clean);
        i += clean.length;
        continue;
      }
    }
    pushText(s[i]);
    i += 1;
  }
  return out;
}

/** Parse Markdown text into a safe block AST (headings, paragraphs, tables, fenced code, lists, quotes, hr). */
export function parseShareMarkdown(markdown) {
  const lines = String(markdown || "").replace(/\r\n?/g, "\n").split("\n");
  const blocks = [];
  let i = 0;
  const isBlockStart = (idx) => {
    const ln = lines[idx];
    if (ln == null) return true;
    const t = ln.trim();
    if (!t) return true;
    if (/^(?:```|~~~)/.test(t)) return true;
    if (/^#{1,6}\s+/.test(t)) return true;
    if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(t)) return true;
    if (/^>\s?/.test(t)) return true;
    if (/^\s*[-*+]\s+/.test(ln) || /^\s*\d+\.\s+/.test(ln)) return true;
    if (ln.includes("|") && idx + 1 < lines.length && parseTableAligns(lines[idx + 1])) return true;
    return false;
  };

  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();
    if (!trimmed) { i += 1; continue; }

    // Fenced code block
    const fence = /^(```+|~~~+)\s*([A-Za-z0-9_+#.-]*)\s*$/.exec(trimmed);
    if (fence) {
      const mark = fence[1][0];
      const len = fence[1].length;
      const lang = fence[2] || "";
      const buf = [];
      i += 1;
      while (i < lines.length) {
        const end = lines[i].trim();
        if (end.startsWith(mark.repeat(len)) && end.replaceAll(mark, "").trim() === "") { i += 1; break; }
        buf.push(lines[i]);
        i += 1;
      }
      blocks.push({ type: "code", lang, text: buf.join("\n") });
      continue;
    }

    // ATX heading
    const heading = /^(#{1,6})\s+(.+?)\s*#*\s*$/.exec(trimmed);
    if (heading) {
      blocks.push({ type: "heading", level: heading[1].length, children: parseShareInline(heading[2]) });
      i += 1;
      continue;
    }

    // Horizontal rule
    if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      blocks.push({ type: "hr" });
      i += 1;
      continue;
    }

    // GFM Table
    if (line.includes("|") && i + 1 < lines.length) {
      const aligns = parseTableAligns(lines[i + 1]);
      if (aligns) {
        const headers = splitTableRow(line).map((c) => parseShareInline(c));
        i += 2;
        const rows = [];
        while (i < lines.length && lines[i].trim() && lines[i].includes("|")) {
          rows.push(splitTableRow(lines[i]).map((c) => parseShareInline(c)));
          i += 1;
        }
        blocks.push({ type: "table", headers, aligns, rows });
        continue;
      }
    }

    // Blockquote
    if (/^>\s?/.test(trimmed)) {
      const qLines = [];
      while (i < lines.length && /^>\s?/.test(lines[i].trim())) {
        qLines.push(lines[i].trim().replace(/^>\s?/, ""));
        i += 1;
      }
      blocks.push({ type: "blockquote", blocks: parseShareMarkdown(qLines.join("\n")) });
      continue;
    }

    // Unordered or ordered list (with GFM task checkbox support)
    const ul = /^\s*[-*+]\s+(.*)$/.exec(line);
    const ol = /^\s*\d+\.\s+(.*)$/.exec(line);
    if (ul || ol) {
      const ordered = Boolean(ol);
      const itemRe = ordered ? /^\s*\d+\.\s+(.*)$/ : /^\s*[-*+]\s+(.*)$/;
      const items = [];
      while (i < lines.length) {
        const m = itemRe.exec(lines[i]);
        if (!m) break;
        let text = m[1];
        let checked = null;
        if (!ordered) {
          const chk = /^\[([ xX])\]\s+(.*)$/.exec(text);
          if (chk) { checked = chk[1].toLowerCase() === "x"; text = chk[2]; }
        }
        items.push({ checked, children: parseShareInline(text) });
        i += 1;
      }
      blocks.push({ type: "list", ordered, items });
      continue;
    }

    // Paragraph (join contiguous non-block lines)
    const pLines = [line];
    i += 1;
    while (i < lines.length && !isBlockStart(i)) {
      pLines.push(lines[i]);
      i += 1;
    }
    const children = [];
    for (let k = 0; k < pLines.length; k += 1) {
      if (k > 0) children.push({ type: "br" });
      children.push(...parseShareInline(pLines[k]));
    }
    blocks.push({ type: "paragraph", children });
  }
  return blocks;
}
