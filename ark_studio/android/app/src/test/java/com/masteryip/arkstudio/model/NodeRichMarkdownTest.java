package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.ui.MarkdownView;

import org.junit.Test;

import java.util.ArrayList;
import java.util.List;

public class NodeRichMarkdownTest {

    @Test
    public void standaloneMarkdownImageParsesAsImageBlock() {
        String md = "## 截图 {#shots}\n\n![Execute › GPU 面板真机效果](media:1149)\n\n*说明文字*";
        List<Markdown.Block> blocks = Markdown.parse(md);
        assertEquals(3, blocks.size());
        assertEquals(Markdown.Kind.HEADING, blocks.get(0).kind);
        assertEquals(Markdown.Kind.IMAGE, blocks.get(1).kind);
        assertEquals("Execute › GPU 面板真机效果", blocks.get(1).marker);
        assertEquals("media:1149", blocks.get(1).raw);
        assertEquals(Markdown.Kind.PARAGRAPH, blocks.get(2).kind);
    }

    @Test
    public void linkKindDistinguishesUnitsMediaAnchorsFilesAndUrls() {
        assertEquals("unit", Markdown.linkKind("F-0024"));
        assertEquals("unit", Markdown.linkKind("T-0218#apk"));
        assertEquals("unit", Markdown.linkKind("unit:Q-0006"));
        assertEquals("unit", Markdown.linkKind("/api/units/F-0024"));
        assertEquals("unit", Markdown.linkKind("?unit=T-0218#fixes"));

        assertEquals("media", Markdown.linkKind("media:1158"));
        assertEquals("media", Markdown.linkKind("media:42@0:08-0:12"));
        assertEquals("media", Markdown.linkKind("/api/media/1158/raw"));

        assertEquals("anchor", Markdown.linkKind("#polish-r3"));
        assertEquals("anchor", Markdown.linkKind("#apk"));

        assertEquals("file", Markdown.linkKind("file:///data/app-preview.apk"));

        assertEquals("url", Markdown.linkKind("https://example.com/docs"));
        assertEquals("url", Markdown.linkKind("#/research/review"));
    }

    @Test
    public void inlineAutoLinkifiesBareUnitAndMediaRefsWithoutTouchingCodeOrHashes() {
        Markdown.Inline inline = Markdown.inline(
                "详见 F-0024#apk、T-0218 与 media:1158；`F-0024` 和 SHA-256 及 UTF-8 不应转链。");
        List<String> hrefs = new ArrayList<>();
        for (Markdown.Span span : inline.spans) {
            if (span.type == Markdown.Span.LINK) hrefs.add(span.href);
        }
        assertEquals(3, hrefs.size());
        assertTrue(hrefs.contains("F-0024#apk"));
        assertTrue(hrefs.contains("T-0218"));
        assertTrue(hrefs.contains("media:1158"));
    }

    @Test
    public void markdownViewSplitsTableCellsForBothParsedAndRawPipeRows() {
        List<Markdown.Block> blocks = Markdown.parse("| 验证项 | 结果 |\n| --- | --- |\n| 单测 | **175/175** |");
        assertEquals(1, blocks.size());
        String[] rows = blocks.get(0).raw.split("\n");
        assertArrayEquals(new String[]{"验证项", "结果"}, MarkdownView.tableCells(rows[0]));
        assertArrayEquals(new String[]{"单测", "**175/175**"}, MarkdownView.tableCells(rows[1]));
        assertArrayEquals(new String[]{"X", "Y|Z"}, MarkdownView.tableCells("| X | Y\\|Z |"));
    }
}
