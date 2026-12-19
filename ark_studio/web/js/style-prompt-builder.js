// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Structured Agent Style Customization Prompt builder (T-0723 Phase 4, D-0587).
// Zero DOM/i18n imports so prompt generation is pure, deterministic, and unit-testable.

import {
  MAX_CUSTOM_CSS_BYTES,
  STYLE_SCHEMA_VERSION,
  exportStylePack,
} from "./style-tokens-model.js";
import { getStylePreset, resolveStyleTokens } from "./style-presets.js";
import { resolveEffectivePaletteForStyle } from "./style-custom-library.js";

/* i18n-ignore-start: bilingual AI prompt templates and CSS design token reference */

export const ARK_STYLE_CSS_TOKENS = Object.freeze({
  surfaces: Object.freeze([
    ["--bg", "Primary page canvas background"],
    ["--bg-soft", "Soft secondary background (alias of --bg2)"],
    ["--bg2", "Secondary container / inset background"],
    ["--bg3", "Subtle elevated neutral tint"],
    ["--card", "Primary card & panel surface"],
    ["--card2", "Secondary / nested card surface"],
    ["--lane", "Board lane / swimlane background"],
    ["--input-bg", "Input & select field fill"],
  ]),
  typographyAndInk: Object.freeze([
    ["--ink", "Primary body text color"],
    ["--sub", "Secondary descriptive text color"],
    ["--mute", "Muted metadata / helper text color"],
    ["--line", "Standard 1px hairline border color"],
    ["--line-soft", "Subtle divider border color"],
    ["--line-strong", "Emphasized border color"],
    ["--font-sans", "Primary UI sans-serif font stack (system fonts only)"],
    ["--font-display", "Display / page title font stack"],
    ["--font-mono", "Monospace code & metrics font stack"],
    ["--type-scale", "Heading/UI typographic scale multiplier (0.92 - 1.12)"],
  ]),
  accents: Object.freeze([
    ["--accent", "Primary brand / interactive accent color"],
    ["--accent-2", "Secondary accent (links, active eyebrows, hover)"],
    ["--accent-soft", "Soft accent surface tint (active pills, soft buttons)"],
    ["--accent-ink", "Contrast-safe foreground on --accent (>= 4.5:1)"],
    ["--accent-glow", "Accent glow shadow color"],
    ["--accent-border", "Accent-tinted border color"],
  ]),
  semantic: Object.freeze([
    ["--sem-unread", "Unread / new indicator (also -solid, -bg, -border, --sem-on-unread)"],
    ["--sem-running", "Active / running state (also -solid, -bg, -border, --sem-on-running)"],
    ["--sem-ok", "Success / passed state (also -solid, -bg, -border, --sem-on-ok)"],
    ["--sem-warn", "Warning / pending decision (also -solid, -bg, -border, --sem-on-warn)"],
    ["--sem-error", "Error / danger state (also -solid, -bg, -border, --sem-on-error)"],
    ["--sem-comment", "Comment / mention highlight (also -solid, -bg, -border, --sem-on-comment)"],
    ["--sem-assigned", "Assigned-to-me indicator (also -solid, -bg, -border, --sem-on-assigned)"],
  ]),
  geometryAndMaterial: Object.freeze([
    ["--radius-xs / --radius-sm / --radius-md / --radius-lg / --radius-xl / --radius-pill", "Corner radius ladder"],
    ["--border-width / --border-width-strong", "Panel & control border thickness (0.5px - 2.5px)"],
    ["--shadow-xs / --shadow-sm / --shadow-md / --shadow-lg / --shadow-glow", "Elevation shadow ladder"],
    ["--pad-xs / --pad-sm / --pad-md / --pad-lg", "Density-aware padding scale"],
    ["--gap-xs / --gap-sm / --gap-md / --gap-lg", "Density-aware gap scale"],
    ["--surface-blur", "Frosted glass blur radius (0px - 20px; soft-glass preset)"],
    ["--motion-scale", "Transition duration multiplier (0 = reduced motion, 1 = default, max 1.5)"],
  ]),
});

function formatTokenDictionary(zh) {
  const sections = zh
    ? [
      ["表面与背景 (Surfaces)", ARK_STYLE_CSS_TOKENS.surfaces],
      ["文字、线条与字体 (Typography & Ink)", ARK_STYLE_CSS_TOKENS.typographyAndInk],
      ["主色与强调色 (Accents)", ARK_STYLE_CSS_TOKENS.accents],
      ["语义状态色 (Semantic Colors)", ARK_STYLE_CSS_TOKENS.semantic],
      ["圆角、描边、阴影、密度与材质 (Geometry & Material)", ARK_STYLE_CSS_TOKENS.geometryAndMaterial],
    ]
    : [
      ["Surfaces & Backgrounds", ARK_STYLE_CSS_TOKENS.surfaces],
      ["Typography, Ink & Borders", ARK_STYLE_CSS_TOKENS.typographyAndInk],
      ["Accents", ARK_STYLE_CSS_TOKENS.accents],
      ["Semantic Status Colors", ARK_STYLE_CSS_TOKENS.semantic],
      ["Geometry, Elevation & Material", ARK_STYLE_CSS_TOKENS.geometryAndMaterial],
    ];
  return sections
    .map(([heading, rows]) => `### ${heading}\n${rows.map(([tok, desc]) => `- \`${tok}\`: ${desc}`).join("\n")}`)
    .join("\n\n");
}

/**
 * Generate a ready-to-paste bilingual prompt for collaborating with an AI Agent
 * to design a custom ARK Studio CSS style / ark.style.v1 style pack.
 */
export function buildAgentStylePrompt({
  lang = "zh",
  style = null,
  palette = null,
  activeName = "",
  isModified = false,
  userGoal = "",
} = {}) {
  const zh = String(lang || "").toLowerCase().startsWith("zh");
  const preset = getStylePreset(style?.preset);
  const resolved = resolveStyleTokens(style);
  const effPalette = resolveEffectivePaletteForStyle(style, palette);
  const snapshotPack = exportStylePack({
    meta: {
      id: style?.active_custom_id || preset.id,
      name: activeName || preset.id,
      description: isModified ? "Modified custom style starting point" : `Based on ${preset.id}`,
    },
    style,
    palette: effPalette,
  });
  const snapshotJson = JSON.stringify(snapshotPack, null, 2);
  const tokenDocs = formatTokenDictionary(zh);
  const goalTrimmed = String(userGoal || "").trim();

  if (zh) {
    return [
      "# ARK Studio 风格定制协作 Prompt",
      "",
      "请你作为前端视觉与设计系统专家，协助我为 **ARK Studio** 定制一套完整、协调、耐看的界面风格（一个主题 = 浅色/深色配色 + 排版/圆角/描边/阴影/密度结构 Token + 可选自定义 CSS）。",
      "",
      "## 我的目标风格描述",
      goalTrimmed || "（请先向我提问 2-3 个简短问题确认风格偏好，例如氛围、色系、圆角/边框质感、信息密度；或直接根据我接下来的描述生成方案。）",
      "",
      "## ARK Studio CSS 变量字典（可覆写）",
      tokenDocs,
      "",
      "### 常用界面选择器",
      "- `:root[data-theme=\"light\"]` / `:root[data-theme=\"dark\"]`（分别适配浅色与深色模式）",
      "- `.topbar`, `.panel`, `.settings-panel`, `.sf-card`, `.unit-card`, `.inbox-card`, `.project-card`",
      "- `.btn`, `.primary-btn`, `.ghost-btn`, `.input`, `.pill`, `.chip`, `.page-title`, `.sf-card-title`",
      "",
      "## 我当前启用的风格快照（起点）",
      `当前基础预设：\`${preset.id}\` · 字体：\`${resolved.font_preset}\` · 圆角：\`${resolved.radius_scale}\` · 阴影：\`${resolved.shadow_style}\` · 密度：\`${resolved.density}\``,
      "```json",
      snapshotJson,
      "```",
      "",
      "## 输出格式要求（请任选其一，或同时提供）",
      `1. **方式 A（推荐）— 完整风格包 JSON（\`${STYLE_SCHEMA_VERSION}\`）**：我可以直接在 ARK Studio「风格设计 › 导入 JSON」中一键导入并保存为自定义风格。必须包含 \`schema: "${STYLE_SCHEMA_VERSION}"\`、\`meta\`、\`base_preset\`、\`tokens\`、同时包含 \`palette.light\` 和 \`palette.dark\`（浅色背景必须为浅色、深色背景必须为深色），以及可选的 \`custom_css\`。`,
      "2. **方式 B — 个人自定义 CSS 片段**：我可以直接粘贴到「风格设计 › 自定义 CSS」编辑器中实时预览。",
      "",
      "## 安全与可用性约束（严格遵守）",
      `- 自定义 CSS 总大小上限为 **${MAX_CUSTOM_CSS_BYTES} 字节（32 KB）**。`,
      "- **禁止**使用 `@import`、`@charset`、外链 `http(s)://` `url()`、外链 WOFF2 字体、`expression()` 或 `javascript:`（仅允许系统字体栈、`data:image/` 与相对路径 `./`）。",
      "- **禁止**隐藏或折叠核心界面容器：`#topbar`、`#app`、`[data-style-editor-root]`、`[data-style-reset-btn]`（否则会触发自动安全回滚）。",
      "- 浅色与深色模式的正文/背景、正文/卡片、主按钮文字/主色均需保证 **WCAG AA（>= 4.5:1）** 对比度，确保长时间科研阅读舒适不刺眼。",
    ].join("\n");
  }

  return [
    "# ARK Studio Style Customization Prompt",
    "",
    "Act as a UI visual designer and CSS design-system engineer. Help me co-design a cohesive, comfortable custom theme for **ARK Studio** (one theme = Light + Dark color palette + typography/radius/border/shadow/density tokens + optional Custom CSS).",
    "",
    "## My Target Aesthetic / Goal",
    goalTrimmed || "(Ask me 2-3 quick questions about mood, color direction, corner/border feel, and density — or generate a style directly from my next message.)",
    "",
    "## ARK Studio Documented CSS Custom Properties",
    tokenDocs,
    "",
    "### Common UI Selectors",
    "- `:root[data-theme=\"light\"]` / `:root[data-theme=\"dark\"]` (scope mode-specific overrides cleanly)",
    "- `.topbar`, `.panel`, `.settings-panel`, `.sf-card`, `.unit-card`, `.inbox-card`, `.project-card`",
    "- `.btn`, `.primary-btn`, `.ghost-btn`, `.input`, `.pill`, `.chip`, `.page-title`, `.sf-card-title`",
    "",
    "## My Current Active Style Snapshot (Starting Point)",
    `Base preset: \`${preset.id}\` · Font: \`${resolved.font_preset}\` · Radius: \`${resolved.radius_scale}\` · Shadow: \`${resolved.shadow_style}\` · Density: \`${resolved.density}\``,
    "```json",
    snapshotJson,
    "```",
    "",
    "## Output Format (Provide Option A, Option B, or Both)",
    `1. **Option A (Recommended) — Complete \`${STYLE_SCHEMA_VERSION}\` JSON Style Pack**: Directly importable in ARK Studio under **Style Design › Import JSON** and savable as a Custom Style. Include \`schema: "${STYLE_SCHEMA_VERSION}"\`, \`meta\`, \`base_preset\`, \`tokens\`, both \`palette.light\` (light background) and \`palette.dark\` (dark background), and optional \`custom_css\`.`,
    "2. **Option B — Scoped Custom CSS Snippet**: Directly pasteable into **Style Design › Custom CSS** for instant preview.",
    "",
    "## Safety & Accessibility Rules (Strict)",
    `- Custom CSS must stay within **${MAX_CUSTOM_CSS_BYTES} bytes (32 KB)** UTF-8.`,
    "- **Forbidden**: `@import`, `@charset`, external `http(s)://` `url()`, remote web fonts, `expression()`, or `javascript:` (use system font stacks, `data:image/`, or safe `./` paths only).",
    "- **Never hide or collapse** critical controls: `#topbar`, `#app`, `[data-style-editor-root]`, or `[data-style-reset-btn]` (triggers automatic rollback protection).",
    "- Maintain **WCAG AA (>= 4.5:1)** contrast for primary text on background/card and button text on `--accent` in both Light and Dark modes.",
  ].join("\n");
}
/* i18n-ignore-end */
