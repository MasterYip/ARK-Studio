/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.NeedsCards;
import com.masteryip.arkstudio.model.ReviewHistoryModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

final class ResearchReviews {
    private ResearchReviews() {}

    static void render(ResearchActivity a) {
        boolean history = a.page.equals("history");
        LinearLayout bar = a.strip();
        a.choice(bar, R.string.needs_you, !history, () -> a.open("review"));
        a.choice(bar, R.string.rs_history, history, () -> a.open("review/history"));
        a.search();
        if (a.data == null) return;
        if (history) {
            history(a);
            return;
        }
        JSONArray needs = a.data.optJSONArray("needs_you");
        List<NeedsCards.Card> cards = new ArrayList<>();
        for (NeedsCards.Card c : NeedsCards.cards(needs)) {
            boolean hit = matches(c.item, a.query);
            if (!hit) {
                for (JSONObject m : c.members) {
                    if (matches(m, a.query)) {
                        hit = true;
                        break;
                    }
                }
            }
            if (hit) cards.add(c);
        }
        List<JSONObject> reviews = new ArrayList<>(), selected = new ArrayList<>();
        for (NeedsCards.Card c : cards) {
            List<JSONObject> members =
                    c.type == NeedsCards.DELIVERY
                            ? c.members
                            : c.type == NeedsCards.ITEM
                                    ? Collections.singletonList(c.item)
                                    : Collections.emptyList();
            for (JSONObject unit : members) {
                if (!a.picked.contains(text(unit, "uid"))) continue;
                selected.add(unit);
                if (!"decision".equals(NeedsCards.kind(unit))) reviews.add(unit);
            }
        }
        if (!a.session.isReadOnly() && !selected.isEmpty()) {
            bar = a.strip();
            if (!reviews.isEmpty()) {
                for (boolean accept : new boolean[] {true, false}) {
                    a.button(
                            bar,
                            accept ? R.string.needs_accept : R.string.needs_send_back,
                            () ->
                                    ReviewUi.deliveryDecide(
                                            a,
                                            a.getString(R.string.rs_selected, reviews.size()),
                                            reviews,
                                            accept,
                                            () -> {
                                                a.picked.clear();
                                                a.reload();
                                            }));
                }
            }
            a.button(bar, R.string.needs_comment, () -> comment(a, selected));
        }
        JSONArray filtered = new JSONArray();
        for (NeedsCards.Card c : cards) {
            if (c.type == NeedsCards.DELIVERY) {
                for (JSONObject member : c.members) filtered.put(member);
            } else filtered.put(c.item);
        }
        new NeedsList(a, a.content, filtered, card -> {
            LinearLayout entry = Ui.column(a);
            if (!a.session.isReadOnly() && card.type != NeedsCards.REVIEW_GROUP) {
                List<JSONObject> units =
                        card.type == NeedsCards.DELIVERY
                                ? card.members
                                : Collections.singletonList(card.item);
                CheckBox select = new CheckBox(a);
                select.setText(a.getString(R.string.rs_select_items, units.size()));
                boolean allPicked = true;
                for (JSONObject u : units) {
                    if (!a.picked.contains(text(u, "uid"))) {
                        allPicked = false;
                        break;
                    }
                }
                select.setChecked(allPicked);
                select.setOnCheckedChangeListener(
                        (b, on) -> {
                            for (JSONObject u : units) {
                                if (on) a.picked.add(text(u, "uid"));
                                else a.picked.remove(text(u, "uid"));
                            }
                            a.paint();
                        });
                entry.addView(select);
            }
            entry.addView(NeedsSection.card(a, card, a::reload));
            return entry;
        }, null);
    }

    private static void comment(ResearchActivity a, List<JSONObject> selected) {
        EditText draft = Ui.multiline(a, a.getString(R.string.needs_comment));
        AlertDialog dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(R.string.needs_comment)
                        .setView(draft)
                        .setNegativeButton(android.R.string.cancel, null)
                        .setPositiveButton(R.string.send, null)
                        .create();
        dialog.setOnShowListener(
                ignored ->
                        dialog.getButton(-1)
                                .setOnClickListener(
                                        v -> {
                                            String body = draft.getText().toString().trim();
                                            if (body.isEmpty()) {
                                                draft.setError(a.getString(R.string.required));
                                                return;
                                            }
                                            dialog.getButton(-1).setEnabled(false);
                                            List<String> remaining = new ArrayList<>();
                                            for (JSONObject unit : selected)
                                                if (a.picked.contains(text(unit, "uid")))
                                                    remaining.add(text(unit, "uid"));
                                            Async.run(
                                                    a,
                                                    () -> {
                                                        for (String uid : remaining) {
                                                            a.api.post(
                                                                    "/api/units/"
                                                                            + ArkClient.enc(uid)
                                                                            + "/comments",
                                                                    new JSONObject()
                                                                            .put("body", body)
                                                                            .put(
                                                                                    "kind",
                                                                                    "comment"));
                                                            a.runOnUiThread(
                                                                    () -> a.picked.remove(uid));
                                                        }
                                                        return true;
                                                    },
                                                    done -> {
                                                        dialog.dismiss();
                                                        a.reload();
                                                    },
                                                    Async.enableOnFail(dialog.getButton(-1), a));
                                        }));
        dialog.show();
    }

    private static void history(ResearchActivity a) {
        List<JSONObject> list = ReviewHistoryModel.mergeResearchHistoryRows(
                a.data.optJSONArray("items"), a.notices);
        LinearLayout filter = a.strip();
        String[] kinds = {"", "review", "decision", "reply", "assigned"};
        int[] labels = {
            R.string.home_filter_all,
            R.string.review_title,
            R.string.needs_kind_decision,
            R.string.home_replies,
            R.string.notify_kind_assigned
        };
        int[] icons = {
            R.drawable.ic_web_inbox,
            R.drawable.ic_pulse_check,
            R.drawable.ic_web_decision,
            R.drawable.ic_web_message,
            R.drawable.ic_web_user
        };
        Map<String, Integer> historyCounts = new HashMap<>();
        int historyTotal = 0;
        for (JSONObject u : list) {
            if (!matches(u, a.query)) continue;
            historyTotal++;
            String k = kind(u);
            historyCounts.put(k, historyCounts.getOrDefault(k, 0) + 1);
        }
        List<com.masteryip.arkstudio.model.NeedsToolbarLayout.KindTab> historyTabs = new ArrayList<>();
        for (int i = 0; i < kinds.length; i++) {
            int count = kinds[i].isEmpty() ? historyTotal : historyCounts.getOrDefault(kinds[i], 0);
            historyTabs.add(new com.masteryip.arkstudio.model.NeedsToolbarLayout.KindTab(
                    a.getString(labels[i]), count, kinds[i].equals(a.historyKind)));
        }
        int widthDp = com.masteryip.arkstudio.model.NeedsToolbarLayout.availableListWidthDp(
                a.getResources().getConfiguration().screenWidthDp, false);
        com.masteryip.arkstudio.model.NeedsToolbarLayout.KindDisplayMode mode =
                com.masteryip.arkstudio.model.NeedsToolbarLayout.kindDisplayMode(widthDp, historyTabs);
        for (int i = 0; i < kinds.length; i++) {
            String kind = kinds[i];
            boolean selected = kind.equals(a.historyKind);
            int count = kinds[i].isEmpty() ? historyTotal : historyCounts.getOrDefault(kinds[i], 0);
            String label = a.getString(labels[i]);
            boolean showLabel = mode == com.masteryip.arkstudio.model.NeedsToolbarLayout.KindDisplayMode.FULL
                    || (mode == com.masteryip.arkstudio.model.NeedsToolbarLayout.KindDisplayMode.ACTIVE_LABEL_ONLY && selected);
            String visible = showLabel ? (label + " " + count) : String.valueOf(count);
            Ui.IconButton btn = Ui.iconButton(a, icons[i], visible, label + " · " + count, false, selected);
            btn.setOnClickListener(v -> {
                a.historyKind = kind;
                a.resetScroll();
                a.paint();
            });
            filter.addView(btn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 2, 4, 2));
        }
        List<JSONObject> filtered = new ArrayList<>();
        for (JSONObject u : list) {
            if (matches(u, a.query) && (a.historyKind.isEmpty() || a.historyKind.equals(kind(u)))) filtered.add(u);
        }
        list = filtered;
        a.clamp(list.size());
        for (int i = a.offset; i < Math.min(list.size(), a.offset + ResearchActivity.PAGE); i++) {
            JSONObject item = list.get(i);
            boolean isGroup = "review_group".equals(text(item, "sub"));
            String state = text(item, "state");
            if (state.isEmpty())
                for (String value :
                        new String[] {"decided", "dismissed", "accepted", "sent-back"}) {
                    if (hasTag(item, "needs:" + value)) {
                        state = value;
                        break;
                    }
                }
            String stateLabel = "partial".equals(state)
                    ? a.getString(R.string.simple_history_outcome_partial)
                    : ("accepted".equals(state) && "approval".equals(text(item, "review_kind"))
                            ? a.getString(R.string.simple_history_outcome_approved)
                            : ReviewUi.outcome(a, state));
            LinearLayout row = Ui.card(a);
            row.addView(Ui.label(a, text(item, "title"), 16, Ui.text(a), true));
            List<ReviewHistoryModel.MemberInfo> members = isGroup
                    ? ReviewHistoryModel.parseMembers(item.optJSONArray("members"))
                    : Collections.emptyList();
            String prefix = isGroup
                    ? a.getString(R.string.simple_history_kind_review_group) + "  ·  " + text(item, "uid")
                            + (members.isEmpty() ? "" : "  ·  " + a.getString(R.string.simple_history_group_members_count, members.size()))
                    : text(item, "uid");
            row.addView(
                    Ui.small(
                            a,
                            prefix
                                    + "  ·  "
                                    + stateLabel
                                    + "  ·  "
                                    + Fmt.ago(a, timestamp(item))));
            if (!text(item, "who_label").isEmpty())
                row.addView(Ui.small(a, text(item, "who_label")));
            if (!text(item, "body").isEmpty()) row.addView(Ui.body(a, text(item, "body")));
            if (isGroup && !members.isEmpty()) {
                HorizontalStripScrollView strip = new HorizontalStripScrollView(a);
                LinearLayout memberRow = Ui.row(a);
                for (ReviewHistoryModel.MemberInfo m : members) {
                    String mark = "sent-back".equals(m.outcome) ? " ↩" : ("accepted".equals(m.outcome) ? " ✓" : "");
                    TextView chip = Ui.oneLine(Ui.small(a, m.uid + mark));
                    chip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
                    chip.setPadding(Ui.dp(a, 8), Ui.dp(a, 3), Ui.dp(a, 8), Ui.dp(a, 3));
                    Ui.clickable(chip, Async.startClick(a, NodeActivity.intent(a, m.uid)));
                    memberRow.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 4, 6, 0));
                }
                strip.addView(memberRow);
                row.addView(strip, Ui.lp(Ui.MATCH, Ui.WRAP));
                String primaryUid = members.get(0).uid;
                if (!primaryUid.isEmpty()) {
                    Ui.clickable(row, Async.startClick(a, NodeActivity.intent(a, primaryUid)));
                }
            } else {
                String uid = text(item, "uid");
                if (!uid.isEmpty()) {
                    long cid = "reply".equals(kind(item)) ? com.masteryip.arkstudio.model.SimpleCommentModel.extractCommentId(item, "") : -1L;
                    Ui.clickable(row, Async.startClick(a, cid > 0 ? NodeActivity.intentForComment(a, uid, cid) : NodeActivity.intent(a, uid)));
                    NodeMenu.attach(a, row, item);
                }
            }
            a.content.addView(row);
        }
        a.paging(list.size(), false);
    }

    private static String timestamp(JSONObject item) {
        if (!text(item, "outcome_at").isEmpty()) return text(item, "outcome_at");
        if (!text(item, "action_at").isEmpty()) return text(item, "action_at");
        if (!text(item, "kind").isEmpty()) {
            return SimpleFeedModel.resolveHistoryNoticeTimestamp(
                    text(item, "state"), text(item, "at"), text(item, "since"), text(item, "updated_at"));
        }
        for (String key : new String[] {"at", "since", "updated_at"})
            if (!text(item, key).isEmpty()) return text(item, key);
        return "";
    }

    private static String kind(JSONObject row) {
        String kind = text(row, "kind");
        if (!kind.isEmpty()) return "mention".equals(kind) ? "reply" : kind;
        return "decision".equals(text(row, "type")) ? "decision" : "review";
    }
}
