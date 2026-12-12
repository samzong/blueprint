---
name: blueprint
description: >
  Initialize, validate, preview, discover, export, and deploy blueprint-managed
  Artifacts (HTML pages, presentation decks, and standalone SVG diagrams), or preview,
  check, export, and deploy existing local HTML files, Markdown directories, and static
  directories without modifying them. Use when the user mentions blueprint, asks to create
  a page, demo, deck, report, chart, dashboard, architecture diagram, or Markdown docs site,
  or wants to upgrade, check, preview, export, list, or publish an existing blueprint project
  or local HTML page. Do not use for unrelated websites or non-diagram image outputs.
---

**Reply language**: Match the user's language in conversation replies. Use English for code, filenames, and Git text.

# blueprint

Use the `blueprint` single-binary CLI for scaffolding, validation, live preview, discovery, SVG/PNG/PDF/`llms.txt` export, and Cloudflare deployment.
The installer also provides `bp` as a shorthand alias.
Core verbs: `bp [target]` (direct live preview for managed projects, HTML, Markdown, or `.svg`), `bp init` (alias `new`), `bp preview`, `bp check`, `bp export`, `bp deploy` (with `--dry-run`, `--rm`, `login`, `logout`, `status`, `credentials`), `bp list`, and `bp theme`.
Keep `blueprint` canonical in examples, `--version`, and `--help`.

Use repository `CONTEXT.md` for canonical terminology.
Blueprint has no project Kind abstraction and no `blueprint build` step. Every managed Artifact is an on-disk HTML project (`index.html`) or `.svg` diagram (`<name>.svg`), paired with an optional reusable Theme (`THEME.md` + `assets/**`).
When a user informally says "CSS", "theme", "skin", "look", or "style", treat it as a visual direction unless they explicitly request stylesheet work or name a saved user Theme.

## Route the request

- For an existing local HTML file, Markdown directory, `.svg` file, or static directory, follow **Preview or deploy existing files (no redesign)**.
- For a new project or content rebuild, follow **Create or rebuild**.
- For saving or extracting a reusable user Theme, follow **Create or extract a user theme**.
- For an existing project that must adopt current capabilities, follow **Upgrade an Artifact**.
- For validation, preview, export, or discovery, follow **Operate a project**.
- For publication, follow **Deploy**.
- Do not collect topic inputs for an existing-project or existing-file operation.

## Create or rebuild

First, run `blueprint theme list --json` and read `id`, `scope`, `version`, `description`, `mode`, `default`, and `valid`.
Follow [Theme selection](references/user-themes.md#select-a-theme-before-generation): reuse a valid default whose description fits the task.
Otherwise, recommend a fit and ask once with missing inputs below.
Honor explicit Theme choices, existing Theme records, and one-off external references. Without a usable Theme, use the selected baseline.

### Collect inputs

Ask at most one blocking question and only for missing information that changes the output:

1. **Topic and reader**: what to communicate, who reads it, and their background knowledge. The caller is the author, not the reader; avoid author-only internal context.
2. **Output directory**: default Artifacts the owner inspects to `.local/<slug>` in the repository. Ask only for standalone-project locations. Put disposable scratch outside the repository and `.local/` in a temporary directory (`mktemp -d`), and delete it when finished.
3. **Target shape**: infer it when exactly one row matches.

| Intent | Target |
|---|---|
| Standalone HTML dashboard, status page, report, explainer, investor pitch, briefing, scroll story, clickable concept, or plain-JavaScript decision tool | HTML Artifact (`blueprint init <output> [--theme <id> \| --no-theme]`) |
| 16:9 HDMI stage presentation, conference talk, speaker deck with Reveal.js Speaker View (`S`), `<aside class="notes">`, `?print-pdf`, or multi-locale slides | HTML Artifact with a stage Theme (for example `blueprint init <output> --theme stage`), authoring `<div class="reveal"><div class="slides"><section>...</section></div></div>` directly in `<output>/index.html` |
| Searchable Markdown library, research corpus, knowledge base, or technical docs folder | Zero-manifest Markdown folder (`*.md` files operated directly by `blueprint check`, `preview`, `export --format llms`, and `deploy`) |
| Standalone architecture diagram, system boundary, runtime topology, data flow | `<output>/<name>.svg` (`blueprint init <output>` + `check` / `preview` / `export`) |

Read matching library `THEME.md` through [user themes](references/user-themes.md). If unavailable or changed, use the authored page and report missing original guidance.
For scroll-snap pitches, investor decks, and executive briefing pages, follow [pitch pages](references/pitch-page.md) alongside the active Theme.
Use [HTML baseline](references/html-baseline.md) for ordinary unthemed reports and tools.
When an HTML Artifact models a clickable concept or stateful workflow, follow the interactive flow rules in [rendered acceptance](references/rendered-acceptance.md).
Implement simulated failure, input retention, error focus, retry without re-entry, and visible simulation boundaries.
Do not add artificial failure states to read-only reports or static dashboards.

Ask once when multiple target rows or none match, or when an unclear reader persona would change vocabulary, omitted internals, or density.

For standalone architecture diagrams, inspect the live system, choose the layout, and draw a complete `<name>.svg` with `data-blueprint-diagram="true"` without asking for visual parameters.
When embedding a diagram inside an HTML Artifact or Markdown folder, validate and visually inspect the SVG first, then embed it directly or export PNG/SVG with `blueprint export`.

For stage presentation decks, verify organization, product, partner, event, and language details against real sources.
Add brand chrome only from verified local assets, add `<template data-slides-lang="...">` locales only when sourced (keeping slide topology aligned), and never invent logos, partners, presenters, translations, citations, or credits.

Preserve ID, entry, and deployment records on managed projects.
On-disk `index.html` is sacred:
- `blueprint init` never overwrites existing files; on a directory with `index.html` or a Blueprint `<name>.svg` diagram, `blueprint init <dir>` adopts it untouched and writes `.blueprint.json` so `blueprint list` discovers it.
- `blueprint preview` and `blueprint deploy` serve and publish existing on-disk HTML directly without recompiling anything over it.

### Rebuild dated material

When rebuilding a legacy page or time-sensitive product story:

1. Compare volatile claims with current code, runtime, accepted contracts, and authoritative sources before writing.
2. Classify each claim as current fact, dated fact, target, or hypothesis.
3. Keep only verified current facts in the main story. Label dated facts with their evidence date, and move unsupported numbers or superseded claims into an archive or `.local` claim ledger.
4. Preserve the legacy artifact as historical evidence unless the user explicitly requests deletion.

`blueprint check` validates static HTML/SVG/Markdown structure. Preview and deployment do not require installed Themes. `blueprint check --rendered --json` validates rendered layout, contrast, SVG geometry, Reveal.js `1920x1080` stage fit (automatically when `.reveal .slides` is present), and runtime health in local headless Chromium. Neither command proves factual freshness or visual aesthetics.

### Load only the selected references

| Target | References |
|---|---|
| Report, reader, table, or ordinary tool HTML Artifact | Matching library `THEME.md` ([user themes](references/user-themes.md)), otherwise [HTML baseline](references/html-baseline.md), plus [rendered acceptance](references/rendered-acceptance.md) |
| Scroll-snap pitch or briefing HTML Artifact | [Pitch pages](references/pitch-page.md), matching library `THEME.md` when present, plus [rendered acceptance](references/rendered-acceptance.md) |
| 16:9 Reveal.js stage presentation deck | Matching library `THEME.md` (such as `stage`, [user themes](references/user-themes.md)), plus [rendered acceptance](references/rendered-acceptance.md) |
| `<file.svg>` | [diagram direction](references/architecture-diagrams.md), [SVG diagram contract](references/svg-diagram.md) |

When an Artifact contains charts, read [chart method](references/chart-method.md) and [chart verification](references/chart-verification.md) first. Those guides govern Blueprint charts even when another chart Skill exists, supply plot-surface defaults and rendered acceptance steps, and do not add a CLI Theme or alter the `page` scaffold. Keep outer frames from the active `THEME.md` or the chosen page layout, bind chart colors via CSS custom properties (keep `light -> dark -> filter -> light` switching when both modes exist, and do not force a three-mode switch for single-mode themes), and run `blueprint palette check --surface <hex>` against custom chart surface colors.

### Generate

1. Run `blueprint --version`. Stop and request installation when unavailable; do not copy an old template as fallback.
2. Write content according to the selected references:
   - For an HTML Artifact (including pitch pages, briefings, and Reveal.js stage decks): run `blueprint init <output> [--theme <id> | --no-theme]`. Follow the recorded library `THEME.md` when its digest matches `.blueprint.json`, otherwise use the authored page and selected reference above. Keep `assets/theme/**` read-only and put overrides in `assets/custom.css`. Author `<output>/index.html` and local assets (add `.assetsignore` if working notes sit beside multi-file assets), keep `<output>/llms.txt` synced (or run `blueprint export <output> --format llms`), and run `blueprint check <output> --rendered --json`.
   - For a Markdown documentation folder: write `*.md` files directly inside `<output>` (with `README.md` or `index.md` as landing page, relative `.md` links, and fenced `mermaid` blocks as needed), then run:

     ```bash
     blueprint check <output> --rendered --json
     blueprint preview <output> --open
     ```

   - For an architecture diagram Artifact in `<output>` (such as `.local/<slug>`): trace the live system, draw `<output>/<name>.svg` directly with `data-blueprint-diagram="true"`, then run:

     ```bash
     blueprint init <output>
     blueprint check <output> --rendered --json
     blueprint export <output> --format png
     ```

     Skip `blueprint init` only when authoring a loose `.svg` inside a shared directory (such as `docs/`) that must not carry `.blueprint.json`. In that case run `blueprint check <file.svg> --rendered --json` and `blueprint export <file.svg> --format png`.

3. Complete [rendered acceptance](references/rendered-acceptance.md) after `blueprint check <output> --rendered --json`: fix all reported `diagnostics`, inspect wide and narrow screenshots for visual composition, test interactive controls and keyboard paths, and report exact `unverified` scope when blocked.
4. For `<file.svg>`, inspect the PNG exported with `blueprint export <file.svg> --format png` before delivery.

Let `blueprint init` own `.blueprint.json`; never add, remove, or rename fields manually.

## Create or extract a user theme

Follow [user themes](references/user-themes.md) to save a reusable Theme across Artifacts.
Scaffold locally with `blueprint theme init <id|dir> [--mode light|dark|both]`.
Draft and check the kit, then show the files before installation unless the exact Theme and destination are already authorized.
Install a source, `.bptheme` file, or `https://` `.bptheme` URL. Use `--force` or set a default only when authorized.

Do not copy third-party logos or scan repo paths outside `.blueprint/themes/`.

## Upgrade an Artifact

Treat an upgrade as a preservation-first semantic merge, not regeneration:

1. Run `blueprint list --json` and `blueprint --version`; inspect `entry`, `theme`, and treat `createdWith` as the last verified contract version.
2. Inspect sources, output, and Git history; treat user content, branding, Theme records, CSS, and layout as owner-controlled.
3. Preserve authored HTML/CSS/JS and `.blueprint.json`. Use matching library guidance. Leave legacy snapshots for authorized `theme sync`; report conflicts without overwriting.
4. For a saved Theme update, run `blueprint theme sync <target>` instead of copying over project files. Resolve managed-asset conflicts first.
   Sync preserves HTML and custom CSS, rejects managed-resource conflicts, and removes unchanged legacy snapshots. The author owns asset links and DOM adaptation.
5. Patch existing HTML or assets cleanly, adding missing runtime, accessibility, or validator requirements around customizations.
6. Run `blueprint check <target> --rendered --json`, inspect rendered behavior and the diff for lost content or styling, and make sure that zero unintended regressions occur.

## Operate a project

- Validate (static): `blueprint check <target> [--json]`
- Validate (rendered CDP gate): `blueprint check <target> --rendered [--json] [--timeout <duration>]`
- Discover: `blueprint list [--root <path>] [--deployed] [--json]`
- Preview in browser: `blueprint preview <target> [--open] [--port <port>]` (or bare `bp <target>`)
- Export SVG, PDF, or `llms.txt`: `blueprint export <target> --format svg|png|pdf|llms [--lang <code>] [--output <path>]`
- Themes: `blueprint theme list|check|dir`, `init <id|dir>`, `use <id|--clear>`, `sync [target]`, `pack [dir]`, `install <src> [--project] [--force]`
- Stored credentials (offline): `blueprint credentials <target> [--project <name>] [--name <worker>] [--json]`

Themed Artifacts declare `@layer runtime, theme;`, use read-only `assets/theme/**` (runtime in `@layer runtime`, Theme tokens/rules in `@layer theme`), and place project overrides in unlayered `assets/custom.css` without `!important`.
Managed edits block sync. Optional `theme.js` loads with `defer`.

Preview uses the built-in `127.0.0.1` HTTP server with `fsnotify`, SSE live reload (`/__blueprint/events`), and an in-memory closed-shadow annotation bar (`/__blueprint/annotate.js`) outside `<body>` that never touches disk or deployed files. Preview skips `annotate.js` on `?receiver` (Speaker View popup iframes) and skips both live reload and `annotate.js` on `?print-pdf`.
`--root <dir>` rejects broad directories (`$HOME`, `/`, `~/Downloads`).
Preview stays in the foreground until `SIGINT` or `SIGTERM`. Launch it in the background for manual inspection and stop it afterward.

Use paths returned by discovery and never store absolute paths in `.blueprint.json`.
`deployed` records a prior publish and does not prove that the remote still exists.

## Preview or deploy existing files (no redesign)

Use this workflow for an existing local `.html` file, Markdown file/directory, `.svg` diagram, or static directory.

1. Do not load [HTML baseline](references/html-baseline.md).
2. Do not rewrite, restyle, reformat, or inject chrome into existing HTML, CSS, JavaScript, Markdown, or SVG files.
3. Run `blueprint preview <target> --open`. Without `--root`, a single `.html` file runs in an isolated temporary directory and an `.svg` file opens in an in-memory viewer without touching sibling files.
4. If stderr reports local relative assets, verify directory safety before previewing the directory or passing `--root <dir>`.
5. On checks or acceptance, report findings only and do not edit source files unless requested.
6. Deploy a single `.html` file with `blueprint deploy <file.html>` (no `.blueprint.json`, blocks `file://` URLs and local relative assets).
7. Deploy an unmanaged directory with `index.html` via `blueprint deploy <dir> --dry-run --json`, then `blueprint deploy <dir>`. It honors `.assetsignore`, skips dotfiles and `node_modules`, rejects symlinks and files over 25 MiB, blocks broad paths (`$HOME`, `/`, temp root, `~/Downloads`, `~/Desktop`, `~/Documents`), requires `--allow-repo` or `--no-track` if `.git` exists, and writes `.blueprint.json` unless `--no-track` is passed. Deploying a Markdown file or folder stages rendered HTML in an ephemeral directory and never writes `.blueprint.json` into the Markdown folder.
8. Run `blueprint init <dir>` first to adopt a directory with `index.html` into `.blueprint.json`.

## Deploy

Deploy only after the user has reviewed the preview and explicitly requested publication:

- Inspect staged files first: `blueprint deploy <target> --dry-run --json`
- Managed project: `blueprint deploy <output> --name <worker-name>` (never compiles HTML on the fly; self-contained HTML stages `index.html` only, multi-file projects honor `.assetsignore`)
- Unmanaged single HTML file: `blueprint deploy <file.html>`
- Unmanaged Markdown file or directory: `blueprint deploy <dir>` (renders Markdown on the fly into an ephemeral staging tree without writing `.blueprint.json`)
- Unmanaged directory with `index.html`: `blueprint deploy <dir>` (pass `--no-track` to omit `.blueprint.json`, or `--allow-repo` when `.git` is present)
- Managed project by name: `blueprint deploy --project <project-name>`
- Password-protect with `--protect`: stores generated `viewer` credentials in `$BLUEPRINT_STATE_DIR/credentials.json` or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json` (`0600`), keyed by `${accountId}:${workerName}`. `.blueprint.json` stores `protected: true` only.
- Redeploy inherits `deployment.protected: true` or stored credentials and reuses them without reprinting the password. Inspect offline with `blueprint credentials <target>`.
- If a recorded protected deployment lacks local credentials, deploy stops; pass `--protect --rotate-credentials` to issue a new password.
- Pass `--public` to remove HTTP basic auth and delete stored credentials (cannot combine with `--protect` or `--rotate-credentials`).
- Untracked targets inherit protection only with credentials in the same local state directory; on a new machine, pass `--protect` again.

Outside a project directory, bare `blueprint deploy` prompts in a TTY. In non-interactive shells, pass a target path or `--project <name>`.

Sign in with `blueprint deploy login` (Cloudflare OAuth 2.0 PKCE; check with `deploy status`, sign out with `deploy logout`) or set `CLOUDFLARE_API_TOKEN`.
Remove a deployment with `blueprint deploy --rm [target]` (or `blueprint undeploy [target]`).
Blueprint uploads static assets over HTTP/2 to Cloudflare Workers Static Assets. New accounts require one-time `workers.dev` subdomain registration in Cloudflare.

`--name` is only the Worker name. Do not use it to pick a managed project.

Derive `worker-name` without asking:

- Inside a Git repository: `<repo-name>-<task-name>`
- Outside a Git repository: `<task-name>`

Use the nearest Git root for `repo-name` and a stable slug for `task-name`, normalized to lowercase hyphen-case within 54 characters.
Over 54 characters, take the first 45 characters, strip trailing hyphens, and append `-` plus the first 8 hex characters of the full name's SHA-256 digest.
Honor explicit user-provided names; names over 54 characters fail before upload.

Omit `--account` by default.
Let the CLI resolve the recorded account, `CLOUDFLARE_ACCOUNT_ID`, or the only available account.
Ask only when no unique account can be resolved.
Return the verified published URL.

## Boundaries

- Do not run `git init` unless the requested operation requires it. Install dependencies or start a server only when the requested operation or required acceptance needs them.
- Do not add unrequested documentation, linters, formatters, hooks, state libraries, or UI frameworks.
- Do not write narration comments.
- Keep `assets/theme/**` read-only in themed projects; place project overrides in `assets/custom.css`. Standalone SVG sources own their drawing styles.
