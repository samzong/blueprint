(() => {
  const zhLocale = window.__BP_ZH_LOCALE__ || null;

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
