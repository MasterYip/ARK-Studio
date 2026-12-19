<p align="center">
  <a href="https://github.com/MasterYip/ARK-Studio">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="ark_studio/web/brand/ark-lockup-loading-dark.svg">
      <source media="(prefers-color-scheme: light)" srcset="ark_studio/web/brand/ark-lockup-loading.svg">
      <img src="ark_studio/web/brand/ark-lockup-loading.svg" width="360" alt="ARK Studio">
    </picture>
  </a>
</p>

<p align="center">
  <strong>Auto-Research Kit</strong><br>
  The research workbench where agents do the work and every result keeps its source.
</p>

<p align="center">
  <a href="https://masteryip.github.io/ark-studio-site/"><img alt="Official website" src="https://img.shields.io/badge/Website-ark--studio--site-111827?style=for-the-badge&amp;logo=googlechrome&amp;logoColor=white"></a>
  <a href="docs/README.md"><img alt="Documentation" src="https://img.shields.io/badge/Documentation-2563EB?style=for-the-badge&amp;logo=readthedocs&amp;logoColor=white"></a>
  <a href="#getting-started"><img alt="Quick start" src="https://img.shields.io/badge/Quick_Start-16856B?style=for-the-badge"></a>
  <a href="docs/operations/cross-platform.md#requirements"><img alt="Go server" src="https://img.shields.io/badge/Server-Go-00ADD8?style=for-the-badge&amp;logo=go&amp;logoColor=white"></a>
  <a href="LICENSE"><img alt="AGPL-3.0 license" src="https://img.shields.io/badge/License-AGPL--3.0-ECECEA?style=for-the-badge&amp;labelColor=2F2F2D&amp;color=ECECEA"></a>
</p>

<p align="center">
  <a href="#overview">Overview</a> &middot;
  <a href="#agents-and-integrations">Integrations</a> &middot;
  <a href="docs/guide/mobile.md">Mobile &amp; remote</a> &middot;
  <a href="#development">Contributing</a> &middot;
  <a href="https://github.com/MasterYip/ARK-Studio/issues">Issues</a>
</p>

---

## Getting Started

The quickest way to install ARK Studio is to give one of the prompts below to a
coding agent that has terminal access. Replace the placeholders with your server
details where needed. Each prompt asks the agent to complete the setup and to
verify that it works.

### Run Locally in Your Browser

```text
Install ARK Studio from https://github.com/MasterYip/ARK-Studio on this computer.
Read its README and platform guide, check the requirements, and keep project
data in a persistent folder. Start it on an available loopback port, preferably
8890, verify /api/health, and open it in my default browser. Leave a reusable
launcher and tell me the URL, data location, and how to stop and restart it.
```

### Install the Desktop App

Download ARK Studio for Windows, macOS or Linux from the
[Releases](https://github.com/MasterYip/ARK-Studio/releases) page: the Windows
installer (`…_x64-setup.exe`, or the `.msi` and portable `.zip`), the macOS `.dmg`
(Apple silicon or Intel), or the Linux `.deb` and AppImage. Python is not
required. On first start, choose **This computer** to run ARK on your machine
with the bundled server, which only you can reach, or **Remote server** to open
an existing ARK server. The builds are not yet code-signed; see
[install](docs/guide/install.md) for the one-time SmartScreen or Gatekeeper step,
data locations and uninstalling.

For a headless server, download the single-binary `ark-server` package
(Linux/macOS/Windows archives or a `.deb`); see
[server packages](docs/guide/install.md#server-packages-ark-server).

### Deploy to a Linux Server

```text
Deploy ARK Studio from https://github.com/MasterYip/ARK-Studio to <SSH_HOST>.
Read docs/operations/server-operations.md and the account guide. Use the native server-init
and serve --config commands with persistent data, a dedicated
service account, and a background service that survives reboot. Configure
sign-in and HTTPS at https://<ARK_DOMAIN>, with the ARK backend on loopback
behind the proxy. Keep credentials out of the repository and shell history.
Verify health, sign-in, and streaming, then give me the URL, data and log
locations, and commands to update, back up, restart, and stop the service.
Use standard service supervision; do not create an ad hoc startup script.
```

For private server access without a domain, ask the agent to configure an SSH
tunnel instead. See [remote access](docs/guide/mobile.md#ssh-lan-tunnel-loopback-ark).

### Connect the Desktop App to Your Server

Install the desktop app (above), choose **Remote server**, enter
`https://<ARK_DOMAIN>` and sign in on the server's page. Select
**Open this choice automatically next time** to open the server directly on later
starts. Phones use the responsive web app or the Android app, paired in
**Settings › Mobile**.

The core application requires no model credentials. Coding-agent providers and
GPU servers are optional integrations that can be configured after setup. For
direct installation commands, continue to [manual setup](#manual-setup).

## Overview

**ARK** stands for **Auto-Research Kit**. ARK Studio organizes questions,
claims, evidence, experiments and tasks in a single graph. A claim links to the
literature that supports it, the experiment that tests it, the tasks that run
the experiment and the artifacts they produce. Agents carry out the tasks and
write their results back as nodes; each result counts only after you accept it.
Graphs, outlines, boards and timelines are views of the same records, so moving
between planning and execution preserves context.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/ark-overview-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/ark-overview.svg">
    <img src="docs/assets/ark-overview.svg" width="100%" alt="ARK Studio overview: a research idea is planned as tasks, you approve in Needs you, agent sessions and the GPU queue do the work, results count once you accept them, and everything lands in one research graph; below, the Go server, clients, files and devices.">
  </picture>
</p>

### Architecture

ARK Studio is one Go server, `ark-server`, in layers: the clients talk to its
HTTP, live-update, Agent and MCP interfaces; core services run the research
records, agent sessions, rules, GPU queue and Assistant; harness adapters start
and steer the coding-agent CLIs; data lives in SQLite and plain project
folders on your own machines.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/ark-architecture-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/ark-architecture.svg">
    <img src="docs/assets/ark-architecture.svg" width="100%" alt="ARK Studio system architecture in six layers: clients (web, desktop, Android, phone web, agent CLIs); interface (HTTP API, live updates, Agent API, Inbox API, MCP, auth); core services of the Go ark-server (store, sessions, agentrules, skillkit, autoapprove, gpu, assistant and more); harness adapters for seven agent CLIs; storage (SQLite, project folders, session logs, task spaces); infrastructure (server host, GPU hosts over SSH, remote workers, HTTPS and tunnels).">
  </picture>
</p>

Work is organized in **research lines**. A line corresponds to one research
question or line of work and is defined by a tag (`branch:<name>`, with
sub-lines such as `branch:paper/figures`). Lines appear in the topic explorer,
group the items that need you on Home and My Board, and can be pinned as topics.
The Timeline graph arranges nodes by date, with one lane per line.

![ARK Studio research workspace](docs/screenshots/readme-home.png)

## From Idea to Accepted Result

| Workspace | Purpose |
| --- | --- |
| **Home** | Pairs the project hero and 14-day activity rhythm with a live runtime monitor deck (Agent Activity with child-session rollup and multi-session token curves, GPU queue and heatmap, and connected devices) above the research-line message board for decisions, reviews, replies and agent questions. |
| **Research** | Develop ideas, organize research lines and topics, connect prior work and review results. |
| **Map** | Explore and edit the graph in Force, Mind, node graph and Timeline layouts, with filters and a shared inspector. |
| **Execute** | Track tasks and run agent sessions with conversations, approvals, files, terminals and artifacts. |
| **Output** | Organize research assets, production work and distribution plans. |
| **Editor** | Read and edit project content with links back to the graph. |
| **Assistant** | Ask about project context and act on referenced records through configured model providers. |

Nodes share status, ownership, tags and relationships across these workspaces.
Inline `[[references]]` open the same inspector used by the graph. **My Board**
brings cross-project runtime monitoring together with the items that need you
across all projects—including an **Unread only** filter—while the personal
**Inbox** receives items pushed from scripts and other tools, with the Assistant
proposing a project, line and agent for each. The interface is available in
English and Chinese, with light and dark themes and an interactive guide. On
desktop, a VS Code style [workbench](docs/guide/workbench.md) hosts movable
views (search over nodes and files, a local graph, Details, Explorer, Assistant,
Terminal), saved layout presets, bottom-right toast notifications with a
status-bar notification center, and zero-command multi-directory remote PC
access over HTTPS/WSS (`ark-server worker`).

![Research map with the node inspector](docs/screenshots/readme-map.png)

The shared Markdown renderer supports nested emphasis, tables, embedded HTML
colours, equations, diagrams and node references. With
[Git text history](docs/guide/node-history.md) enabled, the titles and bodies of
selected nodes can be compared and restored through the Editor, the inspector
or the agent API.

![Editor with a Markdown note in source and preview](docs/screenshots/readme-editor.png)

## Key Concepts

If you are opening ARK Studio for the first time, four spaces keep work organized without mixing code, notes, and temporary scratch files:

| Concept | What goes in it | How to maintain & back up |
| --- | --- | --- |
| **Task Space** | One subfolder per task (`YYYYMMDD_<task ID>-<name>`) for notes, analysis scripts, reports, logs, downloads, and outputs — **separate from your code repository**. | Pick a permanent folder with free space; do not rename task folders. Start with an empty folder, or back it up in its own **private Git repo** using the public template [`MasterYip/ark-taskspace-template`](https://github.com/MasterYip/ark-taskspace-template) (`.gitignore`, 5 MB & secret guard, `LARGE_FILES.tsv`, `tools/taskspace.py`). See [Task Spaces Guide](docs/guide/task-spaces.md). |
| **Code Repository** | Your project's source code, formal tests, and docs. | Standard Git workflow on branches or worktrees; keep experiment logs and downloads out (put them in the task space). |
| **Session Workspace** | Temporary working folder or worktree used during a single agent run (like scratch paper). | No long-term backup needed; move anything worth keeping into the task space. |
| **Setup Layers (Project / Personal)** | Project layer holds shared goals, policies, and team resources; personal layer holds paths on your own machines so teammates never overwrite each other. | Managed in **Settings → Setup / Resources** (every resource type includes a short inline card and an **Ask AI Assistant** button). |

## Manual Setup

### Requirements

- A modern browser.
- The `ark-server` binary from the [Releases](https://github.com/MasterYip/ARK-Studio/releases)
  page, or **Go 1.27 or newer** to build it from a checkout (pure Go, no C
  toolchain).
- Git to clone the repository, use agent worktrees and enable node text history.
- No frontend build step: the web app is plain ES modules. External providers
  have optional dependencies described below.

### Run From Source

The server is `ark-server`, built from `ark_studio/server/` (see the
[development guide](docs/development/development.md)).

```sh
git clone https://github.com/MasterYip/ARK-Studio.git
cd ARK-Studio/ark_studio/server
go generate ./... && go build ./cmd/ark-server   # ark-server.exe on Windows
cd ../..
ark_studio/server/ark-server serve --port 8890
```

Open **<http://127.0.0.1:8890/>**. The server binds to loopback by default.

Select **ARK Studio Demo** to explore a sample research workflow, or create a
project from the project switcher. The onboarding tour introduces the workspaces,
graph editing, filtering and phone access; restart it from
**Settings > Personal > Interactive guide**.

To choose a data directory or skip starter projects:

```sh
ark_studio/server/ark-server serve --root ./my-projects --no-demo --port 8890
```

Run `ark-server --help` and `ark-server serve --help` for the complete CLI
options.

### Desktop and Phone Clients

The [ARK Studio desktop app](docs/guide/desktop.md) (Windows, macOS, Linux)
runs ARK on your computer with the bundled Go server, or opens a remote server,
in a native window with a tray menu; see [install](docs/guide/install.md).
On a phone, use the responsive web app or the ARK Studio Android app, which
offers a web mode and a native mode. **Settings › Mobile** links to the APK of
the latest release and provides QR pairing. See
[mobile access and the Android app](docs/guide/mobile.md).

## Agents and Integrations

ARK works with external tools and keeps the project records in its own store:

- **Coding agents:** configurable local CLI providers: Claude Code, Codex,
  Gemini CLI, Cursor Agent, DSH and OpenCode. Managed sessions expose provider
  capabilities, permission modes, approvals, worktrees and session artifacts,
  and a task can be handed to a session that is already open. Providers are
  installed and authenticated separately; support depends on the adapter and
  the CLI version.
- **Project assistant:** a configurable model endpoint with streamed responses,
  reasoning and tool status, and clickable references to project nodes.
- **Agent API and skills:** scoped tokens, structured project context, task
  manifests and reusable skill protocols for research teams.
- **InfoHub:** browse and import source material with its provenance and connect
  it to the research graph.
- **GPU execution:** optional SSH-based GPU discovery and a resource-aware queue,
  including task colocation when the configured limits allow it.

Start with [provider configuration](docs/agents/providers.md),
[DSH setup](docs/agents/dsh.md), [external-agent access](docs/agents/external-agent.md),
[the agent contract](docs/agents/agent-interface.md) and [GPU setup](docs/operations/gpu.md).
The core workbench runs without a model account or a GPU server.

## Data and Deployment

The server is the Go `ark-server` (one binary, pure Go SQLite).
It stores data in SQLite; the browser UI uses
native ES modules and Canvas. Project content is stored in portable project
folders, while organization accounts and agent-session logs live separately.
Default locations are relative to the directory where the server starts:

```text
runtime/
  projects/          Project folders, manifests, SQLite data and project assets
  org.sqlite3        Accounts, teams, project grants and personal settings
  agent-sessions/    Agent conversation logs and session workspaces
```

Back up the complete project folders. For a server backup, include the
organization database, its credential-sealing key and any session files you need.
Do not commit runtime databases, tokens, provider credentials or private keys.

For shared or remote use, ARK supports accounts, organization roles and project
grants. Public mode requires authentication. Use HTTPS or an SSH tunnel for
remote connections; see [accounts and access](docs/operations/accounts-and-access.md),
[cross-platform operation](docs/operations/cross-platform.md) and
[mobile and remote setup](docs/guide/mobile.md). The browser cache stores the app shell,
not API responses. An available shell does not replace a running server.

## Development

Work directly from a checkout. The backend gate builds `ark-server` and runs
gofmt, `go vet`, `go test`, the contract suite against the fresh binary and the
JavaScript tests (Node 18 or newer; Python 3.10+ runs the contract suite).
Node is needed for development checks, not for running the app.

```sh
scripts/dev/check-backend.sh            # Linux, macOS, Git Bash
scripts/dev/check-backend.ps1           # Windows PowerShell
```

Run a separate instance with temporary project and session roots when testing
changes. See [the development guide](docs/development/development.md) for
focused checks, screenshots and contribution guidance.

Issues and pull requests are welcome. Include reproduction steps, the platform
and relevant logs with credentials removed. For behavior changes, describe the
expected result and include checks that cover it; for UI changes, include a
screenshot at an appropriate desktop or mobile size.

## Author

Created and maintained by **[Raymon Yip (MasterYip)](https://github.com/MasterYip)**.

[Source repository](https://github.com/MasterYip/ARK-Studio) |
[Issues](https://github.com/MasterYip/ARK-Studio/issues)

## Acknowledgements

ARK Studio builds on and adapts ideas, protocols, workflows, and libraries from the open-source research and developer community. See **[ACKNOWLEDGEMENTS.md](ACKNOWLEDGEMENTS.md)** for the full single source of truth, verified links, and licenses:

- **Design Inspiration & Related Work**: Cordis, Paseo, Drover, Danus (fact-graph mathematical reasoning), Obsidian, LabWeft (RoboParty), DS-Bot, Visual Studio Code (Workbench layout), and Lucide (icon geometry).
- **Agent Harnesses & Protocols**: Claude Code, OpenAI Codex CLI, Antigravity CLI (`agy`), Gemini CLI, DeepSeek Harness (`dsh`), OpenCode, Cursor Agent, ACP, and MCP.
- **Adapted Skills & Author Prior Work**: `agent-team-workflow` (author Raymon Yip's prior repository), RRSI (`google-research/rrsi`), `academic-design-workflow`, and `gpu_server_probe` (full provenance in [docs/agents/skills-attribution.md](docs/agents/skills-attribution.md)).
- **Core Open-Source Dependencies**: Go, `modernc.org/sqlite`, Tauri, `cloudflared`, vendored web libraries (`ark_studio/web/vendor/`: Marked, DOMPurify, KaTeX, Mermaid, Three.js, xterm.js, d3-quadtree, jsdiff), AndroidX, and `zxing-android-embedded`.

## License

ARK Studio is released under the **[GNU Affero General Public License v3.0](LICENSE)**
(AGPL-3.0). Copyright (c) 2026 Raymon Yip.

You may use, modify and redistribute ARK Studio, including commercially, as long
as you publish the complete source of your version under the same licence. This
also applies when you only run a modified version as a network service.

Commercial licences for closed-source use or embedding are available. Contact
Raymon Yip at raymon-yip@qq.com ([GitHub](https://github.com/MasterYip),
[homepage](https://masteryip.github.io)).

Releases up to v2.0.0 were published under the MIT License; those copies remain
under it.

Third-party components retain their respective licenses, including notices under
`ark_studio/web/vendor/` and `ark_studio/server/internal/skillkit/LICENSES/`. See
[skill attribution](docs/agents/skills-attribution.md) for bundled skill provenance.
