---
name: blueprint
description: >
  Create, upgrade, rebuild, validate, preview, discover, export, and deploy blueprint-managed
  Artifacts using html, architecture, pitch, briefing, slides, archive, progress, prototype, or dossier presets,
  or preview and deploy existing local HTML files and static directories without modifying them.
  Use when the user mentions blueprint, asks to create a page, demo, deck,
  report, chart, dashboard, architecture diagram, or Markdown archive, or wants to upgrade, check, preview, export, list, or
  publish an existing blueprint project or local HTML page. Do not use for unrelated websites or
  non-architecture image outputs.
---

**Reply language**: Match the user's language in conversation replies. Use English for code, filenames, and Git text.

# blueprint

Use the `blueprint` single-binary CLI for scaffolding, compilation, validation, live preview, discovery, export, and deployment.
The installer also provides `bp` as a shorthand alias.
Core verbs: `bp [target]` (direct live preview for HTML, TSX, Markdown, or workbench), `bp new [html|app|deck]` (alias `create`), `bp preview [target]`, `bp deploy [target]` (with `--rm`, `login`, `logout`, `status`, `credentials`), `bp list`, and `bp theme`.
Keep `blueprint` canonical in examples, `--version`, and `--help`.
Handle intent, content, and visual judgment in the Skill.

When present, use the repository `CONTEXT.md` as the canonical terminology source.
A Preset selects an Artifact contract, a Theme is a reusable visual-system contract, and CSS is an implementation mechanism.
Every visual Preset provides only a zero-specificity (`:where(...)`) `--bp-*` baseline so the coding agent owns the visual direction.
When a user informally says "CSS", "theme", "skin", "look", or "style", treat it as a visual direction unless they explicitly request stylesheet work or name a saved user Theme.

## Route the request

- For an existing local HTML file or static directory (for example, a Claude Artifact, v0 export, or Keynote HTML export), follow **Preview or deploy existing HTML (no redesign)**.
- For a new project or content rebuild, follow **Create or rebuild**.
- For saving or extracting a reusable user Theme across any of the eight visual Presets, follow **Create or extract a user theme**.
- For an existing project that must adopt current preset capabilities, follow **Upgrade an Artifact**.
- For validation, preview, export, or discovery, follow **Operate a project**.
- For publication, follow **Deploy**.
- Do not collect topic or preset inputs for an existing-project or existing-HTML operation.

## Create or rebuild

### Collect inputs

Ask at most one blocking question and only for missing information that changes the output:

1. **Topic**: what the page must communicate.
2. **Output directory**: default Artifacts the owner inspects to `.local/<slug>` in the repository. Ask only for standalone-project locations. Put disposable scratch outside the repository and `.local/` in a temporary directory (`mktemp -d`), and delete it when finished.
3. **Preset**: infer it when exactly one row matches.

| Intent | Preset |
|---|---|
| Standalone HTML dashboard, explainer, report, or plain-JavaScript decision tool | `html` |
| Architecture diagram, system boundary, runtime topology, data flow, concept explainer | `architecture` |
| Investor pitch, product introduction, landing page | `pitch` |
| Stage presentation, conference talk, speaker deck, PPT | `slides` |
| Clickable concept, interaction demo, state switching | `prototype` |
| Research, comparison, diligence, white paper | `dossier` |
| Responsibility, process, governance, training, internal alignment | `briefing` |
| Markdown library, knowledge base, searchable document set | `archive` |
| Owner explicitly requests a progress or status page for a long task or multiple agent sessions | `progress` |

Create a `progress` Artifact only when the owner explicitly requests that page. Do not create one by default for every task.

Route agent-authored standalone HTML to `html`.
Use `<output>/.blueprint/theme/STYLE.md` when recorded and valid, or [HTML workbench](references/html-workbench.md) when no visual direction is requested.
Preserve the Preset and styles on managed Artifacts.

Ask for the audience or delivery form only when multiple rows or none match.

Use `architecture` for any diagram request. Inspect the project, choose the layout, and draw the complete `src/diagram.svg` without asking for visual parameters.
When embedding a diagram in another Preset, build and review it in `architecture` first, then embed the exported SVG.

Use `slides` for stage decks, PPT, or Reveal.js requests.
Author custom styles freely in `src/style.css` or apply a user Theme (`--theme <id>`).
Legacy names (`dify-x`, `paper-mint`, `briefing`, `win98-web`) remain accepted as optional `--bp-*` token presets, never as closed mandates.
Use `prototype-lite` for a single page and review flow (including failure and recovery), and `prototype-full` for multiple views or ongoing work; default to `prototype-lite`.

For `slides`, check organization, product, partner, event, and language requirements against real sources.
Add brand chrome only from verified local assets, add extra locales only when sourced (keeping slide topology aligned and phrasing natural per language), and never invent logos, partners, presenters, translations, citations, or credits.

Preserve preset, ID, and deployment records on managed projects.
Stop before writing non-empty directories unless adopting a directory containing `index.html` with `blueprint create html <dir>`.

### Rebuild dated material

When rebuilding a legacy page or time-sensitive product story:

1. Compare volatile claims with current code, runtime, accepted contracts, and authoritative sources before writing.
2. Classify each claim as current fact, dated fact, target, or hypothesis.
3. Keep only verified current facts in the main story. Label dated facts with their evidence date, and move unsupported numbers or superseded claims into an archive or `.local` claim ledger.
4. Preserve the legacy artifact as historical evidence unless the user explicitly requests deletion.

`blueprint check` proves structure, not factual freshness or visual equivalence.

### Load only the selected references

| Preset | References |
|---|---|
| `html` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, otherwise [HTML workbench](references/html-workbench.md); plus [rendered acceptance](references/rendered-acceptance.md) |
| `progress` | [design system](references/design-system.md), [progress contract](references/preset-progress.md) |
| `architecture` | [diagram direction](references/architecture-diagrams.md), [architecture contract](references/preset-architecture.md) |
| `pitch` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, [design system](references/design-system.md), [pitch contract](references/preset-pitch.md) |
| `briefing` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, [design system](references/design-system.md), [briefing contract](references/preset-briefing.md) |
| `slides` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, [design system](references/design-system.md), [slides contract](references/preset-slides.md) |
| `archive` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, [design system](references/design-system.md), [archive contract](references/preset-archive.md) |
| `prototype-lite`, `prototype-full` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, otherwise [design system](references/design-system.md); plus [prototype contract](references/preset-prototype.md), [rendered acceptance](references/rendered-acceptance.md) |
| `dossier` | `<output>/.blueprint/theme/STYLE.md` ([user themes](references/user-themes.md)) when active, [design system](references/design-system.md), [dossier contract](references/preset-dossier.md) |

When an Artifact contains charts, read [chart method](references/chart-method.md) and [chart verification](references/chart-verification.md) first. Those guides govern Blueprint charts even when another chart Skill exists, supply plot-surface defaults and rendered acceptance steps, and do not add a CLI Theme or alter the `html` scaffold. For `html`, keep outer frames from the active `STYLE.md` or [HTML workbench](references/html-workbench.md), bind chart colors via CSS custom properties (keep `light -> dark -> filter -> light` switching when both modes exist, and do not force a three-mode switch for single-mode themes), and run `blueprint palette check --surface <hex>` against custom chart surface colors. Keep the `dossier` entity-slot contract.

### Generate

1. Run `blueprint --version`. Stop and request installation when unavailable; do not copy an old template as fallback.
2. Write content according to the selected references. For `architecture`, trace the live system and directly draw the full `src/diagram.svg`; the CLI must not decide its layout or visual language.
3. For `architecture`, `pitch`, `briefing`, `slides`, or `archive`, write sources under `src/` (and optional `src/style.css`), then run:

   ```bash
   blueprint create <preset> <output> [--theme <id> | --no-theme]
   blueprint check <output>/index.html
   ```

4. For `html`, run `blueprint create html <output>` first (`--theme <id>` or `--no-theme` optional). Follow [user themes](references/user-themes.md) when `.blueprint.json` records `theme` and passes `blueprint check`, otherwise use [HTML workbench](references/html-workbench.md). Author `<output>/index.html` and local assets, keep notes under `.local/`, and run `blueprint check <output>`. Repeating `create` preserves files and themes unless `--theme` or `--no-theme` is passed; on a non-empty directory with `index.html`, `create html` adopts it without overwriting.
5. For `progress`, run `blueprint create progress <output>`, update only `src/progress.json` (`updated_at` included) on status or owner decisions, then rerun `create` and `check` (`check` validates JSON and freshness without recompiling).
6. For `prototype-lite`, `prototype-full`, or `dossier`, run `blueprint create <preset> <output>` first (`--theme <id>` or `--no-theme` optional). The CLI compiles TSX in-process via `esbuild`, maps React 19 and bare npm packages (such as `lucide-react` or `recharts`) into a browser `importmap` via `esm.sh` (with local `node_modules` taking precedence when explicitly installed), and loads the official Tailwind v4 browser runtime (`@tailwindcss/browser@4`) with `@theme inline` `--bp-*` tokens. Edit `src/` files, then rerun `blueprint create` (for `prototype-lite`) or `blueprint check <output>` and `blueprint preview <output>`.
7. For `html`, `prototype-lite`, and `prototype-full`, complete [rendered acceptance](references/rendered-acceptance.md) after `check` and local preview: inspect wide and narrow host-browser screenshots, test controls, keyboard paths, and console events, and fix defects (including failure and recovery for prototypes). Report exact unverified scope when blocked.
8. For `architecture`, render and inspect the PNG exported with `blueprint export <output> --format png` before delivery.

Let `blueprint create` own `.blueprint.json`; never add, remove, or rename fields (only verified upgrades can update `createdWith`).

## Create or extract a user theme

Load [user themes](references/user-themes.md) when saving or extracting a reusable local user theme across any of the eight visual Presets (`html`, `prototype-lite`, `prototype-full`, `dossier`, `slides`, `pitch`, `briefing`, `archive`).
Draft `STYLE.md` (the only required file), show proposed files for explicit confirmation before writing under `~/.config/blueprint/themes/<id>/`, then run `blueprint theme check <id>` and optional `blueprint theme use <id>`.
Never copy third-party logos or auto-discover themes from project repositories.

## Upgrade an Artifact

Treat an upgrade as a preservation-first semantic merge, not regeneration:

1. Run `blueprint list --json` and `blueprint --version`; use `preset` to load references and treat `createdWith` as the last verified contract version.
2. Inspect sources, output, and Git history; treat user content, branding, theme snapshots, CSS, and layout as owner-controlled.
3. Preserve existing HTML/CSS/JS, `<output>/.blueprint/theme/`, and `.blueprint.json` theme metadata (`STYLE.md` governs only while `theme` is recorded and passes `check`, unless `--theme` or `--no-theme` is passed). Never inject Chrome or retrofit [HTML workbench](references/html-workbench.md) unasked; report contract conflicts instead of overwriting.
4. Patch existing scaffold sources or semantic sources cleanly, adding missing runtime, accessibility, or validator requirements around customizations; never start by overwriting with `blueprint create`.
5. Run `blueprint check <target>`, check rendered behavior (including failure and recovery for prototypes), inspect the diff for lost content or styling, and update only `.blueprint.json.createdWith` on success (`html` unchanged-entry check counts as verified).

## Operate a project

- Validate: `blueprint check <target>`
- Discover: `blueprint list [--root <path>] [--deployed] [--json]`
- Preview in browser: `blueprint preview <target> [--open] [--port <port>]`
- Export architecture: `blueprint export <target> --format svg|png`
- User themes: `blueprint theme list [--json]`, `blueprint theme check [id] [--json]`, `blueprint theme use <id>|--clear`
- Stored credentials (offline): `blueprint credentials <target> [--project <name>] [--name <worker>] [--json]`

Preview uses the built-in `127.0.0.1` HTTP server with `fsnotify` watching and SSE live reload (`/__blueprint/events`).
For `prototype-full` and `dossier`, `blueprint preview` compiles and swaps staged bundles automatically on file edits.
`--root <dir>` rejects broad directories such as `$HOME`, `/`, and `~/Downloads`.
Preview stays in the foreground until `SIGINT` or `SIGTERM`. During acceptance, launch it in the background and stop that process afterward.

Use paths returned by discovery; do not store absolute paths in `.blueprint.json`.
Treat `deployed` as a record of a previously verified publish, not proof that the remote still exists.

## Preview or deploy existing HTML (no redesign)

Use this workflow for an existing local `.html` file or static directory.

1. Do not load [HTML workbench](references/html-workbench.md) or [design system](references/design-system.md).
2. Do not rewrite, restyle, reformat, or inject chrome into the user's HTML, CSS, or JavaScript files.
3. Run `blueprint preview <target> --open`. Without `--root`, an unmanaged single `.html` file is isolated in a temporary directory so sibling files stay hidden. Follow the background-process lifecycle in **Operate a project**.
4. If stderr reports local relative assets, inspect directory safety before you preview the directory or pass `--root <dir>`.
5. On checks or browser acceptance, report findings only and never modify source files unless the user asks for an edit.
6. To deploy one `.html` file without `create`, run `blueprint deploy <file.html>`. It writes no `.blueprint.json`, blocks `file://` URLs, and stops if local relative assets are referenced.
7. To deploy an unmanaged directory with `index.html`, run `blueprint deploy <dir>`. It skips dotfiles and `node_modules`, rejects symbolic links and files over 25 MiB, and blocks broad paths (`$HOME`, `/`, temp root, `~/Downloads`, `~/Desktop`, `~/Documents`). If `.git` is present, pass `--allow-repo` or `--no-track`. First deploy writes `.blueprint.json` (`preset: "html"`) unless `--no-track` is passed.
8. To adopt a directory containing `index.html` into `.blueprint.json` before deployment, run `blueprint create html <dir>`.

## Deploy

Deploy only after the user has reviewed the preview and explicitly requested publication:

- Managed single-file output: `blueprint deploy <output>/index.html --name <worker-name>`
- Managed directory or TSX app (`prototype-full`, `dossier`): `blueprint deploy <output>` (stages and bundles in-process automatically)
- Unmanaged single HTML file: `blueprint deploy <file.html>`
- Unmanaged directory with `index.html`: `blueprint deploy <dir>` (pass `--no-track` to omit `.blueprint.json`, or `--allow-repo` when `.git` is present)
- Managed project by name: `blueprint deploy --project <project-name>`
- Password-protect with `--protect`: stores generated `viewer` credentials in `$BLUEPRINT_STATE_DIR/credentials.json` or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json` (`0600`), keyed by `${accountId}:${workerName}`. `.blueprint.json` stores `protected: true` only.
- Legacy `.blueprint.json` `deployment.credentials` migrate to the `0600` store on deploy and are stripped from `.blueprint.json`.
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
- Preview only the compiled root `index.html` for `architecture`, `pitch`, `briefing`, `slides`, `archive`, and `progress`.
- Do not recreate compiler-owned navigation, progress, responsive behavior, deck chrome, language controls, or runtime in semantic sources. Architecture SVG sources own their drawing styles.
- Do not add CTA, contact, or approval slides to `briefing` unless explicitly requested.
