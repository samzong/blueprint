# blueprint

Blueprint turns a prompt or local source files into a static webpage, stage presentation deck, Markdown documentation site, or SVG diagram.
One static Go binary (`blueprint` or `bp`) handles project setup, validation, live preview, PNG and `llms.txt` export, and Cloudflare Workers publishing with zero build step.
You can drive Blueprint through an AI coding agent with the bundled Agent Skill or directly from your terminal.
Outputs are plain static files that run without Node.js or external build tools.

## Live examples

Each link below opens a live output published to Cloudflare Workers.
An agent created these outputs from conversational prompts and published them with `blueprint deploy`.
Select any screenshot or title in the table to open the live site.

| Narrative Page | Product Overview | Documentation Site |
| --- | --- | --- |
| [![Lathe pitch](docs/showcase/pitch.png)](https://lathe-ai-native-pitch.samzong.workers.dev/) | [![Blueprint overview](docs/showcase/briefing.png)](https://blueprint-overview.samzong.workers.dev/) | [![Mosoo docs](docs/showcase/archive.png)](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint overview](https://blueprint-overview.samzong.workers.dev/) | [Mosoo docs](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · HTML Artifact | [Blueprint](https://github.com/samzong/blueprint) · HTML Artifact | [Mosoo](https://github.com/langgenius/mosoo) · Markdown Site |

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
Click `Annotate` in the preview toolbar to select an element or drag across a region and write notes. Click `Copy (N)` to copy structured Markdown feedback for your coding agent.
Preview annotations stay in browser memory only and never change files on disk or `blueprint deploy` output.
Press `Ctrl+C` to stop the server, or pass `--port <number>` to pick a fixed port.

## What you can build

An Artifact is a managed project with a `.blueprint.json` manifest.
Blueprint manages HTML Artifacts and `.svg` diagrams directly on disk with no build step, and also validates, previews, exports, and deploys standalone `.html`, `.svg`, and Markdown files or folders without requiring a manifest.

| Target | Setup command | What you edit | Output on disk |
| --- | --- | --- | --- |
| HTML Artifact | `blueprint init <dir> [--theme <id>]` | `index.html`, `assets/custom.css`, `llms.txt`, and local assets | Static HTML page, companion `llms.txt`, or multi-file folder |
| Stage presentation deck | `blueprint init <dir> --theme stage` | `index.html` (`<div class="reveal"><div class="slides"><section>...</section></div></div>`, `<aside class="notes">`, optional `<template data-slides-lang="...">`), `assets/custom.css` | 16:9 presentation deck with Reveal.js Speaker View (`S`), timer, `?print-pdf`, and `1920x1080` rendered gate |
| Markdown file or folder | None (direct target) | `*.md` files | Rendered on demand for `check`, `preview`, `export --format llms`, and `deploy` with GFM, search, and Mermaid |
| `<file.svg>` | Optional `blueprint init <file.svg>` | `<file.svg>` | Standalone SVG, `Copy for AI` viewer, and exported PNG / `llms.txt` via `blueprint export` |

For an existing Markdown folder, check, preview, export, or deploy it directly without creating `.blueprint.json`:

```bash
blueprint check ./docs
blueprint preview ./docs --open
blueprint export ./docs --format llms
blueprint deploy ./docs --dry-run
```

For standalone `.svg` diagrams, you do not need a project directory:

```bash
blueprint check diagram.svg
blueprint preview diagram.svg --open
blueprint export diagram.svg --format png
blueprint export diagram.svg --format llms
```

Every Blueprint Artifact can ship pure-static Markdown companions (`llms.txt` and `llms-full.txt`) alongside HTML with `<link rel="alternate" type="text/markdown">` discovery tags so both human readers and AI agents can consume the same site without extra infrastructure.
Run `blueprint export <target> --format llms` to generate or refresh a `llms.txt` companion for any HTML Artifact, Reveal.js deck, standalone HTML file, Markdown folder, or `.svg` diagram.
Run `blueprint export <target> --format pdf [--lang <code>] [--output <path>]` to render any Artifact, HTML page, Markdown folder, or `.svg` diagram into a vector PDF using the local sandboxed Chromium CDP engine.

Blueprint treats on-disk `index.html` as sacred: it serves and deploys the files on disk directly and never overwrites hand-edited HTML during `init`, `preview`, or `theme sync`.
Run `blueprint list` to find all managed Artifacts under the current directory or `--root <path>`.

## Publish to Cloudflare Workers

Blueprint uploads static files directly to Cloudflare Workers Static Assets without `wrangler` or Node.js.
If your Cloudflare account is new, register a `workers.dev` subdomain once in the [Cloudflare dashboard](https://dash.cloudflare.com/?to=/:account/workers-and-pages).
Sign in through your browser, or set `CLOUDFLARE_API_TOKEN` with the `Workers Scripts: Edit` permission for CI:

```bash
blueprint deploy login
blueprint deploy status
```

Inspect the staged files first with `--dry-run`, then publish an Artifact, HTML file, Markdown folder, or static directory:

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

## Reuse styles and runtimes with Themes

A Theme is a reusable visual system and optional browser runtime across Artifacts.
One Theme directory contains `THEME.md` for design rules, plus optional `theme.json` metadata and `assets/` files for CSS, fonts, images, and browser JavaScript (such as a Reveal.js stage runtime).
Your own unlayered `assets/custom.css` always overrides Theme styles without `!important`.

For an A4 report, use the built-in `technical-report` Theme. You need a local Chromium browser for PDF export.

```bash
blueprint init report --theme technical-report
blueprint export report --format pdf --output report.pdf
```

Edit `report/index.html` before export. Write continuous content inside `main`.
Chromium numbers the pages and repeats table headers across page breaks.
See the [print layout guide](skill/blueprint/themes/technical-report/THEME.md) for running labels and chapter breaks.

An explicit Theme ID selects the project copy first, then the user copy, then the built-in copy.
An invalid copy stops the search. The default skips project copies.
Run `blueprint theme list` to see the source of each Theme.

To create and install your own Theme, run these commands.

```bash
blueprint theme init ./my-theme --mode both
blueprint theme check ./my-theme
blueprint theme install ./my-theme
blueprint theme install https://example.com/themes/my-theme.bptheme
blueprint init .local/report --theme my-theme
```

Pass `--project` to `blueprint theme install` to store a Theme in `./.blueprint/themes/<id>/` for the current directory instead of your user directory.
Remote packages require an `https://` URL that ends with `.bptheme` (or `http://` on `localhost` for local testing).
Run `blueprint theme use my-theme` to set a default Theme.
Run `blueprint theme pack ./my-theme` to package a Theme into a `.bptheme` file.
Artifacts copy browser resources into `assets/theme/` and record the source, version, Theme digest, and per-file resource digests in `.blueprint.json`.
Theme guidance stays in the Theme library. New Artifacts contain no Theme snapshot or archive.

After you update an installed Theme, run `blueprint theme sync <dir>` to update an Artifact.
Sync reports local resource conflicts and preserves `index.html` and `assets/custom.css`.
It also removes an unchanged legacy `.blueprint/theme/` snapshot and its empty parent, while preserving the project Theme library `.blueprint/themes/`.
Modified legacy snapshots stop migration without losing author changes.

Preview and deployment use the Artifact files even when its Theme is unavailable.
Rendered checks report Theme-specific acceptance as `unverified` when the installed Theme differs from the synchronized version.
A Theme update does not adapt authored HTML to a new DOM contract.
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

Blueprint embeds its Markdown renderer, preview server, and diagram renderer into a single zero-CGo Go binary.
You do not need external runtimes on the host machine.
The binary builds on these open-source projects and platforms:

- [tetratelabs/wazero](https://github.com/tetratelabs/wazero) and [resvg](https://github.com/linebender/resvg) for WebAssembly SVG-to-PNG rendering
- [yuin/goldmark](https://github.com/yuin/goldmark) for GitHub Flavored Markdown rendering
- [tdewolff/parse](https://github.com/tdewolff/parse) for CSS and URL lexing
- [Charm](https://charm.land/) (`bubbletea/v2`, `fang/v2`, `huh/v2`, `lipgloss/v2`) for terminal UI
- [kitup](https://github.com/lathe-cli/kitup) for Agent Skill installation
- [Cloudflare Workers](https://developers.cloudflare.com/workers/) for static asset hosting
