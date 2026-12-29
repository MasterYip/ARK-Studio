/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.qa;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotSame;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.api.ArkClient;

import org.junit.Test;
import org.w3c.dom.Document;
import org.w3c.dom.Element;
import org.w3c.dom.NodeList;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeSet;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;
import java.util.zip.GZIPInputStream;

import javax.xml.parsers.DocumentBuilder;
import javax.xml.parsers.DocumentBuilderFactory;

/**
 * Persistent Android APK QA & Architecture Guard Suite (aligned with ARK_Develop T-0328 / T-0340).
 *
 * <p>Runs on every Gradle unit-test execution to prevent regressions of high-severity runtime
 * hazards uncovered during the T-0343 codebase audit:
 * <ul>
 *   <li>Same-pool nested {@code SimpleFeedCache.submit} / {@code fetchParallel} deadlocks</li>
 *   <li>Unbounded {@code Future.get()} without explicit timeouts</li>
 *   <li>In-place mutation of shared {@link ArkClient} timeouts</li>
 *   <li>{@code BadgeStore} / {@code BroadcastReceiver} listener leaks</li>
 *   <li>Thread-unsafe {@code static SimpleDateFormat} fields</li>
 *   <li>Illegal {@code <View>} tags inside AppWidget {@code RemoteViews} layouts</li>
 *   <li>History 100-item ceiling invariant</li>
 * </ul>
 */
public class AndroidCodeHealthGuardTest {

    private static Path resolveAppMainDir() {
        File cwd = new File(System.getProperty("user.dir", "."));
        File direct = new File(cwd, "src/main");
        if (direct.isDirectory()) return direct.toPath();
        File sub = new File(cwd, "app/src/main");
        if (sub.isDirectory()) return sub.toPath();
        throw new IllegalStateException("Cannot locate Android app/src/main from " + cwd.getAbsolutePath());
    }

    private static List<Path> allMainJavaFiles() throws IOException {
        Path javaRoot = resolveAppMainDir().resolve("java");
        List<Path> out = new ArrayList<>();
        try (Stream<Path> s = Files.walk(javaRoot)) {
            s.filter(p -> p.toString().endsWith(".java")).sorted().forEach(out::add);
        }
        assertTrue("Expected >150 Android Java files", out.size() > 150);
        return out;
    }

    private static String readUtf8(Path p) throws IOException {
        return new String(Files.readAllBytes(p), StandardCharsets.UTF_8);
    }

    @Test
    public void noUnboundedFutureGetCallsInMainJava() throws IOException {
        Pattern unboundedGet = Pattern.compile(
                "\\b(?:[a-zA-Z0-9_]*[Ff]ut|existing|e\\.getValue\\(\\))\\.get\\s*\\(\\s*\\)");
        List<String> violations = new ArrayList<>();
        Path javaRoot = resolveAppMainDir().resolve("java");
        for (Path file : allMainJavaFiles()) {
            List<String> lines = Files.readAllLines(file, StandardCharsets.UTF_8);
            for (int i = 0; i < lines.size(); i++) {
                String ln = lines.get(i).trim();
                if (ln.startsWith("//") || ln.startsWith("*")) continue;
                if (unboundedGet.matcher(ln).find()) {
                    violations.add(javaRoot.relativize(file) + ":" + (i + 1) + " -> " + ln);
                }
            }
        }
        assertTrue("Unbounded Future.get() calls found (add timeout + cancel):\n"
                + String.join("\n", violations), violations.isEmpty());
    }

    @Test
    public void noNestedFetchParallelInsidePoolSubmit() throws IOException {
        Pattern nestedPattern = Pattern.compile(
                "SimpleFeedCache\\.submit\\s*\\([\\s\\S]{0,600}?SimpleFeedCache\\.fetchParallel\\s*\\(");
        List<String> violations = new ArrayList<>();
        Path javaRoot = resolveAppMainDir().resolve("java");
        for (Path file : allMainJavaFiles()) {
            String src = stripComments(readUtf8(file));
            if (nestedPattern.matcher(src).find()) {
                violations.add(javaRoot.relativize(file).toString());
            }
        }
        assertTrue("Nested SimpleFeedCache.fetchParallel() inside SimpleFeedCache.submit() causes pool starvation deadlock:\n"
                + String.join("\n", violations), violations.isEmpty());
    }

    private static String stripComments(String src) {
        String noBlock = src.replaceAll("/\\*[\\s\\S]*?\\*/", "");
        return noBlock.replaceAll("//[^\\n]*", "");
    }

    @Test
    public void noBadgeListenerOrBroadcastReceiverLeaks() throws IOException {
        List<String> violations = new ArrayList<>();
        Path javaRoot = resolveAppMainDir().resolve("java");
        for (Path file : allMainJavaFiles()) {
            String src = readUtf8(file);
            String rel = javaRoot.relativize(file).toString();
            if (src.contains("BadgeStore.get().addListener(")
                    && !src.contains("BadgeStore.get().removeListener(")) {
                violations.add("BadgeStore listener leak: " + rel);
            }
            if (src.contains("registerReceiver(") && !src.contains("unregisterReceiver(")) {
                violations.add("BroadcastReceiver leak: " + rel);
            }
            if (Pattern.compile("\\bstatic\\s+[^;]*\\bSimpleDateFormat\\b").matcher(src).find()) {
                violations.add("Thread-unsafe static SimpleDateFormat: " + rel);
            }
        }
        assertTrue("Lifecycle / thread-safety violations:\n" + String.join("\n", violations),
                violations.isEmpty());
    }

    @Test
    public void appWidgetLayoutsNeverUseUnsupportedBareViewTag() throws IOException {
        Path layoutDir = resolveAppMainDir().resolve("res/layout");
        List<String> violations = new ArrayList<>();
        Pattern bareView = Pattern.compile("<View\\b");
        try (Stream<Path> s = Files.list(layoutDir)) {
            List<Path> widgetXmls = new ArrayList<>();
            s.filter(p -> p.getFileName().toString().startsWith("widget_")
                    && p.toString().endsWith(".xml")).sorted().forEach(widgetXmls::add);
            assertTrue("Expected widget_*.xml layouts", widgetXmls.size() >= 5);
            Pattern curveFitXy = Pattern.compile("<ImageView[^>]*widget_curve_img[^>]*scaleType=\"fitXY\"", Pattern.DOTALL);
            for (Path xml : widgetXmls) {
                String text = readUtf8(xml);
                Matcher m = bareView.matcher(text);
                if (m.find()) {
                    violations.add(xml.getFileName().toString() + " contains unsupported <View> in RemoteViews");
                }
                if (curveFitXy.matcher(text).find()) {
                    violations.add(xml.getFileName().toString()
                            + " must use fitCenter on widget_curve_img to prevent vertical dot stretching");
                }
            }
        }
        assertTrue("RemoteViews widget layout violations:\n" + String.join("\n", violations),
                violations.isEmpty());
    }

    @Test
    public void arkClientWithTimeoutsReturnsImmutableCopy() {
        ArkClient base = new ArkClient("http://127.0.0.1:8080", "tok");
        ArkClient custom = base.withTimeouts(5000, 180000);
        assertNotSame("withTimeouts must return a copy and never mutate shared ArkClient", base, custom);
        ArkClient same = base.withTimeouts(8000, 20000);
        assertEquals(base.getBase(), same.getBase());
    }

    @Test
    public void historyPageEnforces100ItemCapAndDynamicPaging() throws IOException {
        Path hist = resolveAppMainDir().resolve("java/com/masteryip/arkstudio/SimpleReviewHistoryActivity.java");
        String src = readUtf8(hist);
        assertTrue("History must declare MAX_HISTORY_ITEMS = 100",
                src.contains("MAX_HISTORY_ITEMS = 100"));
        assertTrue("History must implement dynamic scroll paging",
                src.contains("appendNextPage()") && src.contains("maybeAppendMoreOnScroll()"));
    }

    // -------------------------------------------------------------------------
    // T-0454 Architecture Guard Ratchets (aligned with T-0328)
    // -------------------------------------------------------------------------

    private static final int DEFAULT_MAX_JAVA_LINES = 800;

    /**
     * Grandfathered line-count ceilings for legacy files exceeding {@link #DEFAULT_MAX_JAVA_LINES}.
     * Ratchet rule: values may ONLY decrease as modules are split; no new file may be added here.
     */
    private static Map<String, Integer> legacyFileLineCeilings() {
        Map<String, Integer> m = new HashMap<>();
        m.put("com/masteryip/arkstudio/SimpleFeedDetailActivity.java", 2520);
        m.put("com/masteryip/arkstudio/model/SimpleFeedModel.java", 2200);
        m.put("com/masteryip/arkstudio/NodeActivity.java", 2425);
        m.put("com/masteryip/arkstudio/SimpleFeedCache.java", 2180);
        m.put("com/masteryip/arkstudio/SimpleFeedPage.java", 2030);
        m.put("com/masteryip/arkstudio/SimpleMapPage.java", 1860);
        m.put("com/masteryip/arkstudio/model/HomePulseModel.java", 1490);
        m.put("com/masteryip/arkstudio/SimpleSearchActivity.java", 1458);
        m.put("com/masteryip/arkstudio/SettingsProjectSections.java", 1445);
        m.put("com/masteryip/arkstudio/SimpleMessagesPage.java", 1435);
        m.put("com/masteryip/arkstudio/RunActivity.java", 1425);
        m.put("com/masteryip/arkstudio/WorkspaceSettingsActivity.java", 1390);
        m.put("com/masteryip/arkstudio/SessionLaunch.java", 1388);
        m.put("com/masteryip/arkstudio/AssistantActivity.java", 1282);
        m.put("com/masteryip/arkstudio/model/BoardWidgetModel.java", 1215);
        m.put("com/masteryip/arkstudio/SettingsGraphSection.java", 1150);
        m.put("com/masteryip/arkstudio/GraphActivity.java", 1132);
        m.put("com/masteryip/arkstudio/MediaActivity.java", 1132);
        m.put("com/masteryip/arkstudio/BoardWidgetProvider.java", 1122);
        m.put("com/masteryip/arkstudio/NodeMenu.java", 1082);
        m.put("com/masteryip/arkstudio/model/Markdown.java", 1052);
        m.put("com/masteryip/arkstudio/ReviewUi.java", 1045);
        m.put("com/masteryip/arkstudio/SettingsPersonalSections.java", 1040);
        m.put("com/masteryip/arkstudio/SettingsAgentSections.java", 1030);
        m.put("com/masteryip/arkstudio/SimpleBookmarksActivity.java", 1010);
        m.put("com/masteryip/arkstudio/MainActivity.java", 994);
        m.put("com/masteryip/arkstudio/SimpleReviewHistoryActivity.java", 988);
        m.put("com/masteryip/arkstudio/ShellActivity.java", 984);
        m.put("com/masteryip/arkstudio/SimpleMessageCategoryActivity.java", 964);
        m.put("com/masteryip/arkstudio/ZhihuReviewCardView.java", 944);
        m.put("com/masteryip/arkstudio/HomeMonitorDeck.java", 942);
        m.put("com/masteryip/arkstudio/AssistantThread.java", 942);
        m.put("com/masteryip/arkstudio/EditorActivity.java", 904);
        m.put("com/masteryip/arkstudio/BaseActivity.java", 892);
        m.put("com/masteryip/arkstudio/ui/Ui.java", 866);
        return Collections.unmodifiableMap(m);
    }

    @Test
    public void javaFileSizeRatchetEnforcesDefaultCeilingAndLegacyLimits() throws IOException {
        Path javaRoot = resolveAppMainDir().resolve("java");
        Map<String, Integer> ceilings = legacyFileLineCeilings();
        List<String> violations = new ArrayList<>();
        for (Path file : allMainJavaFiles()) {
            String rel = javaRoot.relativize(file).toString().replace('\\', '/');
            int lines = Files.readAllLines(file, StandardCharsets.UTF_8).size();
            int ceiling = ceilings.containsKey(rel) ? ceilings.get(rel) : DEFAULT_MAX_JAVA_LINES;
            if (lines > ceiling) {
                violations.add(rel + ": " + lines + " lines (ceiling=" + ceiling + ")");
            }
        }
        assertTrue("Java file-size ratchet exceeded (extract cohesive sub-modules instead of growing monoliths):\n"
                + String.join("\n", violations), violations.isEmpty());
    }

    @Test
    public void crossProjectMediaViewsAlwaysUseActiveMediaProjectId() throws IOException {
        Path javaRoot = resolveAppMainDir().resolve("java/com/masteryip/arkstudio");

        String baseSrc = readUtf8(javaRoot.resolve("BaseActivity.java"));
        assertTrue("BaseActivity must declare activeMediaProjectId()",
                baseSrc.contains("protected String activeMediaProjectId()"));

        String detailSrc = readUtf8(javaRoot.resolve("SimpleFeedDetailActivity.java"));
        assertTrue("SimpleFeedDetailActivity must override activeMediaProjectId() -> effectiveProjectId()",
                Pattern.compile("protected\\s+String\\s+activeMediaProjectId\\s*\\(\\s*\\)\\s*\\{\\s*return\\s+effectiveProjectId\\s*\\(\\s*\\)\\s*;")
                        .matcher(detailSrc).find());

        String imagesSrc = readUtf8(javaRoot.resolve("ui/Images.java"));
        assertTrue("Images.raster must send Cache-Control: no-store to prevent WebView cross-project cache hits",
                imagesSrc.contains("no-store") && imagesSrc.contains("X-ARK-Project"));
        assertTrue("Images.bytes must validate X-ARK-Project-Id against requested project",
                imagesSrc.contains("X-ARK-Project-Id") && imagesSrc.contains("PROJECT_MISMATCH"));

        String[] webViews = {"RichDocumentView.java", "DocumentActivity.java", "ForceSurface.java"};
        Pattern badRasterCall = Pattern.compile("Images\\.raster\\s*\\([^;]*session\\.projectId");
        for (String name : webViews) {
            String src = readUtf8(javaRoot.resolve(name));
            assertTrue(name + " must never pass bare session.projectId to Images.raster()",
                    !badRasterCall.matcher(src).find());
            assertTrue(name + " must pass activeMediaProjectId() when rendering media",
                    src.contains("activeMediaProjectId()"));
            assertTrue(name + " must disable WebView HTTP cache via WebSettings.LOAD_NO_CACHE",
                    src.contains("LOAD_NO_CACHE"));
        }
    }

    /**
     * Consistency-gate user-interaction guards (F-0190 / D-0500 / D-0503):
     * prevents Home unread-on-render disappearance and Recommend pull-to-refresh interception/stale bugs.
     */
    @Test
    public void homeFeedUnreadAndPullToRefreshInteractionGuardsHold() throws IOException {
        Path javaRoot = resolveAppMainDir().resolve("java/com/masteryip/arkstudio");
        String detailSrc = readUtf8(javaRoot.resolve("SimpleFeedDetailActivity.java"));
        int intentStart = detailSrc.indexOf("public static Intent intent(Context c, SimpleFeedModel.FeedItem item)");
        int intentEnd = detailSrc.indexOf("public static Intent intentWithAction(", intentStart);
        assertTrue("SimpleFeedDetailActivity.intent() must stay pure (never mark items read during card layout)",
                intentStart > 0 && intentEnd > intentStart
                        && !detailSrc.substring(intentStart, intentEnd).contains("markFeedItemRead")
                        && !detailSrc.substring(intentStart, intentEnd).contains("/api/needs/seen"));
        assertTrue("SimpleFeedDetailActivity.onCreate() must mark unread read only on actual open",
                detailSrc.contains("EXTRA_UNREAD") && detailSrc.contains("markFeedKeysReadAsync("));

        String shellSrc = readUtf8(javaRoot.resolve("ShellActivity.java"));
        assertTrue("ShellActivity.Page must use NestedScrollView for seamless SwipeRefreshLayout handoff",
                shellSrc.contains("androidx.core.widget.NestedScrollView")
                        && shellSrc.contains("new NestedScrollView(a)"));

        String feedSrc = readUtf8(javaRoot.resolve("SimpleFeedPage.java"));
        assertTrue("SwipeChannelFrame must guard against intercepting diagonal pulls, refreshing, or no-target edges",
                feedSrc.contains("hasChannelTarget(dx)")
                        && feedSrc.contains("!refresher.isRefreshing()")
                        && feedSrc.contains("absY * 1.45f")
                        && feedSrc.contains("syncProgressOffset("));
        assertTrue("SimpleFeedPage must block descendant focus jumps and preserve scroll on background/mutation reloads (T-0757)",
                feedSrc.contains("FOCUS_BLOCK_DESCENDANTS")
                        && feedSrc.contains("new AutoApprovalUi.FeedController(a, reloadRun, bgSyncRun)")
                        && feedSrc.contains("if (hasMutation) load(true, false);")
                        && feedSrc.contains("if (scrollTop && scroll != null) scroll.smoothScrollTo(0, 0);"));

        String cacheSrc = readUtf8(javaRoot.resolve("SimpleFeedCache.java"));
        assertTrue("SimpleFeedCache.fetchParallel(forceFresh) must use getFresh and surface board errors",
                cacheSrc.contains("forceFresh ? bounded.getFresh(\"/api/bootstrap\")")
                        && cacheSrc.contains("forceFresh ? sc.getFresh(\"/api/needs/new\")")
                        && cacheSrc.contains("if (forceFresh && board == null && firstError != null) throw firstError;"));
    }

    private static Map<String, String> parseXmlKeyMap(List<Path> xmlFiles, String tagName) throws Exception {
        Map<String, String> out = new HashMap<>();
        DocumentBuilderFactory factory = DocumentBuilderFactory.newInstance();
        DocumentBuilder builder = factory.newDocumentBuilder();
        for (Path xml : xmlFiles) {
            Document doc = builder.parse(xml.toFile());
            NodeList nodes = doc.getElementsByTagName(tagName);
            for (int i = 0; i < nodes.getLength(); i++) {
                Element el = (Element) nodes.item(i);
                String name = el.getAttribute("name");
                if (name != null && !name.isEmpty()) {
                    out.put(name, el.getTextContent() == null ? "" : el.getTextContent().trim());
                }
            }
        }
        return out;
    }

    @Test
    public void enAndZhStringResourcesStayInParity() throws Exception {
        Path resDir = resolveAppMainDir().resolve("res");
        List<Path> enFiles = new ArrayList<>();
        List<Path> zhFiles = new ArrayList<>();
        try (Stream<Path> s = Files.list(resDir.resolve("values"))) {
            s.filter(p -> p.getFileName().toString().startsWith("strings")
                    && p.toString().endsWith(".xml")).sorted().forEach(enFiles::add);
        }
        try (Stream<Path> s = Files.list(resDir.resolve("values-zh"))) {
            s.filter(p -> p.getFileName().toString().startsWith("strings")
                    && p.toString().endsWith(".xml")).sorted().forEach(zhFiles::add);
        }
        Map<String, String> enKeys = parseXmlKeyMap(enFiles, "string");
        Map<String, String> zhKeys = parseXmlKeyMap(zhFiles, "string");
        assertTrue("Expected >2000 EN string keys, got " + enKeys.size(), enKeys.size() > 2000);

        Set<String> extraZh = new TreeSet<>(zhKeys.keySet());
        extraZh.removeAll(enKeys.keySet());
        assertTrue("Extra ZH-only string keys missing in EN: " + extraZh, extraZh.isEmpty());

        Set<String> missingZh = new TreeSet<>(enKeys.keySet());
        missingZh.removeAll(zhKeys.keySet());
        missingZh.remove("app_name");
        assertTrue("EN string keys missing ZH translation: " + missingZh, missingZh.isEmpty());
    }

    @Test
    public void semanticColorTokensStaySyncedLightAndDark() throws Exception {
        Path resDir = resolveAppMainDir().resolve("res");
        Map<String, String> light = parseXmlKeyMap(
                Collections.singletonList(resDir.resolve("values/colors.xml")), "color");
        Map<String, String> dark = parseXmlKeyMap(
                Collections.singletonList(resDir.resolve("values-night/colors.xml")), "color");

        Set<String> lightSem = new TreeSet<>();
        Set<String> darkSem = new TreeSet<>();
        for (String k : light.keySet()) if (k.startsWith("ark_sem_")) lightSem.add(k);
        for (String k : dark.keySet()) if (k.startsWith("ark_sem_")) darkSem.add(k);

        assertTrue("Expected >=40 semantic color tokens, got " + lightSem.size(), lightSem.size() >= 40);
        assertEquals("Light/Dark ark_sem_* color keys must stay in 1:1 parity", lightSem, darkSem);

        // Canonical D-0113 / D-0114 semantic hue invariants (warm orange unread != red error)
        assertEquals("#C25400", light.get("ark_unread_badge").toUpperCase(Locale.ROOT));
        assertEquals("#C25400", dark.get("ark_unread_badge").toUpperCase(Locale.ROOT));
        assertEquals("#BC5100", light.get("ark_sem_unread").toUpperCase(Locale.ROOT));
        assertEquals("#FB923C", dark.get("ark_sem_unread").toUpperCase(Locale.ROOT));
        assertEquals("#DC2626", light.get("ark_sem_error").toUpperCase(Locale.ROOT));
        assertEquals("#F87171", dark.get("ark_sem_error").toUpperCase(Locale.ROOT));
        assertEquals("#B45309", light.get("ark_sem_warn").toUpperCase(Locale.ROOT));
        assertEquals("#F59E0B", dark.get("ark_sem_warn").toUpperCase(Locale.ROOT));
        assertEquals("#15803D", light.get("ark_sem_ok").toUpperCase(Locale.ROOT));
        assertEquals("#34D399", dark.get("ark_sem_ok").toUpperCase(Locale.ROOT));
    }

    @Test
    public void ownedJavaFilesCarryStandardCopyrightAndSpdxHeader() throws IOException {
        Path srcDir = resolveAppMainDir().toAbsolutePath().normalize().getParent();
        Path appDir = srcDir.getParent();
        Path androidDir = appDir.getParent();
        List<Path> roots = new ArrayList<>();
        roots.add(srcDir.resolve("main/java"));
        roots.add(srcDir.resolve("test/java"));
        Path sharedUpdate = androidDir.resolve("shared/update");
        if (Files.isDirectory(sharedUpdate)) {
            roots.add(sharedUpdate);
        }

        List<String> missing = new ArrayList<>();
        int checked = 0;
        for (Path root : roots) {
            try (Stream<Path> s = Files.walk(root)) {
                List<Path> files = new ArrayList<>();
                s.filter(p -> p.toString().endsWith(".java")).sorted().forEach(files::add);
                for (Path f : files) {
                    checked++;
                    List<String> lines = Files.readAllLines(f, StandardCharsets.UTF_8);
                    StringBuilder head = new StringBuilder();
                    for (int i = 0; i < Math.min(10, lines.size()); i++) {
                        head.append(lines.get(i)).append('\n');
                    }
                    String h = head.toString();
                    if (!h.contains("Copyright (c) 2026 Raymon Yip (MasterYip).")
                            || !h.contains("SPDX-License-Identifier: AGPL-3.0-only")) {
                        missing.add(androidDir.relativize(f).toString());
                    }
                }
            }
        }
        assertTrue("Expected >250 Java files checked for license header, got " + checked, checked > 250);
        assertTrue("Owned Java files missing standard Copyright/SPDX header (run scripts/apply_license_headers.py):\n"
                + String.join("\n", missing), missing.isEmpty());
    }

    @Test
    public void conversationPullToLoadOlderInteractionGuardsHold() throws IOException {
        Path pkg = resolveAppMainDir().resolve("java/com/masteryip/arkstudio");
        String scrollCtrl = readUtf8(pkg.resolve("SessionScrollController.java"));
        assertTrue("SessionScrollController must detect downward top pull when already at scrollY==0",
                scrollCtrl.contains("onTopPullMove"));

        String runSrc = readUtf8(pkg.resolve("RunActivity.java"));
        assertTrue("RunActivity.poll() must not cancel an in-flight triggerLoadOlder() request",
                runSrc.contains("if (!polling || loadingOlder) return;"));
        assertTrue("RunActivity.reload() must bypass read cache (getFresh) when loading older transcript",
                runSrc.contains("client.getFresh(path + query)"));
        assertTrue("RunActivity.triggerLoadOlder() must cancel pending poller callbacks",
                runSrc.contains("Async.main().removeCallbacks(poller);"));

        String asstSrc = readUtf8(pkg.resolve("AssistantActivity.java"));
        assertTrue("AssistantActivity must wire SessionScrollController onLoadOlder callback",
                asstSrc.contains("new SessionScrollController(\n                this, stage, scroll, content, message, olderLoadAction)"));
        assertTrue("AssistantActivity pull-to-refresh must load older messages when available",
                asstSrc.contains("hasOlderMessagesAvailable() && !loadingOlder"));
        assertTrue("AssistantActivity must defer loadOlderMessages on next frame instead of dropping during layout",
                asstSrc.contains("pendingOlderLoadAfterLayout"));

        String convSrc = readUtf8(pkg.resolve("AgentConversationActivity.java"));
        assertTrue("AgentConversationActivity must queue pendingOlder when poll is in flight",
                convSrc.contains("pendingOlder"));
        assertTrue("AgentConversationActivity pull-to-refresh must fetch earlier messages when more is true",
                convSrc.contains("if (more) fetch(true); else refreshNow();"));
    }

    @Test
    public void autoApprovalVisibilityAndAssistantAntiFreezeGuardsHold() throws IOException {
        Path pkg = resolveAppMainDir().resolve("java/com/masteryip/arkstudio");
        String aaUi = readUtf8(pkg.resolve("AutoApprovalUi.java"));
        assertTrue("AutoApprovalUi must filter fetched records by effective auto-approval policy (T-0671)",
                aaUi.contains("AutoApprovalModel.filterVisibleRecords("));
        assertTrue("AutoApprovalUi.lookupChecked must re-verify record visibility with fallbackKind",
                aaUi.contains("AutoApprovalModel.isRecordVisible("));

        String aaSettings = readUtf8(pkg.resolve("SettingsAutoApprovalSection.java"));
        assertTrue("SettingsAutoApprovalSection must invalidate all project caches after personal settings change",
                aaSettings.contains("AutoApprovalUi.invalidateAll("));
        assertTrue("SettingsAutoApprovalSection must filter recent records with effective policy",
                aaSettings.contains("AutoApprovalModel.filterVisibleRecords("));

        String detailActions = readUtf8(pkg.resolve("SimpleDetailReviewActions.java"));
        assertTrue("SimpleDetailReviewActions must use lookupChecked with initialKind for decision pre-selection",
                detailActions.contains("AutoApprovalUi.lookupChecked("));

        String msgViews = readUtf8(pkg.resolve("AssistantMessageViews.java"));
        assertTrue("AssistantMessageViews must sanitize saved assistant messages before native Markdown inflation (D-0511)",
                msgViews.contains("AssistantWindowPolicy.sanitizeForDisplay(body, false)"));

        String liveUi = readUtf8(pkg.resolve("AssistantLiveUi.java"));
        assertTrue("AssistantLiveUi must sanitize streaming assistant answers before Markdown inflation (D-0511)",
                liveUi.contains("AssistantWindowPolicy.sanitizeForDisplay(raw, true)"));
    }

    @Test
    public void readingFeedNewTagRemovalAndTokenCurveEntryGuardsHold() throws IOException {
        Path pkg = resolveAppMainDir().resolve("java/com/masteryip/arkstudio");
        String cardSrc = readUtf8(pkg.resolve("ZhihuReviewCardView.java"));
        assertFalse("Reading feed cards already highlight unread rows; must not render redundant simple_badge_new tag (T-0407/D-0925)",
                cardSrc.contains("simple_badge_new"));
        assertTrue("ZhihuReviewCardView authorRow must place author/line/project inside weighted authorLeft so right pills never clip (D-0925)",
                cardSrc.contains("authorRow.addView(authorLeft, Ui.lp(0, Ui.WRAP, 1))"));

        String meSrc = readUtf8(pkg.resolve("SimpleMePage.java"));
        assertFalse("SimpleMePage must not place Token curve entry in top-level Common Settings (RG-369/D-0916/T-1072)",
                meSrc.contains("\"token_curve\""));

        String dispSrc = readUtf8(pkg.resolve("SettingsAppearanceSection.java"));
        assertTrue("SettingsAppearanceSection must host Token curve as a standard selectRow (T-1072)",
                dispSrc.contains("a.getString(R.string.pulse_var_token_curve)"));

        String pulseSrc = readUtf8(pkg.resolve("PulseWindowStore.java"));
        int patchIdx = pulseSrc.indexOf("a.api.patch(\"/api/me\"");
        int toastIdx = pulseSrc.indexOf("a.toast(a.getString(R.string.setp_saved))");
        int appliedAfterPatch = pulseSrc.indexOf("if (onApplied != null) onApplied.run();", toastIdx);
        assertTrue("PulseWindowStore.saveCurvePrefsToServer must reload only after PATCH /api/me completes to avoid stale ReadCache clobber (T-1072)",
                patchIdx > 0 && toastIdx > patchIdx && appliedAfterPatch > toastIdx);
    }

    @Test
    public void mobileSessionFamilyFoldingGuardsHold() throws IOException {
        Path pkg = resolveAppMainDir().resolve("java/com/masteryip/arkstudio");
        String msgSrc = readUtf8(pkg.resolve("SimpleMessagesPage.java"));
        assertTrue("SimpleMessagesPage must fold child sessions via SessionFamilyModel.fold() (T-1119)",
                msgSrc.contains("SessionFamilyModel.fold(")
                        && msgSrc.contains("SessionFamilyUi.buildFamilyBlock(")
                        && msgSrc.contains("expandedFamilyIds"));
        assertTrue("SimpleMessagesPage.appendBoardSessions must preserve parent_id/side_chat_of/forked_from/relation (T-1119)",
                msgSrc.contains("copyFieldIfPresent(item, stub, \"parent_id\")")
                        && msgSrc.contains("copyFieldIfPresent(item, stub, \"side_chat_of\")")
                        && msgSrc.contains("copyFieldIfPresent(item, stub, \"forked_from\")")
                        && msgSrc.contains("copyFieldIfPresent(item, stub, \"relation\")"));

        String runsSrc = readUtf8(pkg.resolve("RunsPage.java"));
        assertTrue("RunsPage must fold child sessions via SessionFamilyModel.fold() and preserve expandedFamilyIds (T-1119)",
                runsSrc.contains("SessionFamilyModel.fold(")
                        && runsSrc.contains("SessionFamilyUi.buildFamilyBlock(")
                        && runsSrc.contains("expandedFamilyIds"));

        String railSrc = readUtf8(pkg.resolve("SessionRail.java"));
        assertTrue("SessionRail must fold child sessions via SessionFamilyModel.fold() when browsing root list (T-1119)",
                railSrc.contains("SessionFamilyModel.fold(")
                        && railSrc.contains("SessionFamilyUi.buildFamilyBlock(")
                        && railSrc.contains("expandedFamilyIds"));

        String familyUiSrc = readUtf8(pkg.resolve("SessionFamilyUi.java"));
        assertFalse("SessionFamilyUi must toggle visibility in-place with zero removeAllViews() calls (T-1119/D-0960)",
                stripComments(familyUiSrc).contains("removeAllViews("));
    }

    @Test
    public void richDocumentWideTableAssetsAndGestureGuardsHold() throws IOException {
        Path main = resolveAppMainDir();
        String css = readUtf8(main.resolve("assets/document/style.css"));
        assertTrue("Rich document tables must use a horizontal scrolling wrapper (T-1137)",
                css.contains(".md-table-wrap") && css.contains("overflow-x: auto"));
        assertTrue("Rich document tables must preserve column headers and avoid character wrapping (T-1137)",
                css.contains("white-space: nowrap") && css.contains("word-break: normal"));

        Path rendererSource = main.resolve("../../../document-renderer/document.js").normalize();
        Path sharedTableSource = main.resolve("../../../../web/js/markdown-tables.js").normalize();
        assertTrue("document-renderer must use the shared Markdown table wrapper (T-1137)",
                readUtf8(rendererSource).contains("markdown-tables.js")
                        && readUtf8(sharedTableSource).contains("md-table-wrap"));
        Path rendererAsset = main.resolve("assets/document/renderer.js.gz");
        String renderer;
        try (GZIPInputStream in = new GZIPInputStream(Files.newInputStream(rendererAsset))) {
            renderer = new String(in.readAllBytes(), StandardCharsets.UTF_8);
        }
        assertTrue("Checked-in renderer.js.gz must be rebuilt with md-table-wrap logic (T-1137)",
                renderer.contains("md-table-wrap"));

        Path rich = main.resolve("java/com/masteryip/arkstudio/RichDocumentView.java");
        String richSrc = readUtf8(rich);
        assertTrue("RichDocumentView must classify horizontal versus vertical gestures (T-1137)",
                richSrc.contains("touchSlop") && richSrc.contains("requestDisallowInterceptTouchEvent"));
        Path detail = main.resolve("java/com/masteryip/arkstudio/SimpleFeedDetailActivity.java");
        String detailSrc = readUtf8(detail);
        assertTrue("Editorial prose styling must skip native Markdown table roots (T-1137)",
                detailSrc.contains("MarkdownTables.TABLE_TAG"));
    }
}
