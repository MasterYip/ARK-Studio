# Permissions & GPU Access Policy

- **Policy Version**: `v1.0`
- **Last Updated**: `2026-12-08`
- **Scope**: Organization roles, project member fine-grained RBAC capabilities, personal vs. shared GPU isolation, compute workers, and token boundaries in `ark-server`.

> [!IMPORTANT]
> Every change to role defaults, capability semantics, GPU visibility/submission rules, or cross-user isolation invariants **must** update this document and append an entry to the [Revision History](#revision-history) table below.

## 1. Local Mode vs. Multi-User Mode

| Mode | Auth Required | Default Capabilities | Default GPU Server Scope |
| --- | --- | --- | --- |
| Local single-user | No (`Auth() == nil`) | All 6 capabilities enabled (`true`) | `all` (local desktop convenience) |
| Multi-user server | Yes (`Auth() != nil`) | Preset + explicit overrides; org `viewer` hard-capped to read-only | `owner` (explicit sharing required) |

## 2. Organization Role Hierarchy & Hard Ceilings

| Org Role | Scope | Project Access | Hard Ceiling |
| --- | --- | --- | --- |
| `owner` | Full organization + server | Implicit `admin` on all projects (all capabilities `true`) | Cannot be locked out or self-demoted if last active owner |
| `admin` | Organization + server administration | Implicit `admin` on all projects (all capabilities `true`) | Cannot promote/demote `owner` accounts |
| `member` | Standard collaborator | Requires project or team grant (`read` / `write` / `admin`) | Bounded by resolved project capabilities & GPU server policy |
| `viewer` | Organization read-only observer | Effective project permission is **always** capped at `read` | All 6 write/action capabilities are **always `false`**, even if a direct/team grant or invite specifies `write`/`admin` |

## 3. Fine-Grained Project Capabilities

Each project grant (`project_grants`), team grant (`team_grants`), and invite link (`project_invites`) carries a base preset (`read` | `write` | `admin`) plus optional fine-grained capability overrides stored as `capabilities_json`.

### 3.1 Capability Definitions & Preset Defaults (Multi-User Mode)

| Capability | Controls | `read` | `write` | `admin` |
| --- | --- | :---: | :---: | :---: |
| `edit_graph` | Create/edit/archive/restore units, links, media, topic members, comments, reviews, batch updates, trash unit purge | `false` | `true` | `true` |
| `edit_files` | Write/create/rename/delete/replace project workspace files, empty file trash | `false` | `true` | `true` |
| `run_agents` | Launch, steer, feed, continue, or stop agent sessions; mutate session presets | `false` | `true` | `true` |
| `use_gpu` | View/probe/submit jobs on shared (`projects`/`project`/`all`) GPUs and shared org compute workers | `false` | **`false`** | `true` |
| `manage_project` | Edit project name/description, project settings, project agent rules | `false` | `false` | `true` |
| `manage_members` | Grant/revoke project members & teams, create/list/revoke project invites | `false` | `false` | `true` |
| `allowed_gpu_servers` | Optional server-name allowlist restricting which shared GPUs `use_gpu: true` may target (empty = any shared GPU visible to the project) | `[]` | `[]` | `[]` |

> [!NOTE]
> `write` defaults to `use_gpu: false` in multi-user mode so adding a collaborator to edit notes or code never implicitly grants access to shared or personal GPU hardware.

### 3.2 Precedence & Resolution Rules

When resolving effective capabilities for `(user, project)`:

1. **Local mode or org `owner`/`admin`**: all 6 capabilities resolve to `true`, `allowed_gpu_servers: []`.
2. **Org `viewer`**: hard ceiling — effective permission is `"read"` and all 6 capabilities resolve to `false`, `allowed_gpu_servers: []`.
3. **Team grants**: if the user belongs to multiple granted teams, each boolean capability is the logical OR (`union`) of those teams' effective capabilities; `allowed_gpu_servers` unions team allowlists (an unrestricted team with `use_gpu: true` and empty `allowed_gpu_servers` lifts allowlist restrictions from other teams).
4. **Direct user grant**: a user's direct grant overrides team grants field-by-field — including explicit `false` overrides (e.g., revoking `use_gpu: false` or `edit_files: false` for a specific user even when their team enables it).
5. **No grant**: no project access (`403`).

### 3.3 Exposure & Error Contract

- `GET /api/auth/session` and `GET /api/bootstrap` expose resolved `project_capabilities` (and `session.project_capabilities`).
- Attempting a guarded write without the required capability returns HTTP `403` with machine error code `CAPABILITY_FORBIDDEN` (or `GPU_FORBIDDEN` for GPU submission/access checks).

## 4. Personal & Shared GPU Hard Isolation

`gpu_servers.yaml` is the **authoritative hard upper bound** for configured GPU/compute servers.

### 4.1 Five Server Scopes

| Scope | Who May Discover, Probe, View & Submit | `use_gpu` / `allowed_gpu_servers` Required? |
| --- | --- | --- |
| `owner` (multi-user default) | Server `owner` and org `owner`/`admin` only | No (personal hardware owned by the caller) |
| `users` | Server `owner`, org `owner`/`admin`, plus explicitly listed `allowed_users` / `allowed_teams` | No (explicit user/team ACL) |
| `projects` | Org `owner`/`admin`, or project members of listed `projects` | **Yes** (`use_gpu: true` and matching `allowed_gpu_servers` if set) |
| `project` | Org `owner`/`admin`, or project members when the server is **admin-confirmed** in the project Setup layer | **Yes** (`use_gpu: true` and matching `allowed_gpu_servers` if set) |
| `all` | Org `owner`/`admin`, or project members with `use_gpu: true` | **Yes** (`use_gpu: true` and matching `allowed_gpu_servers` if set) |

### 4.2 Hard Isolation Invariants

1. **Default-Private New Servers**: In multi-user mode, any server in `gpu_servers.yaml` without an explicit `scope` (or newly created without choosing a wider scope) defaults to `scope: owner` rather than `all`.
2. **Setup Bypass Closure**: Project Setup (`project.json` / user-layer registrations) can **only** activate servers explicitly marked `scope: project` (and for non-admins, only when the project layer is confirmed). Writing a server name into a personal or unconfirmed Setup file can **never** bypass `owner`, `users`, or `projects` restrictions.
3. **Actor-Scoped Agent Briefs (`ARK-TASK.md`)**: Agent session startup prompts inject **only** the GPU servers and compute workers allowed for `(projectID, sessionActor)`. Hidden personal GPUs never leak into another collaborator's agent prompt.
4. **GPU Job Ownership & Output Redaction**:
   - Submitting a job (`POST /api/gpu/jobs`, `/api/agent/v1/gpu/jobs`) re-verifies server visibility and submit authorization at submission and dispatch time.
   - Viewing job details/logs or cancelling a job requires being the job owner, an org `owner`/`admin`, or a project `admin`.
   - Non-admin users never receive raw SSH hosts, ports, users, or private script paths for unauthorized servers.
5. **Compute Worker Tunnel Isolation**: Personal compute workers belong to their registering user (`owner`); shared org compute workers require `use_gpu: true` (or org admin).

## 5. Additional Security Boundaries

- **Org Write Guard**: Agent tokens, task-agent tokens, and mobile pairing tokens are blocked from mutating `/api/org/*` endpoints (`403`); organization administration requires an interactive human admin session.
- **Enumeration Closure**:
  - `GET /api/org/projects/{id}` returns only actual project members and the caller's own grant/team grants when called by non-admins without `manage_members`.
  - `GET /api/org/teams` and org overview filter `team_grants` to projects the caller is allowed to read.
- **Read-Scoped POST Probes**: Read-only or self-scoped POST endpoints (such as `/api/gpu/probe`, `/api/gpu/dispatch/prepare`, `/api/skills/setup/discover`, `/api/skills/setup/verify`, `/api/agent-sessions/*/context/validate`) require `"read"` project scope rather than `"write"`, while still enforcing server/actor GPU policies.

## 6. Revision History

| Version | Date | Reference | Summary of Policy Changes |
| --- | --- | --- | --- |
| `v1.0` | `2026-12-08` | `T-0495` / `D-0297` | Initial formal policy: 6 fine-grained project capabilities + `allowed_gpu_servers`, `write` defaults to `use_gpu: false`, org `viewer` hard read-only ceiling, 5-scope GPU server model with multi-user default `owner`, Setup bypass closure, actor-scoped `ARK-TASK.md` GPU brief, job ownership/redaction, and org write/enumeration boundaries. |
