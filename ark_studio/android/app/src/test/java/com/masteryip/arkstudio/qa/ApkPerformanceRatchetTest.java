/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.qa;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.AssistantStreamModel;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;
import org.w3c.dom.Document;
import org.w3c.dom.Node;
import org.w3c.dom.NodeList;

import java.io.File;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.TreeMap;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

import javax.xml.parsers.DocumentBuilder;
import javax.xml.parsers.DocumentBuilderFactory;

/**
 * Monotonic Android APK Performance Ratchet Guard Suite.
 *
 * <p>Reads the single-source-of-truth baseline at {@code scripts/perf_ratchet_baseline.json}
 * on every Gradle unit-test invocation (Gate 2) so APK performance can only improve and never
 * regress across three dimensions:
 * <ol>
 *   <li>Static performance hazards in {@code app/src/main/java} (per-file zero-growth ratchets)</li>
 *   <li>Layout XML nesting depth and view-count ceilings in {@code app/src/main/res/layout}</li>
 *   <li>Deterministic JVM hot-path runtime ratchets (thread heap allocation bytes + thread CPU
 *       time + 4x algorithmic scaling ratios to catch O(N^2) regressions across 6 core UI paths)</li>
 * </ol>
 *
 * <p>Pass {@code -Dark.perf.ratchet.report=/path/to/report.json} to export fresh measurements
 * for {@code scripts/perf_ratchet.py --tighten --jvm-report ...}.
 */
public class ApkPerformanceRatchetTest {

    private static final int WARMUP_RUNS = 5;
    private static final int SAMPLE_RUNS = 7;

    private static final Pattern BLOCK_COMMENT = Pattern.compile("/\\*[\\s\\S]*?\\*/");
    private static final Pattern LINE_COMMENT = Pattern.compile("//[^\\n]*");
    private static final Pattern STATIC_ARRAY_DECL =
            Pattern.compile("\\bstatic\\b[^;{}]*Pattern\\s*\\[\\s*\\]\\s*[^;{}]*=\\s*\\{");
    private static final Pattern PATTERN_COMPILE_CALL = Pattern.compile("Pattern\\.compile\\s*\\(");
    private static final Pattern STATIC_WORD = Pattern.compile("\\bstatic\\b");

    private static final Map<String, Pattern> HAZARD_PATTERNS = buildHazardPatterns();

    private static Map<String, Pattern> buildHazardPatterns() {
        Map<String, Pattern> m = new LinkedHashMap<>();
        m.put("fullScroll_calls", Pattern.compile("\\bfullScroll\\s*\\("));
        m.put("string_replaceAll_2arg", Pattern.compile("\\.replaceAll\\s*\\([^,\\n]+,"));
        m.put("string_split_regex", Pattern.compile("\\.split\\s*\\(\\s*\"[^\"]*(?:\\\\\\\\|\\+|\\*|\\[|\\||\\?|\\()"));
        m.put("removeAllViews_calls", Pattern.compile("\\bremoveAllViews\\s*\\("));
        m.put("notifyDataSetChanged_calls", Pattern.compile("\\bnotifyDataSetChanged\\s*\\("));
        m.put("bitmap_decode_calls", Pattern.compile("\\bBitmapFactory\\.decode"));
        m.put("thread_sleep_calls", Pattern.compile("\\bThread\\.sleep\\s*\\("));
        m.put("new_simple_date_format", Pattern.compile("\\bnew\\s+SimpleDateFormat\\s*\\("));
        return Collections.unmodifiableMap(m);
    }

    private static Path resolveAppMainDir() {
        File cwd = new File(System.getProperty("user.dir", "."));
        File direct = new File(cwd, "src/main");
        if (direct.isDirectory()) return direct.toPath().toAbsolutePath().normalize();
        File sub = new File(cwd, "app/src/main");
        if (sub.isDirectory()) return sub.toPath().toAbsolutePath().normalize();
        throw new IllegalStateException("Cannot locate Android app/src/main from " + cwd.getAbsolutePath());
    }

    private static Path resolveAndroidDir() {
        return resolveAppMainDir().getParent().getParent().getParent();
    }

    private static JSONObject loadBaseline() throws Exception {
        Path baselineFile = resolveAndroidDir().resolve("scripts/perf_ratchet_baseline.json");
        assertTrue("Missing performance ratchet baseline: " + baselineFile, Files.isRegularFile(baselineFile));
        String raw = new String(Files.readAllBytes(baselineFile), StandardCharsets.UTF_8);
        return new JSONObject(raw);
    }

    private static String stripComments(String src) {
        String noBlock = BLOCK_COMMENT.matcher(src).replaceAll("");
        return LINE_COMMENT.matcher(noBlock).replaceAll("");
    }

    private static int countMatches(Pattern p, String src) {
        int count = 0;
        Matcher m = p.matcher(src);
        while (m.find()) count++;
        return count;
    }

    private static int countInlinePatternCompile(String srcNoComments) {
        List<int[]> staticArraySpans = new ArrayList<>();
        Matcher arrMatcher = STATIC_ARRAY_DECL.matcher(srcNoComments);
        while (arrMatcher.find()) {
            int braceStart = arrMatcher.end() - 1;
            int depth = 0;
            int end = braceStart;
            for (int i = braceStart; i < srcNoComments.length(); i++) {
                char c = srcNoComments.charAt(i);
                if (c == '{') {
                    depth++;
                } else if (c == '}') {
                    depth--;
                    if (depth == 0) {
                        end = i;
                        break;
                    }
                }
            }
            staticArraySpans.add(new int[]{braceStart, end});
        }

        int count = 0;
        Matcher callMatcher = PATTERN_COMPILE_CALL.matcher(srcNoComments);
        while (callMatcher.find()) {
            int pos = callMatcher.start();
            boolean inStaticArray = false;
            for (int[] span : staticArraySpans) {
                if (pos >= span[0] && pos <= span[1]) {
                    inStaticArray = true;
                    break;
                }
            }
            if (inStaticArray) continue;
            int lo = Math.max(0, pos - 160);
            String pre = srcNoComments.substring(lo, pos);
            int sep = Math.max(pre.lastIndexOf(';'), Math.max(pre.lastIndexOf('{'), pre.lastIndexOf('}')));
            String stmtHead = sep >= 0 ? pre.substring(sep + 1) : pre;
            if (!STATIC_WORD.matcher(stmtHead).find()) {
                count++;
            }
        }
        return count;
    }

    @Test
    public void staticPerfHazardsNeverRegressBeyondRatchetBaseline() throws Exception {
        JSONObject baseline = loadBaseline();
        JSONObject baseHazards = baseline.getJSONObject("static_hazards");

        Path javaRoot = resolveAppMainDir().resolve("java");
        List<Path> files = new ArrayList<>();
        try (Stream<Path> s = Files.walk(javaRoot)) {
            s.filter(p -> p.toString().endsWith(".java")).sorted().forEach(files::add);
        }
        assertTrue("Expected >150 Android Java files", files.size() > 150);

        List<String> violations = new ArrayList<>();
        for (Path file : files) {
            String rel = javaRoot.relativize(file).toString().replace('\\', '/');
            String src = stripComments(new String(Files.readAllBytes(file), StandardCharsets.UTF_8));
            for (Map.Entry<String, Pattern> entry : HAZARD_PATTERNS.entrySet()) {
                String cat = entry.getKey();
                int actual = countMatches(entry.getValue(), src);
                if (actual <= 0) continue;
                JSONObject catBase = baseHazards.optJSONObject(cat);
                int ceiling = (catBase != null && catBase.has(rel)) ? catBase.getInt(rel) : 0;
                if (actual > ceiling) {
                    violations.add("[" + cat + "] " + rel + ": " + actual + " > ceiling " + ceiling);
                }
            }
            int inlinePatterns = countInlinePatternCompile(src);
            if (inlinePatterns > 0) {
                JSONObject catBase = baseHazards.optJSONObject("inline_pattern_compile");
                int ceiling = (catBase != null && catBase.has(rel)) ? catBase.getInt(rel) : 0;
                if (inlinePatterns > ceiling) {
                    violations.add("[inline_pattern_compile] " + rel + ": " + inlinePatterns + " > ceiling " + ceiling);
                }
            }
        }

        assertTrue("Static performance ratchet regressed (fix hazard instead of raising baseline):\n"
                + String.join("\n", violations), violations.isEmpty());
    }

    @Test
    public void layoutXmlComplexityNeverRegressesBeyondRatchetBaseline() throws Exception {
        JSONObject baseline = loadBaseline();
        JSONObject layoutCfg = baseline.getJSONObject("layout_xml");
        int defaultMaxDepth = layoutCfg.optInt("default_max_depth", 5);
        int defaultMaxViews = layoutCfg.optInt("default_max_views", 60);
        JSONObject fileCeilings = layoutCfg.optJSONObject("files");

        Path layoutDir = resolveAppMainDir().resolve("res/layout");
        List<Path> xmlFiles = new ArrayList<>();
        try (Stream<Path> s = Files.list(layoutDir)) {
            s.filter(p -> p.toString().endsWith(".xml")).sorted().forEach(xmlFiles::add);
        }
        assertTrue("Expected layout XML files", !xmlFiles.isEmpty());

        DocumentBuilderFactory factory = DocumentBuilderFactory.newInstance();
        DocumentBuilder builder = factory.newDocumentBuilder();
        List<String> violations = new ArrayList<>();

        for (Path xml : xmlFiles) {
            Document doc = builder.parse(xml.toFile());
            int[] metrics = measureXmlTree(doc.getDocumentElement());
            int depth = metrics[0];
            int views = metrics[1];
            String name = xml.getFileName().toString();
            JSONObject lim = fileCeilings != null ? fileCeilings.optJSONObject(name) : null;
            int maxDepth = lim != null ? lim.optInt("max_depth", defaultMaxDepth) : defaultMaxDepth;
            int maxViews = lim != null ? lim.optInt("views", defaultMaxViews) : defaultMaxViews;
            if (depth > maxDepth) {
                violations.add(name + " nesting depth " + depth + " > ceiling " + maxDepth);
            }
            if (views > maxViews) {
                violations.add(name + " view count " + views + " > ceiling " + maxViews);
            }
        }

        assertTrue("Layout XML complexity ratchet regressed:\n" + String.join("\n", violations),
                violations.isEmpty());
    }

    private static int[] measureXmlTree(Node node) {
        NodeList children = node.getChildNodes();
        int maxChildDepth = 0;
        int totalViews = 1;
        for (int i = 0; i < children.getLength(); i++) {
            Node child = children.item(i);
            if (child.getNodeType() == Node.ELEMENT_NODE) {
                int[] m = measureXmlTree(child);
                if (m[0] > maxChildDepth) maxChildDepth = m[0];
                totalViews += m[1];
            }
        }
        return new int[]{maxChildDepth + 1, totalViews};
    }

    // -------------------------------------------------------------------------
    // Deterministic JVM Hot-Path Allocation & CPU-Time Ratchets
    // -------------------------------------------------------------------------

    private interface Workload {
        int run() throws Exception;
    }

    private static final class Sample {
        final long allocBytes;
        final double cpuMs;

        Sample(long allocBytes, double cpuMs) {
            this.allocBytes = allocBytes;
            this.cpuMs = cpuMs;
        }
    }

    private static final Object THREAD_MX_BEAN;
    private static final Method GET_ALLOCATED_BYTES;
    private static final Method GET_CPU_TIME;

    static {
        Object bean = null;
        Method allocM = null;
        Method cpuM = null;
        try {
            Class<?> mf = Class.forName("java.lang.management.ManagementFactory");
            bean = mf.getMethod("getThreadMXBean").invoke(null);
            if (bean != null) {
                try {
                    Class<?> sunThreadMx = Class.forName("com.sun.management.ThreadMXBean");
                    if (sunThreadMx.isInstance(bean)) {
                        allocM = sunThreadMx.getMethod("getCurrentThreadAllocatedBytes");
                    }
                } catch (Exception ignored) {
                    allocM = null;
                }
                try {
                    Class<?> stdThreadMx = Class.forName("java.lang.management.ThreadMXBean");
                    Method supportedM = stdThreadMx.getMethod("isCurrentThreadCpuTimeSupported");
                    if (Boolean.TRUE.equals(supportedM.invoke(bean))) {
                        cpuM = stdThreadMx.getMethod("getCurrentThreadCpuTime");
                    }
                } catch (Exception ignored) {
                    cpuM = null;
                }
            }
        } catch (Exception ignored) {
            bean = null;
        }
        THREAD_MX_BEAN = bean;
        GET_ALLOCATED_BYTES = allocM;
        GET_CPU_TIME = cpuM;
    }

    private static long currentThreadAllocatedBytes() {
        if (THREAD_MX_BEAN != null && GET_ALLOCATED_BYTES != null) {
            try {
                Object v = GET_ALLOCATED_BYTES.invoke(THREAD_MX_BEAN);
                if (v instanceof Long) return (Long) v;
            } catch (Exception ignored) {
                // Fallback below
            }
        }
        return -1L;
    }

    private static long currentThreadCpuNanos() {
        if (THREAD_MX_BEAN != null && GET_CPU_TIME != null) {
            try {
                Object v = GET_CPU_TIME.invoke(THREAD_MX_BEAN);
                if (v instanceof Long) return (Long) v;
            } catch (Exception ignored) {
                // Fallback below
            }
        }
        return System.nanoTime();
    }

    private static Sample measureMedian(Workload work) throws Exception {
        int sink = 0;
        for (int i = 0; i < WARMUP_RUNS; i++) {
            sink ^= work.run();
        }
        long[] allocs = new long[SAMPLE_RUNS];
        double[] cpus = new double[SAMPLE_RUNS];
        for (int i = 0; i < SAMPLE_RUNS; i++) {
            long a0 = currentThreadAllocatedBytes();
            long t0 = currentThreadCpuNanos();
            sink ^= work.run();
            long t1 = currentThreadCpuNanos();
            long a1 = currentThreadAllocatedBytes();
            allocs[i] = (a0 >= 0L && a1 >= a0) ? (a1 - a0) : -1L;
            cpus[i] = Math.max(0.0, (t1 - t0) / 1_000_000.0);
        }
        if (sink == Integer.MIN_VALUE) {
            // Keep sink observable so JIT cannot eliminate the workload.
            System.out.print("");
        }
        Arrays.sort(allocs);
        Arrays.sort(cpus);
        return new Sample(allocs[SAMPLE_RUNS / 2], cpus[SAMPLE_RUNS / 2]);
    }

    @Test
    public void jvmHotPathAllocationAndCpuRatchetsNeverRegress() throws Exception {
        JSONObject baseline = loadBaseline();
        JSONObject jvmCfg = baseline.getJSONObject("jvm_benchmarks");
        JSONObject baseBenchmarks = jvmCfg.optJSONObject("benchmarks");

        Map<String, Workload> workloads = buildCanonicalWorkloads();
        Map<String, Sample> measured = new TreeMap<>();
        for (Map.Entry<String, Workload> entry : workloads.entrySet()) {
            Sample s = measureMedian(entry.getValue());
            assertTrue("ThreadMXBean allocation tracking unavailable on JVM for " + entry.getKey(),
                    s.allocBytes > 0L);
            measured.put(entry.getKey(), s);
        }

        String reportPath = System.getProperty("ark.perf.ratchet.report", "").trim();
        if (reportPath.isEmpty()) {
            String envPath = System.getenv("ARK_PERF_RATCHET_REPORT");
            if (envPath != null) reportPath = envPath.trim();
        }
        if (!reportPath.isEmpty()) {
            JSONObject out = new JSONObject();
            for (Map.Entry<String, Sample> entry : measured.entrySet()) {
                JSONObject item = new JSONObject();
                item.put("alloc_bytes", entry.getValue().allocBytes);
                item.put("cpu_ms", Math.round(entry.getValue().cpuMs * 1000.0) / 1000.0);
                out.put(entry.getKey(), item);
            }
            Path p = new File(reportPath).toPath();
            if (p.getParent() != null) Files.createDirectories(p.getParent());
            Files.write(p, (out.toString(2) + "\n").getBytes(StandardCharsets.UTF_8));
            return;
        }

        assertNotNull("jvm_benchmarks.benchmarks missing in perf_ratchet_baseline.json", baseBenchmarks);
        assertTrue("Expected >= 6 JVM ratchet benchmarks in baseline", baseBenchmarks.length() >= 6);

        List<String> violations = new ArrayList<>();
        for (Map.Entry<String, Sample> entry : measured.entrySet()) {
            String name = entry.getKey();
            Sample cur = entry.getValue();
            if (!baseBenchmarks.has(name)) {
                violations.add(name + ": missing baseline entry in perf_ratchet_baseline.json");
                continue;
            }
            JSONObject cfg = baseBenchmarks.getJSONObject(name);
            long baseAlloc = cfg.getLong("baseline_alloc_bytes");
            double allocTolPct = cfg.optDouble("alloc_tolerance_pct", 5.0);
            long allocMinDelta = cfg.optLong("alloc_min_delta_bytes", 16384L);
            long allocCeiling = baseAlloc + Math.max(allocMinDelta, (long) Math.ceil(baseAlloc * allocTolPct / 100.0));
            if (cur.allocBytes > allocCeiling) {
                violations.add(String.format(Locale.ROOT,
                        "[alloc] %s regressed: %,d B > ceiling %,d B (baseline %,d B, +%.1f%%)",
                        name, cur.allocBytes, allocCeiling, baseAlloc,
                        100.0 * (cur.allocBytes - baseAlloc) / Math.max(1.0, baseAlloc)));
            }

            double baseCpu = cfg.getDouble("baseline_cpu_ms");
            double cpuMult = cfg.optDouble("cpu_multiplier", 3.0);
            double cpuFloor = cfg.optDouble("cpu_floor_ms", 12.0);
            double cpuCeiling = Math.max(baseCpu * cpuMult, baseCpu + cpuFloor);
            if (cur.cpuMs > cpuCeiling) {
                violations.add(String.format(Locale.ROOT,
                        "[cpu] %s regressed: %.2f ms > ceiling %.2f ms (baseline %.2f ms)",
                        name, cur.cpuMs, cpuCeiling, baseCpu));
            }
        }

        assertTrue("JVM hot-path performance ratchet regressed:\n" + String.join("\n", violations),
                violations.isEmpty());
    }

    @Test
    public void algorithmicScalingRatchetsPreventQuadraticRegressions() throws Exception {
        JSONObject baseline = loadBaseline();
        JSONObject scaling = baseline.getJSONObject("jvm_benchmarks").getJSONObject("scaling_ceilings");

        // 1. Fuzzy search 4x corpus scaling (200 -> 800 items): linear is ~4x, O(N^2) is ~16x
        List<SimpleFeedModel.FeedItem> corpus200 = buildSearchCorpus(200);
        List<SimpleFeedModel.FeedItem> corpus800 = buildSearchCorpus(800);
        long nowMs = 1765300000000L;
        String query = "Android 助手 性能 卡顿 流式 SSE timeline scroll";

        Sample s200 = measureMedian(() -> FeedRankingAndSearch.filterAndSortSearch(corpus200, query, nowMs).size());
        Sample s800 = measureMedian(() -> FeedRankingAndSearch.filterAndSortSearch(corpus800, query, nowMs).size());
        assertTrue("ThreadMXBean allocation tracking unavailable for scaling check", s200.allocBytes > 0L && s800.allocBytes > 0L);
        double searchRatio = (double) s800.allocBytes / s200.allocBytes;
        double maxSearchRatio = scaling.optDouble("fuzzy_search_4x_alloc_ratio", 5.5);
        assertTrue(String.format(Locale.ROOT,
                "Fuzzy search 4x allocation scaling regressed (possible O(N^2)): %.2fx > %.2fx (200=%d B, 800=%d B)",
                searchRatio, maxSearchRatio, s200.allocBytes, s800.allocBytes),
                searchRatio <= maxSearchRatio);

        // 2. Markdown parser 4x document scaling: linear is ~4x, O(N^2) is ~16x
        String doc1x = buildRichMarkdownDoc(1);
        String doc4x = buildRichMarkdownDoc(4);
        Sample m1 = measureMedian(() -> Markdown.parse(doc1x).size());
        Sample m4 = measureMedian(() -> Markdown.parse(doc4x).size());
        assertTrue("ThreadMXBean allocation tracking unavailable for markdown scaling check", m1.allocBytes > 0L && m4.allocBytes > 0L);
        double mdRatio = (double) m4.allocBytes / m1.allocBytes;
        double maxMdRatio = scaling.optDouble("markdown_parse_4x_alloc_ratio", 5.0);
        assertTrue(String.format(Locale.ROOT,
                "Markdown parse 4x allocation scaling regressed (possible O(N^2)): %.2fx > %.2fx (1x=%d B, 4x=%d B)",
                mdRatio, maxMdRatio, m1.allocBytes, m4.allocBytes),
                mdRatio <= maxMdRatio);
    }

    // -------------------------------------------------------------------------
    // Canonical Deterministic Workloads
    // -------------------------------------------------------------------------

    private static Map<String, Workload> buildCanonicalWorkloads() throws Exception {
        Map<String, Workload> m = new LinkedHashMap<>();

        // 1. 800-item multi-term mixed CJK/ASCII fuzzy search
        final List<SimpleFeedModel.FeedItem> corpus800 = buildSearchCorpus(800);
        final long fixedNowMs = 1765300000000L;
        final String multiQuery = "Android 助手 性能 卡顿 流式 SSE timeline scroll extra1 extra2 extra3 extra4 extra5";
        m.put("fuzzy_search_800", () -> {
            List<SimpleFeedModel.FeedItem> hits = FeedRankingAndSearch.filterAndSortSearch(corpus800, multiQuery, fixedNowMs);
            assertFalse(hits.isEmpty());
            return hits.size();
        });

        // 2. Assistant streaming state machine (200 SSE deltas + reasoning summary + 30-msg history signature)
        final List<JSONObject> streamEvents = buildAssistantStreamEvents();
        final JSONArray history30 = buildAssistantHistory(30);
        final JSONObject harness = new JSONObject().put("name", "claude").put("model", "opus");
        m.put("assistant_stream_200_deltas", () -> {
            AssistantStreamModel.LiveState state = new AssistantStreamModel.LiveState();
            state.startNew(fixedNowMs);
            for (JSONObject ev : streamEvents) {
                state.applyEvent(ev);
            }
            String preview = state.reasoningPreview();
            String sig = AssistantStreamModel.historySignature(history30, harness);
            return state.answerVersion() + preview.length() + sig.length();
        });

        // 3. Rich 15KB Markdown streaming prepare + parse + inline formatting
        final String richDoc = buildRichMarkdownDoc(4);
        m.put("markdown_parse_rich_doc", () -> {
            String prepared = Markdown.prepareStreamingMarkdown(richDoc);
            List<Markdown.Block> blocks = Markdown.parse(prepared);
            int acc = blocks.size();
            for (Markdown.Block b : blocks) {
                if (b.inline != null && b.inline.text != null) {
                    acc += b.inline.text.length() + b.inline.spans.size();
                } else if (b.raw != null) {
                    acc += b.raw.length();
                }
            }
            return acc;
        });

        // 4. Session Transcript grouping & tool summarization (200 items)
        final JSONArray transcriptItems = buildTranscriptItems(200);
        m.put("transcript_200_items", () -> {
            List<Transcript.Block> blocks = Transcript.threadBlocks(transcriptItems);
            int acc = blocks.size();
            for (Transcript.Block b : blocks) {
                if ("tools".equals(b.kind) && b.items != null) {
                    acc += Transcript.toolSummary(b.items).length();
                } else if (b.item != null) {
                    acc += Transcript.outputText(b.item).length();
                }
            }
            return acc;
        });

        // 5. Media extraction annotation & newest-first total-order sort (200 refs)
        final List<SimpleFeedModel.MediaRef> media200 = buildMediaRefs(200);
        m.put("media_extract_sort_200", () -> {
            List<SimpleFeedModel.MediaRef> sorted = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                    media200, null, null, null);
            return sorted.size() + (sorted.isEmpty() ? 0 : sorted.get(0).url.length());
        });

        // 6. HomePulse overview parsing & compact cache serialization
        final JSONObject overview = buildHomeOverviewJson();
        m.put("home_pulse_parse_overview", () -> {
            HomePulseModel model = HomePulseModel.fromOverview(overview);
            assertNotNull(model);
            JSONObject compact = model.toCompactCacheJson();
            return compact.length() + model.agents.total + model.gpu.totalGpus;
        });

        return m;
    }

    private static List<SimpleFeedModel.FeedItem> buildSearchCorpus(int count) throws Exception {
        JSONObject proj = new JSONObject().put("id", "prj_bench").put("name", "ARK_Bench");
        List<SimpleFeedModel.FeedItem> corpus = new ArrayList<>(count);
        for (int i = 0; i < count; i++) {
            String uid = String.format(Locale.ROOT, "T-%04d", i);
            String title = (i % 7 == 0)
                    ? "Android 助手流式输出性能优化与卡顿修复 #" + i
                    : "General backend scheduler task item #" + i;
            String excerpt = "Detailed body text for unit " + uid
                    + " covering timeline scroll, SSE reconnect, cache checks, and ratchet guards.";
            JSONObject raw = new JSONObject()
                    .put("uid", uid)
                    .put("title", title)
                    .put("excerpt", excerpt)
                    .put("status", (i % 3 == 0) ? "review" : "active")
                    .put("type", (i % 5 == 0) ? "artifact" : "task")
                    .put("updated_at", "2026-12-09T12:00:00Z");
            corpus.add(SimpleFeedModel.fromBoardItem(proj, raw, "unit"));
        }
        return corpus;
    }

    private static List<JSONObject> buildAssistantStreamEvents() throws Exception {
        List<JSONObject> events = new ArrayList<>(200);
        events.add(new JSONObject().put("type", "stream_start").put("started_at", "2026-12-09T12:00:00Z"));
        for (int i = 0; i < 60; i++) {
            events.add(new JSONObject()
                    .put("type", "reasoning")
                    .put("text", "Step " + i + ": checking scroll controller and SSE cancellation bounds.\n"));
        }
        for (int t = 0; t < 15; t++) {
            String tid = "tool_" + t;
            events.add(new JSONObject()
                    .put("type", "tool").put("id", tid).put("name", "get_unit").put("state", "running")
                    .put("args", new JSONObject().put("uid", "T-" + (500 + t))));
            events.add(new JSONObject()
                    .put("type", "tool").put("id", tid).put("name", "get_unit").put("state", "done")
                    .put("summary", "Loaded unit T-" + (500 + t)));
        }
        events.add(new JSONObject().put("type", "status").put("phase", "writing").put("text", "Synthesizing"));
        for (int i = 0; i < 108; i++) {
            events.add(new JSONObject()
                    .put("type", "content")
                    .put("text", "Paragraph chunk " + i + ": verified monotonic performance ratchet guard on Android APK. "));
        }
        return events;
    }

    private static JSONArray buildAssistantHistory(int count) throws Exception {
        JSONArray arr = new JSONArray();
        for (int i = 0; i < count; i++) {
            arr.put(new JSONObject()
                    .put("id", "m_" + i)
                    .put("role", (i % 2 == 0) ? "user" : "assistant")
                    .put("content", "History turn #" + i + " reviewing performance metrics and unit T-0548.")
                    .put("reasoning", (i % 2 == 1) ? "Checked ratchet baseline for turn " + i : "")
                    .put("at", "2026-12-09T12:00:" + String.format(Locale.ROOT, "%02d", i % 60) + "Z"));
        }
        return arr;
    }

    private static String buildRichMarkdownDoc(int repeat) {
        StringBuilder sb = new StringBuilder(repeat * 3600);
        for (int r = 0; r < repeat; r++) {
            sb.append("## Section ").append(r).append(" — Performance Ratchet Verification {#sec-").append(r).append("}\n\n");
            sb.append("Reviewed [[T-0548]] and `StreamingPerfAndLoopGuardTest` with **zero regressions** and ");
            sb.append("[benchmark report](https://example.org/perf/").append(r).append(").\n\n");
            sb.append("| Metric | Baseline | Current | Status |\n");
            sb.append("| --- | ---: | ---: | --- |\n");
            sb.append("| Fuzzy Search 800 | 12.4 ms | 11.8 ms | PASS |\n");
            sb.append("| Stream 200 SSE | 4.1 ms | 3.9 ms | PASS |\n");
            sb.append("| APK Size | 15.0 MB | 14.9 MB | TIGHTEN |\n\n");
            sb.append("```java\n");
            sb.append("public static int clamp(int value, int min, int max) {\n");
            sb.append("    return Math.max(min, Math.min(max, value));\n");
            sb.append("}\n");
            sb.append("```\n\n");
            for (int i = 0; i < 6; i++) {
                sb.append("- Item ").append(i).append(": verified *monotonic* ceiling for `gate_").append(i)
                        .append("` with inline math $O(N \\log N)$ and media:1573.\n");
            }
            sb.append("\n");
        }
        return sb.toString();
    }

    private static JSONArray buildTranscriptItems(int count) throws Exception {
        JSONArray items = new JSONArray();
        for (int i = 0; i < count; i++) {
            String at = String.format(Locale.ROOT, "2026-12-09T12:%02d:%02dZ", (i / 60) % 60, i % 60);
            int mod = i % 10;
            if (mod == 0) {
                items.put(new JSONObject().put("type", "message").put("id", "u_" + i).put("role", "user")
                        .put("text", "Run verification batch #" + i).put("at", at));
            } else if (mod == 1) {
                items.put(new JSONObject().put("type", "notice").put("id", "r_" + i).put("level", "reasoning")
                        .put("text", "Evaluating tool output and layout constraints #" + i).put("at", at));
            } else if (mod >= 2 && mod <= 6) {
                items.put(new JSONObject().put("type", "tool").put("id", "tl_" + i).put("name", "bash")
                        .put("input", new JSONObject().put("command", "gradle :app:testPreviewUnitTest --info"))
                        .put("output", "BUILD SUCCESSFUL in 4s (item " + i + ")")
                        .put("at", at));
            } else if (mod == 7) {
                items.put(new JSONObject().put("type", "error")
                        .put("text", "Transient timeout recovered on retry #" + i).put("at", at));
            } else {
                items.put(new JSONObject().put("type", "message").put("id", "a_" + i).put("role", "assistant")
                        .put("text", "Completed verification batch #" + i + " with all checks green.").put("at", at));
            }
        }
        return items;
    }

    private static List<SimpleFeedModel.MediaRef> buildMediaRefs(int count) {
        List<SimpleFeedModel.MediaRef> refs = new ArrayList<>(count);
        for (int i = 0; i < count; i++) {
            long mediaId = (i % 3 == 0) ? -1L : (1000L + (i * 17) % 199);
            String ts = (i % 4 == 0) ? "" : String.format(Locale.ROOT, "2026-12-09T%02d:%02d:00Z", (i / 60) % 24, i % 60);
            String url = mediaId > 0 ? ("/api/media/" + mediaId + "/raw") : ("https://cdn.example.org/img_" + i + ".png");
            refs.add(new SimpleFeedModel.MediaRef(url, "Media #" + i, i % 11 == 0, "", mediaId, ts, i % 5 == 0));
        }
        return refs;
    }

    private static JSONObject buildHomeOverviewJson() throws Exception {
        JSONArray buckets = new JSONArray();
        for (int i = 0; i < 60; i++) buckets.put(500 + (i * 137) % 4000);

        JSONArray sessions = new JSONArray();
        JSONArray agents = new JSONArray();
        for (int s = 0; s < 12; s++) {
            JSONArray sb = new JSONArray();
            for (int i = 0; i < 60; i++) sb.put((s + 1) * 40 + (i * 19) % 300);
            sessions.put(new JSONObject()
                    .put("id", "s_" + s).put("title", "Agent Session " + s)
                    .put("color_index", s % 8).put("child_sessions", s % 3).put("buckets", sb));
            agents.put(new JSONObject()
                    .put("id", "s_" + s).put("title", "Agent Session " + s)
                    .put("state", (s < 4) ? "running" : "waiting")
                    .put("provider", (s % 2 == 0) ? "claude" : "codex")
                    .put("color_index", s % 8).put("tokens", 12000 + s * 4500));
        }

        JSONArray servers = new JSONArray();
        for (int srv = 0; srv < 4; srv++) {
            JSONArray slots = new JSONArray();
            for (int g = 0; g < 8; g++) {
                slots.put(new JSONObject().put("index", g).put("util_pct", (g * 13 + srv * 7) % 100)
                        .put("mem_pct", (g * 11 + 15) % 100).put("ours", g % 2 == 0));
            }
            servers.put(new JSONObject().put("name", "gpu-node-" + srv)
                    .put("avg_util_pct", 55.5).put("own_util_pct", 38.0).put("slots", slots));
        }

        JSONArray devices = new JSONArray();
        for (int d = 0; d < 8; d++) {
            devices.put(new JSONObject().put("id", "dev_" + d).put("label", "worker-" + d)
                    .put("kind", "gpu-server").put("online", d < 6));
        }

        JSONObject pulse = new JSONObject()
                .put("health", "healthy")
                .put("health_reason", "All systems nominal")
                .put("needs_breakdown", new JSONObject()
                        .put("approval", 1).put("acceptance", 2).put("decision", 1)
                        .put("replies", 2).put("assigned", 1).put("agent", 1)
                        .put("unread", 4).put("total", 8))
                .put("agents", new JSONObject().put("running", 4).put("waiting", 8).put("total", 12).put("items", agents))
                .put("token_series", new JSONObject().put("window_min", 60).put("bucket_min", 1)
                        .put("buckets", buckets).put("sessions", sessions))
                .put("gpu", new JSONObject().put("configured", true).put("enabled", true).put("queue_enabled", true)
                        .put("running", 4).put("queued", 3).put("free_gpus", 16).put("total_gpus", 32)
                        .put("servers", servers).put("items", new JSONArray()))
                .put("devices", new JSONObject().put("online", 6).put("stale", 1).put("offline", 1)
                        .put("workers", 4).put("total", 8).put("items", devices));
        return new JSONObject().put("runtime_pulse", pulse);
    }
}
