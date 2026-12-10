/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import static org.junit.Assert.*;
import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import org.json.JSONObject;
import org.junit.Test;

public final class ChatStreamTest {
    private static ByteArrayInputStream stream(String text) {
        return new ByteArrayInputStream(text.getBytes(StandardCharsets.UTF_8));
    }

    private static JSONObject json(String text) {
        try {
            return new JSONObject(text);
        } catch (Exception e) {
            throw new AssertionError("Invalid test JSON: " + text, e);
        }
    }

    @Test public void emitsUpdatesBeforeTerminalRecordAndAcceptsAnUnterminatedLastLine() throws Exception {
        List<String> events = new ArrayList<>();
        JSONObject done = ArkClient.readChatStream(stream("{\"type\":\"reasoning\",\"text\":\"正在读取\"}\n\n"
                + "{\"type\":\"content\",\"text\":\"好\"}\n{\"type\":\"done\",\"assistant\":{\"content\":\"好\"}}"),
                event -> events.add(event.optString("text")));
        assertEquals(java.util.Arrays.asList("正在读取","好"),events);
        assertEquals("好",done.getJSONObject("assistant").getString("content"));
    }

    @Test public void interruptionsAndServerErrorsNeverMasqueradeAsCompletedReplies() throws Exception {
        for (String input : new String[]{"{\"type\":\"content\",\"text\":\"partial\"}", "broken",
                "{\"type\":\"error\",\"message\":\"provider unavailable\"}", "{\"type\":\"done\"}"}) {
            try { ArkClient.readChatStream(stream(input), event -> {}); fail(input); }
            catch (ApiException expected) { assertFalse(expected.getMessage().isEmpty()); }
        }
    }

    @Test public void errorEventPreservesHttpStatusCodeAndFallbackErrorField() throws Exception {
        try {
            ArkClient.readChatStream(
                    stream("{\"type\":\"error\",\"status\":429,\"code\":\"RATE_LIMIT\",\"message\":\"Too many requests\"}"),
                    event -> {});
            fail("expected ApiException");
        } catch (ApiException expected) {
            assertEquals(429, expected.getStatus());
            assertEquals("RATE_LIMIT", expected.getCode());
            assertEquals("Too many requests", expected.getMessage());
        }
        try {
            ArkClient.readChatStream(
                    stream("{\"type\":\"error\",\"error\":\"upstream gateway timeout\"}"),
                    event -> {});
            fail("expected ApiException");
        } catch (ApiException expected) {
            assertEquals("CHAT_ERROR", expected.getCode());
            assertEquals("upstream gateway timeout", expected.getMessage());
        }
    }

    @Test public void recoverableStreamDropClassification() {
        assertTrue(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(0, ApiException.NETWORK, "Software caused connection abort")));
        assertTrue(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(502, ApiException.TUNNEL_DOWN, "Cloudflare down")));
        assertTrue(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(-1, "STREAM_INTERRUPTED", "The assistant response was interrupted")));
        assertFalse(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(429, "RATE_LIMIT", "Too many requests")));
        assertFalse(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(401, "AUTH_REQUIRED", "Sign in required")));
        assertFalse(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(-1, "CHAT_ERROR", "Provider error")));
        assertFalse(ChatStreamRecovery.isRecoverableStreamDrop(
                new ApiException(0, "STREAM_CANCELLED", "Stream cancelled")));
    }

    @Test public void softwareCausedConnectionAbortReattachesAndCompletesCleanly() throws Exception {
        List<String> attachedIds = new ArrayList<>();
        int[] resetCount = {0};
        ChatStreamRecovery.Result res = ChatStreamRecovery.runWithReattach(
                "",
                false,
                onEv -> {
                    onEv.accept(json("{\"type\":\"stream_start\",\"stream_id\":\"st_abc123\"}"));
                    onEv.accept(json("{\"type\":\"content\",\"text\":\"我\"}"));
                    throw new ApiException(0, ApiException.NETWORK, "Software caused connection abort");
                },
                (sid, onEv) -> {
                    attachedIds.add(sid);
                    return json("{\"type\":\"done\",\"assistant\":{\"id\":63,\"content\":\"完整回复\"}}");
                },
                ev -> {},
                () -> resetCount[0]++,
                () -> false,
                new long[]{0L, 0L},
                ms -> {});
        assertTrue(res.reattached);
        assertFalse(res.needsHistorySync);
        assertEquals("st_abc123", res.streamId);
        assertEquals(java.util.Collections.singletonList("st_abc123"), attachedIds);
        assertEquals(1, resetCount[0]);
        assertEquals("完整回复", res.terminal.getJSONObject("assistant").getString("content"));
    }

    @Test public void reattachIdleTriggersHistorySyncWithoutError() throws Exception {
        ChatStreamRecovery.Result res = ChatStreamRecovery.runWithReattach(
                "",
                false,
                onEv -> {
                    onEv.accept(json("{\"type\":\"stream_start\",\"stream_id\":\"st_done99\"}"));
                    throw new ApiException(0, ApiException.NETWORK, "Software caused connection abort");
                },
                (sid, onEv) -> json("{\"type\":\"idle\"}"),
                ev -> {},
                () -> {},
                () -> false,
                new long[]{0L},
                ms -> {});
        assertTrue(res.reattached);
        assertTrue(res.needsHistorySync);
        assertEquals("st_done99", res.streamId);
    }

    @Test public void preAcceptFailureAndProviderErrorsNeverReattach() {
        int[] attachCalls = {0};
        try {
            ChatStreamRecovery.runWithReattach(
                    "",
                    false,
                    onEv -> { throw new ApiException(0, ApiException.NETWORK, "Connect timed out"); },
                    (sid, onEv) -> { attachCalls[0]++; return json("{\"type\":\"idle\"}"); },
                    ev -> {},
                    () -> {},
                    () -> false,
                    new long[]{0L},
                    ms -> {});
            fail("expected pre-accept network failure to throw without reattach");
        } catch (ApiException expected) {
            assertEquals(0, attachCalls[0]);
        }

        try {
            ChatStreamRecovery.runWithReattach(
                    "",
                    false,
                    onEv -> {
                        onEv.accept(json("{\"type\":\"stream_start\",\"stream_id\":\"st_err\"}"));
                        throw new ApiException(429, "RATE_LIMIT", "Too many requests");
                    },
                    (sid, onEv) -> { attachCalls[0]++; return json("{\"type\":\"idle\"}"); },
                    ev -> {},
                    () -> {},
                    () -> false,
                    new long[]{0L},
                    ms -> {});
            fail("expected provider 429 error to throw without reattach");
        } catch (ApiException expected) {
            assertEquals(429, expected.getStatus());
            assertEquals(0, attachCalls[0]);
        }
    }

    @Test public void shouldAbortBeforeStartSkipsStarterAndStreamCancelledNeverReattaches() throws Exception {
        int[] startCalls = {0};
        int[] attachCalls = {0};
        ChatStreamRecovery.Result aborted = ChatStreamRecovery.runWithReattach(
                "",
                false,
                onEv -> { startCalls[0]++; return json("{\"type\":\"done\"}"); },
                (sid, onEv) -> { attachCalls[0]++; return json("{\"type\":\"idle\"}"); },
                ev -> {},
                () -> {},
                () -> true,
                new long[]{0L},
                ms -> {});
        assertEquals(0, startCalls[0]);
        assertEquals(0, attachCalls[0]);
        assertNotNull(aborted.terminal);
        assertFalse(aborted.reattached);
        assertFalse(aborted.needsHistorySync);

        try {
            ChatStreamRecovery.runWithReattach(
                    "",
                    false,
                    onEv -> {
                        onEv.accept(json("{\"type\":\"stream_start\",\"stream_id\":\"st_cancel\"}"));
                        throw new ApiException(0, "STREAM_CANCELLED", "Stream cancelled");
                    },
                    (sid, onEv) -> { attachCalls[0]++; return json("{\"type\":\"idle\"}"); },
                    ev -> {},
                    () -> {},
                    () -> false,
                    new long[]{0L},
                    ms -> {});
            fail("expected STREAM_CANCELLED to throw without reattach");
        } catch (ApiException expected) {
            assertEquals("STREAM_CANCELLED", expected.getCode());
            assertEquals(0, attachCalls[0]);
        }
    }
}
