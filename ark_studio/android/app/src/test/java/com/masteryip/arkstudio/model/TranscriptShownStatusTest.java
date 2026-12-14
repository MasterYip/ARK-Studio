/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;

/**
 * JVM unit tests for T-0480 / T-0475 {@link Transcript#shownStatus(JSONObject)} parity with
 * {@code web/js/session-model.js}: distinguishes normal completion ({@code done}/{@code standby}/
 * {@code waiting}) from explicit manual stop ({@code stopped}).
 */
public class TranscriptShownStatusTest {

    @Test
    public void normalCompletionVsManualStopTruthTable() throws Exception {
        // 1. Clean turn finish without manual stop -> "done" (green)
        JSONObject cleanDone = new JSONObject()
                .put("status", "stopped")
                .put("exit_code", 0)
                .put("turn_end", new JSONObject().put("outcome", "done"));
        assertFalse(Transcript.isManuallyStopped(cleanDone));
        assertEquals("done", Transcript.shownStatus(cleanDone));

        // 2. Clean exit_code=0 without turn_end and without manual stop -> "standby" (green)
        JSONObject standby = new JSONObject()
                .put("status", "stopped")
                .put("exit_code", 0);
        assertEquals("standby", Transcript.shownStatus(standby));

        // 3. Clean turn asking the user something -> "waiting" (amber)
        JSONObject waiting = new JSONObject()
                .put("status", "stopped")
                .put("exit_code", 0)
                .put("turn_end", new JSONObject().put("outcome", "waiting"));
        assertEquals("waiting", Transcript.shownStatus(waiting));

        // 4. Turn ended with error outcome -> "errored" (red)
        JSONObject turnErr = new JSONObject()
                .put("status", "stopped")
                .put("turn_end", new JSONObject().put("outcome", "error"));
        assertEquals("errored", Transcript.shownStatus(turnErr));

        // 5. Explicitly stopped/closed by human ALWAYS stays "stopped" (grey), even with exit_code=0 or turn_end=done
        for (String flag : new String[]{"manually_stopped", "user_ended", "closed"}) {
            JSONObject manual = new JSONObject()
                    .put("status", "stopped")
                    .put("exit_code", 0)
                    .put("turn_end", new JSONObject().put("outcome", "done"))
                    .put(flag, true);
            assertTrue("Expected manually stopped for " + flag, Transcript.isManuallyStopped(manual));
            assertEquals("stopped", Transcript.shownStatus(manual));
        }

        // 6. Legacy stopped session with null/non-zero exit code and no turn_end -> "stopped"
        assertEquals("stopped", Transcript.shownStatus(new JSONObject().put("status", "stopped")));
        assertEquals("stopped", Transcript.shownStatus(new JSONObject().put("status", "stopped").put("exit_code", 137)));
    }

    @Test
    public void streamIdleReflectsBusySubagentsOrTurnOutcome() throws Exception {
        JSONObject streamBusy = new JSONObject()
                .put("status", "idle")
                .put("capabilities", new JSONObject().put("stream_input", true))
                .put("busy", new JSONObject().put("subagents", 2).put("background", 0));
        assertEquals("waiting", Transcript.sessionPhase(streamBusy));
        assertEquals("running", Transcript.shownStatus(streamBusy));

        JSONObject streamIdleDone = new JSONObject()
                .put("status", "idle")
                .put("capabilities", new JSONObject().put("stream_input", true))
                .put("busy", new JSONObject().put("subagents", 0).put("background", 0))
                .put("turn_end", new JSONObject().put("outcome", "done"));
        assertEquals("done", Transcript.shownStatus(streamIdleDone));

        JSONObject streamIdleWaiting = new JSONObject()
                .put("status", "idle")
                .put("capabilities", new JSONObject().put("stream_input", true))
                .put("turn_end", new JSONObject().put("outcome", "waiting"));
        assertEquals("waiting", Transcript.shownStatus(streamIdleWaiting));

        JSONObject streamIdleErr = new JSONObject()
                .put("status", "idle")
                .put("capabilities", new JSONObject().put("stream_input", true))
                .put("turn_end", new JSONObject().put("outcome", "error"));
        assertEquals("errored", Transcript.shownStatus(streamIdleErr));
    }

    @Test
    public void activePhasesAndSortOrderPrioritizeCompletedOverManuallyStopped() throws Exception {
        assertEquals("running", Transcript.shownStatus(new JSONObject().put("status", "running")));
        assertEquals("starting", Transcript.shownStatus(new JSONObject().put("status", "starting")));
        assertEquals("stopping", Transcript.shownStatus(new JSONObject().put("status", "stopping")));
        assertEquals("errored", Transcript.shownStatus(new JSONObject().put("status", "errored")));

        JSONArray arr = new JSONArray()
                .put(new JSONObject().put("id", "s_manual").put("status", "stopped").put("manually_stopped", true).put("last_activity_at", "2026-12-08T14:00:00Z"))
                .put(new JSONObject().put("id", "s_standby").put("status", "stopped").put("exit_code", 0).put("last_activity_at", "2026-12-08T13:00:00Z"))
                .put(new JSONObject().put("id", "s_done").put("status", "stopped").put("turn_end", new JSONObject().put("outcome", "done")).put("last_activity_at", "2026-12-08T12:00:00Z"))
                .put(new JSONObject().put("id", "s_wait").put("status", "stopped").put("turn_end", new JSONObject().put("outcome", "waiting")).put("last_activity_at", "2026-12-08T11:00:00Z"))
                .put(new JSONObject().put("id", "s_run").put("status", "running").put("last_activity_at", "2026-12-08T10:00:00Z"));

        List<JSONObject> sorted = Transcript.sortSessions(arr);
        assertEquals("s_run", sorted.get(0).optString("id"));
        assertEquals("s_wait", sorted.get(1).optString("id"));
        assertEquals("s_done", sorted.get(2).optString("id"));
        assertEquals("s_standby", sorted.get(3).optString("id"));
        assertEquals("s_manual", sorted.get(4).optString("id"));
    }

    @Test
    public void toolTitleDisplaysPlainStringInputWithoutShowingRawJson() throws Exception {
        // OpenCode state.title plain string input is preserved on the collapsed tool row.
        JSONObject openCodeTool = new JSONObject()
                .put("name", "opencode_search")
                .put("input", "Find references to NeedsBadge\nextra details");
        assertEquals("opencode_search Find references to NeedsBadge …", Transcript.toolTitle(openCodeTool));

        // Legacy stderr summary starting with bracket is preserved.
        JSONObject legacyTool = new JSONObject()
                .put("name", "analyzer")
                .put("input", "[warn] 2 checks skipped");
        assertEquals("analyzer [warn] 2 checks skipped", Transcript.toolTitle(legacyTool));

        // Whitespace-only or JSON object string without recognized keys falls back to tool name.
        JSONObject blankInput = new JSONObject().put("name", "custom_tool").put("input", "   \n ");
        assertEquals("custom_tool", Transcript.toolTitle(blankInput));
        JSONObject jsonStringInput = new JSONObject().put("name", "custom_tool").put("input", "{\"x\":1}");
        assertEquals("custom_tool", Transcript.toolTitle(jsonStringInput));
        JSONObject emptyJsonString = new JSONObject().put("name", "custom_tool").put("input", "{}");
        assertEquals("custom_tool", Transcript.toolTitle(emptyJsonString));

        // Shell command plain string still takes the "$ " command path.
        JSONObject bashTool = new JSONObject().put("name", "bash").put("input", "git status");
        assertEquals("$ git status", Transcript.toolTitle(bashTool));
    }
}
