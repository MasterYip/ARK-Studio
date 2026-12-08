/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;
import java.util.List;
import org.junit.Test;

public final class EditorOutlineTest {
    @Test public void markdownSkipsFrontMatterAndCodeAndKeepsOffsetsInCrLfFiles() {
        String input="---\r\ntitle: ignored\r\n---\r\n# Start\r\n~~~md\r\n## ignore\r\n~~~\r\nSetext\r\nHeading\r\n---\r\n";
        List<EditorOutline> items=EditorOutline.read("notes.md",false,input);
        assertEquals(2,items.size());
        assertEquals(input.indexOf("# Start"),items.get(0).offset);
        assertEquals(input.indexOf("Setext"),items.get(1).offset);
        assertEquals("Setext Heading",items.get(1).label);
        assertEquals(8,items.get(1).line);
    }
    @Test public void symbolsKeepNestingAndSourcePositions() {
        List<EditorOutline> py=EditorOutline.read("thing.py",false,"class ClassOne:\n    async def nested(self):\n        pass\ndef root():\n");
        assertEquals(3,py.size());
        assertEquals(2,py.get(1).level);
        assertEquals(1,py.get(2).level);
        assertEquals("read",EditorOutline.read("file.ts",false,"export const read = (id: string) => id;").get(0).label);
    }
}
