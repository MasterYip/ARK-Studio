/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.widget.Button;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.ui.*;

import org.json.JSONObject;

public final class InviteActivity extends BaseActivity {
    private String token;

    static Intent intent(Context c, String token) {
        return new Intent(c, InviteActivity.class).putExtra("invite", token);
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (!ready()) return;
        token = getIntent().getStringExtra("invite");
        buildFrame(getString(R.string.project_invitation), true);
        reload();
    }

    @Override
    protected void reload() {
        // Preview is public and reveals only the project the invitation names.
        Async.run(
                this,
                () ->
                        new ArkClient(session.serverUrl, null)
                                .post(
                                        "/api/auth/invite/preview",
                                        new JSONObject().put("token", token)),
                data -> {
                    doneRefreshing();
                    content.removeAllViews();
                    JSONObject p = data.optJSONObject("project"),
                            author = data.optJSONObject("inviter");
                    if (p == null) {
                        content.addView(
                                Ui.body(
                                        this,
                                        getString(R.string.invite_state, data.optString("state"))));
                        return;
                    }
                    content.addView(Ui.heading(this, p.optString("name")));
                    content.addView(Ui.body(this, Labels.of(this, data.optString("permission"))));
                    if (author != null)
                        content.addView(
                                Ui.small(
                                        this,
                                        author.optString(
                                                "display_name", author.optString("username"))));
                    if (!AccountSession.SOURCE_PASSWORD.equals(session.source)
                            || "read_only".equals(session.permission)) {
                        content.addView(Ui.body(this, getString(R.string.invite_signin)));
                        return;
                    }
                    Button join = Ui.button(this, getString(R.string.invite_join), true, false);
                    content.addView(join);
                    join.setOnClickListener(
                            v -> {
                                join.setEnabled(false);
                                Async.run(
                                        this,
                                        () ->
                                                api.post(
                                                        "/api/mobile/session/invite",
                                                        new JSONObject().put("token", token)),
                                        result -> {
                                            JSONObject project = result.optJSONObject("project");
                                            String id =
                                                    project == null
                                                            ? p.optString("id")
                                                            : project.optString("id");
                                            openProjectDestination(
                                                    id,
                                                    p.optString("name"),
                                                    ShellActivity.intent(
                                                            this, ShellActivity.TAB_HOME));
                                        },
                                        error -> {
                                            join.setEnabled(true);
                                            toastError(error);
                                        });
                            });
                },
                this::showError);
    }
}
