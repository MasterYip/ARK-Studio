#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Real headless-Chromium boot, lazy-route, and hot-deploy refresh smoke gate (T-0491).

Launches an ephemeral `ark-server` instance (no external Python deps, pure stdlib CDP),
verifies:
  1. Cold boot completes with 0 JS exceptions and 0 failed `.js`/`.css` module requests.
  2. Simple Mode & Full Mode routes (`#/home`, `#/settings`, `#/settings/projectInfo`,
     `#/map`, `#/editor`, `#/tasks`, `#/sessions`, `#/chat`, `#/overview`) load cleanly,
     Simple Mode hides collapsed Pulse (`display: none`) and hides topbar Inbox.
  3. Hot-deploy asset version roll (`smoke-v1` -> `smoke-v2`): old `?v=smoke-v1` marks
     `X-ARK-Stale-Build: 1`, and refreshing an already-open tab upgrades cleanly to
     `smoke-v2` with 0 `Importing a module script failed` / JS exceptions.
"""
from __future__ import annotations

import argparse
import base64
import glob
import json
import os
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.request


class CDP:
    """Minimal stdlib-only Chrome DevTools Protocol WebSocket client."""

    def __init__(self, ws_url: str) -> None:
        _, rest = ws_url.split("ws://", 1)
        hostport, path = rest.split("/", 1)
        host, port = hostport.split(":")
        self.s = socket.create_connection((host, int(port)), timeout=25)
        key = base64.b64encode(os.urandom(16)).decode()
        req = (
            f"GET /{path} HTTP/1.1\r\nHost: {hostport}\r\nUpgrade: websocket\r\n"
            f"Connection: Upgrade\r\nSec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\n\r\n"
        )
        self.s.sendall(req.encode())
        buf = b""
        while b"\r\n\r\n" not in buf:
            chunk = self.s.recv(4096)
            if not chunk:
                raise EOFError("CDP handshake closed")
            buf += chunk
        self.extra = buf.split(b"\r\n\r\n", 1)[1]
        self.id = 0
        self.events: list[dict] = []

    def _recv_exact(self, n: int) -> bytes:
        while len(self.extra) < n:
            chunk = self.s.recv(65536)
            if not chunk:
                raise EOFError("CDP socket closed")
            self.extra += chunk
        out, self.extra = self.extra[:n], self.extra[n:]
        return out

    def recv_frame(self) -> dict | None:
        while True:
            b1, b2 = self._recv_exact(2)
            opcode = b1 & 0x0F
            ln = b2 & 0x7F
            if ln == 126:
                ln = struct.unpack("!H", self._recv_exact(2))[0]
            elif ln == 127:
                ln = struct.unpack("!Q", self._recv_exact(8))[0]
            mask = self._recv_exact(4) if (b2 & 0x80) else None
            payload = self._recv_exact(ln)
            if mask:
                payload = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
            if opcode == 0x8:
                raise EOFError("CDP close frame")
            if opcode in (0x9, 0xA):
                continue
            return json.loads(payload.decode("utf-8", errors="replace"))

    def send(self, method: str, params: dict | None = None) -> dict:
        self.id += 1
        mid = self.id
        msg = json.dumps({"id": mid, "method": method, "params": params or {}}).encode()
        mask = os.urandom(4)
        hdr = bytearray([0x81])
        n = len(msg)
        if n < 126:
            hdr.append(0x80 | n)
        elif n < 65536:
            hdr.append(0x80 | 126)
            hdr += struct.pack("!H", n)
        else:
            hdr.append(0x80 | 127)
            hdr += struct.pack("!Q", n)
        hdr += mask
        self.s.sendall(bytes(hdr) + bytes(b ^ mask[i % 4] for i, b in enumerate(msg)))
        while True:
            f = self.recv_frame()
            if f and f.get("id") == mid:
                return f
            if f:
                self.events.append(f)

    def eval(self, expr: str):
        r = self.send("Runtime.evaluate", {"expression": expr, "returnByValue": True, "awaitPromise": True})
        return r.get("result", {}).get("result", {}).get("value")

    def drain(self, sec: float = 0.6) -> None:
        self.s.settimeout(0.15)
        end = time.time() + sec
        while time.time() < end:
            try:
                f = self.recv_frame()
                if f:
                    self.events.append(f)
            except socket.timeout:
                pass
        self.s.settimeout(25)

    def close(self) -> None:
        try:
            self.s.close()
        except Exception:
            pass


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def find_chromium() -> str | None:
    env_bin = os.environ.get("ARK_SMOKE_CHROME", "").strip()
    if env_bin and os.path.isfile(env_bin) and os.access(env_bin, os.X_OK):
        return env_bin
    for name in ("chromium", "chromium-browser", "google-chrome", "google-chrome-stable"):
        found = shutil.which(name)
        if found:
            return found
    for pattern in (
        os.path.expanduser("~/.cache/ms-playwright/chromium-*/chrome-linux/chrome"),
        os.path.expanduser("~/.cache/ms-playwright/chromium_headless_shell-*/chrome-linux/headless_shell"),
    ):
        matches = sorted(glob.glob(pattern), reverse=True)
        for m in matches:
            if os.path.isfile(m) and os.access(m, os.X_OK):
                return m
    return None


def start_server(binary: str, root: str, fake_home: str, port: int, asset_ver: str) -> subprocess.Popen:
    env = {
        "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
        "HOME": fake_home,
        "ARK_ASSET_VERSION": asset_ver,
        "ARK_GPU_QUEUE_DISABLED": "1",
    }
    log_path = os.path.join(os.path.dirname(root), f"server-{asset_ver}.log")
    with open(log_path, "w", encoding="utf-8", errors="replace") as log_fh:
        proc = subprocess.Popen(
            [binary, "serve", "--root", root, "--host", "127.0.0.1", "--port", str(port), "--no-gpu-queue"],
            env=env,
            stdout=log_fh,
            stderr=subprocess.STDOUT,
        )
    deadline = time.time() + 12.0
    while time.time() < deadline:
        if proc.poll() is not None:
            out = ""
            try:
                with open(log_path, "r", encoding="utf-8", errors="replace") as rf:
                    out = rf.read()
            except OSError:
                pass
            raise RuntimeError(f"ark-server exited early ({proc.returncode}): {out}")
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/api/health", timeout=0.5) as r:
                if r.status == 200:
                    return proc
        except Exception:
            time.sleep(0.1)
    proc.terminate()
    raise RuntimeError("ark-server did not become healthy within 12s")


def wait_boot_ready(cdp: CDP, timeout_s: float = 25.0) -> dict:
    deadline = time.time() + timeout_s
    last = {}
    while time.time() < deadline:
        cdp.drain(0.25)
        st = cdp.eval(
            """(() => {
              const s = document.getElementById('ark-startup');
              const build = document.querySelector('meta[name="ark-build"]')?.content || '';
              return {
                startupPresent: Boolean(s),
                hasError: Boolean(s && s.classList.contains('has-error')),
                stage: s ? (s.querySelector('.entry-stage')?.textContent || '') : '',
                build,
                topbar: Boolean(document.querySelector('#topbar .top-actions')),
              };
            })()"""
        ) or {}
        last = st
        if st.get("hasError"):
            raise AssertionError(f"Boot screen showed error: {st.get('stage')!r}")
        if not st.get("startupPresent") and st.get("topbar"):
            return st
    raise AssertionError(f"Boot did not finish within {timeout_s}s; last state={last}")


def collect_failures(events: list[dict]) -> list[str]:
    failures = []
    for ev in events:
        m = ev.get("method", "")
        p = ev.get("params", {})
        if m == "Runtime.exceptionThrown":
            details = p.get("exceptionDetails", {})
            desc = details.get("exception", {}).get("description") or details.get("text") or str(details)
            failures.append(f"JS exception: {desc[:300]}")
        elif m == "Runtime.consoleAPICalled" and p.get("type") == "error":
            args = " ".join(str(a.get("value") or a.get("description") or "") for a in p.get("args", []))
            if "session-isolation" not in args:
                failures.append(f"console.error: {args[:300]}")
        elif m == "Network.responseReceived":
            resp = p.get("response", {})
            url = resp.get("url", "")
            status = int(resp.get("status", 0))
            if status >= 400 and ("/js/" in url or "/css/" in url or "/sw.js" in url):
                failures.append(f"HTTP {status} for static asset {url}")
        elif m == "Network.loadingFailed":
            typ = p.get("type", "")
            err = p.get("errorText", "")
            if typ in ("Script", "Stylesheet") and err != "net::ERR_ABORTED":
                failures.append(f"Asset load failed ({typ}): {err}")
    return failures


def main() -> int:
    ap = argparse.ArgumentParser(description="Headless Chromium boot & hot-deploy smoke gate")
    ap.add_argument("--binary", default=os.path.expanduser("~/.local/bin/ark-server"))
    ap.add_argument("--require-browser", action="store_true")
    args = ap.parse_args()

    if not os.path.isfile(args.binary) or not os.access(args.binary, os.X_OK):
        print(f"SKIP: ark-server binary not found at {args.binary}")
        return 0
    chrome_bin = find_chromium()
    if not chrome_bin:
        if args.require_browser:
            print("FAIL: headless Chromium not found", file=sys.stderr)
            return 1
        print("SKIP: headless Chromium not installed on this host")
        return 0

    with tempfile.TemporaryDirectory(prefix="ark-smoke-") as tmp:
        root = os.path.join(tmp, "root")
        fake_home = os.path.join(tmp, "home")
        profile = os.path.join(tmp, "chrome")
        os.makedirs(root)
        os.makedirs(fake_home)
        os.makedirs(profile)
        port = free_port()
        cdp_port = free_port()

        srv = start_server(args.binary, root, fake_home, port, "smoke-v1")
        chrome = subprocess.Popen(
            [
                chrome_bin,
                "--headless=new",
                "--no-sandbox",
                "--disable-gpu",
                "--enable-unsafe-swiftshader",
                f"--remote-debugging-port={cdp_port}",
                f"--user-data-dir={profile}",
                "about:blank",
            ],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        cdp = None
        try:
            ws_url = None
            for _ in range(60):
                try:
                    tabs = json.loads(urllib.request.urlopen(f"http://127.0.0.1:{cdp_port}/json", timeout=0.5).read())
                    for t in tabs:
                        if t.get("type") == "page":
                            ws_url = t["webSocketDebuggerUrl"]
                            break
                    if ws_url:
                        break
                except Exception:
                    time.sleep(0.1)
            if not ws_url:
                raise RuntimeError("Chromium CDP endpoint did not start")

            cdp = CDP(ws_url)
            cdp.send("Runtime.enable")
            cdp.send("Network.enable")
            cdp.send("Page.enable")

            # Phase 1: Cold boot on smoke-v1 + complete onboarding + Simple Mode checks
            cdp.send("Page.navigate", {"url": f"http://127.0.0.1:{port}/"})
            st1 = wait_boot_ready(cdp)
            assert st1.get("build") == "smoke-v1", f"expected build smoke-v1, got {st1}"
            # Load test (T-0816): every declared stylesheet must have attached a
            # CSSStyleSheet; a missing/failed one would leave the boot screen on
            # "Stylesheet unavailable" or silently lose styles.
            style_check = cdp.eval(
                """(() => {
                  const declared = [...document.querySelectorAll('link[data-ark-style]')].map((l) => l.getAttribute('href'));
                  const sheets = [...document.querySelectorAll('link[rel="stylesheet"]')];
                  const css = sheets.filter((l) => /\.css(\?|$)/.test(l.href));
                  return {
                    declared: declared.length,
                    stylesheetLinks: css.length,
                    missing: css.filter((l) => !l.sheet || l.sheet.disabled).map((l) => l.getAttribute('href')),
                  };
                })()"""
            ) or {}
            assert style_check.get("declared", 0) >= 20, f"expected stylesheet declarations: {style_check}"
            assert style_check.get("stylesheetLinks", 0) >= style_check.get("declared", 0), f"stylesheet links not promoted: {style_check}"
            assert not style_check.get("missing"), f"stylesheets failed to load: {style_check.get('missing')}"

            cdp.eval("localStorage.setItem('ark.unifiedOnboarding.v1:local', JSON.stringify({completedAt: Date.now(), tourPending: false})); localStorage.setItem('ark.uiMode.v1:local', 'simple');")
            cdp.send("Page.reload", {"ignoreCache": False})
            wait_boot_ready(cdp)
            cdp.drain(0.6)

            simple_check = cdp.eval(
                """(() => {
                  const topInbox = document.querySelector('#topbar .inbox-top-btn');
                  const pulse = document.querySelector('.ov-top > .ov-cmd.is-summary');
                  const pulseDisplay = pulse ? getComputedStyle(pulse).display : 'none';
                  return { hasTopInbox: Boolean(topInbox), pulseDisplay };
                })()"""
            )
            assert not simple_check["hasTopInbox"], f"Simple Mode must hide topbar inbox button: {simple_check}"
            assert simple_check["pulseDisplay"] == "none", f"Simple Mode collapsed Pulse must be hidden: {simple_check}"

            for hsh in ("#/settings", "#/settings/projectInfo", "#/map", "#/editor", "#/tasks", "#/sessions", "#/chat", "#/home"):
                cdp.eval(f"location.hash = {json.dumps(hsh)};")
                cdp.drain(0.45)

            # Phase 2: Full Mode check
            cdp.eval("localStorage.setItem('ark.uiMode.v1:local', 'full'); location.hash = '#/home';")
            cdp.send("Page.reload", {"ignoreCache": False})
            wait_boot_ready(cdp)
            cdp.drain(0.5)
            has_full_inbox = cdp.eval("Boolean(document.querySelector('#topbar .inbox-top-btn'))")
            assert has_full_inbox, "Full Mode should show topbar inbox button"

            # Phase 3: Hot-deploy version swap (smoke-v1 -> smoke-v2) + stale-build header + refresh
            srv.terminate()
            srv.wait(timeout=15)
            srv = start_server(args.binary, root, fake_home, port, "smoke-v2")

            with urllib.request.urlopen(f"http://127.0.0.1:{port}/js/boot.js?v=smoke-v1", timeout=3) as r:
                assert r.headers.get("X-ARK-Stale-Build") == "1", f"missing X-ARK-Stale-Build header: {dict(r.headers)}"
                assert r.headers.get("X-ARK-Build") == "smoke-v2", f"unexpected X-ARK-Build: {dict(r.headers)}"

            cdp.send("Page.reload", {"ignoreCache": False})
            st2 = wait_boot_ready(cdp)
            assert st2.get("build") == "smoke-v2", f"expected upgraded build smoke-v2, got {st2}"
            style_check2 = cdp.eval(
                """(() => {
                  const sheets = [...document.querySelectorAll('link[rel="stylesheet"]')]
                    .filter((l) => /\.css(\?|$)/.test(l.href));
                  return sheets.filter((l) => !l.sheet || l.sheet.disabled).map((l) => l.getAttribute('href'));
                })()"""
            ) or []
            assert not style_check2, f"stylesheets failed after hot-deploy reload: {style_check2}"
            cdp.eval("location.hash = '#/settings';")
            cdp.drain(0.5)

            failures = collect_failures(cdp.events)
            if failures:
                print("FAIL: Browser boot smoke gate caught errors:", file=sys.stderr)
                for f in failures:
                    print("  -", f, file=sys.stderr)
                return 1

            print("OK: Headless Chromium boot + lazy routes + Simple/Full UI + hot-deploy (smoke-v1 -> smoke-v2) passed with 0 errors.")
            return 0
        finally:
            if cdp:
                cdp.close()
            chrome.terminate()
            srv.terminate()
            try:
                chrome.wait(timeout=5)
            except Exception:
                chrome.kill()
            try:
                srv.wait(timeout=15)
            except Exception:
                srv.kill()


if __name__ == "__main__":
    sys.exit(main())
