# Acknowledgements

ARK Studio is built on and inspired by ideas, protocols, research workflows, and open-source software from the research and developer community. This file is the single source of truth for acknowledgements, design inspirations, agent-ecosystem integrations, adapted skills, and third-party dependencies.

## 1. Design Inspiration & Related Work

These projects and papers shaped ARK Studio's architecture, research-graph model, plugin system, and workbench ergonomics. Unless explicitly noted under [Adapted Skills & Author Prior Work](#3-adapted-skills--author-prior-work) or [Core Open-Source Dependencies](#4-core-open-source-dependencies), no upstream source code was copied.

- **[Cordis](https://github.com/cordiverse/cordis)** ([cordis.js.org](https://cordis.js.org/)) — Reversible plugin microkernel and scoped lifecycle architecture that inspired ARK Studio's `PluginScope` and LIFO disposal model (`ark_studio/web/js/plugin-core.js`).
- **[Paseo](https://github.com/getpaseo/paseo)** ([paseo.sh](https://paseo.sh/)) — Multi-agent desktop and mobile session orchestration, informing ARK Studio's server-owned sessions and cross-device workflow cues.
- **[Drover](https://github.com/WGeorgezzzz/drover)** — Upstream multi-harness provider contract and agent workspace architecture that inspired ARK Studio's unified provider adapters, in-thread approval modes, steer queue, and side-chat interactions.
- **[Danus](https://github.com/frenzymath/Danus)** ([arXiv:2607.06447](https://arxiv.org/abs/2607.06447)) — *Danus: Orchestrating Mathematical Reasoning Agents with Fact-Graph Memory*, whose fact-graph formulation for mathematical reasoning and proof informed ARK Studio's structured evidence and claim graph.
- **[Obsidian](https://obsidian.md/)** — Local-first Markdown knowledge vault, `[[wikilink]]` syntax, and interactive local-graph exploration UX.
- **[LabWeft (RoboParty)](https://github.com/Roboparty/LabWeft)** ([RoboParty Lab](https://lab.roboparty.com/)) — Local research workspace, evidence map, and coding-agent research skill workflows from RoboParty Lab.
- **[DS-Bot](https://github.com/Fei-Craft/DS-Bot)** — Long-lived multi-agent orchestration patterns that inspired ARK Studio's claim-verification checks, side-ask consultations, generic ACP engine registry, passive quota observation, and zero-wakeup session notes.
- **[Visual Studio Code](https://github.com/microsoft/vscode)** ([code.visualstudio.com](https://code.visualstudio.com/)) — Workbench layout model (activity bar, movable sidebars and views, split-pane editor, and command palette).
- **[Lucide](https://github.com/lucide-icons/lucide)** ([lucide.dev](https://lucide.dev/)) — Consistent 24x24 stroke icon geometry (`ark_studio/web/js/icons.js`).

## 2. Agent Harnesses & Protocols

ARK Studio integrates with external coding-agent CLIs and open agent protocols across process boundaries (each tool is installed and authenticated separately by the user):

- **[Claude Code](https://github.com/anthropics/claude-code)** — Anthropic's CLI coding-agent harness.
- **[OpenAI Codex CLI](https://github.com/openai/codex)** — OpenAI's CLI coding-agent harness.
- **[Antigravity CLI (`agy`)](https://antigravity.google/)** — Google's Antigravity CLI and ACP agent harness.
- **[Gemini CLI](https://github.com/google-gemini/gemini-cli)** — Google's Gemini CLI coding-agent harness.
- **[DeepSeek Harness (`dsh`)](https://github.com/deepseek-ai/deepseek-harness)** — Plugin-based agent harness integrated via ARK Studio's headless subprocess adapter ([docs/agents/dsh.md](docs/agents/dsh.md)).
- **[OpenCode](https://github.com/anomalyco/opencode)** & **[Cursor Agent](https://cursor.com/)** — Additional supported coding-agent CLI presets.
- **[Agent Client Protocol (ACP)](https://agentclientprotocol.com/)** ([github.com/agentclientprotocol/agent-client-protocol](https://github.com/agentclientprotocol/agent-client-protocol)) — Open protocol used to connect generic ACP engines and compatible agent harnesses.
- **[Model Context Protocol (MCP)](https://modelcontextprotocol.io/)** — Open tool and context protocol exposed via `ark-server mcp` and consumed by agent sessions.

## 3. Adapted Skills & Author Prior Work

Detailed file-by-file source mappings live in [docs/agents/skills-attribution.md](docs/agents/skills-attribution.md), and required license texts are bundled under `ark_studio/server/internal/skillkit/LICENSES/`.

- **[agent-team-workflow](https://github.com/MasterYip/agent-team-workflow)** (MIT) — **Author prior work by Raymon Yip (MasterYip)**. Goal manifests, unique project-wide task serials, git worktree isolation (`.worktrees/<TASK-ID>`), independent owner/reviewer gates, and evidence rules adapted into ARK Studio's built-in `agent-team` skill.
- **[RRSI](https://github.com/google-research/rrsi)** ([arXiv:2609.24972](https://arxiv.org/abs/2609.24972), Apache-2.0) — *Regularized Recursive Self-Improvement of Agent Harnesses* (Xia et al., 2026). Component classification, cosine edit-budget schedules, candidate selection, history tracking, and leakage-critic checks reimplemented in standard-library code for ARK Studio's `rrsi` skill.
- **[academic-design-workflow](https://github.com/MasterYip/academic-design-workflow)** (MIT) — Semantic theme token schema, contrast/grayscale checks, and figure/artifact quality gates reimplemented for ARK Studio's `design` skill.
- **`gpu_server_probe` (internal CLI contract)** — Read-only SSH `nvidia-smi` probing, free-GPU ranking, and bounded dispatch-request contract independently reimplemented for ARK Studio's GPU discovery and queue (`ark_studio/python/vendor/gpu_server_probe/NOTICE.md`, later ported to Go in `ark_studio/server/`). No upstream source code is redistributed.

## 4. Core Open-Source Dependencies

### Server & Runtime

- **[Go](https://go.dev/)** (BSD-3-Clause) — Single-binary `ark-server` backend (`ark_studio/server/go.mod`).
- **[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)** (BSD-3-Clause) — Pure-Go SQLite database engine.
- **[cloudflared](https://github.com/cloudflare/cloudflared)** (Apache-2.0) — Optional tunnel integration for remote access.

### Desktop Shell

- **[Tauri](https://tauri.app/)** (Apache-2.0 / MIT) — Native desktop shell, system tray, updater, and sidecar lifecycle (`ark_studio/desktop/src-tauri/Cargo.toml`), together with Rust ecosystem crates including `serde`, `reqwest`, `rustls`, `tokio`, and `arboard`.

### Web & Visualization

Vendored locally under `ark_studio/web/vendor/` with upstream license files preserved (see [ark_studio/web/vendor/README.md](ark_studio/web/vendor/README.md)):

- **[Marked](https://github.com/markedjs/marked)** (MIT) — Markdown parser.
- **[DOMPurify](https://github.com/cure53/DOMPurify)** (Apache-2.0 OR MPL-2.0) — HTML sanitizer.
- **[KaTeX](https://katex.org/)** (MIT) — Mathematical typesetting.
- **[Mermaid](https://github.com/mermaid-js/mermaid)** (MIT) — Diagram and flowchart rendering.
- **[Three.js](https://github.com/mrdoob/three.js)** (MIT) — 3D knowledge-graph view.
- **[xterm.js](https://github.com/xtermjs/xterm.js)** (MIT) — Embedded terminal emulator and addons.
- **[d3-quadtree](https://github.com/d3/d3-quadtree)** (ISC) — Spatial indexing for 2D graph interactions.
- **[jsdiff](https://github.com/kpdecker/jsdiff)** (BSD-3-Clause) — Character- and word-level diffing.

### Android Client

- **[AndroidX](https://developer.android.com/jetpack/androidx)** (Apache-2.0) — AppCompat, WorkManager, and SwipeRefreshLayout (`ark_studio/android/`).
- **[zxing-android-embedded](https://github.com/journeyapps/zxing-android-embedded)** (Apache-2.0) — QR code pairing and scanning.

---

All trademarks, product names, and third-party components belong to their respective owners and retain their respective licenses. Inclusion in this document acknowledges inspiration, integration, or dependency and does not imply endorsement.
