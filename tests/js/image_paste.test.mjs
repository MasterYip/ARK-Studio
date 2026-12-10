// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// D-0062: images pasted into comments, notes and messages upload and become
// Markdown references (image-paste.js); the pure parts and the wiring.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  altText, imageMarkdown, uploadRef, placeholderMarkdown, replacePlaceholder, hasPlaceholder, spaced,
  splitImages, mediaHref, uploadName, MAX_UPLOAD_BYTES, UPLOAD_TYPES,
} from "../../ark_studio/web/js/image-paste-model.js";

const read = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");

test("an upload becomes media:N on a unit, the project URL without one", () => {
  assert.equal(uploadRef({ id: 12 }, "T-0001"), "media:12");
  assert.equal(uploadRef({ id: 7, raw_url: "/api/media/project/7/raw" }, ""), "/api/media/project/7/raw");
  assert.equal(uploadRef({ id: 7 }, ""), "/api/media/project/7/raw");
  assert.equal(uploadRef({}, "T-1"), "");
  assert.equal(imageMarkdown("shot [1].png", "media:3"), "![shot 1 .png](media:3)");
  assert.equal(altText("\n"), "image");
});

test("the placeholder is replaced where it stands", () => {
  const before = `look ${placeholderMarkdown("Uploading a.png…", "k1")} here ${placeholderMarkdown("Uploading b.png…", "k2")}`;
  assert.ok(hasPlaceholder(before));
  const once = replacePlaceholder(before, "k1", "![a.png](media:4)");
  assert.equal(once, `look ![a.png](media:4) here ${placeholderMarkdown("Uploading b.png…", "k2")}`);
  const both = replacePlaceholder(once, "k2", "");
  assert.equal(both, "look ![a.png](media:4) here ");
  assert.ok(!hasPlaceholder(both));
  assert.equal(replacePlaceholder(both, "k9", "x"), both);
});

test("an inserted image stands on its own line", () => {
  assert.equal(spaced("", "IMG", ""), "IMG");
  assert.equal(spaced("text", "IMG", "more"), "\nIMG\n");
  assert.equal(spaced("text\n", "IMG", "\nmore"), "IMG");
});

test("file names and limits follow the server", () => {
  assert.equal(uploadName("image", "image/png"), "image.png");
  assert.equal(uploadName("C:\\x\\shot.JPG", "image/jpeg"), "shot.JPG");
  assert.equal(uploadName("", "image/webp"), "image.webp");
  assert.equal(MAX_UPLOAD_BYTES, 12 * 1024 * 1024);
  assert.ok(UPLOAD_TYPES.test("image/svg+xml") && !UPLOAD_TYPES.test("image/bmp"));
});

test("plain messages show their ARK images", () => {
  assert.deepEqual(splitImages("see ![a](media:3) and ![b](/api/media/project/2/raw)!"), [
    { text: "see " }, { image: { alt: "a", href: "/api/media/3/raw" } }, { text: " and " },
    { image: { alt: "b", href: "/api/media/project/2/raw" } }, { text: "!" },
  ]);
  assert.deepEqual(splitImages("no images ![x](https://example.org/a.png)"), [{ text: "no images ![x](https://example.org/a.png)" }]);
  assert.equal(mediaHref("/api/agent/v1/media/project/5/raw"), "/api/media/project/5/raw");
  assert.equal(mediaHref("/api/agent/v1/media/5/raw"), "/api/media/5/raw");
  assert.equal(mediaHref("x"), null);
});

test("the composers take pasted images", () => {
  const js = (p) => read(`js/${p}`);
  const comments = js("comments.js");
  assert.match(comments, /const pasteOpts = adapter\?\.pasteOpts \?\? \(project \? \{ unit: unit\.id, project \} : \{ unit: unit\.id \}\);/);
  assert.match(comments, /keepDraft\(input, draftKey\);\n\s+attachImagePaste\(input, pasteOpts\);/);
  assert.match(comments, /attachImagePaste\(area, pasteOpts\);/);
  const needs = js("needs-ui.js");
  assert.match(needs, /attachImagePaste\(area, \{ unit: reply\.uid \|\| "", project: ctx\.S\.project\?\.id \|\| "" \}\);/);
  assert.match(needs, /attachImagePaste\(note, \{ unit: item\.uid, project: ctx\.S\.project\?\.id \|\| "" \}\);/);
  assert.match(needs, /attachImagePaste\(input, \{ unit: item\.uid, project: ctx\.S\.project\?\.id \|\| "" \}\);/);
  assert.match(js("board-ui.js"), /if \(m\.kind !== "session"\) attachImagePaste\(el, \{ unit: item\.uid \|\| "", project: m\.project \|\| "" \}\);/);
  assert.match(js("agent-conversation.js"), /attachImagePaste\(input\);/);
  assert.match(js("agent-conversation.js"), /textWithImages\(block\.text, linkedText\)/);
  assert.match(js("agent-messages.js"), /attachImagePaste\(input, \{ unit: uid \}\);/);
  assert.match(js("agent-messages.js"), /textWithImages\(m\.body\)/);
  // Answers to a session's questions send images as session context.
  const q = js("agent-questions-ui.js");
  assert.match(q, /bindImageInput\(area,/);
  assert.match(q, /api\.sessionSteer\(id, text, context\)/);
  assert.match(q, /api\.continueSession\(id, text, context \? \{ context \} : \{\}\)/);
});

test("the helper uploads to the project endpoint without a unit and keeps drafts", () => {
  const src = read("js/image-paste.js");
  assert.match(src, /const path = unit \? "\/api\/media\/upload" : "\/api\/media\/project\/upload";/);
  assert.match(src, /dispatchEvent\(new Event\("input", \{ bubbles: true \}\)\)/);
  assert.match(src, /compressImage\(file\)/);
  assert.match(read("js/api.js"), /uploadProjectMedia: \(body\) => request\("\/api\/media\/project\/upload"/);
  const sw = read("sw.js");
  assert.match(sw, /"\.\/js\/image-paste\.js"/);
  assert.match(sw, /"\.\/js\/image-paste-model\.js"/);
  for (const lang of ["en", "zh"]) {
    const dict = read(`js/i18n-${lang}.js`);
    for (const key of ["uploading", "pasted", "failed", "not_image", "too_large"]) assert.match(dict, new RegExp(`"image_paste\\.${key}":`));
  }
});
