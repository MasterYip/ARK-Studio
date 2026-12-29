/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.qa;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;

/**
 * Regression guard for T-0981 Android audit fixes (#4 SimpleMapPage RoadmapPanel lifecycle
 * visibility/release & #5 RoadmapScheduleRunUi localized project_key blocked messages).
 */
public final class RoadmapLifecycleAndKeyLocalizationTest {

    private static Path resolveAppMainDir() {
        File cwd = new File(System.getProperty("user.dir", "."));
        File direct = new File(cwd, "src/main");
        if (direct.isDirectory()) return direct.toPath();
        File sub = new File(cwd, "app/src/main");
        if (sub.isDirectory()) return sub.toPath();
        throw new IllegalStateException("Cannot locate Android app/src/main from " + cwd.getAbsolutePath());
    }

    private static String readFile(String relPath) throws IOException {
        return new String(Files.readAllBytes(resolveAppMainDir().resolve(relPath)), StandardCharsets.UTF_8);
    }

    private static String extractMethod(String src, String signature) {
        int start = src.indexOf(signature);
        assertTrue("Missing method signature: " + signature, start >= 0);
        int open = src.indexOf('{', start);
        assertTrue("Missing opening brace for: " + signature, open >= 0);
        int depth = 0;
        for (int i = open; i < src.length(); i++) {
            char ch = src.charAt(i);
            if (ch == '{') depth++;
            else if (ch == '}' && --depth == 0) {
                return src.substring(start, i + 1);
            }
        }
        throw new IllegalStateException("Unbalanced braces for: " + signature);
    }

    @Test
    public void simpleMapPageHidesRestoresAndReleasesRoadmapPanel() throws IOException {
        String src = readFile("java/com/masteryip/arkstudio/SimpleMapPage.java");

        String hideMethod = extractMethod(src, "void hide()");
        assertTrue(
                "SimpleMapPage.hide() must hide roadmapPanel so polling stops and detailBack disables",
                hideMethod.contains("if (roadmapPanel != null) roadmapPanel.setVisibility(View.GONE);"));

        String showMethod = extractMethod(src, "void show()");
        assertTrue(
                "SimpleMapPage.show() must restore roadmapPanel visibility in ROADMAP mode",
                showMethod.contains("if (roadmapPanel != null) roadmapPanel.setVisibility(View.VISIBLE);"));

        String surfacesMethod = extractMethod(src, "private void updateSurfaces()");
        assertTrue(
                "SimpleMapPage.updateSurfaces() must gate roadmapPanel visibility on pageVisible",
                surfacesMethod.contains("ensureRoadmapPanel().setVisibility(pageVisible ? View.VISIBLE : View.GONE);"));

        String releaseMethod = extractMethod(src, "void release()");
        assertTrue(
                "SimpleMapPage.release() must call roadmapPanel.release() and null it out",
                releaseMethod.contains("roadmapPanel.release();") && releaseMethod.contains("roadmapPanel = null;"));
    }

    @Test
    public void roadmapScheduleRunUiUsesLocalizedProjectKeyStringsInsteadOfRawEnumsOrFailureToast() throws IOException {
        String runUi = readFile("java/com/masteryip/arkstudio/RoadmapScheduleRunUi.java");

        assertFalse(
                "RoadmapScheduleRunUi must not leak raw t.blockedReason enum strings into ActionSheet labels",
                runUi.contains("t.blockedReason"));
        assertTrue(
                "RoadmapScheduleRunUi must use localized R.string.roadmap_update_key_blocked in menu labels",
                runUi.contains("R.string.roadmap_update_key_blocked"));
        assertTrue(
                "RoadmapScheduleRunUi must resolve blocked toast via RoadmapScheduleModel.blockedMessageKind",
                runUi.contains("RoadmapScheduleModel.blockedMessageKind(task)"));

        String runTaskMethod = extractMethod(runUi, "private void runTask(");
        assertFalse(
                "Blocked roadmap task tap must not fall back to generic failure toast",
                runTaskMethod.contains("R.string.roadmap_update_failed_generic"));

        String enStrings = readFile("res/values/strings_graph.xml");
        String zhStrings = readFile("res/values-zh/strings_graph.xml");
        String[] requiredKeys = {
            "roadmap_update_key_blocked",
            "roadmap_update_key_no_env",
            "roadmap_update_key_not_allowed",
            "roadmap_update_key_not_allowed_generic",
            "roadmap_update_key_unset",
            "roadmap_update_key_unset_generic",
        };
        for (String key : requiredKeys) {
            String marker = "name=\"" + key + "\"";
            assertTrue("EN strings_graph.xml missing " + key, enStrings.contains(marker));
            assertTrue("ZH strings_graph.xml missing " + key, zhStrings.contains(marker));
        }
    }

    @Test
    public void nowNextSummaryIsTopLevelAndBothCanvasesKeepSharedSwimlaneRail() throws IOException {
        String panel = readFile("java/com/masteryip/arkstudio/RoadmapPanel.java");
        String renderBody = extractMethod(panel, "private void renderBody(boolean preserveViewport)");
        int canvas = panel.indexOf("new RoadmapCanvasView(owner, this)");
        assertFalse("RoadmapPanel must not add a generic Now/Next card above the swimlane canvas",
                renderBody.contains("buildNowNextSection(currentLayout.visibleLanes)"));
        assertTrue("RoadmapPanel must still create the shared roadmap canvas", canvas >= 0);

        String track = readFile("java/com/masteryip/arkstudio/RoadmapTrackCanvas.java");
        String wide = readFile("java/com/masteryip/arkstudio/RoadmapWideCanvas.java");
        assertTrue("Phone canvas must render the original per-lane Now/Next summary", track.contains("col.nowNext.draw(canvas)"));
        assertTrue("Phone canvas must place the per-lane summary before the date grid",
                track.indexOf("col.nowNext.draw(canvas)") < track.indexOf("Date-band grid rules"));
        assertTrue("Phone canvas must reuse finished swimlanes via RoadmapLanePack",
                track.contains("RoadmapLanePack") && track.contains("layout.laneTracks"));
        assertTrue("Phone canvas must keep readable column widths and never divide laneW by routeCount",
                track.contains("RoadmapClarity.railColumnWidthDp") && !track.contains("laneW / Math.max(1, routeCounts"));
        assertTrue("Phone canvas must anchor active tails to the top rail and remove duplicate bottom summary height",
                track.contains("tailY = summaryY + summaryH") && !track.contains("nowBlockH"));
        assertTrue("Phone canvas tails must point upward and render descending sticky dates",
                track.contains("path.lineTo(tx, tailY + dp(1.5f))")
                        && track.contains("path.moveTo(tx, tailY + dp(1f))")
                        && track.contains("labelDescending()"));
        assertTrue("Wide canvas must retain the desktop Now/Next swimlane summary, packed tracks, sticky cards, and chronological bands",
                wide.contains("canvas.drawText(line, nowX")
                        && wide.contains("layout.laneTracks")
                        && wide.contains("RoadmapLanePack.stickyCardPos")
                        && wide.contains("RoadmapLanePack.chronologicalBandIndex"));
        assertTrue("Phone canvas must drive shared-column push-scroll headers with stickyCardPos, packStickySpans, top-bar style, and no side highlight bars",
                track.contains("RoadmapLanePack.stickyCardPos")
                        && track.contains("RoadmapLanePack.packStickySpans")
                        && track.contains("drawSegmentedLaneCard")
                        && !track.contains("col.left + dp(2.8f)")
                        && track.contains("drawCurveKind")
                        && track.contains("fillBranchColors")
                        && !track.contains("if (shared && !headerLane.name.isEmpty()) nowText = headerLane.name"));
        assertTrue("Wide canvas must adopt Web branch kinship colors and remove body span washes",
                wide.contains("fillBranchColors")
                        && wide.contains("drawWideCurveKind")
                        && !wide.contains("withAlpha(hue, dark ? 18 : 9)"));
        assertTrue("RoadmapPanel must route portrait phones vertical and landscape phones/tablets horizontal on rotate (D-1007)",
                panel.contains("RoadmapClarity.useCompactLayout") && panel.contains("onConfigurationChanged("));
        assertTrue("Phone canvas must consume the shared PortraitLayout swimlane model",
                track.contains("RoadmapModel.PortraitLayout"));
        assertTrue("Wide canvas must consume the shared PortraitLayout swimlane model",
                wide.contains("RoadmapModel.PortraitLayout"));

        String runSrc = readFile("java/com/masteryip/arkstudio/RunActivity.java");
        String asstSrc = readFile("java/com/masteryip/arkstudio/AssistantActivity.java");
        String convSrc = readFile("java/com/masteryip/arkstudio/AgentConversationActivity.java");
        String compSrc = readFile("java/com/masteryip/arkstudio/SimpleDetailCommentComposer.java");
        String helperSrc = readFile("java/com/masteryip/arkstudio/RecentImagePreviewHelper.java");
        assertTrue("All 4 composers must wire RecentImagePreviewHelper (T-1180)",
                runSrc.contains("RecentImagePreviewHelper") && asstSrc.contains("RecentImagePreviewHelper")
                        && convSrc.contains("RecentImagePreviewHelper") && compSrc.contains("RecentImagePreviewHelper"));
        assertTrue("RecentImagePreviewHelper must query MediaStore, listen to window focus, and decode thumbnails asynchronously",
                helperSrc.contains("MediaStore.Images.Media") && helperSrc.contains("onWindowFocusGained")
                        && helperSrc.contains("Async.run") && !helperSrc.contains("setImageURI("));
    }
}
