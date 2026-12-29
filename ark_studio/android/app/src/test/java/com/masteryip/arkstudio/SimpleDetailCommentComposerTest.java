/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import android.view.KeyEvent;

import org.junit.Test;

public class SimpleDetailCommentComposerTest {
    @Test
    public void plainAndCtrlEnterSubmitWhenTextExists() {
        assertTrue(SimpleDetailCommentComposer.shouldSubmitOnEnter(
                KeyEvent.ACTION_DOWN, 0, 0, true, false));
        assertTrue(SimpleDetailCommentComposer.shouldSubmitOnEnter(
                KeyEvent.ACTION_DOWN, 0, KeyEvent.META_CTRL_ON, true, false));
    }

    @Test
    public void shiftEnterKeepsNewlineAndEmptyOrSendingDoesNotSubmit() {
        assertFalse(SimpleDetailCommentComposer.shouldSubmitOnEnter(
                KeyEvent.ACTION_DOWN, 0, KeyEvent.META_SHIFT_ON, true, false));
        assertFalse(SimpleDetailCommentComposer.shouldSubmitOnEnter(
                KeyEvent.ACTION_DOWN, 0, 0, false, false));
        assertFalse(SimpleDetailCommentComposer.shouldSubmitOnEnter(
                KeyEvent.ACTION_DOWN, 0, 0, true, true));
    }
}
