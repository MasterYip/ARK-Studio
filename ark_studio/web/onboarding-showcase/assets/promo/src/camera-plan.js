// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The camera plan, in one place: for each UI shot, the hold tilt while the
// step plays ([yaw, pitch] in degrees off frontal) and the entry / exit
// offsets (oblique directions in world units, applied at 85 %). Two variants
// render from the same build: ?cam=A (mostly frontal) or ?cam=B (mixed).
// Mix and match by editing a shot's line.
import * as THREE from "three";

const v = (x, y, z) => new THREE.Vector3(x, y, z);

// Entry and exit directions are shared by both variants.
const MOVES = {
  idea:        { from: v(-7, 5, 5),      to: v(5, -4, 4) },
  approval:    { from: v(-5.5, 4.0, 4),  to: v(5, -3.5, 3.5) },
  agents:      { from: v(6, 5, 2),       to: v(-6, -4, 3) },
  accept:      { from: v(-6, 4.5, 4),    to: v(5, -3.5, 3) },
  phone:       { from: v(2.2, -1.2, 1.5), to: v(-2, 1, 1.5) },
  phoneReview: { from: v(3.2, -1.4, 2.0), to: v(-2.8, 1.4, 2.0) },
  phoneHub:    { from: v(-3.0, 1.2, 2.0), to: v(2.8, -1.2, 2.0) },
  prompt:      { from: v(4.5, -3.0, 3.5), to: v(-4.5, 3.5, 3.5) },
  mind:        { from: v(6, 5, 5),       to: v(-5, -4, 4) },
  resources:   { from: v(9, 5, -3),      to: v(-7, 4, 3) },
  gpu:         { from: v(-5, 3, 3),      to: v(4, -3, 3) },
  team:        { from: v(6, 4, 4),       to: v(-5, -3, 3) },
  plugins:     { from: v(0, 8, -3),      to: v(5, -3, 3) },
  lines:       { from: v(5, 3.5, 3.5),   to: v(-4, -2.5, 3) },
  timeline:    { from: v(-4, 2.5, 2.5),  to: v(4, -2.5, 3) },
  everywhere:  { from: v(-6, -3, 3),     to: v(5, 4, 4) },
};

// Hold tilt [yaw, pitch]. A: every hold under 5 degrees. B: frontal (under 5)
// where reading UI text matters, a slight tilt (5-15) where depth helps.
export const HOLD = {
  A: { idea: [3, 2], approval: [2, 2], agents: [-4, 3], accept: [3, 2], phone: [3, 1], phoneReview: [2, 1], phoneHub: [-2, 1],
       prompt: [-1.5, -1], mind: [-2, 3], resources: [4, -3], gpu: [-4, 2], team: [3, 3], plugins: [-2, 4], lines: [2, 2], timeline: [-2, 2], everywhere: [4, -3] },
  B: { idea: [3, 2], approval: [2.5, 2], agents: [-12, 10], accept: [3, 2], phone: [3, 1], phoneReview: [2.5, 1], phoneHub: [-2.5, 1],
       prompt: [-1.5, -1], mind: [-3, 3], resources: [13, -9], gpu: [-12, 8], team: [3, 3], plugins: [-8, 10], lines: [3, 2], timeline: [-2, 3], everywhere: [0, -4] },
};

const q = new URLSearchParams(typeof location !== "undefined" ? location.search : "");
export const VARIANT = q.get("cam") === "A" ? "A" : "B";

/** frontal() options for a shot: its hold tilt in the chosen variant, and its entry/exit. */
export function plan(shot) {
  return { tilt: HOLD[VARIANT][shot], ...MOVES[shot] };
}
