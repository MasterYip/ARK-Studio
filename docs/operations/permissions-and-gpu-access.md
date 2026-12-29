# Permissions & GPU Access Policy

- **Policy Version**: `v2.1`
- **Last Updated**: `2026-12-28`
- **Scope**: The single authoritative permission matrix of `ark-server`: who may call what (principal × channel ceiling), what a project grant allows (six capabilities × route families), and which GPU/compute hardware a caller may reach (`gpu_servers.yaml` scope, compute workers, terminals).

> [!IMPORTANT]
> Every change to role defaults, channel ceilings, capability semantics, route-to-capability mapping, GPU visibility/submission rules, or cross-user isolation invariants **must** update this document and append an entry to the [Revision History](#8-revision-history). Other documents (`accounts-and-access.md`, `multi-user-setup.md`, `gpu.md`) summarise this matrix and must link here instead of restating rules.

A request is allowed only if it passes **all three axes**:

1. **Axis 1 — principal × channel ceiling**: who is calling and through which channel. The channel can only *lower* what the account may do.
2. **Axis 2 — project grant × capability**: what the account's grant on this project allows.
3. **Axis 3 — hardware**: which GPU server / compute worker / terminal account the call may touch.

## 1. Local Mode vs. Multi-User Mode

| Mode | Auth Required | Default Capabilities | Default GPU Server Scope |
| --- | --- | --- | --- |
| Local single-user | No (`Auth() == nil`) | All 6 capabilities `true`; every capability check is skipped | `all` (local desktop convenience) |
| Multi-user server | Yes (`Auth() != nil`) | Preset + explicit overrides; org `viewer` hard-capped to read-only | `owner` (explicit sharing required) |

Everything below describes multi-user mode.

## 2. Axis 1 — Principal × Channel Ceiling

### 2.1 Principals

| Principal | What it gets |
| --- | --- |
| Unauthenticated | Only the public allowlist (login/logout pages and assets, `/api/health`, `/api/auth/session`, `/api/auth/logout`, `/api/mobile/login`, `/api/mobile/pair/claim`, `/api/mobile/session`, APK downloads, app manifest, `/sw.js`, install script/binary). Everything else: `401 AUTH_REQUIRED` (non-`/api/` GET: redirect to `/login`). |
| Disabled / deleted / password-reset account | Loses **both** browser sessions and paired phones immediately: disabling, deleting and an admin password reset revoke all browser sessions and all paired-phone sessions of that user; a self password change revokes all *other* browser sessions and all paired phones (the current browser stays). Personal agent tokens of a disabled account, or of a user who is no longer an org member, stop authenticating (`401 AGENT_TOKEN_INVALID`); tokens are otherwise revoked explicitly (token revoke, or `revoke_agent_tokens` on a password change). |
| Org `owner` | Everything, implicit project `admin` on every project. Cannot be locked out or self-demoted if last active owner. Only role that may open a terminal as a sudo-capable server account or touch host files. |
| Org `admin` | Organization + server administration, implicit project `admin` on every project. Cannot promote/demote `owner` accounts (`ORG_OWNER_REQUIRED`). |
| Org `member` | Only projects granted directly or through a team; bounded by Axis 2/3. |
| Org `viewer` | **Global read-only ceiling**: effective permission is `read` and all 6 capabilities are `false` on every project **including the Demo project**, whatever a direct/team grant or an invite says. |

Role rank: `owner` > `admin` > `member` > `viewer`.

### 2.2 Channels (ceiling applied on top of the account)

| Channel | Credential | Ceiling |
| --- | --- | --- |
| Browser session | `ark_session` cookie (+ CSRF on writes: `AUTH_CSRF`) | No extra ceiling: the account's role and grants apply. Only channel that may call `/api/org/*` writes, create/revoke agent tokens, create/revoke invites, open terminals, and open host files/apps. |
| Personal agent token | `arka_…` (scopes below) | Only `/api/agent/v1/*`, `POST /api/media/upload`, `POST /api/agent-sessions` (child sessions), personal model-account routes, `GET /api/export` and media raw. Never `/api/org/*`, token CRUD, invites, terminals, pairing (`AGENT_TOKEN_FORBIDDEN` / `TERMINAL_TOKEN`). Acts as its owner, capped by scope. |
| Task read token | `X-ARK-Read-Token` / Bearer | Only `/api/task-agent/*`, read-only; resolves to **no** capabilities; never orgs, terminals, handoffs, messages. |
| Paired phone | `ark_mobile` / `X-ARK-Mobile-Token`, pinned to a project | Acts as the account that created the pairing; `read_only` or `read_write` (below). |

**Personal agent token scopes**

| Scope | Project permission it may use | Capabilities it may hold | Notes |
| --- | --- | --- | --- |
| `read` | `read` | none | reads only |
| `write` | `write` | user's caps **minus `manage_project` and `manage_members`** (except verified ARK `full_access` session tokens on `schedules` `save`/`delete`/`toggle`/`run`, `D-0948`, when the launching account holds `manage_project`) | `403 AGENT_TOKEN_SCOPE` when a route needs more than its scope |
| `write:manage` *(session-only, never manual PAT)* | `write` | user's caps **plus `manage_project` strictly on the A-class allowlist** (`project`, `project/settings`, `project/branches`, `project/webhooks`, `project/public-shares`, `worktrees`, non-restore `POST /api/blackbox`, and `schedules`; `D-0949`). Never `blackbox/{id}/restore`, `auto-approval`, `agent-rules`, `prompts`, `cost` overrides, `model-accounts`, `accept_roadmap`, `manage_members`, `/api/org/*`, invites, tokens, terminals, or archive/delete/split/merge. | `403 AGENT_TOKEN_SCOPE` / `CAPABILITY_FORBIDDEN` outside allowlist |
| `admin` | `admin` | user's full caps | **Never** gets `/api/org/*`, token CRUD or invites (blocked by `orgWriteGuard`); cannot archive/unarchive projects or open terminals |
| `settings:write` | `read` (deliberately not a project write) | none | Only personal settings / personal model accounts (`AGENT_TOKEN_SCOPE` elsewhere) |

A token never exceeds its owner: the effective caps are `min(token scope, account grant)`.

**Paired phone**

| Mode | Project access | Capabilities | Always blocked |
| --- | --- | --- | --- |
| `read_only` | `read` only; any non-GET/HEAD is `403 MOBILE_READ_ONLY` (switching project is allowed) | none | — |
| `read_write` | Project writes up to the **user's own** capabilities | user's caps **minus `manage_project` and `manage_members`** (except `auto-approval` config under `D-0431` and `schedules` under `D-0814`, when the paired account holds `manage_project`) | `/api/org/*` writes (`MOBILE_ORG_BLOCKED`), invites (`MOBILE_INVITES_BLOCKED`), agent tokens (`MOBILE_AGENT_TOKENS_BLOCKED`), terminal settings and other admin surfaces (`MOBILE_ADMIN_BLOCKED`), host open (`MOBILE_HOST_ACTION_BLOCKED`), storage reveal (`MOBILE_STORAGE_BLOCKED`), pairing management and any API outside the device allowlist (`MOBILE_SCOPE`), another project (`MOBILE_WRONG_PROJECT`) |

## 3. Axis 2 — Project Grant × Capability

### 3.1 Gate order for a project-scoped request

`guardProjectScope` runs before the handler for every project-scoped `/api/*` route:

1. **Readability** (`require("read")`): no grant → `404 PROJECT_NOT_ACCESSIBLE` (the project is hidden, not merely forbidden).
2. **Coarse level**: `GET/HEAD` need `read`; every other method needs `write`. A `read` grant is let past the coarse `write` gate **only when it holds at least one capability through an explicit upward override** (`HasAny()`); org viewers and `read_only` phones always resolve to no capabilities and stay blocked (`403 PROJECT_FORBIDDEN`).
3. **Archive lock**: writes to an archived project are refused with `409 PROJECT_ARCHIVED` (the archive/unarchive routes themselves are exempt).
4. **Route capability** (`requireRouteCapability`, plus the handler's own `requireCap`): the write route's capability family (§3.4) must be held, else `403 CAPABILITY_FORBIDDEN`. Writes on unlisted paths need `edit_graph`, so a new route is never open to an unrelated capability.

### 3.2 Grants, presets and resolution

Each project grant (`project_grants`), team grant (`team_grants`) and invite link (`project_invites`) carries a base preset (`read` | `write` | `admin`) plus optional explicit capability overrides (`capabilities_json`). **`read`/`write`/`admin` are only initialization presets** — the stored overrides and the resolved six capabilities are what the server enforces.

| Capability | `read` | `write` | `admin` |
| --- | :---: | :---: | :---: |
| `edit_graph` | `false` | `true` | `true` |
| `edit_files` | `false` | `true` | `true` |
| `run_agents` | `false` | `true` | `true` |
| `use_gpu` | `false` | **`false`** | `true` |
| `manage_project` | `false` | `false` | `true` |
| `manage_members` | `false` | `false` | `true` |
| `allowed_gpu_servers` | `[]` | `[]` | `[]` |

`write` defaults to `use_gpu: false` so adding a collaborator to edit notes or code never implicitly grants GPU hardware. `allowed_gpu_servers` is an optional server-name allowlist for `use_gpu: true` (empty = any shared GPU visible to the project) and is dropped whenever `use_gpu` resolves `false`.

Resolution for `(user, project)`:

1. **Local mode, org `owner`/`admin`**: all 6 `true`, `allowed_gpu_servers: []`.
2. **Org `viewer`**: effective permission `read`, all 6 `false` (applies to the Demo project too).
3. **No grant** (direct or team): no access (`404 PROJECT_NOT_ACCESSIBLE`).
4. **Team grants union**: if the user is in several granted teams each boolean is the OR of the teams' effective capabilities; `allowed_gpu_servers` unions the allowlists, and an unrestricted team with `use_gpu: true` lifts the restriction.
5. **Direct grant**: unions with the team result, **except that every explicit direct override — including explicit `false` — wins over the teams** (e.g. `use_gpu: false` revokes a team-granted GPU for that one user).
6. **Invite acceptance upgrades**: accepting an invite for a project where the user already has access merges capabilities by union (never downgrades); the stored grant is re-expressed as the minimal overrides over the preset.
7. **Channel ceiling** (§2.2) is applied last: a `write` token and every paired phone drop `manage_project` + `manage_members`; `read`/`settings:write` tokens, task tokens and `read_only` phones resolve to none.

### 3.3 Granting rules (`manage_members`)

- A member with `manage_members` may grant or invite only capabilities **they hold themselves** (`403 GRANT_ABOVE_OWN`; invites: `INVITE_PERMISSION_TOO_HIGH`).
- Never to **themselves** (`GRANT_SELF`) and never to **org owners/admins** (`GRANT_ORG_ADMIN`), whose access is implicit.
- Invites (create/list/revoke) are **browser session only**; tokens and phones are refused.
- Org-level administration (users, teams, roles, org-wide grants) needs an interactive org `owner`/`admin` browser session.

### 3.4 Six capabilities × route families

| Capability | Route families it unlocks |
| --- | --- |
| `edit_graph` | Units, links, media/uploads, reviews, comments, decisions, batch updates, branches (rename), node-history revert, `.ark` import, Inbox filing, **agent API writes** (`/api/agent/v1/*`), trash restore (emptying the trash needs `edit_graph` **and** `edit_files`). Default for any write path not listed under another capability. |
| `edit_files` | `/api/workspace/*` (file write/create/rename/delete/replace, git operations, file-trash empty) and task-handoff / task-space writes. |
| `run_agents` | Session start, message/steer/stop/continue/fork/approve, session-context uploads, chat, agent messages/conversations, prompt runs (`/api/agent-sessions`, `/api/sessions`, `/api/messages`, `/api/agent-messages`, `/api/agent-conversations`, `/api/chat`, `/api/session-contexts`, `/api/plugins/ai`). With session isolation on, also needs a usable Linux account. |
| `use_gpu` (+ `allowed_gpu_servers`) | Submit/dispatch GPU jobs and use shared (`projects`/`project`/`all`) servers and shared org compute workers under `/api/gpu/*`. Read-scoped probes only need project `read` (§4.2). A person's own (`owner` / `users`) servers and personal workers need no `use_gpu`: the GPU handlers decide per server. |
| `manage_project` | Project settings and name/description, agent rules, schedules, blackbox, branch prefixes, project model accounts, providers, worktrees, project prompts, GPU job administration (view logs / cancel other people's jobs). |
| `manage_members` | Grant/revoke project members and teams (up to own caps), create/list/revoke project invites. |

**Admin only (project `admin` permission or org `owner`/`admin`; no capability substitutes)**: delete project, archive/unarchive, split, merge, interactive shells/terminals, host open (open files/applications on the server computer; terminals and host files are further limited to the org `owner` on a shared server, §4.3).

### 3.5 Exposure & error contract

- `GET /api/auth/session` and `GET /api/bootstrap` expose the resolved `project_capabilities` (also `session.project_capabilities`) and `project_permission`.
- A refused capability returns `403 CAPABILITY_FORBIDDEN`; a refused GPU submission returns `403 GPU_FORBIDDEN`; a too-low coarse level returns `403 PROJECT_FORBIDDEN` (or `SESSION_WRITE_REQUIRED` on session-feed routes). Full table in §6.

## 4. Axis 3 — Hardware Policy

### 4.1 `gpu_servers.yaml` five-level scope

`gpu_servers.yaml` is the **authoritative hard upper bound**. Project Setup can only narrow, never widen.

| Scope | Who May Discover, Probe, View & Submit | `use_gpu` / `allowed_gpu_servers` Required? |
| --- | --- | --- |
| `owner` (multi-user default) | Server `owner` and org `owner`/`admin` only | No (personal hardware) |
| `users` | Server `owner`, org `owner`/`admin`, plus listed `allowed_users` / `allowed_teams` | No (explicit ACL) |
| `projects` | Org `owner`/`admin`, or project members of the listed `projects` | **Yes** |
| `project` | Org `owner`/`admin`, or project members when the server is registered in the **admin-confirmed** project Setup layer (`state: confirmed\|verified`) | **Yes** |
| `all` | Org `owner`/`admin`, or project members with `use_gpu: true` | **Yes** |

"Yes" means `use_gpu: true` and, if set, the server name in `allowed_gpu_servers`.

### 4.2 Isolation invariants

1. **Default-private**: a server without an explicit `scope` defaults to `scope: owner` in multi-user mode.
2. **Setup bypass closure**: Setup can only activate servers marked `scope: project`. For non-admins only the **admin-confirmed project layer** counts; a member's personal (user-layer) or unconfirmed registration is never visible to, or usable by, anyone else, and can never bypass `owner`, `users` or `projects`. Org admins (and local mode) additionally see the project layer plus **their own** user layer — never other members'.
3. **Actor-scoped briefs**: `ARK-TASK.md` and agent prompts list only GPU servers and compute workers allowed for `(projectID, sessionActor)`.
4. **Job ownership & redaction**: submit re-verifies visibility at submission and dispatch. Job details/logs/cancel: job owner, org `owner`/`admin`, or a member holding `manage_project`. Non-admins never get raw SSH host/port/user/script paths.
5. **Compute worker ownership**: a personal worker belongs to the user who registered it and is visible/usable only by that user; an org-scoped worker needs `use_gpu: true` (or org admin). Registering a worker requires a signed-in user account.
6. **Read-scoped POST probes** (`/api/gpu/probe`, `/api/gpu/dispatch/prepare`, `/api/skills/setup/discover|verify`, session `context/validate`, `/api/agent-rules`, `/api/resources/connect`) need project `read` only and still apply the server/actor policy.

### 4.3 Terminal & Linux-account guardrails

- Terminals are for people in the ARK browser window only: agent tokens and task tokens get `403 TERMINAL_TOKEN`, phones `MOBILE_ADMIN_BLOCKED`; project `admin` is required; terminals must be enabled on the server (`TERMINAL_DISABLED`).
- **Never root**: a terminal as the server's own account is refused when the server runs as root (`TERMINAL_ROOT`).
- **Non-root with passwordless sudo**: only the org `owner` may use the server's own account (`TERMINAL_SERVER_PRIVILEGED`); everyone else must link their own Linux account (Linux servers only; linking is rate-limited).
- Host files/terminals on a shared server's computer: org `owner` only (`HOST_ACCESS_OWNER_ONLY`).
- With session isolation on, agent sessions run as the member's assigned Linux account; none assigned → `403 LINUX_ACCOUNT_REQUIRED` / `LINUX_ACCOUNT_UNAVAILABLE`.
- A project grant never grants access to the server's OS accounts, SSH hosts or external storage.

## 5. Additional Security Boundaries

- **Org write guard**: agent tokens, task tokens and paired phones cannot mutate `/api/org/*` (`AGENT_TOKEN_FORBIDDEN`, `MOBILE_ORG_BLOCKED`); this holds for scope `admin` as well.
- **Enumeration closure**: `GET /api/org/projects/{id}` returns only real members plus the caller's own grants for non-admins without `manage_members`; `GET /api/org/teams` and the org overview filter `team_grants` to projects the caller can read.
- **Demo project**: every account can read it; viewers stay read-only; it is protected from archive/delete (`DEMO_PROJECT_PROTECTED`) and agents are disabled there (`DEMO_AGENTS_DISABLED`).
- **Personal data routes** (`/api/me`, personal settings, personal model accounts) are per account and need no project grant; personal model accounts additionally need a browser session or a PAT with `settings:write`/`admin`.

## 6. 401 / 403 Machine Error Codes

Verified against `ark_studio/server/internal` (2026-12-11). `404 PROJECT_NOT_ACCESSIBLE` and `409 PROJECT_ARCHIVED` are included because they sit in the same gate chain.

| Status | Code | Raised when | Source |
| --- | --- | --- | --- |
| 401 | `AUTH_REQUIRED` | No valid session/credential for a non-public route, or an account-bound route reached anonymously | `server/pipeline.go` (`guardPublicAuth`), many `routes_*.go` |
| 401 | `AGENT_TOKEN_INVALID` | `arka_` token unknown, expired, revoked, or its user disabled / not an org member | `server/tokens.go` |
| 401 | `AUTH_INVALID` / `PASSWORD_INVALID` | Wrong login / current password | `auth/auth.go`, `org/admin.go` |
| 401 | `MOBILE_TOKEN_REQUIRED` / `MOBILE_TOKEN_INVALID` / `MOBILE_TOKEN_EXPIRED` / `MOBILE_TOKEN_REVOKED` | Phone without pairing / unknown / expired / revoked session | `server/routes_mobile_guards.go`, `mobile/mobile.go` |
| 401 | `PAIRING_INVALID` / `PAIRING_EXPIRED` / `PAIRING_USED` / `PAIRING_REVOKED` / `PAIRING_CONFIRM_EXPIRED` | Pairing-code problems | `mobile/mobile.go`, `server/routes_mobile_post.go` |
| 401 | `INBOX_TOKEN_INVALID` / `DESKTOP_LINK_REQUIRED` | Bad Inbox push token / desktop route without link | `server/routes_inbox.go`, `server/routes_desktop.go` |
| 403 | `CAPABILITY_FORBIDDEN` | Caller lacks the route's capability (§3.4) | `server/capabilities.go`, `server/route_capability.go` |
| 403 | `PROJECT_FORBIDDEN` | Project permission below the route's level | `server/pipeline.go` (`checkProjectAccess`) |
| 403 | `SESSION_WRITE_REQUIRED` | Same, on session-feed routes (rewritten from `PROJECT_FORBIDDEN` / `AGENT_TOKEN_SCOPE`) | `server/session_isolation.go` |
| 403 | `AGENT_TOKEN_SCOPE` | Token scope lower than the route's level, or `settings:write` outside personal model accounts | `server/pipeline.go`, `server/routes_personal_modelaccounts.go` |
| 403 | `AGENT_TOKEN_SCOPE_FORBIDDEN` (400 `AGENT_TOKEN_SCOPE_INVALID`) | Minting a token scope the creator may not mint / invalid scope | `org/admin.go` |
| 403 | `AGENT_TOKEN_FORBIDDEN` | Agent/task token on org, member, invite, isolation, archive, … routes | `server/capabilities.go` (`orgWriteGuard`) and others |
| 403 | `GPU_FORBIDDEN` | GPU job submission not permitted for the account | `gpu/access_policy.go`, `api/gpu/gpu.go` |
| 403 | `GPU_ADMIN_REQUIRED` / `RESOURCES_ADMIN_REQUIRED` | GPU-server / machine admin routes without org admin | `api/gpu/gpu.go`, `resources/machines.go` |
| 403 | `ORG_FORBIDDEN` / `ORG_OWNER_REQUIRED` | Org admin / org owner role required | `org/admin.go`, `server/routes_projects.go` |
| 403 | `GRANT_ABOVE_OWN` / `GRANT_SELF` / `GRANT_ORG_ADMIN` / `INVITE_PERMISSION_TOO_HIGH` | Member-management limits (§3.3) | `org/capabilities.go`, `org/admin.go`, `org/invites.go` |
| 403 | `ACCOUNT_DISABLED` / `ACCOUNT_UNAVAILABLE` | Disabled/missing account on a personal or invite route | `org/invites.go`, `org/admin.go`, `server/routes_inbox.go` |
| 403 | `AUTH_CSRF` | Cookie-authenticated write without a valid CSRF check | `server/routes_invites.go` and others |
| 403 | `MOBILE_READ_ONLY` | `read_only` phone attempted a write | `mobile/mobile.go` |
| 403 | `MOBILE_SCOPE`, `MOBILE_ORG_BLOCKED`, `MOBILE_ADMIN_BLOCKED`, `MOBILE_INVITES_BLOCKED`, `MOBILE_AGENT_TOKENS_BLOCKED`, `MOBILE_HOST_ACTION_BLOCKED`, `MOBILE_STORAGE_BLOCKED`, `MOBILE_WRONG_PROJECT`, `MOBILE_PROJECT_PINNED`, `PAIRING_WRONG_USER` | Phone ceiling (§2.2) | `server/routes_mobile_guards.go`, `server/capabilities.go`, `mobile/mobile.go` |
| 403 | `DESKTOP_LINK_SCOPE` | Linked desktop used outside list/create projects | `server/routes_mobile_guards.go` |
| 403 | `TERMINAL_TOKEN`, `TERMINAL_DISABLED`, `TERMINAL_ROOT`, `TERMINAL_SERVER_PRIVILEGED`, `TERMINAL_TICKET`, `TERMINAL_SETTINGS_LOCAL_ONLY` | Terminal guardrails (§4.3) | `server/routes_shells.go`, `server/terminal_*.go` |
| 403 | `HOST_ACCESS_OWNER_ONLY` / `HOST_REJECTED` | Host files/terminals owner only; bad Host header | `server/remote_access.go`, `server/handler.go` |
| 403 | `LINUX_ACCOUNT_REQUIRED` / `LINUX_ACCOUNT_UNAVAILABLE` | No usable Linux account for isolated sessions | `server/session_isolation.go` |
| 403 | `DEMO_PROJECT_PROTECTED` / `DEMO_AGENTS_DISABLED` | Demo project restrictions | `server/routes_projects.go`, `server/routes_sessions.go` |
| 403 | `SESSION_NOT_OWNER` / `PARENT_NOT_YOURS` / `CROSS_PROJECT_FORBIDDEN` | Session ownership limits | `server/routes_sessions.go`, `routes_sessionlaunch.go`, `routes_agentpeer.go` |
| 403 | `INBOX_PROJECT_FORBIDDEN` / `INBOX_AGENT_FORBIDDEN` / `INBOX_MOBILE_FORBIDDEN` | Inbox filing without `edit_graph`, or by agent/phone | `server/routes_inbox.go` |
| 403 | `PROMPTS_HUMAN_ONLY` / `PROMPT_PROJECT_ADMIN` / `AGENT_RULES_HUMAN_ONLY` / `MESSAGE_HUMAN_ONLY` / `HANDOFF_HUMAN_ONLY` | Human-only or manager-only surfaces | `server/routes_prompts.go`, `routes_agentrules.go`, `routes_agentwatch.go`, `routes_taskhandoff.go` |
| 403 | `SETUP_NOT_OWNER` / `SETUP_NO_USER` / `SETUP_STATUS_ADMIN` | Setup layer ownership / admin confirmation | `server/routes_setup.go`, `routes_taskspace.go`, `routes_setupstatus.go` |
| 403 | `MODEL_ACCOUNTS_LOCAL_ONLY`, `REVEAL_LOCAL_ONLY`, `REVEAL_DENIED`, `TUNNEL_LOCAL_ONLY`, `PROJECT_PATH_DENIED`, `MOVE_NEEDS_PERSON`, `PREVIEW_EXPIRED` | Local-only / path / person-only surfaces | respective `server/routes_*.go` |
| 403 | `INVITE_SIGNUP_DISABLED` / `CURRENT_PASSWORD_INVALID` | Invite sign-up closed; wrong current password | `org/invites.go`, `server/routes_org.go` |
| 404 | `PROJECT_NOT_ACCESSIBLE` | No grant on the project (hidden). Project-open requests in `routes_projects.go` return the same code with 403 | `server/pipeline.go`, `server/routes_projects.go` |
| 409 | `PROJECT_ARCHIVED` | Write to an archived project | `store/archived.go`, `server/routes_projectarchive.go` |

## 7. Frontend Gating Map

The UI hides or disables controls through the shared helper `web/js/capabilities.js` (`canCap(session, cap)` / `isProjectAdmin(session)`) backed by `session.project_capabilities` and `session.project_permission`; `settings-sync-model.js` includes `project_capabilities` in its session fingerprint so capability changes refresh cached UI immediately. The server remains the only enforcement point.

| UI surface | Frontend source | Gate | Server rule it mirrors |
| --- | --- | --- | --- |
| Settings sections: project info, markers, schedules, agents, model accounts, agent rules, assistant, worktrees, session uploads, blackbox | `web/js/settings-tabs.js` `SECTION_CAPABILITY` | `canCap(session, "manage_project")` | `manage_project` |
| Settings: archive / delete project | `web/js/settings-tabs.js`, `web/js/views/archive-panel.js` | `isProjectAdmin(session)` (admin-only, never Demo) | **project `admin` permission** (§3.4 admin-only) |
| Settings: lines, trash | `web/js/settings-tabs.js`, `web/js/views/settings-lines.js`, `web/js/trash-model.js` | `canCap(session, "edit_graph")` (empty trash also checks `edit_files`) | `edit_graph` (empty trash: `edit_graph` + `edit_files`) |
| Settings: Members tab, invites | `web/js/settings-tabs.js`, `web/js/invites-model.js` `canManageInvites` | `canCap(session, "manage_members")` (never on Demo) | `manage_members` |
| Project info editing | `web/js/views/project-info-panel.js` `canEditProjectInfo` | `canCap(session, "manage_project")`, not Demo/archived | `manage_project` |
| Graph editing / unit menus / tasks / editor / board / home | `views/editor.js`, `views/tasks.js`, `board-ui.js`, `unit-menu.js`, `assign-menu.js`, `topic-explorer.js`, `home-center.js` | `canCap(session, "edit_graph")` | `edit_graph` |
| Workspace files & search-replace | `web/js/search-view.js`, `web/js/session-workspace.js` | `canCap(session, "edit_files")` | `edit_files` |
| Agent sessions / prompt runs / handoff | `web/js/session-model.js`, `web/js/session-sidebar.js`, `web/js/session-handoff.js`, `web/js/prompt-run-model.js` | `canCap(session, "run_agents")` | `run_agents` |
| GPU panel “no GPU capability” note | `web/js/gpu-panel.js` | `use_gpu === false` | `use_gpu` |
| GPU job cancel button | `web/js/gpu-panel.js` | local / org admin / owner / `canCap(session, "manage_project")` / job owner | job owner, org admin, or `manage_project` |
| Fallback when `project_capabilities` is absent | `web/js/capabilities.js` | `project_permission` preset defaults (`read`/`write`/`admin`) | preset only |

## 8. Revision History

| Version | Date | Reference | Summary of Policy Changes |
| --- | --- | --- | --- |
| `v1.0` | `2026-12-08` | `T-0495` / `D-0297` | Initial formal policy: 6 fine-grained project capabilities + `allowed_gpu_servers`, `write` defaults to `use_gpu: false`, org `viewer` hard read-only ceiling, 5-scope GPU server model with multi-user default `owner`, Setup bypass closure, actor-scoped `ARK-TASK.md` GPU brief, job ownership/redaction, and org write/enumeration boundaries. |
| `v2.0` | `2026-12-11` | `T-0571` / `D-0366` | Single authoritative matrix with three axes. **Axis 1**: principal × channel ceiling (unauthenticated allowlist; disabled/deleted/reset accounts lose browser sessions and paired phones; org role order with viewer incl. Demo; agent-token scopes `read\|write\|admin\|settings:write` — `write` strips `manage_project`/`manage_members`, `admin` never reaches org/token/invite routes; task read token; paired phone `read_only`/`read_write`). **Axis 2**: `guardProjectScope` = readability + archive lock + route capability (a read grant with an explicit upward override reaches the route's `requireCap`); presets are initialization only; team union, direct explicit overrides (incl. `false`) win; invite acceptance upgrades; capability × route-family table; admin-only lifecycle/terminal/host actions. **Axis 3**: five-level `gpu_servers.yaml` scope, Setup bypass closure (a member's personal Setup registration is never project-wide), compute-worker ownership, terminal non-root / Linux-account guardrails. Added the verified 401/403 code table and the frontend gating map; `manage_project` now also covers GPU job administration. |
| `v2.1` | `2026-12-28` | `T-1107` / `D-0948` / `D-0949` | Synced `D-0431` (paired phone `auto-approval` config) and `D-0814` (paired phone `schedules`). Added two strictly verified (`session_token_secrets`) session carve-outs bounded by the launching account's `manage_project` cap: (1) default `full_access` session tokens (`write`) may manage `schedules` (`save`/`delete`/`toggle`/`run`, never `accept_roadmap`/`apply_roadmap`, `D-0948`); (2) opt-in `full_access + project_manage` session tokens (`write:manage`, session-only, never manual PAT) unlock A-class configuration routes (`project`, `project/settings`, `project/branches`, `project/webhooks`, `project/public-shares`, `worktrees`, non-restore `POST /api/blackbox`, `D-0949`). All B/C redlines (`blackbox/{id}/restore`, `auto-approval`, `agent-rules`, `prompts`, `cost`, `model-accounts`, `accept_roadmap`, `manage_members`, `/api/org/*`, invites, tokens, terminals, isolation, storage, archive/delete/split/merge) remain strictly blocked. |
