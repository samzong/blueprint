import { escapeHtml } from "./shared.ts";

export type SlidesBrand = {
  label?: string;
  logos: Array<{ alt: string; src: string }>;
};

export type SlidesLocale = {
  label: string;
  lang: string;
  source: string;
  title: string;
};

export type SlidesDocumentInput = {
  sourceHash: string;
  brand: SlidesBrand | undefined;
  customCss: string;
  lang: string;
  locales: Array<SlidesLocale & { html: string }>;
  notesRuntime: string;
  resetCss: string;
  revealCss: string;
  revealRuntime: string;
  theme: string;
  themeCss: string;
};

function renderSlidesChrome(brand: SlidesBrand | undefined, locales: SlidesLocale[], defaultLang: string): string {
  const brandMarkup = brand
    ? `<div class="deck-brand" aria-label="${escapeHtml(
        [...brand.logos.map((logo) => logo.alt), brand.label].filter(Boolean).join(", "),
      )}">
      ${
        brand.logos.length > 0
          ? `<div class="deck-brand-logos">${brand.logos
              .map((logo) => `<img src="${escapeHtml(logo.src)}" alt="${escapeHtml(logo.alt)}">`)
              .join("")}</div>`
          : ""
      }
      ${brand.label ? `<span class="deck-brand-label">${escapeHtml(brand.label)}</span>` : ""}
    </div>`
    : "";
  const localeMarkup =
    locales.length > 1
      ? `<nav class="slides-locales" aria-label="Presentation language">${locales
          .map(
            (locale) =>
              `<button type="button" lang="${escapeHtml(locale.lang)}" data-slides-lang-link="${escapeHtml(locale.lang)}"${
                locale.lang === defaultLang ? ' class="active" aria-pressed="true"' : ' aria-pressed="false"'
              }>${escapeHtml(locale.label)}</button>`,
          )
          .join('<span aria-hidden="true">/</span>')}</nav>`
      : "";
  if (!brandMarkup && !localeMarkup) return "";
  return `<header class="slides-chrome">${brandMarkup}${localeMarkup}</header>`;
}

function scriptJson(value: unknown): string {
  return JSON.stringify(value).replaceAll("<", "\\u003c");
}

export function renderSlidesDocument(input: SlidesDocumentInput): string {
  const primary = input.locales.find((locale) => locale.lang === input.lang)!;
  const localeTemplates = input.locales
    .filter((locale) => locale.lang !== input.lang)
    .map(
      (locale) =>
        `<template data-slides-lang="${escapeHtml(locale.lang)}">\n${locale.html.trim()}\n</template>`,
    )
    .join("\n");
  const chrome = renderSlidesChrome(input.brand, input.locales, input.lang);
  const localeMetadata = input.locales.map(({ lang, title }) => ({ lang, title }));

  return `<!DOCTYPE html>
<html data-blueprint-source-sha256="${input.sourceHash}" lang="${escapeHtml(input.lang)}" data-blueprint-preset="slides" data-blueprint-theme="${escapeHtml(input.theme)}">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>${escapeHtml(primary.title)}</title>
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700;800&amp;family=JetBrains+Mono:wght@400;500;600;700&amp;family=Noto+Sans+SC:wght@400;500;600;700;800&amp;display=swap" rel="stylesheet">
<style>
${input.resetCss.trim()}
${input.revealCss.trim()}
${input.themeCss.trim()}
${input.customCss.trim()}
</style>
</head>
<body>
${chrome}
<div class="reveal">
  <div class="slides">
${primary.html.trim()}
  </div>
  <div class="slides-shortcuts" aria-label="Keyboard shortcuts">
    <span><kbd>F</kbd> Fullscreen</span>
    <span><kbd>S</kbd> Notes</span>
    <span><kbd>?</kbd> Help</span>
  </div>
</div>
${localeTemplates}
<script>
${input.revealRuntime.trim()}
${input.notesRuntime.trim()}
const blueprintSlideLocales = ${scriptJson(localeMetadata)};
const blueprintRequestedLanguage = new URL(window.location.href).searchParams.get("lang");
const blueprintActiveLocale =
  blueprintSlideLocales.find((locale) => locale.lang === blueprintRequestedLanguage) ||
  blueprintSlideLocales.find((locale) => locale.lang === ${scriptJson(input.lang)});
if (blueprintActiveLocale.lang !== ${scriptJson(input.lang)}) {
  const template = [...document.querySelectorAll("template[data-slides-lang]")].find(
    (candidate) => candidate.dataset.slidesLang === blueprintActiveLocale.lang,
  );
  if (template) document.querySelector(".reveal .slides").replaceChildren(template.content.cloneNode(true));
}
document.documentElement.lang = blueprintActiveLocale.lang;
document.title = blueprintActiveLocale.title;
document.body.dataset.slidesLang = blueprintActiveLocale.lang;
for (const link of document.querySelectorAll("[data-slides-lang-link]")) {
  const active = link.dataset.slidesLangLink === blueprintActiveLocale.lang;
  link.classList.toggle("active", active);
  link.setAttribute("aria-pressed", String(active));
  link.addEventListener("click", (event) => {
    event.preventDefault();
    const url = new URL(window.location.href);
    url.searchParams.set("lang", link.dataset.slidesLangLink);
    window.location.assign(url);
  });
}
function toggleFullscreen() {
  const activeElement =
    document.fullscreenElement ||
    document.webkitFullscreenElement ||
    document.webkitCurrentFullScreenElement ||
    document.mozFullScreenElement ||
    document.msFullscreenElement;
  const owner = activeElement ? document : document.documentElement;
  const method = activeElement
    ? document.exitFullscreen ||
      document.webkitExitFullscreen ||
      document.webkitCancelFullScreen ||
      document.mozCancelFullScreen ||
      document.msExitFullscreen
    : document.documentElement.requestFullscreen ||
      document.documentElement.webkitRequestFullscreen ||
      document.documentElement.webkitRequestFullScreen ||
      document.documentElement.mozRequestFullScreen ||
      document.documentElement.msRequestFullscreen;
  if (method) Promise.resolve(method.call(owner)).catch(() => {});
}

Reveal.initialize({
  width: 1920,
  height: 1080,
  margin: 0.015,
  minScale: 0.2,
  maxScale: 2,
  controls: true,
  controlsTutorial: false,
  progress: true,
  slideNumber: "c/t",
  hash: true,
  history: true,
  keyboard: {
    70: toggleFullscreen
  },
  overview: true,
  center: false,
  touch: true,
  transition: "fade",
  backgroundTransition: "fade",
  navigationMode: "default",
  plugins: [RevealNotes]
}).then(() => {
  Reveal.registerKeyboardShortcut("F", "Enter / exit fullscreen");
});
</script>
</body>
</html>
`;
}
