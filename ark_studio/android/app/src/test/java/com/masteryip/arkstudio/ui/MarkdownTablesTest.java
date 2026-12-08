/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.Markdown;

import org.junit.Test;

import java.util.Arrays;
import java.util.List;

public class MarkdownTablesTest {

    @Test
    public void splitCellsRespectsEscapesBackticksAndLegacySeparators() {
        assertArrayEquals(new String[]{"A", "B", "C"},
                MarkdownTables.splitCells("| A | B | C |"));
        assertArrayEquals(new String[]{"A", "B", "C"},
                MarkdownTables.splitCells("A | B | C"));
        assertArrayEquals(new String[]{"X", "Y|Z", "W"},
                MarkdownTables.splitCells("| X | Y\\|Z | W |"));
        assertArrayEquals(new String[]{"a", "b|"},
                MarkdownTables.splitCells("| a | b\\|"));
        assertArrayEquals(new String[]{"Path", "C:\\\\", "Next"},
                MarkdownTables.splitCells("| Path | C:\\\\ | Next |"));
        assertArrayEquals(new String[]{"Expr", "`a | b`", "``x | y``"},
                MarkdownTables.splitCells("| Expr | `a | b` | ``x | y`` |"));
        assertArrayEquals(new String[]{"Expr", "`a | b`"},
                MarkdownTables.splitCells("| Expr | `a \\| b` |"));
        assertArrayEquals(new String[]{"A", "", "C"},
                MarkdownTables.splitCells("| A |  | C |"));
        assertArrayEquals(new String[]{"File", "Status", "Lines"},
                MarkdownTables.splitCells("File  │  Status  │  Lines"));
        assertArrayEquals(new String[]{"`a | b`", "X|Y"},
                MarkdownTables.splitCells("`a | b`  │  X|Y"));
        assertArrayEquals(new String[0], MarkdownTables.splitCells(null));
        assertArrayEquals(new String[0], MarkdownTables.splitCells("   "));
    }

    @Test
    public void delimiterDetectionAndAlignmentParsing() {
        assertTrue(MarkdownTables.isDelimiterRow("| --- | :---: | ---: |"));
        assertTrue(MarkdownTables.isDelimiterRow("--- | :---: | ---:"));
        assertTrue(MarkdownTables.isDelimiterRow("| :--- | - |"));
        assertFalse(MarkdownTables.isDelimiterRow("---"));
        assertFalse(MarkdownTables.isDelimiterRow("| | |"));
        assertFalse(MarkdownTables.isDelimiterRow("| : | : |"));
        assertFalse(MarkdownTables.isDelimiterRow("| - | value |"));
        assertFalse(MarkdownTables.isDelimiterRow(null));

        MarkdownTables.Align[] aligns = MarkdownTables.parseAlignments("| :--- | :---: | ---: |", 4);
        assertArrayEquals(
                new MarkdownTables.Align[]{
                        MarkdownTables.Align.LEFT,
                        MarkdownTables.Align.CENTER,
                        MarkdownTables.Align.RIGHT,
                        MarkdownTables.Align.LEFT
                },
                aligns);
    }

    @Test
    public void parseNormalizesRaggedRowsAndPreservesAlignments() {
        String md = "| Name | Score | Notes |\n"
                + "| :--- | ---: | :---: |\n"
                + "| Alice | 98 |\n"
                + "| Bob | 75 | ok | extra |";
        MarkdownTables.ParsedTable t = MarkdownTables.parse(md);
        assertEquals(4, t.colCount);
        assertEquals(Arrays.asList("Name", "Score", "Notes", ""), t.headers);
        assertEquals(2, t.rows.size());
        assertEquals(Arrays.asList("Alice", "98", "", ""), t.rows.get(0));
        assertEquals(Arrays.asList("Bob", "75", "ok", "extra"), t.rows.get(1));
        assertEquals(Arrays.asList(
                MarkdownTables.Align.LEFT,
                MarkdownTables.Align.RIGHT,
                MarkdownTables.Align.CENTER,
                MarkdownTables.Align.LEFT), t.alignments);
    }

    @Test
    public void markdownParseSupportsOuterPipeLessAndPreservesSourceAndEscapes() {
        String md = "Intro paragraph\n\n"
                + "Item | Expr | Score\n"
                + "--- | :---: | ---:\n"
                + "one | `a | b` | 10\n"
                + "two | foo\\|bar | -\n";
        List<Markdown.Block> blocks = Markdown.parse(md);
        assertEquals(2, blocks.size());
        assertEquals(Markdown.Kind.PARAGRAPH, blocks.get(0).kind);
        Markdown.Block tableBlock = blocks.get(1);
        assertEquals(Markdown.Kind.TABLE, tableBlock.kind);
        assertNotNull(tableBlock.source);

        MarkdownTables.ParsedTable parsed = MarkdownTables.parse(tableBlock.source);
        assertEquals(3, parsed.colCount);
        assertEquals(Arrays.asList("Item", "Expr", "Score"), parsed.headers);
        assertEquals(Arrays.asList(
                MarkdownTables.Align.LEFT,
                MarkdownTables.Align.CENTER,
                MarkdownTables.Align.RIGHT), parsed.alignments);
        assertEquals(2, parsed.rows.size());
        assertEquals(Arrays.asList("one", "`a | b`", "10"), parsed.rows.get(0));
        assertEquals(Arrays.asList("two", "foo|bar", "-"), parsed.rows.get(1));

        // Legacy raw remains backward-compatible and also uncorrupted.
        String[] legacyRows = tableBlock.raw.split("\n");
        assertEquals(3, legacyRows.length);
        assertArrayEquals(new String[]{"one", "`a | b`", "10"}, MarkdownView.tableCells(legacyRows[1]));
    }

    @Test
    public void markdownParseDoesNotDropHyphenDataRowOrMisparseRuleAfterPipeParagraph() {
        String md = "Choose A | B\n---\n\n| Key | Val |\n| --- | --- |\n| - | - |";
        List<Markdown.Block> blocks = Markdown.parse(md);
        Markdown.Block tableBlock = blocks.get(blocks.size() - 1);
        assertEquals(Markdown.Kind.TABLE, tableBlock.kind);
        MarkdownTables.ParsedTable parsed = MarkdownTables.parse(tableBlock.source);
        assertEquals(1, parsed.rows.size());
        assertEquals(Arrays.asList("-", "-"), parsed.rows.get(0));
    }

    @Test
    public void shouldScrollHorizontallyDecidesCompactVsWide() {
        MarkdownTables.ParsedTable twoCol = MarkdownTables.parse(
                "| 能用什么 | 说明 |\n| --- | --- |\n| ARK 面板 | 一段很长的中文说明文本，用来验证双列表格不会开启横向滚动，而是直接按权重自适应换行展示。 |");
        assertFalse(MarkdownTables.shouldScrollHorizontally(twoCol));

        MarkdownTables.ParsedTable threeColNormal = MarkdownTables.parse(
                "| File | Status | Summary |\n| --- | --- | --- |\n| `Ui.java` | Done | 完整支持中文长段说明与自动换行 |");
        assertFalse(MarkdownTables.shouldScrollHorizontally(threeColNormal));

        // Markdown link with long URL but short visible label should stay compact!
        MarkdownTables.ParsedTable threeColLink = MarkdownTables.parse(
                "| File | Link | Notes |\n| --- | --- | --- |\n"
                        + "| App | [docs](https://example.com/very/long/unbreakable/url/that/exceeds/fifty/chars) | ok |");
        assertFalse(MarkdownTables.shouldScrollHorizontally(threeColLink));

        // 3-col table with an excessively wide unbreakable visible token scrolls horizontally.
        MarkdownTables.ParsedTable threeColHugeToken = MarkdownTables.parse(
                "| Key | Token | Notes |\n| --- | --- | --- |\n"
                        + "| sha | abcdef0123456789abcdef0123456789abcdef | hash |");
        assertTrue(MarkdownTables.shouldScrollHorizontally(threeColHugeToken));

        // 4+ columns always scroll horizontally.
        MarkdownTables.ParsedTable fourCol = MarkdownTables.parse(
                "| A | B | C | D |\n| --- | --- | --- | --- |\n| 1 | 2 | 3 | 4 |");
        assertTrue(MarkdownTables.shouldScrollHorizontally(fourCol));
    }

    @Test
    public void compactColumnWeightsSumToOneAndRespectFloorsAndProportions() {
        // 1-col
        MarkdownTables.ParsedTable oneCol = MarkdownTables.parse("| Solo |\n| --- |\n| value |");
        assertArrayEquals(new float[]{1.0f}, MarkdownTables.compactColumnWeights(oneCol), 1e-5f);

        // 2-col Chinese short label vs 300-char explanation
        StringBuilder longExplanation = new StringBuilder();
        for (int i = 0; i < 15; i++) {
            longExplanation.append("详细的排查步骤与结论说明内容，确保在窄屏下能够自然换行。");
        }
        MarkdownTables.ParsedTable twoColAsymmetric = MarkdownTables.parse(
                "| 能用什么 | 详细说明 |\n| --- | --- |\n| 本地模型 | " + longExplanation + " |");
        float[] w2 = MarkdownTables.compactColumnWeights(twoColAsymmetric);
        assertEquals(2, w2.length);
        assertEquals(1.0f, w2[0] + w2[1], 1e-4f);
        assertTrue("short col keeps readable floor >= 0.24: " + w2[0], w2[0] >= 0.24f);
        assertTrue("explanation col gets dominant share (~68-76%): " + w2[1], w2[1] >= 0.65f && w2[1] <= 0.76f);

        // 3-col extreme ratio still honors >= 0.20 floor for every column and sums to 1.0f
        MarkdownTables.ParsedTable threeColExtreme = MarkdownTables.parse(
                "| # | Ok | Detail |\n| --- | --- | --- |\n| 1 | Y | " + longExplanation + " |");
        float[] w3 = MarkdownTables.compactColumnWeights(threeColExtreme);
        assertEquals(3, w3.length);
        assertEquals(1.0f, w3[0] + w3[1] + w3[2], 1e-4f);
        for (float w : w3) {
            assertTrue("every 3-col weight >= 0.20: " + w, w >= 0.20f - 1e-5f);
        }
        assertTrue("detail col widest", w3[2] > w3[0] && w3[2] > w3[1]);
    }

    @Test
    public void wideColumnWidthsDpClampedToExpectedRange() {
        MarkdownTables.ParsedTable wide = MarkdownTables.parse(
                "| ID | File | Status | Description |\n"
                        + "| --- | --- | --- | --- |\n"
                        + "| 1 | `RunActivity.java` | Done | "
                        + "A very long explanation that should be clamped cleanly at the upper bound of 210dp for readability |");
        int[] widths = MarkdownTables.wideColumnWidthsDp(wide);
        assertEquals(4, widths.length);
        for (int dp : widths) {
            assertTrue("width within [76, 210]: " + dp, dp >= 76 && dp <= 210);
        }
        assertEquals(76, widths[0]);
        assertTrue("medium file col wider than ID", widths[1] > widths[0]);
        assertEquals(210, widths[3]);
    }
}
