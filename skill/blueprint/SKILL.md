---
name: blueprint
description: >
  Initialize, build, validate, preview, discover, export, and deploy blueprint-managed
  Artifacts (page, slides, docs) and standalone SVG diagrams, or preview and deploy
  existing local HTML files, Markdown directories, and static directories without modifying them.
  Use when the user mentions blueprint, asks to create a page, demo, deck,
  report, chart, dashboard, architecture diagram, or Markdown docs site, or wants to upgrade, check,
  preview, export, list, or publish an existing blueprint project or local HTML page.
  Do not use for unrelated websites or non-diagram image outputs.
---

**Reply language**: Match the user's language in conversation replies. Use English for code, filenames, and Git text.

# blueprint

Use the `blueprint` single-binary CLI for scaffolding, compilation, validation, live preview, discovery, SVG/PNG export, and Cloudflare deployment.
The installer also provides `bp` as a shorthand alias.
Core verbs: `bp [target]` (direct live preview for managed projects, HTML, Markdown, or `.svg`), `bp init` (alias `new`), `bp build`, `bp preview`, `bp check`, `bp export`, `bp deploy` (with `--dry-run`, `--rm`, `login`, `logout`, `status`, `credentials`), `bp list`, and `bp theme`.
Keep `blueprint` canonical in examples, `--version`, and `--help`.

Use repository `CONTEXT.md` for canonical terminology.
A Kind defines delivery (`page`, `slides`, `docs`). A Theme defines reusable visuals (`THEME.md`). CSS implements them.
Compiled Kinds provide only a zero-specificity (`:where(...)`) `--bp-*` baseline so the coding agent owns the visual direction.
When a user informally says "CSS", "theme", "skin", "look", or "style", treat it as a visual direction unless they explicitly request stylesheet work or name a saved user Theme.

## Route the request

- For an existing local HTML file, Markdown directory, `.svg` file, or static directory, follow **Preview or deploy existing files (no redesign)**.
- For a new project or content rebuild, follow **Create or rebuild**.
- For saving or extracting a reusable user Theme across any of the three Kinds (`page`, `slides`, `docs`), follow **Create or extract a user theme**.
- For an existing project that must adopt current capabilities, follow **Upgrade an Artifact**.
- For validation, preview, export, or discovery, follow **Operate a project**.
- For publication, follow **Deploy**.
- Do not collect topic or Kind inputs for an existing-project or existing-file operation.

## Create or rebuild

First, run `blueprint theme list --json` and read `id`, `scope`, `version`, `description`, `kind`, `mode`, `default`, and `valid`.
Follow [Theme selection](references/user-themes.md#select-a-theme-before-generation): reuse a valid compatible default whose description fits the task.
Otherwise, recommend a fit and ask once with missing inputs below.
Honor explicit Theme choices, existing snapshots, and one-off external references. Without a usable Theme, use the selected baseline.

### Collect inputs

Ask at most one blocking question and only for missing information that changes the output:

1. **Topic and reader**: what to communicate, who reads it, and their background knowledge. The caller is the author, not the reader; avoid author-only internal context.
2. **Output directory**: default Artifacts the owner inspects to `.local/<slug>` in the repository. Ask only for standalone-project locations. Put disposable scratch outside the repository and `.local/` in a temporary directory (`mktemp -d`), and delete it when finished.
3. **Target type**: infer it when exactly one row matches.

| Intent | Target |
|---|---|
| Standalone HTML dashboard, status page, report, explainer, investor pitch, briefing, scroll story, clickable concept, or plain-JavaScript decision tool | `page` (`blueprint init`) |
| 16:9 stage presentation, conference talk, speaker deck, PPT, multi-locale Reveal.js deck | `slides` (`blueprint init --slides`) |
| Searchable Markdown library, research corpus, knowledge base, technical docs site with `llms.txt` | `docs` (`blueprint init --docs`) |
| Standalone architecture diagram, system boundary, runtime topology, data flow | `<output>/<name>.svg` (`blueprint init <output>` + `check` / `preview` / `export`) |

Use `<output>/.blueprint/theme/THEME.md` when recorded and valid.
For scroll-snap pitches, investor decks, and executive briefing pages, follow [pitch pages](references/pitch-page.md) alongside the active Theme.
Use [HTML baseline](references/html-baseline.md) for ordinary unthemed reports and tools.
When a `page` Artifact models a clickable concept or stateful workflow, follow the interactive flow rules in [rendered acceptance](references/rendered-acceptance.md).
Implement simulated failure, input retention, error focus, retry without re-entry, and visible simulation boundaries.
Do not add artificial failure states to read-only reports or static dashboards.

Ask once when multiple target rows or none match, or when an unclear reader persona would change vocabulary, omitted internals, or density.

For standalone architecture diagrams, inspect the live system, choose the layout, and draw a complete `<name>.svg` with `data-blueprint-diagram="true"` without asking for visual parameters.
When embedding a diagram inside a `page`, `slides`, or `docs` Artifact, validate and visually inspect the SVG first, then embed it directly or export PNG/SVG with `blueprint export`.

For `slides`, check organization, product, partner, event, and language requirements against real sources.
Add brand chrome only from verified local assets, add extra locales only when sourced (keeping slide topology aligned and phrasing natural per language), and never invent logos, partners, presenters, translations, citations, or credits.

Preserve kind, ID, and deployment records on managed projects.
On-disk `index.html` is sacred:
- `blueprint init` never overwrites existing files; on a directory with `index.html` or a Blueprint `<name>.svg` diagram, `blueprint init <dir>` adopts it untouched and writes `.blueprint.json` so `blueprint list` discovers it.
- `blueprint build` compiles `slides` or `docs` from `src/` and refuses to overwrite any existing `index.html` without an intact `blueprint:stamp` for that Kind, or any existing `llms.txt` / `llms-full.txt` whose hash is missing from or differs from `blueprint:outputs`.
- `blueprint preview` and `blueprint deploy` serve and publish existing on-disk HTML directly without recompiling `src/` over it.

### Rebuild dated material

When rebuilding a legacy page or time-sensitive product story:

1. Compare volatile claims with current code, runtime, accepted contracts, and authoritative sources before writing.
2. Classify each claim as current fact, dated fact, target, or hypothesis.
3. Keep only verified current facts in the main story. Label dated facts with their evidence date, and move unsupported numbers or superseded claims into an archive or `.local` claim ledger.
4. Preserve the legacy artifact as historical evidence unless the user explicitly requests deletion.

`blueprint check` proves structure and build freshness, not factual freshness or visual equivalence.

### Load only the selected references

| Target | References |
|---|---|
| Report, reader, table, or ordinary tool `page` | Active `<output>/.blueprint/theme/THEME.md` ([user themes](references/user-themes.md)), otherwise [HTML baseline](references/html-baseline.md), plus [rendered acceptance](references/rendered-acceptance.md) |
| Scroll-snap pitch or briefing `page` | [Pitch pages](references/pitch-page.md), active `<output>/.blueprint/theme/THEME.md` when present, plus [rendered acceptance](references/rendered-acceptance.md) |
| `slides` | `<output>/.blueprint/theme/THEME.md` ([user themes](references/user-themes.md)) when active, otherwise [design system](references/design-system.md), plus [slides contract](references/kind-slides.md) |
| `docs` | `<output>/.blueprint/theme/THEME.md` ([user themes](references/user-themes.md)) when active, otherwise [design system](references/design-system.md), plus [docs contract](references/kind-docs.md) |
| `<file.svg>` | [diagram direction](references/architecture-diagrams.md), [SVG diagram contract](references/svg-diagram.md) |

When an Artifact contains charts, read [chart method](references/chart-method.md) and [chart verification](references/chart-verification.md) first. Those guides govern Blueprint charts even when another chart Skill exists, supply plot-surface defaults and rendered acceptance steps, and do not add a CLI Theme or alter the `page` scaffold. Keep outer frames from the active `THEME.md` or the chosen page layout, bind chart colors via CSS custom properties (keep `light -> dark -> filter -> light` switching when both modes exist, and do not force a three-mode switch for single-mode themes), and run `blueprint palette check --surface <hex>` against custom chart surface colors.

### Generate

1. Run `blueprint --version`. Stop and request installation when unavailable; do not copy an old template as fallback.
2. Write content according to the selected references:
   - For `page`: run `blueprint init <output> [--theme <id> | --no-theme]`. Follow `<output>/.blueprint/theme/THEME.md` when `.blueprint.json` records `theme` and passes `blueprint check`, otherwise use the selected page reference above. Keep `assets/theme/**` read-only and put overrides in `assets/custom.css`. Author `<output>/index.html` and local assets (add `.assetsignore` if local working notes live alongside multi-file assets), keep `<output>/llms.txt` synchronized with the page (or run `blueprint export <output> --format llms`), and run `blueprint check <output>`.
   - For `slides` or `docs`: run `blueprint init --slides <output>` or `blueprint init --docs <output>` (`--theme <id>` or `--no-theme` optional), write sources under `src/` (and optional `src/style.css`), then run:

     ```bash
     blueprint build <output>
     blueprint check <output>
     ```

   - For an architecture diagram Artifact in `<output>` (such as `.local/<slug>`): trace the live system, draw `<output>/<name>.svg` directly with `data-blueprint-diagram="true"`, then run:

     ```bash
     blueprint init <output>
     blueprint check <output>
     blueprint export <output> --format png
     ```

     Skip `blueprint init` only when authoring a loose `.svg` inside a shared directory (such as `docs/`) that should not carry `.blueprint.json`; in that case run `blueprint check <file.svg>` and `blueprint export <file.svg> --format png`.

3. For `page`, complete [rendered acceptance](references/rendered-acceptance.md) after `check` and local preview: inspect wide and narrow host-browser screenshots, test controls, keyboard paths, and console events, and fix defects. Report exact unverified scope when blocked.
4. For `<file.svg>`, inspect the PNG exported with `blueprint export <file.svg> --format png` before delivery.

Let `blueprint init` / `blueprint build` own `.blueprint.json`; never add, remove, or rename fields manually.

## Create or extract a user theme

Follow [user themes](references/user-themes.md) to save a reusable Theme across Kinds.
Scaffold locally with `blueprint theme init <id|dir> [--kind page|slides|docs] [--mode light|dark|both]`.
Draft and check the kit, then show the files before installation unless the exact Theme and destination are already authorized.
Install the source or a `.bptheme` package, using `--force` only for authorized replacement. Set the default only when requested.

Do not copy third-party logos or scan repo paths outside `.blueprint/themes/`.

## Upgrade an Artifact

Treat an upgrade as a preservation-first semantic merge, not regeneration:

1. Run `blueprint list --json` and `blueprint --version`; use `kind` to load references and treat `createdWith` as the last verified contract version.
2. Inspect sources, output, and Git history; treat user content, branding, theme snapshots, CSS, and layout as owner-controlled.
3. Preserve existing HTML/CSS/JS, `<output>/.blueprint/theme/`, and `.blueprint.json` theme metadata (`THEME.md` governs only while `theme` is recorded and passes `check`, unless `--theme` or `--no-theme` is passed). Report contract conflicts instead of overwriting.
4. For a saved Theme update, run `blueprint theme sync <target>` instead of copying over project files. Resolve managed-asset conflicts first.
   Sync preserves HTML and custom CSS. The author owns asset links. Build compiled Kinds afterward.
5. Patch existing scaffold sources or semantic sources cleanly, adding missing runtime, accessibility, or validator requirements around customizations.
6. Run `blueprint check <target>`, check rendered behavior, inspect the diff for lost content or styling, and verify zero unintended regressions.

## Operate a project

- Validate: `blueprint check <target> [--json]`
- Compile `slides`/`docs`: `blueprint build <target> [--output <path>] [--theme <id>|--no-theme]`
- Discover: `blueprint list [--root <path>] [--deployed] [--json]`
- Preview in browser: `blueprint preview <target> [--open] [--port <port>]` (or bare `bp <target>`)
- Export SVG diagram or `llms.txt` companion: `blueprint export <target> --format svg|png|llms [--output <path>]`
- Themes: `blueprint theme list|check|dir`, `init <id|dir>`, `use <id|--clear>`, `sync [target]`, `pack [dir]`, `install <src> [--project] [--force]`
- Stored credentials (offline): `blueprint credentials <target> [--project <name>] [--name <worker>] [--json]`

Themed pages use read-only `assets/theme/**` in `@layer theme` and unlayered `assets/custom.css` overrides without `!important`.
Managed edits block sync. Optional `theme.js` loads with `defer`.

Preview uses the built-in `127.0.0.1` HTTP server with `fsnotify` watching, SSE live reload (`/__blueprint/events`), and an in-memory annotation toolbar (`/__blueprint/annotate.js`) in a closed shadow root outside `<body>` so reviewers can pin feedback and copy structured Markdown prompts without changing disk or deployed files.
`--root <dir>` rejects broad directories such as `$HOME`, `/`, and `~/Downloads`.
Preview stays in the foreground until `SIGINT` or `SIGTERM`. During acceptance, launch it in the background and stop that process afterward.

Use paths returned by discovery; do not store absolute paths in `.blueprint.json`.
Treat `deployed` as a record of a previously verified publish, not proof that the remote still exists.

## Preview or deploy existing files (no redesign)

Use this workflow for an existing local `.html` file, Markdown file/directory, `.svg` diagram, or static directory.

1. Do not load [HTML baseline](references/html-baseline.md) or [design system](references/design-system.md).
2. Do not rewrite, restyle, reformat, or inject chrome into the user's HTML, CSS, JavaScript, Markdown, or SVG files.
3. Run `blueprint preview <target> --open`. Without `--root`, an unmanaged single `.html` file is isolated in a temporary directory so sibling files stay hidden; an `.svg` file opens in an isolated in-memory viewer without touching any sibling `index.html`. Follow the background-process lifecycle in **Operate a project**.
4. If stderr reports local relative assets, inspect directory safety before you preview the directory or pass `--root <dir>`.
5. On checks or browser acceptance, report findings only and never modify source files unless the user asks for an edit.
6. To deploy one `.html` file without `init`, run `blueprint deploy <file.html>`. It writes no `.blueprint.json`, blocks `file://` URLs, and stops if local relative assets are referenced.
7. To deploy an unmanaged directory with `index.html`, inspect with `blueprint deploy <dir> --dry-run --json`, then run `blueprint deploy <dir>`. It honors `.assetsignore`, skips dotfiles and `node_modules`, rejects symbolic links and files over 25 MiB, and blocks broad paths (`$HOME`, `/`, temp root, `~/Downloads`, `~/Desktop`, `~/Documents`). If `.git` is present, pass `--allow-repo` or `--no-track`. First deploy writes `.blueprint.json` (`kind: "page"`) unless `--no-track` is passed.
8. To adopt a directory containing `index.html` into `.blueprint.json` before deployment, run `blueprint init <dir>`.

## Deploy

Deploy only after the user has reviewed the preview and explicitly requested publication:

- Inspect staged files first: `blueprint deploy <target> --dry-run --json`
- Managed project: `blueprint deploy <output> --name <worker-name>` (never compiles on the fly; self-contained HTML stages `index.html` only, multi-file projects honor `.assetsignore` and skip unreferenced `src/`)
- Unmanaged single HTML file: `blueprint deploy <file.html>`
- Unmanaged directory with `index.html`: `blueprint deploy <dir>` (pass `--no-track` to omit `.blueprint.json`, or `--allow-repo` when `.git` is present)
- Managed project by name: `blueprint deploy --project <project-name>`
- Password-protect with `--protect`: stores generated `viewer` credentials in `$BLUEPRINT_STATE_DIR/credentials.json` or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json` (`0600`), keyed by `${accountId}:${workerName}`. `.blueprint.json` stores `protected: true` only.
- Redeploy inherits `deployment.protected: true` or credentials in the local store. It reuses stored credentials without printing the password again. Run `blueprint credentials <target>` to inspect stored credentials offline.
- If a recorded protected deployment lacks local credentials, deploy stops. Pass `--protect --rotate-credentials` to generate a new password.
- Pass `--public` to remove HTTP basic auth and delete stored local credentials. Do not combine it with `--protect` or `--rotate-credentials`.
- Untracked targets inherit protection only with credentials in the same local state directory. On a new machine without those credentials, pass `--protect` again.

Outside a project directory, bare `blueprint deploy` prompts in an interactive TTY.
In non-interactive shells, pass a target path or `--project <name>`.

Sign in interactively with `blueprint deploy login` (Cloudflare OAuth 2.0 PKCE; check with `deploy status`, sign out with `deploy logout`) or set `CLOUDFLARE_API_TOKEN` for CI and non-interactive shells.
Remove a published deployment with `blueprint deploy --rm [target]` (or `blueprint undeploy [target]`).
Blueprint uploads static assets directly over HTTP/2 to Cloudflare Workers Static Assets.
New Cloudflare accounts also require one-time `workers.dev` subdomain registration in the Cloudflare dashboard.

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
- Preview only the compiled root `index.html` for `slides` and `docs` (never preview `src/` fragments directly).
- Do not recreate compiler-owned navigation, stage scaling, language controls, or runtime in `slides` or `docs` semantic sources. Standalone SVG sources own their drawing styles.
