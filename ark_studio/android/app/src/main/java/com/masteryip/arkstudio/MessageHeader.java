/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Typeface;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Ui;

/** Speaker name and model chip at the start of an assistant message header. */
final class MessageHeader {
    private MessageHeader() { }

    /**
     * Adds the speaker and model to {@code head}, limited to the width its fixed-size siblings
     * (time, copy icon) leave free. A long model name ellipsizes instead of pushing them out.
     */
    static void addIdentity(LinearLayout head, String speaker, String model) {
        Context c = head.getContext();
        LinearLayout identity = Ui.row(c);
        identity.addView(Ui.oneLine(Ui.label(c, speaker, 12, Ui.text(c), true)));
        if (!model.isEmpty()) {
            TextView chip = Ui.oneLine(Ui.label(c, model, 10, Ui.muted(c), false));
            chip.setTypeface(Typeface.MONOSPACE);
            chip.setBackground(Ui.rounded(Ui.codeBg(c), Ui.border(c), c, 4));
            chip.setPadding(Ui.dp(c, 5), Ui.dp(c, 1), Ui.dp(c, 5), Ui.dp(c, 1));
            identity.addView(chip, Ui.margins(c, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
        }
        head.addView(identity, Ui.lp(0, Ui.WRAP, 1));
    }
}
