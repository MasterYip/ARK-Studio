// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared helpers for the promo scenes: deterministic maths, easing, canvas
// textures in ARK's style, UI planes with rounded corners and soft shadows,
// glowing nodes and the ARK mark. Nothing here reads a clock or Math.random.
import * as THREE from "three";

export const C = {
  bg: "#0f141c", bg2: "#0b1017", card: "#1d2532", card2: "#232d3d", lane: "#161d27",
  line: "#273243", ink: "#e8eef6", sub: "#93a2b6", mute: "#6f7d90",
  accent: "#3b82f6", accent2: "#60a5fa", green: "#34d399", amber: "#f59e0b", red: "#ef4444", violet: "#a78bfa",
};
export const TYPE = {
  idea: "#f59e0b", question: "#38bdf8", claim: "#a78bfa", evidence: "#34d399", task: "#60a5fa",
  experiment: "#c084fc", method: "#fb923c", story: "#fb7185", artifact: "#22d3ee", resource: "#4ade80",
  host: "#a3a3a3", source: "#7dd3fc", decision: "#fcd34d", topic: "#6366f1", note: "#cbd5e1",
};
export const AGENTS = [
  { name: "Codex", color: "#c98aa8" },
  { name: "Claude", color: "#c99a6b" },
  { name: "DSH", color: "#6fa3c4" },
  { name: "OpenCode", color: "#9cb36f" },
];
export const FONT = '"HarmonyOS Sans SC","HarmonyOS Sans",sans-serif';
export const MONO = 'Consolas,"Cascadia Mono","Microsoft YaHei UI",monospace';

// ---------------------------------------------------------------- maths
export function rng(seed = 1) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
export const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x));
export const lerp = (a, b, t) => a + (b - a) * t;
/** 0..1 progress of t through [a, b]. */
export const range = (t, a, b) => clamp((t - a) / (b - a));
export const smooth = (x) => x * x * (3 - 2 * x);
export const easeInOut = (x) => (x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2);
export const easeOut = (x) => 1 - Math.pow(1 - x, 3);
export const easeIn = (x) => x * x * x;
// No overshoot anywhere in the film: "settle" eases are plain ease-outs.
export const easeOutBack = (x) => 1 - Math.pow(1 - x, 4);
export const easeOutExpo = (x) => (x >= 1 ? 1 : 1 - Math.pow(2, -10 * x));
/** Fade in over [a, a+fi], hold, fade out over [b-fo, b]. */
export const window_ = (t, a, b, fi = 0.4, fo = 0.4) => Math.min(range(t, a, a + fi), 1 - range(t, b - fo, b));
export function v3(x = 0, y = 0, z = 0) { return new THREE.Vector3(x, y, z); }
export function lerpV(a, b, t, out = new THREE.Vector3()) { return out.copy(a).lerp(b, t); }
/** Smooth deterministic noise in [-1, 1]. */
export function noise1(x, seed = 0) {
  const s = (n) => { const v = Math.sin(n * 127.1 + seed * 311.7) * 43758.5453; return (v - Math.floor(v)) * 2 - 1; };
  const i = Math.floor(x), f = x - i, u = f * f * (3 - 2 * f);
  return lerp(s(i), s(i + 1), u);
}
/** A calmer version of a UI colour: less saturation, slightly darker. */
export function muted(hex, s = 0.68, l = 0.94) {
  const c = new THREE.Color(hex); const h = {}; c.getHSL(h);
  return "#" + c.setHSL(h.h, h.s * s, h.l * l).getHexString();
}
export function hexColor(hex, k = 1) { return new THREE.Color(hex).multiplyScalar(k); }

// ---------------------------------------------------------------- canvas
export function canvas(w, h) {
  const c = document.createElement("canvas");
  c.width = w; c.height = h;
  return [c, c.getContext("2d")];
}
export function roundRect(g, x, y, w, h, r) {
  const rr = Math.max(0, Math.min(r, w / 2, h / 2));
  g.beginPath();
  g.moveTo(x + rr, y); g.arcTo(x + w, y, x + w, y + h, rr); g.arcTo(x + w, y + h, x, y + h, rr);
  g.arcTo(x, y + h, x, y, rr); g.arcTo(x, y, x + w, y, rr); g.closePath();
}
export function texFromCanvas(c) {
  const t = new THREE.CanvasTexture(c);
  t.colorSpace = THREE.SRGBColorSpace;
  t.anisotropy = 8;
  t.generateMipmaps = true;
  t.minFilter = THREE.LinearMipmapLinearFilter;
  return t;
}
export function wrapText(g, text, maxW) {
  const out = [];
  for (const para of String(text).split("\n")) {
    const cjk = /[　-鿿]/.test(para);
    const parts = cjk ? [...para] : para.split(/(\s+)/);
    let line = "";
    for (const p of parts) {
      const next = line + p;
      if (g.measureText(next).width > maxW && line.trim()) { out.push(line.trimEnd()); line = p.trimStart(); } else line = next;
    }
    out.push(line);
  }
  return out;
}

/** A text label as a plane; `height` is the world height of one line. */
export function textPlane(text, { px = 64, weight = 600, color = C.ink, font = FONT, height = 0.5, align = "center",
  pad = 0.35, bg = null, border = null, radius = 0.5, maxWidth = 0 } = {}) {
  const [m, mg] = canvas(4, 4);
  mg.font = `${weight} ${px}px ${font}`;
  const lines = maxWidth ? wrapText(mg, text, maxWidth) : String(text).split("\n");
  const tw = Math.ceil(Math.max(...lines.map((l) => mg.measureText(l).width)));
  const lh = Math.round(px * 1.3), padPx = Math.round(px * pad);
  const [c, g] = canvas(tw + padPx * 2 + 4, lh * lines.length + padPx * 2 * (bg ? 0.6 : 0.3) + 4);
  if (bg) {
    roundRect(g, 1, 1, c.width - 2, c.height - 2, Math.min(c.height / 2, px * radius));
    g.fillStyle = bg; g.fill();
    if (border) { g.strokeStyle = border; g.lineWidth = Math.max(2, px / 22); g.stroke(); }
  }
  g.font = `${weight} ${px}px ${font}`;
  g.fillStyle = color; g.textBaseline = "middle"; g.textAlign = align;
  const x = align === "center" ? c.width / 2 : align === "left" ? padPx : c.width - padPx;
  const top = (c.height - lh * lines.length) / 2;
  lines.forEach((l, i) => g.fillText(l, x, top + lh * (i + 0.5)));
  const tex = texFromCanvas(c);
  const worldH = height * (c.height / lh);
  const mat = new THREE.MeshBasicMaterial({ map: tex, transparent: true, depthWrite: false, toneMapped: false });
  const mesh = new THREE.Mesh(new THREE.PlaneGeometry(worldH * c.width / c.height, worldH), mat);
  mesh.userData.aspect = c.width / c.height;
  return mesh;
}

// ---------------------------------------------------------------- UI planes
const UI_VERT = `varying vec2 vUv; void main(){ vUv = uv; gl_Position = projectionMatrix * modelViewMatrix * vec4(position,1.0); }`;
const UI_FRAG = `
uniform sampler2D map; uniform vec4 crop; uniform vec2 size; uniform float radius; uniform float opacity;
uniform vec3 border; uniform float borderW; uniform float dim; uniform vec3 tint; uniform float tintK;
uniform float lodBias;
varying vec2 vUv;
float rbox(vec2 p, vec2 b, float r){ vec2 q = abs(p) - b + r; return length(max(q,0.0)) + min(max(q.x,q.y),0.0) - r; }
void main(){
  vec2 p = (vUv - 0.5) * size;
  float d = rbox(p, size * 0.5, radius);
  float aa = fwidth(d);
  float a = 1.0 - smoothstep(-aa, aa, d);
  vec2 uv = crop.xy + vec2(vUv.x, 1.0 - vUv.y) * crop.zw; uv.y = 1.0 - uv.y;
  vec4 c = texture2D(map, uv, lodBias);
  vec3 col = c.rgb * (1.0 - dim);
  col = mix(col, tint, tintK);
  float edge = 1.0 - smoothstep(0.0, borderW + aa, abs(d + borderW * 0.5));
  col = mix(col, border, edge * step(0.0001, borderW));
  gl_FragColor = vec4(col, a * opacity * c.a);
  #include <colorspace_fragment>
}`;

/**
 * A rounded UI plane. `crop` is [x, y, w, h] in 0..1 of the texture (top-left
 * origin). `width` is the world width; height follows the cropped aspect.
 */
export function uiPlane(tex, { width = 10, crop = [0, 0, 1, 1], radius = 0.12, border = C.line, borderW = 0.02, aspect = null, lodBias = -0.65 } = {}) {
  const img = tex.image;
  const asp = aspect || (img.width * crop[2]) / (img.height * crop[3]);
  const w = width, h = width / asp;
  const mat = new THREE.ShaderMaterial({
    uniforms: {
      map: { value: tex }, crop: { value: new THREE.Vector4(...crop) }, size: { value: new THREE.Vector2(w, h) },
      radius: { value: radius }, opacity: { value: 1 }, border: { value: new THREE.Color(border) }, borderW: { value: borderW },
      dim: { value: 0 }, tint: { value: new THREE.Color(C.green) }, tintK: { value: 0 }, lodBias: { value: lodBias },
    },
    vertexShader: UI_VERT, fragmentShader: UI_FRAG, transparent: true, depthWrite: true,
  });
  const mesh = new THREE.Mesh(new THREE.PlaneGeometry(w, h), mat);
  mesh.userData.w = w; mesh.userData.h = h;
  return mesh;
}
/** Local position on a ui plane for a pixel-normalized point (0..1, top-left). */
export function planePoint(plane, u, v, z = 0) {
  return new THREE.Vector3((u - 0.5) * plane.userData.w, (0.5 - v) * plane.userData.h, z);
}

let shadowTex = null;
function getShadowTex() {
  if (shadowTex) return shadowTex;
  const [c, g] = canvas(256, 256);
  g.filter = "blur(26px)";
  g.fillStyle = "rgba(0,0,0,1)";
  roundRect(g, 52, 52, 152, 152, 18); g.fill();
  shadowTex = new THREE.CanvasTexture(c);
  return shadowTex;
}
/** A soft blurred shadow for a w x h panel; add it behind the panel. */
export function softShadow(w, h, opacity = 0.55) {
  const mat = new THREE.MeshBasicMaterial({ map: getShadowTex(), transparent: true, opacity, depthWrite: false, color: 0x000000 });
  const k = 256 / 152;
  const mesh = new THREE.Mesh(new THREE.PlaneGeometry(w * k, h * k), mat);
  mesh.renderOrder = -1;
  return mesh;
}
/**
 * A lifted layer: a panel plus its shadow. `lift` 0..1 moves the panel up by
 * `height` and spreads the shadow. Returns a group with .panel and .setLift().
 */
export function lifted(panel, { height = 0.6, shadow = 0.6 } = {}) {
  const grp = new THREE.Group();
  const sh = softShadow(panel.userData.w, panel.userData.h, shadow);
  grp.add(sh, panel);
  grp.panel = panel; grp.shadow = sh;
  grp.setLift = (k) => {
    panel.position.z = 0.02 + height * k;
    sh.position.set(0.12 * k * height, -0.25 * k * height, 0.005);
    sh.scale.setScalar(1 + 0.08 * k);
    sh.material.opacity = shadow * (0.35 + 0.65 * k);
  };
  grp.setLift(0);
  return grp;
}
/** Set opacity on every material under obj, scaled by the material's base. */
export function setOpacity(obj, k) {
  obj.traverse((o) => {
    const m = o.material;
    if (!m) return;
    for (const mm of Array.isArray(m) ? m : [m]) {
      if (mm.userData.base === undefined) mm.userData.base = mm.uniforms?.opacity ? mm.uniforms.opacity.value : mm.opacity;
      if (mm.uniforms?.opacity) mm.uniforms.opacity.value = mm.userData.base * k;
      else { mm.opacity = mm.userData.base * k; mm.transparent = true; }
    }
  });
  obj.visible = k > 0.001;
}

// ---------------------------------------------------------------- glow
let glowTex = null;
export function getGlowTex() {
  if (glowTex) return glowTex;
  const [c, g] = canvas(128, 128);
  const grd = g.createRadialGradient(64, 64, 0, 64, 64, 64);
  grd.addColorStop(0, "rgba(255,255,255,1)");
  grd.addColorStop(0.18, "rgba(255,255,255,.55)");
  grd.addColorStop(0.45, "rgba(255,255,255,.12)");
  grd.addColorStop(1, "rgba(255,255,255,0)");
  g.fillStyle = grd; g.fillRect(0, 0, 128, 128);
  glowTex = new THREE.CanvasTexture(c);
  return glowTex;
}
export function glowSprite(color, size = 1, intensity = 1.6) {
  const mat = new THREE.SpriteMaterial({ map: getGlowTex(), color: hexColor(color, intensity), blending: THREE.AdditiveBlending,
    transparent: true, depthWrite: false });
  const s = new THREE.Sprite(mat);
  s.scale.setScalar(size);
  return s;
}
const SPHERE = new THREE.SphereGeometry(1, 24, 16);
const RING = new THREE.RingGeometry(1.25, 1.45, 48);
/** A graph node: bright core, faint ring, glow. Scale with .scale. */
export function node(color, { r = 0.22, core = 0.92 } = {}) {
  // Flat disc with a thin ring, as in the ARK graph; no halo.
  const grp = new THREE.Group();
  color = muted(color);
  const coreM = new THREE.Mesh(SPHERE, new THREE.MeshBasicMaterial({ color: hexColor(color, Math.min(1, core)), transparent: true }));
  coreM.scale.setScalar(r);
  const ring = new THREE.Mesh(RING, new THREE.MeshBasicMaterial({ color: hexColor(color, 0.75), transparent: true, side: THREE.DoubleSide, depthWrite: false }));
  ring.scale.setScalar(r);
  const g = glowSprite(color, r, 0); // kept for callers that recolour it; never shown
  g.visible = false;
  grp.add(g, coreM, ring);
  grp.core = coreM; grp.ring = ring; grp.glow = g;
  return grp;
}
/** Presence marker: a coloured ring around a node with the agent's name. */
export function presence(agent, { r = 0.5 } = {}) {
  const grp = new THREE.Group();
  const ring = new THREE.Mesh(new THREE.RingGeometry(r, r + 0.07, 64),
    new THREE.MeshBasicMaterial({ color: hexColor(agent.color, 1), transparent: true, side: THREE.DoubleSide, depthWrite: false }));
  const badge = textPlane(agent.name, { px: 44, weight: 700, color: "#0b1017", bg: agent.color, height: 0.26, pad: 0.45 });
  badge.position.set(r + 0.1 + badge.geometry.parameters.width / 2, r + 0.12, 0.02);
  // a small cursor triangle, as in multi-user editors
  const tri = new THREE.Shape([new THREE.Vector2(0, 0), new THREE.Vector2(0, -0.34), new THREE.Vector2(0.24, -0.24)]);
  const cursor = new THREE.Mesh(new THREE.ShapeGeometry(tri), new THREE.MeshBasicMaterial({ color: hexColor(agent.color, 1), transparent: true }));
  cursor.position.set(r * 0.72, r * 0.95, 0.03);
  grp.add(ring, badge, cursor);
  grp.ring = ring; grp.badge = badge;
  return grp;
}

/** Dynamic line segments between pairs of points; call .set(pairs, colors). */
export class Links extends THREE.LineSegments {
  constructor(max = 512, { opacity = 0.5 } = {}) {
    opacity *= 0.7;
    const geo = new THREE.BufferGeometry();
    geo.setAttribute("position", new THREE.BufferAttribute(new Float32Array(max * 6), 3));
    geo.setAttribute("color", new THREE.BufferAttribute(new Float32Array(max * 6), 3));
    super(geo, new THREE.LineBasicMaterial({ vertexColors: true, transparent: true, opacity, blending: THREE.AdditiveBlending, depthWrite: false }));
    this.max = max; this.frustumCulled = false;
  }
  /** segs: [{a: Vector3, b: Vector3, ca: Color, cb: Color}] */
  set(segs) {
    const p = this.geometry.attributes.position.array, c = this.geometry.attributes.color.array;
    const n = Math.min(segs.length, this.max);
    for (let i = 0; i < n; i++) {
      const s = segs[i], o = i * 6;
      p[o] = s.a.x; p[o + 1] = s.a.y; p[o + 2] = s.a.z; p[o + 3] = s.b.x; p[o + 4] = s.b.y; p[o + 5] = s.b.z;
      c[o] = s.ca.r; c[o + 1] = s.ca.g; c[o + 2] = s.ca.b; c[o + 3] = s.cb.r; c[o + 4] = s.cb.g; c[o + 5] = s.cb.b;
    }
    this.geometry.setDrawRange(0, n * 2);
    this.geometry.attributes.position.needsUpdate = true;
    this.geometry.attributes.color.needsUpdate = true;
  }
}

/** Particle trail: a fixed number of glow sprites placed along recent positions. */
export class Trail extends THREE.Group {
  constructor(color, n = 24, size = 0.5) {
    super();
    this.items = [];
    n = 0; // no trails: motion is carried by the object itself
    for (let i = 0; i < n; i++) {
      const s = glowSprite(color, size * (1 - i / n) + 0.05, 1.4 * (1 - i / n));
      this.items.push(s); this.add(s);
    }
  }
  /** pos(t) gives the head position at time t; sample back in time by dt. */
  place(posAt, t, dt = 0.025) {
    this.items.forEach((s, i) => s.position.copy(posAt(t - i * dt)));
  }
}

// ---------------------------------------------------------------- ARK mark
/** The two-triangle ARK mark (from brand/ark-mark.svg), extruded. Returns {group, left, right}. */
export function arkMark({ depth = 6, scale = 0.06 } = {}) {
  // SVG units: apex (50,8), gap of 4 along x=50 down to y=62.
  const yAt = (x) => 8 + ((50 - x) / 45) * 78; // left outer edge y at x
  const leftPts = [[48, yAt(48)], [5, 86], [42, 86], [50, 62], [48, 62]];
  const mk = (pts, color, mirror) => {
    const shape = new THREE.Shape(pts.map(([x, y]) => new THREE.Vector2((mirror ? 100 - x : x) - 50, 50 - y)));
    const geo = new THREE.ExtrudeGeometry(shape, { depth, bevelEnabled: true, bevelThickness: 0.8, bevelSize: 0.6, bevelSegments: 3 });
    geo.translate(0, 0, -depth / 2);
    const front = new THREE.MeshStandardMaterial({ color: new THREE.Color(color), emissive: hexColor(color, 0.55),
      metalness: 0.25, roughness: 0.32, transparent: true });
    const m = new THREE.Mesh(geo, front);
    m.scale.setScalar(scale);
    return m;
  };
  const left = mk(leftPts, "#1d4ed8", false);
  const right = mk(leftPts, "#2563eb", true);
  const group = new THREE.Group();
  group.add(left, right);
  return { group, left, right };
}

// ---------------------------------------------------------------- force layout
/** Deterministic 3D force layout. nodes: [{id}], links: [[i, j]]. Returns Vector3[]. */
export function forceLayout(n, links, { seed = 7, iters = 400, spread = 6, flat = 0.6 } = {}) {
  const r = rng(seed);
  const pos = Array.from({ length: n }, () => v3((r() - 0.5) * spread, (r() - 0.5) * spread, (r() - 0.5) * spread * flat));
  const vel = pos.map(() => v3());
  const d = v3();
  for (let it = 0; it < iters; it++) {
    const alpha = 1 - it / iters;
    for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) {
      d.subVectors(pos[i], pos[j]);
      const l2 = Math.max(0.05, d.lengthSq());
      d.multiplyScalar((1.6 * alpha) / l2);
      vel[i].add(d); vel[j].sub(d);
    }
    for (const [a, b] of links) {
      d.subVectors(pos[b], pos[a]);
      const l = d.length() || 1;
      d.multiplyScalar(((l - 1.6) / l) * 0.08);
      vel[a].add(d); vel[b].sub(d);
    }
    for (let i = 0; i < n; i++) {
      vel[i].add(pos[i].clone().multiplyScalar(-0.012));
      vel[i].z *= flat;
      pos[i].add(vel[i].multiplyScalar(0.55));
    }
  }
  const c = pos.reduce((a, p) => a.add(p), v3()).multiplyScalar(1 / n);
  pos.forEach((p) => p.sub(c));
  return pos;
}

// ---------------------------------------------------------------- camera
/** Set a camera from a shot description {pos, look, fov?, roll?}. */
export function aim(cam, pos, look, roll = 0) {
  cam.position.copy(pos);
  cam.up.set(Math.sin(roll), Math.cos(roll), 0);
  cam.lookAt(look);
}
/** Interpolate between keyed camera poses: keys [{t, pos, look}], eased. */
export function camPath(keys, t, ease = easeInOut) {
  if (t <= keys[0].t) return { pos: keys[0].pos.clone(), look: keys[0].look.clone() };
  for (let i = 0; i < keys.length - 1; i++) {
    const a = keys[i], b = keys[i + 1];
    if (t <= b.t) {
      const k = ease(range(t, a.t, b.t));
      return { pos: lerpV(a.pos, b.pos, k), look: lerpV(a.look, b.look, k) };
    }
  }
  const z = keys[keys.length - 1];
  return { pos: z.pos.clone(), look: z.look.clone() };
}
/** Gentle hand-held drift so static holds still feel alive. */
export function drift(t, amp = 0.08, seed = 1) {
  return v3(noise1(t * 0.35, seed) * amp, noise1(t * 0.3, seed + 3) * amp * 0.7, noise1(t * 0.25, seed + 7) * amp * 0.5);
}

/** A small flat dot (normal blending), for data moving along a link. */
export function dot(color = "#93a2b6", size = 0.12, opacity = 0.8) {
  const m = new THREE.Mesh(new THREE.CircleGeometry(size / 2, 20), new THREE.MeshBasicMaterial({ color, transparent: true, opacity, depthWrite: false }));
  m.material.userData.base = opacity;
  return m;
}

/** Agent badge in the presence style: solid disc, thin white ring, initial. */
export function agentBadge(agent, { r = 0.16 } = {}) {
  const g = new THREE.Group();
  const disc = new THREE.Mesh(new THREE.CircleGeometry(r, 40), new THREE.MeshBasicMaterial({ color: agent.color, transparent: true }));
  const ring = new THREE.Mesh(new THREE.RingGeometry(r, r * 1.14, 48), new THREE.MeshBasicMaterial({ color: 0xe8eef6, transparent: true, opacity: 0.85, depthWrite: false }));
  ring.material.userData.base = 0.85;
  const ini = textPlane(agent.name[0], { px: 64, weight: 700, color: "#0f141c", height: r * 0.95, pad: 0.1 });
  ini.position.z = 0.005;
  g.add(disc, ring, ini);
  return g;
}

/** A faint click ring (replaces glow highlights). Scale it; opacity is capped low. */
export function pressRing(color = "#cfe0ff") {
  const m = new THREE.Mesh(new THREE.RingGeometry(0.47, 0.5, 64), new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0, depthWrite: false, side: THREE.DoubleSide }));
  const mat = m.material;
  let o = 0;
  Object.defineProperty(mat, "opacity", { get: () => o, set: (v) => { o = Math.min(0.35, v * 0.4); } });
  return m;
}

// ---------------------------------------------------------------- force layout (ARK's model)
// A port of stepForce in ark_studio/web/js/graph-core.js (pairwise repulsion,
// spring links, gravity to the origin, velocity damping, a velocity clamp),
// in world units at `scale` px per unit, plus a simple collision pass.
// One step per video frame; deterministic.
export const ARK_FORCE = { repulsion: 3286.064, gravity: 0.011506, damping: 0.3, spring: 0.02 };

export class ForceSim {
  constructor({ scale = 40, gravity = ARK_FORCE.gravity, repulsion = ARK_FORCE.repulsion, damping = ARK_FORCE.damping, bounds = null } = {}) {
    this.bounds = bounds; // {x0, x1, y0, y1}: nodes stay inside the panel
    this.s = scale;
    this.rep = repulsion / scale ** 3;
    this.minD2 = 64 / scale ** 2;
    this.vmax = 30 / scale;
    this.g = gravity; this.damp = damping;
    this.nodes = []; this.links = [];
  }
  add(n) { this.nodes.push({ vx: 0, vy: 0, r: 0.15, fixed: false, ...n }); return this.nodes.length - 1; }
  link(a, b, k = 1) { this.links.push({ a, b, k: ARK_FORCE.spring * k }); }
  step() {
    const N = this.nodes;
    for (let i = 0; i < N.length; i++) for (let j = i + 1; j < N.length; j++) {
      const a = N[i], b = N[j];
      let dx = a.x - b.x, dy = a.y - b.y, d2 = dx * dx + dy * dy;
      if (d2 < 1e-9) { const ang = (i * 31 + j) * 2.399963; dx = -Math.cos(ang) * 1e-3; dy = -Math.sin(ang) * 1e-3; d2 = 1e-6; }
      const f = this.rep / (Math.max(this.minD2, d2) * Math.sqrt(d2));
      a.vx += dx * f; a.vy += dy * f; b.vx -= dx * f; b.vy -= dy * f;
    }
    for (const a of N) { a.vx -= a.x * this.g; a.vy -= a.y * this.g; }
    for (const l of this.links) {
      const a = N[l.a], b = N[l.b];
      const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1e-6;
      const f = d * l.k;
      a.vx += dx / d * f; a.vy += dy / d * f; b.vx -= dx / d * f; b.vy -= dy / d * f;
    }
    for (const n of N) {
      if (n.fixed) { n.vx = n.vy = 0; continue; }
      n.vx = Math.max(-this.vmax, Math.min(this.vmax, n.vx * (1 - this.damp)));
      n.vy = Math.max(-this.vmax, Math.min(this.vmax, n.vy * (1 - this.damp)));
      n.x += n.vx; n.y += n.vy;
    }
    // collisions: keep discs (plus a small margin) apart
    for (let i = 0; i < N.length; i++) for (let j = i + 1; j < N.length; j++) {
      const a = N[i], b = N[j];
      const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1e-6, m = a.r + b.r + 0.14;
      if (d >= m) continue;
      const push = (m - d) / 2;
      const ux = dx / d, uy = dy / d;
      if (!a.fixed) { a.x -= ux * push * (b.fixed ? 2 : 1); a.y -= uy * push * (b.fixed ? 2 : 1); }
      if (!b.fixed) { b.x += ux * push * (a.fixed ? 2 : 1); b.y += uy * push * (a.fixed ? 2 : 1); }
    }
    if (this.bounds) {
      const { x0, x1, y0, y1 } = this.bounds;
      for (const n of N) {
        if (n.x < x0 + n.r) { n.x = x0 + n.r; n.vx = Math.abs(n.vx) * 0.3; }
        if (n.x > x1 - n.r) { n.x = x1 - n.r; n.vx = -Math.abs(n.vx) * 0.3; }
        if (n.y < y0 + n.r) { n.y = y0 + n.r; n.vy = Math.abs(n.vy) * 0.3; }
        if (n.y > y1 - n.r) { n.y = y1 - n.r; n.vy = -Math.abs(n.vy) * 0.3; }
      }
    }
  }
}

// ---------------------------------------------------------------- camera grammar
/**
 * Oblique in, ease to a near-frontal view (`tilt`: yaw and pitch of about
 * 10-20 degrees, so the planes still read as 3D), hold nearly still while the
 * step plays, ease out to oblique. `stops`: [{t, at: Vector3, dist}] frontal framings (the
 * camera looks straight down -z at `at` from `dist`); between stops it moves
 * straight-on with an ease. `from` / `to`: entry and exit offsets (oblique
 * directions, e.g. from the top left). The entry eases out (slows as it
 * becomes frontal); the exit eases in.
 */
export function frontal(t, { stops, from, to, inEnd, outStart, end, drift: dr = 0.02, seed = 1, tilt = [0, 0], oblique = 0.85 }) {
  let i = 0;
  while (i < stops.length - 1 && t >= stops[i + 1].t) i++;
  const s0 = stops[i], s1 = stops[Math.min(i + 1, stops.length - 1)];
  const k = s1 === s0 ? 0 : easeInOut(range(t, s0.t, s1.t));
  const at = s0.at.clone().lerp(s1.at, k);
  const dist = s0.dist + (s1.dist - s0.dist) * k;
  const kin = 1 - (1 - Math.pow(1 - range(t, 0, inEnd), 3));
  const kout = Math.pow(range(t, outStart, end), 3);
  // the hold is not strictly frontal: a gentle tilt (yaw, pitch in degrees, about 10-20)
  const view = new THREE.Vector3(0, 0, dist)
    .applyAxisAngle(new THREE.Vector3(1, 0, 0), -tilt[1] * Math.PI / 180)
    .applyAxisAngle(new THREE.Vector3(0, 1, 0), tilt[0] * Math.PI / 180);
  const pos = at.clone().add(view)
    .addScaledVector(from, kin * oblique).addScaledVector(to, kout * oblique)
    .add(new THREE.Vector3(Math.sin(t * 0.37 + seed) * dr, Math.sin(t * 0.29 + seed * 2) * dr, 0));
  return { pos, look: at, dist };
}

/** World corners of a rect given as fractions [x, y, w, h] of a UI plane (its crop space). */
export function planeRect(plane, origin, r, z) {
  const pts = [[r[0], r[1]], [r[0] + r[2], r[1]], [r[0] + r[2], r[1] + r[3]], [r[0], r[1] + r[3]]];
  return pts.map(([u, v]) => origin.clone().add(planePoint(plane, u, v, 0)).setZ(z));
}
/** Convert a rect in image fractions to fractions of a crop [cx, cy, cw, ch] of that image. */
export function inCrop(r, crop) {
  return [(r[0] - crop[0]) / crop[2], (r[1] - crop[1]) / crop[3], r[2] / crop[2], r[3] / crop[3]];
}
/** Cursor press (0..1) around a click time: a quick dip of 0.12 s each side. */
export function pressAt(t, tc) { return Math.max(0, 1 - Math.abs(t - tc) / 0.12); }
