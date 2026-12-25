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
}
