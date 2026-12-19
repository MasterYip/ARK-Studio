/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.view.View;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.ui.Ui;

/** Places reading-feed cards one per row in narrow windows and side by side in wide ones. */
final class SimpleFeedGrid {
    private int columns = 1;
    private boolean lightStream;
    private LinearLayout openRow;
    private int openCount;

    void reset(int columns, boolean lightStream) {
        this.columns = Math.max(1, columns);
        this.lightStream = lightStream;
        openRow = null;
        openCount = 0;
    }

    /**
     * Adds {@code card} to {@code body}; returns whether a between-item separator belongs after it
     * (after every card in a single column, after each completed row in a grid).
     */
    boolean add(LinearLayout body, View card) {
        if (columns <= 1) {
            body.addView(card);
            return true;
        }
        Context c = body.getContext();
        if (openRow == null || openCount >= columns) {
            openRow = Ui.row(c);
            openRow.setGravity(android.view.Gravity.TOP);
            openRow.setWeightSum(columns);
            body.addView(openRow, Ui.lp(Ui.MATCH, Ui.WRAP));
            openCount = 0;
        }
        if (openCount > 0) {
            if (lightStream) {
                View line = new View(c);
                line.setBackgroundColor(ZhihuReviewCardView.zhihuHairline(c));
                openRow.addView(line, Ui.lp(Math.max(1, Ui.dp(c, 1)), Ui.MATCH));
            } else {
                openRow.addView(new View(c), Ui.lp(Ui.dp(c, 8), Ui.MATCH));
            }
        }
        openRow.addView(card, Ui.lp(0, Ui.MATCH, 1f));
        openCount++;
        return openCount >= columns;
    }
}
