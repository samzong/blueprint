# blueprint

blueprint turns a conversational brief into a deterministic, portable Artifact.

- The CLI owns presets, validation, preview, deployment, and project metadata.
- The bundled Agent Skill owns preset selection, research, writing, upgrades, and visual review.

## Showcase

The examples below show selected Preset outputs. Click a screenshot to open the live Artifact.


| Pitch                                                             | Briefing                                                                      | Archive(Win 98)                                                     |
| ----------------------------------------------------------------- | ----------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| [Lathe pitch](https://lathe-ai-native-pitch.samzong.workers.dev/) | [Blueprint briefing](https://blueprint-session-briefing.samzong.workers.dev/) | [Mosoo archive](https://mosoo-product-inquiry.samzong.workers.dev/) |
| [Lathe](https://github.com/lathe-cli/lathe) · `pitch`             | [Blueprint](https://github.com/samzong/blueprint) · `briefing`                | [Mosoo](https://github.com/langgenius/mosoo) · `archive`            |




## Install

```bash
brew tap samzong/tap
brew trust samzong/tap
brew install blueprint
```

Homebrew installs Node.js, `gofs`, and Wrangler as dependencies.

Copy this prompt to your agent:

```text
Install Blueprint and its bundled Agent Skill for your current agent: run brew tap samzong/tap, brew trust samzong/tap, brew install blueprint, and blueprint skill install, then verify the installation with blueprint --version.
```



## Quick start

```bash
blueprint create prototype-lite .local/demo
blueprint check .local/demo
blueprint preview .local/demo
blueprint --help
```

Available presets:


| Preset           | Output                                                                                            | Theme model                                                           |
| ---------------- | ------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| `html`           | Agent-authored HTML dashboard, report, or interactive tool | Optional local user theme (`STYLE.md`) or the default HTML workbench baseline |
| `architecture`   | Agent-designed SVG in a reviewable HTML shell with deterministic SVG/PNG export                    | Project-specific composition derived from Recall and rx visual DNA     |
| `pitch`          | Compiled single-file story                                                                        | No named Theme; shared design system and fixed Preset baseline        |
| `briefing`       | Compiled single-file slide deck                                                                   | Fixed `briefing` Theme                                                |
| `slides`         | Compiled single-file Reveal.js presentation with optional brand/language chrome and speaker notes | Configured `dify-x` Theme; currently the only supported value         |
| `progress`       | Compiled owner status page from one JSON source | Shared design system; fixed desktop layout |
| `archive`        | Compiled Markdown reader: search, path tree, agent text files, source links                       | Fixed `win98-web` Theme                                               |
| `prototype-lite` | Single-file React prototype                                                                       | No named Theme; Artifact-specific styling on the shared design system |
| `prototype-full` | Vite + React + TypeScript prototype                                                               | No named Theme; Artifact-specific styling on the shared design system |
| `dossier`        | Maintained Vite + React + TypeScript report                                                       | No named Theme; Artifact-specific styling and entity color strategy   |


A Preset is the Artifact contract, not a visual style. Architecture diagrams are composed for the actual system instead of selected from a Theme switch. `slides` exposes `dify-x`; `briefing` and `archive` use fixed Themes. See [CONTEXT.md](CONTEXT.md) for canonical terminology and ownership.

For charts in any Artifact, the bundled [chart method](skill/blueprint/references/chart-method.md) and [chart verification](skill/blueprint/references/chart-verification.md) cover form, stable identity, ordered and status encodings, non-color alternatives, and rendered acceptance. Copyable light and dark defaults stay author-owned, and no Theme or scaffold assets are added. `blueprint palette check '#243078,#c07818,#1890f0,#903018,#606090' --mode light --json` screens all categorical pairs using OKLab and Machado CVD simulations plus surface contrast. Use `--kind sequential|diverging|status|mark|text` and `--surface '#hex'` for the actual role and surface. FAIL exits nonzero, including required compensation. PASS confirms only this numeric policy, not chart accessibility or visual quality, and `blueprint check` is unchanged.

For standalone HTML, run `blueprint create html .local/report`. Apply the [HTML workbench](skill/blueprint/references/html-workbench.md) baseline by default when no user theme or other visual direction is requested, author the page and its local assets, then run `check`, `preview`, and `deploy`. The CLI injects no Theme, font, chrome, or framework. Repeating create preserves content, project identity, and any recorded theme unless you pass `--theme <id>` or `--no-theme`. For an existing non-empty directory that contains `index.html`, `blueprint create html <dir>` keeps existing files and writes `.blueprint.json`. The Artifact directory is the site's document root. Deployment stages assets through a temporary `site/` directory, skips dotfiles and `node_modules`, rejects symbolic links, and enforces the 25 MiB per-file asset limit. Keep private working notes under `.local/` or outside the Artifact.

For reusable `html` styles, store local user themes under `~/.config/blueprint/themes/<id>/` (or `$BLUEPRINT_CONFIG_DIR/themes/<id>/`). Each user theme requires only `STYLE.md`, with optional `theme.json` for mode, description, palette contrast rules, and local brand metadata.

```bash
blueprint theme list
blueprint theme check my-theme
blueprint theme use my-theme
blueprint create html .local/report --theme my-theme
blueprint create html .local/plain --no-theme
blueprint theme use --clear
```

When `blueprint create html` applies a user theme, it runs `theme check` and copies controlled theme files into `<projectRoot>/.blueprint/theme/`. It also records the theme ID and digest in `.blueprint.json`. `blueprint check` inspects that snapshot, and `blueprint deploy` excludes hidden `.blueprint/` files from published assets. The CLI loads user themes only from the user configuration directory and never discovers themes from project repositories.

Before delivering `html`, `prototype-lite`, or `prototype-full`, the Agent must complete [rendered acceptance](skill/blueprint/references/rendered-acceptance.md). The Agent follows the host environment's browser instructions and uses its browser automation. Acceptance includes a local preview, wide and narrow browser views, controls and keyboard operation, console inspection, and screenshots opened for visual review. Prototypes must complete one reviewed flow through its relevant failure and recovery, with the real-product boundary visible. `blueprint check` remains a structural check.

Create `progress` only when the owner explicitly requests a status page. Run `blueprint create progress <directory>`, then edit only `src/progress.json`. After every item status change or new owner decision, update the JSON and `updated_at`, rerun `blueprint create progress <directory>`, and run `blueprint check <directory>`. A repeated create reads the JSON and preserves project identity. `check` validates but does not compile the page. If check fails, fix the JSON and repeat both commands. The fixed desktop page uses a segmented progress bar, three status columns, and native disclosures. See the [progress contract](skill/blueprint/references/preset-progress.md).

For architecture work, ask the Agent to draw the diagram. It inspects the project and directly authors the complete `src/diagram.svg`; Blueprint validates it, wraps it in an HTML review surface, and exports that same drawing as SVG or PNG. You do not provide nodes, coordinates, or layout JSON.

```bash
blueprint create architecture .local/system-map
blueprint check .local/system-map
blueprint preview .local/system-map
blueprint export .local/system-map --format svg
blueprint export .local/system-map --format png
```

The Agent chooses and adapts the composition from the system facts: Recall-style system maps for ownership and flow, rx-style runtime posters for dense execution paths, or a project-specific blend when the content requires it. Exported SVG can be embedded in another Blueprint Artifact while `src/diagram.svg` remains the editable source.

Every successful `create` writes `.blueprint.json` with the project identity, entry point, preset, last verified preset version, and latest verified deployment. Rebuilding preserves the project ID, version marker, and deployment record; the bundled skill advances `createdWith` only after a verified upgrade.

`blueprint list` discovers projects under the current directory. Pass `--root <path>` to scan another directory, `--deployed` to list only deployed projects, and `--json` to print JSON.

## Deploy

Deployment requires Wrangler 4+:

```bash
wrangler login
blueprint deploy .local/demo --name repo-task
blueprint deploy ~/Downloads/artifact.html
blueprint deploy ./exported-site --no-track
```

`deploy` handles managed projects, unmanaged single `.html` files, and unmanaged static directories containing `index.html`:

- Managed projects follow their Preset contract, publish through Cloudflare Workers Static Assets, verify the URL, and record the deployment in `.blueprint.json`.
- Unmanaged single `.html` files run external HTML checks that reject `file://` URLs and unbundled local relative assets while allowing body `{{...}}` markers and omitted HTML5 optional tags. They deploy only `site/index.html` and never write `.blueprint.json`.
- Unmanaged static directories block broad paths (`$HOME`, `/`, temp root, `~/Downloads`, `~/Desktop`, `~/Documents`) and require `--allow-repo` or `--no-track` when `.git` is present. Staging skips dotfiles and `node_modules`, rejects symbolic links and files over 25 MiB, and records `preset: "html"` in `.blueprint.json` after the first deploy unless `--no-track` is passed.

Local single-file preview (`blueprint preview <file.html>`) copies only that file into an isolated temporary directory before starting `gofs` unless `--root <dir>` is passed. Sibling files in the parent directory stay hidden.

Pass `--protect` to gate the published Worker behind HTTP basic auth. blueprint generates `viewer` credentials, stores them as Worker secrets, and saves them in the local `0600` credential file (`$BLUEPRINT_STATE_DIR/credentials.json` or `${XDG_STATE_HOME:-~/.local/state}/blueprint/credentials.json`) keyed by `${accountId}:${workerName}`. `.blueprint.json` records only `protected: true`. Legacy `.blueprint.json` files with plaintext `credentials` migrate automatically to the local `0600` store on deploy. If a Worker has `protected: true` and local credentials are missing, `deploy --protect` stops with an error instead of locking out visitors. Pass `--protect --rotate-credentials` to generate a new password. Omitting `--protect` publishes openly and clears the recorded protection and local stored credential.

Single-file presets, including `slides`, may be deployed from the project directory. For `prototype-full` and `dossier`, run `pnpm build` in the project and deploy its `dist` directory.

`--account` is usually unnecessary. blueprint reuses the recorded account, `CLOUDFLARE_ACCOUNT_ID`, or the only available account. The bundled skill derives Worker names as `<repo-name>-<task-name>` inside a Git repository and `<task-name>` elsewhere.

## Install the Agent Skill

```bash
blueprint skill install
```

The installer uses `@kitup/sdk` to detect supported agents, select user or project scope, and protect unmanaged targets from accidental overwrite. Run `blueprint skill install --help` for agent, scope, dry-run, and force options.

## Development

Development requires Node.js 24+ and pnpm 10.

```bash
pnpm install
pnpm check
npm pack
```

`npm pack` builds the GitHub Release artifact.

## Acknowledgements

blueprint directly uses:

- [gofs](https://github.com/samzong/gofs) for single-file local preview serving
- [@kitup/sdk](https://github.com/lathe-cli/kitup) for bundled Agent Skill installation
- [resvg-js](https://github.com/thx/resvg-js) for deterministic SVG-to-PNG rendering
- [Wrangler](https://github.com/cloudflare/workers-sdk/tree/main/packages/wrangler) and [Cloudflare Workers](https://developers.cloudflare.com/workers/) for deployment



## License

[MIT](LICENSE)
