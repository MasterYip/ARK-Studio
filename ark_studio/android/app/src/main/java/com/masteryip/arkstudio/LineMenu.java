/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.View;

import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.List;

/**
 * Modern {@link ActionSheet} context menu for research lines (branches), used in NeedsList,
 * ResearchActivity, ResearchDetail, TopicWorkspace, TasksPage line matrix, and LineSettings
 * (T-0258).
 */
public final class LineMenu {
    public static final String ID_OPEN = "open_line";
    public static final String ID_COPY_NAME = "copy_line_name";
    public static final String ID_COPY_TAG = "copy_branch_tag";
    public static final String ID_RENAME = "rename_line";
    public static final String ID_MERGE = "merge_line";

    private LineMenu() {}

    /** Resolves the clean line path without prefix (e.g. {@code "branch:a/b"} -> {@code "a/b"}). */
    public static String normalizeName(String linePath, String tag) {
        String name = linePath == null ? "" : linePath.trim();
        if (!name.isEmpty()) {
            int colon = name.indexOf(':');
            if (colon >= 0 && colon + 1 < name.length()) return name.substring(colon + 1);
            return name;
        }
        String rawTag = tag == null ? "" : tag.trim();
        int colon = rawTag.indexOf(':');
        return colon >= 0 && colon + 1 < rawTag.length() ? rawTag.substring(colon + 1) : rawTag;
    }

    /** Resolves the full tag (e.g. {@code "branch:a/b"}). */
    public static String normalizeTag(String linePath, String tag) {
        String rawTag = tag == null ? "" : tag.trim();
        if (!rawTag.isEmpty()) {
            return rawTag.contains(":") ? rawTag : "branch:" + rawTag;
        }
        String name = normalizeName(linePath, "");
        return name.isEmpty() ? "" : "branch:" + name;
    }

    /** Pure-Java item builder for research line context menus (unit-testable on JVM). */
    public static List<ActionSheet.Item> buildItems(
            String linePath,
            String tag,
            boolean readOnly,
            boolean canMerge,
            boolean offerOpen,
            List<ActionSheet.Item> extraTop) {
        List<ActionSheet.Item> out = new ArrayList<>();
        String name = normalizeName(linePath, tag);
        String fullTag = normalizeTag(linePath, tag);
        if (name.isEmpty() || fullTag.isEmpty()) return out;

        if (extraTop != null) {
            for (ActionSheet.Item extra : extraTop) {
                if (extra != null) out.add(extra.withGroup(0));
            }
        }
        if (offerOpen) {
            out.add(ActionSheet.Item.of(ID_OPEN, "Open research line", 0, 1, null));
        }
        out.add(ActionSheet.Item.of(ID_COPY_NAME, "Copy line name", 0, 2, null));
        out.add(ActionSheet.Item.of(ID_COPY_TAG, "Copy branch tag", 0, 2, null));
        if (!readOnly) {
            out.add(ActionSheet.Item.of(ID_RENAME, "Rename / Move", 0, 3, null));
            if (canMerge) {
                out.add(ActionSheet.Item.of(ID_MERGE, "Merge research line", 0, 3, null));
            }
        }
        return out;
    }

    // ------------------------------------------------------------- Android UI

    static void attach(
            BaseActivity a,
            View view,
            String linePath,
            String tag,
            Runnable onOpen,
            Runnable onMerge) {
        attach(a, view, linePath, tag, true, a != null && a.session.isReadOnly(), onOpen, onMerge, null);
    }

    static void attach(
            BaseActivity a,
            View view,
            String linePath,
            String tag,
            boolean offerOpen,
            boolean readOnly,
            Runnable onOpen,
            Runnable onMerge,
            List<ActionSheet.Item> extraTop) {
        String name = normalizeName(linePath, tag);
        if (view == null || name.isEmpty()) return;
        ActionSheet.bindLongPress(
                view,
                () -> show(a, linePath, tag, offerOpen, readOnly, onOpen, onMerge, extraTop));
    }

    static void show(
            BaseActivity a,
            String linePath,
            String tag,
            boolean offerOpen,
            boolean readOnly,
            Runnable onOpen,
            Runnable onMerge,
            List<ActionSheet.Item> extraTop) {
        if (a == null) return;
        String name = normalizeName(linePath, tag);
        String fullTag = normalizeTag(linePath, tag);
        if (name.isEmpty() || fullTag.isEmpty()) return;

        List<ActionSheet.Item> specs =
                buildItems(name, fullTag, readOnly, onMerge != null, offerOpen, extraTop);
        List<ActionSheet.Item> hydrated = new ArrayList<>(specs.size());
        for (ActionSheet.Item spec : specs) {
            if (spec.group == 0 && spec.action != null) {
                hydrated.add(spec);
                continue;
            }
            switch (spec.id) {
                case ID_OPEN:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_route)
                                    .withLabel(a.getString(R.string.cm_open_line))
                                    .withAction(
                                            () -> {
                                                if (onOpen != null) onOpen.run();
                                                else
                                                    a.startActivity(
                                                            ResearchActivity.topic(a, fullTag));
                                            }));
                    break;
                case ID_COPY_NAME:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_copy)
                                    .withLabel(a.getString(R.string.cm_copy_line_name))
                                    .withSubtitle(name)
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "Line", name);
                                                a.toast(a.getString(R.string.cm_copied, name));
                                            }));
                    break;
                case ID_COPY_TAG:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_tag)
                                    .withLabel(a.getString(R.string.cm_copy_branch_tag))
                                    .withSubtitle(fullTag)
                                    .withAction(
                                            () -> {
                                                ActionSheet.copyToClipboard(a, "Tag", fullTag);
                                                a.toast(a.getString(R.string.cm_copied, fullTag));
                                            }));
                    break;
                case ID_RENAME:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_edit)
                                    .withLabel(a.getString(R.string.rs_rename))
                                    .withAction(() -> ResearchLineMove.edit(a, fullTag)));
                    break;
                case ID_MERGE:
                    hydrated.add(
                            spec.withIcon(R.drawable.ic_web_branch)
                                    .withLabel(a.getString(R.string.cm_merge_line))
                                    .withAction(onMerge));
                    break;
                default:
                    hydrated.add(spec);
                    break;
            }
        }

        ActionSheet.with(a)
                .pill(a.getString(R.string.tp_line), Ui.accent(a), Ui.accentSoft(a), false)
                .pill(fullTag, Ui.muted(a), Ui.codeBg(a), true)
                .title(name)
                .addAll(hydrated)
                .show();
    }
}
