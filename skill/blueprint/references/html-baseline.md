# HTML baseline

Use this baseline for unthemed reports, readers, data tables, and ordinary tools or dashboards without an external visual reference.
For multi-chapter scroll-snap pitches, investor decks, and executive briefing pages, use [pitch pages](pitch-page.md).
The sidebar omission and report typography below do not constrain those presentation pages.
An active `<theme-directory>/THEME.md` supplies the reusable visual system.
The CLI injects no CSS, chrome, or JavaScript framework for `page`.
Author the complete HTML, CSS, and optional JavaScript inside the Artifact directory.

## Layout follows content

Choose a layout form that fits the subject instead of forcing every topic into one shell:

- Select a reader, report, comparison table, searchable catalog, simulator, or dashboard based on the task.
- Match page chrome to content complexity.
- Omit tabs, sidebars, drawers, and mode bars when a direct layout presents the content clearly.
- Keep desktop reading width comfortable and reflow cleanly at `375px` with zero horizontal page overflow.
- Let a wide data table scroll inside a labeled, keyboard-reachable container while the page fits the viewport.

## Typography and hierarchy

Keep type clear and proportionate to content density:

- Use 3 to 5 distinct font-size steps across the page.
- Set body copy to `15px` to `17px` with `1.5` to `1.65` line height for reports, readers, and explainers.
- Use compact `13px` to `14px` body copy only when dense operational tables or multi-pane tools earn the higher density.
- Do not force a `13.5px` body size or cap `h1` at `18px` when the content benefits from clear display scale.
- Apply `font-variant-numeric: tabular-nums` to aligned metrics, counts, currencies, and table columns.
- Reserve monospace fonts for code, file paths, versions, timestamps, and identifiers.

## Surfaces and contrast

Define CSS custom properties in `:root` for the page visual tokens:

- Define canvas background, elevated surface, primary text, muted text, hairline border, and focus ring tokens.
- If the page contains charts or bar tracks, define `--chart-surface` and follow [chart method](chart-method.md).
- Make sure that every visible text pair reaches at least `4.5:1` contrast and every data mark or icon reaches at least `3.0:1` contrast against its rendered surface.
- Choose colors that fit the subject rather than locking one mandatory brand palette.
- Do not add a three-button theme switcher (`System / Light / Dark`) unless the user requests dark mode or a manual switch.

## Communication and functional quality

Prevent common layout and copy failure modes:

- Make every visible text element carry data, state, units, or a conclusion.
- Express grouping and hierarchy through spacing, alignment, and border weight.
- If a section needs helper prose to explain page controls, redesign the layout instead.
- Never invent placeholder metrics, synthetic benchmarks, or decorative emoji interface icons.
- Do not force distinct content into identical repeated card grids when tables, prose, or diagrams fit better.
- Use native HTML buttons, links, inputs, and disclosure elements with visible `:focus-visible` outlines.
- Keep interactive controls keyboard-operable with at least `44px` touch targets on narrow viewports (`375px`).
- If no local icon asset exists, include `<link rel="icon" href="data:,">` in `<head>` to prevent preview 404 requests.
- Keep `<link rel="alternate" type="text/markdown" title="LLMs Summary" href="./llms.txt">` paired with an up-to-date `llms.txt` (authored directly or generated via `blueprint export <output> --format llms`) so coding agents can read the page in Markdown without scraping HTML.
