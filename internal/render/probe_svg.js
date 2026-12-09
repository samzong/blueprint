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
  const visible = element => {
    const st = styleOf(element);
    return box(element).rects.length > 0 && st.visibility !== "hidden" && st.display !== "none" && Number(st.opacity) > 0;
  };
  const text = element => (element.textContent || "").trim().replace(/\s+/g, " ");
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
  const compositeHex = (color, baseHex) => {
    if (!context || !color || color === "none" || color === "transparent" || !CSS.supports("color", color)) return null;
    if (alpha(color) === 0) return null;
    context.clearRect(0, 0, 1, 1);
    paint(baseHex);
    paint(color);
    return hex();
  };

  const inDefs = node => Boolean(node.closest("defs, clipPath, mask, pattern, symbol"));
  const covers = (outer, inner) => inner.left >= outer.left - 1.5 && inner.right <= outer.right + 1.5 &&
    inner.top >= outer.top - 1.5 && inner.bottom <= outer.bottom + 1.5;
  const intersects = (a, b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 &&
    Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1;

  const transformPoint = (ctm, x, y) => ({
    x: ctm.a * x + ctm.c * y + ctm.e,
    y: ctm.b * x + ctm.d * y + ctm.f,
  });

  const textQuad = el => {
    try {
      const bb = el.getBBox();
      const ctm = el.getScreenCTM();
      if (!bb || !ctm || bb.width <= 0 || bb.height <= 0) return null;
      const sx = Math.hypot(ctm.a, ctm.b) || 1;
      const sy = Math.hypot(ctm.c, ctm.d) || 1;
      const padX = Math.min(1.5 / sx, bb.width * 0.2);
      const padY = Math.min(1.5 / sy, bb.height * 0.2);
      const x0 = bb.x + padX;
      const y0 = bb.y + padY;
      const x1 = bb.x + bb.width - padX;
      const y1 = bb.y + bb.height - padY;
      return [
        transformPoint(ctm, x0, y0),
        transformPoint(ctm, x1, y0),
        transformPoint(ctm, x1, y1),
        transformPoint(ctm, x0, y1),
      ];
    } catch {
      const b = box(el).bounds;
      if (b.width <= 0 || b.height <= 0) return null;
      const px = Math.min(1.5, b.width * 0.2);
      const py = Math.min(1.5, b.height * 0.2);
      return [
        { x: b.left + px, y: b.top + py },
        { x: b.right - px, y: b.top + py },
        { x: b.right - px, y: b.bottom - py },
        { x: b.left + px, y: b.bottom - py },
      ];
    }
  };

  const rawQuad = el => {
    try {
      const bb = el.getBBox();
      const ctm = el.getScreenCTM();
      if (!bb || !ctm || bb.width <= 0 || bb.height <= 0) return null;
      return [
        transformPoint(ctm, bb.x, bb.y),
        transformPoint(ctm, bb.x + bb.width, bb.y),
        transformPoint(ctm, bb.x + bb.width, bb.y + bb.height),
        transformPoint(ctm, bb.x, bb.y + bb.height),
      ];
    } catch {
      const b = box(el).bounds;
      return [
        { x: b.left, y: b.top },
        { x: b.right, y: b.top },
        { x: b.right, y: b.bottom },
        { x: b.left, y: b.bottom },
      ];
    }
  };

  const quadsOverlap = (q1, q2) => {
    if (!q1 || !q2) return false;
    const axes = [];
    for (const q of [q1, q2]) {
      for (let i = 0; i < 2; i++) {
        const p1 = q[i];
        const p2 = q[(i + 1) % 4];
        const dx = p2.x - p1.x;
        const dy = p2.y - p1.y;
        const len = Math.hypot(dx, dy);
        if (len > 0) axes.push({ x: -dy / len, y: dx / len });
      }
    }
    for (const axis of axes) {
      let min1 = Infinity, max1 = -Infinity;
      for (const p of q1) {
        const proj = p.x * axis.x + p.y * axis.y;
        if (proj < min1) min1 = proj;
        if (proj > max1) max1 = proj;
      }
      let min2 = Infinity, max2 = -Infinity;
      for (const p of q2) {
        const proj = p.x * axis.x + p.y * axis.y;
        if (proj < min2) min2 = proj;
        if (proj > max2) max2 = proj;
      }
      if (Math.min(max1, max2) - Math.max(min1, min2) <= 1.0) return false;
    }
    return true;
  };

  const svgEffectReasons = (node, rootSvg) => {
    const found = new Set();
    for (let cur = node; cur && cur !== rootSvg; cur = cur.parentElement) {
      const st = styleOf(cur);
      if (Number(st.opacity) < 1) found.add("SVG opacity");
      if (st.filter && st.filter !== "none") found.add("SVG filter");
      if (st.mixBlendMode && st.mixBlendMode !== "normal") found.add("SVG mix-blend-mode");
    }
    return found;
  };

  const ancestorClipBounds = (node, rootSvg) => {
    for (let cur = node; cur && cur !== rootSvg; cur = cur.parentElement) {
      const clip = cur.getAttribute("clip-path") || styleOf(cur).clipPath || "";
      const m = clip.match(/url\(["']?#([^"')]+)["']?\)/i);
      if (m) {
        const cp = rootSvg.querySelector("#" + CSS.escape(m[1]));
        if (cp) {
          const shape = cp.querySelector("rect, circle, ellipse, polygon, path");
          if (shape) {
            try {
              const bb = shape.getBBox();
              const ctm = cur.getScreenCTM();
              if (bb && ctm && bb.width > 0 && bb.height > 0) {
                const pts = [
                  transformPoint(ctm, bb.x, bb.y),
                  transformPoint(ctm, bb.x + bb.width, bb.y),
                  transformPoint(ctm, bb.x + bb.width, bb.y + bb.height),
                  transformPoint(ctm, bb.x, bb.y + bb.height),
                ];
                return {
                  left: Math.min(...pts.map(p => p.x)),
                  right: Math.max(...pts.map(p => p.x)),
                  top: Math.min(...pts.map(p => p.y)),
                  bottom: Math.max(...pts.map(p => p.y)),
                };
              }
            } catch {}
          }
        }
      }
    }
    return null;
  };

  const unresolved = new Map();
  const recordUnresolved = (element, sample, reasons) => {
    const sel = selector(element);
    const key = sel + "|" + reasons.join("|");
    if (!unresolved.has(key)) unresolved.set(key, { selector: sel, sample, reasons });
  };

  const pairs = new Map();
  const addPair = (fg, bg, role, element, sample) => {
    const sel = selector(element);
    const key = role + "|" + fg + "|" + bg + "|" + sel;
    const item = pairs.get(key);
    if (item) item.count++;
    else pairs.set(key, { foreground: fg, background: bg, role, selector: sel, sample, count: 1 });
  };

  const svgChecks = Array.from(document.querySelectorAll("svg")).filter(svg => !svg.closest("[data-blueprint-preview-ui]")).filter(visible).map(svg => {
    const svgBounds = box(svg).bounds;
    const vbAttr = (svg.getAttribute("viewBox") || "").trim().split(/[\s,]+/).map(Number);
    const vbWidth = vbAttr.length === 4 && Number.isFinite(vbAttr[2]) ? vbAttr[2] : svgBounds.width;
    const isDiagram = svg.getAttribute("data-blueprint-diagram") === "true" || Boolean(config.isStandaloneSVG);

    const ancestorStyles = [];
    const svgReasons = new Set();
    if (!context) svgReasons.add("sRGB canvas unavailable");
    for (let current = svg; current; current = current.parentElement) {
      const style = styleOf(current);
      ancestorStyles.push(style);
      if (style.backgroundImage !== "none") svgReasons.add("background-image");
      if (Number(style.opacity) < 1) svgReasons.add("opacity");
      if (style.filter !== "none" || (style.backdropFilter && style.backdropFilter !== "none")) svgReasons.add("filter");
      if (style.mixBlendMode !== "normal") svgReasons.add("mix-blend-mode");
    }

    let svgSurface = null;
    if (!svgReasons.size && context) {
      context.clearRect(0, 0, 1, 1);
      const rev = ancestorStyles.slice().reverse();
      for (const s of rev) paint(s.backgroundColor);
      const rootAlpha = context.getImageData(0, 0, 1, 1).data[3];
      const darkScheme = config.mode === "dark" ||
        styleOf(document.documentElement).colorScheme.includes("dark") ||
        /\bdark\b/i.test(document.querySelector('meta[name="color-scheme" i]')?.content || "");
      if (rootAlpha < 255 && darkScheme) {
        svgReasons.add("browser canvas color");
      } else {
        context.clearRect(0, 0, 1, 1);
        paint("#ffffff");
        for (const s of rev) paint(s.backgroundColor);
        svgSurface = hex();
      }
    }
    if (svgReasons.size) recordUnresolved(svg, text(svg).slice(0, 80), Array.from(svgReasons));

    const hasDirectText = node => Array.from(node.childNodes).some(n => n.nodeType === Node.TEXT_NODE && n.textContent.trim());
    const texts = Array.from(svg.querySelectorAll("text")).filter(t => !inDefs(t) && visible(t) && text(t).length > 0);
    const textLeaves = Array.from(svg.querySelectorAll("text, tspan"))
      .filter(n => !inDefs(n) && hasDirectText(n) && visible(n));
    const paintedShapes = Array.from(svg.querySelectorAll("rect, path, circle, ellipse, polygon"))
      .filter(s => !inDefs(s) && visible(s));

    const textQuads = [];
    const svgOverflows = [];
    const textOverlaps = [];
    let minScale = null;
    let maxScale = null;

    for (const t of texts) {
      const label = text(t).slice(0, 80);
      const sel = selector(t);
      const rq = rawQuad(t);
      const clipBox = ancestorClipBounds(t, svg);
      if (rq) {
        const outOfSvg = rq.some(p =>
          p.x < svgBounds.left - 2 || p.x > svgBounds.right + 2 ||
          p.y < svgBounds.top - 2 || p.y > svgBounds.bottom + 2);
        const outOfClip = clipBox ? rq.some(p =>
          p.x < clipBox.left - 2 || p.x > clipBox.right + 2 ||
          p.y < clipBox.top - 2 || p.y > clipBox.bottom + 2) : false;
        if (outOfSvg || outOfClip) {
          svgOverflows.push({ selector: sel, label, clipped: outOfClip });
        }
      }
      const tq = textQuad(t);
      if (tq) textQuads.push({ selector: sel, label, quad: tq, element: t });

      const tspans = Array.from(t.children).filter(c => c.localName === "tspan" && visible(c) && text(c).length > 0);
      for (let i = 0; i < tspans.length; i++) {
        for (let j = i + 1; j < tspans.length; j++) {
          const qa = textQuad(tspans[i]);
          const qb = textQuad(tspans[j]);
          if (quadsOverlap(qa, qb)) {
            textOverlaps.push({
              selector: selector(tspans[i]),
              otherSelector: selector(tspans[j]),
              first: text(tspans[i]).slice(0, 60),
              second: text(tspans[j]).slice(0, 60),
            });
          }
        }
      }
    }

    for (let i = 0; i < textQuads.length; i++) {
      for (let j = i + 1; j < textQuads.length; j++) {
        if (quadsOverlap(textQuads[i].quad, textQuads[j].quad)) {
          textOverlaps.push({
            selector: textQuads[i].selector,
            otherSelector: textQuads[j].selector,
            first: textQuads[i].label,
            second: textQuads[j].label,
          });
        }
      }
    }

    for (const leaf of textLeaves) {
      const ctm = leaf.getScreenCTM();
      const scale = ctm ? Math.min(Math.hypot(ctm.a, ctm.b), Math.hypot(ctm.c, ctm.d)) : 1;
      minScale = minScale === null ? scale : Math.min(minScale, scale);
      maxScale = maxScale === null ? scale : Math.max(maxScale, scale);

      const b = box(leaf).bounds;
      const label = text(leaf).slice(0, 80);
      if (svgSurface) {
        const localReasons = svgEffectReasons(leaf, svg);
        for (let cur = leaf; cur && cur.localName !== "svg"; cur = cur.parentElement) {
          if (Number(styleOf(cur).fillOpacity || 1) < 1) localReasons.add("SVG fill-opacity");
        }
        let localSurface = svgSurface;
        let surfaceUncertain = false;
        for (const s of paintedShapes) {
          const st = styleOf(s);
          if (!st.fill || st.fill === "none" || st.fill === "transparent") continue;
          const sb = box(s).bounds;
          if (!intersects(sb, b)) continue;
          const pos = s.compareDocumentPosition(leaf);
          if (pos & Node.DOCUMENT_POSITION_PRECEDING) {
            localReasons.add("SVG shape over text");
            continue;
          }
          if (!(pos & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
          if (s.localName === "rect" && covers(sb, b) && !/^url\(/i.test(st.fill) &&
              Number(st.fillOpacity || 1) === 1 && svgEffectReasons(s, svg).size === 0) {
            const rf = compositeHex(st.fill, localSurface);
            if (rf) {
              localSurface = rf;
              if (alpha(st.fill) === 255) surfaceUncertain = false;
            }
          } else {
            surfaceUncertain = true;
          }
        }
        if (surfaceUncertain) localReasons.add("SVG uncertain surface");
        if (localReasons.size) {
          recordUnresolved(leaf, label, Array.from(localReasons));
        } else if (/^url\(/i.test(styleOf(leaf).fill)) {
          recordUnresolved(leaf, label, ["SVG paint server fill"]);
        } else {
          const tf = compositeHex(styleOf(leaf).fill, localSurface);
          if (tf) addPair(tf, localSurface, "text", leaf, label);
        }
      }
    }

    if (svgSurface) {
      for (const shape of svg.querySelectorAll("path, line, circle, ellipse, rect, polyline, polygon")) {
        if (inDefs(shape) || !visible(shape)) continue;
        const st = styleOf(shape);
        if (parseFloat(st.strokeWidth) >= 1.2 && st.stroke && st.stroke !== "none") {
          const shapeReasons = svgEffectReasons(shape, svg);
          if (Number(st.strokeOpacity || 1) < 1) shapeReasons.add("SVG stroke-opacity");
          const shapeBounds = box(shape).bounds;
          let shapeSurface = svgSurface;
          for (const s of paintedShapes) {
            if (s === shape || s.localName !== "rect") continue;
            if (!(s.compareDocumentPosition(shape) & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
            const rst = styleOf(s);
            if (!rst.fill || rst.fill === "none" || rst.fill === "transparent" || /^url\(/i.test(rst.fill)) continue;
            if (covers(box(s).bounds, shapeBounds) && Number(rst.fillOpacity || 1) === 1 && svgEffectReasons(s, svg).size === 0) {
              const rf = compositeHex(rst.fill, shapeSurface);
              if (rf) shapeSurface = rf;
            }
          }
          if (shapeReasons.size) {
            recordUnresolved(shape, selector(shape), Array.from(shapeReasons));
          } else if (/^url\(/i.test(st.stroke)) {
            recordUnresolved(shape, selector(shape), ["SVG paint server stroke"]);
          } else {
            const sf = compositeHex(st.stroke, shapeSurface);
            if (sf) addPair(sf, shapeSurface, "mark", shape, selector(shape));
          }
        }
      }
    }

    return {
      selector: selector(svg),
      viewBoxWidth: vbWidth,
      isDiagram,
      minScale: minScale === null ? null : Number(minScale.toFixed(3)),
      maxScale: maxScale === null ? null : Number(maxScale.toFixed(3)),
      svgOverflows,
      textOverlaps,
    };
  });

  return {
    svgChecks,
    pairs: Array.from(pairs.values()),
    unresolved: Array.from(unresolved.values()),
  };
})
