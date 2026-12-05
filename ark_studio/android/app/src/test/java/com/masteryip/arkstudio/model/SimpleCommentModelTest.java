package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;

/** JVM unit tests for T-0273 R4/R5 {@link SimpleCommentModel} (Zhihu threaded replies, sorting, media & folding). */
public class SimpleCommentModelTest {

    @Test
    public void groupsNestedRepliesUnderRootFoldsBeyondTwoAndSeparatesResolved() throws Exception {
        JSONArray comments = new JSONArray()
                // Active root #10 with 3 nested replies (including reply-to-reply #13 -> #11)
                .put(new JSONObject()
                        .put("id", 10).put("author", "alice").put("body", "Root review comment")
                        .put("resolved", false).put("created_at", "2026-12-03T10:00:00Z"))
                .put(new JSONObject()
                        .put("id", 11).put("reply_to", 10).put("author", "agent:codex").put("author_label", "Codex")
                        .put("body", "First reply from agent").put("created_at", "2026-12-03T10:01:00Z"))
                .put(new JSONObject()
                        .put("id", 12).put("reply_to", 10).put("author", "bob")
                        .put("body", "Second reply").put("created_at", "2026-12-03T10:02:00Z"))
                .put(new JSONObject()
                        .put("id", 13).put("reply_to", 11).put("author", "alice")
                        .put("body", "Follow-up to Codex").put("created_at", "2026-12-03T10:03:00Z"))
                // Resolved root #20 with 1 reply (stays expanded by default)
                .put(new JSONObject()
                        .put("id", 20).put("author", "carol").put("body", "Already fixed typo")
                        .put("resolved", true).put("created_at", "2026-12-03T09:00:00Z"))
                .put(new JSONObject()
                        .put("id", 21).put("reply_to", 20).put("author", "alice")
                        .put("body", "Confirmed").put("created_at", "2026-12-03T09:05:00Z"))
                // Resolved root #30 with 4 replies (collapses by default because resolved + many replies)
                .put(new JSONObject()
                        .put("id", 30).put("author", "dave").put("body", "Long resolved discussion")
                        .put("resolved", true).put("created_at", "2026-12-03T08:00:00Z"))
                .put(new JSONObject().put("id", 31).put("reply_to", 30).put("author", "alice").put("body", "r1").put("created_at", "2026-12-03T08:01:00Z"))
                .put(new JSONObject().put("id", 32).put("reply_to", 30).put("author", "bob").put("body", "r2").put("created_at", "2026-12-03T08:02:00Z"))
                .put(new JSONObject().put("id", 33).put("reply_to", 30).put("author", "carol").put("body", "r3").put("created_at", "2026-12-03T08:03:00Z"))
                .put(new JSONObject().put("id", 34).put("reply_to", 30).put("author", "dave").put("body", "r4").put("created_at", "2026-12-03T08:04:00Z"));

        SimpleCommentModel.GroupedComments grouped = SimpleCommentModel.group(comments);
        assertEquals(11, grouped.totalCount);
        assertEquals(1, grouped.activeThreads.size());
        assertEquals(2, grouped.resolvedThreads.size());

        // Active threads stay expanded by default regardless of reply count
        SimpleCommentModel.CommentThread active = grouped.activeThreads.get(0);
        assertEquals(10L, active.root.id);
        assertFalse(active.isResolvedThread());
        assertFalse(active.shouldCollapseRepliesByDefault());
        assertEquals(3, active.replies.size());
        assertEquals(0, active.hiddenReplyCount());
        assertEquals(3, active.visibleReplies(false).size());
        assertEquals(3, active.visibleReplies(true).size());

        // Direct replies to root have empty replyToAuthor; reply-to-reply resolves target author ("Codex")
        assertEquals("", active.replies.get(0).replyToAuthor);
        assertTrue(active.replies.get(0).isAgent);
        assertEquals("", active.replies.get(1).replyToAuthor);
        assertEquals("Codex", active.replies.get(2).replyToAuthor);

        // Resolved thread #20 (newest, 1 reply) stays expanded by default
        SimpleCommentModel.CommentThread resolvedSmall = grouped.resolvedThreads.get(0);
        assertEquals(20L, resolvedSmall.root.id);
        assertTrue(resolvedSmall.isResolvedThread());
        assertFalse(resolvedSmall.shouldCollapseRepliesByDefault());
        assertEquals(0, resolvedSmall.hiddenReplyCount());
        assertEquals(1, resolvedSmall.visibleReplies(false).size());

        // Resolved thread #30 (4 replies >= threshold) collapses by default until expanded
        SimpleCommentModel.CommentThread resolvedLarge = grouped.resolvedThreads.get(1);
        assertEquals(30L, resolvedLarge.root.id);
        assertTrue(resolvedLarge.isResolvedThread());
        assertTrue(resolvedLarge.shouldCollapseRepliesByDefault());
        assertEquals(4, resolvedLarge.hiddenReplyCount());
        assertEquals(0, resolvedLarge.visibleReplies(false).size());
        assertEquals(4, resolvedLarge.visibleReplies(true).size());
    }

    @Test
    public void longCommentThresholdDetectsOver500CharsOrOver10Lines() {
        assertFalse(SimpleCommentModel.isLongBody(""));
        assertFalse(SimpleCommentModel.isLongBody("Short crisp comment."));
        assertFalse(SimpleCommentModel.isLongBody("1\n2\n3\n4\n5\n6\n7\n8\n9\n10"));
        assertTrue(SimpleCommentModel.isLongBody("1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11"));

        StringBuilder medium = new StringBuilder();
        for (int i = 0; i < 20; i++) medium.append("0123456789");
        assertEquals(200, medium.length());
        assertFalse(SimpleCommentModel.isLongBody(medium.toString()));

        StringBuilder large = new StringBuilder();
        for (int i = 0; i < 55; i++) large.append("0123456789");
        assertTrue(large.length() > SimpleCommentModel.LONG_COMMENT_CHARS);
        assertTrue(SimpleCommentModel.isLongBody(large.toString()));
    }

    @Test
    public void buildReplyPayloadConstructsRootAndThreadedPayloads() {
        assertNull(SimpleCommentModel.buildReplyPayload(0, "   "));

        JSONObject root = SimpleCommentModel.buildReplyPayload(0, "Looks solid");
        assertNotNull(root);
        assertEquals("Looks solid", root.optString("body"));
        assertEquals("comment", root.optString("kind"));
        assertFalse(root.has("reply_to"));

        JSONObject nested = SimpleCommentModel.buildReplyPayload(42L, "Agreed!");
        assertNotNull(nested);
        assertEquals("Agreed!", nested.optString("body"));
        assertEquals(42L, nested.optLong("reply_to"));
    }

    @Test
    public void sortModesSwitchBetweenDefaultEngagementAndLatestChronological() throws Exception {
        JSONArray comments = new JSONArray()
                // Older root #100 with 2 active replies (most discussed)
                .put(new JSONObject()
                        .put("id", 100).put("author", "alice").put("body", "Older hot thread")
                        .put("resolved", false).put("created_at", "2026-12-03T08:00:00Z"))
                .put(new JSONObject()
                        .put("id", 101).put("reply_to", 100).put("author", "bob")
                        .put("body", "Reply 1").put("created_at", "2026-12-03T08:10:00Z"))
                .put(new JSONObject()
                        .put("id", 102).put("reply_to", 101).put("author", "carol")
                        .put("body", "Reply 2").put("created_at", "2026-12-03T08:20:00Z"))
                // Newer root #200 with 0 replies
                .put(new JSONObject()
                        .put("id", 200).put("author", "dave").put("body", "Brand new comment")
                        .put("resolved", false).put("created_at", "2026-12-03T11:30:00Z"))
                // Middle root #150 with 1 reply
                .put(new JSONObject()
                        .put("id", 150).put("author", "eve").put("body", "Middle thread")
                        .put("resolved", false).put("created_at", "2026-12-03T09:30:00Z"))
                .put(new JSONObject()
                        .put("id", 151).put("reply_to", 150).put("author", "alice")
                        .put("body", "One reply").put("created_at", "2026-12-03T09:40:00Z"));

        // DEFAULT: highest reply count first (#100 with 2 -> #150 with 1 -> #200 with 0)
        SimpleCommentModel.GroupedComments def = SimpleCommentModel.group(comments, SimpleCommentModel.SortMode.DEFAULT);
        assertEquals(3, def.activeThreads.size());
        assertEquals(100L, def.activeThreads.get(0).root.id);
        assertEquals(150L, def.activeThreads.get(1).root.id);
        assertEquals(200L, def.activeThreads.get(2).root.id);

        // LATEST: strictly reverse chronological by root created_at (#200 -> #150 -> #100)
        SimpleCommentModel.GroupedComments latest = SimpleCommentModel.group(comments, SimpleCommentModel.SortMode.LATEST);
        assertEquals(3, latest.activeThreads.size());
        assertEquals(200L, latest.activeThreads.get(0).root.id);
        assertEquals(150L, latest.activeThreads.get(1).root.id);
        assertEquals(100L, latest.activeThreads.get(2).root.id);

        // findRootThreadId maps nested reply #102 back to root #100 for auto-expand after reply
        assertEquals(100L, SimpleCommentModel.findRootThreadId(def, 102L));
        assertEquals(100L, SimpleCommentModel.findRootThreadId(def, 100L));
        assertEquals(150L, SimpleCommentModel.findRootThreadId(def, 151L));
    }

    @Test
    public void extractCommentMediaParsesAttachmentsAndInlineMarkdownMedia() throws Exception {
        JSONObject comment = new JSONObject()
                .put("id", 301)
                .put("author", "alice")
                .put("body", "See screenshot ![plot](media:44) and raw /api/media/project/55/raw plus clip.mp4 ![demo](https://host/clip.mp4)")
                .put("attachments", new JSONArray()
                        .put(new JSONObject()
                                .put("raw_url", "/api/media/44/raw")
                                .put("is_image", true)
                                .put("caption", "Duplicate plot"))
                        .put(new JSONObject()
                                .put("raw_url", "/api/media/66/raw")
                                .put("mime", "video/webm")
                                .put("caption", "Repro video")))
                .put("created_at", "2026-12-03T10:00:00Z");

        List<SimpleFeedModel.MediaRef> media = SimpleCommentModel.extractCommentMedia(comment);
        assertEquals(4, media.size());
        assertEquals("/api/media/44/raw", media.get(0).url);
        assertFalse(media.get(0).isVideo);
        assertEquals("/api/media/66/raw", media.get(1).url);
        assertTrue(media.get(1).isVideo);
        assertEquals("https://host/clip.mp4", media.get(2).url);
        assertTrue(media.get(2).isVideo);
        assertEquals("/api/media/project/55/raw", media.get(3).url);
        assertFalse(media.get(3).isVideo);

        SimpleCommentModel.GroupedComments grouped = SimpleCommentModel.group(new JSONArray().put(comment));
        assertEquals(1, grouped.activeThreads.size());
        SimpleCommentModel.CommentNode node = grouped.activeThreads.get(0).root;
        assertTrue(node.hasMedia());
        assertEquals(4, node.media.size());
    }
}
