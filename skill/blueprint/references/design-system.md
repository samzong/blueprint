# blueprint shared design system

This document defines the starter `--bp-*` CSS custom properties, typography rules, and status colors shared across Blueprint Presets.
Every visual Preset applies only a zero-specificity `:where(...)` baseline so project `src/style.css` rules and utility classes win without `!important`.

## Theme flexibility and legacy tokens

Coding agents author custom visual directions directly in `src/style.css` or in a reusable user Theme (`STYLE.md`).
Legacy built-in names (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain accepted as optional `--bp-*` token presets for backward compatibility.
New Artifacts do not need to select one of those legacy names.

## Foundations

- Sans: `Inter, "Noto Sans SC", system-ui, sans-serif`
- Mono: `"JetBrains Mono", ui-monospace, "SF Mono", Menlo, monospace`
- Body: `16px` with line-height `1.5`
- Mono belongs only to code, versions, dates, metrics, and technical labels.

| Token | Legacy alias | Default value | Use |
|---|---|---|---|
| `--bp-bg` | `--bg` | `#ffffff` | Main surface |
| `--bp-surface` | `--bg-subtle`, `--bg-muted` | `#f5f5f5` | Alternate surface or muted card |
| `--bp-fg` | `--fg` | `#0a0a0a` | Primary text |
| `--bp-muted` | `--fg-muted`, `--fg-subtle` | `#525252` | Secondary text and captions |
| `--bp-border` | `--border`, `--border-strong` | `#d4d4d4` | Borders and hairlines |
| `--bp-accent` | `--accent` | `#2563eb` | Primary action or emphasis |
| `--bp-font-sans` | `--font-sans` | `system-ui, sans-serif` | Primary sans font stack |
| `--bp-font-mono` | `--font-mono` | `ui-monospace, monospace` | Monospace font stack |
| `--bp-radius` | | `0.5rem` | Default corner radius |

Multi-party comparisons can use four stable slots: teal `#0f766e`, orange `#c2410c`, blue `#2563eb`, and purple `#7c3aed`.

## Layout and type

- Set section width to `1280px` and narrow reading width to `960px` when no layout constraint overrides them.
- Give headings weight `700` to `900`.
- Apply negative letter spacing only to Latin display text, not Chinese text.
- Give Chinese body copy extra line height, and keep `.mono` letter spacing neutral.
- Limit inline highlights to one short highlight per paragraph, section, or slide.

## Icons and motion

- Single-file output uses inline SVG.
- In React Presets (`prototype-lite`, `prototype-full`, `dossier`), bare icon packages such as `lucide-react` resolve automatically through the generated `importmap` (`esm.sh`).
- Set icon strokes to `currentColor` at `1.5px` width and `18px` to `20px` default size.
- Prefer CSS transitions, and honor `prefers-reduced-motion`.

## Cascade and reuse

In `prototype-lite`, `prototype-full`, and `dossier`, the in-process bundler places starter tokens and resets in `@layer base`, maps React 19 and bare npm packages through a browser `importmap` (`esm.sh`), and loads the official Tailwind v4 browser runtime (`@tailwindcss/browser@4`) with an `@theme inline` bridge for `--bp-*` tokens before project CSS.
In `pitch`, `briefing`, and `slides`, runtime styles sit inside `@layer blueprint-runtime` and `:where(...)` selectors before `src/style.css`.
In `archive`, the shell uses `:where(...)` selectors with `--bp-*` tokens before `src/style.css`.
In every compiled Preset, authoring rules in `src/style.css` overrides the starter shell cleanly without `!important`.

## Avoid

- Emoji used as interface icons
- Multiple decorative font families on one page
- Heavy or stacked drop shadows
- Unrequested CTA, contact, or approval slides in `briefing`
