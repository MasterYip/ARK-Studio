# Provider catalog and agent worktrees

ARK drives local agent CLIs as managed stdio sessions. This slice adds two
honest, read-only layers around that transport:

1. a **provider catalog** that reports what is installed, what ARK can verify
   about credentials, and which capabilities are real; and
2. a **project-scoped Git worktree manager** so a coding agent can run in its
   own checkout without touching the primary working tree.

Neither layer installs software, starts a login flow or pushes/merges commits.
The only network calls are the optional model-list requests described under
[Model discovery](#model-discovery): the first look at a provider and an
explicit refresh may query it, and the result is cached between probes.

## Provider catalog

`GET /api/providers` probes the configured task-agent presets and returns the
result. `POST /api/providers/refresh` forces a new probe (the normal response is
cached for 60 seconds). `GET /api/agent-sessions/presets` merges the same state
into each launchable preset.

| Field | Meaning |
|---|---|
| `installed` | the configured command was resolved on `PATH` or as an explicit path |
| `version` | first line of the provider's own `--version`, sanitized and bounded |
| `status` | `ready`, `unauthenticated`, `unknown`, or `missing` |
| `authenticated` | `true`, `false`, or `null` when ARK cannot verify it |
| `auth.sources` | variable names or user-relative file labels only; never values |
| `capabilities.models` | model ids (configured + detected + builtin), kept as a plain list for older readers |
| `capabilities.model_options` | `[{id, label, source, via, default?, efforts?, default_effort?}]`; `source` is `configured`, `detected` or `builtin` |
| `capabilities.models_source` | `configured`, `detected`, `builtin` or `provider_default` |
| `capabilities.models_methods` | discovery methods that returned data, e.g. `cli:codex debug models`, `config:~/.codex/config.toml`, `api:GET /models` |
| `capabilities.models_checked_at` / `models_error` / `models_detail` / `models_reason` | when the list was built, a bounded failure status, a readable explanation, and why a builtin list is used (`no_list_command`, `not_installed`, `list_failed`, `not_run`) |
| `capabilities.default_model` / `default_effort` | the provider's own default, when its config names one |
| `capabilities.efforts` | configured reasoning levels, otherwise the default model's levels; empty means unsupported |
| `capabilities.permission_modes` | configured permission modes (`read_only`, `plan`, `ask`, `accept_edits`, `full_access`) |
| `capabilities.streaming` | `line_buffered` (stdio), not token streaming |
| `capabilities.approval` | adapter-mediated stdin approvals when the preset supports them; otherwise unsupported |
| `health` | overall state plus a human-readable reason |

Detection is deliberately conservative:

| Provider | Credential sources checked (presence only) |
|---|---|
| Claude Code | `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN`, `~/.claude/.credentials.json` |
| Codex CLI | `OPENAI_API_KEY`, `CODEX_API_KEY`, `~/.codex/auth.json` |
| DeepSeek Harness | `TENCENTHUB_API_KEY`, `DEEPSEEK_API_KEY`, `DSH_API_KEY`, ARK's private assistant key |
| OpenCode | provider key variables, `~/.local/share/opencode/auth.json`, `~/.config/opencode/auth.json`, `%APPDATA%/opencode/auth.json` |
| Cursor Agent | `CURSOR_API_KEY`; the keychain is not inspected, so the result is `unknown` |
| Gemini CLI | `GEMINI_API_KEY`, `GOOGLE_API_KEY`, Vertex AI (`GOOGLE_GENAI_USE_VERTEXAI=true` with `GOOGLE_CLOUD_PROJECT` or `GOOGLE_API_KEY`), a key in `~/.gemini/.env`, `security.auth.selectedType` in `~/.gemini/settings.json`, `~/.gemini/oauth_creds.json` (`$GEMINI_CLI_HOME/.gemini` when set) |
| Antigravity CLI | `~/.gemini/antigravity-cli/antigravity-oauth-token` (a Google sign-in kept as a file; ARK does not read it), `"modelProvider": "gemini"` in `~/.gemini/antigravity-cli/settings.json` with `GEMINI_API_KEY`, else whether `agy models` lists models (a sign-in in the OS keyring) |

The version probe runs only known CLIs with `--version`, a four-second timeout,
`shell=False`, and captured output. Version text is stripped of ANSI/control
characters and secret-looking blobs before it is returned. Credential files are
parsed only to answer "is a usable-looking token present?"; no value leaves the
module and nothing is logged.

An installed CLI that ARK cannot inspect (notably DSH's own profile or Cursor's
keychain) is `unknown`, not "unauthenticated". A missing CLI is always
`missing`, even if a credential file exists.

The **Settings → Providers** panel renders this state, shows the exact reason,
and exposes a manual refresh. The launch dialog and session composer label
options with "not installed", "not signed in" or "auth unknown"; a missing
command cannot be launched.

## Model discovery

Each catalog probe also builds a model list per provider. Every method is
read-only and bounded, and none starts a model run or spends tokens.

| Provider | Methods, in order |
|---|---|
| Codex CLI | `~/.codex/config.toml` (`model`, `model_reasoning_effort`, `[profiles.*].model`); `codex debug models --bundled` on every probe; `codex debug models` (lets Codex refresh its own catalog cache) only on an explicit refresh. Per-model reasoning levels come from the catalog. |
| OpenCode | `opencode models`; `~/.config/opencode/opencode.json[c]` (`model`, `small_model`, `provider.*.models`) |
| Claude Code | `~/.claude/settings.json` (`model`, `effortLevel`, `env.ANTHROPIC_MODEL` and `ANTHROPIC_DEFAULT_*_MODEL`), then the builtin aliases `opus`/`sonnet`/`haiku`/`fable`. Claude Code has no list command. Effort levels are the ones `claude --help` documents. |
| Gemini CLI | `~/.gemini/settings.json` `model`; `gemini --list-models --output-format json` once, then on an explicit refresh (without credentials in its environment Gemini lists its built-in catalog). Versions without the list get Gemini's aliases `auto`, `pro`, `flash`, `flash-lite`. Gemini has no reasoning-effort option. |
| Antigravity CLI | `agy models` once, then on an explicit refresh (it needs a sign-in and the network; the probe gets the proxy variables); without a list, the model families of agy 1.5.20. Efforts `low` … `max`; a slug that ends in an effort (`gemini-3.8-flash-high`) gets no `--effort`. |
| DeepSeek Harness | the ARK assistant model and curated `models` from `$ARK_PRIVATE_DIR/assistant.json` (default `~/.ark/assistant.json`), then `GET {base_url}/models` on the assistant endpoint (Settings → Assistant) with its key on the first look and on an explicit refresh (falling back to `/v1/models` when the base has no version suffix); DSH key and `DEEPSEEK_BASE_URL` environment variables are safe fallbacks. When offline or refused, the configured default and curated models remain listed. DSH has no list command. |
| Cursor Agent | builtin only. There is no verified list command. |

Rules:

- List commands run with `shell=False`, stdin closed, a minimal environment
  (no API keys), an 8-second timeout and an 8 MB output cap. HTTP uses a
  5-second timeout and accepts http(s) only. A timeout, non-zero exit,
  malformed output or HTTP error becomes `models_error`; it is never raised.
- Results of refresh-only methods are kept until the next refresh, so the
  60-second TTL re-probe never touches the network.
- Config readers look up the named model keys only. Tokens, base URLs and
  other values in the same files are never read into the response, and any
  value that looks like a secret is dropped even if it sits in a model key.
- Models in the preset (`ARK_TASK_<ID>_MODELS`) always win and are marked
  `configured`. Configured `ARK_TASK_<ID>_EFFORTS` likewise override the
  per-model levels.
- When no full list is available, a curated builtin list is added and
  labelled `builtin`, with the reason, so the picker is never empty.
- Session launch validates `effort` against the selected model's levels.
  Codex receives `-m <model>` and `-c model_reasoning_effort=<effort>`.
  Claude Code receives `--model` and `--effort`, Gemini CLI `--model`.
  Templates may also use
  `{model}` and `{effort}`.

In **Execute → Runs**, the composer's "model · effort" chip opens a picker
grouped by Configured / Detected / Built-in, with the provider default first,
plus **Custom…** for free-text ids. It shows where the list came from and how
old it is, and a refresh button that calls `POST /api/providers/refresh`. The
effort list follows the selected model. Provider, model and effort stay locked
while a session runs.

## Worktrees

`GET /api/worktrees` lists the repository, safe root, main worktree and every
managed linked worktree with its branch, HEAD, clean/dirty count, active session
ids and conflict flag.

`POST /api/worktrees/create` accepts:

```json
{"name": "feature login", "base": "main"}
```

or an explicit `{"branch": "agent/feature-login"}`. Rules:

- the open ARK project must be inside a Git repository;
- the **safe root** is `$ARK_AGENT_WORKTREE_ROOT` when set, otherwise
  `<repository-parent>/<repository-name>-worktrees` (a sibling, so the primary
  checkout stays clean);
- the base checkout must have zero uncommitted/untracked changes;
- the branch is validated against Git ref rules, defaults to `agent/<slug>`,
  and cannot be the main branch or already checked out elsewhere;
- the target folder must be new and must stay under the safe root;
- at most 12 managed worktrees are allowed.

`POST /api/worktrees/remove` requires `confirm: true` (the UI asks through a
danger dialog), refuses the main worktree and paths outside the root, and
refuses a dirty worktree unless `force: true` is also explicit. Removal only
runs `git worktree remove`; ARK never falls back to deleting a folder itself.
An active session blocks removal, and branch deletion is opt-in and
best-effort.

## Worktree sessions and parallel metadata

`POST /api/agent-sessions` accepts an optional `worktree` reference (path,
branch, or folder name). The session then starts at the worktree root instead
of its private workspace, receives `ARK_TASK_WORKTREE` and
`ARK_TASK_WORKTREE_BRANCH`, and its contract tells it it may edit that worktree
but must not push, merge, or delete it. Worktree editing is separate OS access:
the session keeps its normal permission mode (`read_only`, `plan`, `ask`,
`accept_edits`, or `full_access`). Plan mode explicitly forbids worktree edits;
approval modes keep their approval protocol and may write only in the session
workspace or the selected worktree; only `full_access` receives ARK's project
write token (see the next section for account mode).

Only worktrees under the managed root are accepted. A second active session in
the same worktree is refused with `409` unless the request sends
`allow_shared_worktree: true`; shared sessions are then marked `conflict` in
their payload, in `GET /api/agent-sessions/groups`, and in the worktree listing.
`GET /api/agent-sessions` also returns `groups`, active session ids and conflict
counts. The session rail shows a parallel-group summary and can group all
sessions by worktree; the session header and **Overview** show the branch, path,
HEAD and clean-at-launch state.

## Session token and environment

A session gets `ARK_URL` (the server root), `ARK_PROJECT` (the project id) and,
when it may call the agent API, the same token in `ARK_AGENT_TOKEN` and
`ARK_TOKEN`. The agent calls `$ARK_URL/api/agent/v1/...` with
`X-ARK-Project: $ARK_PROJECT`.

- Without accounts, `full_access` sessions get the server's write token and the
  other modes get no agent token.
- With accounts, ARK issues a personal token for each run, bound to the user who
  launched it: write access for `full_access`, read access for every other
  mode. Writes count as that user's and follow their project permissions. The
  token is labelled `ARK session <id>`, does not count against the user's token
  limit, expires after 24 hours and is revoked when the run finishes or is
  deleted. It is kept only in the run's memory and environment; output lines
  that contain it are redacted before they reach the session log.

## Claude Code permissions

ARK maps the session's permission mode onto explicit Claude Code CLI flags so
that `full_access` sessions do not fall back to `defaultMode` (for example
`"auto"` and its safety classifier) in `~/.claude/settings.json`:

| Mode | Claude Code flag |
|---|---|
| `full_access` | `--dangerously-skip-permissions` (downgraded to `--permission-mode acceptEdits` when the server runs as root without a Linux isolation account or `IS_SANDBOX=1`, because Claude Code rejects bypass permissions as root) |
| `accept_edits`, `workspace_write` | `--permission-mode acceptEdits` |
| `read_only`, `plan` | `--permission-mode plan` |

A preset or command that already specifies `--dangerously-skip-permissions`,
`--allow-dangerously-skip-permissions`, `--permission-mode`, or
`--permission-mode=<value>` (`ARK_TASK_CLAUDE_COMMAND` or a personal command)
keeps its own setting. Changing `access_mode` between turns on a parked
long-lived Claude Code stream process recycles the process and resumes the
conversation (`--resume`) with the updated permission flag.

## Codex sandbox

ARK starts Codex with a sandbox that matches the session's permission mode and
always allows network access, because the agent reaches ARK over HTTP. The
filesystem is never widened beyond the mode:

| Mode | Codex 0.166 or newer (permission profile) | Older Codex |
|---|---|---|
| `full_access`, `accept_edits`, `ask` | `permissions.ark_session` extends `:workspace`, `network.enabled=true` | `-s workspace-write -c sandbox_workspace_write.network_access=true` |
| `read_only`, `plan` | `permissions.ark_session` extends `:read-only`, `network.enabled=true` | `-s read-only` |

ARK reads the version from `codex --version` once per binary. A preset or
command that already chooses a sandbox (`-s`, `--sandbox`, `--full-auto`,
`--dangerously-bypass-approvals-and-sandbox`, `default_permissions` or
`sandbox_mode`) is left as it is. Older Codex has no network switch for the
read-only sandbox, so read-only sessions there cannot reach ARK; update Codex.

## Codex app server

With Codex 0.172 or newer, ARK runs each Codex session as one long-lived
`codex app-server` process (JSON-RPC over stdin and stdout) instead of one
`codex exec` per message:

- **Messages during a turn.** A message sent while Codex works joins the
  running turn (`turn/steer`); Codex reads it at its next step. When Codex
  cannot take it (a review or compaction turn, or the turn just changed), the
  message stays in the queue and starts the next turn.
- **Stop** interrupts the running turn (`turn/interrupt`) and keeps the
  process; Stop on a waiting session ends it. A waiting process closes after
  the idle timeout; the next message resumes the same Codex thread
  (`thread/resume`).
- **Server restarts.** The process runs under the session relay like Claude
  Code sessions and continues across a server restart or update.
- **Sandbox and approvals.** Every turn carries the sandbox of the permission
  mode (workspace plus the registered writable places, network on; read-only
  for `read_only` and `plan`). A `full_access` session may ask to go beyond
  the sandbox; ARK's approval policy answers it (allowed automatically) and the
  request shows in the session's approvals. Read-only sessions never ask.
- **Transcript.** Messages, reasoning, commands, file changes, tool calls,
  sub-agents (spawn, progress, end, and their own messages and commands in
  their tab), background terminals, errors, token use and the account's rate
  limits come from the app server's events. Sub-agents and background
  terminals keep running between turns.
- **Stalled turns** (decision D-0067, also with `codex exec`). A turn that
  reported a capacity or rate-limit error (for example `429 Too Many Requests`
  or "exceeded retry limit") and then sends nothing for 5 minutes ends as
  failed; queued messages then start the next turn as usual. With exec the
  stalled process is ended.

`codex exec` remains the fallback: for older Codex, for a command that picks
its own sandbox, when `ARK_CODEX_APP_SERVER=0` is set, and automatically when
the app server does not start or initialize (that turn then runs with exec,
and the server keeps using exec until it restarts). `ARK_CODEX_APP_SERVER=1`
uses the app server regardless of the version.

## Gemini CLI sessions

ARK runs Gemini CLI in headless mode, one process per message, with its
`stream-json` output:

```
gemini --output-format stream-json [--model <m>] --approval-mode <mode>
       [--include-directories <dir> ...] [--resume <id>] -p "<message>"
```

- **Transcript.** Assistant text, tool calls (`read_file`, `replace`,
  `run_shell_command`, ...) with their results, warnings, errors and token
  usage come from the events. The echo of the prompt is not shown; the
  person's own message is.
- **Conversation.** The `init` event's `session_id` is the session's provider
  id. Every later message runs `gemini --resume <id>` in the same folder, so
  Gemini keeps the whole conversation and ARK sends only the new message. The
  session context shows `gemini --resume <id>` for a terminal. Gemini has no
  fork option: **Fork** starts from a summary.
- **Permission modes.** In headless mode Gemini refuses a tool that would ask
  for approval, so ARK picks the approval mode:

  | Mode | Gemini |
  |---|---|
  | `read_only` | `--approval-mode default`: read and search tools only, no shell |
  | `plan` | `--approval-mode plan` |
  | `full_access` | `--approval-mode yolo`: every tool runs without asking |

  A read-only Gemini session cannot run shell commands, so it reads the ARK
  context from `ark-context.json` and `ARK-TASK.md` instead of calling the API.
  A command that sets `--approval-mode`, `--yolo` or `-y` itself keeps it.
  Gemini's own sandbox (`--sandbox`, Docker or Podman) is not turned on; add it
  to the command in **Settings → Agents** if you have it set up.
- **Folders.** ARK chose the folder, so the run gets
  `GEMINI_CLI_TRUST_WORKSPACE=true` (headless Gemini stops in a folder it does
  not trust, and only trusted folders allow other approval modes). Trusted
  folders load their `.gemini/` settings, MCP servers and hooks. When the
  session works in a worktree, the session workspace and the task folder are
  added with `--include-directories`.
- **Images.** Pasted images are referenced as `@path` in the message, and
  Gemini reads them as image input.
- **Wake.** As with Claude Code and Codex, ARK continues an idle Gemini session
  itself (`ARK_WAKE=ark`), so the agent starts no watcher.
- **End of a turn.** The `result` event decides how a turn ended: success is
  *finished*, an error is *error* with Gemini's message (API errors, quota,
  blocked responses), and a turn the person stopped reports nothing. A start-up
  failure without events (no sign-in) reports Gemini's error line.
- **Windows.** `npm install -g @google/gemini-cli` installs a `gemini.cmd`
  shim and no `gemini.exe`. ARK reads the script the shim calls and runs it
  with Node directly (the shim's own `node.exe`, else `node` on PATH), so a
  message with line breaks, quotes or `&` reaches Gemini unchanged.
- **Environment.** Gemini passes the session environment to its shell
  commands, so `$ARKT`, `ARK_SESSION_ID` and the other session variables work.
  If `security.environmentVariableRedaction` is on in Gemini's settings, it
  hides variables whose names contain `TOKEN`; use `$ARKT`, which it keeps.

## Antigravity CLI sessions

Google replaced Gemini CLI for personal accounts with Antigravity CLI (`agy`,
one Go binary; install with `curl -fsSL https://antigravity.google/cli/install.sh | bash`,
which puts it in `~/.local/bin`). ARK runs it like Gemini CLI, one headless
process per message (checked against agy 1.5.20):

```
agy --output-format stream-json [--model <m>] [--effort <e>]
    [--mode plan | --dangerously-skip-permissions] [--settings <json>]
    [--add-dir <dir> ...] [--conversation <id>] -p "<message>"
```

- **Conversation.** The `init` and `result` events carry the conversation id;
  after a successful turn it is the session's native id, and every later
  message runs with `--conversation <id>`. When agy reports the conversation
  missing, ARK forgets the id and the next message starts a new conversation
  with the earlier output as context. The session context shows
  `agy --conversation <id>` for a terminal. agy has no fork.
- **Permission modes.** Headless agy refuses an action that needs approval and
  goes on. Without a mode `agy -p` runs in its auto mode (edits run), so:

  | Mode | agy |
  |------|-----|
  | Read only | `--settings {"agentMode":"","toolPermission":"request-review"}`: reads run, edits and commands are refused |
  | Plan | `--mode plan` with the same settings |
  | Full access | `--dangerously-skip-permissions` |

  A command with its own `--mode`, `--dangerously-skip-permissions` or
  `--settings` (`ARK_TASK_ANTIGRAVITY_COMMAND`) keeps it.
- **Transcript.** `step_update` events: answer pieces join per step, tool steps
  show their parameters and output (a refused tool as an error), sub-agent
  steps list the sub-agents. Token use comes from the `result`. Output that
  is not JSON (a slash command agy answers itself, such as `/model`) shows as
  text.
- **Errors.** The result's error is the turn's reason; Gemini API errors are
  shortened to code, status and message. Without a sign-in print mode shows a
  Google link and waits for a code: ARK hides it and says how to sign in.
- **Sign-in.** Run `agy` once in a terminal on the server (over SSH it prints a
  link and asks for the code), or `agy acp --login`. Over SSH the sign-in is
  the file `~/.gemini/antigravity-cli/antigravity-oauth-token`; without SSH agy
  prefers the OS keyring. When the file exists ARK sets
  `AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1` for the session.
- **Model accounts.** A Google sign-in account is its own agy folder, passed as
  `--gemini_dir=<folder>` (agy has no variable for it); its login terminal runs
  `agy acp --login --gemini_dir=<folder>`. An API-key account passes the key as
  `GEMINI_API_KEY` and `{"modelProvider":"gemini"}` with `--settings` (never
  written to a file); its models come from `agy models`.

## Model accounts {#model-accounts}

One server can hold more than one account per agent CLI (decision D-0064):
Codex CLI, Claude Code, Gemini CLI, OpenCode, Cursor Agent and DeepSeek
Harness. Each session runs with the account chosen when it starts; there is
no automatic switching. Organization admins manage them in Settings › Agent
providers: every harness card with accounts is in the main list (the Echo
demo, the local shell and an operator command, which have no credentials,
stay in the folded catalog) and lists its login methods under it, the
accounts by scope (server-wide, project, personal; the server's own sign-in
is one of them, see below), each with its kind (ChatGPT, Claude,
Google or OpenCode sign-in, or API key), who it is signed in as or which key
variable and relay it uses, proxy, its models, status, usage and limits, and
the actions sign in, sign out, read models, project default, make personal,
edit and remove.
"Add account" is on the card.

| Harness | Sign-in folder | API key |
| --- | --- | --- |
| Codex | `CODEX_HOME` (`codex login`) | `-c model_providers.*` overrides |
| Claude Code | `CLAUDE_CONFIG_DIR` (`claude /login`) | `ANTHROPIC_API_KEY` / `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL` |
| Gemini CLI | `GEMINI_CLI_HOME` (its `.gemini` holds `oauth_creds.json`) | `GEMINI_API_KEY`, `GOOGLE_GEMINI_BASE_URL` |
| OpenCode | `XDG_DATA_HOME` (`opencode/auth.json`, `opencode auth login`) | one provider variable (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, ...) |
| Cursor Agent | none | `CURSOR_API_KEY` |
| DeepSeek Harness | none | `DEEPSEEK_API_KEY` / `TENCENTHUB_API_KEY` / `DSH_API_KEY`, `DEEPSEEK_BASE_URL` |

**Gemini CLI.** A Google sign-in runs `gemini` in the login terminal with
`NO_BROWSER=true`: it prints a Google link and reads the authorization code
from the terminal; close the window once Gemini shows its prompt. The row
shows the e-mail of `google_accounts.json` (`active`); tokens are never read
out. A folder that is already signed in can be registered (the folder that
holds `.gemini`, or the `.gemini` folder itself). Gemini CLI takes its auth
type from `settings.json` before the environment, so an API-key account runs
with a folder of its own whose `settings.json` is the server's with
`security.auth.selectedType` set to `gemini-api-key`. Gemini sessions get
`GEMINI_CLI_TRUST_WORKSPACE=true`.

**Models.** An API-key account of Codex, Claude Code, Gemini CLI or DeepSeek
Harness asks its relay (or the official API) which models the key can use:
`GET {base}/v1beta/models` (Gemini, `x-goog-api-key`), `GET {base}/v1/models`
(Anthropic form), `GET {base}/models` (OpenAI form, falling back to
`{base}/v1/models` when the base has no version suffix and `/models` returns
404), through the account's proxy. The list is read when the account is first
shown, by "Read models", and when the providers are refreshed. Every account can also name extra
models (for example ones the relay does not list). The Run dialog's model
list follows the chosen account: the relay's list instead of the agent's own
when there is one, plus the extra models marked "manual". A refusal keeps the
relay's message, which the row shows.

**Account problems.** Some answers mean the account cannot be used at all:
Google's "This client is no longer supported for Gemini Code Assist for
individuals" (a personal Google account; Google moved it to Antigravity), and
a relay's "API key group platform is not gemini" (a key of another model
family). When a session, the login terminal or a model list hits one, the
account's row (or the server's own setup) shows it as its status.

**Kinds.**

- *Subscription sign-in* (ChatGPT, Claude, Google, OpenCode). The account has
  its own configuration folder, used as `CODEX_HOME`, `CLAUDE_CONFIG_DIR`,
  `GEMINI_CLI_HOME` or `XDG_DATA_HOME`. ARK makes
  it under `<private dir>/model-accounts/<id>` (0700, owned by the server's
  account), or an admin registers a folder that is already signed in
  (`config_dir`, inside the server account's home, made 0700; never the
  default `~/.codex` / `~/.claude`, which stay the server's own setup, and
  never deleted by ARK). A registered Codex folder may also hold an API key
  (`auth.json` with `OPENAI_API_KEY`, what `codex login status` reports as
  "API key configured"; `auth_mode` decides when both are present) and a relay
  in its `config.toml` (`model_provider` and its `model_providers` entry):
  it is shown as an API-key account with the relay's base URL, and its
  sessions use the folder as `CODEX_HOME`, so the CLI reads both. Only
  non-secret fields are read for display. Signing in runs the CLI's own login in a terminal in
  the browser: `codex login --device-auth` (device code, works from any
  computer), `codex login` (browser on the server), or `claude /login`.
- *API key*. The account names the server environment variable that holds the
  key, and optionally a `base_url` (an OpenAI-, Anthropic- or
  Gemini-compatible relay).
  The value is read from the server's environment at launch; ARK never stores
  or returns it. For Codex the provider is passed as `-c` overrides with the
  same keys as a `config.toml` `model_providers` entry
  (`model_provider="ark-<id>"`, `name`, `base_url`, `env_key`,
  `wire_api="responses"`), so the session keeps its normal Codex home. For
  Claude Code the key becomes `ANTHROPIC_API_KEY` (or
  `ANTHROPIC_AUTH_TOKEN`) and the base URL `ANTHROPIC_BASE_URL`.

**Proxy.** An account can have a proxy URL (http, https or socks5, no
password), else the accounts' default proxy applies; `direct` means none. It
is set as `HTTPS_PROXY`/`HTTP_PROXY` (both spellings) with
`NO_PROXY=localhost,127.0.0.1,::1` for the account's sessions and its login.

**Who may use one.** Every member or the listed ones, in every project or the
listed ones; organization admins may use any account in the projects it is
open to. Members see only accounts they may use.

**The server's own sign-in is an account (D-0390).** The sign-in of the
server's own account for each agent with a sign-in (Codex `~/.codex`, Claude
Code `~/.claude` and `~/.claude.json`, Gemini CLI `~/.gemini`, Antigravity
`~/.gemini/antigravity-cli`, OpenCode `~/.local/share/opencode`) is a normal
account entry, "Server sign-in (Codex)" and so on, marked *Server sign-in*
(`host: true`) and pointing at that folder. ARK adds the missing entries when
the server starts (and `ark-server model-accounts ensure-host`), once per
agent whose folder exists: server-wide, for every member and project, with
the agent's former server proxy. An entry that is removed stays removed;
`settings {host_accounts: [<harness>]}` (the card's *Add server sign-in*) or
`ensure-host --force` adds it again. Project defaults and switching orders
that named `"server"` for these agents now name the entry. Like any account,
it can be edited (who may use it, proxy), made personal, or removed; it signs
in and out only with the CLI on the server (`MODEL_ACCOUNT_HOST_SIGNIN`).
Created and adopted entries are audited (`model_account.host_ensure`).

Agents that only take a key (Cursor, DSH) keep the server's own setup
("Server default": the server's key variables), which sessions use when no
account is named.

**Making a server account personal.** *Make personal…* in an account's menu
(`POST /api/server/model-accounts/{id}/personal`, `{owner}`: a user id or
username) turns a server-wide or project account, a server sign-in entry
included, into that user's personal account with the same id and folder, so
its sign-in keeps working without a new login. Project defaults that named it
are dropped; it becomes the owner's personal default for its harness unless
they have one; it stays in the switching order (only its owner can use it
now). Accounts that read their key from a server variable, or hold a stored
key, cannot be converted (add the key as a new personal account). Audited as
`model_account.to_personal`. The command line does the same on the
organization database (for runbooks):

```
ark-server model-accounts --org-db runtime/org.sqlite3 show
ark-server model-accounts --org-db runtime/org.sqlite3 ensure-host [--harness codex] [--force]
ark-server model-accounts --org-db runtime/org.sqlite3 to-personal --id ma_… --owner <user id|username>
ark-server model-accounts --org-db runtime/org.sqlite3 to-personal --host codex --owner <user id|username>
```

`--dry-run` before the command prints the result without saving it.

**New projects start with the server's accounts (D-0391).** When a project
is created (`POST /api/projects` with any template, the desktop app's project
creation, and the first-run demo project), every server-wide account of an
agent with a sign-in that the creator may use in it (its member and project
filters) is added to the project, and the first one per agent (in the
switching order) becomes the project's default where it has none. Agents that
only take a key (Cursor, DSH) are not touched. Projects that existed before
are not changed (D-0392): their managers add accounts in Project › Agents ›
Model accounts. There, *Server accounts in this project* lists them; project
managers remove or add one (`POST /api/project/model-accounts {accounts:
[id, ...]}`; a default that names a removed one is dropped) and replace the
default per agent. Seeding is audited (`model_account.project_seed`). Making
an account personal takes it out of every project.

**Defaults.** There is no server-wide default any more (`settings {defaults}`
is refused with `MODEL_ACCOUNT_SERVER_DEFAULT`). A session that names no
account uses the person's personal default (Settings › Personal › My
coding agents), else the project's default (Project › Agents › Model
accounts, set by a project admin: an account, or `"server"` for agents that
only take a key); with "prefer personal" off the project's comes first. With
neither, an agent with a sign-in does not fall back to the server's own
sign-in: the start is refused with `MODEL_ACCOUNT_REQUIRED` (409), whose
message points to My coding agents. A server-wide account can still
be chosen explicitly by everyone it is open to. Sessions that already run
keep their account.
**Starting a session.** `POST /api/agent-sessions` takes `model_account`: an
account id, `"server"` for the server's own setup (agents that only take a
key), or empty for the default (personal, else the project's). The Run dialog shows an Account field next to the agent;
`GET /api/agent-sessions/presets` lists `account_options` and
`default_account` per agent. The session records `model_account`; every later
turn, resume, relaunch and fork uses it again (a fork may name another
account, and then starts from a summary instead of the native history). Each
process start checks the account again, so a removed account, a revoked
permission, a sign-out or a missing key stops the next turn with a clear
error. Starting a session with an account is audited (`model_account.use`).

**Linux isolation.** Sessions that run under a member's own Linux account
(session isolation) cannot use subscription accounts and are refused with
`MODEL_ACCOUNT_ISOLATED`. The folder holds the account's refresh token: making
it readable to other Linux accounts would hand the credential to every agent
of those users, and a copy cannot be used either, because the CLI rotates the
refresh token and a refreshing copy signs the original out. API-key accounts
work under isolation: their settings travel on the command line and in the
environment (`sudo -E`).

**Usage.** Settings show, per account, its sessions and the tokens the CLI
reported (input, output, total), and the last usage-limit snapshot the CLI
reported: Codex rate limits (5-hour and weekly windows, from its session
files) and Claude Code `rate_limit_event`s. For Antigravity sign-ins ARK reads
the remaining quota with `agy -p /usage --output-format json` (no model call):
per model group a 5-hour and a weekly window with what is left and when it
resets, refreshed every ten minutes or on **Check quota**.

**Switching.** Each agent has a switching policy (and there is a server-wide
default) for a session whose account runs out of usage:

- **Ask** (default): the session view offers to fork it with another account
  the person may use.
- **Continue with the next account**: the session takes the next account of
  the agent's ordered list that its owner may use, that is ready and not
  cooling down, and continues by itself with a fresh run seeded with the
  previous output. The switch is a notice in the transcript and a record in
  the session's `account_switches`. Once every account was tried, the session
  waits.
- **Do not switch**: no switch and no offer.

An account (or the server default of an agent that only takes a key) that hit its limit cools down until the
reset time its error names, else for an hour; **Use again now** ends it early.
New sessions that name no account and have no default can also take turns
(round robin) or take the least used account. The order list holds the
accounts (and, for agents that only take a key, the server default); it is edited with drag or the arrows.

**Account actions.** Each account row has a menu (right-click the row, or
its ⋯ button): the current project's default, edit, make personal, sign in again, sign out, read models, check quota, use again now, view
details and remove (with a confirmation). Actions that do not apply are
greyed out. The agent card's header opens its details (CLI, sign-in source,
models with their efforts, access modes, every account's state); its menu
also refreshes the catalog, adds an account and opens the switching policy,
new-session preference and account order.

**Server default row** (agents that only take a key). It can be the current
project's default and given its own proxy (`server_proxies`).

**Endpoints** (Go only, organization admins; the person at the computer in
local mode):

| Route | Purpose |
| --- | --- |
| `GET /api/server/model-accounts` | accounts with their kind (`chatgpt`, `claude_ai`, `api_key`), sign-in state (e-mail, plan, relay base URL), usage and limits; the server's own setup per harness (`host_account`: its entry) |
| `POST /api/server/model-accounts` | add (`label, harness, method, key_env, base_url, key_kind, config_dir, proxy, all_members, members, all_projects, projects`) |
| `POST /api/server/model-accounts/{id}` | change name, key settings, proxy or access |
| `POST /api/server/model-accounts/{id}/login` | open the login terminal (`mode: device \| browser`) |
| `POST /api/server/model-accounts/{id}/signout` | remove the sign-in |
| `POST /api/server/model-accounts/{id}/delete` | remove the account (and the folder ARK made) |
| `POST /api/server/model-accounts/{id}/quota` | read an Antigravity sign-in's remaining quota now |
| `POST /api/server/model-accounts/{id}/personal` | make it the personal account of `owner` (same id and folder) |
| `POST /api/server/model-accounts/settings` | the accounts' default proxy (`proxy`), `switching: {default \| <harness>: {mode, order, exclude, new_sessions}}`, `server_proxies: {<harness>: proxy \| "direct" \| ""}`, `refresh_quota: "antigravity"`, `clear_cooldown: {harness, id}`, `host_accounts: [<harness>]` (add the server sign-in entry again) |
| `GET/POST /api/project/model-accounts` | accounts usable here; the project's defaults and `project_accounts` (project admins change them: `defaults`, `accounts`) |

No reply holds a token or key value. Adding, changing, removing, signing in or
out, defaults, the proxy and each use are written to the audit log.

## Limitations

- The catalog reports ARK's configured presets, not an exhaustive registry of
  every agent on the machine.
- Model lists and effort levels are only what the operator configured (plus the
  DSH assistant model); ARK does not invent a provider catalog.
- Credential detection is best-effort and never proves a login works. The
  catalog has no "test connection" that spends a request.
- Provider-native approval UIs are not implemented. ARK's adapter-mediated
  `ark-permission-v1` stdin protocol is the supported approval path and is only
  advertised for presets that can read a decision on stdin.
- Editor/terminal surfaces are owned by the Files workspace; interactive PTYs
  remain out of scope for the session transport.
- Worktrees require Git; ARK projects outside a repository report
  `available: false` with a human-readable reason.
- An `ARK_AGENT_WORKTREE_ROOT` inside the repository must be ignored by Git,
  otherwise it makes the base checkout dirty and later creations are refused.
