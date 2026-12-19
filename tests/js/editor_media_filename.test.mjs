// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression: feed media items carry /api/media/<id>/raw as url/raw_url and
// the uploaded file's original path in sourceUrl; opening them in the Editor
// or downloading from the lightbox must keep the original filename/extension
// instead of showing "raw".
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { mediaPreviewable, mediaSource } from "../../ark_studio/web/js/editor-media.js";
import { makeTab, viewerFor } from "../../ark_studio/web/js/editor-model.js";
import { extractMediaRefs } from "../../ark_studio/web/js/feed/feed-media.js";

// image-viewer.js imports the shared UI/i18n runtime; give the few globals it
// reads at import time before loading it dynamically.
globalThis.location ??= { href: "http://127.0.0.1:8891/", search: "" };
globalThis.localStorage ??= { getItem: () => null, setItem: () => {}, removeItem: () => {} };
globalThis.document ??= {
  documentElement: { lang: "", dataset: {} },
  body: {},
  baseURI: "http://127.0.0.1:8891/",
  querySelector: () => null,
};
globalThis.window ??= {
  location: globalThis.location,
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent() {},
};
globalThis.navigator ??= { userAgent: "node" };
const { mediaFilename } = await import("../../ark_studio/web/js/image-viewer.js");

const RAW = "/api/media/258/raw";
const mdItem = {
  id: 258,
  url: RAW,
  raw_url: RAW,
  sourceUrl: "assets/glossary/predactordagger_glossary.md",
  kind: "document",
  caption: "Glossary...",
};
const imageItem = {
  id: 258,
  url: RAW,
  raw_url: RAW,
  sourceUrl: "assets/media/x.png",
  kind: "image",
};

test("feed-media-shaped Markdown item becomes a Markdown Editor tab with its original filename", () => {
  const source = mediaSource(mdItem, { uid: "T-1", title: "Task" });
  assert.equal(source.mediaId, 258);
  assert.equal(source.name, "predactordagger_glossary.md");
  assert.match(source.title, /\.md$/);
  assert.equal(source.mediaUrl, "assets/glossary/predactordagger_glossary.md");
  assert.equal(source.rawUrl, RAW);
  assert.equal(viewerFor(makeTab(source)), "markdown");
  assert.equal(mediaPreviewable(mdItem), true);
  assert.equal(mediaFilename(mdItem, RAW), "predactordagger_glossary.md");
  assert.notEqual(mediaFilename(mdItem, RAW), "raw");
});

test("extracted feed media refs keep the sourceUrl extension for Editor and lightbox", () => {
  const [ref] = extractMediaRefs({
    media: [{
      id: 258,
      url: "assets/glossary/predactordagger_glossary.md",
      kind: "document",
      caption: "Glossary...",
    }],
  });
  assert.equal(ref.url, RAW);
  assert.equal(ref.raw_url, RAW);
  assert.equal(ref.sourceUrl, "assets/glossary/predactordagger_glossary.md");
  const source = mediaSource(ref);
  assert.equal(source.name, "predactordagger_glossary.md");
  assert.equal(source.mediaUrl, ref.sourceUrl);
  assert.equal(source.rawUrl, RAW);
  assert.equal(viewerFor(makeTab(source)), "markdown");
  assert.equal(mediaPreviewable(ref), true);
});

test("feed-media-shaped image item keeps .png and opens the image viewer", () => {
  const source = mediaSource(imageItem);
  assert.equal(source.name, "x.png");
  assert.equal(source.title, "x.png");
  assert.equal(source.mediaUrl, "assets/media/x.png");
  assert.equal(source.rawUrl, RAW);
  assert.equal(viewerFor(makeTab(source)), "image");
  assert.equal(mediaPreviewable(imageItem), true);
  assert.equal(mediaFilename(imageItem, RAW), "x.png");
});

test("caption-only fallback infers the extension from mime/fileExtensionInfo and never uses raw", () => {
  const markdown = { id: 42, url: "/api/media/42/raw", raw_url: "/api/media/42/raw", kind: "document", caption: "Glossary...", mime: "text/markdown" };
  const mdSource = mediaSource(markdown);
  assert.equal(mdSource.name, "Glossary.md");
  assert.equal(mdSource.rawUrl, "/api/media/42/raw");
  assert.equal(viewerFor(makeTab(mdSource)), "markdown");
  assert.equal(mediaPreviewable(markdown), true);
  assert.equal(mediaFilename(markdown), "Glossary.md");

  const pdf = { id: 43, url: "/api/media/43/raw", raw_url: "/api/media/43/raw", kind: "pdf", caption: "Report" };
  const pdfSource = mediaSource(pdf);
  assert.equal(pdfSource.name, "Report.pdf");
  assert.equal(viewerFor(makeTab(pdfSource)), "pdf");
  assert.equal(mediaPreviewable(pdf), true);
  assert.equal(mediaFilename(pdf), "Report.pdf");

  const thumbOnly = { id: 9, url: "/api/media/9/thumb", raw_url: "/api/media/9/raw", kind: "image", caption: "raw" };
  const thumbSource = mediaSource(thumbOnly);
  assert.equal(thumbSource.name, "attachment-9.png");
  assert.equal(thumbSource.mediaUrl, "/api/media/9/raw");
  assert.equal(thumbSource.rawUrl, "/api/media/9/raw");
  assert.equal(mediaPreviewable(thumbOnly), true);
  for (const name of ["raw", "thumb", "poster"]) {
    assert.ok(![mdSource.title, pdfSource.title, thumbSource.title].includes(name));
  }
});

test("remote sourceUrl still keeps the raw endpoint for Editor fetch", async () => {
  const remote = mediaSource({
    id: 258, url: RAW, raw_url: RAW, sourceUrl: "https://example.com/download/a.md", kind: "document",
  });
  assert.equal(remote.name, "a.md");
  assert.equal(remote.rawUrl, RAW);
  assert.equal(viewerFor(makeTab(remote)), "markdown");

  const editorSrc = await readFile(new URL("../../ark_studio/web/js/views/editor.js", import.meta.url), "utf8");
  const rawBlock = /if \(tab\.kind === "media"\) \{([\s\S]*?)\n  \}/.exec(editorSrc)?.[1] || "";
  assert.match(rawBlock, /tab\.rawUrl \|\| tab\.mediaId/);
  assert.match(rawBlock, /raw_url: tab\.rawUrl/);
});
