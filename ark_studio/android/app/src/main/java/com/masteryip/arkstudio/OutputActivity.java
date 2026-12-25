/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.OutputCatalog.*;
import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.time.LocalDate;
import java.util.*;

/** Production reports and distribution planning, scoped to the active project. */
public final class OutputActivity extends BaseActivity {
    private boolean distribution;
    private String query = "", filter = "", section = "channels";
    private int page, generation;
    private boolean filterOpen;
    private static final int PAGE = 30;
    private List<JSONObject> units = Collections.emptyList();

    public static Intent intent(Context c, String route) {
        return new Intent(c, OutputActivity.class).putExtra("route", route);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        String route = getIntent().getStringExtra("route");
        distribution = route != null && (route.contains("distribut") || route.contains("outreach"));
        if (state != null) {
            filterOpen = state.getBoolean("filterOpen");
            query = state.getString("q", "");
            filter = state.getString("filter", "");
            section = state.getString("section", section);
            page = state.getInt("page");
            distribution = state.getBoolean("distribution");
        }
        buildWorkspaceFrame(getString(distribution ? R.string.oe_distribution : R.string.oe_assets), null);
    }

    @Override
    protected String workspaceWebRoute() {
        return distribution ? "#/distribution" : com.masteryip.arkstudio.model.WebRoutes.OUTPUT;
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putBoolean("filterOpen", filterOpen);
        state.putString("q", query);
        state.putString("filter", filter);
        state.putString("section", section);
        state.putInt("page", page);
        state.putBoolean("distribution", distribution);
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (ready()) reload();
    }

    @Override
    protected void reload() {
        int request = ++generation;
        String types = distribution ? "&types=outreach,milestone" : "";
        Async.run(
                this,
                () -> {
                    List<JSONObject> result = new ArrayList<>();
                    int offset = 0;
                    while (true) {
                        JSONObject batch =
                                api.get(
                                        "/api/units?facets=0&sort=updated&limit=200&offset="
                                                + offset
                                                + types);
                        List<JSONObject> next = rows(batch.optJSONArray("items"));
                        result.addAll(next);
                        offset += next.size();
                        if (next.isEmpty() || offset >= batch.optInt("total", offset)) break;
                    }
                    return result;
                },
                result -> {
                    if (request == generation) {
                        units = result;
                        doneRefreshing();
                        paint();
                    }
                },
                e -> {
                    if (request == generation) showError(e);
                });
    }

    private Button action(LinearLayout row, String label, boolean active, Runnable click) {
        Button b = Ui.segment(this, label, active);
        b.setSelected(active);
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(click));
        row.addView(b);
        return b;
    }

    private LinearLayout strip() {
        HorizontalScrollView h = new HorizontalScrollView(this);
        h.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        h.addView(row);
        content.addView(h);
        return row;
    }

    private void paint() {
        content.removeAllViews();
        titleView.setText(distribution ? R.string.oe_distribution : R.string.oe_assets);
        LinearLayout nav = Ui.row(this);
        content.addView(nav);
        for (boolean target : new boolean[] {false, true})
            action(
                    nav,
                    getString(target ? R.string.oe_distribution : R.string.oe_assets),
                    distribution == target,
                    () -> {
                        if (target == distribution) return;
                        distribution = target;
                        page = 0;
                        filter = "";
                        query = "";
                        content.removeAllViews();
                        reload();
                    }).setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
        LinearLayout actions = strip();
        if (!session.isReadOnly())
            action(
                    actions,
                    getString(distribution ? R.string.oe_new_outreach : R.string.oe_new_production),
                    false,
                    () ->
                            WorkspaceForms.create(
                                    this, distribution ? "outreach" : "production", Links.reloadRun(this)));
        action(actions, getString(R.string.ri_checks), false, () -> ResearchIdeas.checks(this));
        action(actions, getString(R.string.oe_filter), filterOpen, () -> { filterOpen = !filterOpen; paint(); });
        if (filterOpen) search();
        if (distribution) distribution();
        else assets();
    }

    private void search() {
        LinearLayout searchRow = Ui.row(this);
        EditText search = Ui.input(this, getString(R.string.node_search), 1);
        search.setSingleLine();
        search.setText(query);
        searchRow.addView(search, Ui.lp(0, Ui.WRAP, 1));
        Runnable find =
                () -> {
                    query = search.getText().toString().trim();
                    page = 0;
                    paint();
                };
        action(searchRow, getString(R.string.simple_search_btn), false, find);
        search.setOnEditorActionListener(
                (v, id, e) -> {
                    find.run();
                    return true;
                });
        content.addView(searchRow);
    }

    private LinearLayout panel(int title, String count) {
        LinearLayout panel = Ui.card(this);
        LinearLayout head = Ui.row(this);
        TextView caption = Ui.label(this, getString(title).toUpperCase(Locale.getDefault()), 11, Ui.muted(this), true);
        caption.setLetterSpacing(0.07f);
        head.addView(caption, Ui.lp(0, Ui.WRAP, 1));
        if (!count.isEmpty()) head.addView(Ui.small(this, count));
        panel.addView(head, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        content.addView(panel);
        return panel;
    }

    private void assets() {
        SortedSet<String> roles = new TreeSet<>(),
                colors = new TreeSet<>(),
                fonts = new TreeSet<>();
        Map<String, Integer> versions = new LinkedHashMap<>();
        List<JSONObject> list = new ArrayList<>();
        for (JSONObject u : units) {
            String type = text(u, "type"), role = tag(u, "role", type);
            JSONArray tags = u.optJSONArray("tags");
            for (int i = 0; tags != null && i < tags.length(); i++) {
                String value = tags.optString(i);
                if (value.startsWith("color:")) colors.add(value.substring(6));
                if (value.startsWith("font:")) fonts.add(value.substring(5));
            }
            if ("production".equals(type))
                versions.merge(tag(u, "role", "general"), 1, Integer::sum);
            if (!"production".equals(type) && !"artifact".equals(type)) continue;
            roles.add(role);
            if (matches(u, query) && (filter.isEmpty() || filter.equals(role))) list.add(u);
        }
        LinearLayout palette = panel(R.string.oe_palette, String.valueOf(colors.size()));
        if (colors.isEmpty()) palette.addView(Ui.small(this, getString(R.string.oe_no_palette)));
        for (String color : colors) {
            TextView chip = Ui.chip(this, color, Ui.text(this), Ui.cardColor(this));
            try {
                int swatch = android.graphics.Color.parseColor(color);
                chip.setBackground(Ui.rounded(swatch, Ui.border(this), this, 8));
                chip.setTextColor(android.graphics.Color.luminance(swatch) > .44 ?
                        android.graphics.Color.BLACK : android.graphics.Color.WHITE);
            } catch (IllegalArgumentException ignored) { /* Preserve named and custom CSS colors. */ }
            palette.addView(chip);
        }
        LinearLayout typePanel = panel(R.string.oe_type, "");
        if (fonts.isEmpty()) typePanel.addView(Ui.small(this, getString(R.string.in_none)));
        for (String font : fonts) {
            TextView sample = Ui.body(this, "Aa   " + font.replace('-', ' '));
            sample.setTypeface(android.graphics.Typeface.create(font.replace('-', ' '), android.graphics.Typeface.NORMAL));
            typePanel.addView(sample);
        }
        LinearLayout versionPanel = panel(R.string.oe_versions, "");
        for (Map.Entry<String, Integer> v : versions.entrySet())
            versionPanel.addView(Ui.body(this, v.getKey() + "  ·  " + v.getValue()));
        LinearLayout assetPanel = panel(R.string.oe_assets, String.valueOf(list.size()));
        if (filterOpen) {
            LinearLayout chips = Ui.row(this);
            HorizontalScrollView scroller = new HorizontalScrollView(this);
            scroller.setHorizontalScrollBarEnabled(false);
            scroller.addView(chips);
            assetPanel.addView(scroller);
            action(
                    chips,
                    getString(R.string.graph_all),
                    filter.isEmpty(),
                    () -> {
                        filter = "";
                        page = 0;
                        paint();
                    });
            for (String role : roles)
                action(
                        chips,
                        Labels.of(this, role),
                        role.equals(filter),
                        () -> {
                            filter = role;
                            page = 0;
                            paint();
                        });
        }
        List<JSONObject> shown = slice(list);
        int widthDp = getResources().getConfiguration().screenWidthDp;
        int columns = widthDp <= 760 ? 1 : 2;
        int thumbnailHeight = Ui.dp(this, Math.round((widthDp - 64f) / columns * 0.625f));
        for (int i = 0; i < shown.size(); i += columns) {
            LinearLayout grid = Ui.row(this);
            assetPanel.addView(grid);
            for (int j = 0; j < columns; j++) {
                if (i + j >= shown.size()) {
                    grid.addView(new android.view.View(this), Ui.lp(0, 1, 1));
                    continue;
                }
                JSONObject item = shown.get(i + j);
                LinearLayout card = Ui.card(this);
                LinearLayout.LayoutParams size = Ui.margins(this, 0, Ui.WRAP, j == 0 ? 0 : 4,
                        4, j + 1 == columns ? 0 : 4, 4);
                size.weight = 1;
                grid.addView(card, size);
                JSONObject thumb = null;
                for (JSONObject media : rows(item.optJSONArray("media")))
                    if (media.optBoolean("is_image") || text(media, "kind").equals("image")) {
                        thumb = media;
                        break;
                    }
                if (thumb != null) {
                    ImageView image = new ImageView(this);
                    image.setContentDescription(text(item, "title"));
                    image.setScaleType(ImageView.ScaleType.FIT_CENTER);
                    card.addView(image, Ui.lp(Ui.MATCH, thumbnailHeight));
                    Images.load(this, api, session, ReviewUi.mediaUrl(this, thumb), 400, image);
                } else {
                    TextView placeholder = Ui.label(this, Labels.of(this, text(item, "type")), 13, Ui.muted(this), true);
                    placeholder.setGravity(android.view.Gravity.CENTER);
                    placeholder.setBackground(Ui.rounded(Ui.codeBg(this), 0, this, 7));
                    card.addView(placeholder, Ui.margins(this, Ui.MATCH, thumbnailHeight, 0, 0, 0, 8));
                }
                card.addView(Ui.label(this, text(item, "title"), 16, Ui.text(this), true));
                String itemAgo = com.masteryip.arkstudio.ui.Fmt.updatedAgo(this, item);
                card.addView(
                        Ui.small(
                                this,
                                Labels.of(this, text(item, "status"))
                                        + "  ·  "
                                        + Labels.of(this, tag(item, "role", text(item, "type")))
                                        + (itemAgo.isEmpty() ? "" : ("  ·  " + itemAgo))));
                boolean report = !text(item, "body").isEmpty() || Arrays.asList("artifact", "resource").contains(text(item, "type"));
                if (report) card.addView(Ui.label(this, getString(R.string.oe_report), 12, Ui.accent(this), true),
                        Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
                Ui.clickable(card, v -> {
                    if (report) report(item);
                    else ReviewUi.openUnit(this, text(item, "uid"), text(item, "type"));
                });
                NodeMenu.attach(this, card, item);
            }
        }
        pager(list.size());
        LinearLayout story = panel(R.string.ew_story, "");
        action(story, getString(R.string.ew_see_all), false,
                WorkspaceMenu.openRun(this, "#/research/story"));
        LinearLayout recent = panel(R.string.ew_recent, "");
        int count = 0;
        for (JSONObject row : units) {
            if (!"production".equals(text(row,"type"))) continue;
            TextView label = Ui.body(this, text(row,"title"));
            recent.addView(label);
            String rowAgo = com.masteryip.arkstudio.ui.Fmt.updatedAgo(this, row);
            if (rowAgo.isEmpty()) rowAgo = text(row, "updated_at");
            recent.addView(Ui.small(this, Labels.of(this, text(row, "status"))
                    + (rowAgo.isEmpty() ? "" : ("  ·  " + rowAgo))));
            Ui.clickable(label, ReviewUi.openUnitClick(this,text(row,"uid"),"production"));
            NodeMenu.attach(this, label, row);
            if (++count == 6) break;
        }
        if (count == 0) recent.addView(Ui.small(this, getString(R.string.in_none)));
    }

    private void report(JSONObject item) {
        String uid = text(item, "uid");
        call(
                Async.get(api, "/api/units/" + ArkClient.enc(uid)),
                res -> {
                    JSONObject full = res.optJSONObject("unit") != null ? res.optJSONObject("unit") : res;
                    LinearLayout document = Ui.card(this);
                    ScrollView scroller = new ScrollView(this);
                    scroller.addView(document);
                    document.addView(
                            MarkdownView.render(
                                    this, text(full, "body"), Links.opener(this)));
                    JSONArray media = full.optJSONArray("media");
                    if (media != null && media.length() > 0)
                        document.addView(ReviewUi.thumbStrip(this, media, text(full, "title")));
                    LinearLayout actions = Ui.column(this);
                    document.addView(actions);
                    AlertDialog dialog = new ArkDialogs.Platform(this)
                            .setTitle(text(full, "title"))
                            .setView(scroller)
                            .setNegativeButton(R.string.oe_dismiss, null)
                            .create();
                    boolean localMedia = rows(media).stream().map(m -> text(m, "url"))
                            .anyMatch(url -> !url.isEmpty() && !url.startsWith("https://") && !url.startsWith("http://"));
                    if (localMedia && !session.isReadOnly())
                        action(actions, getString(R.string.oe_open_host), false, () ->
                                call(Async.postKv(api, "/api/open", "unit", uid),
                                        com.masteryip.arkstudio.ui.Async.toastDone(this, R.string.oe_opened_host)));
                    action(actions, getString(R.string.map_open_details), false, () -> {
                        dialog.dismiss();
                        ReviewUi.openUnit(this, uid, text(full, "type"));
                    });
                    action(actions, getString(R.string.web_editor), false, () -> {
                        dialog.dismiss();
                        startActivity(EditorActivity.unit(this, uid));
                    });
                    action(actions, getString(R.string.web_map), false, () -> {
                        dialog.dismiss();
                        startActivity(GraphActivity.local(this, uid));
                    });
                    dialog.show();
                });
    }

    private String channelLabel(String channel) {
        switch (channel) {
            case "x": return "X / Twitter";
            case "wechat": return getString(R.string.ew_wechat);
            case "web": return getString(R.string.web_short);
            case "talk": return getString(R.string.ew_talk);
            case "other": return getString(R.string.notify_ch_other);
            default: return channel;
        }
    }

    private void distribution() {
        LinearLayout chips = Ui.row(this);
        content.addView(chips);
        String[] sections = {"channels", "calendar", "pending"};
        int[] labels = {R.string.oe_channels, R.string.oe_calendar, R.string.oe_pending};
        for (int i = 0; i < sections.length; i++) {
            String next = sections[i];
            Button tab = action(
                    chips,
                    getString(labels[i]),
                    section.equals(next),
                    () -> {
                        section = next;
                        page = 0;
                        paint();
                    });
            tab.setPaddingRelative(Ui.dp(this, 4), 0, Ui.dp(this, 4), 0);
            tab.setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
        }
        List<JSONObject> list = new ArrayList<>();
        for (JSONObject u : units)
            if (matches(u, query)) {
                boolean dated = !text(u, "start_at").isEmpty() || !text(u, "end_at").isEmpty();
                if (section.equals("calendar")
                        ? dated
                        : section.equals("pending")
                                ? pending(u)
                                : text(u, "type").equals("outreach")) list.add(u);
            }
        List<String> standard = Arrays.asList("x", "wechat", "web", "talk", "other");
        Comparator<JSONObject> byChannel =
                Comparator.comparingInt(
                        u -> {
                            int at = standard.indexOf(tag(u, "channel", "other"));
                            return at < 0 ? standard.size() : at;
                        });
        Comparator<JSONObject> byDate =
                Comparator.comparing(
                        u -> {
                            String d = text(u, "start_at");
                            if (d.isEmpty()) d = text(u, "end_at");
                            return d.isEmpty() ? "9999" : d;
                        });
        list.sort(
                section.equals("channels")
                        ? byChannel
                                .thenComparing(u -> tag(u, "channel", "other"))
                                .thenComparing(byDate)
                        : section.equals("calendar")
                                ? Comparator.comparing((JSONObject u) -> text(u, "status")).thenComparing(byDate)
                                : byDate);
        long min = Long.MAX_VALUE, max = Long.MIN_VALUE;
        if (section.equals("calendar")) {
            list.removeIf(u -> day(u, false) == null || day(u, true) == null);
            for (JSONObject u : list) {
                min = Math.min(min, day(u, false));
                max = Math.max(max, Math.max(day(u, true), day(u, false)));
            }
            if (!list.isEmpty())
                content.addView(
                        Ui.small(
                                this,
                                LocalDate.ofEpochDay(min) + "  —  " + LocalDate.ofEpochDay(max)));
        }
        String group = "";
        for (JSONObject item : slice(list)) {
            String key = section.equals("channels") ? channelLabel(tag(item, "channel", "other"))
                    : section.equals("calendar") ? Labels.of(this, text(item, "status")) : "";
            if (!key.equals(group)) {
                group = key;
                content.addView(Ui.heading(this, key));
            }
            LinearLayout card = Ui.card(this);
            card.addView(Ui.label(this, text(item, "title"), 16, Ui.text(this), true));
            String start = text(item, "start_at"), end = text(item, "end_at");
            String dates =
                    start.isEmpty() && end.isEmpty()
                            ? getString(R.string.oe_unscheduled)
                            : start.isEmpty()
                                    ? end
                                    : end.isEmpty() || start.equals(end)
                                            ? start
                                            : start + " — " + end;
            card.addView(Ui.small(this, Labels.of(this, text(item, "status")) + "  ·  " + dates));
            if (section.equals("calendar"))
                card.addView(
                        new ResearchTimeBar(
                                this,
                                min,
                                Math.max(1, max - min + 1),
                                day(item, false),
                                day(item, true),
                                text(item, "status")),
                        Ui.margins(this, Ui.MATCH, Ui.dp(this, 7), 0, 6, 0, 2));
            if (hasTag(item, "risk:external"))
                card.addView(
                        Ui.chip(
                                this,
                                getString(R.string.oe_risk),
                                Ui.warn(this),
                                Ui.warnSoft(this)));
            Ui.clickable(card, ReviewUi.openUnitClick(this, text(item, "uid"), text(item, "type")));
            NodeMenu.attach(this, card, item);
            content.addView(card);
        }
        pager(list.size());
    }

    private List<JSONObject> slice(List<JSONObject> list) {
        page = Math.max(0, Math.min(page, Math.max(0, list.size() - 1) / PAGE));
        return list.subList(page * PAGE, Math.min(list.size(), (page + 1) * PAGE));
    }

    private void pager(int total) {
        if (total == 0) content.addView(Ui.small(this, getString(R.string.node_no_results)));
        if (total <= PAGE) return;
        LinearLayout row = strip();
        action(
                        row,
                        getString(R.string.node_previous),
                        false,
                        () -> {
                            page--;
                            paint();
                            scroll.scrollTo(0, 0);
                        })
                .setEnabled(page > 0);
        action(
                        row,
                        getString(R.string.pdf_next_page),
                        false,
                        () -> {
                            page++;
                            paint();
                            scroll.scrollTo(0, 0);
                        })
                .setEnabled((page + 1) * PAGE < total);
    }
}
