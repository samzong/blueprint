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
