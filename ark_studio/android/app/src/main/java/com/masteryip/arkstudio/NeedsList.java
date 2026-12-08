/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.SharedPreferences;
import android.view.Gravity;
import android.view.View;
import android.widget.*;
import com.masteryip.arkstudio.model.NeedsCards;
import com.masteryip.arkstudio.model.NeedsLines;
import com.masteryip.arkstudio.model.NeedsToolbarLayout;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import org.json.*;
import java.util.*;

/** Shared Home and Research review list, including per-project line preferences. */
final class NeedsList {
    interface Row { View build(NeedsCards.Card card); }
    interface LiveCountsListener {
        void onLiveCounts(List<JSONObject> entries, boolean hasLiveSessions, int total, int unseen);
    }
    private final BaseActivity a;
    private final JSONArray needs;
    private JSONArray items;
    private final java.util.function.IntConsumer countChanged;
    private final LiveCountsListener liveCounts;
    private boolean messagesLoaded;
    private static final String[] KINDS = {"decision","review","assigned","reply","session"};
    private static final int[] LABELS = {R.string.center_decision,R.string.center_review,R.string.center_assigned,R.string.center_reply,R.string.center_session};
    private static final int[] KIND_ICONS = {
            R.drawable.ic_web_decision,
            R.drawable.ic_pulse_check,
            R.drawable.ic_web_user,
            R.drawable.ic_web_message,
            R.drawable.ic_web_play
    };
    private static final String[] FACETS = {"type","kind","assignee","branch"};
    private static final int[] FACET_LABELS = {R.string.center_types,R.string.center_kind,R.string.center_assignee,R.string.center_line};
    private static final int[] FACET_ICONS = {
            R.drawable.ic_web_layers,
            R.drawable.ic_web_filter,
            R.drawable.ic_web_user,
            R.drawable.ic_web_route
    };
    private final Row row;
    private final LinearLayout panel;
    private final SharedPreferences prefs;
    private final String scope;
    private JSONArray metadata;
    private String kind;
    private boolean refreshOnBlur;
    private int branchRequest;
    private int messageRequest;
    private View messageError;
    private final Set<String> expanded = new HashSet<>();

    NeedsList(BaseActivity a, LinearLayout parent, JSONArray items, Row row, java.util.function.IntConsumer countChanged) {
        this(a, parent, items, row, countChanged, null);
    }

    NeedsList(BaseActivity a, LinearLayout parent, JSONArray items, Row row,
              java.util.function.IntConsumer countChanged, LiveCountsListener liveCounts) {
        this.a = a;
        this.items = items == null ? new JSONArray() : items;
        this.needs = this.items;
        this.row = row;
        this.countChanged = countChanged;
        this.liveCounts = liveCounts;
        panel = Ui.column(a);
        parent.addView(panel);
        prefs = a.getSharedPreferences("needs-layout", 0);
        scope = preferenceScope(a);
        kind = prefs.getString(scope + ":kind", "");
        paint();
        refresh(false);
    }

    /** Selects a category filter (mapping HomeCommandStrip pills onto NeedsList kinds) and repaints. */
    void selectKind(String targetKind) {
        String mapped = targetKind == null ? "" : targetKind;
        switch (mapped) {
            case "approval":
            case "acceptance":
                mapped = "review";
                break;
            case "replies":
                mapped = "reply";
                break;
            case "agent":
                mapped = "session";
                break;
            default:
                break;
        }
        kind = mapped;
        prefs.edit().putString(scope + ":kind", kind).apply();
        paint();
    }

    void refresh(boolean fresh) {
        if (!a.session.projectId.isEmpty()) loadMessages(fresh);
        int request = ++branchRequest;
        com.masteryip.arkstudio.api.ArkClient api = a.api;
        Async.run(a, () -> api.get("/api/project/branches"), result -> {
            if (request != branchRequest || !panel.isAttachedToWindow()) return;
            JSONArray next = result.optJSONArray("items");
            if (String.valueOf(metadata).equals(String.valueOf(next))) return;
            metadata = next;
            refreshWhenIdle();
        }, error -> { /* Server tags remain usable while offline. */ });
    }

    private void loadMessages(boolean fresh) {
        String project = a.session.projectId;
        int request = ++messageRequest;
        com.masteryip.arkstudio.api.ArkClient api = a.api;
        Async.run(a, () -> HomeMessages.entries(api, project, needs, fresh), entries -> {
            if (request != messageRequest || !panel.isAttachedToWindow() || !project.equals(a.session.projectId)) return;
            if (messageError != null) { panel.removeView(messageError); messageError = null; }
            boolean wasLoaded = messagesLoaded;
            messagesLoaded = true;
            if (wasLoaded && String.valueOf(items).equals(String.valueOf(entries))) return;
            items = entries;
            refreshWhenIdle();
        }, err -> {
            if (request == messageRequest && panel.isAttachedToWindow() && err.getStatus() != 404) {
                if (messageError != null) panel.removeView(messageError);
                messageError = BaseActivity.stateView(a, err, () -> loadMessages(true));
                panel.addView(messageError);
            }
        });
    }

    private void refreshWhenIdle() {
        View focused = panel.findFocus();
        if (!(focused instanceof EditText)) { paint(); return; }
        if (refreshOnBlur) return;
        refreshOnBlur = true;
        View.OnFocusChangeListener previous = focused.getOnFocusChangeListener();
        focused.setOnFocusChangeListener((v, hasFocus) -> {
            if (previous != null) previous.onFocusChange(v,hasFocus);
            if (hasFocus) return;
            focused.setOnFocusChangeListener(previous);
            refreshOnBlur = false;
            panel.post(() -> { if (panel.isAttachedToWindow()) refreshWhenIdle(); });
        });
    }

    private static String preferenceScope(BaseActivity a) {
        return new JSONArray().put(a.session.serverUrl).put(a.session.user).put(a.session.projectId).toString();
    }

    private int availableWidthDp() {
        return NeedsToolbarLayout.availableListWidthDp(
                a.getResources().getConfiguration().screenWidthDp, !(a instanceof ResearchActivity));
    }

    private LinearLayout strip() {
        HorizontalScrollView scroll = new HorizontalScrollView(a);
        scroll.setHorizontalScrollBarEnabled(false);
        LinearLayout line = Ui.row(a);
        scroll.addView(line);
        panel.addView(scroll);
        return line;
    }

    private void iconOption(LinearLayout bar, int iconRes, String visibleLabel, String description,
                            boolean on, Runnable action) {
        iconOption(bar, iconRes, visibleLabel, description, on, false, action);
    }

    private void iconOption(LinearLayout bar, int iconRes, String visibleLabel, String description,
                            boolean on, boolean hasUnread, Runnable action) {
        Ui.IconButton button = Ui.iconButton(a, iconRes, visibleLabel, description, false, on);
        if (hasUnread) {
            View dot = Ui.unreadDot(a, Ui.unreadBadge(a), false);
            LinearLayout.LayoutParams dlp = Ui.lp(Ui.dp(a, 6), Ui.dp(a, 6));
            dlp.setMargins(Ui.dp(a, 4), 0, 0, 0);
            button.addView(dot, dlp);
        }
        button.setOnClickListener(v -> action.run());
        bar.addView(button, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 2, 4, 2));
    }

    private static final class VisibleKind {
        final String value;
        final String label;
        final int icon;
        final int count;
        final int unseen;
        final boolean selected;

        VisibleKind(String value, String label, int icon, int count, int unseen, boolean selected) {
            this.value = value;
            this.label = label;
            this.icon = icon;
            this.count = count;
            this.unseen = unseen;
            this.selected = selected;
        }
    }

    private static final class ActiveFacet {
        final String facet;
        final int labelRes;
        final int iconRes;
        final Map<String, Integer> choices;
        final Set<String> excluded;

        ActiveFacet(String facet, int labelRes, int iconRes, Map<String, Integer> choices, Set<String> excluded) {
            this.facet = facet;
            this.labelRes = labelRes;
            this.iconRes = iconRes;
            this.choices = choices;
            this.excluded = excluded;
        }
    }

    private void paint() {
        panel.removeAllViews();
        int widthDp = availableWidthDp();
        boolean byLine = prefs.getBoolean(scope + ":byLine", true);
        Map<String,Integer> counts = new LinkedHashMap<>();
        Map<String,Integer> unseenByKind = new LinkedHashMap<>();
        List<JSONObject> matching = new ArrayList<>();
        List<JSONObject> all = SessionThread.objects(items);
        int total = 0;
        int totalUnseen = 0;
        int allTotal = 0;
        int allUnseen = 0;
        for (JSONObject item : all) {
            allTotal++;
            boolean itemNew = item.optBoolean("new", false);
            if (itemNew) allUnseen++;
            if (item.has("_center_kind") && a instanceof ResearchActivity
                    && !ResearchModel.matches(item, ((ResearchActivity)a).query)) continue;
            if (!matchesFacets(item)) continue;
            String type = centerKind(item);
            counts.put(type, counts.getOrDefault(type, 0) + 1);
            if (itemNew) {
                unseenByKind.put(type, unseenByKind.getOrDefault(type, 0) + 1);
                totalUnseen++;
            }
            total++;
            if (kind.isEmpty() || kind.equals(type)) matching.add(item);
        }
        if (countChanged != null) countChanged.accept(total);
        if (liveCounts != null) liveCounts.onLiveCounts(all, messagesLoaded, total, totalUnseen);
        if (!(a instanceof ResearchActivity)) {
            BadgeStore.get().updateNeeds(a.session, allTotal, allUnseen);
        }

        // Row 1: Category filter tabs (icon + count on narrow screens, full labels when width fits).
        List<VisibleKind> visibleKinds = new ArrayList<>();
        visibleKinds.add(new VisibleKind("", a.getString(R.string.home_filter_all),
                R.drawable.ic_web_inbox, total, totalUnseen, kind.isEmpty()));
        for (int i = 0; i < KINDS.length; i++) {
            int count = counts.getOrDefault(KINDS[i], 0);
            if (count == 0 && !kind.equals(KINDS[i])) continue;
            visibleKinds.add(new VisibleKind(KINDS[i], a.getString(LABELS[i]),
                    KIND_ICONS[i], count, unseenByKind.getOrDefault(KINDS[i], 0), kind.equals(KINDS[i])));
        }
        List<NeedsToolbarLayout.KindTab> kindTabs = new ArrayList<>(visibleKinds.size());
        for (VisibleKind vk : visibleKinds) {
            kindTabs.add(new NeedsToolbarLayout.KindTab(vk.label, vk.count, vk.selected));
        }
        NeedsToolbarLayout.KindDisplayMode kindMode = NeedsToolbarLayout.kindDisplayMode(widthDp, kindTabs);
        LinearLayout kinds = strip();
        for (VisibleKind vk : visibleKinds) {
            boolean showLabel = kindMode == NeedsToolbarLayout.KindDisplayMode.FULL
                    || (kindMode == NeedsToolbarLayout.KindDisplayMode.ACTIVE_LABEL_ONLY && vk.selected);
            String pillLabel = showLabel ? (vk.label + " " + vk.count) : String.valueOf(vk.count);
            String description = vk.label + " · " + vk.count;
            iconOption(kinds, vk.icon, pillLabel, description, vk.selected, vk.unseen > 0, () -> {
                kind = vk.value;
                prefs.edit().putString(scope + ":kind", kind).apply();
                paint();
            });
        }

        // Prepare sorted items and optional line tree ahead of Row 2 so Fold/Unfold joins the same bar.
        List<String> order = Arrays.asList(KINDS);
        matching.sort(Comparator.<JSONObject>comparingInt(item -> order.indexOf(centerKind(item)))
                .thenComparing(item -> !item.optBoolean("new"))
                .thenComparing(item -> item.optString("review_since", item.optString("updated_at")), Comparator.reverseOrder())
                .thenComparing(item -> item.optString("uid", item.optString("key"))));
        NeedsLines tree = (byLine && !matching.isEmpty()) ? new NeedsLines(new JSONArray(matching), metadata) : null;
        boolean hasFolds = tree != null && !tree.roots.isEmpty();

        // Row 2: Unified compact toolbar combining facet filters, grouping mode, and fold/unfold.
        List<ActiveFacet> activeFacets = new ArrayList<>();
        if (!all.isEmpty()) {
            for (int i = 0; i < FACETS.length; i++) {
                Map<String, Integer> choices = facetChoices(all, FACETS[i]);
                if (choices.isEmpty()) continue;
                Set<String> excluded = prefs.getStringSet(scope + ":facet:" + FACETS[i], Collections.emptySet());
                activeFacets.add(new ActiveFacet(FACETS[i], FACET_LABELS[i], FACET_ICONS[i], choices, excluded));
            }
        }
        List<String> controlLabels = new ArrayList<>();
        for (ActiveFacet f : activeFacets) {
            controlLabels.add(a.getString(f.labelRes) + " ▾");
        }
        controlLabels.add(a.getString(R.string.needs_by_line));
        controlLabels.add(a.getString(R.string.needs_by_kind));
        if (hasFolds) {
            controlLabels.add(a.getString(R.string.rs_fold_all));
            controlLabels.add(a.getString(R.string.rs_unfold_all));
        }
        int dividers = (activeFacets.isEmpty() ? 0 : 1) + (hasFolds ? 1 : 0);
        boolean compactControls = NeedsToolbarLayout.useCompactControls(widthDp, controlLabels, dividers);

        LinearLayout controls = strip();
        for (ActiveFacet f : activeFacets) {
            String base = a.getString(f.labelRes);
            boolean active = !f.excluded.isEmpty();
            String visibleLabel;
            if (compactControls) {
                visibleLabel = active ? String.valueOf(f.excluded.size()) : "";
            } else {
                visibleLabel = base + " ▾";
            }
            String description = active ? (base + " (" + f.excluded.size() + ")") : base;
            iconOption(controls, f.iconRes, visibleLabel, description, active, () -> openFacetDialog(f));
        }
        if (!activeFacets.isEmpty()) {
            controls.addView(Ui.verticalDivider(a, 18));
        }
        for (boolean grouped : new boolean[]{true, false}) {
            String label = a.getString(grouped ? R.string.needs_by_line : R.string.needs_by_kind);
            int iconRes = grouped ? R.drawable.ic_web_branch : R.drawable.ic_web_list;
            iconOption(controls, iconRes, compactControls ? "" : label, label, byLine == grouped, () -> {
                prefs.edit().putBoolean(scope + ":byLine", grouped).apply();
                paint();
            });
        }
        if (hasFolds) {
            controls.addView(Ui.verticalDivider(a, 18));
            for (boolean fold : new boolean[]{true, false}) {
                String label = a.getString(fold ? R.string.rs_fold_all : R.string.rs_unfold_all);
                int iconRes = fold ? R.drawable.ic_web_fold : R.drawable.ic_web_unfold;
                iconOption(controls, iconRes, compactControls ? "" : label, label, false, () -> {
                    SharedPreferences.Editor edit = prefs.edit();
                    for (NeedsLines.Line n : tree.roots) foldTree(edit, n, fold);
                    foldTree(edit, tree.loose, fold);
                    edit.apply();
                    paint();
                });
            }
        }

        if (matching.isEmpty()) {
            panel.addView(Ui.small(a, a.getString(R.string.needs_empty)));
            return;
        }
        if (!byLine) {
            for (int i = 0; i < KINDS.length; i++) {
                JSONArray group = new JSONArray();
                for (JSONObject item : matching) if (KINDS[i].equals(centerKind(item))) group.put(item);
                if (group.length() == 0) continue;
                panel.addView(Ui.heading(a, a.getString(LABELS[i]) + "  " + group.length()));
                cards(panel, group, null, 4);
            }
            return;
        }
        boolean compactLineAction = NeedsToolbarLayout.useCompactLineAction(widthDp);
        for (NeedsLines.Line n : tree.roots) section(n, 0, compactLineAction);
        if (tree.loose.total > 0) section(tree.loose, 0, compactLineAction);
    }

    private void foldTree(SharedPreferences.Editor edit, NeedsLines.Line n, boolean folded) {
        edit.putBoolean(scope + ":fold:" + n.path,folded);
        for (NeedsLines.Line child:n.children) foldTree(edit,child,folded);
    }

    private static String centerKind(JSONObject item) {
        return item.optString("_center_kind", "decision".equals(NeedsCards.kind(item)) ? "decision" : "review");
    }

    private List<String> values(JSONObject item, String facet) {
        boolean notice = item.has("_center_kind");
        switch (facet) {
            case "branch":
                List<String> lines = NeedsLines.names(item);
                return lines.isEmpty() ? Collections.singletonList("") : lines;
            case "kind":
                return notice ? Collections.emptyList() : Collections.singletonList(centerKind(item));
            case "assignee":
                return notice ? Collections.emptyList()
                        : Collections.singletonList(
                                com.masteryip.arkstudio.model.SimpleFeedModel.resolveItemAssigneeLabel(item));
            default:
                String type = ReviewUi.str(item, "type");
                return notice && type.isEmpty() ? Collections.emptyList() : Collections.singletonList(type);
        }
    }

    private boolean matchesFacets(JSONObject item) {
        for (String facet : FACETS) {
            Set<String> excluded = prefs.getStringSet(scope + ":facet:" + facet, Collections.emptySet());
            if (excluded.isEmpty()) continue;
            List<String> values = values(item, facet);
            if (!values.isEmpty() && excluded.containsAll(values)) return false;
        }
        return true;
    }

    private Map<String, Integer> facetChoices(List<JSONObject> all, String facet) {
        Map<String, Integer> choices = new LinkedHashMap<>();
        for (JSONObject item : all) {
            for (String value : values(item, facet)) {
                choices.put(value, choices.getOrDefault(value, 0) + 1);
            }
        }
        return choices;
    }

    private void openFacetDialog(ActiveFacet f) {
        String key = scope + ":facet:" + f.facet;
        List<String> keys = new ArrayList<>(f.choices.keySet());
        keys.sort(Comparator.<String>comparingInt(f.choices::get).reversed().thenComparing(Comparator.naturalOrder()));
        String[] labels = new String[keys.size()];
        boolean[] shown = new boolean[keys.size()];
        for (int i = 0; i < keys.size(); i++) {
            String value = keys.get(i);
            String name = value.isEmpty()
                    ? a.getString("branch".equals(f.facet) ? R.string.needs_no_line : R.string.oe_unassigned)
                    : ("type".equals(f.facet) || "kind".equals(f.facet)
                    ? com.masteryip.arkstudio.ui.Labels.of(a, value) : value);
            labels[i] = name + "  " + f.choices.get(value);
            shown[i] = !f.excluded.contains(value);
        }
        ActionSheet.multiChoose(
                a,
                a.getString(f.labelRes),
                labels,
                shown,
                a.getString(R.string.home_filter_all),
                () -> {
                    prefs.edit().remove(key).apply();
                    paint();
                },
                checked -> {
                    Set<String> changed = new HashSet<>(f.excluded);
                    for (int i = 0; i < keys.size(); i++) {
                        if (checked[i]) changed.remove(keys.get(i));
                        else changed.add(keys.get(i));
                    }
                    prefs.edit().putStringSet(key, changed).apply();
                    paint();
                });
    }

    private void section(NeedsLines.Line n, int depth, boolean compactLineAction) {
        String key = scope + ":fold:" + n.path;
        boolean folded = prefs.getBoolean(key, false);
        LinearLayout section = Ui.column(a);
        section.setPadding(Ui.dp(a, Math.min(3,depth) * 8), 0, 0, 0);
        panel.addView(section);
        LinearLayout heading = Ui.row(a);
        heading.setMinimumHeight(Ui.dp(a, 44));
        section.addView(heading);
        String title = n.path.isEmpty() ? a.getString(R.string.needs_no_line)
                : n.path.substring(n.path.lastIndexOf('/') + 1);
        TextView titleView = Ui.label(a, (folded ? "▸  " : "▾  ") + title, 14, Ui.text(a), true);
        titleView.setMaxLines(2);
        titleView.setEllipsize(android.text.TextUtils.TruncateAt.END);
        heading.addView(titleView, Ui.lp(0, Ui.WRAP, 1));
        boolean lineHasUnread = lineHasNew(n);
        boolean lineAmber = lineHasUnread || "stalled".equals(n.status);
        heading.addView(Ui.chip(a, String.valueOf(n.total),
                lineAmber ? Ui.warn(a) : Ui.muted(a),
                lineHasUnread ? Ui.warnSoft(a) : Ui.codeBg(a)));
        heading.setContentDescription((n.path.isEmpty() ? title : n.path) + " · " + n.total);
        Ui.clickable(heading, v -> { prefs.edit().putBoolean(key, !folded).apply(); paint(); });
        boolean loose = n.path.isEmpty();
        if (!loose) {
            String resolvedTag = resolveLineTag(n.path);
            LineMenu.attach(a, heading, n.path, resolvedTag,
                    () -> a.startActivity(ResearchActivity.topic(a, resolvedTag)), null);
        }
        String actionLabel = a.getString(loose ? R.string.needs_sort_lines : R.string.needs_view_line);
        int actionIcon = loose ? R.drawable.ic_web_settings : R.drawable.ic_web_external;
        int linkColor = Ui.color(a, R.color.ark_link);
        LinearLayout action = Ui.row(a);
        action.setGravity(Gravity.CENTER);
        action.setMinimumHeight(Ui.dp(a, 44));
        action.setMinimumWidth(Ui.dp(a, 40));
        action.setPadding(Ui.dp(a, 6), 0, Ui.dp(a, 4), 0);
        ImageView icon = new ImageView(a);
        icon.setImageResource(actionIcon);
        icon.setColorFilter(linkColor);
        action.addView(icon, Ui.lp(Ui.dp(a, 16), Ui.dp(a, 16)));
        if (!compactLineAction) {
            TextView text = Ui.label(a, actionLabel, 12, linkColor, false);
            text.setSingleLine(true);
            action.addView(text, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        }
        action.setContentDescription(actionLabel);
        action.setTooltipText(actionLabel);
        Ui.clickable(action, v -> a.startActivity(loose ? WorkspaceSettingsActivity.intent(a, "#/settings/lines") :
                ResearchActivity.intent(a, "#/research/topic/" + android.net.Uri.encode("branch:" + n.path))));
        heading.addView(action);
        if (!folded) {
            cards(section, n.items, n.path, 3);
            for (NeedsLines.Line child : n.children) section(child, depth + 1, compactLineAction);
        }
    }

    private void cards(LinearLayout list, JSONArray raw, String path, int limit) {
        List<NeedsCards.Card> cards = NeedsCards.cards(raw);
        String key = path == null ? "kind:" + centerKind(raw.optJSONObject(0)) : "line:" + path;
        boolean all = expanded.contains(key);
        for (int i = 0; i < cards.size() && (all || i < limit); i++) {
            NeedsCards.Card card = cards.get(i);
            String notice = card.item.optString("_center_kind");
            list.addView(notice.isEmpty() ? row.build(card) : HomeMessages.entry(a, notice, card.item, () -> loadMessages(true)));
            if (path != null && card.type == NeedsCards.ITEM) {
                List<String> other = NeedsLines.names(card.item);
                other.remove(path);
                if (!other.isEmpty()) list.addView(Ui.small(a, "+ " + android.text.TextUtils.join(" · ", other)));
            }
        }
        if (cards.size() > limit) {
            Button more = Ui.button(a, all ? a.getString(R.string.review_collapse) :
                    a.getString(R.string.needs_show_all, cards.size()), false, false);
            more.setOnClickListener(v -> { if (all) expanded.remove(key); else expanded.add(key); paint(); });
            list.addView(more);
        }
    }

    private String resolveLineTag(String path) {
        if (metadata != null) {
            for (int i = 0; i < metadata.length(); i++) {
                JSONObject b = metadata.optJSONObject(i);
                if (b != null && path.equals(b.optString("name"))) {
                    String tag = b.optString("tag");
                    if (!tag.isEmpty()) return tag;
                }
            }
        }
        return "branch:" + path;
    }

    private static boolean lineHasNew(NeedsLines.Line n) {
        if (n == null) return false;
        if (n.items != null) {
            for (int i = 0; i < n.items.length(); i++) {
                JSONObject it = n.items.optJSONObject(i);
                if (it != null && it.optBoolean("new", false)) return true;
            }
        }
        for (NeedsLines.Line child : n.children) {
            if (lineHasNew(child)) return true;
        }
        return false;
    }
}
