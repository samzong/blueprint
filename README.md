# blueprint

Blueprint turns a conversational brief into a portable Artifact: one managed output project.
The single static Go binary (`blueprint` / `bp`, `CGO_ENABLED=0`) owns scaffolding, compilation, in-process TSX bundling, validation, SSE live preview, PNG export, and Cloudflare deployment.
The embedded Agent Skill guides coding agents through Preset selection, open visual authoring, chart verification, and rendered acceptance.

## Architecture highlights

- Single static binary: Go 1.27 binary with embedded templates, `Reveal.js`, `deck.js`, `resvg.wasm`, and the Agent Skill (`embed.FS`).
- Built-in TSX engine: `app` (`prototype-full`), `prototype-lite`, and `dossier` compile TSX in-process via `esbuild`, map React 19 and bare npm packages (such as `lucide-react` or `recharts`) into a browser `importmap` via `esm.sh`, and load the official Tailwind v4 browser runtime (`@tailwindcss/browser@4` + `@theme inline` `--bp-*` tokens), with local `node_modules` taking precedence when installed.
- Open-aesthetics CSS cascade: every visual Preset ships only a zero-specificity `:where(...)` baseline using `--bp-*` custom properties so project `src/style.css` rules win without `!important`.
- Built-in live preview: `blueprint preview` serves over `127.0.0.1` with `fsnotify` watching and SSE live reload (`/__blueprint/events`), compiling TSX changes on the fly.
- Pure-Go graphics and Markdown: `wazero` with disk-cached AOT `resvg.wasm` renders deterministic PNGs from SVG, and `goldmark` compiles GFM Markdown archives at build time.
- Native Cloudflare upload: `blueprint deploy` uploads assets directly to Cloudflare Workers Static Assets over HTTP/2 via `blueprint deploy login` (OAuth 2.0 PKCE) or `CLOUDFLARE_API_TOKEN`, and removes deployments with `blueprint deploy --rm`.

## Showcase

Open the live Artifact links below to explore selected Preset outputs.

| Pitch | Briefing | Archive |
| --- | --- | --- |
| [![Lathe pitch](docs/showcase/pitch.png)](https://lathe-ai-native-pitch.samzong.workers.dev/) | [![Blueprint briefing](docs/showcase/briefing.png)](https://blueprint-session-briefing.samzong.workers.dev/) | [![Mosoo archive](docs/showcase/archive.png)](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint briefing](https://blueprint-session-briefing.samzong.workers.dev/) | [Mosoo archive](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · `pitch` | [Blueprint](https://github.com/samzong/blueprint) · `briefing` | [Mosoo](https://github.com/langgenius/mosoo) · `archive` |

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

With Node.js 20 or later (minimal zero-dependency npm launcher):

```bash
npx @samzong/blueprint --version
```

You can also install the launcher globally with `npm install -g @samzong/blueprint`.
During `postinstall`, the launcher downloads the matching release archive, checks its SHA-256 digest against `checksums.txt`, or falls back to `blueprint` on `PATH` and `BLUEPRINT_BINARY_PATH`.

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
The agent selects the Preset, writes the source files, and runs the CLI.

- "Use Blueprint to turn the attached sales data into an HTML dashboard in `.local/sales-report`. Show trends and explain the main changes. Open the local preview."
- "Use Blueprint to map this repository's architecture in `.local/system-map`. Trace the actual code, draw the system boundaries, and preview the diagram."
- "Use Blueprint to create a six-slide presentation about this project in `.local/project-talk`. Add speaker notes and open the preview."

For an existing page, ask: "Preview `.local/sales-report` in my browser."
After review, you can ask: "Deploy `.local/sales-report` with password protection."

### From the terminal

Scaffold Presets create starter files in an empty directory: `html`, `app` (`prototype-full`), `prototype-lite`, `progress`, and `dossier`.
`blueprint new` (alias `create`) creates or rebuilds any Preset, and bare `bp <target>` opens live preview directly for managed projects, HTML, TSX, or Markdown.

```bash
blueprint new html .local/demo
blueprint check .local/demo
blueprint preview .local/demo --open
```

For `app` (`prototype-full`), `prototype-lite`, and `dossier`, no `npm install` or `pnpm install` is required:

```bash
blueprint new dossier .local/research
blueprint check .local/research
blueprint preview .local/research --open
```

Preview stays in the foreground until `SIGINT` or `SIGTERM` and reloads the browser over SSE when source files change.
`--open` launches the default browser.
Keep `.local/` ignored in Git when you use it for Artifacts.

Source-compiled Presets compile agent-authored files under `src/`:

| Preset | Required sources | Optional sources |
| --- | --- | --- |
| `architecture` | `src/diagram.svg` | `src/style.css` |
| `pitch` | `src/pitch.json`, `src/sections.html` | `src/style.css`, local images |
| `briefing` | `src/briefing.json`, `src/slides.html` | `src/style.css`, `src/assets/` |
| `slides` | `src/slides.json`, `src/slides.html` (or configured locale HTML) | `src/style.css`, `src/locales/`, `src/assets/` |
| `archive` | `src/archive.json`, `src/docs/**/*.md` | `src/style.css` |

After writing the sources, run `blueprint create <preset> <output>`, `blueprint check <output>`, and `blueprint preview <output> --open`.

## Presets

A Preset defines the Artifact contract.
A Theme defines a reusable visual system within that contract.
See [CONTEXT.md](CONTEXT.md) for canonical terminology and [docs/architecture/live/blueprint.mmd](docs/architecture/live/blueprint.mmd) for system boundaries.

| Preset | Delivery | Summary |
| --- | --- | --- |
| `html` | Static directory | Agent-authored semantic HTML with optional user Theme or [HTML workbench](skill/blueprint/references/html-workbench.md) |
| `architecture` | Single HTML + SVG/PNG export | Agent-authored `src/diagram.svg` wrapped in a review shell with `wazero` `resvg` PNG export |
| `pitch` | Single HTML | Scroll story with open `<section>` authoring, `--bp-*` tokens, `deck.js`, and `src/style.css` |
| `briefing` | Single HTML | Full-screen slide deck with open `<section>` authoring, `--bp-*` tokens, `deck.js`, and `src/style.css` |
| `slides` | Single HTML | `Reveal.js` `1920x1080` presentation with multi-locale switching, speaker notes, and unrestricted `src/style.css` |
| `progress` | Single HTML | Structured project status and decision tracker compiled from `src/progress.json` |
| `archive` | Static directory (`index.html`, `llms.txt`, `llms-full.txt`) | Compile-time `goldmark` GFM Markdown reader with search, relative link checks, and ZIP export |
| `prototype-lite` | Single HTML | Single-entry React 19 TSX compiled in-process by `esbuild` with `esm.sh` `importmap` and Tailwind v4 browser runtime |
| `prototype-full` | Bundled app | Multi-file React 19 + TypeScript app (`app` alias) compiled in-process with `esm.sh` `importmap` and Tailwind v4 browser runtime |
| `dossier` | Bundled app | Maintained multi-section React 19 + TypeScript research report compiled in-process with `esm.sh` `importmap` and Tailwind v4 browser runtime |

For `architecture`, export the canonical SVG or a rasterized PNG directly from the CLI:

```bash
blueprint export .local/system-map --format svg
blueprint export .local/system-map --format png
```

### Universal user Themes (`STYLE.md`)

User Themes work across all eight visual Presets: `html`, `prototype-lite`, `prototype-full`, `dossier`, `slides`, `pitch`, `briefing`, and `archive`.
Store user Themes under `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`).
Only `STYLE.md` is required.
Optional `theme.json` declares `preset`, `mode`, `description`, `palettes`, and local `brand` metadata.
See [user Themes](skill/blueprint/references/user-themes.md) for the schema and contrast rules.

```bash
blueprint theme list
blueprint theme check my-theme
blueprint theme use my-theme
blueprint create slides .local/talk --theme my-theme
blueprint create dossier .local/research --theme my-theme
blueprint create html .local/plain --no-theme
blueprint theme use --clear
```

Applying a Theme snapshots controlled files into `<output>/.blueprint/theme/` and records its ID and SHA-256 digest in `.blueprint.json`.
Legacy built-in names (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain accepted as optional `--bp-*` token presets for backward compatibility.
Blueprint loads user Themes only from the user configuration directory, never from project repositories.

### Acceptance and chart screening

`blueprint check` proves structure and source freshness, not visual quality or factual freshness.
Before delivering `html`, `prototype-lite`, or `prototype-full`, the agent follows [rendered acceptance](skill/blueprint/references/rendered-acceptance.md).
For charts, the agent follows [chart method](skill/blueprint/references/chart-method.md) and [chart verification](skill/blueprint/references/chart-verification.md) and runs numeric palette screening:

```bash
blueprint palette check '#243078,#c07818,#1890f0,#903018,#606090' --mode light --json
```

Use `--kind sequential|diverging|status|mark|text` and `--surface '#hex'` for the actual color role and surface.
`FAIL` exits nonzero.

## Preview and discover existing Artifacts

`blueprint list` discovers managed projects in parallel under the current directory and shows deployment protection, active user Theme, and last update time.
Use `--root <path>` for another directory, `--deployed` for deployment records, and `--json` for machine-readable output.

`blueprint preview <file.html> --open` isolates an unmanaged single file in a temporary directory so sibling files stay hidden unless you pass a safe `--root <dir>`.
`--root` rejects broad directories such as `$HOME`, `/`, and `~/Downloads`.

## Deploy

Sign in interactively with `blueprint deploy login` (check with `blueprint deploy status`, sign out with `blueprint deploy logout`), or set `CLOUDFLARE_API_TOKEN` with the `Workers Scripts: Edit` permission for CI and non-interactive shells.
Blueprint uploads static assets directly to Cloudflare Workers Static Assets over HTTP/2 using SHA-256 bucket deduplication, and removes published Workers with `blueprint deploy --rm [target]`.
New Cloudflare accounts also need a one-time `workers.dev` subdomain registration in the [Cloudflare dashboard](https://dash.cloudflare.com/?to=/:account/workers-and-pages).

After reviewing the preview, deploy an explicit target:

```bash
blueprint deploy .local/demo --name repo-task
blueprint deploy .local/research
blueprint deploy ~/Downloads/artifact.html
blueprint deploy ./exported-site --no-track
blueprint deploy --project demo
```

Managed projects publish their built output (including in-process bundled `prototype-full` and `dossier` apps), verify the HTTPS URL, and record the deployment in `.blueprint.json`.
Directory deployment blocks broad paths, skips dotfiles and `node_modules`, rejects symbolic links, and limits each asset to 25 MiB.

### Password protection

Use `blueprint deploy <target> --protect` to enable HTTP basic authentication.
Blueprint creates `viewer` credentials, stores Worker secrets, and saves credentials locally with permissions `0600` in `$BLUEPRINT_STATE_DIR/credentials.json` or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json`, keyed by `${accountId}:${workerName}`.
`.blueprint.json` records only `protected: true`.

Redeploy inherits `deployment.protected: true` or stored credentials without printing the password again.
Run `blueprint credentials <target>` (or `--name <worker>`) to inspect stored credentials offline.
Pass `--protect --rotate-credentials` to issue a new password, or `--public` to remove HTTP basic authentication and delete stored credentials.

## Development

Requires Go 1.27 or later (and Node.js 20 or later for npm launcher tests):

```bash
go vet ./...
go test -race ./...
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ./blueprint ./cmd/blueprint
node --test ./npm/test/launcher.test.mjs
```

## Acknowledgements

- [evanw/esbuild](https://github.com/evanw/esbuild) for in-process TSX/CSS bundling
- [tetratelabs/wazero](https://github.com/tetratelabs/wazero) and [resvg](https://github.com/linebender/resvg) for zero-CGo SVG-to-PNG rendering
- [yuin/goldmark](https://github.com/yuin/goldmark) for compile-time GFM Markdown rendering
- [tdewolff/parse](https://github.com/tdewolff/parse) for zero-allocation CSS and URL lexing
- [a-h/templ](https://github.com/a-h/templ) for type-safe Go HTML templates
- [Charm](https://charm.land/) (`bubbletea/v2`, `fang/v2`, `huh/v2`, `lipgloss/v2`) for CLI and TUI UX
- [kitup](https://github.com/lathe-cli/kitup) for Agent Skill installation
- [Reveal.js](https://revealjs.com/) for stage presentations
- [Cloudflare Workers](https://developers.cloudflare.com/workers/) for static asset deployment

## License

[MIT](LICENSE)
