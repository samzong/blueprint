# blueprint

Blueprint turns a conversational brief into a portable Artifact: one managed output project.
The CLI owns scaffolding, compilation, validation, preview, deployment, and project metadata.
The bundled Agent Skill guides a coding agent through selection, research, writing, upgrades, and visual review.

## Showcase

Open the live Artifact links below to explore selected Preset outputs.

| Pitch | Briefing | Archive (Win 98) |
| --- | --- | --- |
| [![Lathe pitch](docs/showcase/pitch.png)](https://lathe-ai-native-pitch.samzong.workers.dev/) | [![Blueprint briefing](docs/showcase/briefing.png)](https://blueprint-session-briefing.samzong.workers.dev/) | [![Mosoo archive](docs/showcase/archive.png)](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint briefing](https://blueprint-session-briefing.samzong.workers.dev/) | [Mosoo archive](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · `pitch` | [Blueprint](https://github.com/samzong/blueprint) · `briefing` | [Mosoo](https://github.com/langgenius/mosoo) · `archive` |

## Install

With Homebrew:

```bash
brew tap samzong/tap && brew trust samzong/tap && brew install blueprint
```

Homebrew also installs Node.js, `gofs`, and Wrangler. With Node.js 22 or later, you can instead use npm:

```bash
npm install -g @samzong/blueprint
```

Both methods install the canonical `blueprint` command and its shorthand alias `bp`.
Static preview uses `gofs` when available. Without `gofs`, Blueprint automatically uses a built-in read-only HTTP server on `127.0.0.1`.
For `dossier` and `prototype-full`, install `pnpm` (`corepack enable` when Corepack is available).
Deployment requires Wrangler 4+ (`npm install -g wrangler`). Preview does not require Cloudflare login.

Install the bundled Skill for your coding agent:

```bash
blueprint skill install --yes
blueprint --version
blueprint --help
```

The installer detects supported agents and protects unmanaged files from overwrite.
If it cannot select an agent, pass `--agent <id>`. Run `blueprint skill install --help` for scope, dry-run, and force options.
If your host loads skills at startup, start a new agent session after installation.
You can also paste this installation prompt into your coding agent:

```text
Install Blueprint and its bundled Agent Skill for your current agent. If brew is available, run brew tap samzong/tap && brew trust samzong/tap && brew install blueprint. Otherwise, make sure Node.js 22 or later is installed and run npm install -g @samzong/blueprint. Then run blueprint skill install --yes and blueprint --version. If agent detection needs an explicit choice, select the current agent with --agent.
```

## Quick start

### With a coding agent

After installation, paste one of these requests into your coding agent.
The agent selects the Preset, writes the source files, and runs the CLI.
Review the local preview before requesting publication.

- "Use Blueprint to turn the attached sales data into an HTML dashboard in `.local/sales-report`. Show trends and explain the main changes. Open the local preview."
- "Use Blueprint to map this repository's architecture in `.local/system-map`. Trace the actual code, draw the system boundaries, and preview the diagram."
- "Use Blueprint to create a six-slide presentation about this project in `.local/project-talk`. Use the `paper-mint` Theme, add speaker notes, and open the preview."

For an existing page, ask: "Preview `.local/sales-report` in my browser."
After review, you can ask: "Deploy `.local/sales-report` with password protection."
Deployment uses your Cloudflare account and needs the setup described below.

### From the terminal

Scaffold Presets create starter files in an empty directory: `html`, `prototype-lite`, `prototype-full`, `progress`, and `dossier`.
For example:

```bash
blueprint create html .local/demo
blueprint check .local/demo
blueprint preview .local/demo --open
```

Edit the starter files to add your content. Preview stays in the foreground until Ctrl+C (`SIGINT`) or `SIGTERM`.
`--open` launches the default browser. If browser launch fails, open the printed URL manually.
Keep `.local/` ignored in Git when you use it for Artifacts.

Source-compiled Presets need agent-authored files before `create` can compile an Artifact:

| Preset | Required sources |
| --- | --- |
| `architecture` | `src/diagram.svg` |
| `pitch` | `src/pitch.json`, `src/sections.html` |
| `briefing` | `src/briefing.json`, `src/slides.html` |
| `slides` | `src/slides.json`, `src/slides.html` (or configured locale HTML) |
| `archive` | `src/archive.json`, `src/docs/` |

In an empty directory, these commands explain which sources to write and point to the Skill.
After the agent writes the sources, run `blueprint create <preset> <output>`, then `blueprint check <output>` and `blueprint preview <output> --open`.

For `dossier` or `prototype-full`, install dependencies before preview:

```bash
blueprint create dossier .local/research
pnpm --dir .local/research install
blueprint preview .local/research --open
```

## Presets

A Preset defines the Artifact contract. A Theme defines reusable visual language within that contract.
A topic or layout alone does not create a Preset or Theme. See [CONTEXT.md](CONTEXT.md) for terminology and ownership.

| Preset | Output | Theme model |
| --- | --- | --- |
| `html` | Agent-authored HTML dashboard, report, or interactive tool | Optional local user Theme or the HTML workbench baseline |
| `architecture` | Agent-designed SVG in an HTML review surface with SVG/PNG export | Project-specific composition |
| `pitch` | Compiled single-file story | Shared design system and fixed Preset baseline |
| `briefing` | Compiled single-file slide deck | Fixed `briefing` Theme |
| `slides` | Compiled Reveal.js presentation with optional brand/language controls and speaker notes | `paper-mint` or `dify-x` Theme |
| `progress` | Compiled owner status page from JSON | Shared design system, fixed desktop layout |
| `archive` | Compiled Markdown reader with full-text search and relative Markdown navigation | Fixed `win98-web` Theme |
| `prototype-lite` | Single-file React prototype | Optional local user Theme or the shared design system |
| `prototype-full` | Vite + React + TypeScript prototype | Optional local user Theme or the shared design system |
| `dossier` | Maintained Vite + React + TypeScript report | Artifact-specific styling and entity color strategy |

For architecture work, the agent inspects the system and draws the complete `src/diagram.svg`.
Blueprint wraps that drawing in HTML and exports the same SVG or a PNG.
You do not need to supply nodes, coordinates, or layout JSON.

```bash
blueprint export .local/system-map --format svg
blueprint export .local/system-map --format png
```

Create `progress` only when the owner requests a status page.
Update `src/progress.json` and `updated_at`, then rerun `create` and `check` after each status or decision change.
`check` validates the `data-blueprint-preset="progress"` marker and JSON schema without compiling. See the [progress contract](skill/blueprint/references/preset-progress.md).

### Local user Themes (`html`, `prototype-lite`, `prototype-full`)

For standalone HTML, start with `blueprint create html <output>` and author `index.html` plus local assets.
The CLI injects no Theme, font, navigation, or framework.
The Skill uses the [HTML workbench](skill/blueprint/references/html-workbench.md) when no user Theme or other visual direction applies.
Repeating `create` on `html`, `prototype-lite`, or `prototype-full` preserves content, identity, and recorded Theme unless you pass `--theme <id>` or `--no-theme`.
On a non-empty directory with `index.html`, `blueprint create html <dir>` adopts the existing files without replacing them.

Store reusable user Themes in `$BLUEPRINT_CONFIG_DIR/themes/<id>/` (default `~/.config/blueprint/themes/<id>/`).
Only `STYLE.md` is required. Optional `theme.json` declares `preset` (`html`, `prototype-lite`, or `prototype-full`), mode, description, palettes, and local brand metadata.
See [user Themes](skill/blueprint/references/user-themes.md) for the schema and contrast rules.

```bash
blueprint theme list
blueprint theme check my-theme
blueprint theme use my-theme
blueprint create html .local/report --theme my-theme
blueprint create prototype-lite .local/demo --theme my-theme
blueprint create html .local/plain --no-theme
blueprint theme use --clear
```

Applying a Theme copies controlled files into `<output>/.blueprint/theme/` and records its ID and digest in `.blueprint.json`.
`blueprint check` inspects that snapshot and rejects hidden `.blueprint/` asset references. Deployment excludes hidden `.blueprint/` files.
Blueprint loads user Themes only from the user configuration directory, never from project repositories.

### Acceptance and chart screening

`blueprint check` proves structure, not visual quality or factual freshness.
Before delivering `html` or prototypes, the agent follows [rendered acceptance](skill/blueprint/references/rendered-acceptance.md).
It inspects wide and narrow browser views, controls, keyboard operation, console events, and screenshots.
Prototypes include a selected flow through failure and recovery.
Without host browser automation, the agent opens a manual preview and reports rendered acceptance as unverified.

For charts, use the [chart method](skill/blueprint/references/chart-method.md) and [chart verification](skill/blueprint/references/chart-verification.md).
Numeric palette screening is a separate step:

```bash
blueprint palette check '#243078,#c07818,#1890f0,#903018,#606090' --mode light --json
```

Categorical screening compares pairs using OKLab, Machado CVD simulations, and surface contrast.
Use `--kind sequential|diverging|status|mark|text` and `--surface '#hex'` for the actual color role and surface.
FAIL exits nonzero, including required compensation. PASS proves only the numeric policy, not chart accessibility or visual quality.
This command does not change `blueprint check`.

## Preview and discover existing Artifacts

`blueprint list` discovers projects under the current directory and shows deployment protection, active user Theme, and last update time.
Use `--root <path>` for another directory, `--deployed` for deployment records, and `--json` for machine-readable output.
Every successful `create` writes `.blueprint.json` with identity, entry point, Preset, version marker, and any deployment record.
Rebuilding preserves identity and deployment. The Skill advances `createdWith` only after a verified upgrade.

`blueprint preview <file.html> --open` isolates an unmanaged single file in a temporary directory.
Sibling assets stay hidden unless you pass a safe `--root <dir>` or preview a dedicated directory.
`--root` rejects broad directories such as `$HOME`, `/`, and `~/Downloads`.
For HTML with relative assets, move the HTML and assets into a dedicated folder and preview that folder.

## Deploy

Deployment requires Wrangler 4+ and a Cloudflare account.
If Wrangler is missing, run `npm install -g wrangler`.
For browser login, run `wrangler login`. In CI or agent shells, set `CLOUDFLARE_API_TOKEN` instead.
If authentication is absent, Blueprint stops with login/token guidance.
New accounts also need a one-time `workers.dev` subdomain registration in the [Cloudflare dashboard](https://dash.cloudflare.com/?to=/:account/workers-and-pages).

After reviewing the preview, deploy an explicit target:

```bash
blueprint deploy .local/demo --name repo-task
blueprint deploy ~/Downloads/artifact.html
blueprint deploy ./exported-site --no-track
blueprint deploy --project demo
```

Outside a project directory, bare `blueprint deploy` prompts for an Artifact in an interactive TTY.
In a non-interactive shell, pass a target path or `--project <name>`.
Inside a managed project, bare `deploy` uses that project.

For `dossier` or `prototype-full`, build first, then deploy the project root directly. Blueprint publishes its `dist` directory:

```bash
pnpm --dir .local/research install
pnpm --dir .local/research build
blueprint deploy .local/research
```

Managed projects publish through Cloudflare Workers Static Assets, verify the URL, and record the deployment.
An unmanaged single `.html` file writes no manifest. It rejects `file://` URLs and unbundled relative assets.
For relative assets, put the HTML and assets in a dedicated directory with `index.html`, then deploy that directory.
Unmanaged directories gain `.blueprint.json` after first deployment unless `--no-track` is passed.
If `.git` is present, pass `--allow-repo` or `--no-track`.
Directory deployment blocks broad paths, skips dotfiles and `node_modules`, rejects symbolic links, and limits each asset to 25 MiB.
Keep private working notes outside the Artifact's document root.

### Password protection

Use `blueprint deploy <target> --protect` to enable HTTP basic auth.
Blueprint creates `viewer` credentials, stores Worker secrets, and saves credentials locally with permissions `0600`.
The file is `$BLUEPRINT_STATE_DIR/credentials.json`, or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json`, keyed by `${accountId}:${workerName}`.
The manifest records only `protected: true`. Legacy manifest credentials migrate to the local store on deployment.

Redeploy automatically inherits `deployment.protected: true` or credentials in that local store.
It reuses stored credentials without printing the password again. Run `blueprint credentials <target>` (or `--name <worker>`) to inspect stored credentials offline.
If a recorded protected deployment lacks local credentials, Blueprint stops. Use `--protect --rotate-credentials` to create a new password.
Untracked single-file and `--no-track` targets inherit protection only in the same local state directory.
On a new machine without local credentials, pass `--protect` again.

Use `--public` to remove HTTP basic auth and delete stored local credentials.
It cannot combine with `--protect` or `--rotate-credentials`.
Omitting `--protect` alone does not remove inherited protection.

`--account` is usually unnecessary. Blueprint reuses the recorded account, `CLOUDFLARE_ACCOUNT_ID`, or the only available account.
The Skill derives Worker names as `<repo-name>-<task-name>` inside Git and `<task-name>` elsewhere.

## Development

The package supports Node.js 22 or later. CI runs Node.js 24 and pnpm 10.
Use the repository's pnpm toolchain:

```bash
pnpm install --frozen-lockfile
pnpm check
npm pack
```

CI also creates, installs, and builds a `dossier` Artifact.
`npm pack` builds the package tarball used for the GitHub Release artifact.
The package includes the CLI and bundled Agent Skill.

## Acknowledgements

- [gofs](https://github.com/samzong/gofs) for local static preview when available
- [@kitup/sdk](https://github.com/lathe-cli/kitup) for Agent Skill installation
- [resvg-js](https://github.com/thx/resvg-js) for SVG-to-PNG rendering
- [Wrangler](https://github.com/cloudflare/workers-sdk/tree/main/packages/wrangler) and [Cloudflare Workers](https://developers.cloudflare.com/workers/) for deployment

## License

[MIT](LICENSE)
