// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Leaf helper for non-media attachment file extension badges.
// Kept dependency-free so UI modules (needs-ui, image-viewer, inspector)
// and data models (simple-feed-model) share it without cross-layer coupling.

const FILE_EXT_MIME_MAP = {
  "application/vnd.android.package-archive": "APK",
  "application/pdf": "PDF",
  "application/json": "JSON",
  "application/zip": "ZIP",
  "application/x-zip-compressed": "ZIP",
  "application/gzip": "GZ",
  "application/x-gzip": "GZ",
  "application/x-tar": "TAR",
  "text/plain": "TXT",
  "text/markdown": "MD",
  "text/csv": "CSV",
  "text/html": "HTML",
  "text/css": "CSS",
  "text/javascript": "JS",
  "application/javascript": "JS",
  "text/x-python": "PY",
  "application/xml": "XML",
  "text/xml": "XML",
};

const FILE_EXT_KIND_MAP = {
  APK: "apk", IPA: "apk", AAB: "apk", DMG: "apk", DEB: "apk", RPM: "apk", EXE: "apk", MSI: "apk",
  PY: "code", JS: "code", MJS: "code", CJS: "code", TS: "code", TSX: "code", JSX: "code",
  GO: "code", RS: "code", JAVA: "code", KT: "code", KTS: "code", C: "code", H: "code",
  CC: "code", CPP: "code", HPP: "code", CS: "code", RB: "code", PHP: "code", SWIFT: "code",
  SH: "code", BASH: "code", ZSH: "code", SQL: "code", HTML: "code", CSS: "code", SCSS: "code",
  VUE: "code", SVELTE: "code", DART: "code", LUA: "code", R: "code", M: "code", GRADLE: "code",
  LOG: "log", OUT: "log", ERR: "log", TRACE: "log", DIFF: "log", PATCH: "log",
  JSON: "data", JSONL: "data", YAML: "data", YML: "data", TOML: "data", INI: "data",
  XML: "data", CSV: "data", TSV: "data", PARQUET: "data", DB: "data", SQLITE: "data",
  MD: "doc", TXT: "doc", PDF: "doc", DOC: "doc", DOCX: "doc", XLS: "doc", XLSX: "doc", PPT: "doc", PPTX: "doc",
  ZIP: "archive", TAR: "archive", GZ: "archive", TGZ: "archive", BZ2: "archive", XZ: "archive", "7Z": "archive", RAR: "archive", WHL: "archive",
  MP3: "audio", WAV: "audio", OGG: "audio", OGA: "audio", M4A: "audio", AAC: "audio", FLAC: "audio", OPUS: "audio",
};

/**
 * Extracts a clean uppercase file extension badge (e.g. ".APK", ".PY", ".LOG")
 * and semantic category ("apk" | "code" | "log" | "data" | "doc" | "archive" |
 * "audio" | "file") for non-media attachments so UI cards never show a broken "?".
 */
export function fileExtensionInfo(media = {}) {
  const pathCandidates = [media?.sourceUrl, media?.source_url, media?.filename, media?.url, media?.raw_url];
  let ext = "";
  for (const raw of pathCandidates) {
    const clean = String(raw || "").split(/[?#]/)[0].trim();
    if (!clean || /^(?:data:|blob:)/i.test(clean) || /\/api\/media\/\d+\/(raw|thumb|poster)$/i.test(clean)) continue;
    let base = clean.split(/[\\/]/).pop() || "";
    if (/^https?:\/\//i.test(clean)) {
      try { base = new URL(clean).pathname.split("/").pop() || ""; } catch { base = ""; }
    }
    const match = /\.([a-z][a-z0-9]{0,7}|7z)$/i.exec(base);
    if (match) {
      ext = match[1].toUpperCase();
      break;
    }
  }
  if (!ext && media?.caption) {
    const cap = String(media.caption);
    const match = /(?:^|[\s([{"'`/])[^\s/()[\]{}"'`]+\.([a-z][a-z0-9]{0,7}|7z)(?=$|[\s)\]}"'`,;:])/i.exec(cap);
    if (match) ext = match[1].toUpperCase();
  }
  if (!ext && media?.mime) {
    const mime = String(media.mime).split(";")[0].trim().toLowerCase();
    ext = FILE_EXT_MIME_MAP[mime] || "";
  }
  if (!ext && media?.caption) {
    const cap = String(media.caption);
    if (/\bapk\b/i.test(cap)) ext = "APK";
    else if (/\bpdf\b/i.test(cap)) ext = "PDF";
    else if (/\blog\b/i.test(cap)) ext = "LOG";
  }
  if (!ext) {
    const kind = String(media?.mediaKind || media?.kind || "").toLowerCase();
    if (kind === "audio") return { ext: "AUDIO", label: "AUDIO", kind: "audio" }; // i18n-ignore: uppercase file-type badge code
    if (kind === "pdf") return { ext: "PDF", label: "PDF", kind: "doc" };
    return { ext: "", label: "FILE", kind: "file" }; // i18n-ignore: uppercase file-type badge code
  }
  return {
    ext,
    label: ext,
    kind: FILE_EXT_KIND_MAP[ext] || "file",
  };
}
