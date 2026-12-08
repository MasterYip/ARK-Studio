// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import assert from "node:assert/strict";
import test from "node:test";

import {
  extractSubmitterSessionId,
  extractSubmitterSessionProject,
  resolveUnitSubmitter,
} from "../../ark_studio/web/js/submitter-model.js";
import { fromBoardItem } from "../../ark_studio/web/js/feed/feed-parse.js";

test("extractSubmitterSessionId resolves submitter, direct keys, worked_by, activity, comments, and members", () => {
  assert.equal(
    extractSubmitterSessionId({ submitter: { session: "s_20261205094355f3efdc" } }),
    "s_20261205094355f3efdc",
  );
  assert.equal(
    extractSubmitterSessionId({ session: "s_20261130141834b6c808" }),
    "s_20261130141834b6c808",
  );
  assert.equal(
    extractSubmitterSessionId({
      worked_by: [
        { label: "Reader", session: "s_20261201000000aaaaaa", writes: 0 },
        { label: "Writer", session: "s_20261202000000bbbbbb", writes: 3 },
      ],
    }),
    "s_20261202000000bbbbbb",
  );
  assert.equal(
    extractSubmitterSessionId({
      activity: [
        { actor: "agent:ana", action: "comment.create", session: "s_20261201000000cccccc" },
        { actor: "agent:ana", action: "unit.needs", session: "s_20261202000000dddddd" },
      ],
    }),
    "s_20261202000000dddddd",
  );
  assert.equal(
    extractSubmitterSessionId({
      members: [{ uid: "F-0084", session: "s_20261130141834b6c808" }],
    }),
    "s_20261130141834b6c808",
  );
  assert.equal(extractSubmitterSessionId({ author: "human:MasterYip" }), "");
});

test("resolveUnitSubmitter prefers backend submitter with session_project and falls back cleanly", () => {
  const fromBackend = resolveUnitSubmitter({
    uid: "F-0084",
    submitter: {
      actor: "agent:MasterYip",
      label: "MasterYip/PredActor",
      session: "s_20261130141834b6c808",
      session_project: "prj_predactor",
      is_agent: true,
    },
  });
  assert.deepEqual(fromBackend, {
    label: "MasterYip/PredActor",
    actor: "agent:MasterYip",
    sessionId: "s_20261130141834b6c808",
    sessionProjectId: "prj_predactor",
    isAgent: true,
  });

  const fromHumanActivity = resolveUnitSubmitter({
    uid: "T-0001",
    activity: [{ actor: "human:MasterYip", action: "unit.create" }],
  });
  assert.equal(fromHumanActivity.label, "MasterYip");
  assert.equal(fromHumanActivity.sessionId, "");
  assert.equal(fromHumanActivity.isAgent, false);
});

test("fromBoardItem preserves authorSessionId and authorSessionProjectId on feed cards", () => {
  const parsed = fromBoardItem(
    { id: "prj_a", name: "ARK_Develop" },
    {
      uid: "F-0084",
      title: "Cross-project proposal",
      by: "agent:MasterYip",
      by_label: "MasterYip/PredActor",
      session: "s_20261130141834b6c808",
      session_project: "prj_b",
    },
    "review",
    { currentProjectId: "prj_a" },
  );
  assert.equal(parsed.authorSessionId, "s_20261130141834b6c808");
  assert.equal(parsed.authorSessionProjectId, "prj_b");
  assert.equal(extractSubmitterSessionProject(parsed), "prj_b");
  assert.equal(parsed.authorIsAgent, true);
});
