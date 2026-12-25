/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;
import com.masteryip.arkstudio.model.feed.FeedResearchLines;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** JVM unit tests for T-0273 {@link SimpleFeedModel} (Zhihu reading feed & strict click routing). */
public class SimpleFeedModelTest {

    // T-0583: FeedItem.branches = rawItem.branches, falling back to branch: tags; groups union members.
    @Test
    public void feedItemBranchesParseApiFieldThenTagsFallback() throws Exception {
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "Lab");
        SimpleFeedModel.FeedItem api = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "N-1").put("type", "note").put("title", "A")
                .put("branches", new JSONArray().put("rp1").put("rp1/ce37"))
                .put("tags", new JSONArray().put("branch:rp1").put("branch:intact").put("misc")), "assigned");
        assertEquals(Arrays.asList("rp1", "rp1/ce37", "intact"), api.branches);
        assertEquals("rp1  +2", FeedResearchLines.pillLabel(api.branches));

        SimpleFeedModel.FeedItem tagsOnly = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "N-2").put("type", "note").put("title", "B")
                .put("tags", new JSONArray().put("Branch: sgpc").put("topic:x")), "assigned");
        assertEquals(Collections.singletonList("sgpc"), tagsOnly.branches);
        assertEquals("sgpc", FeedResearchLines.pillLabel(tagsOnly.branches));

        SimpleFeedModel.FeedItem none = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "N-3").put("type", "note").put("title", "C").put("tags", new JSONArray().put("misc")), "assigned");
        assertTrue(none.branches.isEmpty());
        assertEquals("", FeedResearchLines.pillLabel(none.branches));
        assertTrue(makeUnit("N-4", "p1", "node", false).branches.isEmpty()); // null rawItem

        SimpleFeedModel.FeedItem group = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("id", "rg-1").put("kind", "review_group").put("title", "G")
                .put("members", new JSONArray()
                        .put(new JSONObject().put("uid", "T-1").put("branches", new JSONArray().put("x")))
                        .put(new JSONObject().put("uid", "T-2").put("tags", new JSONArray().put("branch:y").put("branch:x")))), "review");
        assertEquals(Arrays.asList("x", "y"), group.branches);
        assertEquals(Arrays.asList("a", "b"), FeedResearchLines.forDetail(
                new JSONObject().put("tags", new JSONArray().put("branch:a")),
                new JSONObject().put("branches", new JSONArray().put("a").put("b")), null));
    }

    @Test
    public void parseBoardAggregatesAcrossProjectsAndRoutesTargetsStrictly() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "proj_alpha")
                        .put("name", "Alpha Robotics")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "U-101")
                                                .put("title", "Gripper thermal test")
                                                .put("review_kind", "acceptance")
                                                .put("review_note", "Check peak temp curve")
                                                .put("body", "Short caption for thermal chart.")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-03T10:00:00Z")
                                                .put("comments_open", 2)
                                                .put("review_round", 2)
                                                .put("media", new JSONArray()
                                                        .put(new JSONObject()
                                                                .put("raw_url", "/api/media/12/raw")
                                                                .put("caption", "Thermal plot")
                                                                .put("is_image", true))
                                                        .put(new JSONObject()
                                                                .put("raw_url", "/api/media/13/raw")
                                                                .put("kind", "video")
                                                                .put("caption", "Demo clip"))))
                                        .put(new JSONObject()
                                                .put("uid", "U-102")
                                                .put("title", "Hardware BOM approval")
                                                .put("review_kind", "approval")
                                                .put("body", "Approve revised actuator vendor quote.")
                                                .put("new", false)
                                                .put("updated_at", "2026-12-03T09:00:00Z")))
                                .put("decision", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "D-5")
                                                .put("title", "Select camera mount angle")
                                                .put("type", "decision")
                                                .put("body", "Options:\n- 15 deg\n- 30 deg")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-03T11:30:00Z")))))
                .put(new JSONObject()
                        .put("id", "proj_beta")
                        .put("name", "Beta Vision")
                        .put("groups", new JSONObject()
                                .put("reply", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", 61)
                                                .put("uid", "Q-7")
                                                .put("title", "Agent asks about dataset split")
                                                .put("body", "Should we hold out scene 4? ![preview](media:88)")
                                                .put("author", "codex-agent")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-03T12:00:00Z")))
                                .put("session", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", "sess_9")
                                                .put("title", "Train segmentation model")
                                                .put("status", "running")
                                                .put("new", false)
                                                .put("last_activity_at", "2026-12-03T12:10:00Z"))))));

        List<SimpleFeedModel.FeedItem> items = SimpleFeedModel.parseBoard(board);
        assertEquals(5, items.size());

        // Unread sorted first by updatedAt desc: Q-7 (12:00), D-5 (11:30), U-101 (10:00)
        assertEquals("Q-7", items.get(0).uid);
        assertEquals(SimpleFeedModel.TargetKind.UNIT, items.get(0).targetKind);
        assertEquals("Q-7", items.get(0).unitUid); // Never picks comment numeric id 61!
        assertEquals(SimpleFeedModel.KIND_REPLY, items.get(0).kind);
        assertEquals("proj_beta", items.get(0).projectId);
        assertEquals("Beta Vision", items.get(0).projectName);
        assertEquals("codex-agent", items.get(0).authorLabel);
        assertEquals(1, items.get(0).mediaCount());
        assertEquals("/api/media/88/raw", items.get(0).coverMedia().url);

        assertEquals("D-5", items.get(1).uid);
        assertEquals(SimpleFeedModel.TargetKind.UNIT, items.get(1).targetKind);
        assertEquals(SimpleFeedModel.KIND_DECISION, items.get(1).kind);

        assertEquals("U-101", items.get(2).uid);
        assertEquals(SimpleFeedModel.TargetKind.UNIT, items.get(2).targetKind);
        assertEquals(SimpleFeedModel.KIND_ACCEPTANCE, items.get(2).kind);
        assertEquals(2, items.get(2).mediaCount());
        assertFalse(items.get(2).mediaUrls.get(0).isVideo);
        assertTrue(items.get(2).mediaUrls.get(1).isVideo);
        assertTrue(items.get(2).hasVideo());
        assertEquals(2, items.get(2).commentCount);
        assertEquals(2, items.get(2).round);

        // Session routes to SESSION (not UNIT)
        assertEquals("sess_9", items.get(3).uid);
        assertEquals(SimpleFeedModel.TargetKind.SESSION, items.get(3).targetKind);
        assertEquals("sess_9", items.get(3).sessionId);
        assertEquals("", items.get(3).unitUid);
        assertTrue(items.get(3).isSession());

        assertEquals("U-102", items.get(4).uid);
        assertEquals(SimpleFeedModel.KIND_APPROVAL, items.get(4).kind);

        List<SimpleFeedModel.ProjectOption> projects = SimpleFeedModel.extractProjects(board, items);
        assertEquals(2, projects.size());
        // Sorted by latest activity descending: proj_beta (12:10Z) before proj_alpha (11:30Z)
        assertEquals("proj_beta", projects.get(0).id);
        assertEquals(2, projects.get(0).itemCount);
        assertEquals(1, projects.get(0).unreadCount);
        assertEquals("proj_alpha", projects.get(1).id);
        assertEquals(3, projects.get(1).itemCount);
        assertEquals(2, projects.get(1).unreadCount);
        assertTrue(projects.get(0).latestActivityMs > projects.get(1).latestActivityMs);
    }

    @Test
    public void numericReplyIdsAndReviewGroupsNeverMisrouteAsUnits() throws Exception {
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "Lab");

        // Agent reply with numeric id and no unit uid => PREVIEW_ONLY, unitUid is empty
        JSONObject agentReply = new JSONObject()
                .put("id", 481)
                .put("kind", "agent_reply")
                .put("target", "conv_77")
                .put("title", "Agent follow-up")
                .put("body", "Here is the status summary.");
        SimpleFeedModel.FeedItem replyItem = SimpleFeedModel.fromBoardItem(proj, agentReply, "reply");
        assertNotNull(replyItem);
        assertEquals(SimpleFeedModel.TargetKind.PREVIEW_ONLY, replyItem.targetKind);
        assertEquals("", replyItem.unitUid);
        assertFalse(replyItem.isUnit());

        // Review group with id + members => REVIEW_GROUP, never UNIT
        JSONObject reviewGroup = new JSONObject()
                .put("id", "rg-42")
                .put("kind", "review_group")
                .put("title", "Batch review #4")
                .put("members", new JSONArray().put(new JSONObject().put("uid", "T-1").put("title", "Task 1")));
        SimpleFeedModel.FeedItem groupItem = SimpleFeedModel.fromBoardItem(proj, reviewGroup, "review");
        assertNotNull(groupItem);
        assertEquals(SimpleFeedModel.TargetKind.REVIEW_GROUP, groupItem.targetKind);
        assertEquals("rg-42", groupItem.reviewGroupId);
        assertEquals("", groupItem.unitUid);
        assertTrue(groupItem.isReviewGroup());

        // Session with session_id => SESSION
        JSONObject run = new JSONObject()
                .put("session_id", "run_889")
                .put("title", "Benchmark run");
        SimpleFeedModel.FeedItem runItem = SimpleFeedModel.fromBoardItem(proj, run, "session");
        assertNotNull(runItem);
        assertEquals(SimpleFeedModel.TargetKind.SESSION, runItem.targetKind);
        assertEquals("run_889", runItem.sessionId);
        assertTrue(runItem.isSession());

        // Unit identified via unit_uid / target_uid
        JSONObject altUnit = new JSONObject()
                .put("id", 999)
                .put("target_uid", "T-273")
                .put("title", "Dual mode polish");
        SimpleFeedModel.FeedItem unitItem = SimpleFeedModel.fromBoardItem(proj, altUnit, "assigned");
        assertNotNull(unitItem);
        assertEquals(SimpleFeedModel.TargetKind.UNIT, unitItem.targetKind);
        assertEquals("T-273", unitItem.unitUid);
        assertEquals(SimpleFeedModel.KIND_ASSIGNED, unitItem.kind);
    }

    @Test
    public void parseBootstrapNeedsHandlesSingleItemsAndDeliveries() throws Exception {
        JSONObject autoGroup = new JSONObject()
                .put("key", "deliv-1")
                .put("title", "Eval batch #3")
                .put("members", new JSONArray().put("E-1").put("E-2"))
                .put("parent", new JSONObject().put("uid", "T-99"));
        JSONObject boot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("uid", "E-1")
                        .put("title", "Ablation A")
                        .put("type", "artifact")
                        .put("new", true)
                        .put("updated_at", "2026-12-03T08:00:00Z")
                        .put("auto_group", autoGroup))
                .put(new JSONObject()
                        .put("uid", "E-2")
                        .put("title", "Ablation B")
                        .put("type", "artifact")
                        .put("new", false)
                        .put("updated_at", "2026-12-03T09:00:00Z")
                        .put("auto_group", autoGroup))
                .put(new JSONObject()
                        .put("uid", "D-12")
                        .put("title", "Ship release candidate?")
                        .put("kind", "decision")
                        .put("type", "decision")
                        .put("new", false)
                        .put("updated_at", "2026-12-03T07:00:00Z")));

        List<SimpleFeedModel.FeedItem> items = SimpleFeedModel.parseBootstrapNeeds(boot, "p1", "Main Project");
        assertEquals(2, items.size());
        assertEquals("T-99", items.get(0).uid);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, items.get(0).targetKind);
        assertEquals(SimpleFeedModel.KIND_DELIVERY, items.get(0).kind);
        assertTrue(items.get(0).unread);
        assertEquals("Main Project", items.get(0).projectName);

        assertEquals("D-12", items.get(1).uid);
        assertEquals(SimpleFeedModel.KIND_DECISION, items.get(1).kind);
    }

    @Test
    public void foldExcerptStripsMarkdownAndTruncatesCleanlyForZhihuCards() {
        String md = "# Architecture Spec {#arch}\n\n"
                + "![diagram](media:42)\n"
                + "We **replaced** the legacy `poller` with [event streams](https://example.com).\n"
                + "```java\nint x = 1;\n```\n"
                + "> Key takeaway: latency dropped 40%.\n"
                + "- Item one\n"
                + "2. Item two";

        String full = SimpleFeedModel.foldExcerpt(md, 300);
        assertFalse(full.contains("#"));
        assertFalse(full.contains("```"));
        assertFalse(full.contains("!["));
        assertFalse(full.contains("media:42"));
        assertFalse(full.contains("**"));
        assertFalse(full.contains("`"));
        assertFalse(full.contains("https://example.com"));
        assertTrue(full.contains("Architecture Spec"));
        assertTrue(full.contains("replaced"));
        assertTrue(full.contains("event streams"));
        assertTrue(full.contains("Key takeaway: latency dropped 40%."));

        String shortFold = SimpleFeedModel.foldExcerpt(md, 36);
        assertTrue(shortFold.endsWith("…"));
        assertTrue(shortFold.length() <= 36);
        assertEquals("", SimpleFeedModel.foldExcerpt(null, 80));
        assertEquals("", SimpleFeedModel.foldExcerpt("   \n\t ", 80));

        // Internal GPU/session hash IDs like (gpu_31bee38aa6354e34) must be stripped from feed cards
        String gpuMsg = "T-0129 选项 A 任务空间前瞻快测 (gpu_31bee38aa6354e34) 立即启动";
        String cleaned = SimpleFeedModel.foldExcerpt(gpuMsg, 120);
        assertFalse(cleaned.contains("gpu_31bee38aa6354e34"));
        assertTrue(cleaned.contains("T-0129"));
        assertTrue(cleaned.contains("任务空间前瞻快测"));
        assertTrue(cleaned.contains("立即启动"));
    }

    @Test
    public void filteringSupportsMultiProjectStatusPillsAndReviewQueue() {
        SimpleFeedModel.FeedItem acc = makeUnit("U-1", "p1", SimpleFeedModel.KIND_ACCEPTANCE, true);
        SimpleFeedModel.FeedItem deliv = makeUnit("U-2", "p1", SimpleFeedModel.KIND_DELIVERY, false);
        SimpleFeedModel.FeedItem appr = makeUnit("U-3", "p2", SimpleFeedModel.KIND_APPROVAL, true);
        SimpleFeedModel.FeedItem dec = makeUnit("D-1", "p2", SimpleFeedModel.KIND_DECISION, false);
        SimpleFeedModel.FeedItem assigned = makeUnit("A-1", "p1", SimpleFeedModel.KIND_ASSIGNED, true);
        SimpleFeedModel.FeedItem q = makeUnit("Q-1", "p3", SimpleFeedModel.KIND_QUESTION, true);
        SimpleFeedModel.FeedItem sess = new SimpleFeedModel.FeedItem(
                "S-1", SimpleFeedModel.TargetKind.SESSION, "", "S-1", "",
                "p1", "Project p1", "Session S-1", "", "", "Running",
                SimpleFeedModel.KIND_SESSION, "session", "", "running", false,
                Collections.emptyList(), "", "2026-12-03T10:00:00Z", 0, 0, null, null);
        List<SimpleFeedModel.FeedItem> all = Arrays.asList(acc, deliv, appr, dec, assigned, q, sess);

        // Home Feed FILTER_ALL includes ONLY Home kinds (acceptance/delivery/approval/decision/assigned)
        assertEquals(5, SimpleFeedModel.filter(all, null, SimpleFeedModel.FILTER_ALL).size());
        assertEquals(5, SimpleFeedModel.filter(all, Collections.emptySet(), SimpleFeedModel.FILTER_ALL).size());
        assertEquals(2, SimpleFeedModel.filter(all, null, SimpleFeedModel.FILTER_ACCEPTANCE).size());
        assertEquals(1, SimpleFeedModel.filter(all, null, SimpleFeedModel.FILTER_ASSIGNED).size());

        Set<String> p2Only = new HashSet<>(Collections.singletonList("p2"));
        assertEquals(2, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_ALL).size());
        assertEquals(1, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_APPROVAL).size());
        assertEquals(1, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_DECISION).size());
        assertEquals(0, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_QUESTION).size());

        List<SimpleFeedModel.FeedItem> review = SimpleFeedModel.filterReviewQueue(all, null);
        assertEquals(5, review.size());
        for (SimpleFeedModel.FeedItem it : review) {
            assertTrue(SimpleFeedModel.isHomeFeedKind(it.kind));
        }
    }

    @Test
    public void splitWaterfallColumnsBalancesLeftAndRightHeights() {
        List<SimpleFeedModel.MediaRef> img = Collections.singletonList(
                new SimpleFeedModel.MediaRef("/api/media/9/raw", "img", false));
        List<SimpleFeedModel.FeedItem> items = new java.util.ArrayList<>();
        for (int i = 0; i < 10; i++) {
            boolean hasImg = i % 2 == 0;
            items.add(new SimpleFeedModel.FeedItem(
                    "U-" + i, SimpleFeedModel.TargetKind.UNIT, "U-" + i, "", "",
                    "p1", "Proj",
                    "Item title number " + i + (i % 3 == 0 ? " with a longer second line" : ""),
                    "", "", hasImg ? "Short visual" : "A quote excerpt with medium length text for poster cover",
                    SimpleFeedModel.KIND_ACCEPTANCE, "review", "artifact", "review",
                    i < 3, hasImg ? img : Collections.emptyList(), "agent", "2026-12-03T10:00:00Z",
                    i, 1, null, null));
        }

        SimpleFeedModel.WaterfallColumns cols = SimpleFeedModel.splitWaterfallColumns(items);
        assertEquals(10, cols.left.size() + cols.right.size());
        assertFalse(cols.left.isEmpty());
        assertFalse(cols.right.isEmpty());

        int leftH = 0;
        for (SimpleFeedModel.FeedItem it : cols.left) leftH += SimpleFeedModel.estimateCardHeightDp(it);
        int rightH = 0;
        for (SimpleFeedModel.FeedItem it : cols.right) rightH += SimpleFeedModel.estimateCardHeightDp(it);
        assertTrue("Expected balanced columns, got left=" + leftH + " right=" + rightH,
                Math.abs(leftH - rightH) <= 240);

        SimpleFeedModel.WaterfallColumns empty = SimpleFeedModel.splitWaterfallColumns(Collections.emptyList());
        assertTrue(empty.left.isEmpty());
        assertTrue(empty.right.isEmpty());

        SimpleFeedModel.WaterfallColumns single = SimpleFeedModel.splitWaterfallColumns(
                Collections.singletonList(items.get(0)));
        assertEquals(1, single.left.size());
        assertEquals(0, single.right.size());
    }

    @Test
    public void filterItemsSupportsLiveSearchZhihuChannelsAndProjectRunningAgents() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "p_robot")
                        .put("name", "Robot Arm")
                        .put("pulse", new JSONObject().put("agents", new JSONObject().put("running", 3)))
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "T-10")
                                                .put("title", "Torque calibration curve")
                                                .put("review_kind", "acceptance")
                                                .put("excerpt", "Peak load reaches 42Nm")
                                                .put("comments_open", 5)
                                                .put("new", true)
                                                .put("updated_at", "2026-12-03T10:00:00Z")))
                                .put("decision", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "D-2")
                                                .put("title", "Choose servo supplier")
                                                .put("type", "decision")
                                                .put("new", false)
                                                .put("updated_at", "2026-12-03T11:00:00Z")))))
                .put(new JSONObject()
                        .put("id", "p_web")
                        .put("name", "Web Portal")
                        .put("groups", new JSONObject()
                                .put("session", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", "s_5")
                                                .put("title", "Build frontend bundle")
                                                .put("new", false)
                                                .put("last_activity_at", "2026-12-03T12:00:00Z"))))));

        List<SimpleFeedModel.FeedItem> all = SimpleFeedModel.parseBoard(board);
        assertEquals(3, all.size());

        // ProjectOption extracts runningAgents from pulse and sorts by latest activity descending
        List<SimpleFeedModel.ProjectOption> projects = SimpleFeedModel.extractProjects(board, all);
        assertEquals(2, projects.size());
        assertEquals("p_web", projects.get(0).id);
        assertEquals(0, projects.get(0).runningAgents);
        assertEquals(3, projects.get(1).runningAgents);

        // Following channel without project selection filters unread items
        List<SimpleFeedModel.FeedItem> following = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_FOLLOWING, "");
        assertEquals(1, following.size());
        assertEquals("T-10", following.get(0).uid);

        // Hot (待办) channel keeps reviewable items only, ordered unread/urgency first
        List<SimpleFeedModel.FeedItem> hot = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_HOT, "");
        assertEquals(2, hot.size());
        assertEquals("T-10", hot.get(0).uid);
        assertEquals("D-2", hot.get(1).uid);

        // Live search across title, UID, excerpt, and project name (case-insensitive)
        assertEquals(1, SimpleFeedModel.filterItems(all, null, SimpleFeedModel.FILTER_ALL, "42nm").size());
        assertEquals(1, SimpleFeedModel.filterItems(all, null, SimpleFeedModel.FILTER_ALL, "d-2").size());
        assertEquals(2, SimpleFeedModel.filterItems(all, null, SimpleFeedModel.FILTER_ALL, "robot arm").size());
        assertEquals(0, SimpleFeedModel.filterItems(all, null, SimpleFeedModel.FILTER_ALL, "nonexistent").size());
    }

    @Test
    public void isVideoUrlRecognizesVideoExtensionsAndKind() {
        assertTrue(SimpleFeedModel.isVideoUrl("video", "/api/media/5/raw"));
        assertTrue(SimpleFeedModel.isVideoUrl("", "https://host/clip.mp4?token=1"));
        assertTrue(SimpleFeedModel.isVideoUrl("", "/files/demo.WEBM"));
        assertTrue(SimpleFeedModel.isVideoUrl("", "/files/capture.mkv"));
        assertTrue(SimpleFeedModel.isVideoUrl("", "/files/capture.m4v"));
        assertTrue(SimpleFeedModel.isVideoMedia("", "", "video/quicktime", "/api/media/77/raw"));
        assertFalse(SimpleFeedModel.isVideoUrl("image", "/api/media/5/raw"));
        assertFalse(SimpleFeedModel.isVideoUrl("", "/files/plot.png"));
    }

    @Test
    public void recommendScoreAndSortPrioritizeImportantAndNewestItems() throws Exception {
        long nowMs = SimpleFeedModel.parseTimestampMs("2026-12-03T12:00:00Z");
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "Core");

        // 1. P0 + unread + 10 min ago + decision -> should rank #1
        SimpleFeedModel.FeedItem p0New = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "D-1").put("title", "Critical architecture sign-off")
                .put("priority", "P0").put("new", true)
                .put("updated_at", "2026-12-03T11:50:00Z"), "decision");

        // 2. P1 + overdue + read + 3h ago + approval -> important beats trivial
        SimpleFeedModel.FeedItem p1Overdue = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "T-2").put("title", "Overdue vendor approval")
                .put("importance", "P1").put("overdue", true).put("review_kind", "approval")
                .put("new", false).put("updated_at", "2026-12-03T09:00:00Z"), "review");

        // 3. Same normal importance, 20 min ago (newer)
        SimpleFeedModel.FeedItem normalNewer = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "T-3").put("title", "Recent acceptance check")
                .put("priority", "P2").put("review_kind", "acceptance")
                .put("new", false).put("updated_at", "2026-12-03T11:40:00Z"), "review");

        // 4. Same normal importance, 45 min ago (older within same <1h bucket -> continuous tie-break)
        SimpleFeedModel.FeedItem normalSlightlyOlder = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "T-4").put("title", "Slightly older acceptance check")
                .put("priority", "P2").put("review_kind", "acceptance")
                .put("new", false).put("updated_at", "2026-12-03T11:15:00Z"), "review");

        // 5. Old P2 trivial note (5 days old, read) -> should rank last
        SimpleFeedModel.FeedItem oldTrivial = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "N-5").put("title", "Old status memo")
                .put("priority", "P2").put("new", false)
                .put("updated_at", "2026-11-28T10:00:00Z"), "assigned");

        assertTrue(p0New.isCriticalImportance());
        assertTrue(p1Overdue.isCriticalImportance());
        assertTrue(p0New.isFresh(nowMs));
        assertFalse(oldTrivial.isFresh(nowMs));

        assertTrue(SimpleFeedModel.recommendScore(p0New, nowMs)
                > SimpleFeedModel.recommendScore(p1Overdue, nowMs));
        assertTrue(SimpleFeedModel.recommendScore(p1Overdue, nowMs)
                > SimpleFeedModel.recommendScore(oldTrivial, nowMs));

        List<SimpleFeedModel.FeedItem> list = new java.util.ArrayList<>(Arrays.asList(
                oldTrivial, normalSlightlyOlder, p1Overdue, normalNewer, p0New));
        SimpleFeedModel.sortForRecommend(list, nowMs);

        assertEquals("D-1", list.get(0).uid);
        assertEquals("T-2", list.get(1).uid);
        assertEquals("T-3", list.get(2).uid);
        assertEquals("T-4", list.get(3).uid);
        assertEquals("N-5", list.get(4).uid);

        // filterItems with FILTER_RECOMMEND uses the same smart ranking
        List<SimpleFeedModel.FeedItem> viaFilter = SimpleFeedModel.filterItems(
                Arrays.asList(oldTrivial, p0New, normalNewer),
                null, SimpleFeedModel.FILTER_RECOMMEND, "", nowMs);
        assertEquals("D-1", viaFilter.get(0).uid);
        assertEquals("T-3", viaFilter.get(1).uid);
        assertEquals("N-5", viaFilter.get(2).uid);
    }

    @Test
    public void hotScoreAndSortForHotListRankDiscussionMultiRoundAndActionableFirst() throws Exception {
        long nowMs = SimpleFeedModel.parseTimestampMs("2026-12-03T12:00:00Z");
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "Robotics");

        // High discussion (8 comments), round 3, media attached, unread -> #1 on Hot List
        SimpleFeedModel.FeedItem fiery = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "T-100").put("title", "Motor controller hot discussion")
                .put("review_kind", "acceptance").put("comment_count", 8).put("review_round", 3)
                .put("new", true).put("updated_at", "2026-12-03T11:30:00Z")
                .put("images", new JSONArray().put("/api/media/50/raw")), "review");

        // Medium discussion (2 comments), round 1, P0 decision -> #2
        SimpleFeedModel.FeedItem medium = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "D-20").put("title", "Pick battery chemistry")
                .put("priority", "P0").put("comment_count", 2).put("review_round", 1)
                .put("new", false).put("updated_at", "2026-12-03T10:00:00Z"), "decision");

        // Quiet read review (0 comments, round 0, 4 days old) -> #3
        SimpleFeedModel.FeedItem quiet = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "T-30").put("title", "Minor README check")
                .put("review_kind", "acceptance").put("comment_count", 0).put("review_round", 0)
                .put("new", false).put("updated_at", "2026-11-29T10:00:00Z"), "review");

        int h1 = SimpleFeedModel.hotHeatValue(fiery, nowMs);
        int h2 = SimpleFeedModel.hotHeatValue(medium, nowMs);
        int h3 = SimpleFeedModel.hotHeatValue(quiet, nowMs);
        assertTrue(h1 > h2);
        assertTrue(h2 > h3);
        assertTrue(h3 >= 12);

        List<SimpleFeedModel.FeedItem> hot = SimpleFeedModel.filterItems(
                Arrays.asList(quiet, medium, fiery), null, SimpleFeedModel.FILTER_HOT, "", nowMs);
        assertEquals(3, hot.size());
        assertEquals("T-100", hot.get(0).uid);
        assertEquals("D-20", hot.get(1).uid);
        assertEquals("T-30", hot.get(2).uid);
    }

    @Test
    public void extractMediaCollectsAllJsonArraysAndMarkdownDedupedWithVideoFlags() throws Exception {
        JSONObject unit = new JSONObject()
                .put("uid", "U-77")
                .put("media", new JSONArray()
                        .put(new JSONObject()
                                .put("raw_url", "/api/media/1/raw")
                                .put("caption", "Shot 1")
                                .put("is_image", true))
                        .put(new JSONObject()
                                .put("raw_url", "/api/media/2/raw")
                                .put("mime", "video/mp4")
                                .put("poster_url", "/api/media/20/raw")
                                .put("caption", "Walkthrough")))
                .put("attachments", new JSONArray()
                        .put(new JSONObject()
                                .put("url", "/api/media/3/raw")
                                .put("mime", "image/webp")
                                .put("caption", "Attachment webp"))
                        .put(new JSONObject()
                                .put("url", "/files/report.pdf")
                                .put("mime", "application/pdf")))
                .put("images", new JSONArray()
                        .put("/api/media/1/raw") // duplicate of media[0]
                        .put("https://cdn.example.com/chart.png"))
                .put("preview_media", new JSONArray()
                        .put(new JSONObject().put("url", "/files/sim.mov").put("caption", "Sim clip")))
                .put("files", new JSONArray()
                        .put(new JSONObject().put("url", "/files/demo.mkv").put("caption", "Lab capture")));

        String body = "Look at ![inline photo](media:9) and timestamped clip media:10@0:05-0:12 "
                + "and duplicate ![dup](/api/media/1/raw).";
        String note = "Also check ![note fig](/api/media/project/11/raw)";

        List<SimpleFeedModel.MediaRef> all = SimpleFeedModel.extractMedia(unit, body, note);
        assertEquals(9, all.size());

        assertEquals("/api/media/1/raw", all.get(0).url);
        assertFalse(all.get(0).isVideo);

        assertEquals("/api/media/2/raw", all.get(1).url);
        assertTrue(all.get(1).isVideo);
        assertEquals("/api/media/20/raw", all.get(1).posterUrl);

        assertEquals("/api/media/3/raw", all.get(2).url);
        assertFalse(all.get(2).isVideo);

        assertEquals("https://cdn.example.com/chart.png", all.get(3).url);
        assertFalse(all.get(3).isVideo);

        assertEquals("/files/sim.mov", all.get(4).url);
        assertTrue(all.get(4).isVideo);

        assertEquals("/files/demo.mkv", all.get(5).url);
        assertTrue(all.get(5).isVideo);

        assertEquals("/api/media/9/raw", all.get(6).url);
        assertFalse(all.get(6).isVideo);

        // media:10@0:05-0:12 (index 7? wait: check order!)
        boolean foundClip10 = false;
        boolean foundProject11 = false;
        for (SimpleFeedModel.MediaRef ref : all) {
            if ("/api/media/10/raw".equals(ref.url)) {
                foundClip10 = true;
                assertTrue(ref.isVideo);
            }
            if ("/api/media/project/11/raw".equals(ref.url)) {
                foundProject11 = true;
                assertFalse(ref.isVideo);
            }
        }
        // Wait: all has 9 unique items: 1, 2, 3, chart.png, sim.mov, demo.mkv, 9, 10, project/11!
        assertTrue(foundClip10);
        assertTrue(foundProject11);
    }

    @Test
    public void unwrapsJsonPreviewStripsCodeAndIgnoresApkMediaRefs() throws Exception {
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "PredActorV2");
        JSONObject sessionItem = new JSONObject()
                .put("id", "s_20261204_abc")
                .put("title", "TextDiffusionScaleUp")
                .put("preview", new JSONObject()
                        .put("text", "T-0203 Stage B3a 止损门控已完成。\n```java\npublic class Foo { return 1; }\n```\n$ git push origin main\n已上传新版 APK：[app-r6.apk](media:1245) 以及 bare media:1186。")
                        .put("prompt", "继续推进"))
                .put("actor", "agent:MasterYip#s_20261204_abc")
                .put("new", true);

        SimpleFeedModel.FeedItem item = SimpleFeedModel.fromBoardItem(proj, sessionItem, "session");
        assertNotNull(item);
        assertFalse("Must never leak raw JSON object", item.excerpt.contains("{\"text\""));
        assertFalse("Must strip code blocks & shell commands", item.excerpt.contains("public class") || item.excerpt.contains("git push"));
        assertTrue("Must retain clean Chinese prose", item.excerpt.contains("T-0203 Stage B3a 止损门控已完成"));
        assertEquals("Bare media:1186 and .apk links must NOT become blank image covers", 0, item.mediaCount());
        assertEquals("s_20261204_abc", item.authorSessionId);
        assertEquals("MasterYip/s_…04_abc", item.authorLabel);
        assertTrue(item.authorIsAgent);

        // Truncated raw JSON string fallback
        assertEquals("T-0203 Stage B3a 止损门控",
                SimpleFeedModel.foldExcerpt("{\"text\":\"T-0203 Stage B3a 止损门控", 100));

        // Unit item carrying writer session key for avatar -> dialog routing
        JSONObject unitItem = new JSONObject()
                .put("uid", "T-0273")
                .put("title", "Simple Mode")
                .put("session", "s_202612011527280dc2ee")
                .put("actor", "agent:MasterYip")
                .put("body", "核心进展已完成验证。");
        SimpleFeedModel.FeedItem unitFeed = SimpleFeedModel.fromBoardItem(proj, unitItem, "review");
        assertEquals("s_202612011527280dc2ee", unitFeed.authorSessionId);
        assertEquals("MasterYip/s_…0dc2ee", unitFeed.authorLabel);
        assertTrue(unitFeed.authorIsAgent);
    }

    @Test
    public void homeFeedChannelsIncludeOnlyHomeKindsAndSessionApprovals() throws Exception {
        long nowMs = SimpleFeedModel.parseTimestampMs("2026-12-04T08:00:00Z");
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "p1")
                        .put("name", "ARK")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "U-1")
                                                .put("title", "Acceptance item")
                                                .put("review_kind", "acceptance")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-04T07:50:00Z"))
                                        .put(new JSONObject()
                                                .put("uid", "U-2")
                                                .put("title", "Unit approval item")
                                                .put("review_kind", "approval")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-04T07:45:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "rg-1")
                                                .put("kind", "review_group")
                                                .put("title", "Delivery group")
                                                .put("members", new JSONArray().put(new JSONObject().put("uid", "U-9")))
                                                .put("updated_at", "2026-12-04T07:40:00Z")))
                                .put("decision", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "D-1")
                                                .put("title", "Decision item")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-04T07:35:00Z")))
                                .put("assigned", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "T-88")
                                                .put("title", "Assigned task")
                                                .put("new", false)
                                                .put("updated_at", "2026-12-04T07:30:00Z")))
                                .put("reply", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", 101)
                                                .put("uid", "R-1")
                                                .put("kind", "comment_reply")
                                                .put("title", "Comment reply")
                                                .put("body", "Replying here")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-04T07:55:00Z"))
                                        .put(new JSONObject()
                                                .put("id", 102)
                                                .put("uid", "M-1")
                                                .put("kind", "mention")
                                                .put("title", "Mention item")
                                                .put("body", "@you check this")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-04T07:56:00Z")))
                                .put("session", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", "s_appr")
                                                .put("title", "Session waiting approval")
                                                .put("state", "approval")
                                                .put("new", true)
                                                .put("last_activity_at", "2026-12-04T07:52:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "s_wait")
                                                .put("title", "Session waiting answer")
                                                .put("state", "waiting")
                                                .put("new", true)
                                                .put("last_activity_at", "2026-12-04T07:53:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "s_err")
                                                .put("title", "Session errored")
                                                .put("state", "error")
                                                .put("new", true)
                                                .put("last_activity_at", "2026-12-04T07:54:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "s_done")
                                                .put("title", "Session done")
                                                .put("state", "done")
                                                .put("new", true)
                                                .put("last_activity_at", "2026-12-04T07:51:00Z"))))));

        List<SimpleFeedModel.FeedItem> parsed = SimpleFeedModel.parseBoard(board);
        assertEquals(11, parsed.size());

        List<SimpleFeedModel.FeedItem> recommend = SimpleFeedModel.filterItems(
                parsed, null, SimpleFeedModel.FILTER_RECOMMEND, "", nowMs);
        List<SimpleFeedModel.FeedItem> hot = SimpleFeedModel.filterItems(
                parsed, null, SimpleFeedModel.FILTER_HOT, "", nowMs);

        // Desktop Needs you parity: Home includes ONLY decision/review/assigned units & review groups
        // (excludes replies, mentions, waiting/error/done/approval sessions which belong in Messages).
        Set<String> expectedHomeUids = new HashSet<>(Arrays.asList("U-1", "U-2", "rg-1", "D-1", "T-88"));
        Set<String> actualRecUids = new HashSet<>();
        for (SimpleFeedModel.FeedItem it : recommend) {
            assertTrue("Non-home kind leaked into Recommend: " + it.kind,
                    SimpleFeedModel.isHomeFeedKind(it.kind));
            actualRecUids.add(it.uid);
        }
        assertEquals(expectedHomeUids, actualRecUids);

        Set<String> actualHotUids = new HashSet<>();
        for (SimpleFeedModel.FeedItem it : hot) {
            assertTrue("Non-home kind leaked into Hot: " + it.kind,
                    SimpleFeedModel.isHomeFeedKind(it.kind));
            actualHotUids.add(it.uid);
        }
        assertEquals(expectedHomeUids, actualHotUids);

        // Approval channel returns ONLY unit/review approval items (not session tool-approval alerts)
        List<SimpleFeedModel.FeedItem> approvals = SimpleFeedModel.filterItems(
                parsed, null, SimpleFeedModel.FILTER_APPROVAL, "", nowMs);
        assertEquals(1, approvals.size());
        assertEquals("U-2", approvals.get(0).uid);

        // Assigned channel returns only KIND_ASSIGNED
        List<SimpleFeedModel.FeedItem> assigned = SimpleFeedModel.filterItems(
                parsed, null, SimpleFeedModel.FILTER_ASSIGNED, "", nowMs);
        assertEquals(1, assigned.size());
        assertEquals("T-88", assigned.get(0).uid);
        assertEquals(SimpleFeedModel.KIND_ASSIGNED, assigned.get(0).kind);
    }

    @Test
    public void parseMessageQueuesSeparatesRepliesMentionsWaitingErrorsAndUnseenDone() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "p1")
                        .put("name", "ARK Studio")
                        .put("groups", new JSONObject()
                                // Same UID U-50 exists in review AND in reply/mention -> must NOT be shadowed!
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "U-50")
                                                .put("title", "Shared review unit")
                                                .put("review_kind", "acceptance")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-04T07:00:00Z")))
                                .put("reply", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", 501)
                                                .put("uid", "U-50")
                                                .put("kind", "comment_reply")
                                                .put("title", "Shared review unit")
                                                .put("author_name", "agent:Codex")
                                                .put("body", "Updated the plot as requested.")
                                                .put("parent", new JSONObject().put("body", "**Please** fix the axis labels."))
                                                .put("new", false)
                                                .put("at", "2026-12-04T07:10:00Z"))
                                        .put(new JSONObject()
                                                .put("id", 502)
                                                .put("kind", "agent_reply")
                                                .put("target", "conv_agent_1")
                                                .put("title", "Agent follow-up")
                                                .put("author", "agent:Claude")
                                                .put("body", "Done checking tests.")
                                                .put("new", true)
                                                .put("at", "2026-12-04T07:05:00Z"))
                                        .put(new JSONObject()
                                                .put("id", 503)
                                                .put("uid", "U-50")
                                                .put("kind", "mention")
                                                .put("title", "Shared review unit")
                                                .put("author_name", "Alice")
                                                .put("body", "@MasterYip please check ![fig](media:77)")
                                                .put("new", true)
                                                .put("at", "2026-12-04T07:20:00Z")))
                                .put("question", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "Q-9")
                                                .put("title", "Confirm dataset path")
                                                .put("body", "Should we use v2 splits?")
                                                .put("new", true)
                                                .put("at", "2026-12-04T07:08:00Z")))
                                .put("session", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", "s_wait_1")
                                                .put("title", "Train policy")
                                                .put("state", "waiting")
                                                .put("questions", new JSONArray()
                                                        .put("Enable FP16 mixed precision?")
                                                        .put("Keep batch size 32?"))
                                                .put("new", true)
                                                .put("since", "2026-12-04T07:30:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "s_err_1")
                                                .put("title", "Eval checkpoint")
                                                .put("state", "error")
                                                .put("reason", "CUDA out of memory on GPU 0")
                                                .put("new", true)
                                                .put("since", "2026-12-04T07:25:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "s_done_unseen")
                                                .put("title", "Finished build")
                                                .put("state", "done")
                                                .put("new", true)
                                                .put("since", "2026-12-04T07:40:00Z"))
                                        .put(new JSONObject()
                                                .put("id", "s_done_seen")
                                                .put("title", "Earlier build")
                                                .put("state", "done")
                                                .put("new", false)
                                                .put("since", "2026-12-04T06:00:00Z"))))));

        SimpleFeedModel.MessageQueues q = SimpleFeedModel.parseMessageQueues(board);

        // Replies: unread-first (agent_reply new=true before U-50 new=false)
        assertEquals(2, q.replies.size());
        assertEquals(1, q.unreadReplyCount());
        assertTrue(q.replies.get(0).unread);
        assertTrue(q.replies.get(0).isAgentReply());
        assertEquals("conv_agent_1", q.replies.get(0).agentTarget);
        assertEquals("Claude", q.replies.get(0).authorName);

        SimpleFeedModel.MessageItem unitReply = q.replies.get(1);
        assertEquals("U-50", unitReply.unitUid);
        assertEquals("Please fix the axis labels.", unitReply.parentBody);
        assertEquals("Codex", unitReply.authorName);
        assertFalse(unitReply.isSessionTarget());
        assertEquals(SimpleFeedModel.TargetKind.UNIT, unitReply.toFeedItem().targetKind);

        // Mentions: U-50 mention NOT shadowed by review group, extracts media
        assertEquals(1, q.mentions.size());
        assertEquals(1, q.unreadMentionCount());
        assertEquals("U-50", q.mentions.get(0).unitUid);
        assertEquals(1, q.mentions.get(0).mediaUrls.size());
        assertEquals("/api/media/77/raw", q.mentions.get(0).mediaUrls.get(0).url);

        // Waiting: s_wait_1 (07:30) before Q-9 (07:08); questions[] joined
        assertEquals(2, q.waitingCount());
        SimpleFeedModel.MessageItem sessWait = q.waiting.get(0);
        assertEquals("s_wait_1", sessWait.sessionId);
        assertTrue(sessWait.isSessionTarget());
        assertEquals("Enable FP16 mixed precision?\nKeep batch size 32?", sessWait.body);
        assertEquals(SimpleFeedModel.TargetKind.SESSION, sessWait.toFeedItem().targetKind);
        assertEquals(SimpleFeedModel.TargetKind.UNIT, q.waiting.get(1).toFeedItem().targetKind);

        // Errors: s_err_1 only
        assertEquals(1, q.errorCount());
        assertEquals("s_err_1", q.errors.get(0).sessionId);
        assertEquals("CUDA out of memory on GPU 0", q.errors.get(0).body);
        assertTrue(q.errors.get(0).isSessionTarget());
        assertEquals(SimpleFeedModel.KIND_SESSION_ERROR, q.errors.get(0).toFeedItem().kind);

        // Done sessions: tracked in unseenDoneSessionIds (only new=true) & sessionBoardState, NEVER in message lists
        assertEquals(Collections.singleton("s_done_unseen"), q.unseenDoneSessionIds);
        assertEquals("waiting", q.sessionBoardState.get("s_wait_1"));
        assertEquals("error", q.sessionBoardState.get("s_err_1"));
        assertEquals("done", q.sessionBoardState.get("s_done_unseen"));
        assertEquals("done", q.sessionBoardState.get("s_done_seen"));

        assertEquals(q.replies, q.itemsForCategory(SimpleFeedModel.MSG_CATEGORY_REPLY));
        assertEquals(q.mentions, q.itemsForCategory(SimpleFeedModel.MSG_CATEGORY_MENTION));
        assertEquals(q.waiting, q.itemsForCategory(SimpleFeedModel.MSG_CATEGORY_WAITING));
        assertEquals(q.errors, q.itemsForCategory(SimpleFeedModel.MSG_CATEGORY_ERROR));
    }

    @Test
    public void smartQuerySupportsFuzzyMultiTokenLooseUidCjkAndRanking() {
        SimpleFeedModel.FeedItem apkItem = new SimpleFeedModel.FeedItem(
                "T-0273", SimpleFeedModel.TargetKind.UNIT, "T-0273", "", "",
                "prj_ark", "ARK_Develop", "Android 原生 APK 评论区的折叠与审阅",
                "", "支持瀑布流与知乎排版", "支持瀑布流与知乎排版",
                SimpleFeedModel.KIND_ACCEPTANCE, "review", "task", "review", true,
                Collections.emptyList(), "MasterYip", "2026-12-04T10:00:00Z",
                3, 2, null, null);
        SimpleFeedModel.FeedItem decisionItem = new SimpleFeedModel.FeedItem(
                "D-0042", SimpleFeedModel.TargetKind.UNIT, "D-0042", "", "",
                "prj_ark", "ARK_Develop", "选择传感器标定方案",
                "", "对比 Android 端实测数据", "对比 Android 端实测数据",
                SimpleFeedModel.KIND_DECISION, "decision", "decision", "open", false,
                Collections.emptyList(), "Antigravity", "2026-12-04T09:00:00Z",
                1, 1, null, null);

        // 1. Multi-token out-of-order match
        assertTrue(SimpleFeedModel.matchesQuery(apkItem, "审阅 apk"));
        assertFalse(SimpleFeedModel.matchesQuery(decisionItem, "审阅 apk"));

        // 2. Separator-insensitive & leading-zero-flexible UID match
        assertTrue(SimpleFeedModel.matchesQuery(apkItem, "t273"));
        assertTrue(SimpleFeedModel.matchesQuery(apkItem, "t0273"));
        assertTrue(SimpleFeedModel.matchesQuery(decisionItem, "d42"));

        // 3. Non-contiguous CJK smart match ("评论折叠" -> "评论区的折叠")
        assertTrue(SimpleFeedModel.matchesQuery(apkItem, "评论折叠"));
        assertFalse(SimpleFeedModel.matchesQuery(decisionItem, "评论折叠"));

        // 4. 1-edit-distance typo tolerance ("andriod" -> "Android")
        assertTrue(SimpleFeedModel.matchesQuery(apkItem, "andriod"));

        // 5. Kind alias matching ("决策" matches KIND_DECISION even if not in title)
        assertTrue(SimpleFeedModel.matchesQuery(decisionItem, "决策"));
        assertFalse(SimpleFeedModel.matchesQuery(apkItem, "决策"));

        // 6. Relevance ranking puts title match ahead of body-only match
        List<SimpleFeedModel.FeedItem> ranked = SimpleFeedModel.filterItems(
                Arrays.asList(decisionItem, apkItem), null, SimpleFeedModel.FILTER_ALL, "android");
        assertEquals(2, ranked.size());
        assertEquals("T-0273", ranked.get(0).uid);
        assertEquals("D-0042", ranked.get(1).uid);
    }

    @Test
    public void homeBadgeScopeUnreadPinningAndDecidedDecisionFiltering() throws Exception {
        long nowMs = SimpleFeedModel.parseTimestampMs("2026-12-04T12:00:00Z");
        JSONObject p1 = new JSONObject().put("id", "p1").put("name", "Alpha");
        JSONObject p2 = new JSONObject().put("id", "p2").put("name", "Beta");

        SimpleFeedModel.FeedItem readHighPriority = SimpleFeedModel.fromBoardItem(p1, new JSONObject()
                .put("uid", "T-1").put("title", "Read P0 approval").put("priority", "P0")
                .put("review_kind", "approval").put("status", "review").put("new", false)
                .put("comment_count", 15).put("round", 4)
                .put("updated_at", "2026-12-04T11:55:00Z"), "review");
        SimpleFeedModel.FeedItem unreadLower = SimpleFeedModel.fromBoardItem(p1, new JSONObject()
                .put("uid", "T-2").put("title", "Unread normal approval").put("priority", "P2")
                .put("review_kind", "approval").put("status", "review").put("new", true)
                .put("comment_count", 0).put("round", 1)
                .put("updated_at", "2026-12-04T10:00:00Z"), "review");
        SimpleFeedModel.FeedItem decidedDecision = SimpleFeedModel.fromBoardItem(p1, new JSONObject()
                .put("uid", "D-9").put("title", "Already decided").put("type", "decision")
                .put("status", "done").put("new", false)
                .put("updated_at", "2026-12-04T11:50:00Z"), "decision");
        SimpleFeedModel.FeedItem openDecisionP2 = SimpleFeedModel.fromBoardItem(p2, new JSONObject()
                .put("uid", "D-10").put("title", "Open decision").put("type", "decision")
                .put("status", "open").put("new", false)
                .put("updated_at", "2026-12-04T11:30:00Z"), "decision");
        SimpleFeedModel.FeedItem msgReplyP1 = SimpleFeedModel.fromBoardItem(p1, new JSONObject()
                .put("key", "c:101").put("uid", "T-1").put("title", "Comment reply")
                .put("kind", "reply").put("new", true)
                .put("updated_at", "2026-12-04T11:58:00Z"), "reply");

        List<SimpleFeedModel.FeedItem> all = Arrays.asList(
                readHighPriority, unreadLower, decidedDecision, openDecisionP2, msgReplyP1);

        // 1. Default scope (pending): excludes already-decided D-9 & excludes msg reply; pins unread T-2 to top of 推荐 & 审批!
        List<SimpleFeedModel.FeedItem> rec = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_RECOMMEND, "", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(3, rec.size());
        assertEquals("T-2", rec.get(0).uid); // unread pinned ahead of read P0!

        List<SimpleFeedModel.FeedItem> approvals = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_APPROVAL, "", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(2, approvals.size());
        assertEquals("T-2", approvals.get(0).uid); // unread pinned ahead of read!

        // 2. 热榜 does NOT pin unread ahead of higher-heat item
        List<SimpleFeedModel.FeedItem> hot = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_HOT, "", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals("T-1", hot.get(0).uid);

        // 3. Unread-only scope returns ONLY unread actionable items
        List<SimpleFeedModel.FeedItem> unreadOnly = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_RECOMMEND, "", nowMs, SimpleFeedModel.FEED_SCOPE_UNREAD);
        assertEquals(1, unreadOnly.size());
        assertEquals("T-2", unreadOnly.get(0).uid);

        // 4. All-nodes scope includes already-decided D-9
        List<SimpleFeedModel.FeedItem> allScope = SimpleFeedModel.filterItems(
                all, null, SimpleFeedModel.FILTER_DECISION, "", nowMs, SimpleFeedModel.FEED_SCOPE_ALL);
        assertEquals(2, allScope.size());

        // 5. Home badge: counts ALL pending Home items across filtered projects (excluding reply & decided D-9);
        //    amber (NEW) when unread > 0, grey (SEEN) when unread == 0, label = total pending!
        UnreadBadges.NeedsBadge allProjBadge = SimpleFeedModel.computeHomeBadge(all, null, false);
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, allProjBadge.state);
        assertEquals("3", allProjBadge.label); // T-1, T-2, D-10 (excludes D-9 & msgReplyP1)

        UnreadBadges.NeedsBadge onlyP2Badge = SimpleFeedModel.computeHomeBadge(
                all, Collections.singleton("p2"), false);
        assertEquals(UnreadBadges.NeedsBadge.State.SEEN, onlyP2Badge.state);
        assertEquals("1", onlyP2Badge.label); // D-10 only (read -> grey)

        UnreadBadges.NeedsBadge hiddenBadge = SimpleFeedModel.computeHomeBadge(all, Collections.emptySet(), true);
        assertEquals(UnreadBadges.NeedsBadge.State.NONE, hiddenBadge.state);
    }

    @Test
    public void desktopNeedsYouParityExcludesDecisionRepliesSessionApprovalsAndNonReviewUnits() throws Exception {
        long nowMs = SimpleFeedModel.parseTimestampMs("2026-12-04T19:30:00Z");
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_ark")
                        .put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("decision", new JSONArray())
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("key", "u:T-0273")
                                                .put("kind", "auto_group")
                                                .put("uid", "T-0273")
                                                .put("type", "task")
                                                .put("title", "Android Simple Mode")
                                                .put("new", true)
                                                .put("since", "2026-12-04T19:20:00Z"))
                                        .put(new JSONObject()
                                                .put("key", "u:N-0005")
                                                .put("kind", "review")
                                                .put("uid", "N-0005")
                                                .put("type", "note")
                                                .put("title", "Promo groups")
                                                .put("new", false)
                                                .put("since", "2026-12-04T18:00:00Z")))
                                // Reply on an ALREADY-DECIDED decision node (no status field, type=decision):
                                // MUST stay KIND_REPLY and NEVER appear as a pending decision on Home!
                                .put("reply", new JSONArray()
                                        .put(new JSONObject()
                                                .put("key", "r:99")
                                                .put("kind", "reply")
                                                .put("uid", "D-0108")
                                                .put("type", "decision")
                                                .put("title", "Already decided domain routing")
                                                .put("body", "Got it, thanks!")
                                                .put("new", true)
                                                .put("at", "2026-12-04T19:10:00Z")))
                                // Session awaiting tool approval belongs in Messages (智能体), NEVER Home 审批!
                                .put("session", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", "s_tool_1")
                                                .put("state", "approval")
                                                .put("title", "Agent run waiting approval")
                                                .put("approvals", new JSONArray().put(new JSONObject().put("id", "ap1")))
                                                .put("new", true)
                                                .put("at", "2026-12-04T19:25:00Z"))))));

        List<SimpleFeedModel.FeedItem> parsed = SimpleFeedModel.parseBoard(board);

        // Verify auto_group resolves to AUTO_GROUP (not REVIEW_GROUP or plain UNIT)
        SimpleFeedModel.FeedItem autoGroup = null;
        SimpleFeedModel.FeedItem decisionReply = null;
        SimpleFeedModel.FeedItem approvalSession = null;
        for (SimpleFeedModel.FeedItem it : parsed) {
            if ("T-0273".equals(it.uid)) autoGroup = it;
            if ("D-0108".equals(it.uid)) decisionReply = it;
            if ("s_tool_1".equals(it.uid)) approvalSession = it;
        }
        assertNotNull(autoGroup);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, autoGroup.targetKind);
        assertEquals("T-0273", autoGroup.unitUid);
        assertEquals(SimpleFeedModel.KIND_DELIVERY, autoGroup.kind);
        assertTrue(SimpleFeedModel.matchesStatusPill(autoGroup, SimpleFeedModel.FILTER_ACCEPTANCE));

        assertNotNull(decisionReply);
        assertEquals(SimpleFeedModel.KIND_REPLY, decisionReply.kind);
        assertFalse(SimpleFeedModel.isActionableHomeItem(decisionReply));

        assertNotNull(approvalSession);
        assertEquals(SimpleFeedModel.KIND_SESSION, approvalSession.kind);
        assertFalse(SimpleFeedModel.isActionableHomeItem(approvalSession));

        // Active / open / done / abandoned non-decision units are NOT in Needs you (only status == "review")
        JSONObject stubProj = new JSONObject().put("id", "prj_ark").put("name", "ARK_Develop");
        SimpleFeedModel.FeedItem activeTask = SimpleFeedModel.fromBoardItem(stubProj,
                new JSONObject().put("uid", "T-0300").put("type", "task").put("status", "active").put("title", "Sent back task"), "unit");
        SimpleFeedModel.FeedItem openTask = SimpleFeedModel.fromBoardItem(stubProj,
                new JSONObject().put("uid", "T-0301").put("type", "task").put("status", "open").put("title", "Open task"), "unit");
        SimpleFeedModel.FeedItem reviewTask = SimpleFeedModel.fromBoardItem(stubProj,
                new JSONObject().put("uid", "T-0302").put("type", "task").put("status", "review").put("title", "In review task"), "unit");
        assertFalse(SimpleFeedModel.isActionableHomeItem(activeTask));
        assertFalse(SimpleFeedModel.isActionableHomeItem(openTask));
        assertTrue(SimpleFeedModel.isActionableHomeItem(reviewTask));

        // Home pending feed & badge & project counts ONLY count the 2 true Needs you items (T-0273, N-0005)
        List<SimpleFeedModel.FeedItem> pending = SimpleFeedModel.filterItems(
                parsed, null, SimpleFeedModel.FILTER_RECOMMEND, "", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(2, pending.size());
        assertEquals("T-0273", pending.get(0).uid);
        assertEquals("N-0005", pending.get(1).uid);

        UnreadBadges.NeedsBadge badge = SimpleFeedModel.computeHomeBadge(parsed, null, false);
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, badge.state);
        assertEquals("2", badge.label);

        List<SimpleFeedModel.ProjectOption> pendingProjs = SimpleFeedModel.extractPendingProjects(board, parsed);
        assertEquals(1, pendingProjs.size());
        assertEquals(2, pendingProjs.get(0).itemCount);
        assertEquals(1, pendingProjs.get(0).unreadCount);
    }

    @Test
    public void computeChannelBadgesMarksUnreadAmberAndReadGrey() {
        List<SimpleFeedModel.FeedItem> items = Arrays.asList(
                makeUnit("T-1", "p1", SimpleFeedModel.KIND_ACCEPTANCE, true),
                makeUnit("T-2", "p1", SimpleFeedModel.KIND_ACCEPTANCE, false),
                makeUnit("D-1", "p1", SimpleFeedModel.KIND_DECISION, false),
                makeUnit("A-1", "p2", SimpleFeedModel.KIND_APPROVAL, true));
        String[] channels = {
                SimpleFeedModel.FILTER_ALL,
                SimpleFeedModel.FILTER_HOT,
                SimpleFeedModel.FILTER_ACCEPTANCE,
                SimpleFeedModel.FILTER_APPROVAL,
                SimpleFeedModel.FILTER_DECISION,
                SimpleFeedModel.FILTER_ASSIGNED
        };

        UnreadBadges.NeedsBadge[] badges = SimpleFeedModel.computeChannelBadges(
                items, null, false, channels, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(6, badges.length);
        // 推荐: 4 total, 2 unread -> NEW ("4")
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, badges[0].state);
        assertEquals("4", badges[0].label);
        // 验收: 2 total, 1 unread -> NEW ("2")
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, badges[2].state);
        assertEquals("2", badges[2].label);
        // 审批: 1 total, 1 unread -> NEW ("1")
        assertEquals(UnreadBadges.NeedsBadge.State.NEW, badges[3].state);
        assertEquals("1", badges[3].label);
        // 决策: 1 total, 0 unread -> SEEN ("1")
        assertEquals(UnreadBadges.NeedsBadge.State.SEEN, badges[4].state);
        assertEquals("1", badges[4].label);
        // 分配: 0 -> NONE ("")
        assertEquals(UnreadBadges.NeedsBadge.State.NONE, badges[5].state);
        assertEquals("", badges[5].label);

        // Project scope filter (p1 only) excludes p2 approval
        Set<String> onlyP1 = new HashSet<>(Collections.singletonList("p1"));
        UnreadBadges.NeedsBadge[] scoped = SimpleFeedModel.computeChannelBadges(
                items, onlyP1, false, channels, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals("3", scoped[0].label);
        assertEquals(UnreadBadges.NeedsBadge.State.NONE, scoped[3].state);
    }

    @Test
    public void tightenedSearchPrecisionGlobalScopeAndAssigneeFilter() throws Exception {
        long nowMs = SimpleFeedModel.parseTimestampMs("2026-12-05T08:00:00Z");
        JSONObject rawAlice = new JSONObject().put("uid", "T-0501").put("assignee", "Alice").put("status", "done");
        JSONObject rawBob = new JSONObject().put("uid", "T-0502").put("assignee", "Bob").put("status", "review");
        JSONObject rawUnassigned = new JSONObject().put("uid", "N-0503").put("status", "active");

        SimpleFeedModel.FeedItem doneNode = new SimpleFeedModel.FeedItem(
                "T-0501", SimpleFeedModel.TargetKind.UNIT, "T-0501", "", "",
                "p2", "BetaProj", "GPU 调度队列优化",
                "", "支持抢占调度", "支持抢占调度",
                SimpleFeedModel.KIND_OTHER, "unit", "task", "done", false,
                Collections.emptyList(), "Alice", "2026-12-05T07:00:00Z",
                0, 1, rawAlice, null);
        SimpleFeedModel.FeedItem noisyBodyNode = new SimpleFeedModel.FeedItem(
                "T-0502", SimpleFeedModel.TargetKind.UNIT, "T-0502", "", "",
                "p1", "ARK_Develop", "页面布局微调",
                "", "先评论再看结果，中途折返最后叠加槽位 slot", "先评论再看结果，中途折返最后叠加槽位 slot",
                SimpleFeedModel.KIND_ACCEPTANCE, "review", "task", "review", true,
                Collections.emptyList(), "Bob", "2026-12-05T07:30:00Z",
                0, 1, rawBob, null);
        SimpleFeedModel.FeedItem unassignedNode = new SimpleFeedModel.FeedItem(
                "N-0503", SimpleFeedModel.TargetKind.UNIT, "N-0503", "", "",
                "p1", "ARK_Develop", "传感器标定笔记",
                "", "记录实测参数", "记录实测参数",
                SimpleFeedModel.KIND_ACCEPTANCE, "review", "note", "review", false,
                Collections.emptyList(), "", "2026-12-05T06:00:00Z",
                0, 1, rawUnassigned, null);

        // 1. Tight precision: scattered CJK chars in long body ("评论折叠") MUST NOT match
        assertFalse(SimpleFeedModel.matchesQuery(noisyBodyNode, "评论折叠"));
        // Cross-field Latin subsequence ("arm" across ARK + review + ...) MUST NOT match
        assertFalse(SimpleFeedModel.matchesQuery(noisyBodyNode, "arm"));
        // Short 4-letter typo ("plot" vs body "slot") MUST NOT match
        assertFalse(SimpleFeedModel.matchesQuery(noisyBodyNode, "plot"));
        // Direct UID / title match hits doneNode accurately
        assertTrue(SimpleFeedModel.matchesQuery(doneNode, "t501"));
        assertTrue(SimpleFeedModel.matchesQuery(doneNode, "调度队列"));

        // 2. Search ignores project filter, assignee filter, channel tab, and pending scope
        List<SimpleFeedModel.FeedItem> all = Arrays.asList(doneNode, noisyBodyNode, unassignedNode);
        Set<String> onlyP1 = new HashSet<>(Collections.singletonList("p1"));
        Set<String> onlyBob = new HashSet<>(Collections.singletonList("bob"));
        List<SimpleFeedModel.FeedItem> searchHits = SimpleFeedModel.filterItems(
                all, onlyP1, onlyBob, SimpleFeedModel.FILTER_DECISION, "t501", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, searchHits.size());
        assertEquals("T-0501", searchHits.get(0).uid);

        // 3. Assignee extraction & filtering in normal browsing mode
        List<SimpleFeedModel.AssigneeOption> opts = SimpleFeedModel.extractAssignees(all, "未指派");
        assertTrue(opts.size() >= 2);
        assertEquals(SimpleFeedModel.UNASSIGNED_ASSIGNEE_KEY, opts.get(opts.size() - 1).key);

        List<SimpleFeedModel.FeedItem> bobOnly = SimpleFeedModel.filterItems(
                all, null, onlyBob, SimpleFeedModel.FILTER_ALL, "", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, bobOnly.size());
        assertEquals("T-0502", bobOnly.get(0).uid);

        Set<String> onlyUnassigned = new HashSet<>(Collections.singletonList(SimpleFeedModel.UNASSIGNED_ASSIGNEE_KEY));
        List<SimpleFeedModel.FeedItem> unOnly = SimpleFeedModel.filterItems(
                all, null, onlyUnassigned, SimpleFeedModel.FILTER_ALL, "", nowMs, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(1, unOnly.size());
        assertEquals("N-0503", unOnly.get(0).uid);
    }

    @Test
    public void computeHomeBadgeMatchesFilteredRecommendChannelAndSessionBadgeOfCount() throws Exception {
        JSONObject rawAlice1 = new JSONObject().put("uid", "T-601").put("assignee", "Alice").put("status", "review");
        JSONObject rawAlice2 = new JSONObject().put("uid", "T-602").put("assignee", "Alice").put("status", "review");
        JSONObject rawBob = new JSONObject().put("uid", "T-603").put("assignee", "Bob").put("status", "open");
        JSONObject rawAliceDone = new JSONObject().put("uid", "T-604").put("assignee", "Alice").put("status", "done");

        SimpleFeedModel.FeedItem aliceUnread = new SimpleFeedModel.FeedItem(
                "T-601", SimpleFeedModel.TargetKind.UNIT, "T-601", "", "",
                "p1", "ARK", "Alice unread review", "", "", "Excerpt",
                SimpleFeedModel.KIND_ACCEPTANCE, "review", "task", "review", true,
                Collections.emptyList(), "Alice", "2026-12-05T08:00:00Z", 0, 1, rawAlice1, null);
        SimpleFeedModel.FeedItem aliceRead = new SimpleFeedModel.FeedItem(
                "T-602", SimpleFeedModel.TargetKind.UNIT, "T-602", "", "",
                "p1", "ARK", "Alice read review", "", "", "Excerpt",
                SimpleFeedModel.KIND_ACCEPTANCE, "review", "task", "review", false,
                Collections.emptyList(), "Alice", "2026-12-05T07:00:00Z", 0, 1, rawAlice2, null);
        SimpleFeedModel.FeedItem bobUnread = new SimpleFeedModel.FeedItem(
                "T-603", SimpleFeedModel.TargetKind.UNIT, "T-603", "", "",
                "p1", "ARK", "Bob unread decision", "", "", "Excerpt",
                SimpleFeedModel.KIND_DECISION, "decision", "decision", "open", true,
                Collections.emptyList(), "Bob", "2026-12-05T09:00:00Z", 0, 1, rawBob, null);
        SimpleFeedModel.FeedItem aliceDone = new SimpleFeedModel.FeedItem(
                "T-604", SimpleFeedModel.TargetKind.UNIT, "T-604", "", "",
                "p1", "ARK", "Alice done task", "", "", "Excerpt",
                SimpleFeedModel.KIND_OTHER, "unit", "task", "done", false,
                Collections.emptyList(), "Alice", "2026-12-05T06:00:00Z", 0, 0, rawAliceDone, null);
        List<SimpleFeedModel.FeedItem> items = Arrays.asList(aliceUnread, aliceRead, bobUnread, aliceDone);

        Set<String> visibleProjects = Collections.singleton("p1");
        Set<String> onlyAlice = Collections.singleton("alice");
        String[] channels = { SimpleFeedModel.FILTER_ALL };

        // Filtered by assignee=Alice under pending scope: 2 items (1 unread, 1 read), matching 推荐 badge
        UnreadBadges.NeedsBadge filteredPending = SimpleFeedModel.computeHomeBadge(
                items, visibleProjects, onlyAlice, false, SimpleFeedModel.FEED_SCOPE_PENDING);
        UnreadBadges.NeedsBadge[] channelPending = SimpleFeedModel.computeChannelBadges(
                items, visibleProjects, onlyAlice, false, channels, SimpleFeedModel.FEED_SCOPE_PENDING);
        assertEquals(2, filteredPending.total);
        assertEquals(1, filteredPending.unseen);
        assertEquals(channelPending[0].total, filteredPending.total);
        assertEquals(channelPending[0].unseen, filteredPending.unseen);

        // Filtered by feedScope=unread (all assignees): 2 unread items
        UnreadBadges.NeedsBadge unreadScope = SimpleFeedModel.computeHomeBadge(
                items, visibleProjects, Collections.emptySet(), false, SimpleFeedModel.FEED_SCOPE_UNREAD);
        UnreadBadges.NeedsBadge[] channelUnread = SimpleFeedModel.computeChannelBadges(
                items, visibleProjects, Collections.emptySet(), false, channels, SimpleFeedModel.FEED_SCOPE_UNREAD);
        assertEquals(2, unreadScope.total);
        assertEquals(2, unreadScope.unseen);
        assertEquals(channelUnread[0].total, unreadScope.total);

        // UnreadBadges.SessionBadge.ofCount aggregates replies + mentions + waiting + unread sessions
        UnreadBadges.SessionBadge msgBadge = UnreadBadges.SessionBadge.ofCount(9, false);
        assertEquals(9, msgBadge.count);
        assertEquals(UnreadBadges.SessionBadge.State.NEW, msgBadge.state);
        assertEquals("9", msgBadge.label);
        UnreadBadges.SessionBadge errBadge = UnreadBadges.SessionBadge.ofCount(3, true);
        assertEquals(3, errBadge.count);
        assertEquals(UnreadBadges.SessionBadge.State.ERROR, errBadge.state);
        UnreadBadges.SessionBadge emptyBadge = UnreadBadges.SessionBadge.ofCount(0, false);
        assertEquals(0, emptyBadge.count);
        assertEquals(UnreadBadges.SessionBadge.State.NONE, emptyBadge.state);
    }

    @Test
    public void computeMessagesBadgeFastMatchesFullQueuesWithScopeDedupAndOptimisticRead() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "p1")
                        .put("groups", new JSONObject()
                                .put("reply", new JSONArray()
                                        .put(new JSONObject().put("id", 1).put("kind", "comment_reply").put("new", true))
                                        .put(new JSONObject().put("id", 2).put("kind", "mention").put("new", true))
                                        .put(new JSONObject().put("id", 3).put("kind", "comment_reply").put("new", false)))
                                .put("question", new JSONArray()
                                        .put(new JSONObject().put("uid", "Q-1").put("new", true)))
                                .put("session", new JSONArray()
                                        .put(new JSONObject().put("id", "s_wait").put("state", "waiting"))
                                        .put(new JSONObject().put("id", "s_done_p1").put("state", "done"))
                                        .put(new JSONObject().put("id", "s_done_seen").put("state", "done").put("new", false)))))
                .put(new JSONObject()
                        .put("id", "p2")
                        .put("groups", new JSONObject()
                                .put("session", new JSONArray()
                                        .put(new JSONObject().put("id", "s_done_p2").put("state", "done"))
                                        .put(new JSONObject().put("id", "s_err_p2").put("state", "error"))))));

        // Fallback has s_done_p1 (already counted -> deduped) + s_extra (counted once)
        UnreadBadges.SessionBadge fallback = UnreadBadges.SessionBadge.fromNotices(new JSONObject()
                .put("items", new JSONArray()
                        .put(new JSONObject().put("id", "s_done_p1").put("outcome", "done"))
                        .put(new JSONObject().put("id", "s_extra").put("outcome", "done"))));

        // All-projects scope: 2 unread replies/mentions + 2 waiting (Q-1, s_wait) + 4 extra sessions (s_done_p1, s_done_p2, s_err_p2, s_extra) = 8, hasErr = true
        UnreadBadges.SessionBadge allScope = SimpleFeedModel.computeMessagesBadgeFast(
                board, "p1", true, fallback, sid -> false);
        assertEquals(8, allScope.count);
        assertEquals(UnreadBadges.SessionBadge.State.ERROR, allScope.state);

        // Single-project scope (p1 only): drops s_done_p2 and s_err_p2 from session count -> 6
        UnreadBadges.SessionBadge singleScope = SimpleFeedModel.computeMessagesBadgeFast(
                board, "p1", false, fallback, sid -> false);
        assertEquals(6, singleScope.count);

        // Optimistically read s_done_p1 & s_done_p2 excluded immediately -> 8 - 2 = 6
        UnreadBadges.SessionBadge optRead = SimpleFeedModel.computeMessagesBadgeFast(
                board, "p1", true, fallback, sid -> "s_done_p1".equals(sid) || "s_done_p2".equals(sid));
        assertEquals(6, optRead.count);
    }

    @Test
    public void parseMessageQueuesAndFastBadgeCollapseDuplicateReviewGroupBatchReplies() throws Exception {
        String rgParent = "[review group RG-23 “宣传片 v16 交付验收”] 建议减少截图";
        String identicalReply = "收到！完全明白，立即按两项要求升级 v16 第 2 轮。";
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_ark")
                        .put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("reply", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", 558).put("key", "c:558").put("uid", "T-0278")
                                                .put("kind", "comment_reply").put("title", "宣传片成片")
                                                .put("author_name", "MasterYip").put("body", identicalReply)
                                                .put("parent", new JSONObject().put("body", rgParent))
                                                .put("new", false).put("at", "2026-12-05T05:25:51Z"))
                                        .put(new JSONObject()
                                                .put("id", 559).put("key", "c:559").put("uid", "T-0279")
                                                .put("kind", "comment_reply").put("title", "场景重构")
                                                .put("author_name", "MasterYip").put("body", identicalReply)
                                                .put("parent", new JSONObject().put("body", rgParent))
                                                .put("new", true).put("at", "2026-12-05T05:25:51Z"))
                                        .put(new JSONObject()
                                                .put("id", 560).put("key", "c:560").put("uid", "T-0280")
                                                .put("kind", "comment_reply").put("title", "修复镜头 13")
                                                .put("author_name", "MasterYip").put("body", identicalReply)
                                                .put("parent", new JSONObject().put("body", rgParent))
                                                .put("new", true).put("at", "2026-12-05T05:25:52Z"))
                                        // Distinct reply on the same RG must stay separate
                                        .put(new JSONObject()
                                                .put("id", 561).put("key", "c:561").put("uid", "T-0280")
                                                .put("kind", "comment_reply").put("title", "修复镜头 13")
                                                .put("author_name", "MasterYip").put("body", "补充：另外镜头 13 已单独核验")
                                                .put("parent", new JSONObject().put("body", rgParent))
                                                .put("new", true).put("at", "2026-12-05T05:26:00Z"))))));

        SimpleFeedModel.MessageQueues q = SimpleFeedModel.parseMessageQueues(board);
        assertEquals(2, q.replies.size());
        assertEquals(2, q.unreadReplyCount());

        SimpleFeedModel.MessageItem collapsed = null;
        for (SimpleFeedModel.MessageItem it : q.replies) {
            if (it.body.contains("立即按两项要求")) collapsed = it;
        }
        assertNotNull(collapsed);
        assertEquals("RG-23", collapsed.reviewGroupId);
        assertTrue(collapsed.unread);
        assertEquals(Arrays.asList("c:558", "c:559", "c:560"), collapsed.mergedKeys);
        assertEquals(Arrays.asList("T-0278", "T-0279", "T-0280"), collapsed.mergedUnitUids);

        UnreadBadges.SessionBadge fast = SimpleFeedModel.computeMessagesBadgeFast(
                board, "prj_ark", true, UnreadBadges.SessionBadge.EMPTY, sid -> false);
        assertEquals(2, fast.count);
    }

    @Test
    public void assigneeFilterAttributesReviewGroupsAssignedAndScopesCountsToSelectedProjects() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "prj_pred").put("name", "PredActorV2")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject().put("uid", "T-1").put("title", "Pred 1")
                                                .put("assignee", "MasterYip").put("new", false)))))
                .put(new JSONObject().put("id", "prj_ark").put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject().put("kind", "review_group").put("uid", "RG-25")
                                                .put("title", "RG-25 Delivery").put("assignee", "")
                                                .put("by", "agent:MasterYip").put("new", true)))
                                .put("assigned", new JSONArray()
                                        .put(new JSONObject().put("uid", "T-99").put("title", "Assigned to me")
                                                .put("status", "active").put("new", true)))))
                .put(new JSONObject().put("id", "prj_hidden").put("name", "OtherProj")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject().put("uid", "T-50").put("title", "Hidden proj item")
                                                .put("assignee", "MasterYip").put("new", true))
                                        .put(new JSONObject().put("uid", "T-51").put("title", "Teammate item")
                                                .put("assignee", "ChenZiyan").put("new", false))))));

        List<SimpleFeedModel.FeedItem> items = SimpleFeedModel.parseBoard(board);
        Set<String> selectedProjects = new java.util.LinkedHashSet<>(Arrays.asList("prj_pred", "prj_ark"));
        Set<String> selectedAssignees = Collections.singleton("masteryip");

        // Assignee counts are scoped strictly to the selected projects (3 items in prj_pred+prj_ark, NOT 4 across all projects)
        List<SimpleFeedModel.AssigneeOption> scopedAssignees = SimpleFeedModel.extractAssignees(
                items, selectedProjects, false, SimpleFeedModel.FEED_SCOPE_PENDING, "MasterYip", "未指派");
        assertEquals(1, scopedAssignees.size());
        assertEquals("masteryip", scopedAssignees.get(0).key);
        assertEquals(3, scopedAssignees.get(0).count);

        // RG-25 and groups.assigned are both retained when filtering by MasterYip (not dropped to unassigned)
        List<SimpleFeedModel.FeedItem> filtered = SimpleFeedModel.filterItems(
                items, selectedProjects, selectedAssignees, SimpleFeedModel.FILTER_ALL, "",
                System.currentTimeMillis(), SimpleFeedModel.FEED_SCOPE_PENDING, "MasterYip");
        assertEquals(3, filtered.size());
        UnreadBadges.NeedsBadge homeBadge = SimpleFeedModel.computeHomeBadge(
                items, selectedProjects, selectedAssignees, false,
                SimpleFeedModel.FEED_SCOPE_PENDING, "MasterYip");
        assertEquals(3, homeBadge.total);
        assertEquals(2, homeBadge.unseen);
    }

    @Test
    public void boardSessionPrefsDoneUnreadControlsFinishedSessionUnreadCounts() throws Exception {
        JSONObject baseProjects = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "prj_a").put("name", "Proj A")
                        .put("groups", new JSONObject()
                                .put("session", new JSONArray()
                                        .put(new JSONObject().put("id", "s_done").put("state", "done").put("new", true))
                                        .put(new JSONObject().put("id", "s_wait").put("state", "waiting").put("new", true))))));

        JSONObject offBoard = new JSONObject(baseProjects.toString())
                .put("session_prefs", new JSONObject().put("done_unread", false).put("show_done_unread", false));
        SimpleFeedModel.MessageQueues offQueues = SimpleFeedModel.parseMessageQueues(offBoard);
        assertTrue(offQueues.unseenDoneSessionIds.isEmpty());
        assertEquals(1, offQueues.waiting.size());

        UnreadBadges.SessionBadge fallbackWithDone = UnreadBadges.SessionBadge.fromNotices(new JSONObject()
                .put("items", new JSONArray()
                        .put(new JSONObject().put("id", "s_done").put("outcome", "done"))
                        .put(new JSONObject().put("id", "s_done_extra").put("outcome", "done"))));
        UnreadBadges.SessionBadge offFast = SimpleFeedModel.computeMessagesBadgeFast(
                offBoard, "prj_a", true, fallbackWithDone, sid -> false);
        assertEquals(1, offFast.count);

        JSONObject onBoard = new JSONObject(baseProjects.toString())
                .put("session_prefs", new JSONObject().put("done_unread", true).put("show_done_unread", true));
        SimpleFeedModel.MessageQueues onQueues = SimpleFeedModel.parseMessageQueues(onBoard);
        assertEquals(Collections.singleton("s_done"), onQueues.unseenDoneSessionIds);
        UnreadBadges.SessionBadge onFast = SimpleFeedModel.computeMessagesBadgeFast(
                onBoard, "prj_a", true, fallbackWithDone, sid -> false);
        assertEquals(3, onFast.count);
    }

    @Test
    public void resolveItemAssigneeLabelHandlesDirectMembersAndReviewGroupOpener() throws Exception {
        JSONObject direct = new JSONObject().put("uid", "T-1").put("assignee_effective", "MasterYip");
        assertEquals("MasterYip", SimpleFeedModel.resolveItemAssigneeLabel(direct));

        JSONObject rgFromMembers = new JSONObject()
                .put("uid", "RG-27")
                .put("is_review_group", true)
                .put("members", new JSONArray()
                        .put(new JSONObject().put("uid", "T-10").put("assignee", "MasterYip"))
                        .put(new JSONObject().put("uid", "F-10").put("assignee_effective", "")));
        assertEquals("MasterYip", SimpleFeedModel.resolveItemAssigneeLabel(rgFromMembers));

        JSONObject rgFromOpener = new JSONObject()
                .put("uid", "RG-28")
                .put("is_review_group", true)
                .put("opened_by", "MasterYip")
                .put("members", new JSONArray().put(new JSONObject().put("uid", "T-11")));
        assertEquals("MasterYip", SimpleFeedModel.resolveItemAssigneeLabel(rgFromOpener));

        JSONObject unassigned = new JSONObject().put("uid", "T-12");
        assertEquals("", SimpleFeedModel.resolveItemAssigneeLabel(unassigned));
    }

    @Test
    public void pickNewestTimestampAndReviewGroupMembersPreferLatestUpdateTime() throws Exception {
        assertEquals("2026-12-05T15:30:00Z", SimpleFeedModel.pickNewestTimestamp(
                "2026-12-05T10:00:00Z", "2026-12-05T15:30:00Z", "2026-12-04T09:00:00Z"));

        JSONObject proj = new JSONObject().put("id", "prj_1").put("name", "ARK_Develop");
        JSONObject rg = new JSONObject()
                .put("uid", "RG-30")
                .put("kind", "review_group")
                .put("title", "Updated RG")
                .put("opened_at", "2026-12-05T08:00:00Z")
                .put("members", new JSONArray()
                        .put(new JSONObject().put("uid", "T-1").put("updated_at", "2026-12-05T12:15:00Z"))
                        .put(new JSONObject().put("uid", "F-1").put("updated_at", "2026-12-05T14:45:00Z")));
        SimpleFeedModel.FeedItem parsed = SimpleFeedModel.fromBoardItem(proj, rg, "review");
        assertEquals("2026-12-05T14:45:00Z", parsed.updatedAt);

        assertEquals(com.masteryip.arkstudio.ui.Fmt.parseIso("2026-12-05T15:00:00Z"),
                com.masteryip.arkstudio.ui.Fmt.newestTimestampMs(rg, "opened_at") > 0
                        ? com.masteryip.arkstudio.ui.Fmt.parseIso("2026-12-05T15:00:00Z") : 0L);
        assertEquals(com.masteryip.arkstudio.ui.Fmt.parseIso("2026-12-05T14:45:00Z"),
                com.masteryip.arkstudio.ui.Fmt.newestTimestampMs(rg));
        assertTrue(com.masteryip.arkstudio.ui.Fmt.parseIso("2026-12-05 15:30:00") > 0L);
        assertEquals(1796455800000L, com.masteryip.arkstudio.ui.Fmt.parseIso("1796455800"));
    }

    @Test
    public void parseBoardAndBootstrapRecognizeAutoGroupMembersKindsAndSearch() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_ark")
                        .put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("kind", "auto_group")
                                                .put("uid", "T-0381")
                                                .put("title", "Batch delivery of 3 units")
                                                .put("count", 3)
                                                .put("keys", new JSONArray()
                                                        .put("u:T-0381")
                                                        .put("u:T-0382")
                                                        .put("u:F-0051"))
                                                .put("new", true)
                                                .put("updated_at", "2026-12-06T16:00:00Z"))
                                        .put(new JSONObject()
                                                .put("kind", "auto_group")
                                                .put("uid", "T-0390")
                                                .put("title", "Batch plan approval")
                                                .put("review_kind", "approval")
                                                .put("count", 2)
                                                .put("keys", new JSONArray()
                                                        .put("u:T-0390")
                                                        .put("u:T-0391"))
                                                .put("new", false)
                                                .put("updated_at", "2026-12-06T15:00:00Z"))))));

        List<SimpleFeedModel.FeedItem> boardItems = SimpleFeedModel.parseBoard(board);
        assertEquals(2, boardItems.size());

        SimpleFeedModel.FeedItem delivery = boardItems.get(0);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, delivery.targetKind);
        assertTrue(delivery.isAutoGroup());
        assertEquals("T-0381", delivery.unitUid);
        assertEquals(SimpleFeedModel.KIND_DELIVERY, delivery.kind);
        assertEquals(3, delivery.batchCount());
        assertEquals(Arrays.asList("T-0381", "T-0382", "F-0051"), delivery.groupMemberUids);
        assertTrue(SimpleFeedModel.matchesStatusPill(delivery, SimpleFeedModel.FILTER_ACCEPTANCE));
        assertTrue(SimpleFeedModel.matchesQuery(delivery, "F-0051"));
        assertTrue(SimpleFeedModel.matchesQuery(delivery, "同批提交"));

        SimpleFeedModel.FeedItem approval = boardItems.get(1);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, approval.targetKind);
        assertEquals(SimpleFeedModel.KIND_APPROVAL, approval.kind);
        assertEquals(2, approval.batchCount());
        assertEquals(Arrays.asList("T-0390", "T-0391"), approval.groupMemberUids);
        assertTrue(SimpleFeedModel.matchesStatusPill(approval, SimpleFeedModel.FILTER_APPROVAL));

        // Bootstrap needs_you auto_group -> NeedsCards.DELIVERY -> TargetKind.AUTO_GROUP
        JSONObject agMeta = new JSONObject()
                .put("key", "ag:T-0381")
                .put("title", "Batch delivery of 3 units")
                .put("primary", "T-0381")
                .put("members", new JSONArray().put("T-0381").put("T-0382").put("F-0051"))
                .put("span", 4);
        JSONObject boot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("uid", "T-0381")
                        .put("title", "New session sheet")
                        .put("type", "task")
                        .put("status", "review")
                        .put("review_note", "Check session launch sheet")
                        .put("updated_at", "2026-12-06T16:00:00Z")
                        .put("auto_group", agMeta))
                .put(new JSONObject()
                        .put("uid", "T-0382")
                        .put("title", "AutoGroup in Simple Mode")
                        .put("type", "task")
                        .put("status", "review")
                        .put("updated_at", "2026-12-06T16:01:00Z")
                        .put("auto_group", agMeta)));

        List<SimpleFeedModel.FeedItem> bootItems = SimpleFeedModel.parseBootstrapNeeds(boot, "prj_ark", "ARK_Develop");
        assertEquals(1, bootItems.size());
        SimpleFeedModel.FeedItem bootGroup = bootItems.get(0);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, bootGroup.targetKind);
        assertTrue(bootGroup.isAutoGroup());
        assertEquals(SimpleFeedModel.KIND_DELIVERY, bootGroup.kind);
        assertTrue(bootGroup.groupMemberUids.contains("T-0381"));
        assertTrue(bootGroup.groupMemberUids.contains("T-0382"));

        // Enriching authoritative board AutoGroup with bootstrap AutoGroup keeps TargetKind.AUTO_GROUP + merges keys
        SimpleFeedModel.FeedItem enriched = delivery.enrichFrom(bootGroup);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, enriched.targetKind);
        assertEquals("Check session launch sheet", enriched.reviewNote);
        assertEquals(Arrays.asList("T-0381", "T-0382", "F-0051"), enriched.groupMemberUids);
    }

    @Test
    public void agentIdentityLabelsAndAuthorSessionExtractionCoverWorkedByOwnerSessionAndReplies() throws Exception {
        // 1. Reply item preserves author_label (MasterYip/ARK_Android_A…) and marks isAgent = true
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_wm")
                        .put("name", "WM HOI & Sandbox")
                        .put("groups", new JSONObject()
                                .put("reply", new JSONArray()
                                        .put(new JSONObject()
                                                .put("id", 701)
                                                .put("uid", "D-0209")
                                                .put("kind", "agent_reply")
                                                .put("by", "agent:MasterYip")
                                                .put("author_label", "MasterYip/WM-HOI")
                                                .put("session", "s_20261206112233abcdef")
                                                .put("title", "核对 WM-HOI 全线历史路线图")
                                                .put("body", "分口径看非常清楚")
                                                .put("new", true)
                                                .put("updated_at", "2026-12-07T01:20:00Z"))))));

        SimpleFeedModel.MessageQueues queues = SimpleFeedModel.parseMessageQueues(board);
        assertEquals(1, queues.replies.size());
        SimpleFeedModel.MessageItem reply = queues.replies.get(0);
        assertEquals("MasterYip/WM-HOI", reply.authorName);
        assertEquals("agent:MasterYip", reply.rawAuthor);
        assertTrue(reply.isAgent);
        assertEquals("D-0209", reply.unitUid);
        assertEquals("", reply.sessionId);
        assertEquals("s_20261206112233abcdef", reply.toFeedItem().authorSessionId);

        // 2. extractAuthorSessionId covers owner_session, worked_by[], comments[], and members[]
        JSONObject withOwner = new JSONObject()
                .put("uid", "T-0228")
                .put("owner_session", "s_owner_123456");
        assertEquals("s_owner_123456", SimpleFeedModel.extractAuthorSessionId(withOwner));

        JSONObject withWorkedBy = new JSONObject()
                .put("uid", "T-0228")
                .put("worked_by", new JSONArray()
                        .put(new JSONObject()
                                .put("session", "s_worker_abcdef")
                                .put("label", "MasterYip/PredActorV2")));
        assertEquals("s_worker_abcdef", SimpleFeedModel.extractAuthorSessionId(withWorkedBy));
        assertEquals("MasterYip/PredActorV2", SimpleFeedModel.extractWorkedByLabel(withWorkedBy));

        JSONObject withAgentComment = new JSONObject()
                .put("uid", "T-0229")
                .put("comments", new JSONArray()
                        .put(new JSONObject().put("author", "MasterYip").put("author_kind", "user").put("body", "Question"))
                        .put(new JSONObject().put("author", "agent:MasterYip").put("author_kind", "agent")
                                .put("session", "s_comment_987654").put("body", "Answer")));
        assertEquals("s_comment_987654", SimpleFeedModel.extractAuthorSessionId(withAgentComment));

        JSONObject withMemberSession = new JSONObject()
                .put("uid", "RG-18")
                .put("members", new JSONArray()
                        .put(new JSONObject().put("uid", "T-0228").put("owner_session", "s_member_654321")));
        assertEquals("s_member_654321", SimpleFeedModel.extractAuthorSessionId(withMemberSession));

        // 3. Exact GET /api/units/F-0032 shape: no worked_by, no owner_session, assignee=MasterYip,
        //    0 comments, Agent identity lives in activity[] (actor_label + session)
        JSONObject f0032UserEndpoint = new JSONObject()
                .put("uid", "F-0032")
                .put("assignee", "MasterYip")
                .put("assignee_effective", "MasterYip")
                .put("comments", new JSONArray())
                .put("activity", new JSONArray()
                        .put(new JSONObject()
                                .put("action", "comment.create")
                                .put("actor", "human:ui"))
                        .put(new JSONObject()
                                .put("action", "unit.needs")
                                .put("actor", "agent:MasterYip")
                                .put("actor_label", "MasterYip/qzserver")
                                .put("session", "s_202612040950412a9eef")));
        SimpleFeedModel.AuthorInfo f32Info = SimpleFeedModel.resolveUnitAuthor(
                f0032UserEndpoint, null, null, "MasterYip", "");
        assertTrue(f32Info.isAgent);
        assertEquals("MasterYip/qzserver", f32Info.label);
        assertEquals("s_202612040950412a9eef", f32Info.sessionId);
        assertEquals("s_202612040950412a9eef", SimpleFeedModel.extractAuthorSessionId(f0032UserEndpoint));

        // 4. worked_by[] skips passive writes=0 reader and selects actual writes>0 writer
        JSONObject withPassiveReader = new JSONObject()
                .put("uid", "F-0032")
                .put("worked_by", new JSONArray()
                        .put(new JSONObject()
                                .put("actor", "agent:MasterYip")
                                .put("label", "MasterYip/ARK_Android_A…")
                                .put("session", "s_reader_111111")
                                .put("status", "running")
                                .put("writes", 0)
                                .put("present", "reading"))
                        .put(new JSONObject()
                                .put("actor", "agent:MasterYip")
                                .put("label", "MasterYip/qzserver")
                                .put("session", "s_202612040950412a9eef")
                                .put("status", "finished")
                                .put("writes", 8)));
        SimpleFeedModel.AuthorInfo writerInfo = SimpleFeedModel.resolveUnitAuthor(
                withPassiveReader, null, null, "", "");
        assertTrue(writerInfo.isAgent);
        assertEquals("MasterYip/qzserver", writerInfo.label);
        assertEquals("s_202612040950412a9eef", writerInfo.sessionId);
        assertEquals("s_202612040950412a9eef", SimpleFeedModel.extractAuthorSessionId(withPassiveReader));

        // 5. Pure human unit without Agent activity remains human (isAgent=false)
        JSONObject humanUnit = new JSONObject()
                .put("uid", "N-100")
                .put("assignee", "MasterYip")
                .put("activity", new JSONArray()
                        .put(new JSONObject().put("action", "unit.create").put("actor", "human:MasterYip")));
        SimpleFeedModel.AuthorInfo humanInfo = SimpleFeedModel.resolveUnitAuthor(
                humanUnit, null, null, "", "");
        assertFalse(humanInfo.isAgent);
        assertEquals("MasterYip", humanInfo.label);

        // 6. Review Group (RG-50) with bare created_by="agent:MasterYip" MUST NOT shadow real
        //    session label from /api/me/board (fallbackRaw) or backfilled member unit activity[]
        JSONObject rg50 = new JSONObject()
                .put("id", "RG-50")
                .put("created_by", "agent:MasterYip");
        JSONObject boardRaw = new JSONObject()
                .put("uid", "RG-50")
                .put("by", "agent:MasterYip")
                .put("by_label", "MasterYip/ARK_Android_A…")
                .put("session", "s_20261130114140658bb8");
        SimpleFeedModel.AuthorInfo rgFromBoard = SimpleFeedModel.resolveUnitAuthor(
                null, rg50, boardRaw, "", "");
        assertTrue(rgFromBoard.isAgent);
        assertEquals("MasterYip/ARK_Android_A…", rgFromBoard.label);
        assertEquals("s_20261130114140658bb8", rgFromBoard.sessionId);

        JSONObject memberUnit = new JSONObject()
                .put("uid", "F-0052")
                .put("activity", new JSONArray().put(new JSONObject()
                        .put("action", "unit.create")
                        .put("actor", "agent:MasterYip")
                        .put("actor_label", "MasterYip/ARK_Android_A…")
                        .put("session", "s_20261130114140658bb8")));
        SimpleFeedModel.AuthorInfo rgFromMember = SimpleFeedModel.resolveUnitAuthor(
                memberUnit, rg50, null, "", "");
        assertTrue(rgFromMember.isAgent);
        assertEquals("MasterYip/ARK_Android_A…", rgFromMember.label);
        assertEquals("s_20261130114140658bb8", rgFromMember.sessionId);

        // 7. History / Bookmarks /api/units summary row ONLY carries assignee="MasterYip" (no activity[]).
        //    - extractListRowAuthor() MUST NOT return assignee as the submitting author.
        //    - Preview frame (loadedUnit == null, allowAssigneeFallback == false) MUST return empty AuthorInfo
        //      so SimpleFeedDetailActivity shows a neutral placeholder instead of flashing MasterYip's human photo.
        //    - Once GET /api/units/{uid} arrives with activity[], it resolves directly to the real Agent.
        JSONObject listRowOnlyAssignee = new JSONObject()
                .put("uid", "T-0396")
                .put("title", "Remote GPU server bar")
                .put("assignee", "MasterYip")
                .put("assignee_effective", "MasterYip")
                .put("status", "done");
        assertEquals("", SimpleFeedModel.extractListRowAuthor(listRowOnlyAssignee));

        SimpleFeedModel.AuthorInfo previewNoFlash = SimpleFeedModel.resolveUnitAuthor(
                null, null, listRowOnlyAssignee, "", "", false);
        assertFalse(previewNoFlash.isAgent);
        assertEquals("", previewNoFlash.label);
        assertEquals("", previewNoFlash.sessionId);

        // If a list row DOES carry an explicit non-assignee Agent or human author, extractListRowAuthor preserves it.
        JSONObject listRowWithRealAgent = new JSONObject()
                .put("uid", "T-0396")
                .put("assignee", "MasterYip")
                .put("by_label", "MasterYip/ARK_Android_A…");
        assertEquals("MasterYip/ARK_Android_A…", SimpleFeedModel.extractListRowAuthor(listRowWithRealAgent));

        JSONObject listRowWithExplicitHumanAuthor = new JSONObject()
                .put("uid", "N-200")
                .put("assignee", "MasterYip")
                .put("created_by", "MasterYip");
        assertEquals("MasterYip", SimpleFeedModel.extractListRowAuthor(listRowWithExplicitHumanAuthor));
        SimpleFeedModel.AuthorInfo previewExplicitHuman = SimpleFeedModel.resolveUnitAuthor(
                null, null, listRowWithExplicitHumanAuthor, "", "", false);
        assertFalse(previewExplicitHuman.isAgent);
        assertEquals("MasterYip", previewExplicitHuman.label);
    }

    @Test
    public void historyNoticeTimestampUsesOriginalSinceForReadAndClearedStates() throws Exception {
        // Bulk "Mark all read" sets `at` to now on weeks-old replies; History must keep original `since`.
        assertEquals("2026-11-10T08:00:00Z", SimpleFeedModel.resolveHistoryNoticeTimestamp(
                "read", "2026-12-08T07:50:00Z", "2026-11-10T08:00:00Z", "2026-11-10T08:00:00Z"));
        assertEquals("2026-11-15T12:00:00Z", SimpleFeedModel.resolveHistoryNoticeTimestamp(
                "cleared", "2026-12-08T07:50:00Z", "2026-11-15T12:00:00Z", ""));
        // Active handling (resolved / answered / done) keeps handling timestamp `at`.
        assertEquals("2026-12-08T07:50:00Z", SimpleFeedModel.resolveHistoryNoticeTimestamp(
                "resolved", "2026-12-08T07:50:00Z", "2026-12-07T10:00:00Z", ""));
        assertEquals("2026-12-08T07:45:00Z", SimpleFeedModel.resolveHistoryNoticeTimestamp(
                "answered", "2026-12-08T07:45:00Z", "2026-12-07T10:00:00Z", ""));
        assertEquals("2026-12-08T07:40:00Z", SimpleFeedModel.resolveHistoryNoticeTimestamp(
                "done", "2026-12-08T07:40:00Z", "2026-12-07T10:00:00Z", ""));
        // Fallback when `since` is absent on read notices.
        assertEquals("2026-12-08T07:50:00Z", SimpleFeedModel.resolveHistoryNoticeTimestamp(
                "read", "2026-12-08T07:50:00Z", "", ""));

        // Lifecycle outcome precedence: accepted > sent-back regardless of tag order.
        JSONArray tags = new JSONArray().put("needs:sent-back").put("needs:accepted");
        assertEquals("accepted", SimpleFeedModel.extractNeedsOutcomeTag(tags));
        JSONArray decidedTags = new JSONArray().put("needs:dismissed").put("needs:decided");
        assertEquals("decided", SimpleFeedModel.extractNeedsOutcomeTag(decidedTags));
    }

    @Test
    public void parseMediaIdFromUrlHandlesAllApiAndAnchorFormats() {
        assertEquals(123L, FeedMediaExtractor.parseMediaIdFromUrl("/api/media/123/raw"));
        assertEquals(456L, FeedMediaExtractor.parseMediaIdFromUrl("https://ark.example/api/agent/v1/media/456/raw?token=x"));
        assertEquals(789L, FeedMediaExtractor.parseMediaIdFromUrl("/api/media/project/789/raw"));
        assertEquals(42L, FeedMediaExtractor.parseMediaIdFromUrl("media:42"));
        assertEquals(42L, FeedMediaExtractor.parseMediaIdFromUrl("media:42@0:08-0:12"));
        assertEquals(-1L, FeedMediaExtractor.parseMediaIdFromUrl("https://cdn.example/photo.png"));
        assertEquals(-1L, FeedMediaExtractor.parseMediaIdFromUrl(""));
        assertEquals(-1L, FeedMediaExtractor.parseMediaIdFromUrl(null));
    }

    @Test
    public void annotateNewRoundAndSortNewestFirstReordersAndBadgesNewMedia() throws Exception {
        // 1. Oldest-to-newest unit.media array reordered newest-first by created_at,
        //    and loadedReview.media_new marks ONLY new-round items isNew=true.
        JSONObject unit = new JSONObject().put("media", new JSONArray()
                .put(new JSONObject()
                        .put("id", 101)
                        .put("raw_url", "/api/media/101/raw")
                        .put("caption", "Round 1 oldest")
                        .put("is_image", true)
                        .put("created_at", "2026-12-01T10:00:00Z"))
                .put(new JSONObject()
                        .put("id", 102)
                        .put("raw_url", "/api/media/102/raw")
                        .put("caption", "Round 1 second")
                        .put("is_image", true)
                        .put("created_at", "2026-12-01T10:05:00Z"))
                .put(new JSONObject()
                        .put("id", 205)
                        .put("raw_url", "/api/media/205/raw")
                        .put("caption", "Round 2 new")
                        .put("is_image", true)
                        .put("created_at", "2026-12-02T09:30:00Z")));

        List<SimpleFeedModel.MediaRef> extracted = SimpleFeedModel.extractMedia(unit);
        // Existing extractMedia preserves original order
        assertEquals(3, extracted.size());
        assertEquals(101L, extracted.get(0).mediaId);
        assertEquals("2026-12-01T10:00:00Z", extracted.get(0).createdAt);
        assertFalse(extracted.get(0).isNew);

        JSONObject loadedReview = new JSONObject()
                .put("media_new", new JSONArray()
                        .put(new JSONObject().put("id", 205).put("raw_url", "/api/media/205/raw")));

        List<SimpleFeedModel.MediaRef> sorted = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                extracted, loadedReview, null, null);
        assertEquals(3, sorted.size());
        assertEquals(205L, sorted.get(0).mediaId);
        assertTrue(sorted.get(0).isNew);
        assertEquals(102L, sorted.get(1).mediaId);
        assertFalse(sorted.get(1).isNew);
        assertEquals(101L, sorted.get(2).mediaId);
        assertFalse(sorted.get(2).isNew);

        // 2. Tied or absent timestamps fall back to numeric mediaId descending.
        List<SimpleFeedModel.MediaRef> tiedTs = Arrays.asList(
                new SimpleFeedModel.MediaRef("/api/media/10/raw", "a", false, "", 10L, "2026-12-05T12:00:00Z", false),
                new SimpleFeedModel.MediaRef("/api/media/30/raw", "c", false, "", 30L, "2026-12-05T12:00:00Z", false),
                new SimpleFeedModel.MediaRef("/api/media/20/raw", "b", false, "", 20L, "2026-12-05T12:00:00Z", false));
        List<SimpleFeedModel.MediaRef> sortedByIdOnTie = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                tiedTs, null, null, null);
        assertEquals(30L, sortedByIdOnTie.get(0).mediaId);
        assertEquals(20L, sortedByIdOnTie.get(1).mediaId);
        assertEquals(10L, sortedByIdOnTie.get(2).mediaId);

        List<SimpleFeedModel.MediaRef> noTs = Arrays.asList(
                new SimpleFeedModel.MediaRef("/api/media/5/raw", "old", false),
                new SimpleFeedModel.MediaRef("/api/media/18/raw", "newest", false),
                new SimpleFeedModel.MediaRef("/api/media/12/raw", "mid", false));
        List<SimpleFeedModel.MediaRef> sortedNoTs = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                noTs, null, null, null);
        assertEquals(18L, sortedNoTs.get(0).mediaId);
        assertEquals(12L, sortedNoTs.get(1).mediaId);
        assertEquals(5L, sortedNoTs.get(2).mediaId);

        // 3. base.at fallback when media_new is absent (only when base.kind == "review").
        JSONObject reviewWithBase = new JSONObject()
                .put("base", new JSONObject()
                        .put("kind", "review")
                        .put("at", "2026-12-01T12:00:00Z"));
        List<SimpleFeedModel.MediaRef> viaBase = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                extracted, reviewWithBase, null, null);
        assertEquals(205L, viaBase.get(0).mediaId);
        assertTrue(viaBase.get(0).isNew);
        assertFalse(viaBase.get(1).isNew);
        assertFalse(viaBase.get(2).isNew);

        JSONObject reviewWithCreateBase = new JSONObject()
                .put("base", new JSONObject()
                        .put("kind", "create")
                        .put("at", "2026-12-01T09:00:00Z"));
        List<SimpleFeedModel.MediaRef> viaCreateBase = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                extracted, reviewWithCreateBase, null, null);
        assertFalse(viaCreateBase.get(0).isNew);
        assertFalse(viaCreateBase.get(1).isNew);
        assertFalse(viaCreateBase.get(2).isNew);

        // 4. media[].new flag preserved from extractMedia & review_group members media_new honored.
        JSONObject unitWithInlineNew = new JSONObject().put("media", new JSONArray()
                .put(new JSONObject()
                        .put("id", 301)
                        .put("raw_url", "/api/media/301/raw")
                        .put("is_image", true)
                        .put("created_at", "2026-12-03T08:00:00Z")
                        .put("new", false))
                .put(new JSONObject()
                        .put("id", 302)
                        .put("raw_url", "/api/media/302/raw")
                        .put("is_image", true)
                        .put("created_at", "2026-12-03T09:00:00Z")
                        .put("new", true)));
        List<SimpleFeedModel.MediaRef> inlineExtracted = SimpleFeedModel.extractMedia(unitWithInlineNew);
        assertFalse(inlineExtracted.get(0).isNew);
        assertTrue(inlineExtracted.get(1).isNew);
        List<SimpleFeedModel.MediaRef> inlineSorted = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                inlineExtracted, null, null, null);
        assertEquals(302L, inlineSorted.get(0).mediaId);
        assertTrue(inlineSorted.get(0).isNew);
        assertEquals(301L, inlineSorted.get(1).mediaId);
        assertFalse(inlineSorted.get(1).isNew);

        // 5. ReviewGroup member media_new & MediaRef.withNew identity check.
        JSONObject reviewGroup = new JSONObject().put("members", new JSONArray()
                .put(new JSONObject().put("media_new", new JSONArray().put(102))));
        List<SimpleFeedModel.MediaRef> rgAnnotated = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                extracted, null, reviewGroup, null);
        assertEquals(205L, rgAnnotated.get(0).mediaId);
        assertFalse(rgAnnotated.get(0).isNew);
        assertEquals(102L, rgAnnotated.get(1).mediaId);
        assertTrue(rgAnnotated.get(1).isNew);
        assertSame(rgAnnotated.get(1), rgAnnotated.get(1).withNew(true));
        assertFalse(rgAnnotated.get(1).withNew(false).isNew);
    }

    @Test
    public void annotateNewRoundComparatorIsStrictlyTransitiveAcrossAllSixPermutations() {
        SimpleFeedModel.MediaRef a = new SimpleFeedModel.MediaRef(
                "/api/media/10/raw", "ts+id", false, "", 10L, "2026-12-05T12:00:00Z", false);
        SimpleFeedModel.MediaRef b = new SimpleFeedModel.MediaRef(
                "/api/media/99/raw", "noTs+hiId", false, "", 99L, "", false);
        SimpleFeedModel.MediaRef c = new SimpleFeedModel.MediaRef(
                "https://cdn.example/photo.png", "ts+noId", false, "", -1L, "2026-12-04T12:00:00Z", false);

        List<List<SimpleFeedModel.MediaRef>> perms = Arrays.asList(
                Arrays.asList(a, b, c),
                Arrays.asList(a, c, b),
                Arrays.asList(b, a, c),
                Arrays.asList(b, c, a),
                Arrays.asList(c, a, b),
                Arrays.asList(c, b, a));
        for (List<SimpleFeedModel.MediaRef> perm : perms) {
            List<SimpleFeedModel.MediaRef> sorted = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                    perm, null, null, null);
            assertEquals(3, sorted.size());
            assertEquals("/api/media/10/raw", sorted.get(0).url);
            assertEquals("https://cdn.example/photo.png", sorted.get(1).url);
            assertEquals("/api/media/99/raw", sorted.get(2).url);
        }
    }

    @Test
    public void mergeUniqueMediaPreservesRicherMetadataAndAutoGroupCollectsMemberNewMedia() throws Exception {
        // Deduplicate by normalized URL (media:42 == /api/media/42/raw) and by positive mediaId,
        // preserving non-empty createdAt, posterUrl, caption, isVideo, and isNew from either entry.
        List<SimpleFeedModel.MediaRef> base = Arrays.asList(
                new SimpleFeedModel.MediaRef("media:42", "", false, "", 42L, "", false),
                new SimpleFeedModel.MediaRef("/api/media/77/raw", "Base caption", false, "", 77L, "2026-12-01T08:00:00Z", false));
        List<SimpleFeedModel.MediaRef> extra = Arrays.asList(
                new SimpleFeedModel.MediaRef("/api/media/42/raw", "Demo video", true, "/api/media/42/poster", 42L, "2026-12-02T10:00:00Z", true),
                new SimpleFeedModel.MediaRef("https://ark.example/api/media/77/raw", "", false, "/api/media/77/thumb", 77L, "", true),
                new SimpleFeedModel.MediaRef("/api/media/88/raw", "Only extra", false, "", 88L, "2026-12-03T11:00:00Z", false));

        List<SimpleFeedModel.MediaRef> merged = FeedMediaExtractor.mergeUniqueMedia(base, extra);
        assertEquals(3, merged.size());
        assertEquals(42L, merged.get(0).mediaId);
        assertEquals("Demo video", merged.get(0).caption);
        assertEquals("/api/media/42/poster", merged.get(0).posterUrl);
        assertEquals("2026-12-02T10:00:00Z", merged.get(0).createdAt);
        assertTrue(merged.get(0).isVideo);
        assertTrue(merged.get(0).isNew);

        assertEquals(77L, merged.get(1).mediaId);
        assertEquals("Base caption", merged.get(1).caption);
        assertEquals("/api/media/77/thumb", merged.get(1).posterUrl);
        assertEquals("2026-12-01T08:00:00Z", merged.get(1).createdAt);
        assertTrue(merged.get(1).isNew);

        assertEquals(88L, merged.get(2).mediaId);

        // Synthetic AutoGroup carrier JSON passes member media_new & review_base into annotateNewRoundAndSortNewestFirst
        JSONObject autoGroupCarrier = new JSONObject().put("members", new JSONArray()
                .put(new JSONObject().put("uid", "T-1").put("media_new", new JSONArray().put(501)))
                .put(new JSONObject().put("uid", "T-2")));
        List<SimpleFeedModel.MediaRef> agMedia = Arrays.asList(
                new SimpleFeedModel.MediaRef("/api/media/500/raw", "old", false, "", 500L, "2026-12-01T09:00:00Z", false),
                new SimpleFeedModel.MediaRef("/api/media/501/raw", "new", false, "", 501L, "2026-12-02T09:00:00Z", false));
        List<SimpleFeedModel.MediaRef> agSorted = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                agMedia, null, autoGroupCarrier, null);
        assertEquals(501L, agSorted.get(0).mediaId);
        assertTrue(agSorted.get(0).isNew);
        assertEquals(500L, agSorted.get(1).mediaId);
        assertFalse(agSorted.get(1).isNew);

        JSONObject autoGroupBaseCarrier = new JSONObject().put("members", new JSONArray()
                .put(new JSONObject().put("uid", "T-1").put("review_base", new JSONObject()
                        .put("kind", "review").put("at", "2026-12-01T12:00:00Z"))));
        List<SimpleFeedModel.MediaRef> agByBase = FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(
                agMedia, null, autoGroupBaseCarrier, null);
        assertTrue(agByBase.get(0).isNew);
        assertFalse(agByBase.get(1).isNew);
    }

    @Test
    public void enrichFromPicksNewestTimestampAcrossBoardAndBootstrap() throws Exception {
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "ARK");
        SimpleFeedModel.FeedItem olderBoard = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "F-10")
                .put("title", "Roadmap proposal")
                .put("review_kind", "acceptance")
                .put("new", true)
                .put("since", "2026-12-25T08:00:00Z"), "review");
        SimpleFeedModel.FeedItem newerBoot = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "F-10")
                .put("title", "Roadmap proposal")
                .put("review_kind", "acceptance")
                .put("updated_at", "2026-12-25T08:15:00Z"), "review");
        SimpleFeedModel.FeedItem merged1 = olderBoard.enrichFrom(newerBoot);
        assertEquals("2026-12-25T08:15:00Z", merged1.updatedAt);
        assertTrue(merged1.unread);

        SimpleFeedModel.FeedItem newerBoard = SimpleFeedModel.fromBoardItem(proj, new JSONObject()
                .put("uid", "F-10")
                .put("title", "Roadmap proposal")
                .put("review_kind", "acceptance")
                .put("new", true)
                .put("since", "2026-12-25T09:00:00Z"), "review");
        SimpleFeedModel.FeedItem merged2 = newerBoard.enrichFrom(newerBoot);
        assertEquals("2026-12-25T09:00:00Z", merged2.updatedAt);
    }

    private static SimpleFeedModel.FeedItem makeUnit(String uid, String projectId, String kind, boolean unread) {
        return new SimpleFeedModel.FeedItem(
                uid, SimpleFeedModel.TargetKind.UNIT, uid, "", "",
                projectId, "Project " + projectId, "Title " + uid, "", "", "Excerpt",
                kind, kind, "", "", unread, Collections.emptyList(), "", "2026-12-03T10:00:00Z",
                0, 0, null, null);
    }
}
