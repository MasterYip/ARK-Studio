package com.masteryip.arkstudio.qa;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotSame;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.api.ArkClient;

import org.junit.Test;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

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
}
