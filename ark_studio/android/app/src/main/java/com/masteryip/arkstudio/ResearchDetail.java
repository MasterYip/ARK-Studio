/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.RoadmapScope;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

final class ResearchDetail {
    private ResearchDetail() {}

    static void render(ResearchActivity a) {
        JSONObject topic = a.detail.optJSONObject("topic");
        if (topic == null) return;
        String ref = topic.optString("uid"), title = text(topic, "title");
        boolean line = topic.optBoolean("virtual"), multi = line && ref.contains(" ");
        String roadmapScope = RoadmapScope.forTopic(ref, line, a.branches);
        String activeView = "roadmap".equals(a.view) && roadmapScope.isEmpty() ? "graph" : a.view;
        a.titleView.setText(R.string.shell_topics);
        LinearLayout titleBar = Ui.row(a);
        titleBar.setGravity(android.view.Gravity.CENTER_VERTICAL);
        ImageView glyph = new ImageView(a);
        glyph.setImageResource(R.drawable.ic_web_layers);
        glyph.setBackground(Ui.rounded(0xff6366f1, 0, a, 6));
        int pad = Ui.dp(a, 4);
        glyph.setPadding(pad, pad, pad, pad);
        titleBar.addView(glyph, Ui.margins(a, Ui.dp(a, 21), Ui.dp(a, 21), 0, 0, 5, 0));
        TextView name = Ui.label(a, title, 16, Ui.text(a), true);
        if (!line) Ui.clickable(name, com.masteryip.arkstudio.ui.Async.startClick(a, NodeActivity.intent(a, ref)));
        titleBar.addView(name, Ui.lp(0, Ui.WRAP, 1));
        titleBar.addView(Ui.small(a, ref));
        List<JSONObject> linked = new ArrayList<>();
        for (JSONObject branch : rows(a.branches.optJSONArray("items"))) {
            JSONObject target = branch.optJSONObject("topic");
            if (target != null
                    && (ref.equals(text(branch, "tag")) || ref.equals(text(target, "uid"))))
                linked.add(branch);
        }
        if (!linked.isEmpty()) {
            TextView chip =
                    Ui.chip(
                            a,
                            a.getString(line ? R.string.shell_topics : R.string.tp_line),
                            Ui.accent(a),
                            Ui.accentSoft(a));
            Ui.clickable(
                    chip,
                    v -> {
                        String[] labels = new String[linked.size()];
                        String[] targets = new String[linked.size()];
                        for (int i = 0; i < linked.size(); i++) {
                            JSONObject branch = linked.get(i), t = branch.optJSONObject("topic");
                            targets[i] = line ? text(t, "uid") : text(branch, "tag");
                            labels[i] = line ? text(t, "title") : text(branch, "name");
                        }
                        if (targets.length == 1) a.openRef(targets[0]);
                        else
                            ActionSheet.pick(a, R.string.rs_lines, labels, i -> a.openRef(targets[i]));
                    });
            titleBar.addView(chip);
        }
        String status = text(topic, "status");
        if (!line && !status.isEmpty())
            titleBar.addView(
                    Ui.chip(
                            a,
                            Labels.of(a, status),
                            Ui.statusColor(a, status),
                            Ui.statusSoft(a, status)));
        if (!line) {
            NodeMenu.attach(a, titleBar, topic);
            NodeMenu.attach(a, name, topic);
        } else if (!multi) {
            LineMenu.attach(a, titleBar, title, ref, false, a.session.isReadOnly(), null, null, null);
        }
        a.content.addView(titleBar, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 7, 0, 3));
        if (line) {
            JSONArray members = a.detail.optJSONArray("members");
            a.content.addView(
                    Ui.small(
                            a,
                            a.getString(
                                            R.string.rs_members_n,
                                            members == null ? 0 : members.length())
                                    + " · "
                                    + a.getString(
                                            a.exact
                                                    ? R.string.tp_line_direct
                                                    : R.string.tp_line_children)));
        }
        String bodyText = text(topic, "body");
        if (!bodyText.isEmpty()) {
            TextView excerpt = Ui.small(a, bodyText);
            excerpt.setMaxLines(3);
            excerpt.setEllipsize(android.text.TextUtils.TruncateAt.END);
            Ui.clickable(
                    excerpt,
                    v ->
                            new ArkDialogs.Platform(a)
                                    .setTitle(title)
                                    .setMessage(bodyText)
                                    .setPositiveButton(android.R.string.ok, null)
                                    .show());
            a.content.addView(excerpt);
        }
        LinearLayout nav = Ui.row(a);
        a.content.addView(nav, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
        for (String mode : Arrays.asList("graph", "document", "timeline", "roadmap")) {
            if ("roadmap".equals(mode) && roadmapScope.isEmpty()) continue;
            int label =
                    "graph".equals(mode)
                            ? R.string.graph_map
                            : "document".equals(mode)
                                    ? R.string.rs_document
                                    : "timeline".equals(mode)
                                            ? R.string.rs_timeline
                                            : R.string.simple_map_mode_roadmap;
            nav.addView(
                    TopicWorkspace.control(
                            a,
                            a.getString(label),
                            activeView.equals(mode),
                            () -> {
                                a.view = mode;
                                a.resetScroll();
                                a.paint();
                            }),
                    Ui.lp(0, Ui.WRAP, 1));
        }
        LinearLayout toolsHead = Ui.row(a);
        toolsHead.setGravity(android.view.Gravity.CENTER_VERTICAL);
        if (!a.session.isReadOnly() && !multi)
            toolsHead.addView(
                    TopicWorkspace.control(
                            a, a.getString(R.string.tp_add_nodes), false, a::addMember));
        if (line) {
            CheckBox exact = new CheckBox(a);
            exact.setText(R.string.rs_exact);
            exact.setTextSize(12);
            exact.setChecked(a.exact);
            exact.setOnCheckedChangeListener(
                    (view, on) -> {
                        a.exact = on;
                        a.resetScroll();
                        a.reload();
                    });
            toolsHead.addView(exact);
        }
        toolsHead.addView(new android.view.View(a), Ui.lp(0, 1, 1));
        Button more = TopicWorkspace.control(a, "⋯", false, com.masteryip.arkstudio.ui.Async.NOOP);
        more.setContentDescription(a.getString(R.string.nav_more));
        more.setOnClickListener(
                v -> {
                    ActionSheet.Builder sheet = ActionSheet.with(a).title(title);
                    if (!line) {
                        sheet.add(
                                ActionSheet.Item.of(
                                        "details",
                                        a.getString(R.string.map_open_details),
                                        0,
                                        0,
                                        com.masteryip.arkstudio.ui.Async.start(a, NodeActivity.intent(a, ref))));
                    }
                    sheet.add(
                            ActionSheet.Item.of(
                                    "graph",
                                    a.getString(R.string.rs_open_graph),
                                    0,
                                    0,
                                    com.masteryip.arkstudio.ui.Async.start(a,
                                            GraphActivity.topic(a, ref, a.exact)
                                                    .putExtra("roadmap_scope", roadmapScope))));
                    if (a.topicGraph != null) {
                        sheet.add(
                                ActionSheet.Item.of(
                                        "find",
                                        a.getString(R.string.graph_find),
                                        0,
                                        0,
                                        () -> a.topicGraph.find()));
                    }
                    if (!a.session.isReadOnly() && !multi) {
                        if (line && linked.isEmpty()) {
                            sheet.add(
                                    ActionSheet.Item.of(
                                            "pin",
                                            a.getString(R.string.rs_pin),
                                            0,
                                            1,
                                            () -> pin(a, topic)));
                        }
                        String tag = lineTag(ref, a.branches);
                        if (!tag.isEmpty()) {
                            sheet.add(
                                    ActionSheet.Item.of(
                                            "rename",
                                            a.getString(R.string.rs_rename),
                                            0,
                                            1,
                                            () -> ResearchLineMove.edit(a, tag)));
                        }
                    }
                    sheet.show();
                });
        toolsHead.addView(more, Ui.lp(Ui.dp(a, 42), Ui.WRAP));
        a.content.addView(toolsHead);
        if ("roadmap".equals(activeView)) {
            renderRoadmap(a, roadmapScope);
            return;
        }
        if ("graph".equals(activeView)) {
            ResearchGraph.render(a, ref);
            return;
        }
        List<JSONObject> members = rows(a.detail.optJSONArray("members"));
        if (a.view.equals("timeline")) {
            TopicTimeline.render(a, members);
            return;
        }

        final android.content.SharedPreferences prefs = a.getSharedPreferences("topic-outline", 0);
        String key =
                a.session.serverUrl + "|" + a.session.user + "|" + a.session.projectId + "|" + ref;
        Set<String> canFold = new LinkedHashSet<>();
        int levels = 1;
        for (JSONObject m : members) {
            JSONObject out = m.optJSONObject("member");
            JSONArray media = m.optJSONArray("media");
            if ((out != null && out.optInt("children") > 0)
                    || !text(m, "body").trim().isEmpty()
                    || (media != null && media.length() > 0)
                    || "topic".equals(text(m, "type"))) canFold.add(text(m, "uid"));
            levels = Math.max(levels, 1 + (out == null ? 0 : out.optInt("depth")));
        }
        Set<String> closed = new LinkedHashSet<>(prefs.getStringSet(key, canFold));
        Runnable save =
                () -> {
                    prefs.edit().putStringSet(key, new LinkedHashSet<>(closed)).apply();
                    a.paint();
                };
        LinearLayout tools = Ui.row(a);
        a.content.addView(tools);
        CheckBox showBody = new CheckBox(a), showInfo = new CheckBox(a);
        showBody.setText(R.string.rs_show_body);
        showBody.setChecked(a.showMemberBody);
        showInfo.setText(R.string.rs_show_info);
        showInfo.setChecked(a.showMemberInfo);
        tools.addView(showBody);
        tools.addView(showInfo);
        showBody.setOnCheckedChangeListener(
                (b, on) -> {
                    a.showMemberBody = on;
                    a.getSharedPreferences("research-document", 0)
                            .edit()
                            .putBoolean("showMemberBody", on)
                            .apply();
                    a.paint();
                });
        showInfo.setOnCheckedChangeListener(
                (b, on) -> {
                    a.showMemberInfo = on;
                    a.getSharedPreferences("research-document", 0)
                            .edit()
                            .putBoolean("showMemberInfo", on)
                            .apply();
                    a.paint();
                });
        LinearLayout folds = a.strip();
        folds.addView(
                TopicWorkspace.control(
                        a,
                        a.getString(R.string.rs_unfold_all),
                        false,
                        () -> {
                            closed.clear();
                            save.run();
                        }));
        folds.addView(
                TopicWorkspace.control(
                        a,
                        a.getString(R.string.rs_fold_all),
                        false,
                        () -> {
                            closed.clear();
                            closed.addAll(canFold);
                            save.run();
                        }));
        for (int level = 1; level <= Math.min(7, levels); level++) {
            final int depth = level - 1;
            folds.addView(
                    TopicWorkspace.control(
                            a,
                            "L" + level,
                            false,
                            () -> {
                                closed.clear();
                                for (JSONObject m : members) {
                                    JSONObject out = m.optJSONObject("member");
                                    String id = text(m, "uid");
                                    if (canFold.contains(id)
                                            && (out == null ? 0 : out.optInt("depth")) >= depth)
                                        closed.add(id);
                                }
                                save.run();
                            }));
        }
        LinearLayout article = Ui.card(a);
        a.content.addView(article);
        TextView articleTitle =
                Ui.label(a, (a.topicBodyOpen ? "▾  " : "▸  ") + title, 18, Ui.text(a), true);
        articleTitle.setMinimumHeight(Ui.dp(a, 38));
        articleTitle.setGravity(android.view.Gravity.CENTER_VERTICAL);
        Ui.clickable(
                articleTitle,
                v -> {
                    a.topicBodyOpen = !a.topicBodyOpen;
                    a.paint();
                });
        article.addView(articleTitle);
        if (a.topicBodyOpen && !bodyText.isEmpty())
            article.addView(MarkdownView.render(a, bodyText, Links.opener(a)));
        article.addView(Ui.divider(a));
        List<JSONObject> shown = new ArrayList<>();
        int hiddenDepth = Integer.MAX_VALUE;
        for (JSONObject member : members) {
            JSONObject outline = member.optJSONObject("member");
            int depth = outline == null ? 0 : outline.optInt("depth");
            if (depth <= hiddenDepth) hiddenDepth = Integer.MAX_VALUE;
            if (!matches(member, a.query) || (a.query.isEmpty() && depth > hiddenDepth)) continue;
            shown.add(member);
            if (closed.contains(text(member, "uid"))) hiddenDepth = depth;
        }
        a.clamp(shown.size());
        for (int i = a.offset; i < Math.min(shown.size(), a.offset + ResearchActivity.PAGE); i++) {
            JSONObject m = shown.get(i), outline = m.optJSONObject("member");
            String uid = text(m, "uid"), body = text(m, "body");
            LinearLayout section = Ui.column(a);
            section.setPaddingRelative(
                    Ui.dp(a, 10 + 10 * Math.min(5, outline == null ? 0 : outline.optInt("depth"))),
                    Ui.dp(a, 8),
                    Ui.dp(a, 10),
                    Ui.dp(a, 8));
            LinearLayout head = Ui.row(a);
            if (canFold.contains(uid)) {
                Button fold =
                        a.button(
                                head,
                                closed.contains(uid) ? "▸" : "▾",
                                () -> {
                                    if (!closed.remove(uid)) closed.add(uid);
                                    save.run();
                                });
                fold.setContentDescription(a.getString(R.string.rs_toggle, text(m, "title")));
            }
            if (outline != null && !text(outline, "path").isEmpty()) {
                TextView order = Ui.label(a, text(outline, "path"), 11, Ui.accent(a), true);
                order.setGravity(android.view.Gravity.CENTER);
                head.addView(order, Ui.margins(a, Ui.WRAP, Ui.MATCH, 2, 0, 6, 0));
            }
            TextView memberTitle = Ui.label(a, text(m, "title"), 17, Ui.text(a), true);
            memberTitle.setMinimumHeight(Ui.dp(a, 44));
            memberTitle.setGravity(android.view.Gravity.CENTER_VERTICAL);
            Ui.clickable(
                    memberTitle,
                    v -> {
                        if (!canFold.contains(uid)) {
                            a.unit(m);
                            return;
                        }
                        if (!closed.remove(uid)) closed.add(uid);
                        save.run();
                    });
            List<ActionSheet.Item> memberExtra = null;
            boolean canRemoveMember = !a.session.isReadOnly() && !multi;
            if (canRemoveMember) {
                String associatedTag = lineTag(ref, a.branches);
                canRemoveMember = associatedTag.isEmpty() || hasTag(m, associatedTag);
            }
            if (canRemoveMember) {
                memberExtra = Collections.singletonList(ActionSheet.Item.danger(
                        "remove_from_topic",
                        a.getString(R.string.rs_remove),
                        R.drawable.ic_web_trash,
                        0,
                        () -> confirmRemoveMember(a, ref, title, uid, text(m, "title"))));
            }
            NodeMenu.attach(a, memberTitle, m, memberExtra);
            NodeMenu.attach(a, section, m, memberExtra);
            head.addView(memberTitle, Ui.lp(0, Ui.WRAP, 1));
            section.addView(head);
            if (a.showMemberInfo && !closed.contains(uid))
                section.addView(
                        Ui.small(
                                a,
                                uid
                                        + "  ·  "
                                        + Labels.of(a, text(m, "type"))
                                        + "  ·  "
                                        + Labels.of(a, text(m, "status"))));
            if (a.showMemberBody && !closed.contains(uid) && !body.isEmpty())
                section.addView(MarkdownView.render(a, body, Links.opener(a)));
            if (a.showMemberBody && !closed.contains(uid))
                for (JSONObject media : rows(m.optJSONArray("media")))
                    if (media.optInt("id") > 0) {
                        int mediaId = media.optInt("id");
                        String url = Links.absolute(a, "/api/media/" + mediaId + "/raw");
                        String cap = media.optString(
                                "caption",
                                media.optString("name", a.getString(R.string.rs_attachment)));
                        String mKind = media.optString("kind", "");
                        Runnable openMedia = () -> {
                            if (!FeedReadStateResolver.openMediaItemIfNonMedia(a, media, url)) {
                                a.startActivity(MediaActivity.intent(a, url, cap, mKind.isEmpty() ? null : mKind));
                            }
                        };
                        Button btn = a.button(section, cap, openMedia);
                        MediaMenu.attach(a, btn, url, cap, mKind, "media:" + mediaId, true, openMedia, null);
                    }
            if (!a.session.isReadOnly() && !multi) {
                String associated = lineTag(ref, a.branches);
                if (associated.isEmpty() || hasTag(m, associated)) {
                    Button memberMenu = TopicWorkspace.control(a, "⋯", false, com.masteryip.arkstudio.ui.Async.NOOP);
                    memberMenu.setContentDescription(
                            a.getString(R.string.board_task_actions, text(m, "title")));
                    memberMenu.setOnClickListener(
                            v ->
                                    ActionSheet.with(a)
                                            .title(text(m, "title"))
                                            .add(
                                                    ActionSheet.Item.of(
                                                            "details",
                                                            a.getString(R.string.map_open_details),
                                                            0,
                                                            0,
                                                            () -> a.unit(m)))
                                            .add(
                                                    ActionSheet.Item.danger(
                                                            "remove",
                                                            a.getString(R.string.rs_remove),
                                                            0,
                                                            1,
                                                            () ->
                                                                    confirmRemoveMember(
                                                                            a,
                                                                            ref,
                                                                            title,
                                                                            uid,
                                                                            text(m, "title"))))
                                            .show());
                    head.addView(memberMenu, Ui.lp(Ui.dp(a, 36), Ui.WRAP));
                }
            }
            article.addView(section);
            article.addView(Ui.divider(a));
        }
        a.paging(shown.size(), false);
    }

    private static void renderRoadmap(ResearchActivity a, String scope) {
        FrameLayout host = new FrameLayout(a);
        int height = Math.max(350, a.getResources().getConfiguration().screenHeightDp - 260);
        a.content.addView(host, Ui.lp(Ui.MATCH, Ui.dp(a, height)));
        if (a.roadmapPanel == null) {
            a.roadmapPanel = new RoadmapPanel(a, unit -> ReviewUi.openUnit(a, unit.uid, ""), scope);
        } else {
            a.roadmapPanel.setScope(scope);
        }
        if (a.roadmapPanel.getParent() instanceof android.view.ViewGroup) {
            ((android.view.ViewGroup) a.roadmapPanel.getParent()).removeView(a.roadmapPanel);
        }
        host.addView(a.roadmapPanel, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        a.roadmapPanel.setVisibility(android.view.View.VISIBLE);
        boolean force = a.roadmapForceRefresh;
        a.roadmapForceRefresh = false;
        a.roadmapPanel.load(force);
    }

    private static void confirmRemoveMember(
            ResearchActivity a, String ref, String topicTitle, String uid, String memberTitle) {
        new ArkDialogs.Platform(a)
                .setTitle(R.string.rs_remove)
                .setMessage(a.getString(R.string.rs_confirm_remove, memberTitle, topicTitle))
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(
                        android.R.string.ok,
                        (d, w) ->
                                a.call(
                                        () -> changeMember(a.api, ref, a.branches, uid, false),
                                        Links.reloadDone(a)))
                .show();
    }

    static String lineTag(String ref, JSONObject branches) {
        if (ref.contains(":")) return ref;
        for (JSONObject line : rows(branches.optJSONArray("items"))) {
            JSONObject linked = line.optJSONObject("topic");
            if (linked != null
                    && ref.equals(text(linked, "uid"))
                    && "rule".equals(text(linked, "via"))) return text(line, "tag");
        }
        return "";
    }

    static JSONObject changeMember(
            ArkClient api, String ref, JSONObject branches, String uid, boolean add)
            throws Exception {
        return changeMembers(api, ref, branches, new JSONArray().put(uid), add);
    }

    static JSONObject changeMembers(
            ArkClient api, String ref, JSONObject branches, JSONArray ids, boolean add)
            throws Exception {
        String tag = lineTag(ref, branches);
        if (tag.contains(" ")) throw new IllegalArgumentException("Combined lines are read-only");
        if (!tag.isEmpty()) {
            JSONObject result =
                    api.post(
                            "/api/units/batch",
                            new JSONObject()
                                    .put("units", ids)
                                    .put(
                                            add ? "tags_add" : "tags_remove",
                                            new JSONArray().put(tag)));
            JSONArray errors = result.optJSONArray("skipped");
            if (errors != null && errors.length() > 0)
                throw new IllegalStateException(errors.toString());
            return result;
        }
        return api.patch(
                "/api/units/" + ArkClient.enc(ref) + "/members",
                new JSONObject().put(add ? "add" : "remove", ids));
    }

    private static void pin(ResearchActivity a, JSONObject topic) {
        String tag = text(topic, "uid"), title = text(topic, "title");
        boolean exact = a.exact;
        new ArkDialogs.Platform(a)
                .setTitle(R.string.rs_pin)
                .setMessage(title)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(
                        android.R.string.ok,
                        (dialog, which) ->
                                a.call(
                                        () -> {
                                            JSONObject rule =
                                                    new JSONObject()
                                                            .put(
                                                                    exact ? "tags" : "tag_trees",
                                                                    new JSONArray().put(tag));
                                            return a.api.post(
                                                    "/api/units",
                                                    new JSONObject()
                                                            .put("type", "topic")
                                                            .put("title", title)
                                                            .put("status", "open")
                                                            .put("importance", "p2")
                                                            .put(
                                                                    "design",
                                                                    new JSONObject()
                                                                            .put("rule", rule)));
                                        },
                                        result ->
                                                a.openRef(
                                                        result.optJSONObject("unit")
                                                                .optString("uid"))))
                .show();
    }
}
