// Settings › Window: the Linux hardware acceleration switch (webkit.rs).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (rel) => readFileSync(new URL(`../../ark_studio/desktop/${rel}`, import.meta.url), "utf8");

test("the hardware acceleration switch has its markup and both translations", () => {
  const page = read("ui/index.html");
  const settings = read("ui/settings.js");
  const i18n = read("ui/i18n.js");
  const zhAt = i18n.indexOf("const ZH");
  for (const id of ["webkit-software-row", "webkit-software", "webkit-hint", "webkit-note"]) {
    assert.match(page, new RegExp(`id="${id}"`), id);
    assert.match(settings, new RegExp(`"${id}"`), id);
  }
  const keys = new Set([
    ...[...page.matchAll(/data-i18n="(settings\.webkit_[a-z_]+)"/g)].map((m) => m[1]),
    ...[...settings.matchAll(/t\("(settings\.webkit_[a-z_]+)"/g)].map((m) => m[1]),
  ]);
  assert.equal(keys.size, 4);
  for (const key of keys) {
    const en = i18n.indexOf(`"${key}":`);
    assert.ok(en > 0 && en < zhAt, `EN ${key}`);
    assert.ok(i18n.indexOf(`"${key}":`, zhAt) > zhAt, `ZH ${key}`);
  }
  assert.match(i18n, /"settings\.webkit_software": "关闭硬件加速（Linux）"/);
  // The patch field matches the Rust setting (serde camelCase of webkit_software).
  assert.match(settings, /webkitSoftware: e\.target\.checked/);
  assert.match(read("src-tauri/src/settings.rs"), /pub webkit_software: bool/);
  assert.match(read("src-tauri/src/lib.rs"), /patch\.get\("webkitSoftware"\)/);
});
