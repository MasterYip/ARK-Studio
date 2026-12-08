/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/** JVM unit tests for T-0387 {@link SessionActivityModel} (Desktop-aligned subagent counting). */
public class SessionActivityModelTest {

    @Test
    public void childSessionsExcludeIdleAndStoppingUnlessBusy() throws Exception {
        JSONObject parent = new JSONObject().put("id", "s_parent").put("status", "running");
        JSONObject runningChild = new JSONObject()
                .put("id", "s_c1").put("parent_id", "s_parent").put("status", "running");
        JSONObject startingChild = new JSONObject()
                .put("id", "s_c2").put("parent_id", "s_parent").put("status", "starting");
        JSONObject idleChild = new JSONObject()
                .put("id", "s_c3").put("parent_id", "s_parent").put("status", "idle");
        JSONObject stoppingChild = new JSONObject()
                .put("id", "s_c4").put("parent_id", "s_parent").put("status", "stopping");
        JSONObject busyIdleChild = new JSONObject()
                .put("id", "s_c5").put("parent_id", "s_parent").put("status", "idle")
                .put("busy", new JSONObject().put("subagents", 1));
        JSONObject unrelatedChild = new JSONObject()
                .put("id", "s_other").put("parent_id", "s_other_parent").put("status", "running");

        assertTrue(SessionActivityModel.isRunningChildSession(runningChild));
        assertTrue(SessionActivityModel.isRunningChildSession(startingChild));
        assertFalse(SessionActivityModel.isRunningChildSession(idleChild));
        assertFalse(SessionActivityModel.isRunningChildSession(stoppingChild));
        assertTrue(SessionActivityModel.isRunningChildSession(busyIdleChild));

        List<JSONObject> sessions = Arrays.asList(
                parent, runningChild, startingChild, idleChild, stoppingChild, busyIdleChild, unrelatedChild);
        JSONObject emptyTranscript = new JSONObject().put("activity", new JSONArray());
        assertEquals(3, SessionActivityModel.countRunningSubagents(emptyTranscript, parent, sessions));
    }

    @Test
    public void antigravityInvokeSubagentReconcilesManageSubagentsListKillAndKillAll() throws Exception {
        JSONObject parent = new JSONObject()
                .put("id", "s_agy")
                .put("status", "running")
                // Stale server busy counter must NOT inflate count once transcript activity settles
                .put("busy", new JSONObject().put("subagents", 2));

        JSONArray activity = new JSONArray()
                .put(new JSONObject()
                        .put("id", "t1").put("type", "tool").put("name", "invoke_subagent")
                        .put("status", "done")
                        .put("input", new JSONObject().put("Role", "Codebase Researcher"))
                        .put("output", "{\"conversationId\": \"conv_1\"}"))
                .put(new JSONObject()
                        .put("id", "t2").put("type", "tool").put("name", "invoke_subagent")
                        .put("status", "done")
                        .put("input", new JSONObject().put("Role", "Build Auditor"))
                        .put("output", "{\"conversationId\": \"conv_2\"}"))
                .put(new JSONObject()
                        .put("id", "t3").put("type", "tool").put("name", "invoke_subagent")
                        .put("status", "done")
                        .put("input", new JSONObject().put("Role", "Live Worker"))
                        .put("output", "{\"conversationId\": \"conv_3\"}"))
                // manage_subagents list reports conv_1 is idle (= completed) and conv_3 still running
                .put(new JSONObject()
                        .put("id", "t4").put("type", "tool").put("name", "manage_subagents")
                        .put("status", "done")
                        .put("input", new JSONObject().put("Action", "list"))
                        .put("output", "[{\"conversationId\":\"conv_1\",\"state\":\"idle\"},"
                                + "{\"conversationId\":\"conv_3\",\"state\":\"running\"}]"))
                // manage_subagents kill stops conv_2
                .put(new JSONObject()
                        .put("id", "t5").put("type", "tool").put("name", "manage_subagents")
                        .put("status", "done")
                        .put("input", new JSONObject()
                                .put("Action", "kill")
                                .put("ConversationIds", new JSONArray().put("conv_2"))));

        JSONObject transcript = new JSONObject().put("activity", activity);
        SessionActivityModel.Summary summary = SessionActivityModel.summarize(
                transcript, parent, Collections.emptyList());
        assertEquals(3, summary.subagents.size());
        assertEquals("completed", summary.subagents.get(0).status);
        assertEquals("stopped", summary.subagents.get(1).status);
        assertEquals("running", summary.subagents.get(2).status);
        assertEquals(1, summary.runningSubagents);
        assertEquals(1, SessionActivityModel.countRunningSubagents(transcript, parent, Collections.emptyList()));

        // After kill_all, running count drops immediately to 0 despite stale busy.subagents = 2
        activity.put(new JSONObject()
                .put("id", "t6").put("type", "tool").put("name", "manage_subagents")
                .put("status", "done")
                .put("input", new JSONObject().put("Action", "kill_all")));
        assertEquals(0, SessionActivityModel.countRunningSubagents(transcript, parent, Collections.emptyList()));
    }

    @Test
    public void stoppedParentSessionAlwaysReportsZeroRunningSubagents() throws Exception {
        JSONObject stoppedParent = new JSONObject()
                .put("id", "s_done")
                .put("status", "stopped")
                .put("busy", new JSONObject().put("subagents", 2));
        JSONObject transcript = new JSONObject().put("activity", new JSONArray()
                .put(new JSONObject()
                        .put("id", "t1").put("type", "tool").put("name", "agent")
                        .put("status", "running")
                        .put("task", new JSONObject().put("id", "sub_1").put("type", "agent").put("status", "running"))));

        assertEquals(0, SessionActivityModel.countRunningSubagents(transcript, stoppedParent, Collections.emptyList()));
    }

    @Test
    public void taskStatusUpdatesAndKillToolsAreRespected() throws Exception {
        JSONObject activeParent = new JSONObject().put("id", "s_claude").put("status", "idle");
        JSONArray activity = new JSONArray()
                .put(new JSONObject()
                        .put("id", "t1").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject()
                                .put("id", "ag_1").put("type", "agent").put("background", true)
                                .put("status", "completed").put("description", "Done researcher")))
                .put(new JSONObject()
                        .put("id", "t2").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject()
                                .put("id", "ag_2").put("type", "agent").put("background", true)
                                .put("status", "running").put("description", "Active worker")));
        JSONObject transcript = new JSONObject().put("activity", activity);
        assertEquals(1, SessionActivityModel.countRunningSubagents(transcript, activeParent, Collections.emptyList()));

        // taskstop marks ag_2 stopped
        activity.put(new JSONObject()
                .put("id", "t3").put("type", "tool").put("name", "TaskStop")
                .put("status", "done")
                .put("input", new JSONObject().put("task_id", "ag_2")));
        assertEquals(0, SessionActivityModel.countRunningSubagents(transcript, activeParent, Collections.emptyList()));
    }

    @Test
    public void sortByStatusPlacesRunningFirstThenFailedIdleCompletedStoppedNewestFirst() throws Exception {
        JSONArray activity = new JSONArray()
                .put(new JSONObject().put("id", "t1").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject().put("id", "ag_stop_1").put("type", "agent")
                                .put("status", "stopped").put("description", "Old Stopped")))
                .put(new JSONObject().put("id", "t2").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject().put("id", "ag_done_1").put("type", "agent")
                                .put("status", "completed").put("description", "Done Researcher")))
                .put(new JSONObject().put("id", "t3").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject().put("id", "ag_run_1").put("type", "agent")
                                .put("status", "running").put("description", "Token Telemetry Engineer")))
                .put(new JSONObject().put("id", "t4").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject().put("id", "ag_fail_1").put("type", "agent")
                                .put("status", "failed").put("description", "Failed Probe")))
                .put(new JSONObject().put("id", "t5").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject().put("id", "ag_run_2").put("type", "agent")
                                .put("status", "running").put("description", "Cross-Owner Notify Engineer")))
                .put(new JSONObject().put("id", "t6").put("type", "tool").put("name", "Agent")
                        .put("status", "done")
                        .put("task", new JSONObject().put("id", "ag_stop_2").put("type", "agent")
                                .put("status", "stopped").put("description", "Newer Stopped")));

        SessionActivityModel.Summary summary = SessionActivityModel.summarize(
                new JSONObject().put("activity", activity), null, null);
        List<SessionActivityModel.Entry> sorted = SessionActivityModel.sortSubagentEntries(summary.subagents);
        assertEquals(6, sorted.size());
        // Tier 0: Running (newest first)
        assertEquals("Cross-Owner Notify Engineer", sorted.get(0).label);
        assertEquals("Token Telemetry Engineer", sorted.get(1).label);
        // Tier 1: Failed
        assertEquals("Failed Probe", sorted.get(2).label);
        // Tier 3: Completed
        assertEquals("Done Researcher", sorted.get(3).label);
        // Tier 4: Stopped (newest first)
        assertEquals("Newer Stopped", sorted.get(4).label);
        assertEquals("Old Stopped", sorted.get(5).label);

        assertEquals(0, SessionActivityModel.statusSortRank("running"));
        assertEquals(0, SessionActivityModel.statusSortRank("starting"));
        assertEquals(1, SessionActivityModel.statusSortRank("failed"));
        assertEquals(2, SessionActivityModel.statusSortRank("idle"));
        assertEquals(3, SessionActivityModel.statusSortRank("completed"));
        assertEquals(4, SessionActivityModel.statusSortRank("stopped"));
    }
}
