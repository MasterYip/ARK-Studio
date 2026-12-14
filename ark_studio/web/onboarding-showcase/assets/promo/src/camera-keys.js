// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Keyframed camera paths, shared by the film and camera-tool.html so the tool
// shows exactly what the render will do.
//
// A path (the JSON the camera tool copies):
//   { shot: "agents", duration: 11.2, path: "linear" | "spline",
//     keyframes: [{ t, pos: [x, y, z], target: [x, y, z], fov, roll, ease }] }
// t is in seconds from the start of the shot, fov is the vertical field of
// view in degrees, roll is in degrees about the view axis. `ease` shapes the
// segment from this keyframe to the next one.
//
// src/camera-overrides.json holds the paths the film uses instead of its
// built-in camera: one path object, an array of them, an object keyed by shot
// id ({ "agents": {...}, "gpu": {...} }), or {} for none.
import * as THREE from "three";
import { easeInOut, easeOut, easeIn, smooth } from "./lib.js";

export const EASES = {
  linear: (x) => x,
  smooth,                 // smoothstep ease-in-out
  inOutCubic: easeInOut,  // the film's move between framings
  outCubic: easeOut,      // the film's entry (slows into the hold)
  inCubic: easeIn,        // the film's exit (speeds out of the hold)
};

const lerp = (a, b, k) => a + (b - a) * k;
const lerp3 = (a, b, k) => [0, 1, 2].map((i) => lerp(a[i], b[i], k));
// uniform Catmull-Rom through p1..p2 with neighbours p0, p3
const cr = (p0, p1, p2, p3, u) => {
  const u2 = u * u, u3 = u2 * u;
  return 0.5 * (2 * p1 + (-p0 + p2) * u + (2 * p0 - 5 * p1 + 4 * p2 - p3) * u2 + (-p0 + 3 * p1 - 3 * p2 + p3) * u3);
};
const cr3 = (a, b, c, d, u) => [0, 1, 2].map((i) => cr(a[i], b[i], c[i], d[i], u));

/** Camera state of a path at shot time t: {pos, target, fov, roll} (arrays and degrees). */
export function sampleKeys(spec, t) {
  const K = spec.keyframes;
  if (!K || !K.length) return null;
  const pick = (k) => ({ pos: k.pos.slice(), target: k.target.slice(), fov: k.fov, roll: k.roll || 0 });
  if (K.length === 1 || t <= K[0].t) return pick(K[0]);
  if (t >= K[K.length - 1].t) return pick(K[K.length - 1]);
  let i = 0;
  while (t > K[i + 1].t) i++;
  const a = K[i], b = K[i + 1];
  const u = (EASES[a.ease] || EASES.inOutCubic)(Math.min(1, Math.max(0, (t - a.t) / (b.t - a.t || 1))));
  let pos, target;
  if (spec.path === "spline") {
    const p = K[Math.max(0, i - 1)], n = K[Math.min(K.length - 1, i + 2)];
    pos = cr3(p.pos, a.pos, b.pos, n.pos, u);
    target = cr3(p.target, a.target, b.target, n.target, u);
  } else {
    pos = lerp3(a.pos, b.pos, u);
    target = lerp3(a.target, b.target, u);
  }
  return { pos, target, fov: lerp(a.fov, b.fov, u), roll: lerp(a.roll || 0, b.roll || 0, u) };
}

/** Put a camera at a sampled state: look at the target, roll about the view axis, set the fov. */
export function applyCamera(cam, s) {
  cam.position.set(s.pos[0], s.pos[1], s.pos[2]);
  cam.up.set(0, 1, 0);
  cam.lookAt(new THREE.Vector3(s.target[0], s.target[1], s.target[2]));
  if (s.roll) cam.rotateZ(-s.roll * Math.PI / 180);
  if (cam.fov !== s.fov) { cam.fov = s.fov; cam.updateProjectionMatrix(); }
}

/** Check and tidy a pasted path; throws an Error with a short reason. */
export function normalize(spec) {
  if (!spec || typeof spec !== "object" || !Array.isArray(spec.keyframes) || !spec.keyframes.length) throw new Error("缺少 keyframes");
  const num = (v, name) => { if (typeof v !== "number" || !isFinite(v)) throw new Error(name + " 不是数字"); return v; };
  const vec = (v, name) => { if (!Array.isArray(v) || v.length !== 3) throw new Error(name + " 应为 [x, y, z]"); return v.map((x) => num(x, name)); };
  const keyframes = spec.keyframes.map((k, i) => ({
    t: num(k.t, `第 ${i + 1} 帧 t`), pos: vec(k.pos, `第 ${i + 1} 帧 pos`), target: vec(k.target, `第 ${i + 1} 帧 target`),
    fov: num(k.fov ?? 36, `第 ${i + 1} 帧 fov`), roll: num(k.roll ?? 0, `第 ${i + 1} 帧 roll`),
    ease: EASES[k.ease] ? k.ease : "inOutCubic",
  })).sort((a, b) => a.t - b.t);
  return { shot: spec.shot, duration: spec.duration, path: spec.path === "spline" ? "spline" : "linear", keyframes };
}

let overrides = null;
/** The override path for a shot from src/camera-overrides.json, or null (the film's own camera). */
export async function loadOverride(shot) {
  if (!overrides) {
    overrides = fetch(new URL("./camera-overrides.json", import.meta.url), { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : {})).catch(() => ({}));
  }
  const spec = pickShot(await overrides, shot);
  return spec ? normalize(spec) : null;
}

/** The path for a shot out of any of the override formats, or null. */
export function pickShot(data, shot) {
  if (!data || typeof data !== "object") return null;
  const list = Array.isArray(data) ? data
    : data.shot || data.keyframes ? [data]
    : Object.entries(data).map(([id, s]) => (s && typeof s === "object" ? { ...s, shot: id } : null));
  return list.find((s) => s && s.shot === shot) || null;
}
