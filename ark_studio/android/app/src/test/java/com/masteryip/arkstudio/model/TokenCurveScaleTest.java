/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.Map;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotEquals;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

/** Unit tests for {@link TokenCurveScale} (T-0584 desktop parity, scope cycling & 3d fallback). */
public class TokenCurveScaleTest {

    @Test
    public void mobileScopeCyclingAndNormalization() {
        assertEquals("6h", TokenCurveScale.normalizeMobileScope(null));
        assertEquals("6h", TokenCurveScale.normalizeMobileScope(""));
        assertEquals("6h", TokenCurveScale.normalizeMobileScope("1h"));
        assertEquals("6h", TokenCurveScale.normalizeMobileScope("30d"));
        assertEquals("3d", TokenCurveScale.normalizeMobileScope(" 3D "));

        assertEquals("24h", TokenCurveScale.nextMobileScope("6h"));
        assertEquals("3d", TokenCurveScale.nextMobileScope("24h"));
        assertEquals("7d", TokenCurveScale.nextMobileScope("3d"));
        assertEquals("6h", TokenCurveScale.nextMobileScope("7d"));
        assertEquals("24h", TokenCurveScale.nextMobileScope("bogus"));

        assertEquals(0, TokenCurveScale.mobileScopeIndex("6h"));
        assertEquals(1, TokenCurveScale.mobileScopeIndex("24h"));
        assertEquals(2, TokenCurveScale.mobileScopeIndex("3d"));
        assertEquals(3, TokenCurveScale.mobileScopeIndex("7d"));

        assertEquals(360, TokenCurveScale.windowMinutes("6h"));
        assertEquals(1440, TokenCurveScale.windowMinutes("24h"));
        assertEquals(4320, TokenCurveScale.windowMinutes("3d"));
        assertEquals(10080, TokenCurveScale.windowMinutes("7d"));
        assertEquals("3d", TokenCurveScale.labelFromMinutes(4320));
        assertEquals("7d", TokenCurveScale.labelFromMinutes(10080));
    }

    @Test
    public void yAxisTightScaleMatchesDesktopWebModel() {
        assertEquals("0", TokenCurveScale.fmtAxisTokens(0L));
        assertEquals("500k", TokenCurveScale.fmtAxisTokens(500_000L));
        assertEquals("2.5M", TokenCurveScale.fmtAxisTokens(2_500_000L));
        assertEquals("5M", TokenCurveScale.fmtAxisTokens(5_000_000L));
        assertEquals("1.5G", TokenCurveScale.fmtAxisTokens(1_500_000_000L));

        TokenCurveScale.YScale zero = TokenCurveScale.yAxisTicks(0L);
        assertEquals(1L, zero.scaleMax);
        assertEquals(1, zero.ticks.size());
        assertEquals("0", zero.ticks.get(0).label);

        TokenCurveScale.YScale tight = TokenCurveScale.yAxisTicks(63_100_000L);
        assertEquals(70_000_000L, tight.scaleMax);
        assertEquals(3, tight.ticks.size());
        assertEquals("0", tight.ticks.get(0).label);
        assertEquals("35M", tight.ticks.get(1).label);
        assertEquals("70M", tight.ticks.get(2).label);

        TokenCurveScale.YScale exact = TokenCurveScale.yAxisTicks(2_000_000L);
        assertEquals(2_000_000L, exact.scaleMax);
        assertEquals("1M", exact.ticks.get(1).label);
        assertEquals("2M", exact.ticks.get(2).label);
    }

    @Test
    public void xAxisTicksMatchCompactAndWideDesktopSpecs() {
        List<TokenCurveScale.XTick> t6Compact = TokenCurveScale.xAxisTicks("6h", "现在", true);
        assertEquals(3, t6Compact.size());
        assertEquals("-6h", t6Compact.get(0).label);
        assertEquals("-3h", t6Compact.get(1).label);
        assertEquals("现在", t6Compact.get(2).label);

        List<TokenCurveScale.XTick> t24Wide = TokenCurveScale.xAxisTicks("24h", "now", false);
        assertEquals(5, t24Wide.size());
        assertEquals("-24h", t24Wide.get(0).label);
        assertEquals("-18h", t24Wide.get(1).label);
        assertEquals("-12h", t24Wide.get(2).label);
        assertEquals("-6h", t24Wide.get(3).label);
        assertEquals("now", t24Wide.get(4).label);

        List<TokenCurveScale.XTick> t3d = TokenCurveScale.xAxisTicks("3d", "现在", true);
        assertEquals(4, t3d.size());
        assertEquals("-3d", t3d.get(0).label);
        assertEquals("-2d", t3d.get(1).label);
        assertEquals("-1d", t3d.get(2).label);
        assertEquals("现在", t3d.get(3).label);

        List<TokenCurveScale.XTick> t7Compact = TokenCurveScale.xAxisTicks("7d", "现在", true);
        assertEquals(3, t7Compact.size());
        assertEquals("-7d", t7Compact.get(0).label);
        assertEquals("-3.5d", t7Compact.get(1).label);
        assertEquals("现在", t7Compact.get(2).label);
    }

    @Test
    public void monotoneSlopesPreserveFlatBaselineAndPreventOvershoot() {
        float[] xs = {0f, 50f, 100f, 150f, 200f};
        float[] ys = {100f, 0f, 100f, 100f, 50f};
        float[] m = TokenCurveScale.monotoneSlopes(xs, ys);
        assertEquals(5, m.length);
        // Flat baseline stretch (index 2 -> 3) must have zero tangents at both ends.
        assertEquals(0f, m[2], 1e-5f);
        assertEquals(0f, m[3], 1e-5f);
        // Check every cubic control point remains strictly bounded within [min(y0,y1), max(y0,y1)].
        for (int k = 0; k < xs.length - 1; k++) {
            float dx = (xs[k + 1] - xs[k]) / 3f;
            float lo = Math.min(ys[k], ys[k + 1]);
            float hi = Math.max(ys[k], ys[k + 1]);
            float cp1y = ys[k] + m[k] * dx;
            float cp2y = ys[k + 1] - m[k + 1] * dx;
            assertTrue("cp1y out of range at " + k + ": " + cp1y, cp1y >= lo - 1e-3f && cp1y <= hi + 1e-3f);
            assertTrue("cp2y out of range at " + k + ": " + cp2y, cp2y >= lo - 1e-3f && cp2y <= hi + 1e-3f);
        }
    }

    @Test
    public void slice7dTo3dKeepsTrailing72HoursAndDropsStaleSessions() {
        long[] tot7d = new long[84];
        long[] oldOnly = new long[84];
        long[] recent = new long[84];
        oldOnly[10] = 500_000L;
        tot7d[10] = 500_000L;
        recent[80] = 200_000L;
        recent[83] = 300_000L;
        tot7d[80] = 200_000L;
        tot7d[83] = 300_000L;

        HomePulseModel.TokenSessionSeries sOld = new HomePulseModel.TokenSessionSeries(
                "s-old", "Old Task", "stopped", false, 0, 1, 500_000L, 500_000L, oldOnly);
        HomePulseModel.TokenSessionSeries sRecent = new HomePulseModel.TokenSessionSeries(
                "s-rec", "Recent Task", "idle", false, 0, 2, 500_000L, 500_000L, recent);
        HomePulseModel.TokenSeries ts7d = new HomePulseModel.TokenSeries(
                10080, 120, tot7d, Arrays.asList(sOld, sRecent));

        assertTrue(TokenCurveScale.isExpectedWindow(ts7d, "7d"));
        assertFalse(TokenCurveScale.isExpectedWindow(ts7d, "3d"));

        HomePulseModel.TokenSeries ts3d = TokenCurveScale.slice7dTo3d(ts7d);
        assertEquals(4320, ts3d.windowMin);
        assertEquals(120, ts3d.bucketMin);
        assertEquals(36, ts3d.buckets.length);
        assertEquals(500_000L, ts3d.totalInWindow());
        assertEquals(1, ts3d.sessions.size());
        assertEquals("s-rec", ts3d.sessions.get(0).id);
        assertEquals(36, ts3d.sessions.get(0).buckets.length);
        assertEquals(500_000L, ts3d.sessions.get(0).tokens1h);
        assertTrue(TokenCurveScale.isExpectedWindow(ts3d, "3d"));
    }

    @Test
    public void selectCurveSeriesRanksStrictlyByWindowTokensSoRunningNeverCrowdsOutHistorical() {
        List<HomePulseModel.TokenSessionSeries> all = new ArrayList<>();
        // 8 currently running sessions with modest window usage (100k..800k)
        for (int i = 0; i < 8; i++) {
            long v = (i + 1) * 100_000L;
            all.add(new HomePulseModel.TokenSessionSeries(
                    "s-run-" + i, "Live " + i, "running", false, 0, i % 8, v, v, new long[]{v / 2, v / 2}));
        }
        // High-consumption historical/stopped/errored sessions in the same window
        all.add(new HomePulseModel.TokenSessionSeries(
                "s-hist-heavy", "Historical Heavy", "stopped", false, 0, 1, 9_000_000L, 9_000_000L, new long[]{0, 9_000_000L}));
        all.add(new HomePulseModel.TokenSessionSeries(
                "s-done-mid", "Completed Task", "done", false, 0, 2, 3_500_000L, 3_500_000L, new long[]{3_500_000L, 0}));
        all.add(new HomePulseModel.TokenSessionSeries(
                "s-err-mid", "Errored Task", "error", false, 0, 3, 2_000_000L, 2_000_000L, new long[]{1_000_000L, 1_000_000L}));
        all.add(new HomePulseModel.TokenSessionSeries(
                "s-zero", "Idle Zero", "stopped", false, 0, 4, 0L, 0L, new long[]{0L, 0L}));

        HomePulseModel.TokenSeries ts = new HomePulseModel.TokenSeries(
                1440, 15, new long[]{6_300_000L, 11_800_000L}, all, 11, 8);
        HomePulseModel.TokenSeries selected = TokenCurveScale.selectCurveSeries(ts, true);
        assertEquals(11, selected.sessions.size()); // All 8 running + 3 non-zero historical kept (zero dropped)
        assertEquals(11, selected.sessionCount);
        assertEquals(8, selected.runningCount);
        assertEquals("s-hist-heavy", selected.sessions.get(0).id);
        assertEquals("s-done-mid", selected.sessions.get(1).id);
        assertEquals("s-err-mid", selected.sessions.get(2).id);
        assertEquals("s-run-7", selected.sessions.get(3).id);

        List<HomePulseModel.TokenSessionSeries> timeline = TokenCurveScale.selectTimelineSessions(ts);
        assertEquals(11, timeline.size());
        assertEquals("s-hist-heavy", timeline.get(0).id);
        assertEquals(11_800_000L, TokenCurveScale.computeRawPeak(selected));
    }

    @Test
    public void multiWindowEndpointContractBuildsPathsAndParsesBatchAndSingleResponses() throws Exception {
        assertEquals("/api/runtime/token-series?project=all&windows=6h,24h,3d,7d",
                TokenCurveScale.tokenSeriesBatchPath("prj_123", true));
        assertEquals("/api/runtime/token-series?project=prj_123&windows=6h,24h,3d,7d",
                TokenCurveScale.tokenSeriesBatchPath("prj_123", false));
        assertEquals("/api/runtime/token-series?project=all&pulse_window=3d",
                TokenCurveScale.tokenSeriesSinglePath("prj_123", true, "3d"));

        JSONObject batchResp = new JSONObject().put("windows", new JSONObject()
                .put("6h", new JSONObject().put("window_min", 360).put("bucket_min", 5)
                        .put("session_count", 4).put("running_count", 1)
                        .put("buckets", new JSONArray().put(1000).put(2000)))
                .put("24h", new JSONObject().put("window_min", 1440).put("bucket_min", 15)
                        .put("buckets", new JSONArray().put(5000)))
                .put("3d", new JSONObject().put("window_min", 4320).put("bucket_min", 60)
                        .put("buckets", new JSONArray().put(9000)))
                .put("7d", new JSONObject().put("window_min", 10080).put("bucket_min", 120)
                        .put("buckets", new JSONArray().put(20000)))
                .put("bogus", new JSONObject().put("window_min", 60)));
        Map<String, HomePulseModel.TokenSeries> parsed = TokenCurveScale.parseTokenSeriesResponse(batchResp, null);
        assertEquals(4, parsed.size());
        assertEquals(3000L, parsed.get("6h").totalInWindow());
        assertEquals(4, parsed.get("6h").sessionCount);
        assertEquals(1, parsed.get("6h").runningCount);
        assertEquals(9000L, parsed.get("3d").totalInWindow());
        assertEquals(20000L, parsed.get("7d").totalInWindow());

        JSONObject singleResp = new JSONObject().put("token_series", new JSONObject()
                .put("window_label", "24h").put("window_min", 1440).put("bucket_min", 15)
                .put("buckets", new JSONArray().put(7777)));
        Map<String, HomePulseModel.TokenSeries> singleParsed =
                TokenCurveScale.parseTokenSeriesResponse(singleResp, "24h");
        assertNotNull(singleParsed.get("24h"));
        assertEquals(7777L, singleParsed.get("24h").totalInWindow());

        // Mismatched legacy 1h fallback for 3d is rejected
        JSONObject mismatched = new JSONObject().put("token_series", new JSONObject()
                .put("window_min", 60).put("bucket_min", 1));
        assertTrue(TokenCurveScale.parseTokenSeriesResponse(mismatched, "3d").isEmpty());
    }

    @Test
    public void selectHighlightIndicesMatchesDesktopDecluttering() {
        assertArrayEquals(new int[]{1, 3}, TokenCurveScale.selectHighlightIndices(new long[]{0, 10, 0, 20, 0}));

        long[] hiRes = new long[60];
        hiRes[12] = 500;
        hiRes[20] = 9000;
        hiRes[55] = 1200;
        assertArrayEquals(new int[]{20, 55}, TokenCurveScale.selectHighlightIndices(hiRes));

        assertArrayEquals(new int[0], TokenCurveScale.selectHighlightIndices(new long[60]));
        assertEquals(0, TokenCurveScale.selectCurveSeries(
                new HomePulseModel.TokenSeries(360, 5, new long[0], Collections.emptyList()), true).sessions.size());
    }

    @Test
    public void detectsLegacyTokenSeriesUnsupportedStatusesIncludingMobileScope403() {
        assertTrue(TokenCurveScale.isTokenSeriesUnsupportedStatus(404, "NOT_FOUND"));
        assertTrue(TokenCurveScale.isTokenSeriesUnsupportedStatus(405, "METHOD_NOT_ALLOWED"));
        assertTrue(TokenCurveScale.isTokenSeriesUnsupportedStatus(403, "MOBILE_SCOPE"));
        assertFalse(TokenCurveScale.isTokenSeriesUnsupportedStatus(403, "PROJECT_FORBIDDEN"));
        assertFalse(TokenCurveScale.isTokenSeriesUnsupportedStatus(401, "AUTH_REQUIRED"));
        assertFalse(TokenCurveScale.isTokenSeriesUnsupportedStatus(500, "INTERNAL"));
        assertFalse(TokenCurveScale.isTokenSeriesUnsupportedStatus(0, "NETWORK"));
    }

    @Test
    public void curvePrefsParseClampsDefaultsAndRoundTrips() throws Exception {
        TokenCurveScale.CurvePrefs def = TokenCurveScale.CurvePrefs.parse(null);
        assertEquals(0.0, def.smoothing, 1e-9);
        assertEquals("linear", def.yScale);
        assertEquals("monotone", def.curveStyle);
        assertTrue(def.showTotal);
        assertEquals(8, def.maxLines);
        assertEquals("6h", def.defaultWindow);

        JSONObject raw = new JSONObject()
                .put("smoothing", 1.5)
                .put("y_scale", "SQRT")
                .put("curve_style", "linear")
                .put("show_total", false)
                .put("max_lines", 99)
                .put("default_window", "3d");
        TokenCurveScale.CurvePrefs parsed = TokenCurveScale.CurvePrefs.parse(raw);
        assertEquals(0.95, parsed.smoothing, 1e-9);
        assertEquals("sqrt", parsed.yScale);
        assertEquals("linear", parsed.curveStyle);
        assertFalse(parsed.showTotal);
        assertEquals(12, parsed.maxLines);
        assertEquals("3d", parsed.defaultWindow);

        JSONObject json = parsed.toJson();
        assertEquals(0.95, json.getDouble("smoothing"), 1e-9);
        assertEquals("sqrt", json.getString("y_scale"));
        assertEquals("linear", json.getString("curve_style"));
        assertFalse(json.getBoolean("show_total"));
        assertEquals(12, json.getInt("max_lines"));
        assertEquals("3d", json.getString("default_window"));

        TokenCurveScale.CurvePrefs low = TokenCurveScale.CurvePrefs.parse(
                new JSONObject().put("smoothing", -0.5).put("max_lines", 1).put("y_scale", "unknown"));
        assertEquals(0.0, low.smoothing, 1e-9);
        assertEquals(3, low.maxLines);
        assertEquals("linear", low.yScale);
    }

    @Test
    public void emaSmoothingAndNonLinearYScaleMatchWebNumericContract() {
        // Exact EMA: s[0]=x[0], s[i]=a*s[i-1]+(1-a)*x[i]
        double[] raw = TokenCurveScale.smoothBuckets(new long[]{0, 100, 0, 0}, 0.0);
        assertArrayEquals(new double[]{0, 100, 0, 0}, raw, 1e-9);
        double[] ema = TokenCurveScale.smoothBuckets(new long[]{0, 100, 0, 0}, 0.5);
        assertArrayEquals(new double[]{0.0, 50.0, 25.0, 12.5}, ema, 1e-9);

        // Linear / sqrt / log1p Y-axis normalization
        assertEquals(0.25f, TokenCurveScale.transformY(25.0, 100.0, "linear"), 1e-5f);
        assertEquals(0.5f, TokenCurveScale.transformY(25.0, 100.0, "sqrt"), 1e-5f);
        double expectedLog = Math.log1p(1_000_000.0) / Math.log1p(60_000_000.0);
        assertEquals((float) expectedLog, TokenCurveScale.transformY(1_000_000.0, 60_000_000.0, "log"), 1e-5f);

        // Inverse Y-axis midpoint tick values for linear / sqrt / log
        TokenCurveScale.YScale linScale = TokenCurveScale.yAxisTicks(100_000L, "linear");
        assertEquals(50_000.0, linScale.ticks.get(1).value, 1e-3);
        TokenCurveScale.YScale sqrtScale = TokenCurveScale.yAxisTicks(100_000L, "sqrt");
        assertEquals(25_000.0, sqrtScale.ticks.get(1).value, 1e-3);
        assertEquals("25k", sqrtScale.ticks.get(1).label);
        TokenCurveScale.YScale logScale = TokenCurveScale.yAxisTicks(60_000_000L, "log");
        double wantLogMid = Math.expm1(0.5 * Math.log1p(60_000_000.0));
        assertEquals(wantLogMid, logScale.ticks.get(1).value, 1.0);
        assertEquals(TokenCurveScale.fmtAxisTokens(wantLogMid), logScale.ticks.get(1).label);

        // computeRawPeak honors showTotal=false & smoothing
        HomePulseModel.TokenSessionSeries s1 = new HomePulseModel.TokenSessionSeries(
                "s1", "A", "running", false, 0, 0, 100, 100, new long[]{0, 100, 0});
        HomePulseModel.TokenSessionSeries s2 = new HomePulseModel.TokenSessionSeries(
                "s2", "B", "running", false, 0, 1, 80, 80, new long[]{0, 80, 0});
        HomePulseModel.TokenSeries ts = new HomePulseModel.TokenSeries(
                360, 15, new long[]{0, 180, 0}, Arrays.asList(s1, s2));
        assertEquals(180L, TokenCurveScale.computeRawPeak(ts, TokenCurveScale.CurvePrefs.DEFAULT));
        TokenCurveScale.CurvePrefs noTotalSmooth = new TokenCurveScale.CurvePrefs(
                0.5, "sqrt", "monotone", false, 8, "6h");
        assertEquals(50L, TokenCurveScale.computeRawPeak(ts, noTotalSmooth));
    }

    @Test
    public void curvePrefsToJsonChangesForAllSixParameters() {
        String base = TokenCurveScale.CurvePrefs.DEFAULT.toJson().toString();
        assertNotEquals(base, new TokenCurveScale.CurvePrefs(0.5, "linear", "monotone", true, 8, "6h").toJson().toString());
        assertNotEquals(base, new TokenCurveScale.CurvePrefs(0.0, "log", "monotone", true, 8, "6h").toJson().toString());
        assertNotEquals(base, new TokenCurveScale.CurvePrefs(0.0, "linear", "linear", true, 8, "6h").toJson().toString());
        assertNotEquals(base, new TokenCurveScale.CurvePrefs(0.0, "linear", "monotone", false, 8, "6h").toJson().toString());
        assertNotEquals(base, new TokenCurveScale.CurvePrefs(0.0, "linear", "monotone", true, 6, "6h").toJson().toString());
        assertNotEquals(base, new TokenCurveScale.CurvePrefs(0.0, "linear", "monotone", true, 8, "24h").toJson().toString());
    }
}
