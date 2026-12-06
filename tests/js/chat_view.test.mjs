import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const ROOT = path.resolve(import.meta.dirname, "../..");
const WEB = path.join(ROOT, "ark_studio/web");

test("T-0373: Assistant page prompt groups have EN/ZH i18n parity and cover all core capabilities", async () => {
  const { ZH: zh } = await import(path.join(WEB, "js/i18n-zh.js"));
  const { EN: en } = await import(path.join(WEB, "js/i18n-en.js"));
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");

  const expectedGroups = [
    "chat.prompt_group.guide",
    "chat.prompt_group.progress",
    "chat.prompt_group.sessions",
    "chat.prompt_group.locate",
    "chat.prompt_group.graph",
  ];
  const expectedPrompts = [
    "chat.prompt.guide_mode",
    "chat.prompt.guide_mobile",
    "chat.prompt.progress_next",
    "chat.prompt.progress_pending",
    "chat.prompt.sessions_health",
    "chat.prompt.sessions_handoff",
    "chat.prompt.locate_tokens",
    "chat.prompt.locate_prefs",
    "chat.prompt.graph_search",
    "chat.prompt.graph_dispatch",
  ];
  const expectedUI = [
    "chat.prompt_send_now",
    "chat.prompt_fill_hint",
  ];

  for (const key of [...expectedGroups, ...expectedPrompts, ...expectedUI]) {
    assert.equal(typeof zh[key], "string", `missing zh key ${key}`);
    assert.ok(zh[key].trim().length > 0, `empty zh key ${key}`);
    assert.equal(typeof en[key], "string", `missing en key ${key}`);
    assert.ok(en[key].trim().length > 0, `empty en key ${key}`);
    assert.ok(chatSrc.includes(`"${key}"`), `chat.js does not reference ${key}`);
  }
});

test("T-0373: Assistant page locks viewport (no main scrollbar), uses Sessions aesthetic, and has no bare hex/blur", () => {
  const chatSrc = fs.readFileSync(path.join(WEB, "js/views/chat.js"), "utf8");
  const cssSrc = fs.readFileSync(path.join(WEB, "css/app.css"), "utf8");

  // chat.js mounts and cleans up chat-page class on host and keeps right-rail Try visible.
  assert.ok(chatSrc.includes('host.classList.add("chat-page")'));
  assert.ok(chatSrc.includes('host.classList.remove("chat-page")'));
  assert.ok(!chatSrc.includes("sideSuggest.hidden = !messages.length"), "right-rail Try prompts should stay visible when empty");
  assert.ok(chatSrc.includes("chat-prompt-go"), "right-rail prompts should include direct-send action");
  assert.ok(chatSrc.includes("chat-main-head"), "compact Sessions-style main header required");
  assert.ok(chatSrc.includes("chat-composer-dock"), "centered Sessions-style composer dock required");
  assert.ok(chatSrc.includes('panel chat-side-card chat-side-suggest'), "Try prompts must sit in its own dedicated panel card");
  assert.ok(!chatSrc.includes("chat-composer-modern"), "legacy border-top chat-composer-modern class must not be used");

  // CSS locks viewport for body[data-tab="chat"] and forbids bare hex / backdrop-filter blur in chat section.
  assert.ok(cssSrc.includes('body[data-tab="chat"]{overflow:hidden}'));
  assert.ok(cssSrc.includes('body[data-tab="chat"] .content,body.wb-on[data-tab="chat"] .content'));
  assert.ok(cssSrc.includes(".chat-composer-modern{border-top:0;"), "chat-composer-modern must not draw a border-top line");
  assert.ok(cssSrc.includes(".chat-composer .ai-composer{border:1px solid var(--line);border-radius:24px;"), "composer must match Sessions 24px rounded elevated box");
  const start = cssSrc.indexOf("/* Chat: project-scoped assistant harness");
  const end = cssSrc.indexOf("@media(max-width:1500px)", start);
  assert.ok(start > 0 && end > start, "chat CSS section found");
  const chatCss = cssSrc.slice(start, end);
  assert.ok(!/#[0-9a-fA-F]{3,8}\b/.test(chatCss), "chat CSS must not contain bare hex colors");
  assert.ok(!/backdrop-filter\s*:\s*blur/i.test(chatCss), "chat CSS must not use backdrop-filter: blur");
});
