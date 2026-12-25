/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.model.MapViewPrefs;
import com.masteryip.arkstudio.model.ResearchLineScope;
import com.masteryip.arkstudio.model.TaskHandoffModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * Mobile guidance UI for D-0769 Option A:
 * <ul>
 *   <li>Empty-roadmap guidance card with one-tap Agent roadmap generation, view-graph fallback,
 *       and quick research-line / topic subgraph entry chips.</li>
 *   <li>Dismissible >120-node dense full-graph banner with one-tap return to Roadmap or line picker.</li>
 * </ul>
 */
final class MapGuidanceUi {
    private static final int MAX_EMPTY_CHIPS = 8;

    private MapGuidanceUi() {}

    static final class ScopeChip {
        final boolean isLine;
        final String key;
        final String label;
        final int count;

        ScopeChip(boolean isLine, String key, String label, int count) {
            this.isLine = isLine;
            this.key = key;
            this.label = label;
            this.count = count;
        }
    }

    interface EmptyHost {
        String scopeLabel();
        String projectName();
        List<ScopeChip> scopeChips();
        boolean canWrite();
        void onGenerateRoadmap(String title, String prompt);
        void onSwitchToGraph();
        void onOpenScopeSubgraph(ScopeChip chip);
    }

    /** Extracts deduplicated research line names from /api/project/branches payload. */
    static List<String> extractLineNames(JSONObject branchesResp, String fallbackPrefix) {
        Set<String> names = new LinkedHashSet<>();
        if (branchesResp == null) return new ArrayList<>(names);
        String prefix = branchesResp.optString("prefix", fallbackPrefix);
        if (prefix.isEmpty()) prefix = "branch";
        String tagPrefix = prefix + ":";
        if (branchesResp.optJSONArray("items") != null) {
            for (ResearchModel.Row row : ResearchModel.compactLineTree(branchesResp, false)) {
                String key = safe(row.key);
                if (key.isEmpty()) continue;
                String name = key.startsWith(tagPrefix) ? key.substring(tagPrefix.length()) : key;
                if (!name.isEmpty()) names.add(name);
            }
        }
        if (names.isEmpty()) {
            JSONArray alt = branchesResp.optJSONArray("branches");
            for (int i = 0; alt != null && i < alt.length(); i++) {
                JSONObject obj = alt.optJSONObject(i);
                String name;
                if (obj != null) {
                    name = safe(obj.optString("name"));
                    if (name.isEmpty()) {
                        String tag = safe(obj.optString("tag"));
                        name = tag.startsWith(tagPrefix) ? tag.substring(tagPrefix.length()) : tag;
                    }
                } else {
                    String raw = safe(alt.optString(i));
                    name = raw.startsWith(tagPrefix) ? raw.substring(tagPrefix.length()) : raw;
                }
                if (!name.isEmpty()) names.add(name);
            }
        }
        return new ArrayList<>(names);
    }

    /** Collects up to 8 research-line and topic subgraph shortcuts excluding the active scope. */
    static List<ScopeChip> collectScopeChips(
            JSONObject branches, JSONArray topics, String linePrefix,
            String activeTopicRef, String activeLine) {
        List<ScopeChip> out = new ArrayList<>();
        String prefix = ResearchLineScope.effectivePrefix(branches, linePrefix);
        String curLine = ResearchLineScope.normalizeLine(activeLine, prefix);
        String curTopic = activeTopicRef == null ? "" : activeTopicRef.trim();
        Set<String> seenLines = new LinkedHashSet<>();

        if (branches != null && branches.optJSONArray("items") != null) {
            for (ResearchModel.Row row : ResearchModel.compactLineTree(branches, false)) {
                if (out.size() >= MAX_EMPTY_CHIPS) break;
                String rawKey = row.key == null ? "" : row.key.trim();
                String normalized = ResearchLineScope.normalizeLine(rawKey, prefix);
                if (normalized.isEmpty() || normalized.equals(curLine) || !seenLines.add(normalized)) continue;
                int count = ResearchModel.lineMemberCount(row, branches);
                out.add(new ScopeChip(true, normalized, MapViewPrefs.formatLineLabel(normalized), count));
            }
        }
        if (topics != null) {
            for (int i = 0; i < topics.length() && out.size() < MAX_EMPTY_CHIPS; i++) {
                JSONObject item = topics.optJSONObject(i);
                if (item == null || item.optBoolean("virtual", false)) continue;
                String uid = item.optString("uid", "").trim();
                if (uid.isEmpty() || uid.equals(curTopic)) continue;
                String title = item.optString("title", "").trim();
                int count = item.optInt("member_count", 0);
                out.add(new ScopeChip(false, uid, title.isEmpty() ? uid : title, count));
            }
        }
        return out;
    }

    /** Builds the upgraded empty-roadmap guidance card for RoadmapPanel. */
    static View buildEmptyRoadmapCard(
            BaseActivity owner, String scope, EmptyHost host, Runnable onRefresh) {
        ScrollView scroll = new ScrollView(owner);
        scroll.setFillViewport(true);

        LinearLayout outer = Ui.column(owner);
        outer.setGravity(Gravity.CENTER_HORIZONTAL);
        outer.setPadding(Ui.dp(owner, 18), Ui.dp(owner, 26), Ui.dp(owner, 18), Ui.dp(owner, 26));

        LinearLayout card = Ui.column(owner);
        card.setGravity(Gravity.CENTER_HORIZONTAL);
        card.setBackground(Ui.rounded(Ui.cardColor(owner), Ui.border(owner), owner, 16));
        card.setPadding(Ui.dp(owner, 20), Ui.dp(owner, 22), Ui.dp(owner, 20), Ui.dp(owner, 20));

        ImageView icon = new ImageView(owner);
        icon.setImageResource(R.drawable.ic_web_route);
        icon.setColorFilter(ZhihuReviewCardView.zhihuBlue(owner));
        card.addView(icon, Ui.margins(owner, Ui.dp(owner, 34), Ui.dp(owner, 34), 0, 0, 0, 12));

        boolean scoped = scope != null && !scope.trim().isEmpty();
        String scopeLabel = host == null ? "" : safe(host.scopeLabel());
        String title = scoped
                ? (scopeLabel.isEmpty() ? owner.getString(R.string.roadmap_empty_scoped)
                        : scopeLabel + " · " + owner.getString(R.string.roadmap_empty_scoped))
                : owner.getString(R.string.roadmap_empty);
        TextView titleTv = Ui.label(owner, title, 16f, Ui.text(owner), true);
        titleTv.setGravity(Gravity.CENTER);
        card.addView(titleTv, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        TextView descTv = Ui.body(owner, owner.getString(
                scoped ? R.string.roadmap_empty_scoped_help : R.string.roadmap_empty_help));
        descTv.setTextColor(Ui.muted(owner));
        descTv.setGravity(Gravity.CENTER);
        card.addView(descTv, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 16));

        boolean canWrite = host != null && host.canWrite();
        if (canWrite) {
            String proj = safe(host.projectName());
            if (proj.isEmpty() && owner.session != null) proj = safe(owner.session.projectName);
            String scopeClause = scoped ? (" [" + (scopeLabel.isEmpty() ? scope : scopeLabel) + "]") : "";
            String prompt = owner.getString(R.string.roadmap_generate_prompt, proj, scopeClause);
            String sessionTitle = owner.getString(R.string.roadmap_empty_generate);
            TextView genBtn = pillButton(owner, owner.getString(R.string.roadmap_empty_generate),
                    Ui.color(owner, R.color.ark_on_accent), ZhihuReviewCardView.zhihuBlue(owner), true);
            Ui.clickable(genBtn, v -> host.onGenerateRoadmap(sessionTitle, prompt));
            card.addView(genBtn, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        }

        LinearLayout secondaryRow = Ui.row(owner);
        secondaryRow.setGravity(Gravity.CENTER);
        if (host != null) {
            TextView graphBtn = pillButton(owner, owner.getString(R.string.graph_map),
                    ZhihuReviewCardView.zhihuBlue(owner), ZhihuReviewCardView.zhihuBlueSoft(owner), !canWrite);
            Ui.clickable(graphBtn, v -> host.onSwitchToGraph());
            secondaryRow.addView(graphBtn, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        TextView refreshBtn = pillButton(owner, owner.getString(R.string.refresh),
                Ui.muted(owner), ZhihuReviewCardView.zhihuPillBg(owner), false);
        Ui.clickable(refreshBtn, v -> { if (onRefresh != null) onRefresh.run(); });
        secondaryRow.addView(refreshBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(secondaryRow, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        List<ScopeChip> chips = host == null ? null : host.scopeChips();
        if (chips != null && !chips.isEmpty()) {
            card.addView(Ui.divider(owner), Ui.margins(owner, Ui.MATCH, Ui.hairline(owner), 0, 14, 0, 12));
            TextView label = Ui.small(owner, owner.getString(R.string.roadmap_empty_chips_label));
            label.setGravity(Gravity.CENTER);
            card.addView(label, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

            LinearLayout chipCol = Ui.column(owner);
            for (ScopeChip chip : chips) {
                LinearLayout row = Ui.row(owner);
                row.setGravity(Gravity.CENTER_VERTICAL);
                row.setPadding(Ui.dp(owner, 12), Ui.dp(owner, 8), Ui.dp(owner, 12), Ui.dp(owner, 8));
                row.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(owner), 0, owner, 10));
                ImageView ic = new ImageView(owner);
                ic.setImageResource(chip.isLine ? R.drawable.ic_web_branch : R.drawable.ic_web_layers);
                ic.setColorFilter(ZhihuReviewCardView.zhihuBlue(owner));
                row.addView(ic, Ui.margins(owner, Ui.dp(owner, 15), Ui.dp(owner, 15), 0, 0, 8, 0));
                row.addView(Ui.oneLine(Ui.mediumLabel(owner, chip.label, 13f, Ui.text(owner))),
                        Ui.lp(0, Ui.WRAP, 1f));
                if (chip.count > 0) {
                    row.addView(Ui.small(owner, String.valueOf(chip.count)),
                            Ui.margins(owner, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
                }
                Ui.clickable(row, v -> host.onOpenScopeSubgraph(chip));
                chipCol.addView(row, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
            }
            card.addView(chipCol, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        outer.addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));
        scroll.addView(outer);
        return scroll;
    }

    /** Updates the dismissible >120-node guidance banner slot above SimpleMapPage's graphStage. */
    static void syncDenseBanner(
            BaseActivity owner,
            FrameLayout slot,
            boolean sharedGraphMode,
            int nodeCount,
            String activeTopicRef,
            String activeLine,
            boolean hasFilters,
            Runnable onSwitchRoadmap,
            Runnable onPickScope) {
        if (slot == null) return;
        boolean dismissed = MapViewPrefs.isDenseBannerDismissed(owner, owner.session);
        boolean show = MapViewPrefs.shouldShowDenseBanner(
                sharedGraphMode, nodeCount, activeTopicRef, activeLine, hasFilters, dismissed);
        if (!show) {
            slot.setVisibility(View.GONE);
            return;
        }
        if (slot.getChildCount() > 0) {
            TextView existingCopy = slot.findViewWithTag("dense_copy");
            if (existingCopy != null) {
                existingCopy.setText(owner.getString(R.string.map_dense_banner_body, nodeCount));
                slot.setVisibility(View.VISIBLE);
                return;
            }
            while (slot.getChildCount() > 0) slot.removeViewAt(slot.getChildCount() - 1);
        }
        LinearLayout banner = Ui.column(owner);
        banner.setBackgroundColor(ZhihuReviewCardView.zhihuBlueSoft(owner));
        banner.setPadding(Ui.dp(owner, 12), Ui.dp(owner, 9), Ui.dp(owner, 12), Ui.dp(owner, 9));

        TextView copy = Ui.label(owner, owner.getString(R.string.map_dense_banner_body, nodeCount),
                12f, ZhihuReviewCardView.zhihuTitle(owner), false);
        copy.setTag("dense_copy");
        copy.setLineSpacing(0f, 1.25f);
        banner.addView(copy, Ui.margins(owner, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        LinearLayout actions = Ui.row(owner);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        TextView toRoadmap = compactChip(owner, owner.getString(R.string.simple_map_mode_roadmap),
                Ui.color(owner, R.color.ark_on_accent), ZhihuReviewCardView.zhihuBlue(owner), true);
        Ui.clickable(toRoadmap, v -> { if (onSwitchRoadmap != null) onSwitchRoadmap.run(); });
        actions.addView(toRoadmap, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        TextView pickScope = compactChip(owner, owner.getString(R.string.map_dense_pick_scope),
                ZhihuReviewCardView.zhihuBlue(owner), Ui.cardColor(owner), false);
        Ui.clickable(pickScope, v -> { if (onPickScope != null) onPickScope.run(); });
        actions.addView(pickScope, Ui.margins(owner, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        TextView dismissBtn = compactChip(owner, owner.getString(R.string.map_dense_dismiss),
                Ui.muted(owner), Ui.cardColor(owner), false);
        Ui.clickable(dismissBtn, v -> {
            MapViewPrefs.dismissDenseBanner(owner, owner.session);
            slot.setVisibility(View.GONE);
        });
        actions.addView(dismissBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        banner.addView(actions, Ui.lp(Ui.MATCH, Ui.WRAP));

        slot.addView(banner, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        slot.setVisibility(View.VISIBLE);
    }

    /** Creates an EmptyHost backed by lambdas so host pages stay compact. */
    static EmptyHost host(
            BaseActivity owner,
            java.util.function.Supplier<String> scopeLabel,
            java.util.function.Supplier<List<ScopeChip>> chips,
            Runnable onGraph,
            java.util.function.Consumer<ScopeChip> onChip) {
        return new EmptyHost() {
            @Override public String scopeLabel() { return scopeLabel.get(); }
            @Override public String projectName() { return owner.session == null ? "" : safe(owner.session.projectName); }
            @Override public List<ScopeChip> scopeChips() { return chips.get(); }
            @Override public boolean canWrite() { return owner.session != null && !owner.session.isReadOnly(); }
            @Override public void onGenerateRoadmap(String title, String prompt) { launchRoadmapGeneration(owner, title, prompt); }
            @Override public void onSwitchToGraph() { if (onGraph != null) onGraph.run(); }
            @Override public void onOpenScopeSubgraph(ScopeChip chip) { if (onChip != null) onChip.accept(chip); }
        };
    }

    /** Fetches topics + branches lazily when opening directly into Roadmap mode. */
    static void loadScopeMetaAsync(BaseActivity a, java.util.function.BiConsumer<JSONObject, JSONObject> onLoaded) {
        if (a == null || a.api == null) return;
        Async.run(a, () -> {
            JSONObject t = new JSONObject();
            JSONObject b = new JSONObject();
            try { t = a.api.get("/api/topics"); } catch (Exception ignored) {}
            try { b = a.api.get("/api/project/branches"); } catch (Exception ignored) {}
            return new JSONObject[]{t, b};
        }, res -> {
            if (res != null && onLoaded != null) onLoaded.accept(res[0], res[1]);
        }, err -> {});
    }

    /** Starts an Agent session to generate/update the roadmap, falling back to SessionLaunch if needed. */
    static void launchRoadmapGeneration(BaseActivity a, String title, String prompt) {
        if (a == null || a.session == null || a.session.isReadOnly() || a.api == null) return;
        Async.run(a, () -> {
            String provider = "";
            String model = "";
            String accessMode = "";
            try {
                JSONObject handoff = a.api.getFresh(TaskHandoffModel.buildQueryPath("", null, "", "", false));
                TaskHandoffModel.HandoffQuery parsed = TaskHandoffModel.parseResponse(handoff);
                if (parsed.defaultLaunch.canLaunch && !parsed.defaultLaunch.provider.isEmpty()) {
                    provider = parsed.defaultLaunch.provider;
                    model = parsed.defaultLaunch.model;
                    accessMode = parsed.defaultLaunch.accessMode;
                }
            } catch (Exception ignored) {}
            if (provider.isEmpty()) {
                try {
                    JSONObject presets = a.api.getFresh("/api/agent-sessions/presets");
                    JSONArray list = presets.optJSONArray("presets");
                    if (list != null) {
                        for (int i = 0; i < list.length(); i++) {
                            JSONObject p = list.optJSONObject(i);
                            if (p != null && p.optBoolean("available", false)) {
                                provider = p.optString("id", "").trim();
                                if (!provider.isEmpty()) break;
                            }
                        }
                    }
                } catch (Exception ignored) {}
            }
            if (provider.isEmpty()) return null;
            JSONObject body = new JSONObject()
                    .put("platform", provider)
                    .put("title", title)
                    .put("prompt", prompt);
            if (!model.isEmpty()) body.put("model", model);
            if (!accessMode.isEmpty()) body.put("access_mode", accessMode);
            return a.api.post("/api/agent-sessions", body);
        }, res -> {
            JSONObject sess = res == null ? null : res.optJSONObject("session");
            if (sess != null && !sess.optString("id").isEmpty()) {
                a.toast(a.getString(R.string.sl_launching));
                new SessionDialogs(a).open(sess);
            } else {
                new SessionDialogs(a).launch();
            }
        }, err -> {
            if (err.isSignedOut()) a.signedOut();
            else new SessionDialogs(a).launch();
        });
    }

    private static TextView pillButton(BaseActivity owner, String text, int fg, int bg, boolean bold) {
        TextView btn = Ui.label(owner, text, 13.5f, fg, bold);
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(owner, 16), Ui.dp(owner, 10), Ui.dp(owner, 16), Ui.dp(owner, 10));
        btn.setBackground(Ui.rounded(bg, 0, owner, 999));
        return btn;
    }

    private static TextView compactChip(BaseActivity owner, String text, int fg, int bg, boolean bold) {
        TextView btn = Ui.oneLine(Ui.label(owner, text, 11.5f, fg, bold));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(owner, 10), Ui.dp(owner, 5), Ui.dp(owner, 10), Ui.dp(owner, 5));
        btn.setBackground(Ui.rounded(bg, 0, owner, 999));
        return btn;
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
