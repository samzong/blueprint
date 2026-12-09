# blueprint

Blueprint turns a prompt or local source files into a static webpage, slide deck, documentation site, or SVG diagram.
One static Go binary (`blueprint` or `bp`) handles project setup, builds, live preview, PNG export, and Cloudflare Workers publishing.
You can drive Blueprint through an AI coding agent with the bundled Agent Skill or directly from your terminal.
Outputs are plain static files that run without Node.js or external build tools.

## Live examples

Each link below opens a live output published to Cloudflare Workers.
An agent created these outputs from conversational prompts and published them with `blueprint deploy`.
Select any screenshot or title in the table to open the live site.

| Narrative Page | Interactive Briefing | Documentation Site |
| --- | --- | --- |
| [![Lathe pitch](docs/showcase/pitch.png)](https://lathe-ai-native-pitch.samzong.workers.dev/) | [![Blueprint briefing](docs/showcase/briefing.png)](https://blueprint-session-briefing.samzong.workers.dev/) | [![Mosoo docs](docs/showcase/archive.png)](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint briefing](https://blueprint-session-briefing.samzong.workers.dev/) | [Mosoo docs](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · `page` | [Blueprint](https://github.com/samzong/blueprint) · `page` | [Mosoo](https://github.com/langgenius/mosoo) · `docs` |

## Install

Install the `blueprint` binary with Homebrew on macOS or Linux:

```bash
brew tap samzong/tap && brew trust samzong/tap && brew install blueprint
```

Or install from source with Go 1.27 or later:

```bash
go install github.com/samzong/blueprint/cmd/blueprint@latest
```

You can also download a prebuilt archive for macOS, Linux, or Windows from [GitHub Releases](https://github.com/samzong/blueprint/releases).
Compare the archive against `checksums.txt` and put `blueprint` on your `PATH`, with an optional `bp` symlink.

If you use a coding agent, install the bundled Agent Skill after installing the binary:

```bash
blueprint skill install --yes
```

The installer detects supported agents on your machine and leaves unmanaged files untouched.
If automatic detection finds multiple agents or none, pass `--agent <id>` or inspect `blueprint skill install --help`.

## Quick start

You can create new projects through a coding agent or preview existing files directly.
Keep temporary work inside `.local/` and add `.local/` to `.gitignore` inside Git repositories.
Run `bp` with no arguments in an interactive terminal to browse local projects.

### With a coding agent

Paste a plain-language request into your coding agent after installation.
The agent chooses the output format, writes the files, runs `blueprint check`, and opens the preview.
Try one of these prompts in your repository:

- "Use Blueprint to turn this sales CSV into an HTML dashboard in `.local/sales-report` and open the preview."
- "Use Blueprint to draw the architecture of this repository as `.local/system-map/diagram.svg` and export a PNG."
- "Use Blueprint to create a six-slide talk about this project in `.local/project-talk` with speaker notes."
- "Publish `.local/sales-report` with Blueprint and protect it with a password."

### From the terminal

Point `bp` at an existing HTML file, Markdown folder, SVG diagram, or Blueprint project to preview it:

```bash
bp report.html
bp ./docs
bp diagram.svg
```

To start a new HTML project from scratch, initialize, test, and preview a directory:

```bash
blueprint init .local/demo
blueprint check .local/demo
blueprint preview .local/demo --open
```

The preview server listens on `127.0.0.1` and reloads your browser automatically when files change on disk.
Click `Annotate` (or press `Alt+A`) in the preview toolbar to click any element or drag across a region, leave notes, and click `Copy (N)` to paste structured Markdown feedback into your coding agent.
Preview annotations stay in browser memory only and never change files on disk or `blueprint deploy` output.
Press `Ctrl+C` to stop the server, or pass `--port <number>` to pick a fixed port.

## What you can build

An Artifact is a project with a `.blueprint.json` manifest.
A Kind is the format contract for an Artifact.
Blueprint supports three Kinds (`page`, `slides`, and `docs`) plus standalone `.svg` diagram files.

| Target | Init command | What you edit | Build step | Output on disk |
| --- | --- | --- | --- | --- |
| `page` | `blueprint init <dir>` | `index.html`, `llms.txt`, and local assets | None | Static HTML page, companion `llms.txt`, or multi-file folder |
| `slides` | `blueprint init --slides <dir>` | `src/slides.json`, `src/slides.html`, optional `src/style.css`, `src/locales/`, `src/assets/` | `blueprint build <dir>` | Self-contained 16:9 `Reveal.js` `index.html`, `llms.txt`, and `llms-full.txt` |
| `docs` | `blueprint init --docs <dir>` | `src/docs.json`, `src/docs/**/*.md`, optional `src/style.css` | `blueprint build <dir>` | Searchable `index.html`, `llms.txt`, and `llms-full.txt` |
| `<file.svg>` | Optional `blueprint init <file.svg>` | `<file.svg>` | None | Standalone SVG, `Copy for AI` viewer, and exported PNG / `llms.txt` via `blueprint export` |

For `slides` and `docs`, edit the files under `src/` and compile them into static HTML:

```bash
blueprint init --docs .local/handbook
blueprint build .local/handbook
blueprint check .local/handbook
blueprint preview .local/handbook --open
```

For standalone `.svg` diagrams, you do not need a project directory:

```bash
blueprint check diagram.svg
blueprint preview diagram.svg --open
blueprint export diagram.svg --format png
blueprint export diagram.svg --format llms
```

Every Blueprint Artifact can ship pure-static Markdown companions (`llms.txt` and `llms-full.txt`) alongside HTML with `<link rel="alternate" type="text/markdown">` discovery tags so both human readers and AI agents can consume the same site without extra infrastructure.
Run `blueprint export <target> --format llms` to generate or refresh a `llms.txt` companion for any `page`, `slides`, `docs`, HTML, Markdown, or `.svg` target.

Blueprint serves and deploys the files on disk directly and never overwrites hand-edited HTML during preview.
If you edit a compiled `index.html`, `llms.txt`, or `llms-full.txt` by hand, `blueprint build` refuses to overwrite it.
Run `blueprint list` to find all managed Artifacts under the current directory or `--root <path>`.

## Publish to Cloudflare Workers

Blueprint uploads static files directly to Cloudflare Workers Static Assets without `wrangler` or Node.js.
If your Cloudflare account is new, register a `workers.dev` subdomain once in the [Cloudflare dashboard](https://dash.cloudflare.com/?to=/:account/workers-and-pages).
Sign in through your browser, or set `CLOUDFLARE_API_TOKEN` with the `Workers Scripts: Edit` permission for CI:

```bash
blueprint deploy login
blueprint deploy status
```

Inspect the staged files first with `--dry-run`, then publish an Artifact, HTML file, or static directory:

```bash
blueprint deploy .local/demo --dry-run
blueprint deploy .local/demo --name my-report
blueprint deploy ~/Downloads/report.html --no-track
```

Directory uploads honor `.assetsignore`, skip dotfiles and `node_modules`, reject symbolic links, and limit each file to 25 MiB.

### Password protection and cleanup

Pass `--protect` to put HTTP Basic Auth in front of a deployed site:

```bash
blueprint deploy .local/demo --protect
blueprint deploy credentials .local/demo
```

Blueprint generates `viewer` credentials, uploads Worker secrets, and stores the password locally with `0600` permissions outside `.blueprint.json`.
Later deploys of that project keep password protection automatically without printing the password again.
Pass `--protect --rotate-credentials` to issue a new password, `--public` to remove authentication, or `--rm` to delete the Worker:

```bash
blueprint deploy .local/demo --protect --rotate-credentials
blueprint deploy .local/demo --public
blueprint deploy --rm .local/demo
```

## Reuse styles with Themes

A Theme is a reusable visual style across Artifacts.
One Theme directory contains `THEME.md` for design rules, plus optional `theme.json` metadata and `assets/` files for CSS, fonts, images, and scripts.
Themes work across `page`, `slides`, and `docs`, and your own project CSS always overrides Theme styles.

Create, install, and apply a Theme from the terminal:

```bash
blueprint theme init ./my-theme --mode both
blueprint theme check ./my-theme
blueprint theme install ./my-theme
blueprint init .local/report --theme my-theme
```

Pass `--project` to `blueprint theme install` to store a Theme in `./.blueprint/themes/<id>/` for the current directory instead of your user directory.
Run `blueprint theme use my-theme` to set a default Theme.
Run `blueprint theme pack ./my-theme` to package a Theme into a `.bptheme` file.
After you update a Theme, run `blueprint theme sync <dir>` to refresh Theme files without touching your edits.
Read [user-themes.md](skill/blueprint/references/user-themes.md) for the `theme.json` schema, contrast rules, and `blueprint theme dir` storage configuration.

## Development

Building Blueprint from source requires Go 1.27 or later.
Run the full local test suite and build the static binary with `make`:

```bash
make check
```

You can also run the Go commands directly without `make`:

```bash
go vet ./...
go test -race ./...
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ./bin/blueprint ./cmd/blueprint
```

Before contributing changes, read [CONTEXT.md](CONTEXT.md) for product contracts, [AGENTS.md](AGENTS.md) for repository rules, and [blueprint.mmd](docs/architecture/live/blueprint.mmd) for system boundaries.
Blueprint is available under the [MIT License](LICENSE).

## Acknowledgements

Blueprint embeds its compilers, browser runtimes, and diagram renderer into a single zero-CGo Go binary.
You do not need external runtimes on the host machine.
The binary builds on these open-source projects and platforms:

- [tetratelabs/wazero](https://github.com/tetratelabs/wazero) and [resvg](https://github.com/linebender/resvg) for WebAssembly SVG-to-PNG rendering
- [yuin/goldmark](https://github.com/yuin/goldmark) for GitHub Flavored Markdown compilation
- [tdewolff/parse](https://github.com/tdewolff/parse) for CSS and URL lexing
- [Charm](https://charm.land/) (`bubbletea/v2`, `fang/v2`, `huh/v2`, `lipgloss/v2`) for terminal UI
- [kitup](https://github.com/lathe-cli/kitup) for Agent Skill installation
- [Reveal.js](https://revealjs.com/) for 16:9 stage presentations
- [Cloudflare Workers](https://developers.cloudflare.com/workers/) for static asset hosting
