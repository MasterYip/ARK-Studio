import "./compat.js";
import {marked} from "../../web/vendor/marked/marked.esm.js";
import DOMPurify from "../../web/vendor/dompurify/purify.es.js";

marked.use({renderer:{checkbox({checked}) { return checked ? "☑ " : "☐ "; }}});

// Convert ARK references before sanitization drops unknown URI schemes.
const mediaRef = /^media:(\d{1,18})(?:@[0-9:.]+(?:-[0-9:.]+)?)?$/;
const unitRef = /^(?:unit:)?[A-Z]{1,6}-\d{1,8}(?:#[^\s]+)?$/;
const bareRefPattern = /\b(media:\d{1,18}|[A-Z]{1,6}-\d{1,8}(?:#[A-Za-z0-9_.-]+)?)\b/g;

DOMPurify.addHook("uponSanitizeAttribute", (element, attribute) => {
    const value = attribute.attrValue.trim();
    if (element.tagName === "A" && attribute.attrName === "href" &&
            (mediaRef.test(value) || unitRef.test(value))) {
        attribute.attrValue = "/open?ref=" + encodeURIComponent(value);
    } else if (element.tagName === "IMG" && attribute.attrName === "src") {
        const match = mediaRef.exec(value);
        if (match) attribute.attrValue = "/inline/" + match[1];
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
    const stash = (tex, display) => {
        const id = tokens.length;
        tokens.push({tex, display});
        return display ? `\n\nARKMATHDISPLAYTOKEN${id}END\n\n` : `ARKMATHINLINETOKEN${id}END`;
    };
    // Split out fenced code blocks and inline code spans so we never touch math syntax inside code.
    const parts = String(source || "").split(/(```[\s\S]*?```|~~~[\s\S]*?~~~|`[^`\n]+`)/g);
    const rebuilt = parts.map((seg, idx) => {
        if (idx % 2 === 1) return seg;
        // 1. Block display math: $$...$$ and \[...\]
        let out = seg.replace(/\$\$([\s\S]+?)\$\$|\\\[([\s\S]+?)\\\]/g, (_, a, b) => stash(a || b, true));
        // 2. Inline math: \(...\) and $...$ (avoiding plain currency like "$5 and $6")
        out = out.replace(/\\\(([\s\S]+?)\\\)|(?<!\\)\$(?!\s)((?:[^$\n\\]|\\.)+?)(?<!\s)\$(?!\d)/g, (full, p1, p2) => {
            if (p1 != null) return stash(p1, false);
            const inner = p2 || "";
            if (/^\d[\d,.]*(?:\s+.*)?$/.test(inner) || inner.endsWith("-")) return full;
            return stash(inner, false);
        });
        return out;
    }).join("");
    return {text:rebuilt, tokens};
}

function linkifyBareRefs() {
    const walker = document.createTreeWalker(host, NodeFilter.SHOW_TEXT);
    const nodes = [];
    while (walker.nextNode()) {
        const el = walker.currentNode.parentElement;
        if (el && !el.closest("pre,code,a,.math,.diagram,.katex,script,style")) {
            nodes.push(walker.currentNode);
        }
    }
    for (const node of nodes) {
        const text = node.textContent;
        bareRefPattern.lastIndex = 0;
        let match, end = 0;
        const frag = document.createDocumentFragment();
        while ((match = bareRefPattern.exec(text))) {
            frag.append(text.slice(end, match.index));
            const a = document.createElement("a");
            a.href = "/open?ref=" + encodeURIComponent(match[1]);
            a.textContent = match[1];
            a.className = "ark-pill";
            frag.append(a);
            end = bareRefPattern.lastIndex;
        }
        if (end) {
            frag.append(text.slice(end));
            node.replaceWith(frag);
        }
    }
}

async function render(source) {
    const current = ++revision;
    const isDark = typeof window.arkNoteDark === "boolean"
        ? window.arkNoteDark
        : matchMedia("(prefers-color-scheme: dark)").matches;
    document.documentElement.dataset.theme = isDark ? "dark" : "light";

    const {text: protectedSource, tokens: mathTokens} = protectMath(source);
    host.innerHTML = DOMPurify.sanitize(marked.parse(protectedSource), {
        USE_PROFILES:{html:true}, FORBID_TAGS:["style","form","iframe","object","embed","input","video","audio"],
        FORBID_ATTR:["style","id","name","srcset"]
    });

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
        } else if (href.startsWith("/") || href.startsWith("?") || /^unit:[A-Z]+-\d+$/.test(href)) {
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
        } else if (language === "mermaid") {
            try {
                const {default: mermaid} = await import("../../web/vendor/mermaid/mermaid.esm.min.js");
                if (current !== revision) return;
                mermaid.initialize({
                    startOnLoad:false,
                    securityLevel:"strict",
                    htmlLabels:false,
                    flowchart:{htmlLabels:false, useMaxWidth:true},
                    theme:isDark ? "dark" : "default",
                });
                const {svg} = await mermaid.render("chart" + current + "_" + index, code.textContent);
                if (current !== revision) return;
                const box = document.createElement("div");
                box.className = "diagram";
                box.innerHTML = DOMPurify.sanitize(svg, {
                    USE_PROFILES:{svg:true, svgFilters:true, html:true},
                    ADD_TAGS:["foreignObject"],
                    FORBID_TAGS:["script","iframe","object","embed","form"]
                });
                code.parentElement.replaceWith(box);
            } catch { /* Keep selectable diagram source on unsupported WebView engines. */ }
        }
    }

    linkifyBareRefs();
    scheduleHeight();
}

window.renderArkNote = render;
if (window.arkNoteSource !== undefined) render(window.arkNoteSource);
