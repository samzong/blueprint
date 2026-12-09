(function(config) {
  const geometry = new WeakMap();
  const box = element => {
    if (!geometry.has(element)) {
      geometry.set(element, {
        rects: Array.from(element.getClientRects()),
        bounds: element.getBoundingClientRect(),
      });
    }
    return geometry.get(element);
  };
  const styles = new WeakMap();
  const styleOf = element => {
    if (!styles.has(element)) styles.set(element, getComputedStyle(element));
    return styles.get(element);
  };
  const isScreenReaderOnly = element => {
    for (let cur = element; cur && cur !== document.body && cur !== document.documentElement; cur = cur.parentElement) {
      const st = styleOf(cur);
      if (st.position === "absolute" || st.position === "fixed") {
        const b = box(cur).bounds;
        if (b.width <= 2 && b.height <= 2 && st.overflow !== "visible") return true;
        if (st.clip === "rect(0px, 0px, 0px, 0px)" || (st.clipPath && st.clipPath.includes("inset(50%)"))) return true;
      }
    }
    return false;
  };
  const isAccessibilityHidden = element => {
    for (let cur = element; cur; cur = cur.parentElement) {
      if (cur.getAttribute && (cur.getAttribute("aria-hidden") === "true" || cur.hasAttribute("inert"))) return true;
      const st = styleOf(cur);
      if (st.display === "none" || st.visibility === "hidden") return true;
    }
    return false;
  };
  const visible = element => {
    const b = box(element);
    return b.rects.length > 0 && styleOf(element).visibility !== "hidden" && styleOf(element).display !== "none";
  };
  const cleanText = element => {
    let out = "";
    const walk = node => {
      if (node.nodeType === Node.TEXT_NODE) {
        out += node.textContent || "";
        return;
      }
      if (node.nodeType !== Node.ELEMENT_NODE) return;
      const tag = node.localName;
      if (tag === "script" || tag === "style" || tag === "noscript" || tag === "template") return;
      for (let c = node.firstChild; c; c = c.nextSibling) walk(c);
    };
    walk(element);
    return out.trim().replace(/\s+/g, " ");
  };
  const selector = element => {
    if (!element || element === document.documentElement) return "html";
    if (element.id) return "#" + CSS.escape(element.id);
    const parts = [];
    for (let current = element; current && current !== document.documentElement; current = current.parentElement) {
      if (!current.parentElement) break;
      const idx = Array.from(current.parentElement.children).indexOf(current) + 1;
      parts.unshift(current.localName + ":nth-child(" + idx + ")");
    }
    return "html > " + parts.join(" > ");
  };
  const accessibleName = element => {
    const labelledBy = (element.getAttribute("aria-labelledby") || "")
      .split(/\s+/).filter(Boolean)
      .map(id => {
        const ref = document.getElementById(id);
        return ref ? cleanText(ref) : "";
      }).join(" ").trim();
    if (labelledBy) return labelledBy;
    const ariaLabel = element.getAttribute("aria-label")?.trim();
    if (ariaLabel) return ariaLabel;
    const labelsText = Array.from(element.labels || []).map(cleanText).join(" ").trim();
    if (labelsText) return labelsText;
    if (element.matches("input")) {
      const val = element.value?.trim();
      if (val) return val;
      if (element.matches('input[type="submit"]')) return "Submit";
      if (element.matches('input[type="reset"]')) return "Reset";
    } else {
      const t = cleanText(element);
      if (t) return t;
    }
    const imgAlt = Array.from(element.querySelectorAll("img[alt]")).map(img => img.alt.trim()).filter(Boolean).join(" ").trim();
    if (imgAlt) return imgAlt;
    const alt = element.getAttribute("alt")?.trim();
    if (alt) return alt;
    const title = element.getAttribute("title")?.trim();
    if (title) return title;
    return "";
  };
  const describe = element => ({
    selector: selector(element),
    tag: element.tagName.toLowerCase(),
    id: element.id || "",
    role: element.getAttribute("role") || "",
    type: element.getAttribute("type") || "",
    text: cleanText(element).slice(0, 120),
  });
  const isPreviewUI = element => Boolean(element && element.closest && element.closest("[data-blueprint-preview-ui]"));
  const unnamedControls = Array.from(document.querySelectorAll(
    'button, a[href], input[type="button"], input[type="submit"], input[type="reset"], [role="button"], [role="link"]'
  )).filter(el => !isPreviewUI(el) && visible(el) && !isAccessibilityHidden(el)).filter(el => !accessibleName(el)).map(describe);

  const unlabeledInputs = Array.from(document.querySelectorAll(
    'input:not([type="hidden"]):not([type="button"]):not([type="submit"]):not([type="reset"]), select, textarea'
  )).filter(el => !isPreviewUI(el) && visible(el) && !isAccessibilityHidden(el)).filter(el => {
    const labelledBy = (el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean)
      .some(id => {
        const ref = document.getElementById(id);
        return ref && cleanText(ref).length > 0;
      });
    return !labelledBy && !el.getAttribute("aria-label")?.trim() &&
      !Array.from(el.labels || []).some(label => cleanText(label).length > 0) &&
      !el.getAttribute("title")?.trim();
  }).map(describe);

  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 1;
  const context = canvas.getContext("2d", { colorSpace: "srgb", willReadFrequently: true });
  const hex = () => "#" + Array.from(context.getImageData(0, 0, 1, 1).data)
    .slice(0, 3).map(ch => ch.toString(16).padStart(2, "0")).join("");
  const paint = color => {
    if (!CSS.supports("color", color)) throw new Error("Unsupported color: " + color);
    context.fillStyle = color;
    context.fillRect(0, 0, 1, 1);
  };
  const alphas = new Map();
  const alpha = color => {
    if (!context) return 255;
    if (!alphas.has(color)) {
      context.clearRect(0, 0, 1, 1);
      paint(color);
      alphas.set(color, context.getImageData(0, 0, 1, 1).data[3]);
    }
    return alphas.get(color);
  };
  const hasGeneratedContent = content => content && content !== "none" && content !== "normal" &&
    content !== '""' && content !== "''";
  const active = (style, property, normal = "none") => Boolean(style[property] && style[property] !== normal);
  const visibleOutline = style => parseFloat(style.outlineWidth) > 0 &&
    style.outlineStyle !== "none" && alpha(style.outlineColor) > 0;
  const hasPaint = style => alpha(style.backgroundColor) > 0 || style.backgroundImage !== "none" ||
    active(style, "boxShadow") || active(style, "borderImageSource") || visibleOutline(style) ||
    ["Top", "Right", "Bottom", "Left"].some(side =>
      parseFloat(style["border" + side + "Width"]) > 0 && alpha(style["border" + side + "Color"]) > 0);
  const hasCompositing = style => ["filter", "backdropFilter", "maskImage"].some(p => active(style, p)) ||
    active(style, "mixBlendMode", "normal");

  const pseudoVisuals = new WeakMap();
  const pseudoVisual = (element, pseudo) => {
    if (!pseudoVisuals.has(element)) pseudoVisuals.set(element, new Map());
    const cache = pseudoVisuals.get(element);
    if (!cache.has(pseudo)) {
      const style = getComputedStyle(element, pseudo);
      const content = style.content;
      const rendered = content && content !== "none" && content !== "normal" && style.display !== "none" &&
        style.visibility === "visible" && Number(style.opacity) !== 0;
      const generatedText = Boolean(rendered && hasGeneratedContent(content));
      const hasVisualOutput = Boolean(rendered && (generatedText || hasPaint(style) || hasCompositing(style)));
      const outsideFlow = style.position !== "static" || style.float !== "none" ||
        ["transform", "translate", "scale", "rotate", "offsetPath"].some(p => active(style, p)) ||
        styleOf(element).display.includes("grid") ||
        ["Top", "Right", "Bottom", "Left"].some(side => parseFloat(style["margin" + side]) < 0);
      const outsidePaint = hasCompositing(style) ||
        ["boxShadow", "clipPath", "borderImageSource", "webkitBoxReflect"].some(p => active(style, p)) ||
        visibleOutline(style);
      cache.set(pseudo, {
        content, generatedText, hasVisualOutput,
        mayCoverText: hasVisualOutput && (generatedText || outsideFlow || outsidePaint),
      });
    }
    return cache.get(pseudo);
  };

  const hiddenMap = new WeakMap();
  const stationaryHidden = element => {
    if (!element) return false;
    if (!hiddenMap.has(element)) {
      const st = styleOf(element);
      hiddenMap.set(element, (Number(st.opacity) === 0 && st.pointerEvents === "none") ||
        Number(st.opacity) === 0 ||
        stationaryHidden(element.parentElement));
    }
    return hiddenMap.get(element);
  };

  const unpaintedContainer = element => {
    const style = styleOf(element);
    return !hasPaint(style) && !hasCompositing(style) && !active(style, "clipPath") &&
      !element.matches("img, svg, canvas, video, iframe, input, textarea, select") &&
      !Array.from(element.childNodes).some(n => n.nodeType === Node.TEXT_NODE && n.textContent.trim()) &&
      ["::before", "::after"].every(p => !pseudoVisual(element, p).hasVisualOutput);
  };
  const elements = Array.from(document.querySelectorAll("body *")).filter(el => !isPreviewUI(el) && visible(el));
  const contrastElements = elements.filter(el => !stationaryHidden(el) && !isScreenReaderOnly(el));
  const pairs = new Map();
  const unresolved = new Map();
  const recordUnresolved = (element, sample, reasons) => {
    const sel = selector(element);
    const key = sel + "|" + reasons.join("|");
    if (!unresolved.has(key)) {
      unresolved.set(key, { selector: sel, sample, reasons });
    }
  };

  const measure = (element, sample, rects, color) => {
    let stopClipping = false;
    for (let current = element; current; current = current.parentElement) {
      const style = styleOf(current);
      if (stopClipping) break;
      stopClipping = style.position === "absolute" || style.position === "fixed";
      if (style.display === "inline" || style.display === "contents") continue;
      const bounds = box(current).bounds;
      const left = bounds.left + current.clientLeft;
      const top = bounds.top + current.clientTop;
      rects = rects.map(rect => ({
        left: style.overflowX === "visible" ? rect.left : Math.max(rect.left, left),
        right: style.overflowX === "visible" ? rect.right : Math.min(rect.right, left + current.clientWidth),
        top: style.overflowY === "visible" ? rect.top : Math.max(rect.top, top),
        bottom: style.overflowY === "visible" ? rect.bottom : Math.min(rect.bottom, top + current.clientHeight),
      })).filter(rect => rect.right > rect.left && rect.bottom > rect.top);
    }
    if (!rects.length) return;

    const chain = [];
    const chainEls = [];
    const reasons = new Set();
    let opaqueAncestor = null;
    for (let current = element; current; current = current.parentElement) {
      const style = styleOf(current);
      chain.push(style);
      chainEls.push(current);
      if (style.visibility !== "visible") reasons.add("non-visible ancestor");
      const canvasBackground = current === document.documentElement ||
        (current === document.body && alpha(styleOf(document.documentElement).backgroundColor) === 0);
      if (!canvasBackground && alpha(style.backgroundColor) > 0) {
        const bounds = box(current).bounds;
        if (style.display === "contents" || rects.some(r =>
          r.left < bounds.left - 1.5 || r.right > bounds.right + 1.5 ||
          r.top < bounds.top - 1.5 || r.bottom > bounds.bottom + 1.5)) {
          reasons.add("background box does not cover text");
        }
        if (!opaqueAncestor && alpha(style.backgroundColor) === 255) {
          opaqueAncestor = current;
        }
      }
      if (style.backgroundImage !== "none") reasons.add("background-image");
      if (Number(style.opacity) < 1) reasons.add("opacity");
      if (style.filter !== "none" || (style.backdropFilter && style.backdropFilter !== "none")) reasons.add("filter");
      if (style.mixBlendMode !== "normal") reasons.add("mix-blend-mode");
      if (style.backgroundClip === "text" || (style.webkitTextFillColor && style.webkitTextFillColor !== style.color)) reasons.add("text fill");
      if (style.maskImage && style.maskImage !== "none") reasons.add("mask");
      if (style.clipPath !== "none") reasons.add("clip-path");
      for (const pseudo of ["::before", "::after"]) {
        const visual = pseudoVisual(current, pseudo);
        if (visual.generatedText) reasons.add("pseudo-element");
        else if (visual.mayCoverText) reasons.add("pseudo-element background");
      }
    }

    const firstRect = rects[0];
    const inViewport = firstRect.right > 0 && firstRect.left < innerWidth && firstRect.bottom > 0 && firstRect.top < innerHeight;
    if (inViewport) {
      const cx = Math.min(Math.max((firstRect.left + firstRect.right) / 2, 0), Math.max(0, innerWidth - 1));
      const cy = Math.min(Math.max((firstRect.top + firstRect.bottom) / 2, 0), Math.max(0, innerHeight - 1));
      const stack = document.elementsFromPoint(cx, cy);
      const selfIdx = stack.findIndex(item => item === element || element.contains(item));
      if (selfIdx > 0) {
        for (let k = 0; k < selfIdx; k++) {
          const above = stack[k];
          if (!above.contains(element) && !unpaintedContainer(above)) {
            reasons.add("overlapping element");
            break;
          }
        }
      }
      if (selfIdx >= 0 && !opaqueAncestor) {
        for (let k = selfIdx + 1; k < stack.length; k++) {
          const below = stack[k];
          if (chainEls.includes(below)) continue;
          if (!unpaintedContainer(below) && alpha(styleOf(below).backgroundColor) > 0) {
            reasons.add("non-ancestor background");
            break;
          }
        }
      }
    }

    if (!context) reasons.add("sRGB canvas unavailable");
    if (reasons.size) {
      recordUnresolved(element, sample, Array.from(reasons));
      return;
    }

    try {
      context.clearRect(0, 0, 1, 1);
      const backgrounds = chain.slice().reverse();
      for (const style of backgrounds) paint(style.backgroundColor);
      const rootAlpha = context.getImageData(0, 0, 1, 1).data[3];
      const darkScheme = config.mode === "dark" ||
        styleOf(document.documentElement).colorScheme.includes("dark") ||
        /\bdark\b/i.test(document.querySelector('meta[name="color-scheme" i]')?.content || "");
      if (rootAlpha < 255 && darkScheme) {
        recordUnresolved(element, sample, ["browser canvas color"]);
        return;
      }
      context.clearRect(0, 0, 1, 1);
      paint("#ffffff");
      for (const style of backgrounds) paint(style.backgroundColor);
      const background = hex();
      paint(color);
      const foreground = hex();
      const sel = selector(element);
      const key = foreground + "|" + background + "|" + sel;
      const item = pairs.get(key);
      if (item) item.count++;
      else pairs.set(key, { foreground, background, role: "text", selector: sel, sample, count: 1 });
    } catch (error) {
      recordUnresolved(element, sample, [String(error)]);
    }
  };

  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const element = node.parentElement;
    if (!element) continue;
    const sample = node.textContent.trim().replace(/\s+/g, " ").slice(0, 80);
    if (!sample || !visible(element) || stationaryHidden(element) || isScreenReaderOnly(element)) continue;
    if (element.closest("script, style, noscript, template, svg, canvas, iframe, input, textarea, select")) continue;
    const range = document.createRange();
    range.selectNodeContents(node);
    const rects = Array.from(range.getClientRects()).filter(r => r.width > 0 && r.height > 0);
    if (rects.length) measure(element, sample, rects, styleOf(element).color);
  }

  const seenIds = new Map();
  const duplicateIds = [];
  const dupSet = new Set();
  const idWalker = document.createTreeWalker(document.documentElement, NodeFilter.SHOW_ELEMENT);
  while (idWalker.nextNode()) {
    const el = idWalker.currentNode;
    if (el.closest("template, [data-blueprint-preview-ui]")) continue;
    const id = el.getAttribute("id")?.trim();
    if (!id) continue;
    if (seenIds.has(id) && !dupSet.has(id)) {
      dupSet.add(id);
      duplicateIds.push({ id, selector: "#" + CSS.escape(id) });
    } else {
      seenIds.set(id, el);
    }
  }

  const hasDirectText = node => Array.from(node.childNodes).some(n => n.nodeType === Node.TEXT_NODE && n.textContent.trim());
  const rawFontSizes = [];
  for (const element of contrastElements) {
    if (element.closest("script, style, noscript, template, svg, code, pre, kbd, samp, .key-badge")) continue;
    if (hasDirectText(element)) rawFontSizes.push(parseFloat(styleOf(element).fontSize));
  }
  const fontClusters = [];
  for (const size of rawFontSizes.filter(Number.isFinite).sort((a, b) => a - b)) {
    if (!fontClusters.length || size - fontClusters[fontClusters.length - 1] > 1) fontClusters.push(size);
  }
  const h1 = document.querySelector("h1");
  const h2 = document.querySelector("h2");
  const typography = {
    bodyFontSize: parseFloat(styleOf(document.body).fontSize),
    h1FontSize: h1 && visible(h1) ? parseFloat(styleOf(h1).fontSize) : null,
    h2FontSize: h2 && visible(h2) ? parseFloat(styleOf(h2).fontSize) : null,
    distinctFontSizeCount: fontClusters.length,
  };

  const pageWidth = document.documentElement.scrollWidth;
  const overflows = pageWidth > innerWidth + 1;
  let overflowCulprit = null;
  if (overflows) {
    let worstRight = innerWidth;
    for (const el of contrastElements) {
      let insideScroll = false;
      for (let p = el.parentElement; p && p !== document.documentElement; p = p.parentElement) {
        const ox = styleOf(p).overflowX;
        if (ox === "auto" || ox === "scroll" || ox === "hidden" || ox === "clip") {
          insideScroll = true;
          break;
        }
      }
      if (insideScroll) continue;
      const b = box(el).bounds;
      if (b.right > worstRight + 1) {
        worstRight = b.right;
        overflowCulprit = { selector: selector(el), right: Math.round(b.right) };
      }
    }
  }

  const collapsedLandmarks = [];
  if (config.checkCollapsedLandmarks) {
    const hasHiddenAncestor = el => {
      for (let cur = el; cur; cur = cur.parentElement) {
        if (cur.parentElement && cur.parentElement.tagName === "DETAILS" && !cur.parentElement.open && cur.tagName !== "SUMMARY") return true;
        const st = styleOf(cur);
        if (st.display === "none" || st.visibility === "hidden") return true;
      }
      return false;
    };
    for (const el of document.querySelectorAll("header, main, nav, footer, article, section")) {
      if (el.closest("template")) continue;
      if (hasHiddenAncestor(el) || isScreenReaderOnly(el)) continue;
      const hasContent = cleanText(el).length > 0 || el.querySelector("img, svg, canvas, table, input, button") !== null;
      if (!hasContent) continue;
      const b = box(el).bounds;
      if (b.height < 1) {
        collapsedLandmarks.push({ selector: selector(el), height: b.height });
      }
    }
  }

  return {
    viewport: innerWidth,
    pageWidth,
    overflows,
    overflowCulprit,
    duplicateIds,
    unnamedControls,
    unlabeledInputs,
    typography,
    collapsedLandmarks,
    pairs: Array.from(pairs.values()),
    unresolved: Array.from(unresolved.values()),
  };
})
