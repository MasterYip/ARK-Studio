// Run: node --experimental-vm-modules --test tests/js/ark_link_model.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { arkHosts, classifyArkLink, isArkUrl, mediaKindOf, mediaOpenMode, parseUnitHref } from "../../ark_studio/web/js/ark-link-model.js";
import { resolveRichUrl } from "../../ark_studio/web/js/rich-model.js";

const PAGE = "https://ark.example.test/?view=research#/research";
const HOSTS = ["alt.example.test:8443", "127.0.0.1:8765", "lan.example.test"];
const at = (href, extra = {}) => classifyArkLink(href, { page: PAGE, hosts: HOSTS, ...extra });

test("unit hrefs written by agents", () => {
  assert.deepEqual(parseUnitHref("F-0021#behavioral-acceptance"), { ref: "F-0021", anchor: "behavioral-acceptance" });
  assert.deepEqual(parseUnitHref("prj_ab12/T-0204"), { ref: "prj_ab12/T-0204", anchor: "" });
  assert.equal(parseUnitHref("notes/F-0021"), null);
  assert.equal(parseUnitHref("readme-1.md"), null);
  const rich = resolveRichUrl("F-0021#behavioral-acceptance");
  assert.equal(rich.kind, "unit");
  assert.equal(rich.ref, "F-0021");
  assert.equal(rich.href, "?unit=F-0021#behavioral-acceptance");
  // Lower-case names stay project files.
  assert.equal(resolveRichUrl("figures/plot-1.png").kind, "workspace");
});

test("known server addresses", () => {
  const known = arkHosts({ origin: "https://ark.example.test", hosts: HOSTS });
  assert.ok(known.has("ark.example.test:443"));
  assert.ok(isArkUrl(new URL("https://alt.example.test:8443/x"), known));
  assert.ok(!isArkUrl(new URL("https://alt.example.test/x"), known), "other port of a host:port entry");
  assert.ok(isArkUrl(new URL("http://lan.example.test:9000/"), known), "bare host: any port");
  assert.ok(!isArkUrl(new URL("https://github.com/x"), known));
  assert.ok(!isArkUrl(new URL("mailto:a@b.c"), known));
});

test("units: app links, API and agent API variants", () => {
  assert.deepEqual(at("?unit=F-0021#behavioral-acceptance"),
    { kind: "unit", ref: "F-0021", anchor: "behavioral-acceptance", href: "https://ark.example.test/?unit=F-0021#behavioral-acceptance" });
  const alt = at("https://alt.example.test:8443/?unit=T-0204");
  assert.equal(alt.kind, "unit");
  assert.equal(alt.href, "https://ark.example.test/?unit=T-0204", "alternate address becomes the page's origin");
  assert.equal(at("https://alt.example.test:8443/?unit=T-0204#/research").anchor, "", "#/ is a route, not a heading");
  assert.deepEqual([at("/api/units/T-0204").kind, at("/api/units/T-0204").ref], ["unit", "T-0204"]);
  assert.equal(at("https://alt.example.test:8443/api/agent/v1/units/F-0021#parts").anchor, "parts");
});

test("media, workspace files and other API URLs", () => {
  assert.deepEqual([at("/api/media/1098/raw").kind, at("/api/media/1098/raw").mediaId], ["media", 1098]);
  assert.equal(at("https://alt.example.test:8443/api/agent/v1/media/1097/raw").mediaId, 1097);
  assert.equal(at("/api/media/12/raw?mobile_token=x").mediaId, 12);
  assert.deepEqual([at("/api/workspace/raw?path=docs%2Fa.md").kind, at("/api/workspace/raw?path=docs%2Fa.md").path], ["workspace", "docs/a.md"]);
  assert.equal(at("/api/workspace/raw?path=a.zip&download=1").kind, "api", "explicit downloads stay downloads");
  assert.equal(at("http://127.0.0.1:8765/api/agent/v1/units?type=task").kind, "api");
});

test("app routes and in-page anchors", () => {
  assert.deepEqual(at("https://alt.example.test:8443/#/research/topic/TP-0009"),
    { kind: "route", href: "https://ark.example.test/#/research/topic/TP-0009", hashOnly: false });
  assert.deepEqual(at("?view=research#/plan"), { kind: "route", href: "https://ark.example.test/?view=research#/plan", hashOnly: true });
  assert.equal(at("#behavioral-acceptance").kind, "anchor");
  assert.equal(at("?view=board").hashOnly, false);
  assert.equal(at("/login").kind, "route");
});

test("app served under a path prefix", () => {
  const page = "https://ark.example.test/ark/";
  const opts = { page, hosts: [], base: "/ark/" };
  assert.equal(classifyArkLink("/ark/api/media/5/raw", opts).mediaId, 5);
  assert.equal(classifyArkLink("/ark/?unit=T-0001", opts).ref, "T-0001");
});

test("external links stay external", () => {
  assert.equal(at("https://github.com/MasterYip/ARK-Studio/commit/61e57fce"), null);
  assert.equal(at("https://ark.example.test.evil.test/?unit=T-1"), null);
  assert.equal(at("mailto:someone@example.test"), null);
  assert.equal(at("file:///data/x"), null);
  assert.equal(at("vscode://file/x"), null);
  assert.equal(at("javascript:alert(1)"), null);
  assert.equal(at(""), null);
});

test("how attachments are shown", () => {
  assert.equal(mediaOpenMode("image/png"), "lightbox");
  assert.equal(mediaOpenMode("video/mp4"), "lightbox");
  assert.equal(mediaOpenMode("application/pdf"), "lightbox");
  assert.equal(mediaOpenMode("text/markdown; charset=utf-8"), "editor");
  assert.equal(mediaOpenMode("application/json"), "editor");
  assert.equal(mediaOpenMode("application/zip"), "download");
  assert.equal(mediaOpenMode("application/vnd.android.package-archive"), "download");
  assert.equal(mediaKindOf("video/webm"), "video");
  assert.equal(mediaKindOf("application/pdf"), "pdf");
  assert.equal(mediaKindOf("application/zip"), "file");
});
