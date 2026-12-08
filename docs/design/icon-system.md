# ARK Studio Icon System & Registry

- **Spec Version**: `v1.1`
- **Last Updated**: `2026-12-08`
- **Canonical Web Source**: `ark_studio/web/js/icons.js` (`PATHS`, `icon()`, `markerIconName()`, `markerGroupIconName()`, `markerIconEl()`, `drawStatusIcon()`)
- **Standing Maintenance Rule**: Every new UI icon, status icon, or node marker icon added to Web, Desktop, or Android APK **must** follow this geometry & color contract, be registered in `icons.js`, and be appended to this document and its paired ARK Icon Registry node with a Revision History entry.

---

## 1. Visual & Geometry Contract

| Property | Standard | Notes |
| --- | --- | --- |
| **Canvas / ViewBox** | `0 0 24 24` | Integer-aligned Lucide-compatible coordinate grid; primary optical box `3..21` (`18×18`). |
| **Stroke** | `1.8px`, `round` cap & join (`2.8–3.0px` bold for standalone symbol markers) | Defined once on `.icon` in `app.css`; standalone symbol markers (`markerCheck`/`markerQuestion`/`markerExclaim`) use bold stroke (`sw: 2.8–3.0`) with filled dots so they match the visual weight of solid Star/Flag/Progress glyphs. |
| **Sizes** | `xs` (`13px`), `sm` (`13px`), default (`16px`), `lg` (`19px`) | Marker picker chips use `15px` (`.icon.bm-mk-ic`). |
| **Color Rule (Chrome)** | Monochrome `currentColor` (`var(--sub)` / `var(--mute)`) | Navigation, tabs, filter bars, and folder icons stay monochrome ARK gray; active state shifts to `var(--accent-2)` or `var(--ink)`. |
| **Color Rule (Markers)** | Semantic tint via `--bm-color` / `--marker-color` | Applied only to active marker swatches, badges, and chips — never rainbow chrome in filter bars. |
| **Prohibited Glyphs** | No platform Emoji (`📁`, `⭐`, `🚩`) or mismatched Unicode pie chars (`○◔◑◕●`) | Always render SVG via `icon()` / `markerIconEl()`. User-defined custom glyphs in `settings.markers` may fall back to text spans only when no built-in marker ID matches. |

---

## 2. Node Marker & Bookmark SVG Set (Unified `24×24`)

All 5 built-in marker groups + custom folders share one coherent geometric set (`r = 9` circles centered at `(12, 12)` for every Priority & Progress icon so `0% / 25% / 50% / 75% / 100%` have identical outer diameter):

| Group | Marker ID(s) | Icon Name | Filter Group Icon | SVG Path (`24×24`) |
| --- | --- | --- | --- | --- |
| **Custom Folder** | `marker:<name>` | `folder` | `folder` | `M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z` |
| **Star** | `star-yellow`, `star-red`, `star-blue`, `star-green` | `markerStar` | `star` | `{ d: "m12 2.5 2.9 5.9 6.5.95-4.7 4.58 1.11 6.47L12 17.34l-5.81 3.06 1.11-6.47-4.7-4.58 6.5-.95L12 2.5Z", fill: true }` |
| **Flag** | `flag-red`, `flag-orange`, `flag-blue`, `flag-green` | `markerFlag` | `flag` | `{ d: "M5.5 3.5v17.5", sw: 2.2 }` + `{ d: "M5.5 4.5c2.2-1.2 4.8-1.2 7 0s4.8 1.2 7 0v9.5c-2.2 1.2-4.8 1.2-7 0s-4.8-1.2-7 0V4.5Z", fill: true }` |
| **Priority 1** | `priority-1` | `markerP1` | `markerP1` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z`, `M10.5 9.8 12.2 8.2v7.6`, `M10.2 15.8h4` |
| **Priority 2** | `priority-2` | `markerP2` | `markerP1` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z`, `M9.6 10.2a2.4 2.4 0 0 1 4.8 0c0 1.6-2.4 2.8-4.8 5.4h4.9` |
| **Priority 3** | `priority-3` | `markerP3` | `markerP1` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z`, `M9.8 9.6a2.3 2.3 0 0 1 4.3 1c0 1-.9 1.4-2.1 1.4 1.3 0 2.3.7 2.3 1.9a2.4 2.4 0 0 1-4.6 1` |
| **Progress 0%** | `progress-0` | `markerProgress0` | `markerProgress50` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z` |
| **Progress 25%** | `progress-25` | `markerProgress25` | `markerProgress50` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z` + `{ d: "M12 12V3a9 9 0 0 1 9 9H12Z", fill: true }` |
| **Progress 50%** | `progress-50` | `markerProgress50` | `markerProgress50` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z` + `{ d: "M12 12V3a9 9 0 0 1 0 18V12Z", fill: true }` |
| **Progress 75%** | `progress-75` | `markerProgress75` | `markerProgress50` | `M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z` + `{ d: "M12 12V3a9 9 0 1 1-9 9h9Z", fill: true }` |
| **Progress 100%** | `progress-100` | `markerProgress100` | `markerProgress50` | `{ d: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z", fill: true }` |
| **Symbol Check** | `check-green` | `markerCheck` | `check` | `{ d: "m4.5 12.5 5 5L19.5 6.8", sw: 2.9 }` |
| **Symbol Question** | `question` | `markerQuestion` | `check` | `{ d: "M8.8 8.6a3.4 3.4 0 0 1 6.4 1.3c0 2-3.2 2.4-3.2 4.3", sw: 2.8 }`, `{ d: "M12 20a1.6 1.6 0 1 0 0-3.2 1.6 1.6 0 0 0 0 3.2Z", fill: true }` |
| **Symbol Exclaim** | `priority` | `markerExclaim` | `check` | `{ d: "M12 4.8v9.4", sw: 3.0 }`, `{ d: "M12 20a1.6 1.6 0 1 0 0-3.2 1.6 1.6 0 0 0 0 3.2Z", fill: true }` |

---

## 3. Core UI Icon Catalog (`ark_studio/web/js/icons.js`)

| Category | Registered Icon Names |
| --- | --- |
| **Navigation & Workspace** | `home`, `overview`, `map`, `tasks`, `graph`, `gantt`, `list`, `route`, `layers`, `book`, `flask`, `folder`, `settings`, `globe`, `puzzle` |
| **Unit Status (`STATUS_ICONS`)** | `inbox` (inbox), `circle` (open), `play` (active), `eye` (review), `ban` (blocked), `check` (done), `x` (abandoned), `archive` (archived) |
| **Actions & Editing** | `plus`, `x`, `edit`, `pen`, `copy`, `save`, `trash`, `refresh`, `send`, `reply`, `link`, `external`, `search`, `filter`, `pin`, `paperclip`, `upload`, `download`, `play`, `pause`, `stop`, `sparkles`, `bulb`, `target`, `star`, `starFilled`, `flag` |
| **Chevrons & Arrows** | `chevron`, `chevronRight`, `chevronLeft`, `chevronsLeft`, `chevronsRight`, `arrowRight`, `arrowLeft`, `arrowUp`, `arrowDown`, `arrowUpRight` |
| **Layout, Viewport & Panels** | `panelLeft`, `panel-left`, `panel-right`, `panel-bottom`, `columns`, `maximize`, `minimize`, `expand`, `shrink`, `fit`, `zoomIn`, `zoomOut`, `collapseAll`, `expandAll`, `more` |
| **Communication & Alerts** | `message`, `bell`, `info`, `alert`, `eye`, `eyeOff`, `activity`, `clock`, `calendar`, `user`, `shield` |
| **Compute, Files & Devices** | `cpu`, `database`, `terminal`, `git`, `file`, `image`, `monitor`, `smartphone`, `qr`, `key`, `command`, `palette`, `sun`, `moon`, `circleDot`, `node` |

---

## 4. Revision History

| Version | Date | Reference | Summary |
| --- | --- | --- | --- |
| `v1.0` | `2026-12-08` | `T-0505` | Established unified `24×24` SVG icon registry and design contract; replaced inconsistent Unicode marker glyphs (`○◔◑◕●`, `①②③`, `★⚑`, `📁`) with uniform geometric SVGs (`markerStar`, `markerFlag`, `markerP1..3`, `markerProgress0..100`, `markerCheck/Question/Exclaim`, `flag`) across Bookmark Picker, Bookmarks view, Filter Rail, Property Inspector, and Settings › Node Markers. |
| `v1.1` | `2026-12-08` | `T-0505` | Refined `flag` & `markerFlag` to the classic smooth-waving rectangular flag silhouette (matching original `⚑`), and bolded standalone symbol markers (`markerCheck`, `markerQuestion`, `markerExclaim`, `stroke-width: 2.8–3.0` + filled dots) for balanced optical weight at `15px`. |
