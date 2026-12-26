/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.NeedsCards;
import com.masteryip.arkstudio.model.NeedsToolbarLayout;
import com.masteryip.arkstudio.model.RoadmapProposal;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Home's "Needs you", the same cards as the web (needs-ui.js): reviews and
 * decisions, the units of one delivery in one card with a member table, and
 * review groups.  Layout, filtering and line folds are shared with Research.
 */
final class NeedsSection {

    private NeedsSection() {
    }

    static NeedsList render(BaseActivity a, LinearLayout content, JSONArray needs, ReviewUi.Done refresh) {
        return render(a, content, needs, refresh, null);
    }

    static NeedsList render(BaseActivity a, LinearLayout content, JSONArray needs,
                            ReviewUi.Done refresh, NeedsList.LiveCountsListener liveListener) {
        int total = needs == null ? 0 : needs.length();
        LinearLayout head = Ui.row(a);
        head.addView(HomePulse.caption(a, R.string.needs_you));
        TextView count = Ui.chip(a, String.valueOf(total),
                total == 0 ? Ui.muted(a) : Ui.warn(a),
                total == 0 ? Ui.codeBg(a) : Ui.warnSoft(a));
        head.addView(count, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        head.addView(new View(a), Ui.lp(0, 1, 1));
        int listWidthDp = NeedsToolbarLayout.availableListWidthDp(
                a.getResources().getConfiguration().screenWidthDp, true);
        boolean compactHeader = NeedsToolbarLayout.useCompactSectionHeaderAction(listWidthDp);
        String viewAllLabel = a.getString(R.string.pulse_view_all);
        LinearLayout all = Ui.row(a);
        all.setGravity(Gravity.CENTER);
        all.setMinimumHeight(Ui.dp(a, 44));
        all.setMinimumWidth(Ui.dp(a, compactHeader ? 44 : 64));
        all.setPadding(Ui.dp(a, 6), 0, Ui.dp(a, 2), 0);
        if (!compactHeader) {
            TextView label = Ui.label(a, viewAllLabel, 13, Ui.accent(a), false);
            label.setSingleLine(true);
            all.addView(label);
        }
        ImageView icon = new ImageView(a);
        icon.setImageResource(R.drawable.ic_web_external);
        icon.setColorFilter(Ui.accent(a));
        all.addView(icon, Ui.margins(a, Ui.dp(a, 15), Ui.dp(a, 15), compactHeader ? 0 : 4, 0, 0, 0));
        all.setContentDescription(viewAllLabel);
        all.setTooltipText(viewAllLabel);
        Ui.clickable(all, com.masteryip.arkstudio.ui.Async.startClick(a, ResearchActivity.intent(a, "#/research/review")));
        head.addView(all);
        content.addView(head);

        return new NeedsList(a, content, needs, c -> card(a, c, refresh), n -> count.setText(String.valueOf(n)),
                (entries, hasLiveSessions, tot, unseen) -> {
                    count.setText(String.valueOf(tot));
                    boolean hasNew = unseen > 0;
                    count.setTextColor(hasNew ? Ui.warn(a) : Ui.muted(a));
                    count.setBackground(Ui.rounded(hasNew ? Ui.warnSoft(a) : Ui.codeBg(a), 0, a, 999));
                    if (liveListener != null) liveListener.onLiveCounts(entries, hasLiveSessions, tot, unseen);
                });
    }

    static View card(BaseActivity a, NeedsCards.Card card, ReviewUi.Done refresh) {
        switch (card.type) {
            case NeedsCards.DELIVERY: return deliveryCard(a, card, refresh);
            case NeedsCards.REVIEW_GROUP: return reviewGroupCard(a, card.item, refresh);
            default: return itemCard(a, card.item, refresh);
        }
    }

    private static TextView kindChip(BaseActivity a, String text, boolean decision) {
        return Ui.chip(a, text, decision ? Ui.warn(a) : Ui.ok(a), decision ? Ui.warnSoft(a) : Ui.okSoft(a));
    }

    private static LinearLayout titleRow(BaseActivity a, String uid, String title) {
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 2));
        if (uid != null && !uid.isEmpty()) {
            TextView id = Ui.label(a, uid, 12, Ui.muted(a), true);
            id.setTypeface(android.graphics.Typeface.MONOSPACE, android.graphics.Typeface.BOLD);
            id.setPadding(0, 0, Ui.dp(a, 8), 0);
            row.addView(id);
        }
        TextView text = Ui.label(a, title, 16, Ui.text(a), true);
        text.setMaxLines(2);
        text.setEllipsize(android.text.TextUtils.TruncateAt.END);
        row.addView(text, Ui.lp(0, Ui.WRAP, 1));
        return row;
    }

    private static LinearLayout metaRow(BaseActivity a, int round, int comments, String atText,
                                        List<String> lines) {
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 2), 0, Ui.dp(a, 2));
        FeedLinePill.attachCard(a, row, lines, null, 0, 6);
        if (round > 0) row.addView(ReviewUi.roundChip(a, round));
        if (comments > 0) row.addView(Ui.chip(a, "✎ " + comments, Ui.accent(a), Ui.accentSoft(a)));
        row.addView(new View(a), Ui.lp(0, 1, 1));
        String ago = Fmt.ago(a, atText);
        if (ago.isEmpty()) ago = atText == null ? "" : atText;
        row.addView(Ui.small(a, ago));
        return row;
    }

    // ------------------------------------------------------------- items

    static View itemCard(BaseActivity a, JSONObject item, ReviewUi.Done refresh) {
        LinearLayout card = Ui.card(a);
        String uid = item.optString("uid");
        boolean decision = "decision".equals(NeedsCards.kind(item));
        boolean approval = !decision && "approval".equalsIgnoreCase(item.optString("review_kind", ""));
        LinearLayout badgeRow = Ui.row(a);
        if (item.optBoolean("new", false)) {
            badgeRow.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        }
        if (decision) {
            badgeRow.addView(kindChip(a, a.getString(R.string.needs_kind_decision), true));
        } else if (approval) {
            badgeRow.addView(Ui.chip(a, a.getString(R.string.notify_tag_approval),
                    Ui.accent(a), Ui.accentSoft(a)));
        } else {
            badgeRow.addView(kindChip(a, a.getString(R.string.pulse_kind_acceptance), false));
        }
        String unitType = item.optString("type", "");
        if (!unitType.isEmpty()) {
            badgeRow.addView(Ui.chip(a, com.masteryip.arkstudio.ui.Labels.of(a, unitType),
                    Ui.typeColor(a, unitType), Ui.typeSoft(a, unitType)));
        }
        if (!uid.isEmpty()) {
            TextView idChip = Ui.chip(a, uid, Ui.muted(a), Ui.codeBg(a));
            idChip.setTypeface(android.graphics.Typeface.MONOSPACE, android.graphics.Typeface.BOLD);
            badgeRow.addView(idChip);
        }
        String imp = item.optString("importance", "");
        if (!imp.isEmpty() && ("critical".equalsIgnoreCase(imp) || "high".equalsIgnoreCase(imp)
                || "urgent".equalsIgnoreCase(imp) || "p0".equalsIgnoreCase(imp))) {
            badgeRow.addView(Ui.chip(a, imp.toUpperCase(java.util.Locale.ROOT),
                    Ui.importanceColor(a, imp), Ui.importanceSoft(a, imp)));
        }
        badgeRow.addView(new View(a), Ui.lp(0, 1, 1));
        List<ActionSheet.Item> extraTop = null;
        if (!uid.isEmpty() && !"read_only".equals(a.session.permission)) {
            boolean isNew = item.optBoolean("new", false);
            extraTop = Collections.singletonList(ActionSheet.Item.of(
                    isNew ? NodeMenu.ID_MARK_READ : NodeMenu.ID_MARK_UNREAD,
                    a.getString(isNew ? R.string.badge_mark_read : R.string.badge_mark_unread),
                    R.drawable.ic_pulse_check, 0,
                    () -> BadgeStore.get().setUnitUnread(a, uid, !isNew, () -> {
                        a.toast(a.getString(isNew ? R.string.badge_marked_read : R.string.badge_marked_unread));
                        if (refresh != null) refresh.run();
                        else a.reload();
                    })));
        }
        final List<ActionSheet.Item> itemExtra = extraTop;
        if (!uid.isEmpty()) {
            ImageView more = new ImageView(a);
            more.setImageResource(R.drawable.ic_web_more);
            more.setColorFilter(Ui.muted(a));
            more.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
            int pad = Ui.dp(a, 8);
            more.setPadding(pad, pad, pad, pad);
            more.setContentDescription(a.getString(R.string.graph_menu));
            more.setTooltipText(a.getString(R.string.graph_menu));
            Ui.clickable(more, v -> NodeMenu.show(a, v, item, true, itemExtra));
            badgeRow.addView(more, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));
        }
        card.addView(badgeRow);
        LinearLayout title = titleRow(a, "", item.optString("title", uid));
        Ui.clickable(title, v -> {
            if (MapScopeRequest.openRoadmapProposal(a, item, item.optString("project_id"),
                    item.optString("project_name"))) return;
            ReviewUi.openUnit(a, uid, item.optString("type"));
        });
        card.addView(title);
        card.addView(metaRow(a, item.optInt("review_round"), item.optInt("comments_open"),
                Fmt.updatedAgo(a, item), com.masteryip.arkstudio.model.feed.FeedResearchLines.fromItem(item)));
        if (!decision) {
            String focus = ReviewUi.str(item, "review_focus");
            if (focus.isEmpty()) focus = ReviewUi.str(item, "excerpt_plain");
            card.addView(ReviewUi.noteBox(a, ReviewUi.str(item, "review_note"), focus, uid, item.optJSONArray("review_anchors")));
            View prev = ReviewUi.previousRound(a, item.optJSONObject("review_prev"));
            if (prev != null) card.addView(prev);
            View changes = ReviewUi.changesToggle(a, uid, item.optJSONObject("review_changes"), item.optJSONObject("review_base"), null);
            if (changes != null) card.addView(changes);
        } else {
            String excerpt = ReviewUi.str(item, "excerpt_plain");
            if (!excerpt.isEmpty()) {
                TextView text = Ui.label(a, excerpt, 13.5f, Ui.muted(a), false);
                text.setLineSpacing(0, 1.32f);
                text.setMaxLines(3);
                text.setEllipsize(android.text.TextUtils.TruncateAt.END);
                card.addView(text, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
            }
        }
        JSONArray media = item.optJSONArray("media");
        if (media != null && media.length() > 0) card.addView(ReviewUi.thumbStrip(a, media, item.optString("title")));
        if (!a.session.isReadOnly()) {
            if (RoadmapProposal.isCard(item)) {
                // Roadmap proposal cards have a dedicated Map > Roadmap acceptance
                // flow; hide the generic unit Accept (T-0866) and show one button
                // that opens the current/proposed preview.
                card.addView(ReviewUi.actionBar(a, Collections.singletonList(
                        new ReviewUi.Action(R.drawable.ic_web_external,
                                a.getString(R.string.roadmap_proposal_preview_accept), true,
                                v -> MapScopeRequest.openRoadmapProposal(a, item, item.optString("project_id"),
                                        item.optString("project_name"))))));
            } else {
                new InlineReview(a, card, item, decision, refresh);
            }
        } else {
            card.addView(ReviewUi.actionBar(a, Collections.singletonList(
                    new ReviewUi.Action(R.drawable.ic_web_external, a.getString(R.string.open), false,
                            ReviewUi.openUnitClick(a, uid, item.optString("type"))))));
        }
        if (!uid.isEmpty()) NodeMenu.attach(a, card, item, itemExtra);
        card.setTag("needs:" + uid);
        return card;
    }

    // --------------------------------------------------------- deliveries

    static View deliveryCard(BaseActivity a, NeedsCards.Card group, ReviewUi.Done refresh) {
        LinearLayout card = Ui.card(a);
        boolean anyNew = group.item != null && group.item.optBoolean("new", false);
        if (!anyNew) {
            for (JSONObject m : group.members) {
                if (m.optBoolean("new", false)) { anyNew = true; break; }
            }
        }
        LinearLayout topRow = Ui.row(a);
        if (anyNew) topRow.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        topRow.addView(kindChip(a, a.getString(R.string.review_delivery), false));
        card.addView(topRow);
        LinearLayout title = titleRow(a, "", group.title + "  ·  " + ReviewUi.countLabel(a, group.members));
        String parent = group.parent == null ? "" : group.parent.optString("uid");
        Ui.clickable(title, ReviewUi.openUnitClick(a, parent.isEmpty() ? group.uid() : parent,
                parent.isEmpty() ? group.item.optString("type") : "task"));
        card.addView(title);
        String newest = "";
        JSONArray memberArr = new JSONArray();
        for (JSONObject m : group.members) {
            memberArr.put(m);
            String at = ReviewUi.str(m, "review_since");
            if (at.isEmpty()) at = ReviewUi.str(m, "updated_at");
            if (at.compareTo(newest) > 0) newest = at;
        }
        card.addView(metaRow(a, 0, 0, newest,
                com.masteryip.arkstudio.model.feed.FeedResearchLines.forDetail(group.parent, group.item, memberArr)));
        card.addView(Ui.small(a, "ⓘ " + explain(a, group)));
        card.addView(ReviewUi.memberTable(a, group.members, false));
        LinearLayout rows = Ui.column(a);
        rows.setVisibility(View.GONE);
        List<ReviewUi.Action> actions = new ArrayList<>();
        if (!a.session.isReadOnly()) {
            actions.add(new ReviewUi.Action(R.drawable.ic_pulse_check, a.getString(R.string.review_accept_all), true,
                    new ReviewAct(a, 0, group, null, refresh)));
            actions.add(new ReviewUi.Action(R.drawable.ic_web_undo, a.getString(R.string.needs_send_back), false,
                    new ReviewAct(a, 1, group, null, refresh)));
        }
        final ReviewUi.Action[] oneByOneRef = new ReviewUi.Action[1];
        ReviewUi.Action oneByOne = new ReviewUi.Action(R.drawable.ic_web_list,
                a.getString(R.string.review_one_by_one), false, v -> {
            boolean open = rows.getVisibility() != View.VISIBLE;
            if (open && rows.getChildCount() == 0) {
                for (JSONObject m : group.members) rows.addView(itemCard(a, m, refresh));
            }
            rows.setVisibility(open ? View.VISIBLE : View.GONE);
            oneByOneRef[0].update(open ? R.drawable.ic_web_fold : R.drawable.ic_web_list,
                    a.getString(open ? R.string.review_collapse : R.string.review_one_by_one), open);
        });
        oneByOneRef[0] = oneByOne;
        actions.add(oneByOne);
        card.addView(ReviewUi.actionBar(a, actions));
        card.addView(rows);
        final boolean deliveryAnyNew = anyNew;
        final String deliveryTargetUid = parent.isEmpty() ? group.uid() : parent;
        final String deliveryTargetType = parent.isEmpty()
                ? (group.item == null ? "" : group.item.optString("type")) : "task";
        ActionSheet.bindLongPress(card, () -> showDeliveryMenu(
                a, group, deliveryTargetUid, deliveryTargetType, deliveryAnyNew, refresh));
        card.setTag("needs:" + group.key);
        return card;
    }

    private static void showDeliveryMenu(
            BaseActivity a,
            NeedsCards.Card group,
            String primaryUid,
            String primaryType,
            boolean anyNew,
            ReviewUi.Done refresh) {
        ActionSheet.Builder sheet = ActionSheet.with(a)
                .pill(a.getString(R.string.review_delivery), Ui.ok(a), Ui.okSoft(a), false)
                .title(group.title)
                .subtitle(ReviewUi.countLabel(a, group.members));
        if (!primaryUid.isEmpty()) {
            sheet.add(ActionSheet.Item.of("open", a.getString(R.string.ni_details),
                    R.drawable.ic_web_overview, 1,
                    ReviewUi.openUnitRun(a, primaryUid, primaryType)));
        }
        if (!"read_only".equals(a.session.permission) && !group.members.isEmpty()) {
            sheet.add(ActionSheet.Item.of(
                    anyNew ? NodeMenu.ID_MARK_READ : NodeMenu.ID_MARK_UNREAD,
                    a.getString(anyNew ? R.string.badge_mark_read : R.string.badge_mark_unread),
                    R.drawable.ic_pulse_check, 1, () -> {
                        JSONArray keys = new JSONArray();
                        for (JSONObject m : group.members) {
                            String mUid = m.optString("uid");
                            if (!mUid.isEmpty()) keys.put("u:" + mUid);
                        }
                        if (keys.length() == 0) return;
                        a.call(() -> {
                            JSONObject body = new JSONObject();
                            if (anyNew) body.put("items", keys).put("opened", keys);
                            else body.put("unopened", keys);
                            return a.api.post("/api/needs/seen", body);
                        }, ok -> {
                            BadgeStore.get().invalidate();
                            a.toast(a.getString(anyNew ? R.string.badge_marked_read : R.string.badge_marked_unread));
                            if (refresh != null) refresh.run();
                            else a.reload();
                        });
                    }));
        }
        if (!a.session.isReadOnly()) {
            sheet.add(ActionSheet.Item.of("accept_all", a.getString(R.string.review_accept_all),
                    R.drawable.ic_pulse_check, 2, new ReviewAct(a, 0, group, null, refresh)));
            sheet.add(ActionSheet.Item.of("send_back", a.getString(R.string.needs_send_back),
                    R.drawable.ic_web_undo, 2, new ReviewAct(a, 1, group, null, refresh)));
        }
        if (!primaryUid.isEmpty()) {
            sheet.add(ActionSheet.Item.of("copy_uid", a.getString(R.string.ni_copy),
                    R.drawable.ic_web_copy, 3,
                    ActionSheet.copyAction(a, "UID", primaryUid, a.getString(R.string.media_copied_ref, primaryUid))));
        }
        sheet.show();
    }

    static String explain(BaseActivity a, NeedsCards.Card group) {
        NeedsCards.Explain why = NeedsCards.explain(group);
        List<String> parts = new ArrayList<>();
        if (!why.parents.isEmpty()) parts.add(a.getString(R.string.review_why_parent, android.text.TextUtils.join(", ", why.parents)));
        if (why.linked) parts.add(a.getString(R.string.review_why_linked));
        if (!why.delivery.isEmpty()) parts.add(a.getString(R.string.review_why_delivery, why.deliveryName()));
        else parts.add(a.getString(R.string.review_why_window, Math.max(1, why.minutes)));
        return android.text.TextUtils.join(" · ", parts);
    }

    // ------------------------------------------------------ review groups

    static View reviewGroupCard(BaseActivity a, JSONObject group, ReviewUi.Done refresh) {
        LinearLayout card = Ui.card(a);
        List<JSONObject> members = new ArrayList<>();
        JSONArray ms = group.optJSONArray("members");
        for (int i = 0; ms != null && i < ms.length(); i++) {
            JSONObject m = ms.optJSONObject(i);
            if (m != null) members.add(m);
        }
        LinearLayout topRow = Ui.row(a);
        if (group.optBoolean("new", false)) {
            topRow.addView(Ui.unreadDot(a, Ui.unreadBadge(a), false));
        }
        topRow.addView(kindChip(a, a.getString(R.string.review_group), false));
        card.addView(topRow);
        card.addView(titleRow(a, "", group.optString("title") + "  ·  " + ReviewUi.countLabel(a, members)));
        card.addView(metaRow(a, Math.max(1, group.optInt("round")), group.optInt("comments_open"),
                Fmt.updatedAgo(a, group), com.masteryip.arkstudio.model.feed.FeedResearchLines.fromItem(group)));
        String summary = ReviewUi.str(group, "summary");
        if (!summary.isEmpty()) card.addView(Ui.small(a, summary));
        card.addView(ReviewUi.noteBox(a, ReviewUi.str(group, "review_note"), "", "", group.optJSONArray("anchors")));
        JSONArray comments = group.optJSONArray("comments");
        if (comments != null && comments.length() > 0) {
            LinearLayout box = ReviewUi.barBox(a, Ui.warn(a), 0x00000000);
            int shown = 0;
            for (int i = comments.length() - 1; i >= 0 && shown < 3; i--) {
                JSONObject c = comments.optJSONObject(i);
                if (c == null || "agent_reply".equals(c.optString("kind"))) continue;
                boolean resolved = c.optBoolean("resolved");
                box.addView(Ui.label(a, (resolved ? "✓ " : "● ") + ReviewUi.str(c, "body"), 14,
                        resolved ? Ui.muted(a) : Ui.text(a), false));
                shown++;
            }
            if (shown > 0) card.addView(box);
        }
        card.addView(ReviewUi.memberTable(a, members, true));
        boolean pending = false;
        for (JSONObject m : members) if (ReviewUi.str(m, "outcome").isEmpty()) pending = true;
        List<ReviewUi.Action> actions = new ArrayList<>();
        if (!a.session.isReadOnly()) {
            actions.add(new ReviewUi.Action(R.drawable.ic_pulse_check, a.getString(R.string.needs_accept),
                    true, pending, new ReviewAct(a, 2, null, group, refresh)));
            actions.add(new ReviewUi.Action(R.drawable.ic_web_undo, a.getString(R.string.needs_send_back),
                    false, pending, new ReviewAct(a, 3, null, group, refresh)));
            actions.add(new ReviewUi.Action(R.drawable.ic_web_message, a.getString(R.string.needs_comment),
                    false, true, new ReviewAct(a, 4, null, group, refresh)));
        }
        if (!actions.isEmpty()) card.addView(ReviewUi.actionBar(a, actions));
        final String rgId = group.optString("id", group.optString("uid", ""));
        final String rgTitle = group.optString("title", rgId);
        final String rgKind = group.optString("review_kind", "");
        Runnable openGroup = () -> {
            if (!rgId.isEmpty()) {
                a.startActivity(SimpleFeedDetailActivity.intentForReviewGroup(
                        a, a.session.projectId, a.session.projectName, rgId, rgTitle, rgKind));
            } else {
                a.startActivity(ResearchActivity.intent(a, "#/research/review"));
            }
        };
        Ui.clickable(card, com.masteryip.arkstudio.ui.Async.click(openGroup));
        ActionSheet.bindLongPress(card, () -> NodeMenu.showForReviewGroup(
                a, group, openGroup,
                refresh == null ? null : refresh::run));
        card.setTag("needs:" + group.optString("id"));
        return card;
    }

    private static final class ReviewAct implements View.OnClickListener, Runnable {
        final BaseActivity a;
        final int op;
        final NeedsCards.Card delivery;
        final JSONObject group;
        final ReviewUi.Done refresh;

        ReviewAct(BaseActivity a, int op, NeedsCards.Card delivery, JSONObject group, ReviewUi.Done refresh) {
            this.a = a;
            this.op = op;
            this.delivery = delivery;
            this.group = group;
            this.refresh = refresh;
        }

        @Override
        public void onClick(View v) {
            run();
        }

        @Override
        public void run() {
            if (op == 0) ReviewUi.deliveryDecide(a, delivery.title, delivery.members, true, refresh);
            else if (op == 1) ReviewUi.deliveryDecide(a, delivery.title, delivery.members, false, refresh);
            else if (op == 2) ReviewUi.groupDecide(a, group, true, refresh);
            else if (op == 3) ReviewUi.groupDecide(a, group, false, refresh);
            else if (op == 4) ReviewUi.groupComment(a, group, refresh);
        }
    }
}
