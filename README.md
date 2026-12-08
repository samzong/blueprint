# blueprint

Blueprint turns a conversational brief into a portable static Artifact: one managed output project or standalone file.
The single static Go binary (`blueprint` / `bp`, `CGO_ENABLED=0`) owns scaffolding, compilation, validation, SSE live preview, SVG/PNG export, and Cloudflare deployment.
The embedded Agent Skill guides coding agents through Kind selection, open visual authoring, chart verification, and rendered acceptance.

## Architecture highlights

- Single static binary: Go 1.27 binary with embedded templates, `Reveal.js`, `archive-runtime.js`, `resvg.wasm`, and the Agent Skill (`embed.FS`).
- Closed three-Kind model: `page` (standalone HTML), `slides` (16:9 Reveal.js stage deck), and `docs` (searchable GFM + Mermaid documentation site), plus file-level `.svg` diagram validation, preview, and PNG/SVG export.
- Sacred `index.html` ownership: `blueprint preview` and `blueprint deploy` serve and publish on-disk HTML as-is without recompiling over it; `blueprint build` refuses to overwrite any non-stamped or hand-edited `index.html` or modified `llms*.txt` sidecar.
- Open-aesthetics CSS cascade: compiled Kinds ship only a zero-specificity `:where(...)` baseline using `--bp-*` custom properties so project `src/style.css` rules win without `!important`.
- Built-in live preview: `blueprint preview` (or bare `bp <target>`) serves over `127.0.0.1` with `fsnotify` watching and SSE live reload (`/__blueprint/events`).
- Pure-Go graphics and Markdown: `wazero` with disk-cached AOT `resvg.wasm` renders deterministic PNGs from SVG, and `goldmark` compiles GFM Markdown and rewrites internal `.md` links at build time.
- Native Cloudflare upload: `blueprint deploy` stages assets with Cloudflare-native `.assetsignore` support, supports `--dry-run [--json]`, uploads directly to Cloudflare Workers Static Assets over HTTP/2 via `blueprint deploy login` (OAuth 2.0 PKCE) or `CLOUDFLARE_API_TOKEN`, and removes deployments with `blueprint deploy --rm`.

## Showcase

Open the live Artifact links below to explore selected outputs.

| Narrative Page | Interactive Briefing | Documentation Site |
| --- | --- | --- |
| [![Lathe pitch](docs/showcase/pitch.png)](https://lathe-ai-native-pitch.samzong.workers.dev/) | [![Blueprint briefing](docs/showcase/briefing.png)](https://blueprint-session-briefing.samzong.workers.dev/) | [![Mosoo docs](docs/showcase/archive.png)](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint briefing](https://blueprint-session-briefing.samzong.workers.dev/) | [Mosoo docs](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · `page` | [Blueprint](https://github.com/samzong/blueprint) · `page` | [Mosoo](https://github.com/langgenius/mosoo) · `docs` |

## Install

With Homebrew:

```bash
brew tap samzong/tap && brew trust samzong/tap && brew install blueprint
```

With Go 1.27 or later:

```bash
go install github.com/samzong/blueprint/cmd/blueprint@latest
```

From GitHub Releases: download the `tar.gz` or `zip` archive for `darwin`, `linux`, or `windows` (`amd64` or `arm64`), verify it against `checksums.txt`, and place `blueprint` on your `PATH` (optionally symlinking `bp` to `blueprint`).

Install the embedded Agent Skill for your coding agent:

```bash
blueprint skill install --yes
blueprint --version
blueprint --help
```

The installer detects supported agents and protects unmanaged files from overwrite.
If it cannot select an agent automatically, pass `--agent <id>`.
Run `blueprint skill install --help` for scope, dry-run, and force flags.

## Quick start

### With a coding agent

After installation, paste one of these requests into your coding agent.
The agent selects the Kind, writes the source files, and runs the CLI.

- "Use Blueprint to turn the attached sales data into an HTML dashboard in `.local/sales-report`. Show trends and explain the main changes. Open the local preview."
- "Use Blueprint to draw this repository's architecture diagram as `.local/system-map/diagram.svg`, validate it, and export a PNG."
- "Use Blueprint to create a six-slide presentation about this project in `.local/project-talk`. Add speaker notes and open the preview."

For an existing page, ask: "Preview `.local/sales-report` in my browser."
After review, you can ask: "Deploy `.local/sales-report` with password protection."

### From the terminal

`blueprint init` (alias `new`) creates or adopts an Artifact, `blueprint build` compiles `slides` or `docs` from `src/`, and bare `bp <target>` opens live preview directly for managed projects, HTML, Markdown, or `.svg` diagrams.

```bash
blueprint init .local/demo
blueprint check .local/demo
blueprint preview .local/demo --open
```

Preview stays in the foreground until `SIGINT` or `SIGTERM` and reloads the browser over SSE when files change.
`--open` launches the default browser.
Keep `.local/` ignored in Git when you use it for Artifacts.

Compilable Kinds compile agent-authored files under `src/`:

| Kind | Init flag | Required sources | Optional sources |
| --- | --- | --- | --- |
| `slides` | `blueprint init --slides <dir>` | `src/slides.json`, `src/slides.html` (or configured locale HTML) | `src/style.css`, `src/locales/`, `src/assets/` |
| `docs` | `blueprint init --docs <dir>` | `src/docs.json` (or legacy `src/archive.json`), `src/docs/**/*.md` | `src/style.css` |

After writing sources under `src/`, run `blueprint build <dir>`, `blueprint check <dir>`, and `blueprint preview <dir> --open`.

## Kinds and SVG diagrams

A Kind defines the project contract.
A Theme defines a reusable visual system within that contract.
See [CONTEXT.md](CONTEXT.md) for canonical terminology and [docs/architecture/live/blueprint.mmd](docs/architecture/live/blueprint.mmd) for system boundaries.

| Target | Delivery | Summary |
| --- | --- | --- |
| `page` | Static HTML (single-file or directory) | Agent-authored semantic HTML (dashboards, reports, explainers, scroll stories, interactive concepts) with optional user Theme or [HTML baseline](skill/blueprint/references/html-baseline.md) |
| `slides` | Single HTML | `Reveal.js` `1920x1080` stage presentation with multi-locale switching, speaker notes, and unrestricted `src/style.css` |
| `docs` | Static bundle (`index.html`, `llms.txt`, `llms-full.txt`) | Go-compiled `goldmark` GFM Markdown documentation site with search, rewritten internal `.md` links, lazy Mermaid diagrams, and ZIP export |
| `<file.svg>` | Standalone SVG + PNG export | File-level diagram validation (`blueprint check`), isolated viewer (`blueprint preview`), and `wazero` `resvg` PNG/SVG export (`blueprint export`) |

For any Blueprint SVG diagram (or legacy directory with `src/diagram.svg`):

```bash
blueprint check diagram.svg
blueprint preview diagram.svg --open
blueprint export diagram.svg --format png
```

### Universal user Themes (`THEME.md`)

User Themes work across all three Kinds: `page`, `slides`, and `docs`.
Themes support two scopes: project scope under `./.blueprint/themes/<id>/` in the current directory, and user scope under the active user Themes directory.
Project-scoped Themes override user-scoped Themes with the same ID.
The default user Themes directory is `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (`~/.config/blueprint/themes/<id>/`).
Change the user Themes directory with `blueprint theme dir <path>` (saved as `themesDir` in `config.json`), or override it per process with `$BLUEPRINT_THEMES_DIR`.
Reset to the default location with `blueprint theme dir --clear`.
Only `THEME.md` is required.
A Theme Kit adds optional `theme.json` with `id`, SemVer `version`, `description`, `kind`, `mode`, `palettes`, and local `brand` metadata.
Browser CSS, JavaScript, images, and fonts belong in `assets/**`. Metadata can fall back to YAML frontmatter in `THEME.md`.
See [user Themes](skill/blueprint/references/user-themes.md) for the schema and contrast rules.

```bash
blueprint theme dir
blueprint theme dir ~/my-themes
blueprint theme init ./my-theme --kind page --mode both
blueprint theme check ./my-theme --json
blueprint theme pack ./my-theme -o my-theme.bptheme
blueprint theme install my-theme.bptheme
blueprint theme install my-theme.bptheme --project
blueprint theme list --json
blueprint theme check my-theme
blueprint theme use my-theme
blueprint init .local/report --theme my-theme
blueprint theme sync .local/report
blueprint init .local/plain --no-theme
blueprint theme use --clear
blueprint theme dir --clear
```

Applying a Theme snapshots controlled files into `<output>/.blueprint/theme/`, records its ID, version, and SHA-256 digest in `.blueprint.json`, and maps `theme.json` `palettes` into zero-specificity `--bp-*` custom properties across `slides` and `docs`.
For pages, init exports managed `assets/theme/**`, links `theme.css` and optional deferred `theme.js`, and creates editable `assets/custom.css`.
Reusable styles use `@layer theme`, so unlayered custom CSS wins without `!important`.
`theme sync` rejects managed-file conflicts before writing and preserves `index.html` and `assets/custom.css` byte for byte.
For `slides` and `docs`, run `blueprint build` after sync.
`theme pack` writes deterministic `.bptheme` archives. `theme install` resolves internal IDs and requires `--force` to replace an installed Theme.

The Skill reads installed descriptions first. It reuses a fitting compatible default or recommends a Theme and asks for confirmation.
Scroll-snap pitches and briefing pages follow [pitch pages](skill/blueprint/references/pitch-page.md), with chapter navigation and display typography.
Ordinary unthemed reports and dashboards follow the HTML baseline.

Blueprint loads user Themes only from the user configuration directory via `--theme` or a compatible default Theme, never from untrusted project repositories.

### Acceptance and chart screening

`blueprint check` proves structure and source freshness, not visual quality or factual freshness.
Before delivering `page`, the agent follows [rendered acceptance](skill/blueprint/references/rendered-acceptance.md).
For charts, the agent follows [chart method](skill/blueprint/references/chart-method.md) and [chart verification](skill/blueprint/references/chart-verification.md) and runs numeric palette screening:

```bash
blueprint palette check '#243078,#c07818,#1890f0,#903018,#606090' --mode light --json
```

Use `--kind sequential|diverging|status|mark|text` and `--surface '#hex'` for the actual color role and surface.
`FAIL` exits nonzero.

## Preview and discover existing Artifacts

`blueprint list` discovers managed projects in parallel under the current directory and shows deployment protection, active user Theme, and last update time.
Existing `.blueprint.json` files (`schemaVersion: 1`) from earlier Blueprint versions remain readable and deployable with zero migration.
Use `--root <path>` for another directory, `--deployed` for deployment records, and `--json` for machine-readable output.

`blueprint preview <file.html> --open` isolates an unmanaged single file in a temporary directory so sibling files stay hidden unless you pass a safe `--root <dir>`.
`--root` rejects broad directories such as `$HOME`, `/`, and `~/Downloads`.
For managed Artifacts, `blueprint preview` and `blueprint deploy` serve and publish existing pre-0.4, custom, or hand-edited `index.html` files as-is without recompiling `src/` over them.

## Deploy

Sign in interactively with `blueprint deploy login` (check with `blueprint deploy status`, sign out with `blueprint deploy logout`), or set `CLOUDFLARE_API_TOKEN` with the `Workers Scripts: Edit` permission for CI and non-interactive shells.
Inspect staged files offline first with `blueprint deploy <target> --dry-run --json`.
Blueprint uploads static assets directly to Cloudflare Workers Static Assets over HTTP/2 using SHA-256 bucket deduplication, and removes published Workers with `blueprint deploy --rm [target]`.
New Cloudflare accounts also need a one-time `workers.dev` subdomain registration in the [Cloudflare dashboard](https://dash.cloudflare.com/?to=/:account/workers-and-pages).

After reviewing the preview, deploy an explicit target:

```bash
blueprint deploy .local/demo --dry-run --json
blueprint deploy .local/demo --name repo-task
blueprint deploy ~/Downloads/artifact.html
blueprint deploy ./exported-site --no-track
blueprint deploy --project demo
```

Managed projects publish their built output on disk, verify the HTTPS URL, and record the deployment in `.blueprint.json`.
Self-contained single-file HTML entries stage only `index.html` (plus `llms.txt` / `llms-full.txt` for `docs`). Multi-file directory deployments honor `.assetsignore`, skip dotfiles, `node_modules`, and unreferenced `src/`, reject symbolic links, limit each asset to 25 MiB, and block broad paths.

### Password protection

Use `blueprint deploy <target> --protect` to enable HTTP basic authentication.
Blueprint creates `viewer` credentials, stores Worker secrets, and saves credentials locally with permissions `0600` in `$BLUEPRINT_STATE_DIR/credentials.json` or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json`, keyed by `${accountId}:${workerName}`.
`.blueprint.json` records only `protected: true`.

Redeploy inherits `deployment.protected: true` or stored credentials without printing the password again.
Run `blueprint credentials <target>` (or `--name <worker>`) to inspect stored credentials offline.
Pass `--protect --rotate-credentials` to issue a new password, or `--public` to remove HTTP basic authentication and delete stored credentials.

## Development

Requires Go 1.27 or later:

```bash
go vet ./...
go test -race ./...
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ./blueprint ./cmd/blueprint
```

## Acknowledgements

- [tetratelabs/wazero](https://github.com/tetratelabs/wazero) and [resvg](https://github.com/linebender/resvg) for zero-CGo SVG-to-PNG rendering
- [yuin/goldmark](https://github.com/yuin/goldmark) for compile-time GFM Markdown rendering
- [tdewolff/parse](https://github.com/tdewolff/parse) for zero-allocation CSS and URL lexing
- [Charm](https://charm.land/) (`bubbletea/v2`, `fang/v2`, `huh/v2`, `lipgloss/v2`) for CLI and TUI UX
- [kitup](https://github.com/lathe-cli/kitup) for Agent Skill installation
- [Reveal.js](https://revealjs.com/) for stage presentations
- [Cloudflare Workers](https://developers.cloudflare.com/workers/) for static asset deployment

## License

[MIT](LICENSE)
