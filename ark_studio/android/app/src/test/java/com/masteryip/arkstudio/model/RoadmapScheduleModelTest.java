/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;

public final class RoadmapScheduleModelTest {

    @Test
    public void filtersTemplatesRanksAndChecksProjectKey() throws Exception {
        JSONObject schedules =
                new JSONObject()
                        .put("project_key", new JSONObject().put("ready", false).put("reason", "no_key").put("hint", "Set API key"))
                        .put(
                                "tasks",
                                new JSONArray()
                                        .put(new JSONObject().put("id", "t_other").put("template", "daily-digest").put("enabled", true))
                                        .put(new JSONObject().put("id", "t_disabled").put("name", "Disabled").put("template", "roadmap").put("enabled", false).put("target_kind", "session"))
                                        .put(new JSONObject().put("id", "t_assist").put("name", "Assistant RM").put("template", "roadmap").put("enabled", true).put("target_kind", "assistant"))
                                        .put(new JSONObject().put("id", "t_session").put("name", "Session RM").put("template", "roadmap-heartbeat").put("enabled", true).put("target_kind", "session"))
                                        .put(new JSONObject().put("id", "t_lines").put("name", "Line RM").put("template", "line-roadmaps").put("enabled", true).put("target_kind", "session").put("running_since", "2026-12-24T12:00:00Z")));
        List<RoadmapScheduleModel.TaskItem> items = RoadmapScheduleModel.configuredRoadmapTasks(schedules);
        assertEquals(4, items.size());
        // Enabled + runnable (session tasks) come first in original order, then enabled+blocked, then disabled.
        assertEquals("t_session", items.get(0).id);
        assertTrue(items.get(0).canRun);
        assertFalse(items.get(0).running);
        assertEquals("t_lines", items.get(1).id);
        assertTrue(items.get(1).running);
        assertEquals("t_assist", items.get(2).id);
        assertFalse(items.get(2).canRun);
        assertEquals(RoadmapScheduleModel.KEY_REASON_NO_ENV, items.get(2).blockedReason);
        assertEquals("Set API key", items.get(2).blockedHint);
        assertEquals(
                RoadmapScheduleModel.BLOCKED_MSG_OVERRIDE,
                RoadmapScheduleModel.blockedMessageKind(items.get(2)));
        assertEquals("t_disabled", items.get(3).id);
        assertFalse(items.get(3).enabled);
        assertTrue(RoadmapScheduleModel.isAnyRoadmapTaskRunning(items));
    }

    @Test
    public void mapsProjectKeyReasonAndEnvWithoutHintField() throws Exception {
        JSONArray tasks =
                new JSONArray()
                        .put(new JSONObject().put("id", "rm_assist").put("name", "Roadmap").put("template", "roadmap").put("enabled", true).put("target_kind", "assistant"))
                        .put(new JSONObject().put("id", "rm_sess").put("name", "Session RM").put("template", "roadmap-heartbeat").put("enabled", true).put("target_kind", "session"));

        // Server payload shape from routes_schedules.go: { ready, reason, env } (no hint field).
        JSONObject unsetWithEnv =
                new JSONObject()
                        .put("project_key", new JSONObject().put("ready", false).put("reason", "unset").put("env", "DEEPSEEK_API_KEY"))
                        .put("tasks", tasks);
        List<RoadmapScheduleModel.TaskItem> unsetItems = RoadmapScheduleModel.configuredRoadmapTasks(unsetWithEnv);
        RoadmapScheduleModel.TaskItem unsetAssist = RoadmapScheduleModel.findTaskById(unsetItems, "rm_assist");
        assertNotNull(unsetAssist);
        assertFalse(unsetAssist.canRun);
        assertEquals(RoadmapScheduleModel.KEY_REASON_UNSET, unsetAssist.blockedReason);
        assertEquals("DEEPSEEK_API_KEY", unsetAssist.blockedEnv);
        assertEquals("", unsetAssist.blockedHint);
        assertEquals(RoadmapScheduleModel.BLOCKED_MSG_UNSET_ENV, RoadmapScheduleModel.blockedMessageKind(unsetAssist));
        // Session-target tasks never require the project Assistant key.
        RoadmapScheduleModel.TaskItem sess = RoadmapScheduleModel.findTaskById(unsetItems, "rm_sess");
        assertNotNull(sess);
        assertTrue(sess.canRun);
        assertEquals("", sess.blockedReason);
        assertEquals("", sess.blockedEnv);

        JSONObject unsetNoEnv =
                new JSONObject()
                        .put("project_key", new JSONObject().put("ready", false).put("reason", "unset").put("env", ""))
                        .put("tasks", tasks);
        RoadmapScheduleModel.TaskItem unsetNoEnvTask =
                RoadmapScheduleModel.findTaskById(RoadmapScheduleModel.configuredRoadmapTasks(unsetNoEnv), "rm_assist");
        assertEquals(RoadmapScheduleModel.BLOCKED_MSG_UNSET, RoadmapScheduleModel.blockedMessageKind(unsetNoEnvTask));

        JSONObject notAllowed =
                new JSONObject()
                        .put("project_key", new JSONObject().put("ready", false).put("reason", "not_allowed").put("env", "CUSTOM_KEY"))
                        .put("tasks", tasks);
        RoadmapScheduleModel.TaskItem notAllowedTask =
                RoadmapScheduleModel.findTaskById(RoadmapScheduleModel.configuredRoadmapTasks(notAllowed), "rm_assist");
        assertEquals(RoadmapScheduleModel.KEY_REASON_NOT_ALLOWED, notAllowedTask.blockedReason);
        assertEquals("CUSTOM_KEY", notAllowedTask.blockedEnv);
        assertEquals(RoadmapScheduleModel.BLOCKED_MSG_NOT_ALLOWED_ENV, RoadmapScheduleModel.blockedMessageKind(notAllowedTask));

        JSONObject notAllowedNoEnv =
                new JSONObject()
                        .put("project_key", new JSONObject().put("ready", false).put("reason", "not_allowed"))
                        .put("tasks", tasks);
        RoadmapScheduleModel.TaskItem notAllowedNoEnvTask =
                RoadmapScheduleModel.findTaskById(RoadmapScheduleModel.configuredRoadmapTasks(notAllowedNoEnv), "rm_assist");
        assertEquals(RoadmapScheduleModel.BLOCKED_MSG_NOT_ALLOWED, RoadmapScheduleModel.blockedMessageKind(notAllowedNoEnvTask));

        JSONObject noEnv =
                new JSONObject()
                        .put("project_key", new JSONObject().put("ready", false).put("reason", "no_env").put("env", ""))
                        .put("tasks", tasks);
        RoadmapScheduleModel.TaskItem noEnvTask =
                RoadmapScheduleModel.findTaskById(RoadmapScheduleModel.configuredRoadmapTasks(noEnv), "rm_assist");
        assertEquals(RoadmapScheduleModel.KEY_REASON_NO_ENV, noEnvTask.blockedReason);
        assertEquals(RoadmapScheduleModel.BLOCKED_MSG_NO_ENV, RoadmapScheduleModel.blockedMessageKind(noEnvTask));

        // Unknown / future reason codes normalize safely to no_env instead of leaking raw enum names.
        assertEquals(RoadmapScheduleModel.KEY_REASON_NO_ENV, RoadmapScheduleModel.normalizeProjectKeyReason("missing_env"));
        assertEquals(RoadmapScheduleModel.KEY_REASON_NO_ENV, RoadmapScheduleModel.normalizeProjectKeyReason(""));
    }

    @Test
    public void findsLatestRunByTimestampPreferringRunningOnTie() throws Exception {
        JSONObject schedules =
                new JSONObject()
                        .put(
                                "tasks",
                                new JSONArray()
                                        .put(new JSONObject().put("id", "rm1").put("template", "roadmap").put("enabled", true)))
                        .put(
                                "runs",
                                new JSONArray()
                                        .put(new JSONObject().put("id", "sr_old").put("task", "rm1").put("status", "ok").put("started_at", "2026-12-24T09:00:00Z"))
                                        .put(new JSONObject().put("id", "sr_done").put("task", "rm1").put("status", "ok").put("started_at", "2026-12-24T12:00:00Z"))
                                        .put(new JSONObject().put("id", "sr_live").put("task", "rm1").put("status", "running").put("started_at", "2026-12-24T12:00:00Z")));
        JSONObject latest = RoadmapScheduleModel.findLatestRoadmapRun(schedules, "rm1");
        assertNotNull(latest);
        assertEquals("sr_live", latest.optString("id"));
        assertNull(RoadmapScheduleModel.findLatestRoadmapRun(schedules, "missing"));
        assertTrue(RoadmapScheduleModel.isAnyRoadmapTaskRunning(RoadmapScheduleModel.configuredRoadmapTasks(schedules)));
    }

    @Test
    public void classifiesCompletionOutcomesAndAlreadyRunningErrors() throws Exception {
        assertEquals(
                RoadmapScheduleModel.OUTCOME_FAILED,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "failed"), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_STOPPED,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "stopped"), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_SKIPPED,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "skipped"), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_QUEUED,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "queued"), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_SESSION,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "ok").put("target_kind", "session"), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_PROPOSAL,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "ok").put("proposals", 1), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_APPLIED,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "ok").put("mode", "apply"), null, ""));
        assertEquals(
                RoadmapScheduleModel.OUTCOME_NO_CHANGES,
                RoadmapScheduleModel.classifyOutcome(new JSONObject().put("status", "ok").put("proposals", 0), null, ""));

        assertTrue(RoadmapScheduleModel.isAlreadyRunningError(409, "task is running already"));
        assertFalse(RoadmapScheduleModel.isAlreadyRunningError(409, "conflict"));
        assertFalse(RoadmapScheduleModel.isAlreadyRunningError(500, "running already"));
    }

    @Test
    public void respectsServerCanEditFlag() throws Exception {
        assertFalse(RoadmapScheduleModel.canEditSchedules(null));
        assertFalse(RoadmapScheduleModel.canEditSchedules(new JSONObject()));
        assertFalse(RoadmapScheduleModel.canEditSchedules(new JSONObject().put("can_edit", false)));
        assertTrue(RoadmapScheduleModel.canEditSchedules(new JSONObject().put("can_edit", true)));
    }
}
