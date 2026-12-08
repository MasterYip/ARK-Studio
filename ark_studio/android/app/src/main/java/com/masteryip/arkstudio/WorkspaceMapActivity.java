/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;

import androidx.activity.OnBackPressedCallback;

/** The primary Map tab. Focused and topic graphs retain independent navigation stacks. */
public final class WorkspaceMapActivity extends GraphActivity {
    static final int OPEN_FLAGS =
            Intent.FLAG_ACTIVITY_REORDER_TO_FRONT
                    | Intent.FLAG_ACTIVITY_SINGLE_TOP
                    | Intent.FLAG_ACTIVITY_NO_ANIMATION;

    static Intent open(Context context) {
        return new Intent(context, WorkspaceMapActivity.class).addFlags(OPEN_FLAGS);
    }

    @Override
    protected boolean isPrimaryMap() {
        return true;
    }

    @Override
    protected void registerTabBack() {
        // Registered before ForceSurface.graphBack so 3D, filters, popovers and modals
        // consume Back first; otherwise Back switches to Home without destroying the live Map.
        getOnBackPressedDispatcher().addCallback(this, new OnBackPressedCallback(true) {
            @Override
            public void handleOnBackPressed() {
                startActivity(ShellActivity.workspaceTab(WorkspaceMapActivity.this, ShellActivity.TAB_HOME));
            }
        });
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        overridePendingTransition(0, 0);
        if (intent != null && intent.hasExtra("locate")) {
            locateOnLiveMap(intent.getStringExtra("locate"));
        }
    }
}
