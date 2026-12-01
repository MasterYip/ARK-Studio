package com.masteryip.arkstudio;

import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatActivity;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowInsetsCompat;
import java.util.function.IntConsumer;
import androidx.swiperefreshlayout.widget.SwipeRefreshLayout;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.ServerEntry;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Shared frame for signed-in native screens: top bar, pull-to-refresh content
 * and loading/offline/error states with Retry. Leaves to the server list when
 * the device token is revoked or missing.
 */
public abstract class BaseActivity extends AppCompatActivity {
    protected AccountSession session;
    protected ArkClient api;
    protected LinearLayout root;
    protected LinearLayout topBar;
    protected TextView titleView;
    private LinearLayout titles;
    private HorizontalScrollView workspaceTabs;
    private MobileWorkspaceBar.Workspace workspace;
    protected MobileWorkspaceBar workspaceBar;
    private ImageView projectButton;
    private TextView accountButton;
    protected TextView subtitleView;
    protected LinearLayout actions;
    protected SwipeRefreshLayout refresher;
    protected ScrollView scroll;
    protected LinearLayout content;
    protected FrameLayout stage;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        session = Accounts.active(this);
        if (session == null) {
            if (needsSession()) toServers(null);
            return;
        }
        api = Accounts.client(session);
    }

    /** Screens that work without a signed-in server (settings) return {@code false}. */
    protected boolean needsSession() {
        return true;
    }

    protected boolean ready() {
        return (session != null || !needsSession()) && !isFinishing();
    }

    protected void buildWorkspaceFrame(CharSequence title, MobileWorkspaceBar.Workspace current) {
        workspace = current;
        buildFrame(title, false);
    }

    /** Builds the frame; {@code back} shows the up arrow. */
    protected void buildFrame(CharSequence title, boolean back) {
        root = Ui.column(this);
        root.setBackgroundColor(Ui.bg(this));
        topBar = Ui.row(this);
        topBar.setBackgroundColor(Ui.color(this, R.color.ark_bar));
        topBar.setPadding(Ui.dp(this, back || workspace != null ? 4 : 8), Ui.dp(this, 3), Ui.dp(this, 6), Ui.dp(this, 3));
        topBar.setMinimumHeight(Ui.dp(this, 54));
        if (back) {
            TextView up = Ui.label(this, "‹", 30, Ui.text(this), false);
            up.setGravity(Gravity.CENTER);
            up.setContentDescription(getString(R.string.back));
            Ui.clickable(up, v -> finish());
            topBar.addView(up, Ui.lp(Ui.dp(this, 44), Ui.dp(this, 44)));
        }
        if (workspace != null) {
            projectButton = new ImageView(this);
            projectButton.setImageResource(R.drawable.ic_ark_prism);
            int inset = Ui.dp(this, 7);
            projectButton.setPadding(inset, inset, inset, inset);
            Ui.clickable(projectButton, v -> openProjectSwitcher());
            topBar.addView(projectButton, Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));
        }
        titles = Ui.column(this);
        titleView = Ui.oneLine(Ui.label(this, title, 16, Ui.text(this), true));
        subtitleView = Ui.oneLine(Ui.small(this, ""));
        subtitleView.setVisibility(View.GONE);
        titles.addView(titleView);
        titles.addView(subtitleView);
        topBar.addView(titles, Ui.lp(0, Ui.WRAP, 1));
        if (workspace != null) {
            workspaceTabs = new HorizontalScrollView(this);
            workspaceTabs.setHorizontalScrollBarEnabled(false);
            workspaceTabs.setVisibility(View.GONE);
            topBar.addView(workspaceTabs, Ui.lp(0, Ui.WRAP, 1));
        }
        actions = Ui.row(this);
        topBar.addView(actions);
        root.addView(topBar, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(Ui.divider(this));

        stage = new FrameLayout(this);
        refresher = new SwipeRefreshLayout(this);
        refresher.setColorSchemeColors(Ui.accent(this));
        refresher.setProgressBackgroundColorSchemeColor(Ui.cardColor(this));
        refresher.setOnRefreshListener(this::reload);
        scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        content = Ui.column(this);
        content.setPadding(Ui.dp(this, 14), Ui.dp(this, 8), Ui.dp(this, 14), Ui.dp(this, 24));
        scroll.addView(content, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        refresher.addView(scroll);
        stage.addView(refresher, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        root.addView(stage, Ui.lp(Ui.MATCH, 0, 1));
        if (workspace == null) {
            setContentView(root);
            return;
        }
        LinearLayout outer = Ui.column(this);
        outer.addView(root, Ui.lp(Ui.MATCH, 0, 1));
        LinearLayout navigation = Ui.column(this);
        navigation.addView(Ui.divider(this));
        workspaceBar = new MobileWorkspaceBar(this, workspace);
        navigation.addView(workspaceBar);
        outer.addView(navigation);
        ViewCompat.setOnApplyWindowInsetsListener(outer, (view, insets) -> {
            navigation.setVisibility(insets.isVisible(WindowInsetsCompat.Type.ime()) ? View.GONE : View.VISIBLE);
            return insets;
        });
        setContentView(outer);
        addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> reload());
        addIconAction(R.drawable.ic_web_inbox, getString(R.string.status_inbox), v -> showInbox());
        addIconAction(R.drawable.ic_web_overview, getString(R.string.shell_my_board), v -> openWeb("#/myboard"));
        accountButton = Ui.label(this, "", 11, android.graphics.Color.WHITE, true);
        accountButton.setGravity(Gravity.CENTER);
        FrameLayout accountAction = new FrameLayout(this);
        accountAction.setContentDescription(getString(R.string.account));
        accountAction.addView(accountButton, new FrameLayout.LayoutParams(Ui.dp(this, 26), Ui.dp(this, 26),
                Gravity.CENTER));
        Ui.clickable(accountAction, v -> showAccountMenu());
        actions.addView(accountAction, Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));
        updateAccountHeader();
    }

    protected void updateAccountHeader() {
        if (accountButton == null || session == null) return;
        String user = MainActivity.displayUser(session);
        String[] words = user.split("[\\s._@+\\-]+");
        String initials;
        if (words.length > 1 && !words[0].isEmpty()) {
            initials = new String(Character.toChars(words[0].codePointAt(0)))
                    + new String(Character.toChars(words[1].codePointAt(0)));
        } else {
            int length = user.codePointCount(0, user.length());
            int count = user.matches(".*[㐀-鿿].*") ? 1 : 2;
            initials = user.substring(0, user.offsetByCodePoints(0, Math.min(length, count)));
        }
        accountButton.setText(initials.toUpperCase(java.util.Locale.ROOT));
        int hue = user.toLowerCase(java.util.Locale.ROOT).codePoints().reduce(0, (n, ch) -> (31 * n + ch) % 360);
        int fill = androidx.core.graphics.ColorUtils.HSLToColor(new float[]{hue, .55f, .45f});
        accountButton.setBackground(Ui.rounded(fill, 0, this, 16));
        projectButton.setContentDescription(getString(R.string.shell_projects) + " · " + session.projectName);
    }

    protected String workspaceWebRoute() {
        if (workspace == MobileWorkspaceBar.Workspace.ASSISTANT) return WebRoutes.ASSISTANT;
        if (workspace == MobileWorkspaceBar.Workspace.MAP) return WebRoutes.MAP;
        return WebRoutes.HOME;
    }

    private void showAccountMenu() {
        String[] labels = {getString(R.string.web_settings), getString(R.string.web_short)};
        new androidx.appcompat.app.AlertDialog.Builder(this).setTitle(MainActivity.displayUser(session))
                .setItems(labels, (dialog, which) -> {
                    if (which == 1) openWeb(workspaceWebRoute());
                    else if (this instanceof ShellActivity) ((ShellActivity) this).select(ShellActivity.TAB_MORE);
                    else startActivity(ShellActivity.intent(this, ShellActivity.TAB_MORE));
                }).show();
    }

    protected void openProjectSwitcher() {
        startActivity(ShellActivity.projectSwitcher(this));
    }

    private void showInbox() {
        call(() -> api.get("/api/inbox"), data -> {
            org.json.JSONArray items = data.optJSONArray("items");
            androidx.appcompat.app.AlertDialog.Builder dialog = new androidx.appcompat.app.AlertDialog.Builder(this)
                    .setTitle(R.string.status_inbox).setNegativeButton(android.R.string.cancel, null);
            if (items == null || items.length() == 0) {
                dialog.setMessage(R.string.shell_empty_inbox);
            } else {
                String[] labels = new String[items.length()];
                for (int i = 0; i < labels.length; i++) {
                    org.json.JSONObject item = items.optJSONObject(i);
                    labels[i] = item == null ? "" : item.optString("title");
                }
                dialog.setItems(labels, (ignored, index) -> {
                    org.json.JSONObject item = items.optJSONObject(index);
                    if (item != null) new androidx.appcompat.app.AlertDialog.Builder(this).setTitle(labels[index])
                            .setMessage(item.optString("body")).setPositiveButton(android.R.string.ok, null).show();
                });
            }
            dialog.show();
        });
    }

    protected void setWorkspaceTabs(int[] labels, int selected, IntConsumer onSelect) {
        workspaceTabs.removeAllViews();
        titles.setVisibility(labels == null ? View.VISIBLE : View.GONE);
        workspaceTabs.setVisibility(labels == null ? View.GONE : View.VISIBLE);
        if (labels == null) return;
        LinearLayout row = Ui.row(this);
        workspaceTabs.addView(row);
        for (int i = 0; i < labels.length; i++) {
            final int index = i;
            boolean active = selected == i;
            TextView chip = Ui.oneLine(Ui.label(this, getString(labels[i]), 13.5f,
                    active ? Ui.color(this, R.color.ark_link) : Ui.muted(this), true));
            chip.setGravity(Gravity.CENTER);
            chip.setPadding(Ui.dp(this, 9), 0, Ui.dp(this, 9), 0);
            chip.setBackground(Ui.rounded(active ? Ui.color(this, R.color.ark_accent_soft)
                    : android.graphics.Color.TRANSPARENT, 0, this, 18));
            chip.setSelected(active);
            Ui.clickable(chip, v -> onSelect.accept(index));
            row.addView(chip, Ui.lp(Ui.WRAP, Ui.dp(this, 36)));
            if (active) chip.post(() -> {
                int middle = (chip.getLeft() + chip.getRight()) / 2;
                workspaceTabs.scrollTo(Math.max(0, middle - workspaceTabs.getWidth() / 2), 0);
            });
        }
    }

    protected void setSubtitle(CharSequence text) {
        if (subtitleView == null) return;
        subtitleView.setText(text);
        subtitleView.setVisibility(text == null || text.length() == 0 ? View.GONE : View.VISIBLE);
    }

    protected TextView addAction(CharSequence label, View.OnClickListener listener) {
        TextView action = Ui.label(this, label, 14, Ui.accent(this), true);
        action.setGravity(Gravity.CENTER);
        action.setPadding(Ui.dp(this, 10), Ui.dp(this, 8), Ui.dp(this, 10), Ui.dp(this, 8));
        Ui.clickable(action, listener);
        actions.addView(action);
        return action;
    }

    protected ImageView addIconAction(int icon, CharSequence description, View.OnClickListener listener) {
        ImageView view = new ImageView(this);
        view.setImageResource(icon);
        view.setColorFilter(workspace == null ? Ui.text(this) : Ui.muted(this));
        view.setContentDescription(description);
        int inset = Ui.dp(this, workspace == null ? 10 : 12);
        view.setPadding(inset, inset, inset, inset);
        Ui.clickable(view, listener);
        int size = Ui.dp(this, workspace == null ? 44 : 42);
        actions.addView(view, Ui.lp(size, size));
        return view;
    }

    /** Pull-to-refresh / Retry target. */
    protected abstract void reload();

    protected void showLoading() {
        content.removeAllViews();
        TextView loading = Ui.small(this, getString(R.string.loading));
        loading.setGravity(Gravity.CENTER);
        loading.setPadding(0, Ui.dp(this, 48), 0, 0);
        content.addView(loading, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    protected void doneRefreshing() {
        if (refresher != null) refresher.setRefreshing(false);
    }

    /** Offline / error state in the content area. */
    protected void showError(ApiException error) {
        doneRefreshing();
        if (error.isSignedOut()) {
            signedOut();
            return;
        }
        content.removeAllViews();
        content.addView(stateView(this, error, this::reload));
    }

    public static LinearLayout stateView(BaseActivity a, ApiException error, Runnable retry) {
        LinearLayout box = Ui.column(a);
        box.setGravity(Gravity.CENTER_HORIZONTAL);
        box.setPadding(Ui.dp(a, 12), Ui.dp(a, 48), Ui.dp(a, 12), Ui.dp(a, 24));
        boolean offline = error.isUnreachable();
        TextView title = Ui.label(a, a.getString(offline ? R.string.state_offline : R.string.state_error),
                18, Ui.text(a), true);
        title.setGravity(Gravity.CENTER);
        box.addView(title);
        String detail = offline ? a.getString(R.string.state_offline_detail, a.session == null ? ""
                : a.session.serverUrl) : error.getMessage();
        if (ApiException.TUNNEL_DOWN.equals(error.getCode())) {
            detail = a.getString(R.string.state_tunnel_down_detail, a.session == null ? "" : a.session.serverUrl);
        }
        if (error.isReadOnly()) detail = a.getString(R.string.read_only_blocked);
        TextView body = Ui.small(a, detail);
        body.setGravity(Gravity.CENTER);
        body.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 14));
        box.addView(body);
        if (retry != null) {
            android.widget.Button button = Ui.button(a, a.getString(R.string.retry), true, false);
            button.setOnClickListener(v -> retry.run());
            box.addView(button, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        ServerEntry entry = a.session == null ? null : Accounts.servers(a).get(a.session.serverUrl);
        if (offline && entry != null && entry.isTunnel()) {
            // A quick tunnel restarted under a new address: re-link (scan or short code).
            android.widget.Button relink = Ui.button(a, a.getString(R.string.relink_prompt), false, false);
            relink.setOnClickListener(v -> {
                a.startActivity(MainActivity.relink(a, entry.getUrl()));
                a.finish();
            });
            box.addView(relink, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 10, 0, 0));
            TextView note = Ui.small(a, a.getString(R.string.relink_network_note));
            note.setGravity(Gravity.CENTER);
            note.setPadding(0, Ui.dp(a, 10), 0, 0);
            box.addView(note);
        }
        return box;
    }

    protected void toast(CharSequence text) {
        Toast.makeText(this, text, Toast.LENGTH_SHORT).show();
    }

    /** For writes: explain read-only / failures without replacing the screen. */
    protected void toastError(ApiException error) {
        if (error.isSignedOut()) {
            signedOut();
            return;
        }
        toast(error.isReadOnly() ? getString(R.string.read_only_blocked)
                : error.isUnreachable() ? getString(R.string.state_offline) : error.getMessage());
    }

    protected <T> void call(Async.Work<T> work, Async.Done<T> done) {
        Async.run(this, work, done, this::toastError);
    }

    /** Token revoked or expired: forget it and go back to the server list. */
    protected void signedOut() {
        if (session != null) Accounts.forget(this, session.serverUrl);
        toServers(getString(R.string.signed_out_revoked));
    }

    protected void toServers(String message) {
        Intent intent = new Intent(this, MainActivity.class);
        intent.addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_NEW_TASK
                | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        if (message != null) intent.putExtra(MainActivity.EXTRA_MESSAGE, message);
        startActivity(intent);
        finish();
    }

    /** Opens the embedded web app on a route (same session, same origin only). */
    public void openWeb(String route) {
        startActivity(WebActivity.intent(this, route == null ? WebRoutes.HOME : route));
    }
}
