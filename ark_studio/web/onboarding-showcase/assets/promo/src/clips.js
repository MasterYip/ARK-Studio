// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// v7: game footage as numbered JPEG frames (assets/clips-v7/<name>/, tools/clips_v7.py).
// A clip keeps its frames as compressed blobs and decodes only the frames a shot asks for:
// shots call `await clip.prepare(i)` from their async prepare(t) before the frame is drawn
// (main.js), then draw the decoded bitmap synchronously in update(t). No <video>, no clock:
// frame n of the film always shows the same footage frame.
const BASE = "assets/clips-v7/";
const cache = new Map();
// at most 12 fetches in flight (thousands of frame requests at once overwhelm the local server)
let active = 0; const waiting = [];
async function limited(f) {
  if (active >= 12) await new Promise((ok) => waiting.push(ok));
  active++;
  try { return await f(); } finally { active--; waiting.shift()?.(); }
}

export class Clip {
  constructor(name) { this.name = name; this.blobs = null; this.bm = new Map(); this.order = []; }
  async load() {
    if (this.blobs) return this;
    const meta = await (await fetch(`${BASE}${this.name}/clip.json`)).json();
    Object.assign(this, { n: meta.n, fps: meta.fps, w: meta.w, h: meta.h });
    this.blobs = await Promise.all([...Array(this.n).keys()].map((i) => limited(async () => {
      const u = `${BASE}${this.name}/f${String(i).padStart(3, "0")}.jpg`;
      for (let k = 0; ; k++) { // a few retries: the loopback server may refuse a burst
        try { const r = await fetch(u); if (!r.ok) throw new Error(`missing ${this.name} frame ${i}`); return await r.blob(); }
        catch (e) { if (k >= 4) throw e; await new Promise((ok) => setTimeout(ok, 200 * (k + 1))); }
      }
    })));
    return this;
  }
  /** Frame index at clip time t (seconds); loops unless hold is set (then it holds the last frame). */
  index(t, { loop = true } = {}) {
    const i = Math.floor(Math.max(0, t) * this.fps + 1e-6);
    return loop ? i % this.n : Math.min(i, this.n - 1);
  }
  /** The two frames around clip time t and the weight of the second: 30 fps footage drawn
   *  in a 60 fps film is blended, so it moves on every film frame instead of every other one.
   *  Holds the last frame at the end (no loop: a clip that restarts inside a shot is a jump). */
  pair(t) {
    const x = Math.max(0, t) * this.fps;
    // native 60 fps footage: the nearest frame, never a blend (a blend of two frames doubles moving edges)
    if (this.fps >= 60) { const i = Math.min(Math.round(x), this.n - 1); return [i, i, 0]; }
    const i = Math.min(Math.floor(x + 1e-6), this.n - 1), j = Math.min(i + 1, this.n - 1);
    return [i, j, i === j ? 0 : x - Math.floor(x + 1e-6)];
  }
  async preparePair(t) { const [i, j] = this.pair(t); await Promise.all([this.prepare(i), this.prepare(j)]); }
  /** Draw the blended frame at clip time t into (x, y, w, h). Returns false if not decoded yet. */
  drawAt(g, t, x, y, w, h) {
    const [i, j, k] = this.pair(t);
    const a = this.bitmap(i), b = this.bitmap(j);
    if (!a) return false;
    g.drawImage(a, x, y, w, h);
    if (b && k > 0.02) { g.save(); g.globalAlpha = k; g.drawImage(b, x, y, w, h); g.restore(); }
    return true;
  }
  async prepare(i) {
    if (this.bm.has(i)) return;
    const b = await createImageBitmap(this.blobs[i]);
    this.bm.set(i, b); this.order.push(i);
    while (this.order.length > 8) { const k = this.order.shift(); if (k !== i) { this.bm.get(k)?.close(); this.bm.delete(k); } }
  }
  /** The decoded frame i, or the nearest decoded one (checks call update() without prepare()). */
  bitmap(i) {
    if (this.bm.has(i)) return this.bm.get(i);
    let best = null, d = 1e9;
    for (const [k, b] of this.bm) if (Math.abs(k - i) < d) { d = Math.abs(k - i); best = b; }
    return best;
  }
}

export function clip(name) {
  if (!cache.has(name)) cache.set(name, new Clip(name).load());
  return cache.get(name);
}

export async function still(name) {
  const r = await fetch(`${BASE}stills/${name}.jpg`);
  if (!r.ok) throw new Error(`missing still ${name}`);
  return createImageBitmap(await r.blob());
}

/** Draw an image into (x, y, w, h) like object-fit: cover (crop the overflow) or contain. */
export function drawFit(g, img, x, y, w, h, mode = "cover") {
  if (!img) return;
  const s = mode === "cover" ? Math.max(w / img.width, h / img.height) : Math.min(w / img.width, h / img.height);
  const dw = img.width * s, dh = img.height * s;
  g.drawImage(img, x + (w - dw) / 2, y + (h - dh) / 2, dw, dh);
}
