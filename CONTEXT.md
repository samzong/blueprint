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

A reusable visual-system contract stored under `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`). `THEME.md` is required. Optional `theme.json` records `id`, SemVer `version`, `description`, `kind`, `mode`, `brand`, and `palettes`. Metadata IDs must match the directory ID. Missing descriptions and versions fall back to optional YAML frontmatter in `THEME.md`. The Markdown body must remain nonempty. Explicit empty or invalid versions fail validation.

`blueprint theme init <id|dir> [--kind page|slides|docs] [--mode light|dark|both]` creates a local Theme Kit in an empty directory. It writes `THEME.md`, `theme.json` at version `0.1.0`, and `assets/theme.css` inside `@layer theme`. A bare ID creates `./<id>`, never an installed Theme. `blueprint theme check [id|dir]` accepts local directories. For bare IDs, the saved Theme takes precedence over a local directory. With no argument, it validates all saved Themes. Both `theme list --json` and `theme check --json` expose descriptions and versions.

Browser files belong in `assets/**`. Allowed extensions are `.css`, `.js`, `.mjs`, `.svg`, `.png`, `.jpg`, `.jpeg`, `.webp`, `.avif`, `.gif`, and `.woff2`. CSS must use portable relative asset URLs or fragments. Imports, external URLs, hidden paths, escaping paths, and `</style` escapes fail validation. Host `scripts/`, symbolic links, and unknown files or directories are forbidden. A local image referenced by `brand.logo` remains supported outside `assets/`. Palette contrast validation also compares variables in asset CSS. The CLI never executes Theme code on the host.

User Themes apply through `--theme <id>` or a compatible default (`blueprint theme use <id>`). All three Kinds snapshot the Theme into `.blueprint/theme/`. For pages, init copies browser assets into managed `assets/theme/` and records each SHA-256 digest, plus the Theme version, in `.blueprint.json`. New themed pages load `assets/theme/theme.css` before editable `assets/custom.css`. When present, `assets/theme/theme.js` loads with `defer`. Palette variables and base defaults use `@layer theme` so unlayered project CSS wins. Adoption preserves existing HTML and custom CSS. Unthemed pages remain standalone HTML. Pages have no build step. Preview and deploy serve the disk files directly.

`blueprint theme sync [target]` (or `--project`) updates the snapshot and, for pages, managed assets from the saved Theme. It first checks every recorded digest and all files in `assets/theme/`. Modified, missing, linked, or unrecorded files fail before any write, with all conflict paths reported. A clean sync stages the replacement trees, retains backups through the manifest write, and rolls back replacements on an error. It removes obsolete managed assets and never edits `index.html` or `assets/custom.css`. For slides and docs, sync updates the snapshot and requires a subsequent `blueprint build`. Existing manifests without an asset digest table remain supported. Projects with legacy inline deployment credentials must migrate through `blueprint deploy` before sync. Sync does not add or remove HTML links when the set of Theme entry assets changes. The project author owns those links.

The CLI maps `palettes` into zero-specificity (`:where(:root)`) `--bp-*` properties. Legacy token IDs (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain read-only fallbacks when no user Theme with that ID exists.

The executable acceptance path is `go test ./e2e -run 'TestThemeKitLifecycle|TestThemeSyncConflictClosure'`. These tests isolate configuration with `BLUEPRINT_CONFIG_DIR`, create a local Theme Kit, validate it, initialize a page, sync a saved update, and check conflict rejection. They also cover preservation of adopted HTML and custom CSS. Test directories are disposable and removed by the Go test runner.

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
