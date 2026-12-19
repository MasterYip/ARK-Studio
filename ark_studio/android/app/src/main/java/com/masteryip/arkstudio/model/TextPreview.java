/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.Charset;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;

/**
 * Shared detection and decoding for in-app text file previews (T-0808).
 *
 * <p>Recognises common document/code/config extensions and names, MIME types, and falls back to
 * content sniffing for unknown extensions or {@code application/octet-stream}; rejects binary
 * payloads; decodes UTF-8 (with or without BOM), UTF-16 (BOM) and GB18030; and classifies Markdown
 * and Mermaid files even when the display title has no extension.
 */
public final class TextPreview {
    public static final int DEFAULT_LIMIT_BYTES = 192 * 1024;

    /** Decoded text and the encoding that was used; {@code null} when the bytes are binary. */
    public static final class Decoded {
        public final String text;
        public final String encoding;
        public final boolean truncated;

        public Decoded(String text, String encoding, boolean truncated) {
            this.text = text;
            this.encoding = encoding;
            this.truncated = truncated;
        }
    }

    private static final Set<String> TEXT_EXT = new HashSet<>(Arrays.asList(
            "md", "markdown", "mmd", "mermaid", "txt", "text", "log",
            "csv", "tsv", "json", "jsonl", "ndjson", "json5",
            "yaml", "yml", "toml", "ini", "cfg", "conf", "config", "properties", "env",
            "xml", "xsd", "xsl", "xslt", "plist", "pom", "gradle", "kts",
            "html", "htm", "xhtml", "css", "scss", "sass", "less",
            "py", "pyi", "pyw", "java", "kt", "scala", "groovy",
            "js", "jsx", "ts", "tsx", "mjs", "cjs", "vue", "svelte",
            "go", "rs", "c", "h", "cc", "cpp", "cxx", "hpp", "hh", "hxx",
            "cs", "swift", "m", "mm", "dart", "lua", "r", "pl", "pm",
            "rb", "php", "sql", "graphql", "gql", "proto", "thrift",
            "sh", "bash", "zsh", "fish", "bat", "cmd", "ps1", "psm1", "awk", "sed",
            "tex", "latex", "bib", "rst", "adoc", "asciidoc", "org",
            "diff", "patch", "mk", "cmake", "makefile", "dockerfile", "containerfile",
            "gitignore", "gitattributes", "dockerignore", "editorconfig",
            "npmrc", "yarnrc", "prettierrc", "eslintrc", "babelrc", "browserslistrc",
            "lock", "sum", "mod", "workflow", "service", "rules", "envrc",
            "mdown", "mkd", "mkdn", "markdn"));

    private static final Set<String> TEXT_NAMES = new HashSet<>(Arrays.asList(
            "makefile", "gnumakefile", "dockerfile", "containerfile", "cmakelists.txt",
            "readme", "readme.txt", "readme.md", "license", "licence", "notice",
            "authors", "contributors", "changelog", "changes", "contributing",
            "codeowners", "gemfile", "rakefile", "procfile", "vagrantfile",
            "justfile", "brewfile", "jenkinsfile", "pipfile", "podfile",
            ".env", ".env.local", ".env.example", ".gitignore", ".gitattributes",
            ".dockerignore", ".editorconfig", ".npmrc", ".yarnrc", ".prettierrc",
            ".eslintrc", ".babelrc", ".browserslistrc", ".mailmap", ".gitmodules",
            ".gitkeep", ".keep", ".profile", ".bashrc", ".zshrc", ".vimrc"));

    private static final Set<String> BINARY_EXT = new HashSet<>(Arrays.asList(
            "apk", "aab", "zip", "tar", "gz", "tgz", "bz2", "tbz2", "xz", "txz", "7z", "rar", "zst",
            "jar", "war", "ear", "class", "dex", "so", "dylib", "dll", "exe", "msi", "com",
            "bin", "img", "iso", "dmg", "deb", "rpm", "o", "a", "lib", "obj", "pdb",
            "pdf", "png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "icns", "heic", "heif",
            "avif", "tif", "tiff", "psd", "raw", "svgz",
            "mp3", "wav", "ogg", "oga", "flac", "aac", "m4a", "opus", "wma",
            "mp4", "m4v", "mov", "mkv", "avi", "webm", "flv", "wmv", "3gp", "3g2", "ts", "m2ts",
            "doc", "docx", "xls", "xlsx", "ppt", "pptx", "odt", "ods", "odp", "rtf",
            "ttf", "otf", "woff", "woff2", "eot",
            "db", "sqlite", "sqlite3", "pkl", "pickle", "npy", "npz", "pt", "pth", "ckpt",
            "safetensors", "onnx", "parquet", "arrow", "feather", "h5", "hdf5", "mat", "nii",
            "wasm", "swf", "ps", "eps", "xcf"));
    // "ts" is both TypeScript source and MPEG transport stream; treat it as text unless MIME says video.

    private static final Set<String> MARKDOWN_EXT = new HashSet<>(Arrays.asList(
            "md", "markdown", "mdown", "mkd", "mkdn", "markdn"));

    private static final Set<String> MERMAID_EXT = new HashSet<>(Arrays.asList("mmd", "mermaid"));

    private TextPreview() {}

    /** Detects whether the bytes are text according to BOM/extension/MIME/content rules. */
    public static boolean isTextHint(String mime, String... hints) {
        if (isTextMime(mime)) return true;
        if (hasBinaryHint(mime, hints)) return false;
        for (String hint : hints) {
            if (hint == null) continue;
            String ext = extOf(hint);
            if (!ext.isEmpty() && TEXT_EXT.contains(ext)) return true;
            if (isTextBaseName(baseName(hint))) return true;
        }
        return false;
    }

    private static boolean isTextBaseName(String base) {
        if (base == null || base.isEmpty()) return false;
        if (TEXT_NAMES.contains(base)) return true;
        return base.startsWith("dockerfile.") || base.startsWith("makefile.")
                || base.startsWith("containerfile.") || base.startsWith("cmakelists.")
                || base.startsWith("docker-compose.") || base.startsWith(".env.");
    }

    /** True when MIME or hints look like a known binary payload that must not be sniffed as text. */
    public static boolean hasBinaryHint(String mime, String... hints) {
        String m = cleanMime(mime);
        if (m.startsWith("image/") || m.startsWith("audio/") || m.startsWith("video/")
                || m.startsWith("font/") || m.equals("application/pdf")
                || m.equals("application/zip") || m.equals("application/gzip")
                || m.equals("application/x-gzip") || m.equals("application/x-tar")
                || m.equals("application/x-7z-compressed")
                || m.equals("application/vnd.android.package-archive")
                || m.equals("application/x-executable") || m.equals("application/x-sharedlib")
                || m.equals("application/java-archive") || m.equals("application/wasm")) {
            return true;
        }
        for (String hint : hints) {
            if (hint == null) continue;
            String ext = extOf(hint);
            if (!ext.isEmpty() && BINARY_EXT.contains(ext) && !"ts".equals(ext)) return true;
        }
        return false;
    }

    /** True for a known text extension or filename; unknown/no extension returns false. */
    public static boolean hasKnownTextHint(String... hints) {
        for (String hint : hints) {
            if (hint == null) continue;
            String ext = extOf(hint);
            if (!ext.isEmpty() && TEXT_EXT.contains(ext)) return true;
            if (isTextBaseName(baseName(hint))) return true;
            String raw = hint.trim().toLowerCase(Locale.ROOT);
            if (raw.startsWith(".")) raw = raw.substring(1);
            if (TEXT_EXT.contains(raw) || TEXT_NAMES.contains(raw)) return true;
        }
        return false;
    }

    public static boolean isTextMime(String mime) {
        String m = cleanMime(mime);
        if (m.isEmpty()) return false;
        if (m.startsWith("text/")) return true;
        if (m.equals("application/json") || m.endsWith("+json")) return true;
        if (m.equals("application/xml") || m.endsWith("+xml")) return true;
        return m.equals("application/javascript") || m.equals("application/x-javascript")
                || m.equals("application/ecmascript") || m.equals("application/x-yaml")
                || m.equals("application/yaml") || m.equals("application/toml")
                || m.equals("application/x-toml") || m.equals("application/sql")
                || m.equals("application/graphql") || m.equals("application/x-sh")
                || m.equals("application/x-shellscript") || m.equals("application/ld+json")
                || m.equals("application/x-ndjson") || m.equals("application/x-httpd-php")
                || m.equals("application/x-python-code") || m.equals("application/x-csh")
                || m.equals("application/x-perl") || m.equals("application/x-ruby");
    }

    public static String cleanMime(String raw) {
        if (raw == null) return "";
        String trimmed = raw.trim().toLowerCase(Locale.ROOT);
        int semi = trimmed.indexOf(';');
        if (semi >= 0) trimmed = trimmed.substring(0, semi).trim();
        return trimmed;
    }

    private static String stripQueryAndFragment(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        int h = s.indexOf('#');
        if (h >= 0) s = s.substring(0, h);
        int q = s.indexOf('?');
        if (q >= 0) s = s.substring(0, q);
        return s;
    }

    private static String baseName(String raw) {
        String s = stripQueryAndFragment(raw).replace('\\', '/');
        int slash = s.lastIndexOf('/');
        if (slash >= 0) s = s.substring(slash + 1);
        return s.toLowerCase(Locale.ROOT);
    }

    /** Lowercase extension without the dot, or empty for names without a dot (dotfiles return their full name hint). */
    public static String extOf(String raw) {
        String base = baseName(raw);
        if (base.isEmpty()) return "";
        int dot = base.lastIndexOf('.');
        if (dot <= 0 || dot + 1 >= base.length()) return "";
        return base.substring(dot + 1);
    }

    /** Normalises an extension argument such as {@code "MD"} or {@code ".md"}. */
    public static String cleanExt(String raw) {
        if (raw == null) return "";
        String s = raw.trim().toLowerCase(Locale.ROOT);
        while (s.startsWith(".")) s = s.substring(1);
        return s;
    }

    public static boolean hasMarkdownHint(String mime, String... hints) {
        String m = cleanMime(mime);
        if (m.startsWith("text/markdown") || m.equals("text/x-markdown") || m.equals("application/markdown")) {
            return true;
        }
        for (String hint : hints) {
            if (hint == null) continue;
            String ext = cleanExt(hint);
            if (MARKDOWN_EXT.contains(ext)) return true;
            String byPath = extOf(hint);
            if (MARKDOWN_EXT.contains(byPath)) return true;
        }
        return false;
    }

    public static boolean hasMermaidHint(String mime, String... hints) {
        String m = cleanMime(mime);
        if (m.contains("mermaid")) return true;
        for (String hint : hints) {
            if (hint == null) continue;
            if (MERMAID_EXT.contains(cleanExt(hint)) || MERMAID_EXT.contains(extOf(hint))) return true;
        }
        return false;
    }

    /** Decides whether Markdown should be rendered instead of raw monospace text. */
    public static boolean shouldRenderMarkdown(String mime, String text, String... hints) {
        if (hasMarkdownHint(mime, hints)) return true;
        if (isTextMime(mime) && !hasMarkdownHint(mime, hints)) {
            for (String hint : hints) {
                if (hint != null && !extOf(hint).isEmpty() && !MARKDOWN_EXT.contains(extOf(hint))) return false;
            }
        }
        if (hasKnownTextHint(hints)) return false;
        return looksLikeMarkdownContent(text);
    }

    /** Decides whether a Mermaid diagram should be rendered for this file. */
    public static boolean shouldRenderMermaid(String mime, String text, String... hints) {
        if (hasMermaidHint(mime, hints)) return true;
        if (hasKnownTextHint(hints)) return false;
        return looksLikeMermaidContent(text);
    }

    public static boolean looksLikeMarkdownContent(String text) {
        if (text == null) return false;
        String s = text.trim();
        if (s.isEmpty()) return false;
        int nl = s.indexOf('\n');
        String first = nl < 0 ? s : s.substring(0, nl).trim();
        boolean heading = first.startsWith("# ") || first.startsWith("## ");
        if (!heading) return false;
        return s.contains("**") || s.contains("```") || s.contains("](") || s.contains("\n## ")
                || s.contains("\n- ") || s.contains("\n* ") || s.contains("\n1. ");
    }

    public static boolean looksLikeMermaidContent(String text) {
        if (text == null) return false;
        String s = text.trim().toLowerCase(Locale.ROOT);
        if (s.isEmpty() || s.length() > 20000) return false;
        String first = s.split("\n", 2)[0].trim();
        for (String prefix : new String[]{"graph ", "flowchart ", "sequencediagram", "classdiagram",
                "statediagram", "erdiagram", "gantt", "journey", "mindmap", "timeline",
                "pie", "gitgraph", "quadrantchart", "requirementdiagram", "c4context"}) {
            if (first.startsWith(prefix)) return true;
        }
        return false;
    }

    /** Decodes raw bytes as text with encoding fallback; returns null for binary payloads. */
    public static Decoded decode(byte[] raw, boolean truncated) {
        if (raw == null || raw.length == 0) return new Decoded("", "utf-8", truncated);
        if (hasBinaryMagic(raw)) return null;
        int maxTrim = truncated ? 4 : 0;
        if (truncated) {
            // A cut in the middle of a UTF-8 character must not fall through to GB18030.
            for (int trim = 0; trim <= maxTrim; trim++) {
                int len = raw.length - trim;
                if (len <= 0) break;
                Decoded decoded = decodeOnce(raw, len, true, true);
                if (decoded != null) return decoded;
            }
        }
        for (int trim = 0; trim <= maxTrim; trim++) {
            int len = raw.length - trim;
            if (len <= 0) break;
            Decoded decoded = decodeOnce(raw, len, truncated, false);
            if (decoded != null) return decoded;
        }
        return null;
    }

    private static Decoded decodeOnce(byte[] raw, int len, boolean truncated, boolean utf8Only) {
        if (len >= 3 && (raw[0] & 0xFF) == 0xEF && (raw[1] & 0xFF) == 0xBB && (raw[2] & 0xFF) == 0xBF) {
            String text = strictDecode(raw, 3, len - 3, StandardCharsets.UTF_8);
            if (text != null && plausibleText(text)) return new Decoded(text, "utf-8", truncated);
            return null;
        }
        if (len >= 2 && (raw[0] & 0xFF) == 0xFF && (raw[1] & 0xFF) == 0xFE) {
            if (len >= 4 && raw[2] == 0 && raw[3] == 0) return null; // UTF-32LE is not a common text preview
            String text = strictDecode(raw, 2, len - 2, StandardCharsets.UTF_16LE);
            if (text != null && plausibleText(text)) return new Decoded(text, "utf-16le", truncated);
            return null;
        }
        if (len >= 2 && (raw[0] & 0xFF) == 0xFE && (raw[1] & 0xFF) == 0xFF) {
            String text = strictDecode(raw, 2, len - 2, StandardCharsets.UTF_16BE);
            if (text != null && plausibleText(text)) return new Decoded(text, "utf-16be", truncated);
            return null;
        }
        String utf8 = strictDecode(raw, 0, len, StandardCharsets.UTF_8);
        if (utf8 != null && plausibleText(utf8)) return new Decoded(utf8, "utf-8", truncated);
        if (utf8Only || hasNul(raw, len)) return null;
        if (Charset.isSupported("GB18030")) {
            Charset gb = Charset.forName("GB18030");
            String gbText = strictDecode(raw, 0, len, gb);
            if (gbText != null && plausibleText(gbText)) return new Decoded(gbText, "gb18030", truncated);
        }
        return null;
    }

    private static String strictDecode(byte[] raw, int offset, int len, Charset charset) {
        if (len <= 0) return "";
        try {
            return charset.newDecoder()
                    .onMalformedInput(CodingErrorAction.REPORT)
                    .onUnmappableCharacter(CodingErrorAction.REPORT)
                    .decode(ByteBuffer.wrap(raw, offset, len))
                    .toString();
        } catch (CharacterCodingException | IllegalArgumentException e) {
            return null;
        }
    }

    private static boolean hasNul(byte[] raw, int len) {
        for (int i = 0; i < len; i++) if (raw[i] == 0) return true;
        return false;
    }

    private static boolean plausibleText(String text) {
        if (text == null) return false;
        if (text.isEmpty()) return true;
        int len = text.length();
        int controls = 0;
        for (int i = 0; i < len; i++) {
            char ch = text.charAt(i);
            if (ch == '\u0000' || ch == '\uFFFE' || ch == '\uFFFF') return false;
            if (ch == '\n' || ch == '\r' || ch == '\t' || ch == '\f') continue;
            if (ch < 0x20 || ch == 0x7F || (ch >= 0x80 && ch <= 0x9F)) controls++;
        }
        if (controls > Math.max(1, len / 100)) return false;
        return controls * 100 <= len * 5;
    }

    private static boolean hasBinaryMagic(byte[] b) {
        if (b == null || b.length < 2) return false;
        if (starts(b, 0x25, 0x50, 0x44, 0x46)) return true; // %PDF-
        if (starts(b, 0x89, 0x50, 0x4E, 0x47)) return true; // PNG
        if (starts(b, 0xFF, 0xD8, 0xFF)) return true; // JPEG
        if (starts(b, 'G', 'I', 'F', '8')) return true; // GIF
        if (starts(b, 'R', 'I', 'F', 'F') && b.length >= 12
                && b[8] == 'W' && b[9] == 'E' && b[10] == 'B' && b[11] == 'P') return true; // WebP
        if (starts(b, 'P', 'K', 0x03, 0x04) || starts(b, 'P', 'K', 0x05, 0x06)
                || starts(b, 'P', 'K', 0x07, 0x08)) return true; // ZIP/APK/DOCX
        if (starts(b, 0x1F, 0x8B)) return true; // gzip
        if (starts(b, 0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C)) return true; // 7z
        if (starts(b, 'R', 'a', 'r', '!')) return true; // RAR
        if (starts(b, 0x7F, 'E', 'L', 'F')) return true; // ELF
        if (starts(b, 'M', 'Z')) return true; // PE
        if (starts(b, 0xCA, 0xFE, 0xBA, 0xBE)) return true; // Java class
        if (starts(b, 0x00, 'a', 's', 'm')) return true; // wasm
        if (starts(b, 'S', 'Q', 'L', 'i', 't', 'e')) return true; // SQLite
        if (starts(b, 'O', 'g', 'g', 'S')) return true; // Ogg
        if (starts(b, 'I', 'D', '3')) return true; // MP3 ID3
        if (starts(b, 'f', 'L', 'a', 'C')) return true; // FLAC
        if (b.length >= 12 && b[4] == 'f' && b[5] == 't' && b[6] == 'y' && b[7] == 'p') return true; // MP4/HEIF
        if (b.length >= 8 && b[0] == 0 && b[1] == 0 && b[2] == 1 && (b[3] & 0xFF) == 0xBA) return true; // MPEG PS
        if (b.length >= 4 && (b[0] & 0xFF) == 0xFF && (b[1] & 0xFF) == 0xFB) return true; // MP3 frame
        return false;
    }

    private static boolean starts(byte[] b, int... bytes) {
        if (b.length < bytes.length) return false;
        for (int i = 0; i < bytes.length; i++) {
            int expected = bytes[i] >= 0 && bytes[i] <= 255 ? bytes[i] : (bytes[i] & 0xFF);
            if ((b[i] & 0xFF) != expected) return false;
        }
        return true;
    }
}
