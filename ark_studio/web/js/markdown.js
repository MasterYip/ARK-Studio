// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { Marked, Lexer } from "../vendor/marked/marked.esm.js";
import { CJK_STOP, bareUrlEnd, bareWebLinks, normalizeBareWebUrl, standaloneWebUrl } from "./rich-model.js";
export { bareUrlEnd, bareWebLinks, standaloneWebUrl };

// Let Marked handle Markdown delimiters; ARK only adds its domain syntax.
const markdown = new Marked({ gfm: true, breaks: true }, {
  extensions: [
    {
      name: "arkReference", level: "inline",
      start: (source) => source.search(/\\?\[\[/),
      tokenizer(source) {
        const match = /^(\\?)\[\[((?:prj_[A-Za-z0-9]+\/)?[A-Za-z0-9][A-Za-z0-9_-]*)\]\]/.exec(source);
        if (match) return { type: match[1] ? "arkLiteral" : "arkReference", raw: match[0], text: match[2] };
      },
    },
    {
      name: "arkMath", level: "inline", start: (source) => source.indexOf("$"),
      tokenizer(source) {
        // Pandoc's rule: no space inside the dollars and no digit after the
        // closing one, so prices ("$0.44 … $15") stay text.
        const match = /^\$(?!\s)([^$\n]*?[^\s$])\$(?!\d)/.exec(source) || /^\$([^\s$])\$(?!\d)/.exec(source);
        if (match) return { type: "arkMath", raw: match[0], text: match[1] };
      },
    },
    {
      name: "arkCitation", level: "inline", start: (source) => source.search(/\[\d{1,3}\]/),
      tokenizer(source) {
        const match = /^\[(\d{1,3})\](?![([])/.exec(source);
        if (match && !this.lexer.tokens.links?.[match[1]]) return { type: "arkCitation", raw: match[0] };
      },
    },
    {
      name: "arkMedia", level: "inline", start: (source) => source.indexOf("/api/media/"),
      tokenizer(source) {
        const match = /^\/api\/media\/\d+\/raw\b/.exec(source);
        if (match) return { type: "arkMedia", raw: match[0], href: match[0], text: match[0] };
      },
    },
    {
      // A bare task-space path (task:<relative path>) is a link, like a bare URL.
      name: "arkTaskPath", level: "inline",
      start(source) {
        const match = /(^|[^\w/.:-])task:[^\s<]/i.exec(source);
        return match ? match.index + match[1].length : undefined;
      },
      tokenizer(source) {
        const match = /^task:[^\s<>()[\]`"']+/i.exec(source);
        if (!match) return undefined;
        const href = bareUrlEnd(match[0]);
        if (href.length <= 5) return undefined;
        return { type: "link", raw: href, text: href, href, tokens: [{ type: "text", raw: href, text: href }] };
      },
    },
    {
      // Bare web URLs without scheme (www.example.com after CJK, localhost:8890,
      // 127.0.0.1:8890, github.com/a/b, ark-staging.example.com:8443, arxiv.org).
      name: "arkBareUrl", level: "inline",
      start(source) {
        const parts = bareWebLinks(source);
        let offset = 0;
        for (const part of parts) {
          if (typeof part === "string") offset += part.length;
          else if (!/^https?:\/\//i.test(part.text)) return offset;
          else offset += part.text.length;
        }
        return undefined;
      },
      tokenizer(source) {
        if (/^https?:\/\//i.test(source)) return undefined;
        const match = /^[^\s<>"'`‘-‟…　-〿㐀-䶿一-鿿＀-￯]+/.exec(source);
        if (!match) return undefined;
        const url = bareUrlEnd(match[0]);
        if (!url || source[url.length] === "@") return undefined;
        const href = normalizeBareWebUrl(url);
        if (!href) return undefined;
        return { type: "link", raw: url, text: url, href, tokens: [{ type: "text", raw: url, text: url }] };
      },
    },
    {
      // CommonMark's flanking rules treat CJK punctuation (：！？。）」 etc.) like
      // ASCII punctuation, leaving "**结论：**正文" or "这是**「重点」**内容" as raw "**".
      name: "arkCjkStrong", level: "inline",
      start: (source) => source.indexOf("**"),
      tokenizer(source) {
        const match = /^\*\*(?!\s)((?:[（【《「『“‘](?:[^\n*]|\\\*|\*(?!\*))*?[^\s*])|(?:(?:[^\n*]|\\\*|\*(?!\*))*?[：；！？。，、）】》」』”’]))\*\*(?!\*)/.exec(source);
        if (!match) return undefined;
        return {
          type: "strong",
          raw: match[0],
          text: match[1],
          tokens: this.lexer.inlineTokens(match[1]),
        };
      },
    },
    {
      name: "arkMathBlock", level: "block", start: (source) => source.indexOf("$$"),
      tokenizer(source) {
        const match = /^ {0,3}\$\$([\s\S]*?)\$\$[ \t]*(?:\n|$)/.exec(source);
        if (match) return { type: "arkMathBlock", raw: match[0], text: match[1].trim() };
      },
    },
  ],
});

markdown.use({
  tokenizer: {
    url(src) {
      const match = /^(?:https?:\/\/|www\.)[^\s<>"'`]+/i.exec(src);
      if (!match) return false;
      const url = bareUrlEnd(match[0]);
      const href = normalizeBareWebUrl(url);
      if (!href) return false;
      // Preserve Marked's own email autolink or ASCII behaviour only if unchanged;
      // always run for CJK termination, unmatched brackets, or www. -> https://.
      if (!CJK_STOP.test(match[0]) && url === match[0] && !/^www\./i.test(url)) return false;
      return { type: "link", raw: url, text: url, href, tokens: [{ type: "text", raw: url, text: url }] };
    },
  },
});

export function markdownTokens(source) { return markdown.lexer(source); }
export function markdownInlineTokens(source) { return Lexer.lexInline(source, markdown.defaults); }

// A Markdown link to a unit whose label is the uid ("[D-0059](D-0059#options)")
// is shown as the same capsule as [[D-0059]]; returns the uid or "".
const UNIT_LINK = /^((?:prj_[A-Za-z0-9]+\/)?[A-Za-z]{1,6}-\d+)(?:#[^\s]*)?$/;
export function unitLinkRef(token) {
  if (token?.type !== "link" || !String(token.raw || "").startsWith("[")) return "";
  const match = UNIT_LINK.exec(String(token.href || ""));
  if (!match) return "";
  const label = String(token.text || "").trim();
  return label === match[1] || label === match[1].split("/").pop() ? match[1] : "";
}

// A bare unit id in text ("见 T-0150 任务文件夹") is a capsule too: a known
// type prefix and 4+ digits, not inside a word, path, URL or anchor.
// The character before the id is matched (group 1) instead of a lookbehind:
// WebKit before Safari 16.4 (macOS 10.15 tops out at Safari 15) rejects it
// with a SyntaxError when it parses the module, and every module importing
// this one fails with it (tests/js/web_syntax.test.mjs).
const BARE_UID = /(^|[^\w/.#@:\-])((?:prj_[A-Za-z0-9]+\/)?(?:RUN|SRC|RW|TP|MS|[IQCESMXTFRAHPODN])-\d{4,})(?![\w/-])/g;
/** Text split into strings and { ref } parts. */
export function bareUnitRefs(text) {
  const source = String(text ?? "");
  const out = [];
  let last = 0;
  for (const match of source.matchAll(BARE_UID)) {
    const start = match.index + match[1].length;
    if (start > last) out.push(source.slice(last, start));
    out.push({ ref: match[2] });
    last = start + match[2].length;
  }
  if (last < source.length) out.push(source.slice(last));
  return out;
}
