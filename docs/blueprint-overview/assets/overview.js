(() => {
  const STORAGE_KEY = "blueprint-overview-lang";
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
    archLinkHref: archLink ? archLink.getAttribute("href") || "" : "",
  };

  const normalizeLang = (raw) => {
    if (!raw) return null;
    const value = String(raw).trim().toLowerCase();
    if (value.startsWith("zh")) return "zh-CN";
    if (value.startsWith("en")) return "en";
    return null;
  };

  const detectInitialLang = () => {
    if (!zhLocale) return "en";
    const params = new URLSearchParams(window.location.search);
    const fromQuery = normalizeLang(params.get("lang"));
    if (fromQuery) return fromQuery;

    try {
      const fromStorage = normalizeLang(window.localStorage.getItem(STORAGE_KEY));
      if (fromStorage) return fromStorage;
    } catch {}

    const browserLangs =
      Array.isArray(navigator.languages) && navigator.languages.length
        ? navigator.languages
        : [navigator.language || ""];
    for (const candidate of browserLangs) {
      const matched = normalizeLang(candidate);
      if (matched) return matched;
    }
    return "en";
  };

  let currentLang = "en";

  const applyLocale = (lang, persistChoice) => {
    const isZh = lang === "zh-CN" && Boolean(zhLocale);
    currentLang = isZh ? "zh-CN" : "en";
    const root = document.documentElement;

    document.title = isZh ? zhLocale.meta.title : enMeta.title;
    if (descMeta) {
      descMeta.setAttribute("content", isZh ? zhLocale.meta.description : enMeta.description);
    }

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
    document.querySelectorAll("main > .chapter[id]").forEach((sec) => {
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

    root.lang = currentLang;
    if (zhLocale) {
      root.dataset.deckLangCode = isZh ? "EN" : "ZH";
      root.dataset.deckLangLabel = isZh
        ? "Switch to English"
        : (zhLocale.ui && zhLocale.ui.switchToZh) || "Switch to Chinese";
    } else {
      delete root.dataset.deckLangCode;
      delete root.dataset.deckLangLabel;
    }

    if (isZh && zhLocale.deckLabels) {
      root.dataset.deckLabels = JSON.stringify(zhLocale.deckLabels);
    } else {
      delete root.dataset.deckLabels;
    }

    document.dispatchEvent(new CustomEvent("blueprint:deck-refresh", { bubbles: true }));

    if (persistChoice) {
      try {
        window.localStorage.setItem(STORAGE_KEY, currentLang);
      } catch {}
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

  document.addEventListener("blueprint:lang-toggle", toggleLocale);

  currentLang = detectInitialLang();
  applyLocale(currentLang, false);
})();
