# Preset: briefing

Use this contract for internal explanations, alignment, responsibility boundaries, process clarification, research summaries, observations, and training.
The CLI owns the slide shell, `--bp-*` baseline tokens, `deck.js` navigation, responsive behavior, validation, and live preview.

## Source

```text
<project>/
  src/
    briefing.json
    slides.html
    style.css          # optional custom styles
    assets/            # optional local images
```

`briefing.json` requires `title`.
Optional fields are `lang` (defaults to `en`), `theme`, and `slideNumbers` (defaults to `true`).

```json
{
  "title": "Document title",
  "lang": "en"
}
```

## Semantic slides

`slides.html` contains top-level `<section>` elements:

```html
<section id="stable-topic" data-rail-title="Short title">
  <h1>Section title</h1>
  <p>Focused content.</p>
</section>
```

Author as many top-level `<section>` slides as the topic requires, using clean semantic HTML inside each section.
The compiler adds the `.slide` class when absent, assigns positional IDs such as `slide-01` when `id` is omitted, and appends `.slide-num` page numbers unless `slideNumbers` is `false` or the section sets `data-slide-number="false"`.
Omit `data-rail-title` unless the navigation rail label must differ from the heading.
Generated briefings track the active slide in the URL hash and open directly to a valid slide hash.

Split a slide before its content crowds the viewport.
`blueprint check` enforces a conservative static capacity budget of 1600 visible characters, 8 top-level list items, and 3 list nesting levels per leaf `<section>` unless `data-density="allow"` is set.

## Styling

The compiler loads runtime CSS inside `@layer blueprint-runtime` and `:where(...)` selectors using `--bp-*` tokens before `src/style.css`.
Author custom layouts, grids, cards, typography, and color palettes in `src/style.css` without `!important`, or apply a reusable user Theme with `--theme <id>`.
CSS must stay self-contained: external `url(...)` links, `@import`, `file://` URLs, and `</style` tags are rejected.

## Content rules

- Outline before writing markup and choose layouts that fit each slide.
- Give every slide one repeatable claim and one visual job: responsibility, process, evidence, risk, or decision.
- Write claim-first headings instead of generic chapter labels.
- Alternate dense matrix, process, or evidence pages with lighter statements or dividers when the narrative allows it.
- Architecture and process visuals must express real ownership, data flow, or sequence.
- Put compact sources in `.source-note` when they support visible, volatile, or quantitative claims.
- Write complete statements, not Lorem Ipsum or TODO shells.
- Use at most one `.highlight` per slide.
- Use `.mono` for numbers, dates, versions, and codes.
- Use intentional line breaks for Chinese display headings.
- Keep wide tables usable on narrow screens.
- Keep local JPEG, PNG, SVG, WebP, GIF, and AVIF images under `src/`. The compiler inlines them from `<img>`, SVG `<image>`, and video `poster` attributes.
- Do not use local CSS URLs, `@import`, `srcset`, iframes, or local video sources.
- Do not add CTA, contact, or approval-request pages unless explicitly requested.

## Build

```bash
blueprint create briefing <project> [--theme <id> | --no-theme]
blueprint check <project>/index.html
blueprint preview <project>/index.html --open
```

Preview only the generated root `index.html`.
