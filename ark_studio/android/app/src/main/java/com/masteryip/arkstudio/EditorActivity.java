/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.ResearchModel.*;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Bundle;
import android.text.*;
import android.widget.*;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.ui.*;

import org.json.*;

import java.util.*;

public final class EditorActivity extends BaseActivity {
    private static final int PICK = 362;

    private static final class Tabs {
        final Map<String, EditorBuffer> docs = new LinkedHashMap<>();
        String active = "", dir = "", query = "", mode = "files";
    }

    private Tabs tabs;
    private int generation;
    private JSONObject listing, vocabulary;

    private static String key(String path, boolean unit) {
        return (unit ? "unit:" : "file:") + path;
    }

    public static Intent intent(Context c, String route) {
        return new Intent(c, EditorActivity.class).putExtra("route", route);
    }

    public static Intent unit(Context c, String uid) {
        return intent(c, "#/editor").putExtra("unit", uid);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        tabs = (Tabs) getLastCustomNonConfigurationInstance();
        if (tabs != null) {
            for (EditorBuffer buffer : tabs.docs.values()) buffer.saving = false;
        } else {
            tabs = new Tabs();
            if (state != null) {
                tabs.dir = state.getString("dir", "");
                tabs.query = state.getString("q", "");
                tabs.mode = state.getString("mode", "files");
            }
            String route = getIntent().getStringExtra("route");
            Uri uri = Uri.parse(route == null ? "#/editor" : route.replace("#/", "ark:///"));
            String uid = getIntent().getStringExtra("unit");
            if (uid == null && uri.isHierarchical()) uid = uri.getQueryParameter("unit");
            String path = uri.isHierarchical() ? uri.getQueryParameter("path") : null;
            if (route != null && route.startsWith("#/editor/")) {
                String docKey = Uri.decode(route.substring("#/editor/".length()));
                if (docKey.startsWith("unit:")) uid = docKey.substring(5);
                if (docKey.startsWith("ws:")) path = docKey.substring(3);
            }
            if (uid != null) tabs.active = key(uid, true);
            else if (path != null) tabs.active = key(path, false);
            if (state != null) tabs.active = state.getString("active", tabs.active);
        }
        buildWorkspaceFrame(getString(R.string.web_editor), MobileWorkspaceBar.Workspace.EXECUTE);
        reload();
        if (state == null && getIntent().getBooleanExtra("replace", false))
            replace(getIntent().getStringExtra("query"));
    }

    @Override
    public Object onRetainCustomNonConfigurationInstance() {
        return tabs;
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        out.putString("active", tabs.active);
        out.putString("dir", tabs.dir);
        out.putString("q", tabs.query);
        out.putString("mode", tabs.mode);
    }

    @Override
    protected void reload() {
        if (tabs == null) return;
        if (!tabs.active.isEmpty()) {
            EditorBuffer buffer = tabs.docs.get(tabs.active);
            if (buffer == null) loadDoc(tabs.active);
            else if (buffer.dirty()) {
                doneRefreshing();
                paint();
            } else loadDoc(tabs.active);
            return;
        }
        int request = ++generation;
        String path =
                tabs.mode.equals("changes")
                        ? "/api/workspace/changes?base=HEAD"
                        : !tabs.query.isEmpty()
                                ? "/api/workspace/search?limit=200&q=" + ArkClient.enc(tabs.query)
                                : "/api/workspace/tree?depth=1&path=" + ArkClient.enc(tabs.dir);
        Async.run(
                this,
                com.masteryip.arkstudio.ui.Async.get(api, path),
                result -> {
                    if (request != generation) return;
                    listing = result;
                    doneRefreshing();
                    paint();
                },
                e -> {
                    if (request == generation) showError(e);
                });
    }

    private void loadDoc(String id) {
        int request = ++generation;
        boolean unit = id.startsWith("unit:");
        String path = id.substring(id.indexOf(':') + 1);
        Async.run(
                this,
                () -> {
                    if (!unit) return api.get("/api/workspace/file?path=" + ArkClient.enc(path));
                    JSONObject node = api.get("/api/units/" + ArkClient.enc(path)).getJSONObject("unit");
                    if (vocabulary == null) {
                        try { vocabulary = api.get("/api/bootstrap").optJSONObject("vocabulary"); }
                        catch (ApiException ignored) { /* Existing values are still readable offline. */ }
                    }
                    return node.put("vocabulary", vocabulary);
                },
                data -> {
                    if (request != generation) return;
                    tabs.docs.put(id, new EditorBuffer(path, unit, data));
                    tabs.active = id;
                    doneRefreshing();
                    paint();
                },
                e -> {
                    if (request != generation) return;
                    if (!unit && (e.getStatus() == 415 || e.getStatus() == 413)) {
                        tabs.active = "";
                        reload();
                        startActivity(
                                WorkspaceFilesActivity.intent(this)
                                        .putExtra("path", path)
                                        .putExtra("preview", true));
                    } else {
                        doneRefreshing();
                        tabs.active = "";
                        paint();
                        toastError(e);
                    }
                });
    }

    private void activate(String id) {
        generation++;
        tabs.active = id;
        if (tabs.docs.containsKey(id)) paint();
        else loadDoc(id);
    }

    void replace(String initial) {
        EditorReplace.show(
                this,
                initial,
                paths -> {
                    for (String path : paths) {
                        String id = key(path, false);
                        EditorBuffer open = tabs.docs.get(id);
                        if (open != null && !open.dirty()) tabs.docs.remove(id);
                    }
                    reload();
                });
    }

    private void paint() {
        content.removeAllViews();
        LinearLayout tools = Ui.row(this);
        content.addView(tools);
        for (String mode : new String[] {"files", "changes"}) {
            String label =
                    getString(mode.equals("files") ? R.string.web_files : R.string.oe_changes);
            Button tab = action(
                    tools,
                    label,
                    tabs.active.isEmpty() && tabs.mode.equals(mode),
                    () -> {
                        tabs.active = "";
                        tabs.mode = mode;
                        tabs.query = "";
                        reload();
                    });
            tab.setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
        }
        Button more = Ui.button(this, "⋯", false, false);
        tools.addView(more, Ui.lp(Ui.dp(this, 48), Ui.WRAP));
        more.setMinWidth(0);
        more.setMinimumWidth(0);
        more.setContentDescription(getString(R.string.nav_more));
        more.setOnClickListener(v -> {
            ActionSheet.Builder sheet = ActionSheet.with(this).title(R.string.nav_more);
            if (!session.isReadOnly()) {
                sheet.add(ActionSheet.Item.of("replace", getString(R.string.er_replace),
                        0, 0, () -> replace(tabs.query)));
            }
            sheet.add(ActionSheet.Item.of("open_node", getString(R.string.oe_open_node),
                    0, 0, () -> startActivityForResult(NodeBrowserActivity.intent(this, "#/editor")
                            .putExtra(NodeBrowserActivity.PICK_FOR, ""), PICK)));
            sheet.show();
        });
        LinearLayout tabBar = tabs.docs.isEmpty() ? null : strip();
        for (Map.Entry<String, EditorBuffer> entry : tabs.docs.entrySet()) {
            String tabKey = entry.getKey();
            EditorBuffer b = entry.getValue();
            String label = (b.dirty() ? "• " : "") + (b.unit ? b.key : b.title);
            Button tabBtn = action(
                    tabBar,
                    label,
                    tabKey.equals(tabs.active),
                    () -> activate(tabKey));
            ActionSheet.bindLongPress(tabBtn, () -> showTabMenu(tabKey, b));
        }
        EditorBuffer doc = tabs.docs.get(tabs.active);
        if (doc != null) {
            document(doc);
            return;
        }
        titleView.setText(R.string.web_editor);
        if (listing == null) return;
        if (tabs.mode.equals("files")) {
            content.addView(Ui.heading(this, tabs.dir.isEmpty() ? session.projectName : tabs.dir));
            LinearLayout row = Ui.row(this);
            EditText field = Ui.input(this, getString(R.string.node_search), 1);
            field.setSingleLine();
            field.setText(tabs.query);
            Runnable find =
                    () -> {
                        tabs.query = field.getText().toString().trim();
                        reload();
                    };
            field.setOnEditorActionListener(
                    (v, id, e) -> {
                        find.run();
                        return true;
                    });
            row.addView(field, Ui.lp(0, Ui.WRAP, 1));
            action(row, getString(R.string.node_search_go), false, find);
            content.addView(row);
            LinearLayout files = strip();
            if (!tabs.dir.isEmpty())
                action(
                                files,
                                "↑",
                                false,
                                () -> {
                                    int slash = tabs.dir.lastIndexOf('/');
                                    tabs.dir = slash < 0 ? "" : tabs.dir.substring(0, slash);
                                    tabs.query = "";
                                    reload();
                                })
                        .setContentDescription(getString(R.string.oe_parent));
            if (!session.isReadOnly()) {
                action(files, getString(R.string.oe_new_file), false, () -> create(false));
                action(files, getString(R.string.oe_new_dir), false, () -> create(true));
            }
        }
        JSONArray items =
                listing.optJSONArray(
                        tabs.mode.equals("changes")
                                ? "files"
                                : tabs.query.isEmpty() ? "entries" : "results");
        if (items == null || items.length() == 0)
            content.addView(Ui.small(this, getString(R.string.node_no_results)));
        for (JSONObject item : rows(items)) {
            String path = text(item, "path");
            boolean dir = text(item, "type").equals("dir");
            String name =
                    tabs.query.isEmpty() && tabs.mode.equals("files")
                            ? item.optString("name", path)
                            : path;
            LinearLayout row = Ui.row(this);
            TextView nameView = Ui.body(this, name);
            nameView.setMinimumHeight(Ui.dp(this, 42));
            nameView.setGravity(android.view.Gravity.CENTER_VERTICAL);
            row.addView(nameView, Ui.lp(0, Ui.WRAP, 1));
            row.addView(Ui.small(this, dir ? "›" : text(item, "status")));
            Ui.clickable(
                    row,
                    v -> {
                        if (dir) {
                            tabs.dir = path;
                            tabs.query = "";
                            reload();
                        } else if (tabs.mode.equals("changes")) diff(path);
                        else openFile(path);
                    });
            ActionSheet.bindLongPress(row, () -> showFileRowMenu(path, dir, tabs.mode.equals("changes")));
            content.addView(row);
            content.addView(Ui.divider(this));
        }
        if (listing.optBoolean("truncated"))
            content.addView(Ui.small(this, getString(R.string.folder_truncated)));
    }

    private void showTabMenu(String tabKey, EditorBuffer b) {
        boolean hasOthers = tabs.docs.size() > 1;
        boolean hasSaved = false;
        for (EditorBuffer buf : tabs.docs.values()) {
            if (!buf.dirty() && !buf.saving) { hasSaved = true; break; }
        }
        ActionSheet.Builder sheet = ActionSheet.with(this)
                .title(b.unit ? b.title : b.key)
                .subtitle(b.unit ? b.key : "");
        sheet.add(ActionSheet.Item.of("close", getString(R.string.oe_close),
                R.drawable.ic_web_fold, 1, () -> confirmDiscard(b, () -> {
                    tabs.docs.remove(tabKey);
                    if (tabKey.equals(tabs.active)) tabs.active = "";
                    reload();
                })));
        sheet.add(ActionSheet.Item.of("close_others", getString(R.string.cm_close_other_tabs),
                R.drawable.ic_web_fold, 1, () -> closeTabs(key -> !key.equals(tabKey)))
                .withEnabled(hasOthers));
        sheet.add(ActionSheet.Item.of("close_saved", getString(R.string.cm_close_saved_tabs),
                R.drawable.ic_pulse_check, 1, () -> {
                    List<String> toRemove = new ArrayList<>();
                    for (Map.Entry<String, EditorBuffer> e : tabs.docs.entrySet()) {
                        if (!e.getValue().dirty() && !e.getValue().saving) toRemove.add(e.getKey());
                    }
                    for (String k : toRemove) tabs.docs.remove(k);
                    if (!tabs.docs.containsKey(tabs.active)) tabs.active = "";
                    reload();
                }).withEnabled(hasSaved));
        sheet.add(ActionSheet.Item.danger("close_all", getString(R.string.cm_close_all_tabs),
                R.drawable.ic_web_trash, 1, () -> closeTabs(k -> true)));
        sheet.add(ActionSheet.Item.of("copy", getString(b.unit ? R.string.ni_copy : R.string.run_copy_path),
                R.drawable.ic_web_copy, 2, () -> {
                    ActionSheet.copyToClipboard(this, b.unit ? "UID" : "Path", b.key);
                    toast(getString(R.string.cm_copied, b.key));
                }));
        if (b.unit) {
            sheet.add(ActionSheet.Item.of("details", getString(R.string.map_open_details),
                    R.drawable.ic_web_overview, 2,
                    com.masteryip.arkstudio.ui.Async.start(this, NodeActivity.intent(this, b.key))));
        }
        sheet.add(ActionSheet.Item.of("reload", getString(R.string.oe_reload),
                R.drawable.ic_web_refresh, 2, () -> confirmDiscard(b, () -> loadDoc(tabKey))));
        sheet.show();
    }

    private void closeTabs(java.util.function.Predicate<String> filter) {
        List<String> targets = new ArrayList<>();
        boolean anyDirty = false;
        for (Map.Entry<String, EditorBuffer> e : tabs.docs.entrySet()) {
            if (!filter.test(e.getKey())) continue;
            if (e.getValue().saving) return;
            if (e.getValue().dirty()) anyDirty = true;
            targets.add(e.getKey());
        }
        if (targets.isEmpty()) return;
        Runnable apply = () -> {
            for (String k : targets) tabs.docs.remove(k);
            if (!tabs.docs.containsKey(tabs.active)) tabs.active = "";
            reload();
        };
        if (!anyDirty) {
            apply.run();
            return;
        }
        new ArkDialogs.Platform(this)
                .setMessage(R.string.oe_discard)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(android.R.string.ok, (d, w) -> apply.run())
                .show();
    }

    private void showFileRowMenu(String path, boolean dir, boolean isDiffMode) {
        if (path == null || path.isEmpty()) return;
        ActionSheet.Builder sheet = ActionSheet.with(this).title(path);
        if (dir) {
            sheet.add(ActionSheet.Item.of("open_dir", getString(R.string.cm_open_folder),
                    R.drawable.ic_web_folder, 1, () -> {
                        tabs.dir = path;
                        tabs.query = "";
                        reload();
                    }));
        } else {
            sheet.add(ActionSheet.Item.of("open", getString(R.string.cm_open_in_editor),
                    R.drawable.ic_web_edit, 1, () -> openFile(path)));
            sheet.add(ActionSheet.Item.of("diff", getString(R.string.oe_diff),
                    R.drawable.ic_web_branch, 1, () -> diff(path)));
            if (!isDiffMode) {
                sheet.add(ActionSheet.Item.of("history", getString(R.string.rs_history),
                        R.drawable.ic_web_history, 1, () -> history(path)));
            }
        }
        sheet.add(ActionSheet.Item.of("copy_path", getString(R.string.run_copy_path),
                R.drawable.ic_web_copy, 2, () -> {
                    ActionSheet.copyToClipboard(this, "Path", path);
                    toast(getString(R.string.cm_copied, path));
                }));
        sheet.show();
    }

    private void openFile(String path) {
        String ext = path.toLowerCase(Locale.ROOT);
        if (ext.matches(".*\\.(png|jpe?g|webp|gif|bmp)$") || MediaActivity.isVideo(null, path)) {
            String url = api.url("/api/workspace/raw?path=" + ArkClient.enc(path));
            startActivity(
                    MediaActivity.intent(
                            this,
                            url,
                            path,
                            MediaActivity.isVideo(null, path) ? "video" : "image"));
            return;
        }
        activate(key(path, false));
    }

    private EditText sourceField;

    private LinearLayout activePreview;

    private void document(EditorBuffer b) {
        sourceField = null;
        activePreview = null;
        titleView.setText(R.string.web_editor);
        content.addView(Ui.small(this, b.key));
        boolean writable = !session.isReadOnly() && !b.readOnly;
        TextView status = Ui.small(this, "");
        content.addView(status);
        LinearLayout bar = strip();
        if (EditorOutline.supports(b.key,b.unit))
            action(bar, getString(R.string.ew_outline), false, () -> outline(b));
        if (b.unit) action(bar, getString(R.string.rs_history), false, () -> GraphNodeActions.history(this,b.key));
        Button save = action(bar, getString(R.string.oe_save), true, () -> save(b));
        if (b.unit)
            action(
                    bar,
                    getString(R.string.map_open_details),
                    false,
                    com.masteryip.arkstudio.ui.Async.start(this, NodeActivity.intent(this, b.key)));
        else {
            action(bar, getString(R.string.oe_diff), false, () -> diff(b.key));
            action(bar, getString(R.string.rs_history), false, () -> history(b.key));
        }
        action(
                bar,
                getString(R.string.oe_reload),
                false,
                () -> confirmDiscard(b, () -> loadDoc(tabs.active)));
        action(
                bar,
                getString(R.string.oe_close),
                false,
                () ->
                        confirmDiscard(
                                b,
                                () -> {
                                    tabs.docs.remove(tabs.active);
                                    tabs.active = "";
                                    reload();
                                }));
        Runnable flags =
                () -> {
                    status.setText(
                            !writable
                                    ? R.string.read_only_blocked
                                    : b.dirty() ? R.string.oe_dirty : R.string.oe_saved);
                    save.setEnabled(writable && !b.saving && b.dirty());
                };
        if (b.unit || b.key.toLowerCase(Locale.ROOT).matches(".*\\.(md|markdown)$")) {
            LinearLayout mode = Ui.row(this);
            content.addView(mode);
            action(mode, getString(R.string.oe_source), !b.preview && !b.split, () -> { b.preview = false; b.split = false; paint(); })
                    .setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
            action(mode, getString(R.string.oe_split), b.split, () -> { b.preview = false; b.split = true; paint(); })
                    .setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
            action(mode, getString(R.string.oe_preview), b.preview, () -> { b.preview = true; b.split = false; paint(); })
                    .setLayoutParams(Ui.lp(0, Ui.WRAP, 1));
        }
        if (b.unit) {
            EditText title = Ui.input(this, getString(R.string.rs_title), 1);
            title.setText(b.title);
            title.setEnabled(writable && !b.saving);
            watch(
                    title,
                    v -> {
                        b.title = v;
                        flags.run();
                    });
            content.addView(title);
        }
        if (b.unit) {
            EditorNodeFields.render(this, b, writable && !b.saving, flags);
        }
        if (b.preview) {
            activePreview = Ui.column(this);
            content.addView(activePreview);
            renderPreview(activePreview, b);
            flags.run();
            return;
        }
        EditText body = Ui.multiline(this, getString(R.string.body));
        sourceField = body;
        body.setMinLines(12);
        body.setTypeface(b.unit ? Ui.regular(this) : Typeface.MONOSPACE);
        body.setText(b.body);
        body.setEnabled(writable && !b.saving);
        if (!writable) body.setTextIsSelectable(true);
        watch(
                body,
                v -> {
                    b.body = v;
                    flags.run();
                });
        if (b.split) {
            LinearLayout panes = getResources().getConfiguration().screenWidthDp >= 600 ? Ui.row(this) : Ui.column(this);
            LinearLayout preview = Ui.column(this);
            activePreview = preview;
            boolean sideBySide = panes.getOrientation() == LinearLayout.HORIZONTAL;
            panes.addView(body, sideBySide ? Ui.lp(0, Ui.WRAP, 1) : Ui.lp(Ui.MATCH, Ui.WRAP));
            panes.addView(preview, sideBySide ? Ui.lp(0, Ui.WRAP, 1) : Ui.lp(Ui.MATCH, Ui.WRAP));
            content.addView(panes);
            Runnable render = () -> {
                if (!b.split || !b.equals(tabs.docs.get(tabs.active))) return;
                renderPreview(preview, b);
            };
            render.run();
            watch(body, value -> {
                preview.removeCallbacks(render);
                preview.postDelayed(render, 240);
            });
        } else content.addView(body);
        flags.run();
    }

    private void renderPreview(LinearLayout preview, EditorBuffer buffer) {
        preview.removeAllViews();
        List<EditorOutline> entries = EditorOutline.read(buffer.key, buffer.unit, buffer.body);
        int first = entries.isEmpty() ? buffer.body.length() : entries.get(0).offset;
        appendMarkdown(preview, buffer.body.substring(0, first));
        int hiddenBelow = Integer.MAX_VALUE;
        for (int i = 0; i < entries.size(); i++) {
            EditorOutline heading = entries.get(i);
            if (heading.level > hiddenBelow) continue;
            boolean collapsed = buffer.collapsedOutline.contains(heading.line);
            hiddenBelow = collapsed ? heading.level : Integer.MAX_VALUE;
            TextView title = Ui.label(this, (collapsed ? "▸ " : "▾ ") + heading.label,
                    Math.max(16, 24 - heading.level * 2), Ui.text(this), true);
            title.setMinHeight(Ui.dp(this, 44));
            title.setGravity(android.view.Gravity.CENTER_VERTICAL);
            title.setContentDescription(getString(collapsed ? R.string.ew_expand : R.string.ew_collapse, heading.label));
            Ui.clickable(title, v -> {
                if (collapsed) buffer.collapsedOutline.remove(heading.line);
                else buffer.collapsedOutline.add(heading.line);
                renderPreview(preview, buffer);
            });
            preview.addView(title);
            if (!collapsed) {
                int end = i + 1 < entries.size() ? entries.get(i + 1).offset : buffer.body.length();
                appendMarkdown(preview, buffer.body.substring(heading.bodyStart, end));
            }
        }
    }

    private void appendMarkdown(LinearLayout preview, String markdown) {
        if (!markdown.trim().isEmpty()) preview.addView(MarkdownView.render(this, markdown, href -> Links.open(this, href)));
    }

    boolean hasDraft(String uid) {
        EditorBuffer buffer = tabs.docs.get(key(uid, true));
        return buffer != null && (buffer.dirty() || buffer.saving);
    }

    private void outline(EditorBuffer buffer) {
        List<EditorOutline> entries = EditorOutline.read(buffer.key, buffer.unit, buffer.body);
        if (entries.isEmpty()) {
            new ArkDialogs.Platform(this).setTitle(R.string.ew_outline).setMessage(R.string.ew_no_outline)
                    .setPositiveButton(android.R.string.ok, null).show();
            return;
        }
        ScrollView pane = new ScrollView(this);
        LinearLayout lines = Ui.column(this);
        pane.addView(lines);
        AlertDialog dialog = new ArkDialogs.Platform(this).setTitle(R.string.ew_outline)
                .setView(pane).setNegativeButton(android.R.string.cancel, null).create();
        paintOutline(lines, entries, buffer, dialog);
        dialog.show();
    }

    private void paintOutline(LinearLayout lines, List<EditorOutline> entries,
                              EditorBuffer buffer, AlertDialog dialog) {
        lines.removeAllViews();
        int hiddenBelow = Integer.MAX_VALUE;
        for (int i = 0; i < entries.size(); i++) {
            EditorOutline item = entries.get(i);
            if (item.level > hiddenBelow) continue;
            hiddenBelow = Integer.MAX_VALUE;
            boolean parent = buffer.unit || buffer.key.toLowerCase(Locale.ROOT).matches(".*\\.(md|markdown)$")
                    || (i + 1 < entries.size() && entries.get(i + 1).level > item.level);
            boolean collapsed = parent && buffer.collapsedOutline.contains(item.line);
            if (collapsed) hiddenBelow = item.level;
            LinearLayout row = Ui.row(this);
            row.setPaddingRelative(Ui.dp(this, 8 * Math.min(item.level, 7)), 0, 0, 0);
            if (parent) {
                Button fold = Ui.button(this, collapsed ? "▸" : "▾", false, false);
                fold.setContentDescription(getString(collapsed ? R.string.ew_expand : R.string.ew_collapse, item.label));
                fold.setOnClickListener(v -> {
                    if (collapsed) buffer.collapsedOutline.remove(item.line);
                    else buffer.collapsedOutline.add(item.line);
                    paintOutline(lines, entries, buffer, dialog);
                    if (activePreview != null) renderPreview(activePreview, buffer);
                });
                row.addView(fold, Ui.lp(Ui.dp(this, 48), Ui.dp(this, 48)));
            }
            Button label = Ui.button(this, item.label + "  ·  " + getString(R.string.ew_line, item.line), false, false);
            label.setGravity(android.view.Gravity.START | android.view.Gravity.CENTER_VERTICAL);
            label.setOnClickListener(v -> { dialog.dismiss(); jumpToOutline(buffer, item.offset); });
            row.addView(label, Ui.lp(0, Ui.WRAP, 1));
            lines.addView(row);
        }
    }

    private void jumpToOutline(EditorBuffer buffer, int position) {
        if (sourceField == null) { buffer.preview = false; paint(); }
        EditText field = sourceField;
        if (field == null) return;
        int offset = Math.min(position, field.length());
        field.requestFocus();
        field.setSelection(offset);
        field.post(() -> {
            android.text.Layout layout = field.getLayout();
            if (layout == null) return;
            int line = layout.getLineForOffset(offset);
            field.requestRectangleOnScreen(new android.graphics.Rect(0, layout.getLineTop(line),
                    field.getWidth(), layout.getLineBottom(line) + field.getCompoundPaddingTop()), false);
        });
    }

    private static void watch(EditText field, java.util.function.Consumer<String> changed) {
        field.addTextChangedListener(
                new TextWatcher() {
                    @Override
                    public void beforeTextChanged(
                            CharSequence s, int start, int count, int after) {}

                    @Override
                    public void onTextChanged(CharSequence s, int start, int before, int count) {
                        changed.accept(s.toString());
                    }

                    @Override
                    public void afterTextChanged(Editable s) {}
                });
    }

    private void save(EditorBuffer b) {
        if (b.saving || !b.dirty() || session.isReadOnly() || b.readOnly) return;
        if (b.unit && b.title.trim().isEmpty()) {
            toast(getString(R.string.rs_title));
            return;
        }
        final JSONObject patch;
        try {
            patch = b.patch();
        } catch (JSONException e) {
            toast(e.getMessage());
            return;
        }
        String savedTitle = b.title, savedBody = b.body;
        b.saving = true;
        paint();
        Async.run(
                this,
                () -> {
                    if (!b.unit) return api.post("/api/workspace/file", patch);
                    String path = "/api/units/" + ArkClient.enc(b.key);
                    if (!b.fields.equals(b.originalFields)
                            && b.metadataConflict(api.get(path).getJSONObject("unit")))
                        throw new ApiException(409, "unit_changed", getString(R.string.oe_conflict));
                    return api.patch(path, patch);
                },
                data -> {
                    b.saving = false;
                    b.saved(data, savedTitle, savedBody);
                    paint();
                },
                e -> {
                    b.saving = false;
                    paint();
                    if (e.getStatus() == 409)
                        new ArkDialogs.Platform(this)
                                .setTitle(R.string.oe_conflict)
                                .setMessage(R.string.oe_conflict_hint)
                                .setNegativeButton(R.string.oe_keep, null)
                                .setPositiveButton(
                                        R.string.oe_reload, (d, w) -> loadDoc(key(b.key, b.unit)))
                                .show();
                    else toastError(e);
                });
    }

    private void confirmDiscard(EditorBuffer b, Runnable confirmed) {
        if (b.saving) return;
        if (!b.dirty()) {
            confirmed.run();
            return;
        }
        new ArkDialogs.Platform(this)
                .setMessage(R.string.oe_discard)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(android.R.string.ok, (d, w) -> confirmed.run())
                .show();
    }

    @Override
    boolean reopenActiveWorkspace() {
        return true;
    }

    @Override
    protected String workspaceWebRoute() {
        return com.masteryip.arkstudio.model.WebRoutes.EDITOR;
    }

    @Override
    void leaveWorkspace(Runnable navigate) {
        if (tabs != null && tabs.docs.values().stream().anyMatch(b -> b.saving)) return;
        if (tabs == null || tabs.docs.values().stream().noneMatch(EditorBuffer::dirty)) {
            navigate.run();
            return;
        }
        new ArkDialogs.Platform(this)
                .setMessage(R.string.oe_discard)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(android.R.string.ok, (d, w) -> {
                    tabs.docs.clear();
                    navigate.run();
                }).show();
    }

    @Override
    public void finish() {
        leaveWorkspace(super::finish);
    }

    private void create(boolean directory) {
        EditText field = Ui.input(this, getString(R.string.field_title), 1);
        new ArkDialogs.Platform(this)
                .setTitle(directory ? R.string.oe_new_dir : R.string.oe_new_file)
                .setView(field)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(
                        android.R.string.ok,
                        (d, w) -> {
                            String name = field.getText().toString().trim();
                            if (name.isEmpty()) return;
                            String path = tabs.dir.isEmpty() ? name : tabs.dir + "/" + name;
                            call(
                                    () ->
                                            api.post(
                                                    "/api/workspace/create",
                                                    new JSONObject()
                                                            .put("path", path)
                                                            .put(
                                                                    "type",
                                                                    directory ? "dir" : "file")),
                                    result -> {
                                        if (directory) {
                                            tabs.dir = path;
                                            reload();
                                        } else openFile(path);
                                    });
                        })
                .show();
    }

    private void diff(String path) {
        diff(path, "HEAD");
    }

    private void diff(String path, String base) {
        call(
                com.masteryip.arkstudio.ui.Async.get(api, "/api/workspace/diff?base=" + ArkClient.enc(base) + "&path=" + ArkClient.enc(path)),
                r ->
                        reader(
                                path,
                                r.optString("diff").isEmpty()
                                        ? getString(R.string.oe_no_diff)
                                        : r.optString("diff"),
                                () -> openFile(path)));
    }

    private void history(String path) {
        call(
                com.masteryip.arkstudio.ui.Async.get(api, "/api/workspace/timeline?path=" + ArkClient.enc(path) + "&limit=100"),
                r -> {
                    List<JSONObject> entries = rows(r.optJSONArray("entries"));
                    if (entries.isEmpty()) {
                        toast(getString(R.string.node_no_results));
                        return;
                    }
                    String[] labels = new String[entries.size()];
                    for (int i = 0; i < labels.length; i++)
                        labels[i] =
                                text(entries.get(i), "short")
                                        + "  "
                                        + text(entries.get(i), "subject");
                    ActionSheet.pick(
                            this,
                            R.string.rs_history,
                            labels,
                            i -> version(path, entries.get(i), labels[i]));
                });
    }

    private void version(String path, JSONObject entry, String title) {
        String rev = text(entry, "rev");
        String historicalPath = entry.optString("path", path);
        LinearLayout actions = Ui.column(this);
        String info = text(entry, "author") + "  " + text(entry, "time");
        actions.addView(Ui.small(this, info));
        if (!historicalPath.equals(path)) actions.addView(Ui.small(this, historicalPath));
        AlertDialog dialog = new ArkDialogs.Platform(this).setTitle(title).setView(actions)
                .setNegativeButton(android.R.string.cancel, null).create();
        boolean inside = entry.optBoolean("inside", true);
        action(actions, getString(R.string.ew_open_version), false, () -> {
            dialog.dismiss();
            call(com.masteryip.arkstudio.ui.Async.get(api, "/api/workspace/show?path=" + ArkClient.enc(historicalPath)
                            + "&rev=" + ArkClient.enc(rev)),
                    snapshot -> reader(title, text(snapshot, "content"), null));
        }).setEnabled(inside);
        action(actions, getString(R.string.ew_compare), false, () -> {
            dialog.dismiss();
            diff(path, rev);
        }).setEnabled(inside);
        action(actions, getString(R.string.ew_copy_hash), false, () -> {
            ((android.content.ClipboardManager)getSystemService(CLIPBOARD_SERVICE))
                    .setPrimaryClip(android.content.ClipData.newPlainText("", rev));
            dialog.dismiss();
        });
        dialog.show();
    }

    private void reader(String title, String body, Runnable open) {
        ScrollView scroll = new ScrollView(this);
        TextView text = Ui.body(this, body);
        text.setTypeface(Typeface.MONOSPACE);
        text.setTextIsSelectable(true);
        scroll.addView(text);
        AlertDialog.Builder dialog =
                new ArkDialogs.Platform(this)
                        .setTitle(title)
                        .setView(scroll)
                        .setPositiveButton(android.R.string.ok, null);
        if (open != null) dialog.setNeutralButton(R.string.open, (d, w) -> open.run());
        dialog.show();
    }

    private LinearLayout strip() {
        HorizontalScrollView scroller = new HorizontalScrollView(this);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(this);
        scroller.addView(row);
        content.addView(scroller);
        return row;
    }

    private Button action(LinearLayout row, String text, boolean selected, Runnable click) {
        Button b = Ui.segment(this, text, selected);
        b.setSelected(selected);
        b.setOnClickListener(com.masteryip.arkstudio.ui.Async.click(click));
        row.addView(b);
        return b;
    }

    @Override
    protected void onActivityResult(int code, int result, Intent intent) {
        super.onActivityResult(code, result, intent);
        if (code == PICK && result == RESULT_OK && intent != null && intent.hasExtra("uid"))
            activate(key(intent.getStringExtra("uid"), true));
    }
}
