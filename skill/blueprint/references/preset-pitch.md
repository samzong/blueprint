# Preset: pitch

Use this contract for investor narratives, product introductions, launches, and compact public stories.
The CLI owns the shell, `--bp-*` baseline tokens, `deck.js` navigation, responsive behavior, validation, and live preview.

## Source

```text
<project>/
  src/
    brand.svg         # optional local brand logo
    pitch.json
    sections.html
    style.css         # optional custom styles
```

`pitch.json` requires `title`.
Optional fields are `theme`, `brand`, `brandLogo`, `brandTagline`, `brandUrl`, `date`, `footer`, `lang`, and `slideNumbers`.
`lang` defaults to `en`.
`brandLogo` must point to a JPEG, PNG, SVG, or WebP file inside `src/`, and the compiler inlines it into the portable output.

```json
{
  "title": "Document title",
  "brand": "Brand",
  "brandLogo": "brand.svg",
  "brandTagline": "Short product category",
  "brandUrl": "https://example.com",
  "date": "YYYY-MM-DD",
  "footer": "Copyright or repository line",
  "lang": "en"
}
```

## Semantic sections

`sections.html` contains section markup and optional inline SVG diagrams without document chrome, external scripts, navigation, or footer.
Author as many `<section>` elements as the story needs with any structure or IDs that fit the narrative.
When a `<section>` omits `id`, the compiler assigns `section-01`, `section-02`, and so on.
Duplicate section IDs fail validation.

Split a section before its heading, prose, and repeated items exceed one desktop viewport.
`blueprint check` enforces a conservative static capacity budget of 1600 visible characters, 8 top-level list items, and 3 list nesting levels per leaf `<section>` unless `data-density="allow"` is set.
This budget is a density heuristic, not rendered-layout proof.

## Styling

The compiler wraps runtime styles inside `@layer blueprint-runtime` and `:where(...)` selectors using `--bp-*` custom properties before loading `src/style.css`.
Author custom layouts, typography, color palettes, and component styles directly in `src/style.css` without `!important`, or apply a reusable user Theme with `--theme <id>`.
CSS must stay self-contained: external `url(...)` links, `@import`, `file://` URLs, and `</style` tags are rejected.

## Content rules

- Lead each section with one repeatable claim, then evidence.
- Challenge outdated defaults, not the audience.
- For legacy or time-sensitive rebuilds, classify claims as current fact, dated fact, target, or hypothesis before writing.
- Keep unsupported or superseded numbers in a claim ledger or archive instead of presenting them as current facts.
- Use at most one `.highlight` per section.
- Use `.mono` for numbers, versions, and timestamps.
- Break Chinese display headings intentionally.
- Prefer inline SVG or local images under `src/` for portable assets.
- Keep mobile layouts readable and interactive controls at least 44px tall.

## Build

```bash
blueprint create pitch <project> [--theme <id> | --no-theme]
blueprint check <project>/index.html
blueprint preview <project>/index.html --open
```

Preview only the generated root `index.html`.
