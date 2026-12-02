# ARK Studio Global Typography Specification (v1)

> Authoritative typography standard for ARK Studio Web, Desktop, and Mobile PWA UI (`ark_studio/web/`).
> Enforced by `tests/js/typography_tokens.test.mjs`.

## 1. Core Principles

1. **Semantic Tokens Only**: All UI typography uses `:root` CSS custom properties (`--fs-*`, `--fw-*`, `--lh-*`, `--font-sans`, `--font-mono`). No ad-hoc `rem`/`px` font sizes in component rules and no inline `style.fontSize` in JS DOM builders (Canvas rendering with dynamic zoom in `graph.js` is the only exception).
2. **Readable Floor (`10px @ 1x`)**: Global minimum font size is `--fs-2xs: 0.625rem` (`10px` at `--font-scale: 1`). Sizes below `0.625rem` (`8px`–`9.5px`) are retired to preserve CJK legibility on HiDPI and standard monitors.
3. **4 Standard Weights Only**: `--fw-regular (400)`, `--fw-medium (500)`, `--fw-semibold (600)`, `--fw-bold (700)`. Intermediate weights (`550`, `620`, `650`, `720`, `750`, `780`) are prohibited because non-variable CJK system fonts snap them unpredictably to `700`.
4. **Dual-Scale Protocol**:
   - **UI scale**: `html { font-size: calc(16px * var(--font-scale, 1)); }` scales every `rem` token uniformly.
   - **Reading zoom**: Long-form reading/editing regions (Markdown prose, editor, session transcript) multiply `--fs-body` / `--fs-mono` by `var(--text-zoom, 1)`.
5. **Tabular Numerals**: Timestamps, counters, badges, token counts, durations, and table numbers use `font-variant-numeric: tabular-nums`.

## 2. Font Families & Base Tokens

```css
:root {
  --font-sans: system-ui, -apple-system, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei UI", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif;
  --font-mono: ui-monospace, SFMono-Regular, "JetBrains Mono", Menlo, Consolas, "Liberation Mono", monospace;
  --font: var(--font-sans);
  --mono: var(--font-mono);

  --fw-regular: 400;
  --fw-medium: 500;
  --fw-semibold: 600;
  --fw-bold: 700;

  --lh-tight: 1.25;
  --lh-snug: 1.35;
  --lh-normal: 1.45;
  --lh-relaxed: 1.55;

  --fs-page: 1.25rem;      /* T1: 20px @ 1x */
  --fs-heading: 1rem;      /* T2: 16px @ 1x */
  --fs-body: 0.875rem;     /* T3: 14px @ 1x */
  --fs-ui: 0.8125rem;      /* T4: 13px @ 1x */
  --fs-sm: 0.75rem;        /* T5: 12px @ 1x */
  --fs-xs: 0.6875rem;      /* T6: 11px @ 1x */
  --fs-2xs: 0.625rem;      /* T7: 10px @ 1x (readable floor) */
  --fs-mono: 0.8125rem;    /* M1: 13px @ 1x (code blocks) */
  --fs-mono-sm: 0.75rem;   /* M2: 12px @ 1x (compact mono) */
}
```

## 3. Semantic Type Scale (7+1 Levels)

| Level | Token | Size (`rem` / `@1x`) | Line Height | Default Weight | Letter Spacing | Color Pairing | Applies To |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **T1 · Page** | `--fs-page` | `1.25rem` (`20px`) | `--lh-tight` | `700` | `-0.02em` | `--ink` | Page titles (`.page-title`), inspector drawer title (`.drawer-title`), login/startup headings |
| **T2 · Heading** | `--fs-heading` | `1rem` (`16px`) | `--lh-snug` | `600` | `-0.01em` | `--ink` | Modal titles, major card/section headings, Markdown `H2`, settings group headings |
| **T3 · Body** | `--fs-body` | `0.875rem` (`14px`) | `--lh-relaxed` | `400` | `0` | `--ink` | Default body, Markdown prose (`× --text-zoom`), session transcript messages, primary composer, confirmation body |
| **T4 · UI** | `--fs-ui` | `0.8125rem` (`13px`) | `--lh-normal` | `400` / `500` | `0` | `--ink` / `--sub` | Navigation items, form controls, primary buttons, Needs You / Review / Session list titles, session property values (`--sp-value`) |
| **T5 · Compact** | `--fs-sm` | `0.75rem` (`12px`) | `--lh-normal` | `400` / `500` | `0` | `--ink` / `--sub` | Inspector list items (links, media titles, activity rows & inline `.agent-name`), `.btn.sm`, table cells, card excerpts, compact labels (`--sp-label`) |
| **T6 · Section / Meta** | `--fs-xs` | `0.6875rem` (`11px`) | `--lh-snug` | `500` / `600` | `0.03em` (heads) / `0` (meta) | `--mute` / `--sub` | Inspector section headers (`连接`/`媒体`/`动态`, `出边`/`入边`), timestamps (`tabular-nums`), media paths (`mono`), helper hints, empty states |
| **T7 · Micro / Chip** | `--fs-2xs` | `0.625rem` (`10px`) | `--lh-tight` | `500` / `600` | `0.02em` | `--accent-2` / `--chip-ink` | Relation chips (`属于`/`源自`/`支持`), review stage chips (`审批`/`验收`/`决策`), compact counters & pills |
| **M · Mono** | `--fs-mono` / `--fs-mono-sm` | `13px` / `12px` | `1.45` | `400` / `500` | `0` | `--sub` / `--ink` | Code blocks & logs use `--fs-mono` (`× --text-zoom`); inline UIDs & short session IDs step down one level (`0.92em` or `--fs-xs` mono) so they never overpower primary titles |

## 4. Area Mapping Guide

- **Topbar & Left Navigation**: Project name `T4 (600)`, nav items `T4 (500)`, shortcut hints `T6`, unread badges `T7 (tabular-nums)`.
- **Home / Review / Global Board**: Page title `T1`, group headers `T6 (600)`, row titles `T4 (600)`, review notes `T5`, timestamps/assignees `T6`, stage chips `T7`, UIDs `T6 mono`.
- **Node Inspector**: Drawer title `T1`, section headers (`连接`/`媒体`/`动态`) `T6 (600 sans)`, subheaders (`出边`/`入边`) `T6 (500)`, prose `T3 × zoom`, link titles `T5 (400)`, media titles `T5 (500)`, activity text & inline `.agent-name` `T5 (400/500)`, media paths `T6 mono`, timestamps `T6 (tabular-nums)`, empty states `T6`, relation chips `T7`, UIDs & short session IDs `T6 mono`.
- **Sessions & Properties Sidebar**: Session title `T4 (600)`, transcript body `T3 × zoom`, list titles `T4`, property values `T4` (`--sp-value: var(--fs-ui)`), property labels & metadata `T5`/`T6` (`--sp-label: var(--fs-sm)`, `--sp-head: var(--fs-xs)`), provider/status pills `T7`.
- **Modals, Forms & Mobile PWA**: Modal titles `T2`, form inputs `T4`, helper hints `T6`; mobile preserves `T4`/`T3` legibility with touch targets `>= 40px`.

## 5. Utility Classes (Replacing Inline `style.fontSize`)

- `.t-page`, `.t-heading`, `.t-body`, `.t-ui`, `.t-sm`, `.t-xs`, `.t-2xs`, `.t-mono`, `.t-tabular`, `.t-empty-inline`

## 6. Automated Gate (`tests/js/typography_tokens.test.mjs`)

- Fails on any raw `rem`/`px` `font-size` in non-vendor CSS (`app.css`, `mobile.css`, `login.css`, `startup.css`) outside `:root`, `html`, `font-size: 0`, `calc(var(--fs-*) * ...)`, or documented special-display exceptions.
- Fails on any non-standard `font-weight` (`550`, `620`, `650`, `720`, `750`, `780`).
- Fails on any font size below `0.625rem` (`10px`).
- Fails on any hardcoded inline `fontSize: "...px"` in `ark_studio/web/js/` (excluding `dom.js` compat helper and `graph.js` Canvas zoom).
