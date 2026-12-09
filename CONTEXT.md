# Blueprint Context

## Product model

Blueprint turns a conversational brief into a portable static Artifact through a closed set of three project Kinds (`page`, `slides`, `docs`) plus standalone `.svg` diagram tooling. A Kind defines the delivery and compilation contract. Aesthetics belong to the authoring agent, project-local CSS, or user-saved Themes (`THEME.md`) rather than closed built-in brand stylesheets.

## Canonical terminology

### Artifact

One managed output project created or adopted through Blueprint. Its `.blueprint.json` (`schemaVersion: 1`) records identity, entry point, `kind` (`page`, `slides`, or `docs`), last verified CLI version, optional Theme snapshot, and latest verified deployment. Existing manifests with legacy `"preset"` values (`html`, `architecture`, `pitch`, `briefing`, `dossier`, `prototype-lite`, `prototype-full`, `progress`, `slides`, `archive`) normalize to `page`, `slides`, or `docs` in memory with zero migration required.

Blueprint treats on-disk `index.html` as sacred:
- `blueprint preview` and `blueprint deploy` serve and publish existing on-disk HTML directly and never shadow it with temporary recompilation. Preview injects live reload (`/__blueprint/events`) and a closed-shadow annotation overlay (`/__blueprint/annotate.js`) in memory only; neither writes to disk or appears in `blueprint deploy` output.
- `blueprint deploy` never compiles on the fly; it publishes the built output on disk (including `dist/index.html` for legacy Vite-bundled projects whose root `index.html` is a `/src/main.*` module stub) and honors Cloudflare-native `.assetsignore`.
- `blueprint build` refuses to overwrite any `index.html` that does not carry an intact `blueprint:stamp` for that Kind, and refuses to overwrite existing `llms.txt` / `llms-full.txt` sidecars when `blueprint:outputs` is absent or hashes differ.

### Kind

The closed project contract:
- `page`: Standalone HTML page (single-file or multi-file with local assets) or adopted Blueprint `<name>.svg` diagram Artifact (`entry: "<name>.svg"`). No build step; the author or agent edits `index.html` or `<name>.svg` directly. Newly scaffolded pages include `<link rel="alternate" type="text/markdown" href="./llms.txt">` and a starter `llms.txt` companion; `blueprint check` validates linked or present `llms.txt` / `llms-full.txt` files and `preview` / `deploy` stage existing companions alongside `index.html` (honoring `.assetsignore`).
- `slides`: 16:9 stage presentation deck compiled from `src/slides.json` and `src/*.html` into a self-contained Reveal.js `index.html` plus companion `llms.txt` and `llms-full.txt` (including speaker notes and `<link rel="alternate" type="text/markdown">` discovery links) for default `index.html` builds.
- `docs`: Searchable Markdown documentation site compiled from `src/docs.json` (or legacy `src/archive.json`) and `src/docs/**/*.md` into `index.html`, `llms.txt`, and `llms-full.txt` (with `<link rel="alternate" type="text/markdown">` discovery links), Go-side GFM rendering, relative `.md` link rewriting, and progressive Mermaid rendering.

Standalone `.svg` diagrams work both as managed `page` Artifacts (`blueprint init <dir|file.svg>`, recorded in `.blueprint.json` so `blueprint list` and `deploy` track them without writing disk `index.html`) and as zero-manifest file-level targets (`blueprint check <file.svg>`, `blueprint preview <file.svg>` with a `Copy for AI` button, `blueprint export <file.svg> --format png|svg|llms`). `blueprint export [target] --format llms [--output <path>]` also exports Markdown `llms.txt` companions for any `page`, `slides`, `docs`, standalone HTML, Markdown, or `.svg` target.

### Theme

A reusable visual-system contract stored in two scopes: project scope (`./.blueprint/themes/<id>/` in the current directory) and user scope (`<themes-dir>/<id>/`). Project-scoped Themes override user-scoped Themes with the same ID and fail closed if invalid. The default user Themes directory is `$BLUEPRINT_CONFIG_DIR/themes/` (or `~/.config/blueprint/themes/`). Set a custom user path with `blueprint theme dir <path>` (stored as `themesDir` in `$BLUEPRINT_CONFIG_DIR/config.json`) or override it per process with `$BLUEPRINT_THEMES_DIR`. Reset to the default with `blueprint theme dir --clear`. `THEME.md` is required. Optional `theme.json` records `id`, SemVer `version`, `description`, `kind`, `mode`, `brand`, and `palettes`. Installed metadata IDs must match the directory ID. Local source directories use the declared ID, with the directory name as a fallback. Missing descriptions and versions fall back to optional YAML frontmatter in `THEME.md`. `THEME.md` frontmatter also accepts an optional JSON `invariants` block (`typography`, `desktopGaps`, `narrowGaps`, `forbiddenSelectors`, `requiredSelectors`) validated by `blueprint theme check` and enforced by `blueprint check --rendered`, keeping `theme.json` compatible with older CLI versions. The Markdown body must remain nonempty. Explicit empty or invalid versions fail validation.

`blueprint theme init <id|dir> [--kind page|slides|docs] [--mode light|dark|both]` creates a local Theme Kit in an empty directory. It writes `THEME.md`, `theme.json` at version `0.1.0`, and `assets/theme.css` inside `@layer theme`. A bare ID creates `./<id>`, never an installed Theme. `blueprint theme check [id|dir]` accepts local directories and discovers both project-scoped (`.blueprint/themes/<id>`) and user-scoped Themes. For bare IDs, project scope takes precedence over user scope, and both take precedence over a local directory. With no argument, it validates all discovered project and user Themes. Both `theme list --json` and `theme check --json` expose `scope` (`project` or `user`), descriptions, and versions.

Browser files belong in `assets/**`. Allowed extensions are `.css`, `.js`, `.mjs`, `.svg`, `.png`, `.jpg`, `.jpeg`, `.webp`, `.avif`, `.gif`, and `.woff2`. CSS must use portable relative asset URLs or fragments. Imports, external URLs, hidden paths, escaping paths, and `</style` escapes fail validation. Saved Themes forbid host `scripts/`, symbolic links, and unknown files or directories. Local checks, packaging, and source installation collect only `THEME.md`, optional `theme.json`, and `assets/**`. They ignore development files outside this set and reject invalid files inside `assets/`. Saved Themes retain support for a local image referenced by `brand.logo` outside `assets/`. Palette contrast validation also compares variables in asset CSS. The CLI never executes Theme code on the host.

`blueprint theme pack [src-dir] [-o file.bptheme]` validates the collected Theme before writing a deterministic Zip with the Go standard library. The source defaults to `.`. The default output in the current directory is `<id>-<version>.bptheme`, or `<id>.bptheme` without a version. Sorted paths, fixed 1980 timestamps, and file mode `0644` produce identical bytes for identical content. Packages contain only `THEME.md`, `theme.json`, and `assets/**`. If the source omits an ID, packing records the directory ID in `theme.json`. Legacy logos outside `assets/` must move into `assets/` before packaging.

`blueprint theme install <file.bptheme|src-dir> [--project] [--force]` validates the complete Theme and portable CSS before writing files. Pass `--project` to install into `./.blueprint/themes/<id>/` in the current directory instead of the user Themes directory. Archive IDs come from internal metadata, never the archive filename. Archives reject unknown entries, directories, links, path traversal, hidden paths, and duplicate or case-colliding paths. Packages allow at most 64 files and 10 MiB of actual expanded content. The archive itself is limited to 10 MiB. Each metadata file is limited to 256 KiB. Installation creates staging files exclusively and rereads the staged Theme before replacement. A changed digest rejects filesystem name aliases. Installation replaces `themes/<id>/` through backup renames, with rollback on replacement failure. Existing Themes require `--force`. A per-ID directory lock rejects concurrent installers and is removed on normal exit. If the process is killed, remove the matching `.install-lock-<id>` directory after making sure that no installer remains active. Both commands support `--json`. Pack reports the archive SHA-256, and install reports the validated Theme content digest.

User Themes apply through `--theme <id>` or a compatible default (`blueprint theme use <id>`). All three Kinds snapshot the Theme into `.blueprint/theme/`. For pages, init copies browser assets into managed `assets/theme/` and records each SHA-256 digest, plus the Theme version, in `.blueprint.json`. New themed pages load `assets/theme/theme.css` before editable `assets/custom.css`. When present, `assets/theme/theme.js` loads with `defer`. For `slides` and `docs`, `blueprint build` compiles `theme.json` palettes, `assets/theme.css` (with relative local Theme assets inlined as data URIs), and optional `assets/theme.js` from `.blueprint/theme/` after `@layer blueprint-runtime` and before unlayered `src/style.css`. Palette variables and base defaults use `@layer theme` so unlayered project CSS wins. Adoption preserves existing HTML and custom CSS. Unthemed pages remain standalone HTML. Pages have no build step. Preview and deploy serve the disk files directly.

`blueprint theme sync [target]` (or `--project`) updates the snapshot and, for pages, managed assets from the saved Theme. It first checks every recorded digest and all files in `assets/theme/`. Modified, missing, linked, or unrecorded files fail before any write, with all conflict paths reported. A clean sync stages the replacement trees, retains backups through the manifest write, and rolls back replacements on an error. It removes obsolete managed assets and never edits `index.html` or `assets/custom.css`. For slides and docs, sync updates the snapshot and requires a subsequent `blueprint build`. Existing manifests without an asset digest table remain supported. Projects with legacy inline deployment credentials must migrate through `blueprint deploy` before sync. Sync does not add or remove HTML links when the set of Theme entry assets changes. The project author owns those links.

The CLI maps `palettes` into zero-specificity (`:where(:root)`) `--bp-*` properties inside `@layer theme`. Legacy token IDs (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain read-only fallbacks that emit base color tokens only when no user Theme with that ID exists, and `blueprint build` prints a stderr notice when a legacy fallback is used.

The executable acceptance path is `go test ./e2e -run 'TestThemeKitLifecycle|TestThemeSyncConflictClosure|TestThemePackageLifecycle'`. These tests isolate configuration with `BLUEPRINT_CONFIG_DIR`, create a local Theme Kit, validate it, initialize a page, sync a saved update, and check conflict rejection. They also cover preservation of adopted HTML and custom CSS. Test directories are disposable and removed by the Go test runner.

The Skill first reads `blueprint theme list --json` and uses validity, Kind compatibility, descriptions, and the default to select a Theme.
A compatible default whose description fits the task is reused. Otherwise, the Skill recommends a fit and requests confirmation when a usable Theme exists.
Explicit Theme choices and one-off external visual references take precedence over this recommendation.
Scroll-snap pitches and executive briefing pages remain `page` Artifacts. Their Skill route uses viewport chapters and presentation navigation.
The report baseline does not constrain their chapter rails or display typography. This route adds no Kind, Preset, compiler chrome, or built-in Theme.

### Visual direction

A requested visual outcome authored directly in project HTML or `src/style.css` without requiring catalog promotion.

### CSS

An implementation mechanism. Compiler-provided runtime shells stay minimal and zero-specificity (`:where(...)`). Project CSS always wins without `!important`.

### Chrome and runtime

Kind-owned navigation and stage scaling (`Reveal.js` for `slides`), Markdown indexing, ranked full-text and heading search (`goldmark` + `archive-runtime.js` for `docs`), and standalone SVG validation/export (`resvg.wasm` via `wazero`). Chrome owns behavior, not brand identity.

### Rendered validation gate

`blueprint check [target]` validates static structure, stamps, snapshots, and build freshness without launching a browser (`rendered: "skipped"` in JSON). `blueprint check [target] --rendered [--json]` runs a pure-Go (`CGO_ENABLED=0`) Chrome DevTools Protocol gate over a local headless Chromium-based browser served from an isolated non-SSE `127.0.0.1` server. Browser resolution checks `$BLUEPRINT_BROWSER` first, then `browser` in `$BLUEPRINT_CONFIG_DIR/config.json` (managed via `blueprint browser [path|--clear]`, with macOS `.app` bundle unwrapping and rejection of automation wrapper CLIs such as `ego-browser`), and finally automatic discovery across Chrome, Chromium, Edge, Brave, Arc, Helium, Vivaldi, Dia, and Ego Lite. The gate blocks unsafe local, private-network, and `file://` probes, evaluates isolated-world DOM and SVG probes across `1280x900` and `375x812` (plus `prefers-color-scheme: dark` when supported) or `1920x1080` across every slide and locale for `slides`, computes contrast in-process with `internal/palette`, and enforces active `THEME.md` frontmatter `invariants`. If no browser or sandbox is available, `--rendered` reports `rendered: "unverified"` and exits non-zero.

## Sources of truth

- Core Kind registry and interfaces: `internal/catalog/`
- Workspace safety (`os.Root`), manifest, index pruning, and user Themes: `internal/workspace/`, `internal/themes/`
- HTML/CSS/SVG validation, stamps, dual-native `llms.txt` extraction, and diagram rendering/export: `internal/htmlkit/`, `internal/llmskit/`, `internal/diagram/`, `internal/svgkit/`
- Pure-Go CDP rendered validation gate and embedded DOM/SVG probes: `internal/render/`
- Live SSE preview, isolated check server, `.assetsignore` staging, and Cloudflare direct upload: `internal/delivery/`
- CLI and TTY workbench: `cmd/blueprint/`, `internal/cli/`, `internal/tui/`
- Embedded Skill and browser runtimes: `embed.go`, `skill/blueprint/`, `assets/`
- System boundary diagram: `docs/architecture/live/blueprint.mmd`
