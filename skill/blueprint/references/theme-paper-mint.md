# Theme: paper-mint

Use this theme for Reveal.js slides that need a calm, editorial, paper-first visual language: warm paper canvas, borderless tonal card surfaces, mint marker-pen highlights, room-legible CJK and Latin typography, and clean deep-green inverse chapter breaks.

Choose `paper-mint` for campus talks, developer workshops, AI sharing decks, and editorial narratives where long-distance room legibility and calm daylight reading matter more than dense technical chrome. Choose `dify-x` when the deck needs cobalt technical grids, glass panels, and enterprise architecture visual language.

This theme supplies screened CSS custom properties, Reveal chrome styling, and low-specificity starter primitives. Treat the recipes below as adaptable starting templates, not a closed class allowlist.

## Visual invariants

- Warm paper canvas `#f7f8f5` with no background grid and no radial glow.
- Borderless, shadowless tonal surfaces stepped gently from neutral stone (`#eaecea`) through pale sage (`#e8edea`, `#e5eee8`) to mint wash (`#dff1e6`).
- Mint marker-pen highlight (`<mark>`, `.marker`, or `.highlight`) for key phrases instead of heavy color blocks.
- Closed 6-step room-legible type scale on the 1920x1080 canvas: `104px` cover title, `56px` H1, `41px` H2, `30px` H3 and lede, `25px` body (`line-height: 1.75`), and a `24px` floor for eyebrows, pills, labels, and source notes.
- Predictable page rhythm: dot-eyebrow `.slide-header` band at the top (`~205px` including top padding) over an open `~746px` body region.
- Uncropped product and document evidence inside `.image-stage.contain` (`object-fit: contain` on a clean white frame).
- Deep forest-green (`#0b3a29`) inverse slides via `<section class="dark">` for deliberate chapter breaks or thesis statements only.

## Token reference

Bind custom CSS layouts and inline `<svg>` diagrams to these CSS custom properties so slides stay cohesive in both light mode and `<section class="dark">`:

| Token | Light default | Inside `section.dark` | Role |
|---|---|---|---|
| `--paper` | `#f7f8f5` | `#0b3a29` | Slide canvas |
| `--surface` | `#eaecea` | `rgba(255, 255, 255, 0.08)` | Primary borderless card surface |
| `--surface-alt` | `#e8edea` | `rgba(255, 255, 255, 0.11)` | Secondary tonal step |
| `--surface-tint` | `#e5eee8` | `rgba(191, 242, 210, 0.1)` | Tertiary tonal step |
| `--surface-mint` | `#dff1e6` | `rgba(191, 242, 210, 0.16)` | Mint accent surface and takeaway strip |
| `--surface-elevated` | `#ffffff` | `rgba(255, 255, 255, 0.14)` | Uncropped screenshot frame |
| `--ink` | `#141c18` | `#ffffff` | Primary headings and strong text |
| `--ink-deep` | `#0b3a29` | `#bff2d2` | Cover display title and pill text |
| `--body` | `#3b463f` | `#d6efe2` | Body paragraphs and list items |
| `--body-soft` | `#4a544e` | `#d6efe2` | Lede copy and secondary descriptions |
| `--muted` | `#55615a` | `#7fb49a` | Source notes, captions, and metadata |
| `--accent-text` | `#17754a` | `#bff2d2` | Links and ledger indices (text contrast) |
| `--eyebrow` | `#3c6b52` | `#bff2d2` | Eyebrow text |
| `--accent-mark` | `#238b59` | `#bff2d2` | Eyebrow dots, flow arrows, statement rules, Reveal controls |
| `--marker` | `#bff2d2` | `rgba(191, 242, 210, 0.24)` | Marker-pen highlight band |
| `--line` | `#d9e1dc` | `rgba(214, 239, 226, 0.24)` | Ledger hairlines and subtle dividers |
| `--positive` / `--caution` / `--danger` | `#17754a` / `#8a5200` / `#b4232c` | `#7fe0ac` / `#f5c46b` / `#ff9ca3` | Semantic status text |

## Optional deck chrome

When `slides.json` configures `brand` or multiple `locales`, the compiler renders `.slides-chrome`, `.deck-brand`, `.deck-brand-logos`, `.deck-brand-label`, and `.slides-locales`. Do not author them inside slide sources.

The theme adapts chrome colors, Reveal controls, progress bar, slide number, and keyboard shortcut hints automatically when a `<section class="dark">` slide is active, and softens chrome on `<section class="credits">`.

## Composition recipes

Copy and adapt these starter recipes to fit the narrative. Modify grid proportions, add bespoke elements, or combine recipes freely when the story benefits.

### 1. Cover with speaker pill and visual slot

```html
<section>
  <div class="cover-layout">
    <div class="cover-copy">
      <div class="eyebrow">Engineering Talk</div>
      <h1>Design systems that guide agents</h1>
      <p class="lede">Keep deterministic runtime thin and move visual intent into clear, adaptable specs.</p>
      <div class="cover-pill">Speaker Name · Event · Date</div>
    </div>
    <div class="cover-visual">
      <svg viewBox="0 0 420 420" width="420" height="420" aria-label="Abstract layered paper diagram">
        <rect x="28" y="36" width="320" height="220" rx="22" fill="var(--surface)" />
        <rect x="72" y="108" width="320" height="220" rx="22" fill="var(--surface-mint)" />
        <circle cx="120" cy="158" r="14" fill="var(--accent-mark)" />
      </svg>
    </div>
  </div>
</section>
```

### 2. Standard dot-eyebrow header

```html
<section>
  <div class="slide-shell">
    <div class="slide-header">
      <div class="eyebrow">Section 01 · Problem</div>
      <h2>Why rigid CSS allowlists hold back model-authored decks</h2>
    </div>
    <p class="lede">Replace closed class menus with screened tokens and clear composition patterns.</p>
    <p class="source-note">Source: Internal evaluation across 12 talk drafts.</p>
  </div>
</section>
```

### 3. Split visual and divided prose

```html
<section>
  <div class="slide-shell">
    <div class="slide-header">
      <div class="eyebrow">Architecture</div>
      <h2>Separate deterministic runtime from visual composition</h2>
    </div>
    <div class="split wide-right">
      <div>
        <h3>Thin CLI boundary</h3>
        <p>The compiler bundles Reveal.js, validates portable assets, and injects screened <mark>CSS tokens</mark>.</p>
        <h3>Open author canvas</h3>
        <p>Each deck can introduce custom grids and inline diagrams without fighting theme specificity.</p>
      </div>
      <div class="image-stage">
        <svg viewBox="0 0 640 420" width="640" height="420" aria-label="Runtime and authoring boundary">
          <rect x="24" y="24" width="592" height="372" rx="20" fill="var(--surface-elevated)" />
          <rect x="64" y="84" width="220" height="252" rx="16" fill="var(--surface)" />
          <rect x="356" y="84" width="220" height="252" rx="16" fill="var(--surface-mint)" />
        </svg>
      </div>
    </div>
  </div>
</section>
```

### 4. 2x2 borderless tonal card grid

```html
<section>
  <div class="slide-shell">
    <div class="slide-header">
      <div class="eyebrow">Four Principles</div>
      <h2>Every card steps softly through the paper-mint tonal ramp</h2>
    </div>
    <div class="card-grid">
      <article class="card">
        <h3>Warm paper base</h3>
        <p>Remove background grids and heavy drop shadows so text stays calm under bright room lighting.</p>
      </article>
      <article class="card">
        <h3>Room-legible floor</h3>
        <p>Hold captions, pills, and labels at 24px or larger across the 1920x1080 stage canvas.</p>
      </article>
      <article class="card">
        <h3>Marker emphasis</h3>
        <p>Highlight only the decisive phrase with a <span class="marker">mint marker band</span>.</p>
      </article>
      <article class="card">
        <h3>Open composition</h3>
        <p>Override or extend starter primitives in src/style.css without fighting !important locks.</p>
      </article>
    </div>
  </div>
</section>
```

### 5. 4-row numbered ledger

```html
<section>
  <div class="slide-shell">
    <div class="slide-header">
      <div class="eyebrow">Agenda</div>
      <h2>Four shifts from manual slide editing to agent collaboration</h2>
    </div>
    <div class="ledger">
      <div class="ledger-row">
        <div class="ledger-index">01</div>
        <div class="ledger-title">Tokens over locks</div>
        <p>Expose contrast-checked variables instead of hardcoding high-specificity rules.</p>
      </div>
      <div class="ledger-row">
        <div class="ledger-index">02</div>
        <div class="ledger-title">Recipes over allowlists</div>
        <p>Document adaptable <mark>composition patterns</mark> in Markdown instead of forbidding custom grids.</p>
      </div>
      <div class="ledger-row">
        <div class="ledger-index">03</div>
        <div class="ledger-title">Diagrams as first-class visuals</div>
        <p>Author inline SVG diagrams freely without hitting false prose word-wall rejections.</p>
      </div>
      <div class="ledger-row">
        <div class="ledger-index">04</div>
        <div class="ledger-title">Portable single-file output</div>
        <p>Keep zero external dependencies so decks open reliably offline and deploy in one command.</p>
      </div>
    </div>
  </div>
</section>
```

### 6. 3-node flow and mint takeaway strip

```html
<section>
  <div class="slide-shell">
    <div class="slide-header">
      <div class="eyebrow">Workflow</div>
      <h2>Move from brief to verified stage deck in three steps</h2>
    </div>
    <div class="flow">
      <div class="flow-step">
        <div class="pill">Step 1</div>
        <h3>Outline claims</h3>
        <p>Give every slide one repeatable claim and match its layout to the visual evidence.</p>
      </div>
      <div class="flow-arrow" aria-hidden="true">-&gt;</div>
      <div class="flow-step">
        <div class="pill">Step 2</div>
        <h3>Compose freely</h3>
        <p>Combine starter recipes with custom src/style.css layouts and inline SVG diagrams.</p>
      </div>
      <div class="flow-arrow" aria-hidden="true">-&gt;</div>
      <div class="flow-step">
        <div class="pill">Step 3</div>
        <h3>Compile and inspect</h3>
        <p>Run blueprint create, blueprint check, and browser acceptance at wide and narrow widths.</p>
      </div>
    </div>
    <div class="takeaway">Key result: zero runtime dependencies, full model layout freedom, and verified portability.</div>
  </div>
</section>
```

### 7. Uncropped screenshot evidence cards

```html
<section>
  <div class="slide-shell">
    <div class="slide-header">
      <div class="eyebrow">Product Evidence</div>
      <h2>Preserve complete screenshots inside clean white contain frames</h2>
    </div>
    <div class="split">
      <div class="image-stage contain">
        <img src="assets/before.png" alt="Previous interface before cleanup" />
      </div>
      <div class="image-stage contain">
        <img src="assets/after.png" alt="Updated interface with clear hierarchy" />
      </div>
    </div>
    <p class="source-note">Captured on local preview build at 1440x900 viewport.</p>
  </div>
</section>
```

### 8. Inverse deep-green statement or chapter break

```html
<section class="dark">
  <div class="statement">
    <div class="eyebrow">Chapter 02</div>
    <div class="statement-rule"></div>
    <h2>Guide the model with clear invariants instead of boxing it into rigid templates.</h2>
    <p class="lede">Every token remaps automatically inside section.dark for high contrast.</p>
  </div>
</section>
```

## Compose beyond starter classes

Do not treat the recipes above as a closed list. Starter primitives use low-specificity `:where(...)` selectors and contain zero content `!important` rules so `src/style.css` can override or extend them cleanly.

- Author bespoke grids, comparison matrices, timelines, editorial callouts, or custom figure frames in `src/style.css` whenever the subject calls for a custom layout.
- Draw rich inline `<svg>` architecture diagrams, process charts, and visual metaphors directly in slide markup using `var(--ink)`, `var(--body)`, `var(--surface-mint)`, `var(--accent-mark)`, and `var(--line)`.
- Keep all styling self-contained: do not load external icon fonts, CDN stylesheets, or local URLs inside `src/style.css`.
- Leave Reveal.js runtime behavior, viewport scaling, `.slides-chrome`, controls, progress bar, and slide numbers to the compiler and theme.
