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
}
