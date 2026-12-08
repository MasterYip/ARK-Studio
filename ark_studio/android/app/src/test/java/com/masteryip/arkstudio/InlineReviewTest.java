/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;
import java.util.Arrays;
import org.junit.Test;
import static org.junit.Assert.assertEquals;

public class InlineReviewTest {
    @Test public void onlyQuickOptionsInsideTheHeadingAreCopied() {
        String body="- unrelated\n## Options\n- Coastal sample\n2) Offshore sample\n## Evidence\n- Later";
        assertEquals(Arrays.asList("Coastal sample","Offshore sample"),InlineReview.options(body));
        assertEquals(Arrays.asList("允许"),InlineReview.options("选项：\n- 允许"));
    }

    @Test public void optionLabelsStripInlineMarkdownDelimiters() {
        String body = "### 可选项\n- **采用 `1080×2400` 基准（推荐）** — 对齐旗舰机型\n- __双分辨率矩阵__ — 覆盖紧凑屏";
        assertEquals(
                Arrays.asList("采用 1080×2400 基准（推荐） — 对齐旗舰机型", "双分辨率矩阵 — 覆盖紧凑屏"),
                InlineReview.options(body));
    }
}
