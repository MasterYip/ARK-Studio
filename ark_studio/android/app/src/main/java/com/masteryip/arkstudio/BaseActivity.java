/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.animation.Animation;
import android.view.animation.LinearInterpolator;
import android.view.animation.RotateAnimation;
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
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Shared frame for signed-in native screens: top bar, pull-to-refresh content
 * and loading/offline/error states with Retry. Leaves to the server list when
 * the device token is revoked or missing.
 */
public abstract class BaseActivity extends AppCompatActivity implements Async.Failed {
    protected AccountSession session;
    protected ArkClient api;
    protected LinearLayout root;
    protected LinearLayout topBar;
    private View topBarDivider;
    protected TextView titleView;
    protected LinearLayout titles;
    private HorizontalScrollView workspaceTabs;
    private MobileWorkspaceBar.Workspace workspace;
    private boolean workspaceFrame;
    protected MobileWorkspaceBar workspaceBar;
    protected View simpleMenuFilterDot;
    private ImageView projectButton;
    private View projectPrismDot;
    private View projectTitleDot;
    private ImageView refreshIconView;
    private ImageView simpleMarkAllReadView;
    private Runnable simpleMarkAllReadAction;
    private TextView inboxBadgeView;
    private TextView boardBadgeView;
    private TextView runsTabBadge;
    private boolean refreshSpinning;
    private final BadgeStore.Listener badgeListener = this::applyBadges;
    private UserAvatar accountButton;
    private String lastMeFetchedUserKey = "";
    private long lastMeFetchedAtMs = 0L;
    protected TextView subtitleView;
    protected LinearLayout actions;
    protected SwipeRefreshLayout refresher;
    protected ScrollView scroll;
    protected LinearLayout content;
    protected FrameLayout stage;
    private int createdNightPref, createdNightMask, createdFontSize;
    private boolean themeRecreating;
    private final BackToServerListController serverListBack = new BackToServerListController();

    @Override
    protected void attachBaseContext(android.content.Context newBase) {
        super.attachBaseContext(UiModeStore.wrapFontScale(newBase));
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        ThemeGuard.applySavedNightMode(this);
        super.onCreate(savedInstanceState);
        createdNightPref = ThemeGuard.savedNightMode(this);
        createdNightMask = ThemeGuard.currentNightMask(this);
        createdFontSize = UiModeStore.getFontSize(this);
        session = Accounts.active(this);
        if (session == null) {
            if (needsSession()) toServers(null);
            return;
        }
        api = Accounts.client(session);
    }

    /**
     * Project scope for media/image fetches rendered inside this Activity. Subclasses viewing
     * cross-project items (e.g. {@link SimpleFeedDetailActivity}) override this so inline
     * {@link RichDocumentView} images and previews never leak the active session's project.
     */
    protected String activeMediaProjectId() {
        return session == null ? "" : session.projectId;
    }

    /** Restores this Activity's night mask immediately if Chromium WebView mutated Resources. */
    void restoreCreatedThemeAfterWebView() {
        if (ThemeGuard.shouldRestoreResources(createdNightMask, ThemeGuard.currentNightMask(this))) {
            ThemeGuard.restoreNightMask(this, createdNightMask);
        }
    }

    /**
     * Ensures {@link #getResources()} matches the theme {@link #buildFrame} used.
     *
     * @return {@code false} if this Activity is being recreated for a genuine theme change.
     */
    protected boolean ensureThemeConsistent() {
        if (themeRecreating || isFinishing()) return false;
        if (createdFontSize != UiModeStore.getFontSize(this)) {
            themeRecreating = true;
            recreate();
            overridePendingTransition(0, 0);
            return false;
        }
        int currentPref = ThemeGuard.savedNightMode(this);
        int expectedMask = ThemeGuard.expectedNightMask(currentPref, ThemeGuard.systemNightMask(this));
        if (ThemeGuard.shouldRecreate(createdNightPref, currentPref, createdNightMask, expectedMask)) {
            themeRecreating = true;
            ThemeGuard.applySavedNightMode(this);
            recreate();
            overridePendingTransition(0, 0);
            return false;
        }
        restoreCreatedThemeAfterWebView();
        return true;
    }

    @Override
    protected void onStart() {
        super.onStart();
        ensureThemeConsistent();
    }

    /** Subclasses (e.g. ShellActivity) can defer background badge refresh past the back-transition frames. */
    protected boolean deferResumeBadgeRefresh() {
        return false;
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ensureThemeConsistent()) return;
        if (workspaceFrame && session != null && api != null) {
            BadgeStore.get().addListener(badgeListener);
            applyBadges();
            if (!deferResumeBadgeRefresh()) {
                BadgeStore.get().refresh(session, api, false);
            }
        }
    }

    @Override
    protected void onPause() {
        BadgeStore.get().removeListener(badgeListener);
        setTopRefreshSpinning(false);
        serverListBack.reset();
        super.onPause();
    }

    protected boolean isWorkspaceFrame() { return workspaceFrame; }

    @Override
    public void onConfigurationChanged(android.content.res.Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        ensureThemeConsistent();
    }

    @Override
    protected void onPostResume() {
        super.onPostResume();
        if (root != null && session != null && getIntent().hasExtra(NativeGuide.STEP)) {
            NativeGuide.show(this, getIntent().getIntExtra(NativeGuide.STEP, 0));
        }
    }

    /** Screens that work without a signed-in server (settings) return {@code false}. */
    protected boolean needsSession() {
        return true;
    }

    protected boolean ready() {
        return !themeRecreating && (session != null || !needsSession()) && !isFinishing();
    }

    protected void buildWorkspaceFrame(CharSequence title, MobileWorkspaceBar.Workspace current) {
        // Strict mode isolation: secondary activities opened in Simple Mode use a clean Back bar
        // and NEVER mount Full Mode's 6-tab bottom bar, prism menu, or MyBoard shortcuts.
        if (!(this instanceof ShellActivity) && UiModeStore.isSimpleMode(this, session)) {
            workspace = null;
            workspaceFrame = false;
            buildFrame(title, true);
            return;
        }
        workspace = current;
        workspaceFrame = true;
        buildFrame(title, false);
    }

    /**
     * Clean Simple Mode frame with 4+1 bottom bar ({@link MobileWorkspaceBar#simpleBar}) and
     * minimal top chrome (title + refresh + inbox, no MyBoard icon since boards live inside Me).
     */
    protected void buildSimpleWorkspaceFrame(CharSequence title, int initialTab,
                                             IntConsumer onSelect, Runnable onQuickAdd) {
        buildSimpleWorkspaceFrame(title, initialTab, onSelect, onQuickAdd, null);
    }

    protected void buildSimpleWorkspaceFrame(CharSequence title, int initialTab,
                                             IntConsumer onSelect, Runnable onQuickAdd,
                                             Runnable onQuickMenu) {
        workspace = MobileWorkspaceBar.Workspace.HOME;
        workspaceFrame = true;
        simpleMenuFilterDot = null;

        root = Ui.column(this);
        root.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));
        int chrome = ZhihuReviewCardView.zhihuChrome(this);
        getWindow().setStatusBarColor(chrome);
        getWindow().setNavigationBarColor(chrome);
        androidx.core.view.WindowInsetsControllerCompat bars =
                androidx.core.view.WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (bars != null) {
            boolean lightBars = !Ui.isDark(this);
            bars.setAppearanceLightStatusBars(lightBars);
            bars.setAppearanceLightNavigationBars(lightBars);
        }
        topBar = Ui.row(this);
        topBar.setGravity(Gravity.CENTER_VERTICAL);
        topBar.setBackgroundColor(chrome);
        topBar.setPadding(Ui.dp(this, onQuickMenu != null ? 8 : 16), Ui.dp(this, 4), Ui.dp(this, 6), Ui.dp(this, 4));
        topBar.setMinimumHeight(Ui.dp(this, 48));

        if (onQuickMenu != null) {
            FrameLayout menuWrap = new FrameLayout(this);
            menuWrap.setClipChildren(false);
            menuWrap.setContentDescription(getString(R.string.simple_quick_menu_title));
            menuWrap.setTooltipText(getString(R.string.simple_quick_menu_title));
            ImageView burger = new ImageView(this);
            burger.setImageResource(R.drawable.ic_zhihu_menu);
            burger.setColorFilter(ZhihuReviewCardView.zhihuTitle(this));
            burger.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
            menuWrap.addView(burger, new FrameLayout.LayoutParams(
                    Ui.dp(this, 21), Ui.dp(this, 21), Gravity.CENTER));
            simpleMenuFilterDot = Ui.unreadDot(this, ZhihuReviewCardView.zhihuBlue(this), false);
            simpleMenuFilterDot.setVisibility(View.GONE);
            FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                    Ui.dp(this, 7), Ui.dp(this, 7), Gravity.TOP | Gravity.END);
            dotLp.setMargins(0, Ui.dp(this, 6), Ui.dp(this, 5), 0);
            menuWrap.addView(simpleMenuFilterDot, dotLp);
            Ui.clickable(menuWrap, Async.click(onQuickMenu));
            topBar.addView(menuWrap, Ui.margins(this, Ui.dp(this, 38), Ui.dp(this, 38), 0, 0, 6, 0));
        }

        titles = Ui.column(this);
        titleView = Ui.oneLine(Ui.label(this, title, 18f, ZhihuReviewCardView.zhihuTitle(this), true));
        subtitleView = Ui.oneLine(Ui.small(this, ""));
        subtitleView.setVisibility(View.GONE);
        titles.addView(titleView);
        titles.addView(subtitleView);
        topBar.addView(titles, Ui.lp(0, Ui.WRAP, 1));

        actions = Ui.row(this);
        topBar.addView(actions);
        root.addView(topBar, Ui.lp(Ui.MATCH, Ui.WRAP));
        topBarDivider = Ui.divider(this);
        root.addView(topBarDivider);

        stage = new FrameLayout(this);
        refresher = new SwipeRefreshLayout(this);
        refresher.setColorSchemeColors(Ui.accent(this));
        refresher.setProgressBackgroundColorSchemeColor(Ui.cardColor(this));
        refresher.setOnRefreshListener(this::refreshNow);
        scroll = createContentScrollView();
        scroll.setFillViewport(true);
        content = Ui.column(this);
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 24));
        scroll.addView(content, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        refresher.addView(scroll);
        stage.addView(refresher, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        root.addView(stage, Ui.lp(Ui.MATCH, 0, 1));

        LinearLayout outer = Ui.column(this);
        outer.addView(root, Ui.lp(Ui.MATCH, 0, 1));
        LinearLayout navigation = Ui.column(this);
        navigation.addView(Ui.divider(this));
        workspaceBar = MobileWorkspaceBar.simpleBar(this, initialTab, onSelect, onQuickAdd);
        navigation.addView(workspaceBar);
        outer.addView(navigation);
        ViewCompat.setOnApplyWindowInsetsListener(outer, (view, insets) -> {
            navigation.setVisibility(insets.isVisible(WindowInsetsCompat.Type.ime()) ? View.GONE : View.VISIBLE);
            return insets;
        });
        setContentView(outer);

        refreshIconView = addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> refreshNow());
        simpleMarkAllReadView = addIconAction(R.drawable.ic_zhihu_broom,
                getString(R.string.simple_msg_mark_all_read), v -> {
                    if (simpleMarkAllReadAction != null) simpleMarkAllReadAction.run();
                });
        simpleMarkAllReadView.setVisibility(View.GONE);
        Ui.BadgedIcon inboxAction = Ui.iconActionWithBadge(this, R.drawable.ic_web_inbox,
                getString(R.string.status_inbox), true, v -> showInbox());
        inboxBadgeView = inboxAction.badge;
        actions.addView(inboxAction.container, Ui.lp(Ui.dp(this, 36), Ui.dp(this, 44)));
        updateAccountHeader();
    }

    void updateSimpleFilterDot(boolean active) {
        if (simpleMenuFilterDot != null) {
            simpleMenuFilterDot.setVisibility(active ? View.VISIBLE : View.GONE);
        }
    }

    protected void setSimpleMarkAllReadAction(Runnable action) {
        simpleMarkAllReadAction = action;
        if (simpleMarkAllReadView != null) {
            simpleMarkAllReadView.setVisibility(action != null ? View.VISIBLE : View.GONE);
        }
    }

    /** Hides generic top bar on Simple Mode Home tab where Zhihu search header owns the top edge. */
    protected void setSimpleTopBarVisible(boolean visible) {
        int vis = visible ? View.VISIBLE : View.GONE;
        if (topBar != null) topBar.setVisibility(vis);
        if (topBarDivider != null) topBarDivider.setVisibility(vis);
    }

    /** Subclasses (e.g. AssistantActivity) can customize the vertical ScrollView (e.g. suppressing focus jumps). */
    protected ScrollView createContentScrollView() { return new ScrollView(this); }

    /** Builds the frame; {@code back} shows the up arrow. */
    protected void buildFrame(CharSequence title, boolean back) {
        root = Ui.column(this);
        root.setBackgroundColor(Ui.bg(this));
        topBar = Ui.row(this);
        topBar.setBackgroundColor(Ui.color(this, R.color.ark_bar));
        topBar.setPadding(Ui.dp(this, back || workspaceFrame ? 4 : 8), Ui.dp(this, 2), Ui.dp(this, 6), Ui.dp(this, 2));
        topBar.setMinimumHeight(Ui.dp(this, 48));
        if (back) {
            ImageView up = new ImageView(this);
            up.setImageResource(R.drawable.ic_web_back);
            up.setColorFilter(Ui.text(this));
            up.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
            int pad = Ui.dp(this, 12);
            up.setPadding(pad, pad, pad, pad);
            up.setContentDescription(getString(R.string.back));
            up.setTooltipText(getString(R.string.back));
            Ui.clickable(up, v -> onBackPressed());
            topBar.addView(up, Ui.lp(Ui.dp(this, 46), Ui.dp(this, 46)));
        }
        if (workspaceFrame) {
            FrameLayout prismWrap = new FrameLayout(this);
            prismWrap.setClipChildren(false);
            projectButton = new ImageView(this);
            projectButton.setImageResource(R.drawable.ic_ark_prism);
            int inset = Ui.dp(this, 7);
            projectButton.setPadding(inset, inset, inset, inset);
            prismWrap.addView(projectButton, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER));
            projectPrismDot = Ui.unreadDot(this, Ui.unreadBadge(this), false);
            projectPrismDot.setVisibility(View.GONE);
            projectPrismDot.setContentDescription(getString(R.string.badge_other_projects));
            FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                    Ui.dp(this, 7), Ui.dp(this, 7), Gravity.TOP | Gravity.END);
            dotLp.setMargins(0, Ui.dp(this, 8), Ui.dp(this, 6), 0);
            prismWrap.addView(projectPrismDot, dotLp);
            Ui.clickable(prismWrap, v -> WorkspaceMenu.show(this));
            topBar.addView(prismWrap, Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));
        }
        titles = Ui.column(this);
        LinearLayout titleLine = Ui.row(this);
        titleView = Ui.oneLine(Ui.label(this, title, 16, Ui.text(this), true));
        titleLine.addView(titleView, Ui.lp(Ui.WRAP, Ui.WRAP));
        if (workspaceFrame) {
            projectTitleDot = Ui.unreadDot(this, Ui.unreadBadge(this), false);
            projectTitleDot.setVisibility(View.GONE);
            projectTitleDot.setContentDescription(getString(R.string.badge_other_projects));
            titleLine.addView(projectTitleDot, Ui.margins(this, Ui.dp(this, 7), Ui.dp(this, 7), 6, 0, 0, 0));
        }
        subtitleView = Ui.oneLine(Ui.small(this, ""));
        subtitleView.setVisibility(View.GONE);
        titles.addView(titleLine);
        titles.addView(subtitleView);
        topBar.addView(titles, Ui.lp(0, Ui.WRAP, 1));
        if (workspaceFrame) Ui.clickable(titles, v -> openProjectSwitcher());
        if (workspaceFrame) {
            workspaceTabs = new HorizontalScrollView(this);
            workspaceTabs.setHorizontalScrollBarEnabled(false);
            workspaceTabs.setHorizontalFadingEdgeEnabled(true);
            workspaceTabs.setFadingEdgeLength(Ui.dp(this, 18));
            workspaceTabs.setVisibility(View.GONE);
            topBar.addView(workspaceTabs, Ui.lp(0, Ui.WRAP, 1));
        }
        actions = Ui.row(this);
        topBar.addView(actions);
        root.addView(topBar, Ui.lp(Ui.MATCH, Ui.WRAP));
        topBarDivider = Ui.divider(this);
        root.addView(topBarDivider);

        stage = new FrameLayout(this);
        refresher = new SwipeRefreshLayout(this);
        refresher.setColorSchemeColors(Ui.accent(this));
        refresher.setProgressBackgroundColorSchemeColor(Ui.cardColor(this));
        refresher.setOnRefreshListener(this::refreshNow);
        scroll = createContentScrollView();
        scroll.setFillViewport(true);
        content = Ui.column(this);
        content.setPadding(Ui.dp(this, 14), Ui.dp(this, 8), Ui.dp(this, 14), Ui.dp(this, 24));
        scroll.addView(content, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        refresher.addView(scroll);
        stage.addView(refresher, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        root.addView(stage, Ui.lp(Ui.MATCH, 0, 1));
        if (!workspaceFrame) {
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
        refreshIconView = addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> refreshNow());
        simpleMarkAllReadView = addIconAction(R.drawable.ic_zhihu_broom,
                getString(R.string.simple_msg_mark_all_read), v -> {
                    if (simpleMarkAllReadAction != null) simpleMarkAllReadAction.run();
                });
        simpleMarkAllReadView.setVisibility(View.GONE);
        Ui.BadgedIcon inboxAction = Ui.iconActionWithBadge(this, R.drawable.ic_web_inbox,
                getString(R.string.status_inbox), true, v -> showInbox());
        inboxBadgeView = inboxAction.badge;
        actions.addView(inboxAction.container, Ui.lp(Ui.dp(this, 32), Ui.dp(this, 44)));
        Ui.BadgedIcon boardAction = Ui.iconActionWithBadge(this, R.drawable.ic_web_overview,
                getString(R.string.shell_my_board), true, WorkspaceMenu.openClick(this, "#/myboard"));
        boardBadgeView = boardAction.badge;
        actions.addView(boardAction.container, Ui.lp(Ui.dp(this, 32), Ui.dp(this, 44)));
        accountButton = new UserAvatar(this, MainActivity.displayUser(session), 24);
        FrameLayout accountAction = new FrameLayout(this);
        accountAction.setContentDescription(getString(R.string.account));
        accountAction.addView(accountButton, new FrameLayout.LayoutParams(Ui.dp(this, 24), Ui.dp(this, 24),
                Gravity.CENTER));
        Ui.clickable(accountAction, v -> showAccountMenu());
        actions.addView(accountAction, Ui.lp(Ui.dp(this, 32), Ui.dp(this, 44)));
        updateAccountHeader();
    }

    void applyProfileAvatar(org.json.JSONObject profile) {
        if (session == null || profile == null) return;
        com.masteryip.arkstudio.ui.ArkTheme.applyFromMe(profile);
        org.json.JSONObject resolved = profile.has("profile") && profile.optJSONObject("profile") != null
                ? profile.optJSONObject("profile")
                : profile;
        String userLabel = MainActivity.displayUser(session);
        if (accountButton != null) {
            accountButton.bind(userLabel, resolved);
        }
        if (workspaceBar != null) {
            workspaceBar.bindProfileAvatar(userLabel, resolved);
        }
    }

    protected void updateAccountHeader() {
        if (session == null || (accountButton == null && workspaceBar == null)) return;
        final UserAvatar display = accountButton;
        final MobileWorkspaceBar bar = workspaceBar;
        final com.masteryip.arkstudio.data.AccountSession account = session;
        // Lock-free RAM peek (0.00ms, never blocks on disk I/O or SimpleFeedCache monitor during onResume).
        org.json.JSONObject cachedProfile = SimpleFeedCache.peekMeProfileFast(account);
        if (cachedProfile != null) {
            applyProfileAvatar(cachedProfile);
        } else if (bar != null) {
            bar.bindProfileAvatar(MainActivity.displayUser(account), null);
        }
        String userKey = account.serverUrl + "|" + account.user;
        long now = android.os.SystemClock.elapsedRealtime();
        boolean needMeFetch = cachedProfile == null
                || !userKey.equals(lastMeFetchedUserKey)
                || (now - lastMeFetchedAtMs) > 60_000L;
        if (api != null && needMeFetch) {
            lastMeFetchedUserKey = userKey;
            lastMeFetchedAtMs = now;
            com.masteryip.arkstudio.ui.Async.run(this, Async.get(api, "/api/me"), response -> {
                if (response != null) SimpleFeedCache.saveMe(account, response);
                if (session == account && (display == accountButton || bar == workspaceBar)) {
                    org.json.JSONObject profile = response == null ? null : response.optJSONObject("profile");
                    if (profile != null) applyProfileAvatar(profile);
                }
            }, Async.ignoreErr());
        }
        if (projectButton != null) {
            projectButton.setContentDescription(getString(R.string.main_menu));
            if (titles != null) {
                titles.setContentDescription(getString(R.string.shell_projects) + " · " + session.projectName);
            }
            if (subtitleView != null) {
                subtitleView.setText(session.projectName + " ▾");
                subtitleView.setVisibility(getResources().getConfiguration().screenWidthDp <= 760 ? View.GONE : View.VISIBLE);
            }
        }
    }

    protected String workspaceWebRoute() {
        if (workspace == MobileWorkspaceBar.Workspace.ASSISTANT) return WebRoutes.ASSISTANT;
        if (workspace == MobileWorkspaceBar.Workspace.MAP) return WebRoutes.MAP;
        return WebRoutes.HOME;
    }

    private void showAccountMenu() {
        String[] labels = {getString(R.string.web_settings), getString(R.string.web_short)};
        ActionSheet.pick(this, MainActivity.displayUser(session), labels, which -> {
            if (which == 1) openWeb(workspaceWebRoute());
            else WorkspaceMenu.open(this, WebRoutes.SETTINGS);
        });
    }

    protected void openProjectSwitcher() {
        openProjects(false);
    }

    void openProjects(boolean manage) {
        new ProjectPicker(this, project -> {
            if (session.projectId.equals(project.optString("id"))) return;
            leaveWorkspace(() -> HomePage.switchProject(this, project, updated -> {
                startActivity(ShellActivity.intent(this, ShellActivity.TAB_HOME)
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
                finish();
            }));
        }).show(manage);
    }

    @Override
    public void startActivity(Intent intent, Bundle options) {
        boolean internalActivity = intent != null && intent.getComponent() != null
                && getPackageName().equals(intent.getComponent().getPackageName());
        if (internalActivity) {
            intent.addFlags(Intent.FLAG_ACTIVITY_NO_ANIMATION);
        }
        super.startActivity(intent, options);
        if (internalActivity) overridePendingTransition(0, 0);
    }

    @Override
    public void finish() {
        super.finish();
        overridePendingTransition(0, 0);
    }
    @SuppressWarnings("deprecation") void dispatchEmbeddedActivityResult(int req, int res, Intent data) { onActivityResult(req, res, data); }

    /** A secondary page can expose the primary destination even while its tab is highlighted. */
    boolean reopenActiveWorkspace() {
        return false;
    }

    /** Called before workspace navigation that may clear the current back stack. */
    void leaveWorkspace(Runnable navigate) {
        navigate.run();
    }

    void openProjectDestination(String id, String projectName, Intent destination) {
        if (session.projectId.equals(id)) { startActivity(destination); return; }
        boolean simple = UiModeStore.isSimpleMode(this, session);
        new ArkDialogs.Compat(this).setTitle(R.string.switch_project).setMessage(projectName)
                .setPositiveButton(android.R.string.ok,(d,w) -> call(com.masteryip.arkstudio.ui.Async.postKv(api, "/api/mobile/session/project",
                        "project_id", id, "permission", session.permission), data -> {
                    session = session.withProject(id,data.optString("project",projectName),
                            data.optString("permission",session.permission),data.optString("access"));
                    api = Accounts.client(session);
                    Accounts.update(this,session);
                    BadgeStore.get().invalidate();
                    if (simple) {
                        startActivity(destination);
                    } else {
                        Intent home = ShellActivity.intent(this, ShellActivity.TAB_HOME)
                                .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
                        startActivities(new Intent[]{home,destination});
                        finish();
                    }
                })).setNegativeButton(R.string.cancel,null).show();
    }

    void showInbox() {
        startActivity(new Intent(this, InboxActivity.class));
    }

    protected void setWorkspaceTabs(int[] labels, int selected, IntConsumer onSelect) {
        if (workspaceTabs == null || titles == null) return;
        workspaceTabs.removeAllViews();
        runsTabBadge = null;

        titles.setVisibility(labels == null ? View.VISIBLE : View.GONE);
        workspaceTabs.setVisibility(labels == null ? View.GONE : View.VISIBLE);
        if (labels == null) {
            applyBadges();
            return;
        }
        LinearLayout row = Ui.row(this);
        workspaceTabs.addView(row);
        for (int i = 0; i < labels.length; i++) {
            final int index = i;
            boolean active = selected == i;
            LinearLayout chip = Ui.row(this);
            chip.setGravity(Gravity.CENTER);
            chip.setPadding(Ui.dp(this, 8), 0, Ui.dp(this, 8), 0);
            chip.setBackground(Ui.rounded(active ? Ui.color(this, R.color.ark_accent_soft)
                    : android.graphics.Color.TRANSPARENT, 0, this, 18));
            chip.setSelected(active);
            TextView labelView = Ui.oneLine(Ui.label(this, getString(labels[i]), 13f,
                    active ? Ui.color(this, R.color.ark_link) : Ui.muted(this), true));
            labelView.setGravity(Gravity.CENTER);
            chip.addView(labelView, Ui.lp(Ui.WRAP, Ui.WRAP));
            if (labels[i] == R.string.nav_runs) {
                runsTabBadge = Ui.badgePill(this);
                chip.addView(runsTabBadge, Ui.margins(this, Ui.WRAP, Ui.dp(this, 15), 4, 0, 0, 0));
            }
            Ui.clickable(chip, v -> onSelect.accept(index));
            row.addView(chip, Ui.lp(Ui.WRAP, Ui.dp(this, 36)));
            if (active) chip.post(() -> {
                int middle = (chip.getLeft() + chip.getRight()) / 2;
                workspaceTabs.scrollTo(Math.max(0, middle - workspaceTabs.getWidth() / 2), 0);
            });
        }
        applyBadges();
    }

    /** Subclasses (e.g. Simple Mode Home) may override how the bottom Home-tab badge is derived. */
    protected UnreadBadges.NeedsBadge resolveHomeTabBadge(UnreadBadges.NeedsBadge fallback) {
        return fallback;
    }

    /** Subclasses (e.g. Simple Mode Messages) may override how the bottom Messages-tab badge is derived. */
    protected UnreadBadges.SessionBadge resolveMessagesTabBadge(UnreadBadges.SessionBadge fallback) {
        return fallback;
    }

    /** Applies the latest {@link BadgeStore} state across bottom nav, top bar, header dot and Runs chip. */
    protected void applyBadges() {
        if (!workspaceFrame || isFinishing() || isDestroyed()) return;
        BadgeStore store = BadgeStore.get();
        UnreadBadges.NeedsBadge needs = store.needs();
        UnreadBadges.SessionBadge sessions = store.sessions();
        UnreadBadges.InboxBadge inbox = store.inbox();
        UnreadBadges.BoardBadge board = store.board();
        int otherNew = store.otherProjectsNew();

        UnreadBadges.NeedsBadge homeBadge = resolveHomeTabBadge(needs);
        UnreadBadges.SessionBadge msgBadge = resolveMessagesTabBadge(sessions);
        UnreadBadges.AssistantBadge assistantBadge = store.assistant();
        if (workspaceBar != null) {
            workspaceBar.updateBadges(homeBadge, msgBadge, assistantBadge);
            int tabUnread = (homeBadge == null ? 0 : homeBadge.unseen)
                    + (msgBadge == null ? 0 : msgBadge.count);
            BadgeStore.syncExternalBadgesAsync(this, tabUnread);
        }

        if (inboxBadgeView != null) {
            if (inbox.state == UnreadBadges.InboxBadge.State.NEW) {
                Ui.styleBadgePill(inboxBadgeView, inbox.label, Ui.semUnreadSolid(this), Ui.semOnUnread(this));
            } else if (inbox.state == UnreadBadges.InboxBadge.State.SEEN) {
                Ui.styleBadgePill(inboxBadgeView, inbox.label, Ui.semSeenBg(this), Ui.semSeen(this));
            } else {
                Ui.styleBadgePill(inboxBadgeView, "", 0, Ui.semOnUnread(this));
            }
        }
        if (boardBadgeView != null) {
            if (board.totalNew > 0) {
                Ui.styleBadgePill(boardBadgeView, board.label, Ui.semUnreadSolid(this), Ui.semOnUnread(this));
            } else {
                Ui.styleBadgePill(boardBadgeView, "", 0, Ui.semOnUnread(this));
            }
        }
        boolean showOther = otherNew > 0;
        boolean titlesShown = titles != null && titles.getVisibility() == View.VISIBLE;
        if (projectTitleDot != null) {
            projectTitleDot.setVisibility(showOther && titlesShown ? View.VISIBLE : View.GONE);
        }
        if (projectPrismDot != null) {
            projectPrismDot.setVisibility(showOther && !titlesShown ? View.VISIBLE : View.GONE);
        }
        if (runsTabBadge != null) {
            if (sessions.state == UnreadBadges.SessionBadge.State.ERROR) {
                Ui.styleBadgePill(runsTabBadge, sessions.label, Ui.semErrorSolid(this), Ui.semOnError(this));
            } else if (sessions.state == UnreadBadges.SessionBadge.State.NEW) {
                Ui.styleBadgePill(runsTabBadge, sessions.label, Ui.semUnreadSolid(this), Ui.semOnUnread(this));
            } else {
                Ui.styleBadgePill(runsTabBadge, "", 0, Ui.semOnUnread(this));
            }
        }
    }

    /** Animates the top-bar refresh icon while a load/refresh is active (T-0257 Phase 2). */
    protected void setTopRefreshSpinning(boolean spinning) {
        if (refreshIconView == null || refreshSpinning == spinning) return;
        refreshSpinning = spinning;
        if (spinning) {
            RotateAnimation anim = new RotateAnimation(
                    0f, 360f,
                    Animation.RELATIVE_TO_SELF, 0.5f,
                    Animation.RELATIVE_TO_SELF, 0.5f);
            anim.setDuration(850L);
            anim.setRepeatCount(Animation.INFINITE);
            anim.setInterpolator(new LinearInterpolator());
            refreshIconView.startAnimation(anim);
            refreshIconView.setColorFilter(Ui.accent(this));
        } else {
            refreshIconView.clearAnimation();
            refreshIconView.setColorFilter(!workspaceFrame ? Ui.text(this) : Ui.muted(this));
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
        view.setColorFilter(!workspaceFrame ? Ui.text(this) : Ui.muted(this));
        view.setContentDescription(description);
        int inset = Ui.dp(this, workspaceFrame ? 7 : 10);
        int vertical = Ui.dp(this, workspaceFrame ? 13 : 10);
        view.setPadding(inset, vertical, inset, vertical);
        Ui.clickable(view, listener);
        actions.addView(view, Ui.lp(Ui.dp(this, workspaceFrame ? 32 : 44), Ui.dp(this, 44)));
        return view;
    }

    @Override
    public boolean onKeyShortcut(int keyCode, android.view.KeyEvent event) {
        if (workspaceFrame && keyCode == android.view.KeyEvent.KEYCODE_K
                && (event.isCtrlPressed() || event.isMetaPressed())) {
            new CommandPalette(this).show();
            return true;
        }
        return super.onKeyShortcut(keyCode, event);
    }

    void refreshNow() {
        ArkClient.clearReadCache();
        setTopRefreshSpinning(true);
        if (workspaceFrame && session != null && api != null) {
            BadgeStore.get().refresh(session, api, true);
        }
        reload();
    }

    /** Pull-to-refresh / Retry target. */
    protected abstract void reload();

    protected void showLoading() {
        content.removeAllViews();
        LinearLayout box = Ui.column(this);
        box.setGravity(Gravity.CENTER);
        box.setPadding(Ui.dp(this, 16), Ui.dp(this, 56), Ui.dp(this, 16), Ui.dp(this, 32));
        android.widget.ProgressBar spinner = new android.widget.ProgressBar(this, null, android.R.attr.progressBarStyleSmall);
        spinner.setIndeterminate(true);
        spinner.setIndeterminateTintList(android.content.res.ColorStateList.valueOf(Ui.accent(this)));
        int sp = Ui.dp(this, 24);
        box.addView(spinner, Ui.margins(this, sp, sp, 0, 0, 0, 10));
        TextView loading = Ui.small(this, getString(R.string.loading));
        loading.setGravity(Gravity.CENTER);
        box.addView(loading, Ui.lp(Ui.WRAP, Ui.WRAP));
        content.addView(box, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    protected void doneRefreshing() {
        setTopRefreshSpinning(false);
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
        content.addView(stateView(this, error, Links.reloadRun(this)));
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
            button.setOnClickListener(Async.click(retry));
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

    protected void toast(CharSequence text) { Toast.makeText(this, text, Toast.LENGTH_SHORT).show(); }
    protected void onLeaveToServerList() {}
    void resetServerListBackGate() { serverListBack.reset(); }
    protected boolean handleBackToServerList() { return MapScopeRequest.returnToCaller(this) || serverListBack.handle(this); }

    /** For writes: explain read-only / failures without replacing the screen. */
    protected void toastError(ApiException error) {
        if (error.isSignedOut()) {
            signedOut();
            return;
        }
        toast(error.isReadOnly() ? getString(R.string.read_only_blocked)
                : error.isUnreachable() ? getString(R.string.state_offline) : error.getMessage());
    }

    @Override public void error(ApiException error) { toastError(error); }
    protected <T> void call(Async.Work<T> work, Async.Done<T> done) { Async.run(this, work, done, this); }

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
