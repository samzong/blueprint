# Kind: slides

Use this contract for 16:9 stage presentations, conference talks, speaker decks, and any request that explicitly names Reveal.js.
Reveal.js owns presentation state on a `1920x1080` stage.
The compiler owns the document wrapper, runtime, optional deck chrome, multi-locale switching, validation, and portable output.

## Source

```text
<project>/
  src/
    slides.json
    slides.html             # default single-language source
    locales/                # optional locale sources named by slides.json
      en.html
      zh-CN.html
    style.css               # optional custom presentation styles
    assets/                 # optional local images and logos
```

`slides.json` requires `title`.
`lang` is optional and defaults to `en`.
`theme` is optional. Omit it to author custom aesthetics in `src/style.css` over the thin `:where(...)` `--bp-*` baseline, or apply a saved Theme with CLI `--theme <id>`. If `slides.json` sets `"theme"`, it must name a valid saved Theme in `./.blueprint/themes/<id>/` (project scope) or the active user Themes directory (`blueprint theme dir`, default `~/.config/blueprint/themes/<id>/`). Unknown theme names fail compilation.

```json
{
  "title": "Presentation title",
  "lang": "zh-CN"
}
```

### Optional brand and languages

Add `brand` only when real organization, product, partner, or event assets are available.
Brand logos must be local images under `src/`, and the compiler inlines them.
Omit `brand` to omit the persistent header.

Add `locales` only for a real multilingual deck.
Every locale needs a language tag `lang`, `label`, and `source` path under `src/`.
Locale titles are optional and fall back to the top-level `title`.
The default `lang` must be present, and every locale source must keep the same horizontal and vertical slide topology.
The compiler embeds inactive locales in `<template data-slides-lang>` elements inside one `index.html` and omits the switcher when only one locale is configured.

```json
{
  "title": "Enterprise Agent",
  "lang": "zh-CN",
  "brand": {
    "label": "Governance × Operations",
    "logos": [
      { "src": "assets/logo.svg", "alt": "Organization" }
    ]
  },
  "locales": [
    { "lang": "zh-CN", "label": "ZH", "source": "locales/zh-CN.html", "title": "Enterprise Agent" },
    { "lang": "en", "label": "EN", "source": "locales/en.html", "title": "Enterprise Agent" }
  ]
}
```

Write each language for its audience instead of translating line by line.
Keep the same claims, evidence, slide order, and terminology across locale sources.

## Semantic slides

Every locale source contains only top-level `<section>` elements.
Do not include `.reveal`, `.slides`, deck chrome, language controls, scripts, navigation, or runtime.

Use flat top-level sections by default.
A top-level section can contain only nested `<section>` direct children when a vertical chapter is needed:

```html
<section>
  <h1>Slide thesis</h1>
  <p>Focused visual evidence.</p>
  <aside class="notes">Speaker notes.</aside>
</section>

<section>
  <section>Vertical slide one</section>
  <section>Vertical slide two</section>
</section>
```

Use `.fragment` only when staged disclosure improves the explanation.
Put speaker notes in `<aside class="notes">`.
The bundled Reveal Notes plugin exposes notes with `S`, `F` toggles fullscreen, `Esc` opens overview, and `?` shows shortcut help.

Local JPEG, PNG, SVG, WebP, GIF, and AVIF images referenced by `<img>`, `poster`, SVG `<image>`, or `data-background-image` are inlined during compilation.
Keep them under `src/`.
External URLs in CSS, `@import`, `file://` URLs, `</style` tags, and Reveal `data-src`, `data-notes`, or `data-preview-*` attributes are rejected.
Do not use Reveal's `data-background` shortcut; use `data-background-color`, `data-background-gradient`, or `data-background-image`.

## Styling

The compiler loads Reveal reset, layout styles, and the `:where(...)` `--bp-*` baseline inside `@layer blueprint-runtime`, then compiles any active Theme Kit (`theme.json` palettes, `assets/theme.css` with relative Theme assets inlined as data URIs, and optional `assets/theme.js`) in `@layer theme` before unlayered `src/style.css`.
Author unrestricted custom typography, grids, dark slides, and visual layouts in `src/style.css` without `!important`, or apply a user Theme with `--theme <id>`.

## Content rules

- Outline the narrative before writing markup.
- Give every slide one repeatable claim and one visual job.
- Let the talk length and narrative determine the slide count; split a slide before its content crowds the viewport. `blueprint build` enforces a static capacity budget of 1600 visible characters, 8 top-level list items, and 3 list nesting levels per leaf `<section>` unless `data-density="allow"` is set. `blueprint check <project> --rendered --json` verifies real `1920x1080` stage fit across every slide, final fragment state, and configured locale, and `data-density="allow"` does not exempt rendered stage overflow.
- Keep body copy readable from a room and move supporting detail into speaker notes.
- Prefer diagrams, comparisons, metrics, product evidence, and real visual assets over bullet walls.
- Put volatile claims, release facts, security claims, and quantitative evidence in compact source notes and keep caveats in speaker notes.
- Write complete speaker notes for timed or externally presented decks.
- Make sure that every dated or volatile claim matches current sources before presenting it as current.

## Initialize and build

```bash
blueprint init --slides <project> [--theme <id> | --no-theme]
blueprint build <project>
blueprint check <project> --rendered --json
blueprint preview <project> --open
```

`blueprint build` compiles default `index.html` builds with `<link rel="alternate" type="text/markdown">` discovery links plus `llms.txt` (deck outline) and `llms-full.txt` (all slide content and speaker notes).
`blueprint build` refuses to overwrite any existing `index.html` without an intact `blueprint:stamp` for `slides`, or any existing `llms.txt` / `llms-full.txt` whose hash is missing from or differs from `blueprint:outputs`.
Preview only the generated root `index.html`.
Test arrow navigation, `F` fullscreen toggling, overview, fragments, speaker view, every configured language, brand contrast on dark slides, images, and `?print-pdf` before delivery.
