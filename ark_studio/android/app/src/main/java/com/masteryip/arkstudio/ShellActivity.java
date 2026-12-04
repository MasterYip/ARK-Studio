package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import com.masteryip.arkstudio.model.WebRoutes;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.swiperefreshlayout.widget.SwipeRefreshLayout;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

/** Signed-in Home, Execute and Settings pages share the Web mobile workspace navigation. */
public class ShellActivity extends BaseActivity {
    public static final int TAB_HOME = 0;
    public static final int TAB_TASKS = 1;
    public static final int TAB_RUNS = 2;
    public static final int TAB_GPU = 3;
    public static final int TAB_MORE = 4;

    public static final int SIMPLE_TAB_FEED = 0;
    public static final int SIMPLE_TAB_REVIEW = 1;
    public static final int SIMPLE_TAB_SESSIONS = 2;
    public static final int SIMPLE_TAB_ME = 3;

    private static final String EXTRA_TAB = "tab";

    private static final String EXTRA_SWITCH_PROJECT = "switch_project";
    private static final int[] EXECUTE_TABS = {R.string.nav_runs, R.string.nav_tasks,
            R.string.nav_gpu, R.string.shell_resources, R.string.web_editor};

    private Page[] pages = new Page[5];
    private boolean simpleMode;
    private boolean pendingProjectSwitcher, pendingProjectManager;
    private int current = -1;
    private boolean resumed;

    static final int CLEAR_TAB_FLAGS =
            Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP;
    static final int WORKSPACE_TAB_FLAGS =
            Intent.FLAG_ACTIVITY_REORDER_TO_FRONT
                    | Intent.FLAG_ACTIVITY_SINGLE_TOP
                    | Intent.FLAG_ACTIVITY_NO_ANIMATION;

    public static Intent intent(Context c, int tab) {
        return new Intent(c, ShellActivity.class).putExtra(EXTRA_TAB, tab)
                .addFlags(CLEAR_TAB_FLAGS);
    }

    static Intent workspaceTab(Context context, int tab) {
        return intent(context, tab).setFlags(WORKSPACE_TAB_FLAGS);
    }

    static Intent projectSwitcher(Context context) {
        return intent(context, TAB_HOME).putExtra(EXTRA_SWITCH_PROJECT, true);
    }

    /** One native page within a workspace. */
    public abstract static class Page {
        protected final ShellActivity a;
        protected final SwipeRefreshLayout refresher;
        protected final LinearLayout content;
        protected boolean loaded;
        protected final ScrollView scroll;
        private int requestVersion;
        private boolean fetching;
        private int restoreScroll;
        private final Runnable ticker = this::tick;

        Page(ShellActivity activity) {
            a = activity;
            refresher = new SwipeRefreshLayout(a);
            refresher.setColorSchemeColors(Ui.accent(a));
            refresher.setProgressBackgroundColorSchemeColor(Ui.cardColor(a));
            refresher.setOnRefreshListener(() -> { ArkClient.clearReadCache(); load(true); });
            scroll = new ScrollView(a);
            scroll.setFillViewport(true);
            content = Ui.column(a);
            content.setPadding(Ui.dp(a, 14), Ui.dp(a, 6), Ui.dp(a, 14), Ui.dp(a, 24));
            scroll.addView(content, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
            refresher.addView(scroll);
        }

        View view() {
            return refresher;
        }

        abstract CharSequence title();

        /** Fetch and render; {@code user} is true for pull-to-refresh/Retry. */
        abstract void load(boolean user);

        // A project switch invalidates even a request already in the HTTP client.
        final <T> void fetch(Async.Work<T> work, Async.Done<T> done, Async.Failed failed) {
            if (fetching) return;
            fetching = true;
            a.setTopRefreshSpinning(true);
            int version = requestVersion;
            Async.run(a, work, result -> {
                if (version != requestVersion) return;
                fetching = false;
                done.ok(result);
            }, error -> {
                if (version != requestVersion) return;
                fetching = false;
                a.setTopRefreshSpinning(false);
                failed.error(error);
            });
        }

        void invalidate() {
            requestVersion++;
            fetching = false;
            loaded = false;
            restoreScroll = 0;
            a.setTopRefreshSpinning(false);
            refresher.setRefreshing(false);
            content.removeAllViews();
            scroll.scrollTo(0, 0);
        }

        void saveState(Bundle state) {
            state.putInt("scroll", loaded ? scroll.getScrollY() : restoreScroll);
        }

        void restoreState(Bundle state) {
            restoreScroll = state.getInt("scroll");
        }

        /** Auto-refresh period while visible (0 = none). */
        long periodMs() {
            return 0;
        }

        void show() {
            if (!loaded) {
                loading();
                load(false);
            } else if (periodMs() > 0 || this instanceof HomePage) {
                load(false);
            }
            schedule();
        }

        void hide() {
            Async.main().removeCallbacks(ticker);
        }

        private void schedule() {
            Async.main().removeCallbacks(ticker);
            if (periodMs() > 0) Async.main().postDelayed(ticker, periodMs());
        }

        private void tick() {
            if (a.isFinishing() || a.pages[a.current] != this) return;
            load(false);
            schedule();
        }

        void loading() {
            content.removeAllViews();
            TextView text = Ui.small(a, a.getString(R.string.loading));
            text.setGravity(Gravity.CENTER);
            text.setPadding(0, Ui.dp(a, 48), 0, 0);
            content.addView(text, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        void failed(ApiException error) {
            a.setTopRefreshSpinning(false);
            refresher.setRefreshing(false);
            if (error.isSignedOut()) {
                a.signedOut();
                return;
            }
            if (loaded && !error.isUnreachable()) {
                a.toastError(error);
                return;
            }
            content.removeAllViews();
            content.addView(stateView(a, error, () -> {
                loading();
                load(true);
            }));
        }

        void rendered() {
            if (!loaded && restoreScroll > 0) {
                final int y = restoreScroll;
                final int version = requestVersion;
                scroll.post(() -> { if (version == requestVersion) scroll.scrollTo(0, y); });
                restoreScroll = 0;
            }
            loaded = true;
            a.setTopRefreshSpinning(false);
            refresher.setRefreshing(false);
        }
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        simpleMode = UiModeStore.isSimpleMode(this, session);
        pendingProjectManager = savedInstanceState == null && getIntent().getBooleanExtra("manage_projects", false);
        pendingProjectSwitcher = savedInstanceState == null && getIntent().getBooleanExtra(EXTRA_SWITCH_PROJECT, false);
        if (simpleMode) {
            buildSimpleWorkspaceFrame(getString(R.string.simple_nav_feed), SIMPLE_TAB_FEED,
                    this::select, this::showQuickCreateSheet);
            stage.removeAllViews();
            pages = new Page[]{
                    new SimpleFeedPage(this),
                    new SimpleReviewPage(this),
                    new RunsPage(this),
                    new SimpleMePage(this)
            };
        } else {
            buildWorkspaceFrame(getString(R.string.nav_home), MobileWorkspaceBar.Workspace.HOME);
            stage.removeAllViews();
            pages = new Page[]{
                    new HomePage(this),
                    new TasksPage(this),
                    new RunsPage(this),
                    new GpuPage(this),
                    new MorePage(this)
            };
        }
        for (Page page : pages) {
            page.view().setVisibility(View.GONE);
            stage.addView(page.view(), new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        updateSubtitle();
        boolean restore = savedInstanceState != null
                && simpleMode == savedInstanceState.getBoolean("simple_mode", false)
                && session.serverUrl.equals(savedInstanceState.getString("server"))
                && session.projectId.equals(savedInstanceState.getString("project"))
                && session.user.equals(savedInstanceState.getString("user"));
        if (restore) {
            for (int i = 0; i < pages.length; i++) {
                Bundle state = savedInstanceState.getBundle("page" + i);
                if (state != null) pages[i].restoreState(state);
            }
        }
        int rawTab = restore ? savedInstanceState.getInt(EXTRA_TAB, TAB_HOME)
                : getIntent().getIntExtra(EXTRA_TAB, TAB_HOME);
        select(UiModeStore.mapTabForMode(rawTab, simpleMode));
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (current < 0) return;
        state.putBoolean("simple_mode", simpleMode);
        state.putInt(EXTRA_TAB, current);
        state.putString("server", session.serverUrl);
        state.putString("project", session.projectId);
        state.putString("user", session.user);
        for (int i = 0; i < pages.length; i++) {
            Bundle page = new Bundle();
            pages[i].saveState(page);
            state.putBundle("page" + i, page);
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        overridePendingTransition(0, 0);
        pendingProjectManager = intent.getBooleanExtra("manage_projects", false);
        pendingProjectSwitcher = intent.getBooleanExtra(EXTRA_SWITCH_PROJECT, false);
        if (!ready()) return;
        if (UiModeStore.isSimpleMode(this, session) != simpleMode) {
            recreate();
            overridePendingTransition(0, 0);
            return;
        }
        if (intent.hasExtra(EXTRA_TAB)) {
            select(UiModeStore.mapTabForMode(intent.getIntExtra(EXTRA_TAB, TAB_HOME), simpleMode));
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ensureThemeConsistent() || !ready() || current < 0) return;
        com.masteryip.arkstudio.data.AccountSession latest =
                com.masteryip.arkstudio.platform.Accounts.active(this);
        if (latest == null) {
            toServers(null);
            return;
        }
        if (UiModeStore.isSimpleMode(this, latest) != simpleMode) {
            boolean nextSimple = UiModeStore.isSimpleMode(this, latest);
            Intent relaunch = ShellActivity.intent(this, nextSimple ? SIMPLE_TAB_FEED : TAB_HOME)
                    .setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
            startActivity(relaunch);
            finishAffinity();
            overridePendingTransition(0, 0);
            return;
        }
        boolean serverOrAccountChanged = !latest.serverUrl.equals(session.serverUrl)
                || !latest.token.equals(session.token)
                || latest.isReadOnly() != session.isReadOnly();
        boolean projectChanged = !latest.projectId.equals(session.projectId);
        boolean switched = serverOrAccountChanged || projectChanged;
        session = latest;
        api = com.masteryip.arkstudio.platform.Accounts.client(latest);
        updateSubtitle();
        resumed = true;
        if (switched) {
            BadgeStore.get().invalidate();
            if (simpleMode && !serverOrAccountChanged) {
                // In Simple Mode, Feed & Review are cross-project; only invalidate project-scoped pages
                pages[SIMPLE_TAB_SESSIONS].invalidate();
                pages[SIMPLE_TAB_ME].invalidate();
            } else {
                invalidatePages();
            }
        }
        BadgeStore.get().refresh(session, api, switched);
        pages[current].show();
        if (pendingProjectManager) {
            pendingProjectManager = false;
            manageProjects();
        } else if (pendingProjectSwitcher) {
            pendingProjectSwitcher = false;
            openProjectSwitcher();
        }
        com.masteryip.arkstudio.platform.Notifications.checkSoon(this);
    }

    @Override
    protected void onPause() {
        super.onPause();
        resumed = false;
        if (current >= 0) pages[current].hide();
    }

    void updateSubtitle() {
        updateAccountHeader();
    }

    @Override
    protected void openProjectSwitcher() {
        if (simpleMode) {
            new ProjectPicker(this, project -> HomePage.switchProject(this, project, this::sessionChanged)).show(false);
            return;
        }
        ((HomePage) pages[TAB_HOME]).openSwitcher();
    }

    void manageProjects() {
        if (simpleMode) {
            new ProjectPicker(this, project -> HomePage.switchProject(this, project, this::sessionChanged)).show(true);
            return;
        }
        ((HomePage)pages[TAB_HOME]).manageProjects();
    }

    private void showQuickCreateSheet() {
        boolean writable = !session.isReadOnly();
        com.masteryip.arkstudio.ui.ActionSheet.with(this)
                .title(getString(R.string.simple_add_title))
                .subtitle(session.projectName)
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "idea", getString(R.string.simple_add_idea),
                        R.drawable.ic_web_bulb, 1,
                        () -> WorkspaceForms.create(this, "idea", this::refreshNow))
                        .withSubtitle(getString(R.string.simple_add_idea_sub))
                        .withEnabled(writable))
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "assistant", getString(R.string.simple_add_assistant),
                        R.drawable.ic_web_message, 1,
                        () -> startActivity(new Intent(this, AssistantActivity.class)))
                        .withSubtitle(getString(R.string.simple_add_assistant_sub)))
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "task", getString(R.string.simple_add_task),
                        R.drawable.ic_pulse_tasks, 2,
                        () -> WorkspaceForms.create(this, "task", this::refreshNow))
                        .withSubtitle(getString(R.string.simple_add_task_sub))
                        .withEnabled(writable))
                .add(com.masteryip.arkstudio.ui.ActionSheet.Item.of(
                        "session", getString(R.string.simple_add_session),
                        R.drawable.ic_web_play, 2,
                        () -> new SessionDialogs(this).launch())
                        .withSubtitle(getString(R.string.simple_add_session_sub))
                        .withEnabled(writable))
                .show();
    }

    /** After a project switch every page must refetch. */
    void invalidatePages() {
        for (Page page : pages) page.invalidate();
    }

    void sessionChanged(com.masteryip.arkstudio.data.AccountSession updated) {
        session = updated;
        api = com.masteryip.arkstudio.platform.Accounts.client(updated);
        BadgeStore.get().invalidate();
        updateSubtitle();
        invalidatePages();
        BadgeStore.get().refresh(session, api, true);
        if (resumed) pages[current].show();
    }

    @Override
    boolean reopenActiveWorkspace() {
        return current == TAB_MORE;
    }

    @Override
    protected String workspaceWebRoute() {
        if (simpleMode) {
            switch (current) {
                case SIMPLE_TAB_SESSIONS: return WebRoutes.RUNS;
                case SIMPLE_TAB_ME: return WebRoutes.SETTINGS;
                default: return WebRoutes.HOME;
            }
        }
        switch (current) {
            case TAB_TASKS: return WebRoutes.BOARD;
            case TAB_RUNS: return WebRoutes.RUNS;
            case TAB_GPU: return WebRoutes.GPU;
            case TAB_MORE: return WebRoutes.SETTINGS;
            default: return WebRoutes.HOME;
        }
    }

    private void selectExecuteTab(int index) {
        switch (index) {
            case 0: select(TAB_RUNS); break;
            case 1: select(TAB_TASKS); break;
            case 2: select(TAB_GPU); break;
            case 3: WorkspaceMenu.open(this, "#/execute/resources"); break;
            case 4: WorkspaceMenu.open(this, WebRoutes.EDITOR); break;
            default: break;
        }
    }

    void select(int index) {
        if (!ensureThemeConsistent()) return;
        index = UiModeStore.mapTabForMode(index, simpleMode);
        if (index < 0 || index >= pages.length) index = TAB_HOME;
        if (current >= 0 && current < pages.length) {
            pages[current].hide();
            pages[current].view().setVisibility(View.GONE);
        }
        current = index;
        Page page = pages[index];
        page.view().setVisibility(View.VISIBLE);
        if (simpleMode) {
            workspaceBar.selectSimpleTab(index);
            titleView.setText(page.title());
            setSimpleTopBarVisible(index != SIMPLE_TAB_FEED);
        } else {
            MobileWorkspaceBar.Workspace workspace = index == TAB_HOME ? MobileWorkspaceBar.Workspace.HOME
                    : index == TAB_MORE ? MobileWorkspaceBar.Workspace.SETTINGS : MobileWorkspaceBar.Workspace.EXECUTE;
            workspaceBar.select(workspace);
            setWorkspaceTabs(workspace == MobileWorkspaceBar.Workspace.EXECUTE ? EXECUTE_TABS : null,
                    index == TAB_RUNS ? 0 : index == TAB_TASKS ? 1 : 2, this::selectExecuteTab);
            titleView.setText(workspace.label);
        }
        if (resumed) page.show();
    }

    @Override
    protected void reload() {
        if (current >= 0) pages[current].load(true);
    }

    private final com.masteryip.arkstudio.model.BackGate backGate = new com.masteryip.arkstudio.model.BackGate();

    /** Home tab: a second back within 2.5 s goes to the server list, still signed in. */
    @Override
    public void onBackPressed() {
        if (current != TAB_HOME) {
            select(TAB_HOME);
            return;
        }
        if (backGate.press(System.currentTimeMillis())) {
            startActivity(MainActivity.serverList(this));
            finish();
        } else {
            toast(getString(R.string.back_again_servers));
        }
    }
}
