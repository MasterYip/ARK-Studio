package com.masteryip.arkstudio;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.Board;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Modern bottom action sheet for ARK units — mobile equivalent of Desktop Web's right-click
 * {@code unit-menu.js} menu, shared across inspector headers, Needs You, Tasks, Research, and links.
 */
final class NodeMenu {
    private NodeMenu() {}

    static void attach(BaseActivity a, View row, JSONObject unit) {
        row.setOnLongClickListener(v -> {
            show(a, v, unit, true);
            return true;
        });
    }

    static void show(BaseActivity a, View anchor, JSONObject unit, boolean offerDetails) {
        String uid = ResearchModel.text(unit, "uid");
        if (uid.isEmpty()) return;
        String type = unit.optString("type", "");
        String status = unit.optString("status", "");
        String title = unit.optString("title", uid);

        AppCompatDialog sheet = new AppCompatDialog(a);
        sheet.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout container = Ui.column(a);
        boolean phoneSheet = a.getResources().getDisplayMetrics().widthPixels < Ui.dp(a, 600);
        if (phoneSheet) {
            android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
            bg.setColor(Ui.color(a, R.color.ark_modal));
            float r = Ui.dp(a, 20);
            bg.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
            bg.setStroke(Math.max(1, Ui.dp(a, 1) / 2), Ui.border(a));
            container.setBackground(bg);
            container.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 18));
        } else {
            container.setBackground(Ui.rounded(Ui.color(a, R.color.ark_modal), Ui.border(a), a, 18));
            container.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 14));
        }

        // Drag handle
        View grip = new View(a);
        grip.setBackground(Ui.rounded(Ui.border(a), 0, a, 8));
        LinearLayout.LayoutParams gripLp = Ui.lp(Ui.dp(a, 36), Ui.dp(a, 4));
        gripLp.gravity = Gravity.CENTER_HORIZONTAL;
        gripLp.setMargins(0, Ui.dp(a, 2), 0, Ui.dp(a, 10));
        container.addView(grip, gripLp);

        // Node identity header
        LinearLayout idRow = Ui.row(a);
        if (!type.isEmpty()) {
            idRow.addView(Ui.chip(a, Labels.of(a, type), Ui.typeColor(a, type), Ui.typeSoft(a, type)));
        }
        TextView uidChip = Ui.chip(a, uid, Ui.muted(a), Ui.codeBg(a));
        uidChip.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
        idRow.addView(uidChip);
        if (!status.isEmpty()) {
            idRow.addView(Ui.chip(a, "● " + TasksPage.statusLabel(a, status),
                    Ui.statusColor(a, status), Ui.statusSoft(a, status)));
        }
        container.addView(idRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 4, 0, 4, 4));
        if (!title.isEmpty() && !title.equals(uid)) {
            TextView titleView = Ui.oneLine(Ui.label(a, title, 14, Ui.text(a), true));
            container.addView(titleView, Ui.margins(a, Ui.MATCH, Ui.WRAP, 4, 0, 4, 8));
        }
        container.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 0, 2, 0, 4));

        ScrollView scroll = new ScrollView(a);
        LinearLayout items = Ui.column(a);
        scroll.addView(items);
        container.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (offerDetails) {
            addRow(a, items, sheet, R.drawable.ic_web_overview, R.string.ni_details, false, () ->
                    a.startActivity("task".equals(type) ? TaskActivity.intent(a, uid) : NodeActivity.intent(a, uid)));
        }
        addRow(a, items, sheet, R.drawable.ic_web_edit, R.string.web_editor, false,
                () -> a.startActivity(EditorActivity.unit(a, uid)));
        addRow(a, items, sheet, R.drawable.ic_web_map, R.string.ni_locate, false,
                () -> {
                    a.startActivity(WorkspaceMapActivity.open(a).putExtra("locate", uid));
                    a.overridePendingTransition(0, 0);
                });
        addRow(a, items, sheet, R.drawable.ic_web_history, R.string.rs_history, false,
                () -> GraphNodeActions.history(a, uid));

        if (!a.session.isReadOnly()) {
            items.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 4, 4, 4, 4));
            addRow(a, items, sheet, R.drawable.ic_pulse_check, R.string.change_status, false,
                    () -> chooseStatus(a, uid, status));
            if ("task".equals(type)) {
                addRow(a, items, sheet, R.drawable.ic_web_play, R.string.board_dispatch_session, false,
                        () -> new SessionDialogs(a).launch(uid));
            }
            addRow(a, items, sheet, R.drawable.ic_web_tag, R.string.prefs_markers, false,
                    () -> NodeMarkers.choose(a, uid));
            addRow(a, items, sheet, R.drawable.ic_web_user, R.string.oe_assignee, false,
                    () -> assign(a, uid));
            addRow(a, items, sheet, R.drawable.ic_web_layers, R.string.ni_add_topic, false,
                    () -> NodeTopics.choose(a, uid));
        }

        items.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 4, 4, 4, 4));
        addRow(a, items, sheet, R.drawable.ic_web_download, R.string.graph_export_bundle, false, () ->
                new ArkDialogs.Platform(a)
                        .setTitle(R.string.graph_export_bundle)
                        .setItems(new String[]{a.getString(R.string.ni_bundle_node),
                                a.getString(R.string.ni_bundle_neighbors)}, (d, depth) ->
                                GraphNodeActions.export(a, Collections.singletonList(uid), depth))
                        .setNegativeButton(R.string.cancel, null).show());
        addRow(a, items, sheet, R.drawable.ic_web_copy, R.string.ni_copy, false, () -> {
            ClipboardManager clipboard = (ClipboardManager) a.getSystemService(BaseActivity.CLIPBOARD_SERVICE);
            if (clipboard != null) clipboard.setPrimaryClip(ClipData.newPlainText("UID", uid));
            a.toast(a.getString(R.string.ni_copied_uid, uid));
        });

        if (!a.session.isReadOnly()) {
            items.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 4, 4, 4, 4));
            addRow(a, items, sheet, R.drawable.ic_web_trash, R.string.ni_trash, true, () ->
                    new ArkDialogs.Platform(a)
                            .setTitle(R.string.ni_trash)
                            .setMessage(a.getString(R.string.ni_trash_question, uid))
                            .setNegativeButton(R.string.cancel, null)
                            .setPositiveButton(R.string.ni_trash, (d, w) ->
                                    a.call(() -> a.api.post("/api/units/" + ArkClient.enc(uid) + "/archive",
                                            new JSONObject()), ok -> {
                                        if (!offerDetails) a.finish();
                                        else a.reload();
                                    }))
                            .show());
        }

        sheet.setContentView(container);
        sheet.setCanceledOnTouchOutside(true);
        if (sheet.getWindow() != null) sheet.getWindow().setWindowAnimations(0);
        sheet.show();
        Window window = sheet.getWindow();
        if (window != null) {
            int width = a.getResources().getDisplayMetrics().widthPixels;
            window.setLayout(Math.min(width, Ui.dp(a, 500)), WindowManager.LayoutParams.WRAP_CONTENT);
            window.setGravity(width < Ui.dp(a, 600) ? Gravity.BOTTOM : Gravity.CENTER);
            window.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
        }
    }

    private static void addRow(BaseActivity a, LinearLayout list, AppCompatDialog sheet,
                               int iconRes, int labelRes, boolean danger, Runnable action) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(Ui.dp(a, 44));
        row.setPadding(Ui.dp(a, 8), Ui.dp(a, 6), Ui.dp(a, 8), Ui.dp(a, 6));
        row.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 8));
        ImageView icon = new ImageView(a);
        icon.setImageResource(iconRes);
        icon.setColorFilter(danger ? Ui.danger(a) : Ui.muted(a));
        row.addView(icon, Ui.margins(a, Ui.dp(a, 18), Ui.dp(a, 18), 0, 0, 12, 0));
        TextView label = Ui.mediumLabel(a, a.getString(labelRes), 14, danger ? Ui.danger(a) : Ui.text(a));
        row.addView(label, Ui.lp(0, Ui.WRAP, 1));
        Ui.clickable(row, v -> {
            sheet.dismiss();
            action.run();
        });
        list.addView(row);
    }

    private static void chooseStatus(BaseActivity a, String uid, String current) {
        String[] labels = new String[Board.STATUSES.size()];
        int checked = -1;
        for (int i = 0; i < labels.length; i++) {
            labels[i] = TasksPage.statusLabel(a, Board.STATUSES.get(i));
            if (Board.STATUSES.get(i).equals(current)) checked = i;
        }
        new ArkDialogs.Platform(a)
                .setTitle(R.string.change_status)
                .setSingleChoiceItems(labels, checked, (d, which) -> {
                    d.dismiss();
                    String next = Board.STATUSES.get(which);
                    if (!next.equals(current)) {
                        a.call(() -> a.api.patch("/api/units/" + ArkClient.enc(uid),
                                new JSONObject().put("status", next)), result -> {
                            a.toast(a.getString(R.string.status_changed, TasksPage.statusLabel(a, next)));
                            a.reload();
                        });
                    }
                })
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    private static void assign(BaseActivity a, String uid) {
        String path = "/api/units/" + ArkClient.enc(uid);
        a.call(() -> new JSONObject().put("member", a.api.getFresh(path).getJSONObject("unit"))
                .put("directory", a.api.get("/api/project/assignees")), values -> {
            JSONObject unit = values.optJSONObject("member");
            String current = ResearchModel.text(unit, "assignee");
            List<String> names = new ArrayList<>(), labels = new ArrayList<>();
            names.add("");
            labels.add(a.getString(R.string.oe_unassigned));
            for (JSONObject account : ResearchModel.rows(values.optJSONObject("directory").optJSONArray("users"))) {
                String name = ResearchModel.text(account, "username");
                if (name.isEmpty()) continue;
                names.add(name);
                String display = ResearchModel.text(account, "display_name");
                labels.add(display.isEmpty() || display.equals(name) ? name : display + " (" + name + ")");
            }
            new ArkDialogs.Platform(a).setTitle(R.string.oe_assignee)
                    .setSingleChoiceItems(labels.toArray(new String[0]), names.indexOf(current), (d, index) -> {
                        d.dismiss();
                        String next = names.get(index);
                        if (!current.equals(next)) a.call(() -> a.api.patch(path, new JSONObject()
                                .put("assignee", next.isEmpty() ? JSONObject.NULL : next)), result -> a.reload());
                    }).setNegativeButton(R.string.cancel, null).show();
        });
    }
}
