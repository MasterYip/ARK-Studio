/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/** Unit tests for {@link AssistantAttachments} multimodal/file validation and metadata parsing (T-0421). */
public class AssistantAttachmentsTest {

    @Test
    public void validatesAttachmentCountsAndByteLimitsMatchingServer() {
        List<AssistantAttachments.Draft> staged = new ArrayList<>();
        assertEquals(AssistantAttachments.ERR_EMPTY,
                AssistantAttachments.validateAdd(staged, "a.png", "image/png", 0));
        assertEquals(AssistantAttachments.ERR_IMAGE_TOO_LARGE,
                AssistantAttachments.validateAdd(staged, "huge.png", "image/png", AssistantAttachments.MAX_IMAGE_BYTES + 1));
        assertEquals(AssistantAttachments.ERR_FILE_TOO_LARGE,
                AssistantAttachments.validateAdd(staged, "big.log", "text/plain", AssistantAttachments.MAX_FILE_BYTES + 1));
        assertNull(AssistantAttachments.validateAdd(staged, "ok.png", "image/png", 4 * 1024 * 1024));

        // Total limit (14 MiB) across multiple images
        staged.add(new AssistantAttachments.Draft("img1.png", "image/png", 7 * 1024 * 1024, "AAAA", ""));
        staged.add(new AssistantAttachments.Draft("img2.png", "image/png", 6 * 1024 * 1024, "BBBB", ""));
        assertEquals(AssistantAttachments.ERR_TOTAL_TOO_LARGE,
                AssistantAttachments.validateAdd(staged, "img3.png", "image/png", 2 * 1024 * 1024));

        // Max count (6)
        List<AssistantAttachments.Draft> six = new ArrayList<>();
        for (int i = 0; i < AssistantAttachments.MAX_COUNT; i++) {
            six.add(new AssistantAttachments.Draft("f" + i + ".txt", "text/plain", 128, "AA==", ""));
        }
        assertEquals(AssistantAttachments.ERR_MAX_COUNT,
                AssistantAttachments.validateAdd(six, "f7.txt", "text/plain", 128));
    }

    @Test
    public void serializesPayloadAndStripsBase64FromPersistedMeta() throws Exception {
        AssistantAttachments.Draft img = new AssistantAttachments.Draft(
                "plot.png", "application/octet-stream", 18432, "BASE64DATA", "/api/media/project/9/raw");
        AssistantAttachments.Draft doc = new AssistantAttachments.Draft(
                "eval_cfg.yaml", "", 4096, "WU1M", "");

        assertTrue(img.isImage());
        assertEquals("image/png", img.mime);
        assertFalse(doc.isImage());
        assertEquals("text/yaml", doc.mime);

        JSONArray payload = AssistantAttachments.toPayloadArray(Arrays.asList(img, doc));
        assertEquals(2, payload.length());
        assertEquals("BASE64DATA", payload.getJSONObject(0).getString("data_base64"));
        assertEquals("/api/media/project/9/raw", payload.getJSONObject(0).getString("raw_url"));

        JSONArray metaArr = AssistantAttachments.toMetaArray(Arrays.asList(img, doc));
        assertFalse(metaArr.getJSONObject(0).has("data_base64"));
        assertEquals("image", metaArr.getJSONObject(0).getString("kind"));

        List<AssistantAttachments.MetaItem> parsed = AssistantAttachments.parseMeta(
                new JSONObject().put("attachments", metaArr));
        assertEquals(2, parsed.size());
        assertTrue(parsed.get(0).isImage());
        assertEquals("/api/media/project/9/raw", parsed.get(0).rawUrl);
        assertFalse(parsed.get(1).isImage());
        assertEquals("eval_cfg.yaml", parsed.get(1).name);

        assertEquals("plot.png, eval_cfg.yaml", AssistantAttachments.joinNames(Arrays.asList(img, doc)));
        assertEquals("512 B", AssistantAttachments.formatSize(512));
        assertEquals("18 KB", AssistantAttachments.formatSize(18432));
        assertEquals("1.5 MB", AssistantAttachments.formatSize(1572864));
    }
}
