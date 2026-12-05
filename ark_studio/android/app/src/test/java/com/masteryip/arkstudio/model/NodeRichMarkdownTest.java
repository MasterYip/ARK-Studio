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

    @Test
    public void reviewNoteAnchorLinksAndExperimentReviewGroupRefsParseCleanly() {
        String note = "请查收 [总览对照](#overview)、[Arm D1/D2 6-split 明细](#arm_d1) 与 [Arm D3 配对曲线](#arm_d3)，"
                + "并在 [下一步建议](#next) 中拍板。详见 X-0142 与 RG-12。";
        Markdown.Inline inline = Markdown.inline(note);
        assertEquals("请查收 总览对照、Arm D1/D2 6-split 明细 与 Arm D3 配对曲线，并在 下一步建议 中拍板。详见 X-0142 与 RG-12。",
                inline.text);
        List<String> hrefs = new ArrayList<>();
        for (Markdown.Span span : inline.spans) {
            if (span.type == Markdown.Span.LINK) hrefs.add(span.href);
        }
        assertEquals(6, hrefs.size());
        assertEquals("#overview", hrefs.get(0));
        assertEquals("#arm_d1", hrefs.get(1));
        assertEquals("#arm_d3", hrefs.get(2));
        assertEquals("#next", hrefs.get(3));
        assertEquals("X-0142", hrefs.get(4));
        assertEquals("RG-12", hrefs.get(5));
        assertEquals("anchor", Markdown.linkKind("#arm_d1"));
        assertEquals("unit", Markdown.linkKind("X-0142"));
        assertEquals("unit", Markdown.linkKind("RG-12"));
    }

    @Test
    public void bareWebUrlsAndInlineCodeUrlsLinkifyWithCjkCutoffAndFilenameExclusion() {
        assertEquals("https://example.com/a", Markdown.bareUrlEnd("https://example.com/a（点击查看）"));
        assertEquals("https://en.wikipedia.org/wiki/Foo_(bar)",
                Markdown.bareUrlEnd("https://en.wikipedia.org/wiki/Foo_(bar))."));
        assertEquals("https://www.example.com/docs", Markdown.normalizeBareWebUrl("www.example.com/docs"));
        assertEquals("http://localhost:8890/home", Markdown.normalizeBareWebUrl("localhost:8890/home"));
        assertEquals("http://127.0.0.1:8890", Markdown.normalizeBareWebUrl("127.0.0.1:8890"));
        assertEquals("https://github.com/MasterYip/ARK-Studio",
                Markdown.normalizeBareWebUrl("github.com/MasterYip/ARK-Studio"));
        assertEquals("https://arxiv.org", Markdown.normalizeBareWebUrl("arxiv.org"));

        // Filenames and unsafe schemes must NOT become web URLs
        assertEquals("", Markdown.normalizeBareWebUrl("app.js"));
        assertEquals("", Markdown.normalizeBareWebUrl("manifest.go"));
        assertEquals("", Markdown.normalizeBareWebUrl("README.md"));
        assertEquals("", Markdown.normalizeBareWebUrl("color-tokens.json"));
        assertEquals("", Markdown.normalizeBareWebUrl("model.ai"));
        assertEquals("", Markdown.normalizeBareWebUrl("javascript:alert(1)"));

        Markdown.Inline inline = Markdown.inline(
                "访问 https://example.com/docs（中文） 或 www.example.com/guide 和 github.com/MasterYip/ARK-Studio，"
                        + "行内 `https://example.com/code` 与 `arxiv.org`，"
                        + "省略协议 [官网](example.com/home)；"
                        + "排除 app.js、README.md、alice@example.com。");
        List<String> hrefs = new ArrayList<>();
        for (Markdown.Span span : inline.spans) {
            if (span.type == Markdown.Span.LINK) hrefs.add(span.href);
        }
        assertTrue(hrefs.contains("https://example.com/docs"));
        assertTrue(hrefs.contains("https://www.example.com/guide"));
        assertTrue(hrefs.contains("https://github.com/MasterYip/ARK-Studio"));
        assertTrue(hrefs.contains("https://example.com/code"));
        assertTrue(hrefs.contains("https://arxiv.org"));
        assertTrue(hrefs.contains("https://example.com/home"));
        assertEquals(6, hrefs.size());
    }
}
