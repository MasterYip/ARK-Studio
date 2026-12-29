# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Reap orphaned `ark-server session-relay` trees owned by a temp dir or binary (T-1157)."""
from __future__ import annotations

import os
import signal
import time
from pathlib import Path
from typing import Callable


def _normalize(raw: str) -> str:
    cleaned = raw.strip()
    if cleaned.endswith(" (deleted)"):
        cleaned = cleaned[: -len(" (deleted)")]
    return os.path.normpath(cleaned) if cleaned else ""


def _path_within(candidate: str, root: str) -> bool:
    norm = _normalize(candidate)
    if not norm or not root:
        return False
    return norm == root or norm.startswith(root + os.sep)


def _flag_values(argv: list[str], flag: str) -> list[str]:
    values: list[str] = []
    prefix = f"{flag}="
    for idx, arg in enumerate(argv):
        if arg == "--":
            break
        if arg == flag and idx + 1 < len(argv):
            values.append(argv[idx + 1])
        elif arg.startswith(prefix):
            values.append(arg[len(prefix) :])
    return values


def _read_stat_ppid_state(proc_entry: Path) -> tuple[int, str] | None:
    try:
        raw = (proc_entry / "stat").read_text(encoding="utf-8", errors="replace")
    except OSError:
        return None
    rparen = raw.rfind(")")
    if rparen < 0:
        return None
    fields = raw[rparen + 1 :].split()
    if len(fields) < 2:
        return None
    try:
        return int(fields[1]), fields[0]
    except ValueError:
        return None


def _ancestor_pids(proc_root: Path, self_pid: int, ppid: int) -> set[int]:
    protected = {self_pid, ppid}
    cur = ppid
    for _ in range(64):
        if cur <= 1:
            break
        st = _read_stat_ppid_state(proc_root / str(cur))
        if st is None:
            break
        parent = st[0]
        if parent <= 1 or parent in protected:
            break
        protected.add(parent)
        cur = parent
    return protected


def _is_alive(pid: int, proc_root: Path, kill_fn: Callable[[int, int], None]) -> bool:
    if pid <= 1:
        return False
    st = _read_stat_ppid_state(proc_root / str(pid))
    if st is not None and st[1] in ("Z", "X"):
        return False
    try:
        kill_fn(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    except OSError:
        return False
    return True


def _collect_descendants_postorder(root_pid: int, children: dict[int, list[int]], protected: set[int]) -> list[int]:
    order: list[int] = []
    seen: set[int] = set()

    def _visit(pid: int) -> None:
        if pid in seen or pid in protected or pid <= 1:
            return
        seen.add(pid)
        for child in children.get(pid, ()):
            _visit(child)
        order.append(pid)

    _visit(root_pid)
    return order


def _target_scope(temp_dir_or_binary: str | Path) -> tuple[str | None, str | None]:
    raw = str(temp_dir_or_binary).strip()
    if not raw or raw in (".", os.sep):
        return (None, None)
    resolved = Path(raw).resolve()
    if resolved == resolved.parent:
        return (None, None)
    norm = os.path.normpath(str(resolved))
    if resolved.is_file() or (not resolved.exists() and resolved.name in ("ark-server", "ark-server.exe")):
        return (None, norm)
    return (norm, None)


def _matches_target_relay(
    entry: Path,
    dir_str: str | None,
    file_str: str | None,
) -> bool:
    try:
        raw_cmd = (entry / "cmdline").read_bytes()
    except OSError:
        return False
    if not raw_cmd:
        return False
    argv = [part.decode("utf-8", errors="replace") for part in raw_cmd.rstrip(b"\x00").split(b"\x00")]
    if len(argv) < 2 or "session-relay" not in argv[1:]:
        return False
    try:
        comm = (entry / "comm").read_text(encoding="utf-8", errors="replace").strip()
    except OSError:
        comm = ""
    try:
        exe = os.readlink(entry / "exe")
    except OSError:
        exe = ""
    norm_exe = _normalize(exe)
    norm_argv0 = _normalize(argv[0]) if argv[0] else ""
    in_exe_dir = dir_str is not None and (_path_within(norm_exe, dir_str) or _path_within(norm_argv0, dir_str))
    is_exact_file = file_str is not None and (norm_exe == file_str or norm_argv0 == file_str)
    if comm != "ark-server" and not in_exe_dir and not is_exact_file:
        return False
    if is_exact_file or in_exe_dir:
        return True
    if dir_str is not None:
        for flag in ("--dir", "--sock"):
            if any(_path_within(val, dir_str) for val in _flag_values(argv, flag)):
                return True
    return False


def reap_temp_session_relays(
    temp_dir_or_binary: str | Path,
    *,
    proc_root: Path | None = None,
    sigterm_wait_s: float = 1.5,
    skip_pids: set[int] | None = None,
    kill_fn: Callable[[int, int], None] | None = None,
) -> list[int]:
    """Terminate `ark-server session-relay` processes (and their descendants) owned by an exact temp dir or binary.

    No-op when `/proc` is unavailable (non-Linux) or the target is empty/root.
    Never signals the current process, its parent, or any ancestor PID.
    """
    proc_dir = proc_root if proc_root is not None else Path("/proc")
    if not proc_dir.is_dir():
        return []
    dir_str, file_str = _target_scope(temp_dir_or_binary)
    if dir_str is None and file_str is None:
        return []

    signer = kill_fn if kill_fn is not None else os.kill
    protected = _ancestor_pids(proc_dir, os.getpid(), os.getppid())
    if skip_pids:
        protected.update(skip_pids)

    children: dict[int, list[int]] = {}
    matched_relays: list[int] = []
    try:
        entries = list(proc_dir.iterdir())
    except OSError:
        return []

    for entry in entries:
        if not entry.name.isdigit():
            continue
        pid = int(entry.name)
        st = _read_stat_ppid_state(entry)
        if st is not None:
            children.setdefault(st[0], []).append(pid)
        if pid <= 1 or pid in protected:
            continue
        if _matches_target_relay(entry, dir_str, file_str):
            matched_relays.append(pid)

    if not matched_relays:
        return []

    ordered: list[int] = []
    seen: set[int] = set()
    for relay_pid in sorted(matched_relays):
        for pid in _collect_descendants_postorder(relay_pid, children, protected):
            if pid not in seen:
                seen.add(pid)
                ordered.append(pid)

    signaled: list[int] = []
    for pid in ordered:
        try:
            signer(pid, signal.SIGTERM)
            signaled.append(pid)
        except OSError:
            pass

    if not signaled:
        return []

    deadline = time.monotonic() + max(0.0, sigterm_wait_s)
    remaining = list(signaled)
    while remaining:
        remaining = [pid for pid in remaining if _is_alive(pid, proc_dir, signer)]
        if not remaining or time.monotonic() >= deadline:
            break
        time.sleep(0.05)

    for pid in remaining:
        try:
            signer(pid, signal.SIGKILL)
        except OSError:
            pass
    return signaled
