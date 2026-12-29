/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

import "./compat.js";
import {marked} from "../../web/vendor/marked/marked.esm.js";
import DOMPurify from "../../web/vendor/dompurify/purify.es.js";
import {wrapMarkdownTables} from "../../web/js/markdown-tables.js";

marked.use({renderer:{checkbox({checked}) { return checked ? "☑ " : "☐ "; }}});

// Convert ARK references before sanitization drops unknown URI schemes.
const mediaRef = /^(?:media:(\d{1,18})(?:@[0-9:.]+(?:-[0-9:.]+)?)?|\/api\/(?:agent\/v1\/)?media\/(\d{1,18})\/raw(?:[?#].*)?)$/;
const unitRef = /^(?:unit:)?(?:prj_[A-Za-z0-9]+\/)?[A-Z]{1,6}-\d{1,8}(?:#[^\s]+)?$/;
const sessionRef = /^(?:session:)?s_\d{14}[0-9a-f]{6}$/;
const taskRef = /^task:[^\s<>()[\]`"']+$/i;
const wikiTargetSrc = "(?:(?:prj_[A-Za-z0-9]+\\/)?[A-Z]{1,6}-\\d{1,8}(?:#[^\\]|\\s]+)?|media:\\d{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?|session:s_\\d{14}[0-9a-f]{6})";
const wikiRefExact = new RegExp("^\\[\\[\\s*(" + wikiTargetSrc + ")(?:\\s*\\|\\s*([^\\]\\n]+?))?\\s*\\]\\]$");
const bareRefSrc = "(?:(?:prj_[A-Za-z0-9]+\\/)?(?:RUN|SRC|RW|TP|MS|RG|[IQCESMXTFRAHPODNKLWBJG])-\\d{2,8}(?:#[A-Za-z0-9_.-]+)?|media:\\d{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?|\\/api\\/(?:agent\\/v1\\/)?media\\/\\d{1,18}\\/raw\\b|session:s_\\d{14}[0-9a-f]{6}\\b)";
const bareOrWikiPattern = new RegExp(
    "(\\\\?)\\[\\[\\s*(" + wikiTargetSrc + ")(?:\\s*\\|\\s*([^\\]\\n]+?))?\\s*\\]\\]|(?<![A-Za-z0-9_\\/-])(" + bareRefSrc + ")(?![A-Za-z0-9_\\/-])",
    "g"
);
const compactRefListSep = /^[\s,，、/·•;；.~–—\-()]*$/;

DOMPurify.addHook("uponSanitizeAttribute", (element, attribute) => {
    const value = attribute.attrValue.trim();
    if (element.tagName === "A" && attribute.attrName === "href" &&
            (mediaRef.test(value) || unitRef.test(value) || sessionRef.test(value) || taskRef.test(value))) {
        attribute.attrValue = "/open?ref=" + encodeURIComponent(value);
    } else if (element.tagName === "IMG" && attribute.attrName === "src") {
        const match = mediaRef.exec(value);
        if (match) attribute.attrValue = "/inline/" + (match[1] || match[2]);
    }
});

const host = document.querySelector("main");
let revision = 0;
let port = null;
let lastHeight = 0;
let heightTimer = 0;

function emit(payload) {
    if (!port) return;
    try { port.postMessage(JSON.stringify(payload)); } catch (_) {}
}

function reportHeight() {
    if (!port) return;
    // Measure ONLY <main> content height (never document.body.scrollHeight, which tracks viewport height).
    const h = Math.ceil(Math.max(host.offsetHeight, host.getBoundingClientRect().height, 24));
    if (h > 0 && h !== lastHeight) {
        lastHeight = h;
        emit({type:"height", height:h});
    }
}

function scheduleHeight() {
    clearTimeout(heightTimer);
    requestAnimationFrame(() => {
        reportHeight();
        heightTimer = setTimeout(reportHeight, 90);
    });
}

if (typeof ResizeObserver === "function") {
    new ResizeObserver(() => scheduleHeight()).observe(host);
}

window.addEventListener("message", event => {
    if (event.data !== "ark-doc-connect" || !event.ports || !event.ports[0]) return;
    port = event.ports[0];
    lastHeight = 0;
    port.onmessage = msg => {
        try {
            const payload = JSON.parse(msg.data);
            if (payload.type === "render") {
                if (typeof payload.dark === "boolean") window.arkNoteDark = payload.dark;
                document.body.classList.toggle("embedded", !!payload.embedded);
                document.documentElement.dataset.theme = window.arkNoteDark ? "dark" : "light";
                render(String(payload.source || ""));
            }
        } catch (_) {}
    };
    emit({type:"ready"});
    if (host.childNodes.length) scheduleHeight();
});

function renderMath(source, element, displayMode) {
    const clean = String(source || "").trim();
    if (!clean) return;
    if (window.katex) {
        window.katex.render(clean, element, {throwOnError:false, trust:false, displayMode});
    } else {
        element.textContent = clean;
    }
}

/**
 * Protects LaTeX math segments before marked.parse() so underscores (_), backslashes (\\),
 * and asterisks (*) inside formulas are never corrupted into <em> or escaped text.
 */
function protectMath(source) {
    const tokens = [];
    const literals = [];
    const stash = (tex, display) => {
        const id = tokens.length;
        tokens.push({tex, display});
        return display ? `\n\nARKMATHDISPLAYTOKEN${id}END\n\n` : `ARKMATHINLINETOKEN${id}END`;
    };
    const escapedWikiRe = new RegExp("\\\\(\\[\\[\\s*" + wikiTargetSrc + "(?:\\s*\\|\\s*[^\\]\\n]+?)?\\s*\\]\\])", "g");
    // Split out fenced code blocks and inline code spans so we never touch math or escaped wikilinks inside code.
    const parts = String(source || "").split(/(```[\s\S]*?```|~~~[\s\S]*?~~~|`[^`\n]+`)/g);
    const rebuilt = parts.map((seg, idx) => {
        if (idx % 2 === 1) return seg;
        // 0. Escaped wikilinks \[[T-0152]] -> protected literal text (restored after linkifyBareRefs)
        let out = seg.replace(escapedWikiRe, (_, lit) => {
            const id = literals.length;
            literals.push(lit);
            return `ARKLITERALTOKEN${id}END`;
        });
        // 1. Block display math: $$...$$ and \[...\]
        out = out.replace(/\$\$([\s\S]+?)\$\$|\\\[([\s\S]+?)\\\]/g, (_, a, b) => stash(a || b, true));
        // 2. Inline math: \(...\) and $...$ (avoiding plain currency like "$5 and $6")
        out = out.replace(/\\\(([\s\S]+?)\\\)|(?<!\\)\$(?!\s)((?:[^$\n\\]|\\.)+?)(?<!\s)\$(?!\d)/g, (full, p1, p2) => {
            if (p1 != null) return stash(p1, false);
            const inner = p2 || "";
            if (/^\d[\d,.]*(?:\s+.*)?$/.test(inner) || inner.endsWith("-")) return full;
            return stash(inner, false);
        });
        return out;
    }).join("");
    return {text:rebuilt, tokens, literals};
}

function isCompactRefList(text) {
    const raw = String(text || "");
    if (!raw) return false;
    bareOrWikiPattern.lastIndex = 0;
    let m, count = 0, lastEnd = 0;
    while ((m = bareOrWikiPattern.exec(raw))) {
        if (m[1]) return false; // escaped literal inside code stays code
        if (!compactRefListSep.test(raw.slice(lastEnd, m.index))) return false;
        count++;
        lastEnd = bareOrWikiPattern.lastIndex;
    }
    return count > 0 && compactRefListSep.test(raw.slice(lastEnd));
}

function makePillLink(ref, label) {
    const a = document.createElement("a");
    a.href = "/open?ref=" + encodeURIComponent(ref);
    a.textContent = label || ref;
    a.className = "ark-pill";
    return a;
}

function buildPillFragment(text) {
    bareOrWikiPattern.lastIndex = 0;
    let match, end = 0;
    const frag = document.createDocumentFragment();
    while ((match = bareOrWikiPattern.exec(text))) {
        if (match.index > end) frag.append(text.slice(end, match.index));
        if (match[1]) {
            // Escaped \[[T-0152]] stays literal text [[T-0152]]
            frag.append(match[0].slice(1));
        } else if (match[2]) {
            const target = match[2].trim();
            const alias = match[3] ? match[3].trim() : "";
            frag.append(makePillLink(target, alias || target));
        } else if (match[4]) {
            frag.append(makePillLink(match[4], match[4]));
        }
        end = bareOrWikiPattern.lastIndex;
    }
    if (!end) return null;
    if (end < text.length) frag.append(text.slice(end));
    return frag;
}

function linkifyBareRefs() {
    // 1. Unwrap inline <code> containing standalone unit/media/wikilink/session/task refs or compact ref lists
    for (const code of Array.from(host.querySelectorAll("code"))) {
        if (code.closest("pre,a,.math,.diagram,.katex,script,style")) continue;
        const raw = (code.textContent || "").trim();
        if (!raw) continue;
        const wikiExact = wikiRefExact.exec(raw);
        if (wikiExact) {
            const target = wikiExact[1].trim();
            const alias = wikiExact[2] ? wikiExact[2].trim() : "";
            code.replaceWith(makePillLink(target, alias || target));
        } else if (unitRef.test(raw) || mediaRef.test(raw) || sessionRef.test(raw) || (taskRef.test(raw) && raw.length > 5)) {
            code.replaceWith(makePillLink(raw, raw));
        } else if (isCompactRefList(raw)) {
            const frag = buildPillFragment(raw);
            if (frag) code.replaceWith(frag);
        }
    }
    // 2. Linkify wikilinks [[...]] and bare unit/media/session refs in normal text nodes
    const walker = document.createTreeWalker(host, NodeFilter.SHOW_TEXT);
    const nodes = [];
    while (walker.nextNode()) {
        const el = walker.currentNode.parentElement;
        if (el && !el.closest("pre,code,a,.math,.diagram,.katex,script,style")) {
            nodes.push(walker.currentNode);
        }
    }
    for (const node of nodes) {
        const frag = buildPillFragment(node.textContent);
        if (frag) node.replaceWith(frag);
    }
}

async function render(source) {
    const current = ++revision;
    const isDark = typeof window.arkNoteDark === "boolean"
        ? window.arkNoteDark
        : matchMedia("(prefers-color-scheme: dark)").matches;
    document.documentElement.dataset.theme = isDark ? "dark" : "light";

    const {text: protectedSource, tokens: mathTokens, literals: literalTokens} = protectMath(source);
    host.innerHTML = DOMPurify.sanitize(marked.parse(protectedSource), {
        USE_PROFILES:{html:true}, FORBID_TAGS:["style","form","iframe","object","embed","input","video","audio"],
        FORBID_ATTR:["style","id","name","srcset"]
    });
    wrapMarkdownTables(host);

    // Normalize links & apply desktop pill styling for unit/media/anchor references
    for (const link of host.querySelectorAll("a[href]")) {
        const href = link.getAttribute("href").trim();
        if (href.startsWith("/open?ref=")) {
            link.classList.add("ark-pill");
            continue;
        }
        if (href.startsWith("#/")) {
            link.setAttribute("href", "/open?ref=" + encodeURIComponent(href));
            link.classList.add("ark-pill");
        } else if (href.startsWith("#") && href.length > 1) {
            link.classList.add("ark-pill");
        } else if (href.startsWith("/") || href.startsWith("?") || unitRef.test(href) || sessionRef.test(href) || taskRef.test(href)) {
            link.setAttribute("href", "/open?ref=" + encodeURIComponent(href));
            link.classList.add("ark-pill");
        }
    }

    for (const image of host.querySelectorAll('img[src^="/inline/"]')) {
        image.addEventListener("load", scheduleHeight, {once:true});
        image.addEventListener("error", scheduleHeight, {once:true});
        if (image.closest("a")) continue;
        const link = document.createElement("a");
        link.href = "/open?ref=media:" + image.getAttribute("src").slice(8);
        link.className = "ark-img-link";
        image.replaceWith(link);
        link.append(image);
    }

    for (const heading of host.querySelectorAll("h1,h2,h3,h4,h5,h6")) {
        const explicit = heading.textContent.match(/\s*\{#([\w.-]+)\}\s*$/);
        heading.id = explicit ? explicit[1] : heading.textContent.toLowerCase()
            .replace(/[^\p{L}\p{N}]+/gu, "-").replace(/^-+|-+$/g, "");
        if (explicit && heading.lastChild && heading.lastChild.nodeType === Node.TEXT_NODE)
            heading.lastChild.nodeValue = heading.lastChild.nodeValue.replace(explicit[0], "");
    }

    // Restore protected LaTeX math placeholders into KaTeX nodes
    if (mathTokens.length) {
        const walker = document.createTreeWalker(host, NodeFilter.SHOW_TEXT);
        const textNodes = [];
        while (walker.nextNode()) {
            const p = walker.currentNode.parentElement;
            if (p && !p.closest("pre,code,.math,.diagram,.katex")) textNodes.push(walker.currentNode);
        }
        const tokenRe = /ARKMATH(DISPLAY|INLINE)TOKEN(\d+)END/g;
        for (const node of textNodes) {
            const txt = node.textContent;
            tokenRe.lastIndex = 0;
            let m, end = 0;
            const frag = document.createDocumentFragment();
            while ((m = tokenRe.exec(txt))) {
                frag.append(txt.slice(end, m.index));
                const entry = mathTokens[Number(m[2])];
                if (entry) {
                    const box = document.createElement(entry.display ? "div" : "span");
                    box.className = entry.display ? "math" : "math-inline";
                    renderMath(entry.tex, box, entry.display);
                    frag.append(box);
                }
                end = tokenRe.lastIndex;
            }
            if (end) {
                frag.append(txt.slice(end));
                node.replaceWith(frag);
            }
        }
    }

    // Fenced math/latex/katex & mermaid blocks
    for (const [index, code] of Array.from(host.querySelectorAll("pre > code")).entries()) {
        const language = (code.className || "").replace(/^language-/, "").trim().toLowerCase();
        if (["katex","latex","math"].includes(language)) {
            const box = document.createElement("div");
            box.className = "math";
            code.parentElement.replaceWith(box);
            renderMath(code.textContent, box, true);
        } else if (language === "mermaid" || language === "mmd") {
            const srcText = (code.textContent || "").trim();
            if (!srcText) continue;
            const diagramId = "chart" + current + "_" + index;
            try {
                const {default: mermaid} = await import("../../web/vendor/mermaid/mermaid.esm.min.js");
                if (current !== revision) return;
                mermaid.initialize({
                    startOnLoad:false,
                    securityLevel:"strict",
                    htmlLabels:false,
                    flowchart:{htmlLabels:false, useMaxWidth:true, subGraphTitleMargin:{top:10, bottom:14}, padding:16},
                    theme:isDark ? "dark" : "default",
                    fontFamily:'"HarmonyOS Sans SC", "HarmonyOS Sans", system-ui, "PingFang SC", "Noto Sans CJK SC", sans-serif',
                });
                const {svg} = await mermaid.render(diagramId, srcText);
                if (current !== revision) return;
                const cleanSvg = DOMPurify.sanitize(svg, {
                    USE_PROFILES:{svg:true, svgFilters:true},
                    FORBID_TAGS:["script","iframe","object","embed","form","foreignObject"]
                });
                const box = document.createElement("div");
                box.className = "diagram";
                box.setAttribute("role", "button");
                box.setAttribute("tabindex", "0");
                const hint = document.createElement("span");
                hint.className = "diagram-zoom-hint";
                hint.textContent = "⤢";
                box.append(hint);
                const inner = document.createElement("div");
                inner.className = "diagram-svg-wrap";
                inner.innerHTML = cleanSvg;
                const svgEl = inner.querySelector("svg");
                if (svgEl) {
                    svgEl.setAttribute("width", "100%");
                    svgEl.removeAttribute("height");
                    svgEl.style.maxWidth = "100%";
                    svgEl.style.width = "100%";
                    svgEl.style.height = "auto";
                }
                const zoomSvg = inner.innerHTML;
                box.append(inner);
                box.addEventListener("click", () => {
                    emit({type:"diagram", svg:zoomSvg, dark:isDark});
                });
                code.parentElement.replaceWith(box);
                scheduleHeight();
            } catch (err) {
                const msg = String((err && err.message) || err || "Mermaid render failed").split("\n")[0].slice(0, 180);
                const errBox = document.createElement("div");
                errBox.className = "diagram diagram-error";
                const head = document.createElement("div");
                head.className = "diagram-error-head";
                head.textContent = "Mermaid: " + msg;
                const pre = document.createElement("pre");
                pre.textContent = srcText;
                errBox.append(head, pre);
                code.parentElement.replaceWith(errBox);
                scheduleHeight();
            } finally {
                const s1 = document.getElementById(diagramId);
                if (s1 && !s1.closest(".diagram")) s1.remove();
                const s2 = document.getElementById("d" + diagramId);
                if (s2 && !s2.closest(".diagram")) s2.remove();
            }
        }
    }

    linkifyBareRefs();
    if (literalTokens.length) {
        const litWalker = document.createTreeWalker(host, NodeFilter.SHOW_TEXT);
        const litNodes = [];
        while (litWalker.nextNode()) {
            const p = litWalker.currentNode.parentElement;
            if (p && !p.closest("pre,code,.math,.diagram,.katex")) litNodes.push(litWalker.currentNode);
        }
        for (const node of litNodes) {
            if (node.textContent && node.textContent.includes("ARKLITERALTOKEN")) {
                node.textContent = node.textContent.replace(/ARKLITERALTOKEN(\d+)END/g,
                    (full, idx) => literalTokens[Number(idx)] ?? full);
            }
        }
    }
    scheduleHeight();
}

window.renderArkNote = render;
if (window.arkNoteSource !== undefined) render(window.arkNoteSource);
