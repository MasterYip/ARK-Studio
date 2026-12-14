// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shot 1 (0:15-0:27): four agents work in parallel. Each carries a presence
// marker (ring, cursor, name badge) and adds questions, claims, evidence and
// tasks to the research map; tasks turn done one by one.
import * as THREE from "three";
import { plan } from "../camera-plan.js";
import { AGENTS, TYPE, node, presence, Links, textPlane, forceLayout, range, easeInOut, easeOut, easeOutBack, smooth,
  v3, lerpV, aim, drift, setOpacity, hexColor, rng , frontal } from "../lib.js";
import { dust, camera } from "./common.js";
import { V5, V6, V7, V10, V11 } from "../story.js";
import { clip } from "../clips.js";
import { stepForce, GRAPH_DEFAULTS } from "../../vendor/ark/graph-core.js";
import { loadOverride, sampleKeys, applyCamera } from "../camera-keys.js";

const TITLES = {
  en: { root: "Does tactile feedback cut grasp failures?",
    q: ["Does touch help on deformable objects?", "Is the gain still there at equal compute?", "Where does slip start?"],
    claim: ["Touch halves failures on soft objects", "Vision-only saturates at 71 %"],
    task: ["Run the matched-budget ablation", "Label 400 slip events"] },
  zh: { root: "触觉反馈能减少抓取失败吗？",
    q: ["触觉对柔性物体有帮助吗？", "同等算力下收益还在吗？", "滑动从哪一刻开始？"],
    claim: ["触觉让柔性物体失败减半", "纯视觉在 71% 处饱和"],
    task: ["跑同预算消融实验", "标注 400 个滑动事件"] },
};

const TITLES5 = {
  en: { root: "Add offline mode to Inkpad",
    q: ["What happens on a sync conflict?", "Can the cache stay under 50 MB?", "Which browsers lack service workers?"],
    claim: ["Last write wins loses edits", "IndexedDB is fast enough"],
    task: ["Merge conflicting edits", "Add offline sync tests"] },
  zh: { root: "第三关加一场雨夜",
    q: ["中端手机能跑满 60 帧吗？", "雷声会盖过背景音乐吗？", "积水反光用什么做？"],
    claim: ["掉帧来自雨滴粒子太多", "屏幕空间反射太贵"],
    task: ["雨滴粒子改用对象池", "积水改用贴图假反射"] },
};

// v6: the WanderingEarthFPS plan T-0001, its milestones, two of its decisions and the later tasks
const TITLES6 = {
  en: { root: "WanderingEarthFPS: design and milestones",
    q: ["M1: playable greybox", "M2: combat and enemy AI", "M3: art, audio and effects"],
    claim: ["Clean high-tech, not rusty", "Visual quality before frame rate"],
    task: ["M4: polish and promo scenes", "Cinematics and fly-throughs"] },
  zh: { root: "流浪地球 FPS：设计与里程碑",
    q: ["M1 可玩灰盒", "M2 战斗与敌人 AI", "M3 美术、音效与特效"],
    claim: ["干净的高科技质感，不要生锈", "先保画质，帧率放后"],
    task: ["M4 打磨与宣传镜头", "过场动画与展示运镜"] },
};

// v7: the node that carried D-0009 shows the weather system (its preview card is the weather montage)
if (V7) { TITLES6.en.claim[1] = "Weather: dusk, clear, rain, snow"; TITLES6.zh.claim[1] = "天气系统：黄昏、晴、雨、雪"; }
// v7: a preview card with the node's footage under each labelled node (label order), and the
// nodes whose card grows to about a quarter of the frame width, one at a time
const CARDS7 = ["card-root", "card-m1", "card-m2", "card-m3", "card-clean", "card-weather", "card-m4", "card-cine"];
const FOCUS7 = [1, 2, 3, 5];        // M1 greybox, M2 combat, M3 materials, weather
// v10 (user, 2026-11-24): a card shows a still poster frame (its clip's best moment, clip seconds)
// while small and while it grows; the clip plays from the poster once the card is about full size
// (0.3 s before) and holds its last frame while the card shrinks. Too short a clip plays slower
// (down to 0.8x), then holds. Shared by both cuts (the cuts re-time the film, not the cards).
const POSTER7 = { "card-root": 2.5, "card-m1": 5.6, "card-m2": 0.5, "card-m3": 1.0, "card-clean": 2.0, "card-weather": 1.5, "card-m4": 2.5, "card-cine": 2.5 };
const CARD_W = 1.15, CARD_PX = 480; // world width of a small card; on-screen width when enlarged
const inOut = (x) => (x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2);

function cardMesh(c) {
  const cv = document.createElement("canvas");
  cv.width = 640; cv.height = 360;
  const g = cv.getContext("2d");
  const tex = new THREE.CanvasTexture(cv);
  tex.colorSpace = THREE.SRGBColorSpace;
  const m = new THREE.Mesh(new THREE.PlaneGeometry(CARD_W, CARD_W * 9 / 16),
    new THREE.MeshBasicMaterial({ map: tex, transparent: true, depthTest: false, depthWrite: false, toneMapped: false }));
  let drawn = "";
  m.userData.draw = (t) => {
    const key = c.pair(t).join(",");
    if (key === drawn || !c.bitmap(c.pair(t)[0])) return;
    drawn = key;
    g.clearRect(0, 0, 640, 360);
    g.save();
    g.beginPath(); g.roundRect(3, 3, 634, 354, 22); g.clip();
    c.drawAt(g, t, 0, 0, 640, 360);
    g.restore();
    g.beginPath(); g.roundRect(3, 3, 634, 354, 22); g.lineWidth = 5; g.strokeStyle = "rgba(170,190,220,0.55)"; g.stroke();
    tex.needsUpdate = true;
  };
  m.userData.clip = c;
  return m;
}

/** The research graph that grows in this shot; also used by the reveal. */
export function researchGraph() {
  const nodes = [{ type: "idea", parent: -1 }];
  const add = (type, parent) => { nodes.push({ type, parent }); return nodes.length - 1; };
  const qs = [0, 1, 2].map(() => add("question", 0));
  const claims = [];
  qs.forEach((q, i) => {
    for (let c = 0; c < 2; c++) claims.push(add("claim", q));
    add(i === 1 ? "method" : "experiment", q);
  });
  const tasks = [];
  claims.forEach((c, i) => {
    add("evidence", c); add("evidence", c);
    tasks.push(add("task", c));
    if (i % 2 === 0) add("artifact", c);
  });
  // BFS order is creation order; agents take nodes round robin.
  const r = rng(42);
  let slot = [0, 0, 0, 0];
  nodes.forEach((n, i) => {
    if (i === 0) { n.t0 = -1; n.agent = -1; return; }
    const a = (i - 1) % 4;
    n.agent = a;
    let t0 = 0.9 + slot[a] * 0.92 + a * 0.21 + r() * 0.12;
    t0 = Math.max(t0, nodes[n.parent].t0 + 0.45);
    n.t0 = t0;
    slot[a] = (t0 - 0.9 - a * 0.21) / 0.92 + 1;
  });
  const links = nodes.slice(1).map((n, i) => [n.parent, i + 1]);
  // a few cross links: evidence that also supports a sibling claim
  const extra = [];
  nodes.forEach((n, i) => {
    if (n.type === "evidence" && r() < 0.35) {
      const other = claims[Math.floor(r() * claims.length)];
      if (other !== n.parent) extra.push([other, i]);
    }
  });
  const pos = forceLayout(nodes.length, links.concat(extra), { seed: 5, spread: 7, flat: 0.75 });
  pos.forEach((p) => p.multiplyScalar(1.05));
  return { nodes, links, extra, pos, tasks, qs, claims };
}

// The film's own camera for this shot: oblique in from the top right, then
// frontal and nearly still while the agents work (a slow straight-on pull-out
// as the map grows), oblique out. {pos, look, dist} at shot time t.
let graphCache = null;
export function filmCamera(t) {
  if (!graphCache) {
    const G = researchGraph();
    graphCache = { root: G.pos[0].clone(), center: G.pos.reduce((a, p) => a.add(p), v3()).multiplyScalar(1 / G.pos.length) };
  }
  const { root, center } = graphCache;
  return frontal(t, { stops: [{ t: 0, at: root.clone().add(v3(-2.6, 1.8, 0)), dist: 9.5 },
    { t: 9.5, at: center.clone().add(v3(2.4, -1.6, 0)), dist: 18.5 }],
    from: v3(6, 5, 2), inEnd: 2.0, to: v3(-6, -4, 3), outStart: 10.0, end: 11.2, seed: 5, ...plan("agents") });
}
export const FILM_FOV = 36;

export default {
  name: "agents", a: 31.2, b: 42.4,
  async build(ctx) {
    const TT = (V6 ? TITLES6 : V5 ? TITLES5 : TITLES)[ctx.lang];
    const scene = new THREE.Scene();
    const cam = camera(FILM_FOV);
    // a keyframed path from src/camera-overrides.json replaces the film camera when present
    const override = await loadOverride("agents");
    const d = dust({ seed: 31, spread: 50, opacity: 0.4 });
    scene.add(d);
    const G = researchGraph();
    const meshes = G.nodes.map((n, i) => {
      const m = node(TYPE[n.type] || "#94a3b8", { r: i === 0 ? 0.3 : n.type === "question" ? 0.22 : 0.17, glow: 1.4 });
      scene.add(m);
      return m;
    });
    const isLight = ctx.theme === "light";
    const links = new Links(256, { opacity: isLight ? 0.78 : 0.55 });
    if (isLight && links.material) {
      links.material.blending = THREE.NormalBlending;
      links.material.needsUpdate = true;
    }
    scene.add(links);
    const labels = [];
    const label = (i, s, color = "#d5deea") => {
      const l = textPlane(s, {
        px: 40,
        weight: isLight ? 600 : 500,
        color,
        height: 0.22,
        bg: isLight ? "rgba(255,255,255,0.92)" : "rgba(12,17,25,0.84)",
        border: isLight ? "rgba(148,163,184,0.48)" : null,
        pad: 0.45,
        radius: 0.35,
      });
      l.renderOrder = 10;
      l.material.depthTest = false;
      scene.add(l);
      labels.push({ i, l, w: l.geometry.parameters.width, h: l.geometry.parameters.height, prio: labels.length });
    };
    label(0, TT.root, isLight ? "#92400e" : "#fde7b0");
    G.qs.forEach((q, k) => label(q, TT.q[k], isLight ? "#0369a1" : "#bfe9ff"));
    label(G.claims[0], TT.claim[0], isLight ? "#5b21b6" : "#ddd3ff");
    label(G.claims[3], TT.claim[1], isLight ? "#5b21b6" : "#ddd3ff");
    label(G.tasks[1], TT.task[0], isLight ? "#1d4ed8" : "#cfe0ff");
    label(G.tasks[4], TT.task[1], isLight ? "#1d4ed8" : "#cfe0ff");
    const cards = V7 ? await Promise.all(labels.map(async (L, k) => {
      const m = cardMesh(await clip(CARDS7[k]));
      m.renderOrder = 11;
      scene.add(m);
      return m;
    })) : [];
    // enlarge schedule: each focus node after it has appeared, one at a time
    const focus = [];
    let free = 1.6;
    for (const k of V7 ? FOCUS7 : []) {
      const s0 = Math.max(free, G.nodes[labels[k].i].t0 + 1.0);
      focus.push({ k, a: s0, b: s0 + 1.95 });
      free = s0 + 2.1;
    }
    // clip time of card k at shot time t (v10: poster, play while enlarged, hold)
    const clipTime = (k, t) => {
      const P = POSTER7[CARDS7[k]] ?? 0, f = focus.find((x) => x.k === k), c = cards[k].userData.clip;
      if (!V10) return t; // v7-v9: the clip plays from the shot start
      if (!f) return P;
      const s0 = f.a + 0.2, span = f.b - s0, left = (c.n - 1) / c.fps - P;
      const rate = Math.max(0.8, Math.min(1, left / span));
      return P + Math.max(0, Math.min(t, f.b) - s0) * rate;
    };
    const enlargeK = (k, t) => { const f = focus.find((x) => x.k === k); if (!f) return 0;
      return inOut(range(t, f.a, f.a + 0.5)) * (1 - inOut(range(t, f.b - 0.5, f.b))); };
    const markers = AGENTS.map((a) => { const p = presence(a, { r: 0.34 }); scene.add(p); return p; });
    const doneAt = G.tasks.map((_, k) => 8.4 + k * 0.42);
    const green = new THREE.Color(TYPE.evidence), blue = new THREE.Color(TYPE.task);
    const checks = G.tasks.map((ti) => {
      const ring = new THREE.Mesh(new THREE.RingGeometry(0.3, 0.36, 48), new THREE.MeshBasicMaterial({ color: hexColor(TYPE.evidence, 1), transparent: true, depthWrite: false, side: THREE.DoubleSide }));
      scene.add(ring);
      return { ti, ring };
    });

    // v10: node positions from ARK's force model (graph-core stepForce, one tick per film frame):
    // each node enters at its parent when its agent creates it and the simulation places it; the
    // run is precomputed at build time from a fixed start, so every frame is the same on every run.
    // The settled layout is scaled and centred onto the old layout's box, so the camera framing holds.
    let simPos = null;
    if (V10 && !V11) { // v11: back to v9's layout and motion (user, 2026-11-24)
      const N = G.nodes.length, FR = Math.ceil(11.4 * 60);
      const nodes = G.nodes.map((n, i) => ({ id: i, x: 0, y: 0, vx: 0, vy: 0, on: i === 0 }));
      const byId = new Map(nodes.map((n) => [n.id, n]));
      const allEdges = G.links.concat(G.extra).map(([a, b]) => ({ source: a, target: b, relation: "part_of" }));
      const cfg = { ...GRAPH_DEFAULTS, distance: 46 };
      const rnd = rng(77);
      const raw = new Float32Array(FR * N * 2);
      for (let f = 0; f < FR; f++) {
        const t = f / 60;
        G.nodes.forEach((n, i) => {
          if (!nodes[i].on && t >= n.t0) {
            const p = nodes[n.parent]; nodes[i].on = true;
            const a = rnd() * Math.PI * 2; nodes[i].x = p.x + Math.cos(a) * 14; nodes[i].y = p.y + Math.sin(a) * 14;
          }
        });
        const act = nodes.filter((n) => n.on);
        const ids = new Set(act.map((n) => n.id));
        stepForce(act, allEdges.filter((e) => ids.has(e.source) && ids.has(e.target)), byId, cfg, null);
        nodes.forEach((n, i) => { raw[(f * N + i) * 2] = n.x; raw[(f * N + i) * 2 + 1] = -n.y; });
      }
      // fit: the last frame's box onto the old layout's box (x, y), z kept from the old layout
      const last = (FR - 1) * N * 2;
      let a0 = Infinity, a1 = -Infinity, b0 = Infinity, b1 = -Infinity, c0 = Infinity, c1 = -Infinity, d0 = Infinity, d1 = -Infinity;
      for (let i = 0; i < N; i++) {
        a0 = Math.min(a0, raw[last + i * 2]); a1 = Math.max(a1, raw[last + i * 2]); b0 = Math.min(b0, raw[last + i * 2 + 1]); b1 = Math.max(b1, raw[last + i * 2 + 1]);
        c0 = Math.min(c0, G.pos[i].x); c1 = Math.max(c1, G.pos[i].x); d0 = Math.min(d0, G.pos[i].y); d1 = Math.max(d1, G.pos[i].y);
      }
      const sc = Math.min((c1 - c0) / Math.max(1, a1 - a0), (d1 - d0) / Math.max(1, b1 - b0));
      const mx = (a0 + a1) / 2, my = (b0 + b1) / 2, cx = (c0 + c1) / 2, cy = (d0 + d1) / 2;
      simPos = (i, t) => {
        const f = Math.max(0, Math.min(FR - 1, Math.round(t * 60))), o = (f * N + i) * 2;
        return v3((raw[o] - mx) * sc + cx, (raw[o + 1] - my) * sc + cy, G.pos[i].z * 0.6);
      };
    }
    const posOf = (i, t) => {
      if (simPos) return simPos(i, t);
      const n = G.nodes[i];
      if (i === 0) return G.pos[0].clone();
      const k = easeOut(range(t, n.t0, n.t0 + 0.7));
      return lerpV(posOf(n.parent, t), G.pos[i], k);
    };

    return {
      scene, camera: cam,
      async prepare(t) { await Promise.all(cards.map((m, k) => m.userData.clip.preparePair(clipTime(k, t)))); },
      update(t) {
        d.at(t + 9);
        // camera: the live camera of camera-tool.html, else the override path, else the film camera
        const live = globalThis.__promoCamera && globalThis.__promoCamera.agents;
        const k = live ? live(t) : override ? sampleKeys(override, t) : null;
        let look, R;
        const baseFov = k ? (k.fov ?? FILM_FOV) : FILM_FOV;
        if (k) {
          applyCamera(cam, k);
          look = v3(...k.target);
          R = cam.position.distanceTo(look);
        } else {
          const c = filmCamera(t);
          look = c.look;
          R = c.dist;
          aim(cam, c.pos, look);
        }
        // Preserve horizontal framing on narrow/square containers (e.g. 390px mobile 1:1) so edge labels never clip.
        const refAspect = 1.72;
        let targetFov = baseFov;
        if (cam.aspect && cam.aspect < refAspect) {
          const halfHRef = Math.tan((baseFov * Math.PI) / 360) * refAspect;
          targetFov = Math.min(60, (2 * Math.atan(halfHRef / Math.max(0.75, cam.aspect)) * 180) / Math.PI);
        }
        if (Math.abs(cam.fov - targetFov) > 0.05) {
          cam.fov = targetFov;
          cam.updateProjectionMatrix();
        }
        cam.updateMatrixWorld();
        const P = G.nodes.map((_, i) => posOf(i, t));
        G.nodes.forEach((n, i) => {
          const m = meshes[i];
          const s = i === 0 ? 1 : easeOutBack(range(t, n.t0, n.t0 + 0.5));
          m.visible = s > 0.001;
          m.position.copy(P[i]);
          m.quaternion.copy(cam.quaternion); // nodes face the camera (a free 3D graph, not a screen)
          m.userData.isBillboard = true;
          m.scale.setScalar(Math.max(1e-4, s));
        });
        // tasks complete one by one
        checks.forEach(({ ti, ring }, k) => {
          const dk = range(t, doneAt[k], doneAt[k] + 0.35);
          const col = blue.clone().lerp(green, dk);
          meshes[ti].core.material.color.copy(col).multiplyScalar(1.8);
          meshes[ti].glow.material.color.copy(col).multiplyScalar(0.6);
          ring.position.copy(P[ti]);
          ring.quaternion.copy(cam.quaternion);  // face the camera
          ring.userData.isBillboard = true;  // exempt from plane check
          const pk = range(t, doneAt[k], doneAt[k] + 0.8);
          ring.scale.setScalar(1 + 1.6 * easeOut(pk));
          ring.material.opacity = pk > 0 && pk < 1 ? 1 - pk : 0;
        });
        const segs = [];
        const addSeg = (a, b, k) => {
          if (k <= 0) return;
          const ca = new THREE.Color(TYPE[G.nodes[a].type]).multiplyScalar(0.5 * k);
          const cb = new THREE.Color(TYPE[G.nodes[b].type]).multiplyScalar(0.5 * k);
          segs.push({ a: P[a], b: P[b], ca, cb });
        };
        G.links.forEach(([a, b]) => addSeg(a, b, range(t, G.nodes[b].t0, G.nodes[b].t0 + 0.3)));
        G.extra.forEach(([a, b]) => addSeg(a, b, 0.6 * range(t, Math.max(G.nodes[a].t0, G.nodes[b].t0) + 0.6, Math.max(G.nodes[a].t0, G.nodes[b].t0) + 1.2)));
        links.set(segs);

        // presence: each agent sits on the node it last created, hopping between them
        AGENTS.forEach((_, a) => {
          const mine = G.nodes.map((n, i) => [n, i]).filter(([n]) => n.agent === a);
          let cur = 0, prev = 0, k = 1;
          for (const [n, i] of mine) {
            if (n.t0 - 0.35 <= t) { prev = cur; cur = i; k = smooth(range(t, n.t0 - 0.35, n.t0)); }
          }
          const p = lerpV(P[prev], P[cur], k);
          const mk = markers[a];
          mk.position.copy(p);
          mk.quaternion.copy(cam.quaternion);
          mk.userData.isBillboard = true;
          mk.scale.setScalar(0.9 + 0.08 * Math.sin(t * 6 + a));
          setOpacity(mk, Math.min(range(t, 0.3 + a * 0.15, 0.8 + a * 0.15), 1 - range(t, 12.0, 12.6)));
        });


        // labels: a pill beside the node, nearer the camera than links; fade a
        // label by how much it overlaps a higher-priority label or another node
        const right = v3(1, 0, 0).applyQuaternion(cam.quaternion), up = v3(0, 1, 0).applyQuaternion(cam.quaternion);
        const toCam = cam.position.clone().sub(look).normalize();
        const halfH = 540, halfW = Math.max(360, halfH * (cam.aspect || 16 / 9));
        const scr = (v) => { const q = v.clone().project(cam); return [(q.x + 1) * halfW, (1 - q.y) * halfH]; };
        const rect = (c, w, h) => { const a = scr(c.clone().addScaledVector(right, -w / 2).addScaledVector(up, h / 2)), b = scr(c.clone().addScaledVector(right, w / 2).addScaledVector(up, -h / 2)); return [Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.max(a[0], b[0]), Math.max(a[1], b[1])]; };
        const inter = (r, q) => Math.max(0, Math.min(r[2], q[2]) - Math.max(r[0], q[0])) * Math.max(0, Math.min(r[3], q[3]) - Math.max(r[1], q[1]));
        const nodeRects = G.nodes.map((n, j) => {
          const vis = j === 0 || t > n.t0;
          if (!vis) return null;
          const r = meshes[j].scale.x * (j === 0 ? 0.3 : n.type === "question" ? 0.22 : 0.17) * 1.25;
          return { j, r: rect(P[j], 2 * r, 2 * r) };
        }).filter(Boolean);
        const placed = [];

        // Agent presence badges: assign non-overlapping quadrants (especially separating DSH & OpenCode)
        // and keep pills inside viewport bounds on narrow mobile screens.
        const rM = 0.34;
        const badgePlaced = [];
        const edgePadX = halfW * 0.04, edgePadY = halfH * 0.04;
        AGENTS.forEach((_, a) => {
          const mk = markers[a];
          if (!mk.visible || !mk.badge) return;
          const bw = mk.badge.geometry.parameters.width;
          const bh = mk.badge.geometry.parameters.height;
          const sc = mk.scale.x;
          const ox = rM + 0.16 + bw / 2;
          const oy = rM + 0.18;
          const cands = [
            [ox, oy],
            [-ox, oy],
            [ox, -oy],
            [-ox, -oy],
            [0, rM + 0.28 + bh / 2],
            [0, -(rM + 0.28 + bh / 2)],
          ];
          const prefOrder = a === 2 ? [1, 3, 4, 0, 2, 5] : a === 3 ? [2, 0, 5, 3, 1, 4] : a === 1 ? [1, 0, 3, 2, 4, 5] : [0, 2, 1, 3, 4, 5];
          let best = cands[prefOrder[0]], bestScore = Infinity, bestRect = null;
          for (const idx of prefOrder) {
            const [dx, dy] = cands[idx];
            const wPos = mk.position.clone()
              .addScaledVector(right, dx * sc)
              .addScaledVector(up, dy * sc)
              .addScaledVector(toCam, 0.04);
            const rBox = rect(wPos, (bw + 0.22) * sc, (bh + 0.16) * sc);
            const area = Math.max(1, (rBox[2] - rBox[0]) * (rBox[3] - rBox[1]));
            let overlap = 0;
            for (const prev of badgePlaced) overlap += inter(rBox, prev) / area;
            const outL = Math.max(0, edgePadX - rBox[0]) / Math.max(1, rBox[2] - rBox[0]);
            const outR = Math.max(0, rBox[2] - (halfW * 2 - edgePadX)) / Math.max(1, rBox[2] - rBox[0]);
            const outT = Math.max(0, edgePadY - rBox[1]) / Math.max(1, rBox[3] - rBox[1]);
            const outB = Math.max(0, rBox[3] - (halfH * 2 - edgePadY)) / Math.max(1, rBox[3] - rBox[1]);
            const score = overlap * 12 + (outL + outR + outT + outB) * 6;
            if (score < bestScore) { bestScore = score; best = [dx, dy]; bestRect = rBox; }
          }
          mk.badge.position.set(best[0], best[1], 0.04);
          mk.badge.renderOrder = 14;
          if (bestRect) { badgePlaced.push(bestRect); placed.push(bestRect); }
        });

        // v7 preview cards: the enlarged one first (it claims its area, labels under it fade)
        const cardPos = labels.map((L) => {
          const rN = L.i === 0 ? 0.3 : G.nodes[L.i].type === "question" ? 0.22 : 0.17;
          const c = P[L.i].clone().addScaledVector(right, rN + 0.12 + CARD_W / 2).addScaledVector(toCam, 0.3)
            .addScaledVector(up, -(L.h / 2 + 0.07 + CARD_W * 9 / 32));
          return c;
        });
        const cardRects = [];
        const big = cards.map((_, k) => enlargeK(k, t));
        const order = cards.map((_, k) => k).sort((x, y) => big[y] - big[x]);
        const cardPx = Math.min(CARD_PX, halfW * 0.92);
        for (const k of order) {
          const m = cards[k], L = labels[k], n = G.nodes[L.i];
          let pos = cardPos[k], sc = 1;
          if (big[k] > 0) {
            const q = pos.clone().project(cam);
            const p2 = pos.clone().addScaledVector(right, 1).project(cam);
            const ppu = Math.abs(p2.x - q.x) * halfW;          // px per world unit at the card
            const W1 = cardPx / Math.max(1, ppu);               // world width fitted to viewport
            const hw = cardPx / 2 / halfW, hh = (cardPx * 9 / 16) / 2 / halfH, mx = 36 / halfW, my = 36 / halfH;
            const cx = Math.max(-1 + mx + hw, Math.min(1 - mx - hw, q.x)), cy = Math.max(-1 + my + hh, Math.min(1 - my - hh, q.y));
            const p1 = new THREE.Vector3(cx, cy, q.z).unproject(cam);
            pos = lerpV(pos, p1, big[k]);
            sc = 1 + (W1 / CARD_W - 1) * big[k];
          }
          m.position.copy(pos);
          m.quaternion.copy(cam.quaternion);
          m.userData.isBillboard = true;
          m.scale.setScalar(sc);
          m.renderOrder = big[k] > 0 ? 15 : 11;
          m.userData.draw(clipTime(k, t));
          const w = CARD_W * sc, h = w * 9 / 16;
          const r = rect(pos, w, h), area = Math.max(1, (r[2] - r[0]) * (r[3] - r[1]));
          const base = L.i === 0 ? 1 : range(t, n.t0 + 0.6, n.t0 + 1.1);
          let hit = 0;
          if (big[k] <= 0) for (const q of cardRects) hit += inter(r, q.r) * (q.big ? 2 : 1);
          const kk = big[k] > 0 ? 1 : 1 - Math.min(1, (hit / area) * 2.5);
          const anyBig = Math.max(0, ...big);
          const o = base * kk * (big[k] > 0 ? 1 : 1 - 0.5 * anyBig);
          m.material.opacity = o;
          m.visible = o > 0.01;
          if (o > 0.3) { cardRects.push({ r, big: big[k] > 0 }); if (big[k] > 0.2) placed.push(r); }
        }
        const labelPadX = halfW * 0.03;
        labels.forEach((L) => {
          const n = G.nodes[L.i];
          const rN = L.i === 0 ? 0.3 : n.type === "question" ? 0.22 : 0.17;
          const cRight = P[L.i].clone().addScaledVector(right, rN + 0.12 + L.w / 2).addScaledVector(toCam, 0.35);
          const rRight = rect(cRight, L.w, L.h);
          const cLeft = P[L.i].clone().addScaledVector(right, -(rN + 0.12 + L.w / 2)).addScaledVector(toCam, 0.35);
          const rLeft = rect(cLeft, L.w, L.h);
          const clipR = Math.max(0, rRight[2] - (halfW * 2 - labelPadX)) + Math.max(0, labelPadX - rRight[0]);
          const clipL = Math.max(0, rLeft[2] - (halfW * 2 - labelPadX)) + Math.max(0, labelPadX - rLeft[0]);
          const useLeft = clipR > 4 && clipL < clipR;
          const c = useLeft ? cLeft : cRight;
          const r = useLeft ? rLeft : rRight;
          L.l.position.copy(c);
          L.l.quaternion.copy(cam.quaternion);  // face the camera
          L.l.userData.isBillboard = true;  // exempt from plane check
          const area = Math.max(1, (r[2] - r[0]) * (r[3] - r[1]));
          let hit = 0;
          for (const q of placed) hit += inter(r, q);
          for (const nr of nodeRects) if (nr.j !== L.i) hit += 0.6 * inter(r, nr.r);
          for (const q of cardRects) if (!q.big) hit += 0.5 * inter(r, q.r);
          const outEdgeX = Math.max(0, labelPadX - r[0]) + Math.max(0, r[2] - (halfW * 2 - labelPadX));
          const outEdgeY = Math.max(0, edgePadY - r[1]) + Math.max(0, r[3] - (halfH * 2 - edgePadY));
          const edgeVisX = 1 - Math.min(1, outEdgeX / Math.max(1, (r[2] - r[0]) * 0.35));
          const edgeVisY = 1 - Math.min(1, outEdgeY / Math.max(1, (r[3] - r[1]) * 0.45));
          const k = (1 - Math.min(1, (hit / area) * 3)) * edgeVisX * edgeVisY;
          const base = L.i === 0 ? 1 - range(t, 3, 4) * 0.4 : range(t, n.t0 + 0.4, n.t0 + 0.9);
          setOpacity(L.l, base * k);
          if (base * k > 0.3) placed.push(r);
        });
        return { focus: R, aperture: 3.5 };
      },
    };
  },
};
