#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""The same ARK pages in WebKitGTK (the Linux desktop app's engine), Firefox and Chromium.

Usage (Linux, under xvfb-run; Firefox/Chromium through Playwright for Python):

    browser_compare_probe.py --server ark-server [--engines webkit,webkit-off,firefox,chromium] [--scale 1]

Starts ``ark-server serve`` on a temporary root (the starter demo projects),
adds 400 units with links and one long Markdown note to the PredActor demo,
and measures in each engine (same data, same 1280x800 window):

    home      Home: style recalculation (theme flip) and scrolling the board
    map       Map: frames while the force layout runs, then hovering
    editor    the long note in the editor: scrolling
    timeline  Tasks > Timeline: scrolling
    graph     scripts/dev/graph_bench.html, 400 nodes: frames, force tick (JS
              engine only) and direct draws (canvas only)

``webkit`` is WebKitGTK with the desktop app's GPU settings (policy ALWAYS);
``webkit-off`` without compositing (the app's "Off", and what Auto picks on a
software GL). Each page also runs with ``nobackdrop`` (backdrop-filter off)
when --variants says so. Prints one JSON line per measurement.
Without a GPU (CI) every engine rasterizes on the CPU: the numbers compare
the engines' CPU paths, not a GPU machine.
"""
from __future__ import annotations

import argparse
import functools
import http.server
import json
import os
import pathlib
import random
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PROBE_JS = (HERE / "browser_probe.js").read_text(encoding="utf-8")
WIDTH, HEIGHT = 1280, 800


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def http_json(url, data=None, headers=None, method=None):
    body = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request(url, data=body, method=method or ("POST" if body else "GET"),
                                 headers={"Content-Type": "application/json", **(headers or {})})
    with urllib.request.urlopen(req, timeout=30) as r:
        raw = r.read()
        return json.loads(raw) if raw else {}


def long_markdown() -> str:
    parts = []
    for i in range(1, 121):
        parts.append(f"## Section {i}\n")
        parts.append("This paragraph explains part of the experiment, with **bold**, *italic*, `code` and a "
                     f"[link](https://example.com/{i}). " * 3 + "\n")
        parts.append("- first point\n- second point with more words in it\n  - nested item\n- third point\n")
        if i % 4 == 0:
            parts.append("| metric | value | note |\n|---|---|---|\n" + "".join(f"| m{j} | {j * i} | ok |\n" for j in range(6)))
        if i % 5 == 0:
            parts.append("```python\nfor step in range(10):\n    loss = model(batch)\n    loss.backward()\n```\n")
        if i % 6 == 0:
            parts.append("> A quoted remark that spans a line or two of text in the document.\n")
    return "\n".join(parts)


def seed(base: str) -> dict:
    projects = http_json(base + "/api/projects")
    items = projects.get("projects", projects) if isinstance(projects, dict) else projects
    pred = next(p for p in items if "PredActor" in (p.get("name") or p.get("title") or ""))
    pid = pred.get("id") or pred.get("slug")
    hdr = {"Origin": base, "X-ARK-Project": pid}
    http_json(base + "/api/projects/open", {"id": pid}, {"Origin": base})
    rnd = random.Random(7)
    words = "design review graph render sample budget plan launch paper result dataset robot policy draft notes meeting".split()
    types = ["note", "task", "question", "decision"]
    uids, links = [], 0
    for i in range(400):
        title = " ".join(rnd.choice(words) for _ in range(rnd.randint(2, 6)))
        try:
            out = http_json(base + "/api/units", {"type": types[i % 4], "title": title, "body": f"Seeded unit {i}."}, hdr)
        except Exception as e:  # noqa: BLE001
            print(f"seed: unit {i}: {e}", file=sys.stderr)
            continue
        u = out.get("unit", out)
        uid = u.get("uid") or u.get("id")
        if uids:
            try:
                http_json(base + "/api/links", {"source": uid, "target": rnd.choice(uids), "relation": "part_of"}, hdr)
                links += 1
            except Exception:  # noqa: BLE001
                pass
        uids.append(uid)
    note = http_json(base + "/api/units", {"type": "note", "title": "Long document", "body": long_markdown()}, hdr)
    note_uid = note.get("unit", note).get("uid")
    print(json.dumps({"seeded": len(uids), "links": links, "note": note_uid}), flush=True)
    return {"project": pid, "note": note_uid}


def static_server(web_root: pathlib.Path) -> tuple[http.server.ThreadingHTTPServer, int]:
    bench = (HERE / "graph_bench.html").read_bytes()

    class Handler(http.server.SimpleHTTPRequestHandler):
        def do_GET(self):  # noqa: N802
            if self.path.startswith("/graph_bench.html"):
                self.send_response(200)
                self.send_header("Content-Type", "text/html; charset=utf-8")
                self.send_header("Content-Length", str(len(bench)))
                self.end_headers()
                self.wfile.write(bench)
                return
            super().do_GET()

        def log_message(self, *_args):
            pass

    Handler.extensions_map[".js"] = "text/javascript"
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Handler, directory=str(web_root)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server, server.server_address[1]


def setup_js(project: str) -> str:
    keys = {"ark.theme": "light", "ark.themePref": "light", "ark.loginTheme": "light", "ark.lang": "en"}
    return f"""(() => {{
      localStorage.clear();
      for (const [k, v] of Object.entries({json.dumps(keys)})) localStorage.setItem(k, v);
      for (const user of ["local", "Local user", "local-user"])
        localStorage.setItem("ark.guidance.v3:" + encodeURIComponent(user), JSON.stringify({{status: "dismissed", step: 0}}));
      sessionStorage.setItem("ark.tabProject", {json.dumps(project)});
      return true; }})()"""


def jobs_for(base: str, graph_base: str, info: dict, variants: list[str]) -> list[dict]:
    pages = [
        ("home", "/#/home"),
        ("map", "/#/map"),
        ("editor", "/#/editor/" + urllib.request.quote("unit:" + (info.get("note") or ""), safe="")),
        ("timeline", "/?view=timeline#/tasks"),
    ]
    out = []
    for variant in variants:
        for name, path in pages:
            out.append({"scenario": name, "variant": variant, "setup": base + "/api/health", "url": base + path})
    out.append({"scenario": "graph", "variant": "", "setup": None, "url": graph_base + "/graph_bench.html?n=400"})
    return out


# ----------------------------------------------------------------- workers

def worker_webkit(jobs: list[dict], project: str, policy: str) -> None:
    import gi

    gi.require_version("Gtk", "3.0")
    gi.require_version("WebKit2", "4.1")
    from gi.repository import GLib, Gtk, WebKit2

    manager = WebKit2.UserContentManager()
    try:
        manager.register_script_message_handler("probe")
    except TypeError:  # newer bindings: (name, world_name)
        manager.register_script_message_handler("probe", None)
    view = WebKit2.WebView.new_with_user_content_manager(manager)
    settings = view.get_settings()
    gpu = policy != "never"
    settings.set_hardware_acceleration_policy(WebKit2.HardwareAccelerationPolicy.ALWAYS if gpu else WebKit2.HardwareAccelerationPolicy.NEVER)
    settings.set_enable_webgl(True)
    if settings.find_property("enable-2d-canvas-acceleration") is not None:
        settings.set_property("enable-2d-canvas-acceleration", gpu)
    win = Gtk.Window()
    win.set_default_size(WIDTH, HEIGHT)
    win.add(view)
    win.show_all()
    version = "%d.%d.%d" % (WebKit2.get_major_version(), WebKit2.get_minor_version(), WebKit2.get_micro_version())
    queue = list(jobs)
    state = {"phase": None, "job": None, "timer": 0}

    def run_js(code):
        if hasattr(view, "evaluate_javascript"):
            view.evaluate_javascript(code, -1, None, None, None, None, None)
        else:
            view.run_javascript(code, None, None, None)

    def emit(result):
        job = state["job"]
        print(json.dumps({"engine": "webkit" if gpu else "webkit-off", "webkitgtk": version, **job_meta(job), **result}), flush=True)
        if state["timer"]:
            GLib.source_remove(state["timer"])
            state["timer"] = 0
        GLib.idle_add(next_job)

    def timeout():
        state["timer"] = 0
        emit({"error": "timeout"})
        return False

    def next_job():
        if not queue:
            Gtk.main_quit()
            return False
        state["job"] = job = queue.pop(0)
        state["timer"] = GLib.timeout_add_seconds(150, timeout)
        if job["setup"]:
            state["phase"] = "setup"
            view.load_uri(job["setup"])
        else:
            state["phase"] = "page"
            view.load_uri(job["url"])
        return False

    def on_load(_view, event):
        if event != WebKit2.LoadEvent.FINISHED:
            return
        job = state["job"]
        if state["phase"] == "setup":
            run_js(setup_js(project))
            state["phase"] = "page"
            GLib.timeout_add(200, lambda: (view.load_uri(job["url"]), False)[1])
        elif state["phase"] == "page":
            state["phase"] = "probe"
            opts = json.dumps({"variant": job["variant"]})
            run_js(f"""({PROBE_JS})({json.dumps(job['scenario'])}, {opts}).then(
              (r) => window.webkit.messageHandlers.probe.postMessage(JSON.stringify(r)),
              (e) => window.webkit.messageHandlers.probe.postMessage(JSON.stringify({{error: String(e)}})));""")

    def on_message(_manager, js_result):
        value = js_result.get_js_value() if hasattr(js_result, "get_js_value") else js_result
        try:
            emit(json.loads(value.to_string()))
        except Exception as e:  # noqa: BLE001
            emit({"error": f"bad result: {e}"})

    view.connect("load-changed", on_load)
    manager.connect("script-message-received::probe", on_message)
    GLib.idle_add(next_job)
    Gtk.main()


def worker_playwright(jobs: list[dict], project: str, engine: str, scale: float) -> None:
    from playwright.sync_api import sync_playwright

    with sync_playwright() as p:
        kind = p.firefox if engine == "firefox" else p.chromium
        browser = kind.launch(headless=False)
        try:
            context = browser.new_context(viewport={"width": WIDTH, "height": HEIGHT}, device_scale_factor=scale)
        except Exception:  # noqa: BLE001
            context = browser.new_context(viewport={"width": WIDTH, "height": HEIGHT})
        page = context.new_page()
        page.set_default_timeout(150000)
        for job in jobs:
            try:
                if job["setup"]:
                    page.goto(job["setup"])
                    page.evaluate(setup_js(project))
                page.goto(job["url"])
                result = page.evaluate(f"({PROBE_JS})({json.dumps(job['scenario'])}, {json.dumps({'variant': job['variant']})})")
            except Exception as e:  # noqa: BLE001
                result = {"error": str(e)[:300]}
            print(json.dumps({"engine": engine, "version": browser.version, **job_meta(job), **result}), flush=True)
        browser.close()


def job_meta(job):
    return {"scenario": job["scenario"], "variant": job["variant"]}


# ----------------------------------------------------------------- summary

def summary(path: pathlib.Path) -> None:
    """Median frame times (ms) per page and engine, one table per scale."""
    rows = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line.startswith("{"):
            continue
        r = json.loads(line)
        if "engine" not in r:
            continue
        key = (r.get("dpr"), r["scenario"], r.get("variant") or "")
        if "error" in r:
            cell = "error"
        elif r["scenario"] == "graph":
            cell = f"{r['sim']['frames']['p50']} / tick {r.get('tickMs')} / draw {r.get('drawLoopMs')}"
        elif r["scenario"] == "map":
            cell = f"{r['open']['frames']['p50']} / hover {(r.get('hover') or {}).get('frames', {}).get('p50')}"
        else:
            sc = r.get("scroll") or {}
            fr = (sc.get("down") or {}).get("frames", {}).get("p50", sc.get("skipped", "-"))
            cell = f"{fr} / restyle {(r.get('restyle') or {}).get('p50')}"
        rows.setdefault(key, {})[r["engine"]] = cell
    engines = ["webkit", "webkit-off", "firefox", "chromium"]
    print("| scale | page | variant | " + " | ".join(engines) + " |")
    print("|---|---|---|" + "---|" * len(engines))
    for (dpr, scen, var), cells in sorted(rows.items(), key=lambda kv: (str(kv[0][0]), kv[0][1], kv[0][2])):
        print(f"| {dpr} | {scen} | {var or '-'} | " + " | ".join(str(cells.get(e, "")) for e in engines) + " |")
    print()
    print("scroll pages: frame p50 while scrolling / theme-flip restyle p50; map: frames while the layout runs / while hovering;"
          " graph (400 nodes): frame p50 while settling / one force tick / one direct draw (ms).")


# ----------------------------------------------------------------- main

def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--server", type=pathlib.Path)
    ap.add_argument("--engines", default="webkit,webkit-off,firefox,chromium")
    ap.add_argument("--variants", default="plain,nobackdrop")
    ap.add_argument("--scale", type=float, default=1.0)
    ap.add_argument("--worker")
    ap.add_argument("--jobs")
    ap.add_argument("--project", default="")
    ap.add_argument("--summary", type=pathlib.Path, help="print a Markdown table of a results file and exit")
    args = ap.parse_args()
    if args.summary:
        summary(args.summary)
        return
    if args.worker:
        jobs = json.loads(args.jobs)
        if args.worker in ("webkit", "webkit-off"):
            worker_webkit(jobs, args.project, "never" if args.worker == "webkit-off" else "always")
        else:
            worker_playwright(jobs, args.project, args.worker, args.scale)
        return

    temp = pathlib.Path(tempfile.mkdtemp(prefix="ark-compare-"))
    port = free_port()
    base = f"http://127.0.0.1:{port}"
    env = dict(os.environ, ARK_WEB_ROOT=str(ROOT / "ark_studio" / "web"))
    env.pop("ARK_PUBLIC", None)
    env.pop("ARK_ORG_DB", None)  # T-0827: keep the child on its temporary root
    serve = subprocess.Popen([str(args.server.resolve()), "serve", "--root", str(temp / "data" / "projects"), "--port", str(port)],
                             cwd=temp, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    static, static_port = static_server(ROOT / "ark_studio" / "web")
    try:
        deadline = time.time() + 40
        while True:
            try:
                http_json(base + "/api/health")
                break
            except OSError:
                if time.time() > deadline:
                    raise SystemExit("server did not start")
                time.sleep(0.3)
        info = seed(base)
        jobs = jobs_for(base, f"http://127.0.0.1:{static_port}", info, [v if v != "plain" else "" for v in args.variants.split(",")])
        for engine in args.engines.split(","):
            wenv = dict(os.environ)
            if engine == "webkit-off":
                wenv.update(WEBKIT_DISABLE_COMPOSITING_MODE="1", WEBKIT_DISABLE_DMABUF_RENDERER="1")
            if engine.startswith("webkit") and args.scale != 1:
                wenv["GDK_SCALE"] = str(int(args.scale))
            print(f"== {engine} (scale {args.scale})", flush=True)
            subprocess.run([sys.executable, __file__, "--worker", engine, "--jobs", json.dumps(jobs), "--project", info["project"],
                            "--scale", str(args.scale)], env=wenv, timeout=60 * 30, check=False)
    finally:
        static.shutdown()
        serve.terminate()
        try:
            serve.wait(10)
        except subprocess.TimeoutExpired:
            serve.kill()
        shutil.rmtree(temp, ignore_errors=True)


if __name__ == "__main__":
    main()
