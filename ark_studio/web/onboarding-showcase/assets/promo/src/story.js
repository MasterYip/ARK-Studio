// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Story variant: "v4" (the research demo, UI from captured stills), "v5"
// (everyday projects: 像素小镇 / Inkpad, UI rendered live from ARK's markup) or
// "v6" (the real WanderingEarthFPS case, 中文 and English, the same live UI) or
// "v7" (v6 plus game footage: preview cards in the agents graph, the greybox/final video
// wipe, inserts behind the text cards, the user's reference images in the plan tree).
// ?story=v4|v5|v6|v7; the default is DEFAULT_STORY. ?copy=short: the short cuts' wording.
export const DEFAULT_STORY = "v16";
const P = new URLSearchParams(location.search);
const q = P.get("story");
// ?story=bili|x: the short cuts (promo/cuts.json). They show the film with the short wording,
// re-timed: frame n of the cut draws the film time its segment maps it to (main.js).
export const CUT = q === "bili" || q === "x" || q === "x2" ? q : null; // x2: the X cut v2 (2026-11-25)
export const STORY = CUT ? "v16" : ["v4", "v5", "v6", "v7", "v8", "v9", "v10", "v11", "v12", "v13", "v14", "v15", "v16"].includes(q) ? q : DEFAULT_STORY;
/** Live UI (v5 and later): the v5 code paths, with v6 content on top where V6 is set. */
export const V5 = STORY !== "v4";
// v8: v7 plus the first prompt shot (ask.js), a faster opening, copy written for the FPS case,
// no game imagery before the prompt, footage that never loops inside a shot
export const V6 = ["v6", "v7", "v8", "v9", "v10", "v11", "v12", "v13", "v14", "v15", "v16"].includes(STORY);
export const V7 = ["v7", "v8", "v9", "v10", "v11", "v12", "v13", "v14", "v15", "v16"].includes(STORY);
export const V8 = ["v8", "v9", "v10", "v11", "v12", "v13", "v14", "v15", "v16"].includes(STORY);
// v9: the user's notes on v8 - cards 1, 2, 4 kept, "resume interrupted work" with the prompt
// library's Resume, an "import from your idea library" card before InfoHub, 60 fps footage
export const V9 = ["v9", "v10", "v11", "v12", "v13", "v14", "v15", "v16"].includes(STORY);
// v10: preview cards hold a poster frame until enlarged; distinct GPU-queue jobs and thumbnails
export const V10 = ["v10", "v11", "v12", "v13", "v14", "v15", "v16"].includes(STORY);
// v11: the agents graph keeps v9's 3D layout and motion (only the v10 poster timing), short GPU
// chip labels, the plugins map without the details drawer and centred
export const V11 = ["v11", "v12", "v13", "v14", "v15", "v16"].includes(STORY);
// v12: steady exposure on the card footage, no graph over the phone UI, the plan tree fitted
export const V12 = ["v12", "v13", "v14", "v15", "v16"].includes(STORY);
// v13: the first-prompt shot framed on a narrower, centred composer with the instruction as the hero
export const V13 = ["v13", "v14", "v15", "v16"].includes(STORY);
// v14: Research Lines (lines.js) & Timeline Graph (timeline.js) replace team & plugins
export const V14 = ["v14", "v15", "v16"].includes(STORY);
// v16: Plan approval (approval.js), Android Native APK Simple Mode phone review & messages hub
// (phone-review.js, phone-hub.js), smoothed resources-graph.js, centered Shot 13 prompt.js
export const V16 = STORY === "v16";
// T-0566 / D-0356 / D-0357: replace WanderingEarthFPS footage behind the 4 text cards
// (Shots 7/9/12/16) with the ARK 3D Node-Sea backdrop; pass ?insbg=footage to compare legacy clips.
export const NODE_SEA_INSERTS = V16 && P.get("insbg") !== "footage";
export const SHORT_COPY = P.get("copy") === "short" || !!CUT;
/** v4 value, or the v5 one in the live stories. */
export const pick = (v4, v5) => (V5 ? v5 : v4);
/** v4, v5 or v6 value. */
export const pick3 = (v4, v5, v6) => (V6 ? v6 : V5 ? v5 : v4);
/** Folder of the live UI snapshot for this story. */
export const LIVE_DIR = V6 ? "assets/live-v6/" : "assets/live/";
