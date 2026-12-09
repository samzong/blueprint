# Rendered acceptance

Apply this procedure before you deliver a `page`, `slides`, `docs`, or `.svg` Artifact, including a rebuild or upgrade.
`blueprint check <output>` checks static structure, stamps, and build freshness.
`blueprint check <output> --rendered --json` runs the automated headless Chromium gate.
This procedure does not select a Theme or change the `page` scaffold.

## Run the automated rendered gate

Run the CLI rendered gate first:

```bash
blueprint check <output> --rendered --json
```

The command starts an isolated local server, launches a local headless Chromium-based browser (auto-discovered across Chrome, Chromium, Edge, Brave, Arc, Helium, Vivaldi, Dia, and Ego Lite, or configured with `blueprint browser <path>` / `BLUEPRINT_BROWSER`) with an ephemeral profile, and blocks local or private network probes.
It evaluates the rendered output across these built-in checks:

- `1280x900` and `375x812` viewports (and `prefers-color-scheme: dark` when the Artifact or active Theme supports dark mode)
- Console errors, uncaught exceptions, and local HTTP `4xx` or `5xx` resources
- Horizontal page overflow, duplicate `id` values, collapsed landmarks, unnamed interactive controls, and unlabeled form inputs
- In-process OKLab and relative luminance contrast checks (`4.5:1` for text and `3.0:1` for marks and strokes)
- SVG `<text>` out-of-bounds checks and oriented bounding-box text collision checks
- Real `1920x1080` Reveal.js stage overflow across all slides, final fragments, and locales for `slides` (ignoring `data-density="allow"`)
- Active `THEME.md` frontmatter `invariants` when declared, and root `theme.json` palette tokens

Fix every entry in `diagnostics` and rerun `blueprint check <output> --rendered --json` until `pass` is `true`.

## Handle unverified scope

Inspect the `unverified` array in the JSON output:

- If `rendered` is `"unverified"` (for example, no local Chromium-based browser binary is installed, a wrapper CLI such as `ego-browser` was configured instead of the browser app/binary, or the browser sandbox cannot start), the command exits non-zero. Do not treat `unverified` as a pass. Configure a custom browser path with `blueprint browser <path>` (macOS `.app` bundles unwrap automatically).
- If `themeInvariants` is `"unverified"`, the active `THEME.md` contains prose rules without structured frontmatter `invariants`. Verify those spacing, typography, and `Avoid` rules during screenshot inspection.
- If `unverified` lists contrast selectors (such as text over `background-image`, gradients, filters, or transparent dark canvases), inspect those exact selectors visually or resolve their colors before delivery.

If no headless Chromium binary and no host browser automation are available, launch `blueprint preview <output> --open` in the background, give the user the printed URL and manual checklist below, and report rendered acceptance as `unverified`:

- Inspect wide and narrow layouts for clipping, overlap, readability, and contrast.
- Operate controls and links with pointer and keyboard (`Tab`, `Shift+Tab`, `Enter`, `Space`) to inspect focus order and visible focus.
- For interactive flows, trigger the simulated failure, confirm input retention, and finish retry recovery.

## Visual inspection and interactive flows

Automated checks prove geometry, contrast pairs, and runtime health, not visual composition or interaction behavior.
When host browser automation is available, launch `blueprint preview <output>` in the background, inspect full-page screenshots at `1280x900` and `375x812`, and test interactive controls.
Preview injects live reload (`/__blueprint/events`) and a closed-shadow annotation bar (`/__blueprint/annotate.js`, `[data-blueprint-preview-ui]`) in memory only, which the built-in probes exclude.
Stop only the preview process that you started after acceptance.

### Scroll-snap pitch and briefing pages

At `1280x900` and `375x812`, inspect the first, middle, and final chapters with autoplay stopped.
Test top links, `.deck-rail`, `.deck-rail-tip` hover and focus, and narrow `.mobile-deck-nav` controls.
Make sure that active-chapter state follows clicks, manual scrolling, and keyboard navigation, and that fixed navigation does not cover body text.

### Interactive flows and simulated actions

Apply this section only when a `page` Artifact models a clickable concept, form submission, or stateful workflow.
Do not add artificial failure states to read-only reports or static dashboards.

- Support pointer and keyboard input for the primary flow.
- Show pending progress and block duplicate submissions while an action runs.
- Trigger a reproducible simulated failure, keep entered values intact, move focus to the error summary or affected field, and expose status updates through an ARIA live region or alert.
- If the flow opens a dialog, move focus inside it, close it on `Escape`, and restore focus to the trigger.
- Allow retry from the failed state without re-entry, then render the recovered result.
- Label simulated effects clearly and name the real-product boundary for persistence, authentication, permissions, or external actions.

## Finish with evidence

Keep acceptance screenshots outside published content and report:

- Exact `blueprint check <output> --rendered --json` result (`pass`, `rendered`, `browser`, `themeInvariants`, and any `unverified` items)
- Viewport screenshots inspected and any defects fixed
- Controls, keyboard paths, and interactive failure-recovery states exercised
