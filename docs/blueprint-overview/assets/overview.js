(() => {
  const zhLocale = window.__BP_ZH_LOCALE__ || null;

  const enArchLLMs = [
    "# Blueprint Product Architecture",
    "",
    "> Blueprint SVG diagram (`viewBox: 0 0 1360 820`)",
    "> Product overview showing how you, your coding agent, bundled authoring guidance, and the blueprint command-line tool turn prompts or local files into checked static sites, slide decks, searchable Markdown docs, and exported PNG diagrams.",
    "",
    "## Labels",
    "",
    "- **band-1-actors**: You (Terminal or Browser) · Open any existing file with bp <path> · Click Annotate to mark preview edits · AI Coding Agent · Writes HTML, Markdown, or SVG files · Runs bp checks, previews, and exports · Bundled Skill & Theme Kits · Built-in authoring and visual QA guides · Reusable .bptheme visual packages",
    "- **band-2-core-binary**: blueprint / bp Command-Line Tool · 1. Projects & Loose Files · Two Easy Entry Paths · Managed folders or existing files · Interactive or Scripted · Terminal browser or --json output · Core Commands · init · check · preview · export · deploy · 2. Formats & AI Text View · Pages & 16:9 Stage Decks · Direct HTML; speaker view and PDF · Searchable Markdown Docs · Heading search and flow diagrams · Built-In llms.txt · Plain text summary for AI tools · 3. Layout & Quality Checks · Adaptive Screen Checks · Desktop, mobile, and slide layouts · Readability & Links · Contrast, color-blind, broken links · Diagram Guard & PNG · Overlap check and offline PNG export · 4. Preview & Publishing · Live Reload & Notes · Click annotations never alter files · Private File Isolation · Loose previews hide sibling files · One-Command Publish · Direct edge link with optional lock · 5. Local Safety & Project Discovery · Folder Guard · Refuses broad home or download folders · Conflict-Safe Sync · Stops before overwriting local edits · Local Passwords · Saved on disk, never in project files",
    "- **band-3-inputs-outputs**: Local Inputs · Managed folders with pages and theme files · Existing .html files, Markdown folders, or .svg · Local Outputs · Live local preview with click-to-copy notes · High-res PNG images and llms.txt text files · Published Links (Cloudflare Workers) · Shareable *.workers.dev site and llms.txt · Optional --protect password and --rm removal",
    "- **footer-principles**: Design Freedom · No locked templates or forced styles · Single Binary · No extra runtime setup required · Portable Output · Plain files open and host anywhere",
    "- **connectors**: Goal · Guides · bp commands · Run checks · Write local files · Safe local read · Preview & export · Publish online",
    "- BLUEPRINT · PRODUCT ARCHITECTURE",
    "- Four layers: actors, local CLI, files, and publishing",
    "- Top to bottom: collaborators, local blueprint CLI, workspace files, and Cloudflare Workers"
  ].join("\n") + "\n";

  const enCopy = {};
  document.querySelectorAll("[data-copy]").forEach((el) => {
    const key = el.dataset.copy;
    if (key && !(key in enCopy)) enCopy[key] = el.textContent;
  });

  const enRailTitles = {};
  document.querySelectorAll("[data-rail-key]").forEach((el) => {
    const key = el.dataset.railKey;
    if (key) enRailTitles[key] = el.getAttribute("data-rail-title") || "";
  });

  const enLabels = {};
  document.querySelectorAll("[data-label]").forEach((el) => {
    const key = el.dataset.label;
    if (key && !(key in enLabels)) enLabels[key] = el.getAttribute("aria-label") || "";
  });

  const descMeta = document.querySelector('meta[name="description"]');
  const archImg = document.getElementById("arch-diagram-img");
  const archLink = document.getElementById("arch-diagram-link");

  const enMeta = {
    title: document.title,
    description: descMeta ? descMeta.getAttribute("content") || "" : "",
    archImgSrc: archImg ? archImg.getAttribute("src") || "" : "",
    archImgAlt: archImg ? archImg.getAttribute("alt") || "" : "",
    archLinkHref: archLink ? archLink.getAttribute("href") || "" : ""
  };

  let currentLang = zhLocale ? "zh-CN" : "en";

  const syncLangControls = () => {
    const isZh = currentLang === "zh-CN" && Boolean(zhLocale);
    const nextCode = isZh ? "EN" : "ZH";
    const nextTip = isZh ? "Switch to English" : (zhLocale && zhLocale.ui.switchToZh) || "Switch to Chinese";

    const railBtn = document.querySelector(".deck-rail-lang");
    if (railBtn) {
      railBtn.setAttribute("aria-label", nextTip);
      const tip = railBtn.querySelector(".deck-rail-tip");
      const code = railBtn.querySelector(".deck-rail-lang-code");
      if (tip) tip.textContent = nextTip;
      if (code) code.textContent = nextCode;
    }

    const mobBtn = document.querySelector(".mobile-deck-lang");
    if (mobBtn) {
      mobBtn.setAttribute("aria-label", nextTip);
      mobBtn.textContent = nextCode;
    }
  };

  const applyLocale = (lang, updateUrl) => {
    const isZh = lang === "zh-CN" && Boolean(zhLocale);
    currentLang = isZh ? "zh-CN" : "en";
    document.documentElement.lang = currentLang;
    document.title = isZh ? zhLocale.meta.title : enMeta.title;
    if (descMeta) descMeta.setAttribute("content", isZh ? zhLocale.meta.description : enMeta.description);

    const copyMap = isZh ? zhLocale.copy : enCopy;
    document.querySelectorAll("[data-copy]").forEach((el) => {
      const val = copyMap[el.dataset.copy];
      if (typeof val === "string") el.textContent = val;
    });

    const labelMap = isZh ? zhLocale.labels : enLabels;
    document.querySelectorAll("[data-label]").forEach((el) => {
      const val = labelMap[el.dataset.label];
      if (typeof val === "string") el.setAttribute("aria-label", val);
    });

    const railMap = isZh ? zhLocale.railTitles : enRailTitles;
    const sections = [...document.querySelectorAll("main > .chapter[id]")];
    sections.forEach((sec) => {
      const key = sec.dataset.railKey;
      if (key && railMap[key]) sec.setAttribute("data-rail-title", railMap[key]);
    });

    if (archImg) {
      archImg.setAttribute("src", isZh ? zhLocale.meta.archImgSrc : enMeta.archImgSrc);
      archImg.setAttribute("alt", isZh ? zhLocale.meta.archImgAlt : enMeta.archImgAlt);
    }
    if (archLink) {
      archLink.setAttribute("href", isZh ? zhLocale.meta.archLinkHref : enMeta.archLinkHref);
    }

    const rail = document.querySelector(".deck-rail");
    if (rail) {
      rail.setAttribute("aria-label", isZh ? zhLocale.ui.railNav : "Chapter navigation");
      const ticks = [...rail.querySelectorAll(".deck-rail-tick")];
      ticks.forEach((tick, idx) => {
        const sec = sections[idx];
        const title = sec ? sec.getAttribute("data-rail-title") || "" : "";
        if (!title) return;
        tick.setAttribute("aria-label", title);
        const tip = tick.querySelector(".deck-rail-tip");
        if (tip) tip.textContent = title;
      });
      const fsBtn = rail.querySelector(".deck-rail-fs");
      if (fsBtn) {
        const active = fsBtn.getAttribute("aria-pressed") === "true";
        const fsLabel = isZh
          ? (active ? zhLocale.ui.fsExit : zhLocale.ui.fsEnter)
          : (active ? "Exit fullscreen" : "Fullscreen");
        fsBtn.setAttribute("aria-label", fsLabel);
        const fsTip = fsBtn.querySelector(".deck-rail-tip");
        if (fsTip) fsTip.textContent = fsLabel;
      }
    }

    const mobileNav = document.querySelector(".mobile-deck-nav");
    if (mobileNav) {
      mobileNav.setAttribute("aria-label", isZh ? zhLocale.ui.mobileNav : "Mobile chapter navigation");
      const activeIdx = Math.max(0, sections.findIndex((s) => s.getBoundingClientRect().top <= 48 && s.getBoundingClientRect().bottom > 48));
      const mTitle = mobileNav.querySelector(".mobile-deck-title");
      const mNext = mobileNav.querySelector(".mobile-deck-next");
      if (mTitle && sections[activeIdx]) {
        mTitle.textContent = sections[activeIdx].getAttribute("data-rail-title") || "";
      }
      if (mNext) {
        const isLast = activeIdx >= sections.length - 1;
        mNext.textContent = isZh
          ? (isLast ? zhLocale.ui.backToTop : zhLocale.ui.nextChapter)
          : (isLast ? "Back to top ↑" : "Next ↓");
      }
    }

    syncLangControls();

    if (updateUrl) {
      try {
        const url = new URL(window.location.href);
        url.searchParams.set("lang", currentLang);
        history.replaceState(null, "", url.toString());
      } catch {}
    }
  };

  const toggleLocale = () => {
    if (!zhLocale) return;
    applyLocale(currentLang === "zh-CN" ? "en" : "zh-CN", true);
  };

  const mountRailSwitcher = () => {
    if (!zhLocale) return;
    const rail = document.querySelector(".deck-rail");
    if (rail && !rail.querySelector(".deck-rail-lang")) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "deck-rail-lang";
      const tip = document.createElement("span");
      tip.className = "deck-rail-tip";
      const code = document.createElement("span");
      code.className = "deck-rail-lang-code";
      btn.append(tip, code);
      btn.addEventListener("click", toggleLocale);
      const fsBtn = rail.querySelector(".deck-rail-fs");
      if (fsBtn) rail.insertBefore(btn, fsBtn);
      else rail.prepend(btn);
    }

    const mobileNav = document.querySelector(".mobile-deck-nav");
    if (mobileNav && !mobileNav.querySelector(".mobile-deck-lang")) {
      const mobBtn = document.createElement("button");
      mobBtn.type = "button";
      mobBtn.className = "mobile-deck-lang";
      mobBtn.addEventListener("click", toggleLocale);
      const nextBtn = mobileNav.querySelector(".mobile-deck-next");
      if (nextBtn) mobileNav.insertBefore(mobBtn, nextBtn);
      else mobileNav.appendChild(mobBtn);
    }

    syncLangControls();
  };

  const bindArchActions = () => {
    const triggerSave = (blob, filename) => {
      const link = document.createElement("a");
      const url = URL.createObjectURL(blob);
      link.href = url;
      link.download = filename;
      document.body.appendChild(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    };

    const activeSvgInfo = () => {
      const isZh = currentLang === "zh-CN" && Boolean(zhLocale);
      return {
        src: isZh ? zhLocale.meta.archImgSrc : enMeta.archImgSrc,
        svgName: isZh ? "blueprint-architecture.zh-CN.svg" : "blueprint-architecture.svg",
        pngName: isZh ? "blueprint-architecture.zh-CN.png" : "blueprint-architecture.png",
        llms: isZh ? zhLocale.archLLMs : enArchLLMs
      };
    };

    const copyBtn = document.querySelector('[data-arch-action="copy"]');
    if (copyBtn) {
      let resetTimer = 0;
      copyBtn.addEventListener("click", async () => {
        const { llms } = activeSvgInfo();
        let ok = false;
        if (navigator.clipboard && navigator.clipboard.writeText) {
          try {
            await navigator.clipboard.writeText(llms);
            ok = true;
          } catch {}
        }
        if (!ok) {
          const ta = document.createElement("textarea");
          ta.value = llms;
          ta.setAttribute("readonly", "");
          ta.style.cssText = "position:fixed;left:-9999px;top:0;opacity:0";
          document.body.appendChild(ta);
          ta.focus({ preventScroll: true });
          ta.select();
          try {
            ok = document.execCommand("copy");
          } catch {}
          ta.remove();
        }
        const label = copyBtn.querySelector(".diagram-action-label");
        if (label) label.textContent = ok ? "Copied!" : "Copy failed";
        if (ok) copyBtn.dataset.state = "copied";
        clearTimeout(resetTimer);
        resetTimer = setTimeout(() => {
          if (label) label.textContent = "Copy for AI";
          delete copyBtn.dataset.state;
        }, 1500);
      });
    }

    const svgBtn = document.querySelector('[data-arch-action="svg"]');
    if (svgBtn) {
      svgBtn.addEventListener("click", async () => {
        const { src, svgName } = activeSvgInfo();
        try {
          const res = await fetch(src);
          const text = await res.text();
          triggerSave(new Blob([text], { type: "image/svg+xml;charset=utf-8" }), svgName);
        } catch {}
      });
    }

    const pngBtn = document.querySelector('[data-arch-action="png"]');
    if (pngBtn) {
      pngBtn.addEventListener("click", async () => {
        const { src, pngName } = activeSvgInfo();
        try {
          const res = await fetch(src);
          const text = await res.text();
          const url = URL.createObjectURL(new Blob([text], { type: "image/svg+xml;charset=utf-8" }));
          const img = new Image();
          img.onload = () => {
            const canvas = document.createElement("canvas");
            canvas.width = 2720;
            canvas.height = 1640;
            const ctx = canvas.getContext("2d");
            ctx.fillStyle = "#ffffff";
            ctx.fillRect(0, 0, canvas.width, canvas.height);
            ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
            URL.revokeObjectURL(url);
            canvas.toBlob((blob) => {
              if (blob) triggerSave(blob, pngName);
            }, "image/png");
          };
          img.onerror = () => URL.revokeObjectURL(url);
          img.src = url;
        } catch {}
      });
    }
  };

  bindArchActions();

  const params = new URLSearchParams(window.location.search);
  const requested = (params.get("lang") || "").toLowerCase();
  const initialLang = requested === "en" ? "en" : "zh-CN";
  applyLocale(initialLang, false);

  const scheduleMount = () => {
    setTimeout(mountRailSwitcher, 0);
  };
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", scheduleMount, { once: true });
  } else {
    scheduleMount();
  }
})();
