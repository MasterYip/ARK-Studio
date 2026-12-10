#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Safely backfill mislabeled dual-stage plan approval outcomes (T-0528).

Before T-0528, approving a plan (``review_kind == "approval"``, status
``review -> active``) fell into the generic non-``done`` branch of
``needsTransition`` and was recorded as ``sent-back`` in:
  - ``review_rounds.outcome``
  - ``activity`` rows with ``action = 'unit.needs'`` (``detail_json.to``)
  - ``unit_tags`` (``needs:sent-back`` instead of ``needs:accepted``)

This script scans one or more ARK project SQLite databases (selected with
positional paths, ``--glob``, or ``ARK_PROJECTS_DIR``; for example
``<projects-dir>/*.ark/ark.sqlite3``) and repairs ONLY genuine mislabeled
approvals where an approval round ended via ``review -> active``, leaving real
approval send-backs (``review -> open``), acceptance send-backs
(``review -> active``), abandoned items, and newer rounds' current tags intact.

Usage:
    python3 scripts/dev/backfill_approval_outcomes.py [--dry-run] [DB_PATH ...]
    python3 scripts/dev/backfill_approval_outcomes.py --apply [DB_PATH ...]
    python3 scripts/dev/backfill_approval_outcomes.py --glob '<projects-dir>/*.ark/ark.sqlite3'
    ARK_PROJECTS_DIR=<projects-dir> python3 scripts/dev/backfill_approval_outcomes.py --apply
"""

from __future__ import annotations

import argparse
from dataclasses import dataclass, field
from datetime import datetime, timezone
import glob
import json
import os
from pathlib import Path
import sqlite3
import sys
from typing import Iterable
from urllib.parse import quote


PROJECTS_DIR_ENV = "ARK_PROJECTS_DIR"
PROJECT_GLOB = "*.ark/ark.sqlite3"
TIME_WINDOW_SECONDS = 5.0


@dataclass
class RoundFix:
    round_id: int
    unit_id: int
    uid: str
    round_num: int
    closed_at: str
    fix_kind: bool
    activity_ids: list[int] = field(default_factory=list)
    fix_unit_tag: bool = False


@dataclass
class DbReport:
    path: str
    skipped_reason: str = ""
    rounds_to_fix: list[RoundFix] = field(default_factory=list)
    real_approval_sendbacks: int = 0
    other_approval_sentbacks: int = 0
    backup_path: str = ""
    applied: bool = False

    @property
    def round_count(self) -> int:
        return len(self.rounds_to_fix)

    @property
    def activity_count(self) -> int:
        return sum(len(r.activity_ids) for r in self.rounds_to_fix)

    @property
    def tag_count(self) -> int:
        return sum(1 for r in self.rounds_to_fix if r.fix_unit_tag)

    @property
    def has_changes(self) -> bool:
        return bool(self.rounds_to_fix)


def _open_readonly(path: Path) -> sqlite3.Connection:
    # Percent-encode the path so '#' and '?' stay part of the filename instead of
    # being parsed as a URI fragment/query by SQLite.
    uri = "file:" + quote(str(path), safe="/") + "?mode=ro"
    con = sqlite3.connect(uri, uri=True, timeout=30.0)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=30000")
    return con


def _parse_json(raw: str | None) -> dict:
    if not raw:
        return {}
    try:
        obj = json.loads(raw)
        return obj if isinstance(obj, dict) else {}
    except (TypeError, ValueError):
        return {}


def _table_exists(con: sqlite3.Connection, name: str) -> bool:
    row = con.execute(
        "SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", (name,)
    ).fetchone()
    return row is not None


def _has_column(con: sqlite3.Connection, table: str, col: str) -> bool:
    return any(
        r["name"] == col for r in con.execute(f"PRAGMA table_info({table})")
    )


def _find_matching_update_status(
    con: sqlite3.Connection, unit_id: int, closed_at: str
) -> str | None:
    rows = con.execute(
        """
        SELECT detail_json FROM activity
        WHERE unit_id = ?
          AND action = 'unit.update'
          AND abs(julianday(at) - julianday(?)) * 86400.0 <= ?
        ORDER BY abs(julianday(at) - julianday(?)), id
        """,
        (unit_id, closed_at, TIME_WINDOW_SECONDS, closed_at),
    ).fetchall()
    for row in rows:
        detail = _parse_json(row["detail_json"])
        status = detail.get("status")
        if isinstance(status, dict) and status.get("from") == "review":
            to_val = status.get("to")
            if isinstance(to_val, str):
                return to_val
    return None


def _find_group_member_decision(
    con: sqlite3.Connection, unit_id: int, closed_at: str
) -> tuple[str | None, str | None]:
    rows = con.execute(
        """
        SELECT detail_json FROM activity
        WHERE unit_id = ?
          AND action = 'review.group.member'
          AND abs(julianday(at) - julianday(?)) * 86400.0 <= ?
        ORDER BY abs(julianday(at) - julianday(?)), id
        """,
        (unit_id, closed_at, TIME_WINDOW_SECONDS, closed_at),
    ).fetchall()
    for row in rows:
        detail = _parse_json(row["detail_json"])
        rk = str(detail.get("review_kind") or "").strip().lower() or None
        outcome = str(detail.get("outcome") or "").strip().lower() or None
        if rk or outcome:
            return rk, outcome
    return None, None


def _find_mislabeled_needs_activities(
    con: sqlite3.Connection, unit_id: int, closed_at: str
) -> list[int]:
    rows = con.execute(
        """
        SELECT id, detail_json FROM activity
        WHERE unit_id = ?
          AND action = 'unit.needs'
          AND abs(julianday(at) - julianday(?)) * 86400.0 <= ?
        ORDER BY abs(julianday(at) - julianday(?)), id
        """,
        (unit_id, closed_at, TIME_WINDOW_SECONDS, closed_at),
    ).fetchall()
    for row in rows:
        detail = _parse_json(row["detail_json"])
        if detail.get("from") == "review" and detail.get("to") == "sent-back":
            # A closed round maps to one closest transition; a genuine send-back
            # of an unrelated item within the same 5s window must stay untouched.
            return [int(row["id"])]
    return []


def _should_fix_unit_tag(
    con: sqlite3.Connection,
    unit_id: int,
    round_num: int,
    closed_at: str,
    matched_activity_ids: list[int],
) -> bool:
    max_round_row = con.execute(
        "SELECT MAX(round) AS max_round FROM review_rounds WHERE unit_id = ?",
        (unit_id,),
    ).fetchone()
    if not max_round_row or int(max_round_row["max_round"]) != round_num:
        return False

    tags = {
        r["tag"]
        for r in con.execute(
            "SELECT tag FROM unit_tags WHERE unit_id = ? AND tag LIKE 'needs:%'",
            (unit_id,),
        )
    }
    if "needs:sent-back" not in tags or "needs:review" in tags:
        return False

    # Do not overwrite the current tag if any later unit.needs transition
    # happened after this round closed.
    later = con.execute(
        """
        SELECT id FROM activity
        WHERE unit_id = ?
          AND action = 'unit.needs'
          AND julianday(at) > julianday(?) + (? / 86400.0)
        LIMIT 1
        """,
        (unit_id, closed_at, TIME_WINDOW_SECONDS),
    ).fetchone()
    if later is not None:
        return False

    # Also check same-timestamp later activity ids (e.g. rapid consecutive transitions).
    if matched_activity_ids:
        max_act_id = max(matched_activity_ids)
        later_id = con.execute(
            """
            SELECT id FROM activity
            WHERE unit_id = ?
              AND action = 'unit.needs'
              AND id > ?
            LIMIT 1
            """,
            (unit_id, max_act_id),
        ).fetchone()
        if later_id is not None:
            return False

    return True


def scan_database(db_path: Path) -> DbReport:
    report = DbReport(path=str(db_path))
    if not db_path.exists():
        report.skipped_reason = "missing"
        return report

    con = _open_readonly(db_path)
    try:
        for required in ("units", "unit_tags", "activity", "review_rounds"):
            if not _table_exists(con, required):
                report.skipped_reason = f"no {required} table"
                return report
        if not _has_column(con, "review_rounds", "kind"):
            report.skipped_reason = "review_rounds has no kind column"
            return report

        rows = con.execute(
            """
            SELECT rr.id, rr.unit_id, u.uid, rr.round, rr.kind, rr.outcome, rr.closed_at
            FROM review_rounds rr
            JOIN units u ON u.id = rr.unit_id
            WHERE rr.outcome = 'sent-back' AND rr.closed_at IS NOT NULL
            ORDER BY rr.unit_id, rr.round, rr.id
            """
        ).fetchall()

        seen_tag_units: set[int] = set()
        for row in rows:
            unit_id = int(row["unit_id"])
            round_id = int(row["id"])
            round_num = int(row["round"])
            kind = str(row["kind"] or "").strip().lower()
            closed_at = str(row["closed_at"])

            to_status = _find_matching_update_status(con, unit_id, closed_at)
            grp_kind, grp_outcome = _find_group_member_decision(
                con, unit_id, closed_at
            )

            is_approval_round = kind == "approval"
            is_group_approval_accept = (
                grp_kind == "approval" and grp_outcome == "accepted"
            )
            is_group_sendback = grp_outcome == "sent-back"

            if not is_approval_round and not is_group_approval_accept:
                continue

            if to_status == "active" and not is_group_sendback:
                act_ids = _find_mislabeled_needs_activities(
                    con, unit_id, closed_at
                )
                fix_tag = (
                    unit_id not in seen_tag_units
                    and _should_fix_unit_tag(
                        con, unit_id, round_num, closed_at, act_ids
                    )
                )
                if fix_tag:
                    seen_tag_units.add(unit_id)
                report.rounds_to_fix.append(
                    RoundFix(
                        round_id=round_id,
                        unit_id=unit_id,
                        uid=str(row["uid"]),
                        round_num=round_num,
                        closed_at=closed_at,
                        fix_kind=not is_approval_round,
                        activity_ids=act_ids,
                        fix_unit_tag=fix_tag,
                    )
                )
            elif is_approval_round:
                if to_status == "open" or is_group_sendback:
                    report.real_approval_sendbacks += 1
                else:
                    report.other_approval_sentbacks += 1
    finally:
        con.close()
    return report


def _backup_database(db_path: Path, backup: Path) -> None:
    """Copy a live WAL database (including uncheckpointed frames) atomically."""
    src = sqlite3.connect(str(db_path), timeout=30.0)
    src.execute("PRAGMA busy_timeout=30000")
    dst = sqlite3.connect(str(backup))
    try:
        with dst:
            src.backup(dst)
    finally:
        dst.close()
        src.close()


def _round_still_needs_fix(con: sqlite3.Connection, item: RoundFix) -> bool:
    """Re-verify a scan result under the write lock (scan -> apply TOCTOU)."""
    row = con.execute(
        "SELECT unit_id, round, kind, outcome, closed_at FROM review_rounds WHERE id=?",
        (item.round_id,),
    ).fetchone()
    if row is None:
        return False
    if (
        int(row["unit_id"]) != item.unit_id
        or int(row["round"]) != item.round_num
        or str(row["closed_at"] or "") != item.closed_at
        or row["outcome"] != "sent-back"
    ):
        return False
    kind = str(row["kind"] or "").strip().lower()
    if item.fix_kind:
        if kind == "approval":
            return False
    elif kind != "approval":
        return False
    if _find_matching_update_status(con, item.unit_id, item.closed_at) != "active":
        return False
    grp_kind, grp_outcome = _find_group_member_decision(
        con, item.unit_id, item.closed_at
    )
    if item.fix_kind:
        return grp_kind == "approval" and grp_outcome == "accepted"
    return grp_outcome != "sent-back"


def apply_report(db_path: Path, report: DbReport) -> None:
    if not report.has_changes:
        return

    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup = db_path.with_name(f"{db_path.name}.bak.{stamp}")
    _backup_database(db_path, backup)
    report.backup_path = str(backup)

    # isolation_level=None: BEGIN IMMEDIATE below is explicit, so the
    # re-verification and every mutation see the same write-locked snapshot.
    con = sqlite3.connect(str(db_path), timeout=30.0, isolation_level=None)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=30000")
    applied_any = False
    try:
        con.execute("BEGIN IMMEDIATE")
        try:
            for item in report.rounds_to_fix:
                if not _round_still_needs_fix(con, item):
                    continue
                if item.fix_kind:
                    con.execute(
                        "UPDATE review_rounds SET kind='approval', outcome='accepted' "
                        "WHERE id=? AND outcome='sent-back'",
                        (item.round_id,),
                    )
                else:
                    con.execute(
                        "UPDATE review_rounds SET outcome='accepted' "
                        "WHERE id=? AND outcome='sent-back'",
                        (item.round_id,),
                    )

                for act_id in item.activity_ids:
                    row = con.execute(
                        "SELECT detail_json FROM activity WHERE id=?",
                        (act_id,),
                    ).fetchone()
                    if row is None:
                        continue
                    detail = _parse_json(row["detail_json"])
                    if (
                        detail.get("from") == "review"
                        and detail.get("to") == "sent-back"
                    ):
                        detail["to"] = "accepted"
                        con.execute(
                            "UPDATE activity SET detail_json=? WHERE id=?",
                            (json.dumps(detail, ensure_ascii=False), act_id),
                        )

                if item.fix_unit_tag and _should_fix_unit_tag(
                    con,
                    item.unit_id,
                    item.round_num,
                    item.closed_at,
                    item.activity_ids,
                ):
                    con.execute(
                        "DELETE FROM unit_tags WHERE unit_id=? AND tag='needs:sent-back'",
                        (item.unit_id,),
                    )
                    con.execute(
                        "INSERT OR IGNORE INTO unit_tags(unit_id, tag) "
                        "VALUES(?, 'needs:accepted')",
                        (item.unit_id,),
                    )
                applied_any = True
            con.execute("COMMIT")
        except BaseException:
            con.execute("ROLLBACK")
            raise
    finally:
        con.close()
    report.applied = applied_any


def resolve_db_paths(
    raw_paths: Iterable[str], glob_patterns: Iterable[str] = ()
) -> list[Path]:
    resolved: list[Path] = []
    for raw in raw_paths:
        matches = sorted(glob.glob(raw))
        if matches:
            resolved.extend(Path(m) for m in matches)
        else:
            resolved.append(Path(raw))
    for pattern in glob_patterns:
        resolved.extend(Path(m) for m in sorted(glob.glob(pattern)))
    unique: list[Path] = []
    seen: set[str] = set()
    for path in resolved:
        key = str(path)
        if key not in seen:
            seen.add(key)
            unique.append(path)
    return unique


def _projects_dir_glob() -> str | None:
    base = os.environ.get(PROJECTS_DIR_ENV, "").strip()
    if not base:
        return None
    return str(Path(base).expanduser() / PROJECT_GLOB)


def run(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description=(
            "Backfill mislabeled plan approval outcomes (review->active "
            "erroneously stored as sent-back) in ARK project SQLite databases."
        )
    )
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument(
        "--dry-run",
        action="store_true",
        help="Scan databases read-only and print planned changes (default).",
    )
    mode.add_argument(
        "--apply",
        action="store_true",
        help="Create timestamped .bak backups and apply fixes in place.",
    )
    parser.add_argument(
        "--verbose",
        action="store_true",
        help="List each individual unit/round that will be updated.",
    )
    parser.add_argument(
        "--glob",
        dest="glob_pattern",
        metavar="PATTERN",
        help=(
            "Glob of SQLite databases; defaults to "
            f"${PROJECTS_DIR_ENV}/{PROJECT_GLOB} when no DB paths are given."
        ),
    )
    parser.add_argument(
        "databases",
        nargs="*",
        help="SQLite DB paths or globs (combined with --glob).",
    )
    args = parser.parse_args(argv)
    apply_changes = bool(args.apply)

    glob_patterns: list[str] = []
    if args.glob_pattern:
        glob_patterns.append(args.glob_pattern)
    elif not args.databases:
        env_glob = _projects_dir_glob()
        if env_glob:
            glob_patterns.append(env_glob)
    if not args.databases and not glob_patterns:
        print(
            "No databases given: pass DB paths, --glob, or set "
            f"{PROJECTS_DIR_ENV} to the projects directory.",
            file=sys.stderr,
        )
        return 2

    db_paths = resolve_db_paths(args.databases, glob_patterns)
    if not db_paths:
        print("No databases matched.", file=sys.stderr)
        return 1

    mode_label = "APPLY" if apply_changes else "DRY-RUN"
    total_dbs_affected = 0
    total_rounds = 0
    total_activities = 0
    total_tags = 0
    total_real_sendbacks = 0
    total_other = 0

    for db_path in db_paths:
        report = scan_database(db_path)
        if report.skipped_reason:
            if args.verbose:
                print(f"[{mode_label}] {report.path}: skipped ({report.skipped_reason})")
            continue

        if apply_changes and report.has_changes:
            apply_report(db_path, report)

        if report.has_changes:
            total_dbs_affected += 1
        total_rounds += report.round_count
        total_activities += report.activity_count
        total_tags += report.tag_count
        total_real_sendbacks += report.real_approval_sendbacks
        total_other += report.other_approval_sentbacks

        if (
            report.has_changes
            or report.real_approval_sendbacks
            or report.other_approval_sentbacks
            or args.verbose
        ):
            status = f" (backup={report.backup_path})" if report.applied else ""
            print(
                f"[{mode_label}] {report.path}: "
                f"rounds={report.round_count}, "
                f"activities={report.activity_count}, "
                f"unit_tags={report.tag_count}, "
                f"untouched_real_sendbacks={report.real_approval_sendbacks}, "
                f"untouched_other={report.other_approval_sentbacks}"
                f"{status}"
            )
            if args.verbose:
                for item in report.rounds_to_fix:
                    print(
                        f"  - {item.uid} round={item.round_num} rr#{item.round_id} "
                        f"activities={item.activity_ids} fix_tag={item.fix_unit_tag} "
                        f"fix_kind={item.fix_kind}"
                    )

    print(
        f"SUMMARY ({mode_label}): scanned={len(db_paths)}, "
        f"affected_dbs={total_dbs_affected}, "
        f"rounds={total_rounds}, "
        f"activities={total_activities}, "
        f"unit_tags={total_tags}, "
        f"untouched_real_sendbacks={total_real_sendbacks}, "
        f"untouched_other={total_other}"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(run())
