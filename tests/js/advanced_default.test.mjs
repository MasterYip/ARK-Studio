// Every feature is always shown: the "Show advanced features" switch is gone.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { advancedEnabled } from "../../ark_studio/web/js/advanced.js";

test("advanced features are always on", () => {
  assert.equal(advancedEnabled(), true);
});

test("settings no longer offer the switch", () => {
  const src = readFileSync(new URL("../../ark_studio/web/js/views/settings.js", import.meta.url), "utf8");
  assert.doesNotMatch(src, /data-advanced-toggle/);
  assert.doesNotMatch(src, /setAdvancedEnabled/);
});
