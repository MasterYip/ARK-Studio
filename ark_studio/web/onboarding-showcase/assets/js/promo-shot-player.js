// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// ARK Studio site · Pillar 01 "One project, a whole team": plays the promo film's multi-agent shot
// (promo/src/scenes/agents.js, the WanderingEarthFPS plan) in real time. The shot modules under
// assets/promo/ are verbatim copies of the promo source; this file only stands in for the film's
// driver (promo/src/main.js): it builds the shot with the film's ctx, drives update(t) on a loop and
// composites one layer the way main.js does (background, depth of field, grade, vignette).
import * as THREE from "three";

const SHOT_URL = new URL("../promo/src/scenes/agents.js", import.meta.url).href;
const CLIPS_URL = new URL("../promo/src/clips.js", import.meta.url).href;
const FONTS_URL = new URL("../promo/assets/fonts/", import.meta.url).href;
// clips.js fetches "assets/clips-v7/…" relative to the document, so the frames live at <site>/assets/clips-v7/.
const FRAMES_URL = new URL("assets/clips-v7/frames.json", document.baseURI).href;

const root = document.documentElement;
const DPR_CAP = 1.75;
const DISSOLVE = 0.35;         // soft cross-fade at the active loop seam
const LOOP_START = 2.6;        // skip the sparse single-circle intro (t < 2.6)
const LOOP_END = 10.6;         // end while the multi-agent graph is still full
const LOOP_INIT_T = 3.2;       // start inside the active multi-agent state at full opacity
const STILL_T = 7.4;           // reduced motion: the map grown, a card enlarged
const reduceMotion = () => !!(window.matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches);
const pageLang = () => (root.lang === "zh-CN" ? "zh" : "en");
const pageTheme = () => (root.getAttribute("data-theme") === "dark" ? "dark" : "light");
const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x));
const range = (t, a, b) => clamp((t - a) / (b - a));

// The film's @font-face (promo/index.html), as glyph subsets of the same HarmonyOS Sans files.
async function loadFonts() {
  const metrics = { weight: "500", ascentOverride: "105.6%", descentOverride: "27.1%", lineGapOverride: "0%" };
  const faces = [
    new FontFace("HarmonyOS Sans SC", `url("${FONTS_URL}HarmonyOS_Sans_SC_Medium.subset.woff2") format("woff2")`, metrics),
    new FontFace("HarmonyOS Sans", `url("${FONTS_URL}HarmonyOS_Sans_Medium.subset.woff2") format("woff2")`, metrics),
  ];
  await Promise.all(faces.map((f) => f.load().then(() => document.fonts.add(f)).catch(() => {})));
}

// Clip.load() fetches every frame of a clip as its own request. The site ships only the frames this
// shot draws, packed into one file per clip (frames.json: indices and byte offsets), so a build costs
// one request per clip instead of hundreds (the host rate-limits bursts). Frames the shot never draws
// resolve to empty blobs; they are never decoded.
let framesReady = null;
function installFrameFilter() {
  if (framesReady) return framesReady;
  framesReady = (async () => {
    let index = {};
    try { index = await (await fetch(FRAMES_URL)).json(); } catch (e) { return; }
    const packs = new Map();
    const pack = (name) => {
      if (!packs.has(name)) {
        const url = new URL(`assets/clips-v7/${name}/frames.pack`, document.baseURI).href;
        packs.set(name, orig(url).then((r) => { if (!r.ok) throw new Error(`${url}: HTTP ${r.status}`); return r.arrayBuffer(); }));
      }
      return packs.get(name);
    };
    const slots = Object.fromEntries(Object.entries(index).map(([k, v]) => [k, new Map(v.f.map((n, j) => [n, j]))]));
    const re = /\/assets\/clips-v7\/([a-z0-9-]+)\/f(\d{3})\.jpg$/;
    const orig = window.fetch.bind(window);
    window.fetch = (input, init) => {
      const url = typeof input === "string" ? input : input && input.url;
      const m = url && re.exec(new URL(url, document.baseURI).pathname);
      if (m && slots[m[1]]) {
        const j = slots[m[1]].get(Number(m[2]));
        if (j === undefined) return Promise.resolve(new Response(new Blob([], { type: "image/jpeg" }), { status: 200 }));
        const o = index[m[1]].o;
        return pack(m[1]).then((buf) => new Response(new Blob([buf.slice(o[j], o[j + 1])], { type: "image/jpeg" }), { status: 200 }));
      }
      return orig(input, init);
    };
  })();
  return framesReady;
}

// main.js COMPOSITE, reduced to the one active layer.
function compositeMaterial() {
  return new THREE.ShaderMaterial({
    uniforms: {
      tA: { value: null }, dA: { value: null }, wA: { value: 0 }, camA: { value: new THREE.Vector4(0.1, 200, 10, 0) },
      res: { value: new THREE.Vector2(1920, 1080) }, frame: { value: 0 }, bgGlow: { value: new THREE.Vector3(0.5, 0.42, 0.35) },
    },
    vertexShader: `varying vec2 vUv; void main(){ vUv = uv; gl_Position = vec4(position.xy, 0.0, 1.0); }`,
    fragmentShader: `
    #include <packing>
    uniform sampler2D tA, dA; uniform float wA; uniform vec4 camA;
    uniform vec2 res; uniform float frame; uniform vec3 bgGlow;
    varying vec2 vUv;
    float viewZ(sampler2D d, vec2 uv, vec4 cam){ float z = texture2D(d, uv).x; return -perspectiveDepthToViewZ(z, cam.x, cam.y); }
    vec4 layer(sampler2D t, sampler2D d, vec2 uv, vec4 cam){
      if (cam.w <= 0.0) return texture2D(t, uv);
      float z = viewZ(d, uv, cam);
      float coc = clamp(abs(z - cam.z) / max(z, 0.001) * cam.w, 0.0, 14.0);
      if (texture2D(d, uv).x >= 0.99999) coc = 0.0;
      if (coc < 0.6) return texture2D(t, uv);
      vec4 acc = vec4(0.0); float wsum = 0.0;
      for (int i = 0; i < 32; i++) {
        float fi = float(i);
        float r = sqrt((fi + 0.5) / 32.0) * coc;
        float a = fi * 2.39996;
        vec2 o = vec2(cos(a), sin(a)) * r / res;
        acc += texture2D(t, uv + o); wsum += 1.0;
      }
      return acc / wsum;
    }
    float hash(vec2 p){ return fract(sin(dot(p, vec2(12.9898, 78.233)) + frame * 0.618) * 43758.5453); }
    void main(){
      vec4 a = (wA > 0.0) ? layer(tA, dA, vUv, camA) : vec4(0.0);
      float outA = clamp(a.a * wA, 0.0, 1.0);
      vec3 col = (a.a > 0.001) ? (a.rgb / a.a) : vec3(0.0);
      float luma = dot(col, vec3(0.2126, 0.7152, 0.0722));
      col = mix(vec3(luma), col, 0.90);
      gl_FragColor = vec4(col, outA);
      #include <colorspace_fragment>
      gl_FragColor.rgb *= gl_FragColor.a;
    }`,
    depthTest: false, depthWrite: false,
  });
}

function disposeScene(scene) {
  scene.traverse((o) => {
    if (o.geometry) o.geometry.dispose();
    const mats = o.material ? (Array.isArray(o.material) ? o.material : [o.material]) : [];
    for (const m of mats) {
      for (const v of Object.values(m)) if (v && v.isTexture) v.dispose();
      m.dispose();
    }
  });
}

async function initPlayer(el) {
  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: "default" });
  } catch (e) { return; } // no WebGL: the fallback list stays
  renderer.setClearColor(0x000000, 0);
  renderer.toneMapping = THREE.NoToneMapping;
  const cvs = renderer.domElement;
  cvs.className = "agents-3d-canvas";
  cvs.setAttribute("aria-hidden", "true");

  const [{ default: shot }] = await Promise.all([import(SHOT_URL), import(CLIPS_URL), loadFonts(), installFrameFilter()]);
  const D = shot.b - shot.a;

  const comp = compositeMaterial();
  const quad = new THREE.Mesh(new THREE.PlaneGeometry(2, 2), comp);
  const quadScene = new THREE.Scene(); quadScene.add(quad);
  const quadCam = new THREE.OrthographicCamera(-1, 1, 1, -1, 0, 1);
  quad.frustumCulled = false;
  let rt = null;

  let built = null, builtKey = null, building = null;
  let cssW = 0, cssH = 0;

  function applyLayout() {
    const r = el.getBoundingClientRect();
    const w = Math.max(1, Math.round(r.width)), h = Math.max(1, Math.round(r.height));
    const dpr = Math.min(window.devicePixelRatio || 1, DPR_CAP);
    if (w === cssW && h === cssH && renderer.getPixelRatio() === dpr) return;
    cssW = w; cssH = h;
    renderer.setPixelRatio(dpr);
    renderer.setSize(w, h, false);
    const W = Math.round(w * dpr), H = Math.round(h * dpr);
    if (rt) { rt.depthTexture.dispose(); rt.dispose(); }
    rt = new THREE.WebGLRenderTarget(W, H, { type: THREE.HalfFloatType, samples: 4 });
    rt.depthTexture = new THREE.DepthTexture(W, H);
    rt.depthTexture.type = THREE.UnsignedIntType;
    // the film's blur radii are in 1080-line units; keep them relative to the frame height
    comp.uniforms.res.value.set(1080 * w / h, 1080);
    if (built) { built.camera.aspect = w / h; built.camera.updateProjectionMatrix(); }
  }

  async function build(lang, theme) {
    const b = await shot.build({ THREE, lang, theme, W: 1920, H: 1080, renderer, story: "v16" });
    b.camera.aspect = cssW / cssH;
    b.camera.updateProjectionMatrix();
    renderer.compile(b.scene, b.camera);
    return b;
  }
  function ensureBuilt() {
    const lang = pageLang();
    const theme = pageTheme();
    const key = `${lang}:${theme}`;
    if (built && builtKey === key) return Promise.resolve(built);
    if (building && building.key === key) return building.p;
    const p = build(lang, theme).then((b) => {
      if (`${pageLang()}:${pageTheme()}` !== key) { disposeScene(b.scene); return ensureBuilt(); }
      if (built) disposeScene(built.scene);
      built = b; builtKey = key; building = null;
      return b;
    });
    building = { key, p };
    return p;
  }

  const LOOP_DUR = Math.max(1, Math.min(D, LOOP_END) - LOOP_START);
  let t = LOOP_INIT_T, last = performance.now(), visible = false, raf = 0, drawing = false, frameNo = 0, themeDirty = false;
  async function draw(at, manual = false) {
    if (drawing) { themeDirty = true; return; }
    drawing = true;
    themeDirty = false;
    try {
      const b = await ensureBuilt();
      if (b.prepare) await b.prepare(at);
      const out = b.update(at, shot.a + at) || {};
      const u = comp.uniforms;
      renderer.setRenderTarget(rt);
      renderer.setClearColor(0x000000, 0);
      renderer.clear(true, true, true);
      renderer.render(b.scene, b.camera);
      renderer.setRenderTarget(null);
      u.tA.value = rt.texture; u.dA.value = rt.depthTexture;
      const seam = Math.min(range(at, LOOP_START, LOOP_START + DISSOLVE), 1 - range(at, LOOP_END - DISSOLVE, LOOP_END));
      u.wA.value = (reduceMotion() || manual) ? 1 : (0.28 + 0.72 * seam);
      u.camA.value.set(b.camera.near, b.camera.far, out.focus ?? 10, out.aperture ?? 0);
      u.frame.value = frameNo++ % 997;
      renderer.render(quadScene, quadCam);
      if (!el.classList.contains("is-live")) { el.appendChild(cvs); el.classList.add("is-live"); }
    } finally {
      drawing = false;
      if (themeDirty || (builtKey && builtKey !== `${pageLang()}:${pageTheme()}`)) {
        themeDirty = false;
        setTimeout(() => { draw(t, manual).catch(() => {}); }, 0);
      }
    }
  }
  const running = () => visible && !document.hidden && !reduceMotion();
  function frame(now) {
    raf = 0;
    const dt = Math.min(0.1, Math.max(0, (now - last) / 1000));
    last = now;
    if (!drawing) {
      t = LOOP_START + (((t - LOOP_START + dt) % LOOP_DUR) + LOOP_DUR) % LOOP_DUR;
      draw(t).catch(() => {});
    }
    if (running()) raf = requestAnimationFrame(frame);
  }
  function kick() {
    if (raf || !running()) return;
    last = performance.now();
    raf = requestAnimationFrame(frame);
  }
  function still() { if (reduceMotion()) t = STILL_T; return draw(t).catch(() => {}); }

  applyLayout();
  if ("ResizeObserver" in window) new ResizeObserver(() => { applyLayout(); if (!running()) still(); }).observe(el);
  else window.addEventListener("resize", () => { applyLayout(); if (!running()) still(); });
  new MutationObserver(() => {
    themeDirty = true;
    ensureBuilt().then(() => { draw(t).catch(() => {}); });
  }).observe(root, { attributes: true, attributeFilter: ["lang", "data-theme"] });
  document.addEventListener("visibilitychange", () => { if (!document.hidden) kick(); });
  if (window.matchMedia) {
    const mq = matchMedia("(prefers-reduced-motion: reduce)");
    const onMq = () => { still(); kick(); };
    mq.addEventListener ? mq.addEventListener("change", onMq) : mq.addListener(onMq);
  }
  cvs.addEventListener("webglcontextlost", (e) => { e.preventDefault(); visible = false; }, false);
  const syncSlotVisible = () => {
    const slot = el.closest && el.closest(".stage-slot");
    if (!slot) return;
    visible = slot.classList.contains("is-active");
    if (visible) { draw(t).catch(() => {}); kick(); }
  };
  window.addEventListener("ark-showcase-slide", syncSlotVisible);
  syncSlotVisible();
  new IntersectionObserver((entries) => {
    const slot = el.closest && el.closest(".stage-slot");
    visible = slot ? slot.classList.contains("is-active") && entries.some((e) => e.isIntersecting) : entries.some((e) => e.isIntersecting);
    if (visible) kick();
  }, { threshold: 0.02 }).observe(el);

  await ensureBuilt();
  if (reduceMotion()) t = STILL_T;
  await draw(t);
  kick();

  // QA hooks (site-preview Playwright checks)
  window.__arkPromoShot = {
    duration: D,
    loopRange: [LOOP_START, LOOP_END],
    async setTime(sec) { t = ((sec % D) + D) % D; while (drawing) await new Promise((r) => setTimeout(r, 10)); await draw(t, true); },
    state() { return { t, lang: builtKey, visible, running: !!raf, dpr: renderer.getPixelRatio(), size: [cvs.width, cvs.height], aspect: built && built.camera.aspect, fov: built && built.camera.fov }; },
  };
}

function boot() {
  const el = document.getElementById("agents-3d-stage");
  if (!el) return;
  const start = () => initPlayer(el).catch((e) => { console.warn("promo shot unavailable:", e); });
  // Pre-warm Slide 2 shortly after Slide 1 paints so switching to Slide 2 is instant (loop stays paused while off-slide).
  const slot = el.closest && el.closest(".stage-slot");
  if (slot && slot.classList.contains("is-active")) {
    start();
  } else {
    setTimeout(start, 350);
  }
}

if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot, { once: true });
else boot();