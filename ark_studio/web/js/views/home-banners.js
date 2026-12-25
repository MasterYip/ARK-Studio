// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// ARK Studio Demo: the tutorial banner on Home (extracted from overview.js so
// Home layout wiring fits the file's line budget).
import { h } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { tutorialChapters, tutorialTopic } from "../home-model.js";

// ARK Studio Demo: the chapters (units tagged tutorial:chapter) one click
// from Home instead of three levels down in Research > Topics > Story, in
// the UI language (lang:zh chapters in 中文, the English ones otherwise).
// A chapter opens in the Read view, where its links to other nodes work;
// the tutorial topic (tutorial:topic) shows every chapter as one graph.
export function tutorialBanner(ctx) {
  const chips = h("div", { class: "tutorial-chapters" });
  const graphLink = h("button", { class: "btn sm ghost tutorial-graph-link", type: "button", hidden: true },
    icon("graph", "sm"), t("home.tutorial.graph"));
  const banner = h("section", { class: "panel tutorial-banner", "aria-label": t("home.tutorial.title") },
    h("div", { class: "tutorial-head" },
      h("span", { class: "tutorial-copy" },
        h("b", null, t("home.tutorial.title")),
        h("span", { class: "muted" }, t("home.tutorial.body"))),
      graphLink),
    chips);
  api.units({ tags: "tutorial:chapter", limit: 40, slim: 1 }).then((data) => {
    const chapters = tutorialChapters(data?.items || data?.units || [], getLang());
    if (!chapters.length || !banner.isConnected) return;
    chips.append(...chapters.map((unit, index) => h("button", {
      class: "pill tutorial-chip", type: "button", dataset: { unitRef: unit.uid }, title: `${unit.uid} · ${unit.title}`,
      onclick: () => ctx.openUnit(unit.uid, null, { readOnly: true, revealPane: true }),
    }, h("b", null, String(index)), " ", String(unit.title || "").split(/[:：]/)[0])));
  }).catch(() => { /* the banner still names the tutorial */ });
  api.units({ tags: "tutorial:topic", limit: 10, slim: 1 }).then((data) => {
    const topic = tutorialTopic(data?.items || data?.units || [], getLang());
    if (!topic || !banner.isConnected) return;
    graphLink.hidden = false;
    graphLink.dataset.topicRef = topic.uid;
    graphLink.onclick = () => ctx.openTopic(topic.uid);
  }).catch(() => { /* chapters only */ });
  return banner;
}
