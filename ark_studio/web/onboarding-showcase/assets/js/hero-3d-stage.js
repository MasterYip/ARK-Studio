// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// ARK Studio 3D Multi-Device Interactive Hero Stage (v4)
// Reuses the promo video's Three.js craftsmanship (ExtrudeGeometry beveled frames,
// SDF rounded-rect UI shader with negative LOD bias for razor-sharp UI text, studio key/rim
// lighting, ultra-soft feathered ambient glow shadows, and cross-device sync pulses).
//
// Light Mode: Anodized brushed silver-gray aluminum desktop display & smartphone chassis with dark-slate inner bezels.
// Dark Mode:  Deep matte anodized space-black desktop display & smartphone chassis with subtle rim specular.
//
// Desktop (left):  Authentic ARK Studio Desktop Simple-Mode Home UI (1800x1125) for 《流浪地球 FPS》 (WanderingEarthFPS),
//                  playing live greybox-to-final wipe video inside F-0003 and syncing in real time with Phone.
// Smartphone (right): Authentic FULL-SCREEN ARK Android Native Simple UI (680x1400) with ZERO fake split-screen,
//                  reusing the exact promo-video 3-step trajectory:
//                  Phase 00 (0–4s):   SimpleFeedPage waterfall (推荐 masonry, promo buildPhoneWaterfall) -> tap F-0003 card
//                  Phase 01 (4–10s; timings below are relative to the end of Phase 00): SimpleFeedDetailActivity (F-0003 live video review + tap △ 验收 -> ✓ 已验收)
//                  Phase 02 (6–12s):  SimpleMessagesPage -> SimpleMessageCategoryActivity (评论回复 -> tap ○ 回复 -> toast)
//                  Phase 03 (12–18s): RunActivity (M3-美术渲染 full-screen chat -> type & send -> live sync to Desktop)
//
// Interaction: click/tap a device to look straight at it (click elsewhere restores the overview); mouse-only
// parallax tilt + per-element web-UI hover on the painted desktop UI
// (raycast -> screen UV -> canvas px -> innermost hit region) + clickable phase pills. No device-level glow/lift.

import * as THREE from "../vendor/three/three.module.min.js";

const FEED = 4.0;   // Phase 00: Xiaohongshu-style waterfall home feed -> tap F-0003 card
const CYCLE = 22.0; // feed intro + 3 authentic promo-video phases x 6.0s each
const FONT = 'system-ui, -apple-system, "Noto Sans CJK SC", "PingFang SC", "Microsoft YaHei", "Segoe UI", sans-serif';
const MONO = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';

const DESK_W = 1800;
const DESK_H = 1125;
const PHONE_W = 680;
const PHONE_H = 1400;

const root = document.documentElement;
const isZh = () => root.lang === "zh-CN";
const isDark = () => root.getAttribute("data-theme") === "dark";
const reduceMotion = () => !!(window.matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches);

// ------------------------------------------------------------------ easing
const clamp01 = (x) => (x < 0 ? 0 : x > 1 ? 1 : x);
const range = (t, a, b) => clamp01((t - a) / (b - a));
const easeOut = (x) => 1 - (1 - x) * (1 - x) * (1 - x);
const easeInOut = (x) => (x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2);
const easeOutBack = (x) => {
  const c1 = 1.70158;
  const c3 = c1 + 1;
  return 1 + c3 * Math.pow(x - 1, 3) + c1 * Math.pow(x - 1, 2);
};
const lerp = (a, b, t) => a + (b - a) * t;

// ------------------------------------------------------------------ localized copy (ZH / EN)
const COPY = {
  zh: {
    brandArk: "ARK",
    brandStudio: "Studio",
    project: "流浪地球 FPS",
    projectTag: "#流浪地球 FPS",
    navHome: "首页",
    navMap: "地图",
    navChat: "会话",
    langChip: "中",
    // Desktop Left Session Sidebar
    sessHeader: "会话",
    scopeAll: "全部工程",
    scopeCur: "当前工程",
    sessSelect: "M3-美术渲染 · Claude Code",
    sessRunning: "Claude Code · 运行中",
    sessToolChip: "export_wipe_60fps · F-0003",
    sessToolSub: "灰盒/成品 60fps 对比视频已上传",
    sessAgentNote: "第 2 轮返工完成：转向发动机按概念图重做，太空电梯升级为三主塔八轿厢，请在首页验收。",
    sessSyncAccept: "✓ 手机端已验收 F-0003 · 第 2 轮达标",
    sessSyncCmd: "● 手机端指令：暴雪过场切 60fps 导出",
    peer1: "M4-天气过场 · Codex",
    peer2: "M2-战斗AI · Gemini",
    peer3: "M1-灰盒关卡 · Claude",
    stWaiting: "等待回答",
    stRunning: "运行中",
    stDone: "已验收",
    stReview: "待验收",
    compHint: "描述新会话的任务",
    compHarness: "Claude Code",
    compModel: "默认模型",
    compAttach: "接入电脑",
    // Desktop Center Simple Home Feed
    searchHint: "搜索 流浪地球 FPS 节点、编号、内容…",
    aiSearch: "AI 搜索",
    askBtn: "直接问助手",
    viewRead: "阅读流",
    viewWater: "瀑布流",
    viewLines: "研究线",
    tabRec: "推荐",
    tabHot: "热榜",
    tabApprove: "审批",
    tabAccept: "验收",
    tabDecide: "决策",
    tabMine: "分配给我",
    tabComment: "评论",
    // Desktop Card 1 (F-0003)
    c1Author: "Claude Code",
    c1Type: "验收",
    c1Round: "第 2 轮",
    c1Time: "6分钟前",
    c1Collapse: "收起",
    c1Title: "M3 结果：美术、音效与特效（干净高科技、黄昏、加蓬电梯基地）",
    c1CalloutLabel: "本次请看",
    c1CalloutBody: "第 2 轮返工完成：转向发动机已按概念图重做，太空电梯升级为三主塔八轿厢，附同机位灰盒/成品对比，请验收。",
    vidTagGrey: "灰盒 · M1",
    vidTagFinal: "成品 · M3 返工后",
    vidCap1: "黄昏进场 · 60fps",
    vidCap2: "灰盒 / 成品对比",
    vidCap3: "转向发动机特写",
    inlinePlaceholder: "写下意见或批注…",
    btnAccept: "✓ 接受",
    btnAccepted: "✓ 已验收 · 手机已同步",
    btnReturn: "← 退回",
    btnNote: "批注",
    // Desktop Card 2 (D-0012)
    c2Author: "claude-cine",
    c2Type: "决策",
    c2Round: "第 1 轮",
    c2Time: "3分钟前",
    c2Title: "雨雪天气：默认开启，还是放进设置？",
    c2Summary: "暴雪与黄昏雨着色的 GPU 开销实测仅 +1.8ms，支持 60fps 稳定渲染，是否确认最后阶段默认开启？",
    optA: "A. 最后阶段默认开启 (推荐 · +1.8ms)",
    optB: "B. 仅高画质开启",
    optC: "C. 放进设置",
    btnApprove: "✓ 批准",
    // Desktop Right Inspector (F-0003)
    inspHead: "节点详情 · F-0003",
    inspTabDetail: "详情",
    inspTabComments: "评论",
    inspTabLinks: "关联",
    inspEvSec: "关联素材与论断核验",
    inspClaimOk: "✓ 论断核验通过 · 60fps 达标",
    inspMedia1: "final-approach.mp4",
    inspMedia1Sub: "黄昏进场 60fps",
    inspMedia2: "final-engine.jpg",
    inspMedia2Sub: "转向发动机 PBR",
    inspThreadSec: "实时评论与跨端同步",
    msg1Who: "claude-art",
    msg1Text: "已把侧面锚座缆绳的金属度提到 0.92，黄昏逆光下的轮廓线现在很清楚，欢迎验收第 2 轮。",
    msg2Who: "你 · 手机端",
    msg2Text: "✓ 已验收 F-0003，三主塔与黄昏光照达标。",
    msg3Who: "你 · 手机端",
    msg3Text: "收到，第 2 轮已达标。",
    msg4Who: "Claude Code",
    msg4Text: "已切 60fps 导出暴雪过场，完成后推送 F-0005。",
    inspReplyHint: "回复评论或 @智能体…",
    statusSynced: "已同步",
    // Phone Phase 01: SimpleFeedDetailActivity (F-0003)
    phDetChat: "对话 ›",
    phDetSub: "流浪地球 FPS · F-0003 · 第 2 轮 · 6分钟前",
    phDetWait: "待验收",
    phDetDone: "✓ 已验收",
    phDetFocusTitle: "审阅焦点",
    phDetFocusBody: "第 2 轮返工完成：转向发动机已按概念图重做，太空电梯升级为三主塔八轿厢，附同机位灰盒/成品对比，请验收。",
    phDetVidCap: "返工后黄昏进场画面（60fps 预览）",
    phDetSumTitle: "返工总结",
    phDetSumBody: "已按第 1 轮退回意见 (D-0010) 完成修改：转向发动机按概念图重做，加蓬太空电梯升级为干净高科技 PBR 材质与黄昏光照。",
    phDetChgTitle: "核心改动",
    phDetBullet1: "转向发动机：重做为扁平环形主体加斜撑结构，贴合概念图轮廓。",
    phDetBullet2: "太空电梯主塔：三主塔、八轿厢均布，缆绳从侧面锚座拉出。",
    phBtnAccept: "△ 验收",
    phBtnAccepted: "✓ 已验收",
    phBtnReturn: "▽ 退回",
    // Phone Phase 02a: SimpleMessagesPage (消息)
    phMsgTitle: "消息",
    phScReplies: "评论回复",
    phScMentions: "@我的",
    phScWaiting: "等待回答",
    phScAsst: "ARK 助手",
    phWaitBannerT: "等待回答 · M4-天气过场",
    phWaitBannerSub: "暴雪与黄昏雨着色的 GPU 开销仅 +1.8ms…",
    phSessSec: "会话 · 4 运行中 / 共 4",
    phNewBtn: "+ 新建",
    phHistBtn: "历史",
    phS1Name: "M3-美术渲染",
    phS1Time: "5分钟前",
    phS1Meta: "运行中 · 2 个智能体 · F-0003",
    phS1Unread: "未读",
    phS2Name: "M4-天气过场",
    phS2Time: "12分钟前",
    phS2Meta: "等待回答 · F-0005 · Claude Code",
    phS3Name: "M2-战斗AI",
    phS3Time: "38分钟前",
    phS3Meta: "运行中 · T-0003 · Claude Code",
    phS4Name: "M1-灰盒关卡",
    phS4Time: "1小时前",
    phS4Meta: "运行中 · T-0002 · Claude Code",
    feedSearchHint: "搜索动态、任务、工程…",
    feedSearchBtn: "搜索",
    feedTabs: [["推荐", null], ["热榜", null], ["验收", "3"], ["审批", "1"], ["决策", "2"], ["分配给你", null]],
    feedUnread: "未读",
    feedKindAcc: "待验收", feedKindAppr: "待审批", feedKindDec: "待决策",
    feedF5: "过场结果：开场与展示运镜",
    feedF4: "宣传镜头：灰盒与成品同机位对比",
    feedT7: "《流浪地球 FPS》核心玩法设计与 M1–M4 开发计划",
    feedD12: "雨雪天气：默认开启，还是放进设置？",
    feedD13: "暂停菜单画质预设：低 / 高 / 极致",
    feedAgo: "3小时前",
    phNav1: "首页",
    phNav2: "地图",
    phNav3: "消息",
    phNav4: "我的",
    // Phone Phase 02b: SimpleMessageCategoryActivity (评论回复)
    phComTitle: "评论回复",
    phComPending: "待处理",
    phComEarlier: "以往",
    phCom1Time: "4分钟前",
    phCom1Pre: "回复了你的评论",
    phCom1Body: "已把侧面锚座缆绳的金属度提到 0.92，黄昏逆光下的轮廓线现在很清楚，欢迎验收第 2 轮截图。",
    phCom1Orig: "原评论：塔台外侧缆绳的金属高光能再锐利一点吗？",
    phCom1Node: "M3 结果：美术、音效与特效（干净高科技、黄昏、加蓬电梯基地）",
    phCom1NodeMeta: "F-0003 · 已验收",
    phCom2Time: "3分钟前",
    phCom2Pre: "在评论中 @ 了你",
    phCom2Body: "暴雪与黄昏雨着色的 GPU 开销实测仅 +1.8ms，是否确认最后阶段默认开启？",
    phCom2Node: "雨雪天气：默认开启，还是放进设置？",
    phCom2NodeMeta: "D-0012 · 待决策",
    phCom3Time: "2分钟前",
    phCom3Body: "计划已提交审批，点击「批准」后 4 个 Agent 将立即并行启动 M1–M4 开发。",
    phCom3Node: "《流浪地球 FPS》核心玩法设计与 M1–M4 开发计划",
    phCom3NodeMeta: "T-0007 · 待审批",
    phReplyBtn: "○ 回复",
    phRepliedBtn: "✓ 已回复",
    phReplyToast: "✓ 已回复：收到，第 2 轮已达标",
    // Phone Phase 03: RunActivity (M3-美术渲染)
    phChatTitle: "M3-美术渲染",
    phChatStatus: "运行中",
    phChatU1: "转向发动机按概念图改成扁平环形加斜撑腿，顺便把黄昏湿地面反光再提亮一点。",
    phChatPromptTag: "提示词",
    phChatA1: "已按概念图重建扁平环形转向发动机和斜撑结构，湿地面 PBR 粗糙度调至 0.18，黄昏反光层次已明显增强。",
    phChatA2: "已录制并上传到 F-0003 第 2 轮审阅（原生 60fps），你在手机热榜 #1 点进去就能直接播放对比并验收。",
    phChatAttach: "F-0003 · final-approach.mp4 (60fps)",
    phChatSendText: "暴雪过场也切 60fps 导出",
    phChatA3: "收到！已切换 60fps 导出暴雪过场，渲染完成后将推送到 F-0005 待您验收。",
    phChatA3Badge: "● 正在导出 blizzard-60fps…",
    phChatPlaceholder: "给 M3-美术渲染 发消息...",
    phNow: "刚刚",
  },
  en: {
    brandArk: "ARK",
    brandStudio: "Studio",
    project: "WanderingEarthFPS",
    projectTag: "#WanderingEarthFPS",
    navHome: "Home",
    navMap: "Map",
    navChat: "Sessions",
    langChip: "EN",
    sessHeader: "Sessions",
    scopeAll: "All projects",
    scopeCur: "Current",
    sessSelect: "M3-Art-PBR · Claude Code",
    sessRunning: "Claude Code · Running",
    sessToolChip: "export_wipe_60fps · F-0003",
    sessToolSub: "Greybox / final 60fps wipe uploaded",
    sessAgentNote: "Round 2 rework done: planetary engine rebuilt per concept art, Gabon elevator upgraded to 3 towers & 8 cars.",
    sessSyncAccept: "✓ F-0003 accepted on Phone · Round 2 passed",
    sessSyncCmd: "● Phone prompt: export blizzard at 60fps",
    peer1: "M4-Weather · Codex",
    peer2: "M2-Combat-AI · Gemini",
    peer3: "M1-Greybox · Claude",
    stWaiting: "Waiting",
    stRunning: "Running",
    stDone: "Accepted",
    stReview: "Review",
    compHint: "Describe a task or steer…",
    compHarness: "Claude Code",
    compModel: "Default model",
    compAttach: "Attach host",
    searchHint: "Search WanderingEarthFPS nodes, IDs…",
    aiSearch: "AI Search",
    askBtn: "Ask Assistant",
    viewRead: "Feed",
    viewWater: "Cards",
    viewLines: "Lines",
    tabRec: "For you",
    tabHot: "Hot",
    tabApprove: "Approve",
    tabAccept: "Review",
    tabDecide: "Decide",
    tabMine: "Assigned",
    tabComment: "Comments",
    c1Author: "Claude Code",
    c1Type: "Review",
    c1Round: "Round 2",
    c1Time: "6m ago",
    c1Collapse: "Collapse",
    c1Title: "M3 Result: Art, Audio & VFX (Clean Sci-Fi, Dusk, Gabon Elevator Base)",
    c1CalloutLabel: "Review focus",
    c1CalloutBody: "Round 2 rework complete: planetary engine rebuilt to concept art, elevator upgraded to 3 towers & 8 cars, with matched greybox/final wipe.",
    vidTagGrey: "Greybox · M1",
    vidTagFinal: "Final · M3 Rework",
    vidCap1: "Dusk approach · 60fps",
    vidCap2: "Greybox / Final wipe",
    vidCap3: "Engine PBR close-up",
    inlinePlaceholder: "Add a note or comment…",
    btnAccept: "✓ Accept",
    btnAccepted: "✓ Accepted · Synced",
    btnReturn: "← Return",
    btnNote: "Note",
    c2Author: "claude-cine",
    c2Type: "Decision",
    c2Round: "Round 1",
    c2Time: "3m ago",
    c2Title: "Blizzard & Dusk Rain: Enable by Default or Put in Settings?",
    c2Summary: "Blizzard + dusk rain shading costs only +1.8ms GPU at steady 60fps. Confirm enabling by default for the finale?",
    optA: "A. Default on in finale (Rec · +1.8ms)",
    optB: "B. High preset only",
    optC: "C. Settings toggle",
    btnApprove: "✓ Approve",
    inspHead: "Details · F-0003",
    inspTabDetail: "Details",
    inspTabComments: "Comments",
    inspTabLinks: "Links",
    inspEvSec: "LINKED MEDIA & CLAIM CHECK",
    inspClaimOk: "✓ Claim check · Native 60fps",
    inspMedia1: "final-approach.mp4",
    inspMedia1Sub: "Dusk approach 60fps",
    inspMedia2: "final-engine.jpg",
    inspMedia2Sub: "Engine PBR rework",
    inspThreadSec: "LIVE COMMENTS & CROSS-DEVICE SYNC",
    msg1Who: "claude-art",
    msg1Text: "Raised side-anchor cable metallic to 0.92; dusk rim highlights read cleanly now. Ready for Round 2 review.",
    msg2Who: "You · Phone",
    msg2Text: "✓ Accepted F-0003. 3-tower skyline & dusk lighting look great.",
    msg3Who: "You · Phone",
    msg3Text: "Looks great, Round 2 approved.",
    msg4Who: "Claude Code",
    msg4Text: "Exporting blizzard cutscene at 60fps now; will push to F-0005.",
    inspReplyHint: "Reply or @agent…",
    statusSynced: "Synced",
    // Phone Phase 01: SimpleFeedDetailActivity
    phDetChat: "Chat ›",
    phDetSub: "WanderingEarthFPS · F-0003 · Round 2 · 6m ago",
    phDetWait: "Review",
    phDetDone: "✓ Accepted",
    phDetFocusTitle: "Review focus",
    phDetFocusBody: "Round 2 rework done: planetary engine rebuilt per concept art, space elevator upgraded to 3 towers & 8 cars, with matched greybox/final video.",
    phDetVidCap: "Reworked dusk approach (60fps preview)",
    phDetSumTitle: "Rework summary",
    phDetSumBody: "Updated per Round 1 feedback (D-0010): planetary engine matches concept silhouette; Gabon elevator upgraded to clean sci-fi PBR & dusk lighting.",
    phDetChgTitle: "Key changes",
    phDetBullet1: "Planetary engine: rebuilt flat-ring core + angled struts to match concept art.",
    phDetBullet2: "Elevator towers: 3 main towers & 8 balanced cars with side-anchored cables.",
    phBtnAccept: "△ Accept",
    phBtnAccepted: "✓ Accepted",
    phBtnReturn: "▽ Return",
    // Phone Phase 02a: SimpleMessagesPage
    phMsgTitle: "Messages",
    phScReplies: "Replies",
    phScMentions: "Mentions",
    phScWaiting: "Waiting",
    phScAsst: "Assistant",
    phWaitBannerT: "Waiting · M4-Weather",
    phWaitBannerSub: "Blizzard & dusk rain GPU cost is only +1.8ms…",
    phSessSec: "Sessions · 4 running / 4",
    phNewBtn: "+ New",
    phHistBtn: "History",
    phS1Name: "M3-Art-PBR",
    phS1Time: "5m ago",
    phS1Meta: "Running · 2 agents · F-0003",
    phS1Unread: "Unread",
    phS2Name: "M4-Weather",
    phS2Time: "12m ago",
    phS2Meta: "Waiting · F-0005 · Claude Code",
    phS3Name: "M2-Combat-AI",
    phS3Time: "38m ago",
    phS3Meta: "Running · T-0003 · Claude Code",
    phS4Name: "M1-Greybox",
    phS4Time: "1h ago",
    phS4Meta: "Running · T-0002 · Claude Code",
    feedSearchHint: "Search updates, tasks, projects…",
    feedSearchBtn: "Search",
    feedTabs: [["For You", null], ["Hot", null], ["Acceptance", "3"], ["Approval", "1"], ["Decision", "2"], ["Assigned", null]],
    feedUnread: "Unread",
    feedKindAcc: "Acceptance", feedKindAppr: "Approval", feedKindDec: "Decision",
    feedF5: "Cinematics result: opening and showcase camera sequences",
    feedF4: "Promo capture: greybox vs. final split comparison",
    feedT7: "Wandering Earth FPS — Core Design & M1–M4 Roadmap",
    feedD12: "Rain and snow: on by default, or a setting?",
    feedD13: "Pause menu quality presets: Low / High / Ultra",
    feedAgo: "3h ago",
    phNav1: "Home",
    phNav2: "Map",
    phNav3: "Inbox",
    phNav4: "Me",
    // Phone Phase 02b: SimpleMessageCategoryActivity
    phComTitle: "Replies",
    phComPending: "Pending",
    phComEarlier: "Earlier",
    phCom1Time: "4m ago",
    phCom1Pre: "Replied to you",
    phCom1Body: "Raised side-anchor cable metallic to 0.92; dusk rim silhouette reads crisply now. Ready for Round 2.",
    phCom1Orig: "Original: Can outer tower cable rim highlights be sharper?",
    phCom1Node: "M3 Result: Art, Audio & VFX (Clean Sci-Fi, Dusk, Gabon Base)",
    phCom1NodeMeta: "F-0003 · Accepted",
    phCom2Time: "3m ago",
    phCom2Pre: "Mentioned you",
    phCom2Body: "Blizzard + dusk rain shading costs only +1.8ms GPU. Confirm enabling by default for finale?",
    phCom2Node: "Blizzard & Dusk Rain: Enable by Default or Settings?",
    phCom2NodeMeta: "D-0012 · Decision",
    phCom3Time: "2m ago",
    phCom3Body: "Plan submitted for approval. Click Approve to launch 4 parallel agents across M1–M4.",
    phCom3Node: "WanderingEarthFPS Core Gameplay & M1–M4 Build Plan",
    phCom3NodeMeta: "T-0007 · Approval",
    phReplyBtn: "○ Reply",
    phRepliedBtn: "✓ Replied",
    phReplyToast: "✓ Replied: Looks great, Round 2 approved",
    // Phone Phase 03: RunActivity
    phChatTitle: "M3-Art-PBR",
    phChatStatus: "Running",
    phChatU1: "Rebuild the planetary engine as a flat ring with angled struts, and lift dusk wet-road reflections.",
    phChatPromptTag: "Prompt",
    phChatA1: "Rebuilt flat-ring planetary engine & angled struts per concept art; lowered wet-road PBR roughness to 0.18 for richer dusk specular.",
    phChatA2: "Recorded and uploaded the native 60fps greybox/final wipe to F-0003 Round 2 — tap #1 in Hot List on phone to watch & accept.",
    phChatAttach: "F-0003 · final-approach.mp4 (60fps)",
    phChatSendText: "Export blizzard cutscene at 60fps too",
    phChatA3: "On it! Switched blizzard cutscene export to 60fps and will push to F-0005 once ready.",
    phChatA3Badge: "● Rendering blizzard-60fps…",
    phChatPlaceholder: "Message M3-Art-PBR...",
    phNow: "Just now",
  },
};

// ------------------------------------------------------------------ palettes (UI + 3D hardware materials)
function getPalette(dark) {
  if (dark) {
    return {
      bg: "#0f141c",
      bgSub: "#141b26",
      surface: "#171f2d",
      surfaceAlt: "#1e2738",
      surfaceHover: "#253046",
      border: "#2a354a",
      borderSoft: "#222c3f",
      ink: "#edf2fa",
      sub: "#9aa8be",
      mute: "#6e7d94",
      accent: "#3b82f6",
      accentStrong: "#2563eb",
      accentSoft: "rgba(59,130,246,0.20)",
      accentText: "#93c5fd",
      calloutBg: "rgba(37,99,235,0.16)",
      green: "#10b981",
      greenSoft: "rgba(16,185,129,0.20)",
      greenText: "#34d399",
      amber: "#f59e0b",
      amberSoft: "rgba(245,158,11,0.20)",
      amberText: "#fbbf24",
      orangeBadge: "#ea580c",
      cyan: "#06b6d4",
      cyanSoft: "rgba(6,182,212,0.18)",
      cyanText: "#22d3ee",
      indigoSoft: "rgba(129,140,248,0.20)",
      indigoText: "#a5b4fc",
      red: "#ef4444",
      redSolid: "#dc2626",
      redSoft: "rgba(239,68,68,0.18)",
      redText: "#fca5a5",
      chipBg: "#222c3e",
      userBubbleBg: "#1d3162",
      userBubbleBorder: "#324f91",
      userBubbleSentBg: "#2563eb",
      sendDarkBg: "#e2e8f0",
      sendDarkFg: "#0f172a",
      // 3D Hardware Materials — Deep Matte Anodized Space Black
      deskBodyColor: 0x141720,
      deskBezelColor: 0x0d1017,
      deskStandColor: 0x1a1e29,
      deskScreenBorder: "#0d1017",
      deskMetalness: 0.44,
      deskRoughness: 0.31,
      standMetalness: 0.50,
      standRoughness: 0.29,
      deskEmissive: 0x0b101b,
      deskEmissiveIntensity: 0.14,
      phoneBodyColor: 0x12151e,
      phoneBezelColor: 0x0a0c12,
      phoneRimColor: 0x262e42,
      phoneScreenBorder: "#0a0c12",
      phoneMetalness: 0.50,
      phoneRoughness: 0.27,
      btnMetalness: 0.65,
      btnRoughness: 0.24,
      phoneEmissive: 0x0a0f19,
      phoneEmissiveIntensity: 0.14,
      hoverRimColor: 0x60a5fa,
      // Ultra-soft ambient glow opacity (ZERO hard shadows)
      ambientGlowOpacityDesk: 0.78,
      ambientGlowOpacityPhone: 0.74,
    };
  }
  return {
    bg: "#f4f6fa",
    bgSub: "#eef1f6",
    surface: "#ffffff",
    surfaceAlt: "#f6f8fb",
    surfaceHover: "#eff5ff",
    border: "#e2e8f0",
    borderSoft: "#edf1f7",
    ink: "#141c2b",
    sub: "#525f73",
    mute: "#8793a5",
    accent: "#2563eb",
    accentStrong: "#1d4ed8",
    accentSoft: "#eaf1ff",
    accentText: "#1d4ed8",
    calloutBg: "#eff6ff",
    green: "#059669",
    greenSoft: "#dcfce7",
    greenText: "#047857",
    amber: "#d97706",
    amberSoft: "#fef3c7",
    amberText: "#b45309",
    orangeBadge: "#d9580e",
    cyan: "#0891b2",
    cyanSoft: "#e0f4fa",
    cyanText: "#0e7490",
    indigoSoft: "#eef2ff",
    indigoText: "#4338ca",
    red: "#dc2626",
    redSolid: "#dc2626",
    redSoft: "#fee2e2",
    redText: "#dc2626",
    chipBg: "#eef2f7",
    userBubbleBg: "#2563eb",
    userBubbleBorder: "#1d4ed8",
    userBubbleSentBg: "#2563eb",
    sendDarkBg: "#1e293b",
    sendDarkFg: "#ffffff",
    // 3D Hardware Materials — Anodized Brushed Silver-Gray Aluminum
    deskBodyColor: 0xc2cbd8,
    deskBezelColor: 0x272f3d,
    deskStandColor: 0xb4bdcc,
    deskScreenBorder: "#272f3d",
    deskMetalness: 0.34,
    deskRoughness: 0.32,
    standMetalness: 0.40,
    standRoughness: 0.30,
    deskEmissive: 0x9aa6b8,
    deskEmissiveIntensity: 0.06,
    phoneBodyColor: 0xc4ccd9,
    phoneBezelColor: 0x222936,
    phoneRimColor: 0xaeb7c7,
    phoneScreenBorder: "#222936",
    phoneMetalness: 0.38,
    phoneRoughness: 0.28,
    btnMetalness: 0.46,
    btnRoughness: 0.24,
    phoneEmissive: 0x9aa6b8,
    phoneEmissiveIntensity: 0.06,
    hoverRimColor: 0x2563eb,
    // Ultra-soft ambient glow opacity (ZERO hard shadows)
    ambientGlowOpacityDesk: 0.74,
    ambientGlowOpacityPhone: 0.70,
  };
}

// ------------------------------------------------------------------ media loader (live <video> + instant JPEG posters)
function createMediaBank(hostEl, onMediaReady, { videos = true } = {}) {
  let held = false; // static stage (lite tier): never (re)start playback
  const wrap = document.createElement("div");
  wrap.setAttribute("aria-hidden", "true");
  wrap.style.cssText = "position:absolute;width:1px;height:1px;overflow:hidden;opacity:0.001;pointer-events:none;left:0;top:0;";
  hostEl.appendChild(wrap);

  const loadImg = (src) => {
    const img = new Image();
    img.decoding = "async";
    img.addEventListener("load", onMediaReady, { once: true });
    img.src = src;
    return img;
  };

  const makeVideo = (baseName, poster) => {
    const v = document.createElement("video");
    v.muted = true;
    v.defaultMuted = true;
    v.loop = true;
    v.playsInline = true;
    v.autoplay = true;
    v.preload = "auto";
    v.poster = poster;
    v.setAttribute("muted", "");
    v.setAttribute("loop", "");
    v.setAttribute("playsinline", "");
    v.setAttribute("autoplay", "");
    v.width = 640;
    v.height = 360;
    // lite tier: no video download at all; the player shows the greybox/final stills instead.
    if (!videos) { v.autoplay = false; v.removeAttribute("autoplay"); v.preload = "none"; wrap.appendChild(v); return v; }

    const srcWebm = document.createElement("source");
    srcWebm.src = `assets/media/${baseName}.webm`;
    srcWebm.type = "video/webm";
    const srcMp4 = document.createElement("source");
    srcMp4.src = `assets/media/${baseName}.mp4`;
    srcMp4.type = "video/mp4";
    v.appendChild(srcWebm);
    v.appendChild(srcMp4);
    wrap.appendChild(v);

    const tryPlay = () => {
      if (v.paused && !held) {
        const p = v.play();
        if (p && typeof p.catch === "function") p.catch(() => {});
      }
      onMediaReady();
    };
    v.addEventListener("loadeddata", tryPlay);
    v.addEventListener("canplay", tryPlay);
    tryPlay();
    return v;
  };

  const imgApproach = loadImg("assets/media/wefps-approach.jpg");
  // Greybox/final pairs are derived from the same M3 frames, so the wipe only changes materials and lighting.
  const imgWipe = loadImg("assets/media/wefps-wipe-m3.jpg");
  const imgApproachGrey = loadImg("assets/media/wefps-approach-grey.jpg");
  const imgEngine = loadImg("assets/media/wefps-engine.jpg");
  // Waterfall feed covers (same stills as the promo's buildPhoneWaterfall, downscaled)
  const feedImgs = {
    cine: loadImg("assets/media/wefps-cine-orbit.jpg"),
    greyVsFinal: loadImg("assets/media/wefps-grey-vs-final-m3.jpg"),
    refEngine: loadImg("assets/media/wefps-ref-engine.jpg"),
    wipeFinal: loadImg("assets/media/wefps-wipe-final.jpg"),
    greyApproach: loadImg("assets/media/wefps-grey-approach.jpg"),
  };
  const vidFinal = makeVideo("wefps-wipe-final", "assets/media/wefps-approach.jpg");
  const vidGrey = makeVideo("wefps-wipe-grey-m3", "assets/media/wefps-approach-grey.jpg");

  // Resume autoplay on first interaction if browser policy blocked initial autoplay
  const unlock = () => {
    if (!videos || held) return;
    [vidFinal, vidGrey].forEach((v) => {
      if (v.paused) {
        const p = v.play();
        if (p && typeof p.catch === "function") p.catch(() => {});
      }
    });
  };
  window.addEventListener("pointerdown", unlock, { once: true, passive: true });

  const bank = {
    hold(on) { held = on; if (on) [vidFinal, vidGrey].forEach((v) => { if (!v.paused) v.pause(); }); },
    imgApproach,
    imgWipe,
    imgApproachGrey,
    imgEngine,
    feedImgs,
    vidFinal,
    vidGrey,
    syncVideos() {
      if (!videos || held) return;
      if (vidFinal.readyState >= 2 && vidGrey.readyState >= 2) {
        if (vidFinal.paused) vidFinal.play().catch(() => {});
        if (vidGrey.paused) vidGrey.play().catch(() => {});
        // Both halves are the same shot, so more than ~2 frames of drift shows up as a moving seam.
        if (Math.abs(vidGrey.currentTime - vidFinal.currentTime) > 0.07) {
          try { vidGrey.currentTime = vidFinal.currentTime; } catch (_) {}
        }
      }
    },
  };
  return bank;
}

// ------------------------------------------------------------------ 2D canvas shape & vector icon helpers
function rrect(ctx, x, y, w, h, r) {
  const rr = Math.max(0, Math.min(r, w / 2, h / 2));
  ctx.beginPath();
  ctx.moveTo(x + rr, y);
  ctx.arcTo(x + w, y, x + w, y + h, rr);
  ctx.arcTo(x + w, y + h, x, y + h, rr);
  ctx.arcTo(x, y + h, x, y, rr);
  ctx.arcTo(x, y, x + w, y, rr);
  ctx.closePath();
}

// Desktop UI hit regions: while paintDesktop runs, every rounded rect >= 26x22 (buttons, rows, cards, inputs,
// segmented controls) is recorded so the pointer can get a normal web-UI hover state on the element under it.
let deskHitCollect = null;
let deskHitSuppress = 0;
function regHit(x, y, w, h, r = 8, solid = false) {
  if (deskHitCollect && !deskHitSuppress) deskHitCollect.push({ x, y, w, h, r, solid });
}

function fillRRect(ctx, x, y, w, h, r, fill, stroke, lineW = 1) {
  if (deskHitCollect && !deskHitSuppress && w >= 26 && h >= 22 && fill !== "transparent") {
    deskHitCollect.push({ x, y, w, h, r, solid: !stroke && typeof fill === "string" && fill.length > 0 });
  }
  rrect(ctx, x, y, w, h, r);
  if (fill) { ctx.fillStyle = fill; ctx.fill(); }
  if (stroke) { ctx.strokeStyle = stroke; ctx.lineWidth = lineW; ctx.stroke(); }
}

function drawPill(ctx, x, y, text, { bg, fg, border = null, px = 12, h = 28, r = null, fontPx = 15, weight = 700, mono = false } = {}) {
  ctx.font = `${weight} ${fontPx}px ${mono ? MONO : FONT}`;
  const tw = ctx.measureText(text).width;
  const w = tw + px * 2;
  deskHitSuppress++; // status/tag chips are not interactive -> no hover
  fillRRect(ctx, x, y, w, h, r !== null ? r : h / 2, bg, border, 1.2);
  deskHitSuppress--;
  ctx.fillStyle = fg;
  ctx.textBaseline = "middle";
  ctx.textAlign = "left";
  ctx.fillText(text, x + px, y + h / 2 + 0.5);
  return w;
}

function wrapLines(ctx, text, maxW, maxLines = 3) {
  const cjk = /[㐀-鿿]/.test(text);
  const tokens = cjk
    ? (text.match(/[A-Za-z0-9_+.\-/%#()]+|\s+|[^\sA-Za-z0-9_+.\-/%#()]/g) || [...text])
    : text.split(" ");
  const sep = cjk ? "" : " ";
  const lines = [];
  let cur = "";
  for (const tok of tokens) {
    if (cjk && !cur && /^\s+$/.test(tok)) continue;
    const nxt = cur ? cur + sep + tok : tok;
    if (ctx.measureText(nxt).width > maxW && cur) {
      lines.push(cur.trimEnd());
      cur = cjk && /^\s+$/.test(tok) ? "" : tok;
    } else {
      cur = nxt;
    }
  }
  if (cur.trim()) lines.push(cur.trimEnd());
  if (lines.length > maxLines) {
    lines.length = maxLines;
    lines[maxLines - 1] = lines[maxLines - 1].replace(/.?$/, "…");
  }
  return lines;
}

function isDrawable(src) {
  if (!src) return false;
  if (src.tagName === "VIDEO") return src.readyState >= 2 && src.videoWidth > 0 && src.videoHeight > 0;
  return !!(src.complete && src.naturalWidth > 0 && src.naturalHeight > 0);
}

function drawCover(ctx, src, x, y, w, h) {
  if (!isDrawable(src)) return false;
  const sw = src.tagName === "VIDEO" ? src.videoWidth : src.naturalWidth;
  const sh = src.tagName === "VIDEO" ? src.videoHeight : src.naturalHeight;
  const scale = Math.max(w / sw, h / sh);
  const dw = sw * scale;
  const dh = sh * scale;
  const dx = x + (w - dw) / 2;
  const dy = y + (h - dh) / 2;
  ctx.drawImage(src, dx, dy, dw, dh);
  return true;
}

function drawRoundedThumb(ctx, img, x, y, w, h, r, borderCol = null, borderW = 1.5, withPlay = false) {
  ctx.save();
  rrect(ctx, x, y, w, h, r);
  ctx.clip();
  const gr = ctx.createLinearGradient(x, y, x + w, y + h);
  gr.addColorStop(0, "#3b475c");
  gr.addColorStop(1, "#1e293b");
  ctx.fillStyle = gr;
  ctx.fillRect(x, y, w, h);
  drawCover(ctx, img, x, y, w, h);
  if (withPlay) {
    ctx.fillStyle = "rgba(10,16,28,0.34)";
    ctx.fillRect(x, y, w, h);
    ctx.beginPath();
    ctx.arc(x + w / 2, y + h / 2, Math.min(w, h) * 0.22, 0, Math.PI * 2);
    ctx.fillStyle = "rgba(15,23,42,0.72)";
    ctx.fill();
    icoPlay(ctx, x + w / 2 + 1.5, y + h / 2, Math.min(w, h) * 0.11, "#ffffff");
  }
  ctx.restore();
  if (borderCol) {
    rrect(ctx, x, y, w, h, r);
    ctx.strokeStyle = borderCol;
    ctx.lineWidth = borderW;
    ctx.stroke();
  }
}

// ---- Time layer (v11 perf) ----
// A few parts of a screen change with time alone while everything else holds still: the playing wipe video,
// the live-session dot, the composer caret. While a full paint is being recorded (timeOps !== null) each such
// part snapshots the pixels under it and keeps its painter (timeOp); things drawn later that may cover it
// (hover tint, touch indicators) keep theirs too (postOp). A later frame can then repaint only those parts,
// in the same order with the same transforms, onto the cached static pixels: the result is the full repaint.
let timeOps = null;
let postOps = null;
let underPool = null;
function grabUnder(src, x, y, w, h, idx) {
  let c = underPool && underPool[idx];
  if (!c || c.width !== w || c.height !== h) {
    c = document.createElement("canvas");
    c.width = w; c.height = h;
    if (underPool) underPool[idx] = c;
  }
  const g = c.getContext("2d");
  g.clearRect(0, 0, w, h);
  g.drawImage(src, x, y, w, h, 0, 0, w, h);
  return c;
}
// 2D state a replayed painter may rely on without setting it itself.
const OP_STATE = ["globalAlpha", "globalCompositeOperation", "font", "textAlign", "textBaseline", "lineWidth", "fillStyle", "strokeStyle", "lineCap", "lineJoin"];
const grabState = (ctx) => OP_STATE.map((k) => ctx[k]);
function putState(ctx, st) { OP_STATE.forEach((k, i) => { ctx[k] = st[i]; }); }
function timeOp(ctx, x, y, w, h, t, draw) {
  if (timeOps) {
    const m = ctx.getTransform();
    // device-px rectangle (+1 px for the border stroke / antialiasing that spill past the logical box; any wider
    // and it would cut into neighbours painted later, which a replay does not redraw)
    const x0 = Math.floor(m.a * x + m.e) - 1, y0 = Math.floor(m.d * y + m.f) - 1;
    const x1 = Math.ceil(m.a * (x + w) + m.e) + 1, y1 = Math.ceil(m.d * (y + h) + m.f) + 1;
    const cv = ctx.canvas;
    const r = [Math.max(0, x0), Math.max(0, y0), Math.min(cv.width, x1), Math.min(cv.height, y1)];
    const ok = m.b === 0 && m.c === 0 && r[2] > r[0] && r[3] > r[1];
    const op = { ctx, m, draw, state: grabState(ctx), mark: postOps ? postOps.length : 0, ok, x: r[0], y: r[1], w: r[2] - r[0], h: r[3] - r[1] };
    if (ok) op.under = grabUnder(cv, op.x, op.y, op.w, op.h, timeOps.length);
    timeOps.push(op);
  }
  draw(ctx, t);
}
function postOp(ctx, draw) {
  if (postOps) postOps.push({ ctx, m: ctx.getTransform(), state: grabState(ctx), draw });
  draw(ctx);
}

// Live Wandering Earth FPS greybox <-> final wipe video player (shared by Desktop & Phone F-0003)
function drawWipeVideoPlayer(ctx, media, x, y, w, h, r, t, T, opts = {}) {
  timeOp(ctx, x, y, w, h, t, (c, tt) => drawWipeVideoPlayerNow(c, media, x, y, w, h, r, tt, T, opts));
}

function drawWipeVideoPlayerNow(ctx, media, x, y, w, h, r, t, T, opts = {}) {
  const { compact = false, badgeRight = "1 / 3", dark = false } = opts;
  ctx.save();
  rrect(ctx, x, y, w, h, r);
  ctx.clip();

  // Warm dusk fallback gradient while first frame decodes
  const bgGr = ctx.createLinearGradient(x, y, x, y + h);
  bgGr.addColorStop(0, "#5c4d49");
  bgGr.addColorStop(0.55, "#826b5c");
  bgGr.addColorStop(1, "#222936");
  ctx.fillStyle = bgGr;
  ctx.fillRect(x, y, w, h);

  // Smooth oscillating greybox <-> final wipe (at t=2.6s sits around ~0.40 so ~60% golden-dusk final art shines!)
  const wipeFrac = 0.20 + 0.56 * (0.5 + 0.5 * Math.cos(t * 0.72));
  const cutX = x + w * wipeFrac;

  const finalSrc = isDrawable(media.vidFinal) ? media.vidFinal : media.imgApproach;
  const greySrc = isDrawable(media.vidGrey) ? media.vidGrey : media.imgWipe;

  if (isDrawable(media.vidFinal) && isDrawable(media.vidGrey)) {
    // Full live video wipe: greybox video on left, final dusk video on right
    drawCover(ctx, greySrc, x, y, w, h);
    ctx.save();
    ctx.beginPath();
    ctx.rect(cutX, y, x + w - cutX, h);
    ctx.clip();
    drawCover(ctx, finalSrc, x, y, w, h);
    ctx.restore();
  } else {
    // Fallback before both video tracks decode: the same still as greybox / final
    drawCover(ctx, media.imgApproachGrey, x, y, w, h);
    ctx.save();
    ctx.beginPath();
    ctx.rect(cutX, y, x + w - cutX, h);
    ctx.clip();
    drawCover(ctx, media.imgApproach, x, y, w, h);
    ctx.restore();
  }

  // Subtle top & bottom gradient scrims for legible overlays
  const topScrim = ctx.createLinearGradient(x, y, x, y + h * 0.28);
  topScrim.addColorStop(0, "rgba(8,12,20,0.52)");
  topScrim.addColorStop(1, "rgba(8,12,20,0)");
  ctx.fillStyle = topScrim;
  ctx.fillRect(x, y, w, h * 0.28);

  const botScrim = ctx.createLinearGradient(x, y + h * 0.68, x, y + h);
  botScrim.addColorStop(0, "rgba(8,12,20,0)");
  botScrim.addColorStop(1, "rgba(8,12,20,0.74)");
  ctx.fillStyle = botScrim;
  ctx.fillRect(x, y + h * 0.68, w, h * 0.32);

  // Iconic promo-video blue wipe divider line + round ⇆ handle
  ctx.fillStyle = "rgba(59,130,246,0.92)";
  ctx.fillRect(cutX - 1.5, y, 3, h);
  const handleR = compact ? 13 : 16;
  ctx.beginPath();
  ctx.arc(cutX, y + h * 0.48, handleR, 0, Math.PI * 2);
  ctx.fillStyle = "#2563eb";
  ctx.fill();
  ctx.lineWidth = 2.2;
  ctx.strokeStyle = "#ffffff";
  ctx.stroke();
  ctx.fillStyle = "#ffffff";
  ctx.font = `800 ${compact ? 13 : 15}px ${FONT}`;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  ctx.fillText("⇆", cutX, y + h * 0.48 + 0.5);
  ctx.textAlign = "left";

  // Top-left VIDEO badge + greybox tag
  const pad = compact ? 10 : 14;
  const tagH = compact ? 24 : 28;
  const tagFs = compact ? 12.5 : 14.5;
  const vw = drawPill(ctx, x + pad, y + pad, "VIDEO", {
    bg: "rgba(10,15,24,0.74)", fg: "#ffffff", px: compact ? 9 : 11, h: tagH, r: 7, fontPx: tagFs, weight: 800, mono: true,
  });
  ctx.font = `700 ${compact ? 11.5 : 13.5}px ${FONT}`;
  const greyTagR = x + pad + vw + 7 + ctx.measureText(T.vidTagGrey).width + (compact ? 16 : 20);
  // Each side's label only shows while its side of the divider is wide enough to hold it.
  if (cutX > greyTagR + 8) {
    drawPill(ctx, x + pad + vw + 7, y + pad, T.vidTagGrey, {
      bg: "rgba(15,23,42,0.68)", fg: "#e2e8f0", px: compact ? 8 : 10, h: tagH, r: 7, fontPx: compact ? 11.5 : 13.5, weight: 700,
    });
  }

  // Top-right counter badge (1 / 3)
  ctx.font = `750 ${tagFs}px ${MONO}`;
  const rw = ctx.measureText(badgeRight).width + (compact ? 18 : 22);
  drawPill(ctx, x + w - pad - rw, y + pad, badgeRight, {
    bg: "rgba(10,15,24,0.72)", fg: "#ffffff", px: compact ? 9 : 11, h: tagH, r: tagH / 2, fontPx: tagFs, mono: true,
  });

  // Bottom playback progress bar + Final label + 60fps timecode
  const barY = y + h - (compact ? 22 : 28);
  const vidDur = (isDrawable(media.vidFinal) && media.vidFinal.duration > 0.2) ? media.vidFinal.duration : 5.0;
  const vidCur = isDrawable(media.vidFinal) ? (media.vidFinal.currentTime % vidDur) : (t % vidDur);
  const prog = clamp01(vidCur / vidDur);

  // Subtle green live-playing indicator + timecode
  ctx.beginPath();
  ctx.arc(x + pad + 5, barY - (compact ? 14 : 18), 4, 0, Math.PI * 2);
  ctx.fillStyle = "#34d399";
  ctx.fill();
  const mm = (sec) => `00:0${Math.min(9, Math.floor(sec))}`;
  ctx.fillStyle = "#f1f5f9";
  ctx.font = `700 ${compact ? 12 : 14}px ${MONO}`;
  ctx.fillText(`${mm(vidCur)} / ${mm(vidDur)} · 60fps`, x + pad + 15, barY - (compact ? 14 : 18));

  // Final label pill above right side of progress bar
  ctx.font = `700 ${compact ? 11.5 : 13.5}px ${FONT}`;
  const fw = ctx.measureText(T.vidTagFinal).width + (compact ? 16 : 20);
  if (cutX < x + w - pad - fw - 8) {
    drawPill(ctx, x + w - pad - fw, barY - (compact ? 27 : 32), T.vidTagFinal, {
      bg: "rgba(15,23,42,0.72)", fg: "#93c5fd", px: compact ? 8 : 10, h: compact ? 22 : 25, r: 6, fontPx: compact ? 11.5 : 13.5, weight: 700,
    });
  }

  // Sleek scrub track
  const trackW = w - pad * 2;
  fillRRect(ctx, x + pad, barY, trackW, compact ? 4.5 : 5.5, 3, "rgba(255,255,255,0.28)", null);
  fillRRect(ctx, x + pad, barY, Math.max(8, trackW * prog), compact ? 4.5 : 5.5, 3, "#60a5fa", null);
  ctx.beginPath();
  ctx.arc(x + pad + Math.max(8, trackW * prog), barY + (compact ? 2.25 : 2.75), compact ? 5 : 6, 0, Math.PI * 2);
  ctx.fillStyle = "#ffffff";
  ctx.fill();

  ctx.restore();
  rrect(ctx, x, y, w, h, r);
  ctx.strokeStyle = dark ? "rgba(148,163,184,0.22)" : "rgba(15,23,42,0.12)";
  ctx.lineWidth = 1.3;
  ctx.stroke();
}

function drawArkMark(ctx, x, y, s) {
  ctx.save();
  ctx.translate(x, y);
  ctx.scale(s / 100, s / 100);
  ctx.beginPath();
  ctx.moveTo(50, 8); ctx.lineTo(95, 86); ctx.lineTo(58, 86); ctx.lineTo(50, 62); ctx.closePath();
  ctx.fillStyle = "#2563eb"; ctx.fill();
  ctx.beginPath();
  ctx.moveTo(50, 8); ctx.lineTo(5, 86); ctx.lineTo(42, 86); ctx.lineTo(50, 62); ctx.closePath();
  ctx.fillStyle = "#1d4ed8"; ctx.fill();
  ctx.restore();
}

function drawAvatar(ctx, cx, cy, r, bg, text) {
  ctx.beginPath();
  ctx.arc(cx, cy, r, 0, Math.PI * 2);
  ctx.fillStyle = bg;
  ctx.fill();
  ctx.fillStyle = "#ffffff";
  ctx.font = `750 ${Math.round(r * 0.92)}px ${FONT}`;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  ctx.fillText(text, cx, cy + 0.5);
  ctx.textAlign = "left";
}

function icoPlay(ctx, cx, cy, r, color) {
  ctx.save();
  ctx.fillStyle = color;
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.72, cy - r * 0.88);
  ctx.lineTo(cx + r * 0.95, cy);
  ctx.lineTo(cx - r * 0.72, cy + r * 0.88);
  ctx.closePath();
  ctx.fill();
  ctx.restore();
}

function icoBack(ctx, cx, cy, r, color, lw = 2.8) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx + r * 0.35, cy - r * 0.75);
  ctx.lineTo(cx - r * 0.42, cy);
  ctx.lineTo(cx + r * 0.35, cy + r * 0.75);
  ctx.stroke();
  ctx.restore();
}

function icoMenu(ctx, cx, cy, r, color, lw = 2.6) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.85, cy - r * 0.58); ctx.lineTo(cx + r * 0.85, cy - r * 0.58);
  ctx.moveTo(cx - r * 0.85, cy); ctx.lineTo(cx + r * 0.85, cy);
  ctx.moveTo(cx - r * 0.85, cy + r * 0.58); ctx.lineTo(cx + r * 0.85, cy + r * 0.58);
  ctx.stroke();
  ctx.restore();
}

function icoBroom(ctx, cx, cy, r, color, lw = 2.1) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx, cy - r * 0.85); ctx.lineTo(cx, cy - r * 0.12);
  ctx.moveTo(cx - r * 0.55, cy - r * 0.12); ctx.lineTo(cx + r * 0.55, cy - r * 0.12);
  ctx.lineTo(cx + r * 0.76, cy + r * 0.78); ctx.lineTo(cx - r * 0.76, cy + r * 0.78); ctx.closePath();
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.26, cy + r * 0.25); ctx.lineTo(cx - r * 0.32, cy + r * 0.76);
  ctx.moveTo(cx + r * 0.26, cy + r * 0.25); ctx.lineTo(cx + r * 0.32, cy + r * 0.76);
  ctx.stroke();
  ctx.restore();
}

function icoInboxTray(ctx, cx, cy, r, color, lw = 2.1) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  fillRRect(ctx, cx - r * 0.82, cy - r * 0.65, r * 1.64, r * 1.32, 4, "transparent", color, lw);
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.82, cy + r * 0.08);
  ctx.lineTo(cx - r * 0.32, cy + r * 0.08);
  ctx.lineTo(cx - r * 0.18, cy + r * 0.32);
  ctx.lineTo(cx + r * 0.18, cy + r * 0.32);
  ctx.lineTo(cx + r * 0.32, cy + r * 0.08);
  ctx.lineTo(cx + r * 0.82, cy + r * 0.08);
  ctx.stroke();
  ctx.restore();
}

function icoPencil(ctx, cx, cy, r, color, lw = 2.1) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.72, cy + r * 0.72);
  ctx.lineTo(cx - r * 0.54, cy + r * 0.18);
  ctx.lineTo(cx + r * 0.42, cy - r * 0.78);
  ctx.lineTo(cx + r * 0.78, cy - r * 0.42);
  ctx.lineTo(cx - r * 0.18, cy + r * 0.54);
  ctx.closePath();
  ctx.stroke();
  ctx.restore();
}

function icoEye(ctx, cx, cy, r, color, lw = 2.1) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.88, cy);
  ctx.quadraticCurveTo(cx, cy - r * 0.78, cx + r * 0.88, cy);
  ctx.quadraticCurveTo(cx, cy + r * 0.78, cx - r * 0.88, cy);
  ctx.stroke();
  ctx.beginPath();
  ctx.arc(cx, cy, r * 0.28, 0, Math.PI * 2);
  ctx.stroke();
  ctx.restore();
}

function icoBulb(ctx, cx, cy, r, color, lw = 2.2) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.arc(cx, cy - r * 0.18, r * 0.56, Math.PI * 0.78, Math.PI * 2.22);
  ctx.lineTo(cx + r * 0.28, cy + r * 0.52);
  ctx.lineTo(cx - r * 0.28, cy + r * 0.52);
  ctx.closePath();
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.22, cy + r * 0.78); ctx.lineTo(cx + r * 0.22, cy + r * 0.78);
  ctx.stroke();
  ctx.restore();
}

function icoSearch(ctx, cx, cy, r, color, lw = 2) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.beginPath(); ctx.arc(cx - r * 0.14, cy - r * 0.14, r * 0.62, 0, Math.PI * 2); ctx.stroke();
  ctx.beginPath(); ctx.moveTo(cx + r * 0.30, cy + r * 0.30); ctx.lineTo(cx + r * 0.82, cy + r * 0.82); ctx.stroke();
  ctx.restore();
}

function icoRefresh(ctx, cx, cy, r, color, lw = 2) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath(); ctx.arc(cx, cy, r * 0.72, -Math.PI * 0.72, Math.PI * 0.88); ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.65, cy - r * 0.18);
  ctx.lineTo(cx - r * 0.44, cy - r * 0.65);
  ctx.lineTo(cx - r * 0.02, cy - r * 0.42);
  ctx.stroke();
  ctx.restore();
}

function icoSparkle(ctx, cx, cy, r, color) {
  ctx.save();
  ctx.fillStyle = color;
  const star = (x, y, rad) => {
    ctx.beginPath();
    ctx.moveTo(x, y - rad);
    ctx.quadraticCurveTo(x, y, x + rad, y);
    ctx.quadraticCurveTo(x, y, x, y + rad);
    ctx.quadraticCurveTo(x, y, x - rad, y);
    ctx.quadraticCurveTo(x, y, x, y - rad);
    ctx.fill();
  };
  star(cx - r * 0.12, cy - r * 0.08, r * 0.72);
  star(cx + r * 0.56, cy + r * 0.48, r * 0.36);
  ctx.restore();
}

function icoLayers(ctx, cx, cy, r, color, lw = 1.9) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx, cy - r * 0.72);
  ctx.lineTo(cx + r * 0.82, cy - r * 0.28);
  ctx.lineTo(cx, cy + r * 0.16);
  ctx.lineTo(cx - r * 0.82, cy - r * 0.28);
  ctx.closePath();
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.78, cy + r * 0.18);
  ctx.lineTo(cx, cy + r * 0.60);
  ctx.lineTo(cx + r * 0.78, cy + r * 0.18);
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.78, cy + r * 0.52);
  ctx.lineTo(cx, cy + r * 0.92);
  ctx.lineTo(cx + r * 0.78, cy + r * 0.52);
  ctx.stroke();
  ctx.restore();
}

function icoMoonSun(ctx, cx, cy, r, color, dark, lw = 1.9) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  if (dark) {
    ctx.beginPath(); ctx.arc(cx, cy, r * 0.38, 0, Math.PI * 2); ctx.stroke();
    for (let i = 0; i < 8; i++) {
      const a = (i * Math.PI) / 4;
      ctx.beginPath();
      ctx.moveTo(cx + Math.cos(a) * r * 0.58, cy + Math.sin(a) * r * 0.58);
      ctx.lineTo(cx + Math.cos(a) * r * 0.84, cy + Math.sin(a) * r * 0.84);
      ctx.stroke();
    }
  } else {
    ctx.beginPath();
    ctx.arc(cx + r * 0.08, cy, r * 0.68, Math.PI * 0.22, Math.PI * 1.72);
    ctx.arc(cx + r * 0.42, cy - r * 0.26, r * 0.54, Math.PI * 1.48, Math.PI * 0.45, true);
    ctx.closePath();
    ctx.stroke();
  }
  ctx.restore();
}

function icoChat(ctx, cx, cy, r, color, lw = 2) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  const w = r * 1.56, h = r * 1.24;
  ctx.beginPath();
  ctx.moveTo(cx - w / 2 + 3, cy - h / 2);
  ctx.lineTo(cx + w / 2 - 3, cy - h / 2);
  ctx.quadraticCurveTo(cx + w / 2, cy - h / 2, cx + w / 2, cy - h / 2 + 3);
  ctx.lineTo(cx + w / 2, cy + h / 2 - 3);
  ctx.quadraticCurveTo(cx + w / 2, cy + h / 2, cx + w / 2 - 3, cy + h / 2);
  ctx.lineTo(cx - w * 0.12, cy + h / 2);
  ctx.lineTo(cx - w * 0.46, cy + h * 0.82);
  ctx.lineTo(cx - w * 0.36, cy + h / 2);
  ctx.lineTo(cx - w / 2 + 3, cy + h / 2);
  ctx.quadraticCurveTo(cx - w / 2, cy + h / 2, cx - w / 2, cy + h / 2 - 3);
  ctx.lineTo(cx - w / 2, cy - h / 2 + 3);
  ctx.quadraticCurveTo(cx - w / 2, cy - h / 2, cx - w / 2 + 3, cy - h / 2);
  ctx.stroke();
  ctx.restore();
}

function icoInfo(ctx, cx, cy, r, color, lw = 1.9) {
  ctx.save();
  ctx.strokeStyle = color; ctx.fillStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.beginPath(); ctx.arc(cx, cy, r * 0.78, 0, Math.PI * 2); ctx.stroke();
  ctx.beginPath(); ctx.arc(cx, cy - r * 0.28, r * 0.11, 0, Math.PI * 2); ctx.fill();
  ctx.beginPath(); ctx.moveTo(cx, cy - r * 0.04); ctx.lineTo(cx, cy + r * 0.38); ctx.stroke();
  ctx.restore();
}

function icoGear(ctx, cx, cy, r, color, lw = 1.9) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.beginPath(); ctx.arc(cx, cy, r * 0.32, 0, Math.PI * 2); ctx.stroke();
  ctx.beginPath(); ctx.arc(cx, cy, r * 0.62, 0, Math.PI * 2); ctx.stroke();
  for (let i = 0; i < 6; i++) {
    const a = (i * Math.PI) / 3;
    ctx.beginPath();
    ctx.moveTo(cx + Math.cos(a) * r * 0.62, cy + Math.sin(a) * r * 0.62);
    ctx.lineTo(cx + Math.cos(a) * r * 0.86, cy + Math.sin(a) * r * 0.86);
    ctx.stroke();
  }
  ctx.restore();
}

function icoStar(ctx, cx, cy, r, color, lw = 1.8) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineJoin = "round";
  ctx.beginPath();
  for (let i = 0; i < 10; i++) {
    const rad = i % 2 === 0 ? r * 0.84 : r * 0.38;
    const a = -Math.PI / 2 + (i * Math.PI) / 5;
    const x = cx + Math.cos(a) * rad;
    const y = cy + Math.sin(a) * rad;
    if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
  }
  ctx.closePath();
  ctx.stroke();
  ctx.restore();
}

function icoClock(ctx, cx, cy, r, color, lw = 1.8) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.beginPath(); ctx.arc(cx, cy, r * 0.78, 0, Math.PI * 2); ctx.stroke();
  ctx.beginPath(); ctx.moveTo(cx, cy - r * 0.42); ctx.lineTo(cx, cy); ctx.lineTo(cx + r * 0.34, cy + r * 0.16); ctx.stroke();
  ctx.restore();
}

function icoClip(ctx, cx, cy, r, color, lw = 1.8) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round";
  ctx.translate(cx, cy); ctx.rotate(-Math.PI / 4);
  ctx.beginPath();
  ctx.moveTo(-r * 0.55, -r * 0.15);
  ctx.lineTo(r * 0.42, -r * 0.15);
  ctx.arc(r * 0.42, r * 0.10, r * 0.25, -Math.PI / 2, Math.PI / 2);
  ctx.lineTo(-r * 0.35, r * 0.35);
  ctx.arc(-r * 0.35, r * 0.18, r * 0.17, Math.PI / 2, Math.PI * 1.5);
  ctx.lineTo(r * 0.25, r * 0.01);
  ctx.stroke();
  ctx.restore();
}

function icoFolder(ctx, cx, cy, r, color, lw = 1.7) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.85, cy - r * 0.55);
  ctx.lineTo(cx - r * 0.15, cy - r * 0.55);
  ctx.lineTo(cx + r * 0.05, cy - r * 0.30);
  ctx.lineTo(cx + r * 0.85, cy - r * 0.30);
  ctx.lineTo(cx + r * 0.85, cy + r * 0.62);
  ctx.lineTo(cx - r * 0.85, cy + r * 0.62);
  ctx.closePath();
  ctx.stroke();
  ctx.restore();
}

function icoBell(ctx, cx, cy, r, color, lw = 1.7) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.arc(cx, cy - r * 0.15, r * 0.50, Math.PI, 0);
  ctx.lineTo(cx + r * 0.68, cy + r * 0.42);
  ctx.lineTo(cx - r * 0.68, cy + r * 0.42);
  ctx.closePath();
  ctx.stroke();
  ctx.beginPath(); ctx.arc(cx, cy + r * 0.58, r * 0.14, 0, Math.PI); ctx.stroke();
  ctx.restore();
}

function icoDock(ctx, x, y, w, h, side, active, muteColor, activeColor) {
  ctx.save();
  const col = active ? activeColor : muteColor;
  fillRRect(ctx, x, y, w, h, 3, "transparent", col, 1.5);
  if (side === "left") {
    ctx.fillStyle = col;
    ctx.fillRect(x + 2, y + 2, Math.round(w * 0.34), h - 4);
  } else if (side === "right") {
    ctx.fillStyle = col;
    ctx.fillRect(x + w - Math.round(w * 0.34) - 2, y + 2, Math.round(w * 0.34), h - 4);
  } else if (side === "bottom") {
    ctx.beginPath();
    ctx.moveTo(x + 2, y + h - 5); ctx.lineTo(x + w - 2, y + h - 5);
    ctx.strokeStyle = col; ctx.lineWidth = 1.3; ctx.stroke();
  }
  ctx.restore();
}

function icoHome(ctx, cx, cy, r, color, lw = 2.4) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.85, cy - r * 0.05);
  ctx.lineTo(cx, cy - r * 0.82);
  ctx.lineTo(cx + r * 0.85, cy - r * 0.05);
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.62, cy - r * 0.18);
  ctx.lineTo(cx - r * 0.62, cy + r * 0.78);
  ctx.lineTo(cx + r * 0.62, cy + r * 0.78);
  ctx.lineTo(cx + r * 0.62, cy - r * 0.18);
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.22, cy + r * 0.78);
  ctx.lineTo(cx - r * 0.22, cy + r * 0.22);
  ctx.lineTo(cx + r * 0.22, cy + r * 0.22);
  ctx.lineTo(cx + r * 0.22, cy + r * 0.78);
  ctx.stroke();
  ctx.restore();
}

function icoMap(ctx, cx, cy, r, color, lw = 2.2) {
  ctx.save();
  ctx.strokeStyle = color; ctx.lineWidth = lw; ctx.lineCap = "round"; ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.82, cy - r * 0.56);
  ctx.lineTo(cx - r * 0.26, cy - r * 0.76);
  ctx.lineTo(cx + r * 0.28, cy - r * 0.52);
  ctx.lineTo(cx + r * 0.82, cy - r * 0.74);
  ctx.lineTo(cx + r * 0.82, cy + r * 0.56);
  ctx.lineTo(cx + r * 0.28, cy + r * 0.76);
  ctx.lineTo(cx - r * 0.26, cy + r * 0.52);
  ctx.lineTo(cx - r * 0.82, cy + r * 0.74);
  ctx.closePath();
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.26, cy - r * 0.76); ctx.lineTo(cx - r * 0.26, cy + r * 0.52);
  ctx.moveTo(cx + r * 0.28, cy - r * 0.52); ctx.lineTo(cx + r * 0.28, cy + r * 0.76);
  ctx.stroke();
  ctx.restore();
}

function icoImage(ctx, cx, cy, r, color, lw = 2.0) {
  ctx.save();
  ctx.strokeStyle = color; ctx.fillStyle = color; ctx.lineWidth = lw; ctx.lineJoin = "round";
  fillRRect(ctx, cx - r * 0.78, cy - r * 0.66, r * 1.56, r * 1.32, 3, "transparent", color, lw);
  ctx.beginPath(); ctx.arc(cx - r * 0.30, cy - r * 0.22, r * 0.16, 0, Math.PI * 2); ctx.fill();
  ctx.beginPath();
  ctx.moveTo(cx - r * 0.68, cy + r * 0.52);
  ctx.lineTo(cx - r * 0.12, cy + r * 0.04);
  ctx.lineTo(cx + r * 0.18, cy + r * 0.30);
  ctx.lineTo(cx + r * 0.44, cy + r * 0.08);
  ctx.lineTo(cx + r * 0.70, cy + r * 0.52);
  ctx.stroke();
  ctx.restore();
}

// Soft translucent promo-video touch indicator + expanding tap ripple
function drawTouchIndicator(ctx, x, y, vis, pressK, rippleK, color) {
  if ((rippleK > 0 && rippleK < 1) || vis > 0.02) postOp(ctx, (c) => drawTouchIndicatorNow(c, x, y, vis, pressK, rippleK, color));
}
function drawTouchIndicatorNow(ctx, x, y, vis, pressK, rippleK, color) {
  if (rippleK > 0 && rippleK < 1) {
    ctx.save();
    ctx.beginPath();
    ctx.arc(x, y, 16 + rippleK * 58, 0, Math.PI * 2);
    ctx.strokeStyle = color;
    ctx.globalAlpha = (1 - rippleK) * 0.85;
    ctx.lineWidth = 4.2 * (1 - rippleK * 0.55);
    ctx.stroke();
    ctx.beginPath();
    ctx.arc(x, y, 10 + rippleK * 24, 0, Math.PI * 2);
    ctx.fillStyle = color;
    ctx.globalAlpha = (1 - rippleK) * 0.22;
    ctx.fill();
    ctx.restore();
  }
  if (vis > 0.02) {
    ctx.save();
    ctx.globalAlpha = vis;
    const rad = 22 * (1 - 0.18 * pressK);
    ctx.beginPath();
    ctx.arc(x, y, rad + 6, 0, Math.PI * 2);
    ctx.fillStyle = color;
    ctx.globalAlpha = vis * 0.18;
    ctx.fill();
    ctx.globalAlpha = vis * 0.88;
    ctx.beginPath();
    ctx.arc(x, y, rad, 0, Math.PI * 2);
    ctx.fillStyle = "rgba(255,255,255,0.28)";
    ctx.fill();
    ctx.lineWidth = 3.2;
    ctx.strokeStyle = color;
    ctx.stroke();
    ctx.beginPath();
    ctx.arc(x, y, 5.5, 0, Math.PI * 2);
    ctx.fillStyle = "#ffffff";
    ctx.fill();
    ctx.restore();
  }
}

// ------------------------------------------------------------------ 18s 3-Phase Timeline (Promo-Video Trajectory)
function computeTimeline(t) {
  const raw = ((t % CYCLE) + CYCLE) % CYCLE;
  // Phase 00 (raw 0–FEED): waterfall feed; the rest of the cycle keeps its original 18s timings on ct.
  const inFeed = raw < FEED;
  const ct = inFeed ? 0 : raw - FEED;
  const feedScroll = easeInOut(range(raw, 0.55, 1.65));
  const tapFeedVis = range(raw, 1.95, 2.25) * (1 - range(raw, 3.10, 3.40));
  const tapFeedMove = easeInOut(range(raw, 2.00, 2.60));
  const tapFeedPress = Math.sin(Math.PI * range(raw, 2.70, 3.00));
  const tapFeedRipple = range(raw, 2.80, 3.50);
  const kToDetail = easeInOut(range(raw, 3.55, 3.98));
  // Phase 0 (0.0–6.0s):   Phone Detail (F-0003 live video) -> tap △ 验收 at 3.6s -> Desktop syncs accepted
  // Phase 1 (6.0–12.0s):  Phone Messages (6.0–8.0s, tap 评论回复 at 7.45s) -> Comments (8.0–12.0s, tap ○ 回复 at 9.8s -> toast + Desktop sync)
  // Phase 2 (12.0–18.0s): Phone Chat (M3-美术渲染, type 13.1–15.1s -> tap ↑ at 15.5s -> bubble + agent reply + Desktop sync)
  const phase = ct < 6.0 ? 0 : ct < 12.0 ? 1 : 2;

  // Phone screen cross-fade/slide progress
  const kToMsg = easeInOut(range(ct, 5.82, 6.22));
  const kToCom = easeInOut(range(ct, 7.78, 8.18));
  const kToChat = easeInOut(range(ct, 11.80, 12.20));
  const kLoopWrap = easeInOut(range(ct, 17.68, 18.0));

  let phoneScreen = "detail";
  if (inFeed) phoneScreen = "feed";
  else if (ct >= 12.0) phoneScreen = "chat";
  else if (ct >= 8.0) phoneScreen = "comments";
  else if (ct >= 6.0) phoneScreen = "messages";

  // Phase 01: Accept on Phone at t=3.60s -> Desktop syncs at 3.85..4.45s
  const tapAcceptVis = range(ct, 2.75, 3.05) * (1 - range(ct, 3.88, 4.18));
  const tapAcceptMove = easeInOut(range(ct, 2.80, 3.35));
  const tapAcceptPress = Math.sin(Math.PI * range(ct, 3.45, 3.76));
  const tapAcceptRipple = range(ct, 3.56, 4.35);
  const phoneAcceptK = easeOut(range(ct, 3.62, 4.12));
  const deskSyncAcceptK = easeOut(range(ct, 3.85, 4.45));

  // Phase 02a: Tap 评论回复 on Messages page at t=7.45s
  const tapMsgVis = range(ct, 6.75, 7.02) * (1 - range(ct, 7.62, 7.86));
  const tapMsgMove = easeInOut(range(ct, 6.80, 7.25));
  const tapMsgPress = Math.sin(Math.PI * range(ct, 7.34, 7.62));
  const tapMsgRipple = range(ct, 7.42, 7.95);

  // Phase 02b: Tap ○ 回复 on Comments page at t=9.80s -> emerald toast + Desktop sync
  const tapReplyVis = range(ct, 9.00, 9.28) * (1 - range(ct, 10.05, 10.35));
  const tapReplyMove = easeInOut(range(ct, 9.05, 9.58));
  const tapReplyPress = Math.sin(Math.PI * range(ct, 9.68, 9.96));
  const tapReplyRipple = range(ct, 9.78, 10.55);
  const phoneReplyK = easeOut(range(ct, 9.85, 10.35));
  const replyToastK = easeOutBack(range(ct, 9.88, 10.36)) * (1 - range(ct, 11.45, 11.78));
  const deskSyncReplyK = easeOut(range(ct, 10.05, 10.65));

  // Phase 03: Live typing in M3-美术渲染 (13.1..15.1s) -> tap ↑ at 15.50s -> sent bubble + agent reply + Desktop sync
  const typeFrac = range(ct, 13.10, 15.10);
  const composerActiveK = range(ct, 12.95, 13.15) * (1 - range(ct, 15.52, 15.66));
  const tapSendVis = range(ct, 14.85, 15.12) * (1 - range(ct, 15.72, 15.98));
  const tapSendMove = easeInOut(range(ct, 14.90, 15.32));
  const tapSendPress = Math.sin(Math.PI * range(ct, 15.38, 15.66));
  const tapSendRipple = range(ct, 15.48, 16.22);
  const chatSentK = easeOut(range(ct, 15.54, 16.05));
  const chatReplyK = easeOut(range(ct, 16.18, 16.82));
  const deskSyncChatK = easeOut(range(ct, 15.72, 16.45));

  // Sync burst along 3D Bezier arc (Phone -> Desktop: dir = -1)
  const syncActive =
    (ct >= 3.62 && ct < 5.35) ||
    (ct >= 9.85 && ct < 11.35) ||
    (ct >= 15.52 && ct < 17.50);
  const syncPulseDir = syncActive ? -1 : 0;
  const pendingCount = deskSyncAcceptK > 0.5 ? 2 : 3;

  return {
    raw,
    ct,
    phase,
    pill: inFeed ? 0 : phase + 1,
    inFeed,
    feedScroll,
    tapFeedVis,
    tapFeedMove,
    tapFeedPress,
    tapFeedRipple,
    kToDetail,
    phoneScreen,
    kToMsg,
    kToCom,
    kToChat,
    kLoopWrap,
    tapAcceptVis,
    tapAcceptMove,
    tapAcceptPress,
    tapAcceptRipple,
    phoneAcceptK,
    deskSyncAcceptK,
    tapMsgVis,
    tapMsgMove,
    tapMsgPress,
    tapMsgRipple,
    tapReplyVis,
    tapReplyMove,
    tapReplyPress,
    tapReplyRipple,
    phoneReplyK,
    replyToastK,
    deskSyncReplyK,
    typeFrac,
    composerActiveK,
    tapSendVis,
    tapSendMove,
    tapSendPress,
    tapSendRipple,
    chatSentK,
    chatReplyK,
    deskSyncChatK,
    syncPulseDir,
    pendingCount,
  };
}

// ------------------------------------------------------------------ Desktop UI Painter (1800 x 1125)
// Authentic ARK Studio Desktop Simple-Mode Home for 《流浪地球 FPS》 (WanderingEarthFPS)
function paintDesktop(ctx, W, H, t, st, hoverPt, media, hitsOut) {
  const dark = isDark();
  const C = getPalette(dark);
  const hits = [];
  deskHitCollect = hits;
  const T = isZh() ? COPY.zh : COPY.en;

  ctx.clearRect(0, 0, W, H);
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);

  const TOP = 64;
  const STATUS_H = 34;
  const BODY_Y = TOP;
  const BODY_BOT = H - STATUS_H;
  const BODY_H = BODY_BOT - BODY_Y;

  const RAIL_W = 54;
  const LEFT_W = 342;
  const RIGHT_W = 414;
  const LEFT_X = RAIL_W;
  const MID_X = RAIL_W + LEFT_W;
  const MID_W = W - MID_X - RIGHT_W; // 990px
  const RIGHT_X = W - RIGHT_W;

  // ==================== 1. TOP HEADER BAR ====================
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 0, W, TOP);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, TOP - 1, W, 1);

  drawArkMark(ctx, 18, 16, 32);
  ctx.textBaseline = "middle";
  ctx.textAlign = "left";
  ctx.fillStyle = C.ink;
  ctx.font = `800 24px ${FONT}`;
  const arkW = ctx.measureText(T.brandArk).width;
  ctx.fillText(T.brandArk, 58, TOP / 2 + 1);
  ctx.fillStyle = C.sub;
  ctx.font = `450 23px ${FONT}`;
  ctx.fillText(T.brandStudio, 58 + arkW + 5, TOP / 2 + 1);

  // Project pill (orange dot + 流浪地球 FPS ▾)
  const projX = 212;
  ctx.font = `650 16.5px ${FONT}`;
  const projTextW = ctx.measureText(T.project).width;
  const projW = Math.max(166, projTextW + 64);
  fillRRect(ctx, projX, 13, projW, 38, 11, C.surface, C.border, 1.3);
  ctx.beginPath(); ctx.arc(projX + 20, TOP / 2, 5.5, 0, Math.PI * 2);
  ctx.fillStyle = "#d97706"; ctx.fill();
  ctx.fillStyle = C.ink;
  ctx.fillText(T.project, projX + 34, TOP / 2 + 1);
  ctx.fillStyle = C.mute;
  ctx.font = `600 15px ${FONT}`;
  ctx.fillText("▾", projX + projW - 22, TOP / 2 + 1);

  // Simple Mode Tabs: 首页 [count] | 地图 | 会话
  let nx = projX + projW + 16;
  const homeW = isZh() ? 98 : 106;
  fillRRect(ctx, nx, 12, homeW, 40, 11, C.accent, null);
  ctx.fillStyle = "#ffffff";
  ctx.font = `700 17.5px ${FONT}`;
  ctx.fillText(T.navHome, nx + 16, TOP / 2 + 1);
  ctx.beginPath(); ctx.arc(nx + homeW - 22, TOP / 2, 12, 0, Math.PI * 2);
  ctx.fillStyle = C.orangeBadge; ctx.fill();
  ctx.fillStyle = "#ffffff";
  ctx.font = `750 14px ${MONO}`;
  ctx.textAlign = "center";
  ctx.fillText(String(st.pendingCount), nx + homeW - 22, TOP / 2 + 0.5);
  ctx.textAlign = "left";

  nx += homeW + 22;
  ctx.fillStyle = C.sub;
  ctx.font = `600 17.5px ${FONT}`;
  regHit(nx - 10, 12, ctx.measureText(T.navMap).width + 20, 40, 10);
  ctx.fillText(T.navMap, nx, TOP / 2 + 1);
  nx += isZh() ? 64 : 68;
  regHit(nx - 10, 12, ctx.measureText(T.navChat).width + 20, 40, 10);
  ctx.fillText(T.navChat, nx, TOP / 2 + 1);

  // Right utility icons
  const utilY = TOP / 2;
  const langX = W - 36;
  ctx.fillStyle = C.sub;
  ctx.font = `650 16.5px ${FONT}`;
  ctx.textAlign = "center";
  ctx.fillText(T.langChip, langX, utilY + 1);
  ctx.textAlign = "left";
  for (let i = 0; i < 5; i++) regHit(langX - 19 - i * 48, 13, 38, 38, 10);
  icoMoonSun(ctx, langX - 46, utilY, 10.5, C.sub, dark, 2.0);
  icoLayers(ctx, langX - 94, utilY, 10.5, C.sub, 1.9);
  icoSparkle(ctx, langX - 142, utilY, 11, C.sub);
  icoRefresh(ctx, langX - 190, utilY, 10.5, C.sub, 2.0);
  fillRRect(ctx, langX - 258, 13, 38, 38, 10, C.bgSub, null);
  icoSearch(ctx, langX - 239, utilY, 10.5, C.sub, 2.0);

  // ==================== 2. FAR-LEFT ACTIVITY RAIL ====================
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, BODY_Y, RAIL_W, BODY_H);
  ctx.fillStyle = C.border;
  ctx.fillRect(RAIL_W - 1, BODY_Y, 1, BODY_H);

  const rcx = RAIL_W / 2;
  [BODY_Y + 38, BODY_Y + 92, BODY_Y + 202, BODY_BOT - 128, BODY_BOT - 78].forEach((yy) => regHit(7, yy - 20, 40, 40, 10));
  icoSearch(ctx, rcx, BODY_Y + 38, 10.5, C.sub, 2.0);
  icoSparkle(ctx, rcx, BODY_Y + 92, 11.5, C.sub);
  fillRRect(ctx, 7, BODY_Y + 126, 40, 40, 10, C.accentSoft, null);
  fillRRect(ctx, 0, BODY_Y + 134, 3.5, 24, 2, C.accent, null);
  icoChat(ctx, rcx, BODY_Y + 146, 11, C.accent, 2.1);
  icoLayers(ctx, rcx, BODY_Y + 202, 11, C.sub, 1.9);
  icoInfo(ctx, rcx, BODY_BOT - 128, 11, C.sub, 1.9);
  icoGear(ctx, rcx, BODY_BOT - 78, 11, C.sub, 1.9);
  drawAvatar(ctx, rcx, BODY_BOT - 28, 16, "#db2777", "MY");

  // ==================== 3. LEFT SIDEBAR (SESSIONS) ====================
  ctx.fillStyle = C.surface;
  ctx.fillRect(LEFT_X, BODY_Y, LEFT_W, BODY_H);
  ctx.fillStyle = C.border;
  ctx.fillRect(LEFT_X + LEFT_W - 1, BODY_Y, 1, BODY_H);

  const shH = 50;
  ctx.fillStyle = C.ink;
  ctx.font = `700 18px ${FONT}`;
  ctx.fillText(T.sessHeader, LEFT_X + 18, BODY_Y + shH / 2 + 1);
  ctx.fillStyle = C.sub;
  ctx.font = `600 20px ${FONT}`;
  ctx.textAlign = "center";
  ctx.fillText("+", LEFT_X + LEFT_W - 114, BODY_Y + shH / 2 + 1);
  ctx.font = `600 17px ${FONT}`;
  [114, 82, 50, 22].forEach((o) => regHit(LEFT_X + LEFT_W - o - 14, BODY_Y + shH / 2 - 14, 28, 28, 7));
  ctx.fillText("↗", LEFT_X + LEFT_W - 82, BODY_Y + shH / 2 + 1);
  ctx.fillText("···", LEFT_X + LEFT_W - 50, BODY_Y + shH / 2 + 1);
  ctx.font = `500 20px ${FONT}`;
  ctx.fillText("×", LEFT_X + LEFT_W - 22, BODY_Y + shH / 2 + 1);
  ctx.textAlign = "left";
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(LEFT_X, BODY_Y + shH, LEFT_W - 1, 1);

  let ly = BODY_Y + shH + 14;
  const segW = isZh() ? 196 : 206;
  fillRRect(ctx, LEFT_X + 16, ly, segW, 34, 9, C.bgSub, C.borderSoft, 1.1);
  fillRRect(ctx, LEFT_X + 16 + segW / 2, ly + 3, segW / 2 - 3, 28, 7, C.surface, C.border, 1.1);
  ctx.textAlign = "center";
  ctx.fillStyle = C.sub; ctx.font = `550 14px ${FONT}`;
  ctx.fillText(T.scopeAll, LEFT_X + 16 + segW * 0.25, ly + 17.5);
  ctx.fillStyle = C.ink; ctx.font = `700 14px ${FONT}`;
  ctx.fillText(T.scopeCur, LEFT_X + 16 + segW * 0.75 - 1, ly + 17.5);
  ctx.textAlign = "left";
  ly += 46;

  // Active session selector: M3-美术渲染 · Claude Code ▾
  fillRRect(ctx, LEFT_X + 16, ly, LEFT_W - 32, 40, 9, C.surface, st.deskSyncChatK > 0.2 ? C.accent : C.border, st.deskSyncChatK > 0.2 ? 1.8 : 1.3);
  const dotY = ly;
  timeOp(ctx, LEFT_X + 27, dotY + 13, 14, 14, t, (c, tt) => {
    c.beginPath(); c.arc(LEFT_X + 34, dotY + 20, 5, 0, Math.PI * 2);
    c.fillStyle = C.green;
    c.globalAlpha = 0.55 + 0.45 * (0.5 + 0.5 * Math.sin(tt * 3.4));
    c.fill();
    c.globalAlpha = 1;
  });
  ctx.fillStyle = C.ink;
  ctx.font = `650 15px ${FONT}`;
  ctx.fillText(T.sessSelect, LEFT_X + 47, ly + 20.5);
  ctx.fillStyle = C.mute; ctx.font = `600 14px ${FONT}`;
  ctx.fillText("▾", LEFT_X + LEFT_W - 32, ly + 20.5);
  ly += 52;

  const rW = drawPill(ctx, LEFT_X + 16, ly, "● " + T.sessRunning, {
    bg: C.greenSoft, fg: C.greenText, px: 10, h: 27, fontPx: 13, weight: 700,
  });
  drawPill(ctx, LEFT_X + 16 + rW + 8, ly, "F-0003", {
    bg: C.chipBg, fg: C.sub, px: 9, h: 27, fontPx: 12.5, mono: true, weight: 650,
  });
  ly += 38;

  // Tool chip
  fillRRect(ctx, LEFT_X + 16, ly, LEFT_W - 32, 64, 10, C.surfaceAlt, C.borderSoft, 1.2);
  ctx.fillStyle = C.greenText;
  ctx.font = `750 13.5px ${MONO}`;
  ctx.fillText("✓ " + T.sessToolChip, LEFT_X + 26, ly + 22);
  ctx.fillStyle = C.sub;
  ctx.font = `500 13px ${FONT}`;
  ctx.fillText(T.sessToolSub, LEFT_X + 26, ly + 45);
  ly += 74;

  // Agent note
  ctx.font = `500 14.5px ${FONT}`;
  const agNoteLines = wrapLines(ctx, T.sessAgentNote, LEFT_W - 56, 3);
  const agBoxH = 22 + agNoteLines.length * 22;
  fillRRect(ctx, LEFT_X + 16, ly, LEFT_W - 32, agBoxH, 10, C.surface, C.border, 1.2);
  ctx.fillStyle = C.ink;
  agNoteLines.forEach((ln, idx) => ctx.fillText(ln, LEFT_X + 26, ly + 22 + idx * 22));
  ly += agBoxH + 10;

  // Live phone-synced session pills
  if (st.deskSyncAcceptK > 0.06) {
    ctx.save();
    ctx.globalAlpha = st.deskSyncAcceptK;
    ctx.font = `650 13px ${FONT}`;
    const d1Lines = wrapLines(ctx, T.sessSyncAccept, LEFT_W - 52, 2);
    const d1H = 16 + d1Lines.length * 20;
    fillRRect(ctx, LEFT_X + 16, ly, LEFT_W - 32, d1H, 9, C.greenSoft, C.green, 1.1);
    ctx.fillStyle = C.greenText;
    d1Lines.forEach((ln, idx) => ctx.fillText(ln, LEFT_X + 26, ly + 18 + idx * 20));
    ctx.restore();
    ly += d1H + 9;
  }
  if (st.deskSyncChatK > 0.06) {
    ctx.save();
    ctx.globalAlpha = st.deskSyncChatK;
    ctx.font = `650 13px ${FONT}`;
    const d2Lines = wrapLines(ctx, T.sessSyncCmd, LEFT_W - 52, 2);
    const d2H = 16 + d2Lines.length * 20;
    fillRRect(ctx, LEFT_X + 16, ly, LEFT_W - 32, d2H, 9, C.accentSoft, C.accent, 1.2);
    ctx.fillStyle = C.accentText;
    d2Lines.forEach((ln, idx) => ctx.fillText(ln, LEFT_X + 26, ly + 18 + idx * 20));
    ctx.restore();
    ly += d2H + 9;
  }

  // Parallel peer sessions strip (M4-天气过场, M2-战斗AI, M1-灰盒关卡)
  const compH = 188;
  const compY = BODY_BOT - compH - 12;
  const peerY = compY - 148;
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(LEFT_X + 16, peerY, LEFT_W - 32, 1);
  const peers = [
    { label: T.peer1, dot: C.amber, st: T.stWaiting, sBg: C.amberSoft, sFg: C.amberText },
    { label: T.peer2, dot: C.green, st: T.stRunning, sBg: C.greenSoft, sFg: C.greenText },
    { label: T.peer3, dot: C.green, st: T.stRunning, sBg: C.greenSoft, sFg: C.greenText },
  ];
  let pyRow = peerY + 10;
  for (const pr of peers) {
    fillRRect(ctx, LEFT_X + 16, pyRow, LEFT_W - 32, 38, 8, C.surfaceAlt, C.borderSoft, 1.1);
    ctx.beginPath(); ctx.arc(LEFT_X + 31, pyRow + 19, 4.2, 0, Math.PI * 2);
    ctx.fillStyle = pr.dot; ctx.fill();
    ctx.fillStyle = C.ink;
    ctx.font = `600 13.5px ${FONT}`;
    ctx.fillText(pr.label, LEFT_X + 43, pyRow + 19.5);
    ctx.font = `700 12px ${FONT}`;
    const stW = ctx.measureText(pr.st).width + 16;
    drawPill(ctx, LEFT_X + LEFT_W - 22 - stW, pyRow + 7.5, pr.st, {
      bg: pr.sBg, fg: pr.sFg, px: 8, h: 23, fontPx: 12,
    });
    pyRow += 44;
  }

  // Bottom Composer Card
  const compX = LEFT_X + 14;
  const compW = LEFT_W - 28;
  fillRRect(ctx, compX, compY, compW, compH, 14, C.surface, C.border, 1.3);
  ctx.fillStyle = C.mute; ctx.font = `500 15px ${FONT}`;
  ctx.fillText(T.compHint, compX + 16, compY + 26);

  const r1Y = compY + 62;
  ctx.beginPath(); ctx.arc(compX + 30, r1Y + 16, 15, 0, Math.PI * 2);
  ctx.fillStyle = C.surfaceAlt; ctx.fill();
  ctx.strokeStyle = C.border; ctx.lineWidth = 1.2; ctx.stroke();
  ctx.fillStyle = C.sub; ctx.font = `600 19px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("+", compX + 30, r1Y + 17);
  ctx.textAlign = "left";

  fillRRect(ctx, compX + 54, r1Y, 166, 32, 9, C.surfaceAlt, C.border, 1.2);
  ctx.fillStyle = C.ink; ctx.font = `600 14px ${FONT}`;
  ctx.fillText(T.compHarness, compX + 66, r1Y + 16.5);
  ctx.fillStyle = C.mute; ctx.fillText("▾", compX + 200, r1Y + 16.5);

  const r2Y = compY + 104;
  fillRRect(ctx, compX + 14, r2Y, 150, 32, 9, C.surfaceAlt, C.border, 1.2);
  ctx.fillStyle = C.sub; ctx.font = `550 14px ${FONT}`;
  ctx.fillText(T.compModel, compX + 26, r2Y + 16.5);
  ctx.fillStyle = C.mute; ctx.fillText("▾", compX + 144, r2Y + 16.5);

  ctx.beginPath(); ctx.arc(compX + compW - 30, r2Y + 16, 17, 0, Math.PI * 2);
  ctx.fillStyle = C.sendDarkBg; ctx.fill();
  ctx.fillStyle = C.sendDarkFg; ctx.font = `800 18px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("↑", compX + compW - 30, r2Y + 17);
  ctx.textAlign = "left";

  const r3Y = compY + 146;
  fillRRect(ctx, compX + 14, r3Y, 118, 28, 8, C.surfaceAlt, C.borderSoft, 1.1);
  icoClip(ctx, compX + 29, r3Y + 14, 6.8, C.sub, 1.5);
  ctx.fillStyle = C.sub; ctx.font = `550 13px ${FONT}`;
  ctx.fillText(T.compAttach + " ▾", compX + 42, r3Y + 14.5);
  icoGear(ctx, compX + 150, r3Y + 14, 8, C.mute, 1.6);

  // ==================== 4. CENTER SIMPLE HOME FEED ====================
  const padX = 28;
  const cx = MID_X + padX;
  const cw = MID_W - padX * 2;
  let my = BODY_Y + 18;

  const askW = isZh() ? 146 : 158;
  const viewW = isZh() ? 266 : 234;
  const searchW = cw - askW - viewW - 24;

  fillRRect(ctx, cx, my, searchW, 46, 23, C.surface, C.border, 1.4);
  icoSearch(ctx, cx + 25, my + 23, 9.2, C.mute, 1.9);
  ctx.fillStyle = C.mute; ctx.font = `500 15px ${FONT}`;
  ctx.fillText(T.searchHint, cx + 43, my + 23.5);

  const aiBoxW = isZh() ? 126 : 136;
  const aiX = cx + searchW - aiBoxW - 8;
  fillRRect(ctx, aiX, my + 7, aiBoxW, 32, 16, C.bgSub, C.borderSoft, 1.1);
  icoSparkle(ctx, aiX + 16, my + 23, 7.5, C.sub);
  ctx.fillStyle = C.sub; ctx.font = `600 13.5px ${FONT}`;
  ctx.fillText(T.aiSearch, aiX + 28, my + 23.5);
  fillRRect(ctx, aiX + aiBoxW - 38, my + 13, 30, 20, 10, C.border, null);
  ctx.beginPath(); ctx.arc(aiX + aiBoxW - 28, my + 23, 7.5, 0, Math.PI * 2);
  ctx.fillStyle = C.surface; ctx.fill();

  const askX = cx + searchW + 12;
  fillRRect(ctx, askX, my, askW, 46, 12, C.accent, null);
  icoSparkle(ctx, askX + 24, my + 23, 8.5, "#ffffff");
  ctx.fillStyle = "#ffffff"; ctx.font = `700 15.5px ${FONT}`;
  ctx.fillText(T.askBtn, askX + 38, my + 23.5);

  const vx = askX + askW + 12;
  fillRRect(ctx, vx, my, viewW, 46, 12, C.surface, C.border, 1.3);
  const seg3 = viewW / 3;
  fillRRect(ctx, vx + 4, my + 4, seg3 - 4, 38, 9, C.accentSoft, null);
  ctx.textAlign = "center";
  ctx.fillStyle = C.accentText; ctx.font = `700 14px ${FONT}`;
  ctx.fillText("≡ " + T.viewRead, vx + seg3 * 0.5 + 1, my + 23.5);
  ctx.fillStyle = C.sub; ctx.font = `550 14px ${FONT}`;
  ctx.fillText("⊞ " + T.viewWater, vx + seg3 * 1.5, my + 23.5);
  ctx.fillText("⧉ " + T.viewLines, vx + seg3 * 2.5 - 1, my + 23.5);
  ctx.textAlign = "left";
  my += 62;

  // Channel underline tabs
  const tabs = [
    { label: T.tabRec, count: st.pendingCount, active: true },
    { label: T.tabHot, count: st.pendingCount, active: false },
    { label: T.tabApprove, count: 1, active: false },
    { label: T.tabAccept, count: st.deskSyncAcceptK > 0.5 ? 0 : 1, active: false },
    { label: T.tabDecide, count: 1, active: false },
    { label: T.tabMine, count: 0, active: false },
    { label: T.tabComment, count: st.deskSyncReplyK > 0.5 ? 0 : 1, active: false, sepBefore: true },
  ];
  let tx = cx + 2;
  for (const tb of tabs) {
    if (tb.sepBefore) {
      ctx.fillStyle = C.border;
      ctx.fillRect(tx - 10, my + 4, 1.2, 22);
      tx += 6;
    }
    ctx.font = `${tb.active ? 750 : 550} 17px ${FONT}`;
    const lw = ctx.measureText(tb.label).width;
    if (!tb.active) regHit(tx - 8, my - 4, lw + (tb.count > 0 ? 18 : 0) + 16, 40, 8);
    ctx.fillStyle = tb.active ? C.ink : C.sub;
    ctx.fillText(tb.label, tx, my + 16);
    let extraW = 0;
    if (tb.count > 0) {
      ctx.fillStyle = tb.active ? C.accentText : C.mute;
      ctx.font = `650 13.5px ${MONO}`;
      ctx.fillText(String(tb.count), tx + lw + 6, my + 16);
      extraW = 18;
    }
    if (tb.active) {
      fillRRect(ctx, tx, my + 34, lw + extraW, 3.5, 2, C.accent, null);
    }
    tx += lw + extraW + (isZh() ? 24 : 18);
  }
  icoStar(ctx, tx + 6, my + 15, 9, C.mute, 1.8);
  icoClock(ctx, tx + 34, my + 15, 9, C.mute, 1.8);

  ctx.fillStyle = C.border;
  ctx.fillRect(cx, my + 39, cw, 1);
  my += 52;

  // ---- CARD 1: F-0003 Wandering Earth FPS Live Video Review Card ----
  const c1H = 548;
  const accepted1 = st.deskSyncAcceptK;
  const c1Border = accepted1 > 0.4 ? C.green : (dark ? "#345180" : "#93c5fd");
  fillRRect(ctx, cx, my, cw, c1H, 14, C.surface, c1Border, accepted1 > 0.4 ? 2.2 : 1.6);

  let cy = my + 30;
  drawAvatar(ctx, cx + 34, cy, 15, "#2563eb", "C");
  let mx = cx + 58;
  ctx.fillStyle = C.ink; ctx.font = `650 16px ${FONT}`;
  ctx.fillText(T.c1Author, mx, cy + 1);
  mx += ctx.measureText(T.c1Author).width + 12;

  mx += drawPill(ctx, mx, cy - 13, T.c1Type, { bg: C.cyanSoft, fg: C.cyanText, px: 10, h: 26, r: 7, fontPx: 14, weight: 700 }) + 8;
  mx += drawPill(ctx, mx, cy - 13, "P0", { bg: C.redSolid, fg: "#ffffff", px: 9, h: 26, r: 7, fontPx: 13.5, mono: true, weight: 800 }) + 8;
  mx += drawPill(ctx, mx, cy - 13, "F-0003", { bg: C.chipBg, fg: C.sub, px: 10, h: 26, r: 7, fontPx: 13.5, mono: true, weight: 650 }) + 8;
  drawPill(ctx, mx, cy - 13, T.c1Round, { bg: C.chipBg, fg: C.sub, px: 10, h: 26, r: 7, fontPx: 13.5, weight: 600 });

  const colBtnW = isZh() ? 74 : 94;
  fillRRect(ctx, cx + cw - 22 - colBtnW, cy - 15, colBtnW, 30, 8, C.surface, C.border, 1.2);
  ctx.fillStyle = C.sub; ctx.font = `600 13.5px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText(T.c1Collapse + " ⌃", cx + cw - 22 - colBtnW / 2, cy + 0.5);
  ctx.textAlign = "right";
  ctx.fillStyle = C.mute; ctx.font = `500 14.5px ${FONT}`;
  ctx.fillText(T.c1Time, cx + cw - 34 - colBtnW, cy + 1);
  ctx.textAlign = "left";

  // Card 1 Title
  cy += 38;
  ctx.fillStyle = C.ink;
  ctx.font = `750 ${isZh() ? 22.5 : 21}px ${FONT}`;
  const titleLines = wrapLines(ctx, T.c1Title, cw - 44, 1);
  ctx.fillText(titleLines[0] || T.c1Title, cx + 22, cy);

  // Blue-left-border Review Focus callout
  cy += 22;
  const callH = 48;
  fillRRect(ctx, cx + 22, cy, cw - 44, callH, 8, C.calloutBg, null);
  fillRRect(ctx, cx + 22, cy, 4.5, callH, 2.5, C.accent, null);
  ctx.fillStyle = C.accentText; ctx.font = `750 14.5px ${FONT}`;
  const clW = ctx.measureText(T.c1CalloutLabel).width;
  ctx.fillText(T.c1CalloutLabel, cx + 36, cy + 24.5);
  ctx.fillStyle = C.ink; ctx.font = `500 14.5px ${FONT}`;
  const clLines = wrapLines(ctx, T.c1CalloutBody, cw - 82 - clW, 1);
  ctx.fillText(clLines[0] || "", cx + 36 + clW + 12, cy + 24.5);
  cy += callH + 14;

  // LIVE WANDERING EARTH FPS VIDEO + 3 THUMBNAILS RAIL
  const mediaH = 310;
  const vidW = Math.round((cw - 44) * 0.65);
  const railX = cx + 22 + vidW + 14;
  const railW = cw - 44 - vidW - 14;

  drawWipeVideoPlayer(ctx, media, cx + 22, cy, vidW, mediaH, 12, t, T, { compact: false, badgeRight: "1 / 3", dark });

  // 3 stacked real Wandering Earth FPS thumbnails on right side of media showcase
  const thumbItems = [
    { img: media.imgApproach, cap: T.vidCap1, active: true },
    { img: media.imgWipe, cap: T.vidCap2, active: false },
    { img: media.imgEngine, cap: T.vidCap3, active: false },
  ];
  const thGap = 10;
  const thH = (mediaH - thGap * 2) / 3;
  thumbItems.forEach((ti, idx) => {
    const ty = cy + idx * (thH + thGap);
    fillRRect(ctx, railX, ty, railW, thH, 10, ti.active ? C.accentSoft : C.surfaceAlt, ti.active ? C.accent : C.borderSoft, ti.active ? 1.8 : 1.1);
    const picW = Math.round(thH * 1.42);
    drawRoundedThumb(ctx, ti.img, railX + 6, ty + 6, picW, thH - 12, 7, ti.active ? C.accent : null, 1.5, ti.active);
    ctx.fillStyle = ti.active ? C.accentText : C.ink;
    ctx.font = `${ti.active ? 750 : 600} 13.5px ${FONT}`;
    const capLines = wrapLines(ctx, ti.cap, railW - picW - 22, 2);
    capLines.forEach((ln, li) => ctx.fillText(ln, railX + picW + 14, ty + (capLines.length === 1 ? thH / 2 : thH * 0.38 + li * 20)));
  });

  // Card 1 Inline Action Row
  const actDivY = my + c1H - 70;
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(cx + 22, actDivY, cw - 44, 1);

  const actY = actDivY + 12;
  const actH = 44;
  const rightIconsW = 96;
  const noteBtnW = isZh() ? 88 : 88;
  const retBtnW = isZh() ? 92 : 100;
  const accBtnW = accepted1 > 0.5 ? (isZh() ? 208 : 204) : (isZh() ? 106 : 114);
  const actionsTotalW = accBtnW + (accepted1 > 0.5 ? 0 : retBtnW + noteBtnW + 20) + rightIconsW + 24;
  const inpW = Math.max(250, cw - 44 - actionsTotalW);

  fillRRect(ctx, cx + 22, actY, inpW, actH, 10, C.surfaceAlt, C.border, 1.2);
  ctx.fillStyle = C.mute; ctx.font = `500 14.5px ${FONT}`;
  ctx.fillText(T.inlinePlaceholder, cx + 36, actY + actH / 2 + 0.5);

  const btnX = cx + 22 + inpW + 12;
  fillRRect(ctx, btnX, actY, accBtnW, actH, 10, accepted1 > 0.5 ? C.green : C.accent, null);
  ctx.fillStyle = "#ffffff"; ctx.font = `750 15.5px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText(accepted1 > 0.5 ? T.btnAccepted : T.btnAccept, btnX + accBtnW / 2, actY + actH / 2 + 0.5);
  ctx.textAlign = "left";

  if (accepted1 <= 0.5) {
    let bxNext = btnX + accBtnW + 10;
    fillRRect(ctx, bxNext, actY, retBtnW, actH, 10, C.surface, C.border, 1.2);
    ctx.fillStyle = C.sub; ctx.font = `600 15px ${FONT}`; ctx.textAlign = "center";
    ctx.fillText(T.btnReturn, bxNext + retBtnW / 2, actY + actH / 2 + 0.5);
    bxNext += retBtnW + 10;
    fillRRect(ctx, bxNext, actY, noteBtnW, actH, 10, C.surface, C.border, 1.2);
    ctx.fillStyle = C.sub; ctx.font = `600 15px ${FONT}`; ctx.textAlign = "center";
    ctx.fillText("✎ " + T.btnNote, bxNext + noteBtnW / 2, actY + actH / 2 + 0.5);
    ctx.textAlign = "left";
  }

  const iconBaseX = cx + cw - 22 - 78;
  icoStar(ctx, iconBaseX, actY + actH / 2, 9.2, C.mute, 1.7);
  icoChat(ctx, iconBaseX + 32, actY + actH / 2, 8.8, C.mute, 1.7);
  icoClip(ctx, iconBaseX + 64, actY + actH / 2, 9.2, C.mute, 1.7);

  // ---- CARD 2: D-0012 Weather Decision Card ----
  my += c1H + 16;
  const c2H = BODY_BOT - my - 16;
  fillRRect(ctx, cx, my, cw, c2H, 14, C.surface, C.border, 1.3);

  let c2y = my + 28;
  drawAvatar(ctx, cx + 34, c2y, 14.5, "#059669", "C");
  let m2x = cx + 58;
  ctx.fillStyle = C.ink; ctx.font = `650 15.5px ${FONT}`;
  ctx.fillText(T.c2Author, m2x, c2y + 1);
  m2x += ctx.measureText(T.c2Author).width + 12;
  m2x += drawPill(ctx, m2x, c2y - 12.5, T.c2Type, { bg: C.indigoSoft, fg: C.indigoText, px: 10, h: 25, r: 7, fontPx: 13.5, weight: 700 }) + 8;
  m2x += drawPill(ctx, m2x, c2y - 12.5, "P1", { bg: C.amber, fg: "#ffffff", px: 9, h: 25, r: 7, fontPx: 13, mono: true, weight: 800 }) + 8;
  m2x += drawPill(ctx, m2x, c2y - 12.5, "D-0012", { bg: C.chipBg, fg: C.sub, px: 10, h: 25, r: 7, fontPx: 13, mono: true, weight: 650 }) + 8;
  drawPill(ctx, m2x, c2y - 12.5, T.c2Round, { bg: C.chipBg, fg: C.sub, px: 10, h: 25, r: 7, fontPx: 13, weight: 600 });

  ctx.textAlign = "right";
  ctx.fillStyle = C.mute; ctx.font = `500 14px ${FONT}`;
  ctx.fillText(T.c2Time, cx + cw - 24, c2y + 1);
  ctx.textAlign = "left";

  c2y += 38;
  ctx.fillStyle = C.ink; ctx.font = `750 22px ${FONT}`;
  ctx.fillText(T.c2Title, cx + 22, c2y);

  c2y += 28;
  ctx.fillStyle = C.sub; ctx.font = `500 15.5px ${FONT}`;
  const c2SumLines = wrapLines(ctx, T.c2Summary, cw - 44, 1);
  ctx.fillText(c2SumLines[0] || "", cx + 22, c2y);

  // Decision option pills
  c2y += 22;
  let ox = cx + 22;
  const opts = [
    { text: T.optA, rec: true },
    { text: T.optB, rec: false },
    { text: T.optC, rec: false },
  ];
  for (const op of opts) {
    ctx.font = `${op.rec ? 700 : 600} 14.5px ${FONT}`;
    const ow = ctx.measureText(op.text).width + 26;
    if (ox + ow > cx + cw - 22) break;
    fillRRect(ctx, ox, c2y, ow, 38, 10, op.rec ? C.accentSoft : C.surfaceAlt, op.rec ? C.accent : C.border, op.rec ? 1.6 : 1.2);
    ctx.fillStyle = op.rec ? C.accentText : C.sub;
    ctx.fillText(op.text, ox + 13, c2y + 19.5);
    ox += ow + 10;
  }

  // Card 2 bottom action row
  const a2Y = my + c2H - 56;
  const a2H = 42;
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(cx + 22, a2Y - 10, cw - 44, 1);
  const a2BtnW = isZh() ? 104 : 114;
  const a2InpW = cw - 44 - a2BtnW - retBtnW - rightIconsW - 36;
  fillRRect(ctx, cx + 22, a2Y, a2InpW, a2H, 10, C.surfaceAlt, C.border, 1.2);
  ctx.fillStyle = C.mute; ctx.font = `500 14.5px ${FONT}`;
  ctx.fillText(T.inlinePlaceholder, cx + 36, a2Y + a2H / 2 + 0.5);
  const a2Bx = cx + 22 + a2InpW + 12;
  fillRRect(ctx, a2Bx, a2Y, a2BtnW, a2H, 10, C.accent, null);
  ctx.fillStyle = "#ffffff"; ctx.font = `750 15px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText(T.btnApprove, a2Bx + a2BtnW / 2, a2Y + a2H / 2 + 0.5);
  const a2Rx = a2Bx + a2BtnW + 10;
  fillRRect(ctx, a2Rx, a2Y, retBtnW, a2H, 10, C.surface, C.border, 1.2);
  ctx.fillStyle = C.sub; ctx.font = `600 14.5px ${FONT}`;
  ctx.fillText(T.btnReturn, a2Rx + retBtnW / 2, a2Y + a2H / 2 + 0.5);
  ctx.textAlign = "left";
  icoStar(ctx, iconBaseX, a2Y + a2H / 2, 9.2, C.mute, 1.7);
  icoChat(ctx, iconBaseX + 32, a2Y + a2H / 2, 8.8, C.mute, 1.7);
  icoClip(ctx, iconBaseX + 64, a2Y + a2H / 2, 9.2, C.mute, 1.7);

  // ==================== 5. RIGHT INSPECTOR DOCK (F-0003) ====================
  ctx.fillStyle = C.surface;
  ctx.fillRect(RIGHT_X, BODY_Y, RIGHT_W, BODY_H);
  ctx.fillStyle = C.border;
  ctx.fillRect(RIGHT_X, BODY_Y, 1, BODY_H);

  ctx.fillStyle = C.ink; ctx.font = `750 18px ${FONT}`;
  ctx.fillText(T.inspHead, RIGHT_X + 20, BODY_Y + shH / 2 + 1);
  ctx.fillStyle = C.sub; ctx.font = `500 20px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("×", RIGHT_X + RIGHT_W - 24, BODY_Y + shH / 2 + 1);
  ctx.textAlign = "left";
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(RIGHT_X + 1, BODY_Y + shH, RIGHT_W - 1, 1);

  let ry = BODY_Y + shH + 14;
  const commentCount = 1 + (st.deskSyncAcceptK > 0.5 ? 1 : 0) + (st.deskSyncReplyK > 0.5 ? 1 : 0) + (st.deskSyncChatK > 0.5 ? 1 : 0);
  const iTabs = [
    { label: T.inspTabDetail, active: st.phase === 0 },
    { label: `${T.inspTabComments} ${commentCount}`, active: st.phase >= 1 },
    { label: `${T.inspTabLinks} 3`, active: false },
  ];
  let itx = RIGHT_X + 20;
  for (const it of iTabs) {
    ctx.font = `${it.active ? 750 : 600} 15px ${FONT}`;
    const tw = ctx.measureText(it.label).width;
    if (!it.active) regHit(itx - 8, ry - 6, tw + 16, 36, 8);
    ctx.fillStyle = it.active ? C.accentText : C.sub;
    ctx.fillText(it.label, itx, ry + 12);
    if (it.active) fillRRect(ctx, itx, ry + 28, tw, 3, 1.5, C.accent, null);
    itx += tw + 24;
  }
  ctx.fillStyle = C.border;
  ctx.fillRect(RIGHT_X + 1, ry + 32, RIGHT_W - 1, 1);
  ry += 48;

  // Linked Evidence & Media Thumbnails Card
  ctx.fillStyle = C.mute; ctx.font = `700 12.5px ${FONT}`;
  ctx.fillText(T.inspEvSec, RIGHT_X + 20, ry);
  ry += 15;

  fillRRect(ctx, RIGHT_X + 18, ry, RIGHT_W - 36, 174, 12, C.surfaceAlt, C.borderSoft, 1.2);
  const pIdW = drawPill(ctx, RIGHT_X + 30, ry + 12, "F-0003", { bg: C.accentSoft, fg: C.accentText, px: 10, h: 24, r: 7, fontPx: 13, mono: true });
  drawPill(ctx, RIGHT_X + 30 + pIdW + 8, ry + 12, accepted1 > 0.5 ? T.stDone : T.stReview, {
    bg: accepted1 > 0.5 ? C.greenSoft : C.amberSoft,
    fg: accepted1 > 0.5 ? C.greenText : C.amberText,
    px: 10, h: 24, r: 7, fontPx: 13,
  });
  drawPill(ctx, RIGHT_X + 30, ry + 44, T.inspClaimOk, {
    bg: C.greenSoft, fg: C.greenText, px: 10, h: 26, r: 8, fontPx: 13, weight: 700,
  });

  // Two crisp Wandering Earth FPS media preview tiles
  const tileW = (RIGHT_W - 72) / 2;
  const tileY = ry + 80;
  drawRoundedThumb(ctx, media.imgApproach, RIGHT_X + 30, tileY, tileW, 60, 7, C.border, 1);
  ctx.fillStyle = C.ink; ctx.font = `650 12px ${MONO}`;
  ctx.fillText(T.inspMedia1, RIGHT_X + 30, tileY + 75);
  drawRoundedThumb(ctx, media.imgEngine, RIGHT_X + 30 + tileW + 12, tileY, tileW, 60, 7, C.border, 1);
  ctx.fillText(T.inspMedia2, RIGHT_X + 30 + tileW + 12, tileY + 75);
  ry += 194;

  // Live Comment Thread syncing with Phone
  ctx.fillStyle = C.mute; ctx.font = `700 12.5px ${FONT}`;
  ctx.fillText(T.inspThreadSec, RIGHT_X + 20, ry);
  ry += 16;

  const maxThreadBot = BODY_BOT - 78;
  const drawMsg = (who, badge, badgeBg, text, isUser, alphaK = 1) => {
    if (alphaK <= 0.02 || ry > maxThreadBot - 64) return;
    ctx.save();
    ctx.globalAlpha = alphaK;
    ctx.font = `500 14px ${FONT}`;
    const lines = wrapLines(ctx, text, RIGHT_W - 72, 3);
    const bh = 40 + lines.length * 20;
    if (ry + bh > maxThreadBot) { ctx.restore(); return; }
    const bx = RIGHT_X + 18;
    const bw = RIGHT_W - 36;
    const shift = (1 - alphaK) * 12;
    fillRRect(ctx, bx, ry + shift, bw, bh, 11, isUser ? C.accentSoft : C.surfaceAlt, isUser ? C.accent : C.borderSoft, 1.2);
    drawAvatar(ctx, bx + 20, ry + 20 + shift, 12, badgeBg, badge);
    ctx.fillStyle = isUser ? C.accentText : C.ink;
    ctx.font = `700 13.5px ${FONT}`;
    ctx.fillText(who, bx + 38, ry + 20.5 + shift);
    ctx.fillStyle = C.ink; ctx.font = `500 14px ${FONT}`;
    lines.forEach((ln, idx) => ctx.fillText(ln, bx + 15, ry + 44 + idx * 20 + shift));
    ry += bh + 10;
    ctx.restore();
  };

  drawMsg(T.msg1Who, "C", "#2563eb", T.msg1Text, false, 1);
  if (st.deskSyncAcceptK > 0.05) {
    drawMsg(T.msg2Who, "MY", "#059669", T.msg2Text, true, st.deskSyncAcceptK);
  }
  if (st.deskSyncReplyK > 0.05) {
    drawMsg(T.msg3Who, "MY", "#2563eb", T.msg3Text, true, st.deskSyncReplyK);
  }
  if (st.deskSyncChatK > 0.05) {
    drawMsg(T.msg4Who, "C", "#0891b2", T.msg4Text, false, st.deskSyncChatK);
  }

  // Right Dock bottom reply bar
  const inY = BODY_BOT - 64;
  fillRRect(ctx, RIGHT_X + 18, inY, RIGHT_W - 36, 46, 12, C.surfaceAlt, C.border, 1.3);
  ctx.fillStyle = C.mute; ctx.font = `500 14px ${FONT}`;
  ctx.fillText(T.inspReplyHint, RIGHT_X + 34, inY + 23.5);
  ctx.beginPath(); ctx.arc(RIGHT_X + RIGHT_W - 42, inY + 23, 15.5, 0, Math.PI * 2);
  ctx.fillStyle = C.accent; ctx.fill();
  ctx.fillStyle = "#ffffff"; ctx.font = `800 16.5px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("↑", RIGHT_X + RIGHT_W - 42, inY + 24);
  ctx.textAlign = "left";

  // ==================== 6. BOTTOM STATUS BAR ====================
  ctx.fillStyle = C.bgSub;
  ctx.fillRect(0, BODY_BOT, W, STATUS_H);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, BODY_BOT, W, 1);

  const sbY = BODY_BOT + STATUS_H / 2 + 0.5;
  icoFolder(ctx, 24, sbY, 8, C.sub, 1.6);
  ctx.fillStyle = C.sub; ctx.font = `600 14px ${FONT}`;
  ctx.fillText(T.project, 38, sbY);

  const syncFlash = st.syncPulseDir !== 0;
  ctx.fillStyle = syncFlash ? C.greenText : C.sub;
  ctx.font = `600 14px ${FONT}`;
  const syncStr = "✓ " + T.statusSynced;
  const syncW = ctx.measureText(syncStr).width;
  const dockStartX = W - 146;
  ctx.fillText(syncStr, dockStartX - syncW - 18, sbY);

  icoDock(ctx, dockStartX, BODY_BOT + 9, 18, 16, "left", true, C.mute, C.accent);
  icoDock(ctx, dockStartX + 26, BODY_BOT + 9, 18, 16, "right", true, C.mute, C.accent);
  icoDock(ctx, dockStartX + 52, BODY_BOT + 9, 18, 16, "bottom", false, C.mute, C.accent);

  icoBell(ctx, W - 48, sbY, 8.5, C.greenText, 1.7);
  fillRRect(ctx, W - 34, BODY_BOT + 7, 22, 20, 6, C.greenSoft, null);
  ctx.fillStyle = C.greenText; ctx.font = `750 13px ${MONO}`; ctx.textAlign = "center";
  ctx.fillText("1", W - 23, sbY);
  ctx.textAlign = "left";

  // ---- Web-UI hover: innermost (smallest) element under the pointer gets a hover state ----
  deskHitCollect = null;
  const hov = pickDeskHover(hits, hoverPt, W, H);
  if (hov) postOp(ctx, (c) => drawDeskHover(c, hov, dark));
  if (hitsOut) { hitsOut.region = hov; hitsOut.count = hits.length; hitsOut.all = hits; }
}

// Innermost (smallest) hit region under the pointer; the hover picture depends only on this region.
function pickDeskHover(hits, hoverPt, W, H) {
  let hov = null;
  if (hoverPt && hits) {
    for (const h of hits) {
      if (hoverPt.x < h.x || hoverPt.x > h.x + h.w || hoverPt.y < h.y || hoverPt.y > h.y + h.h) continue;
      if (h.w * h.h > W * H * 0.32) continue; // whole panels are not hover targets
      if (!hov || h.w * h.h < hov.w * hov.h) hov = h;
    }
  }
  return hov;
}

function drawDeskHover(ctx, hov, dark) {
  {
    const big = hov.w * hov.h > 60000; // cards: soft border emphasis + faint tint; buttons/rows: clear tint
    ctx.save();
    rrect(ctx, hov.x, hov.y, hov.w, hov.h, hov.r);
    if (hov.solid) {
      ctx.fillStyle = dark ? "rgba(255,255,255,0.13)" : "rgba(15,23,42,0.10)";
      ctx.fill();
    } else {
      ctx.fillStyle = dark ? (big ? "rgba(148,163,255,0.035)" : "rgba(148,180,255,0.12)") : (big ? "rgba(37,99,235,0.025)" : "rgba(37,99,235,0.085)");
      ctx.fill();
      ctx.strokeStyle = dark ? "rgba(96,165,250,0.8)" : "rgba(37,99,235,0.7)";
      ctx.lineWidth = 2;
      ctx.stroke();
    }
    ctx.restore();
  }
}

// ------------------------------------------------------------------ Phone Full-Screen Native Android Painters (680 x 1400)
// ZERO fake split-screen! 4 authentic full-screen ARK Android views matching promo-video live-v16 1:1.

function drawPhoneStatusBar(ctx, W, C) {
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 0, W, 56);
  ctx.fillStyle = C.ink;
  ctx.font = `750 23px ${FONT}`;
  ctx.textBaseline = "middle";
  ctx.textAlign = "left";
  ctx.fillText("9:41", 32, 31);

  // Sleek Dynamic Island / camera pill
  fillRRect(ctx, W / 2 - 54, 15, 108, 26, 13, "#0d1119", null);
  ctx.beginPath(); ctx.arc(W / 2 + 32, 28, 5, 0, Math.PI * 2);
  ctx.fillStyle = "#1e293b"; ctx.fill();

  ctx.fillStyle = C.ink;
  ctx.font = `700 18px ${FONT}`;
  ctx.fillText("5G", W - 166, 31);
  for (let i = 0; i < 4; i++) {
    fillRRect(ctx, W - 122 + i * 9, 35 - i * 4, 6, 8 + i * 4, 2, C.ink, null);
  }
  fillRRect(ctx, W - 74, 21, 40, 20, 5, "transparent", C.ink, 2.2);
  fillRRect(ctx, W - 70, 25, 29, 12, 2, C.green, null);
}

function drawPhoneHomeBar(ctx, W, H, C) {
  fillRRect(ctx, W / 2 - 74, H - 15, 148, 5.5, 2.75, C.mute, null);
}

// 0. FULL-SCREEN SimpleFeedPage — Xiaohongshu-style waterfall home ("推荐"), ported from the promo's
//    buildPhoneWaterfall (same 6 cards, cover heights x1.72, status pills, author rows) -> tap the F-0003 card.
function feedCards(T, media) {
  const f = media.feedImgs || {};
  return {
    left: [
      { img: media.imgApproach, h: 244, kind: "acc", unread: true, title: T.c1Title, author: "Claude Code", av: "#2563EB", n: 4, video: true, cnt: 3 },
      { img: f.cine, h: 385, kind: "acc", title: T.feedF5, author: "claude-cine", av: "#059669", n: 2 },
      { img: f.greyVsFinal, h: 289, kind: "acc", title: T.feedF4, author: "claude-art", av: "#7C3AED", n: 1 },
    ],
    right: [
      { img: f.refEngine, h: 368, kind: "appr", unread: true, title: T.feedT7, author: "Claude Code", av: "#2563EB", n: 3, cnt: 2 },
      { img: f.wipeFinal, h: 268, kind: "dec", unread: true, title: T.feedD12, author: "claude-cine", av: "#059669", n: 2 },
      { img: f.greyApproach, h: 296, kind: "dec", title: T.feedD13, author: "claude-combat", av: "#D97706", n: 0, ago: T.feedAgo },
    ],
  };
}

function paintPhoneFeed(ctx, W, H, t, st, C, T, dark, media) {
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);

  const navH = 118;
  const navY = H - navH;
  const top = 248;

  // ---- Masonry (drawn first, clipped under the chrome)
  const pad = 16, gap = 14;
  const colW = (W - pad * 2 - gap) / 2;
  const scroll = st.feedScroll * 86;
  const cards = feedCards(T, media);
  let target = null;
  ctx.save();
  ctx.beginPath(); ctx.rect(0, top, W, navY - top); ctx.clip();
  [cards.left, cards.right].forEach((col, ci) => {
    let y = top + 14 - scroll;
    const x = pad + ci * (colW + gap);
    col.forEach((cd, ri) => {
      ctx.font = `750 22px ${FONT}`;
      const tl = wrapLines(ctx, cd.title, colW - 28, 2);
      const bodyH = 22 + tl.length * 31 + 50;
      const cardH = cd.h + bodyH;
      const isTarget = ci === 0 && ri === 0;
      const press = isTarget ? st.tapFeedPress : 0;
      ctx.save();
      if (press > 0) {
        ctx.translate(x + colW / 2, y + cardH / 2);
        ctx.scale(1 - press * 0.035, 1 - press * 0.035);
        ctx.translate(-(x + colW / 2), -(y + cardH / 2));
      }
      ctx.shadowColor = dark ? "rgba(0,0,0,0.38)" : "rgba(15,23,42,0.10)";
      ctx.shadowBlur = 8; ctx.shadowOffsetY = 2;
      fillRRect(ctx, x, y, colW, cardH, 18, C.surface, null);
      ctx.shadowColor = "transparent";
      rrect(ctx, x, y, colW, cardH, 18);
      ctx.strokeStyle = C.border; ctx.lineWidth = 1.3; ctx.stroke();
      // cover
      ctx.save();
      rrect(ctx, x, y, colW, cardH, 18); ctx.clip();
      const gr = ctx.createLinearGradient(x, y, x + colW, y + cd.h);
      gr.addColorStop(0, "#3b475c"); gr.addColorStop(1, "#1e293b");
      ctx.fillStyle = gr; ctx.fillRect(x, y, colW, cd.h);
      drawCover(ctx, cd.img, x, y, colW, cd.h);
      ctx.restore();
      // status pill (top-left)
      const [fg, bg, bd, lbl] = cd.kind === "acc"
        ? ["#34D399", "rgba(23,66,60,0.93)", "rgba(52,211,153,0.38)", T.feedKindAcc]
        : cd.kind === "appr"
          ? ["#60A5FA", "rgba(34,54,83,0.93)", "rgba(96,165,250,0.38)", T.feedKindAppr]
          : ["#F59E0B", "rgba(69,53,25,0.93)", "rgba(245,158,11,0.38)", T.feedKindDec];
      ctx.font = `750 18px ${FONT}`;
      const lw = ctx.measureText(lbl).width + (cd.unread ? 18 : 0) + 26;
      fillRRect(ctx, x + 12, y + 12, lw, 34, 17, bg, bd, 1.3);
      if (cd.unread) { ctx.beginPath(); ctx.arc(x + 29, y + 29, 5, 0, Math.PI * 2); ctx.fillStyle = C.amber; ctx.fill(); }
      ctx.fillStyle = fg; ctx.textBaseline = "middle"; ctx.textAlign = "left";
      ctx.fillText(lbl, x + 25 + (cd.unread ? 16 : 0), y + 30);
      // video / count pills
      if (cd.video) {
        ctx.beginPath(); ctx.arc(x + colW / 2, y + cd.h / 2, 32, 0, Math.PI * 2);
        ctx.fillStyle = "rgba(15,23,42,0.66)"; ctx.fill();
        ctx.strokeStyle = "rgba(255,255,255,0.62)"; ctx.lineWidth = 1.6; ctx.stroke();
        icoPlay(ctx, x + colW / 2 + 3, y + cd.h / 2, 13, "#ffffff");
        drawPill(ctx, x + colW - 106, y + 12, "▶ VIDEO", { bg: "rgba(0,0,0,0.65)", fg: "#ffffff", px: 11, h: 32, fontPx: 15.5, weight: 750 });
        if (cd.cnt > 1) drawPill(ctx, x + colW - 66, y + cd.h - 44, `1/${cd.cnt}`, { bg: "rgba(0,0,0,0.60)", fg: "#ffffff", px: 11, h: 32, fontPx: 17, weight: 750 });
      } else if (cd.cnt > 1) {
        drawPill(ctx, x + colW - 66, y + 12, `1/${cd.cnt}`, { bg: "rgba(0,0,0,0.60)", fg: "#ffffff", px: 11, h: 32, fontPx: 17, weight: 750 });
      }
      // body
      ctx.fillStyle = C.ink; ctx.font = `750 22px ${FONT}`; ctx.textBaseline = "middle";
      tl.forEach((ln, i) => ctx.fillText(ln, x + 14, y + cd.h + 26 + i * 31));
      const fy = y + cd.h + 22 + tl.length * 31 + 22;
      drawAvatar(ctx, x + 28, fy, 14, cd.av, cd.author[0].toUpperCase());
      ctx.fillStyle = C.sub; ctx.font = `550 18.5px ${FONT}`;
      const metaW = cd.n > 0 ? 46 : ctx.measureText(cd.ago || "").width + 6;
      const au = wrapLines(ctx, cd.author, colW - 64 - metaW, 1)[0] || "";
      ctx.fillText(au, x + 50, fy + 1);
      ctx.textAlign = "right"; ctx.fillStyle = C.mute; ctx.font = `600 17.5px ${FONT}`;
      if (cd.n > 0) {
        icoChat(ctx, x + colW - 40, fy, 9.5, C.mute, 1.8);
        ctx.fillText(String(cd.n), x + colW - 12, fy + 1);
      } else {
        ctx.fillText(cd.ago || "", x + colW - 12, fy + 1);
      }
      ctx.textAlign = "left";
      ctx.restore();
      if (isTarget) target = { x: x + colW * 0.5, y: y + cd.h * 0.55 };
      y += cardH + gap;
    });
  });
  ctx.restore();

  // ---- Chrome: status bar, search capsule, channel tabs, unread ticker
  drawPhoneStatusBar(ctx, W, C);
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 56, W, top - 56);
  icoMenu(ctx, 38, 96, 14, C.ink, 2.8);
  fillRRect(ctx, 72, 70, W - 92, 54, 27, dark ? "#151d29" : C.bg, dark ? "rgba(59,130,246,0.72)" : "rgba(37,99,235,0.55)", 2);
  icoSearch(ctx, 104, 97, 10, C.sub, 2.2);
  ctx.fillStyle = C.mute; ctx.font = `500 20px ${FONT}`; ctx.textBaseline = "middle";
  ctx.fillText(T.feedSearchHint, 126, 98);
  ctx.font = `750 19px ${FONT}`;
  const sbw = ctx.measureText(T.feedSearchBtn).width + 34;
  fillRRect(ctx, W - 26 - sbw, 76, sbw, 42, 21, C.accentStrong, null);
  ctx.fillStyle = "#ffffff"; ctx.textAlign = "center";
  ctx.fillText(T.feedSearchBtn, W - 26 - sbw / 2, 98);
  ctx.textAlign = "left";

  // channel tabs
  let tx = 22;
  T.feedTabs.forEach(([lbl, badge], i) => {
    const active = i === 0;
    ctx.font = `${active ? 800 : 600} ${active ? 23 : 21}px ${FONT}`;
    ctx.fillStyle = active ? C.ink : C.sub;
    ctx.fillText(lbl, tx, 160);
    const w = ctx.measureText(lbl).width;
    if (active) fillRRect(ctx, tx + w / 2 - 16, 180, 32, 5, 2.5, C.accent, null);
    let adv = w;
    if (badge) {
      ctx.font = `750 14px ${MONO}`;
      const bw = Math.max(22, ctx.measureText(badge).width + 12);
      fillRRect(ctx, tx + w + 4, 140, bw, 22, 11, C.red, null);
      ctx.fillStyle = "#ffffff"; ctx.textAlign = "center";
      ctx.fillText(badge, tx + w + 4 + bw / 2, 151.5);
      ctx.textAlign = "left";
      adv += bw + 4;
    }
    tx += adv + 30;
  });
  // ticker
  ctx.fillStyle = C.borderSoft; ctx.fillRect(0, 192, W, 1.2);
  const tw = drawPill(ctx, 22, 202, T.feedUnread, { bg: C.redSoft, fg: dark ? "#f87171" : "#dc2626", px: 11, h: 30, fontPx: 16.5, weight: 750 });
  ctx.fillStyle = C.ink; ctx.font = `600 19px ${FONT}`;
  ctx.fillText(wrapLines(ctx, T.c1Title, W - tw - 90, 1)[0] || "", 22 + tw + 12, 218);
  ctx.fillStyle = C.mute; ctx.font = `600 24px ${FONT}`;
  ctx.fillText("›", W - 36, 217);
  ctx.fillStyle = C.border; ctx.fillRect(0, top - 1.5, W, 1.5);

  // ---- Bottom nav (首页 active)
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, navY, W, navH);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, navY, W, 1.5);
  const navItems = [
    { kind: "home", label: T.phNav1, x: 74, active: true, badge: 6, badgeCol: "#f59e0b" },
    { kind: "map", label: T.phNav2, x: 204 },
    { kind: "fab", x: W / 2 },
    { kind: "inbox", label: T.phNav3, x: W - 204, badge: 4, badgeCol: C.red },
    { kind: "me", label: T.phNav4, x: W - 74 },
  ];
  for (const ni of navItems) {
    if (ni.kind === "fab") {
      ctx.beginPath(); ctx.arc(ni.x, navY + 46, 33, 0, Math.PI * 2);
      ctx.fillStyle = C.accent; ctx.fill();
      ctx.strokeStyle = "#ffffff"; ctx.lineWidth = 3.2; ctx.lineCap = "round";
      ctx.beginPath();
      ctx.moveTo(ni.x - 13, navY + 46); ctx.lineTo(ni.x + 13, navY + 46);
      ctx.moveTo(ni.x, navY + 33); ctx.lineTo(ni.x, navY + 59);
      ctx.stroke();
      continue;
    }
    if (ni.active) fillRRect(ctx, ni.x - 44, navY + 12, 88, 42, 21, C.accentSoft, null);
    if (ni.kind === "home") icoHome(ctx, ni.x, navY + 33, 13.5, ni.active ? C.accent : C.sub, 2.4);
    else if (ni.kind === "map") icoMap(ctx, ni.x, navY + 33, 14, C.sub, 2.2);
    else if (ni.kind === "inbox") icoChat(ctx, ni.x, navY + 33, 14, C.sub, 2.3);
    else drawAvatar(ctx, ni.x, navY + 33, 18, "#2563eb", "L");
    if (ni.badge > 0) {
      ctx.beginPath(); ctx.arc(ni.x + 26, navY + 18, 12.5, 0, Math.PI * 2);
      ctx.fillStyle = ni.badgeCol; ctx.fill();
      ctx.fillStyle = "#ffffff"; ctx.font = `800 15.5px ${MONO}`; ctx.textAlign = "center";
      ctx.fillText(String(ni.badge), ni.x + 26, navY + 19);
    }
    ctx.textAlign = "center";
    ctx.fillStyle = ni.active ? C.accentText : C.sub;
    ctx.font = `${ni.active ? 750 : 600} 19.5px ${FONT}`;
    ctx.fillText(ni.label, ni.x, navY + 76);
    ctx.textAlign = "left";
  }
  drawPhoneHomeBar(ctx, W, H, C);

  // ---- Soft touch indicator tapping the F-0003 card
  if (target) {
    const px = lerp(target.x + 170, target.x, st.tapFeedMove);
    const py = lerp(target.y + 260, target.y, st.tapFeedMove);
    drawTouchIndicator(ctx, px, py, st.tapFeedVis, st.tapFeedPress, st.tapFeedRipple, "#60a5fa");
  }
}

// 1. FULL-SCREEN SimpleFeedDetailActivity (F-0003: Live Video Review & Accept)
function paintPhoneDetail(ctx, W, H, t, st, C, T, dark, media) {
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);
  drawPhoneStatusBar(ctx, W, C);

  // Top App Bar (56..126)
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 56, W, 72);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, 127, W, 1.5);
  icoBack(ctx, 42, 92, 13, C.ink, 3.0);
  ctx.fillStyle = C.ink;
  ctx.font = `750 26px ${FONT}`;
  ctx.fillText(T.project, 76, 83);
  ctx.fillStyle = C.mute;
  ctx.font = `600 18px ${MONO}`;
  ctx.fillText("F-0003", 76, 111);

  // Title (144..226)
  let y = 160;
  ctx.fillStyle = C.ink;
  ctx.font = `800 ${isZh() ? 29 : 25.5}px ${FONT}`;
  const tLines = wrapLines(ctx, T.c1Title, W - 52, 2);
  for (const ln of tLines) {
    ctx.fillText(ln, 26, y);
    y += 40;
  }

  // Author Row + 待验收 / ✓ 已验收 badge
  y += 14;
  drawAvatar(ctx, 54, y + 6, 26, "#2563eb", "C");
  ctx.fillStyle = C.ink; ctx.font = `700 22.5px ${FONT}`;
  ctx.fillText("Claude Code", 94, y - 5);
  const ccW = ctx.measureText("Claude Code").width;
  drawPill(ctx, 94 + ccW + 12, y - 20, T.phDetChat, {
    bg: C.accentSoft, fg: C.accentText, px: 12, h: 30, fontPx: 17, weight: 700,
  });
  ctx.fillStyle = C.mute; ctx.font = `500 17.5px ${FONT}`;
  ctx.fillText(T.phDetSub, 94, y + 25);

  const accepted = st.phoneAcceptK > 0.45;
  const stStr = accepted ? T.phDetDone : T.phDetWait;
  ctx.font = `750 18.5px ${FONT}`;
  const stW = ctx.measureText(stStr).width + 26;
  drawPill(ctx, W - 26 - stW, y - 16, stStr, {
    bg: accepted ? C.green : C.greenSoft,
    fg: accepted ? "#ffffff" : C.greenText,
    px: 13, h: 34, r: 9, fontPx: 18.5, weight: 750,
  });

  // Review Focus Callout Box
  y += 54;
  ctx.font = `500 19.5px ${FONT}`;
  const fLines = wrapLines(ctx, T.phDetFocusBody, W - 92, 3);
  const fBoxH = 54 + fLines.length * 29;
  fillRRect(ctx, 26, y, W - 52, fBoxH, 14, C.calloutBg, dark ? "rgba(59,130,246,0.28)" : "rgba(37,99,235,0.16)", 1.3);
  fillRRect(ctx, 26, y + 2, 6, fBoxH - 4, 3, C.accent, null);
  ctx.fillStyle = C.accentText; ctx.font = `750 19.5px ${FONT}`;
  ctx.fillText(T.phDetFocusTitle, 46, y + 26);
  ctx.fillStyle = C.ink; ctx.font = `500 19.5px ${FONT}`;
  fLines.forEach((ln, i) => ctx.fillText(ln, 46, y + 58 + i * 29));
  y += fBoxH + 18;

  // REAL LIVE-PLAYING WANDERING EARTH FPS VIDEO PLAYER (16:9)
  const vidW = W - 52;
  const vidH = Math.round(vidW * 9 / 16); // 353px
  drawWipeVideoPlayer(ctx, media, 26, y, vidW, vidH, 16, t, T, { compact: true, badgeRight: "1 / 3", dark });
  y += vidH + 22;

  // Caption
  ctx.fillStyle = C.mute; ctx.font = `550 18.5px ${FONT}`;
  ctx.fillText(T.phDetVidCap, 26, y);
  y += 22;

  // 3 Real Wandering Earth FPS Thumbnails
  const tw = 128, th = 78;
  drawRoundedThumb(ctx, media.imgApproach, 26, y, tw, th, 10, C.accent, 2.8, true);
  drawRoundedThumb(ctx, media.imgWipe, 26 + tw + 14, y, tw, th, 10, C.border, 1.4, false);
  drawRoundedThumb(ctx, media.imgEngine, 26 + (tw + 14) * 2, y, tw, th, 10, C.border, 1.4, false);
  y += th + 30;

  // Rework Summary & Key Changes
  const bottomBarY = H - 118;
  if (y < bottomBarY - 120) {
    ctx.fillStyle = C.ink; ctx.font = `800 23px ${FONT}`;
    ctx.fillText(T.phDetSumTitle, 26, y);
    y += 32;
    ctx.fillStyle = C.sub; ctx.font = `500 19px ${FONT}`;
    const sLines = wrapLines(ctx, T.phDetSumBody, W - 52, 2);
    for (const ln of sLines) {
      ctx.fillText(ln, 26, y);
      y += 28;
    }
    y += 14;
    if (y < bottomBarY - 64) {
      ctx.fillStyle = C.ink; ctx.font = `800 22px ${FONT}`;
      ctx.fillText(T.phDetChgTitle, 26, y);
      y += 30;
      ctx.fillStyle = C.sub; ctx.font = `500 18.5px ${FONT}`;
      const b1 = wrapLines(ctx, "•  " + T.phDetBullet1, W - 52, 1);
      ctx.fillText(b1[0] || "", 26, y);
      y += 28;
      if (y < bottomBarY - 18) {
        const b2 = wrapLines(ctx, "•  " + T.phDetBullet2, W - 52, 1);
        ctx.fillText(b2[0] || "", 26, y);
      }
    }
  }

  // Sticky Bottom Zhihu Action Bar (exact match to phone-detail-zh.png)
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, bottomBarY, W, H - bottomBarY);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, bottomBarY, W, 1.5);

  const actY = bottomBarY + 22;
  const accW = isZh() ? 168 : 178;
  const accCx = 26 + accW / 2;
  const accCy = actY + 30;

  // Primary △ 验收 -> emerald ✓ 已验收 capsule
  const pScale = 1 - 0.05 * st.tapAcceptPress;
  ctx.save();
  ctx.translate(accCx, accCy);
  ctx.scale(pScale, pScale);
  fillRRect(
    ctx, -accW / 2, -30, accW, 60, 30,
    accepted ? C.green : C.accentSoft,
    accepted ? "#34d399" : C.accent,
    accepted ? 2.2 : 1.6,
  );
  ctx.fillStyle = accepted ? "#ffffff" : C.accentText;
  ctx.font = `800 22.5px ${FONT}`;
  ctx.textAlign = "center";
  ctx.fillText(accepted ? T.phBtnAccepted : T.phBtnAccept, 0, 1);
  ctx.restore();
  ctx.textAlign = "left";

  // ▽ 退回 pill
  const retX = 26 + accW + 14;
  const retW = isZh() ? 138 : 144;
  fillRRect(ctx, retX, actY, retW, 60, 30, C.surfaceAlt, C.border, 1.3);
  ctx.fillStyle = C.sub; ctx.font = `650 21px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText(T.phBtnReturn, retX + retW / 2, accCy + 1);
  ctx.textAlign = "left";

  // Right utility icons: ✎ | 📎 3 | ☆ | 💬 4
  icoPencil(ctx, W - 246, accCy, 13, C.sub, 2.2);
  icoClip(ctx, W - 188, accCy, 13, C.sub, 2.2);
  ctx.fillStyle = C.sub; ctx.font = `650 19px ${MONO}`;
  ctx.fillText("3", W - 166, accCy + 1);
  icoStar(ctx, W - 118, accCy, 13, C.sub, 2.1);
  icoChat(ctx, W - 64, accCy, 13, C.sub, 2.2);
  ctx.fillText("4", W - 38, accCy + 1);

  drawPhoneHomeBar(ctx, W, H, C);

  // Soft touch indicator tapping △ 验收 at t=3.6s
  const touchX = lerp(accCx + 150, accCx, st.tapAcceptMove);
  const touchY = lerp(accCy - 140, accCy, st.tapAcceptMove);
  drawTouchIndicator(ctx, touchX, touchY, st.tapAcceptVis, st.tapAcceptPress, st.tapAcceptRipple, "#34d399");
}

// 2. FULL-SCREEN SimpleMessagesPage (消息 — Phase 02 Part 1)
function paintPhoneMessages(ctx, W, H, t, st, C, T, dark) {
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);
  drawPhoneStatusBar(ctx, W, C);

  // Top Bar: ≡ 消息 + refresh / broom / inbox(2)
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 56, W, 74);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, 129, W, 1.5);
  icoMenu(ctx, 44, 93, 14, C.ink, 2.8);
  ctx.fillStyle = C.ink; ctx.font = `800 29px ${FONT}`;
  ctx.fillText(T.phMsgTitle, 82, 94);
  icoRefresh(ctx, W - 168, 93, 13, C.sub, 2.2);
  icoBroom(ctx, W - 108, 93, 13, C.sub, 2.2);
  icoInboxTray(ctx, W - 46, 93, 14, C.sub, 2.2);
  ctx.beginPath(); ctx.arc(W - 30, 77, 12, 0, Math.PI * 2);
  ctx.fillStyle = "#f59e0b"; ctx.fill();
  ctx.fillStyle = "#111827"; ctx.font = `800 15px ${MONO}`; ctx.textAlign = "center";
  ctx.fillText("2", W - 30, 78);
  ctx.textAlign = "left";

  // 4 Top Shortcut Icons (评论回复 1, @我的 1, 等待回答 2, ARK 助手)
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 131, W, 152);
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(0, 282, W, 1.5);

  const scItems = [
    { kind: "replies", label: T.phScReplies, badge: 1, x: 92 },
    { kind: "at", label: T.phScMentions, badge: 1, x: 256 },
    { kind: "wait", label: T.phScWaiting, badge: 2, x: 422 },
    { kind: "asst", label: T.phScAsst, badge: 0, x: 586 },
  ];
  const scY = 192;
  for (const sc of scItems) {
    if (sc.kind === "replies") {
      icoChat(ctx, sc.x, scY, 19, C.ink, 2.6);
    } else if (sc.kind === "at") {
      ctx.fillStyle = C.ink; ctx.font = `700 38px ${FONT}`; ctx.textAlign = "center";
      ctx.fillText("@", sc.x, scY + 2);
      ctx.textAlign = "left";
    } else if (sc.kind === "wait") {
      icoChat(ctx, sc.x, scY, 19, C.ink, 2.6);
      ctx.fillStyle = C.ink; ctx.font = `800 20px ${FONT}`; ctx.textAlign = "center";
      ctx.fillText("?", sc.x, scY - 1);
      ctx.textAlign = "left";
    } else {
      icoBulb(ctx, sc.x, scY, 20, C.ink, 2.5);
    }
    if (sc.badge > 0) {
      ctx.beginPath(); ctx.arc(sc.x + 22, scY - 18, 13, 0, Math.PI * 2);
      ctx.fillStyle = C.red; ctx.fill();
      ctx.fillStyle = "#ffffff"; ctx.font = `800 16px ${MONO}`; ctx.textAlign = "center";
      ctx.fillText(String(sc.badge), sc.x + 22, scY - 17);
    }
    ctx.fillStyle = C.ink; ctx.font = `650 19.5px ${FONT}`; ctx.textAlign = "center";
    ctx.fillText(sc.label, sc.x, scY + 52);
    ctx.textAlign = "left";
  }

  // Highlighted Waiting Banner (等待回答 · M4-天气过场)
  const banY = 296;
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, banY, W, 114);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, banY + 114, W, 1.5);
  ctx.beginPath(); ctx.arc(58, banY + 57, 30, 0, Math.PI * 2);
  ctx.fillStyle = C.accent; ctx.fill();
  icoChat(ctx, 58, banY + 57, 13.5, "#ffffff", 2.3);
  ctx.fillStyle = "#ffffff"; ctx.font = `800 15px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("?", 58, banY + 56);
  ctx.textAlign = "left";

  ctx.fillStyle = C.ink; ctx.font = `750 23px ${FONT}`;
  ctx.fillText(T.phWaitBannerT, 106, banY + 40);
  ctx.fillStyle = C.sub; ctx.font = `500 19px ${FONT}`;
  const bSub = wrapLines(ctx, T.phWaitBannerSub, W - 260, 1);
  ctx.fillText(bSub[0] || "", 106, banY + 76);

  ctx.font = `700 17.5px ${FONT}`;
  const wbW = ctx.measureText(T.stWaiting).width + 26;
  drawPill(ctx, W - 24 - wbW, banY + 40, T.stWaiting, {
    bg: C.amberSoft, fg: C.amberText, border: C.amber, px: 13, h: 34, fontPx: 17.5,
  });

  // Sessions Header Row
  let sy = banY + 132;
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, sy, W, 70);
  ctx.fillStyle = C.sub; ctx.font = `650 20.5px ${FONT}`;
  ctx.fillText(T.phSessSec, 26, sy + 35);
  const nwW = drawPill(ctx, W - 208, sy + 16, T.phNewBtn, {
    bg: C.accentSoft, fg: C.accentText, px: 16, h: 38, fontPx: 19, weight: 750,
  });
  ctx.fillStyle = C.sub; ctx.font = `600 19.5px ${FONT}`;
  ctx.fillText(T.phHistBtn, W - 208 + nwW + 18, sy + 35);
  ctx.fillStyle = C.borderSoft;
  ctx.fillRect(0, sy + 70, W, 1.5);
  sy += 72;

  // 4 Authentic Running Agent Sessions
  const sessions = [
    { name: T.phS1Name, time: T.phS1Time, meta: T.phS1Meta, dot: C.green, badge: T.phS1Unread, badgeType: "unread" },
    { name: T.phS2Name, time: T.phS2Time, meta: T.phS2Meta, dot: C.amber, badge: T.stWaiting, badgeType: "wait" },
    { name: T.phS3Name, time: T.phS3Time, meta: T.phS3Meta, dot: C.green, badge: null },
    { name: T.phS4Name, time: T.phS4Time, meta: T.phS4Meta, dot: C.green, badge: null },
  ];
  for (const s of sessions) {
    const rowH = 122;
    ctx.fillStyle = C.surface;
    ctx.fillRect(0, sy, W, rowH);
    ctx.fillStyle = C.borderSoft;
    ctx.fillRect(26, sy + rowH - 1.2, W - 52, 1.2);

    ctx.fillStyle = C.ink; ctx.font = `750 25px ${FONT}`;
    ctx.fillText(s.name, 26, sy + 38);
    ctx.fillStyle = C.mute; ctx.font = `550 18.5px ${FONT}`; ctx.textAlign = "right";
    ctx.fillText(s.time, W - 26, sy + 38);
    ctx.textAlign = "left";

    ctx.beginPath(); ctx.arc(33, sy + 82, 6, 0, Math.PI * 2);
    ctx.fillStyle = s.dot; ctx.fill();
    ctx.fillStyle = s.dot === C.amber ? C.amberText : C.greenText;
    ctx.font = `600 19.5px ${FONT}`;
    ctx.fillText(s.meta, 48, sy + 83);

    if (s.badge) {
      ctx.font = `750 17.5px ${FONT}`;
      const bw = ctx.measureText(s.badge).width + 24;
      if (s.badgeType === "unread") {
        ctx.beginPath(); ctx.arc(W - 26 - bw - 16, sy + 82, 6.5, 0, Math.PI * 2);
        ctx.fillStyle = C.red; ctx.fill();
        drawPill(ctx, W - 26 - bw, sy + 66, s.badge, { bg: C.redSoft, fg: C.redText, px: 12, h: 32, fontPx: 17.5 });
      } else {
        drawPill(ctx, W - 26 - bw, sy + 66, s.badge, { bg: "#f59e0b", fg: "#111827", px: 12, h: 32, fontPx: 17.5, weight: 800 });
      }
    }
    sy += rowH;
  }

  // Real 4+1 Bottom Navigation Bar (消息 highlighted!)
  const navH = 118;
  const navY = H - navH;
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, navY, W, navH);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, navY, W, 1.5);

  const navItems = [
    { kind: "home", label: T.phNav1, x: 74, active: false, badge: st.pendingCount, badgeCol: "#f59e0b" },
    { kind: "map", label: T.phNav2, x: 204, active: false },
    { kind: "fab", x: W / 2 },
    { kind: "inbox", label: T.phNav3, x: W - 204, active: true, badge: 4, badgeCol: C.red },
    { kind: "me", label: T.phNav4, x: W - 74, active: false },
  ];
  for (const ni of navItems) {
    if (ni.kind === "fab") {
      ctx.beginPath(); ctx.arc(ni.x, navY + 46, 33, 0, Math.PI * 2);
      ctx.fillStyle = C.accent; ctx.fill();
      ctx.strokeStyle = "#ffffff"; ctx.lineWidth = 3.2; ctx.lineCap = "round";
      ctx.beginPath();
      ctx.moveTo(ni.x - 13, navY + 46); ctx.lineTo(ni.x + 13, navY + 46);
      ctx.moveTo(ni.x, navY + 33); ctx.lineTo(ni.x, navY + 59);
      ctx.stroke();
    } else {
      if (ni.active) {
        fillRRect(ctx, ni.x - 44, navY + 12, 88, 42, 21, C.accentSoft, null);
      }
      if (ni.kind === "home") icoHome(ctx, ni.x, navY + 33, 13.5, C.sub, 2.3);
      else if (ni.kind === "map") icoMap(ctx, ni.x, navY + 33, 14, C.sub, 2.2);
      else if (ni.kind === "inbox") icoChat(ctx, ni.x, navY + 33, 14, C.accent, 2.5);
      else if (ni.kind === "me") drawAvatar(ctx, ni.x, navY + 33, 18, "#2563eb", "L");

      if (ni.badge > 0) {
        ctx.beginPath(); ctx.arc(ni.x + 26, navY + 18, 12.5, 0, Math.PI * 2);
        ctx.fillStyle = ni.badgeCol; ctx.fill();
        ctx.fillStyle = "#ffffff"; ctx.font = `800 15.5px ${MONO}`; ctx.textAlign = "center";
        ctx.fillText(String(ni.badge), ni.x + 26, navY + 19);
      }
      ctx.textAlign = "center";
      ctx.fillStyle = ni.active ? C.accentText : C.sub;
      ctx.font = `${ni.active ? 750 : 600} 19.5px ${FONT}`;
      ctx.fillText(ni.label, ni.x, navY + 76);
      ctx.textAlign = "left";
    }
  }
  drawPhoneHomeBar(ctx, W, H, C);

  // Soft touch indicator tapping 评论回复 at t=7.45s
  const tx = lerp(240, 92, st.tapMsgMove);
  const ty = lerp(310, scY + 12, st.tapMsgMove);
  drawTouchIndicator(ctx, tx, ty, st.tapMsgVis, st.tapMsgPress, st.tapMsgRipple, "#60a5fa");
}

// 3. FULL-SCREEN SimpleMessageCategoryActivity (评论回复 — Phase 02 Part 2)
function paintPhoneComments(ctx, W, H, t, st, C, T, dark, media) {
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);
  drawPhoneStatusBar(ctx, W, C);

  // Top Bar: < 评论回复 + broom
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 56, W, 72);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, 127, W, 1.5);
  icoBack(ctx, 42, 92, 13, C.ink, 3.0);
  ctx.fillStyle = C.ink; ctx.font = `800 28px ${FONT}`;
  ctx.fillText(T.phComTitle, 78, 93);
  icoBroom(ctx, W - 44, 92, 13.5, C.sub, 2.2);

  let y = 154;
  ctx.fillStyle = C.sub; ctx.font = `750 22px ${FONT}`;
  ctx.fillText(T.phComPending, 26, y);
  y += 22;

  const replied1 = st.phoneReplyK > 0.45;
  let replyBtnCx = W - 90, replyBtnCy = 520;

  // Helper to render authentic comment notification card with exact dynamic height (zero overlap)
  const drawCommentCard = (cfg) => {
    const startY = y;
    ctx.font = `550 19.5px ${FONT}`;
    const bLines = wrapLines(ctx, `${cfg.pre}  ${cfg.body}`, W - 56, 3);
    const hasOrig = !!cfg.orig;
    const bodyStartOff = 84;
    const lineH = 27;
    const qH = 74;
    const qOff = bodyStartOff + bLines.length * lineH + (hasOrig ? 30 : 4);
    const btnOff = qOff + qH + 12;
    const btnH = 40;
    const cardH = btnOff + btnH + 14;

    ctx.fillStyle = C.surface;
    ctx.fillRect(0, startY, W, cardH);
    ctx.fillStyle = C.border;
    ctx.fillRect(0, startY + cardH - 1.5, W, 1.5);

    // Header row: avatar + author + #project + time + unread dot
    drawAvatar(ctx, 54, startY + 38, 24, cfg.avBg, "C");
    ctx.fillStyle = C.ink; ctx.font = `750 21.5px ${FONT}`;
    ctx.fillText(cfg.author, 92, startY + 29);
    const aw = ctx.measureText(cfg.author).width;
    ctx.fillStyle = C.mute; ctx.font = `550 18px ${FONT}`;
    ctx.fillText(T.projectTag, 92 + aw + 12, startY + 29);
    ctx.fillText(cfg.time, 92, startY + 55);

    if (cfg.unread) {
      ctx.beginPath(); ctx.arc(W - 34, startY + 34, 6.5, 0, Math.PI * 2);
      ctx.fillStyle = C.red; ctx.fill();
    }

    // Comment body
    let cy = startY + bodyStartOff;
    ctx.font = `550 19.5px ${FONT}`;
    bLines.forEach((ln, i) => {
      if (i === 0 && ln.startsWith(cfg.pre)) {
        ctx.fillStyle = C.sub;
        ctx.fillText(cfg.pre, 28, cy);
        const pw = ctx.measureText(cfg.pre).width;
        ctx.fillStyle = C.ink;
        ctx.fillText(ln.slice(cfg.pre.length), 28 + pw, cy);
      } else {
        ctx.fillStyle = C.ink;
        ctx.fillText(ln, 28, cy);
      }
      cy += lineH;
    });

    if (hasOrig) {
      ctx.fillStyle = C.mute; ctx.font = `500 17.5px ${FONT}`;
      const oLn = wrapLines(ctx, cfg.orig, W - 56, 1);
      ctx.fillText(oLn[0] || "", 28, cy + 2);
    }

    // Linked node snippet box with real Wandering Earth FPS thumbnail
    const qy = startY + qOff;
    fillRRect(ctx, 28, qy, 4, qH, 2, C.border, null);
    ctx.fillStyle = C.ink; ctx.font = `650 18.5px ${FONT}`;
    const nLines = wrapLines(ctx, cfg.nodeTitle, W - 204, 2);
    nLines.forEach((ln, idx) => ctx.fillText(ln, 44, qy + 15 + idx * 23));
    ctx.fillStyle = C.mute; ctx.font = `550 16.5px ${FONT}`;
    ctx.fillText(cfg.nodeMeta, 44, qy + 62);
    drawRoundedThumb(ctx, cfg.thumb, W - 146, qy + 1, 120, 72, 9, C.border, 1.2);

    // Bottom-right ○ 回复 / ✓ 已回复 pill
    const btnY = startY + btnOff;
    const btnLabel = cfg.replied ? T.phRepliedBtn : T.phReplyBtn;
    ctx.font = `700 18.5px ${FONT}`;
    const bw = ctx.measureText(btnLabel).width + 32;
    const bx = W - 26 - bw;
    fillRRect(
      ctx, bx, btnY, bw, btnH, 20,
      cfg.replied ? C.greenSoft : C.surfaceAlt,
      cfg.replied ? C.green : C.border,
      cfg.replied ? 1.8 : 1.3,
    );
    ctx.fillStyle = cfg.replied ? C.greenText : C.ink;
    ctx.textAlign = "center";
    ctx.fillText(btnLabel, bx + bw / 2, btnY + btnH / 2 + 1);
    ctx.textAlign = "left";

    if (cfg.isPrimary) {
      replyBtnCx = bx + bw / 2;
      replyBtnCy = btnY + btnH / 2;
    }
    y = startY + cardH + 10;
  };

  drawCommentCard({
    author: "claude-art",
    avBg: "#2563eb",
    time: T.phCom1Time,
    pre: T.phCom1Pre,
    body: T.phCom1Body,
    orig: T.phCom1Orig,
    nodeTitle: T.phCom1Node,
    nodeMeta: T.phCom1NodeMeta,
    thumb: media.imgApproach,
    unread: !replied1,
    replied: replied1,
    isPrimary: true,
  });

  drawCommentCard({
    author: "claude-cine",
    avBg: "#059669",
    time: T.phCom2Time,
    pre: T.phCom2Pre,
    body: T.phCom2Body,
    orig: null,
    nodeTitle: T.phCom2Node,
    nodeMeta: T.phCom2NodeMeta,
    thumb: media.imgWipe,
    unread: true,
    replied: false,
    isPrimary: false,
  });

  // Earlier section peek (以往)
  if (y < H - 180) {
    ctx.fillStyle = C.sub; ctx.font = `750 21px ${FONT}`;
    ctx.fillText(T.phComEarlier, 26, y + 18);
    y += 42;
    ctx.fillStyle = C.surface;
    ctx.fillRect(0, y, W, H - y);
    drawAvatar(ctx, 56, y + 40, 24, "#7c3aed", "C");
    ctx.fillStyle = C.ink; ctx.font = `750 21px ${FONT}`;
    ctx.fillText("Claude Code", 94, y + 32);
    ctx.fillStyle = C.mute; ctx.font = `550 18px ${FONT}`;
    ctx.fillText(T.projectTag + " · " + T.phCom3Time, 94, y + 58);
    ctx.fillStyle = C.sub; ctx.font = `500 19px ${FONT}`;
    const c3Lines = wrapLines(ctx, T.phCom3Body, W - 56, 2);
    c3Lines.forEach((ln, idx) => ctx.fillText(ln, 28, y + 92 + idx * 27));
    if (y + 160 < H - 40) {
      drawRoundedThumb(ctx, media.imgEngine, W - 150, y + 150, 124, 76, 10, C.border, 1.2);
      ctx.fillStyle = C.ink; ctx.font = `650 18.5px ${FONT}`;
      const n3 = wrapLines(ctx, T.phCom3Node, W - 208, 2);
      n3.forEach((ln, idx) => ctx.fillText(ln, 44, y + 166 + idx * 24));
      ctx.fillStyle = C.mute; ctx.font = `550 16.5px ${FONT}`;
      ctx.fillText(T.phCom3NodeMeta, 44, y + 218);
    }
  }

  // Floating emerald quick-reply confirmation toast (pops up after tapping ○ 回复!)
  if (st.replyToastK > 0.02) {
    ctx.save();
    const k = clamp01(st.replyToastK);
    ctx.globalAlpha = k;
    ctx.font = `750 21px ${FONT}`;
    const tw = Math.min(W - 44, ctx.measureText(T.phReplyToast).width + 48);
    const th = 58;
    const tx = (W - tw) / 2;
    const ty = H - 108 + (1 - k) * 26;
    fillRRect(ctx, tx, ty, tw, th, 29, dark ? "rgba(6,44,32,0.96)" : "#059669", "#34d399", 2.2);
    ctx.fillStyle = dark ? "#34d399" : "#ffffff";
    ctx.textAlign = "center";
    ctx.fillText(T.phReplyToast, W / 2, ty + th / 2 + 1);
    ctx.textAlign = "left";
    ctx.restore();
  }

  drawPhoneHomeBar(ctx, W, H, C);

  // Soft touch indicator tapping ○ 回复 at t=9.80s
  const tx = lerp(replyBtnCx - 120, replyBtnCx, st.tapReplyMove);
  const ty = lerp(replyBtnCy + 110, replyBtnCy, st.tapReplyMove);
  drawTouchIndicator(ctx, tx, ty, st.tapReplyVis, st.tapReplyPress, st.tapReplyRipple, "#34d399");
}

// 4. FULL-SCREEN RunActivity (M3-美术渲染 — Phase 03, ZERO split screen!)
function paintPhoneChat(ctx, W, H, t, st, C, T, dark, media) {
  ctx.fillStyle = C.bg;
  ctx.fillRect(0, 0, W, H);
  drawPhoneStatusBar(ctx, W, C);

  // Top Bar: < ≡ ● M3-美术渲染 [运行中] ⋮
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 56, W, 74);
  ctx.fillStyle = C.border;
  ctx.fillRect(0, 129, W, 1.5);
  icoBack(ctx, 38, 93, 13, C.ink, 3.0);
  icoMenu(ctx, 94, 93, 12.5, C.sub, 2.5);
  ctx.beginPath(); ctx.arc(134, 93, 6.5, 0, Math.PI * 2);
  ctx.fillStyle = C.green; ctx.fill();
  ctx.fillStyle = C.ink; ctx.font = `800 26px ${FONT}`;
  ctx.fillText(T.phChatTitle, 152, 94);

  ctx.font = `750 18px ${FONT}`;
  const stW = ctx.measureText(T.phChatStatus).width + 26;
  drawPill(ctx, W - 64 - stW, 75, T.phChatStatus, {
    bg: C.greenSoft, fg: C.greenText, px: 13, h: 36, r: 10, fontPx: 18,
  });
  ctx.fillStyle = C.sub; ctx.font = `800 26px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("⋮", W - 32, 94);
  ctx.textAlign = "left";

  // Full-Screen Conversation Thread (148..1185)
  let y = 152;

  // Message 1: Historical User Prompt Bubble (right)
  ctx.font = `550 20.5px ${FONT}`;
  const u1Lines = wrapLines(ctx, T.phChatU1, W - 144, 3);
  const u1H = 26 + u1Lines.length * 30;
  fillRRect(ctx, 76, y, W - 102, u1H, 18, C.userBubbleBg, C.userBubbleBorder, 1.4);
  ctx.fillStyle = "#ffffff";
  u1Lines.forEach((ln, i) => ctx.fillText(ln, 98, y + 26 + i * 30));
  y += u1H + 14;
  ctx.fillStyle = C.mute; ctx.font = `600 16px ${MONO}`; ctx.textAlign = "right";
  ctx.fillText(`${T.phChatPromptTag}  13:18`, W - 30, y);
  ctx.textAlign = "left";
  y += 24;

  // Message 2: Claude Code Reply Card (left)
  ctx.font = `500 20px ${FONT}`;
  const a1Lines = wrapLines(ctx, T.phChatA1, W - 96, 3);
  const a1H = 66 + a1Lines.length * 29;
  fillRRect(ctx, 24, y, W - 48, a1H, 18, C.surface, C.border, 1.3);
  fillRRect(ctx, 42, y + 16, 30, 30, 9, C.accentSoft, null);
  icoSparkle(ctx, 57, y + 31, 9, C.accentText);
  ctx.fillStyle = C.ink; ctx.font = `750 20px ${FONT}`;
  ctx.fillText("Claude Code", 82, y + 32);
  const clW = ctx.measureText("Claude Code").width;
  drawPill(ctx, 82 + clW + 10, y + 18, "claude-sonnet-4", {
    bg: C.chipBg, fg: C.sub, px: 10, h: 27, r: 8, fontPx: 14.5, mono: true, weight: 600,
  });
  ctx.fillStyle = C.mute; ctx.font = `550 16px ${MONO}`; ctx.textAlign = "right";
  ctx.fillText("13:21", W - 42, y + 32);
  ctx.textAlign = "left";
  ctx.fillStyle = C.ink; ctx.font = `500 20px ${FONT}`;
  a1Lines.forEach((ln, i) => ctx.fillText(ln, 44, y + 66 + i * 29));
  y += a1H + 16;

  // Message 3: Claude Code Upload + Real F-0003 Attachment Pill
  const a2Lines = wrapLines(ctx, T.phChatA2, W - 96, 3);
  const a2H = 122 + a2Lines.length * 29;
  fillRRect(ctx, 24, y, W - 48, a2H, 18, C.surface, C.border, 1.3);
  fillRRect(ctx, 42, y + 16, 30, 30, 9, C.accentSoft, null);
  icoSparkle(ctx, 57, y + 31, 9, C.accentText);
  ctx.fillStyle = C.ink; ctx.font = `750 20px ${FONT}`;
  ctx.fillText("Claude Code", 82, y + 32);
  drawPill(ctx, 82 + clW + 10, y + 18, "claude-sonnet-4", {
    bg: C.chipBg, fg: C.sub, px: 10, h: 27, r: 8, fontPx: 14.5, mono: true, weight: 600,
  });
  ctx.fillStyle = C.mute; ctx.font = `550 16px ${MONO}`; ctx.textAlign = "right";
  ctx.fillText("13:35", W - 42, y + 32);
  ctx.textAlign = "left";
  ctx.fillStyle = C.ink; ctx.font = `500 20px ${FONT}`;
  a2Lines.forEach((ln, i) => ctx.fillText(ln, 44, y + 66 + i * 29));

  // Real Wandering Earth FPS attachment pill inside Claude Code reply
  const attY = y + 64 + a2Lines.length * 29;
  fillRRect(ctx, 42, attY, W - 96, 46, 12, C.surfaceAlt, C.border, 1.2);
  drawRoundedThumb(ctx, media.imgApproach, 48, attY + 5, 56, 36, 7);
  icoClip(ctx, 119, attY + 23, 8.5, C.accentText, 1.9);
  ctx.fillStyle = C.accentText; ctx.font = `650 17.5px ${MONO}`;
  ctx.fillText(T.phChatAttach, 134, attY + 24);
  y += a2H + 18;

  // Message 4: Dynamic Sent User Bubble (pops in smoothly after tapping ↑ at 15.5s!)
  if (st.chatSentK > 0.02) {
    ctx.save();
    const k = st.chatSentK;
    ctx.globalAlpha = k;
    const shift = (1 - k) * 26;
    ctx.font = `700 21.5px ${FONT}`;
    const msgW = Math.min(W - 110, ctx.measureText(T.phChatSendText).width + 52);
    const bx = W - 26 - msgW;
    fillRRect(ctx, bx, y + shift, msgW, 58, 18, C.userBubbleSentBg, "#60a5fa", 1.8);
    ctx.fillStyle = "#ffffff";
    ctx.fillText(T.phChatSendText, bx + 26, y + 30 + shift);
    ctx.fillStyle = C.mute; ctx.font = `600 15.5px ${FONT}`; ctx.textAlign = "right";
    ctx.fillText(`${T.phChatPromptTag} · ${T.phNow}`, W - 30, y + 76 + shift);
    ctx.textAlign = "left";
    ctx.restore();
    y += 96;
  }

  // Message 5: Dynamic Claude Code Live Acknowledgement Card
  if (st.chatReplyK > 0.02) {
    ctx.save();
    const k = st.chatReplyK;
    ctx.globalAlpha = k;
    const shift = (1 - k) * 22;
    ctx.font = `550 19.5px ${FONT}`;
    const a3Lines = wrapLines(ctx, T.phChatA3, W - 96, 2);
    const a3H = 104 + a3Lines.length * 28;
    fillRRect(ctx, 24, y + shift, W - 48, a3H, 18, C.surface, C.green, 1.6);
    fillRRect(ctx, 42, y + 14 + shift, 28, 28, 8, C.greenSoft, null);
    icoSparkle(ctx, 56, y + 28 + shift, 8.5, C.greenText);
    ctx.fillStyle = C.ink; ctx.font = `750 19px ${FONT}`;
    ctx.fillText("Claude Code", 80, y + 29 + shift);
    ctx.fillStyle = C.greenText; ctx.font = `650 15.5px ${FONT}`; ctx.textAlign = "right";
    ctx.fillText(T.phNow, W - 42, y + 29 + shift);
    ctx.textAlign = "left";
    ctx.fillStyle = C.ink; ctx.font = `550 19.5px ${FONT}`;
    a3Lines.forEach((ln, i) => ctx.fillText(ln, 44, y + 60 + i * 28 + shift));
    drawPill(ctx, 44, y + 58 + a3Lines.length * 28 + shift, T.phChatA3Badge, {
      bg: C.greenSoft, fg: C.greenText, px: 13, h: 32, fontPx: 16.5, weight: 700,
    });
    ctx.restore();
  }

  // Full-Width Bottom 16dp Composer Card (exact match to phone-chat-zh.png — ZERO split screen!)
  const compY = H - 196;
  const compH = 162;
  const activeBorder = st.composerActiveK > 0.1 ? C.accent : C.border;
  fillRRect(ctx, 22, compY, W - 44, compH, 24, C.surface, activeBorder, st.composerActiveK > 0.1 ? 2.4 : 1.5);

  // Live typing text vs placeholder
  const chars = [...T.phChatSendText];
  const nShown = st.composerActiveK > 0.08 ? Math.round(chars.length * st.typeFrac) : 0;
  const typedStr = chars.slice(0, nShown).join("");

  if (nShown > 0) {
    ctx.fillStyle = C.ink;
    ctx.font = `600 23.5px ${FONT}`;
    ctx.fillText(typedStr, 46, compY + 46);
    const tw = ctx.measureText(typedStr).width;
    timeOp(ctx, 46 + tw + 2, compY + 28, 8, 36, t, (c, tt) => {
      if (Math.sin(tt * 9) > -0.25) {
        c.fillStyle = C.accent;
        c.fillRect(46 + tw + 4, compY + 30, 3.2, 32);
      }
    });
  } else {
    ctx.fillStyle = C.mute;
    ctx.font = `550 22.5px ${FONT}`;
    ctx.fillText(T.phChatPlaceholder, 46, compY + 46);
  }

  // Bottom composer toolbar: + | [🖼] | [👁] | ✨ claude-sonnet-4 ... blue ↑
  const tbY = compY + 116;
  ctx.fillStyle = C.sub; ctx.font = `500 34px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("+", 62, tbY + 1);
  ctx.textAlign = "left";
  icoImage(ctx, 122, tbY, 14, C.sub, 2.2);
  icoEye(ctx, 184, tbY, 14.5, C.sub, 2.2);
  icoSparkle(ctx, 238, tbY, 10, C.sub);
  ctx.fillStyle = C.sub; ctx.font = `600 20px ${MONO}`;
  ctx.fillText("claude-sonnet-4", 258, tbY + 1);

  const sendCx = W - 64;
  const sendCy = tbY;
  const sScale = 1 - 0.08 * st.tapSendPress;
  ctx.save();
  ctx.translate(sendCx, sendCy);
  ctx.scale(sScale, sScale);
  ctx.beginPath(); ctx.arc(0, 0, 29, 0, Math.PI * 2);
  ctx.fillStyle = C.accent; ctx.fill();
  ctx.fillStyle = "#ffffff"; ctx.font = `800 28px ${FONT}`; ctx.textAlign = "center";
  ctx.fillText("↑", 0, 1);
  ctx.restore();
  ctx.textAlign = "left";

  drawPhoneHomeBar(ctx, W, H, C);

  // Soft touch indicator tapping blue ↑ send button at t=15.50s
  const tx = lerp(sendCx - 110, sendCx, st.tapSendMove);
  const ty = lerp(sendCy - 120, sendCy, st.tapSendMove);
  drawTouchIndicator(ctx, tx, ty, st.tapSendVis, st.tapSendPress, st.tapSendRipple, "#60a5fa");
}

// Unified Phone Painter with smooth native horizontal slide transitions across the 4 full-screen views
function paintPhone(ctx, W, H, t, st, hoverK, media, bufs) {
  const dark = isDark();
  const C = getPalette(dark);
  const T = isZh() ? COPY.zh : COPY.en;

  const paintByKey = (targetCtx, key) => {
    targetCtx.clearRect(0, 0, W, H);
    if (key === "feed") paintPhoneFeed(targetCtx, W, H, t, st, C, T, dark, media);
    else if (key === "detail") paintPhoneDetail(targetCtx, W, H, t, st, C, T, dark, media);
    else if (key === "messages") paintPhoneMessages(targetCtx, W, H, t, st, C, T, dark);
    else if (key === "comments") paintPhoneComments(targetCtx, W, H, t, st, C, T, dark, media);
    else paintPhoneChat(targetCtx, W, H, t, st, C, T, dark, media);
  };

  // Determine if inside a short cross-slide transition window
  let fromKey = null, toKey = null, k = 0;
  if (st.inFeed && st.raw >= 3.55) {
    fromKey = "feed"; toKey = "detail"; k = st.kToDetail;
  } else if (st.inFeed) {
    // feed only
  } else if (st.ct >= 5.82 && st.ct <= 6.22) {
    fromKey = "detail"; toKey = "messages"; k = st.kToMsg;
  } else if (st.ct >= 7.78 && st.ct <= 8.18) {
    fromKey = "messages"; toKey = "comments"; k = st.kToCom;
  } else if (st.ct >= 11.80 && st.ct <= 12.20) {
    fromKey = "comments"; toKey = "chat"; k = st.kToChat;
  } else if (st.ct >= 17.68) {
    fromKey = "chat"; toKey = "feed"; k = st.kLoopWrap;
  }

  if (fromKey && toKey && bufs) {
    paintByKey(bufs.ctxA, fromKey);
    paintByKey(bufs.ctxB, toKey);
    ctx.clearRect(0, 0, W, H);
    ctx.save();
    ctx.globalAlpha = 1 - k * 0.35;
    ctx.drawImage(bufs.canA, -W * 0.24 * k, 0, W, H);
    ctx.globalAlpha = clamp01(k * 1.15);
    ctx.drawImage(bufs.canB, W * (1 - k), 0, W, H);
    ctx.restore();
  } else {
    paintByKey(ctx, st.phoneScreen);
  }
}

// ------------------------------------------------------------------ Three.js UI Plane & Hardware Chassis Builders
const UI_VERT = `
  varying vec2 vUv;
  void main() {
    vUv = uv;
    gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
  }
`;

const UI_FRAG = `
  uniform sampler2D map;
  uniform vec2 size;
  uniform float radius;
  uniform vec3 border;
  uniform float borderW;
  uniform float glowK;
  uniform vec3 glowColor;
  uniform float lodBias;
  // Up to two small "patch" textures cut from the same canvas (same texel density), each covering one
  // time-varying part (video / live dot / caret) plus a static margin. Between full repaints only these are
  // uploaded, so the big screen texture and its mipmaps stay untouched. rect = (u0, v0, u1, v1).
  uniform sampler2D patch0;
  uniform sampler2D patch1;
  uniform vec4 patchRect0;
  uniform vec4 patchRect1;
  varying vec2 vUv;
  vec4 patchMix(vec4 c, sampler2D tx, vec4 r) {
    vec2 q = (vUv - r.xy) / (r.zw - r.xy);
    vec4 p = texture2D(tx, q, lodBias);
    float inside = step(0.0, q.x) * step(q.x, 1.0) * step(0.0, q.y) * step(q.y, 1.0);
    return mix(c, p, inside);
  }
  float rbox(vec2 p, vec2 b, float r) {
    vec2 q = abs(p) - b + r;
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
  }
  void main() {
    vec2 p = (vUv - 0.5) * size;
    float d = rbox(p, size * 0.5, radius);
    float aa = fwidth(d);
    float a = 1.0 - smoothstep(-aa, aa, d);
    vec4 c = texture2D(map, vUv, lodBias);
    c = patchMix(c, patch0, patchRect0);
    c = patchMix(c, patch1, patchRect1);
    vec3 col = c.rgb;
    float edge = 1.0 - smoothstep(0.0, borderW + aa, abs(d + borderW * 0.5));
    vec3 edgeCol = mix(border, glowColor, glowK);
    col = mix(col, edgeCol, edge * step(0.0001, borderW));
    float sheen = smoothstep(0.95, 0.15, vUv.x + (1.0 - vUv.y)) * (0.018 + 0.02 * glowK);
    col += vec3(sheen);
    gl_FragColor = vec4(col, a * c.a);
    #include <colorspace_fragment>
  }
`;

function makeRoundedShape(w, h, r) {
  const s = new THREE.Shape();
  s.moveTo(-w / 2 + r, -h / 2);
  s.lineTo(w / 2 - r, -h / 2);
  s.quadraticCurveTo(w / 2, -h / 2, w / 2, -h / 2 + r);
  s.lineTo(w / 2, h / 2 - r);
  s.quadraticCurveTo(w / 2, h / 2, w / 2 - r, h / 2);
  s.lineTo(-w / 2 + r, h / 2);
  s.quadraticCurveTo(-w / 2, h / 2, -w / 2, h / 2 - r);
  s.lineTo(-w / 2, -h / 2 + r);
  s.quadraticCurveTo(-w / 2, -h / 2, -w / 2 + r, -h / 2);
  return s;
}

// Wide-feathered, Gaussian-like soft ambient glow texture — ZERO hard shadow edges or dark oval puddles!
function makeAmbientGlowTex(dark) {
  const c = document.createElement("canvas");
  c.width = 512; c.height = 512;
  const g = c.getContext("2d");
  const gr = g.createRadialGradient(256, 256, 12, 256, 256, 250);
  if (dark) {
    gr.addColorStop(0.00, "rgba(37, 99, 235, 0.24)");
    gr.addColorStop(0.28, "rgba(30, 64, 175, 0.14)");
    gr.addColorStop(0.56, "rgba(15, 23, 42, 0.07)");
    gr.addColorStop(0.80, "rgba(15, 23, 42, 0.018)");
    gr.addColorStop(1.00, "rgba(15, 23, 42, 0)");
  } else {
    gr.addColorStop(0.00, "rgba(38, 66, 118, 0.18)");
    gr.addColorStop(0.30, "rgba(48, 82, 146, 0.105)");
    gr.addColorStop(0.58, "rgba(59, 130, 246, 0.038)");
    gr.addColorStop(0.82, "rgba(59, 130, 246, 0.011)");
    gr.addColorStop(1.00, "rgba(59, 130, 246, 0)");
  }
  g.fillStyle = gr;
  g.fillRect(0, 0, 512, 512);
  return new THREE.CanvasTexture(c);
}

function makeRimGlowTex() {
  const c = document.createElement("canvas");
  c.width = 256; c.height = 256;
  const g = c.getContext("2d");
  g.filter = "blur(22px)";
  g.strokeStyle = "rgba(96, 165, 250, 0.92)";
  g.lineWidth = 14;
  rrect(g, 42, 42, 172, 172, 26);
  g.stroke();
  return new THREE.CanvasTexture(c);
}

function makeGlowDotTex() {
  const c = document.createElement("canvas");
  c.width = 64; c.height = 64;
  const g = c.getContext("2d");
  const gr = g.createRadialGradient(32, 32, 2, 32, 32, 30);
  gr.addColorStop(0, "rgba(255,255,255,1)");
  gr.addColorStop(0.35, "rgba(147,197,253,0.9)");
  gr.addColorStop(1, "rgba(59,130,246,0)");
  g.fillStyle = gr;
  g.fillRect(0, 0, 64, 64);
  return new THREE.CanvasTexture(c);
}

const NO_PATCH_TEX = new THREE.DataTexture(new Uint8Array([0, 0, 0, 0]), 1, 1);
NO_PATCH_TEX.needsUpdate = true;

function buildScreenPlane(tex, w, h, radius, borderHex, borderW) {
  const mat = new THREE.ShaderMaterial({
    uniforms: {
      map: { value: tex },
      size: { value: new THREE.Vector2(w, h) },
      radius: { value: radius },
      border: { value: new THREE.Color(borderHex) },
      borderW: { value: borderW },
      glowK: { value: 0 },
      glowColor: { value: new THREE.Color("#60a5fa") },
      lodBias: { value: -0.72 },
      patch0: { value: NO_PATCH_TEX },
      patch1: { value: NO_PATCH_TEX },
      patchRect0: { value: new THREE.Vector4(2, 2, 3, 3) },
      patchRect1: { value: new THREE.Vector4(2, 2, 3, 3) },
    },
    vertexShader: UI_VERT,
    fragmentShader: UI_FRAG,
    transparent: true,
    depthWrite: true,
  });
  return new THREE.Mesh(new THREE.PlaneGeometry(w, h), mat);
}

function buildDesktopRig(tex, ambientGlowTex, rimTex, pal) {
  const sw = 9.4, sh = sw * (DESK_H / DESK_W);
  const bw = sw + 0.30, bh = sh + 0.30;

  const bodyGeo = new THREE.ExtrudeGeometry(makeRoundedShape(bw, bh, 0.24), {
    depth: 0.20, bevelEnabled: true, bevelThickness: 0.048, bevelSize: 0.048, bevelSegments: 5,
  });
  bodyGeo.translate(0, 0, -0.24);
  const bodyMat = new THREE.MeshStandardMaterial({
    color: pal.deskBodyColor,
    metalness: pal.deskMetalness,
    roughness: pal.deskRoughness,
    emissive: pal.deskEmissive,
    emissiveIntensity: pal.deskEmissiveIntensity,
  });
  const body = new THREE.Mesh(bodyGeo, bodyMat);
  body.userData.device = "desktop";

  const bezelGeo = new THREE.ExtrudeGeometry(makeRoundedShape(sw + 0.10, sh + 0.10, 0.15), {
    depth: 0.018, bevelEnabled: false,
  });
  bezelGeo.translate(0, 0, 0.004);
  const bezelMat = new THREE.MeshStandardMaterial({
    color: pal.deskBezelColor,
    metalness: pal.deskMetalness * 0.6,
    roughness: 0.34,
  });
  const bezel = new THREE.Mesh(bezelGeo, bezelMat);
  bezel.userData.device = "desktop";

  const standMat = new THREE.MeshStandardMaterial({
    color: pal.deskStandColor,
    metalness: pal.standMetalness,
    roughness: pal.standRoughness,
    emissive: pal.deskEmissive,
    emissiveIntensity: pal.deskEmissiveIntensity * 0.85,
  });
  const neckGeo = new THREE.ExtrudeGeometry(makeRoundedShape(1.10, 0.94, 0.08), {
    depth: 0.10, bevelEnabled: true, bevelThickness: 0.02, bevelSize: 0.02, bevelSegments: 3,
  });
  neckGeo.translate(0, 0, -0.05);
  const neck = new THREE.Mesh(neckGeo, standMat);
  neck.position.set(0, -bh / 2 - 0.38, -0.22);
  neck.rotation.x = 0.08;

  const footGeo = new THREE.ExtrudeGeometry(makeRoundedShape(2.96, 1.06, 0.14), {
    depth: 0.07, bevelEnabled: true, bevelThickness: 0.018, bevelSize: 0.018, bevelSegments: 3,
  });
  footGeo.rotateX(Math.PI / 2);
  const foot = new THREE.Mesh(footGeo, standMat);
  foot.position.set(0, -bh / 2 - 0.78, -0.06);

  const screen = buildScreenPlane(tex, sw, sh, 0.12, pal.deskScreenBorder, 0.018);
  screen.position.z = 0.028;
  screen.userData.device = "desktop";
  screen.userData.size = [sw, sh];

  // Ultra-soft wide-feathered ambient glow halo ONLY (NO hard drop shadow, NO sharp oval floor shadow!)
  const glowMat = new THREE.MeshBasicMaterial({
    map: ambientGlowTex, transparent: true, opacity: pal.ambientGlowOpacityDesk, depthWrite: false,
  });
  const ambientGlow = new THREE.Mesh(new THREE.PlaneGeometry(bw * 1.66, bh * 1.72), glowMat);
  ambientGlow.position.set(0.06, -0.26, -0.62);
  ambientGlow.renderOrder = -3;

  // No device-level hover rim/glow: hover lives on the painted UI elements (RG-120 r6).
  const group = new THREE.Group();
  group.add(ambientGlow, body, bezel, neck, foot, screen);
  return { group, screen, body, bezel, bodyMat, bezelMat, standMat, glowMat, w: sw, h: sh };
}

function buildPhoneRig(tex, ambientGlowTex, rimTex, pal) {
  const sw = 2.72, sh = sw * (PHONE_H / PHONE_W);
  const bw = sw + 0.22, bh = sh + 0.24;

  const bodyGeo = new THREE.ExtrudeGeometry(makeRoundedShape(bw, bh, 0.40), {
    depth: 0.26, bevelEnabled: true, bevelThickness: 0.052, bevelSize: 0.052, bevelSegments: 5,
  });
  bodyGeo.translate(0, 0, -0.30);
  const bodyMat = new THREE.MeshStandardMaterial({
    color: pal.phoneBodyColor,
    metalness: pal.phoneMetalness,
    roughness: pal.phoneRoughness,
    emissive: pal.phoneEmissive,
    emissiveIntensity: pal.phoneEmissiveIntensity,
  });
  const body = new THREE.Mesh(bodyGeo, bodyMat);
  body.userData.device = "phone";

  const btnMat = new THREE.MeshStandardMaterial({
    color: pal.phoneRimColor,
    metalness: pal.btnMetalness,
    roughness: pal.btnRoughness,
  });
  const rimBandGeo = new THREE.ExtrudeGeometry(makeRoundedShape(bw + 0.025, bh + 0.025, 0.41), {
    depth: 0.14, bevelEnabled: true, bevelThickness: 0.018, bevelSize: 0.018, bevelSegments: 3,
  });
  rimBandGeo.translate(0, 0, -0.24);
  const rimBand = new THREE.Mesh(rimBandGeo, btnMat);
  rimBand.userData.device = "phone";

  const pwr = new THREE.Mesh(new THREE.BoxGeometry(0.05, 0.56, 0.085), btnMat);
  pwr.position.set(bw / 2 + 0.06, 0.72, -0.14);
  const vol1 = new THREE.Mesh(new THREE.BoxGeometry(0.05, 0.42, 0.085), btnMat);
  vol1.position.set(-bw / 2 - 0.06, 1.02, -0.14);
  const vol2 = new THREE.Mesh(new THREE.BoxGeometry(0.05, 0.42, 0.085), btnMat);
  vol2.position.set(-bw / 2 - 0.06, 0.46, -0.14);

  const bezelGeo = new THREE.ExtrudeGeometry(makeRoundedShape(sw + 0.08, sh + 0.08, 0.33), {
    depth: 0.016, bevelEnabled: false,
  });
  bezelGeo.translate(0, 0, 0.008);
  const bezelMat = new THREE.MeshStandardMaterial({
    color: pal.phoneBezelColor,
    metalness: pal.phoneMetalness * 0.6,
    roughness: 0.30,
  });
  const bezel = new THREE.Mesh(bezelGeo, bezelMat);
  bezel.userData.device = "phone";

  const screen = buildScreenPlane(tex, sw, sh, 0.29, pal.phoneScreenBorder, 0.015);
  screen.position.z = 0.032;
  screen.userData.device = "phone";
  screen.userData.size = [sw, sh];

  // Ultra-soft wide-feathered ambient glow halo ONLY (NO hard drop shadow, NO sharp floor oval!)
  const glowMat = new THREE.MeshBasicMaterial({
    map: ambientGlowTex, transparent: true, opacity: pal.ambientGlowOpacityPhone, depthWrite: false,
  });
  const ambientGlow = new THREE.Mesh(new THREE.PlaneGeometry(bw * 1.95, bh * 1.56), glowMat);
  ambientGlow.position.set(0.05, -0.16, -0.58);
  ambientGlow.renderOrder = -3;

  const group = new THREE.Group();
  group.add(ambientGlow, rimBand, body, bezel, pwr, vol1, vol2, screen);
  return { group, screen, body, bezel, bodyMat, bezelMat, btnMat, glowMat, w: sw, h: sh };
}

// ------------------------------------------------------------------ 2D Fallback (if WebGL unavailable)
function mountFallback(stageEl, deskCanvas, phoneCanvas, phaseBtns, media) {
  const fb = document.createElement("canvas");
  fb.className = "hero-3d-canvas";
  stageEl.replaceChildren(fb);
  const g = fb.getContext("2d");
  const draw = () => {
    const rect = stageEl.getBoundingClientRect();
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    fb.width = Math.max(1, Math.round(rect.width * dpr));
    fb.height = Math.max(1, Math.round(rect.height * dpr));
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    const st = computeTimeline(2.4);
    const dark = isDark();
    paintDesktop(deskCanvas.getContext("2d"), deskCanvas.width, deskCanvas.height, 2.4, st, 0, media);
    paintPhone(phoneCanvas.getContext("2d"), phoneCanvas.width, phoneCanvas.height, 2.4, st, 0, media, null);
    g.clearRect(0, 0, rect.width, rect.height);

    const frameFill = dark ? "#141720" : "#c2cbd8";
    const frameStroke = dark ? "#2a3346" : "#272f3d";
    const dw = rect.width * 0.64, dh = dw * (DESK_H / DESK_W);
    const dx = rect.width * 0.03, dy = (rect.height - dh) / 2;
    fillRRect(g, dx - 8, dy - 8, dw + 16, dh + 16, 12, frameFill, frameStroke, 1.5);
    g.drawImage(deskCanvas, dx, dy, dw, dh);

    const ph = Math.min(rect.height * 0.84, dh * 0.98), pw = ph * (PHONE_W / PHONE_H);
    const px = rect.width - pw - rect.width * 0.04, py = (rect.height - ph) / 2 + 6;
    fillRRect(g, px - 7, py - 7, pw + 14, ph + 14, 18, frameFill, frameStroke, 1.5);
    g.drawImage(phoneCanvas, px, py, pw, ph);

    phaseBtns.forEach((b, i) => b.setAttribute("aria-pressed", String(i === 0)));
  };
  draw();
  window.addEventListener("resize", draw);
  new MutationObserver(draw).observe(root, { attributes: true, attributeFilter: ["lang", "data-theme"] });
}

// ------------------------------------------------------------------ Main init

// ---- Quality tiers (v11 perf) ----
// ?q=high|balanced|fast|lite picks one; ?q=auto (default) starts at balanced and adapts from measured frame times.
//   pr       max device-pixel ratio of the WebGL canvas      aaMaxPr  MSAA only while the used ratio <= this
//   canvas   screen-canvas scale (1 = 1800x1125 / 680x1400)  screenFps / renderFps  screen repaint / camera cadence
//   lights   "full" (5 lights) or "lean" (3, fill+rim folded into key/hemi)       pulses  sync-arc sprites
//   live     false = static stage: no video, no clock; renders only on input (focus glide, phase, theme)
const TIERS = {
  high: { pr: 2, aaMaxPr: 99, canvas: 1, screenFps: 30, renderFps: 60, lights: "full", pulses: 5, aniso: 8, live: true },
  balanced: { pr: 1.5, aaMaxPr: 1.49, canvas: 0.8, screenFps: 24, renderFps: 60, lights: "full", pulses: 5, aniso: 8, live: true },
  fast: { pr: 1, aaMaxPr: 0, canvas: 0.66, screenFps: 20, renderFps: 30, lights: "lean", pulses: 2, aniso: 4, live: true },
  lite: { pr: 1.5, aaMaxPr: 1.49, canvas: 1, screenFps: 0, renderFps: 60, lights: "full", pulses: 5, aniso: 8, live: false },
};
const TIER_ORDER = ["high", "balanced", "fast", "lite"];

function initHero3DStage() {
  const stageEl = document.getElementById("hero-3d-stage");
  if (!stageEl) return;
  const phaseBtns = [...document.querySelectorAll(".hero-phase-btn")];

  const params = new URLSearchParams(location.search);
  const qParam = (params.get("q") || "auto").toLowerCase();
  const autoMode = !TIERS[qParam];
  const saveData = !!(navigator.connection && navigator.connection.saveData) ||
    !!(window.matchMedia && matchMedia("(prefers-reduced-data: reduce)").matches);
  let tierName = autoMode ? (saveData ? "lite" : "balanced") : qParam;
  let T = TIERS[tierName];
  const prOf = (t) => Math.min(window.devicePixelRatio || 1, t.pr);
  const aaOf = (t) => prOf(t) <= t.aaMaxPr;

  // QA (?herocheck=1) reads the screen canvases back every frame and compares them with a scratch canvas; all of
  // them then use the CPU rasterizer (GPU and CPU canvases antialias arcs slightly differently).
  const herocheck = /[?&]herocheck=1/.test(location.search);
  const CTX_OPTS = herocheck ? { willReadFrequently: true } : undefined;

  const deskCanvas = document.createElement("canvas");
  deskCanvas.width = DESK_W; deskCanvas.height = DESK_H;
  const deskCtx = deskCanvas.getContext("2d", CTX_OPTS);

  const phoneCanvas = document.createElement("canvas");
  phoneCanvas.width = PHONE_W; phoneCanvas.height = PHONE_H;
  const phoneCtx = phoneCanvas.getContext("2d", CTX_OPTS);

  // Offscreen scratch buffers for silky native horizontal slide transitions between Phone screens
  const canA = document.createElement("canvas");
  canA.width = PHONE_W; canA.height = PHONE_H;
  const canB = document.createElement("canvas");
  canB.width = PHONE_W; canB.height = PHONE_H;
  const phoneBufs = { canA, ctxA: canA.getContext("2d", CTX_OPTS), canB, ctxB: canB.getContext("2d", CTX_OPTS) };

  let forceDirty = true;
  const media = createMediaBank(stageEl, () => { forceDirty = true; }, { videos: T.live });

  function makeRenderer(aa) {
    const cv = document.createElement("canvas");
    cv.className = "hero-3d-canvas";
    const r = new THREE.WebGLRenderer({ canvas: cv, antialias: aa, alpha: true, powerPreference: "high-performance" });
    r.outputColorSpace = THREE.SRGBColorSpace;
    r.toneMapping = THREE.ACESFilmicToneMapping;
    r.toneMappingExposure = 1.05;
    return r;
  }
  let renderer, rendererAA = aaOf(T);
  try {
    renderer = makeRenderer(rendererAA);
  } catch (e) {
    mountFallback(stageEl, deskCanvas, phoneCanvas, phaseBtns, media);
    return;
  }
  stageEl.appendChild(renderer.domElement);
  renderer.setPixelRatio(prOf(T));

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(32, 16 / 9, 0.1, 100);

  const ambLight = new THREE.AmbientLight(0xf2f6fc, 0.72);
  const hemiLight = new THREE.HemisphereLight(0xffffff, 0xd8e0ee, 1.20);
  const keyLight = new THREE.DirectionalLight(0xffffff, 1.55);
  keyLight.position.set(-4.5, 6.5, 10.5);
  const rimLight = new THREE.DirectionalLight(0x8bb6ff, 1.10);
  rimLight.position.set(6.5, 1.5, -5.2);
  const fillLight = new THREE.DirectionalLight(0xeef4ff, 0.78);
  fillLight.position.set(5.0, 3.2, 8.2);
  scene.add(ambLight, hemiLight, keyLight, rimLight, fillLight);

  const maxAniso = Math.min(8, renderer.capabilities.getMaxAnisotropy ? renderer.capabilities.getMaxAnisotropy() : 4);
  const makeTex = (c) => {
    const tx = new THREE.CanvasTexture(c);
    tx.colorSpace = THREE.SRGBColorSpace;
    tx.anisotropy = Math.min(maxAniso, T.aniso);
    tx.generateMipmaps = true;
    tx.minFilter = THREE.LinearMipmapLinearFilter;
    tx.magFilter = THREE.LinearFilter;
    return tx;
  };
  const deskTex = makeTex(deskCanvas);
  const phoneTex = makeTex(phoneCanvas);
  const glowTexLight = makeAmbientGlowTex(false);
  const glowTexDark = makeAmbientGlowTex(true);
  const rimTex = makeRimGlowTex();
  const dotTex = makeGlowDotTex();

  const pal0 = getPalette(isDark());
  const rig = new THREE.Group();
  scene.add(rig);

  const initialGlowTex = isDark() ? glowTexDark : glowTexLight;
  const desk = buildDesktopRig(deskTex, initialGlowTex, rimTex, pal0);
  const phone = buildPhoneRig(phoneTex, initialGlowTex, rimTex, pal0);
  rig.add(desk.group, phone.group);

  // Cross-device real-time sync arc spanning the gap between Desktop & Phone
  const syncCurve = new THREE.QuadraticBezierCurve3(
    new THREE.Vector3(2.42, 0.18, -0.52),
    new THREE.Vector3(3.16, 0.44, 0.28),
    new THREE.Vector3(3.78, 0.08, 0.90),
  );
  const arcGeo = new THREE.BufferGeometry().setFromPoints(syncCurve.getPoints(36));
  const arcMat = new THREE.LineBasicMaterial({ color: 0x3b82f6, transparent: true, opacity: 0.42 });
  const syncArc = new THREE.Line(arcGeo, arcMat);
  rig.add(syncArc);

  const pulses = Array.from({ length: 5 }, () => {
    const sp = new THREE.Sprite(
      new THREE.SpriteMaterial({
        map: dotTex, color: 0x60a5fa, transparent: true, opacity: 0.85, depthWrite: false, blending: THREE.AdditiveBlending,
      })
    );
    sp.scale.setScalar(0.32);
    rig.add(sp);
    return sp;
  });

  const pose = {
    deskPos: new THREE.Vector3(-2.38, 0.40, -0.18),
    deskRot: new THREE.Euler(-0.020, 0.115, 0),
    deskScale: 1,
    phonePos: new THREE.Vector3(5.22, 0.04, 1.12),
    phoneRot: new THREE.Euler(-0.015, -0.210, 0),
    phoneScale: 1,
    camBase: new THREE.Vector3(0.08, 0.06, 15.2),
    camLook: new THREE.Vector3(0.08, 0.0, 0.15),
  };

  function resize() {
    const rect = stageEl.getBoundingClientRect();
    const w = Math.max(1, Math.round(rect.width));
    const h = Math.max(1, Math.round(rect.height));
    renderer.setPixelRatio(prOf(T));
    renderer.setSize(w, h, false);
    const aspect = w / h;
    camera.aspect = aspect;
    camera.updateProjectionMatrix();

    const vFov = (camera.fov * Math.PI) / 180;
    const tanHalf = Math.tan(vFov / 2);

    if (aspect < 1.05) {
      pose.deskPos.set(-0.78, 1.12, -0.30);
      pose.deskRot.set(-0.02, 0.08, 0);
      pose.deskScale = 0.78;
      pose.phonePos.set(2.72, -0.84, 1.45);
      pose.phoneRot.set(-0.01, -0.17, 0);
      pose.phoneScale = 0.80;
      const boxW = 10.2, boxH = 9.2;
      const dist = Math.max((boxH / 2) / tanHalf, (boxW / 2) / (tanHalf * aspect)) + 1.25;
      pose.camBase.set(0.18, 0.02, dist);
      pose.camLook.set(0.18, 0.02, 0.20);
      syncArc.visible = false;
    } else {
      pose.deskPos.set(-2.38, 0.40, -0.18);
      pose.deskRot.set(-0.020, 0.115, 0);
      pose.deskScale = 1.0;
      pose.phonePos.set(5.22, 0.04, 1.12);
      pose.phoneRot.set(-0.015, -0.210, 0);
      pose.phoneScale = 1.0;
      // Generous balanced framing so monitor & phone never clip at left/right edges even under full mouse tilt.
      const boxW = lerp(17.2, 15.6, clamp01((aspect - 1.4) / 0.9)), boxH = 8.2;
      const dist = Math.max((boxH / 2) / tanHalf, (boxW / 2) / (tanHalf * aspect)) + 1.15;
      pose.camBase.set(-0.22, 0.06, dist);
      pose.camLook.set(-0.22, -0.02, 0.15);
      syncArc.visible = true;
    }
    desk.group.scale.setScalar(pose.deskScale);
    phone.group.scale.setScalar(pose.phoneScale);
    forceRender = true;
  }

  function syncTheme() {
    const dark = isDark();
    const pal = getPalette(dark);
    const glowTex = dark ? glowTexDark : glowTexLight;

    desk.bodyMat.color.setHex(pal.deskBodyColor);
    desk.bodyMat.metalness = pal.deskMetalness;
    desk.bodyMat.roughness = pal.deskRoughness;
    desk.bodyMat.emissive.setHex(pal.deskEmissive);
    desk.bodyMat.emissiveIntensity = pal.deskEmissiveIntensity;
    desk.bodyMat.needsUpdate = true;

    desk.bezelMat.color.setHex(pal.deskBezelColor);
    desk.bezelMat.metalness = dark ? pal.deskMetalness * 0.6 : 0.18;
    desk.bezelMat.roughness = dark ? 0.26 : 0.28;
    desk.bezelMat.needsUpdate = true;

    desk.standMat.color.setHex(pal.deskStandColor);
    desk.standMat.metalness = pal.standMetalness;
    desk.standMat.roughness = pal.standRoughness;
    desk.standMat.emissive.setHex(pal.deskEmissive);
    desk.standMat.emissiveIntensity = pal.deskEmissiveIntensity * 0.85;
    desk.standMat.needsUpdate = true;

    desk.screen.material.uniforms.border.value.set(pal.deskScreenBorder);
    desk.glowMat.map = glowTex;
    desk.glowMat.opacity = pal.ambientGlowOpacityDesk;
    desk.glowMat.needsUpdate = true;

    phone.bodyMat.color.setHex(pal.phoneBodyColor);
    phone.bodyMat.metalness = pal.phoneMetalness;
    phone.bodyMat.roughness = pal.phoneRoughness;
    phone.bodyMat.emissive.setHex(pal.phoneEmissive);
    phone.bodyMat.emissiveIntensity = pal.phoneEmissiveIntensity;
    phone.bodyMat.needsUpdate = true;

    phone.bezelMat.color.setHex(pal.phoneBezelColor);
    phone.bezelMat.metalness = dark ? pal.phoneMetalness * 0.6 : 0.18;
    phone.bezelMat.roughness = dark ? 0.22 : 0.26;
    phone.bezelMat.needsUpdate = true;

    phone.btnMat.color.setHex(pal.phoneRimColor);
    phone.btnMat.metalness = pal.btnMetalness;
    phone.btnMat.roughness = pal.btnRoughness;
    phone.btnMat.needsUpdate = true;

    phone.screen.material.uniforms.border.value.set(pal.phoneScreenBorder);
    phone.glowMat.map = glowTex;
    phone.glowMat.opacity = pal.ambientGlowOpacityPhone;
    phone.glowMat.needsUpdate = true;

    if (dark) {
      ambLight.color.setHex(0x88a4cf); ambLight.intensity = 0.68;
      hemiLight.color.setHex(0x9bc0ff); hemiLight.groundColor.setHex(0x0b101b); hemiLight.intensity = 0.78;
      keyLight.color.setHex(0xf2f6ff); keyLight.intensity = 1.95;
      fillLight.color.setHex(0x9fbce8); fillLight.intensity = 0.72;
      rimLight.color.setHex(0x6ea8ff); rimLight.intensity = 2.20;
    } else {
      ambLight.color.setHex(0xe4eaf4); ambLight.intensity = 0.58;
      hemiLight.color.setHex(0xf8fbff); hemiLight.groundColor.setHex(0x9aa6ba); hemiLight.intensity = 1.05;
      keyLight.color.setHex(0xffffff); keyLight.intensity = 1.85;
      fillLight.color.setHex(0xdce6f7); fillLight.intensity = 0.82;
      rimLight.color.setHex(0xc2d8ff); rimLight.intensity = 1.45;
    }
    // "lean" lights: drop the fill and rim directional lights (two fewer per-fragment light loops on every lit
    // material) and fold their energy into the key light and the hemisphere so the overall exposure holds.
    const lean = T.lights === "lean";
    fillLight.visible = !lean;
    rimLight.visible = !lean;
    if (lean) {
      keyLight.intensity += fillLight.intensity * 0.85;
      hemiLight.intensity += rimLight.intensity * 0.12;
    }
    forceRender = true;
  }

  // Pointer parallax & raycast hover state
  const raycaster = new THREE.Raycaster();
  const ndc = new THREE.Vector2(99, 99);
  const pointer = { nx: 0, ny: 0, inside: false };
  const smooth = { yaw: 0, pitch: 0, camX: 0, camY: 0 };
  let hoveredDevice = null;
  let deskHoverPt = null;          // pointer position in desktop-canvas px (null = not over the monitor screen)
  let forcedDeskHoverPt = undefined;
  const deskHitInfo = { region: null, count: 0 };
  let forcedHoverDevice = undefined;
  // Click-to-focus: a click/tap on a device glides the camera in front of it, looking straight (perpendicular)
  // at its screen; a click/tap anywhere else restores the overview. Hover never moves the focus.
  const focus = { want: null, active: null, k: 0 };
  const _fc = new THREE.Vector3(), _fn = new THREE.Vector3(), _fq = new THREE.Quaternion();
  const _fs = new THREE.Vector3(), _camB = new THREE.Vector3(), _lookB = new THREE.Vector3();
  const _camT = new THREE.Vector3(), _lookC = new THREE.Vector3();
  const _tapNdc = new THREE.Vector2();

  // Only fine pointers (mouse/pen) drive the parallax tilt and the painted web-UI hover; touch would make the
  // camera chase the finger while the page scrolls.
  const isFinePointer = (e) => e.pointerType === "mouse" || e.pointerType === "pen";
  function onPointerMove(e) {
    if (!isFinePointer(e)) return;
    const rect = stageEl.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const x = (e.clientX - rect.left) / rect.width;
    const y = (e.clientY - rect.top) / rect.height;
    pointer.nx = (x - 0.5) * 2;
    pointer.ny = (y - 0.5) * 2;
    pointer.inside = true;
    forcedHoverDevice = undefined;
    ndc.set(pointer.nx, -pointer.ny);
    pointerMoved = true;
  }
  function onPointerLeave(e) {
    if (e && !isFinePointer(e)) return;
    pointer.inside = false;
    pointer.nx = 0;
    pointer.ny = 0;
    hoveredDevice = null;
    forcedHoverDevice = undefined;
    if (deskHoverPt) forceDirty = true;
    deskHoverPt = null;
    stageEl.style.cursor = "";
    ndc.set(99, 99);
    forceRender = true;
  }
  stageEl.addEventListener("pointermove", onPointerMove, { passive: true });
  stageEl.addEventListener("pointerleave", onPointerLeave, { passive: true });

  function deviceAt(clientX, clientY) {
    const rect = stageEl.getBoundingClientRect();
    if (!rect.width || !rect.height) return null;
    _tapNdc.set(((clientX - rect.left) / rect.width) * 2 - 1, -(((clientY - rect.top) / rect.height) * 2 - 1));
    raycaster.setFromCamera(_tapNdc, camera);
    const hits = raycaster.intersectObjects(rayTargets, false);
    return hits.length ? hits[0].object.userData.device : null;
  }
  function setFocus(device) {
    if (focus.want === device) return;
    focus.want = device;
    stageEl.dataset.focus = device || "";
  }

  // A tap is a pointerdown/up pair that barely moved; a touch that turns into a scroll gets pointercancel
  // (touch-action: pan-y) or moves past the slop, so scrolling over the hero never changes the focus.
  const TAP_SLOP = 10, TAP_MS = 700;
  let tapStart = null;
  document.addEventListener("pointerdown", (e) => {
    if (e.button > 0) { tapStart = null; return; }
    tapStart = { id: e.pointerId, x: e.clientX, y: e.clientY, t: performance.now() };
  }, { passive: true, capture: true });
  document.addEventListener("pointercancel", () => { tapStart = null; }, { passive: true, capture: true });
  document.addEventListener("pointermove", (e) => {
    if (tapStart && e.pointerId === tapStart.id &&
        Math.hypot(e.clientX - tapStart.x, e.clientY - tapStart.y) > TAP_SLOP) tapStart = null;
  }, { passive: true, capture: true });
  document.addEventListener("pointerup", (e) => {
    const s = tapStart;
    tapStart = null;
    if (!s || e.pointerId !== s.id) return;
    if (Math.hypot(e.clientX - s.x, e.clientY - s.y) > TAP_SLOP || performance.now() - s.t > TAP_MS) return;
    // The phase pills steer what the devices show, so they keep the current focus.
    if (e.target instanceof Element && e.target.closest(".hero-phase-btn")) return;
    const onStage = e.target instanceof Node && stageEl.contains(e.target);
    setFocus(onStage ? deviceAt(e.clientX, e.clientY) : null);
  }, { passive: true, capture: true });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") setFocus(null); });

  // Start right in Phase 01 with live video playing and crisp greybox/final wipe visible
  let simTime = 1.8;
  let timeHeld = false;            // QA: setTime(sec, { hold: true }) freezes the clock (loop keeps running)
  let lastTick = performance.now();
  let lastRenderWall = performance.now();
  let lastPaintWall = 0;
  let lastRenderAt = 0;
  let visible = true;
  let forceRender = true;
  let pointerMoved = false;
  let settling = true;

  // ---- Screens: cached static layer + time layer (v11) ----
  // A full paint runs the painters once and records the time-varying parts (timeOp/postOp, see "Time layer").
  // While the screen's signature (everything the painters read except the clock) is unchanged, a frame only
  // replays those parts onto the cached pixels (exactly what the full paint would produce, checked by
  // ?herocheck=1) and uploads them as small "patch" textures that the screen shader lays over the big texture.
  // The big texture and its mipmaps are uploaded only after a full paint.
  const q3 = (v) => (typeof v === "number" ? Math.round(v * 1000) : v);
  // An image can become drawable a frame before its load event fires; readiness is part of the picture.
  const sigImgs = [media.imgApproach, media.imgWipe, media.imgApproachGrey, media.imgEngine, ...Object.values(media.feedImgs)];
  // (Video readiness is not included: videos are drawn only inside the player, a time op replayed every frame.)
  const mediaReady = () => sigImgs.map((im) => (isDrawable(im) ? 1 : 0)).join("");
  // Timeline fields each painter reads (paintDesktop reads only these six; see computeTimeline).
  const DESK_KEYS = ["deskSyncAcceptK", "deskSyncChatK", "deskSyncReplyK", "pendingCount", "phase", "syncPulseDir"];
  const sigKeys = (which, st) => (which === "desk" ? DESK_KEYS : Object.keys(st).filter((k) => k !== "raw" && k !== "ct"));
  function frameSig(which, st) {
    const parts = [isDark() ? "d" : "l", root.lang, mediaReady()];
    for (const k of sigKeys(which, st)) parts.push(q3(st[k]));
    // paintPhone picks its cross-slide branch from raw/ct; the branch itself is part of the picture.
    if (which === "phone") parts.push(st.inFeed && st.raw >= 3.55 ? 1 : 0, st.ct >= 5.82 && st.ct <= 6.22 ? 1 : 0, st.ct >= 7.78 && st.ct <= 8.18 ? 1 : 0,
      st.ct >= 11.80 && st.ct <= 12.20 ? 1 : 0, st.ct >= 17.68 ? 1 : 0);
    // the hovered web-UI region (not the exact pointer position) is part of the desktop picture
    else { const h = deskHitInfo.region; parts.push(h ? `${h.x},${h.y},${h.w},${h.h}` : "-"); }
    return parts.join(",");
  }
  const mkPatch = () => ({ c: null, ctx: null, tex: null, w: 0, h: 0 });
  const screens = {
    desk: { name: "desk", W: DESK_W, H: DESK_H, canvas: deskCanvas, ctx: deskCtx, tex: deskTex, mesh: desk.screen, ops: [], posts: [], pool: [], partialOk: false, sig: "", patches: [mkPatch(), mkPatch()] },
    phone: { name: "phone", W: PHONE_W, H: PHONE_H, canvas: phoneCanvas, ctx: phoneCtx, tex: phoneTex, mesh: phone.screen, ops: [], posts: [], pool: [], partialOk: false, sig: "", patches: [mkPatch(), mkPatch()] },
  };
  const upStats = { full: 0, partial: 0, skipped: 0, bytes: 0 };
  const perf = { renders: 0, paintFull: 0, paintPartial: 0, paintMs: 0, frameMs: 0, t0: performance.now() };

  function paintFull(s, st, ctx = s.ctx, record = true, hoverPt = deskHoverPt) {
    const sx = ctx.canvas.width / s.W, sy = ctx.canvas.height / s.H;
    ctx.setTransform(sx, 0, 0, sy, 0, 0);
    if (record) { timeOps = []; postOps = []; underPool = s.pool; }
    try {
      if (s.name === "desk") paintDesktop(ctx, s.W, s.H, simTime, st, hoverPt, media, record ? deskHitInfo : null);
      else {
        const bufs = record ? phoneBufs : qaBufs;
        bufs.ctxA.setTransform(sx, 0, 0, sy, 0, 0);
        bufs.ctxB.setTransform(sx, 0, 0, sy, 0, 0);
        paintPhone(ctx, s.W, s.H, simTime, st, 0, media, bufs);
      }
    } finally {
      if (record) { s.ops = timeOps; s.posts = postOps; }
      timeOps = null; postOps = null; underPool = null;
      ctx.setTransform(1, 0, 0, 1, 0, 0);
    }
    if (!record) return;
    const disjoint = s.ops.every((a, i) => s.ops.every((b, j) => j <= i || a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y));
    s.partialOk = disjoint && s.ops.every((o) => o.ok && o.ctx === ctx);
  }
  function replay(s) {
    const ctx = s.ctx;
    for (const o of s.ops) {
      ctx.save();
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.beginPath(); ctx.rect(o.x, o.y, o.w, o.h); ctx.clip();
      ctx.globalAlpha = 1; ctx.globalCompositeOperation = "source-over";
      ctx.clearRect(o.x, o.y, o.w, o.h);
      ctx.drawImage(o.under, o.x, o.y);
      putState(ctx, o.state); ctx.setTransform(o.m);
      o.draw(ctx, simTime);
      for (let i = o.mark; i < s.posts.length; i++) {
        const p = s.posts[i];
        putState(ctx, p.state); ctx.setTransform(p.m);
        p.draw(ctx);
      }
      ctx.restore();
    }
  }
  const HIDDEN_RECT = [2, 2, 3, 3];
  function hidePatches(s) { const u = s.mesh.material.uniforms; u.patchRect0.value.set(...HIDDEN_RECT); u.patchRect1.value.set(...HIDDEN_RECT); }
  function uploadPatches(s) {
    const u = s.mesh.material.uniforms, W = s.canvas.width, H = s.canvas.height;
    let rects = s.ops.map((o) => [o.x, o.y, o.x + o.w, o.y + o.h]);
    if (rects.length > 2) rects = [rects[0], rects.slice(1).reduce((a, b) => [Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.max(a[2], b[2]), Math.max(a[3], b[3])])];
    rects.forEach((r, i) => {
      // static margin + edges snapped to 8 texels (in GL/flipY space) so the patch's mip levels 0..3 line up
      // with the big texture's; the margin pixels equal the big texture's, so the seam is invisible.
      const M = 4;
      const x0 = Math.max(0, Math.floor((r[0] - M) / 8) * 8), x1 = Math.min(W, Math.ceil((r[2] + M) / 8) * 8);
      const g0 = Math.max(0, Math.floor((H - r[3] - M) / 8) * 8), g1 = Math.min(H, Math.ceil((H - r[1] + M) / 8) * 8);
      const y0 = H - g1, pw = x1 - x0, ph = g1 - g0;
      const P = s.patches[i];
      if (!P.c || P.w !== pw || P.h !== ph) {
        if (P.tex) P.tex.dispose();
        P.c = document.createElement("canvas"); P.c.width = pw; P.c.height = ph;
        P.ctx = P.c.getContext("2d"); P.tex = makeTex(P.c); P.w = pw; P.h = ph;
        u["patch" + i].value = P.tex;
      }
      P.ctx.clearRect(0, 0, pw, ph);
      P.ctx.drawImage(s.canvas, x0, y0, pw, ph, 0, 0, pw, ph);
      P.tex.needsUpdate = true;
      u["patchRect" + i].value.set(x0 / W, g0 / H, x1 / W, g1 / H);
      upStats.bytes += pw * ph * 4;
    });
    if (rects.length < 2) u.patchRect1.value.set(...HIDDEN_RECT);
    if (rects.length < 1) u.patchRect0.value.set(...HIDDEN_RECT);
  }
  function setCanvasScale(k) {
    for (const s of Object.values(screens)) {
      const w = Math.round(s.W * k), h = Math.round(s.H * k);
      if (s.canvas.width === w && s.canvas.height === h) continue;
      s.canvas.width = w; s.canvas.height = h;
      s.ops = []; s.posts = []; s.pool = []; s.partialOk = false; s.sig = "";
      s.tex.dispose();
      s.tex.needsUpdate = true;
      hidePatches(s);
      if (s.name === "phone") { canA.width = canB.width = w; canA.height = canB.height = h; }
    }
    for (const s of Object.values(screens)) {
      s.tex.anisotropy = Math.min(maxAniso, T.aniso);
      for (const P of s.patches) if (P.tex) { P.tex.anisotropy = s.tex.anisotropy; }
    }
  }

  // QA (?herocheck=1): after every replayed (partial) frame, read the canvas back, run the full painters into the
  // same canvas and compare every pixel: the cached-static + time-layer path must equal a full repaint exactly.
  // (Same canvas on purpose: a different canvas may rasterize arcs a hair differently, which is not our concern.)
  const ref = { bad: 0, checked: 0, boxes: [], why: {} };
  const qaBufs = herocheck ? { canA: document.createElement("canvas"), canB: document.createElement("canvas") } : null;
  if (qaBufs) { qaBufs.ctxA = qaBufs.canA.getContext("2d", CTX_OPTS); qaBufs.ctxB = qaBufs.canB.getContext("2d", CTX_OPTS); }
  function verify(s, st) {
    const W = s.canvas.width, H = s.canvas.height;
    if (qaBufs) { qaBufs.canA.width = qaBufs.canB.width = phoneBufs.canA.width; qaBufs.canA.height = qaBufs.canB.height = phoneBufs.canA.height; }
    const a = s.ctx.getImageData(0, 0, W, H).data;
    paintFull(s, st, s.ctx, false, deskHoverPt);
    const b = s.ctx.getImageData(0, 0, W, H).data;
    let box = null, n = 0;
    for (let i = 0; i < a.length; i += 4) {
      if (a[i] !== b[i] || a[i + 1] !== b[i + 1] || a[i + 2] !== b[i + 2] || a[i + 3] !== b[i + 3]) {
        n++;
        const x = (i >> 2) % W, y = ((i >> 2) / W) | 0;
        box = box ? [Math.min(box[0], x), Math.min(box[1], y), Math.max(box[2], x), Math.max(box[3], y)] : [x, y, x, y];
      }
    }
    ref.bad += n; ref.checked++;
    if (box && ref.boxes.length < 40) ref.boxes.push({ name: s.name, t: +simTime.toFixed(2), n, box });
  }

  function paintScreens(st) {
    const t0 = performance.now();
    for (const s of Object.values(screens)) {
      const sig = frameSig(s.name, st);
      const full = forceDirty || sig !== s.sig || !s.partialOk;
      if (herocheck && full && s.sig) {
        const keys = ["theme", "lang", "media", ...sigKeys(s.name, st), ...(s.name === "phone" ? ["w0", "w1", "w2", "w3", "w4"] : ["hover"])];
        const A = s.sig.split(","), B = sig.split(",");
        keys.forEach((k, i) => { if (A[i] !== B[i]) ref.why[s.name + "." + k] = (ref.why[s.name + "." + k] || 0) + 1; });
        if (forceDirty) ref.why[s.name + ".forceDirty"] = (ref.why[s.name + ".forceDirty"] || 0) + 1;
        else if (!s.partialOk && sig === s.sig) ref.why[s.name + ".notReplayable"] = (ref.why[s.name + ".notReplayable"] || 0) + 1;
      }
      s.sig = sig;
      if (full) {
        paintFull(s, st);
        // after a full paint frameSig's hover part may change (hits re-collected); keep the fresh one
        s.sig = frameSig(s.name, st);
        s.tex.needsUpdate = true;
        hidePatches(s);
        upStats.full++; upStats.bytes += s.canvas.width * s.canvas.height * 4;
        perf.paintFull++;
      } else if (s.ops.length) {
        replay(s);
        uploadPatches(s);
        upStats.partial++;
        perf.paintPartial++;
        if (herocheck) verify(s, st);
      } else {
        upStats.skipped++;
      }
    }
    forceDirty = false;
    perf.paintMs += performance.now() - t0;
  }

  let activePhaseIdx = -1;
  let lastPhoneScreen = "detail";

  const PHASE_STARTS = [0.0, FEED + 1.6, FEED + 6.4, FEED + 12.6];
  phaseBtns.forEach((btn, i) => {
    btn.addEventListener("click", () => {
      simTime = PHASE_STARTS[i] ?? 0;
      forceDirty = true;
      renderFrame(performance.now(), true);
    });
  });

  new MutationObserver(() => {
    syncTheme();
    forceDirty = true;
    renderFrame(performance.now(), true);
  }).observe(root, { attributes: true, attributeFilter: ["lang", "data-theme"] });

  if ("IntersectionObserver" in window) {
    new IntersectionObserver((entries) => {
      visible = entries[0].isIntersecting;
      if (visible) { lastTick = performance.now(); forceRender = true; }
      else pauseVideos();
    }, { threshold: 0.05 }).observe(stageEl);
  }
  // Nothing on screen shows the videos while the hero is scrolled away or the tab is hidden, so stop
  // decoding them; syncVideos() resumes both (and re-aligns them) on the next rendered frame.
  function pauseVideos() { [media.vidFinal, media.vidGrey].forEach((v) => { if (!v.paused) v.pause(); }); }
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) pauseVideos(); else { lastTick = performance.now(); forceRender = true; }
  });

  function updatePhasePills(phaseIdx) {
    if (phaseIdx === activePhaseIdx) return;
    activePhaseIdx = phaseIdx;
    phaseBtns.forEach((b, i) => b.setAttribute("aria-pressed", String(i === phaseIdx)));
  }

  const rayTargets = [phone.screen, phone.body, desk.screen, desk.body];

  function focusMoving() {
    if (focus.want !== focus.active) return true;
    const target = focus.active ? 1 : 0;
    return Math.abs(focus.k - target) > 0.0015;
  }

  function renderFrame(now, immediate = false) {
    const f0 = performance.now();
    const dt = Math.min(0.1, Math.max(0, (now - lastRenderWall) / 1000));
    lastRenderWall = now;
    lastRenderAt = now;
    const live = T.live;
    const usePointer = pointer.inside && live;

    if (live) media.syncVideos();

    let nextDeskPt = null;
    if (forcedHoverDevice !== undefined) {
      hoveredDevice = forcedHoverDevice;
    } else if (pointer.inside) {
      raycaster.setFromCamera(ndc, camera);
      const hits = raycaster.intersectObjects(rayTargets, false);
      hoveredDevice = hits.length ? hits[0].object.userData.device : null;
      if (live && hits.length && hits[0].object === desk.screen && hits[0].uv) {
        nextDeskPt = { x: hits[0].uv.x * DESK_W, y: (1 - hits[0].uv.y) * DESK_H };
      }
    } else {
      hoveredDevice = null;
    }
    if (forcedDeskHoverPt !== undefined) nextDeskPt = forcedDeskHoverPt;
    deskHoverPt = nextDeskPt;
    // The painted hover state depends only on which web-UI region is under the pointer; regions are collected
    // by the last full desktop paint, so a pointer move inside one region costs no repaint.
    const nextRegion = pickDeskHover(deskHitInfo.all, deskHoverPt, DESK_W, DESK_H);
    if (nextRegion !== deskHitInfo.region) { deskHitInfo.region = nextRegion; }

    let fTarget;
    if (focus.want !== focus.active) { fTarget = 0; if (focus.k < 0.03) { focus.active = focus.want; } }
    else fTarget = focus.active ? 1 : 0;
    focus.k = immediate ? fTarget : lerp(focus.k, fTarget, 1 - Math.exp(-dt * 4.2));
    const fE = focus.active ? easeInOut(clamp01(focus.k)) : 0;

    const k = immediate ? 1 : 1 - Math.exp(-dt * 7.5);
    const tilt = 1 - fE; // parallax tilt fades out while zoomed into a device
    const targetYaw = (usePointer ? pointer.nx * 0.125 : Math.sin(simTime * 0.42) * 0.020) * tilt;
    const targetPitch = (usePointer ? pointer.ny * 0.068 : Math.cos(simTime * 0.35) * 0.011) * tilt;
    const targetCamX = usePointer ? pointer.nx * 0.36 * tilt : 0, targetCamY = usePointer ? -pointer.ny * 0.18 * tilt : 0;
    smooth.yaw = lerp(smooth.yaw, targetYaw, k);
    smooth.pitch = lerp(smooth.pitch, targetPitch, k);
    smooth.camX = lerp(smooth.camX, targetCamX, k);
    smooth.camY = lerp(smooth.camY, targetCamY, k);
    // (the idle drift keeps yaw/pitch ~1e-3 behind their moving targets; that is not "settling")
    settling = Math.abs(smooth.yaw - targetYaw) > 3e-3 || Math.abs(smooth.pitch - targetPitch) > 3e-3 ||
      Math.abs(smooth.camX - targetCamX) > 3e-3 || Math.abs(smooth.camY - targetCamY) > 3e-3;

    rig.rotation.y = smooth.yaw;
    rig.rotation.x = smooth.pitch;
    _camB.set(pose.camBase.x + smooth.camX, pose.camBase.y + smooth.camY, pose.camBase.z);
    _lookB.copy(pose.camLook);
    camera.position.copy(_camB);
    camera.lookAt(_lookB);

    const floatP = reduceMotion() ? 0 : Math.sin(simTime * 1.15) * 0.065;
    // Devices themselves never react to hover (no lift / tilt / glow); only the parallax rig tilt above.
    desk.group.position.set(pose.deskPos.x, pose.deskPos.y, pose.deskPos.z);
    desk.group.rotation.set(pose.deskRot.x, pose.deskRot.y, 0);
    desk.screen.material.uniforms.glowK.value = 0;

    phone.group.position.set(pose.phonePos.x, pose.phonePos.y + floatP, pose.phonePos.z);
    phone.group.rotation.set(pose.phoneRot.x, pose.phoneRot.y, 0);
    phone.screen.material.uniforms.glowK.value = 0;

    if (fE > 0.0005) {
      const scr = focus.active === "phone" ? phone.screen : desk.screen;
      rig.updateMatrixWorld(true);
      scr.getWorldPosition(_fc);
      scr.getWorldQuaternion(_fq);
      scr.getWorldScale(_fs);
      _fn.set(0, 0, 1).applyQuaternion(_fq).normalize();
      const [sw0, sh0] = scr.userData.size;
      const sw = sw0 * _fs.x, sh = sh0 * _fs.y;
      const tanHalf = Math.tan((camera.fov * Math.PI) / 360);
      const fill = focus.active === "phone" ? 0.86 : 0.9;
      const dist = Math.max((sh / 2) / (tanHalf * fill), (sw / 2) / (tanHalf * camera.aspect * fill));
      _camT.copy(_fc).addScaledVector(_fn, dist);
      camera.position.lerpVectors(_camB, _camT, fE);
      _lookC.lerpVectors(_lookB, _fc, fE);
      camera.lookAt(_lookC);
    }

    const st = computeTimeline(simTime);
    lastPhoneScreen = st.phoneScreen;
    updatePhasePills(st.pill);

    const burst = st.syncPulseDir !== 0 ? 1 : 0;
    const darkNow = isDark();
    arcMat.opacity = darkNow ? (0.34 + 0.44 * burst) : (0.36 + 0.44 * burst);
    arcMat.color.setHex(burst ? (darkNow ? 0x10b981 : 0x059669) : (darkNow ? 0x3b82f6 : 0x2563eb));
    pulses.forEach((sp, i) => {
      if (!syncArc.visible || i >= T.pulses) { sp.visible = false; return; }
      sp.visible = true;
      const desiredBlend = darkNow ? THREE.AdditiveBlending : THREE.NormalBlending;
      if (sp.material.blending !== desiredBlend) {
        sp.material.blending = desiredBlend;
        sp.material.needsUpdate = true;
      }
      const speed = burst ? 0.78 : 0.32;
      // fewer pulses (fast tier): two, spread half an arc apart
      const raw = ((simTime * speed + i * (T.pulses >= 5 ? 0.21 : 0.5)) % 1 + 1) % 1;
      const u = st.syncPulseDir < 0 ? 1 - raw : raw;
      syncCurve.getPoint(u, sp.position);
      sp.material.color.setHex(burst ? (darkNow ? 0x34d399 : 0x10b981) : (darkNow ? 0x60a5fa : 0x3b82f6));
      sp.material.opacity = (0.42 + 0.56 * burst) * Math.sin(Math.PI * raw);
      sp.scale.setScalar(burst ? 0.36 : 0.26);
    });

    // Screens repaint at the tier's cadence (lite: only when something forced it)
    const paintInterval = T.screenFps ? 1000 / T.screenFps : Infinity;
    if (forceDirty || (live && now - lastPaintWall >= paintInterval - 4)) {
      lastPaintWall = (!isFinite(paintInterval) || now - lastPaintWall > paintInterval * 2) ? now : lastPaintWall + paintInterval;
      paintScreens(st);
    }

    const wantCursor = deskHitInfo.region || hoveredDevice ? "pointer" : "";
    if (stageEl.style.cursor !== wantCursor) stageEl.style.cursor = wantCursor;

    renderer.render(scene, camera);
    forceRender = false;
    perf.renders++;
    perf.frameMs += performance.now() - f0;
  }

  // ---- Tier switching ----
  function recreateRenderer(aa) {
    let next;
    try { next = makeRenderer(aa); } catch (e) { return; }
    const old = renderer;
    old.domElement.replaceWith(next.domElement);
    renderer = next;
    rendererAA = aa;
    old.dispose();
    try { old.forceContextLoss(); } catch (_) {}
    for (const s of Object.values(screens)) { s.tex.needsUpdate = true; for (const P of s.patches) if (P.tex) P.tex.needsUpdate = true; }
  }
  function applyTier(name, why = "") {
    if (!TIERS[name] || name === tierName) return;
    const wasLive = T.live;
    tierName = name; T = TIERS[name];
    stageEl.dataset.tier = name;
    if (aaOf(T) !== rendererAA) recreateRenderer(aaOf(T));
    setCanvasScale(T.canvas);
    syncTheme();
    resize();
    if (!T.live) media.hold(true);
    else if (!wasLive) media.hold(false);
    forceDirty = true;
    auto.log.push({ t: +((performance.now() - auto.t0) / 1000).toFixed(1), tier: name, why });
    auto.resetWindow(performance.now());
    renderFrame(performance.now(), true);
  }

  // ---- Auto tier (?q=auto, the default) ----
  // Samples the interval between animation frames (what the visitor feels: main thread + GPU keeping up with
  // vsync) in ~2 s windows, skipping the first 0.6 s after start / a switch (shader compiles, first uploads).
  //   p90 > 20 ms  -> one tier down (fast -> lite only if p90 > 50 ms: below that fast is still better than a poster)
  //   p90 < 17.5 ms and renderFrame p90 < 4 ms, never stepped down -> one step up (balanced -> high), at most once
  // After a step down it never steps up again, so it cannot oscillate; a settled tier only steps down again after
  // three consecutive windows with p90 > 28 ms (a sustained change, e.g. the machine got busy).
  const auto = {
    t0: performance.now(), log: [], deltas: [], work: [], winStart: 0, warmUntil: 0, downs: 0, ups: 0, settled: false, bad: 0, lastP90: 0,
    resetWindow(now) { this.deltas.length = 0; this.work.length = 0; this.winStart = now; this.warmUntil = now + 600; },
  };
  auto.resetWindow(performance.now());
  const p90 = (a) => { if (!a.length) return 0; const s = a.slice().sort((x, y) => x - y); return s[Math.min(s.length - 1, Math.floor(s.length * 0.9))]; };
  function autoStep(now) {
    if (!autoMode || !T.live) return;
    if (now - auto.winStart < 2000 || auto.deltas.length < 8) return;
    const pd = p90(auto.deltas), pw = p90(auto.work);
    auto.lastP90 = pd;
    const i = TIER_ORDER.indexOf(tierName);
    auto.resetWindow(now);
    auto.warmUntil = now; // a window boundary without a switch needs no warm-up
    if (!auto.settled) {
      if (pd > 20 && (tierName !== "fast" || pd > 50)) { auto.downs++; applyTier(TIER_ORDER[i + 1], `p90 ${pd.toFixed(1)} ms`); return; }
      if (pd > 20) { auto.settled = true; auto.log.push({ t: +((now - auto.t0) / 1000).toFixed(1), tier: tierName, why: `settled (p90 ${pd.toFixed(1)} ms; lite needs > 50)` }); return; }
      if (pd < 17.5 && pw < 4 && !auto.downs && !auto.ups && i > 0) { auto.ups++; applyTier(TIER_ORDER[i - 1], `p90 ${pd.toFixed(1)} ms, work ${pw.toFixed(1)} ms`); return; }
      auto.settled = true;
      auto.log.push({ t: +((now - auto.t0) / 1000).toFixed(1), tier: tierName, why: `settled (p90 ${pd.toFixed(1)} ms)` });
      return;
    }
    auto.bad = pd > 28 ? auto.bad + 1 : 0;
    if (auto.bad >= 3 && tierName !== "fast") { auto.bad = 0; auto.downs++; applyTier(TIER_ORDER[i + 1], `sustained p90 ${pd.toFixed(1)} ms`); }
  }

  // ---- ?fps=1 overlay ----
  let overlay = null;
  const ov = { frames: 0, renders: 0, work: 0, t: performance.now(), deltas: [] };
  if (/[?&]fps=1/.test(location.search)) {
    overlay = document.createElement("div");
    overlay.className = "hero-fps-overlay";
    overlay.setAttribute("aria-hidden", "true");
    overlay.style.cssText = "position:absolute;left:8px;top:8px;z-index:5;pointer-events:none;font:600 11px/1.35 ui-monospace,SFMono-Regular,Menlo,monospace;" +
      "color:#e2e8f0;background:rgba(15,23,42,0.78);padding:6px 8px;border-radius:8px;white-space:pre;";
    stageEl.appendChild(overlay);
  }
  function updateOverlay(now) {
    if (!overlay || now - ov.t < 500) return;
    const secs = (now - ov.t) / 1000;
    const pr = renderer.getPixelRatio(), size = renderer.getDrawingBufferSize(new THREE.Vector2());
    overlay.textContent =
      `q=${autoMode ? "auto → " : ""}${tierName}  ${Math.round(ov.frames / secs)} fps (rAF)  ${Math.round(ov.renders / secs)} renders/s\n` +
      `frame p90 ${p90(ov.deltas).toFixed(1)} ms  work ${(ov.work / Math.max(1, ov.renders)).toFixed(1)} ms/render\n` +
      `${size.x}×${size.y} @${pr}x ${rendererAA ? "MSAA" : "no-AA"}  screen ${deskCanvas.width}×${deskCanvas.height} @${T.screenFps || 0}fps`;
    ov.frames = 0; ov.renders = 0; ov.work = 0; ov.deltas.length = 0; ov.t = now;
  }

  // ---- Main loop: render only when something changed ----
  // While the pointer is over the stage, the focus glide runs or the camera is still settling, the scene renders
  // at the tier's camera rate. Otherwise the only motion is the slow idle drift, the phone float, the sync pulses
  // and the screens, so it renders together with the screen repaints (30/24/20 fps). lite renders on input only.
  let lastRafNow = 0;
  function loop(now) {
    requestAnimationFrame(loop);
    const rafDelta = lastRafNow ? now - lastRafNow : 0;
    lastRafNow = now;
    if (!visible || document.hidden) { lastTick = now; return; }
    const dt = Math.min(0.05, Math.max(0, (now - lastTick) / 1000));
    lastTick = now;
    if (T.live && !timeHeld && !reduceMotion()) simTime = (simTime + dt) % CYCLE;

    const busy = (T.live && pointerMoved) || focusMoving() || settling;
    pointerMoved = false;
    const renderInterval = 1000 / T.renderFps;
    const paintInterval = T.screenFps ? 1000 / T.screenFps : Infinity;
    const due = forceRender || forceDirty ||
      (busy ? now - lastRenderAt >= renderInterval - 4 : (T.live && now - lastPaintWall >= paintInterval - 4));
    let w = 0;
    if (due) { const w0 = performance.now(); renderFrame(now, false); w = performance.now() - w0; ov.renders++; ov.work += w; }
    ov.frames++;
    if (rafDelta) {
      ov.deltas.push(rafDelta);
      if (now >= auto.warmUntil) { auto.deltas.push(rafDelta); if (due) auto.work.push(w); }
    }
    autoStep(now);
    updateOverlay(now);
  }

  // first paint/render
  stageEl.dataset.tier = tierName;
  setCanvasScale(T.canvas);
  syncTheme();
  resize();
  window.addEventListener("resize", resize);
  if (!T.live) media.hold(true);
  if (reduceMotion()) simTime = 2.4;
  if (!T.live) simTime = 2.4;
  renderFrame(performance.now(), true);
  requestAnimationFrame(loop);

  window.__arkHeroStage = {
    setTime(sec, opts = {}) {
      simTime = ((sec % CYCLE) + CYCLE) % CYCLE;
      timeHeld = !!opts.hold;
      forceDirty = true;
      renderFrame(performance.now(), true);
    },
    setPointer(nx, ny, device = null) {
      pointer.inside = nx !== 0 || ny !== 0 || device !== null;
      pointer.nx = nx;
      pointer.ny = ny;
      ndc.set(nx, -ny);
      forcedHoverDevice = device !== null ? device : (pointer.inside ? undefined : null);
      hoveredDevice = device;
      smooth.yaw = pointer.nx * 0.125;
      smooth.pitch = pointer.ny * 0.068;
      smooth.camX = pointer.nx * 0.36;
      smooth.camY = -pointer.ny * 0.18;
      forceDirty = true;
      renderFrame(performance.now(), true);
    },
    // QA: force a desktop-canvas hover point (canvas px); null clears, no args releases to the real pointer.
    setDeskHover(x, y) {
      forcedDeskHoverPt = x === undefined ? undefined : (x === null ? null : { x, y });
      forceDirty = true;
      renderFrame(performance.now(), true);
    },
    // QA: project a desktop-canvas point (px) to viewport client coords, for real-mouse hover tests.
    projectDeskPoint(x, y) {
      scene.updateMatrixWorld(true);
      const v = new THREE.Vector3((x / DESK_W - 0.5) * desk.w, (0.5 - y / DESK_H) * desk.h, 0);
      desk.screen.localToWorld(v);
      v.project(camera);
      const r = stageEl.getBoundingClientRect();
      return { x: r.left + (v.x * 0.5 + 0.5) * r.width, y: r.top + (-v.y * 0.5 + 0.5) * r.height };
    },
    // QA: focus a device ("phone" | "desktop") or restore the overview (null), same path as a click.
    setFocus(device = null) {
      setFocus(device);
    },
    // QA: viewport client coords of a device screen's centre ("phone" | "desktop").
    projectDevice(device) {
      scene.updateMatrixWorld(true);
      const v = new THREE.Vector3();
      (device === "phone" ? phone.screen : desk.screen).getWorldPosition(v);
      v.project(camera);
      const r = stageEl.getBoundingClientRect();
      return { x: r.left + (v.x * 0.5 + 0.5) * r.width, y: r.top + (-v.y * 0.5 + 0.5) * r.height, onStage: Math.abs(v.x) < 1 && Math.abs(v.y) < 1 };
    },
    // QA: PNG data URLs of the painted desktop / phone screen textures.
    snapshotScreens() {
      return { desk: deskCanvas.toDataURL("image/png"), phone: phoneCanvas.toDataURL("image/png") };
    },
    // QA: texture upload counters and the ?herocheck=1 verification result.
    getUploadStats() {
      return { ...upStats, mb: +(upStats.bytes / 1048576).toFixed(1), checkFrames: ref.checked, checkBadPixels: ref.bad, badBoxes: ref.boxes, fullBecause: ref.why };
    },
    // QA/perf: tier, auto decisions and per-frame cost counters since the last resetPerf().
    getTier() {
      return { tier: tierName, auto: autoMode, settled: auto.settled, lastP90: +auto.lastP90.toFixed(1), log: auto.log.slice(), pixelRatio: renderer.getPixelRatio(), msaa: rendererAA, canvas: [deskCanvas.width, deskCanvas.height, phoneCanvas.width, phoneCanvas.height] };
    },
    setTier(name) { applyTier(name, "manual"); },
    getPerf() {
      const secs = (performance.now() - perf.t0) / 1000;
      const size = renderer.getDrawingBufferSize(new THREE.Vector2());
      const info = renderer.info.render;
      return {
        secs: +secs.toFixed(2), renders: perf.renders, rendersPerSec: +(perf.renders / secs).toFixed(1),
        paintFull: perf.paintFull, paintPartial: perf.paintPartial, paintMs: +perf.paintMs.toFixed(1),
        frameMs: +perf.frameMs.toFixed(1), frameMsPerRender: +(perf.frameMs / Math.max(1, perf.renders)).toFixed(2),
        uploadMB: +(upStats.bytes / 1048576).toFixed(1), drawCalls: info.calls, triangles: info.triangles,
        pixels: size.x * size.y, buffer: [size.x, size.y], msaa: rendererAA, tier: tierName,
      };
    },
    resetPerf() {
      perf.renders = 0; perf.paintFull = 0; perf.paintPartial = 0; perf.paintMs = 0; perf.frameMs = 0; perf.t0 = performance.now();
      upStats.full = upStats.partial = upStats.skipped = upStats.bytes = 0;
    },
    getCamera() {
      return {
        x: +camera.position.x.toFixed(3), y: +camera.position.y.toFixed(3), z: +camera.position.z.toFixed(3),
        focus: focus.active, want: focus.want, k: +focus.k.toFixed(3),
      };
    },
    getDeskHover() {
      return { pt: deskHoverPt, region: deskHitInfo.region, regions: deskHitInfo.count, cursor: stageEl.style.cursor };
    },
    listDeskRegions() {
      return (deskHitInfo.all || []).map((h) => ({ x: Math.round(h.x), y: Math.round(h.y), w: Math.round(h.w), h: Math.round(h.h), solid: h.solid }));
    },
    getState() {
      return {
        simTime,
        phase: activePhaseIdx,
        phoneScreen: lastPhoneScreen,
        hoveredDevice,
        focus: { active: focus.active, k: focus.k },
        yaw: smooth.yaw,
        pitch: smooth.pitch,
        webgl: true,
        tier: tierName,
        lang: root.lang,
        theme: root.getAttribute("data-theme"),
        deskColorHex: "#" + desk.bodyMat.color.getHexString(),
        deskBezelHex: "#" + desk.bezelMat.color.getHexString(),
        deskStandHex: "#" + desk.standMat.color.getHexString(),
        phoneColorHex: "#" + phone.bodyMat.color.getHexString(),
        phoneBezelHex: "#" + phone.bezelMat.color.getHexString(),
        phoneRimHex: "#" + phone.btnMat.color.getHexString(),
        videos: {
          final: {
            readyState: media.vidFinal.readyState,
            width: media.vidFinal.videoWidth,
            height: media.vidFinal.videoHeight,
            currentTime: media.vidFinal.currentTime,
            paused: media.vidFinal.paused,
          },
          grey: {
            readyState: media.vidGrey.readyState,
            width: media.vidGrey.videoWidth,
            height: media.vidGrey.videoHeight,
            currentTime: media.vidGrey.currentTime,
            paused: media.vidGrey.paused,
          },
        },
        imagesLoaded: {
          approach: isDrawable(media.imgApproach),
          wipe: isDrawable(media.imgWipe),
          engine: isDrawable(media.imgEngine),
        },
      };
    },
  };
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", initHero3DStage, { once: true });
} else {
  initHero3DStage();
}
