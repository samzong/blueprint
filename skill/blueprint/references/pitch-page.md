# Pitch and briefing pages

Use this reference for multi-chapter scroll-snap pitch, investor, product, and executive briefing HTML Artifacts.
These pages remain authored HTML with no build step. For 16:9 HDMI podium talks requiring Reveal.js Speaker View (`S`), use a stage presentation Theme instead.
Use an active `<theme-directory>/THEME.md` for colors, type, surfaces, and reusable controls.
Without a Theme, author the same presentation structure through project-local CSS.

## Chapter and navigation contract

Use semantic sections with stable IDs, one clear claim per chapter, and viewport-scale pacing.
Give chapters `min-block-size: 100svh`, not a fixed height that clips long content.
Use vertical scroll snap with `scroll-snap-align: start`. Allow normal scrolling when a chapter exceeds the viewport.
Account for fixed navigation with `scroll-padding-block-start` and chapter `scroll-margin-block-start`.

Use these selectors when the Theme supplies the corresponding assets:

| Element | Contract |
| --- | --- |
| `nav.top` | Fixed top navigation with named chapter links and presentation controls |
| `.deck-rail` | Fixed side chapter navigation with large clickable targets and a visible current chapter |
| `.deck-rail-tip` | Chapter label hidden at rest with `opacity: 0` and `pointer-events: none`, visible on hover or focus |
| `.mobile-deck-nav` | Bottom chapter navigation on narrow screens, with space reserved below chapter content |
| `section[id]` | Stable hash targets shared by all chapter navigation controls |

Use `aria-current` to expose the active chapter. Keep chapter labels accessible when visual tips are hidden.
Use native links for chapter navigation and native buttons for fullscreen and autoplay.
Provide at least `44px` targets on narrow screens and visible keyboard focus.
Do not leave an invisible tooltip focusable or let navigation cover body text.

## Display typography and responsive pacing

Use display headings that communicate the chapter claim at presentation distance.
For example, use `clamp(2rem, 5vw, 4.5rem)` for primary headings and readable `16px` to `20px` body text.
The active Theme defines the exact scale. Do not impose a report's three-to-five-size ceiling or omit the chapter rail by default.
Balance statement, evidence, and supporting detail across chapters instead of shrinking everything onto one screen.
At `375x812`, stack columns, wrap headings, and allow tall chapters to scroll fully.

## Visual hierarchy and copy discipline

Apply these five rules to scroll-snap pitch pages, briefings, and 16:9 Reveal.js stage decks.

### Reader-first self-clarity

Write every heading, label, diagram node, and error sample so an external reader understands it without internal codebase context.
Define each domain concept at its first appearance before you reference it later.
Keep internal package paths, struct names, schema draft numbers, and raw repository nicknames out of `<h1>` and `<h2>` headings.
Place repository names or CLI names inside visual badges instead of heading prose.
State domain facts directly.
Do not write fourth-wall narration such as `Act II`, `Next 5 slides`, or `Solved on P37`.

### Visual structure over explanatory prose

Lead cards, panels, and comparison cells with visual primitives instead of multi-sentence paragraphs.
Use status chips, flow strips (`[Chip] -> [Chip]` or `[Chip] -x-> [Chip]`), coverage bars, capability ladders, compact truth tables, or metric blocks.
Limit each card description to one concrete fact of at most 25 words.
If the heading and a visual strip or diagram already frame the claim, omit `.lede`.
Remove duplicate title banners from embedded SVGs so they do not collide with the chapter `<h2>`.
Do not place prose cards beneath a diagram that restate boxes inside the SVG.

### Three-tier luminance hierarchy and bilingual preservation

Separate focal claims from supporting copy with three tiers of luminance and color.
Pair high-contrast emphasis (`--fg`, `<strong>`, `.lede-focus`, `.lede-accent`, or `.lede-pain`) with quieter `--muted` copy.
Do not ship a slide filled with uniform gray paragraphs.
Inside dark terminal or code blocks, separate quiet context lines, standard command lines, and high-contrast focal tokens.

In bilingual pages, do not overwrite highlighted paragraphs with `el.textContent`.
Calling `el.textContent` removes inline `<strong>` and accent `<span>` tags.
Swap static author-controlled HTML fragments through `data-copy-html` or swap leaf `<span>` nodes so emphasis survives language toggles:

```html
<p class="lede" data-copy-html="hero.lede">
  Maintain one API spec and ship <strong class="lede-focus">a CLI for humans</strong> with <span class="lede-accent">a verified contract for agents</span>.
</p>
```

### Single-slot ownership within a chapter

Assign one distinct job to each text slot inside a chapter:

- `<h2>` states the chapter verdict.
- Optional `.lede` states the trigger, constraint, or contrast.
- Each card, cell, or row supplies one non-overlapping sub-fact.

Do not restate `<h2>` inside `.lede` or cards.
Do not pad a slide by stating the same idea positively and negatively.

### One home per fact across the deck

Assign each capability, metric, or architectural argument one canonical chapter across the deck.
Opener, transition, and recap chapters frame scope or show quantitative summaries.
Do not spoil downstream mechanisms in openers, and do not repeat catchphrases across multiple chapters.

## Interaction and acceptance

Track the current chapter with an observer or equivalent scroll state.
Keep top links, rail links, and mobile links synchronized after direct clicks, keyboard navigation, and manual scrolling.
If fullscreen or autoplay exists, expose its state and provide a clear stop action.
Pause autoplay on explicit user navigation, page hiding, or reduced-motion preference.
Ignore presentation shortcuts while an input, editable region, or modified key event owns the keyboard.
Respect reduced motion in smooth scrolling and animation.

Run [rendered acceptance](rendered-acceptance.md) at `1280x900` and `375x812`.
Inspect the first, middle, and final chapters, focused tips, navigation offsets, fullscreen, and autoplay when present.
Make sure that every chapter remains readable and reachable with autoplay stopped.
Keep `llms.txt` aligned with chapter theses and evidence (or run `blueprint export <output> --format llms`) when `<link rel="alternate" type="text/markdown" href="./llms.txt">` is declared.
