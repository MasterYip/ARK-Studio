#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Force graph frame times in WebKitGTK 4.1 (the engine of the Linux desktop app).

Usage: webkit_graph_probe.py WEB_ROOT [NODES ...]   (under xvfb-run)

Serves WEB_ROOT (ark_studio/web) with scripts/dev/graph_bench.html at
/graph_bench.html, opens it in a WebKitGTK view with the desktop app's GPU
settings (webkit.rs: policy ALWAYS, 2D canvas acceleration where present) and
prints one JSON line per graph size: time to settle and the median / 90th
percentile frame time while the layout moves, while the camera pans and while
the hover changes. Set GDK_SCALE=2 for devicePixelRatio 2. Under Xvfb there
is no GPU, so this is the CPU-rendered case (the slow one on Linux).
ARK_PROBE_POLICY=never measures WebKitGTK without compositing (the desktop
app's "Off"; also set WEBKIT_DISABLE_COMPOSITING_MODE=1 as the app does).
"""
import os
import functools
import http.server
import json
import pathlib
import sys
import threading

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import GLib, Gtk, WebKit2  # noqa: E402

root = pathlib.Path(sys.argv[1]).resolve()
sizes = [int(n) for n in sys.argv[2:]] or [10, 90, 400]
bench = pathlib.Path(__file__).with_name("graph_bench.html").read_bytes()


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
server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Handler, directory=str(root)))
threading.Thread(target=server.serve_forever, daemon=True).start()
port = server.server_address[1]

win = Gtk.Window()
win.set_default_size(1280, 800)
view = WebKit2.WebView()
settings = view.get_settings()
gpu = os.environ.get("ARK_PROBE_POLICY", "always") != "never"
settings.set_hardware_acceleration_policy(
    WebKit2.HardwareAccelerationPolicy.ALWAYS if gpu else WebKit2.HardwareAccelerationPolicy.NEVER
)
settings.set_enable_webgl(True)
if settings.find_property("enable-2d-canvas-acceleration") is not None:
    settings.set_property("enable-2d-canvas-acceleration", gpu)
win.add(view)
win.show_all()

pending = list(sizes)
results = []


def next_size():
    if not pending:
        Gtk.main_quit()
        return
    view.load_uri(f"http://127.0.0.1:{port}/graph_bench.html?auto=1&n={pending[0]}")


def on_title(view, _param):
    title = view.get_title() or ""
    if not title.startswith("{"):
        return
    result = json.loads(title)
    result["policy"] = "always" if gpu else "never"
    result["webkitgtk"] = "%d.%d.%d" % (WebKit2.get_major_version(), WebKit2.get_minor_version(), WebKit2.get_micro_version())
    print(json.dumps(result, sort_keys=True), flush=True)
    results.append(result)
    pending.pop(0)
    GLib.idle_add(next_size)


view.connect("notify::title", on_title)
GLib.idle_add(next_size)
GLib.timeout_add_seconds(60 * len(sizes) + 30, Gtk.main_quit)
Gtk.main()
server.shutdown()
if len(results) != len(sizes) or any("error" in r for r in results):
    sys.exit("graph bench did not finish")
