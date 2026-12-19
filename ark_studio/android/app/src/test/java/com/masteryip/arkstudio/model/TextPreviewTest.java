/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.junit.Test;

import java.nio.charset.Charset;
import java.nio.charset.StandardCharsets;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

public class TextPreviewTest {
    @Test
    public void recognisesCommonTextExtensionsAndNames() {
        for (String name : new String[]{
                "notes.md", "config.toml", "settings.ini", "README", "Makefile", "Dockerfile",
                "schema.sql", "style.css", "index.html", "Main.kt", "lib.rs", "main.c",
                "app.yaml", "data.csv", "build.log", "Dockerfile.prod", "script.ps1",
                "go.mod", "go.sum", ".env", ".gitignore", "CMakeLists.txt"}) {
            assertTrue(name + " should be a known text hint", TextPreview.hasKnownTextHint(name));
            assertTrue(name + " should not be binary", !TextPreview.hasBinaryHint("", name));
        }
        assertTrue(TextPreview.isTextMime("text/plain; charset=utf-8"));
        assertTrue(TextPreview.isTextMime("text/markdown"));
        assertTrue(TextPreview.isTextMime("application/json"));
        assertTrue(TextPreview.isTextMime("application/x-yaml"));
        assertTrue(TextPreview.isTextMime("application/javascript"));
        assertTrue(TextPreview.isTextMime("application/ld+json"));
        assertFalse(TextPreview.isTextMime("application/octet-stream"));
        assertFalse(TextPreview.isTextMime("image/png"));
    }

    @Test
    public void recognisesBinaryHintsAndKeepsTypeScriptText() {
        assertTrue(TextPreview.hasBinaryHint("", "app.apk"));
        assertTrue(TextPreview.hasBinaryHint("", "archive.zip"));
        assertTrue(TextPreview.hasBinaryHint("", "photo.png"));
        assertTrue(TextPreview.hasBinaryHint("application/pdf", "report"));
        assertTrue(TextPreview.hasBinaryHint("video/mp4", "clip"));
        assertFalse(TextPreview.hasBinaryHint("", "component.ts"));
        assertTrue(TextPreview.hasKnownTextHint("component.ts"));
        assertFalse(TextPreview.hasBinaryHint("", "mystery.unknownext"));
        assertFalse(TextPreview.hasKnownTextHint("mystery.unknownext"));
    }

    @Test
    public void decodesUtf8Utf16AndGb18030WithFallback() {
        TextPreview.Decoded utf8 = TextPreview.decode("你好，世界\nline two".getBytes(StandardCharsets.UTF_8), false);
        assertNotNull(utf8);
        assertEquals("utf-8", utf8.encoding);
        assertEquals("你好，世界\nline two", utf8.text);

        byte[] bom = new byte[]{'h', 'i'};
        byte[] utf8Bom = new byte[]{(byte) 0xEF, (byte) 0xBB, (byte) 0xBF, bom[0], bom[1]};
        TextPreview.Decoded withBom = TextPreview.decode(utf8Bom, false);
        assertNotNull(withBom);
        assertEquals("hi", withBom.text);

        byte[] utf16le = "hello 中文".getBytes(StandardCharsets.UTF_16LE);
        byte[] le = new byte[utf16le.length + 2];
        le[0] = (byte) 0xFF;
        le[1] = (byte) 0xFE;
        System.arraycopy(utf16le, 0, le, 2, utf16le.length);
        TextPreview.Decoded dle = TextPreview.decode(le, false);
        assertNotNull(dle);
        assertEquals("utf-16le", dle.encoding);
        assertEquals("hello 中文", dle.text);

        byte[] utf16be = "hello 中文".getBytes(StandardCharsets.UTF_16BE);
        byte[] be = new byte[utf16be.length + 2];
        be[0] = (byte) 0xFE;
        be[1] = (byte) 0xFF;
        System.arraycopy(utf16be, 0, be, 2, utf16be.length);
        TextPreview.Decoded dbe = TextPreview.decode(be, false);
        assertNotNull(dbe);
        assertEquals("utf-16be", dbe.encoding);
        assertEquals("hello 中文", dbe.text);

        Charset gb = Charset.forName("GB18030");
        TextPreview.Decoded dgb = TextPreview.decode("中文配置文件\nkey=值".getBytes(gb), false);
        assertNotNull(dgb);
        assertEquals("gb18030", dgb.encoding);
        assertEquals("中文配置文件\nkey=值", dgb.text);
    }

    @Test
    public void rejectsBinaryPayloadsAndAcceptsEmptyText() {
        byte[] png = new byte[]{(byte) 0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0};
        assertNull(TextPreview.decode(png, false));
        byte[] zip = new byte[]{'P', 'K', 0x03, 0x04, 0, 0, 0, 0};
        assertNull(TextPreview.decode(zip, false));
        byte[] nul = "text\0binary".getBytes(StandardCharsets.UTF_8);
        assertNull(TextPreview.decode(nul, false));
        byte[] random = new byte[]{(byte) 0xFF, (byte) 0x00, (byte) 0xFE, (byte) 0x01, 0x02, 0x03, (byte) 0x80};
        assertNull(TextPreview.decode(random, false));
        TextPreview.Decoded empty = TextPreview.decode(new byte[0], false);
        assertNotNull(empty);
        assertEquals("", empty.text);
    }

    @Test
    public void trimsIncompleteTrailingUtf8WhenTruncated() {
        byte[] full = "中文截断测试".getBytes(StandardCharsets.UTF_8);
        byte[] cut = new byte[full.length - 1];
        System.arraycopy(full, 0, cut, 0, cut.length);
        TextPreview.Decoded decoded = TextPreview.decode(cut, true);
        assertNotNull(decoded);
        assertTrue(decoded.truncated);
        assertEquals("中文截断测", decoded.text);
        assertNull(TextPreview.decode(cut, false));
    }

    @Test
    public void detectsMarkdownAndMermaidWithoutExtensionHints() {
        assertTrue(TextPreview.hasMarkdownHint("text/markdown", "media-12"));
        assertTrue(TextPreview.hasMarkdownHint("", "report.md"));
        assertTrue(TextPreview.hasMarkdownHint("", "MD"));
        assertTrue(TextPreview.shouldRenderMarkdown("", "plain", "notes.markdown"));
        assertFalse(TextPreview.shouldRenderMarkdown("", "# comment\nprint('x')", "script.py"));

        String audit = "# ARK T-0743 v2.4.2 发布前全面测试报告\n\n**审计对象**：`3bde7902`\n- 结论\n";
        assertTrue(TextPreview.shouldRenderMarkdown("application/octet-stream", audit, "v2.4.2 发布前全面测试报告"));
        assertTrue(TextPreview.shouldRenderMarkdown("", audit, "notes.md"));
        assertTrue(TextPreview.shouldRenderMermaid("", "graph TD\nA-->B", "diagram.mmd"));
        assertTrue(TextPreview.shouldRenderMermaid("", "flowchart LR\nA-->B", "media-9"));
        assertFalse(TextPreview.shouldRenderMermaid("", "graph TD\nA-->B", "main.py"));
    }

    @Test
    public void extractsExtensionsFromUrlsAndDotfiles() {
        assertEquals("md", TextPreview.extOf("/files/notes.md?x=1#top"));
        assertEquals("", TextPreview.extOf("/api/media/12/raw?name=a.md#top"));
        assertEquals("yml", TextPreview.extOf("C:\\notes\\config.YML"));
        assertEquals("", TextPreview.extOf(".env"));
        assertEquals("", TextPreview.extOf("README"));
        assertEquals("md", TextPreview.cleanExt(".MD"));
        assertTrue(TextPreview.hasKnownTextHint(TextPreview.cleanExt("TOML")));
    }
}
