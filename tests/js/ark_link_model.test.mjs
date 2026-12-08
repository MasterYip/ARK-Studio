// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/ark_link_model.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { arkHosts, classifyArkLink, isArkUrl, parseUnitHref } from "../../ark_studio/web/js/ark-link-model.js";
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
  assert.ok(isArkUrl(new URL("https://lan.example.test/"), known));
  assert.ok(!isArkUrl(new URL("http://lan.example.test:9000/"), known));
  assert.ok(!isArkUrl(new URL("https://github.com/x"), known));
  assert.ok(!isArkUrl(new URL("mailto:a@b.c"), known));
});

test("units: app links, API and agent API variants", () => {
  assert.deepEqual(at("?unit=F-0021#behavioral-acceptance"),
    { kind: "unit", ref: "F-0021", anchor: "behavioral-acceptance", project: "", href: "https://ark.example.test/?unit=F-0021#behavioral-acceptance" });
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

test("attachments: unit media, project media, project of the link, downloads", () => {
  assert.deepEqual(at("/api/media/12"), { kind: "media", mediaId: 12, project: "", href: "https://ark.example.test/api/media/12" });
  assert.equal(at("/api/agent/v1/media/7/raw?project=prj_ab12").project, "prj_ab12");
  assert.equal(at("/api/media/7/raw?ark_project=prj_cd34").project, "prj_cd34");
  assert.deepEqual([at("/api/media/project/4/raw").kind, at("/api/media/project/4/raw").mediaId], ["project-media", 4]);
  assert.equal(at("https://alt.example.test:8443/api/agent/v1/media/project/9/raw").mediaId, 9);
  assert.equal(at("/api/media/7/raw?download=1").kind, "download", "explicit downloads stay downloads");
  assert.equal(at("/api/workspace/raw?path=a.zip&download=1").kind, "download");
  assert.equal(at("/api/media/7/raw?download=0").kind, "media");
  assert.equal(at("/api/media/project/4/raw?ark_project=prj_bb").project, "prj_bb");
  const rich = resolveRichUrl("media:31");
  assert.equal(at(rich.href).mediaId, 31, "media:N resolves to a link the app opens");
});

test("sessions and conversations", () => {
  const id = "s_20261201130437f40880";
  assert.deepEqual(resolveRichUrl(`session:${id}`), { kind: "session", id, href: `?session=${id}` });
  assert.equal(resolveRichUrl(id).kind, "session", "a bare session id");
  assert.equal(resolveRichUrl("s_notes.md").kind, "workspace", "other s_ names stay files");
  assert.deepEqual([at(`?session=${id}`).kind, at(`?session=${id}`).id], ["session", id]);
  assert.equal(at(`https://alt.example.test:8443/?view=sessions&session=${id}`).id, id);
  assert.equal(at(`/api/agent-sessions/${id}`).id, id);
  assert.equal(at(`?session=${id}&project=prj_bb`).project, "prj_bb");
  assert.equal(at(`/api/agent-sessions/${id}/transcript`).id, id);
  assert.equal(at(`/api/agent/v1/sessions/${id}`).id, id);
  assert.equal(at("/api/agent-sessions/presets").kind, "api");
  const shared = at("?project=prj_bb&session_context=ark-ses-abc123#/execute/sessions");
  assert.equal(shared.kind, "session-context");
  assert.equal(shared.id, "ark-ses-abc123");
  assert.equal(shared.project, "prj_bb");
  assert.equal(at("/api/session-contexts/ark-ses-abc123/transcript").kind, "session-context");
  assert.equal(at("/api/agent/v1/sessions/ark-ses-abc123").kind, "session-context");
  assert.equal(at("/api/agent-sessions").kind, "api", "the list is not a session");
  assert.deepEqual([at("?conversation=codex%3Ahost1").kind, at("?conversation=codex%3Ahost1").target], ["conversation", "codex:host1"]);
  assert.equal(at("/api/agent-conversations/thread?target=claude%3Ahost2").target, "claude:host2");
});

test("only this server's addresses open in the app", () => {
  // The page origin and the listed addresses...
  assert.equal(at("https://ark.example.test/?unit=T-1").kind, "unit");
  assert.equal(at("https://ark.example.test:443/?unit=T-1").kind, "unit", "explicit default port");
  assert.equal(at("http://127.0.0.1:8765/?unit=T-1").kind, "unit");
  assert.equal(at("http://lan.example.test:7000/api/media/3/raw"), null, "bare alias with an unlisted port");
  // ...look-alikes do not.
  assert.equal(at("https://alt.example.test/?unit=T-1"), null, "listed host, other port");
  assert.equal(at("https://alt.example.test:9443/?unit=T-1"), null, "listed host, other port");
  assert.equal(at("http://ark.example.test/?unit=T-1"), null, "page host over http (port 80)");
  assert.equal(at("https://ark.example.test:8443/?unit=T-1"), null, "page host, other port");
  assert.equal(at("https://docs.ark.example.test/?unit=T-1"), null, "subdomain");
  assert.equal(at("https://example.test/?unit=T-1"), null, "parent domain");
  assert.equal(at("https://ark.example.test.evil.test/api/media/1/raw"), null, "suffix trick");
  assert.equal(at("https://ark.example.test@evil.test/?unit=T-1"), null, "userinfo trick");
  assert.equal(at("http://127.0.0.1:8766/?unit=T-1"), null, "loopback, other port");
  assert.equal(at("http://localhost:8765/?unit=T-1"), null, "unlisted name for a listed address");
  assert.equal(at("https://sub.lan.example.test/"), null, "subdomain of a bare host entry");
  assert.equal(at("https://example.org/docs"), null);
  assert.equal(at("//evil.test/?unit=T-1"), null, "protocol-relative to another host");
});
