# ARK Studio Core Working Mode (Quick Reference)

> Compact quick-reference (~4 KB) for ARK-launched agent sessions (`ARK_WAKE=ark`).
> For full examples, HTTP payloads, or external-agent watcher setup, read `GET /api/agent/v1/docs/agents/working-mode.md` (or specific sections).

## 1. Before Your First Write (C1 / C7)
- Prefer `ark_*` MCP tools when attached (`ark_context_read`, `ark_setup_read`, `ark_rules_read`, `ark_updates_poll`, `ark_unit_*`, `ark_review_submit`, `ark_ask`, `ark_presence`); fall back to `$ARK_URL/api/agent/v1/...` with `Authorization: Bearer $ARKT`, `X-ARK-Project: $ARK_PROJECT`, `X-ARK-Session: $ARK_SESSION_ID`.
- Check `GET /api/agent/v1/context` (or `ark_context_read`), `GET /api/agent/v1/setup` (or `ark_setup_read`), and `GET /api/agent/v1/updates` (or `ark_updates_poll`) before writing.
- Never claim or edit units owned/checked out by another live session unless explicitly asked. Acquire `POST /api/agent/v1/units/<UID>/checkout` before modifying shared tasks and release via `/release` when done.

## 2. Task & Plan Lifecycle (C2 / C3 / C4 / P1)
- **One request = one task unit** (`type: "task"`) with goal, verbatim request, steps, evaluation protocol, decision gates, and timeline.
- Link `part_of` its topic/parent task (and `derived_from` any source question/decision) carrying parent `branch:` tags.
- **Plan approval gate (P1)**: When plan approval applies, submit the task with `status: "review"`, `review_kind: "approval"`, and an anchored `review_note` (20–500 chars with `[text](#heading-slug)`). **Do not edit repo code until approved (`review -> active`).**
- **Progress in body (C3)**: Append dated progress lines to the task body; never log routine status in comments.
- **Deliverables as separate units (C4)**: Store reports/designs as `type: "artifact"` (`F-*`) and verification/test runs as `type: "experiment"` (`X-*`), linked `part_of` and `derived_from` the task.

## 3. Hand-Off, Reviews & Decisions (C5 / C12 / P6)
- **Single unit**: `POST /api/agent/v1/units/<UID>` with `status: "review"`, `review_kind: "approval"|"acceptance"`, and anchored `review_note` (≤ 500 chars).
- **2+ units (P6)**: Submit **ONE** review group via `POST /api/agent/v1/reviews` (`members`, `review_kind`, anchored `review_note`). Never submit separate review requests per unit.
- **Human-only verdict (C5)**: Never set a unit in `review` to `done` yourself.
- **Open questions / choices (C12)**: Record every non-trivial decision as an open `type: "decision"` (`D-*`) unit via `POST /api/agent/v1/ask` (or `ark_ask` / `POST /api/agent/v1/units`) with `## Options` — never ask solely in chat.
- **Replies (C7)**: Always poll `/updates` before your final reply; reply to human comments with `reply_to` and resolve them once addressed.

## 4. Files, Presence & Waking (C8 / C9 / C10 / C13)
- **Files (C10)**: Check `GET /api/agent/v1/setup/paths?unit=<UID>`. Put task deliverables/scripts/renders in `task_folder.path`; edit code only in registered repos/worktrees; scratch goes in the session workspace or OS temp dir. Write absolute paths with device name in ARK.
- **Presence (C9)**: Report `working` / `done` via `POST /api/agent/v1/presence` (or `ark_presence`).
- **Cross-harness child sessions**: Discover harnesses/models/efforts via `ark_providers_list` (or `GET /api/agent/v1/providers`, read-only). List sessions via `ark_sessions_list` / `GET /api/agent/v1/sessions` (and details via `GET /api/agent/v1/sessions/<s_id>`); `GET /api/agent-sessions` is user-only (401). Spawn child sessions via `ark_session_spawn` or `POST /api/agent/v1/sessions` (legacy `POST /api/agent-sessions` also supported): pass `client_request_id` for idempotency; `parent_id` auto-binds to this session (max 8 running children); only `full_access` grants a write-scoped `$ARKT` (`read_only`/`plan` receive read-only tokens, and child `access_mode` is clamped to parent's).
- **Waking (C8)**: In ARK-launched sessions (`ARK_WAKE=ark`), ARK wakes you automatically when people reply or approve — start no watcher process and save no token file.
- **Execute, don't only announce (C13)**: Never end a turn saying "I will now do X" without running tools or recording the exact blocker.
