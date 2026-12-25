/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class TaskHandoffModelTest {

    @Test
    public void dispatchableTypesMatchWebContractAndEnforceOptionA() throws Exception {
        assertTrue(TaskHandoffModel.isDispatchableUnit("idea", "open"));
        assertTrue(TaskHandoffModel.isDispatchableUnit("question", "open"));
        assertTrue(TaskHandoffModel.isDispatchableUnit("task", "active"));
        assertTrue(TaskHandoffModel.isDispatchableUnit("task", "review"));
        assertTrue(TaskHandoffModel.isDispatchableUnit("claim", "open"));
        assertFalse(TaskHandoffModel.isDispatchableUnit("task", "done"));
        assertFalse(TaskHandoffModel.isDispatchableUnit("task", "abandoned"));
        assertFalse(TaskHandoffModel.isDispatchableUnit("task", "archived"));
        assertFalse(TaskHandoffModel.isDispatchableUnit("note", "open"));
        assertFalse(TaskHandoffModel.isDispatchableUnit("artifact", "done"));
        assertTrue(TaskHandoffModel.isDispatchableUnit(
                new JSONObject().put("type", "idea").put("status", "open")));
        assertFalse(TaskHandoffModel.isDispatchableUnit((JSONObject) null));

        // Primary vs reassign vs hidden (D-0786 Option A)
        assertEquals(TaskHandoffModel.VISIBILITY_PRIMARY,
                TaskHandoffModel.dispatchVisibility(new JSONObject().put("type", "task").put("status", "open")));
        assertEquals(TaskHandoffModel.VISIBILITY_PRIMARY,
                TaskHandoffModel.dispatchVisibility(new JSONObject().put("type", "task").put("status", "blocked")));
        assertEquals(TaskHandoffModel.VISIBILITY_REASSIGN,
                TaskHandoffModel.dispatchVisibility(new JSONObject().put("type", "task").put("status", "active")));
        assertEquals(TaskHandoffModel.VISIBILITY_REASSIGN,
                TaskHandoffModel.dispatchVisibility(new JSONObject().put("type", "task").put("status", "review")));
        assertEquals(TaskHandoffModel.VISIBILITY_HIDDEN,
                TaskHandoffModel.dispatchVisibility(new JSONObject().put("type", "task").put("status", "done")));
        assertEquals(TaskHandoffModel.VISIBILITY_HIDDEN,
                TaskHandoffModel.dispatchVisibility(new JSONObject().put("type", "task").put("status", "open").put("archived", true)));

        // Live agent ownership demotes open/blocked to reassign
        JSONObject owned = new JSONObject()
                .put("type", "task").put("status", "open").put("owner_session_alive", true);
        assertTrue(TaskHandoffModel.hasActiveAgentOwner(owned));
        assertFalse(TaskHandoffModel.isPrimaryDispatchUnit(owned));
        assertTrue(TaskHandoffModel.isReassignDispatchUnit(owned));

        JSONObject checkedOut = new JSONObject()
                .put("type", "task").put("status", "open")
                .put("checkout", new JSONObject().put("session_id", "s_1").put("session_alive", true));
        assertTrue(TaskHandoffModel.hasActiveAgentOwner(checkedOut));
        assertTrue(TaskHandoffModel.isReassignDispatchUnit(checkedOut));

        // Passive reader does not block primary dispatch
        JSONObject passiveReader = new JSONObject()
                .put("type", "task").put("status", "open")
                .put("worked_by", new JSONArray().put(
                        new JSONObject().put("session", "s_r").put("status", "running")
                                .put("writes", 0).put("present", "reading")));
        assertFalse(TaskHandoffModel.hasActiveAgentOwner(passiveReader));
        assertTrue(TaskHandoffModel.isPrimaryDispatchUnit(passiveReader));

        // Live writer does block primary dispatch
        JSONObject activeWriter = new JSONObject()
                .put("type", "task").put("status", "open")
                .put("worked_by", new JSONArray().put(
                        new JSONObject().put("session", "s_w").put("status", "running")
                                .put("writes", 2).put("present", "reading")));
        assertTrue(TaskHandoffModel.hasActiveAgentOwner(activeWriter));
        assertTrue(TaskHandoffModel.isReassignDispatchUnit(activeWriter));
    }

    @Test
    public void buildQueryPathEncodesOptionalUnitTagsQueryAndIncludeStopped() {
        assertEquals("/api/task-handoff?include_stopped=1",
                TaskHandoffModel.buildQueryPath("", null, "", "", true));
        assertEquals("/api/task-handoff?unit=I-0042&tags=branch%3Amobile%2Carea%3Aandroid&q=roadmap%20fix&type=idea&include_stopped=1",
                TaskHandoffModel.buildQueryPath("I-0042", Arrays.asList("branch:mobile", "area:android"),
                        "roadmap fix", "idea", true));
    }

    @Test
    public void parseResponseAndDefaultTargetSelectionPreferSuggestedThenFirst() throws Exception {
        JSONObject raw = new JSONObject()
                .put("ok", true)
                .put("unit", "")
                .put("sessions", new JSONArray()
                        .put(new JSONObject()
                                .put("id", "s_old")
                                .put("title", "Resting Line")
                                .put("platform", "codex")
                                .put("platform_label", "Codex")
                                .put("status", "stopped")
                                .put("active", false)
                                .put("resumable", true)
                                .put("match", "line")
                                .put("suggested", false))
                        .put(new JSONObject()
                                .put("id", "s_hot")
                                .put("title", "Android APK")
                                .put("platform", "claude-code")
                                .put("platform_label", "Claude Code")
                                .put("status", "running")
                                .put("active", true)
                                .put("resumable", false)
                                .put("match", "query")
                                .put("suggested", true)))
                .put("default_launch", new JSONObject()
                        .put("can_launch", true)
                        .put("provider", "claude-code")
                        .put("model", "sonnet"));

        TaskHandoffModel.HandoffQuery q = TaskHandoffModel.parseResponse(raw);
        assertEquals(2, q.sessions.size());
        assertTrue(q.defaultLaunch.canLaunch);
        assertEquals("claude-code", q.defaultLaunch.provider);
        assertTrue(q.sessions.get(0).resumable);
        assertFalse(q.sessions.get(0).running);
        assertTrue(q.sessions.get(1).running);

        TaskHandoffModel.TargetChoice chosen = TaskHandoffModel.pickDefaultTarget(q.sessions, true);
        assertTrue(chosen.isSession());
        assertEquals("s_hot", chosen.sessionId);
        assertTrue(chosen.isRunningSession());
        assertEquals(TaskHandoffModel.MODE_QUEUE, TaskHandoffModel.normalizeMode(chosen, "queue"));
        assertEquals(TaskHandoffModel.MODE_NOW, TaskHandoffModel.normalizeMode(chosen, "now"));

        TaskHandoffModel.TargetChoice resting = new TaskHandoffModel.TargetChoice(
                TaskHandoffModel.KIND_SESSION, "s_old", q.sessions.get(0));
        assertFalse(resting.isRunningSession());
        assertEquals(TaskHandoffModel.MODE_AUTO, TaskHandoffModel.normalizeMode(resting, "now"));

        TaskHandoffModel.TargetChoice noSessionsQuick = TaskHandoffModel.pickDefaultTarget(Collections.emptyList(), true);
        assertTrue(noSessionsQuick.isNewDefault());
        TaskHandoffModel.TargetChoice noSessionsCustom = TaskHandoffModel.pickDefaultTarget(Collections.emptyList(), false);
        assertTrue(noSessionsCustom.isNewCustom());
    }

    @Test
    public void payloadsAndImageOrderingAndLegacyFallbacksMatchSpec() throws Exception {
        JSONObject atomic = TaskHandoffModel.buildAtomicCreatePayload(
                "idea", "Speed up map", "Try portrait cache",
                Arrays.asList("branch:mobile", "mobile"), "s_hot", "Focus on APK", "queue");
        assertEquals("s_hot", atomic.getString("session"));
        assertEquals("queue", atomic.getString("mode"));
        assertEquals("Focus on APK", atomic.getString("note"));
        JSONObject create = atomic.getJSONObject("create");
        assertEquals("idea", create.getString("type"));
        assertEquals("Speed up map", create.getString("title"));
        assertEquals(2, create.getJSONArray("tags").length());

        JSONObject existing = TaskHandoffModel.buildExistingUnitPayload("I-0042", "s_hot", "", "now");
        assertEquals("I-0042", existing.getString("unit"));
        assertEquals("now", existing.getString("mode"));
        assertFalse(existing.has("note"));

        TaskHandoffModel.TargetChoice sess = new TaskHandoffModel.TargetChoice(
                TaskHandoffModel.KIND_SESSION, "s_hot", null);
        TaskHandoffModel.TargetChoice saveOnly = new TaskHandoffModel.TargetChoice(
                TaskHandoffModel.KIND_SAVE_ONLY, "", null);
        assertTrue(TaskHandoffModel.requiresCreateUploadThenHandoff(true, sess));
        assertFalse(TaskHandoffModel.requiresCreateUploadThenHandoff(false, sess));
        assertFalse(TaskHandoffModel.requiresCreateUploadThenHandoff(true, saveOnly));

        assertTrue(TaskHandoffModel.isLegacyServerFallbackStatus(400));
        assertTrue(TaskHandoffModel.isLegacyServerFallbackStatus(404));
        assertTrue(TaskHandoffModel.isLegacyServerFallbackStatus(405));
        assertFalse(TaskHandoffModel.isLegacyServerFallbackStatus(403));
        assertFalse(TaskHandoffModel.isLegacyServerFallbackStatus(500));
    }
}
