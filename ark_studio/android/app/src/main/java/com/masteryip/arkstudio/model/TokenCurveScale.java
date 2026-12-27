/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONObject;

import java.io.UnsupportedEncodingException;
import java.net.URLEncoder;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Pure-Java scale, axis-tick, monotone-curve, scope-cycling, multi-window endpoint contract, and
 * legacy-3d-slicing logic for the mobile Token monitoring curve (T-0584 / T-0588), keeping numeric
 * parity with desktop Web {@code home-widgets-model.js} and {@code widget-curves.js}.
 */
public final class TokenCurveScale {
    public static final String[] MOBILE_SCOPES = {"6h", "24h", "3d", "7d"};
    public static final String DEFAULT_MOBILE_SCOPE = "6h";
    public static final String MOBILE_SCOPES_CSV = "6h,24h,3d,7d";
    public static final int MAX_CURVE_LINES = 8;
    public static final int MIN_CURVE_LINES = 3;
    public static final int MAX_CURVE_LINES_CAP = 12;
    public static final int MAX_LEGEND_SESSIONS = 16;
    public static final String Y_LINEAR = "linear", Y_SQRT = "sqrt", Y_LOG = "log";
    public static final String STYLE_MONOTONE = "monotone", STYLE_LINEAR = "linear";

    /** Account-synced Token curve preferences ({@code prefs.token_curve}, T-1059). */
    public static final class CurvePrefs {
        public static final CurvePrefs DEFAULT = new CurvePrefs(
                0.0, Y_LINEAR, STYLE_MONOTONE, true, MAX_CURVE_LINES, DEFAULT_MOBILE_SCOPE);

        public final double smoothing;
        public final String yScale;
        public final String curveStyle;
        public final boolean showTotal;
        public final int maxLines;
        public final String defaultWindow;

        public CurvePrefs(double smoothing, String yScale, String curveStyle,
                boolean showTotal, int maxLines, String defaultWindow) {
            this.smoothing = clampSmoothing(smoothing);
            this.yScale = normalizeYScale(yScale);
            this.curveStyle = normalizeCurveStyle(curveStyle);
            this.showTotal = showTotal;
            this.maxLines = Math.max(MIN_CURVE_LINES, Math.min(MAX_CURVE_LINES_CAP, maxLines));
            this.defaultWindow = normalizeMobileScope(defaultWindow);
        }

        public static CurvePrefs parse(JSONObject o) {
            if (o == null) return DEFAULT;
            return new CurvePrefs(
                    o.has("smoothing") ? o.optDouble("smoothing", 0.0) : 0.0,
                    o.optString("y_scale", Y_LINEAR),
                    o.optString("curve_style", STYLE_MONOTONE),
                    !o.has("show_total") || o.optBoolean("show_total", true),
                    o.has("max_lines") ? o.optInt("max_lines", MAX_CURVE_LINES) : MAX_CURVE_LINES,
                    o.optString("default_window", DEFAULT_MOBILE_SCOPE));
        }

        public JSONObject toJson() {
            JSONObject o = new JSONObject();
            try {
                o.put("smoothing", Math.round(smoothing * 100.0) / 100.0)
                        .put("y_scale", yScale)
                        .put("curve_style", curveStyle)
                        .put("show_total", showTotal)
                        .put("max_lines", maxLines)
                        .put("default_window", defaultWindow);
            } catch (org.json.JSONException ignored) {}
            return o;
        }
    }

    public static double clampSmoothing(double raw) {
        return Double.isFinite(raw) ? Math.max(0.0, Math.min(0.95, raw)) : 0.0;
    }

    public static String normalizeYScale(String raw) {
        if (raw == null) return Y_LINEAR;
        String s = raw.trim().toLowerCase(Locale.ROOT);
        if (Y_SQRT.equals(s)) return Y_SQRT;
        if (Y_LOG.equals(s)) return Y_LOG;
        return Y_LINEAR;
    }

    public static String normalizeCurveStyle(String raw) {
        return raw != null && STYLE_LINEAR.equals(raw.trim().toLowerCase(Locale.ROOT))
                ? STYLE_LINEAR : STYLE_MONOTONE;
    }

    /** Applies causal EMA smoothing {@code s[i] = a*s[i-1] + (1-a)*x[i]} (1:1 with Web T-1059). */
    public static double[] smoothBuckets(long[] buckets, double smoothing) {
        if (buckets == null || buckets.length == 0) return new double[0];
        double a = clampSmoothing(smoothing);
        double[] out = new double[buckets.length];
        out[0] = Math.max(0L, buckets[0]);
        for (int i = 1; i < buckets.length; i++) {
            double x = Math.max(0L, buckets[i]);
            out[i] = a <= 0.0 ? x : (a * out[i - 1] + (1.0 - a) * x);
        }
        return out;
    }

    /** Maps a non-negative token value to {@code [0, 1]} using {@code linear|sqrt|log} (T-1059). */
    public static float transformY(double value, double scaleMax, String yScale) {
        double v = Math.max(0.0, Double.isFinite(value) ? value : 0.0);
        double m = Math.max(1.0, Double.isFinite(scaleMax) ? scaleMax : 1.0);
        String ys = normalizeYScale(yScale);
        double ratio;
        if (Y_SQRT.equals(ys)) ratio = Math.sqrt(v) / Math.sqrt(m);
        else if (Y_LOG.equals(ys)) ratio = Math.log1p(v) / Math.log1p(m);
        else ratio = v / m;
        return (float) Math.min(1.0, Math.max(0.0, ratio));
    }

    private static final double[] TIGHT_STEPS = {
            1.0, 1.2, 1.5, 2.0, 2.5, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10.0
    };

    private TokenCurveScale() {}

    /** One Y-axis tick (bottom=0f, mid=0.5f, top=1f). */
    public static final class YTick {
        public final double value;
        public final float ratio;
        public final String label;

        public YTick(double value, float ratio, String label) {
            this.value = value;
            this.ratio = ratio;
            this.label = label;
        }
    }

    /** Computed Y-axis ceiling and ticks matching {@code curveYAxisTicks(..., { tight: true })}. */
    public static final class YScale {
        public final long scaleMax;
        public final List<YTick> ticks;

        public YScale(long scaleMax, List<YTick> ticks) {
            this.scaleMax = Math.max(1L, scaleMax);
            this.ticks = Collections.unmodifiableList(ticks);
        }
    }

    /** One X-axis time tick at fractional horizontal position {@code pos} in {@code [0, 1]}. */
    public static final class XTick {
        public final float pos;
        public final String label;

        public XTick(float pos, String label) {
            this.pos = pos;
            this.label = label;
        }
    }

    /** Normalizes any saved/raw string into one of the 4 mobile cycle scopes ({@code 6h/24h/3d/7d}). */
    public static String normalizeMobileScope(String raw) {
        if (raw == null) return DEFAULT_MOBILE_SCOPE;
        String s = raw.trim().toLowerCase(Locale.ROOT);
        for (String candidate : MOBILE_SCOPES) {
            if (candidate.equals(s)) return candidate;
        }
        return DEFAULT_MOBILE_SCOPE;
    }

    /** Advances the mobile curve scope along {@code 6h → 24h → 3d → 7d → 6h}. */
    public static String nextMobileScope(String current) {
        String norm = normalizeMobileScope(current);
        for (int i = 0; i < MOBILE_SCOPES.length; i++) {
            if (MOBILE_SCOPES[i].equals(norm)) {
                return MOBILE_SCOPES[(i + 1) % MOBILE_SCOPES.length];
            }
        }
        return DEFAULT_MOBILE_SCOPE;
    }

    /** Returns {@code 0..3} index within {@link #MOBILE_SCOPES} for the scope-pill dots. */
    public static int mobileScopeIndex(String scope) {
        String norm = normalizeMobileScope(scope);
        for (int i = 0; i < MOBILE_SCOPES.length; i++) {
            if (MOBILE_SCOPES[i].equals(norm)) return i;
        }
        return 0;
    }

    /** Returns the canonical duration in minutes for any supported ARK pulse window label. */
    public static int windowMinutes(String scope) {
        if (scope == null) return 60;
        switch (scope.trim().toLowerCase(Locale.ROOT)) {
            case "6h": return 360;
            case "24h": return 1440;
            case "3d": return 4320;
            case "7d": return 10080;
            case "30d": return 43200;
            default: return 60;
        }
    }

    /** Maps a duration in minutes back to its canonical pulse window label. */
    public static String labelFromMinutes(int minutes) {
        if (minutes >= 43200) return "30d";
        if (minutes >= 10080) return "7d";
        if (minutes >= 4320) return "3d";
        if (minutes >= 1440) return "24h";
        if (minutes >= 360) return "6h";
        return "1h";
    }

    /** Returns {@code true} when {@code ts} matches the duration of {@code requestedScope}. */
    public static boolean isExpectedWindow(HomePulseModel.TokenSeries ts, String requestedScope) {
        if (ts == null) return false;
        int expected = windowMinutes(requestedScope);
        return Math.abs(ts.windowMin - expected) <= 1;
    }

    /** Builds the lightweight batch endpoint path {@code /api/runtime/token-series?project=...&windows=...}. */
    public static String tokenSeriesBatchPath(String projectId, boolean allProjects) {
        return buildTokenSeriesPath(projectId, allProjects, "windows=" + MOBILE_SCOPES_CSV);
    }

    /** Builds the lightweight single-window endpoint path {@code /api/runtime/token-series?project=...&pulse_window=...}. */
    public static String tokenSeriesSinglePath(String projectId, boolean allProjects, String scope) {
        return buildTokenSeriesPath(projectId, allProjects, "pulse_window=" + normalizeMobileScope(scope));
    }

    /**
     * Returns {@code true} when an error response from {@code GET /api/runtime/token-series}
     * indicates an un-upgraded legacy server (404/405, or 403 {@code MOBILE_SCOPE} from
     * pre-T-0588 {@code guardMobile} before routing).
     */
    public static boolean isTokenSeriesUnsupportedStatus(int status, String code) {
        if (status == 404 || status == 405) return true;
        return status == 403 && "MOBILE_SCOPE".equals(code);
    }

    private static String buildTokenSeriesPath(String projectId, boolean allProjects, String windowParam) {
        String proj = allProjects ? "all" : (projectId == null ? "" : projectId.trim());
        if (proj.isEmpty()) {
            return "/api/runtime/token-series?" + windowParam;
        }
        try {
            return "/api/runtime/token-series?project=" + URLEncoder.encode(proj, "UTF-8") + "&" + windowParam;
        } catch (UnsupportedEncodingException e) {
            return "/api/runtime/token-series?project=" + proj + "&" + windowParam;
        }
    }

    /**
     * Parses a {@code GET /api/runtime/token-series} response supporting both multi-window
     * ({@code windows: {"6h": ..., "24h": ..., "3d": ..., "7d": ...}}) and single-window
     * ({@code token_series: {...}}) payloads. Only windows matching their expected duration are kept.
     */
    public static Map<String, HomePulseModel.TokenSeries> parseTokenSeriesResponse(
            JSONObject resp, String requestedScope) {
        Map<String, HomePulseModel.TokenSeries> out = new LinkedHashMap<>();
        if (resp == null) return out;
        JSONObject wins = resp.optJSONObject("windows");
        if (wins != null) {
            for (String sc : MOBILE_SCOPES) {
                JSONObject obj = wins.optJSONObject(sc);
                if (obj == null) continue;
                HomePulseModel.TokenSeries parsed = HomePulseModel.TokenSeries.parse(obj);
                if (isExpectedWindow(parsed, sc)) {
                    out.put(sc, parsed);
                }
            }
        }
        JSONObject single = resp.optJSONObject("token_series");
        if (single != null) {
            HomePulseModel.TokenSeries parsed = HomePulseModel.TokenSeries.parse(single);
            String label = single.optString("window_label", "");
            if (label.isEmpty()) {
                label = requestedScope != null && !requestedScope.isEmpty()
                        ? normalizeMobileScope(requestedScope)
                        : labelFromMinutes(parsed.windowMin);
            } else {
                label = normalizeMobileScope(label);
            }
            if (isExpectedWindow(parsed, label) && !out.containsKey(label)) {
                out.put(label, parsed);
            }
        }
        return out;
    }

    /** Comparator ranking ALL window sessions strictly by selected-window consumption descending (T-0588). */
    public static int compareWindowSessions(
            HomePulseModel.TokenSessionSeries a, HomePulseModel.TokenSessionSeries b) {
        if (a == b) return 0;
        if (a == null) return 1;
        if (b == null) return -1;
        if (b.tokens1h != a.tokens1h) {
            return Long.compare(b.tokens1h, a.tokens1h);
        }
        int ra = HomeBoardCompactFormat.isRunningAgentState(a.state) ? 1 : 0;
        int rb = HomeBoardCompactFormat.isRunningAgentState(b.state) ? 1 : 0;
        if (rb != ra) {
            return Integer.compare(rb, ra);
        }
        if (b.totalTokens != a.totalTokens) {
            return Long.compare(b.totalTokens, a.totalTokens);
        }
        String ida = a.id == null ? "" : a.id;
        String idb = b.id == null ? "" : b.id;
        return ida.compareTo(idb);
    }

    /**
     * Compatibility fallback for servers that do not yet recognize {@code pulse_window=3d}:
     * slices the trailing 72 hours (4320 min) of a {@code 7d} response and recomputes per-session
     * window totals (all sessions: running + historical, ranked by window consumption) so {@code 3d}
     * renders accurately immediately on older deployments.
     */
    public static HomePulseModel.TokenSeries slice7dTo3d(HomePulseModel.TokenSeries ts7d) {
        if (ts7d == null) {
            return new HomePulseModel.TokenSeries(4320, 120, new long[0], Collections.emptyList());
        }
        int bucketMin = ts7d.bucketMin > 0 ? ts7d.bucketMin : 120;
        int keep = Math.max(1, (int) Math.round(4320.0 / bucketMin));
        long[] slicedTotals = tailSlice(ts7d.buckets, keep);

        List<HomePulseModel.TokenSessionSeries> kept = new ArrayList<>();
        int runningCount = 0;
        for (HomePulseModel.TokenSessionSeries s : ts7d.sessions) {
            if (s == null) continue;
            long[] sb = tailSlice(s.buckets, keep);
            long sum = 0L;
            for (long v : sb) sum += v;
            boolean running = HomeBoardCompactFormat.isRunningAgentState(s.state);
            if (sum <= 0L && !running) {
                continue;
            }
            if (running) runningCount++;
            kept.add(new HomePulseModel.TokenSessionSeries(
                    s.id, s.title, s.state, s.stalled, s.childSessions,
                    s.colorIndex, s.totalTokens, sum, sb));
        }
        kept.sort(TokenCurveScale::compareWindowSessions);

        long totalSum = 0L;
        for (long v : slicedTotals) totalSum += v;
        if (totalSum == 0L && !kept.isEmpty()) {
            long[] recomputed = new long[keep];
            for (HomePulseModel.TokenSessionSeries s : kept) {
                int off = keep - s.buckets.length;
                for (int i = 0; i < s.buckets.length; i++) {
                    if (off + i >= 0 && off + i < keep) {
                        recomputed[off + i] += s.buckets[i];
                    }
                }
            }
            slicedTotals = recomputed;
        }
        return new HomePulseModel.TokenSeries(4320, bucketMin, slicedTotals, kept, kept.size(), runningCount);
    }

    private static long[] tailSlice(long[] src, int keep) {
        if (keep <= 0) return new long[0];
        if (src == null || src.length == 0) return new long[0];
        if (src.length <= keep) return src.clone();
        return Arrays.copyOfRange(src, src.length - keep, src.length);
    }

    /**
     * Selects curve sessions for the chosen window across ALL sessions (running + idle + done +
     * stopped + errored, T-0588): ranks strictly by selected-window token consumption descending so
     * live running sessions never crowd out high-volume historical sessions. Keeps up to
     * {@link #MAX_LEGEND_SESSIONS} sessions for the scrollable legend while preserving the full
     * window aggregate {@code ts.buckets} and {@code sessionCount}.
     */
    public static HomePulseModel.TokenSeries selectCurveSeries(HomePulseModel.TokenSeries ts, boolean compact) {
        if (ts == null) {
            return new HomePulseModel.TokenSeries(360, 5, new long[0], Collections.emptyList());
        }
        List<HomePulseModel.TokenSessionSeries> active = collectWindowSessions(ts);
        int droppedZero = Math.max(0, ts.sessions.size() - active.size());
        int totalMatched = Math.max(active.size(), ts.sessionCount - droppedZero);
        int runningCount = 0;
        for (HomePulseModel.TokenSessionSeries s : active) {
            if (HomeBoardCompactFormat.isRunningAgentState(s.state)) runningCount++;
        }
        runningCount = Math.max(ts.runningCount, runningCount);
        if (active.size() > MAX_LEGEND_SESSIONS) {
            active = new ArrayList<>(active.subList(0, MAX_LEGEND_SESSIONS));
        }
        return new HomePulseModel.TokenSeries(
                ts.windowMin, ts.bucketMin, ts.buckets, active, totalMatched, runningCount);
    }

    /**
     * Returns ALL sessions with traffic (or currently running) in the selected time window for the
     * Agents Timeline swimlane view, ranked by window token consumption descending (T-0588).
     */
    public static List<HomePulseModel.TokenSessionSeries> selectTimelineSessions(HomePulseModel.TokenSeries ts) {
        List<HomePulseModel.TokenSessionSeries> active = collectWindowSessions(ts);
        if (active.size() > MAX_LEGEND_SESSIONS) {
            return Collections.unmodifiableList(new ArrayList<>(active.subList(0, MAX_LEGEND_SESSIONS)));
        }
        return Collections.unmodifiableList(active);
    }

    private static List<HomePulseModel.TokenSessionSeries> collectWindowSessions(HomePulseModel.TokenSeries ts) {
        if (ts == null || ts.sessions.isEmpty()) return Collections.emptyList();
        List<HomePulseModel.TokenSessionSeries> active = new ArrayList<>(ts.sessions.size());
        for (HomePulseModel.TokenSessionSeries s : ts.sessions) {
            if (s == null) continue;
            boolean running = HomeBoardCompactFormat.isRunningAgentState(s.state);
            boolean hasData = s.tokens1h > 0L;
            if (!hasData) {
                for (long v : s.buckets) {
                    if (v > 0L) {
                        hasData = true;
                        break;
                    }
                }
            }
            if (!hasData && !running) continue;
            active.add(s);
        }
        active.sort(TokenCurveScale::compareWindowSessions);
        return active;
    }

    /**
     * Computes the raw peak across displayed sessions (and aggregate buckets when multi-session or
     * aggregate-only), matching desktop {@code widget-curves.js:buildCurveCanvas}.
     */
    public static long computeRawPeak(HomePulseModel.TokenSeries ts) {
        return computeRawPeak(ts, CurvePrefs.DEFAULT);
    }

    public static long computeRawPeak(HomePulseModel.TokenSeries ts, CurvePrefs prefs) {
        if (ts == null) return 0L;
        CurvePrefs p = prefs == null ? CurvePrefs.DEFAULT : prefs;
        double peak = 0.0;
        int limit = Math.min(p.maxLines, ts.sessions.size());
        boolean includeTotals = ts.sessions.isEmpty() || (p.showTotal && limit > 1);
        if (includeTotals) {
            for (double v : smoothBuckets(ts.buckets, p.smoothing)) if (v > peak) peak = v;
        }
        for (int i = 0; i < limit; i++) {
            HomePulseModel.TokenSessionSeries s = ts.sessions.get(i);
            if (s == null) continue;
            for (double v : smoothBuckets(s.buckets, p.smoothing)) if (v > peak) peak = v;
        }
        return (long) Math.ceil(peak);
    }

    /**
     * Tight rounded Y-axis ceiling ({@code [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 7, 8, 9, 10] × 10^n})
     * matching Web {@code niceTightScaleMax(peak)}.
     */
    public static long niceTightScaleMax(long peak) {
        if (peak <= 0L) return 1L;
        double v = (double) peak;
        int exp = (int) Math.floor(Math.log10(v));
        double pow10 = Math.pow(10.0, exp);
        double frac = v / pow10;
        double mult = 10.0;
        for (double step : TIGHT_STEPS) {
            if (frac <= step + 1e-9) {
                mult = step;
                break;
            }
        }
        return Math.max(1L, Math.round(mult * pow10));
    }

    /** Concise token axis tick formatter matching Web {@code fmtAxisTokens(n)}. */
    public static String fmtAxisTokens(double n) {
        double v = Math.max(0.0, Double.isFinite(n) ? n : 0.0);
        if (v == 0.0) return "0";
        if (v >= 1_000_000_000.0) return trimAxisNum(v / 1_000_000_000.0) + "G";
        if (v >= 1_000_000.0) return trimAxisNum(v / 1_000_000.0) + "M";
        if (v >= 1_000.0) return trimAxisNum(v / 1_000.0) + "k";
        return String.valueOf(Math.round(v));
    }

    public static String fmtAxisTokens(long n) {
        return fmtAxisTokens((double) Math.max(0L, n));
    }

    private static String trimAxisNum(double num) {
        if (num >= 100.0) return String.valueOf(Math.round(num));
        String s = String.format(Locale.US, "%.1f", num);
        return s.endsWith(".0") ? s.substring(0, s.length() - 2) : s;
    }

    /** Computes 3-level Y-axis ticks ({@code 0}, {@code mid}, {@code scaleMax}) with tight scaling. */
    public static YScale yAxisTicks(long rawPeak) {
        return yAxisTicks(rawPeak, Y_LINEAR);
    }

    /** Computes 3-level Y-axis ticks with inverse midpoint label for {@code linear|sqrt|log} (T-1059). */
    public static YScale yAxisTicks(long rawPeak, String yScale) {
        if (rawPeak <= 0L) {
            return new YScale(1L, Collections.singletonList(new YTick(0.0, 0f, "0")));
        }
        long scaleMax = niceTightScaleMax(rawPeak);
        String ys = normalizeYScale(yScale);
        double mid;
        if (Y_SQRT.equals(ys)) {
            double half = 0.5 * Math.sqrt((double) scaleMax);
            mid = half * half;
        } else if (Y_LOG.equals(ys)) {
            mid = Math.expm1(0.5 * Math.log1p((double) scaleMax));
        } else {
            mid = scaleMax / 2.0;
        }
        List<YTick> ticks = new ArrayList<>(3);
        ticks.add(new YTick(0.0, 0f, "0"));
        ticks.add(new YTick(mid, 0.5f, fmtAxisTokens(mid)));
        ticks.add(new YTick((double) scaleMax, 1f, fmtAxisTokens(scaleMax)));
        return new YScale(scaleMax, ticks);
    }

    /**
     * Computes X-axis time ticks matching desktop {@code curveXAxisTicks}. Compact phones get
     * 3 ticks for 1h/6h/24h/7d/30d and 4 evenly-spaced 24h ticks for 3d; wide screens get 5 ticks.
     */
    public static List<XTick> xAxisTicks(String scope, String nowLabel, boolean compact) {
        String now = (nowLabel == null || nowLabel.trim().isEmpty()) ? "now" : nowLabel;
        String win = scope == null ? DEFAULT_MOBILE_SCOPE : scope.trim().toLowerCase(Locale.ROOT);
        List<XTick> out = new ArrayList<>(5);
        switch (win) {
            case "1h":
                if (compact) {
                    out.add(new XTick(0f, "-1h"));
                    out.add(new XTick(0.5f, "-30m"));
                    out.add(new XTick(1f, now));
                } else {
                    out.add(new XTick(0f, "-1h"));
                    out.add(new XTick(0.25f, "-45m"));
                    out.add(new XTick(0.5f, "-30m"));
                    out.add(new XTick(0.75f, "-15m"));
                    out.add(new XTick(1f, now));
                }
                break;
            case "24h":
                if (compact) {
                    out.add(new XTick(0f, "-24h"));
                    out.add(new XTick(0.5f, "-12h"));
                    out.add(new XTick(1f, now));
                } else {
                    out.add(new XTick(0f, "-24h"));
                    out.add(new XTick(0.25f, "-18h"));
                    out.add(new XTick(0.5f, "-12h"));
                    out.add(new XTick(0.75f, "-6h"));
                    out.add(new XTick(1f, now));
                }
                break;
            case "3d":
                out.add(new XTick(0f, "-3d"));
                out.add(new XTick(1f / 3f, "-2d"));
                out.add(new XTick(2f / 3f, "-1d"));
                out.add(new XTick(1f, now));
                break;
            case "7d":
                if (compact) {
                    out.add(new XTick(0f, "-7d"));
                    out.add(new XTick(0.5f, "-3.5d"));
                    out.add(new XTick(1f, now));
                } else {
                    out.add(new XTick(0f, "-7d"));
                    out.add(new XTick(2f / 7f, "-5d"));
                    out.add(new XTick(0.5f, "-3.5d"));
                    out.add(new XTick(5f / 7f, "-2d"));
                    out.add(new XTick(1f, now));
                }
                break;
            case "30d":
                if (compact) {
                    out.add(new XTick(0f, "-30d"));
                    out.add(new XTick(0.5f, "-15d"));
                    out.add(new XTick(1f, now));
                } else {
                    out.add(new XTick(0f, "-30d"));
                    out.add(new XTick(8f / 30f, "-22d"));
                    out.add(new XTick(0.5f, "-15d"));
                    out.add(new XTick(22f / 30f, "-8d"));
                    out.add(new XTick(1f, now));
                }
                break;
            case "6h":
            default:
                if (compact) {
                    out.add(new XTick(0f, "-6h"));
                    out.add(new XTick(0.5f, "-3h"));
                    out.add(new XTick(1f, now));
                } else {
                    out.add(new XTick(0f, "-6h"));
                    out.add(new XTick(0.25f, "-4.5h"));
                    out.add(new XTick(0.5f, "-3h"));
                    out.add(new XTick(0.75f, "-1.5h"));
                    out.add(new XTick(1f, now));
                }
                break;
        }
        return Collections.unmodifiableList(out);
    }

    /**
     * Fritsch–Carlson monotone cubic Hermite tangents matching desktop {@code buildCurvePath}:
     * flat segments force zero tangent and the monotonicity circle ({@code a^2 + b^2 <= 9})
     * guarantees curves never overshoot above peaks or dip below the 0 baseline.
     */
    public static float[] monotoneSlopes(float[] xs, float[] ys) {
        int n = xs == null || ys == null ? 0 : Math.min(xs.length, ys.length);
        float[] m = new float[n];
        if (n < 2) return m;
        float[] h = new float[n - 1];
        float[] d = new float[n - 1];
        for (int k = 0; k < n - 1; k++) {
            h[k] = xs[k + 1] - xs[k];
            d[k] = h[k] > 0f ? (ys[k + 1] - ys[k]) / h[k] : 0f;
        }
        m[0] = d[0];
        m[n - 1] = d[n - 2];
        for (int k = 1; k < n - 1; k++) {
            if (d[k - 1] * d[k] <= 0f) {
                m[k] = 0f;
            } else {
                float w1 = 2f * h[k] + h[k - 1];
                float w2 = h[k] + 2f * h[k - 1];
                m[k] = (w1 + w2) / (w1 / d[k - 1] + w2 / d[k]);
            }
        }
        // Pass 1: flat segments force zero tangent at both endpoints.
        for (int k = 0; k < n - 1; k++) {
            if (d[k] == 0f) {
                m[k] = 0f;
                m[k + 1] = 0f;
            }
        }
        // Pass 2: Fritsch–Carlson monotonicity circle (alpha^2 + beta^2 <= 9).
        for (int k = 0; k < n - 1; k++) {
            if (d[k] == 0f) continue;
            float a = m[k] / d[k];
            float b = m[k + 1] / d[k];
            if (a < 0f) {
                m[k] = 0f;
                a = 0f;
            }
            if (b < 0f) {
                m[k + 1] = 0f;
                b = 0f;
            }
            float r2 = a * a + b * b;
            if (r2 > 9f) {
                float tau = (float) (3.0 / Math.sqrt(r2));
                m[k] = tau * a * d[k];
                m[k + 1] = tau * b * d[k];
            }
        }
        return m;
    }

    /**
     * Picks marker dot indices matching desktop {@code selectCurveHighlightPoints}:
     * {@code <= 20} buckets highlight every non-zero point; {@code > 20} highlight peak + latest.
     */
    public static int[] selectHighlightIndices(long[] buckets) {
        if (buckets == null || buckets.length == 0) return new int[0];
        if (buckets.length <= 20) {
            int cnt = 0;
            for (long v : buckets) if (v > 0L) cnt++;
            int[] out = new int[cnt];
            int j = 0;
            for (int i = 0; i < buckets.length; i++) {
                if (buckets[i] > 0L) out[j++] = i;
            }
            return out;
        }
        int peakIdx = -1;
        long peakVal = 0L;
        int latestIdx = -1;
        for (int i = 0; i < buckets.length; i++) {
            long v = buckets[i];
            if (v > 0L) {
                latestIdx = i;
                if (v > peakVal) {
                    peakVal = v;
                    peakIdx = i;
                }
            }
        }
        if (peakIdx < 0) return new int[0];
        if (peakIdx == latestIdx) return new int[]{peakIdx};
        return peakIdx < latestIdx ? new int[]{peakIdx, latestIdx} : new int[]{latestIdx, peakIdx};
    }
}
