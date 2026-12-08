/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.Markdown;

import org.junit.Test;

import java.util.List;

public class SessionRichUiTest {

    @Test
    public void sessionProseSplitsBothParsedUnicodeAndRawPipeTableRows() {
        String md = "| File | Status | Lines |\n| --- | --- | --- |\n| `RunActivity.java` | Done | +120 |";
        List<Markdown.Block> blocks = Markdown.parse(md);
        assertEquals(1, blocks.size());
        assertEquals(Markdown.Kind.TABLE, blocks.get(0).kind);

        String[] rows = blocks.get(0).raw.split("\n");
        assertEquals(2, rows.length);
        assertArrayEquals(new String[]{"File", "Status", "Lines"}, SessionProse.tableCells(rows[0]));
        assertArrayEquals(new String[]{"`RunActivity.java`", "Done", "+120"}, SessionProse.tableCells(rows[1]));

        assertArrayEquals(new String[]{"A", "B|C", "D"},
                SessionProse.tableCells("| A | B\\|C | D |"));
    }

    @Test
    public void sessionCodeClassifiesAndDetectsDiffs() {
        assertEquals("hunk", SessionCode.diffLineKind("@@ -12,4 +12,8 @@"));
        assertEquals("hunk", SessionCode.diffLineKind("*** Update File: RunActivity.java"));
        assertEquals("hunk", SessionCode.diffLineKind("+++ b/RunActivity.java"));
        assertEquals("hunk", SessionCode.diffLineKind("--- a/RunActivity.java"));
        assertEquals("add", SessionCode.diffLineKind("+    root.setBackgroundColor(Ui.bg(this));"));
        assertEquals("del", SessionCode.diffLineKind("-    root.setBackgroundColor(Ui.cardColor(this));"));
        assertEquals("", SessionCode.diffLineKind("     unchanged context"));

        assertTrue(SessionCode.looksLikeDiff("@@ -1,2 +1,2 @@\n-old\n+new"));
        assertTrue(SessionCode.looksLikeDiff("+a\n+b\n-c\n"));
        assertFalse(SessionCode.looksLikeDiff("normal command output\nline 2\n"));
    }

    @Test
    public void sessionCodeHandlesNullAndUnsupportedLanguages() {
        assertEquals("", SessionCode.highlight(null, "java", false).toString());
        assertEquals("plain text", SessionCode.highlight("plain text", "unknown", false).toString());
        assertEquals("plain text", SessionCode.highlight("plain text", null, true).toString());
    }
}
