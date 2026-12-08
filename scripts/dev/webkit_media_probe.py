#!/usr/bin/env python3
# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
"""Plays one video in WebKitGTK 4.1 (the engine of the Linux desktop app).

Usage: webkit_media_probe.py VIDEO plays|fails   (under xvfb-run)

Prints what the page saw (canPlayType for H.264, the error code, the size
and position) and exits 0 when the outcome matches the expectation. CI runs
it without and with the GStreamer decoders the .deb recommends
(.github/workflows/desktop-check.yml).
"""
import json
import pathlib
import sys

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import GLib, Gtk, WebKit2  # noqa: E402

video = pathlib.Path(sys.argv[1]).resolve()
expect = sys.argv[2]

PAGE = """<!doctype html><title>wait</title>
<video id="v" muted playsinline preload="auto" src="%s"></video>
<script>
const v = document.getElementById("v");
let sent = false;
const info = () => ({
  canPlayH264: v.canPlayType('video/mp4; codecs="avc1.42E01E"'),
  errorCode: v.error ? v.error.code : 0,
  readyState: v.readyState, width: v.videoWidth, time: v.currentTime,
});
const done = (event) => { if (!sent) { sent = true; document.title = JSON.stringify({ event, ...info() }); } };
v.addEventListener("error", () => done("error"));
v.addEventListener("timeupdate", () => { if (v.currentTime > 0.3 && v.videoWidth > 0) done("playing"); });
v.play().catch(() => {});
setTimeout(() => done("timeout"), 20000);
</script>""" % video.name

result = {}


def on_title(view, _param):
    title = view.get_title() or ""
    if title.startswith("{"):
        result.update(json.loads(title))
        Gtk.main_quit()


win = Gtk.Window()
win.set_default_size(400, 300)
view = WebKit2.WebView()
settings = view.get_settings()
settings.set_allow_file_access_from_file_urls(True)
settings.set_media_playback_requires_user_gesture(False)
view.connect("notify::title", on_title)
win.add(view)
win.show_all()
view.load_html(PAGE, video.parent.as_uri() + "/")
GLib.timeout_add_seconds(60, Gtk.main_quit)
Gtk.main()

print(json.dumps(result, sort_keys=True))
played = result.get("event") == "playing"
if expect == "plays" and not played:
    sys.exit("expected the video to play")
if expect == "fails" and played:
    sys.exit("expected the video to fail without the decoders")
