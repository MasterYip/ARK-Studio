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

import java.time.Instant;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * JVM unit tests for {@link AssistantStreamModel} (T-0443): phase state machine transitions,
 * tool argument/target summarization, elapsed timer parsing/formatting, and reasoning preview.
 */
public class AssistantStreamModelTest {

    private static AssistantStreamModel.Labels zhLabels() {
        Map<String, String> names = new HashMap<>();
        names.put("get_unit", "读取单元");
        names.put("search_units", "搜索");
        names.put("list_agent_sessions", "查看会话");
        names.put("agent_sessions", "查看会话");
        names.put("agent_status", "查看会话状态");
        names.put("agent_message", "发送会话消息");
        names.put("link_units", "关联单元");
        names.put("list_projects", "列出项目");
        names.put("create_unit", "创建单元");
        return new AssistantStreamModel.Labels() {
            @Override
            public String thinking() {
                return "思考中";
            }

            @Override
            public String writing() {
                return "正在输出";
            }

            @Override
            public String stopping() {
                return "正在停止…";
            }

            @Override
            public String reasoning() {
                return "思考过程";
            }

            @Override
            public String toolRunning(String toolLabel) {
                return "正在调用 · " + toolLabel;
            }

            @Override
            public String toolRunningWithTarget(String toolLabel, String target) {
                return "正在调用 · " + toolLabel + " " + target;
            }

            @Override
            public String toolSteps(int count) {
                return count + " 个工具步骤";
            }

            @Override
            public String toolStepBadge(int stepNumber) {
                return "第 " + stepNumber + " 步";
            }

            @Override
            public String toolFailedCount(int failedCount) {
                return failedCount + " 项失败";
            }

            @Override
            public String listSeparator() {
                return "、";
            }

            @Override
            public String toolName(String rawName) {
                String key = AssistantStreamModel.toolLabelKey(rawName);
                if (!key.isEmpty() && names.containsKey(key)) return names.get(key);
                return rawName == null ? "" : rawName;
            }
        };
    }

    @Test
    public void formatsElapsedDurationAndParsesStartedAtSources() {
        assertEquals("", AssistantStreamModel.formatElapsed(0L, 5_000L));
        assertEquals("0:00", AssistantStreamModel.formatElapsed(10_000L, 10_000L));
        assertEquals("0:08", AssistantStreamModel.formatElapsed(10_000L, 18_400L));
        assertEquals("1:15", AssistantStreamModel.formatElapsed(1_000L, 76_000L));
        assertEquals("1:01:05", AssistantStreamModel.formatElapsed(1_000L, 3_666_000L));
        assertEquals("0:00", AssistantStreamModel.formatElapsed(20_000L, 10_000L));

        long expectedMs = Instant.parse("2026-12-09T08:00:00Z").toEpochMilli();
        assertEquals(expectedMs, AssistantStreamModel.parseStartedAtMs("2026-12-09T08:00:00Z"));
        assertEquals(expectedMs, AssistantStreamModel.parseStartedAtMs("2026-12-09T16:00:00+08:00"));
        assertEquals(expectedMs, AssistantStreamModel.parseStartedAtMs(expectedMs));
        assertEquals(expectedMs, AssistantStreamModel.parseStartedAtMs(expectedMs / 1000L));
        assertEquals(expectedMs, AssistantStreamModel.parseStartedAtMs(String.valueOf(expectedMs / 1000L)));
        assertEquals(0L, AssistantStreamModel.parseStartedAtMs(""));
        assertEquals(0L, AssistantStreamModel.parseStartedAtMs("null"));
        assertEquals(0L, AssistantStreamModel.parseStartedAtMs("not-a-date"));

        long fallback = expectedMs + 42_000L;
        assertEquals(expectedMs, AssistantStreamModel.resolveStartedAtMs("2026-12-09T08:00:00Z", fallback));
        assertEquals(fallback, AssistantStreamModel.resolveStartedAtMs(null, fallback));
        assertEquals(fallback, AssistantStreamModel.resolveStartedAtMs("", fallback));
    }

    @Test
    public void summarizesLatestReasoningLineCleanly() {
        assertEquals("", AssistantStreamModel.summarizeReasoning(""));
        assertEquals("", AssistantStreamModel.summarizeReasoning("   \n\n  "));
        assertEquals(
                "Checking T-0427 status in ARK",
                AssistantStreamModel.summarizeReasoning("First line\n\n- **Checking** `T-0427` status in ARK\n\n"));
        assertEquals(
                "Inspecting session logs",
                AssistantStreamModel.summarizeReasoning("### _Inspecting_ session logs"));
        assertEquals(
                "Reviewing diff",
                AssistantStreamModel.summarizeReasoning("Reviewing diff\n---"));
        assertEquals(
                "Reviewing diff",
                AssistantStreamModel.summarizeReasoning("Reviewing diff\n- "));
        assertEquals(
                "Reviewing diff",
                AssistantStreamModel.summarizeReasoning("Reviewing diff\n```"));
        assertEquals(
                "Actual line",
                AssistantStreamModel.summarizeReasoning("Actual line\n---\n- \n```\n"));
        assertEquals("", AssistantStreamModel.summarizeReasoning("---\n- \n```"));

        StringBuilder longLine = new StringBuilder();
        for (int i = 0; i < 140; i++) longLine.append('A');
        String clipped = AssistantStreamModel.summarizeReasoning(longLine.toString(), 110);
        assertEquals(111, clipped.length());
        assertTrue(clipped.endsWith("…"));
    }

    @Test
    public void describesToolTargetsForRefsQueriesSessionsLinksAndCrossProject() throws Exception {
        JSONObject crossProj = new JSONObject()
                .put("name", "get_unit")
                .put("args", new JSONObject().put("ref", "T-0012").put("project", "HomeParty"));
        assertEquals("HomeParty · T-0012", AssistantStreamModel.describeToolTarget(crossProj, "p1"));

        JSONObject sameProj = new JSONObject()
                .put("name", "get_unit")
                .put("args", new JSONObject().put("ref", "T-0012").put("project", "p1"));
        assertEquals("T-0012", AssistantStreamModel.describeToolTarget(sameProj, "p1"));

        JSONObject queryTool = new JSONObject()
                .put("name", "search_units")
                .put("args", new JSONObject().put("query", "streaming status bar"));
        assertEquals("streaming status bar", AssistantStreamModel.describeToolTarget(queryTool, "p1"));

        JSONObject linkTool = new JSONObject()
                .put("name", "link_units")
                .put("args", new JSONObject().put("source", "T-0001").put("target", "TP-0005"));
        assertEquals("T-0001 → TP-0005", AssistantStreamModel.describeToolTarget(linkTool, "p1"));

        JSONObject sessStatus = new JSONObject()
                .put("name", "get_agent_session_status")
                .put("args", new JSONObject().put("session_id", "s_abc"));
        assertEquals("s_abc", AssistantStreamModel.describeToolTarget(sessStatus, "p1"));

        JSONObject sessWithTitle = new JSONObject()
                .put("name", "message_agent_session")
                .put("args", new JSONObject().put("session_id", "s_abc"))
                .put("result", new JSONObject().put("session_title", "Build Android APK"));
        assertEquals("Build Android APK", AssistantStreamModel.describeToolTarget(sessWithTitle, "p1"));
    }

    @Test
    public void buildsLiveAndCompletedToolHeadersWithFailureAndStepBadges() throws Exception {
        AssistantStreamModel.Labels labels = zhLabels();
        AssistantStreamModel.ToolHeader empty =
                AssistantStreamModel.buildToolHeader(Collections.emptyList(), true, "p1", labels);
        assertTrue(empty.empty);

        JSONObject step1 = new JSONObject()
                .put("id", "t1")
                .put("name", "list_agent_sessions")
                .put("state", "done")
                .put("ok", true)
                .put("args", new JSONObject());
        JSONObject step2Running = new JSONObject()
                .put("id", "t2")
                .put("name", "get_unit")
                .put("state", "running")
                .put("args", new JSONObject().put("ref", "T-0427"));

        AssistantStreamModel.ToolHeader live = AssistantStreamModel.buildToolHeader(
                Arrays.asList(step1, step2Running), true, "p1", labels);
        assertFalse(live.empty);
        assertTrue(live.running);
        assertEquals("正在调用 · 读取单元", live.label);
        assertEquals("T-0427", live.preview);
        assertEquals("第 2 步", live.stepBadge);
        assertEquals("", live.failBadge);

        JSONObject step2Failed = new JSONObject()
                .put("id", "t2")
                .put("name", "get_unit")
                .put("state", "done")
                .put("ok", false)
                .put("args", new JSONObject().put("ref", "T-0427"));
        AssistantStreamModel.ToolHeader done = AssistantStreamModel.buildToolHeader(
                Arrays.asList(step1, step2Failed), false, "p1", labels);
        assertFalse(done.running);
        assertEquals(1, done.failedCount);
        assertEquals("2 个工具步骤", done.label);
        assertEquals("查看会话、读取单元", done.preview);
        assertEquals("1 项失败", done.failBadge);

        List<JSONObject> fourTools = Arrays.asList(
                step1,
                step2Failed,
                new JSONObject().put("name", "search_units").put("state", "done").put("ok", true),
                new JSONObject().put("name", "create_unit").put("state", "done").put("ok", true));
        AssistantStreamModel.ToolHeader clipped =
                AssistantStreamModel.buildToolHeader(fourTools, false, "p1", labels);
        assertEquals("查看会话、读取单元、搜索…", clipped.preview);
    }

    @Test
    public void transitionsLiveStateMachineAcrossThinkingToolWritingStoppingAndReattach() throws Exception {
        AssistantStreamModel.Labels labels = zhLabels();
        AssistantStreamModel.LiveState state = new AssistantStreamModel.LiveState();
        long startMs = Instant.parse("2026-12-09T08:00:00Z").toEpochMilli();

        state.startNew(startMs);
        assertEquals(AssistantStreamModel.Phase.THINKING, state.phase());
        assertTrue(state.isThinkingLive());
        assertEquals("思考中", state.livePhaseText("p1", labels));
        assertEquals("0:05", state.formattedElapsed(startMs + 5_000L));

        state.applyEvent(new JSONObject().put("type", "reasoning").put("text", "Checking active runs\n"));
        assertTrue(state.isThinkingLive());
        assertEquals("Checking active runs", state.reasoningPreview());

        // Tool starts running -> phase becomes TOOL and live status bar displays tool + target
        state.applyEvent(new JSONObject()
                .put("type", "tool")
                .put("id", "call_1")
                .put("name", "get_agent_session_status")
                .put("state", "running")
                .put("args", new JSONObject().put("session_id", "s_99")));
        assertEquals(AssistantStreamModel.Phase.TOOL, state.phase());
        assertTrue(state.hasRunningTool());
        assertFalse(state.isThinkingLive());
        assertEquals("正在调用 · 查看会话状态 s_99", state.livePhaseText("p1", labels));

        // Tool completes without repeating args -> merged entry retains original args!
        state.applyEvent(new JSONObject()
                .put("type", "tool")
                .put("id", "call_1")
                .put("state", "done")
                .put("ok", true));
        assertFalse(state.hasRunningTool());
        assertEquals(AssistantStreamModel.Phase.THINKING, state.phase());
        assertEquals("s_99", AssistantStreamModel.describeToolTarget(state.stepList().get(0), "p1"));

        // Content delta -> WRITING
        state.applyEvent(new JSONObject().put("type", "content").put("text", "Here is the update."));
        assertEquals(AssistantStreamModel.Phase.WRITING, state.phase());
        assertEquals("正在输出", state.livePhaseText("p1", labels));

        // Stopping takes top priority; cancelling stop restores WRITING
        state.markStopping("正在停止…");
        assertTrue(state.isStopping());
        assertEquals("正在停止…", state.livePhaseText("p1", labels));
        state.cancelStopping();
        assertFalse(state.isStopping());
        assertEquals(AssistantStreamModel.Phase.WRITING, state.phase());
        assertEquals("正在输出", state.livePhaseText("p1", labels));

        // Fallback serialization preserves partial content, reasoning, and tools
        JSONObject fallback = state.buildFallbackMessage(true, null, "Local ARK");
        assertNotNull(fallback);
        assertEquals("Here is the update.", fallback.getString("content"));
        assertTrue(fallback.getJSONObject("meta").getBoolean("interrupted"));
        assertEquals("Checking active runs\n", fallback.getJSONObject("meta").getString("reasoning"));
        JSONArray tools = fallback.getJSONArray("tools");
        assertEquals(1, tools.length());

        // Reattaching to active_run honors server started_at and survives transient resetForReattach
        long localLater = startMs + 95_000L;
        state.startAttach("2026-12-09T08:00:00Z", false, localLater);
        assertEquals(startMs, state.startedAtMs());
        assertEquals("1:35", state.formattedElapsed(localLater));

        state.applyEvent(new JSONObject().put("type", "content").put("text", "Partial"));
        state.resetForReattach();
        assertEquals(0, state.answer.length());
        assertEquals(startMs, state.startedAtMs());
        assertEquals("1:35", state.formattedElapsed(localLater));

        state.reset();
        assertEquals(AssistantStreamModel.Phase.IDLE, state.phase());
        assertEquals(0L, state.startedAtMs());
        assertNull(state.buildFallbackMessage(true, null, ""));
    }

    @Test
    public void mapsKnownServerToolNamesToKeys() {
        assertEquals("get_unit", AssistantStreamModel.toolLabelKey("get_unit"));
        assertEquals("infohub", AssistantStreamModel.toolLabelKey("search_infohub"));
        assertEquals("agent_status", AssistantStreamModel.toolLabelKey("get_agent_session_status"));
        assertEquals("agent_message", AssistantStreamModel.toolLabelKey("message_agent_session"));
        assertEquals("", AssistantStreamModel.toolLabelKey("custom_unknown_tool"));
    }

    @Test
    public void tracksVersionCountersAndAllowsThinkingAfterPartialAnswerOnSteer() throws Exception {
        AssistantStreamModel.Labels labels = zhLabels();
        AssistantStreamModel.LiveState state = new AssistantStreamModel.LiveState();
        state.startNew(1_000L);

        int r0 = state.reasoningVersion();
        int t0 = state.toolsVersion();
        int a0 = state.answerVersion();
        int s0 = state.statusVersion();

        // Reasoning delta bumps only reasoningVersion (phase already THINKING)
        state.applyEvent(new JSONObject().put("type", "reasoning").put("text", "Step 1\nStep 2"));
        assertEquals(r0 + 1, state.reasoningVersion());
        assertEquals(t0, state.toolsVersion());
        assertEquals(a0, state.answerVersion());
        assertEquals(s0, state.statusVersion());

        // Content delta bumps answerVersion & statusVersion (THINKING -> WRITING), leaves reasoning/tools intact
        state.applyEvent(new JSONObject().put("type", "content").put("text", "Partial draft"));
        assertEquals(r0 + 1, state.reasoningVersion());
        assertEquals(t0, state.toolsVersion());
        assertEquals(a0 + 1, state.answerVersion());
        assertEquals(s0 + 1, state.statusVersion());
        assertEquals("正在输出", state.livePhaseText("p1", labels));
        assertFalse(state.isThinkingLive());

        // Steer mid-turn returns phase to THINKING even though partial answer already exists
        state.applyEvent(new JSONObject().put("type", "steer_queued"));
        assertEquals(AssistantStreamModel.Phase.THINKING, state.phase());
        assertTrue(state.isThinkingLive());
        assertEquals("思考中", state.livePhaseText("p1", labels));

        // Second reasoning delta after partial answer keeps THINKING phase
        state.applyEvent(new JSONObject().put("type", "reasoning").put("text", "\nAdjusting plan"));
        assertEquals(AssistantStreamModel.Phase.THINKING, state.phase());
        assertTrue(state.isThinkingLive());
        assertEquals("思考中", state.livePhaseText("p1", labels));
        assertEquals("Adjusting plan", state.reasoningPreview());
    }

    @Test
    public void computesStableHistorySignatureAcrossUnchangedReloads() throws Exception {
        JSONObject harness = new JSONObject().put("available", true).put("label", "ARK Harness");
        JSONArray msgsA = new JSONArray()
                .put(new JSONObject().put("id", "m1").put("role", "user").put("content", "hi").put("at", "2026-12-09T00:00:00Z"))
                .put(new JSONObject().put("id", "m2").put("role", "assistant").put("content", "hello")
                        .put("meta", new JSONObject().put("reasoning", "think")));
        JSONArray msgsB = new JSONArray()
                .put(new JSONObject().put("id", "m1").put("role", "user").put("content", "hi").put("at", "2026-12-09T00:00:00Z"))
                .put(new JSONObject().put("id", "m2").put("role", "assistant").put("content", "hello")
                        .put("meta", new JSONObject().put("reasoning", "think")));

        String sigA = AssistantStreamModel.historySignature(msgsA, harness);
        String sigB = AssistantStreamModel.historySignature(msgsB, harness);
        assertEquals(sigA, sigB);

        msgsB.put(new JSONObject().put("id", "m3").put("role", "user").put("content", "next"));
        assertFalse(sigA.equals(AssistantStreamModel.historySignature(msgsB, harness)));

        JSONObject offlineHarness = new JSONObject().put("available", false).put("label", "ARK Harness");
        assertFalse(sigA.equals(AssistantStreamModel.historySignature(msgsA, offlineHarness)));
    }

    @Test
    public void detectsHistorySignatureMutationsAcrossToolsMetaAttachmentsAndReasoning() throws Exception {
        JSONObject harness = new JSONObject().put("available", true).put("label", "ARK");
        JSONObject baseTool = new JSONObject()
                .put("id", "t1")
                .put("name", "get_unit")
                .put("state", "running")
                .put("ok", true)
                .put("result", new JSONObject()
                        .put("uid", "T-0001")
                        .put("project", new JSONObject().put("id", "p1").put("name", "Alpha")));
        JSONObject baseAtt = new JSONObject()
                .put("name", "shot.png")
                .put("raw_url", "");
        JSONObject baseMeta = new JSONObject()
                .put("reasoning", "alpha")
                .put("harness", "Claude")
                .put("steer", false)
                .put("interrupted", false)
                .put("error", "")
                .put("attachments", new JSONArray().put(baseAtt));
        JSONObject baseMsg = new JSONObject()
                .put("id", "m1")
                .put("role", "assistant")
                .put("content", "ok")
                .put("meta", baseMeta)
                .put("tools", new JSONArray().put(baseTool));
        String baseSig = AssistantStreamModel.historySignature(new JSONArray().put(baseMsg), harness);

        // Equal-length reasoning change
        JSONObject reasoningMut = new JSONObject(baseMsg.toString());
        reasoningMut.getJSONObject("meta").put("reasoning", "bravo");
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(reasoningMut), harness)));

        // meta.harness change
        JSONObject harnessMut = new JSONObject(baseMsg.toString());
        harnessMut.getJSONObject("meta").put("harness", "Codex");
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(harnessMut), harness)));

        // meta.steer change
        JSONObject steerMut = new JSONObject(baseMsg.toString());
        steerMut.getJSONObject("meta").put("steer", true);
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(steerMut), harness)));

        // meta.attachments raw_url change
        JSONObject attUrlMut = new JSONObject(baseMsg.toString());
        attUrlMut.getJSONObject("meta").getJSONArray("attachments").getJSONObject(0)
                .put("raw_url", "/api/media/project/42/raw");
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(attUrlMut), harness)));

        // tool state change
        JSONObject toolStateMut = new JSONObject(baseMsg.toString());
        toolStateMut.getJSONArray("tools").getJSONObject(0).put("state", "done");
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(toolStateMut), harness)));

        // tool ok change
        JSONObject toolOkMut = new JSONObject(baseMsg.toString());
        toolOkMut.getJSONArray("tools").getJSONObject(0).put("ok", false);
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(toolOkMut), harness)));

        // tool result.uid change
        JSONObject toolUidMut = new JSONObject(baseMsg.toString());
        toolUidMut.getJSONArray("tools").getJSONObject(0).getJSONObject("result").put("uid", "T-0002");
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(toolUidMut), harness)));

        // tool result.project change
        JSONObject toolProjMut = new JSONObject(baseMsg.toString());
        toolProjMut.getJSONArray("tools").getJSONObject(0).getJSONObject("result")
                .put("project", new JSONObject().put("id", "p2").put("name", "Beta"));
        assertFalse(baseSig.equals(AssistantStreamModel.historySignature(new JSONArray().put(toolProjMut), harness)));
    }
}
