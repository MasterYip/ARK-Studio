package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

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
        assertEquals(SimpleFeedModel.KIND_QUESTION, items.get(0).kind);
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
        assertEquals("proj_alpha", projects.get(0).id);
        assertEquals(3, projects.get(0).itemCount);
        assertEquals(2, projects.get(0).unreadCount);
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
        assertEquals(SimpleFeedModel.TargetKind.UNIT, items.get(0).targetKind);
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
    }

    @Test
    public void filteringSupportsMultiProjectStatusPillsAndReviewQueue() {
        SimpleFeedModel.FeedItem acc = makeUnit("U-1", "p1", SimpleFeedModel.KIND_ACCEPTANCE, true);
        SimpleFeedModel.FeedItem deliv = makeUnit("U-2", "p1", SimpleFeedModel.KIND_DELIVERY, false);
        SimpleFeedModel.FeedItem appr = makeUnit("U-3", "p2", SimpleFeedModel.KIND_APPROVAL, true);
        SimpleFeedModel.FeedItem dec = makeUnit("D-1", "p2", SimpleFeedModel.KIND_DECISION, false);
        SimpleFeedModel.FeedItem q = makeUnit("Q-1", "p3", SimpleFeedModel.KIND_QUESTION, true);
        SimpleFeedModel.FeedItem sess = new SimpleFeedModel.FeedItem(
                "S-1", SimpleFeedModel.TargetKind.SESSION, "", "S-1", "",
                "p1", "Project p1", "Session S-1", "", "", "Running",
                SimpleFeedModel.KIND_SESSION, "session", "", "running", false,
                Collections.emptyList(), "", "2026-12-03T10:00:00Z", 0, 0, null, null);
        List<SimpleFeedModel.FeedItem> all = Arrays.asList(acc, deliv, appr, dec, q, sess);

        assertEquals(6, SimpleFeedModel.filter(all, null, SimpleFeedModel.FILTER_ALL).size());
        assertEquals(6, SimpleFeedModel.filter(all, Collections.emptySet(), SimpleFeedModel.FILTER_ALL).size());
        assertEquals(2, SimpleFeedModel.filter(all, null, SimpleFeedModel.FILTER_ACCEPTANCE).size());

        Set<String> p2Only = new HashSet<>(Collections.singletonList("p2"));
        assertEquals(2, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_ALL).size());
        assertEquals(1, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_APPROVAL).size());
        assertEquals(1, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_DECISION).size());
        assertEquals(0, SimpleFeedModel.filter(all, p2Only, SimpleFeedModel.FILTER_QUESTION).size());

        List<SimpleFeedModel.FeedItem> review = SimpleFeedModel.filterReviewQueue(all, null);
        assertEquals(5, review.size());
        for (SimpleFeedModel.FeedItem it : review) {
            assertNotEquals(SimpleFeedModel.KIND_SESSION, it.kind);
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

        // ProjectOption extracts runningAgents from pulse
        List<SimpleFeedModel.ProjectOption> projects = SimpleFeedModel.extractProjects(board, all);
        assertEquals(2, projects.size());
        assertEquals(3, projects.get(0).runningAgents);
        assertEquals(0, projects.get(1).runningAgents);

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

    private static SimpleFeedModel.FeedItem makeUnit(String uid, String projectId, String kind, boolean unread) {
        return new SimpleFeedModel.FeedItem(
                uid, SimpleFeedModel.TargetKind.UNIT, uid, "", "",
                projectId, "Project " + projectId, "Title " + uid, "", "", "Excerpt",
                kind, kind, "", "", unread, Collections.emptyList(), "", "2026-12-03T10:00:00Z",
                0, 0, null, null);
    }
}
