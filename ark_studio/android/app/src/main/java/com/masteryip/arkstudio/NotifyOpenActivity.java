/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.widget.Toast;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.NotifyFeed;
import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.platform.Accounts;

import org.json.JSONObject;

/**
 * Opens a notification's item: selects its server, switches the device
 * session to the item's project when the phone may switch (password
 * sign-in; a QR pairing only ever notifies about its own project), then
 * shows Home with the unit, review or run on top. Not exported; only the
 * app's own PendingIntents start it.
 */
public final class NotifyOpenActivity extends Activity {
    static final String EXTRA_SERVER = "notify_server";
    static final String EXTRA_PROJECT = "notify_project";
    static final String EXTRA_PROJECT_NAME = "notify_project_name";
    static final String EXTRA_TYPE = "notify_type";
    static final String EXTRA_REF = "notify_ref";
    static final String EXTRA_UNIT_TYPE = "notify_unit_type";
    static final String EXTRA_TITLE = "notify_title";
    static final String EXTRA_SCROLL_TO_COMMENTS = "notify_scroll_comments";
    static final String EXTRA_TARGET_COMMENT_ID = "notify_target_comment_id";

    public static Intent intent(Context c, String server, NotifyFeed.Item item) {
        Intent in = new Intent(c, NotifyOpenActivity.class)
                .putExtra(EXTRA_SERVER, server).putExtra(EXTRA_PROJECT, item.projectId)
                .putExtra(EXTRA_TYPE, item.linkType).putExtra(EXTRA_REF, item.linkRef)
                .putExtra(EXTRA_UNIT_TYPE, item.unitType).putExtra(EXTRA_TITLE, item.title)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (NotifyFeed.KIND_REPLY.equals(item.kind) && "unit".equals(item.linkType)) {
            in.putExtra(EXTRA_SCROLL_TO_COMMENTS, true);
            long cid = SimpleCommentModel.parseCommentIdFromKey(item.id);
            if (cid > 0) in.putExtra(EXTRA_TARGET_COMMENT_ID, cid);
        }
        return in;
    }

    /** A project summary: Home of that project. */
    public static Intent projectIntent(Context c, String server, String projectId) {
        return new Intent(c, NotifyOpenActivity.class)
                .putExtra(EXTRA_SERVER, server).putExtra(EXTRA_PROJECT, projectId).putExtra(EXTRA_TYPE, "project")
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Intent in = getIntent();
        String server = in.getStringExtra(EXTRA_SERVER);
        String project = in.getStringExtra(EXTRA_PROJECT);
        AccountSession session = (server != null && !server.isEmpty())
                ? Accounts.session(this, server)
                : Accounts.active(this);
        if (session == null) {
            session = Accounts.active(this);
        }
        if (session == null) {
            startActivity(new Intent(this, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK
                    | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            finish();
            return;
        }
        Accounts.select(this, session.serverUrl);
        if (UiModeStore.isSimpleMode(this, session)) {
            // In Simple Mode, never auto-switch the user's active working project when opening another
            // project's notification; SimpleFeedDetailActivity and RunActivity scope via X-ARK-Project.
            open(in);
            return;
        }
        if (project == null || project.isEmpty() || project.equals(session.projectId) || !session.canSwitchProjects()) {
            open(in);
            return;
        }
        AccountSession current = session;
        new Thread(() -> {
            String error = null;
            try {
                JSONObject result = Accounts.client(current).withTimeouts(8000, 15000).post("/api/mobile/session/project",
                        new JSONObject().put("project_id", project)
                                .put("permission", current.permission));
                Accounts.update(this, current.withProject(result.optString("project_id", project),
                        result.optString("project", current.projectName),
                        result.optString("permission", current.permission), result.optString("access", "")));
            } catch (ApiException failed) {
                error = failed.isUnreachable() ? getString(R.string.state_offline) : failed.getMessage();
            } catch (Exception failed) {
                error = failed.getMessage();
            }
            String shown = error;
            runOnUiThread(() -> {
                if (shown != null) Toast.makeText(this, shown, Toast.LENGTH_LONG).show();
                open(in);
            });
        }, "ark-notify-open").start();
    }

    private void open(Intent in) {
        String type = in.getStringExtra(EXTRA_TYPE);
        String ref = in.getStringExtra(EXTRA_REF);
        String targetProject = in.getStringExtra(EXTRA_PROJECT);
        AccountSession active = Accounts.active(this);
        String effectiveProj = (targetProject != null && !targetProject.isEmpty())
                ? targetProject
                : (active == null ? "" : active.projectId);
        String explicitProjName = in.getStringExtra(EXTRA_PROJECT_NAME);
        String effectiveProjName = (explicitProjName != null && !explicitProjName.trim().isEmpty())
                ? explicitProjName.trim()
                : ((active != null && effectiveProj.equals(active.projectId))
                        ? active.projectName
                        : effectiveProj);
        boolean scrollToComments = in.getBooleanExtra(EXTRA_SCROLL_TO_COMMENTS, false);
        long targetCommentId = in.getLongExtra(EXTRA_TARGET_COMMENT_ID, -1L);
        boolean simple = UiModeStore.isSimpleMode(this, active);
        Intent home = ShellActivity.intent(this, simple ? ShellActivity.SIMPLE_TAB_FEED : ShellActivity.TAB_HOME)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        Intent target = null;
        if ("review_group".equals(type) && ref != null && !ref.isEmpty()) {
            target = SimpleFeedDetailActivity.intentForReviewGroup(
                    this,
                    effectiveProj,
                    effectiveProjName,
                    ref,
                    in.getStringExtra(EXTRA_TITLE),
                    "");
        } else if ("unit".equals(type) && ref != null && !ref.isEmpty()) {
            if (simple) {
                target = SimpleFeedDetailActivity.intentForUnit(
                        this,
                        effectiveProj,
                        effectiveProjName,
                        ref,
                        in.getStringExtra(EXTRA_TITLE),
                        in.getStringExtra(EXTRA_UNIT_TYPE));
                if (scrollToComments || targetCommentId > 0) {
                    target.putExtra(SimpleFeedDetailActivity.EXTRA_SCROLL_TO_COMMENTS, true);
                }
                if (targetCommentId > 0) {
                    target.putExtra(SimpleFeedDetailActivity.EXTRA_TARGET_COMMENT_ID, targetCommentId);
                }
            } else {
                target = SimpleFeedDetailActivity.isReviewGroupRef(ref)
                        ? SimpleFeedDetailActivity.intentForReviewGroup(
                                this,
                                effectiveProj,
                                effectiveProjName,
                                ref,
                                in.getStringExtra(EXTRA_TITLE),
                                "")
                        : ("task".equals(in.getStringExtra(EXTRA_UNIT_TYPE))
                                ? TaskActivity.intent(this, ref)
                                : NodeActivity.intent(this, ref));
            }
        } else if ("session".equals(type) && ref != null && !ref.isEmpty()) {
            target = RunActivity.intent(this, ref, in.getStringExtra(EXTRA_TITLE), effectiveProj);
        }
        if (target == null) startActivity(home);
        else startActivities(new Intent[]{home, target});
        finish();
    }
}
