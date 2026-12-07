# Blueprint Context (v2)

## Product model

Blueprint turns a conversational brief into a managed Artifact through a Preset. A Preset defines the delivery mechanism and runtime contract. Aesthetics belong to the authoring agent, project-local CSS, or user-saved Themes rather than closed built-in brand stylesheets.

## Canonical terminology

### Artifact

One managed output project created through Blueprint. Its `.blueprint.json` records identity, entry point, Preset, last verified Preset version, optional Theme snapshot, and latest verified deployment.

### Preset

The versioned delivery contract: delivery form, semantic source shape, runtime shell or in-process bundler, validation, live preview, and deployment staging. A Preset provides only a thin, zero-specificity (`:where(...)`) baseline using `--bp-*` CSS custom properties so the authoring agent retains full visual and layout freedom.

### Theme

A reusable visual-system contract stored by the user under `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`), with `STYLE.md` as the only required file and optional `theme.json` or local brand assets. User Themes work across all visual Presets (`html`, `prototype-lite`, `prototype-full`, `dossier`, `slides`, `pitch`, `briefing`, `archive`) and snapshot into `<projectRoot>/.blueprint/theme/`. Legacy built-in names (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain accepted as non-breaking token presets, never as closed allowlists that reject custom visual directions.

### Visual direction

A requested visual outcome authored directly in project HTML, TSX, or `src/style.css` without requiring catalog promotion.

### CSS

An implementation mechanism. Compiler-provided runtime shells stay minimal and zero-specificity (`:where(...)`). Project CSS and Tailwind v4 utilities always win without `!important`.

### Chrome and runtime

Preset-owned navigation, stage scaling (`Reveal.js`), scroll navigation (`deck.js`), Markdown indexing/search (`goldmark`), SVG export (`resvg`), and in-process TSX bundling (`esbuild` + browser `importmap` via `esm.sh` + Tailwind v4 browser runtime). Chrome owns behavior, not brand identity.

## Sources of truth

- Core Preset registry and interfaces: `internal/catalog/`
- Workspace safety (`os.Root`), manifest, and user Themes: `internal/workspace/`, `internal/themes/`
- HTML/CSS/SVG validation and rendering: `internal/htmlkit/`, `internal/svgkit/`
- In-process TSX bundler, `importmap` generator, and Tailwind v4 browser bridge: `internal/bundler/`
- Live SSE preview and Cloudflare direct upload: `internal/delivery/`
- CLI and TTY workbench: `cmd/blueprint/`, `internal/cli/`, `internal/tui/`
- Embedded Skill and browser runtimes: `embed.go`, `skill/blueprint/`, `assets/`
- System boundary diagram: `docs/architecture/live/blueprint.mmd`
