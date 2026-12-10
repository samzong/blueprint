# Blueprint Context

## Product model

Blueprint turns a conversational brief or local source files into a portable static Artifact: a managed HTML page, a managed or standalone `.svg` diagram, or a zero-manifest Markdown file or folder. There is no project Kind abstraction and no `blueprint build` step. Aesthetics and specialized browser runtimes (such as 16:9 Reveal.js stage presentations) belong to the authoring agent, project-local CSS, or user-saved Themes (`THEME.md` + `assets/**`) rather than built-in CLI compilers.

## Canonical terminology

### Artifact

One managed output project created or adopted through Blueprint. Its `.blueprint.json` (`schemaVersion: 1`) records identity (`projectId`, `name`), entry point (`entry`, either `index.html` or `<name>.svg`), last verified CLI version (`createdWith`), optional Theme synchronization record (`theme`), and latest verified deployment (`deployment`).

Blueprint treats on-disk `index.html` as sacred:
- `blueprint init` never overwrites existing files. On an existing directory with `index.html` or a Blueprint `<name>.svg` diagram, `blueprint init <dir>` adopts it untouched and writes `.blueprint.json` so `blueprint list` discovers it.
- `blueprint preview` and `blueprint deploy` serve and publish existing on-disk HTML directly and never shadow it with temporary recompilation. Preview injects live reload (`/__blueprint/events`) and a closed-shadow annotation overlay (`/__blueprint/annotate.js`) in memory only; neither writes to disk or appears in `blueprint deploy` output. Preview skips `annotate.js` on `?receiver` (Reveal.js Speaker View popup iframes) and skips both live reload and `annotate.js` on `?print-pdf`.
- `blueprint deploy` never compiles HTML Artifacts on the fly; it publishes the files on disk (including `dist/index.html` for legacy Vite-bundled projects whose root `index.html` is a `/src/main.*` module stub) and honors Cloudflare-native `.assetsignore`. For unmanaged Markdown files or directories, `blueprint deploy` renders Markdown into an ephemeral staging directory and uploads it without writing `.blueprint.json` into the Markdown source folder.

Newly scaffolded HTML Artifacts include `<link rel="alternate" type="text/markdown" href="./llms.txt">` and a starter `llms.txt` companion. `blueprint check` validates linked or present `llms.txt` / `llms-full.txt` files and `preview` / `deploy` stage existing companions alongside `index.html` (honoring `.assetsignore`). `blueprint export [target] --format llms [--output <path>]` generates or refreshes `llms.txt` for any HTML Artifact (including Reveal.js decks with `<aside class="notes">` and `<template data-slides-lang="...">` alternate locales), standalone HTML file, Markdown file or directory, or `.svg` diagram.

### Zero-manifest targets

Blueprint operates directly on local files without requiring `.blueprint.json`:
- Standalone `.html` files: `check`, `preview`, `export --format llms`, and `deploy`.
- Standalone `.svg` diagrams (`data-blueprint-diagram="true"`): `check`, `preview` (isolated in-memory viewer with a `Copy for AI` button), `export --format png|svg|llms`, or optional `blueprint init <dir|file.svg>` to track in `.blueprint.json` without writing disk `index.html`.
- Markdown `.md` files and directories: `check`, `preview`, `export --format llms`, and `deploy` via `internal/markdown` (Go-side `goldmark` GFM rendering, relative `.md` link verification and rewriting, ranked full-text search via `archive-runtime.js`, progressive Mermaid rendering, and `llms.txt` / `llms-full.txt` generation).

### Theme

A reusable visual-system and browser-runtime contract stored in two scopes: project scope (`./.blueprint/themes/<id>/` in the current directory) and user scope (`<themes-dir>/<id>/`). Project-scoped Themes override user-scoped Themes with the same ID and fail closed if invalid. The default user Themes directory is `$BLUEPRINT_CONFIG_DIR/themes/` (or `~/.config/blueprint/themes/`). Set a custom user path with `blueprint theme dir <path>` (stored as `themesDir` in `$BLUEPRINT_CONFIG_DIR/config.json`) or override it per process with `$BLUEPRINT_THEMES_DIR`. Reset to the default with `blueprint theme dir --clear`. `THEME.md` is required. Optional `theme.json` records `id`, SemVer `version`, `description`, `mode`, `brand`, and `palettes`. Installed metadata IDs must match the directory ID. Local source directories use the declared ID, with the directory name as a fallback. Missing descriptions and versions fall back to optional YAML frontmatter in `THEME.md`. `THEME.md` frontmatter also accepts an optional JSON `invariants` block (`typography`, `desktopGaps`, `narrowGaps`, `forbiddenSelectors`, `requiredSelectors`) validated by `blueprint theme check` and enforced by `blueprint check --rendered`. The Markdown body must remain nonempty. Explicit empty or invalid versions fail validation.

`blueprint theme init <id|dir> [--mode light|dark|both]` creates a local Theme Kit in an empty directory. It writes `THEME.md`, `theme.json` at version `0.1.0`, and `assets/theme.css` inside `@layer theme`. A bare ID creates `./<id>`, never an installed Theme. `blueprint theme check [id|dir]` accepts local directories and discovers both project-scoped (`.blueprint/themes/<id>`) and user-scoped Themes. For bare IDs, project scope takes precedence over user scope, and both take precedence over a local directory. With no argument, it validates all discovered project and user Themes. Both `theme list --json` and `theme check --json` expose `scope` (`project` or `user`), descriptions, and versions.

Browser files belong in `assets/**`. Allowed extensions are `.css`, `.js`, `.mjs`, `.svg`, `.png`, `.jpg`, `.jpeg`, `.webp`, `.avif`, `.gif`, and `.woff2`. CSS must use portable relative asset URLs or fragments. Imports, external URLs, hidden paths, escaping paths, and `</style` escapes fail validation. Saved Themes forbid host `scripts/`, symbolic links, and unknown files or directories. Local checks, packaging, and source installation collect only `THEME.md`, optional `theme.json`, and `assets/**`. They ignore development files outside this set and reject invalid files inside `assets/`. Saved Themes retain support for a local image referenced by `brand.logo` outside `assets/`. Palette contrast validation also compares variables in asset CSS. The CLI never executes Theme code on the host.

`blueprint theme pack [src-dir] [-o file.bptheme]` validates the collected Theme before writing a deterministic Zip with the Go standard library. The source defaults to `.`. The default output in the current directory is `<id>-<version>.bptheme`, or `<id>.bptheme` without a version. Sorted paths, fixed 1980 timestamps, and file mode `0644` produce identical bytes for identical content. Packages contain only `THEME.md`, `theme.json`, and `assets/**`. If the source omits an ID, packing records the directory ID in `theme.json`. Legacy logos outside `assets/` must move into `assets/` before packaging.

`blueprint theme install <file.bptheme|url.bptheme|src-dir> [--project] [--force]` validates the complete Theme and portable CSS before writing files. Remote `.bptheme` URLs require `https://`, or `http://` on `localhost` or a loopback address. Downloads reject user credentials, HTTPS-to-HTTP downgrades, and redirects from non-loopback hosts to loopback addresses. Blueprint reads remote archives in memory up to the 10 MiB limit before archive validation. Pass `--project` to install into `./.blueprint/themes/<id>/` in the current directory instead of the user Themes directory. Archive IDs come from internal metadata, never the archive filename or URL path. Archives reject unknown entries, directories, links, path traversal, hidden paths, and duplicate or case-colliding paths. Packages allow at most 64 files and 10 MiB of actual expanded content. The archive itself is limited to 10 MiB. Each metadata file is limited to 256 KiB. Installation creates staging files exclusively and rereads the staged Theme before replacement. A changed digest rejects filesystem name aliases. Installation replaces `themes/<id>/` through backup renames, with rollback on replacement failure. Existing Themes require `--force`. A per-ID directory lock rejects concurrent installers and is removed on normal exit. If the process is killed, remove the matching `.install-lock-<id>` directory after making sure that no installer remains active. Both commands support `--json`. Pack reports the archive SHA-256, and install reports the validated Theme content digest.

User Themes apply through `--theme <id>` or the configured default (`blueprint theme use <id>`). Init copies only browser assets into `assets/theme/`. It records the selected source (`user` or `project`), ID, version, complete Theme digest, and per-file asset digests in `.blueprint.json`. Project sources also record `sourceRoot`, a relative ancestor path from the Artifact to the project Theme library owner. This keeps source selection stable across working directories without storing machine-specific absolute paths. Existing records without a source retain scoped resolution until their next successful sync. New Artifacts do not contain `.blueprint/theme/` or a `.bptheme` archive.

New themed Artifacts declare `@layer runtime, theme;`, load `assets/theme/theme.css` before editable `assets/custom.css`, and load `assets/theme/theme.js` with `defer` when present. Runtime stylesheets use `@layer runtime` and Theme rules use `@layer theme`, so unlayered custom CSS wins. Adoption preserves existing HTML and custom CSS. Unthemed Artifacts remain standalone HTML.

Preview, deploy, static checks, and exports use the existing project files without requiring a Theme snapshot or installed Theme. Rendered checks load the recorded library source only when its content digest matches the last successful synchronization. Matching Themes provide invariants, palette tokens, and color modes. Missing, invalid, or changed library Themes leave generic rendered checks active and report `themeInvariants: "unverified"` with the reason. They never substitute another source or silently apply new Theme rules. Generic rendered success does not prove Theme-specific acceptance.

`blueprint theme sync [target]` (or `--project`) updates managed `assets/theme/**` from the recorded library source. It checks every recorded digest and all managed files before writing. Modified, missing, linked, or unrecorded files fail with conflict paths. A clean sync stages the replacement, retains backups through the manifest write, removes obsolete assets, and rolls back on an error. It preserves `index.html` and `assets/custom.css` byte for byte. Theme resource updates do not adapt authored HTML or change its asset links.

Sync also migrates legacy Artifacts, even when the Theme version stays unchanged. It validates any legacy `.blueprint/theme/` against the recorded Theme digest before removing it in the same replacement transaction. Modified snapshots, unknown files, and links stop migration without discarding author data. A valid legacy snapshot supplies missing asset digests. Sync preserves `.blueprint/themes/` and other metadata, and removes the parent `.blueprint/` only when empty. Applying an explicit Theme to an Artifact with a legacy snapshot first requires this sync migration. Ordinary preview and checks never remove legacy files. Projects with legacy inline deployment credentials must migrate through `blueprint deploy` before sync.

The executable acceptance path is `go test ./e2e -run 'TestThemeKitLifecycle|TestThemeSyncConflictClosure|TestThemeLibraryMigration|TestThemeSourceStaysPinned|TestThemePackageLifecycle'`. These tests isolate configuration with `BLUEPRINT_CONFIG_DIR`, create a local Theme Kit, validate it, initialize an Artifact, sync a saved update, and check conflict rejection. They also cover source pinning, legacy cleanup, migration conflicts, and preservation of adopted HTML and custom CSS. Test directories are disposable and removed by the Go test runner.

The Skill first reads `blueprint theme list --json` and uses validity, descriptions, and the default to select a Theme.
A valid default whose description fits the task is reused. Otherwise, the Skill recommends a fit and requests confirmation when a usable Theme exists.
Explicit Theme choices and one-off external visual references take precedence over this recommendation.
Scroll-snap pitches, executive briefing pages, and Reveal.js stage presentations are all HTML Artifacts with no build step. Stage presentations use a presentation Theme (such as `stage` bundling Reveal.js in `assets/theme/`) and direct HTML `<div class="reveal"><div class="slides"><section>...</section></div></div>` authoring.

### Visual direction

A requested visual outcome authored directly in project HTML or `assets/custom.css` without requiring Theme promotion.

### CSS

An implementation mechanism. Starter stylesheets declare `@layer runtime, theme;` and zero-specificity (`:where(...)`) `--bp-*` tokens. Unlayered project CSS always wins without `!important`.

### Chrome and runtime

Built-in CLI runtimes stay limited to zero-manifest Markdown search and navigation (`goldmark` + `archive-runtime.js` in `internal/markdown/`), standalone SVG validation/export (`resvg.wasm` via `wazero`), and in-memory preview live reload / annotation overlay (`internal/delivery/`). Specialized presentation runtimes such as Reveal.js live as static browser assets inside user Themes (`assets/theme/`). Chrome owns behavior, not brand identity.

### Rendered validation gate

`blueprint check [target]` validates static HTML/SVG/Markdown structure without requiring an installed Theme or launching a browser (`rendered: "skipped"` in JSON). `blueprint check [target] --rendered [--json]` runs a pure-Go (`CGO_ENABLED=0`) Chrome DevTools Protocol gate over a local headless Chromium-based browser served from an isolated non-SSE `127.0.0.1` server. Blueprint automatically discovers the operating system's default HTTP/HTTPS browser when it is Chromium-based, or falls back to an installed native Chromium-based browser (excluding Electron apps) with zero manual configuration. The gate blocks unsafe local, private-network, and `file://` probes, evaluates isolated-world DOM and SVG probes across `1280x900` and `375x812` (plus `prefers-color-scheme: dark` when supported), computes contrast in-process with `internal/palette`, and enforces active `THEME.md` frontmatter `invariants`. When the loaded DOM contains `.reveal .slides`, the gate automatically switches to `1920x1080` stage validation across every slide, fragment, and `<template data-slides-lang>` locale, failing closed if `Reveal.isReady()` does not become true within 5 seconds. If no local Chromium-based browser or sandbox is available, `--rendered` reports `rendered: "unverified"` and exits non-zero.

## Sources of truth

- Workspace safety (`os.Root`), manifest, index pruning, and user Themes: `internal/workspace/`, `internal/themes/`
- HTML starter scaffold, HTML/CSS/SVG validation, Markdown staging, dual-native `llms.txt` extraction, and diagram rendering/export: `internal/htmlsite/`, `internal/htmlkit/`, `internal/markdown/`, `internal/llmskit/`, `internal/diagram/`, `internal/svgkit/`
- Pure-Go CDP rendered validation gate and embedded DOM/SVG probes: `internal/render/`
- Live SSE preview, isolated check server, `.assetsignore` staging, and Cloudflare direct upload: `internal/delivery/`
- CLI and TTY workbench: `cmd/blueprint/`, `internal/cli/`, `internal/tui/`
- Embedded Skill and Markdown runtime assets: `embed.go`, `skill/blueprint/`, `internal/markdown/`
- System boundary diagram: `docs/architecture/live/blueprint.mmd`
