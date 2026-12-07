# Blueprint shared design system

This document has two parts.
Part 1 defines runtime cascade and accessibility invariants that always apply across compiled visual Presets.
Part 2 defines starter palette and typography defaults that apply only when no active user Theme (`STYLE.md`) or explicit user visual direction overrides them.

## Part 1: Runtime cascade and accessibility invariants

These rules always apply across compiled Presets (`pitch`, `briefing`, `slides`, and `archive`).

### Cascade and custom property slots

Every compiled visual Preset exposes `--bp-*` CSS custom property slots in a zero-specificity runtime shell before `src/style.css`:

- In `pitch`, `briefing`, and `slides`, runtime styles sit inside `@layer blueprint-runtime` and `:where(...)` selectors before `src/style.css`.
- In `archive`, the reader shell uses `:where(...)` selectors with `--bp-*` custom properties before `src/style.css`.
- Authoring rules in `src/style.css` override the runtime shell without `!important`.
- Portable builds reject external CSS `@import` statements, remote font URLs, `file://` URLs, and `</style` tags.

| Token | Legacy alias | Role |
|---|---|---|
| `--bp-bg` | `--bg` | Main surface |
| `--bp-surface` | `--bg-subtle`, `--bg-muted` | Alternate surface or muted card |
| `--bp-fg` | `--fg` | Primary text |
| `--bp-muted` | `--fg-muted`, `--fg-subtle` | Secondary text and captions |
| `--bp-border` | `--border`, `--border-strong` | Borders and hairlines |
| `--bp-accent` | `--accent` | Primary action or emphasis |
| `--bp-font-sans` | `--font-sans` | Primary sans font stack |
| `--bp-font-mono` | `--font-mono` | Monospace font stack |
| `--bp-radius` | | Default corner radius |

### Typography, icons, motion, and accessibility invariants

- Apply negative letter spacing only to Latin display text, never to Chinese text.
- Give Chinese body copy extra line height, and keep `.mono` letter spacing neutral.
- Use inline SVG for icons in single-file builds (`currentColor`, `1.5px` stroke width, `18px` to `20px` default size).
- Do not use emoji as interface icons.
- Prefer CSS transitions, and honor `prefers-reduced-motion`.
- Do not add unrequested CTA, contact, or approval slides in `briefing`.

## Part 2: Default unthemed starter palette and typography

Apply this section only when no active user Theme (`STYLE.md`) and no explicit user visual direction sets fonts, colors, or container widths.
When a user Theme is active, `<output>/.blueprint/theme/STYLE.md` owns palette, typography, spacing, and surface styling.
Legacy built-in names (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain accepted as optional `--bp-*` token presets for backward compatibility, not as required choices.

### Starter typography and widths

- Sans: `Inter, "Noto Sans SC", system-ui, sans-serif`
- Mono: `"JetBrains Mono", ui-monospace, "SF Mono", Menlo, monospace`
- Body: `16px` with line-height `1.5`
- Reserve monospace for code, versions, dates, metrics, and technical labels.
- Give headings weight `700` to `900`.
- Set section width to `1280px` and narrow reading width to `960px` when no layout constraint overrides them.
- Limit inline highlights to one short highlight per paragraph, section, or slide.

### Starter palette values

| Token | Starter value |
|---|---|
| `--bp-bg` | `#ffffff` |
| `--bp-surface` | `#f5f5f5` |
| `--bp-fg` | `#0a0a0a` |
| `--bp-muted` | `#525252` |
| `--bp-border` | `#d4d4d4` |
| `--bp-accent` | `#2563eb` |
| `--bp-font-sans` | `system-ui, sans-serif` |
| `--bp-font-mono` | `ui-monospace, monospace` |
| `--bp-radius` | `0.5rem` |

For multi-party comparisons without a custom palette, you can use four starter slots: teal `#0f766e`, orange `#c2410c`, blue `#2563eb`, and purple `#7c3aed`.

### Starter avoid list

- Multiple decorative font families on one page
- Heavy or stacked drop shadows
