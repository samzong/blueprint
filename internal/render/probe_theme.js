(function(config) {
  const styleOf = el => getComputedStyle(el);
  const visible = el => el.getClientRects().length > 0 && styleOf(el).visibility !== "hidden" && styleOf(el).display !== "none";
  const isSR = el => {
    for (let cur = el; cur && cur !== document.body && cur !== document.documentElement; cur = cur.parentElement) {
      const st = styleOf(cur);
      if (st.position === "absolute" || st.position === "fixed") {
        const b = cur.getBoundingClientRect();
        if (b.width <= 2 && b.height <= 2 && st.overflow !== "visible") return true;
        if (st.clip === "rect(0px, 0px, 0px, 0px)" || (st.clipPath && st.clipPath.includes("inset(50%)"))) return true;
      }
    }
    return false;
  };
  const selector = el => {
    if (!el || el === document.documentElement) return "html";
    if (el.id) return "#" + CSS.escape(el.id);
    const parts = [];
    for (let cur = el; cur && cur !== document.documentElement; cur = cur.parentElement) {
      if (!cur.parentElement) break;
      const idx = Array.from(cur.parentElement.children).indexOf(cur) + 1;
      parts.unshift(cur.localName + ":nth-child(" + idx + ")");
    }
    return "html > " + parts.join(" > ");
  };

  const missingThemeTokens = [];
  if (Array.isArray(config.expectedTokens)) {
    const rootStyle = styleOf(document.documentElement);
    for (const token of config.expectedTokens) {
      if (!rootStyle.getPropertyValue("--" + token).trim()) missingThemeTokens.push(token);
    }
  }

  const themeChecks = {
    missingLandmarks: [],
    gapResults: [],
    forbiddenMatches: [],
    missingRequired: [],
  };
  const inv = config.invariants;
  if (inv) {
    const gaps = innerWidth >= 900 ? (inv.desktopGaps || []) : (inv.narrowGaps || []);
    for (const g of gaps) {
      let fromEl = null;
      let toEl = null;
      try { fromEl = Array.from(document.querySelectorAll(g.from)).find(el => visible(el) && !isSR(el)) || null; } catch {}
      try { toEl = Array.from(document.querySelectorAll(g.to)).find(el => visible(el) && !isSR(el)) || null; } catch {}
      if (!fromEl || !toEl) {
        themeChecks.missingLandmarks.push({ from: g.from, to: g.to, missing: !fromEl ? g.from : g.to });
        continue;
      }
      const fb = fromEl.getBoundingClientRect();
      const tb = toEl.getBoundingClientRect();
      const axis = g.axis === "horizontal" ? "horizontal" : "vertical";
      const measured = axis === "horizontal" ? tb.left - fb.right : tb.top - fb.bottom;
      themeChecks.gapResults.push({
        from: g.from,
        to: g.to,
        axis,
        measured: Number(measured.toFixed(2)),
        minPx: g.minPx,
        maxPx: typeof g.maxPx === "number" ? g.maxPx : null,
      });
    }
    for (const sel of inv.forbiddenSelectors || []) {
      try {
        const hit = Array.from(document.querySelectorAll(sel)).find(el => visible(el) && !isSR(el));
        if (hit) themeChecks.forbiddenMatches.push({ rule: sel, selector: selector(hit) });
      } catch {}
    }
    for (const sel of inv.requiredSelectors || []) {
      try {
        const hit = Array.from(document.querySelectorAll(sel)).find(el => visible(el) && !isSR(el));
        if (!hit) themeChecks.missingRequired.push(sel);
      } catch {
        themeChecks.missingRequired.push(sel);
      }
    }
  }

  let supportsDarkMedia = /\bdark\b/i.test(document.querySelector('meta[name="color-scheme" i]')?.content || "");
  if (!supportsDarkMedia) {
    for (const sheet of Array.from(document.styleSheets || [])) {
      try {
        const visit = rules => {
          for (const rule of Array.from(rules || [])) {
            if (rule.type === CSSRule.MEDIA_RULE && /prefers-color-scheme\s*:\s*dark/i.test(rule.conditionText || "")) {
              supportsDarkMedia = true;
              return;
            }
            if (rule.cssRules) visit(rule.cssRules);
          }
        };
        visit(sheet.cssRules);
      } catch {}
      if (supportsDarkMedia) break;
    }
  }

  return { missingThemeTokens, themeChecks, supportsDarkMedia };
})
