# Unit Metadata, Schema & Status Lifecycle Specification

- **Spec Version**: `v1.0`
- **Last Updated**: `2026-12-08`
- **Schema Version**: `12` (`ark_studio/server/internal/store/schema_gen.go`, generated from `ark_studio/python/arkstudio/db.py`)
- **Scope**: Authoritative data model, `units.meta_json` key registry, reserved `unit_tags` namespaces, status/review/trash lifecycle invariants, provenance & audit trail, and reliability roadmap for project databases (`ark.sqlite3`).

> [!IMPORTANT]
> Every change to `units` columns, `meta_json` reserved keys, reserved tag namespaces, `status` / `review_kind` / `needs:` transitions, soft-delete semantics, or Go-only lazy extension tables **must** update this specification and append an entry to [Revision History](#revision-history).

---

## 1. Core Persistence Schema (`SchemaVersion = 12`)

### 1.1 `units` Table (17 Columns)

| Column | SQLite Type & Default | Semantics & Constraints |
| --- | --- | --- |
| `id` | `INTEGER PRIMARY KEY AUTOINCREMENT` | Internal row ID referenced by all child tables |
| `uid` | `TEXT NOT NULL UNIQUE` | Human-readable prefix + counter (e.g., `T-0497`, `D-0306`, `F-0093`) |
| `type` | `TEXT NOT NULL` | One of 21 canonical types (mirrored to `unit_tags` as `type:<v>`) |
| `title` | `TEXT NOT NULL` | Single-line title (max 240 chars) |
| `body` | `TEXT NOT NULL DEFAULT ''` | Markdown content (max 200,000 chars) |
| `status` | `TEXT NOT NULL DEFAULT 'open'` | One of 8 canonical statuses (mirrored to `unit_tags` as `status:<v>`) |
| `importance` | `TEXT NOT NULL DEFAULT 'p2'` | One of `p0`, `p1`, `p2`, `p3` (mirrored to `unit_tags` as `importance:<v>`) |
| `start_at` | `TEXT` | ISO date `YYYY-MM-DD`; defaults to creation day if unset |
| `end_at` | `TEXT` | ISO date `YYYY-MM-DD`; auto-filled on entering `done` when unset and `today >= start_at` |
| `created_at` | `TEXT NOT NULL` | UTC ISO-8601 creation timestamp |
| `updated_at` | `TEXT NOT NULL` | UTC ISO-8601 last-mutation timestamp |
| `origin` | `TEXT NOT NULL DEFAULT 'manual'` | Provenance string (max 40 chars; e.g. `manual`, `system`, `assistant`, `inbox`, `infohub`, `schedule`, `mind`, `ark-import`) |
| `source_ref` | `TEXT` | Optional external idempotency key (`UNIQUE WHERE source_ref IS NOT NULL`, max 400 chars) |
| `source_title` | `TEXT` | Optional external source label (max 300 chars) |
| `meta_json` | `TEXT NOT NULL DEFAULT '{}'` | Structured JSON object for system/importer metadata (see §2) |
| `archived` | `INTEGER NOT NULL DEFAULT 0` | Soft-delete / recycle bin flag (`0` = live, `1` = in trash; orthogonal to `status='archived'`) |
| `assignee` | `TEXT` | Explicit owning ARK username (nullable); **no `created_by` or `updated_by` column exists yet** |

### 1.2 Companion Core Tables & Go-Only Lazy Extension Tables

- **Core tables in `schema_gen.go` (covered by `change_counter` & `change_log` triggers where rendered)**:
  - `unit_tags`, `unit_links` (carries `created_by`), `unit_media`, `unit_comments` (carries `author`, `kind`, `reply_to`, `resolved_at`, `resolved_by`), `topic_members`, `activity`, `chat_messages`, `counters`, `node_text_history` (`enabled=0` opt-in Git versioning), `node_text_pending`, `meta`, `change_counter`, `change_log`.
- **11 Go-only lazy extension tables** (created lazily in `ark.sqlite3`, currently **outside** `SchemaVersion` and lacking `change_counter` / `change_log` triggers):
  - Review & ownership: `review_rounds`, `review_groups`, `review_group_members`, `review_group_comments`, `unit_assignments`, `owner_action_notices`.
  - Cross-project & agent runtime: `unit_aliases`, `project_media`, `agent_seen`, `agent_messages`, `agent_message_reads`.

---

## 2. `units.meta_json` Key Registry

| Top-Level Key | Owner | Shape | Purpose |
| --- | --- | --- | --- |
| `subgraph` | System (`topicwrites.go`) | `{rule, relations, hidden_links}` | Rule-based Topic subgraph definition |
| `default` | System (`defaulttopics.go`) | `"story" \| "related" \| "method" \| "experiment"` | Marks built-in default topic containers |
| `moved_to` | System (`move.go`) | `{project, project_name, uid, move_id, at}` | Tombstone pointer; write-locks moved source unit |
| `moved_from` | System (`move.go`) | `{project, project_name, uid, move_id, at}` | Provenance on moved destination unit |
| `external_links` | System (`move.go`) | `[{relation, direction, project, project_name, uid, title, move_id}]` | Cross-project links preserved across move |
| `imported_from` | System (`importark.go`) | `{project, project_name, uid, at}` | Provenance on imported unit |
| `inbox` | System (`routes_inbox.go`) | `{id, source, source_ref, source_url, sender, channel, received_at, accepted_by}` | Inbox triage provenance |
| `infohub` | Importer (`infohub.go`) | `{key, kind, status, ...}` | External InfoHub sync metadata |
| `extracted`, `extractor` | Assistant (`assistant.go`) | `bool`, `string` | Automated extraction provenance |

> [!WARNING]
> **Current limitation (`v1.0`)**: `PATCH /api/units/{ref}` replaces `meta_json` wholesale (`unitwrites.go:812-820`) with no reserved-key protection and no payload size limit. Callers **must not** send partial `meta` payloads without preserving existing system keys until Phase 1 hardening lands.

---

## 3. Reserved Tag Namespaces & Dual-Storage Rules

| Namespace | Ownership | Rules |
| --- | --- | --- |
| `type:`, `status:`, `importance:` | Hard-reserved, dual-stored | Exactly one canonical value each; mirrored atomically between `units.*` and `unit_tags` in Go/Python write transactions (no SQLite `CHECK`/trigger guard yet) |
| `needs:` | Server-owned lifecycle | Client-supplied `needs:*` tags are stripped on write; computed by `needsTransition`: pending (`review`, `decision`) and sticky outcomes (`accepted`, `sent-back`, `decided`, `dismissed`) |
| `branch:` *(configurable via `settings.branches.prefix`)* | Line-of-work hierarchy | Path segments validated by `checkLineTags`; supports prefix-tree filtering |
| `marker:` | Icon marker groups | Exclusive groups (`star`, `flag`, `priority`, `progress`, last-write wins) and multi-value `symbol` enforced by `resolveMarkers` |
| `seq:` / `origin:` | Soft conventions | Rule-topic ordering (`seq:<int>`) and legacy origin tags (not synced with `units.origin`) |
| `tag:` | Free-form | Default namespace for unprefixed tags |

---

## 4. Status, Review & Trash Lifecycle

### 4.1 Canonical Vocabularies
- **Types (21)**: `idea`, `question`, `claim`, `evidence`, `story`, `related_work`, `topic`, `method`, `experiment`, `run`, `task`, `milestone`, `artifact`, `resource`, `agent`, `host`, `production`, `outreach`, `decision`, `source`, `note`.
- **Statuses (8)**:
  - Open: `inbox`, `open` *(default)*, `active`, `review`, `blocked`
  - Closed (`ClosedStatuses`): `done`, `abandoned`, `archived`
- **Review stages (`review_kind`)**:
  - `approval` (pre-work plan/design approval): Approve → `active`, Send back → `open`.
  - `acceptance` *(default, delivery acceptance)*: Accept → `done`, Send back → `active`.
  - Agent review entry requires `review_note` (20–500 chars + Markdown anchor when body has headings/anchors; HTTP 422 `REVIEW_NOTE_REQUIRED`).

### 4.2 Ownership & Provenance Resolution
- **Explicit owner (`units.assignee`)**: Defaults on create to `who.creatorAssignee(actor)` (omitted for `system*` and scheduled assistant actors); overwritten if reassigned or cleared.
- **Effective owner (`assignee_effective`, `assignee_from`)**: Own `assignee` if set; otherwise nearest assigned ancestor via BFS over `part_of` links (oldest `unit_links.id` breaks ties).
- **`assignees` (plural)**: Separate concept — `unit_links` with `relation='assigned_to'` targeting unit nodes (e.g., `agent` units), not user accounts.

### 4.3 Recycle Bin (`units.archived`) vs. Status (`status='archived'`)
- `units.archived = 1` means **soft-deleted in Trash**: hidden from normal queries, all `unit_links` detached (up to 1,000 backed up in `activity.detail_json`), `needs:dismissed` set, while `units.status` is left unchanged.
- `units.status = 'archived'` (with `archived = 0`) is a **live closed status** that remains visible and keeps all links.

---

## 5. Audited Reliability Risks (`v1.0` Baseline) & Optimization Roadmap

### 5.1 Audited Risks

| Severity | ID | Finding |
| --- | --- | --- |
| **P0** | `R1` | **`approval` approval misrecorded as `needs:sent-back`**: `needsTransition` (`tags.go:207-216`) does not inspect `review_kind`, so `review → active` on plan approval writes `needs:sent-back` and `review_rounds.outcome='sent-back'`, polluting history, `review_prev`, and stage-2 submission checks. |
| **P0** | `R2` | **Unprotected `meta_json` overwrite**: `UpdateUnit` replaces the entire `meta_json` blob without preserving reserved system keys (`subgraph`, `default`, `moved_*`, `external_links`, `imported_from`, `inbox`, `infohub`) or enforcing a size cap. |
| **P0** | `R3` | **Human audit attribution loss & rollback log pollution**: Web UI writes record `"human:ui"` in `activity.actor` (erasing the authenticated username in multi-user projects), and `unitwrites.go:107-109` appends rolled-back `w.lines` to `logs/activity.jsonl`. |
| **P1** | `R4` | **Recycled units (`archived=1`) remain writable via `PATCH` / Agent API**: `updateUnitTx` checks `refuseMoved` but does not reject `archived=1` units. |
| **P1** | `R5` | **Non-atomic single-unit review decisions**: Web UI splits `POST /comments` and `PATCH /units` across two requests, requiring a 60 s dedup heuristic in `owner_notices.go` and allowing partial failures. |
| **P1** | `R6` | **11 Go-only lazy tables bypass `SchemaVersion` & `change_log`**: Review/assignment/notice mutations do not bump `change_counter` or emit `change_log` deltas. |
| **P1** | `R7` | **Hardcoded `branch:` prefix in Needs/Replies**: `needscards.go:310-316` and `replies.go:145-151` ignore `settings.branches.prefix`. |
| **P2** | `R8` | **Dual-storage & Move/Import drift**: No SQLite `CHECK` constraints on `type`/`status`/`importance`; `move.go`/`importark.go` copy raw `unit_tags` without re-running `normalizeTags`/`resolveMarkers`; `units.origin` is unvalidated free text. |

### 5.2 Prioritized Normalization Roadmap

#### Phase 1 — Zero-Schema-Breakage Reliability Hardening (Recommended Next)
1. **Fix `approval` review outcome (`R1`)**: Make `needsTransition` `review_kind`-aware so `approval` (`review → active`) records `needs:approved` / `outcome='approved'` (or canonical accepted outcome) cleanly instead of `sent-back`.
2. **Protect reserved `meta_json` keys + size guard (`R2`)**: Reject/preserve system keys (`subgraph`, `default`, `moved_to`, `moved_from`, `external_links`, `imported_from`) on generic `CreateUnit`/`UpdateUnit`, support shallow merge (`meta_patch`), cap at 64 KiB, and skip no-op `meta` updates.
3. **Fix multi-user audit trail (`R3`)**: Log `human:<username>` in `activity.actor` for authenticated UI writes; remove rolled-back writes from `logs/activity.jsonl`; record `{from, to}` diffs for `type`, `importance`, `tags`, and dates in `activity.detail_json`.
4. **Guard recycled units & fix `BranchPrefix()` (`R4`, `R7`)**: Reject mutations on `archived=1` units except `restore`/`purge`; replace hardcoded `'branch:%'` with `s.BranchPrefix()`.
5. **Atomic single-unit review endpoint (`R5`)**: Add `POST /api/units/{ref}/review/decide` performing comment + status + `review_rounds` + `owner_action_notices` in one SQLite transaction.
6. **Re-normalize tags on Move/Import (`R8`)**: Run `normalizeTags` + `resolveMarkers` on moved/imported units.

#### Phase 2 — Schema v13 Consolidation
1. Promote the 11 Go-only lazy tables into canonical `db.py` / `schema_gen.go` (`SchemaVersion = 13`) with `change_counter` / `change_log` triggers for rendered tables.
2. Add immutable `created_by TEXT` (and `updated_by TEXT`, `deleted_at TEXT`, `deleted_by TEXT`) on `units` so provenance and trash metadata no longer rely on scanning `activity`.
3. Add SQLite `CHECK` constraints on `units.(type|status|importance)` and move `history.git` commits post-SQLite-commit so rollbacks cannot leave orphan Git commits.
4. Retain closed `review_groups` with `status='closed'` instead of hard-deleting them on close.

---

## Revision History

| Version | Date | Author | Summary |
| --- | --- | --- | --- |
| `v1.0` | `2026-12-08` | `agent:MasterYip` | Initial living specification established from full codebase audit (`SchemaVersion = 12`, `meta_json` registry, reserved tag namespaces, dual-stage review & trash lifecycles, 8 audited reliability risks `R1–R8`, and Phase 1/2 roadmap). |
