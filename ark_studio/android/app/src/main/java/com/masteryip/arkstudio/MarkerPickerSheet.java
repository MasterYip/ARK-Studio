/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.text.InputFilter;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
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
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

/**
 * Modern bottom-sheet picker for ARK Studio bookmarks & node markers (T-0358):
 * <ul>
 *   <li><strong>My Folders</strong>: user-defined custom bookmark folders stored as
 *       {@code marker:<folderName>} tags (multi-folder non-exclusive, 100% synced with
 *       Desktop/Web T-0359), with inline {@code + New folder} creation.</li>
 *   <li><strong>Default Folders</strong>: built-in icon marker groups (Stars, Flags, Priority,
 *       Progress, Symbols) retaining exclusive-group replacement semantics.</li>
 * </ul>
 */
final class MarkerPickerSheet {
    private static final Map<String, List<String>> UNIT_TAGS_CACHE = new ConcurrentHashMap<>();
    private static final Map<String, List<NodeMarkers.Group>> PROJECT_GROUPS_CACHE = new ConcurrentHashMap<>();
    private static final Map<String, Long> FOLDER_DISCOVERY_TS = new ConcurrentHashMap<>();
    private static final long FOLDER_DISCOVERY_TTL_MS = 45_000L;
    private static final int CUSTOM_FOLDER_ACCENT = 0xFF6366F1;

    private MarkerPickerSheet() {}

    private static String cacheKey(String projectId, String unitUid) {
        return (projectId == null ? "" : projectId.trim()) + "\n" + (unitUid == null ? "" : unitUid.trim());
    }

    /** Records a freshly-fetched unit's tag list so Home cards and detail views share live marker state. */
    static void rememberTags(String projectId, String unitUid, List<String> tags) {
        if (unitUid == null || unitUid.trim().isEmpty() || tags == null) return;
        UNIT_TAGS_CACHE.put(cacheKey(projectId, unitUid), new ArrayList<>(tags));
    }

    /** Records custom folders found in {@code tags} into local catalog so they appear immediately. */
    static void discoverFoldersFromTags(BaseActivity a, List<String> tags) {
        if (a == null || tags == null || tags.isEmpty()) return;
        List<NodeMarkers.Group> groups = resolveGroups(a, a.session == null ? "" : a.session.projectId);
        List<String> custom = NodeMarkers.extractCustomFolders(tags, groups);
        if (!custom.isEmpty()) {
            UiModeStore.mergeCustomBookmarkFolders(a, a.session, custom, groups);
        }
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
                ? (a == null || a.session == null ? "" : a.session.projectId)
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

    /** Collects known custom folders from persisted storage, in-memory unit cache, and active tags. */
    static List<String> collectKnownCustomFolders(
            BaseActivity a, List<String> currentUnitTags, List<NodeMarkers.Group> groups) {
        List<String> local = UiModeStore.loadCustomBookmarkFolders(a, a.session);
        Set<String> discovered = new LinkedHashSet<>();
        if (currentUnitTags != null) {
            discovered.addAll(NodeMarkers.extractCustomFolders(currentUnitTags, groups));
        }
        for (List<String> cachedTags : UNIT_TAGS_CACHE.values()) {
            if (cachedTags != null && !cachedTags.isEmpty()) {
                discovered.addAll(NodeMarkers.extractCustomFolders(cachedTags, groups));
            }
        }
        return NodeMarkers.mergeCustomFolderCatalog(local, discovered, groups);
    }

    /** Localized error message for {@link NodeMarkers.FolderValidation}. */
    static String validationMessage(Context c, NodeMarkers.FolderValidation.Error err) {
        if (err == null) return "";
        switch (err) {
            case CONTAINS_COLON:
                return c.getString(R.string.simple_marker_err_colon);
            case TOO_LONG:
                return c.getString(R.string.simple_marker_err_too_long);
            case CONFLICTS_BUILTIN:
                return c.getString(R.string.simple_marker_err_builtin);
            case EMPTY:
            default:
                return c.getString(R.string.simple_marker_err_empty);
        }
    }

    /**
     * Opens the bottom-docked Bookmark & Marker Picker for a unit.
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
        final boolean dark = Ui.isDark(a);

        List<String> seedTags = initialTags != null
                ? new ArrayList<>(initialTags)
                : peekTags(pid, unitUid);
        final boolean needFetchTags = (seedTags == null);
        final AtomicReference<List<String>> currentTags = new AtomicReference<>(
                seedTags == null ? new ArrayList<>() : seedTags);
        final AtomicReference<List<NodeMarkers.Group>> groupsRef = new AtomicReference<>(
                resolveGroups(a, pid));
        final AtomicReference<List<String>> foldersRef = new AtomicReference<>(
                collectKnownCustomFolders(a, currentTags.get(), groupsRef.get()));
        final AtomicBoolean tagsReady = new AtomicBoolean(!needFetchTags);
        final AtomicBoolean composerVisible = new AtomicBoolean(false);

        AppCompatDialog dialog = new AppCompatDialog(a);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout sheet = Ui.column(a);
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(Ui.cardColor(a));
        float r = Ui.dp(a, 20);
        bg.setCornerRadii(new float[] {r, r, r, r, 0, 0, 0, 0});
        sheet.setBackground(bg);
        sheet.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 16), Ui.dp(a, 16));

        View handle = new View(a);
        handle.setBackground(Ui.rounded(Ui.border(a), 0, a, 999));
        LinearLayout.LayoutParams handleLp =
                new LinearLayout.LayoutParams(Ui.dp(a, 36), Ui.dp(a, 4));
        handleLp.gravity = Gravity.CENTER_HORIZONTAL;
        handleLp.bottomMargin = Ui.dp(a, 10);
        sheet.addView(handle, handleLp);

        // Header row: title + UID badge + Clear all + Close
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        TextView titleView = Ui.oneLine(Ui.label(a,
                a.getString(R.string.simple_marker_picker_title), 16.5f, Ui.text(a), true));
        header.addView(titleView, Ui.lp(Ui.WRAP, Ui.WRAP));

        TextView uidBadge = Ui.oneLine(Ui.mediumLabel(a, unitUid, 11.5f, Ui.muted(a)));
        uidBadge.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        uidBadge.setPadding(Ui.dp(a, 7), Ui.dp(a, 2), Ui.dp(a, 7), Ui.dp(a, 2));
        header.addView(uidBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        View spacer = new View(a);
        header.addView(spacer, Ui.lp(0, 1, 1f));

        TextView clearBtn = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_marker_clear_all), 12f, Ui.danger(a)));
        clearBtn.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
        clearBtn.setVisibility(View.GONE);
        header.addView(clearBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 4, 0));

        TextView closeBtn = Ui.label(a, "×", 20f, Ui.muted(a), false);
        closeBtn.setGravity(Gravity.CENTER);
        Ui.clickable(closeBtn, Async.dismiss(dialog));
        header.addView(closeBtn, Ui.lp(Ui.dp(a, 32), Ui.dp(a, 32)));
        sheet.addView(header, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Inline "+ New folder" composer panel (kept outside ScrollView repaint so keyboard & text stay intact)
        LinearLayout composerBox = Ui.column(a);
        composerBox.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 30 : 16),
                ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 90 : 60),
                a, 14));
        composerBox.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        composerBox.setVisibility(View.GONE);

        LinearLayout composerRow = Ui.row(a);
        composerRow.setGravity(Gravity.CENTER_VERTICAL);
        EditText folderInput = new EditText(a);
        folderInput.setHint(R.string.simple_marker_new_folder_hint);
        folderInput.setHintTextColor(Ui.muted(a));
        folderInput.setTextColor(Ui.text(a));
        folderInput.setTextSize(14f);
        folderInput.setSingleLine(true);
        folderInput.setImeOptions(EditorInfo.IME_ACTION_DONE);
        folderInput.setFilters(new InputFilter[] {new InputFilter.LengthFilter(NodeMarkers.MAX_FOLDER_NAME_LENGTH + 4)});
        folderInput.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 10));
        folderInput.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        composerRow.addView(folderInput, Ui.lp(0, Ui.WRAP, 1f));

        TextView createSubmitBtn = Ui.oneLine(Ui.label(a,
                a.getString(R.string.simple_marker_create_and_save), 13f, Color.WHITE, true));
        createSubmitBtn.setBackground(Ui.rounded(CUSTOM_FOLDER_ACCENT, 0, a, 10));
        createSubmitBtn.setPadding(Ui.dp(a, 12), Ui.dp(a, 9), Ui.dp(a, 12), Ui.dp(a, 9));
        composerRow.addView(createSubmitBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        composerBox.addView(composerRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView composerError = Ui.label(a, "", 11.5f, Ui.danger(a), false);
        composerError.setVisibility(View.GONE);
        composerBox.addView(composerError, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 6, 2, 0));
        sheet.addView(composerBox, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Scrollable body capped so the sheet always fits gracefully above keyboard & nav bar
        int maxScrollH = (int) (a.getResources().getDisplayMetrics().heightPixels * 0.58f);
        ScrollView scroller = new ScrollView(a) {
            @Override
            protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
                int capped = MeasureSpec.makeMeasureSpec(maxScrollH, MeasureSpec.AT_MOST);
                super.onMeasure(widthMeasureSpec, capped);
            }
        };
        scroller.setVerticalScrollBarEnabled(false);
        LinearLayout bodyHost = Ui.column(a);
        scroller.addView(bodyHost, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        sheet.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView statusNote = Ui.label(a, "", 12f, Ui.muted(a), false);
        statusNote.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), 0);
        sheet.addView(statusNote, Ui.lp(Ui.MATCH, Ui.WRAP));

        Runnable[] repaint = new Runnable[1];

        Consumer<List<String>> commitTags = nextTags -> {
            currentTags.set(nextTags);
            rememberTags(pid, unitUid, nextTags);
            List<String> customInTags = NodeMarkers.extractCustomFolders(nextTags, groupsRef.get());
            if (!customInTags.isEmpty()) {
                foldersRef.set(UiModeStore.mergeCustomBookmarkFolders(a, a.session, customInTags, groupsRef.get()));
            }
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

        Runnable openComposer = () -> {
            if (readOnly) return;
            composerVisible.set(true);
            composerError.setVisibility(View.GONE);
            composerBox.setVisibility(View.VISIBLE);
            folderInput.requestFocus();
            folderInput.post(() -> {
                InputMethodManager imm = (InputMethodManager) a.getSystemService(Context.INPUT_METHOD_SERVICE);
                if (imm != null) imm.showSoftInput(folderInput, InputMethodManager.SHOW_IMPLICIT);
            });
        };

        Runnable submitNewFolder = () -> {
            if (readOnly || !tagsReady.get()) return;
            NodeMarkers.FolderValidation v = NodeMarkers.validateFolderName(
                    folderInput.getText().toString(), groupsRef.get());
            if (!v.valid) {
                composerError.setText(validationMessage(a, v.error));
                composerError.setVisibility(View.VISIBLE);
                return;
            }
            String folderName = v.name;
            composerError.setVisibility(View.GONE);
            folderInput.setText("");
            composerVisible.set(false);
            composerBox.setVisibility(View.GONE);
            InputMethodManager imm = (InputMethodManager) a.getSystemService(Context.INPUT_METHOD_SERVICE);
            if (imm != null) imm.hideSoftInputFromWindow(folderInput.getWindowToken(), 0);

            List<String> updatedCatalog = UiModeStore.rememberCustomBookmarkFolder(a, a.session, folderName);
            foldersRef.set(NodeMarkers.mergeCustomFolderCatalog(updatedCatalog, foldersRef.get(), groupsRef.get()));
            if (!NodeMarkers.hasCustomFolder(currentTags.get(), folderName)) {
                List<String> next = NodeMarkers.toggleMarker(currentTags.get(), groupsRef.get(), folderName);
                commitTags.accept(next);
            } else if (repaint[0] != null) {
                repaint[0].run();
            }
        };

        Ui.clickable(createSubmitBtn, Async.click(submitNewFolder));
        folderInput.setOnEditorActionListener((tv, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_DONE) {
                submitNewFolder.run();
                return true;
            }
            return false;
        });

        Ui.clickable(clearBtn, v -> {
            if (readOnly || !tagsReady.get()) return;
            List<String> stripped = new ArrayList<>();
            for (String t : currentTags.get()) {
                if (t != null && !t.startsWith(NodeMarkers.PREFIX)) stripped.add(t);
            }
            commitTags.accept(stripped);
        });

        repaint[0] = () -> {
            bodyHost.removeAllViews();
            List<String> tagsNow = currentTags.get();
            List<NodeMarkers.Group> groups = groupsRef.get();
            List<String> activeIds = NodeMarkers.extractMarkerIds(tagsNow);
            List<String> customFolders = NodeMarkers.mergeCustomFolderCatalog(
                    foldersRef.get(),
                    NodeMarkers.extractCustomFolders(tagsNow, groups),
                    groups);
            foldersRef.set(customFolders);

            clearBtn.setVisibility(!readOnly && tagsReady.get() && !activeIds.isEmpty()
                    ? View.VISIBLE : View.GONE);

            // ---------------- Section 1: My Custom Bookmark Folders ----------------
            LinearLayout myHead = Ui.row(a);
            myHead.setGravity(Gravity.CENTER_VERTICAL);
            TextView myTitle = Ui.oneLine(Ui.label(a,
                    a.getString(R.string.simple_marker_my_folders), 13.5f, Ui.text(a), true));
            myHead.addView(myTitle, Ui.lp(Ui.WRAP, Ui.WRAP));
            if (!customFolders.isEmpty()) {
                TextView cnt = Ui.oneLine(Ui.mediumLabel(a,
                        String.valueOf(customFolders.size()), 11.5f, CUSTOM_FOLDER_ACCENT));
                cnt.setBackground(Ui.rounded(
                        ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 44 : 22), 0, a, 999));
                cnt.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 1.5f), Ui.dp(a, 6.5f), Ui.dp(a, 1.5f));
                myHead.addView(cnt, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
            }
            View mySpacer = new View(a);
            myHead.addView(mySpacer, Ui.lp(0, 1, 1f));

            if (!readOnly) {
                LinearLayout newFolderBtn = Ui.row(a);
                newFolderBtn.setGravity(Gravity.CENTER_VERTICAL);
                newFolderBtn.setBackground(Ui.rounded(
                        ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 46 : 22),
                        ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 110 : 70),
                        a, 999));
                newFolderBtn.setPadding(Ui.dp(a, 10), Ui.dp(a, 5), Ui.dp(a, 11), Ui.dp(a, 5));

                ImageView plusIv = new ImageView(a);
                plusIv.setImageResource(R.drawable.ic_web_plus);
                plusIv.setColorFilter(CUSTOM_FOLDER_ACCENT);
                newFolderBtn.addView(plusIv, Ui.margins(a, Ui.dp(a, 13), Ui.dp(a, 13), 0, 0, 4, 0));

                TextView plusTv = Ui.oneLine(Ui.mediumLabel(a,
                        a.getString(R.string.simple_marker_new_folder), 12f, CUSTOM_FOLDER_ACCENT));
                newFolderBtn.addView(plusTv, Ui.lp(Ui.WRAP, Ui.WRAP));
                Ui.clickable(newFolderBtn, v -> {
                    if (composerVisible.get()) {
                        composerVisible.set(false);
                        composerBox.setVisibility(View.GONE);
                    } else {
                        openComposer.run();
                    }
                });
                myHead.addView(newFolderBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
            }
            bodyHost.addView(myHead, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

            if (customFolders.isEmpty()) {
                LinearLayout emptyCard = Ui.row(a);
                emptyCard.setGravity(Gravity.CENTER_VERTICAL);
                emptyCard.setBackground(Ui.rounded(
                        ZhihuReviewCardView.zhihuPillBg(a),
                        ZhihuReviewCardView.zhihuHairline(a), a, 12));
                emptyCard.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));

                ImageView folderIv = new ImageView(a);
                folderIv.setImageResource(R.drawable.ic_web_folder);
                folderIv.setColorFilter(CUSTOM_FOLDER_ACCENT);
                emptyCard.addView(folderIv, Ui.margins(a, Ui.dp(a, 18), Ui.dp(a, 18), 0, 0, 10, 0));

                TextView emptyTv = Ui.label(a,
                        a.getString(R.string.simple_marker_folders_empty), 12.5f, Ui.muted(a), false);
                emptyTv.setLineSpacing(Ui.dp(a, 2f), 1f);
                emptyCard.addView(emptyTv, Ui.lp(0, Ui.WRAP, 1f));
                if (!readOnly) {
                    Ui.clickable(emptyCard, Async.click(openComposer));
                }
                bodyHost.addView(emptyCard, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            } else {
                for (String folderName : customFolders) {
                    boolean active = activeIds.contains(folderName);
                    int fill = active
                            ? ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 44 : 22)
                            : ZhihuReviewCardView.zhihuPillBg(a);
                    int stroke = active
                            ? CUSTOM_FOLDER_ACCENT
                            : Color.TRANSPARENT;

                    LinearLayout row = Ui.row(a);
                    row.setGravity(Gravity.CENTER_VERTICAL);
                    row.setBackground(Ui.rounded(fill, stroke, a, 12));
                    row.setPadding(Ui.dp(a, 11), Ui.dp(a, 9), Ui.dp(a, 12), Ui.dp(a, 9));

                    LinearLayout iconWell = Ui.row(a);
                    iconWell.setGravity(Gravity.CENTER);
                    iconWell.setBackground(Ui.rounded(
                            active ? ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 72 : 34)
                                    : Ui.cardColor(a),
                            0, a, 9));
                    ImageView folderIv = new ImageView(a);
                    folderIv.setImageResource(R.drawable.ic_web_folder);
                    folderIv.setColorFilter(active ? CUSTOM_FOLDER_ACCENT : Ui.muted(a));
                    iconWell.addView(folderIv, Ui.lp(Ui.dp(a, 17), Ui.dp(a, 17)));
                    row.addView(iconWell, Ui.margins(a, Ui.dp(a, 32), Ui.dp(a, 32), 0, 0, 10, 0));

                    LinearLayout texts = Ui.column(a);
                    TextView nameTv = Ui.oneLine(Ui.label(a, folderName, 14f,
                            active ? ZhihuReviewCardView.zhihuTitle(a) : Ui.text(a), active));
                    nameTv.setEllipsize(TextUtils.TruncateAt.END);
                    texts.addView(nameTv, Ui.lp(Ui.MATCH, Ui.WRAP));

                    TextView subTv = Ui.oneLine(Ui.label(a,
                            a.getString(active ? R.string.simple_marker_folder_saved : R.string.simple_marker_folder_add),
                            11.5f, active ? CUSTOM_FOLDER_ACCENT : Ui.muted(a), false));
                    texts.addView(subTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 1, 0, 0));
                    row.addView(texts, Ui.lp(0, Ui.WRAP, 1f));

                    LinearLayout checkCircle = Ui.row(a);
                    checkCircle.setGravity(Gravity.CENTER);
                    checkCircle.setBackground(Ui.rounded(
                            active ? CUSTOM_FOLDER_ACCENT : Color.TRANSPARENT,
                            active ? CUSTOM_FOLDER_ACCENT : Ui.border(a),
                            a, 999));
                    if (active) {
                        ImageView checkIv = new ImageView(a);
                        checkIv.setImageResource(R.drawable.ic_pulse_check);
                        checkIv.setColorFilter(Color.WHITE);
                        checkCircle.addView(checkIv, Ui.lp(Ui.dp(a, 13), Ui.dp(a, 13)));
                    }
                    row.addView(checkCircle, Ui.margins(a, Ui.dp(a, 22), Ui.dp(a, 22), 8, 0, 0, 0));

                    if (!readOnly && tagsReady.get()) {
                        Ui.clickable(row, v -> {
                            UiModeStore.rememberCustomBookmarkFolder(a, a.session, folderName);
                            List<String> next = NodeMarkers.toggleMarker(currentTags.get(), groupsRef.get(), folderName);
                            commitTags.accept(next);
                        });
                    } else {
                        row.setAlpha(tagsReady.get() ? 0.65f : 0.5f);
                    }
                    bodyHost.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 7));
                }
            }

            // Hairline divider between My Folders and Default Folders
            View div = new View(a);
            div.setBackgroundColor(ZhihuReviewCardView.zhihuHairline(a));
            bodyHost.addView(div, Ui.margins(a, Ui.MATCH, Math.max(1, Ui.dp(a, 0.7f)), 0, 10, 0, 10));

            // ---------------- Section 2: Default Folders (Built-in Icon Markers) ----------------
            LinearLayout defHead = Ui.row(a);
            defHead.setGravity(Gravity.CENTER_VERTICAL);
            TextView defTitle = Ui.oneLine(Ui.label(a,
                    a.getString(R.string.simple_marker_default_folders), 13.5f, Ui.text(a), true));
            defHead.addView(defTitle, Ui.lp(Ui.WRAP, Ui.WRAP));
            TextView defSub = Ui.oneLine(Ui.label(a,
                    a.getString(R.string.simple_marker_default_folders_sub), 11.5f, Ui.muted(a), false));
            defHead.addView(defSub, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
            bodyHost.addView(defHead, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

            for (int gi = 0; gi < groups.size(); gi++) {
                NodeMarkers.Group g = groups.get(gi);
                LinearLayout section = Ui.column(a);
                section.setPadding(0, gi == 0 ? 0 : Ui.dp(a, 8), 0, 0);

                TextView gLabel = Ui.oneLine(Ui.label(a,
                        NodeMarkers.groupDisplayName(g, zh), 11.5f, Ui.muted(a), true));
                section.addView(gLabel, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 5));

                HorizontalScrollView rowScroll = new HorizontalScrollView(a);
                rowScroll.setHorizontalScrollBarEnabled(false);
                LinearLayout chipsRow = Ui.row(a);
                chipsRow.setGravity(Gravity.CENTER_VERTICAL);
                for (NodeMarkers.Marker m : g.markers) {
                    boolean active = activeIds.contains(m.id);
                    int mColor = NodeMarkers.parseHexColor(m.colorHex, 0xFFF59E0B);
                    int bgFill = active
                            ? ColorUtils.setAlphaComponent(mColor, dark ? 56 : 30)
                            : ZhihuReviewCardView.zhihuPillBg(a);
                    int stroke = active ? mColor : Color.TRANSPARENT;

                    LinearLayout chip = Ui.row(a);
                    chip.setGravity(Gravity.CENTER_VERTICAL);
                    chip.setBackground(Ui.rounded(bgFill, stroke, a, 12));
                    chip.setPadding(Ui.dp(a, 10), Ui.dp(a, 6.5f), Ui.dp(a, 11), Ui.dp(a, 6.5f));

                    TextView glyphTv = Ui.label(a, m.glyph, 15.5f, mColor, true);
                    chip.addView(glyphTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));

                    TextView nameTv = Ui.oneLine(Ui.mediumLabel(a,
                            NodeMarkers.markerDisplayName(m, zh), 12.5f,
                            active ? ZhihuReviewCardView.zhihuTitle(a) : ZhihuReviewCardView.zhihuBody(a)));
                    chip.addView(nameTv, Ui.lp(Ui.WRAP, Ui.WRAP));

                    if (active) {
                        TextView tick = Ui.label(a, "✓", 11.5f, mColor, true);
                        chip.addView(tick, Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
                    }

                    if (!readOnly && tagsReady.get()) {
                        Ui.clickable(chip, v -> {
                            List<String> next = NodeMarkers.toggleMarker(currentTags.get(), groupsRef.get(), m.id);
                            commitTags.accept(next);
                        });
                    } else {
                        chip.setAlpha(tagsReady.get() ? 0.65f : 0.5f);
                    }
                    chipsRow.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 7, 0));
                }
                rowScroll.addView(chipsRow, new HorizontalScrollView.LayoutParams(Ui.WRAP, Ui.WRAP));
                section.addView(rowScroll, Ui.lp(Ui.MATCH, Ui.WRAP));
                bodyHost.addView(section, Ui.lp(Ui.MATCH, Ui.WRAP));
            }

            if (readOnly) {
                statusNote.setText(R.string.read_only_hint);
            } else if (!tagsReady.get()) {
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
            w.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
            WindowManager.LayoutParams lp = w.getAttributes();
            int screenW = a.getResources().getDisplayMetrics().widthPixels;
            boolean tablet = a.getResources().getConfiguration().smallestScreenWidthDp >= 600;
            lp.width = tablet
                    ? Math.min(Ui.dp(a, 440), screenW - Ui.dp(a, 40))
                    : WindowManager.LayoutParams.MATCH_PARENT;
            lp.height = WindowManager.LayoutParams.WRAP_CONTENT;
            lp.gravity = tablet ? Gravity.CENTER : Gravity.BOTTOM;
            w.setAttributes(lp);
        }
        dialog.show();

        // Fetch live unit tags if not provided yet
        if (needFetchTags && a.api != null) {
            ArkClient scoped = a.api.forProject(pid);
            Async.run(a, Async.get(scoped, "/api/units/" + ArkClient.enc(unitUid)), res -> {
                JSONObject unit = res == null ? null : res.optJSONObject("unit");
                if (unit != null) {
                    List<String> loaded = NodeMarkers.tagsFromJson(unit);
                    currentTags.set(loaded);
                    rememberTags(pid, unitUid, loaded);
                    discoverFoldersFromTags(a, loaded);
                    if (onTagsUpdated != null) onTagsUpdated.accept(new ArrayList<>(loaded));
                }
                tagsReady.set(true);
                if (dialog.isShowing()) repaint[0].run();
            }, err -> {
                tagsReady.set(true);
                if (dialog.isShowing()) repaint[0].run();
            });
        }

        // Background cross-device folder discovery (throttled) so folders created on Desktop/Web appear automatically
        long now = System.currentTimeMillis();
        Long lastSync = FOLDER_DISCOVERY_TS.get(pid);
        if (a.api != null && (lastSync == null || now - lastSync > FOLDER_DISCOVERY_TTL_MS)) {
            FOLDER_DISCOVERY_TS.put(pid, now);
            ArkClient scoped = a.api.forProject(pid).copyWithTimeouts(4000, 8000);
            Async.run(a, Async.get(scoped, "/api/units?limit=300&slim=1&sort=updated"), res -> {
                if (res == null) return;
                JSONArray arr = res.optJSONArray("items");
                if (arr == null) arr = res.optJSONArray("units");
                List<String> discovered = NodeMarkers.collectCustomFoldersFromUnits(arr, groupsRef.get());
                if (!discovered.isEmpty()) {
                    List<String> merged = UiModeStore.mergeCustomBookmarkFolders(
                            a, a.session, discovered, groupsRef.get());
                    foldersRef.set(merged);
                    if (dialog.isShowing()) repaint[0].run();
                }
            }, err -> { /* silent best-effort discovery */ });
        }
    }

    /** Formats active markers for a unit (also discovering any custom folders into the local catalog). */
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
