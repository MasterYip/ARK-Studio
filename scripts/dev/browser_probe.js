// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// In-page measurements for scripts/dev/browser_compare_probe.py: the same code
// runs in WebKitGTK (the Linux desktop app's engine), Firefox and Chromium.
// An expression: evaluates to async (scenario, opts) => result.
(() => {
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const round = (v, d = 1) => +Number(v).toFixed(d);
  function stats(values) {
    const s = [...values].sort((a, b) => a - b);
    const at = (f) => s[Math.min(s.length - 1, Math.floor(f * s.length))] || 0;
    return { n: s.length, p50: round(at(0.5)), p90: round(at(0.9)), mean: round(s.reduce((a, b) => a + b, 0) / (s.length || 1)) };
  }
  async function until(test, ms = 45000) {
    const start = performance.now();
    while (!test()) {
      if (performance.now() - start > ms) throw new Error("timed out waiting for the page");
      await sleep(100);
    }
  }
  // `n` animation frames; `step(i)` runs in each (its time is the JS part).
  function frames(n, step) {
    return new Promise((resolve) => {
      const gaps = [], js = [];
      let last = 0, i = 0;
      const tick = (now) => {
        if (last) gaps.push(now - last);
        last = now;
        if (step) { const t = performance.now(); step(i); js.push(performance.now() - t); }
        if (++i <= n) requestAnimationFrame(tick); else resolve({ frames: stats(gaps), js: stats(js) });
      };
      requestAnimationFrame(tick);
    });
  }
  function appReady() {
    return Boolean(document.querySelector(".topbar, header, nav")) && !document.querySelector(".boot, .boot-screen");
  }
  function clearOverlays() {
    document.querySelectorAll(".guidance-layer, .guidance-invite, .toast, .welcome-layer").forEach((e) => e.remove());
  }
  // The visible element with the most to scroll (or the page).
  function scroller(axis = "y") {
    let best = null, most = 0;
    for (const el of document.querySelectorAll("*")) {
      const cs = getComputedStyle(el);
      const over = axis === "y" ? cs.overflowY : cs.overflowX;
      if (!/(auto|scroll)/.test(over) || !el.offsetParent) continue;
      const room = axis === "y" ? el.scrollHeight - el.clientHeight : el.scrollWidth - el.clientWidth;
      if (room > most) { most = room; best = el; }
    }
    const page = document.scrollingElement;
    const pageRoom = page ? (axis === "y" ? page.scrollHeight - page.clientHeight : page.scrollWidth - page.clientWidth) : 0;
    if (pageRoom > most) { best = page; most = pageRoom; }
    return { el: best, room: most };
  }
  async function scrollRun(axis = "y", n = 90, px = 40) {
    let { el, room } = scroller(axis);
    if ((!el || room < 200) && axis === "y") {
      ({ el, room } = scroller("x"));
      axis = "x";
    }
    if (!el || room < 200) return { skipped: `nothing to scroll (${Math.round(room)} px)` };
    const prop = axis === "y" ? "scrollTop" : "scrollLeft";
    const step = Math.max(8, Math.min(px, room / n));
    const down = await frames(n, () => { el[prop] += step; });
    const up = await frames(n, () => { el[prop] -= step; });
    return { axis, room: Math.round(room), down, up, tag: el.tagName.toLowerCase() + (el.className && typeof el.className === "string" ? "." + el.className.split(" ")[0] : "") };
  }
  // Full style recalculation and layout: the theme flips light/dark.
  function restyle() {
    const root = document.documentElement;
    const before = root.getAttribute("data-theme");
    const times = [];
    for (let i = 0; i < 6; i++) {
      const t = performance.now();
      root.setAttribute("data-theme", root.getAttribute("data-theme") === "light" ? "dark" : "light");
      void document.body.offsetHeight;
      void getComputedStyle(document.body).color;
      times.push(performance.now() - t);
    }
    if (before == null) root.removeAttribute("data-theme"); else root.setAttribute("data-theme", before);
    void document.body.offsetHeight;
    return stats(times);
  }
  // Effects switched off to see what they cost.
  const VARIANTS = {
    nobackdrop: "backdrop-filter:none!important;-webkit-backdrop-filter:none!important",
    noshadow: "box-shadow:none!important;text-shadow:none!important",
    noanim: "animation:none!important;transition:none!important",
    noeffects: "backdrop-filter:none!important;-webkit-backdrop-filter:none!important;box-shadow:none!important;text-shadow:none!important;filter:none!important;animation:none!important;transition:none!important",
  };
  function applyVariant(variant) {
    if (!VARIANTS[variant]) return;
    const style = document.createElement("style");
    style.textContent = `*,*::before,*::after{${VARIANTS[variant]}}`;
    document.head.append(style);
  }
  function domSize() { return document.getElementsByTagName("*").length; }

  return async function probe(scenario, opts = {}) {
    const out = { scenario, variant: opts.variant || "", dpr: devicePixelRatio, ua: navigator.userAgent };
    if (scenario === "graph") {
      await until(() => typeof window.__run === "function");
      return { ...out, ...(await window.__run()) };
    }
    await until(appReady);
    out.readyMs = round(performance.now());
    applyVariant(opts.variant);
    if (scenario === "map") {
      // Frames while the force layout runs right after opening, then hover.
      out.open = await frames(180);
      await sleep(3000);
      clearOverlays();
      const canvas = [...document.querySelectorAll("canvas")].filter((c) => c.offsetParent).sort((a, b) => b.width * b.height - a.width * a.height)[0];
      if (canvas) {
        const r = canvas.getBoundingClientRect();
        out.hover = await frames(120, (i) => {
          const x = r.left + r.width * (0.2 + 0.6 * ((i * 37) % 100) / 100), y = r.top + r.height * (0.2 + 0.6 * ((i * 53) % 100) / 100);
          canvas.dispatchEvent(new PointerEvent("pointermove", { clientX: x, clientY: y, bubbles: true, pointerType: "mouse" }));
        });
      }
      out.dom = domSize();
      return out;
    }
    await sleep(2500);
    clearOverlays();
    await sleep(300);
    out.dom = domSize();
    out.restyle = restyle();
    await sleep(300);
    out.scroll = await scrollRun(scenario === "timeline" ? "x" : "y");
    if (out.scroll.skipped && scenario === "timeline") out.scroll = await scrollRun("y");
    return out;
  };
})()
