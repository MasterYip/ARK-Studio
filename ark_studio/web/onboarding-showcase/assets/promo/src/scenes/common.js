// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pieces several shots share.
import * as THREE from "three";
import { rng, getGlowTex, noise1 } from "../lib.js";

/** Slow floating dust for depth cues. Call .at(t). */
export function dust({ count = 260, spread = 40, depth = 30, seed = 3, size = 0.12, color = 0x6f8fc8, opacity = 0.55 } = {}) {
  const r = rng(seed);
  const base = new Float32Array(count * 3);
  for (let i = 0; i < count; i++) {
    base[i * 3] = (r() - 0.5) * spread;
    base[i * 3 + 1] = (r() - 0.5) * spread * 0.6;
    base[i * 3 + 2] = -r() * depth + depth * 0.25;
  }
  const geo = new THREE.BufferGeometry();
  const pos = new Float32Array(base);
  geo.setAttribute("position", new THREE.BufferAttribute(pos, 3));
  const mat = new THREE.PointsMaterial({ size, map: getGlowTex(), color, transparent: true, opacity, depthWrite: false,
    blending: THREE.AdditiveBlending, sizeAttenuation: true });
  const pts = new THREE.Points(geo, mat);
  pts.frustumCulled = false;
  pts.visible = false; // no floating particles: one calm background tone
  pts.at = (t) => {
    for (let i = 0; i < count; i++) {
      pos[i * 3] = base[i * 3] + noise1(t * 0.08 + i, 1) * 0.6;
      pos[i * 3 + 1] = base[i * 3 + 1] + noise1(t * 0.07 + i * 1.3, 2) * 0.6 + t * 0.03;
      pos[i * 3 + 2] = base[i * 3 + 2];
    }
    geo.attributes.position.needsUpdate = true;
  };
  return pts;
}

export function camera(fov = 36) {
  const cam = new THREE.PerspectiveCamera(fov, 16 / 9, 0.1, 400);
  return cam;
}

/** A phone body with a screen plane on its face; returns {group, screen, w, h}. */
export function phoneBody(tex, uiPlaneFn, { width = 3.6 } = {}) {
  const img = tex.image;
  const sw = width, sh = width * img.height / img.width;
  const bw = sw + 0.28, bh = sh + 0.3, r = 0.42;
  const shape = new THREE.Shape();
  shape.moveTo(-bw / 2 + r, -bh / 2);
  shape.lineTo(bw / 2 - r, -bh / 2); shape.quadraticCurveTo(bw / 2, -bh / 2, bw / 2, -bh / 2 + r);
  shape.lineTo(bw / 2, bh / 2 - r); shape.quadraticCurveTo(bw / 2, bh / 2, bw / 2 - r, bh / 2);
  shape.lineTo(-bw / 2 + r, bh / 2); shape.quadraticCurveTo(-bw / 2, bh / 2, -bw / 2, bh / 2 - r);
  shape.lineTo(-bw / 2, -bh / 2 + r); shape.quadraticCurveTo(-bw / 2, -bh / 2, -bw / 2 + r, -bh / 2);
  const geo = new THREE.ExtrudeGeometry(shape, { depth: 0.32, bevelEnabled: true, bevelThickness: 0.06, bevelSize: 0.06, bevelSegments: 4 });
  geo.translate(0, 0, -0.36);
  const body = new THREE.Mesh(geo, new THREE.MeshStandardMaterial({ color: 0x1a2130, metalness: 0.7, roughness: 0.3, transparent: true }));
  const screen = uiPlaneFn(tex, { width: sw, radius: 0.32, border: "#000000", borderW: 0.0 });
  screen.position.z = 0.03;
  const group = new THREE.Group();
  group.add(body, screen);
  return { group, screen, w: sw, h: sh };
}

/** Key, fill and ambient lights for the few lit meshes. */
export function lights(scene) {
  const key = new THREE.DirectionalLight(0xffffff, 2.2); key.position.set(-4, 5, 8);
  const rim = new THREE.DirectionalLight(0x6ea0ff, 1.4); rim.position.set(5, -3, -4);
  scene.add(new THREE.AmbientLight(0x8090b0, 0.8), key, rim);
}
