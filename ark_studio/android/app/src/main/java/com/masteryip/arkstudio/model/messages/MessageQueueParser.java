/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.messages;

import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.cleanAuthorLabel;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.cleanTitle;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.extractFromTextObject;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.extractTextField;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.firstNonEmpty;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.foldExcerpt;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.str;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.unwrapStructuredText;

import com.masteryip.arkstudio.model.AvatarFormat;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.MediaRef;
import com.masteryip.arkstudio.model.SimpleFeedModel.MessageItem;
import com.masteryip.arkstudio.model.SimpleFeedModel.MessageQueues;
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.model.feed.FeedAuthorResolver;
import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java parser and fast badge counter for Simple Mode Messages queues
 * ({@code replies}, {@code mentions}, {@code waiting}, {@code errors}) and Review Group batch-reply
 * deduplication (extracted from {@link SimpleFeedModel} in T-0454).
 */
public final class MessageQueueParser {
    private MessageQueueParser() {}

    private static final Pattern REVIEW_GROUP_TAG_RE =
            Pattern.compile("(?i)\\[review\\s+group\\s+(RG-\\d+)");

    /**
     * Reports whether cleanly finished ({@code state == "done"}) sessions should count as unread
     * according to {@code /api/me/board}'s {@code session_prefs.done_unread} flag (T-0300).
     */
    public static boolean isBoardDoneUnreadEnabled(JSONObject boardJson) {
        if (boardJson == null) return true;
        JSONObject sp = boardJson.optJSONObject("session_prefs");
        if (sp == null || !sp.has("done_unread")) return true;
        return sp.optBoolean("done_unread", false);
    }

    /**
     * Parses {@code /api/me/board} directly into partitioned Message queues ({@code replies},
     * {@code mentions}, {@code waiting}, {@code errors}) plus unseen done session IDs and session
     * board states.
     */
    public static MessageQueues parseMessageQueues(JSONObject boardJson) {
        if (boardJson == null) return MessageQueues.EMPTY;
        JSONArray projects = boardJson.optJSONArray("projects");
        if (projects == null || projects.length() == 0) return MessageQueues.EMPTY;
        boolean allowDoneUnread = isBoardDoneUnreadEnabled(boardJson);

        List<MessageItem> replies = new ArrayList<>();
        List<MessageItem> mentions = new ArrayList<>();
        List<MessageItem> waiting = new ArrayList<>();
        List<MessageItem> errors = new ArrayList<>();
        Set<String> unseenDoneSessionIds = new LinkedHashSet<>();
        Map<String, String> sessionBoardState = new LinkedHashMap<>();

        for (int i = 0; i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            String projectId = firstNonEmpty(str(proj, "id"), str(proj, "project_id"));
            String projectName = str(proj, "name");
            if (projectName.isEmpty()) projectName = projectId;
            JSONObject groups = proj.optJSONObject("groups");
            if (groups == null) continue;

            // 1. groups.reply -> replies & mentions
            JSONArray replyArr = groups.optJSONArray("reply");
            if (replyArr != null) {
                for (int j = 0; j < replyArr.length(); j++) {
                    JSONObject item = replyArr.optJSONObject(j);
                    if (item == null || com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item)) continue;
                    String itemKind = str(item, "kind").toLowerCase(Locale.ROOT);
                    boolean isMention = "mention".equals(itemKind);
                    String category = isMention
                            ? SimpleFeedModel.MSG_CATEGORY_MENTION : SimpleFeedModel.MSG_CATEGORY_REPLY;
                    JSONObject parentObj = item.optJSONObject("parent");
                    String parentBody = parentObj != null
                            ? foldExcerpt(extractTextField(parentObj, "body"), 160) : "";
                    String body = firstNonEmpty(
                            extractTextField(item, "body"),
                            extractTextField(item, "excerpt"),
                            extractTextField(item, "preview"));
                    String rawReplyActor = firstNonEmpty(str(item, "author"), str(item, "actor"), str(item, "by"));
                    String explicitReplyLabel = firstNonEmpty(
                            str(item, "author_label"), str(item, "by_label"),
                            FeedAuthorResolver.extractWorkedByLabel(item));
                    String replySid = FeedAuthorResolver.extractAuthorSessionId(item);
                    boolean replyIsAgent = AvatarFormat.isAgentAuthor(
                            rawReplyActor, str(item, "author_kind"), itemKind, explicitReplyLabel, replySid);
                    String author = replyIsAgent
                            ? AvatarFormat.formatAgentLabel(rawReplyActor, explicitReplyLabel, replySid)
                            : cleanAuthorLabel(firstNonEmpty(
                                    explicitReplyLabel,
                                    str(item, "author_name"), str(item, "by_name"),
                                    rawReplyActor));
                    String unitUid = FeedAuthorResolver.extractUnitUid(item);
                    String agentTarget = str(item, "target");
                    String title = cleanTitle(firstNonEmpty(str(item, "title"), unitUid, author));
                    String at = firstNonEmpty(
                            str(item, "at"), str(item, "updated_at"),
                            str(item, "since"), str(item, "created_at"));
                    boolean unread = item.optBoolean("new", false) || item.optBoolean("unread", false);
                    List<MediaRef> media = FeedMediaExtractor.extractMedia(item, body);
                    String key = firstNonEmpty(
                            str(item, "key"),
                            projectId + ":" + category + ":"
                                    + firstNonEmpty(str(item, "id"), unitUid, agentTarget, String.valueOf(j)));
                    MessageItem msg = new MessageItem(
                            key, category, itemKind, projectId, projectName,
                            unitUid, "", agentTarget, title, author, body, parentBody,
                            at, unread, media, item, proj);
                    if (isMention) {
                        mentions.add(msg);
                    } else {
                        replies.add(msg);
                    }
                }
            }

            // 2. groups.question -> waiting
            JSONArray questionArr = groups.optJSONArray("question");
            if (questionArr != null) {
                for (int j = 0; j < questionArr.length(); j++) {
                    JSONObject item = questionArr.optJSONObject(j);
                    if (item == null) continue;
                    String sid = firstNonEmpty(str(item, "session_id"), str(item, "run_id"));
                    String unitUid = sid.isEmpty() ? FeedAuthorResolver.extractUnitUid(item) : "";
                    String body = firstNonEmpty(
                            joinQuestionLines(item.optJSONArray("questions")),
                            extractTextField(item, "body"),
                            extractTextField(item, "reason"),
                            extractTextField(item, "excerpt"),
                            extractTextField(item, "preview"));
                    String qActor = firstNonEmpty(str(item, "author"), str(item, "actor"), str(item, "by"));
                    String qLabel = firstNonEmpty(
                            str(item, "author_label"), str(item, "by_label"),
                            FeedAuthorResolver.extractWorkedByLabel(item));
                    String author = !qLabel.isEmpty() || qActor.startsWith("agent:")
                            ? AvatarFormat.formatAgentLabel(qActor, qLabel,
                                    firstNonEmpty(sid, FeedAuthorResolver.extractAuthorSessionId(item)))
                            : cleanAuthorLabel(firstNonEmpty(
                                    str(item, "author_name"), qActor,
                                    str(item, "agent"), str(item, "platform_label"), str(item, "platform")));
                    String title = cleanTitle(firstNonEmpty(str(item, "title"), unitUid, sid, author));
                    String at = firstNonEmpty(
                            str(item, "at"), str(item, "updated_at"),
                            str(item, "since"), str(item, "last_activity_at"), str(item, "created_at"));
                    boolean unread = item.optBoolean("new", true) || item.optBoolean("unread", false);
                    List<MediaRef> media = FeedMediaExtractor.extractMedia(item, body);
                    String rawKind = firstNonEmpty(str(item, "kind").toLowerCase(Locale.ROOT), "question");
                    String key = firstNonEmpty(
                            str(item, "key"),
                            projectId + ":waiting:"
                                    + firstNonEmpty(sid, unitUid, str(item, "id"), String.valueOf(j)));
                    waiting.add(new MessageItem(
                            key, SimpleFeedModel.MSG_CATEGORY_WAITING, rawKind, projectId, projectName,
                            unitUid, sid, "", title, author, body, "",
                            at, unread, media, item, proj));
                }
            }

            // 3. groups.session -> waiting, errors, unseenDoneSessionIds, sessionBoardState
            JSONArray sessionArr = groups.optJSONArray("session");
            if (sessionArr != null) {
                for (int j = 0; j < sessionArr.length(); j++) {
                    JSONObject item = sessionArr.optJSONObject(j);
                    if (item == null) continue;
                    String sid = firstNonEmpty(str(item, "id"), str(item, "session_id"), str(item, "run_id"));
                    String state = firstNonEmpty(str(item, "state"), str(item, "status")).toLowerCase(Locale.ROOT);
                    if (!sid.isEmpty() && !state.isEmpty()) {
                        sessionBoardState.put(sid, state);
                    }
                    String author = cleanAuthorLabel(firstNonEmpty(
                            str(item, "author_label"), str(item, "author_name"),
                            str(item, "author"), str(item, "actor"),
                            str(item, "agent"), str(item, "platform_label"), str(item, "platform")));
                    String title = cleanTitle(firstNonEmpty(str(item, "title"), sid, author));
                    String at = firstNonEmpty(
                            str(item, "since"), str(item, "last_activity_at"),
                            str(item, "updated_at"), str(item, "at"), str(item, "created_at"));

                    if ("waiting".equals(state) || "waiting_user".equals(state)) {
                        String body = firstNonEmpty(
                                joinQuestionLines(item.optJSONArray("questions")),
                                extractTextField(item, "reason"),
                                extractTextField(item, "preview"),
                                title);
                        boolean unread = item.optBoolean("new", true);
                        List<MediaRef> media = FeedMediaExtractor.extractMedia(item, body);
                        String key = firstNonEmpty(
                                str(item, "key"),
                                projectId + ":waiting:" + firstNonEmpty(sid, String.valueOf(j)));
                        waiting.add(new MessageItem(
                                key, SimpleFeedModel.MSG_CATEGORY_WAITING, "waiting", projectId, projectName,
                                "", sid, "", title, author, body, "",
                                at, unread, media, item, proj));
                    } else if ("error".equals(state) || "failed".equals(state)) {
                        String body = firstNonEmpty(
                                extractTextField(item, "reason"),
                                extractTextField(item, "error"),
                                extractTextField(item, "preview"));
                        boolean unread = item.optBoolean("new", true);
                        List<MediaRef> media = FeedMediaExtractor.extractMedia(item, body);
                        String key = firstNonEmpty(
                                str(item, "key"),
                                projectId + ":error:" + firstNonEmpty(sid, String.valueOf(j)));
                        errors.add(new MessageItem(
                                key, SimpleFeedModel.MSG_CATEGORY_ERROR, "error", projectId, projectName,
                                "", sid, "", title, author, body, "",
                                at, unread, media, item, proj));
                    } else if ("done".equals(state)) {
                        if (allowDoneUnread && !sid.isEmpty() && item.optBoolean("new", true)) {
                            unseenDoneSessionIds.add(sid);
                        }
                    }
                }
            }
        }

        replies = collapseReviewGroupReplies(replies);
        mentions = collapseReviewGroupReplies(mentions);

        sortMessagesUnreadFirst(replies);
        sortMessagesUnreadFirst(mentions);
        sortMessagesByTimeDesc(waiting);
        sortMessagesByTimeDesc(errors);

        return new MessageQueues(replies, mentions, waiting, errors, unseenDoneSessionIds, sessionBoardState);
    }

    private static String extractReviewGroupId(String parentText) {
        if (parentText == null || parentText.isEmpty()) return "";
        Matcher m = REVIEW_GROUP_TAG_RE.matcher(parentText);
        return m.find() ? m.group(1).toUpperCase(Locale.ROOT) : "";
    }

    private static String normalizeBatchBody(String body) {
        if (body == null || body.isEmpty()) return "";
        String trimmed = body.trim();
        if (trimmed.length() > 280) trimmed = trimmed.substring(0, 280);
        return trimmed.replaceAll("\\s+", " ").toLowerCase(Locale.ROOT);
    }

    private static String reviewGroupReplyDedupKey(
            String projectId, String category, String author, String body, String parentText) {
        String rgId = extractReviewGroupId(parentText);
        if (rgId.isEmpty()) return "";
        String normBody = normalizeBatchBody(body);
        if (normBody.isEmpty()) return "";
        String normAuthor = author == null ? "" : author.trim().toLowerCase(Locale.ROOT);
        return (projectId == null ? "" : projectId.trim())
                + "|" + (category == null ? "" : category.trim())
                + "|" + rgId
                + "|" + normAuthor
                + "|" + normBody;
    }

    private static String extractReviewGroupIdFromItem(JSONObject item) {
        if (item == null) return "";
        JSONObject parentObj = item.optJSONObject("parent");
        String parentText = parentObj != null ? parentObj.optString("body", "") : "";
        String fromParent = extractReviewGroupId(parentText);
        if (!fromParent.isEmpty()) return fromParent;
        String direct = firstNonEmpty(str(item, "review_group"), str(item, "group_uid"), str(item, "rg_uid"));
        if (!direct.isEmpty()) {
            String upper = direct.trim().toUpperCase(Locale.ROOT);
            if (upper.startsWith("RG-")) return upper;
            return extractReviewGroupId(upper);
        }
        return "";
    }

    /**
     * Computes the shared Review Group batch-reply deduplication key for a raw {@code groups.reply}
     * JSON object, or {@code ""} if the item is not a review-group batch reply.
     */
    public static String reviewGroupReplyDedupKeyForJson(String projectId, JSONObject item) {
        if (item == null) return "";
        String rgId = extractReviewGroupIdFromItem(item);
        if (rgId.isEmpty()) return "";
        String kind = str(item, "kind").toLowerCase(Locale.ROOT);
        String cat = "mention".equals(kind)
                ? SimpleFeedModel.MSG_CATEGORY_MENTION : SimpleFeedModel.MSG_CATEGORY_REPLY;
        String author = cleanAuthorLabel(firstNonEmpty(
                str(item, "author_name"), str(item, "author"), str(item, "actor")));
        String bodyText = firstNonEmpty(
                extractTextField(item, "body"),
                extractTextField(item, "excerpt"),
                extractTextField(item, "preview"));
        String normBody = normalizeBatchBody(bodyText);
        if (normBody.isEmpty()) return "";
        String normAuthor = author == null ? "" : author.trim().toLowerCase(Locale.ROOT);
        return (projectId == null ? "" : projectId.trim())
                + "|" + cat
                + "|" + rgId
                + "|" + normAuthor
                + "|" + normBody;
    }

    private static List<MessageItem> collapseReviewGroupReplies(List<MessageItem> input) {
        if (input == null || input.size() <= 1) return input;
        List<MessageItem> out = new ArrayList<>(input.size());
        Map<String, Integer> indexByDedupKey = new HashMap<>();
        for (MessageItem cur : input) {
            if (cur == null) continue;
            String rawParent = cur.parentBody;
            if ((rawParent == null || rawParent.isEmpty()) && cur.rawItem != null) {
                JSONObject pObj = cur.rawItem.optJSONObject("parent");
                if (pObj != null) rawParent = pObj.optString("body", "");
            }
            String rgId = extractReviewGroupId(rawParent);
            String dedupKey = reviewGroupReplyDedupKey(
                    cur.projectId, cur.category, cur.authorName, cur.body, rawParent);
            if (dedupKey.isEmpty()) {
                out.add(cur);
                continue;
            }
            Integer existingIdx = indexByDedupKey.get(dedupKey);
            if (existingIdx == null) {
                MessageItem tagged = rgId.equals(cur.reviewGroupId) ? cur : new MessageItem(
                        cur.key, cur.category, cur.rawKind, cur.projectId, cur.projectName,
                        cur.unitUid, cur.sessionId, cur.agentTarget, cur.title, cur.authorName,
                        cur.body, cur.parentBody, cur.updatedAt, cur.unread, cur.mediaUrls,
                        cur.rawItem, cur.rawProject, rgId, cur.mergedKeys, cur.mergedUnitUids);
                indexByDedupKey.put(dedupKey, out.size());
                out.add(tagged);
            } else {
                MessageItem prev = out.get(existingIdx);
                boolean curNewer = FeedRankingAndSearch.parseTimestampMs(cur.updatedAt)
                        > FeedRankingAndSearch.parseTimestampMs(prev.updatedAt);
                MessageItem primary = curNewer ? cur : prev;
                List<String> keys = new ArrayList<>(prev.mergedKeys.size() + cur.mergedKeys.size());
                keys.addAll(prev.mergedKeys);
                keys.addAll(cur.mergedKeys);
                List<String> uids = new ArrayList<>(prev.mergedUnitUids.size() + cur.mergedUnitUids.size());
                uids.addAll(prev.mergedUnitUids);
                uids.addAll(cur.mergedUnitUids);
                MessageItem merged = new MessageItem(
                        primary.key, primary.category, primary.rawKind, primary.projectId, primary.projectName,
                        primary.unitUid, primary.sessionId, primary.agentTarget, primary.title, primary.authorName,
                        primary.body, primary.parentBody, primary.updatedAt,
                        prev.unread || cur.unread,
                        primary.mediaUrls, primary.rawItem, primary.rawProject,
                        rgId, keys, uids);
                out.set(existingIdx, merged);
            }
        }
        return out;
    }

    /**
     * Lightweight O(N) unread badge counter for Simple Mode bottom Messages tab.
     */
    public static UnreadBadges.SessionBadge computeMessagesBadgeFast(
            JSONObject boardJson,
            String activeProjectId,
            boolean allProjects,
            UnreadBadges.SessionBadge fallback,
            java.util.function.Predicate<String> isOptimisticallyReadSession) {
        if (boardJson == null) return fallback != null ? fallback : UnreadBadges.SessionBadge.EMPTY;
        JSONArray projects = boardJson.optJSONArray("projects");
        if (projects == null || projects.length() == 0) {
            return fallback != null ? fallback : UnreadBadges.SessionBadge.EMPTY;
        }
        int repliesAndMentionsUnread = 0;
        int waitingCount = 0;
        boolean hasErr = fallback != null && fallback.errors > 0;
        boolean allowDoneUnread = isBoardDoneUnreadEnabled(boardJson);
        Set<String> waitingSessionIds = new LinkedHashSet<>();
        Set<String> extraUnreadSessions = new LinkedHashSet<>();
        Set<String> seenUnreadRgReplies = new LinkedHashSet<>();

        for (int i = 0; i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            String pid = firstNonEmpty(str(proj, "id"), str(proj, "project_id"));
            JSONObject groups = proj.optJSONObject("groups");
            if (groups == null) continue;

            JSONArray replyArr = groups.optJSONArray("reply");
            for (int j = 0; replyArr != null && j < replyArr.length(); j++) {
                JSONObject item = replyArr.optJSONObject(j);
                if (item != null && !com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item)
                        && (item.optBoolean("new", false) || item.optBoolean("unread", false))) {
                    JSONObject parentObj = item.optJSONObject("parent");
                    String parentText = parentObj != null ? parentObj.optString("body", "") : "";
                    String rgId = extractReviewGroupId(parentText);
                    if (!rgId.isEmpty()) {
                        String kind = str(item, "kind").toLowerCase(Locale.ROOT);
                        String cat = "mention".equals(kind)
                                ? SimpleFeedModel.MSG_CATEGORY_MENTION : SimpleFeedModel.MSG_CATEGORY_REPLY;
                        String author = cleanAuthorLabel(firstNonEmpty(
                                str(item, "author_name"), str(item, "author"), str(item, "actor")));
                        String bodyText = firstNonEmpty(
                                extractTextField(item, "body"),
                                extractTextField(item, "excerpt"),
                                extractTextField(item, "preview"));
                        String dedupKey = reviewGroupReplyDedupKey(pid, cat, author, bodyText, parentText);
                        if (!dedupKey.isEmpty() && !seenUnreadRgReplies.add(dedupKey)) {
                            continue;
                        }
                    }
                    repliesAndMentionsUnread++;
                }
            }

            JSONArray questionArr = groups.optJSONArray("question");
            if (questionArr != null) {
                for (int j = 0; j < questionArr.length(); j++) {
                    JSONObject item = questionArr.optJSONObject(j);
                    if (item == null) continue;
                    waitingCount++;
                    String sid = firstNonEmpty(str(item, "session_id"), str(item, "run_id"));
                    if (!sid.isEmpty()) waitingSessionIds.add(sid);
                }
            }

            boolean sessionInScope = allProjects || pid.isEmpty()
                    || (activeProjectId != null && activeProjectId.equals(pid));
            JSONArray sessionArr = groups.optJSONArray("session");
            for (int j = 0; sessionArr != null && j < sessionArr.length(); j++) {
                JSONObject item = sessionArr.optJSONObject(j);
                if (item == null) continue;
                String sid = firstNonEmpty(str(item, "id"), str(item, "session_id"), str(item, "run_id"));
                String st = firstNonEmpty(str(item, "state"), str(item, "status")).toLowerCase(Locale.ROOT);
                if ("waiting".equals(st) || "waiting_user".equals(st)) {
                    waitingCount++;
                    if (!sid.isEmpty()) waitingSessionIds.add(sid);
                    continue;
                }
                boolean isErr = "error".equals(st) || "failed".equals(st) || "errored".equals(st);
                if (isErr) hasErr = true;
                if (!sessionInScope || sid.isEmpty() || waitingSessionIds.contains(sid)) continue;
                if (isOptimisticallyReadSession != null && isOptimisticallyReadSession.test(sid)) continue;
                boolean isDone = "done".equals(st);
                if (isDone && !allowDoneUnread) continue;
                boolean isDoneUnread = isDone && item.optBoolean("new", true);
                boolean isExplicitNew = !isDone && (item.optBoolean("new", false) || item.optBoolean("unread", false));
                if (isDoneUnread || isErr || isExplicitNew) {
                    extraUnreadSessions.add(sid);
                }
            }
        }
        if (fallback != null && fallback.unseenById != null) {
            for (Map.Entry<String, String> entry : fallback.unseenById.entrySet()) {
                String sid = entry.getKey();
                String outcome = entry.getValue();
                if (!allowDoneUnread && "done".equals(outcome)) continue;
                if (sid != null && !sid.isEmpty()
                        && !waitingSessionIds.contains(sid)
                        && (isOptimisticallyReadSession == null || !isOptimisticallyReadSession.test(sid))) {
                    extraUnreadSessions.add(sid);
                }
            }
        }
        int total = repliesAndMentionsUnread + waitingCount + extraUnreadSessions.size();
        return UnreadBadges.SessionBadge.ofCount(total, hasErr);
    }

    private static String joinQuestionLines(JSONArray arr) {
        if (arr == null || arr.length() == 0) return "";
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < arr.length(); i++) {
            Object el = arr.opt(i);
            String line;
            if (el instanceof JSONObject) {
                line = extractFromTextObject((JSONObject) el);
            } else if (el != null && el != JSONObject.NULL) {
                line = unwrapStructuredText(el.toString());
            } else {
                line = "";
            }
            if (line != null && !line.trim().isEmpty()) {
                if (sb.length() > 0) sb.append('\n');
                sb.append(line.trim());
            }
        }
        return sb.toString();
    }

    private static void sortMessagesUnreadFirst(List<MessageItem> list) {
        if (list == null || list.size() <= 1) return;
        list.sort((a, b) -> {
            if (a.unread != b.unread) return a.unread ? -1 : 1;
            return compareMessageTimeDesc(a, b);
        });
    }

    private static void sortMessagesByTimeDesc(List<MessageItem> list) {
        if (list == null || list.size() <= 1) return;
        list.sort(MessageQueueParser::compareMessageTimeDesc);
    }

    private static int compareMessageTimeDesc(MessageItem a, MessageItem b) {
        int cmpTs = Long.compare(
                FeedRankingAndSearch.parseTimestampMs(b.updatedAt),
                FeedRankingAndSearch.parseTimestampMs(a.updatedAt));
        if (cmpTs != 0) return cmpTs;
        return b.updatedAt.compareTo(a.updatedAt);
    }
}
