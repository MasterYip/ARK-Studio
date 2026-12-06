package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import static org.junit.Assert.assertEquals;

public final class HomeBoardCompactFormatTest {

    @Test
    public void needsColumnsAndRatiosMatchCompactBoardRules() {
        assertEquals(3, HomeBoardCompactFormat.needsColumns(true, 360));
        assertEquals(2, HomeBoardCompactFormat.needsColumns(false, 390));
        assertEquals(3, HomeBoardCompactFormat.needsColumns(false, 800));

        assertEquals("0", HomeBoardCompactFormat.formatRatio(0, 0));
        assertEquals("40", HomeBoardCompactFormat.formatRatio(0, 40));
        assertEquals("40", HomeBoardCompactFormat.formatRatio(40, 40));
        assertEquals("3/40", HomeBoardCompactFormat.formatRatio(3, 40));
    }

    @Test
    public void compactTelemetryKpisFormatCleanlyAcrossDomains() throws Exception {
        JSONObject pulseJson = new JSONObject()
                .put("agents", new JSONObject().put("running", 3).put("waiting", 1).put("errored", 0).put("total", 6))
                .put("token_series", new JSONObject()
                        .put("window_min", 60)
                        .put("sessions", new JSONArray()
                                .put(new JSONObject().put("id", "s1").put("title", "A").put("tokens_1h", 26_800_000L))))
                .put("gpu", new JSONObject().put("configured", true).put("running", 6).put("queued", 0)
                        .put("free_gpus", 99).put("total_gpus", 256))
                .put("devices", new JSONObject().put("online", 4).put("stale", 1).put("offline", 0).put("total", 39));
        HomePulseModel pulse = HomePulseModel.parse(pulseJson);

        assertEquals("3 跑 · 1 待 · 26.8M",
                HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, true));
        assertEquals("3 run · 1 wait · 26.8M",
                HomeBoardCompactFormat.agentsKpi(pulse.agents, pulse.tokenSeries, false));
        assertEquals("跑 6 · 空 99/256",
                HomeBoardCompactFormat.gpuKpi(pulse.gpu, true));
        assertEquals("4/39 在线 · 1 滞",
                HomeBoardCompactFormat.devicesKpi(pulse.devices, true));
    }
}
