# Blueprint Context

## Product model

Blueprint turns a conversational brief into a portable static Artifact through a closed set of three project Kinds (`page`, `slides`, `docs`) plus standalone `.svg` diagram tooling. A Kind defines the delivery and compilation contract. Aesthetics belong to the authoring agent, project-local CSS, or user-saved Themes (`THEME.md`) rather than closed built-in brand stylesheets.

## Canonical terminology

### Artifact

One managed output project created or adopted through Blueprint. Its `.blueprint.json` (`schemaVersion: 1`) records identity, entry point, `kind` (`page`, `slides`, or `docs`), last verified CLI version, optional Theme snapshot, and latest verified deployment. Existing manifests with legacy `"preset"` values (`html`, `architecture`, `pitch`, `briefing`, `dossier`, `prototype-lite`, `prototype-full`, `progress`, `slides`, `archive`) normalize to `page`, `slides`, or `docs` in memory with zero migration required.

Blueprint treats on-disk `index.html` as sacred:
- `blueprint preview` and `blueprint deploy` serve and publish existing on-disk HTML directly and never shadow it with temporary recompilation.
- `blueprint deploy` never compiles on the fly; it publishes the built output on disk (including `dist/index.html` for legacy Vite-bundled projects whose root `index.html` is a `/src/main.*` module stub) and honors Cloudflare-native `.assetsignore`.
- `blueprint build` refuses to overwrite any `index.html` that does not carry an intact `blueprint:stamp` for that Kind, and refuses to overwrite existing `llms.txt` / `llms-full.txt` sidecars when `blueprint:outputs` is absent or hashes differ.

### Kind

The closed project contract:
- `page`: Standalone HTML page (single-file or multi-file with local assets) or adopted Blueprint `<name>.svg` diagram Artifact (`entry: "<name>.svg"`). No build step; the author or agent edits `index.html` or `<name>.svg` directly.
- `slides`: 16:9 stage presentation deck compiled from `src/slides.json` and `src/*.html` into a self-contained Reveal.js `index.html`.
- `docs`: Searchable Markdown documentation site compiled from `src/docs.json` (or legacy `src/archive.json`) and `src/docs/**/*.md` into `index.html`, `llms.txt`, and `llms-full.txt`, with Go-side GFM rendering, relative `.md` link rewriting, and progressive Mermaid rendering.

Standalone `.svg` diagrams work both as managed `page` Artifacts (`blueprint init <dir|file.svg>`, recorded in `.blueprint.json` so `blueprint list` and `deploy` track them without writing disk `index.html`) and as zero-manifest file-level targets (`blueprint check <file.svg>`, `blueprint preview <file.svg>`, `blueprint export <file.svg> --format png|svg`).

### Theme

A reusable visual-system contract stored by the user under `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`), with `THEME.md` as the only required file and optional `theme.json` or local brand assets. User Themes apply through CLI `--theme <id>` or a compatible default Theme (`blueprint theme use <id>`), work across all three Kinds (`page`, `slides`, `docs`), snapshot into `<projectRoot>/.blueprint/theme/`, and map `theme.json` `palettes` into zero-specificity (`:where(:root)`) `--bp-*` custom properties. Legacy token IDs (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain accepted as read-only `--bp-*` fallbacks when no user Theme with that ID exists.

### Visual direction

A requested visual outcome authored directly in project HTML or `src/style.css` without requiring catalog promotion.

### CSS

An implementation mechanism. Compiler-provided runtime shells stay minimal and zero-specificity (`:where(...)`). Project CSS always wins without `!important`.

### Chrome and runtime

Kind-owned navigation and stage scaling (`Reveal.js` for `slides`), Markdown indexing/search (`goldmark` + `archive-runtime.js` for `docs`), and standalone SVG validation/export (`resvg.wasm` via `wazero`). Chrome owns behavior, not brand identity.

## Sources of truth

- Core Kind registry and interfaces: `internal/catalog/`
- Workspace safety (`os.Root`), manifest, index pruning, and user Themes: `internal/workspace/`, `internal/themes/`
- HTML/CSS/SVG validation, stamps, and diagram rendering/export: `internal/htmlkit/`, `internal/diagram/`, `internal/svgkit/`
- Live SSE preview, `.assetsignore` staging, and Cloudflare direct upload: `internal/delivery/`
- CLI and TTY workbench: `cmd/blueprint/`, `internal/cli/`, `internal/tui/`
- Embedded Skill and browser runtimes: `embed.go`, `skill/blueprint/`, `assets/`
- System boundary diagram: `docs/architecture/live/blueprint.mmd`
