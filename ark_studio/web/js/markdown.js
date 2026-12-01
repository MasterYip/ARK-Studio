import { Marked, Lexer } from "../vendor/marked/marked.esm.js";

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
      name: "arkMathBlock", level: "block", start: (source) => source.indexOf("$$"),
      tokenizer(source) {
        const match = /^ {0,3}\$\$([\s\S]*?)\$\$[ \t]*(?:\n|$)/.exec(source);
        if (match) return { type: "arkMathBlock", raw: match[0], text: match[1].trim() };
      },
    },
  ],
});

// A bare URL ends at the first CJK character or full-width punctuation:
// "https://a.example:8443（Let's …" links only the address.  Marked's GFM
// autolink stops at whitespace only, which Chinese text rarely has.
const CJK_STOP = /[‘-‟…　-〿㐀-䶿一-鿿＀-￯]/;
export function bareUrlEnd(candidate) {
  const cut = candidate.search(CJK_STOP);
  let url = cut < 0 ? candidate : candidate.slice(0, cut);
  url = url.replace(/[.,;:!?'"*_~]+$/, "");
  // Keep a closing ")" only when the URL itself opened one.
  while (url.endsWith(")") && (url.match(/\(/g) || []).length < (url.match(/\)/g) || []).length) url = url.slice(0, -1);
  return url;
}
markdown.use({
  tokenizer: {
    url(src) {
      const match = /^(?:https?:\/\/|www\.)[^\s<]+/i.exec(src);
      if (!match || !CJK_STOP.test(match[0])) return false; // Marked's own rule
      const url = bareUrlEnd(match[0]);
      if (!url || /^(?:https?:\/\/|www\.)$/i.test(url)) return false;
      const href = /^www\./i.test(url) ? `http://${url}` : url;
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
