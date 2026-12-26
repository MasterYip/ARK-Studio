/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.text.TextUtils;
import android.widget.TextView;
import android.widget.Toast;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.feed.FeedMapTarget;
import com.masteryip.arkstudio.model.feed.FeedResearchLines;
import com.masteryip.arkstudio.model.feed.FeedTopics;
import com.masteryip.arkstudio.ui.FlowLayout;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;
import java.util.function.IntConsumer;

/**
 * Research line and topic chips at the head of the detail page's meta strip. In simple mode a
 * tap opens the map scoped to the line or topic with this item located (a picker first when
 * there are several); long-press lists them all.
 * {@code GET /api/reviews/{id}} members carry neither tags nor topics, so review groups
 * read their members once through {@code /api/units/batch}.
 */
final class DetailScopeStrip {
    private static final int MAX_MEMBER_UNITS = 50;
    private static final int MAX_PARENT_UNITS = 12;

    private DetailScopeStrip() {}

    /**
     * When a loaded unit (e.g. an {@code ask}-created Decision) carries no direct research-line
     * tags, fetches its parent units once via {@code /api/units/batch} and stores them on
     * {@code unit._parent_units} so {@link FeedResearchLines#forDetail} can display inherited lines.
     * Call off the UI thread.
     */
    static void enrichParentUnitsForScope(ArkClient client, JSONObject unit) {
        if (client == null || unit == null || !FeedResearchLines.fromItem(unit).isEmpty()) return;
        JSONArray parents = unit.optJSONArray("parents");
        if (parents == null || parents.length() == 0) return;
        List<String> uids = new ArrayList<>();
        for (int i = 0; i < parents.length() && uids.size() < MAX_PARENT_UNITS; i++) {
            JSONObject obj = parents.optJSONObject(i);
            String uid = obj != null
                    ? SimpleFeedModel.extractUnitUid(obj)
                    : parents.optString(i, "").trim();
            if (!uid.isEmpty() && !"null".equalsIgnoreCase(uid) && !uids.contains(uid)) {
                uids.add(uid);
            }
        }
        if (uids.isEmpty()) return;
        try {
            JSONObject res = client.get("/api/units/batch?units=" + ArkClient.enc(TextUtils.join(",", uids)));
            JSONArray fetched = res == null ? null : res.optJSONArray("units");
            if (fetched != null && fetched.length() > 0) {
                unit.put("_parent_units", fetched);
            }
        } catch (Exception ignored) {}
    }

    /** Members as full units (tags, parents, topics), or {@code null} when unavailable. Call off the UI thread. */
    static JSONArray fetchMemberUnits(ArkClient client, JSONArray members) {
        List<String> uids = new ArrayList<>();
        for (int i = 0; members != null && i < members.length() && uids.size() < MAX_MEMBER_UNITS; i++) {
            String uid = SimpleFeedModel.extractUnitUid(members.optJSONObject(i));
            if (!uid.isEmpty() && !uids.contains(uid)) uids.add(uid);
        }
        if (uids.isEmpty() || client == null) return null;
        try {
            JSONObject res = client.get("/api/units/batch?units=" + ArkClient.enc(TextUtils.join(",", uids)));
            return res == null ? null : res.optJSONArray("units");
        } catch (Exception e) {
            return null;
        }
    }

    /** Adds the line and topic chips; returns true when at least one was added. */
    static boolean addTo(SimpleFeedDetailActivity a, FlowLayout flow,
                         JSONObject unit, JSONObject rawItem, JSONArray members, JSONArray memberUnits) {
        boolean toMap = UiModeStore.isSimpleMode(a, a.session);
        List<String> locate = FeedMapTarget.locateCandidates(a.unitUid, members, memberUnits);
        List<String> lines = FeedResearchLines.forDetail(unit, rawItem, members, memberUnits);
        TextView linePill = lines.isEmpty() ? null : FeedLinePill.detail(a, lines);
        if (linePill != null) {
            if (toMap) {
                Ui.clickable(linePill, v -> choose(a, R.string.detail_line_choose, lines,
                        i -> openMap(a, "", lines.get(i), locate)));
            }
            flow.addView(linePill);
        }
        List<FeedTopics.Topic> topics = FeedTopics.forDetail(unit, rawItem, members, memberUnits);
        TextView topicPill = topicPill(a, topics);
        if (topicPill != null) {
            List<String> names = new ArrayList<>(topics.size());
            for (FeedTopics.Topic t : topics) names.add(t.label());
            if (toMap) {
                Ui.clickable(topicPill, v -> choose(a, R.string.detail_topic_choose, names,
                        i -> openMap(a, topics.get(i).uid, "", locate)));
            } else if (a.effectiveProjectId().equals(a.session.projectId)) {
                Ui.clickable(topicPill, v -> choose(a, R.string.detail_topic_choose, names,
                        i -> a.startActivity(ResearchActivity.topic(a, topics.get(i).uid))));
            }
            flow.addView(topicPill);
        }
        return linePill != null || topicPill != null;
    }

    private static TextView topicPill(BaseActivity a, List<FeedTopics.Topic> topics) {
        String label = FeedTopics.pillLabel(topics);
        if (label.isEmpty()) return null;
        TextView tv = Ui.oneLine(Ui.label(a, a.getString(R.string.detail_topic_pill, label), 11.5f,
                ZhihuReviewCardView.zhihuTitle(a), true));
        tv.setMaxWidth(Ui.dp(a, 220));
        tv.setEllipsize(TextUtils.TruncateAt.END);
        tv.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 6));
        tv.setPadding(Ui.dp(a, 7), Ui.dp(a, 2.5f), Ui.dp(a, 7), Ui.dp(a, 2.5f));
        String all = describe(topics);
        tv.setContentDescription(a.getString(R.string.detail_topic_pill_desc, all));
        tv.setOnLongClickListener(v -> {
            Toast.makeText(a, a.getString(R.string.detail_topic_pill_all, all), Toast.LENGTH_LONG).show();
            return true;
        });
        return tv;
    }

    /** A cross-project item asks to switch projects first (the map always shows the current one). */
    private static void openMap(SimpleFeedDetailActivity a, String topic, String line, List<String> locate) {
        String project = a.targetProjectName.isEmpty() ? a.session.projectName : a.targetProjectName;
        a.openProjectDestination(a.effectiveProjectId(), project, MapScopeRequest.intent(a, topic, line, locate));
    }

    private static void choose(Context c, int title, List<String> names, IntConsumer pick) {
        if (names.size() == 1) {
            pick.accept(0);
            return;
        }
        new ArkDialogs.Platform(c).setTitle(title)
                .setItems(names.toArray(new String[0]), (d, which) -> pick.accept(which))
                .setNegativeButton(R.string.cancel, null).show();
    }

    private static String describe(List<FeedTopics.Topic> topics) {
        List<String> rows = new ArrayList<>(topics.size());
        for (FeedTopics.Topic t : topics) rows.add(t.title.isEmpty() ? t.uid : t.title + " · " + t.uid);
        return TextUtils.join("\n", rows);
    }
}