function createAnnotateInspector(targetLabel) {
  function cssEscape(value) {
    if (window.CSS && typeof window.CSS.escape === "function") {
      return window.CSS.escape(value);
    }
    return String(value).replace(/([^\w-])/g, "\\$1");
  }

  function matchesUnique(selector, el) {
    try {
      const all = document.querySelectorAll(selector);
      return all.length === 1 && all[0] === el;
    } catch {
      return false;
    }
  }

  function buildSelector(el) {
    if (!el || el === document.documentElement) return "html";
    if (el === document.body) return "body";
    if (el.id) {
      const idSel = "#" + cssEscape(el.id);
      if (matchesUnique(idSel, el)) return idSel;
    }
    for (const attr of ["data-testid", "data-bp-node"]) {
      const val = el.getAttribute && el.getAttribute(attr);
      if (val) {
        const attrSel = "[" + attr + '="' + val.replace(/["\\]/g, "\\$&") + '"]';
        if (matchesUnique(attrSel, el)) return attrSel;
      }
    }
    const parts = [];
    let cur = el;
    while (cur && cur.nodeType === 1 && cur !== document.documentElement) {
      if (cur.id) {
        const idSel = "#" + cssEscape(cur.id);
        const candidate = [idSel].concat(parts).join(" > ");
        if (matchesUnique(candidate, el)) return candidate;
      }
      const tag = cur.localName || cur.tagName.toLowerCase();
      let seg = tag;
      if (typeof cur.className === "string" && cur.className.trim()) {
        const classes = cur.className.trim().split(/\s+/).filter(c => /^[A-Za-z_-][A-Za-z0-9_-]{0,36}$/.test(c)).slice(0, 2);
        if (classes.length) {
          seg += "." + classes.map(cssEscape).join(".");
        }
      }
      const parent = cur.parentElement;
      if (parent) {
        const sameTag = Array.from(parent.children).filter(ch => (ch.localName || ch.tagName.toLowerCase()) === tag);
        if (sameTag.length > 1) {
          seg += ":nth-of-type(" + (sameTag.indexOf(cur) + 1) + ")";
        }
      }
      parts.unshift(seg);
      const joined = parts.join(" > ");
      if (matchesUnique(joined, el)) return joined;
      cur = parent;
    }
    const fallback = [];
    for (let node = el; node && node !== document.documentElement; node = node.parentElement) {
      const tag = node.localName || node.tagName.toLowerCase();
      const parent = node.parentElement;
      const idx = parent ? Array.from(parent.children).indexOf(node) + 1 : 1;
      fallback.unshift(tag + ":nth-child(" + idx + ")");
    }
    return "html > " + fallback.join(" > ");
  }

  function resolveBgColor(el) {
    for (let cur = el; cur && cur.nodeType === 1; cur = cur.parentElement) {
      const bg = getComputedStyle(cur).backgroundColor;
      if (bg && bg !== "transparent" && bg !== "rgba(0, 0, 0, 0)") return bg;
    }
    return "transparent";
  }

  function detectSlideContext(el) {
    if (window.Reveal && typeof window.Reveal.getIndices === "function") {
      try {
        const idx = window.Reveal.getIndices();
        const total = typeof window.Reveal.getTotalSlides === "function" ? window.Reveal.getTotalSlides() : null;
        const pos = "h=" + idx.h + (idx.v ? ", v=" + idx.v : "");
        return total ? pos + " (" + (idx.h + 1) + "/" + total + ")" : pos;
      } catch {}
    }
    if (el && el.closest) {
      const sec = el.closest(".reveal .slides section, section[data-slide]");
      if (sec && sec.parentElement) {
        const siblings = Array.from(sec.parentElement.children).filter(n => n.localName === "section");
        const i = siblings.indexOf(sec);
        if (i >= 0) return "slide " + (i + 1) + "/" + siblings.length;
      }
    }
    return "";
  }

  function detectColorScheme() {
    const attr = document.documentElement.getAttribute("data-theme") || document.documentElement.dataset.colorScheme;
    if (attr) return attr;
    if (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) return "dark";
    return "light";
  }

  function inspectElement(el) {
    const rect = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    const fontFamily = (cs.fontFamily || "").split(",")[0].replace(/["']/g, "").trim();
    const font = cs.fontSize + (fontFamily ? " " + fontFamily : "");
    const anomalies = [];
    if (el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1) {
      anomalies.push("horizontal-overflow(" + el.scrollWidth + ">" + el.clientWidth + ")");
    }
    if (el.clientHeight > 0 && el.scrollHeight > el.clientHeight + 1 && (cs.overflowY === "hidden" || cs.overflowY === "clip")) {
      anomalies.push("vertical-clip(" + el.scrollHeight + ">" + el.clientHeight + ")");
    }
    return {
      kind: "element",
      selector: buildSelector(el),
      tag: el.localName || el.tagName.toLowerCase(),
      text: (el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 80),
      bbox: { x: Math.round(rect.left), y: Math.round(rect.top), w: Math.round(rect.width), h: Math.round(rect.height) },
      pageBox: { x: Math.round(rect.left + window.scrollX), y: Math.round(rect.top + window.scrollY), w: Math.round(rect.width), h: Math.round(rect.height) },
      styles: { font, color: cs.color, bg: resolveBgColor(el) },
      anomalies,
      route: location.pathname + location.hash,
      slide: detectSlideContext(el)
    };
  }

  function inspectRegion(rx, ry, rw, rh) {
    const right = rx + rw;
    const bottom = ry + rh;
    const found = [];
    const seen = new Set();
    const candidates = document.body ? document.body.querySelectorAll("h1,h2,h3,h4,p,li,a,button,img,svg,table,pre,blockquote,section,article,div") : [];
    for (const el of candidates) {
      if (found.length >= 4) break;
      if (el.closest("[data-blueprint-preview-ui]")) continue;
      const r = el.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0 || r.right < rx || r.left > right || r.bottom < ry || r.top > bottom) continue;
      if (el.localName === "div" || el.localName === "section" || el.localName === "article") {
        const hasDirectText = Array.from(el.childNodes).some(n => n.nodeType === 3 && n.textContent.trim());
        if (!hasDirectText) continue;
      }
      const sel = buildSelector(el);
      if (seen.has(sel)) continue;
      seen.add(sel);
      const txt = (el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 48).replace(/"/g, '\\"');
      found.push(txt ? inlineCode(sel) + ' ("' + txt + '")' : inlineCode(sel));
    }
    return {
      kind: "region",
      selector: "region(" + Math.round(rx) + "," + Math.round(ry) + "," + Math.round(rw) + "x" + Math.round(rh) + ")",
      tag: "region",
      text: "",
      bbox: { x: Math.round(rx), y: Math.round(ry), w: Math.round(rw), h: Math.round(rh) },
      pageBox: { x: Math.round(rx + window.scrollX), y: Math.round(ry + window.scrollY), w: Math.round(rw), h: Math.round(rh) },
      regionElements: found,
      styles: null,
      anomalies: [],
      route: location.pathname + location.hash,
      slide: detectSlideContext(document.body)
    };
  }

  function inlineCode(value) {
    const s = String(value || "");
    const runs = s.match(/`+/g);
    const fence = "`".repeat(runs ? Math.max(...runs.map(r => r.length)) + 1 : 1);
    const pad = s.startsWith("`") || s.endsWith("`") ? " " : "";
    return fence + pad + s + pad + fence;
  }

  function formatMarkdown(notes) {
    const lines = [
      "Please update this Blueprint Artifact based on these preview annotations:",
      "",
      "- Target: " + inlineCode(targetLabel || location.pathname),
      "- Viewport: " + inlineCode(window.innerWidth + "x" + window.innerHeight) + " (" + detectColorScheme() + ")",
      "- Route: " + inlineCode(location.pathname + location.hash)
    ];
    const deckSlide = detectSlideContext(document.body);
    if (deckSlide) lines.push("- Current slide: " + inlineCode(deckSlide));
    notes.forEach((item, index) => {
      lines.push("");
      if (item.kind === "region") {
        lines.push("### " + (index + 1) + ". Region (" + inlineCode(item.bbox.w + "x" + item.bbox.h) + " at " + inlineCode(item.bbox.x + "," + item.bbox.y) + ")");
        lines.push("- Box: " + inlineCode("x=" + item.bbox.x + ", y=" + item.bbox.y + ", w=" + item.bbox.w + ", h=" + item.bbox.h));
        if (item.regionElements && item.regionElements.length) {
          lines.push("- Elements in region: " + item.regionElements.join(", "));
        }
      } else {
        lines.push("### " + (index + 1) + ". " + inlineCode(item.selector));
        if (item.text) lines.push('- Text: "' + item.text.replace(/"/g, '\\"') + '"');
        lines.push("- Box: " + inlineCode("x=" + item.bbox.x + ", y=" + item.bbox.y + ", w=" + item.bbox.w + ", h=" + item.bbox.h));
        if (item.styles) lines.push("- Style: " + inlineCode(item.styles.font) + ", color " + inlineCode(item.styles.color) + ", bg " + inlineCode(item.styles.bg));
        if (item.anomalies && item.anomalies.length) lines.push("- Overflow: " + inlineCode(item.anomalies.join(", ")));
      }
      if (item.slide) lines.push("- Slide: " + inlineCode(item.slide));
      const noteLines = String(item.note || "").split(/\r?\n/);
      if (noteLines.length === 1) {
        lines.push("- Note: " + noteLines[0]);
      } else {
        lines.push("- Note:");
        noteLines.forEach(l => lines.push("  " + l));
      }
    });
    return lines.join("\n") + "\n";
  }

  return { buildSelector, detectSlideContext, inspectElement, inspectRegion, formatMarkdown };
}
