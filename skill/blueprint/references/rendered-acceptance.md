# Rendered acceptance

Apply this procedure before delivering `page`, including a rebuild or upgrade.
`blueprint check` proves structure.
It does not execute scripts or prove visual quality.
This procedure does not select a Theme or change the `page` scaffold.

## Prepare the browser

1. Run `blueprint check <output>` after authoring the final content.
2. Launch `blueprint preview <output>` in the background and use the exact entry URL that it prints. The built-in `127.0.0.1` server watches files via `fsnotify`, pushes SSE reload events on `/__blueprint/events`, and injects the preview annotation overlay (`/__blueprint/annotate.js`) in a closed shadow root outside `<body>` (`[data-blueprint-preview-ui]`), which both acceptance probes exclude.
3. Follow the host environment's browser instructions and use the browser automation that it provides.
4. Keep the browser session available for screenshot inspection, corrections, and reruns.

Creation authorizes the local preview needed for acceptance.
Stop only the preview process that you started after acceptance.
Do not install or upgrade browser tools without separate authorization.
If the preview, image viewer, or a required browser capability is unavailable, report the exact failure and unverified scope.
Return the Artifact path for recovery, but do not call delivery or visual acceptance complete.

## When host browser automation is unavailable

Launch `blueprint preview <output> --open` in the background to open the page in the user's default browser.
Keep its process ID and give the user the printed URL with this short manual checklist:

- Inspect wide and narrow layouts for clipping, overlap, readability, and contrast.
- Operate controls and links. Use Tab, Shift+Tab, Enter, and Space to inspect keyboard order and visible focus.
- For interactive flows, trigger the simulated failure, make sure that entered values stay intact, and finish retry recovery.

Report rendered acceptance as `unverified (no host browser automation)`.
A successful preview or browser launch does not prove visual acceptance.
Keep the preview available while the user inspects it, then stop only the process that you started.

## Automated browser requirements

The host browser automation must provide these capabilities:

- Set the viewport to wide 1280×900 and narrow 375×812 CSS pixels. Use desktop emulation, not mobile emulation, with device scale factor 1.
- Capture console messages, uncaught exceptions, and failed resources from page load and after interactions.
- Capture full-page screenshots and expose rendered control names and labels through a snapshot or accessibility inspection.
- Run JavaScript in the page and operate controls with pointer and keyboard input.

Create an evidence directory outside the published content.
Enable console capture before navigating to the exact preview URL, or enable capture and reload before collecting startup evidence.
Save startup messages before any operation that clears the event buffer.
Inspect errors, exceptions, warnings, and failed resources.
Explain unrelated warnings with evidence instead of hiding them.
Wait for the Artifact's actual content before capturing asynchronous views, because a load event alone does not prove that asynchronous scripts rendered.

## Run the DOM and SVG probes

At each viewport size, read [rendered-acceptance-probe.js](../scripts/rendered-acceptance-probe.js) from this Skill directory and evaluate it in the page.
If the page contains `<svg>` elements, also read and evaluate [svg-acceptance-probe.js](../scripts/svg-acceptance-probe.js).
If the host tool evaluates only functions, wrap each script expression as `() => (<script>)`.
The DOM probe returns page width, duplicate `id` values, unnamed controls, typography metrics, and HTML text contrast commands.
The SVG probe returns CTM scale bounds, label overflows, label overlaps, and SVG text and stroke contrast commands.
This DOM screening does not replace the host tool's inspection of accessible names, including controls inside frames or shadow roots.

Save the returned measurements and a full-page screenshot at each size.
Require `duplicateIds.length === 0`.
For every entry in `svgChecks`, require `svgOverflows.length === 0` and `textOverlaps.length === 0`.
If `minScale` is present on a static SVG, require `minScale >= 0.9` and `maxScale <= 1.15`.
For ordinary unthemed reports, require `typography.distinctFontSizeCount <= 5` and the sizes in [HTML baseline](html-baseline.md).
For themed pages, compare body and heading sizes with the active `.blueprint/theme/THEME.md`.
For scroll-snap pitches and briefings, use the display scale in [pitch pages](pitch-page.md) or the active Theme instead of the report ceiling.

## Active THEME.md geometric and visual fidelity checks

Run this section when `.blueprint.json` records `theme` and `blueprint check` passes.
If the snapshot digest check in `blueprint check` fails, stop and repair the snapshot before scoring visual fidelity.

At both `1280x900` and `375x812`, evaluate the rendered page in the browser:

1. Measure vertical and horizontal gaps between adjacent landmarks and major sections with `getBoundingClientRect()`, and compare each measured gap against the viewport-specific ranges in `.blueprint/theme/THEME.md`. A missing landmark selector or a collapsed `0px` gap where `THEME.md` requires separation fails acceptance. Never judge spacing by grepping CSS source text or reading a single overridden property.
2. Read computed surface colors, font stacks, and heading-to-body font-size ratios with `getComputedStyle`, and compare them against `.blueprint/theme/THEME.md`.
3. Inspect the rendered page against every `Avoid` rule in `.blueprint/theme/THEME.md`.
4. Keep all universal checks green alongside `THEME.md` checks: `pageWidth <= viewport`, `duplicateIds.length === 0`, zero unnamed controls or unlabeled inputs, visible keyboard focus, and exit code `0` on every `blueprint palette check` contrast command.

Run every `textContrast.pairs[].command` and every `svgChecks[].commands[]` entry before you continue.
Save each command, exit status, and JSON result, including FAIL results.
For a supported dark appearance, change only `--mode light` to `--mode dark` in each command.
Do not replace `--surface` with a default surface or skip repeated colors on different backgrounds.
Treat every FAIL as a defect, fix that defect, and rerun the measurement and commands.
For each `textContrast.unresolved` and SVG `unresolved` item, inspect the element and resolve its foreground and background before running `palette check`.
Otherwise, record its selector, sample, reason, and state as an exact unverified item.
Do not claim complete contrast acceptance while any FAIL or unresolved item remains.
Repeat the measurements, commands, and screenshots after interaction state changes.

Both probes composite ancestor backgrounds over white in a one-pixel sRGB canvas, then composite foreground alpha to produce opaque hex values.
Uncovered backgrounds, images, gradients, paint servers, filters, blending, visible opacity, masks, possible overlays, and unsupported text surfaces become unresolved.
The DOM probe narrows three common false positives:

- Pseudo-elements without visual output do not add an unresolved item. Empty decoration confined to normal flow does not count as a text overlay.
- Text under a stationary `opacity: 0` and `pointer-events: none` ancestor is excluded. Inspect the visible hover or focus state separately.
- Fixed `nav`, `[role="navigation"]`, `.deck-rail`, and `.mobile-deck-nav` shells are screened for actual overlap and paint order.

The navigation exception is not a blanket pass. Painted occlusion, uncertain translucent backgrounds, and generated pseudo-element text still require inspection.
A fixed frosted top bar can retain a filter-related unresolved item. Resolve its actual rendered colors and state instead of discarding the item.
Inspect screenshots for closed shadow roots, spotlight shadows, pseudo-element overlays, slotted text, clipped backgrounds, negative `z-index` layers, clipping, hidden text, text effects, and canvas defaults.

## Scroll-snap pitch and briefing acceptance

At both viewport sizes, inspect the first, middle, and final chapters with all navigation modes stopped.
Exercise top links, `.deck-rail`, `.deck-rail-tip` hover and focus, and narrow `.mobile-deck-nav` controls.
Make sure that current-chapter state follows clicks, manual scrolling, and keyboard navigation.
Test fullscreen entry and exit, autoplay start and stop, and reduced motion when those controls exist.
Make sure that fixed navigation does not cover text and that tall narrow chapters remain fully reachable.
Use the active Theme or [pitch pages](pitch-page.md) for display hierarchy, rather than shrinking titles to a report scale.

## Interactive flows and simulated actions

Apply this section when a `page` Artifact models a clickable concept, form submission, or stateful workflow.
Do not add artificial failure states to read-only reports or static dashboards.

- Support pointer and keyboard input for the primary flow.
- Show pending progress and block duplicate submissions while an action runs.
- Trigger a reproducible simulated failure, keep the entered values, and state the next recovery action.
- Move focus to the error summary or affected input, and associate field errors with their inputs.
- Expose status updates through an ARIA live region or alert, and never leave focus stranded on `BODY`.
- If the flow opens a dialog, move focus inside it, close it on `Escape`, and restore focus to the trigger.
- Allow retry from the failed state without re-entering valid input, then render the recovered result.
- Label simulated effects where the reader sees them, and name the real-product boundary for persistence, authentication, permissions, or external actions.
- Do not imply that a local simulation saved production data.

## Inspect and exercise

At both viewport sizes, perform these checks on the rendered page:

1. Open the screenshots with an image viewer. Inspect the full page and each changed interaction state.
2. Inspect hierarchy, text readability, contrast, clipping, overlap, wrapping, and spacing around related content.
3. Inspect the snapshot for named buttons and labeled inputs. Fix empty names or missing labels in the rendered controls.
4. Operate every visible control and link in its intended scope. For external actions, inspect the destination without executing an unauthorized action.
5. Use Tab, Shift+Tab, Enter, and Space where applicable. Make sure that focus stays visible and follows the task order.
6. For interactive flows, trigger the simulated failure and finish retry recovery at both widths. Inspect screenshots of the initial, failed, and recovered views.
7. Collect console events after the flow. Fix Artifact errors and broken states before rerunning the affected checks.

Measure page overflow at both widths and after state changes (`pageWidth <= viewport`).
Do not mask overflow with page-level `overflow-x: hidden`.
Reflow the offending content instead.
A necessary two-dimensional table can scroll inside a labeled, keyboard-reachable container while the page fits the viewport.

Run the measured color commands for all returned text in each supported appearance mode (`4.5:1` minimum).
Do not calculate contrast in page JavaScript or add an appearance mode for this procedure.

## Finish with evidence

Fix clipping, overlap, unreadable text, broken controls or states, and page-level horizontal overflow before delivery.
Rerun the affected checks and open each saved screenshot.

Keep the acceptance evidence outside published content and record in the handoff:

- Artifact entry URL and the exact version or files tested.
- Viewport sizes, screenshot paths, and what you observed when opening each image.
- Controls and keyboard paths exercised. For interactive flows, record input retention, error focus, retry results, and visible simulation boundaries.
- Page-width measurements, color pairs, palette results, unresolved elements, console findings, corrections, and anything still unverified.

Close the browser session and stop your preview process after acceptance, keeping a result page only when the user needs it to continue.
