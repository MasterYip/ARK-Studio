/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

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
                "详见 F-0024#apk、T-0218 与 media:1158；`F-0024` 转为胶囊，`ark-shell-v614` 和 SHA-256 及 UTF-8 不应转链。");
        List<String> hrefs = new ArrayList<>();
        List<String> codes = new ArrayList<>();
        for (Markdown.Span span : inline.spans) {
            if (span.type == Markdown.Span.LINK) hrefs.add(span.href);
            if (span.type == Markdown.Span.CODE) codes.add(inline.text.substring(span.start, span.end));
        }
        assertEquals(4, hrefs.size());
        assertTrue(hrefs.contains("F-0024#apk"));
        assertTrue(hrefs.contains("T-0218"));
        assertTrue(hrefs.contains("media:1158"));
        assertTrue(hrefs.contains("F-0024"));
        assertEquals(1, codes.size());
        assertEquals("ark-shell-v614", codes.get(0));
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

    @Test
    public void backtickUnitAndMediaRefsConvertToClickableLinksWithoutAffectingOrdinaryCode() {
        Markdown.Inline inline = Markdown.inline(
                "合并 `T-0366`、`T-0367`..`T-0370`、`T-0381 / T-0382`、`T-0381#delivery-vc56`、`RG-47`、`media:1457`，"
                        + "保留 `ark-shell-v614` 与 `T-0381 foo bar`。");
        List<String> hrefs = new ArrayList<>();
        List<String> codes = new ArrayList<>();
        for (Markdown.Span span : inline.spans) {
            if (span.type == Markdown.Span.LINK) hrefs.add(span.href);
            if (span.type == Markdown.Span.CODE) codes.add(inline.text.substring(span.start, span.end));
        }
        assertTrue(hrefs.contains("T-0366"));
        assertTrue(hrefs.contains("T-0367"));
        assertTrue(hrefs.contains("T-0370"));
        assertTrue(hrefs.contains("T-0381"));
        assertTrue(hrefs.contains("T-0382"));
        assertTrue(hrefs.contains("T-0381#delivery-vc56"));
        assertTrue(hrefs.contains("RG-47"));
        assertTrue(hrefs.contains("media:1457"));
        assertEquals(8, hrefs.size());
        assertEquals(2, codes.size());
        assertTrue(codes.contains("ark-shell-v614"));
        assertTrue(codes.contains("T-0381 foo bar"));

        Markdown.Inline compactRange = Markdown.inline("范围 `T-0367..T-0370` 完成。");
        List<String> rangeHrefs = new ArrayList<>();
        for (Markdown.Span span : compactRange.spans) {
            if (span.type == Markdown.Span.LINK) rangeHrefs.add(span.href);
        }
        assertEquals(2, rangeHrefs.size());
        assertEquals("T-0367", rangeHrefs.get(0));
        assertEquals("T-0370", rangeHrefs.get(1));
    }

    @Test
    public void mermaidDetectionAndEmbeddedFenceClosingParityWorkProperly() {
        assertTrue(Markdown.needsWebRender("```mermaid\nflowchart TD\nA-->B\n```"));
        assertTrue(Markdown.needsWebRender("```mmd\nsequenceDiagram\nA->>B: hi\n```"));
        assertTrue(Markdown.needsWebRender("> ```mermaid\n> graph LR\n> A-->B\n> ```"));

        // Four-backtick outer fence containing a three-backtick snippet must NOT invert fence parity
        String nestedThenMermaid = "````markdown\n```python\nprint('hi')\n```\n````\n\n```mermaid\ngraph TD\nA-->B\n```";
        assertTrue(Markdown.needsWebRender(nestedThenMermaid));
    }

    @Test
    public void obsidianWikilinksStripBracketsAndSupportCrossProjectAnchorsAliasesAndEscapes() {
        // 1. Exact T-0221 screenshot pattern: [[T-0152]] / [[T-0154]] and [[T-0200]] / [[X-0142]]
        Markdown.Inline t0221 = Markdown.inline("复用 [[T-0152]] / [[T-0154]] 与 [[T-0200]] / [[X-0142]]。");
        assertEquals("复用 T-0152 / T-0154 与 T-0200 / X-0142。", t0221.text);
        List<String> hrefs = new ArrayList<>();
        List<String> labels = new ArrayList<>();
        for (Markdown.Span span : t0221.spans) {
            if (span.type == Markdown.Span.LINK) {
                hrefs.add(span.href);
                labels.add(t0221.text.substring(span.start, span.end));
            }
        }
        assertArrayEquals(new String[]{"T-0152", "T-0154", "T-0200", "X-0142"}, hrefs.toArray(new String[0]));
        assertArrayEquals(new String[]{"T-0152", "T-0154", "T-0200", "X-0142"}, labels.toArray(new String[0]));

        // 2. Cross-project, heading anchor, alias, media, session, and escaped literal \[[T-0152]]
        Markdown.Inline rich = Markdown.inline(
                "跨项目 [[prj_4ff3b6973d/T-0042]]、锚点 [[T-0152#plan]]、别名 [[T-0152#plan|实施方案]]、"
                        + "附件 [[media:1462]]、会话 [[session:s_20261130114140658bb8]]、转义 \\[[T-0152]]、"
                        + "数组 [[0, 1], [2, 3]]。");
        assertEquals(
                "跨项目 prj_4ff3b6973d/T-0042、锚点 T-0152#plan、别名 实施方案、"
                        + "附件 media:1462、会话 session:s_20261130114140658bb8、转义 [[T-0152]]、"
                        + "数组 [[0, 1], [2, 3]]。",
                rich.text);
        List<String> richHrefs = new ArrayList<>();
        List<String> richLabels = new ArrayList<>();
        for (Markdown.Span span : rich.spans) {
            if (span.type == Markdown.Span.LINK) {
                richHrefs.add(span.href);
                richLabels.add(rich.text.substring(span.start, span.end));
            }
        }
        assertArrayEquals(new String[]{
                "prj_4ff3b6973d/T-0042", "T-0152#plan", "T-0152#plan",
                "media:1462", "session:s_20261130114140658bb8"
        }, richHrefs.toArray(new String[0]));
        assertArrayEquals(new String[]{
                "prj_4ff3b6973d/T-0042", "T-0152#plan", "实施方案",
                "media:1462", "session:s_20261130114140658bb8"
        }, richLabels.toArray(new String[0]));

        // 3. Backtick-wrapped wikilinks & compact wikilink lists also strip [[ ]] cleanly
        Markdown.Inline backtickWiki = Markdown.inline("单个 `[[T-0152]]` 与列表 `[[T-0152]] / [[T-0154]]`。");
        assertEquals("单个 T-0152 与列表 T-0152 / T-0154。", backtickWiki.text);
        List<String> btHrefs = new ArrayList<>();
        for (Markdown.Span span : backtickWiki.spans) {
            if (span.type == Markdown.Span.LINK) btHrefs.add(span.href);
        }
        assertArrayEquals(new String[]{"T-0152", "T-0152", "T-0154"}, btHrefs.toArray(new String[0]));
    }

    @Test
    public void bareDesktopRefsMediaPathsSessionsAndTaskPathsAlignWithDesktop() {
        Markdown.Inline inline = Markdown.inline(
                "跨项目 prj_ab12/T-0042、显式 unit:D-0202、运行 RUN-0012、裸附件 /api/media/1462/raw、"
                        + "会话 session:s_20261130114140658bb8、任务路径 task:20261207_T-0399/artifacts/a.png（说明）"
                        + "与反引号 `task:20261207_T-0399/logs/run.log`。");
        List<String> hrefs = new ArrayList<>();
        for (Markdown.Span span : inline.spans) {
            if (span.type == Markdown.Span.LINK) hrefs.add(span.href);
        }
        assertTrue(hrefs.contains("prj_ab12/T-0042"));
        assertTrue(hrefs.contains("unit:D-0202"));
        assertTrue(hrefs.contains("RUN-0012"));
        assertTrue(hrefs.contains("/api/media/1462/raw"));
        assertTrue(hrefs.contains("session:s_20261130114140658bb8"));
        assertTrue(hrefs.contains("task:20261207_T-0399/artifacts/a.png"));
        assertTrue(hrefs.contains("task:20261207_T-0399/logs/run.log"));
        assertEquals(7, hrefs.size());

        assertEquals("unit", Markdown.linkKind("prj_ab12/T-0042#plan"));
        assertEquals("unit", Markdown.linkKind("RUN-0012"));
        assertEquals("media", Markdown.linkKind("/api/media/1462/raw"));
        assertEquals("session", Markdown.linkKind("session:s_20261130114140658bb8"));
        assertEquals("session", Markdown.linkKind("s_20261130114140658bb8"));
        assertEquals("file", Markdown.linkKind("task:20261207_T-0399/artifacts/a.png"));
    }

    @Test
    public void streamingMarkdownAutoClosesHalfStreamedFencesCodeAndBold() {
        // 1. Unclosed fenced code block closes cleanly and parses as a CODE block
        String openCode = "### 分析\n```python\ndef run():\n    return 42";
        String preparedCode = Markdown.prepareStreamingMarkdown(openCode);
        assertEquals("### 分析\n```python\ndef run():\n    return 42\n```", preparedCode);
        List<Markdown.Block> codeBlocks = Markdown.parse(preparedCode);
        assertEquals(2, codeBlocks.size());
        assertEquals(Markdown.Kind.HEADING, codeBlocks.get(0).kind);
        assertEquals(Markdown.Kind.CODE, codeBlocks.get(1).kind);
        assertEquals("python", codeBlocks.get(1).lang);

        // 2. Unclosed trailing bold & inline code auto-close cleanly without leaking markers
        String openBold = "已完成 **流式渲染";
        Markdown.Inline boldInline = Markdown.inline(Markdown.prepareStreamingMarkdown(openBold));
        assertEquals("已完成 流式渲染", boldInline.text);
        assertTrue(boldInline.spans.stream().anyMatch(s -> s.type == Markdown.Span.BOLD));

        String openInlineCode = "调用 `MarkdownView.renderNative";
        Markdown.Inline codeInline = Markdown.inline(Markdown.prepareStreamingMarkdown(openInlineCode));
        assertEquals("调用 MarkdownView.renderNative", codeInline.text);
        assertTrue(codeInline.spans.stream().anyMatch(s -> s.type == Markdown.Span.CODE));

        // 3. Dangling empty marker at exact end is stripped rather than emitting empty ****
        assertEquals("已完成 ", Markdown.prepareStreamingMarkdown("已完成 **"));
        assertEquals("调用 ", Markdown.prepareStreamingMarkdown("调用 `"));

        // 4. Complete Markdown passes through untouched
        String complete = "已验证 **粗体**、`code` 与 `T-0425`。";
        assertEquals(complete, Markdown.prepareStreamingMarkdown(complete));
    }
}
