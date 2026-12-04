package com.masteryip.arkstudio;

import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.NodeMarkers;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.function.Consumer;

/**
 * Modern interactive bottom-sheet picker for ARK Studio's built-in node markers
 * (Stars, Flags, Priority, Progress, Symbols — stored as {@code marker:<id>} unit tags).
 *
 * <p>Provides 0ms optimistic toggling with automatic exclusive-group replacement and async
 * {@code PATCH /api/units/{uid}} server synchronization (supporting cross-project writes via
 * {@link ArkClient#forProject(String)}).
 */
final class MarkerPickerSheet {
    private static final Map<String, List<String>> UNIT_TAGS_CACHE = new ConcurrentHashMap<>();
    private static final Map<String, List<NodeMarkers.Group>> PROJECT_GROUPS_CACHE = new ConcurrentHashMap<>();

    private MarkerPickerSheet() {}

    private static String cacheKey(String projectId, String unitUid) {
        return (projectId == null ? "" : projectId.trim()) + "\n" + (unitUid == null ? "" : unitUid.trim());
    }

    /** Records a freshly-fetched unit's tag list so Home cards and detail views share live marker state. */
    static void rememberTags(String projectId, String unitUid, List<String> tags) {
        if (unitUid == null || unitUid.trim().isEmpty() || tags == null) return;
        UNIT_TAGS_CACHE.put(cacheKey(projectId, unitUid), new ArrayList<>(tags));
    }

    /** Returns cached tags for {@code (projectId, unitUid)}, or {@code null} if unknown yet. */
    static List<String> peekTags(String projectId, String unitUid) {
        if (unitUid == null || unitUid.trim().isEmpty()) return null;
        List<String> cached = UNIT_TAGS_CACHE.get(cacheKey(projectId, unitUid));
        return cached == null ? null : new ArrayList<>(cached);
    }

    /** Resolves marker groups for a project from cached bootstrap settings or built-in defaults. */
    static List<NodeMarkers.Group> resolveGroups(BaseActivity a, String projectId) {
        String pid = (projectId == null || projectId.trim().isEmpty())
                ? (a.session == null ? "" : a.session.projectId)
                : projectId.trim();
        List<NodeMarkers.Group> cached = PROJECT_GROUPS_CACHE.get(pid);
        if (cached != null) return cached;
        if (a != null && a.session != null && pid.equals(a.session.projectId)) {
            SimpleFeedCache.Snapshot snap = SimpleFeedCache.peek(a.session);
            if (snap != null && snap.boot != null) {
                JSONObject proj = snap.boot.optJSONObject("project");
                JSONObject settings = proj == null ? null : proj.optJSONObject("settings");
                JSONObject markersObj = settings == null ? null : settings.optJSONObject("markers");
                if (markersObj != null) {
                    List<NodeMarkers.Group> parsed = NodeMarkers.parseGroups(markersObj);
                    PROJECT_GROUPS_CACHE.put(pid, parsed);
                    return parsed;
                }
            }
        }
        return NodeMarkers.defaults();
    }

    /**
     * Opens the bottom-docked Marker Picker for a unit.
     *
     * @param a hosting activity
     * @param projectId owning project ID (may differ from active project)
     * @param unitUid target unit UID (e.g. {@code T-0273})
     * @param initialTags current unit tags if already known, or {@code null} to fetch asynchronously
     * @param onTagsUpdated callback invoked immediately (0ms optimistic) whenever tags change
     */
    static void show(
            BaseActivity a,
            String projectId,
            String unitUid,
            List<String> initialTags,
            Consumer<List<String>> onTagsUpdated) {
        if (a == null || a.isFinishing() || a.isDestroyed() || unitUid == null || unitUid.trim().isEmpty()) {
            return;
        }
        final String pid = (projectId == null || projectId.trim().isEmpty())
                ? (a.session == null ? "" : a.session.projectId)
                : projectId.trim();
        final boolean zh = isChinese(a);
        final boolean readOnly = a.session != null && a.session.isReadOnly();

        List<String> seedTags = initialTags != null
                ? new ArrayList<>(initialTags)
                : peekTags(pid, unitUid);
        final boolean needFetchTags = (seedTags == null);
        final List<String>[] currentTags = new List[] {
                seedTags == null ? new ArrayList<>() : seedTags
        };
        final List<NodeMarkers.Group>[] groupsRef = new List[] { resolveGroups(a, pid) };

        AppCompatDialog dialog = new AppCompatDialog(a);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout sheet = Ui.column(a);
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(Ui.cardColor(a));
        float r = Ui.dp(a, 20);
        bg.setCornerRadii(new float[] {r, r, r, r, 0, 0, 0, 0});
        sheet.setBackground(bg);
        sheet.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 16), Ui.dp(a, 18));

        View handle = new View(a);
        handle.setBackground(Ui.rounded(Ui.border(a), 0, a, 999));
        LinearLayout.LayoutParams handleLp =
                new LinearLayout.LayoutParams(Ui.dp(a, 36), Ui.dp(a, 4));
        handleLp.gravity = Gravity.CENTER_HORIZONTAL;
        handleLp.bottomMargin = Ui.dp(a, 10);
        sheet.addView(handle, handleLp);

        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        TextView titleView = Ui.oneLine(Ui.label(a,
                a.getString(R.string.simple_marker_picker_title), 16.5f, Ui.text(a), true));
        header.addView(titleView, Ui.lp(Ui.WRAP, Ui.WRAP));
        TextView uidBadge = Ui.oneLine(Ui.label(a, unitUid, 12f, Ui.muted(a), false));
        uidBadge.setPadding(Ui.dp(a, 8), 0, 0, 0);
        header.addView(uidBadge, Ui.lp(0, Ui.WRAP, 1f));

        TextView clearBtn = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_marker_clear_all), 12.5f, Ui.muted(a)));
        clearBtn.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
        clearBtn.setVisibility(View.GONE);
        header.addView(clearBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 4, 0));

        TextView closeBtn = Ui.label(a, "×", 20f, Ui.muted(a), false);
        closeBtn.setGravity(Gravity.CENTER);
        Ui.clickable(closeBtn, v -> dialog.dismiss());
        header.addView(closeBtn, Ui.lp(Ui.dp(a, 32), Ui.dp(a, 32)));
        sheet.addView(header, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        ScrollView scroller = new ScrollView(a);
        LinearLayout groupsHost = Ui.column(a);
        scroller.addView(groupsHost, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        sheet.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView statusNote = Ui.label(a, "", 12f, Ui.muted(a), false);
        statusNote.setPadding(Ui.dp(a, 2), Ui.dp(a, 8), Ui.dp(a, 2), 0);
        sheet.addView(statusNote, Ui.lp(Ui.MATCH, Ui.WRAP));

        final boolean[] tagsReady = {!needFetchTags};
        Runnable[] repaint = new Runnable[1];

        java.util.function.Consumer<List<String>> commitTags = nextTags -> {
            currentTags[0] = nextTags;
            rememberTags(pid, unitUid, nextTags);
            if (onTagsUpdated != null) onTagsUpdated.accept(new ArrayList<>(nextTags));
            if (repaint[0] != null) repaint[0].run();
            if (a.api == null) return;
            ArkClient scoped = a.api.forProject(pid);
            Async.run(a, () -> {
                JSONArray arr = new JSONArray();
                for (String t : nextTags) arr.put(t);
                return scoped.patch("/api/units/" + ArkClient.enc(unitUid),
                        new JSONObject().put("tags", arr));
            }, ok -> {
                JSONObject updated = ok == null ? null : ok.optJSONObject("unit");
                if (updated != null) {
                    List<String> serverTags = NodeMarkers.tagsFromJson(updated);
                    rememberTags(pid, unitUid, serverTags);
                }
            }, err -> a.toastError(err));
        };

        Ui.clickable(clearBtn, v -> {
            if (readOnly || !tagsReady[0]) return;
            List<String> stripped = new ArrayList<>();
            for (String t : currentTags[0]) {
                if (t != null && !t.startsWith(NodeMarkers.PREFIX)) stripped.add(t);
            }
            commitTags.accept(stripped);
        });

        repaint[0] = () -> {
            groupsHost.removeAllViews();
            List<String> activeIds = NodeMarkers.extractMarkerIds(currentTags[0]);
            clearBtn.setVisibility(!readOnly && tagsReady[0] && !activeIds.isEmpty()
                    ? View.VISIBLE : View.GONE);

            List<NodeMarkers.Group> groups = groupsRef[0];
            for (int gi = 0; gi < groups.size(); gi++) {
                NodeMarkers.Group g = groups.get(gi);
                LinearLayout section = Ui.column(a);
                section.setPadding(0, gi == 0 ? 0 : Ui.dp(a, 10), 0, 0);

                TextView gLabel = Ui.oneLine(Ui.label(a,
                        NodeMarkers.groupDisplayName(g, zh), 12f, Ui.muted(a), true));
                section.addView(gLabel, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 6));

                HorizontalScrollView rowScroll = new HorizontalScrollView(a);
                rowScroll.setHorizontalScrollBarEnabled(false);
                LinearLayout chipsRow = Ui.row(a);
                chipsRow.setGravity(Gravity.CENTER_VERTICAL);
                for (NodeMarkers.Marker m : g.markers) {
                    boolean active = activeIds.contains(m.id);
                    int mColor = NodeMarkers.parseHexColor(m.colorHex, 0xFFF59E0B);
                    int bgFill = active
                            ? ColorUtils.setAlphaComponent(mColor, Ui.isDark(a) ? 58 : 34)
                            : ZhihuReviewCardView.zhihuPillBg(a);
                    int stroke = active ? mColor : Color.TRANSPARENT;

                    LinearLayout chip = Ui.row(a);
                    chip.setGravity(Gravity.CENTER_VERTICAL);
                    chip.setBackground(Ui.rounded(bgFill, stroke, a, 12));
                    chip.setPadding(Ui.dp(a, 11), Ui.dp(a, 7), Ui.dp(a, 12), Ui.dp(a, 7));

                    TextView glyphTv = Ui.label(a, m.glyph, 16f, mColor, true);
                    chip.addView(glyphTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

                    TextView nameTv = Ui.oneLine(Ui.mediumLabel(a,
                            NodeMarkers.markerDisplayName(m, zh), 13f,
                            active ? ZhihuReviewCardView.zhihuTitle(a) : ZhihuReviewCardView.zhihuBody(a)));
                    chip.addView(nameTv, Ui.lp(Ui.WRAP, Ui.WRAP));

                    if (!readOnly && tagsReady[0]) {
                        Ui.clickable(chip, v -> {
                            List<String> next = NodeMarkers.toggleMarker(currentTags[0], groupsRef[0], m.id);
                            commitTags.accept(next);
                        });
                    } else {
                        chip.setAlpha(tagsReady[0] ? 0.65f : 0.5f);
                    }
                    chipsRow.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
                }
                rowScroll.addView(chipsRow, new HorizontalScrollView.LayoutParams(Ui.WRAP, Ui.WRAP));
                section.addView(rowScroll, Ui.lp(Ui.MATCH, Ui.WRAP));
                groupsHost.addView(section, Ui.lp(Ui.MATCH, Ui.WRAP));
            }

            if (readOnly) {
                statusNote.setText(R.string.read_only_hint);
            } else if (!tagsReady[0]) {
                statusNote.setText(R.string.loading);
            } else if (activeIds.isEmpty()) {
                statusNote.setText(R.string.simple_marker_picker_hint);
            } else {
                statusNote.setText(a.getString(R.string.simple_marker_selected_n, activeIds.size()));
            }
        };

        repaint[0].run();

        dialog.setContentView(sheet);
        Window w = dialog.getWindow();
        if (w != null) {
            w.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            WindowManager.LayoutParams lp = w.getAttributes();
            int screenW = a.getResources().getDisplayMetrics().widthPixels;
            boolean tablet = a.getResources().getConfiguration().smallestScreenWidthDp >= 600;
            lp.width = tablet
                    ? Math.min(Ui.dp(a, 420), screenW - Ui.dp(a, 40))
                    : WindowManager.LayoutParams.MATCH_PARENT;
            lp.height = WindowManager.LayoutParams.WRAP_CONTENT;
            lp.gravity = tablet ? Gravity.CENTER : Gravity.BOTTOM;
            w.setAttributes(lp);
        }
        dialog.show();

        // Fetch live unit tags if not provided yet (and refresh custom project markers silently)
        if (needFetchTags && a.api != null) {
            ArkClient scoped = a.api.forProject(pid);
            Async.run(a, () -> scoped.get("/api/units/" + ArkClient.enc(unitUid)), res -> {
                JSONObject unit = res == null ? null : res.optJSONObject("unit");
                if (unit != null) {
                    List<String> loaded = NodeMarkers.tagsFromJson(unit);
                    currentTags[0] = loaded;
                    rememberTags(pid, unitUid, loaded);
                    if (onTagsUpdated != null) onTagsUpdated.accept(new ArrayList<>(loaded));
                }
                tagsReady[0] = true;
                if (dialog.isShowing()) repaint[0].run();
            }, err -> {
                tagsReady[0] = true;
                if (dialog.isShowing()) repaint[0].run();
            });
        }
    }

    /** Formats a compact indicator for a star/marker button given a unit's current tags. */
    static List<NodeMarkers.Marker> activeFor(BaseActivity a, String projectId, String unitUid, JSONObject rawUnit) {
        List<String> tags = peekTags(projectId, unitUid);
        if (tags == null && rawUnit != null) {
            tags = NodeMarkers.tagsFromJson(rawUnit);
            if (!tags.isEmpty() || rawUnit.has("tags")) {
                rememberTags(projectId, unitUid, tags);
            }
        }
        if (tags == null || tags.isEmpty()) return Collections.emptyList();
        return NodeMarkers.activeMarkers(tags, resolveGroups(a, projectId));
    }

    private static boolean isChinese(BaseActivity a) {
        Locale loc = a.getResources().getConfiguration().getLocales().get(0);
        return loc != null && "zh".equalsIgnoreCase(loc.getLanguage());
    }
}
